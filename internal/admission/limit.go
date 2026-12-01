package admission

import (
	"errors"
	"fmt"
	"math"
)

// Default bounds, validation caps, and multiplicative decrease factor (9/10)
// for the adaptive AIMD concurrency limit.
const (
	DefaultLimitFloor       = 2
	DefaultLimitThreshold   = 100 * Millisecond
	DefaultLimitMaxStep     = 8
	DefaultLimitMinInterval = 100 * Millisecond
	MaxLimitMinInterval     = 3600 * Second
	MaxLimitThreshold       = 3600 * Second
	LimitDecreaseNum        = 9
	LimitDecreaseDen        = 10
)

// LimitCause identifies the failure or latency class that lowered the adaptive limit.
type LimitCause uint8

const (
	// CauseLatency marks a statement round trip strictly above LimitConfig.Threshold.
	CauseLatency LimitCause = iota
	// CauseTimeout marks a statement that hit its statement or flight deadline.
	CauseTimeout
	// CauseConnection marks a lost database connection or pre-forward write refusal.
	CauseConnection
	// NumLimitCauses is the number of defined LimitCause values.
	NumLimitCauses
)

var limitCauseNames = [NumLimitCauses]string{"latency", "timeout", "connection"}

// String returns the canonical lowercase name of c, or "?" if unknown.
func (c LimitCause) String() string {
	if c < NumLimitCauses {
		return limitCauseNames[c]
	}
	return "?"
}

// NotSignal classifies statement outcomes that close an outstanding statement
// without acting as an increase or decrease signal for the adaptive limit.
type NotSignal uint8

const (
	// NotSignalErrorReply marks a Postgres ErrorResponse whose round trip exceeded Threshold.
	NotSignalErrorReply NotSignal = iota
	// NotSignalClient marks a statement abandoned because its client disconnected or stalled.
	NotSignalClient
	// NotSignalShutdown marks an in-flight statement ended by proxy shutdown.
	NotSignalShutdown
	// NumNotSignals is the number of defined NotSignal values.
	NumNotSignals
)

var notSignalNames = [NumNotSignals]string{"error-reply", "client", "shutdown"}

// String returns the canonical lowercase name of n, or "?" if unknown.
func (n NotSignal) String() string {
	if n < NumNotSignals {
		return notSignalNames[n]
	}
	return "?"
}

// LimitHeld identifies why a valid increase or decrease signal left the limit unchanged.
type LimitHeld uint8

const (
	// LimitHeldInterval means a decrease arrived within MinInterval of the previous decrease.
	LimitHeldInterval LimitHeld = iota
	// LimitHeldFloor means a decrease signal arrived while the limit was already at Floor.
	LimitHeldFloor
	// LimitHeldCeiling means an increase signal arrived while the limit was already at Ceiling.
	LimitHeldCeiling
	// LimitHeldInFlight means an increase signal arrived with leases in flight below half the limit.
	LimitHeldInFlight
	// NumLimitHeld is the number of defined LimitHeld values.
	NumLimitHeld
)

var limitHeldNames = [NumLimitHeld]string{"interval", "floor", "ceiling", "in-flight"}

// String returns the canonical lowercase name of h, or "?" if unknown.
func (h LimitHeld) String() string {
	if h < NumLimitHeld {
		return limitHeldNames[h]
	}
	return "?"
}

// LimitPlant is a bitmask of test-only fault injections that disable individual
// governor checks or invert time-accounting order in Limit.
type LimitPlant uint8

const (
	// LimitPlantNoFloor drops the configured floor to 1.
	LimitPlantNoFloor LimitPlant = 1 << iota
	// LimitPlantNoCeiling lets increases pass Ceiling up to MaxFairLimit.
	LimitPlantNoCeiling
	// LimitPlantNoInterval disables the MinInterval cooldown between decreases.
	LimitPlantNoInterval
	// LimitPlantNoMaxStep disables the MaxStep cap on a single decrease.
	LimitPlantNoMaxStep
	// LimitPlantNoInFlightRule disables the 2*inFlight >= limit guard on increases.
	LimitPlantNoInFlightRule
	// LimitPlantAccountAfter accounts time at floor after the state transition instead of before.
	LimitPlantAccountAfter
)

