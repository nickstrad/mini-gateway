-- requires: db.csv backends_peak, calls_bench_hot; loadgen completed, connect_failures; pool open_plus_connecting_peak; the manifest
--   pool and conns; db.csv max_connections
-- Comparison arms must fail when the mechanism is removed: the direct arm of b1 opens more backends than the pool on every valid
-- run and, with more clients than the database's max_connections, has clients refused; the proxy arms never more than the pool;
-- the coalescer-off arm of b2h reads once per answered request. Fail closed: a valid b1 run without backends_peak (or a proxy run
-- without the pool's peak), a valid b2h run without calls_bench_hot or ok, a direct run without connect_failures, a campaign
-- without max_connections, and an empty manifest are rows. Zero rows is a pass; in a main campaign an arm with no valid run is a row.
WITH slots AS (SELECT max(value) AS n FROM dbv WHERE key = 'max_connections' AND adir IN (SELECT adir FROM r WHERE bench = 'b1')),
pool AS (SELECT max(pool) AS n FROM r WHERE bench = 'b1'),
ev AS (SELECT v.bench, v.arm, v.rep, v.dir, v.kind, v.pool, v.conns, v.dir IN (SELECT dir FROM valid) AS is_valid,
  (SELECT value FROM exact_values e WHERE e.dir = v.dir AND e.metric = 'backends_peak') AS backends,
  (SELECT value FROM exact_values e WHERE e.dir = v.dir AND e.metric = 'pool_peak') AS pool_peak,
  (SELECT value FROM exact_values e WHERE e.dir = v.dir AND e.metric = 'refused_at_connect') AS refused,
  (SELECT value FROM exact_values e WHERE e.dir = v.dir AND e.metric = 'connected') AS connected,
  (SELECT value FROM exact_values e WHERE e.dir = v.dir AND e.metric = 'hot_reads') AS hot_reads,
  (SELECT value FROM exact_values e WHERE e.dir = v.dir AND e.metric = 'ok') AS ok
  FROM r v WHERE v.bench IN ('b1', 'b2h'))
SELECT 'direct-within-pool' AS problem, e.bench, e.arm, e.rep, e.backends AS value, p.n AS bound FROM ev e, pool p
WHERE e.is_valid AND e.bench = 'b1' AND e.kind = 'direct' AND e.backends <= p.n
UNION ALL
SELECT 'direct-refused-nobody', e.bench, e.arm, e.rep, e.refused, s.n FROM ev e, slots s
WHERE e.is_valid AND e.bench = 'b1' AND e.kind = 'direct' AND e.conns > s.n AND (e.refused IS NULL OR e.refused = 0 OR e.connected > s.n)
UNION ALL
SELECT 'proxy-above-pool', e.bench, e.arm, e.rep, greatest(e.backends, e.pool_peak), e.pool FROM ev e
WHERE e.is_valid AND e.bench = 'b1' AND e.kind <> 'direct' AND (e.backends > e.pool OR e.pool_peak > e.pool)
UNION ALL
SELECT 'backends-missing', e.bench, e.arm, e.rep, NULL, NULL FROM ev e
WHERE e.bench = 'b1' AND (e.backends IS NULL OR (e.kind <> 'direct' AND e.pool_peak IS NULL) OR (e.kind = 'direct' AND e.refused IS NULL))
UNION ALL
SELECT 'off-not-one-read-per-request', e.bench, e.arm, e.rep, e.hot_reads, e.ok FROM ev e
WHERE e.is_valid AND e.bench = 'b2h' AND e.arm = 'off' AND e.hot_reads <> e.ok
UNION ALL
SELECT 'hot-reads-missing', e.bench, e.arm, e.rep, e.hot_reads, e.ok FROM ev e WHERE e.bench = 'b2h' AND (e.hot_reads IS NULL OR e.ok IS NULL)
UNION ALL
SELECT 'no-max-connections', 'b1', '', -1, NULL, NULL FROM slots s WHERE s.n IS NULL AND EXISTS (SELECT 1 FROM r WHERE bench = 'b1' AND kind = 'direct')
UNION ALL
SELECT 'no-valid-run', b.bench, b.arm, -1, 0, 0 FROM (VALUES ('b1', 'direct'), ('b1', 'proxy'), ('b2h', 'off')) b(bench, arm)
WHERE b.bench IN (SELECT bench FROM r) AND (SELECT max(phase) FROM r) = 'main' AND NOT EXISTS (SELECT 1 FROM r v WHERE v.bench = b.bench AND v.arm = b.arm)
UNION ALL
SELECT 'empty-manifest', '', '', -1, NULL, NULL WHERE NOT EXISTS (SELECT 1 FROM r)
ORDER BY 1, 2, 3, 4;
