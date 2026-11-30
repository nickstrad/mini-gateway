HELD: 82  BROKEN: 8

Base: `c84d9bd0e8983cd3089cb9a9faa323b4bcfefdbd`; branch `work/c15-adv`.
Harness checkpoint: `c1a7a26`. Only this adversarial directory was edited.

93 named entries: 90 executed attacks and 3 explicitly skipped F6 entries. A held attack means its assertions held, not that the entire claim was proved. Failures remain enabled. No product fixes, gates, sweeps, containers, live Collector, or whole-tier R runs were performed.

| Claim | Attack | Result |
| --- | --- | --- |
| A10 | `TestAdv_A10_ClosedExporterConstantWork` | held |
| A10 | `TestAdv_A10_DueOnSaturatedQueue` | held |
| A10 | `TestAdv_A10_NotDueManyTenantStrings` | held |
| A1 | `TestAdv_A1_RequestReaderStalledDuringFlood` | held |
| A1 | `TestAdv_A1_ResponseReaderStalledDuringFlood` | held |
| A1 | `TestAdv_A1_RunnerNeverStarted` | held |
| A2 | `TestAdv_A2_IntermittentRecovery` | held |
| A2 | `TestAdv_A2_RefusalAfterSuccess` | held |
| A2 | `TestAdv_A2_SustainedRefusal` | held |
| A3 | `TestAdv_A3_PublishExpiresFlight` | held |
| A3 | `TestAdv_A3_StaleCompletionAfterExpiry` | held |
| A3 | `TestAdv_A3_SuccessExactlyAtDeadline` | held |
| A4 | `TestAdv_A4_RedirectAndInformational` | held |
| A4 | `TestAdv_A4_RetryAfterOverflow` | held |
| A4 | `TestAdv_A4_UnavailableVersusOtherServerErrors` | held |
| A5 | `TestAdv_A5_NullIsNotAnObject` | BROKEN |
| A5 | `TestAdv_A5_RejectedCountInt64Boundary` | held |
| A5 | `TestAdv_A5_TruncatedValidPrefix` | held |
| A6 | `TestAdv_A6_HeadersWithoutResponseBody` | held |
| A6 | `TestAdv_A6_NoResponseHeaders` | held |
| A6 | `TestAdv_A6_OnlyOneRequestByteRead` | held |
| A7 | `TestAdv_A7_FloodWhileFlightExpires` | held |
| A7 | `TestAdv_A7_InFlightPlusOneEncodedByteCap` | BROKEN |
| A7 | `TestAdv_A7_StaleSequenceAfterDelivery` | BROKEN |
| A8 | `TestAdv_A8_BackoffExtremeAttempt` | held |
| A8 | `TestAdv_A8_SeedReplayAndSeparation` | held |
| A8 | `TestAdv_A8_SlidingWindowBudget` | held |
| A9 | `TestAdv_A9_RefusalDuringRollbackTransaction` | held |
| A9 | `TestAdv_A9_ThrottleDuringCommit` | held |
| A9 | `TestAdv_A9_TimeoutDuringHitAndMissReads` | held |
| B1 | `TestAdv_B1_AllControlBytes` | held |
| B1 | `TestAdv_B1_EmptySnapshotValidEnvelope` | held |
| B1 | `TestAdv_B1_IntegerWireTypes` | held |
| B2 | `TestAdv_B2_NegativeGaugeExtrema` | held |
| B2 | `TestAdv_B2_OverflowFold` | BROKEN |
| B2 | `TestAdv_B2_SnapshotMutationAfterOffer` | held |
| B3 | `TestAdv_B3_AdjacentBucketEdges` | held |
| B3 | `TestAdv_B3_EntirelyInfiniteBucket` | held |
| B3 | `TestAdv_B3_MaxInt64Count` | held |
| C1 | `TestAdv_C1_ContinuousSlotChurnWithoutPush` | held |
| C1 | `TestAdv_C1_EmptyPublishesAndReturningTenant` | held |
| C1 | `TestAdv_C1_InvalidNamesNeverOccupySlots` | held |
| C2 | `TestAdv_C2_EveryDeclarationEscapedLabels` | held |
| C2 | `TestAdv_C2_EveryDeclarationOther` | held |
| C2 | `TestAdv_C2_EveryDeclarationUnlabelable` | held |
| C3 | `TestAdv_C3_ExtraReasonOnScalar` | held |
| C3 | `TestAdv_C3_NonzeroCollectorSum` | BROKEN |
| C3 | `TestAdv_C3_UnknownZeroBucket` | BROKEN |
| D1 | `TestAdv_D1_EmptyEndpointFingerprint` | held |
| D1 | `TestAdv_D1_EndpointSyntaxEdges` | held |
| D1 | `TestAdv_D1_IntervalExactEdges` | held |
| D2 | `TestAdv_D2_DeliveredVisibleInCSVAndProm` | held |
| D2 | `TestAdv_D2_PartialSuccessVisibleInCSVAndProm` | held |
| D2 | `TestAdv_D2_RejectedVisibleInCSVAndProm` | held |
| E1 | `TestAdv_E1_CloseDuringConnect` | held |
| E1 | `TestAdv_E1_CloseDuringDownload` | held |
| E1 | `TestAdv_E1_CloseDuringUpload` | held |
| E2 | `TestAdv_E2_CancelDuringConnect` | held |
| E2 | `TestAdv_E2_CancelDuringDownload` | held |
| E2 | `TestAdv_E2_CancelDuringUpload` | held |
| E3 | `TestAdv_E3_CloseBeforeStartThenStart` | held |
| E3 | `TestAdv_E3_ForcePushAfterClose` | held |
| E3 | `TestAdv_E3_RepeatedCloseAndExport` | held |
| E4 | `TestAdv_E4_FinalAfterQueueOverflow` | held |
| E4 | `TestAdv_E4_FinalBehindSuccessfulFlight` | held |
| E4 | `TestAdv_E4_FinalSupersedesBackoff` | held |
| F1 | `TestAdv_F1_IntegerPrecisionCollision` | BROKEN |
| F1 | `TestAdv_F1_NonfiniteGauge` | held |
| F1 | `TestAdv_F1_OtherWrongMergeRule` | held |
| F2 | `TestAdv_F2_EquivalentScientificBounds` | held |
| F2 | `TestAdv_F2_FractionalBoundCorruption` | held |
| F2 | `TestAdv_F2_InfiniteBucketPrecisionCollision` | BROKEN |
| F3 | `TestAdv_F3_DuplicateFleetSeries` | held |
| F3 | `TestAdv_F3_MaxMetricSummedAcrossFleet` | held |
| F3 | `TestAdv_F3_OneInstanceContributionLost` | held |
| F4 | `TestAdv_F4_ClosedExporterHealth` | held |
| F4 | `TestAdv_F4_OverflowThenRecoveryHealth` | held |
| F4 | `TestAdv_F4_SupersedingOutageHealth` | held |
| F5 | `TestAdv_F5_RecoveryAfterDeadlineOutage` | held |
| F5 | `TestAdv_F5_RecoveryAfterFlapping` | held |
| F5 | `TestAdv_F5_RecoveryAfterTransportOutage` | held |
| F6 | `TestAdv_F6_CleanChainCleanup` | not attacked (F6 restriction) |
| F6 | `TestAdv_F6_CleanObsUpDown` | not attacked (F6 restriction) |
| F6 | `TestAdv_F6_CleanRunUpDown` | not attacked (F6 restriction) |
| G1 | `TestAdv_G1_DenyWinsUnderObsAllow` | held |
| G1 | `TestAdv_G1_ModuleDependencyChanged` | held |
| G1 | `TestAdv_G1_ProductCoreHiddenAmongAllowed` | held |
| G2 | `TestAdv_G2_AdditionsOutsideObs` | held |
| G2 | `TestAdv_G2_PreexistingKindAndUnit` | held |
| G2 | `TestAdv_G2_PreexistingMergeAndLabels` | held |
| G3 | `TestAdv_G3_AdapterImportsEngine` | held |
| G3 | `TestAdv_G3_AliasedCollectorImport` | held |
| G3 | `TestAdv_G3_BlankComponentImport` | held |

