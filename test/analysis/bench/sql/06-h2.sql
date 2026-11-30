-- requires: db.csv calls_bench_hot, calls_bench_kv (pg_stat_statements calls); loadgen sent, completed; 04-verdict.sql rows of b2z
-- Headline 2: database reads for one burst of identical reads per arm, exact per run; under Zipf, database reads as a share of
-- answered reads per arm; then the timed verdicts.
SELECT 'hot-key' AS part, e.arm, e.metric, e.runs_valid, e.med::BIGINT AS median, e.lo AS min, e.hi AS max, e.spread
FROM exact_stats e WHERE e.bench = 'b2h' AND e.metric IN ('hot_reads', 'requests', 'ok')
UNION ALL
SELECT 'zipf', e.arm, e.metric, e.runs_valid, e.med::BIGINT, e.lo, e.hi, e.spread
FROM exact_stats e WHERE e.bench = 'b2z' AND e.metric IN ('zipf_reads', 'read_share_ppm', 'ok', 'goodput_per_s')
ORDER BY part, metric, arm;
