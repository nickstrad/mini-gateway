# 10. Letting the database set the limit

A fixed connection cap protects Postgres from an unbounded pile of sockets, not from a sudden slowdown. When the database stalls behind a table lock or falls behind on I/O, sending all `pool.connections` leases at once moves the queue out of the proxy and into Postgres itself. Once statements wait inside the database, Chapter 8's admission queues and Chapter 9's fair dispatcher can no longer see them, reorder them, or shed the flooder ahead of a quiet tenant.

In the simulator's backend-stall scenario—32 pool connections facing a 2-slot database with 3 ms statements, one tenant flooding at 5,000/s, one quiet tenant at 50/s, and a 200 ms stall—keeping the concurrency limit fixed at 32 drives the quiet tenant's median latency from **3.54 ms** alone to **26.61 ms** (7.5×), and its p99 from **204.47 ms** to **227.54 ms** (+23.1 ms). Letting an adaptive limit shrink concurrency from database round-trip time pulls that backlog back into the proxy's per-tenant rings: on the same seed, the quiet tenant completes every request with a median of **9.57 ms** and a p99 of **206.57 ms**, while the flooder takes the sheds.

Chapter 10 adds two controls inside `internal/admission` and wires them into `proxy.Engine`:

- **Adaptive concurrency limit** ([`internal/admission/limit.go`](../../internal/admission/limit.go), [`internal/proxy/limit.go`](../../internal/proxy/limit.go)): a pure integer **AIMD** (additive-increase, multiplicative-decrease) governor that adjusts Chapter 9's `Fair` dispatcher limit between `limit.floor` and `pool.connections` from database round-trip time, statement timeouts, and connection-class failures.
- **Optional per-tenant rate gate** ([`internal/admission/gate.go`](../../internal/admission/gate.go), [`internal/proxy/limit.go`](../../internal/proxy/limit.go)): a **GCRA** (Generic Cell Rate Algorithm, equivalent to a leaky bucket) speed limit at the front of the request pipeline, off by default, refusing excess traffic pre-forward with `ERROR 53M02` in bounded memory and without timers.
- **Configuration, observability, and suites**: fail-closed `limit.*` and `rate_gate.*` keys with fleet rate division ([`internal/config/limit.go`](../../internal/config/limit.go)), component `admission` metrics and the `limit` health rule ([`internal/obs/admsrc/limit.go`](../../internal/obs/admsrc/limit.go), [`docs/csv-schema.md`](../../docs/csv-schema.md), [`docs/capacity-table.md`](../../docs/capacity-table.md), [`docs/timeout-budget.md`](../../docs/timeout-budget.md)), fuzz targets and planted-bug canaries, tier S stall and gate scenarios ([`test/e2e/c10_limit.go`](../../test/e2e/c10_limit.go), [`test/e2e/c10_limit_test.go`](../../test/e2e/c10_limit_test.go)) with DuckDB SQL checks under `test/analysis/`, and tier R scenarios against live Postgres 17 ([`test/e2e/c10_tierr_test.go`](../../test/e2e/c10_tierr_test.go)).

---

## Design: two loops, two signals, and a bounded gate

### Why AIMD on database round-trip time

When two feedback loops share one proxy—an admission queue deciding what to shed and a concurrency limiter deciding how many leases may run—they fight if they read the same signal. If the concurrency limit read queue wait, a surge of queued requests would lower the limit, which would lengthen queue wait, which would lower the limit further even when the database was answering in 3 ms.

`mini-gateway` keeps the loops separate by giving them different signals:

- **Queue rule (Chapter 8):** reads only how long a request waited inside the proxy's admission ring.
- **Adaptive limit (Chapter 10):** reads only database behaviour—statement round-trip time from forward to `ReadyForQuery` (minus any interval paused for a slow-reading client), statement timeouts, and connection-class failures. Queue wait, queue depth, and queue sheds never feed the limit.

The controller is integer AIMD rather than a floating-point gradient or Vegas estimator (which estimate minimum RTT and queue depth on the server). Integer AIMD keeps the core **sans-I/O** and deterministic across architectures, needs one state integer rather than sliding latency windows, and has four bounds an operator can reason about directly:

1. **Bounds (`[limit.floor, pool.connections]`).** The limit starts at `pool.connections`, never climbs above it, and never drops below `limit.floor` (default `min(2, pool.connections)`).
2. **Multiplicative decrease with step and rate caps.** On a round trip strictly above `limit.threshold` (default `min(100ms, timeouts.statement / 2)`), a statement or flight timeout, or a connection-class failure, the limit drops by `min(limit.max_step, max(1, limit - limit * 9 / 10))`—roughly 10%, at least 1 while above the floor, and at most `limit.max_step` (default 8). Decreases are spaced by at least `limit.min_interval` (default 100 ms); any decrease signal arriving inside that interval is counted as `held{reason="interval"}` and ignored.
3. **Additive increase guarded by load.** On a completion at or below `limit.threshold`, the limit rises by `+1` only when `2 * in_flight >= limit`. Multiplying by 2 avoids rounding odd limits down (a limit of 9 requires at least 5 leases in flight, not 4). Without that guard, a light trickle of fast queries would walk the limit back to `pool.connections` without ever proving the database can hold more work.
4. **Non-signals.** A Postgres SQL error reply (`ErrorResponse`) slower than `limit.threshold` is counted as `not_signal{reason="error-reply"}` so bad application queries never shrink database capacity for everyone else; a fast SQL error reply at or under the threshold still counts as a completion because Postgres answered quickly. Statements ended because the client disconnected or stalled (`client`) or because the proxy is shutting down (`shutdown`) are also non-signals. Pool resets (`DISCARD ALL`), off-path health checks, and dial failures are not statements and are never reported to the limit; dial failures already feed Chapter 7's circuit breaker.

Lowering the limit never preempts a running statement or an open transaction. It bounds new lends inside Chapter 9's `Fair` dispatcher, so existing leases finish normally while new arrivals wait in their tenant rings—no extra queue, no new error code, and no polling timer. In the compiled binary's JSON config, the adaptive limit is always enabled; there is no `limit.mode` switch to turn it off.

### Why GCRA with lazy heap eviction for the rate gate

An adaptive limit reacts to database slowness, not to a tenant's contractual rate quota. When operators want a hard per-tenant ceiling at the door—before a flooder enters coalescing or queueing—they set `rate_gate.rate_per_s`. When that key is zero or omitted, no `Gate` is created, nothing is refused, and no memory is allocated.

The gate uses GCRA in integer nanoseconds rather than a periodic refill timer or fixed-window counters:

- **Exact rate and burst bounds.** The emission interval is `ceil(1s / rate)` so integer division never admits faster than `rate`, and the burst tolerance is `(burst - 1) * emission`. Each tenant with active debt stores one timestamp: its **theoretical arrival time** (`TAT`), the earliest instant at which its debt clears. An arrival at `now` is allowed if `max(TAT, now) - now <= tolerance`, advancing `TAT` to `max(TAT, now) + emission`. Over any window `W`, at most `floor(W / emission) + burst <= rate * W + burst` requests pass, and a tenant that stays quiet for an hour banks no more than `burst`.
- **No timers and bounded work per arrival.** Once `TAT <= now`, a tenant's debt is paid and its decision is identical to having no entry at all. Keeping active entries in a min-heap ordered by `(TAT, name)` lets `Allow` evict at most `GateEvictPerOp` (`4`) expired states from the root on every arrival—plus at most one more if a newcomer arrives when the heap is at `rate_gate.max_tenants` (default `4,096`). Scanning the whole map would make arrival cost grow with tenant count; arming a timer per tenant would add thousands of timers. Lazy bounded eviction keeps every arrival `O(log max_tenants)` with zero timers.
- **Fail-closed at the cap.** Eviction never drops an entry whose debt is still active (`TAT > now`) or saturated at `math.MaxInt64`. If all `max_tenants` entries carry debt, a new tenant is refused `53M02` (`reason="cap"`). One tenant can never flood distinct tenant names to push another tenant's debt out of the table.
- **Fleet division.** When `fleet.instances` is `N`, `internal/config/limit.go` divides `rate_gate.rate_per_s` by `N` using integer floor division (refusing a per-instance share below 1 and recording any remainder in `File.Warnings()`). `rate_gate.burst` is not divided, because a legitimate burst from one client can land on a single instance.

---

## How it works

### Inside `Limit` and `Queues`

`Limit.Sample`, `increase`, and `decrease` in [`internal/admission/limit.go`](../../internal/admission/limit.go) hold the entire AIMD law:

```go
func (l *Limit) Sample(now, rtt Time, inFlight int, errorReply bool) int {
	now = l.begin(now)
	switch {
	case rtt <= l.cfg.Threshold:
		l.c.under++
		l.increase(inFlight)
	case errorReply:
		l.c.notSignal[NotSignalErrorReply]++
	default:
		l.c.over++
		l.decrease(now, CauseLatency)
	}
	l.end(now)
	return l.limit
}

func (l *Limit) decrease(now Time, cause LimitCause) {
	// now >= l.last >= l.lastDecrease, so subtraction cannot overflow even at MaxInt64.
	if l.decreased && now-l.lastDecrease < l.cfg.MinInterval && l.cfg.Plant&LimitPlantNoInterval == 0 {
		l.c.held[LimitHeldInterval]++
		return
	}
	floor := l.cfg.Floor
	if l.cfg.Plant&LimitPlantNoFloor != 0 {
		floor = 1
	}
	if l.limit <= floor {
		l.c.held[LimitHeldFloor]++
		return
	}
	next := max(l.limit-DecreaseStep(l.limit, l.maxStep()), floor)
	steps := l.limit - next
	l.move(-steps)
	l.c.decreases[cause]++
	l.c.decreaseSteps += int64(steps)
	l.lastDecrease, l.decreased = now, true
	l.lowest = min(l.lowest, l.limit)
}
```

