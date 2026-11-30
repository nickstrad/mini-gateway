VERDICT: FAIL

Arbitration checkpoint: review-2 defects reproduced on 08bd13b. Local repair in progress;
this provisional ruling remains FAIL until validation and archive comparison finish.

`go test -count=1 -timeout 5m -run TestArbitration ./test/analysis/bench ./scripts`
failed before implementation. The retained regression cases reproduce missing arm
histograms, missing TLS-off counters, unknown TLS modes, missing tenant clamp counters,
missing adaptive-limit metrics, invalid boolean strings, campaign-name-only queue
allowance (timestamp and commit mutations), NULL overload detail, and external tampered
margins accepted with either the declared commit or the reviewer's wrong real commit.
Logs during work: /tmp/zgw-c14-arb/before.log (scratch removed at completion).

All four REVIEW-2 findings are real. Findings 1 and 3 violate decision (a); finding 2
invalidates the predeclared-margins claim; finding 4 weakens validation and diagnostics.
No settled attack or narrowed claim is reopened. STATE.md is intentionally untouched,
as the arbitration brief explicitly forbids editing it.

The requested kb search could not run: local, global, and explicit knowledge root each
reported no kb.toml; no search ID was allocated, hence no feedback command is possible.

## Repair checkpoint

The first focused regression run against the repair passes (`after6.log`, 71.604 s).
The unchanged fixture's golden report and the focused regressions also pass together
(`after7.log`, 131.549 s). Query expansion initially caused a DuckDB crash/OOM;
the repair materializes the shared arm statistics in `floor` and `verdicts`, and
checks raw-file shapes before joining them to runs. No memory cap was raised.

Implemented: a declared required-metrics relation with scope, component, tenant and
outcome, checked against final observations by anti-join; raw metric/histogram shape
checks; required database keys; missing global/declared histogram checks; required
input failures and invalid verdicts as problem rows; explicit manifest and margins
domains; external margins compared with the canonical committed margins file; every
main row's start timestamp required; queue allowance bound to first start and margins
commit; non-NULL overload details. `bench.sh` also treats an invalid verdict as failure.
The evidence export checks calibration pairs and carried-row completeness.

## Input audit (implementation and remaining validation)

| Consumers | Inputs inspected | Holder |
| --- | --- | --- |
| All files / `r`, `manifest_gaps`, `checks`, `interleave` | bench.csv; campaign, phase, bench, arm, dir, rep, pos, order_seed; run directories/IDs; profile, closed_loop, kind; rate, conns, tenants, duration/warmup/after/late interval; fingerprint; gateway pool/queue/coalescer/TLS/limit/retry settings; foreign-CPU summaries; exits, starts, flags, key type, pg_settings | Missing CSV/column or malformed cast fails SQL; manifest gaps/domain rules; first-flush configuration comparison; fingerprint, conservation, restart, TLS and interleave rules. Boolean closed_loop rejects NULL/blank/non-boolean; baseline checked separately. |
| 00–04, 08, 20 / margins, bounds, floor, verdicts | margins.csv benchmark/metric/arms/direction/ratio/minimum runs/window/CPU bounds | Declared domains and positive bounds; no margins, duplicate margins, missing arm, invalid verdict problem rows; git provenance gate. |
| 01, 02, 05–07, 11–14, 20 / loadgen totals, tenants, windows, goodput | intended/sent/late/could_not_send/queued/in_flight, four completed outcomes, planned/target_rate/connect_failures, open-loop conns_open, closed-loop cycles, four global clamps; tenant_intended/sent/could_not_send, four tenant outcomes and four tenant clamps for each declared tenant | `required_metrics` / `required_metric_gaps`; NULL/value/label checks; existing conservation/rate/late/window checks. |
| 01–04, 07–08, 13, 20 / hist_rows, window_hist, window_q, whole_q, run_values | latency; closed-loop latency_from_send; noisy tenant1 tenant_latency; flush/time, bucket endpoints/count | Raw shape and required histogram checks; every declared timed margins metric must yield a per-run value; invalid verdict gives a problem row. Open-loop latency_from_send is not consumed and is absent from the reduced archives by design. |
| 01, 05–07, 09, 11–12, 20 / gw_totals, config, tls_seen | Nine engine request counters; clients_accepted, database_open_peak; pool peak; wire.client_tls_completed; adaptive limit_lowest/ceiling/decreases/time_at_floor outside direct/fifo; first-flush database_capacity, admission rule/limit_threshold, coalescer mode/join_mode | Named required metrics plus existing first-flush configuration/TLS/conservation checks. Unknown required label acts as missing; missing TLS-off counter no longer becomes zero. |
| 09, 14, 20 / level_* | process goroutines/heap_inuse_bytes/open_fds; engine clients_connected/database_open; admission tenants/fair_states/active_tenants; coalescer table_size/no_share; overload engine requests_queued_peak/queue_capacity and admission queued_peak/capacity; soak tenants_removed | Cross-product level expectations, missing-point gate, required queue/churn counters, after-load check with non-NULL detail. Historic queue exception requires campaign, first start, margins commit together. |
| 05–07, 12, 20 / dbv, exact_values, required_exact | db.csv backends_peak/max_connections/calls_bench_hot/calls_bench_kv, per applicable benchmark; derived connected/refused/goodput/quiet/shed/read counts | `required_db`, existing exact-value and comparison-arm gates. |
| views / runfiles, cpu | run.csv presence and fingerprint; metrics.csv and histograms.csv presence; cpu.csv observations | Missing global glob/schema is SQL failure; per-run directory/metrics/histogram requirements; CPU observation presence. Non-consumed metadata (build, seed, scenario, schema_version) is not newly authenticated; settled claim 21 remains unchanged. |
| 20 only | calibration JSON start/end pairs for calib and calib-slow; capacity/id/stop reason/step count; carried.csv 16 output fields | Missing pair/empty carried table/incomplete carried row fails export SQL, propagated by bench.sh. These are evidence-export inputs, not requirements on a report that does not request the export. |

