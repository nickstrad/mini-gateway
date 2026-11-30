-- requires: every view of views.sql; the carried table (SET VARIABLE carried = '<carried.csv>')
-- The evidence pack: one row per number, from the campaign under root and the carried table of earlier chunks' numbers.
-- Columns: id, claim, number, unit, kind, conditions, arms, runs_valid, runs_total, spread, aa_floor, margin, verdict, run_dirs,
-- confidence, source. Every column is filled ('n/a' where it does not apply).
WITH
invalid AS MATERIALIZED (SELECT * FROM main.invalid),
valid AS MATERIALIZED (SELECT r.* FROM r WHERE NOT EXISTS (SELECT 1 FROM invalid i WHERE i.dir = r.dir)),
arm_stats AS MATERIALIZED (
SELECT v.bench, v.arm, rv.metric, count(*) AS runs_valid, median(rv.value) AS med, min(rv.value) AS lo, max(rv.value) AS hi,
       quantile_cont(rv.value, 0.25) AS q25, quantile_cont(rv.value, 0.75) AS q75, max(rv.worst) AS worst_window
FROM valid v JOIN run_values rv USING (dir) GROUP BY v.bench, v.arm, rv.metric
),
arm_runs AS MATERIALIZED (
SELECT r.bench, r.arm, count(*) AS runs_total, count(*) FILTER (WHERE r.dir IN (SELECT dir FROM valid)) AS runs_valid
FROM r GROUP BY r.bench, r.arm
),
floor AS MATERIALIZED (
WITH stats AS MATERIALIZED (SELECT * FROM arm_stats)
SELECT m.bench, m.metric, m.baseline_arm, m.aa_arm, x.med AS x, a.med AS x_aa, abs(a.med - x.med) AS floor,
       abs(a.med - x.med) / nullif(x.med, 0) AS floor_ratio, x.runs_valid AS x_runs, a.runs_valid AS aa_runs,
       x.lo AS x_lo, x.hi AS x_hi, a.lo AS aa_lo, a.hi AS aa_hi
FROM (SELECT DISTINCT bench, metric, baseline_arm, aa_arm FROM margins WHERE direction <> 'none' AND bench IN (SELECT bench FROM r)) m
LEFT JOIN stats x ON x.bench = m.bench AND x.arm = m.baseline_arm AND x.metric = m.metric
LEFT JOIN stats a ON a.bench = m.bench AND a.arm = m.aa_arm AND a.metric = m.metric
),
verdicts AS MATERIALIZED (
WITH stats AS MATERIALIZED (SELECT * FROM arm_stats)
SELECT m.bench, m.metric, m.baseline_arm, m.aa_arm, m.candidate_arm, m.direction, m.margin_ratio, m.min_valid_runs, m.claim,
  x.med AS x, a.med AS x_aa, y.med AS y, abs(a.med - x.med) AS floor, m.margin_ratio * x.med AS margin,
  coalesce(x.runs_valid, 0) AS x_runs, coalesce(a.runs_valid, 0) AS aa_runs, coalesce(y.runs_valid, 0) AS y_runs,
  y.med / nullif(x.med, 0) AS ratio, y.med - x.med AS diff,
  x.lo AS x_lo, x.hi AS x_hi, y.lo AS y_lo, y.hi AS y_hi, a.lo AS aa_lo, a.hi AS aa_hi, x.worst_window AS x_worst, y.worst_window AS y_worst,
  CASE
    WHEN coalesce(x.runs_valid, 0) < m.min_valid_runs OR coalesce(y.runs_valid, 0) < m.min_valid_runs OR coalesce(a.runs_valid, 0) < m.min_valid_runs
      THEN 'invalid'
    WHEN NOT plant_on('ignore-floor') AND m.margin_ratio * x.med <= 2 * abs(a.med - x.med) THEN 'inconclusive'
    WHEN abs(y.med - x.med) < m.margin_ratio * x.med THEN 'no difference'
    WHEN m.direction = 'higher' AND y.med > x.med THEN 'in our favour'
    WHEN m.direction = 'lower' AND y.med < x.med THEN 'in our favour'
    WHEN m.direction = 'not-higher' AND y.med < x.med THEN 'in our favour'
    ELSE 'against'
  END AS verdict
FROM (SELECT * FROM margins WHERE direction <> 'none' AND bench IN (SELECT bench FROM r)) m
LEFT JOIN stats x ON x.bench = m.bench AND x.arm = m.baseline_arm AND x.metric = m.metric
LEFT JOIN stats a ON a.bench = m.bench AND a.arm = m.aa_arm AND a.metric = m.metric
LEFT JOIN stats y ON y.bench = m.bench AND y.arm = m.candidate_arm AND y.metric = m.metric
),
exact_stats AS MATERIALIZED (
SELECT v.bench, v.arm, e.metric, count(*) AS runs_valid, min(e.value) AS lo, max(e.value) AS hi, median(e.value) AS med, max(e.value) - min(e.value) AS spread
FROM valid v JOIN exact_values e USING (dir) GROUP BY v.bench, v.arm, e.metric
),
statement AS (SELECT * FROM (VALUES
  ('b1', 'kv point read, about 0.1 ms, below limit.threshold'), ('b2h', 'view over pg_sleep(0.2), above the default limit.threshold (raised to 2500ms)'),
  ('b2z', 'view over pg_sleep(0.01), below limit.threshold'), ('b3', 'flooder pg_sleep(0.02), quiet pg_sleep(0.01), below limit.threshold'),
  ('b4', 'kv point read, below limit.threshold'), ('b4s', 'kv point read after a reconnect, below limit.threshold'),
  ('b5', 'view over pg_sleep(0.02), below limit.threshold'), ('soak', 'kv point read, below limit.threshold')) t(bench, stmt)),
