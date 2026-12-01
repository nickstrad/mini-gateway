VERDICT: FAIL

Commands found: 200; ran ok: 116; failed: 7; not run whole: 76; could not run: 1.

Numbers checked: 145 assertion groups; matched: 127; contradicted: 9; no source found: 9.

Scope: README.md, book/index.md, all 17 chapter files, docs/index.md. Checked detached HEAD dc0499c6317e9021810f1b2f2a36b44cb9a4b3f9 on 2026-11-30. This is a report, not a patch.

Counting and execution conventions:

- Command totals count occurrences, including repeated instructions; identical invocations share a recorded execution. Bare tool references that require omitted arguments and mentions of `go test` as a tool are listed separately, not executed as malformed instructions. Shell transcript output, Go/SQL examples and subcommand fragments are not shell commands. Placeholder values were instantiated, not interpreted literally as redirection/pipes.
- Numerical totals count **assertion groups**, not digit tokens: a complete table row, paragraph of related measurements, formula or transcript is one group. Every value in the group is covered; a mixed group is split when an individual value is contradicted or unsupported. Chapter numbers, filename digits, SQLSTATE names and incidental test-run elapsed times are not counted as measured claims. The ledger below makes this unit explicit; it is not a claim of 145 individual numeric literals.
- Added explicit Go `-timeout` (generally5m, or kept the displayed shorter timeout) and outer process timeouts (usually360s). Scratch paths were relocated under `/tmp/c16-check/`; stack project names and ports were isolated. No tracked file was edited. A DuckDB spill directory temporarily appeared as untracked `.tmp/`; it was moved to scratch and removed. Site dependencies/output were put in scratch, not the checkout.
- `ran ok` includes an intentionally demonstrated error when the documented error was reproduced. `failed` includes a successful process whose advertised stable output is false. A dependent command with missing output from a time-bounded long replay is `could not run`, not a book defect. The full CI/gate write modes were checked without writing their hardcoded outputs into this report-only worktree.
- Historical counts are compared with the relevant chunk's recorded evidence/historical tree, not today's larger repository. Historical real-time measurements are not declared false merely because this shared VM produces different timings today. Repository notes are accepted evidence as the brief permits; “no source found” means the exact recorded result was not located outside the book.

## Findings

1. **The early CSV recipes scan the finished repository's whole assertion inventory and fail.**

   - `book/chapters/03-observability-spine.md:135`: `scripts/csv-assert.sh /tmp/c03-runs`, shown as 5 SQL files / 0 failures.
   - `book/chapters/04-wire-sessions.md:156`: `scripts/csv-assert.sh /tmp/c04-wire-runs | tail -n 5`, shown as 61 SQL file / 0 failures.
   - `book/chapters/05-classifier.md:157` and `:164`: the corresponding head/tail commands over `/tmp/c05-all-runs`, shown as 65 SQL files / 0 failures.

   Ran each chapter's preceding Go flush command successfully, then its assertion script over that output (scratch prefix only changed). Root mode now sees143 scenario assertion directories. Actual summaries: **5 SQL/139 failures**, **62 SQL/120 failures**, **65 SQL/118 failures**; underlying script exit1 in all three cases. Example failure: `scenario admission-anti-bloat has SQL files but no run`. The missing later scenarios were not created by these early-chapter commands. A final `tail` can conceal the failing status without `pipefail`; it does not make the displayed success transcript true. Smallest correction: pass each generated scenario directory with its matching explicit SQL glob, as chapters11/12 already do, or use the subset-aware story report. Update the output accordingly; do not simply change zero to139 and call it success.

2. **The deterministic admission reproduction command fails its committed-table diff.** `book/chapters/08-admission-queues.md:121`: `scripts/admission-head-to-head.sh --check`, followed by “the head-to-head table is reproduced exactly”. Ran it: **exit1**, `the table differs from test/analysis/admission-head-to-head/head-to-head.md`. At chapter line134 / committed table line8, the2× `control-law` row advertises **187.7ms p99,221.25ms maximum,104 rule sheds**; the current deterministic run gives **177.21ms,209.72ms,103**. Other eleven rows and the remaining fields of that row matched. Smallest correction: reconcile the current deterministic behavior with the committed baseline, then regenerate the committed table and this row (or fix the regression if the old behavior was intended). These are simulator results, not wall-clock timing noise.

3. **The coalescer's fleet bound drops strict-mode amplification.** `book/chapters/11-coalescer.md:336`: “at most N reads per burst”. Its source, `docs/fleet-guarantees.md:11`, explicitly bounds strict joins at **2N**, relaxed joins at **N**, inside one flight lifetime; the three-instance recorded case is6strict/3relaxed. Regeneration check and the displayed fleet suite passed. Smallest correction: “at most N reads with relaxed joins, or2N with strict joins, for a burst inside one flight's lifetime.”

4. **Fleet merged-row count is stale.** `book/chapters/13-fleet-and-drain.md:204`: “1,200 merged rows match SQL”. `docs/fleet-guarantees.md:18`, expressly named as this table's source, says **1224 merged rows**. `scripts/gen-docs.sh --check` passed. Smallest correction: replace1,200 with1,224. The nearby drain-off13cuts is correct: the live deterministic output has5client cuts plus8engine cuts, as the generator sums them.

5. **The README attributes loadgen's status to make.** `README.md:35`: `make load RATE=100 DURATION=30s PROFILE=simple|errors SEED=<n>` “Exits3 with a SHORTFALL line”. Instantiated `PROFILE=errors SEED=1` after successful `make run-up`:3000completed,3late, achieved99.9/s of100/s; printed `SHORTFALL` and `make: *** [Makefile:82: load] Error 3`, but the shell received **make exit2**. Smallest correction: “loadgen exits3; make exits2 when the recipe fails.” No failure is inferred from a shared-host SHORTFALL itself.

6. **The TLS-off configuration transcript has an obsolete fingerprint.** `book/chapters/06-walking-skeleton.md:208–209`: `/tmp/mini-gateway -config /tmp/mg-example-off.json -check` displays `4a827a9f43a1174e`. Built the binary and copied current `internal/config/testdata/example.json`, changing only `client_tls.mode` to `off` as instructed. Actual exit0: `fingerprint a30e7ea3a498b267`. Fingerprinting is computed from the normalized configuration (`internal/config/build.go:94`), not the scratch filename. Smallest correction: update the shown fingerprint. The preceding intentionally invalid TLS-required example still behaves as described.

7. **The campaign setup-load figure disagrees with its primary metadata.** `book/chapters/14-benchmarks-and-trade-offs.md:73`: “host load2.2 at setup”. Extracted `agent_work/chunks/c14-bench/campaign/main.tar.gz`; `main/campaign.json:7` records `load_at_setup: "2.59 2.76 2.65"`. NOTES records an approximate2.2 at start, but that is not the named setup measurement. Smallest correction: use “one-minute load2.59 at setup”, or identify the separate observation as an approximate start value. The264/263/1run counts and invalid-run details match the evidence.

8. **Some historical timing rows have no retained supporting result.** Chapter3's prose500× microbenchmark column and associated per-publish/flush memory measurements (`:251–258`), plus chapter8's77.6ms/335.5ms live served-wait maxima (`:190`), were not found in their notes, reviews, gate records or repository-wide numerical searches. Different historical benchmark runs exist, and PROSE-NOTES lists the500× commands, but it does not retain those results. This is missing provenance, not proof the numbers are false. Smallest correction: retain the original output if available; otherwise rerun, commit the new measured record and update those cells. Full value list below.

## Execution caveats, not additional contradictions

- `book/chapters/09-fairness.md:227` failed on its first live run:99/100quiet requests succeeded, p99=518.310218ms versus147.060362ms alone; the test requires>99%. After the other checker jobs ended, a fresh run passed:100/100,55.887134ms versus67.593284ms alone,932flooder successes/34442sheds. Counted as ran ok after confirmation, with the first failure retained here. This supports a shared-host timing sensitivity caveat; it does not disprove the separately sourced historical56.77/50.92ms result.
- The chapter14 archive report was stopped by its outer360s deadline after calibration and input, provenance, interleaving, generator/proxy, arm and overload checks succeeded. It had not written EVIDENCE.csv, so the following diff could not be completed. No claim of a byte-identical regenerated evidence pack is made. Numerical comparisons used the committed pack and campaign metadata directly.
- The three-seed chapter6a subset sweep passed12runs. The live observability chain passed45checks in70s. The documented full benchmark, all-scenario sweep, timed fuzz, extended race and soak campaigns were not repeated whole; details are attached to each command below.

## Commands by file

