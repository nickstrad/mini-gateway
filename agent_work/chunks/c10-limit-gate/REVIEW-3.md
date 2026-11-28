VERDICT: NITS

## Findings

1. **MINOR** — `internal/proxy/lease.go:187-196`, `internal/proxy/retry.go:182-198`, `internal/proxy/coalesce.go:499-503`
   - **What is wrong:** When a coalesced flight (or any request) is retried after a zero-byte write refusal, `forward` resets `req.sent`, `req.start`, and `req.relayed`, and `coalRetried` resets `req.stored` and `req.sawErr`, but nothing resets `req.errored` (or `req.paused`). In `relayEvents` (`lease.go:289-290`), `e.noteErrorReply(c)` (`req.errored = true`) sits right beside `e.coalSawError(c)` (`req.sawErr = true`). While `req.store == true`, `coalStoring` buffers incoming database messages without incrementing `req.relayed`, so if a non-fatal `ErrorResponse` (without `ReadyForQuery`) arrives before `EvDBWriteRefused` + `EvDBClosed`, `reachedFor` still returns `work.No`, the retry is granted, `coalRetried` clears `req.sawErr`, and stale `req.errored == true` carries into attempt 2. When attempt 2 then returns a clean slow reply above `limit.threshold`, `Limit.Sample` misclassifies it as `NotSignalErrorReply` instead of `SamplesOver` (`CauseLatency`) and skips the latency decrease.
   - **How I know:** Reproduced directly in a scratch probe (`TestReview3ProbeStaleErroredOnRetriedFlight` under `/tmp/zgw-c10-limit-gate-review3/mut/internal/proxy/`): after sending an unsolicited non-fatal `ErrorResponse` on a storing flight followed by `refuse(on)` (retry granted) and a clean reply at `limitThreshold + 10ms`, `limitDelta` recorded `SamplesOver=0, NotSignal[NotSignalErrorReply]=1, Decreases[CauseLatency]=0`.
   - **What a fix must achieve:** Clear `req.errored = false` and `req.paused = 0` on every `forward` (or in `rerun`), alongside `req.relayed = 0`, so attempt 2 starts with fresh per-attempt limit state regardless of what arrived before a zero-byte refusal.

2. **MINOR** — `internal/proxy/join_limit_test.go:294-300`
   - **What is wrong:** `coalHandoff` (`internal/proxy/coalesce.go:567-593`) preserves `req.sent` correctly so a flight handed to a follower measures its round-trip time from the original `forward` instant (verified in a scratch probe), but no test in `internal/proxy` asserts that. `TestJoinLimitEveryFlightExitEndsItsOneStatementInExactlyOneOutcome/handoff-then-reply/relaxed` replies after 1 ms (well under the 50 ms threshold), so resetting `req.sent = e.now` during `coalHandoff` (mutation `Ma5`) survives the entire `internal/proxy` suite.
   - **How I know:** Applied `Ma5` (`req.sent = e.now` in `case cpActive:` of `coalHandoff`) in `/tmp/zgw-c10-limit-gate-review3/mut` and ran `go test -count=1 -short ./internal/proxy`: exit 0, 0 failures. A scratch probe (`handoff-measures-from-original-forward`: forward at `t=0`, join at `30ms`, handoff at `40ms`, reply at `55ms` vs `50ms` threshold) confirmed the product code produces `SamplesOver=1, CauseLatency=1`.
   - **What a fix must achieve:** Add a slow-across-handoff case (elapsed from `forward` > `limit.threshold`, elapsed from handoff <= `limit.threshold`) that asserts `SamplesOver == 1` and fails if `req.sent` is overwritten on handoff.

## Scoped join verification (1)–(7)

1. **Merge `4bce0a6` (13 conflicted files + `File.instances()` + auto-merged files):**
   - Verified `git show --cc 4bce0a6`, `git diff e9a66a9 4bce0a6`, and all 21 files touched on both sides of the merge base. `internal/config/limit.go` cleanly adopts chunk 12's `File.instances()` via `int64(f.instances())`. `docs/c4`, `book`, `README.md`, and `STATE.md` match `e9a66a9` identically.
   - No behaviour, test, or assertion of chunks 9, 10, 11, or 12 was dropped or weakened; all four chunks' adversarial suites pass unchanged in scratch runs (`c09` 9.6s, `c10` 29.5s, `c11` 6.4s, `c12` 0.6s).
   - Every chunk's block runs in `Engine.Invariants`, `Quiesce`, and `Shutdown` (all 13/13 killed on removal below).
   - `scripts/gen-docs.sh --check` passes (`docs/csv-schema.md`, `docs/timeout-budget.md`, `docs/capacity-table.md`, `docs/fault-matrix.md` current).