`Queues.SetAdaptive` attaches `Limit` to Chapter 9's `Fair` dispatcher. From then on, only the `Queues.Limit*` methods (`LimitSent`, `LimitSample`, `LimitTimeout`, `LimitConnectionLost`, `LimitIgnore`) move the limit: each advances queue, fairness, and time-at-floor accounting under the old limit, applies the signal using `Queues.InFlight()` (which includes open transactions and the completing lease itself), and writes the new integer into `Fair` before returning. Calling `Queues.SetLimit` directly behind an attached adaptive limit trips `Queues.Check` and `Engine.Invariants`.

Time spent at the floor (`limit_time_at_floor`) is also advanced inside `Queues.advance` (on every `Push`, `Pop`, `Sweep`, and `Close`) and on every `Engine` event (`limitAccount`), so quiet periods, open-breaker outages, and shutdown are counted even when no statements complete.

### Inside `Gate`

[`internal/admission/gate.go`](../../internal/admission/gate.go) keeps one `gateState` per tenant with debt in both a lookup map (`states`) and an indexed min-heap (`heap`), recycling evicted structs onto a free list:

```go
func (g *Gate) Allow(now Time, tenant string) bool {
	now = max(now, g.last)
	g.last = now
	g.evict(now, GateEvictPerOp)
	st := g.statsFor(tenant)
	g.c.arrivals++
	st.arrivals++
	s := g.states[tenant]
	tat := now
	if s != nil {
		tat = max(s.tat, now)
	} else if len(g.heap) >= g.cfg.MaxStates && !g.evictOne(now) {
		return g.refuse(st, GateRefusedCap)
	}
	// A saturated TAT (MaxInt64) represents permanent debt near the end of time
	// and never reopens, even when now reaches MaxInt64.
	if s != nil && s.tat == math.MaxInt64 || tat-now > g.tolerance {
		return g.refuse(st, GateRefusedRate)
	}
	next := Later(tat, g.emission)
	if s == nil {
		g.insert(tenant, next)
	} else {
		s.tat = next
		// next >= s.tat (TAT never decreases), so the entry can only sink.
		if g.cfg.Plant&GatePlantNoHeapFix == 0 {
			g.down(s.idx)
		}
	}
	g.c.allows++
	st.allows++
	return true
}
```

Because `TAT` never decreases on an allowed request, updating an existing tenant only sinks its node (`g.down`). `Gate.Sweep(now)` drains all expired entries on demand, and `Engine.Shutdown` calls `Gate.Close()` to drop every state (debt included) cleanly. Per-tenant cumulative counters are capped at `4,096` distinct rows; any further tenants fold into the `other` bucket.

### Engine wiring and interaction with sharing and retries

[`internal/proxy/limit.go`](../../internal/proxy/limit.go) connects both cores to `proxy.Engine` across the full request pipeline (classify, gates, coalesce, queue, lease, forward, release):

- **Signal hooks and slow-client pauses.** `Engine.forward` ([`internal/proxy/lease.go`](../../internal/proxy/lease.go)) calls `limitSent()` and clears per-attempt fields (`req.sent`, `req.start`, `req.relayed`, `req.paused`, `req.errored`). When `ReadyForQuery` arrives in `replyDone`, `roundTrip` computes `now - req.sent` minus both accumulated `req.paused` and any pause still open (`now - d.pausedAt`), so a slow-reading client applying TCP back pressure does not make Postgres look slow. `statementDeadline` (and `CloseDBStatementDeadline`) reports a timeout; any other active-statement `leaseFailed` reports `connection`; `activeGone` reports `client` (or `shutdown` while stopping).
- **Waking held work without timers.** Because Chapter 9's `Queues.Releasable()` reads `Fair`'s current limit, any queued request—normal request, shared-read owner, or granted retry—held back by a lowered limit reports zero demand to the pool and asks for no connection. When a fast completion raises the limit inside the same event, `Engine.finish()` runs `fairRedispatch()` (lending an idle connection immediately) and `corePump()` refreshes pool demand (dialing if none is idle). Otherwise the waiting request ends at its own deadline (`arrived + timeouts.statement` for a retry, flight deadline for a shared read).
- **With shared reads (Chapter 11).** The rate gate sits in `Engine.gates`, ahead of `coalJoin`: a request refused `53M02` never joins or starts a shared flight, and each follower was already gated as its own request before joining. Once inside a flight, only the owner's forward calls `limitSent()`, so one shared read is one statement and one latency sample for the limit; its followers take no lease and do not count toward `2 * in_flight >= limit`. On a leader handoff (`coalHandoff`), `req.sent` moves intact to the new owner so round-trip time still measures from the original forward. Every flight exit ends its one statement in exactly one outcome (reply, error reply, flight or statement deadline as `timeout`, last waiter leaving as `client`). A held flight refused at an open breaker is never forwarded and never reported to the limit.
- **With retries (Chapter 12).** A pre-forward zero-byte write refusal reports `CauseConnection` in `leaseFailed` before `statementLost` offers a retry, because the database socket path failed regardless of what happens next. A granted retry re-enters at `enqueue` (so it is never gated a second time) and its new `forward` counts as a second statement for the limit (`limit.Sent == first_attempts + forwarded_retries`), with `req.paused` and `req.errored` reset so nothing from attempt 1 taints attempt 2's sample. Under a retry storm, the governor still moves the limit at most once per `limit.min_interval` and never below `limit.floor`. Statements inside an open transaction on a held lease bypass `Engine.gates` and are not rate-gated.