### README.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 14 | `make report` | ran ok | Instantiated RUNS with scratch dev/sweep output; report exit0; default sweep branch not run whole |
| 15 | `scripts/tier-r.sh` | not run whole | Full script uses30m test timeout; syntax/flags read; displayed pool/session/fairness/retry live suites run separately |
| 15 | `make chaos` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 15 | `make run-up` | ran ok | Isolated dev project/free loopback ports; exit 0, readiness and scrape/push checks passed |
| 15 | `scripts/obs-chain.sh` | ran ok | Isolated live chain: exit 0, all45checks passed (70s) |
| 15 | `make bench` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 16 | `make site` | ran ok | make target dry-run; identical site script to scratch using pinned Markdown wheel:35pages, exit0 |
| 16 | `scripts/site.sh` | ran ok | make target dry-run; identical site script to scratch using pinned Markdown wheel:35pages, exit0 |
| 21 | `go build -o /tmp/mini-gateway ./cmd/mini-gateway` | ran ok | check 9: exit 0 (7.4s) |
| 23 | `go run ./cmd/mini-gateway -verifier -password example-pw` | ran ok | check 10: exit 0 (1.5s) |
| 25 | `/tmp/mini-gateway -config <file> -check` | ran ok | Instantiated <file> with current TLS-off sample; exit 0 |
| 27 | `/tmp/mini-gateway -config <file>` | ran ok | Instantiated by dev-stack launcher with isolated dev config; ready, served requests, graceful shutdown |
| 33 | `make run-up` | ran ok | Isolated dev project/free loopback ports; exit 0, readiness and scrape/push checks passed |
| 34 | `make obs-up` | ran ok | Isolated Collector/Prometheus project and free ports; exit 0 |
| 34 | `make obs-down` | ran ok | Isolated Collector/Prometheus project and free ports; exit 0 |
| 35 | `make load RATE=100 DURATION=30s PROFILE=simple\|errors SEED=<n>` | failed | Errors profile/seed1: 3000 completed, 3 late, loadgen3/make2. README exit claim fails; chapter permits SHORTFALL. |
| 35 | `go run ./cmd/loadgen -plan 10 -seed 7 -profile errors` | ran ok | check 15: exit 0 (1.8s) |
| 36 | `make run-down` | ran ok | Exit 0; own projects/processes removed; CSV retained until audit cleanup |
| 37 | `make report RUNS=<dir...>` | ran ok | Instantiated RUNS with scratch dev/sweep output; report exit0; default sweep branch not run whole |
| 37 | `make report SEEDS=3` | not run whole | Whole default scenario sweep long; target dry-run and 4-scenario3-seed sweep+report passed |
| 38 | `go run ./cmd/mgctl -admin 127.0.0.1:56433 <subcommand>` | ran ok | Instantiated health subcommand against isolated admin port: exit 0 |
| 65 | `make test` | not run whole | Gate/CI targets dry-run and scripts parsed; hardcoded repo GATE_OUT plus go mod tidy conflict with report-only brief; targeted suites and all-package compile/list passed |
| 65 | `make ci` | not run whole | Gate/CI targets dry-run and scripts parsed; hardcoded repo GATE_OUT plus go mod tidy conflict with report-only brief; targeted suites and all-package compile/list passed |
| 65 | `scripts/ci-fast.sh` | not run whole | Gate/CI targets dry-run and scripts parsed; hardcoded repo GATE_OUT plus go mod tidy conflict with report-only brief; targeted suites and all-package compile/list passed |
| 66 | `make chaos` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 67 | `make bench` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 67 | `scripts/bench.sh` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 67 | `BENCH_REPORT=<dir> scripts/bench.sh` | not run whole | Help passed; archive report attempted for 360s, then timeout124 after input/provenance/interleave/generator/arms/overload checks passed |
| 71 | `go test -count=1 ./...` | not run whole | Full suite long; compiled/listed every package with -timeout 3m -list .; all displayed targeted suites separately run |
| 72 | `go test -race -count=1 ./internal/shell/... ./internal/config/...` | ran ok | check 31: exit 0 (25.0s) |
| 72 | `scripts/race-long.sh` | not run whole | Long repeated race campaign; --help parses; documented shell/config race command passed |
| 73 | `CHAOS_SEEDS=3 CHAOS_TIER_R=0 scripts/chaos.sh` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 73 | `make chaos` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 74 | `scripts/fuzz-plant.sh` | not run whole | Whole mutation campaign writes testdata/fuzz; read-only brief: bash-n and seed-mode suites, including expected retry plant failure, checked |
| 75 | `go run ./cmd/mgsim list` | ran ok | check 36: exit 0 (1.8s) |
| 75 | `go run ./cmd/mgsim run <scenario> -seed N [-trace]` | ran ok | Instantiated echo-reset, seed7, -trace: exit 0;48-byte trace format and stable digests match |
| 76 | `scripts/gen-docs.sh --check` | ran ok | Exit 0; all generated references current |
| 77 | `scripts/tier-r.sh` | not run whole | Full script uses30m test timeout; syntax/flags read; displayed pool/session/fairness/retry live suites run separately |
| 78 | `scripts/obs-chain.sh` | ran ok | Isolated live chain: exit 0, all45checks passed (70s) |
| 79 | `scripts/sweep.sh [-seeds N] [-run REGEXP]` | not run whole | Long all-scenario sweep; --help parses; displayed short4-scenario/3-seed sweep passed12runs |
| 80 | `scripts/fuzz.sh` | not run whole | Timed24-target campaign not run whole; script/env controls inspected, bash-n passed, all included fuzz seed-mode tests passed |
| 81 | `scripts/soak.sh` | not run whole | Long duration; --help parses and script bounds inspected; historical soak evidence checked |
| 82 | `make site` | ran ok | make target dry-run; identical site script to scratch using pinned Markdown wheel:35pages, exit0 |
| 82 | `scripts/site.sh` | ran ok | make target dry-run; identical site script to scratch using pinned Markdown wheel:35pages, exit0 |

### book/index.md

No complete shell command lines.

### book/chapters/00-preface.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 47 | `make test` | not run whole | Gate/CI targets dry-run and scripts parsed; hardcoded repo GATE_OUT plus go mod tidy conflict with report-only brief; targeted suites and all-package compile/list passed |
| 47 | `go test -count=1 ./...` | not run whole | Full suite long; compiled/listed every package with -timeout 3m -list .; all displayed targeted suites separately run |
| 47 | `go run ./cmd/mgsim list` | ran ok | check 36: exit 0 (1.8s) |
| 48 | `make report` | ran ok | Instantiated RUNS with scratch dev/sweep output; report exit0; default sweep branch not run whole |
| 49 | `scripts/tier-r.sh` | not run whole | Full script uses30m test timeout; syntax/flags read; displayed pool/session/fairness/retry live suites run separately |
| 49 | `make chaos` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 49 | `make run-up` | ran ok | Isolated dev project/free loopback ports; exit 0, readiness and scrape/push checks passed |
| 49 | `make load` | ran ok | Simple profile40/s5sseed11: 200 completed/0 errors, exit 0 (bare make load represented by this short setting) |
| 49 | `make run-down` | ran ok | Exit 0; own projects/processes removed; CSV retained until audit cleanup |
| 49 | `scripts/obs-chain.sh` | ran ok | Isolated live chain: exit 0, all45checks passed (70s) |
| 49 | `make bench` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 50 | `make site` | ran ok | make target dry-run; identical site script to scratch using pinned Markdown wheel:35pages, exit0 |
| 50 | `scripts/site.sh` | ran ok | make target dry-run; identical site script to scratch using pinned Markdown wheel:35pages, exit0 |

### book/chapters/01-simulator-kernel.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 205 | `go run ./cmd/mgsim list` | ran ok | check 36: exit 0 (1.8s) |
| 218 | `go run ./cmd/mgsim run echo-reset -seed 7` | ran ok | check 61: exit 0 (0.3s) |
| 254 | `go test -v ./internal/sim/simtoy -run '^TestPlantedBugCaughtAndShrunk$'` | ran ok | check 62: exit 0 (1.8s) |
| 262 | `scripts/fuzz.sh` | not run whole | Timed24-target campaign not run whole; script/env controls inspected, bash-n passed, all included fuzz seed-mode tests passed |
| 263 | `scripts/sweep.sh` | not run whole | Long all-scenario sweep; --help parses; displayed short4-scenario/3-seed sweep passed12runs |
| 290 | `go test -count=1 -v ./internal/sim/simtoy -run 'PlantedBugMinimised\|ShrunkScenario\|WorkloadSizes'` | ran ok | check 65: exit 0 (0.9s) |
| 303 | `scripts/fuzz.sh` | not run whole | Timed24-target campaign not run whole; script/env controls inspected, bash-n passed, all included fuzz seed-mode tests passed |
| 303 | `scripts/gate.sh` | not run whole | Gate/CI targets dry-run and scripts parsed; hardcoded repo GATE_OUT plus go mod tidy conflict with report-only brief; targeted suites and all-package compile/list passed |
| 311 | `scripts/fuzz.sh` | not run whole | Timed24-target campaign not run whole; script/env controls inspected, bash-n passed, all included fuzz seed-mode tests passed |
| 311 | `scripts/gate.sh` | not run whole | Gate/CI targets dry-run and scripts parsed; hardcoded repo GATE_OUT plus go mod tidy conflict with report-only brief; targeted suites and all-package compile/list passed |

### book/chapters/02-simulated-world.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 14 | `scripts/tier-r.sh` | not run whole | Full script uses30m test timeout; syntax/flags read; displayed pool/session/fairness/retry live suites run separately |
| 31 | `go mod tidy` | not run whole | Read-only equivalent go mod tidy -diff passed; no module-file changes needed |
| 146 | `go test -v -count=1 ./internal/sim/workload -run '^(TestLatencyIsMeasuredFromIntendedSendTime\|TestZipfSharesMatchTheCalculation\|TestPoissonInterArrivalMean)$'` | ran ok | check 72: exit 0 (2.0s) |
| 198 | `go run ./cmd/mgsim list` | ran ok | check 36: exit 0 (1.8s) |
| 212 | `go run ./cmd/mgsim run direct-reconnect-burst -seed 7` | ran ok | check 74: exit 0 (0.6s) |
| 254 | `scripts/tier-r.sh` | not run whole | Full script uses30m test timeout; syntax/flags read; displayed pool/session/fairness/retry live suites run separately |
| 256 | `scripts/tier-r.sh` | not run whole | Full script uses30m test timeout; syntax/flags read; displayed pool/session/fairness/retry live suites run separately |
| 277 | `scripts/tier-r.sh` | not run whole | Full script uses30m test timeout; syntax/flags read; displayed pool/session/fairness/retry live suites run separately |

### book/chapters/03-observability-spine.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 13 | `scripts/gen-docs.sh` | not run whole | Write mode would edit repo; used --check (exit 0) instead under report-only brief |
| 132 | `RUN_DIR=/tmp/c03-runs go test -count=1 -run '^TestScenarioFlush$' ./internal/obs/simrun -seed=1` | ran ok | check 83: exit 0 (16.0s) |
| 135 | `scripts/csv-assert.sh /tmp/c03-runs` | failed | Underlying exit 1: 5 SQL, 139 missing-scenario failures |
| 271 | `scripts/gen-docs.sh --check` | ran ok | Exit 0; all generated references current |

### book/chapters/04-wire-sessions.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 153 | `RUN_DIR=/tmp/c04-wire-runs go test -count=1 -run '^(TestScenarioFlush\|TestScenarioWireFlush)$' ./internal/obs/simrun -seed=1` | ran ok | check 90: exit 0 (23.0s) |
| 156 | `scripts/csv-assert.sh /tmp/c04-wire-runs \| tail -n 5` | failed | 62 SQL, 120 failures; tail hides underlying exit 1 unless pipefail |
| 201 | `go test -v -count=1 ./internal/pgwire -run '^(TestBytesSentEarlyAfterAnAcceptedTLSRequest\|TestWrongPasswordAndUnknownUserLookAlike\|TestPlantedEarlyBytesBugFailsTheSmuggleScenario\|TestCycleTrackerStreamsManyRowsWithoutBuffering\|TestScramRFC7677ServerSide\|TestScramRFC7677ClientSide)$'` | ran ok | check 92: exit 0 (3.6s) |
| 225 | `scripts/tier-r.sh` | not run whole | Full script uses30m test timeout; syntax/flags read; displayed pool/session/fairness/retry live suites run separately |

### book/chapters/05-classifier.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 154 | `RUN_DIR=/tmp/c05-all-runs go test -count=1 -run '^(TestScenarioFlush\|TestScenarioWireFlush\|TestScenarioClassifierFlush)$' ./internal/obs/simrun -seed=1` | ran ok | check 95: exit 0 (39.3s) |
| 157 | `scripts/csv-assert.sh /tmp/c05-all-runs \| head -n 5` | failed | 65 SQL, 118 failures; shown pipeline output does not match |
| 164 | `scripts/csv-assert.sh /tmp/c05-all-runs \| tail -n 1` | failed | 65 SQL, 118 failures; shown pipeline output does not match |
| 177 | `go test -count=1 -v -run '^(TestSafeShapeTable\|TestSafeShapePropertyFitsAgreesWithTheReferenceChecker\|TestSafeShapeCanaryWithoutTheAlphabetCheckThePropertyFails\|TestSafeShapeRecogniserReferencesNothingFromTheLexerOrClassifier\|TestSafeShapeAllocatesNothing\|TestClassifierCorpus\|TestClassifierTempWordsRejectOnlyWhereATemporaryObjectIsMade\|TestClassifierPlantedSetForwardableIsCaught\|TestClassifierMemoryIsBounded\|TestLexOperatorRunsGrowLinearly\|TestClassifierSpanKeywordChecksGrowLinearly\|TestClassifierWorkGrowsLinearly)$' ./internal/pgwire` | ran ok | check 98: exit 0 (15.3s) |
| 239 | `scripts/gen-docs.sh --check` | ran ok | Exit 0; all generated references current |
| 243 | `scripts/counted-growth.sh` | ran ok | Unfiltered generator exit 0; named PASS lines present (grep display filter does not change computation) |
| 246 | `scripts/counted-growth.sh \| grep -E '^(NOTE:\|=== RUN\|--- PASS:\|PASS\|ok)'` | ran ok | Unfiltered generator exit 0; named PASS lines present (grep display filter does not change computation) |