bench_cond AS (
  SELECT r.bench, r.arm,
    'profile ' || max(r.profile) || '; conns ' || max(r.conns) || '; tenants ' || max(r.tenants) || '; rate ' || max(r.rate) || '/s'
    || CASE WHEN max(r.capacity) IS NOT NULL THEN ' = ' || max(r.rate_permille) || ' permille of calibrated ' || max(r.capacity) || '/s' ELSE ' (declared)' END
    || '; statement ' || coalesce(max(s.stmt), '?') || '; limit moved ' || CASE WHEN max(e.limit_moved) > 0 THEN 'yes' WHEN max(e.limit_moved) = 0 THEN 'no' ELSE 'n/a' END
    || '; queue ' || coalesce(nullif(max(r.queue_rule), ''), 'n/a') || ' interval ' || coalesce(max(m.queue_interval), 'n/a') || ' target ' || coalesce(max(m.queue_target), 'n/a')
    || '; pool ' || coalesce(max(r.pool)::VARCHAR, 'n/a (direct)') || '; coalesce ' || coalesce(nullif(max(r.coalesce_mode), ''), 'n/a') || '/' || coalesce(nullif(max(r.coalesce_join), ''), 'n/a')
    || '; client TLS ' || max(r.client_tls) || '; retry ' || coalesce(nullif(max(r.retry_mode), ''), 'n/a') || '; process ' || max(r.kind) || coalesce(' ' || nullif(max(r.edit), ''), '')
    || CASE WHEN bool_or(r.closed_loop) THEN '; closed loop' ELSE '; open loop' END
    || '; departures from shipped defaults: ' || coalesce(nullif(max(r.departures), ''), 'none')
    || CASE WHEN max(r.kind) <> 'direct' THEN '; obs.detail=true and obs.csv set in every gateway run' ELSE '' END || '; 1 instance' AS cond
  FROM r LEFT JOIN statement s USING (bench) LEFT JOIN manifest m ON m.dir = r.dir
  LEFT JOIN (SELECT dir, CASE WHEN coalesce(limit_decreases, 0) > 0 OR limit_lowest < limit_ceiling THEN 1 ELSE 0 END AS limit_moved FROM gw_totals) e ON e.dir = r.dir
  GROUP BY r.bench, r.arm),
