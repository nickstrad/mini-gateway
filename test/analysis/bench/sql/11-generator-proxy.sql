-- requires: loadgen sent, completed{lost}, in_flight; engine requests_received
-- Generator against proxy, per valid gateway run through the manifest: the load tool's sent equals the gateway's requests received,
-- minus the requests lost with their connection or still in flight at the end. Zero rows is a pass.
SELECT v.bench, v.arm, v.rep, t.sent, g.received, coalesce(l.lost, 0) AS lost, t.in_flight, v.dir
FROM valid v JOIN lg_totals t USING (dir) JOIN gw_totals g USING (dir)
LEFT JOIN (SELECT dir, sum(value) AS lost FROM lg_final WHERE metric = 'completed' AND outcome = 'lost' AND tenant = '' GROUP BY dir) l USING (dir)
WHERE v.kind IN ('binary', 'gwarm') AND (g.received > t.sent OR t.sent - g.received > coalesce(l.lost, 0) + t.in_flight)
ORDER BY v.bench, v.arm, v.rep;
