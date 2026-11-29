# Chunk 13 — Fleet configuration and graceful drain: builder notes

Branch `work/c13-fleet-drain`, cut from `5ff89dd` (the tip of `work/c10-limit-gate`; chunk 10's
files are present: `ls internal/admission/limit.go internal/admission/gate.go
internal/proxy/limit.go internal/config/limit.go` passed). Every **(c10)** identifier of the brief
was re-checked on this base with grep and matched (`File.rateGate`, `rateGateWarnings`,
`admission.Limit`/`Gate`, `StallSpec`, `RunLimit`, `limit-defaults-stall` pattern
`BinaryDefaults`); `proxy.Plant` bits 6–11 were free.

New fuzz target: none (FuzzEngineOps gained an operation; FuzzPoolOps is unchanged: no byte decodes
to the drain operation, `TestPoolDrainIsNotDecodedFromFuzzInput`).
The inventory of simulator-dependent targets is unchanged.

Simulator change requests: none. Nothing under `internal/sim` changed; `proxysim` and `test/e2e`
were extended additively.

## SPLIT-REQUEST (withdrawn in the repair round)

The first build split off three items. The orchestrator declined the split (repair decision b);
all three are built in the repair round: the retry storm at 3 (claim 7), the story report's fleet
section and the `mgctl` drain step. See "Repair round".

## Repair round (review 1, adversarial results)

Base merged first: `324c1f1` (chunk 10 with its gate repair), merge commit `c9c9dc0`; no conflict
(STATE.md already equal to theirs; the simrun baseline merged cleanly).

### Orchestrator decisions for this round (each open to Nick's veto)

- (a) Findings 1, 2, 3, 5, 7, 8, 9 and every part of 10: fixed, each with a test that fails before
  the fix (SQL: a mutation of the flushed CSV, listed below).
- (b) Finding 4, the split request: declined; all three items built in this round.
- (c) Finding 6 / `TestAdv_21_TimeoutNesting`: the loader (`internal/config`) refuses a
  drain-nesting violation naming the key; `docs/timeout-budget.md` ("refuses the file otherwise")
  is now true as generated. The engine-level `proxy.Config` used directly by unit tests stays
  unchecked (not the user-facing contract). The shipped defaults and `example.json` load.
- (d) Claim 3 narrowed (accepted), (e) claim 16 narrowed (accepted): see "Narrowed claims".
- (f) The nine heavy three-instance scenarios run once on 30 seeds (see "Seed sweeps"); the gate's
  sweep keeps 2.
- (g) Gate time: see "Gate times and sizes".

### One line per finding and per broken attack

| Item | Result |
| --- | --- |
| R1 MAJOR endDrain / Shutdown dispatch a queued write | **fixed** `5852b8e`: `dispatch` and `dialMore` do nothing once `dr.done` or `stopping` (`Engine.closingDown`). Regression: `TestDrainBoundForwardsNoQueuedWriteWhileItClosesTheClients`, `TestShutdownForwardsNoQueuedWriteWhileItClosesTheClients` (`internal/proxy/drain_repair_test.go`; both failed before: "the queued write was forwarded to database connection 2"). The randomized drain test now fails any client statement written after the engine began closing its clients (`drainOpsRig.watch`); with the fix reverted it fails at seed 46 ("BEGIN forwarded to database connection 4") |
| R2 MAJOR fleet SQL fail open | **fixed** `31a97ab`: spread/pinned under one scenario `fleet-fair` (arms base, pinned); `fleet-gate` (base, pinned, undivided) with the undivided arm required to exceed the base arm's fleet bound by seed and the pinned tenant on at most one instance; hot key counts `fakepg.statements{mode=read}` and requires the coalesce-off and one arms; `fleet-kill` checks join from `runs` with `coalesce(sum, 0)`; every file has a per-seed missing-arm row. Mutations below |
| R3 MAJOR no steady-state SQL | **fixed** `31a97ab`: `test/analysis/fleet-steady-state/sizes.sql`; the scenario flushes at its three sample points (`FleetSpec.FlushAt`); `fleet-steady-state` added to `FleetScenarioNames()` |
| R4 MAJOR split request | **declined by the orchestrator; built**: retry storm at 3 `8149321`, `9a18d1b`, `e5670ee` (row measured, `TestAdv_28_RetryMeasurement` passes); report fleet section `dba96c0` (`scripts/report.sh` section 4.10, `test/analysis/report`, 9 tests); mgctl drain step `c961e4c` |
| R5 MAJOR fleet invariant ignores the fake | **fixed** `c0a4816`: `proxysim.fleet` also holds the fake's `ConnsOpen` minus every engine's (live and gone) cancel connections to `Budget` at every event (skipped for a direct arm, `FleetConfig.DirectClients`). Regression `TestFleetInvariantRefusesADatabaseHoldingMoreThanTheBudget` (3 raw connections to the fake, budget 2). All fleet scenarios pass with it (seed 1, seed 7, 30-seed sweep) |
| R6 MAJOR nesting warns | **fixed** (decision c) `992117c`: `File.validateDrainNesting`; `TestFleetTimeoutsNestInsideTheDrainBound` (refusal at equality, naming the key; one nanosecond below loads), `TestFleetDrainNestingRefusesEveryViolationAtOnce`. Earlier configs adjusted `cd06e6c` (below) |
| R7 MINOR shell ordering and timer leak | **fixed** `5791906`: `beginDrain` steps without the drained check, publishes, closes the listener, arms the bound, then checks; `engineExit` stops the bound. `TestDrainWithNothingInProgressPublishesAndClosesTheListenerBeforeItEnds`, `TestDrainSecondSignalStopsTheBoundTimer` (both failed before) |
| R7b (found while fixing R7) the last replies of a drain were lost | **fixed** `80e687e`: when a drain ended by itself, `RunDrain` called `Close`, which aborts every connection, so a reply still queued for writing (a `53M01`, a served reply) was dropped; `TestDrainSignalDegradesHealth…` failed 5 of 40 runs for this. The shell now waits, until the drain bound at most, for the writers of the client connections the engine closed. `TestDrainEndWritesTheLastRepliesBeforeItCloses` (deterministic: a client that reads late; failed before), `TestDrainEndAtTheBoundWaitsForNoWrite` (exit still exactly at the bound); the old test 0 of 40 failures after |
| R8 MINOR NOTES on FuzzPoolOps | **fixed** (this file and `docs/knowledge/fleet-drain.md`): FuzzPoolOps does not decode the drain |
| R9 MINOR results.sql, gate-pinned | **fixed** `31a97ab`: `fleet-results/results.sql` requires the engines' completed requests (summed over instances, arm base) to equal the database's client statements (all kinds but `discard`) of the direct arm, same seed (528 = 528 at seed 7), and every tenant served via a join from `runs`; the pinned gate tenant must be let through on at most one instance per interval and at all |
| R10a `-check` remainders untested | **fixed** `78ba3c8`: `TestCheckPrintsEveryRemainder` (connections, rate, retry floor, gate rate, cancel reserve; one `warning:` line per `Warnings()` entry) |
| R10b 13 seeds, gate not re-run | **fixed**: 30-seed sweep (below); the full gate runs once at the end of this round |
| R10c per-flight keys shown as fleet sums | **fixed** `e5670ee`: `coalesce.max_waiters`, `coalesce.max_reply_bytes`, `limit.max_step` read "N per flight / per shared reply / per decrease on every instance; a bound on each one, not a fleet total" |
| R10d early return on `budgetUnset` | **fixed** `5d2b02a`: the other fleet keys are still checked and joined; `TestFleetErrorsJoinWhenThePoolLeavesTheBudgetUnset` (failed before: 2 keys not named) |
| R10e signal window | **fixed** `78ba3c8`: one `signal.Notify` channel counts both signals (`signalContext` returns the drain and stop contexts); `TestSignalsEndTheRunContext` checks that one signal drains and does not stop and the second stops |
| `TestAdv_3_StrictBurst`, `TestAdv_3_SingleStrictBurst` | **narrowed** (decision d) |
| `TestAdv_16_DefaultQueueFirst/Second/Third` | **narrowed** (decision e) |
| `TestAdv_21_TimeoutNesting` | **fixed** by R6 (passes) |
| `TestAdv_28_RetryMeasurement` | **fixed** by R4 (passes) |