commit AS (SELECT coalesce(nullif(max(margins_commit), ''), 'not committed') AS c, max(campaign) AS campaign FROM r),
dirs AS (SELECT bench, arm, max(campaign) || ':runs/' || bench || '/' || arm || '/r*' || ' (' || count(*) || ' runs)' AS d FROM r GROUP BY bench, arm),
exact_ids AS (SELECT * FROM (VALUES
  ('b1', 'connected', 'h1', '12', 'clients'), ('b1', 'refused_at_connect', 'h1', '12', 'clients'), ('b1', 'backends_peak', 'h1', '12', 'backends'),
  ('b1', 'pool_peak', 'h1', '12', 'connections'), ('b2h', 'hot_reads', 'h2.hot', '13', 'database reads per burst of 300 identical reads over 100 connections (three waves of 100, not chunk 11''s one burst of 1,000 clients)'), ('b2h', 'requests', 'h2.hot', '13', 'requests'),
  ('b2z', 'zipf_reads', 'h2.zipf', '13', 'database reads'), ('b2z', 'read_share_ppm', 'h2.zipf', '13', 'ppm of answered reads'),
  ('b3', 'quiet_ok', 'h3', '14', 'quiet requests answered'), ('b3', 'quiet_intended', 'h3', '14', 'quiet requests intended'),
  ('b3', 'flooder_shed_share_ppm', 'h3', '15', 'ppm of refusals'), ('b3', 'refused', 'h3', '15', 'requests refused'),
  ('b5', 'refused', 'overload', '17', 'requests refused'), ('b5', 'ok', 'overload', '17', 'requests answered')) t(bench, metric, prefix, claim, unit)),
exact_rows AS (
  SELECT x.prefix || '.' || e.arm || '.' || e.metric AS id, x.claim, e.med::BIGINT::VARCHAR AS number, x.unit, 'measured-real-exact' AS kind, c.cond AS conditions,
    e.arm AS arms, e.runs_valid::VARCHAR AS runs_valid, n.runs_total::VARCHAR AS runs_total, 'min-max ' || e.lo || '..' || e.hi || ' (spread ' || e.spread || ')' AS spread,
    'n/a' AS aa_floor, 'n/a' AS margin, 'exact' AS verdict, d.d AS run_dirs,
    'measured-real-exact; wrong if the counter or the sampler missed events (pg_stat_activity is sampled every 100 ms, high-water marks are kept); '
      || CASE WHEN e.spread = 0 THEN 'high: exact, the same on every valid run' ELSE 'medium: exact per run but it varies over runs' END AS confidence,
    '20-evidence.sql exact_rows; 05-h1.sql, 06-h2.sql, 07-h3.sql; ' || (SELECT c FROM commit) AS source
  FROM exact_stats e JOIN exact_ids x USING (bench, metric) JOIN bench_cond c USING (bench, arm) JOIN arm_runs n USING (bench, arm) JOIN dirs d USING (bench, arm)),
