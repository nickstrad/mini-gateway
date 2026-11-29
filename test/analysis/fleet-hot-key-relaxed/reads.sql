-- requires: fakepg.statements coalescer.flights_started
-- claim: fleet-hot-key-relaxed: the burst of identical reads of one hot key (the only statement the clients send), spread over N instances, reached the database (fakepg read statements) at most 1 x N times, at least once (arms base, N = 3, and one, N = 1); with the coalescer off (arm coalesce-off) the same seed read the database more than 1 x 3 times; every arm ran for every seed.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH s AS (
    SELECT r.run_id, r.seed, r.arm, r.instances,
           sum(f.value) FILTER (WHERE f.component = 'fakepg' AND f.metric = 'statements' AND f.mode = 'read') AS reads,
           coalesce(sum(f.value) FILTER (WHERE f.component = 'coalescer' AND f.metric = 'flights_started'), 0) AS flights
    FROM runs r LEFT JOIN final f ON f.run_id = r.run_id GROUP BY ALL
)
SELECT run_id || ': no fakepg read count in the final flush' FROM s WHERE reads IS NULL
UNION ALL
SELECT run_id || ': ' || reads || ' database reads of the hot key over ' || instances || ' instances, want 1 to ' || (1 * instances)
FROM s WHERE arm IN ('base', 'one') AND (reads > 1 * instances OR reads < 1)
UNION ALL
SELECT run_id || ': ' || flights || ' flights started, the database read ' || reads FROM s WHERE arm IN ('base', 'one') AND flights < 1
UNION ALL
SELECT o.run_id || ': the coalescer-off arm read the database ' || o.reads || ' times, within the bound ' || (1 * b.instances)
FROM s o JOIN s b ON b.seed = o.seed AND b.arm = 'base' WHERE o.arm = 'coalesce-off' AND o.reads <= 1 * b.instances
UNION ALL
SELECT 'seed ' || x.seed || ': no ' || a.arm || ' run' FROM (SELECT DISTINCT seed FROM runs) x CROSS JOIN (VALUES ('base'), ('one'), ('coalesce-off')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM s WHERE s.seed = x.seed AND s.arm = a.arm))
UNION ALL
SELECT 'no base run of fleet-hot-key-relaxed' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-hot-key-relaxed' AND arm = 'base');
