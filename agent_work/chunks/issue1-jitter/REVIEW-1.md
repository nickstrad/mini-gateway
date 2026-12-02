VERDICT: FAIL

## Findings

1. **MAJOR — `test/e2e/c12_stormguard_test.go:76-108,132-136` (and `agent_work/chunks/issue1-jitter/NOTES.md:91`): unit tests do not pin the 50 ms and 150 ms bounds**
   - **What is wrong:** `TestKillGapsStayWithinTheirBoundsAndReachBothEnds` checks each draw against `tierRRetryKillGapMin` and `tierRRetryKillGapMax` rather than `50 * time.Millisecond` and `150 * time.Millisecond`. `TestKillGapsAverageTheOldFixedGap` pins the literal `100 * time.Millisecond` mean but not the span. `TestKillGapsFollowSplitMix64` recomputes `span` and `want` from `tierRRetryKillGapMin` and `tierRRetryKillGapMax` instead of checking a fixed duration. Because every test reads the constants under test, any symmetric change to both constants escapes the entire suite — including narrowing them to 99–101 ms (collapsing jitter back to a ±1 ms metronome) or widening them to 20–180 ms. This also falsifies the table entry at `agent_work/chunks/issue1-jitter/NOTES.md:91` claiming `TestKillGapsStayWithinTheirBoundsAndReachBothEnds` proves every gap lies in `[50 ms, 150 ms]`.
   - **How I know:** In a scratch copy, mutating `tierRRetryKillGapMin`/`tierRRetryKillGapMax` to `20 * time.Millisecond`/`180 * time.Millisecond` (M2c) and to `99 * time.Millisecond`/`101 * time.Millisecond` (M2d) both passed all 10 unit tests (`go test -count=1 -run 'UntilStormHits|KillGaps|StormSeed|StormFirstSeed' ./test/e2e/`, exit 0).
   - **What a fix must achieve:** Pin the literal bounds `50 * time.Millisecond` and `150 * time.Millisecond` in `TestKillGapsStayWithinTheirBoundsAndReachBothEnds` (and pin the literal first gap `66524998 * time.Nanosecond` in `TestKillGapsFollowSplitMix64`) so any symmetric widening or narrowing of the constants fails `go test`.

2. **MINOR — `test/e2e/c12_stormguard_test.go:176-183`: `TestStormFirstSeedsDifferFromRunToRun` depends on the wall clock and a 1 µs sleep**
   - **What is wrong:** The test calls `time.Now().UnixNano()`, sleeps `time.Microsecond`, and calls `time.Now().UnixNano()` again, failing if both calls return the same value. `UnixNano()` reads the wall clock (`CLOCK_REALTIME` on Linux), not the monotonic clock.
   - **How likely to flake:** Near zero on Linux with high-resolution timers (kernel timer slack makes a 1 µs sleep wait tens of microseconds, so `a == b` would require an NTP/clock step backward matching the exact sleep duration or a frozen virtualized clock). On platforms or virtualized environments with coarser wall-clock granularity (for example Windows, where the default timer tick is 15.6 ms and `time.Now()` resolution can exceed 0.5 ms), a 1 µs sleep can finish within the same tick and fail frequently. In addition, the sleep adds no test coverage of `TestTierRRetryStorm`: the test calls `time.Now().UnixNano()` itself and only observes that `tierRStormFirstSeed("", clock)` returns `uint64(clock)`.
   - **What a fix must achieve:** Remove the `time.Now().UnixNano()` and `time.Sleep(time.Microsecond)` dependency from the unit test. Test `tierRStormFirstSeed("", clock)` with two distinct fixed clock integers (or inject a deterministic clock function into the arm-seed helper and verify two invocations consume two readings and return distinct seeds) so the test cannot flake on any clock resolution or NTP step.

3. **MINOR — `agent_work/chunks/issue1-jitter/storm-loop.sh:105-106`: summary globs all `run*.log` files in `<out-dir>`**
   - **What is wrong:** Lines 105–106 compute `storms` and `repeats` with `cat "$out"/run*.log`, whereas the run loop (lines 90–103) and per-run printout (lines 108–111) iterate `1..$runs`. Re-running the script into an existing `<out-dir>` with a smaller `<runs>` includes stale `run<k>.log` files (`k > runs`) in the `$storms` and `$repeats` totals while reporting `$passed`/`$failed` and per-run lines only for `1..$runs`.
   - **How I know:** Direct inspection of `agent_work/chunks/issue1-jitter/storm-loop.sh:90-111`.
   - **What a fix must achieve:** Aggregate `storms` and `repeats` over only `"$out/run$i.log"` for `i` in `1..$runs` (or clear/scope the logs to the current invocation).
   - **Note (not a fault against the builder):** On line 106, matching `storm [0-9]+ of [0-9]+: .*no statement lost in flight` follows the builder brief's exact instruction; on a passing run it equals the number of repeated storms, though on a failing arm where all 5 storms miss, storm 5 also logs that line without repeating, counting 5 instead of 4. On line 109, `; s/; REPLAY:.*//` in `sed` is a no-op because `grep -oE` has already dropped the `; REPLAY:` suffix.

