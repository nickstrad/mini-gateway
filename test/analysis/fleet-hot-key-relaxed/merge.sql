-- requires: engine.requests_received fleet.instances pool.open
-- claim: fleet-hot-key-relaxed: the final flush of every instance, summed (counters and gauges) or maximised (high-water marks) per metric and labels, and its histogram buckets added per bucket, equals the obs.Merge output the test wrote beside the run; the run holds as many distinct instances as run.csv says.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH merged AS (
    SELECT run_id, component, metric, kind, merge, coalesce(tenant, '') AS tenant, coalesce(outcome, '') AS outcome,
           coalesce(reason, '') AS reason, coalesce(mode, '') AS mode, value
    FROM read_csv(list_transform(getvariable('run_files'), lambda x: replace(x, '/run.csv', '/merge.csv')), header = true,
      columns = {'run_id': 'VARCHAR', 'component': 'VARCHAR', 'metric': 'VARCHAR', 'kind': 'VARCHAR', 'merge': 'VARCHAR',
                 'tenant': 'VARCHAR', 'outcome': 'VARCHAR', 'reason': 'VARCHAR', 'mode': 'VARCHAR', 'value': 'BIGINT'})
), summed AS (
    SELECT f.run_id, f.component, f.metric, f.tenant, f.outcome, f.reason, f.mode, sum(f.value) AS s, max(f.value) AS mx
    FROM final f GROUP BY ALL
)
SELECT m.run_id || ': ' || m.component || '.' || m.metric || ' [' || m.tenant || '|' || m.outcome || '|' || m.reason || '|' || m.mode || ']: merge ' ||
       m.value || ', SQL ' || coalesce(CASE WHEN m.merge = 'max' THEN s.mx ELSE s.s END, -1)
FROM merged m LEFT JOIN summed s USING (run_id, component, metric, tenant, outcome, reason, mode)
WHERE m.value IS DISTINCT FROM (CASE WHEN m.merge = 'max' THEN s.mx ELSE s.s END)
UNION ALL
SELECT s.run_id || ': ' || s.component || '.' || s.metric || ' has final rows and no merged value'
FROM summed s WHERE NOT EXISTS (SELECT 1 FROM merged m WHERE m.run_id = s.run_id AND m.component = s.component AND m.metric = s.metric
  AND m.tenant = s.tenant AND m.outcome = s.outcome AND m.reason = s.reason AND m.mode = s.mode)
UNION ALL
SELECT r.run_id || ': no merged rows' FROM runs r WHERE NOT EXISTS (SELECT 1 FROM merged m WHERE m.run_id = r.run_id))
UNION ALL
(WITH mh AS (
    SELECT run_id, component, metric, coalesce(tenant, '') AS tenant, coalesce(outcome, '') AS outcome, coalesce(reason, '') AS reason,
           coalesce(mode, '') AS mode, bucket_lo, bucket_hi, count
    FROM read_csv(list_transform(getvariable('run_files'), lambda x: replace(x, '/run.csv', '/merge_hist.csv')), header = true,
      columns = {'run_id': 'VARCHAR', 'component': 'VARCHAR', 'metric': 'VARCHAR', 'tenant': 'VARCHAR', 'outcome': 'VARCHAR',
                 'reason': 'VARCHAR', 'mode': 'VARCHAR', 'unit': 'VARCHAR', 'bucket_lo': 'BIGINT', 'bucket_hi': 'BIGINT', 'count': 'BIGINT'})
), sh AS (
    SELECT run_id, component, metric, tenant, outcome, reason, mode, bucket_lo, sum(count) AS c
    FROM final_hist GROUP BY ALL
)
SELECT coalesce(a.run_id, b.run_id) || ': histogram ' || coalesce(a.component, b.component) || '.' || coalesce(a.metric, b.metric) ||
       ' bucket ' || coalesce(a.bucket_lo, b.bucket_lo) || ': merge ' || coalesce(a.count, -1) || ', SQL ' || coalesce(b.c, -1)
FROM mh a FULL OUTER JOIN sh b USING (run_id, component, metric, tenant, outcome, reason, mode, bucket_lo)
WHERE a.count IS DISTINCT FROM b.c)
UNION ALL
SELECT 'no run of fleet-hot-key-relaxed' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-hot-key-relaxed');
