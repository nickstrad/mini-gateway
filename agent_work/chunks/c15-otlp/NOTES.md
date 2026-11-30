# Chunk 15 — OTLP push exporter: builder notes

Builder: Opus (Claude Code), worktree `/root/Software/mini-gateway-work/c15`, branch `work/c15-otlp`.
Brief: `/root/briefs/zgateway-p2-c15-otlp.md`.

## Base

The brief says the branch is cut after chunk 14 has landed. It was not: the base is main
`7fa0b15` (chunk 13 landed at `27d469c`; chunk 14 built and in review on `work/c14-bench`).
`scripts/bench.sh` is still the skeleton and `scripts/.not-built/bench` exists. The dispatch
note is the orchestrator's STATE.md entry committed with the dispatch ("Chunk 15 … cut from main
`0dbbdcb` … It builds beside chunk 14's review and attack. It lands AFTER chunk 14: when chunk 14
has landed, `git merge main` into the branch"). So the identifiers the brief cites were checked on
`7fa0b15`, all as cited, with one difference: `internal/shell/contracts.go` has no timeout rows
(only `CapacityRows`); the timeout budget comes from `proxy.TimeoutRows` alone. I added
`shell.TimeoutRows()` and appended it in the generator (`internal/shell/contracts_test.go`).

**For the join with chunk 14** (both touch the Makefile, `deploy/dev`, the shell): chunk 14 adds
metrics (`internal/shell/procsrc`, perhaps a component constant). After `git merge main`,
regenerate the catalog-stability base from main's tip, NOT from the branch: copy this
branch's `internal/obs/catalog/stability_test.go` into a scratch checkout of main, run
`go test ./internal/obs/catalog -run TestEveryBase -update-base-registry` there, copy its
`testdata/base-registry.txt` back, then re-run the test on the branch (only `obs` additions may
remain). The goldens of D10 and `docs/*.md` are regenerated (`-update`, `scripts/gen-docs.sh`).
The recorded chain result is then stale (G10 holds it on the chain's paths): re-run
`scripts/obs-chain.sh` after the join.

**After the join (repair round, 2026-11-30).** `git merge main` at `4162315` brought chunk 14
(`425f3b4`, CI fix `8521cbf`). One conflict, the import block of `internal/shell/admin.go`
(both `otlphttp` and `procsrc` kept). The base registry was regenerated from main's tip as above
(19 added lines: chunk 14's `loadgen.*` and `process.*` declarations; the test then passed on the
branch with only `obs` additions). `TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog` and the
conformance suite pass over the catalog including `process.*`; `scripts/gen-docs.sh --check` was
current after the merge; the path rule holds against main's tip (100 changed paths, merge base
`8521cbf`), with the one exemption below (Repair round, finding 1).

## What was built

| Part | Where |
| --- | --- |
| Deterministic core: adapter value (`Name() == "otlp"`, `Export`), queue, push state machine, retry token bucket, backoff with seeded jitter, deadline tracking, result classes, counters, the hand-written OTLP/HTTP JSON encoder | `internal/obs/otlp/{otlp,encode}.go` (det-linted) |
| Runner: one goroutine, `net/http` with an injectable `RoundTripper`, the request context per push, the waits, `Close(stop)` | `internal/shell/otlphttp/otlphttp.go` (race and boundlint lists through `internal/shell/...`; Deviations 6) |
| Decoder (OTLP JSON → `obs.InstanceSnapshot`, `encoding/json`, written from the field names, no shared code with the encoder) | `internal/shell/otlphttp/decode.go` |
| Shared tenant folding and re-bucketing: promtext's slot tracker and fold step moved into `promtext.Folder` (`NewFolder`, `Update`, `Series`, `Frozen`, `Labelled`, `Bounds`, `TenantsTracked`); the exported `promtext.Series` | `internal/obs/promtext/promtext.go` |
| Self metrics `obs.otlp_*` and `obs.PushReporter` / `obs.PushStats` | `internal/obs/self.go` |
| Config keys `obs.otlp.endpoint`, `obs.otlp.interval` | `internal/config/{config,validate}.go` |
| Wiring: attach when the endpoint is set, one shared `promtext.Config`, runner through `Shell.spawn`, `PushNext` before the final publish, stop context plumbed into `closeObs` | `internal/shell/{admin,shell,engine}.go`, `cmd/mini-gateway/main.go` |
| Capacity and timeout rows | `internal/shell/contracts.go`, `docs/{capacity-table,timeout-budget}.md` |
| `simrun.Options.Extra func(*obs.Collector) []obs.Adapter` (additive) | `internal/obs/simrun/{simrun,wire}.go` |
| Collector + Prometheus dev stack, `make obs-up` / `obs-down`, `make run-up OTLP=1` | `deploy/obs-dev/`, `deploy/dev/{up,down}.sh`, `Makefile` |
| The chain check | `scripts/obs-chain.sh`, `test/e2e/c15_{chain,compare}.go`, `test/analysis/obs-chain/sql/` |
| G10 extra and the path rule | `agent_work/chunks/c15-otlp/gate/{extra.sh,allowed-paths.txt}` |

## Orchestrator decisions as built

- **D1 Export.** On the engine goroutine `Export` updates the slots (promtext's `Folder.Update`,
  every publish), and when a push is due takes one deep copy (`InstanceSnapshot.Clone`) plus a
  frozen copy of the slot set, and appends it to the queue. No encoding, no I/O, no channel wait.
  The lock is held for the core call only; the runner holds it only for core state transitions
  (encoding and HTTP run outside it). Measured on the full catalog (2,991 points, 147 histograms,
  40 tenants; `BenchmarkExportFullCatalog`, 4-core vm-1 under load):

  | | ns/op | B/op | allocs/op |
  | --- | --- | --- | --- |
  | OTLP Export, no push due | 712,014 | 158,448 | 15 |
  | OTLP Export, push due | 1,221,161 | 529,772 | 170 |
  | OTLP encode (runner goroutine) | 10,526,518 | 2,449,624 | 5,515 |
  | promtext Export (same snapshot) | 10,055,757 | 2,023,508 | 13,803 |

  Asserted (`TestExportAllocatesOnlyTheSlotUpdateAndOneCopy`): with no push due, allocations ≤
  the slot update's own (15 = 15); with a push due, ≤ slot update + `Clone` + 8 (169 ≤ 172).
  Times are reported, never gated.
- **D2 two packages.** Core `internal/obs/otlp` (det list), runner `internal/shell/otlphttp`
  (race and boundlint lists). Every choice (send, retry, drop, give up, exit) is the core's
  `Next`/`Done`/`Encoded`/`Close`/`Abort`. Time: the core reads `Config.Clock` (ns since start,
  monotonic: shell `time.Since(s.base)`; simulator virtual time); OTLP timestamps are
  `StartUnixNano + clock` with `StartUnixNano = s.base.UnixNano()`.
- **D3 queue.** `QueueCap = 4` snapshots waiting (the one in flight not counted), `MaxQueueBytes =
  4 MiB` encoded (waiting + in flight), `MaxPayloadBytes = 4 MiB`. Full → drop the oldest waiting
  (`queue_full`). A failed entry is retried only while nothing newer waits: a newer snapshot
  supersedes a failed one waiting for its retry (at `Export`) and a failing in-flight one (at its
  result) — `superseded`. Order is Seq order; nothing older than the last delivered is sent. A
  payload over the cap is dropped unsent (`too_large`), first push included.
- **D4/D5.** Folding and re-bucketing are promtext's code (`Folder.Series`, `Rebucket`, `Bounds`).
  Per-bucket counts: `otlp.BucketCounts(cum, total)` from `Rebucket`'s output; bounds are
  integer JSON numbers; `count` = total; no `sum`.
