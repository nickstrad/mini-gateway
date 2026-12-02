# issue1-jitter — builder notes (GitHub issue #1 follow-up)

Brief: `/root/briefs/zgateway-p2-issue1-jitter.md`; ruling: `/root/briefs/zgateway-issue1-jitter-ruling-2026-12-01.md`
("Try jitter along with max attempts too"). Branch `work/issue1-jitter`, cut from main at `f97d830`.
Test-only change. No product code changed.

Commits:

- `a3c7326` `e2e: jitter the retry-storm kill gap from a logged seed` — `test/e2e/c12_tierr_test.go`,
  `test/e2e/c12_stormguard_test.go`.
- `0296ec9` `issue1: add the storm loop script` — `agent_work/chunks/issue1-jitter/storm-loop.sh`
  and its row in `agent_work/INDEX.md`.
- `92d8d64` `issue1: add the jitter notes`.
- Repair round (after `REVIEW-1.md`, FAIL): `a866102`, `65a00d7`, `6546300`, and the notes commit
  that adds "Repair round" below.

## What changed

In `test/e2e/c12_tierr_test.go`:

- `tierRRetryKillGap` (the fixed 100 ms) is gone. Two named bounds replace it:
  `tierRRetryKillGapMin = 50 * time.Millisecond`, `tierRRetryKillGapMax = 150 * time.Millisecond`.
  Their mean is the old 100 ms, so the mean kill rate is unchanged.
- `killGaps` (a SplitMix64 generator): `newKillGaps(seed)`, `next64()` (the raw 64-bit output),
  `next()` (one gap, uniform over [50 ms, 150 ms] at nanosecond resolution:
  `min + next64() % (max - min + 1 ns)`).
- `(*tierRStorm).killer` now takes a `*killGaps` and sleeps `gaps.next()` after each kill round,
  where it used to sleep `tierRRetryKillGap`. `tierRRetryRun` builds `newKillGaps(seed)` and passes
  it in. So the function the unit tests pin (`(*killGaps).next`) is the one the killer calls.
- `tierRStormSeed(first, n)`: the seed of storm `n` of an arm. Storm 1 uses `first` itself; storm
  `n+1` uses `splitMix(seed(n) ^ 0xd1b54a32d192ed03)`.
- `tierRStormFirstSeed(replay, clock)`: storm 1's seed. With `replay` empty (the default) it is the
  clock (`time.Now().UnixNano()` at the start of the arm). With `replay` set it is that decimal
  `uint64`; a malformed value is an error and fails the arm (`t.Fatal`).
- `tierRArmTry(getenv, clock, storm)`: one arm's seeds. It reads `MG_RETRY_STORM_SEED` through
  `getenv` and the clock once through `clock`, forms storm 1's seed with `tierRStormFirstSeed`, and
  returns the `try` function `untilStormHits` calls, which hands storm `n` the seed
  `tierRStormSeed(first, n)`. `TestTierRRetryStorm` calls it per arm with `os.Getenv` and
  `time.Now().UnixNano`; the unit tests call it with a fake environment and fixed clock readings.
- `MG_RETRY_STORM_SEED` (`tierRStormSeedEnv`): the replay knob, read per arm by `tierRArmTry`.
- `tierRRetryStorm` takes the storm's seed and, before running the storm, logs one line (below).
- Everything else of the storm is as it was: the kill query (`random() < 0.3`), the 3 s window, the
  12 clients, the timings, the gateway options. `untilStormHits`, its log lines, its error text,
  `tierRRetryStorms = 5` and every assertion of `tierRRetryStorm` are unchanged; the three
  `TestUntilStormHits*` tests pass unchanged.

## Decisions

1. **Generator: SplitMix64, written out in integer arithmetic** (`splitMix`, `(*killGaps).next64`).
   It is fully specified by its constants (Steele, Lea, Flood 2014; the reference `splitmix64.c` by
   Vigna), so the same seed gives the same sequence on any machine and any Go release. I did not use
   `math/rand/v2`: its `PCG`/`ChaCha8` sources are specified, but the documentation does not fix
   the output of `Rand` methods such as `Int64N` across releases. No global random source is used.
   `TestKillGapsFollowSplitMix64` pins the published reference outputs (seed 0 →
   `0xe220a8397b1dcdaf, 0x6e789e6aa1b965f4, 0x06c45d188009454f`; seed 1234567 →
   `6457827717110365317, 3203168211198807973, 9817491932198370423`) and the first gap of seed 0.
   The modulo maps 2^64 values onto 100,000,001 nanosecond values; its bias is below 10^-11 and
   does not matter here.