### Adversarial harness at the end of the round

`go test -count=1 -timeout 30m -v ./agent_work/adversarial/c13-fleet-drain/...` on `HEAD` of this
round: **82 pass, 5 fail, 2 skip**. Fail: `TestAdv_3_StrictBurst`, `TestAdv_3_SingleStrictBurst`
(claim 3, narrowed), `TestAdv_16_DefaultQueueFirst`, `…Second`, `…Third` (claim 16, narrowed);
these tests assert the claims as first written and stay failing by design. Now passing:
`TestAdv_21_TimeoutNesting` (the refusal), `TestAdv_28_RetryMeasurement` (the measured row).
Skipped by default: `TestAdv_16_LongDrainCampaign`, `TestAdv_26_CrossProcessLong`; with
`ADV_LONG=1` both pass. No harness file was edited.

### Narrowed claims

- **Claim 3 (hot key).** With connections spread over all N instances, a burst of identical reads
  inside one flight's lifetime costs at most **two reads per instance (2N over the fleet) with
  strict joins** (a held flight is promoted when the leader's flight ends) and **one per instance
  (N) with relaxed joins**. Measured at seed 1: relaxed 3 (N = 1: 1), strict 6 (N = 1: 2),
  coalescer off 12. Same text in the generated "One read per hot key" row.
- **Claim 16 (accepted work finishes).** Work accepted before the drain began gets its normal
  reply if it ends inside the drain bound **and the queue rule does not shed it first**: the queue
  rule (and every other ordinary exit: cancel, client gone, Postgres error) stays in force while
  draining. The adversary's default-queue attacks are this case (two `53M01` sheds under the
  shipped 5 ms target, zero cuts). Same text in the generated "Graceful drain" row.

### Earlier chunks' configs adjusted for the refusal (decision c)

- Chunk 11 tier R gateways (`c11GatewayOpts`, `test/e2e/c11_tierr_test.go`): `timeouts.statement`
  60 s beside their 60 s queue wait (drain bound 61 s). The hot-key reads are milliseconds, so the
  statement deadline never fires; the test still proves one read per hot key per instance against
  real Postgres and the coalescer-off arm's shedding at its 60 s queue wait.
- Chunk 6 silent-database tier R gateway (`silentStatementOpts`, `test/e2e/tierr_test.go`):
  statement 1 s (bound 2 s) with queue_wait 1.9 s, database_connect 1.5 s (queue_wait must
  outlast it), idle_in_transaction 1.9 s, client_write 1.9 s. The test still proves the 1 s
  statement deadline answers `08007` within 1–3 s and the next query recovers.
- `TestTierRGatewayTimeoutsNestInsideTheDrainBound` (`test/e2e/c13_nesting_test.go`, no Docker)
  loads both through `config.Parse` and shows the old chunk 11 options are refused naming
  `timeouts.queue_wait`. No other gateway config, fixture or example needed a change; the
  retry storm at 3 uses statement 5 s (its own scenario, below).

### SQL mutations (each on a scratch copy of flushed seed-7 runs; every one FAILED the file)

