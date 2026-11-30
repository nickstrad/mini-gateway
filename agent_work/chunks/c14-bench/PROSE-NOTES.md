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

## Run B — chapter and pages

### Written and committed

1. `book/chapters/14-benchmarks-and-trade-offs.md`, `book/manifest.json`, `book/index.md` (`01822e2`): Chapter 14 ("How much to trust these numbers", status set to `live` in `book/manifest.json`, and `book/index.md` updated to list Chapters 1 through 14 live). Covers all five parts required by `PLAN.md` section 11 (what Apollo-lite keeps, what it gives up, what that costs, the per-headline confidence table with A/A floors beside every timed ratio, and how a reader can raise confidence), short real code excerpts (`internal/loadgen/plan.go`, `test/analysis/bench/sql/views.sql`), real command outputs, and stated limits. Every number is taken directly from `agent_work/chunks/c14-bench/evidence/EVIDENCE.csv` with its conditions and verdict; all 19 relative links verified against `git ls-files`.
2. `README.md` (`13454d7`): Added Chunk 14 to the landed-chunks list, added Chapter 14 to the live-chapters links, added the `## Proof` section (`make test`, `make chaos`, `make bench`, plus the headline table with conditions and verdicts linked to Chapter 14 and `EVIDENCE.md`), replaced the stale `make bench` "not built yet" line, and refreshed stale counts/lists in `## Running tests and tools` (`docs/fleet-guarantees.md`, `scripts/soak.sh`, `scripts/race-long.sh`, `make chaos`, `scripts/fuzz.sh`). All 62 relative links verified against `git ls-files`.
3. `docs/knowledge/bench-method.md` (`abe1946`): Rewritten in Clarity's rewrite mode preserving every fact, number, path, command, and caveat while tightening phrasing and removing process-history references.

### Claims narrowed or left out for lack of evidence

- **Zipf coalescing latency (`b2z`):** Written as `no difference` on all four timed comparisons (`off` was 6% faster at p50 and 9% faster at p99; `relaxed` 7% / 16% below `strict`, all inside margins); latency gain explicitly stated as **not shown** at 12% open-loop load, with carried single closed-loop tier R runs labelled `inconclusive`.
- **Hot-key burst shape (`b2h`):** Explicitly distinguished as three waves of 100 over 100 connections (`300 / 4 / 8` reads) rather than Chapter 11's single burst of 1,000 clients (`1000 / 2 / 1` simulated; `1000 / 1 / 1` single tier R run).
- **Headline 1 ratios and direct count (`b1`):** Direct arm reported as 196 connected / 304 refused (driver's `pg_stat_activity` sampler holds 1 of 197 non-reserved slots); `clients / pool = 31.25` marked `derived`, and the spec's `19x` and `~15x` figures explicitly labelled `model`, not measured results.
- **Client TLS (`b4`, `b4s`) and database-leg TLS:** Client steady-state and closed-loop storm results reported as `no difference` against declared margins (noting the +32% / +45% storm cost inside margins); database-leg TLS (`tls.db_leg.not_measured`) explicitly reported as **not measured**.
- **Three-instance fleet benchmark arm:** Explicitly reported as **not measured** (`fleet.bench.three_instance_arm.not_measured`); carried tier S and single-run tier R exact counts clearly labelled as carried.
- **Sustained overload engine queue gauge (`b5`):** Kept the `against` verdict (`257` of `256` on all 12 recorded runs, `33` of `32` pre-fix tier R) beside the admission queue's `256` of `256` (`no difference`), explaining the `internal/proxy/lease.go` ordering bug and the post-fix single tier R verification (`32` of `32`, `no difference`) without pretending the main campaign was re-run.
- **Histogram relative-error bound:** Narrowed to samples inside `[1 µs, 60 s]` (`obs.Histogram` clamps outside that range, and `01-validity.sql` rejects runs with clamped samples via `latency-out-of-range`).
- **Clean-clone `make bench`:** Narrowed to what was actually executed (`make test` and `make chaos` green from fresh clones; `make bench` green from a fresh clone for `BENCH_ONLY=b4 BENCH_REPS=11`; full 264-run campaign report taken over the reduced archive).
- **Time to degraded:** Scoped to `docker stop` (refused-connection path, 171 ms); `docker pause` explicitly stated as not measured.
- **Calibration throughput:** Explicitly marked `inconclusive` / low confidence and used only as a scenario scale, never as a headline throughput claim.
- **Chapter 15 (OTLP exporter):** Not referenced as existing.
- **No `.go` files edited** in Run B.

### Commands run

- `PATH="/usr/local/go/bin:$PATH" go test -count=1 -timeout 2m -v -run '^(TestEveryOpenLoopProfileShowsABlockedSendInLatencyAndNotInLatencyFromSend|TestTheStormIsClosedLoopAndMeasuresFromTheCycleStart|TestCalibrationFindsTheServersCapacityWithinOneStep|TestTheZipfTableSharesAreExactAgainstTheDeclaredExponent)$' ./internal/loadgen` (`ok`, 0.266s)
- `PATH="/usr/local/go/bin:$PATH" go test -count=1 -timeout 5m -v -run '^(TestAnAAPairGivesNoDifference|TestAPlantedDifferenceAboveTheMarginIsFound|TestADifferenceBelowTheFloorIsInconclusiveAndTheFloorCanaryMissesIt|TestAThrottledRunIsRejectedAndTheLateCanaryMissesIt|TestALoadBoundBreachIsRejected|TestAConfigurationThatDidNotTakeEffectIsRejected)$' ./test/analysis/bench` (`ok`, 30.891s)
- `scripts/site.sh /tmp/opencode/site-c14` (built 33 pages; verified `book/14-benchmarks-and-trade-offs.html` built and linked in `book/index.html`; scratch directory removed)
- `PATH="/usr/local/go/bin:$PATH" gofmt -l internal test cmd` (empty)
- `PATH="/usr/local/go/bin:$PATH" go build ./...` (exit 0)
- `BENCH_REPORT` on unpacked `main.tar.gz` timed out at the tool's 120s default; summary lines in Chapter 14 were read directly from the committed `agent_work/chunks/c14-bench/campaign/report.txt` and scratch directory removed.
