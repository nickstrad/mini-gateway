package admission

import (
	"fmt"
	"math"
	"strings"
)

const (
	gateOpBytes = 3
	gateMaxOps  = 160
	gateTenants = 5
	gateUnit    = Millisecond
)

type gateOpKind uint8

const (
	gopArrive gateOpKind = iota
	gopSweep
	gopToEnd
	numGateOps
)

type gateOp struct {
	kind   gateOpKind
	tenant int
	dt     Time
	arg    int
}

func (o gateOp) String() string {
	switch o.kind {
	case gopSweep:
		return fmt.Sprintf("sweep+%d", o.dt)
	case gopToEnd:
		return fmt.Sprintf("to-end(%d)", o.arg)
	}
	return fmt.Sprintf("t%d+%d", o.tenant, o.dt)
}

func decodeGateOps(b []byte) []gateOp {
	n := min(len(b)/gateOpBytes, gateMaxOps)
	ops := make([]gateOp, 0, n)
	for i := range n {
		k, a, c := b[i*gateOpBytes], b[i*gateOpBytes+1], b[i*gateOpBytes+2]
		o := gateOp{tenant: int(a) % gateTenants, arg: int(a), dt: gateStep(c)}
		switch {
		case k == 255:
			o.kind, o.dt = gopToEnd, 0
		case k%16 == 15:
			o.kind = gopSweep
		}
		ops = append(ops, o)
	}
	return ops
}

func gateStep(c byte) Time {
	switch {
	case c < 128:
		return Time(c%32) * gateUnit
	case c < 250:
		return Time(c-128) * 10 * gateUnit
	}
	return Time(c-249) * 3600 * Second
}

type gateModel struct {
	emission, tolerance Time
	cap                 int
	tat                 [gateTenants]Time
	seen                [gateTenants]bool
	allowed             [gateTenants][]Time
}

func newGateModel(c GateConfig) *gateModel {
	c = c.WithDefaults()
	t := (Second + c.Rate - 1) / c.Rate
	return &gateModel{emission: t, tolerance: (c.Burst - 1) * t, cap: c.MaxStates}
}

func (m *gateModel) live(now Time) int {
	n := 0
	for i, v := range m.tat {
		if m.seen[i] && (v > now || v == math.MaxInt64) {
			n++
		}
	}
	return n
}

func (m *gateModel) arrive(now Time, tenant int) (bool, GateReason) {
	tat, ok := m.tat[tenant], m.seen[tenant]
	saturated := ok && tat == math.MaxInt64
	if !ok || tat <= now && !saturated {
		if m.live(now) >= m.cap {
			return false, GateRefusedCap
		}
		tat = now
	}
	if saturated || tat-now > m.tolerance {
		return false, GateRefusedRate
	}
	m.seen[tenant] = true
	if tat > math.MaxInt64-m.emission {
		m.tat[tenant] = math.MaxInt64
	} else {
		m.tat[tenant] = tat + m.emission
	}
	m.allowed[tenant] = append(m.allowed[tenant], now)
	return true, 0
}

type gateRun struct {
	cfg   GateConfig
	g     *Gate
	m     *gateModel
	trail []string
}

func runGateOps(cfg GateConfig, ops []gateOp) (*gateRun, error) {
	g, err := NewGate(cfg)
	if err != nil {
		return nil, err
	}
	r := &gateRun{cfg: g.Config(), g: g, m: newGateModel(cfg)}
	var now Time
	for i, o := range ops {
		if o.kind == gopToEnd {
			now = max(now, math.MaxInt64-Time(o.arg%4)*r.m.emission)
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

func (r *gateRun) apply(o gateOp, now Time) error {
	if o.kind == gopSweep {
		r.g.Sweep(now)
		if got, want := r.g.States(), r.m.live(now); got != want {
			return fmt.Errorf("after a sweep %d states, %d tenants carry debt", got, want)
		}
		return r.verify(now)
	}
	name := gateTenant(o.tenant)
	before := r.g.Snapshot()
	got := r.g.Allow(now, name)
	want, why := r.m.arrive(now, o.tenant)
	if got != want {
		return fmt.Errorf("gate %v for %s, the reference model gives %v", got, name, want)
	}
	after := r.g.Snapshot()
	if !want && after.Refused[why] != before.Refused[why]+1 {
		return fmt.Errorf("refusal reason %v not counted: %v then %v", why, before.Refused, after.Refused)
	}
	if after.Evicted-before.Evicted > GateEvictPerOp+1 {
		return fmt.Errorf("one arrival evicted %d states", after.Evicted-before.Evicted)
	}
	if tat, ok := r.g.TAT(name); want && (!ok || tat != r.m.tat[o.tenant]) {
		return fmt.Errorf("%s theoretical arrival time %d, the model gives %d", name, tat, r.m.tat[o.tenant])
	}
	return r.verify(now)
}

func (r *gateRun) verify(now Time) error {
	if err := r.g.Check(); err != nil {
		return fmt.Errorf("check: %w", err)
	}
	if n := r.g.States(); n < r.m.live(now) || n > r.cfg.MaxStates {
		return fmt.Errorf("%d states held, %d tenants carry debt, cap %d", n, r.m.live(now), r.cfg.MaxStates)
	}
	for i, times := range r.m.allowed {
		if err := gateWindowBound(times, r.m.emission, r.cfg.Burst); err != nil {
			return fmt.Errorf("claim window for %s: %w", gateTenant(i), err)
		}
	}
	return nil
}

func gateTenant(i int) string { return "t" + string(rune('a'+i)) }

func gateWindowBound(times []Time, emission Time, burst int64) error {
	n := len(times)
	for i := 0; i < n; i++ {
		j := n - 1
		w := times[j] - times[i]
		if int64(j-i+1) > w/emission+burst {
			return fmt.Errorf("%d allowed in a window of %dns (emission %d, burst %d)", j-i+1, w, emission, burst)
		}
	}
	return nil
}

func (r *gateRun) String() string {
	if r == nil {
		return ""
	}
	return strings.Join(r.trail, " ")
}

func gateFuzzConfigs(plant GatePlant) []GateConfig {
	return []GateConfig{
		{Rate: 100, Burst: 1, MaxStates: 2, Plant: plant},
		{Rate: 50, Burst: 3, MaxStates: 3, Plant: plant},
		{Rate: 1000, Burst: 4, MaxStates: 2, Plant: plant},
		{Rate: 7, Burst: 2, MaxStates: 5, Plant: plant},
	}
}
