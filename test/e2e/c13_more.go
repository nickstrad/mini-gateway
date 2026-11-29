package e2e

import (
	"fmt"
	"slices"
	"time"

	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
	"github.com/nickstrad/mini-gateway/internal/sim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
)

const (
	hotPerInstance  = 20
	fleetHotService = 100 * time.Millisecond
	// HotKeySQL is the identical read statement sent by all clients in hot-key scenarios.
	HotKeySQL = "SELECT v FROM kv WHERE k = 'hot'"

	killBudget  = 12
	killService = 20 * time.Millisecond
	killClients = 48
	killThink   = 80 * time.Millisecond
	killJitter  = 40 * time.Millisecond
	killRehome  = 500 * time.Millisecond
	// KillAt is the virtual time when the fleet-kill scenario abruptly kills one instance.
	KillAt = 4 * time.Second
	// RestartAt is the virtual time when the fleet-kill scenario restarts the killed instance.
	RestartAt    = 8 * time.Second
	killDuration = 12 * time.Second
	// KillBandLow is the lower bound (% of fleet capacity) for surviving goodput after a kill.
	KillBandLow = 55
	// KillBandHigh is the upper bound (% of fleet capacity) for surviving goodput after a kill.
	KillBandHigh = 67
	rollBudget   = 12
	rollClients  = 30
	rollThink    = 40 * time.Millisecond
	rollRehome   = time.Second
	rollService  = 10 * time.Millisecond
	rollFirst    = 2 * time.Second
	rollEvery    = 3 * time.Second
	rollRestart  = 1500 * time.Millisecond
	rollDuration = 12 * time.Second
	fairBudget   = 6
	fairService  = 20 * time.Millisecond
	fairHeavy    = 24
	fairLight    = 6
	fairDuration = 6 * time.Second
	fairThink    = 5 * time.Millisecond
	// HeavyTenant is the tenant index generating heavy load in fleet-fair and fleet-gate scenarios.
	HeavyTenant   = 3
	gateFleetRate = 30
	gateBurst     = 2
	// GateWindow is the sliding window duration used to check per-tenant gate rates.
	GateWindow    = time.Second
	stallFrom     = 2 * time.Second
	stallTo       = 4 * time.Second
	stallExtra    = 300 * time.Millisecond
	stallDuration = 10 * time.Second
	resultClients = 12
	resultOps     = 20
)

// FleetHotKeySpec builds the 3-instance hot-key coalescing scenario for join mode "strict" or "relaxed".
func FleetHotKeySpec(join string, arm FleetArm) FleetSpec {
	sp := FleetSpec{Scenario: "fleet-hot-key-" + join, Arm: arm, Budget: FleetBudget{Connections: 12, RatePerS: 3000, Max: 100},
		Edits: map[string]any{"coalesce.join": join}, Tenants: 4, Rows: fleetRows(),
		Service:  fakepg.Service{PerKey: []fakepg.KeyTime{{Key: "hot", Time: fleetHotService}}},
		Duration: 2 * time.Second, Flush: 2 * time.Second}
	for i := range hotPerInstance * FleetN {
		sp.Clients = append(sp.Clients, FleetClientSpec{Tenant: i % 4, Start: 100*time.Millisecond + time.Duration(i)*10*time.Microsecond,
			Count: 1, SQL: func(int, int) []string { return []string{HotKeySQL} }})
	}
	return sp
}

// HotReads counts how many times fakepg executed HotKeySQL in r.
func HotReads(r *FleetResult) int {
	n := 0
	for _, s := range r.Fleet.Fake.StatementLog() {
		if s.Kind == fakepg.KindRead && s.Text == HotKeySQL {
			n++
		}
	}
	return n
}

func checkFleetHotKey(r *FleetResult) error {
	if err := checkFleetConfigTookEffect(r); err != nil {
		return err
	}
	served, _, _, _ := r.ClientTotals()
	if served != len(r.Spec.Clients) {
		return failf("%d of %d hot-key readers served", served, len(r.Spec.Clients))
	}
	if n, bound := HotReads(r), HotBound(r); n > bound || n < 1 {
		return failf("%d database reads of the hot key across %d coalescers, want 1 to %d", n, len(r.Fleet.Proxies), bound)
	}
	return nil
}

// HotBound returns the upper bound on hot-key database reads for r: N with relaxed
// joins and 2*N with strict joins (where a held flight promotes once the leader ends).
func HotBound(r *FleetResult) int {
	per := 1
	if r.Spec.Edits["coalesce.join"] == "strict" {
		per = 2
	}
	return per * len(r.Fleet.Proxies)
}