## Reproduction and validation

Run from the repository root with `/usr/local/go/bin` on `PATH`. All random streams use seed **151137**, except the three simulator workloads, which explicitly log **151137, 151138, 151139** respectively. Other attacks are deterministic boundary constructions; their logged seed is the campaign identifier.

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s ./agent_work/adversarial/c15-otlp/...
ADV_LONG=1 PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s ./agent_work/adversarial/c15-otlp/...
PATH=/usr/local/go/bin:$PATH go test -race -count=1 -timeout 150s ./agent_work/adversarial/c15-otlp/...
```

`ADV_LONG=1` expands each refusal/budget campaign from 150 to 15,000 intervals (60,000 total intervals across four campaigns), with reproducible irregular polling. The sliding-window attack checks windows of 1, 2, 7 and 31 intervals. Runner tests use `testing/synctest` and a fake HTTP transport, so hangs, deadlines and cancellation instants do not depend on machine speed.

| Run | Exit | Wall time (s) | Held / broken / skipped |
| --- | --- | --- | --- |
| default | 1 | 5.965 | 82 / 8 / 3 |
| long | 1 | 7.379 | 82 / 8 / 3 |
| race | 1 | 27.744 | 82 / 8 / 3 |

Every run exits 1 because the eight claim-breaking tests intentionally fail. The race run must also be inspected for race diagnostics; these are not treated as expected failures. Full machine-readable output is in `default.jsonl`, `long.jsonl`, `race.jsonl`; commands, exit status and elapsed time are in the corresponding `.run.json` files.

## Broken attacks

### TestAdv_A5_NullIsNotAnObject

Expected: A5 and the garbage self-metric definition require a response that is not a JSON object to be counted as garbage.

Observed: `ParseAnswer([]byte("null"), true)` returns garbage=false. JSON unmarshalling null into the response struct succeeds without an object.

Judgment: Product defect: reachable through a 200 response from a receiver; delivery can remain successful, but garbage telemetry is wrong.

Seed: `151137` (fixed construction). Exact replay:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s -run '^TestAdv_A5_NullIsNotAnObject$' ./agent_work/adversarial/c15-otlp/...
```

