# 13. Three proxies, one database: what multiplies, weakens and survives

Running three copies of `mini-gateway` in front of one Postgres server multiplies every uncoordinated cap by three. In the simulator's three-instance reconnection storm—300 clients connecting at once across three proxies and then 300 reconnecting against a 24-connection database budget—leaving each proxy at the full 24-connection pool lets the fleet open **72** database connections. Stopping one of those proxies without draining it cuts active queries and open transactions mid-answer: in the rolling-restart scenario, replacing three instances in turn with drain disabled cuts **13** active requests and transactions.

Chapter 13 adds two mechanisms so an `N`-instance deployment stays honest about what holds and what does not:

- **Static fleet configuration and validation** ([`internal/config/fleet.go`](../../internal/config/fleet.go), [`internal/config/validate.go`](../../internal/config/validate.go), [`internal/config/pool.go`](../../internal/config/pool.go), [`internal/config/limit.go`](../../internal/config/limit.go), [`internal/config/retry.go`](../../internal/config/retry.go)): every instance reads the same `fleet` block at load time, divides fleet-wide budgets by `fleet.instances` (`N`) with integer floor division, refuses configs that violate connection reserves or drain timeout nesting, and warns on remainders, unused pool shares, and cancel-connection headroom.
- **Bounded graceful drain** ([`internal/proxy/drain.go`](../../internal/proxy/drain.go), [`internal/pool/drain.go`](../../internal/pool/drain.go), [`internal/shell/drain.go`](../../internal/shell/drain.go), [`cmd/mini-gateway/main.go`](../../cmd/mini-gateway/main.go)): on the first `SIGTERM` or `SIGINT`, an instance degrades health, closes its client listener, refuses new work from idle clients with `ERROR 53M05`, finishes accepted work up to `timeouts.statement + 1s`, closes idle database connections as they free up, and exits cleanly; a second signal cuts immediately.
- **Fleet observability, multi-instance testing, and generated guarantees**: component `fleet` export ([`internal/obs/fleetsrc/fleetsrc.go`](../../internal/obs/fleetsrc/fleetsrc.go)), draining health rule and drain counters ([`internal/obs/enginesrc/drain.go`](../../internal/obs/enginesrc/drain.go), [`docs/csv-schema.md`](../../docs/csv-schema.md)), deterministic `N`-instance simulator harness ([`internal/proxy/proxysim/fleet.go`](../../internal/proxy/proxysim/fleet.go)), 11 tier S fleet scenarios and a steady-state tenant-churn soak ([`test/e2e/c13_fleet.go`](../../test/e2e/c13_fleet.go), [`test/e2e/c13_scenarios.go`](../../test/e2e/c13_scenarios.go), [`test/e2e/c13_steady.go`](../../test/e2e/c13_steady.go)) with DuckDB SQL assertions under `test/analysis/fleet-*/`, three-process tier R tests against live Postgres 17 ([`test/e2e/c13_tierr_test.go`](../../test/e2e/c13_tierr_test.go)), and the generated guarantee table in [`docs/fleet-guarantees.md`](../../docs/fleet-guarantees.md).

---

## Design: static division, local drain, and explicit costs

### Why a static fleet with no runtime coordination

A **static fleet** is `N` independent `mini-gateway` processes configured with `fleet.instances = N` and no load balancer, membership service, or shared state store between them. Each instance divides its fleet-wide budgets once when loading the JSON config and enforces every limit locally. Neither `proxy.Engine` nor `shell.Shell` ever reads the `fleet` block.

The alternative is coordinating limits across instances at run time—sharing a connection pool budget, coalescer flight table, or rate-gate token bucket over gossip or a central store. `mini-gateway` rejects that design because a coordination plane adds a new failure mode, a network hop on the admission path, and split-brain edge cases when instances lose sight of one another while Postgres is still reachable. Keeping instances independent preserves the sans-I/O engine's local invariants and keeps every protection working even when one proxy crashes or loses network reachability to its peers.

That choice carries real, measurable costs:

- **Nothing re-divides at run time.** Losing one of three instances leaves its third of every budget unused until it comes back; a restarted instance receives traffic again only as clients reconnect to it.
- **Per-instance state weakens fleet-wide properties.** Coalesced hot keys, weighted tenant fairness, GCRA rate-gate bursts, and banked retry credit all live inside each instance.
- **Unique instance IDs are the operator's job.** Nothing checks that two processes were not started with the same `instance` label.

### Budget division, warnings, and drain nesting

The `fleet` block has four keys: `fleet.instances` (1 to 4,096), `fleet.backend_connections`, `fleet.connect_rate_per_s`, and `fleet.backend_max_connections`. At load time, `internal/config` divides four fleet-wide budgets by `N` using integer floor division:

1. `fleet.backend_connections / N` sets `pool.connections` when omitted (and caps any explicit `pool.connections`).
2. `fleet.connect_rate_per_s / N` sets the pool's per-instance dial rate.
3. `rate_gate.rate_per_s / N` sets the per-instance GCRA rate when the rate gate is enabled.
4. `retry.floor / N` sets the per-instance retry floor when `retry.policy` is enabled (the 10% retry ratio is a fraction and is not divided).

