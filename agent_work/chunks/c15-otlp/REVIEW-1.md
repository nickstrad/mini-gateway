VERDICT: FAIL

## Findings

1. **MAJOR** — `agent_work/chunks/c15-otlp/gate/extra.sh:56-74` — The G10 chain-check result hold allows both stale results and hand-edited failing results to pass.
   - **What is wrong:** (a) `chain_paths` (line 69) omits `internal/obs/promtext` (directly imported by `internal/obs/otlp` for `Folder`, `Series`, `Rebucket`, `Bounds`, `FamilyName`), `internal/obs/self.go`, `internal/obs/merge.go`, `internal/obs/csvflush`, `test/e2e/realtier.go`, and `test/e2e/realenv.go`. (b) The Python check (lines 56–66) validates only `status == "pass"`, `images.refs` (copied from `images.lock`, not `images.digests` from `docker image inspect`), and `r["commit"]` as any git rev. It ignores `tree_clean`, `schema`/`version`, `checks` (length and per-check `verdict`), `images.digests`, and whether `commit` is a 40-hex SHA.
   - **How I know:** Reproduced in a scratch clone (`/tmp/zgw-c15-otlp-review1/repo`): all six tampering/staleness cases exited 0 under `extra.sh` — (1) setting `checks[0].verdict = "fail"` with `status = "pass"`; (2) setting `checks = []` with `status = "pass"`; (3) setting `tree_clean = false`; (4) setting `commit = "HEAD"` and modifying `internal/obs/otlp/otlp.go` (`chain result HEAD held`); (5) replacing `images.digests` with `["bogus@sha256:0000"]`; (6) editing and committing `internal/obs/promtext/promtext.go` without re-running `scripts/obs-chain.sh`.
   - **What a fix must achieve:** `extra.sh` must require `schema == "mini-gateway/obs-chain-result"`, `version == 1`, `tree_clean is True`, `commit` matching `^[0-9a-f]{40}$`, `checks` non-empty with every entry having `verdict == "pass"` and no `problems`, `images.digests` matching the `@sha256:` digests of `deploy/obs-dev/images.lock`, and `chain_paths` covering `internal/obs/promtext`, `internal/obs/self.go`, `internal/obs/merge.go`, `internal/obs/csvflush`, `test/e2e/realtier.go`, and `test/e2e/realenv.go`, with negative canaries in `extra.sh` (or `scripts/c15_obs_chain_test.go`) proving each tampering/staleness class fails.

2. **MAJOR** — `internal/obs/otlp/otlp.go:268-286,439-451` and `internal/shell/otlphttp/otlphttp.go:161-176` — `Close` can retry a failed snapshot or sleep 2 s idle during a backoff wait, and `Close(cancelledStop)` wakes the runner before aborting.
   - **What is wrong:** (a) `Core.Close` drops entries only while `len(c.queue) > 1`, leaving a single failed entry (`e.failed == true`, `e.attempts >= 1`) queued. In `Core.Next` while `c.closing` is true, if `e.retryAt < c.closeBy` the core waits and issues a **retry** during `Close` (contradicting NOTES.md Deviation 4: "Final push: one attempt (no retries while closing)"); if retry tokens are exhausted or `e.retryAt >= c.closeBy`, `Next` returns `ActWait{Until: c.closeBy}` and `Close` sits idle for the entire 2 s `FinalPushBound` before dropping as `DropClosed`. `TestCloseEndsABackoffWaitAndItsTimer` passed an already-cancelled `ctx`, so it never tested `Close(context.Background())` during a backoff wait. (b) In `Exporter.Close(stop)`, `e.once.Do` calls `e.core.Close` and `close(e.closing)` (lines 161–166) before checking `stop.Err() != nil` and calling `e.abortNow()` (lines 174–175). When `stop` is already cancelled on entry, `close(e.closing)` can wake `e.run()` to encode and start an HTTP request before `e.abortNow()` runs. (Also `stop == nil` panics on `stop.Done()` at line 171.)
   - **How I know:** Code inspection plus scratch reproducer `TestReproCloseRetriesAndWaitsIdleDuringBackoff`: after attempt 1 failed (`Transport`) and `Core.Close(now)` ran, `Next` returned `ActWait` until `182738054` ns and then `ActSend` with `retries=1`; after exhausting the 2-token burst and calling `Core.Close`, `Next` returned `ActWait` for the full `2s` (`FinalPushBound`).
   - **What a fix must achieve:** `Core.Close` drops any already-attempted/failed entry (`e.failed || e.attempts > 0`) as `DropClosed` so `Close` never retries or waits on backoff/token timers; `Exporter.Close(stop)` guards `stop == nil` and checks `stop.Err() != nil` inside `e.once.Do`, calling `e.core.Abort` and `e.abort()` before `close(e.closing)` so no request can start when `stop` is already cancelled. Add synctest tests for `Close(context.Background())` during backoff (tokens available and tokens spent) and `Close(cancelledCtx)` with a queued snapshot.

