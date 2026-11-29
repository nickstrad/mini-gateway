package admission

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/nickstrad/mini-gateway/internal/obs"
)

// Default limits, validation caps, and per-arrival lazy eviction bound for the
// GCRA per-tenant rate gate.
const (
	MaxGateRate       = int64(Second)
	DefaultGateBurst  = 1
	MaxGateBurst      = 1 << 20
	DefaultGateStates = 4096
	MaxGateStates     = 1 << 16
	GateEvictPerOp    = 4
)

// GateReason identifies why Gate.Allow refused a request (answered 53M02).
type GateReason uint8

const (
	// GateRefusedRate means the tenant's theoretical arrival time exceeded now + Tolerance.
	GateRefusedRate GateReason = iota
	// GateRefusedCap means MaxStates was full of tenants carrying active debt.
	GateRefusedCap
	// NumGateReasons is the number of defined GateReason values.
	NumGateReasons
)

var gateReasonNames = [NumGateReasons]string{"rate", "cap"}

// String returns the canonical lowercase name of r, or "?" if unknown.
func (r GateReason) String() string {
	if r < NumGateReasons {
		return gateReasonNames[r]
	}
	return "?"
}

// GatePlant is a bitmask of test-only fault injections in Gate.
type GatePlant uint8

const (
	// GatePlantNoBurstBound widens Tolerance by one extra emission interval.
	GatePlantNoBurstBound GatePlant = 1 << iota
	// GatePlantEvictDebt lets eviction drop a tenant state that still carries debt.
	GatePlantEvictDebt
	// GatePlantNoHeapFix omits restoring heap order after advancing a tenant's TAT.
	GatePlantNoHeapFix
)

// GateConfig configures the per-tenant GCRA rate gate. Rate == 0 leaves the
// gate off; zero Burst and MaxStates select package defaults via WithDefaults.
type GateConfig struct {
	Rate      int64
	Burst     int64
	MaxStates int
	Plant     GatePlant
}

// On reports whether the rate gate is enabled (Rate > 0).
func (c GateConfig) On() bool { return c.Rate > 0 }

// WithDefaults returns a copy of c with zero Burst and MaxStates filled from defaults.
func (c GateConfig) WithDefaults() GateConfig {
	if c.Burst == 0 {
		c.Burst = DefaultGateBurst
	}
	if c.MaxStates == 0 {
		c.MaxStates = DefaultGateStates
	}
	return c
}

// Validate checks every bound in c and returns a joined error naming each
// invalid configuration key.
func (c GateConfig) Validate() error {
	var errs []error
	bad := func(key, format string, args ...any) {
		errs = append(errs, fmt.Errorf("%w: %s: %s", ErrConfig, key, fmt.Sprintf(format, args...)))
	}
	if c.Rate < 0 || c.Rate > MaxGateRate {
		bad("rate_gate.rate_per_s", "must be 0 (off) to %d, got %d", MaxGateRate, c.Rate)
	}
	if c.Burst < 1 || c.Burst > MaxGateBurst {
		bad("rate_gate.burst", "must be 1 to %d (0 means %d), got %d", MaxGateBurst, DefaultGateBurst, c.Burst)
	}
	if c.MaxStates < 1 || c.MaxStates > MaxGateStates {
		bad("rate_gate.max_tenants", "must be 1 to %d (0 means %d), got %d", MaxGateStates, DefaultGateStates, c.MaxStates)
	}
	return errors.Join(errs...)
}

// Emission returns the per-request GCRA emission interval in nanoseconds,
// rounded up so integer division never admits faster than Rate.
func (c GateConfig) Emission() Time {
	if c.Rate <= 0 {
		return 0
	}
	return (Second + c.Rate - 1) / c.Rate
}

// Tolerance returns the GCRA burst tolerance in nanoseconds: (Burst - 1) * Emission.
func (c GateConfig) Tolerance() Time {
	burst := c.Burst
	if c.Plant&GatePlantNoBurstBound != 0 {
		burst++
	}
	return (burst - 1) * c.Emission()
}

// Later returns t + d saturated at math.MaxInt64 when d > 0 would overflow.
func Later(t, d Time) Time {
	if d > 0 && t > math.MaxInt64-d {
		return math.MaxInt64
	}
	return t + d
}

