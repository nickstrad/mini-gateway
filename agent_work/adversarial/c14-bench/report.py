#!/usr/bin/env python3
"""Render results from the bounded Go test JSON stream; never reinterpret FAIL as PASS."""
import collections
import json
from pathlib import Path

here = Path(__file__).resolve().parent
entries = [json.loads(line) for line in (here / 'run.jsonl').read_text().splitlines()]
results = {e['Test']: e['Action'] for e in entries if e.get('Test') and e['Action'] in ('pass', 'fail', 'skip')}
assert len(results) == 66 and 'skip' not in results.values(), results
counts = collections.Counter(int(n.split('_')[1]) for n in results)
assert counts == {i: 3 for i in range(1, 23)}, counts
assert not any('SQL execution error' in e.get('Output', '') or 'fixture already violates' in e.get('Output', '') for e in entries)
# Expectations derive from the brief and production contracts, not builder test cases.
findings = {
 '3_ZipfCumulativeOverflow': (
  'A validated Zipf table must represent its distribution with a nonzero, ordered cumulative sum.',
  'Product defect in the exported constructor. Two weights of 2^63 are individually valid and non-increasing, but their uint64 sum wraps to zero. The CLI-generated weights do not reach this boundary; the public API does.'),
 '3_ZipfFingerprintCollision': (
  'A manifest fingerprint must distinguish different operation plans; the declared Zipf shape must identify the distribution used.',
  'Product defect at the public plan/table boundary. Same exponent and key count, weights [100,1] versus [100,99]: fingerprints collide while operation digests differ. Standard CLI weight construction is narrower than the API.'),
 '4_IDUnknownContentTamper': (
  'The calibration id is SHA-256 of its content and changed content must not retain an accepted identity.',
  'Over-broad claim. DecodeCalibration discards unknown JSON fields before hashing its canonical recognized schema. The attack adds undeclared_condition while retaining the id. This does not show tampering with a recognized condition is accepted; narrow the content claim or reject unknown fields.'),
 '5_SubMicrosecondSamples': (
  'Every reported percentile is at or above the true sample and no more than 0.79% above it.',
  'Over-broad claim. The duration histogram clamps below 1 microsecond; a 1 ns sample reports 1003 ns. The histogram itself documents clamping, but claim 5 omits the supported-range condition.'),
 '5_OverSixtySecondSamples': (
  'The percentile is an upper bound on the true sample, including extreme latencies.',
  'Over-broad claim. Values above 60 seconds clamp down to 60 seconds; even 60,000,000,001 ns violates the stated one-sided bound. This is not a regression in the unchanged histogram.'),
 '6_MissingReceivedCounter': (
  'Missing gateway requests_received must invalidate the generator/proxy comparison, not yield zero unexplained differences.',
  'Product defect in fail-closed SQL. NULL comparison in the WHERE clause drops the comparison row after the received metric is removed.'),
 '6_MissingSentCounter': (
  'Missing generator sent must invalidate the comparison.',
  'Product defect in fail-closed SQL. Removing sent yields NULL arithmetic and zero violations rather than a missing-evidence error.'),
 '9_NullForeignWindow': (
  'A run must demonstrate that its worst 10-second foreign CPU window is within the declared bound.',
  'Product defect. A nonnumeric manifest value becomes NULL through try_cast; the validity check guards NULL average CPU but not NULL worst-window CPU.'),
 '9_MissingRateMetric': (
  'Missing target_rate must fail the achieved-rate/configuration gate.',
  'Product defect. Both the rate and loadgen-config predicates evaluate to NULL, so neither returns a violation.'),
 '9_NoLoadgenMetricRows': (
  'A run without generator counters must be rejected and counted, never retained as valid.',
  'Product defect. Deleting all loadgen metric rows leaves 21 runs in valid. Inner joins skip the absent totals; some benchmark shapes also do not require a window.'),
 '10_UnknownOrderSeed': (
  'The arm order must have a recorded seed so that it is reproducible.',
  'Product validation defect. Blank order_seed passes the manifest checks; positional interleaving alone is tested. This does not show the normal driver emits a blank seed.'),
 '11_UnknownMarginsCommit': (
  'A margins declaration must identify an actual commit predating the run.',
  'Over-broad report-validation claim. SQL accepts any nonempty margins_commit, including this-is-not-a-commit. The normal campaign script checks git; importing a campaign through the report does not authenticate that provenance. The separate real-archive git test holds.'),
 '11_MixedMarginsCommits': (
  'Every run must reference a resolvable predeclared margin set rather than mixing in an invalid identity.',
  'Over-broad report-validation claim. One repetition can name the all-zero SHA without rejection. This is an imported-evidence gap, not evidence that the actual recorded campaign changed margins after starting.'),
 '12_MissingBackendMeasurement': (
  'The headline must establish measured Postgres backends on every valid run; missing db.csv counts must fail closed.',
  'Product defect. Removing all backends_peak measurements leaves 12-exact.sql returning zero violations. The proxy pool gauge cannot establish the missing direct database count.'),
 '12_DirectRefusesNobody': (
  'The direct arm above its limit refuses connections; the exact comparison check should reject a contradictory direct arm.',
  'Product validation defect. A self-consistent direct connection count of 500 open and zero failures passes 12-exact.sql because it checks only backends versus the proxy pool. This is a missing headline assertion, not a measured claim that Postgres accepted those connections.'),
 '13_MissingHotReadMeasurement': (
  'Each hot-key run must have a measured database read count; the off arm must prove one read per request.',
  'Product defect. Removing calls_bench_hot deletes the exact_values rows that the invariant needs, making the off-arm assertion vacuously pass. The documented three-wave strict/relaxed narrowing is respected by these attacks.'),
 '14_MissingQuietSuccesses': (
  'The quiet tenant success count must be present and exact in the headline evidence.',
  'Product defect. Removing tenant1 tenant_completed produces no input or validity error. The quiet success evidence disappears while global counts remain valid.'),
 '15_NoFlooderRefusalMetric': (
  'Per-run flooder shed attribution needs the flooder refusal count; missing attribution must fail closed.',
  'Product defect. Missing tenant0 refused counts do not cause any validity/input error; their derived share becomes NULL and can vanish from exact_values.'),
 '15_TenantRefusalsExceedTotal': (
  'Per-tenant outcomes must conserve against the unchanged total before computing an exact shed share.',
  'Product defect in the campaign SQL, not the tracker core. Adding 99,999 to tenant refusal counters is not rejected by loadgen-conservation, which checks only unlabelled totals.'),
 '16_MixedCertificateTypes': (
  'TLS cost evidence must identify the certificate type actually used across the comparison.',
  'Product reporting defect. Mixing RSA-2048 and ECDSA-P256 within a TLS benchmark passes the validity/input checks; 08-tls.sql reports max(key_type), concealing heterogeneity. Normal driver generation uses a single type.'),
 '17_MissingProcessGauges': (
  'The overload check must establish heap, goroutine and fd levels at three points; absence of every process gauge must fail.',
  'Product defect. Empty process measurements produce no level_checks groups, so neither the level check nor the after-load goroutine check can report a violation. Existing resource behavior is not disproved; its evidence gate is bypassable.'),
 '18_MissingControlHistogram': (
  'The D=0 control must demonstrate its latency rather than infer no slowness from absent histograms.',
  'Product validation defect. Removing both control histograms is treated as statement=0, wait=0, giving the expected none. The independently constructed delay and overload arms still work.'),
 '19_EmptyRunStillPresent': (
  'A named outage run without measurements must not certify outage detection and recovery.',
  'Product defect in the exported health SQL. With run.csv present and metrics empty, the per-run check vanishes and the presence check passes. The actual DegradedBound API rejects a day-long outage and the one-nanosecond-late boundary in a separate held attack; no real timing failure is claimed here.'),
 '21_FullCleanBenchmarkCompleted': (
  'The full make bench command must have completed green from the clean clone, beside make test and make chaos.',
  'Over-broad completion claim / disclosed evidence gap. The successful clean-clone transcript covers only b4 (33 runs). NOTES discloses the original full run report OOM and the reduced-data replay. These establish useful narrower results, not successful execution of the full default command.'),
 '22_UniqueIDsAndClaimNumbers': (
  'The evidence-pack claim field should name the numbered claim in the brief, making each inherited headline traceable.',
  'Product evidence-schema defect, low severity: fleet.tierr.rolling_cut_drain uses claim=fleet instead of a claim number. This is a traceability gap; the numerical row, kind and confidence are present. Other evidence tests confirm adverse-verdict indexing and headline families.'),
}
held = sum(v == 'pass' for v in results.values())
broken = sum(v == 'fail' for v in results.values())
out = [f'HELD: {held}  BROKEN: {broken}', '',
 '# c14 adversarial results', '',
 'Base: `29de5cfa4b0efb808ef6827d12d4d5e788cb27a6`; branch `work/c14-adv`. Harness commit: `2bc4363`. Seed: **140031** for every attack (synthetic SQL inputs are fixed).', '',
 'The 66 named attacks cover all 22 claims, three each. The recorded suite took **71.429 seconds**, exit 1 as intended. No skips, SQL setup errors, or pre-existing target-check failures. `run.jsonl` records the observed outcomes. No product file was changed.', '',
 'BROKEN means the named attack failed its claim-derived expectation. Many findings concern fail-closed validation of hostile or incomplete evidence, not counterexamples to the physical performance of the gateway. Known documented narrowings and evidence gaps are identified explicitly below. Held means only that this particular attack did not break its target.', '',
 '| Claim | Attack | Result |', '| --- | --- | --- |']