// FleetKillSpec builds the 3-instance instance-kill scenario at ~80% fleet load,
// killing instance 2 at KillAt and restarting it at RestartAt when kill is true.
func FleetKillSpec(arm FleetArm, kill bool) FleetSpec {
	sp := FleetSpec{Scenario: "fleet-kill", Arm: arm, Budget: FleetBudget{Connections: killBudget, RatePerS: 3000, Max: 100},
		Tenants: 4, Rows: fleetRows(), Service: fleetReadService(killService), Duration: killDuration, Flush: 2 * time.Second}
	for i := range killClients {
		sp.Clients = append(sp.Clients, FleetClientSpec{Tenant: i % 4, Start: time.Duration(i) * time.Millisecond, Until: killDuration,
			Think: killThink - killJitter/2, Jitter: killJitter, SQL: ownRead("a"), Reconnect: true, Rehome: killRehome})
	}
	if kill {
		sp.Events = []FleetEvent{{At: KillAt, Kind: EventKill, Instance: FleetN - 1}, {At: RestartAt, Kind: EventRestart, Instance: FleetN - 1}}
	}
	return sp
}

// KillCapacity returns the fleet's theoretical read capacity (ops/s) for the kill scenario.
func KillCapacity() float64 { return float64(killBudget) / killService.Seconds() }

// Goodput counts operations in r served with completion time in [from, to).
func Goodput(r *FleetResult, from, to time.Duration) int {
	n := 0
	for _, c := range r.Clients {
		for _, op := range c.Ops {
			if op.Outcome == OutcomeServed && op.Done >= sim.Time(from) && op.Done < sim.Time(to) {
				n++
			}
		}
	}
	return n
}

// Outcomes counts operations in r with the given outcome and completion time in [from, to).
func Outcomes(r *FleetResult, outcome string, from, to time.Duration) int {
	n := 0
	for _, c := range r.Clients {
		for _, op := range c.Ops {
			if op.Outcome == outcome && op.Done >= sim.Time(from) && op.Done < sim.Time(to) {
				n++
			}
		}
	}
	return n
}

// KillNumbers summarizes goodput, shedding, cuts, queue waits, and connection peak for a fleet-kill run.
type KillNumbers struct {
	Before, After, Restarted, Control int
	AfterPct, BeforePct               int
	Sheds, Cut                        int
	MaxWait                           time.Duration
	WaitBound                         time.Duration
	Peak                              int64
}

func killWindows() (before, after, restarted [2]time.Duration) {
	return [2]time.Duration{2 * time.Second, KillAt}, [2]time.Duration{KillAt + time.Second, RestartAt},
		[2]time.Duration{RestartAt + time.Second, killDuration}
}

func perSecond(n int, w [2]time.Duration) float64 { return float64(n) / (w[1] - w[0]).Seconds() }

// KillMeasure computes the window goodput, survivor shedding, and queue-wait metrics
// comparing a kill run r against its no-kill control run.
func KillMeasure(r, control *FleetResult) KillNumbers {
	b, a, re := killWindows()
	k := KillNumbers{Before: Goodput(r, b[0], b[1]), After: Goodput(r, a[0], a[1]), Restarted: Goodput(r, re[0], re[1]),
		Control: Goodput(control, re[0], re[1]), Sheds: Outcomes(r, "53M01", a[0], a[1]), Cut: Outcomes(r, OutcomeCut, KillAt, KillAt+time.Second) + Outcomes(r, OutcomeCrossed, KillAt, KillAt+time.Second)}
	k.AfterPct = int(100 * perSecond(k.After, a) / KillCapacity())
	k.BeforePct = int(100 * perSecond(k.Before, b) / KillCapacity())
	k.Peak, _ = r.Fleet.Peak()
	for i, h := range r.Fleet.Proxies {
		if i == FleetN-1 {
			continue
		}
		q := h.Engine.Snapshot().QueueWait
		if q.Count > 0 {
			k.MaxWait = max(k.MaxWait, time.Duration(q.Max))
		}
		k.WaitBound = max(k.WaitBound, time.Duration(h.Engine.Config().AdmissionConfig().Interval))
	}
	return k
}