2. **Where seeds come from.** One integer per arm from the clock, storm 1 uses it, later storms
   derive theirs from it with a different SplitMix step (not the generator's own increment, so storm
   2's state is not a shifted copy of storm 1's stream). The two arms read the clock seconds apart,
   so `off-1` and `on-1` differ; within an arm the derivation gives five distinct seeds and five
   distinct gap sequences. Nothing else random was added.
3. **Replay path: the knob sets storm 1's seed.** A reader who wants the gaps of any logged storm
   (say `on-2`) sets `MG_RETRY_STORM_SEED` to that storm's seed and runs only that arm; the replay's
   storm 1 draws exactly those gaps. I chose this over "replay the run seed" because repeated storms
   happen only when earlier storms miss, which a replay cannot force; setting storm 1's seed reaches
   any logged storm directly. With the knob set and both arms run, both arms' storm 1 share that
   seed. That is deliberate for a replay; the REPLAY line names one arm with `-run`.
4. **Log line, before the storm.** Logged by `tierRRetryStorm` right after it forms the tag and
   before `tierRRetryRun`, so it is in the output whichever assertion later fails the storm. Form:

       <tag>: kill gap seed <seed>; REPLAY: MG_RETRY_STORM_SEED=<seed> MG_TIER_R=1 go test -count=1 -v -run '^TestTierRRetryStorm$/^<arm>$' ./test/e2e (needs Docker; storm 1 of the arm draws these gaps)

   Real example (full tier R run below):

       c12_tierr_test.go:292: off-1: kill gap seed 1796170418131273967; REPLAY: MG_RETRY_STORM_SEED=1796170418131273967 MG_TIER_R=1 go test -count=1 -v -run '^TestTierRRetryStorm$/^off$' ./test/e2e (needs Docker; storm 1 of the arm draws these gaps)
       c12_tierr_test.go:292: off-1: 27 kills, 4314 operations, 4310 ok, codes map[08007:4]; after the errors 989 of 989 ok

   After the repair round the arm's closure moved down four lines, so the log now names line
   `296` (from the repair's 2-run loop: `c12_tierr_test.go:296: off-1: kill gap seed
   1796172275040557255; REPLAY: …`).

   It follows the `REPLAY:` convention of the other `test/e2e` tests (a `REPLAY: go test …` line),
   with an environment variable in place of `-seed`, because `-seed` is the simulator's seed
   (`simtest.Seeds`) and means something else. `MG_TIER_R=1` alone is enough: `TestMain` starts
   its own Postgres container when no tier-R script runs it. `scripts/tier-r.sh` already prints
   `REPLAY:` lines of a failed test, so on a failure the seeds of that test's storms appear in its
   summary.
5. **Mean tolerance ±1 ms over 20,000 draws.** The standard deviation of a uniform 100 ms span is
   28.9 ms; of a mean of 20,000 draws, 0.2 ms, so ±1 ms is five of those. It cannot flake anyway: the
   seeds are fixed, so the draw is the same on every run.
6. **Repeated-storm seeds are proven on the derivation function**, not on a live repeat: no storm of
   this work repeated (below), and forcing a miss would need a test-only switch in the storm.

## Requirements and the tests that prove them

All in `test/e2e/c12_stormguard_test.go` (no Docker; part of every `go test`).

| Requirement | Test |
| --- | --- |
| every gap within the literals `50 * time.Millisecond` and `150 * time.Millisecond`; not degenerate (lowest ≤ 51 ms, highest ≥ 149 ms, also literals) over 20,000 draws for 5 seeds. The test does not read `tierRRetryKillGapMin`/`Max`, so a symmetric change of both constants (20–180 ms, 99–101 ms) fails it | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds` |
| bounds average 100 ms; mean of 20,000 draws within 100 ms ± 1 ms for 5 seeds | `TestKillGapsAverageTheOldFixedGap` |
| same seed → same sequence; different seeds → different sequences | `TestKillGapsRepeatForTheSameSeedAndDifferAcrossSeeds` |
| generator output fixed by its definition (reference SplitMix64 vectors); seed 0's first gap is the literal `66524998 * time.Nanosecond` | `TestKillGapsFollowSplitMix64` |
| storms of one arm: storm 1 uses the first seed; storms 1–5 have distinct seeds and distinct gap sequences | `TestStormSeedsOfOneArmDiffer` |
| replay knob yields the seed it was given; empty knob uses the clock; malformed knob is an error | `TestStormFirstSeedTakesTheReplaySeed` |
| by default seeds differ from run to run: without the replay variable storm 1's seed is the clock reading, read once per arm, so two readings give two seeds (fixed readings, no wall clock, no sleep) | `TestStormFirstSeedsDifferFromRunToRun`; also every one of the 42 storms below logged a different seed |
| the arm hands storm `n` the seed `tierRStormSeed(first, n)` (storms 1–5 of a scripted arm, through `untilStormHits`) | `TestStormSeedsReachEveryStormOfTheArm` |
| the arm reads `MG_RETRY_STORM_SEED` for storm 1; a malformed value is an error | `TestStormSeedsTakeTheReplayVariable` |
| the killer sleeps the drawn gaps | by construction: `killer` calls `gaps.next()` (`c12_tierr_test.go`, `killer`), the same method the tests pin |
| repeat loop unchanged | `TestUntilStormHitsRepeatsANoHitStorm`, `TestUntilStormHitsFailsWhenNoStormHits`, `TestUntilStormHitsStopsAtTheFirstHit`, unchanged and passing |

Tests first: the new tests were run against a stub (`next()` returning the old fixed 100 ms, seed
functions returning the first seed or 0) before the code. Results: bounds/ends FAIL (`gaps span only
[100ms, 100ms]`), same/different seeds FAIL, SplitMix64 vectors FAIL, storm seeds FAIL (`storms 1
and 2 share seed 0`), replay knob FAIL, run-to-run FAIL. `TestKillGapsAverageTheOldFixedGap`
passed against the stub, as it must: the fixed 100 ms gap has the right mean. The other tests are
what tell jitter from the metronome.

## Acceptance results

Load average before the 20-run loop: `4.88, 4.30, 4.08` (printed by the script; other projects
share the machine). Before the full tier R run: `0.55, 1.99, 3.74`. The loop and tier R ran one
after the other with nothing else of mine running.

1. `go test -count=1 -run 'UntilStormHits|KillGaps|StormSeed|StormFirstSeed' -v ./test/e2e/` →
   all 10 tests PASS, `ok … 0.014s`.
2. `agent_work/chunks/issue1-jitter/storm-loop.sh 20 /tmp/zgw-issue1-jitter/loop20` → exit 0:
   `storm-loop: 20 passed, 0 failed of 20 runs; 40 storms, 0 repeated (no statement lost in flight)`.
   **20 of 20 passed; no storm repeated** (every arm hit on its first storm). Statements lost in
   flight (`08007`) per storm, off/on per run:
   7/8, 9/5, 4/3, 3/9, 7/4, 9/6, 7/5, 8/6, 10/5, 5/5, 9/4, 11/4, 6/4, 7/11, 6/4, 7/5, 8/7, 7/6, 4/12, 5/6
   (min 3, max 12). Kills per storm 21–32. The script prints every storm's seed line; for example
   run 1: `off-1: kill gap seed 1796168775839405350`, `on-1: kill gap seed 1796168784293842903`.
   Earlier smoke runs of the script: 1 run, pass; and 1 run with
   `MG_RETRY_STORM_SEED=1796168689842184415`, pass, both arms logging that seed (the knob reaches the
   real test).
   Gate G7 over the loop's run directories:
   `scripts/csv-assert.sh /tmp/zgw-issue1-jitter/loop20 test/analysis/tierr-retry-storm/*.sql` →
   `ok: …/budget.sql over 40 runs`, `ok: …/conservation.sql over 40 runs`, `0 failures`. The change
   does not affect G7: it changes only when the killer fires, not what the gateway writes.
3. `RUN_DIR=/tmp/zgw-issue1-jitter/tierr-full scripts/tier-r.sh` → exit 0,
   `tier-r: 75 passed, 0 failed, 0 skipped`. Retry storm: `off-1` 27 kills, 4 lost; `on-1` 30 kills,
   7 lost; no repeat.
4. `scripts/ci-fast.sh` → exit 0, `gate: overall=pass` (G3 unit 226 s, race 137 s).
   `GATE_BASE=f97d830 GATE_ONLY=G0,G1,G2 scripts/gate.sh issue1-jitter` → exit 0, `overall=pass`;
   G2 `comments compared with baseline f97d830…` pass. Both write ignored or untracked gate output
   (`agent_work/ci/`, `agent_work/chunks/issue1-jitter/gate/`); I deleted both. Tests did not touch
   `agent_work/adversarial`. `git status` clean.
5. `go vet ./test/e2e/` clean; `gofmt -l test/e2e` prints nothing;
   `go test -short -count=1 -timeout 15m ./test/e2e/` → `ok … 45.949s`.

The jitter-on numbers for the ruling's point 4 (issue comment, not posted by me): 20 runs, 0 runs
needed a repeated storm, 40 storms all hit on the first try.

## Stated limits

- **What a replay reproduces:** the gap sequence of the logged storm, exactly (same seed, same
  SplitMix64 output, same gaps in nanoseconds). **What it cannot:** Postgres and the clients are
  real. Which backends `random() < 0.3` picks, what each client has in flight when a kill lands, how
  long each kill round's query takes (the gap is slept after the query, so wall-clock kill times
  drift by the query time), and the scheduler's sleep overshoot all differ from run to run. A replay
  gives the same rhythm of kills, not the same storm.
