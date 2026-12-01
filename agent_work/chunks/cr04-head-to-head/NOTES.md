# CR-4 — the admission head-to-head table no longer reproduced (builder notes)

Branch `work/cr04-head-to-head`, cut from main at `23873a6`. Opus builder. The brief is
`BRIEF.md` beside this file.

## Verdict: regression, fixed in the product code

The table is left exactly as committed. It reproduces again: the 2.0 `control-law` row is
back to the committed values.

| load_x | arm | seed | wait_p50_ms | wait_p99_ms | wait_max_ms | depth_peak | served | shed | shed_rule | idle_capacity_pct |
|-------:|-----|-----:|------:|------:|------:|---:|----:|----:|----:|----:|
| 2.0 | control-law | 1 | 2.36 | **187.7** | **221.25** | 32 | 363 | 325 | **104** | 0.2 |

Before the fix (main at `23873a6`) the same run gave p99 177.21 ms, max 209.72 ms and
103 rule sheds. Everything else in that row and the other eleven rows was unchanged.

## The cause, in plain words

Chunk 9 added `Queues.LeaseStart` and `Queues.LeaseEnd` (internal/admission/fair.go). The
engine reports every lease to them. Both began with `q.advance(now)`, the same call that
`Push`, `Pop` and `Sweep` make. `advance` does two things:

1. It steps every queue-rule deadline due at or before `now`, each at its own instant, and
   accounts limit and fairness time. Fairness needs this so that time at share splits at
   the right instants.
2. It then sweeps every tenant's head **at `now` itself** (`step(now)`). That is an
   inspection of the queue rule.

The engine calls `LeaseStart` right after `Pop`, at the same instant, while lending. So
from chunk 9 on, the head that a pop has just exposed was inspected by the queue rule at
the pop instant. Before chunk 9, the rule saw the new head only at the next push, pop or
timer.

The control law (CoDel, `ControlLaw.SweepHead` in rule.go) keeps state between
inspections: the end of the above-target window (`FirstAbove`) and the dropping state.
Inspecting a younger new head clears that window, or ends dropping, earlier than before.
Without the inspection, the next timer is the window armed for the previous head
(`Next()` returns `FirstAbove` while it is set), and the rule judges the new head against
that window. So an extra inspection changes when the control law drops. In the 2.0 load
run this cost one rule shed (104 to 103) and moved which requests waited longest (p99
187.7 to 177.21 ms).

**Why only this row:**
- The timeout rule's decision depends only on the head's age and a last-empty timestamp.
  An extra inspection between deadlines cannot change it.
- FIFO has no rule, and folly's arm never sweeps.
- At 1.2x and 10x the control-law runs happen to produce the same decisions with or
  without the post-pop inspection. At 1.2x the queue rarely stays above target long
  enough. At 10x the queue is full and the rule stays dropping.
- The single-tenant fair dispatcher makes the same choices as the old oldest-first one
  (one tenant; share = limit = `pool.connections`; nothing is ever held back). Proof:
  removing only the head inspection from `LeaseStart` restores the exact committed row.

**Bisection within the merge:**
- Replacing `advance` with fairness accounting only, in both `LeaseStart` and `LeaseEnd`,
  restores the row.
- Doing it only in `LeaseEnd` does not restore it (still 177.21 / 209.72 / 103).
- Doing it only in `LeaseStart` restores it.

`LeaseEnd`'s inspection does not move this table, but it is not harmless in general
(corrected in the repair round; review 1 finding 1). A pop exposes a new head without
inspecting it, and `Engine.release` reports `LeaseEnd` before `startReset`, so a lease end
can fall at an instant that is neither a deadline nor a pop. Inspecting there clears
`ControlLaw.FirstAbove` early. The repaired sampling test catches it: with only `LeaseEnd`
back on `advance` it fails (`leases, control-law lifo 2 seed 10: next deadline without
leases 114000000, with leases 15500000`). Both lease reports get the same treatment, so
lease accounting never inspects the rule.

## Why a regression and not an intended consequence

- PLAN.md's chunk 9 entry (Purpose, Deliverables, Tests, Observability, Landing) covers
  the dispatcher, shares, round robin and per-tenant in-flight accounting. It says nothing
  about the queue rule or when it samples. Section 8.2's fairness row is about the share.
  The fairness design needs lease accounting to *account time*. It does not need the queue
  rule to look at heads at lease instants.
- Chunk 8's `advance` contract (queues.go) is that rule transitions and drop timestamps
  match waking on each timer individually. The rule is sampled at queue events (push, pop)
  and its own deadlines. A lease report is not a queue event.
