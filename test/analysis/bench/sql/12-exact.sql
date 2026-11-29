-- requires: db.csv backends_peak, calls_bench_hot; loadgen completed; the manifest pool
-- Comparison arms must fail when the mechanism is removed: the direct arm of b1 opens more backends than the pool on every valid
-- run, the proxy arms never more than the pool; the coalescer-off arm of b2h reads once per answered request. Zero rows is a pass;
-- in a main campaign an arm with no valid run is a row.
SELECT 'direct-within-pool' AS problem, e.bench, e.arm, e.rep, e.value AS backends, r.pool AS pool FROM exact_values e JOIN valid r USING (dir)
JOIN (SELECT max(pool) AS pool FROM r WHERE bench = 'b1') p ON true
WHERE e.bench = 'b1' AND e.arm = 'direct' AND e.metric = 'backends_peak' AND e.value <= p.pool
UNION ALL
SELECT 'proxy-above-pool', e.bench, e.arm, e.rep, e.value, r.pool FROM exact_values e JOIN valid r USING (dir)
WHERE e.bench = 'b1' AND r.kind <> 'direct' AND e.metric IN ('backends_peak', 'pool_peak') AND e.value > r.pool
UNION ALL
SELECT 'off-not-one-read-per-request', e.bench, e.arm, e.rep, e.value, o.value FROM exact_values e JOIN valid r USING (dir)
JOIN exact_values o ON o.dir = e.dir AND o.metric = 'ok'
WHERE e.bench = 'b2h' AND e.arm = 'off' AND e.metric = 'hot_reads' AND e.value <> o.value
UNION ALL
SELECT 'no-valid-run', b.bench, b.arm, -1, 0, 0 FROM (VALUES ('b1', 'direct'), ('b1', 'proxy'), ('b2h', 'off')) b(bench, arm)
WHERE b.bench IN (SELECT bench FROM r) AND (SELECT max(phase) FROM r) = 'main' AND NOT EXISTS (SELECT 1 FROM valid v WHERE v.bench = b.bench AND v.arm = b.arm)
ORDER BY 1, 2, 3, 4;