2. **Post-merge product changes (`ddfd135`, `17e7fd6`, `1d0eb16`, `6c598cf`, `e7ab0c1`):**
   - `internal/proxy/limit.go`: `gateAgrees()` extracted and invoked from both `limitAndGateCheck()` and `gateQuiet()` (still checks `StageRefuse[StageRate] == ByRow[ErrRowRateGate]` even when `e.gate == nil`). Complete on every path.
   - `test/e2e/c10_limit.go`: derived `LimitReplyGrace`, `LimitStallFlush()`, `LimitArmGateCoal`, `LimitCalmScenario`, `flushInterval()` for defaults, `BinaryDefaults()` copying `Coalesce`/`KeyScope`/`Retry`, explicit `ModeOff` in `LimitSpec.engine()`.
   - Only gap in composed product paths is Finding 1 (`req.errored` not reset on retry).

3. **Decisions (a)–(f):**
   - **(a)** Verified in code and tests: `limitSent` runs only in `forward`; every flight exit (shared reply, slow reply, slow SQL error, flight deadline, statement deadline, last waiter leaving, cross-tenant handoff, zero-byte refusal retry, connection loss, held-flight promotion refused at open and real `CoreBreaker` half-open states) accounts its statement once with `Outstanding == 0` after `Quiesce`. Scratch probes verified RTT is measured from original `forward` after handoff (55 ms -> `SamplesOver=1`), from promoted `forward` after strict-mode promotion (10 ms vs 75 ms arrival -> `SamplesUnder=1`), and that a real `CoreBreaker` in `BreakerHalfOpen` refuses promotion (`CoalescePromotedRefused=1, Sent=0, Outstanding=0, Quiesce=nil`). See Finding 2 for handoff-RTT test coverage.
   - **(b)** Verified: `leaseFailed` calls `limitLost` (`CauseConnection`) before `statementLost` offers the retry; the retry's `forward` counts as a second statement (`limit.Sent == retry.Attempts + forwarded retries`). Storm cannot push below `limit.floor` or decrease faster than once per `limit.min_interval`. Equality (`now - lastDecrease == MinInterval` vs `MinInterval - 1`) is tested in `TestLimitEqualityCases/second-decrease-exactly-at-the-end-of-the-interval` (`Mb4b` killed by 7 tests).
   - **(c)** Verified: held retries and flight owners stay in their tenant queue with `Releasable == 0` (zero dial demand), end at their own deadlines (`arrived + timeouts.statement` / flight deadline), and are dispatched at the limit raise via `fairRedispatch()` (idle conn) or `corePump()` -> `Demand(Releasable)` -> dial (0 idle conns, verified in scratch probe `TestReview3ProbeNoStrandOnRaiseWithZeroIdleConns` where `q.Held() == false, DBIdle == 0` and raising limit 2→3 with no further arrival dials and sends the waiting flight once). Promoted held flights at floor wait and are sent once.
   - **(d)** Verified: `startRequest` runs `gates` before `coalJoin`; `53M02` never joins or creates a flight; `rerun` re-enters `enqueue` without gating again; per-tenant `gate.RefusedTotal() == 53M02 replies` holds across followers and mid-flight `Shutdown` (verified in scratch probe `TestReview3ProbeGateShutdownPerTenantEquality` and SQL `refusals-per-tenant.sql` including `gate-on-coalesce`).
   - **(e)** Verified: strengthened `gateQuiet`, new `TestJoinInvariantsCatchAPoolCoreThatDisagreesWithTheEngine`, and `TestJoinTheLimitHealthRuleRunsBesideEveryOtherChunksRule`. All 13 `Invariants`/`Quiesce`/`Shutdown` blocks fail a test when removed (table below).
   - **(f)** Verified: running `coalesce.mode off` in `limit-noisy-stall`, `limit-calm-stall`, and `limit-rate-gate` (while adding `gate-on-coalesce`) does not hide a fault under shipped defaults. `limit-defaults-stall` runs the full binary defaults (`coalesce.mode auto`, `join strict`, `retry.policy off`, adaptive limit on, gate off): on seed 1, `long-adaptive` coalesces 1,763 hits out of 6,000 offered reads (604 DB statements) and still proves both halves of Claim 22 (50 ms stall: 60/60 B ok, 0 shed; 200 ms stall: B shed 8, 8, 1 of 60 in adaptive, static, alone because `queue.interval == 100ms < 200ms`). Narrowed claims 7 and 8 remain accurately stated.

