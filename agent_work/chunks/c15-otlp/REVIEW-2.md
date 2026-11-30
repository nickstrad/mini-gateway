VERDICT: PASS

## Findings

None. All 7 round-1 findings and all 8 adversarial breaks are resolved (6 fixed, F1/F2 narrowed with fail-closed comparator per orchestrator decision), and all orchestrator decisions in `/root/briefs/zgateway-p2-c15-repair.md` were carried out.

## Round-2 checks

- **Merge (`4162315`) & catalog coverage with chunk 14:** `internal/shell/admin.go` keeps both `otlphttp` and `procsrc` imports and registers `procsrc.Source` in `wireObs()` before attaching adapters (`admin.go:17-18,40,66-76`). `internal/obs/catalog/testdata/base-registry.txt` was regenerated from main; `TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog` covers chunk 14's `process.*` metrics (confirmed by mutation M11); recorded `obs-chain/result.json` (`4ab1203`) verifies 593 gauges (585 + 8 `process.*`) equal between CSV and Prometheus.
- **(1) `Exporter.Close` cancelled-stop ordering and post-`Close` sends:** Correct by inspection on every interleaving (`internal/shell/otlphttp/otlphttp.go:157-214`, `internal/obs/otlp/otlp.go:253-309,450-474`). `e.once.Do` locks `e.mu`, runs `e.core.Close`, and when `stop.Err() != nil && !plant.ignoreStop` runs `e.core.Abort` (sets `aborted = true`, empties `queue`, caps `fly.deadline`) and `e.abort()` (cancels `runCtx`) before unlocking `e.mu` and closing `e.closing`. Any subsequent `Next` returns `ActExit` if `fly == nil`; if a push was already in flight before `Close`, `runCtx` is cancelled so `push` returns `Timeout`, `Done` clears `fly`, and the next `Next` returns `ActExit`; if the runner was mid-`ActEncode`, `Encoded` ignores the result because `Abort` emptied `queue`, and the next `Next` returns `ActExit`. Nothing can be sent after `Close` returns `nil` (`<-e.done` happens-after `run()` exits and `c.closed == true` rejects further `Export` calls) or `ErrStuck` (`c.aborted == true` prevents any new `ActSend`). `stop == nil` defaults to `context.Background()`. `Core.Close` drops any already-attempted/failed queued entry (`failed || attempts > 0`) as `DropClosed`, so `Close` never retries or waits on backoff/token timers.
- **(2) `extra.sh` path-rule exemption for `agent_work/adversarial/c15-otlp/`:** Cannot be widened by accident (`agent_work/chunks/c15-otlp/gate/extra.sh:57-65`). `adv=agent_work/adversarial/c15-otlp` contains no regex metacharacters, and both `grep -q "^$adv/"` and `grep -v "^$adv/"` require the trailing `/`. It exempts those paths only when `git merge-base --is-ancestor 0848231 "$tip"` and `git diff --quiet 0848231 "$tip" -- "$adv"` succeed. Verified by tampering checks T7–T9 below.
- **(3) Shared saturating tenant fold (`3c5f90b`):** `promtext.SatAdd` (`internal/obs/promtext/promtext.go:411-419`) is exact and overflow-free for all `(int64, int64)` pairs including `MaxInt64 + 1`, `MinInt64 + (-1)`, `MinInt64 + MinInt64`, and `MaxInt64 + MinInt64` (since `math.MinInt64 - math.MinInt64 == 0` in two's complement). Used in `Rebucket`, `Folder.Series` (counter/gauge `MergeSum`, histogram `Cum` and `Count`), and `ChainExpected`. `internal/obs/promtext` passes `TestConformance`, `TestGolden`, `TestAdv_8_HostileTenantCampaign`, `TestTheTenantFoldSaturatesInsteadOfWrapping`, and `TestSatAdd`; `internal/obs/otlp` passes `TestTheOTLPTenantFoldSaturatesLikePromtext`.
- **(4) Collector outage stated limit (accepted deviation 1):** Documented in `agent_work/chunks/c15-otlp/NOTES.md:558-564` under `## Stated limits` (and marked accepted open to Nick's veto at lines 407 and 525): states that a Collector outage of any length never marks health `degraded`, explains why (`PushTimeout <= interval/2` causes supersession before `QueueCap` fills), and names the metrics that make an outage visible (`obs.otlp_push_failures` and `obs.otlp_snapshots_dropped{reason=superseded}`).
- **(5) Comparator fail-closed rule above `2^53` and narrowed claims F1/F2:** `test/e2e/c15_compare.go:20,417-423` rejects any counter, gauge, or histogram `_bucket`/`_count` series where `e > 2^53`, `e < -2^53`, or `math.Abs(v) > 2^53` (including equal values above `2^53` and `±Inf`; `NaN` fails `v != float64(e)`). `_sum` is accepted only as `0` beside a matching `_count` for a declared histogram (`c15_compare.go:306-309,445-453`); zero-series exemption requires a declared histogram and declared labels (`c15_compare.go:232-267,437-440,462-466`). Narrowed claims F1 and F2 (and precise C3) are recorded consistently in `NOTES.md:493-503,565-566` and `ADVERSARIAL.md:26-34`.
- **Orchestrator decisions (a)–(d):** (a) Findings 1–7 all fixed with failing-before-fix tests; (b) deviations recorded with Nick-veto note and deviation 1's stated limit; (c) all 8 adversarial attacks resolved (`agent_work/adversarial/c15-otlp/` untouched since `0848231`, 90 pass / 0 fail / 3 F6 skips); (d) clean-clone F6 run (`make obs-up`, `make obs-down`, `make run-up OTLP=1`, `make run-down`, `scripts/obs-chain.sh`, 0 leftover Docker objects) recorded in `NOTES.md:457-470`.

## Mutation checks

All run in a scratch clone at `/tmp/zgw-c15-otlp-review2/repo` (removed afterwards; workspace `git status` clean):

- **T1–T6 — Round-1 tampering cases against `gate/hold.py`:** (T1) `checks[0].verdict = "fail"` under `status = "pass"`; (T2) `checks = []`; (T3) `tree_clean = false`; (T4) `commit = "HEAD"`; (T5) bogus `images.digests`; (T6) commit edit to `internal/obs/promtext/promtext.go` without re-running `obs-chain.sh` — **ALL 6 CAUGHT** (exit 1).
- **T7–T9 — `extra.sh` path-rule exemption tampering:** (T7) commit edit to `agent_work/adversarial/c15-otlp/STATE.md`; (T8) commit new file `agent_work/adversarial/c15-otlp-extra/x.txt`; (T9) commit edit to `agent_work/adversarial/c14-bench/STATE.md` — **ALL 3 CAUGHT** (exit 1).
- **M1a / M1b — Remove failed-entry drop in `Core.Close` (`otlp.go:459-461`):** **CAUGHT** by `TestCloseNeverRetriesNorWaitsOnABackoff` and `TestCloseDuringABackoffNeitherRetriesNorWaits` (both `tokens available` and `tokens spent`).
- **M2 — Remove `stop == nil` guard in `Exporter.Close` (`otlphttp.go:161-163`):** **CAUGHT** by `TestANilStopIsAPlainClose` (nil-pointer panic).
- **M3 — Delete queue byte cap loop (`otlp.go:341-344`):** **CAUGHT** by `TestTheQueueByteCapDropsTheOldestEncoded`.
- **M4a / M4b — Force `plantOTLPSyncSend = true` / disable `otlpAdapter` plant branch (`admin.go:222-227`):** **CAUGHT** by `TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs` and `TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing`, respectively.
- **M5b — Remove both `seq <= c.lastSeq` guards (`otlp.go:194-197,275-278`):** **CAUGHT** by `TestASequenceNotAboveTheLastDeliveredIsNeverSent`.
- **M6 — Remove `|| c.fly != nil` in `Core.Encoded` (`otlp.go:332`):** **CAUGHT** by `TestAnEncodingOfferedWhileAPushIsInFlightIsRefused`.
- **M7 — Replace `promtext.SatAdd` body with wrapping `a + b` (`promtext.go:411-419`):** **CAUGHT** by `TestTheTenantFoldSaturatesInsteadOfWrapping`, `TestSatAdd`, and `TestTheOTLPTenantFoldSaturatesLikePromtext`.
- **M8a / M8b — Remove `ChainExactLimit` (`2^53`) guard / revert `emptyHistogramSeries` to suffix check (`c15_compare.go:417-419,437`):** **BOTH CAUGHT** by `TestEveryChainRuleFailsOnAMutation`.
- **M9 — Revert `obs.otlp_interval` from `HighWaterDesc` to `GaugeDesc` (`self.go:119`):** **CAUGHT** by `TestTheOTLPIntervalAndLatencyMergeByMaxAcrossAFleet`.
- **M10 — Remove `trimmed[0] != '{'` guard in `ParseAnswer` (`otlphttp.go:330-332`):** **CAUGHT** by `TestAReplyThatIsNotAJSONObjectIsGarbage`.
- **M11 — Skip `obs.ComponentProcess` in `otlp.Job.Encode` (`encode.go:39`):** **CAUGHT** by `TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog`.

## Release It! checklist

- **Integration points:** Every outbound HTTP push to the Collector runs under a request context bounded by `PushTimeout = min(5s, interval/2)` covering dial, request write, response headers, and response body read; verified with hanging receiver (`synctest`), stalled request/response bodies, and `connect-only` plant.
- **Blocked threads:** No database connections touched; single OTLP runner goroutine exits before `Close` returns `nil` (bounded by `FinalPushBound` + `CloseSlack`); `Close` drops failed/backoff entries immediately (0 virtual time), handles `stop == nil`, and aborts before waking on an already-cancelled `stop`; shell goroutine count returns to 0.
- **Slow responses:** Slow or hanging Collector cut at `PushTimeout` (`failures{reason=deadline}`); `Export` on the engine goroutine never waits on the runner (verified with client statement + `sync-send` plant in `internal/shell/otlp_test.go`); `Close` bounds final push at `FinalPushBound = 2s` and interrupts on `stop`.
- **Cascading failures:** Collector outage is isolated from proxy data path (tier S bit-identical digests; A1 client statement unaffected); health is never `failed`, only `ok` or `degraded`, and the stated limit records that an outage shows in `obs.otlp_push_failures` and `obs.otlp_snapshots_dropped{reason=superseded}` without marking health `degraded`.
- **Chain reactions:** Not applicable to client traffic shedding because the OTLP adapter is off the request path and per-instance; a shared Collector outage does not touch client admission or pool budgets.
- **Dogpile:** Retries gated by token bucket (`RetryBurst = 2`, refill 1 per `interval`), exponential backoff capped at `min(5s, interval/2)`, full jitter seeded per `instance` id, and capped `Retry-After`; verified with `no-budget` and `no-jitter` plants.
- **Self-denial attacks:** Pushes happen at `obs.otlp.interval` with at most 1 push in flight; retries are token-bucketed, jittered by FNV-64a of instance id, and never outlive the next due push; stale sequences `<= lastSeq` are never sent.
- **Force multiplier:** Not applicable here because this chunk adds no adaptive feedback loop; backoff has floor `BackoffBase/2`, ceiling `min(MaxBackoff, interval/2)`, and hard retry token cap.
- **Unbalanced capacities:** Bounded queue (`QueueCap = 4`, `MaxQueueBytes = 4 MiB` enforced across queued entries and by refusing `Encoded` during a flight, tested with `SetQueueBytesCap` and `no-byte-cap` plant), bounded channels (`cap = 1`), and bounded response body read (`MaxResponseBytes = 64 KiB`).
- **Scaling effects:** Adapter is per-process with `service.instance.id`; tenant labels use `promtext.Folder` (`TenantMax = 32`, saturating fold via `SatAdd`); fleet merge uses each metric's registered rule (`obs.otlp_interval` and `obs.otlp_push_latency_last` now `HighWaterDesc` / `MergeMax`).
- **Users:** Per-tenant tracking bounded by `promtext.Folder` (`TenantMax = 32`, `EvictAfter = 60`, `Labelable` 64-byte/UTF-8 guard), with overflow folded saturatingly into `tenant="other"`.
- **Unbounded result sets:** Single encoded payload capped at `MaxPayloadBytes = 4 MiB` (`DropTooLarge`); Collector answer read capped via `io.LimitReader(..., MaxResponseBytes+1)` and validated as a JSON object (`ParseAnswer` counts non-objects, trailing bytes, malformed fields, and oversized bodies under `otlp_responses_garbage`).
- **Compounds:** Retry/backoff interacting with `Close` is now resolved (`Core.Close` drops attempted/failed entries immediately; `finish` never requeues while closing; `Exporter.Close` aborts atomically before waking on cancelled `stop`); `resp.Body.Close()` is deferred and `MaxConnsPerHost = 1`.

## Observability

- **Snapshot / self metrics:** 15 `obs.otlp_*` metrics declared in `internal/obs/self.go` (`obs.otlp_interval` and `obs.otlp_push_latency_last` now `HighWaterDesc` / `MergeMax`, verified in `internal/obs/otlp_merge_test.go` and regenerated `docs/csv-schema.md`), emitted on every publish and mapped across jsonstats, csvflush, promtext, logline, and OTLP.
- **Counters move:** Verified in `internal/obs/otlp` (including `repair_test.go`), `internal/shell/otlphttp` (including `repair_test.go`), `internal/shell/otlp_test.go`, `agent_work/adversarial/c15-otlp`, and recorded `obs-chain/result.json` (`4ab1203`, 45/45 checks).
- **Conservation:** Asserted after every step in `world.check()` (`otlp_test.go:264-285`) including in all new repair tests (`repair_test.go`), plus `QueueBytes <= cap` on the byte-cap path.
- **Coverage row & health:** Coverage row present in `NOTES.md:186-189`; health edge test passes; Collector outage operational consequence documented in `NOTES.md:558-564` with visibility metrics named.
- **Fuzz targets (PLAN 6.6):** None added in chunk 15.

## What I ran

- `go build ./... && go vet ./...` — pass.
- `gofmt -l` on all repaired Go files — clean.
- No-comments check on all repaired/new chunk-15 Go files — clean.
- `detlint` (153 files / 34 packages), `importlint` (580 files), `boundlint` (13 files / 3 packages), `paniccheck` (`internal`, `cmd`), `scripts/gen-docs.sh --check` — all pass.
- `go test -count=1 -timeout 3m ./internal/obs/otlp/... ./internal/obs/promtext/ ./internal/obs/catalog/ ./internal/obs/ ./internal/config/ ./cmd/mini-gateway/` — pass (22.18s, 3.79s, 0.19s, 3.97s, 0.74s, 0.38s).
- `go test -count=1 -timeout 2m -v ./internal/obs/promtext/` — pass (1.74s; `TestConformance`, `TestGolden`, `TestAdv_8_HostileTenantCampaign`, `TestTheTenantFoldSaturatesInsteadOfWrapping`, `TestSatAdd`, and all others pass).
- `go test -count=1 -race -timeout 3m ./internal/shell/otlphttp/...` — pass (2.42s).
- `go test -count=1 -race -timeout 3m -run 'TestPublishingKeepsItsCadence|TestTheShellPushesTheFinalSnapshotLast|TestShellCloseBounds|TestASecondSignal|TestCloseBeforeStart|TestTheAdapterIsAttached|TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs|TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing' ./internal/shell/` — pass (3.13s).
- `go test -count=1 -timeout 3m -run 'TestOTLPLeavesTheSimulatedDataPathUntouched|TestChargingTheReceiverDelayToTheEngineChangesTheDigests|TestTheChainComparator|TestEveryChainRule|TestTheFleetMerge|TestTheChainSQL|TestParsePromVector' ./test/e2e/` — pass (9.61s).
- `go test -count=1 -timeout 3m -run 'TestObsChain' ./scripts/` — pass (1.20s).
- `go test -count=1 -timeout 3m -v ./agent_work/adversarial/c15-otlp/...` — pass (11.36s; 90 pass, 0 fail, 3 skip for F6).
- `go test -count=1 -timeout 2m -run '^TestExportAllocatesOnlyTheSlotUpdateAndOneCopy$' -v ./internal/obs/otlp/` — pass (0.21s; 15 idle allocs, 261 due allocs vs bound 264).
- `agent_work/chunks/c15-otlp/gate/extra.sh` — pass (exit 0; 93 paths, commit `4ab12037b68292568e57fc804bef745e438b16fb` held, canaries caught).
- Scratch-copy tampering checks T1–T9 and code mutations M1a–M11 — all caught; scratch directory `/tmp/zgw-c15-otlp-review2` removed and `git status` verified clean.
- Not run per review brief: `scripts/gate.sh`, `scripts/sweep.sh`, `scripts/tier-r.sh`, `scripts/obs-chain.sh`, or any containers.
