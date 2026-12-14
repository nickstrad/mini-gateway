-- requires: bench.csv, margins file; loadgen intended, sent, late, could_not_send, queued, in_flight, completed, target_rate, planned, conns_open, connect_failures, cycles, latency, tenant_latency, tenant_completed; engine requests_*, database_capacity, clients_by_tls; admission rule, limit_threshold, limit_lowest, limit_ceiling, limit_decreases; coalescer mode, join_mode; pool open_plus_connecting_peak; cpu.csv, pg.csv, db.csv
-- Set before reading: SET VARIABLE root = '<campaign dir>'; SET VARIABLE margins = '<margins.csv>'; optional SET VARIABLE plant = '<name>'.
CREATE OR REPLACE MACRO plant_on(p) AS coalesce(getvariable('plant'), '') = p;

CREATE OR REPLACE TABLE manifest AS
SELECT * FROM read_csv(getvariable('root') || '/bench.csv', header = true, all_varchar = true);

CREATE OR REPLACE TABLE margins AS
SELECT bench, metric, baseline_arm, aa_arm, candidate_arm, direction, margin_ratio::DOUBLE AS margin_ratio,
       min_valid_runs::INT AS min_valid_runs, window_ns::BIGINT AS window_ns, foreign_avg_mc::BIGINT AS foreign_avg_mc,
       foreign_window_mc::BIGINT AS foreign_window_mc, coalesce(claim, '') AS claim
FROM read_csv(getvariable('margins'), header = true, all_varchar = true);

CREATE OR REPLACE VIEW r AS
SELECT campaign, phase, bench, arm, rep::INT AS rep, pos::INT AS pos, order_seed, kind, edit, aa_of, baseline = 'true' AS baseline, dir,
       coalesce(gw_dir, '') AS gw_dir, coalesce(lg_dir, '') AS lg_dir, coalesce(gw_run_id, '') AS gw_run_id, coalesce(lg_run_id, '') AS lg_run_id,
       coalesce(calibration_id, '') AS calibration_id, try_cast(capacity AS BIGINT) AS capacity, try_cast(rate_permille AS BIGINT) AS rate_permille,
       try_cast(rate AS BIGINT) AS rate, try_cast(conns AS INT) AS conns, try_cast(tenants AS INT) AS tenants, profile, CASE WHEN closed_loop IN ('true', 'false') THEN closed_loop = 'true' END AS closed_loop,
       try_cast(duration_ns AS BIGINT) AS duration_ns, try_cast(warmup_ns AS BIGINT) AS warmup_ns, try_cast(after_ns AS BIGINT) AS after_ns,
       try_cast(late_after_ns AS BIGINT) AS late_after_ns, coalesce(plan_fingerprint, '') AS plan_fingerprint, try_cast(pool AS INT) AS pool,
       coalesce(queue_rule, '') AS queue_rule, try_cast(queue_interval_ns AS BIGINT) AS queue_interval_ns, try_cast(queue_target_ns AS BIGINT) AS queue_target_ns,
       try_cast(queue_capacity AS BIGINT) AS queue_capacity, coalesce(coalesce_mode, '') AS coalesce_mode, coalesce(coalesce_join, '') AS coalesce_join,
       coalesce(client_tls, '') AS client_tls, try_cast(limit_threshold_ns AS BIGINT) AS limit_threshold_ns, coalesce(retry_mode, '') AS retry_mode,
       coalesce(departures, '') AS departures, coalesce(margins_commit, '') AS margins_commit, coalesce(load_start, '') AS load_start,
       coalesce(load_end, '') AS load_end, try_cast(foreign_avg_mc AS BIGINT) AS foreign_avg_mc, try_cast(foreign_max10_mc AS BIGINT) AS foreign_max10_mc,
       try_cast(steal_avg_mc AS BIGINT) AS steal_avg_mc, try_cast(lock_wait_ns AS BIGINT) AS lock_wait_ns, try_cast(lg_start_unix_ns AS BIGINT) AS lg_start_unix_ns,
       coalesce(lg_exit, '') AS lg_exit, coalesce(gw_exit, '') AS gw_exit, coalesce(gw_starts, '') AS gw_starts, coalesce(driver_flags, '') AS driver_flags,
       coalesce(key_type, '') AS key_type, coalesce(pg_settings, '') AS pg_settings,
       getvariable('root') || '/' || dir AS adir,
       CASE WHEN coalesce(gw_dir, '') <> '' THEN getvariable('root') || '/' || gw_dir END AS agw,
       CASE WHEN coalesce(lg_dir, '') <> '' THEN getvariable('root') || '/' || lg_dir END AS alg
FROM manifest;

CREATE OR REPLACE VIEW manifest_gaps AS
WITH f AS (
  SELECT r.dir, r.kind, unnest([
    {'k': 'bench', 'v': r.bench, 'gw': false}, {'k': 'dir', 'v': r.dir, 'gw': false},
    {'k': 'rep', 'v': r.rep::VARCHAR, 'gw': false}, {'k': 'pos', 'v': r.pos::VARCHAR, 'gw': false},
    {'k': 'campaign', 'v': r.campaign, 'gw': false}, {'k': 'phase', 'v': r.phase, 'gw': false}, {'k': 'arm', 'v': r.arm, 'gw': false},
    {'k': 'order_seed', 'v': try_cast(r.order_seed AS BIGINT)::VARCHAR, 'gw': false}, {'k': 'kind', 'v': r.kind, 'gw': false},
    {'k': 'lg_dir', 'v': r.lg_dir, 'gw': false}, {'k': 'lg_run_id', 'v': r.lg_run_id, 'gw': false},
    {'k': 'rate', 'v': r.rate::VARCHAR, 'gw': false}, {'k': 'conns', 'v': r.conns::VARCHAR, 'gw': false},
    {'k': 'tenants', 'v': r.tenants::VARCHAR, 'gw': false}, {'k': 'profile', 'v': r.profile, 'gw': false},
    {'k': 'closed_loop', 'v': CASE WHEN r.closed_loop IS NOT NULL THEN 'x' END, 'gw': false},
    {'k': 'duration_ns', 'v': r.duration_ns::VARCHAR, 'gw': false}, {'k': 'warmup_ns', 'v': r.warmup_ns::VARCHAR, 'gw': false},
    {'k': 'after_ns', 'v': r.after_ns::VARCHAR, 'gw': false}, {'k': 'late_after_ns', 'v': r.late_after_ns::VARCHAR, 'gw': false},
    {'k': 'plan_fingerprint', 'v': r.plan_fingerprint, 'gw': false}, {'k': 'foreign_avg_mc', 'v': r.foreign_avg_mc::VARCHAR, 'gw': false},
    {'k': 'foreign_max10_mc', 'v': r.foreign_max10_mc::VARCHAR, 'gw': false}, {'k': 'lg_start_unix_ns', 'v': r.lg_start_unix_ns::VARCHAR, 'gw': false},
    {'k': 'lg_exit', 'v': r.lg_exit, 'gw': false}, {'k': 'driver_flags', 'v': r.driver_flags, 'gw': false},
    {'k': 'client_tls', 'v': r.client_tls, 'gw': false},
    {'k': 'queue_interval_ns', 'v': r.queue_interval_ns::VARCHAR, 'gw': true},
    {'k': 'queue_target_ns', 'v': r.queue_target_ns::VARCHAR, 'gw': true},
    {'k': 'gw_run_id', 'v': r.gw_run_id, 'gw': true}, {'k': 'retry_mode', 'v': r.retry_mode, 'gw': true},
    {'k': 'gw_dir', 'v': r.gw_dir, 'gw': true}, {'k': 'pool', 'v': r.pool::VARCHAR, 'gw': true},
    {'k': 'queue_rule', 'v': r.queue_rule, 'gw': true}, {'k': 'queue_capacity', 'v': r.queue_capacity::VARCHAR, 'gw': true},
    {'k': 'coalesce_mode', 'v': r.coalesce_mode, 'gw': true}, {'k': 'coalesce_join', 'v': r.coalesce_join, 'gw': true},
    {'k': 'limit_threshold_ns', 'v': r.limit_threshold_ns::VARCHAR, 'gw': true}, {'k': 'gw_exit', 'v': r.gw_exit, 'gw': true},
    {'k': 'gw_starts', 'v': r.gw_starts, 'gw': true}, {'k': 'pg_settings', 'v': r.pg_settings, 'gw': true}]) AS s
  FROM r)
SELECT dir, string_agg(s.k, ' ' ORDER BY s.k) AS missing FROM f
WHERE coalesce(s.v, '') = '' AND (NOT s.gw OR kind <> 'direct') GROUP BY dir;

CREATE OR REPLACE MACRO run_glob(name) AS getvariable('root') || '/runs/**/' || name;

CREATE OR REPLACE TABLE runfiles AS
SELECT regexp_replace(filename, '/run\.csv$', '') AS rdir, coalesce(run_id, '') AS run_id, coalesce(scenario, '') AS scenario,
       coalesce(arm, '') AS arm, coalesce(config_fingerprint, '') AS config_fingerprint, flushes, duration_ns
FROM read_csv(run_glob('run.csv'), header = true, filename = true,
  columns = {'schema_version': 'INTEGER', 'run_id': 'VARCHAR', 'scenario': 'VARCHAR', 'tier': 'VARCHAR', 'seed': 'BIGINT', 'arm': 'VARCHAR',
             'instances': 'BIGINT', 'build': 'VARCHAR', 'config_fingerprint': 'VARCHAR', 'flushes': 'BIGINT', 'duration_ns': 'BIGINT'});