func checkFleetKill(r, control *FleetResult) error {
	if err := checkFleetBound(r); err != nil {
		return err
	}
	k := KillMeasure(r, control)
	switch {
	case k.BeforePct < 70:
		return failf("before the kill the fleet served %d%% of its capacity, below the 80%% load", k.BeforePct)
	case k.AfterPct < KillBandLow || k.AfterPct > KillBandHigh:
		return failf("after the kill goodput is %d%% of the fleet's capacity, outside the band %d%% to %d%%", k.AfterPct, KillBandLow, KillBandHigh)
	case k.Sheds == 0:
		return failf("the survivors shed nothing after the kill: they queued instead")
	case k.MaxWait > k.WaitBound:
		return failf("a survivor served a request that waited %s, above its rule's bound %s", k.MaxWait, k.WaitBound)
	case k.Cut == 0:
		return failf("the kill cut no request in flight: it did not hit the instance under load")
	case 10*k.Restarted < 9*k.Control:
		return failf("after the restart goodput %d is below 90%% of the control run's %d", k.Restarted, k.Control)
	}
	return nil
}

// FleetRollingSpec builds the 3-instance rolling-restart scenario that drains and
// restarts each instance in turn under mixed single-query and transactional load.
func FleetRollingSpec(arm FleetArm) FleetSpec {
	sp := FleetSpec{Scenario: "fleet-rolling-restart", Arm: arm, Budget: FleetBudget{Connections: rollBudget, RatePerS: 3000, Max: 100},
		Tenants: 4, Rows: fleetRows(), Service: fleetReadService(rollService), Duration: rollDuration}
	for i := range rollClients {
		sp.Clients = append(sp.Clients, FleetClientSpec{Tenant: i % 4, Start: time.Duration(i) * time.Millisecond, Until: rollDuration,
			Think: rollThink / 2, Jitter: rollThink, SQL: mixedSQL, Reconnect: true, Rehome: rollRehome})
	}
	for i := range FleetN {
		at := rollFirst + time.Duration(i)*rollEvery
		sp.Events = append(sp.Events, FleetEvent{At: at, Kind: EventDrain, Instance: i}, FleetEvent{At: at + rollRestart, Kind: EventRestart, Instance: i})
	}
	return sp
}

// RollNumbers summarizes client outcomes, engine cuts, drain refusals, and drain durations
// across a rolling-restart run.
type RollNumbers struct {
	Served, Cut, Refused, TimedOut, Other int
	EngineCut                             int64
	DrainRefused, DrainTimedOut           int64
	Exits                                 []time.Duration
}

// RollMeasure aggregates client and engine drain metrics from a rolling-restart FleetResult.
func RollMeasure(r *FleetResult) RollNumbers {
	var n RollNumbers
	n.Served, n.Cut, n.Refused, n.Other = r.ClientTotals()
	t := r.EngineSum()
	n.EngineCut = t.ReqCut + t.TxCut
	n.DrainRefused, n.DrainTimedOut = t.DrainRefused, t.DrainTimedOut
	for i := range r.Drained {
		n.Exits = append(n.Exits, r.Drained[i].Sub(r.Signalled[i]))
	}
	return n
}

func checkFleetRolling(r *FleetResult) error {
	if err := checkFleetBound(r); err != nil {
		return err
	}
	n := RollMeasure(r)
	bound := r.Fleet.Proxies[0].Engine.Config().Timeouts.DrainBound()
	switch {
	case len(r.Drained) != FleetN:
		return failf("%d of %d drains ended", len(r.Drained), FleetN)
	case n.Cut != 0 || n.EngineCut != 0:
		return failf("rolling restart with drain cut %d requests (clients) and %d (engines)", n.Cut, n.EngineCut)
	case n.DrainRefused == 0 || n.Refused == 0:
		return failf("no request was refused fast during the drains (engines %d, clients %d)", n.DrainRefused, n.Refused)
	case n.Served == 0:
		return failf("nothing served")
	}
	for _, d := range n.Exits {
		if d > bound {
			return failf("an instance exited %s after its drain began, above the bound %s", d, bound)
		}
	}
	return nil
}

func checkDrainOffCuts(r *FleetResult) error {
	n := RollMeasure(r)
	if n.EngineCut == 0 {
		return failf("the plain stop cut nothing")
	}
	return nil
}

