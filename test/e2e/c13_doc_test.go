package e2e

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/config"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

const (
	// FleetDocPath is the repository-relative path of the generated fleet guarantees table.
	FleetDocPath = "docs/fleet-guarantees.md"
	fleetDocSeed = 1
)

var (
	fleetDocOut    = flag.String("fleet-doc-out", "", "write docs/fleet-guarantees.md into this folder")
	updateFleetDoc = flag.Bool("update-fleet-doc", false, "rewrite docs/fleet-guarantees.md")
)

type docRow struct {
	Guarantee, AtN, Why, Scenario, Measured string
}

type docRuns struct {
	mu   sync.Mutex
	runs map[string]*FleetResult
	errs []error
}

func (d *docRuns) run(name, dir string, spec FleetSpec) {
	r, err := RunFleet(spec, fleetDocSeed, dir, "")
	d.mu.Lock()
	defer d.mu.Unlock()
	if err != nil {
		d.errs = append(d.errs, fmt.Errorf("%s: %w", name, err))
		return
	}
	d.runs[name] = r
}

func runDocScenarios(t *testing.T) map[string]*FleetResult {
	specs := map[string]FleetSpec{
		"storm": FleetStormSpec(FleetArm{}), "storm-undivided": FleetStormSpec(FleetArm{Name: "undivided", Undivided: true}),
		"cold": FleetColdStartSpec(FleetArm{}), "cold-undivided": FleetColdStartSpec(FleetArm{Name: "undivided", Undivided: true}),
		"hot-strict": FleetHotKeySpec("strict", FleetArm{}), "hot-relaxed": FleetHotKeySpec("relaxed", FleetArm{}),
		"hot-one-strict": FleetHotKeySpec("strict", FleetArm{Name: "one", Instances: 1}), "hot-one-relaxed": FleetHotKeySpec("relaxed", FleetArm{Name: "one", Instances: 1}),
		"hot-off": FleetHotKeySpec("relaxed", FleetArm{Name: "coalesce-off", Edits: map[string]any{"coalesce.mode": "off"}}),
		"kill":    FleetKillSpec(FleetArm{}, true), "kill-control": FleetKillSpec(FleetArm{Name: "control"}, false),
		"roll": FleetRollingSpec(FleetArm{}), "roll-off": FleetRollingSpec(FleetArm{Name: "drain-off", DrainOff: true}),
		"fair-spread": FleetFairSpec(FleetArm{}, false), "fair-pinned": FleetFairSpec(FleetArm{Name: "pinned"}, true),
		"gate-spread": FleetGateSpec(FleetArm{}, false), "gate-pinned": FleetGateSpec(FleetArm{Name: "pinned"}, true),
		"gate-undivided": FleetGateSpec(FleetArm{Name: "undivided", Undivided: true}, false),
		"stall":          FleetStallSpec(FleetArm{}), "results": FleetResultsSpec(FleetArm{}), "results-direct": FleetResultsSpec(FleetArm{Name: "direct", Direct: true}),
		"retry": FleetRetrySpec(FleetArm{}), "retry-undivided": FleetRetrySpec(FleetArm{Name: "undivided", Undivided: true}),
	}
	d := &docRuns{runs: map[string]*FleetResult{}}
	tmp := t.TempDir()
	var wg sync.WaitGroup
	sem := make(chan struct{}, fleetDocParallel)
	for name, spec := range specs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			dir := ""
			if name == "storm" {
				dir = tmp
			}
			d.run(name, dir, spec)
		}()
	}
	wg.Wait()
	if len(d.errs) > 0 {
		t.Fatal(d.errs)
	}
	return d.runs
}

const fleetDocParallel = 4

