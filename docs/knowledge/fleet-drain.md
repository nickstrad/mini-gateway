# Fleet configuration and graceful drain (chunk 13, 2026-11-29)

Reference notes before touching fleet config validation, engine/pool/shell drain, or the multi-instance scenarios. Full record: `agent_work/chunks/c13-fleet-drain/NOTES.md`.

## Fleet configuration (`internal/config`)

- The `fleet` block holds the four keys from `PLAN.md` section 8.1 (`instances`, `backend_connections`, `connect_rate_per_s`, `backend_max_connections`). `N` is read only from `fleet.instances` at config load; neither `internal/proxy` nor `internal/shell` reads the `fleet` block.
- Fleet-wide budgets are divided by `N` using integer floor division: `pool.connections` (when omitted), the pool's connect rate, `retry.floor` (only while `retry.policy` is on), and `rate_gate.rate_per_s`. Every non-zero remainder produces a `File.Warnings()` line, as do an explicit `pool.connections` below its share (unused budget) and `backend_connections + instances * pool.max_cancels + 3 > backend_max_connections` (cancel connections open outside the pool cap; this warns rather than refusing).
- `fleet.instances` above `4096` is refused naming `fleet.instances`. An omitted `fleet.backend_connections` is derived from `pool.connections * instances` only when both factors are in range, avoiding integer overflow and suppressing spurious errors on the derived budget.
- The drain bound is `timeouts.statement + 1s` (`proxy.Timeouts.DrainBound`, saturating at `math.MaxInt64`). The nesting rows `queue_wait`, `idle_in_transaction`, `client_write`, `cleanup`, and `reset` `< drain bound` appear in `Timeouts.Nesting()` and `docs/timeout-budget.md`. `internal/config` refuses any file where a row fails, naming each violating inner key (`File.validateDrainNesting`). `proxy.Config.Validate` (which engine unit tests construct directly) does not enforce the drain rows so unit tests can run a statement deadline shorter than a queue wait. Any gateway config with a long queue wait needs a statement deadline above it (such as `queue_wait` 60 s and `statement` 60 s), and a short statement deadline requires every inner wait to sit strictly below `statement + 1s`.
- `File.FleetSnapshot()` feeds component `fleet` (`internal/obs/fleetsrc`): configured fleet budgets merge by max, and per-instance shares merge by sum.

## Engine drain (`internal/proxy/drain.go`)

- `EvDraining` with `On` true starts a drain once: the draining stage refuses new work from idle clients with `53M05` and closes the client, every already-open request is flagged, the pool core receives `Pool.Drain`, and the `tDrain` timer is armed at `now + DrainBound`. `On` false ends draining.
- Drain completes naturally once queued, in-flight, coalesced, in-transaction, retry-pending, and lent counts are all zero and the pool core holds no database or cancel connection; remaining idle and startup clients then close with `CloseClientDrained`. At the drain bound, every client still holding work closes with `CloseClientDrainCut`. `Engine.Drained()` reports completion, and the shell checks it after every step. Any timer due at the same instant as the bound runs first (`drainBoundFired` re-arms `tDrain` for `e.now`), so a deadline equal to the bound is classified as timed out rather than cut.
- Outcome accounting: every flagged request ends in exactly one class—`served`, `refused_fast`, `timed_out` (ended inside the firing of `tQueueWait`, `tDBStatement`, `tClientIdleTx`, or `tCoalesce`), `cut` (closed by the drain bound or `Shutdown`), or `other`. Every exit calls `drainEnded`; a coalescer handoff transfers the flag via `drainHandoff`. `Engine.Invariants` counts live flagged requests against the `DrainOpen` gauge on every event so any missed exit fails immediately.
- Once a drain finishes (`dr.done`), `Shutdown` begins, or the clock reaches the drain bound (`Engine.closingDown`), `dispatch` lends nothing and `dialMore` dials nothing; otherwise closing clients one by one would release a connection to a queued request that gets cut on the next loop iteration.
- `ReqCut` and `TxCut` count every client closed with work outstanding at the drain bound or at `Shutdown`, whether or not a drain ran (the drain-off ablation arm relies on them).
- Fleet invariants read cheap accessors `Engine.DBInUse`, `CancelsOpen`, and `PoolDials`; `Engine.Invariants` inspects `e.snap` directly and reads the pool core's `Counts()` without copying histograms on every event.

## Pool core (`internal/pool/drain.go`)