- Before the fix, the control law's decisions depended on whether the caller reported
  leases, so the same queue gave different sheds with and without a fair dispatcher
  attached. The new test shows exactly that difference.
- Chunk 9's NOTES, reviews and adversarial record never mention a change to the
  admission head-to-head or to control-law sampling. Nobody chose it.

A note for the owner, recorded and not acted on: inspecting the new head straight after
every pop is arguably closer to RFC 8289, where every dequeued packet is judged. If that is
wanted, it is a deliberate change to the chunk 8 rule. It belongs in `Pop` for every
caller, with the table regenerated and chapter 8 updated. It should not happen as a side
effect of lease accounting.

## The fix

- `internal/admission/queues.go`: `advance` is split. `stepDue(now)` does what `advance`
  did before its final `step(now)`: clear `lastPop.ok`, `LimitAccount(now)`, step each due
  deadline at its own instant with fair accounting before each, and fair-account up to
  `now`. `advance(now)` is now `stepDue(now)` followed by `step(now)`, so it behaves
  exactly as before for `Push`, `Pop`, `Sweep` and `SetLimit`.
- `internal/admission/fair.go`: `LeaseStart` and `LeaseEnd` call `stepDue(now)` instead of
  `advance(now)`. Time at share and saturated time are still split at every due deadline:
  `TestLeaseEndStepsAnUnsweptDeadlineAtItsOwnInstant` and
  `TestLeaseStartStepsAnUnsweptDeadlineAtItsOwnInstant` (`lease_deadline_test.go`) report a
  lease at 300 ms across an unswept 100 ms shed deadline and require the shed at 100 ms and
  `AtShare == 100ms`. `TestUnpopIsRefusedOnceTheLeaseHasStarted` holds that `stepDue` still
  clears the undo slot.
- Repair round (review 1 finding 2): `Queues.applyLimit` (`limit.go`; behind `LimitSent`,
  `LimitSample`, `LimitTimeout`, `LimitConnectionLost`, `LimitIgnore`) and `Queues.SetLimit`
  (`fair.go`) also call `stepDue(now)` instead of `advance(now)`. The first fix missed
  `applyLimit`: the engine calls `LimitSent` right after `Pop` while lending, so with the
  adaptive limit on (always, in the binary: `internal/config/limit.go`) every pop still
  inspected the new head, and the CR-4 regression stayed live in every real-binary run.
  After this change no limit or lease report inspects the queue rule.

### The test that holds it

`internal/admission/lease_sampling_test.go`,
`TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds`:
- It drives two queues with the same single-tenant workload. Pushes arrive at random
  gaps. Four connections serve each lease for 10 ms and then spend 2 ms resetting before
  they can be lent again, so lease ends do not coincide with pops. Each queue is swept
  only when its own `Next()` deadline is due, as `Engine.admT` does (repair round: the
  first version swept both queues at every event, lease ends included, which hid a
  `LeaseEnd` revert).
- One queue has no dispatcher and no lease reports. The other has the fair dispatcher,
  with `LeaseStart` after every pop and `LeaseEnd` at every lease end.
- After every event, the two queues must agree on pops, sheds (in order) and the next
  deadline, and at the end on shed counts.
- It covers 60 seeds x {FIFO, timeout, control law} x {LIFO off, adaptive}, and requires
  the timeout and control-law rules to shed at least once (counters must move).
