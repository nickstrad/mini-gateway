package enginesrc_test

import (
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

func healthOf(t *testing.T, s proxy.Snapshot, rules []obs.Rule) obs.Health {
	t.Helper()
	c := obs.NewCollector(obs.Config{Instance: "i"})
	if err := c.Register(enginesrc.Source(func() proxy.Snapshot { return s }, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Publish(); err != nil {
		t.Fatal(err)
	}
	var tbl obs.HealthTable
	for _, r := range rules {
		if err := tbl.Add(r); err != nil {
			t.Fatal(err)
		}
	}
	return c.Health(&tbl)
}

// TestDrainingHealthIsDegradedWithItsReason proves DrainRule reports OK when idle
// and Degraded with the 53M05 refusal reason while engine.draining is true.
func TestDrainingHealthIsDegradedWithItsReason(t *testing.T) {
	for _, draining := range []bool{false, true} {
		h := healthOf(t, proxy.Snapshot{Draining: draining}, enginesrc.HealthRules())
		want := obs.StateOK
		if draining {
			want = obs.StateDegraded
		}
		if h.State != want {
			t.Fatalf("draining %v: %s, want %s", draining, h.State, want)
		}
		body := string(h.AppendJSON(nil))
		if draining && !strings.Contains(body, `"draining"`) || draining && !strings.Contains(body, "draining: new work is refused 53M05") {
			t.Fatalf("draining body %s", body)
		}
	}
}

// TestDrainingHealthNeedsItsRule proves HealthRules includes DrainRule and omitting
// it leaves a draining instance reporting OK.
func TestDrainingHealthNeedsItsRule(t *testing.T) {
	var without []obs.Rule
	for _, r := range enginesrc.HealthRules() {
		if r.Name != enginesrc.CheckDraining {
			without = append(without, r)
		}
	}
	if len(without) != len(enginesrc.HealthRules())-1 {
		t.Fatal("the draining rule is not in HealthRules")
	}
	if h := healthOf(t, proxy.Snapshot{Draining: true}, without); h.State != obs.StateOK {
		t.Fatalf("without the rule a draining instance reads %s", h.State)
	}
}

// TestDrainGaugesExportTheClasses proves enginesrc maps drain request outcomes,
// cuts, and client phase gauges to their labeled metrics.
func TestDrainGaugesExportTheClasses(t *testing.T) {
	s := proxy.Snapshot{DrainRequests: 9, DrainServed: 4, DrainRefused: 2, DrainTimedOut: 1, DrainCut: 1, DrainOther: 1, ReqCut: 1, TxCut: 2}
	s.ClientsByPhase[1] = 3
	c := obs.NewCollector(obs.Config{Instance: "i"})
	if err := c.Register(enginesrc.Source(func() proxy.Snapshot { return s }, nil)); err != nil {
		t.Fatal(err)
	}
	snap, err := c.Collect()
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		metric string
		l      obs.Labels
		want   int64
	}{{"drain_requests", obs.Labels{}, 9}, {"drain_outcomes", obs.Labels{Outcome: "served"}, 4}, {"drain_outcomes", obs.Labels{Outcome: "refused_fast"}, 2},
		{"drain_outcomes", obs.Labels{Outcome: "timed_out"}, 1}, {"drain_outcomes", obs.Labels{Outcome: "cut"}, 1},
		{"cut", obs.Labels{Outcome: "transaction"}, 2}, {"clients_by_phase", obs.Labels{Mode: "idle"}, 3}} {
		if v := snap.Value(obs.ComponentEngine, w.metric, w.l); v != w.want {
			t.Errorf("%s %+v = %d, want %d", w.metric, w.l, v, w.want)
		}
	}
}
