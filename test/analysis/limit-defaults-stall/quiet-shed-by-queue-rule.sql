-- requires: workload.requests workload.intended
-- claim: limit-defaults-stall: under the binary's default configuration (queue.interval 100ms, limit.threshold 100ms, limit.min_interval 100ms, pool.connections 4, dial rate 10/s, coalesce auto and strict, retry off; two harness overrides act outside the stall: pool.idle_timeout 5s instead of 3m, only in the drain after the run, and limits.max_startup 512 instead of 128, only at the connect storm at t = 0), B (tenant1) completes every request it intended and is never shed (53M01) through a 50ms stall, with the flood (short-adaptive) and alone (short-alone); through a 200ms stall the queue rule sheds B in every arm (long-adaptive, long-static, long-alone): a stall longer than queue.interval is not survived by the shipped defaults, with or without the adaptive limit.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
(WITH q AS (
    SELECT r.run_id, r.arm,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'requests' AND f.outcome = 'ok'), 0) AS ok,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'intended'), 0) AS intended,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'errors_by_code' AND f.reason = '53M01'), 0) AS shed
    FROM runs r JOIN final f USING (run_id)
    WHERE r.scenario = 'limit-defaults-stall' AND f.component = 'workload' AND f.tenant = 'tenant1'
    GROUP BY r.run_id, r.arm
)
SELECT run_id || ': B ' || ok || ' ok of ' || intended || ', ' || shed || ' shed 53M01'
FROM q
WHERE intended < 1 OR (arm LIKE 'short-%' AND (ok <> intended OR shed <> 0)) OR (arm LIKE 'long-%' AND (shed < 1 OR ok = intended)))
UNION ALL
SELECT 'no run of limit-defaults-stall' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'limit-defaults-stall')
UNION ALL
SELECT 'seed ' || s.seed || ': no ' || a.arm || ' run of limit-defaults-stall'
FROM (SELECT DISTINCT seed FROM runs WHERE scenario = 'limit-defaults-stall') s
CROSS JOIN (VALUES ('short-adaptive'), ('short-alone'), ('long-adaptive'), ('long-static'), ('long-alone')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM runs r WHERE r.scenario = 'limit-defaults-stall' AND r.seed = s.seed AND r.arm = a.arm);
