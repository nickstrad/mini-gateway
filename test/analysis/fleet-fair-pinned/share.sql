-- requires: workload.requests
-- claim: fleet-fair-spread and fleet-fair-pinned: the heavy tenant (tenant3) served a smaller share of the fleet's replies when its connections were pinned to one instance than when spread, same seed.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH s AS (
    SELECT f.run_id, r.seed, r.scenario, sum(f.value) FILTER (WHERE f.tenant = 'tenant3') AS heavy, sum(f.value) AS total
    FROM final f JOIN runs r USING (run_id) WHERE f.component = 'workload' AND f.metric = 'requests' AND f.outcome = 'ok' AND f.tenant <> '' GROUP BY ALL
)
SELECT p.run_id || ': pinned share ' || p.heavy || '/' || p.total || ' not below spread ' || s.heavy || '/' || s.total
FROM s p JOIN s s ON s.seed = p.seed AND s.scenario = 'fleet-fair-spread' WHERE p.scenario = 'fleet-fair-pinned' AND p.heavy * s.total >= s.heavy * p.total
UNION ALL
SELECT run_id || ': nothing served' FROM s WHERE coalesce(heavy, 0) = 0)
UNION ALL
SELECT 'no run of fleet-fair-pinned' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-fair-pinned');