3. **MAJOR** — `internal/obs/otlp/otlp.go:330-333` — The multi-entry queue byte cap (`MaxQueueBytes`) is untested; removing it passes every test.
   - **What is wrong:** `for c.bytes() > MaxQueueBytes && len(c.queue) > 1 { c.drop(0, obs.DropQueueFull); c.pending = true }` is never exercised by any test. `TestACapSmallerThanThePayloadDropsTheFirstPush` tests only the single-payload `payloadCap` (`DropTooLarge`).
   - **How I know:** Mutation M2 in scratch copy: deleted lines 330–333 of `internal/obs/otlp/otlp.go` and ran `go test -count=1 ./internal/obs/otlp/... ./internal/shell/otlphttp/... ./internal/shell/` — all packages passed.
   - **What a fix must achieve:** Add a test (via a test-only queue-byte cap knob in `export_test.go` or multi-snapshot payloads) asserting that exceeding the queue byte cap evicts oldest encoded entries (`DropQueueFull`), keeps `QueueBytes <= cap`, preserves conservation, and surfaces `ErrDropped` on the next `Export`, plus a negative check/plant that fails if the cap loop is removed.

4. **MAJOR** — `internal/shell/otlp_test.go:69-97` and `internal/shell/otlphttp/otlphttp_test.go:141-159` — Claim A1's shell test omits the required client-statement check and its `sync-send` arm.
   - **What is wrong:** Brief claim A1 requires: *"Shell test: under synctest, a receiver that accepts and never answers; the engine keeps publishing at every publish interval and serves a client statement in the same virtual time as the control. Arm: plant 'Export sends synchronously' → the publish count stops advancing and the statement's reply is late; the test fails."* `TestPublishingKeepsItsCadenceWhileTheReceiverHangs` verifies only publish count (`31 == 31`) with no client statement and never runs with `otlphttp.SetPlant("sync-send")` (exported in `internal/shell/otlphttp/export_test.go:25` but unused outside `otlphttp`).
   - **How I know:** Read `internal/shell/otlp_test.go:69-97` and grepped `SetPlant` across the repository.
   - **What a fix must achieve:** Drive a client statement through the shell under `synctest` beside the hanging receiver, assert equal virtual reply time and publish count to the control, and assert that `otlphttp.SetPlant("sync-send")` makes that shell check fail (publish count stalls and statement reply is late).

5. **MINOR** — `internal/obs/otlp/otlp.go:143,198,268-297,368` — `Core` records `c.lastSeq` on delivery but never enforces `seq > c.lastSeq` on send.
   - **What is wrong:** Delivering `Seq = 5` and then calling `Export` with `Seq = 3` queues and sends `Seq = 3` after `5`. Safe under `obs.Collector` (whose `Seq` is strictly monotonic), so this does not break production or tier S/R, but `Core` itself does not enforce its stated invariant.
   - **How I know:** Scratch reproducer `TestReproOlderSeqSentAfterNewerDelivered` produced `sent seqs=[5 3] lastDelivered=5`.
   - **What a fix must achieve:** Drop any snapshot with `seq <= c.lastSeq` as `DropSuperseded` in `Export` (or before `ActSend` in `Next`) and add a unit test.

6. **MINOR** — `test/e2e/c15_compare.go:268-283,392-402` — `CompareChain`'s join silently ignores an undeclared zero-valued `mg_*_count` or `mg_*_bucket` series in Prometheus.
   - **What is wrong:** `kindOfKey` classifies keys not in `exp` solely by `_bucket`/`_count` suffix without consulting `in.Registry`, so line 397 (`if v == 0 && kindOfKey(k, exp) == obs.KindHistogram`) skips undeclared zero histogram series instead of failing closed.
   - **How I know:** Scratch reproducer `TestReproUndeclaredZeroHistPassesJoin` appended `mg_bogus_undeclared_count = 0` to `in.Prom` and `CompareChain` reported `[]` failing checks.
   - **What a fix must achieve:** Exempt a zero `_bucket`/`_count` series only when its base family is a declared `obs.KindHistogram` in `in.Registry`, and add a mutation case to `TestEveryChainRuleFailsOnAMutation`.

