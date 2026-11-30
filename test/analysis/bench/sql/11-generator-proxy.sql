-- requires: loadgen sent, completed{lost}, in_flight; engine requests_received
-- Generator against proxy, per gateway run through the manifest: the load tool's sent equals the gateway's requests received,
-- minus the requests lost with their connection or still in flight at the end (valid runs). Fail closed: a gateway run of any
-- validity without sent, in_flight, completed{lost} or requests_received is a row, a run of an unknown kind is a row, a campaign
-- with gateway runs and none valid is a row, and an empty manifest is a row. Zero rows is a pass.
SELECT problem, bench, arm, rep, sent, received, lost, in_flight, dir FROM (
  SELECT CASE WHEN t.sent IS NULL OR t.in_flight IS NULL OR t.lost IS NULL OR g.received IS NULL THEN 'missing-input' ELSE 'unexplained-difference' END
         AS problem, v.bench, v.arm, v.rep, t.sent, g.received, t.lost, t.in_flight, v.dir
  FROM r v LEFT JOIN lg_totals t USING (dir) LEFT JOIN gw_totals g USING (dir)
  WHERE v.kind IN ('binary', 'gwarm') AND (t.sent IS NULL OR t.in_flight IS NULL OR t.lost IS NULL OR g.received IS NULL
    OR (v.dir IN (SELECT dir FROM valid) AND (g.received > t.sent OR t.sent - g.received > t.lost + t.in_flight)))
  UNION ALL
  SELECT 'unknown-kind', v.bench, v.arm, v.rep, NULL, NULL, NULL, NULL, v.dir FROM r v
  WHERE coalesce(v.kind, '') NOT IN ('binary', 'gwarm', 'direct', 'binary-shared')
  UNION ALL
  SELECT 'no-valid-gateway-run', '', '', -1, NULL, NULL, NULL, NULL, '' WHERE EXISTS (SELECT 1 FROM r WHERE kind IN ('binary', 'gwarm'))
    AND NOT EXISTS (SELECT 1 FROM valid WHERE kind IN ('binary', 'gwarm'))
  UNION ALL
  SELECT 'empty-manifest', '', '', -1, NULL, NULL, NULL, NULL, '' WHERE NOT EXISTS (SELECT 1 FROM r)
) ORDER BY problem, bench, arm, rep;
