-- requires: admission.limit admission.limit_lowest admission.limit_decreases admission.limit_increases admission.limit_signals
-- claim: limit-noisy-stall, arm calm (flood below the database's capacity, threshold 60ms): before the stall (every flush up to 400ms) no sample was over the threshold, no decrease happened and the limit rested at its ceiling; increases are zero up to the 600ms flush, so the limit never rose before the stall ended; the stall lowered it by latency strictly below its pre-stall minimum (limit_lowest below the minimum of every flush up to 400ms); it rose again afterwards (increases >= 1 and the final limit above its lowest). A limit that ignores the stall's samples fails this file.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
(WITH l AS (
    SELECT m.run_id, m.flush_seq, m.t_ns,
           max(m.value) FILTER (WHERE m.metric = 'limit') AS lim,
           max(m.value) FILTER (WHERE m.metric = 'limit_ceiling') AS ceiling,
           coalesce(sum(m.value) FILTER (WHERE m.metric = 'limit_decreases'), 0) AS decreases,
           coalesce(sum(m.value) FILTER (WHERE m.metric = 'limit_increases'), 0) AS incs,
           coalesce(sum(m.value) FILTER (WHERE m.metric = 'limit_signals' AND m.outcome = 'over'), 0) AS over
    FROM metrics m JOIN runs r USING (run_id)
    WHERE r.scenario = 'limit-noisy-stall' AND r.arm = 'calm' AND m.component = 'admission'
    GROUP BY m.run_id, m.flush_seq, m.t_ns
)
SELECT run_id || ' flush ' || flush_seq || ' at ' || t_ns || 'ns: limit ' || lim || ' of ' || ceiling || ', decreases ' || decreases || ', increases ' || incs || ', over ' || over
FROM l
WHERE (t_ns <= 400000000 AND (over <> 0 OR decreases <> 0 OR lim <> ceiling)) OR (t_ns <= 600000000 AND incs <> 0))
UNION ALL
(WITH pre AS (
    SELECT m.run_id, min(m.value) AS pre_min
    FROM metrics m JOIN runs r USING (run_id)
    WHERE r.scenario = 'limit-noisy-stall' AND r.arm = 'calm' AND m.component = 'admission' AND m.metric = 'limit' AND m.t_ns <= 400000000
    GROUP BY m.run_id
), f AS (
    SELECT r.run_id,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_decreases' AND f.reason = 'latency'), 0) AS latency,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_increases'), 0) AS incs,
           max(f.value) FILTER (WHERE f.metric = 'limit_lowest') AS lowest,
           max(f.value) FILTER (WHERE f.metric = 'limit') AS lim
    FROM runs r JOIN final f USING (run_id)
    WHERE r.scenario = 'limit-noisy-stall' AND r.arm = 'calm' AND f.component = 'admission'
    GROUP BY r.run_id
)
SELECT f.run_id || ': latency decreases ' || f.latency || ', lowest ' || coalesce(f.lowest, -1) || ' against pre-stall minimum ' || coalesce(pre.pre_min, -1)
       || ', increases ' || f.incs || ', final limit ' || coalesce(f.lim, -1)
FROM f LEFT JOIN pre USING (run_id)
WHERE f.latency < 1 OR pre.pre_min IS NULL OR f.lowest IS NULL OR f.lowest >= pre.pre_min OR f.incs < 1 OR f.lim IS NULL OR f.lim <= f.lowest)
UNION ALL
SELECT 'no calm run of limit-noisy-stall' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'limit-noisy-stall' AND arm = 'calm')
UNION ALL
SELECT 'seed ' || s.seed || ': no ' || a.arm || ' run of limit-noisy-stall'
FROM (SELECT DISTINCT seed FROM runs WHERE scenario = 'limit-noisy-stall') s CROSS JOIN (VALUES ('calm')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM runs r WHERE r.scenario = 'limit-noisy-stall' AND r.seed = s.seed AND r.arm = a.arm);
