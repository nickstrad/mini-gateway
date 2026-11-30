# C4 Level 2: Containers: drivers and seams

**Built so far: chunks 0–15. Dashed parts are planned.** In this diagram 17 of 19 elements and 32 of 36 relationships are built. Model: diagram `container-seams` in [model.json](model.json). Source of this page: [gen.py](gen.py).

This diagram shows the verdict on the backend interface: there is no generic backend interface. Instead, there are three seams. The first is the engine's byte transport, which the shell implements over TCP and the engine's test package proxysim implements on the simulator. The second is the wire layer, the only product package allowed to import pgproto3. The third is the work vocabulary, the only thing the cores see. A second protocol would be a sibling of the wire layer producing the same vocabulary. Chunk 6a added the tools that drive the running binary from outside: the client mgctl, the load generator, and the dev stack, whose run targets start a gateway, a Postgres and a Prometheus. Chunk 15 added the Collector and its Prometheus to the dev stack, and the gateway's push to it. Chunk 14 completed the load generator and added the benchmark driver; both are test code and are drawn inside the end-to-end suite.

A solid box or arrow is built; a dashed one is planned. An arrow points to the supplier.

```mermaid
flowchart TB
  DEVELOPER(["Developer or reader"]):::built
  OPERATOR(["Operator"]):::built
  PGPROTO3[["pgproto3 (from pgx/v5)"]]:::built
  PG[("Postgres")]:::built
  PROM[["Prometheus"]]:::built
  OTELCOL[["OpenTelemetry Collector"]]:::built
  subgraph SCOPE["mini-gateway repository"]
    C_SIM["Simulator harness<br/>internal/sim"]:::planned
    C_E2E["End-to-end suite and load generator<br/>test/e2e"]:::built
    C_MGCTL["Operator client (mgctl)<br/>cmd/mgctl"]:::built
    C_DEV["Dev stack and run targets"]:::built
    C_SHELL["Shell and binary<br/>cmd/mini-gateway"]:::built
    C_ENGINE["Engine<br/>internal/proxy"]:::built
    C_PGWIRE["Wire layer<br/>internal/pgwire"]:::planned
    C_WORK["Work vocabulary<br/>internal/work"]:::built
    C_ADM["Admission<br/>internal/admission"]:::built
    C_POOL["Pool<br/>internal/pool"]:::built
    C_COAL["Coalescer<br/>internal/coalesce"]:::built
    C_RETRY["Retry policy<br/>internal/retry"]:::built
    C_CONFIG["Configuration<br/>internal/config"]:::built
  end
  C_SHELL -->|1| C_ENGINE
  C_ENGINE -->|2| C_SIM
  C_ENGINE -->|3| C_PGWIRE
  C_PGWIRE -.->|4| PGPROTO3
  C_PGWIRE -.->|5| C_WORK
  C_ENGINE -->|6| C_WORK
  C_ADM -.->|7| C_WORK
  C_POOL -->|8| C_WORK
  C_COAL -->|9| C_WORK
  C_RETRY -->|10| C_WORK
  C_SIM -->|11| PGPROTO3
  C_E2E -->|12| C_SIM
  C_E2E -->|13| C_ENGINE
  C_E2E -->|14| C_SHELL
  C_E2E -->|15| PG
  DEVELOPER -->|16| C_SIM
  DEVELOPER -->|17| C_E2E
  C_SIM -.->|18| C_WORK
  C_SHELL -->|19| PG
  C_SIM -->|20| PG
  OPERATOR -->|21| C_MGCTL
  C_MGCTL -->|22| C_SHELL
  C_MGCTL -->|23| C_PGWIRE
  C_MGCTL -->|24| C_CONFIG
  C_MGCTL -->|25| C_SIM
  C_E2E -->|26| C_MGCTL
  C_MGCTL -->|27| C_WORK
  DEVELOPER -->|28| C_DEV
  C_DEV -->|29| C_SHELL
  C_DEV -->|30| PG
  C_DEV -->|31| C_E2E
  C_DEV -->|32| C_MGCTL
  C_DEV -->|33| PROM
  C_DEV -->|34| OTELCOL
  C_SHELL -->|35| OTELCOL
  PROM -->|36| OTELCOL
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
| Developer or reader | person | built (chunk 1) | Runs simulator scenarios from a seed, replays a failure from its printed REPLAY line, runs make test / chaos / bench, starts the dev stack and puts load on it (make run-up / load / run-down), starts a Collector and a Prometheus (make obs-up / obs-down), reads a run as a report (make report). |
| Operator | person | built (chunk 6) | Runs proxy instances, writes the config file with its static fleet block, reads health and stats (directly or with mgctl), and stops an instance with SIGTERM or SIGINT: the first signal drains it, a second stops it at once. |
| Simulator harness | container, test code | planned | internal/sim and its sub-packages simnet, simtls, fakepg, workload, world, simtest and simtoy; internal/testclient; internal/randdist; cmd/mgsim; scripts/tier-r.sh. A deterministic single-threaded world: virtual clock, simulated byte streams, a simulated TLS handshake, a fake Postgres, simulated clients, scenarios with a driver interface, faults, replay. Its fake Postgres is checked against a real Postgres 17. Test code; built before any proxy code. **So far:** Built in chunks 1, 2 and 4: every component drawn here — the kernel (internal/sim), simnet, simtest, the toy protocol (simtoy), cmd/mgsim, the fake Postgres, the simulated clients, the test client, the simulated TLS handshake (simtls), the scenario world with its five direct baselines (clients straight at the fake, no proxy) and the fidelity runner, and scripts/tier-r.sh. Since chunk 6 the engine runs on it, through the engine's own test package internal/proxy/proxysim. Not built: no synthetic workload drives the cores (the four cores built so far, the pool, admission, the retry policy and the coalescer, are driven by their own reference-model tests and through the engine). Chunk 13 changed no package here: the three-instance world is the engine's test package proxysim (the simulator fleet on the engine diagram). Chunk 14 added the Zipf weight table to internal/randdist. |
| End-to-end suite and load generator | container, test code | built (chunk 14) | test/e2e; cmd/loadgen with internal/loadgen; test/bench with scripts/bench.sh. Each scenario is written once and runs on the simulator (tier S) and on the real binary against a real Postgres (tier R), with the CSV flush on and SQL assertions over the files. Holds the engine's operation fuzz target and the canaries. The load generator is open-loop at a constant rate: every request has an intended send time that depends only on the rate, the duration and the seed, and it never waits for a reply before the next send. Operations, keys and payloads are drawn from the printed seed. Five open-loop profiles: simple, errors, fan-in (reads over many connections), zipf (reads with Zipf keys) and noisy (a rate and a statement time per tenant). A sixth, storm, is closed-loop: every connection reconnects together once per cycle and sends one statement. Latency is measured from the intended send time. Late and could-not-send requests are counted, and a SHORTFALL line with exit status 3 says when the achieved rate is below the target. A calibration mode steps the rate up until a step is invalid or its p99 passes a bound, and writes the highest rate that held to a file. Its own snapshot, with counts and latency per tenant, goes through a collector and the CSV flush. The benchmark driver (test/bench/benchrun, run by make bench under a machine-wide lock) calibrates, then runs the arms of each benchmark interleaved, with an A/A copy of the baseline arm: a fresh gateway process and a re-seeded Postgres 17 per run, the host's CPU sampled beside it. A second test binary, gwarm, is the gateway's shell and engine with the admission queues and the adaptive limit removed, for the FIFO comparison arm. The driver also runs the soak (scripts/soak.sh). scripts/race-long.sh repeats the tests under the race detector. |
| Operator client (mgctl) | container | built (chunk 6a) | cmd/mgctl and internal/mgctl. A read-only client for a running gateway. Subcommands: health, stats (with -watch), metrics, tenants (the tenant-labelled points of the stats — the admission queues' per-tenant rows, present when obs.detail is on — and the configured tenant users), config show (instance, build, fingerprint and the capacity gauges; with a file, its effective settings and whether its fingerprint matches), config check (a file checked offline with the gateway's own validation), verifier (a tenant's SCRAM verifier from a password, which it never prints), and query (one statement through the proxy as a tenant: the rows, or the SQLSTATE with its error-contract row). Every admin request is a GET, so it changes nothing in a running gateway. Standard-library flag; the logic in internal/mgctl imports neither flag nor net/http. MGCTL_TRANSCRIPT=<file> writes a step log with passwords hidden. |
| Dev stack and run targets | container | built (chunk 6a) | deploy/dev and the Makefile targets run-up, load and run-down. make run-up builds the gateway, mgctl and the load generator, starts a Postgres 17 and a Prometheus with docker-compose (pinned images, every port on 127.0.0.1 only, tmpfs data, names prefixed mg-), starts the gateway on the host with a generated config, waits until Prometheus reports the gateway's /metrics target up, and prints the URLs of three ready-made graphs. make load puts open-loop load on it; make run-down stops the gateway and removes every container, network and volume, keeping the CSV runs for the report. deploy/obs-dev holds the production route: make obs-up starts an OpenTelemetry Collector and a Prometheus that scrapes it (images pinned by digest), and make obs-down removes them. make run-up OTLP=1 starts that pair instead of the dev stack's Prometheus, turns the gateway's push on and waits until Prometheus holds a pushed series. |
| Shell and binary | container | built (chunk 6) | cmd/mini-gateway and internal/shell. The binary (-config, -check, -verifier) and the goroutine shell: the client listener, one reader and one writer goroutine per connection, one bounded mailbox into the engine's goroutine, a bounded write queue per connection, a deadline on every socket operation, TLS on both legs with crypto/tls (it reads exactly the 8 bytes of a client's first packet, upgrades the socket when the engine says so and buffers nothing across the upgrade), TCP keepalive on the database sockets by config, each cancel request sent on a database connection of its own, a short write deadline before every close so no close can wait, the admin listener on its own port, the collector with its JSON, Prometheus and CSV adapters, the OTLP exporter when obs.otlp.endpoint is set (internal/shell/otlphttp: one goroutine that pushes), the process source (internal/shell/procsrc), and signal handling. The first SIGTERM or SIGINT drains: the shell tells the engine, publishes at once and closes the client listener only, so health stays 200 and reads degraded. It exits when the engine reports the drain ended, after the last replies are written, or at the drain bound on its own clock. A second signal stops at once. At the stop the final snapshot is flushed to CSV first, then pushed once, for at most 2 seconds. Makes no decisions: it posts events to the engine and performs the actions the engine returns. |
| Engine | container | built (chunk 13) | internal/proxy. One single-threaded, sans-I/O state machine per instance: events in, actions out. Holds the client and database connection tables, the request pipeline with its stage seams and the drain sequence. The simulator and the shell drive this same code; its test package proxysim is the simulator's driver. |
| Wire layer | container | planned | internal/pgwire. Everything that knows Postgres: framing, both session state machines, the query-cycle tracker, the SQL lexer, the statement classifier with its courtesy reject list, the safe-shape recogniser that decides sharing, the error contract, the wire snapshot. The only product package allowed to import pgproto3. Its test packages pgwiretest, wireworld and clsworld run this code in the simulator. **So far:** Built in chunks 4 and 5 (internal/pgwire): every component drawn here except the codec boundary. Chunk 4: the framer, the hand-written message coding, both session machines, the SCRAM-SHA-256 functions, the two trackers, the startup FATAL replies, the wire snapshot, and the test packages pgwiretest and wireworld. Chunk 5: the SQL lexer, the reject list, the statement classifier, the safe-shape recogniser, the error table with its reply builders, and the test package clsworld. Chunk 6: the engine drives this code, and the client session machine takes every FATAL from the error table (three startup rows added). Not built: the codec boundary (no file in the package imports pgproto3; the reply builders code their messages by hand). Nothing produces outcomes yet. |
| Work vocabulary | container | built (chunk 5) | internal/work. Small plain types the cores are written against: tenant, unit of work with its class, reject reason and sharing flags, share key and its scope, outcome, refusal. Carries no Postgres type and imports only the standard library. This is the extension seam for a second protocol. |
| Admission | container | built (chunk 10) | internal/admission. Rate gate, per-tenant queues with two selectable queue rules, adaptive LIFO, a load gauge, a fair dispatcher (a share of the limit per tenant by weight, a tenant below its share served first, round robin), adaptive concurrency limit. |
| Pool | container | built (chunk 7) | internal/pool. Hard-capped database connections opened on demand, a creation limiter, leases with two release policies, a check before reuse, the one breaker, the dirty-connection table, cancels. A deterministic core with no Postgres types and no I/O: every call takes the time and returns actions (dial, check, cancel, roll back, reset, close, refuse the queued requests), and it owns every pool deadline. While the instance drains it closes idle connections and opens none once nothing waits. Its tests check it against a reference model and with the fuzz target FuzzPoolOps. |
| Coalescer | container | built (chunk 11) | internal/coalesce. Identical statements share one database read: in auto mode those the wire layer marks shareable (they fit the safe shape and arrive outside a transaction), so never a write; in hinted mode those carrying the client's mark, whatever the statement. It never reads SQL. Strict joins by default: no request gets a read that was already running when it arrived; relaxed joins are selectable. A deterministic core with no Postgres types and no I/O: every call takes the time, and what the engine must do next comes back as notices. It holds no reply bytes; the engine does. Its tests check it against a reference model and with the fuzz target FuzzCoalesceOps. |
| Retry policy | container | built (chunk 12) | internal/retry. A policy interface with two policies. Off is the default. PreForwardOnce grants a request at most one retry, only when nothing of it reached the database, outside a transaction, within an integer token budget: a tenth of a token per first attempt, one token per retry, a cap and a starting floor. A deterministic core with no Postgres types and no I/O: every call takes the time. Its tests check it against a reference model and with the fuzz target FuzzRetryOps. The test-only retry-everything policy is in its test package retrytest, which the binary does not link. |
| Configuration | container | built (chunk 13) | internal/config. The config file (JSON), the client_tls and backend_tls blocks, the obs block (publish interval, detail, the CSV directory, and the OTLP endpoint with its push interval: plain http only, 10 seconds unless set, never below the publish interval), the queue block (the rule and its times, the capacities, adaptive LIFO), the pool keys (connect cap, idle timeout, lifetime, jitter, the check, the cancel cap), the lease keys (reset: always or on-switch; reseed), the breaker keys, the backend keys (TCP keepalive, server keepalive, the path's idle limit), the fairness block (a default weight and a weight per tenant), the limit block (the adaptive limit's floor, latency threshold, maximum step and minimum interval), the rate_gate block (a rate per second for the fleet, a burst, a cap on tenant states), the retry block (the policy, the budget's cap and its floor), the coalesce block (mode, key scope, join mode, the caps on flights, waiters and reply bytes, the do-not-share time and size, hot keys), the static fleet block (the instance count N, at most 4,096, the connection budget, the creation rate and the database's connection limit), the division by N at load, rounded down, of the connection budget, the creation rate, the retry floor and the gate rate, load-time validation that fails closed and names the key, warnings, and the config fingerprint. Refused at load: a share below 1; a connection budget that with the reserve of 3 does not fit the database's limit; a queue, idle-in-transaction, client-write, clean-up or reset wait that does not end inside the drain bound (timeouts.statement plus one second). Warned: every remainder of a division, budget left unused, and cancel connections that do not fit beside the reserve. The fleet block is read once, at load; the engine and the shell never see it. |
| pgproto3 (from pgx/v5) | softwareSystem, external | built (chunk 2) | Go package github.com/jackc/pgx/v5/pgproto3: Postgres wire message structs with Encode and Decode. The one external dependency, used for message encoding only. |
| Postgres | softwareSystem, external | built (chunk 6) | One ordinary Postgres server. Sees at most the fleet's connection budget, all logged in as one role. |
| Prometheus | softwareSystem, external | built (chunk 15) | End of the production path. Scrapes the Collector every second in the dev setup and keeps its instance label; sees low-cardinality labels and the bounded tenant label only. Fleet totals are sums over the instance label, or maxima for a high-water mark. It can scrape an instance's /metrics directly instead, as the dev stack's Prometheus does; one Prometheus should use one route. |
| OpenTelemetry Collector | softwareSystem, external | built (chunk 15) | Receives the proxy's OTLP/HTTP push on port 4318, batches it and exposes the metrics on a Prometheus endpoint, port 8889. It adds no suffix to a name and turns the resource attributes into labels, so the instance id arrives as the instance label. It adds a sum series of value 0 to every histogram. Dev setup: docker-compose in deploy/obs-dev, image pinned by digest (make obs-up). |

## Relationships

| # | From | To | Status | What | How |
| --- | --- | --- | --- | --- | --- |
| 1 | Shell and binary | Engine | built | Posts events (bytes arrived, bytes written, connection opened or closed, TLS result, clock) and performs the returned actions | Go, one bounded mailbox |
| 2 | Engine | Simulator harness | built | The engine's test package proxysim runs the same engine on the simulator's event loop, over simulated byte streams | Go, transport seam, test code |
| 3 | Engine | Wire layer | built | Runs the session machines and trackers over the bytes; turns each Query into a work unit; builds the replies the proxy makes itself | Go, in-process |
| 4 | Wire layer | pgproto3 (from pgx/v5) | planned | The codec boundary: message structs encoded and decoded here and nowhere else in product code | Go import |
| 5 | Wire layer | Work vocabulary | planned | Produces work units and outcomes | Go types |
| 6 | Engine | Work vocabulary | built | Stage seams are written against these types; work units pass between stages | Go types |
| 7 | Admission | Work vocabulary | planned | Written against these types only | Go types |
| 8 | Pool | Work vocabulary | built | Written against these types only: so far it uses the tenant id | Go types |
| 9 | Coalescer | Work vocabulary | built | Written against these types only: it reads a work unit's sharing flags, share key and tenant | Go types |
| 10 | Retry policy | Work vocabulary | built | Written against these types only: so far it uses the three-valued reached-the-database fact | Go types |
| 11 | Simulator harness | pgproto3 (from pgx/v5) | built | The fake Postgres and the test client encode and decode real wire messages, in one file each | Go import, test code |
| 12 | End-to-end suite and load generator | Simulator harness | built | Tier S: runs each scenario on the simulator | Go test |
| 13 | End-to-end suite and load generator | Engine | built | Tier S: puts the engine between simulated clients and the fake Postgres with proxysim; the three-instance scenarios run three engines on one simulator; the operation fuzz target and the canaries set the engine's test-only switches | Go test |
| 14 | End-to-end suite and load generator | Shell and binary | built | Tier R: runs the real binary and drives it with test clients; the fleet tests run three processes of it. The load generator logs in as its tenants and sends its load. The benchmark driver starts a new process of it for every run | Process, Postgres wire protocol |
| 15 | End-to-end suite and load generator | Postgres | built | Tier R: starts a real Postgres 17 container and checks its state. The benchmark driver starts its own, re-seeds it before every run and samples its backends and statement counts | Docker, Postgres wire protocol |
| 16 | Developer or reader | Simulator harness | built | Runs a scenario from a seed; replays a failure | cmd/mgsim, go test |
| 17 | Developer or reader | End-to-end suite and load generator | built | make test, make chaos, make bench | make |
| 18 | Simulator harness | Work vocabulary | planned | Synthetic workloads drive the cores directly, with no Postgres code | Go types, test code |
| 19 | Shell and binary | Postgres | built | Opens the pooled connections, with TCP keepalive, and moves their bytes; sends each cancel request on a connection of its own | Postgres wire protocol; TCP, TLS by config |
| 20 | Simulator harness | Postgres | built | Tier R of the simulated world: the fidelity script and three direct baselines run against a real Postgres 17, to show the fake is faithful | scripts/tier-r.sh, Docker, TCP |
| 21 | Operator | Operator client (mgctl) | built | Asks a running gateway how it is; checks a config file; derives a verifier; runs one statement as a tenant | Command line |
| 22 | Operator client (mgctl) | Shell and binary | built | Reads /healthz, /stats and /metrics (GET only); logs in as a tenant and runs one statement | HTTP admin port; Postgres wire protocol, TCP, TLS on request |
| 23 | Operator client (mgctl) | Wire layer | built | Names an error reply by its error-contract row; uses the SCRAM client and the verifier functions | Go import |
| 24 | Operator client (mgctl) | Configuration | built | config check and config show load a file with the gateway's own validation and fingerprint | Go import |
| 25 | Operator client (mgctl) | Simulator harness | built | Its session frames and decodes messages with the test client (internal/testclient) | Go import |
| 26 | End-to-end suite and load generator | Operator client (mgctl) | built | The load generator logs in with mgctl's session and TLS settings and tells a proxy-made reply by its lookup; the benchmark driver's own database connection uses the same session | Go import |
| 27 | Operator client (mgctl) | Work vocabulary | built | Prints whether an error-contract row says the statement reached the database (the three-valued type) | Go types |
| 28 | Developer or reader | Dev stack and run targets | built | make run-up (OTLP=1 for the push route), make load, make run-down; make obs-up, make obs-down | make |
| 29 | Dev stack and run targets | Shell and binary | built | Builds the binary and starts it on the host with a generated config | Process |
| 30 | Dev stack and run targets | Postgres | built | Starts a Postgres 17 container with the gateway's role and the table the load uses | docker-compose |
| 31 | Dev stack and run targets | End-to-end suite and load generator | built | make load runs the load generator against the gateway | Process |
| 32 | Dev stack and run targets | Operator client (mgctl) | built | Derives the tenants' verifiers, checks the generated config and waits for health with it | Process |
| 33 | Dev stack and run targets | Prometheus | built | Starts a Prometheus that scrapes the gateway's /metrics every second, or with OTLP=1 and in make obs-up one that scrapes the Collector; waits until the target is up | docker-compose, HTTP |
| 34 | Dev stack and run targets | OpenTelemetry Collector | built | make obs-up and make run-up OTLP=1 start a Collector; with OTLP=1 the generated config points the gateway's push at it | docker-compose |
| 35 | Shell and binary | OpenTelemetry Collector | built | Pushes a snapshot every obs.otlp.interval when obs.otlp.endpoint is set | OTLP/HTTP JSON |
| 36 | Prometheus | OpenTelemetry Collector | built | Scrapes the Collector's Prometheus endpoint, keeping its instance label | HTTP |