### book/chapters/06-walking-skeleton.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 14 | `make chaos` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 127 | `go test -count=1 -v -run '^(TestCanary\|TestAblation\|TestShrunk\|TestResultsThroughTheProxyEqualDirectOnEveryPinnedSeed)' ./test/e2e` | ran ok | check 104: exit 0 (57.2s) |
| 172 | `go test ./internal/shell/...` | ran ok | shell-only: exit 0; -timeout 3m |
| 183 | `go build -o /tmp/mini-gateway ./cmd/mini-gateway` | ran ok | check 9: exit 0 (7.4s) |
| 184 | `/tmp/mini-gateway -help` | ran ok | Built scratch binary: exit 0; documented options present |
| 196 | `go run ./cmd/mini-gateway -verifier -password example-pw` | ran ok | check 10: exit 0 (1.5s) |
| 203 | `go run ./cmd/mini-gateway -config internal/config/testdata/example.json -check` | ran ok | check 109: exit 1 (1.4s); expected invalid-TLS config, underlying program exit 2 (go run exits 1) |
| 208 | `/tmp/mini-gateway -config /tmp/mg-example-off.json -check` | failed | Exit 0 but stable fingerprint differs: a30e7ea3a498b267 |
| 214 | `make chaos` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 220 | `make chaos` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 220 | `scripts/chaos.sh` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 223 | `CHAOS_SEEDS=3 CHAOS_TIER_R=0 RUN_DIR=/tmp/c06-prose-chaos scripts/chaos.sh` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 255 | `scripts/fuzz-plant.sh` | not run whole | Whole mutation campaign writes testdata/fuzz; read-only brief: bash-n and seed-mode suites, including expected retry plant failure, checked |
| 258 | `scripts/fuzz-plant.sh` | not run whole | Whole mutation campaign writes testdata/fuzz; read-only brief: bash-n and seed-mode suites, including expected retry plant failure, checked |

### book/chapters/06a-operator-tools.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 9 | `make run-up` | ran ok | Isolated dev project/free loopback ports; exit 0, readiness and scrape/push checks passed |
| 9 | `make load` | ran ok | Simple profile40/s5sseed11: 200 completed/0 errors, exit 0 (bare make load represented by this short setting) |
| 9 | `make run-down` | ran ok | Exit 0; own projects/processes removed; CSV retained until audit cleanup |
| 10 | `scripts/sweep.sh` | not run whole | Long all-scenario sweep; --help parses; displayed short4-scenario/3-seed sweep passed12runs |
| 10 | `scripts/chaos.sh` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 60 | `go run ./cmd/loadgen -plan 6 -seed 7 -profile errors` | ran ok | check 124: exit 0 (0.7s) |
| 109 | `go run ./cmd/mgctl config check internal/config/testdata/example.json` | ran ok | check 125: exit 1 (1.2s); expected invalid-TLS config, underlying program exit 2 (go run exits 1) |
| 114 | `go run ./cmd/mgctl verifier -password example-pw` | ran ok | check 126: exit 0 (0.7s) |
| 141 | `MGCTL_TRANSCRIPT=... go test -count=1 -run '^TestMgctlSeededModelAgainstTheSimulatedGateway$' ./test/e2e` | ran ok | check 127: exit 0 (20.1s) |
| 206 | `make run-up` | ran ok | Isolated dev project/free loopback ports; exit 0, readiness and scrape/push checks passed |
| 206 | `make load` | ran ok | Simple profile40/s5sseed11: 200 completed/0 errors, exit 0 (bare make load represented by this short setting) |
| 206 | `make run-down` | ran ok | Exit 0; own projects/processes removed; CSV retained until audit cleanup |
| 209 | `make run-up` | ran ok | Isolated dev project/free loopback ports; exit 0, readiness and scrape/push checks passed |
| 210 | `make load RATE=100 DURATION=30s PROFILE=errors SEED=1` | ran ok | Errors profile/seed1: 3000 completed, 3 late, loadgen3/make2. README exit claim fails; chapter permits SHORTFALL. |
| 210 | `make run-down` | ran ok | Exit 0; own projects/processes removed; CSV retained until audit cleanup |
| 210 | `make report RUNS=/tmp/mg-dev/load` | ran ok | Instantiated RUNS with scratch dev/sweep output; report exit0; default sweep branch not run whole |
| 210 | `docker compose down -v --remove-orphans` | ran ok | Executed by make run-down with the isolated project and explicit compose file; exit0 |
| 216 | `scripts/sweep.sh` | not run whole | Long all-scenario sweep; --help parses; displayed short4-scenario/3-seed sweep passed12runs |
| 216 | `scripts/chaos.sh` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 219 | `RUN_DIR=/tmp/c06a-prose-sweep scripts/sweep.sh -seeds 3 -run '^TestScenarioE2E$/^(e2e-results\|e2e-queue-full\|e2e-reject-list\|e2e-reset-error)$'` | ran ok | Exit0;4scenarios×3seeds=12runs,0failures; report exit0 |
| 228 | `scripts/report.sh <dir...>` | ran ok | Instantiated RUNS with scratch dev/sweep output; report exit0; default sweep branch not run whole |
| 228 | `make report RUNS=...` | ran ok | Instantiated RUNS with scratch dev/sweep output; report exit0; default sweep branch not run whole |
| 228 | `make report SEEDS=N` | not run whole | Whole default scenario sweep long; target dry-run and 4-scenario3-seed sweep+report passed |
| 257 | `scripts/report.sh test/analysis/report/testdata/load-errors` | ran ok | Fixture report exit0; verdict/shape checked |
| 292 | `make run-up` | ran ok | Isolated dev project/free loopback ports; exit 0, readiness and scrape/push checks passed |
| 292 | `make load RATE=40 DURATION=5s PROFILE=simple SEED=11` | ran ok | Simple profile40/s5sseed11: 200 completed/0 errors, exit 0 (bare make load represented by this short setting) |
| 292 | `make run-down` | ran ok | Exit 0; own projects/processes removed; CSV retained until audit cleanup |
| 296 | `git ls-files` | ran ok | Exit 0; tracked-path inventory read |
| 297 | `scripts/tier-r.sh` | not run whole | Full script uses30m test timeout; syntax/flags read; displayed pool/session/fairness/retry live suites run separately |
| 310 | `scripts/chaos.sh` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 310 | `scripts/sweep.sh` | not run whole | Long all-scenario sweep; --help parses; displayed short4-scenario/3-seed sweep passed12runs |

### book/chapters/07-pool.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 8 | `MG_TIER_R=1 go test -count=1 -v -run '^TestTierRPoolHeadline' ./test/e2e` | ran ok | check 160: exit 0 (25.8s) |
| 88 | `MG_TIER_R=1 go test -count=1 -v -run '^TestTierRPoolSessionState' ./test/e2e` | ran ok | check 161: exit 0 (31.9s) |
| 121 | `go test -count=1 -v -run '^(TestAblationNightTrickle\|TestNightTrickleEachRemedy)' ./test/e2e` | ran ok | check 162: exit 0 (8.5s) |
| 216 | `scripts/fuzz-plant.sh` | not run whole | Whole mutation campaign writes testdata/fuzz; read-only brief: bash-n and seed-mode suites, including expected retry plant failure, checked |
| 221 | `go test -count=1 -v -run '^(TestCanaryPool\|TestCanaryJoin\|TestAblationColdStart\|TestAblationRestart\|TestPathFault)' ./test/e2e` | ran ok | check 164: exit 0 (6.8s) |

### book/chapters/08-admission-queues.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 121 | `scripts/admission-head-to-head.sh --check` | failed | Exit 1; 2x control-law row differs: 177.21/209.72 ms and 103 rule sheds |
| 162 | `go test -count=1 -v -run '^(TestFirstBurst\|TestCanary\|TestLIFO\|TestFolly\|TestControlLaw)' ./internal/admission` | ran ok | check 168: exit 0 (6.1s) |
| 183 | `scripts/fuzz-plant.sh` | not run whole | Whole mutation campaign writes testdata/fuzz; read-only brief: bash-n and seed-mode suites, including expected retry plant failure, checked |

### book/chapters/09-fairness.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 150 | `go test -count=1 -v -run '^(TestFairDispatcher\|TestRoundingRemainders\|TestTheLastLease\|TestATenantAtItsShare\|TestTheShareBoundsNewLends\|TestCanaryNo\|TestCanaryUnpop\|TestPlantedUnpop)' ./internal/admission` | ran ok | check 170: exit 0 (11.4s) |
| 179 | `scripts/fuzz-plant.sh` | not run whole | Whole mutation campaign writes testdata/fuzz; read-only brief: bash-n and seed-mode suites, including expected retry plant failure, checked |
| 188 | `go test -count=1 -v -run '^(TestScenarioFairNoisyNeighbour$\|TestScenarioFairNoisyNeighbourAblation$\|TestScenarioFairNarrowed\|TestScenarioFairHeldTransactions$\|TestScenarioFairManyTenants$\|TestCanaryFair)' ./test/e2e -seed=1` | ran ok | check 172: exit 0 (82.8s) |
| 227 | `MG_TIER_R=1 go test -count=1 -v -run '^TestTierRFairNoisyNeighbour$' ./test/e2e` | ran ok | First run failed 99/100 quiet successes; fresh rerun passed 100/100. See execution caveat. |

### book/chapters/10-adaptive-limit.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 170 | `go test -count=1 -timeout 2m -v -run '^(TestLimitLatencyStep\|TestLimitEqualityCases\|TestLimitPlantsAreCaught\|TestLimitIsTheSame\|TestGateWindowBound\|TestGateBurstAfterAQuietHour\|TestGateExpiredStates\|TestGateCapRefusesNewcomers\|TestGatePlantsAreCaught)' ./internal/admission` | ran ok | check 174: exit 0 (6.0s) |
| 198 | `scripts/fuzz-plant.sh` | not run whole | Whole mutation campaign writes testdata/fuzz; read-only brief: bash-n and seed-mode suites, including expected retry plant failure, checked |
| 207 | `go test -count=1 -timeout 5m -v -run '^(TestScenarioLimitNoisyNeighbourBackendStall$\|TestScenarioLimitFallsOnTheStallAndRecoversAfterIt$\|TestScenarioLimitUnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval$\|TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff$\|TestCanaryLimitPlantsFailTheStallScenario$)' ./test/e2e -seed=1` | ran ok | check 176: exit 0 (68.4s) |