verdict_rows AS (
  SELECT CASE v.bench WHEN 'b3' THEN 'h3.' || replace(v.baseline_arm, 'full-', '') || '.' || replace(v.metric, '_ns', '') || '_ratio'
                       WHEN 'b4' THEN 'tls.statement.' || replace(v.metric, '_ns', '') || '_cost'
                       WHEN 'b4s' THEN 'tls.reconnect.' || replace(replace(v.metric, 'reconnect_', ''), '_ns', '') || '_cost'
                       WHEN 'b2z' THEN 'h2.zipf.' || v.candidate_arm || '.' || replace(v.metric, '_ns', '')
                       ELSE v.bench || '.' || v.candidate_arm || '.' || v.metric END AS id,
    CASE v.bench WHEN 'b3' THEN '14' WHEN 'b4' THEN '16' WHEN 'b4s' THEN '16' WHEN 'b2z' THEN '13' WHEN 'b1' THEN '12' ELSE 'n/a' END AS claim,
    CASE WHEN v.bench IN ('b3', 'b1') THEN coalesce(round(v.ratio, 3)::VARCHAR, 'not measured')
         WHEN v.bench IN ('b4', 'b4s') THEN coalesce(v.diff::BIGINT::VARCHAR, 'not measured') ELSE coalesce(v.y::BIGINT::VARCHAR, 'not measured') END AS number,
    CASE WHEN v.bench IN ('b3', 'b1') THEN 'ratio ' || v.candidate_arm || ' / ' || v.baseline_arm
         WHEN v.bench IN ('b4', 'b4s') THEN 'ns, ' || v.candidate_arm || ' minus ' || v.baseline_arm ELSE CASE WHEN v.metric LIKE '%_ns' THEN 'ns' ELSE v.metric END END AS unit,
    'measured-real-timed' AS kind, c.cond || '; candidate: ' || cc.cond AS conditions,
    'baseline ' || v.baseline_arm || ', candidate ' || v.candidate_arm || ', A/A ' || v.aa_arm AS arms,
    v.baseline_arm || ' ' || v.x_runs || ', ' || v.candidate_arm || ' ' || v.y_runs || ', ' || v.aa_arm || ' ' || v.aa_runs AS runs_valid,
    v.baseline_arm || ' ' || coalesce(nb.runs_total, 0) || ', ' || v.candidate_arm || ' ' || coalesce(ny.runs_total, 0) || ', ' || v.aa_arm || ' ' || coalesce(na.runs_total, 0) AS runs_total,
    'min-max: baseline ' || coalesce(v.x_lo::VARCHAR, '?') || '..' || coalesce(v.x_hi::VARCHAR, '?') || ', candidate ' || coalesce(v.y_lo::VARCHAR, '?') || '..'
      || coalesce(v.y_hi::VARCHAR, '?') || ', A/A ' || coalesce(v.aa_lo::VARCHAR, '?') || '..' || coalesce(v.aa_hi::VARCHAR, '?')
      || '; medians ' || coalesce(v.x::BIGINT::VARCHAR, '?') || ' / ' || coalesce(v.y::BIGINT::VARCHAR, '?') || '; worst windows ' || coalesce(v.x_worst::VARCHAR, '?') || ' / ' || coalesce(v.y_worst::VARCHAR, '?') AS spread,
    coalesce(v.floor::BIGINT::VARCHAR, 'not measured') AS aa_floor,
    v.margin_ratio || ' x baseline = ' || coalesce(v.margin::BIGINT::VARCHAR, '?') || ', ' || v.direction || ' (margins ' || (SELECT c FROM commit) || ')' AS margin,
    v.verdict, d.d || '; ' || dc.d AS run_dirs,
    'measured-real-timed; wrong if host noise between runs exceeds the margin (the A/A floor beside it), or if generator and gateway competing for 4 cores changes the arms differently; '
      || CASE v.verdict WHEN 'inconclusive' THEN 'low: the floor is as large as the margin' WHEN 'invalid' THEN 'none: too few valid runs'
         ELSE 'medium at best: a ratio of medians over interleaved runs on a shared VM' END AS confidence,
    '04-verdict.sql, margins row ' || v.bench || ' ' || v.metric || ' ' || v.candidate_arm || '; ' || (SELECT c FROM commit) AS source
  FROM verdicts v JOIN bench_cond c ON c.bench = v.bench AND c.arm = v.baseline_arm
  LEFT JOIN bench_cond cc ON cc.bench = v.bench AND cc.arm = v.candidate_arm
  LEFT JOIN dirs d ON d.bench = v.bench AND d.arm = v.baseline_arm LEFT JOIN dirs dc ON dc.bench = v.bench AND dc.arm = v.candidate_arm
  LEFT JOIN arm_runs nb ON nb.bench = v.bench AND nb.arm = v.baseline_arm LEFT JOIN arm_runs ny ON ny.bench = v.bench AND ny.arm = v.candidate_arm
  LEFT JOIN arm_runs na ON na.bench = v.bench AND na.arm = v.aa_arm),
