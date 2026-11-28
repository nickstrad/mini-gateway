# mini-gateway — chunk 13: Fleet configuration and graceful drain — builder brief

Seat: Opus (product Go and tests, logic only). Chunk directory name: `c13-fleet-drain`.
Worktree: `/root/Software/mini-gateway-work/c13` — branch `work/c13-fleet-drain`, cut from
main after chunk 10 (adaptive limit and rate gate) has landed. Chunks 0–12 are then all on
main. Chunk 13 builds ALONE: no other build runs beside it.

Before anything else run `ls internal/admission/limit.go internal/admission/gate.go
internal/proxy/limit.go internal/config/limit.go`. If any is missing, chunk 10 has not
landed on your base: stop and say so in your summary. Identifiers below marked **(c10)** were
read on branch `work/c10-limit-gate` before it was joined; re-check each on your base with
grep before you rely on it, and record any difference in NOTES.md.

Read, in this order, before writing anything:

1. `/root/briefs/zgateway-p2-builder-rules.md` — they bind you.
2. `PLAN.md`: "Chunk 13 — Fleet configuration and graceful drain" (your scope — every
   deliverable, test and observability item there is required); **all of section 8**
   (8.1; 8.2, every row; 8.3); 6.1, 6.2, 6.3, 6.5 (the chunk 13 row), 6.6; 7.1 (the last
   paragraph: aggregation across instances, the `obs` merge function), 7.4, 7.5 (Health),
   7.6, 7.7 (the `instance` column, `run.csv`'s `instances`); 9.1 (the `53M05` row), 9.2
   (every wait bounded, inner before outer; the Drain row, "statement deadline + 1 s"),
   9.3; 10.1 (Steady state, Let it crash, Graceful drain), 10.3 (Chain reactions, Scaling
   effects, Self-denial); 12.2, 12.3 (item 10); section 14 (every row whose owner or
   re-run column names 13); 19.3 (items 1, 2 and 5).
3. The binding ruling `/root/briefs/zgateway-fleet-static-continue-ruling-2026-11-28.md`
   (and the section "Binding: the fleet is static" below). Do NOT read or draw on
   `zgateway-fleet-dynamic-ruling-2026-11-28.md`; it is superseded.
4. The fleet rows and stated limits of every chunk you measure:
   `agent_work/chunks/c07-pool/NOTES.md` (decisions 14 and 17, claim 12, stated limit 6,
   narrowed claim 1), `c09-fairness/NOTES.md` (fleet row, stated limits 2 and 10, narrowed
   claims 5 and 6), `c10-limit-gate/NOTES.md` (decision 5, the fleet rows, stated limits 2,
   3 and 12, narrowed claim 2), `c11-coalescer/NOTES.md` (fleet row, stated limit 5,
   narrowed N1, the Shutdown passages), `c12-retry/NOTES.md` (fleet row, decision 6, stated
   limits 4 and 5, narrowed claim 5).
5. `docs/knowledge/{pool-core,admission-queues,fairness,coalescer,retry-policy,
   adaptive-limit,walking-skeleton,obs-spine,foundation-gates}.md`, `docs/extension-seams.md`.
6. The join records, as the pattern of defects you must not repeat:
   `agent_work/chunks/c11-coalescer/ARBITRATION-1.md`, `c11-coalescer/REVIEW-3.md` and
   `REVIEW-4.md`, `c12-retry/REVIEW-1.md` to `REVIEW-3.md`, `c10-limit-gate/REVIEW-1.md`
   and `REVIEW-2.md`, `c07-pool/REVIEW-3.md` and `REVIEW-4.md`.

## Binding: the fleet is static (Nick, 2026-11-28)

Chunk 13 is built exactly as PLAN.md section 8 and the chunk 13 entry describe. A static
configuration declares a fixed instance count N (`fleet.instances`); fleet budgets are
divided by N when the configuration is loaded; nothing is coordinated at run time; graceful
drain is in scope; `docs/fleet-guarantees.md` is produced with measured numbers.

You build, design or prepare NONE of the following: membership; discovery; a central or
shared store of any kind; any message, file, socket or signal between instances;
run-time re-division of a budget (a budget changes only by loading a new file at start);
an instance that learns N or another instance's state at run time; interfaces, seams,
config keys, fields, TODO-shaped stubs or notes "for later" toward dynamic membership.
That design is Nick's own and is parked. If a test or a document seems to need one of
these, the answer is a stated limit in NOTES.md and in the guarantees document, not code.
The test-side spreading rule (below) is test code that chooses addresses; it is not a
balancer and no product package imports it.

## Purpose

Running three proxies in front of one database honestly: measuring what gets weaker,
proving what holds, and shutting an instance down without cutting anyone off.

## What you build on, as built

**Fleet configuration.** `config.Fleet` (`internal/config/config.go:205-211`) has
`instances`, `backend_connections`, `connect_rate_per_s`, `backend_max_connections`.
Defaults: `DefaultFleetInstances = 1`, `DefaultConnectRate = 10`, `DefaultBackendMax = 100`,
`BackendReserve = 3` (config.go:30-33); `instance` defaults to `"gw-1"` (config.go:25).
Divisions that exist, all integer floor through `pool.Share` (`internal/pool/config.go:191`,
refuses a total below N) or `retry.Share` (`internal/retry/config.go:147`):

| Budget | Divided where | Remainder |
| --- | --- | --- |
| `fleet.backend_connections` → `pool.connections`, only when `pool.connections` is omitted | `File.divideFleetConnections` (`internal/config/pool.go:105`), called from `applyDefaults` (`validate.go:30`) | `File.Warnings()` (pool.go:169-186) |
| `fleet.connect_rate_per_s` → the pool's `RatePerSec` | `File.ratePerInstance` (pool.go:98) | `File.Warnings()` |
| `retry.floor` (only while the policy is on) | `File.RetryFloorPerInstance` (`internal/config/retry.go:48`), checked in `validateRetry` (retry.go:83-99) | `retryWarnings` |
| `rate_gate.rate_per_s` **(c10)** | `File.rateGate` (`internal/config/limit.go:48-53`); burst not divided | `rateGateWarnings` (limit.go:68-75) |

`File.validateFleet` (`validate.go:345-381`) refuses a value below 1, a per-instance share
below 1, `pool.connections` above the share, and `backend_connections + BackendReserve >
backend_max_connections`. When `backend_connections` is omitted it is set to
`pool.connections × instances` (validate.go:50-51), so the fleet budget then follows the
per-instance value instead of the other way round. Timeouts nest through
`proxy.Timeouts.Nesting()` (`internal/proxy/config.go:347`), rendered into
`docs/timeout-budget.md`, whose last line is still "Not yet built: drain (chunk 13)."
(written by `internal/shell/contracts_test.go:38`).

**Drain.** The engine has one input, `EvDraining` (`internal/proxy/api.go:49-50`), which
only sets `e.draining` (`engine.go:243-244` on main before chunk 10). `Engine.gates`
refuses at the draining stage with `pgwire.ErrRowDraining` (`53M05`, `lease.go:60-63`),
before the breaker, the rate gate, the coalescer and the queue; the row closes the client
when its status is idle (`pgwire/reply.go:102`, `CloseClientDraining` at
`proxy/client.go:328-329`). A statement inside a transaction on a held lease never reaches
`gates` (lease.go:29-34), so transactions continue. The retry policy refuses while
draining (`proxy/retry.go:172`, `internal/retry/retry.go:231-232`). The engine snapshot has
`Draining` (`proxy/snapshot.go:139`), exported as the gauge `engine.draining`
(`internal/obs/enginesrc/enginesrc.go:106,170`). Nothing outside tests posts `EvDraining`:
SIGTERM or SIGINT cancels a context (`cmd/mini-gateway/main.go:66`), `Shell.Run` calls
`Shell.Close` (`internal/shell/shell.go:218-262`), which closes the listener and aborts every
live connection, and `engineExit` (`internal/shell/engine.go:34-55`) calls
`Engine.Shutdown` (`proxy/engine.go:154-180`, the plain stop). The binary has no drain.

**Many instances.** Nothing runs more than one engine today. `proxysim.BuildWorld`
(`internal/proxy/proxysim/world.go:79`) builds one sim, one network, one fake Postgres
(world.go:111) and one `Harness` (`World.Proxy`, world.go:65). Tier R starts one process
per `StartGateway` (`test/e2e/realtier.go:184`) with instance `"gw-tier-r"` and
`"instances": 1` hard-coded (realtier.go:139, 148). The obs merge exists:
`obs.Merge(reg, instance, snaps...)` (`internal/obs/merge.go:30`), with law tests in
`internal/obs/merge_test.go` (one collector that saw everything, :55; associative and
commutative, :77; high-water by max, :98). The CSV schema already carries an `instance`
column and `run.csv`'s `instances` (`internal/obs/csvflush/schema.go:83`), and
`csvflush.RoundTrip` checks each instance separately; every writer sets `Instances: 1`
(`internal/obs/simrun/wire.go:30`, `internal/shell/admin.go:53`).

## Where the plan's wording meets the code

Each point: the fact, then the decision or the open point that settles it.

1. **"The full fleet block" (8.1).** Fact: all four keys exist and are validated (above).
   What 8.1 asks beyond them: a warning when the reserve does not cover cancels (point 2), a drain bound
   in the nested timeouts (point 6), remainders for every divided budget (point 3), and
   exact integer behaviour at the edges (requirement 9). No new top-level key is needed
   for the static design; orchestrator decision 1.
2. **"A reserve (admin, cancel)."** Fact: the reserve is the constant `BackendReserve = 3`
   for the whole fleet (validate.go:377), but each instance may hold up to
   `pool.max_cancels` cancel connections (`DefaultMaxCancels = 16`,
   `internal/pool/config.go:45`) outside its pool cap (chunk 7 decision 17 and stated
   limit 6: "which the fleet reserve must cover"). Three instances can open 48 cancel
   connections against a reserve of 3. Orchestrator decision 2.
3. **"Remainders are reported, not silently dropped."** Fact: `Warnings()` reports the
   connection and rate remainders (pool.go:177-184), the retry floor and **(c10)** the gate
   rate; `-check` prints them (`cmd/mini-gateway/main.go`, the `*check` branch), and the
   started binary prints them at start. When `pool.connections` is given explicitly with
   a smaller share, the unused part of the budget is not a remainder and nothing says so.
   Open point 1.
4. **Which budgets are per instance.** Fact: `pool.max_connecting`, `queue.capacity`,
   `limits.max_clients`, `limits.max_startup`, `coalesce.*`, `retry.bucket_cap`,
   `rate_gate.burst` and every `limit.*` key **(c10)** are per instance and not divided.
   This is correct for the static design (each instance bounds itself), but each needs its
   row in the guarantees document (survives or multiplies, with the reason). Requirement 6.
5. **"The drain error."** Fact: it exists as an error-contract row: `ErrRowDraining`
   (`internal/pgwire/errors.go:188-189`): `53M05`, "mini-gateway: instance is draining",
   reached No, applied No, "yes, on another instance", closed when idle, refusal class
   `work.RefusalDraining`; it is in the generated `docs/error-contract.md` and in the fault
   matrix (`internal/proxy/matrix.go:146-147`). No new row is needed. Because `gates` runs
   only outside a transaction, the status is always idle when it replies, so "closed when
   idle" means closed right after the reply (`TestDrainingRefusesNewWorkWith53M05AndClosesWhenIdle`,
   `internal/proxy/engine_test.go:66`).