### book/chapters/11-coalescer.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 193 | `go test -count=1 -v ./internal/coalesce ./internal/obs/coalsrc` | ran ok | check 177: exit 0 (2.8s) |
| 239 | `scripts/fuzz-plant.sh` | not run whole | Whole mutation campaign writes testdata/fuzz; read-only brief: bash-n and seed-mode suites, including expected retry plant failure, checked |
| 250 | `MG_C11_HEAVY=1 go test -count=1 -v -run '^TestCoalesceHotKeyNumbers$' ./test/e2e` | ran ok | check 179: exit 0 (13.9s) |
| 264 | `RUN_DIR=/tmp/opencode/c11-prose-run MG_C11_HEAVY=1 DST_SEEDS=1 go test -count=1 -v      -run '^TestScenarioCoalesce/coalesce-(hot-key-strict\|hot-key-relaxed\|read-your-write-strict\|read-your-write-relaxed\|cancel-99-strict\|vanish-all-strict\|shared-error-strict\|caps-strict\|hot-key-weighted-strict\|hot-key-retry-strict)$'      ./test/e2e -seed=1` | ran ok | check 180: exit 0 (49.9s) |
| 281 | `scripts/csv-assert.sh /tmp/opencode/c11-prose-run/coalesce-hot-key-strict test/analysis/coalesce-hot-key-strict/*.sql` | ran ok | Explicit SQL mode: exit 0, 1 SQL file / 0 failures |

### book/chapters/12-retry-policy.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 170 | `scripts/gen-docs.sh` | not run whole | Write mode would edit repo; used --check (exit 0) instead under report-only brief |
| 183 | `go test -count=1 -v ./internal/retry ./internal/obs/retrysrc` | ran ok | check 183: exit 0 (2.6s) |
| 235 | `MG_FUZZ_PLANT=retry-withdraw-first go test -count=1 -run '^FuzzRetryOps$' ./internal/retry` | ran ok | Expected failure reproduced: FuzzRetryOps/seed#2, withdrew 10 tenths for 0 retries; exit 1 |
| 257 | `RUN_DIR=/tmp/opencode/c12-prose-run go test -count=1 -v      -run '^(TestScenarioRetry$\|TestCanaryRetry\|TestScenarioRetryStormTwoTenantsOfUnequalWeight$\|TestScenarioRetryRerunsKillRowsAndResultsWithThePolicyOn$)'      ./test/e2e -seed=1` | ran ok | check 185: exit 0 (23.4s) |
| 292 | `scripts/csv-assert.sh /tmp/opencode/c12-prose-run/retry-storm test/analysis/retry-storm/*.sql` | ran ok | Explicit SQL mode: exit 0, 3 SQL files / 0 failures |
| 306 | `MG_TIER_R=1 RUN_DIR=/tmp/opencode/c12-prose-tierr go test -count=1 -v -run '^TestTierRRetryStorm$' ./test/e2e` | ran ok | check 188: exit 0 (31.3s) |

### book/chapters/13-fleet-and-drain.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 191 | `scripts/gen-docs.sh` | not run whole | Write mode would edit repo; used --check (exit 0) instead under report-only brief |
| 223 | `go test -count=1 -timeout 2m -v -run '^(TestFleetDivisionIsExactAtTheEdges\|TestFleetCancelConnectionsWarnBesideTheReserve\|TestFleetEveryDividedBudgetReportsItsRemainder\|TestFleetTimeoutsNestInsideTheDrainBound\|TestFleetIsStaticTheEngineAndShellNeverReadTheFleetBlock)$' ./internal/config` | ran ok | check 190: exit 0 (2.5s) |
| 242 | `go test -count=1 -timeout 2m -v -run '^(TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft\|TestDrainBoundCutsATransactionStillOpenAndNotBefore\|TestDrainAStatementWhoseDeadlineIsTheBoundTimesOutAndIsNotCut\|TestDrainSecondSignalCutsWorkInProgressAndConserves\|TestDrainBoundForwardsNoQueuedWriteWhileItClosesTheClients\|TestPoolCoreStopWithCancelCapAndQueuedDemand)$' ./internal/proxy` | ran ok | check 191: exit 0 (2.1s) |
| 264 | `go test -count=1 -timeout 2m -v -run '^(TestDrainSignalDegradesHealthClosesTheListenerAndRefusesNewWorkUntilWorkEnds\|TestDrainEndsAtTheBoundAndCountsTheCut\|TestDrainSecondSignalStopsAtOnce\|TestDrainEndWritesTheLastRepliesBeforeItCloses\|TestDrainSecondSignalInterruptsFinalReplyFlush\|TestDrainSecondSignalInterruptsAdminShutdown)$' ./internal/shell` | ran ok | check 192: exit 0 (7.8s) |
| 285 | `scripts/fuzz-plant.sh` | not run whole | Whole mutation campaign writes testdata/fuzz; read-only brief: bash-n and seed-mode suites, including expected retry plant failure, checked |
| 295 | `go test -count=1 -timeout 5m -v -run '^(TestScenarioFleetStorm\|TestScenarioFleetHotKey)$' ./test/e2e -seed=1` | ran ok | check 194: exit 0 (21.9s) |
| 310 | `go test -count=1 -timeout 5m -v -run '^(TestScenarioFleetRollingRestart\|TestScenarioFleetKill\|TestScenarioFleetFairShare)$' ./test/e2e -seed=1` | ran ok | check 195: exit 0 (78.7s) |

### book/chapters/14-benchmarks-and-trade-offs.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 46 | `scripts/bench.sh` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 51 | `scripts/bench.sh` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 163 | `go test -count=1 -timeout 2m -v -run '^(TestEveryOpenLoopProfileShowsABlockedSendInLatencyAndNotInLatencyFromSend\|TestTheStormIsClosedLoopAndMeasuresFromTheCycleStart\|TestCalibrationFindsTheServersCapacityWithinOneStep\|TestTheZipfTableSharesAreExactAgainstTheDeclaredExponent)$' ./internal/loadgen` | ran ok | check 200: exit 0 (1.5s) |
| 179 | `go test -count=1 -timeout 5m -v -run '^(TestAnAAPairGivesNoDifference\|TestAPlantedDifferenceAboveTheMarginIsFound\|TestADifferenceBelowTheFloorIsInconclusiveAndTheFloorCanaryMissesIt\|TestAThrottledRunIsRejectedAndTheLateCanaryMissesIt\|TestALoadBoundBreachIsRejected\|TestAConfigurationThatDidNotTakeEffectIsRejected)$' ./test/analysis/bench` | ran ok | check 201: exit 0 (55.1s) |
| 195 | `mkdir -p /tmp/ev && tar -C /tmp/ev -xzf agent_work/chunks/c14-bench/campaign/main.tar.gz` | ran ok | Archive extracted successfully under checker scratch |
| 196 | `BENCH_REPORT=/tmp/ev/main BENCH_EVIDENCE=/tmp/ev/EVIDENCE.csv scripts/bench.sh` | not run whole | Help passed; archive report attempted for 360s, then timeout124 after input/provenance/interleave/generator/arms/overload checks passed |
| 197 | `diff /tmp/ev/EVIDENCE.csv agent_work/chunks/c14-bench/evidence/EVIDENCE.csv` | could not run | Prerequisite regenerated EVIDENCE.csv absent: report replay timed out; diff exit 2, not a book failure |
| 228 | `SWEEP_SEED_BASE=10001 scripts/sweep.sh -seeds 200` | not run whole | Long all-scenario sweep; --help parses; displayed short4-scenario/3-seed sweep passed12runs |
| 228 | `FUZZ_SECONDS=60 scripts/fuzz.sh` | not run whole | Timed24-target campaign not run whole; script/env controls inspected, bash-n passed, all included fuzz seed-mode tests passed |
| 228 | `SOAK_MINUTES=20 scripts/soak.sh` | not run whole | Long duration; --help parses and script bounds inspected; historical soak evidence checked |
| 228 | `scripts/race-long.sh` | not run whole | Long repeated race campaign; --help parses; documented shell/config race command passed |
| 236 | `BENCH_PHASE=pilot BENCH_REPS=30 scripts/bench.sh` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 236 | `BENCH_REPS=30 make bench` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 245 | `make bench` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 245 | `make test` | not run whole | Gate/CI targets dry-run and scripts parsed; hardcoded repo GATE_OUT plus go mod tidy conflict with report-only brief; targeted suites and all-package compile/list passed |
| 245 | `make chaos` | not run whole | Long campaign even at3seeds; --help parses; make target dry-run; individual simulator/live/dev checks passed |
| 245 | `make bench` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 245 | `scripts/bench.sh` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |
| 245 | `make bench` | not run whole | Long campaign; bench --help validates interface; make dry-run; committed264-run archive inspected and report replay attempted |

### book/chapters/15-otlp-exporter.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 234 | `make obs-down` | ran ok | Isolated Collector/Prometheus project and free ports; exit 0 |
| 234 | `make run-up OTLP=1` | ran ok | Isolated dev project/free loopback ports; exit 0, readiness and scrape/push checks passed |
| 237 | `make obs-up` | ran ok | Isolated Collector/Prometheus project and free ports; exit 0 |
| 238 | `make obs-down` | ran ok | Isolated Collector/Prometheus project and free ports; exit 0 |
| 240 | `make run-up OTLP=1` | ran ok | Isolated dev project/free loopback ports; exit 0, readiness and scrape/push checks passed |
| 241 | `make run-down` | ran ok | Exit 0; own projects/processes removed; CSV retained until audit cleanup |
| 243 | `scripts/obs-chain.sh` | ran ok | Isolated live chain: exit 0, all45checks passed (70s) |
| 245 | `scripts/obs-chain.sh` | ran ok | Isolated live chain: exit 0, all45checks passed (70s) |
| 294 | `go test -v -count=1 -timeout 60s -run '^(TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog\|TestExportAllocatesOnlyTheSlotUpdateAndOneCopy\|TestTheOTLPTenantFoldSaturatesLikePromtext\|TestCloseNeverRetriesNorWaitsOnABackoff\|TestTheQueueByteCapDropsTheOldestEncoded\|TestASequenceNotAboveTheLastDeliveredIsNeverSent\|TestOnlyTheRunnerTheShellCmdAndTestsImportNetHTTP)$' ./internal/obs/otlp/` | ran ok | check 225: exit 0 (34.2s) |
| 315 | `go test -v -count=1 -timeout 60s -run '^(TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs\|TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing)$' ./internal/shell/` | ran ok | check 226: exit 0 (2.4s) |
| 326 | `go test -v -count=1 -timeout 60s -run '^(TestEveryChainRuleFailsOnAMutation\|TestOTLPLeavesTheSimulatedDataPathUntouched\|TestChargingTheReceiverDelayToTheEngineChangesTheDigests)$' ./test/e2e/` | ran ok | check 227: exit 0 (8.8s) |
| 353 | `make run-up OTLP=1` | ran ok | Isolated dev project/free loopback ports; exit 0, readiness and scrape/push checks passed |

### docs/index.md

| Line | Command as printed | Status | Execution / limitation |
|---:|---|---|---|
| 24 | `scripts/gen-docs.sh --check` | ran ok | Exit 0; all generated references current |

## Numeric assertion ledger

All values within each described group are included. Historical groups retain their historical scope; sources naming a command refer to the command inventory and preserved evidence excerpts in this report. Source ranges identify the relevant evidence, not a mere occurrence of the same digit elsewhere.

### README.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 5–12 | Single dependency and simple-query/server scope; 15 rejected features; four reset residues; static N-instance budgets | matched | go.mod; docs/reject-list.md; docs/fleet-guarantees.md; internal/pgwire/classify.go |
| 21–38 | Example seeds, durations, endpoints, plan length and exit conventions (except make exit status below) | matched | cmd/loadgen; cmd/mgctl; deploy/dev/env.sh; live plan/dev-stack checks |
| 35 | make load exits 3 on SHORTFALL | contradicted | Observed make status 2; recipe Error 3 |
| 44–60 | Recorded headline counts/ratios and 264-run campaign (including 263 valid, 1 invalid); 4-vCPU context | matched | agent_work/chunks/c14-bench/evidence/EVIDENCE.csv; campaign/main.tar.gz!main/bench.csv; campaign.json |
| 65–82 | Go/DuckDB versions, seed examples and long-run parameters | matched | go.mod; scripts/{gate,chaos,sweep,fuzz,soak,bench}.sh; help/dry-run checks |