for name,status in sorted(results.items(),key=lambda x:(int(x[0].split('_')[1]),x[0])):
 out.append(f'| {name.split("_")[1]} | `{name}` | {"held" if status=="pass" else "BROKEN"} |')
out += ['', '## Broken attacks: expectation, observation, judgment and exact replay', '']
for name,status in sorted(results.items(),key=lambda x:(int(x[0].split('_')[1]),x[0])):
 if status != 'fail': continue
 key=name.removeprefix('TestAdv_')
 expected,judgment=findings[key]
 messages=[e['Output'].strip() for e in entries if e.get('Test')==name and e['Action']=='output' and '.go:' in e.get('Output','') and 'REPLAY:' not in e['Output']]
 assert messages, name
 out += [f'### `{name}`', '', f'Expected: {expected}', '', 'Observed: '+ ' '.join(messages), '', 'Judgment: '+judgment, '', 'Exact replay (seed **140031**, encoded in the test):', '', '```sh',f"PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run '^{name}$' ./agent_work/adversarial/c14-bench/...",'```','']
out += ['## Scope and limits', '',
 '- No numbered claim was wholly unaddressed. Claims 20 and 21 were attacked through the committed execution records because the brief explicitly prohibits repeating the long sweep, soak, gate or full benchmark. Their real execution and timing were not independently re-established.',
 '- Claims 12–19 primarily test the evidence/validation boundary with small synthetic or recorded campaigns. No fresh real-Postgres headline, TLS-cost, sustained-overload, stats-surface or time-to-degraded campaign was run. The bounds helper was exercised directly; observability SQL used independent minimal tables.',
 '- Claim 3 does not independently rebuild the pre-chunk CLI to prove historical simple/errors byte identity. Its attacks target the new Zipf API and noisy scheduling. Claim 4 does not rerun live capacity calibration; it attacks deterministic step logic and file identity.',
 '- Claim 7 includes a synthetic identical A/A pair, translated recorded histograms and completeness of the actual published floor rows; it is not a new live A/A experiment.',
 '- No longer campaign was required: all tests are in the bounded default suite, so there is no ADV_LONG-only work left unrun.',
 '- The small fixture is normalized to declared generous CPU limits and one valid repetition to isolate each attack; the repetition attack raises that declaration to three. Missing-data attacks retain all unrelated controls. The production views and queries are executed unchanged, without built-in test plants.',
 '- Harness-development corrections: an initial SQL setup attempted to replace a view with a table without dropping the view; fixed before the recorded run. Historical evidence allows ranges/labels, NOTES can link detailed failures, and make-test uses overall=pass. Those incorrect harness assumptions were corrected rather than reported as defects. Testdata provenance was replaced by the real main archive for the git chronology attack.',
 '- Knowledge-store searches failed before issuing search IDs (default location, --global, explicit /root/Raw/knowledge root). Feedback could not target an unissued ID. No KB corpus was opened or modified. All task artifacts are inside the authorized directory.',
 '', '## Durable findings and reusable material', '',
 'The independent harness, its bounded SQL runner and this report are the reusable material. The recurring SQL hazards are inner joins that erase required evidence, NULL comparisons that fail open, and aggregate groups that disappear when all required measurements are absent. A required-measurement relation with explicit anti-joins would make these gaps reviewable. No broader repository knowledge files or indexes were edited because the brief forbids changes outside this directory.', '']
(here/'RESULTS.md').write_text('\n'.join(out))
print(out[0])