6. **"Bounded by the statement deadline plus one second."** Fact: there is no drain
   deadline anywhere; `docs/timeout-budget.md:57` says "Not yet built". A transaction in
   progress may send further statements after the first, so "lets transactions finish"
   and "bounded by statement + 1 s" conflict for a long transaction. Orchestrator decision 3.
7. **"Every component has a `draining` input … chunk 13 only sequences them" (8.3).**
   Fact: false as built. Only the engine (`e.draining`) and the retry policy
   (`retry.Failure.Draining`) have one. The pool core (`internal/pool`), the admission core
   (`internal/admission`, including **(c10)** `Limit` and `Gate`), the coalescer
   (`internal/coalesce`) and the shell have none. `Engine.stopping` (engine.go:42) is the
   plain-stop flag set only by `Shutdown`; `coalStart` (`proxy/coalesce.go:310`) and
   `fairRedispatch` (`proxy/fairness.go:85`) read `stopping`, not `draining`. What each
   component must do while draining is decision 4; add a draining input to a core only
   where it must behave differently, and say for each core in NOTES.md why it needs none.
8. **"Reports `degraded (draining)` on health."** Fact: `obs.StateDegraded` exists and its
   comment already names draining (`internal/obs/health.go:14-22`); no rule reads
   `engine.draining`. The binary's rules are `enginesrc.HealthRules()`
   (enginesrc.go:410-417, wired at `cmd/mini-gateway/main.go:192`). Health is computed from
   the last published snapshot (decision D12), so with `obs.publish_interval` at 1 s health
   can lag the drain by up to a second. Decision 5.
9. **"Stops accepting new client connections."** Fact: the shell's accept loop
   (`shell.go:326`) runs until `Shell.Close` closes the listener, and `Close` also aborts
   every live connection (shell.go:240-262). There is no way to close the client listener
   alone. The engine accepts every `EvClientAccepted` (`proxy/client.go:76-97`), including
   connections the shell accepted just before the listener closed. Decision 6.
10. **"Idle clients", "transactions in progress" in the engine's terms.** Fact: client
    phases are `cpStartup, cpIdle, cpQueued, cpActive, cpHeld, cpClosed, cpCoalesced`
    (`proxy/client.go:11-18`). Idle = `cpIdle` (no request, no lease). Transaction in
    progress = `inTx` with a lease (`cpHeld` between statements, `cpActive` with a statement
    on the database). Work in progress outside a transaction = `cpQueued`, `cpActive`,
    `cpCoalesced`, a retry pending (`Snapshot.RetryPending`). A client in `cpStartup` is
    neither. An idle client stays open until `timeouts.client_idle` (10 min by default,
    `client.go:395-399`), far past any drain bound. Decision 7.
