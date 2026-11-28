# C4 Level 2: Containers: drivers and seams

**Built so far: chunks 0–12. Dashed parts are planned.** In this diagram 12 of 18 elements and 28 of 33 relationships are built. Model: diagram `container-seams` in [model.json](model.json). Source of this page: [gen.py](gen.py).

This diagram shows the verdict on the backend interface: there is no generic backend interface. Instead, there are three seams. The first is the engine's byte transport, which the shell implements over TCP and the engine's test package proxysim implements on the simulator. The second is the wire layer, the only product package allowed to import pgproto3. The third is the work vocabulary, the only thing the cores see. A second protocol would be a sibling of the wire layer producing the same vocabulary. Chunk 6a added the tools that drive the running binary from outside: the client mgctl, the load generator, and the dev stack, whose run targets start a gateway, a Postgres and a Prometheus.

A solid box or arrow is built; a dashed one is planned. An arrow points to the supplier.

```mermaid
flowchart TB
  DEVELOPER(["Developer or reader"]):::built
  OPERATOR(["Operator"]):::built
  PGPROTO3[["pgproto3 (from pgx/v5)"]]:::built
  PG[("Postgres")]:::built
  PROM[["Prometheus"]]:::planned
  subgraph SCOPE["mini-gateway repository"]
    C_SIM["Simulator harness<br/>internal/sim"]:::planned
    C_E2E["End-to-end suite and load generator<br/>test/e2e"]:::planned
    C_MGCTL["Operator client (mgctl)<br/>cmd/mgctl"]:::built
    C_DEV["Dev stack and run targets"]:::built
    C_SHELL["Shell and binary<br/>cmd/mini-gateway"]:::built
    C_ENGINE["Engine<br/>internal/proxy"]:::planned
    C_PGWIRE["Wire layer<br/>internal/pgwire"]:::planned
    C_WORK["Work vocabulary<br/>internal/work"]:::built
    C_ADM["Admission<br/>internal/admission"]:::built
    C_POOL["Pool<br/>internal/pool"]:::built
    C_COAL["Coalescer<br/>internal/coalesce"]:::built
    C_RETRY["Retry policy<br/>internal/retry"]:::built
    C_CONFIG["Configuration<br/>internal/config"]:::planned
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
  DEVELOPER -.->|17| C_E2E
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
  subgraph KEY["Key"]
    KEY_BUILT["Built"]:::built
    KEY_PLANNED["Planned"]:::planned
  end
  classDef built fill:#d9ecd9,stroke:#2e6b34,stroke-width:2px,color:#1c1e21
  classDef planned stroke-width:1px,stroke-dasharray:6 4
  style SCOPE stroke-dasharray:6 4
```

## Elements

