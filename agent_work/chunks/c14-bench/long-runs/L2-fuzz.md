# L2: timed fuzzing

- Command: `FUZZ_SECONDS=60 FUZZ_REPORT=<tsv> scripts/fuzz.sh` (every target)
- Commit: `16020c1`; start 2026-11-29T21:45:24Z, end 22:10:50Z, 1,526 s (budget about 30 min)
- Host load at start 1.89 / 2.38 / 3.31, at end 5.76 / 5.60 / 5.15 (the fuzzers use every core)
- Result: **green**: 24 targets, 60 s each; 23 fuzz, 1 seed sweep below the 100/s floor (`internal/sim/world`
  `FuzzWorldSchedule`, 77/s), 0 retried, no crasher. The rates table is `L2-fuzz.tsv`.