11. **What is in flight at the instant drain begins.** Fact, per kind:
    queued requests stay in their tenant queue and leave by the existing exits (served,
    `53M01`, `53M03`, `57014`, gone); coalescer waiters already joined wait for their
    flight, and a held flight is still promoted (`coalStart` checks `stopping`, not
    `draining`); a retry granted before drain runs, because a granted retry skips the
    gates (chunk 12 decision 2; `docs/knowledge/retry-policy.md`), while a failure during
    drain is refused by the policy with reason `draining`; a request held back by the
    adaptive limit **(c10)** stays queued and is lent when a lease ends; the rate gate
    **(c10)** sits after the draining stage, so it sees no new arrival during drain.
    Decision 4 keeps all of these as accepted work that is finished, not refused.
12. **"Closes idle database connections as they free up."** Fact: the pool core returns a
    clean released connection to idle and closes idle ones only after `pool.idle_timeout`
    (180 s) or at `Shutdown` (`Engine.coreShutdown`, `proxy/corepool.go:692`). `FixedSet`
    (no `Config.Pool`) keeps every connection open by design. The pool may still dial on
    demand while queued work waits. Decision 4, item 3.
13. **"Refused fast, timed out, cut mid-answer."** Fact: none of the three is counted as
    a class today. Pieces exist: `ByRow[ErrRowDraining]` and `StageRefuse[StageDraining]`;
    deadline exits (`tDBStatement`, `tQueueWait`, `tClientIdleTx` with `25P03`); partial
    replies (`CloseClientPartialReply`, `ErrRowPartialReply`); clients closed by
    `Shutdown` (`CloseClientShutdown`). Decision 8 defines the classes.
14. **"N engines on one event loop with one fake Postgres."** Fact: a second `Harness` on
    one sim collides: `proxysim.New` (proxysim.go:89) listens on `cfg.Addr` (default
    `DefaultAddr = "proxy"`, proxysim.go:21; `BuildWorld` never sets it), draws every
    engine's randomness from the one stream label `"proxysim/engine"` (proxysim.go:100),
    and registers the state name `"proxy"` (proxysim.go:121-122), which `sim` refuses twice
    (`internal/sim/trace.go:214-220`). `Harness.Finish` (proxysim.go:146) quiets and checks
    the whole sim, so with N engines it must run once for the world. `proxysim` is outside
    the frozen `internal/sim` API, so these are changes you may make, additively.
    simnet allows many listeners (`internal/sim/simnet/net.go:92-95`).
15. **"A connection-spreading rule" with no balancer.** Fact: scripted clients take an
    address each (`newSimClient`, `test/e2e/simclient.go:46`; `retryClient.addr`,
    `c12_retry.go:172`), but `workload.Config` has one `Addr`
    (`internal/sim/workload/config.go:137`) and a sim holds one `Workload` (it registers the
    state `"workload"`). The fairness, admission and **(c10)** limit scenarios drive a
    `Workload`. Decision 9.
16. **How an instance is "killed".** Fact: tier S has no kill: `Harness.Close` closes the
    listener and `Harness.Shutdown` runs the graceful `Engine.Shutdown`; simnet can reset a
    connection (`End.Reset`, `internal/sim/simnet/conn.go:251`) but the harness keeps its
    connections in unexported maps (proxysim.go:49-50). Tier R: `Gateway.Stop` sends SIGTERM
    and only kills after 30 s (realtier.go:240-252); there is no SIGKILL method. Decision 10.
17. **Instance ids.** Fact: tier S flushes every engine as `simrun.Instance = "sim-1"`
    (`internal/obs/simrun/simrun.go:31`), tier R as `gw-tier-r`, and the binary defaults
    every process to `gw-1`. Three instances with one id merge into one row set in CSV
    (rows are keyed by instance, `csvflush/writer.go:398-405`). Configuration cannot check
    uniqueness across processes (static design: an instance knows only its own file).
    Decision 11.
18. **"The SQL merge equals the `obs` merge function's output, which checks the merge
    laws with a second implementation" (6.5).** Fact: there is no second implementation;
    the law tests compare `Merge` against one collector that saw everything. Deliverable
    under "In `internal/obs`".
19. **"Fleet settings in the snapshot."** Fact: `InstanceSnapshot` carries `Instance`,
    `Build`, `ConfigFingerprint` (`internal/obs/instance.go:40-47`); nothing exports N or
    the per-instance shares, and `proxy.Config` does not know N (it receives
    `Connections` already divided). Decision 12.
20. **Tier R capacity.** Fact: tier R shares one Postgres cluster: `StartRealEnv`
    (`test/e2e/realenv.go:113`) starts one container with `max_connections = 200`
    (`pgMaxConns`, realenv.go:27); `scripts/tier-r.sh` runs the packages with `-p 1` and
    removes containers and volumes on exit (tier-r.sh:43-47). Three gateways must fit their
    fleet budget, the reserve of decision 2 and the direct arms under 200, and every
    process you start must be stopped by `t.Cleanup`, also when a test fails.
21. **The steady-state soak.** Fact: `scripts/soak.sh` is a "not built yet" skeleton whose
    comment gives it to chunk 14 (`SOAK_MINUTES`), marker `scripts/.not-built/soak`;
    PLAN section 14 gives "Steady state under tenant churn" to chunk 13 in tier S and the
    long run to chunk 14. Decision 13.
22. **`mgctl` "drain state" (section 14).** Fact: `mgctl` is read-only and has no drain
    output; its health command prints every check (`internal/mgctl`,
    `TestHealthPrintsEveryCheckAndExitsByState`); the seeded model run is
    `TestMgctlSeededModelAgainstTheSimulatedGateway` (`test/e2e/c06a_mgctl_test.go:309`).
    A drain rule and drain gauges reach `mgctl health` and `mgctl stats` with no new
    subcommand; add a drain step to the seeded model run.
