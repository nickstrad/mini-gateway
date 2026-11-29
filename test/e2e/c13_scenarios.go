package e2e

import (
	"fmt"
	"time"

	"github.com/nickstrad/mini-gateway/internal/sim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
)

const (
	stormPerInstance = 100
	stormBudget      = 24
	stormRate        = 3000
	stormMax         = 120
	coldBudget       = 96
	coldRate         = 30
	coldMax          = 120
	DialWindow       = time.Second
	fleetRowClients  = 1024
)

func ownRead(k string) func(int, int) []string {
	return func(c, _ int) []string { return []string{read(c%fleetRowClients, k)} }
}

func fleetRows() []fakepg.Row {
	rows := clientRows(fleetRowClients)
	return append(rows, fakepg.Row{Key: "hot", Value: "h"}, fakepg.Row{Key: "slow", Value: "s"})
}

func fleetReadService(d time.Duration) fakepg.Service {
	return fakepg.Service{PerKind: []fakepg.KindTime{{Kind: fakepg.KindRead, Time: d}}}
}

func FleetStormSpec(arm FleetArm) FleetSpec {
	sp := FleetSpec{Scenario: "fleet-storm", Arm: arm, Budget: FleetBudget{Connections: stormBudget, RatePerS: stormRate, Max: stormMax},
		Tenants: 4, Rows: fleetRows(), Service: fleetReadService(20 * time.Millisecond), Duration: 6 * time.Second, Fake: 1024, Flush: 2 * time.Second}
	n := stormPerInstance * FleetN
	for i := range n {
		sp.Clients = append(sp.Clients, FleetClientSpec{Tenant: i % 4, Start: time.Duration(i%50) * 100 * time.Microsecond, Count: 2,
			Think: 10 * time.Millisecond, SQL: ownRead("a"), Vanish: true})
	}
	for i := range n {
		sp.Clients = append(sp.Clients, FleetClientSpec{Tenant: i % 4, Start: 2*time.Second + time.Duration(i%50)*time.Millisecond, Count: 2,
			Think: 5 * time.Millisecond, SQL: ownRead("b")})
	}
	return sp
}

func FleetColdStartSpec(arm FleetArm) FleetSpec {
	sp := FleetSpec{Scenario: "fleet-cold-start", Arm: arm, Budget: FleetBudget{Connections: coldBudget, RatePerS: coldRate, Max: coldMax},
		Edits: map[string]any{"pool.max_connecting": 32, "limit.floor": coldBudget / FleetN}, Tenants: 4, Rows: fleetRows(), Service: fleetReadService(200 * time.Millisecond),
		Duration: 4 * time.Second}
	for i := range coldBudget {
		sp.Clients = append(sp.Clients, FleetClientSpec{Tenant: i % 4, Count: 12, SQL: ownRead("a")})
	}
	return sp
}

func DialBound(n, perInstance int, w time.Duration) int {
	return n * (int(w*time.Duration(perInstance)/time.Second) + 1)
}

func checkFleetConfigTookEffect(r *FleetResult) error {
	want := r.Spec.Budget.Connections / FleetN
	if r.Spec.Arm.Undivided {
		want = r.Spec.Budget.Connections
	}
	for i, h := range r.Fleet.Proxies {
		c := h.Engine.Config()
		if c.Connections != want {
			return failf("instance %d pool cap %d, want the share %d", i, c.Connections, want)
		}
		if got := r.Files[i].Instance; got != fmt.Sprintf("sim-%d", i+1) {
			return failf("instance %d id %q", i, got)
		}
	}
	return nil
}

func checkFleetBound(r *FleetResult) error {
	if err := checkFleetConfigTookEffect(r); err != nil {
		return err
	}
	peak, _ := r.Fleet.Peak()
	budget := int64(r.Spec.Budget.Connections)
	if peak > budget {
		return failf("fleet connections peaked at %d, above the fleet budget %d", peak, budget)
	}
	if s := r.Fleet.Fake.Snapshot(); s.Sessions.Peak > budget {
		return failf("the database saw %d sessions at once, above the fleet budget %d", s.Sessions.Peak, budget)
	}
	served, _, _, _ := r.ClientTotals()
	if served == 0 || len(r.Dials) == 0 {
		return failf("nothing served (%d) or dialled (%d)", served, len(r.Dials))
	}
	return nil
}

func checkFleetStorm(r *FleetResult) error {
	if err := checkFleetBound(r); err != nil {
		return err
	}
	peak, _ := r.Fleet.Peak()
	if peak != int64(r.Spec.Budget.Connections) {
		return failf("the fleet never reached its budget (peak %d of %d): the storm did not exercise the bound", peak, r.Spec.Budget.Connections)
	}
	late := 0
	for i, c := range r.Clients {
		if r.Spec.Clients[i].Start >= 2*time.Second {
			late += c.Count(OutcomeServed)
		}
	}
	if late == 0 {
		return failf("no request of the reconnection wave was served: goodput did not return")
	}
	return nil
}

func checkFleetDialRate(r *FleetResult) error {
	if err := checkFleetBound(r); err != nil {
		return err
	}
	per := r.Spec.Budget.RatePerS / FleetN
	bound := DialBound(FleetN, per, DialWindow)
	if got := MaxInWindow(sortedTimes(r.Dials), DialWindow); got > bound {
		return failf("%d fleet dials in one %s window, above %d (N x (window x rate/N + 1))", got, DialWindow, bound)
	}
	return nil
}

func FleetDialPeak(r *FleetResult) int { return MaxInWindow(sortedTimes(r.Dials), DialWindow) }

func at(d time.Duration) sim.Time { return sim.Time(d) }

func FleetScenarioNames() []string {
	return []string{"fleet-storm", "fleet-cold-start", "fleet-hot-key-strict", "fleet-hot-key-relaxed", "fleet-kill",
		"fleet-rolling-restart", "fleet-fair-spread", "fleet-fair-pinned", "fleet-gate-spread", "fleet-gate-pinned", "fleet-stall",
		"fleet-results"}
}
