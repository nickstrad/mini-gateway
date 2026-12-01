# issue1-storm-guard — builder notes (GitHub issue #1)

Brief: `/root/briefs/zgateway-p2-issue1-storm-guard.md`. Branch `work/issue1-storm-guard`, cut from the
CR-4 tip `a240e4b`. Test-only change: commit `6493ec9` (`e2e: repeat a retry-storm arm whose kills hit
no statement in flight`). No product code changed.

## The fault

`TestTierRRetryStorm` failed an arm whenever its 3-second storm (about 30% of the gateway's backends
terminated every 100 ms) happened to terminate no backend while a statement was in flight, so the
retry policy was offered nothing (`retry.offered == 0`). That is chance, not a product fault: it failed
two landing gates on 2026-12-01.

## What changed

All in `test/e2e/c12_tierr_test.go`, plus a new unit test file `test/e2e/c12_stormguard_test.go`.

- `tierRRetryStorms = 5` (named bound): an arm runs up to five storms.
- `untilStormHits(storms, logf, try)`: runs `try(1)`, `try(2)`, … and stops at the first storm that
  hit (offered at least one statement to the retry policy). Each storm that hit nothing is logged
  through `t.Logf` as
  `storm <n> of 5: <kills> kills, <ops> operations, no statement lost in flight; repeating with a fresh gateway and storm`
  when another storm follows. The fifth miss is logged without the repeat claim
  (`storm 5 of 5: <kills> kills, <ops> operations, no statement lost in flight`); review 1's finding,
  fixed in `080a93b`.
  If all five hit nothing it returns the existing error text plus the count:
  `no statement was lost in flight during the faults (codes <codes of the last storm>) in 5 storms: the storm tested nothing`,
  and the arm fails with it.
- `tierRRetryStorm(t, env, arm, retry, n)`: one storm. It starts a fresh gateway, runs a fresh storm,
  and checks EVERY other assertion of the arm before reporting whether it hit: no duplicate write,
  goodput returns (and at least one kill happened), refusals are fast, the forwards/attempts/retries
  bound, zero retries with the policy off, and conservation. A failure in any of them fails the arm
  at once (`t.Fatalf`), on a hit storm or a no-hit storm alike. So a no-hit storm is never a silent
  pass: it must pass all the checks, and it is logged before the repeat.
- The arm body of `TestTierRRetryStorm` is now `untilStormHits(tierRRetryStorms, t.Logf, …)`.
- The storm itself is unchanged: the same killer (`random() < 0.3` over all of the backend user's
  sessions, every 100 ms, for 3 s), the same clients, timings and gateway options.

## Decisions

1. **Duplicate-write check: rows are tagged per storm.** Each storm's rows carry the tag
   `'retry-<arm>-<n>'` (for example `retry-off-1`, `retry-on-2`) in `marks.at`, and the
   duplicate query counts `(client, round)` groups with more than one row for that tag only. Rounds
   restart at 0 in every storm, so one shared tag would false-fail on a repeat. Clearing the rows
   between storms would also work, but it would throw away the rows a reviewer could inspect;
   per-storm tags keep each storm's check separate and leave all of them in the table. The
   opening `DELETE FROM marks WHERE at LIKE 'retry-%'` still clears every tag.
2. **The per-storm hit chance is not raised.** The 20 runs below missed on 1 storm in 43, so five
   storms already make a chance failure negligible (see Stated limits). More kill rounds would
   change what the storm models (how many kills, how long the errors last, how long goodput has to
   recover) and the book's description of it, so I left the storm as it is.
3. **Bound of five storms**, as the brief suggests. A repeat costs about 8 seconds.
4. **The log prefix is now the tag.** The existing per-storm log line reads
   `off-1: 28 kills, …` where it used to read `off: 28 kills, …`, so each line names its storm.
5. **Where the repeat logic is proven.** A unit test of `untilStormHits` with scripted storms, not a
   test-only switch in the real test: it needs no Docker and runs in every `go test`. A real repeat
   also happened in the 20-run loop (run 17, below).

## Gate G7 (csv-assert) with repeated storms

