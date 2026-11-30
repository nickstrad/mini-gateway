# C4 Level 3: Components: pool

**Built so far: chunks 0–14. Dashed parts are planned.** In this diagram 12 of 13 elements and 23 of 23 relationships are built. Model: diagram `component-pool` in [model.json](model.json). Source of this page: [gen.py](gen.py).

A request never waits inside the pool: a checkout either lends a connection or is refused, and the request stays in the engine's queue. The pool enforces the cap, controls the creation rate, and lends a connection only when it is idle, clean, and not in doubt. Chunk 7 built all of it as one deterministic state machine, the type Pool; the components drawn here are its parts, not separate types. It does no I/O: the engine performs the actions it returns and reports each result, and one engine timer wakes it at its next deadline. Chunk 13 added the drain switch: a draining pool keeps no idle connection once nothing waits.

A solid box or arrow is built; a dashed one is planned. An arrow points to the supplier.

```mermaid
flowchart TB
  N_ENGINE["Engine"]:::built
  N_WORK["Work vocabulary"]:::built
  N_OBS["Observability"]:::planned
  subgraph SCOPE["Pool"]
    P_ACCT["Connection accounting"]:::built
    P_CREATE["Creation limiter"]:::built
    P_LEASE["Lease table"]:::built
    P_CHECK["Check before reuse"]:::built
    P_BREAKER["Database-down breaker"]:::built
    P_DIRTY["Dirty-connection table"]:::built
    P_REAPER["Idle and lifetime reaper"]:::built
    P_CANCEL["Cancel table"]:::built
    P_SNAP["Pool snapshot"]:::built
    P_DRAIN["Drain switch"]:::built
  end
  N_ENGINE -->|1| P_LEASE
  N_ENGINE -->|2| P_BREAKER
  N_ENGINE -->|3| P_DIRTY
  N_ENGINE -->|4| P_CANCEL
  N_ENGINE -->|5| P_SNAP
  N_ENGINE -->|6| P_CHECK
  N_ENGINE -->|7| P_CREATE
  N_ENGINE -->|8| P_REAPER
  N_ENGINE -->|9| P_DRAIN
  P_LEASE -->|10| P_ACCT
  P_LEASE -->|11| P_CHECK
  P_ACCT -->|12| P_CREATE
  P_CREATE -->|13| P_BREAKER
  P_DIRTY -->|14| P_ACCT
  P_DIRTY -->|15| P_CANCEL
  P_REAPER -->|16| P_ACCT
  P_CHECK -->|17| P_ACCT
  P_BREAKER -->|18| P_CHECK
  P_CANCEL -->|19| P_LEASE
  P_DRAIN -->|20| P_ACCT
  P_DRAIN -->|21| P_CREATE
  P_LEASE -->|22| N_WORK
  P_SNAP -->|23| N_OBS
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
| Connection accounting | component | built (chunk 7) | Every database connection is connecting, idle, checking, lent, cleaning or resetting; a closed one is forgotten in the step that issues its close. Invariant: open + connecting never exceeds the cap, which is pool.connections or, when that is omitted, the fleet budget divided by the instance count (rounded down, never zero). |
| Creation limiter | component | built (chunk 7) | Opens connections only on demand: while more requests wait than connections are idle or being prepared. No prefill. Caps concurrent connects and the rate of new connections (consecutive dials at least 1/rate apart; the rate is the fleet's divided by the instance count), so a storm or a cold start cannot flood the database. The breaker's trial dial and the redials after a mass death pass through it too. |
| Lease table | component | built (chunk 7) | Checkout and release. Lends the most recently used idle connection, and never one in doubt. A checkout that cannot lend is refused, so a request never waits inside the pool. Two release policies: always resets after every lease; on-switch tags the connection with its tenant, prefers a connection last held by the same tenant and lends it as is, and resets one that must switch tenants, at checkout. With the re-seed on, every reset carries a new random seed. The engine decides when a lease ends (the status byte) and holds the idle-in-transaction deadline; the pool is told how the lease ended. |
| Check before reuse | component | built (chunk 7) | An idle connection that is suspect, or idle for the check-after-idle time or longer, is sent an empty query before it is lent, off the request path and under its own short deadline; a failed check closes it and costs no client. The suspect rule: any connection-class failure marks every other connection suspect, and only a passed check clears the mark. At most four checks start per checkout. |
| Database-down breaker | component | built (chunk 7) | The one circuit breaker. Counts consecutive connection-class failures only (a failed dial, bytes on an idle connection, the loss of a connection in use); never SQL errors, a polite close of an idle connection, or a failed check that is not its trial. Open: requests are refused at once, no dial is made, and the queued requests are refused. Half-open after a set time: requests are admitted and wait behind exactly one trial — a dial, or a check of an idle connection when the pool is at its cap — sent only when work wants it. A failed trial opens it again. |
| Dirty-connection table | component | built (chunk 7) | What to do with a connection whose lease did not end clean (client gone, idle in a transaction, a statement or write deadline): cancel a statement still running and drain its reply, roll back an open transaction, reset, and wait for the cancel to finish, all inside the clean-up deadline; reuse only after every step succeeded, otherwise close. A lost connection or one with unread bytes is closed. Destroy on doubt. |
| Idle and lifetime reaper | component | built (chunk 7) | Closes a connection that has been idle past its idle timeout, or that is idle and older than its lifetime. Each connection draws its own two limits at dial time, spread by the jitter (10% either way by default), so connections made together do not expire together. Also ends a check, a reset or a clean-up at its deadline. Deadlines fire at equality: what arrives at its deadline is late. |
| Cancel table | component | built (chunk 7) | A client's cancel is accepted only for a lent connection, and the table's own cancels come from the dirty-connection table. Each goes out on a second connection that is outside the cap; at most a set number are in flight. A connection is not lent again until its cancel has finished, and one whose cancel never reported is closed at its next return. The engine, not the pool, maps a client's key data to the connection it holds. |
| Pool snapshot | component | built (chunk 7) | Snapshot(): the caps; open, connecting, idle, lent, checking, cleaning, resetting and suspect, with peaks; dials, failures and waits for the creation rate; closes by reason; checkouts, exhaustion events, lends as is, tenant switches; lease ends and dirty-table outcomes by kind; resets by cause and outcome, re-seeds; checks by result; cancels; breaker state, transitions, trials and failures; whether it is draining; lease-time and idle-age histograms. Its check holds the cap and the conservation laws (every dial, checkout, check and cancel ends in exactly one outcome). |
| Drain switch | component | built (chunk 13) | internal/pool/drain.go. Drain and Undrain turn it on and off. While it is on and nothing waits (no demand, and the engine's queue is empty) every idle connection is closed with the reason drain, a released connection is reset and then closed instead of going idle, and no dial and no half-open trial starts. While work still waits the pool lends and dials as before. An invariant refuses an idle connection kept while draining with nothing waiting. The reference model covers the drain; the fuzz target does not decode it. |
| Engine | neighbouring container | built (chunk 13) | internal/proxy. One single-threaded, sans-I/O state machine per instance: events in, actions out. Holds the client and database connection tables, the request pipeline with its stage seams and the drain sequence. The simulator and the shell drive this same code; its test package proxysim is the simulator's driver. |
| Work vocabulary | neighbouring container | built (chunk 5) | internal/work. Small plain types the cores are written against: tenant, unit of work with its class, reject reason and sharing flags, share key and its scope, outcome, refusal. Carries no Postgres type and imports only the standard library. This is the extension seam for a second protocol. |
| Observability | neighbouring container | planned | internal/obs and its sub-packages; test/analysis; scripts/csv-assert.sh; scripts/report.sh; scripts/admission-head-to-head.sh. Snapshot conventions (the one raw export), integer histogram, metric registry, collector, the adapter interface and its adapters (Prometheus text, JSON, CSV flush, log line, OTLP push), fleet merge, health, the SQL assertions over flushed files, and the story report and the admission head-to-head table over the same files. **So far:** Built in chunks 1 and 3 to 13: everything except the OTLP push adapter (chunk 15). Since chunk 6 the shell creates a collector in the real process, with the engine, wire and classifier sources, and serves the outputs over HTTP. The binary attaches the JSON, Prometheus and CSV adapters; the log-line adapter is attached only by the scenario flush harness. Chunk 6a: the story report, and the load generator's metrics in the catalog. Chunk 7: the pool source with the health rule for the breaker. Chunk 8: the admission source with the health rule for shedding, and the head-to-head table. Chunk 9: the fairness metrics in the admission source, totals and per tenant, with no new health rule. Chunk 12: the retry source and the engine's retry metrics, with no new health rule. Chunk 11: the coalescer source, the engine's coalesce metrics, and the health rule coalescer, which is always ok. Chunk 10: the limit and gate metrics in the admission source, gate arrivals, allows and refusals per tenant, and the health rule limit. Chunk 13: the fleet settings source, the engine's drain metrics and the health rule draining, the fleet run of the scenario flush harness, the fleet assertions, and the fleet section of the story report. Chunk 14: the benchmark report, the health rule process, and the process and load generator metrics in the catalog. |

## Relationships

| # | From | To | Status | What | How |
| --- | --- | --- | --- | --- | --- |
| 1 | Engine | Lease table | built | Checkout for a tenant; release, with how the lease ended | Go |
| 2 | Engine | Database-down breaker | built | Asks at the gate whether a request may enter; reports failed dials and lost connections; is told to refuse the queued requests when it opens | Go |
| 3 | Engine | Dirty-connection table | built | A lease that did not end clean; the result of each clean-up step | Go |
| 4 | Engine | Cancel table | built | A client's cancel for the connection it holds; a cancel connection finished | Go |
| 5 | Engine | Pool snapshot | built | Snapshot() | Go |
| 6 | Engine | Check before reuse | built | Performs the check; reports its result | Go |
| 7 | Engine | Creation limiter | built | How many requests wait; performs the dial and reports opened or failed | Go |
| 8 | Engine | Idle and lifetime reaper | built | A tick at the pool's next deadline | Go |
| 9 | Engine | Drain switch | built | Drain, when the instance begins to drain; the length of the engine's queue | Go |
| 10 | Lease table | Connection accounting | built | Idle to lent and back | Go |
| 11 | Lease table | Check before reuse | built | Before a lend: must this connection be checked first | Go |
| 12 | Connection accounting | Creation limiter | built | May another connection be opened now | Go |
| 13 | Creation limiter | Database-down breaker | built | No dial while open; when half-open, the one trial dial | Go |
| 14 | Dirty-connection table | Connection accounting | built | Reuse or close | Go |
| 15 | Dirty-connection table | Cancel table | built | Cancel a statement still running | Go |
| 16 | Idle and lifetime reaper | Connection accounting | built | Close idle and old connections | Go |
| 17 | Check before reuse | Connection accounting | built | Idle to checking and back, or close | Go |
| 18 | Database-down breaker | Check before reuse | built | At the cap, the half-open trial is a check | Go |
| 19 | Cancel table | Lease table | built | Only a lent connection is cancelled; none with a cancel in flight is lent | Go |
| 20 | Drain switch | Connection accounting | built | Closes the idle connections | Go |
| 21 | Drain switch | Creation limiter | built | No dial while draining with nothing waiting | Go |
| 22 | Lease table | Work vocabulary | built | The tenant id: the tag of a connection's last holder | Go types |
| 23 | Pool snapshot | Observability | built | Uses the gauge and the histogram; the pool source mapping reads the snapshot | Go, plain structs |
