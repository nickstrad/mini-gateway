package admission

import (
	"fmt"
	"math"
	"strings"
)

const (
	limitOpBytes = 3
	limitMaxOps  = 128
	limitUnit    = 5 * Millisecond
)

type limitOpKind uint8

const (
	lopUnder limitOpKind = iota
	lopOver
	lopErrorOver
	lopTimeout
	lopConn
	lopIgnore
	lopSent
	lopLeaseStart
	lopLeaseEnd
	lopRead
	lopAdvance
	lopToEnd
	numLimitOps
)

var limitOpNames = [numLimitOps]string{"under", "over", "error-over", "timeout", "conn", "ignore", "sent", "lease+", "lease-", "read", "advance", "to-end"}

type limitOp struct {
	kind limitOpKind
	arg  int
	dt   Time
}

func (o limitOp) String() string { return fmt.Sprintf("%s(%d)+%d", limitOpNames[o.kind], o.arg, o.dt) }

func decodeLimitOps(b []byte) []limitOp {
	n := min(len(b)/limitOpBytes, limitMaxOps)
	ops := make([]limitOp, 0, n)
	for i := range n {
		k, a, c := b[i*limitOpBytes], b[i*limitOpBytes+1], b[i*limitOpBytes+2]
		o := limitOp{kind: limitOpKind(k % byte(numLimitOps)), arg: int(a), dt: Time(c%64) * limitUnit}
		if c == 255 {
			o.kind, o.dt = lopToEnd, 0
		}
		ops = append(ops, o)
	}
	return ops
}

type limitModel struct {
	floor, ceiling, maxStep int
	threshold, interval     Time
	limit, start, lowest    int
	now                     Time
	lastDec                 Time
	hasDec                  bool
	atFloor                 Time
	sent, ended             int64
	incs, decs              int64
	decTimes                []Time
}

func newLimitModel(c LimitConfig) *limitModel {
	c = c.WithDefaults()
	return &limitModel{floor: c.Floor, ceiling: c.Ceiling, maxStep: c.MaxStep, threshold: c.Threshold, interval: c.MinInterval,
		limit: c.Ceiling, start: c.Ceiling, lowest: c.Ceiling}
}

func (m *limitModel) pass(now Time) {
	if now <= m.now {
		return
	}
	if m.floor < m.ceiling && m.limit == m.floor {
		m.atFloor += now - m.now
	}
	m.now = now
}

func (m *limitModel) down(now Time) {
	if m.hasDec && now-m.lastDec < m.interval {
		return
	}
	if m.limit <= m.floor {
		return
	}
	target := m.limit * 9 / 10
	if target >= m.limit {
		target = m.limit - 1
	}
	if m.limit-target > m.maxStep {
		target = m.limit - m.maxStep
	}
	if target < m.floor {
		target = m.floor
	}
	m.limit = target
	m.lastDec, m.hasDec = now, true
	m.decs++
	m.decTimes = append(m.decTimes, now)
	if m.limit < m.lowest {
		m.lowest = m.limit
	}
}

func (m *limitModel) up(inFlight int) {
	if m.limit >= m.ceiling {
		return
	}
	if inFlight*2 < m.limit {
		return
	}
	m.limit++
	m.incs++
}

type limitRun struct {
	cfg      LimitConfig
	l        *Limit
	m        *limitModel
	inFlight int
	trail    []string
}

func newLimitRun(cfg LimitConfig) (*limitRun, error) {
	l, err := NewLimit(cfg)
	if err != nil {
		return nil, err
	}
	return &limitRun{cfg: l.Config(), l: l, m: newLimitModel(cfg)}, nil
}

func (r *limitRun) at(now Time) Time {
	return max(now, r.m.now)
}

func (r *limitRun) apply(o limitOp, now Time) error {
	before := r.l.Snapshot()
	prevLimit := r.m.limit
	r.m.pass(now)
	if o.kind <= lopIgnore && r.l.Outstanding() == 0 {
		r.l.Sent(now)
		r.m.sent++
	}
	switch o.kind {
	case lopUnder:
		rtt := Time(o.arg) * r.cfg.Threshold / 255
		r.l.Sample(now, rtt, r.inFlight, o.arg%2 == 1)
		r.m.ended++
		r.m.up(r.inFlight)
	case lopOver:
		rtt := r.cfg.Threshold + 1 + Time(o.arg)*Millisecond
		r.l.Sample(now, rtt, r.inFlight, false)
		r.m.ended++
		r.m.down(now)
	case lopErrorOver:
		r.l.Sample(now, r.cfg.Threshold+1, r.inFlight, true)
		r.m.ended++
	case lopTimeout:
		r.l.Timeout(now)
		r.m.ended++
		r.m.down(now)
	case lopConn:
		r.l.ConnectionLost(now)
		r.m.ended++
		r.m.down(now)
	case lopIgnore:
		r.l.Ignore(now, NotSignal(o.arg%int(NumNotSignals)))
		r.m.ended++
	case lopSent:
		r.l.Sent(now)
		r.m.sent++
	case lopLeaseStart:
		r.inFlight = min(r.inFlight+1, r.cfg.Ceiling+4)
		r.l.Advance(now)
	case lopLeaseEnd:
		r.inFlight = max(r.inFlight-1, 0)
		r.l.Advance(now)
	default:
		r.l.Advance(now)
	}
	return r.verify(o, before, prevLimit)
}

