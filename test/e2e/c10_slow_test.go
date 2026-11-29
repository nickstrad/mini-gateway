package e2e

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

const (
	slowSQL           = "SELECT pg_sleep(0.5)"
	slowStatement     = 500 * time.Millisecond
	slowConns         = 20
	slowClients       = 40
	slowSteps         = 2
	slowRun           = 30 * time.Second
	slowQueueWait     = 60 * time.Second
	slowStatementCap  = 5 * time.Second
	slowAboveTheSleep = time.Second
	slowFastClients   = 12
	slowFastSteps     = 100
	slowFastFrom      = 8 * time.Second
	slowDefaultsRun   = 14 * time.Second
	slowDefaultsSlow  = 8
	slowDefaultsSteps = 8
)

type slowRunResult struct {
	run      *SimRun
	mid      admission.LimitSnapshot
	final    admission.LimitSnapshot
	makespan time.Duration
	ok, shed int
	other    []string
}

// slowSpec builds a 20-connection slow-read scenario with a 60s queue interval
// and wait so queue shedding does not mask the limit's floor vs. ceiling makespan.
func slowSpec(name string, threshold time.Duration) Spec {
	sp := Spec{Name: name, Tenants: 4, Conns: slowConns, QueueCap: 1024, Rows: clientRows(1), Duration: slowRun, Pool: corePool(nil),
		Timeouts: proxy.Timeouts{Statement: slowStatementCap, QueueWait: slowQueueWait, LimitThreshold: threshold},
		Admission: admission.Config{Rule: admission.RuleTimeout, Interval: admission.Time(slowQueueWait), Target: admission.Time(slowQueueWait / 2),
			TenantCapacity: 1024},
		Limit: admission.LimitConfig{Adaptive: true}}
	for c := range slowClients {
		st := make([]Step, slowSteps)
		for i := range st {
			st[i] = Step{SQL: slowSQL}
		}
		sp.Clients = append(sp.Clients, Script{Tenant: c % sp.Tenants, Steps: st})
	}
	return sp
}

// slowDefaultsSpec runs BinaryDefaults (capping only pool.idle_timeout for
// post-run drain) with distinct 500ms reads so the coalescer cannot merge them,
// followed by fast SELECTs at slowFastFrom to exercise limit recovery.
func slowDefaultsSpec(t *testing.T) Spec {
	t.Helper()
	d, err := BinaryDefaults()
	if err != nil {
		t.Fatal(err)
	}
	p := *d.Pool
	p.IdleTimeout = min(p.IdleTimeout, LimitDefaultsIdle)
	sp := Spec{Name: "limit-slow-defaults", Tenants: 4, Conns: d.Connections, QueueCap: d.QueueCap, Rows: clientRows(1), Duration: slowDefaultsRun,
		Pool: &p, Reset: d.Reset, Reseed: d.Reseed, Timeouts: d.Timeouts, Admission: d.Admission, Fairness: d.Fairness, Limit: d.Limit,
		Coalesce: d.Coalesce, KeyScope: d.KeyScope, Retry: d.Retry}
	for c := range slowDefaultsSlow {
		st := make([]Step, slowDefaultsSteps)
		for i := range st {
			st[i] = Step{SQL: fmt.Sprintf("SELECT pg_sleep(0.5%03d)", c*slowDefaultsSteps+i)}
		}
		sp.Clients = append(sp.Clients, Script{Tenant: c % sp.Tenants, Steps: st})
	}
	for c := range slowFastClients {
		st := make([]Step, slowFastSteps)
		for i := range st {
			st[i] = Step{SQL: "SELECT " + itoa(1+c*slowFastSteps+i)}
		}
		sp.Clients = append(sp.Clients, Script{Tenant: c % sp.Tenants, Start: slowFastFrom, Steps: st})
	}
	return sp
}