CREATE OR REPLACE TABLE allm AS
SELECT regexp_replace(filename, '/metrics\.csv$', '') AS rdir, flush_seq, t_ns, coalesce(component, '') AS component, coalesce(metric, '') AS metric,
       coalesce(tenant, '') AS tenant, coalesce(outcome, '') AS outcome, coalesce(reason, '') AS reason, coalesce(mode, '') AS mode, value
FROM read_csv(run_glob('metrics.csv'), header = true, filename = true,
  columns = {'schema_version': 'INTEGER', 'run_id': 'VARCHAR', 'flush_seq': 'BIGINT', 't_ns': 'BIGINT', 'instance': 'VARCHAR', 'component': 'VARCHAR',
             'metric': 'VARCHAR', 'kind': 'VARCHAR', 'tenant': 'VARCHAR', 'outcome': 'VARCHAR', 'reason': 'VARCHAR', 'mode': 'VARCHAR', 'value': 'BIGINT'});

CREATE OR REPLACE TABLE allh AS
SELECT regexp_replace(filename, '/histograms\.csv$', '') AS rdir, flush_seq, t_ns, coalesce(component, '') AS component, coalesce(metric, '') AS metric,
       coalesce(tenant, '') AS tenant, bucket_lo, bucket_hi, count
FROM read_csv(run_glob('histograms.csv'), header = true, filename = true,
  columns = {'schema_version': 'INTEGER', 'run_id': 'VARCHAR', 'flush_seq': 'BIGINT', 't_ns': 'BIGINT', 'instance': 'VARCHAR', 'component': 'VARCHAR',
             'metric': 'VARCHAR', 'tenant': 'VARCHAR', 'outcome': 'VARCHAR', 'reason': 'VARCHAR', 'mode': 'VARCHAR', 'unit': 'VARCHAR',
             'bucket_lo': 'BIGINT', 'bucket_hi': 'BIGINT', 'count': 'BIGINT'});

CREATE OR REPLACE TABLE cpu AS
SELECT regexp_replace(filename, '/cpu\.csv$', '') AS adir, t_ns, busy_mc, own_mc, foreign_mc, steal_mc
FROM read_csv(run_glob('cpu.csv'), header = true, filename = true,
  columns = {'t_ns': 'BIGINT', 'busy_mc': 'BIGINT', 'own_mc': 'BIGINT', 'foreign_mc': 'BIGINT', 'steal_mc': 'BIGINT'});

CREATE OR REPLACE TABLE db AS
SELECT regexp_replace(filename, '/db\.csv$', '') AS adir, key, value
FROM read_csv(run_glob('db.csv'), header = true, filename = true, delim = ',', quote = '"', escape = '"',
  columns = {'key': 'VARCHAR', 'value': 'VARCHAR'});

CREATE OR REPLACE VIEW lgm AS SELECT r.bench, r.arm, r.rep, r.dir, m.* FROM r JOIN allm m ON m.rdir = r.alg WHERE m.component = 'loadgen';
CREATE OR REPLACE VIEW gwm AS SELECT r.bench, r.arm, r.rep, r.dir, r.lg_start_unix_ns, m.* FROM r JOIN allm m ON m.rdir = r.agw;
CREATE OR REPLACE VIEW lgh AS SELECT r.bench, r.arm, r.rep, r.dir, h.* FROM r JOIN allh h ON h.rdir = r.alg WHERE h.component = 'loadgen';

CREATE OR REPLACE VIEW lg_final AS
SELECT l.* FROM lgm l JOIN (SELECT dir, max(flush_seq) AS s FROM lgm GROUP BY dir) f ON f.dir = l.dir AND f.s = l.flush_seq;
CREATE OR REPLACE VIEW gw_final AS
SELECT g.* FROM gwm g JOIN (SELECT dir, max(flush_seq) AS s FROM gwm GROUP BY dir) f ON f.dir = g.dir AND f.s = g.flush_seq;
CREATE OR REPLACE VIEW gw_first AS
SELECT g.* FROM gwm g JOIN (SELECT dir, min(flush_seq) AS s FROM gwm GROUP BY dir) f ON f.dir = g.dir AND f.s = g.flush_seq;

CREATE OR REPLACE MACRO lgv(d, name) AS (SELECT sum(value) FROM lg_final WHERE dir = d AND metric = name AND tenant = '');
CREATE OR REPLACE MACRO gwv(d, comp, name) AS (SELECT sum(value) FROM gw_final WHERE dir = d AND component = comp AND metric = name AND tenant = '');

CREATE OR REPLACE VIEW lg_totals AS
SELECT dir,
  max(value) FILTER (WHERE metric = 'intended') AS intended, max(value) FILTER (WHERE metric = 'sent') AS sent,
  max(value) FILTER (WHERE metric = 'late') AS late, max(value) FILTER (WHERE metric = 'could_not_send') AS cns,
  max(value) FILTER (WHERE metric = 'queued') AS queued, max(value) FILTER (WHERE metric = 'in_flight') AS in_flight,
  sum(value) FILTER (WHERE metric = 'completed') AS completed, max(value) FILTER (WHERE metric = 'completed' AND outcome = 'ok') AS ok,
  max(value) FILTER (WHERE metric = 'completed' AND outcome = 'refused') AS refused,
  max(value) FILTER (WHERE metric = 'target_rate') AS target_rate, max(value) FILTER (WHERE metric = 'planned') AS planned,
  max(value) FILTER (WHERE metric = 'connect_failures') AS connect_failures, max(value) FILTER (WHERE metric = 'cycles') AS cycles,
  count(DISTINCT outcome) FILTER (WHERE metric = 'completed') AS outcomes,
  sum(value) FILTER (WHERE metric = 'completed' AND outcome = 'lost') AS lost,
  sum(value) FILTER (WHERE metric = 'completed' AND outcome = 'db-error') AS db_error,
  sum(value) FILTER (WHERE metric IN ('latency_clamped_low', 'latency_clamped_high', 'latency_from_send_clamped_low',
    'latency_from_send_clamped_high')) AS clamped,
  count(DISTINCT metric) FILTER (WHERE metric IN ('latency_clamped_low', 'latency_clamped_high', 'latency_from_send_clamped_low',
    'latency_from_send_clamped_high')) AS clamp_metrics
FROM lg_final WHERE tenant = '' GROUP BY dir;

CREATE OR REPLACE VIEW lg_tenants AS
SELECT dir, tenant,
  max(value) FILTER (WHERE metric = 'tenant_intended') AS intended, max(value) FILTER (WHERE metric = 'tenant_sent') AS sent,
  max(value) FILTER (WHERE metric = 'tenant_could_not_send') AS cns, sum(value) FILTER (WHERE metric = 'tenant_completed') AS completed,
  sum(value) FILTER (WHERE metric = 'tenant_completed' AND outcome = 'ok') AS ok,
  sum(value) FILTER (WHERE metric = 'tenant_completed' AND outcome = 'refused') AS refused,
  sum(value) FILTER (WHERE metric = 'tenant_completed' AND outcome = 'lost') AS lost,
  sum(value) FILTER (WHERE metric = 'tenant_completed' AND outcome = 'db-error') AS db_error,
  count(DISTINCT outcome) FILTER (WHERE metric = 'tenant_completed') AS outcomes,
  sum(value) FILTER (WHERE metric IN ('tenant_latency_clamped_low', 'tenant_latency_clamped_high', 'tenant_latency_from_send_clamped_low',
    'tenant_latency_from_send_clamped_high')) AS clamped
FROM lg_final WHERE tenant <> '' GROUP BY dir, tenant;

CREATE OR REPLACE VIEW lg_tenant_sums AS
SELECT dir, count(*) AS tenants, sum(intended) AS intended, sum(sent) AS sent, sum(cns) AS cns, sum(completed) AS completed, sum(ok) AS ok,
  sum(refused) AS refused, sum(lost) AS lost, sum(db_error) AS db_error, sum(clamped) AS clamped,
  count(*) FILTER (WHERE intended IS NULL OR sent IS NULL OR cns IS NULL OR completed IS NULL OR intended < sent + cns OR sent < completed)
    AS broken_tenants,
  min(outcomes) AS min_outcomes
FROM lg_tenants GROUP BY dir;

CREATE OR REPLACE VIEW lg_conns AS SELECT dir, max(value) AS conns_open_max FROM lgm WHERE metric = 'conns_open' GROUP BY dir;

CREATE OR REPLACE VIEW gw_totals AS
SELECT dir,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'requests_received') AS received,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'requests_accepted') AS accepted,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'requests_rejected') AS rejected,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'requests_completed') AS completed,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'requests_failed') AS failed,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'requests_shed') AS shed,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'requests_queued') AS queued,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'requests_in_flight') AS in_flight,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'requests_coalesced') AS coalesced,
  max(value) FILTER (WHERE component = 'pool' AND metric = 'open_plus_connecting_peak') AS pool_peak,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'database_open_peak') AS db_open_peak,
  max(value) FILTER (WHERE component = 'admission' AND metric = 'limit_lowest') AS limit_lowest,
  max(value) FILTER (WHERE component = 'admission' AND metric = 'limit_ceiling') AS limit_ceiling,
  sum(value) FILTER (WHERE component = 'admission' AND metric = 'limit_decreases') AS limit_decreases,
  max(value) FILTER (WHERE component = 'admission' AND metric = 'limit_time_at_floor') AS limit_time_at_floor