floor_rows AS (
  SELECT f.bench || '.' || f.baseline_arm || '.' || f.metric || '.aa_floor' AS id, '7' AS claim, coalesce(f.floor::BIGINT::VARCHAR, 'not measured') AS number, 'ns (or the metric unit)' AS unit,
    'measured-real-timed' AS kind, c.cond AS conditions, f.baseline_arm || ' against ' || f.aa_arm AS arms,
    f.baseline_arm || ' ' || coalesce(f.x_runs, 0) || ', ' || f.aa_arm || ' ' || coalesce(f.aa_runs, 0) AS runs_valid, 'see arms' AS runs_total,
    'medians ' || coalesce(f.x::BIGINT::VARCHAR, '?') || ' / ' || coalesce(f.x_aa::BIGINT::VARCHAR, '?') || '; floor ' || coalesce(round(100 * f.floor_ratio, 1)::VARCHAR, '?') || '% of the baseline' AS spread,
    coalesce(f.floor::BIGINT::VARCHAR, 'not measured') AS aa_floor, 'n/a' AS margin,
    CASE WHEN f.floor IS NULL THEN 'invalid' WHEN f.floor_ratio < 0.5 THEN 'no difference' ELSE 'inconclusive' END AS verdict,
    d.d AS run_dirs, 'measured-real-timed; the noise of this VM between two identical arms; wrong if both arms shared a slow period; medium: a median of interleaved runs' AS confidence,
    '03-floor.sql; ' || (SELECT c FROM commit) AS source
  FROM floor f JOIN bench_cond c ON c.bench = f.bench AND c.arm = f.baseline_arm LEFT JOIN dirs d ON d.bench = f.bench AND d.arm = f.baseline_arm),
derived_rows AS (
  SELECT 'h1.clients_per_pool' AS id, '12' AS claim, round(max(r.conns)::DOUBLE / max(r.pool), 2)::VARCHAR AS number, 'clients per database connection' AS unit,
    'derived' AS kind, 'b1: conns / pool of the proxy arm (rows h1.proxy.connected and the manifest pool)' AS conditions, 'proxy' AS arms,
    'n/a' AS runs_valid, 'n/a' AS runs_total, 'n/a' AS spread, 'n/a' AS aa_floor, 'n/a' AS margin, 'exact' AS verdict, max(d.d) AS run_dirs,
    'derived from two exact numbers; high' AS confidence, '20-evidence.sql derived_rows' AS source
  FROM r JOIN dirs d USING (bench, arm) WHERE r.bench = 'b1' AND r.arm = 'proxy' HAVING count(*) > 0),
level_rows AS (
  SELECT CASE l.bench WHEN 'b5' THEN 'overload.' ELSE 'soak.' END || l.component || '.' || l.metric || '.last_step' AS id, CASE l.bench WHEN 'b5' THEN '17' ELSE '20' END AS claim,
    max(abs(l.c - l.b))::BIGINT::VARCHAR AS number, CASE WHEN l.metric LIKE '%bytes' THEN 'bytes' ELSE 'count' END AS unit,
    CASE WHEN l.metric LIKE 'heap%' THEN 'measured-real-timed' ELSE 'measured-real-exact' END AS kind,
    max(c.cond) || '; points a third, two thirds and the end of the load; tolerance ' || max(round(l.tol)) AS conditions, max(l.bench) AS arms,
    count(*)::VARCHAR AS runs_valid, count(*)::VARCHAR AS runs_total,
    'levels a, b, c: ' || string_agg(l.a || ', ' || l.b || ', ' || l.c, '; ' ORDER BY v.rep) AS spread, 'n/a' AS aa_floor, 'tolerance ' || max(round(l.tol)) AS margin,
    CASE WHEN bool_and(l.level = 'ok') THEN 'no difference' ELSE 'against' END AS verdict, max(d.d) AS run_dirs,
    'three-point growth on the real binary; wrong if growth is slower than the run can show; medium: one machine, run length minutes' AS confidence,
    CASE l.bench WHEN 'b5' THEN '09-overload.sql' ELSE '14-soak.sql' END || ' level_checks' AS source
  FROM level_checks l JOIN valid v USING (dir) JOIN bench_cond c ON c.bench = v.bench AND c.arm = v.arm JOIN dirs d ON d.bench = v.bench AND d.arm = v.arm
  GROUP BY l.bench, l.component, l.metric),
