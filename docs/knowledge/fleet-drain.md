# Fleet configuration and graceful drain (chunk 13, 2026-11-29)

Facts a later builder needs. Record: `agent_work/chunks/c13-fleet-drain/NOTES.md`.

## Fleet configuration (`internal/config`)

- The fleet block is the four keys of PLAN 8.1; N is read only from `fleet.instances` at load.
  Divisions are integer floor: `pool.connections` (when omitted), the pool's connect rate,
  `retry.floor` (only while `retry.policy` is on) and `rate_gate.rate_per_s`. Every remainder is
  a `File.Warnings()` line; so is an explicit `pool.connections` below its share (unused budget)
  and `backend_connections + instances x pool.max_cancels + 3 > backend_max_connections`
  (cancel connections live outside the pool; a warning, not a refusal).
- `fleet.instances` above 4096 is refused naming `fleet.instances`; a derived budget is computed
  only when both factors are in range, so no product overflows.
- The drain bound is `timeouts.statement + 1s` (`proxy.Timeouts.DrainBound`, saturating). The
  rows `queue_wait`, `idle_in_transaction`, `client_write`, `cleanup`, `reset` < drain bound are
  in `Timeouts.Nesting()` (and the generated doc). `internal/config` REFUSES a file where one does
  not hold, naming the inner key (`File.validateDrainNesting`). `proxy.Config.Validate` (the engine
  config unit tests build directly) does not check the drain rows, so engine tests may still run a
  statement deadline shorter than the queue wait. A gateway config with a long queue wait needs a
  statement deadline above it (chunk 11's tier R gateways: queue_wait 60 s, statement 60 s), and
  one with a short statement deadline needs every inner wait below statement + 1 s.
- `File.FleetSnapshot()` feeds the component `fleet` (`internal/obs/fleetsrc`): budgets merge by
  max, this instance's shares by sum.

## The engine's drain (`internal/proxy/drain.go`)

- `EvDraining{On: true}` starts a drain once: the draining stage refuses new work from idle
  clients (`53M05`, then the client is closed), every request already open is flagged, the pool
  core is told (`pool.Drain`) and a `tDrain` timer is armed at the bound. `On: false` ends it.
- The drain is complete when queued, in flight, coalesced, in transaction, retry pending and
  lent are all zero and the pool core holds no connection (and no cancel connection); then the
  remaining idle and startup clients are closed with `CloseClientDrained`. At the bound every
  client with work is closed with `CloseClientDrainCut`. `Engine.Drained()` says so; the shell
  reads it after every step. A timer due at the same instant as the bound fires first (the bound
  re-arms itself), so a deadline equal to the bound is timed out, not cut.
- Classes: a flagged request ends in exactly one of served, refused fast, timed out (it ended
  inside the firing of a `tQueueWait`, `tDBStatement`, `tClientIdleTx` or `tCoalesce` timer),
  cut (closed by the bound or by `Shutdown`) or other. Every end site calls `drainEnded`; a
  coalescer handoff moves the flag (`drainHandoff`). `Engine.Invariants` scans the flagged
  requests against the `DrainOpen` gauge, so a missed end site fails the next event.
- Once the drain has ended (`dr.done`) or `Shutdown` began, `dispatch` lends nothing and `dialMore`
  dials nothing (`Engine.closingDown`): closing clients one by one would otherwise release a
  connection to a queued request that is cut on the next iteration.
- `ReqCut` / `TxCut` count every client the proxy closed with work outstanding at the bound or
  at `Shutdown`, drain or not: the drain-off arm uses them.
- Cheap accessors for fleet checks: `Engine.DBInUse`, `CancelsOpen`, `PoolDials`; `Engine.Invariants`
  now checks `e.snap` directly and the pool core's `Counts()` (no histogram copies per event).

## The pool core (`internal/pool/drain.go`)

- `Pool.Drain` / `Undrain`; while draining and nothing waits (`waiting` from `Demand` and the
  engine's queue length from `Pool.Queued`), idle connections close with `CloseDrain` and no
  dial starts (also no half-open trial). A released connection is reset first, then closed.
- `FuzzPoolOps` does not decode a drain operation (`TestPoolDrainIsNotDecodedFromFuzzInput`); the
  drain is covered by `TestPoolDrainAgreesWithTheModel`.

## The shell (`internal/shell/drain.go`) and the binary

- `Shell.RunDrain(drain, stop)`: `drain` done → `Drain()`: post `EvDraining`, publish at once,
  close the client listener only (the listener check reads degraded, not failed, so `/healthz`
  stays 200), arm the bound on the shell's clock; exit at `Engine.Drained()` or the bound;
  `stop` done → close at once (the second signal). `Shell.Run` is unchanged (the plain stop).
- The shell publishes and closes the listener before it checks whether the drain already ended;
  when the drain ends by itself (not at the bound) it waits, until the bound at most, for the
  writers of the connections the engine closed, so the last replies reach their clients before
  `Close` aborts every connection.
- `cmd/mini-gateway`: one signal channel counts both signals (`signalContext`): the first SIGTERM
  or SIGINT drains, a second stops at once; exit 0.

## The simulator fleet (`internal/proxy/proxysim/fleet.go`)

- `proxysim.Config.Name` gives a harness its own address, stream label (`proxysim/engine/<name>`),
  quiesce, invariant and state names; the default `""` keeps every one-instance byte.
- `BuildFleet` runs N harnesses on one sim and one fake with the invariant `proxysim.fleet`
  (sum of `DBInUse` <= `Budget`, and the fake's `ConnsOpen` less every engine's cancel
  connections <= `Budget`; `FleetConfig.DirectClients` skips the second for a direct arm). `Kill` resets every socket and drops later events; a killed
  harness counts its frozen connections until `Restart`, which refuses while the database still
  holds them. `Harness.Drain(done)` and `Stop` model the shell's drain in tier S.
- `simrun.Fleet` flushes N collectors into one run directory (`run.csv` instances = N); shared
  sources (kernel, net, fake, clients) sit on instance `sim-1`.

## Scenario facts (`test/e2e/c13_*`)

- The shipped coalescer folds identical reads: give every client its own key (`ownRead`) unless
  the scenario is about coalescing.
- Closed-loop clients with equal think times phase-lock; add `Jitter`.
- After a kill nobody returns to the restarted instance unless clients re-home (`Rehome`).
- A request that crosses the close of an idle client at the end of a drain is lost before any
  reply (`crossed`), never accepted; it is not a cut.
- Fleet scenarios run only with `RUN_DIR` set (the sweep) or `-seed=N`; G3 skips them. The gate
  runs 2 seeds (`fleetSeeds`) and replays (runs twice, digests and files compared) only the first
  seed of the list; `MG_FLEET_SEEDS=N` with `DST_SEEDS=N` lifts the cap for a hand sweep.
- A fleet run stops its periodic flush once the load has ended and settled (`simrun.Options.StopFlushing`);
  otherwise the pool's 180 s idle timeout keeps the simulator busy and every interval flushes.
  The final flush still happens. `FleetSpec.FlushAt` adds flushes at exact instants.
- Arms that a SQL check compares share one scenario name (`fleet-fair` base/pinned, `fleet-gate`
  base/pinned/undivided): `csv-assert.sh` gives each SQL folder only its own scenario's runs.

## Arbitration closure safeguards (2026-11-29)

The final arbitration is
`agent_work/chunks/c13-fleet-drain/ARBITRATION-1.md`. A pool release can emit
new dial or maintenance actions while clients are being closed; guarding only
the dispatcher and fixed-set dialer does not cover the pool core. Closure
guards now include the absolute drain deadline, because other due timers run
before the drain timer at the same instant. Pool actions other than closes,
database writes, direct lending, and held-flight promotion stop at closure.
Both pool implementations close residual connections at drain completion.

The randomized drain harness uses the real pool core with MaxCancels=1 so the
cancel cap is reachable. Removing the coreExec closure guard fails seed 5.
Action batches must be observed before driving recursive acknowledgments:
otherwise a nested step can finish draining before the observer sees an earlier
action in the outer batch.

RunDrain's stop context must reach every graceful network wait, including the
last client replies and HTTP admin shutdown. The shell captures one flush
deadline before starting the drain, then arms its timer for the remaining time.
Plain Close still joins resource teardown and final CSV output. The retry-storm
scenario now has the same full scalar/histogram merge assertion as other fleets.