- **D6.** The shell builds one `promtext.Config{}` and passes it to both adapters. The keys
  `obs.prom_tenant_max` and `obs.export_buckets` are NOT built (difference from PLAN 7.4).
- **D7 import rules.** Two deny lines in `tools/lint-rules/imports.txt` (nothing below
  `internal/obs` except the shell/cmd/tests imports the OTLP packages; they import no component,
  simulator, engine, loadgen or shell). importlint's `only` cannot name a standard-library path (a
  pattern without a dot is a module directory), so the `net`/`net/http` rule is a Go test,
  `internal/obs/otlp/imports_test.go` (`TestOnlyTheRunnerTheShellCmdAndTestsImportNetHTTP`).
  Packages that import `net/http` today (non-test): `cmd/mgctl`, `cmd/mini-gateway`,
  `internal/mgctl`, `internal/shell/otlphttp`, `internal/shell`, `test/e2e`; `net` also
  `internal/config`, `internal/config/certtest`, `internal/loadgen/live`,
  `internal/loadgen/loadgentest`. Planted check, scratch copy `/tmp/zgw-c15/plant` with
  `internal/obs/zz_plant.go` importing the core: importlint exit 1 (deny, rules line 48);
  branch exit 0.
- **D8 config.** Two keys, JSON (`"obs": {"otlp": {"endpoint": …, "interval": …}}`), both
  `omitzero`, so a file without them keeps its fingerprint. Interval default
  `max(10s, obs.publish_interval)` when the endpoint is set; refused below
  `obs.publish_interval` and above 1h. Endpoint: absolute `http://` with a host; `https`, other
  schemes, no host, userinfo, a query (also an empty `?`), a fragment, a bad or empty port refused,
  each naming `obs.otlp.endpoint`. Constants: push timeout `min(5s, interval/2)`, retry burst 2,
  backoff base 250 ms, ceiling `min(5s, interval/2)`, queue 4 / 4 MiB, payload 4 MiB, answer
  read cap 64 KiB, final-push bound 2 s, `service.name = mini-gateway`.
- **D9 tier S.** `simrun.Options.Extra` is a constructor that receives the run's collector (the
  core needs its registry). The test harness drives the core on background virtual timers.
- **D10.** 15 self metrics (below). Goldens changed by added rows, two exceptions listed under
  "Changes to earlier chunks' tests".
- **D11 Export error and health — deviation, see Deviations 1.** `Export` returns an error when
  it drops at that call (`queue_full`), when a drop decided off the engine since the previous
  `Export` (`too_large`, byte cap) is pending, and after `Close`. A superseded snapshot is
  counted but is NOT an `Export` error.
- **D12 shutdown.** `engineExit` calls `PushNext` before the final publish (the final snapshot
  is always offered and is the last queued). `closeObs` closes the CSV writer first, then the
  OTLP adapter with the stop context stored on the shell before `close(s.stop)`. `Close`: the core
  keeps only the newest waiting snapshot, the final push gets ONE attempt (a retryable failure
  while closing is dropped as `closed`, so a down Collector costs no wait), everything is cut at
  2 s (`FinalPushBound`, a timer in `Close` aborts the request), a cancelled stop aborts at once.
  The engine-not-started path closes it too (no goroutine was started). Pushes continue on their
  interval while draining; the final push happens in the shutdown after the drain.
- **D13–D15** the chain check: see "The chain check".
- **D14** path rule: `extra.sh` + `allowed-paths.txt`, with three paths added to the brief's
  list (Deviations 3).
- **D16 (O2) names.** Option (a): the exporter runs `translation_strategy:
  UnderscoreEscapingWithoutSuffixes`; the adapter sends `promtext.FamilyName` exactly
  (`otlp.MetricName`), `unit` is sent empty. `resource_to_telemetry_conversion: enabled`,
  Prometheus `honor_labels: true`, scrape 1 s on `otelcol:8889`.
- **D17/D18** dev stack and images: see below.

## Open points decided

1. **`other` and slot changes.** Tested on both routes (`TestOtherCanDecreaseOnBothRoutesWhenATenantGainsASlot`):
   `other` falls when a tenant takes a slot, identically on both routes. Stated limit. The
   chain scenario's 40 tenants are all active from the first publish, so slots never change.
2. **Through the pinned Collector** (probe, contrib 0.145.0, Prometheus v3.9.1): names arrive as
   sent, no suffix added; `"unit":""`, string int64s, integer bounds and the missing `sum` are
   accepted (answer 200 `{"partialSuccess":{}}`; a garbage body gets 400). The exporter exposes a
   `<family>_sum` series of value 0 for every histogram. `le` is stored as a float string
   (`"1.0"`, `"16384.0"`): compared numerically. `service.version` not sent (it would be a label on
   every series); scope `{"name": "mini-gateway"}` without version for the same reason.
3. **Names:** packages `otlp` / `otlphttp`; `otlp.Core`, `otlp.Job`, `otlp.Action`,
   `otlphttp.Exporter`, `otlphttp.Decode`; shared `promtext.Folder`, `promtext.Series`;
   `obs.PushReporter`, `obs.PushStats`.
4. **Push latency:** a gauge, `obs.otlp_push_latency_last` (ns; the latest finished attempt). No
   histogram (no `obs.detail` dependency).
5. **Cadence:** `Export` decides "due" from the core clock: the first export is due, then every
   `interval` on a schedule anchored at the first; `PushNext` forces the next. Not due: slot update
   only.
6. **Retry budget:** token bucket, 2 tokens, one more per interval; backoff 250 ms doubling,
   full jitter in `[b/2, b]` from a PCG stream seeded with FNV-64a of the instance id, capped at
   `min(5s, interval/2)`; `Retry-After` (seconds) raises the delay, capped the same way; a retry
   whose end (start + push timeout) would pass the next due time waits for the due time instead.
   Retryable: transport errors, deadline, 429, 502, 503, 504 (the OTLP/HTTP spec's "retryable
   response codes" list, opentelemetry-proto `docs/specification.md` "OTLP/HTTP Throttling" and
   "Failures"; object-store `otel.go:302-316` uses the same set). Only 200 is delivered; every
   other status is rejected and counted by class.
7. **Final push bound 2 s**; stop reaches the adapter via `s.closeStop`; CSV closes first, then
   OTLP: the final CSV flush therefore carries the push counters as of the final publish, NOT the
   final push's own outcome (it cannot: it is the same snapshot the final push carries). The CSV
   files are complete even if a second signal cuts the push.
8. **Tier S:** `ResultsSpec("e2e-results")`, seeds 1–5, push interval 300 ms, eight scripted
   receivers: delivered (1 ms), every third 503, every second 429 with `Retry-After` 50 ms, 400,
   200 with garbage and 2 rejected points, connection refused, no answer, answer after 40 ms.
9. **Chain scenario:** 40 tenants on tier R test clients, one `SELECT <n>` per tenant every 400 ms,
   `obs.otlp.interval` 1 s, publish 200 ms; phase 1 steady 6 s; phase 2 `docker stop` ≈7 s, then
   start; 6 s steady; phase 3 `docker pause` 4 s; phase 4 SIGTERM; phase 5 wait for
   `mg_obs_publishes_total{instance}` = the final flush's `obs.publishes`; phase 6 comparisons;
   phase 7 three instances. About 70 s wall in all.
10. **Load:** tier R test clients (closed schedule); "zero late" = no statement answered more
    than 2 s after it was sent, counted exactly.