## Mutation checks

All mutations were applied one at a time in a scratch clone (`/tmp/zgw-issue1-jitter-review1/repo`) of commit `92d8d64` against `test/e2e/c12_tierr_test.go`, running `go test -count=1 -timeout 1m -run 'UntilStormHits|KillGaps|StormSeed|StormFirstSeed' ./test/e2e/`.

| Mutation | Result | Failing unit tests |
| --- | --- | --- |
| M1: `(*killGaps).next()` returns fixed `100 * time.Millisecond` | Caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsRepeatForTheSameSeedAndDifferAcrossSeeds`, `TestKillGapsFollowSplitMix64`, `TestStormSeedsOfOneArmDiffer` |
| M2a: `tierRRetryKillGapMax = 160 * time.Millisecond` (50–160 ms, mean 105 ms) | Caught | `TestKillGapsAverageTheOldFixedGap` |
| M2b: `tierRRetryKillGapMin = 60ms`, `Max = 160ms` (mean 110 ms) | Caught | `TestKillGapsAverageTheOldFixedGap` |
| M2c: `tierRRetryKillGapMin = 20ms`, `Max = 180ms` (symmetric widening, mean 100 ms) | **Escaped** | none (Finding 1) |
| M2d: `tierRRetryKillGapMin = 99ms`, `Max = 101ms` (symmetric narrowing, mean 100 ms) | **Escaped** | none (Finding 1) |
| M2e: `next()` widens span to `160ms - min + 1` while constants stay 50–150 ms | Caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsAverageTheOldFixedGap`, `TestKillGapsFollowSplitMix64` |
| M2f: `next()` shifts output by `+10ms` (60–160 ms) while constants stay 50–150 ms | Caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsAverageTheOldFixedGap`, `TestKillGapsFollowSplitMix64` |
| M3: `newKillGaps(seed)` ignores `seed` (`state: 0`) | Caught | `TestKillGapsRepeatForTheSameSeedAndDifferAcrossSeeds`, `TestKillGapsFollowSplitMix64`, `TestStormSeedsOfOneArmDiffer` |
| M4a: `tierRStormSeed(first, n)` ignores `n` and returns `first` | Caught | `TestStormSeedsOfOneArmDiffer` |
| M4b: `TestTierRRetryStorm` passes `first` instead of `tierRStormSeed(first, n)` at line 292 | **Escaped** | none (Tier R call site; not exercised by unit tests) |
| M5a: `tierRStormFirstSeed` ignores `replay` argument | Caught | `TestStormFirstSeedTakesTheReplaySeed` |
| M5b: `TestTierRRetryStorm` ignores `os.Getenv(tierRStormSeedEnv)` at line 287 (keeping `os` used) | **Escaped** | none (Tier R call site; caught only by a live replay run) |
| M6: `(*tierRStorm).killer` sleeps constant `100 * time.Millisecond` (`_ = gaps; time.Sleep(100 * time.Millisecond)`) | **Escaped** | none |

**On M6 (and M4b / M5b):** No unit test can observe `(*tierRStorm).killer` sleeping a constant instead of `gaps.next()`, because `killer` opens a live Postgres superuser connection via `*RealEnv` and calls `time.Sleep` directly. M5b is caught by a live replay run (tested below); M4b would surface only on a live repeat; M6 is not caught even by live Tier R runs because backend kills are stochastic. In practice the residual risk on M6 is small: `killer` is 19 lines long, `gaps` is passed in from `tierRRetryRun` as `newKillGaps(seed)` and used on one line (`time.Sleep(gaps.next())` at `c12_tierr_test.go:182`), and Go's unused-variable check rejects simply dropping `gaps` without an explicit `_ = gaps`. `NOTES.md:98` states plainly that this link holds by construction rather than by test execution.

## What I ran

1. **Diff, scope, commits, repeat-loop invariance, and notes verification:**
   - `git log --format=fuller f97d830..92d8d64` and `git diff --stat f97d830..92d8d64`: 3 commits (`a3c7326`, `0296ec9`, `92d8d64`) touching only `test/e2e/c12_tierr_test.go`, `test/e2e/c12_stormguard_test.go`, `agent_work/INDEX.md`, `agent_work/chunks/issue1-jitter/storm-loop.sh`, and `agent_work/chunks/issue1-jitter/NOTES.md`. No product code touched; `untilStormHits`, `tierRRetryStorms`, every assertion in `tierRRetryStorm`, the kill query, timings, gateway options, and all three existing `TestUntilStormHits*` tests are unchanged.
   - Line-number check against `book/chapters/12-retry-policy.md:303,309,311` and `test/e2e/c12_tierr_test.go:274-276,292`: every reference in `NOTES.md` ("For the comments seat") matches.
2. **SplitMix64 vectors and modulo bias (Python independent computation):**
   - Seed `0` → `0xe220a8397b1dcdaf`, `0x6e789e6aa1b965f4`, `0x06c45d188009454f` (matches `TestKillGapsFollowSplitMix64`).
   - Seed `1234567` → `6457827717110365317`, `3203168211198807973`, `9817491932198370423` (matches `TestKillGapsFollowSplitMix64`).
   - `2^64 / 100000001`: quotient `184467438892`, remainder `42112724`, relative modulo bias `5.421e-12` (`< 10^-11` as claimed in `NOTES.md:50`), mean shift `-6.608e-5` ns.
3. **Static checks, unit tests, and gate G0/G1/G2:**
   - `go vet ./test/e2e/` and `gofmt -l test/e2e/`: clean (no output, exit 0).
   - `go test -count=1 -timeout 2m -run 'UntilStormHits|KillGaps|StormSeed|StormFirstSeed' -v ./test/e2e/`: 10/10 PASS (`0.018s`).
   - In `/tmp/zgw-issue1-jitter-review1/repo`: `GATE_BASE=f97d830 GATE_ONLY=G0,G1,G2 scripts/gate.sh issue1-jitter`: `overall=pass` (including `G2 comments pass` against baseline `f97d830`).
4. **3-run loop script, G7 CSV assertions, and container cleanup:**
   - `agent_work/chunks/issue1-jitter/storm-loop.sh 3 /tmp/zgw-issue1-jitter-review1/loop`: exit 0, `storm-loop: 3 passed, 0 failed of 3 runs; 6 storms, 0 repeated (no statement lost in flight)`. All 6 storms logged distinct seeds (`run 1: off-1 1796171354410805298, on-1 1796171362892897312`; `run 2: off-1 1796171378827499517, on-1 1796171387064806333`; `run 3: off-1 1796171405425741274, on-1 1796171413656540361`); `08007` lost-statement counts: `6/4`, `2/9`, `4/1`. `docker ps -a` before and after matched identically (all `mg-storm-loop-*` containers removed).
   - `scripts/csv-assert.sh /tmp/zgw-issue1-jitter-review1/loop test/analysis/tierr-retry-storm/*.sql`: `ok: budget.sql over 6 runs`, `ok: conservation.sql over 6 runs`, `0 failures`.
5. **Live replay and failure-path verification:**
   - Exact logged `REPLAY:` command from `run1.log` (adding `-timeout 3m`): `MG_RETRY_STORM_SEED=1796171354410805298 MG_TIER_R=1 go test -count=1 -timeout 3m -v -run '^TestTierRRetryStorm$/^off$' ./test/e2e` → exit 0 (`14.191s`); logged `c12_tierr_test.go:292: off-1: kill gap seed 1796171354410805298; REPLAY: ...` before running the storm; `28 kills, 4229 operations, 4223 ok, codes map[08007:6]`; container removed on exit.
   - `MG_RETRY_STORM_SEED=bad agent_work/chunks/issue1-jitter/storm-loop.sh 1 /tmp/zgw-issue1-jitter-review1/loop-fail`: exit 1, `storm-loop: 0 passed, 1 failed of 1 runs; 0 storms, 0 repeated`; both arms failed at `c12_tierr_test.go:289` (`MG_RETRY_STORM_SEED="bad" is not a seed: strconv.ParseUint: parsing "bad": invalid syntax`); all `mg-storm-loop-*` containers removed on exit.
6. **Cleanup:** deleted `/tmp/zgw-issue1-jitter-review1/` and verified `git status` is clean.