Optional fields remain optional when inapplicable: direct gateway fields; edit/aa_of;
capacity/calibration_id for an explicitly declared uncalibrated rate; departures;
load/steal/lock summaries not used by a numerical gate. pg.csv is mentioned in an old
comment but no SQL file reads it. Raw JSON calibration authenticity and carried
historical claims are outside this SQL completeness arbitration; their settled tests
and claims are unchanged. This audit is not a claim of exhaustively fuzzing CSV syntax
or every numeric corruption. Remaining validation and any discovered gaps will be
recorded below before the final ruling.

The main archive check also completes successfully: `check-main2.log` contains
`late,1`, `rate,1`, and the problems header with no rows (exit 0). Recorded data was
not modified. A later simplification replaces the last-flush window scan with a
max-flush join, preserving the same final-row requirement.

## Planning and diagnostic follow-up

The broader end-to-end run exposed further DuckDB expansion failures: the damaged
report returned nonzero but `00-inputs.sql` crashed instead of returning its diagnostic,
and the missing-calibration export exhausted its 1 GB test cap. The first full package
run was therefore interrupted (only this run's recorded process tree was stopped).
`problems` now shares materialized invalid/valid/measured relations and checks the same
per-arm sample-count condition that makes a verdict invalid. The evidence export shares
validity and statistics within its query. Both focused regression tests pass after this
change (`plan-repair2.log`, 57.879 s). No cap was raised.

The report now stops before rendering/exporting tables if input or provenance validation
fails. Missing first-flush configuration is also a problem even if enough other runs
remain valid. Calibration schema/categories/duplicates and carried categories/duplicates
are checked as export inputs.

The corrected independent MINOR reproduction uses the old `09-overload.sql` from
08bd13b over the fixture after deleting process.goroutines observations: it returns
three `goroutines-after-load` rows with NULL detail (`minor-before.log`: 3). The retained
regression checks the repaired rows contain `missing`.

The existing per-file diagnostics are preserved: `09-overload.sql` inspects raw run
inputs, and `12-exact.sql` inspects missing values for all runs while keeping numerical
comparisons restricted to valid runs. Exact input diagnostics likewise survive a run's
exclusion. `TestTheRecordedCampaignPassesEveryCheckAndMatchesItsGolden` (45.44 s) and
`TestMissingHeadlineAndOverloadEvidenceFailsItsGate` (52.86 s) both pass with these
changes (`gate-diagnostics.jsonl`).

The full package run found two false rejections in the soak fixture. The reducer's
`scripts/bench-archive.sh:32` explicitly omits soak histograms, since its claim is about
levels; soak also rotates tenant names between segments. Required tenant metrics now
use observed tenant names, with an independent declared-count check so deleting an
entire tenant is still an input problem. The histogram requirement follows the reduced
format and excludes soak. No archive was modified. A single-run whole-tenant deletion
is retained as another regression (enough other runs remain to meet the minimum).

The one complete main-archive report passes all checks over 264 runs; exported
EVIDENCE.csv is byte-identical to the committed file (`final report exit 0`, `evidence
cmp exit 0`). The soak-scope correction does not change those main-campaign inputs;
the final export will also be compared after that correction.
