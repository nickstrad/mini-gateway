# scripts/tier-r.sh, whole, then the tier R SQL

- Command: `RUN_DIR=/tmp/zgw-c14/tierr scripts/tier-r.sh && scripts/csv-assert.sh /tmp/zgw-c14/tierr`
- Commit: `71114bf`; start 2026-11-29T21:26:44Z, end 21:37:21Z, 637 s for both (`test/e2e` 295.9 s, `internal/pgwire` 122.9 s)
- Host load at start 1.84 / 2.28 / 5.23
- tier-r.sh: **69 passed, 0 failed, 0 skipped**, among them the repaired `TestTierRSlowReader` (1.40 s), the new
  `TestTierRObservabilityAcceptanceWhatIsSlowAndTimeToDegraded` (19.23 s) and `TestTierROverloadTenTimesCapacityLevelsOff`
  (42.70 s), `TestTierRFairNoisyNeighbour` (11.63 s), `TestTierRRunTargetsUpLoadDown` (21.29 s).
- csv-assert over that root alone: all 37 `tierr-*` SQL files pass, including `tierr-obs-acceptance/culprit.sql` (3 runs),
  `tierr-obs-degraded/health.sql` and `tierr-overload/queue.sql`. Its 123 other failures are "scenario ... has SQL files but no
  run" for the tier S scenarios, which have no run in a tier R root (the gate passes the sweep's root and tier R's together).
- Numbers carried into the evidence pack (rows `*.tierr14.*`, `obs.*`, `tierr.*` of `evidence/carried.csv`), from the log:
  - headline 1: 500 clients direct: 197 connected, 303 refused, 197 backends; through the proxy 500 connected, 0 refused, 16 backends (pool 16)
  - storm: backends peak 2 (pool 16), clients in startup peak 64 (cap 64), 0 refused, 500 ok
  - headline 3 (one attempt each): timeout 236.6 ms against 87.7 ms (2.7x); control-law 188.8 ms against 52.0 ms (3.6x); quiet ok 60 of 60
  - hot key: strict 1, relaxed 1, off 1,000 database reads for 1,000 clients
  - Zipf: off 3,000, strict 1,196 (39.9%), relaxed 1,073 (35.8%) reads of 3,000; p99 346 / 190 / 210 ms
  - fleet: storm backends at most 24 of 24; kill cut 0, crossed 10; rolling restart with drain cut 0, without drain cut 16
  - acceptance: delay -> database (statement p50 27.4 ms), control -> none (0.82 ms), queue arm -> queue (1,436 sheds);
    degraded 171 ms after `docker stop` began (stop took 526 ms; derived bound 926 ms, measured / derived 0.18)
  - overload: goroutines 144 / 144 / 144, heap 10.2 / 9.9 / 9.2 MB, fds 79 at 3.5 / 7.5 / 11.5 s; goroutines 12 -> 16 after
    the load within 209 ms; engine queued peak 33 of 32, admission 32 of 32; leak plant 1,026 -> 2,026 -> 3,026 fails
  - run targets: Prometheus's increase of completed requests equalled the load tool's count over 200 intended
