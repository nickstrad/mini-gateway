-- requires: loadgen tenant_completed, tenant_intended (tenant1 quiet, tenant0 flooder), tenant_latency; 04-verdict.sql rows of b3
-- Headline 3 and shed attribution: per arm the quiet tenant's answered and intended requests (exact per run), the flooder's share of
-- refusals in parts per million, goodput; the quiet tenant's p99 ratio FIFO / full stack per queue rule comes from 04-verdict.sql.
SELECT e.arm, e.metric, e.runs_valid, e.med::BIGINT AS median, e.lo AS min, e.hi AS max, e.spread
FROM exact_stats e WHERE e.bench = 'b3' AND e.metric IN ('quiet_ok', 'quiet_intended', 'flooder_shed_share_ppm', 'goodput_per_s', 'refused', 'limit_lowest')
ORDER BY e.metric, e.arm;