type gateState struct {
	name string
	tat  Time
	idx  int
}

type gateStats struct {
	name     string
	arrivals int64
	allows   int64
	refused  [NumGateReasons]int64
}

type gateCounters struct {
	arrivals   int64
	allows     int64
	refused    [NumGateReasons]int64
	created    int64
	evicted    int64
	statesPeak int64
}

// Gate enforces a per-tenant GCRA rate limit in integer nanoseconds without
// timers. Every admitted tenant gets a theoretical arrival time (TAT) in the
// min-heap; once TAT <= now the debt is paid and the entry is evicted lazily
// in bounded work per arrival (up to GateEvictPerOp, plus one at MaxStates).
type Gate struct {
	cfg       GateConfig
	emission  Time
	tolerance Time
	states    map[string]*gateState
	heap      []*gateState
	free      []*gateState
	stats     map[string]*gateStats
	statsList []*gateStats
	other     *gateStats
	last      Time
	c         gateCounters
}

// NewGate validates cfg (after applying defaults) and constructs an enabled
// Gate. It returns an error if cfg.Rate <= 0.
func NewGate(cfg GateConfig) (*Gate, error) {
	cfg = cfg.WithDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if !cfg.On() {
		return nil, fmt.Errorf("%w: rate_gate.rate_per_s: a gate needs a rate above 0", ErrConfig)
	}
	return &Gate{cfg: cfg, emission: cfg.Emission(), tolerance: cfg.Tolerance(), states: make(map[string]*gateState),
		stats: make(map[string]*gateStats)}, nil
}

// Config returns the defaulted and validated configuration of g.
func (g *Gate) Config() GateConfig { return g.cfg }

// States returns the number of tenant states currently held in g's heap.
func (g *Gate) States() int { return len(g.heap) }

// Allow decides whether tenant may start one request at now. It lazily evicts
// up to GateEvictPerOp expired states (plus at most one more if a newcomer hits
// MaxStates) and refuses with GateRefusedCap when every held state carries debt.
func (g *Gate) Allow(now Time, tenant string) bool {
	now = max(now, g.last)
	g.last = now
	g.evict(now, GateEvictPerOp)
	st := g.statsFor(tenant)
	g.c.arrivals++
	st.arrivals++
	s := g.states[tenant]
	tat := now
	if s != nil {
		tat = max(s.tat, now)
	} else if len(g.heap) >= g.cfg.MaxStates && !g.evictOne(now) {
		return g.refuse(st, GateRefusedCap)
	}
	// A saturated TAT (MaxInt64) represents permanent debt near the end of time
	// and never reopens, even when now reaches MaxInt64.
	if s != nil && s.tat == math.MaxInt64 || tat-now > g.tolerance {
		return g.refuse(st, GateRefusedRate)
	}
	next := Later(tat, g.emission)
	if s == nil {
		g.insert(tenant, next)
	} else {
		s.tat = next
		// next >= s.tat (TAT never decreases), so the entry can only sink.
		if g.cfg.Plant&GatePlantNoHeapFix == 0 {
			g.down(s.idx)
		}
	}
	g.c.allows++
	st.allows++
	return true
}

func (g *Gate) refuse(st *gateStats, r GateReason) bool {
	g.c.refused[r]++
	st.refused[r]++
	return false
}

// Sweep evicts every tenant state whose debt has expired at or before now.
func (g *Gate) Sweep(now Time) {
	now = max(now, g.last)
	g.last = now
	g.evict(now, len(g.heap))
}

// Close drops all held tenant states, including those with unexpired debt, for
// clean shutdown.
func (g *Gate) Close() {
	for len(g.heap) > 0 {
		g.remove(0)
	}
}

func (g *Gate) evict(now Time, n int) {
	for range n {
		if !g.evictOne(now) {
			return
		}
	}
}

func (g *Gate) evictOne(now Time) bool {
	if len(g.heap) == 0 {
		return false
	}
	// Never evict a tenant that still carries debt or has a saturated TAT;
	// otherwise a flood of distinct tenant names could erase another tenant's debt.
	if (g.heap[0].tat > now || g.heap[0].tat == math.MaxInt64) && g.cfg.Plant&GatePlantEvictDebt == 0 {
		return false
	}
	g.remove(0)
	return true
}

