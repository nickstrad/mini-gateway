-- The final flush's histogram buckets of every run (bucket_hi exclusive), for the chain comparator.
-- Refused unless every run is schema version 1.
SELECT h.instance, h.component, h.metric, h.tenant, h.outcome, h.reason, h.mode, h.unit, h.bucket_lo, h.bucket_hi, h.count
FROM final_hist h, (SELECT CASE WHEN count(*) FILTER (WHERE schema_version <> 1) > 0 OR count(*) = 0
                               THEN error('obs-chain: a run is missing or not schema version 1') ELSE 1 END AS ok FROM runs) v
ORDER BY ALL;