after_rows AS (
  SELECT 'overload.goroutines_after_load' AS id, '17' AS claim, max(l.after - l.before)::VARCHAR AS number, 'goroutines above the count before the load' AS unit,
    'measured-real-exact' AS kind, max(c.cond) || '; before = the last flush before the load, after = the last flush after the idle period' AS conditions, 'overload' AS arms,
    count(*)::VARCHAR AS runs_valid, count(*)::VARCHAR AS runs_total, 'before, after: ' || string_agg(l.before || ', ' || l.after, '; ' ORDER BY v.rep) AS spread, 'n/a' AS aa_floor,
    '2 x pool + 16 = ' || max(2 * v.pool + 16) AS margin, CASE WHEN bool_and(l.after <= l.before + 2 * v.pool + 16) THEN 'no difference' ELSE 'against' END AS verdict,
    max(d.d) AS run_dirs, 'measured-real-exact count of goroutines; wrong if idle pool connections hide a leak of the same size; medium' AS confidence,
    '09-overload.sql goroutines-after-load' AS source
  FROM level_checks l JOIN valid v USING (dir) JOIN bench_cond c ON c.bench = v.bench AND c.arm = v.arm JOIN dirs d ON d.bench = v.bench AND d.arm = v.arm
  WHERE l.bench = 'b5' AND l.component = 'process' AND l.metric = 'goroutines' HAVING count(*) > 0),
queue_rows AS (
  SELECT 'overload.' || q.component || '.queued_peak' AS id, '17' AS claim, max(q.peak)::VARCHAR AS number,
    'requests at the peak, against a capacity of ' || max(q.cap) AS unit, 'measured-real-exact' AS kind,
    max(c.cond) || '; ' || CASE q.component WHEN 'engine' THEN 'engine requests_queued_peak against queue_capacity'
      ELSE 'admission queued_peak against capacity' END
      || CASE WHEN bool_and(v.campaign IN (SELECT campaign FROM queue_gauge_measured_before_fix)) THEN '; measured before the fix of the engine gauge''s ordering' ELSE '' END AS conditions, 'overload' AS arms, count(*)::VARCHAR AS runs_valid, count(*)::VARCHAR AS runs_total,
    'min-max ' || min(q.peak) || '..' || max(q.peak) AS spread, 'n/a' AS aa_floor, 'capacity ' || max(q.cap) AS margin,
    CASE WHEN max(q.peak) <= max(q.cap) THEN 'no difference' ELSE 'against' END AS verdict, max(d.d) AS run_dirs,
    CASE WHEN q.component = 'engine' AND bool_and(v.campaign IN (SELECT campaign FROM queue_gauge_measured_before_fix))
      THEN 'exact gauge, measured before the fix: chunk 8''s engine counted a newcomer before shedding the request its push evicted, so the gauge read capacity + 1 while the queue (admission queued_peak) never passed capacity; fixed in this chunk''s repair, re-measured in row tierr.overload.engine_queued_peak_after_fix; high'
      WHEN q.component = 'engine' THEN 'exact gauge; high'
      ELSE 'exact gauge of the queue itself; high' END AS confidence, '09-overload.sql' AS source
  FROM (SELECT dir, component, max(value) FILTER (WHERE metric IN ('requests_queued_peak', 'queued_peak')) AS peak,
               max(value) FILTER (WHERE metric IN ('queue_capacity', 'capacity')) AS cap
        FROM gw_final WHERE tenant = '' AND ((component = 'engine' AND metric IN ('requests_queued_peak', 'queue_capacity'))
          OR (component = 'admission' AND metric IN ('queued_peak', 'capacity'))) GROUP BY dir, component) q
  JOIN valid v USING (dir) JOIN bench_cond c ON c.bench = v.bench AND c.arm = v.arm JOIN dirs d ON d.bench = v.bench AND d.arm = v.arm
  WHERE v.bench = 'b5' GROUP BY q.component),