func perInstanceKeys(t *testing.T) []docRow {
	b, err := FleetStormSpec(FleetArm{}).fleetJSON(0)
	if err != nil {
		t.Fatal(err)
	}
	f, err := config.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	n := f.Fleet.Instances
	key := func(k string, v int64, rule string) docRow {
		return docRow{Guarantee: "`" + k + "` (per instance, not divided)", AtN: rule,
			Why: "Each instance bounds itself with its own copy; nothing is shared between instances", Scenario: "configuration",
			Measured: fmt.Sprintf("%d per instance, %d over %d instances", v, v*int64(n), n)}
	}
	bound := func(k string, v int64, unit, rule string) docRow {
		r := key(k, v, rule)
		r.Measured = fmt.Sprintf("%d %s on every instance; a bound on each one, not a fleet total", v, unit)
		return r
	}
	return []docRow{
		key("pool.max_connecting", int64(f.Pool.MaxConnecting), "**Multiplies**: at most N x the value dial at once"),
		key("queue.capacity", int64(f.Queue.Capacity), "**Multiplies**: the fleet queues at most N x the value"),
		key("limits.max_clients", int64(f.Limits.MaxClients), "**Multiplies**: the fleet accepts at most N x the value"),
		key("limits.max_startup", int64(f.Limits.MaxStartup), "**Multiplies**: at most N x the value in startup"),
		key("coalesce.max_flights", int64(f.Coalesce.MaxFlights), "**Multiplies**; the per-key bound weakens to N reads (row above)"),
		bound("coalesce.max_waiters", int64(f.Coalesce.MaxWaiters), "waiters per flight", "**Survives** per flight; flights are per instance"),
		bound("coalesce.max_reply_bytes", f.Coalesce.MaxReplyBytes, "bytes per shared reply", "**Survives**: a bound per shared reply"),
		key("retry.bucket_cap", f.Retry.BucketCap, "**Multiplies**: the fleet can bank N x cap of credit"),
		key("rate_gate.burst", admission.DefaultGateBurst, "**Multiplies**: the fleet allows N x burst at once (the default burst when the gate is set)"),
		key("limit.floor", int64(f.Limit.Floor), "**Survives** per instance; the sum of floors is N x the value"),
		bound("limit.max_step", int64(f.Limit.MaxStep), "per decrease of the limit", "**Survives**: a bound per decrease, per instance"),
	}
}

