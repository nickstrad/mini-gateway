# Prose pass notes — c13-fleet-drain

## Run A — comments

Commented the Go code added or changed in chunk 13 (comments only; zero AST delta from `c4de08d`).

### Packages commented

1. `internal/config` (`4eb8196`): `fleet.go` (`FleetSnapshot`, `deriveFleetBudget`, `cancelReserveWarning`), `validate.go` (`budgetUnset` guard), `fleet_test.go`, `static_test.go`.
2. `internal/pool` (`613b957`): `drain.go` (`Drain`, `Draining`, `Queued`, `Undrain`, `Counts`, `drainQuiet`), `config.go` (`PlantDrainKeepsIdle`), `pool.go` (`CloseDrain`), `snapshot.go` (`Draining`), `drain_test.go`.
3. `internal/proxy` (`ad726a3`): `drain.go` (`DrainSlack`, `DrainBound`, `DrainNestingErrors`, `Drained`, `DrainStartedAt`, `closingDown`, `drainBoundFired`, `endDrain`, drain plants, `NumClientPhases`, `ClientPhaseName`), `fleet.go` (`DBInUse`, `CancelsOpen`, `PoolDials`), `config.go` (`CloseClientDrained`, `CloseClientDrainCut`, `CloseDBDrained`), `corepool.go` (`coreExec` closure guard), `dbconn.go` (`writeDB` closure guard), `lease.go` (`dispatch` closure guard), `snapshot.go` (drain fields), `drain_test.go`, `drain_ops_test.go`, `drain_repair_test.go`.
4. `internal/proxy/proxysim` (`a78ca7d`): `fleet.go` (`FleetPlant`, `FleetConfig`, `Fleet`, `FleetName`, `FleetInstance`, `BuildFleet`, `Addr`, `Addrs`, `Live`, `Kill`, `Restart`, `InUse`, `databaseBound`, `Peak`, `PeakWithCancels`, `Finish`, `Stop`, `Generations`), `kill.go` (`Name`, `Dead`, `Kill`, `Drain`, `Stop`), `proxysim.go` (`Config.Name`), `fleet_test.go`, `fleet_relay_test.go`.
5. `internal/shell` (`ed4c3f5`): `drain.go` (`Drain`, `DrainDone`, `RunDrain`, `beginDrain` ordering and `flushBy` deadline capture, `flushClients`), `admin.go` (`stopAdmin` stop-context derivation), `drain_test.go`, `drain_repair_test.go`.
6. `cmd/mini-gateway` (`b466502`): `main.go` (`signalContext` single-channel two-signal handling), `main_test.go` (`TestCheckPrintsEveryRemainder`).
7. `internal/obs/...` (`13dd366`): `fleetsrc/fleetsrc.go` (package doc comment + exported types/functions), `fleetsrc/fleetsrc_test.go`, `enginesrc/drain.go` (`MetricDraining`, `CheckDraining`, `DrainRule`), `enginesrc/drain_test.go`, `simrun/fleet.go` (`FleetInstance`, `FleetRun`, `Fleet`, `Check`), `simrun/simrun.go` (`Options.StopFlushing`), `merge_reference_test.go`.
8. `test/analysis/report` (`ed3dc82`): `report_test.go` (all 9 fleet report tests).
9. `test/e2e` (`19cb84c`, `149bd32`): `c13_client.go`, `c13_fleet.go`, `c13_merge.go`, `c13_more.go`, `c13_real.go`, `c13_retry.go`, `c13_scenarios.go`, `c13_steady.go`, `opfuzz.go` (`OpDrain`), `c13_doc_test.go`, `c13_fleet_test.go`, `c13_nesting_test.go`, `c13_retry_test.go`, `c13_tierr_test.go`.

### Left out or narrowed

