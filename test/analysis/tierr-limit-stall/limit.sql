-- requires: admission.limit admission.limit_decreases admission.limit_statements admission.limit_signals admission.limit_not_signal admission.limit_outstanding
-- claim: tierr-limit-stall: against real Postgres, a 200ms lock on the table every statement reads lowered the adaptive limit by latency at least once; the limit stays between its floor and ceiling in every flush; every statement forwarded ended in one signal or "not a signal" by the final flush.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
(WITH f AS (
    SELECT r.run_id,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_decreases' AND f.reason = 'latency'), 0) AS latency,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_statements'), 0) AS sent,
           coalesce(sum(f.value) FILTER (WHERE f.metric IN ('limit_signals', 'limit_not_signal')), 0) AS ended,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_outstanding'), 0) AS outstanding
    FROM runs r JOIN final f USING (run_id) WHERE r.scenario = 'tierr-limit-stall' AND f.component = 'admission' GROUP BY r.run_id
)
SELECT run_id || ': latency decreases ' || latency || ', statements ' || sent || ' ended ' || ended || ' outstanding ' || outstanding
FROM f WHERE latency < 1 OR sent <> ended + outstanding OR outstanding <> 0)
UNION ALL
(SELECT m.run_id || ' flush ' || m.flush_seq || ': limit ' || max(m.value) FILTER (WHERE m.metric = 'limit')
 FROM metrics m JOIN runs r USING (run_id)
 WHERE r.scenario = 'tierr-limit-stall' AND m.component = 'admission'
 GROUP BY m.run_id, m.flush_seq
 HAVING max(m.value) FILTER (WHERE m.metric = 'limit') < max(m.value) FILTER (WHERE m.metric = 'limit_floor')
     OR max(m.value) FILTER (WHERE m.metric = 'limit') > max(m.value) FILTER (WHERE m.metric = 'limit_ceiling'))
UNION ALL
SELECT 'no run of tierr-limit-stall' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'tierr-limit-stall');
