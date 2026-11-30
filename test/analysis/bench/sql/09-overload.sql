-- requires: process goroutines, heap_inuse_bytes, open_fds; engine requests_queued_peak, queue_capacity, requests_shed, clients_connected,
--   database_open; admission queued_peak, capacity, tenants, fair_states, active_tenants; coalescer table_size, no_share; loadgen completed
-- Sustained overload (b5) on the real binary, per valid run: every level gauge at three points of the load (a third, two thirds and
-- the end of the measured part) has its last step within tolerance and does not grow at every step past it; the queue never held
-- more than its capacity; requests were shed and answered (the overload happened and the counters moved); after the load the
-- goroutines are back within 2 x pool + 16 of their count before it. Zero rows is a pass; no valid b5 run is a row.
-- The engine gauge may read capacity + 1 only in the two campaigns recorded before chunk 8's ordering fault was fixed
-- (queue_gauge_measured_before_fix: a push that evicted the oldest request counted the newcomer first); every other campaign gets
-- no allowance, and the admission queue's own queued_peak never gets one. Missing inputs are rows: a gauge with no value at a point, a run with no engine, admission or load tool rows, no b5 run at all
-- in a manifest that names b5, and an empty manifest.
SELECT 'level' AS check_name, v.rep, l.component || '.' || l.metric AS gauge, l.level || ': ' || coalesce(l.a::VARCHAR, 'missing') || ', ' || coalesce(l.b::VARCHAR, 'missing') || ', ' || coalesce(l.c::VARCHAR, 'missing') || ' (tolerance ' || coalesce(round(l.tol)::VARCHAR, '?') || ')' AS detail
FROM level_checks l JOIN valid v USING (dir) WHERE l.bench = 'b5' AND l.level <> 'ok'
UNION ALL
SELECT 'queue-above-capacity', v.rep, 'engine.requests_queued_peak', coalesce(q.peak::VARCHAR, 'missing') || ' > ' || coalesce(q.cap::VARCHAR, 'missing')
FROM valid v LEFT JOIN (SELECT dir, max(value) FILTER (WHERE metric = 'requests_queued_peak') AS peak, max(value) FILTER (WHERE metric = 'queue_capacity') AS cap
                   FROM gw_final WHERE component = 'engine' AND tenant = '' GROUP BY dir) q USING (dir)
WHERE v.bench = 'b5' AND (q.peak IS NULL OR q.cap IS NULL
  OR q.peak > q.cap + CASE WHEN v.campaign IN (SELECT campaign FROM queue_gauge_measured_before_fix) THEN 1 ELSE 0 END)
UNION ALL
SELECT 'admission-above-capacity', v.rep, 'admission.queued_peak', coalesce(q.peak::VARCHAR, 'missing') || ' > ' || coalesce(q.cap::VARCHAR, 'missing')
FROM valid v LEFT JOIN (SELECT dir, max(value) FILTER (WHERE metric = 'queued_peak') AS peak, max(value) FILTER (WHERE metric = 'capacity') AS cap
                   FROM gw_final WHERE component = 'admission' AND tenant = '' GROUP BY dir) q USING (dir)
WHERE v.bench = 'b5' AND (q.peak IS NULL OR q.cap IS NULL OR q.peak > q.cap)
UNION ALL
SELECT 'not-overloaded', v.rep, 'engine.requests_shed', 'shed ' || coalesce(g.shed::VARCHAR, 'missing') || ', ok ' || coalesce(t.ok::VARCHAR, 'missing')
FROM valid v LEFT JOIN gw_totals g USING (dir) LEFT JOIN lg_totals t USING (dir) WHERE v.bench = 'b5' AND (coalesce(g.shed, 0) = 0 OR coalesce(t.ok, 0) = 0)
UNION ALL
SELECT 'goroutines-after-load', v.rep, 'process.goroutines', 'before ' || coalesce(l.before::VARCHAR, 'missing') || ', after ' || coalesce(l.after::VARCHAR, 'missing') || ', pool ' || coalesce(v.pool::VARCHAR, 'missing')
FROM level_checks l JOIN valid v USING (dir)
WHERE l.bench = 'b5' AND l.component = 'process' AND l.metric = 'goroutines' AND (l.after IS NULL OR l.before IS NULL OR l.after > l.before + 2 * v.pool + 16)
UNION ALL
SELECT 'no-valid-run', -1, 'b5', 'no valid b5 run' WHERE EXISTS (SELECT 1 FROM r WHERE bench = 'b5') AND NOT EXISTS (SELECT 1 FROM valid WHERE bench = 'b5')
UNION ALL
SELECT 'empty-manifest', -1, '', 'bench.csv names no run' WHERE NOT EXISTS (SELECT 1 FROM r)
ORDER BY 1, 2, 3;
