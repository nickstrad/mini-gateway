HELD: 41  BROKEN: 25

# c14 adversarial results

Base: `29de5cfa4b0efb808ef6827d12d4d5e788cb27a6`; branch `work/c14-adv`. Harness commit: `2bc4363`. Seed: **140031** for every attack (synthetic SQL inputs are fixed).

The 66 named attacks cover all 22 claims, three each. The recorded suite took **71.429 seconds**, exit 1 as intended. No skips, SQL setup errors, or pre-existing target-check failures. `run.jsonl` records the observed outcomes. No product file was changed.

BROKEN means the named attack failed its claim-derived expectation. Many findings concern fail-closed validation of hostile or incomplete evidence, not counterexamples to the physical performance of the gateway. Known documented narrowings and evidence gaps are identified explicitly below. Held means only that this particular attack did not break its target.

| Claim | Attack | Result |
| --- | --- | --- |
| 1 | `TestAdv_1_LateTickUsesOriginalArrival` | held |
| 1 | `TestAdv_1_OfflineTenantDoesNotShiftOtherTenant` | held |
| 1 | `TestAdv_1_SaturatedRingKeepsSchedule` | held |
| 2 | `TestAdv_2_CloseReopenWraparound` | held |
| 2 | `TestAdv_2_SeededErrorAndDisconnectInterleavings` | held |
| 2 | `TestAdv_2_StopWithMixedQueuedAndInflight` | held |
| 3 | `TestAdv_3_NoiseFractionalSecondPrefix` | held |
| 3 | `TestAdv_3_ZipfCumulativeOverflow` | BROKEN |
| 3 | `TestAdv_3_ZipfFingerprintCollision` | BROKEN |
| 4 | `TestAdv_4_IDUnknownContentTamper` | BROKEN |
| 4 | `TestAdv_4_RetryBudgetStopsBeforeHigherStep` | held |
| 4 | `TestAdv_4_ZeroRepliesCannotCalibrate` | held |
| 5 | `TestAdv_5_OctaveBoundaryQuantiles` | held |
| 5 | `TestAdv_5_OverSixtySecondSamples` | BROKEN |
| 5 | `TestAdv_5_SubMicrosecondSamples` | BROKEN |
| 6 | `TestAdv_6_MissingReceivedCounter` | BROKEN |
| 6 | `TestAdv_6_MissingSentCounter` | BROKEN |
| 6 | `TestAdv_6_OneExtraGatewayRequest` | held |
| 7 | `TestAdv_7_EveryTimedMetricHasPublishedFloor` | held |
| 7 | `TestAdv_7_FloorTranslationInvariant` | held |
| 7 | `TestAdv_7_IdenticalPairNonzeroScale` | held |
| 8 | `TestAdv_8_AboveFloorAgainstDirection` | held |
| 8 | `TestAdv_8_EqualityAtTwiceFloor` | held |
| 8 | `TestAdv_8_ExactMarginCountsAsFound` | held |
| 9 | `TestAdv_9_MissingRateMetric` | BROKEN |
| 9 | `TestAdv_9_NoLoadgenMetricRows` | BROKEN |
| 9 | `TestAdv_9_NullForeignWindow` | BROKEN |
| 10 | `TestAdv_10_DuplicatePosition` | held |
| 10 | `TestAdv_10_MissingRepInterior` | held |
| 10 | `TestAdv_10_UnknownOrderSeed` | BROKEN |
| 11 | `TestAdv_11_MixedMarginsCommits` | BROKEN |
| 11 | `TestAdv_11_RecordedCommitPrecedesRun` | held |
| 11 | `TestAdv_11_UnknownMarginsCommit` | BROKEN |
| 12 | `TestAdv_12_DirectRefusesNobody` | BROKEN |
| 12 | `TestAdv_12_MissingBackendMeasurement` | BROKEN |
| 12 | `TestAdv_12_ProxyOneAbovePool` | held |
| 13 | `TestAdv_13_MissingHotReadMeasurement` | BROKEN |
| 13 | `TestAdv_13_OffExtraRead` | held |
| 13 | `TestAdv_13_ZipfReadShareBound` | held |
| 14 | `TestAdv_14_MissingQuietSuccesses` | BROKEN |
| 14 | `TestAdv_14_QuietArmTooFewSamples` | held |
| 14 | `TestAdv_14_QuietRatioReversal` | held |
| 15 | `TestAdv_15_NoFlooderRefusalMetric` | BROKEN |
| 15 | `TestAdv_15_QuietRefusalsReduceFlooderShare` | held |
| 15 | `TestAdv_15_TenantRefusalsExceedTotal` | BROKEN |
| 16 | `TestAdv_16_MixedCertificateTypes` | BROKEN |
| 16 | `TestAdv_16_NegativeCostDirection` | held |
| 16 | `TestAdv_16_TLSHandshakeShortByOne` | held |
| 17 | `TestAdv_17_AdmissionPeakOneOverCapacity` | held |
| 17 | `TestAdv_17_MissingAllQueueGauges` | held |
| 17 | `TestAdv_17_MissingProcessGauges` | BROKEN |
| 18 | `TestAdv_18_MissingControlHistogram` | BROKEN |
| 18 | `TestAdv_18_MissingDelayHistogram` | held |
| 18 | `TestAdv_18_ThreeDistinctCulprits` | held |
| 19 | `TestAdv_19_DayLongOutageNotRejected` | held |
| 19 | `TestAdv_19_EmptyRunStillPresent` | BROKEN |
| 19 | `TestAdv_19_RecoveryWithoutCompletedWork` | held |
| 20 | `TestAdv_20_FuzzAndSoakBudgets` | held |
| 20 | `TestAdv_20_RaceFailureNotSilentlyErased` | held |
| 20 | `TestAdv_20_SweepBudgetAndFailureDisclosure` | held |
| 21 | `TestAdv_21_ChaosRecordedExit` | held |
| 21 | `TestAdv_21_FullCleanBenchmarkCompleted` | BROKEN |
| 21 | `TestAdv_21_TestRecordedExit` | held |
| 22 | `TestAdv_22_AdverseVerdictsIndexed` | held |
| 22 | `TestAdv_22_AllHeadlineFamiliesPresent` | held |
| 22 | `TestAdv_22_UniqueIDsAndClaimNumbers` | BROKEN |