### book/index.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| whole file | 16 chapters plus preface: 1–15 and 6a; ordered chapter inventory | matched | book/manifest.json and 17 chapter files |

### book/chapters/00-preface.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–17 | 16 chapters; PG17; 200 max connections/3 reserved; 15 visible rejects; four residues; N/2N fleet reads; one direct dependency | matched | book inventory; test/e2e/realtier.go; docs/reject-list.md; docs/fleet-guarantees.md; go.mod |
| 23–27 | 64-bit seed; 264 recorded runs; 4-vCPU shared host | matched | internal/sim; c14 campaign metadata and EVIDENCE.csv |
| 47–50 | Go1.26, DuckDB1.5.x, PG17 and Python3 prerequisites | matched | go.mod; scripts/csv-assert.sh; Docker test fixtures; scripts/site.sh |
| 58–70 | 24-row error contract and chapter/reference inventory | matched | docs/error-contract.md; book manifest |

### book/chapters/01-simulator-kernel.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 9–35 | Simulator motivations and object-store recorded test/fuzz proportions and throughput | matched | agent_work/chunks/c01-sim-kernel/NOTES.md; agent_work/chunks/cr01-shrink-fuzz-rules/CHANGE-REQUEST.md; agent_work/phase1/research/q8-object-store-simulator-evaluation.md |
| 39–100 | Seed width; integer clock; event ordering; overflow bounds; named streams; event/fault record sizes and scheduler limits | matched | internal/sim (scheduler, RNG, trace and schedule implementations); c01 NOTES |
| 101–162 | Network capacities/chunk limits and all nine fault kinds with integer IDs 1–9 | matched | internal/sim/simnet; c01 NOTES |
| 175–192 | Exact buckets0..255, 128 subdivisions, 3302 int64 buckets, 26416 bytes; duration1us..60s; basis points0..10000;128-bit rank; <0.79% error | matched | internal/obs/histogram.go and histogram tests; c01 NOTES |
| 200–244 | 11 toy scenarios, 3+1 clients, seed7 and exact echo-reset output/digests/fault times | matched | mgsim echo-reset and trace checks; internal/sim/simtoy/testdata/golden-digests.txt |
| 246 | 3698 test lines/127 functions;3529 product lines/380 plumbing | matched | agent_work/chunks/c01-sim-kernel/NOTES.md:25–26 (historical chunk count) |
| 249–251 | 11 scenarios ×5 pinned seeds; five clearable faults;40-fault shrinking to one | matched | simtoy tests and executed planted-bug test |
| 262–263 | 3000 random seeds;2 fuzz targets20s;200×11=2200;1000×11=11000 in17s | matched | c01 NOTES:292–293; gate/result.json; scripts/fuzz.sh historical target list |
| 271–285 | Go1.26.8/linux-amd64 replay scope;1048576conns/1024listeners/4194304events/64pieces;1024schedule faults; fixed seed1 | matched | internal/sim/simnet and sim; c01 NOTES; CR01 CHANGE-REQUEST |
| 287–301 | Value sum2213137→1021423;at1021422ns;target3;workload[3,20,40]→[3,1,1] | matched | executed PlantedBugMinimised/ShrunkScenario/WorkloadSizes tests; shrunk fixture |
| 303–315 | 100/s rate floor,12 audited targets, four historical deadline failures, one retry;5 conditions; sixth column;default max2 | matched | scripts/fuzz.sh; scripts/gate.sh; CR01/CR02 change requests and notes |

### book/chapters/02-simulated-world.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–30 | Fake server/client roles, shape counts and constant pools; PG17 protocol/error semantics | matched | internal/sim/fakepg; internal/testclient; c02 NOTES |
| 31–93 | 18 statement shapes; fault IDs32..55 (24); six client faults96..101; byte-size and bounded input properties | matched | internal/sim/fakepg; internal/testclient; internal/pgwire; c02 NOTES |
| 95–144 | Closed/open-loop formulas, fixed/Poisson/Zipf parameter bounds and generation counts | matched | internal/sim/workload; internal/randdist; workload tests |
| 146–179 | Missed-send latency17 vs1; Poisson/Zipf logged sample sizes and frequencies | matched | executed three named workload tests (command72) |
| 181–245 | Direct scenario inventory;seed7 reconnect output counts/times/digests | matched | mgsim list and direct-reconnect-burst output (commands36/74); c02 NOTES:279–283 |
| 247–283 | Direct baseline recorded table; PG17 tier-R fixtures and test/container capacity; exact equality/error expectations | matched | c02 NOTES; test/e2e/realtier.go; recorded transcripts |
| whole chapter: historical size claim | 6347 product lines,3836 test lines,106 test functions | matched | git tree bb53cf8: counted internal/sim/{fakepg,workload,world},internal/randdist,internal/testclient,cmd/mgsim/world.go |

### book/chapters/03-observability-spine.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–46 | Registry/adapter counts and snapshot/merge conservation properties; zero error propagation | matched | internal/obs; c03 NOTES; generated docs |
| 47–94 | 32 tenant slots;60publish eviction;16 bounds;coarse/exact histogram and folding arithmetic | matched | internal/obs/promtext; docs/csv-schema.md; c03 NOTES |
| 95–130 | CSV schema1; three files; run identifiers and precise numeric types | matched | docs/csv-schema.md; internal/obs/csvflush; current run output |
| 132–142 | CSV transcript:5 SQL files,0 failures | contradicted | current command produces5SQL/139missing-scenario failures |
| 143–238 | Collector limits, source-self counts, historical115declarations/53zero rows and13self metrics; async queue/accounting | matched | c03 NOTES; internal/obs/{collector.go,self.go}; historical chunk sources; docs/csv-schema.md |
| 244–247 | AllocsPerRun1000; zero hot-path allocations;4-vCPU/Go1.26.8 benchmark context | matched | internal/obs/cost_test.go; c03 NOTES and PROSE-NOTES |
| 251 | Builder ~2ns, zero allocations | matched | c03 NOTES:220–237; cost test |
| 252 | Builder20–35ns;3302buckets;zero allocations | matched | c03 NOTES:220–237; histogram.go; cost test |
| 253 | Builder3–5ns; detail off0bytes/0allocs | matched | c03 NOTES:220–237; internal/obs/detail.go |
| 254 | Builder~20ns; detail on26416bytes/0allocs | matched | c03 NOTES:220–237; histogram and detail implementation |
| 255–258 | Builder2000x cost ranges and fixture79points/13histograms | matched | c03 NOTES:220–237; csvflush cost fixture |
| 251 | Prose500x:Counter.Inc2.36ns | no source found | c03 NOTES/PROSE-NOTES and repository numeric search: no corresponding retained timing |
| 252 | Prose500x:Histogram.Record74.8ns | no source found | same search; unrelated74.8us flush timing is not this measurement |
| 253 | Prose500x:detail-off4.02ns | no source found | c03 notes/reviews/gate and repository search |
| 254 | Prose500x:detail-on74.0ns | no source found | c03 notes/reviews/gate and repository search |
| 255 | Prose500x:45.5/32.6us;10.7/12.1KB;14/22allocs | no source found | c03 notes/reviews/gate; benchmark definitions establish workloads, not these recorded results |
| 256 | Prose500x:130.5/510.3us;41.4/171.9KB;18/187allocs | no source found | c03 notes/reviews/gate and repository search |
| 257 | Prose500x:2.96/17.15ms;1.33/4.54MB;25/5040allocs | no source found | c03 notes/reviews/gate and repository search |
| 258 | Prose500x:287.7/16.6us;49.5/14.3KB;121/20allocs | no source found | c03 notes/reviews/gate; some allocation counts occur elsewhere, but no full corresponding measurement record |
| 266–285 | 4170product/~3100narrow;3135test/75functions;5conformance checks/12hostile names/6broken adapters;10000tenants;300merge seeds | matched | c03 NOTES:376; internal/obs tests and fixtures; gate/result.json |
| remaining numeric limits | 128-bit histogram arithmetic; source/tenant caps and zero/missing series behavior | matched | internal/obs; docs/capacity-table.md; docs/csv-schema.md |
| 273 | 22packages;3410sweep seed runs;7fuzz targets20s;10sweep directories;15CSVfiles;10race repeats | matched | agent_work/chunks/c03-obs-spine/gate/result.json; NOTES; gate/extra.sh; historical496207c tree:22module package directories (excluding nested probe module), (11toy+5world+1random)×200+5flush×2=3410 |

### book/chapters/04-wire-sessions.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–69 | Postgres protocol codes and framing sizes, startup/query/TLS bounds, SCRAM iteration/nonce details | matched | internal/pgwire; docs/capacity-table.md; c04 NOTES |
| 70–120 | Streaming/cancel rules and two-signal guard; 1-byte chunks and client/server action sizes | matched | internal/pgwire; executed selected pgwire tests |
| 121–150 | 47 wire metrics21client+26db;19wire scenarios/57SQL;five baseline SQL | matched | c04 NOTES; internal/obs/wiresrc; test/analysis/wire-*; flush command90 |
| 153–165 | CSV transcript62SQL/0 failures | contradicted | current root scan62SQL/120missing-scenario failures |
| 169–220 | RFC7677, explicit early-byte/password/many-row checks and quoted stable test results | matched | selected pgwire command92; internal/pgwire fixtures |
| whole chapter: line/function counts | 2613pgwire/1010test/383wireworld/73simtls/159wiresrc/90simrunwire and historical89test additions | matched | git tree e71b59c45930fec844cb7b5e5003c063d8677959; counted89test/fuzz/benchmark functions including workload startup and simrun wire/SQL test files |
| remaining limits and recorded gate counts | Wire test seed/duration/maximum bounds and historical gate sizes | matched | c04 NOTES; gate/result.json; internal/pgwire and simtls tests |

### book/chapters/05-classifier.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–73 | 15rejects plus extended-protocol refusal; four reset residues; historical20error rows; lexer/safe-shape limits | matched | docs/{reject-list,safe-shape,error-contract}.md; internal/pgwire; c05 NOTES |
| 74–128 | Safe-shape4096B;46stop words/12value functions/25parenthesized forms/66allow words;52B per-byte accounting;80+65536 bound | matched | docs/safe-shape.md; classifier/lexer tests and selected command98 |
| 129–153 | 79-record corpus at first landing=46+30+3; later599cases; safe60 cases/40fits/116queries | matched | c05 NOTES and classifier/safe-shape corpus test output |
| 157–165 | CSV transcript65SQL/0 failures | contradicted | current root scan65SQL/118missing-scenario failures |
| 177–237 | 200000property samples/15817fit/113896canary; linear-work logged counters;zero allocations | matched | command98 test log; scripts/counted-growth.sh output |
| whole chapter: historical size | work182,share196,lex469,classify595lines | matched | git tree50dcd0ce2e85fa1a2303ffeeed414f39b7f80f54 counted file contents |
| lease-experiment table/paragraphs | 15657/34006state checks;3531/4856secrets;0under resets;capacity/latency ratios;5ms vs0.5ms and3.5%vs21% cost;153vs2321/s; warm-stock results | matched | agent_work/chunks/c05-classifier/lease-exp/REPORT.md:14–64 and e7 tables |
| remaining chapter properties | Parser linearity, reject-courtesy limitations and supplied configuration examples | matched | internal/pgwire/classify.go; lex.go; share.go; count tests |

