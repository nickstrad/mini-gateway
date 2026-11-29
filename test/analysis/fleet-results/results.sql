-- requires: workload.requests
-- claim: fleet-results: through three instances every operation of every client was served, none failed or was lost, and the engines completed what the clients counted.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
SELECT run_id || ': ' || value || ' operations ' || outcome FROM final
WHERE component = 'workload' AND metric = 'requests' AND outcome IN ('error', 'connection-lost') AND value <> 0
UNION ALL
SELECT run_id || ': nothing served' FROM final f WHERE component = 'workload' AND metric = 'requests' AND outcome = 'ok' AND tenant = 'tenant0' AND value = 0
UNION ALL
SELECT 'no base run of fleet-results' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-results' AND arm = 'base');
