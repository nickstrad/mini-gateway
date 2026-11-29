-- requires: retry.attempts retry.retries retry.budget_floor fleet.retry_floor fleet.instances
-- claim: fleet-retry-storm: at every flush the fleet's retries beyond its deposits (ten times the retries minus the first attempts, summed over the instances, in tenths) are at most the sum of the instances' floors and at most ten times the fleet floor fleet.retry_floor, which is divided by N (base); with every instance given the whole fleet floor (undivided) the same sum passes ten times the base arm's fleet floor at a flush of the same seed. Both arms must have a flush after the last doom burst (475 ms) and before the storm (1050 ms), every flush holds all instances, and the base arm must draw on its floor.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH f AS (
    SELECT m.run_id, r.seed, r.arm, r.instances, m.flush_seq, min(m.t_ns) AS t_ns,
           count(DISTINCT m.instance) FILTER (WHERE m.component = 'retry') AS k,
           10 * sum(m.value) FILTER (WHERE m.component = 'retry' AND m.metric = 'retries')
              - sum(m.value) FILTER (WHERE m.component = 'retry' AND m.metric = 'attempts') AS drawn,
           sum(m.value) FILTER (WHERE m.component = 'retry' AND m.metric = 'budget_floor') AS shares,
           max(m.value) FILTER (WHERE m.component = 'fleet' AND m.metric = 'retry_floor') AS fleet_floor
    FROM metrics m JOIN runs r USING (run_id) WHERE r.scenario = 'fleet-retry-storm'
    GROUP BY m.run_id, r.seed, r.arm, r.instances, m.flush_seq
), g AS (
    SELECT run_id, seed, arm, max(drawn) AS drawn, max(fleet_floor) AS fleet_floor,
           count(*) FILTER (WHERE t_ns > 475000000 AND t_ns < 1050000000) AS between_flushes
    FROM f GROUP BY run_id, seed, arm
)
SELECT run_id || ': flush ' || flush_seq || ' holds ' || k || ' instances of ' || instances FROM f WHERE k <> instances
UNION ALL
SELECT run_id || ': flush ' || flush_seq || ': the fleet drew ' || drawn || ' tenths beyond its deposits, above the floors ' || shares ||
       ' or ten times the fleet floor ' || fleet_floor
FROM f WHERE arm = 'base' AND (drawn IS NULL OR shares IS NULL OR fleet_floor IS NULL OR drawn > shares OR drawn > 10 * fleet_floor)
UNION ALL
SELECT run_id || ': no flush between the last doom burst and the storm' FROM g WHERE between_flushes = 0
UNION ALL
SELECT run_id || ': the fleet never drew on its floor (largest ' || coalesce(drawn, -1) || ' tenths)' FROM g WHERE arm = 'base' AND coalesce(drawn, 0) <= 0
UNION ALL
SELECT b.run_id || ': no undivided arm of seed ' || b.seed FROM g b
WHERE b.arm = 'base' AND NOT EXISTS (SELECT 1 FROM g u WHERE u.arm = 'undivided' AND u.seed = b.seed)
UNION ALL
SELECT u.run_id || ': every instance given the whole fleet floor drew at most ' || u.drawn || ' tenths, within ten times the fleet floor ' ||
       b.fleet_floor || ': the ablation did not break the bound'
FROM g u JOIN g b ON b.seed = u.seed AND b.arm = 'base' WHERE u.arm = 'undivided' AND NOT (u.drawn > 10 * b.fleet_floor))
UNION ALL
SELECT 'no ' || a.arm || ' run of fleet-retry-storm' FROM (VALUES ('base'), ('undivided')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-retry-storm' AND arm = a.arm);
