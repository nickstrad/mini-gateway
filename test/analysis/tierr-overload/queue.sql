-- requires: engine.requests_queued_peak engine.queue_capacity admission.queued_peak admission.capacity engine.requests_shed
-- claim: tierr-overload: at ten times its capacity the real binary's queue never holds more than its capacity: in every flush the admission queued peak is at most its capacity, and the engine's queued peak at most queue_capacity + 1 (the engine counts a request accepted by a push that evicts another for the rest of that event, before the evicted one is answered 53M01); by the final flush the queue filled to its capacity and requests were shed.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
(WITH f AS (
    SELECT m.run_id, m.flush_seq,
           max(m.value) FILTER (WHERE m.component = 'engine' AND m.metric = 'requests_queued_peak') AS engine_peak,
           max(m.value) FILTER (WHERE m.component = 'engine' AND m.metric = 'queue_capacity') AS engine_capacity,
           max(m.value) FILTER (WHERE m.component = 'admission' AND m.metric = 'queued_peak') AS admission_peak,
           max(m.value) FILTER (WHERE m.component = 'admission' AND m.metric = 'capacity') AS admission_capacity,
           coalesce(sum(m.value) FILTER (WHERE m.component = 'engine' AND m.metric = 'requests_shed'), 0) AS shed
    FROM metrics m JOIN runs r USING (run_id)
    WHERE r.scenario = 'tierr-overload'
    GROUP BY m.run_id, m.flush_seq
)
SELECT run_id || ' flush ' || flush_seq || ': engine queued peak ' || coalesce(engine_peak, -1) || ' of ' || coalesce(engine_capacity, -1)
       || ' + 1, admission queued peak ' || coalesce(admission_peak, -1) || ' of ' || coalesce(admission_capacity, -1)
FROM f
WHERE engine_peak IS NULL OR engine_capacity IS NULL OR admission_peak IS NULL OR admission_capacity IS NULL
   OR engine_peak > engine_capacity + 1 OR admission_peak > admission_capacity
UNION ALL
SELECT run_id || ': final flush: admission queued peak ' || arg_max(admission_peak, flush_seq) || ' of ' || arg_max(admission_capacity, flush_seq)
       || ', shed ' || arg_max(shed, flush_seq)
FROM f GROUP BY run_id
HAVING arg_max(admission_peak, flush_seq) <> arg_max(admission_capacity, flush_seq) OR arg_max(shed, flush_seq) < 1)
UNION ALL
SELECT 'no run of tierr-overload' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'tierr-overload');
