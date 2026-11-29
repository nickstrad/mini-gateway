-- requires: retry.attempts retry.retries retry.budget_level retry.budget_cap retry.refused fleet.instances
-- claim: fleet-retry-storm base: in every flush window the fleet's retries times ten are at most the fleet's first attempts in the window plus the budget all instances carried into it, which is at most N x retry.bucket_cap (the sum of the instances' caps); every instance retried; the fleet refused retries for budget and for reached; a flush falls inside the storm (1050 ms to 2050 ms).
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH f AS (
    SELECT m.run_id, r.instances, m.flush_seq, min(m.t_ns) AS t_ns,
           count(DISTINCT m.instance) FILTER (WHERE m.component = 'retry') AS k,
           sum(m.value) FILTER (WHERE m.metric = 'retries') AS retries,
           sum(m.value) FILTER (WHERE m.metric = 'attempts') AS attempts,
           sum(m.value) FILTER (WHERE m.metric = 'budget_level') AS level,
           sum(m.value) FILTER (WHERE m.metric = 'budget_cap') AS caps
    FROM metrics m JOIN runs r USING (run_id)
    WHERE r.scenario = 'fleet-retry-storm' AND r.arm = 'base' AND m.component = 'retry'
    GROUP BY m.run_id, r.instances, m.flush_seq
), d AS (
    SELECT *, retries - lag(retries) OVER (PARTITION BY run_id ORDER BY flush_seq) AS d_retries,
              attempts - lag(attempts) OVER (PARTITION BY run_id ORDER BY flush_seq) AS d_attempts,
              lag(level) OVER (PARTITION BY run_id ORDER BY flush_seq) AS carried
    FROM f
)
SELECT run_id || ': flush ' || flush_seq || ' holds ' || k || ' instances of ' || instances FROM d WHERE k <> instances
UNION ALL
SELECT run_id || ': flush ' || flush_seq || ' window: the fleet retried ' || d_retries || ' times for ' || d_attempts ||
       ' first attempts with ' || carried || ' tenths carried in (N x cap ' || caps || ')'
FROM d WHERE d_retries IS NOT NULL AND (10 * d_retries > d_attempts + carried OR carried > caps)
UNION ALL
SELECT run_id || ': no flush inside the storm' FROM d GROUP BY run_id
HAVING count(*) FILTER (WHERE t_ns >= 1050000000 AND t_ns < 2050000000) = 0)
UNION ALL
SELECT f.run_id || ': ' || f.instance || ' retried ' || f.value || ' times' FROM final f JOIN runs r USING (run_id)
WHERE r.scenario = 'fleet-retry-storm' AND r.arm = 'base' AND f.component = 'retry' AND f.metric = 'retries' AND f.value <= 0
UNION ALL
SELECT r.run_id || ': the fleet refused ' || coalesce(sum(f.value), 0) || ' retries for ' || x.reason
FROM runs r CROSS JOIN (VALUES ('budget'), ('reached')) x(reason)
LEFT JOIN final f ON f.run_id = r.run_id AND f.component = 'retry' AND f.metric = 'refused' AND f.reason = x.reason
WHERE r.scenario = 'fleet-retry-storm' AND r.arm = 'base' GROUP BY r.run_id, x.reason HAVING coalesce(sum(f.value), 0) <= 0
UNION ALL
SELECT 'no base run of fleet-retry-storm' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-retry-storm' AND arm = 'base');