// runSlow executes sp in two legs, snapshotting the limit at mid before running
// to sp.Duration so callers can check both mid-run floor state and post-drain recovery.
func runSlow(sp Spec, seed int64, mid time.Duration) (slowRunResult, error) {
	r, err := BuildSim(sp, seed, SimOptions{})
	if err != nil {
		return slowRunResult{}, err
	}
	w := r.World
	r.Clients = make([]ClientResult, len(sp.Clients))
	for i, sc := range sp.Clients {
		newSimClient(w.S, w.Net, w.Proxy.Addr(), w.Cfg.Options, i, sc, &r.Clients[i]).start()
	}
	out := slowRunResult{run: r}
	if err := w.S.RunFor(mid); err != nil {
		return out, err
	}
	out.mid = w.Proxy.Engine.AdmissionSnapshot().Limit
	if err := w.S.RunFor(sp.Duration - mid); err != nil {
		return out, err
	}
	if err := w.Proxy.Finish(); err != nil {
		return out, err
	}
	out.final = w.Proxy.Engine.AdmissionSnapshot().Limit
	r.Engine = w.Proxy.Engine.Snapshot()
	if err := w.S.Err(); err != nil {
		return out, err
	}
	if err := r.Engine.Check(); err != nil {
		return out, err
	}
	for i, c := range r.Clients {
		end := sp.Clients[i].Start
		for _, e := range c.Elapsed {
			end += e
		}
		out.makespan = max(out.makespan, end)
		for _, st := range c.Steps {
			switch {
			case slices.Equal(st, errTokens("53M01")):
				out.shed++
			case len(st) > 0 && st[len(st)-1] == "ZI" && !HasToken(st, "E:"):
				out.ok++
			default:
				out.other = append(out.other, fmt.Sprint(st))
			}
		}
	}
	return out, nil
}

// runSlowTwice runs sp twice on seed to verify the replay law (bit-identical
// simulator digests) and Engine.Quiesce.
func runSlowTwice(t *testing.T, sp Spec, seed int64, mid time.Duration) slowRunResult {
	t.Helper()
	replay := fmt.Sprintf("REPLAY: go test ./test/e2e -run '^TestScenarioLimitSlow' -seed=%d -count=1 (scenario %s)", seed, sp.Name)
	a, err := runSlow(sp, seed, mid)
	if err != nil {
		t.Fatalf("%v\n%s", err, replay)
	}
	b, err := runSlow(sp, seed, mid)
	if err != nil {
		t.Fatalf("second run: %v\n%s", err, replay)
	}
	if a.run.World.S.Digests() != b.run.World.S.Digests() {
		t.Fatalf("replay law: digests differ\n%s", replay)
	}
	if err := a.run.World.Proxy.Engine.Quiesce(); err != nil {
		t.Fatalf("steady state: %v\n%s", err, replay)
	}
	return a
}

// TestScenarioLimitSlowStatementsHoldTheLimitAtItsFloorUnlessTheThresholdIsAboveThem
// proves that a workload whose statements all exceed limit.threshold pins the
// limit at its floor for the rest of the run, while raising limit.threshold
// above the statement time keeps the limit at its ceiling and cuts makespan by
// at least 4x.
func TestScenarioLimitSlowStatementsHoldTheLimitAtItsFloorUnlessTheThresholdIsAboveThem(t *testing.T) {
	t.Parallel()
	statements := slowClients * slowSteps
	for _, seed := range limitHeavySeedList(t) {
		floor := runSlowTwice(t, slowSpec("limit-slow-floor", 0), seed, slowRun/2)
		l := floor.final
		t.Logf("seed %d, default threshold: limit %d..%d, lowest %d, at floor %v of the first %v, %d decreases, %d increases, makespan %v", seed,
			l.Floor, l.Ceiling, l.Lowest, time.Duration(floor.mid.TimeAtFloor), slowRun/2, l.DecreasesTotal(), l.Increases, floor.makespan)
		if l.Threshold >= int64(slowStatement) || l.Ceiling != slowConns || l.Floor >= l.Ceiling {
			t.Fatalf("seed %d: the default limit does not frame the case: %+v", seed, l)
		}
		if l.SamplesUnder != 0 || l.SamplesOver != int64(statements) || l.Increases != 0 || l.Lowest != l.Floor || l.Limit != l.Floor ||
			floor.mid.Limit != l.Floor || l.Decreases[admission.CauseLatency] == 0 {
			t.Fatalf("seed %d: statements slower than the threshold did not hold the limit at its floor: mid %d, %+v", seed, floor.mid.Limit, l)
		}
		if floor.ok != statements || len(floor.other) != 0 {
			t.Fatalf("seed %d: %d ok of %d, other %v", seed, floor.ok, statements, floor.other)
		}
		if held := time.Duration(l.TimeAtFloor - floor.mid.TimeAtFloor); held < slowRun-slowRun/2 {
			t.Fatalf("seed %d: the limit spent %v of the last %v at its floor", seed, held, slowRun-slowRun/2)
		}
		ceiling := runSlowTwice(t, slowSpec("limit-slow-ceiling", slowAboveTheSleep), seed, slowRun/2)
		c := ceiling.final
		t.Logf("seed %d, threshold %v: lowest %d of %d, %d decreases, makespan %v", seed, slowAboveTheSleep, c.Lowest, c.Ceiling, c.DecreasesTotal(),
			ceiling.makespan)
		if c.SamplesOver != 0 || c.SamplesUnder != int64(statements) || c.DecreasesTotal() != 0 || c.Lowest != c.Ceiling || c.Limit != c.Ceiling {
			t.Fatalf("seed %d: with the threshold above the statement time the limit left its ceiling: %+v", seed, c)
		}
		atCeilingRun := time.Duration(statements/slowConns+1) * slowStatement
		if ceiling.ok != statements || ceiling.makespan > atCeilingRun || 4*ceiling.makespan > floor.makespan {
			t.Fatalf("seed %d: at the ceiling %d ok of %d in %v (bound %v; at the floor %v)", seed, ceiling.ok, statements, ceiling.makespan,
				atCeilingRun, floor.makespan)
		}
	}
}

