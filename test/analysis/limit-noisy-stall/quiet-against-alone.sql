-- requires: workload.requests workload.intended workload.latency
-- claim: limit-noisy-stall: a join of the arms of one seed: B (tenant1) completes every request it intended in the adaptive arm, as alone under the same stall, and its median latency is at most 4 x alone (upper bucket bounds); with a static limit (arm static) its median is above 4 x alone: the ablation fails B's bound. Every seed must have its alone, adaptive and static runs; a missing arm is a violation.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
(WITH q AS (
    SELECT r.seed, r.arm,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'requests' AND f.outcome = 'ok'), 0) AS ok,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'requests' AND f.outcome <> 'ok'), 0) AS failed,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'intended'), 0) AS intended
    FROM runs r JOIN final f USING (run_id)
    WHERE r.scenario = 'limit-noisy-stall' AND f.component = 'workload' AND f.tenant = 'tenant1'
    GROUP BY r.seed, r.arm
), last AS (
    SELECT run_id, max(flush_seq) AS seq FROM hist GROUP BY run_id
), b AS (
    SELECT r.seed, r.arm, h.bucket_hi, sum(h.count) AS n
    FROM hist h JOIN last USING (run_id) JOIN runs r USING (run_id)
    WHERE h.flush_seq = last.seq AND r.scenario = 'limit-noisy-stall' AND h.component = 'workload' AND h.metric = 'latency' AND h.tenant = 'tenant1'
    GROUP BY ALL
), c AS (
    SELECT *, sum(n) OVER (PARTITION BY seed, arm ORDER BY bucket_hi) AS cum, sum(n) OVER (PARTITION BY seed, arm) AS total FROM b
), p AS (
    SELECT seed, arm, min(bucket_hi) AS p50 FROM c WHERE 100 * cum >= 50 * total GROUP BY seed, arm
)
SELECT 'seed ' || a.seed || ': B alone ' || a.ok || ' ok of ' || a.intended || ' p50 ' || pa.p50 || 'ns; adaptive ' || coalesce(f.ok, -1) || ' ok (' || coalesce(f.failed, -1)
       || ' failed) p50 ' || coalesce(pf.p50, -1) || 'ns; static p50 ' || coalesce(ps.p50, -1) || 'ns'
FROM q a JOIN p pa ON pa.seed = a.seed AND pa.arm = a.arm
LEFT JOIN q f ON f.seed = a.seed AND f.arm = 'adaptive' LEFT JOIN p pf ON pf.seed = a.seed AND pf.arm = 'adaptive'
LEFT JOIN p ps ON ps.seed = a.seed AND ps.arm = 'static'
WHERE a.arm = 'alone'
  AND (a.ok < 1 OR a.ok <> a.intended OR a.failed <> 0 OR f.ok IS NULL OR f.ok <> a.ok OR f.failed <> 0 OR pf.p50 > 4 * pa.p50
       OR ps.p50 IS NULL OR ps.p50 <= 4 * pa.p50))
UNION ALL
SELECT 'no alone run of limit-noisy-stall' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'limit-noisy-stall' AND arm = 'alone')
UNION ALL
SELECT 'seed ' || s.seed || ': no ' || a.arm || ' run of limit-noisy-stall'
FROM (SELECT DISTINCT seed FROM runs WHERE scenario = 'limit-noisy-stall') s CROSS JOIN (VALUES ('alone'), ('adaptive'), ('static')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM runs r WHERE r.scenario = 'limit-noisy-stall' AND r.seed = s.seed AND r.arm = a.arm);
