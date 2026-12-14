# mini-gateway

`mini-gateway` is a Go proxy that sits in front of one ordinary Postgres 17 server and speaks the Postgres wire protocol (the message format Postgres clients already use), so applications connect to it as if it were Postgres. It collapses many client connections into a bounded pool lent one transaction at a time (transaction pooling), terminates client TLS (Transport Layer Security, encrypted connections), and lets identical in-flight read-only statements share one database round trip (coalescing).

Under overload, it enforces per-tenant admission control: bounded per-tenant queues, two selectable CoDel (Controlled Delay) shedding modes with newest-first service (adaptive LIFO, last-in first-out), weighted per-tenant fairness, an integer AIMD (additive-increase, multiplicative-decrease) concurrency limit, and an optional GCRA (Generic Cell Rate Algorithm, equivalent to a leaky bucket) rate gate.

**Status:** Complete. All sixteen plan chunks after the foundation are built and verified, and the companion book—a preface with a topic map plus sixteen chapters (Chapters 1 through 15 and Chapter 6a)—is complete at https://nickstrad.github.io/mini-gateway/book/. The project began from the plan approved on 2026-11-24 ([PLAN.md](PLAN.md#18-nicks-rulings-the-decision-record)); it was first named `mini-zgateway`, and earlier documents keep that name.

## Quick start

### Prerequisites

- **Go 1.26** — builds the binaries (`cmd/mini-gateway`, `cmd/loadgen`, `cmd/mgctl`) and runs unit, property, simulator, and `cmd/mgsim` checks.
- **DuckDB CLI `2.x`** (on `PATH` or in `~/.local/bin`) — runs `scripts/csv-assert.sh`, `make report`, and the DuckDB-backed Go tests (`internal/obs/simrun` and `test/analysis/bench`).
- **Docker with `postgres:17`** — runs live Postgres 17 suites (**tier R**, `scripts/tier-r.sh`, `make chaos`), the local dev stack (`make run-up`), the **OTLP** (OpenTelemetry Protocol) chain check (`scripts/obs-chain.sh`), and `make bench`.
- **Python 3** — builds the static site and book locally (`make site` / `scripts/site.sh`).

### Build and run the proxy binary

- Build the binary:
  `go build -o /tmp/mini-gateway ./cmd/mini-gateway`