4. **Randomized engine test (`internal/proxy/join_limit_ops_test.go`):**
   - Runs 300 sequences of 160 operations without `-short` (verified live: exact deterministic counts `asked:259, expired:800, promoted:399, promotedRefused:77, flushed:56, handoffs:140, decreases:[278,117,217], increases:311, heldFloor:528, heldIntvl:52, errorReplies:28, clientGone:99, gateRefused:1916, gateAllowed:5811`).
   - Explicit non-zero premise assertions at lines 218–227 ensure every combined regime is reached. Kills `Ma1`, `Ma3`, `Ma4`, `Mb1`, `Mb2` (via connection-decrease premise), `Mb3`, `Mb4a`, `Md1`, and `Md2`.

5. **Review 2's three findings closure:**
   - **Finding 1 (sweep split & calm split):** Verified `limitHeavySeeds = 3` (`NoisyNeighbour`, `ControlLaw`, `Defaults`), `limitSweepSeeds = 10` (`Calm`, `RateGate`, re-runs), `limit-defaults-stall` flushes every `2.2s` with `FlushAt: nil` (measured seed 1: 5 flushes / 5.7 MB vs 36 flushes / 36 MB; `quiet-shed-by-queue-rule.sql` reads `final` only). Splitting `limit-calm-stall` keeps per-seed fail-closed SQL intact across both directories (`fall-and-recovery.sql` + `limit-in-stall.sql` in `limit-calm-stall`; `quiet-against-alone.sql` + `decreases-and-reversals.sql` + `limit-in-stall.sql` in `limit-noisy-stall`).
   - **Finding 2 (fail-closed `limit-in-stall.sql` & derived grace):** `LimitReplyGrace = proxysim.NetOptions().Down.Latency.Base + Jitter = 150us` (derived from `simnet`, not tuned); `LimitStallFlush() = 400.150001ms` matches `watchLimit` (`now > from+LimitReplyGrace`) and SQL (`prev_t >= 400150001`). Both `limit-in-stall.sql` files emit flushes at `400000000`, `400150001`, `600000000` and fail closed when `400150001` is removed (below).
   - **Finding 3 (three doc sentences):** `git show 602a8d6` confirms eviction (`GateEvictPerOp` = 4 + at most 1 `evictOne` at cap), latency (`100 us base plus up to 50 us jitter`), and both harness overrides (`pool.idle_timeout 5s`, `limits.max_startup 512`) are aligned in `NOTES.md`, `docs/knowledge/adaptive-limit.md`, and `quiet-shed-by-queue-rule.sql`.

6. **`scripts/fuzz-plant.sh` (`e7ab0c1`):**
   - Widening `FuzzRateGateOps`'s accepted pattern to include `after a sweep [0-9]+ states` matches `internal/admission/gate_model_test.go:147`, a direct consequence of `GatePlantNoHeapFix` leaving paid-off states below a debt-carrying root on `Sweep`. Combined with `[ "$rc" = 0 ]` rejection at line 72, it cannot accept a run that did not find the plant. Verified live in scratch `extra.sh` (`FuzzRateGateOps` found plant in 1 s).

7. **Extra seeds beyond pinned ones:**
   - Seeds 42, 198, and 205 all passed in Go and DuckDB SQL across `limit-noisy-stall`, `limit-calm-stall`, `limit-rate-gate`, and `limit-defaults-stall` with 0 violations.

## Mutation checks

