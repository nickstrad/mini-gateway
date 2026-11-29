# Chunk 10: Adaptive limit and rate gate (builder notes)

Builder: Opus (`claude-opus-5-5`), 2026-11-28, branch `work/c10-limit-gate`, worktree
`/root/Software/mini-gateway-work/c10`. No helper agents were used. Mutations were applied only in a scratch
copy (`/tmp/zgw-c10/mut`, taken from `git archive HEAD`), never in this tree. Chunks 11 and 12 were
not on the base (`internal/coalesce` and `internal/retry` are absent), so the shipped stack here is
admission queues, the pool core, the fair dispatcher, the adaptive limit and, when configured, the
rate gate.

Repair round 1 (Opus, 2026-11-28, same worktree) answers Neon's review 1 and the one broken attack. Its
record is the section "Repair round" at the end; the claims, limits and sweeps below are updated to match.

The join with chunks 11 and 12 (Opus, 2026-11-28, same worktree, after review 2: NITS) is the section
"Join with chunks 11 and 12" below. It also closes review 2's three findings. Where it changes a number
or a scenario of the sections after it, the join section is current.

There is no SPLIT-REQUEST: every deliverable in the brief is built. Product Go (non-test files, including
the non-test e2e world `test/e2e/c10_limit.go`) adds about 1,800 lines, about 1,460 of them in
`internal/`. Test Go adds about 2,900 lines.

## Join with chunks 11 and 12

Join builder: Opus (`claude-opus-5-5`), 2026-11-28, branch `work/c10-limit-gate`, worktree
`/root/Software/mini-gateway-work/c10`. `git merge --no-ff main` (main at `e9a66a9`: chunk 12 and chunk 11
landed, each with its own join, prose and C4 work) on top of `85aa7ae` (review 2: NITS). One conflict
resolution in merge commit `4bce0a6`, then one product change and the join tests (`ddfd135`, `17e7fd6`),
the scenario changes for review 2 (`1d0eb16`), the documentation fixes (`602a8d6`) and these records. No
helper agents. Mutations ran in scratch copies under `/tmp/zgw-c10-join/mut` (taken from `git archive
HEAD`, deleted after each run), never in this tree.

The four chunks compose in D1's stage order (classify, gate, coalesce, queue, lease, forward, release).
The rate gate is part of `Engine.gates` (draining, breaker, rate), which `startRequest` runs before
`coalJoin`. Only a flight's owner, or an unshared request, enters its tenant queue. Chunk 9's dispatcher
chooses inside the queue stage under the adaptive limit. Chunk 12 re-enters a granted retry at the queue
stage (`rerun` → `enqueue`). It does not go through classify or the gates again. **No defect was found**
in the composed behaviour. **No behaviour of any chunk was dropped or weakened, and no two behaviours
conflict.** One check was strengthened: `Quiesce` now checks the gate's books (below, (e)).

### Conflicts and how each was resolved

| File | Resolution |
| --- | --- |
| `internal/proxy/engine.go` | Imports `admission` and `coalesce`. Fields: chunk 10's `gate` and chunk 11's flight table fields. `Shutdown`: `closeAdmission`, `coalShutdown`, `gateShutdown`. `Quiesce`: every earlier check, the pending-retry check, `admissionQuiet`, `gateQuiet`, `coalQuiet`. `Invariants`: snapshot, lease pairing, queue and wire checks, `admissionCheck`, `fairnessCheck`, `limitAndGateCheck`, `retryCheck`, `coalCheck`, then the pool core's agreement and its own invariants |
| `internal/proxy/lease.go` | `forward`: `limitSent` (the limit is told of every forward, retries included), then chunk 12's `attempted` (first attempts only), then the write, the clamped statement timer and `coalSent`. Error reply: chunk 10's `noteErrorReply` (error reply = not a signal) and chunk 11's `coalSawError` (shared error), both. `leaseFailed` keeps `limitLost` before `statementLost`, which offers the retry |
| `internal/proxy/client.go` | `request` carries chunk 10's `paused` and `errored`, chunk 11's flight fields and chunk 12's `attempt`, `retryOver` and `tenant`. `activeGone`: `limitClientGone` (not a signal), then `retryEnded(gone)` |
| `internal/proxy/config.go` | `WithDefaults` sets the limit threshold default and the coalescer defaults; `Validate` appends `validateLimit`, `coalesceErrors` and the retry config's error |
| `internal/proxy/contracts.go` | Timeout rows: earlier, admission, limit, coalescer, retry. Capacity rows: earlier, `retryCapacityRow`, fairness, limit, coalescer |
| `internal/proxy/fairness.go` | The "Leases in flight across tenants" row keeps chunk 10's "at most N (pool.connections); with the adaptive limit (the binary) it moves between limit.floor and pool.connections" and keys `pool.connections, limit.floor`, and chunk 11's text on followers that ride another tenant's lease and on handoffs |
| `internal/config/validate.go` | `proxyCaps` passes `Coalesce`, `KeyScope`, `Fairness`, `Retry`, `Limit`, `Rate`; `validate` runs `validateRateGate`, `validateCoalesce`, `validateRetry` |
| `internal/config/limit.go` (no textual conflict; a build error) | Both chunks added `File.instances()`: chunk 10's returned `int64(max(n, 1))`, chunk 12's returns `int` (`DefaultFleetInstances`, 1, when unset), the same value. Chunk 12's is kept; chunk 10's callers convert to `int64` |
| `internal/obs/simrun/engine_test.go` | `shortSkipped` lists the coalescer scenarios not run here, the heavy pool scenarios, the retry, fairness and limit scenarios; the baseline jobs of all four chunks run outside `-short` |
| `test/e2e/spec.go`, `simtier.go`, `realtier.go` | `Spec` carries `Limit` and chunk 11's `Coalesce`, `KeyScope`, `Retry`, `Fairness`, `Relay`; `engineConfig` passes all; tier R `GatewayOpts` carries `Limit`, `RateGate`, `Coalesce`, `Retry`; `TierRScenarios` lists `tierr-retry-storm` and `tierr-limit-stall` |
| `docs/capacity-table.md`, `docs/timeout-budget.md` (generated) | Regenerated with `scripts/gen-docs.sh`, never hand-merged; `--check` passes |
| `docs/c4/`, `book/`, `README.md` | Main's side entirely (`git checkout main -- docs/c4 book README.md`) |
| `agent_work/INDEX.md`, `scripts/fuzz-plant.sh`, the obs sources, `tools/lint-rules/*` | Auto-merged with every side's rows |

Directly after the merge commit, before any join change, `go test -count=1 ./internal/...` passed in full
(every package, without `-short`), so no earlier test had to change to build or pass.

### Where the chunks assumed different things, and what holds now

**(a) The limit's signal and shared reads.** Chunk 10 assumed one statement per request. Chunk 11 sends
one statement for a whole flight. Both sides tie the limit to the engine's forwards, so the rule is
structural. `limitSent` sits in `forward`, the only place `InFlight` rises. Each of the three places
`InFlight` falls ends exactly one outcome first: `replyDone` (a sample, or not a signal for an error
reply above the threshold), `statementLost` (preceded by `limitLost` in `leaseFailed`, or `limitTimedOut`
in the core's `statementDeadline`) and `activeGone` (not a signal). Followers are never forwarded, never
leased and never counted. `Queues.InFlight()` counts leases, so followers do not count toward
"2 x in flight >= limit". A handoff moves the request, with its `sent`, `paused` and `errored`, to the
new owner without touching `InFlight`, so the flight still ends in exactly one outcome. Every flight
exit ends its one statement in exactly one outcome:

| Flight exit | The statement's outcome |
| --- | --- |
| shared reply, under or over the threshold | `under` / `over` |
| shared SQL error over the threshold | not a signal (`error-reply`) |
| flight deadline (`coalExpireOwner` → `statementDeadline`) | `timeout` |
| the statement deadline of a flight still live (`coalesce.deadline` 2 x statement) | `timeout` |
| the last waiter leaves and the read is cancelled (`LeftLast` → `activeGone`) | not a signal (`client`) |
| handoff, then reply; handoff twice, then the last leaves | `under`; `client` |
| slow across the handoff (over the threshold from the forward, under it from the handoff) | `over` |
| zero-byte refusal, retried for the whole flight (decision (b)) | `connection`, and the retry is a second statement |
| connection lost after the write | `connection` (no retry: reached) |
| held flight promoted at an open breaker (`refusePromoted`) | none: it is never forwarded, so it is never told to the limit |

A flight deadline is counted as a timeout, as chunk 10 counts every statement deadline. The flight
deadline is the flight's statement deadline, and its default is `timeouts.statement`. It can be
configured shorter than the statement timeout, and then a flight ended by it lowers the limit as a
timeout (stated limit 1 of the join).

Held by `TestJoinLimitOneFlightIsOneStatementAndItsFollowersAreNotInFlight` (both modes, limit 4, one
read with five waiters: 1 statement, 1 lease, outstanding 1; the fast reply is one sample, held by
the in-flight rule, with no increase; strict sends the held flight as the second statement) and
`TestJoinLimitEveryFlightExitEndsItsOneStatementInExactlyOneOutcome` (every row above, in each mode
where the exit exists: exactly one outcome of the named kind at the exit; after the drain, statements
= outcomes). Every join test checks the limit's books (`limitBooks`): statements told = the engine's
forwards = outcomes + outstanding, outstanding = in flight, floor <= limit <= ceiling, and forwards minus
the policy's first attempts <= granted retries.

**(b) The limit's signal and retries. Decision: a zero-byte refusal is a connection-class decrease
cause, and the retried statement is a second statement for the signal accounting.** The plan's words
decide it. Chunk 10: "multiplicative decrease on ... a connection-class error". Chunk 12: a retry
"only for failures the engine marks nothing reached the database". "Nothing reached" is the retry rule's
condition. It is not a statement about the connection. A write the database socket refused is a
connection-class failure whatever happens next: the path to the database broke, which is the
condition the limit backs off from. So `leaseFailed` reports `connection` before `statementLost` offers
the retry, exactly as for any lost lease. The limit counts statements forwarded (chunk 10's
conservation line is about forwards), and the retry is forwarded again, so it is a second statement
with its own outcome. Chunk 12's budget counts it as a retry, not a first attempt. So the limit's
statements = first attempts + retries forwarded. The governor bounds a storm by construction: at most
one decrease per `limit.min_interval`, never below `limit.floor`, and a retry's own loss is one more
connection outcome inside the same governor. Held by
`TestJoinLimitAZeroByteRefusalIsAConnectionDecreaseAndItsRetryASecondStatement` (one connection loss,
one connection decrease, 2 statements, then one sample; books exact with the retry policy on) and
`TestJoinLimitARetryStormMovesTheLimitAtMostOncePerIntervalAndNeverBelowItsFloor` (60 writes, each
refused with zero bytes, and every granted retry refused again, 5 ms apart: with a 100 ms interval at
most `elapsed / interval + 1` connection decreases and losses held by the interval; with 1 ms the
limit reaches its floor 2 and stays there, held at the floor; connection outcomes = refusals in both).

**(c) A lowered limit and waiting work.** A granted retry and a flight's owner wait in their tenant
queue like any request, so the dispatcher's limit holds them. Chunk 9's `Releasable`, which the pool
reads as demand, already counts what the dispatcher would release under `Fair.Limit`. Chunk 10
installs the adaptive limit there inside the same operation. A held retry or owner is therefore no
demand while in flight >= limit. At the event that raises the limit, `fairRedispatch` lends it. Each
ends at its own deadline: the retry at arrival + `timeouts.statement` (chunk 12's clamp, `53M01`, retry
end `shed`), the owner at the flight deadline (`53M01` to every waiter). Held by
`TestJoinLimitARetryHeldBackByALoweredLimitIsNoDemandAndIsLentAtTheRaise` (a held transaction and a write
at limit 2; the write is refused and the connection decrease takes the limit to 1; the retry waits
with releasable 0 and no dial over 100 ms; a fast statement in the held transaction raises the limit to 2
and the retry is forwarded at that event), `TestJoinLimitARetryHeldBackByALoweredLimitEndsAtItsRequestDeadline`
(unanswered 1 ns before, `53M01` at the deadline),
`TestJoinLimitAFlightOwnerHeldBackByALoweredLimitEndsAtItsFlightDeadlineOrIsLentAtTheRaise` (two held
transactions at limit 2, a queued flight with two followers: one queue entry, releasable 0, no dial;
arm 1: three `53M01` at the flight deadline and nothing sent; arm 2: the raise sends the read once and
all three get it) and `TestJoinLimitAHeldFlightPromotedWithTheLimitAtItsFloorWaitsForALeaseAndIsSentOnce`
(floor 2, limit 3, two held transactions and a running read with a held flight behind it; the slow reply
takes the limit to its floor 2. The promoted flight is one queue entry with its follower, no demand and
no dial. A lease end lends it, and it is sent once).

**(d) The rate gate and shared reads.** The gate stands before the coalesce stage (D1), as built in both
chunks: `startRequest` runs `gates` before `coalJoin`. A request refused `53M02` never reaches the flight
table. It is never a follower, never an owner and never a retry. A follower was gated as its own request
before it joined. `rerun` re-enters at `enqueue`, so a retry is the same request and is not gated again.
Held by `TestJoinGateStandsBeforeTheCoalesceStageSoARefusedRequestNeverJoinsAFlight` (both modes, rate
10/s, burst 1, six readers of three tenants on one key: each allowed one enters the coalesce stage once,
each refused one changes neither the waiters nor the coalesce counters; coalesce stage entries = gate
allows; per tenant, gate refusals = the `53M02` replies its clients got; the allowed ones get the
shared row), `TestJoinGateARetryIsTheSameRequestAndIsNotGatedASecondTime` (rate 1/s: a write and a
flight, each refused with zero bytes and retried, leave the gate's arrivals unchanged; a new request
of that tenant at that instant is refused `53M02`), the randomized test below (per tenant, refusals =
`53M02` replies after every operation) and, in tier S, the arm `gate-on-coalesce` of `limit-rate-gate`
(the binary's coalescer behind the gate: `checkGate`, and every allowed request, and only those, entered
the coalesce stage; SQL `refusals-per-tenant.sql` now reads this arm too). That arm's allowed reads seldom
overlap (seed 1: 103 flights, no follower), so followers behind the gate are shown by the engine tests.

**(e) `Engine.Invariants`, `Quiesce`, `Shutdown`.** Every check of all four chunks runs. Each block returns
early only when it fails, so on a passing engine all of them run. **Strengthened:** `gateQuiet` checked
only the gate's own heap and counters (`Gate.Quiesce` = `Gate.Check`), so `Quiesce` without it failed no
test. It now also checks the engine's gate books (`gateAgrees`, shared with `limitAndGateCheck`: total
refusals = `StageRefuse[rate]` = rate-gate replies, gate allows = `StagePassed[rate]`). The pool-core
agreement block of `Invariants` (`coreAgrees`) had no test that failed without it either. The join adds
`TestJoinInvariantsCatchAPoolCoreThatDisagreesWithTheEngine`: an injected `CorePool` lends a connection
behind the engine's back. The health rule `limit` (`degraded` at the floor below the ceiling) runs in
`enginesrc.HealthRules()` beside `database`, `breaker`, `admission` and `coalescer`. Retries add no
rule (chunk 12). Held by `TestJoinTheLimitHealthRuleRunsBesideEveryOtherChunksRule` (each rule present
once; above the floor every rule OK; at the floor only `limit` is degraded and none fails).

