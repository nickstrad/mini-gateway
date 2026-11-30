# Benchmark method on vm-1: facts for a later campaign (chunk 14, 2026-11-29)

Operational facts needed before starting a benchmark run on this host. The full record lives in
`agent_work/chunks/c14-bench/NOTES.md`; the committed evidence pack is under
`agent_work/chunks/c14-bench/evidence/`.

## Running

- `make bench` invokes `scripts/bench.sh`. Key variables: `BENCH_PHASE=pilot|main|soak`,
  `BENCH_ONLY=b1,b2h,b2z,b3,b4,b4s,b5`, `BENCH_REPS`, `BENCH_SCALE` (percentage of declared run
  lengths), and `RUN_DIR`. The `main` phase refuses to start unless `test/analysis/bench/margins.csv`
  is tracked and unmodified in git; its commit SHA is written into every manifest row.
- Regenerate the report alone over a finished campaign directory:
  `BENCH_REPORT=<campaign dir> scripts/bench.sh`.
- Reduce and pack a campaign: `BENCH_ARCHIVE=<file.tar.gz>` (or
  `scripts/bench-archive.sh <dir> <file>`). The report over the reduced archive matches the report
  over the raw campaign.
- Required tools: Docker, DuckDB 1.5.x (`~/.local/bin/duckdb`), Go, and `flock`.

## The lock and the foreign-CPU rule

- Every campaign holds an exclusive `flock` on `/tmp/mini-gateway-bench.lock` for its full duration
  and writes its holder identity to `/tmp/mini-gateway-bench.lock.holder`. A second campaign waits
  and prints the holder.
- The driver (`test/bench/benchrun`) samples `/proc/stat` once per second and subtracts the CPU of
  its own processes: itself, the gateway, the load tool (`/proc/<pid>/stat`, then exit `rusage`),
  and the Postgres container's cgroup v2 `cpu.stat`
  (`/sys/fs/cgroup/system.slice/docker-<id>.scope/cpu.stat`). Steal time is recorded separately and
  not counted as busy.
- A run starts only when foreign CPU over the previous 10 s averages at most 500 millicores; the
  driver waits up to 5 minutes before stopping the campaign. Any run whose foreign CPU averages
  above 500 mc, or whose worst 10 s window exceeds 1,500 mc, is marked invalid by `01-validity.sql`.
- A concurrent tier R test run on this host pushes foreign CPU to 1.3–2.9 cores, so the load gate
  stops the campaign rather than measuring alongside it.

## The database

- The campaign starts its own `postgres:17` container (`zgw-c14-bench-pg`) with `max_connections=200`,
  `shared_buffers=32MB`, `ssl=on`, SCRAM authentication, and `pg_stat_statements`. Both gateway and
  direct arms connect to the container's Docker bridge address (`docker inspect`), never the
  published loopback port.
- Between runs, the driver runs `TRUNCATE` and re-seeds `kv` (1,000 rows), calls
  `pg_stat_statements_reset()` and `pg_stat_reset()`, runs `CHECKPOINT`, and starts a fresh gateway
  process.

## Numbers measured here (2026-11-29)

- Calibrated capacity of the full stack (`kv` point reads, 32 connections, pool 16, client TLS off,
  p99 bound 200 ms): 3,000–4,650 requests/s on a quiet host; the same calibration immediately after
  heavy host work gave 1,220/s. A 20 ms view statement (pool 16): 590–737/s (model 800/s).
- Pilot A/A floors (10 interleaved runs per arm, `|median A/A - median baseline| / baseline`): `b1`
  p50 0.8%, p99 2.1%; `b2z` p50 0.9%, p99 4.2%; `b3` quiet-tenant p99 9.4%; `b4` p50 15.3%,
  p99 4.2%; `b4s` reconnect p50 3.2%, p99 0%. Individual runs spread much wider (`b4` p50
  1.1–4.3 ms across 10 runs); the floor stays small because each metric is a median across runs of
  per-run window medians. The lease lab's 109% floor was a single-run p99 wait, not a median of runs.
- About 4% of pilot runs were invalid on foreign CPU (concurrent sessions on the host); the main
  campaign lost 1 of 264 runs (a late burst). Each run takes about 22 s on average; 12 repetitions
  of every arm across `b1`–`b5` took about 105 minutes.
- Main campaign A/A floors (12 runs per arm): `b2z` p50 1.7%, p99 3.9%; `b3` quiet p99 14.4%
  (`timeout`), 10.3% (`control-law`); `b4` p50 9.1%, p99 14.9%; `b4s` reconnect p50 0%, p99 2.7%.
- Running DuckDB over a raw campaign exceeds this host's memory (3.9 GB of CSV across 264 runs
  filled 7.9 GB of RAM). The report always reads the reduced archive (193 MB), with DuckDB capped at
  `memory_limit = '2GB'` and 2 threads.
- Because the Postgres wire protocol serves one request at a time per client connection, an
  open-loop rate far above capacity needs many connections (`b5` uses 512 connections for 10× a
  590/s capacity), and `N` identical reads sent over fewer than `N` connections arrive in waves
  (`b2h`: 300 reads over 100 connections arrive as three waves, not one burst).
- The driver's `pg_stat_activity` sampler opens one superuser connection before load starts, using
  one of the 197 non-reserved slots: the direct arm of Headline 1 therefore connects 196 clients,
  not 197.
- Before `a74be6b`, the engine's `requests_queued_peak` passed `queue_capacity` by one on an
  overflow eviction because the incoming request was counted before the evicted request was shed.
  Both pre-fix recorded campaigns (the main archive and the test fixture) hold 257 of 256;
  `views.sql`'s `queue_gauge_measured_before_fix` restricts the +1 allowance in `09-overload.sql`
  strictly to those two archives.
- Benchmark SQL must fail closed. Three SQL patterns hide missing evidence: an inner join drops a
  run whose rows are missing; a `NULL` comparison in `WHERE` evaluates unknown, omitting violation
  rows; and a `GROUP BY` over measurements emits no group when all measurements are absent. Use
  `LEFT JOIN` from the manifest (or a required-measurement relation crossed with runs), `IS DISTINCT
  FROM` or `(...) IS NOT FALSE`, and an explicit missing-input row. `bench_test.go`'s `failClosed`
  helper runs mutation cases in one DuckDB process, each inside a rolled-back transaction, after
  checking the clean baseline first.
- DuckDB sniffs CSV quoting per glob: rewriting one `db.csv` without quotes caused every other
  file's values to parse as `"3"`, which `try_cast` turned into `NULL`. `views.sql` explicitly sets
  `quote` and `escape` for `db.csv`.
- `scripts/bench-provenance.sh <campaign> <margins>` verifies the margins commit against git (that
  it is a real commit, predates the first run, and matches the margins file byte for byte);
  `scripts/bench.sh` runs it in every report.

## Commands

    BENCH_PHASE=pilot BENCH_MARGINS=test/analysis/bench/pilot-margins.csv scripts/bench.sh
    BENCH_REPS=12 RUN_DIR=/tmp/main BENCH_ARCHIVE=/tmp/main.tar.gz BENCH_EVIDENCE=/tmp/EVIDENCE.csv make bench
    SOAK_MINUTES=20 scripts/soak.sh
