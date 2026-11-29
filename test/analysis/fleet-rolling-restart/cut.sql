-- requires: engine.cut engine.drain_outcomes engine.draining
-- claim: fleet-rolling-restart: summed over every instance and every restart (counter resets added back), no request or transaction was cut with drain on and some were refused fast; every instance flushed while draining; with drain off the same seed cut at least one.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH increases AS (
    SELECT run_id, instance, metric, outcome, sum(CASE WHEN d < 0 THEN value ELSE d END) AS inc
    FROM (SELECT run_id, instance, metric, outcome, flush_seq, value,
                 value - coalesce(lag(value) OVER (PARTITION BY run_id, instance, metric, outcome, tenant, reason, mode ORDER BY flush_seq), 0) AS d
          FROM metrics WHERE component = 'engine' AND metric IN ('cut', 'drain_outcomes'))
    GROUP BY ALL
), t AS (
    SELECT i.run_id, r.seed, r.arm, sum(i.inc) FILTER (WHERE i.metric = 'cut') AS cut,
           sum(i.inc) FILTER (WHERE i.metric = 'drain_outcomes' AND i.outcome = 'refused_fast') AS refused
    FROM increases i JOIN runs r USING (run_id) GROUP BY ALL
)
SELECT run_id || ': ' || cut || ' cut mid-answer with drain on' FROM t WHERE arm = 'base' AND cut <> 0
UNION ALL
SELECT run_id || ': nothing refused fast' FROM t WHERE arm = 'base' AND coalesce(refused, 0) = 0
UNION ALL
SELECT b.run_id || ': the drain-off arm of seed ' || b.seed || ' cut nothing' FROM t b
WHERE b.arm = 'base' AND NOT EXISTS (SELECT 1 FROM t o WHERE o.arm = 'drain-off' AND o.seed = b.seed AND o.cut > 0))
UNION ALL
SELECT r.run_id || ': instance ' || i.instance || ' has no flush while draining' FROM runs r
CROSS JOIN (SELECT DISTINCT instance FROM metrics) i
WHERE r.arm = 'base' AND r.scenario = 'fleet-rolling-restart' AND NOT EXISTS (SELECT 1 FROM metrics m WHERE m.run_id = r.run_id AND m.instance = i.instance
  AND m.component = 'engine' AND m.metric = 'draining' AND m.value = 1)
UNION ALL
SELECT 'no base run of fleet-rolling-restart' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-rolling-restart' AND arm = 'base');