Any budget whose per-instance share falls below `1` is refused at load, naming the offending key. Any non-zero remainder is reported in `File.Warnings()` so unused capacity is never dropped silently. An explicit `pool.connections` below its share also produces a warning naming the fleet maximum and the unused remainder. Eleven per-instance bounds—`pool.max_connecting`, `queue.capacity`, `limits.max_clients`, `limits.max_startup`, `coalesce.max_flights`, `coalesce.max_waiters`, `coalesce.max_reply_bytes`, `retry.bucket_cap`, `rate_gate.burst`, `limit.floor`, and `limit.max_step`—are not divided; each instance enforces its own copy.

Two further checks guard Postgres connections and shutdown deadlines:

- **Connection reserve and cancel headroom.** Validation refuses any config where `fleet.backend_connections + 3 > fleet.backend_max_connections` (reserving 3 database slots for admin and cancel traffic). Because Postgres query cancellation opens a separate short-lived backend connection outside the pool's cap (`pool.max_cancels`, Chapter 7), validation also warns in overflow-safe `int64` arithmetic whenever `fleet.backend_connections + fleet.instances * pool.max_cancels + 3 > fleet.backend_max_connections`, naming the largest `pool.max_cancels` that fits—or stating that none does. For example, 96 pooled connections out of 120 across 3 instances with `pool.max_cancels = 16` sums to 147 and warns that the largest `pool.max_cancels` that fits is `7`.
- **Drain timeout nesting.** The **drain bound** is `timeouts.statement + 1s` (`proxy.Timeouts.DrainBound`, default 31 s). `File.validateDrainNesting` refuses any config in which `timeouts.queue_wait`, `timeouts.idle_in_transaction`, `timeouts.client_write`, `timeouts.cleanup`, or `timeouts.reset` is greater than or equal to the drain bound, naming every violating inner key ([`docs/timeout-budget.md`](../../docs/timeout-budget.md)). Because every inner wait ends strictly before the drain bound, an accepted single statement or idle transaction can finish or time out on its own clock before the drain cuts it.

### Two signals and a bounded graceful drain

A **graceful drain** lets an operator take an instance out of service without cutting in-flight work. `mini-gateway` separates the first and second termination signals (`SIGTERM` or `SIGINT`):

1. **First signal (`drain`).** The instance stays alive up to `DrainBound`. Health immediately switches to `degraded` (`draining` rule in `enginesrc` plus the listener check reporting `"closed for the drain"` instead of `failed`, so `/healthz` continues returning HTTP `200` with degraded status and `/stats` and `/metrics` remain queryable). The client listener closes so no new TCP connections are accepted. Clients still mid-handshake finish startup and receive `ERROR 53M05` (pre-forward, safe to retry elsewhere) on their first request, after which their connection closes. Idle clients sending a new request get the same `53M05` and close. Work already accepted before the drain—queued requests, active statements, coalesced flights, open transactions, and pending pre-forward retries—runs under its ordinary rules, including the admission queue rule, which stays in force while draining. Idle database connections close immediately once no work is queued or waiting; busy connections close after their lease and reset finish.
2. **Natural exit or bound.** Once queued, in-flight, coalesced, in-transaction, pending-retry, and lent counts all reach zero—and the pool core holds no database or cancel connection—the engine closes any remaining idle or startup clients as `drained` and marks `Drained() == true`. The shell then waits (at most until the drain bound) for those client writers to flush their last replies before closing sockets and stopping the admin server, exiting `0`. If work is still open when the drain bound expires, every remaining busy client is closed as `drain-cut`, counted as cut mid-answer, and the process exits `0`.
3. **Second signal (`stop`).** Cancels the stop context immediately, interrupting the drain, any final client reply flush, and any slow admin HTTP shutdown, closing all remaining work (counted as cut) and exiting.

---

## How it works

### Cancel headroom warning (`internal/config/fleet.go`)

`cancelReserveWarning` keeps the worst-case cancel calculation in `int64` so the maximum legal config (`4096` instances × `1024` cancels) cannot overflow 32-bit integers:

```go
func (f *File) cancelReserveWarning() string {
	fl := f.Fleet
	n, cancels := int64(fl.Instances), int64(f.Pool.MaxCancels)
	if n < 1 || cancels < 1 {
		return ""
	}
	room := int64(fl.BackendMaxConnections) - int64(fl.BackendConnections) - BackendReserve
	if room >= n*cancels {
		return ""
	}
	fit := "no value of pool.max_cancels fits; lower fleet.backend_connections or raise fleet.backend_max_connections"
	if room >= n {
		fit = "the largest pool.max_cancels that fits is " + strconv.FormatInt(room/n, 10)
	}
	return "fleet.backend_connections " + itoa(fl.BackendConnections) + " + fleet.instances " + itoa(fl.Instances) +
		" x pool.max_cancels " + itoa(f.Pool.MaxCancels) + " + the reserve " + itoa(BackendReserve) + " is " +
		strconv.FormatInt(int64(fl.BackendConnections)+n*cancels+BackendReserve, 10) +
		", more than fleet.backend_max_connections " + itoa(fl.BackendMaxConnections) +
		": cancel connections open outside the pool could be refused by the database; " + fit
}
```