- A replay of a repeated storm (`on-2`) runs it as storm 1 of the arm; if that replay misses, its
  storm 2 draws a seed derived from the replayed seed, not the original run's storm 3.
- Clock seeds: two arms started in the same nanosecond would share storm 1's seed. They start
  seconds apart (each arm runs at least one 7 s storm), so this does not happen.
- No storm missed in 42 storms, so the miss rate with jitter is not measured beyond "low": 0 of 42
  here against 1 of 43 with the fixed gap (`issue1-storm-guard` notes). That is no evidence that
  jitter lowers the miss rate; the samples are far too small. The 5-storm bound still protects the
  arm.
- The mean gap is 100 ms, but the number of kill rounds in the 3 s window now varies a little from
  storm to storm (as before, each round also takes the kill query's own time).

## For the comments seat

- `test/e2e/c12_tierr_test.go:282-284`, the doc comment above `TestTierRRetryStorm`: still true. It
  says nothing about the gap; the seat may want to add that the gaps are jittered from a logged seed
  and replayable with `MG_RETRY_STORM_SEED`.
- `book/chapters/12-retry-policy.md:303`: "calls `pg_terminate_backend` on 30% of backend sessions
  every 100 ms for 3 seconds" is now inexact: the gap between kill rounds is drawn uniformly from
  50–150 ms (mean 100 ms) from a per-storm seed.
- `book/chapters/12-retry-policy.md:309` and `:311`: the transcript shows `c12_tierr_test.go:238:`
  and only the storm's result line. The log now reports line `296` (the arm's closure that calls
  `tierRRetryStorm`, a `t.Helper()`; it was `292` before the repair round), and each storm is preceded by its seed line. The new transcript looks like:

      === RUN   TestTierRRetryStorm/off
          c12_tierr_test.go:296: off-1: kill gap seed 1796170418131273967; REPLAY: MG_RETRY_STORM_SEED=1796170418131273967 MG_TIER_R=1 go test -count=1 -v -run '^TestTierRRetryStorm$/^off$' ./test/e2e (needs Docker; storm 1 of the arm draws these gaps)
          c12_tierr_test.go:296: off-1: 27 kills, 4314 operations, 4310 ok, codes map[08007:4]; after the errors 989 of 989 ok
      === RUN   TestTierRRetryStorm/on
          c12_tierr_test.go:296: on-1: kill gap seed 1796170426489865793; REPLAY: MG_RETRY_STORM_SEED=1796170426489865793 MG_TIER_R=1 go test -count=1 -v -run '^TestTierRRetryStorm$/^on$' ./test/e2e (needs Docker; storm 1 of the arm draws these gaps)
          c12_tierr_test.go:296: on-1: 30 kills, 4547 operations, 4540 ok, codes map[08007:7]; after the errors 1133 of 1133 ok