// LimitConfig configures the adaptive AIMD concurrency limit. Zero fields
// select defaults via WithDefaults.
type LimitConfig struct {
	Adaptive    bool
	Floor       int
	Ceiling     int
	Threshold   Time
	MaxStep     int
	MinInterval Time
	Plant       LimitPlant
}

// WithDefaults returns a copy of c with zero fields filled from package defaults.
func (c LimitConfig) WithDefaults() LimitConfig {
	if c.Ceiling == 0 {
		c.Ceiling = MaxFairLimit
	}
	if c.Floor == 0 {
		c.Floor = min(DefaultLimitFloor, max(c.Ceiling, 1))
	}
	if c.Threshold == 0 {
		c.Threshold = DefaultLimitThreshold
	}
	if c.MaxStep == 0 {
		c.MaxStep = DefaultLimitMaxStep
	}
	if c.MinInterval == 0 {
		c.MinInterval = DefaultLimitMinInterval
	}
	return c
}

// Validate checks every bound in c and returns a joined error naming each
// invalid configuration key.
func (c LimitConfig) Validate() error {
	var errs []error
	bad := func(key, format string, args ...any) {
		errs = append(errs, fmt.Errorf("%w: %s: %s", ErrConfig, key, fmt.Sprintf(format, args...)))
	}
	if c.Ceiling < 1 || c.Ceiling > MaxFairLimit {
		bad("pool.connections", "the limit's ceiling must be 1 to %d, got %d", MaxFairLimit, c.Ceiling)
	}
	if c.Floor < 1 || c.Floor > MaxFairLimit {
		bad("limit.floor", "must be 1 to %d (0 means %d), got %d", MaxFairLimit, DefaultLimitFloor, c.Floor)
	} else if c.Floor > c.Ceiling && c.Ceiling >= 1 {
		bad("limit.floor", "%d is above the ceiling pool.connections %d", c.Floor, c.Ceiling)
	}
	if c.Threshold < 1 || c.Threshold > MaxLimitThreshold {
		bad("limit.threshold", "must be 1ns to %ds, got %dns", MaxLimitThreshold/Second, c.Threshold)
	}
	if c.MaxStep < 1 || c.MaxStep > MaxFairLimit {
		bad("limit.max_step", "must be 1 to %d (0 means %d), got %d", MaxFairLimit, DefaultLimitMaxStep, c.MaxStep)
	}
	if c.MinInterval < 1 || c.MinInterval > MaxLimitMinInterval {
		bad("limit.min_interval", "must be 1ns to %ds, got %dns", MaxLimitMinInterval/Second, c.MinInterval)
	}
	return errors.Join(errs...)
}

type limitCounters struct {
	sent          int64
	under         int64
	over          int64
	timeouts      int64
	connLost      int64
	notSignal     [NumNotSignals]int64
	increases     int64
	increaseSteps int64
	decreases     [NumLimitCauses]int64
	decreaseSteps int64
	held          [NumLimitHeld]int64
	reversals     int64
	atFloor       Time
}

// Limit implements a pure integer AIMD governor over concurrent database leases.
// It starts at Ceiling, decreases multiplicatively on slow statements, timeouts,
// or connection losses, and increases by 1 on fast completions while leases in
// flight are at least half the current limit.
type Limit struct {
	cfg          LimitConfig
	limit        int
	start        int
	lowest       int
	last         Time
	lastDecrease Time
	decreased    bool
	direction    int
	c            limitCounters
}

// NewLimit validates cfg (after applying defaults) and returns a Limit starting
// at cfg.Ceiling.
func NewLimit(cfg LimitConfig) (*Limit, error) {
	cfg = cfg.WithDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &Limit{cfg: cfg, limit: cfg.Ceiling, start: cfg.Ceiling, lowest: cfg.Ceiling}, nil
}

// Config returns the defaulted and validated configuration of l.
func (l *Limit) Config() LimitConfig { return l.cfg }

// Limit returns the current concurrency limit enforced by l.
func (l *Limit) Limit() int { return l.limit }

// Outstanding returns the number of statements reported via Sent that have not
// yet ended with a signal or Ignore.
func (l *Limit) Outstanding() int64 { return l.c.sent - l.ended() }

func (l *Limit) ended() int64 {
	n := l.c.under + l.c.over + l.c.timeouts + l.c.connLost
	for _, v := range l.c.notSignal {
		n += v
	}
	return n
}

