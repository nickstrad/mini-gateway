-- requires: db.csv backends_peak; loadgen connect_failures, completed; pool open_plus_connecting_peak
-- Headline 1: per arm over valid runs, clients connected and refused, the peak of database backends Postgres saw (pg_stat_activity,
-- sampled every 100 ms), the pool's high-water mark and goodput; each count's spread over runs (0 expected).
SELECT e.arm, e.metric, e.runs_valid, e.med::BIGINT AS median, e.lo AS min, e.hi AS max, e.spread
FROM exact_stats e WHERE e.bench = 'b1' AND e.metric IN ('connected', 'refused_at_connect', 'backends_peak', 'pool_peak', 'goodput_per_s', 'ok')
ORDER BY e.metric, e.arm;