11. **`net/http` rule:** the Go test of D7.
12. **Base registry:** `internal/obs/catalog/testdata/base-registry.txt`, generated at the base
    (`7fa0b15`) before any code change with `-update-base-registry`, first commit `c3c99cb`.

## Self metrics (component `obs`)

`otlp_snapshots_offered`, `otlp_pushes`, `otlp_retries`, `otlp_snapshots_delivered`,
`otlp_snapshots_rejected`, `otlp_snapshots_dropped{reason=queue_full|superseded|too_large|closed}`,
`otlp_push_failures{reason=transport|deadline|throttled|unavailable|client_error|server_error|other_status}`,
`otlp_points_rejected`, `otlp_responses_garbage` (counters); `otlp_queue_depth`,
`otlp_in_flight`, `otlp_queue_bytes`, `otlp_push_latency_last` (ns), `otlp_interval` (ns, 0
without the adapter), `otlp_tenants_tracked` (gauges). Every reason row is emitted on every
publish. The OTLP adapter does not implement `TenantReporter` (that would double
`prom_tenants_tracked`); its own trackers are `otlp_tenants_tracked` (the same value as promtext's
at every publish, asserted at the end of the catalog test). The reason `deadline` is not called
`timeout` because `TestSnapshotIsSortedAndHasNoTime` refuses the substring "time" in a snapshot.

Conservation, asserted after every step of the core tests (`world.check`): offered = delivered
+ dropped (all reasons) + rejected + queued + in flight; pushes = first attempts + retries;
in flight ≤ 1; queue depth ≤ 4; no counter decreases. After `Close`: queue 0, in flight 0.

Coverage row for PLAN 7.5 (for the orchestrator): "OTLP push | offered, pushes, retries,
delivered, rejected, dropped by reason, failures by reason, points rejected, garbage answers,
queue depth and bytes, in flight, last push latency, interval | per-push body sizes and the
Collector's own error text — not needed to decide drops".

Health: `CollectorRule` (unchanged) gives `degraded` "adapter export failing: otlp" exactly
while `Export` reports drops; never `failed`.

Steady state: nothing per request; the slot tracker is bounded by `TenantMax`; at most 4 +1
snapshots and 4 MiB encoded; removed by delivery, drop, eviction, `Close`; after `Close` no
goroutine, no timer, nothing held. Fleet: per process; each instance pushes its own
`service.instance.id`; jitter differs per instance id.

## The encoding as built

