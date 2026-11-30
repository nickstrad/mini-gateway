-- requires: loadgen latency, tenant_latency (the quiet tenant), latency_from_send; the validity rules of 01-validity.sql
-- Per benchmark, arm and timed metric over the valid runs: the median of the per-run values (each the median of its windows), the
-- spread (min-max and IQR) and the worst window; beside it the arm's valid and total runs.
SELECT s.bench, s.arm, s.metric, s.runs_valid, n.runs_total, s.med::BIGINT AS median, s.lo AS min, s.hi AS max, s.q25::BIGINT AS q25,
       s.q75::BIGINT AS q75, s.worst_window
FROM arm_stats s JOIN arm_runs n USING (bench, arm) ORDER BY s.bench, s.metric, s.arm;
