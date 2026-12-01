VERDICT: NITS

## Findings

1. **MINOR** — `agent_work/chunks/cr04-head-to-head/NOTES.md:97-98`
   - **What is wrong:** Line 98 still states "`advance(now)` is now `stepDue(now)` followed by `step(now)`, so it behaves exactly as before for `Push`, `Pop`, `Sweep` and `SetLimit`." That sentence was left unedited from round 1 and contradicts `fbbde36` (`internal/admission/fair.go:495`, where `SetLimit` calls `q.stepDue(now)`), as well as `NOTES.md:107-108` and `NOTES.md:221-223`, which record that `SetLimit` moved off `advance`.
   - **How I know:** Direct inspection of `git diff 53e8de5..HEAD` (`NOTES.md:97-108,221-223`) and `internal/admission/fair.go:494-496`.
   - **What a fix must achieve:** Remove `and SetLimit` from `NOTES.md:98` so it names `Push`, `Pop` and `Sweep` (matching `NOTES.md:221`).

### Round 1 findings status (`53e8de5..a8b5ab4`)

- **R1 Finding 1 (MAJOR — `LeaseEnd` revert masked by per-event sweep):** Fixed in `e054396` and `c56a66b`. `runSamplingPair` (`internal/admission/lease_sampling_test.go:115-121,215`) now calls `sweepDue(now)` (`n := q.Next(); n != 0 && n <= now`); both M1 (`LeaseEnd` revert) and M2 (`LeaseStart` revert) fail `TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds`; `NOTES.md:61-68,120-123,142-145` is corrected.
- **R1 Finding 2 (MAJOR — `applyLimit` and `SetLimit` still called `advance`):** Fixed in `fbbde36` and `e054396`. `Queues.applyLimit` (`internal/admission/limit.go:497`) and `Queues.SetLimit` (`internal/admission/fair.go:495`) now call `q.stepDue(now)`. A grep of `internal/admission/` confirms only queue-event methods (`Sweep`, `Push`, `Pop`, `takeAs`, `Close` in `queues.go`) remain on `advance`. `TestLimitReportsNeverChangeWhatTheQueueRuleSheds` and `TestSetLimitNeverChangesWhatTheQueueRuleSheds` catch reverting `applyLimit` or `SetLimit` independently, and Probe B reproduces the committed 2.0 `control-law` row (`187.7 / 221.25 / 104`) with `Limit.Adaptive = true`.
- **R1 Finding 3 (MINOR — `agent_work/INDEX.md:297` named `lease-end`):** Fixed in `52b7899` (`lease-end` -> `lease-start`).
- **R1 Finding 4 (MINOR — no test of lease reports across an unswept deadline or post-`LeaseStart` `Unpop`):** Fixed in `fc77d9d` (`internal/admission/lease_deadline_test.go`). `TestLeaseEndStepsAnUnsweptDeadlineAtItsOwnInstant`, `TestLeaseStartStepsAnUnsweptDeadlineAtItsOwnInstant`, and `TestUnpopIsRefusedOnceTheLeaseHasStarted` catch M3a in both methods and in either method alone; `NOTES.md:99-105` now cites these tests.
- **Regressions in `53e8de5..HEAD`:** None in product or test code. `lease_sampling_test.go` uses fixed PCG seeds (`(seed, 7)` and `(seed, 11)`), no wall-clock calls, and no map iteration; `nextEvent` reads only `p.plain.Next()`, which is valid because `agree()` asserts `p.plain.Next() == p.fair.Next()` at the end of every step.

## Mutation checks

All mutations and Probe B ran in a scratch copy (`/tmp/zgw-cr04-head-to-head-review2/repo`, removed afterward; the review worktree remained clean).