FROM gw_final WHERE tenant = '' GROUP BY dir;

CREATE OR REPLACE VIEW tls_seen AS
SELECT dir, sum(value) FILTER (WHERE component = 'wire' AND metric = 'client_tls_completed') AS tls,
       sum(value) FILTER (WHERE component = 'engine' AND metric = 'clients_accepted') AS accepted
FROM gw_final GROUP BY dir;

CREATE OR REPLACE VIEW gw_config AS
SELECT dir,
  max(value) FILTER (WHERE component = 'engine' AND metric = 'database_capacity') AS pool,
  max(mode) FILTER (WHERE component = 'admission' AND metric = 'rule' AND value = 1) AS rule,
  max(mode) FILTER (WHERE component = 'coalescer' AND metric = 'mode' AND value = 1) AS coalesce_mode,
  max(mode) FILTER (WHERE component = 'coalescer' AND metric = 'join_mode' AND value = 1) AS coalesce_join,
  max(value) FILTER (WHERE component = 'admission' AND metric = 'limit_threshold') AS limit_threshold
FROM gw_first WHERE tenant = '' GROUP BY dir;

CREATE OR REPLACE VIEW gw_flushes AS
SELECT dir, count(DISTINCT flush_seq) AS n, max(flush_seq) AS last, min(flush_seq) AS first, count(DISTINCT rdir) AS dirs FROM gwm GROUP BY dir;

CREATE OR REPLACE VIEW bounds AS
SELECT bench, max(foreign_avg_mc) AS foreign_avg_mc, max(foreign_window_mc) AS foreign_window_mc, max(min_valid_runs) AS min_valid_runs,
       max(window_ns) AS window_ns
FROM margins GROUP BY bench;

CREATE OR REPLACE TABLE required_metrics AS SELECT * FROM (VALUES
  ('loadgen', 'loadgen', 'intended', '', ''),
  ('loadgen', 'loadgen', 'sent', '', ''),
  ('loadgen', 'loadgen', 'late', '', ''),
  ('loadgen', 'loadgen', 'could_not_send', '', ''),
  ('loadgen', 'loadgen', 'queued', '', ''),
  ('loadgen', 'loadgen', 'in_flight', '', ''),
  ('loadgen', 'loadgen', 'target_rate', '', ''),
  ('loadgen', 'loadgen', 'planned', '', ''),
  ('loadgen', 'loadgen', 'connect_failures', '', ''),
  ('loadgen', 'loadgen', 'latency_clamped_low', '', ''),
  ('loadgen', 'loadgen', 'latency_clamped_high', '', ''),
  ('loadgen', 'loadgen', 'latency_from_send_clamped_low', '', ''),
  ('loadgen', 'loadgen', 'latency_from_send_clamped_high', '', ''),
  ('open', 'loadgen', 'conns_open', '', ''),
  ('closed', 'loadgen', 'cycles', '', ''),
  ('tenant', 'loadgen', 'tenant_intended', '*', ''),
  ('tenant', 'loadgen', 'tenant_sent', '*', ''),
  ('tenant', 'loadgen', 'tenant_could_not_send', '*', ''),
  ('tenant', 'loadgen', 'tenant_latency_clamped_low', '*', ''),
  ('tenant', 'loadgen', 'tenant_latency_clamped_high', '*', ''),
  ('tenant', 'loadgen', 'tenant_latency_from_send_clamped_low', '*', ''),
  ('tenant', 'loadgen', 'tenant_latency_from_send_clamped_high', '*', ''),
  ('loadgen', 'loadgen', 'completed', '', 'ok'),
  ('tenant', 'loadgen', 'tenant_completed', '*', 'ok'),
  ('loadgen', 'loadgen', 'completed', '', 'refused'),
  ('tenant', 'loadgen', 'tenant_completed', '*', 'refused'),
  ('loadgen', 'loadgen', 'completed', '', 'lost'),
  ('tenant', 'loadgen', 'tenant_completed', '*', 'lost'),
  ('loadgen', 'loadgen', 'completed', '', 'db-error'),
  ('tenant', 'loadgen', 'tenant_completed', '*', 'db-error'),
  ('gateway', 'engine', 'requests_received', '', ''),
  ('gateway', 'engine', 'requests_accepted', '', ''),
  ('gateway', 'engine', 'requests_rejected', '', ''),
  ('gateway', 'engine', 'requests_completed', '', ''),
  ('gateway', 'engine', 'requests_failed', '', ''),
  ('gateway', 'engine', 'requests_shed', '', ''),
  ('gateway', 'engine', 'requests_queued', '', ''),
  ('gateway', 'engine', 'requests_in_flight', '', ''),
  ('gateway', 'engine', 'requests_coalesced', '', ''),
  ('gateway', 'engine', 'clients_accepted', '', ''),
  ('gateway', 'engine', 'database_open_peak', '', ''),
  ('gateway', 'pool', 'open_plus_connecting_peak', '', ''),
  ('gateway', 'wire', 'client_tls_completed', '', ''),
  ('adaptive', 'admission', 'limit_lowest', '', ''),
  ('adaptive', 'admission', 'limit_ceiling', '', ''),
  ('adaptive', 'admission', 'limit_decreases', '', ''),
  ('adaptive', 'admission', 'limit_time_at_floor', '', ''),
  ('b5', 'engine', 'requests_queued_peak', '', ''),
  ('b5', 'engine', 'queue_capacity', '', ''),
  ('b5', 'admission', 'queued_peak', '', ''),
  ('b5', 'admission', 'capacity', '', ''),
  ('soak', 'admission', 'tenants_removed', '', '')
) t(scope, component, metric, tenant, outcome);

CREATE OR REPLACE VIEW required_metric_gaps AS
WITH expected AS (
 SELECT r.dir, q.component, q.metric, q.outcome,
   CASE WHEN q.tenant = '*' THEN n.tenant ELSE q.tenant END AS tenant,
   CASE WHEN q.component = 'loadgen' THEN r.alg ELSE r.agw END AS rdir
 FROM r JOIN required_metrics q ON q.scope = 'loadgen'
   OR q.scope = 'tenant' OR (q.scope = 'open' AND NOT r.closed_loop)
   OR (q.scope = 'closed' AND r.closed_loop)
   OR (q.scope = 'gateway' AND r.kind <> 'direct')
   OR (q.scope = 'adaptive' AND r.kind <> 'direct' AND coalesce(r.edit, '') <> 'fifo')
   OR q.scope = r.bench
 LEFT JOIN (SELECT DISTINCT rdir, tenant FROM allm WHERE component = 'loadgen' AND tenant <> '') n
 ON q.tenant = '*' AND n.rdir = r.alg
 WHERE q.tenant <> '*' OR n.tenant IS NOT NULL),
finals AS (SELECT a.rdir, a.component, a.metric, a.tenant, a.outcome, a.value FROM allm a
 JOIN (SELECT rdir, max(flush_seq) AS last FROM allm GROUP BY rdir) f ON f.rdir = a.rdir AND f.last = a.flush_seq)
SELECT e.dir, e.component || '.' || e.metric || '{' || e.tenant || ',' || e.outcome || '}' AS detail
FROM expected e WHERE NOT EXISTS (
 SELECT 1 FROM finals f WHERE f.rdir = e.rdir AND f.component = e.component AND f.metric = e.metric
 AND f.tenant = e.tenant AND f.outcome = e.outcome AND f.value IS NOT NULL AND f.value >= 0)
UNION ALL
SELECT r.dir, 'tenant count ' || coalesce(u.tenants, 0) || ' differs from declared ' || r.tenants
FROM r LEFT JOIN lg_tenant_sums u USING (dir) WHERE coalesce(u.tenants, 0) IS DISTINCT FROM r.tenants;

CREATE OR REPLACE TABLE required_db AS SELECT * FROM (VALUES
 ('b1', 'backends_peak'), ('b1', 'max_connections'), ('b2h', 'calls_bench_hot'), ('b2z', 'calls_bench_kv')
) t(bench, key);

CREATE OR REPLACE VIEW raw_input_gaps AS
SELECT rdir, 'malformed metric row' AS detail FROM allm
WHERE flush_seq IS NULL OR t_ns IS NULL OR value IS NULL OR metric = '' OR component = '' GROUP BY rdir
UNION ALL
SELECT adir, 'malformed CPU row' FROM cpu WHERE t_ns IS NULL OR busy_mc IS NULL OR own_mc IS NULL OR foreign_mc IS NULL OR steal_mc IS NULL GROUP BY adir
UNION ALL
SELECT rdir, 'malformed histogram row' FROM allh
WHERE flush_seq IS NULL OR t_ns IS NULL OR count IS NULL OR count < 0 OR bucket_hi IS NULL OR bucket_lo IS NULL OR metric = '' GROUP BY rdir;

CREATE OR REPLACE VIEW histogram_input_gaps AS
WITH seen AS (SELECT rdir, metric FROM allh WHERE component = 'loadgen' AND tenant = '' AND count > 0 GROUP BY rdir, metric)
SELECT r.dir, 'no histogram ' || h.metric AS detail
FROM r CROSS JOIN (VALUES ('latency'), ('latency_from_send')) h(metric)
LEFT JOIN seen s ON s.rdir = r.alg AND s.metric = h.metric
WHERE r.bench <> 'soak' AND (h.metric = 'latency' OR r.closed_loop) AND s.rdir IS NULL;

