-- requires: admission.tenant_gate_allows fleet.gate_rate_share
-- claim: fleet-gate-spread and fleet-gate-pinned: in every one-second flush interval the gate let tenant3 through at most used instances x (its rate share + burst).
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH d AS (
    SELECT run_id, flush_seq, instance, value - coalesce(lag(value) OVER (PARTITION BY run_id, instance ORDER BY flush_seq), 0) AS allows
    FROM metrics WHERE component = 'admission' AND metric = 'tenant_gate_allows' AND tenant = 'tenant3'
), w AS (SELECT run_id, flush_seq, sum(allows) AS allows, count(*) FILTER (WHERE allows > 0) AS used FROM d GROUP BY ALL),
b AS (
    SELECT f.run_id, max(f.value) FILTER (WHERE f.metric = 'gate_rate_share') AS rate, 2 AS burst
    FROM final f WHERE f.component = 'fleet' GROUP BY ALL
)
SELECT w.run_id || ': flush ' || w.flush_seq || ': ' || w.allows || ' allowed in one second over ' || w.used || ' instances, above ' || (w.used * (b.rate + b.burst))
FROM w JOIN b USING (run_id) JOIN runs r USING (run_id) WHERE r.arm = 'base' AND w.allows > w.used * (b.rate + b.burst))
UNION ALL
SELECT 'no base run of fleet-gate-spread' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-gate-spread' AND arm = 'base');
