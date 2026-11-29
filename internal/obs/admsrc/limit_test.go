package admsrc_test

import (
	"testing"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/admsrc"
)

func limitBusy(t *testing.T) *admission.Queues {
	t.Helper()
	q := fairBusy(t)
	l, err := admission.NewLimit(admission.LimitConfig{Adaptive: true, Floor: 1, Ceiling: 2, Threshold: admission.Millisecond, MinInterval: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !q.SetAdaptive(l) {
		t.Fatal("SetAdaptive")
	}
	now := 4 * admission.Millisecond
	for _, f := range []func(){
		func() { q.LimitSample(now, 2*admission.Millisecond, false) },
		func() { q.LimitSample(now+1, 0, false) },
		func() { q.LimitTimeout(now + 2) },
		func() { q.LimitConnectionLost(now + 3) },
		func() { q.LimitIgnore(now+4, admission.NotSignalClient) },
		func() { q.LimitSample(now+5, 2*admission.Millisecond, true) },
	} {
		q.LimitSent(now)
		f()
	}
	q.LimitSent(now + 6)
	q.Sweep(now + 10*admission.Millisecond)
	return q
}

// TestLimitAndGateCountersMoveAndConserveThroughTheMapping proves admsrc
// exports every adaptive-limit and rate-gate metric with conserved totals,
// per-tenant detail rows, and Degraded status when at the floor.
func TestLimitAndGateCountersMoveAndConserveThroughTheMapping(t *testing.T) {
	q := limitBusy(t)
	g, err := admission.NewGate(admission.GateConfig{Rate: 10, Burst: 1})
	if err != nil {
		t.Fatal(err)
	}
	g.Allow(0, "a")
	g.Allow(0, "a")
	g.Allow(0, "b")
	snap := func() admission.Snapshot {
		s := q.Snapshot()
		s.Gate = g.Snapshot()
		return s
	}
	if err := snap().Check(); err != nil {
		t.Fatal(err)
	}
	c := obs.NewCollector(obs.Config{Instance: "i", Detail: true})
	if err := c.Register(admsrc.Source(snap)); err != nil {
		t.Fatal(err)
	}
	s, err := c.Publish()
	if err != nil {
		t.Fatal(err)
	}
	v := func(m string, l obs.Labels) int64 { return s.Value(obs.ComponentAdmission, m, l) }
	none := obs.Labels{}
	if v("limit_adaptive", none) != 1 || v("limit", none) != v("limit_ceiling", none)-1 || v("limit_floor", none) != 1 || v("limit_at_floor", none) != 1 {
		t.Fatalf("limit %d ceiling %d floor %d at floor %d", v("limit", none), v("limit_ceiling", none), v("limit_floor", none), v("limit_at_floor", none))
	}
	ended := v("limit_signals", obs.Labels{Outcome: "under"}) + v("limit_signals", obs.Labels{Outcome: "over"}) +
		v("limit_signals", obs.Labels{Outcome: "timeout"}) + v("limit_signals", obs.Labels{Outcome: "connection"})
	for _, r := range []string{"error-reply", "client", "shutdown"} {
		ended += v("limit_not_signal", obs.Labels{Reason: r})
	}
	if v("limit_statements", none) != ended+v("limit_outstanding", none) || v("limit_outstanding", none) != 1 {
		t.Fatalf("statements %d, ended %d, outstanding %d", v("limit_statements", none), ended, v("limit_outstanding", none))
	}
	if v("limit_increases", none)-v("limit_decrease_steps", none) != v("limit", none)-v("limit_ceiling", none) || v("limit_decreases", obs.Labels{Reason: "latency"}) != 1 {
		t.Fatalf("increases %d, decrease steps %d", v("limit_increases", none), v("limit_decrease_steps", none))
	}
	if v("limit_held", obs.Labels{Reason: "floor"}) == 0 || v("limit_lowest", none) != 1 || v("limit_reversals", none) == 0 || v("limit_time_at_floor", none) == 0 {
		t.Fatalf("held floor %d lowest %d reversals %d time at floor %d", v("limit_held", obs.Labels{Reason: "floor"}), v("limit_lowest", none),
			v("limit_reversals", none), v("limit_time_at_floor", none))
	}
	if v("gate_arrivals", none) != 3 || v("gate_allows", none)+v("gate_refused", obs.Labels{Reason: "rate"})+v("gate_refused", obs.Labels{Reason: "cap"}) != 3 {
		t.Fatalf("gate arrivals %d allows %d", v("gate_arrivals", none), v("gate_allows", none))
	}
	if v("tenant_gate_refused", obs.Labels{Tenant: "a", Reason: "rate"}) != 1 || v("tenant_gate_allows", obs.Labels{Tenant: "b"}) != 1 || v("gate_states", none) != 2 {
		t.Fatal("per-tenant gate rows")
	}
	var rule obs.Rule
	for _, r := range admsrc.HealthRules() {
		if r.Name == admsrc.CheckLimit {
			rule = r
		}
	}
	if st, why := rule.Check(s); st != obs.StateDegraded {
		t.Fatalf("at the floor: %v %s", st, why)
	}
}

// TestLimitHealthIsOKAboveTheFloorAndWhenFloorEqualsCeiling proves the limit
// health rule reports Degraded only when Floor < Ceiling and the limit reaches Floor.
func TestLimitHealthIsOKAboveTheFloorAndWhenFloorEqualsCeiling(t *testing.T) {
	for _, cfg := range []admission.LimitConfig{{Adaptive: true, Floor: 1, Ceiling: 2}, {Adaptive: true, Floor: 2, Ceiling: 2}} {
		q := fairBusy(t)
		l, _ := admission.NewLimit(cfg)
		q.SetAdaptive(l)
		q.LimitSent(5 * admission.Millisecond)
		q.LimitTimeout(5 * admission.Millisecond)
		s := collect(t, q, false)
		var st obs.State
		for _, r := range admsrc.HealthRules() {
			if r.Name == admsrc.CheckLimit {
				st, _ = r.Check(s)
			}
		}
		atFloor := cfg.Floor < cfg.Ceiling
		if atFloor != (st == obs.StateDegraded) {
			t.Fatalf("%+v: limit %d, health %v", cfg, l.Limit(), st)
		}
	}
}
