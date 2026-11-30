# L4: soak

## First run (red)

- Command: `SOAK_MINUTES=20 RUN_DIR=/tmp/zgw-c14/soak scripts/soak.sh`
- Commit: `78cfdfb`; start 2026-11-29T23:42:12Z, end 2026-11-30T00:11:09Z, 1,736 s (budget about 35 min)
- Host load at start 1.38 / 1.65 / 1.84
- Part 1 (the real binary, 20 segments of 1 min, tenant window moving 0-3, 1-4, ..., 4-7): every segment's load run was ok,
  but the gateway's CSV run directory never finished: `histograms.csv` reached 997 MB and `metrics.csv` 77 MB, so the writer hit
  the 1 GiB default `obs.csv.max_bytes` about 12 minutes in and the run had no `run.csv`. Every segment was then invalid
  (`gateway-run-missing`), 14-soak.sql returned rows and the report printed `invalid` verdicts for benchmarks absent from the
  soak campaign. Cause: the soak ran the gateway with `obs.detail` true (per-tenant histograms) at the default 1 s publish:
  about 0.8 MB of cumulative histogram rows per flush. A flush-volume finding of the kind chunk 10's review recorded.
- Part 2: `TestSoakFleetSteadyStateLong` **passed** (375.0 s); soak.sh then ran `csv-assert.sh` over the root in whole-tree mode,
  which fails every scenario without a run in it (1 SQL file ran, 142 "no run" rows).
- Fixes (commit `b51d42d`): the soak's gateway publishes every 5 s with `obs.detail` false (both listed as departures); soak.sh
  runs `test/analysis/fleet-steady-state/*.sql` over the tier S root; the verdict and floor views list only benchmarks the
  campaign ran.

## Run after the fix (green)

- Command: the same, from a clean clone at `888a554` (`SOAK_MINUTES=20 RUN_DIR=/tmp/zgw-c14/soak2 scripts/soak.sh`)
- Start 2026-11-30T01:33:48Z, end 02:03:09Z, 1,761 s (budget about 35 min); host load at start 1.53 / 1.88 / 1.86
- Part 1: **green**. Calibration 3,721/s (stopped by rate); the load at 250 permille of it (930/s) over 32 connections,
  4 of the 8 tenants per 1-minute segment, the window moving every segment (tenants 0-3, 1-4, 2-5, 3-6, 4-7, 0-3, ...);
  20 of 20 segments valid, 1,113,999 requests answered; every gate check ok (`VERDICT: PASS ... over 20 runs`). The gateway's
  CSV run directory: 22 MB (publish every 5 s, `obs.detail` false). Levels at a third, two thirds and the end (less half a
  segment), against their tolerances:

  | Gauge | a | b | c | Tolerance |
  | --- | --- | --- | --- | --- |
  | process goroutines | 103 | 103 | 103 | 32 |
  | process heap_inuse_bytes | 6,610,944 | 6,414,336 | 6,774,784 | 18,380,800 |
  | process open_fds | 59 | 59 | 59 | 16 |
  | engine clients_connected | 32 | 32 | 32 | 8 |
  | engine database_open | 16 | 16 | 16 | 2 |
  | admission tenants | 4 | 4 | 4 | 4 |
  | admission fair_states | 0 | 0 | 3 | 4 |
  | admission active_tenants | 0 | 0 | 3 | 4 |
  | coalescer table_size | 0 | 0 | 4 | 64 |
  | coalescer no_share | 0 | 0 | 0 | 8 |

  Tenant queues removed over the soak: 32 (churn happened).
- Part 2: `TestSoakFleetSteadyStateLong` **passed** (379.6 s) and `test/analysis/fleet-steady-state/sizes.sql` passed over its runs.
