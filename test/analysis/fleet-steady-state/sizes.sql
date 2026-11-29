-- requires: admission.tenants admission.fair_states admission.active_tenants admission.gate_states coalescer.no_share engine.clients_connected engine.timers_pending pool.open engine.retries_pending
-- claim: fleet-steady-state: under tenant churn (64 tenants, 4 active per one-second period) every size gauge, read at the three flushes the test adds half a second before each third of the run, levels off: its last step is within its tolerance (tenant queues, fairness states, active tenants and gate states 4; no-share keys 1; clients 8; engine timers 16; pool connections 1; retries pending 1) and it does not rise at both steps by more than that; the run has exactly those three points.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH tol(component, metric, tolerance) AS (VALUES ('admission', 'tenants', 4), ('admission', 'fair_states', 4), ('admission', 'active_tenants', 4),
    ('admission', 'gate_states', 4), ('coalescer', 'no_share', 1), ('engine', 'clients_connected', 8), ('engine', 'timers_pending', 16),
    ('pool', 'open', 1), ('engine', 'retries_pending', 1)
), pts AS (
    SELECT run_id, flush_seq, row_number() OVER (PARTITION BY run_id ORDER BY flush_seq) AS k
    FROM (SELECT DISTINCT run_id, flush_seq FROM metrics WHERE t_ns % 1000000000 = 500000000)
), npts AS (SELECT r.run_id, count(p.k) AS n FROM runs r LEFT JOIN pts p USING (run_id) GROUP BY ALL),
v AS (
    SELECT p.run_id, p.k, t.component, t.metric, t.tolerance, sum(m.value) AS value
    FROM pts p CROSS JOIN tol t LEFT JOIN metrics m ON m.run_id = p.run_id AND m.flush_seq = p.flush_seq AND m.component = t.component AND m.metric = t.metric
      AND m.tenant = '' AND m.outcome = '' AND m.reason = '' AND m.mode = ''
    GROUP BY ALL
), g AS (
    SELECT run_id, component, metric, tolerance, max(value) FILTER (WHERE k = 1) AS a, max(value) FILTER (WHERE k = 2) AS b,
           max(value) FILTER (WHERE k = 3) AS c, count(value) AS seen
    FROM v GROUP BY ALL
)
SELECT run_id || ': ' || n || ' sample flushes, want 3' FROM npts WHERE n <> 3
UNION ALL
SELECT run_id || ': ' || component || '.' || metric || ' missing at ' || (3 - seen) || ' of the sample flushes' FROM g WHERE seen <> 3
UNION ALL
SELECT run_id || ': ' || component || '.' || metric || ': ' || a || ', ' || b || ', ' || c || ': the last step is beyond the tolerance ' || tolerance
FROM g WHERE abs(c - b) > tolerance
UNION ALL
SELECT run_id || ': ' || component || '.' || metric || ' keeps growing: ' || a || ', ' || b || ', ' || c
FROM g WHERE c > a + tolerance AND c > b AND b > a)
UNION ALL
SELECT r.run_id || ': nothing served' FROM runs r LEFT JOIN final f ON f.run_id = r.run_id AND f.component = 'workload' AND f.metric = 'requests' AND f.outcome = 'ok'
GROUP BY ALL HAVING coalesce(sum(f.value), 0) = 0
UNION ALL
SELECT 'no run of fleet-steady-state' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-steady-state');