`internal/obs/admsrc/limit.go` exports the limit gauges (`limit`, `limit_adaptive`, `limit_floor`, `limit_ceiling`, `limit_lowest`, `limit_threshold`, `limit_max_step`, `limit_min_interval`, `limit_at_floor`, `limit_outstanding`), limit counters (`limit_statements`, `limit_signals{outcome}`, `limit_not_signal{reason}`, `limit_increases`, `limit_decreases{reason}`, `limit_decrease_steps`, `limit_held{reason}`, `limit_reversals`, `limit_time_at_floor`), and gate metrics (`gate_on`, `gate_rate`, `gate_burst`, `gate_max_states`, `gate_states`, `gate_states_peak`, `gate_arrivals`, `gate_allows`, `gate_refused{reason}`, `gate_states_created`, `gate_states_evicted`, plus per-tenant `tenant_gate_*` under `obs.detail`). The health rule `limit` reports `degraded` whenever `floor < ceiling` and `limit <= floor`.

Every snapshot, `Engine.Invariants`, and `Engine.Quiesce` enforce four conservation laws:

```text
limit_statements = signals + not_signal + limit_outstanding   (limit_outstanding == engine in_flight)
limit_increases - limit_decrease_steps = limit - start
gate_arrivals = gate_allows + gate_refused{rate} + gate_refused{cap}   (total and per tenant)
gate_refused_total = stage_refused{rate} = replies{rate-gate}
```

---

## How it is tested and what the tests proved

### Core models, fuzz targets, and engine join checks

[`internal/admission/limit_model_test.go`](../../internal/admission/limit_model_test.go) and [`internal/admission/gate_model_test.go`](../../internal/admission/gate_model_test.go) run independent reference models against `Limit` and `Gate` over randomized operation streams, checking bounds, step and interval governors, in-flight guards, exact GCRA window bounds, heap ordering, and saturation near `math.MaxInt64`. Six `LimitPlant` bits and three `GatePlant` bits verify that breaking any single guard fails the property tests immediately:

```sh
$ go test -count=1 -timeout 2m -v -run '^(TestLimitLatencyStep|TestLimitEqualityCases|TestLimitPlantsAreCaught|TestLimitIsTheSame|TestGateWindowBound|TestGateBurstAfterAQuietHour|TestGateExpiredStates|TestGateCapRefusesNewcomers|TestGatePlantsAreCaught)' ./internal/admission
=== RUN   TestGateWindowBoundHoldsForDenseArrivals
--- PASS: TestGateWindowBoundHoldsForDenseArrivals (0.00s)
=== RUN   TestGateBurstAfterAQuietHourIsStillTheBurst
--- PASS: TestGateBurstAfterAQuietHourIsStillTheBurst (0.00s)
=== RUN   TestGateCapRefusesNewcomersWhileEveryStateCarriesDebt
--- PASS: TestGateCapRefusesNewcomersWhileEveryStateCarriesDebt (0.00s)
=== RUN   TestGatePlantsAreCaughtByTheReferenceModel
=== RUN   TestGatePlantsAreCaughtByTheReferenceModel/burst
=== RUN   TestGatePlantsAreCaughtByTheReferenceModel/evict-debt
=== RUN   TestGatePlantsAreCaughtByTheReferenceModel/heap-fix
--- PASS: TestGatePlantsAreCaughtByTheReferenceModel (0.38s)
=== RUN   TestGateExpiredStatesAreGoneAfterAtMostACeilingOfAQuarterOfThemArrivals
--- PASS: TestGateExpiredStatesAreGoneAfterAtMostACeilingOfAQuarterOfThemArrivals (0.00s)
=== RUN   TestLimitLatencyStepFrom50To200MillisecondsHoldsTheLimitUntilRecovery
--- PASS: TestLimitLatencyStepFrom50To200MillisecondsHoldsTheLimitUntilRecovery (0.00s)
=== RUN   TestLimitEqualityCases
...
--- PASS: TestLimitEqualityCases (0.00s)
=== RUN   TestLimitPlantsAreCaughtByTheModelAndTheClaims
...
--- PASS: TestLimitPlantsAreCaughtByTheModelAndTheClaims (0.12s)
=== RUN   TestLimitIsTheSameWhetherOrNotTheQueueSheds
--- PASS: TestLimitIsTheSameWhetherOrNotTheQueueSheds (0.00s)
PASS
ok  	github.com/nickstrad/mini-gateway/internal/admission	0.525s
```