// TestScenarioLimitSlowStatementsUnderTheShippedDefaultsShedAndTheLimitRecovers
// proves that under the shipped binary defaults, distinct slow statements drive
// the limit to its floor and trigger queue-rule 53M01 sheds without hanging any
// request, and that subsequent fast statements return the limit to its ceiling.
func TestScenarioLimitSlowStatementsUnderTheShippedDefaultsShedAndTheLimitRecovers(t *testing.T) {
	if testing.Short() {
		t.Skip("limit scenarios run in the full suite and the sweep")
	}
	t.Parallel()
	for _, seed := range limitHeavySeedList(t) {
		sp := slowDefaultsSpec(t)
		r := runSlowTwice(t, sp, seed, slowFastFrom)
		m, l := r.mid, r.final
		snap := r.run.World.Proxy.Engine.AdmissionSnapshot()
		t.Logf("seed %d, shipped defaults: limit %d..%d threshold %v; at %v limit %d (%d over, %d under); %d ok, %d shed; final limit %d, %d increases, at floor %v",
			seed, l.Floor, l.Ceiling, time.Duration(l.Threshold), slowFastFrom, m.Limit, m.SamplesOver, m.SamplesUnder, r.ok, r.shed, l.Limit,
			l.Increases, time.Duration(l.TimeAtFloor))
		if l.Threshold >= int64(slowStatement) || l.Floor >= l.Ceiling {
			t.Fatalf("seed %d: the shipped defaults do not frame the case: %+v", seed, l)
		}
		if m.Limit != l.Floor || m.SamplesUnder != 0 || m.SamplesOver == 0 || m.Increases != 0 {
			t.Fatalf("seed %d: under slow statements only the limit is not at its floor: %+v", seed, m)
		}
		if len(r.other) != 0 || r.ok+r.shed != slowDefaultsSlow*slowDefaultsSteps+slowFastClients*slowFastSteps {
			t.Fatalf("seed %d: a request had no answer or a wrong one: %d ok, %d shed, other %v", seed, r.ok, r.shed, r.other)
		}
		if r.shed == 0 || snap.Shed[admission.ReasonRule] != int64(r.shed) {
			t.Fatalf("seed %d: the queue rule did not shed the slow backlog: %d shed, %+v", seed, r.shed, snap.Shed)
		}
		if l.Limit != l.Ceiling || l.Increases < l.Ceiling-l.Floor || l.SamplesUnder == 0 {
			t.Fatalf("seed %d: the limit did not recover once statements were fast: %+v", seed, l)
		}
	}
}