## Broken attacks: expectation, observation, judgment and exact replay

### `TestAdv_3_ZipfCumulativeOverflow`

Expected: A validated Zipf table must represent its distribution with a nonzero, ordered cumulative sum.

Observed: core_test.go:153: accepted overflowing cumulative weights: total=0; valid plan subsequently divides by zero

Judgment: Product defect in the exported constructor. Two weights of 2^63 are individually valid and non-increasing, but their uint64 sum wraps to zero. The CLI-generated weights do not reach this boundary; the public API does.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_3_ZipfCumulativeOverflow$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_3_ZipfFingerprintCollision`

Expected: A manifest fingerprint must distinguish different operation plans; the declared Zipf shape must identify the distribution used.

Observed: core_test.go:165: different actual Zipf shapes share a manifest fingerprint

Judgment: Product defect at the public plan/table boundary. Same exponent and key count, weights [100,1] versus [100,99]: fingerprints collide while operation digests differ. Standard CLI weight construction is narrower than the API.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_3_ZipfFingerprintCollision$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_4_IDUnknownContentTamper`

Expected: The calibration id is SHA-256 of its content and changed content must not retain an accepted identity.

Observed: core_test.go:219: content changed by adding a condition, yet SHA-256 identity accepted

Judgment: Over-broad claim. DecodeCalibration discards unknown JSON fields before hashing its canonical recognized schema. The attack adds undeclared_condition while retaining the id. This does not show tampering with a recognized condition is accepted; narrow the content claim or reject unknown fields.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_4_IDUnknownContentTamper$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_5_OverSixtySecondSamples`

Expected: The percentile is an upper bound on the true sample, including extreme latencies.

Observed: core_test.go:236: true=60000000001 reported=60000000000 exceeds one-sided 0.79% claim (clamped low=0 high=1)

Judgment: Over-broad claim. Values above 60 seconds clamp down to 60 seconds; even 60,000,000,001 ns violates the stated one-sided bound. This is not a regression in the unchanged histogram.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_5_OverSixtySecondSamples$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_5_SubMicrosecondSamples`