Each block removed in turn (scratch copy, `go test ./internal/proxy/`, whole package):

| Mutation | Killed by |
| --- | --- |
| `Invariants` without `admissionCheck` | `TestJoinInvariantsRunTheAdmissionChecksOnAnEngineWithThePoolCore` |
| without `fairnessCheck` | `TestFairEngineInvariantsCatchInFlightThatSkipsHeldTransactions` |
| without `limitAndGateCheck` | `TestGateEngineInvariantsCatchAnArrivalTheStageDidNotCount`, `TestLimitEngineInvariantsCatchAStatementTheLimitWasNotTold` |
| without `retryCheck` | `TestInvariantsCatchABrokenBudget`, `…APendingRetryNoRequestHolds`, `…TheEngineAndThePolicyDisagreeing` |
| without `coalCheck` | `TestInvariantsCoverFlightsAndWaiters` |
| without `coreAgrees` | first SURVIVED; now `TestJoinInvariantsCatchAPoolCoreThatDisagreesWithTheEngine` |
| `Quiesce` without `admissionQuiet` | `TestJoinQuiesceWaitsForTheQuietTenantQueueThenPasses` |
| without `gateQuiet` | `TestJoinQuiesceChecksTheGateBooksAndShutdownEmptiesTheGate` (with the strengthened `gateQuiet`) |
| without `coalQuiet` | `TestEngineQuiescesWithAnEmptyFlightTableAndNoTimer`, `TestJoinShutdownEmptiesTheFlightTableEvenOfAFlightNoClientHolds` |
| without the pending-retry check | `TestQuiesceRefusesAPendingRetry` |
| `Shutdown` without `closeAdmission` | eight tests, among them `TestAdmissionShutdownInTheQuietWindowCancelsTheTimer`, `TestJoinShutdownWithARetryPendingAndFlightsHeldSendsNothingNewToTheDatabase` |
| without `coalShutdown` | `TestJoinShutdownEmptiesTheFlightTableEvenOfAFlightNoClientHolds` |
| without `gateShutdown` | `TestLimitAndGateConserveOnEveryExitPath`, `TestJoinQuiesceChecksTheGateBooksAndShutdownEmptiesTheGate` |

**(f) Defaults, keys, tests that changed.** The binary's default: the adaptive limit on (floor
`min(2, pool.connections)`, ceiling `pool.connections`), the rate gate off, `coalesce.mode auto`,
`join strict`, `key_scope all-tenants`, the fair dispatcher on, `retry.policy off`, the pool core behind
the timeout rule. With every chunk switched on (`retry.policy pre-forward-once`, `coalesce.join relaxed`,
`rate_gate.rate_per_s 50`, `limit.floor 1`, `fairness.default_weight 2`) the engine builds and runs all of
them: `TestJoinTheBinaryDefaultRunsTheAdaptiveLimitNoGateTheCoalescerTheFairDispatcherAndNoRetries`. Keys of
all chunks are validated in one pass and the joined error names each:
`TestJoinLimitGateCoalesceRetryAndFairnessKeysAreValidatedTogether` (`limit.floor`, `limit.max_step`,
`rate_gate.burst`, `coalesce.mode`, `retry.policy`, `fairness.default_weight`, `queue.rule`). A bad
duration (`limit.min_interval "-1s"`) is refused at parse time on its own, before validation, so it is not
in the joined list.

**No test of chunks 6 to 12 had to change because of another chunk**: every package passed unchanged
after the merge. Chunk 10's own scenarios changed for two reasons. Review 2 asked for the changes below,
and chunk 11 made the coalescer part of the binary's defaults:

- **The chunk 10 scenarios and the coalescer.** Every flood read of chunk 10's worlds
  (`SELECT v FROM kv WHERE k = 'kN'`, 64 keys) fits the safe shape, so under the binary's default it is
  shared. B's writes never are.
  - `limit-defaults-stall` claims the binary's defaults, so it now runs them in full. `BinaryDefaults`
    copies `Coalesce`, `KeyScope` and `Retry` from `internal/config` too, so the scenario runs the coalescer
    auto and strict with retries off. A's reads are shared: on seed 1, `long-adaptive` offered 6,000
    reads in 4,237 flights with 1,763 hits, and 552 reads reached the database. B's outcomes are the same
    as before on seed 1: through the 200 ms stall 8, 8 and 1 of 60 were shed (adaptive, static, alone);
    through 50 ms none were. What the scenario proves is unchanged, and it now holds for the real
    defaults.
  - `limit-noisy-stall` (the stall, ablation and control-law arms), `limit-calm-stall` and `limit-rate-gate` state
    `coalesce.mode off` (`LimitSpec.engine`, which already had it off through the zero value). The
    reason, measured in a scratch copy with the coalescer at the default on seed 1: the heavy arms fail
    their own goodput-after-the-stall check (131 and 196 ok in [800, 1000) ms against 445 and 497
    before the stall). With sharing, A's reads ride flights, and one shed or shared error answers every
    follower. The 5,000/s flood is then no longer 5,000 statements a second on the database. Spec suite
    3's noisy neighbour is defined by its database load, so these scenarios run the coalescer off on
    purpose. The calm arm passed with it on (limit 32 → 11 → 32, as off). The gate scenario keeps its
    shape and adds the arm `gate-on-coalesce` for (d).
- Review 2's changes: the sweep cap split (3 seeds for the heavy scenarios), coarser flushes for
  `limit-defaults-stall` and the derived reply grace (below).

### Join tests and the mutations that fail them

`internal/proxy/join_limit_test.go`, `join_limit_ops_test.go`, `internal/config/join_limit_test.go`,
`internal/obs/admsrc/join_health_test.go`. Mutations in a scratch copy, one source edit at a time, the
whole `internal/proxy` package run; the killing tests are listed:

| # | Mutation | Killed by |
| --- | --- | --- |
| Ma1 | a flight's forward told to the limit twice | 11 join tests, among them `TestJoinLimitOneFlight…`, `TestJoinLimitEveryFlightExit…`, the randomized test |
| Ma2 | the flight's waiters counted as leases at the sample | `TestJoinLimitOneFlightIsOneStatementAndItsFollowersAreNotInFlight`, the two (c) flight tests, the randomized test |
| Ma3 | a flight's deadline reported as not a signal instead of a timeout | `TestJoinLimitEveryFlightExit…/flight-deadline`, the randomized test |
| Ma4 | a handoff ends the statement for the limit and starts another | `TestJoinLimitEveryFlightExit…/handoff-*`, the randomized test |
| Mb1 | a zero-byte refusal not told to the limit | 7 tests, among them `TestJoinLimitAZeroByteRefusal…`, the storm test, the randomized test |
| Mb2 | a zero-byte refusal counted as not a signal | `TestJoinLimitAZeroByteRefusal…`, the storm test, `TestJoinLimitEveryFlightExit…`, the two (c) retry tests (the randomized test does not catch it: its books stay balanced) |
| Mb3 | a retry's forward not told to the limit | 6 tests, among them `TestJoinLimitAZeroByteRefusal…`, `TestJoinGateARetry…`, the randomized test |
| Mb4 | no minimum interval between decreases | the storm test, the randomized test |
| Mc1 | no redispatch at the event that raises the limit (`finish` without `fairRedispatch`) | `TestJoinLimitAFlightOwnerHeldBack…`, chunk 10's `TestLimitAHeldBackRequestIsLentAtTheEventThatRaisesTheLimit`, chunk 9's `TestFairAHeldBackRequestIsLentAtTheEventThatMakesItEligible`, chunk 12's `TestJoinTheBreakerReCheckRunsWhenAnotherTenantsLeaseIsLostWhileARetryIsHeldBack` (the retry raise test still passes: there the retry is lent by the dispatch of the event's own completion) |
| Mc2 | `Releasable` one above the limit | 33 tests: chunk 9's held-back demand tests, chunks 11 and 12's join tests, all four (c) tests |
| Md1 | coalesced requests skip the gate | `TestJoinGateStandsBeforeTheCoalesceStage…`, `TestJoinGateARetry…`, `TestJoinQuiesceChecksTheGateBooks…`, the randomized test |
| Md2 | a retry gated again | `TestJoinGateARetryIsTheSameRequestAndIsNotGatedASecondTime`, chunk 12's `TestCanaryEveryRetryMechanismHasAnEngineTestThatFailsWhenRemoved`, the randomized test |
| Me01–Me13 | each block of `Invariants`, `Quiesce`, `Shutdown` removed | table under (e) |
| Ma5 | `coalHandoff` sets `req.sent = e.now` (join repair round) | `TestJoinLimitEveryFlightExit…/slow-across-the-handoff/relaxed` (before the repair round: survived the whole package) |
| Mf1 | `forward` does not clear `req.errored` and `req.paused` (join repair round; the tree before `db374eb`) | the three `TestJoinLimitA…Retry…` tests of `join_limit_repair_test.go`, the randomized test ("a clean reply ended 1 statements as error replies") |

### The randomized engine test