### Engine drain accounting, same-instant tie-break, and closure guards (`internal/proxy/drain.go`)

When `EvDraining` arrives with `On: true`, `startDrain` flags every client with an open request (`req.drain = true`), arms the `tDrain` timer at `now + DrainBound`, and calls `Pool.Drain`. Every later arrival increments `DrainRequests`; refusals at `StageDraining` increment `DrainRefused` (matching `53M05` replies), and every flagged request calls `drainEnded` on exit into exactly one bucket: `served`, `cut`, `timed_out` (when ended inside the firing of `tQueueWait`, `tDBStatement`, `tClientIdleTx`, or `tCoalesce`), or `other`. On a coalesced leader handoff (`drainHandoff`), the flag transfers to the promoted owner so no request is double-counted or dropped.

Every snapshot and `Engine.Invariants` enforce exact conservation:

```text
drain_requests = drain_served + drain_refused + drain_timed_out + drain_cut + drain_other + drain_open
drain_refused  = stage_refused{draining} = replies{53M05}
drain_late_lends = 0
```

Two subtleties govern the end of a drain in [`internal/proxy/drain.go`](../../internal/proxy/drain.go):

```go
func (e *Engine) closingDown() bool {
	return e.stopping || e.dr.done || (e.draining && e.now-e.dr.at >= Instant(e.cfg.Timeouts.DrainBound()))
}

func (e *Engine) drainBoundFired() {
	e.dr.t = nil
	if !e.draining || e.dr.done {
		return
	}
	// Yield to any other timer due at the same instant so a statement, queue,
	// or idle-in-transaction deadline fires and is classified as timed out
	// rather than cut by the drain bound.
	if next := e.t.next(); next != 0 && next <= e.now {
		e.t.arm(&e.dr.t, e.now, tDrain, nil, nil)
		return
	}
	e.endDrain(CloseClientDrainCut)
}

func (e *Engine) endDrain(busy CloseReason) {
	// Mark done before closing clients so releasing a lease or removing a client
	// cannot trigger dispatch, dials, or writes while tearing down.
	e.dr.done = true
	e.t.cancel(&e.dr.t)
	for i := len(e.clientList) - 1; i >= 0; i-- {
		if i >= len(e.clientList) {
			continue
		}
		c := e.clientList[i]
		reason := CloseClientDrained
		if c.req != nil || c.inTx || c.db != nil {
			reason = busy
		}
		if reason == CloseClientDrained {
			e.snap.DrainIdleClosed++
		}
		e.closeClient(c, reason)
	}
	if e.core != nil {
		e.coreShutdown()
	}
	for _, d := range e.slots {
		if d != nil {
			e.closeDB(d, CloseDBDrained)
		}
	}
	e.t.cancel(&e.redialT)
}
```

First, `drainBoundFired` yields when any inner timer is due at the same instant, so a statement whose deadline equals the drain bound times out rather than being misclassified as cut. Second, `closingDown` checks both `e.dr.done`/`e.stopping` and the elapsed drain bound directly: while closing clients one by one—or while other same-instant timers run at the bound—releasing a lease cannot lend to a queued write, promote a held coalescer flight, open a new pool or cancel connection (`coreExec` accepts only close actions while closing), or write to a database socket (`writeDB` drops all writes while closing).

### Pool drain (`internal/pool/drain.go`)

