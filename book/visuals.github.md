# Mini Gateway in 17 diagrams

Each figure links back to the chapter with its terminal view. For system boundaries and deployment, see the [C4 views](../docs/c4/README.md).

## 00-preface

[One database, two connection counts](chapters/00-preface.md)

A client can stay connected across many transactions. The pool lends a backend for one transaction at a time.

<!-- draw-mermaid: diagrams/00-preface.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Client A] --> G[mini-gateway]
  B[Client B] --> G
  G --> P[Bounded pool] --> D[Postgres 17]
```

## 01-simulator-kernel

[Breaking a tie](chapters/01-simulator-kernel.md)

All three events are pending. Time wins first, then the scheduling counter orders the two events due at 9 ns.

<!-- draw-mermaid: diagrams/01-simulator-kernel.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[8 ns / seq 3] --> B[9 ns / seq 1] --> C[9 ns / seq 2]
```

## 02-simulated-world

[The value freezes before the reply](chapters/02-simulated-world.md)

A second session commits during the service delay. The first read still returns the value captured when it took a slot.

<!-- draw-mermaid: diagrams/02-simulated-world.mmd -->
```mermaid
%% draw-visual:
sequenceDiagram
participant A as Reader
participant B as Fake PG
participant C as Writer
A->>B: Read x
Note over B: Capture x = 1
C->>B: Commit x = 2
B->>A: Return 1
```

## 03-observability-spine

[One publication, two ways to read it](chapters/03-observability-spine.md)

An adapter receives the published snapshot directly. A later caller can inspect the last publication without asking each component to report again.

<!-- draw-mermaid: diagrams/03-observability-spine.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Collector.Publish] --> B[Snapshot] --> C[Last]
  B --> D[Adapter.Export]
```

## 04-wire-sessions

[Two ways to find the frame boundary](chapters/04-wire-sessions.md)

The length includes its own four bytes. In a typed message the leading type byte sits outside that count.

<!-- draw-mermaid: diagrams/04-wire-sessions.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Startup] --> B[Length and body]
  D[Typed] --> E[Type byte] --> F[Length and body]
```

## 05-classifier

[An eligible read still needs a second check](chapters/05-classifier.md)

Even identical SQL loses its chance to share inside a transaction. The classifier supplies eligibility and the coalescer decides whether to join.

<!-- draw-mermaid: diagrams/05-classifier.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[SafeRead] --> B[In transaction] --> C[No sharing]
  A --> D[Outside and accepted] --> E[Shareable]
```

## 06-walking-skeleton

[When does the lease end?](chapters/06-walking-skeleton.md)

Follow the status byte in `ReadyForQuery`. An error inside a transaction still ties the client to its backend.

<!-- draw-mermaid: diagrams/06-walking-skeleton.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[ReadyForQuery] --> B[T or E] --> C[Keep lease]
  A --> D[I] --> E[Release for reset]
```

## 06a-operator-tools

[One late request, two latencies](chapters/06a-operator-tools.md)

The tracker records 40 ms from the scheduled time and 10 ms from send. The 30 ms delay before send exceeds the default 25 ms lateness threshold.

<!-- draw-mermaid: diagrams/06a-operator-tools.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Due at 0 ms] --> B[Sent at 30 ms] --> C[Done at 40 ms]
```

## 07-pool

[A full pool with nothing to lend](chapters/07-pool.md)

Suppose the cap is four. Three connections are open, two lent and one resetting. An unfinished dial occupies the last slot.

<!-- draw-mermaid: diagrams/07-pool.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Cap of 4] --> C[2 lent]
  A --> D[1 resetting]
  A --> E[1 connecting]
```

## 08-admission-queues

[A slot opens at the deadline](chapters/08-admission-queues.md)

The head request expires at 5 ms. A pop at exactly 5 ms can only choose from the survivors.

<!-- draw-mermaid: diagrams/08-admission-queues.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Pop at 5 ms] --> B[Expire through 5 ms] --> C[Choose next]
```

## 09-fairness

[What changes when a second tenant wakes up?](chapters/09-fairness.md)

With four slots and equal weights, B joining the active set cuts A’s calculated share in half. Existing leases run to completion.

<!-- draw-mermaid: diagrams/09-fairness.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Limit 4] --> B[Only A active] --> C[A gets share 4]
  A --> D[A and B active] --> E[Each gets share 2]
```

## 10-adaptive-limit

[Why four is too few](chapters/10-adaptive-limit.md)

At a limit of nine, even a fast completion needs five in flight to pass the load check. Assume the upper bound allows growth.

<!-- draw-mermaid: diagrams/10-adaptive-limit.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Limit 9] --> B[4 in flight] --> C[8 below 9 - hold]
  A --> D[5 in flight] --> E[10 above 9 - grow]
```

## 11-coalescer

[The same key arrives after dispatch](chapters/11-coalescer.md)

With room for another waiter, the join mode decides which database snapshot the late arrival can see.

<!-- draw-mermaid: diagrams/11-coalescer.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Read running] --> B[Strict] --> C[Wait for next read]
  A --> D[Relaxed] --> E[Join current read]
```

## 12-retry-policy

[A lost reply proves too little](chapters/12-retry-policy.md)

Even outside a transaction, only a confirmed refusal before the first request byte with no reply relayed can reach the remaining retry checks.

<!-- draw-mermaid: diagrams/12-retry-policy.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Write failure] --> B[Proven unsent] --> C[Check policy]
  A --> D[Possibly sent] --> E[No retry]
```

## 13-fleet-and-drain

[The second signal cuts the wait short](chapters/13-fleet-and-drain.md)

During a drain the client listener closes while the admin endpoint still reports degraded health. A second signal interrupts that grace period.

<!-- draw-mermaid: diagrams/13-fleet-and-drain.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[First signal] --> B[Draining] --> C[Finish or time out]
  B --> D[Second signal] --> E[Cut work]
```

## 14-benchmarks-and-trade-offs

[Count the reads that reached Postgres](chapters/14-benchmarks-and-trade-offs.md)

For the `b2h` workload, follow the same 300 requests through each configuration. Strict varied across 11 valid runs. The other counts held across 12 runs each.

<!-- draw-mermaid: diagrams/14-benchmarks-and-trade-offs.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[300 requests] --> B[Off] --> C[300 reads]
  A --> D[Strict] --> E[6 to 8 reads]
  A --> F[Relaxed] --> G[4 reads]
```

## 15-otlp-exporter

[Where the engine stops waiting](chapters/15-otlp-exporter.md)

On a due push the engine hands a frozen copy to the queue. The worker pays the encoding and network costs.

<!-- draw-mermaid: diagrams/15-otlp-exporter.mmd -->
```mermaid
%% draw-visual: -x 3 -y 1 -p 0
graph LR
  A[Engine] --> B[Clone] --> C[Bounded queue] --> D[Worker] --> E[HTTP]
```
