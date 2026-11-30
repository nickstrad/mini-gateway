# C4 Level 3: Components: retry policy

**Built so far: chunks 0–14. Dashed parts are planned.** In this diagram 9 of 10 elements and 10 of 10 relationships are built. Model: diagram `component-retry` in [model.json](model.json). Source of this page: [gen.py](gen.py).

The default policy is Off. A failure after anything reached the database, or inside a transaction, is never retried under either policy. Chunk 12 built all of it as one deterministic core: it does no I/O and keeps no clock, and the engine tells it of each first attempt and asks it about each failed statement. Where a granted retry waits, and what it holds while it waits, is the engine's part (the retry adapter on the engine diagram). The floor is divided by fleet.instances in the config; the cap is per instance.

A solid box or arrow is built; a dashed one is planned. An arrow points to the supplier. An arrow marked "implements" means the source implements the target's interface; every other arrow means "uses".

```mermaid
flowchart TB
  N_ENGINE["Engine"]:::built
  N_WORK["Work vocabulary"]:::built
  N_OBS["Observability"]:::planned
  N_E2E["End-to-end suite and load generator"]:::built
  subgraph SCOPE["Retry policy"]
    R_POLICY["Policy"]:::built
    R_OFF["Off"]:::built
    R_ONCE["PreForwardOnce"]:::built
    R_BUDGET["Retry budget"]:::built
    R_SNAP["Retry snapshot"]:::built
    R_EVERYTHING["Retry-everything policy and plants"]:::built
  end
  N_ENGINE -->|1| R_POLICY
  N_ENGINE -->|2| R_BUDGET
  N_ENGINE -->|3| R_SNAP
  R_OFF -->|4 implements| R_POLICY
  R_ONCE -->|5 implements| R_POLICY
  R_ONCE -->|6| R_BUDGET
  R_POLICY -->|7| N_WORK
  R_SNAP -->|8| N_OBS
  R_EVERYTHING -->|9 implements| R_POLICY
  N_E2E -->|10| R_EVERYTHING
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
| Policy | component | built (chunk 12) | The interface the engine calls: Attempt for each first attempt it forwards, Decide for each failed statement, Snapshot. A failure carries the facts a decision reads: did anything reach the database, is the request inside a transaction, which attempt this was, is the breaker open, is the instance draining, and the request's deadline. The answer is retry, or one refusal reason. |
| Off | component | built (chunk 12) | The default. Never retries: every failure offered is refused with the reason off. It still counts first attempts and offers. |
| PreForwardOnce | component | built (chunk 12) | Grants a retry only when all of these hold, checked in this order: the request has not been retried before, it is outside a transaction, nothing of it reached the database, the breaker is not open, the instance is not draining, the time is before the request's deadline (at the deadline is late), and the budget holds a whole token. Each refusal is counted under the first reason that applies. |
| Retry budget | component | built (chunk 12) | An integer bucket counted in tenths of a token. It starts at the floor (from the config file: retry.floor, 10 tokens by default, divided by fleet.instances). Each first attempt deposits one tenth; a retry withdraws ten, and only when ten are held. Deposits above the cap (retry.bucket_cap, 100 tokens per instance by default) are lost and counted as expired; stored credit does not expire with time. So from the start of a run ten times the retries is at most the first attempts plus the floor, and the largest burst of retries after a quiet period is the cap. |
| Retry snapshot | component | built (chunk 12) | Snapshot(): the policy in force, first attempts, failures offered, retries granted, refusals by reason (a refusal for budget is an exhaustion), the budget's level with its peak, its cap and floor, and the tenths deposited, withdrawn and expired. Its check holds the conservation laws (offered = retries + refusals; deposits = withdrawals + expired + level), the level within the cap, and the budget bound. |
| Retry-everything policy and plants | component, test code | built (chunk 12) | internal/retry/retrytest. A deliberately wrong policy for the ablation runs: it retries every failure, up to three times, whatever reached the database. The binary does not link it. Beside it the core has test-only plant bits (ignore the reached fact, no once bound, no withdrawal, no cap, ignore the breaker, withdraw first) that the config file can never set. |
| Engine | neighbouring container | built (chunk 13) | internal/proxy. One single-threaded, sans-I/O state machine per instance: events in, actions out. Holds the client and database connection tables, the request pipeline with its stage seams and the drain sequence. The simulator and the shell drive this same code; its test package proxysim is the simulator's driver. |
| Work vocabulary | neighbouring container | built (chunk 5) | internal/work. Small plain types the cores are written against: tenant, unit of work with its class, reject reason and sharing flags, share key and its scope, outcome, refusal. Carries no Postgres type and imports only the standard library. This is the extension seam for a second protocol. |
| Observability | neighbouring container | planned | internal/obs and its sub-packages; test/analysis; scripts/csv-assert.sh; scripts/report.sh; scripts/admission-head-to-head.sh. Snapshot conventions (the one raw export), integer histogram, metric registry, collector, the adapter interface and its adapters (Prometheus text, JSON, CSV flush, log line, OTLP push), fleet merge, health, the SQL assertions over flushed files, and the story report and the admission head-to-head table over the same files. **So far:** Built in chunks 1 and 3 to 13: everything except the OTLP push adapter (chunk 15). Since chunk 6 the shell creates a collector in the real process, with the engine, wire and classifier sources, and serves the outputs over HTTP. The binary attaches the JSON, Prometheus and CSV adapters; the log-line adapter is attached only by the scenario flush harness. Chunk 6a: the story report, and the load generator's metrics in the catalog. Chunk 7: the pool source with the health rule for the breaker. Chunk 8: the admission source with the health rule for shedding, and the head-to-head table. Chunk 9: the fairness metrics in the admission source, totals and per tenant, with no new health rule. Chunk 12: the retry source and the engine's retry metrics, with no new health rule. Chunk 11: the coalescer source, the engine's coalesce metrics, and the health rule coalescer, which is always ok. Chunk 10: the limit and gate metrics in the admission source, gate arrivals, allows and refusals per tenant, and the health rule limit. Chunk 13: the fleet settings source, the engine's drain metrics and the health rule draining, the fleet run of the scenario flush harness, the fleet assertions, and the fleet section of the story report. Chunk 14: the benchmark report, the health rule process, and the process and load generator metrics in the catalog. |
| End-to-end suite and load generator | neighbouring container | built (chunk 14) | test/e2e; cmd/loadgen with internal/loadgen; test/bench with scripts/bench.sh. Each scenario is written once and runs on the simulator (tier S) and on the real binary against a real Postgres (tier R), with the CSV flush on and SQL assertions over the files. Holds the engine's operation fuzz target and the canaries. The load generator is open-loop at a constant rate: every request has an intended send time that depends only on the rate, the duration and the seed, and it never waits for a reply before the next send. Operations, keys and payloads are drawn from the printed seed. Five open-loop profiles: simple, errors, fan-in (reads over many connections), zipf (reads with Zipf keys) and noisy (a rate and a statement time per tenant). A sixth, storm, is closed-loop: every connection reconnects together once per cycle and sends one statement. Latency is measured from the intended send time. Late and could-not-send requests are counted, and a SHORTFALL line with exit status 3 says when the achieved rate is below the target. A calibration mode steps the rate up until a step is invalid or its p99 passes a bound, and writes the highest rate that held to a file. Its own snapshot, with counts and latency per tenant, goes through a collector and the CSV flush. The benchmark driver (test/bench/benchrun, run by make bench under a machine-wide lock) calibrates, then runs the arms of each benchmark interleaved, with an A/A copy of the baseline arm: a fresh gateway process and a re-seeded Postgres 17 per run, the host's CPU sampled beside it. A second test binary, gwarm, is the gateway's shell and engine with the admission queues and the adaptive limit removed, for the FIFO comparison arm. The driver also runs the soak (scripts/soak.sh). scripts/race-long.sh repeats the tests under the race detector. |

## Relationships

| # | From | To | Status | What | How |
| --- | --- | --- | --- | --- | --- |
| 1 | Engine | Policy | built | Offers each failed statement with its facts: may it be retried | Go |
| 2 | Engine | Retry budget | built | Reports each first attempt it forwards, which deposits a tenth of a token | Go |
| 3 | Engine | Retry snapshot | built | Snapshot() | Go |
| 4 | Off | Policy | built | Implements | Go, interface implementation |
| 5 | PreForwardOnce | Policy | built | Implements | Go, interface implementation |
| 6 | PreForwardOnce | Retry budget | built | Withdraws one token per retry; refuses when less than one is held | Go |
| 7 | Policy | Work vocabulary | built | The reached-the-database fact of a failure is the work vocabulary's three-valued type | Go types |
| 8 | Retry snapshot | Observability | built | Uses the gauge and the conservation check; the retry source mapping reads the snapshot | Go, plain structs |
| 9 | Retry-everything policy and plants | Policy | built | Implements | Go, test code, interface implementation |
| 10 | End-to-end suite and load generator | Retry-everything policy and plants | built | The ablation arm of each retry scenario runs the engine with it; the canaries set the plant bits | Go test |