// FleetFairSpec builds the 3-instance fairness scenario with HeavyTenant either
// spread across all instances (pinned=false) or pinned to instance 0 (pinned=true).
func FleetFairSpec(arm FleetArm, pinned bool) FleetSpec {
	sp := FleetSpec{Scenario: "fleet-fair", Arm: arm, Budget: FleetBudget{Connections: fairBudget, RatePerS: 3000, Max: 100},
		Tenants: 4, Rows: fleetRows(), Service: fleetReadService(fairService), Duration: fairDuration, Flush: 2 * time.Second}
	for i := range fairHeavy + 3*fairLight {
		tenant, pin := i%3, false
		if i < fairHeavy {
			tenant, pin = HeavyTenant, pinned
		}
		sp.Clients = append(sp.Clients, FleetClientSpec{Tenant: tenant, Pinned: pin, Start: time.Duration(i) * time.Millisecond, Until: fairDuration,
			Think: fairThink, SQL: ownRead("a")})
	}
	return sp
}

// TenantShare returns the number of operations served for tenant and across all tenants in r.
func TenantShare(r *FleetResult, tenant int) (served, all int) {
	for i, c := range r.Clients {
		n := c.Count(OutcomeServed)
		all += n
		if r.Spec.Clients[i].Tenant == tenant {
			served += n
		}
	}
	return
}

// TenantP99 returns the 99th-percentile operation latency for served requests of tenant in r.
func TenantP99(r *FleetResult, tenant int) time.Duration {
	var lat []time.Duration
	for i, c := range r.Clients {
		if r.Spec.Clients[i].Tenant != tenant {
			continue
		}
		for _, op := range c.Ops {
			if op.Outcome == OutcomeServed {
				lat = append(lat, time.Duration(op.Done-op.Start))
			}
		}
	}
	if len(lat) == 0 {
		return 0
	}
	slices.Sort(lat)
	return lat[(len(lat)*99)/100]
}

// FleetGateSpec builds the 3-instance per-tenant rate-gate scenario with HeavyTenant
// either spread across all instances or pinned to instance 0.
func FleetGateSpec(arm FleetArm, pinned bool) FleetSpec {
	sp := FleetFairSpec(arm, pinned)
	sp.Scenario = "fleet-gate"
	sp.Edits = map[string]any{"rate_gate.rate_per_s": gateFleetRate, "rate_gate.burst": gateBurst}
	sp.Gate = proxysim.TenantName(HeavyTenant)
	sp.Flush = GateWindow
	sp.Duration = 4 * time.Second
	for i := range sp.Clients {
		sp.Clients[i].Until = sp.Duration
	}
	return sp
}

// GateBound returns the maximum requests allowed in window w across instances each
// configured with perInstance tokens/s and gateBurst burst capacity.
func GateBound(perInstance int64, instances int, w time.Duration) int64 {
	return int64(instances) * (perInstance*int64(w)/int64(time.Second) + gateBurst)
}

// FleetAllowedPeak returns the highest number of gate allows across all instances in any window w.
func FleetAllowedPeak(r *FleetResult, w time.Duration) int {
	var all []sim.Time
	for _, ts := range r.Allows {
		all = append(all, ts...)
	}
	return MaxInWindow(sortedTimes(all), w)
}

func checkFleetGate(r *FleetResult) error {
	if err := checkFleetConfigTookEffect(r); err != nil {
		return err
	}
	used := 0
	for _, ts := range r.Allows {
		if len(ts) > 0 {
			used++
		}
	}
	per := int64(gateFleetRate / FleetN)
	if r.Spec.Arm.Undivided {
		per = gateFleetRate
	}
	fleet := GateBound(gateFleetRate/FleetN, FleetN, GateWindow)
	if got := int64(FleetAllowedPeak(r, GateWindow)); got > fleet {
		return failf("the gate allowed %d requests of %s in one %s window across the fleet, above rate x W + N x burst = %d", got, r.Spec.Gate,
			GateWindow, fleet)
	}
	if got := int64(FleetAllowedPeak(r, GateWindow)); used > 0 && got > GateBound(per, used, GateWindow) {
		return failf("allowed %d in one window over %d instances, above their bound %d", got, used, GateBound(per, used, GateWindow))
	}
	return nil
}