// AtFloor reports whether the limit can move (Floor < Ceiling) and currently
// sits at or below Floor. When Floor == Ceiling no decrease can occur, so the
// limit is never treated as degraded at floor.
func (l *Limit) AtFloor() bool { return l.cfg.Floor < l.cfg.Ceiling && l.limit <= l.cfg.Floor }

func (l *Limit) begin(now Time) Time {
	now = max(now, l.last)
	// Account elapsed time under the prior limit before applying the event.
	if l.cfg.Plant&LimitPlantAccountAfter == 0 {
		l.account(now)
	}
	return now
}

func (l *Limit) end(now Time) {
	if l.cfg.Plant&LimitPlantAccountAfter != 0 {
		l.account(now)
	}
}

func (l *Limit) account(now Time) {
	if now <= l.last {
		return
	}
	if l.AtFloor() {
		l.c.atFloor += now - l.last
	}
	l.last = now
}

// Advance brings time-at-floor accounting up to now without recording a signal.
func (l *Limit) Advance(now Time) {
	l.end(l.begin(now))
}

// Sent records that one statement was forwarded to the database at now.
func (l *Limit) Sent(now Time) {
	now = l.begin(now)
	l.c.sent++
	l.end(now)
}

// Sample records a completed statement's database round-trip time rtt at now
// with inFlight leases active, and returns the updated limit. A slow SQL error
// reply (errorReply && rtt > Threshold) is ignored so query errors never shrink
// the limit; a fast error reply still counts as a completion under Threshold.
func (l *Limit) Sample(now, rtt Time, inFlight int, errorReply bool) int {
	now = l.begin(now)
	switch {
	case rtt <= l.cfg.Threshold:
		l.c.under++
		l.increase(inFlight)
	case errorReply:
		l.c.notSignal[NotSignalErrorReply]++
	default:
		l.c.over++
		l.decrease(now, CauseLatency)
	}
	l.end(now)
	return l.limit
}

// Timeout records a statement or flight deadline expiry at now and returns the
// updated limit.
func (l *Limit) Timeout(now Time) int {
	now = l.begin(now)
	l.c.timeouts++
	l.decrease(now, CauseTimeout)
	l.end(now)
	return l.limit
}

// ConnectionLost records a connection-class failure or zero-byte write refusal
// at now and returns the updated limit.
func (l *Limit) ConnectionLost(now Time) int {
	now = l.begin(now)
	l.c.connLost++
	l.decrease(now, CauseConnection)
	l.end(now)
	return l.limit
}

// Ignore closes one outstanding statement at now without moving the limit.
func (l *Limit) Ignore(now Time, why NotSignal) {
	now = l.begin(now)
	if why < NumNotSignals {
		l.c.notSignal[why]++
	}
	l.end(now)
}

func (l *Limit) increase(inFlight int) {
	if l.limit >= l.cfg.Ceiling && l.cfg.Plant&LimitPlantNoCeiling == 0 || l.limit >= MaxFairLimit {
		l.c.held[LimitHeldCeiling]++
		return
	}
	// Multiply by 2 rather than dividing limit by 2 so odd limits require
	// ceil(limit/2) in flight (for example, 5 at limit 9).
	if 2*int64(inFlight) < int64(l.limit) && l.cfg.Plant&LimitPlantNoInFlightRule == 0 {
		l.c.held[LimitHeldInFlight]++
		return
	}
	l.move(1)
	l.c.increases++
	l.c.increaseSteps++
}

func (l *Limit) decrease(now Time, cause LimitCause) {
	// now >= l.last >= l.lastDecrease, so subtraction cannot overflow even at MaxInt64.
	if l.decreased && now-l.lastDecrease < l.cfg.MinInterval && l.cfg.Plant&LimitPlantNoInterval == 0 {
		l.c.held[LimitHeldInterval]++
		return
	}
	floor := l.cfg.Floor
	if l.cfg.Plant&LimitPlantNoFloor != 0 {
		floor = 1
	}
	if l.limit <= floor {
		l.c.held[LimitHeldFloor]++
		return
	}
	next := max(l.limit-DecreaseStep(l.limit, l.maxStep()), floor)
	steps := l.limit - next
	l.move(-steps)
	l.c.decreases[cause]++
	l.c.decreaseSteps += int64(steps)
	l.lastDecrease, l.decreased = now, true
	l.lowest = min(l.lowest, l.limit)
}

