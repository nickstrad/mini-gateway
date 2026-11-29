-- requires: process goroutines, heap_inuse_bytes, open_fds; engine clients_connected, database_open; admission tenants, fair_states,
--   active_tenants; coalescer table_size, no_share; loadgen completed per segment
-- Soak: one gateway under steady load with the tenant window moving every segment. Every level gauge at three points (a third, two
-- thirds and the end of the soak, each half a segment early) has its last step within tolerance and does not grow at every step
-- past it; every segment answered requests; the tenant queues were created and removed (churn happened). Zero rows is a pass.
SELECT 'level' AS check_name, l.component || '.' || l.metric AS gauge, l.a || ', ' || l.b || ', ' || l.c || ' (tolerance ' || round(l.tol) || ')' AS detail
FROM level_checks l WHERE l.bench = 'soak' AND l.level <> 'ok'
UNION ALL
SELECT 'segment-answered-nothing', 's' || v.rep, coalesce(t.ok, 0)::VARCHAR FROM valid v LEFT JOIN lg_totals t USING (dir)
WHERE v.bench = 'soak' AND coalesce(t.ok, 0) = 0
UNION ALL
SELECT 'segment-invalid', 's' || i.rep, i.reason || ': ' || i.detail FROM invalid i WHERE i.bench = 'soak'
UNION ALL
SELECT 'no-churn', 'admission.tenants_removed', coalesce(max(value), 0)::VARCHAR FROM gw_final
WHERE component = 'admission' AND metric = 'tenants_removed' AND dir IN (SELECT dir FROM r WHERE bench = 'soak') HAVING coalesce(max(value), 0) = 0 AND EXISTS (SELECT 1 FROM r WHERE bench = 'soak')
ORDER BY 1, 2;