`POST <endpoint>`, `Content-Type: application/json`, no compression. One
`ExportMetricsServiceRequest`: `resourceMetrics[0].resource.attributes` = `service.name`
(`mini-gateway`), `service.instance.id`; `scopeMetrics[0].scope.name = "mini-gateway"`;
`metrics[]` in promtext's order, one metric per family with `name`, `description` (registry
help), `unit: ""` and one of `sum` (`dataPoints`, `aggregationTemporality: 2`,
`isMonotonic: true`), `gauge` (`dataPoints`), `histogram` (`dataPoints`,
`aggregationTemporality: 2`). Number points: `attributes` (`component`, then `tenant`, `outcome`,
`reason`, `mode` when non-empty), `startTimeUnixNano` (sums and histograms), `timeUnixNano`,
`asInt` (string). Histogram points: the same plus `count` (string), `bucketCounts` (strings,
bounds+1), `explicitBounds` (integer numbers); no `sum`. Strings: invalid UTF-8 replaced with
`strings.ToValidUTF8(s, "�")`, `"` `\` and every control character (and DEL) escaped.
Timestamps are the offer instant (the publish that took the snapshot), not the send instant
(Deviations 2). Accepted by the pinned Collector (probe and chain run). Answer: read at most
64 KiB + 1; `partialSuccess.rejectedDataPoints` (string or number) counted; a body that is not
JSON or passes the cap is counted as garbage and still delivered.

Labels the Collector/Prometheus add beyond promtext's set (also in the result file,
`collector_added_labels`): `job="mini-gateway"`, `instance=<service.instance.id>` (kept by
`honor_labels: true`), `otel_scope_name="mini-gateway"`, `service_name`,
`service_instance_id`; `otel_scope_version`/`otel_scope_schema_url` exist empty on the
Collector's endpoint and are dropped by Prometheus; a `target_info{instance,job}` series per
instance; a `_sum` (0) per histogram. The chain check compares on promtext's label set plus
`instance`.

## The claims, their tests and their arms

Core tests: `internal/obs/otlp/otlp_test.go` (unless named otherwise); runner:
`internal/shell/otlphttp/otlphttp_test.go`; shell: `internal/shell/otlp_test.go`; tier S:
`test/e2e/c15_tiers_test.go`; tier R: `test/e2e/c15_tierr_test.go`.

| Claim | Test | Arm / plant (test that shows it failing) |
| --- | --- | --- |
| A1 Export never blocks | `TestExportReturnsAtOnceWhateverTheReceiverDoes` (hang, refused, ok; zero virtual time per Export); shell: `TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs` (`internal/shell/otlp_test.go`, synctest: a client statement answered after 0 virtual time and 31 publishes in 30 s, equal to the control arm with no endpoint), `TestPublishingKeepsItsCadenceWhileTheReceiverHangs` | runner plant `sync-send` → `TestTheSyncSendPlantBlocksExport`; shell plant (`plantOTLPSyncSend`, set from `internal/shell/otlp_export_test.go`: the adapter's Export POSTs synchronously on the engine goroutine) → `TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing` (A1 check fails: no answer within 5 s, 0 publishes) |
| A2 Collector down | core `TestEachResultClass/transport`, `TestRetriesStayInsideTheBudget`; tier S `refused`; tier R refused arm | plant `no-budget` → `TestTheNoBudgetPlantRetriesBeyondTheBudget` |
| A3 slow Collector | `TestOnePushInFlightAndTheTimeoutEndsIt`, `TestAnAnswerAtTheDeadlineIsATimeout`, `TestAPushWhoseDeadlineIsTheNextDueTimeEndsBeforeTheNextPush` (equality), runner `TestAHangingReceiverIsCutAtThePushTimeout` (cut at exactly 5 s virtual); tier S `no-answer`, `late`; tier R never-answers arm | plant `connect-only` (request context without deadline) → `TestTheConnectOnlyPlantLetsAPushOutliveItsDeadline` |
| A4 error statuses | `TestEachResultClass` (11 classes), runner `TestStatusesThroughTheRunner` (503 + Retry-After 2 → retry at the 500 ms ceiling), `TestRetryAfterIsHonouredAndCapped`; tier R 503 arm | plant `retry-all` → `TestTheRetryAllPlantRetriesA400` |
| A5 garbage / huge answer | `TestPartialSuccessAndGarbageAreCountedAndDelivered`, runner `TestAHugeAnswerIsReadOnlyUpToTheCap` (10 MiB body, ≤ 64 KiB + 1 read), `TestParseAnswer` | plant `whole-body` → `TestTheWholeBodyPlantReadsPastTheCap` |
| A6 hang mid-body both ways | `TestARequestBodyTheReceiverNeverReadsEndsAtTheTimeout` (real `http.Transport` over `net.Pipe`, synctest), `TestARealSocketWithHeadersThenAStalledBodyEndsAtTheTimeout` (httptest, real socket); tier R stalled-body arm | plant `connect-only` (same test as A3) |
| A7 queue full | `TestAFullQueueDropsTheOldestAndExportSaysSo`, `TestNothingOlderThanTheLastDeliveredIsSent`, `TestASequenceNotAboveTheLastDeliveredIsNeverSent`, `TestTheQueueByteCapDropsTheOldestEncoded`, `TestAnEncodingOfferedWhileAPushIsInFlightIsRefused` (`repair_test.go`), depth checked at every step | plant `unbounded-queue` → `TestTheUnboundedQueuePlantPassesTheCap`; plant `requeue-last` (now also lifts the sequence guard) → `TestTheRequeuePlantSendsAnOlderSnapshotLate`; plant `stale-send` → `TestTheStaleSendPlantSendsAnOlderSequence`; plant `no-byte-cap` → `TestTheNoByteCapPlantPassesTheCap` |
| A8 retry storm | `TestRetriesStayInsideTheBudget` (every 30 s window: attempts ≤ due + 2 + window/interval), `TestBackoffIsPinnedForASeedAndDiffersBetweenInstances` (gw-1: 182,738,054 / 288,531,152 ns, then the token), `TestNoRetryOutlivesTheNextDuePush` | `no-jitter` → `TestTheNoJitterPlantMakesInstancesRetryTogether`; `no-budget` as A2 |
| A9 tier S data path | `TestOTLPLeavesTheSimulatedDataPathUntouched`: 5 seeds × 8 receivers, trace and state digests equal to the run without the adapter, final non-obs points equal except seven `sim` kernel bookkeeping counters (`background_timers`, `fired`, `heap_len`, `heap_peak`, `invariant_checks`, `scheduled`, `steps`) that count the harness's own timers; receiver sends = core pushes, Seq order, per-script counters | harness mode `charge` writes each push into the simulation trace → `TestChargingTheReceiverDelayToTheEngineChangesTheDigests` |
| A10 bounded work | `TestExportAllocatesOnlyTheSlotUpdateAndOneCopy`, `BenchmarkExportFullCatalog` | — (an allocation bound; reported above) |
| B1 golden | `TestGolden` (`testdata/fixture.otlp.json`, `-update`), `TestTheGoldenFamiliesAreThePromtextFamilies`; accepted by the Collector in the chain run | the chain comparisons fail on a rejected or half-read payload |
| B2 round trip | `TestConformance` (`values` at `Folded`, three tenant configurations), `TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog` | — |
| B3 histograms | `TestBucketCountsAgreeWithRebucket` (500 random histograms, both bound lists) | plant `bucket-shift` → `TestTheBucketShiftPlantBreaksTheArithmetic` and the catalog test |
| C1 folding is promtext's | `TestFoldingFollowsPromtextAtEveryPublishAndThePlantBreaksIt`, catalog test per publish | plant `fold-at-push` → `TestTheCatalogEqualityCatchesFoldingAtPushAndAShiftedBucket/fold-at-push` |
| C2 names and labels over the catalog | `internal/obs/otlp/catalog_test.go` `TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog`: every declaration of `catalog.Registry()`, 46 tenants (6 hostile), 12 publishes with slot churn and eviction; set of (family, labels) equal, values, bounds as integers and cumulative counts equal; fails if any declared metric has no series on either side | `bucket-shift`, `fold-at-push` (above) |
| C3 end to end | chain check: families and labels in Prometheus vs promtext's, both directions | comparator mutation tests (below) |
| D1 config | `internal/config/otlp_test.go` (`TestOTLPDefaults`, `TestOTLPAcceptedEndpoints`, `TestOTLPRefusalsNameTheirKey`), `cmd/mini-gateway/otlp_test.go` `TestShellConfigCarriesTheOTLPKeys`; shell `TestTheAdapterIsAttachedOnlyWithAnEndpoint` | — |
| D2 counters move and are documented | tier R arms, tier S books, `docs/csv-schema.md` (G8) | — |
| E1 final push bounded | runner `TestTheFinalPushIsBoundedAndASecondSignalEndsIt/bound` (exactly 2 s virtual), shell `TestShellCloseBoundsAHangingFinalPush`; tier R graceful stop ≤ 31 s + 2 s + 5 s | plant `no-backstop` → `TestTheNoBackstopPlantNeverEnds` |
| E2 second signal | runner `…/stop` (returns at the cancel instant), shell `TestASecondSignalEndsTheFinalPushAtOnce`, tier R `TestTierROTLPSecondSignalEndsAHangingFinalPush` (exit 6 ms after the second signal, bound 1 s) | plant `ignore-stop` → `TestTheIgnoreStopPlantWaitsOutTheBound` |
| E3 nothing after exit | runner `TestNothingIsSentAfterClose` (10 s virtual), `TestCloseEndsABackoffWaitAndItsTimer` (10 × interval), `TestCloseDuringABackoffNeitherRetriesNorWaits`, `TestAClosedStopStartsNoRequest`, `TestACancelledStopStartsNoRequestBehindAHangingOne`, `TestANilStopIsAPlainClose`, `TestCloseIsImmediateWhenIdle`, `TestCloseBeforeStartReturnsAtOnce`; core `TestCloseNeverRetriesNorWaitsOnABackoff`; synctest bubbles end with no goroutine; shell gauge back to 0 | plant `keep-running` → `TestTheKeepRunningPlantSendsAfterClose` |
| E4 order | shell `TestTheShellPushesTheFinalSnapshotLast`; chain `obs.publishes` equality | — |
| Health edges (req. 6) | `TestHealthIsDegradedExactlyWhileSnapshotsAreLost` (`ooooddoo`: degraded at the first dropping publish, ok at the first that drops nothing) | — |
| F1–F5 chain | `scripts/obs-chain.sh` → `TestObsChain` | comparator mutations |
| F6 clean clone | see "One command from a clean checkout" | — |
| G1 path rule | `extra.sh` | canary in `extra.sh`: `internal/pool/pool.go` and `internal/obs/fleetsrc/fleetsrc.go` red, allowed list green |
| G2 catalog stability | `internal/obs/catalog/stability_test.go` | `TestTheStabilityRuleCatchesAChangedKindAndAComponentAddition` |
| G3 import rules | G1 importlint; `imports_test.go` | scratch plant (D7); `TestThePlantedNetImportIsCaught` |

Runner waits (requirement 1), one test each: the request (`TestAHangingReceiverIsCutAtThePushTimeout`),
the backoff timer (`TestCloseEndsABackoffWaitAndItsTimer`), the idle queue wait
(`TestCloseIsImmediateWhenIdle`), `Close`'s wait for the goroutine (`TestTheFinalPushIsBoundedAndASecondSignalEndsIt`).

Comparator (`test/e2e/c15_compare_test.go`, recorded inputs under `test/e2e/testdata/obs-chain/`):
`TestTheChainComparatorPassesOnTheRecordedRun`; `TestEveryChainRuleFailsOnAMutation` (counter off
by one — untenanted, labelled tenant, `other`; a tenant moved into `other`; a gauge changed; one
bucket off; a series on one side only, both directions; a wrong instance label; an empty answer);
`TestTheFleetMergeAgreesAndFailsOnMutations` (one instance missing; a max metric summed);
`TestTheChainSQLGivesTheReaderRows`; `TestParsePromVectorRefusesNonVectors`. Script:
`scripts/c15_obs_chain_test.go` (usage/setup exit 2, green shape and cleanup, failed check or
missing result exit 1, TERM cleanup). The CSV side counts a bucket at bound B when
`bucket_hi − 1 ≤ B` (`bucket_hi` in the CSV is exclusive; this equals `Rebucket`'s `Hi ≤ B`).

## The chain check

Run once on the final code, detached, clean tree, commit `cf7e68f`:
`RUN_DIR=/tmp/zgw-c15/runs/chain RESULT=/tmp/zgw-c15/runs/chain-result.json scripts/obs-chain.sh`
→ exit 0, `VERDICT: PASS (45 checks, 61 s)`. Started 06:44:07Z, ended 06:44:54Z (test 47 s). Load
3.25/5.99/6.31 at start, 3.04/5.41/6.09 at end. Images: contrib
`0.145.0@sha256:a7343f01…df530c4`, Prometheus `v3.9.1@sha256:1f0f50f0…849a702` (equal to
`deploy/obs-dev/images.lock`). Recorded: `agent_work/chunks/c15-otlp/obs-chain/result.json` and
`summary.md` (every check with observed and expected values).

| F | Check | Observed (expected) |
| --- | --- | --- |
| F1 | one instance: untenanted counters / labelled-tenant counters / `other` / gauges | 608 / 512 / 16 / 585 series equal (all); 32 labelled tenants (32) |
| F2 | histograms per bound, `le` numeric | 720 series equal (720) |
| F3 | three instances, each equal; fleet merge by rule vs `obs.Merge` | per instance 1,567 / 1,521 / 1,521 series equal; fleet 608 + 640 + 669 + 846 series equal, 40 labelled tenants |
| F4 | Collector stopped 6 s then paused 4 s | 2,600 of 2,600 served, 0 errors, 0 late beyond 2 s; failures+drops 0 → 18 across the stop, failures 15 → 20 across the pause; health ok in 102 of 102 samples |
| F5 | after the Collector returns | final push in Prometheus 6 ms after the stop with `obs.publishes` 131 (131); all F1–F3 comparisons at the end |
| req. 7 | config took effect | adapters 4, `export_errors{reason=otlp}` row present, `otlp_interval` 1 s, 26 offered over 25 s (24–28) |
| join | both directions, fail closed | 2,441 Prometheus series = 2,441 from the CSV; differences listed: 40 `_sum` series (0) |

The probe before it (the fork's own runs, not recorded) and a run from the clean clone (below)
also passed. **Re-run after the fix of Deviations 6** (the runner moved, so the chain's paths
changed): commit `49e0140`, exit 0, PASS 45 of 45 in 87 s (test 59 s), started 07:34:36Z;
load 12.7 rising to 19.1 because chunk 14's landing gate was running on vm-1 at the same time (I
had not seen it start; the counts and equalities do not depend on load). Outage counters 0 → 20,
pause 15 → 21, health ok in 102 of 102 samples, final push 131 = 131. **Third run** after the tier R
assertion fix (`test/e2e/c15_tierr_test.go` is a chain path): commit `64b8822`, quiet machine
(load 1.1–2.1), exit 0, PASS 45 of 45 in 80 s (test 47 s); outage 0 → 18, pause 14 → 20, health
ok 102/102, final push 131 = 131. This third run is the recorded `result.json`.

## One command from a clean checkout (F6)

`git clone` of the branch into `/tmp/zgw-c15/clean`, each command once:

| Command | Exit | Time |
| --- | --- | --- |
| `make obs-up` | 0 | 7.4 s |
| `make obs-down` | 0 | 1.9 s |
| `make run-up OTLP=1` (default ports) | 2 | 11.7 s: `127.0.0.1:55432` was taken at that moment by another process on vm-1; `run-up` took its stack down itself |
| `make run-down` after that failed `run-up` | 0 | 0.6 s |
| `make run-up OTLP=1` with the documented overrides (`MG_DEV_PROJECT=mg-c15f6`, `MG_DEV_*_PORT`, `MG_OBS_*_PORT`, `MG_DEV_DIR`) | 0 | 14.3 s; printed the URLs, Prometheus fed by the push |
| `make run-down` | 0 | 3.2 s |
| `scripts/obs-chain.sh` | 0 | 70 s, PASS 45 checks |

Afterwards `docker ps -a`, `docker network ls`, `docker volume ls` filtered by `mg-dev`,
`mg-obs`, `mg-c15f6`, `mg-obs-chain`: empty. `TestTierRRunTargetsUpLoadDown` (OTLP unset) passed
in the whole tier R run.

## Tier R whole

`RUN_DIR=/tmp/zgw-c15/runs/tier-r scripts/tier-r.sh` once, detached, on `cf7e68f`'s code: exit 0
(chunk 15's two `TestTierROTLP…` tests about 25 s of it). `scripts/csv-assert.sh` over that
directory alone: every tier R scenario's SQL green; its 123 failures are all "scenario has SQL
files but no run" for the sweep's scenarios, which the gate supplies as a second root.

Tier R arms (`test/e2e/c15_tierr_test.go`): 4 clients × 50 statements per arm, served 200 with 0
failed in every arm, equal to the control; pushes = delivered + failures + in flight in the final
flush; graceful stop bound `DrainBound` (31 s) + `FinalPushBound` (2 s) + 5 s margin
(`tierRDrainMargin`), measured 0.05–2.06 s before the one-attempt change; second signal exits
within 1 s (measured 6 ms). The 503 arm first asserted exactly `pushes + 1` requests at the
receiver; under load one regular push can start between the final collect and the final export, so
the derived range is `pushes + 1 … pushes + 2` (fixed in `64b8822`).

## Gate

`scripts/gate.sh c15-otlp`, build stage, clean tree at `5010653`, nothing else running:
**overall pass, counts_for_landing true**, 10:01–12:34 UTC (about 2 h 33 min).

| Stage | Result | Time |
| --- | --- | --- |
| G0 (tools, gofmt, build, vet, tools-vet, tools-test, tidy) | pass | 9 s |
| G1 (detlint 34 patterns, importlint, boundlint, paniccheck) | pass | 9 s |
| G2 comments | pass | 1 s |
| G3 unit / counted / race | pass | 892 s / 1 s / 114 s |
| G4 markers / sweep (200 seeds) | pass | 1 s / 1,781 s |
| G5 fuzz (24 targets) | pass | 553 s |
| G6 tier R | pass | 482 s |
| G7 csv (5,891 run directories, 140 scenarios with SQL) | pass | 5,563 s |
| G8 gen-docs | pass | 45 s |
| G9 site | pass | 4 s |
| G10 extra | pass | 26 s |

Chunk 15's share: G3 adds the core (about 20–100 s under load, mostly the catalog equality
test; 4 rounds under `-short`), the runner, shell and tier S tests (about 5 s), the comparator and
script tests (about 2 s); G6 adds `TestTierROTLP…` (about 25 s); G10 26 s.

An earlier full run (at `37ab2d7`, stopped by me before its end) was red: in G3, chunk 1's
promoted determinism tests (fixed by Deviations 6); in G6, my 503 arm's exact request count (fixed;
see the tier R paragraph); and in G6/G7, chunk 6's `TestTierRDatabaseKilled` once ("a reply cut
mid-way must end in a closed connection without an end marker: … last [E:ERROR:08007 ZI]") with
its `tierr-db-killed/faults.sql`. That run had chunk 14's landing gate and my chain run running
beside it. I touched nothing on that path, and the test passed in my whole tier R run and in this
green gate. Load-sensitive, recorded for the orchestrator.

## Shared files touched

- `internal/obs/self.go`: the `otlp_*` self metrics, `PushStats`, `PushReporter` (the existing reporter pattern).
- `internal/obs/promtext/promtext.go`: slot tracker and fold step moved into `Folder`; `series` exported as `Series`; output byte-identical (golden changed by added `obs` rows only); the original doc comments kept. Repair round: `SatAdd`, used by the fold and `Rebucket` (saturates instead of wrapping; golden unchanged).
- `internal/obs/self.go` (repair round): `otlp_interval` and `otlp_push_latency_last` merge by max.
- `internal/shell/admin.go` (repair round): the test-only `plantOTLPSyncSend` wrapper for claim A1's arm.
- `internal/obs/simrun/{simrun,wire}.go`: the additive `Options.Extra`.
- Goldens: `internal/obs/{promtext/testdata/fixture.prom,jsonstats/testdata/fixture.json,csvflush/testdata/fixture-metrics.csv,logline/testdata/fixture.log}`; generated `docs/{csv-schema,capacity-table,timeout-budget,fleet-guarantees}.md`.
- `internal/config/{config,validate}.go`: the two keys.
- `internal/shell/{admin,shell,engine,contracts}.go`, `internal/shell/contracts_test.go` (the generator appends `shell.TimeoutRows()`).
- `cmd/mini-gateway/main.go`: `shellConfig` maps the keys.
- `test/e2e/realtier.go`: `GatewayOpts.OTLP` (merged into the obs map; nil = today's behaviour).
- `deploy/dev/{up,down}.sh`, `Makefile`: `OTLP=1` mode and the `obs-up`/`obs-down` block, additive.
- `tools/lint-rules/{imports,det-packages,race-packages,shell-packages}.txt`.
- `agent_work/INDEX.md`: rows for the new scripts.

## Changes to earlier chunks' tests

- `fixture.prom` (+54 lines), `fixture.json` (+240 lines), `fixture-metrics.csv` (+49 rows): added
  `obs.otlp_*` rows only, plus in `fixture-metrics.csv` one changed value:
  `obs.csv_bytes_written` (the writer's own byte count grows with the added rows).
- `logline/testdata/fixture.log`: the one line's `points=79` became `points=103` (the line counts
  points; no field was added or removed).
- `docs/fleet-guarantees.md` (generated by chunk 13's gen-docs part): "1200 merged rows" → "1224".

## Repair round (2026-11-30)

Review `REVIEW-1.md` (Neon, FAIL) and the adversary's `agent_work/adversarial/c15-otlp/RESULTS.md`
(82 held, 8 broken). Orchestrator decisions for this round, each open to Nick's veto: (a) fix
review findings 1–7, each with a test that fails before the fix; (b) deviation 1 accepted with its
operational consequence written as a stated limit, deviations 2, 4, 5, 6 accepted as the review
judged, deviation 3 (the final push's one attempt) accepted once finding 2 is fixed; (c) the eight
broken attacks handled as listed below (fold saturation in promtext, comparator fixes, F1/F2
narrowed to 2^53); (d) F6 run once from a clean clone. "Fails before the fix" was shown by
reverting each fix in place and running its test; the failing output is quoted in each line.

| Item | Outcome |
| --- | --- |
| Review 1 (MAJOR) chain-result hold | **fixed** `7aa43d5`. `gate/hold.py` (called by `extra.sh`) requires schema `mini-gateway/obs-chain-result`, version 1, status pass, every check `verdict == "pass"` with no `problems`, `tree_clean` true, a 40-hex commit that is an ancestor of the tip, image refs AND digests equal to `images.lock`, and no change since that commit under the chain paths, now widened to `internal/obs/promtext`, `internal/obs/self.go`, `internal/obs/merge.go`, `internal/obs/csvflush`, `test/e2e/realtier.go`, `test/e2e/realenv.go` (beside the core, the shell, config, cmd, `deploy/obs-dev`, the script, `test/analysis/obs-chain`, `test/e2e/c15_*`). Regression: `hold.py --canaries` (run first by `extra.sh`) plants 13 classes into a copy of the committed result — a failing check under status pass, a check with problems, no checks, status fail, a dirty tree, `commit = "HEAD"`, a 12-character commit, a bogus digest, a bogus ref, another schema, another version, a commit not on the branch, and a commit older than the last change to `internal/obs/promtext` (the review's case 6) — and each must add a problem the unplanted result does not have; it also asserts the six added chain paths are listed. The reviewer's six cases all passed the old hold. |
| Review 2 (MAJOR) Close retries / waits / cancelled stop / nil stop | **fixed** `18d8a97` (core) and `4371a77` (runner). `Core.Close` drops a waiting snapshot already attempted (`closed`), so Close never retries and never waits on a backoff or token timer; a fresh final snapshot still gets its one attempt. `Exporter.Close` treats a nil stop as `context.Background()`, and with a stop already cancelled aborts the core and the request context inside the same critical section that marks it closing, before the runner is woken. Regressions: core `TestCloseNeverRetriesNorWaitsOnABackoff` (before the fix: `Next` answered a wait instead of exit), runner `TestCloseDuringABackoffNeitherRetriesNorWaits` (tokens available and tokens spent; before the fix: "close during the backoff wait took 181.738054ms" and "took 2s of virtual time"), `TestANilStopIsAPlainClose` (before: nil-pointer panic), `TestAClosedStopStartsNoRequest` and `TestACancelledStopStartsNoRequestBehindAHangingOne` (0 and 1 requests), `TestCloseSendsTheFinalSnapshotAfterAFailedOne`. The cancelled-stop reordering closes a window between `close(closing)` and `abortNow` that no deterministic test reproduces on the old code (the runner would have to be scheduled inside it); the two tests pin the behaviour, the ordering is the fix. |
| Review 3 (MAJOR) queue byte cap untested | **fixed** `18d8a97`. Test knob `otlp.SetQueueBytesCap` (export_test.go); `TestTheQueueByteCapDropsTheOldestEncoded`: cap 2.5 payloads, three snapshots encoded, bytes ≤ cap after every step, one `queue_full` drop, the oldest kept (Seq 1) sent first, the next Export returns `ErrDropped`, conservation checked at every step. Plant `no-byte-cap` → `TestTheNoByteCapPlantPassesTheCap`. With the loop removed the test fails. |
| Review 4 (MAJOR) A1 shell test | **fixed** `e7039be`. `TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs` (`internal/shell/otlp_test.go`): synctest, a receiver that accepts and never answers; a client sends 8 bytes at 10.5 s and the scripted core answers; control (no endpoint) `{publishes:31 reply:0 answered:true}`, OTLP arm `{publishes:31 reply:0 answered:true}`. The plant (`internal/shell/otlp_export_test.go` sets `plantOTLPSyncSend`; the shell wraps the adapter so Export also POSTs synchronously on the engine goroutine; reachable only from that test file) → `TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing` REQUIRES the A1 check to fail: `{publishes:0 reply:5s answered:false}`. (The runner's `SetPlant` lives in `otlphttp`'s export_test.go and cannot be set from `internal/shell`, hence a shell-level plant.) Both run in G10's extra. |
| Review 5 (MINOR) `lastSeq` not enforced | **fixed** `18d8a97`. A snapshot whose Seq is not above the last delivered is dropped as `superseded` at Export and again before a send. `TestASequenceNotAboveTheLastDeliveredIsNeverSent`; plant `stale-send` → `TestTheStaleSendPlantSendsAnOlderSequence`. With both guards removed: fails. The `requeue-last` plant now also lifts the guard (the guard is a second defence against the same reordering). |
| Review 6 (MINOR) undeclared zero histogram series | **fixed** `e14593d`. The zero-series exemption now needs the family to be a declared histogram (`_bucket`/`_count`) whose labels are exactly the declaration's (`le` on buckets, `component` equal to the declaration's). New mutation cases in `TestEveryChainRuleFailsOnAMutation`: an undeclared zero `_bucket`; a zero `_count` with an undeclared `mode` label (both passed the old comparator). |
| Review 7 (MINOR) merge rule of interval and last latency | **fixed** `b9fce52`. `obs.otlp_interval` and `obs.otlp_push_latency_last` are `HighWaterDesc` (merge max); `docs/csv-schema.md` regenerated (two rows' merge column). `TestTheOTLPIntervalAndLatencyMergeByMaxAcrossAFleet` (`internal/obs/otlp_merge_test.go`; before: fails, the fleet interval summed to 3 s). |
| `TestAdv_A5_NullIsNotAnObject` | **fixed** `4371a77`, `TestAReplyThatIsNotAJSONObjectIsGarbage` (before: `"null": 0 false`). What counts as delivered: status 200, whatever the body (the Collector took the request). The body is then judged: an empty or whitespace body is a valid empty answer; anything that is not a JSON object (`null`, an array, a string, a number, `true`), invalid JSON, JSON with trailing bytes, a body past the 64 KiB cap, a `partialSuccess` that is neither an object nor null, or a `rejectedDataPoints` that is not a non-negative int64 (string or number; `null` reads as 0) is counted in `otlp_responses_garbage`, and the push still counts as delivered. |
| `TestAdv_A7_StaleSequenceAfterDelivery` | **fixed** with review 5 (`18d8a97`, `TestASequenceNotAboveTheLastDeliveredIsNeverSent`). |
| `TestAdv_A7_InFlightPlusOneEncodedByteCap` | **fixed** in the core with a small guard, `18d8a97`, `TestAnEncodingOfferedWhileAPushIsInFlightIsRefused`: `Encoded` ignores a payload while a push is in flight (and a second payload for an entry already encoded); the entry stays unencoded and `Next` asks for it after the flight. The shipped runner never encodes during a flight, so its path is unchanged; the core API now enforces it. Before the fix: 4,194,305 bytes > cap. |
| `TestAdv_B2_OverflowFold` | **fixed** `3c5f90b`. `promtext.SatAdd` saturates at the largest (and smallest) int64; `Folder.Series` (the tenant fold: MergeSum values, histogram counts and cumulative buckets) and `Rebucket` use it: one code path for promtext and OTLP. Tests: promtext `TestTheTenantFoldSaturatesInsteadOfWrapping`, `TestSatAdd`; otlp `TestTheOTLPTenantFoldSaturatesLikePromtext` (each fails with `SatAdd` reduced to `a + b`). This changes an earlier adapter: promtext's golden is unchanged and all its tests (conformance under three tenant configurations, golden, fold and slot tests) still pass, which shows its output is byte-identical below the int64 bounds; at the bound it now prints 9223372036854775807 instead of a wrapped negative number. The chain comparator's expected sums use `SatAdd` too. |
| `TestAdv_C3_NonzeroCollectorSum` | **fixed** `e14593d`: sums ARE compared. A `_sum` series is the Collector's only if its family is a declared histogram; it must sit beside a `_count` with the same labels and must be 0 (the adapter sends no sum; the pinned Collector exposes 0). Mutation cases: a `_sum` of 123; a `_sum` without its `_count`; a `_sum` of an undeclared family (judged as an extra series). |
| `TestAdv_C3_UnknownZeroBucket` | **fixed** with review 6 (`e14593d`). |
| `TestAdv_F1_IntegerPrecisionCollision` | **narrowed**, and the comparator fails closed, `e14593d`: any CSV or Prometheus value whose magnitude passes 2^53 fails its comparison ("beyond 2^53 a Prometheus sample cannot hold the integer, so the run is refused"). Mutation case "a counter beyond 2^53 on both sides" (equal values 2^53+2 still fail). See Narrowed claims. |
| `TestAdv_F2_InfiniteBucketPrecisionCollision` | **narrowed**, the same guard (bucket and count series go through the same comparison). |

Adversarial package after the repair (`go test -count=1 -timeout 150s ./agent_work/adversarial/c15-otlp/...`, exit 0): **90 pass, 0 fail, 3 skip**. The eight formerly broken tests all pass
(`TestAdv_A5_NullIsNotAnObject`, `TestAdv_A7_StaleSequenceAfterDelivery`,
`TestAdv_A7_InFlightPlusOneEncodedByteCap`, `TestAdv_B2_OverflowFold`,
`TestAdv_C3_NonzeroCollectorSum`, `TestAdv_C3_UnknownZeroBucket`,
`TestAdv_F1_IntegerPrecisionCollision`, `TestAdv_F2_InfiniteBucketPrecisionCollision`); the 82 held
still pass; skipped by design: `TestAdv_F6_CleanObsUpDown`, `TestAdv_F6_CleanRunUpDown`,
`TestAdv_F6_CleanChainCleanup` (F6 was run by hand, below). No adversarial test was judged wrong.

### Long runs of the repair round (all on vm-1, nothing else test-heavy running)

- `scripts/tier-r.sh` whole, detached, `RUN_DIR=/tmp/zgw-c15/runs/tier-r`, at `e7039be`'s code:
  **exit 0**, 15:02:08–15:11:31 UTC (9 min 23 s). `scripts/csv-assert.sh` over that directory: 37
  SQL files run, all green; its 123 failures are all "scenario has SQL files but no run" for the
  sweep's scenarios (the gate supplies those as a second root), as before.
- `scripts/obs-chain.sh` once on the final code, commit `4ab1203`, clean tree: **exit 0, PASS 45 of
  45** (script 60 s, test 47 s), 15:13:59–15:14:46 UTC, load 1.80 → 2.16. Recorded as
  `obs-chain/result.json` and `summary.md` (`fadff79`); G10's extra holds it (`hold.py`, green,
  "chain result 4ab1203… held"). Counts: solo untenanted counters 608, labelled-tenant counters
  512, `other` 16, gauges 593 (585 before the merge + 8 `process.*`), histograms 720, join 2,449 =
  2,449 with 40 `_sum` (0) series; goodput 2,600 of 2,600, 0 errors, 0 late; outage counters 0 →
  18 across the stop, 15 → 20 across the pause; health ok in 102 of 102 samples; config: adapters
  4, `otlp_interval` 1 s, 26 offered over 25 s; final push 131 = 131. Fleet: each instance equal
  (1,575 / 1,529 / 1,529 series), fleet merge 608 + 640 + 677 + 846 series equal, 40 labelled
  tenants.
- **F6 from a clean clone** (`git clone -b work/c15-otlp` of the worktree at `fadff79` into
  `/tmp/zgw-c15/clean`, nothing of mine running, default ports free):

  | Command | Exit | Time |
  | --- | --- | --- |
  | `make obs-up` | 0 | 8.2 s; printed the OTLP endpoint `http://127.0.0.1:4318/v1/metrics` and Prometheus `http://127.0.0.1:9090/`; its target `otelcol:8889` up |
  | `make obs-down` | 0 | 2.5 s |
  | `make run-up OTLP=1` (default settings) | 0 | 18.3 s; printed the URLs; Prometheus answered `mg_obs_publishes_total{instance="gw-dev",job="mini-gateway",…}` = 7 from the push |
  | `make run-down` | 0 | 3.8 s ("CSV runs kept under /tmp/mg-dev"; I removed that directory afterwards) |
  | `scripts/obs-chain.sh` | 0 | 66.3 s, PASS 45 checks |

  (`obs-down` ran before `run-up` because `run-up OTLP=1` starts its own obs-dev pair on the same
  default ports.) Afterwards `docker ps -a`, `docker network ls`, `docker volume ls` filtered by
  `mg-`: **0** containers, networks and volumes; no gateway process left.