- `agent_work/chunks/issue1-storm-guard/NOTES.md` says the storm kills "every 100 ms"; it is a
  record of that earlier change and was left as it is.
- New identifiers without doc comments (per the builder rules): `tierRRetryKillGapMin`,
  `tierRRetryKillGapMax`, `splitMixGamma`, `stormSeedStep`, `tierRStormSeedEnv`, `splitMix`,
  `killGaps`, `newKillGaps`, `next64`, `next`, `tierRStormSeed`, `tierRStormFirstSeed`, `tierRArmTry`.

## Repair round

Review: `REVIEW-1.md` (Neon, FAIL, three findings). Brief: `/root/briefs/zgateway-p2-issue1-jitter-repair.md`.

- **Finding 1 (MAJOR): fixed** in `a866102`. Reproduced first: with the constants set to 20–180 ms
  (M2c) and to 99–101 ms (M2d) all 10 unit tests passed. Now
  `TestKillGapsStayWithinTheirBoundsAndReachBothEnds` checks every gap against the literals
  `50 * time.Millisecond` and `150 * time.Millisecond` and the reach against `51 ms` and `149 ms`,
  and `TestKillGapsFollowSplitMix64` pins seed 0's first gap as `66524998 * time.Nanosecond`. M2c
  and M2d now fail both tests (M2c: `seed 0 gap 5 is 25.071068ms, outside [50ms, 150ms]`; M2d:
  `seed 0: gaps span only [99.000017ms, 100.999897ms]`). The notes' table row is corrected.