`Pool.Drain` sets `p.draining = true` and closes idle connections inside `drainIdle` only when `drainQuiet()` is true—meaning `p.waiting == 0 && p.queued == 0`, where `p.queued` tracks requests still queued above the pool (including any held back by Chapter 10's adaptive limit). Busy, resetting, and cleaning connections finish their current step and close with `CloseDrain` once they would otherwise return to idle. While `drainQuiet()` holds, the pool starts no new dials and no half-open circuit-breaker trials.

### Shell ordering and two-signal handling (`internal/shell/drain.go`, `cmd/mini-gateway/main.go`)

In [`cmd/mini-gateway/main.go`](../../cmd/mini-gateway/main.go), `signalContext` registers a single channel buffered to 2 for `SIGTERM` and `SIGINT`: the first signal cancels `drain`, and the second cancels `stop` without any window between registrations where a fast second signal could be missed.

[`internal/shell/drain.go`](../../internal/shell/drain.go) captures one shared wall-clock deadline `flushBy` before touching the engine, publishes the degraded snapshot and closes the client listener *before* checking whether the drain is already complete (so even an idle proxy publishes its draining state and stops accepting before signalling exit), and interrupts both `flushClients` and admin HTTP shutdown if `stop` cancels:

```go
func (s *Shell) beginDrain() {
	if s.dr.started {
		return
	}
	// Capture the shared drain deadline before stepping, publishing, or closing
	// the listener so the shell bound timer and final reply flush never drift
	// past the drain bound.
	s.dr.flushBy = time.Now().Add(s.cfg.Timeouts.DrainBound())
	s.dr.started = true
	s.listenerDraining.Store(true)
	// Step without calling checkDrained yet so the draining health snapshot is
	// published and the client listener closes before dr.done can signal exit,
	// even when no work is in progress.
	s.stepOnce(proxy.Event{Kind: proxy.EvDraining, On: true})
	s.drainDeferred()
	s.publish()
	if !s.dr.keepOpen {
		_ = s.cfg.Listener.Close()
	}
	s.dr.bound = time.NewTimer(max(time.Until(s.dr.flushBy), 0))
	s.dr.boundC = s.dr.bound.C
	s.checkDrained()
}
```

In `RunDrain`, reaching `<-s.dr.done` runs `s.flushClients(stop, s.dr.flushBy)`—waiting for every engine-closed client writer goroutine to drain its final reply bytes up to `flushBy`, or returning immediately if `stop` cancels—before calling `s.closeWithStop(stop)`.

---

## What multiplies, weakens, and survives

Every fleet guarantee is measured at three instances in the deterministic simulator (`test/e2e/c13_*`, seed 1) and written into [`docs/fleet-guarantees.md`](../../docs/fleet-guarantees.md) by [`scripts/gen-docs.sh`](../../scripts/gen-docs.sh). Every number below comes from that generated table and holds under its stated condition:

| Guarantee | At N instances | Condition (3 instances, 1 simulated DB) | Measured (seed 1) |
| --- | --- | --- | --- |
| Hard cap on DB connections | **Multiplies**; bounded by `fleet.backend_connections / N` | `fleet-storm`: 300 clients connect (`i mod 3`), then 300 reconnect (cancels outside cap) | Budget **24**: fleet open+connecting peak **24** (8/8/8), DB sessions peak **24**; undivided arm **72** |
| Connection creation rate | **Multiplies**; divided by `N` | `fleet-cold-start`: 96 clients on empty pools, 200 ms reads, 30/s fleet rate | Busiest 1 s: **30** dials (bound `3 * (10 + 1) = 33`); undivided arm **83** |
| One read per hot key | **Weakens** to ≤ `N` (relaxed) or ≤ `2N` (strict) | `fleet-hot-key`: 60 identical reads in 0.6 ms spread over 3 | DB reads: relaxed **3** (`N=1`: 1), strict **6** (`N=1`: 2); coalescer off **12** |
| Queue-wait bound | **Survives** | Survivors of `fleet-kill`, 100 ms rule bound | Largest served wait **94.79 ms** ≤ 100 ms |
| Fair share between tenants | **Survives** spread; **weakens** pinned | `fleet-fair`: heavy tenant (24 clients) vs 3 light (6 each) | Heavy tenant share: spread **892/1779** (p99 **88.09 ms**); pinned **298/1743** (p99 **94.86 ms**) |
| Rate gate (GCRA) | **Multiplies**; rate `/ N`, burst not divided (`rate*W + N*burst`) | `fleet-gate`: 30/s fleet rate, burst 2 | Max allowed in 1 s: spread **33** (bound 36), pinned **11** (bound 12), undivided **93** |
| Retry budget | Ratio **survives**; floor `/ N`; banked credit `N * bucket_cap` | `fleet-retry-storm`: 24 clients behind fault relay, refusal bursts + 1 s window | Worst 1 s window **15/60** (25.0%, within carried credit); fleet draw beyond deposits **90** tenths vs floor **100** (undivided **189**); per-instance run ratios **4.4%**, **6.3%**, **4.6%** |
| Adaptive limit (AIMD) | **Survives** | `fleet-stall`: +300 ms read stall for 2 s, `queue.interval` 500 ms | Lowest limits **[2 2 2]**; largest sum **12** of 12; all three back at ceiling by **4.13 s** |
| Safety, error contract, TLS | **Survive** | `fleet-results` + per-instance `Engine.Invariants` | **240** operations of 12 clients through 3 instances equal direct: **0** differences |
| Metrics | Per instance; merged outside | `fleet-storm` merge + `internal/obs` reference property tests | **1,200** merged rows match SQL; **1,500** random merge-law cases pass |
| Loss of an instance | Chain reaction bounded: survivors shed, cap holds | `fleet-kill`: 1 of 3 killed at 80% load, restarted 4 s later | Goodput after kill **58%** of fleet capacity (band 55%–67%; before **77%**); survivors shed **187**; cut at kill **4**; fleet peak **12/12**; post-restart **1,402** vs control **1,405** |
| Graceful drain | **Survives** (local to each instance) | `fleet-rolling-restart`: each instance drained, stopped, restarted under load | With drain: cut **0**, refused fast **12**, timed out **0**, longest exit **21.70 ms** (bound 31 s); drain off: cut **13** |

Notice how the three columns separate cleanly:

- **Controls that depend on a fleet-wide count multiply** unless divided at load (`backend_connections`, `connect_rate_per_s`, `rate_gate.rate_per_s`, `retry.floor`). The undivided ablation arms show what happens without division: 72 connections instead of 24, 83 dials/s instead of 30, 93 gated requests/s instead of 33, and 189 tenths of retry floor draw instead of 90.
- **Controls that rely on per-instance state weaken** when traffic splits across instances or concentrates on one. Under `strict` coalescing joins (Chapter 11), arrivals after the first flight is sent form a held second flight that promotes once the first finishes, so a 0.6 ms burst triggers up to **2** reads per instance (**6** across 3 instances, vs **2** at `N=1`); `relaxed` joins allow arrivals to ride the running flight, giving **1** read per instance (**3** across 3, vs **1** at `N=1`). Similarly, pinning the heavy tenant's 24 clients to one instance cuts its share of fleet replies from **892/1779** (about half) down to **298/1743** (about a sixth), because fairness is computed only among tenants sharing that instance.
- **Local stability loops survive.** Each instance bounds its own queue wait, runs its own AIMD loop on Postgres latency (all three drop to floor `2` during the stall and return to ceiling `4` by 4.13 s without exceeding sum `12`), enforces its own retry ratio, and drains its own work cleanly.

---

## How it is tested and what the tests proved

### Unit, property, and fuzz coverage

Config validation ([`internal/config/fleet_test.go`](../../internal/config/fleet_test.go), [`internal/config/static_test.go`](../../internal/config/static_test.go)) tests exact division at edges up to `4096` instances, overflow-free derived budgets, remainder and unused-budget warnings, cancel-reserve warnings, fail-closed drain timeout nesting, and mechanically verifies that neither `internal/proxy` nor `internal/shell` references the `Fleet` config block:

```sh
$ go test -count=1 -timeout 2m -v -run '^(TestFleetDivisionIsExactAtTheEdges|TestFleetCancelConnectionsWarnBesideTheReserve|TestFleetEveryDividedBudgetReportsItsRemainder|TestFleetTimeoutsNestInsideTheDrainBound|TestFleetIsStaticTheEngineAndShellNeverReadTheFleetBlock)$' ./internal/config
=== RUN   TestFleetDivisionIsExactAtTheEdges
...
--- PASS: TestFleetDivisionIsExactAtTheEdges (0.00s)
=== RUN   TestFleetCancelConnectionsWarnBesideTheReserve
--- PASS: TestFleetCancelConnectionsWarnBesideTheReserve (0.00s)
=== RUN   TestFleetEveryDividedBudgetReportsItsRemainder
--- PASS: TestFleetEveryDividedBudgetReportsItsRemainder (0.00s)
=== RUN   TestFleetTimeoutsNestInsideTheDrainBound
--- PASS: TestFleetTimeoutsNestInsideTheDrainBound (0.00s)
=== RUN   TestFleetIsStaticTheEngineAndShellNeverReadTheFleetBlock
--- PASS: TestFleetIsStaticTheEngineAndShellNeverReadTheFleetBlock (0.00s)
PASS
ok  	github.com/nickstrad/mini-gateway/internal/config	0.018s
```

Engine, pool, and shell drain tests ([`internal/proxy/drain_test.go`](../../internal/proxy/drain_test.go), [`internal/proxy/drain_repair_test.go`](../../internal/proxy/drain_repair_test.go), [`internal/pool/drain_test.go`](../../internal/pool/drain_test.go), [`internal/shell/drain_test.go`](../../internal/shell/drain_test.go), [`internal/shell/drain_repair_test.go`](../../internal/shell/drain_repair_test.go)) prove every drain phase, exact bound expiration (not 1 ns early), same-instant timer precedence, conservation across all exit classes, no lends/dials/writes/cancels once closing, and second-signal interruption of both final client reply flushes and admin HTTP shutdown:

```sh
$ go test -count=1 -timeout 2m -v -run '^(TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft|TestDrainBoundCutsATransactionStillOpenAndNotBefore|TestDrainAStatementWhoseDeadlineIsTheBoundTimesOutAndIsNotCut|TestDrainSecondSignalCutsWorkInProgressAndConserves|TestDrainBoundForwardsNoQueuedWriteWhileItClosesTheClients|TestPoolCoreStopWithCancelCapAndQueuedDemand)$' ./internal/proxy
=== RUN   TestDrainBoundForwardsNoQueuedWriteWhileItClosesTheClients
--- PASS: TestDrainBoundForwardsNoQueuedWriteWhileItClosesTheClients (0.01s)
=== RUN   TestPoolCoreStopWithCancelCapAndQueuedDemand
=== RUN   TestPoolCoreStopWithCancelCapAndQueuedDemand/shutdown=false
=== RUN   TestPoolCoreStopWithCancelCapAndQueuedDemand/shutdown=true
--- PASS: TestPoolCoreStopWithCancelCapAndQueuedDemand (0.00s)
=== RUN   TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft
=== RUN   TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft/fixed_set
=== RUN   TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft/pool_core
--- PASS: TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft (0.01s)
=== RUN   TestDrainBoundCutsATransactionStillOpenAndNotBefore
--- PASS: TestDrainBoundCutsATransactionStillOpenAndNotBefore (0.00s)
=== RUN   TestDrainAStatementWhoseDeadlineIsTheBoundTimesOutAndIsNotCut
--- PASS: TestDrainAStatementWhoseDeadlineIsTheBoundTimesOutAndIsNotCut (0.01s)
=== RUN   TestDrainSecondSignalCutsWorkInProgressAndConserves
--- PASS: TestDrainSecondSignalCutsWorkInProgressAndConserves (0.00s)
PASS
ok  	github.com/nickstrad/mini-gateway/internal/proxy	0.034s
```

```sh
$ go test -count=1 -timeout 2m -v -run '^(TestDrainSignalDegradesHealthClosesTheListenerAndRefusesNewWorkUntilWorkEnds|TestDrainEndsAtTheBoundAndCountsTheCut|TestDrainSecondSignalStopsAtOnce|TestDrainEndWritesTheLastRepliesBeforeItCloses|TestDrainSecondSignalInterruptsFinalReplyFlush|TestDrainSecondSignalInterruptsAdminShutdown)$' ./internal/shell
=== RUN   TestDrainEndWritesTheLastRepliesBeforeItCloses
--- PASS: TestDrainEndWritesTheLastRepliesBeforeItCloses (0.08s)
=== RUN   TestDrainSecondSignalInterruptsFinalReplyFlush
--- PASS: TestDrainSecondSignalInterruptsFinalReplyFlush (0.07s)
=== RUN   TestDrainSecondSignalInterruptsAdminShutdown
--- PASS: TestDrainSecondSignalInterruptsAdminShutdown (0.03s)
=== RUN   TestDrainSignalDegradesHealthClosesTheListenerAndRefusesNewWorkUntilWorkEnds
--- PASS: TestDrainSignalDegradesHealthClosesTheListenerAndRefusesNewWorkUntilWorkEnds (0.07s)
=== RUN   TestDrainEndsAtTheBoundAndCountsTheCut
--- PASS: TestDrainEndsAtTheBoundAndCountsTheCut (0.29s)
=== RUN   TestDrainSecondSignalStopsAtOnce
--- PASS: TestDrainSecondSignalStopsAtOnce (0.03s)
PASS
ok  	github.com/nickstrad/mini-gateway/internal/shell	0.576s
```

Beside deterministic unit tests:

- `TestDrainRandomStagesFlightsRetriesLimitAndTransactionsKeepTheInvariantsTheClassesAndQuiesce` ([`internal/proxy/drain_ops_test.go`](../../internal/proxy/drain_ops_test.go)) drives 300 randomized sequences over the real pool core (`MaxCancels = 1`), coalescer flights, retries, adaptive limit, transactions, and all three endings (natural drain, bound, second signal), checking `Engine.Invariants` at every step and `Quiesce` afterward.
- `TestPoolDrainAgreesWithTheModel` ([`internal/pool/drain_test.go`](../../internal/pool/drain_test.go)) compares `Pool` drain against an independent reference model across 1,600 randomized sequences and catches `PlantDrainKeepsIdle`.
- `FuzzEngineOps` adds `OpDrain`; [`scripts/fuzz-plant.sh`](../../scripts/fuzz-plant.sh) verifies the fuzzer catches the planted `drain-unwritten` bug (omitting an active request with zero relayed bytes when drain starts) within budget.
- [`internal/obs/merge_reference_test.go`](../../internal/obs/merge_reference_test.go) checks fleet metric merge laws (counter/gauge sum, peak max, per-bucket histogram sum) over 1,500 random multi-instance cases against an independent reference implementation.

### Three-instance tier S scenarios, DuckDB SQL assertions, and steady-state soak

[`internal/proxy/proxysim/fleet.go`](../../internal/proxy/proxysim/fleet.go) runs `N` independent `proxysim.Harness` engines against one `fakepg` server on a single virtual clock, registering the `proxysim.fleet` invariant to check both the sum of engine `DBInUse()` and `fakepg`'s own open sockets (minus cancel connections) against `Budget` at every simulator event—with `FleetPlantSumsOne` proving the invariant fails if an instance is skipped. Each scenario parses real JSON configs via `config.Parse`, flushes `N` collectors into one run directory via [`internal/obs/simrun/fleet.go`](../../internal/obs/simrun/fleet.go), verifies bit-identical replay digests and byte-identical CSV files, and validates fleet-wide properties in DuckDB SQL (`test/analysis/fleet-*/*.sql`), including verifying that SQL aggregations match the `obs` merge function in every fleet scenario (`merge.sql`).

Running five core three-instance scenarios on seed 1 shows the exact numbers behind the table:

```sh
$ go test -count=1 -timeout 5m -v -run '^(TestScenarioFleetStorm|TestScenarioFleetHotKey)$' ./test/e2e -seed=1
...
=== NAME  TestScenarioFleetHotKey/strict/seed=1
    c13_fleet_test.go:140: database reads of the hot key: 6 at N=3, 2 at N=1, 12 with the coalescer off
=== RUN   TestScenarioFleetHotKey/relaxed/seed=1
    c13_fleet_test.go:140: database reads of the hot key: 3 at N=3, 1 at N=1, 12 with the coalescer off
--- PASS: TestScenarioFleetHotKey (1.61s)
=== NAME  TestScenarioFleetStorm/seed=1
    c13_fleet_test.go:89: fleet peak 24 of 24, database sessions peak 24, dials 24
--- PASS: TestScenarioFleetStorm (5.66s)
PASS
ok  	github.com/nickstrad/mini-gateway/test/e2e	5.680s
```

```sh
$ go test -count=1 -timeout 5m -v -run '^(TestScenarioFleetRollingRestart|TestScenarioFleetKill|TestScenarioFleetFairShare)$' ./test/e2e -seed=1
...
=== RUN   TestScenarioFleetFairShare/seed=1
    c13_fleet_test.go:202: heavy tenant share spread 892/1779 p99 88.094431ms, pinned 298/1743 p99 94.856837ms
--- PASS: TestScenarioFleetFairShare (6.89s)
=== NAME  TestScenarioFleetKill/seed=1
    c13_fleet_test.go:158: {Before:930 After:1050 Restarted:1402 Control:1405 AfterPct:58 BeforePct:77 Sheds:187 Cut:4 MaxWait:94.793287ms WaitBound:100ms Peak:12}
--- PASS: TestScenarioFleetKill (18.03s)
=== NAME  TestScenarioFleetRollingRestart/seed=1
    c13_fleet_test.go:178: drain {Served:6082 Cut:0 Refused:12 TimedOut:0 Other:36 EngineCut:0 DrainRefused:12 DrainTimedOut:0 Exits:[21.701288ms 16.448073ms 20.044429ms]}; drain off {Served:6093 Cut:5 Refused:0 TimedOut:0 Other:28 EngineCut:8 DrainRefused:0 DrainTimedOut:0 Exits:[]}
--- PASS: TestScenarioFleetRollingRestart (34.45s)
PASS
ok  	github.com/nickstrad/mini-gateway/test/e2e	34.478s
```

In `TestScenarioFleetRollingRestart`, the `drain off` arm records `Cut: 5` (client-observed mid-answer cuts) plus `EngineCut: 8` (engine-counted cut requests and transactions), giving the **13** total cuts reported in [`docs/fleet-guarantees.md`](../../docs/fleet-guarantees.md); with drain enabled, both are **0** and all three instances exit in 16.45–21.70 ms. All ten three-instance scenarios also passed a 30-seed sweep (seeds 1–30) alongside their DuckDB SQL assertions.

For memory stability under tenant churn, `TestScenarioFleetSteadyState` (30 s virtual time, plus the 300 s `TestSoakFleetSteadyStateLong` soak in [`test/e2e/c13_steady.go`](../../test/e2e/c13_steady.go)) configures 64 tenants with 4 active per 1 s period and samples 9 size gauges at one-third, two-thirds, and end of run (admission tenant queues, fairness states, active tenants, rate-gate states, coalescer no-share entries, connected clients, pending timers, open pool connections, and pending retries). In the 300 s soak, those 9 gauges read `[12 1 1 1 0 8 11 8 0]` at 100 s, `[12 1 1 2 0 8 11 8 0]` at 200 s, and `[12 2 2 2 0 8 11 8 0]` at 300 s—flat within tolerance, verified by [`test/analysis/fleet-steady-state/sizes.sql`](../../test/analysis/fleet-steady-state/sizes.sql).

### Three real processes against Postgres 17 (tier R)

[`test/e2e/c13_tierr_test.go`](../../test/e2e/c13_tierr_test.go) launches three compiled `mini-gateway` binaries (`gw-1`, `gw-2`, `gw-3`) in front of a real Postgres 17 container and checks exact counts rather than host-sensitive timing ratios:

- **`TestTierRFleetStormStaysWithinTheFleetBudget`:** connection storm across three processes stays within the 24-connection fleet budget (recorded peak: 24 of 24).
- **`TestTierRFleetKillCutsAndTheSurvivorsServe`:** `SIGKILL`ing one of three live processes cuts in-flight traffic (recorded: 10 cut + crossed) while the two surviving processes keep serving.
- **`TestTierRFleetRollingRestartWithDrainCutsNothing`:** draining and restarting each process in turn under load cuts **0** requests (exiting in 0.17–0.34 s across recorded runs, well inside the 31 s bound), while the `SIGKILL` control arm cuts requests mid-flight (recorded: 60 cut + crossed).

---

## Stated limits

1. **Static membership and fixed shares.** Budgets are divided once at load time and never re-divided while running. If one of `N` instances dies, its `1/N` share of connections, dial rate, rate-gate quota, and retry floor sits unused until it returns; once restarted, it receives clients back only as clients reconnect to it. Ensuring every process has a unique instance ID is the operator's responsibility.
2. **Cancel connections sit outside the pool cap.** Postgres query cancellation opens a short-lived backend connection apart from `pool.connections`. `internal/config` warns when `fleet.backend_connections + N * pool.max_cancels + 3 > fleet.backend_max_connections`, and `proxysim.fleet` tracks pooled plus cancel peaks, but the fleet scenarios send no `CancelRequest` and hit no statement deadline—so the storm's recorded peak (`24` of `120`) reflects zero active cancels, and cancel headroom relies on the load-time warning and Chapter 7's per-instance cancel cap.
3. **Coalescing weakens to `N` or `2N` reads per burst.** Because flights are per instance, a burst of identical reads spread across `N` proxies triggers at most `N` database reads under `relaxed` joins and at most `2N` under `strict` joins (where arrivals after the first flight is sent form a held second flight that promotes).
4. **Per-instance fairness, rate-gate bursts, and retry credit.** Fairness shares and GCRA quotas are enforced per instance: a tenant whose connections concentrate on one instance gets only that instance's share while other instances sit idle. Across the fleet, un-divided per-instance caps multiply: the rate gate permits up to `rate * W + N * burst`, and the retry bucket can bank up to `N * retry.bucket_cap` of credit.
5. **The queue rule stays in force while draining.** Work accepted before a drain gets its normal reply only if it finishes inside the drain bound *and* the admission queue rule does not shed it first. A request queued behind held transactions can still receive `ERROR 53M01` while draining.
6. **Work longer than the drain bound is cut, and `FixedSet` does not drain idle connections.** Any request or open transaction still alive when `timeouts.statement + 1s` expires is closed and counted as cut. The test-only `FixedSet` pool keeps its connections until shutdown; the compiled binary always runs the pool core.
7. **Requests crossing an idle-client close.** When a drain finishes with zero work left and closes an idle client socket, a request sent by that client at the same instant is lost before the proxy accepts it (`crossed`) and must be retried elsewhere. Without a front load balancer draining at the connection layer, a static fleet cannot eliminate that race.
8. **Final reply flush window and teardown bounds.** After a natural drain completion, the shell waits at most until the drain bound (`flushBy`) for clients to read queued final replies; a client that stops reading loses them when the shell closes sockets. A second signal interrupts both that reply flush and admin HTTP shutdown immediately, while final teardown still joins worker goroutines and closes CSV output (and does not claim instantaneous exit under a blocked filesystem or a custom listener/dialer that ignores cancellation).
9. **Pool idle close under a lowered adaptive limit.** `Pool` closes idle database connections during a drain only when the engine's queue is empty (`drainQuiet`). A request held back in the queue by a lowered adaptive limit keeps the queue non-empty, so idle connections remain open until that request is lent or expires.
10. **Drain timeout nesting is enforced at config load only.** `internal/config` refuses files whose inner waits (`queue_wait`, `idle_in_transaction`, `client_write`, `cleanup`, `reset`) do not end strictly before `timeouts.statement + 1s`. Code constructing `proxy.Config` directly (such as engine unit tests) is not refused and simply cuts whatever is still waiting at the drain bound.

---

## The C4 diagrams this chapter adds

This chapter brings the three-instance deployment view into the code and finishes the engine, pool, and configuration containers:

- [Diagram 4: Deployment: three instances, one database](../../docs/c4/04-deployment-fleet.md) — builds Application hosts (`Client connections`), Proxy tier, N = 3 (`mini-gateway instance 1`, `2`, `3`), and Database host (`Postgres 17`), along with the six arrows connecting clients to instances and instances to Postgres. Operations (`Scraper or collector`) and its three arrows stay dashed because multi-instance merging so far runs over flushed CSV files rather than a live Prometheus or OpenTelemetry Collector.
- [Diagram 5: Components: engine](../../docs/c4/05-component-engine.md) — builds the final two engine components, Drain controller (`internal/proxy/drain.go`) and Simulator fleet (`internal/proxy/proxysim/fleet.go`), with their relationships to Transport seam, Request pipeline, Client session table, Pool core adapter, Deadline table, Snapshot publisher, Simulator driver, and Simulator harness.
- [Diagram 8: Components: pool](../../docs/c4/08-component-pool.md) — builds Drain switch (`internal/pool/drain.go`), completing every component in `internal/pool`.
- [Diagram 2: Containers: the request path](../../docs/c4/02-container-request-path.md) and [Diagram 3: Containers: drivers and seams](../../docs/c4/03-container-drivers-and-seams.md) — moves Engine (`internal/proxy`) and Configuration (`internal/config`, now carrying the static `fleet` block, budget division, and drain-nesting validation) from planned to built.
- [Diagram 12: Components: observability](../../docs/c4/12-component-observability.md) — builds Fleet settings source (`internal/obs/fleetsrc`), completes Health (adding the `draining` rule and the drain-aware listener check), adds drain metrics to Engine source mapping, and extends Scenario flush harness, SQL assertions, and Story report for multi-instance runs.