### Gate of the repair round

`scripts/gate.sh c15-otlp`, build stage, clean committed tree at `9c220b4`, detached, nothing else
running: **overall pass, counts_for_landing true**, 15:33–17:44 UTC (7,870 s, 2 h 11 min).
`go test -count=1 -timeout 60m ./...` before it: exit 0, 911 s, 74 packages ok (the adversarial
package included).

| Stage | Result | Time |
| --- | --- | --- |
| G0 (tools, gofmt, build, vet, tools-vet, tools-test, tidy) | pass | 9 s |
| G1 (detlint 34 patterns, importlint, boundlint, paniccheck) | pass | 7 s |
| G2 comments | pass | 1 s |
| G3 unit / counted / race | pass | 899 s / 3 s / 116 s |
| G4 markers / sweep (200 seeds) | pass | 0 s / 1,508 s |
| G5 fuzz (24 targets) | pass | 554 s |
| G6 tier R | pass | 520 s |
| G7 csv (5,896 run directories, 143 scenarios with SQL) | pass | 4,179 s |
| G8 gen-docs | pass | 33 s |
| G9 site | pass | 3 s |
| G10 extra (path rule over 92 paths, chain result `4ab1203` held, canaries) | pass | 29 s |

### Narrowed claims (for the orchestrator)