Expected: Every reported percentile is at or above the true sample and no more than 0.79% above it.

Observed: core_test.go:234: true=1 reported=1003 exceeds one-sided 0.79% claim (clamped low=1 high=0)

Judgment: Over-broad claim. The duration histogram clamps below 1 microsecond; a 1 ns sample reports 1003 ns. The histogram itself documents clamping, but claim 5 omits the supported-range condition.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_5_SubMicrosecondSamples$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_6_MissingReceivedCounter`

Expected: Missing gateway requests_received must invalidate the generator/proxy comparison, not yield zero unexplained differences.

Observed: sql_test.go:153: missing received counter must fail closed: check returned zero violations

Judgment: Product defect in fail-closed SQL. NULL comparison in the WHERE clause drops the comparison row after the received metric is removed.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_6_MissingReceivedCounter$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_6_MissingSentCounter`

Expected: Missing generator sent must invalidate the comparison.

Observed: sql_test.go:156: missing sent counter must fail closed: check returned zero violations

Judgment: Product defect in fail-closed SQL. Removing sent yields NULL arithmetic and zero violations rather than a missing-evidence error.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_6_MissingSentCounter$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_9_MissingRateMetric`

Expected: Missing target_rate must fail the achieved-rate/configuration gate.

Observed: sql_test.go:202: unverifiable achieved-rate gate: check returned zero violations

Judgment: Product defect. Both the rate and loadgen-config predicates evaluate to NULL, so neither returns a violation.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_9_MissingRateMetric$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_9_NoLoadgenMetricRows`

Expected: A run without generator counters must be rejected and counted, never retained as valid.

Observed: sql_test.go:205: runs with no generator metrics must all be invalid: 21 unexpected rows; first=map[arm:proxy-aa bench:b1 rep:0]

Judgment: Product defect. Deleting all loadgen metric rows leaves 21 runs in valid. Inner joins skip the absent totals; some benchmark shapes also do not require a window.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_9_NoLoadgenMetricRows$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_9_NullForeignWindow`

Expected: A run must demonstrate that its worst 10-second foreign CPU window is within the declared bound.

Observed: sql_test.go:199: unknown 10-second foreign CPU cannot be accepted: check returned zero violations

Judgment: Product defect. A nonnumeric manifest value becomes NULL through try_cast; the validity check guards NULL average CPU but not NULL worst-window CPU.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_9_NullForeignWindow$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_10_UnknownOrderSeed`

Expected: The arm order must have a recorded seed so that it is reproducible.

Observed: sql_test.go:214: recorded order has no seed for replay: check returned zero violations

Judgment: Product validation defect. Blank order_seed passes the manifest checks; positional interleaving alone is tested. This does not show the normal driver emits a blank seed.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_10_UnknownOrderSeed$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_11_MixedMarginsCommits`

Expected: Every run must reference a resolvable predeclared margin set rather than mixing in an invalid identity.

Observed: sql_test.go:220: mixed unresolved margins identities: check returned zero violations

Judgment: Over-broad report-validation claim. One repetition can name the all-zero SHA without rejection. This is an imported-evidence gap, not evidence that the actual recorded campaign changed margins after starting.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_11_MixedMarginsCommits$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_11_UnknownMarginsCommit`

Expected: A margins declaration must identify an actual commit predating the run.

Observed: sql_test.go:217: nonexistent margins commit cannot establish prior declaration: check returned zero violations

