# c15-otlp — Prose Pass Notes

## Run A — comments

### Packages commented

1. `internal/obs/otlp` (`bb1424f`): package doc comment, doc comments on all exported constants, errors, types, functions, methods, and test hooks (`otlp.go`, `encode.go`, `export_test.go`), inline comments on key invariants (off-engine export, per-publish slot updates, supersession and stale sequence rejection, in-flight encoding guard, retry overlap avoidance, no-retry shutdown, omitted resource/scope versions and histogram sum, offer-time timestamps), and one brief comment per test/benchmark function (`alloc_test.go`, `catalog_test.go`, `imports_test.go`, `otlp_test.go`, `repair_test.go`, `saturate_test.go`).
2. `internal/obs` (`1d6ba3b`): doc comments on OTLP self-metric constants, drop/failure indices, reason tables, `PushStats`, `PushReporter` (`self.go`), `promtext.Folder`, `NewFolder`, `Series`, `SatAdd`, and folder methods (`promtext/promtext.go`), `simrun.Options.Extra` (`simrun/simrun.go`), plus test comments (`otlp_merge_test.go`, `promtext/saturate_test.go`, `catalog/stability_test.go`).
3. `internal/shell/otlphttp` (`b2f0e2f`): package doc comment, doc comments on all exported constants, errors, types, functions, methods, and test hook (`otlphttp.go`, `decode.go`, `export_test.go`), inline comments on transport sizing, redirect refusal, lock scope, cancelled-stop abort ordering in `Close`, and bounded response reads (`MaxResponseBytes+1`), plus test comments (`otlphttp_test.go`, `repair_test.go`).
4. `internal/shell` and `cmd/mini-gateway` (`f963052`): doc comment on `TimeoutRows` (`contracts.go`), inline comments on shared `promtext.Config`, CSV-before-OTLP close order (`admin.go`), `PushNext` before final publish (`engine.go`), and `closeStop` store before `close(s.stop)` (`shell.go`), plus test comments (`internal/shell/otlp_test.go`, `cmd/mini-gateway/otlp_test.go`).
5. `internal/config` (`70dd34c`): doc comment on `OTLP` noting `omitzero` fingerprint preservation (`config.go`) and test comments (`otlp_test.go`).
6. `scripts` (`96a4197`): test comments in `scripts/c15_obs_chain_test.go`.
7. `test/e2e` (`62ed3dc`): doc comments on all exported constants, types, variables, and functions in `c15_chain.go` and `c15_compare.go`, inline comments on the 2^53 precision guard, Collector `_sum` check, and inclusive/exclusive bucket conversion, plus test comments in `c15_chain_test.go`, `c15_compare_test.go`, `c15_tierr_test.go`, and `c15_tiers_test.go`.

### Left out

- Small self-evident wiring diffs with no new exported identifiers or non-obvious invariants were left uncommented: `cmd/mini-gateway/main.go`, `internal/config/validate.go`, `internal/obs/simrun/wire.go`, `internal/shell/contracts_test.go`, `internal/shell/otlp_export_test.go`, and `test/e2e/realtier.go`.
- Book chapter, `book/manifest.json`, `docs/`, and `README.md` are deferred to Run B.

### Commands run

- `gofmt -l internal test cmd scripts` (empty output)
- `go build ./...` (exit 0)
- `go vet ./internal/... ./cmd/... ./test/...` (exit 0)
- `go test -count=1 -timeout 20m ./internal/obs/otlp/ ./internal/obs/promtext/ ./internal/shell/otlphttp/ ./internal/config/` (all 4 packages ok)
- `go test -count=1 -timeout 5m ./internal/obs/ ./internal/obs/catalog/` (ok)
- `go test -count=1 -timeout 2m ./cmd/mini-gateway/` (ok)
- `go test -count=1 -timeout 2m -run '^TestObsChain' ./scripts/` (ok, stubbed)
- `astdiff` (`tools/detlint/cmd/astdiff`) against pre-prose commit `83619e7` (clean: AST identical across all Go files)

## Run B — chapter and pages

### What was written

