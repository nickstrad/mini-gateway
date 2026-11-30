# L3: -race long

- Command: `RACE_COUNT=5 RACE_REPORT=<tsv> scripts/race-long.sh` (the patterns of `tools/lint-rules/race-packages.txt`)
- Commit: `16020c1`; start 2026-11-29T21:37:21Z, end 21:45:24Z, 483 s (budget about 25 min)
- Host load at start 1.48 / 1.94 / 3.58, at end 1.89 / 2.38 / 3.31
- Result: **red, 10 packages passed, 1 failed** (`L3-race.tsv`)
- The failure: `./internal/loadgen/live` `TestCalibrationAgainstTheFakeFindsItsCapacityWithinOneStep`:
  "fake capacity 200/s, calibration found 117/s (factor 1400)". A wall-clock test of this chunk: under `-race -count=5` beside the
  other packages the fake's replies came late enough that the step at 164/s failed. Reported, and fixed in this chunk's own test
  (commit after this run): the live test is now `TestCalibrationAgainstTheFakeStaysWithinItsCapacityAndWritesItsFile` and checks
  that the capacity is between the start rate and the fake's capacity; the "found within one step" property is held by the
  deterministic `TestCalibrationFindsTheServersCapacityWithinOneStep` (sans-I/O server, `internal/loadgen`). The same kind of
  wall-clock assertion in `cmd/loadgen` `TestTheSummaryJSONAndTheRunNamesAreWritten` now states a 2 s late threshold.
- Re-check of the fixed package after the long runs: see "After the fix" below.

## After the fix

`go test -race -count=5 -timeout 20m ./internal/loadgen/live/ ./cmd/loadgen/` at `cb55672`, 2026-11-30 03:25Z, host idle:
both packages pass (115.5 s and 65.0 s). The whole race list also passed once in `make test` at `888a554` (G3 race, 60 s).
