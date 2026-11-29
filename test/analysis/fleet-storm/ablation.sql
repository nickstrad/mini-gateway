-- requires: fakepg.sessions_peak fleet.backend_connections
-- claim: fleet-storm: the database saw at most the fleet budget in sessions at once with divided budgets, and more than it in the undivided arm of the same seed.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH s AS (
    SELECT f.run_id, r.seed, r.arm, max(f.value) FILTER (WHERE f.component = 'fakepg' AND f.metric = 'sessions_peak') AS peak,
           max(f.value) FILTER (WHERE f.component = 'fleet' AND f.metric = 'backend_connections') AS budget
    FROM final f JOIN runs r USING (run_id) GROUP BY f.run_id, r.seed, r.arm
)
SELECT b.run_id || ': database sessions peaked at ' || b.peak || ', above the fleet budget ' || b.budget FROM s b WHERE b.arm = 'base' AND b.peak > b.budget
UNION ALL
SELECT b.run_id || ': no undivided arm of seed ' || b.seed FROM s b WHERE b.arm = 'base' AND NOT EXISTS (SELECT 1 FROM s u WHERE u.arm = 'undivided' AND u.seed = b.seed)
UNION ALL
SELECT u.run_id || ': the undivided arm peaked at ' || u.peak || ', within the budget ' || b.budget || ': the ablation did not break the bound'
FROM s u JOIN s b ON b.seed = u.seed AND b.arm = 'base' WHERE u.arm = 'undivided' AND u.peak <= b.budget)
UNION ALL
SELECT 'no base run of fleet-storm' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-storm' AND arm = 'base');