Two structure-local fuzz targets ([`internal/admission/fuzz_limit_test.go`](../../internal/admission/fuzz_limit_test.go))—`FuzzLimitOps` and `FuzzRateGateOps`—decode 3 bytes per operation directly without hashing input into a PRNG seed. [`scripts/fuzz-plant.sh`](../../scripts/fuzz-plant.sh) verifies each target discovers its planted ordering bug (`LimitPlantAccountAfter` and `GatePlantNoHeapFix`) within budget.

Engine tests in [`internal/proxy/limit_test.go`](../../internal/proxy/limit_test.go), [`join_limit_test.go`](../../internal/proxy/join_limit_test.go), and [`join_limit_repair_test.go`](../../internal/proxy/join_limit_repair_test.go) prove each decrease cause on both pool implementations, slow-client pause subtraction (`PlantLimitCountsPause` fails it), no preemption, recovery after `pool.idle_timeout` at a 10/s dial rate, restart and `+1` recovery after a circuit-breaker open-and-close, and every interaction with coalescing and retries—including per-attempt reset of `req.paused` and `req.errored` on retry and round-trip measurement across a leader handoff. Beside those deterministic tests, [`internal/proxy/join_limit_ops_test.go`](../../internal/proxy/join_limit_ops_test.go) runs 300 randomized 160-operation sequences combining flights, handoffs, zero-byte refusals, retries, slow and errored replies, gate bursts, and breaker transitions while checking `Engine.Invariants` after every event and `Quiesce` after drain.

### Tier S scenarios and DuckDB SQL assertions

Running the tier S suite on seed 1 shows all four scenario shapes and both planted-bug canaries directly:

```sh
$ go test -count=1 -timeout 5m -v -run '^(TestScenarioLimitNoisyNeighbourBackendStall$|TestScenarioLimitFallsOnTheStallAndRecoversAfterIt$|TestScenarioLimitUnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval$|TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff$|TestCanaryLimitPlantsFailTheStallScenario$)' ./test/e2e -seed=1
...
=== CONT  TestScenarioLimitFallsOnTheStallAndRecoversAfterIt
    c10_limit_test.go:219: seed 1 calm: limit {On:true Limit:32 Floor:2 Ceiling:32 Start:32 Lowest:11 Threshold:60000000 MaxStep:8 MinInterval:5000000 AtFloor:false Sent:412 Outstanding:0 SamplesUnder:381 SamplesOver:31 Timeouts:0 ConnLost:0 NotSignal:[0 0 0] Increases:21 IncreaseSteps:21 Decreases:[8 0 0] DecreaseSteps:21 Held:[23 0 360 0] Reversals:1 TimeAtFloor:0}; trace {AtStallStart:32 PreOver:0 PreDecreases:0 PreMin:32 PreMax:32 RoseInStall:false RoseAt:0s FallMin:11 FellAt:600.860151ms MinAt:642.354526ms RecoveredAt:678.614203ms RecoverAfter:24 ...}
--- PASS: TestScenarioLimitFallsOnTheStallAndRecoversAfterIt (7.85s)
--- PASS: TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff (15.39s)
=== NAME  TestCanaryLimitPlantsFailTheStallScenario
    c10_limit_test.go:379: plant queue-wait: e2e: check failed: B: median latency 26.476543ms, alone 3.538943ms: above 4 times
    c10_limit_test.go:379: plant interval: e2e: check failed: 283 decreases in 1.2s: at most one per 5ms allows 241
--- PASS: TestCanaryLimitPlantsFailTheStallScenario (18.41s)
=== NAME  TestScenarioLimitNoisyNeighbourBackendStall
    c10_limit_test.go:178: seed 1 adaptive: B p50 9.568255ms p99 206.569471ms (alone 3.538943ms, 204.472319ms); limit {... Limit:5 ... Lowest:3 ... Increases:136 ... Decreases:[149 0 0] ... Reversals:98 ...}
    c10_limit_test.go:178: seed 1 static: B p50 26.607615ms p99 227.540991ms (alone 3.538943ms, 204.472319ms); ...
--- PASS: TestScenarioLimitNoisyNeighbourBackendStall (33.30s)
=== NAME  TestScenarioLimitUnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval
    c10_limit_test.go:281: seed 1 short-adaptive: B 60 ok of 60, 53M01 0, p99 54.263807ms; limit 4 lowest 4
    c10_limit_test.go:281: seed 1 short-alone: B 60 ok of 60, 53M01 0, p99 54.001663ms; limit 4 lowest 4
    c10_limit_test.go:281: seed 1 long-adaptive: B 52 ok of 60, 53M01 8, p99 120.586239ms; limit 4 lowest 3
    c10_limit_test.go:281: seed 1 long-static: B 52 ok of 60, 53M01 8, p99 120.586239ms; limit 0 lowest 0
    c10_limit_test.go:281: seed 1 long-alone: B 59 ok of 60, 53M01 1, p99 204.472319ms; limit 4 lowest 3
--- PASS: TestScenarioLimitUnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval (37.06s)
PASS
ok  	github.com/nickstrad/mini-gateway/test/e2e	37.076s
```