| Mutation | File | Result |
| --- | --- | --- |
| M8 pinned arm's tenant3 served = 999999 | fleet-fair/share.sql | "pinned share 999999/1001452 not below spread 891/1779" |
| pinned arm deleted | fleet-fair/share.sql | "seed 7: no pinned run" |
| M9 undivided `tenant_gate_allows` = 0 | fleet-gate/gate.sql | "let tenant3 through nothing"; "undivided rates allowed at most 0 … within the fleet bound 36" |
| pinned tenant's allows copied to a second instance | fleet-gate/gate.sql | "let through on 2 instances in one interval" |
| M10 kill base arm: connection-lost and crossed rows deleted | fleet-kill/kill.sql | "no request was cut at the kill" |
| … and survivors' `requests_shed` rows deleted | fleet-kill/kill.sql | "the survivors shed nothing" |
| M11 coalesce-off arm deleted | fleet-hot-key-relaxed/reads.sql | "seed 7: no coalesce-off run" |
| base arm's fakepg reads +5 | fleet-hot-key-strict/reads.sql | "10 database reads … want 1 to 6" |
| coalesce-off arm's reads = 1 | fleet-hot-key-strict/reads.sql | "read the database 1 times, within the bound 6" |
| one instance's `requests_completed` − 1 | fleet-results/results.sql | "engines completed 527 requests, the database executed 528" |
| tenant0's workload rows deleted | fleet-results/results.sql | "tenant0 was served nothing" |
| clients_connected +20 at the third sample | fleet-steady-state/sizes.sql | "8, 8, 28: the last step is beyond the tolerance 8" |
| gate_states +5 per sample | fleet-steady-state/sizes.sql | last step beyond tolerance; "keeps growing" |
| one sample flush deleted | fleet-steady-state/sizes.sql | "2 sample flushes, want 3" |
| retry storm: 14 mutations (undivided arm deleted, one instance's retries +10, an instance dropped, a flush dropped, budget refusals zeroed, `run.csv` instances 4, a floor share doubled, …) | fleet-retry-storm/*.sql | all fail (script kept in the work log) |

### Retry storm at 3 (claim 7), as built

- `proxysim.FleetConfig.DBAddr` / `BeforeProxy` put chunk 12's `retryRelay` between the three
  engines and the fake (a restarted engine dials it too); `FleetSpec.Relay`, `FleetSpec.Watch`
  (a per-event check), `FleetArm.RetryPlant`.
- `FleetRetrySpec` (`test/e2e/c13_retry.go`): 24 clients, i mod 3, 4 tenants, pool 4 per instance
  (fleet budget 12), `retry.policy` pre-forward-once, `retry.floor` 10 as a fleet value (3 per
  instance, remainder warned). Eight refusal bursts at 100–450 ms with one spender per instance
  draw the floor; then a one-second fault window; recovery from 7.3 s.
- Departures from defaults: `timeouts.statement` 5 s (a write swallowed by a doom ends only at
  its deadline; 5 s is the smallest whose drain bound outlasts the default 5 s inner waits);
  settle 1 s. The undivided arm sets `retry.floor` 30 so each instance gets 10.
- Bounds (tenths of a token: a first attempt deposits 1, a retry takes 10): per instance at every
  event 10·R_w ≤ A_w + L(t0), L ≤ cap; draw from the start ≤ floor share; fleet draw ≤ Σ shares
  = 90 ≤ fleet floor 100 (undivided arm must exceed 100); fleet ratio in any window
  ≤ 1/10 + N·cap/A_w. `TestScenarioFleetRetryStorm` (base, undivided),
  `TestCanaryFleetRetryStormCatchesAPolicyThatIgnoresReached` (`retry.PlantIgnoreReached`).
- Measured, seeds 1/2/3: worst 1 s window 15/60, 15/60, 15/61; per instance over the run
  4–7 %; fleet draw 90, 90, 89 of the floor 100; undivided 189, 189, 188; 18–19 s wall and
  7.1–7.2 MB per seed (base twice for the replay, undivided once).

## What was built

- **Config** (`internal/config/fleet.go`, small edits in `validate.go`, `pool.go`, `config.go`):
  cancel-connection warning, unused-budget warning, drain-bound nesting rows (checked at load),
  `fleet.instances` capped at 4096 with its own key, overflow-free derived budget,
  `File.FleetSnapshot()`.
- **Engine drain** (`internal/proxy/drain.go`; hooks in `engine.go`, `client.go`, `lease.go`,
  `coalesce.go`, `corepool.go`, `snapshot.go`, `config.go`, `timers.go`, `contracts.go`):
  the drain sequence, `Engine.Drained()`, `DrainStartedAt()`, the drain bound timer `tDrain`,
  close reasons `drained`, `drain-cut` (client) and `drain` (database), class counters,
  `Snapshot.ClientsByPhase` and `WorkInProgress`, `Engine.Invariants` and `Quiesce` blocks,
  `Shutdown` counting the cut, four plants.
- **Pool core** (`internal/pool/drain.go`): `Drain`, `Undrain`, `Queued`, `Counts`,
  `CloseDrain`, `Snapshot.Draining`, the invariant, `PlantDrainKeepsIdle`; the reference model
  covers the drain (`TestPoolDrainAgreesWithTheModel`); `FuzzPoolOps` does not decode it.
- **Shell and binary** (`internal/shell/drain.go`; `shell.go`, `engine.go`, `admin.go`;
  `cmd/mini-gateway/main.go`): `Shell.Drain`, `RunDrain`, listener-only close, the listener
  check degraded (not failed) while draining, the shell's bound timer, second signal; the binary
  drains on the first SIGTERM/SIGINT and stops on the second.
- **Observability**: `internal/obs/enginesrc/drain.go` (health rule `draining`, drain gauges and
  counters), `internal/obs/fleetsrc` (component `fleet`; `obs.ComponentFleet` added last to the
  component list), pool `draining` gauge, `docs/csv-schema.md` regenerated; a second,
  independent merge implementation with property tests (`internal/obs/merge_reference_test.go`);
  `simrun.Options.Instance`/`Instances` and `simrun.Fleet` (N collectors, one run directory).
- **Multi-instance harness**: `proxysim.Config.Name`, `Harness.Kill`, `Drain`, `Stop`,
  `proxysim.BuildFleet` with the fleet invariant `proxysim.fleet` and `FleetPlantSumsOne`;
  `test/e2e/c13_fleet.go` (configs from `config.Parse` of a fleet JSON per instance, CSV flush of
  all instances, merge files), `c13_client.go` (the spreading client), `c13_scenarios.go`,
  `c13_more.go`, `c13_steady.go` (scenarios), `c13_merge.go`, `c13_doc_test.go` (the document),
  tier R in `c13_real.go`/`c13_tierr_test.go`; 25 SQL files under `test/analysis/fleet-*/`.
- **Generated document**: `docs/fleet-guarantees.md`, by `scripts/gen-docs.d/c13-fleet.sh`
  (TestFleetGuaranteesDocument runs every fleet scenario at seed 1; `--check` diffs; 51 s).
- **Fuzz**: `OpDrain` appended to FuzzEngineOps (earlier inputs decode as before); plant
  `drain-unwritten` in `scripts/fuzz-plant.sh`.

## Orchestrator decisions as built

1. No new fleet key. N is read only from `fleet.instances` (`TestFleetIsStaticTheEngineAndShellNeverReadTheFleetBlock`).
2. The reserve check is unchanged (refuses `backend_connections + 3 > backend_max_connections`);
   a `Warnings()` line when `backend_connections + instances × pool.max_cancels + 3 >
   backend_max_connections`, naming every term and the largest `pool.max_cancels` that fits
   (or that none does). int64 arithmetic; the largest values (4096 × 1024) tested. PLAN 8.1's
   example (96 of 120 at N = 3) loads and warns ("largest pool.max_cancels that fits is 7").
   No existing config, fixture or test changed validation outcome.
3. Drain bound = `timeouts.statement + 1s` (`proxy.Timeouts.DrainBound`, saturating). Nesting
   rows added for queue_wait, idle_in_transaction, client_write, cleanup, reset; they appear in
   `Nesting()` and the generated timeout budget. Repair round (orchestrator decision c, open to
   Nick's veto): `internal/config` REFUSES a file where a row does not hold, naming the inner key
   (`File.validateDrainNesting`), as PLAN 8.1 ("validation fails closed; timeouts nest") and the
   generated `docs/timeout-budget.md` say. The engine-level `proxy.Config.Validate`, which unit
   tests build directly, does not check the drain rows: it is not the user-facing contract, and
   60+ engine tests run a statement deadline shorter than their queue wait. The shipped defaults
   (statement 30 s, bound 31 s) and `internal/config/testdata/example.json` load unchanged.
4. Per component: engine — new work from idle clients `53M05`, all accepted work finishes;
   retry — unchanged (refuses with reason `draining`); pool core — idle connections close at
   drain start, a released one closes after its reset when nothing waits, no dial or half-open
   trial with nothing waiting; `FixedSet` keeps its connections (stated limit). Admission,
   fairness, limit and gate cores: no draining input — the draining stage precedes them, so they
   see no new arrival; queued and held work is accepted work and finishes by their ordinary
   exits. Coalescer: no draining input — the draining stage precedes the join, so no new flight
   starts; flights finish (a held flight is still promoted: `coalStart` checks `stopping`).
5. Health rule `draining` (`enginesrc.DrainRule`, in `HealthRules()`): degraded while
   `engine.draining` is 1. The shell publishes in the event that starts the drain. The listener
   check reports degraded "closed for the drain" (not failed), so `/healthz` stays 200.
6. Shell: as decision 6. `Shell.Run` keeps the plain stop for existing callers; the binary uses
   `RunDrain`.
7. Drain completes when queued, in flight, coalesced, in transaction, retry pending and lent are
   all 0 and (pool core) no database or cancel connection is open; remaining idle and startup
   clients are then closed with `drained`, counted in `drain_idle_closed`.
8. Classes: served, refused fast, timed out (ended inside the firing of a queue-wait, statement,
   idle-in-transaction or flight deadline), cut (closed by the bound or by `Shutdown`), other.
   Held transactions with no statement running are counted apart (`drain_transactions`
   timed_out / cut). `cut{request,transaction}` count every stop with work outstanding, drain
   or not.
9. Spreading is test code (`SpreadInstance`: client i → i mod N; pinned → named instance; on
   `53M05`, refusal or loss → next instance; optional `Rehome` back to i mod N). No workload
   front listener was needed: every fleet scenario uses the fleet client. `cmd/loadgen` unchanged.
10. Kill: `proxysim.Harness.Kill` (listener closed, every socket reset, later events dropped);
    tier R: SIGKILL (`Gateway.Kill`).
11. Ids `sim-1…sim-3` (tier S), `gw-1…gw-3` (tier R); every fleet SQL file checks distinct
    instances = `run.csv` instances. Unique ids are the operator's job (document header).
12. Component `fleet` (`internal/obs/fleetsrc`): instances, budgets, reserve, max_cancels,
    retry floor, gate rate (merge by max) and this instance's shares (merge by sum). No decision
    reads them.
13. Steady state: one instance, full stack; gate length 30 s (1 seed in the sweep,
    `TestScenarioFleetSteadyState`); long variant 300 s `TestSoakFleetSteadyStateLong` (by
    hand; `scripts/soak.sh` marker left for chunk 14).
14. Kill at 80%: shape below.

## Open points decided

1. Unused budget: a warning when `pool.connections` is below its share (it names the fleet's
   most and the unused rest). A derived `backend_connections` gets no warning (it equals what
   the fleet uses).
2. `Engine.Drained()` read on the engine goroutine after every step; the bound lives on both
   the engine's timer (virtual time, tested exactly in tier S) and the shell's clock.
3. Clients in startup finish startup; their first request gets `53M05`
   (`TestDrainLetsAClientInStartupFinishThenRefusesItsFirstRequest`). No new error row.
4. Pool API `Drain`/`Undrain`/`Queued`. A connection resetting or in clean-up when drain begins
   finishes its step, then closes when it would go idle with nothing waiting.
5. Shapes (each small enough for the gate; the claim needs only that the bound is reached or
   the mechanism exercised): storm 300+300 clients over 3 × 8 (the bound is hit: peak = budget);
   cold start 96 clients, rate 30/s fleet, `limit.floor` raised to the pool (so the adaptive
   limit does not hide the rate); hot key 60 readers within 0.6 ms, 100 ms read; kill 48 clients,
   12 connections, 20 ms reads, think 60–100 ms (≈ 80% of 600/s); rolling restart 30 clients,
   mixed reads and 2-statement transactions; fair 24 heavy + 18 light clients on 6 connections;
   gate 30/s fleet, burst 2; stall +300 ms for 2 s with `queue.interval` 500 ms; results 12
   clients × 20 operations.
6. Steady state: 64 configured tenants, 4 active per 1 s period (2 clients each), samples at
   L/3, 2L/3, L (minus half a period); gauges and tolerances in `c13_steady.go`
   (`SteadyGauges`, `SteadyTolerance`): admission tenant queues, fairness states and active
   tenants, gate states, coalescer no-share entries (± 4, ± 4, ± 4, ± 4, ± 1), clients
   connected (± 8), timers pending (± 16), pool open (± 1), retries pending (± 1); the last step
   must be within tolerance and no gauge may rise at both steps beyond tolerance.
7. The generator runs the scenarios itself at seed 1 (no results file): a changed result fails
   `gen-docs.sh --check` directly. Run time 51 s (4 in parallel).
8. Dial-rate window W = 1 s; exact fleet bound N × (⌊W·⌊R/N⌋⌋ + 1) (each instance's limiter
   allows one dial per 1/rate plus its first slot) = 33 for R = 30, N = 3.
9. Tier R drives load with the test clients (`RealFleet`, `FleetDial`); `cmd/loadgen` unchanged.
10. Tier R: exact counts only (backends ≤ budget, cut = 0 with drain, cut + crossed > 0 with
    SIGKILL), the drain exit within the bound + 5 s margin; no timed ratio decides a verdict.
11. Goodput band 55%–67% of fleet capacity after the kill: survivors hold 8 of 12 connections
    = 2/3 of capacity, and offered load (≈ 80% of fleet capacity = 120% of survivors' capacity)
    keeps them saturated; 67% is the ceiling, 55% allows the reconnection burst and sheds.
    Measured 58% on seeds 1–3 (control 77–78% before the kill).
12. Names: close reasons `drained`, `drain-cut`, `drain` (pool `drain`); engine metrics
    `drain_complete`, `drain_starts`, `drain_requests`, `drain_outcomes{outcome}`, `drain_open`,
    `drain_open_peak`, `drain_transactions{outcome}`, `drain_idle_closed`, `drain_late_lends`,
    `cut{outcome}`, `clients_by_phase{mode}`, `work_in_progress`; pool `draining`; component
    `fleet`; health check `draining`.

## Claims, tests, conditions and numbers

Numbers from the sweep (`DST_SEEDS=3 RUN_DIR=…`, seeds 1–3) and the document (seed 1).

| # | Claim | Test (file) | Condition | Measured |
| --- | --- | --- | --- | --- |
| 1 | Hard cap | `TestScenarioFleetStorm` (`test/e2e/c13_fleet_test.go`), `TestFleetInvariantRefusesMoreThanTheBudgetAndItsPlantMissesIt`, `TestFleetInvariantRefusesADatabaseHoldingMoreThanTheBudget` (proxysim), SQL `fleet-storm/bound.sql`, `ablation.sql` | pools from the fleet budget; cancel connections outside | budget 24, fleet peak 24, per instance 8/8/8, sessions 24; undivided arm 72 |
| 2 | Creation rate | `TestScenarioFleetColdStart`, `fleet-cold-start/dials.sql` | per instance ⌊30/3⌋ = 10/s | busiest 1 s: 30 ≤ 33; undivided 82–85 |
| 3 | Hot key | `TestScenarioFleetHotKey`, `fleet-hot-key-*/reads.sql` | spread over 3; burst within a flight; relaxed ≤ N, strict ≤ 2N | relaxed 3 (N=1: 1), strict 6 (N=1: 2), off 12 |
| 4 | Queue-wait bound | `checkFleetKill` (survivors) | per instance, the shipped timeout rule | 94.8–98.3 ms ≤ 100 ms |
| 5 | Fair share | `TestScenarioFleetFairShare`, `fleet-fair-*/share.sql` | heavy 24 clients vs 3 × 6 | spread 892/1779, pinned 298/1743 (p99 88 vs 95 ms) |
| 6 | Rate gate | `TestScenarioFleetRateGate`, `fleet-gate-*/gate.sql` | burst not divided | spread 33 ≤ 36, pinned 11 ≤ 12, undivided 93 |
| 7 | Retry budget | `TestScenarioFleetRetryStorm`, `TestCanaryFleetRetryStorm…` (`test/e2e/c13_retry_test.go`), `fleet-retry-storm/{budget,floor,ratio}.sql` | chunk 12 narrowed claim 5 per instance; floor as a fleet value divided by 3 | worst 1 s window 15/60; fleet draw 90 of floor 100; undivided 189 (repair round) |
| 8 | Adaptive limit | `TestScenarioFleetStall`, `fleet-stall/limit.sql`, the invariant `e2e.fleet-dials` (sum ≤ ceilings at every event) | stall shorter than `queue.interval` | lowest 2/2/2, sum ≤ 12 of 12, back at 4.13 s |
| 9 | Safety, contract, TLS | every scenario's `proxy.engine` invariants; `TestScenarioFleetResultsEqualDirect`, `fleet-results/results.sql` | — | 240 operations, 0 differences; transactions on one backend |
| 10 | Metrics | `TestMergeEqualsAnIndependentReferenceForOneToEightInstances`, `TestMergeLawsAgainstTheReference`, `TestTheMergeReferenceCatchesAWrongMerge` (`internal/obs`), `fleet-*/merge.sql` | — | 300 + 1,200 cases; merge rows = SQL in every fleet run |
| 11 | Loss of an instance | `TestScenarioFleetKill`, `fleet-kill/kill.sql`, `TestFleetKillResetsEveryConnectionAndRestartServesAgain` | 80% load, reconnect to the next instance, re-home after 0.5 s | after 58% (band 55–67), before 77–78%, sheds 182–191, cut 1–4, peak 12/12, restart 1397–1406 vs control 1394–1405 |
| 12 | Per-instance keys | document rows from `config.Parse` | — | 11 rows |
| 13 | Health | `TestDrainSignalDegradesHealthClosesTheListenerAndRefusesNewWorkUntilWorkEnds`, `TestDrainAdminAnswersAndHealthzStays200` (shell), `TestDrainingHealthIsDegradedWithItsReason` | — | degraded in the publish of the drain event; 200 |
| 14 | No new connection | same shell test; `TestDrainLetsAClientInStartupFinishThenRefusesItsFirstRequest` | — | Dial → `net.ErrClosed` |
| 15 | Refused fast | `TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft` (both pools) | — | `53M05`, counted, never queued |
| 16 | Accepted work finishes (narrowed) | same; `TestDrainRandomStages…` (300 sequences) | inside the bound AND not shed first by the queue rule, which stays in force while draining | queued, active, transaction all served |
| 17 | Bounded | `TestDrainBoundCutsATransactionStillOpenAndNotBefore`, `TestDrainEndsAtTheBoundAndCountsTheCut` (shell, exact), `TestDrainWithNothingInProgressEndsAtOnce`, tier R rolling | bound 31 s | exact at bound; not at bound − 1 ns; tier R exits 0.25–0.34 s |
| 18 | Idle DB connections close | `TestDrainClosesIdlePoolConnectionsAtOnceAndReleasedOnesAsTheyFreeUp`, `TestPoolDrain*` | pool core only | 2 closed by drain, 0 open, 2 dials |
| 19 | Three classes | `TestDrainSnapshotConservationLine`, `TestDrainRandomStages…`, `TestDrainSecondSignalCutsWorkInProgressAndConserves`, `TestShutdownWithoutDrainCountsWhatItCuts` | every exit path | — |
| 20 | Rolling restart | `TestScenarioFleetRollingRestart`, `fleet-rolling-restart/cut.sql`, `TestTierRFleetRollingRestartWithDrainCutsNothing` | — | drain: cut 0, refused fast 6–12, timed out 0, exits 11–22 ms; drain off: cut 5–7; tier R cut 0, SIGKILL arm cut+crossed > 0 |
| 21 | Validation | `internal/config/fleet_test.go` (11 tests), `TestCheckPrintsEveryRemainder`, `TestTierRGatewayTimeoutsNestInsideTheDrainBound` | drain nesting refused at load (repair decision c) | — |
| 22 | Static | `TestFleetIsStaticTheEngineAndShellNeverReadTheFleetBlock` | — | — |
| 23 | Merge | claim 10 | — | — |
| 24 | Steady state | `TestScenarioFleetSteadyState`, `fleet-steady-state/sizes.sql`, `TestSoakFleetSteadyStateLong` | 64 tenants, 4 active | 30 s: [12 2 2 4 0 8 11 8 0] at 10 s, [12 0 0 2 0 8 10 8 0] at 20 s, [12 2 2 4 0 8 11 8 0] at 30 s; 300 s: see "Seed sweeps" |
| 25 | Invariant blocks | `TestDrainInvariantsCatchANewRequestLentWhileDraining`, `…AnUnwrittenRequestLeftUncounted`, `…AClassCounterMissedOnTheCoalescedReplyPath` (exact messages), `TestFleetInvariantRefuses…` | — | — |
| 26 | Replay and flush | `runFleetReplayed` (digests and all instances' files byte-identical); `FleetRun.Check` (round trip per instance) | — | every fleet scenario |
| 27 | Fuzz | `FuzzEngineOps` with `OpDrain`; `scripts/fuzz-plant.sh` `drain-unwritten` | seed constant | found after 2 s of 20 s; no committed seed reaches it |
| 28 | Document | `scripts/gen-docs.d/c13-fleet.sh --check` | — | every row has a number or "not measured" with its reason |

## Mutation proofs (scratch copy `/tmp/zgw-c13/mut`, each restored after)

| Mutation | Test that failed |
| --- | --- |
| cancel-reserve warning dropped | TestFleetCancelConnectionsWarnBesideTheReserve |
| drain nesting warnings dropped | TestFleetTimeoutsNestInsideTheDrainBound |
| unused-budget warning dropped | TestFleetUnusedBudgetIsReported |
| served class not counted in `replyDone` | TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft |
| served counted as other (conservation by class) | same |
| refused fast not counted | same |
| drain bound not armed | TestDrainBoundCutsATransactionStillOpenAndNotBefore |
| bound fires before a deadline due at the same instant | TestDrainAStatementWhoseDeadlineIsTheBoundTimesOutAndIsNotCut |
| pool keeps idle connections while draining | TestPoolDrainClosesIdleAtOnceAndReleasedOnesAsTheyFreeUp |
| engine does not tell the pool to drain | TestDrainClosesIdlePoolConnectionsAtOnceAndReleasedOnesAsTheyFreeUp |
| shell leaves the listener open | TestDrainSignalDegradesHealthClosesTheListenerAndRefusesNewWorkUntilWorkEnds |
| no publish at drain start | same |
| draining health rule missing | TestDrainingHealthIsDegradedWithItsReason |
| `Shutdown` does not count the cut | TestShutdownWithoutDrainCountsWhatItCuts |
| kill does not reset sockets | TestFleetKillResetsEveryConnectionAndRestartServesAgain |
| high-water marks merged by sum | TestMergeLawsAgainstTheReference |
| drain conservation line removed from `Check` | TestDrainSnapshotConservationLine |
| coalescer handoff drops the drain flag | TestDrainRandomStagesFlightsRetriesLimitAndTransactionsKeepTheInvariantsTheClassesAndQuiesce |

Plants (canaries, reachable from tests only): `proxy.PlantDrainAdmitsNew`, `PlantDrainNoBound`,
`PlantDrainMissesClass`, `PlantDrainSkipsUnwritten`; `pool.PlantDrainKeepsIdle`;
`proxysim.FleetPlantSumsOne`; the shell's `drainState.keepOpen` (set by its test). Ablations:
undivided budgets (storm, cold start, gate), coalescer off, drain off, SIGKILL.

## Seed sweeps

- **Repair round, decision f (run once, outside the gate)**: the nine heavy three-instance scenarios
  (Storm, ColdStart, HotKey both joins, Kill, RollingRestart, FairShare, RateGate, Stall,
  ResultsEqualDirect) on seeds 1–30 in one process (`DST_SEEDS=30 MG_FLEET_SEEDS=30`, `-parallel 3`,
  binary built from the committed tree `31a97ab`): **all 30 seeds pass for each** (hot key 30 per
  join), 48 min 31 s wall on the loaded host, 2.4 GB flushed; `scripts/csv-assert.sh` over those
  runs: every `fleet-*` SQL file passes (21 files, 30–90 runs each), 949 s. The retry storm at 3
  (new in this round) on seeds 1–30: 30/30 pass, 304 s; its three SQL files pass over 60 runs.
- First build (for the record):

- Engine: `TestDrainRandomStages…` 300 sequences (40 under `-short`); every stage reached
  (startup 200, idle 288, queued 241, active 105, held 29, coalesced 137 of 300 drain starts;
  retry pending 4, held by the limit 18, mid-reply 45, resetting 52; endings 110/94/96).
- Pool: `TestPoolDrainAgreesWithTheModel` 1,600 sequences; plant caught.
- Fleet scenarios: seeds 1–3 in the sweep (all pass), then seed by seed (`-seed=N`):
  ResultsEqualDirect seeds 1–30: 30/30 pass; Storm, HotKey (both joins), FairShare, Kill,
  ColdStart, RollingRestart, Stall, RateGate seeds 4–13: 10/10 pass each (13 seeds per heavy
  scenario in all). **Deviation:** the brief asks for at least 30 seeds per heavy scenario; at
  30–70 s per seed on the shared host that was 1.5–2 hours more and was not run.
- Long steady state (`TestSoakFleetSteadyStateLong`, 300 s virtual, 634 s wall): samples at
  100/200/300 s [12 1 1 1 0 8 11 8 0], [12 1 1 2 0 8 11 8 0], [12 2 2 2 0 8 11 8 0] — every gauge
  level within its tolerance. `scripts/soak.sh` stays a "not built" skeleton for chunk 14.

## Gate times and sizes

Repair round (decision g), measured on this host (load 7–10) at the gate's own settings
(`DST_SEEDS=200 RUN_DIR=…`, every `^TestScenarioFleet` test, `fleetSeeds` = 2):

- **G4 sweep share: 238 s** wall (was 480 s plus 75 s for the steady state). Per test, overlapping
  (`t.Parallel`): rate gate 120 s, stall 120 s, steady state 196 s, rolling restart 115 s, kill
  77 s, storm 33 s, fair 33 s, retry storm 24 s, cold start 16 s, hot key 9 s, results 7 s.
- **G7 CSV share: 174 s** for every `fleet-*` SQL file over those runs (was 5,331 s for the whole
  stage at 759 MB); **177 MB** flushed (was 759 MB).
- How: 2 gate seeds for every three-instance scenario (was 3); the replay law (a second run, digests
  and flushed files compared) only on the first seed of the list (`replayedSeed`), every other
  seed runs once; a fleet run stops its periodic flush once the load has ended and settled
  (`simrun.Options.StopFlushing`: the pool's 180 s idle timeout used to keep the simulator busy and
  flush every interval: the hot key wrote 91 flushes for 2 s of load, the steady state 47 for
  30 s; now 4 and 8). The final flush is unchanged.
- G8: the guarantees generator 56 s (21 scenario runs plus the retry storm's two, 4 in parallel).
- G3: `internal/obs/simrun` 740 s alone on this host (unchanged by this round; it timed out at a
  30 min limit only while the 30-seed sweep loaded the host); the new unit tests add under 10 s.

## Gate run

**Repair round, full gate once on the clean tree `79feddf`** (build stage, detached, about 2 h
40 min on the loaded host): G0, G1, G2 pass; **G3 unit fail, only on the five retained
adversarial tests of the narrowed claims 3 and 16** (`TestAdv_3_StrictBurst`,
`TestAdv_3_SingleStrictBurst`, `TestAdv_16_DefaultQueue{First,Second,Third}` in
`agent_work/adversarial/c13-fleet-drain`, which `go test ./...` includes; every other package passes,
`test/e2e` 850 s); G3 counted and race pass (113 s); G4 markers pass; **G4 sweep pass 1,983 s**
(this chunk's share 238 s, measured alone); G5 fuzz pass 544 s (24 targets); **G6 tier R pass
456 s**, including `TestTierRCoalesceHotKey` and the adjusted chunk 6 and chunk 11 gateways;
**G7 CSV pass 4,644 s** over 5,885 run directories (this chunk's share 174 s, 177 MB, measured
alone); G8 gen-docs pass 33 s; G9 site pass; G10 extra pass 18 s. `overall=fail` and
`counts_for_landing=false` only because of those five adversarial tests: the harness is evidence and
is not edited; the narrowed claims (decisions d and e) are the orchestrator's to accept, after which
the adversary's tests need to assert the narrowed wording. The gate rewrote tracked
`agent_work/adversarial/lease-lab-port/evidence/*.log` files; they were restored with
`git checkout -- agent_work/adversarial`.

First build's runs (for the record):

Earlier full runs on this branch (2026-11-29): G3 unit 652 s (pass), G4 sweep 1645 s (the
chunk 10 join measured 1528 s, so this chunk added about 2–5 minutes depending on load), G5
540 s, G8 35 s, G10 16 s, all pass. G6 tier R failed on `TestTierRCoalesceHotKey` (chunk 11: the
coalescer-off arm of 1,000 clients sheds `53M01` at its 60 s queue wait); **the same test fails
identically on the base commit `5ff89dd`** on this host (checked by running tier R on a
checkout of the base), so it is load or environment, not this chunk. G7 failed on the
SIGKILLed tier R gateways' unfinished run directories; fixed (the killed arm's unfinished runs
are removed, `dropUnfinishedRuns`).

Final full gate, `2f4c5d8` (clean tree, build stage, 9,062 s on the loaded host): G0–G2 pass;
G3 unit 652–663 s pass, race 87 s pass; G4 sweep 1,884 s pass; G5 fuzz 537 s pass (24 targets,
0 seed sweeps); **G6 tier R fail only on `TestTierRCoalesceHotKey`** (pre-existing, fails the
same way on the base commit, see above; every `TestTierRFleet*` passed: storm peak 24 of 24,
kill cut + crossed 10, rolling restart cut 0 with drain and 60 with SIGKILL, exits 0.17–0.22 s);
**G7 CSV fail on one file of 313**, `fleet-kill/kill.sql`: the clients count a connection lost
before any reply byte as `crossed` (an error code), not `connection-lost`, so the SQL saw no cut
at the kill. Fixed in the next commit (the SQL counts both); verified with
`scripts/csv-assert.sh` over a fresh `TestScenarioFleetKill` run (6 runs, 0 failures). G7 took
5,331 s over 759 MB of sweep runs on the loaded host (chunk 10's join: 3,737 s), so this
chunk's CSV share is over its 8-minute budget on this host. G8 33 s, G9, G10 15 s pass. The gate
was not rerun after the SQL fix (each run is 2.5 hours here); the orchestrator's landing gate
will be the first full run of `HEAD`.

## Changes to earlier chunks' tests

- Repair round: `test/e2e/c06a_mgctl_test.go` `runMgctlModel` appends four drain steps after the
  60 model steps (health degraded `draining`, drain gauges, a query refused `53M05`, the refused
  class counter); the transcript check also looks for `53M05`. `test/e2e/c11_tierr_test.go` and
  `test/e2e/tierr_test.go`: timeouts adjusted for the drain-nesting refusal (see "Repair round").
  `internal/shell/drain_test.go`: `startDrainShellOn` (an optional listener wrapper) beside
  `startDrainShell`.

- `internal/proxy/engine_test.go` `TestDrainingRefusesNewWorkWith53M05AndClosesWhenIdle`: a
  transaction is now open while the idle client asks, because a drain with nothing in progress
  ends at once and closes the idle client (decision 7) before it could ask.
- `internal/shell/contracts_test.go`: the "Not yet built: drain" line removed from the timeout
  generator (the drain row and nesting rows are generated from `proxy.TimeoutRows`/`Nesting`).
- `internal/proxy/join_repair_ops_test.go`: two optional hooks on `opsRig` (`onWrite`,
  `onAction`), nil for every earlier test.
- `test/e2e/opfuzz.go`, `fuzz_test.go`: `OpDrain` appended; two seeds added; plant value added.

## Shared files touched

`internal/config/{config,validate,pool}.go`; `internal/proxy/{config,contracts,engine,client,lease,coalesce,corepool,snapshot,timers}.go`;
`internal/proxy/proxysim/proxysim.go`; `internal/pool/{pool,config,snapshot}.go`;
`internal/shell/{shell,engine,admin}.go`, `contracts_test.go`; `cmd/mini-gateway/main.go`;
`internal/obs/metric.go` (`ComponentFleet`), `internal/obs/catalog/catalog.go`,
`internal/obs/poolsrc/poolsrc.go`, `internal/obs/enginesrc/enginesrc.go`,
`internal/obs/simrun/{simrun,wire}.go`; `test/e2e/{realtier,opfuzz,fuzz_test}.go`;
`scripts/fuzz-plant.sh`; `scripts/gen-docs.d/c13-fleet.sh` (new); `tools/lint-rules/det-packages.txt`;
`agent_work/INDEX.md`. Chunk 10 files touched: none of chunk 10's own Go files
(`internal/{admission,config,proxy}/limit*.go` unchanged).

Repair round, also touched: `internal/proxy/{lease,dbconn}.go` (the closing-down guard);
`internal/shell/engine.go`; `internal/config/validate.go`; `internal/obs/simrun/{simrun,fleet}.go`
(`Options.StopFlushing`); `internal/proxy/proxysim/fleet.go` (`DirectClients`, `DBAddr`,
`BeforeProxy`); `cmd/mini-gateway/main.go` (`signalContext`); `scripts/report.sh` and
`test/analysis/report/` (fleet section; `narrow()` now sets `run_files` for a scenario's SQL
session, so the fleet `merge.sql` files run in the report); `test/e2e/c06a_mgctl_test.go`
(chunk 6: drain steps appended after the model's steps); `test/e2e/c11_tierr_test.go` (chunk 11:
`c11GatewayOpts`, statement 60 s); `test/e2e/tierr_test.go` (chunk 6: `silentStatementOpts`).
Chunk 10 files: none.

## Stated limits

- Unique instance ids are the operator's job; nothing checks them across processes.
- A transaction longer than the drain bound is cut (counted `cut{transaction}` or `{request}`).
- `FixedSet` does not drain its connections; they close at `Shutdown` (the binary always runs
  the pool core).
- The fleet's banked retry credit is N × `retry.bucket_cap`; the gate's fleet burst is
  N × `rate_gate.burst`; fairness and the gate are per instance, so a tenant concentrated on one
  instance loses its fleet share (measured, claim 5).
- Hot key: strict join allows 2 reads per instance per burst inside one flight lifetime (a held
  flight is promoted), 2N over the fleet; relaxed join 1 per instance, N (narrowed claim 3).
- Accepted work finishes only if the queue rule does not shed it first: the queue rule (and every
  other ordinary exit) stays in force while draining (narrowed claim 16).
- A request that crosses the close of an idle client at the end of a drain is lost before any
  reply (counted `crossed` by the test clients, never accepted by the proxy); clients must retry
  it elsewhere. A static fleet cannot avoid this without a balancer.
- The drain-nesting rows refuse at load only through `internal/config`; an engine built directly
  from a `proxy.Config` with a queue wait or idle-in-transaction wait longer than the bound cuts
  what still waits at the bound.
- When a drain ends by itself the shell waits for the last replies to be written until the drain
  bound at most; a client that does not read them by then loses them as the shell closes.
- A static fleet re-divides nothing at run time: losing an instance leaves its share of every
  budget unused until it returns; a restarted instance gets clients back only as they reconnect.
- Pool `CloseDrain` closes idle connections only when the engine's queue is empty; a request
  held back by the adaptive limit keeps the queue non-empty, so idle connections stay until it
  is lent.

## Deviations

- No workload front listener (decision 9): not needed.
- Departures from the binary's defaults in scenarios: `limit.floor` = pool share in cold start
  (the limit would otherwise hide the dial rate); `queue.interval` 500 ms in the stall (chunk 10
  stated limit 12); the gate keys in the gate and steady-state scenarios; fleet budgets per
  scenario; every other key is the binary's default through `config.Parse`.
- `Engine.Invariants` now checks the snapshot counters without copying histograms (same checks,
  cheaper); `coreAgrees` reads `pool.Counts()`.
- Decision 2's "peak of pooled plus cancel connections against backend_max_connections" is
  reported from the storm (24 of 120), where no cancel happens: the fleet scenarios send no
  CancelRequest and hit no statement deadline. The cancel term is covered by the config
  warning only.

## Commands

- Fast: `go test -short ./internal/config/... ./internal/proxy/... ./internal/pool/... ./internal/shell/...`
- Drain unit and canaries: `agent_work/chunks/c13-fleet-drain/gate/extra.sh`
- Fleet scenarios: `RUN_DIR=/tmp/run DST_SEEDS=2 go test -run '^TestScenarioFleet' ./test/e2e -v`
  (a hand sweep of N seeds: `DST_SEEDS=N MG_FLEET_SEEDS=N`)
- Repair-round regressions: `go test -count=1 -run 'ForwardsNoQueuedWrite|TestDrainRandomStages' ./internal/proxy/`,
  `go test -count=1 -run 'TestDrain' ./internal/shell/`, `go test -count=1 ./internal/config/ ./cmd/mini-gateway/`,
  `go test -count=1 -run 'TestFleetInvariant' ./internal/proxy/proxysim/`, `go test -count=1 -run 'TestMgctl|TestTierRGatewayTimeouts|TestCanaryFleetRetryStorm' ./test/e2e/`,
  `go test -count=1 ./test/analysis/report/`
  (or one with `-seed=N`); then `scripts/csv-assert.sh /tmp/run`
- Long steady state: `go test -run '^TestSoakFleetSteadyStateLong$' ./test/e2e -seed=1 -v`
- Tier R: `scripts/tier-r.sh` (includes `^TestTierRFleet`)
- Document: `scripts/gen-docs.sh` (rewrite) / `scripts/gen-docs.sh --check`
- Fuzz plant: `scripts/fuzz-plant.sh`

## Index rows

Added to `agent_work/INDEX.md` under "Chunk 13".