### TestAdv_A7_StaleSequenceAfterDelivery

Expected: A7 says nothing older than the last delivered snapshot is ever sent.

Observed: After successfully delivering Seq=20, offering Seq=19 at the next due time produces ActSend with Seq=19. `lastSeq` is recorded but never used to filter sends.

Judgment: Over-broad claim / missing API precondition. Ordinary Collector.Publish supplies increasing sequences. This test calls the exported core with out-of-order input; it does not establish a normal shell path to reordering.

Seed: `151137` (fixed construction). Exact replay:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s -run '^TestAdv_A7_StaleSequenceAfterDelivery$' ./agent_work/adversarial/c15-otlp/...
```

### TestAdv_A7_InFlightPlusOneEncodedByteCap

Expected: D3 and the QueueBytes metric explicitly include waiting plus in-flight encoded bytes in the 4 MiB cap.

Observed: A 4 MiB flight plus a one-byte encoded waiting entry reports 4,194,305 bytes. Encoded drops while queue length is greater than one, leaving this case over cap.

Judgment: Over-broad core-API bound, not a demonstrated shipped-runner defect. The attack calls Encoded for the known queued ID before Next requests its encoding. The shipped runner encodes waiting entries before sending and does not encode while a request is in flight; that scheduling excludes this construction. There is no core API validation enforcing that precondition.

Seed: `151137` (fixed construction). Exact replay:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s -run '^TestAdv_A7_InFlightPlusOneEncodedByteCap$' ./agent_work/adversarial/c15-otlp/...
```

### TestAdv_B2_OverflowFold

Expected: Folded fidelity preserves nonnegative counter totals; the brief also requires counters never to decrease.

Observed: Two tenants folded into other with values MaxInt64 and 1 encode and decode as -9223372036854775808.

Judgment: Product arithmetic-boundary defect shared with promtext: tenant folding adds int64 values without detecting overflow. The mathematical aggregate is outside signed-int64 range, so the implementation must define rejection/saturation or explicitly limit admissible aggregate totals; silently emitting a negative monotonic counter is not faithful. This does not imply a normal short run reaches that boundary.

Seed: `151137` (fixed construction). Exact replay:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s -run '^TestAdv_B2_OverflowFold$' ./agent_work/adversarial/c15-otlp/...
```

### TestAdv_C3_UnknownZeroBucket

Expected: C3 excludes every additional mg_ family except specifically documented differences.

Observed: CompareChain passes with an invented zero-valued mg_invented_metric_bucket family alongside a valid control snapshot.

Judgment: Product validation defect: the comparator exempts any zero histogram-shaped series, including a name absent from the registry. Collector emission of such a family was not tested.

Seed: `151137` (fixed construction). Exact replay:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s -run '^TestAdv_C3_UnknownZeroBucket$' ./agent_work/adversarial/c15-otlp/...
```

### TestAdv_C3_NonzeroCollectorSum

Expected: The stated exception is the Collector-generated histogram _sum of zero, because the snapshot has no sum.

Observed: CompareChain passes when a known histogram has an added _sum=123; the comparator checks only that a histogram with the corresponding name exists.