- **F1** (was "counters equal …"): counters, labelled tenants, `other` and gauges are equal between
  Prometheus and the CSV flush **for values whose magnitude is at most 2^53**; the check rejects a
  run in which either side holds a larger value (a Prometheus sample is a float64 and cannot hold
  every integer above 2^53). Every value in the recorded chain run is far below it.
- **F2** (was "histogram counts equal per bound"): equal per bound and in `_count` **for values up
  to 2^53**; the check rejects a run with a larger value.
- **C3** (made precise): a histogram's Collector `_sum` is accepted only as 0 beside its own
  `_count` (the one listed difference); every other `mg_` series must be in the CSV flush or be a
  zero series of a declared histogram with its declared labels.

### Gate path rule: the adversary's directory

The orchestrator merged the adversary's branch (`agent_work/adversarial/c15-otlp/`, 15 files)
into this branch, so the diff from the merge base holds paths the brief's deny line
`^agent_work/(orch|adversarial)/` refuses. `extra.sh` exempts exactly that directory, and only
while it is unchanged since the adversary's last commit `0848231`
(`git diff --quiet 0848231 <tip> -- agent_work/adversarial/c15-otlp`), so a builder edit there turns
G10 red; every other adversarial directory is still denied (new canary:
`agent_work/adversarial/c13-fleet-drain/RESULTS.md` must be refused). Listed for Nick.

