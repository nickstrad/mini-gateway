# mini-gateway

`mini-gateway` is a Go proxy that sits in front of one ordinary Postgres 17 server and speaks the Postgres wire protocol (the message format Postgres clients already use), so applications connect to it as if it were Postgres. It holds a bounded pool of database connections lent one transaction at a time (**transaction pooling**), terminates client **TLS** (Transport Layer Security, encrypted connections), and lets identical in-flight read-only statements share one database round trip (**coalescing**). Under overload, it applies per-tenant admission control: bounded queues, two selectable **CoDel** (Controlled Delay) shedding modes with newest-first service (**adaptive LIFO**, last-in first-out), weighted per-tenant fairness, an integer **AIMD** (additive-increase, multiplicative-decrease) concurrency limit, and an optional **GCRA** (Generic Cell Rate Algorithm, equivalent to a leaky bucket) rate gate.

Before any proxy code existed, the first two chapters built a **deterministic simulator**: a single-threaded event loop driven by one 64-bit seed with a virtual clock, simulated byte-stream connections, and a fake Postgres 17 server. Every proxy core is written **sans-I/O** (taking explicit timestamps and events, returning actions, and touching no sockets or wall clocks), proved in the simulator, and then checked against live Postgres 17 containers.

**Status:** Complete. All sixteen plan chunks after the foundation are built and verified, and the book—a preface with a topic map plus sixteen chapters (Chapters 1 through 15 and Chapter 6a)—is complete.

## Where to start

| Read | What it covers |
| --- | --- |
| [Preface](../book/chapters/00-preface.md) | What `mini-gateway` does and refuses to do, the simulator-first sans-I/O method, reading order, and local tool requirements |
| [Topic map](../book/chapters/00-preface.md#topic-map) | Subsystem index pairing each mechanism with its chapters and reference pages under `docs/` |
| [The book](../book/index.md) | Table of contents for all sixteen chapters in order: simulator and observability (1–3), wire protocol and classifier (4–5), working proxy and operator tools (6, 6a), pool and overload controls (7–10), coalescer and retries (11–12), static fleets (13), benchmarks (14), and **OTLP** (OpenTelemetry Protocol) push export (15) |
| [Reference pages](#reference-pages) | Eight code-generated contract and registry tables plus the extension-seam guide |
| [C4 diagrams](c4/README.md) | Twelve architecture views: system context, two container views, three-instance fleet deployment, and eight component views |
| [The plan](../PLAN.md) | Sixteen-chunk design specification, verification requirements, and decision record ([section 18](../PLAN.md#18-nicks-rulings-the-decision-record)) |
| [Influences summary](influences-summary.md) | What Phase 0 research found and how design choices resolved the conflicts |
| [Full influences list](../INFLUENCES.md) | The 100 Phase 0 influences and 18 conflicts recorded before design steering |

## Reference pages

The eight tables below are generated from the code and checked against the repository by `scripts/gen-docs.sh --check`:

- [Error contract](error-contract.md) — all 24 proxy error rows, Postgres SQLSTATE error codes, retry-safety flags, and fault classes
- [Fault matrix](fault-matrix.md) — fault × path behaviour and retry decisions across every stage
- [Reject list](reject-list.md) — the 15 visible session-level SQL features rejected early by the courtesy lexer, plus extended-protocol refusal
- [Safe shape](safe-shape.md) — byte-level criteria for read-only statements eligible for automatic coalescing
- [Timeout budget](timeout-budget.md) — every bounded wait, timer, and drain-nesting constraint
- [Capacity table](capacity-table.md) — every bounded queue, buffer, pool cap, and memory guard
- [Fleet guarantees](fleet-guarantees.md) — what holds, weakens, or multiplies across a static `N`-instance fleet without runtime coordination
- [CSV schema](csv-schema.md) — flushed metric and histogram CSV schema and full metric registry

Hand-maintained architecture references:

- [Extension seams](extension-seams.md) — fixed interfaces between the engine, transport, wire protocol, and protection stages
- [Project spec](project-source.md) — original project specification

## Two settled architecture verdicts

**Can the object-store simulator be the starting point?** ([plan, section 5](../PLAN.md#5-steering-answer-8-can-the-object-store-simulator-be-the-starting-point)) No, not as a whole. That simulator models a cluster exchanging whole messages and has no byte-stream connections, which sit at the centre of a proxy's simulated world; about 8% of its code would survive unchanged. Instead, `mini-gateway` builds its own seeded event-loop kernel (`internal/sim`, [Chapter 1](../book/chapters/01-simulator-kernel.md)), adapts the pieces that fit cleanly (named random streams, seed and replay plumbing, the event heap, and the determinism lint), and keeps its conventions. Sharing one kernel across both projects is outside v1.

**Does a generic backend interface stay honest for Postgres?** ([plan, section 4](../PLAN.md#4-steering-answer-1-does-a-generic-backend-interface-stay-honest-for-postgres)) No. A probe against a real Postgres 17 server showed four reasons why: the reply, not the request, decides when a connection is free; replies are unbounded streams; errors carry transaction state; and a failure after forwarding produces no reply at all. The design is Postgres-first, with three seams tested inside v1: a protocol-free transport under the engine, one package holding everything Postgres (`internal/pgwire`), and a small work vocabulary (`internal/work`) that is all the pool, queues, and coalescer see.

## Key design decisions

Core scope boundaries settled in the design record ([section 18 of the plan](../PLAN.md#18-nicks-rulings-the-decision-record)):

| Area | Decision |
| --- | --- |
| Shared reads | `strict` ("never older than the request") is the default; `relaxed` ("join the read already running") is selectable. Both are implemented and measured ([Chapter 11](../book/chapters/11-coalescer.md), [Chapter 14](../book/chapters/14-benchmarks-and-trade-offs.md)). |
| Query batching | Excluded from v1; the completed build covers sixteen chunks after the foundation. |
| Tenant identity | Clients identify their tenant by startup user name, verified by the proxy over one shared database role. Per-tenant database roles are outside v1. |
| Client TLS and login | Client TLS termination is included, and the database connection can use TLS. Authentication uses **SCRAM-SHA-256** (Postgres's challenge-response password login) against static salted verifiers ([cost assessment](knowledge/tls-cost-assessment.md), [plan, section 3.1](../PLAN.md#31-ruling-5-client-facing-tls-verdict-and-evidence)). |
| Silent connection death | Pool health handling addresses silent firewall and failover drops (from *Release It!*) with bidirectional TCP keepalives, jittered idle timeouts, off-path empty-query checks, and `suspect` propagation ([Chapter 7](../book/chapters/07-pool.md), [pool study notes](knowledge/release-it-pooled-connections.md)). |

## Evidence and background

- [Benchmarks and trade-offs (Chapter 14)](../book/chapters/14-benchmarks-and-trade-offs.md) and the [committed 264-run evidence index](../agent_work/chunks/c14-bench/evidence/EVIDENCE.md) (one shared 4-vCPU VM; 263 valid runs, 1 invalid for late sends)
- [Probe against Postgres 17 and its output](../agent_work/phase1/probes/pgwire/output-2026-11-24.txt)
- [TLS cost probe and its output](../agent_work/phase1/probes/pgtls/output-2026-11-24.txt), and [the assessment](knowledge/tls-cost-assessment.md)
- [Evaluation of the object-store simulator](../agent_work/phase1/research/q8-object-store-simulator-evaluation.md)
- [*Release It!* notes mined for the plan](../agent_work/phase1/research/release-it-mining.md)
- [The spec](project-source.md) and the [full influences list](../INFLUENCES.md)
