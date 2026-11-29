-- requires: admission.tenant_gate_allows fleet.gate_rate_share
-- claim: fleet-gate: in every one-second flush interval the gate let tenant3 through at most used instances x (its rate share + burst 2): over all three instances when spread (arm base), over one instance when pinned (arm pinned); with every instance given the whole fleet rate (arm undivided) some interval allowed more than the divided fleet bound of the same seed; all three arms ran for every seed.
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
    SELECT r.run_id, r.seed, r.arm, r.instances, max(f.value) AS rate, 2 AS burst
    FROM runs r LEFT JOIN final f ON f.run_id = r.run_id AND f.component = 'fleet' AND f.metric = 'gate_rate_share' GROUP BY ALL
), top AS (
    SELECT b.run_id, b.seed, b.arm, coalesce(max(w.allows), 0) AS peak, coalesce(max(w.used), 0) AS used, coalesce(sum(w.allows), 0) AS total
    FROM b LEFT JOIN w USING (run_id) GROUP BY ALL
)
SELECT w.run_id || ': flush ' || w.flush_seq || ': ' || w.allows || ' allowed in one second over ' || w.used || ' instances, above ' || (w.used * (b.rate + b.burst))
FROM w JOIN b USING (run_id) WHERE b.arm IN ('base', 'pinned') AND w.allows > w.used * (b.rate + b.burst)
UNION ALL
SELECT run_id || ': no gate rate share in the final flush' FROM b WHERE rate IS NULL
UNION ALL
SELECT run_id || ': the gate let tenant3 through nothing' FROM top WHERE total = 0
UNION ALL
SELECT run_id || ': the pinned tenant was let through on ' || used || ' instances in one interval' FROM top WHERE arm = 'pinned' AND used > 1
UNION ALL
SELECT u.run_id || ': undivided rates allowed at most ' || u.peak || ' in one second, within the fleet bound ' || (bb.instances * (bb.rate + bb.burst))
FROM top u JOIN b bb ON bb.seed = u.seed AND bb.arm = 'base' WHERE u.arm = 'undivided' AND u.peak <= bb.instances * (bb.rate + bb.burst)
UNION ALL
SELECT 'seed ' || x.seed || ': no ' || a.arm || ' run' FROM (SELECT DISTINCT seed FROM runs) x CROSS JOIN (VALUES ('base'), ('pinned'), ('undivided')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM b WHERE b.seed = x.seed AND b.arm = a.arm))
UNION ALL
SELECT 'no run of fleet-gate' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-gate');
