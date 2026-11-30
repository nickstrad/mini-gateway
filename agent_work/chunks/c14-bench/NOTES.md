# Chunk 14 — benchmarks and the trade-offs evidence: builder notes (Opus, 2026-11-29)

Branch `work/c14-bench`, worktree `/root/Software/mini-gateway-work/c14`, base `0dbbdcb` (chunk 13 landed). Brief:
`/root/briefs/zgateway-p2-c14-bench.md`. No reader-facing prose was written (PLAN 19.4): the evidence pack under
`evidence/` and this file are the hand-over to the prose seat.

## Simulator change requests

None. Nothing under `internal/sim` changed.

## Preconditions checked

`internal/obs/fleetsrc`, `test/e2e/c13_real.go`, `docs/fleet-guarantees.md` present (chunk 13 landed); the markers
`scripts/.not-built/{bench,soak,race-long}` present at the start (all three scripts built here, the markers deleted in the
commits that built them). Identifiers marked (c13) in the brief, re-checked on this base: `Gateway.Kill`, `Gateway.Signal`,
`Gateway.Exited` (`test/e2e/c13_real.go`), `TestSoakFleetSteadyStateLong` (`test/e2e/c13_fleet_test.go`), `TestScenarioFleet*`,
`TestTierRFleet*`, report section `fleet.sql` — all as the brief says. The tier R CA (`newTestCA`, `testCA.issue`) issues
ECDSA P-256 keys; the benchmark driver's own CA does the same.

## What was built

- **Load tool** (`internal/loadgen`, `internal/loadgen/live`, `cmd/loadgen`): four benchmark profiles (`fan-in`, `zipf`, `noisy`, `storm`), the integer Zipf table, per-tenant rates, the storm's closed loop (`live/storm.go`, `Tracker.StartCycle`/`DispatchCycle`, arm `closed-loop-rate-<N>` by default), per-tenant metrics beside the unchanged totals, `-scenario -arm -run-id -summary-json -read-from -zipf-exponent -noisy -sleep-from -storm-cycles -storm-period -dial-at-once -tenant-offset`, and calibration (`-calibrate file` with `-calib-start -calib-factor -calib-max -calib-steps -calib-step -calib-pause -calib-p99 -calib-retries -calib-condition`; deterministic step logic in `internal/loadgen/calibrate.go`, the runner and the file in `live/calibrate.go`: schema `mini-gateway-calibration/1`, `calibration_id` = `sha256:` of the JSON with the id left out, conditions, steps, capacity, `stopped_by`).
- **Process source** (`internal/shell/procsrc`): component `process` — goroutines, heap in use (runtime/metrics objects + unused heap), open fds and the soft limit (Linux `/proc/self/fd`, `getrlimit`; elsewhere 0 and `fd_supported` 0), each level with a peak (merge max); registered in every shell (`internal/shell/admin.go`); health rule `process` (degraded at 90% of the fd limit) in the binary and `gwarm`. No decision reads it.
- **Benchmark driver** (`test/bench/benchrun`) and **arm process** (`test/bench/gwarm`), **benchmark SQL** (`test/analysis/bench/sql/`), **scripts** `bench.sh`, `bench-archive.sh`, `soak.sh`, `race-long.sh`, changed `chaos.sh` and `tier-r.sh`, **tier R tests** `TestTierRObservabilityAcceptanceWhatIsSlowAndTimeToDegraded` and `TestTierROverloadTenTimesCapacityLevelsOff` with SQL `tierr-obs-acceptance/`, `tierr-obs-degraded/`, `tierr-overload/`.
- **Evidence pack** under `agent_work/chunks/c14-bench/evidence/`, the campaign archive under `campaign/`, the long runs under `long-runs/`.

## Orchestrator decisions as built

1. Profiles. `ProfileFanIn` (reads only), `ProfileZipf` (reads, key from an integer inverse-CDF table), `ProfileNoisy` (per-tenant rate and statement), `ProfileStorm` (closed loop) in `internal/loadgen/plan.go` and `shape.go`. `simple` and `errors` keep their digests, fingerprints and `-plan` output byte for byte (`TestSimpleAndErrorsDigestsAndFingerprintsAreUnchanged`, `TestThePlanOutputOfSimpleAndErrorsIsByteIdentical` against `cmd/loadgen/testdata/plan-*.golden` captured before the change). Statements: reads `SELECT v FROM <relation> WHERE k = 'kN'` (`-read-from`, default `kv`); sleeps `SELECT pg_sleep(S.SSSSSS) [FROM <-sleep-from>]`; pg_sleep is not shareable, so a sleep is never coalesced.
2. Histograms stay `obs.Histogram`: worst-case relative error under 0.79% (128 sub-buckets per octave), not HdrHistogram's 3 significant digits. Every percentile in the evidence pack is a bucket upper edge.
3. Manifest. `bench.csv` (`test/bench/benchrun/manifest.go`, 60+ columns) names both run directories per run (gateway `gw/<scenario>/<instance>/<nanos>`, load tool `lg/<campaign>/<bench>/<arm>/r<rep>` from `-run-id`), the plan fingerprint the driver computed, the resolved gateway settings, the departures from shipped defaults, the calibration id, the margins commit, the host-load samples and the driver's flags. No product configuration key was added.
4. The benchmark SQL is at `test/analysis/bench/sql/*.sql` (depth 3), so `csv-assert.sh` (depth 2) never sees it.
5. Benchmark database: the driver's own container `zgw-c14-bench-pg` on its bridge address; same settings as tier R (max_connections 200, shared_buffers 32MB, ssl on, SCRAM, pg_stat_statements). Fresh state per run (TRUNCATE + re-seed, pg_stat_statements_reset, pg_stat_reset, CHECKPOINT) and a fresh gateway process; warm-up excluded by `t_ns` in `lg_windows`.
6. The tier R headline tests stay as they are; the campaign measures beside them. The one change is decision "TestTierRFairNoisyNeighbour" (below).
7. Lock: `flock` on `/tmp/mini-gateway-bench.lock` (`BENCH_LOCK`), holder in `<lock>.holder`; `scripts/soak.sh` takes it through `bench.sh`.
8. Headline 3's two arms are separate processes of the same test-only command `test/bench/gwarm` (`-arm full` and `-arm fifo`; fifo zeroes `pc.Admission` and `pc.Limit` as chunk 10 does). The shipped binary is not the arm under test for b3.
9. Process source: `internal/shell/procsrc` (see "Process source").
10. `make chaos` runs every `^TestScenario` test at `CHAOS_SEEDS` (5).
11. Soak: `scripts/soak.sh` = `bench.sh` phase soak (one gateway for SOAK_MINUTES, the load tool at 250 permille of calibrated capacity, 4 of the 8 tenants per segment, the window moving every SOAK_SEGMENT) then `TestSoakFleetSteadyStateLong` and its SQL.
12. Pilot first: `BENCH_PHASE=pilot` runs each benchmark's baseline arm against its A/A copy (`test/analysis/bench/pilot-margins.csv`); its floors are in "Noise floor".
13. Verdict rule as specified, in `views.sql` `verdicts`; refinements: a `direction` column (`higher`, `lower`, `not-higher`); `not-higher` is the shape of a cost claim (TLS): |y - x| < M is "no difference", y above x by M is "against".
14. Validity rules in `views.sql` `checks` (rate, late, conservation both sides, configuration took effect, foreign CPU, restart, missing directories, plan fingerprint, conns, storm cycles, no reply, no window).
15. Acceptance test: see "Acceptance test".
16. Nothing of the campaign is in the gate: `benchrun` and `gwarm` refuse to run without `MG_BENCH=1`; their unit tests drive no process.
17. The three-instance set is carried (rows `fleet.*` of `carried.csv`).
18. TLS arms: client leg only (`client_tls` off against require, load tool `-tls off|require`), steady (b4) and storm (b4s). The certificate is ECDSA P-256 (the driver's own CA, like tier R's `newTestCA`). The database-leg pair was not measured (budget).

