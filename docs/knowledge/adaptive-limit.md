# Adaptive limit and rate gate (chunk 10, 2026-11-28)

Notes for chunks 11 to 14. They cover the AIMD limit on leases in flight, the per-tenant GCRA rate gate, and how both are wired. The full record is `agent_work/chunks/c10-limit-gate/NOTES.md`.

## The limit (`internal/admission/limit.go`)

- `admission.Limit` is one integer. `Queues.SetAdaptive(l)` attaches it to the fair dispatcher. From then on the `Queues.Limit*` operations (`LimitSent`, `LimitSample`, `LimitTimeout`, `LimitConnectionLost`, `LimitIgnore`) are the only path that moves the dispatcher's limit, and each one moves it inside the same operation. `Queues.SetLimit` still works, but if it is called while an adaptive limit is attached, `Queues.Check` and `Engine.Invariants` fail ("the adaptive limit holds").
- A decrease takes the limit to `max(floor, limit - min(max_step, max(1, limit - limit*9/10)))`. Decreases are at least `limit.min_interval` apart. The check is `now - last >= interval`, so a decrease that lands exactly at the end of the interval is allowed. Decrease causes: a round trip strictly above `limit.threshold`, a statement timeout, and a connection-class loss.
- An increase is `+1` on a sample at or under the threshold, and only when `2 x leases in flight >= limit`. In-flight leases are `Queues.InFlight()`, and held transactions count. The completing lease is still counted when its sample arrives.
- An error reply above the threshold is "not a signal". Under the threshold it counts as a completion. A client that goes away mid-statement, and a shutdown, are also "not a signal". Every forwarded statement ends in exactly one outcome: `Sent = signals + not-signal + outstanding`, and the engine holds `outstanding` equal to `Snapshot.InFlight` after every event.
- The limit starts at its ceiling, `pool.connections`. The floor defaults to `min(2, ceiling)`. Health is `degraded` while `floor < ceiling` and the limit is at the floor (`admission.limit_at_floor`, rule `limit`).
- The threshold lives in `proxy.Timeouts.LimitThreshold` (JSON `limit.threshold`). When omitted it defaults to `min(100ms, timeouts.statement / 2)`. It is listed in `Timeouts.Nesting()` below `timeouts.statement`. `proxy.Config.Limit.Threshold` is ignored: `Config.limitConfig()` takes it from the timeouts.

## Engine wiring (`internal/proxy/limit.go`)

- `forward` reports a statement sent. `replyDone` reports a sample of `now - sent` minus the time the database read was paused for a slow client (`request.paused`, `dbConn.pausedAt`). `leaseFailed` (active statement) reports a timeout when the reason is `CloseDBStatementDeadline`, and a connection loss for any other reason. `statementDeadline` (core path) reports a timeout. `activeGone` reports "not a signal".
- Resets, pool checks and dial failures are not reported to the limit. The breaker handles dial failures.
- `proxy.Config.Limit.Adaptive` is false in the zero value, so the limit stays static. `internal/config` always sets it to true. An adaptive limit with `Admission.Rule == 0` is refused at load.

## The gate (`internal/admission/gate.go`)

- GCRA per tenant, using integer nanoseconds. The emission interval is `ceil(1s / rate)` and the tolerance is `(burst - 1) x emission`. Over any window W, at most `floor(W / emission) + burst` requests are allowed.
- State exists only while a tenant has debt (TAT > now). Expired states sit in a min-heap ordered by (TAT, name) and are evicted lazily, at most `GateEvictPerOp` (4) per arrival, and all of them at `Sweep`, so n expired states are gone after at most ceil(n/4) later arrivals. `Shutdown` calls `Gate.Close()`, which drops every state, debt included. When the cap (`rate_gate.max_tenants`) is reached and every state carries debt, a new tenant is refused with reason `cap`. A saturated TAT (`math.MaxInt64`) is never treated as expired.
- The gate is off unless `rate_gate.rate_per_s > 0`, and while it is off no `Gate` exists. The fleet rate is divided by `fleet.instances` (floor). A result below 1 is refused at load, and a remainder is reported in `File.Warnings()`. The burst is not divided.
- The gate is checked once per request that reaches `Engine.gates`. Statements inside a transaction on a held lease are not gated.

## Scenarios

- `test/e2e/c10_limit.go`: `RunLimit` and the spec-suite-3 world. It runs 32 pool connections against a fake with `Capacity: 2` and 3 ms reads and updates, with a limit threshold of 6 ms, an interval of 5 ms and a queue interval of 300 ms. A sends 5,000/s and B sends 50/s, and a 200 ms stall at 400 ms adds 200 ms. It flushes every 200 ms, settles for 1 s and uses `pool.idle_timeout` 5 s, so a run writes about 6 MB (34 flushes). With a static limit, B's median rises about 7.5x, because the database's own queue is the cost.
- Under that flood the limit oscillates (about 150 decreases), so the stall barely moves it. The arm `calm` (A at 400/s, below the database's 666/s, threshold 60 ms) proves the fall and the recovery instead: before the stall no sample is over the threshold and the limit rests at its ceiling, the stall's own samples lower it (32 to 11), and it returns to 32 over about 24 completions. A limit that ignores samples at or over 100 ms fails it in Go and in SQL (`fall-and-recovery.sql`).
- **The shipped defaults do not protect a quiet tenant through a 200 ms stall.** With `queue.interval` 100 ms, a request that waits out a stall longer than the interval is shed (53M01) by the queue rule in every arm, the limit on or off, B alone included (`limit-defaults-stall`, `TestScenarioLimitUnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval`). That scenario runs `internal/config`'s defaults with two harness overrides that act outside the stall: `pool.idle_timeout` 5 s instead of 3 min (it acts only in the drain after the run) and `limits.max_startup` 512 instead of 128 (it acts only at the connect storm of 204 clients at t = 0). Through a 50 ms stall the defaults lose none of B's requests. To protect quiet traffic through a stall of length S, set `queue.interval` above S and tune `limit.threshold` and `limit.min_interval` to the workload's own round trips (the tier S scenario uses 300 ms, 6 ms and 5 ms; tier R uses 500 ms, 50 ms and 20 ms).
- Time at floor (`limit_time_at_floor`) is accounted at every engine event and at every `Queues` operation (`Sweep`, `Close`, `Push`, `Pop`), so it also counts quiet periods, outages and shutdown.
- The section 14 re-runs set `FairSpec.Stack`, `AdmSpec.Stack` or `Spec.Limit` (`fullStack`).
