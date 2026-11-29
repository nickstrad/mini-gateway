-- requires: workload.requests
-- claim: fleet-fair: the heavy tenant (tenant3) served a smaller share of the fleet's replies when its connections were pinned to one instance (arm pinned) than when spread over all instances (arm base), same seed; both arms ran for every seed.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH s AS (
    SELECT r.run_id, r.seed, r.arm,
           coalesce(sum(f.value) FILTER (WHERE f.tenant = 'tenant3'), 0) AS heavy, coalesce(sum(f.value), 0) AS total
    FROM runs r LEFT JOIN final f ON f.run_id = r.run_id AND f.component = 'workload' AND f.metric = 'requests' AND f.outcome = 'ok' AND f.tenant <> ''
    GROUP BY ALL
)
SELECT p.run_id || ': pinned share ' || p.heavy || '/' || p.total || ' not below spread ' || b.heavy || '/' || b.total
FROM s p JOIN s b ON b.seed = p.seed AND b.arm = 'base' WHERE p.arm = 'pinned' AND p.heavy * b.total >= b.heavy * p.total
UNION ALL
SELECT run_id || ': the heavy tenant was served nothing' FROM s WHERE heavy = 0
UNION ALL
SELECT 'seed ' || x.seed || ': no ' || a.arm || ' run' FROM (SELECT DISTINCT seed FROM runs) x CROSS JOIN (VALUES ('base'), ('pinned')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM s WHERE s.seed = x.seed AND s.arm = a.arm))
UNION ALL
SELECT 'no run of fleet-fair' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-fair');
