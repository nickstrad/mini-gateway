-- requires: pool.dials fleet.connect_rate_share
-- claim: fleet-cold-start: between two flushes one second apart the fleet dialled at most N x (rate share + 1) (each instance's limiter allows one dial per 1/rate plus its first slot); the undivided arm of the same seed dialled more.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH d AS (
    SELECT run_id, flush_seq, instance, value - coalesce(lag(value) OVER (PARTITION BY run_id, instance ORDER BY flush_seq), 0) AS dials
    FROM metrics WHERE component = 'pool' AND metric = 'dials'
), w AS (
    SELECT d.run_id, d.flush_seq, sum(d.dials) AS dials FROM d GROUP BY ALL
), b AS (
    SELECT f.run_id, r.seed, r.arm, sum(f.value) FILTER (WHERE f.metric = 'connect_rate_share') AS rate, count(*) FILTER (WHERE f.metric = 'connect_rate_share') AS n
    FROM final f JOIN runs r USING (run_id) WHERE f.component = 'fleet' GROUP BY ALL
), base AS (SELECT * FROM b WHERE arm = 'base')
SELECT w.run_id || ': flush ' || w.flush_seq || ': ' || w.dials || ' fleet dials in one second, above ' || (base.rate + base.n)
FROM w JOIN base USING (run_id) WHERE w.dials > base.rate + base.n
UNION ALL
SELECT base.run_id || ': the undivided arm of seed ' || base.seed || ' never dialled above ' || (base.rate + base.n) || ' in a second'
FROM base WHERE NOT EXISTS (SELECT 1 FROM w JOIN runs u USING (run_id) WHERE u.arm = 'undivided' AND u.seed = base.seed AND w.dials > base.rate + base.n))
UNION ALL
SELECT 'no base run of fleet-cold-start' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-cold-start' AND arm = 'base');
