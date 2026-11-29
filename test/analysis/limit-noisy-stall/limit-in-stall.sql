-- requires: admission.limit admission.limit_adaptive
-- claim: limit-noisy-stall: in every adaptive arm (adaptive, adaptive-control-law; the calm arm is scenario limit-calm-stall) the limit gauge never rises between two flushes inside the stall (from 400.150001ms to 600ms of virtual time: the first 150us are left to replies already on the wire when the stall began, the simulated network's one-way latency bound of 100us base plus 50us jitter, and the scenario flushes 1ns after that bound for this), every adaptive run has at least one such pair of flushes (the check fails closed if the in-stall flush is missing), the limit stays between its floor and its ceiling in every flush, and its lowest value never rises.
WITH l AS (
    SELECT m.run_id, m.flush_seq, m.t_ns,
           max(m.value) FILTER (WHERE m.metric = 'limit') AS lim,
           max(m.value) FILTER (WHERE m.metric = 'limit_floor') AS floor,
           max(m.value) FILTER (WHERE m.metric = 'limit_ceiling') AS ceiling,
           max(m.value) FILTER (WHERE m.metric = 'limit_lowest') AS lowest,
           max(m.value) FILTER (WHERE m.metric = 'limit_adaptive') AS adaptive
    FROM metrics m JOIN runs r USING (run_id)
    WHERE r.scenario = 'limit-noisy-stall' AND m.component = 'admission'
    GROUP BY m.run_id, m.flush_seq, m.t_ns
), s AS (
    SELECT *, lag(lim) OVER (PARTITION BY run_id ORDER BY flush_seq) AS prev,
              lag(t_ns) OVER (PARTITION BY run_id ORDER BY flush_seq) AS prev_t,
              lag(lowest) OVER (PARTITION BY run_id ORDER BY flush_seq) AS prev_lowest
    FROM l WHERE adaptive = 1
)
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT run_id || ' flush ' || flush_seq || ' at ' || t_ns || 'ns: limit ' || lim || ' (before ' || coalesce(prev, -1) || '), floor ' || floor || ', ceiling ' || ceiling || ', lowest ' || lowest
FROM s
WHERE (prev_t >= 400150001 AND t_ns <= 600000000 AND lim > prev) OR lim < floor OR lim > ceiling OR lowest > prev_lowest OR lowest > lim
UNION ALL
SELECT r.run_id || ': no two flushes inside the stall (400150001ns to 600000000ns), so the no-rise check did not run'
FROM runs r
WHERE r.scenario = 'limit-noisy-stall' AND r.arm IN ('adaptive', 'adaptive-control-law')
  AND NOT EXISTS (SELECT 1 FROM s WHERE s.run_id = r.run_id AND s.prev_t >= 400150001 AND s.t_ns <= 600000000)
UNION ALL
SELECT 'no adaptive run of limit-noisy-stall' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'limit-noisy-stall' AND arm = 'adaptive')
UNION ALL
SELECT 'seed ' || s.seed || ': no ' || a.arm || ' run of limit-noisy-stall'
FROM (SELECT DISTINCT seed FROM runs WHERE scenario = 'limit-noisy-stall') s CROSS JOIN (VALUES ('adaptive'), ('adaptive-control-law')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM runs r WHERE r.scenario = 'limit-noisy-stall' AND r.seed = s.seed AND r.arm = a.arm);