Judgment: Over-broad report-validation claim. SQL accepts any nonempty margins_commit, including this-is-not-a-commit. The normal campaign script checks git; importing a campaign through the report does not authenticate that provenance. The separate real-archive git test holds.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_11_UnknownMarginsCommit$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_12_DirectRefusesNobody`

Expected: The direct arm above its limit refuses connections; the exact comparison check should reject a contradictory direct arm.

Observed: sql_test.go:263: direct arm accepts every client despite stated refusals: check returned zero violations

Judgment: Product validation defect. A self-consistent direct connection count of 500 open and zero failures passes 12-exact.sql because it checks only backends versus the proxy pool. This is a missing headline assertion, not a measured claim that Postgres accepted those connections.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_12_DirectRefusesNobody$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_12_MissingBackendMeasurement`

Expected: The headline must establish measured Postgres backends on every valid run; missing db.csv counts must fail closed.

Observed: sql_test.go:257: headline 1 without measured Postgres backends: check returned zero violations

Judgment: Product defect. Removing all backends_peak measurements leaves 12-exact.sql returning zero violations. The proxy pool gauge cannot establish the missing direct database count.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_12_MissingBackendMeasurement$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_13_MissingHotReadMeasurement`

Expected: Each hot-key run must have a measured database read count; the off arm must prove one read per request.

Observed: sql_test.go:266: hot-key headline without database read count: check returned zero violations

Judgment: Product defect. Removing calls_bench_hot deletes the exact_values rows that the invariant needs, making the off-arm assertion vacuously pass. The documented three-wave strict/relaxed narrowing is respected by these attacks.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_13_MissingHotReadMeasurement$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_14_MissingQuietSuccesses`

Expected: The quiet tenant success count must be present and exact in the headline evidence.

Observed: sql_test.go:278: quiet-tenant success evidence missing: check returned zero violations

Judgment: Product defect. Removing tenant1 tenant_completed produces no input or validity error. The quiet success evidence disappears while global counts remain valid.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_14_MissingQuietSuccesses$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_15_NoFlooderRefusalMetric`

Expected: Per-run flooder shed attribution needs the flooder refusal count; missing attribution must fail closed.

Observed: sql_test.go:294: missing flooder refusal evidence: check returned zero violations

Judgment: Product defect. Missing tenant0 refused counts do not cause any validity/input error; their derived share becomes NULL and can vanish from exact_values.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_15_NoFlooderRefusalMetric$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_15_TenantRefusalsExceedTotal`

Expected: Per-tenant outcomes must conserve against the unchanged total before computing an exact shed share.

Observed: sql_test.go:297: tenant refusal counts do not conserve with global counts: check returned zero violations

Judgment: Product defect in the campaign SQL, not the tracker core. Adding 99,999 to tenant refusal counters is not rejected by loadgen-conservation, which checks only unlabelled totals.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_15_TenantRefusalsExceedTotal$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_16_MixedCertificateTypes`

Expected: TLS cost evidence must identify the certificate type actually used across the comparison.

Observed: sql_test.go:301: heterogeneous TLS key types silently collapsed by max(key_type): check returned zero violations

Judgment: Product reporting defect. Mixing RSA-2048 and ECDSA-P256 within a TLS benchmark passes the validity/input checks; 08-tls.sql reports max(key_type), concealing heterogeneity. Normal driver generation uses a single type.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_16_MixedCertificateTypes$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_17_MissingProcessGauges`

Expected: The overload check must establish heap, goroutine and fd levels at three points; absence of every process gauge must fail.

Observed: sql_test.go:307: no process gauges cannot prove bounded resources: check returned zero violations

Judgment: Product defect. Empty process measurements produce no level_checks groups, so neither the level check nor the after-load goroutine check can report a violation. Existing resource behavior is not disproved; its evidence gate is bypassable.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_17_MissingProcessGauges$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_18_MissingControlHistogram`

Expected: The D=0 control must demonstrate its latency rather than infer no slowness from absent histograms.

Observed: records_test.go:80: missing control histograms silently treated as zero latency

Judgment: Product validation defect. Removing both control histograms is treated as statement=0, wait=0, giving the expected none. The independently constructed delay and overload arms still work.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_18_MissingControlHistogram$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_19_EmptyRunStillPresent`

