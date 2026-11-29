-- requires: coalescer.flights_started engine.requests_completed
-- claim: fleet-hot-key-relaxed: the burst of identical reads, spread over N instances, started at most 1 x N flights (database reads) across the fleet; with the coalescer off the same seed completed more than that many reads, none shared.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH s AS (
    SELECT f.run_id, r.seed, r.arm, r.instances,
           sum(f.value) FILTER (WHERE f.component = 'coalescer' AND f.metric = 'flights_started') AS flights,
           sum(f.value) FILTER (WHERE f.component = 'engine' AND f.metric = 'requests_completed') AS done
    FROM final f JOIN runs r USING (run_id) GROUP BY ALL
)
SELECT run_id || ': ' || flights || ' flights over ' || instances || ' instances, above ' || (1 * instances) FROM s WHERE arm <> 'coalesce-off' AND (flights > 1 * instances OR flights < 1)
UNION ALL
SELECT run_id || ': the coalescer-off arm completed ' || done || ' reads, within the bound' FROM s WHERE arm = 'coalesce-off' AND done <= 1 * instances)
UNION ALL
SELECT 'no base run of fleet-hot-key-relaxed' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-hot-key-relaxed' AND arm = 'base');
