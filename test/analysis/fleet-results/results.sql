-- requires: workload.requests engine.requests_completed fakepg.statements
-- claim: fleet-results: through three instances (arm base) and direct to the database (arm direct) every operation of every tenant was served, none failed or was lost; the engines together completed exactly as many requests as the database executed client statements (every statement kind but the proxy's own reset, discard) when the same clients ran direct, same seed; both arms ran for every seed.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
SELECT run_id || ': ' || value || ' operations ' || outcome FROM final
WHERE component = 'workload' AND metric = 'requests' AND outcome IN ('error', 'connection-lost') AND value <> 0
UNION ALL
SELECT r.run_id || ': ' || t.tenant || ' was served nothing' FROM runs r CROSS JOIN (VALUES ('tenant0'), ('tenant1'), ('tenant2'), ('tenant3')) t(tenant)
LEFT JOIN final f ON f.run_id = r.run_id AND f.component = 'workload' AND f.metric = 'requests' AND f.outcome = 'ok' AND f.tenant = t.tenant
GROUP BY ALL HAVING coalesce(sum(f.value), 0) = 0
UNION ALL
(WITH s AS (
    SELECT r.run_id, r.seed, r.arm,
           coalesce(sum(f.value) FILTER (WHERE f.component = 'engine' AND f.metric = 'requests_completed'), 0) AS completed,
           sum(f.value) FILTER (WHERE f.component = 'fakepg' AND f.metric = 'statements' AND f.mode <> 'discard') AS executed
    FROM runs r LEFT JOIN final f ON f.run_id = r.run_id GROUP BY ALL
)
SELECT b.run_id || ': the engines completed ' || b.completed || ' requests, the database executed ' || coalesce(d.executed, -1) || ' client statements direct'
FROM s b JOIN s d ON d.seed = b.seed AND d.arm = 'direct' WHERE b.arm = 'base' AND b.completed IS DISTINCT FROM d.executed
UNION ALL
SELECT run_id || ': the engines completed nothing' FROM s WHERE arm = 'base' AND completed = 0
UNION ALL
SELECT 'seed ' || x.seed || ': no ' || a.arm || ' run' FROM (SELECT DISTINCT seed FROM runs) x CROSS JOIN (VALUES ('base'), ('direct')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM s WHERE s.seed = x.seed AND s.arm = a.arm))
UNION ALL
SELECT 'no base run of fleet-results' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-results' AND arm = 'base');