CREATE OR REPLACE VIEW checks AS
SELECT r.bench, r.arm, r.rep, r.dir, 'required-input' AS reason, g.detail FROM r JOIN raw_input_gaps g ON g.rdir = r.alg OR g.rdir = r.agw OR g.rdir = r.adir
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'required-input', h.detail FROM r JOIN histogram_input_gaps h USING (dir)
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'required-input', 'no valid CPU observations'
FROM r LEFT JOIN (SELECT DISTINCT adir FROM cpu WHERE t_ns IS NOT NULL AND foreign_mc IS NOT NULL AND steal_mc IS NOT NULL) c USING (adir)
WHERE c.adir IS NULL
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'required-input' AS reason, g.detail FROM r JOIN required_metric_gaps g USING (dir)
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'required-input', 'no numeric db.' || d.key
FROM r JOIN required_db d USING (bench) WHERE NOT EXISTS
 (SELECT 1 FROM db WHERE adir = r.adir AND key = d.key AND try_cast(value AS BIGINT) >= 0)
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, c.reason, c.detail FROM r
CROSS JOIN LATERAL (
  SELECT 'driver' AS reason, r.driver_flags AS detail WHERE r.driver_flags <> 'ok'
  UNION ALL SELECT 'loadgen-run-missing', coalesce(r.lg_dir, '') WHERE r.alg IS NULL OR r.alg NOT IN (SELECT rdir FROM runfiles)
  UNION ALL SELECT 'gateway-run-missing', coalesce(r.gw_dir, '') WHERE r.kind <> 'direct' AND (r.agw IS NULL OR r.agw NOT IN (SELECT rdir FROM runfiles))
  UNION ALL SELECT 'no-bounds', 'no margins row for ' || r.bench WHERE r.bench NOT IN (SELECT bench FROM bounds)
  UNION ALL SELECT 'manifest-domain', 'missing calibrated-rate inputs' WHERE
    (r.capacity IS NOT NULL AND (r.capacity <= 0 OR r.rate_permille IS NULL OR r.calibration_id = ''))
    OR (r.calibration_id <> '' AND r.capacity IS NULL)
  UNION ALL SELECT 'manifest-domain', 'missing queue display interval' FROM manifest m WHERE m.dir = r.dir AND r.kind <> 'direct'
    AND (NOT coalesce(regexp_full_match(m.queue_interval, '([0-9]+([.][0-9]+)?(ns|us|µs|ms|s|m|h))+'), false)
      OR NOT coalesce(regexp_full_match(m.queue_target, '([0-9]+([.][0-9]+)?(ns|us|µs|ms|s|m|h))+'), false))
  UNION ALL SELECT 'manifest-domain', 'invalid baseline boolean' FROM manifest m WHERE m.dir = r.dir AND coalesce(m.baseline, '') NOT IN ('true','false')
  UNION ALL SELECT 'manifest-domain', 'unknown manifest enum or invalid boolean' WHERE r.client_tls NOT IN ('off','require')
    OR r.profile NOT IN ('fan-in','noisy','storm','zipf') OR r.phase NOT IN ('main','pilot','soak')
    OR r.kind NOT IN ('binary','gwarm','direct','binary-shared')
    OR r.bench NOT IN ('b1','b2h','b2z','b3','b4','b4s','b5','soak')
    OR r.conns <= 0 OR r.tenants <= 0 OR r.duration_ns <= 0 OR r.warmup_ns < 0 OR r.after_ns < 0
    OR (r.kind <> 'direct' AND (r.queue_rule NOT IN ('timeout','control-law') OR r.coalesce_mode NOT IN ('auto','off')
      OR r.coalesce_join NOT IN ('strict','relaxed') OR r.retry_mode NOT IN ('off','safe') OR r.pool <= 0))
  UNION ALL SELECT 'manifest', 'no value for ' || g.missing FROM manifest_gaps g WHERE g.dir = r.dir
) c
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'loadgen-metrics-missing',
       CASE WHEN t.dir IS NULL THEN 'no load tool metric rows'
       ELSE 'no value for' || CASE WHEN t.intended IS NULL THEN ' intended' ELSE '' END || CASE WHEN t.sent IS NULL THEN ' sent' ELSE '' END
         || CASE WHEN t.late IS NULL THEN ' late' ELSE '' END || CASE WHEN t.cns IS NULL THEN ' could_not_send' ELSE '' END
         || CASE WHEN t.queued IS NULL THEN ' queued' ELSE '' END || CASE WHEN t.in_flight IS NULL THEN ' in_flight' ELSE '' END
         || CASE WHEN coalesce(t.outcomes, 0) < 4 THEN ' completed{ok,refused,db-error,lost}' ELSE '' END
         || CASE WHEN t.target_rate IS NULL THEN ' target_rate' ELSE '' END || CASE WHEN t.planned IS NULL THEN ' planned' ELSE '' END
         || CASE WHEN t.connect_failures IS NULL THEN ' connect_failures' ELSE '' END
         || CASE WHEN r.closed_loop AND t.cycles IS NULL THEN ' cycles' ELSE '' END
         || CASE WHEN coalesce(t.clamp_metrics, 0) < 4 THEN ' latency_clamped_*' ELSE '' END
         || CASE WHEN NOT r.closed_loop AND r.dir NOT IN (SELECT dir FROM lg_conns) THEN ' conns_open' ELSE '' END
         || CASE WHEN coalesce(u.tenants, 0) = 0 THEN ' tenant_*' ELSE '' END END
FROM r LEFT JOIN lg_totals t USING (dir) LEFT JOIN lg_tenant_sums u USING (dir)
WHERE r.alg IN (SELECT rdir FROM runfiles) AND (t.dir IS NULL OR t.intended IS NULL OR t.sent IS NULL OR t.late IS NULL OR t.cns IS NULL
  OR t.queued IS NULL OR t.in_flight IS NULL OR coalesce(t.outcomes, 0) < 4 OR t.target_rate IS NULL OR t.planned IS NULL
  OR t.connect_failures IS NULL OR (r.closed_loop AND t.cycles IS NULL) OR coalesce(t.clamp_metrics, 0) < 4
  OR (NOT r.closed_loop AND r.dir NOT IN (SELECT dir FROM lg_conns)) OR coalesce(u.tenants, 0) = 0)
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'latency-out-of-range',
       coalesce(t.clamped, 0) || ' samples outside the histogram range in total, ' || coalesce(u.clamped, 0) || ' by tenant'
FROM r JOIN lg_totals t USING (dir) LEFT JOIN lg_tenant_sums u USING (dir)
WHERE coalesce(t.clamped, 0) > 0 OR coalesce(u.clamped, 0) > 0
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'loadgen-conservation',
       'tenants ' || u.tenants || ' (declared ' || coalesce(r.tenants::VARCHAR, '?') || '), broken ' || u.broken_tenants || ', fewest outcome rows '
       || u.min_outcomes || '; tenant sums intended ' || coalesce(u.intended::VARCHAR, '?') || ' sent ' || coalesce(u.sent::VARCHAR, '?')
       || ' cns ' || coalesce(u.cns::VARCHAR, '?') || ' completed ' || coalesce(u.completed::VARCHAR, '?') || ' ok ' || coalesce(u.ok::VARCHAR, '?')
       || ' refused ' || coalesce(u.refused::VARCHAR, '?') || ' against totals ' || t.intended || ' ' || t.sent || ' ' || t.cns || ' '
       || t.completed || ' ' || coalesce(t.ok::VARCHAR, '?') || ' ' || coalesce(t.refused::VARCHAR, '?')