func fleetDocRows(t *testing.T, runs map[string]*FleetResult) []docRow {
	storm, cold := runs["storm"], runs["cold"]
	peak, _ := storm.Fleet.Peak()
	upeak, _ := runs["storm-undivided"].Fleet.Peak()
	var per []string
	for _, h := range storm.Fleet.Proxies {
		p, _ := h.Engine.PoolSnapshot()
		per = append(per, fmt.Sprint(p.OpenPlusConnecting.Peak))
	}
	kill := KillMeasure(runs["kill"], runs["kill-control"])
	roll, rollOff := RollMeasure(runs["roll"]), RollMeasure(runs["roll-off"])
	var exit time.Duration
	for _, e := range roll.Exits {
		exit = max(exit, e)
	}
	ss, sa := TenantShare(runs["fair-spread"], HeavyTenant)
	ps, pa := TenantShare(runs["fair-pinned"], HeavyTenant)
	stall := runs["stall"]
	results := runs["results"]
	ops := 0
	for _, c := range results.Clients {
		ops += len(c.Ops)
	}
	bound := proxy.DefaultTimeouts().DrainBound()
	rows := []docRow{
		{"Hard cap on database connections", "**Multiplies** (at most N x the per-instance pool); the fleet bound holds because every pool is set from `fleet.backend_connections` / N",
			"Each instance caps itself; nothing is shared", "fleet-storm: 300 clients connect at once, spread i mod 3, then 300 reconnect (cancel connections are outside the cap and counted apart)",
			fmt.Sprintf("budget %d; fleet open + connecting peak %d (exact, every event); per instance %s; the database's open connections, less cancel connections, held to the budget at every event: peak %d, sessions peak %d; pooled plus cancel connections peak %d of fleet.backend_max_connections %d; undivided arm %d",
				stormBudget, peak, strings.Join(per, "/"), storm.Fleet.Fake.Snapshot().ConnsOpen.Peak, storm.Fleet.Fake.Snapshot().Sessions.Peak, storm.Fleet.PeakWithCancels(), stormMax, upeak)},
		{"Connection creation rate", "**Multiplies**; divided by N in config (`fleet.connect_rate_per_s` / N per instance)", "Each instance paces its own dials",
			"fleet-cold-start: 96 clients on empty pools, 200 ms reads", fmt.Sprintf("busiest %s: %d fleet dials, bound N x (window x rate/N + 1) = %d; undivided arm %d",
				DialWindow, FleetDialPeak(cold), DialBound(FleetN, coldRate/FleetN, DialWindow), FleetDialPeak(runs["cold-undivided"]))},
		{"One read per hot key", "**Weakens**: with connections spread over all N, a burst inside one flight's lifetime costs at most 2 reads per instance (2N) with strict join, where a held flight is promoted, and 1 per instance (N) with relaxed join",
			"Flights are per instance", "fleet-hot-key: 60 identical reads within 0.6 ms, connections spread evenly over 3",
			fmt.Sprintf("database reads: relaxed %d (N=1: %d), strict %d (N=1: %d); coalescer off %d", HotReads(runs["hot-relaxed"]), HotReads(runs["hot-one-relaxed"]),
				HotReads(runs["hot-strict"]), HotReads(runs["hot-one-strict"]), HotReads(runs["hot-off"]))},
		{"Queue-wait bound (both rules, LIFO)", "**Survives**", "Each instance bounds its own queues",
			"every 3-instance scenario; shown for the survivors of fleet-kill", fmt.Sprintf("largest served queue wait %s, the rule's bound %s", kill.MaxWait, kill.WaitBound)},
		{"Fair share between tenants", "**Survives** when tenants are spread evenly; **weakens** when a tenant's connections land on one instance",
			"Shares are computed among the tenants active on one instance", "fleet-fair: a heavy tenant (24 clients) against 3 light tenants (6 each), spread or pinned to one instance",
			fmt.Sprintf("heavy tenant's share of the fleet's replies: spread %d/%d (p99 %s), pinned %d/%d (p99 %s)", ss, sa, TenantP99(runs["fair-spread"], HeavyTenant),
				ps, pa, TenantP99(runs["fair-pinned"], HeavyTenant))},
		{"Rate gate (GCRA)", "**Multiplies**; divided by N in config; the burst is not divided, so the fleet allows at most rate x W + N x burst; weak when a tenant is unevenly spread",
			"Per-instance state", "fleet-gate: the heavy tenant at 30/s fleet rate, burst 2",
			fmt.Sprintf("most allowed in one %s: spread %d (bound %d), pinned %d (bound %d), undivided %d", GateWindow, FleetAllowedPeak(runs["gate-spread"], GateWindow),
				GateBound(gateFleetRate/FleetN, FleetN, GateWindow), FleetAllowedPeak(runs["gate-pinned"], GateWindow), GateBound(gateFleetRate/FleetN, 1, GateWindow),
				FleetAllowedPeak(runs["gate-undivided"], GateWindow))},
		{"Retry budget", "Ratio **survives**; the floor **multiplies** and is divided by N (`retry.floor` / N); banked credit is N x `retry.bucket_cap`",
			"N instances each at most a tenth of their attempts plus carried credit is a fleet at most a tenth plus N x cap",
			"fleet-retry-storm: 24 clients spread over 3 instances behind a fault relay; refusal bursts, then a one-second window of refused writes",
			fleetRetryRow(runs["retry"], runs["retry-undivided"])},
		{"Adaptive limit (AIMD)", "**Survives**", "Each instance reads database latency itself", "fleet-stall: 300 ms extra on every read for 2 s, queue.interval 500 ms",
			fmt.Sprintf("lowest limits %v; largest sum %d of ceilings %d; back at the ceiling at %v", stall.LimitLow, stall.LimitSum, stall.Ceilings, stall.Ceiling)},
		{"Coalescing safety, error contract, TLS", "**Survive**", "Local to a connection or an instance", "every fleet scenario's per-instance Engine.Invariants; fleet-results",
			fmt.Sprintf("results through 3 instances equal results direct: %d operations of %d clients compared, 0 differences", ops, len(results.Clients))},
		{"Metrics", "Per instance; merged outside", "Counters and gauges sum, high-water marks take the maximum, histograms add per bucket",
			"every fleet run; obs merge law tests", fmt.Sprintf("%d merged rows written for fleet-storm and compared in SQL (test/analysis/fleet-*/merge.sql); merge laws over 1,500 random cases against an independent reference", storm.Merged)},
		{"Loss of an instance", "Survivors receive its clients as a reconnection burst; they shed rather than queue; the fleet connection bound holds",
			"Chain reaction", "fleet-kill: one of three killed at 80% load, restarted 4 s later",
			fmt.Sprintf("goodput after the kill %d%% of fleet capacity (band %d%% to %d%%; before %d%%); survivors shed %d; cut at the kill %d; fleet peak %d of %d; after the restart %d vs control %d",
				kill.AfterPct, KillBandLow, KillBandHigh, kill.BeforePct, kill.Sheds, kill.Cut, kill.Peak, killBudget, kill.Restarted, kill.Control)},
		{"Graceful drain", "**Survives**: each instance drains itself; the others receive its clients as they reconnect. Work accepted before the drain gets its normal reply if it ends inside the drain bound (`timeouts.statement` + 1 s) and the queue rule does not shed it first: the queue rule stays in force while draining",
			"Drain is local to an instance", "fleet-rolling-restart: each instance drained, stopped and restarted in turn under load",
			fmt.Sprintf("with drain: cut %d, refused fast %d, timed out %d, longest exit %s (bound %s); drain off: cut %d", roll.Cut+int(roll.EngineCut), roll.DrainRefused,
				roll.DrainTimedOut, exit, bound, rollOff.Cut+int(rollOff.EngineCut))},
	}
	return append(rows, perInstanceKeys(t)...)
}