Judgment: Product validation defect / over-broad documented comparison: sum values and labels are discarded. The pinned Collector itself was not run; this attack proves a blind spot in the check, not incorrect Collector behavior.

Seed: `151137` (fixed construction). Exact replay:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s -run '^TestAdv_C3_NonzeroCollectorSum$' ./agent_work/adversarial/c15-otlp/...
```

### TestAdv_F1_IntegerPrecisionCollision

Expected: F1 requires exact counter equality with CSV.

Observed: Prometheus value 9007199254740992 and CSV value 9007199254740993 pass as equal because the CSV integer is converted to float64.

Judgment: Over-broad exactness claim with a comparator blind spot: Prometheus samples cannot preserve every integer above 2^53. The comparator should fail closed or declare and enforce a numeric exactness range. No evidence of wrong small counter comparisons.

Seed: `151137` (fixed construction). Exact replay:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s -run '^TestAdv_F1_IntegerPrecisionCollision$' ./agent_work/adversarial/c15-otlp/...
```

### TestAdv_F2_InfiniteBucketPrecisionCollision

Expected: F2 requires exact counts per histogram bound and total.

Observed: A histogram entirely above the highest finite bound passes after CSV count is incremented from 2^53 to 2^53+1 while Prometheus stays at 2^53.

Judgment: Same float64 exactness limitation as F1, independently affecting count and +Inf cumulative bucket. Over-broad claim; comparison silently passes an unequal integer count.

Seed: `151137` (fixed construction). Exact replay:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s -run '^TestAdv_F2_InfiniteBucketPrecisionCollision$' ./agent_work/adversarial/c15-otlp/...
```

## Coverage boundaries and unperformed work

- **F6 could not be attacked.** Its three entries skip explicitly: clean-clone obs-up/down, run-up/down, and chain/cleanup require prohibited containers, the prohibited chain script, and a checkout outside the current directory. They are not included in HELD or BROKEN.
- **C3 and F1–F3/F5:** tests exercise exported comparison code, synthetic Prometheus samples, registry-driven snapshots, obs.Merge, and core recovery. They do not validate the live Collector/Prometheus chain. Each comparison corruption has a passing positive control first.
- **F4:** attacks exercise outage/supersede, overflow/recovery and closure health in the real Collector with the core attached, plus the separate A9 workload controls. They do not prove real-binary goodput, CSV outage timing, or late-response bounds against a live Collector.
- **A9:** real proxy simulator workloads (rollback/write/read, hit/miss reads, commit) attach the core to a Collector populated by enginesrc.Sources. Enabled/control arms compare client traces, engine snapshots, simulator trace/state digests and every non-obs final point/histogram. Receiver faults are driven between workload steps; this is not an exhaustive interleaving exploration or a full simrun shell-wiring test.
- **A1/A3/A6/E:** fake transport and deterministic core/synctest schedules attack response wait, partial upload, partial download, deadline ties and cancellation. No real network sockets, process signals or complete shell drain were run; no statement about those tiers is inferred from a core-only attack.
- **A10:** allocation checks use every catalog declaration with 40 tenant names, compare not-due work with Folder.Update and due work with Update + Clone + 8. A separate closed-export check requires zero allocations. Export/promtext times are informational only and logged, not thresholds.
- **D1/D2:** independent JSON configurations, real collector self metrics, Prometheus rendering, CSV write/read round-trip, and schema presence were checked. No external binary was started.
- **G1:** runs only the extracted actual path_problems function, not extra.sh or any gate. It challenges deny precedence, go.mod and a forbidden core path mixed with allowed paths. The complete builder branch diff and held live-chain result are not independently revalidated.
- **G2:** compares the saved baseline against the live registry for kind, unit, labels, merge policy, missing declarations and additions outside obs. Baseline metadata does not include Help, Headline or OpenLabels, so those fields cannot be verified from that record.
- **G3:** runs the real importlint command against isolated fixtures under this directory, using the existing go.mod and actual rule file. Each fixture first passes without the forbidden import, then must fail for a deny rule. No new module requirement or product file was changed.

## Handoff and reusable findings

Keep the eight failing tests enabled for the builder/reviewer. Prioritize the garbage counter and comparator blind spots; decide explicit supported integer ranges and core API ordering before treating extreme-boundary failures as reachable shell defects. The harness itself is the reusable artifact; no VM/environment knowledge was discovered to store, and no project-knowledge file outside the authorized directory was written. The initial required kb searches failed before issuing IDs because neither local nor global kb configuration existed; no corpus was accessed and no feedback ID was available.