`TestJoinLimitRandomFlightsRetriesGateArrivalsAndBreakerTransitionsKeepTheInvariantsAndTheLimitsBooks`
(`internal/proxy/join_limit_ops_test.go`) extends chunk 11's `opsRig` (`join_repair_ops_test.go`) with
the adaptive limit and the gate. Per sequence the config is drawn from a seeded stream: strict joins
(relaxed in a quarter), `coalesce.deadline` statement / 2, = or 2 x, the retry policy
`pre-forward-once`, the pool core (3 connections, breaker after 3 failures) with a custom breaker seam,
the fair dispatcher, the adaptive limit (floor 1 or 2, max step 1 to 8, minimum interval 1, 10 or
100 ms, threshold 50 ms) and the gate (5 to 44/s, burst 1 to 3) over three tenants. The operations are
chunk 11's (a client sends one of two shared reads; a waiting client leaves and a new one logs in;
zero-byte write refusals with the close at once or later; lost connections; replies; server replies to
startup, resets and checks; dials open or fail; time steps of 1 to 150 ms with a timer; the custom
breaker opens or closes; cancels complete), plus an SQL error reply, a slow reply (51 to 150 ms
after the threshold) and a burst of up to three gate arrivals at one instant. `Engine.Invariants` runs
after every event, and chunk 11's oracles still hold: a promotion at an open breaker is refused, and no
retried reply arrives at or past the client's arrival + `timeouts.statement`. After every operation
the test checks the agreement of engine, admission and pool, and the limit's books. Statements told
must equal forwards, outcomes plus outstanding, and in flight. The limit must stay inside floor and
ceiling. A decrease must come at most once per operation and never inside the minimum interval after the
previous one. Per tenant, gate refusals must equal the `53M02` replies. Each sequence ends with chunk 11's
drain and `Quiesce`; then nothing is outstanding and statements = outcomes. The test fails if any of
these never happened over the run: retries granted, flights expired, promotions, promotions refused
at an open breaker, pool breaker flushes, handoffs, decreases of each cause (latency, timeout,
connection), increases, decreases held at the floor and by the interval, error replies, statements
ended by their client, gate refusals and allows, and (join repair round) retries granted after an
error the flight stored. That operation sends an `ErrorResponse` without `ReadyForQuery`, then a
zero-byte refusal and the close, on one read on the database. After every reply operation (plain or
slow) the test checks that the clean reply ended no statement as an error reply.

It runs **300 sequences of 160 operations in the gate's unit stage (no `-short`)**, 40 under `-short`.
One run took 9 s and reached (after the join repair round added its operation, which changes the
draws): 311 retries granted, 856 flights expired, 358 promotions, 63 refused at an open breaker, 90
flushes, 153 handoffs; decreases 235 latency, 80 timeout, 275 connection; 294 increases; 502 held at the
floor, 71 by the interval; 33 error replies, 75 client ends; 2,070 gate refusals and 5,984 allows; 114
retries granted after an error the flight stored. **What it found: nothing on the joined tree.** It fails under mutations Ma1 to Ma4, Mb1 to
Mb1, Mb3, Mb4, Md1 and Md2 above, not under Mb2, Mc1 or Mc2, which keep the books balanced and are caught by the deterministic tests.

### Review 2's three findings

- **Finding 1 (gate time) — fixed** (`1d0eb16`). `limitSweepSeeds` stays 10 for the light scenarios
  (calm, rate gate, the section 14 re-runs). The heavy 5,000/s scenarios (noisy neighbour with its
  static arm, the control-law arm, the binary defaults) use `limitHeavySeeds` = 3. `limit-defaults-stall`
  flushes once per `LimitDuration + LimitSettle` (2.2 s) and has no `FlushAt`, because its SQL reads only
  the final flush. Seed 1 now writes 5 flushes and 5.7 MB per seed for its five arms, against 36 flushes
  and 36 MB. **The calm arm moved to its own scenario, `limit-calm-stall`** (`StallSpec` names it,
  `LimitScenarios` lists it). This is a consequence of the split. Every SQL file fails closed per seed,
  and requires each arm it reads for every seed of its scenario. With the calm arm at 10 seeds and the
  heavy arms at 3, seeds 4 to 10 of `limit-noisy-stall` would have had a calm run and no heavy run. The
  first 5-seed sweep after the split showed it: `quiet-against-alone.sql`, `decreases-and-reversals.sql`
  and `limit-in-stall.sql` reported "seed 4: no adaptive run" and the like, the fail-closed rule firing as
  built, and the gate's CSV stage would have failed the same way. `fall-and-recovery.sql` moved with
  the arm (`test/analysis/limit-calm-stall/`). `limit-in-stall.sql` now exists in both directories: the
  noisy one reads `adaptive` and `adaptive-control-law`, the calm one reads `calm`. The arm, its seed
  and its checks are unchanged. The gate's sweep and CSV stage times after the join: see "Results"
  (against 2,639 s and 2,521 s).
- **Finding 2 — fixed** (`1d0eb16`). `limit-in-stall.sql` fails closed: an adaptive run (`adaptive`,
  `adaptive-control-law`; `calm` in `limit-calm-stall`) with no pair of flushes inside the stall is a
  violation. The reply
  grace is derived from the simulated network: `LimitReplyGrace` = `proxysim.NetOptions().Down.Latency`
  `Base + Jitter` = 150 us (it was a fixed 1 ms). The in-stall flush is at
  `LimitStallFlush()` = stall start + grace + 1 ns (400.150001 ms). The 1 ns puts the flush after
  every reply that can arrive at exactly the bound, whatever the order of events at one instant. The Go
  check (`watchLimit`, rises strictly after stall start + grace) and the SQL window
  (`prev_t >= 400150001`) agree. The reviewer's mutation now fails the SQL: with the 400.150001 ms flush
  deleted from seed 1's `adaptive` run, the result is "limit-noisy-stall/1/adaptive: no two flushes inside
  the stall (400150001ns to 600000000ns), so the no-rise check did not run". Seed 198
  and seeds 1 to 30: see "Results".
- **Finding 3 — fixed** (`602a8d6`). NOTES.md now states the eviction as at most 4 paid-off states per
  arrival plus at most one more for a newcomer at the cap, and the latency as 100 us base plus up to
  50 us jitter. `docs/knowledge/adaptive-limit.md` and the header of `quiet-shed-by-queue-rule.sql` now
  name the two harness overrides of `limit-defaults-stall`.

### Stated limits added by the join

1. A flight ended by its flight deadline is a `timeout` for the limit. With `coalesce.deadline` set
   below `limit.threshold`, a flight's read that is not slow by the threshold can still lower the
   limit when its flight deadline ends it. By default the flight deadline is `timeouts.statement`,
   above the threshold.