func (l *Limit) maxStep() int {
	if l.cfg.Plant&LimitPlantNoMaxStep != 0 {
		return math.MaxInt32
	}
	return l.cfg.MaxStep
}

// DecreaseStep returns the positive integer step size for one multiplicative
// decrease from limit: at least 1, approximately 1/10 of limit, and capped at maxStep.
func DecreaseStep(limit, maxStep int) int {
	return min(max(1, limit-limit*LimitDecreaseNum/LimitDecreaseDen), maxStep)
}

func (l *Limit) move(by int) {
	dir := 1
	if by < 0 {
		dir = -1
	}
	if l.direction != 0 && l.direction != dir {
		l.c.reversals++
	}
	l.direction = dir
	l.limit += by
}

// LimitSnapshot is an immutable point-in-time copy of Limit's state and counters
// for observability export and invariant checks.
type LimitSnapshot struct {
	On            bool
	Limit         int64
	Floor         int64
	Ceiling       int64
	Start         int64
	Lowest        int64
	Threshold     int64
	MaxStep       int64
	MinInterval   int64
	AtFloor       bool
	Sent          int64
	Outstanding   int64
	SamplesUnder  int64
	SamplesOver   int64
	Timeouts      int64
	ConnLost      int64
	NotSignal     [NumNotSignals]int64
	Increases     int64
	IncreaseSteps int64
	Decreases     [NumLimitCauses]int64
	DecreaseSteps int64
	Held          [NumLimitHeld]int64
	Reversals     int64
	TimeAtFloor   int64
}

// Snapshot returns a copy of l's current configuration, limit, and counters.
func (l *Limit) Snapshot() LimitSnapshot {
	return LimitSnapshot{On: true, Limit: int64(l.limit), Floor: int64(l.cfg.Floor), Ceiling: int64(l.cfg.Ceiling), Start: int64(l.start),
		Lowest: int64(l.lowest), Threshold: l.cfg.Threshold, MaxStep: int64(l.cfg.MaxStep), MinInterval: l.cfg.MinInterval,
		AtFloor: l.AtFloor(), Sent: l.c.sent, Outstanding: l.Outstanding(), SamplesUnder: l.c.under, SamplesOver: l.c.over,
		Timeouts: l.c.timeouts, ConnLost: l.c.connLost, NotSignal: l.c.notSignal, Increases: l.c.increases,
		IncreaseSteps: l.c.increaseSteps, Decreases: l.c.decreases, DecreaseSteps: l.c.decreaseSteps, Held: l.c.held,
		Reversals: l.c.reversals, TimeAtFloor: l.c.atFloor}
}

// DecreasesTotal returns the sum of decreases across all LimitCause values.
func (s LimitSnapshot) DecreasesTotal() int64 {
	var n int64
	for _, v := range s.Decreases {
		n += v
	}
	return n
}

// Check verifies bounds, low-water monotonicity, step conservation, and
// statement outcome conservation on s.
func (s LimitSnapshot) Check() error {
	if !s.On {
		return nil
	}
	if s.Limit < s.Floor || s.Limit > s.Ceiling {
		return fmt.Errorf("admission: limit %d outside its floor %d and ceiling %d", s.Limit, s.Floor, s.Ceiling)
	}
	if s.Lowest > s.Limit || s.Lowest < s.Floor || s.Lowest > s.Start {
		return fmt.Errorf("admission: lowest limit %d against limit %d, floor %d, start %d", s.Lowest, s.Limit, s.Floor, s.Start)
	}
	if s.IncreaseSteps-s.DecreaseSteps != s.Limit-s.Start {
		return fmt.Errorf("admission: limit increase steps %d minus decrease steps %d is not limit %d minus start %d",
			s.IncreaseSteps, s.DecreaseSteps, s.Limit, s.Start)
	}
	if s.IncreaseSteps != s.Increases || s.DecreaseSteps < s.DecreasesTotal() || s.DecreaseSteps > s.DecreasesTotal()*s.MaxStep {
		return fmt.Errorf("admission: %d increases of %d steps, %d decreases of %d steps (max step %d)",
			s.Increases, s.IncreaseSteps, s.DecreasesTotal(), s.DecreaseSteps, s.MaxStep)
	}
	ended := s.SamplesUnder + s.SamplesOver + s.Timeouts + s.ConnLost
	for _, v := range s.NotSignal {
		ended += v
	}
	if s.Outstanding < 0 || s.Sent != ended+s.Outstanding {
		return fmt.Errorf("admission: %d statements sent, %d ended as signals or not, %d outstanding", s.Sent, ended, s.Outstanding)
	}
	return nil
}

