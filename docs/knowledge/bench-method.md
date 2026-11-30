# Benchmark method on vm-1: facts for a later campaign (chunk 14, 2026-11-29)

What a later benchmark run needs before it starts. The full record is
`agent_work/chunks/c14-bench/NOTES.md`; the evidence is under `agent_work/chunks/c14-bench/evidence/`.

## Running

- `make bench` is `scripts/bench.sh`. `BENCH_PHASE=pilot|main|soak`, `BENCH_ONLY=b1,b2h,b2z,b3,b4,b4s,b5`,
  `BENCH_REPS`, `BENCH_SCALE` (percent of the declared run lengths), `RUN_DIR`. The main phase refuses to start
  unless `test/analysis/bench/margins.csv` is committed and unchanged; its commit goes into every manifest row.
- The report alone over a finished campaign: `BENCH_REPORT=<campaign dir> scripts/bench.sh`.
- Reduce and pack a campaign: `BENCH_ARCHIVE=<file.tar.gz>` (or `scripts/bench-archive.sh <dir> <file>`);
  the report over the archive equals the report over the raw campaign.
- Needs Docker, DuckDB 1.5.x (`~/.local/bin/duckdb`), Go, `flock`.

## The lock and the load rule

- Every campaign holds `flock` on `/tmp/mini-gateway-bench.lock` for its whole length; the holder is written to
  `/tmp/mini-gateway-bench.lock.holder`. A second campaign waits and prints the holder.
- The driver (`test/bench/benchrun`) samples `/proc/stat` once a second and subtracts the CPU of its own
  processes: itself, the gateway, the load tool (`/proc/<pid>/stat`, then the exit `rusage`) and the Postgres
  container's cgroup v2 `cpu.stat` (`/sys/fs/cgroup/system.slice/docker-<id>.scope/cpu.stat`). Steal time is
  recorded apart and not counted as busy.
- A run starts only when the foreign CPU over the previous 10 s is at most 500 millicores; it waits up to 5 min,
  then the campaign stops. A run whose foreign CPU averages above 500 mc, or whose worst 10 s window is above
  1500 mc, is invalid (01-validity.sql).
- Another agent's tier R run on this box pushes foreign CPU to 1.3-2.9 cores: the gate stops the campaign
  rather than measuring beside it.

## The database

- The campaign starts its own `postgres:17` container (`zgw-c14-bench-pg`), max_connections 200,
  shared_buffers 32MB, ssl on, SCRAM, pg_stat_statements; gateway and direct arms connect to its bridge address
  (`docker inspect`), never the published port.
- Per run: TRUNCATE and re-seed `kv` (1,000 rows), `pg_stat_statements_reset()`, `pg_stat_reset()`, `CHECKPOINT`;
  a fresh gateway process.

## Numbers measured here (2026-11-29)

- Calibrated capacity of the full stack (kv point reads, 32 connections, pool 16, client TLS off, p99 bound 200 ms):
  3,000-4,650 requests/s on a quiet host; the same calibration right after other work gave 1,220/s. A 20 ms view
  statement (pool 16): 590-737/s (model 800/s).
- A/A floor of the pilot (10 interleaved runs per arm, |median A/A - median baseline| / baseline): b1 p50 0.8%,
  p99 2.1%; b2z p50 0.9%, p99 4.2%; b3 quiet-tenant p99 9.4%; b4 p50 15.3%, p99 4.2%; b4s reconnect p50 3.2%, p99 0.
  Per-run values spread far wider (b4 p50 1.1-4.3 ms over 10 runs); the floor is small because each number is a median
  of medians. The lease lab's 109% floor was a single-run p99 wait, not a median of runs.
- About 4% of pilot runs were invalid on foreign CPU (other agents' sessions); the main campaign lost 1 of 264 (a late
  burst). A run costs about 22 s on average; 12 reps of every arm of b1-b5 took about 105 min.
- Main campaign A/A floors (12 runs per arm): b2z p50 1.7%, p99 3.9%; b3 quiet p99 14.4% (timeout), 10.3% (control-law);
  b4 p50 9.1%, p99 14.9%; b4s reconnect p50 0, p99 2.7%.
- DuckDB over a raw campaign is too big for this host (3.9 GB of CSV for 264 runs filled 7.9 GB of memory): the report
  always reads the reduced campaign (193 MB), with `memory_limit` 2 GB and 2 threads.
- The gateway answers one request at a time per client connection (Postgres protocol), so an open-loop rate far above
  capacity needs many connections (b5 uses 512 for ten times a 590/s capacity), and N identical reads sent over fewer than
  N connections arrive in waves (b2h: 300 over 100 connections is three waves, not one burst).
- The driver's pg_stat_activity sampler is a superuser connection opened before the load, so it takes one of the 197
  non-reserved slots: the direct arm of headline 1 connects 196, not 197.
- Before `a74be6b` the engine's `requests_queued_peak` passed `queue_capacity` by one at an overflow: a push that evicted
  counted the newcomer before the evicted request was shed. Both recorded campaigns (main archive and the test fixture) hold
  257 of 256; `views.sql` `queue_gauge_measured_before_fix` lists them, and only they get the +1 in `09-overload.sql`.
- Benchmark SQL must fail closed. Three patterns hid missing evidence: an inner join drops a run whose rows are missing; a
  `NULL` comparison in `WHERE` is not true, so no violation row appears; a `GROUP BY` over measurements yields no group when
  every measurement is absent. Use LEFT JOINs from the manifest (or from a required-measurement table crossed with the runs),
  `IS DISTINCT FROM` or `(...) IS NOT FALSE`, and an explicit missing-input row. `bench_test.go`'s `failClosed` runs mutation
  cases in one DuckDB process, each in a rolled-back transaction, and checks the clean baseline first.
- DuckDB sniffs CSV quoting per glob: after a test rewrote one `db.csv` without quotes, every other file's values parsed as
  `"3"` and `try_cast` made them NULL. `views.sql` sets `quote` and `escape` for `db.csv`.
- `scripts/bench-provenance.sh <campaign> <margins>` checks the margins commit against git (it is a commit, it predates the
  first run, and it holds the margins file byte for byte); `bench.sh` runs it in every report.

## Commands

    BENCH_PHASE=pilot BENCH_MARGINS=test/analysis/bench/pilot-margins.csv scripts/bench.sh
    BENCH_REPS=12 RUN_DIR=/tmp/main BENCH_ARCHIVE=/tmp/main.tar.gz BENCH_EVIDENCE=/tmp/EVIDENCE.csv make bench
    SOAK_MINUTES=20 scripts/soak.sh
