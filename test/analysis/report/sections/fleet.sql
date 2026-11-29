-- Fleet runs, read by scripts/report.sh in its own session after test/analysis/views.sql, preamble.sql,
-- load.sql and select.sql over every complete run, with SET VARIABLE merge_files = [...] (the merge.csv
-- of every run directory that has one, and a header-only merge.csv that belongs to no run).
-- A fleet run is a run whose run.csv says more than one instance or whose metrics.csv holds more than
-- one. Tagged rows, tab separated, sorted:
--   R <run id> <scenario> <instances in run.csv> <distinct instances in metrics.csv> <their names> <merge.csv: yes or no>
--   V <run id> <metric number> <metric> <merge rule> <instance, ~fleet or ~merge.csv> <value>
--   B <check: instances or merge> <run id> <detail of one failure>
-- An instance's value is its own last flush; the fleet value combines the instances' last flushes the way
-- obs.Merge does (sum, or max for high-water marks), label row by label row; merge.csv is what the test
-- wrote with obs.Merge.
CREATE TEMP TABLE fm AS SELECT * FROM (VALUES
  (1, 'engine requests received', 'engine', 'requests_received', '', 'sum'),
  (2, 'engine requests completed', 'engine', 'requests_completed', '', 'sum'),
  (3, 'engine requests shed', 'engine', 'requests_shed', '', 'sum'),
  (4, 'engine refused fast while draining', 'engine', 'drain_outcomes', 'refused_fast', 'sum'),
  (5, 'engine clients cut', 'engine', 'cut', '', 'sum'),
  (6, 'engine database connections open, peak', 'engine', 'database_open_peak', '', 'max'),
  (7, 'pool dials', 'pool', 'dials', '', 'sum')
) t(idx, label, component, metric, outcome, rule);

CREATE TEMP TABLE fleet_runs AS
SELECT r.run_id, r.scenario, r.instances AS declared, coalesce(n.k, 0) AS seen, coalesce(n.names, '') AS names,
       list_contains(list_transform(getvariable('merge_files'), lambda x: regexp_replace(x, '/merge\.csv$', '/run.csv')),
                     (SELECT any_value(d.filename) FROM run_dirs d WHERE d.run_id = r.run_id)) AS has_merge
FROM runs r
LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k, string_agg(DISTINCT instance, ',' ORDER BY instance) AS names
           FROM metrics GROUP BY run_id) n USING (run_id)
WHERE r.instances > 1 OR coalesce(n.k, 0) > 1;

CREATE TEMP TABLE inst AS
SELECT DISTINCT run_id, instance FROM metrics WHERE run_id IN (SELECT run_id FROM fleet_runs);

CREATE TEMP TABLE ifinal AS
SELECT m.run_id, m.instance, m.component, m.metric, m.tenant, m.outcome, m.reason, m.mode, m.value
FROM metrics m
JOIN (SELECT run_id, instance, max(flush_seq) AS s FROM metrics
      WHERE run_id IN (SELECT run_id FROM fleet_runs) GROUP BY run_id, instance) l
  ON l.run_id = m.run_id AND l.instance = m.instance AND l.s = m.flush_seq
WHERE EXISTS (SELECT 1 FROM fm WHERE fm.component = m.component AND fm.metric = m.metric);

CREATE TEMP TABLE lm AS
SELECT f.run_id, f.component, f.metric, f.tenant, f.outcome, f.reason, f.mode, x.rule,
       CASE WHEN x.rule = 'max' THEN max(f.value) ELSE sum(f.value) END AS v
FROM ifinal f JOIN fm x ON x.component = f.component AND x.metric = f.metric
GROUP BY f.run_id, f.component, f.metric, f.tenant, f.outcome, f.reason, f.mode, x.rule;

CREATE TEMP TABLE mrg AS
SELECT d.run_id, m.component, m.metric, m.merge, coalesce(m.tenant, '') AS tenant, coalesce(m.outcome, '') AS outcome,
       coalesce(m.reason, '') AS reason, coalesce(m.mode, '') AS mode, m.value