- **Finding 2 (MINOR): fixed** in `65a00d7`. `TestStormFirstSeedsDifferFromRunToRun` no longer reads
  the wall clock or sleeps: it runs two scripted arms through `tierRArmTry` with a fake clock that
  returns two fixed readings, and checks the clock was read once per arm, storm 1 of each arm used
  its reading, and the two seeds differ.
- **Finding 3 (MINOR): fixed** in `6546300`. `storm-loop.sh` counts storms and repeats over
  `run1.log..run<runs>.log` only; repeats are the lines that say `; repeating` (the fifth miss of a
  failing arm is not a repeat); the no-op `s/; REPLAY:.*//` is gone. Checked on hand-made logs
  (two runs plus a stale `run3.log`, one arm with five misses): `7 storms, 5 repeated`, the stale
  log ignored.
- **M4b, M5b: closed** in `65a00d7` with one helper, `tierRArmTry`, which both the arm and the unit
  tests call. The per-storm derivation and the environment lookup moved from the arm's closure into
  it, so the reviewer's two call-site mutations now live in the helper and fail:
  `TestStormSeedsReachEveryStormOfTheArm` (M4b), `TestStormSeedsTakeTheReplayVariable` (M5b).
  What still escapes is a deliberate rewrite of the arm's call site: passing a function other than
  `os.Getenv` (M5c below) or ignoring the `seed` argument inside the storm closure (M4c below).
  The call site is now two arguments and a one-line closure.
- **M6: stays as it is.** Catching a killer that sleeps a constant needs the killer's loop taken
  apart (an injected sleep or clock), which is restructuring the storm; the brief rules that out.
  The link is one line, `time.Sleep(gaps.next())`, and Go rejects an unused `gaps` without `_ =`.

Mutations after the fix (`go test -count=1 -timeout 2m -run 'UntilStormHits|KillGaps|StormSeed|StormFirstSeed' -v ./test/e2e/`,
each applied to `test/e2e/c12_tierr_test.go` in the worktree, run, restored):

