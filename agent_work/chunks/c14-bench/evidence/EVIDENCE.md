# Evidence pack: index (chunk 14)

An index, not a write-up. Every number is a row of `EVIDENCE.csv`, produced by
`test/analysis/bench/sql/20-evidence.sql` from the committed campaign archive
`../campaign/main.tar.gz` and the carried table `carried.csv` (numbers from earlier chunks' tests, each
with its test and commit). Columns: id, claim, number, unit, kind, conditions, arms, runs_valid,
runs_total, spread, aa_floor, margin, verdict, run_dirs, confidence, source.

## Regenerate

    mkdir -p /tmp/ev && tar -C /tmp/ev -xzf agent_work/chunks/c14-bench/campaign/main.tar.gz
    BENCH_REPORT=/tmp/ev/main BENCH_EVIDENCE=/tmp/ev/EVIDENCE.csv scripts/bench.sh   # the report and the export
    diff /tmp/ev/EVIDENCE.csv agent_work/chunks/c14-bench/evidence/EVIDENCE.csv

The report alone (`../campaign/report.txt`) and the Go benchmark text (`../campaign/bench.txt`) come
from the same command.

## Tables

| Table | Rows (id prefix) | SQL |
| --- | --- | --- |
| Headline 1: database connections, 500 clients direct and through a pool of 16 | `h1.*`, `b1.*`, `h1.tierr.*`, `h1.model.*`, `storm.tierr.*` | `05-h1.sql`, `12-exact.sql`, `04-verdict.sql` |
| Headline 2: hot-key burst and Zipf reads | `h2.hot.*`, `h2.zipf.*`, `b2z.*`, `h2.tiers.*`, `h2.tierr.*` | `06-h2.sql`, `12-exact.sql`, `04-verdict.sql` |
| Headline 3 and shed attribution | `h3.*`, `b3.*`, `h3.tierr.*` | `07-h3.sql`, `04-verdict.sql` |
| TLS on against off | `tls.*`, `b4.*`, `b4s.*` | `08-tls.sql`, `04-verdict.sql` |
| Sustained overload on the real binary | `overload.*` | `09-overload.sql` |
| The A/A floors | `*.aa_floor` | `03-floor.sql` |
| Calibration and drift | `calib.*` (start 4,651/s and end 4,651/s for kv reads; 590/s and 590/s for the 20 ms view: drift 0%) | `20-evidence.sql` |
| Validity: invalid runs by reason | `campaign.*` | `01-validity.sql` |
| Observability acceptance test and the tier R re-runs | `obs.*`, `tierr.*` (carried from this chunk's tier R run) | `TestTierRObservabilityAcceptanceWhatIsSlowAndTimeToDegraded`, `TestTierROverloadTenTimesCapacityLevelsOff`, `TestTierRRunTargetsUpLoadDown` |
| Three-instance set (carried) | `fleet.*` | chunk 13 |

## Not measured, and why

- The database-leg TLS pair (`backend_tls` disable against require): the budget went to the client leg.
- A three-instance benchmark arm: carried from chunk 13 (tier S exact, tier R one run) instead.
- `docker pause` as a second arm of the time-to-degraded test: paused connections fail only at the
  30 s statement deadline, longer than the tier R budget.
- Headline 1's model figures (19x, ~15x) are rows of kind `model`; this project's measured figure is
  `h1.clients_per_pool` (derived) beside the exact counts.

## Against, inconclusive, or a claim not shown

Listed here: every `against` and `inconclusive` row, every timed comparison that came out
`no difference` where its declared claim expected a difference, and every number whose shape differs
from the earlier chunk's claim.

| Row | Number | Verdict | What it says |
| --- | --- | --- | --- |
| `overload.engine.queued_peak` | 257 against queue_capacity 256 (every b5 run) | against (measured before the fix) | measured before the repair round fixed chunk 8's ordering fault (`a74be6b`): a push that evicted the oldest request counted the newcomer before the evicted one was shed 53M01, so the gauge read capacity + 1; the queue itself never held more (`overload.admission.queued_peak` 256 of 256). The recorded campaign is kept as measured; no campaign was re-run |
| `tierr.overload.engine_queued_peak` | 33 against 32 (tier R, one run) | against (measured before the fix) | the same gauge in the short tier R overload test before the fix; admission peak 32 of 32 |
| `tierr.overload.engine_queued_peak_after_fix` | 32 against 32 (tier R, one run) | no difference | re-measured after the fix: the engine gauge equals the admission queue's peak |
| `tls.db_leg.not_measured` | none | not measured | the database-leg TLS pair (gateway to Postgres) was not run; every `tls.*` number is the client leg only |
| `fleet.bench.three_instance_arm.not_measured` | none | not measured | no three-instance benchmark arm was run; the fleet numbers are the carried `fleet.*` rows (chunk 13 and this chunk's tier R), each one run or three tier S seeds |
| `h2.zipf.off.p50` | 11.99 ms against strict 12.76 ms (floor 0.21 ms, margin 25%) | no difference | coalescing off did not raise the median latency at 12% of calibrated capacity, open loop; off was 6% faster |
| `h2.zipf.off.p99` | 31.1 ms against strict 34.1 ms (floor 1.3 ms, margin 50%) | no difference | the same for p99 (off 9% faster) |
| `h2.zipf.relaxed.p50` | 11.91 ms against strict 12.76 ms (margin 10%) | no difference | relaxed 7% below strict, inside the margin |
| `h2.zipf.relaxed.p99` | 28.6 ms against strict 34.1 ms (margin 25%) | no difference | relaxed 16% below strict, inside the margin |
| `h2.zipf.strict.read_share_ppm` | 894,903 ppm (89.5% of answered reads reached Postgres) | exact | open loop at 558/s: 10.5% of reads shared (relaxed 21.9%); chunk 11's closed-loop shape shared 59% (strict) and 63% (relaxed) |
| `h2.hot.strict.hot_reads` | 8 (6..8 over 11 valid runs) | exact | 300 reads over 100 connections arrive as three waves (a connection holds one request at a time), so this is not chunk 11's one-burst shape (strict <= 2) |
| `h2.hot.relaxed.hot_reads` | 4 (spread 0) | exact | the same three-wave shape (chunk 11: 1) |
| `h1.direct.connected`, `h1.direct.backends_peak` | 196 | exact | one of the 197 non-reserved slots is held by the driver's pg_stat_activity sampler (chunk 7's test measured 197) |
| `tls.reconnect.p50_cost` | +54.0 ms (+32%) over 168 ms | no difference | inside the declared 50% margin: client TLS adds about a third to a reconnect and first statement under a 100-connection storm |
| `tls.reconnect.p99_cost` | +98.6 ms (+45%) | no difference | inside the declared 100% margin |
| `h2.tierr.zipf.*.p99` | 305 / 196 / 171 ms | inconclusive | carried single closed-loop runs, no floor |
| `h3.tierr.timeout.quiet_p99_ratio`, `h3.tierr.control-law.quiet_p99_ratio` | 3.0x, 2.5x | inconclusive | carried single runs, best of up to three attempts; the campaign's interleaved verdicts are `h3.timeout.quiet_p99_ratio` 2.815 and `h3.control-law.quiet_p99_ratio` 2.899, in our favour |
| `calib.*.capacity` | see the rows | inconclusive | throughput on a shared VM, used only as a scale |
