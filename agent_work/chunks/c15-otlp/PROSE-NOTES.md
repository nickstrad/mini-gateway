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