func (r *limitRun) verify(o limitOp, before LimitSnapshot, prevLimit int) error {
	s := r.l.Snapshot()
	if err := s.Check(); err != nil {
		return fmt.Errorf("check: %w", err)
	}
	if s.Limit < int64(r.cfg.Floor) || s.Limit > int64(r.cfg.Ceiling) {
		return fmt.Errorf("claim bounds: limit %d outside [%d, %d]", s.Limit, r.cfg.Floor, r.cfg.Ceiling)
	}
	if int(s.Limit) != r.m.limit {
		return fmt.Errorf("limit %d, the model gives %d", s.Limit, r.m.limit)
	}
	if s.Lowest != int64(r.m.lowest) || s.TimeAtFloor != r.m.atFloor {
		return fmt.Errorf("lowest %d time at floor %d, the model gives %d and %d", s.Lowest, s.TimeAtFloor, r.m.lowest, r.m.atFloor)
	}
	if s.Lowest > before.Lowest {
		return fmt.Errorf("claim low water: lowest rose from %d to %d", before.Lowest, s.Lowest)
	}
	if s.Sent != r.m.sent || s.Sent-s.Outstanding != r.m.ended {
		return fmt.Errorf("sent %d outstanding %d, the model has %d sent and %d ended", s.Sent, s.Outstanding, r.m.sent, r.m.ended)
	}
	if s.Increases != r.m.incs || s.DecreasesTotal() != r.m.decs {
		return fmt.Errorf("%d increases and %d decreases, the model gives %d and %d", s.Increases, s.DecreasesTotal(), r.m.incs, r.m.decs)
	}
	step := s.Limit - int64(prevLimit)
	if step > 1 {
		return fmt.Errorf("claim governor: increase of %d in one completion", step)
	}
	if step == 1 && 2*int64(r.inFlight) < int64(prevLimit) {
		return fmt.Errorf("claim governor: increase with %d in flight at limit %d", r.inFlight, prevLimit)
	}
	if -step > int64(r.cfg.MaxStep) {
		return fmt.Errorf("claim governor: decrease of %d above the max step %d", -step, r.cfg.MaxStep)
	}
	if step < 0 && o.kind != lopOver && o.kind != lopTimeout && o.kind != lopConn {
		return fmt.Errorf("claim signals: %s lowered the limit", o)
	}
	if step > 0 && o.kind != lopUnder {
		return fmt.Errorf("claim signals: %s raised the limit", o)
	}
	if n := len(r.m.decTimes); n >= 2 && r.m.decTimes[n-1]-r.m.decTimes[n-2] < r.cfg.MinInterval {
		return fmt.Errorf("claim governor: decreases at %d and %d, interval %d", r.m.decTimes[n-2], r.m.decTimes[n-1], r.cfg.MinInterval)
	}
	return nil
}

func runLimitOps(cfg LimitConfig, ops []limitOp) (*limitRun, error) {
	r, err := newLimitRun(cfg)
	if err != nil {
		return nil, err
	}
	var now Time
	for i, o := range ops {
		if o.kind == lopToEnd {
			now = math.MaxInt64 - Time(o.arg)
		} else {
			now = Later(now, o.dt)
		}
		r.trail = append(r.trail, o.String())
		if err := r.apply(o, now); err != nil {
			return r, fmt.Errorf("op %d %s at %d: %w", i, o, now, err)
		}
	}
	return r, nil
}

func (r *limitRun) String() string {
	if r == nil {
		return ""
	}
	return strings.Join(r.trail, " ")
}

func limitFuzzConfigs(plant LimitPlant) []LimitConfig {
	return []LimitConfig{
		{Adaptive: true, Floor: 2, Ceiling: 8, Threshold: 20 * Millisecond, MaxStep: 8, MinInterval: 50 * Millisecond, Plant: plant},
		{Adaptive: true, Floor: 1, Ceiling: 3, Threshold: 20 * Millisecond, MaxStep: 1, MinInterval: 5 * Millisecond, Plant: plant},
		{Adaptive: true, Floor: 3, Ceiling: 40, Threshold: 20 * Millisecond, MaxStep: 2, MinInterval: 30 * Millisecond, Plant: plant},
		{Adaptive: true, Floor: 4, Ceiling: 4, Threshold: 20 * Millisecond, MaxStep: 4, MinInterval: 10 * Millisecond, Plant: plant},
	}
}
