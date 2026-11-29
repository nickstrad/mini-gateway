# Chunk 10 prose notes

## Run A — comments

Commented the Go files added or changed by chunk 10 across five packages (comments only; no code, names, imports, or test logic changed).

### Files commented

- `internal/admission` (commit `32c43ce`): `limit.go`, `gate.go` (checked existing edits and clarified lazy eviction wording on `Gate`, the sink-only heap fix in `Allow`, and `Quiesce`), `queues.go` (`advance` time-at-floor hook), `snapshot.go` (`Limit` and `Gate` fields), `limit_test.go`, `fuzz_limit_test.go`, `gate_test.go`.
- `internal/config` (commit `ee2b2a1`): `limit.go` (checked existing edits), `limit_test.go`, `join_limit_test.go`.
- `internal/obs/admsrc` (commit `338b7d0`): `limit.go` (checked existing edits), `limit_test.go`, `join_health_test.go`.
- `internal/proxy` (commit `919b2eb`): `limit.go` (checked existing edits), `lease.go` (gate-before-coalesce ordering, per-attempt reset of `req.paused`/`req.errored` in `forward`, `limitSent` accounting for forwards/retries vs. followers, and `limitLost` before retry offer in `leaseFailed`), `engine.go` (`limitAccount` on every event in `begin`), `client.go` (`limitClientGone` in `activeGone`), `limit_test.go`, `join_limit_test.go`, `join_limit_ops_test.go`, `join_limit_repair_test.go`.
- `test/e2e` (commit `3639023`): `c10_limit.go` (exported constants, arms, specs, runner, `BinaryDefaults`, and non-obvious scenario settings for `LimitReplyGrace`, `coalesce.ModeOff`, `LimitDefaultsIdle`, and `LimitDefaultsStartup`), `c10_limit_test.go`, `c10_rerun_test.go`, `c10_tierr_test.go`.

### Left out

- `internal/admission/limit_model_test.go` and `internal/admission/gate_model_test.go` contain only unexported reference-model helpers with no `Test*` or `Fuzz*` functions, so they were left unchanged.
- Already-landed files in `internal/proxy` where chunk 10's hooks are self-explanatory (`admission.go`, `config.go`, `fairness.go`, `contracts.go`, `corepool.go`, `dbconn.go`) were left unchanged to avoid clutter.
- Nothing in the comments went beyond what the code and `NOTES.md` support.

### Commands run

- `gofmt -w` and `go vet` per package before each commit.
- `gofmt -l internal test cmd` (empty).
- `go build ./... && go vet ./internal/admission/ ./internal/proxy/ ./internal/config/ ./internal/obs/admsrc/ ./test/e2e/` (green).
- `go test -count=1 -timeout 20m ./internal/admission/ ./internal/config/ ./internal/obs/admsrc/ 2>&1 | tail -n 8` (all three packages green: `internal/admission` 8.963s, `internal/config` 0.294s, `internal/obs/admsrc` 0.448s).
- Diff audit against `dea332a` confirming only comment lines and `gofmt` struct/const alignment changed across the 25 modified `.go` files.

## Run B — chapter and pages

Wrote Chapter 10, updated the book manifest and README, revised the chunk 10 knowledge note in Clarity rewrite mode, and verified the site build. No `.go` file was touched.

### Files written or updated

- `book/chapters/10-adaptive-limit.md` and `book/manifest.json` (commit `fd8d8ea`): wrote Chapter 10 ("Letting the database set the limit") covering the two-loop/two-signal design, pure integer AIMD (`internal/admission/limit.go`), optional GCRA rate gate with lazy bounded heap eviction (`internal/admission/gate.go`), engine wiring and composition with shared reads (Chapter 11) and retries (Chapter 12), observability/conservation laws, unit/model/fuzz/tier S/tier R verification with real excerpts and command output, and nine stated limits. Set chapter 10 to `live` in `book/manifest.json`.
- `README.md` and `docs/knowledge/adaptive-limit.md` (commit `e9c52c2`): added Chunk 10 to the landed chunks list in `README.md`, added Chapter 10 to both live-chapter lists, corrected the pass-through stage seam sentence to name only fleet drain (Chunk 13), and rewrote `docs/knowledge/adaptive-limit.md` in Clarity rewrite mode preserving all facts, numbers, and caveats while aligning eviction wording (`GateEvictPerOp` + 1 at cap) and the join's per-attempt `forward` reset / handoff `req.sent` preservation with the current code.

### Claims narrowed or left out for lack of evidence

