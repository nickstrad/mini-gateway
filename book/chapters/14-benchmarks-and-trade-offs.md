# 14. How much to trust these numbers

Every chapter up to this one has quoted numbers: connections saved, database reads coalesced, quiet-tenant tail latency under a flooder, requests cut during a rolling restart. Most of those numbers came from a single-threaded deterministic simulator or a single run against a local Postgres container. Neither tells a working programmer how much weight a number deserves when the proxy runs on real sockets and a real kernel.

This chapter is the trade-offs write-up for `mini-gateway`'s benchmarks. It explains what the benchmark harness measures, what it gives up by running on one shared 4-vCPU virtual machine, what every headline number came out to—including the claims that showed no difference, the one gauge that came out against us, and the arms that were not measured—and how much trust each number earns. Every figure here comes from the committed evidence pack ([`agent_work/chunks/c14-bench/evidence/EVIDENCE.md`](../../agent_work/chunks/c14-bench/evidence/EVIDENCE.md) and [`EVIDENCE.csv`](../../agent_work/chunks/c14-bench/evidence/EVIDENCE.csv)), produced by DuckDB SQL from the committed 264-run campaign archive ([`agent_work/chunks/c14-bench/campaign/main.tar.gz`](../../agent_work/chunks/c14-bench/campaign/main.tar.gz)) and carried exact-count runs from earlier chapters.

---

## The method: Apollo-lite on one shared VM

Dedicated benchmark rigs isolate the load generator, the system under test, and the database on separate bare-metal hosts, collect hardware performance counters, and repeat each test hundreds of times to detect small regressions. This project has one shared 4-vCPU VM (7 GB of memory) and no hardware performance counters. Rather than pretending a single noisy run is proof, the harness adopts a stripped-down method—"Apollo-lite"—built around three gates: is the run valid, do interleaved repeats agree within the machine's noise floor, and did the candidate move beyond a margin declared before the campaign began?

| Part | What this harness does |
| --- | --- |
| **What Apollo-lite keeps** | A fail-closed run-validity gate; interleaved repetitions with spread and worst-window reporting; margins committed in git before the campaign; an explicit `inconclusive` verdict when the noise floor drowns the margin; a freshly seeded Postgres 17 instance and fresh gateway process per run; an A/A noise floor measured per benchmark and metric; open-loop load generation (with the closed-loop storm labelled as such). |
| **What it gives up** | Separate, dedicated hosts for generator, proxy, and database; hundreds of runs per arm; distribution-distance statistics; formal confidence intervals; hardware performance counters; kernel-level isolation from a noisy host (including attributing `irq`/`softirq` time to foreign work). |
| **What that costs** | Effects of a few percent cannot be claimed at all—if a margin is at or below twice the A/A floor, the verdict is `inconclusive`. Every latency percentile carries this VM's scheduling noise. Generator, proxy, and Postgres compete for the same four cores, and DuckDB reporting runs over a reduced archive (193 MB) rather than the raw 3.9 GB of per-second CSVs. |

Because exact counts do not move with CPU scheduling noise, the evidence hierarchy is deliberate: **exact counts** (from the deterministic simulator and from real Postgres `pg_stat_activity` / `pg_stat_statements` and gateway counters) are the primary headlines, and **timed latency ratios** come second, always printed beside the A/A noise floor of the machine that produced them.

### Open-loop load, calibration, and the A/A noise floor

An **open-loop** load generator schedules every request's intended send time in advance and measures latency from that intended time, never slowing down when the server stalls. A **closed-loop** generator waits for a reply before sending the next request, which hides queueing behind a lower send rate. [`cmd/loadgen`](../../cmd/loadgen/main.go) and [`internal/loadgen`](../../internal/loadgen/plan.go) drive six profiles:

```go
// Supported load profiles.
const (
	ProfileSimple Profile = iota
	ProfileErrors
	ProfileFanIn
	ProfileZipf
	ProfileNoisy
	ProfileStorm
	profileCount
)
```

Five profiles (`simple`, `errors`, `fan-in`, `zipf`, `noisy`) run open loop. `ProfileZipf` draws keys from a precomputed integer cumulative weight table (`ZipfTable` in [`internal/loadgen/shape.go`](../../internal/loadgen/shape.go), built from `internal/randdist.ZipfWeights`) so key skew is deterministic and free of floating-point drift. `ProfileNoisy` maps every slot of a one-second cycle to a tenant with its own rate and `pg_sleep` duration (`NoisySchedule`). `ProfileStorm` disconnects, reconnects (with or without client TLS and SCRAM authentication), and runs one statement per connection per cycle; a reconnection storm is closed loop by nature and is labelled `closed_loop=true` in the manifest so open-loop rate and late-send rules do not apply to it.

Before the campaign runs any benchmark—and again after the last run—the driver (`test/bench/benchrun`) runs **calibration** (`internal/loadgen/calibrate.go`): 3-second open-loop steps scaled by `1.25×` until a step fails (rate or late sends beyond 2%, non-OK replies above 2%, or p99 past its bound, with one retry of a failed step to ride out a single host hiccup). Every load scenario expresses its target rate as a fraction of that calibrated capacity so results describe a load level rather than a raw throughput claim. In the main campaign, `kv` point reads calibrated at **4,651/s** at both start and end (0.0% drift; geometric steps landed on the same step), and the 20 ms `pg_sleep` view calibrated at **590/s** at both start and end (0.0% drift). Those throughput numbers are marked **inconclusive** in the evidence pack: they are single-run measurements on a shared VM used only as a scale.