validity_rows AS (
  SELECT 'campaign.' || r.bench || '.invalid.' || coalesce(i.reason, 'none') AS id, '9' AS claim, count(DISTINCT i.dir)::VARCHAR AS number, 'runs' AS unit, 'measured-real-exact' AS kind,
    'validity rules of 01-validity.sql: rate and late within 2%, conservation, configuration took effect, foreign CPU, no restart' AS conditions, r.bench AS arms,
    'n/a' AS runs_valid, count(DISTINCT r.dir)::VARCHAR AS runs_total, 'n/a' AS spread, 'n/a' AS aa_floor, 'n/a' AS margin, 'exact' AS verdict,
    (SELECT campaign FROM commit) || ':bench.csv' AS run_dirs, 'a count of rejected runs; high' AS confidence, '01-validity.sql' AS source
  FROM r LEFT JOIN invalid i USING (dir) GROUP BY r.bench, i.reason),
calib AS (
  SELECT schema, regexp_extract(filename, '([^/]+)\.json$', 1) AS name, capacity::BIGINT AS capacity, calibration_id, stopped_by,
    len(steps) AS steps, conditions['extra.when'] AS when_, conditions['extra.target'] AS target
  FROM read_json(getvariable('root') || '/calibration/*.json', filename = true, format = 'auto',
    columns = {'schema': 'VARCHAR', 'calibration_id': 'VARCHAR', 'conditions': 'MAP(VARCHAR, VARCHAR)', 'steps': 'JSON[]', 'capacity': 'BIGINT', 'stopped_by': 'VARCHAR'})),
calib_rows AS (
  SELECT 'calib.' || c.target || '.' || c.when_ || '.capacity' AS id, '4' AS claim, c.capacity::VARCHAR AS number, 'requests/s, the highest valid step' AS unit,
    'measured-real-timed' AS kind, 'open-loop steps of 3 s, x1.25 per step, one retry of a failed step, stopped by ' || c.stopped_by || ' after ' || c.steps
      || ' steps; validity: rate and late within 2%, non-ok at most 2%, p99 within the declared bound; ' || c.target || ' at the ' || c.when_ || ' of the campaign' AS conditions,
    'n/a' AS arms, '1' AS runs_valid, '1' AS runs_total, 'n/a (one calibration)' AS spread, 'n/a' AS aa_floor, 'n/a' AS margin, 'inconclusive' AS verdict,
    (SELECT campaign FROM commit) || ':calibration/' || c.name || '.json' AS run_dirs,
    'measured-real-timed throughput on a shared VM; wrong if the host was busier during one step; low: machine-specific, the benchmarks use it only as a scale' AS confidence,
    c.calibration_id AS source
  FROM calib c
  UNION ALL
  SELECT 'calib.' || s.target || '.drift', '4', round(100.0 * (e.capacity - s.capacity) / s.capacity, 1)::VARCHAR, 'percent, end against start', 'derived',
    'rows calib.' || s.target || '.start.capacity and calib.' || s.target || '.end.capacity', 'n/a', 'n/a', 'n/a', 'n/a', 'n/a', 'n/a', 'exact',
    (SELECT campaign FROM commit) || ':calibration/', 'derived from two calibrations; how far the host moved during the campaign', '20-evidence.sql calib_rows'
  FROM calib s JOIN calib e ON e.target = s.target AND s.when_ = 'start' AND e.when_ = 'end'),