- Unexported one-line helpers and straightforward call-site hooks in existing files (`internal/config/config.go`, `internal/config/pool.go`, `internal/proxy/client.go`, `internal/proxy/coalesce.go`, `internal/proxy/contracts.go`, `internal/proxy/engine.go`, `internal/proxy/timers.go`, `internal/shell/engine.go`, `internal/shell/shell.go`, `internal/obs/catalog/catalog.go`, `internal/obs/enginesrc/enginesrc.go`, `internal/obs/metric.go`, `internal/obs/poolsrc/poolsrc.go`, `internal/obs/simrun/wire.go`, `test/e2e/realtier.go`) were left without redundant inline comments where the surrounding code and doc comments already make behaviour clear.
- Earlier tests that already had doc comments (`internal/proxy/engine_test.go`, `cmd/mini-gateway/main_test.go`'s `TestSignalsEndTheRunContext`, `test/e2e/c06a_mgctl_test.go`, `test/e2e/c11_tierr_test.go`, `test/e2e/tierr_test.go`) were left untouched.
- All comments describe current software behaviour only (no process history).

### Commands run

- `PATH=/usr/local/go/bin:$PATH gofmt -l internal test cmd` (printed nothing after formatting `test/e2e/c13_steady.go`)
- `PATH=/usr/local/go/bin:$PATH go build ./...` (exit 0)
- `PATH=/usr/local/go/bin:$PATH go vet ./internal/... ./cmd/... ./test/e2e/` (exit 0)
- `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 20m ./internal/config/ ./internal/pool/ ./internal/shell/ ./internal/obs/fleetsrc/ 2>&1 | tail -n 8` (all 4 packages ok: `internal/config` 0.588s, `internal/pool` 4.929s, `internal/shell` 3.098s, `internal/obs/fleetsrc` 0.009s)
- `astdiff` (`tools/detlint/cmd/astdiff`) comparing `c4de08d` against working tree (exit 0, identical syntax trees)

## Run B — chapter and pages

### What was written

1. `book/chapters/13-fleet-and-drain.md` and `book/manifest.json` (`db67cb7`): wrote Chapter 13 ("Three proxies, one database: what multiplies, weakens and survives") covering static fleet division and validation, graceful drain across engine/pool/shell/binary, short real excerpts from `internal/config/fleet.go`, `internal/proxy/drain.go`, and `internal/shell/drain.go`, the measured fleet-guarantee summary table from `docs/fleet-guarantees.md`, real outputs of unit and three-instance tier S tests, tier R and steady-state soak summaries, and ten stated limits. Flipped chapter 13's `status` to `"live"` in `book/manifest.json`.
2. `docs/knowledge/fleet-drain.md` (`cf59171`): rewrote the builder reference note in Clarity rewrite mode, keeping every technical fact, identifier, number, and caveat while removing process-history framing from the closure-safeguards section.
3. `README.md` (`cf59171`): added Chunk 13 to the landed-chunks list, removed the sentence saying fleet drain (Chunk 13) remained a pass-through seam, and added Chapter 13 to both live-chapter lists.

### Claims narrowed or left out

- **Hot-key coalescing across N instances:** stated as at most `N` database reads per burst under `relaxed` joins (measured 3 at N=3, 1 at N=1) and at most `2N` under `strict` joins (measured 6 at N=3, 2 at N=1) because a held second flight promotes; never claimed `N` for both modes.
- **Accepted work during graceful drain:** stated that work accepted before drain finishes normally only if it completes inside `timeouts.statement + 1s` *and* the admission queue rule does not shed it first (`53M01`), since the queue rule remains active while draining.
- **Cancel-connection headroom:** explicitly noted that the storm scenario sends no `CancelRequest` and hits no statement deadline (so its 24 of 120 peak reflects zero active cancels), and that fleet cancel headroom relies on the load-time warning (`backend_connections + N * pool.max_cancels + 3 > backend_max_connections`) and per-instance `pool.max_cancels`.
- **Closure and teardown bounds:** stated that second-signal teardown cancels graceful network waits (`flushClients` and admin HTTP shutdown) while plain resource cleanup still joins worker goroutines and closes CSV output, without claiming instantaneous exit under a blocked filesystem or a custom listener/dialer that ignores cancellation.
- **Tier R measurements:** reported exact recorded counts and exit durations from `NOTES.md` without asserting host-sensitive timing ratios.
- **Omitted:** no mention of dynamic membership, runtime coordination, future designs, chapters 14+, or process history (reviews, adversarial runs, repair rounds, arbitration). No `.go` file or generated doc was modified.

### Commands run

- `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 2m -v -run '^(TestFleetDivisionIsExactAtTheEdges|TestFleetCancelConnectionsWarnBesideTheReserve|TestFleetEveryDividedBudgetReportsItsRemainder|TestFleetTimeoutsNestInsideTheDrainBound|TestFleetIsStaticTheEngineAndShellNeverReadTheFleetBlock)$' ./internal/config` (PASS, 0.018s)
- `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 2m -v -run '^(TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft|TestDrainBoundCutsATransactionStillOpenAndNotBefore|TestDrainAStatementWhoseDeadlineIsTheBoundTimesOutAndIsNotCut|TestDrainSecondSignalCutsWorkInProgressAndConserves|TestDrainBoundForwardsNoQueuedWriteWhileItClosesTheClients|TestPoolCoreStopWithCancelCapAndQueuedDemand)$' ./internal/proxy` (PASS, 0.034s)
- `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 2m -v -run '^(TestDrainSignalDegradesHealthClosesTheListenerAndRefusesNewWorkUntilWorkEnds|TestDrainEndsAtTheBoundAndCountsTheCut|TestDrainSecondSignalStopsAtOnce|TestDrainEndWritesTheLastRepliesBeforeItCloses|TestDrainSecondSignalInterruptsFinalReplyFlush|TestDrainSecondSignalInterruptsAdminShutdown)$' ./internal/shell` (PASS, 0.576s)
- `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 5m -v -run '^(TestScenarioFleetStorm|TestScenarioFleetHotKey)$' ./test/e2e -seed=1` (PASS, 5.680s; strict 6 / relaxed 3 / off 12, storm peak 24 of 24)
- `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 5m -v -run '^(TestScenarioFleetRollingRestart|TestScenarioFleetKill|TestScenarioFleetFairShare)$' ./test/e2e -seed=1` (PASS, 34.478s; fair spread 892/1779 vs pinned 298/1743, kill 58% / sheds 187 / cut 4 / maxWait 94.79ms / peak 12, rolling restart drain cut 0 vs drain off 5+8=13)
- `scripts/site.sh /tmp/opencode/c13-site` (exit 0, built 32 pages; `book/13-fleet-and-drain.html` built and listed in `pages.txt` and `book/index.html`)
- `PATH=/usr/local/go/bin:$PATH gofmt -l internal test cmd` (empty)
- `PATH=/usr/local/go/bin:$PATH go build ./...` (exit 0)