FROM read_csv(getvariable('merge_files'), header = true, filename = true,
  columns = {'run_id': 'VARCHAR', 'component': 'VARCHAR', 'metric': 'VARCHAR', 'kind': 'VARCHAR', 'merge': 'VARCHAR',
             'tenant': 'VARCHAR', 'outcome': 'VARCHAR', 'reason': 'VARCHAR', 'mode': 'VARCHAR', 'value': 'BIGINT'}) m
JOIN run_dirs d ON d.filename = regexp_replace(m.filename, '/merge\.csv$', '/run.csv')
WHERE d.run_id IN (SELECT run_id FROM fleet_runs)
  AND EXISTS (SELECT 1 FROM fm WHERE fm.component = m.component AND fm.metric = m.metric);

SELECT tag, a, b, c, d, e, f FROM (
  SELECT 'R' AS tag, run_id AS a, scenario AS b, declared::VARCHAR AS c, seen::VARCHAR AS d, names AS e,
         CASE WHEN has_merge THEN 'yes' ELSE 'no' END AS f
  FROM fleet_runs
  UNION ALL
  SELECT 'V', i.run_id, lpad(x.idx::VARCHAR, 2, '0'), x.label, x.rule, i.instance,
         coalesce((SELECT sum(f.value) FROM ifinal f
                   WHERE f.run_id = i.run_id AND f.instance = i.instance AND f.component = x.component AND f.metric = x.metric
                     AND (x.outcome = '' OR f.outcome = x.outcome)), 0)::VARCHAR
  FROM inst i CROSS JOIN fm x
  UNION ALL
  SELECT 'V', r.run_id, lpad(x.idx::VARCHAR, 2, '0'), x.label, x.rule, '~fleet',
         coalesce((SELECT sum(l.v) FROM lm l
                   WHERE l.run_id = r.run_id AND l.component = x.component AND l.metric = x.metric
                     AND (x.outcome = '' OR l.outcome = x.outcome)), 0)::VARCHAR
  FROM fleet_runs r CROSS JOIN fm x
  UNION ALL
  SELECT 'V', r.run_id, lpad(x.idx::VARCHAR, 2, '0'), x.label, x.rule, '~merge.csv',
         CASE WHEN r.has_merge THEN coalesce((SELECT sum(g.value) FROM mrg g
                   WHERE g.run_id = r.run_id AND g.component = x.component AND g.metric = x.metric
                     AND (x.outcome = '' OR g.outcome = x.outcome)), 0)::VARCHAR END
  FROM fleet_runs r CROSS JOIN fm x
  UNION ALL
  SELECT 'B', 'instances', run_id,
         run_id || ': ' || seen || ' distinct instances in metrics.csv (' || names || '), run.csv says ' || declared, '', '', ''
  FROM fleet_runs WHERE seen <> declared
  UNION ALL
  SELECT 'B', 'merge', run_id,
         run_id || ': ' || component || '.' || metric || ' [' || tenant || '|' || outcome || '|' || reason || '|' || mode
         || ']: merge.csv ' || coalesce(mv::VARCHAR, '(no row)') || ', SQL ' || coalesce(sv::VARCHAR, '(no row)')
         || CASE WHEN mv IS NOT DISTINCT FROM sv THEN ', merge rule ' || mrule || ' where ' || rule || ' belongs' ELSE '' END, '', '', ''
  FROM (
    SELECT coalesce(a.run_id, b.run_id) AS run_id, coalesce(a.component, b.component) AS component,
           coalesce(a.metric, b.metric) AS metric, coalesce(a.tenant, b.tenant) AS tenant,
           coalesce(a.outcome, b.outcome) AS outcome, coalesce(a.reason, b.reason) AS reason, coalesce(a.mode, b.mode) AS mode,
           a.v AS sv, b.value AS mv, a.rule AS rule, b.merge AS mrule
    FROM (SELECT * FROM lm WHERE run_id IN (SELECT run_id FROM fleet_runs WHERE has_merge)) a
    FULL OUTER JOIN mrg b USING (run_id, component, metric, tenant, outcome, reason, mode)
  )
  WHERE mv IS DISTINCT FROM sv OR mrule IS DISTINCT FROM rule
)
ORDER BY tag, a, b, e, c, d, f;
