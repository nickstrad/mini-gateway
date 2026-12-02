VERDICT: PASS

## Review 1 findings

1. **Finding 1 (MAJOR) — closed.** `test/e2e/c12_stormguard_test.go:81-88` pins the literal bounds `50*time.Millisecond`/`150*time.Millisecond` and reach thresholds `51*time.Millisecond`/`149*time.Millisecond`, and `test/e2e/c12_stormguard_test.go:132` pins seed 0's first gap as `66524998*time.Nanosecond` (independently verified in Python: `0xe220a8397b1dcdaf % 100000001 + 50000000 = 66524998` ns); in a scratch clone, mutations M2c (20–180 ms) and M2d (99–101 ms) now both fail `TestKillGapsStayWithinTheirBoundsAndReachBothEnds` and `TestKillGapsFollowSplitMix64`, and `agent_work/chunks/issue1-jitter/NOTES.md:102,105` matches the code.
2. **Finding 2 (MINOR) — closed.** `test/e2e/c12_stormguard_test.go` contains no `time.Now` or `time.Sleep`; `TestStormFirstSeedsDifferFromRunToRun` (`test/e2e/c12_stormguard_test.go:200-212`) drives two arms through `tierRArmTry` with fixed readings (`1796170418131273967`, `1796170426489865793`), verifying one clock read per arm and distinct storm-1 seeds.
3. **Finding 3 (MINOR) — closed.** `agent_work/chunks/issue1-jitter/storm-loop.sh:106-114` aggregates `storms` and `repeats` over `run1.log..run<runs>.log` only, matches `; repeating` for repeats so storm 5 of a failing arm is excluded, and drops the no-op `; s/; REPLAY:.*//` sed substitution; verified on synthetic logs (with a stale `run3.log` and a 5-miss arm: `8 storms, 5 repeated`) and a live 2-run invocation (`2 passed, 0 failed of 2 runs; 4 storms, 0 repeated`).

## Findings

None.

## Mutation checks

Each mutation was applied singly to `test/e2e/c12_tierr_test.go` in a scratch clone (`/tmp/zgw-issue1-jitter-review2/repo`, commit `589ceed`) and tested with `go test -count=1 -timeout 1m -run 'UntilStormHits|KillGaps|StormSeed|StormFirstSeed' ./test/e2e/`. All 16 results match `agent_work/chunks/issue1-jitter/NOTES.md:235-252` test for test.

