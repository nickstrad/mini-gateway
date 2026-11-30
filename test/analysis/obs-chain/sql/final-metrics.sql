-- The final flush's scalar rows of every run, for the chain comparator (scripts/obs-chain.sh).
-- Refused unless every run is schema version 1.
SELECT f.instance, f.component, f.metric, f.kind, f.tenant, f.outcome, f.reason, f.mode, f.value
FROM final f, (SELECT CASE WHEN count(*) FILTER (WHERE schema_version <> 1) > 0 OR count(*) = 0
                           THEN error('obs-chain: a run is missing or not schema version 1') ELSE 1 END AS ok FROM runs) v
ORDER BY ALL;
