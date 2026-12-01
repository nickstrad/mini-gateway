HELD: 16  BROKEN: 0

Base: `0a459d781aa8fe4fb0932749838a094ef2b6220c`; branch `work/cr04-adv`.
Only this adversarial directory was edited. No product fixes, pushes or merges.

## Claim mapping

The builder brief has no section called “Claims this chunk makes” and no numbered
claims. These numbers refer to the adversarial brief's three explicitly scoped
questions, interpreted using the builder's NOTES:

1. Reports process due deadlines at their own instants, preserve time-at-share and
   time-at-floor integrals, and do not starve `Next()`.
2. Lease and limit reports do not add head inspections that change rule shedding.
3. The engine still wakes, sheds and dispatches at the right instants after lease
   reports stop sweeping heads opportunistically.

“Held” means the attack did not break the claim, not a proof for all inputs.

| Claim | Attack | Result |
|---|---|---|
| 1 | `TestAdv_1_ReportsAtDeadlineTie` | held |
| 1 | `TestAdv_1_ReportsLeapAcrossTenants` | held |
| 1 | `TestAdv_1_DenseReportsCannotStarveTimer` | held |
| 1 | `TestAdv_1_ShareIntegralAcrossMovingLimit` | held |
| 1 | `TestAdv_1_FloorIntegralAcrossRecovery` | held |
| 1 | `TestAdv_1_SameInstantReportsDoNotDoubleCount` | held |
| 2 | `TestAdv_2_LeaseStartsDoNotSample` | held |
| 2 | `TestAdv_2_LeaseEndsDoNotSample` | held |
| 2 | `TestAdv_2_SetLimitDoesNotSample` | held |
| 2 | `TestAdv_2_SentAndIgnoredDoNotSample` | held |
| 2 | `TestAdv_2_CompletionReportsDoNotSample` | held |
| 2 | `TestAdv_2_MixedReportsDoNotSample` | held |
| 3 | `TestAdv_3_LeaseEndExactlyAtHeadExpiry` | held |
| 3 | `TestAdv_3_CancelLeaseBeforeDeadlineStillWakes` | held |
| 3 | `TestAdv_3_ResetStallPreservesControlLawWake` | held |
| 3 | `TestAdv_3_LeaseEndWithoutAdmissionTimer` | held |

No BROKEN product tests or over-broad claims were found in this scope.

## Attack construction and observations

The attacks were derived from the scoped claims and exported APIs, without reading
or copying the builder's test implementations.

Claim 1 uses fixed schedules (seed 0). Each boundary attack independently exercises
LeaseStart, LeaseEnd, SetLimit, LimitSent, LimitSample, LimitTimeout,
LimitConnectionLost and LimitIgnore. At 17 ms a tenant's two heads must be shed
with waits of exactly 17 and 9 ms; a second tenant expires at 20 ms. A report at
1017 ms must preserve those original timestamps. Dense reports preceding 17 ms
must not postpone the timer. `Next()` is checked after each tested report.

The accounting attacks independently integrate piecewise intervals: 11 ms at
share across two limit changes and a queued tenant's expiry; 36 ms at floor
across decrease, recovery and a second decrease; and 17 ms at share despite
100 reports at the identical instant. These checks compare exact integer times.

Claim 2 runs six report families against a twin that receives no reports, across
all four rules, both LIFO settings, and seeds 41–48: 384 deterministic workloads.
Each workload has 30 phases of interleaved arrivals from three tenants, pops,
cancellations, off-timer report bursts, and long idle periods. Comparisons cover
request IDs served, acceptance, the complete drained shed records (including
waits and reasons), and Next after every report burst. Product-rule workloads
must actually shed, and every workload must serve. Cleanup checks invariants and
quiescence.