// FleetStallSpec builds the 3-instance backend-stall scenario verifying that each
// instance's adaptive limit drops during the stall and recovers to its ceiling afterward.
func FleetStallSpec(arm FleetArm) FleetSpec {
	sp := FleetSpec{Scenario: "fleet-stall", Arm: arm, Budget: FleetBudget{Connections: 12, RatePerS: 3000, Max: 100},
		Edits: map[string]any{"queue.interval": "500ms"}, Tenants: 4, Rows: fleetRows(),
		Service:  fakepg.Service{PerKind: []fakepg.KindTime{{Kind: fakepg.KindRead, Time: 5 * time.Millisecond}}, Stalls: []fakepg.Stall{{From: sim.Time(stallFrom), To: sim.Time(stallTo), Extra: stallExtra}}},
		Duration: stallDuration, Limits: true, Flush: 2 * time.Second}
	for i := range 30 {
		sp.Clients = append(sp.Clients, FleetClientSpec{Tenant: i % 4, Start: time.Duration(i) * time.Millisecond, Until: stallDuration,
			Think: 10 * time.Millisecond, SQL: ownRead("a")})
	}
	return sp
}

func checkFleetStall(r *FleetResult) error {
	if err := checkFleetBound(r); err != nil {
		return err
	}
	for i, h := range r.Fleet.Proxies {
		ceil := h.Engine.AdaptiveLimit().Snapshot().Ceiling
		if r.LimitLow[i] >= ceil {
			return failf("instance %d's limit never fell below its ceiling %d in the stall", i, ceil)
		}
		if r.Ceiling[i] == 0 {
			return failf("instance %d's limit never returned to its ceiling %d", i, ceil)
		}
	}
	if r.LimitSum > r.Ceilings {
		return failf("the limits summed to %d, above their ceilings %d", r.LimitSum, r.Ceilings)
	}
	return nil
}

// FleetResultsSpec builds the 3-instance result-equivalence scenario comparing
// reads, writes, and multi-statement transactions through the fleet against direct fakepg.
func FleetResultsSpec(arm FleetArm) FleetSpec {
	sp := FleetSpec{Scenario: "fleet-results", Arm: arm, Budget: FleetBudget{Connections: 12, RatePerS: 3000, Max: 100},
		Tenants: 4, Rows: fleetRows(), Service: fleetReadService(time.Millisecond), Duration: 4 * time.Second, Flush: 2 * time.Second}
	for i := range resultClients {
		sp.Clients = append(sp.Clients, FleetClientSpec{Tenant: i % 4, Start: time.Duration(i) * time.Millisecond, Count: resultOps,
			Think: 5 * time.Millisecond, SQL: fleetResultSQL})
	}
	return sp
}

func fleetResultSQL(c, op int) []string {
	v := fmt.Sprintf("c%d-%d", c, op)
	switch op % 3 {
	case 0:
		return []string{update(c, "a", v)}
	case 1:
		return []string{read(c, "a")}
	}
	return []string{"BEGIN", update(c, "b", v), read(c, "b"), read(c, "a"), "COMMIT"}
}

func checkFleetResultsEqual(proxied, direct *FleetResult) error {
	if err := checkFleetConfigTookEffect(proxied); err != nil {
		return err
	}
	for i := range proxied.Clients {
		a, b := proxied.Clients[i].Ops, direct.Clients[i].Ops
		if len(a) != len(b) || len(a) != resultOps {
			return failf("client %d: %d operations through the fleet, %d direct, want %d", i, len(a), len(b), resultOps)
		}
		for k := range a {
			if a[k].Outcome != b[k].Outcome || a[k].Rows != b[k].Rows || a[k].Outcome != OutcomeServed {
				return failf("client %d op %d: fleet %s %q, direct %s %q", i, k, a[k].Outcome, a[k].Rows, b[k].Outcome, b[k].Rows)
			}
		}
	}
	return checkFleetTransactions(proxied)
}

func checkFleetTransactions(r *FleetResult) error {
	committed := 0
	for _, tx := range r.Fleet.Fake.TransactionLog() {
		if tx.Outcome == fakepg.TxCommitted {
			committed++
		}
	}
	want := 0
	for _, c := range r.Clients {
		for _, op := range c.Ops {
			if op.Outcome == OutcomeServed && op.Steps > 1 {
				want++
			}
		}
	}
	if want == 0 || committed < want {
		return failf("%d transactions committed at the database for %d served", committed, want)
	}
	backends := map[int64]int64{}
	for _, st := range r.Fleet.Fake.StatementLog() {
		if st.TxID == 0 {
			continue
		}
		if b, ok := backends[st.TxID]; ok && b != st.Backend {
			return failf("transaction %d ran on backends %d and %d", st.TxID, b, st.Backend)
		}
		backends[st.TxID] = st.Backend
	}
	return nil
}
