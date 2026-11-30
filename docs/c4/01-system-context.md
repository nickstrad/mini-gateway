# C4 Level 1: System context

**Built so far: chunks 0–14. Dashed parts are planned.** In this diagram 5 of 7 elements and 4 of 7 relationships are built. Model: diagram `context` in [model.json](model.json). Source of this page: [gen.py](gen.py).

Clients speak the Postgres wire protocol to mini-gateway as if it were the database. The proxy holds the only connections to Postgres. Metrics leave through exporters; nothing inside the proxy depends on who reads them.

A solid box or arrow is built; a dashed one is planned. An arrow points to the supplier.

```mermaid
flowchart TB
  APP(["Client application"]):::built
  OPERATOR(["Operator"]):::built
  DEVELOPER(["Developer or reader"]):::built
  GW["mini-gateway"]:::planned
  PG[("Postgres")]:::built
  TELEMETRY[["Metrics and log readers"]]:::planned
  PGPROTO3[["pgproto3 (from pgx/v5)"]]:::built
  APP -->|1| GW
  OPERATOR -->|2| GW
  DEVELOPER -.->|3| GW
  GW -->|4| PG
  TELEMETRY -->|5| GW
  GW -.->|6| TELEMETRY
  GW -.->|7| PGPROTO3
  subgraph KEY["Key"]
    KEY_BUILT["Built"]:::built
    KEY_PLANNED["Planned"]:::planned
  end
  classDef built fill:#d9ecd9,stroke:#2e6b34,stroke-width:2px,color:#1c1e21
  classDef planned stroke-width:1px,stroke-dasharray:6 4
```

## Elements

| Element | Kind | Status | What it is |
| --- | --- | --- | --- |
| Client application | person | built (chunk 6) | Any program that speaks the Postgres wire protocol. Its startup user name selects its tenant. |
| Operator | person | built (chunk 6) | Runs proxy instances, writes the config file with its static fleet block, reads health and stats (directly or with mgctl), and stops an instance with SIGTERM or SIGINT: the first signal drains it, a second stops it at once. |
| Developer or reader | person | built (chunk 1) | Runs simulator scenarios from a seed, replays a failure from its printed REPLAY line, runs make test / chaos / bench, starts the dev stack and puts load on it (make run-up / load / run-down), reads a run as a report (make report). |
| mini-gateway | softwareSystem | planned | A proxy that speaks the Postgres wire protocol (simple-query subset) in front of one Postgres: a hard-capped connection pool lent per transaction, per-tenant admission with two CoDel modes, read coalescing, an off-by-default retry policy, snapshot observability. Terminates client TLS; logs clients in with SCRAM-SHA-256. Runs as N independent instances. **So far:** Built in chunk 6: a working proxy, the walking skeleton — cmd/mini-gateway terminates client TLS, logs clients in with SCRAM-SHA-256, lends a database connection per transaction, resets it after every lease, queues waiting requests, and serves health, stats and metrics from snapshots. Chunk 6a: the operator tools — mgctl, the load generator, the dev stack and the story report. Chunk 8: one bounded queue per tenant with the two CoDel modes and adaptive LIFO; a shed request is answered at once with 53M01. Chunk 7: the pool — connections opened on demand under a hard cap and a creation limit, checked before reuse, cleaned up or closed when a lease ends badly, two release policies, client cancels forwarded, one breaker that answers 53M03 while the database is down. Chunk 9: fairness — each active tenant has a share of the database connections by its weight, and a tenant below its share is served first. Chunk 12: the retry policy, off by default — at most one retry, only when nothing reached the database, outside a transaction, within a token budget. Chunk 11: read coalescing, on by default — identical reads that fit the safe shape share one database read. Chunk 10: the adaptive limit on concurrent database work, and a per-tenant rate gate, off unless configured, that refuses with 53M02. Chunk 13: the fleet configuration and the graceful drain — the fleet's budgets are divided by fleet.instances at load; a file whose budget does not fit the database's limit, or whose waits do not end inside the drain bound, is refused; the first SIGTERM or SIGINT drains an instance (new work refused with 53M05, accepted work finished within the statement deadline plus one second, then exit); three instances are measured in docs/fleet-guarantees.md. Chunk 14: the process metrics (goroutines, heap, open file descriptors) with a health rule, and make bench. Not built: the OTLP push. |
| Postgres | softwareSystem, external | built (chunk 6) | One ordinary Postgres server. Sees at most the fleet's connection budget, all logged in as one role. |
| Metrics and log readers | softwareSystem, external | planned | Everything that reads what the adapters produce: a Prometheus fed through an OpenTelemetry Collector or by direct scrape, flushed CSV files read by tests and DuckDB, log readers. They merge across instances; no component knows about them. The observability component view shows them one by one. |
| pgproto3 (from pgx/v5) | softwareSystem, external | built (chunk 2) | Go package github.com/jackc/pgx/v5/pgproto3: Postgres wire message structs with Encode and Decode. The one external dependency, used for message encoding only. |

## Relationships

| # | From | To | Status | What | How |
| --- | --- | --- | --- | --- | --- |
| 1 | Client application | mini-gateway | built | Connects, logs in, sends statements and transactions | Postgres wire protocol v3, simple query; TCP, TLS when the client asks for it |
| 2 | Operator | mini-gateway | built | Configures the instance and the fleet block; reads health and stats; drains an instance with one signal and stops it with a second | Config file, HTTP admin port, SIGTERM or SIGINT |
| 3 | Developer or reader | mini-gateway | planned | Runs simulator scenarios and the test, chaos and benchmark commands | go test, make, cmd/mgsim |
| 4 | mini-gateway | Postgres | built | Lends pooled connections per transaction; at most the configured budget | Postgres wire protocol v3; TCP, TLS by config |
| 5 | Metrics and log readers | mini-gateway | built | Scrapes metrics and stats from every instance and merges them | HTTP: Prometheus text, JSON |
| 6 | mini-gateway | Metrics and log readers | planned | Pushes metrics to a Collector that feeds Prometheus; flushes CSV files; writes log lines | OTLP/HTTP JSON, files |
| 7 | mini-gateway | pgproto3 (from pgx/v5) | planned | Encodes and decodes wire messages | Go import, wire layer only |