All mutations were applied one at a time in a fresh scratch copy (`/tmp/zgw-c10-limit-gate-review3/mut`, created via `git archive HEAD`) and scratch SQL copies (`/tmp/zgw-c10-limit-gate-review3/sql-mut`):

### Decisions (a)–(d)
- **Ma1 (`forward` calls `limitSent()` twice, `lease.go:192`):** **KILLED** (73 fails: `TestJoinLimitOneFlight…`, `TestJoinLimitEveryFlightExit…`, `TestJoinLimitRandom…`).
- **Ma2 (`limitReplied` counts coalesced followers in `inFlight`, `limit.go:122`):** **KILLED** (`TestJoinLimitOneFlightIsOneStatementAndItsFollowersAreNotInFlight`).
- **Ma3 (`statementDeadline` reports `limitClientGone` instead of `limitTimedOut`, `corepool.go:653`):** **KILLED** (8 fails: `TestJoinLimitEveryFlightExit…/flight-deadline/*`, `.../statement-deadline-of-a-live-flight/*`, `TestJoinLimitRandom…`).
- **Ma4 (`coalHandoff` ends and restarts limit statement, `coalesce.go:585`):** **KILLED** (5 fails: `TestJoinLimitEveryFlightExit…/handoff-then-reply/relaxed`, `.../handoff-twice-then-leave/relaxed`, `TestJoinLimitRandom…`).
- **Ma5 (`coalHandoff` overwrites `req.sent = e.now`, `coalesce.go:585`):** **SURVIVED** (0 fails; Finding 2).
- **Mb1 (`leaseFailed` skips `limitLost`, `lease.go:395`):** **KILLED** (21 fails: `TestJoinLimitEveryFlightExit…/zero-byte-refusal-retried-for-the-flight/*`, `TestJoinLimitRandom…`).
- **Mb2 (`limitLost` reports `NotSignalClient` instead of `ConnectionLost`, `limit.go:135`):** **KILLED** (16 fails: `TestJoinLimitAZeroByteRefusal…`, `TestJoinLimitARetryStorm…`, `TestJoinLimitEveryFlightExit…`, `TestJoinLimitRandom…`).
- **Mb3 (`forward` skips `limitSent` when `req.attempt > 0`, `lease.go:192`):** **KILLED** (9 fails: `TestJoinLimitAZeroByteRefusal…`, `TestJoinLimitEveryFlightExit…`, `TestJoinLimitRandom…`).
- **Mb4a (`Limit.decrease` ignores `MinInterval`, `admission/limit.go:281`):** **KILLED** (15 fails: `TestJoinLimitARetryStorm…`, `TestJoinLimitRandom…`, `TestLimitAgreesWithTheReferenceModelAndHoldsEveryClaim`).
- **Mb4b (`Limit.decrease` uses `<=` instead of `<` at `MinInterval` equality, `admission/limit.go:281`):** **KILLED** (7 fails: `TestLimitEqualityCases/second-decrease-exactly-at-the-end-of-the-interval`, `TestLimitAgreesWithTheReferenceModelAndHoldsEveryClaim`).
- **Mc1 (`finish` omits `fairRedispatch`, `engine.go:269`):** **KILLED** (4 fails: `TestJoinLimitAFlightOwnerHeldBack…`, `TestLimitAHeldBackRequestIsLentAtTheEventThatRaisesTheLimit`, `TestFairAHeldBackRequestIsLentAtTheEventThatMakesItEligible`, `TestJoinTheBreakerReCheckRunsWhenAnotherTenantsLeaseIsLostWhileARetryIsHeldBack`).
- **Mc2 (`Fair.releasable` returns `n + 1`, `admission/fair.go:265`):** **KILLED** (187 fails across fairness and join tests).
- **Md1 (`startRequest` runs `coalJoin` before `gates`, `lease.go:36-42`):** **KILLED** (3 fails: `TestJoinGateStandsBeforeTheCoalesceStage…`, `TestJoinGateARetry…`, `TestJoinLimitRandom…`).
- **Md2 (`rerun` runs `gates` again on retry, `retry.go:194`):** **KILLED** (5 fails: `TestJoinGateARetryIsTheSameRequestAndIsNotGatedASecondTime`, `TestCanaryEveryRetryMechanismHasAnEngineTestThatFailsWhenRemoved`, `TestJoinLimitRandom…`).