2. A zero-byte refusal lowers the limit (at most once per interval) even though the retry policy will
   resend the statement. A burst of doomed idle connections (chunk 12's storm) therefore moves the limit
   down one step per `limit.min_interval` while it lasts.
3. A flight counts as one lease and one statement whatever its number of waiters. With many followers
   the limit sees less load than the clients send, which is chunk 11's purpose. It also means the
   in-flight rule for increases sees only leases.
4. The tier S noisy-neighbour stall scenarios run the coalescer off on purpose (above). The
   binary's defaults are exercised by `limit-defaults-stall`.

### Results

All on vm-1, 2026-11-28, with other sessions sharing the 4 cores (load average 3 to 10).

| Check | Result |
| --- | --- |
| `gofmt -l`, `go build ./... && go vet ./...` | pass, nothing listed |
| Directly after the merge commit `4bce0a6`, `go test -count=1 ./internal/...` | every package passes, without `-short` |
| `go test -count=1 -timeout 60m ./internal/... ./scripts/ ./cmd/...` at `d57ed12` | all pass (`internal/proxy` 52 s, `internal/obs/simrun` 561 s, `scripts` 100 s). After the calm split (`6c598cf`), `internal/obs/simrun` again: pass (326 s) |
| `go test -count=1 -timeout 120m ./test/...` at `d57ed12` | all pass (`test/e2e` 954 s) |
| `./agent_work/adversarial/c09-fairness/...`, `.../c10-limit-gate/...`, `.../c11-coalescer/...`, `.../c12-retry/...` | all four pass unchanged (19 s, 87 s, 8 s, 1 s); no file under `agent_work/adversarial/` edited, no tracked log rewritten |
| `scripts/gen-docs.sh --check` | pass (all generators current) |
| Gate extras `agent_work/chunks/{c09-fairness,c10-limit-gate,c11-coalescer,c12-retry}/gate/extra.sh` | c09 pass (37 s), c11 pass (99 s), c12 pass (26 s). c10 failed once: `FuzzRateGateOps` found the planted heap bug through the sweep claim ("after a sweep 2 states, 1 tenants carry debt") and `scripts/fuzz-plant.sh` accepted only the model or order messages. The pattern now takes that symptom of the same plant (`e7ab0c1`). Then c10 passed (34 s, the join tests included) |
| Finding 2: seed 198 and seeds 1 to 30 of `TestScenarioLimitNoisyNeighbourBackendStall`, `TestScenarioLimitFallsOnTheStallAndRecoversAfterIt`, `TestScenarioLimitAndTheControlLawDoNotFight` (one compiled binary, `-seed=N` per process, two at a time), each seed's `limit-noisy-stall` runs through its four SQL files | **31 of 31 pass in Go and SQL** (at `1d0eb16`, before the calm split, so all four files ran over one directory). Go 31 to 61 s per seed (1,335 s summed), SQL 71 to 96 s per seed (2,240 s summed) |
| 5-seed sweep: `DST_SEEDS=5 RUN_DIR=<dir> MG_C11_FULL_SWEEP=1 go test -run '^(TestScenarioCoalesce\|TestScenarioRetry\|TestScenarioRetryStormTwoTenantsOfUnequalWeight\|TestScenarioFairNoisyNeighbour\|TestScenarioFairNoisyNeighbourAblation\|TestScenarioFairManyTenants\|TestScenarioFairHeldTransactions\|TestScenarioFairResultsEqualDirect\|TestScenarioLimit.*)$' ./test/e2e/` | Go pass (515 s). `scripts/csv-assert.sh` per scenario: 0 failures in every coalescer, fairness and retry scenario and in `limit-rate-gate` and `limit-defaults-stall`. `limit-noisy-stall` failed closed ("seed 4: no adaptive run", ...): the seed split left calm-only seeds there, which led to the calm split (`6c598cf`, finding 1 above) |
| The limit part again after the split: `DST_SEEDS=5 go test -run '^TestScenarioLimit' ./test/e2e/` (91 s), plus seeds 4 and 5 of the three heavy tests by `-seed=N`. `DST_SEEDS` gives the pinned seeds 1 to 3 first, so the heavy cap of 3 never reaches 4 and 5 that way. Then the SQL per scenario | pass. `limit-noisy-stall` (3 SQL), `limit-calm-stall` (2), `limit-rate-gate` (1), `limit-defaults-stall` (1), each over seeds 1 to 5: 0 failures |
| `GATE_ONLY=G0,G1,G2,G3 scripts/gate.sh c10-limit-gate` | **overall pass** at `b0a5be6`, clean tree (`counts_for_landing` false by `GATE_ONLY`), 898 s: G0 all (tools, gofmt, build, vet, tools-vet, tools-test, tidy), G1 detlint (32 package patterns), importlint, boundlint, paniccheck, G2 comments (baseline `e9a66a9`, main), G3 unit (788 s, every package including the adversarial ones), G3 counted, G3 race (89 s, 8 package patterns). The evidence logs the run rewrote under `agent_work/adversarial/lease-lab-port/` were restored with `git checkout`; `gate/result.json` and the gate logs removed |
| The gate's sweep and CSV stages after the join (`scripts/sweep.sh` at `SWEEP_SEEDS=200`, then `scripts/csv-assert.sh` over its runs, as G4 and G7 run them) | **Sweep: 1,528 s**, 10,364 seed runs, 0 failures (against **2,639 s** at `9e99129`); inside it `test/e2e` took 1,508 s. Chunk 10's tests in it: defaults 78 s (was 633 s), noisy neighbour 70 s (was 395 s), rate gate 75 s (now three arms), control law 38 s, calm 34 s, the re-runs 23, 23 and 5 s. **CSV: 3,737 s** over 5,773 run directories and 128 scenarios with SQL (against **2,521 s** over 5,460 and 97 before the join). The rise is the scenarios chunks 11 and 12 brought (the coalescer's runs alone are 3.2 GB of the 6.2 GB). Chunk 10's own SQL over its sweep runs took 138 s for 333 MB: `limit-noisy-stall` 62 s (15 runs, 97 MB), `limit-calm-stall` 41 s (10 runs), `limit-rate-gate` 29 s (30 runs), `limit-defaults-stall` 6 s (15 runs, 18 MB). Review 2 measured about 800 MB for chunk 10's runs. The CSV run reported 17 failures, every one "scenario tierr-... has SQL files but no run": the tier R scenarios, whose runs G6 writes and this run did not make. Every simulator scenario's SQL passed. Load average 2 to 5 |

Size of the join after the merge commit: product Go +51 / -10 lines (`gateAgrees` in `internal/proxy/limit.go`;
the derived grace, the flush interval, the coalescer setting, the gate arm and the calm scenario in
`test/e2e/c10_limit.go`, test plumbing in a non-test file), tests +1,127 / -6 lines.

No scenario's required behaviour is pinned to a seed. The new arm `gate-on-coalesce` checks only
what holds by construction: the gate refuses before the coalesce stage, and the per-tenant equality
holds. The join tests in `internal/proxy` are deterministic.

Commands:

```
go test -count=1 -run 'TestJoinLimit|TestJoinGate|TestJoinQuiesceChecksTheGateBooks|TestJoinInvariantsCatchAPoolCore' ./internal/proxy/
go test -count=1 -short -run 'TestJoinLimitRandom' -v ./internal/proxy/      # 40 sequences
go test -count=1 -run '^TestJoin' ./internal/config ./internal/obs/admsrc
go test -count=1 -run 'TestScenarioLimitRateGate' -v ./test/e2e -seed=1      # includes gate-on-coalesce
```


### Join repair round

Review 3 (Neon, NITS: two minor findings; the merge, decisions (a) to (f), the randomized test and
the closure of review 2 found in order). One repair round, Opus (`claude-opus-5-5`), 2026-11-28, same
branch and worktree. Commits: `db374eb` (the reset, its regression tests and the randomized test's new
operation), `09823ad` (the handoff case), and the NOTES commit after them. Mutations ran in a scratch
copy, `/tmp/zgw-c10-join-repair/src` (the tracked files of this tree), never in this tree.

| Finding | Reproduced | Outcome |
| --- | --- | --- |
| 1 MINOR: `req.errored` and `req.paused` survive a granted retry | yes, as engine tests that failed before the fix: a storing flight (strict and relaxed) stores a non-fatal `ErrorResponse`, its write is refused with zero bytes, the retry is granted (product policy `pre-forward-once`), attempt 2 replies cleanly at threshold + 10 ms: "0 over, 0 under, 1 error replies, 0 latency decreases". The same for an unshared write that relays the error, and for an unshared write whose first attempt paused 200 ms for a slow client ("0 over, 1 under": the stale pause was subtracted from attempt 2's 60 ms) | **fixed** in `db374eb`: `forward` clears `req.paused` and `req.errored` beside `req.sent`, `req.start` and `req.relayed`. Regression tests (`internal/proxy/join_limit_repair_test.go`): `TestJoinLimitAnErrorSeenByAStoringFlightBeforeARefusalDoesNotMarkItsRetry`, `TestJoinLimitAnErrorRelayedBeforeARefusalDoesNotMarkTheRetryOfAnUnsharedRequest`, `TestJoinLimitAPauseInTheFirstAttemptIsNotSubtractedFromItsRetry`; each asserts `SamplesOver == 1`, no error reply and one latency decrease. Randomized test: new operation, premise and check (below) |
| 2 MINOR: no test fails if `coalHandoff` resets `req.sent` | yes: mutation Ma5 survived the package | **fixed** in `09823ad`: case `slow-across-the-handoff` of `TestJoinLimitEveryFlightExitEndsItsOneStatementInExactlyOneOutcome` (relaxed). Forward at t, follower at t + 1 ms, handoff at t + 41 ms, reply at t + 56 ms: 56 ms from the forward is over the 50 ms threshold, 15 ms from the handoff is under it; it asserts `SamplesOver == 1` (one outcome). With Ma5 in the scratch copy: "the flight's one statement: 1 sent, 1 outcomes, 0 of the named one: ... SamplesUnder:1", the only failure in the package (`-short`) |

**Why `forward` and not `rerun`.** `forward` is the one place every attempt starts: a first attempt, a
retry (`rerun` → `enqueue` → `lend` → `forward`, also when a held-back retry is lent at a later raise),
and a flight promoted in strict mode. Both fields accrue only while the attempt is lent, which is after
`forward`, so clearing them there loses nothing of the current attempt. The other per-attempt fields
of the limit (`sent`, `start`, `relayed`) were already set there, so all of them now sit together.
`rerun` runs only on the retry path, and any later path that reaches `forward` without it would carry
the state again. `rerun`'s own `req.relayed = 0` is now redundant; it was left alone (fix only the two
findings).

**Reachability.** With the product retry policy only the storing flight reaches the stale state: an
error relayed to the client and a pause (which needs bytes written to the client) both mean
`req.relayed > 0`, so `reachedFor` says `Yes` and `pre-forward-once` refuses the retry. The unshared and
paused tests therefore install chunk 12's test-only `retrytest.Everything` policy through
`Seams.Retry`. They pin the reset as a property of `forward` for any policy, not a reachable product
defect.

**The randomized engine test.** The case is reachable there, so it is now one of its operations
(`opErrorThenRefuse`, weight 1 in both profiles: an `ErrorResponse` with no `ReadyForQuery`, then a
zero-byte refusal and the close, on one read on the database) and one of its premises ("retries granted
after an error the flight stored": 114 over 300 sequences). After every reply operation it checks that
the clean reply ended no statement as an error reply. With the reset removed it fails ("a clean reply
ended 1 statements as error replies"). The new operation changes the draws; the counts in "The
randomized engine test" above are from the new run.

**Every field of `request`, after a retry and after a handoff** (`grep -n 'req\.<field>'` over
`internal/proxy/*.go`, non-test):

| Field | Added by | After a granted retry | After a handoff | Verdict |
| --- | --- | --- | --- | --- |
| `id`, `msg`, `unit`, `inTx` | chunk 6 | kept: the same request | kept | right |
| `enq` | chunk 6; reset by chunk 11's strict promotion | kept: set at creation and at a strict promotion, never at `rerun` | kept | **not a limit field, not changed.** It feeds only the queue-wait histogram (`lease.go`, the queued path; the direct path records 0) and the test-only plant `PlantLimitFeedsQueueWait`. A retry that waits in the queue records its wait from the request's arrival, so the sample includes attempt 1. This predates the join and is outside the two findings; listed for the orchestrator |
| `arrived` | chunk 12 | kept: the request deadline counts from arrival | kept; a strict-mode successor copies it (`coalLeave`) | right |
| `sent`, `start`, `relayed` | chunk 6 | reset in `forward` (`relayed` also in `rerun`) | kept: the same attempt on the same lease; `sent` now held by `slow-across-the-handoff` | right |
| `paused`, `errored` | chunk 10 | **reset in `forward` (this round)**; before, kept | kept: the same attempt; a pause still open on the lease is added to the new owner at resume | right after the fix |
| `fl`, `store` | chunk 11 | kept: the flight continues for its waiters | kept | right |
| `stored`, `sawErr` | chunk 11 | reset by `coalRetried` (in `statementLost`, before `rerun`) when `fl != 0`. With `fl == 0`, `store` is false, so nothing is stored and `coalSawError` cannot set `sawErr`. A detached flight keeps `fl` with `relayed > 0`, which the product policy never retries; under the seam policy `coalRetried` still clears it because `fl != 0` | kept | right |
| `attempt`, `retryOver` | chunk 12 | kept: they count across attempts | kept | right |
| `tenant` | chunk 12 (join of 9 and 11) | kept | kept: the lease stays charged to the tenant whose queue it left | right |

A retry always runs on another `dbConn` (the refused one is closed), so the connection's per-attempt
state (`got`, `paused`, `pausedAt`, `queued`) starts fresh with it.

**Results** (vm-1, 2026-11-28; log `/tmp/zgw-c10-join-repair/test.log` during the round):

| Check | Result |
| --- | --- |
| `go build ./... && go vet ./...`, `gofmt -l .` | pass, nothing listed |
| `go test -count=1 -timeout 15m ./internal/proxy ./internal/admission ./internal/coalesce ./internal/retry ./agent_work/adversarial/c10-limit-gate/...` (background, output to a file) | all pass: `proxy` 24 s, `admission` 15 s, `coalesce` 1 s, `retry` 1 s, adversarial `c10-limit-gate` 28 s; no file under `agent_work/adversarial/` changed |
| The fix removed (scratch copy, `-short` package run, and the randomized test without `-short`) | the three regression tests fail; the randomized test fails |
| Ma5 (scratch copy, `-short` package run) | `slow-across-the-handoff/relaxed` fails, nothing else |

**Deviation.** The brief's generic finish asks for `go test ./...` and `scripts/gate.sh c10-limit-gate`;
its join-repair paragraph says not to run the whole repository's tests or the gate (other agents share
the machine; the orchestrator runs the landing gate). The specific instruction was followed: only the
five packages above ran. `docs/c4`, `book` and `README.md` were not touched.

Commands:

```
go test -count=1 -run 'TestJoinLimitAnError|TestJoinLimitAPause|TestJoinLimitEveryFlightExit' -v ./internal/proxy/
go test -count=1 -run '^TestJoinLimitRandom' -v ./internal/proxy/      # 300 sequences, premises logged
```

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
| `test/e2e/c10_limit.go`, `c10_limit_test.go`, `c10_rerun_test.go`, `c10_tierr_test.go` | `RunLimit` (the spec-suite-3 world), the stall, control-law, ablation, calm (fall and recovery), binary-defaults and gate scenarios, the canaries, the section 14 re-runs, tier R stall and headline 3 |
| `test/analysis/limit-noisy-stall/`, `limit-rate-gate/`, `limit-defaults-stall/`, `tierr-limit-stall/` | SQL assertions |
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
   it is exact. Eviction is lazy: at most 4 paid-off states per arrival from the heap root (`GateEvictPerOp`), plus at most one
   more for a newcomer at the cap (`evictOne`), so the work per arrival is bounded. `Close` at shutdown drops everything. No timer is kept, so item 11 holds. At the cap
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
   because the queue rule acts and not the limit (now measured: scenario `limit-defaults-stall`, claim 22).
   Under this flood the limit oscillates (about 150 decreases in 1.2 s), so the stall hardly moves it. The
   fall and the recovery are therefore proven in a second arm of the same scenario, **`calm`**: A sends
   400/s (below the database's 666/s), the threshold is 60 ms (above the post-stall backlog's round trips
   of up to about 50 ms, below 100 ms), everything else as above. Before the stall no sample is over the
   threshold and the limit rests at its ceiling, 32. Only the stall's own samples (200 ms and more) are
   over it, so they alone lower the limit; it then returns to 32 by one per completion.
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
| 6 | Recovery. (a) After a low period in which `pool.idle_timeout` closed connections (limit 1, ceiling 4, dial rate 10/s), the limit is back at 4 before four leases are in flight again, and four leases are in flight between 200 ms and 400 ms after load returns (three dials at 10/s). (b) In the stall scenario's arm `calm` (decision 9): before the stall no sample is over the threshold, there is no decrease and the limit rests at its ceiling 32; it does not rise during the stall; the stall lowers it to at most three quarters of its pre-stall minimum (measured: 11 of 32, 8 latency decreases, every seed swept); it returns to 32 after its minimum within 200 completions and over at least one (measured: 24); A's goodput in [800, 1000) ms is at least 80% of [200, 400) ms. A limit that ignores samples at or over 100 ms fails this in Go and in SQL. In tier R the limit is back at its ceiling 8 after the lock is released. (c) After a breaker open, half-open trial and close the limit restarts where it is (decision 8), did not move while the breaker was open, and rises by exactly one per completion back to its ceiling | (a) `TestLimitRecoversAfterIdleTimeoutClosedConnectionsInALowPeriod`; (b) `checkFallAndRecovery` in `TestScenarioLimitFallsOnTheStallAndRecoversAfterIt`, SQL `fall-and-recovery.sql`; tier R `TestTierRLimitNoisyNeighbourBackendStall`; (c) `TestLimitRestartsWhereItIsAfterABreakerOpenAndCloseAndRisesOnePerCompletion` (limit 1 after four lost statements, breaker open with the limit unchanged, trial closes it, 3 completions take it 1 to 4); conservation through the flush: `TestLimitAndGateConserveOnEveryExitPath/breaker-flush`. Stated limit 6 |
| 7 | Spec suite 3, tier S, **for the shape of decision 9 only** (queue.interval 300 ms, threshold 6 ms, interval 5 ms, dial rate 200/s; not the binary's defaults, see claim 22 and stated limit 12): B's outcomes equal B alone under the same stall and seed (all ok), B's median <= 4x alone, B's p99 <= alone + 15 ms, A takes > 95% of the sheds, the limit is exercised (decreases by latency, increases) and does not rise during the stall after its first millisecond (`LimitReplyGrace`: a reply already on the wire when the stall began may still raise it, as on seed 198). The limit's fall and recovery is claim 6(b) (arm `calm`) | `TestScenarioLimitNoisyNeighbourBackendStall` (seed 1: B p50 9.6 ms, p99 206.6 ms; alone 3.5 ms, 204.5 ms); SQL `quiet-against-alone.sql`, `limit-in-stall.sql`, `decreases-and-reversals.sql` |
| 8 | Spec suite 3, tier R, as ratios between arms run back to back, **with queue.interval 500 ms, limit.threshold 50 ms and limit.min_interval 20 ms** (not the defaults): B > 99% ok and B's p99 <= 2x its p99 alone under the same 200 ms lock; the limit decreased by latency; after the lock is released it is back at its ceiling (8), with at least as many increases as it fell | `TestTierRLimitNoisyNeighbourBackendStall` (repair run, 2026-11-28, load about 5: 60 of 60 ok, p99 212.0 ms against 218.9 ms alone; 1 latency decrease, lowest 7, final 8, 1 increase); SQL `tierr-limit-stall/limit.sql` |
| 9 | No fight: with either queue rule, under the heavy flood that does move the limit (about 150 decreases and 140 increases per run), direction changes <= 2 x decreases + 1 <= 483 over the scenario; given the same completions, the limit is the same whether or not the queue sheds | `TestScenarioLimitAndTheControlLawDoNotFight` and `TestScenarioLimitNoisyNeighbourBackendStall` (`checkLimitBehaviour`, which requires decreases and increases); SQL `decreases-and-reversals.sql` (both arms); `TestLimitIsTheSameWhetherOrNotTheQueueSheds` (400 completions, 1,600 pushes shed beside them) |
| 10 | The ablation fails: with a static limit, B's median is about 7.5x alone and its p99 is alone + 23 ms | `TestScenarioLimitNoisyNeighbourBackendStall` (the static arm, against the same seed's alone run; this replaces `TestScenarioLimitStaticAblationFailsTheQuietBound`, so alone runs once per seed); SQL `quiet-against-alone.sql` (the static arm's p50 must be above 4x alone, and a seed without its static arm fails) |
| 11 | GCRA: over any window W a tenant is allowed at most floor(W / emission) + burst <= rate x W + burst; a quiet hour banks no more than the burst; the reference model agrees at every arrival | `TestGateAgreesWithTheReferenceModelAtEveryArrival` (window bound checked after every arrival), `TestGateWindowBoundHoldsForDenseArrivals`, `TestGateBurstAfterAQuietHourIsStillTheBurst`, `TestGateArrivalExactlyAtItsTheoreticalArrivalTime`; `FuzzRateGateOps`; plant `GatePlantNoBurstBound` caught |
| 12 | Off means off: with no rate configured no `Gate` exists, nothing is refused and no state is kept | `TestGateOffNeverRefusesAndKeepsNoState`, `TestTheBinaryLimitIsAdaptiveAndItsGateIsOffByDefault`; the gate-off arm of `TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff` (zero 53M02, and it fails the gate's product check); SQL `refusals-per-tenant.sql` |
| 13 | `53M02` is pre-forward: a refused request is never queued, never coalesced (since the join: the gate stands before the coalesce stage, and a retry is not gated again) and never reaches the database; the connection stays usable; refusals per tenant equal the replies | `TestGateRefusesWith53M02BeforeTheQueueAndTheConnectionStaysUsable` (pushes unchanged, no write to the database, the next query after 100 ms is forwarded); `checkGate`; SQL `refusals-per-tenant.sql`; join: `TestJoinGateStandsBeforeTheCoalesceStageSoARefusedRequestNeverJoinsAFlight`, `TestJoinGateARetryIsTheSameRequestAndIsNotGatedASecondTime`, arm `gate-on-coalesce` |
| 14 | Gate state is bounded (narrowed in the repair round): a state exists for a tenant with debt; each arrival evicts at most 4 paid-off states (`GateEvictPerOp`), so n states whose debt is paid are gone after at most ceil(n/4) later arrivals, or at `Sweep` or `Close`; state is never more than the cap `rate_gate.max_tenants`, at which newcomers are refused while every state carries debt; one tenant cannot evict another's debt | `TestGateExpiredStatesAreGoneAfterAtMostACeilingOfAQuarterOfThemArrivals` (n = 1 to 64: after k arrivals exactly max(0, n - 4k) remain), `TestGateQuietTenantStateIsRemovedAndRecreatedWithNoExtraCredit`, `TestGateCapRefusesNewcomersWhileEveryStateCarriesDebt` (with `GatePlantEvictDebt` the attack works), `TestGateTenantCannotEvictAnothersDebtToGainCredit`, `TestGateBoundedWorkPerArrival` |
| 15 | Fleet: the rate is divided by N, validation names the key, a remainder is reported | `TestRateGateFleetRateIsDividedByTheInstances` |
| 16 | Saturation: no instant or duration wraps near the largest instant | `TestLimitSaturatesNearTheLargestInstant` (decrease at `MaxInt64-1` and `MaxInt64` inside the interval held; time at floor to `MaxInt64`), `TestGateSaturatesNearTheLargestInstant`, the models' `to-end` operations |
| 17 | The join decisions hold: one waiting place; table (a) plus the gate exit; after `Shutdown` conservation holds and `Quiesce` passes; no timer of this chunk | `TestLimitAndGateConserveOnEveryExitPath` (rule shed, cancel while queued, gone while queued, breaker flush, a lease ended by its client, gate refusals; each subtest first asserts that its named exit occurred, e.g. `breaker-flush` requires `BreakerFlushed > 0`, a `breaker` shed and no `rule` shed; then `Shutdown`, `Invariants`, `Quiesce`, zero gate states); every earlier engine and join test passes with both on where they build an admission queue |
| 18 | `Engine.Invariants` covers the limit and the gate, and a test fails if that block is removed | `TestLimitEngineInvariantsCatchAStatementTheLimitWasNotTold`, `TestLimitEngineInvariantsCatchALimitSetBehindTheAdaptiveState`, `TestGateEngineInvariantsCatchAnArrivalTheStageDidNotCount` (mutation M8) |
| 19 | Replay and flush: every scenario replays bit-identically per seed, and the flushed files agree with the snapshots | `runLimit` (two runs, equal digests, byte-identical files, `Flush.Check`); `runFairTwice` and `runAdmTwice` in the re-runs |
| 21 | Time at floor is complete: `limit_time_at_floor` counts every nanosecond the limit spends at its floor below its ceiling, including quiet periods, outages with the breaker open, `Sweep`, `Close` and `Shutdown`, not only the time up to the last statement event. `Queues.advance` accounts the limit before any state changes, and the engine accounts it at every event | `TestLimitTimeAtFloorAdvancesWithTheQueuesWithoutStatements` (core: `Sweep`, `Push`, `Close` at 10 s give 10 s - 2 ms), `TestLimitTimeAtFloorCountsQuietTimeAndShutdownWithNoStatements` (engine: 5 s of timer events, then `Shutdown` 3 s later); both failed before the fix |
| 22 | Under the binary's default configuration (`internal/config` with no section set: `pool.connections` 4, dial rate 10/s, `queue.interval` 100 ms, `queue.target` 5 ms, `limit.threshold` 100 ms, `limit.min_interval` 100 ms; only `pool.idle_timeout` is cut to 5 s, which acts after the run, and `limits.max_startup` is raised from 128 to the main scenario's 512, which acts only at connect) and the stall scenario's flood and database: through a 50 ms stall (shorter than `queue.interval`) B completes all 60 requests and none is shed, with the flood and alone; through the 200 ms stall the queue rule sheds B (53M01) in every arm, adaptive, static and alone (seed 1: 8, 8 and 1 of 60). Under the defaults neither stall moves the limit by more than one step | `TestScenarioLimitUnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval` (it also asserts that the binary's `queue.interval` is 100 ms, between the two stalls); SQL `limit-defaults-stall/quiet-shed-by-queue-rule.sql` |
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
  database begin after 600 ms. No completion of a stalled statement arrives inside (400, 600) ms. Replies of
  statements that finished just before 400 ms can still arrive up to the network's one-way latency (at most
  150 us) later, so the check starts at 401 ms.
- **Calm arm (claim 6b).** A at 400/s uses 60% of the database (2 slots of 3 ms), so before the stall the
  round trip is 3 to about 9 ms, far under the 60 ms threshold: no sample is over it and the limit stays at
  its ceiling. During the stall about 80 A requests pile up behind 32 leases; the leased ones complete from
  603 ms with round trips of 200 ms and more, the only samples over the threshold, and one decrease per 5 ms
  takes the limit to 11. The backlog lent after that sees at most about 30 statements ahead in the database
  (about 50 ms), under the threshold, so the limit rises by one per completion while in flight is at least
  half of it, back to 32 within about 25 completions.
- **Binary defaults (claim 22).** With `queue.interval` 100 ms a request that waits through a 200 ms stall
  is past its allowed wait and the queue rule sheds it; a request that waits through a 50 ms stall is not.
- **Gate scenario.** A has 8 clients at 400/s against a rate of 100/s and burst 4, giving
  `allowed <= 100 x 1 s + 4` plus at most 20 in flight beyond the run's end. B runs at 20/s, below the rate, with
  gaps of at least 50 ms against a 10 ms emission interval, so it is never refused.

## Canaries and ablations (test-only; `internal/config` never sets them)

| Switch | Mechanism | Must fail | Test |
| --- | --- | --- | --- |
| `LimitPlantNoFloor` | floor | the property test (`claim bounds`) | `TestLimitPlantsAreCaughtByTheModelAndTheClaims/floor` |
| `LimitPlantNoCeiling` | ceiling | the same (`claim bounds`) | `.../ceiling` |
| `LimitPlantNoInterval` | minimum interval | the same (`claim governor`); the stall scenario (283 decreases above T/interval + 1 = 241) | `.../interval`, `TestCanaryLimitPlantsFailTheStallScenario` |
| `LimitPlantNoMaxStep` | maximum step | the property test (`claim governor: decrease of N above the max step`) | `.../max-step` |
| `LimitPlantNoInFlightRule` | the in-flight condition on increase | the property test (`claim governor: increase with N in flight`) | `.../in-flight` |
| `LimitPlantAccountAfter` | time passes before the event | the model (time at floor); found by `FuzzLimitOps` | `.../account-after`, `TestShrunkLimitAccountAfterReplays`, `scripts/fuzz-plant.sh` |
| `proxy.PlantLimitFeedsQueueWait` | the signal's source | the engine test and the stall scenario (B's median 26.5 ms against 3.5 ms alone) | `TestCanaryLimitFedQueueWaitIsCaughtByItsSignalSource`, `TestCanaryLimitPlantsFailTheStallScenario` (plant `queue-wait`; it replaces `TestCanaryLimitFedQueueWaitFailsTheStallScenario` so both scenario canaries share one alone run) |
| `proxy.PlantLimitCountsPause` | the slow-client pause | the engine test | `TestLimitASlowReadingClientDoesNotLowerTheLimit/planted-counts-the-pause` |
| `proxy.PlantLimitSkipsSent` | statement accounting | `Engine.Invariants` | `TestLimitEngineInvariantsCatchAStatementTheLimitWasNotTold` |
| `GatePlantNoBurstBound` | the GCRA burst bound | the reference model | `TestGatePlantsAreCaughtByTheReferenceModel/burst` |
| `GatePlantEvictDebt` | debt cannot be evicted | the reference model; the cap test | `.../evict-debt`, `TestGateCapRefusesNewcomersWhileEveryStateCarriesDebt` |
| `GatePlantNoHeapFix` | eviction order | the reference model; found by `FuzzRateGateOps` | `.../heap-fix`, `TestShrunkGateHeapFixReplays`, `scripts/fuzz-plant.sh` |
| arm `static` | the adaptive limit | B's bound | `TestScenarioLimitNoisyNeighbourBackendStall` (static arm), `quiet-against-alone.sql` |
| mutation: latency decreases skipped for samples at or over 100 ms (scratch, not a switch) | the limit's reaction to the stall | the calm arm's fall | `TestScenarioLimitFallsOnTheStallAndRecoversAfterIt` and `fall-and-recovery.sql` fail ("latency decreases 0, lowest 32 against pre-stall minimum 32"); before the repair it survived every scenario and SQL file |
| arm `gate-off` | the gate | zero 53M02, and it fails `checkGate` | `TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff`, `refusals-per-tenant.sql` |
| arm `fifo` (tier R, in process; the unused tier S `LimitArmFIFOStatic` was removed) | the full stack | the FIFO arm's quiet p99 is >= 2x the full stack's | `TestTierRHeadline3QuietP99FIFOAgainstTheFullStack` |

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

**Repair round: the real 200-seed sweep, seeds 1 to 200, every tier S scenario of this chunk.**

| What | How | Result |
| --- | --- | --- |
| Every test matching `^TestScenarioLimit` (noisy neighbour with its static ablation, calm fall and recovery, control law, rate gate, binary defaults, the three section 14 re-runs), at commit `0b49e63` | one compiled test binary, each seed in its own process with `-seed=N` (so `limitSweepSeeds` does not cap it) and `GOMEMLIMIT=1GiB`, two seeds at a time; every arm runs twice per seed (replay law, byte-identical files) | **199 of 200 seeds pass.** Seed 198 failed the heavy arms' "the limit rose during the stall" check, see below; re-run with the fix |
| SQL over every seed's runs | `scripts/csv-assert.sh` for `limit-noisy-stall`, `limit-rate-gate` and `limit-defaults-stall`, in ten batches of 20 seeds (each batch's run directories, 1.6 GB, deleted once its SQL passed) | **0 failures in every batch except batch 9 (seeds 181 to 200)**, where `quiet-against-alone.sql` reported seed 198's missing static run: the Go test had stopped before it, so the fail-closed rule of finding 4 fired as intended |
| Seed 198 and spot checks after the fix | seeds 198, 199, 200, 1, 2, 3, 4 at the fixed commit, the same binary procedure, then the same SQL | at `ed2652e`: **7 of 7 pass** (30 to 38 s per seed, host quiet); SQL over their runs: 0 failures in all three scenarios |
| Time | 2026-11-28 12:40 to 16:19 UTC, host load 3 to 17 (other agents) | Go 10,416 s wall over the ten batches (20,451 s summed over seed processes, 51 to 323 s per seed); SQL 2,713 s; total 3 h 39 min |