An **A/A run** pits the baseline arm against an identical copy of itself under the same interleaved schedule. The **A/A floor** `F` is the absolute difference between the baseline arm's median across valid runs and its A/A copy's median. On this VM, a pilot of 10 interleaved runs per arm measured A/A floors from 0.0% to 15.3% of the baseline (much smaller than an earlier single-run lease-wait floor of 109%, because each benchmark value is a median across runs of per-run window medians—though individual runs still spread widely). One margin in [`test/analysis/bench/margins.csv`](../../test/analysis/bench/margins.csv) (`b4` p50, 35%) was set from that pilot so it stood above twice the 15.3% pilot floor, and `margins.csv` was committed (`f74c462`) *before* the main campaign's first run.

### How a campaign runs and fails closed

[`scripts/bench.sh`](../../scripts/bench.sh) runs the full pipeline:

1. **Exclusive lock and margin provenance.** It holds an exclusive `flock` on `/tmp/mini-gateway-bench.lock` so two campaigns never share the host. For `BENCH_PHASE=main`, it refuses to start unless `test/analysis/bench/margins.csv` is tracked and unmodified in git, recording that commit SHA in every row of `bench.csv`.
2. **Fresh Postgres and foreign-CPU guard.** `test/bench/benchrun` starts its own `postgres:17` container (`max_connections=200`, `shared_buffers=32MB`, `ssl=on`, SCRAM, `pg_stat_statements`) and connects to its Docker bridge IP rather than `127.0.0.1` (avoiding `docker-proxy` overhead). Between runs it truncates and re-seeds the 1,000-row `kv` table, resets `pg_stat_statements` and `pg_stat`, runs `CHECKPOINT`, and starts a fresh gateway process. Before starting a run, it samples `/proc/stat` minus its own processes and the Postgres container's cgroup v2 `cpu.stat`, waiting until foreign CPU averages at most 500 millicores over 10 seconds.
3. **Interleaved runs and process metrics.** Arms are interleaved per repetition using a seeded permutation so slow periods on the host do not fall on one arm alone. Both the load generator and the gateway flush snapshots to CSV every second—including the new `process` component ([`internal/shell/procsrc/procsrc.go`](../../internal/shell/procsrc/procsrc.go)), which exports `goroutines`, `heap_inuse_bytes`, `open_fds`, `fd_limit`, and their high-water peaks alongside a degraded health rule at 90% of the open-file limit.
4. **Archive reduction and DuckDB SQL gates.** Because 264 raw runs produce 3.9 GB of CSV (too large for DuckDB in 7 GB of RAM), `scripts/bench-archive.sh` reduces the campaign to 193 MB (13 MB compressed) without changing any report output, and `scripts/bench.sh` runs DuckDB capped at 2 GB and 2 threads.

Every SQL gate under `test/analysis/bench/sql/` fails closed: missing CSVs, missing required counters or histograms, unknown config values, non-boolean `closed_loop`, tampered external margin files ([`scripts/bench-provenance.sh`](../../scripts/bench-provenance.sh)), or an empty manifest all produce violation rows and fail the report. Per run, [`01-validity.sql`](../../test/analysis/bench/sql/01-validity.sql) drops any run whose achieved rate or late sends breach 2%, whose counters fail conservation, whose intended config did not take effect on the first gateway flush, whose foreign CPU exceeded 500 mc average or 1,500 mc in any 10 s window, whose gateway restarted, or whose load tool recorded any clamped latency sample outside `[1 µs, 60 s]`.

The verdict view in [`test/analysis/bench/sql/views.sql`](../../test/analysis/bench/sql/views.sql) decides each timed comparison in one `CASE` expression:

```sql
  CASE
    WHEN coalesce(x.runs_valid, 0) < m.min_valid_runs
      OR coalesce(y.runs_valid, 0) < m.min_valid_runs
      OR coalesce(a.runs_valid, 0) < m.min_valid_runs
      THEN 'invalid'
    WHEN NOT plant_on('ignore-floor')
      AND m.margin_ratio * x.med <= 2 * abs(a.med - x.med) THEN 'inconclusive'
    WHEN abs(y.med - x.med) < m.margin_ratio * x.med THEN 'no difference'
    WHEN m.direction = 'higher' AND y.med > x.med THEN 'in our favour'
    WHEN m.direction = 'lower' AND y.med < x.med THEN 'in our favour'
    WHEN m.direction = 'not-higher' AND y.med < x.med THEN 'in our favour'
    ELSE 'against'
  END AS verdict
```