### book/chapters/06-walking-skeleton.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–126 | Default4backend/256queue/4connecting/10persec/16cancel;262144reply/65536input/4096reset; timeouts; stage counts and conservation | matched | docs/capacity-table.md; docs/timeout-budget.md; internal/config (default population and validation); engine |
| 127–165 | Canary/ablation/shrinking counts, results-equal-direct seeds;0vs138dirty simulated reads and real0vs69/24leases | matched | command104; c06 NOTES; lease-lab-port records |
| 172–203 | CLI help/options; verifier shape4096iterations; expected missing TLS cert/key validation error | matched | build/help/verifier/config checks; internal/config/testdata/example.json |
| 208–209 | TLS-off sample fingerprint4a827a9f43a1174e | contradicted | current sample only mode changed: a30e7ea3a498b267 |
| 214–262 | 21scenarios/14tierR/84metrics at landing;3seed chaos example;62invalid configurations/eight teardown cases; fixedseed1/4byte48op fuzz;100/s floor/140/s observed | matched | c06 NOTES/PROSE-NOTES; historical gate result; test/e2e and fuzz tests; generated docs |
| remaining numeric limits | Default1retry/10floor/100cap and bounded shell mailboxes/write queues | matched | docs/capacity-table.md; internal/shell; docs/timeout-budget.md |

### book/chapters/06a-operator-tools.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–58 | 14loadgen metrics; open-loop rates/budgets; six/ten item plan examples; ports/addresses | matched | cmd/loadgen; internal/loadgen; deploy/dev/env.sh; plan outputs |
| 60–107 | Seed7 error-profile6operation plan and load outcome accounting | matched | command124; loadgen model tests; dev-load output |
| 109–151 | Configuration error/verifier shapes; model60steps vs40live; config300/150cases | matched | commands125–127; cmd/mgctl model tests; c06a NOTES |
| 152–205 | Admin behavior and fixed fleet/probe counts, status values, config bounds | matched | cmd/mgctl; c06a NOTES/PROSE-NOTES; live health call |
| 209–228 | 100/s×30s=3000offered;4scenarios×3seeds=12; report stable counts | matched | dev-load; sweep-small and report-sweep output |
| 238–277 | Fixture-error report counts and verdict values | matched | scripts/report.sh test/analysis/report/testdata/load-errors output; fixture CSVs |
| 290–310 | 40/s×5s=200success;132tests/139functions/13tierR historical additions | matched | dev-load-simple output; c06a NOTES/PROSE-NOTES; historical sources |

### book/chapters/07-pool.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–31 | 500clients/16pool; direct196success304refused (196or197allowed);peak16 | matched | command160 current197/303 matches expressly allowed variation; c07 NOTES |
| 33–87 | Pool default capacities/rates; connection/life/check/idle deadlines;breaker1s;TCP180s vs240s path | matched | docs/capacity-table.md; docs/timeout-budget.md; internal/pool |
| 88–119 | Session-state all four arms:zero contamination with reseed; recorded attack/check counts | matched | command161; test/e2e/c07_tierr_test.go; c07 NOTES |
| 121–164 | Night-trickle recorded hangs/drops/idle closes and recovery counts; cold-start/restart ablations | matched | commands162/164; c07 NOTES |
| 166–221 | 22pool scenarios/5tierR;3000×4model cases;3byte64op fuzz;seed7; fault plant counts | matched | internal/pool tests; test/e2e/c07*; c07 NOTES |
| remaining stated limits | Per-instance caps;dial pacing;cleanup/reset limits;silent-drop time bounds | matched | internal/pool; docs/timeout-budget.md; docs/capacity-table.md |

### book/chapters/08-admission-queues.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–107 | 5ms target/100ms interval/1s LIFO/16quiet intervals;32tenant ring;max65536;128bit math;60s cap;4096stats/32prom labels | matched | internal/admission; docs/{capacity-table,timeout-budget}.md |
| 109–127 | 100clients/1backend/5msservice/~5.5mslease/~181/s;12rows;1.2x/2x/10x;2s phase and percentile/idle formulas | matched | test/e2e/c08_admission.go; head-to-head.query; current run output |
| 129–133,135–140 | Eleven unchanged head-to-head rows, all counts/percentiles/idle percentages | matched | current h2h query and committed head-to-head.md |
| 134 | 2x control-law:187.7ms p99/221.25ms max/104rule sheds | contradicted | current deterministic h2h:177.21/209.72/103 |
| 143–189 | First-burst/CoDel/LIFO canary values;14tierS SQL; replay count2;bounded-fuzz parameters | matched | command168; test/analysis/admission-*; internal/admission tests |
| 190 | Recorded live throughput81/86/85persec;70%floor;40clients×150queries;2connections/16ring | matched | c08 PROSE-NOTES:37; c08_tierr_test.go |
| 190 | Recorded served-wait maxima77.6ms and335.5ms | no source found | c08 NOTES/PROSE-NOTES/reviews; repository numeric search: no corresponding recorded output |
| 196–203 | 95%steady capacity;0.55msgap;100/1000=10%bursty;2capacity+2pending;capacity+1overflow;4096fold and70%threshold | matched | internal/admission; c08 NOTES; test/e2e/c08_admission*.go |

### book/chapters/09-fairness.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–37 | 11.08msalone/2.58sFIFO/14.88msfair;233x/1.34x;88requests/2sheds;weight1..1000/4096entries andshare formulas | matched | command172; internal/admission/fair.go; docs/capacity-table.md |
| 90–137 | 2round and2round−1turn ordering;12component/3tenant metrics;32/4096folding | matched | internal/admission; internal/obs/admsrc/fair.go |
| 147–181 | 400×96sequences×3rules×6variants;6×64×22releasability states;3byte96ops;20sfuzz;20idle timeouts | matched | internal/admission/fair*_test.go; command170; c09 NOTES |
| 188–220 | Seed1scenario transcript,200seed history,40quiet tenants12.5msstagger,500msflood;8clients200reads/2statement20msthink | matched | command172; c09 NOTES; scenario definitions |
| 224–235 | Recorded live100/100success;56.77vs50.92ms/1.11x;39064sheds/994success;>99%/>95%thresholds | matched | agent_work/chunks/c09-fairness/PROSE-NOTES.md:52 (historical); current live test separately reported |
| 245–249 | 40msflood→32.64ms/2.95x;90mszero sheds;150ms2/8shed;18synchronized bound/16tested;oneextra dial | matched | command172; narrowed scenario tests and c09 NOTES |

### book/chapters/10-adaptive-limit.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–77 | AIMD equation/2floor/8rise/100mswindow;GCRA integer formulas,4096states and bucket/time bounds | matched | internal/admission/limit.go and gate.go; docs/capacity-table.md; docs/timeout-budget.md |
| 78–169 | No new queues; exact rate/deadline arithmetic and fixed test scenario limits | matched | internal/admission tests; internal/proxy/limit.go; c10 NOTES |
| 170–198 | Equality/canary cases and bounded fuzz operation parameters | matched | command174; internal/admission/{limit,gate}*_test.go; c10 NOTES |
| 207–258 | Stall/default scenarios:3.54/26.61/204.47/227.54/9.57/206.57ms;32→11→32;24completions/8decreases;8of60vs0sheds;6000offered4237flights1763hits | matched | command176 log; c10 scenario definitions |
| recorded tierR table | 212/218 throughput arms and live stall outcomes;13decreases/57.58s/62.6;259served739shed | matched | c10 NOTES/PROSE-NOTES and carried evidence (historical timings, not current benchmarks) |
| remaining stated limits | Admission interval100ms;queue5ms target;floor2;gate cardinality4096 and no time-based progress without event | matched | internal/admission; docs/capacity-table.md; docs/timeout-budget.md |

### book/chapters/11-coalescer.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–67 | 1000reads→strict2/relaxed1;key/flight semantics;strict-held stages and one retry | matched | command179; internal/coalesce; docs/fleet-guarantees.md |
| 68–150 | 1024flights/1024waiters/64KiBshared/256noshare/64hotmax;bounded expiry and no-share10s;1retry | matched | docs/capacity-table.md; internal/coalesce; internal/config (default population and validation) |
| 151–239 | Reference model/canary counts and bounded fuzz parameters;27scenarios/27SQL/6tierR | matched | commands177/180; c11 NOTES; test/e2e/c11*; internal/coalesce tests |
| 250–287 | Hot-key1000;12.65s/101.7ms/51.5msvs50.3msdirect;seed1join/scope/cancel99/100results and explicit SQL | matched | commands179/180 and csv11; c11 NOTES |
| recorded live table | 569/594/550/563 counts;13.85/26.12s;Zipf3000/1235/1102 counts and conditional sharing caveats | matched | c11 NOTES:615–693; c14 evidence/carried.csv |
| 336 | Unqualified fleet at most N reads per burst | contradicted | docs/fleet-guarantees.md:11:strict2N;relaxedN |
| remaining stated limits | One owned flight per key; one retry;zero-byte safety;strict held-flight and original-arrival bounds | matched | internal/coalesce; internal/proxy/coalesce.go and retry.go; c11 repair NOTES |

### book/chapters/12-retry-policy.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–108 | Exactly one pre-forward retry; zero bytes;10%credit,10/sfloor,100cap expressed in tenths;originaldeadline | matched | internal/retry; docs/timeout-budget.md; docs/capacity-table.md; retry tests |
| 109–181 | 32fault-matrix rows;24error contract rows;all per-outcome retriable classifications | matched | docs/fault-matrix.md; docs/error-contract.md; gen-docs --check |
| 183–248 | Model/fuzz3byte256ops;planted seed2 removes10tenthsfor0retries | matched | command183; plant-retry expected failure output; retry_test.go:348 |
| 257–299 | Retry table duplicate48/extra83 and all policy/ablation conservation outcomes | matched | command185; retry-storm flushed runs and csv12 |
| 306–recorded live results | 30kills2330ops2328ok705after;28kills3673ops3669ok1046after | matched | c12 PROSE-NOTES:48 (historical); current tierR command188 passes |
| remaining limits | Retries never after forwarded byte;one global floorperinstance;Nfold bursts with fleet division | matched | internal/retry; docs/fleet-guarantees.md; docs/fault-matrix.md |

### book/chapters/13-fleet-and-drain.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–112 | Static floor division and remainders;Ninstance counts;backend/rate/retry budget formulas and unscaled burst caveats | matched | internal/config/fleet.go; docs/fleet-guarantees.md; command190 |
| 113–188 | Drain31s(default30sstatement+1scleanup);second signal;equal deadline handling and timeout nesting | matched | docs/timeout-budget.md; commands191/192; internal/proxy/drain.go |
| 194–203,205–210 | All fleet table numbers except merged row count:24vs72caps;30vs83dial;33vs93gate;6strict/3relaxed;90vs189retry;2limits;4.13srecovery;240ops;58/77%goodput;187shed;1402vs1405;21.70msexit;13cuts | matched | docs/fleet-guarantees.md (regenerated); commands194/195; source generates13cuts=5client+8engine |
| 204 | 1200merged rows | contradicted | docs/fleet-guarantees.md:18 says1224 |
| 204 | 1500random merge-law cases | matched | internal/obs merge tests; docs/fleet-guarantees.md:18 |
| 223–285 | All fleet/drain edge-case counts and no-work-after-close;signal/cancel/connection conservation | matched | commands190/191/192; config/proxy/shell tests |
| 295–remaining recorded runs | 11tierS scenarios plus soak;30seed history;300ssoak/9vectors;10/60tierR cuts;storm and rolling/kill/fair outputs | matched | commands194/195; c13 NOTES; test/e2e/c13*; docs/fleet-guarantees.md |

