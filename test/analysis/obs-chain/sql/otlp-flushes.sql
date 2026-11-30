-- Per flush: the OTLP adapter's own counters and the collector's adapter rows, with t_ns, for the
-- outage and configuration checks of the chain check. Refused unless every run is schema version 1.
SELECT m.instance, m.flush_seq, m.t_ns, m.metric, m.reason, m.value
FROM metrics m, (SELECT CASE WHEN count(*) FILTER (WHERE schema_version <> 1) > 0 OR count(*) = 0
                            THEN error('obs-chain: a run is missing or not schema version 1') ELSE 1 END AS ok FROM runs) v
WHERE m.component = 'obs' AND (m.metric LIKE 'otlp_%' OR m.metric IN ('adapters', 'export_errors', 'adapter_failing', 'publishes'))
ORDER BY ALL;
