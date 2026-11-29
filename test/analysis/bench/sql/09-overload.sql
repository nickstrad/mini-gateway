-- requires: process goroutines, heap_inuse_bytes, open_fds; engine requests_queued_peak, queue_capacity, requests_shed, clients_connected,
--   database_open; admission queued_peak, capacity, tenants, fair_states, active_tenants; coalescer table_size, no_share; loadgen completed
-- Sustained overload (b5) on the real binary, per valid run: every level gauge at three points of the load (a third, two thirds and
-- the end of the measured part) has its last step within tolerance and does not grow at every step past it; the queue never held
-- more than its capacity; requests were shed and answered (the overload happened and the counters moved); after the load the
-- goroutines are back within 2 x pool + 16 of their count before it. Zero rows is a pass; no valid b5 run is a row.
-- The engine's requests_queued_peak may pass queue_capacity by exactly 1 (engine_queued_slack): a push that evicts the oldest
-- request counts the newcomer before the evicted one is answered 53M01; the admission queue's own queued_peak may not pass capacity.
SELECT 'level' AS check_name, v.rep, l.component || '.' || l.metric AS gauge, l.a || ', ' || l.b || ', ' || l.c || ' (tolerance ' || round(l.tol) || ')' AS detail
FROM level_checks l JOIN valid v USING (dir) WHERE l.bench = 'b5' AND l.level <> 'ok'
UNION ALL
SELECT 'queue-above-capacity', v.rep, 'engine.requests_queued_peak', q.peak || ' > ' || q.cap
FROM valid v JOIN (SELECT dir, max(value) FILTER (WHERE metric = 'requests_queued_peak') AS peak, max(value) FILTER (WHERE metric = 'queue_capacity') AS cap
                   FROM gw_final WHERE component = 'engine' GROUP BY dir) q USING (dir)
WHERE v.bench = 'b5' AND (q.peak IS NULL OR q.cap IS NULL OR q.peak > q.cap + (SELECT slack FROM engine_queued_slack))
UNION ALL
SELECT 'admission-above-capacity', v.rep, 'admission.queued_peak', q.peak || ' > ' || q.cap
FROM valid v JOIN (SELECT dir, max(value) FILTER (WHERE metric = 'queued_peak') AS peak, max(value) FILTER (WHERE metric = 'capacity') AS cap
                   FROM gw_final WHERE component = 'admission' AND tenant = '' GROUP BY dir) q USING (dir)
WHERE v.bench = 'b5' AND (q.peak IS NULL OR q.cap IS NULL OR q.peak > q.cap)
UNION ALL
SELECT 'not-overloaded', v.rep, 'engine.requests_shed', 'shed ' || coalesce(g.shed, 0) || ', ok ' || coalesce(t.ok, 0)
FROM valid v JOIN gw_totals g USING (dir) JOIN lg_totals t USING (dir) WHERE v.bench = 'b5' AND (coalesce(g.shed, 0) = 0 OR coalesce(t.ok, 0) = 0)
UNION ALL
SELECT 'goroutines-after-load', v.rep, 'process.goroutines', 'before ' || l.before || ', after ' || l.after || ', pool ' || v.pool
FROM level_checks l JOIN valid v USING (dir)
WHERE l.bench = 'b5' AND l.component = 'process' AND l.metric = 'goroutines' AND (l.after IS NULL OR l.before IS NULL OR l.after > l.before + 2 * v.pool + 16)
UNION ALL
SELECT 'no-valid-run', -1, 'b5', 'no valid b5 run' WHERE EXISTS (SELECT 1 FROM r WHERE bench = 'b5') AND NOT EXISTS (SELECT 1 FROM valid WHERE bench = 'b5')
ORDER BY 1, 2, 3;
