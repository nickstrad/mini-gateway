VERDICT: PASS

All four REVIEW-2 findings are real and repaired locally. The final implementation is
`f5a6971` on `work/c14-bench`. The required tests, adversarial package and G0–G2 pass.
The main report passes over 264 runs; the final input check returns zero problem rows.
The only recorded invalidity reasons remain `late,1` and `rate,1`.

The final EVIDENCE.csv is byte-identical to the committed 156-line file (`cmp` exit 0),
SHA-256 `555e91b92609d92bcff75fe21724de518706e922ff44b8f64872b8e8ee623172`.
No campaign, soak, sweep, tier R whole or full landing gate was run. No recorded data,
settled attack, narrowed claim, product queue fix, PLAN.md or STATE.md was changed.

## Rulings and independent reproductions

1. **MAJOR — missing histograms: real; violates decision (a).** On the original
   `08bd13b` code, deleting all histogram rows for `b4/tls-require` left the input and
   validity checks without the required violation. Independently ran the original
   scripts and SQL in scratch over the main archive's 36 b4 runs, with that arm's
   histogram files reduced to headers: both timed verdicts printed `invalid`, yet the
   script printed `VERDICT: PASS ... 36 runs` and exited 0. The repaired end-to-end
   regression first proves the unmodified subset passes, then requires the same
   mutation to produce `invalid-verdict`, `VERDICT: FAIL` and nonzero exit.
   Required histogram/measurement checks now invalidate missing evidence per run;
   missing per-arm measured sample counts are problem rows. `bench.sh` rejects invalid
   verdicts and stops before tables/export on input or provenance failure.

2. **MAJOR — external margins: real; breaks the predeclared-margins claim.** Copied
   margins outside the repo, changed `0.35` to `0.99`, and tested both the declared
   `f74c4623a21092045fd9bcb3070234d9cac70f4a` and the reviewer's real wrong commit
   `0dbbdcb7e4a448de79067157ff27cc50dddb8050`. The original provenance script accepted
   both (exit 0); the retained regression failed before repair. External files are now
   compared to the canonical margins blob at the recorded commit. An unchanged external
   copy still passes. Every main-phase row must also have a positive numeric start
   time: `min()` can no longer hide one missing timestamp.

3. **MAJOR — TLS-off, tenant clamps, adaptive limits: all real; violate decision (a).**
   Reproduced each review mutation against the fixture before repair: deleting
   `wire.client_tls_completed` on TLS-off runs; setting `client_tls='prefer'`; deleting
   the four tenant clamp counters; deleting admission `limit_lowest`, `limit_ceiling`,
   `limit_decreases`, `limit_time_at_floor`. The new assertions all failed on the old
   code. A declared required-metrics relation now anti-joins final observations by
   scope/component/metric/tenant/outcome, requiring non-NULL values. Each observed
   tenant requires all four clamps and four named completion outcomes; a separate count
   check prevents a wholly deleted tenant from disappearing from the requirement set.
   Adaptive metrics are required for non-direct, non-FIFO runs. Unknown TLS modes fail
   the manifest domain check. Missing evidence cannot become “limit did not move.”

4. **MINOR — all three real.** Non-boolean/blank/NULL `closed_loop` is rejected instead
   of becoming false. The historical +1 queue allowance now binds campaign name, first
   run timestamp and the margins commit together; independent timestamp and commit
   mutations lose the allowance. The two starts are `1795979603286828713` (main) and
   `1795975732435769929` (fixture), both at the declared margins commit above. Finally,
   deleting process.goroutines observations and executing the old overload query gives
   three NULL `goroutines-after-load` details; the repaired regression requires explicit
   `missing` text for unavailable before/after/pool values.

## Changes and retained regressions

| Commit | Change |
| --- | --- |
| `391b8d5` | Record the initial FAIL ruling and failing review regressions. |
| `0dde509` | Declare required inputs, validate domains, close provenance and export gaps. |
| `42b168d` | Share report intermediates, reject input failures before export, preserve diagnostics. |
| `a82b652` | Keep missing gauge/database diagnostics visible when runs are excluded. |
| `f5a6971` | Respect rotating tenant names and the reducer's intentionally histogram-free soak format; require the declared tenant count. |