## Open points decided

1. Profile parameters (test/bench/benchrun/spec.go):
   - b1 fan-in: 500 connections over 4 tenants, kv point reads, 60 permille of calibrated capacity (open loop), 20 s with a 5 s warm-up, at most 64 connections dialled at once (`-dial-at-once 64`, because `limits.max_startup` 128 refuses a 500-connection burst), pool 16. Direct arm: the same load tool straight to the bridge address as tenant roles tenant0..7.
   - b2h hot key: 300 identical reads of a view over pg_sleep(0.2) sent at 2,000/s over 100 connections (a 150 ms burst), pool 16; queue interval 5 s target 1 s capacity 1024 tenant capacity 512, limit.threshold 2500ms (as chunk 11), so the off arm is not shed.
   - b2z Zipf: s = 1.100 over 200 keys, a view over pg_sleep(0.01), 100 connections, 120 permille of calibrated capacity, 15 s, 3 s warm-up, pool 16, shipped queue and limit defaults.
   - b3 noisy: tenant0 floods 800/s of pg_sleep(0.02), tenant1 sends 20/s of pg_sleep(0.01), both FROM bench_one; 64 connections (32 each); pool 8, so the flooder is at twice the pool's capacity (8 / 20 ms = 400/s, a model figure); shipped queue defaults (timeout rule, interval 100 ms, target 5 ms; control-law arm `queue.rule control-law`); 15 s, 3 s warm-up; windows of 3 s for the quiet tenant's p99 (60 samples a window).
   - b4 TLS steady: 32 connections over 4 tenants, kv point reads, 250 permille of calibrated capacity, 15 s, 3 s warm-up, pool 16.
   - b4s TLS storm: 100 connections reconnect together 6 times, one cycle every 1.5 s, one kv read each (closed loop), pool 16.
   - b5 overload: 64 connections, a view over pg_sleep(0.02), 10,000 permille (10x) of the calibrated capacity of that statement (calib-slow), 45 s, 5 s warm-up, then 15 s idle; coalesce off (the reads are shareable views); pool 16.
   - Why each still shows at this size: b1 needs only connection counts (500 > 197 slots); b2h's burst fits inside one 200 ms read; b2z at 12% of capacity keeps the off arm below the pool's 16 x 10 ms ceiling; b3's flooder at twice the pool's capacity keeps a standing queue; b5 at 10x sheds most requests.