1. `book/chapters/15-otlp-exporter.md`, `book/manifest.json`, `book/index.md` (`70847e8`): wrote Chapter 15 ("Adding an exporter without touching a component"), set chapter 15 to `live` in `book/manifest.json`, and added chapter 15 to the live-chapters summary in `book/index.md`. Covered the mechanical no-component-changed checks (`imports.txt`, `TestOnlyTheRunnerTheShellCmdAndTestsImportNetHTTP`, `allowed-paths.txt`, `TestEveryBaseDeclarationIsUnchangedAndAdditionsAreUnderObs`), design choices and alternatives turned down, configuration (`obs.otlp.*`, `omitzero`), off-engine export and bounds, supersession and retry policy, hand-written OTLP/HTTP JSON encoding, HTTP runner and bounded shutdown, 15 `obs` self-metrics, the `deploy/obs-dev/` walkthrough and recorded `scripts/obs-chain.sh` result (45 of 45 checks), non-Docker test suites with real run outputs, and all stated limits.
2. `docs/knowledge/otlp-chain.md` and `README.md` (`19086cf`): rewrote `docs/knowledge/otlp-chain.md` in Clarity rewrite mode preserving every fact, constant, path, command, image version, and caveat; updated `README.md` with the Chunk 15 summary line, Chapter 15 in both live-chapter lists, `make obs-up` / `make obs-down` and `make run-up OTLP=1` under the local stack section, and `scripts/obs-chain.sh` under tests and tools.

### Claims narrowed or left out

- **Prometheus-vs-CSV equality narrowed to `|value| <= 2^53`:** stated as a software limit (Prometheus stores `float64` samples; `CompareChain` rejects any run with a larger magnitude on either side).
- **Collector outage vs. health:** stated explicitly as a limit that a Collector outage of any length does not flip `obs.CollectorRule()` to `degraded` because `PushTimeout <= interval/2` causes supersession before `QueueCap` fills, and supersession is counted rather than returned as an `Export` error; outages surface in `obs.otlp_push_failures` and `obs.otlp_snapshots_dropped{reason=superseded}`.
- **Histogram `_sum`:** stated precisely as exposed by the pinned Collector with value `0` beside each histogram's `_count` (the adapter sends no `sum`), checked by `CompareChain`.
- **Container commands not re-run:** per brief instructions, `make obs-up`, `make obs-down`, `make run-up OTLP=1`, `make run-down`, and `scripts/obs-chain.sh` were not started in this run; timings and outputs are quoted directly from the recorded clean-clone run in `NOTES.md` and the recorded chain run in `agent_work/chunks/c15-otlp/obs-chain/summary.md`.
- **No making-of prose:** review rounds, adversarial passes, repair rounds, and agent/seat history were omitted from the chapter and reader-facing pages.
- **No `.go` files changed:** left all Go source and test files untouched from Run A.

### Commands run

- `go test -v -count=1 -timeout 60s -run '^(TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog|TestExportAllocatesOnlyTheSlotUpdateAndOneCopy|TestTheOTLPTenantFoldSaturatesLikePromtext|TestCloseNeverRetriesNorWaitsOnABackoff|TestTheQueueByteCapDropsTheOldestEncoded|TestASequenceNotAboveTheLastDeliveredIsNeverSent|TestOnlyTheRunnerTheShellCmdAndTestsImportNetHTTP)$' ./internal/obs/otlp/` (pass, 20.022s)
- `go test -v -count=1 -timeout 60s -run '^(TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs|TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing)$' ./internal/shell/` (pass, 0.137s)
- `go test -v -count=1 -timeout 60s -run '^TestEveryBaseDeclarationIsUnchangedAndAdditionsAreUnderObs$' ./internal/obs/catalog/` (pass, 0.012s)
- `go test -v -count=1 -timeout 60s -run '^(TestEveryChainRuleFailsOnAMutation|TestOTLPLeavesTheSimulatedDataPathUntouched|TestChargingTheReceiverDelayToTheEngineChangesTheDigests)$' ./test/e2e/` (pass, 4.388s)
- `go test -v -count=1 -timeout 60s -run '^(TestCloseDuringABackoffNeitherRetriesNorWaits|TestAReplyThatIsNotAJSONObjectIsGarbage|TestAClosedStopStartsNoRequest|TestACancelledStopStartsNoRequestBehindAHangingOne)$' ./internal/shell/otlphttp/` (pass, 0.026s)
- `scripts/site.sh /tmp/opencode/c15-site` (built 34 pages; `book/15-otlp-exporter.html` built and listed in `pages.txt` and `book/index.html`)
- `gofmt -l internal test cmd scripts` (empty)
- `go build ./...` (exit 0)
- `go vet ./internal/... ./cmd/... ./test/...` (exit 0)