Retained tests: `TestArbitrationMissingInputs`, `TestArbitrationInputDomains`,
`TestArbitrationReportRejectsAnEmptyHistogramArm`,
`TestArbitrationEvidenceRejectsAMissingCalibration`, `TestArbitrationExternalMargins`,
`TestArbitrationExternalDeclaredMarginsPass`, plus the missing-start case in the existing
provenance test. Existing golden, overload, exact-value, soak and evidence tests pass.

Intermediate attempts exposed DuckDB query expansion crashes/OOM. `problems` now shares
invalid, valid and measured relations; the evidence query shares validity and statistics.
No memory cap was raised. A full intermediate test run caught the two incorrect soak
assumptions: the reducer explicitly removes soak histograms (`bench-archive.sh:32`),
and tenant names rotate. The correction follows that format, while retaining all soak
level/churn requirements and per-tenant counter requirements. The archives stayed intact.

## Input audit

For every SQL file, traced its consumed inputs through the views to a validity/input
problem, a dedicated gate, or an export SQL error. Report tables are not themselves
gates; their required measurements are guarded before `bench.sh` renders them. The
anti-join declarations and existing configuration/level/exact-value checks are the
structural coverage; tests exercise representative deletions, emptiness, NULLs and
unknown domains, including a whole tenant removed from only one otherwise valid run.

| Consumers | Inputs inspected | Holder |
| --- | --- | --- |
| All files / `r`, `manifest_gaps`, `checks`, `interleave` | bench.csv; campaign, phase, bench, arm, dir, rep, pos, order_seed; run directories/IDs; profile, closed_loop, kind; rate, conns, tenants, duration/warmup/after/late interval; fingerprint; gateway pool/queue/coalescer/TLS/limit/retry settings; foreign-CPU summaries; exits, starts, flags, key type, pg_settings | Missing CSV/column or malformed cast fails SQL; manifest gaps/domain rules; first-flush configuration comparison; fingerprint, conservation, restart, TLS and interleave rules. Boolean closed_loop rejects NULL/blank/non-boolean; baseline checked separately. |
| 00–04, 08, 20 / margins, bounds, floor, verdicts | margins.csv benchmark/metric/arms/direction/ratio/minimum runs/window/CPU bounds | Declared domains and positive bounds; no margins, duplicate margins, missing arm, invalid verdict problem rows; git provenance gate. |
| 01, 02, 05–07, 11–14, 20 / loadgen totals, tenants, windows, goodput | intended/sent/late/could_not_send/queued/in_flight, four completed outcomes, planned/target_rate/connect_failures, open-loop conns_open, closed-loop cycles, four global clamps; tenant_intended/sent/could_not_send, four tenant outcomes and four tenant clamps for each observed tenant, independently checked against the declared tenant count | `required_metrics` / `required_metric_gaps`; NULL/value/label checks; existing conservation/rate/late/window checks. |
| 01–04, 07–08, 13, 20 / hist_rows, window_hist, window_q, whole_q, run_values | latency; closed-loop latency_from_send; noisy tenant1 tenant_latency; flush/time, bucket endpoints/count | Raw shape and required histogram checks; every declared timed margins metric must yield a per-run value; invalid verdict gives a problem row. Open-loop latency_from_send and all soak histograms are deliberately omitted by the reducer; their absent, unconsumed values are not requirements. |
| 01, 05–07, 09, 11–12, 20 / gw_totals, config, tls_seen | Nine engine request counters; clients_accepted, database_open_peak; pool peak; wire.client_tls_completed; adaptive limit_lowest/ceiling/decreases/time_at_floor outside direct/fifo; first-flush database_capacity, admission rule/limit_threshold, coalescer mode/join_mode | Named required metrics plus existing first-flush configuration/TLS/conservation checks. Unknown required label acts as missing; missing TLS-off counter no longer becomes zero. |
| 09, 14, 20 / level_* | process goroutines/heap_inuse_bytes/open_fds; engine clients_connected/database_open; admission tenants/fair_states/active_tenants; coalescer table_size/no_share; overload engine requests_queued_peak/queue_capacity and admission queued_peak/capacity; soak tenants_removed | Cross-product level expectations, missing-point gate, required queue/churn counters, after-load check with non-NULL detail. Historic queue exception requires campaign, first start, margins commit together. |
| 05–07, 12, 20 / dbv, exact_values, required_exact | db.csv backends_peak/max_connections/calls_bench_hot/calls_bench_kv, per applicable benchmark; derived connected/refused/goodput/quiet/shed/read counts | `required_db`, existing exact-value and comparison-arm gates. |
| views / runfiles, cpu | run.csv presence and fingerprint; metrics.csv and histograms.csv presence; cpu.csv observations | Missing global glob/schema is SQL failure; per-run directory/metrics/histogram requirements; CPU observation presence. Non-consumed metadata (build, seed, scenario, schema_version) is not newly authenticated; settled claim 21 remains unchanged. |
| 20 only | calibration JSON start/end pairs for calib and calib-slow; capacity/id/stop reason/step count; carried.csv 16 output fields | Missing pair, malformed calibration schema/category/value, duplicate pair, empty/incomplete carried table or invalid/duplicate carried category/id fails export SQL, propagated by bench.sh. These are evidence-export inputs, not requirements on a report that does not request the export. |