## Deviations

1. **Superseded is not an Export error** (brief D11 says it is). D11 also says "a Collector that
   is down for less than (queue capacity × interval) does not touch health". With D3's rule that a
   newer snapshot supersedes a failing one, an outage longer than one interval supersedes at the
   next due publish, so both sentences cannot hold. I kept D3 and the second sentence: a
   superseded snapshot loses one gauge sample and no counter total (the newer one carries them),
   so it is counted (`otlp_snapshots_dropped{reason=superseded}`) but does not mark health. Health
   is `degraded` for `queue_full` (the runner cannot keep up: snapshots really pile up), for
   `too_large`/byte-cap drops, and after `Close`. In the chain run health stayed `ok` through the
   outage. **Accepted by the orchestrator in the repair round (open to Nick's veto)**, with its
   consequence as a stated limit (below).
2. **Timestamps at the offer instant**, not the send instant (PLAN 7.9 says "at push time"): a
   retried snapshot keeps the time its values were observed and never claims to be newer.
3. **Path rule list** extended beyond the brief's: `internal/shell/contracts_test.go` (the
   timeout-budget generator), `docs/fleet-guarantees.md` (generated, row count changes),
   `test/e2e/testdata/obs-chain/` (the comparator's recorded inputs).
4. **Final push: one attempt** (no retries while closing), so a down Collector does not add the
   2 s bound to every shutdown (found by the tier R refused arm, which waited 2.06 s before).
5. **Base without chunk 14** (see Base).
6. **The runner lives at `internal/shell/otlphttp`, not under `internal/obs/`** (the brief
   suggested `internal/obs/otlp/otlphttp`; PLAN 7.1 says each adapter is a package under
   `internal/obs/`). The first full gate run went red in G3 on chunk 1's promoted adversarial
   tests `TestAdv_10_AliasedEntropyAndClock` and `TestAdv_10_ConcurrencyAndFloatingSyntax`
   (`internal/sim/adv_c01_promoted_test.go` and `agent_work/adversarial/c01-sim-kernel`): they
   walk every directory under `internal/obs` except ones named `obstest`, `csvflush`, `simtest`
   and refuse `net`, the wall clock, channels and `float64`. Both files are outside this chunk's
   paths (denied), so the runner moved to the shell's real-I/O layer, which is already on the race
   and bounded-channel lists. The adapter itself (the core with `Name`/`Export`) is still
   `internal/obs/otlp`. The import rules gained a deny line for the runner. Listed for Nick.

## Stated limits

- No TLS to the Collector (`https` refused at load).
- `other` is not monotonic when slots change, on both routes (tested).
- The Collector exposes a `_sum` of 0 for every histogram (the snapshot holds no sum; promtext omits it).
- The Collector adds labels: `job`, `instance`, `otel_scope_name`, `service_name`, `service_instance_id`, and `target_info`.
- A restart is a counter reset (new `startTimeUnixNano`).
- Drops lose gauge samples, never counter totals, while a later push succeeds.
- `obs.detail` off means no tenant labels on either route.
- One Prometheus should use one route (`run-up OTLP=1` starts only the obs-dev Prometheus).
- `obs.prom_tenant_max` and `obs.export_buckets` (PLAN 7.4) are not built; both adapters use the promtext defaults.
- The final CSV flush shows the push counters as of the final publish, not the final push's outcome.
- **A Collector outage never marks health `degraded`, however long it lasts** (consequence of
  Deviation 1, named by review 1): the push timeout is at most half the interval, so every failing
  push has ended before the next due publish, and the next snapshot supersedes it; the queue never
  fills from an outage alone, so no `queue_full` drop and no `degraded`. An outage shows only in
  `obs.otlp_push_failures` and `obs.otlp_snapshots_dropped{reason=superseded}`; health turns
  `degraded` only when the runner cannot keep up (queue full), a payload passes the byte caps, or
  after `Close`.
- Prometheus/CSV equality in the chain check is exact up to 2^53; a run with a larger value is
  rejected, not compared (Narrowed claims).
- The tenant fold saturates at the int64 bounds on both routes (it never wraps).
- A 200 answer counts as delivered whatever its body; a body that is not a JSON object is counted
  as garbage.
- The full-catalog Export costs about 1.2 ms when a push is due (0.7 ms otherwise) on the engine goroutine, every interval; the encode (≈10 ms) runs on the runner.

## Commands

```
go test -count=1 -timeout 10m ./internal/obs/otlp/... ./internal/obs/promtext/ ./internal/obs/catalog/ ./internal/config/ ./cmd/mini-gateway/
go test -count=1 -race -timeout 10m ./internal/obs/otlp/... ./internal/shell/
go test -count=1 -run 'TestOTLPLeavesTheSimulatedDataPathUntouched|TestCharging' ./test/e2e/
go test -count=1 -run 'Chain|Compare' ./test/e2e/ ./scripts/
go test -run XXX -bench ExportFullCatalog ./internal/obs/otlp/
go test ./internal/obs/otlp -run TestGolden -update          # regenerate the golden
MG_TIER_R=1 go test -count=1 -timeout 15m -run TestTierROTLP ./test/e2e/   # inside scripts/tier-r.sh normally
scripts/obs-chain.sh                                          # the chain check (Docker)
make obs-up && make obs-down
make run-up OTLP=1 && make run-down
agent_work/chunks/c15-otlp/gate/extra.sh
```