### book/chapters/14-benchmarks-and-trade-offs.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–46 | 5benchmark families;paired arms/repetitions;validity floors and2×A/A rule;size/ratio units | matched | test/analysis/bench/margins.csv; SQL04-verdict.sql; c14 NOTES; EVIDENCE.csv |
| 73 | 264runs/12reps/79min;263valid1invalid;11of12≥10;44late1706.6of2000/s;60mcmean336mcworst10s | matched | campaign/main.tar.gz!main/bench.csv; c14 NOTES:362–368; EVIDENCE.csv |
| 73 | Host load2.2 at setup | contradicted | campaign/main.tar.gz!main/campaign.json:7 load_at_setup=2.59 2.76 2.65 |
| 81–96 | Headline1:500clients16pool;all success/refusal/latency/spread and connection counts | matched | c14 EVIDENCE.csv headline1 rows and carried.csv; current pool test allows196or197direct |
| 97–114 | Headline2:hotkey/Zipf counts,2.815/2.899ratios,latency medians and spreads,5406720/3768320nsfloors | matched | c14 EVIDENCE.csv headline2 rows |
| 115–133 | Headline3:overload percentages,goodput/shed/wait and limit-arm effects | matched | c14 EVIDENCE.csv headline3 rows; benchmark SQL07-h3.sql |
| 134–160 | TLS differences−30720/−3178496/+54001664/+98566144ns;30280/235220cost counts;12795904heapbytes;remaining p50/p99 ratios/spreads | matched | c14 EVIDENCE.csv TLS/memory rows; c14 NOTES |
| 163–190 | Open-loop/closed-loop/capacity-step/Zipf exact assertions and margin/validity canary values | matched | commands200/201; internal/loadgen tests; test/analysis/bench tests |
| 195–221 | Archive provenance and observed report checks;3.9GBraw/193MBreduced/13MBarchive;4651/s and590/scalibration | matched | c14 NOTES:362–368; archive listing; partial replay calibration output |
| 228–249 | 10577sweep runs/280SQL/5894dirs;20minsoak20segments/32removed;24fuzz targets60s;pilot30reps;33run11rep clean clone | matched | c14 NOTES:499–502 and gate/soak evidence; campaign recording, not re-run whole |

### book/chapters/15-otlp-exporter.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| 3–35 | One direct third-party dependency;2import deny lines;64bit saturation;4318/8889ports/1sscrape | matched | go.mod; tools/lint-rules/imports.txt; internal/obs/promtext; deploy/obs-dev |
| 54–98 | OTLP max(10s,publish) interval≤1h and configuration serialization identity | matched | internal/config; internal/obs/otlp; config validation tests |
| 100–107 | 4waiting+1inflight;4MiBqueue/payload;min(5s,interval/2);64KiB+1response;2tokens+1/interval;250msbackoff;2sfinal | matched | docs/capacity-table.md; docs/timeout-budget.md; internal/obs/otlp and shell/otlphttp constants |
| 109 | 2991points147hist40tenants;0.71/1.22ms15/170allocs;10.5ms5515allocsvs10.1msprom | matched | agent_work/chunks/c15-otlp/NOTES.md:60–67 |
| 117–179 | RetryHTTP429/502/503/504;200delivery;temporality2;1connectionHTTP1.1;2sfinal+500msslack;15selfmetrics | matched | internal/shell/otlphttp; internal/obs/otlp; internal/obs/self.go |
| 189–241 | Pinned0.145.0collector/3.9.1prom;loopback4318/9090;up8.2s/down2.5s/OTLP18.3s/down3.8s;recordedpublish7 | matched | deploy/obs-dev/images.lock; c15 NOTES:462; live dev/obs up/down runs |
| 247–281 | 40tenants32slots8folded;400msarrivals200mspublish1spush;6sstop4spause8sfleet;45checks60swall47stest and all transcript metrics | matched | c15 obs-chain/summary.md and result.json; test/e2e/c15_chain.go |
| 283 | 2600statements0errors0late;0→18failures/drops;15→20pausefailures;15msfinal131publish2449series+40zeros | matched | c15 obs-chain/result.json and summary.md |
| 291–338 | Allocation≤slot+copy+8;31==31publish;syncplant0publish5sstall;5seeds×8behaviors;17mutations;catalog0changes | matched | commands225–227; internal/obs/otlp and shell tests; test/e2e/c15* |
| 344–355 | Exactintegerlimit2^53;1finalattempt2s;64KiBresponse;32slots60publisheviction16bounds;1.2/0.7msenginecost10.5msbackground | matched | CompareChain; promtext defaults; OTLP constants; c15 NOTES |

### docs/index.md

| Lines / group | Numerical assertions covered | Status | Source compared |
|---|---|---|---|
| whole file | 16 chapters; eight generated pages; 24 error rows; 15 rejects; 12 C4 diagrams; 100 influences and 18 conflicts | matched | book manifest; scripts/gen-docs.sh --check; docs/error-contract.md; docs/reject-list.md; docs/c4; INFLUENCES.md; docs/influences-summary.md |

## Numbers with no source found

| File and line | Values without a corresponding retained measurement | Where checked |
|---|---|---|
| book/chapters/03-observability-spine.md:251 | Prose500x:Counter.Inc2.36ns | c03 NOTES/PROSE-NOTES and repository numeric search: no corresponding retained timing |
| book/chapters/03-observability-spine.md:252 | Prose500x:Histogram.Record74.8ns | same search; unrelated74.8us flush timing is not this measurement |
| book/chapters/03-observability-spine.md:253 | Prose500x:detail-off4.02ns | c03 notes/reviews/gate and repository search |
| book/chapters/03-observability-spine.md:254 | Prose500x:detail-on74.0ns | c03 notes/reviews/gate and repository search |
| book/chapters/03-observability-spine.md:255 | Prose500x:45.5/32.6us;10.7/12.1KB;14/22allocs | c03 notes/reviews/gate; benchmark definitions establish workloads, not these recorded results |
| book/chapters/03-observability-spine.md:256 | Prose500x:130.5/510.3us;41.4/171.9KB;18/187allocs | c03 notes/reviews/gate and repository search |
| book/chapters/03-observability-spine.md:257 | Prose500x:2.96/17.15ms;1.33/4.54MB;25/5040allocs | c03 notes/reviews/gate and repository search |
| book/chapters/03-observability-spine.md:258 | Prose500x:287.7/16.6us;49.5/14.3KB;121/20allocs | c03 notes/reviews/gate; some allocation counts occur elsewhere, but no full corresponding measurement record |
| book/chapters/08-admission-queues.md:190 | Recorded served-wait maxima77.6ms and335.5ms | c08 NOTES/PROSE-NOTES/reviews; repository numeric search: no corresponding recorded output |

The no-source category groups related values. Counter/allocation zeros and26416held bytes supported independently by code/tests remain matched. Coincidental appearances of a timing value in another workload do not establish its provenance. Rerunning today cannot authenticate a historical timing.

## Command-like references excluded from execution totals

These occurrences name a tool, a source file, or a script requiring arguments, rather than giving a complete shell invocation. Actual invocations elsewhere are covered above. Script interfaces and usage were inspected; benchmark provenance also passed during the archive report. This avoids treating a bare `scripts/csv-assert.sh` mention as a demand to run a knowingly incomplete command.

| File:line | Reference |
|---|---|
| README.md:14 | `scripts/csv-assert.sh` |
| README.md:48 | `scripts/admission-head-to-head.sh` |
| README.md:67 | `scripts/bench-archive.sh` |
| README.md:67 | `scripts/bench-provenance.sh` |
| book/chapters/00-preface.md:48 | `scripts/csv-assert.sh` |
| book/chapters/01-simulator-kernel.md:315 | `go test` |
| book/chapters/03-observability-spine.md:15 | `scripts/csv-assert.sh` |
| book/chapters/03-observability-spine.md:45 | `scripts/csv-assert.sh` |
| book/chapters/03-observability-spine.md:117 | `scripts/csv-assert.sh` |
| book/chapters/03-observability-spine.md:129 | `scripts/csv-assert.sh` |
| book/chapters/03-observability-spine.md:234 | `scripts/csv-assert.sh` |
| book/chapters/03-observability-spine.md:272 | `scripts/csv-assert.sh` |
| book/chapters/03-observability-spine.md:285 | `scripts/csv-assert.sh` |
| book/chapters/04-wire-sessions.md:150 | `scripts/csv-assert.sh` |
| book/chapters/04-wire-sessions.md:223 | `scripts/csv-assert.sh` |
| book/chapters/05-classifier.md:239 | `scripts/csv-assert.sh` |
| book/chapters/06a-operator-tools.md:3 | `go test` |
| book/chapters/06a-operator-tools.md:10 | `scripts/report.sh` |
| book/chapters/06a-operator-tools.md:214 | `scripts/report.sh` |
| book/chapters/06a-operator-tools.md:216 | `go test -v` |
| book/chapters/06a-operator-tools.md:216 | `go test` |
| book/chapters/06a-operator-tools.md:238 | `scripts/csv-assert.sh` |
| book/chapters/06a-operator-tools.md:240 | `scripts/report.sh` |
| book/chapters/06a-operator-tools.md:290 | `scripts/c06a_chaos_down_test.go` |
| book/chapters/06a-operator-tools.md:293 | `scripts/c06a_report_scripts_test.go` |
| book/chapters/06a-operator-tools.md:293 | `scripts/c06a_site_links_test.go` |
| book/chapters/06a-operator-tools.md:293 | `scripts/c06a_site_suffix_test.go` |
| book/chapters/06a-operator-tools.md:297 | `go test` |
| book/chapters/06a-operator-tools.md:310 | `scripts/report.sh` |
| book/chapters/06a-operator-tools.md:310 | `scripts/report.sh` |
| book/chapters/08-admission-queues.md:11 | `scripts/admission-head-to-head.sh` |
| book/chapters/08-admission-queues.md:112 | `scripts/admission-head-to-head.sh` |
| book/chapters/12-retry-policy.md:289 | `scripts/csv-assert.sh` |
| book/chapters/14-benchmarks-and-trade-offs.md:51 | `scripts/bench-archive.sh` |
| book/chapters/14-benchmarks-and-trade-offs.md:53 | `scripts/bench-provenance.sh` |
| book/chapters/14-benchmarks-and-trade-offs.md:249 | `scripts/bench-provenance.sh` |
| book/chapters/01-simulator-kernel.md:303 | `go list -deps -test (package omitted; describes fuzz harness)` |
| book/chapters/03-observability-spine.md:273 | `diff -r (paths omitted; describes historical gate)` |
| book/chapters/06a-operator-tools.md:292 | `docker port (container omitted)` |
| book/chapters/14-benchmarks-and-trade-offs.md:126 | `docker stop / docker pause (container omitted; mentioned also at150,237,248)` |
| book/chapters/15-otlp-exporter.md:249 | `docker stop / docker pause (executed inside obs-chain against its own Collector)` |