Optional inputs remain optional where inapplicable: gateway fields on direct runs;
edit/aa_of; capacity/calibration_id for a declared uncalibrated rate; departures;
load/steal/lock metadata unused by a numerical gate. Free-form annotations are not
invented enums. Missing required CSV columns or malformed typed input fails SQL and
therefore the script. pg.csv appears in an old comment but no benchmark SQL reads it.
Raw metadata authenticity, calibration JSON identity and carried historical claims are
not newly authenticated here; claim 21 and the four settled attacks are unchanged.
This is not a claim of exhaustively fuzzing CSV syntax or all possible numeric corruption.

## Validation

All final required validation ran on committed code `f5a6971`, with logs written to the
requested scratch directory and summarized here before cleanup. `-json` only changes
Go test logging; GOMAXPROCS limited concurrency. The gate's internal unqualified `go test`
was given `-timeout 30m` by a scratch wrapper; no gate script was edited.

| Command / check | Result |
| --- | --- |
| `go build ./... && go vet ./...` | PASS, exit 0. |
| `GOMAXPROCS=2 go test -json -count=1 -timeout 30m ./test/analysis/bench/... ./scripts/... ./internal/loadgen/...` | PASS, all four packages; benchmark package 472.438 s; zero failures. |
| `GOMAXPROCS=1 go test -json -count=1 -timeout 30m ./agent_work/adversarial/c14-bench/...` | PASS, 59 passed / 7 settled skips / 0 failed. |
| `BENCH_REPORT=<unpacked main> scripts/bench.sh` on final committed code | PASS, exit 0, 264 runs. |
| Final `problems` and `invalid` query over the main archive | Zero problems; only late=1 and rate=1, as recorded. |
| Regenerate `20-evidence.sql`, then `cmp` with committed EVIDENCE.csv | PASS, exit 0, byte-identical, 156 lines. |
| `GATE_ONLY=G0,G1,G2 scripts/gate.sh c14-bench` | PASS, exit 0; partial gate, `counts_for_landing=false`, as requested. |
| Original-code damaged b4 report | Reproduces the defect: two invalid verdicts, overall PASS, exit 0. |
| Golden report and individual missing-input gate regressions | PASS, without updating the golden or archives. |

Adversarial results by test name (settled skips unchanged):