- Derive a **SCRAM-SHA-256** (Postgres's challenge-response password login) verifier for the `tenants` table in your JSON config (pass `-password -` to read from stdin):
  `go run ./cmd/mini-gateway -verifier -password example-pw`
- Validate a config file and print its fingerprint. Start from [internal/config/testdata/example.json](internal/config/testdata/example.json). With `client_tls.mode` set to `"require"`, provide readable `cert_file` and `key_file`; for plaintext local testing, set `client_tls.mode` to `"off"`:
  `/tmp/mini-gateway -config <file> -check`
- Run the proxy until `SIGTERM` or `SIGINT` (the first signal starts a bounded graceful drain; a second stops immediately; the admin listener serves `/healthz`, `/stats`, and `/metrics` on `admin_listen`):
  `/tmp/mini-gateway -config <file>`

### Run the local dev stack and operator tools

Watch the gateway under constant **open-loop** load (requests sent on a fixed schedule regardless of reply latency) with Postgres 17 and Prometheus (all ports bound on `127.0.0.1`; settings in [deploy/dev/env.sh](deploy/dev/env.sh)):

- `make run-up` (pass `OTLP=1` to push through the OpenTelemetry Collector instead of scraping `/metrics`) — builds `mini-gateway`, `mgctl`, and `loadgen`, starts Postgres 17 and Prometheus (or the `obs-dev` Collector + Prometheus pair when `OTLP=1`) in Docker, starts the gateway on the host, waits until Prometheus reports the target up, and prints the Prometheus UI, targets, and graph URLs.
- `make obs-up` / `make obs-down` — starts and stops the pinned OpenTelemetry Collector (`127.0.0.1:4318/v1/metrics`) and Prometheus (`127.0.0.1:9090`) leg in [deploy/obs-dev/](deploy/obs-dev/docker-compose.yml) on its own so a host gateway configured with `obs.otlp.endpoint` can push to it.
- `make load RATE=100 DURATION=30s PROFILE=simple|errors SEED=<n>` — runs open-loop load via [cmd/loadgen](cmd/loadgen/main.go) against the dev gateway and flushes its snapshot to CSV under `/tmp/mg-dev/load/`. When achieved rate falls below target, `loadgen` prints a `SHORTFALL` line and exits `3`, so `make` exits `2`. Use `go run ./cmd/loadgen -plan 10 -seed 7 -profile errors` to inspect a plan offline.
- `make run-down` — stops the gateway and removes the stack's containers, network, and volumes (including the `obs-dev` pair when started with `OTLP=1`) while keeping flushed CSV runs under `/tmp/mg-dev/` for reporting.
- `make report RUNS=<dir...>` (or `make report SEEDS=3` to run deterministic simulator **tier S** e2e scenarios and report over them) — runs [scripts/report.sh](scripts/report.sh) with DuckDB `2.x` to print claims, inputs, coverage tables, full assertion and oracle failures, and a one-line verdict.
- `go run ./cmd/mgctl -admin 127.0.0.1:56433 <subcommand>` — read-only CLI for a running gateway (`health`, `stats -watch`, `metrics`, `tenants [-config <file>]`, `config show [-config <file>]`), plus offline `config check <file>`, `verifier -password <pw|->`, and single-statement `query -user <u> -password <pw|-> "<sql>"` (with error-contract decoding). Set `MGCTL_TRANSCRIPT=<file>` to log commands and redacted output.

## What it does

Every proxy core is written **sans-I/O**: it takes explicit timestamps and events, returns actions, and touches no sockets, goroutines, wall clocks, or floating-point arithmetic. The same engine runs inside the deterministic simulator and inside the live binary over TCP and `crypto/tls`:

- **Postgres wire protocol, TLS, and SCRAM-SHA-256 (`internal/pgwire`, [Chapter 4](book/chapters/04-wire-sessions.md)).** Hand-written framing, client and database startup/TLS/SCRAM-SHA-256 state machines, and query-cycle trackers over the Go standard library. Tenants authenticate by startup user name against static salted verifiers while backend connections log into Postgres under one shared role.
- **Statement boundary, error contract, and safe shape (`internal/work`, [Chapter 5](book/chapters/05-classifier.md)).** A protocol-free work vocabulary, wire reply builders, extended-protocol discard-until-`Sync`, a 24-row error contract ([`docs/error-contract.md`](docs/error-contract.md)), a SQL lexer that rejects 15 visible session-level features early ([`docs/reject-list.md`](docs/reject-list.md)), and a lexer-independent byte-level safe-shape recogniser for shared reads ([`docs/safe-shape.md`](docs/safe-shape.md)).
- **Transaction-lease engine and runtime shell (`internal/proxy`, `internal/shell`, `internal/config`, [Chapter 6](book/chapters/06-walking-skeleton.md)).** `proxy.Engine` lends one backend connection per transaction, runs `DISCARD ALL` on release (`always` or `on-switch`, with optional `setseed` re-seeding), and sits behind a goroutine shell with TLS on both legs, fail-closed JSON configuration, an isolated admin HTTP listener, and generated timeout-budget and capacity tables ([`docs/timeout-budget.md`](docs/timeout-budget.md), [`docs/capacity-table.md`](docs/capacity-table.md)).
- **Connection pool and circuit breaker (`internal/pool`, [Chapter 7](book/chapters/07-pool.md)).** Hard `open + connecting` cap, concurrent-connect cap and one-slot GCRA creation-rate pacing, jittered idle timeouts and max lifetimes, off-path empty-query checks and `suspect` propagation for silent connection death, bidirectional TCP keepalives, a single database-down circuit breaker, dirty-connection clean-up (`cancel`, drain, `ROLLBACK`, reset), `timeouts.idle_in_transaction` (`25P03`), and bounded cancel forwarding on a second connection.
- **Admission queues, fairness, adaptive limit, and rate gate (`internal/admission`, [Chapters 8](book/chapters/08-admission-queues.md), [9](book/chapters/09-fairness.md), and [10](book/chapters/10-adaptive-limit.md)).** Per-tenant bounded rings with selectable `timeout` and `control-law` CoDel shedding modes, adaptive LIFO with head sweep and hold hysteresis (plus simulator-only `fifo` and `folly` comparison arms and `scripts/admission-head-to-head.sh`), weighted two-group round-robin fairness with held-transaction accounting and last-slot reservation, a pure integer AIMD concurrency limit driven by database round-trip time, timeouts, and connection-class failures, and an optional per-tenant GCRA rate gate (`53M02` pre-forward refusals).
- **Request coalescing (`internal/coalesce`, [Chapter 11](book/chapters/11-coalescer.md)).** Single-copy in-flight read sharing with `auto`, `hinted`, and `off` modes, `strict` (default, never older than the request) and `relaxed` joins, creation-ordered flight deadlines, waiter reference counting and handoff, bounded waiters/reply bytes/flights/no-share ring, and opt-in rank-only hot-key tracking.
- **Budgeted pre-forward retries (`internal/retry`, [Chapter 12](book/chapters/12-retry-policy.md)).** `off` by default; `pre-forward-once` uses an integer tenths-of-a-token budget, re-enters the tenant admission queue with request-deadline clamping and a dispatch breaker re-check, and is documented row by row in [`docs/fault-matrix.md`](docs/fault-matrix.md).
- **Static `N`-instance fleets and bounded graceful drain (`internal/config/fleet.go`, `internal/proxy/drain.go`, `internal/pool/drain.go`, `internal/shell/drain.go`, [Chapter 13](book/chapters/13-fleet-and-drain.md)).** Static budget division at config load with remainder, unused-budget, and cancel-reserve warnings, fail-closed drain timeout nesting, two-signal shutdown, and generated fleet guarantees ([`docs/fleet-guarantees.md`](docs/fleet-guarantees.md)).
- **Snapshot observability and OTLP/HTTP push (`internal/obs`, `internal/obs/otlp`, `internal/shell/otlphttp`, [Chapters 3](book/chapters/03-observability-spine.md) and [15](book/chapters/15-otlp-exporter.md)).** A collector, metric registry, per-component snapshot adapters, Prometheus text serving, CSV flush with generated schema ([`docs/csv-schema.md`](docs/csv-schema.md)), DuckDB SQL assertions, and a hand-written stdlib OTLP/HTTP JSON push exporter with bounded queue, retry budget, and 15 `obs` self-metrics.

## How it is tested

Verification runs in two tiers before any benchmark claim is made:

- **Tier S (deterministic simulator, [Chapters 1](book/chapters/01-simulator-kernel.md) and [2](book/chapters/02-simulated-world.md)).** A single-threaded event loop driven by one 64-bit seed, virtual clock, named random streams, simulated byte-stream TCP (`simnet`), simulated TLS (`simtls`), a wire-level fake Postgres 17 (`fakepg`), and open-loop simulated clients. Every proxy mechanism and multi-instance fleet scenario runs under repeatable byte splits, stalls, resets, and silent drops, with invariants checked in Go and over flushed CSV snapshots in DuckDB SQL.
- **Tier R (live Postgres 17).** Real `mini-gateway` processes against throwaway `postgres:17` Docker containers on loopback, covering wire startup fidelity, differential SQL classifier oracles, pool and overload suites, three-instance fleet runs, open-loop benchmarks ([Chapter 14](book/chapters/14-benchmarks-and-trade-offs.md)), and the live Prometheus-vs-CSV OTLP chain check ([Chapter 15](book/chapters/15-otlp-exporter.md)).

### Main verification targets

On macOS, start Docker Desktop and run `make test-docker`. It runs `make test` in Linux against the current checkout, including uncommitted changes. The image includes Go 1.26 and DuckDB 2.0.0 so the SQL tests run independently of the host installation. Docker volumes cache Go modules and build outputs between runs. Find logs and `result.json` in `agent_work/ci/gate/`.

On Linux, run the targets directly:

- `make test` (same as `make ci`) — runs `scripts/ci-fast.sh`, the fast CI check set: formatting, build, vet, lints, and short simulator/wire tests, including replaying the fake against the recorded Postgres 17 transcript.
- `make chaos` — runs every named tier S scenario (5 seeds each) with DuckDB SQL assertions plus tier R live Postgres 17 tests.
- `make bench` — runs `scripts/bench.sh` (with `scripts/bench-archive.sh` and `scripts/bench-provenance.sh`): open-loop calibration, 10+ interleaved runs per arm against Postgres 17 under `/tmp/mini-gateway-bench.lock` (with **A/A noise floors**—the spread between identical arms on the same host—foreign-CPU gating, and pre-committed margins in [test/analysis/bench/margins.csv](test/analysis/bench/margins.csv)), archive reduction, and DuckDB verdict reporting. Pass `BENCH_ONLY=b4` for a single benchmark, or `BENCH_REPORT=<dir> scripts/bench.sh` to regenerate the report over the committed archive (`agent_work/chunks/c14-bench/campaign/main.tar.gz`) without running Postgres. See [docs/knowledge/bench-method.md](docs/knowledge/bench-method.md) for flags and operational notes.

### Targeted test and tool commands

- `go test -count=1 ./...` — runs the full unit, property, simulator, e2e tier S, observability, and fault-checking test suites without Docker. DuckDB-backed tests in `internal/obs/simrun` and `test/analysis/bench` skip when `duckdb` is absent unless `MG_REQUIRE_DUCKDB=1` is set.
- `go test -race -count=1 ./internal/shell/... ./internal/config/...` — runs the goroutine shell (`testing/synctest` and loopback TCP/TLS) and config suites under the race detector (or `scripts/race-long.sh` for repeated multi-package race runs).
- `CHAOS_SEEDS=3 CHAOS_TIER_R=0 scripts/chaos.sh` (or `make chaos` to run both tier S and tier R when Docker is present) — runs every named tier S scenario and its DuckDB SQL assertions, printing one summary line per scenario (`VERBOSE=1` prints raw output).
- `scripts/fuzz-plant.sh` — verifies the operation fuzz targets catch all nine planted ordering bugs (`FuzzEngineOps`, `FuzzPoolOps`, `FuzzAdmissionOps`, `FuzzFairnessOps`, `FuzzLimitOps`, `FuzzRateGateOps`, `FuzzCoalesceOps`, `FuzzRetryOps`, and drain accounting in `FuzzEngineOps`) within the 20 s budget each.
- `go run ./cmd/mgsim list` and `go run ./cmd/mgsim run <scenario> -seed N [-trace]` — list and run the 16 `mgsim` scenarios (11 toy echo scenarios plus 5 direct-to-database baselines).
- `scripts/gen-docs.sh --check` — regenerates [docs/error-contract.md](docs/error-contract.md), [docs/fault-matrix.md](docs/fault-matrix.md), [docs/fleet-guarantees.md](docs/fleet-guarantees.md), [docs/reject-list.md](docs/reject-list.md), [docs/safe-shape.md](docs/safe-shape.md), [docs/timeout-budget.md](docs/timeout-budget.md), [docs/capacity-table.md](docs/capacity-table.md), and [docs/csv-schema.md](docs/csv-schema.md) into a scratch directory and fails if any differs from the committed document.
- `scripts/tier-r.sh` — starts throwaway `postgres:17` Docker containers on loopback, runs all live Postgres 17 tests, and removes the containers on exit.
- `scripts/obs-chain.sh` — validates [deploy/obs-dev/otelcol.yaml](deploy/obs-dev/otelcol.yaml), starts an isolated Collector + Prometheus stack in Docker, runs `TestObsChain` against live Postgres 17 (including Collector stop/pause faults and a three-instance fleet), compares Prometheus against the CSV flush, and cleans up on exit.
- `scripts/sweep.sh [-seeds N] [-run REGEXP]` — runs simulator scenario tests over `N` seeds (default 200) via `DST_SEEDS`.
- `scripts/fuzz.sh` — runs every fuzz target in the repository for `FUZZ_SECONDS` (default 20) each.
- `scripts/soak.sh` — runs the real-binary tenant-churn soak (`SOAK_MINUTES`, default 30) and the 300 s tier S fleet steady-state soak.
- `make site` — builds the static site and book into `_site/` using `scripts/site.sh`.

## Measured numbers

Headline numbers from the committed 264-run benchmark campaign on one shared 4-vCPU VM (263 valid, 1 invalid for late sends; every timed figure paired with its A/A noise floor). Full method, A/A noise floors, confidence table, and caveats are in [Chapter 14: How much to trust these numbers](book/chapters/14-benchmarks-and-trade-offs.md); raw index in [agent_work/chunks/c14-bench/evidence/EVIDENCE.md](agent_work/chunks/c14-bench/evidence/EVIDENCE.md):

| Headline | Result and condition | Verdict |
| --- | --- | --- |
| **500 clients vs pool of 16 (`b1`)** | Direct: **196** connected, **304** refused, **196** backends (sampler holds 1 of 197 non-reserved slots). Proxy: **500** connected, **0** refused, median **7** backends peak (5..10; derived **31.25** clients/pool; goodput 279/s both, A/A floor 0). | **exact** (counts) · **no difference** (goodput) |
| **Hot-key burst (`b2h`)** | 300 identical 200 ms reads over 100 connections (three waves, not a single 1,000-client burst): off **300**, relaxed **4**, strict median **8** (6..8; 11/12 valid). Single-burst 1,000-client shape stays tier S `1000/2/1` and tier R `1000/1/1`. | **exact** |
| **Zipf reads (`b2z`)** | 558/s open loop (12% of calibrated 4,651/s): reads reaching Postgres off **100.0%**, strict **89.5%**, relaxed **78.1%**. Latency p50 `11.99 / 12.76 / 11.91 ms` (floor `0.21 ms`), p99 `31.1 / 34.1 / 28.6 ms` (floor `1.34 ms`): latency gain **not shown** at this load. | **exact** (read share) · **no difference** (all 4 latency checks) |
| **Noisy neighbour (`b3`)** | Quiet tenant p99 `fifo / full-timeout` **2.815×** (105.9 vs 37.6 ms, floor 5.41 ms), `fifo / full-control-law` **2.899×** (105.9 vs 36.5 ms, floor 3.77 ms; margin 2×); **100%** of refusals to flooder, **300/300** quiet ok every run. | **in our favour** (p99 ratios) · **exact** (shed attribution) |
| **Client TLS (`b4`, `b4s`) & DB TLS** | Client leg ECDSA P-256: steady p50 **−0.03 ms** (floor 0.12 ms), p99 **−3.18 ms** (floor 3.96 ms); closed-loop 100-conn reconnect storm p50 **+54.0 ms** (+32%, margin 50%, floor 0), p99 **+98.6 ms** (+45%, margin 100%, floor 5.77 ms). Database-leg TLS was **not measured**. | **no difference** (client leg) · **not measured** (DB leg) |
| **Sustained 10× overload (`b5`) & fleet** | 5,900/s for 45 s: level gauges flat (1,063 goroutines, 539 FDs); admission queue peak **256/256** (`no difference`); pre-fix engine gauge **257/256** (**against**, fixed in `internal/proxy/lease.go` and verified **32/32** post-fix in tier R). Three-instance benchmark arm was **not measured** (carried from Chapter 13's tier S/R suites). | **no difference** (levels) · **against** (pre-fix gauge) · **not measured** (fleet bench) |

## Limits

These boundaries are deliberate and hold in the finished code:

- **One Postgres 17 server, simple-query protocol only.** Extended query messages (`Parse`, `Bind`, `Describe`, `Execute`, `Close`, `Flush`, `Sync`) and `FunctionCall` are refused with `ERROR 0A000`, discarding following messages until `Sync`. No query batching, read/write splitting across replicas, or multi-database routing.
- **One shared database role, narrow login surface.** Clients authenticate by startup user name with `SCRAM-SHA-256` against static salted verifiers, while pooled backend connections share one database role. `SCRAM-SHA-256-PLUS`, SASLprep normalization of non-ASCII passwords, client certificates, `sslnegotiation=direct`, GSS, `md5`, and cleartext passwords are out of scope.
- **Session isolation relies on `DISCARD ALL`.** Neither the 15-feature courtesy lexer nor the safe-shape recogniser is trusted for tenant isolation. `DISCARD ALL` runs on lease release (or on tenant switch when configured), leaving four documented Postgres residues: the random seed unless `lease.reseed` is on, the existence of custom placeholder names, in-memory state of loaded extensions and procedural languages, and privileged replication-origin sessions.
- **Uncoordinated static fleets.** Dividing budgets once across `N` instances preserves connection caps and creation rates, but weakens coalescing to `N` or `2N` reads per burst, weakens per-tenant fairness under uneven client placement, and multiplies rate-gate bursts and banked retry credit by `N` ([`docs/fleet-guarantees.md`](docs/fleet-guarantees.md)).
- **Single third-party dependency.** `go.mod` requires only `github.com/jackc/pgx/v5`, confined to `pgproto3` message types in the fake database and test client.
- **Unmeasured benchmark arms.** Database-leg TLS and a three-instance benchmark arm were not measured in the benchmark campaign; three-instance guarantees rest on Chapter 13's tier S and tier R suites.

## Where to read more

- **Project site:** https://nickstrad.github.io/mini-gateway/
- **The book:** [book/index.md](book/index.md) — start with the [preface](book/chapters/00-preface.md) and [topic map](book/chapters/00-preface.md#topic-map), or jump to a chapter:
  - [Chapter 1: A world that repeats: the simulator kernel](book/chapters/01-simulator-kernel.md)
  - [Chapter 2: A fake Postgres and hostile clients](book/chapters/02-simulated-world.md)
  - [Chapter 3: Numbers without a framework: snapshots, a collector, exporters](book/chapters/03-observability-spine.md)
  - [Chapter 4: Speaking Postgres: TLS or not, startup, login, fragments](book/chapters/04-wire-sessions.md)
  - [Chapter 5: What the proxy says and what it will not guess: the error contract, a courtesy list, and a safe shape for sharing](book/chapters/05-classifier.md)
  - [Chapter 6: The first working proxy, and lending connections by the transaction](book/chapters/06-walking-skeleton.md)
  - [Chapter 6a: Watching it run: a load tool, a small client, and reports that say what a run proved](book/chapters/06a-operator-tools.md)
  - [Chapter 7: The pool: a hard cap, a creation rate, and connections that go bad](book/chapters/07-pool.md)
  - [Chapter 8: Two CoDels, measured against each other](book/chapters/08-admission-queues.md)
  - [Chapter 9: Fairness that binds only when it must](book/chapters/09-fairness.md)
  - [Chapter 10: Letting the database set the limit](book/chapters/10-adaptive-limit.md)
  - [Chapter 11: One read for a thousand callers](book/chapters/11-coalescer.md)
  - [Chapter 12: Retries, off by default](book/chapters/12-retry-policy.md)
  - [Chapter 13: Three proxies, one database: what multiplies, weakens and survives](book/chapters/13-fleet-and-drain.md)
  - [Chapter 14: How much to trust these numbers](book/chapters/14-benchmarks-and-trade-offs.md)
  - [Chapter 15: Adding an exporter without touching a component](book/chapters/15-otlp-exporter.md)
- **Generated contracts and registry:** [docs/error-contract.md](docs/error-contract.md) · [docs/fault-matrix.md](docs/fault-matrix.md) · [docs/fleet-guarantees.md](docs/fleet-guarantees.md) · [docs/reject-list.md](docs/reject-list.md) · [docs/safe-shape.md](docs/safe-shape.md) · [docs/timeout-budget.md](docs/timeout-budget.md) · [docs/capacity-table.md](docs/capacity-table.md) · [docs/csv-schema.md](docs/csv-schema.md)
- **Extension seams:** [docs/extension-seams.md](docs/extension-seams.md)
- **Architecture diagrams (C4):** [docs/c4/README.md](docs/c4/README.md)
- **Plan, influences, and spec:** [PLAN.md](PLAN.md) · [INFLUENCES.md](INFLUENCES.md) · [docs/influences-summary.md](docs/influences-summary.md) · [docs/project-source.md](docs/project-source.md)
