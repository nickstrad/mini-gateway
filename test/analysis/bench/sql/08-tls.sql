-- requires: 04-verdict.sql rows of b4 and b4s; manifest key_type
-- TLS on against off: cost per statement (b4, p50 and p99 of latency from the intended send) and per reconnect (b4s, closed loop,
-- latency from the cycle start), y - x with the A/A floor and the verdict; the certificate's key type.
SELECT v.bench, v.metric, v.verdict, v.x::BIGINT AS tls_off, v.y::BIGINT AS tls_require, v.diff::BIGINT AS cost_ns, v.floor::BIGINT AS floor,
       v.margin::BIGINT AS margin, v.x_runs, v.y_runs, v.aa_runs, (SELECT max(key_type) FROM r WHERE r.bench = v.bench) AS key_type
FROM verdicts v WHERE v.bench IN ('b4', 'b4s') ORDER BY v.bench, v.metric;
