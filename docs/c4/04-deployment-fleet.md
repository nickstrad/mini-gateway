# C4 Deployment: Deployment: three instances, one database

**Built so far: chunks 0–13. Dashed parts are planned.** In this diagram 8 of 10 elements and 6 of 9 relationships are built. Model: diagram `deployment` in [model.json](model.json). Source of this page: [gen.py](gen.py).

Each instance enforces its own limits. The config declares the instance count and divides the fleet budgets. The table in PLAN.md section 8.2 lists what multiplies, weakens, or survives at N instances. Chunk 13 measured each row in three-instance scenarios, on the simulator and with three real processes; the numbers are in docs/fleet-guarantees.md, which is generated from those runs. Nothing is coordinated at run time, so no arrow joins two instances.

A solid box or arrow is built; a dashed one is planned. An arrow points to the supplier.

```mermaid
flowchart LR
  subgraph D_CLIENTS["Application hosts"]
    I_SPREAD["Client connections"]:::built
  end
  subgraph D_TIER["Proxy tier, N = 3"]
    I_GW1["mini-gateway instance 1"]:::built
    I_GW2["mini-gateway instance 2"]:::built
    I_GW3["mini-gateway instance 3"]:::built
  end
  subgraph D_DB["Database host"]
    I_PG[("Postgres 17")]:::built
  end
  subgraph D_OPS["Operations"]
    I_TEL["Scraper or collector"]:::planned
  end
  I_SPREAD -->|1| I_GW1
  I_SPREAD -->|2| I_GW2
  I_SPREAD -->|3| I_GW3
  I_GW1 -->|4| I_PG
  I_GW2 -->|5| I_PG
  I_GW3 -->|6| I_PG
  I_TEL -.->|7| I_GW1
  I_TEL -.->|8| I_GW2
  I_TEL -.->|9| I_GW3
  subgraph KEY["Key"]
    KEY_BUILT["Built"]:::built
    KEY_PLANNED["Planned"]:::planned
  end
  classDef built fill:#d9ecd9,stroke:#2e6b34,stroke-width:2px,color:#1c1e21
  classDef planned stroke-width:1px,stroke-dasharray:6 4
  style D_OPS stroke-dasharray:6 4
```

## Elements

| Element | Kind | Status | What it is |
| --- | --- | --- | --- |
| Application hosts | deploymentNode | built (chunk 13) | Clients of every tenant. They spread their connections over the instances themselves, or through any TCP balancer; we build none. |
| Client connections | infrastructureNode | built (chunk 13) | Each client connects to one instance; after a refusal or a lost connection it connects to another. |
| Proxy tier, N = 3 | deploymentNode | built (chunk 13) | Three independent mini-gateway processes with the same static config: fleet.instances = 3, so each takes a third of every fleet budget at load. No instance knows about the others: there is no membership, no discovery and no shared store. |
| mini-gateway instance 1 | instance | built (chunk 13) | Own engine, pool (fleet budget / 3), queues, flights, limit, retry budget and snapshots, under its own instance id. Drains on the first SIGTERM or SIGINT and stops at once on a second. |
| mini-gateway instance 2 | instance | built (chunk 13) | Own engine, pool (fleet budget / 3), queues, flights, limit, retry budget and snapshots, under its own instance id. Drains on the first SIGTERM or SIGINT and stops at once on a second. |
| mini-gateway instance 3 | instance | built (chunk 13) | Own engine, pool (fleet budget / 3), queues, flights, limit, retry budget and snapshots, under its own instance id. Drains on the first SIGTERM or SIGINT and stops at once on a second. |
| Database host | deploymentNode | built (chunk 13) | One Postgres. Its connection limit must cover the fleet budget plus a reserve of 3; config validation refuses a file where it does not, and warns when the instances' cancel connections do not fit as well. |
| Postgres 17 | infrastructureNode | built (chunk 13) | Sees at most the fleet connection budget (for example 3 x 32 = 96), all as one role; cancel connections come on top. |
| Operations | deploymentNode | planned | Where metrics are scraped or pushed to, and merged across instances. **So far:** The merge happens after a run, over files: the fleet scenarios of chunk 13 merge the instances' flushed CSV rows. Not built: a scraper or Collector reading three running instances (the chain check, chunk 15). |
| Scraper or collector | infrastructureNode | planned | Reads each instance's exporters; sums counters, merges histograms, recomputes ratios. **So far:** Built in chunk 13 (test/e2e/c13_merge.go, test/analysis/fleet-*/merge.sql): every fleet scenario flushes each instance's snapshots into one run directory; SQL sums over the instance column are compared with the output of the obs merge function. Not built: a Prometheus or Collector that reads three running instances and sums over the instance label (the chain check, chunk 15). |

## Relationships

| # | From | To | Status | What | How |
| --- | --- | --- | --- | --- | --- |
| 1 | Client connections | mini-gateway instance 1 | built | About a third of the client connections | Postgres wire protocol, TCP |
| 2 | Client connections | mini-gateway instance 2 | built | About a third of the client connections | Postgres wire protocol, TCP |
| 3 | Client connections | mini-gateway instance 3 | built | About a third of the client connections | Postgres wire protocol, TCP |
| 4 | mini-gateway instance 1 | Postgres 17 | built | At most budget / 3 pooled connections; dials at most rate / 3 | Postgres wire protocol, TCP |
| 5 | mini-gateway instance 2 | Postgres 17 | built | At most budget / 3 pooled connections; dials at most rate / 3 | Postgres wire protocol, TCP |
| 6 | mini-gateway instance 3 | Postgres 17 | built | At most budget / 3 pooled connections; dials at most rate / 3 | Postgres wire protocol, TCP |
| 7 | Scraper or collector | mini-gateway instance 1 | planned | Reads this instance's snapshot | HTTP admin port, or its flushed CSV files |
| 8 | Scraper or collector | mini-gateway instance 2 | planned | Reads this instance's snapshot | HTTP admin port, or its flushed CSV files |
| 9 | Scraper or collector | mini-gateway instance 3 | planned | Reads this instance's snapshot | HTTP admin port, or its flushed CSV files |