- Two companions use the same harness (repair round):
  `TestLimitReportsNeverChangeWhatTheQueueRuleSheds` attaches an adaptive limit with
  floor = ceiling = 4 (so the dispatcher's choices cannot change), calls `LimitSent` after
  every `LeaseStart` and, before every `LeaseEnd`, one of `LimitTimeout`,
  `LimitConnectionLost`, `LimitIgnore` or `LimitSample` (under and over the threshold),
  and requires every signal kind to be seen; `TestSetLimitNeverChangesWhatTheQueueRuleSheds`
  calls `SetLimit(now, 4)` before every `LeaseEnd`.

Planted check:
- With `LeaseStart` back on `advance`, the test fails:
  `control-law lifo 2 seed 3: next deadline without leases 111500000, with leases 16000000`,
  followed by the last events.
- With only `LeaseEnd` back on `advance` it fails (repair round; the first version passed
  here because of its per-event sweep): `leases, control-law lifo 2 seed 10: next deadline
  without leases 114000000, with leases 15500000`. The table does not move with this plant
  alone (bisection above), but the queue's decisions do.
- With `applyLimit` back on `advance`, `TestLimitReportsNeverChangeWhatTheQueueRuleSheds`
  fails (`control-law lifo 2 seed 3: next deadline without leases 111500000, with leases
  16000000`); with `SetLimit` back on `advance`, `TestSetLimitNeverChangesWhatTheQueueRuleSheds`
  fails (`control-law lifo 2 seed 10: ... 114000000, with leases 15500000`). Both were run
  on the code before the repair fix, which is exactly that revert.
- With the fix the three tests pass in about 5 s together.

## What runs the check now

`scripts/gen-docs.d/c08-admission-head-to-head.sh`, part of `scripts/gen-docs.sh`:
- With `--check` it runs `scripts/admission-head-to-head.sh --check`.
- Without `--check` it rewrites `test/analysis/admission-head-to-head/head-to-head.md`
  from a fresh `--run`.

`scripts/gate.sh` runs `scripts/gen-docs.sh --check` as G8 for every chunk, so the table
is now checked at every landing gate, not only chunk 8's. It sits beside
`docs/fleet-guarantees.md` (`c13-fleet.sh`), following the same pattern.

**DuckDB absent:** the check is red, not skipped. The neighbouring DuckDB checks fail
closed too: G7 `scripts/csv-assert.sh` dies with "FAIL: duckdb is not installed", and the
gate's rule is "a check that cannot run is red". CI (`scripts/ci-fast.sh`) runs neither
G8 nor any DuckDB check, so CI is unaffected.

The run adds about 30 s to G8. `gen-docs.sh --check` took 87 s in total here.

**Proof that it can turn red:** with `LeaseStart` planted back on `advance`,
`scripts/gen-docs.d/c08-admission-head-to-head.sh --check` exits 1. Its diff is exactly
the 2.0 control-law row (committed 187.7 / 221.25 / 104 against the planted 177.21 /
209.72 / 103), followed by "the table differs from
test/analysis/admission-head-to-head/head-to-head.md". The plant was reverted with
`git checkout`. With the fix, `scripts/gen-docs.sh --check` exits 0 with every generator
current.

Chunk 8's `gate/extra.sh` still runs the check too. It is not edited: it is chunk 8's
record.

## Step 4: the same disease elsewhere

I looked for committed tables under `test/analysis/` that a script reproduces and whose
check runs only from one chunk's `gate/extra.sh`:
- I searched every `agent_work/chunks/*/gate/extra.sh` for a `--check`, a diff against a
  committed file, or a `test/analysis` table. Only chunk 8's
  `admission-head-to-head.sh --check` matched. `scripts/admission-head-to-head.sh` is the
  only script under `scripts/` with a `--check` mode, apart from `gate.sh` and
  `gen-docs.sh`.
- `admission-head-to-head/head-to-head.md` is the only committed `.md` table under
  `test/analysis/`.

The others, and what already runs them:

| Committed output | Reproduced by | Run by |
|---|---|---|
| `test/analysis/bench/testdata/campaign.golden` | `bench_test.go` over the recorded campaigns (DuckDB) | `go test ./...`, so G3 in every gate (skipped under `-short` and without DuckDB) |
| `test/analysis/report/testdata/*` | `report_test.go` | G3 in every gate; chunk 6a's extra also runs it with `MG_REQUIRE_DUCKDB=1` |
| `scripts/` report and chunk 14 script tests | `scripts/*_test.go` | G3 in every gate; also chunk 6a's extra with `MG_REQUIRE_DUCKDB=1` |
| `test/analysis/bench/margins.csv`, `pilot-margins.csv` | bench campaigns (`scripts/bench.sh`); inputs, not reproduced tables | on demand |
| `docs/*.md` contract documents and `docs/fleet-guarantees.md` | `scripts/gen-docs.d/*.sh` | G8 in every gate |
| the `*.sql` assertions under each scenario folder | `scripts/csv-assert.sh` | G7 in every gate |

None of them is checked only by one chunk's extra, so nothing else failed and nothing else
was changed. I ran the checks of the G8 set (`scripts/gen-docs.sh --check`, all current)
and the G3 set through the gate below.

One gap remains: `go test ./...` skips the `campaign.golden` and report DuckDB tests when
DuckDB is missing, and only chunk 6a's extra sets `MG_REQUIRE_DUCKDB=1`. On vm-1 DuckDB is
installed, so G3 runs them in every gate. It is not the same disease, so it is not changed.

## Decisions the brief left open

- **Where the check lives:** a `scripts/gen-docs.d` generator, rather than a new gate row.
  The brief named the gen-docs and fleet-guarantees pattern, and a new row would mean a
  new not-built marker discipline and a `result.json` schema change.
- **Write mode:** `admission-head-to-head.sh` has no write mode of its own (`--run` prints
  the table). The generator's write mode uses `--run` into a temporary folder and moves
  the printed table into place. It was not needed here because the table is unchanged.
- **The fix is minimal:** `advance` keeps its behaviour for `Push`, `Pop` and `Sweep`.
  The two lease reports, the five limit reports (through `applyLimit`) and `SetLimit`
  change.
- **No `docs/knowledge` entry:** the brief forbids editing `docs/` prose. This file and
  the INDEX row record the facts: lease reports step deadlines but do not inspect heads,
  and G8 checks the head-to-head table.
- **No product plant switch was added.** The canary for this change is the planted revert
  described above, run by hand. The new test's own failure on the old code is the
  permanent guard.

## Limits

- The test models a single tenant, which is what the table runs. With several tenants,
  lease reports never inspected the rule more than once per head change at the same
  instant, so the property holds there as well. The test does not exercise it.
- The limit-report test holds the adaptive limit fixed (floor = ceiling) so the plain
  queue stays a valid reference; a moving limit changes which pops happen, so it cannot be
  compared against a queue with no dispatcher. The property it pins is the sampling, not
  the limit's own law.

## Commands run

```
export PATH=/usr/local/go/bin:/root/.local/bin:$PATH
scripts/admission-head-to-head.sh --run /tmp/zgw-cr04/main      # reproduced the drift on main
RUN_DIR=<dir> DST_SEEDS=1 go test -count=1 -timeout 20m -run '^TestScenarioAdmissionHeadToHead$/^load=200$' ./test/e2e
scripts/admission-head-to-head.sh <dir>                          # 2.0 rows only, for each bisection step
go test -count=1 -timeout 5m -run TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds ./internal/admission/
gofmt -l . ; go build ./... && go vet ./...
go test -count=1 -timeout 20m ./internal/admission/... ./internal/proxy/... ./internal/obs/...
scripts/admission-head-to-head.sh --check                         # exit 0
scripts/gen-docs.d/c08-admission-head-to-head.sh --check          # with LeaseStart planted back: exit 1
scripts/gen-docs.sh --check                                       # exit 0, all current
GATE_BASE=23873a6 scripts/gate.sh cr04-head-to-head               # build stage
```

## Gate result

`GATE_BASE=23873a6 scripts/gate.sh cr04-head-to-head` (build stage) at `a5f737d`:
- `overall=pass`, `counts_for_landing=true`, 7861 s. The result is in `gate/result.json`.
- G8's log shows the new check running: "the head-to-head table is reproduced exactly from
  the flushed runs".
- G10 is `skip-none`: this change has no `gate/extra.sh` of its own.

**Operational note:** G3 runs the lease-lab-port adversarial harness, which appends to
seven tracked files under `agent_work/adversarial/lease-lab-port/evidence/`. That
pre-existing side effect is not related to this change. A first gate run was stopped at a
2 h tool limit during G7. Its appended files would have made the next run dirty, so I
restored them with `git checkout` before relaunching, and again after the run. Launch the
gate detached (`setsid nohup`, with an exit file): a full gate takes about 2 h 10 min here.

## Repair round

Review 1 (`REVIEW-1.md`, FAIL, four findings). No adversarial run exists for this chunk
(`agent_work/adversarial/cr04-head-to-head/` is absent), so there are no BROKEN attacks to
answer.

- **Finding 1 (MAJOR), the sampling test hid a `LeaseEnd` revert:** fixed in `e054396`.
  Reproduced first: with only `LeaseEnd` back on `advance`, the old test passed.
  `runSamplingPair` now sweeps each queue only when its own `Next()` is due
  (`sweepDue`). Regression check: `TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds`
  now fails with either `LeaseStart` or `LeaseEnd` alone back on `advance`. NOTES text
  about `LeaseEnd` being harmless is corrected above.
- **Finding 2 (MAJOR), `applyLimit` and `SetLimit` still inspected heads:** fixed in
  `fbbde36` (both now call `stepDue`). Regression tests in `e054396`:
  `TestLimitReportsNeverChangeWhatTheQueueRuleSheds` and
  `TestSetLimitNeverChangesWhatTheQueueRuleSheds`, both seen failing on the code before
  `fbbde36`. Reproduced the review's Probe B in a scratch copy: with
  `Limit = {Adaptive: true}` on the head-to-head engine config, the 2.0 control-law row was
  177.21 / 209.72 / 103 before the fix and 187.7 / 221.25 / 104 (the committed row) after.
  Note: `e054396` is red on its own (the two new tests fail until `fbbde36`); that is
  the before-fix evidence, kept as separate commits on purpose.
- **Finding 3 (MINOR), INDEX row named the wrong plant:** fixed in `52b7899`
  (`lease-end` to `lease-start`).
- **Finding 4 (MINOR), no test of lease reports across an unswept deadline:** fixed in
  `fc77d9d`. `TestLeaseEndStepsAnUnsweptDeadlineAtItsOwnInstant`,
  `TestLeaseStartStepsAnUnsweptDeadlineAtItsOwnInstant` and
  `TestUnpopIsRefusedOnceTheLeaseHasStarted` (`lease_deadline_test.go`). These pin
  existing behaviour, so they pass on the code before; the mutation the review named
  (`fairAccount` in place of `stepDue`) fails them: in `LeaseStart` alone it fails the
  LeaseStart test and the Unpop test; in `LeaseEnd` alone it fails the LeaseEnd test.

No claims were narrowed, no finding is disputed, nothing is declined.

## Figures that moved

None moved. Finding 2 changes the real binary (the adaptive limit is always on there), so
I checked everything the book quotes from chapters 8 to 13:

- `scripts/gen-docs.sh --check`: exit 0. `docs/csv-schema.md`, `docs/timeout-budget.md`,
  `docs/capacity-table.md`, `docs/fault-matrix.md`, `docs/fleet-guarantees.md` and
  `test/analysis/admission-head-to-head/head-to-head.md` are all current.
- Simulator scenarios, run on the tree before the repair (`53e8de5`, exported to a scratch
  folder) and after it, with `-v`, and the outputs compared with timings and paths
  stripped and lines sorted (parallel subtests interleave): byte-identical, 254 lines each.
  - `DST_SEEDS=1 go test -v -run '^TestScenario(Fair|Limit|Admission|Coalesce|Fleet|Retry)' ./test/e2e`
    (191 subtests; includes every scenario the review's answer 2 lists:
    `TestScenarioFairNoisyNeighbour`, `...Ablation`, the two `FairNarrowedQuiet...`
    scenarios, `TestScenarioLimitNoisyNeighbourBackendStall`,
    `TestScenarioLimitFallsOnTheStallAndRecoversAfterIt`,
    `TestScenarioLimitAndTheControlLawDoNotFight`,
    `TestScenarioLimitUnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval`,
    `TestScenarioLimitReRunAdmissionHeadToHead`, `TestScenarioRetry`, plus the chapter 11
    and 13 scenarios).
  - `DST_SEEDS=3 ... -run '^TestScenarioLimitAndTheControlLawDoNotFight$'`: identical.
  - `MG_C11_HEAVY=1 DST_SEEDS=1 ... -run '^TestCoalesceHotKeyNumbers$'`: identical.
- Not re-run: the chapter 14 live benchmark archives (`b3/full-control-law` is the only
  arm on the control law) and the tier R tests. They are recorded live runs, not
  reproduced figures. For the prose seat: the recorded `b3/full-control-law` campaign
  predates this sampling fix; review 1 (answer 2) argues its `2.899x` verdict cannot move
  because the quiet tenant's ring never enters dropping. A provenance sentence in chapter
  14 may be wanted; I did not edit `book/`.

## Repair round commands

```
export PATH=/usr/local/go/bin:/root/.local/bin:$PATH
go test -count=1 -timeout 5m -run 'NeverChange' ./internal/admission/          # before fbbde36: the two new tests fail
go test -count=1 -timeout 5m -run 'Unswept|UnpopIsRefused' ./internal/admission/
go test -count=1 -timeout 20m ./internal/admission/... ./internal/proxy/... ./internal/obs/...
scripts/gen-docs.sh --check
DST_SEEDS=1 go test -v -count=1 -timeout 60m -run '^TestScenario(Fair|Limit|Admission|Coalesce|Fleet|Retry)' ./test/e2e
go test -count=1 -timeout 60m ./...
git checkout -- agent_work/adversarial/lease-lab-port/evidence/
GATE_BASE=23873a6 scripts/gate.sh cr04-head-to-head
```

## Repair round gate result

`GATE_BASE=23873a6 scripts/gate.sh cr04-head-to-head` (build stage) at `c56a66b`, run once
on a clean tree: `overall=pass`, `counts_for_landing=true`. G3 unit 954 s, G4 sweep
1423 s, G5 fuzz 536 s (24/24 targets), G6 tier R 513 s, G7 csv 4083 s, G8 gen-docs pass
(head-to-head table reproduced), G10 `skip-none`. Its `gate/result.json` was not committed
(the builder rules leave that to the orchestrator); the committed file is still the first
build's. The lease-lab-port evidence logs were restored with `git checkout` before and
after the run. `go test -count=1 -timeout 90m ./...` (74 packages, adversarial included)
passed before the gate.