23. **Generated text that names chunks.** `docs/timeout-budget.md:57` ("Not yet built:
    drain (chunk 13)") and `docs/extension-seams.md:23` ("chunk 13 sequences it") become
    false with this chunk. Change the timeout line through its generator
    (`contracts_test.go:38`). `docs/extension-seams.md` has no generator (no script or test
    writes it) and is reader-facing prose, which is not yours: list the stale line in
    NOTES.md for the prose seat.

## Orchestrator decisions (binding; each open to Nick's veto)

1. **No new fleet key.** The fleet block stays the four keys of 8.1. N is read only from
   `fleet.instances` at load. Anything else is per-instance config, as today.
2. **The reserve check stays as PLAN 8.1 writes it; cancel connections are a warning and
   a stated limit, not a refusal.** Validation refuses, as today, when
   `fleet.backend_connections + BackendReserve > fleet.backend_max_connections` (PLAN 8.1's
   own example — 96 of 120 at N = 3 — must keep loading). Because each instance may also
   open up to `pool.max_cancels` short-lived cancel connections outside its pool, add a
   `File.Warnings()` line (not an error) when `fleet.backend_connections +
   fleet.instances × pool.max_cancels + BackendReserve > fleet.backend_max_connections`,
   naming each term and the largest `pool.max_cancels` that would fit; no overflow in the
   product. No existing config, fixture or test may start failing validation because of
   this chunk. `docs/fleet-guarantees.md` states the limit in the hard-cap row: the fleet
   bound on POOLED connections is the budget; cancel connections are extra, at most
   N × `pool.max_cancels`, and one scenario measures the peak of pooled plus cancel
   connections against `backend_max_connections`. (The orchestrator lists the stricter
   alternative — refusing — for Nick.)
3. **The drain bound is derived, not a key.** Drain bound = `timeouts.statement` + 1 s,
   measured from the instant drain begins. It is a row of `docs/timeout-budget.md` (the
   "Not yet built" line goes), and `Nesting()` gains rows making every wait a drain must
   outlast end before it: `timeouts.queue_wait`, `timeouts.idle_in_transaction`,
   `timeouts.client_write`, `timeouts.cleanup`, `timeouts.reset` against the drain bound.
   A transaction still in progress at the bound is cut (decision 8) — the guarantee is
   "zero cut mid-answer for work that can finish inside the bound", stated with that
   condition everywhere.
4. **What drain does, per component.** (1) Engine: new work from idle clients gets `53M05`
   (exists); all accepted work finishes: queued requests, joined coalescer waiters, held
   flights, granted retries, requests held by the limit, transactions in progress. (2)
   Retry: unchanged (refuses new retries with reason `draining`). (3) Pool core: a clean
   connection released while draining is closed instead of returned to idle, idle
   connections are closed at drain start, and no connection is dialled once no accepted
   work is waiting for one; `FixedSet` closes at the end (a stated limit; the binary always
   runs the pool core). (4) Admission, fairness, limit and gate cores: no draining input
   unless you show one is needed. (5) Coalescer: no new flight can start (the draining
   stage precedes the join); flights finish.
5. **Health.** One new rule (in `enginesrc.HealthRules()` or beside it) returns
   `StateDegraded` with the reason `"draining"` while `engine.draining` is 1. The shell
   publishes a snapshot in the event that starts the drain, so health shows draining at
   once, not at the next interval. `/healthz` stays 200 while degraded (503 only on failed,
   `internal/shell/admin.go:144`), and health, stats and metrics answer until exit.
6. **The shell's drain.** On the first SIGTERM or SIGINT the shell, in order: posts
   `EvDraining{On: true}`; publishes; closes the client listener only (a new method; the
   admin listener stays); keeps every live connection; waits until the engine reports the
   drain complete or the drain bound passes; then runs today's path (`Engine.Shutdown`,
   final publish, `closeObs`) and exits 0. A second signal during drain ends it at once
   by that same path. A connection accepted before the listener closed completes startup
   and its first request gets `53M05`.
7. **Idle clients and the end of the drain.** Idle clients are not closed at drain start:
   a client that sends work while the drain is still waiting on other work gets `53M05`.
   The drain is complete when no client has work in progress or a transaction open, no
   retry is pending, and no lease is lent (point 10's definitions). Then the remaining
   idle clients (and clients still in startup) are closed with a new close reason of their
   own, counted apart from the three failure classes because they had nothing
   outstanding. With no work in progress at drain start, an instance exits at once.
8. **The three classes.** Over one drain, every request answered or ended after drain
   begins is in exactly one of: served (complete reply); **refused fast** (`53M05`);
   **timed out** (ended by its own deadline: statement, queue wait, idle in transaction);
   **cut mid-answer** (the client was closed by the proxy, at the drain bound or at a
   second signal, while it had an accepted request without a complete reply or a
   transaction open); plus the existing exits that are not the proxy's doing (client gone,
   cancel `57014`, shed `53M01`/`53M03`, Postgres errors), counted under their own rows.
   Engine counters for each class, conserved on every exit path. Target for cut: 0.
9. **Spreading is test code.** Tier S: scripted clients are given an instance address by
   a stated rule (client i → instance i mod N; a pinned tenant → one named instance;
   after a refusal `53M05` or a lost connection, a reconnecting client moves to the next
   live instance). Workload-driven scenarios get a test-side front listener in
   `test/e2e` that accepts at the workload's one address and relays each connection to an
   instance by the same rule (the style of `retryRelay`, `test/e2e/c12_relay.go`). Tier R:
   the test client harness spreads over `[]*Gateway`; `cmd/loadgen` keeps one `-addr`
   unless you need several for tier R, in which case open point 9.
10. **A kill is process death.** Tier S: a new `proxysim` method closes the instance's
    listener, resets every client and database connection of that harness at one instant
    and stops delivering events to its engine (no `Shutdown`, no reply). Tier R: SIGKILL.
    The killed instance's database connections end when the fake (or Postgres) sees the
    reset; the fleet connection bound is asserted including them until then.
11. **Instance ids.** Every engine of a fleet scenario has its own id (`sim-1` … `sim-N`
    in tier S; `gw-1` … `gw-3` in tier R), and every fleet SQL check fails closed when the
    number of distinct instances in a run differs from `run.csv`'s `instances`. The
    guarantees document states that unique ids are the operator's job.
12. **Fleet settings in the snapshot.** A small read-only source exports gauges for N, the
    fleet budgets and this instance's shares (connections, connect rate, retry floor, gate
    rate), from the loaded config; no decision reads them (PLAN 7.2). Name the component
    (`fleet` is suggested) and add its catalog rows.
13. **Steady state.** A tier S scenario with tenant churn runs inside the landing gate's
    sweep at a stated virtual length that fits the time budget; a long variant of the same
    test (same checks, longer length, a separate test name the sweep does not match) is run
    by hand before you report, and its numbers go in NOTES.md; chunk 14's `soak.sh` will
    run it (leave its marker). It runs ONE instance with the full shipped stack: sizes are
    per instance and nothing is shared between instances in a static fleet; say so in the
    guarantees document.
14. **Kill-at-80%-load arithmetic.** "80% load" is 80% of the fleet's service capacity
    (fleet connections ÷ service time), stated in NOTES.md for the shape you choose.
    "Goodput settles near two thirds" is checked as a band you state and derive
    (survivors at 120% of their capacity serve at most their capacity), against a control
    run of the same seed.

## Deliverables

### `internal/config`

The fleet block complete (decisions 1–3): the cancel-connection warning (decision 2); the drain bound
and its nesting rows; a remainder line in `Warnings()` for every divided budget (open
point 1); every error names its key and joins in `File.validate`; `example.json` stays
valid. Exact integer behaviour at N = 1, at N larger than a budget (refused, naming the
key), at budgets equal to N, at the largest values (`proxy.MaxConnections = 4096`, the rate
and floor maxima); no overflow in `instances × max_cancels` or `pool × instances`
(validate.go:51) at the largest accepted values.

### Drain, across engine and shell

- `internal/proxy`: the drain sequence of decisions 4, 7 and 8; a drain-complete signal
  the shell can read without a snapshot (an `Engine` method, read on the engine
  goroutine); the new close reason; class counters in `Snapshot`; `Engine.Invariants`
  extended (draining implies no new lease for a request accepted after drain began; class
  counters conserve; the pool core holds no idle connection while draining once the
  queue is empty); `Quiesce` and `Shutdown` extended.
- `internal/pool`: the draining behaviour of decision 4 (3), with `Snapshot`, `Check` and
  `Quiesce` covering it and a fuzz-model update (see "Fuzz").
- `internal/shell` and `cmd/mini-gateway`: decision 6; listener-only close; the drain bound
  on the shell's clock; exit status.
