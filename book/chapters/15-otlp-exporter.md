# 15. Adding an exporter without touching a component

[Chapter 3](03-observability-spine.md) built the observability spine around one promise: every proxy component keeps plain integers and returns a plain value struct from `Snapshot()`, so adding a new way to ship metrics later requires changing zero component files. Ten proxy components have landed since then—wire sessions, classifier, engine, pool, admission queues, fairness, adaptive limit, coalescer, retry policy, and fleet drain. This chapter adds the final adapter: a hand-written **OTLP/HTTP** (OpenTelemetry Protocol over HTTP) JSON push exporter that sends metrics through an OpenTelemetry Collector to Prometheus, while leaving every component package untouched.

```text
component Snapshot() ──► collector ──► OTLP adapter ──HTTP JSON POST──► OpenTelemetry Collector ──► Prometheus
   (plain structs)     (internal/obs)  otlp + otlphttp                  otlp receiver (:4318)        scrapes :8889
                                       bounded queue, drop-and-count    batch processor              UI on :9090
                                                                        prometheus exporter (:8889)
```

The proxy's direct `/metrics` scrape endpoint stays in place for `curl` and setups without a Collector. Both routes read the same published `obs.InstanceSnapshot` and share the same tenant-folding and histogram re-bucketing code, so they carry the same metric names, labels, and values.

---

## Checking "no component changed" mechanically

The separation rests on two pieces from [Chapter 3](03-observability-spine.md): the single raw export (`Snapshot()`) and the `obs.Adapter` interface. Neither the pool, nor the coalescer, nor the admission queues import any exporter, and the new OTLP packages import no proxy component.

Three automated checks enforce that boundary instead of leaving it to convention:

1. **Import rules.** Two `deny` lines in [`tools/lint-rules/imports.txt`](../../tools/lint-rules/imports.txt) forbid every core, simulator, mapping, engine, loadgen, and collector package from importing `internal/obs/otlp` or `internal/shell/otlphttp`, and forbid those two packages from importing any component, simulator, engine, or loadgen package. Because `importlint`'s `only` directive cannot name Go standard-library paths, [`TestOnlyTheRunnerTheShellCmdAndTestsImportNetHTTP`](../../internal/obs/otlp/imports_test.go) walks every non-test package in the module and verifies that only the HTTP runner, the process shell, the binaries, and `test/e2e` import `net/http`.
2. **Diff path rule.** [`agent_work/chunks/c15-otlp/gate/allowed-paths.txt`](../../agent_work/chunks/c15-otlp/gate/allowed-paths.txt) (run by [`agent_work/chunks/c15-otlp/gate/extra.sh`](../../agent_work/chunks/c15-otlp/gate/extra.sh)) inspects every changed path against explicit `allow` and `deny` regular expressions where `deny` always wins. It allows `internal/obs/`, `internal/config/`, narrow wiring in `internal/shell/` and `cmd/mini-gateway/`, `deploy/obs-dev/`, `deploy/dev/`, `Makefile`, scripts, e2e tests, lint rules, and generated docs. It explicitly denies every component directory (`internal/(pool|admission|coalesce|retry|work|pgwire|proxy|sim|testclient|randdist|loadgen)/`), every component mapping (`internal/obs/(admsrc|clssrc|coalsrc|enginesrc|fleetsrc|poolsrc|retrysrc|simsrc|wiresrc)/`), and `go.mod`/`go.sum`.
3. **Catalog stability.** [`TestEveryBaseDeclarationIsUnchangedAndAdditionsAreUnderObs`](../../internal/obs/catalog/stability_test.go) diffs the full metric registry against the pre-OTLP baseline snapshot and confirms that no existing component declaration changed and every new declaration belongs to component `obs`.

---

## Design and alternatives turned down

Four design choices shape the exporter:

- **Hand-written OTLP/HTTP JSON on the standard library instead of an OpenTelemetry SDK or gRPC.** `go.mod` stays at its single third-party dependency (`github.com/jackc/pgx/v5`). Writing the `ExportMetricsServiceRequest` JSON body directly avoids SDK background goroutines, hidden retry queues, protobuf code generation, and gRPC transport dependencies, and keeps every wire byte inspectable against golden files.
- **Two packages: deterministic core plus HTTP runner.** Putting HTTP I/O inside `internal/obs/otlp` would pull `net/http`, wall clocks, and goroutines into the determinism-linted `internal/obs/` tree. Instead, [`internal/obs/otlp`](../../internal/obs/otlp/otlp.go) stays in [`tools/lint-rules/det-packages.txt`](../../tools/lint-rules/det-packages.txt): no locks, no `net/http`, no wall clock, no goroutines. Every scheduling, queueing, supersession, retry, and shutdown decision is a pure transition on `otlp.Core` driven by an explicit monotonic clock (`Config.Clock`). Real HTTP I/O lives in [`internal/shell/otlphttp`](../../internal/shell/otlphttp/otlphttp.go), inside the shell's I/O layer, under `-race` and bounded-channel checks.
- **Shared folding and re-bucketing with `promtext`.** Rather than duplicating tenant slot tracking or histogram re-bucketing, `internal/obs/promtext` exports `promtext.Folder`, `promtext.Series`, `Rebucket`, `Bounds`, and `SatAdd` ([`internal/obs/promtext/promtext.go`](../../internal/obs/promtext/promtext.go)). The process shell builds one `promtext.Config{}` and hands it to both the `/metrics` adapter and the OTLP adapter. Tenant folding uses saturating 64-bit integer addition (`promtext.SatAdd`) so folded sums and bucket counts clamp at `math.MaxInt64` (or `math.MinInt64`) instead of wrapping on either route.
- **Collector scrape endpoint instead of Prometheus remote write.** The OpenTelemetry Collector receives OTLP/HTTP on `:4318`, batches metrics, and exposes a Prometheus scrape endpoint on `:8889` that Prometheus scrapes every second. Scraping the Collector requires no extra Prometheus remote-write receiver flags and preserves the same scrape model used elsewhere in the repo ([section 7.9 of the plan](../../PLAN.md#79-the-production-chain-otlp-opentelemetry-collector-prometheus)).

---

## How the exporter works

### Configuration and zero-drift fingerprint

Two optional JSON keys under `obs.otlp` configure the exporter ([`internal/config/config.go`](../../internal/config/config.go), [`internal/config/validate.go`](../../internal/config/validate.go)):

```json
"obs": {
  "otlp": {
    "endpoint": "http://127.0.0.1:4318/v1/metrics",
    "interval": "10s"
  }
}
```

Both fields carry Go's `omitzero` JSON tag, so existing configuration files without `obs.otlp` serialize identically and keep their exact config fingerprint. An empty `endpoint` disables the adapter. When `endpoint` is set, validation requires an absolute `http://` URL with a host and rejects `https`, other schemes, missing hosts, userinfo, queries (including a bare `?`), fragments, and malformed ports. `interval` defaults to `max(10s, obs.publish_interval)` and is rejected below `obs.publish_interval` or above `1h`.

### Off-engine export and bounded queue

**[Where the engine stops waiting](https://github.com/nickstrad/mini-gateway/blob/main/book/visuals.github.md#15-otlp-exporter)**

On a due push the engine hands a frozen copy to the queue. The worker pays the encoding and network costs.

<!-- draw-visual: ../diagrams/15-otlp-exporter.mmd -->
```text
┌──────┐   ┌─────┐   ┌─────────────┐   ┌──────┐   ┌────┐
│Engine├──►│Clone├──►│Bounded queue├──►│Worker├──►│HTTP│
└──────┘   └─────┘   └─────────────┘   └──────┘   └────┘
```

`Collector.Publish()` runs on the engine goroutine, so `Export(s)` must never encode JSON, allocate an HTTP request, or wait on a channel. On every publish, `Core.Export` updates the tenant slot tracker (`c.fold.Update(s)`) so slot ownership and quiet-tenant eviction match `promtext` publish for publish. Only when a push is due—the first publish, every `interval` anchored to the first, or when `PushNext()` forces the next publish—does `Export` take one deep copy (`s.Clone()`) plus a frozen copy of the slot set and append it to the queue ([`internal/obs/otlp/otlp.go`](../../internal/obs/otlp/otlp.go)):

```go
func (c *Core) Export(s obs.InstanceSnapshot) error {
	if c.closed {
		return ErrClosed
	}
	now := c.cfg.Clock()
	c.expire(now)
	if !plant.foldAtPush {
		c.fold.Update(s)
	}
	err := c.takePending()
	if !c.due(now) {
		return err
	}
	c.stats.Offered++
	if s.Seq <= c.lastSeq && !plant.staleSend {
		c.stats.Dropped[obs.DropSuperseded]++
		return err
	}
	for i := 0; i < len(c.queue); {
		if c.queue[i].failed {
			c.drop(i, obs.DropSuperseded)
			continue
		}
		i++
	}
	c.queue = append(c.queue, entry{id: c.nextID, seq: s.Seq, at: now, snap: s.Clone(), fold: c.fold.Frozen()})
	c.nextID++
	if len(c.queue) > QueueCap && !plant.unboundedQueue {
		c.drop(0, obs.DropQueueFull)
		return errors.Join(err, fmt.Errorf("%w: queue full (%d)", ErrDropped, QueueCap))
	}
	return err
}
```

Every bound is fixed and recorded in [`docs/capacity-table.md`](../../docs/capacity-table.md) and [`docs/timeout-budget.md`](../../docs/timeout-budget.md):

| Limit | Constant | Value | What happens when hit |
| --- | --- | --- | --- |
| Waiting snapshots | `QueueCap` | `4` (plus at most `1` in flight) | Oldest waiting entry dropped (`queue_full`); `Export` returns `ErrDropped`. |
| Encoded queue bytes | `MaxQueueBytes` | `4 MiB` (waiting + in flight) | Oldest waiting entries evicted (`queue_full`); next `Export` returns `ErrDropped`. |
| Single payload size | `MaxPayloadBytes` | `4 MiB` | Payload dropped unsent (`too_large`); next `Export` returns `ErrDropped`. |
| Per-attempt HTTP timeout | `PushTimeout(interval)` | `min(5s, interval/2)` | Request context cancelled; counted as `deadline` failure. |
| Response body read | `MaxResponseBytes` | `64 KiB` | Read capped at `64 KiB + 1`; overflow counts as `otlp_responses_garbage`. |
| Retry token bucket | `RetryBurst` | `2` tokens, `+1` per `interval` | Retries wait until a token refills or a newer snapshot supersedes them. |
| Retry backoff | `BackoffBase`..`MaxBackoff` | `250 ms` doubling to `min(5s, interval/2)` | Full jitter in `[b/2, b]` from a PCG stream seeded with FNV-64a of `Instance`; `Retry-After` seconds honored up to the same cap. |
| Shutdown wait | `FinalPushBound` | `2 s` | At most one attempt for an untried final snapshot; aborted on timer or second signal. |

Measured on the full catalog (2,991 points, 147 histograms, 40 tenants; `BenchmarkExportFullCatalog` on a 4-vCPU VM), `Export` on the engine goroutine takes ~0.71 ms (15 allocations) when no push is due and ~1.22 ms (170 allocations) when a push is due. The ~10.5 ms JSON encode (5,515 allocations, comparable to `promtext.Export`'s ~10.1 ms) runs on the background runner goroutine outside the mutex.

### Supersession, retry policy, and response handling

Because counters are cumulative totals, retrying an old failed snapshot after a newer due snapshot has arrived wastes a push on stale numbers. Three rules keep the queue fresh and strictly ordered:

- **Supersession.** When a due snapshot arrives in `Export`, any already-failed waiting snapshot is dropped as `superseded`. When an in-flight push fails and a newer snapshot is already queued, the failed one is dropped as `superseded` instead of re-queued. If a retry's backoff plus `PushTimeout` would run past the next scheduled `nextDue`, `retryAt` waits until `nextDue` so the next fresh snapshot supersedes it rather than overlapping.
- **Monotonic sequence order.** Any snapshot with `Seq <= lastSeq` (at or behind the highest sequence confirmed delivered) is dropped as `superseded` in `Export` and checked again in `Next` before sending.
- **Retryable vs. rejected.** Transport errors, attempt deadlines, and HTTP `429`, `502`, `503`, `504` are retryable (the OTLP/HTTP retryable status set). Every other non-200 status—such as `400` or `500`, plus redirects refused by `noRedirect`—is counted in `otlp_snapshots_rejected` and its failure class (`client_error`, `server_error`, `other_status`) and never retried. HTTP `200` always counts as delivered (`otlp_snapshots_delivered`). Its body is then parsed by [`ParseAnswer`](../../internal/shell/otlphttp/decode.go): an empty or whitespace body is valid; a JSON object may report `partialSuccess.rejectedDataPoints` (counted in `otlp_points_rejected`); anything that is not a JSON object (`null`, array, primitive), invalid JSON, trailing bytes, or a body exceeding `64 KiB` increments `otlp_responses_garbage`.

### The hand-written OTLP/HTTP JSON encoder

The runner goroutine asks `Core.Next(now)` for its next action (`ActIdle`, `ActWait`, `ActEncode`, `ActSend`, `ActExit`). On `ActEncode`, it calls `act.Job.Encode()` outside the core lock ([`internal/obs/otlp/encode.go`](../../internal/obs/otlp/encode.go)) and hands the bytes back via `Core.Encoded`. `Core.Encoded` ignores payloads offered while another push is in flight or for an entry already encoded, preventing in-flight plus queued bytes from bypassing `MaxQueueBytes`.

Each payload is one `ExportMetricsServiceRequest` sent with `Content-Type: application/json` and no compression:

- **Resource and scope:** `resource.attributes` carries `service.name = "mini-gateway"` and `service.instance.id = <instance>`. `scope` carries only `{"name": "mini-gateway"}`. Resource and scope versions are omitted deliberately so the Collector does not attach extra version labels to every Prometheus series.
- **Names and units:** Each metric uses `promtext.FamilyName` (for example `mg_obs_publishes_total` for a counter, `mg_pool_open` for a gauge) with `"unit": ""`, paired with the Collector's `translation_strategy: UnderscoreEscapingWithoutSuffixes` so names arrive in Prometheus unchanged.
- **Kinds and timestamps:** Counters encode as cumulative monotonic sums (`"aggregationTemporality":2,"isMonotonic":true`), gauges as gauges, and histograms as cumulative explicit-bucket histograms (`"aggregationTemporality":2`) with `BucketCounts` converting `promtext`'s cumulative counts into per-bucket counts, integer `explicitBounds`, and no `sum` field. Every `int64` value (`asInt`, `count`, `bucketCounts`, timestamps) is formatted as a JSON string per the protobuf JSON mapping. Points carry `startTimeUnixNano` (process start, for sums and histograms) and `timeUnixNano` stamped at the **offer instant** (`StartUnixNano + offerClock`), so a retried snapshot keeps the time its values were observed rather than claiming to be newer. Invalid UTF-8 in labels is replaced with `U+FFFD` (the Unicode replacement character), and quotes, backslashes, and control characters (including DEL) are escaped.

### The HTTP runner and bounded shutdown

[`internal/shell/otlphttp/otlphttp.go`](../../internal/shell/otlphttp/otlphttp.go) runs one background goroutine backed by an HTTP/1.1 transport sized for at most one in-flight push (`MaxConnsPerHost: 1`, `DisableCompression: true`, `ForceAttemptHTTP2: false`). Its loop holds `e.mu` only for `Next`, `Encoded`, and `Done` transitions; encoding and `client.Do` run unlocked:

```go
func (e *Exporter) run() {
	defer close(e.done)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	closing := e.closing
	for {
		e.mu.Lock()
		act := e.core.Next(e.clock())
		e.mu.Unlock()
		switch act.Kind {
		case otlp.ActExit:
			return
		case otlp.ActEncode:
			payload := act.Job.Encode()
			e.mu.Lock()
			e.core.Encoded(act.ID, payload)
			e.mu.Unlock()
		case otlp.ActSend:
			r := e.push(act)
			e.mu.Lock()
			_ = e.core.Done(act.ID, e.clock(), r)
			e.mu.Unlock()
		case otlp.ActWait:
			timer.Reset(time.Duration(max(act.Until-e.clock(), 0)))
			e.wait(timer.C, &closing)
			timer.Stop()
		default:
			e.wait(nil, &closing)
		}
	}
}
```

Shutdown coordinates three places in the shell ([`internal/shell/engine.go`](../../internal/shell/engine.go), [`internal/shell/shell.go`](../../internal/shell/shell.go), [`internal/shell/admin.go`](../../internal/shell/admin.go)):

1. Before the final publish at engine exit, `engineExit` calls `PushNext()` so the final snapshot is always offered and queued last.
2. `closeObs` closes the CSV writer **first**, then the OTLP exporter with the shell's stop context. That guarantees complete CSV files on disk even if a second signal cuts off the final HTTP push.
3. `Core.Close` keeps at most the newest **untried** waiting snapshot and drops any already-attempted entry as `closed`, so shutdown never retries or sleeps on a backoff timer when the Collector is down. `Exporter.Close(stop)` treats a `nil` stop as `context.Background()`. If `stop` is already cancelled, it aborts the core and cancels `runCtx` inside the same critical section that closes `e.closing`, preventing the runner from waking to start a new HTTP request. Otherwise it waits for the runner to finish that one final attempt up to `FinalPushBound` (`2 s`) or until `stop` fires, then aborts and waits up to `CloseSlack` (`500 ms`) before returning `ErrStuck`.

### Self-metrics and health

`otlphttp.Exporter` implements `obs.PushReporter`, feeding 15 self-metrics under component `obs` ([`internal/obs/self.go`](../../internal/obs/self.go)) without `internal/obs` importing the adapter:

- **Counters:** `otlp_snapshots_offered`, `otlp_pushes`, `otlp_retries`, `otlp_snapshots_delivered`, `otlp_snapshots_rejected`, `otlp_snapshots_dropped{reason=queue_full|superseded|too_large|closed}`, `otlp_push_failures{reason=transport|deadline|throttled|unavailable|client_error|server_error|other_status}`, `otlp_points_rejected`, and `otlp_responses_garbage`. (The timeout failure reason is named `deadline` rather than `timeout` because snapshot hygiene tests forbid the substring `time` in snapshot keys.)
- **Gauges:** `otlp_queue_depth`, `otlp_in_flight`, `otlp_queue_bytes`, `otlp_push_latency_last` (ns, merged across a fleet by `max`), `otlp_interval` (ns, merged by `max`, `0` when the adapter is off), and `otlp_tenants_tracked` (matching `prom_tenants_tracked` publish for publish).

The conservation law `offered == delivered + dropped + rejected + queued + in_flight` holds after every step, and `pushes == first_attempts + retries`.

`obs.CollectorRule()` (unchanged from [Chapter 3](03-observability-spine.md)) marks health `degraded` with `"adapter export failing: otlp"` whenever `Export` returns an error—namely `queue_full`, `too_large` or byte-cap eviction, or post-`Close` calls—and never `failed`. Because `superseded` is counted without returning an `Export` error, health stays `ok` through a Collector outage (discussed under [Stated limits](#stated-limits)).

---

## Dev stack walkthrough and the recorded chain check

[`deploy/obs-dev/`](../../deploy/obs-dev/docker-compose.yml) packages the Collector and Prometheus leg with pinned image digests ([`deploy/obs-dev/images.lock`](../../deploy/obs-dev/images.lock): `otel/opentelemetry-collector-contrib:0.145.0` and `prom/prometheus:v3.9.1`), tmpfs storage for Prometheus, and every published port bound to `127.0.0.1` (`4318` for OTLP/HTTP, `9090` for Prometheus, overridable in [`deploy/obs-dev/env.sh`](../../deploy/obs-dev/env.sh)).

The Collector config ([`deploy/obs-dev/otelcol.yaml`](../../deploy/obs-dev/otelcol.yaml)) wires one metrics pipeline:

```yaml
receivers:
  otlp:
    protocols:
      http:
        endpoint: 0.0.0.0:4318
processors:
  batch:
    timeout: 200ms
exporters:
  prometheus:
    endpoint: 0.0.0.0:8889
    send_timestamps: false
    metric_expiration: 10m
    translation_strategy: UnderscoreEscapingWithoutSuffixes
    resource_to_telemetry_conversion:
      enabled: true
service:
  pipelines:
    metrics:
      receivers: [otlp]
      processors: [batch]
      exporters: [prometheus]
```

And [`deploy/obs-dev/prometheus.yml`](../../deploy/obs-dev/prometheus.yml) scrapes `otelcol:8889` every second with `honor_labels: true`, preserving the gateway's `instance` label derived from `service.instance.id` instead of overwriting it with `otelcol:8889`:

```yaml
global:
  scrape_interval: 1s
  scrape_timeout: 1s
  evaluation_interval: 1s
scrape_configs:
  - job_name: mg-otelcol
    honor_labels: true
    static_configs:
      - targets: ["otelcol:8889"]
```

### Running the stack locally

From a clean checkout, two workflows bring the chain up (timings from a recorded clean-checkout run on a 4-vCPU VM; run `make obs-down` before `make run-up OTLP=1` because both use the same default loopback ports):

- **Collector + Prometheus only**, for pointing your own gateway config (`"obs": {"otlp": {"endpoint": "http://127.0.0.1:4318/v1/metrics"}}`) at the stack:
  - `make obs-up` (exited `0` in `8.2 s`): starts `otelcol` and `prometheus`, waits until Prometheus reports `otelcol:8889` up, and prints `http://127.0.0.1:4318/v1/metrics` and `http://127.0.0.1:9090/`.
  - `make obs-down` (exited `0` in `2.5 s`): stops and removes the stack.
- **Full local dev stack with OTLP on** (Postgres 17 + gateway + Collector + Prometheus, omitting `deploy/dev`'s standalone Prometheus so Prometheus sees only the OTLP route):
  - `make run-up OTLP=1` (exited `0` in `18.3 s`): builds the binaries, starts Postgres 17 plus the `obs-dev` Collector/Prometheus pair, launches `mini-gateway` pushing to `127.0.0.1:4318/v1/metrics`, verifies Prometheus receives pushed series (e.g. `mg_obs_publishes_total{instance="gw-dev",job="mini-gateway",...}` = `7`), and prints the URLs.
  - `make run-down` (exited `0` in `3.8 s`): stops the gateway and removes both compose projects, leaving zero `mg-*` containers, networks, or volumes while keeping flushed CSV runs under `/tmp/mg-dev`.

### End-to-end chain check (`scripts/obs-chain.sh`)

[`scripts/obs-chain.sh`](../../scripts/obs-chain.sh) validates `otelcol.yaml` against the pinned Collector binary, starts an isolated compose project (`mg-obs-chain-<pid>`) on free loopback ports, and runs `TestObsChain` ([`test/e2e/c15_chain.go`](../../test/e2e/c15_chain.go)) with both CSV flush and OTLP push enabled.

The scenario runs two phases against live Postgres 17, the real `mini-gateway` binary, the pinned Collector, and live Prometheus:

1. **Solo instance with faults:** 40 tenants (32 labelled slots, 8 folded into `other`), each sending one `SELECT` every `400 ms`, publish interval `200 ms`, OTLP interval `1 s`. After `6 s` of steady traffic, the test runs `docker stop` on the Collector for ~`6 s`, restarts it, runs steady again, then runs `docker pause` on the Collector for `4 s` before sending `SIGTERM` to the gateway. Once Prometheus observes the final `mg_obs_publishes_total`, the comparator ([`test/e2e/c15_compare.go`](../../test/e2e/c15_compare.go)) joins every Prometheus `mg_*` series against the final CSV flush.
2. **Three-instance fleet:** Three `mini-gateway` processes push with distinct `service.instance.id` values (`gw-c15-1`, `gw-c15-2`, `gw-c15-3`) for `8 s`. The comparator checks each instance individually against its own CSV flush, then compares Prometheus's fleet aggregation (`sum` / `max without (instance, service_instance_id)`) against `obs.Merge` over the three CSV flushes.

Here is the recorded run from [`agent_work/chunks/c15-otlp/obs-chain/summary.md`](../../agent_work/chunks/c15-otlp/obs-chain/summary.md) (full machine-readable record in [`result.json`](../../agent_work/chunks/c15-otlp/obs-chain/result.json), 45 checks in `60 s` wall / `47 s` test):

```text
obs-chain: pass validate                           otelcol.yaml accepted by the pinned Collector
obs-chain: pass gw-c15-solo/final-push             131 in Prometheus after 15ms | want 131 (final CSV flush)
obs-chain: pass gw-c15-solo/labelled-tenants       32 | want 32
obs-chain: pass gw-c15-solo/counters-untenanted    608 series equal | want 608 series
obs-chain: pass gw-c15-solo/counters-tenants       512 series equal | want 512 series
obs-chain: pass gw-c15-solo/counters-other         16 series equal | want 16 series
obs-chain: pass gw-c15-solo/gauges                 593 series equal | want 593 series
obs-chain: pass gw-c15-solo/histograms             720 series equal | want 720 series
obs-chain: pass gw-c15-solo/join                   2449 Prometheus series, 40 _sum series and 0 zero series of histograms with no samples (listed differences) | want 2449 series from the CSV flush
obs-chain: pass gw-c15-solo/goodput                2600 served, 0 errors, 0 late beyond 2s | want 2600 served, 0 errors, 0 late
obs-chain: pass gw-c15-solo/outage-counters        push failures + drops 0 before the stop, 18 at the restart | want moved during the stop
obs-chain: pass gw-c15-solo/pause-counters         push failures 15 before the pause, 20 after it | want moved during the pause (pushes end at the deadline)
obs-chain: pass gw-c15-solo/health                 102 samples ok, 0 degraded for the otlp adapter | want ok, or degraded only with adapter export failing: otlp
obs-chain: pass gw-c15-solo/config                 adapters 4, export_errors{reason=otlp} row true, otlp_interval 1000000000, 26 snapshots offered over 25 s | want adapters 4, the row present, otlp_interval 1000000000, 24 to 28 offered
obs-chain: pass fleet/goodput                      800 served, 0 errors, 0 late beyond 2s | want 800 served, 0 errors, 0 late
obs-chain: pass gw-c15-1/join                      1575 Prometheus series, 21 _sum series and 0 zero series of histograms with no samples (listed differences) | want 1575 series from the CSV flush
obs-chain: pass gw-c15-2/join                      1529 Prometheus series, 20 _sum series and 0 zero series of histograms with no samples (listed differences) | want 1529 series from the CSV flush
obs-chain: pass gw-c15-3/join                      1529 Prometheus series, 20 _sum series and 0 zero series of histograms with no samples (listed differences) | want 1529 series from the CSV flush
obs-chain: pass fleet/labelled-tenants             40 | want 40
obs-chain: pass fleet/counters-untenanted          608 series equal | want 608 series
obs-chain: pass fleet/counters-tenants             640 series equal | want 640 series
obs-chain: pass fleet/counters-other               0 series equal | want 0 series
obs-chain: pass fleet/gauges                       677 series equal | want 677 series
obs-chain: pass fleet/histograms                   846 series equal | want 846 series
obs-chain: pass fleet/join                         2771 Prometheus series, 47 _sum series and 0 zero series of histograms with no samples (listed differences) | want 2771 series from the CSV flush
VERDICT: PASS (45 checks, 60 s, result /tmp/zgw-c15/runs/chain-result.json)
```

During the `6 s` Collector stop and `4 s` pause, the solo gateway served all `2,600` client statements with `0` errors and `0` replies late beyond `2 s`. Push failures and drops moved from `0` to `18` across the stop and failures moved from `15` to `20` across the pause. Fifteen milliseconds after shutdown, Prometheus held publish `131` matching the final CSV flush across all `2,449` series (plus the `40` zero `_sum` series exposed by the Collector).

---

## Testing and what the tests proved

Outside Docker, the OTLP adapter is tested across five layers—core state machine, HTTP runner under `testing/synctest` (Go's deterministic virtual-time scheduler for concurrent code), process shell, deterministic simulator (tier S), and comparator mutation tests:

- **Core, parity, allocations, and import boundaries ([`internal/obs/otlp`](../../internal/obs/otlp)):** `obstest.Conformance` at `Folded` fidelity; golden JSON encoding; full-catalog parity against `promtext` across every declared metric; allocation bounds on `Export` (≤ slot update when not due, ≤ slot update + `Clone` + 8 when due); saturating tenant fold matching `promtext`; queue byte cap eviction (`MaxQueueBytes`); refusal to send `Seq <= lastSeq`; shutdown with no backoff retry; and the `net/http` import guard.

```sh
$ go test -v -count=1 -timeout 60s -run '^(TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog|TestExportAllocatesOnlyTheSlotUpdateAndOneCopy|TestTheOTLPTenantFoldSaturatesLikePromtext|TestCloseNeverRetriesNorWaitsOnABackoff|TestTheQueueByteCapDropsTheOldestEncoded|TestASequenceNotAboveTheLastDeliveredIsNeverSent|TestOnlyTheRunnerTheShellCmdAndTestsImportNetHTTP)$' ./internal/obs/otlp/
=== RUN   TestExportAllocatesOnlyTheSlotUpdateAndOneCopy
--- PASS: TestExportAllocatesOnlyTheSlotUpdateAndOneCopy (0.23s)
=== RUN   TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog
--- PASS: TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog (19.72s)
=== RUN   TestOnlyTheRunnerTheShellCmdAndTestsImportNetHTTP
--- PASS: TestOnlyTheRunnerTheShellCmdAndTestsImportNetHTTP (0.04s)
=== RUN   TestCloseNeverRetriesNorWaitsOnABackoff
--- PASS: TestCloseNeverRetriesNorWaitsOnABackoff (0.01s)
=== RUN   TestTheQueueByteCapDropsTheOldestEncoded
--- PASS: TestTheQueueByteCapDropsTheOldestEncoded (0.00s)
=== RUN   TestASequenceNotAboveTheLastDeliveredIsNeverSent
--- PASS: TestASequenceNotAboveTheLastDeliveredIsNeverSent (0.00s)
=== RUN   TestTheOTLPTenantFoldSaturatesLikePromtext
--- PASS: TestTheOTLPTenantFoldSaturatesLikePromtext (0.00s)
ok  	github.com/nickstrad/mini-gateway/internal/obs/otlp	20.022s
```

- **HTTP runner and shell isolation ([`internal/shell/otlphttp`](../../internal/shell/otlphttp/otlphttp.go), [`internal/shell/otlp_test.go`](../../internal/shell/otlp_test.go)):** Under `testing/synctest`, a receiver that accepts TCP connections and never answers leaves client statement latency and publish cadence (`31 == 31`) identical to the control with OTLP disabled; a test-only plant that moves POST onto the engine goroutine (`TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing`) makes the same check fail (`0` publishes, client reply stalled `5 s`). Runner tests verify `Close` during backoff neither retries nor waits (both with tokens available and tokens spent), a pre-cancelled stop starts zero requests, and non-object JSON replies (`null`, arrays, primitives) count as garbage.

```sh
$ go test -v -count=1 -timeout 60s -run '^(TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs|TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing)$' ./internal/shell/
=== RUN   TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs
--- PASS: TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs (0.09s)
=== RUN   TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing
--- PASS: TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing (0.03s)
ok  	github.com/nickstrad/mini-gateway/internal/shell	0.137s
```

- **Deterministic simulator (tier S) and comparator mutations ([`test/e2e/c15_tiers_test.go`](../../test/e2e/c15_tiers_test.go), [`test/e2e/c15_compare_test.go`](../../test/e2e/c15_compare_test.go)):** Across 5 seeds and 8 scripted receiver behaviors (`delivered`, every third `503`, every second `429` with `Retry-After`, `400`, `200` with garbage and rejected points, connection refused, no answer, and late answer), client result digests match the control run byte for byte; charging receiver delay to the engine breaks those digests (`TestChargingTheReceiverDelayToTheEngineChangesTheDigests`). `TestEveryChainRuleFailsOnAMutation` runs 17 single-defect mutations against `CompareChain`—including off-by-one counters, moved tenants, bucket mismatches, extra or missing series, undeclared zero histogram series, non-zero or orphaned `_sum` series, and equal values above `2^53`—and requires every mutation to fail.

```sh
$ go test -v -count=1 -timeout 60s -run '^(TestEveryChainRuleFailsOnAMutation|TestOTLPLeavesTheSimulatedDataPathUntouched|TestChargingTheReceiverDelayToTheEngineChangesTheDigests)$' ./test/e2e/
=== RUN   TestEveryChainRuleFailsOnAMutation
    ... 17/17 subtests PASS
--- PASS: TestEveryChainRuleFailsOnAMutation (0.15s)
=== RUN   TestOTLPLeavesTheSimulatedDataPathUntouched
    ... 40/40 subtests (5 seeds × 8 receivers) PASS
--- PASS: TestOTLPLeavesTheSimulatedDataPathUntouched (4.10s)
=== RUN   TestChargingTheReceiverDelayToTheEngineChangesTheDigests
--- PASS: TestChargingTheReceiverDelayToTheEngineChangesTheDigests (0.13s)
ok  	github.com/nickstrad/mini-gateway/test/e2e	4.388s
```

- **Catalog stability ([`internal/obs/catalog/stability_test.go`](../../internal/obs/catalog/stability_test.go)):** Confirms zero changes to non-`obs` declarations (`TestEveryBaseDeclarationIsUnchangedAndAdditionsAreUnderObs`, `0.012s`).

---

## Stated limits

- **Exact comparison stops at `2^53`.** Prometheus stores sample values as 64-bit IEEE floats (`float64`), which represent every integer exactly up to `2^53` and round larger integers. Counter, gauge, and histogram equality in the chain check holds for values with magnitude at most `2^53`; [`CompareChain`](../../test/e2e/c15_compare.go) rejects any run where either side holds a larger value rather than comparing rounded floats.
- **A Collector outage of any length does not turn health `degraded`.** Because `PushTimeout = min(5s, interval/2) <= interval/2`, every failing push ends before the next scheduled publish, and the next due snapshot supersedes the failed entry. Supersession is counted (`obs.otlp_snapshots_dropped{reason=superseded}`) rather than returned as an `Export` error, so an outage alone never fills `QueueCap` and never flips `obs.CollectorRule()` to `degraded`. Operators observe Collector outages through `obs.otlp_push_failures` and `obs.otlp_snapshots_dropped{reason=superseded}`; health turns `degraded` only when the runner falls behind (`queue_full`), a payload exceeds `MaxPayloadBytes` or `MaxQueueBytes`, or after `Close`.
- **One final push attempt inside `2 s`; CSV precedes it.** At shutdown, an untried final snapshot gets one attempt bounded by `FinalPushBound` (`2 s`) with no retries, and a second signal aborts it immediately. Because CSV closes before OTLP, the final CSV flush carries push counters as of the final publish, not the outcome of that final HTTP push.
- **Offer-time timestamps and restart resets.** Every point is stamped with the time its snapshot was offered (`StartUnixNano + offerClock`), not the HTTP send instant. Restarting the proxy sets a new `startTimeUnixNano`, which Prometheus treats as a counter reset.
- **Saturating tenant fold and non-monotonic `other`.** Folded tenant sums and histogram counts saturate at `int64` bounds on both `promtext` and OTLP rather than wrapping. On both routes, when a previously folded tenant claims an evicted slot out of `other`, `other` decreases.
- **Plain HTTP JSON only.** `https` endpoints are rejected at config load; there is no TLS on the OTLP leg, no gRPC transport, no HTTP compression, and no OpenTelemetry SDK.
- **Collector-added labels, `target_info`, and zero `_sum`.** Beyond `promtext`'s labels, the pinned Collector and Prometheus add `job`, `instance`, `otel_scope_name`, `service_name`, `service_instance_id`, one `target_info` series per instance, and a `_sum` series of `0` for every histogram (the snapshot carries no sum and the adapter sends none).
- **Drops lose gauge samples, not counter totals.** While a later push succeeds, cumulative counters catch up; intermediate gauge samples from dropped snapshots are gone.
- **Shared defaults and `obs.detail` off.** `obs.prom_tenant_max` and `obs.export_buckets` from [section 7.4 of the plan](../../PLAN.md#74-label-policy) are not implemented; both adapters use `promtext`'s defaults (`TenantMax = 32`, `EvictAfter = 60`, 16 coarse bounds). With `obs.detail` off, neither route emits tenant labels or histograms.
- **One Prometheus per route.** A single Prometheus instance should consume either `/metrics` or the Collector leg, not both (`make run-up OTLP=1` omits `deploy/dev`'s Prometheus for this reason).
- **HTTP `200` always counts as delivered.** Any `200` response increments `otlp_snapshots_delivered`; non-object JSON, trailing bytes, oversized bodies (`> 64 KiB`), or malformed `partialSuccess` fields increment `otlp_responses_garbage`.
- **Engine-goroutine publish cost.** On the full catalog, `Export` costs about `1.2 ms` on the engine goroutine when a push is due (`0.7 ms` otherwise); the ~`10.5 ms` JSON encode runs off the engine on the runner goroutine.