Notice the order of checks: too few valid runs yields `invalid` (failing the script); a margin at or below twice the A/A floor yields `inconclusive`; a difference smaller than the declared margin yields `no difference`; only a difference beyond the margin resolves to `in our favour` or `against`. In the main campaign (264 runs across `b1`–`b5`, 12 reps per arm, 79 minutes of runs, one-minute host load 2.59 at setup, mean foreign CPU 60 mc, worst 10 s window 336 mc), **263 runs were valid** and **1 was invalid** (`b2h/strict` rep 4: 44 late sends, achieved 1,706.6/s of 2,000/s). Because 11 of 12 runs remained valid (above the declared minimum of 10), every benchmark arm produced a verdict.

---

## What the campaign found

### Headline 1: 500 clients through a pool of 16 (`b1`)

With 500 clients across 4 tenants running open-loop `kv` point reads at 279/s (6% of calibrated 4,651/s, client TLS off, pool 16, Postgres `max_connections=200`), the direct arm connected **196** clients, refused **304** at connect (`53300`), and peaked at **196** Postgres backends on all 12 runs (spread 0). Why 196 instead of 197? Postgres reserves 3 of 200 slots for superusers, and the benchmark driver opens one superuser connection before the load starts to sample `pg_stat_activity` every 100 ms; the single-run tier R test without that sampler connects 197 and refuses 303.

Through `mini-gateway`, all **500** clients connected with **0** connect refusals on all 12 runs, using a median peak of **7** Postgres backends (min-max 5..10; `proxy-aa` median 8, min-max 6..9), well below the pool cap of 16. That gives a derived ratio of **31.25** clients per pool slot (`500 ÷ 16`). The specification's "19×" and "~15×" numbers are carried in the evidence pack as kind `model`, not measurements of this project. Goodput was **279/s** in both arms (min-max 278..279 in all three arms, ratio **1.0**, A/A floor **0**, margin 5% not-higher, verdict **no difference**).

### Headline 2: hot-key burst (`b2h`) and Zipf reads (`b2z`)

