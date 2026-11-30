-- requires: loadgen intended, sent, late, could_not_send, queued, in_flight, completed, target_rate, conns_open, connect_failures, cycles;
--   engine requests_received, requests_accepted, requests_rejected, requests_completed, requests_failed, requests_shed, requests_queued,
--   requests_in_flight, requests_coalesced, database_capacity, clients_by_tls; admission rule, limit_threshold; coalescer mode, join_mode;
--   run.csv of both run directories; cpu.csv
-- The invalid runs and why: each row is one run and one failed rule (a run can fail several). Invalid runs are dropped from every
-- median and counted per arm in 02-arms.sql.
SELECT bench, arm, rep, reason, detail, dir FROM invalid
UNION ALL
SELECT '', '', -1, 'empty-manifest', 'bench.csv names no run', '' WHERE NOT EXISTS (SELECT 1 FROM r)
ORDER BY bench, arm, rep, reason;
