# CR-4 — admission head-to-head sampling fix: prose notes

## What was written

1. **Go comments in `internal/admission/` (comments only; no code, import, or formatting token changes):**
   - `internal/admission/queues.go`: updated the doc comment on `advance` to note the final sweep at `now`, and added a doc comment on `stepDue` explaining that it clears the undo slot, accounts limit and fairness time up to `now`, steps due deadlines at their own instants, and omits the final sweep at `now` so lease and limit reports do not add extra queue-rule inspections between queue events and deadlines.
   - `internal/admission/fair.go`: updated the doc comments on `LeaseStart`, `LeaseEnd`, and `SetLimit` to state that they step due deadlines and account time without running an extra sweep at `now`.
   - `internal/admission/limit.go`: updated the doc comment on `applyLimit` to state that it steps due deadlines and accounts limit and fair time under the old limit without running an extra sweep at `now` that would inspect the queue rule.
   - `internal/admission/lease_deadline_test.go`: added one doc comment per test stating the property proved (`TestLeaseEndStepsAnUnsweptDeadlineAtItsOwnInstant`, `TestLeaseStartStepsAnUnsweptDeadlineAtItsOwnInstant`, `TestUnpopIsRefusedOnceTheLeaseHasStarted`).
   - `internal/admission/lease_sampling_test.go`: added one doc comment per test stating the property proved (`TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds`, `TestLimitReportsNeverChangeWhatTheQueueRuleSheds`, `TestSetLimitNeverChangesWhatTheQueueRuleSheds`).
2. **Book, README, and docs:** untouched, as required for this change request (Part A and `PROSE-NOTES.md` only; no chapter, no manifest edit, no docs edit, no site build).

## Narrowed claims and omitted details

- **Exact scope of `stepDue` vs `advance`:** Comments state that `stepDue` steps deadlines due at or before `now` (including a deadline that falls at `now` itself) and omits only the unconditional final sweep at `now`, rather than claiming `now` is never swept.
- **Test coverage scope:** `TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds` is described as covering a single-tenant fair queue across FIFO, timeout, and control-law rules under LIFO off and adaptive LIFO (matching `fairRules()` and the test's LIFO slice), not multi-tenant workloads or other LIFO modes.
- **Adaptive-limit test scope:** `TestLimitReportsNeverChangeWhatTheQueueRuleSheds` and `TestSetLimitNeverChangesWhatTheQueueRuleSheds` are described as running with a fixed limit (where the plain queue without lease or limit reports stays a valid reference), rather than claiming anything about a moving limit.
- **No making-of:** Comments describe only the admission package's invariants and test properties.

## Commands run

```sh
git status && git log --oneline -5 && git diff main..HEAD -- internal/admission
export PATH=/usr/local/go/bin:$PATH && gofmt -l internal && go build ./... && go test -count=1 -timeout 10m ./internal/admission/
```