func (g *Gate) insert(name string, tat Time) {
	var s *gateState
	if n := len(g.free); n > 0 {
		s = g.free[n-1]
		g.free[n-1] = nil
		g.free = g.free[:n-1]
	} else {
		s = &gateState{}
	}
	*s = gateState{name: name, tat: tat, idx: len(g.heap)}
	g.heap = append(g.heap, s)
	g.states[name] = s
	g.up(s.idx)
	g.c.created++
	g.c.statesPeak = max(g.c.statesPeak, int64(len(g.heap)))
}

func (g *Gate) remove(i int) {
	s := g.heap[i]
	last := len(g.heap) - 1
	g.swap(i, last)
	g.heap[last] = nil
	g.heap = g.heap[:last]
	if i < last {
		// The swapped tail element may belong either below or above index i.
		g.down(i)
		g.up(i)
	}
	delete(g.states, s.name)
	*s = gateState{}
	g.free = append(g.free, s)
	g.c.evicted++
}

func (g *Gate) less(i, j int) bool {
	a, b := g.heap[i], g.heap[j]
	if a.tat != b.tat {
		return a.tat < b.tat
	}
	return a.name < b.name
}

func (g *Gate) swap(i, j int) {
	g.heap[i], g.heap[j] = g.heap[j], g.heap[i]
	g.heap[i].idx = i
	g.heap[j].idx = j
}

func (g *Gate) up(i int) {
	for i > 0 {
		p := (i - 1) / 2
		if !g.less(i, p) {
			return
		}
		g.swap(i, p)
		i = p
	}
}

func (g *Gate) down(i int) {
	n := len(g.heap)
	for {
		l := 2*i + 1
		if l >= n {
			return
		}
		m := l
		if r := l + 1; r < n && g.less(r, l) {
			m = r
		}
		if !g.less(m, i) {
			return
		}
		g.swap(i, m)
		i = m
	}
}

func (g *Gate) statsFor(name string) *gateStats {
	if s, ok := g.stats[name]; ok {
		return s
	}
	if len(g.statsList) >= MaxTenantStats {
		if g.other == nil {
			g.other = g.stats[OtherTenant]
		}
		if g.other == nil {
			g.other = &gateStats{name: OtherTenant}
			g.stats[OtherTenant] = g.other
			g.statsList = append(g.statsList, g.other)
		}
		return g.other
	}
	s := &gateStats{name: name}
	g.stats[name] = s
	g.statsList = append(g.statsList, s)
	return s
}

// TAT returns the stored theoretical arrival time for tenant, or (0, false) if
// tenant has no active state.
func (g *Gate) TAT(tenant string) (Time, bool) {
	if s := g.states[tenant]; s != nil {
		return s.tat, true
	}
	return 0, false
}

// Refused returns the total number of requests refused across all reasons.
func (g *Gate) Refused() int64 {
	var n int64
	for _, v := range g.c.refused {
		n += v
	}
	return n
}

// GateTenantSnapshot holds one tenant's cumulative rate-gate counters.
type GateTenantSnapshot struct {
	Tenant   string
	Arrivals int64
	Allows   int64
	Refused  [NumGateReasons]int64
}

// RefusedTotal returns the sum of refusals for t across all GateReason values.
func (t GateTenantSnapshot) RefusedTotal() int64 {
	var n int64
	for _, v := range t.Refused {
		n += v
	}
	return n
}

// GateSnapshot is an immutable point-in-time copy of Gate's configuration,
// heap size, totals, and deterministically sorted per-tenant counters.
type GateSnapshot struct {
	On        bool
	Rate      int64
	Burst     int64
	MaxStates int64
	Emission  int64
	Tolerance int64
	States    obs.Gauge
	Arrivals  int64
	Allows    int64
	Refused   [NumGateReasons]int64
	Created   int64
	Evicted   int64
	PerTenant []GateTenantSnapshot
}

// RefusedTotal returns the sum of refusals across all GateReason values.
func (s GateSnapshot) RefusedTotal() int64 {
	var n int64
	for _, v := range s.Refused {
		n += v
	}
	return n
}

