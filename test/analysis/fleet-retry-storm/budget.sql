-- requires: retry.attempts retry.retries retry.budget_level retry.budget_floor retry.budget_cap fleet.retry_floor_share fleet.instances
-- claim: fleet-retry-storm, both arms, every instance: in every flush window ten times the retries are at most the window's first attempts plus the budget (tenths) carried into it, and the carried budget is at most retry.bucket_cap; from the start of the run ten times the retries are at most the first attempts plus the instance's floor; the instance's floor is its share fleet.retry_floor_share; every flush holds a retry row of every instance.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH w AS (
    SELECT m.run_id, m.instance, m.flush_seq,
           max(value) FILTER (WHERE metric = 'retries') AS retries,
           max(value) FILTER (WHERE metric = 'attempts') AS attempts,
           max(value) FILTER (WHERE metric = 'budget_level') AS level,
           max(value) FILTER (WHERE metric = 'budget_floor') AS floor,
           max(value) FILTER (WHERE metric = 'budget_cap') AS cap
    FROM metrics m JOIN runs r USING (run_id)
    WHERE r.scenario = 'fleet-retry-storm' AND m.component = 'retry'
    GROUP BY m.run_id, m.instance, m.flush_seq
), d AS (
    SELECT *, retries - lag(retries) OVER (PARTITION BY run_id, instance ORDER BY flush_seq) AS d_retries,
              attempts - lag(attempts) OVER (PARTITION BY run_id, instance ORDER BY flush_seq) AS d_attempts,
              lag(level) OVER (PARTITION BY run_id, instance ORDER BY flush_seq) AS carried
    FROM w
)
SELECT run_id || ': ' || instance || ' flush ' || flush_seq || ': a retry metric is missing'
FROM d WHERE retries IS NULL OR attempts IS NULL OR level IS NULL OR floor IS NULL OR cap IS NULL
UNION ALL
SELECT run_id || ': ' || instance || ' flush ' || flush_seq || ' window: ' || d_retries || ' retries for ' || d_attempts ||
       ' first attempts with ' || carried || ' tenths carried in (cap ' || cap || ')'
FROM d WHERE d_retries IS NOT NULL AND (10 * d_retries > d_attempts + carried OR carried > cap)
UNION ALL
SELECT run_id || ': ' || instance || ' flush ' || flush_seq || ': ' || retries || ' retries for ' || attempts ||
       ' first attempts and the floor ' || floor || ' tenths'
FROM d WHERE 10 * retries > attempts + floor OR level > cap)
UNION ALL
(WITH s AS (
    SELECT p.run_id, p.instance, p.flush_seq, count(*) FILTER (WHERE p.component = 'retry') AS retry_rows
    FROM metrics p JOIN runs r USING (run_id) WHERE r.scenario = 'fleet-retry-storm' GROUP BY ALL
)
SELECT run_id || ': ' || instance || ' flush ' || flush_seq || ' has no retry rows' FROM s WHERE retry_rows = 0)
UNION ALL
SELECT f.run_id || ': ' || f.instance || ' budget floor ' || f.value || ' tenths, its share fleet.retry_floor_share ' || coalesce(s.value, -1) || ' tokens'
FROM final f LEFT JOIN final s ON s.run_id = f.run_id AND s.instance = f.instance AND s.component = 'fleet' AND s.metric = 'retry_floor_share'
WHERE f.component = 'retry' AND f.metric = 'budget_floor' AND f.value IS DISTINCT FROM 10 * s.value
UNION ALL
SELECT 'no ' || a.arm || ' run of fleet-retry-storm' FROM (VALUES ('base'), ('undivided')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-retry-storm' AND arm = a.arm);
