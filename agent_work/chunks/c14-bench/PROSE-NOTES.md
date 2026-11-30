# Chunk 14 — prose pass notes

## Run A — comments

### Packages commented (comments only; zero code tokens changed)

1. `internal/randdist` (`1cd2118`): `randdist.go` (`ZipfWeightBits`, `ZipfWeights`, including precision and zero-tail caveat).
2. `internal/loadgen` (`fecebac`): `plan.go`, `tracker.go`, `tenants.go`, `calibrate.go`, `calibrate_test.go`, `shape.go`, `shape_test.go` — exported profiles, calibration config/evaluation, Zipf table, noisy schedule, storm shape, key shape, per-tenant snapshots, open-loop vs. closed-loop timing, single-statement-per-connection storm rule, and test doc comments.
3. `internal/loadgen/live` (`d7e8af6`): `live.go`, `calibrate.go`, `calibrate_test.go`, `storm.go`, `profiles_test.go` — closed-loop arm prefix, calibration schema/encoding/decoding, per-connection goroutine grouping in storm cycles, and test doc comments.
4. `cmd/loadgen` (`834a262`): `shape.go`, `bench_test.go` — explicit flag-override derivation comment and test doc comments.
5. `internal/shell`, `internal/shell/procsrc`, `cmd/mini-gateway`, and `internal/obs/simrun` (`5625b88`): `procsrc.go` (package doc and all exported identifiers), `fds.go`, `export_test.go`, `procsrc_test.go`, `internal/shell/process_test.go`, `cmd/mini-gateway/process_test.go`, and fixed detached doc comment on `internal/obs/simrun/registry_test.go`.
6. `internal/proxy` and `internal/pool` (`bec5106`): `internal/proxy/lease.go` (why `queueTouched()` runs before `Queued.Add(1)` so overflow evictions never peak above capacity), `internal/proxy/queued_peak_test.go`, and `internal/pool/pool_test.go` (updated doc comment for deterministic work-unit cost bound).
7. `test/bench/...` (`716d0c4`): `test/bench/gwarm/main.go` and `test/bench/benchrun/{main.go,cpu.go,gateway.go,spec.go,soak.go,benchrun_test.go}` — package docs, foreign-CPU and PID-retirement invariants, benchmark parameter rationale, soak CSV/tenant-rotation rationale, and test doc comments.
8. `test/analysis/bench` (`8bb418a`): `bench_test.go` and `obs_sql_test.go` — brief property doc comment on every test function.
9. `scripts` (`1268230`): `c14_bench_scripts_test.go` and `c14_scripts_test.go` — brief property doc comment on every test function.
10. `test/e2e` (`204dd22`): `c14_culprit.go`, `c14_level.go`, `c14_obs.go`, `c14_relay.go`, `c14_overload_test.go`, `c14_obs_test.go`, and updated stale doc comment on `c09_tierr_test.go` (`TestTierRFairNoisyNeighbour`).

### Left out

- Files with small, self-explanatory additions to existing functions and no new exported identifiers (`internal/loadgen/metrics.go`, `internal/loadgen/tracker_test.go`, `internal/loadgen/loadgentest/fake.go`, `cmd/loadgen/main.go`, `cmd/loadgen/main_test.go`, `internal/obs/metric.go`, `internal/obs/catalog/catalog.go`, `internal/shell/admin.go`, `cmd/mini-gateway/main.go`, `cmd/mini-gateway/catalog_test.go`, `internal/pool/model_test.go`, `scripts/c06a_report_scripts_test.go`, `test/e2e/realtier.go`, `test/e2e/tierr_test.go`) were left without redundant inline comments.
- No process-history terms (reviews, repairs, arbitration, agents) appear in any comment; tests whose identifiers contain `Arbitration` are commented strictly by the software property they verify.

### Commands run

- `gofmt -l internal test cmd scripts` (empty)
- `go build ./...` (exit 0)
- `go vet ./internal/... ./cmd/... ./test/...` (exit 0)
- `go test -count=1 -timeout 20m ./internal/randdist/ ./internal/loadgen/ ./internal/shell/procsrc/ ./cmd/loadgen/` (all 4 packages `ok`)
- `git diff a38232b..HEAD` filtered for non-comment lines (0 non-comment lines across 43 `.go` files)