| Element | Kind | Status | What it is |
| --- | --- | --- | --- |
| Developer or reader | person | built (chunk 1) | Runs simulator scenarios from a seed, replays a failure from its printed REPLAY line, runs make test / chaos / bench, starts the dev stack and puts load on it (make run-up / load / run-down), reads a run as a report (make report). |
| Operator | person | built (chunk 6) | Runs proxy instances, writes the config file with its static fleet block, reads health and stats (directly or with mgctl), stops an instance with SIGTERM (a plain stop so far; a graceful drain from chunk 13). |
| Simulator harness | container, test code | planned | internal/sim and its sub-packages simnet, simtls, fakepg, workload, world, simtest and simtoy; internal/testclient; internal/randdist; cmd/mgsim; scripts/tier-r.sh. A deterministic single-threaded world: virtual clock, simulated byte streams, a simulated TLS handshake, a fake Postgres, simulated clients, scenarios with a driver interface, faults, replay. Its fake Postgres is checked against a real Postgres 17. Test code; built before any proxy code. **So far:** Built in chunks 1, 2 and 4: every component drawn here — the kernel (internal/sim), simnet, simtest, the toy protocol (simtoy), cmd/mgsim, the fake Postgres, the simulated clients, the test client, the simulated TLS handshake (simtls), the scenario world with its five direct baselines (clients straight at the fake, no proxy) and the fidelity runner, and scripts/tier-r.sh. Since chunk 6 the engine runs on it, through the engine's own test package internal/proxy/proxysim. Not built: no synthetic workload drives the cores (the four cores built so far, the pool, admission, the retry policy and the coalescer, are driven by their own reference-model tests and through the engine). |
| End-to-end suite and load generator | container, test code | planned | test/e2e; cmd/loadgen with internal/loadgen. Each scenario is written once and runs on the simulator (tier S) and on the real binary against a real Postgres (tier R), with the CSV flush on and SQL assertions over the files. Holds the engine's operation fuzz target and the canaries. The load generator is open-loop at a constant rate: every request has an intended send time that depends only on the rate, the duration and the seed, and it never waits for a reply before the next send. Operations, keys and payloads are drawn from the printed seed; two profiles, simple and errors. Latency is measured from the intended send time. Late and could-not-send requests are counted, and a SHORTFALL line with exit status 3 says when the achieved rate is below the target. Its own snapshot goes through a collector and the CSV flush. **So far:** Built in chunk 6 (test/e2e): the scenario harness — a scenario is written once and runs in both tiers; 21 tier S scenarios, 14 tier R tests, the canaries and ablations, the operation fuzz target FuzzEngineOps, and make chaos. Chunk 6a: the load generator (cmd/loadgen, internal/loadgen); the seeded mgctl model test in both tiers; a tier R test of the run targets. Chunk 8: the admission world with the head-to-head scenarios (four arms, three loads), anti-bufferbloat with recovery for both rules, the first burst after idle, two canaries, a tier R overload test. Chunk 7: the pool scenarios (22, among them the hard cap under 1,000 clients, the reconnection storm, the database restart and cancel); a relay that injects the path faults; their canaries and ablations; five tier R pool tests. Chunk 9: the fairness scenarios — a noisy neighbour at 10× capacity beside a quiet tenant, 41 tenants with one flooder, a tenant holding transactions open, their canaries, a tier R noisy-neighbour test. Chunk 12: the retry scenarios — the retry storm and a kill sweep, each with the policy off, on and the test-only retry-everything ablation; the storm with unequal tenant weights; a tier R retry-storm test. Chunk 11: the coalescer scenarios (27, each with a replay and an ablation arm that must fail), among them the hot key with 1,000 identical reads in both join modes, writes never shared, cancel 99 of 100, read-your-own-write and the caps; six tier R coalescer tests. Chunk 10: the limit scenarios — a noisy neighbour at 5,000/s beside a quiet tenant through a 200 ms database stall under both queue rules, with its static-limit ablation; the limit's fall and recovery under a calm load; the stall under the binary's defaults; the rate gate on, off and in front of the coalescer; re-runs of three earlier scenarios with the full stack; two tier R tests, the stall and headline 3 (32 tier R tests in all). Not built: make bench (scripts/bench.sh answers "not built yet"; chunk 14). |
| Operator client (mgctl) | container | built (chunk 6a) | cmd/mgctl and internal/mgctl. A read-only client for a running gateway. Subcommands: health, stats (with -watch), metrics, tenants (the tenant-labelled points of the stats — the admission queues' per-tenant rows, present when obs.detail is on — and the configured tenant users), config show (instance, build, fingerprint and the capacity gauges; with a file, its effective settings and whether its fingerprint matches), config check (a file checked offline with the gateway's own validation), verifier (a tenant's SCRAM verifier from a password, which it never prints), and query (one statement through the proxy as a tenant: the rows, or the SQLSTATE with its error-contract row). Every admin request is a GET, so it changes nothing in a running gateway. Standard-library flag; the logic in internal/mgctl imports neither flag nor net/http. MGCTL_TRANSCRIPT=<file> writes a step log with passwords hidden. |
| Dev stack and run targets | container | built (chunk 6a) | deploy/dev and the Makefile targets run-up, load and run-down. make run-up builds the gateway, mgctl and the load generator, starts a Postgres 17 and a Prometheus with docker-compose (pinned images, every port on 127.0.0.1 only, tmpfs data, names prefixed mg-), starts the gateway on the host with a generated config, waits until Prometheus reports the gateway's /metrics target up, and prints the URLs of three ready-made graphs. make load puts open-loop load on it; make run-down stops the gateway and removes every container, network and volume, keeping the CSV runs for the report. |
| Shell and binary | container | built (chunk 6) | cmd/mini-gateway and internal/shell. The binary (-config, -check, -verifier) and the goroutine shell: the client listener, one reader and one writer goroutine per connection, one bounded mailbox into the engine's goroutine, a bounded write queue per connection, a deadline on every socket operation, TLS on both legs with crypto/tls (it reads exactly the 8 bytes of a client's first packet, upgrades the socket when the engine says so and buffers nothing across the upgrade), TCP keepalive on the database sockets by config, each cancel request sent on a database connection of its own, a short write deadline before every close so no close can wait, the admin listener on its own port, the collector with its JSON, Prometheus and CSV adapters, and signal handling: SIGTERM or SIGINT stops the process (a plain stop so far; the graceful drain is chunk 13). Makes no decisions: it posts events to the engine and performs the actions the engine returns. |
| Engine | container | planned | internal/proxy. One single-threaded, sans-I/O state machine per instance: events in, actions out. Holds the client and database connection tables and the request pipeline with its stage seams. The simulator and the shell drive this same code; its test package proxysim is the simulator's driver. **So far:** Built in chunk 6 (internal/proxy, internal/proxy/proxysim): every component drawn here except one part — the drain sequence (chunk 13). Chunk 7 put the pool core behind the pool, breaker and release seams (corepool.go) and chunk 8 the admission queues behind the queue seam (admission.go). Chunk 9 installed the fair dispatcher on those queues and reports every lease start and end to it (fairness.go). Chunk 12 put the retry policy behind the retry seam (retry.go); a granted retry re-enters at the queue stage. Chunk 11 put the flight table behind the coalescer seam (coalesce.go): the coalesce stage, the stored reply written to every waiter, and the join with chunks 9 and 12 (a flight is charged to the tenant its owner was queued under; a flight lost with nothing reached is retried once for the whole flight; a held flight promoted while the breaker is open is refused). Chunk 10 put the rate gate's core behind the rate gate seam and reports every forwarded statement, with its one outcome, to the adaptive limit (limit.go), and joined them with chunks 11 and 12 (a shared read is one statement and one latency sample; a retried refused write is a lost connection and then a second statement; a retry or a flight's owner held back by a lowered limit asks for no connection; a retry is not gated twice). |
| Wire layer | container | planned | internal/pgwire. Everything that knows Postgres: framing, both session state machines, the query-cycle tracker, the SQL lexer, the statement classifier with its courtesy reject list, the safe-shape recogniser that decides sharing, the error contract, the wire snapshot. The only product package allowed to import pgproto3. Its test packages pgwiretest, wireworld and clsworld run this code in the simulator. **So far:** Built in chunks 4 and 5 (internal/pgwire): every component drawn here except the codec boundary. Chunk 4: the framer, the hand-written message coding, both session machines, the SCRAM-SHA-256 functions, the two trackers, the startup FATAL replies, the wire snapshot, and the test packages pgwiretest and wireworld. Chunk 5: the SQL lexer, the reject list, the statement classifier, the safe-shape recogniser, the error table with its reply builders, and the test package clsworld. Chunk 6: the engine drives this code, and the client session machine takes every FATAL from the error table (three startup rows added). Not built: the codec boundary (no file in the package imports pgproto3; the reply builders code their messages by hand). Nothing produces outcomes yet. |
| Work vocabulary | container | built (chunk 5) | internal/work. Small plain types the cores are written against: tenant, unit of work with its class, reject reason and sharing flags, share key and its scope, outcome, refusal. Carries no Postgres type and imports only the standard library. This is the extension seam for a second protocol. |
| Admission | container | built (chunk 10) | internal/admission. Rate gate, per-tenant queues with two selectable queue rules, adaptive LIFO, a load gauge, a fair dispatcher (a share of the limit per tenant by weight, a tenant below its share served first, round robin), adaptive concurrency limit. |
| Pool | container | built (chunk 7) | internal/pool. Hard-capped database connections opened on demand, a creation limiter, leases with two release policies, a check before reuse, the one breaker, the dirty-connection table, cancels. A deterministic core with no Postgres types and no I/O: every call takes the time and returns actions (dial, check, cancel, roll back, reset, close, refuse the queued requests), and it owns every pool deadline. Its tests check it against a reference model and with the fuzz target FuzzPoolOps. |
| Coalescer | container | built (chunk 11) | internal/coalesce. Identical statements share one database read: in auto mode those the wire layer marks shareable (they fit the safe shape and arrive outside a transaction), so never a write; in hinted mode those carrying the client's mark, whatever the statement. It never reads SQL. Strict joins by default: no request gets a read that was already running when it arrived; relaxed joins are selectable. A deterministic core with no Postgres types and no I/O: every call takes the time, and what the engine must do next comes back as notices. It holds no reply bytes; the engine does. Its tests check it against a reference model and with the fuzz target FuzzCoalesceOps. |
| Retry policy | container | built (chunk 12) | internal/retry. A policy interface with two policies. Off is the default. PreForwardOnce grants a request at most one retry, only when nothing of it reached the database, outside a transaction, within an integer token budget: a tenth of a token per first attempt, one token per retry, a cap and a starting floor. A deterministic core with no Postgres types and no I/O: every call takes the time. Its tests check it against a reference model and with the fuzz target FuzzRetryOps. The test-only retry-everything policy is in its test package retrytest, which the binary does not link. |
| Configuration | container | planned | internal/config. The config file (JSON), the client_tls and backend_tls blocks, the queue block (the rule and its times, the capacities, adaptive LIFO), the pool keys (connect cap, idle timeout, lifetime, jitter, the check, the cancel cap), the lease keys (reset: always or on-switch; reseed), the breaker keys, the backend keys (TCP keepalive, server keepalive, the path's idle limit), the fairness block (a default weight and a weight per tenant), the limit block (the adaptive limit's floor, latency threshold, maximum step and minimum interval), the rate_gate block (a rate per second for the fleet, a burst, a cap on tenant states), the retry block (the policy, the budget's cap and its floor), the coalesce block (mode, key scope, join mode, the caps on flights, waiters and reply bytes, the do-not-share time and size, hot keys), the static fleet block (instance count N; fleet budgets divided by N), load-time validation that fails closed and names the key, warnings for risky settings, and the config fingerprint. **So far:** Built in chunk 6 (internal/config): the JSON config file with its defaults, validation that fails closed and names the key (the timeout nesting too), the client_tls and backend_tls blocks, the config fingerprint, and the fleet block parsed and checked (pool.connections must fit fleet.backend_connections / fleet.instances, and the fleet total must fit the database's limit with a reserve). Chunk 7 (pool.go): the pool, lease, breaker, backend and timeout keys; an omitted pool.connections and the creation rate are the fleet's figures divided by the instance count, rounded down and never zero (a total below the instance count is refused, a remainder is a warning). Chunk 8 (queue.go): the queue keys rule (timeout or control-law only), target, interval, tenant_capacity, max_tenants, lifo and lifo_hold. Chunk 9 (fairness.go): default_weight and weights, 1 to 1,000, at most 4,096 entries, a tenant named twice refused. Chunk 12 (retry.go): policy (off or pre-forward-once; default off), bucket_cap (per instance, default 100) and floor (for the fleet, default 10, divided by fleet.instances; with the policy on, below one token per instance or above the cap is refused). Chunk 11 (coalesce.go): mode (auto, off or hinted), key_scope (all-tenants or tenant) and join (strict or relaxed), each defaulting to its first value, the five caps and hot_keys; all-tenants with lease.reset on-switch is refused while coalescing is on. Chunk 10 (limit.go): the limit keys floor (default 2, or pool.connections if less), threshold (default 100 ms, or half of timeouts.statement if less; below timeouts.statement), max_step (default 8) and min_interval (default 100 ms), with no key that turns the adaptive limit off; the rate_gate keys rate_per_s (for the fleet, divided by fleet.instances, rounded down; unset means no gate; less than 1 per instance is refused, a remainder is a warning), burst (default 1, not divided) and max_tenants (default 4,096). Not built: the full fleet block (chunk 13). |
| pgproto3 (from pgx/v5) | softwareSystem, external | built (chunk 2) | Go package github.com/jackc/pgx/v5/pgproto3: Postgres wire message structs with Encode and Decode. The one external dependency, used for message encoding only. |
| Postgres | softwareSystem, external | built (chunk 6) | One ordinary Postgres server. Sees at most the fleet's connection budget, all logged in as one role. |
| Prometheus | softwareSystem, external | planned | End of the production path. Scrapes the Collector; sees low-cardinality labels and the bounded tenant label only. Fleet totals are sums over the instance label. It can scrape an instance's /metrics directly instead, as the dev stack's Prometheus does. **So far:** Built in chunk 6a (deploy/dev): the dev stack starts a Prometheus v3.9.1 that scrapes the gateway's /metrics directly, every second. Not built: the production path through the Collector (chunk 15). |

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
| 13 | End-to-end suite and load generator | Engine | built | Tier S: puts the engine between simulated clients and the fake Postgres with proxysim; the operation fuzz target and the canaries set the engine's test-only switches | Go test |
| 14 | End-to-end suite and load generator | Shell and binary | built | Tier R: runs the real binary and drives it with test clients. The load generator logs in as its tenants and sends open-loop load | Process, Postgres wire protocol |
| 15 | End-to-end suite and load generator | Postgres | built | Tier R: starts a real Postgres 17 container and checks its state | Docker, Postgres wire protocol |
| 16 | Developer or reader | Simulator harness | built | Runs a scenario from a seed; replays a failure | cmd/mgsim, go test |
| 17 | Developer or reader | End-to-end suite and load generator | planned | make test, make chaos, make bench | make |
| 18 | Simulator harness | Work vocabulary | planned | Synthetic workloads drive the cores directly, with no Postgres code | Go types, test code |
| 19 | Shell and binary | Postgres | built | Opens the pooled connections, with TCP keepalive, and moves their bytes; sends each cancel request on a connection of its own | Postgres wire protocol; TCP, TLS by config |
| 20 | Simulator harness | Postgres | built | Tier R of the simulated world: the fidelity script and three direct baselines run against a real Postgres 17, to show the fake is faithful | scripts/tier-r.sh, Docker, TCP |
| 21 | Operator | Operator client (mgctl) | built | Asks a running gateway how it is; checks a config file; derives a verifier; runs one statement as a tenant | Command line |
| 22 | Operator client (mgctl) | Shell and binary | built | Reads /healthz, /stats and /metrics (GET only); logs in as a tenant and runs one statement | HTTP admin port; Postgres wire protocol, TCP, TLS on request |
| 23 | Operator client (mgctl) | Wire layer | built | Names an error reply by its error-contract row; uses the SCRAM client and the verifier functions | Go import |
| 24 | Operator client (mgctl) | Configuration | built | config check and config show load a file with the gateway's own validation and fingerprint | Go import |
| 25 | Operator client (mgctl) | Simulator harness | built | Its session frames and decodes messages with the test client (internal/testclient) | Go import |
| 26 | End-to-end suite and load generator | Operator client (mgctl) | built | The load generator logs in with mgctl's session and TLS settings and tells a proxy-made reply by its lookup | Go import |
| 27 | Operator client (mgctl) | Work vocabulary | built | Prints whether an error-contract row says the statement reached the database (the three-valued type) | Go types |
| 28 | Developer or reader | Dev stack and run targets | built | make run-up, make load, make run-down | make |
| 29 | Dev stack and run targets | Shell and binary | built | Builds the binary and starts it on the host with a generated config | Process |
| 30 | Dev stack and run targets | Postgres | built | Starts a Postgres 17 container with the gateway's role and the table the load uses | docker-compose |
| 31 | Dev stack and run targets | End-to-end suite and load generator | built | make load runs the load generator against the gateway | Process |
| 32 | Dev stack and run targets | Operator client (mgctl) | built | Derives the tenants' verifiers, checks the generated config and waits for health with it | Process |
| 33 | Dev stack and run targets | Prometheus | built | Starts a Prometheus that scrapes the gateway's /metrics every second; waits until the target is up | docker-compose, HTTP |