- **Shipped defaults vs. 200 ms stall:** Stated as a limit of the software that under the binary's shipped defaults (`queue.interval` 100 ms), quiet requests waiting through a stall longer than `queue.interval` are shed (`53M01`) by the queue rule in every arm (`limit-defaults-stall`: 0 of 60 shed through a 50 ms stall; 8 of 60 shed through a 200 ms stall in adaptive and static, 1 of 60 alone). Named the exact `queue.interval`, `limit.threshold`, `limit.min_interval`, and `coalesce.mode` settings used by `limit-noisy-stall`, `limit-calm-stall`, `limit-defaults-stall`, and tier R.
- **Fall and recovery visibility:** Claimed the clean drop-and-recovery curve (`32 -> 11 -> 32` over 24 completions) only for `limit-calm-stall` (where pre-stall round trips stay below `limit.threshold`), not for the 5,000/s saturated flood where the limit already oscillates before the stall.
- **Rate-gate eviction bound:** Stated strictly as at most 4 paid-off states per arrival (plus at most 1 more for a newcomer at `rate_gate.max_tenants`), so `n` expired states clear after at most `ceil(n/4)` arrivals (or immediately on `Sweep` / `Close`).
- **Dial-rate coupling and non-preemption:** Stated that raising the limit does not by itself open connections (recovery also depends on `pool.dial_rate`), that a lowered limit bounds new lends only without preempting running work, and that resets/checks occupy database slots outside the limit.
- **Composition with shared reads and retries:** Stated that a shared read is one statement/sample with followers not counted in flight, that a pre-forward zero-byte refusal counts as a connection fault and its retry as a second statement, that held retries and flight owners ask for no connection until a raise or their own deadline, that the rate gate stands ahead of coalescing and never gates a retry twice, and that the heavy stall scenarios intentionally set `coalesce.mode off` while `limit-defaults-stall` runs full defaults.
- **Left out:** Multi-instance fleet convergence measurements (Chapter 13 is not built yet, so no link or claim of existing fleet measurements was made); tier R numbers are cited from recorded evidence as single runs on a shared 4-core host (medium confidence) rather than re-run in this pass; no making-of narrative (agents, reviews, attacks, or repair rounds) appears in the book chapter.

### Commands run

- `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 2m -v -run '^(TestLimitLatencyStep|TestLimitEqualityCases|TestLimitPlantsAreCaught|TestLimitIsTheSame|TestGateWindowBound|TestGateBurstAfterAQuietHour|TestGateExpiredStates|TestGateCapRefusesNewcomers|TestGatePlantsAreCaught)' ./internal/admission` — pass (0.525s).
- `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 5m -v -run '^(TestScenarioLimitNoisyNeighbourBackendStall$|TestScenarioLimitFallsOnTheStallAndRecoversAfterIt$|TestScenarioLimitUnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval$|TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff$|TestCanaryLimitPlantsFailTheStallScenario$)' ./test/e2e -seed=1` — pass (37.076s).
- `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 2m -v -run '^(TestJoinLimitOneFlight|TestJoinLimitAZeroByteRefusal|TestJoinGateStandsBefore|TestJoinGateARetry|TestJoinLimitAnError|TestLimitASlowReadingClient|TestLimitALoweredLimitPreemptsNothing)' ./internal/proxy` — pass (0.035s).
- `PATH=/usr/local/go/bin:$PATH scripts/site.sh` — built 31 pages into `_site`, confirmed `book/10-adaptive-limit.html` in `_site/pages.txt` and `_site/book/index.html`.
- `gofmt -l internal test cmd` (empty) and `go build ./...` (pass).

## Run C — the slow-statement limit

Added the all-slow-workload stated limit and simulator test citations to Chapter 10, rewrote the matching knowledge-note bullet in Clarity rewrite mode, and added/restored Go doc comments on the new and updated `test/e2e` code (comments only; no code tokens changed).

### Files written or updated

- `book/chapters/10-adaptive-limit.md` (commit `7dcbcf0`): added stated limit 10 describing how an all-slow workload holds the adaptive limit at its floor (with the Postgres 17 measurements, conditions, `limit.threshold` mitigation, shipped-defaults shedding/recovery behavior, and the `pool.connections <= 2` floor-equals-ceiling note), tightened stated limit 4 so it names both the threshold and `2 * in_flight >= limit` conditions for increases, and added a tier S bullet naming `TestScenarioLimitSlowStatementsHoldTheLimitAtItsFloorUnlessTheThresholdIsAboveThem` and `TestScenarioLimitSlowStatementsUnderTheShippedDefaultsShedAndTheLimitRecovers` in `test/e2e/c10_slow_test.go`.
- `docs/knowledge/adaptive-limit.md` (commit `764dccd`): rewrote the slow-statement bullet in Clarity rewrite mode while preserving every fact, condition, and both test names.
- `test/e2e/c10_slow_test.go`, `test/e2e/c10_limit.go`, `test/e2e/c10_tierr_test.go`, `test/e2e/c11_tierr_test.go` (commit `26f0164`): added doc comments on both slow-statement tests and helpers (`slowSpec`, `slowDefaultsSpec`, `runSlow`, `runSlowTwice`) in `c10_slow_test.go`, documented `limitShortBaselineSpecs` and restored the doc comment on `LimitBaseline` in `c10_limit.go`, added the three-attempt / per-attempt count-check sentence to `TestTierRHeadline3QuietP99FIFOAgainstTheFullStack` in `c10_tierr_test.go`, and commented `c11LimitAbove` in `c11_tierr_test.go`.

### Commands run

- `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 10m -run '^TestScenarioLimitSlow' ./test/e2e 2>&1 | tail -n 5` — pass (`ok github.com/nickstrad/mini-gateway/test/e2e 26.483s`).
- `PATH=/usr/local/go/bin:$PATH gofmt -l internal test cmd` — empty.
- `PATH=/usr/local/go/bin:$PATH go build ./...` — pass.
- `PATH=/usr/local/go/bin:$PATH go vet ./test/e2e` — pass.
- `PATH=/usr/local/go/bin:$PATH scripts/site.sh 2>&1 | tail -n 10` — `built 31 pages into /root/Software/mini-gateway-work/c10/_site`.
- `git status --short` — empty.