campaign_rows AS (
  SELECT * FROM exact_rows UNION ALL SELECT * FROM verdict_rows UNION ALL SELECT * FROM floor_rows UNION ALL SELECT * FROM derived_rows
  UNION ALL SELECT * FROM level_rows UNION ALL SELECT * FROM after_rows UNION ALL SELECT * FROM validity_rows UNION ALL SELECT * FROM calib_rows
  UNION ALL SELECT * FROM queue_rows),
carried AS (SELECT * FROM read_csv(getvariable('carried'), header = true, all_varchar = true)),
export_gaps AS (
 SELECT 'calibration ' || target || '/' || when_ AS detail FROM (VALUES
   ('calib', 'start'), ('calib', 'end'), ('calib-slow', 'start'), ('calib-slow', 'end')) q(target, when_)
 WHERE EXISTS (SELECT 1 FROM r WHERE phase = 'main') AND NOT EXISTS
   (SELECT 1 FROM calib c WHERE c.target = q.target AND c.when_ = q.when_ AND c.capacity > 0
     AND coalesce(c.calibration_id, '') <> '' AND coalesce(c.stopped_by, '') <> '' AND c.steps > 0)
 UNION ALL SELECT 'malformed calibration ' || coalesce(name, '?') FROM calib
 WHERE coalesce(schema, '') <> 'mini-gateway-calibration/1' OR coalesce(target, '') NOT IN ('calib', 'calib-slow')
   OR coalesce(when_, '') NOT IN ('start', 'end') OR coalesce(capacity, 0) <= 0 OR coalesce(steps, 0) <= 0
   OR NOT coalesce(regexp_full_match(calibration_id, 'sha256:[0-9a-f]{64}'), false)
   OR coalesce(stopped_by, '') NOT IN ('max-rate','max-steps','rate','late','errors','p99','no-reply','conservation')
 UNION ALL SELECT 'duplicate calibration pair ' || target || '/' || when_ FROM calib GROUP BY target, when_ HAVING count(*) > 1
 UNION ALL SELECT 'unknown carried category ' || coalesce(id, '?') FROM carried
 WHERE coalesce(kind, '') NOT IN ('measured-real-exact','measured-real-timed','simulated','derived','model','not-measured')
   OR coalesce(verdict, '') NOT IN ('in our favour','against','no difference','inconclusive','invalid','exact','not measured')
 UNION ALL SELECT 'duplicate carried id ' || coalesce(id, '?') FROM carried GROUP BY id HAVING count(*) > 1
 UNION ALL SELECT 'empty carried evidence' WHERE NOT EXISTS (SELECT 1 FROM carried)
 UNION ALL SELECT 'incomplete carried row ' || coalesce(id, '?') FROM carried
 WHERE list_contains([id, claim, number, unit, kind, conditions, arms, runs_valid, runs_total, spread, aa_floor, margin, verdict, run_dirs, confidence, source], '')
   OR len(list_filter([id, claim, number, unit, kind, conditions, arms, runs_valid, runs_total, spread, aa_floor, margin, verdict, run_dirs, confidence, source], lambda x: x IS NULL)) > 0
)
SELECT id, claim, number, unit, kind, conditions, arms, runs_valid, runs_total, spread, aa_floor, margin, verdict, run_dirs, confidence, source FROM campaign_rows
UNION ALL
SELECT id, claim, number, unit, kind, conditions, arms, runs_valid, runs_total, spread, aa_floor, margin, verdict, run_dirs, confidence, source FROM carried
UNION ALL
SELECT error('missing evidence input: ' || detail), '', '', '', '', '', '', '', '', '', '', '', '', '', '', '' FROM export_gaps
ORDER BY 1;