| ID | Mutation | Command | Result |
| --- | --- | --- | --- |
| M1 | Revert only `Queues.LeaseEnd` (`internal/admission/fair.go:484`) to `q.advance(now)` | `go test -count=1 -timeout 5m -run '^TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds$' ./internal/admission/...` | **CAUGHT** (`1.53s`: `leases, control-law lifo 2 seed 10: next deadline without leases 114000000, with leases 15500000`) |
| M2 | Revert only `Queues.LeaseStart` (`internal/admission/fair.go:474`) to `q.advance(now)` | `go test -count=1 -timeout 5m -run '^TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds$' ./internal/admission/...` | **CAUGHT** (`1.54s`: `leases, control-law lifo 2 seed 3: next deadline without leases 111500000, with leases 16000000`) |
| M-applyLimit | Revert only `Queues.applyLimit` (`internal/admission/limit.go:497`) to `q.advance(now)` | `go test -count=1 -timeout 5m -run '^TestLimitReportsNeverChangeWhatTheQueueRuleSheds$' ./internal/admission/...` | **CAUGHT** (`1.58s`: `leases and adaptive limit, control-law lifo 2 seed 3: next deadline without leases 111500000, with leases 16000000`) |
| M-SetLimit | Revert only `Queues.SetLimit` (`internal/admission/fair.go:495`) to `q.advance(now)` | `go test -count=1 -timeout 5m -run '^TestSetLimitNeverChangesWhatTheQueueRuleSheds$' ./internal/admission/...` | **CAUGHT** (`1.54s`: `leases and set limit, control-law lifo 2 seed 10: next deadline without leases 114000000, with leases 15500000`) |
| M3a-both | Replace `q.stepDue(now)` with `q.fairAccount(now)` in both `LeaseStart` and `LeaseEnd` (`fair.go:474,484`) | `go test -v -count=1 -timeout 5m -run 'Unswept\|UnpopIsRefused' ./internal/admission/...` | **CAUGHT** (`0.007s`; all 3 tests in `lease_deadline_test.go` fail) |
| M3a-LeaseStart | Replace `q.stepDue(now)` with `q.fairAccount(now)` in `LeaseStart` (`fair.go:474`) only | `go test -v -count=1 -timeout 5m -run 'Unswept\|UnpopIsRefused' ./internal/admission/...` | **CAUGHT** (`0.006s`; `TestLeaseStartStepsAnUnsweptDeadlineAtItsOwnInstant` and `TestUnpopIsRefusedOnceTheLeaseHasStarted` fail) |
| M3a-LeaseEnd | Replace `q.stepDue(now)` with `q.fairAccount(now)` in `LeaseEnd` (`fair.go:484`) only | `go test -v -count=1 -timeout 5m -run 'Unswept\|UnpopIsRefused' ./internal/admission/...` | **CAUGHT** (`0.007s`; `TestLeaseEndStepsAnUnsweptDeadlineAtItsOwnInstant` fails) |
| Probe B | Set `c.Limit = admission.LimitConfig{Adaptive: true}` in `AdmSpec.engine()` (`test/e2e/c08_admission.go:98`) | `RUN_DIR=... DST_SEEDS=1 go test -count=1 -timeout 5m -run '^TestScenarioAdmissionHeadToHead$/^load=200$' ./test/e2e` + `scripts/admission-head-to-head.sh <dir>` | On `a8b5ab4` (`7.036s`): `2.0 \| control-law \| 1 \| 2.36 \| 187.7 \| 221.25 \| 32 \| 363 \| 325 \| 104 \| 0.2` (matches committed row). With `applyLimit` reverted (`6.896s`): `177.21 \| 209.72 \| 103` (reproduces drift). |

## Release It! checklist