// FleetGuaranteesMarkdown formats the generated docs/fleet-guarantees.md table from rows.
func FleetGuaranteesMarkdown(rows []docRow) []byte {
	var b bytes.Buffer
	b.WriteString("# Fleet guarantees\n\n")
	b.WriteString("Generated by `scripts/gen-docs.sh` from the fleet scenarios in `test/e2e` at seed 1. Do not edit by hand: `scripts/gen-docs.sh --check` reruns the scenarios and fails when a number here differs.\n\n")
	b.WriteString("A fleet is N instances behind no balancer, each started from a configuration that declares `fleet.instances`; fleet budgets are divided by N when the file is loaded and nothing is coordinated at run time. Unique instance ids are the operator's job. Every measured number below comes from three engines on one simulator with one simulated database, and holds under the stated condition only.\n\n")
	b.WriteString("| Guarantee | At N instances | Why | Scenario | Measured |\n| --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", cell(r.Guarantee), cell(r.AtN), cell(r.Why), cell(r.Scenario), cell(r.Measured))
	}
	return b.Bytes()
}

func cell(s string) string { return strings.ReplaceAll(s, "|", `\|`) }

// TestFleetGuaranteesDocument runs the seed-1 fleet scenarios and writes docs/fleet-guarantees.md
// when invoked with -fleet-doc-out or -update-fleet-doc.
func TestFleetGuaranteesDocument(t *testing.T) {
	if *fleetDocOut == "" && !*updateFleetDoc {
		t.Skip("runs the fleet scenarios; scripts/gen-docs.sh runs it with -fleet-doc-out or -update-fleet-doc")
	}
	want := FleetGuaranteesMarkdown(fleetDocRows(t, runDocScenarios(t)))
	path := filepath.Join("..", "..", FleetDocPath)
	if *fleetDocOut != "" {
		path = filepath.Join(*fleetDocOut, filepath.Base(FleetDocPath))
	}
	if err := os.WriteFile(path, want, 0o644); err != nil {
		t.Fatal(err)
	}
}