// Check verifies l's internal invariants via its snapshot.
func (l *Limit) Check() error { return l.Snapshot().Check() }

// Quiesce verifies that no statements remain outstanding and that Check passes.
func (l *Limit) Quiesce() error {
	if n := l.Outstanding(); n != 0 {
		return fmt.Errorf("admission: %d statements sent with no outcome reported to the limit", n)
	}
	return l.Check()
}

// SetAdaptive attaches l to q's Fair dispatcher and initializes the dispatcher
// limit to l.Limit(). It returns false if q has no Fair dispatcher, l is nil,
// or l's ceiling exceeds the dispatcher's MaxLeases.
func (q *Queues) SetAdaptive(l *Limit) bool {
	if q.fair == nil || l == nil || l.cfg.Ceiling > q.fair.cfg.MaxLeases {
		return false
	}
	q.limit = l
	q.fair.cfg.Limit = l.limit
	return true
}

// Adaptive returns the attached adaptive Limit, or nil when the limit is static.
func (q *Queues) Adaptive() *Limit { return q.limit }

// applyLimit steps due deadlines and accounts limit and fair time under the
// old limit before a signal mutates it, without running an extra sweep at now
// that would inspect the queue rule.
func (q *Queues) applyLimit(now Time) {
	q.stepDue(now)
}

// LimitAccount advances time-at-floor accounting to now when an adaptive limit
// is attached.
func (q *Queues) LimitAccount(now Time) {
	if q.limit != nil {
		q.limit.Advance(now)
	}
}

func (q *Queues) installLimit() {
	q.fair.cfg.Limit = q.limit.limit
}

// LimitSent advances q to now and records one forwarded statement on the
// attached adaptive limit.
func (q *Queues) LimitSent(now Time) {
	if q.limit == nil {
		return
	}
	q.applyLimit(now)
	q.limit.Sent(now)
}

// LimitSample advances q to now, feeds rtt and the dispatcher's current
// in-flight lease count to the adaptive limit, and installs the resulting limit
// into Fair within the same operation.
func (q *Queues) LimitSample(now, rtt Time, errorReply bool) {
	if q.limit == nil {
		return
	}
	q.applyLimit(now)
	q.limit.Sample(now, rtt, q.fair.total, errorReply)
	q.installLimit()
}

// LimitTimeout advances q to now, records a timeout decrease on the attached
// adaptive limit, and installs the resulting limit into Fair.
func (q *Queues) LimitTimeout(now Time) {
	if q.limit == nil {
		return
	}
	q.applyLimit(now)
	q.limit.Timeout(now)
	q.installLimit()
}

// LimitConnectionLost advances q to now, records a connection-loss decrease on
// the attached adaptive limit, and installs the resulting limit into Fair.
func (q *Queues) LimitConnectionLost(now Time) {
	if q.limit == nil {
		return
	}
	q.applyLimit(now)
	q.limit.ConnectionLost(now)
	q.installLimit()
}

// LimitIgnore advances q to now and closes one outstanding statement on the
// attached adaptive limit without changing the limit.
func (q *Queues) LimitIgnore(now Time, why NotSignal) {
	if q.limit == nil {
		return
	}
	q.applyLimit(now)
	q.limit.Ignore(now, why)
}

func (q *Queues) limitCheck() error {
	if q.limit == nil {
		return nil
	}
	if q.fair == nil || q.limit.limit != q.fair.cfg.Limit {
		return fmt.Errorf("admission: the adaptive limit holds %d, the dispatcher enforces %d", q.limit.limit, q.Limit())
	}
	return q.limit.Check()
}

func (q *Queues) limitQuiesce() error {
	if q.limit == nil {
		return nil
	}
	return q.limit.Quiesce()
}
