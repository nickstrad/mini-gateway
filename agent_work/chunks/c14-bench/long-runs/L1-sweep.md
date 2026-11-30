# L1: sweep at 200 seeds, then its CSV assertions

- Command: `SWEEP_SEED_BASE=10001 RUN_DIR=/tmp/zgw-c14/sweep scripts/sweep.sh -seeds 200`, then
  `scripts/csv-assert.sh /tmp/zgw-c14/sweep`. The brief wrote `DST_SEED_BASE=<base>`; `sweep.sh` sets `DST_SEED_BASE` from its
  own `SWEEP_SEED_BASE` (default 1), so the base is given there: seeds 10001-10200, past the gate's 1-200.
- Commit: `16020c1` (sweep) / `78cfdfb` (csv-assert started after it); sweep 2026-11-29T22:10:50Z-22:34:43Z, 1,433 s (budget about
  45 min); csv-assert 22:34:43Z-23:42:08Z, 4,045 s (budget about 40 min; the gate's G7 took 4,305 s at chunk 13).
- Host load at the sweep's start 5.76 (the fuzzers had just ended), at its end 3.61; at the end of csv-assert 1.38.
- Sweep: **green**, "10577 seed runs passed, 0 failures" over 155 scenario lines (every `^TestScenario` test, pinned seeds plus
  200 consecutive seeds where the scenario does not cap them). Disk: 6.7 GB of run directories, 5,894 with `run.csv`, deleted
  after the summary.
- csv-assert: **280 SQL files passed** over those 5,894 run directories; its 20 failures are all "scenario tierr-... has SQL files
  but no run", the 20 tier R scenarios that have no run in a sweep root (the gate passes the sweep's and tier R's roots
  together; tier R's 37 files pass over this chunk's tier R run, `tier-r.md`). No assertion over a tier S run failed.