| Mutation | Result | Failing tests |
| --- | --- | --- |
| M1 `next()` returns a fixed 100 ms | caught | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsRepeatForTheSameSeedAndDifferAcrossSeeds`, `TestKillGapsFollowSplitMix64`, `TestStormSeedsOfOneArmDiffer` |
| M2a max 160 ms | caught | `…StayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsAverageTheOldFixedGap`, `TestKillGapsFollowSplitMix64` |
| M2b 60–160 ms | caught | same three |
| M2c 20–180 ms | caught (was escaped) | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsFollowSplitMix64` |
| M2d 99–101 ms | caught (was escaped) | `TestKillGapsStayWithinTheirBoundsAndReachBothEnds`, `TestKillGapsFollowSplitMix64` |
| M2e span to 160 ms in `next()` | caught | `…StayWithinTheirBoundsAndReachBothEnds`, `…AverageTheOldFixedGap`, `…FollowSplitMix64` |
| M2f `next()` shifted +10 ms | caught | same three |
| M3 `newKillGaps` ignores the seed | caught | `…RepeatForTheSameSeedAndDifferAcrossSeeds`, `…FollowSplitMix64`, `TestStormSeedsOfOneArmDiffer` |
| M4a `tierRStormSeed` ignores `n` | caught | `TestStormSeedsOfOneArmDiffer`, `TestStormSeedsReachEveryStormOfTheArm` |
| M4b the arm hands every storm `first` (now inside `tierRArmTry`) | caught (was escaped) | `TestStormSeedsReachEveryStormOfTheArm` |
| M4c the storm closure in `TestTierRRetryStorm` ignores its `seed` | escaped | none: a deliberate call-site rewrite (above) |
| M5a `tierRStormFirstSeed` ignores `replay` | caught | `TestStormFirstSeedTakesTheReplaySeed`, `TestStormSeedsTakeTheReplayVariable` |
| M5b the arm ignores `MG_RETRY_STORM_SEED` (now inside `tierRArmTry`) | caught (was escaped) | `TestStormSeedsTakeTheReplayVariable` |
| M5c `TestTierRRetryStorm` passes a getenv that returns `""` | escaped | none: a deliberate call-site rewrite (above) |
| M5d `tierRArmTry` ignores the clock (seed 0) | caught | `TestStormFirstSeedsDifferFromRunToRun`, `TestStormSeedsReachEveryStormOfTheArm` |
| M6 killer sleeps a constant 100 ms | escaped | none (above) |

Tests first: the three new arm tests were run against a stub `tierRArmTry` that ignored `getenv`
and handed every storm `first`: `TestStormSeedsReachEveryStormOfTheArm` and
`TestStormSeedsTakeTheReplayVariable` failed; `TestStormFirstSeedsDifferFromRunToRun` passed,
since the stub still used the clock (M5d is the mutation that fails it).

Checks after the repair (load average before the loop `3.16, 5.18, 5.10`):

- `go vet ./test/e2e/` clean; `gofmt -l test/e2e` prints nothing.
- `go test -count=1 -timeout 2m -run 'UntilStormHits|KillGaps|StormSeed|StormFirstSeed' -v ./test/e2e/` → 12 tests PASS.
- `go test -short -count=1 -timeout 15m ./test/e2e/` → `ok … 40.786s`.
- `GATE_BASE=f97d830 GATE_ONLY=G0,G1,G2 scripts/gate.sh issue1-jitter` → `overall=pass` (G2 comments
  pass); its `gate/` output deleted.
- `agent_work/chunks/issue1-jitter/storm-loop.sh 2 /tmp/zgw-issue1-jitter/loop2` → exit 0,
  `2 passed, 0 failed of 2 runs; 4 storms, 0 repeated`; lost statements off/on `7/4`, `6/4`; no
  `mg-storm-loop-*` container left. The 20-run loop and full tier R were not rerun (the
  orchestrator runs acceptance after the second review).

## Commands

    export PATH=/usr/local/go/bin:/root/.local/bin:$PATH
    go test -count=1 -timeout 2m -run 'UntilStormHits|KillGaps|StormSeed|StormFirstSeed' -v ./test/e2e/
    agent_work/chunks/issue1-jitter/storm-loop.sh 20 /tmp/<dir>
    scripts/csv-assert.sh /tmp/<dir> test/analysis/tierr-retry-storm/*.sql
    MG_RETRY_STORM_SEED=<seed> MG_TIER_R=1 go test -count=1 -timeout 10m -v -run '^TestTierRRetryStorm$/^<arm>$' ./test/e2e
