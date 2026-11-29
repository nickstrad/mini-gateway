package e2e

import (
	"time"

	"github.com/nickstrad/mini-gateway/internal/sim"
)

const (
	steadyTenants   = 64
	steadyActive    = 4
	steadyPeriod    = time.Second
	// SteadyGate is the default simulated duration for the steady-state memory-bound test.
	SteadyGate = 30 * time.Second
	// SteadyLong is the extended soak duration for manual long steady-state runs.
	SteadyLong      = 300 * time.Second
	steadyPerTenant = 2
)

// SteadyGauges lists the internal state-table gauges sampled at the three steady-state checkpoints.
var SteadyGauges = []string{"admission tenant queues", "fairness tenant states", "fairness active tenants", "gate tenant states",
	"coalescer no-share entries", "clients connected", "engine timers pending", "pool connections open", "retries pending"}

// SteadyTolerance lists the maximum allowed drift for each gauge in SteadyGauges.
var SteadyTolerance = []int64{steadyActive, steadyActive, steadyActive, steadyActive, 1, steadyActive * steadyPerTenant, 2 * steadyActive * steadyPerTenant, 1, 1}

// FleetSteadySpec builds the single-instance rotating-tenant steady-state scenario
// that checks internal tables stay bounded across three evenly spaced sample points.
func FleetSteadySpec(length time.Duration) FleetSpec {
	sp := FleetSpec{Scenario: "fleet-steady-state", Arm: FleetArm{Instances: 1}, Budget: FleetBudget{Connections: 8 * FleetN, RatePerS: 3000, Max: 100},
		Edits:   map[string]any{"rate_gate.rate_per_s": 300 * FleetN, "rate_gate.burst": 4},
		Tenants: steadyTenants, Rows: fleetRows(), Service: fleetReadService(2 * time.Millisecond), Duration: length, Flush: 10 * time.Second}
	periods := int(length / steadyPeriod)
	for p := range periods {
		for k := range steadyActive * steadyPerTenant {
			tenant := (p*steadyActive + k/steadyPerTenant) % steadyTenants
			sp.Clients = append(sp.Clients, FleetClientSpec{Tenant: tenant, Pinned: true, Start: time.Duration(p)*steadyPeriod + time.Duration(k)*time.Millisecond,
				Until: time.Duration(p+1) * steadyPeriod, Think: 5 * time.Millisecond, Jitter: 5 * time.Millisecond, SQL: ownRead("a")})
		}
	}
	sp.FlushAt = SteadyPoints(length)
	sp.OnStart = func(r *FleetResult) {
		for _, at := range sp.FlushAt {
			r.Fleet.S.At(sim.Time(at), func() { r.Sizes = append(r.Sizes, steadySizes(r)) })
		}
	}
	return sp
}

// SteadyPoints returns the three sample times (L/3, 2L/3, L, each minus half a period)
// at which steady-state gauges are recorded and flushed.
func SteadyPoints(length time.Duration) []time.Duration {
	var out []time.Duration
	for i := 1; i <= 3; i++ {
		out = append(out, length*time.Duration(i)/3-steadyPeriod/2)
	}
	return out
}

func steadySizes(r *FleetResult) []int64 {
	e := r.Fleet.Proxies[0].Engine
	a := e.AdmissionSnapshot()
	c := e.CoalesceSnapshot()
	s := e.Snapshot()
	p, _ := e.PoolSnapshot()
	return []int64{a.Tenants.Value, a.Fair.States.Value, a.Fair.Active.Value, a.Gate.States.Value,
		c.NoShareAdded - c.NoShareExpired - c.NoShareEvicted, s.ClientsConnected.Value, s.TimersPending.Value, p.Open.Value, s.RetryPending.Value}
}

func checkSteady(r *FleetResult) error {
	if len(r.Sizes) != 3 {
		return failf("%d samples, want 3", len(r.Sizes))
	}
	a, b, c := r.Sizes[0], r.Sizes[1], r.Sizes[2]
	for i, name := range SteadyGauges {
		if d := c[i] - b[i]; d > SteadyTolerance[i] || -d > SteadyTolerance[i] {
			return failf("%s: %d, %d, %d at the three points; the last step %d is beyond the tolerance %d", name, a[i], b[i], c[i], d, SteadyTolerance[i])
		}
		if c[i] > a[i]+SteadyTolerance[i] && c[i]-b[i] > 0 && b[i]-a[i] > 0 {
			return failf("%s keeps growing: %d, %d, %d", name, a[i], b[i], c[i])
		}
	}
	served, _, _, _ := r.ClientTotals()
	if served == 0 {
		return failf("nothing served")
	}
	return nil
}
