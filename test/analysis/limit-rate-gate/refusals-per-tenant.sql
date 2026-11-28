-- requires: admission.gate_refused admission.gate_arrivals admission.gate_allows engine.stage_refused engine.replies
-- claim: limit-rate-gate: with the gate on, the gate's refusals per tenant equal the 53M02 errors each tenant's clients counted, their total equals the engine's refusals at the rate stage and its rate-gate replies, and arrivals equal allows plus refusals; the flooder (tenant0) was refused and the quiet tenant (tenant1) never was. The same holds in arm gate-on-coalesce, which runs the binary's default coalescer (auto, strict) behind the gate. With the gate off (arm gate-off) there is no 53M02 at all.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
(WITH t AS (
    SELECT r.run_id, r.arm, x.tenant,
           coalesce(sum(f.value) FILTER (WHERE f.component = 'admission' AND f.metric = 'tenant_gate_refused' AND f.tenant = x.tenant), 0) AS refused,
           coalesce(sum(f.value) FILTER (WHERE f.component = 'workload' AND f.metric = 'errors_by_code' AND f.reason = '53M02' AND f.tenant = x.tenant), 0) AS replies
    FROM runs r JOIN final f USING (run_id) CROSS JOIN (VALUES ('tenant0'), ('tenant1')) x(tenant)
    WHERE r.scenario = 'limit-rate-gate'
    GROUP BY r.run_id, r.arm, x.tenant
)
SELECT run_id || ' ' || tenant || ': gate refused ' || refused || ', clients counted ' || replies || ' 53M02'
FROM t WHERE refused <> replies OR (arm IN ('gate-on', 'gate-on-coalesce') AND tenant = 'tenant0' AND refused < 1) OR (tenant = 'tenant1' AND replies <> 0)
   OR (arm = 'gate-off' AND replies <> 0))
UNION ALL
(WITH g AS (
    SELECT r.run_id, r.arm,
           coalesce(sum(f.value) FILTER (WHERE f.component = 'admission' AND f.metric = 'gate_refused'), 0) AS refused,
           coalesce(sum(f.value) FILTER (WHERE f.component = 'admission' AND f.metric = 'gate_arrivals'), 0) AS arrivals,
           coalesce(sum(f.value) FILTER (WHERE f.component = 'admission' AND f.metric = 'gate_allows'), 0) AS allows,
           coalesce(sum(f.value) FILTER (WHERE f.component = 'engine' AND f.metric = 'stage_refused' AND f.mode = 'rate'), 0) AS stage,
           coalesce(sum(f.value) FILTER (WHERE f.component = 'engine' AND f.metric = 'replies' AND f.reason = 'rate-gate'), 0) AS replies,
           coalesce(sum(f.value) FILTER (WHERE f.component = 'workload' AND f.metric = 'errors_by_code' AND f.reason = '53M02'), 0) AS clients
    FROM runs r JOIN final f USING (run_id) WHERE r.scenario = 'limit-rate-gate' GROUP BY r.run_id, r.arm
)
SELECT run_id || ': gate refused ' || refused || ' of ' || arrivals || ' (allowed ' || allows || '), stage ' || stage || ', replies ' || replies || ', clients ' || clients
FROM g WHERE refused <> stage OR stage <> replies OR replies <> clients OR arrivals <> allows + refused OR (arm = 'gate-off' AND (refused <> 0 OR arrivals <> 0)))
UNION ALL
SELECT 'no gate-off run of limit-rate-gate' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'limit-rate-gate' AND arm = 'gate-off')
UNION ALL
SELECT 'seed ' || s.seed || ': no ' || a.arm || ' run of limit-rate-gate'
FROM (SELECT DISTINCT seed FROM runs WHERE scenario = 'limit-rate-gate') s CROSS JOIN (VALUES ('gate-on'), ('gate-off'), ('gate-on-coalesce')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM runs r WHERE r.scenario = 'limit-rate-gate' AND r.seed = s.seed AND r.arm = a.arm);