Expected: A named outage run without measurements must not certify outage detection and recovery.

Observed: records_test.go:92: run.csv with no outage measurements passed health SQL

Judgment: Product defect in the exported health SQL. With run.csv present and metrics empty, the per-run check vanishes and the presence check passes. The actual DegradedBound API rejects a day-long outage and the one-nanosecond-late boundary in a separate held attack; no real timing failure is claimed here.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_19_EmptyRunStillPresent$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_21_FullCleanBenchmarkCompleted`

Expected: The full make bench command must have completed green from the clean clone, beside make test and make chaos.

Observed: records_test.go:160: clean-clone make bench transcript lacks b1; full command success not demonstrated

Judgment: Over-broad completion claim / disclosed evidence gap. The successful clean-clone transcript covers only b4 (33 runs). NOTES discloses the original full run report OOM and the reduced-data replay. These establish useful narrower results, not successful execution of the full default command.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_21_FullCleanBenchmarkCompleted$' ./agent_work/adversarial/c14-bench/...
```

### `TestAdv_22_UniqueIDsAndClaimNumbers`

Expected: The evidence-pack claim field should name the numbered claim in the brief, making each inherited headline traceable.

Observed: records_test.go:173: fleet.tierr.rolling_cut_drain invalid claim "fleet"

Judgment: Product evidence-schema defect, low severity: fleet.tierr.rolling_cut_drain uses claim=fleet instead of a claim number. This is a traceability gap; the numerical row, kind and confidence are present. Other evidence tests confirm adverse-verdict indexing and headline families.

Exact replay (seed **140031**, encoded in the test):

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^TestAdv_22_UniqueIDsAndClaimNumbers$' ./agent_work/adversarial/c14-bench/...
```

## Scope and limits

- No numbered claim was wholly unaddressed. Claims 20 and 21 were attacked through the committed execution records because the brief explicitly prohibits repeating the long sweep, soak, gate or full benchmark. Their real execution and timing were not independently re-established.
- Claims 12–19 primarily test the evidence/validation boundary with small synthetic or recorded campaigns. No fresh real-Postgres headline, TLS-cost, sustained-overload, stats-surface or time-to-degraded campaign was run. The bounds helper was exercised directly; observability SQL used independent minimal tables.
- Claim 3 does not independently rebuild the pre-chunk CLI to prove historical simple/errors byte identity. Its attacks target the new Zipf API and noisy scheduling. Claim 4 does not rerun live capacity calibration; it attacks deterministic step logic and file identity.
- Claim 7 includes a synthetic identical A/A pair, translated recorded histograms and completeness of the actual published floor rows; it is not a new live A/A experiment.
- No longer campaign was required: all tests are in the bounded default suite, so there is no ADV_LONG-only work left unrun.
- The small fixture is normalized to declared generous CPU limits and one valid repetition to isolate each attack; the repetition attack raises that declaration to three. Missing-data attacks retain all unrelated controls. The production views and queries are executed unchanged, without built-in test plants.
- Harness-development corrections: an initial SQL setup attempted to replace a view with a table without dropping the view; fixed before the recorded run. Historical evidence allows ranges/labels, NOTES can link detailed failures, and make-test uses overall=pass. Those incorrect harness assumptions were corrected rather than reported as defects. Testdata provenance was replaced by the real main archive for the git chronology attack.
- Knowledge-store searches failed before issuing search IDs (default location, --global, explicit /root/Raw/knowledge root). Feedback could not target an unissued ID. No KB corpus was opened or modified. All task artifacts are inside the authorized directory.

## Durable findings and reusable material

The independent harness, its bounded SQL runner and this report are the reusable material. The recurring SQL hazards are inner joins that erase required evidence, NULL comparisons that fail open, and aggregate groups that disappear when all required measurements are absent. A required-measurement relation with explicit anti-joins would make these gaps reviewable. No broader repository knowledge files or indexes were edited because the brief forbids changes outside this directory.
