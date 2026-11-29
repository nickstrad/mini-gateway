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
  in `Timeouts.Nesting()` (and the generated doc); one that does not hold is a `Warnings()` line
  (`Timeouts.DrainNestingErrors`), never a refusal: earlier chunks' configs (tier R queue_wait
  60 s, statement 1 s) and many engine tests run a statement deadline shorter than the queue wait.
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
- `ReqCut` / `TxCut` count every client the proxy closed with work outstanding at the bound or
  at `Shutdown`, drain or not: the drain-off arm uses them.
- Cheap accessors for fleet checks: `Engine.DBInUse`, `CancelsOpen`, `PoolDials`; `Engine.Invariants`
  now checks `e.snap` directly and the pool core's `Counts()` (no histogram copies per event).

## The pool core (`internal/pool/drain.go`)

- `Pool.Drain` / `Undrain`; while draining and nothing waits (`waiting` from `Demand` and the
  engine's queue length from `Pool.Queued`), idle connections close with `CloseDrain` and no
  dial starts (also no half-open trial). A released connection is reset first, then closed.
- `FuzzPoolOps` decodes the byte `0xFF` as the drain operation; every other byte decodes as before.

## The shell (`internal/shell/drain.go`) and the binary

- `Shell.RunDrain(drain, stop)`: `drain` done → `Drain()`: post `EvDraining`, publish at once,
  close the client listener only (the listener check reads degraded, not failed, so `/healthz`
  stays 200), arm the bound on the shell's clock; exit at `Engine.Drained()` or the bound;
  `stop` done → close at once (the second signal). `Shell.Run` is unchanged (the plain stop).
- `cmd/mini-gateway`: the first SIGTERM or SIGINT drains, a second stops at once; exit 0.

## The simulator fleet (`internal/proxy/proxysim/fleet.go`)

- `proxysim.Config.Name` gives a harness its own address, stream label (`proxysim/engine/<name>`),
  quiesce, invariant and state names; the default `""` keeps every one-instance byte.
- `BuildFleet` runs N harnesses on one sim and one fake with the invariant `proxysim.fleet`
  (sum of `DBInUse` <= `Budget`). `Kill` resets every socket and drops later events; a killed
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
- Fleet scenarios run only with `RUN_DIR` set (the sweep) or `-seed=N`; G3 skips them.
