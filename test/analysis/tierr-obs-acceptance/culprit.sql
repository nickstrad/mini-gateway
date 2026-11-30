-- requires: engine.requests_received engine.requests_shed engine.database_dials engine.database_dial_failures engine.database_capacity engine.relay_pauses engine.clients_dropped engine.statement_time engine.queue_wait
-- claim: tierr-obs-acceptance: "what is slow?" answered from the flushed files alone, with the acceptance reader's rule over the first and the final flush of each run (fewer than 50 requests: none; a relay pause or a dropped client: client; a failed dial or more dials than the pool's capacity: pool dialling; a shed, or a median queue wait of at least 10 ms above the median statement time: queue; a median statement time of at least 10 ms: database; else none). The run behind the 25 ms delaying relay names database, the run without delay names none, the overloaded run names queue; every arm has a run and every run is one of the three arms. Fail closed: a run without one of the engine counters above at its
-- first or final flush, or with 50 requests or more and no statement_time or queue_wait samples, is a violation, never a zero.
SELECT run_id || ': schema_version ' || schema_version AS violation FROM runs WHERE schema_version <> 1
UNION ALL
(WITH b AS (
    SELECT r.run_id, split_part(r.run_id, '/', 2) AS arm, min(m.flush_seq) AS first_seq, max(m.flush_seq) AS last_seq
    FROM runs r JOIN metrics m USING (run_id)
    WHERE r.scenario = 'tierr-obs-acceptance'
    GROUP BY r.run_id
), s AS (
    SELECT b.run_id, b.arm,
           coalesce(sum(CASE WHEN m.flush_seq = b.last_seq THEN m.value ELSE -m.value END) FILTER (WHERE m.metric = 'requests_received'), 0) AS requests,
           coalesce(sum(CASE WHEN m.flush_seq = b.last_seq THEN m.value ELSE -m.value END) FILTER (WHERE m.metric = 'requests_shed'), 0) AS shed,
           coalesce(sum(CASE WHEN m.flush_seq = b.last_seq THEN m.value ELSE -m.value END) FILTER (WHERE m.metric = 'database_dials'), 0) AS dials,
           coalesce(sum(CASE WHEN m.flush_seq = b.last_seq THEN m.value ELSE -m.value END) FILTER (WHERE m.metric = 'database_dial_failures'), 0) AS dial_failures,
           coalesce(sum(CASE WHEN m.flush_seq = b.last_seq THEN m.value ELSE -m.value END) FILTER (WHERE m.metric IN ('relay_pauses', 'clients_dropped')), 0) AS stalls,
           coalesce(max(m.value) FILTER (WHERE m.metric = 'database_capacity' AND m.flush_seq = b.last_seq), 0) AS capacity,
           count(DISTINCT m.metric || '@' || m.flush_seq) FILTER (WHERE m.metric IN ('requests_received', 'requests_shed', 'database_dials',
             'database_dial_failures', 'relay_pauses', 'clients_dropped', 'database_capacity')) AS present,
           count(DISTINCT m.flush_seq) AS flushes
    FROM b JOIN metrics m ON m.run_id = b.run_id AND m.flush_seq IN (b.first_seq, b.last_seq) AND m.component = 'engine'
    GROUP BY b.run_id, b.arm
), hd AS (
    SELECT b.run_id, h.metric, h.bucket_lo, h.bucket_hi, sum(CASE WHEN h.flush_seq = b.last_seq THEN h.count ELSE -h.count END) AS n
    FROM b JOIN hist h ON h.run_id = b.run_id AND h.flush_seq IN (b.first_seq, b.last_seq)
    WHERE h.component = 'engine' AND h.metric IN ('statement_time', 'queue_wait') AND h.tenant = '' AND h.outcome = '' AND h.reason = '' AND h.mode = ''
    GROUP BY b.run_id, h.metric, h.bucket_lo, h.bucket_hi
), cum AS (
    SELECT run_id, metric, bucket_hi,
           sum(n) OVER (PARTITION BY run_id, metric ORDER BY bucket_lo ROWS UNBOUNDED PRECEDING) AS c,
           sum(n) OVER (PARTITION BY run_id, metric) AS total
    FROM hd WHERE n > 0
), p50 AS (
    SELECT run_id,
           min(bucket_hi) FILTER (WHERE metric = 'statement_time' AND 2 * c >= total) AS stmt,
           min(bucket_hi) FILTER (WHERE metric = 'queue_wait' AND 2 * c >= total) AS wait
    FROM cum GROUP BY run_id
), v AS (
    SELECT s.*, coalesce(p.stmt, 0) AS stmt, coalesce(p.wait, 0) AS wait, p.stmt IS NOT NULL AS has_stmt, p.wait IS NOT NULL AS has_wait
    FROM s LEFT JOIN p50 p USING (run_id)
), named AS (
    SELECT *, CASE
        WHEN requests < 50 THEN 'none'
        WHEN stalls > 0 THEN 'client'
        WHEN dial_failures > 0 OR dials > capacity THEN 'pool dialling'
        WHEN shed > 0 OR (wait >= 10000000 AND wait > stmt) THEN 'queue'
        WHEN stmt >= 10000000 THEN 'database'
        ELSE 'none' END AS culprit
    FROM v
), want AS (
    SELECT * FROM (VALUES ('gw-obs-delay', 'database'), ('gw-obs-control', 'none'), ('gw-obs-queue', 'queue')) w(arm, culprit)
)
SELECT n.run_id || ': ' || n.arm || ' named ' || n.culprit || ', want ' || coalesce(w.culprit, '(not an arm of this scenario)')
       || ' (requests ' || n.requests || ', shed ' || n.shed || ', dials ' || n.dials || ' of ' || n.capacity || ', dial failures ' || n.dial_failures
       || ', stalls ' || n.stalls || ', statement p50 ' || n.stmt || ' ns, queue wait p50 ' || n.wait || ' ns)'
FROM named n LEFT JOIN want w USING (arm)
WHERE w.culprit IS NULL OR n.culprit <> w.culprit
UNION ALL
SELECT v.run_id || ': ' || v.arm || ' lacks' || CASE WHEN v.present < 7 * v.flushes THEN ' an engine counter at its first or final flush' ELSE '' END
       || CASE WHEN NOT v.has_stmt THEN ' the statement_time histogram' ELSE '' END || CASE WHEN NOT v.has_wait THEN ' the queue_wait histogram' ELSE '' END
       || ', so its culprit cannot be read'
FROM v WHERE v.present < 7 * v.flushes OR (v.requests >= 50 AND (NOT v.has_stmt OR NOT v.has_wait))
UNION ALL
SELECT b.run_id || ': ' || b.arm || ' has no engine metrics at its first or final flush' FROM b WHERE b.run_id NOT IN (SELECT run_id FROM s)
UNION ALL
SELECT 'no run of arm ' || w.arm || ' in tierr-obs-acceptance'
FROM want w WHERE NOT EXISTS (SELECT 1 FROM b WHERE b.arm = w.arm))
UNION ALL
SELECT 'no run of tierr-obs-acceptance' WHERE NOT EXISTS (SELECT 1 FROM runs WHERE scenario = 'tierr-obs-acceptance');
