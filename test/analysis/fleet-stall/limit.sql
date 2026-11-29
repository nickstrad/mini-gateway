-- requires: admission.limit admission.limit_ceiling admission.limit_lowest
-- claim: fleet-stall: in every flush the three adaptive limits sum to at most the sum of their ceilings; every limit fell below its ceiling during the stall and is back at it in the final flush.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
SELECT r.run_id || ': ' || coalesce(n.k, 0) || ' distinct instances, run.csv says ' || r.instances
FROM runs r LEFT JOIN (SELECT run_id, count(DISTINCT instance) AS k FROM metrics GROUP BY run_id) n USING (run_id)
WHERE coalesce(n.k, 0) <> r.instances
UNION ALL
(WITH f AS (
    SELECT run_id, flush_seq, sum(value) FILTER (WHERE metric = 'limit') AS lim, sum(value) FILTER (WHERE metric = 'limit_ceiling') AS ceil
    FROM metrics WHERE component = 'admission' GROUP BY ALL
)
SELECT run_id || ': flush ' || flush_seq || ': limits sum to ' || lim || ', ceilings ' || ceil FROM f WHERE lim > ceil)
UNION ALL
SELECT l.run_id || ': ' || l.instance || ' lowest limit ' || l.value || ' never fell below its ceiling ' || c.value
FROM final l JOIN final c ON c.run_id = l.run_id AND c.instance = l.instance AND c.component = 'admission' AND c.metric = 'limit_ceiling'
WHERE l.component = 'admission' AND l.metric = 'limit_lowest' AND l.value >= c.value
UNION ALL
SELECT l.run_id || ': ' || l.instance || ' ended at ' || l.value || ', below its ceiling ' || c.value
FROM final l JOIN final c ON c.run_id = l.run_id AND c.instance = l.instance AND c.component = 'admission' AND c.metric = 'limit_ceiling'
WHERE l.component = 'admission' AND l.metric = 'limit' AND l.value < c.value
UNION ALL
SELECT 'no run of fleet-stall' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'fleet-stall');
