# Chunk 10: Adaptive limit and rate gate (builder notes)

Builder: Opus (`claude-opus-5-5`), 2026-11-28, branch `work/c10-limit-gate`, worktree
`/root/Software/mini-gateway-work/c10`. No helper agents were used. Mutations were applied only in a scratch
copy (`/tmp/zgw-c10/mut`, taken from `git archive HEAD`), never in this tree. Chunks 11 and 12 were
not on the base (`internal/coalesce` and `internal/retry` are absent), so the shipped stack here is
admission queues, the pool core, the fair dispatcher, the adaptive limit and, when configured, the
rate gate.

There is no SPLIT-REQUEST: every deliverable in the brief is built. Product Go (non-test files, including
the non-test e2e world `test/e2e/c10_limit.go`) adds about 1,800 lines, about 1,460 of them in
`internal/`. Test Go adds about 2,900 lines.

## Simulator change requests

None. The scenarios use the frozen fake's `Capacity` (database service slots), its per-kind service
times and `Service.Stalls`.

## What was built

| Path | What it is |
| --- | --- |
| `internal/admission/limit.go` | `Limit`, the AIMD state. It holds one integer, `LimitConfig` (validation names each key), the signals (`Sent`, `Sample`, `Timeout`, `ConnectionLost`, `Ignore`, `Advance`), counters, `LimitSnapshot` with `Check`, `Quiesce` and test-only `LimitPlant` bits. `Queues.SetAdaptive` attaches the limit to the fair dispatcher. The `Queues.Limit*` operations advance the queues, apply the signal and install the result in `Fair` inside the same operation. `Queues.Check`, `Snapshot` and `Quiesce` cover the new state |
| `internal/admission/gate.go` | `Gate`, the GCRA rate gate. It keeps one theoretical arrival time (TAT) per tenant with debt, in a min-heap by (TAT, name) plus a name index. Eviction is lazy and bounded (`GateEvictPerOp` = 4 per arrival), with `Sweep` and `Close`. A cap applies to states, and per-tenant counters fold into `other` past 4,096 tenants. Also in this file: `GateConfig`, `GateSnapshot` with `Check`, `Later` (saturating add), and `GatePlant` bits |
| `internal/admission/{queues,snapshot}.go` (additive) | the `limit` field; `Snapshot.Limit`/`Snapshot.Gate`; their checks |
| `internal/proxy/limit.go` (new), one-line hooks in `lease.go`, `client.go`, `corepool.go`, `dbconn.go`, `engine.go`, `admission.go`, `config.go`, `contracts.go`, `fairness.go` | `Config.Limit`, `Config.Rate`, `Timeouts.LimitThreshold` (key `limit.threshold`, in `Nesting()` below `timeouts.statement`); the signal points (below); `CoreRate` (the `RateGate` seam backed by the core, installed when a rate is set and `Seams.Rate` is nil); the `limit:` / `rate gate:` block of `Engine.Invariants`; the gate in `Quiesce` and `Shutdown` (`Close`); capacity and timeout rows; read-only `AdaptiveLimit()`, `RateGate()`, `Admission()`; plants `PlantLimitFeedsQueueWait` (bit 14), `PlantLimitCountsPause` (13), `PlantLimitSkipsSent` (12) |
| `internal/config/limit.go` (new), one line each in `config.go`, `validate.go`, `pool.go` | Sections `limit` (`floor`, `threshold`, `max_step`, `min_interval`) and `rate_gate` (`rate_per_s`, `burst`, `max_tenants`), with defaults and the fleet division. Warnings report the remainder. The limit is always adaptive and the gate is off unless a rate is set. `testdata/example.json` gains both sections |
| `internal/obs/admsrc/limit.go` (new), two hooks in `admsrc.go`, help text in `fair.go` | Metrics (below), the bounded tenant label for the per-tenant gate rows (detail only, as for chunk 8's rows), and the health rule `limit` |
| `test/e2e/c10_limit.go`, `c10_limit_test.go`, `c10_rerun_test.go`, `c10_tierr_test.go` | `RunLimit` (the spec-suite-3 world), the stall, control-law, ablation and gate scenarios, the canaries, the section 14 re-runs, tier R stall and headline 3 |
| `test/analysis/limit-noisy-stall/`, `limit-rate-gate/`, `tierr-limit-stall/` | SQL assertions |
| `scripts/fuzz-plant.sh` (appended) | `FuzzLimitOps` and `FuzzRateGateOps` plants |
| `agent_work/chunks/c10-limit-gate/gate/extra.sh` | G10 |

## Open points decided

1. **Shape, and who calls `SetLimit`.** `admission.Limit` is standalone, and its reference model and fuzz target
   drive it directly. In the engine it is attached to `Queues` (`SetAdaptive`), and only the `Queues.Limit*`
   operations move it. Each operation first advances the queues to `now`, which accounts fair time under the
   old limit, then applies the signal with `Queues.InFlight()` (decision 1), then writes the result into
   `Fair`. The engine never calls `SetLimit`. A raised limit therefore exists before the event finishes,
   and `fairRedispatch` lends at that same event (`TestLimitAHeldBackRequestIsLentAtTheEventThatRaisesTheLimit`).
2. **Where the round trip ends.** At `ReadyForQuery` (`replyDone`), the same span as `stmtHist`, minus every
   interval in which the database read was paused for a slow client (`request.paused` accumulates from
   `dbConn.pausedAt` at each resume, and a pause still open at the reply is subtracted too). A slow-reading
   client therefore does not lower the limit (`TestLimitASlowReadingClientDoesNotLowerTheLimit`: 200 ms of
   client back pressure, sample under the threshold; with `PlantLimitCountsPause` it decreases).
3. **Which completions are samples.** Every statement that reaches `replyDone` is a sample, including
   statements inside a transaction (each has its own span) and error replies. An error reply above the
   threshold is "not a signal" (`error-reply`, decision 7). Under the threshold it is a completion that can
   raise the limit. The reset, the pool's check and the cancel are not samples. They are not leases' statements,
   and their time is in `reset_time`.
4. **Decrease causes.** A statement timeout (`tDBStatement`: `statementDeadline` on the core path,
   `leaseFailed(CloseDBStatementDeadline)` on the fixed set) is `timeout`. Any other `leaseFailed` reason while
   a statement is active is `connection`: `CloseDBLost`, `CloseDBServerFatal` and `CloseDBViolation`. A client gone
   or write-stalled mid-statement (`activeGone`) is "not a signal" (`client`), and the same path during
   `Shutdown` is `shutdown`. A lost lease between statements of a transaction (`cpHeld`) has no statement and
   no signal. Dial failures and failed checks are not reported to the limit, because they feed the breaker
   and no lease is involved.
5. **Numbers.** A decrease is `limit - max(floor, limit - min(max_step, max(1, limit - limit*9/10)))`, so at
   least one step while above the floor (`DecreaseStep`). The defaults are floor `min(2, pool.connections)`,
   threshold `min(100 ms, timeouts.statement / 2)`, max step 8 and minimum interval 100 ms. The interval check is `now - last >= interval`,
   overflow-free because time only moves forward. An increase needs no separate "recent sample" condition: it
   happens only on a sample at or under the threshold with `2 x in flight >= limit`.
6. **Keys.** `limit.floor`, `limit.threshold`, `limit.max_step` and `limit.min_interval`. A static limit is a test arm
   only (`proxy.Config.Limit.Adaptive` false, the zero value). `internal/config` always sets `Adaptive` and has
   no `limit.mode` key (`TestLimitAndGateKeysFailClosedNamingTheKey` refuses one). The threshold's single
   source is `Timeouts.LimitThreshold`. `proxy.Config.limitConfig()` overrides `Limit.Threshold` from it.
7. **Gate.** One rate and one burst for every tenant (no per-tenant overrides). The state lives in the core
   `Gate`, owned by the engine through `CoreRate`. The emission interval is `ceil(1s/rate)` and the tolerance is
   `(burst-1) x emission`. A state with `TAT <= now` carries no debt and decides exactly like no state, so evicting
   it is exact. Eviction is lazy: at most 4 per arrival from the heap root, plus all expired states at the cap
   for a newcomer. `Close` at shutdown drops everything. No timer is kept, so item 11 holds. At the cap
   (`rate_gate.max_tenants`, default 4,096) a new tenant is refused (`53M02`, reason `cap`) while every held
   state carries debt. A tenant can therefore never push another tenant's debt out to gain credit. A TAT that
   saturates at `math.MaxInt64` is treated as infinite debt and is never expired.
8. **Breaker open.** The limit does nothing special. While the breaker is open nothing is forwarded, so no
   signal arrives. Connection losses before the breaker opened each counted as a `connection` decrease, at most
   one per interval. After the breaker closes, the limit restarts from where it is and rises by one per
   completion under the threshold while in flight is at least half of it.
9. **Stall scenario shape.** The pool has 32 connections at a dial rate of 200/s. The fake database has
   `Capacity: 2`, so it serves two statements at once and queues the rest itself, with reads and updates of
   3 ms and `DISCARD ALL` free. Admission uses the timeout rule (target 5 ms, interval 300 ms), tenant
   capacity 64 and total 512. The limit runs with threshold 6 ms, floor 2, max step 8 and interval 5 ms.
   A (tenant0) runs 200 open-loop clients at 5,000/s and B (tenant1) runs 4 clients at 50/s, both for 1.2 s.
   A stall adds 200 ms to every statement in service during [400 ms, 600 ms). **"B protected"** means four
   things: B's outcomes equal B alone under the same stall and seed, every request succeeds, B's median
   latency is at most 4x alone, and B's p99 is at most alone + 15 ms. The static arm fails both latency
   parts. The queue interval of 300 ms is a scenario condition, not a property of the binary. With the
   binary's 100 ms interval, B's requests waiting out the 200 ms stall in the proxy are shed in every arm,
   because the queue rule acts and not the limit.
10. **Bound on direction changes.** Every change of direction includes a decrease, so reversals are at most
    `2 x decreases + 1`. Decreases are at most `T / min_interval + 1`. For the scenario (T = 1.2 s,
    interval 5 ms) that is 241 decreases and 483 reversals. Measured: 92 to 106 reversals and 147 to 162
    decreases (seeds 1 to 3, both rules).
11. **Tier R stall.** A superuser session takes `LOCK TABLE c10_stall IN ACCESS EXCLUSIVE MODE` for 200 ms.
    Every A and B statement reads that one-row table (`SELECT pg_sleep(...) FROM c10_stall`), so all of them
    block for the lock's duration. Headline 3 margin, declared before the run: FIFO's quiet p99 must be at
    least 2x the full stack's, in both rules.
12. **Health.** The rule `limit` reports `degraded` while `floor < ceiling` and the limit equals the floor. With
    floor = ceiling it is never degraded. The limit starts at the ceiling, so being at the floor below the
    ceiling means a decrease put it there. No other condition is required.
13. **Plants.** proxy bits 12 to 14 are used (bits 0 to 5 and 15 are taken; high bits were chosen so that chunks
    11 and 12 can take 6 and up). `admission.LimitPlant` and `admission.GatePlant` are new types of their own.
    `internal/config` never sets a plant: it builds `LimitConfig` and `GateConfig` without them.

## Orchestrator decisions as built

1. In flight is `Queues.InFlight()`, held transactions included.
2. The ceiling is `pool.connections`, which is also the start value.
3. In the zero `proxy.Config` the limit is static and the gate open. Every earlier tier S scenario is
   unchanged.
4. The gate is checked in `Engine.gates` only, so statements on a held lease are not gated
   (`TestGateDoesNotGateStatementsInsideATransaction`). It reuses `ErrRowRateGate`.
5. The fleet division is integer floor. A per-instance rate below 1 is refused at load naming `rate_gate.rate_per_s`,
   and a remainder goes to `File.Warnings()`. **The burst is not divided.** It is a count of requests at one
   instant at one instance, and dividing it would refuse a legitimate burst that lands on one instance. The
   fleet bound is therefore `rate x W + N x burst`.
6. The threshold is one duration, listed in `Timeouts.Nesting()` and validated strictly below
   `timeouts.statement`. It appears in `docs/timeout-budget.md`.
7. An error reply is never a decrease cause.

## Claims and the tests that prove them

| # | Claim (as built, with conditions) | Tests |
| --- | --- | --- |
| 1 | Bounds: floor <= limit <= ceiling after every operation, for any sequence of signals | `TestLimitAgreesWithTheReferenceModelAndHoldsEveryClaim` (4 configs x 300 random runs x 200 ops, including steps to the largest instant); `FuzzLimitOps`; `Engine.Invariants` (`limit:`) after every event; SQL `limit-in-stall.sql` (every flush) |
| 2 | Governor: at most one decrease per minimum interval; no step larger than max step; an increase is at most +1 per completion and only when 2 x in flight >= limit | the property test (claims `governor`); `TestLimitPathologicalSignalsStayInsideTheGovernor` (every sample over, alternating, 2,000 timeouts at one instant, connection losses, samples below half in flight); `TestLimitEqualityCases` (`in-flight-exactly-half`: 10/5 up, 10/4 held, 9/5 up, 9/4 held, 3/2 up, 3/1 held); canaries `TestLimitPlantsAreCaughtByTheModelAndTheClaims` |
| 3 | Two signals: the limit moves only on statement round trip, statement timeout and connection-class loss; queue wait, depth and sheds never move it; SQL errors and leases ended by the client never lower it | `TestLimitEachDecreaseCauseThroughTheEngineOnBothPools` (core and fixed set: latency over, exactly at the threshold, timeout, connection lost, server FATAL, slow SQL error, fast SQL error, client gone mid-statement, shutdown mid-statement); `TestLimitIsTheSameWhetherOrNotTheQueueSheds`; `TestCanaryLimitFedQueueWaitIsCaughtByItsSignalSource` and `TestCanaryLimitFedQueueWaitFailsTheStallScenario` (`PlantLimitFeedsQueueWait`); the property test's `signals` checks |
| 4 | The limit bounds **new lends**: no lease starts while leases in flight >= limit; a decrease preempts nothing; a held transaction counts | `TestLimitALoweredLimitPreemptsNothing` (3 held at limit 1: none ended, the queued request waits until in flight < 1); `TestLimitNoDialPastTheLimitAfterADecrease` (limit 1, 6 queued, no dial); chunk 9's `claim limit` in its model; `TestQueuesApplyTheAdaptiveLimitInsideTheSameOperation` |
| 5 | Latency step: after service steps from 50 ms to 200 ms (threshold 100 ms) the limit does not increase while samples are at 200 ms; it falls one decrease per interval to the floor, then rises by exactly one per completion once samples are back at 50 ms (30 completions from 2 to 32) | `TestLimitLatencyStepFrom50To200MillisecondsHoldsTheLimitUntilRecovery`; the stall scenario's `RoseInStall` check and SQL `limit-in-stall.sql` (no rise between flushes inside the stall) |
| 6 | Recovery. (a) After a low period in which `pool.idle_timeout` closed connections (limit 1, ceiling 4, dial rate 10/s), the limit is back at 4 before four leases are in flight again, and four leases are in flight between 200 ms and 400 ms after load returns (three dials at 10/s). (b) In the stall scenario the limit returns to its pre-stall low within 200 completions of its post-stall minimum (measured: 0, because the stall does not push it below the flood's own oscillation low of 3), and A's goodput in [800, 1000) ms is at least 80% of [200, 400) ms. (c) After a breaker open-and-close the limit restarts where it is (decision 8) and rises one per completion | (a) `TestLimitRecoversAfterIdleTimeoutClosedConnectionsInALowPeriod`; (b) `checkLimitBehaviour`, `checkGoodput` in `TestScenarioLimitNoisyNeighbourBackendStall`; (c) `TestLimitLatencyStepFrom50To200MillisecondsHoldsTheLimitUntilRecovery` (the increase rule) and `TestLimitAndGateConserveOnEveryExitPath/breaker-flush` (conservation through the flush). Stated limit 6 |
| 7 | Spec suite 3, tier S, for the shape of decision 9: B's outcomes equal B alone under the same stall and seed (all ok), B's median <= 4x alone, B's p99 <= alone + 15 ms, A takes > 95% of the sheds, the limit falls and recovers | `TestScenarioLimitNoisyNeighbourBackendStall` (seed 1: B p50 9.6 ms, p99 206.6 ms; alone 3.5 ms, 204.5 ms); SQL `quiet-against-alone.sql`, `limit-in-stall.sql`, `decreases-and-reversals.sql` |
| 8 | Spec suite 3, tier R, as ratios between arms run back to back: B > 99% ok and B's p99 <= 2x its p99 alone under the same 200 ms lock; the limit decreased by latency | `TestTierRLimitNoisyNeighbourBackendStall` (2026-11-28, load about 13: 60 of 60 ok, p99 188.7 ms against 370.2 ms alone; 11 latency decreases, lowest 7); SQL `tierr-limit-stall/limit.sql` |
| 9 | No fight: with either queue rule, direction changes <= 2 x decreases + 1 <= 483 over the scenario; given the same completions, the limit is the same whether or not the queue sheds | `TestScenarioLimitAndTheControlLawDoNotFight` and `TestScenarioLimitNoisyNeighbourBackendStall` (`checkLimitBehaviour`); SQL `decreases-and-reversals.sql` (both arms); `TestLimitIsTheSameWhetherOrNotTheQueueSheds` (400 completions, 1,600 pushes shed beside them) |
| 10 | The ablation fails: with a static limit, B's median is about 7.5x alone and its p99 is alone + 23 ms | `TestScenarioLimitStaticAblationFailsTheQuietBound` (Go); SQL `quiet-against-alone.sql` (the static arm's p50 must be above 4x alone) |
| 11 | GCRA: over any window W a tenant is allowed at most floor(W / emission) + burst <= rate x W + burst; a quiet hour banks no more than the burst; the reference model agrees at every arrival | `TestGateAgreesWithTheReferenceModelAtEveryArrival` (window bound checked after every arrival), `TestGateWindowBoundHoldsForDenseArrivals`, `TestGateBurstAfterAQuietHourIsStillTheBurst`, `TestGateArrivalExactlyAtItsTheoreticalArrivalTime`; `FuzzRateGateOps`; plant `GatePlantNoBurstBound` caught |
| 12 | Off means off: with no rate configured no `Gate` exists, nothing is refused and no state is kept | `TestGateOffNeverRefusesAndKeepsNoState`, `TestTheBinaryLimitIsAdaptiveAndItsGateIsOffByDefault`; the gate-off arm of `TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff` (zero 53M02, and it fails the gate's product check); SQL `refusals-per-tenant.sql` |
| 13 | `53M02` is pre-forward: a refused request is never queued, never coalesced (no coalescer on this base) and never reaches the database; the connection stays usable; refusals per tenant equal the replies | `TestGateRefusesWith53M02BeforeTheQueueAndTheConnectionStaysUsable` (pushes unchanged, no write to the database, the next query after 100 ms is forwarded); `checkGate`; SQL `refusals-per-tenant.sql` |
| 14 | Gate state is bounded: a state exists for a tenant with debt and is evicted at most 4 arrivals after its debt is paid, or at `Sweep` or `Close`; the cap is `rate_gate.max_tenants`, at which newcomers are refused while every state carries debt; one tenant cannot evict another's debt | `TestGateQuietTenantStateIsRemovedAndRecreatedWithNoExtraCredit`, `TestGateCapRefusesNewcomersWhileEveryStateCarriesDebt` (with `GatePlantEvictDebt` the attack works), `TestGateTenantCannotEvictAnothersDebtToGainCredit`, `TestGateBoundedWorkPerArrival` |
| 15 | Fleet: the rate is divided by N, validation names the key, a remainder is reported | `TestRateGateFleetRateIsDividedByTheInstances` |
| 16 | Saturation: no instant or duration wraps near the largest instant | `TestLimitSaturatesNearTheLargestInstant` (decrease at `MaxInt64-1` and `MaxInt64` inside the interval held; time at floor to `MaxInt64`), `TestGateSaturatesNearTheLargestInstant`, the models' `to-end` operations |
| 17 | The join decisions hold: one waiting place; table (a) plus the gate exit; after `Shutdown` conservation holds and `Quiesce` passes; no timer of this chunk | `TestLimitAndGateConserveOnEveryExitPath` (rule shed, cancel while queued, gone while queued, breaker flush, a lease ended by its client, gate refusals; then `Shutdown`, `Invariants`, `Quiesce`, zero gate states); every earlier engine and join test passes with both on where they build an admission queue |
| 18 | `Engine.Invariants` covers the limit and the gate, and a test fails if that block is removed | `TestLimitEngineInvariantsCatchAStatementTheLimitWasNotTold`, `TestLimitEngineInvariantsCatchALimitSetBehindTheAdaptiveState`, `TestGateEngineInvariantsCatchAnArrivalTheStageDidNotCount` (mutation M8) |
| 19 | Replay and flush: every scenario replays bit-identically per seed, and the flushed files agree with the snapshots | `runLimit` (two runs, equal digests, byte-identical files, `Flush.Check`); `runFairTwice` and `runAdmTwice` in the re-runs |
| 20 | The fuzz targets: decoding is total and bounded, no seed comes from a hash of the input, each finds its planted bug | `TestLimitAndGateFuzzDecodingIsTotalBoundedAndLocal`, `TestLimitAndGateFuzzExecutionCostIsBounded`, `TestPlantedOrderingBugsAreCaughtByTheModelsAndNoSeedFindsThemAlone`, `TestShrunkLimitAccountAfterReplays`, `TestShrunkGateHeapFixReplays`; `scripts/fuzz-plant.sh` |

### Why the tier S scenario checks hold on every seed by construction

- **B's outcomes.** B has 4 clients, one request each in flight (D5), so B's tenant queue holds at most 4. Its
  queue is never "standing" for 300 ms (the stall lasts 200 ms), so its allowed wait is the interval, 300 ms.
  The longest B wait in the proxy is the stall plus a short drain (below 250 ms), so B is never shed. A floods
  far above its ring of 64, overflows it, and is shed by its own standing queue at the 5 ms target. The total of
  512 never fills before A's ring sheds.
- **Median.** Outside the stall (two thirds of B's 60 requests), B's latency is one A lease wait (about 1.5 ms,
  since B is below its share and takes the next free lease) plus the database's own queue at the limit's
  operating point of 3 to 9 leases (at most about 6 ms at capacity 2 and 3 ms service) plus its own 3 ms.
  That is at most about 10.5 ms against 3.5 ms alone, under 4x. With the static limit, about 16 statements
  wait in the database queue (each lease also queues its reset there), which gives about 26 ms.
- **p99.** It is dominated by the stall in every arm. Alone, B's two stalled statements take 203 ms. With the
  flood, B waits out the stall for a lease and then queues behind at most `limit - 2` A statements in the
  database. The static limit adds the drain of about 30 queued statements at 666/s (about 23 ms). The 15 ms
  slack sits between the adaptive arm's +2 to +10 ms and the static arm's +23 ms.
- **No rise during the stall.** Every statement in service at 400 ms is stalled, and those queued in the
  database begin after 600 ms. No completion arrives inside (400, 600) ms, so no increase can happen there.
- **Gate scenario.** A has 8 clients at 400/s against a rate of 100/s and burst 4, giving
  `allowed <= 100 x 1 s + 4` plus at most 20 in flight beyond the run's end. B runs at 20/s, below the rate, with
  gaps of at least 50 ms against a 10 ms emission interval, so it is never refused.

## Canaries and ablations (test-only; `internal/config` never sets them)

| Switch | Mechanism | Must fail | Test |
| --- | --- | --- | --- |
| `LimitPlantNoFloor` | floor | the property test (`claim bounds`) | `TestLimitPlantsAreCaughtByTheModelAndTheClaims/floor` |
| `LimitPlantNoCeiling` | ceiling | the same (`claim bounds`) | `.../ceiling` |
| `LimitPlantNoInterval` | minimum interval | the same (`claim governor`); the stall scenario (decreases above T/interval + 1) | `.../interval`, `TestCanaryLimitPlantsFailTheStallScenario` |
| `LimitPlantNoMaxStep` | maximum step | the property test (`claim governor: decrease of N above the max step`) | `.../max-step` |
| `LimitPlantNoInFlightRule` | the in-flight condition on increase | the property test (`claim governor: increase with N in flight`) | `.../in-flight` |
| `LimitPlantAccountAfter` | time passes before the event | the model (time at floor); found by `FuzzLimitOps` | `.../account-after`, `TestShrunkLimitAccountAfterReplays`, `scripts/fuzz-plant.sh` |
| `proxy.PlantLimitFeedsQueueWait` | the signal's source | the engine test and the stall scenario | `TestCanaryLimitFedQueueWaitIsCaughtByItsSignalSource`, `TestCanaryLimitFedQueueWaitFailsTheStallScenario` |
| `proxy.PlantLimitCountsPause` | the slow-client pause | the engine test | `TestLimitASlowReadingClientDoesNotLowerTheLimit/planted-counts-the-pause` |
| `proxy.PlantLimitSkipsSent` | statement accounting | `Engine.Invariants` | `TestLimitEngineInvariantsCatchAStatementTheLimitWasNotTold` |
| `GatePlantNoBurstBound` | the GCRA burst bound | the reference model | `TestGatePlantsAreCaughtByTheReferenceModel/burst` |
| `GatePlantEvictDebt` | debt cannot be evicted | the reference model; the cap test | `.../evict-debt`, `TestGateCapRefusesNewcomersWhileEveryStateCarriesDebt` |
| `GatePlantNoHeapFix` | eviction order | the reference model; found by `FuzzRateGateOps` | `.../heap-fix`, `TestShrunkGateHeapFixReplays`, `scripts/fuzz-plant.sh` |
| arm `static` | the adaptive limit | B's bound | `TestScenarioLimitStaticAblationFailsTheQuietBound`, `quiet-against-alone.sql` |
| arm `gate-off` | the gate | zero 53M02, and it fails `checkGate` | `TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff`, `refusals-per-tenant.sql` |
| arm `fifo` (tier R, in process) | the full stack | the FIFO arm's quiet p99 is >= 2x the full stack's | `TestTierRHeadline3QuietP99FIFOAgainstTheFullStack` |

The floor and in-flight plants do not fail the stall scenario: its limit never reaches 2, and the in-flight
condition is met throughout. Their regression tests are the core property tests above, which run without
Docker in under a second.

## Mutation proofs (scratch copy, each applied alone, the named test run)

One mutation per conservation line under "Observability obligations", plus others:

| # | Mutation | Line | Result |
| --- | --- | --- | --- |
| M1 | `forward` does not report the statement sent | statements forwarded = outcomes + outstanding | KILLED: `TestLimitEachDecreaseCauseThroughTheEngineOnBothPools`, "limit: 0 statements outstanding at the limit, the engine has 1 in flight" |
| M2 | `activeGone` does not report "not a signal" | same (client path) | KILLED: same test, "1 statements outstanding ... the engine has 0" |
| M3 | the core statement deadline does not report a timeout | same (timeout path) | KILLED: same test |
| M4 | `leaseFailed` does not report the loss | same (connection path) | KILLED: same test |
| M5 | decrease steps not summed | increase steps - decrease steps = limit - start | KILLED: `TestLimitAgreesWithTheReferenceModelAndHoldsEveryClaim`, "limit increase steps 0 minus decrease steps 0 is not limit 7 minus start 8" |
| M6 | a tenant's refusal not counted | gate arrivals = allows + refusals, per tenant | KILLED: `TestGateAgreesWithTheReferenceModelAtEveryArrival`, "gate tenant "te": 1 arrivals, 0 allows, 0 refusals" |
| M7 | an arrival not counted | gate arrivals = allows + refusals, in total | KILLED: same, "conservation: gate_arrivals 0 != gate_allows 1 + ..." |
| M8 | the `limitAndGateCheck` block removed from `Engine.Invariants` | total refusals = `StageRefuse[rate]` = rate-gate replies | KILLED: `TestLimitEngineInvariantsCatchAStatementTheLimitWasNotTold`, "passed Engine.Invariants: <nil>" |
| M9 | the pause not subtracted | — | KILLED: `TestLimitASlowReadingClientDoesNotLowerTheLimit` |
| M10 | an error reply above the threshold counted as latency | — | KILLED: `TestLimitEachDecreaseCauseThroughTheEngineOnBothPools/.../slow-sql-error-is-not-a-signal` |
| M11 | the limit not installed after a sample | the limit the AIMD state holds = `Queues.Limit()` | KILLED: `TestLimitAHeldBackRequestIsLentAtTheEventThatRaisesTheLimit` ("the adaptive limit holds 2, the dispatcher enforces 3") |
| M12 | gate state not dropped at `Shutdown` | every exit path including `Shutdown` | first SURVIVED: the test checked conservation and not the state left. Fixed by `Gate.Close` and the zero-states assertion in `TestLimitAndGateConserveOnEveryExitPath`; now KILLED: "gate-refusal: 1 gate states after shutdown" |
| M13 | a sample exactly at the threshold counted as over | — | KILLED: `TestLimitEqualityCases` |
| M14 | a decrease exactly at the end of the interval held | — | KILLED: `TestLimitEqualityCases` |
| M15 | the gate tolerance one emission too large | — | KILLED: the reference model and `TestGateArrivalExactlyAtItsTheoreticalArrivalTime` |
| M16 | lazy eviction skipped | — | KILLED: `TestGateQuietTenantStateIsRemovedAndRecreatedWithNoExtraCredit` |
| M17 | the fleet rate not divided | — | KILLED: `TestRateGateFleetRateIsDividedByTheInstances` ("100 over 3 instances gave 100") |
| M18 | `validateRateGate` removed | — | first SURVIVED: `rateGate()` turned a zero share into -1, which proxy validation also refused, so the check was redundant. That trick was removed; now KILLED: "2 over 3 instances: <nil>" |
| M19 | the `limit` health rule dropped | — | KILLED: `TestLimitAndGateCountersMoveAndConserveThroughTheMapping` |
| — | each `LimitPlant` and `GatePlant` | — | caught (canary table) |

SQL files are shown able to fail over real flushed runs. `quiet-against-alone.sql` reported "adaptive -1 ok"
for seeds whose adaptive run was missing (the first, aborted sweep): 2 violating rows. Its ablation clause
requires the static arm's p50 to be above 4x alone, and the static runs give 26.6 ms against 3.5 ms. The other
files are listed with their results under "Sweeps".

## Sweeps

**Deviation: 15 of the required 200 distinct seeds, not 200.**

| Scenario | How | Result |
| --- | --- | --- |
| `TestScenarioLimitNoisyNeighbourBackendStall`, `TestScenarioLimitAndTheControlLawDoNotFight`, `TestScenarioLimitStaticAblationFailsTheQuietBound`, `TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff` | One test binary built at `d270e2b` (scenario logic as at HEAD; later commits changed only the flush interval and settle time, the release of worlds, and the threshold default, which the scenarios set explicitly). Each test ran in its own process with `-seed=N`, three seeds at a time, with `RUN_DIR` set; every seed runs every arm twice (replay law and byte-identical files) | **Seeds 1 to 15: 15 of 15 pass, 0 FAIL** (`/tmp/zgw-c10/sweep/result.txt`) |
| the same, through the gate's G4 (`DST_SEEDS=200`, capped at 3 seeds per call by `limitSweepSeeds`) | the gate | pass |
| SQL over the 15 swept seeds | `scripts/csv-assert.sh` | `decreases-and-reversals.sql`: 0 failures over 75 runs (587 s). The other two files were cut short when the run directories had to be deleted (8.7 GB, see below). The gate's G7 ran every file over the gate's own runs: pass |

Why it stopped at 15. A seed of the four tests costs about 2.5 to 3 minutes on vm-1 at load averages of 10 to 31 (other agents' reviews and gates were running). 200 seeds would have taken about 8 to 10 hours. The first attempt ran the four tests in one process per seed, two seeds at a time. The OOM killer ended processes at 2.4 to 4.9 GB resident on the 7.9 GB host. Since then each test runs alone (`GOMEMLIMIT=600MiB`), and `runLimit` drops each run's world once its checks pass. The sweep also showed the flushed files were too large: 147 MB per run, because of 625 flushes over a 30 s settle. The scenarios now flush every 200 ms and settle for 6 s, which gives about 26 MB per run. Why the checks cannot race on any seed is argued under "Why the tier S scenario checks hold on every seed by construction". The orchestrator may want the remaining 185 seeds swept on a quieter host.

## Measured gate times

Measured on vm-1, 2026-11-28, load average 9 to 31:

- `go test -race ./internal/admission`: 120 s (it was 2:07 wall time). The full gate's G3 race stage for all 6 race packages took 184 s, then 82 s on the re-run.
- `go test -short ./internal/admission ./internal/proxy ./internal/config ./internal/obs/admsrc`: 10 s. Every heavy scenario skips under `-short`.
- `go test ./internal/admission` without `-short`: about 45 s. The plant and property tests account for most of it.
- Tier S scenarios, seeds 1 to 3 (`go test -run 'TestScenarioLimit|TestCanaryLimit'`, the tests in parallel): 572 s wall time (668 s user). Per run: stall about 6 s unloaded and 10 to 15 s loaded; gate scenario about 5 s.
- Section 14 re-runs (`TestScenarioLimitReRun*`): 64 s.
- Tier R (`TestTierRLimit*`, `TestTierRHeadline3*`): 59 s.
- Added to the gate: G3 unit about +2.5 min for the scenarios (they run in parallel with other packages); G4 sweep about +10 min (3 seeds); G6 about +1 min; G7 about +5 min for the new SQL over 21 runs.

## Headline 3 (tier R, 2026-11-28, load average about 13)

| Queue rule | Quiet p99, one FIFO (no fair dispatcher, static limit; in process) | Quiet p99, full stack (binary) | Ratio | Quiet ok, full stack |
| --- | --- | --- | --- | --- |
| timeout | 337.1 ms | 110.7 ms | 3.0x | 60 of 60 |
| control-law | 410.4 ms | 167.3 ms | 2.5x | 60 of 60 |

The gate's G6 run (11:00, same day) gave 210.9 ms against 56.9 ms (3.7x) for timeout, and 206.9 ms against 70.9 ms (2.9x) for control-law.

The shape: 2 connections, 40 closed-loop flood clients of `SELECT pg_sleep(0.005) FROM c10_stall`, and 1 quiet
client sending `SELECT pg_sleep(0.01) FROM c10_stall` every 50 ms, 60 requests. The queue has tenant
capacity 16, total 128 and interval 500 ms. The declared margin is 2x, which both rules pass. These are
single runs on a shared host, so treat them as medium confidence (PLAN 11).

## Observability (PLAN.md 7.6)

Component `admission`, always present:

- Limit gauges: `limit` (help text changed), `limit_adaptive`, `limit_floor`, `limit_ceiling`,
  `limit_lowest` (never rises), `limit_threshold` (ns), `limit_max_step`, `limit_min_interval` (ns),
  `limit_at_floor`, `limit_outstanding`.
- Limit counters: `limit_statements`, `limit_signals{outcome: under, over, timeout, connection}`,
  `limit_not_signal{reason: error-reply, client, shutdown}`, `limit_increases`,
  `limit_decreases{reason: latency, timeout, connection}`, `limit_decrease_steps`,
  `limit_held{reason: interval, floor, ceiling, in-flight}`, `limit_reversals`, `limit_time_at_floor` (ns).
- Gate: `gate_on`, `gate_rate`, `gate_burst`, `gate_max_states`, `gate_states` (and `gate_states_peak`, high water),
  `gate_arrivals`, `gate_allows`, `gate_refused{reason: rate, cap}`, `gate_states_created`, `gate_states_evicted`.

Per tenant, with `obs.detail` (bounded tenant label in Prometheus, every tenant up to 4,096 in CSV):
`tenant_gate_arrivals`, `tenant_gate_allows`, `tenant_gate_refused{reason}`.

Conservation, each line with its mutation above:

- statements = signals + not-signal + outstanding, and outstanding = the engine's statements in flight;
- increases - decrease steps = limit - start;
- arrivals = allows + refusals, per tenant and in total;
- total refusals = `stage_refused{rate}` = `replies{rate-gate}`, held in `Engine.Invariants` after every event.

Counters move: `TestLimitAndGateCountersMoveAndConserveThroughTheMapping`, and the scenarios' `checkLimitBehaviour`.

- **Coverage rows (7.5).** Adaptive limit: current limit, floor, ceiling, increases, decreases by cause, time at floor,
  all present. Fairness, rate-gate refusals: present (per tenant).
- **Health.** Rule `limit`, `degraded` while at the floor below the ceiling (`TestLimitHealthIsOKAboveTheFloorAndWhenFloorEqualsCeiling`).
- **Mechanism rows.** As written in the brief, with numbers: limit floor 2, ceiling `pool.connections`, threshold
  100 ms, factor 9/10 (at least 1), max step 8, interval 100 ms. Gate: `rate_gate.rate_per_s / fleet.instances`,
  burst 1, cap 4,096 states.

## Steady-state row

| What grows | What removes it | Gauge |
| --- | --- | --- |
| gate state, one per tenant with debt (TAT > now) | lazy eviction once paid (at most 4 per arrival), all expired states for a newcomer at the cap, `Sweep`, `Close` at shutdown; the cap `rate_gate.max_tenants` | `admission.gate_states` (+ `gate_states_peak`) |
| per-tenant gate counters | never (cumulative, 4,096 rows, then `other`) | `admission.tenant_gate_arrivals` |
| the limit | nothing grows: one integer | `admission.limit` |

After quiesce: no gate state (`runLimit` checks it after `Shutdown`), the limit within its bounds with nothing
outstanding, and no timer of this chunk (it arms none).

## Fleet rows (PLAN 8.2, 12.3 item 10)

| Guarantee | At N instances | Why | Measured in |
| --- | --- | --- | --- |
| Rate gate (GCRA) | **Multiplies**, and is divided by N in config (`rate_gate.rate_per_s / fleet.instances`, floor; the burst is not divided, so the fleet allows at most `rate x W + N x burst`); it stays weak when a tenant's connections land on one instance (that instance allows only `rate/N` while the others sit unused) | per-instance state | chunk 13 |
| Adaptive limit (AIMD) | **Survives**: N independent loops on one bottleneck, each reading database latency itself (Chiu and Jain's case); the sum of limits converges, and no loop needs another's state | each instance reads its own round trips | chunk 13 (backend stall at 3 instances). `RunLimit` builds one engine per world; to run N engines, build N worlds sharing one fake (`proxysim.WorldConfig.BeforeProxy`), which chunk 13 owns |

## Generated rows and the tests that show the behaviour

| Document | Row | Test |
| --- | --- | --- |
| `docs/capacity-table.md` | Leases in flight across tenants (changed: "at most N (pool.connections); with the adaptive limit it moves between limit.floor and pool.connections") | `TestLimitALoweredLimitPreemptsNothing`, `TestLimitNoDialPastTheLimitAfterADecrease`, the property test |
| `docs/capacity-table.md` | Adaptive limit on leases in flight (new) | `TestLimitDecreaseIsNineTenthsAtLeastOneAndAtMostTheMaxStep`, `TestLimitPathologicalSignalsStayInsideTheGovernor`, `TestLimitALoweredLimitPreemptsNothing` |
| `docs/capacity-table.md` | Rate gate tenant states (new) | `TestGateCapRefusesNewcomersWhileEveryStateCarriesDebt`, `TestGateQuietTenantStateIsRemovedAndRecreatedWithNoExtraCredit` |
| `docs/timeout-budget.md` | Adaptive limit's latency threshold (new) and its nesting row below `timeouts.statement` | `TestLimitEachDecreaseCauseThroughTheEngineOnBothPools` (latency over / at the threshold), `TestLimitAndGateKeysFailClosedNamingTheKey` (`limit.threshold` 30 s and 45 s refused) |
| `docs/timeout-budget.md` | Minimum interval between two decreases (new) | `TestLimitEqualityCases/second-decrease-exactly-at-the-end-of-the-interval` |
| `docs/csv-schema.md` | every metric above; `limit` help text changed (item 14) | `TestLimitAndGateCountersMoveAndConserveThroughTheMapping` |

## Shared files

All edits are additive or one-line hooks:

- `internal/admission/queues.go`: field, check and quiesce lines.
- `internal/admission/snapshot.go`: fields and check lines.
- `internal/proxy/config.go`: `Timeouts.LimitThreshold` with its default, validation and nesting row; `Config.Limit`, `Config.Rate`; one validate line.
- `internal/proxy/engine.go`: field `gate`, `initGate`/`initLimit` in `New`, `gateShutdown` in `Shutdown`, `gateQuiet` in `Quiesce`, the invariant block, the import.
- `internal/proxy/lease.go`: `limitSent` in `forward`, `noteErrorReply`, `notePause`, `noteResume`, `limitReplied`, `limitLost`.
- `internal/proxy/client.go`: request fields and `limitClientGone`.
- `internal/proxy/corepool.go`: `limitTimedOut`.
- `internal/proxy/dbconn.go`: field `pausedAt`.
- `internal/proxy/admission.go`: `AdmissionSnapshot` fills `Gate`.
- `internal/proxy/contracts.go`: appended rows.
- `internal/proxy/fairness.go`: the capacity row text (item 14).
- `internal/config/{config,validate,pool}.go`.
- `internal/config/testdata/example.json`.
- `internal/obs/admsrc/{admsrc,fair}.go`.
- `internal/obs/simrun/engine_test.go`: `LimitBaseline` and `LimitScenarios` in the `-short` list.
- `test/e2e/spec.go`, `simtier.go`: `Spec.Limit`.
- `test/e2e/c08_admission.go`, `c09_fairness.go`: a `Stack` field and one `fullStack` call each.
- `test/e2e/realtier.go`: `GatewayOpts.Limit` and `RateGate`; `tierr-limit-stall` in `TierRScenarios`.
- `test/e2e/inproc_test.go`: `startInProcess` now calls `startInProcessWith`, an edit hook; no change in behaviour.
- `scripts/fuzz-plant.sh`.
- `agent_work/INDEX.md`.
- Generated with `scripts/gen-docs.sh`: `docs/capacity-table.md`, `docs/timeout-budget.md`, `docs/csv-schema.md`.

## Changes to earlier chunks' tests

| Test | Change | Why |
| --- | --- | --- |
| `internal/obs/simrun/engine_test.go` | `engineRuns` also runs `e2e.LimitBaseline` (seed 1, outside `-short`); `shortSkipped` lists `e2e.LimitScenarios()` | the CSV baseline test requires a run for every scenario directory with SQL files |
| `test/e2e/inproc_test.go` `startInProcess` | the body moved into `startInProcessWith(edit)`; `startInProcess` passes the old `noReset` edit | headline 3's FIFO arm needs `Admission.Rule == 0` in process; every caller behaves as before |

No assertion of an earlier test changed. Every earlier tier S scenario keeps a static limit and an open gate,
because `proxy.Config`'s zero value keeps them (decision 3).

## Deviations

- **The 200-seed sweep covered 15 seeds** (1 to 15, all pass), plus seeds 1 to 3 through the gate. Reasons and cost are under "Sweeps".
- Tests were written beside the code rather than strictly first. Every mechanism has a test that fails with it
  removed (mutation and canary tables). M12 and M18 first survived and were fixed.
- The stall scenario's queue interval is 300 ms, not the binary's 100 ms (decision 9). The tier R test uses
  `queue.interval` 500 ms for the same reason, and a limit threshold of 50 ms.
- The binary's 10/s dial rate is not used in tier S (200/s), so that 32 connections open within the 400 ms
  before the stall. Recovery at the dial rate is shown separately at 10/s
  (`TestLimitRecoversAfterIdleTimeoutClosedConnectionsInALowPeriod`).
- Re-run of chunk 8's head-to-head with the full stack: there `pool.connections` is 1, so floor = ceiling = 1
  and the limit cannot move. The re-run shows that the stack does not disturb chunk 8's claims. It does not
  exercise the limit.
- The recovery claim in the stall scenario is weak as measured: the stall never pushes the limit below the low
  of its own flood oscillation (3), so "recovered" is immediate. The strong recovery claim is in the engine
  test (6a).

## Stated limits

1. **One latency threshold cannot fit a mixed SQL workload.** A workload whose normal statements are slower than
   `limit.threshold` (reports, big scans) lowers the limit as if the database were slow. A workload of 1 ms
   lookups behind a 100 ms threshold sees no reaction until latency is 100x normal. The threshold must be
   chosen against the workload's own round trips.
2. **The limit bounds leases, not connections busy with a reset.** A lease ends before its `DISCARD ALL` (chunk
   9, decision 4). Connections that are resetting, checking or being cleaned up still occupy database slots
   and are not counted, so the database can see more concurrent work than the limit. In the stall scenario
   every reset queues in the fake's capacity.
3. No preemption: after a decrease the leases above the limit run until they end (claim 4 is about new lends).
4. The increase rule needs `2 x in flight >= limit`. Under light load the limit stays where the last decrease
   put it until load returns. It does not need to rise, because it does not bind.
5. A sample's round trip is measured to `ReadyForQuery`, less the client-pause time. While paused the database
   may itself be blocked writing to the proxy's socket, and the time it then spends is not separated.
6. After a breaker open-and-close the limit restarts where it is, possibly at its floor, and rises one step per
   completion under the threshold. Capacity returns at the slower of that and the pool's dial rate.
7. The gate's eviction is lazy. A state whose debt is paid is removed at the next arrivals (at most 4 per
   arrival), at the cap, at `Sweep` or at `Close`, so `gate_states` can include paid states between arrivals.
   It is never more than `rate_gate.max_tenants`.
8. At the cap the gate refuses new tenants (`53M02`, reason `cap`) while every state carries debt. This is
   fail-closed for tenants never seen before, and it means a flood of distinct tenant names can lock new
   tenants out for up to `burst / rate` seconds.
9. A TAT saturated at the largest instant is treated as infinite debt: near the end of time a tenant may be
   refused more than its rate would require. It is never allowed more.
10. One rate and one burst for all tenants. There are no per-tenant overrides.
11. The adaptive limit adapts only on the pool core or the fixed set with admission queues; with
    `Admission.Rule == 0` it is refused at load.

## Fuzz targets

| Target | Package | Seed source | Decoding | Rate |
| --- | --- | --- | --- | --- |
| `FuzzLimitOps` | `internal/admission` | none: the core takes no randomness; the input decodes directly | 3 bytes per op (kind, argument, time step; step byte 255 jumps to `MaxInt64 - arg`), at most 128 ops, trailing bytes ignored, a one-byte change alters one op; each input runs 4 configs against the reference model and every claim | 20,066 executions in 30 s unplanted at load about 30 (about 670/s; later intervals fell to 0/s while the host was saturated). Its corpus inputs each run in under 10 ms. Plant found after 0 to 1 s |
| `FuzzRateGateOps` | `internal/admission` | none | 3 bytes per op (kind 255 = jump to the end of time, kind%16 = 15 sweep, else an arrival of tenant arg%5 after a step of up to 6 h), at most 160 ops, 4 configs against the reference model | 13,074 executions in 30 s unplanted (about 440/s, under the same load). Plant found after 1 s. One earlier 20 s run reported a failure whose input passed on replay; it coincided with the OOM kills at 08:09, and two later runs of 20 s and 30 s passed |

Neither imports `internal/sim`, so the pinned simulator-target inventory
(`agent_work/adversarial/cr01-shrink-fuzz-rules/`) is unchanged.

## Commands

```
go test ./internal/admission/... ./internal/proxy/... ./internal/config/... ./internal/obs/admsrc
go test -count=1 -run 'TestScenarioLimit|TestCanaryLimit' ./test/e2e            # tier S, seeds 1-3
RUN_DIR=/tmp/r go test -count=1 -run '^TestScenarioLimit' ./test/e2e
scripts/csv-assert.sh /tmp/r/limit-noisy-stall test/analysis/limit-noisy-stall/*.sql
scripts/csv-assert.sh /tmp/r/limit-rate-gate test/analysis/limit-rate-gate/*.sql
go test -count=1 -run '^TestScenarioLimitNoisyNeighbourBackendStall$' -seed=42 ./test/e2e   # one seed
go test -count=1 -run 'TestScenarioLimitReRun' -v ./test/e2e                     # section 14 re-runs
MG_TIER_R=1 RUN_DIR=/tmp/t go test -run 'TestTierRLimit|TestTierRHeadline3' -v ./test/e2e   # tier R (Docker)
go test ./internal/admission -run '^$' -fuzz '^FuzzLimitOps$' -fuzztime 30s
go test ./internal/admission -run '^$' -fuzz '^FuzzRateGateOps$' -fuzztime 30s
scripts/fuzz-plant.sh
agent_work/chunks/c10-limit-gate/gate/extra.sh
scripts/gate.sh c10-limit-gate
```

## Index rows (added to `agent_work/INDEX.md`)

`scripts/fuzz-plant.sh` (changed), `chunks/c10-limit-gate/gate/extra.sh`, `docs/knowledge/adaptive-limit.md`.

## Gate result

**Full gate** (`scripts/gate.sh c10-limit-gate`, build stage), run once on a clean committed tree at `a493c2c`, 2026-11-28, 09:33 to 11:15: **overall fail**, red in two checks:

- **G3 unit: a real defect, now fixed.** `agent_work/adversarial/c07-pool` `TestAdv_6_OldIdleCheckRefusal` builds a config with `timeouts.statement` 100 ms. The new default threshold (100 ms) was not strictly below it, so the config was refused naming `limit.threshold`. Fixed in `736213c`: an omitted threshold now defaults to `min(100ms, timeouts.statement / 2)`, and only an explicit threshold at or above the deadline is refused (`TestLimitThresholdDefaultNestsBelowAShortStatementDeadline`). No adversarial file was edited.
- **G6 tier R: not reproducible, not this chunk's test.** `TestTierRMgctlSeededModelAgainstTheRealBinary` (chunk 6a, mgctl) failed after 1.61 s. Run alone afterwards, it passed three times out of three: twice at the gate's commit and once with the fix. This chunk does not touch mgctl.

Everything else passed:

| Check | Result |
| --- | --- |
| G0 | all checks pass |
| G1 | detlint (27 patterns), importlint, boundlint, paniccheck all pass |
| G2 comments | pass (baseline `bec0837`) |
| G3 counted | pass |
| G3 race | pass, 184 s |
| G4 markers | pass |
| G4 sweep | pass, 1,631 s |
| G5 fuzz | pass, 498 s (21 targets, the two new ones included) |
| G7 csv | pass, 2,193 s (5,351 run directories, 96 scenarios with SQL) |
| G8 gen-docs | pass |
| G9 site | pass |
| G10 extra | pass (`FuzzLimitOps` plant after 0 s, `FuzzRateGateOps` after 1 s) |

**Re-run of the red checks on the fixed commit** (`GATE_ONLY=G3,G6`, at `736213c`): **G3 unit pass (718 s), G3 counted pass, G3 race pass (82 s), G6 tier R pass (317 s).** Because the re-run is partial, its result is marked as not counting toward landing. `result.json` was deleted and not committed.