The report arm permits adaptive limits to move, then explicitly restores dispatch
capacity before the next common queue event. Transient leases also end before
that event. This isolates queue sampling from changes in fair scheduling; it is
not a claim that changing concurrency leaves a real workload's output unchanged.
Before final invariant checking the explicit dispatcher override is removed by
restoring the adaptive limit's value. An initial harness-only invariant failure
came from leaving that override installed at cleanup; no queue comparison was
weakened to resolve it.

Claim 3 uses a small external wire driver with real Engine and AdmissionQueue,
trust-authenticated clients, one backend, adaptive limit enabled, and explicit
write acknowledgements. It does not poll: silent periods advance solely through
ActWake. Engine invariants and the advertised shell wake are checked after each
external event. Shutdown must quiesce.

- A backend completion at exactly 18 ms must shed the expired waiter at 18 ms
  before it receives a lease, even without delivering an EvTimer first.
- A client disappearing one nanosecond before that deadline must not lose the
  18 ms wake or the shed response.
- A lease ending off-timer while DISCARD ALL stalls must preserve both tenants'
  control-law sheds, exactly at 20 and 21 ms.
- FIFO and folly, both LIFO settings, exercise an actually unarmed admission
  timer: the running and waiting request share one tenant so no quiet-tenant
  cleanup timer remains. Lease completion followed by reset completion must lend
  to the waiter without any polling event.

For timeout and control-law, a nonempty head always advertises a deadline through
Next; suppressing that timer would require a fault. The mutation below checks
that fault. The no-timer comparison-arm case is the reachable normal-state
counterpart, rather than silently deleting an engine timer through private state.

## Validation and harness canaries

Run from the worktree root, with `/usr/local/go/bin` on PATH:

```
go test -count=1 -timeout 120s ./agent_work/adversarial/cr04-head-to-head/...
go test -race -count=1 -timeout 120s ./agent_work/adversarial/cr04-head-to-head/...
go vet ./agent_work/adversarial/cr04-head-to-head/...
python3 agent_work/adversarial/cr04-head-to-head/mutations.py
```

Default run: PASS, 16 top-level attacks, 1.874 seconds of package execution.
`validation.json` records individual results. The race run and vet pass; their
outputs are saved beside this report. No long campaign or fuzz run is needed.
Failures log seed and a REPLAY command; seeded subtests can be selected directly.

Eight isolated mutations were caught (`mutation-results.txt`). The script uses
Go overlays in the brief's scratch directory, never edits product files, and
requires the selected named test to fail (a compiler failure is not a catch):

- Restore `advance` separately in LeaseStart, LeaseEnd, SetLimit and applyLimit:
  all four produce a mismatch on control-law/off/seed=41. At phase 0, event 8,
  plain Next is 37198917 ns versus 26094095 ns with reports.
- Replace stepDue with fairness accounting alone separately in LeaseStart,
  LeaseEnd and applyLimit: deadline-tie attacks catch a due Next of 17000000 ns
  remaining unprocessed, with all three requests still queued.
- Remove engine admission-timer arming: the engine invariant detects the missing
  wake immediately. This broad mutation is a driver canary, not evidence of a
  defect specific to lease completion.

## Scope, exclusions and handoff

All three scoped claims were attacked with at least three distinct tests. This
small CR harness does not re-run the table-generation gate, real PostgreSQL,
whole-repository tests, or a long fuzz campaign; those are outside the narrowed
adversarial scope. It does not establish behavior at int64 timestamp overflow.
Tests import only standard-library and existing repository packages, with no
module changes or new external dependency.

During setup, both `kb search` and `kb --global search` failed because no knowledge
store location was configured. Neither returned a search ID, so feedback could
not be attached. No knowledge corpus was read directly.

Durable project finding: independently reverting any one of the four report
entry points revives control-law sampling drift, including with multiple tenants.
This is recorded here because the brief forbids edits to docs/knowledge and the
root STATE/INDEX. The reusable overlay runner is indexed here and in this
folder's STATE.md; no new VM knowledge was discovered.