| Test | Result |
| --- | --- |
| `TestAdv_10_DuplicatePosition` | PASS |
| `TestAdv_10_MissingRepInterior` | PASS |
| `TestAdv_10_UnknownOrderSeed` | PASS |
| `TestAdv_11_MixedMarginsCommits` | PASS |
| `TestAdv_11_RecordedCommitPrecedesRun` | PASS |
| `TestAdv_11_UnknownMarginsCommit` | PASS |
| `TestAdv_12_DirectRefusesNobody` | PASS |
| `TestAdv_12_MissingBackendMeasurement` | PASS |
| `TestAdv_12_ProxyOneAbovePool` | PASS |
| `TestAdv_13_MissingHotReadMeasurement` | PASS |
| `TestAdv_13_OffExtraRead` | PASS |
| `TestAdv_13_ZipfReadShareBound` | PASS |
| `TestAdv_14_MissingQuietSuccesses` | SKIP |
| `TestAdv_14_QuietArmTooFewSamples` | PASS |
| `TestAdv_14_QuietRatioReversal` | PASS |
| `TestAdv_15_NoFlooderRefusalMetric` | SKIP |
| `TestAdv_15_QuietRefusalsReduceFlooderShare` | PASS |
| `TestAdv_15_TenantRefusalsExceedTotal` | PASS |
| `TestAdv_16_MixedCertificateTypes` | SKIP |
| `TestAdv_16_NegativeCostDirection` | PASS |
| `TestAdv_16_TLSHandshakeShortByOne` | PASS |
| `TestAdv_17_AdmissionPeakOneOverCapacity` | PASS |
| `TestAdv_17_MissingAllQueueGauges` | PASS |
| `TestAdv_17_MissingProcessGauges` | PASS |
| `TestAdv_18_MissingControlHistogram` | PASS |
| `TestAdv_18_MissingDelayHistogram` | PASS |
| `TestAdv_18_ThreeDistinctCulprits` | SKIP |
| `TestAdv_19_DayLongOutageNotRejected` | PASS |
| `TestAdv_19_EmptyRunStillPresent` | PASS |
| `TestAdv_19_RecoveryWithoutCompletedWork` | PASS |
| `TestAdv_1_LateTickUsesOriginalArrival` | PASS |
| `TestAdv_1_OfflineTenantDoesNotShiftOtherTenant` | PASS |
| `TestAdv_1_SaturatedRingKeepsSchedule` | PASS |
| `TestAdv_20_FuzzAndSoakBudgets` | PASS |
| `TestAdv_20_RaceFailureNotSilentlyErased` | PASS |
| `TestAdv_20_SweepBudgetAndFailureDisclosure` | PASS |
| `TestAdv_21_ChaosRecordedExit` | PASS |
| `TestAdv_21_FullCleanBenchmarkCompleted` | SKIP |
| `TestAdv_21_TestRecordedExit` | PASS |
| `TestAdv_22_AdverseVerdictsIndexed` | PASS |
| `TestAdv_22_AllHeadlineFamiliesPresent` | PASS |
| `TestAdv_22_UniqueIDsAndClaimNumbers` | PASS |
| `TestAdv_2_CloseReopenWraparound` | PASS |
| `TestAdv_2_SeededErrorAndDisconnectInterleavings` | PASS |
| `TestAdv_2_StopWithMixedQueuedAndInflight` | PASS |
| `TestAdv_3_NoiseFractionalSecondPrefix` | PASS |
| `TestAdv_3_ZipfCumulativeOverflow` | PASS |
| `TestAdv_3_ZipfFingerprintCollision` | PASS |
| `TestAdv_4_IDUnknownContentTamper` | PASS |
| `TestAdv_4_RetryBudgetStopsBeforeHigherStep` | PASS |
| `TestAdv_4_ZeroRepliesCannotCalibrate` | PASS |
| `TestAdv_5_OctaveBoundaryQuantiles` | PASS |
| `TestAdv_5_OverSixtySecondSamples` | SKIP |
| `TestAdv_5_SubMicrosecondSamples` | SKIP |
| `TestAdv_6_MissingReceivedCounter` | PASS |
| `TestAdv_6_MissingSentCounter` | PASS |
| `TestAdv_6_OneExtraGatewayRequest` | PASS |
| `TestAdv_7_EveryTimedMetricHasPublishedFloor` | PASS |
| `TestAdv_7_FloorTranslationInvariant` | PASS |
| `TestAdv_7_IdenticalPairNonzeroScale` | PASS |
| `TestAdv_8_AboveFloorAgainstDirection` | PASS |
| `TestAdv_8_EqualityAtTwiceFloor` | PASS |
| `TestAdv_8_ExactMarginCountsAsFound` | PASS |
| `TestAdv_9_MissingRateMetric` | PASS |
| `TestAdv_9_NoLoadgenMetricRows` | PASS |
| `TestAdv_9_NullForeignWindow` | PASS |

Cleanup: adversarial tracked files checked/restored as instructed; generated untracked
gate output removed; scratch removed after recording results. No push, merge or rebase.
This audit and the required-input declarations preserve the durable findings within the
brief's scope; no additional reusable work script was needed.

Environment note: the required initial kb search could not run at the local, global or
explicit knowledge root (no kb.toml). No search ID was allocated, so feedback could not
be recorded; no corpus files were opened.