**Seed 198.** In the adaptive and control-law arms the limit rose at 400.11 ms, 0.11 ms after the stall began.
The sample was the reply of a statement that had finished in the database just before 400 ms and was still on
the simulated network (one-way latency 100 us base plus up to 50 us jitter, so 100 to 150 us). So the behaviour is right (a fast sample raised the limit)
and the check was too strict: its window started at the stall's first instant. The window now starts 1 ms
after the stall begins (`LimitReplyGrace`), in Go (`watchLimit`) and in SQL (`limit-in-stall.sql`, with a flush
added at 401 ms for it). The new window is a subset of the old, so seeds 1 to 197, which passed the old check,
pass the new one. That this was found only now is because the build's sweep stopped at seed 15.

The build round's partial sweep (seeds 1 to 15 at 2.5 to 3 minutes per seed under load 10 to 31, and the OOM
kills at 2.4 to 4.9 GB per process) is superseded. Trimming the idle drain (34 flushes instead of 114, about
6 MB per run instead of 26 MB) is what made the full sweep affordable.

## Measured gate times

Measured on vm-1, 2026-11-28, load average 9 to 31:

- `go test -race ./internal/admission`: 120 s (it was 2:07 wall time). The full gate's G3 race stage for all 6 race packages took 184 s, then 82 s on the re-run.
- `go test -short ./internal/admission ./internal/proxy ./internal/config ./internal/obs/admsrc`: 10 s. Every heavy scenario skips under `-short`.
- `go test ./internal/admission` without `-short`: about 45 s. The plant and property tests account for most of it.
- Tier S scenarios, seeds 1 to 3 (`go test -run 'TestScenarioLimit|TestCanaryLimit'`, the tests in parallel): 572 s wall time (668 s user). Per run: stall about 6 s unloaded and 10 to 15 s loaded; gate scenario about 5 s.
- Section 14 re-runs (`TestScenarioLimitReRun*`): 64 s.
- Tier R (`TestTierRLimit*`, `TestTierRHeadline3*`): 59 s.
- Added to the gate: G3 unit about +2.5 min for the scenarios (they run in parallel with other packages); G4 sweep about +10 min (3 seeds); G6 about +1 min; G7 about +5 min for the new SQL over 21 runs.