### Decision (e): All 13 `Engine.Invariants`, `Quiesce`, and `Shutdown` blocks (`internal/proxy/engine.go`)
- **Me01 (`Invariants` without `admissionCheck`):** **KILLED** (`TestJoinInvariantsRunTheAdmissionChecksOnAnEngineWithThePoolCore`).
- **Me02 (`Invariants` without `fairnessCheck`):** **KILLED** (`TestFairEngineInvariantsCatchInFlightThatSkipsHeldTransactions`).
- **Me03 (`Invariants` without `limitAndGateCheck`):** **KILLED** (`TestLimitEngineInvariantsCatchAStatementTheLimitWasNotTold`, `TestGateEngineInvariantsCatchAnArrivalTheStageDidNotCount`).
- **Me04 (`Invariants` without `retryCheck`):** **KILLED** (`TestInvariantsCatchAPendingRetryNoRequestHolds`, `TestInvariantsCatchTheEngineAndThePolicyDisagreeing`, `TestInvariantsCatchABrokenBudget`).
- **Me05 (`Invariants` without `coalCheck`):** **KILLED** (`TestInvariantsCoverFlightsAndWaiters`).
- **Me06 (`Invariants` without `coreAgrees`):** **KILLED** (`TestJoinInvariantsCatchAPoolCoreThatDisagreesWithTheEngine`).
- **Me07 (`Quiesce` without `admissionQuiet`):** **KILLED** (`TestJoinQuiesceWaitsForTheQuietTenantQueueThenPasses`).
- **Me08 (`Quiesce` without `gateQuiet`):** **KILLED** (`TestJoinQuiesceChecksTheGateBooksAndShutdownEmptiesTheGate`).
- **Me09 (`Quiesce` without `coalQuiet`):** **KILLED** (`TestEngineQuiescesWithAnEmptyFlightTableAndNoTimer`, `TestJoinShutdownEmptiesTheFlightTableEvenOfAFlightNoClientHolds`).
- **Me10 (`Quiesce` without `RetryPending` check):** **KILLED** (`TestQuiesceRefusesAPendingRetry`).
- **Me11 (`Shutdown` without `closeAdmission`):** **KILLED** (15 fails, including `TestAdmissionShutdownInTheQuietWindowCancelsTheTimer`, `TestJoinShutdownWithARetryPendingAndFlightsHeldSendsNothingNewToTheDatabase`).
- **Me12 (`Shutdown` without `coalShutdown`):** **KILLED** (`TestJoinShutdownEmptiesTheFlightTableEvenOfAFlightNoClientHolds`).
- **Me13 (`Shutdown` without `gateShutdown`):** **KILLED** (8 fails, including `TestJoinQuiesceChecksTheGateBooksAndShutdownEmptiesTheGate`, `TestLimitAndGateConserveOnEveryExitPath`).

### SQL fail-closed mutations (Review 2 Finding 2 & Decision (d))
- **Delete `400150001ns` flush from `limit-noisy-stall/1/adaptive/metrics.csv`:** **KILLED** by `test/analysis/limit-noisy-stall/limit-in-stall.sql` (`1 violating rows: "limit-noisy-stall/1/adaptive: no two flushes inside the stall (400150001ns to 600000000ns), so the no-rise check did not run"`).
- **Delete `400150001ns` flush from `limit-calm-stall/1/calm/metrics.csv`:** **KILLED** by `test/analysis/limit-calm-stall/limit-in-stall.sql` (`1 violating rows: "limit-calm-stall/1/calm: no two flushes inside the stall (400150001ns to 600000000ns), so the no-rise check did not run"`).
- **Delete `gate-on-coalesce` arm from `limit-rate-gate/1/`:** **KILLED** by `test/analysis/limit-rate-gate/refusals-per-tenant.sql` (`1 violating rows: "seed 1: no gate-on-coalesce run of limit-rate-gate"`).

## Release It! checklist

