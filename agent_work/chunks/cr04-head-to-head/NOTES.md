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

`LeaseEnd`'s inspection is harmless in practice. At a lease end the heads have not changed
since their last inspection, and the planted test below agrees. It gets the same treatment
anyway, so that lease accounting never inspects the rule.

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
  `advance(now)`. Time at share and saturated time are still split at every due deadline
  (`TestTimeAtShareChangesAtTheInstantASweepEmptiesAQueue` and the reference-model property
  test pass).
- Not changed: `SetLimit` (chunk 10) still calls `advance`. When the adaptive limit moves,
  it can inspect heads at a non-queue instant too. The table's runs use a static limit, so
  this does not affect them, and `TestScenarioLimitReRunAdmissionHeadToHead` checks
  claims, not the table. Left as is to keep this change to the question asked. It is the
  same kind of coupling, so it is listed for whoever owns chunk 10.

### The test that holds it

`internal/admission/lease_sampling_test.go`,
`TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds`:
- It drives two queues with the same single-tenant workload. Pushes arrive at random
  gaps. Four connections serve each lease for 10 ms and then spend 2 ms resetting before
  they can be lent again, so lease ends do not coincide with pops. Every deadline is
  swept as a timer.
- One queue has no dispatcher and no lease reports. The other has the fair dispatcher,
  with `LeaseStart` after every pop and `LeaseEnd` at every lease end.
- After every event, the two queues must agree on pops, sheds (in order) and the next
  deadline, and at the end on shed counts.
- It covers 60 seeds x {FIFO, timeout, control law} x {LIFO off, adaptive}, and requires
  the timeout and control-law rules to shed at least once (counters must move).

Planted check:
- With `LeaseStart` back on `advance`, the test fails:
  `control-law lifo 2 seed 3: next deadline without leases 111500000, with leases 16000000`,
  followed by the last events.
- With only `LeaseEnd` back on `advance` it passes, matching the table bisection above.
- With the fix it passes in about 3 s.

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
- **The fix is minimal:** `advance` keeps its behaviour for every existing caller. Only
  the two lease reports change.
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
- `SetLimit` still inspects heads (see above).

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