// Snapshot returns a deterministic copy of g's state with PerTenant sorted by name.
func (g *Gate) Snapshot() GateSnapshot {
	s := g.light()
	slices.SortFunc(s.PerTenant, func(a, b GateTenantSnapshot) int { return strings.Compare(a.Tenant, b.Tenant) })
	return s
}

func (g *Gate) light() GateSnapshot {
	s := GateSnapshot{On: true, Rate: g.cfg.Rate, Burst: g.cfg.Burst, MaxStates: int64(g.cfg.MaxStates), Emission: g.emission,
		Tolerance: g.tolerance, States: obs.Gauge{Value: int64(len(g.heap)), Peak: g.c.statesPeak}, Arrivals: g.c.arrivals,
		Allows: g.c.allows, Refused: g.c.refused, Created: g.c.created, Evicted: g.c.evicted}
	s.PerTenant = make([]GateTenantSnapshot, 0, len(g.statsList))
	for _, st := range g.statsList {
		s.PerTenant = append(s.PerTenant, GateTenantSnapshot{Tenant: st.name, Arrivals: st.arrivals, Allows: st.allows, Refused: st.refused})
	}
	return s
}

// Check verifies arrival/allow/refusal conservation, state cap and creation
// accounting, and per-tenant sum agreement on s.
func (s GateSnapshot) Check() error {
	if !s.On {
		if s.Arrivals != 0 || s.States.Value != 0 || s.States.Peak != 0 || len(s.PerTenant) != 0 {
			return fmt.Errorf("admission: a gate that is off reports %d arrivals and %d states", s.Arrivals, s.States.Value)
		}
		return nil
	}
	if err := obs.Conserve(obs.T("gate_arrivals", s.Arrivals), obs.T("gate_allows", s.Allows),
		obs.T("gate_refused_rate", s.Refused[GateRefusedRate]), obs.T("gate_refused_cap", s.Refused[GateRefusedCap])); err != nil {
		return err
	}
	if s.States.Value > s.MaxStates || s.States.Peak > s.MaxStates || s.States.Value > s.States.Peak {
		return fmt.Errorf("admission: %d gate states (peak %d), cap %d", s.States.Value, s.States.Peak, s.MaxStates)
	}
	if s.Created-s.Evicted != s.States.Value {
		return fmt.Errorf("admission: %d gate states created, %d evicted, %d held", s.Created, s.Evicted, s.States.Value)
	}
	var arrivals, allows int64
	var refused [NumGateReasons]int64
	for _, t := range s.PerTenant {
		if t.Arrivals != t.Allows+t.RefusedTotal() {
			return fmt.Errorf("admission: gate tenant %q: %d arrivals, %d allows, %d refusals", t.Tenant, t.Arrivals, t.Allows, t.RefusedTotal())
		}
		arrivals += t.Arrivals
		allows += t.Allows
		for r := range refused {
			refused[r] += t.Refused[r]
		}
	}
	if arrivals != s.Arrivals || allows != s.Allows || refused != s.Refused {
		return fmt.Errorf("admission: gate per-tenant sums (%d %d %v) differ from the totals (%d %d %v)", arrivals, allows, refused,
			s.Arrivals, s.Allows, s.Refused)
	}
	return nil
}

// Check verifies heap indices, heap ordering, index-map size, and counter
// conservation on g.
func (g *Gate) Check() error {
	for i, s := range g.heap {
		if s.idx != i || g.states[s.name] != s {
			return fmt.Errorf("admission: gate state %q at %d is indexed at %d", s.name, i, s.idx)
		}
		if i > 0 && g.less(i, (i-1)/2) && g.cfg.Plant&GatePlantNoHeapFix == 0 {
			return fmt.Errorf("admission: gate state %q is out of order", s.name)
		}
	}
	if len(g.states) != len(g.heap) {
		return fmt.Errorf("admission: %d gate states indexed, %d held", len(g.states), len(g.heap))
	}
	return g.light().Check()
}

// Quiesce verifies g's heap and counter invariants.
func (g *Gate) Quiesce() error { return g.Check() }