7. **MINOR** — `internal/obs/self.go:99-100,118-119` — `obs.otlp_interval` and `obs.otlp_push_latency_last` are declared with `GaugeDesc` (`MergeSum`) while `PushStats.add` merges them with `max`.
   - **What is wrong:** On a 3-instance fleet, `obs.Merge` and `FleetProm` sum `otlp_interval` (3 s for a 1 s interval) and sum `otlp_push_latency_last` instead of taking the max. Both sides agree because both follow the registry's merge rule, so no test fails.
   - **How I know:** Read `internal/obs/self.go:99-100,118-119` and `docs/csv-schema.md:438,441`.
   - **What a fix must achieve:** Declare both with `HighWaterDesc` (`MergeMax`) and regenerate `docs/csv-schema.md` (or record `sum` as intentional).

## Deviations assessment

1. **Superseded not an Export error (NOTES.md Deviation 1):** The builder's analysis of D11 is mathematically correct — D3 (newer snapshot supersedes failing older one) and "superseded is an Export error" cannot coexist with "outage < `QueueCap × interval` does not touch health". However, note the operational consequence for Nick: because `PushTimeout = min(5s, interval/2) <= interval/2` and every failing push is superseded at the next interval, a Collector outage of *any* duration never fills `QueueCap = 4` and therefore never triggers `queue_full` or `degraded` health (only runner starvation, `too_large`/byte-cap drops, or `Close` do). Acceptable as a policy choice for Nick, provided this consequence is stated explicitly in `Stated limits`.
2. **Snapshot offer timestamp instead of send timestamp (Deviation 2):** Technically sound and strictly better than send time (retried snapshots keep their observation time and never regress or claim to be newer). Accept.
3. **Final push one attempt, 2 s bound, second signal (Deviation 3):** Sensible policy for a fresh final snapshot, but the implementation has Finding #2 (a failed entry in queue still retries or waits 2 s idle during `Close`, and `Close(cancelledCtx)` wakes the runner before aborting). Needs fix.
4. **Runner at `internal/shell/otlphttp` (Deviation 4):** Verified `internal/sim/adv_c01_promoted_test.go:295-301` walks `internal/obs` excluding only `simtest`, `obstest`, `csvflush`, and `internal/sim/` is denied. Placing the I/O runner in `internal/shell/otlphttp` (covered by `race-packages.txt`, `shell-packages.txt`, and `imports.txt` deny rules) while keeping the det-linted core in `internal/obs/otlp` is justified. Accept (for Nick's sign-off).
5. **Three extra paths in `allowed-paths.txt` (Deviation 5):** Verified `internal/shell/contracts_test.go`, `docs/fleet-guarantees.md`, `test/e2e/testdata/obs-chain/` (plus `internal/shell/otlphttp/`) are all necessary and touch no component. Accept.
6. **`obs.prom_tenant_max` and `obs.export_buckets` not built (Deviation 6):** Explicitly decided by brief D6 and recorded in NOTES.md. Accept.

## Mutation checks

All run in a scratch clone at `/tmp/zgw-c15-otlp-review1/repo` (original worktree untouched):

- **M1 — Inline `Encode()` inside `otlp.Core.Export`:** CAUGHT by `TestExportAllocatesOnlyTheSlotUpdateAndOneCopy`.
- **M2 — Delete `for c.bytes() > MaxQueueBytes && len(c.queue) > 1` in `otlp.go:330-333`:** **SURVIVED** — all tests in `./internal/obs/otlp/...`, `./internal/shell/otlphttp/...`, and `./internal/shell/` passed (Finding #3).
- **M3 — Requeue failing in-flight push at tail of queue instead of dropping superseded (`otlp.go:382`):** CAUGHT by `TestNothingOlderThanTheLastDeliveredIsSent`.
- **M4a — Strip `_total` suffix in `otlp.MetricName` (`encode.go:17`):** CAUGHT by `TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog`.
- **M4b — Drop `mode` label in `appendPoint` (`encode.go:82`):** CAUGHT by `TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog`.
- **M5 — Mark HTTP 429 non-retryable in `classify` (`otlp.go:404`):** CAUGHT by `TestEachResultClass/429`.
- **M6 — Ignore `stop.Done()` in `otlphttp.Exporter.Close` (`otlphttp.go:171`):** CAUGHT by `TestTheFinalPushIsBoundedAndASecondSignalEndsIt/stop` and `TestASecondSignalEndsTheFinalPushAtOnce`.
- **M7a–M7f — Tamper with or stale `agent_work/chunks/c15-otlp/obs-chain/result.json` (`checks[0].verdict="fail"`, `checks=[]`, `tree_clean=false`, `commit="HEAD"` + edit `otlp.go`, corrupt `images.digests`, commit edit to `internal/obs/promtext/promtext.go`):** **ALL 6 SURVIVED** `agent_work/chunks/c15-otlp/gate/extra.sh` (Finding #1).

## Release It! checklist

- **Integration points:** Every outbound HTTP push to the Collector runs under a request context bounded by `PushTimeout = min(5s, interval/2)` covering connect, request body write, response headers, and response body read; tested with hanging receiver (`synctest`), stalled request body (`net.Pipe`), and stalled response body (`httptest`), with `connect-only` plant.
- **Blocked threads:** No database connections touched; the single OTLP runner goroutine exits before `Close` returns (bounded by `FinalPushBound` + `CloseSlack`), `Close` stops timers, and shell goroutine gauge returns to 0 (`TestPublishingKeepsItsCadenceWhileTheReceiverHangs`, `TestASecondSignalEndsTheFinalPushAtOnce`); however Finding #2 shows `Close` can wait 2 s idle or retry when called during a backoff wait.
- **Slow responses:** A slow or hanging Collector is cut at `PushTimeout` and counted under `failures{reason=deadline}`; `Export` on the engine goroutine never waits on the runner; `Close` bounds the final push at `FinalPushBound = 2s` and interrupts on `stop`.
- **Cascading failures:** Collector outage is isolated from the proxy data path (tier S bit-identical digests across 8 scripted receivers × 5+5 seeds; tier R exact statement counts); health is never `failed`, only `ok` or `degraded` (noting Deviation 1's consequence that a Collector outage never trips `queue_full`).
- **Chain reactions:** Not applicable to client traffic shedding because the OTLP adapter is off the request path and per-instance; a shared Collector outage affects each instance's telemetry independently without touching client admission or pool budgets.
- **Dogpile:** Retries are gated by a token bucket (`RetryBurst = 2`, refill 1 per `interval`), exponential backoff from 250 ms to `min(5s, interval/2)`, full jitter seeded per `instance` id, and capped `Retry-After`; tested across instances (`TestBackoffIsPinnedForASeedAndDiffersBetweenInstances`) and with `no-budget` / `no-jitter` plants.
- **Self-denial attacks:** Pushes happen at `obs.otlp.interval` (at most 1 in flight); retries are token-bucketed, jittered by FNV-64a of instance id, and never outlive the next due push (`TestNoRetryOutlivesTheNextDuePush`).
- **Force multiplier:** Not applicable here because this chunk adds no adaptive feedback loop; backoff has floor `BackoffBase/2`, ceiling `min(MaxBackoff, interval/2)`, and hard retry token cap.
- **Unbalanced capacities:** Bounded queue (`QueueCap = 4` snapshots, `MaxQueueBytes = 4 MiB`), drop-oldest on full, bounded wake/signal channels (`cap = 1`), bounded response body read (`MaxResponseBytes = 64 KiB`); Finding #3 notes `MaxQueueBytes` multi-entry eviction is untested.
- **Scaling effects:** Adapter is per-process with `service.instance.id`; tenant labels use `promtext.Folder` (bounded by `TenantMax = 32`), `reason` labels use fixed enums; fleet merge uses each metric's registered rule (minor Finding #7 on `otlp_interval` / `otlp_push_latency_last` merge rule).
- **Users:** Per-tenant tracking is bounded by `promtext.Folder` (`TenantMax = 32`, `EvictAfter = 60`, `Labelable` 64-byte/UTF-8 guard), with overflow folded into `tenant="other"`.
- **Unbounded result sets:** Single encoded payload capped at `MaxPayloadBytes = 4 MiB` (dropped unsent as `too_large`, tested from first push); Collector answer read capped via `io.LimitReader(..., MaxResponseBytes+1)` (64 KiB + 1) and counted as `garbage` when truncated or non-JSON (`TestAHugeAnswerIsReadOnlyUpToTheCap` + `whole-body` plant).
- **Compounds:** A retry path during shutdown meets `Close` when a failed snapshot sits in backoff (`Core.Close` fails to drop it, causing a retry during `Close` or a 2 s idle wait; Finding #2). No retry path can leak goroutines or connections because `resp.Body.Close()` is deferred and `MaxConnsPerHost = 1`.

## Observability

- **Snapshot / self metrics:** 15 `obs.otlp_*` metrics declared in `internal/obs/self.go` (`PushReporter` / `PushStats`), emitted on every publish with fixed `reason` rows, documented in regenerated `docs/csv-schema.md`, and mapped across jsonstats, csvflush, promtext, logline, and OTLP itself.
- **Counters move:** Verified in core unit tests (`otlp_test.go`), runner tests (`otlphttp_test.go`), tier S scripted receivers (`c15_tiers_test.go`), and tier R (`c15_tierr_test.go`, read-only verified; not run against containers due to concurrent gate).
- **Conservation:** Asserted after every step in `world.check()` (`otlp_test.go:264-285`): `Offered == Delivered + sum(Dropped) + Rejected + QueueDepth + InFlight`, `Pushes >= Retries`, `InFlight <= 1`, `QueueDepth <= QueueCap`, and monotonic non-decreasing counters.
- **Coverage row & health:** Coverage row present in `agent_work/chunks/c15-otlp/NOTES.md:186-189`; health edge test `TestHealthIsDegradedExactlyWhileSnapshotsAreLost` (`ooooddoo`) passes.
- **Fuzz targets (PLAN 6.6):** None added in chunk 15 (no finding).

## What I ran

- `go build ./... && go vet ./...` — pass.
- `gofmt -l` on all chunk 15 Go paths — clean.
- `detlint` (150 files / 34 packages), `importlint` (536 files), `boundlint` (11 files / 2 packages), `paniccheck` (all chunk 15 packages), `scripts/gen-docs.sh --check` — all pass.
- `go test -count=1 -timeout 5m ./internal/obs/otlp/... ./internal/obs/promtext/ ./internal/obs/catalog/ ./internal/config/ ./cmd/mini-gateway/` — pass (20.73s, 3.23s, 0.26s, 0.65s, 0.32s).
- `go test -count=1 -race -timeout 5m ./internal/shell/otlphttp/...` — pass (2.46s).
- `go test -count=1 -race -timeout 5m -run 'TestPublishingKeepsItsCadence|TestTheShellPushesTheFinalSnapshotLast|TestShellCloseBounds|TestASecondSignal|TestCloseBeforeStart|TestTheAdapterIsAttached' ./internal/shell/` — pass (1.42s).
- `go test -count=1 -timeout 5m ./internal/obs/ ./internal/obs/csvflush/ ./internal/obs/jsonstats/ ./internal/obs/logline/` — pass (1.71s, 1.99s, 0.06s, 0.03s).
- `go test -count=1 -timeout 5m -run 'TestOTLPLeavesTheSimulatedDataPathUntouched|TestChargingTheReceiverDelayToTheEngineChangesTheDigests|TestTheChainComparator|TestEveryChainRule|TestTheFleetMerge|TestTheChainSQL|TestParsePromVector' ./test/e2e/` — pass (4.39s).
- `go test -count=1 -timeout 5m -run 'TestObsChain' ./scripts/` — pass (1.88s).
- `go test -count=1 -timeout 2m -run '^TestExportAllocatesOnlyTheSlotUpdateAndOneCopy$' -v ./internal/obs/otlp/` — pass (0.19s; 15 idle allocs, 169 due allocs vs bound 172).
- `agent_work/chunks/c15-otlp/gate/extra.sh` — pass (exit 0; 84 paths, commit `64b88224...`, canaries caught).
- Scratch-copy extra Tier S seeds (`101..105` × 8 scripts) — pass (2.99s).
- Scratch-copy mutations M1–M7f and bug reproducers (`TestReproCloseRetriesAndWaitsIdleDuringBackoff`, `TestReproOlderSeqSentAfterNewerDelivered`, `TestReproUndeclaredZeroHistPassesJoin`) — results above; scratch dir `/tmp/zgw-c15-otlp-review1` removed and `git status` verified clean.
- Not run per review brief (concurrent landing gate on host): `scripts/gate.sh`, `scripts/sweep.sh`, `scripts/tier-r.sh`, `scripts/obs-chain.sh`, or any Docker containers.