- `Pool.Drain` and `Pool.Undrain` toggle draining. While draining with nothing waiting (`waiting` from `Demand` and the engine's queue length from `Pool.Queued` are both zero), idle connections close immediately with `CloseDrain`, and the pool starts no new dials and no half-open breaker trials. A released connection finishes its reset first, then closes if nothing is waiting.
- `FuzzPoolOps` does not decode a drain operation (`TestPoolDrainIsNotDecodedFromFuzzInput`); pool drain is tested against the independent reference model in `TestPoolDrainAgreesWithTheModel`.

## Shell (`internal/shell/drain.go`) and binary (`cmd/mini-gateway/main.go`)

- `Shell.RunDrain(drain, stop)` begins draining when `drain` cancels (`Shell.Drain()`): it posts `EvDraining`, publishes the degraded snapshot immediately, closes only the client listener (the listener health check reports `degraded`, not `failed`, so `/healthz` stays HTTP `200`), arms the bound timer on the shell's clock, and exits at `Engine.Drained()` or the bound. Cancelling `stop` (the second signal) closes immediately. `Shell.Run` remains unchanged for callers that want a plain stop.
- `beginDrain` publishes and closes the client listener before checking whether the drain has already finished. On a natural drain completion (not at the bound), `flushClients` waits—until the drain bound at most—for engine-closed client writers to finish writing their last replies before `Close` aborts sockets.
- `cmd/mini-gateway` counts signals on one buffered channel (`signalContext`): the first `SIGTERM` or `SIGINT` cancels `drain`, the second cancels `stop`, and clean shutdown exits `0`.

## Simulator fleet (`internal/proxy/proxysim/fleet.go`)

- `proxysim.Config.Name` gives each harness its own simulated address, trace stream label (`proxysim/engine/<name>`), and quiesce, invariant, and state names; leaving it empty preserves single-instance output byte-for-byte.
- `BuildFleet` runs `N` harnesses on one simulator and one `fakepg` server with the `proxysim.fleet` invariant checking both that the sum of `DBInUse` stays within `Budget` and that `fakepg`'s `ConnsOpen` minus all engines' cancel connections stays within `Budget` (`FleetConfig.DirectClients` disables the database-side check for direct comparison arms). `Kill` resets every socket and drops later events; a killed harness counts its frozen connections until `Restart`, which refuses to launch while the database still holds sockets from the dead instance. `Harness.Drain` and `Stop` model shell drain in tier S.
- `simrun.Fleet` flushes `N` collectors into one run directory (`run.csv` records `instances = N`); shared sources (kernel, net, fake, clients) attach to `sim-1`.

## Scenario facts (`test/e2e/c13_*`)

- Because the binary's coalescer folds identical reads by default, give each client its own key (`ownRead`) unless the scenario tests coalescing.
- Closed-loop clients with identical think times phase-lock; add `Jitter`.
- After a kill, traffic does not return to a restarted instance unless clients re-home (`Rehome`).
- A request sent on an idle client socket as drain ends and closes it is lost before acceptance (`crossed`), not a mid-answer cut.
- Fleet scenarios run only when `RUN_DIR` is set (sweeps) or `-seed=N` is passed; G3 skips them. The gate runs 2 seeds (`fleetSeeds`) and verifies replay determinism (two runs with digests and files compared) on the first seed of the list; setting both `MG_FLEET_SEEDS=N` and `DST_SEEDS=N` raises the cap for a manual sweep.
- `simrun.Options.StopFlushing` halts periodic flushes once load has ended and settled so the pool's 180 s idle timeout does not keep flushing idle intervals; the final flush still runs, and `FleetSpec.FlushAt` adds flushes at exact instants.
- Arms compared by a single DuckDB SQL check must share one scenario name (`fleet-fair` base/pinned, `fleet-gate` base/pinned/undivided), because `csv-assert.sh` passes each SQL folder only the runs matching its scenario name.

## Closure safeguards

- Releasing a pool connection while closing clients can emit new dial or maintenance actions through the pool core, so guarding only `dispatch` and the fixed-set dialer is not enough. `Engine.closingDown()` also checks the elapsed drain bound directly because other timers due at the same instant run before `tDrain`. Once closing, `coreExec` accepts only close actions, `writeDB` rejects all writes, direct checkout and dispatch refuse new lends, and held coalescer flights do not promote. Both `FixedSet` and the pool core close residual connections when a drain ends.
- The randomized drain test (`TestDrainRandomStagesFlightsRetriesLimitAndTransactionsKeepTheInvariantsTheClassesAndQuiesce`) runs the real pool core with `MaxCancels = 1` so the cancel cap is exercised; removing the `coreExec` closure guard fails seed 5. Action observers inspect an emitted action batch before driving recursive acknowledgments so a nested step finishing the drain cannot hide an earlier action from the outer batch.
- `RunDrain` threads `stop` into every graceful network wait, including `flushClients` and admin HTTP shutdown (`closeWithStop`). `beginDrain` captures one `flushBy` deadline before stepping, publishing, or closing the listener, then arms the bound timer for the remaining time. Plain `Close` still joins worker goroutines and finishes final CSV output. `test/analysis/fleet-retry-storm/merge.sql` checks the same full scalar and histogram merge laws as every other fleet scenario.