- **Integration points:** Not applicable here — `53e8de5..a8b5ab4` edits only sans-I/O `internal/admission` code, unit tests, `NOTES.md`, and `INDEX.md`; no socket or database I/O is touched.
- **Blocked threads:** Not applicable here — `applyLimit`, `SetLimit`, and `stepDue` hold no locks, connections, or goroutines.
- **Slow responses:** Not applicable here — `stepDue` keeps the `stepBudget()` loop bound (`4*(Capacity+MaxTenants)+16`), and no wire-refusal or cancellation path changed.
- **Cascading failures:** Not applicable here — breaker and database-down paths are untouched; `stepDue` does `O(1)` accounting when no deadline is due.
- **Chain reactions:** Not applicable here — multi-instance failover behaviour is untouched.
- **Dogpile:** Not applicable here — admission does not dial or reconnect to the database.
- **Self-denial attacks:** Not applicable here — `stepDue` does strictly less work per limit report than `advance` did (skips the final `step(now)` sweep).
- **Force multiplier:** Resolved — `applyLimit` and `SetLimit` now call `stepDue(now)`, keeping AIMD limit reporting decoupled from `ControlLaw` head sampling while preserving `LimitAccount(now)` and `fairAccount`.
- **Unbalanced capacities:** Not applicable here — ring, `pending`, and `stepBudget()` caps are unchanged.
- **Scaling effects:** Not applicable here — no new metric labels or per-instance state are added.
- **Users:** Not applicable here — per-tenant ring caps and `MaxTenants` / `MaxLeases` bounds are unchanged.
- **Unbounded result sets:** Not applicable here — no wire payload buffering is touched.
- **Compounds:** Resolved — the chunk 8 `ControlLaw` / chunk 10 `applyLimit` post-`Pop` inspection coupling is fixed in `fbbde36` and verified by `TestLimitReportsNeverChangeWhatTheQueueRuleSheds` and Probe B.

## Observability

- **`Snapshot()` present:** Yes — `Queues.Snapshot()` (`internal/admission/snapshot.go:147`) and `Limit.Snapshot()` (`internal/admission/limit.go:416`) are unchanged.
- **Counters move & conservation:** `assertReportsNeverChangeWhatTheQueueRuleSheds` reads `Queues.Snapshot().Shed` and requires `ReasonRule > 0` for `RuleTimeout` and `RuleControlLaw`; `limitMoved` (`lease_sampling_test.go:248-260`) reads `Adaptive().Snapshot()` and requires `Sent`, `SamplesUnder`, `SamplesOver`, `Timeouts`, and `ConnLost` all `> 0`; `lease_deadline_test.go:30-39` reads `Snapshot().PerTenant` and asserts `AtShare == 100*Millisecond`.
- **CSV-flush assertions:** Unchanged from round 1 (`scripts/gen-docs.d/c08-admission-head-to-head.sh --check` in G8).
- **Fuzz targets (PLAN.md 6.6):** None added or modified in `53e8de5..a8b5ab4`.

## What I ran

All baseline commands ran in `/root/Software/mini-gateway-work/cr04-review` at `a8b5ab47d43daf3a138c7b8b8f636c5f404457c5` (`git status` clean before and after; gate and full test suite omitted per round-2 scope):

- `git log --oneline 53e8de5..HEAD` and `git diff 53e8de5..HEAD` — reviewed all 6 commits (`e054396`..`a8b5ab4`).
- `gofmt -l .` — empty.
- `go build ./... && go vet ./...` — pass.
- `go test -v -count=1 -timeout 5m -run 'NeverChange|Unswept|UnpopIsRefused' ./internal/admission/...` — 6/6 pass (`8.350s`: `TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds` `2.25s`, `TestLimitReportsNeverChangeWhatTheQueueRuleSheds` `3.25s`, `TestSetLimitNeverChangesWhatTheQueueRuleSheds` `2.81s`, 3 `lease_deadline_test.go` tests `0.00s` each).
- `go test -count=1 -timeout 5m ./internal/admission/...` — pass (`17.303s`).
- Scratch mutations M1, M2, M-applyLimit, M-SetLimit, M3a-both, M3a-LeaseStart, M3a-LeaseEnd, and Probe B (HEAD and reverted) in `/tmp/zgw-cr04-head-to-head-review2/repo` — results tabulated in Mutation checks above.

NITS CLOSED — finding 1 (the stale sentence at NOTES.md line 98) corrected in commit 0a459d7 by the orchestrator; nothing else was open.