Each scenario runs twice per seed to verify bit-identical simulator digests and byte-identical flushed CSV files, and every DuckDB SQL assertion fails closed if an arm or required flush pair is missing:

- **Noisy neighbour + backend stall (`limit-noisy-stall`):** 32 pool connections, 200/s dial rate, fake database `Capacity: 2` with 3 ms statements, `queue.interval 300 ms`, `queue.target 5 ms`, `limit.threshold 6 ms`, `limit.min_interval 5 ms`, and **`coalesce.mode off`** on purpose (the flood's key reads fit Chapter 11's safe shape; with sharing on, one shed answers every follower and the 5,000/s flood stops being database load). Tenant A sends 5,000/s, tenant B sends 50/s, and a 200 ms stall hits `[400 ms, 600 ms)`. [`quiet-against-alone.sql`](../../test/analysis/limit-noisy-stall/quiet-against-alone.sql) confirms B matches standalone outcomes with median ≤ 4× alone and p99 ≤ alone + 15 ms under `adaptive` (seed 1: 9.57 ms / 206.57 ms vs 3.54 ms / 204.47 ms) while the `static` arm breaches 4× (26.61 ms, 7.5×). [`decreases-and-reversals.sql`](../../test/analysis/limit-noisy-stall/decreases-and-reversals.sql) checks both queue rules (`timeout` and `control-law`) stay within the theoretical reversal bound `2 × decreases + 1 <= 483` (seed 1: 98 reversals across 149 decreases). [`limit-in-stall.sql`](../../test/analysis/limit-noisy-stall/limit-in-stall.sql) checks that the limit never rises inside the stall after `LimitReplyGrace` (150 µs, the simulated network's one-way latency bound of 100 µs base plus up to 50 µs jitter, with a flush at `400.150001 ms` so a reply already on the wire at 400 ms is excluded).
- **Fall and recovery (`limit-calm-stall`):** under the 5,000/s flood above, normal traffic saturates the 2-slot database and oscillates the limit between 3 and 9 before the stall even begins. The `calm` arm drops A to 400/s (60% of database capacity) with `limit.threshold 60 ms` and `coalesce.mode off`: before 400 ms, zero samples exceed the threshold and the limit rests at **32**; the stall's own 200 ms samples drop it to **11** (8 decreases); once service resumes, it walks back to **32** in **24** completions ([`fall-and-recovery.sql`](../../test/analysis/limit-calm-stall/fall-and-recovery.sql), [`limit-in-stall.sql`](../../test/analysis/limit-calm-stall/limit-in-stall.sql)).
- **Binary defaults (`limit-defaults-stall`):** runs `internal/config`'s real defaults (`pool.connections 4`, dial rate 10/s, `queue.interval 100 ms`, `limit.threshold 100 ms`, `limit.min_interval 100 ms`, `coalesce.mode auto`, `join strict`, `retry.policy off`), changing only two harness settings that act outside the stall (`pool.idle_timeout 5s` to shorten post-run drain and `limits.max_startup 512` for the 204-client connect burst at `t = 0`). On seed 1, A's 6,000 offered reads collapse into 4,237 flights with 1,763 coalesced hits. Through a **50 ms** stall (shorter than `queue.interval`), B loses **0 of 60** requests; through a **200 ms** stall (longer than `queue.interval`), the queue rule sheds B in every arm—**8 of 60** in `long-adaptive` and `long-static`, **1 of 60** in `long-alone` ([`quiet-shed-by-queue-rule.sql`](../../test/analysis/limit-defaults-stall/quiet-shed-by-queue-rule.sql)).
- **Rate gate (`limit-rate-gate`):** runs `gate-on` (A at 400/s against 100/s and burst 4; B at 20/s, never refused), `gate-off` (zero `53M02`), and `gate-on-coalesce` (gate ahead of the binary's coalescer), verifying per-tenant `53M02` equality in [`refusals-per-tenant.sql`](../../test/analysis/limit-rate-gate/refusals-per-tenant.sql).
- **Slow statements ([`test/e2e/c10_slow_test.go`](../../test/e2e/c10_slow_test.go)):** `TestScenarioLimitSlowStatementsHoldTheLimitAtItsFloorUnlessTheThresholdIsAboveThem` runs 40 clients sending two 500 ms reads each over 20 connections and proves that the default 100 ms threshold pins the limit at its floor of 2 (including after the work ends), whereas setting `limit.threshold` to 1 s keeps the limit at 20 with zero decreases and finishes at least 4× faster. `TestScenarioLimitSlowStatementsUnderTheShippedDefaultsShedAndTheLimitRecovers` runs distinct 500 ms reads followed by fast `SELECT`s under the binary defaults (4 connections, floor 2, 100 ms threshold and queue interval) to prove that the queue rule sheds the slow backlog with `53M01`, every request receives data or `53M01`, and the limit returns to 4 once fast statements arrive.
- **Re-runs of earlier suites ([`test/e2e/c10_rerun_test.go`](../../test/e2e/c10_rerun_test.go)):** re-runs fairness noisy-neighbour, admission head-to-head, and results-equal-direct with the adaptive limit enabled so the full stack does not disturb earlier claims.

### Tier R against live Postgres 17

[`test/e2e/c10_tierr_test.go`](../../test/e2e/c10_tierr_test.go) runs the compiled `mini-gateway` binary in front of Postgres 17 in two scenarios (single runs on a shared 4-core host—medium confidence):

1. **Backend stall (`TestTierRLimitNoisyNeighbourBackendStall`):** 8 pool connections, `queue.interval 500 ms`, `limit.threshold 50 ms`, `limit.min_interval 20 ms`, with a superuser session taking `LOCK TABLE c10_stall IN ACCESS EXCLUSIVE MODE` for 200 ms while tenant A floods and tenant B sends 60 requests. Recorded run: B completed **60 of 60** requests with p99 **212.0 ms** against **218.9 ms** alone; the limit dropped from **8** to **7** on latency and returned to **8** after the lock released ([`test/analysis/tierr-limit-stall/limit.sql`](../../test/analysis/tierr-limit-stall/limit.sql)).
2. **Headline 3 (`TestTierRHeadline3QuietP99FIFOAgainstTheFullStack`):** 2 connections, 40 closed-loop flood clients running `SELECT pg_sleep(0.005) FROM c10_stall`, and 1 quiet client sending `SELECT pg_sleep(0.01) FROM c10_stall` every 50 ms for 60 requests (`queue.interval 500 ms`, tenant capacity 16, total capacity 128), comparing one unprotected FIFO queue (static limit, no fair dispatcher) against the full stack in both CoDel modes:

| Queue rule | Quiet p99, single FIFO | Quiet p99, full stack | Ratio | Quiet ok (full stack) |
| --- | --- | --- | --- | --- |
| `timeout` | 337.1 ms | 110.7 ms | 3.0× | 60 / 60 |
| `control-law` | 410.4 ms | 167.3 ms | 2.5× | 60 / 60 |

Both rules clear the declared 2× margin (a second run on the same day under lighter host load gave 210.9 ms vs 56.9 ms, 3.7×, for `timeout` and 206.9 ms vs 70.9 ms, 2.9×, for `control-law`).

---

## Stated limits

1. **One latency threshold does not fit mixed SQL workloads.** If normal statements (analytical scans, reports) regularly take longer than `limit.threshold`, the proxy treats healthy work as a slowdown and shrinks the limit. Conversely, 1 ms point lookups behind the default 100 ms threshold see no reaction until latency reaches 100× normal. `limit.threshold` and `limit.min_interval` must be chosen against the workload's own round trips.
2. **Shipped defaults do not protect quiet traffic through stalls longer than `queue.interval`.** With the binary's default `queue.interval` of 100 ms, a quiet request waiting out a 200 ms stall in its tenant queue is shed (`53M01`) by the queue rule whatever the adaptive limit does—even with no flooder present (`limit-defaults-stall`). Protecting quiet traffic through a stall of length `S` requires configuring `queue.interval` above `S` (the tier S stall scenario sets 300 ms; tier R sets 500 ms) alongside `limit.threshold` and `limit.min_interval` tuned to the workload.
3. **The limit bounds leases, not resets or background checks, and never preempts.** Because a lease ends before `DISCARD ALL`, connections running resets, off-path checks, or dirty clean-up still occupy database slots outside the limit. After a decrease, leases already in flight finish normally; the lower limit applies to new lends only.
4. **Governor bounds and dial-rate coupling.** The limit falls at most once per `limit.min_interval` and never below `limit.floor`. Raising the limit requires a completion at or under `limit.threshold` with `2 * in_flight >= limit`, so under light load—or while statements stay slower than the threshold—the limit stays where the last decrease left it. A higher limit does not by itself open connections: after an idle period (`pool.idle_timeout`) or a circuit-breaker outage, effective capacity recovers at the slower of `+1` per fast completion and `pool.dial_rate`.
5. **Stall drop visibility under saturation.** When normal traffic already keeps the database saturated above `limit.threshold`, the limit oscillates on the flood itself and a stall barely changes its range. The clean drop-and-recovery curve (`limit-calm-stall`) appears when pre-stall round trips sit below `limit.threshold`.
6. **Slow-client pause subtraction is approximate.** Subtracting the interval during which reads from Postgres were paused protects the limit from slow-reading clients, but cannot separate time Postgres itself spent blocked writing into the proxy's socket during that pause.
7. **Accounting with shared reads (Chapter 11) and retries (Chapter 12).** A shared read is one statement and one latency sample regardless of how many followers ride it, and followers are not counted as in flight for the half-in-flight increase guard. If `coalesce.deadline` is configured below `limit.threshold`, a flight ended by its flight deadline still lowers the limit as a `timeout` (by default `coalesce.deadline` equals `timeouts.statement`, above `limit.threshold`). A pre-forward zero-byte write refusal lowers the limit as a `connection` fault even when the retry policy resends it, and the retry counts as a second statement; a storm of doomed idle connections therefore steps the limit down at most once per `limit.min_interval` while it lasts. The heavy stall scenarios run `coalesce.mode off` on purpose so the flood exercises database load, while `limit-defaults-stall` runs the binary's full defaults.
8. **Rate-gate eviction, cap, and fleet bounds.** Lazy eviction removes at most `4` paid-off states per arrival (plus at most one more for a newcomer at the cap), so `n` expired states clear after at most `ceil(n/4)` later arrivals (or immediately on `Sweep` or `Close`); between arrivals, `gate_states` can include paid-off entries while never exceeding `rate_gate.max_tenants`. When all `max_tenants` states hold active debt, newcomers are refused `53M02` (`cap`), so a flood of distinct tenant names can lock unseen tenants out for up to `burst / rate` seconds. All tenants share one rate and one burst with no per-tenant overrides, and a `TAT` saturated at `math.MaxInt64` never reopens. Across an `N`-instance fleet, dividing `rate_per_s` by `N` while keeping `burst` intact gives a fleet bound of `rate * W + N * burst`, and a tenant whose connections land on one instance receives only `rate / N` while other instances sit idle.
9. **Queue dependency.** The adaptive limit requires admission queues (`queue.rule` set); configuring an adaptive limit without admission queues is refused at load.
10. **An all-slow workload holds the limit at its floor.** When every statement in a workload takes longer than `limit.threshold` (default `min(100ms, timeouts.statement / 2)`), every completion other than a SQL error reply is a slow sample, so the limit falls by at most one decrease per `limit.min_interval` to `limit.floor` (default `min(2, pool.connections)`) and stays there for as long as the workload runs because no sample at or under the threshold arrives to raise it. Measured on Postgres 17 with 1,000 clients each sending one 500 ms read, `coalesce.mode off`, 20 pool connections, 60 s `queue.interval` (`timeout` rule), and default `limit.*`, the limit dropped from 20 to 2 in 13 latency decreases within about 3 s of the first replies and stayed at 2 for 57.58 s of the 62.6 s run; 259 reads finished and the queue rule refused 739 with `53M01` at its 60 s wait. Setting `limit.threshold` above the workload's normal statement time (while staying below `timeouts.statement`) avoids the drop: with `limit.threshold` set to 2,500 ms, the same 1,000-read burst ran at its ceiling of 20 connections with zero decreases. Under the shipped defaults, every request still receives an answer (data or `53M01`), and the limit returns to its ceiling once statements finish at or under `limit.threshold` again with `2 * in_flight >= limit`. A pool of two connections or fewer cannot be lowered because its floor equals its ceiling.

---

## The C4 diagrams this chapter adds

This chapter completes the admission container, wires the adaptive limit and rate gate into the engine, and finishes the admission metrics:

- [Diagram 7: Components: admission](../../docs/c4/07-component-admission.md) — builds the final three components of `internal/admission`: Rate gate (GCRA), Adaptive limit (AIMD), and Admission snapshot, and adds the relationships from Engine to Rate gate and Adaptive limit and from Adaptive limit to Dispatcher. Every component inside Admission is now built (only the arrow from Dispatcher to Work vocabulary stays dashed because the core takes tenant strings rather than work-vocabulary types).
- [Diagram 2: Containers: the request path](../../docs/c4/02-container-request-path.md) and [Diagram 3: Containers: drivers and seams](../../docs/c4/03-container-drivers-and-seams.md) — moves the Admission container (`internal/admission`) from planned to built and makes real the relationship from Engine to Admission on Diagram 2.
- [Diagram 5: Components: engine](../../docs/c4/05-component-engine.md) — builds Limit and gate adapter (`internal/proxy/limit.go`) implementing the rate-gate seam and connects it to Admission, Request pipeline, Reply relay, Lease end and reset, Failure classifier, Pool core adapter, and Client session table.
- [Diagram 12: Components: observability](../../docs/c4/12-component-observability.md) — completes Admission source mapping (`internal/obs/admsrc/limit.go`) with the limit and rate-gate metrics and adds the `limit` health rule (degraded while at the floor below the ceiling).
