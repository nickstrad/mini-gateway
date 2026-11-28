-- requires: admission.limit_decreases admission.limit_reversals admission.limit_increases admission.limit_decrease_steps admission.limit_statements admission.limit_signals admission.limit_not_signal admission.limit_outstanding
-- claim: limit-noisy-stall: in every adaptive arm (both queue rules) the stall lowered the limit by latency (decreases by cause, none by timeout or connection loss in this scenario); direction changes stay under 2 x (1.2s / 5ms + 1) + 1 = 483 and under 2 x decreases + 1; increases minus decrease steps equal the final limit minus its ceiling; every statement forwarded ended in exactly one signal or "not a signal".
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
(WITH f AS (
    SELECT r.run_id, r.arm,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_decreases' AND f.reason = 'latency'), 0) AS latency,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_decreases' AND f.reason <> 'latency'), 0) AS other,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_decreases'), 0) AS decreases,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_reversals'), 0) AS reversals,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_increases'), 0) AS incs,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_decrease_steps'), 0) AS dec_steps,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit'), 0) AS lim,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_ceiling'), 0) AS ceiling,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_statements'), 0) AS sent,
           coalesce(sum(f.value) FILTER (WHERE f.metric IN ('limit_signals', 'limit_not_signal')), 0) AS ended,
           coalesce(sum(f.value) FILTER (WHERE f.metric = 'limit_outstanding'), 0) AS outstanding
    FROM runs r JOIN final f USING (run_id)
    WHERE r.scenario = 'limit-noisy-stall' AND r.arm IN ('adaptive', 'adaptive-control-law') AND f.component = 'admission'
    GROUP BY r.run_id, r.arm
)
SELECT run_id || ': decreases latency ' || latency || ' other ' || other || ', reversals ' || reversals || ', increases ' || incs || ' decrease steps ' || dec_steps
       || ', limit ' || lim || ' of ' || ceiling || ', statements ' || sent || ' ended ' || ended || ' outstanding ' || outstanding
FROM f
WHERE latency < 1 OR other <> 0 OR reversals > 483 OR reversals > 2 * decreases + 1 OR incs - dec_steps <> lim - ceiling OR sent <> ended + outstanding OR outstanding <> 0)
UNION ALL
SELECT 'no adaptive-control-law run of limit-noisy-stall' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'limit-noisy-stall' AND arm = 'adaptive-control-law')
UNION ALL
SELECT 'seed ' || s.seed || ': no ' || a.arm || ' run of limit-noisy-stall'
FROM (SELECT DISTINCT seed FROM runs WHERE scenario = 'limit-noisy-stall') s CROSS JOIN (VALUES ('adaptive'), ('adaptive-control-law')) a(arm)
WHERE NOT EXISTS (SELECT 1 FROM runs r WHERE r.scenario = 'limit-noisy-stall' AND r.seed = s.seed AND r.arm = a.arm);