- `internal/obs/enginesrc` (or a new source): the health rule, drain gauges (draining,
  clients remaining by phase, work in progress, the three class counters, idle clients
  closed at the end), catalog rows; `docs/csv-schema.md` regenerated.

### In `internal/obs`

A second, independent implementation of the merge used only by tests (a plain map-based
sum and max over points, a bucket-by-bucket sum over histograms, written without calling
`Merge` or its helpers), and property tests that `Merge` equals it for random snapshots of
1 to N instances, plus identity, commutativity, associativity and high-water-by-max. Make
the collector's instance id and the run's `instances` settable for tier S
(`simrun.Instance`, `wire.go:30`) without changing any one-instance output byte.

### Multi-instance harnesses

- `internal/proxy/proxysim`: an N-instance world beside `BuildWorld` (do not change
  `BuildWorld`'s behaviour): one sim, one network, one fake; N harnesses, each with its own
  address, stream label, state, invariant and quiesce names; one world-level finish; a
  fleet invariant registered once (sum of open + connecting across engines ≤ the fleet
  budget, and the fake's `ConnsOpen` ≤ it, at every event); the kill of decision 10.
- `test/e2e`: the spreading rule of decision 9; fleet scenarios built from `config.Parse`
  of a fleet JSON per instance (the pattern of chunk 10's `limit-defaults-stall`,
  `test/e2e/c10_limit.go:443` **(c10)**), so the shares come from `internal/config`'s
  division and not from hand arithmetic, with `File.Proxy` (`internal/config/build.go:21`)
  giving each engine's `proxy.Config`; CSV flush of all N instances into one run directory.
- Tier R: `GatewayOpts` gains the instance id and the fleet block; a spreading `Dial`; a
  `Kill` (SIGKILL) beside `Stop`; three gateways against the one shared cluster.

### `docs/fleet-guarantees.md` — generated, held by a test

Generated from scenario output, never hand-edited: a generator under
`scripts/gen-docs.d/` (the pattern of `c06-contracts.sh`: `--check` diffs, no argument
rewrites), driven by a Go test that runs the fleet scenarios at a fixed seed set (or reads
a committed results file the same test regenerates — open point 7) and renders one row per
row of PLAN 8.2 plus the per-instance keys of point 4: guarantee, "at N instances"
(multiplies / weakens / survives, with its condition), why, the scenario, and **the
measured number** of the claim below. A stale number fails G8 (`gen-docs.sh --check`).
`tools/lint-rules/prose-paths.txt` already denies the path. The document describes the
software only.

### Reports and operator tools

The story report (`scripts/report.sh`, `test/analysis/report/`) gains a fleet section when
a run holds more than one instance: per-instance and merged totals. `mgctl`: point 22.

## Mechanism rows

**Fleet division.** Where it sits: configuration load, once. Numbers: N; the fleet
connection budget, connect rate, retry floor, gate rate; the reserve (admin), with a warning when N × cancels does not fit beside it.
What the caller gets when it binds: the process refuses to start, naming the key; a
remainder is a warning line. Signal: the fleet gauges of decision 12; the warnings printed
by `-check` and at start.

**Drain.** Where it sits: the shell's signal handling, the engine's draining stage, the
pool's release path. Numbers: drain bound = `timeouts.statement` + 1 s. What the caller
gets: new work, `53M05` and the connection closed (pre-forward, safe to retry elsewhere);
work in progress, its normal reply; work still open at the bound, the connection closed
(counted cut). Signal: health `degraded` with reason `draining`; the drain gauges; the
three class counters.

## Requirements from the reviews of chunks 9–12 (binding; each cost a repair round)

1. **The full shipped stack and the binary's defaults in every scenario**: every instance
   of every fleet scenario runs admission queues, the pool core, the fair dispatcher, the
   coalescer, retry at its default, and **(c10)** the adaptive limit and the gate as the
   binary sets them, built through `internal/config`. A departure from a default is one
   line in NOTES.md saying why. `Engine.Invariants` runs per instance after every event,
   AND a fleet check across instances (the fleet invariant above) runs after every event.
2. **Claims carry their conditions**: spreading rule, load, service time, pool size, N,
   what is not preempted, which queue rule. No bare "never" or "always". Where a bound
   depends on the shape, give the general bound beside it.
3. **A comparison or ablation arm is REQUIRED to fail its product check**, by an
   assertion in Go and one in SQL: **budgets not divided** (each instance given the fleet
   budget) must break the fleet connection bound and the fleet dial rate; **drain off**
   (the plain stop at the signal) must cut requests mid-answer; the coalescer-off arm of
   the hot key must exceed N reads; the undivided gate rate must exceed the fleet rate.
   An arm that only runs proves nothing.
4. **No verdict from the wall clock in tier S**: virtual time and counts only. Tier R
   thresholds are ratios between arms run back to back, or exact counts (cut = 0), with
   stated margins; the drain bound in tier R is asserted with a stated margin above the
   bound, never as a race.
5. **Equalities hold on every exit path**: served, shed, cancel, client gone, breaker
   flush, drain refusal, drain-bound cut, second signal, kill, `Shutdown`. Test each path
   for every equality you put in `Check`, `Engine.Invariants` or SQL; every such test
   asserts first that its path was reached (chunk 10 review 1: an exit test that never
   reached its exit).
6. **SQL fails closed**: a missing run, a missing arm, a missing instance, a missing flush
   inside a window under test (e.g. no flush between drain start and exit), or no rows
   for the metric under test all fail. Each fleet SQL file has its `-- requires:` line.
7. **Counters conserve per instance and summed over the fleet**, with one mutation in the
   table of mutation proofs for each conservation line; high-water gauges never fall.
8. **A randomized engine test over drain beginning at every stage of a request**
   (startup, idle, queued, coalesced waiter, held flight, active, held transaction, retry
   pending, held by the limit, mid-reply, resetting), with the queue rule, flights,
   retries and the limit active, checking `Invariants`, the class conservation and
   `Quiesce` after `Shutdown` (the pattern of chunk 10's
   `TestJoinLimitRandomFlightsRetriesGateArrivalsAndBreakerTransitionsKeepTheInvariantsAndTheLimitsBooks`
   **(c10)**, `internal/proxy/join_limit_ops_test.go:205`).
9. **Integer division exact** at N = 1, N larger than a budget, a budget equal to N, and
   the largest values; every `now + d` saturates (the drain bound near the largest instant).
10. **Each mechanism has a fast test without Docker that fails when it is removed**:
    division, the reserve term, the nesting rows, the listener-only close, the health rule,
    each drain behaviour of decision 4, the class counters, the fleet invariant, the kill.
11. **A test asserts its configuration took effect** (chunk 12 review 3): a fleet
    scenario checks that each engine's pool cap is the divided share and its instance id
    is its own before it checks anything else.

## Tests (write these first)

**Unit and property (`internal/config`, `internal/pool`, `internal/obs`, `internal/proxy`).**
Division tables (N = 1, 2, 3, 7, N > budget, budget = N, largest); remainders reported for
each budget; the reserve (equality: exactly at the limit passes, one over
fails); nesting rows at equality; the merge against its second implementation; the pool's
draining behaviour against its reference model; every drain behaviour as an engine test on
both pools; the randomized drain test (requirement 8).

**Shell (`testing/synctest`, `-race`).** SIGTERM path: health degraded `draining` in the
first published snapshot; listener closed and admin answering; a transaction in progress
finishes; an idle client's next request gets `53M05`; exit at completion; exit at the
bound with the open transaction counted cut; a second signal; no goroutine left beyond the
baseline. The existing `internal/shell/shutdown_test.go` still passes.

**Tier S, three instances (PLAN chunk 13 tests, section 14 rows).** Each with replay,
recovery, quiesce, counters-must-move, a planted-fault canary and its ablation:

- **Reconnection storm split across 3**, with the 1,000-connect hard cap ×3 and the cold
  start of all three as arms (reuse `StormSpec`, `test/e2e/c07_scenarios.go:83`).
- **Hot key seen by 3 coalescers** (reuse `HotKeySpec`, `c11_coalesce.go:90`), connections
  spread evenly, both join modes; coalescer-off arm.
- **Tenant pinned to one instance** against tenants spread over three, for fair share and
  for the rate gate (reuse `NoisySpec`, `c09_fairness.go:113`; **(c10)** `GateSpec`).
- **Retry storm at 3** (reuse `RetryStormSpec`, `c12_retry.go:122`).
- **Backend stall at 3** (reuse **(c10)** `StallSpec` and `RunLimit`,
  `test/e2e/c10_limit.go:116, 332`), with chunk 10's stated limit 12 as a condition.
- **One instance killed at 80% load**, then restarted.
- **Rolling restart with drain** (each instance drained, stopped and restarted in turn
  under load), with the drain-off arm.
- **Results through the proxy equal results direct** and **transaction integrity**, at 3.
- **Steady state** under tenant churn (decision 13).

**Tier R (three processes, one shared cluster).** Reconnection storm, one killed at load,
rolling restart with drain. Exact: cut = 0 with drain; cut > 0 in the SIGKILL arm;
connections seen by Postgres (`pg_stat_activity`, as chunk 7's tier R reads it) ≤ the
fleet budget plus the reserve. Ratios between arms for anything timed.

**Config validation tests** (PLAN): bad divisions, budgets over the database limit,
timeouts that do not nest, each naming its key; `mini-gateway -check` prints every
remainder.

**CSV-flush assertions (G7, `test/analysis/<scenario>/`).** Fleet totals as SQL sums over
the three instances' rows (connections ≤ fleet budget, hot-key reads ≤ 3); the SQL sum and
bucket merge equal `obs.Merge`'s output written by the test into the run directory;
size gauges level off at three points; requests cut mid-answer during drain = 0, and > 0 in
the drain-off arm joined by seed; every file fails closed per requirement 6.

**Planted-bug canaries** (one per mechanism a reviewer will revert): division skipped; the
the cancel-connection warning dropped; the drain bound not armed; the pool returning a
released connection to idle while draining; the listener left open; the health rule
missing; a class counter not incremented on one path; the fleet invariant summing one
engine. `proxy.Plant` is a `uint16` (`internal/proxy/config.go:137`); bits 0–5 and 12–15
are taken **(c10)**, so 6–11 are free — check your base, or give the plants a type of
their own.

**`Engine.Invariants`**: a test that fails when your block is removed, matching the
specific message (chunk 7 review 3: a canary matching a substring proved nothing).

## The claims (an adversary will try to break each)

Every claim below names its condition, its scenario and the number
`docs/fleet-guarantees.md` must carry. "Measured" means printed by the scenario and
rendered into the document by the generator.

### The rows of PLAN 8.2

1. **Hard cap — multiplies; the fleet bound holds because the pool is set from the fleet
   budget.** Condition: every instance's `pool.connections` is its share of
   `fleet.backend_connections`; cancel connections are outside the cap and counted apart.
   Scenario: storm split across 3 (and 1,000 connects ×3). Number: fleet budget; measured
   peak of fleet open + connecting (exact, every event) and the fake's `ConnsOpen.Peak`;
   per-instance peaks; the undivided arm's peak (must exceed the budget).
2. **Creation rate — multiplies; divided by N.** Condition: per-instance rate = floor of
   `connect_rate_per_s` ÷ N. Scenario: the storm and the cold start of all three. Number:
   the largest fleet dial count in any window of stated length against the fleet rate
   × window (+ N for the first slot of each instance, if that is the exact bound — derive
   it); the undivided arm's count.
3. **One read per hot key — weakens to at most N reads per burst.** Condition: connections
   spread over all N; a burst within one flight's lifetime per instance. Scenario: hot key
   seen by 3 coalescers, both join modes. Number: exact database reads of the key from the
   fake's statement log (≤ 3), and the N = 1 and coalescer-off arms beside it.
4. **Queue-wait bound — survives.** Condition: per instance, both queue rules, LIFO as
   shipped. Scenario: every 3-instance scenario. Number: each instance's largest served
   queue wait against its rule's bound.
5. **Fair share — survives when tenants are spread evenly; weakens when a tenant's
   connections land on one instance.** Scenario: a tenant pinned to one instance against
   tenants spread over three, and the all-spread arm. Number: the pinned tenant's fleet
   share (served ÷ total served, and its p99 against the spread arm), both arms.
6. **Rate gate — multiplies; divided by N; weak when a tenant is unevenly spread.**
   Condition: burst not divided (chunk 10 decision 5), so the fleet allows at most
   rate × W + N × burst. Scenario: same as 5, gate on. Number: fleet allowed per window for
   a spread tenant and for a pinned tenant against the fleet rate; the undivided arm.
7. **Retry budget — the ratio survives; the floor multiplies and is divided by N.**
   Condition: chunk 12's narrowed claim 5 (retries ≤ attempts ÷ 10 + carried credit ≤ cap
   per instance), so the fleet's largest burst is N × cap. Scenario: retry storm at 3.
   Number: fleet retries ÷ fleet first attempts in every window; per-instance ratios; the
   fleet's retries before any deposit against the fleet floor.
8. **Adaptive limit — survives.** Condition: chunk 10's stall shape with `queue.interval`
   above the stall (stated limit 12). Scenario: backend stall at 3. Number: each limit's
   lowest value in the stall, the sum of the three limits (≤ the sum of ceilings at every
   event), completions until each is back at its ceiling.
9. **Coalescing safety, error contract, TLS — survive.** Condition: local to a connection
   or an instance. Scenario: every fleet scenario's per-instance `Invariants`; results equal
   direct at 3. Number: none measured; the document names the checks.
10. **Metrics — per instance, merged outside.** Scenario: every fleet run. Number: rows
    compared between SQL and `obs.Merge`, mismatches (0); the merge-law test's case count.
11. **Loss of an instance — survivors receive its clients as a reconnection burst; they
    shed rather than queue; the fleet connection bound holds.** Condition: decision 14's
    load; reconnects move to the next live instance. Scenario: one of three killed at 80%
    load, then restarted. Numbers: goodput after the kill as a fraction of before (in the
    stated band near 2/3), survivors' largest queue wait (within the rule's bound) and
    sheds (> 0), the fleet connection peak including the dead instance's connections until
    they close, goodput after the restart.
12. **Per-instance budgets (point 4) — survive or multiply as stated.** Number: the key and
    its fleet total (e.g. N × `queue.capacity`), from config, one row each.

### Drain

13. **Health**: from the event that starts the drain until exit, health is `degraded` with
    reason `draining`; health, stats and metrics answer throughout.
14. **No new connection** is accepted after the listener closes; one accepted just before
    gets `53M05` on its first request.
15. **New work is refused fast**: a request from an idle client during drain gets `53M05`,
    never reaches the database, is never queued or coalesced, and is counted refused fast.
16. **Accepted work finishes**: a request queued, coalesced, held by the limit, waiting to
    retry, or on the database at drain start, and a transaction in progress, ends with its
    normal reply when it can end inside the drain bound.
17. **Bounded**: the instance exits no later than the drain bound after drain begins
    (tier S exactly, tier R within a stated margin), and at once when nothing is in progress.
18. **Idle database connections close as they free up**; no dial after the last queued
    request has a connection; at exit the pool holds nothing.
19. **Three classes**: every request after drain begins ends in exactly one class or one
    existing exit (decision 8); the counters conserve per instance and over the fleet, on
    every exit path including the second signal and `Shutdown`.
20. **Rolling restart**: with drain, zero requests cut mid-answer; refused-fast and
    timed-out counts reported (measured, in the document); with drain off, cut > 0.

### The rest

21. **Validation**: every per-instance value ≥ 1; remainders reported for every divided
    budget; budget + reserve ≤ the database's limit, refused otherwise, and a warning when N × cancels does not also fit; timeouts nest including
    the drain bound; each failure names its key; exact at the edges of requirement 9.
22. **Static**: no instance reads anything about another at run time; the only source of
    N is the loaded file (a test that the engine and shell packages import nothing new
    for this, and that no fleet key is read after load).
23. **The merge**: `Merge` equals the second implementation; SQL sums and bucket merges
    equal `Merge`.
24. **Steady state**: under tenant churn every size gauge (listed in NOTES.md from the
    catalog) levels off at three points by the stated tolerance.
25. **`Engine.Invariants` and the fleet invariant cover drain and the fleet**, and a test
    fails if either block is removed.
26. **Replay and flush**: every scenario replays bit-identically per seed, all N
    instances' flushed files included; flushed files agree with the snapshots per instance.
27. **The fuzz target** (below): bounded decoding, no seed from a hash, finds its plant.
28. **The document**: `docs/fleet-guarantees.md` has a measured number for every
    "weakens" and conditional row; changing a scenario's result makes G8 fail.

## Gate time (binding, with numbers)

The gate is near its limits (STATE.md, "Other open items": the sweep stage G4 about 44 of
its 60 minutes with chunk 10, the CSV stage G7 about 42 minutes; chunk 10's join measured
the sweep at 1,528 s and CSV at 3,737 s). Your share:

- **Sweep (G4)**: at most **10 minutes** added, measured on the loaded host. Every
  three-instance scenario caps at **3 seeds** (`fleetSeeds = 3`, the pattern of
  `fairSweepSeeds` in `test/e2e/c09_fairness_test.go`); the steady-state scenario at 1
  seed in the sweep at its gate length; scenarios that share nothing run with `t.Parallel`.
  Choose shapes small enough (the storm and the hot key need not be 1,000 clients per
  instance; state the shape and why the claim still shows).
- **CSV (G7)**: at most **8 minutes** added and about **300 MB** of flushed files over your
  sweep runs; a flush interval per scenario that keeps flushes per run bounded (chunk 10
  review 1: idle-timeout bloat gave 114 flushes and 26 MB per run). Report MB and seconds.
- **Unit (G3)**: at most **3 minutes** added; heavy scenarios skip under `-short`, also
  where `internal/obs/simrun` runs them.
- **Tier R (G6)**: at most **6 minutes** added. Three processes share the one cluster;
  every process and every volume you create is removed on success and on failure.
- The long steady-state run is NOT in the landing gate (decision 13); the gate holds the
  same checks at the gate length.
- Nothing the landing gate needs is behind an environment variable of yours; the gate's
  own switches (`SWEEP_SEEDS`, `RUN_DIR`, `DST_SEEDS`, `MG_TIER_R`, `MG_FUZZ_PLANT`) are set by
  its scripts.
- Report measured times for each of the four stages and for each scenario over its seeds.

## Observability obligations (landing gate — PLAN.md 7.6)

Instance id and fleet settings in the snapshot (decision 12). Drain: draining, clients
remaining by phase, work in progress, refused fast, timed out by deadline, cut, idle
clients closed at the end, database connections closed by drain. Conservation: during a
drain, requests after drain began = served + refused fast + timed out + cut + the existing
exits, per instance and summed over the fleet; `ByRow[draining]` = `StageRefuse[draining]`
= refused fast; on every exit path including `Shutdown`. Merged fleet view in the scenario
reports. Coverage-table rows (7.5: Health, draining). Health: `degraded (draining)`.

## Steady-state row

What grows: per-tenant state in every component (admission tenant queues, fairness active
tenants, **(c10)** gate states, coalescer no-share entries, obs per-tenant label sets,
clients). What removes it: each component's eviction or cap. Gauges: each one's size gauge
and high-water mark. After quiesce: nothing held, no timer. Drain grows nothing; a draining
instance holds only work accepted before the drain began.

## Fleet row (PLAN 12.3 item 10)

This chunk adds the drain and the fleet config. Drain: **survives** (each instance drains
itself; the others receive its clients as they reconnect, which claim 11 measures as a
burst). Fleet config: the divisions are the multiplies rows above.

## Fuzz (PLAN 6.6)

Extend `FuzzEngineOps` (`test/e2e/fuzz_test.go:44`, operations in `test/e2e/opfuzz.go:41-62`)
with a drain operation (and, if you need it, a second-signal operation) appended after
the existing kinds, so earlier inputs decode as before and the pinned inventory of
simulator-dependent targets (15, `agent_work/adversarial/cr01-shrink-fuzz-rules/adv_test.go:368,474`)
stays green. If the pool's draining behaviour changes `FuzzPoolOps`
(`internal/pool/pool_test.go:252`), extend its model the same way. The seed is a constant or
a dedicated prefix, never a hash of the input; `scripts/fuzz.sh` reports executions per
second; an unplanted run passes for 30 s; a planted ordering bug (drain beginning between
a lend and its first write) is found inside the gate's 20 s and `scripts/fuzz-plant.sh`
gains the plant. If you add a new target, say so at the top of NOTES.md: the orchestrator
re-pins the inventory. On Go's bare `context deadline exceeded` re-run once; never edit
`fuzz.sh`.

## Size

PLAN.md estimates about 900 product lines, ×2. The builder rules' split rule applies. If
you must split, priority is: config (division, reserve, nesting) and the engine's drain
with its counters; the shell's drain and health; the N-instance world, the fleet invariant
and the storm, hot key and drain scenarios; the generated document with the rows measured
so far; the remaining tier S scenarios; tier R; the report and `mgctl` items last. A split
must still leave every row of the document with a number or the word "not measured" and
the reason, never a guess.

## Open points for the builder to decide and record

1. How the unused budget is reported when `pool.connections` is set below the share, and
   whether the derived `backend_connections` (validate.go:50-51) gets a warning.
2. The engine API that tells the shell the drain is complete, and whether the drain bound
   lives on the engine's timer (virtual time, testable in tier S) or the shell's clock, or
   both.
3. Whether clients in startup at drain start are let finish startup or refused at startup
   (a FATAL needs an error row; prefer the first).
4. The pool's draining interface and its behaviour for a connection in clean-up or reset
   when drain begins.
5. The scenario shapes (clients, pool sizes, service times, loads) that fit the gate
   budget, and why each claim still shows at that size.
6. The steady-state scenario: tenants configured and active, churn period, virtual length
   (gate and long), the three sample points, each gauge's tolerance.
7. Whether the guarantees generator runs the scenarios itself or reads a results file a
   test regenerates and holds; either way a stale number must fail G8, and its run time is
   inside the gate budget.
8. The window length for the dial-rate claim and the exact fleet bound with the first
   slot of each instance.
9. Whether tier R drives load with the test clients or with `cmd/loadgen` (and, if
   loadgen, a multi-address flag with its own tests).
10. How tier R shows the drain bound and the kill without the wall clock deciding a
    verdict (ratios, exact counts, margins).
11. The stated band for "goodput near two thirds" and its derivation.
12. The names of new keys of observability (component, metrics), close reason and
    counters.

## Practical notes (binding)

- Other agents share the 4-core machine. No whole-repository `go test ./...` in the
  foreground. Long commands run in the background with output to a file and a `-timeout`.
  Fast checks, often: `go test ./internal/config/... ./internal/proxy/... ./internal/pool/...
  ./internal/shell/...`, `GATE_ONLY=G0,G1,G2`.
- The full `scripts/gate.sh c13-fleet-drain` runs ONCE at the end, detached, on a clean
  committed tree. If it is red only on a time limit or on an earlier chunk's load-sensitive
  test (`TestTierRSlowReader`, `TestFuzzPoolOpsCostIsBounded`, `TestTierRFairNoisyNeighbour`),
  record that and stop; do not loop on it.
- Tracked harness files under `agent_work/adversarial/*/` that a test run rewrites are
  restored with `git checkout -- agent_work/adversarial` before you commit. Never edit them.
- Keep edits to shared files additive: a new file, a new block at the end, a new key
  section; never reorder or reformat. Do not change another stage's defaults.
- New scenarios, SQL and gate extras go in files of your own (`test/e2e/c13_*.go`,
  `test/analysis/fleet-*/`, `agent_work/chunks/c13-fleet-drain/gate/extra.sh`).
  Generated documents are regenerated with `scripts/gen-docs.sh`, never hand-edited.
- Nothing reader-facing mentions how the work was made: metric help texts, error
  messages, warnings and generated documents describe the software only (no chunk
  numbers, no "not yet built").

## Standing lessons (binding)

1. **Time passes before the event.** Every operation first expires what is due at or
   before `now`, then applies the event. A request whose deadline equals the drain bound is
   timed out, not cut; test at equality.
2. **Every listed test must be able to fail.** Prove the important ones by mutation in a
   scratch copy (`/tmp/zgw-c13/`); record mutation and failing test in NOTES.md.
3. **A scenario check holds on every seed by construction**: write in NOTES.md why it
   cannot race. Sweep each light new scenario at 200 distinct seeds before you report
   (seed by seed with `-seed=N` where a per-call cap applies), and each heavy three-instance
   scenario at no fewer than 30, background, two at a time; then `scripts/csv-assert.sh`.
   Record the counts.
4. **The fast set stays under five minutes** (`scripts/ci-fast.sh`, `go test -short`).
5. **Scenario facts**: the fake charges its service time to `DISCARD ALL` too unless the
   time is per kind (`fakepg.Service.PerKind`); a `Quiesce` right after traffic fails inside
   the tenant queue's 16-interval quiet window; the binary's 5 ms queue target sheds what
   waits behind a slow database; one Workload per sim; tier R shares one Postgres cluster.
6. **The simulator API is frozen** (`freeze-sim`): `proxysim` and `test/e2e` are yours to
   extend additively; an unavoidable change under `internal/sim` is additive and listed at
   the top of NOTES.md under "Simulator change requests".

## NOTES.md (`agent_work/chunks/c13-fleet-drain/NOTES.md`)

What you built; each orchestrator decision as built and each open point decided; EACH
CLAIM WITH ITS TEST (file and name), its condition and its measured number; the table of
mutation proofs (one per conservation line and per canary); the seed sweeps with counts;
measured gate times per stage and per scenario, and MB flushed; every generated row you
add or change with the test that shows the software doing what it says; **Shared files**
(every file outside your own new files that you touch: `internal/proxy/*`,
`internal/proxy/proxysim/*`, `internal/config/*`, `internal/pool/*`, `internal/shell/*`,
`cmd/mini-gateway/*`, `internal/obs/*`, `test/e2e/{spec,simtier,realtier,realenv}.go`,
`scripts/fuzz-plant.sh`, `scripts/gen-docs.d/`, `tools/lint-rules/*`, `agent_work/INDEX.md`);
**Changes to earlier chunks' tests**, each with its reason;
deviations; stated limits (at least: unique instance ids are the operator's job; a
transaction longer than the drain bound is cut; `FixedSet` does not drain its
connections; the fleet's banked retry credit is N × cap; the gate's fleet burst is
N × burst; fairness and the gate are per instance; anything static that a dynamic fleet
would change, stated as a limit and nothing more); the commands to run every test; fuzz
targets with seed sources; simulator change requests; index rows. A short knowledge note
`docs/knowledge/fleet-drain.md`, and corrections to `docs/knowledge/*` pages this chunk
makes stale (e.g. pool-core on draining, walking-skeleton on the draining input).

## Finish

As the builder rules say: `gofmt -l .` empty; build and vet green; your packages on the
determinism and race lists where new; the tests green; the gate at the build stage on a
clean committed tree (delete the generated `gate/result.json` if untracked); NOTES.md
complete as above; `git status` clean; nothing pushed. Print the summary the rules ask for
(commits, test counts, gate result, product and test line counts, deviations), then a
final line containing exactly AGENT-DONE.

## Orchestrator's note on your base (binding; added at dispatch, 2026-11-28)

Your branch is cut from the tip of `work/c10-limit-gate` (`5ff89dd`), not from main: chunk 10
is built, joined with chunks 11 and 12, reviewed three times and closed, and its diagrams
are done, but its chapter is not written yet, so it has not landed. For you nothing
changes: chunks 0–12 are all in your tree, the `ls` check at the top passes, and the
identifiers marked **(c10)** are final (re-check them with grep as told). Three rules follow:

- "main" in this brief means your base commit `5ff89dd`. Use `git diff 5ff89dd..HEAD` for
  your own changes; do not merge, rebase or fetch anything.
- Chunk 10's Go files will later receive doc comments from the prose seat, on another
  branch. Do not add, move or reformat anything in chunk 10's files beyond the lines your
  work needs, so that merge stays trivial; list every chunk 10 file you touch under
  "Shared files" in NOTES.md.
- Do not touch `book/`, `README.md` or `docs/c4/`.
