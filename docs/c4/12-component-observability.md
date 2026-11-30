# C4 Level 3: Components: observability

**Built so far: chunks 0–15. Dashed parts are planned.** In this diagram 47 of 49 elements and 112 of 112 relationships are built. Model: diagram `component-observability` in [model.json](model.json). Source of this page: [gen.py](gen.py).

The hard rule is one common raw export, then the collector interface, then adapters. Components fill plain structs, the collector assembles them, and every output form is an adapter that reads only what the collector publishes. No component knows about CSV, DuckDB, OTel, or Prometheus, and adding an adapter touches no component. Two paths leave the process. On the testing path, the CSV flush adapter writes files that tests and DuckDB read with nothing else running. On the production path, the OTLP adapter queues snapshots and the shell's runner pushes them to an OpenTelemetry Collector, which Prometheus scrapes. DuckDB is an analysis tool over files, never a dependency of the proxy. Chunk 3 built this spine before the proxy's components, starting with sources for the simulator's kernel, network, fake Postgres, and workload. Later chunks added the wire layer's snapshot (chunk 4, the first product source), the classifier's and reply builders' counters (chunk 5), and the engine with its shell (chunk 6). In the real process, the shell creates the collector and publishes; in the simulator, the scenario flush harness does. Chunk 6a added the story report over the flushed files, the load generator's own source, and a Prometheus in the dev stack that scrapes /metrics directly. Chunk 7 added the pool source and its health rule for the breaker. Chunk 8 added the admission source, the gateway's first with per-tenant rows, its health rule for shedding, and the head-to-head table. Chunk 9 added the fairness metrics to the admission source. Chunk 12 added the retry source and the engine's retry metrics. Chunk 11 added the coalescer source, with hits per tenant, the engine's coalesce metrics, and a health rule that is always ok. Chunk 10 added the limit and gate metrics to the admission source and the health rule for the limit at its floor. Chunk 13 added the fleet settings source, the engine's drain metrics, and the health rule for draining. It also gave the scenario flush harness a fleet run: one collector per instance, one run directory, and SQL sums over the instance column checked against the fleet merge. Chunk 14 added the process source, which is a package of the shell and is drawn here beside it, its health rule for file descriptors, and the benchmark report over the flushed files of a campaign. Chunk 15, the last build chunk, added the OTLP adapter in two parts: a deterministic core here, and a runner that does the HTTP, which is a package of the shell and is drawn beside it. It changed no component. The chain check compares what Prometheus holds at the end of the production path with the flushed files of the same run.

A solid box or arrow is built; a dashed one is planned. An arrow points to the supplier. An arrow marked "implements" means the source implements the target's interface; every other arrow means "uses".