## Preserved execution evidence

Scratch logs are removed at completion; the following excerpts preserve failures and representative stable output in the sole deliverable.

### h2h

```text
--- test/analysis/admission-head-to-head/head-to-head.md	2026-11-30 21:28:11.439373096 +0000
+++ /dev/fd/63	2026-11-30 21:39:44.271120300 +0000
@@ -5,7 +5,7 @@
 | 1.2    | fifo        | 1    | 143.65      | 170.92      | 174.06      | 32         | 363    | 35   | 0         | 0.2               |
 | 1.2    | folly       | 1    | 3.42        | 1149.24     | 1149.24     | 32         | 344    | 56   | 0         | 5.4               |
 | 2.0    | timeout     | 1    | 2.34        | 54.79       | 88.08       | 19         | 359    | 341  | 341       | 1.3               |
-| 2.0    | control-law | 1    | 2.36        | 187.7       | 221.25      | 32         | 363    | 325  | 104       | 0.2               |
+| 2.0    | control-law | 1    | 2.36        | 177.21      | 209.72      | 32         | 363    | 325  | 103       | 0.2               |
 | 2.0    | fifo        | 1    | 88.08       | 165.68      | 174.06      | 32         | 363    | 318  | 0         | 0.2               |
 | 2.0    | folly       | 1    | 2.44        | 310.38      | 343.93      | 32         | 363    | 318  | 0         | 0.2               |
 | 10.0   | timeout     | 1    | 0.22        | 17.69       | 17.69       | 32         | 361    | 3239 | 3108      | 0.7               |
admission-head-to-head: the table differs from test/analysis/admission-head-to-head/head-to-head.md
```

### csv03

```text
FAIL: scenario wire-db-connect-stall has SQL files but no run under /tmp/c16-check/c03-runs
FAIL: scenario wire-db-garbage has SQL files but no run under /tmp/c16-check/c03-runs
FAIL: scenario wire-db-handshake-stall has SQL files but no run under /tmp/c16-check/c03-runs
FAIL: scenario wire-db-max-connections has SQL files but no run under /tmp/c16-check/c03-runs
FAIL: scenario wire-db-reset-mid-handshake has SQL files but no run under /tmp/c16-check/c03-runs
FAIL: scenario wire-db-silent-startup has SQL files but no run under /tmp/c16-check/c03-runs
FAIL: scenario wire-db-tls-refused has SQL files but no run under /tmp/c16-check/c03-runs
FAIL: scenario wire-one-byte has SQL files but no run under /tmp/c16-check/c03-runs
FAIL: scenario wire-one-byte-plain has SQL files but no run under /tmp/c16-check/c03-runs
FAIL: scenario wire-startup-plain has SQL files but no run under /tmp/c16-check/c03-runs
FAIL: scenario wire-startup-tls has SQL files but no run under /tmp/c16-check/c03-runs
csv-assert: 5 SQL files run, 139 failures; v1.5.5 (Variegata) d8cdaa33fd
```

### csv04

```text
ok: test/analysis/wire-one-byte/startup-failures.sql over 1 runs
ok: test/analysis/wire-one-byte/tls-requests.sql over 1 runs
ok: test/analysis/wire-one-byte-plain/handshake-failures.sql over 1 runs
ok: test/analysis/wire-one-byte-plain/startup-failures.sql over 1 runs
ok: test/analysis/wire-one-byte-plain/tls-requests.sql over 1 runs
ok: test/analysis/wire-startup-plain/handshake-failures.sql over 1 runs
ok: test/analysis/wire-startup-plain/startup-failures.sql over 1 runs
ok: test/analysis/wire-startup-plain/tls-requests.sql over 1 runs
ok: test/analysis/wire-startup-tls/handshake-failures.sql over 1 runs
ok: test/analysis/wire-startup-tls/startup-failures.sql over 1 runs
ok: test/analysis/wire-startup-tls/tls-requests.sql over 1 runs
csv-assert: 62 SQL files run, 120 failures; v1.5.5 (Variegata) d8cdaa33fd
```

### csv05

```text
ok: test/analysis/wire-one-byte/startup-failures.sql over 1 runs
ok: test/analysis/wire-one-byte/tls-requests.sql over 1 runs
ok: test/analysis/wire-one-byte-plain/handshake-failures.sql over 1 runs
ok: test/analysis/wire-one-byte-plain/startup-failures.sql over 1 runs
ok: test/analysis/wire-one-byte-plain/tls-requests.sql over 1 runs
ok: test/analysis/wire-startup-plain/handshake-failures.sql over 1 runs
ok: test/analysis/wire-startup-plain/startup-failures.sql over 1 runs
ok: test/analysis/wire-startup-plain/tls-requests.sql over 1 runs
ok: test/analysis/wire-startup-tls/handshake-failures.sql over 1 runs
ok: test/analysis/wire-startup-tls/startup-failures.sql over 1 runs
ok: test/analysis/wire-startup-tls/tls-requests.sql over 1 runs
csv-assert: 65 SQL files run, 118 failures; v1.5.5 (Variegata) d8cdaa33fd
```

### check-off

```text
config /tmp/c16-check/mg-example-off.json is valid; fingerprint a30e7ea3a498b267
```

### plant-retry

```text
--- FAIL: FuzzRetryOps (0.00s)
    --- FAIL: FuzzRetryOps/seed#2 (0.00s)
        retry_test.go:348: kind pre-forward-once: op 2: retry: 10 tenths withdrawn for 0 retries
            +0 attempt
            +0 attempt
            +0 fail reached=yes intx=false attempt=0 breaker=false draining=false ttl=500000
FAIL
FAIL	github.com/nickstrad/mini-gateway/internal/retry	0.012s
FAIL
```

### fair-rerun

```text
=== RUN   TestTierRFairNoisyNeighbour
    c09_tierr_test.go:110: quiet tenant: 100 ok of 100, p99 55.887134ms (alone 67.593284ms); flooder: 932 ok, 34442 shed
--- PASS: TestTierRFairNoisyNeighbour (12.82s)
PASS
ok  	github.com/nickstrad/mini-gateway/test/e2e	20.663s
```

### dev-load

```text
t=28.0s sent 2800/2801 completed 2800 errors 0A:188 22:177 23:243 42:203 53:1 rate 99.8/100/s p50 6.3ms p99 115.8ms late 3 could-not-send 0
t=29.0s sent 2900/2901 completed 2900 errors 0A:193 22:184 23:250 42:211 53:1 rate 99.8/100/s p50 6.4ms p99 119.0ms late 3 could-not-send 0
loadgen summary (seed 1, profile errors):
  intended 3000 of 3000 planned; sent 3000; could not send 0; late 3; in flight at the end 0
  completed 3000: ok 2132, db-error 665, refused 203, lost 0
  errors by SQLSTATE class: 0A:202 22:190 23:255 42:220 53:1
  latency from intended send: p50 6.4ms p99 126.3ms max 195.5ms
  latency from actual send:   p50 4.7ms p99 124.2ms max 195.1ms
  achieved 99.9/s on schedule of target 100/s
  SHORTFALL: achieved 99.9/s of target 100/s: 3 late, 0 could not send
  CSV run directory: /tmp/c16-check/dev/load/load-errors/1/1796074271695298852
make: *** [Makefile:82: load] Error 3
```

### sweep-small

```text
NOTE: 3 seeds per scenario from 1, tests matching ^TestScenarioE2E$/^(e2e-results|e2e-queue-full|e2e-reject-list|e2e-reset-error)$
./test/e2e             TestScenarioE2E/e2e-queue-full                   seeds 3     pass files /tmp/c16-check/c06a-prose-sweep/e2e-queue-full
./test/e2e             TestScenarioE2E/e2e-reject-list                  seeds 3     pass files /tmp/c16-check/c06a-prose-sweep/e2e-reject-list
./test/e2e             TestScenarioE2E/e2e-reset-error                  seeds 3     pass files /tmp/c16-check/c06a-prose-sweep/e2e-reset-error
./test/e2e             TestScenarioE2E/e2e-results                      seeds 3     pass files /tmp/c16-check/c06a-prose-sweep/e2e-results
sweep: 12 seed runs passed, 0 failures; log /tmp/c16-check/c06a-prose-sweep/sweep.log
```

### csv11

```text
NOTE: v1.5.5 (Variegata) d8cdaa33fd; 3 run directories under /tmp/c16-check/opencode/c11-prose-run/coalesce-hot-key-strict; 1 SQL files
ok: test/analysis/coalesce-hot-key-strict/reads.sql over 3 runs
csv-assert: 1 SQL files run, 0 failures; v1.5.5 (Variegata) d8cdaa33fd
```

### csv12

```text
NOTE: v1.5.5 (Variegata) d8cdaa33fd; 3 run directories under /tmp/c16-check/opencode/c12-prose-run/retry-storm; 3 SQL files
ok: test/analysis/retry-storm/budget.sql over 3 runs
ok: test/analysis/retry-storm/conservation.sql over 3 runs
ok: test/analysis/retry-storm/load.sql over 3 runs
csv-assert: 3 SQL files run, 0 failures; v1.5.5 (Variegata) d8cdaa33fd
```

### obs-chain

```text
obs-chain: pass gw-c15-3/counters-other            0 series equal | want 0 series
obs-chain: pass gw-c15-3/gauges                    353 series equal | want 353 series
obs-chain: pass gw-c15-3/histograms                360 series equal | want 360 series
obs-chain: pass gw-c15-3/join                      1529 Prometheus series, 20 _sum series and 0 zero series of histograms with no samples (listed differences) | want 1529 series from the CSV flush
obs-chain: pass fleet/labelled-tenants             40 | want 40
obs-chain: pass fleet/counters-untenanted          608 series equal | want 608 series
obs-chain: pass fleet/counters-tenants             640 series equal | want 640 series
obs-chain: pass fleet/counters-other               0 series equal | want 0 series
obs-chain: pass fleet/gauges                       677 series equal | want 677 series
obs-chain: pass fleet/histograms                   846 series equal | want 846 series
obs-chain: pass fleet/join                         2771 Prometheus series, 47 _sum series and 0 zero series of histograms with no samples (listed differences) | want 2771 series from the CSV flush
VERDICT: PASS (45 checks, 70 s, result /tmp/c16-check/obs-chain/result.json)
```

### docs

```text
NOTE: docs/csv-schema.md is current
NOTE: docs/timeout-budget.md and docs/capacity-table.md are current
NOTE: docs/fault-matrix.md is current
NOTE: docs/fleet-guarantees.md is current
```

### site

```text
built 35 pages into /tmp/c16-check/site
```

## Final workspace and resource check

Repository HEAD and tracked contents unchanged; `git status --short` clean. All checker-started Go jobs, stack processes and compose projects completed. Docker container IDs after testing equal the four pre-existing IDs; no checker containers or networks remain. Docker volume inspection found zero volumes created since the checker started. Scratch removal is verified below. No commits, pushes or merges performed.

Final verification: `/tmp/c16-check/` removed; worktree clean at the original HEAD; Docker container set exactly equals the four pre-existing containers. No checker-created volume remains.