**Repair round** (vm-1, 2026-11-28, load 3 to 17):

- Tier S, seeds 1 to 3 of every limit scenario and canary (`go test -run 'TestScenarioLimit|TestCanaryLimit'`, before the defaults scenario was added): 87 s wall (147 s user), against 572 s in the build round. One seed of every `^TestScenarioLimit` test in its own process: 30 to 38 s on a quiet host, 51 to 323 s under load.
- Per run: the heavy stall arms about 4 s, alone 0.5 s, calm 1.3 s, a defaults arm about 3 s; about 6 MB and 34 flushes each (35 for the stall arms, which flush at 401 ms too).
- The gate, full run at `9e99129`: **G4 sweep 2,639 s** (build round 1,631 s with `limitSweepSeeds` 3; now 10, and two new scenarios, calm and binary defaults); inside it `test/e2e` took 2,603 s, its longest tests being chunk 6's `TestScenario` (686 s), this chunk's defaults scenario (633 s), chunk 9's results-equal-direct (398 s) and this chunk's noisy neighbour (395 s). That is +1,008 s, a little over the 15 minutes the orchestrator allowed; most of it is the defaults scenario (63 s per seed, two runs of five arms). Lowering `limitSweepSeeds` to 7 would take about 190 s off it. **G7 csv 2,521 s** (build round 2,193 s; 5,460 run directories, 97 scenarios with SQL). G3 unit 783 s, G3 race 189 s, G5 fuzz 481 s, G6 tier R 384 s.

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
| gate state, one per tenant with debt (TAT > now) | lazy eviction once paid (at most 4 per arrival, plus at most one more for a newcomer at the cap), `Sweep`, `Close` at shutdown; the cap `rate_gate.max_tenants` | `admission.gate_states` (+ `gate_states_peak`) |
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

- The 200-seed sweep ran in full in the repair round (see "Sweeps"); the build round had covered 15 seeds.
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
- The fall-and-recovery claim is proven in the arm `calm`, not under the heavy flood of claim 7: under that
  flood the limit's own oscillation (low of 3) hides the stall, so the heavy arms no longer claim it.
- `limit-defaults-stall` cuts `pool.idle_timeout` from the binary's 3 minutes to 5 s. Nothing idles that long
  during the 1.2 s run, so the outcomes are the same (checked on seed 1: identical B and limit results); it
  only shortens the drain after the run from 199 s to 6.7 s of virtual time. It also raises `limits.max_startup`
  from 128 to 512: the scenario connects 204 clients at t = 0, and at 128 a B client was refused 53300 at
  connect on some seeds (seeds 4, 6, 8, 9, 11, 14 of the first sweep attempt), which says nothing about the stall.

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
   arrival, so n paid states need up to ceil(n/4) arrivals), at the cap, at `Sweep` or at `Close`, so
   `gate_states` can include paid states between arrivals. It is never more than `rate_gate.max_tenants`.
8. At the cap the gate refuses new tenants (`53M02`, reason `cap`) while every state carries debt. This is
   fail-closed for tenants never seen before, and it means a flood of distinct tenant names can lock new
   tenants out for up to `burst / rate` seconds.
9. A TAT saturated at the largest instant is treated as infinite debt: near the end of time a tenant may be
   refused more than its rate would require. It is never allowed more.
10. One rate and one burst for all tenants. There are no per-tenant overrides.
11. The adaptive limit adapts only on the pool core or the fixed set with admission queues; with
    `Admission.Rule == 0` it is refused at load.
12. **The shipped defaults do not protect a quiet tenant through a stall longer than `queue.interval`.** With
    the binary's `queue.interval` of 100 ms, a request that waits out a 200 ms stall in the proxy is shed
    (53M01) by the queue rule in every arm, with or without the adaptive limit, and even with no flood
    (claim 22). What the defaults do protect against is a slowdown shorter than the queue interval: through a
    50 ms stall B lost none of its 60 requests, flood or no flood. To protect quiet traffic through a stall of
    length S, configure `queue.interval` above S, and tune `limit.threshold` and `limit.min_interval` to the
    workload's own round trips and the stall (the tier S scenario uses 300 ms, 6 ms and 5 ms; tier R uses
    500 ms, 50 ms and 20 ms). Under the defaults a 50 ms or 200 ms stall moves the limit by at most one step,
    because the 100 ms threshold and interval are coarse against 3 ms statements.