The gateway binary names each run `<scenario>/<instance>/<start time in ns>` (`internal/shell/admin.go`,
`runID`), so every storm writes its own run directory
`RUN_DIR/tierr-retry-storm/gw-tier-r/<ns>/`. No two storms share a run id. `stopAndRead`
(`test/e2e/tierr_test.go`) picks the newest run of the scenario, which is the storm that just
stopped. `test/analysis/tierr-retry-storm/budget.sql` and `conservation.sql` check every run on its
own and tell the arms apart by `retry.policy`. A run with `offered = 0` satisfies both. So an arm that
ran more than once simply adds complete runs for G7 to check. Shown by:

    scripts/csv-assert.sh /tmp/zgw-issue1/runs/run17 test/analysis/tierr-retry-storm/*.sql
    -> ok budget.sql over 3 runs; ok conservation.sql over 3 runs (off-1, the no-hit on-1, on-2)
    scripts/csv-assert.sh /tmp/zgw-issue1/runs test/analysis/tierr-retry-storm/*.sql
    -> ok over 41 runs, 0 failures

## Acceptance results

1. **The repeat path runs.** `go test -count=1 -run UntilStormHits -v ./test/e2e/` → PASS:
   - `TestUntilStormHitsRepeatsANoHitStorm`: a no-hit storm then a hit passes the arm after exactly
     two storms and logs one `storm 1 of 5: 26 kills, 1001 operations …` line;
   - `TestUntilStormHitsFailsWhenNoStormHits`: five no-hit storms fail, with five log lines (the first four say `repeating`, the fifth does not) and a
     message containing `the storm tested nothing`, `in 5 storms` and the last storm's codes;
   - `TestUntilStormHitsStopsAtTheFirstHit`: a first-storm hit runs no further storm.
2. **The storm test 20 times against real Postgres 17: 20 of 20 passed. 1 of the 20 needed a
   repeat.** `scripts/tier-r.sh` has no knob to run a single test, so a scratch script
   (`/tmp/zgw-issue1/loop.sh`, now deleted) started the same three containers as `tier-r.sh`
   (same image, flags and environment variables; `scripts/tier-r.sh` was not edited) and then ran,
   20 times,
   `MG_TIER_R=1 MG_TIER_R_PREFIX=… RUN_DIR=… MG_PG_ADDR=… MG_PG_BURST_ADDR=… MG_PG_SCRAM_ADDR=… MG_PG_SCRAM_PASSWORD=… go test -p 1 -count=1 -timeout 10m -v -run '^TestTierRRetryStorm$' ./test/e2e/`.
   In run 17 the `on` arm's first storm hit nothing
   (`on-1: 26 kills, 2843 operations, 2843 ok, codes map[]`, then
   `storm 1 of 5: 26 kills, 2843 operations, no statement lost in flight; repeating …`). Its second
   storm hit (`on-2: 28 kills, 3426 operations, 3422 ok, codes map[08007:4]`) and the arm passed.
   That is the same no-hit shape as the two failed gates. Every other storm lost 1 to 11
   statements (`08007`).
3. **`RUN_DIR=/tmp/zgw-issue1/tierr-full scripts/tier-r.sh`**: exit 0, `tier-r: 75 passed, 0 failed,
   0 skipped`. The retry storm hit on its first storm in both arms (`off-1` 7 lost, `on-1` 3 lost).
4. **`GATE_ONLY=G0,G1,G2 scripts/gate.sh cr04-head-to-head`**: G0 and G1 pass (all stages).
   G2 **fails** with the default baseline (`d1c27bd`, the merge base with main). All of its
   findings are comments the CR-4 prose commit `a240e4b` added under `internal/admission/`.
   That commit is on this branch because the branch was cut from the CR-4 tip, which has not
   landed on main. None of the findings are in `test/e2e`. Re-run with this branch's own baseline:
   `GATE_BASE=a240e4b GATE_ONLY=G0,G1,G2 scripts/gate.sh cr04-head-to-head` → overall pass, G2
   `comments compared with baseline a240e4b…` pass. So this change adds no comment. Both times
   `agent_work/chunks/cr04-head-to-head/gate` was restored with `git checkout --`. The tests did not
   touch `agent_work/adversarial`.
5. `go vet ./test/e2e/` clean; `gofmt -l test/e2e` prints nothing;
   `go test -short -count=1 -timeout 15m ./test/e2e/` → `ok … 46.674s`.

## Stated limits

- **An arm can still fail by chance, but now only if all five storms miss.** Estimated per-storm
  miss rate: 1 miss in the 43 storms of this work (41 in the loop, 2 in the full tier R run), about
  2.3%. The two failed gates on 2026-12-01 suggest the rate can be higher under different machine
  load. Their exact storm count is not recorded, so take a pessimistic 10%. At 2.3% the chance that
  five storms all miss is about 6×10⁻⁹ per arm; at 10% it is 10⁻⁵ per arm (2×10⁻⁵ per test run).
  This assumes storms are independent. Each storm uses a fresh gateway and fresh clients, but all
  storms share one Postgres container and one machine. A persistent condition that makes in-flight
  statements rare (for example a heavily loaded host) would make misses correlated, and the
  estimate optimistic.
- A miss costs about 8 seconds more test time per repeated storm (at most four repeats per arm).
- The no-hit storms still test everything except the retry offer. They are logged, not counted
  anywhere the gate reads: only the `t.Logf` line records that a repeat happened.
- Per-storm tags change the rows in `marks`: `retry-off` and `retry-on` become `retry-off-<n>` and
  `retry-on-<n>`. Nothing outside this test reads these tags (checked with grep).

## For the comments seat

- The doc comment above `TestTierRRetryStorm` is still true and was left as it is. It does not
  mention the repeat. The prose seat may want to add that an arm repeats a storm that offered
  nothing to the retry policy, up to `tierRRetryStorms` times, and fails if none did.
- `book/chapters/12-retry-policy.md` (Tier R section) shows a transcript with log lines
  `off: 30 kills, …` and `on: 28 kills, …` at `c12_tierr_test.go:184`. The lines now read
  `off-1: …` / `on-1: …` and come from a different line number. The prose in that section is still
  true.
- The new functions `untilStormHits`, `tierRRetryStorm` and the type `stormTry` have no doc
  comments, per the builder rules.