**[Count the reads that reached Postgres](https://github.com/nickstrad/mini-gateway/blob/main/book/visuals.github.md#14-benchmarks-and-trade-offs)**

For the `b2h` workload, follow the same 300 requests through each configuration. Strict varied across 11 valid runs. The other counts held across 12 runs each.

<!-- draw-visual: ../diagrams/14-benchmarks-and-trade-offs.mmd -->
```text
┌────────────┐   ┌───────┐   ┌────────────┐
│300 requests├──►│  Off  ├──►│ 300 reads  │
└──────┬─────┘   └───────┘   └────────────┘
       │
       │         ┌───────┐   ┌────────────┐
       ├────────►│ Strict├──►│6 to 8 reads│
       │         └───────┘   └────────────┘
       │
       │         ┌───────┐   ┌────────────┐
       └────────►│Relaxed├──►│  4 reads   │
                 └───────┘   └────────────┘
```

Coalescing split into two sharply different stories—one exact count in our favour (with a shape caveat) and one latency claim that did not show up at open-loop load.

In `b2h`, 300 identical reads of a 200 ms `pg_sleep(0.2)` view ran over 100 connections (open loop at declared 2,000/s, pool 16, client TLS off, relaxed queue `interval=5s`, `target=1s`, `limit.threshold=2.5s`). Because a Postgres connection holds one statement at a time, 300 reads over 100 connections arrive as **three waves of 100**, not [Chapter 11](11-coalescer.md)'s single burst of 1,000 clients. With coalescing `off`, Postgres executed **300** reads on every one of 12 runs (spread 0). With `relaxed` joins, Postgres executed **4** reads on every one of 12 runs (spread 0). With `strict` joins (11 valid runs), Postgres executed a median of **8** reads (min-max 6..8, spread 2). Chapter 11's `≤ 2` strict / `1` relaxed bound belongs to the single-burst shape (1,000 clients sending one read each), which re-measured as `1,000 / 1 / 1` in one Postgres 17 tier R run (`h2.tierr14.hot.*`).

In `b2z`, 100 connections ran Zipf reads against a 10 ms `pg_sleep(0.01)` view at 558/s open loop (12% of calibrated 4,651/s, pool 16, client TLS off, 12 valid runs per arm). The read counts were exact: `off` sent **100.0%** of answered reads to Postgres (median 8,202 reads), `strict` sent **89.5%** (`894,903 ppm`, median 7,382 reads — 10.5% shared; `strict-aa` 89.6%), and `relaxed` sent **78.1%** (`781,364 ppm`, median 6,462 reads — 21.9% shared). On latency, **all four comparisons came out `no difference`**:

- `off` vs `strict` p50: **11.99 ms** vs **12.76 ms** (`off` was 6% faster; A/A floor **0.21 ms** / 1.7%; margin 25% higher; **no difference**).
- `off` vs `strict` p99: **31.1 ms** vs **34.1 ms** (`off` was 9% faster; A/A floor **1.34 ms** / 3.9%; margin 50% higher; **no difference**).
- `relaxed` vs `strict` p50: **11.91 ms** vs **12.76 ms** (7% below `strict`; A/A floor **0.21 ms**; margin 10% lower; **no difference**).
- `relaxed` vs `strict` p99: **28.6 ms** vs **34.1 ms** (16% below `strict`; A/A floor **1.34 ms**; margin 25% lower; **no difference**).

At 12% of calibrated capacity open loop, the database was not saturated enough for a 10.5%–21.9% read reduction to beat the coalescer's coordination overhead. The claim that coalescing lowers Zipf latency is **not shown** under these conditions. Chapter 11's larger read savings (59% strict, 63% relaxed) and lower p99s (`305 / 196 / 171 ms`) came from a single closed-loop tier R run at higher concurrency with no A/A floor; those latency rows are marked **inconclusive**.

### Headline 3: noisy neighbour and shed attribution (`b3`)

Two tenants shared 64 connections and an 8-connection pool at a declared open-loop rate of 820/s (flooder `pg_sleep(0.02)`, quiet tenant `pg_sleep(0.01)`, client TLS off, 3 s windows, 12 valid runs per arm). To compare the full admission stack against an unprotected FIFO queue in the same kind of process, `b3` runs `test/bench/gwarm` (a test-only binary that zeroes `Admission` and `Limit` for the `fifo` arm).

Every arm answered **300 of 300** quiet-tenant requests on every run (spread 0). The `fifo` arm refused **0** requests and drove the quiet tenant's p99 to a median of **105.9 ms** (range 95.2..135.8 ms, worst window 167.8 ms). Both full-stack CoDel rules held the quiet tenant's p99 nearly three times lower and beat the declared 2× margin:

- `fifo / full-timeout`: **2.815×** (105.9 ms vs **37.6 ms**, range 27.0..68.8 ms, worst window 76.5 ms; A/A floor **5.41 ms** / 14.4%; margin 2×; verdict **in our favour**).
- `fifo / full-control-law`: **2.899×** (105.9 ms vs **36.5 ms**, range 28.2..46.4 ms, worst window 78.6 ms; A/A floor **3.77 ms** / 10.3%; margin 2×; verdict **in our favour**).
- Shed attribution: **100%** (`1,000,000 ppm`, spread 0) of refusals went to the flooder in every valid full-stack run (median **6,800** refusals under `timeout`, **6,474** under `control-law`; verdict **exact**).

The recorded `b3/full-control-law` runs predate a correction to when the `control-law` rule inspects the queue head. In all 12 runs the quiet tenant had 0 sheds and 300 of 300 requests succeeded, so the rule never dropped on the quiet tenant's queue. Because the correction slightly changes when the rule drops on the flooder's queue and the flooder shares the database connections, quiet-tenant latency after the correction was not measured. The recorded 2.899× ratio therefore measures the earlier behaviour, and the campaign was not re-run; against a 2× margin and a 10.3% A/A noise floor, a shift large enough to bring the ratio under 2× is not expected.

### Client TLS on vs off (`b4`, `b4s`) — and the unmeasured database leg

Client-leg TLS (`ECDSA P-256`, `client_tls.mode=require` vs `off`, pool 16, 12 valid runs per arm) was measured in two shapes:

- **Steady persistent connections (`b4`):** 32 connections, 4 tenants, open loop at 1,162/s (25% of calibrated 4,651/s, `kv` point reads). Median statement latency moved by **−0.03 ms** (1.34 ms vs 1.37 ms; A/A floor **0.12 ms** / 9.1%; margin 35% not-higher) and p99 moved by **−3.18 ms** (23.4 ms vs 26.5 ms; A/A floor **3.96 ms** / 14.9%; margin 50% not-higher). Both verdicts: **no difference** — per-statement client TLS cost is smaller than this machine's noise floor.
- **Reconnection storm (`b4s`, closed loop):** 100 connections reconnecting and running one `kv` read per cycle (declared 66/s). Median reconnect + first statement rose by **+54.0 ms** (+32%, from 168.3 ms to 222.3 ms; A/A floor **0 ms** / 0.0%; margin 50% not-higher), and p99 rose by **+98.6 ms** (+45%, from 217.1 ms to 315.6 ms; A/A floor **5.77 ms** / 2.7%; margin 100% not-higher). Both verdicts: **no difference** against the declared margins, though the raw difference shows client TLS adding about a third to a 100-connection reconnect storm on this VM.
- **Database-leg TLS (`backend_tls`):** **not measured** (`tls.db_leg.not_measured`). The campaign budget went to the client leg; these numbers say nothing about TLS between `mini-gateway` and Postgres.

### Sustained 10× overload (`b5`), the queue gauge defect, observability, and fleet

In `b5`, 512 connections drove 5,900/s open loop (10× calibrated 590/s) for 45 seconds against a 20 ms `pg_sleep` view (pool 16, `coalesce.mode=off`, client TLS off, 12 valid runs). Each run answered a median of **30,280** requests and refused **235,220**. Every level gauge stayed flat across the one-third, two-thirds, and end points: goroutines **1,063 / 1,063 / 1,063** (step 0, tolerance 32), open FDs **539 / 539 / 539** (step 0, tolerance 16), clients connected **512**, open DB connections **16**, admission tenant/fair/active counts **4**, coalescer table **0**, and heap in-use last step median **12.8 MB** (tolerance 25.1 MB). After the idle period, goroutines settled at **39** against **7** before load (+32, within tolerance `2 × pool + 16 = 48`).

One row came out **against**: while the admission queue's own `queued_peak` held at **256 of 256** on all 12 runs (`no difference`), the engine's `requests_queued_peak` read **257 of 256** on all 12 runs (**against**). The same +1 appeared in the short tier R overload test (**33 of 32**, **against**). The cause was an ordering bug in [`internal/proxy/lease.go`](../../internal/proxy/lease.go): when a push to a full queue evicted the oldest request, the engine incremented `Queued` before calling `queueTouched()` to shed the evicted request, so the peak gauge briefly recorded `capacity + 1` even though the queue ring never held more than `capacity`. `lease.go` was fixed so `queueTouched()` runs before `Queued.Add(1)`. Re-running the short tier R 10× overload test (4 pool connections, 2,000/s over 64 TLS connections for 12 s, queue capacity 32) after the fix gave **32 of 32** on both gauges (`tierr.overload.engine_queued_peak_after_fix`, verdict **no difference**, 24,004 received, 1,705 completed, 22,299 shed, goroutines returning from 144 to 16 against baseline 12 within 209 ms). The recorded main campaign archive was kept untouched as measured rather than re-run, and `09-overload.sql` restricts its historical +1 allowance strictly to the two pre-fix recorded archives by campaign name, start timestamp, and margins commit.

Two other sets sit beside the main campaign:

- **Observability acceptance (tier R, 1 run each):** A reader over `/stats` ([`test/e2e/c14_culprit.go`](../../test/e2e/c14_culprit.go)) and the same rule in DuckDB SQL over flushed CSVs ([`test/analysis/tierr-obs-acceptance/culprit.sql`](../../test/analysis/tierr-obs-acceptance/culprit.sql)) named `database` when a test TCP relay added 25 ms per reply chunk (statement p50 27.39 ms, queue wait p50 1 µs), `none` at 0 ms delay (statement p50 0.82 ms), and `queue` under overload (1,436 sheds of 2,356 requests). Stopping a dedicated Postgres container with `docker stop` (526 ms) turned `/healthz` degraded in **171 ms** (`obs.degraded.time_to_degraded`, measured/derived ratio 0.18 against the `926 ms + 500 ms` bound, because Postgres closes sockets before `docker stop` returns; `docker pause` was not measured because paused sockets fail only at the 30 s statement deadline).
- **Three-instance fleet:** **No three-instance benchmark arm was run** (`fleet.bench.three_instance_arm.not_measured`, verdict **not measured**). Fleet evidence stays carried from [Chapter 13](13-fleet-and-drain.md)'s deterministic tier S scenarios (3 seeds: storm peak **24/24** vs undivided 72; post-kill goodput **58%**; rolling restart **0** cuts with drain vs **5–7** without) and single-run tier R tests against three live processes (**24/24** storm peak, **0** mid-answer cuts on rolling restart with drain vs **16** without).

---

## Confidence per headline

Every headline in the evidence pack sits in the table below with its kind, its A/A noise floor (for timed numbers), what would have to be true for it to be wrong, and the confidence it deserves.

| Headline / claim | Measured result, condition, and verdict | Kind | A/A floor | What would have to be true for it to be wrong | Confidence |
| --- | --- | --- | --- | --- | --- |
| **H1: 500 clients, direct vs proxy (`b1`)** | Direct: **196** connected, **304** refused, **196** backends (spread 0). Proxy: **500** connected, **0** refused, **7** backends peak (5..10, pool 16). 12/12 valid. Verdict: **exact**. | `measured-real-exact` | n/a | Postgres `pg_stat_activity` sampler (100 ms) missed a transient peak above pool 16, or the gateway silently dropped a client. | **High** for connected/refused (zero spread across 12 runs); **medium** for exact backend peak value (varies 5..10, always ≤ 16). |
| **H1: clients per pool slot (`h1.clients_per_pool`)** | **31.25** (`500 ÷ 16`). Verdict: **exact**. (Spec's **19×** and **~15×** are `model`, not measured here.) | `derived` (`model` for 19× / ~15×) | n/a | Either 500 connected or pool cap 16 were wrong. | **High** (derived from two exact counts); **none** for model figures as measurements. |
| **H1: goodput (`b1`)** | Ratio **1.0** (279/s vs 279/s, 278..279 all arms, 12/12 valid, margin 5% not-higher). Verdict: **no difference**. | `measured-real-timed` | **0/s** (0.0%) | Host noise or 4-core contention shifted one arm past 5%. | **Medium** (flat at open-loop target rate on one shared VM). |
| **H2: hot-key burst (`b2h`, 3 waves)** | 300 reads over 100 conns: off **300** (12/12), relaxed **4** (12/12), strict **8** (6..8, 11/12). Verdict: **exact**. (1-burst 1,000-client shape: tier S `1000/2/1`, tier R 1 run `1000/1/1`.) | `measured-real-exact` | n/a | `pg_stat_statements` missed a completed call (cancelled calls are excluded), or waves differed from 3×100. | **High** for off/relaxed (zero spread) and simulator 1-burst; **medium** for strict's exact count (varies 6..8). |
| **H2: Zipf read share (`b2z`)** | Open loop 558/s: off **100.0%**, strict **89.5%** (87.2%..90.5%), relaxed **78.1%** (75.1%..78.6%), 12/12 valid. Verdict: **exact**. | `measured-real-exact` | n/a | `pg_stat_statements` or gateway counters miscounted completed reads. | **High** for order/direction; **medium** for exact share (varies ~3% across runs with arrival timing). |
| **H2: Zipf latency (`b2z`)** | Off vs strict: p50 **11.99** vs **12.76 ms**, p99 **31.1** vs **34.1 ms**. Relaxed vs strict: p50 **11.91 ms**, p99 **28.6 ms**. 12/12 valid. Verdict: **no difference** (all four). | `measured-real-timed` | p50 **0.21 ms** (1.7%); p99 **1.34 ms** (3.9%) | Host noise exceeded the declared margins (10%–50%) or core contention biased one arm. | **Medium at best** — and the result is **no difference**: latency gain is **not shown** at 12% open-loop load. |
| **H3: quiet-tenant p99 (`b3`)** | `fifo / full-timeout` **2.815×** (105.9 vs 37.6 ms); `fifo / full-control-law` **2.899×** (105.9 vs 36.5 ms). 12/12 valid, margin 2×. Verdict: **in our favour**. | `measured-real-timed` | timeout **5.41 ms** (14.4%); control-law **3.77 ms** (10.3%) | Host noise exceeded 2×, or `gwarm` differed materially from the shipped binary, or generator/proxy core contention changed arms asymmetrically. | **Medium at best** (interleaved ratio on a shared 4-core VM, well above a 10%–14% floor; carried single tier R runs are **low / inconclusive**). |
| **H3: shed attribution (`b3`)** | Flooder took **100%** (`1,000,000 ppm`) of refusals (6,800 timeout; 6,474 control-law); quiet tenant **300/300** ok on all 12 runs. Verdict: **exact**. | `measured-real-exact` | n/a | Load tool mislabelled tenant outcomes or refused quiet work without counting it. | **High** (exact conservation and zero spread across all 12 runs; **high** in the simulator). |
| **TLS: client leg steady (`b4`)** | 32 conns, 1,162/s, ECDSA P-256: p50 **−0.03 ms**, p99 **−3.18 ms** (margins 35% / 50%). 12/12 valid. Verdict: **no difference**. | `measured-real-timed` | p50 **0.12 ms** (9.1%); p99 **3.96 ms** (14.9%) | Shared-VM noise hid a real per-statement TLS cost smaller than 35% / 50%. | **Medium at best** (rules out large regressions; cannot resolve single-digit-percent cost). |
| **TLS: client leg reconnect storm (`b4s`)** | 100 conns closed loop: p50 **+54.0 ms** (+32%, margin 50%), p99 **+98.6 ms** (+45%, margin 100%). 12/12 valid. Verdict: **no difference**. | `measured-real-timed` | p50 **0 ms** (0.0%); p99 **5.77 ms** (2.7%) | Closed-loop storm pacing or 4-core handshake contention skewed the ratio. | **Medium at best** (closed loop; shows ~32%–45% cost, inside the declared margins). |
| **TLS: database leg** | None (`tls.db_leg.not_measured`). Verdict: **not measured**. | `not-measured` | n/a | Everything — no data exists here. | **None** (not measured). |
| **10× overload levels (`b5`)** | 5,900/s for 45 s, 12/12 valid: goroutines 1,063 flat, FDs 539 flat, heap step 12.8 MB, after-load +32 goroutines; admission peak **256/256** (**no difference**). | `measured-real-exact` (heap `timed`) | n/a | A leak slower than 45 s could show, or idle pool goroutines masked a leak of the same size. | **Medium** for leak absence over 45 s; **high** for admission queue cap (256/256 every run). |
| **10× overload engine queue gauge (`b5` & tier R)** | Recorded `b5`: **257/256** (**against**, pre-fix). Pre-fix tier R: **33/32** (**against**). Post-fix tier R (1 run): **32/32** (**no difference**). | `measured-real-exact` | n/a | Engine counter missed an eviction path other than the one tested. | **High** (exact gauge; defect confirmed before fix, resolved in post-fix tier R run; main campaign not re-run). |
| **Observability acceptance (`obs.*`)** | 25 ms relay → `database`, 0 ms → `none`, overload → `queue`; `docker stop` degraded in **171 ms** (bound 1,426 ms). 1 run each. | `measured-real-exact` / `timed` | n/a | A delay below the reader's 10 ms floor, or a silent drop (`docker pause`) instead of refused connections. | **High** for culprit rules on this shape; **medium** for time-to-degraded (one run, refused-connection path only). |
| **Three-instance fleet (`fleet.*`)** | No benchmark arm (**not measured**). Carried tier S (3 seeds) & tier R (1 run): storm **24/24**, drain cuts **0**. | `not-measured` (bench) / `simulated` & `measured-real-exact` | n/a | Real multi-host network delays or slow client re-homing change goodput recovery. | **None** for multi-instance benchmarks; **high** for carried exact counts in simulator and single tier R runs. |
| **Calibration throughput (`calib.*`)** | `kv` **4,651/s** (start & end), 20 ms view **590/s** (start & end), drift **0.0%**. Verdict: **inconclusive**. | `measured-real-timed` | n/a | Host load changed between runs (an earlier busy-host calibration gave 1,220/s). | **Low** — machine-specific; used only to scale scenarios, never as a headline. |

---

## How it is tested and how to reproduce or raise confidence

### Unit, SQL, and script verification

The load generator's open-loop, closed-loop, Zipf, and calibration guarantees are proved in [`internal/loadgen/shape_test.go`](../../internal/loadgen/shape_test.go) and [`internal/loadgen/calibrate_test.go`](../../internal/loadgen/calibrate_test.go):

```sh
$ go test -count=1 -timeout 2m -v -run '^(TestEveryOpenLoopProfileShowsABlockedSendInLatencyAndNotInLatencyFromSend|TestTheStormIsClosedLoopAndMeasuresFromTheCycleStart|TestCalibrationFindsTheServersCapacityWithinOneStep|TestTheZipfTableSharesAreExactAgainstTheDeclaredExponent)$' ./internal/loadgen
=== RUN   TestCalibrationFindsTheServersCapacityWithinOneStep
--- PASS: TestCalibrationFindsTheServersCapacityWithinOneStep (0.08s)
=== RUN   TestTheZipfTableSharesAreExactAgainstTheDeclaredExponent
--- PASS: TestTheZipfTableSharesAreExactAgainstTheDeclaredExponent (0.00s)
=== RUN   TestEveryOpenLoopProfileShowsABlockedSendInLatencyAndNotInLatencyFromSend
--- PASS: TestEveryOpenLoopProfileShowsABlockedSendInLatencyAndNotInLatencyFromSend (0.18s)
=== RUN   TestTheStormIsClosedLoopAndMeasuresFromTheCycleStart
--- PASS: TestTheStormIsClosedLoopAndMeasuresFromTheCycleStart (0.00s)
PASS
ok  	github.com/nickstrad/mini-gateway/internal/loadgen	0.266s
```

The DuckDB report and validity queries are tested against a recorded fixture campaign in [`test/analysis/bench/bench_test.go`](../../test/analysis/bench/bench_test.go), including planted mutations that prove every gate fails when a run is throttled, foreign CPU breaches its bound, a config fails to take effect, the A/A floor drowns the margin, or a required metric/histogram disappears:

```sh
$ go test -count=1 -timeout 5m -v -run '^(TestAnAAPairGivesNoDifference|TestAPlantedDifferenceAboveTheMarginIsFound|TestADifferenceBelowTheFloorIsInconclusiveAndTheFloorCanaryMissesIt|TestAThrottledRunIsRejectedAndTheLateCanaryMissesIt|TestALoadBoundBreachIsRejected|TestAConfigurationThatDidNotTakeEffectIsRejected)$' ./test/analysis/bench
=== RUN   TestAnAAPairGivesNoDifference
...
--- PASS: TestAnAAPairGivesNoDifference (7.33s)
--- PASS: TestALoadBoundBreachIsRejected (12.01s)
--- PASS: TestADifferenceBelowTheFloorIsInconclusiveAndTheFloorCanaryMissesIt (14.29s)
--- PASS: TestAConfigurationThatDidNotTakeEffectIsRejected (18.20s)
--- PASS: TestAPlantedDifferenceAboveTheMarginIsFound (12.41s)
--- PASS: TestAThrottledRunIsRejectedAndTheLateCanaryMissesIt (23.54s)
PASS
ok  	github.com/nickstrad/mini-gateway/test/analysis/bench	30.891s
```

Reproducing the committed report and evidence pack from the archive takes three lines (using the committed archive without running Postgres):

```sh
mkdir -p /tmp/ev && tar -C /tmp/ev -xzf agent_work/chunks/c14-bench/campaign/main.tar.gz
BENCH_REPORT=/tmp/ev/main BENCH_EVIDENCE=/tmp/ev/EVIDENCE.csv scripts/bench.sh
diff /tmp/ev/EVIDENCE.csv agent_work/chunks/c14-bench/evidence/EVIDENCE.csv
```

The committed report ([`agent_work/chunks/c14-bench/campaign/report.txt`](../../agent_work/chunks/c14-bench/campaign/report.txt)) ends with every check green and every verdict explicit:

```text
Calibration calib-start: capacity 4651/s, stopped by errors, sha256:d8a5c081...
Calibration calib-end: capacity 4651/s, stopped by errors, sha256:c9e5ad91...
Calibration calib-slow-start: capacity 590/s, stopped by errors, sha256:24002ade...
Calibration calib-slow-end: capacity 590/s, stopped by errors, sha256:7704e3a7...
ok   inputs (00-inputs.sql)
ok   interleaving (10-interleave.sql)
ok   generator against proxy (11-generator-proxy.sql)
ok   comparison arms (12-exact.sql)
ok   overload levels (09-overload.sql)
ok   soak levels (14-soak.sql)
Go benchmark format: <campaign>/bench.txt (22 lines)
VERDICT: b1 goodput_per_s direct against proxy: no difference
VERDICT: b2z p50_ns off against strict: no difference
VERDICT: b2z p50_ns relaxed against strict: no difference
VERDICT: b2z p99_ns off against strict: no difference
VERDICT: b2z p99_ns relaxed against strict: no difference
VERDICT: b3 quiet_p99_ns fifo against full-timeout: in our favour
VERDICT: b3 quiet_p99_ns fifo against full-control-law: in our favour
VERDICT: b4 p50_ns tls-require against tls-off: no difference
VERDICT: b4 p99_ns tls-require against tls-off: no difference
VERDICT: b4s reconnect_p50_ns tls-require against tls-off: no difference
VERDICT: b4s reconnect_p99_ns tls-require against tls-off: no difference
VERDICT: PASS (every check ran and every validity rule held over 264 runs)
```

Alongside the benchmark campaign, the long-budget checks exercised the codebase across longer windows: a 200-seed simulator sweep (`SWEEP_SEED_BASE=10001 scripts/sweep.sh -seeds 200`: 10,577 seed runs, 0 failures, 280 DuckDB SQL files passing across 5,894 run directories), 60-second timed fuzzing across all 24 fuzz targets (`FUZZ_SECONDS=60 scripts/fuzz.sh`, 0 crashers), a 20-minute real-binary soak with rotating tenants (`SOAK_MINUTES=20 scripts/soak.sh`: 20 of 20 segments valid, flat level gauges, 32 tenant queues churned and removed, plus the 300 s tier S fleet steady-state soak), and multi-count `-race` runs (`scripts/race-long.sh`).

### How a reader can raise confidence

The scripts ship in the repository so you can move any `medium` or `low` row upward on better hardware:

1. **Separate the hosts.** Run `cmd/loadgen`, `cmd/mini-gateway`, and Postgres 17 on three dedicated machines over a quiet network so generator scheduling, TLS handshakes, and Postgres backend CPU never fight for the same four cores.
2. **Pin CPU sets and isolate interrupts.** Use `taskset` or cgroup `cpuset` to isolate the proxy and database cores from background daemons and record hardware counters (`perf stat`) alongside the CSV snapshots.
3. **Increase repetitions and tighten margins after a new pilot.** Run `BENCH_PHASE=pilot BENCH_REPS=30 scripts/bench.sh` first to measure the quieter hardware's A/A floor, commit tighter margins in `test/analysis/bench/margins.csv`, then run `BENCH_REPS=30 make bench` (and pass `bench.txt` to `benchstat`).
4. **Measure the unmeasured arms.** Add a `backend_tls` arm pair for gateway-to-Postgres TLS, a three-instance benchmark arm, and a `docker pause` silent-drop test on a budget that fits the 30 s statement deadline.

---

## Stated limits

1. **One shared 4-vCPU VM.** Generator, gateway, and Postgres share four cores with no hardware performance counters. Effects smaller than twice the A/A floor come out `inconclusive`, and foreign-CPU accounting omits `irq`/`softirq` time (because softirq from our own loopback traffic cannot be attributed per process).
2. **Histogram range and relative error bound.** `obs.Histogram` reports bucket upper edges within 0.79% above the true sample *for samples inside `[1 µs, 60 s]`* (128 sub-buckets per octave, not 3 significant digits). Samples below 1 µs clamp to the first bucket edge; samples above 60 s clamp to 60 s. The benchmark validity gate rejects any run whose load tool counts a clamped sample (`latency-out-of-range`), so no reported percentile rests on a clamped value.
3. **Clean-clone `make bench` coverage.** From fresh clones, `make test` and `make chaos` both ran green end to end, and `make bench` ran green for one benchmark (`BENCH_ONLY=b4 BENCH_REPS=11`, 33 runs, `VERDICT: PASS`). The full 264-run main campaign completed all runs, hit host memory limits during raw-CSV reporting before archive-first reduction was wired into `scripts/bench.sh`, and its committed report and evidence pack come from `BENCH_REPORT` over the reduced archive. A full 2.5-hour clean-clone `make bench` over all seven benchmarks has not yet been re-run on an idle machine.
4. **Shape differences and non-shipped arms.** `b2h` delivers 300 reads as three waves over 100 connections (not Chapter 11's single burst of 1,000 clients); `b2z` shows no latency improvement at 12% open-loop load; `b3` uses the test-only `gwarm` binary and a model flooder rate (`2 × pool / statement_time`) rather than a calibrated rate; `b4s` is closed loop; `b1` direct connects 196 of 197 non-reserved slots because the driver's sampler holds one superuser slot; `b1`–`b3` and `b5` run with client TLS off (the shipped default); every departure from shipped defaults is recorded per run in `bench.csv` and in each `EVIDENCE.csv` row.
5. **Pre-fix recorded queue gauge.** The committed main campaign archive (`b5`) keeps `requests_queued_peak = 257` of 256 as measured before the `internal/proxy/lease.go` ordering fix; post-fix equality (`32/32`) rests on the single tier R overload run (`tierr.overload.engine_queued_peak_after_fix`) and the unit regression in `internal/proxy/queued_peak_test.go`.
6. **Unmeasured arms.** Database-leg TLS (`backend_tls`), a three-instance benchmark arm, and `docker pause` time-to-degraded were not measured.
7. **Margin provenance outside git.** `scripts/bench-provenance.sh` verifies that the margins commit exists in this repository's git history, predates the first run, and matches the margins file byte for byte; a campaign read outside this repository's git history cannot be authenticated that way.