FROM r JOIN lg_totals t USING (dir) JOIN lg_tenant_sums u USING (dir)
WHERE u.tenants IS DISTINCT FROM r.tenants OR u.broken_tenants > 0 OR u.min_outcomes < 4
   OR u.intended IS DISTINCT FROM t.intended OR u.sent IS DISTINCT FROM t.sent OR u.cns IS DISTINCT FROM t.cns
   OR u.completed IS DISTINCT FROM t.completed OR u.ok IS DISTINCT FROM t.ok OR u.refused IS DISTINCT FROM t.refused
   OR u.lost IS DISTINCT FROM t.lost OR u.db_error IS DISTINCT FROM t.db_error
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, v.reason, v.detail FROM r JOIN lg_totals t USING (dir)
CROSS JOIN LATERAL (
  SELECT 'rate' AS reason, 'achieved ' || (t.target_rate * 10 * (t.sent - CASE WHEN plant_on('ignore-late') THEN 0 ELSE t.late END) // greatest(t.intended, 1))
         || ' tenths/s of ' || t.target_rate * 10 AS detail
    WHERE NOT r.closed_loop AND (t.target_rate * 10 * (t.sent - CASE WHEN plant_on('ignore-late') THEN 0 ELSE t.late END) // greatest(t.intended, 1)) * 1000
          < t.target_rate * 10 * 980
  UNION ALL SELECT 'late', 'late ' || t.late || ' + could not send ' || t.cns || ' of ' || t.intended
    WHERE NOT r.closed_loop AND NOT plant_on('ignore-late') AND (t.late + t.cns) * 1000 > t.intended * 20
  UNION ALL SELECT 'loadgen-conservation', 'intended ' || t.intended || ' sent ' || t.sent || ' cns ' || t.cns || ' queued ' || t.queued
         || ' completed ' || t.completed || ' in flight ' || t.in_flight
    WHERE (t.intended <> t.sent + t.cns + t.queued OR t.sent <> t.completed + t.in_flight) IS NOT FALSE
  UNION ALL SELECT 'loadgen-config', 'target rate ' || coalesce(t.target_rate::VARCHAR, '?') || ' (declared ' || coalesce(r.rate::VARCHAR, '?') || ')'
    WHERE t.target_rate IS DISTINCT FROM r.rate OR t.target_rate IS NULL
  UNION ALL SELECT 'storm-cycles', 'cycles ' || coalesce(t.cycles, 0) WHERE r.closed_loop AND coalesce(t.cycles, 0) < 1
  UNION ALL SELECT 'no-replies', 'ok ' || coalesce(t.ok, 0) WHERE coalesce(t.ok, 0) = 0
) v
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'loadgen-fingerprint', f.config_fingerprint || ' (declared ' || r.plan_fingerprint || ')'
FROM r JOIN runfiles f ON f.rdir = r.alg WHERE f.config_fingerprint <> r.plan_fingerprint OR r.plan_fingerprint = ''
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'loadgen-conns', 'open at most ' || c.conns_open_max || ' + failed ' || t.connect_failures || ' of ' || r.conns
FROM r JOIN lg_conns c USING (dir) JOIN lg_totals t USING (dir)
WHERE NOT r.closed_loop AND (c.conns_open_max + t.connect_failures <> r.conns) IS NOT FALSE
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'gateway-conservation', 'received ' || g.received || ' accepted ' || g.accepted || ' rejected ' || g.rejected
       || ' completed ' || g.completed || ' failed ' || g.failed || ' shed ' || g.shed || ' queued ' || g.queued || ' in flight ' || g.in_flight
       || ' coalesced ' || g.coalesced
FROM r JOIN gw_totals g USING (dir)
WHERE (g.accepted <> g.completed + g.failed + g.shed + g.queued + g.in_flight + g.coalesced OR g.received <> g.accepted + g.rejected) IS NOT FALSE
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'gateway-metrics-missing', CASE WHEN g.dir IS NULL THEN 'no gateway metric rows' ELSE 'no value for'
       || CASE WHEN g.received IS NULL THEN ' requests_received' ELSE '' END || CASE WHEN g.accepted IS NULL THEN ' requests_accepted' ELSE '' END
       || CASE WHEN g.rejected IS NULL THEN ' requests_rejected' ELSE '' END || CASE WHEN g.completed IS NULL THEN ' requests_completed' ELSE '' END
       || CASE WHEN g.failed IS NULL THEN ' requests_failed' ELSE '' END || CASE WHEN g.shed IS NULL THEN ' requests_shed' ELSE '' END
       || CASE WHEN g.queued IS NULL THEN ' requests_queued' ELSE '' END || CASE WHEN g.in_flight IS NULL THEN ' requests_in_flight' ELSE '' END
       || CASE WHEN g.coalesced IS NULL THEN ' requests_coalesced' ELSE '' END || CASE WHEN g.pool_peak IS NULL THEN ' pool.open_plus_connecting_peak' ELSE '' END END
FROM r LEFT JOIN gw_totals g USING (dir)
WHERE r.kind <> 'direct' AND r.agw IN (SELECT rdir FROM runfiles) AND (g.dir IS NULL OR g.received IS NULL OR g.accepted IS NULL OR g.rejected IS NULL
  OR g.completed IS NULL OR g.failed IS NULL OR g.shed IS NULL OR g.queued IS NULL OR g.in_flight IS NULL OR g.coalesced IS NULL OR g.pool_peak IS NULL)
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'gateway-restart', 'starts ' || r.gw_starts || ' exit ' || r.gw_exit || ' flushes ' || coalesce(f.n, 0)
       || ' first ' || coalesce(f.first, -1) || ' last ' || coalesce(f.last, -1) || ' dirs ' || coalesce(f.dirs, 0)
FROM r LEFT JOIN gw_flushes f USING (dir)
WHERE r.kind <> 'direct' AND (r.gw_starts <> '1' OR r.gw_exit <> '0' OR f.n IS NULL OR f.first <> 0 OR f.n <> f.last + 1 OR f.dirs <> 1)
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'gateway-config',
       'pool ' || coalesce(c.pool::VARCHAR, '?') || '/' || r.pool || ' rule ' || coalesce(c.rule, '?') || '/' || r.queue_rule || ' coalesce '
       || coalesce(c.coalesce_mode, '?') || '/' || r.coalesce_mode || ' join ' || coalesce(c.coalesce_join, '?') || '/' || r.coalesce_join
       || ' threshold ' || coalesce(c.limit_threshold::VARCHAR, '?') || '/' || r.limit_threshold_ns
FROM r JOIN gw_config c USING (dir)
WHERE r.kind <> 'direct' AND (c.pool IS DISTINCT FROM r.pool OR c.coalesce_mode IS DISTINCT FROM r.coalesce_mode
      OR c.coalesce_join IS DISTINCT FROM r.coalesce_join OR c.pool IS NULL OR c.coalesce_mode IS NULL OR c.coalesce_join IS NULL
      OR (coalesce(r.edit, '') <> 'fifo' AND (c.rule IS DISTINCT FROM r.queue_rule OR c.limit_threshold IS DISTINCT FROM r.limit_threshold_ns
          OR c.rule IS NULL OR c.limit_threshold IS NULL)))
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'gateway-config-missing', 'no first flush'
FROM r WHERE r.kind <> 'direct' AND r.dir NOT IN (SELECT dir FROM gw_config)
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'tls', 'client TLS handshakes ' || coalesce(s.tls, 0) || ' of ' || coalesce(s.accepted, 0) || ' clients accepted, declared ' || r.client_tls
FROM r LEFT JOIN tls_seen s USING (dir)
WHERE r.kind <> 'direct' AND (coalesce(s.accepted, 0) = 0 OR (r.client_tls = 'require' AND coalesce(s.tls, 0) < s.accepted)
      OR (r.client_tls = 'off' AND coalesce(s.tls, 0) > 0))
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'foreign-cpu', 'average ' || coalesce(r.foreign_avg_mc::VARCHAR, 'unknown') || ' mc (bound '
       || coalesce(b.foreign_avg_mc::VARCHAR, 'unknown') || '), worst 10 s ' || coalesce(r.foreign_max10_mc::VARCHAR, 'unknown') || ' mc (bound '
       || coalesce(b.foreign_window_mc::VARCHAR, 'unknown') || ')'
FROM r JOIN bounds b USING (bench)
WHERE r.foreign_avg_mc IS NULL OR r.foreign_max10_mc IS NULL OR b.foreign_avg_mc IS NULL OR b.foreign_window_mc IS NULL
   OR r.foreign_avg_mc > b.foreign_avg_mc OR r.foreign_max10_mc > b.foreign_window_mc;

CREATE OR REPLACE VIEW lg_windows AS
WITH w AS (
  SELECT DISTINCT l.dir, l.flush_seq, l.t_ns,
    CASE WHEN plant_on('no-warmup') THEN 0 ELSE r.warmup_ns END AS warm, r.duration_ns, b.window_ns
  FROM lgm l JOIN r USING (dir) JOIN bounds b ON b.bench = r.bench),
base AS (
  SELECT dir, min(flush_seq) FILTER (WHERE t_ns >= warm) AS seq, min(t_ns) FILTER (WHERE t_ns >= warm) AS t, max(warm) AS warm,
    max(duration_ns) AS duration_ns, max(window_ns) AS window_ns
  FROM w GROUP BY dir),
starts AS (
  SELECT dir, CASE WHEN warm = 0 THEN -1 ELSE seq END AS seq, CASE WHEN warm = 0 THEN 0 ELSE t END AS t, duration_ns, window_ns
  FROM base WHERE warm = 0 OR seq IS NOT NULL),
edges AS (
  SELECT w.dir, w.flush_seq, (w.t_ns - s.t + s.window_ns // 2) // nullif(s.window_ns, 0) AS win
  FROM w JOIN starts s USING (dir) WHERE w.t_ns > s.t AND w.flush_seq <> s.seq AND w.t_ns <= s.duration_ns + s.window_ns // 2
  UNION ALL SELECT dir, seq, 0 FROM starts),
last_of AS (SELECT dir, win, max(flush_seq) AS flush_seq FROM edges GROUP BY dir, win)
SELECT a.dir, a.win, p.flush_seq AS from_seq, a.flush_seq AS to_seq
FROM last_of a JOIN last_of p ON p.dir = a.dir AND p.win = (SELECT max(win) FROM last_of q WHERE q.dir = a.dir AND q.win < a.win)
WHERE a.win > 0;

CREATE OR REPLACE VIEW hist_rows AS
SELECT dir, flush_seq, metric, tenant, bucket_hi, count FROM lgh WHERE metric IN ('latency', 'latency_from_send', 'tenant_latency');

CREATE OR REPLACE VIEW window_hist AS
WITH buckets AS (SELECT DISTINCT dir, metric, tenant, bucket_hi FROM hist_rows),
pts AS (SELECT w.dir, w.win, w.from_seq, w.to_seq, b.metric, b.tenant, b.bucket_hi FROM lg_windows w JOIN buckets b USING (dir)),
upto AS (
  SELECT p.*, h.count AS c_to FROM pts p ASOF LEFT JOIN hist_rows h
    ON p.dir = h.dir AND p.metric = h.metric AND p.tenant = h.tenant AND p.bucket_hi = h.bucket_hi AND p.to_seq >= h.flush_seq),
counted AS (
  SELECT u.*, h.count AS c_from FROM upto u ASOF LEFT JOIN hist_rows h
    ON u.dir = h.dir AND u.metric = h.metric AND u.tenant = h.tenant AND u.bucket_hi = h.bucket_hi AND u.from_seq >= h.flush_seq)
SELECT dir, win, metric, tenant, bucket_hi, coalesce(c_to, 0) - coalesce(c_from, 0) AS n FROM counted;

CREATE OR REPLACE VIEW window_q AS
WITH c AS (
  SELECT dir, win, metric, tenant, bucket_hi, n,
    sum(n) OVER (PARTITION BY dir, win, metric, tenant ORDER BY bucket_hi ROWS UNBOUNDED PRECEDING) AS cum,
    sum(n) OVER (PARTITION BY dir, win, metric, tenant) AS total
  FROM window_hist WHERE n > 0)
SELECT dir, win, metric, tenant, max(total) AS samples,
  min(bucket_hi) FILTER (WHERE cum * 100 >= total * 50) AS p50,
  min(bucket_hi) FILTER (WHERE cum * 100 >= total * 99) AS p99
FROM c GROUP BY dir, win, metric, tenant;

CREATE OR REPLACE VIEW whole_q AS
WITH latest AS (
  SELECT dir, metric, tenant, bucket_hi, arg_max(count, flush_seq) AS n FROM hist_rows GROUP BY dir, metric, tenant, bucket_hi),
c AS (
  SELECT dir, metric, tenant, bucket_hi, n,
    sum(n) OVER (PARTITION BY dir, metric, tenant ORDER BY bucket_hi ROWS UNBOUNDED PRECEDING) AS cum,
    sum(n) OVER (PARTITION BY dir, metric, tenant) AS total
  FROM latest WHERE n > 0)
SELECT dir, metric, tenant, max(total) AS samples,
  min(bucket_hi) FILTER (WHERE cum * 100 >= total * 50) AS p50,
  min(bucket_hi) FILTER (WHERE cum * 100 >= total * 99) AS p99
FROM c GROUP BY dir, metric, tenant;

CREATE OR REPLACE VIEW quiet_tenant AS SELECT 'tenant1' AS tenant;

CREATE OR REPLACE VIEW goodput AS
WITH span AS (SELECT dir, min(from_seq) AS s0, max(to_seq) AS s1 FROM lg_windows GROUP BY dir),
pts AS (
  SELECT s.dir, CASE WHEN s.s0 = -1 THEN 0 ELSE a.t_ns END AS t0, b.t_ns AS t1, CASE WHEN s.s0 = -1 THEN 0 ELSE a.value END AS ok0,
    b.value AS ok1 FROM span s
  LEFT JOIN lgm a ON a.dir = s.dir AND a.flush_seq = s.s0 AND a.metric = 'completed' AND a.outcome = 'ok' AND a.tenant = ''
  LEFT JOIN lgm b ON b.dir = s.dir AND b.flush_seq = s.s1 AND b.metric = 'completed' AND b.outcome = 'ok' AND b.tenant = '')
SELECT dir, (ok1 - ok0) * 1000000000 // greatest(t1 - t0, 1) AS ok_per_s FROM pts WHERE t0 IS NOT NULL AND t1 IS NOT NULL AND ok0 IS NOT NULL AND ok1 IS NOT NULL;

CREATE OR REPLACE VIEW run_values AS
SELECT r.bench, r.arm, r.rep, r.dir, m.metric, m.value, m.worst, m.windows FROM r
JOIN (
  SELECT dir, 'p50_ns' AS metric, median(p50)::BIGINT AS value, max(p50) AS worst, count(*) AS windows FROM window_q WHERE metric = 'latency' AND tenant = '' GROUP BY dir
  UNION ALL SELECT dir, 'p99_ns', median(p99)::BIGINT, max(p99), count(*) FROM window_q WHERE metric = 'latency' AND tenant = '' GROUP BY dir
  UNION ALL SELECT dir, 'quiet_p99_ns', median(p99)::BIGINT, max(p99), count(*) FROM window_q
    WHERE metric = 'tenant_latency' AND tenant = (SELECT tenant FROM quiet_tenant) GROUP BY dir
  UNION ALL SELECT dir, 'reconnect_p50_ns', p50, p50, 1 FROM whole_q WHERE metric = 'latency' AND tenant = ''
  UNION ALL SELECT dir, 'reconnect_p99_ns', p99, p99, 1 FROM whole_q WHERE metric = 'latency' AND tenant = ''
  UNION ALL SELECT dir, 'statement_p50_ns', p50, p50, 1 FROM whole_q WHERE metric = 'latency_from_send' AND tenant = ''
  UNION ALL SELECT dir, 'goodput_per_s', ok_per_s, ok_per_s, 1 FROM goodput
) m USING (dir)
WHERE (r.closed_loop AND m.metric LIKE 'reconnect%' OR m.metric = 'statement_p50_ns' AND r.closed_loop)
   OR (NOT r.closed_loop AND m.metric IN ('p50_ns', 'p99_ns', 'goodput_per_s'))
   OR (r.profile = 'noisy' AND m.metric = 'quiet_p99_ns');

CREATE OR REPLACE VIEW windowed_benches AS
SELECT DISTINCT bench FROM margins WHERE metric IN ('p50_ns', 'p99_ns', 'quiet_p99_ns', 'goodput_per_s');

CREATE OR REPLACE VIEW window_checks AS
SELECT r.bench, r.arm, r.rep, r.dir, 'no-window' AS reason, 'no flush between the warm-up and the end of the run' AS detail
FROM r WHERE r.bench IN (SELECT bench FROM windowed_benches) AND NOT r.closed_loop
  AND r.alg IN (SELECT rdir FROM runfiles) AND r.dir NOT IN (SELECT dir FROM lg_windows)
UNION ALL
SELECT r.bench, r.arm, r.rep, r.dir, 'required-input', 'no measured value for ' || m.metric
FROM r JOIN margins m ON m.bench = r.bench AND m.direction <> 'none' AND m.metric <> 'goodput_per_s'
WHERE NOT EXISTS (SELECT 1 FROM run_values v WHERE v.dir = r.dir AND v.metric = m.metric AND v.value IS NOT NULL);

CREATE OR REPLACE VIEW valid AS
SELECT r.* FROM r WHERE r.dir NOT IN (SELECT dir FROM checks) AND r.dir NOT IN (SELECT dir FROM window_checks);

CREATE OR REPLACE VIEW invalid AS
SELECT * FROM checks UNION ALL SELECT * FROM window_checks;

CREATE OR REPLACE VIEW arm_stats AS
SELECT v.bench, v.arm, rv.metric, count(*) AS runs_valid, median(rv.value) AS med, min(rv.value) AS lo, max(rv.value) AS hi,
       quantile_cont(rv.value, 0.25) AS q25, quantile_cont(rv.value, 0.75) AS q75, max(rv.worst) AS worst_window
FROM valid v JOIN run_values rv USING (dir) GROUP BY v.bench, v.arm, rv.metric;

CREATE OR REPLACE VIEW arm_runs AS
SELECT r.bench, r.arm, count(*) AS runs_total, count(*) FILTER (WHERE r.dir IN (SELECT dir FROM valid)) AS runs_valid
FROM r GROUP BY r.bench, r.arm;

CREATE OR REPLACE VIEW floor AS
WITH stats AS MATERIALIZED (SELECT * FROM arm_stats)
SELECT m.bench, m.metric, m.baseline_arm, m.aa_arm, x.med AS x, a.med AS x_aa, abs(a.med - x.med) AS floor,
       abs(a.med - x.med) / nullif(x.med, 0) AS floor_ratio, x.runs_valid AS x_runs, a.runs_valid AS aa_runs,
       x.lo AS x_lo, x.hi AS x_hi, a.lo AS aa_lo, a.hi AS aa_hi
FROM (SELECT DISTINCT bench, metric, baseline_arm, aa_arm FROM margins WHERE direction <> 'none' AND bench IN (SELECT bench FROM r)) m
LEFT JOIN stats x ON x.bench = m.bench AND x.arm = m.baseline_arm AND x.metric = m.metric
LEFT JOIN stats a ON a.bench = m.bench AND a.arm = m.aa_arm AND a.metric = m.metric;

CREATE OR REPLACE VIEW verdicts AS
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
LEFT JOIN stats y ON y.bench = m.bench AND y.arm = m.candidate_arm AND y.metric = m.metric;

CREATE OR REPLACE VIEW dbv AS SELECT adir, key, try_cast(value AS BIGINT) AS value FROM db;

CREATE OR REPLACE VIEW tenant_final AS
SELECT dir,
  sum(value) FILTER (WHERE metric = 'tenant_completed' AND tenant = (SELECT tenant FROM quiet_tenant) AND outcome = 'ok') AS quiet_ok,
  sum(value) FILTER (WHERE metric = 'tenant_intended' AND tenant = (SELECT tenant FROM quiet_tenant)) AS quiet_intended,
  sum(value) FILTER (WHERE metric = 'tenant_completed' AND tenant = 'tenant0' AND outcome = 'refused') AS flooder_refused,
  sum(value) FILTER (WHERE metric = 'tenant_completed' AND outcome = 'refused') AS all_refused
FROM lg_final WHERE tenant <> '' GROUP BY dir;

CREATE OR REPLACE VIEW exact_values AS
SELECT r.bench, r.arm, r.rep, r.dir, x.metric, x.value FROM r
JOIN lg_totals t USING (dir)
LEFT JOIN gw_totals g USING (dir)
LEFT JOIN tenant_final q USING (dir)
CROSS JOIN LATERAL (
  SELECT 'connected' AS metric, r.conns - t.connect_failures AS value
  UNION ALL SELECT 'refused_at_connect', t.connect_failures
  UNION ALL SELECT 'backends_peak', (SELECT value FROM dbv WHERE adir = r.adir AND key = 'backends_peak')
  UNION ALL SELECT 'pool_peak', g.pool_peak WHERE g.pool_peak IS NOT NULL
  UNION ALL SELECT 'requests', t.sent
  UNION ALL SELECT 'ok', t.ok
  UNION ALL SELECT 'refused', t.refused
  UNION ALL SELECT 'hot_reads', (SELECT value FROM dbv WHERE adir = r.adir AND key = 'calls_bench_hot') WHERE r.bench = 'b2h'
  UNION ALL SELECT 'zipf_reads', (SELECT value FROM dbv WHERE adir = r.adir AND key = 'calls_bench_kv') WHERE r.bench = 'b2z'
  UNION ALL SELECT 'read_share_ppm', (SELECT value FROM dbv WHERE adir = r.adir AND key = 'calls_bench_kv') * 1000000 // greatest(t.ok, 1) WHERE r.bench = 'b2z'
  UNION ALL SELECT 'quiet_ok', q.quiet_ok WHERE r.profile = 'noisy'
  UNION ALL SELECT 'quiet_intended', q.quiet_intended WHERE r.profile = 'noisy'
  UNION ALL SELECT 'flooder_shed_share_ppm', q.flooder_refused * 1000000 // greatest(q.all_refused, 1) WHERE r.profile = 'noisy' AND q.all_refused > 0
  UNION ALL SELECT 'goodput_per_s', (SELECT ok_per_s FROM goodput WHERE dir = r.dir)
  UNION ALL SELECT 'limit_lowest', g.limit_lowest WHERE g.limit_lowest IS NOT NULL
  UNION ALL SELECT 'limit_decreases', g.limit_decreases WHERE g.limit_decreases IS NOT NULL
  UNION ALL SELECT 'gateway_received', g.received WHERE g.received IS NOT NULL
) x WHERE x.value IS NOT NULL;

CREATE OR REPLACE TABLE required_exact AS SELECT * FROM (VALUES
  ('b1', '', 'connected'), ('b1', '', 'refused_at_connect'), ('b1', '', 'backends_peak'), ('b1', '', 'ok'), ('b1', '', 'goodput_per_s'),
  ('b1', 'gateway', 'pool_peak'), ('b2h', '', 'hot_reads'), ('b2h', '', 'requests'), ('b2h', '', 'ok'), ('b2z', '', 'zipf_reads'),
  ('b2z', '', 'read_share_ppm'), ('b2z', '', 'ok'), ('b2z', '', 'goodput_per_s'), ('b3', '', 'quiet_ok'), ('b3', '', 'quiet_intended'),
  ('b3', 'refused', 'flooder_shed_share_ppm'), ('b3', '', 'goodput_per_s'), ('b3', '', 'refused'), ('b5', '', 'ok'), ('b5', '', 'refused'),
  ('b5', '', 'gateway_received')
) t(bench, kind, metric);

CREATE OR REPLACE VIEW exact_stats AS
SELECT v.bench, v.arm, e.metric, count(*) AS runs_valid, min(e.value) AS lo, max(e.value) AS hi, median(e.value) AS med, max(e.value) - min(e.value) AS spread
FROM valid v JOIN exact_values e USING (dir) GROUP BY v.bench, v.arm, e.metric;

CREATE OR REPLACE VIEW interleave AS
WITH arms AS (SELECT bench, count(DISTINCT arm) AS n_arms, min(pos) AS start FROM r GROUP BY bench),
blocks AS (SELECT r.bench, r.rep, min(r.pos) AS lo, max(r.pos) AS hi, count(*) AS runs, count(DISTINCT r.arm) AS arms FROM r GROUP BY r.bench, r.rep)
SELECT b.bench, b.rep, 'rep ' || b.rep || ' spans positions ' || b.lo || '..' || b.hi || ' with ' || b.runs || ' runs of ' || b.arms
       || ' arms; want each of the ' || a.n_arms || ' arms once in ' || a.n_arms || ' consecutive positions' AS detail
FROM blocks b JOIN arms a USING (bench)
WHERE b.runs <> a.n_arms OR b.arms <> a.n_arms OR b.hi - b.lo + 1 <> a.n_arms OR b.lo <> a.start + b.rep * a.n_arms
UNION ALL
SELECT bench, -1, 'order seed: ' || count(*) FILTER (WHERE try_cast(order_seed AS BIGINT) IS NULL) || ' runs without one, '
       || count(DISTINCT order_seed) || ' distinct over ' || count(DISTINCT arm) || ' arms; want one recorded integer seed per benchmark'
FROM r GROUP BY bench
HAVING count(*) FILTER (WHERE try_cast(order_seed AS BIGINT) IS NULL) > 0 OR (count(DISTINCT arm) > 1 AND count(DISTINCT order_seed) > 1);

CREATE OR REPLACE VIEW problems AS
WITH bad AS MATERIALIZED (SELECT * FROM invalid),
good AS MATERIALIZED (SELECT r.* FROM r WHERE NOT EXISTS (SELECT 1 FROM bad WHERE bad.dir = r.dir)),
counts AS MATERIALIZED (
 SELECT r.bench, r.arm, count(*) AS runs_total, count(*) FILTER (WHERE g.dir IS NOT NULL) AS runs_valid
 FROM r LEFT JOIN good g USING (dir) GROUP BY r.bench, r.arm),
measured AS MATERIALIZED (SELECT rv.* FROM run_values rv JOIN good USING (dir)),
missing_verdict AS (
 SELECT DISTINCT m.bench, m.candidate_arm, m.metric FROM margins m
 CROSS JOIN LATERAL (SELECT unnest([m.baseline_arm, m.aa_arm, m.candidate_arm]) AS arm) a
 LEFT JOIN (SELECT bench, arm, metric, count(*) AS n FROM measured GROUP BY bench, arm, metric) c
 ON c.bench = m.bench AND c.arm = a.arm AND c.metric = m.metric
 WHERE m.direction <> 'none' AND m.bench IN (SELECT bench FROM r) AND coalesce(c.n, 0) < m.min_valid_runs)
SELECT 'margins-domain' AS problem, coalesce(bench, '') AS bench, coalesce(candidate_arm, '') AS arm, 'missing or unknown margins value' AS detail
FROM margins WHERE coalesce(bench,'') = '' OR coalesce(metric,'') = '' OR coalesce(baseline_arm,'') = '' OR coalesce(aa_arm,'') = ''
 OR coalesce(candidate_arm,'') = '' OR coalesce(direction,'') NOT IN ('none','higher','lower','not-higher')
 OR metric NOT IN ('levels','p50_ns','p99_ns','quiet_p99_ns','reconnect_p50_ns','reconnect_p99_ns','statement_p50_ns','goodput_per_s')
 OR coalesce(claim, '') = '' OR margin_ratio IS NULL OR NOT isfinite(margin_ratio) OR margin_ratio < 0 OR min_valid_runs IS NULL OR min_valid_runs < 1
 OR window_ns IS NULL OR window_ns <= 0 OR foreign_avg_mc IS NULL OR foreign_window_mc IS NULL
UNION ALL
SELECT 'missing-input' AS problem, bench, arm, reason || ': ' || coalesce(detail, 'missing') AS detail FROM bad WHERE reason IN ('required-input', 'manifest-domain', 'manifest', 'loadgen-metrics-missing', 'gateway-metrics-missing', 'loadgen-run-missing', 'gateway-run-missing', 'gateway-config-missing', 'gateway-config', 'tls')
UNION ALL
SELECT 'invalid-verdict' AS problem, bench, candidate_arm AS arm, 'insufficient measured runs for ' || metric AS detail FROM missing_verdict
UNION ALL
SELECT 'missing-arm' AS problem, m.bench, a.arm, 'margins row ' || m.metric || ' names arm ' || a.arm || ' and the manifest has no run of it' AS detail
FROM margins m CROSS JOIN LATERAL (SELECT unnest([m.baseline_arm, m.aa_arm, m.candidate_arm]) AS arm) a
WHERE m.bench IN (SELECT bench FROM r) AND NOT EXISTS (SELECT 1 FROM r WHERE r.bench = m.bench AND r.arm = a.arm)
UNION ALL
SELECT 'too-few-valid', m.bench, a.arm, a.arm || ' has ' || coalesce(n.runs_valid, 0) || ' valid runs of ' || coalesce(n.runs_total, 0) || ', fewer than '
       || m.min_valid_runs
FROM (SELECT bench, max(min_valid_runs) AS min_valid_runs, list_distinct(flatten(list([baseline_arm, aa_arm, candidate_arm]))) AS arms FROM margins GROUP BY bench) m
CROSS JOIN LATERAL (SELECT unnest(m.arms) AS arm) a
LEFT JOIN counts n ON n.bench = m.bench AND n.arm = a.arm
WHERE m.bench IN (SELECT bench FROM r) AND EXISTS (SELECT 1 FROM r WHERE r.bench = m.bench AND r.arm = a.arm) AND coalesce(n.runs_valid, 0) < m.min_valid_runs
UNION ALL
SELECT 'run-dir-missing', r.bench, r.arm, r.dir || ' is named in the manifest and has no files'
FROM r WHERE r.adir NOT IN (SELECT adir FROM cpu) AND r.adir NOT IN (SELECT adir FROM db) AND (r.alg IS NULL OR r.alg NOT IN (SELECT rdir FROM runfiles))
UNION ALL
SELECT 'no-metric-rows', m.bench, m.baseline_arm, 'no valid run of ' || m.bench || ' has a value for ' || m.metric
FROM (SELECT DISTINCT bench, metric, baseline_arm FROM margins WHERE direction <> 'none') m
WHERE m.bench IN (SELECT bench FROM r) AND NOT EXISTS (SELECT 1 FROM measured v WHERE v.bench = m.bench AND v.metric = m.metric)
UNION ALL
SELECT 'margins-not-declared', r.bench, r.arm, r.dir || ' (main campaign) records ' || CASE WHEN r.margins_commit = '' THEN 'no margins commit'
       ELSE 'margins commit ' || r.margins_commit || ', not a 40-digit hexadecimal commit id' END
FROM r WHERE r.phase = 'main' AND (NOT regexp_full_match(r.margins_commit, '[0-9a-f]{40}') OR r.margins_commit = repeat('0', 40))
UNION ALL
SELECT 'margins-not-declared', '', '', 'the main campaign records ' || count(DISTINCT margins_commit) || ' margins commits: ' || string_agg(DISTINCT margins_commit, ' ')
FROM r WHERE r.phase = 'main' HAVING count(DISTINCT margins_commit) > 1
UNION ALL
SELECT 'empty-manifest', '', '', 'bench.csv names no run' WHERE NOT EXISTS (SELECT 1 FROM r)
UNION ALL
SELECT 'no-dir', coalesce(r.bench, ''), coalesce(r.arm, ''), 'manifest row with no run directory' FROM r WHERE coalesce(r.dir, '') = ''
UNION ALL
SELECT 'duplicate-margins', bench, candidate_arm, 'margins rows ' || count(*) || ' for ' || bench || ' ' || metric || ' ' || baseline_arm || ' against ' || candidate_arm
FROM margins GROUP BY bench, metric, baseline_arm, candidate_arm HAVING count(*) > 1
UNION ALL
SELECT 'key-type', bench, '', 'TLS runs record key types [' || coalesce(string_agg(DISTINCT key_type, ', '), '') || '] and '
       || count(*) FILTER (WHERE key_type = '') || ' runs record none; want one key type per benchmark'
FROM r WHERE bench IN (SELECT bench FROM r WHERE client_tls = 'require') GROUP BY bench
HAVING count(DISTINCT key_type) FILTER (WHERE key_type <> '') <> 1 OR count(*) FILTER (WHERE key_type = '') > 0
UNION ALL
SELECT 'exact-value-missing', v.bench, v.arm, v.dir || ' has no value for ' || q.metric
FROM r v JOIN required_exact q ON q.bench = v.bench AND (q.kind = '' OR q.kind = v.kind OR (q.kind = 'gateway' AND v.kind <> 'direct')
  OR (q.kind = 'refused' AND coalesce((SELECT refused FROM lg_totals t WHERE t.dir = v.dir), 0) > 0))
WHERE (q.metric <> 'goodput_per_s' OR v.dir IN (SELECT dir FROM good))
 AND NOT EXISTS (SELECT 1 FROM exact_values e WHERE e.dir = v.dir AND e.metric = q.metric)
UNION ALL
SELECT 'not-interleaved', bench, '', detail FROM interleave
UNION ALL
SELECT 'no-margins', r.bench, '', 'benchmark ' || r.bench || ' has runs and no margins row' FROM (SELECT DISTINCT bench FROM r) r WHERE r.bench NOT IN (SELECT bench FROM margins);

CREATE OR REPLACE VIEW queue_gauge_measured_before_fix AS
SELECT q.campaign FROM (VALUES
 ('main-20261129T191124Z', 1795979603286828713::BIGINT, 'f74c4623a21092045fd9bcb3070234d9cac70f4a'),
 ('main-20261129T180704Z', 1795975732435769929::BIGINT, 'f74c4623a21092045fd9bcb3070234d9cac70f4a')
) q(campaign, first_start, margins_commit)
JOIN manifest m ON m.campaign = q.campaign
GROUP BY q.campaign, q.first_start, q.margins_commit
HAVING min(try_cast(m.start_unix_ns AS BIGINT)) = q.first_start
 AND bool_and(m.margins_commit IS NOT DISTINCT FROM q.margins_commit);

CREATE OR REPLACE TABLE level_gauges AS SELECT * FROM (VALUES
  ('process', 'goroutines', 32, 0.0), ('process', 'heap_inuse_bytes', 16777216, 0.25), ('process', 'open_fds', 16, 0.0),
  ('engine', 'clients_connected', 8, 0.0), ('engine', 'database_open', 2, 0.0), ('admission', 'tenants', 4, 0.0),
  ('admission', 'fair_states', 4, 0.0), ('admission', 'active_tenants', 4, 0.0), ('coalescer', 'table_size', 64, 0.0),
  ('coalescer', 'no_share', 8, 0.0)
) t(component, metric, tol_abs, tol_ratio);

CREATE OR REPLACE VIEW gw_levels AS
SELECT g.dir, g.flush_seq, g.t_ns, g.component, g.metric,
  g.value + CASE WHEN plant_on('leak') AND g.component = 'process' AND g.metric = 'goroutines' THEN g.flush_seq * 40 ELSE 0 END AS value
FROM gwm g JOIN level_gauges l USING (component, metric) WHERE g.tenant = '';

CREATE OR REPLACE VIEW level_points AS
SELECT r.dir, r.bench, k.point,
  CASE k.point
    WHEN 0 THEN r.lg_start_unix_ns - 1
    WHEN 4 THEN r.lg_start_unix_ns + r.duration_ns + r.after_ns
    ELSE r.lg_start_unix_ns + r.warmup_ns + (r.duration_ns - r.warmup_ns) * k.point // 3 END AS at_ns
FROM r CROSS JOIN (SELECT unnest([0, 1, 2, 3, 4]) AS point) k WHERE r.bench = 'b5';

CREATE OR REPLACE VIEW soak_points AS
WITH span AS (SELECT min(lg_start_unix_ns) AS t0, max(lg_start_unix_ns + duration_ns) AS t1, max(duration_ns) AS seg FROM r WHERE bench = 'soak'),
d AS (SELECT min(dir) AS dir FROM r WHERE bench = 'soak')
SELECT d.dir, 'soak' AS bench, k.point, CASE WHEN k.point = 0 THEN s.t0 ELSE s.t0 + (s.t1 - s.t0) * k.point // 3 - s.seg // 2 END AS at_ns
FROM span s, d CROSS JOIN (SELECT unnest([1, 2, 3]) AS point) k WHERE s.t0 IS NOT NULL;

CREATE OR REPLACE VIEW level_values AS
WITH pts AS (SELECT * FROM level_points UNION ALL SELECT * FROM soak_points),
at_flush AS (
  SELECT p.dir, p.bench, p.point, max(f.flush_seq) AS flush_seq
  FROM pts p JOIN (SELECT DISTINCT dir, flush_seq, t_ns FROM gw_levels) f ON f.dir = p.dir AND f.t_ns <= p.at_ns GROUP BY p.dir, p.bench, p.point)
SELECT a.dir, a.bench, a.point, v.component, v.metric, v.value
FROM at_flush a JOIN gw_levels v ON v.dir = a.dir AND v.flush_seq = a.flush_seq;

CREATE OR REPLACE VIEW level_runs AS
SELECT dir, bench FROM r WHERE bench = 'b5'
UNION ALL SELECT min(dir), 'soak' FROM r WHERE bench = 'soak' HAVING count(*) > 0;

CREATE OR REPLACE VIEW level_checks AS
WITH p AS (
  SELECT dir, bench, component, metric,
    max(value) FILTER (WHERE point = 1) AS a, max(value) FILTER (WHERE point = 2) AS b, max(value) FILTER (WHERE point = 3) AS c,
    max(value) FILTER (WHERE point = 0) AS before, max(value) FILTER (WHERE point = 4) AS after
  FROM level_values GROUP BY dir, bench, component, metric)
SELECT u.dir, u.bench, l.component, l.metric, p.a, p.b, p.c, p.before, p.after, l.tol_abs + l.tol_ratio * p.b AS tol,
  CASE WHEN p.a IS NULL OR p.b IS NULL OR p.c IS NULL THEN 'missing-point'
       WHEN abs(p.c - p.b) > l.tol_abs + l.tol_ratio * p.b THEN 'last-step-beyond-tolerance'
       WHEN p.c > p.a + l.tol_abs + l.tol_ratio * p.b AND p.c > p.b AND p.b > p.a THEN 'keeps-growing'
       ELSE 'ok' END AS level
FROM level_runs u CROSS JOIN level_gauges l
LEFT JOIN p ON p.dir = u.dir AND p.bench = u.bench AND p.component = l.component AND p.metric = l.metric;