2. Zipf table: `randdist.ZipfWeights` (k^-s scaled by 2^32, rounded) then `loadgen.NewZipfTable` builds cumulative uint64 weights; a draw is one SplitMix64 value modulo the total and a binary search. Integer precision: every weight >= 1 at 2^32 scale up to 2^20 keys (MaxZipfKeys); shares exact to 1e-9 against k^-s / sum (test).
3. Driver: Go, `test/bench/benchrun` (a main package that refuses without MG_BENCH=1) and `test/bench/gwarm`. It does not reuse `test/e2e`'s StartRealEnv/StartGateway: those publish the port on 127.0.0.1, build into a temp dir and fix the schema and the tenants' passwords; the driver has its own 200-line equivalents (pg.go, gateway.go) and uses `config.DeriveVerifier`, `mgctl.Login`, `loadgen` and `randdist` (the plan fingerprint it expects is computed with the load tool's own package).
4. Windows: the load tool flushes once a second; a window is `window_ns` of the margins file (1 s; 3 s for b3's quiet tenant) after the warm-up (5 s b1, 3 s b2z, b3, b4; 0 b2h, b4s; 5 s b5). A run's percentile is the median of its windows' percentiles; the worst window is shown. b4s (closed loop) uses the whole run's histogram.
5. Foreign CPU: busy = user + nice + system of /proc/stat (irq and softirq left out: our own traffic's softirq is not attributable to a process); own = driver + gateway + load tool (/proc/<pid>/stat, exit rusage) + the container's cgroup v2 usage_usec. Bounds: 500 mc averaged over a run, 1500 mc over any 10 s window; the pre-run gate waits for 10 s at or below 500 mc for up to 5 min.
6. Overload and soak tolerances (views.sql level_gauges): goroutines 32, heap 16 MiB + 25% of the middle point, fds 16, clients 8, database open 2, tenant queues / fair states / active tenants 4, coalescer table 64, no-share 8; points a third, two thirds and the end of the measured load (b5), and L/3, 2L/3, L less half a segment (soak); rule of chunk 13 (last step within tolerance; not growing at every step past it); goroutines after the load at most 2 x pool + 16 above the count before it. Planted leak: the SQL plant `leak` adds 40 goroutines per flush (bench_test.go); the tier R test plants a real in-process leak.
7. Acceptance reader, D and the degraded bound: see "Acceptance test".
8. Headline 3 arms: gwarm processes (decision 8); b3 uses shipped queue defaults, pool 8.
9. No three-instance benchmark arm and no database-leg TLS pair (budget).
10. Names: profiles fan-in, zipf, noisy, storm; flags -scenario -arm -run-id -summary-json -read-from -zipf-exponent -noisy -sleep-from -storm-cycles -storm-period -dial-at-once -tenant-offset -calibrate -calib-*; metrics loadgen cycles, tenant_intended, tenant_sent, tenant_could_not_send, tenant_completed, tenant_latency, tenant_latency_from_send; component process; files above.

## Claims, tests and evidence rows

| # | Claim | Test or SQL (file: name) | Condition | Evidence row |
| --- | --- | --- | --- | --- |
| 1 | Open loop: a send blocked by the server delays no intended send; the block shows in latency and not in latency_from_send, in every profile but storm | `internal/loadgen/shape_test.go`: `TestEveryOpenLoopProfileShowsABlockedSendInLatencyAndNotInLatencyFromSend` (with the `PlantLatencyFromSend` canary); kept 6a tests `TestAStalledServerShowsInLatencyFromIntendedSendNotInTheRate`, `TestPlantedClosedLoopHidesTheStallSoTheOpenLoopCheckCanFail` | sans-I/O tracker, 1 s send block | method (no number) |
| 2 | Samples = intended sends, per tenant and in total | `tracker_test.go`: `TestConservationHoldsOnEveryExitPathUnderRandomEvents` (now also checks the per-tenant lines); `shape_test.go`: `TestPerTenantCountsConserveAgainstTheTotalsInEveryProfile` (canary `PlantTenantSentDropped`), `TestNoisyTenantsGetTheirOwnLabelledRows`; SQL `01-validity.sql` reason `loadgen-conservation` | — | `campaign.*.invalid.loadgen-conservation` |
| 3 | Profiles are what they say | `shape_test.go`: `TestNoisyTenantRatesAreExactOverThePlan`, `TestTheZipfTableSharesAreExactAgainstTheDeclaredExponent` (planted exponent 1.000 declared 1.100 caught), `TestTheZipfPlanReportsItsShape`, `TestEveryNewProfileIsValidPureAndStable`, `TestShapeParametersChangeTheFingerprint`, `TestShapeValidationNamesItsFlag`, `TestTheStormIsClosedLoopAndMeasuresFromTheCycleStart`, `TestSimpleAndErrorsDigestsAndFingerprintsAreUnchanged`; `cmd/loadgen/bench_test.go`: `TestThePlanOutputOfSimpleAndErrorsIsByteIdentical`, `TestTheBenchmarkProfilesPlanFromTheirFlags`; `live/profiles_test.go`: `TestTheStormReconnectsEveryCycleAndIsLabelledClosedLoop`, `TestZipfAndNoisyRunLiveWithPerTenantCounts` | — | method |
| 4 | Calibration: the highest valid step; a fake's capacity found within one step; id = SHA-256 of the content | `calibrate_test.go`: `TestCalibrationFindsTheServersCapacityWithinOneStep`, `TestCalibrationStopsAtTheP99BoundAndTheCapacityIsTheHighestValidStep`, `TestAStepIsInvalidOnRateLateErrorsAndMissingReplies`; `live/profiles_test.go`: `TestCalibrationAgainstTheFakeStaysWithinItsCapacityAndWritesItsFile` (capacity between the start rate and the fake's; tampered capacity rejected); `cmd/loadgen/bench_test.go`: `TestCalibrateWritesAFileWhoseIDMatchesItsContent` | step validity: rate and late within 2%, non-ok at most 2%, p99 within the declared bound | `calib.*` rows |
| 5 | Histogram bound | `obs.Histogram` (0.79%, `ErrorBoundDenom`), unchanged; every percentile is a bucket upper edge | — | stated in every timed row's unit |
| 6 | Generator against proxy: sent = gateway requests_received minus stated exits | `11-generator-proxy.sql`; mutation `TestTheGeneratorAgainstProxyJoinCanFail` | valid gateway runs | gate row |
| 7 | A/A gives `no difference` on the recorded pair; the campaign publishes its floor per benchmark and metric | `test/analysis/bench/bench_test.go`: `TestAnAAPairGivesNoDifference`; `03-floor.sql`; pilot floor table `pilot/floor.csv` | interleaved runs, medians of windows | rows `<bench>.<metric>.aa_floor` |
| 8 | `inconclusive` on purpose: below the floor -> inconclusive, above the margin -> found | `TestADifferenceBelowTheFloorIsInconclusiveAndTheFloorCanaryMissesIt`, `TestAPlantedDifferenceAboveTheMarginIsFound` | — | verdict column |
| 9 | Validity: throttled, above the load bound, configuration not in effect, missing directory: rejected and counted | `TestAThrottledRunIsRejectedAndTheLateCanaryMissesIt`, `TestALoadBoundBreachIsRejected`, `TestAConfigurationThatDidNotTakeEffectIsRejected`, `TestAMissingArmTooFewValidRunsAndAMissingDirectoryFailClosed`; `01-validity.sql` | bounds in the margins file | rows `campaign.<bench>.invalid.<reason>` |
| 10 | Interleaving and repetition: each rep runs every arm once in consecutive positions, the order drawn from a recorded seed | `10-interleave.sql`, `TestBlocksOfOneArmAreCaughtByTheManifestCheck`; `test/bench/benchrun`: `TestTheOrderInterleavesEveryArmOncePerRep` | manifest `order_seed` | gate row |
| 11 | Declared before: the margins file's commit precedes the main campaign's first run | manifest `margins_commit` (f74c462) set by `bench.sh` only when the file is committed and unchanged; `00-inputs.sql` `margins-not-declared`; git history (`f74c462` before the campaign start 2026-11-29T19:11Z) | — | `margin` column |
| 12 | Headline 1 | `05-h1.sql`, `12-exact.sql` (direct must exceed the pool, the proxy must not) | b1 conditions | `h1.*` |
| 13 | Headline 2 | `06-h2.sql`, `12-exact.sql` (off reads once per request), `04-verdict.sql` (b2z) | b2h, b2z conditions | `h2.*` |
| 14 | Headline 3 | `04-verdict.sql` (b3 rows), `07-h3.sql` | b3 conditions, gwarm arms | `h3.*` |
| 15 | Shed attribution | `07-h3.sql` (`flooder_shed_share_ppm`) | b3 | `h3.<arm>.flooder_shed_share_ppm` |
| 16 | TLS | `08-tls.sql`, `04-verdict.sql` (b4, b4s) | client leg only, ECDSA P-256 | `tls.*` |
| 17 | Sustained overload | `09-overload.sql`; tier R `TestTierROverloadTenTimesCapacityLevelsOff` | b5 | `overload.*` |
| 18 | "What is slow?" | `TestTierRObservabilityAcceptanceWhatIsSlowAndTimeToDegraded`; `tierr-obs-acceptance/culprit.sql` | D = 25 ms | `obs.*` (carried from the tier R run) |
| 19 | Time to degraded | same test; `tierr-obs-degraded/health.sql` | docker stop of its own container | `obs.degraded.*` |
| 20 | Long-budget runs | `long-runs/` | — | — |
| 21 | One command each | "One command each" below | clean clone | — |
| 22 | Evidence completeness | `TestTheEvidenceExportHasEveryColumnFilled`; `evidence/EVIDENCE.md` | — | all |

## Campaign

### Pilot (noise floor first, decision 12)

`BENCH_PHASE=pilot BENCH_MARGINS=test/analysis/bench/pilot-margins.csv scripts/bench.sh`, 2026-11-29 18:35-19:10Z, 2,147 s:
each pilot benchmark's baseline arm against its A/A copy (b1 proxy, b2z strict, b3 full-timeout, b4 tls-off, b4s tls-off),
10 interleaved runs per arm, 100 runs, 4 invalid (foreign CPU 511-1,517 mc; the report exits 1 on purpose since those four arms
had 9 of 10 valid). Report, manifest and floor table: `pilot/`. Pilot runs are not main-campaign evidence.

| Benchmark | Metric | Baseline median | A/A median | Floor | Floor / baseline |
| --- | --- | --- | --- | --- | --- |
| b1 | p50 | 1.958 ms | 1.974 ms | 0.016 ms | 0.8% |
| b1 | p99 | 13.99 ms | 13.70 ms | 0.29 ms | 2.1% |
| b2z | p50 | 12.80 ms | 12.68 ms | 0.11 ms | 0.9% |
| b2z | p99 | 35.39 ms | 33.91 ms | 1.47 ms | 4.2% |
| b3 | quiet p99 | 37.49 ms | 41.03 ms | 3.54 ms | 9.4% |
| b4 | p50 | 1.208 ms | 1.393 ms | 0.184 ms | 15.3% |
| b4 | p99 | 24.97 ms | 26.02 ms | 1.05 ms | 4.2% |
| b4s | reconnect p50 | 166.2 ms | 171.4 ms | 5.2 ms | 3.2% |
| b4s | reconnect p99 | 228.6 ms | 228.6 ms | 0 | 0 |

The lease lab's 109% floor was a single-run p99 of lease wait; these are medians over 10 interleaved runs of each run's median
of 1 s windows, so they are an order of magnitude smaller. The per-run values themselves spread widely (b4 p50 1.13-4.28 ms).

### Margins (declared before the main campaign)

`test/analysis/bench/margins.csv`, committed `f74c462` (2026-11-29 19:10Z) before the main campaign's first run (19:11Z); every
manifest row records it. Margins are claim-driven; one was set from the pilot: b4 p50 35% (twice the 15.3% floor is 31%; the
draft had 20%, which the floor could not resolve). Minimum valid runs 10 per arm (12 run), b5 5. Load bounds 500 / 1,500 mc.

### Main campaign

`BENCH_REPS=12 RUN_DIR=/tmp/zgw-c14/main BENCH_ARCHIVE=... BENCH_EVIDENCE=... make bench` from a clean clone at `f74c462`,
2026-11-29 19:11-20:36Z (the 264 runs 19:13:23-20:32:41Z, 79 min; calibration before and after). 264 runs (b1 36, b2h 36, b2z 48, b3 60, b4 36, b4s 36, b5 12),
**1 invalid** (b2h strict rep 4: 44 sends late, achieved 1,706.6/s of 2,000/s), 263 valid; no run rejected on foreign CPU
(mean over runs 60 mc, the worst 10 s window of any run 336 mc, against 500 / 1,500); lock wait 6 ms; host load 2.2 at the start. Calibration: kv reads 4,651/s at the start and 4,651/s at the end; the 20 ms view 590/s and 590/s (drift 0%:
the steps are geometric, so both landed on the same step). Raw data 3.9 GB; reduced and committed as
`campaign/main.tar.gz`, **13 MB** (193 MB unpacked); flush volume per run: the load tool once a second plus the final flush
(about 20 per run), the gateway once a second (about 25-75), 15 MB raw per run on average.

The report step of that `make bench` did not finish: DuckDB over the raw 3.9 GB used the host's 7.9 GB and I stopped it (my own
PIDs) before it disturbed other work. bench.sh now always reduces the campaign first and caps DuckDB at 2 GB and two threads;
the committed report (`campaign/report.txt`) is `BENCH_REPORT` over the reduced archive, and the report over a second, full
reduction (every histogram row kept, 317 MB) is byte-identical except for the paths. `make bench` from a clean clone with
the fix is recorded under "One command each".

Every gate check passed on the main campaign: inputs, interleaving, generator against proxy, comparison arms, overload levels.

### Verdicts (one line per headline)

| Headline | Number | Verdict |
| --- | --- | --- |
| 1 | 500 clients: direct 196 connected, 304 refused (`53300`), 196 backends; through the proxy 500 connected, 0 refused, backends peak 5-10 (median 7) <= pool 16, on every one of 12 runs; clients / pool 31.25 (derived); goodput 279/s both | exact; goodput no difference |
| 2 (hot key) | 300 identical reads over 100 connections (three waves): off 300 reads (one per request, every run), relaxed 4, strict 6-8 (median 8) | exact (shape differs from chunk 11's one-burst; see EVIDENCE.md) |
| 2 (Zipf) | open loop 558/s: reads reaching Postgres off 100%, strict 89.5%, relaxed 78.1%; p50 off 11.99 ms, strict 12.76 ms, relaxed 11.91 ms; p99 31.1 / 34.1 / 28.6 ms | latency: no difference (all four comparisons); the claim that coalescing lowers latency is not shown at this load |
| 3 | quiet tenant p99 FIFO / full stack: 2.815 (timeout rule; 105.9 ms / 37.6 ms, floor 5.4 ms), 2.899 (control-law; 105.9 / 36.5 ms, floor 3.8 ms); quiet tenant 300 of 300 answered in every arm and run | in our favour (margin 2x) |
| Shed attribution | the flooder took 100% of refusals in every full-stack run (FIFO refuses none) | exact |
| TLS | per statement: p50 -0.03 ms (floor 0.12 ms), p99 -3.2 ms; per reconnect (closed loop, 100 connections): p50 +54.0 ms (+32%), p99 +98.6 ms (+45%); ECDSA P-256 | no difference (all four, against margins 35%, 50%, 50%, 100%) |
| Overload (b5) | 10 x 590/s over 512 connections for 45 s: every level gauge flat within tolerance at three points; goroutines after the load at most 32 above before; admission queued peak 256 of 256; engine requests_queued_peak 257 of 256 | levels no difference; engine gauge against (by one) |

### Narrowed claims (against or not shown; for the prose seat)

- Claim 13, latency under Zipf: "coalescing lowers latency" is narrowed to "at 12% of calibrated capacity open loop, coalescing (strict or relaxed) neither raises nor lowers the median or p99 latency by the declared margins"; the read savings are exact (10.5% strict, 21.9% relaxed). Chunk 11's larger savings and latency gains were closed loop at higher concurrency.
- Claim 13, hot key: in this campaign's shape (three waves over 100 connections) strict needs 6-8 reads and relaxed 4 for 300 requests; the "<= 2 strict, 1 relaxed" claim stays chunk 11's, for one burst of one request per client (re-measured 1 / 1 / 1,000 in this chunk's tier R run).
- Claim 17, "queue depth never exceeds its capacity": true of the admission queue (256 of 256; 32 of 32 in tier R); the engine's requests_queued_peak gauge passes it by one at an eviction. A product gauge finding for the orchestrator (above).
- Claim 16: client TLS costs no measurable time per statement on persistent connections at 25% of capacity (inside a 0.12 ms floor); a reconnect with TLS costs about a third more (54 ms on 168 ms) in a 100-connection storm, inside the declared 50% margin.

## Process source (decision 9)

`internal/shell/procsrc` (first built at `internal/obs/procsrc`; moved in `888a554` because no file under `internal/obs` may import `os` or `runtime`, which `TestAdv_10_AliasedEntropyAndClock` holds): `procsrc.go` (Reader guarded by a mutex; `New()`, `Snapshot()` a plain struct; `Metrics`, `Map`, `Source`, `HealthRules`), `fds.go` (counts `/proc/self/fd` in batches of 256 less its own handle; the soft limit from the "Max open files" row of `/proc/self/limits`; either file missing means unsupported, so no build tag is needed and the shell's channel lint sees every file). Component `process` (`obs.ComponentProcess`, appended last to `obs.Components()` so no rank moved), no labels: `goroutines`, `goroutines_peak` (merge max), `heap_inuse_bytes` (`/memory/classes/heap/objects:bytes` + `/memory/classes/heap/unused:bytes`), `heap_inuse_peak_bytes`, `open_fds`, `open_fds_peak`, `fd_limit`, `fd_supported`. Peaks are the highest value read at a publish (a spike between publishes is missed). Registered by `internal/shell/admin.go` `wireObs` after the configured sources, so every shell (the binary, `gwarm`, the in-process test gateways) publishes it. Health rule `process`: degraded when `open_fds >= fd_limit - fd_limit/10`; ok when unsupported or the limit is 0; added in `cmd/mini-gateway` (and `gwarm`), not the shell, because `internal/shell/tcp_test.go` pins the shell's two checks. No decision reads it. Catalog rows in `internal/obs/catalog`; `docs/csv-schema.md` regenerated. `internal/obs/simrun`'s registry test skips `process` (a real-process source would break the replay law); `cmd/mini-gateway/catalog_test.go` requires the binary to export it. Tests: `TestPeaksHoldTheHighestLevelRead`, `TestUnsupportedPlatformReportsZeroFDsAndTheFlag`, `TestMappingExportsEveryFieldAndEveryMetric`, `TestPeaksMergeByMaxAndLevelsBySum`, `TestGoroutineGaugeAndPeakMove` (64 parked goroutines; the peak stays after they exit), `TestFrozenGoroutineGaugePlantFailsTheMoveCheck` (canary `FreezeGoroutines`), `TestOpenFDsMoveWhenFilesOpen`, `TestHeapInuseMovesWithALiveAllocation`, `TestHealthDegradesAtNinetyPercentOfTheFDLimit`, `TestTheCatalogDeclaresTheProcessComponent`, `TestShellPublishesTheProcessSource` (`/stats`, `/metrics`, CSV), `TestTheBinaryCarriesTheProcessHealthRule`. Coverage row (PLAN 7.5 Process): goroutines, heap in use, open fds against the limit — built; build and config fingerprint were already in every flush's `run.csv`.

## Acceptance test (decision 15, claims 18 and 19)

`TestTierRObservabilityAcceptanceWhatIsSlowAndTimeToDegraded` (`test/e2e/c14_obs_test.go`, helpers `c14_relay.go`, `c14_culprit.go`, `c14_obs.go`), in G6.

- D = 25 ms added to every reply chunk by a TCP relay in test code between the gateway and Postgres: below `limit.threshold` (100 ms) and every timeout of PLAN 9.2. The adaptive limit moved slightly in the delay arm: one statement crossed the threshold, the limit went 8 -> 7 (`limit_lowest` 7, one latency decrease) in each run; no other arm moved it.
- The reader (`c14_culprit.go`) reads only `/stats`, two snapshots around a 4 s window, and applies in order: fewer than 50 requests -> none; any relay pause or dropped client -> client; a dial failure or more dials than the pool's capacity -> pool dialling; a shed, or a median queue wait of at least 10 ms that is above the median statement time -> queue; a median statement time of at least 10 ms -> database; otherwise none. `test/analysis/tierr-obs-acceptance/culprit.sql` applies the same rule between each run's first and final flush (G7).
- Results (two runs by the builder of this part, then the whole tier R run below): delay arm -> database (median statement 27.3-27.7 ms); control D = 0 -> none (0.83-0.91 ms; the test requires none, not just "not database"); overload arm (32 clients, 2 connections, pg_sleep(0.005), shipped queue defaults) -> queue (1,258-1,449 sheds). The canary reader that always answers database fails the control and the queue arm. The delay and control arms use tier R's relaxed queue (interval 5 s, target 1 s) so the warm-up dials behind the 25 ms relay are not shed: a departure.
- Time to degraded: the test starts its own container (`<prefix>-c14-down`, without `--rm`, since the shared tier R container is `--rm` and `docker stop` would delete it), stops it and starts it again. Bound derived from the code: the time `docker stop` took + `redial_delay` (100 ms) + one dial interval at 10 connects/s (100 ms) + the publish interval (200 ms in the tier R config), plus a 500 ms margin, asserted as a ratio. Measured: degraded 158-170 ms after the stop began while `docker stop` took 480-696 ms (measured / derived 0.14-0.19): Postgres closes its connections before `docker stop` returns. The 2 s connect deadline is the worst case if a dial went silent; this test asserts the refused-connection path. Health returns to ok after `docker start`, and statements succeed again. `docker pause` was not run as a second arm: paused connections fail only at the 30 s statement deadline, which does not fit G6.

## Short overload test (tier R)

`TestTierROverloadTenTimesCapacityLevelsOff` (`test/e2e/c14_overload_test.go`, `c14_level.go`): 4 pool connections x 20 ms pg_sleep = 200/s capacity; the load tool open loop at 2,000/s (10x) for 12 s over 64 TLS client connections; queue capacity 32 (a departure, so the overflow bound binds). The load tool sent 24,000 of 24,000, none late. Points 3.5, 7.5, 11.5 s; tolerances 32 goroutines, 16 MiB heap, 8 fds (chunk 13's method). Measured: goroutines 144/144/144, heap 7.9-9.9 MB, 79 fds; goroutines back to the baseline (12, tolerance 4) within 72-224 ms (waiting on the condition, 15 s deadline). The leak plant (an in-process gateway with +50 blocked goroutines, +2 MiB and +2 open files every 100 ms) fails all three level-off checks and the return to baseline; without the plant the in-process run passes. `test/analysis/tierr-overload/queue.sql` checks the queue peaks.

**Finding for the orchestrator (product, not fixed here):** at an overflow the engine's `requests_queued_peak` reaches capacity + 1 (33 of 32 in tier R, 257 of 256 in b5): `internal/proxy/lease.go` / `admission.go` count a push that evicts the oldest request before the evicted request is answered 53M01, and the peak records that instant inside the event. The admission queue's own `queued_peak` stays at capacity. The tier R test (`engineQueuedPushSlack = 1`) and `09-overload.sql` (`engine_queued_slack`) allow exactly +1 on the engine gauge and nothing on the admission gauge; set both to 0 if the gauge is fixed.

## Scripts

- `scripts/bench.sh` (marker deleted): see `agent_work/INDEX.md`. Test seams `BENCH_GO`, `BENCH_DOCKER`, `BENCH_RUNNER`, `BENCH_LOCK`, `BENCH_PLANT` (the SQL plant, only from tests). Script tests (`scripts/c14_bench_scripts_test.go`): `TestBenchUsageAndSetupErrorsExit2`, `TestTwoBenchInvocationsSerialiseOnTheLock` (the second waits, prints the holder, no overlap, the holder file is removed), `TestSoakUsageErrorsAndFailureDetails`.
- `scripts/bench-archive.sh`: the reduced archive (the report over it equals the report over the campaign; checked on the smoke campaign, and on the main campaign below).
- `scripts/soak.sh` (marker deleted): part 1 `bench.sh` phase soak, part 2 `TestSoakFleetSteadyStateLong` and its SQL.
- `scripts/race-long.sh` (marker deleted): `go test -race -count=$RACE_COUNT -timeout $RACE_TIMEOUT` (defaults 20, 60m) over `tools/lint-rules/race-packages.txt` in one go test; one line per package; failure details (deduplicated `--- FAIL` and error lines, at most 40; the end of the package's output when no test is named); `VERBOSE=1`; `RACE_REPORT=<tsv>`; `RACE_GO` seam. Tests `TestRaceLong*`.
- `scripts/chaos.sh` (decision 10): every `^TestScenario` over `./...` at `DST_SEEDS=$CHAOS_SEEDS` (5) with `RUN_DIR=<dir>/sweep`; line format unchanged (`S  <name> seeds <n> <verdict> <where>`); SQL per scenario run folder (a folder no line names gets a `<scenario> (SQL)` line); tier R as before. A skipped scenario is listed, not failed. It does not call `sweep.sh` (its digest has no lines for scenario tests without seed subtests, and a failed parent test appears there only as an "other failure"). Tests `TestChaos*`. Usage errors (bad `CHAOS_SEEDS`, `go` missing, an argument) exit 2.
- `scripts/tier-r.sh`: on failure, each failed test's `--- FAIL` lines with their error and `REPLAY:` lines, then the end of the log; success output unchanged; `TIER_R_GO` seam. Tests `TestScriptTierR*` (named so G6's `^TestTierR` does not pick them up).

## Changes to earlier chunks' tests

Each was shown failing before on a planted delay or load and passing after (scratch copies under `/tmp/zgw-c14/`, since deleted).

| Test | Change and reason | Before (planted) | After |
| --- | --- | --- | --- |
| `TestTierRSlowReader` (`test/e2e/tierr_test.go`) | `time.Sleep(3 * time.Second)` replaced by `awaitEngineCounter(t, g.Admin, "clients_dropped", 1, 30s)`, polling `/stats` every 20 ms (publish 200 ms) until the engine dropped the slow client; every other check unchanged (the other client served after the drop, high-water at most the cap and above 0, dropped == 1, pauses > 0). Reason: a wall-clock wait flaked under load | `timeouts.client_write` 1s -> 4s in a scratch copy: the old test failed `tierr_test.go:685: dropped 0 pauses 32` (the recorded load-40 failure was "dropped 0 pauses 34") | passes in 4.74 s with the same plant, 1.73 s unplanted |
| `TestFuzzPoolOpsCostIsBounded` (`internal/pool/pool_test.go`, `model_test.go`) | counts the model's work instead of timing it: `len(m.order)` per `live()` call plus `1 + len(acts)` per `absorb`; over the worst-case input and 300 seeded full-length random inputs (`rand.NewPCG(propertySeed, 5)`) at most 64 units per operation and at least 1 (a counter that never moves fails). Observed: worst case 949 units, the largest of the 300 1,764 (27.6 per operation), the largest of 20,000 other random inputs 2,160 (33.75): the bound is 1.9-2.3 times those. Not caught any more: a slower unit of work (the same trade CR-3 made). Its stale doc comment ("well below 5 ms") removed, for the prose seat | `time.Sleep(20 * time.Microsecond)` in `model.absorb`: the old test failed `pool_test.go:239: one execution took 56.17ms, want under 5ms` | passes with the sleep (16.5 s); a real cost plant (the `!progressed` break in `finish` disabled) fails it: "one execution did 4149 units of work for 64 operations, want at most 64 per operation" with a REPLAY line; passes under `-race` (0.30 s) |
| `cmd/loadgen` `TestTheSeedIsPrintedFirstAndAServedRunExitsZero` | `-late-after 250ms` -> `-late-after 2s`, a stated wider late threshold: the fake answers at once, so a shortfall here is the scheduler running a send more than 250 ms late under load; every check unchanged (exit 0, the seed first, no SHORTFALL, the exact line "intended 125 of 125 planned; sent 125; could not send 0; late 0", a status line) | each writer stalled 300 ms before its first send: the old test exited 3 (late 3, SHORTFALL) | passes with the same plant; a 2.2 s stall still fails it (late 12) |
| `mgctl` first-publish test = `TestTierRMgctlSeededModelAgainstTheRealBinary` (`test/e2e/c06a_tierr_test.go`) | none: already fixed by `a97cfec` (2026-11-27, chunk 11): `adminStats` polls while `/stats` answers 503 (`freshStatsDeadline` 15 s is only an upper bound) and `freshEngineCounter` waits for a newer snapshot. The STATE.md item (`0126bc3`, a day later) describes the same, already-fixed failure | scratch: the shell skips storing its first publish for 3 s; with the 503 wait removed (the pre-chunk-11 form) it fails `c06a_tierr_test.go:180: invalid character 'o' in literal null` | the current test passes with the plant (21.6 s) |
| `TestTierRFairNoisyNeighbour` (`test/e2e/c09_tierr_test.go`) | the single-sample assertion `r.p99() > 2*alone.p99()` removed; the exact counts stay in the gate on every run (quiet tenant > 99% success, the flooder > 95% of sheds, the shed row); the p99 is still logged. The 2x p99 claim is now b3's verdict under the full method (rows `h3.timeout.quiet_p99_ratio`, `h3.control-law.quiet_p99_ratio`). Its doc comment still mentions the ratio: for the prose seat | n/a (an assertion removed, not repaired) | n/a |
| `internal/loadgen` `TestSnapshotCountersMoveAndTheMappingExportsEveryMetric` | the tenant-labelled histograms are looked up with a tenant label and the storm-only `cycles` counter is skipped there (it moves in `TestTheStormIsClosedLoopAndMeasuresFromTheCycleStart`) | — | — |
| `internal/obs/simrun` `registry_test.go` | skips component `process` in "every catalog metric is emitted by a simulator baseline run": the source exists only in real processes; `cmd/mini-gateway/catalog_test.go` now requires the binary to export it | — | — |

## Mutation proofs (each check shown failing)

| Check | Mutation (recorded data or plant) | Failing result | Test |
| --- | --- | --- | --- |
| validity: rate and late (01) | one run's final `late` set to 10% of intended | reasons `rate` and `late` | `TestAThrottledRunIsRejectedAndTheLateCanaryMissesIt` |
| canary: validity ignoring late | `BENCH_PLANT=ignore-late` (SQL variable `plant`) | the throttled run passes; the arm's valid count changes | same |
| validity: foreign CPU (01) | manifest `foreign_avg_mc` 2600 against 2500; `foreign_max10_mc` 3100 against 3000 | `foreign-cpu` | `TestALoadBoundBreachIsRejected` |
| validity: configuration took effect (01) | manifest pool 99 (gateway says 16); `client_tls` require on a plain run; `plan_fingerprint` 0 | `gateway-config`, `tls`, `loadgen-fingerprint` | `TestAConfigurationThatDidNotTakeEffectIsRejected` |
| inputs: missing arm (00) | the manifest rows of `tls-require` deleted; a margins row naming `tls-missing` | `missing-arm`; the verdict `invalid` | `TestAMissingArmTooFewValidRunsAndAMissingDirectoryFailClosed` |
| inputs: too few valid runs (00) | `min_valid_runs` 99 | `too-few-valid` | same |
| inputs: missing run directory (00, 01) | one run directory deleted | `run-dir-missing`; `loadgen-run-missing`, `gateway-run-missing` | same |
| inputs: no rows for the metric (00) | a margins row for `no_such_metric` | `no-metric-rows` | same |
| verdict: A/A gives no difference (04) | candidate = the A/A arm, margin 3.0 | `no difference` | `TestAnAAPairGivesNoDifference` |
| verdict: a difference above the margin is found (04) | candidate latency buckets x4 | `against` (not-higher), `in our favour` (declared higher) | `TestAPlantedDifferenceAboveTheMarginIsFound` |
| verdict: below the floor is inconclusive (04) | A/A arm x1.5, candidate x1.1, margin 0.2 | `inconclusive` | `TestADifferenceBelowTheFloorIsInconclusiveAndTheFloorCanaryMissesIt` |
| canary: verdict ignoring the floor | `plant = ignore-floor` | not `inconclusive` | same |
| interleaving (10, 00) | positions rewritten into blocks of one arm | rows in 10; `not-interleaved` in 00 | `TestBlocksOfOneArmAreCaughtByTheManifestCheck` |
| canary: warm-up not excluded | warm-up 1.5 s declared, then `plant = no-warmup` | the per-arm medians change | `TestTheWarmUpIsExcludedAndItsCanaryChangesTheWindows` |
| comparison arms (12) | direct backends 16; proxy backends 17 (pool 16); the off arm's reads 2 | `direct-within-pool`, `proxy-above-pool`, `off-not-one-read-per-request` | `TestComparisonArmsMustFailWithTheMechanismRemoved` |
| generator against proxy (11) | the load tool's final `sent` + 5 | a row in 11 or the run invalid | `TestTheGeneratorAgainstProxyJoinCanFail` |
| overload levels (09) | `plant = leak` (+40 goroutines a flush) | `level` row for process.goroutines | `TestAPlantedLeakFailsTheOverloadLevels` |
| soak levels (14) | `plant = leak`; a segment's answers zeroed | `level`; `segment-answered-nothing` | `TestAPlantedLeakFailsTheSoakLevels` |
| Go benchmark text (13) | malformed lines | rejected by the parser | `TestTheGoBenchmarkTextParsesUnderTheTestingFormat` |
| evidence export (20) | — | every column filled, kinds and verdicts from the fixed lists | `TestTheEvidenceExportHasEveryColumnFilled` |
| report golden | — | `testdata/campaign.golden` | `TestTheRecordedCampaignPassesEveryCheckAndMatchesItsGolden` |
| load tool: latency from the send instead of the intended time | `TrackerConfig.Plant = PlantLatencyFromSend` | the blocked-send check fails | `TestEveryOpenLoopProfileShowsABlockedSendInLatencyAndNotInLatencyFromSend` |
| load tool: closed-loop schedule | `PlantSlowSchedule` (6a) | p99 hides the stall | `TestPlantedClosedLoopHidesTheStallSoTheOpenLoopCheckCanFail` |
| load tool: per-tenant conservation | `PlantTenantSentDropped` | `ErrConservation` | `TestPerTenantCountsConserveAgainstTheTotalsInEveryProfile` |
| Zipf shares | a table built with s = 1.000 declared 1.100 | share check fails | `TestTheZipfTableSharesAreExactAgainstTheDeclaredExponent` |
| calibration id | a capacity changed in the file | `ErrCalibrationFile` | `TestCalibrationAgainstTheFakeStaysWithinItsCapacityAndWritesItsFile` |
| process source: a gauge that never moves | `FreezeGoroutines` (export_test.go) | `goroutineGaugeMoves` fails ("goroutines 2 with 64 parked, 2 before") | `TestFrozenGoroutineGaugePlantFailsTheMoveCheck` |
| acceptance reader that always answers database | the canary reader | fails the control and the queue arm | `TestAcceptanceReader*` (test/e2e/c14_obs_test.go) |
| tier R acceptance SQL | 9 mutations (statement times /10, 100,000 slow statements in the control, sheds 0, +100 dials, relay pauses, < 50 requests, missing arm, unknown arm, no run) | each returns a row | scripts kept in the work log (`/tmp/zgw-c14/item-obs/`, deleted after) |
| tier R degraded SQL | 6 mutations (outage not shown, final flush still down, first flush down, no connect failure, no completion after, no run) | each returns a row | same |
| tier R overload SQL | 5 mutations (engine peak above capacity + slack, admission peak above capacity, no shed, queue never full, no run) | each returns a row | same |
| tier R overload level-off | in-process gateway with a planted leak (+50 goroutines, +2 MiB, +2 fds every 100 ms) | goroutines 1,026 -> 2,026 -> 3,026; return to baseline fails | `TestTierROverloadTenTimesCapacityLevelsOff` (leak subtest) |
| Go unit tests of the reader and level-off | 11 code mutations (floor 30 ms, sheds ignored, wait vs statement not compared, re-dials ignored, client rule removed, traffic floor removed, default database, totals instead of window, both level-off rules removed, bound +1 s) | each killed | `test/e2e/c14_obs_test.go` |
| scripts | race-long details removed; chaos pattern back to `(E2E|Pool)`; chaos no-seed lines removed; tier-r details removed | the matching script test fails | `scripts/c14_scripts_test.go` |
| bench.sh lock | two invocations | the second waits and names the holder; no overlap | `TestTwoBenchInvocationsSerialiseOnTheLock` |

## Stated limits

- One shared 4-vCPU VM (7 GB), generator, gateway and Postgres on the same host and competing for the same cores; no hardware performance counters. Every latency percentile carries the VM's noise; the A/A floor is measured per benchmark and metric and printed beside every timed number; an effect smaller than twice the floor cannot be claimed and comes out `inconclusive`.
- Percentiles are bucket upper edges of `obs.Histogram`: worst-case relative error under 0.79% (128 sub-buckets per octave), not 3 significant digits.
- Headline 3's arms are `test/bench/gwarm` processes (the same build, the same kind of process), not the shipped binary; the fifo arm is the engine with `pc.Admission` and `pc.Limit` zeroed.
- The storm (b4s) is closed loop by nature: the next cycle starts only after the last; its latency is from the cycle's actual start (connect, TLS, SCRAM, one statement). Its rate and late rules do not apply.
- Departures from shipped defaults, every one listed per run in the manifest's `departures` column and in each evidence row's conditions: `pool.connections` 16 (8 in b3; default 4), `obs.detail` true, `obs.csv` set; b2h: queue interval 5s, target 1s, capacity 1024, tenant capacity 512, `limit.threshold` 2500ms; b5: `coalesce.mode` off; b4/b4s tls-require arms: `client_tls.mode` require. Retry stays off (the shipped default) in every benchmark.
- The foreign-CPU measure leaves irq and softirq out (our own traffic's softirq cannot be attributed to a process), so foreign interrupt load is not seen.
- Calibration steps are 3 s long with a p99 bound (200 ms; 500 ms for the 20 ms statement); host noise moves the capacity between runs (drift in "Campaign").
- b3's flooder rate is a model figure (twice the pool's capacity, pool / statement time), not calibrated.
- What was not measured: the database-leg TLS pair (`backend_tls`), a three-instance benchmark arm (carried from chunk 13 instead), `docker pause` as a second arm of the time-to-degraded test.

## Long-budget runs (each once, detached, sequential; summaries in `long-runs/`)

| Run | Command | Budget | Time | Result |
| --- | --- | --- | --- | --- |
| tier R whole | `RUN_DIR=... scripts/tier-r.sh` then `csv-assert.sh` | — | 637 s | 69 passed, 0 failed; 37 tier R SQL files pass (`tier-r.md`) |
| L3 `-race` long | `RACE_COUNT=5 scripts/race-long.sh` | about 25 min | 483 s | **red**: 10 packages passed, 1 failed (this chunk's own live calibration test, a wall-clock flake under -race; fixed in `78cfdfb`; `L3-race.md`) |
| L2 timed fuzzing | `FUZZ_SECONDS=60 scripts/fuzz.sh` | about 30 min | 1,526 s | green: 24 targets, 1 seed sweep (`FuzzWorldSchedule` 77/s), no crasher (`L2-fuzz.md`, `.tsv`) |
| L1 sweep | `SWEEP_SEED_BASE=10001 scripts/sweep.sh -seeds 200` | about 45 min | 1,433 s | green: 10,577 seed runs, 0 failures (`L1-sweep.md`) |
| L1 CSV | `csv-assert.sh <sweep root>` | about 40 min | 4,045 s | 280 SQL files pass over 5,894 run directories; 20 "no run" rows for the tier R scenarios a sweep root lacks |
| L4 soak, first | `SOAK_MINUTES=20 scripts/soak.sh` | about 35 min | 1,736 s | **red**: the gateway's CSV hit its 1 GiB cap (flush volume); the tier S part passed (375 s); fixed in `b51d42d` (`L4-soak.md`) |
| L4 soak, after the fix | same, from a clean clone at `888a554` | about 35 min | 1,761 s | green: 20 of 20 segments valid, every level flat at three points, 32 tenant queues removed (churn); `TestSoakFleetSteadyStateLong` passed (379.6 s) and its SQL |

Failures found by the long runs, for the orchestrator: the L3 flake (this chunk's test, fixed), the L4 flush-volume overrun (this
chunk's soak configuration, fixed), and through `make test` the `internal/obs` import rule broken by this chunk's process source
(fixed by the move). No earlier chunk's test failed in any long run.

## One command each (claim 21)

All from fresh clones of `work/c14-bench` under `/tmp/zgw-c14/`.

| Command | Clone | Time | Result |
| --- | --- | --- | --- |
| `make test` | `78cfdfb` | 403 s | **red**: G3 `internal/sim` `TestAdv_10_AliasedEntropyAndClock` ("process/entropy import os in internal/obs/procsrc/fds_linux.go") — fixed in `888a554` |
| `make test` | `888a554` | 359 s | green (G0, G1; G3 unit -short 263 s, counted 6 s, race 60 s) |
| `make bench` (main campaign, `BENCH_REPS=12`) | `f74c462` | 105 min of runs | the campaign ran (264 runs, 1 invalid); its report step ran DuckDB over the raw 3.9 GB and was stopped (memory), see "Main campaign" |
| `make bench` (`BENCH_ONLY=b4 BENCH_REPS=11`) | `78cfdfb` | 1,229 s | **red on validity**: 2 of 33 runs invalid on foreign CPU (my own lint and test runs beside it), so tls-off-aa had 9 of the 10 valid runs declared; every other check ok |
| `make bench` (`BENCH_ONLY=b4 BENCH_REPS=11`) | `888a554` | 823 s | green: 33 runs, every check ok, `VERDICT: PASS`; b4 p50 and p99 no difference |
| `make chaos` | `78cfdfb` | 3,324 s | **red on its own SQL step**: 206 tier S lines passed and 0 failed, every tier R test passed, then 25 tier R run folders without any SQL files (`tierr-coalesce-*`, `tierr-fleet*`, `tierr-fair-noisy-alone`, ...: scenarios of chunks 11 and 13) were failed as "no such SQL file" by a loop unchanged since before this chunk. Fixed in `cb55672` (folders without SQL are skipped, as in the gate's G7) |
| `make chaos` | `cb55672` | 3,640 s (61 min; under 90 min, so `CHAOS_SEEDS` stays 5) | green: "chaos: all green" (206 tier S lines and 67 tier R lines passed, 0 failed) |

## Gate time and sizes

`scripts/gate.sh c14-bench` at `d2ec3bd` (clean tree, stage build), 2026-11-30 03:26-05:33Z, 7,600 s: **overall pass,
counts_for_landing true**. Per stage, against chunk 13's landing gate (`agent_work/chunks/c13-fleet-drain/gate/result.json`):

| Stage | c14 | c13 | Added | Limit for this chunk |
| --- | --- | --- | --- | --- |
| G0-G2 | 18 s | 16 s | +2 s | — |
| G3 unit | 749 s | 685 s | +64 s | G3 at most +3 min |
| G3 counted | 6 s | 1 s | +5 s | (counted in G3) |
| G3 race | 97 s | 96 s | +1 s | (counted in G3) |
| G4 sweep | 1,411 s | 1,417 s | -6 s | nothing added |
| G5 fuzz | 553 s | 541 s | +12 s (one deadline retry) | nothing added |
| G6 tier R | 496 s | 415 s | +81 s | at most +4 min |
| G7 csv | 4,225 s | 4,305 s | -80 s | at most +2 min |
| G8 gen-docs | 33 s | 34 s | -1 s | — |

`scripts/ci-fast.sh` (`make test`) took 359 s at `888a554` on a loaded host (load 4.5-6): above the five-minute target of the
fast set; the scripts package's stubbed script tests and `test/e2e` under `-short` are its longest packages. Recorded, not
changed.

Committed by this chunk: `agent_work/chunks/c14-bench/` 14 MB (the campaign archive 13 MB), `test/analysis/bench/testdata/`
640 KB (`campaign.tar.gz` 512 KB, `soak.tar.gz` 116 KB, the golden).

## Fleet row and steady-state row

- Fleet (PLAN 12.3 item 10): the load tool and the process source are per process and survive a fleet: each instance reports its
  own process gauges; the fleet merge sums the levels and takes the max of the `_peak` gauges (catalog merge `max`). The
  three-instance set is carried from chunk 13 (rows `fleet.*`).
- Steady state: what grows is per-run state in the load tool (per-tenant accumulators, bounded by `MaxTenants` 1,024; error
  classes by `MaxClasses` 32), the manifest and run directories (one per run, reps x arms); in the gateway nothing new. Removed
  by the run's end and the campaign's cleanup. Gauges: the process source's levels and peaks; the soak's three points.

## Index

Rows for `bench.sh`, `bench-archive.sh`, `soak.sh`, `race-long.sh`, `chaos.sh`, `tier-r.sh`, `test/bench/benchrun`,
`test/bench/gwarm`, `test/analysis/bench/` are in `agent_work/INDEX.md` ("Chunk 14").

## Shared files (outside this chunk's own new files)

`cmd/loadgen/main.go` (flags, usage, hooks into `shape.go`), `cmd/loadgen/main_test.go` (one literal: `-late-after 2s`),
`internal/loadgen/{plan.go,tracker.go,metrics.go}`, `internal/loadgen/tracker_test.go` (the mapping test looks up tenant-labelled
histograms with a tenant), `internal/loadgen/live/live.go`, `internal/loadgen/loadgentest/fake.go` (answers any `SELECT v FROM`
and `SELECT pg_sleep(`), `internal/randdist/randdist.go` (`ZipfWeights`), `internal/obs/metric.go` (`ComponentProcess`),
`internal/obs/catalog/catalog.go`, `internal/shell/admin.go` (registers the process source), `cmd/mini-gateway/main.go` (the
process health rule), `cmd/mini-gateway/catalog_test.go`, `internal/obs/simrun/registry_test.go`, `internal/pool/{pool_test.go,model_test.go}`,
`test/e2e/{tierr_test.go,c09_tierr_test.go,realtier.go}`, `scripts/{chaos.sh,tier-r.sh,c06a_report_scripts_test.go}`, `Makefile`
(the bench comment), `tools/lint-rules/{detlint-allow.txt,race-packages.txt}`, `docs/csv-schema.md` (regenerated),
`docs/knowledge/lease-experiment-method.md` (one pointer), `agent_work/INDEX.md`.

## Deviations

1. L1's command: `sweep.sh` sets `DST_SEED_BASE` from its own `SWEEP_SEED_BASE`, so the brief's `DST_SEED_BASE=<base>` would be ignored; the run used `SWEEP_SEED_BASE=10001` (past the gate's seeds 1-200).
2. The main campaign's own `make bench` did not complete its report (DuckDB over the raw campaign ran the host out of memory; stopped). The report and the evidence are `BENCH_REPORT` over the reduced archive; bench.sh now reduces before it reads; `make bench` from a clean clone is shown again with `BENCH_ONLY=b4 BENCH_REPS=11` ("One command each").
3. b2h's burst is three waves over 100 connections, not chunk 11's one burst of one request per client (see the narrowed claims).
4. One margin (b4 p50) was set from the pilot's floor (35% instead of the draft's 20%), before the main campaign.
5. The driver does not reuse `test/e2e`'s `StartRealEnv`/`StartGateway` (published port, fixed schema and tenant passwords); it uses its own small equivalents and the product packages.
6. The direct arm of headline 1 connects 196 (the sampler holds a slot).
7. Not measured: the database-leg TLS pair; a three-instance benchmark arm; `docker pause`.
8. The recorded test campaigns' margins use load bounds of 2,500 / 3,000 mc (`bench_test.go`): they were recorded under an earlier foreign-CPU formula; the load-bound tests exceed those bounds.
9. Calibration retries a failed step once (`-calib-retries 1`, a refinement of "stop at the first step that fails"): single host hiccups stopped it at a quarter of the capacity in the smoke runs.
10. The main campaign's `departures` column was computed against a defaults config that already had `obs.detail` true, so it omits `obs.detail=true`; every evidence row's conditions state it; the driver is fixed for later campaigns.
11. Benchmarks b1-b3 and b5 ran with client TLS off (the shipped default); chunk 7's and 10's tier R tests use TLS require.
12. Product Go is about 4,270 lines added (the brief expected about 2,400); everything is built, so no split request.
13. Subagents (Opus) built the wall-clock repairs, the scripts (race-long, chaos, tier-r), the process source and the acceptance and overload tier R tests in separate worktrees; their patches were applied and checked here.

## Commands

Tests (fast set first; PATH needs `/usr/local/go/bin`, DuckDB `~/.local/bin/duckdb`):

    go test -timeout 10m ./internal/loadgen/... ./cmd/loadgen/... ./internal/shell/procsrc/... ./test/bench/... ./scripts/...
    go test -timeout 10m ./test/analysis/bench/          # the benchmark SQL over the recorded campaigns (DuckDB; skipped with -short)
    MG_BENCH_UPDATE=1 go test -run TestTheRecordedCampaign ./test/analysis/bench/   # rewrite the golden after checking
    MG_TIER_R=1 go test -p 1 -count=1 -timeout 20m -run '^TestTierR(ObservabilityAcceptance|Overload)' -v ./test/e2e/
    RUN_DIR=/tmp/tr scripts/tier-r.sh && scripts/csv-assert.sh <sweep root> /tmp/tr

The campaign (needs Docker and DuckDB; takes the lock):

    BENCH_PHASE=pilot BENCH_MARGINS=test/analysis/bench/pilot-margins.csv scripts/bench.sh
    BENCH_REPS=12 RUN_DIR=/tmp/main BENCH_ARCHIVE=/tmp/main.tar.gz BENCH_EVIDENCE=/tmp/EVIDENCE.csv make bench

Every evidence number from the committed data alone:

    mkdir -p /tmp/ev && tar -C /tmp/ev -xzf agent_work/chunks/c14-bench/campaign/main.tar.gz
    BENCH_REPORT=/tmp/ev/main BENCH_EVIDENCE=/tmp/ev/EVIDENCE.csv scripts/bench.sh
    diff /tmp/ev/EVIDENCE.csv agent_work/chunks/c14-bench/evidence/EVIDENCE.csv

The long runs (one at a time, never beside the campaign or a gate):

    SWEEP_SEED_BASE=10001 RUN_DIR=/tmp/sweep scripts/sweep.sh -seeds 200 && scripts/csv-assert.sh /tmp/sweep
    FUZZ_SECONDS=60 FUZZ_REPORT=/tmp/fuzz.tsv scripts/fuzz.sh
    RACE_COUNT=5 RACE_REPORT=/tmp/race.tsv scripts/race-long.sh
    SOAK_MINUTES=20 RUN_DIR=/tmp/soak scripts/soak.sh