13. The limit's fall on a stall shows only when the normal round trips stay under the threshold. Under a flood
    that keeps the database saturated (claim 7's shape) the limit oscillates on the flood itself, and a stall
    adds little to that.
14. **A workload whose statements are all slower than `limit.threshold` holds the limit at its floor for as
    long as it runs.** Every completion that is not an error reply is then a latency sample over the threshold (an error reply
    over the threshold is no signal either way), so the limit falls by at most one decrease per
    `limit.min_interval` to `limit.floor`. It never gets the sample at or under the threshold that an
    increase needs, so it stays at the floor while such statements run and through any idle time after them. It
    rises only once statements finish at or under the threshold again with `2 x in flight >= limit`. Under the shipped
    defaults (threshold `min(100ms, timeouts.statement / 2)`, floor `min(2, pool.connections)`), any workload of
    statements over 100 ms on a pool of more than 2 connections runs at 2 leases, and the queue rule sheds
    the backlog (53M01) instead of letting it wait. It does not apply when `pool.connections <= 2` (the floor
    equals the ceiling). Avoid it by setting `limit.threshold` above the workload's normal statement time (it
    must stay below `timeouts.statement`). Shown in tier S by
    `TestScenarioLimitSlowStatementsHoldTheLimitAtItsFloorUnlessTheThresholdIsAboveThem` and
    `TestScenarioLimitSlowStatementsUnderTheShippedDefaultsShedAndTheLimitRecovers` (gate repair, 2026-11-29).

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
go test -count=1 -run 'TestScenarioLimit|TestCanaryLimit' ./test/e2e            # tier S, seeds 1-10 (limitSweepSeeds)
RUN_DIR=/tmp/r go test -count=1 -run '^TestScenarioLimit' ./test/e2e
scripts/csv-assert.sh /tmp/r/limit-noisy-stall test/analysis/limit-noisy-stall/*.sql
scripts/csv-assert.sh /tmp/r/limit-rate-gate test/analysis/limit-rate-gate/*.sql
scripts/csv-assert.sh /tmp/r/limit-defaults-stall test/analysis/limit-defaults-stall/*.sql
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

**Repair round, full gate** (`scripts/gate.sh c10-limit-gate`, build stage), on the clean committed tree at
`9e99129`, 2026-11-28, 16:26 to 18:19 UTC: **overall fail**, red in two checks, neither a defect of this chunk:

| Check | Result |
| --- | --- |
| G0, G1, G2 | all pass |
| G3 unit | **fail**: the only failing test is `agent_work/adversarial/c10-limit-gate` `TestAdv_14_LazyEvictionFourArrivalPromise`, the retained broken attack on claim 14's old wording (see "Narrowed claims" 1). Every other package passes, `test/e2e` in 616 s |
| G3 counted, G3 race | pass (189 s) |
| G4 markers, G4 sweep | pass (2,639 s; 10,045 seed runs, 0 failures) |
| G5 fuzz | pass (481 s, 21 targets) |
| G6 tier R | **fail**: 48 passed, 1 failed. Chunk 9's `TestTierRFairNoisyNeighbour`, a wall-clock ratio: the quiet tenant was 100 of 100 ok, but its p99 was 94.6 ms against 35.7 ms alone (bound 2x). Run alone afterwards three times at the same commit it passed three times (p99 47.9 / 35.1, 48.3 / 40.2, 60.0 / 48.4 ms). That test runs `pool.connections` 2, where the limit's floor equals its ceiling, so the adaptive limit cannot move there; this round changed only the limit's time-at-floor accounting in the engine. This chunk's tier R tests passed in the same run (limit 7 then back to 8; headline 3 at 7.0x and 2.5x) |
| G7 csv | pass (2,521 s) |
| G8, G9, G10 | pass |

`result.json` was not committed. The tracked log files that tests rewrote under `agent_work/adversarial/` were
restored with `git checkout`.

The build round's gate history (G3 red on `TestAdv_6_OldIdleCheckRefusal`, fixed in `736213c`; G6 red once on the
mgctl test) is in git at `d837acb`.

## Narrowed claims

For the orchestrator to accept or refuse. In each case the behaviour is unchanged and the earlier wording was too
broad.

1. **Claim 14 (gate eviction deadline).** Was: "a state ... is evicted at most 4 arrivals after its debt is paid".
   Now: each arrival evicts at most four paid-off states (`GateEvictPerOp`), so n states whose debt is paid are
   gone after at most ceil(n/4) later arrivals (or at `Sweep`, `Close`, or for a newcomer at the cap); state is
   still bounded by `rate_gate.max_tenants`. Held by
   `TestGateExpiredStatesAreGoneAfterAtMostACeilingOfAQuarterOfThemArrivals`, which shows the bound is exact:
   after k arrivals exactly max(0, n - 4k) of n paid states remain. The adversary's
   `TestAdv_14_LazyEvictionFourArrivalPromise` asserts the old wording (40 paid states gone after 4 arrivals),
   which no claim now makes; it stays failing by design and was not edited.
2. **Claims 7 and 8 (B protected through a 200 ms stall).** They hold only for the scenario configurations
   named in them (queue.interval 300 ms in tier S, 500 ms in tier R, with a threshold and interval tuned to the
   workload). Under the binary's defaults B is shed through a 200 ms stall in every arm (claim 22, stated
   limit 12). The defaults were not changed (orchestrator decision 5e).
3. **Claim 6(b) (the limit falls on the stall and recovers).** No longer claimed for the heavy flood of claim 7,
   where the flood's own oscillation hides the stall (seed 1 before the repair: pre-stall low 3, stall minimum 3,
   "recovered" at the same event, 0 completions). It is claimed and proven for the arm `calm`.

## Repair round

Review 1 (Neon, FAIL: 6 major, 2 minor) and adversarial results (59 held, 1 broken). Commits on
`work/c10-limit-gate`, oldest first: `f7d5cbd`, `428e9f3`, `0547a54`, `9945d77`, `488c53f`, `0b49e63`, `ed2652e`,
and the NOTES commit after them.

| Finding | Reproduced | Outcome |
| --- | --- | --- |
| 1 MAJOR: no e2e test fails if the limit ignores the stall | yes: seed 1 heavy arm trace `PreMin 3, FallMin 3, FellAt = MinAt = RecoveredAt = 600.4 ms, RecoverAfter 0` | **fixed** in `9945d77`: arm `calm` with `checkFallAndRecovery` (`TestScenarioLimitFallsOnTheStallAndRecoversAfterIt`) and SQL `fall-and-recovery.sql`; the reviewer's mutation (decreases skipped at or over 100 ms) now fails both (Go: "the stall did not lower the limit ... FallMin 32"; SQL: "latency decreases 0, lowest 32 against pre-stall minimum 32"); tier R asserts the limit back at 8 after the lock; the no-fight claim stays on the heavy flood (about 150 decreases per run) |
| 2 MAJOR: breaker-flush subtest never flushes; claim 6(c) untested | yes: with the old 200 ms ticks the new premise fails ("the exit breaker-flush did not occur") | **fixed** in `f7d5cbd`: a premise per subtest of `TestLimitAndGateConserveOnEveryExitPath` (5 ms ticks make `breaker-flush` flush); `TestLimitRestartsWhereItIsAfterABreakerOpenAndCloseAndRisesOnePerCompletion` for 6(c) |
| 3 MAJOR: time at floor not accounted without a statement event | yes: both new tests failed with time at floor 0 | **fixed** in `f7d5cbd`: `Queues.advance` calls `LimitAccount` first, `Engine.begin` accounts at every event; `TestLimitTimeAtFloorAdvancesWithTheQueuesWithoutStatements`, `TestLimitTimeAtFloorCountsQuietTimeAndShutdownWithNoStatements` (claim 21) |
| 4 MAJOR: `quiet-against-alone.sql` passes without the static arm | yes (by reading; `ps.p50 IS NOT NULL AND ...`) | **fixed** in `9945d77`: `ps.p50 IS NULL` is a violation; every SQL file of the chunk now lists, per seed, each arm it reads and fails when one is missing. Shown by deleting each arm in turn from seed 1's runs: every file that reads the arm fails (static, alone, adaptive, adaptive-control-law, calm; gate-on for `refusals-per-tenant.sql`, which before passed without it; long-static for the new defaults file) |
| 5 MAJOR: shipped defaults shed B through a 200 ms stall | yes: measured, B shed 8, 8 and 1 of 60 in the adaptive, static and alone arms | **narrowed**, defaults unchanged (decision 5e): claims 7, 8 and 22, stated limit 12, `docs/knowledge/adaptive-limit.md`; new scenario `limit-defaults-stall` asserts both halves (50 ms stall: B whole; 200 ms: shed in every arm) in Go and SQL, in `9945d77` |
| 6 MAJOR: 15 of 200 seeds; idle-time bloat | yes: 114 flushes and 22.45 s virtual time per run at `IdleTimeout` 20 s | **fixed** in `9945d77`: `pool.idle_timeout` 5 s and settle 1 s give bit-identical results (B, A and limit snapshots and trace compared on seed 1) with 34 flushes; the static ablation and the scenario canaries share one alone run; `limitSweepSeeds` 3 -> 10. Seeds 1 to 3 of every limit scenario: 572 s wall before (loaded host), 87 s now. 200-seed sweep: see "Sweeps" |
| 7 MINOR: default threshold rule not in the timeout document | yes | **fixed** in `428e9f3`: `limitThresholdDefault` is the one source, `limitThresholdDefaultRule` puts "when omitted it defaults to min(100ms, timeouts.statement / 2)" in the generated row; held in `TestLimitThresholdDefaultNestsBelowAShortStatementDeadline` |
| 8 MINOR: dead arm and factual slips | yes | **fixed**: `LimitArmFIFOStatic` removed (`9945d77`); `adaptive-limit.md` now says `Shutdown` calls `Gate.Close()` and 7.5x, not 9x; `extra.sh` names only the interval plant (`488c53f`). (e), `limitConfig()` overriding `Limit.Threshold` for Go callers: declined, it is the decided single source (open point 6) and is documented |
| Found by the 200-seed sweep: seed 198, the limit rose at 400.11 ms in the heavy arms | yes, replayed alone | **fixed (the check)** in `ed2652e`: a reply already on the wire when the stall began; the no-rise window now starts 1 ms in, Go and SQL; seeds 198 to 200 and 1 to 4 re-run green |
| Attack `TestAdv_14_LazyEvictionFourArrivalPromise` (BROKEN) | yes: 24 old states left after 4 arrivals | **narrowed**: claim 14 (see "Narrowed claims" 1); the attack asserts the old wording and is left failing |

## Gate repair (2026-11-29)

Brief: `/root/briefs/zgateway-p2-c10-gate-repair.md`. Landing gate stage G6 failed on
`TestTierRCoalesceHotKey` (chunk 11), arm `off`.

### Diagnosis (step 1)

Reproduced alone on a quiet machine (load about 0.7), with only `TestTierRCoalesceHotKey` running:
`off: client 0: [closed:eof]` after 69.4 s. Today's reply was `closed:eof` and not the gate's `53M01`
because of a harness detail: `RealClient.write` resets the connection deadline to `realOpTimeout`
(60 s) and so overrides `c11Burst`'s 2-minute deadline. A client still queued at 60 s therefore hits
its own read deadline at the same moment the gateway's 60 s queue rule would shed it. Either way, the
request did not finish inside 60 s.

The `off` arm's final flush (seq 314, run 62.6 s; reread from the full tier R baseline: same shape,
62.3 s, 58.1 s at floor, 254 completions):

| Metric | Value |
| --- | --- |
| `limit_ceiling` / `limit_floor` / `limit_threshold` / `limit_min_interval` | 20 / 2 / 100 ms / 100 ms (binary defaults; the test set no `limit` key) |
| limit over time | 20 until 3.0 s (the burst starts after about 2.7 s of dialling), 18 at 3.2 s, 12 at 3.6 s, 8 at 4.0 s, 2 by 6.0 s, then 2 until the end |
| `limit_decreases` | 13, all `latency`; `limit_decrease_steps` 18; `limit_increases` 0 |
| `limit_signals` | 259 `over`, 0 `under` (every completed 500 ms read was over the threshold) |
| `limit_held` | `floor` 228, `interval` 18 |
| `limit_time_at_floor` | 57.58 s of a 62.6 s run |
| sheds | `shed{reason=rule}` 739 (185/184/185/185 per tenant); `requests_completed` 259; 2 in flight at shutdown |

The orchestrator's reading is right: the binary always runs the adaptive limit, a 500 ms read is over
the 100 ms default threshold, so every completion is a decrease sample and none an increase sample;
the limit falls to its floor of 2 within about 3 s of the first replies and stays there. At 2 leases,
500 ms each, 4 reads/s finish: about 30 reads before the floor plus 4 x 57.6 s = 259, and the other
739 waited 60 s and were shed by the queue rule (`timeout` rule, interval 60 s). No product fault:
the limit never had a sample that should have raised it, the queue was not starved (2 leases busy the
whole time), and the coalescer-off path reported the right samples (1 statement each, 259 `over` for
259 completions). The fault is in the join: chunk 11's tier R tests were never run against chunk 10's
always-on limit. Product defaults and behaviour are unchanged (orchestrator decision).

### What changed (step 2)

- `test/e2e/c11_tierr_test.go`: `c11Gateway` sets `limit.threshold` to `c11LimitAbove` = 2500 ms. That is
  above the slowest statement any of its tests runs (`c11long`, `pg_sleep(2)`) and below
  `timeouts.statement`. Reason: these gateways are slow by design (0.5 s and 2 s reads) to measure the
  coalescer, not the limit. With the threshold above them the limit never moves in any chunk 11 test (table
  below), so the `off` arm again measures 1,000 reads at 20 connections. After the fix: hot-key off
  1,000 reads, p50 13.9 s, p99 26.2 s, limit 20 throughout, 0 decreases.
- `test/e2e/c10_slow_test.go` (tier S, deterministic, replay law, `Quiesce`):
  - `TestScenarioLimitSlowStatementsHoldTheLimitAtItsFloorUnlessTheThresholdIsAboveThem`: 40 clients x 2 reads
    of `pg_sleep(0.5)` on 20 connections, queue wait and queue interval 60 s, seeds 1 to 3. Default threshold
    (100 ms): 80 of 80 samples over, 0 under, 0 increases, 13 latency decreases, limit at the floor (2) at
    15 s and at the end, and at the floor for the whole second half of the 30 s run (also after the work ended);
    makespan 11.3 to 11.7 s. Threshold 1 s: 0 samples over, 0 decreases, lowest 20, makespan 2.38 s (bound 2.5 s,
    and at least 4x faster than the floor arm). 0.7 s per seed pair. Runs in `-short`.
  - `TestScenarioLimitSlowStatementsUnderTheShippedDefaultsShedAndTheLimitRecovers`: `BinaryDefaults()` (pool
    of 4, floor 2, threshold 100 ms, queue interval 100 ms, coalescer auto) with `pool.idle_timeout` 5 s.
    8 clients x 8 distinct `pg_sleep(0.5xxx)` reads (distinct, so the coalescer does not merge them), then
    from 8 s 12 clients x 100 distinct `SELECT n`. At 8 s the limit is at its floor (10 to 12 samples over,
    0 under, 0 increases); every one of the 1,264 requests gets an answer (data or 53M01, nothing else, no
    hang); every shed is `ReasonRule` (126 to 253); at the end the limit is back at its ceiling of 4
    (2 increases). Seeds 1 to 3, about 6 s per seed pair; skipped in `-short` like the other heavy limit
    scenarios.
  - No product change, so there is no "fails before the fix" for these; they pin current behaviour.
- `docs/knowledge/adaptive-limit.md`: the limit, in two sentences (facts list of "The limit").
- Stated limit 14 above.

#### Earlier chunks' tests with slow statements (tier R baseline before the fix, `scripts/tier-r.sh`, today)

Read from every scenario's final flush. "Can move" is `floor < ceiling`: with `pool.connections <= 2`
the floor is the ceiling and the limit cannot move at all.

| Test (chunk) | Pool | Slow statements | Lowest / ceiling, decreases | Reaches floor | Changes what it proves |
| --- | --- | --- | --- | --- | --- |
| `TestTierRCoalesceHotKey` off (11) | 20 | 1,000 x 0.5 s | 2 / 20, 13 latency, 58.1 s at floor | **yes** | **yes, failed**; fixed (threshold 2.5 s): 20 / 20, 0 |
| `TestTierRCoalesceHotKey` strict, relaxed (11) | 20 | 1-2 x 0.5 s | 18 / 20, 1 | no | no (1-2 reads, hits); now 20 / 20, 0 |
| `TestTierRCoalesceCancel99` (11) | 20 | 1 x 2 s | 18 / 20, 1 | no | no; now 20 / 20, 0 |
| `TestTierRCoalesceAllCancel` (11) | 20 | 2 s, cancelled (not a signal) | 20 / 20, 0 | no | no |
| `TestTierRCoalesceReadYourWrite` (11) | 20 | 0.5 s reads | 16 and 18 / 20, 1-2 | no | no; now 20 / 20, 0 |
| `TestTierRCoalesceHeadlineZipf` (11) | 20 | 10 ms reads, 0 over | 20 / 20, 0 | no | no; headline p50/p99 unchanged (off 108-117 ms / 310-378 ms) |
| `TestTierRCoalesceResultsEqualDirect` (11) | 3 | none over | 3 / 3, 0 | no | no |
| `TestTierRPoolHeadlineDatabaseConnectionsDirectAgainstProxy` (7) | 16 | 500 x 50 ms, 5 over | 14 / 16, 1, back to 16 | no | no: it measures backends opened (16), and all 500 succeed |
| `TestTierRPoolReconnectionStormWithClientTLS` (7) | 16 | none | 16 / 16, 0 | no | no |
| `TestTierRPoolCancelReachesTheRightStatementOnly` (7) | 2 | 1.5 s and 10 s | cannot move | no | no |
| `TestTierRRetryStorm` (12) | 4 | backend kills, 7 and 4 over | 3 / 4, connection 3/6 + latency 2/1, back to 4 | no | no: no double apply, budget bounds and goodput after the errors are unaffected |
| `TestTierRAdmissionOverloadWithPgSleep` (8) | 2 | 20 ms, 0 over | cannot move | no | no |
| `TestTierRFairNoisyNeighbour` (9) | 2 | 5 and 20 ms, 0 over | cannot move | no | no |
| `TestTierRClientVanishes`, `DatabaseKilled`, `SlowReader`, `QueueFull`, `SilentDatabase` (5, 6) | 1-2 | 0.5 to 5 s | cannot move | no | no |
| `TestTierRFragmentationChangesNothing` (5) | 3 | 1 over | 2 / 3, 1, back to 3 | yes, once, briefly | no: results compared, not timing |
| chunk 6a (`tierr-mgctl`, run targets) | 2 | none over | cannot move | no | no |
| chunk 10's own tier R tests | 8 and 2 | 5 and 10 ms; threshold set to 50 ms | as designed | no | n/a |

Tier S: the scenarios of chunks 5 to 9, 11 and 12 build `proxy.Config` with the zero `LimitConfig`, so their
limit is static and the slow statements in them (`pool-cancel`'s `pg_sleep(2)` and `pg_sleep(1)`, chunk 7's
`pg_sleep(0.3)` scenario, chunk 11's coalesced reads) never touch an adaptive limit. The section 14
re-runs that do run it (`c10_rerun_test.go`) were read with a throwaway probe (seed 1, deleted): noisy
neighbour ceiling 2 = floor, 268 samples all under; admission head-to-head ceiling 1 at every load; limit
results ceiling 3, 156 under, 0 over, lowest 3. None reaches the floor; nothing changes.

### Headline 3 (step 3)

`TestTierRHeadline3QuietP99FIFOAgainstTheFullStack` has two checks that wall-clock load can break:

1. `fifo.p99() >= 2 x full.p99()`. With 60 samples, `p99()` takes index `(60*99+99)/100-1 = 59`, the single
   slowest sample, so one scheduler or GC stall of half the FIFO arm's p99 in the full-stack arm fails it. The
   two arms also run one after the other, so load that changes between them moves the ratio too.
2. `full.quietOK == 60`: a quiet request waiting more than the queue interval (500 ms) is shed, and on a
   saturated host that can happen.

Tried and reverted: 300 quiet steps per arm, so the p99 is a real percentile and not the maximum. On this
host (load about 6.6) it gave 2.0x (timeout rule) and 3.0x (control law), against 9.7x and 4.5x with 60 steps
in the baseline run an hour earlier. The longer run lowers the FIFO arm's p99 (240 to 254 ms against 388 to
674 ms): the first 3 s of the FIFO arm carry most of its tail, so more steps change what the headline
measures and bring it near its bound. That made the check less robust, not more, so the test is
unchanged. Not fixed: a robust form needs a design decision (for example interleaved paired arms, or the
ratio of medians next to the p99) that belongs with the headline's owner.

### Found and not fixed

- `scripts/ci-fast.sh` fails on `TestEveryDeclaredMetricIsEmittedAndEveryEmittedOneDocumented` under `-short` (see
  Checks run); pre-existing at `dea332a`.

- `c11Burst` sets a 2-minute connection deadline that `RealClient.write` immediately replaces with
  `realOpTimeout` (60 s), so a burst client waits at most 60 s, not 2 minutes. Harmless after the fix
  (the off arm's p99 is 26 s), but it turns a 53M01 into `closed:eof` at the 60 s edge.
- Headline 3's load sensitivity (above).
- The orchestrator's landing gate should include every tier R test of a joined chunk; the join of
  chunks 10, 11 and 12 did not run chunk 11's tier R tests against the limit.

### Checks run

- `gofmt -l .` empty; `go build ./...`, `go vet ./...` pass.
- `go test -count=1 -timeout 20m -run 'TestScenarioLimit|TestScenarioCoalesce|TestTierR' ./test/e2e/`: ok (328.5 s).
- Touched tier R tests alone (`^TestTierR(Coalesce|Headline3|LimitNoisy)`): 12 passed, 0 failed.
- `scripts/tier-r.sh` whole, at the end: `tier-r: 62 passed, 0 failed, 0 skipped` (2026-11-29, sha `cb69b75`).
- `scripts/ci-fast.sh`: G0, G1 and G3 `counted` and `race` pass; G3 `unit` (`go test -short`) fails on one test,
  `internal/obs/simrun` `TestEveryDeclaredMetricIsEmittedAndEveryEmittedOneDocumented` ("admission.tenant_gate_allows is
  declared but never emitted by any baseline run", and others). Pre-existing and not caused by this repair: it fails the same
  way under `-short` on the base `dea332a` (checked in a scratch worktree, since removed), and passes without `-short`
  (93 s). Every other package, `test/e2e` included, is ok. Not fixed (out of scope: no product or obs change in this run).

Commands: `go test -count=1 -timeout 10m -run '^TestScenarioLimitSlow' ./test/e2e/` (tier S, about 9 s);
`scripts/tier-r.sh` for the chunk 11 tier R tests (`TestTierRCoalesce*`).

Commits: `5ffe442` (chunk 11 tier R threshold), `46de841` (tier S tests), `cb69b75` (knowledge), and this NOTES commit.

### Second repair: the -short baseline and headline 3's retries (2026-11-29)

Brief: `/root/briefs/zgateway-p2-c10-gate-repair2.md`. No product code changed.

#### Item 1: `TestEveryDeclaredMetricIsEmittedAndEveryEmittedOneDocumented` red under `-short`

Cause: `admission.tenant_gate_arrivals`, `tenant_gate_allows` and `tenant_gate_refused` are emitted only when the rate
gate is on (with `Detail`), and only the chunk 10 limit scenarios turn it on. `internal/obs/simrun`'s `engineRuns` calls
`e2e.LimitBaseline(dir, !testing.Short())`, and `LimitBaseline` returned no runs at all when its `run` flag was false, so
under `-short` no baseline run had the gate on. Main passed only because chunk 10 (which adds the three metrics) had not
landed there yet.

Fix (`test/e2e/c10_limit.go`): `LimitBaseline` now runs `limitShortBaselineSpecs()` = `GateSpec(LimitArmGateOn)` (seed 1)
under `-short` and the full `limitBaselineSpecs()` otherwise. The registry test is unchanged and proves the same thing in
both modes; no metric is exempted. Cost: the test went from failing to passing in 10 s under `-short`. `limit-rate-gate`
stays on simrun's `shortSkipped()` list for the CSV assertions, because its SQL requires the gate-off and gate-on-coalesce
arms as well, and those run only in the full baseline.

Checks: `go test -count=1 -short -timeout 10m ./internal/obs/simrun` ok (176.5 s, on a host at load about 6);
`go test -count=1 -timeout 20m ./internal/obs/simrun` ok (393.4 s). `scripts/ci-fast.sh` whole, sha `250b783`, 4 min 38 s:

```
gate: chunk=ci sha=250b7831b30c0fb870d237d73b4b9fd85491bd45 stage=build dirty_tree=false only=G0,G1,G3
G0  tools        pass               1s 
G0  gofmt        pass               1s 
G0  build        pass               1s 
G0  vet          pass               1s 
G0  tools-vet    pass               0s 
G0  tools-test   pass               4s 
G0  tidy         pass               0s 
G1  detlint      pass               3s 32 package patterns
G1  importlint   pass               0s 
G1  boundlint    pass               3s 
G1  paniccheck   pass               1s 
G3  unit         pass             222s short run (go test -short); does not count for landing
G3  counted      pass               1s -tags clscount -run Linearly: 5 tests passed
G3  race         pass              38s 8 package patterns under the race detector
gate: overall=pass counts_for_landing=false -> agent_work/ci/gate/result.json
```

#### Item 2: headline 3 under machine load

`TestTierRHeadline3QuietP99FIFOAgainstTheFullStack` (`test/e2e/c10_tierr_test.go`) now runs up to
`tierRHeadlineAttempts` = 3 attempts per arm pair (FIFO arm, then full-stack arm, both new gateways, via
`tierRHeadline3Arms`). It passes for a rule as soon as one attempt has a FIFO quiet p99 at least `tierRHeadlineMargin` (2)
times the full stack's. It logs every attempt's numbers and, when no attempt meets the bound, fails with all of them.
The count check (`full.quietOK == 60`) runs on every attempt, so a single attempt with a shed quiet request fails the test.
The claim, sample count, margin and arms are unchanged. The decision to allow retries is the orchestrator's, and Nick can veto it.

Verification:
- The test alone three times (a scratch copy of `tier-r.sh` with `-run '^TestTierRHeadline3' ./test/e2e/`). All three
  passed on attempt 1. Timeout rule: 5.0x, 10.4x, 5.4x. Control law: 8.8x, 7.4x, 4.7x. Quiet ok 60/60 every time.
  The first run overlapped the full simrun package tests on this host.
- The retry and failure path, checked once with the margin set to 1000 temporarily (reverted, not committed): three
  attempts were logged (5.7x, 8.7x, 11.7x), and the test failed with all three lines in the message.
- `scripts/tier-r.sh` whole, at the end (sha `250b783`): `tier-r: 62 passed, 0 failed, 0 skipped`. Headline 3 passed on
  attempt 1 (8.5x and 9.7x).

A cleaner form, offered as a suggestion and not implemented: interleave the arms in each attempt (FIFO, full, FIFO, full)
and compare medians of the per-attempt p99s. This measures the same claim, and load that shifts between the two arms
cancels out. But it always pays for every attempt, so it costs more than retry-on-failure. The retry form re-runs only
when an attempt misses. It can mask a real regression only if that regression misses the bound on fewer than all three
attempts in a row.

Commits: `b1318ba` (short baseline), `250b783` (headline 3 attempts), and this NOTES commit.
