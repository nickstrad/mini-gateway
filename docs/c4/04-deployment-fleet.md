# C4 Deployment: Deployment: three instances, one database

**Built so far: chunks 0–15. Dashed parts are planned.** In this diagram 10 of 10 elements and 9 of 9 relationships are built. Model: diagram `deployment` in [model.json](model.json). Source of this page: [gen.py](gen.py).

Each instance enforces its own limits. The config declares the instance count and divides the fleet budgets. The table in PLAN.md section 8.2 lists what multiplies, weakens, or survives at N instances. Chunk 13 measured each row in three-instance scenarios, on the simulator and with three real processes; the numbers are in docs/fleet-guarantees.md, which is generated from those runs. Chunk 15's chain check ran three instances pushing to one Collector and held Prometheus's fleet totals against the fleet merge. Nothing is coordinated at run time, so no arrow joins two instances.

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
    I_TEL["Collector and Prometheus"]:::built
  end
  I_SPREAD -->|1| I_GW1
  I_SPREAD -->|2| I_GW2
  I_SPREAD -->|3| I_GW3
  I_GW1 -->|4| I_PG
  I_GW2 -->|5| I_PG
  I_GW3 -->|6| I_PG
  I_TEL -->|7| I_GW1
  I_TEL -->|8| I_GW2
  I_TEL -->|9| I_GW3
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
| Application hosts | deploymentNode | built (chunk 13) | Clients of every tenant. They spread their connections over the instances themselves, or through any TCP balancer; we build none. |
| Client connections | infrastructureNode | built (chunk 13) | Each client connects to one instance; after a refusal or a lost connection it connects to another. |
| Proxy tier, N = 3 | deploymentNode | built (chunk 13) | Three independent mini-gateway processes with the same static config: fleet.instances = 3, so each takes a third of every fleet budget at load. No instance knows about the others: there is no membership, no discovery and no shared store. |
| mini-gateway instance 1 | instance | built (chunk 13) | Own engine, pool (fleet budget / 3), queues, flights, limit, retry budget and snapshots, under its own instance id. Drains on the first SIGTERM or SIGINT and stops at once on a second. |
| mini-gateway instance 2 | instance | built (chunk 13) | Own engine, pool (fleet budget / 3), queues, flights, limit, retry budget and snapshots, under its own instance id. Drains on the first SIGTERM or SIGINT and stops at once on a second. |
| mini-gateway instance 3 | instance | built (chunk 13) | Own engine, pool (fleet budget / 3), queues, flights, limit, retry budget and snapshots, under its own instance id. Drains on the first SIGTERM or SIGINT and stops at once on a second. |
| Database host | deploymentNode | built (chunk 13) | One Postgres. Its connection limit must cover the fleet budget plus a reserve of 3; config validation refuses a file where it does not, and warns when the instances' cancel connections do not fit as well. |
| Postgres 17 | infrastructureNode | built (chunk 13) | Sees at most the fleet connection budget (for example 3 x 32 = 96), all as one role; cancel connections come on top. |
| Operations | deploymentNode | built (chunk 15) | Where metrics are pushed to or scraped from, and merged across instances. |
| Collector and Prometheus | infrastructureNode | built (chunk 15) | One OpenTelemetry Collector takes every instance's push and one Prometheus scrapes it; a Prometheus can scrape each instance instead. Each series carries its instance label. The fleet view is a query: counters and histogram buckets summed over the label, high-water marks by maximum, ratios computed from the summed counts. |

## Relationships

| # | From | To | Status | What | How |
| --- | --- | --- | --- | --- | --- |
| 1 | Client connections | mini-gateway instance 1 | built | About a third of the client connections | Postgres wire protocol, TCP |
| 2 | Client connections | mini-gateway instance 2 | built | About a third of the client connections | Postgres wire protocol, TCP |
| 3 | Client connections | mini-gateway instance 3 | built | About a third of the client connections | Postgres wire protocol, TCP |
| 4 | mini-gateway instance 1 | Postgres 17 | built | At most budget / 3 pooled connections; dials at most rate / 3 | Postgres wire protocol, TCP |
| 5 | mini-gateway instance 2 | Postgres 17 | built | At most budget / 3 pooled connections; dials at most rate / 3 | Postgres wire protocol, TCP |
| 6 | mini-gateway instance 3 | Postgres 17 | built | At most budget / 3 pooled connections; dials at most rate / 3 | Postgres wire protocol, TCP |
| 7 | Collector and Prometheus | mini-gateway instance 1 | built | Takes this instance's pushed snapshots, or scrapes its /metrics | OTLP/HTTP JSON push, or HTTP admin port |
| 8 | Collector and Prometheus | mini-gateway instance 2 | built | Takes this instance's pushed snapshots, or scrapes its /metrics | OTLP/HTTP JSON push, or HTTP admin port |
| 9 | Collector and Prometheus | mini-gateway instance 3 | built | Takes this instance's pushed snapshots, or scrapes its /metrics | OTLP/HTTP JSON push, or HTTP admin port |
