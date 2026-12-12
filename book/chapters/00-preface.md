# Preface and topic map

`mini-gateway` is a Go proxy that sits in front of one ordinary Postgres server and speaks the Postgres wire protocol, so applications connect to it as if it were Postgres. This book documents the proxy from the ground up in sixteen chapters—Chapters 1 through 15, plus Chapter 6a for the operator tools—showing what each mechanism does, which alternatives were turned down, what the recorded runs measured, and where the limits sit.

It is written for a working programmer who has not seen the project before. You do not need prior familiarity with this repository or with Postgres internals; each wire message, control law, and failure mode is explained when it enters.

## What `mini-gateway` is, and what it is not

**[One database, two connection counts](https://github.com/nickstrad/mini-gateway/blob/main/book/visuals.github.md#00-preface)**

A client can stay connected across many transactions. The pool lends a backend for one transaction at a time.

<!-- draw-visual: ../diagrams/00-preface.mmd -->
```text
┌────────┐   ┌────────────┐   ┌────────────┐   ┌───────────┐
│Client A├──►│mini-gateway├──►│Bounded pool├──►│Postgres 17│
└────────┘   └────────────┘   └────────────┘   └───────────┘
                    ▲
┌────────┐          │
│Client B├──────────┘
└────────┘
```

A Postgres server spawns one operating-system process per client connection and caps how many it will accept (`max_connections`, 200 by default in this project's test container, with 3 slots reserved for superusers). `mini-gateway` bounds both the connections and the work reaching that database. It collapses many client connections into a bounded pool lent one transaction at a time (**transaction pooling**), terminates client **TLS** (Transport Layer Security, encrypted connections), and lets identical in-flight read-only statements share one database round trip (**coalescing**). Under overload, it enforces per-tenant admission controls: bounded queues, two selectable **CoDel** (Controlled Delay) shedding modes with newest-first service (**adaptive LIFO**, last-in first-out), weighted per-tenant fairness, an integer **AIMD** (additive-increase, multiplicative-decrease) concurrency limit, and an optional **GCRA** (Generic Cell Rate Algorithm, equivalent to a leaky bucket) rate gate.

Its boundaries are deliberate and hold across every chapter:

- **One Postgres server, simple-query protocol only.** The proxy sits in front of one ordinary Postgres 17 database. It forwards simple `Query` messages and refuses Postgres's extended query protocol (`Parse`, `Bind`, `Describe`, `Execute`, `Close`, `Flush`, `Sync`) and `FunctionCall` with `ERROR 0A000`, discarding following messages until `Sync`. There is no query batching, no read/write splitting across replicas, and no multi-database routing.
- **One shared database role, tenant-scoped client login.** Clients identify their tenant by startup user name and authenticate to the proxy with **SCRAM-SHA-256** (Postgres's challenge-response password login) against static salted **verifiers** stored in configuration; the proxy logs its pooled backend connections into Postgres under one shared role. `SCRAM-SHA-256-PLUS` channel binding, SASLprep normalization of non-ASCII passwords, client certificates, `sslnegotiation=direct`, GSS, `md5`, and cleartext passwords are out of scope.
- **Session safety by `DISCARD ALL`, not SQL parsing.** A courtesy lexer rejects 15 visible session-level SQL features early with `ERROR 0A000` ([`docs/reject-list.md`](../../docs/reject-list.md)), and a separate byte-level safe-shape recogniser—sharing no code with the lexer—identifies statements eligible for automatic sharing ([`docs/safe-shape.md`](../../docs/safe-shape.md)). Session isolation between tenants never trusts either check: the proxy sends `DISCARD ALL` after every lease (or on tenant switch when configured), leaving four documented Postgres residues—the random seed unless `lease.reseed` is on, the existence of custom placeholder names, in-memory state of loaded extensions and procedural languages, and privileged replication-origin sessions.
- **Static fleets without runtime coordination.** Running `N` instances divides fleet budgets once at configuration load by integer floor division, with no membership protocol, shared state, or front load balancer. Connection caps and creation rates hold across the fleet; per-instance state means coalescing weakens to `N` or `2N` reads per burst, uneven client placement weakens per-tenant fairness, and rate-gate bursts and banked retry credit multiply by `N` ([`docs/fleet-guarantees.md`](../../docs/fleet-guarantees.md)).
- **One third-party dependency.** `go.mod` requires only `github.com/jackc/pgx/v5`, restricted to `pgproto3` message types in the fake database and test client. The proxy wire layer (`internal/pgwire`), every control core, the observability collector, and the **OTLP/HTTP** (OpenTelemetry Protocol over HTTP) push exporter use only the Go standard library.

## The method behind the chapters

Networked proxies fail in ways that ordinary socket tests rarely reproduce: a query split across two TCP packets, a database that stalls while a write buffer fills, or a timeout that fires at the same microsecond as a late reply.

Because of that, the simulator comes first. Before any proxy code exists, [Chapter 1](01-simulator-kernel.md) and [Chapter 2](02-simulated-world.md) build a **deterministic simulator** (**tier S**): a single-threaded event loop driven by one 64-bit seed, with a virtual clock, named random streams, simulated byte-stream TCP connections (`simnet`), and simulated TLS handshakes (`simtls`). On that stage sit a wire-level fake Postgres 17 server (`fakepg`) and **open-loop** simulated clients (clients that schedule arrivals at fixed times instead of slowing down when the server stalls). With the same seed and binary, every byte split, timer, and fault repeats bit for bit.

Every proxy core—wire sessions, statement classifier, engine, pool, admission queues, fairness dispatcher, adaptive limit, rate gate, coalescer, retry policy, and metrics collector—is written **sans-I/O**: it takes explicit timestamps and events, returns actions, and touches no sockets, goroutines, wall clocks, or floating-point arithmetic. The same engine runs inside the simulator over `simnet` and inside the real binary over TCP and `crypto/tls`. Every mechanism is proved under repeatable faults in tier S, checked through flushed CSV snapshots in DuckDB SQL, and then verified against live Postgres 17 containers (**tier R**).

Numbers in this book come from recorded runs: simulator CSV assertions, live Postgres 17 suites, and the committed 264-run benchmark campaign on one shared 4-vCPU virtual machine ([Chapter 14](14-benchmarks-and-trade-offs.md)). Exact counts come first; timed latency ratios sit beside the machine's measured **A/A noise floor** (the spread between identical arms on the same host), and arms that showed no difference or were not measured are labelled plainly.

## How to read this book

Read straight through from [Chapter 1](01-simulator-kernel.md) to [Chapter 15](15-otlp-exporter.md), with [Chapter 6a](06a-operator-tools.md) between 6 and 7, to see the system assemble in order. Chapters 1–3 build the simulator and observability spine, Chapters 4–5 add the Postgres wire protocol and statement boundary, and Chapters 6–6a deliver the first working proxy and its operator tools. Chapters 7–12 then install the protection layers behind fixed engine seams, followed by static fleets and graceful drain (13), benchmark methodology and trade-offs (14), and the OTLP/HTTP push exporter (15).

Several groups also stand well on their own if you came for one mechanism:

- **Deterministic simulation and fault testing:** [Chapters 1](01-simulator-kernel.md) and [2](02-simulated-world.md).
- **Snapshot-based observability without a telemetry SDK:** [Chapters 3](03-observability-spine.md) and [15](15-otlp-exporter.md).
- **Postgres wire framing, TLS upgrade guards, SCRAM-SHA-256, and why SQL parsing left the trust base:** [Chapters 4](04-wire-sessions.md) and [5](05-classifier.md).
- **Open-loop load generation, operator tooling, and benchmark trust:** [Chapters 6a](06a-operator-tools.md) and [14](14-benchmarks-and-trade-offs.md).
- **Connection pooling, silent connection death, and circuit breaking:** [Chapter 7](07-pool.md).
- **Overload protection (CoDel, adaptive LIFO, weighted fairness, integer AIMD, GCRA rate gate):** [Chapters 8](08-admission-queues.md), [9](09-fairness.md), and [10](10-adaptive-limit.md).
- **Request coalescing, budgeted pre-forward retries, and static fleets:** [Chapters 11](11-coalescer.md), [12](12-retry-policy.md), and [13](13-fleet-and-drain.md).

### What to have installed to run the commands

Requirements are taken directly from [`README.md`](../../README.md):

- **Go 1.26** — sufficient to run `make test`, `go test -count=1 ./...`, the standalone simulator (`go run ./cmd/mgsim list`), and to build `cmd/mini-gateway`, `cmd/loadgen`, and `cmd/mgctl`.
- **DuckDB CLI `1.5.x`** (on `PATH` or in `~/.local/bin`) — needed for `scripts/csv-assert.sh`, `make report`, and the DuckDB-backed Go tests (`internal/obs/simrun` and `test/analysis/bench`).
- **Docker with `postgres:17`** — needed for live Postgres 17 tests (`scripts/tier-r.sh`, `make chaos`), the local dev stack (`make run-up`, `make load`, `make run-down`), the OTLP chain check (`scripts/obs-chain.sh`), and `make bench`.
- **Python 3** — needed to build the static site locally (`make site` / `scripts/site.sh`).

## Topic map

Every topic below links to the chapter(s) that cover it and the reference pages under `docs/` that carry its generated tables or diagrams.

| Topic | Chapters | Reference pages under `docs/` |
| --- | --- | --- |
| Testing and deterministic simulation (event loop, `simnet`, `fakepg`, shrinking, direct baselines) | [1. Simulator kernel](01-simulator-kernel.md), [2. Simulated world](02-simulated-world.md) | [Simulator C4 component](../../docs/c4/11-component-simulator.md) |
| Architecture, sans-I/O engine, stage seams, and transaction leases | [6. Walking skeleton](06-walking-skeleton.md) | [Extension seams](../../docs/extension-seams.md), [Timeout budget](../../docs/timeout-budget.md), [Capacity table](../../docs/capacity-table.md), [C4 diagrams](../../docs/c4/README.md) |
| Wire protocol, TLS termination, SCRAM-SHA-256 login, and query framing | [4. Wire sessions](04-wire-sessions.md), [6. Walking skeleton](06-walking-skeleton.md) | [Wire layer C4 component](../../docs/c4/06-component-wire-layer.md) |
| Statement classification, courtesy reject list, safe shape, and `DISCARD ALL` reset | [5. Classifier and contracts](05-classifier.md), [6. Walking skeleton](06-walking-skeleton.md), [7. Connection pool](07-pool.md) | [Reject list](../../docs/reject-list.md), [Safe shape](../../docs/safe-shape.md) |
| Connection pooling, creation-rate pacing, silent connection death, and circuit breaker | [7. Connection pool](07-pool.md) | [Capacity table](../../docs/capacity-table.md), [Timeout budget](../../docs/timeout-budget.md), [Pool C4 component](../../docs/c4/08-component-pool.md) |
| Overload: bounded admission queues, two CoDel modes, and adaptive LIFO | [8. Two CoDels](08-admission-queues.md) | [Capacity table](../../docs/capacity-table.md), [Timeout budget](../../docs/timeout-budget.md), [Admission C4 component](../../docs/c4/07-component-admission.md) |
| Overload: weighted per-tenant fairness and held-transaction accounting | [9. Fairness](09-fairness.md) | [Capacity table](../../docs/capacity-table.md), [Admission C4 component](../../docs/c4/07-component-admission.md) |
| Overload: integer AIMD adaptive concurrency limit and GCRA rate gate | [10. Adaptive limit](10-adaptive-limit.md) | [Capacity table](../../docs/capacity-table.md), [Timeout budget](../../docs/timeout-budget.md), [Admission C4 component](../../docs/c4/07-component-admission.md) |
| Sharing identical in-flight reads (`strict` vs `relaxed` coalescing) | [11. Coalescer](11-coalescer.md), [5. Classifier and contracts](05-classifier.md) | [Safe shape](../../docs/safe-shape.md), [Coalescer C4 component](../../docs/c4/09-component-coalescer.md) |
| Retries, pre-forward safety, the 24-row error contract, and fault × path matrix | [12. Retry policy](12-retry-policy.md), [5. Classifier and contracts](05-classifier.md) | [Error contract](../../docs/error-contract.md), [Fault matrix](../../docs/fault-matrix.md), [Retry C4 component](../../docs/c4/10-component-retry.md) |
| Static `N`-instance fleets, budget division, and bounded graceful drain | [13. Fleet and drain](13-fleet-and-drain.md) | [Fleet guarantees](../../docs/fleet-guarantees.md), [Timeout budget](../../docs/timeout-budget.md), [Fleet C4 deployment](../../docs/c4/04-deployment-fleet.md) |
| Observability: snapshots, collector, CSV/DuckDB assertions, Prometheus, and OTLP/HTTP push | [3. Observability spine](03-observability-spine.md), [15. OTLP exporter](15-otlp-exporter.md) | [CSV schema](../../docs/csv-schema.md), [Observability C4 component](../../docs/c4/12-component-observability.md) |
| Operator tools (`loadgen`, `mgctl`), local dev stack, and DuckDB story reports | [6a. Operator tools](06a-operator-tools.md), [15. OTLP exporter](15-otlp-exporter.md) | [Drivers and seams C4 container](../../docs/c4/03-container-drivers-and-seams.md) |
| Benchmarks, A/A noise floors, verdicts, and trust in numbers | [14. Benchmarks and trade-offs](14-benchmarks-and-trade-offs.md) | [Influences summary](../../docs/influences-summary.md), [Project spec](../../docs/project-source.md) |