- **Integration points:** Not applicable to new network I/O (the join adds no sockets or deadlines; `timeouts.statement`, `coalesce.deadline`, and retry deadline clamping remain enforced on every forwarded flight and retry).
- **Blocked threads:** Every composed flight/retry exit path (reply, error, timeout, flight deadline, client gone, handoff, breaker refusal, shutdown) accounts its limit statement and releases/destroys the DB connection; `Engine.Invariants` and `Quiesce` enforce `Outstanding == InFlight == 0` and all 13 subsystem checks.
- **Slow responses:** Flight deadlines (`coalExpireOwner`) and statement deadlines (`statementDeadline`) lower the limit via `CauseTimeout` and clean/close the DB connection; `53M02` rate-gate refusals answer pre-coalesce in bounded O(log `max_tenants`) time; slow-client pauses remain subtracted.
- **Cascading failures:** While the breaker is open or half-open, promoted held flights are refused `53M03` before `enqueue` without dialing or telling the limit, queued retries are refused behind an open breaker, and health rule `limit` reports `degraded` (never `failed`) alongside `database`, `breaker`, `admission`, and `coalescer`.
- **Chain reactions:** Multi-instance 3-proxy testing belongs to chunk 13; on one instance, retries and flight owners held behind a lowered limit stay in their tenant queue where the queue rule sheds rather than growing unboundedly.
- **Dogpile:** Post-stall and post-breaker capacity recovery remains capped by AIMD `+1` per completion (`2 * in_flight >= limit`, counting leases only, never coalesced followers) and the pool dial rate; `Releasable` prevents dialing past the adaptive limit for held retries or promoted flights.
- **Self-denial attacks:** Retry storms from zero-byte refusals cannot lower the limit faster than once per `limit.min_interval` or below `limit.floor`; gate eviction stays bounded at `GateEvictPerOp + 1` per arrival.
- **Force multiplier:** AIMD stays bounded by `floor`, `ceiling`, `max_step`, and `min_interval` under composed flights, handoffs, retries, and breaker transitions (`TestJoinLimitARetryStorm…`, `TestJoinLimitRandom…`).
- **Unbalanced capacities:** All four chunks' capacities are bounded, validated together (`TestJoinLimitGateCoalesceRetryAndFairnessKeysAreValidatedTogether`), and regenerated in `docs/capacity-table.md`.
- **Scaling effects:** Fleet guarantees for N instances are unchanged by the join (documented in `NOTES.md`); Prometheus labels remain bounded across all four components.
- **Users:** Rate gate stands before coalescing so refused requests consume zero coalescer or queue resources; cross-tenant flight handoff behaviour is documented in `docs/capacity-table.md`.
- **Unbounded result sets:** Not applicable to the join (does not add reply buffering; coalescer's `max_reply_bytes` detach path stays intact and still accounts 1 limit outcome in `replyDone`).
- **Compounds:** Composed interactions of limit × coalescer × retry × gate × breaker are covered by deterministic join tests and the 300-sequence randomized engine test; only minor edge case is Finding 1 (unsolicited `ErrorResponse` + zero-byte refusal on a storing flight carrying `req.errored` into attempt 2).

## Observability

- **`Snapshot()` present & unchanged contracts:** All four components' snapshots compose cleanly; `Engine.Quiesce` now additionally enforces `gateAgrees()` (rate-gate refusals == `StageRefuse[StageRate]` == `ErrRowRateGate` replies, allows == `StagePassed[StageRate]`).
- **Generated docs & health:** `scripts/gen-docs.sh --check` passes for `docs/csv-schema.md`, `docs/timeout-budget.md`, `docs/capacity-table.md`, and `docs/fault-matrix.md`. `TestJoinTheLimitHealthRuleRunsBesideEveryOtherChunksRule` confirms all 5 health rules (`database`, `breaker`, `admission`, `limit`, `coalescer`) run once each and only `limit` degrades at the floor.
- **Counters move & conservation:** Verified across `limitBooks()` in every join test, the 300-sequence randomized engine test, and all DuckDB CSV assertions (`limit-noisy-stall`, `limit-calm-stall`, `limit-rate-gate` including `gate-on-coalesce`, `limit-defaults-stall`, all `coalesce-*`, and `retry-*`).
- **Fuzz targets (PLAN 6.6):** `FuzzLimitOps` and `FuzzRateGateOps` do not import `internal/sim` or derive any seed from a hash; `scripts/fuzz-plant.sh` catches all 8 planted bugs.

## What I ran

- `go build ./... && go vet ./... && gofmt -l internal/ test/ && scripts/gen-docs.sh --check` — pass (0 errors, empty gofmt, all generated docs current).
- `go test -count=1 -timeout 10m ./internal/proxy ./internal/admission ./internal/coalesce ./internal/retry ./internal/config ./internal/obs/admsrc` — pass (`proxy` 18.32s, `admission` 11.29s, `coalesce` 1.48s, `retry` 1.09s, `config` 0.46s, `admsrc` 0.46s).
- `go test -count=1 -v -timeout 5m -run '^TestJoinLimitRandom' ./internal/proxy` — pass (300 sequences, all 16 premise counters non-zero).
- `RUN_DIR=/tmp/zgw-c10-limit-gate-review3/runs1 go test -count=1 -timeout 10m -run '^(TestScenarioLimit|TestCanaryLimit|TestScenarioCoalesce|TestScenarioRetry)' ./test/e2e -seed=1` — pass (85.52s).
- `scripts/csv-assert.sh` over `runs1` for `limit-noisy-stall` (3 SQL, 5 runs), `limit-calm-stall` (2 SQL, 1 run), `limit-rate-gate` (1 SQL, 3 runs), `limit-defaults-stall` (1 SQL, 5 runs; 5.7 MB, 5 flushes), all 25 `coalesce-*` scenarios, `retry-no-double-apply` (3 SQL, 3 runs), and `retry-storm` (3 SQL, 3 runs) — 0 failures.
- Extra seeds `-seed=42`, `-seed=198`, `-seed=205` for `TestScenarioLimit{NoisyNeighbourBackendStall,FallsOnTheStallAndRecoversAfterIt,AndTheControlLawDoNotFight,UnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval,RateGateRefusesWith53M02AndNeverWhenOff}` — pass (32.62s, 38.82s, 35.90s); `scripts/csv-assert.sh` across all 4 scenarios over those 3 seeds (42 runs total) — 0 failures.
- In scratch copy (`/tmp/zgw-c10-limit-gate-review3/mut`):
  - `go test -count=1 -timeout 5m ./agent_work/adversarial/c09-fairness/... ./agent_work/adversarial/c10-limit-gate/... ./agent_work/adversarial/c11-coalescer/... ./agent_work/adversarial/c12-retry/...` — pass (9.61s, 29.50s, 6.39s, 0.56s).
  - `agent_work/chunks/c10-limit-gate/gate/extra.sh` (including `scripts/fuzz-plant.sh` over all 8 targets) — pass (`FuzzRateGateOps` found plant in 1s).
  - 5 scratch probes (`StaleErroredOnRetriedFlight`, `RTTAfterHandoffAndPromotion`, `NoStrandOnRaiseWithZeroIdleConns`, `HalfOpenRealCoreBreakerRefusesPromotedFlight`, `GateShutdownPerTenantEquality`) and 30 scratch mutations (`Ma1`–`Ma5`, `Mb1`–`Mb4b`, `Mc1`–`Mc2`, `Md1`–`Md2`, `Me01`–`Me13`, plus 3 SQL fail-closed deletions) — results recorded above.
- `git status --short` in `/root/Software/mini-gateway-work/c10-review` — empty (repository untouched).

NITS CLOSED by the orchestrator (2026-11-28): both findings were closed in the join's one repair round (NOTES.md, "Join repair round"; `db374eb`, `09823ad`). Finding 1: `forward` resets `req.paused` and `req.errored` beside `req.relayed` at the start of every attempt; three engine tests reproduce the fault (a storing flight, an unshared request, a pause in the first attempt) and the randomized engine test reaches the case (114 retries after a stored error over 300 sequences); the orchestrator removed the two lines in a scratch copy and those four tests failed. Finding 2: the case `slow-across-the-handoff` (56 ms after the forward, 15 ms after the handoff, threshold 50 ms) asserts one sample over the threshold; the orchestrator applied the mutation `req.sent = e.now` in `coalHandoff` in a scratch copy and `TestJoinLimitEveryFlightExitEndsItsOneStatementInExactlyOneOutcome` failed. One item the repair's field audit reported and left unchanged, older than the join: a retried request's queue-wait sample (`enq`) includes its first attempt (STATE.md, Other open items).