| Mutation | Result | Failing unit tests |
| --- | --- | --- |
| M1: `(*killGaps).next()` returns fixed `100 * time.Millisecond` | Caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsRepeatForTheSameSeedAndDifferAcrossSeeds`, `TestKillGapsFollowSplitMix64`, `TestStormSeedsOfOneArmDiffer` |
| M2a: `tierRRetryKillGapMax = 160 * time.Millisecond` | Caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsAverageTheOldFixedGap`, `TestKillGapsFollowSplitMix64` |
| M2b: `tierRRetryKillGapMin = 60ms`, `Max = 160ms` | Caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsAverageTheOldFixedGap`, `TestKillGapsFollowSplitMix64` |
| M2c: `tierRRetryKillGapMin = 20ms`, `Max = 180ms` | Caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsFollowSplitMix64` |
| M2d: `tierRRetryKillGapMin = 99ms`, `Max = 101ms` | Caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsFollowSplitMix64` |
| M2e: `next()` span widened to `160ms - min + 1` | Caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsAverageTheOldFixedGap`, `TestKillGapsFollowSplitMix64` |
| M2f: `next()` shifted by `+10ms` | Caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsAverageTheOldFixedGap`, `TestKillGapsFollowSplitMix64` |
| M3: `newKillGaps(seed)` ignores `seed` (`state: 0`) | Caught | `TestKillGapsRepeatForTheSameSeedAndDifferAcrossSeeds`, `TestKillGapsFollowSplitMix64`, `TestStormSeedsOfOneArmDiffer` |
| M4a: `tierRStormSeed(first, n)` ignores `n` | Caught | `TestStormSeedsOfOneArmDiffer`, `TestStormSeedsReachEveryStormOfTheArm` |
| M4b: `tierRArmTry` hands every storm `first` | Caught | `TestStormSeedsReachEveryStormOfTheArm` |
| M4c: `TestTierRRetryStorm` closure ignores `seed` (passes `0`) | Escaped | none |
| M5a: `tierRStormFirstSeed` ignores `replay` | Caught | `TestStormFirstSeedTakesTheReplaySeed`, `TestStormSeedsTakeTheReplayVariable` |
| M5b: `tierRArmTry` ignores `getenv(tierRStormSeedEnv)` | Caught | `TestStormSeedsTakeTheReplayVariable` |
| M5c: `TestTierRRetryStorm` passes empty `getenv` | Escaped | none |
| M5d: `tierRArmTry` ignores `clock()` (passes `0`) | Caught | `TestStormFirstSeedsDifferFromRunToRun`, `TestStormSeedsReachEveryStormOfTheArm` |
| M6: `(*tierRStorm).killer` sleeps constant `100 * time.Millisecond` | Escaped | none |

The three remaining escapes do not warrant a finding: M6 was accepted as residual in `REVIEW-1.md:41` and closing it would require restructuring `killer` out of scope; M4c and M5c require a deliberate rewrite of the 3-line wiring call in `TestTierRRetryStorm` (`test/e2e/c12_tierr_test.go:295-297`) using explicit `_ =` discards to satisfy Go's unused-identifier check, and M5c is still caught by a live replay run.

## What I ran

1. **Diff, scope, invariance, and notes check:**
   - `git diff --name-status f97d830..589ceed`: only `agent_work/INDEX.md`, `agent_work/chunks/issue1-jitter/NOTES.md`, `agent_work/chunks/issue1-jitter/REVIEW-1.md`, `agent_work/chunks/issue1-jitter/storm-loop.sh`, `test/e2e/c12_stormguard_test.go`, and `test/e2e/c12_tierr_test.go`. No product code changed; no comments added to Go files.
   - `git diff 5fa2e31..589ceed` (4 commits: `a866102`, `65a00d7`, `6546300`, `589ceed`) and `git diff f97d830..589ceed`: `untilStormHits`, its log lines and error text, `tierRRetryStorms`, every assertion in `tierRRetryStorm`, the `pg_terminate_backend` kill query, the 3 s window, clients, timings, `GatewayOpts`, and all three `TestUntilStormHits*` tests are unchanged against `f97d830`.
   - Line-number check: `test/e2e/c12_tierr_test.go:282-284` (doc comment), `test/e2e/c12_tierr_test.go:296` (logged helper call site), and `book/chapters/12-retry-policy.md:303,309,311` match `NOTES.md`.
2. **Independent SplitMix64 first-gap computation (Python):**
   - Seed `0` first output `0xe220a8397b1dcdaf` (`16294208416658607535`), `span = 100000001`, `out % span = 16524998`, first gap `66524998` ns (`66.524998 ms`).
3. **Static checks, unit tests, and gate G0/G1/G2:**
   - `go vet ./test/e2e/` and `gofmt -l test/e2e`: exit 0, no output.
   - `go test -count=1 -timeout 2m -run 'UntilStormHits|KillGaps|StormSeed|StormFirstSeed' -v ./test/e2e/`: 12/12 PASS (`0.012s`).
   - In `/tmp/zgw-issue1-jitter-review2/repo`: `GATE_BASE=f97d830 GATE_ONLY=G0,G1,G2 scripts/gate.sh issue1-jitter`: `overall=pass` (`G2 comments pass` against `f97d830eaead71fd8547d24e7cadfcac2eaf31c1`).
4. **Loop script, synthetic count test, and G7:**
   - Synthetic check of `storm-loop.sh:106-114` with `runs=2`, `run1.log` (3 storms, 1 repeat), `run2.log` (5-miss arm, 4 repeats), and stale `run3.log` (2 storms, 1 repeat): `8 storms, 5 repeated`, stale log ignored, fifth miss not counted as a repeat.
   - `agent_work/chunks/issue1-jitter/storm-loop.sh 2 /tmp/zgw-issue1-jitter-review2/loop`: exit 0, `storm-loop: 2 passed, 0 failed of 2 runs; 4 storms, 0 repeated (no statement lost in flight)`. Seeds: run 1 `off-1` `1796172549167013297` (`08007:5`), `on-1` `1796172560401243344` (`08007:11`); run 2 `off-1` `1796172581077713487` (`08007:9`), `on-1` `1796172590646278930` (`08007:5`). `run1.log` logged `c12_tierr_test.go:296:` seed lines before each storm's result line. `docker ps -a` matched identically before and after.
   - `scripts/csv-assert.sh /tmp/zgw-issue1-jitter-review2/loop test/analysis/tierr-retry-storm/*.sql`: `ok: test/analysis/tierr-retry-storm/budget.sql over 4 runs`, `ok: test/analysis/tierr-retry-storm/conservation.sql over 4 runs`, `0 failures`.
5. **Live replay run:**
   - `MG_RETRY_STORM_SEED=1796172549167013297 MG_TIER_R=1 go test -count=1 -timeout 3m -v -run '^TestTierRRetryStorm$/^off$' ./test/e2e`: exit 0 (`15.695s`); logged `c12_tierr_test.go:296: off-1: kill gap seed 1796172549167013297; REPLAY: ...` before `29 kills, 4115 operations, 4113 ok, codes map[08007:2]; after the errors 983 of 983 ok`; `docker ps -a` matched identically before and after.
6. **Cleanup:** deleted `/tmp/zgw-issue1-jitter-review2/` and verified `git status` is clean.