```mermaid
flowchart TB
  H_PROCSRC["Process source"]:::built
  H_OTLPHTTP["OTLP push runner"]:::built
  N_ENGINE["Engine"]:::built
  N_SHELL["Shell and binary"]:::built
  N_CONFIG["Configuration"]:::built
  N_E2E["End-to-end suite and load generator"]:::built
  N_MGCTL["Operator client (mgctl)"]:::built
  N_SIM["Simulator harness"]:::planned
  N_PGWIRE["Wire layer"]:::planned
  N_ADM["Admission"]:::built
  N_POOL["Pool"]:::built
  N_RETRY["Retry policy"]:::built
  N_COAL["Coalescer"]:::built
  CSVFILES[["Flushed CSV files"]]:::built
  DUCKDB[["DuckDB (analysis tool)"]]:::built
  OTELCOL[["OpenTelemetry Collector"]]:::built
  PROM[["Prometheus"]]:::built
  subgraph SCOPE["Observability"]
    O_CONTRACT["Snapshot conventions"]:::built
    O_HIST["Integer histogram"]:::built
    O_CONSERVE["Conservation check and gauge"]:::built
    O_OBSTEST["Snapshot and adapter test helpers"]:::built
    O_REGISTRY["Metric registry"]:::built
    O_INSTANCE["Instance snapshot"]:::built
    O_DETAIL["Detail gate"]:::built
    O_COLLECTOR["Collector"]:::built
    O_ADAPTER["Adapter interface"]:::built
    O_MERGE["Fleet merge"]:::built
    O_HEALTH["Health"]:::built
    O_PROM["Prometheus text exporter"]:::built
    O_JSON["JSON stats exporter"]:::built
    O_CSV["CSV flush adapter"]:::built
    O_LOG["Log-line exporter"]:::built
    O_OTLP["OTLP push adapter core"]:::built
    O_SIMSRC["Simulator source mappings"]:::built
    O_WIRESRC["Wire source mapping"]:::built
    O_CLSSRC["Classifier source mapping"]:::built
    O_ENGINESRC["Engine source mapping"]:::built
    O_FLEETSRC["Fleet settings source"]:::built
    O_POOLSRC["Pool source mapping"]:::built
    O_RETRYSRC["Retry source mapping"]:::built
    O_COALSRC["Coalescer source mapping"]:::built
    O_ADMSRC["Admission source mapping"]:::built
    O_H2H["Admission head-to-head table"]:::built
    O_CHAIN["Chain check"]:::built
    O_BENCH["Benchmark report"]:::built
    O_CATALOG["Metric catalog and schema document"]:::built
    O_SIMRUN["Scenario flush harness"]:::built
    O_ASSERT["SQL assertions and their runner"]:::built
    O_REPORT["Story report"]:::built
  end
  N_SHELL -->|1| O_COLLECTOR
  O_COLLECTOR -->|2| O_CONTRACT
  O_COLLECTOR -->|3| O_INSTANCE
  O_COLLECTOR -->|4| O_REGISTRY
  O_COLLECTOR -->|5| O_DETAIL
  O_CONTRACT -->|6| O_HIST
  O_CONTRACT -->|7| O_CONSERVE
  O_DETAIL -->|8| O_HIST
  O_INSTANCE -->|9| O_HIST
  O_COLLECTOR -->|10| O_HEALTH
  O_ADAPTER -->|11| O_COLLECTOR
  O_PROM -->|12 implements| O_ADAPTER
  O_JSON -->|13 implements| O_ADAPTER
  O_CSV -->|14 implements| O_ADAPTER
  O_LOG -->|15 implements| O_ADAPTER
  O_OTLP -->|16 implements| O_ADAPTER
  O_PROM -->|17| O_REGISTRY
  O_LOG -->|18| O_REGISTRY
  N_SHELL -->|19| O_PROM
  N_SHELL -->|20| O_JSON
  N_SHELL -->|21| O_HEALTH
  O_CSV -->|22| CSVFILES
  N_E2E -->|23| O_CSV
  DUCKDB -->|24| CSVFILES
  N_E2E -->|25| O_ASSERT
  H_OTLPHTTP -->|26| OTELCOL
  PROM -->|27| OTELCOL
  PROM -->|28| N_SHELL
  O_MERGE -->|29| O_INSTANCE
  O_MERGE -->|30| O_REGISTRY
  N_SIM -->|31| O_OBSTEST
  O_OBSTEST -->|32| O_CONTRACT
  N_SIM -->|33| O_CONSERVE
  N_SIM -->|34| O_HIST
  O_SIMSRC -->|35| N_SIM
  O_SIMSRC -->|36| O_COLLECTOR
  O_WIRESRC -->|37| N_PGWIRE
  O_WIRESRC -->|38| O_COLLECTOR
  O_CLSSRC -->|39| N_PGWIRE
  O_CLSSRC -->|40| O_COLLECTOR
  O_ENGINESRC -->|41| N_ENGINE
  O_ENGINESRC -->|42| N_SHELL
  O_ENGINESRC -->|43| O_COLLECTOR
  O_ENGINESRC -->|44| O_WIRESRC
  O_ENGINESRC -->|45| O_CLSSRC
  O_ENGINESRC -->|46| O_HEALTH
  N_SHELL -->|47| O_CSV
  O_CATALOG -->|48| O_SIMSRC
  O_CATALOG -->|49| O_WIRESRC
  O_CATALOG -->|50| O_CLSSRC
  O_CATALOG -->|51| O_ENGINESRC
  O_CATALOG -->|52| O_CSV
  O_CATALOG -->|53| O_REGISTRY
  O_SIMRUN -->|54| N_SIM
  O_SIMRUN -->|55| O_COLLECTOR
  O_SIMRUN -->|56| O_SIMSRC
  O_SIMRUN -->|57| N_PGWIRE
  O_SIMRUN -->|58| O_WIRESRC
  O_SIMRUN -->|59| O_CLSSRC
  N_E2E -->|60| O_SIMRUN
  O_SIMRUN -->|61| O_CSV
  O_SIMRUN -->|62| O_PROM
  O_SIMRUN -->|63| O_JSON
  O_SIMRUN -->|64| O_ASSERT
  O_ASSERT -->|65| DUCKDB
  O_ASSERT -->|66| CSVFILES
  N_E2E -->|67| O_COLLECTOR
  O_CATALOG -->|68| N_E2E
  N_MGCTL -->|69| O_JSON
  O_REPORT -->|70| O_ASSERT
  O_REPORT -->|71| DUCKDB
  O_REPORT -->|72| CSVFILES
  O_ADMSRC -->|73| N_ADM
  O_ENGINESRC -->|74| O_ADMSRC
  O_CATALOG -->|75| O_ADMSRC
  O_ADMSRC -->|76| O_HEALTH
  O_POOLSRC -->|77| N_POOL
  O_ENGINESRC -->|78| O_POOLSRC
  O_CATALOG -->|79| O_POOLSRC
  O_POOLSRC -->|80| O_HEALTH
  O_RETRYSRC -->|81| N_RETRY
  O_ENGINESRC -->|82| O_RETRYSRC
  O_CATALOG -->|83| O_RETRYSRC
  O_COALSRC -->|84| N_COAL
  O_ENGINESRC -->|85| O_COALSRC
  O_CATALOG -->|86| O_COALSRC
  O_COALSRC -->|87| O_HEALTH
  O_FLEETSRC -->|88| O_COLLECTOR
  O_CATALOG -->|89| O_FLEETSRC
  N_CONFIG -->|90| O_FLEETSRC
  N_SHELL -->|91| O_FLEETSRC
  N_E2E -->|92| O_FLEETSRC
  H_PROCSRC -->|93| O_COLLECTOR
  O_CATALOG -->|94| H_PROCSRC
  H_PROCSRC -->|95| O_HEALTH
  O_BENCH -->|96| DUCKDB
  O_BENCH -->|97| CSVFILES
  O_BENCH -->|98| N_E2E
  H_OTLPHTTP -->|99| O_OTLP
  H_OTLPHTTP -->|100 implements| O_ADAPTER
  O_OTLP -->|101| O_PROM
  O_COLLECTOR -->|102| O_OTLP
  O_CHAIN -->|103| N_E2E
  O_CHAIN -->|104| OTELCOL
  O_CHAIN -->|105| PROM
  O_CHAIN -->|106| DUCKDB
  O_CHAIN -->|107| CSVFILES
  O_CHAIN -->|108| O_MERGE
  N_E2E -->|109| O_OTLP
  O_H2H -->|110| DUCKDB
  O_H2H -->|111| CSVFILES
  O_H2H -->|112| N_E2E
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
| Snapshot conventions | component | built (chunk 3) | The one common raw export. What every component's Snapshot() returns: a plain struct of monotonic counters and current gauges. No wall-clock time, no map order, no telemetry imports. Nothing else leaves a component; an import rule keeps components and the simulator from importing any adapter. |
| Integer histogram | component | built (chunk 1) | Fixed array, fixed relative error, no allocation on record; record, merge, percentile. Out-of-range values are clamped and counted. |
| Conservation check and gauge | component | built (chunk 1) | A check that a total equals the sum of its parts (for example written = delivered + discarded + in flight); its error names each term and which side is higher. A gauge type that keeps a value and its peak. |
| Snapshot and adapter test helpers | component, test code | built (chunk 1) | internal/obs/obstest. Test plumbing: checks that a snapshot is a plain struct of integers (no time, no map), and that every counter in it moved in at least one test. Also the conformance test every adapter must pass (values, labels, determinism, no kept reference, errors counted), its shared fixture, and the golden-file helper. |
| Metric registry | component | built (chunk 3) | Every exported metric is declared first: component, name, kind (counter, gauge, histogram), which of the four labels it has (tenant, outcome, reason, mode), unit, merge rule (sum, or max for a high-water mark), and whether it is a headline metric. Refuses a bad or repeated name and names that would clash in Prometheus. |
| Instance snapshot | component | built (chunk 3) | What the collector publishes and all an adapter gets: instance id, build, config fingerprint, publish sequence number, and sorted lists of points (integer values) and histogram points. No time, no map. |
| Detail gate | component | built (chunk 3) | The obs.detail setting. Off: the collector folds every tenant into one and drops histogram points, and a detail histogram holds no buckets (a record is one nil check). On: per-tenant rows and full histograms. |
| Collector | component | built (chunk 3) | Components register as sources: their metric declarations, their Snapshot and a mapping from it to points. At each publish it assembles one instance snapshot (with instance id, build and config fingerprint), refusing an undeclared, mistyped, duplicate or missing metric, and hands it to every attached adapter. Keeps the last published snapshot and gives out copies. Counts its own work (publishes, emit errors, export errors per adapter, CSV flushes and drops, OTLP pushes, failures and drops by reason) as component obs. The only path from a component snapshot to an adapter. |
| Adapter interface | component | built (chunk 3) | The one interface every output form implements: a name, and take the published instance snapshot and produce output. A failed export is counted by the collector and never reaches the publisher. One conformance test for all adapters. Components cannot see past it, so none knows about CSV, DuckDB, OTel or Prometheus. |
| Fleet merge | component | built (chunk 3) | Merges instance snapshots: each metric by its declared rule (sum, or max for a high-water mark), histograms bucket by bucket. Refuses an undeclared metric, a kind or unit clash and an integer overflow. Ratios are never stored, so they are recomputed from the merged counts, never averaged. |
| Health | component | built (chunk 13) | Three states, the worst over a table of named rules, with a reason per rule and a JSON body. The collector rule: degraded before the first publish, and while the latest publish had metric errors or an adapter's export failed. Other rules: degraded while shedding, while the breaker is open, at the limit's floor, draining, or with open file descriptors at 90% of their limit; failed only when this instance cannot work (its client listener is down). A database outage is degraded. A listener closed for a drain is degraded, not failed, so /healthz answers 200 while the instance drains. The coalescer rule is always ok: a refusal at one of its caps is per request. |
| Prometheus text exporter | component | built (chunk 3) | internal/obs/promtext. Names mg_<component>_<metric>, low-cardinality labels and a bounded tenant label: configured tenants, or the first active ones, up to a cap; quiet tenants lose their slot; the rest are summed as other. Histograms are re-bucketed onto a short bound list. The tenant slots, the fold and the re-bucketing are one type, the folder, which the OTLP adapter uses too, so both routes carry the same series; the fold saturates and never wraps. Holds the exposition-grammar checker the tests use. |
| JSON stats exporter | component | built (chunk 3) | internal/obs/jsonstats. The full snapshot, including every active tenant; it decodes back to an equal snapshot. |
| CSV flush adapter | component | built (chunk 3) | internal/obs/csvflush. Flushes snapshots to disk at each publish and at the end of a run, in a stable versioned schema with unbounded per-tenant rows. The testing path: tests assert on the files with no Collector or Prometheus running. Bounded size; drop-and-count at the cap, on a write error and on a full queue. Writes in the caller (simulator and tests) or through a bounded queue that never blocks the caller (real process). Holds the reader and the round-trip check: the final flush read back equals the snapshot. |
| Log-line exporter | component | built (chunk 3) | internal/obs/logline. One structured line per publish: sequence number, instance, build, config fingerprint and the headline metrics. At most 1,024 bytes. |
| OTLP push adapter core | component | built (chunk 15) | internal/obs/otlp. The final adapter and the proxy's end of the production path, added without touching a component. Hand-written on the standard library, no SDK. A deterministic core with no I/O: every call takes the time, and its answers tell a runner what to do (encode, send, wait, exit). At a publish it updates the tenant slots; when a push is due (the first publish, then every obs.otlp.interval) it copies the snapshot onto a queue of at most 4 snapshots and 4 MiB and returns. A full queue drops the oldest; a newer snapshot replaces a failed one; every drop is counted by reason. It owns the push timeout (at most 5 s and half the interval), the retry budget (2 tokens, one more per interval) and the backoff with seeded jitter. Holds the encoder: OTLP/HTTP JSON with cumulative sums, gauges, short-list histogram buckets and the bounded tenant label, under the names of the Prometheus text exporter; timestamps are the publish instant. |
| Simulator source mappings | component, test code | built (chunk 3) | internal/obs/simsrc. The metric declarations and the snapshot-to-points mappings of the four simulator components that exist: the kernel, simnet, the fake Postgres (its authentication and TLS counters too) and the workload (its startup counters too). It lives here because the simulator packages are frozen; a later component writes the same two functions in its own package. |
| Wire source mapping | component | built (chunk 4) | internal/obs/wiresrc. The metric declarations of component wire and the mapping from the wire snapshot to points. The side is in the metric name (client_..., database_...); labels are reason, outcome and mode; every known label value is emitted, zero included; no tenant label. |
| Classifier source mapping | component | built (chunk 5) | internal/obs/clssrc. The metric declarations of component classifier and the mapping to points from three wire-layer snapshots: the classifier's (statements, by class, rejects by reason, opaque, safe-read, shareable, hinted, share keys), the reply builder's (replies by error-table row, failures) and the discard-until-Sync counters. All counters; every known label value is emitted, zero included; no tenant label. |
| Engine source mapping | component | built (chunk 6) | internal/obs/enginesrc. The metric declarations of component engine and the mapping to points from two snapshots: the engine's, and the shell's (mailbox depth and peak, goroutines, readers and writers, deadlines; names shell_...). Labels are outcome, reason and mode; no tenant label so far. Registers the engine's wire, classifier, pool, admission, retry and coalescer sources beside its own. Its retry metrics: failures offered and granted, requests run again, those still pending with their peak, retries by error-contract row, and retried requests by how they ended. Its coalesce metrics: requests waiting on a shared read with their peak, what the coalesce stage did (led, followed, passed), answers from a flight (reply, error, refused), handoffs, held flights promoted and those refused at an open breaker, flights expired, refusals at the waiter cap, and waiters' cancels. Its drain metrics: draining, drain complete, drains begun, requests since the drain began in total and by class, those still open with their peak, transactions the drain ended, idle clients closed, clients cut at any stop, clients by phase, and work in progress. Holds two health rules. Database: degraded while no database connection is usable and the last connect failed or the breaker is not closed. Draining: degraded while the engine drains. Hands on the breaker rule, the admission and limit rules and the coalescer rule with them. |
| Fleet settings source | component | built (chunk 13) | internal/obs/fleetsrc. The metric declarations of component fleet and the mapping from one plain struct, which the config fills once at load. The fleet's settings — instance count, connection budget, creation rate, the database's limit, the reserve, the cancel cap, retry floor, gate rate — merge by max, so a merged fleet shows each once. This instance's shares of the four divided budgets merge by sum, so the sum can be held against the budget. Gauges with no label. No decision reads them. |
| Pool source mapping | component | built (chunk 7) | internal/obs/poolsrc. The metric declarations of component pool and the mapping from the pool snapshot to points: every field of the snapshot, with labels reason (closes, lease ends, dirty-table outcomes), outcome (checkouts, checks) and mode (resets, breaker transitions); no tenant label. The two histograms only with obs.detail on. Holds the health rule breaker: degraded while the breaker is open or half-open. |
| Retry source mapping | component | built (chunk 12) | internal/obs/retrysrc. The metric declarations of component retry and the mapping from the retry snapshot to points: the policy in force, first attempts, offers, retries, refusals by reason, exhaustions, the budget's level with its peak, cap and floor, and the tenths deposited, withdrawn and expired. The one label is reason; no tenant label. Holds no health rule. |
| Coalescer source mapping | component | built (chunk 11) | internal/obs/coalsrc. The metric declarations of component coalescer and the mapping from the coalescer snapshot to points: its counters, its gauges with their peaks and its caps, with labels mode (the coalesce mode, the join mode, the rank of a hot key), reason (passes, overflows, do-not-share ends) and outcome (flight ends, waiter ends). Hits per tenant and the waiters-per-flight histogram only with obs.detail on. Hot keys are exported by rank only, never by statement text. Holds the health rule coalescer: always ok, its reason states how many requests wait on flights. |
| Admission source mapping | component | built (chunk 10) | internal/obs/admsrc. The metric declarations of component admission and the mapping from the admission snapshot to points. Totals always: the rule, capacities, queued, tenant queues, pushes, served, removed, sheds by reason, LIFO switches, queues by rule state, the load gauge, shedding. With obs.detail on: the queue-wait histogram and a row set per tenant, the gateway's first metrics with a tenant label. Since chunk 9 also the fair dispatcher's totals (limit, in flight, active tenants, tenants with a lease, rounds, selections held back by reason, lease starts and ends, saturated time) and, per tenant, in flight, share and time at share. Since chunk 10 also the adaptive limit (its floor, ceiling, lowest value, threshold, statements, signals by outcome, increases, decreases by cause, signals that moved nothing by reason, direction changes, time at floor) and the rate gate (on, rate, burst, states with their peak and cap, arrivals, allows, refusals by reason; per tenant with obs.detail on). Holds two health rules. Admission: degraded while a tenant queue shed within the last interval. Limit: degraded while the adaptive limit is at its floor below its ceiling. |
| Admission head-to-head table | component, test code | built (chunk 8) | scripts/admission-head-to-head.sh and test/analysis/admission-head-to-head. One DuckDB query over the flushed runs of the head-to-head scenarios prints the table: both rules and the two comparison arms at 1.2×, 2× and 10× load, with served-wait percentiles, depth, served, shed, shed by the rule, and idle share. --check reruns the scenarios and requires the output to equal the committed table. |
| Chain check | component, test code | built (chunk 15) | scripts/obs-chain.sh, TestObsChain in test/e2e, and test/analysis/obs-chain. On demand, with Docker; the one check that runs a live Prometheus. It starts a Collector and a Prometheus of its own from the files of deploy/obs-dev, then runs the real binary against a Postgres 17 with the CSV flush and the push both on. One instance with 40 tenants: the Collector is stopped, then paused, mid-run. Then three instances. After the final push it compares Prometheus with DuckDB's rows from the final flush, in both directions: counters, labelled tenants, other, gauges, histogram buckets per bound, each instance, and the fleet's sums and maxima against the fleet merge. It also requires every statement served on time through the outage and the push counters to have moved. Exact up to 2^53; a larger value fails the run. Writes a result file; exits 1 on any failed check. |
| Benchmark report | component, test code | built (chunk 14) | scripts/bench.sh, scripts/bench-archive.sh, scripts/bench-provenance.sh and test/analysis/bench. SQL run by DuckDB over a campaign: the benchmark driver's manifest and samples, and each run's flushed files from the gateway and the load generator, which bench-archive.sh reduces to the rows the SQL reads. Checks: the inputs, the validity of each run, interleaving, the load generator's sent against the gateway's received, comparison arms that must differ, and level gauges at three points of the overload and soak runs. Tables: medians and spread per arm, the A/A noise floor, three headline tables, TLS on against off, and one verdict per row of a margins file committed before the campaign: in our favour, against, no difference, inconclusive or invalid. Also Go benchmark text and the evidence table. Fails closed: a missing input is a failed check. Ends in one VERDICT line; exits 1 on any failed check. |
| Metric catalog and schema document | component | built (chunk 3) | internal/obs/catalog. The registry of every source the product registers, with the load generator's metrics beside them, and the generator of docs/csv-schema.md (columns of the three files and every metric). Its test fails when the committed document differs from the code; scripts/gen-docs.sh regenerates or checks it. |
| Scenario flush harness | component, test code | built (chunk 6) | internal/obs/simrun. Runs a simulator world scenario, a wire scenario, a classifier scenario, or any run handed its simulator and sources (the end-to-end suite's tier S scenarios), with a collector that publishes on the virtual clock and with the CSV, JSON, Prometheus and log adapters attached (a run can add more: the end-to-end suite adds the OTLP adapter core in its tier S tests), then checks every output against the final snapshot. Its tests run the five direct baselines, every wire scenario and both classifier scenarios twice per seed and compare the files byte for byte. For a fleet scenario it runs one collector per instance on the one simulator and flushes all their snapshots into one run directory, whose run.csv records the instance count. |
| SQL assertions and their runner | component, test code | built (chunk 6) | scripts/csv-assert.sh and test/analysis. The runner finds run directories, checks them with guard.sql, loads views.sql and runs each assertion file; a returned row is a violation. Fails closed and never skips. The files check the direct baselines' counts. Wire scenarios: startup failures, TLS requests and handshake failures = what was injected and sent. Classifier scenarios: rejects = the statements sent, and the fake Postgres started only what was forwarded. End-to-end scenarios: conservation per instance, resets against leases ended and error-contract replies by row = faults injected; in tier S also proxy completed = workload completed and replies by row = what clients saw. Admission: engine sheds = queue sheds, served-wait bounds, depth, 53M01 replies = sheds. Fairness: lease starts - ends = in flight = the sum over tenants, at most the limit; the quiet tenant against its run alone; time at share for a tenant holding transactions. Retry: per flush window ten times the retries is at most the first attempts plus the credit carried in; a retried request ends in exactly one way; writes applied never exceed the distinct writes sent, except in the retry-everything arm. Coalescer: every offered request, waiter and flight ends in exactly one way; for the hot key, 1 or 2 database reads against 1,000 in the ablation arm. Limit: the limit never rises inside the stall; direction changes stay under its bound; the quiet tenant against its run alone and the static-limit arm; gate refusals per tenant = 53M02 replies. Pool: open + connecting is at most the cap, every dial and checkout has one outcome, nothing is lent at the end, and each scenario's own claim. Fleet, over the three instances' rows: connections within the fleet budget, dials within the fleet's rate bound, hot-key reads at most N (relaxed) or 2N (strict), requests cut in a rolling restart with drain = 0, size gauges level at three points, and the SQL merge = the fleet merge function's output. |
| Story report | component, test code | built (chunk 6a) | scripts/report.sh and test/analysis/report; make report RUNS=<dirs> or SEEDS=N. Reads the flushed files of any set of runs and prints seven sections for people: what the runs prove, how the data was collected, the inputs, coverage (requests by outcome, replies by error-contract row, statements by class, the load generator's totals), every failed assertion in full, every oracle mismatch in full, and a verdict table that ends in one VERDICT line. Runs each scenario's assertion files and five built-in checks of the load generator's numbers. For runs that hold more than one instance, coverage gains a fleet table (headline metrics per instance and merged) and the verdict two fleet checks: the instance count, and the SQL merge against the run's merge file. Fails closed; exits 1 on any failed check; the same runs give byte-identical output. The assertions stay the gate. |
| Process source | component of the neighbouring container Shell and binary | built (chunk 14) | internal/shell/procsrc. Part of the shell, which registers it with the collector in every real process. The metric declarations of component process and the mapping from one plain struct, read at each publish: goroutines, heap bytes in use, open file descriptors and their soft limit. Each level has a peak that merges by max; a spike between two publishes is missed. File descriptors are read from /proc/self, so off Linux they are 0 and fd_supported is 0. Holds the health rule process: degraded at 90% of the limit. Gauges with no label. No decision reads them. It is not under internal/obs because no file there may import os or runtime. |
| OTLP push runner | component of the neighbouring container Shell and binary | built (chunk 15) | internal/shell/otlphttp. Part of the shell, which creates it when obs.otlp.endpoint is set and attaches it to the collector as the adapter otlp. It wraps the adapter core: one goroutine asks the core what to do, encodes off the engine's goroutine, and POSTs with net/http under the core's deadline. Only a 200 is a delivery; it reads at most 64 KiB of an answer and counts rejected points and garbage. Close keeps the newest waiting snapshot, gives it one attempt and ends within 2 seconds, or at once on a second signal; nothing is sent after it. No TLS to the Collector. Holds a decoder of the payload, which the tests use. It is not under internal/obs because the determinism tests allow no net import and no channel there. |
| Engine | neighbouring container | built (chunk 13) | internal/proxy. One single-threaded, sans-I/O state machine per instance: events in, actions out. Holds the client and database connection tables, the request pipeline with its stage seams and the drain sequence. The simulator and the shell drive this same code; its test package proxysim is the simulator's driver. |
| Shell and binary | neighbouring container | built (chunk 6) | cmd/mini-gateway and internal/shell. The binary (-config, -check, -verifier) and the goroutine shell: the client listener, one reader and one writer goroutine per connection, one bounded mailbox into the engine's goroutine, a bounded write queue per connection, a deadline on every socket operation, TLS on both legs with crypto/tls (it reads exactly the 8 bytes of a client's first packet, upgrades the socket when the engine says so and buffers nothing across the upgrade), TCP keepalive on the database sockets by config, each cancel request sent on a database connection of its own, a short write deadline before every close so no close can wait, the admin listener on its own port, the collector with its JSON, Prometheus and CSV adapters, the OTLP exporter when obs.otlp.endpoint is set (internal/shell/otlphttp: one goroutine that pushes), the process source (internal/shell/procsrc), and signal handling. The first SIGTERM or SIGINT drains: the shell tells the engine, publishes at once and closes the client listener only, so health stays 200 and reads degraded. It exits when the engine reports the drain ended, after the last replies are written, or at the drain bound on its own clock. A second signal stops at once. At the stop the final snapshot is flushed to CSV first, then pushed once, for at most 2 seconds. Makes no decisions: it posts events to the engine and performs the actions the engine returns. |
| Configuration | neighbouring container | built (chunk 13) | internal/config. The config file (JSON), the client_tls and backend_tls blocks, the obs block (publish interval, detail, the CSV directory, and the OTLP endpoint with its push interval: plain http only, 10 seconds unless set, never below the publish interval), the queue block (the rule and its times, the capacities, adaptive LIFO), the pool keys (connect cap, idle timeout, lifetime, jitter, the check, the cancel cap), the lease keys (reset: always or on-switch; reseed), the breaker keys, the backend keys (TCP keepalive, server keepalive, the path's idle limit), the fairness block (a default weight and a weight per tenant), the limit block (the adaptive limit's floor, latency threshold, maximum step and minimum interval), the rate_gate block (a rate per second for the fleet, a burst, a cap on tenant states), the retry block (the policy, the budget's cap and its floor), the coalesce block (mode, key scope, join mode, the caps on flights, waiters and reply bytes, the do-not-share time and size, hot keys), the static fleet block (the instance count N, at most 4,096, the connection budget, the creation rate and the database's connection limit), the division by N at load, rounded down, of the connection budget, the creation rate, the retry floor and the gate rate, load-time validation that fails closed and names the key, warnings, and the config fingerprint. Refused at load: a share below 1; a connection budget that with the reserve of 3 does not fit the database's limit; a queue, idle-in-transaction, client-write, clean-up or reset wait that does not end inside the drain bound (timeouts.statement plus one second). Warned: every remainder of a division, budget left unused, and cancel connections that do not fit beside the reserve. The fleet block is read once, at load; the engine and the shell never see it. |
| End-to-end suite and load generator | neighbouring container | built (chunk 14) | test/e2e; cmd/loadgen with internal/loadgen; test/bench with scripts/bench.sh. Each scenario is written once and runs on the simulator (tier S) and on the real binary against a real Postgres (tier R), with the CSV flush on and SQL assertions over the files. Holds the engine's operation fuzz target and the canaries. The load generator is open-loop at a constant rate: every request has an intended send time that depends only on the rate, the duration and the seed, and it never waits for a reply before the next send. Operations, keys and payloads are drawn from the printed seed. Five open-loop profiles: simple, errors, fan-in (reads over many connections), zipf (reads with Zipf keys) and noisy (a rate and a statement time per tenant). A sixth, storm, is closed-loop: every connection reconnects together once per cycle and sends one statement. Latency is measured from the intended send time. Late and could-not-send requests are counted, and a SHORTFALL line with exit status 3 says when the achieved rate is below the target. A calibration mode steps the rate up until a step is invalid or its p99 passes a bound, and writes the highest rate that held to a file. Its own snapshot, with counts and latency per tenant, goes through a collector and the CSV flush. The benchmark driver (test/bench/benchrun, run by make bench under a machine-wide lock) calibrates, then runs the arms of each benchmark interleaved, with an A/A copy of the baseline arm: a fresh gateway process and a re-seeded Postgres 17 per run, the host's CPU sampled beside it. A second test binary, gwarm, is the gateway's shell and engine with the admission queues and the adaptive limit removed, for the FIFO comparison arm. The driver also runs the soak (scripts/soak.sh). scripts/race-long.sh repeats the tests under the race detector. |
| Operator client (mgctl) | neighbouring container | built (chunk 6a) | cmd/mgctl and internal/mgctl. A read-only client for a running gateway. Subcommands: health, stats (with -watch), metrics, tenants (the tenant-labelled points of the stats — the admission queues' per-tenant rows, present when obs.detail is on — and the configured tenant users), config show (instance, build, fingerprint and the capacity gauges; with a file, its effective settings and whether its fingerprint matches), config check (a file checked offline with the gateway's own validation), verifier (a tenant's SCRAM verifier from a password, which it never prints), and query (one statement through the proxy as a tenant: the rows, or the SQLSTATE with its error-contract row). Every admin request is a GET, so it changes nothing in a running gateway. Standard-library flag; the logic in internal/mgctl imports neither flag nor net/http. MGCTL_TRANSCRIPT=<file> writes a step log with passwords hidden. |
| Simulator harness | neighbouring container | planned | internal/sim and its sub-packages simnet, simtls, fakepg, workload, world, simtest and simtoy; internal/testclient; internal/randdist; cmd/mgsim; scripts/tier-r.sh. A deterministic single-threaded world: virtual clock, simulated byte streams, a simulated TLS handshake, a fake Postgres, simulated clients, scenarios with a driver interface, faults, replay. Its fake Postgres is checked against a real Postgres 17. Test code; built before any proxy code. **So far:** Built in chunks 1, 2 and 4: every component drawn here — the kernel (internal/sim), simnet, simtest, the toy protocol (simtoy), cmd/mgsim, the fake Postgres, the simulated clients, the test client, the simulated TLS handshake (simtls), the scenario world with its five direct baselines (clients straight at the fake, no proxy) and the fidelity runner, and scripts/tier-r.sh. Since chunk 6 the engine runs on it, through the engine's own test package internal/proxy/proxysim. Not built: no synthetic workload drives the cores (the four cores built so far, the pool, admission, the retry policy and the coalescer, are driven by their own reference-model tests and through the engine). Chunk 13 changed no package here: the three-instance world is the engine's test package proxysim (the simulator fleet on the engine diagram). Chunk 14 added the Zipf weight table to internal/randdist. |
| Wire layer | neighbouring container | planned | internal/pgwire. Everything that knows Postgres: framing, both session state machines, the query-cycle tracker, the SQL lexer, the statement classifier with its courtesy reject list, the safe-shape recogniser that decides sharing, the error contract, the wire snapshot. The only product package allowed to import pgproto3. Its test packages pgwiretest, wireworld and clsworld run this code in the simulator. **So far:** Built in chunks 4 and 5 (internal/pgwire): every component drawn here except the codec boundary. Chunk 4: the framer, the hand-written message coding, both session machines, the SCRAM-SHA-256 functions, the two trackers, the startup FATAL replies, the wire snapshot, and the test packages pgwiretest and wireworld. Chunk 5: the SQL lexer, the reject list, the statement classifier, the safe-shape recogniser, the error table with its reply builders, and the test package clsworld. Chunk 6: the engine drives this code, and the client session machine takes every FATAL from the error table (three startup rows added). Not built: the codec boundary (no file in the package imports pgproto3; the reply builders code their messages by hand). Nothing produces outcomes yet. |
| Admission | neighbouring container | built (chunk 10) | internal/admission. Rate gate, per-tenant queues with two selectable queue rules, adaptive LIFO, a load gauge, a fair dispatcher (a share of the limit per tenant by weight, a tenant below its share served first, round robin), adaptive concurrency limit. |
| Pool | neighbouring container | built (chunk 7) | internal/pool. Hard-capped database connections opened on demand, a creation limiter, leases with two release policies, a check before reuse, the one breaker, the dirty-connection table, cancels. A deterministic core with no Postgres types and no I/O: every call takes the time and returns actions (dial, check, cancel, roll back, reset, close, refuse the queued requests), and it owns every pool deadline. While the instance drains it closes idle connections and opens none once nothing waits. Its tests check it against a reference model and with the fuzz target FuzzPoolOps. |
| Retry policy | neighbouring container | built (chunk 12) | internal/retry. A policy interface with two policies. Off is the default. PreForwardOnce grants a request at most one retry, only when nothing of it reached the database, outside a transaction, within an integer token budget: a tenth of a token per first attempt, one token per retry, a cap and a starting floor. A deterministic core with no Postgres types and no I/O: every call takes the time. Its tests check it against a reference model and with the fuzz target FuzzRetryOps. The test-only retry-everything policy is in its test package retrytest, which the binary does not link. |
| Coalescer | neighbouring container | built (chunk 11) | internal/coalesce. Identical statements share one database read: in auto mode those the wire layer marks shareable (they fit the safe shape and arrive outside a transaction), so never a write; in hinted mode those carrying the client's mark, whatever the statement. It never reads SQL. Strict joins by default: no request gets a read that was already running when it arrived; relaxed joins are selectable. A deterministic core with no Postgres types and no I/O: every call takes the time, and what the engine must do next comes back as notices. It holds no reply bytes; the engine does. Its tests check it against a reference model and with the fuzz target FuzzCoalesceOps. |
| Flushed CSV files | softwareSystem, external | built (chunk 3) | One directory per run on local disk: run.csv, metrics.csv, histograms.csv, schema version 1 (PLAN.md section 7.7; columns in docs/csv-schema.md). Same columns in every flush; every tenant has its own rows; run.csv is written last, so a run without it did not finish. Nothing has to be running to read them. |
| DuckDB (analysis tool) | softwareSystem, external | built (chunk 3) | The DuckDB command-line tool (version family 1.5.x), run after a run by scripts/csv-assert.sh, scripts/report.sh and scripts/bench.sh, and by hand. Reads the flushed files with read_csv and runs SQL over them. Never imported, linked or started by the proxy. |
| OpenTelemetry Collector | softwareSystem, external | built (chunk 15) | Receives the proxy's OTLP/HTTP push on port 4318, batches it and exposes the metrics on a Prometheus endpoint, port 8889. It adds no suffix to a name and turns the resource attributes into labels, so the instance id arrives as the instance label. It adds a sum series of value 0 to every histogram. Dev setup: docker-compose in deploy/obs-dev, image pinned by digest (make obs-up). |
| Prometheus | softwareSystem, external | built (chunk 15) | End of the production path. Scrapes the Collector every second in the dev setup and keeps its instance label; sees low-cardinality labels and the bounded tenant label only. Fleet totals are sums over the instance label, or maxima for a high-water mark. It can scrape an instance's /metrics directly instead, as the dev stack's Prometheus does; one Prometheus should use one route. |

## Relationships

| # | From | To | Status | What | How |
| --- | --- | --- | --- | --- | --- |
| 1 | Shell and binary | Collector | built | Creates it in the real process, attaches the JSON, Prometheus, (when obs.csv.dir is set) CSV and (when obs.otlp.endpoint is set) OTLP adapters, and publishes when the engine returns a publish action, once per interval and at the stop, and at once when a drain begins | Go |
| 2 | Collector | Snapshot conventions | built | Calls every source's Snapshot and mapping at each publish | Go |
| 3 | Collector | Instance snapshot | built | Assembles, sorts and publishes one; keeps the last | Go |
| 4 | Collector | Metric registry | built | Checks every emitted point against its declaration | Go |
| 5 | Collector | Detail gate | built | Folds tenants and drops histogram points when detail is off | Go |
| 6 | Snapshot conventions | Integer histogram | built | Histograms inside snapshots | Go |
| 7 | Snapshot conventions | Conservation check and gauge | built | Counters in a snapshot are checked for conservation; gauges keep their peak | Go |
| 8 | Detail gate | Integer histogram | built | A detail histogram wraps one when detail is on | Go |
| 9 | Instance snapshot | Integer histogram | built | Histogram points carry its bucket lists | Go |
| 10 | Collector | Health | built | Evaluates the rule table on its last snapshot | Go |
| 11 | Adapter interface | Collector | built | Is attached to it and receives each published snapshot; all an adapter can read | Go |
| 12 | Prometheus text exporter | Adapter interface | built | Implements the adapter interface | Go, interface implementation |
| 13 | JSON stats exporter | Adapter interface | built | Implements the adapter interface | Go, interface implementation |
| 14 | CSV flush adapter | Adapter interface | built | Implements the adapter interface | Go, interface implementation |
| 15 | Log-line exporter | Adapter interface | built | Implements the adapter interface | Go, interface implementation |
| 16 | OTLP push adapter core | Adapter interface | built | Implements the adapter interface | Go, interface implementation |
| 17 | Prometheus text exporter | Metric registry | built | Reads each metric's kind, unit and help text | Go |
| 18 | Log-line exporter | Metric registry | built | Reads which metrics are headline | Go |
| 19 | Shell and binary | Prometheus text exporter | built | Admin listener serves /metrics | HTTP |
| 20 | Shell and binary | JSON stats exporter | built | Admin listener serves /stats | HTTP |
| 21 | Shell and binary | Health | built | Admin listener serves /healthz; adds the rule listener (failed while the client listener is down; degraded while it is closed for a drain) | HTTP |
| 22 | CSV flush adapter | Flushed CSV files | built | Flushes rows at each publish and at the end of a run | Files, schema version 1 |
| 23 | End-to-end suite and load generator | CSV flush adapter | built | Turns the flush on for every run in both tiers; checks the final flush equals the snapshot (tier R: reads the binary's files back and runs the round-trip check on them). The load generator flushes its own snapshot through the bounded queue | Go test, Go |
| 24 | DuckDB (analysis tool) | Flushed CSV files | built | Reads the files directly | read_csv, SQL |
| 25 | End-to-end suite and load generator | SQL assertions and their runner | built | Runs the SQL assertions over the run directories of every scenario, both tiers | scripts/chaos.sh, scripts/csv-assert.sh |
| 26 | OTLP push runner | OpenTelemetry Collector | built | POSTs one snapshot per push interval, with a deadline and bounded retries; counts and drops when the Collector is down, slow or answers an error | OTLP/HTTP JSON |
| 27 | Prometheus | OpenTelemetry Collector | built | Scrapes the Collector's Prometheus endpoint, keeping its instance label | HTTP |
| 28 | Prometheus | Shell and binary | built | Can scrape /metrics directly instead (no Collector) | HTTP admin port |
| 29 | Fleet merge | Instance snapshot | built | Merges the snapshots of several instances into one | Go |
| 30 | Fleet merge | Metric registry | built | Reads each metric's merge rule | Go |
| 31 | Simulator harness | Snapshot and adapter test helpers | built | Scenario tests check that snapshots are plain and that every counter moves | Go test |
| 32 | Snapshot and adapter test helpers | Snapshot conventions | built | Checks a snapshot against the conventions | Go test |
| 33 | Simulator harness | Conservation check and gauge | built | The fake Postgres and the workload keep gauges with peaks and check conservation | Go |
| 34 | Simulator harness | Integer histogram | built | The workload records latencies in it; the world checks read its snapshots | Go |
| 35 | Simulator source mappings | Simulator harness | built | Reads the snapshots of the kernel, simnet, the fake Postgres (both of its snapshots) and the workload | Go |
| 36 | Simulator source mappings | Collector | built | Registers one source per simulator component, with its metric declarations | Go |
| 37 | Wire source mapping | Wire layer | built | Reads the wire snapshot | Go |
| 38 | Wire source mapping | Collector | built | Gives it one source for component wire, with its metric declarations | Go |
| 39 | Classifier source mapping | Wire layer | built | Reads the classifier, reply-builder and discard-until-Sync snapshots | Go |
| 40 | Classifier source mapping | Collector | built | Gives it one source for component classifier, with its metric declarations | Go |
| 41 | Engine source mapping | Engine | built | Reads the engine snapshot and the wire, classifier, reply, pool, admission, retry and coalescer snapshots the engine holds | Go |
| 42 | Engine source mapping | Shell and binary | built | Reads the shell's counters through a function the shell hands over | Go |
| 43 | Engine source mapping | Collector | built | Registers the engine source (shell metrics included) and the engine's wire, classifier, pool, admission, retry and coalescer sources | Go |
| 44 | Engine source mapping | Wire source mapping | built | Takes the wire source for the engine's wire snapshot | Go |
| 45 | Engine source mapping | Classifier source mapping | built | Takes the classifier source for the engine's classifier and reply snapshots | Go |
| 46 | Engine source mapping | Health | built | Supplies the rules database and draining | Go |
| 47 | Shell and binary | CSV flush adapter | built | The real process flushes through the bounded queue when obs.csv.dir is set | Go |
| 48 | Metric catalog and schema document | Simulator source mappings | built | Lists every metric it declares | Go |
| 49 | Metric catalog and schema document | Wire source mapping | built | Lists every metric it declares | Go |
| 50 | Metric catalog and schema document | Classifier source mapping | built | Lists every metric it declares | Go |
| 51 | Metric catalog and schema document | Engine source mapping | built | Lists every metric it declares | Go |
| 52 | Metric catalog and schema document | CSV flush adapter | built | Reads the column lists of the three files | Go |
| 53 | Metric catalog and schema document | Metric registry | built | Builds the full registry, the collector's own metrics included | Go |
| 54 | Scenario flush harness | Simulator harness | built | Runs a world scenario through the simulator driver; publishes from a timer on the virtual clock | Go |
| 55 | Scenario flush harness | Collector | built | Creates it, attaches the four adapters, publishes every 100 ms of virtual time (every 5 s and at the deadline check for a wire scenario) and at the end | Go |
| 56 | Scenario flush harness | Simulator source mappings | built | Takes the sources of the scenario's world | Go |
| 57 | Scenario flush harness | Wire layer | built | Builds and runs a wire scenario (wireworld) or a classifier scenario (clsworld) and checks it with the scenario's own assertions | Go |
| 58 | Scenario flush harness | Wire source mapping | built | Takes the wire source of the scenario's test proxy or test gateway | Go |
| 59 | Scenario flush harness | Classifier source mapping | built | Takes the classifier source of the scenario's test gateway | Go |
| 60 | End-to-end suite and load generator | Scenario flush harness | built | Tier S runs every scenario under it, with the engine's and the simulator's sources | Go test |
| 61 | Scenario flush harness | CSV flush adapter | built | Checks the final flush read back equals the final snapshot | Go |
| 62 | Scenario flush harness | Prometheus text exporter | built | Checks the text with the grammar checker | Go |
| 63 | Scenario flush harness | JSON stats exporter | built | Checks the document decodes to the final snapshot | Go |
| 64 | Scenario flush harness | SQL assertions and their runner | built | Its tests run the runner over the baseline runs and over planted bad runs | Go test |
| 65 | SQL assertions and their runner | DuckDB (analysis tool) | built | Runs the guard, the views and each assertion file | DuckDB CLI |
| 66 | SQL assertions and their runner | Flushed CSV files | built | Finds the run directories and checks the three headers | Bash |
| 67 | End-to-end suite and load generator | Collector | built | The load generator registers its own source (component loadgen), publishes once a second and at the end of the run | Go |
| 68 | Metric catalog and schema document | End-to-end suite and load generator | built | Lists every metric the load generator declares | Go |
| 69 | Operator client (mgctl) | JSON stats exporter | built | Decodes the /stats document back into a snapshot | Go |
| 70 | Story report | SQL assertions and their runner | built | Uses its guard and views, and runs each scenario's assertion files | Bash, SQL |
| 71 | Story report | DuckDB (analysis tool) | built | Runs the guard, the views, its section queries and every check | DuckDB CLI |
| 72 | Story report | Flushed CSV files | built | Finds the run directories and reads the three files of each | Bash, read_csv |
| 73 | Admission source mapping | Admission | built | Reads the admission snapshot | Go |
| 74 | Engine source mapping | Admission source mapping | built | Takes the admission source for the engine's admission snapshot | Go |
| 75 | Metric catalog and schema document | Admission source mapping | built | Lists every metric it declares | Go |
| 76 | Admission source mapping | Health | built | Supplies the rules admission and limit | Go |
| 77 | Pool source mapping | Pool | built | Reads the pool snapshot | Go |
| 78 | Engine source mapping | Pool source mapping | built | Takes the pool source for the engine's pool snapshot | Go |
| 79 | Metric catalog and schema document | Pool source mapping | built | Lists every metric it declares | Go |
| 80 | Pool source mapping | Health | built | Supplies the rule breaker | Go |
| 81 | Retry source mapping | Retry policy | built | Reads the retry snapshot | Go |
| 82 | Engine source mapping | Retry source mapping | built | Takes the retry source for the engine's retry snapshot | Go |
| 83 | Metric catalog and schema document | Retry source mapping | built | Lists every metric it declares | Go |
| 84 | Coalescer source mapping | Coalescer | built | Reads the coalescer snapshot | Go |
| 85 | Engine source mapping | Coalescer source mapping | built | Takes the coalescer source for the engine's coalescer snapshot | Go |
| 86 | Metric catalog and schema document | Coalescer source mapping | built | Lists every metric it declares | Go |
| 87 | Coalescer source mapping | Health | built | Supplies the rule coalescer | Go |
| 88 | Fleet settings source | Collector | built | Gives it one source for component fleet, with its metric declarations | Go |
| 89 | Metric catalog and schema document | Fleet settings source | built | Lists every metric it declares | Go |
| 90 | Configuration | Fleet settings source | built | Fills its struct from the loaded file: the fleet block and this instance's shares | Go |
| 91 | Shell and binary | Fleet settings source | built | The binary registers the source with the settings of the file it loaded | Go |
| 92 | End-to-end suite and load generator | Fleet settings source | built | The fleet scenarios register it for each instance | Go test |
| 93 | Process source | Collector | built | Gives it one source for component process, with its metric declarations; the shell registers it after the configured sources | Go |
| 94 | Metric catalog and schema document | Process source | built | Lists every metric it declares | Go |
| 95 | Process source | Health | built | Supplies the rule process, which the binary adds to its rule table | Go |
| 96 | Benchmark report | DuckDB (analysis tool) | built | Runs the views with each check and table file, under a memory limit | DuckDB CLI |
| 97 | Benchmark report | Flushed CSV files | built | Reads the flushed files of every run of a campaign, the gateway's and the load generator's | read_csv |
| 98 | Benchmark report | End-to-end suite and load generator | built | make bench builds the gateway, the load generator and the benchmark driver, and runs the driver to write the campaign | Bash, go build, Process |
| 99 | OTLP push runner | OTLP push adapter core | built | Wraps the core and passes Export to it; its goroutine takes the core's next action, encodes with it and reports each result | Go |
| 100 | OTLP push runner | Adapter interface | built | Is the adapter value the shell attaches, under the name otlp | Go, interface implementation |
| 101 | OTLP push adapter core | Prometheus text exporter | built | Uses its folder for the tenant slots, the fold and the re-bucketing; each series comes with its family name, kind and help text | Go |
| 102 | Collector | OTLP push adapter core | built | Reads its push counters at each publish and emits them as component obs; the runner hands them on | Go |
| 103 | Chain check | End-to-end suite and load generator | built | Runs TestObsChain, which starts the binary, the Postgres and the tenants' clients, and holds the comparator | go test |
| 104 | Chain check | OpenTelemetry Collector | built | Starts one from deploy/obs-dev's files on free ports, validates its config, stops and pauses it mid-run | docker compose |
| 105 | Chain check | Prometheus | built | Starts one beside the Collector; reads the final series over its HTTP API | docker compose, HTTP |
| 106 | Chain check | DuckDB (analysis tool) | built | Reads the final flush of each run with its three SQL files | DuckDB CLI |
| 107 | Chain check | Flushed CSV files | built | The reference: the flushed files of the same runs | read_csv |
| 108 | Chain check | Fleet merge | built | The fleet totals in Prometheus must equal its merge of the three instances | Go test |
| 109 | End-to-end suite and load generator | OTLP push adapter core | built | Tier S attaches the core to simulator runs with eight scripted receivers and requires the data path's digests unchanged; tier R runs the binary against failing receivers | Go test |
| 110 | Admission head-to-head table | DuckDB (analysis tool) | built | Runs its one query | DuckDB CLI |
| 111 | Admission head-to-head table | Flushed CSV files | built | Reads the flushed runs of every arm and load | read_csv |
| 112 | Admission head-to-head table | End-to-end suite and load generator | built | --run and --check run the head-to-head scenarios into a run directory | go test |
