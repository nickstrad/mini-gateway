-- requires: engine.database_down engine.database_connect_failures engine.requests_completed
-- claim: tierr-obs-degraded: every run has every required metric in every engine flush (a run without them is a violation); the files show the database outage and its end: database_down is 0 in the first flush, 1 in at least one flush after docker stop, and 0 again in the final flush; at least one database connect failed; requests completed after the last flush that still showed the outage.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
(WITH f AS (
    SELECT m.run_id, m.flush_seq,
           coalesce(sum(m.value) FILTER (WHERE m.metric = 'database_down'), 0) AS down,
           coalesce(sum(m.value) FILTER (WHERE m.metric = 'database_connect_failures'), 0) AS connect_failures,
           coalesce(sum(m.value) FILTER (WHERE m.metric = 'requests_completed'), 0) AS completed,
           count(DISTINCT m.metric) FILTER (WHERE m.metric IN ('database_down', 'database_connect_failures', 'requests_completed')) AS present
    FROM metrics m JOIN runs r USING (run_id)
    WHERE r.scenario = 'tierr-obs-degraded' AND m.component = 'engine'
    GROUP BY m.run_id, m.flush_seq
), per_run AS (
    SELECT run_id,
           arg_min(down, flush_seq) AS first_down,
           arg_max(down, flush_seq) AS final_down,
           max(down) AS max_down,
           arg_max(connect_failures, flush_seq) AS connect_failures,
           arg_max(completed, flush_seq) AS completed,
           coalesce(max(completed) FILTER (WHERE down = 1), -1) AS completed_while_down,
           count(*) FILTER (WHERE present < 3) AS incomplete_flushes
    FROM f GROUP BY run_id
)
SELECT run_id || ': database_down first ' || first_down || ', max ' || max_down || ', final ' || final_down
       || '; connect failures ' || connect_failures || '; completed ' || completed || ', by the last flush showing the outage ' || completed_while_down
FROM per_run
WHERE first_down <> 0 OR max_down <> 1 OR final_down <> 0 OR connect_failures < 1 OR completed <= completed_while_down
UNION ALL
SELECT run_id || ': ' || incomplete_flushes || ' flushes lack database_down, database_connect_failures or requests_completed'
FROM per_run WHERE incomplete_flushes > 0
UNION ALL
SELECT r.run_id || ': no engine metrics, so neither the outage nor its end is shown'
FROM runs r WHERE r.scenario = 'tierr-obs-degraded' AND r.run_id NOT IN (SELECT run_id FROM per_run))
UNION ALL
SELECT 'no run of tierr-obs-degraded' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'tierr-obs-degraded');
