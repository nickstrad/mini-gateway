-- requires: pool.open_plus_connecting fleet.backend_connections fleet.pool_share engine.requests_shed workload.requests
-- claim: fleet-kill: in every flush the pools of all instances together hold at most fleet.backend_connections open or connecting; every instance's pool cap is its share; with one instance killed (arm base) the survivors shed requests and the kill cut requests (lost or crossed connections); base and control ran for every seed.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH f AS (
    SELECT m.run_id, m.flush_seq, sum(m.value) FILTER (WHERE m.component = 'pool' AND m.metric = 'open_plus_connecting') AS used,
           max(m.value) FILTER (WHERE m.component = 'fleet' AND m.metric = 'backend_connections') AS budget
    FROM metrics m JOIN runs r USING (run_id) WHERE r.arm = 'base' GROUP BY m.run_id, m.flush_seq
)
SELECT run_id || ': flush ' || flush_seq || ': ' || used || ' database connections open or connecting over the fleet, budget ' || budget
FROM f WHERE used > budget OR budget IS NULL)
UNION ALL
SELECT m.run_id || ': ' || m.instance || ' pool capacity ' || m.value || ', its share ' || s.value
FROM final m JOIN final s ON s.run_id = m.run_id AND s.instance = m.instance AND s.component = 'fleet' AND s.metric = 'pool_share'
JOIN runs r ON r.run_id = m.run_id
WHERE m.component = 'pool' AND m.metric = 'capacity' AND m.value <> s.value
UNION ALL
SELECT r.run_id || ': the survivors shed nothing' FROM runs r
LEFT JOIN final f ON f.run_id = r.run_id AND f.component = 'engine' AND f.metric = 'requests_shed' AND f.instance <> 'sim-3'
WHERE r.arm = 'base' GROUP BY r.run_id HAVING coalesce(sum(f.value), 0) = 0
UNION ALL
SELECT r.run_id || ': no request was cut at the kill' FROM runs r
LEFT JOIN final f ON f.run_id = r.run_id AND f.component = 'workload'
  AND ((f.metric = 'requests' AND f.outcome = 'connection-lost') OR (f.metric = 'errors_by_code' AND f.reason = 'crossed'))
WHERE r.arm = 'base' GROUP BY r.run_id HAVING coalesce(sum(f.value), 0) = 0
UNION ALL
SELECT 'seed ' || x.seed || ': no ' || a.arm || ' run of fleet-kill' FROM (SELECT DISTINCT seed FROM runs) x CROSS JOIN (VALUES ('base'), ('control')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM runs r WHERE r.seed = x.seed AND r.arm = a.arm)
UNION ALL
SELECT 'no base run of fleet-kill' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-kill' AND arm = 'base')
UNION ALL
SELECT 'no control run of fleet-kill' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-kill' AND arm = 'control');
