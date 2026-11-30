#!/usr/bin/env python3
"""Render the report from saved go test JSON; never run product or edit other paths."""
import collections
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent

def results(name):
    verdicts, output = {}, collections.defaultdict(list)
    for line in (HERE / (name + '.jsonl')).read_text().splitlines():
        row = json.loads(line)
        test = row.get('Test')
        if not test:
            continue
        if row['Action'] in ('pass', 'fail', 'skip'):
            verdicts[test] = row['Action']
        if row['Action'] == 'output':
            output[test].append(row['Output'].rstrip())
    return verdicts, output

verdicts, output = results('default')
counts = collections.Counter(verdicts.values())
lines = [f"HELD: {counts['pass']}  BROKEN: {counts['fail']}", '',
         'Base: `c84d9bd0e8983cd3089cb9a9faa323b4bcfefdbd`; branch `work/c15-adv`.',
         'Harness checkpoint: `c1a7a26`. Only this adversarial directory was edited.', '',
         '93 named entries: 90 executed attacks and 3 explicitly skipped F6 entries. '
         'A held attack means its assertions held, not that the entire claim was proved. '
         'Failures remain enabled. No product fixes, gates, sweeps, containers, live Collector, '
         'or whole-tier R runs were performed.', '',
         '| Claim | Attack | Result |', '| --- | --- | --- |']
for test, verdict in sorted(verdicts.items()):
    label = {"pass": "held", "fail": "BROKEN", "skip": "not attacked (F6 restriction)"}[verdict]
    lines.append(f"| {test.split('_')[1]} | `{test}` | {label} |")
lines += ['', '## Reproduction and validation', '',
          'Run from the repository root with `/usr/local/go/bin` on `PATH`. '
          'All random streams use seed **151137**, except the three simulator workloads, '
          'which explicitly log **151137, 151138, 151139** respectively. '
          'Other attacks are deterministic boundary constructions; their logged seed is the campaign identifier.', '',
          '```sh', 'PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s ./agent_work/adversarial/c15-otlp/...',
          'ADV_LONG=1 PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s ./agent_work/adversarial/c15-otlp/...',
          'PATH=/usr/local/go/bin:$PATH go test -race -count=1 -timeout 150s ./agent_work/adversarial/c15-otlp/...', '```', '',
          '`ADV_LONG=1` expands each refusal/budget campaign from 150 to 15,000 intervals '
          '(60,000 total intervals across four campaigns), with reproducible irregular polling. '
          'The sliding-window attack checks windows of 1, 2, 7 and 31 intervals. '
          'Runner tests use `testing/synctest` and a fake HTTP transport, so hangs, deadlines '
          'and cancellation instants do not depend on machine speed.', '',
          '| Run | Exit | Wall time (s) | Held / broken / skipped |', '| --- | --- | --- | --- |']
for name in ('default', 'long', 'race'):
    meta = json.loads((HERE / (name + '.run.json')).read_text())
    rv, _ = results(name)
    c = collections.Counter(rv.values())
    lines.append(f"| {name} | {meta['exit']} | {meta['seconds']} | {c['pass']} / {c['fail']} / {c['skip']} |")
    if 'DATA RACE' in (HERE / (name + '.jsonl')).read_text():
        raise RuntimeError(f'{name} contains a race diagnostic')
    if rv != verdicts:
        raise RuntimeError(f'{name} verdicts differ: inspect logs')
lines += ['', 'Every run exits 1 because the eight claim-breaking tests intentionally fail. '
          'The race output contains no DATA RACE diagnostics. '
          'Full machine-readable output is in `default.jsonl`, `long.jsonl`, `race.jsonl`; '
          'commands, exit status and elapsed time are in the corresponding `.run.json` files.', '',
          '## Broken attacks', '']
findings = {
 'TestAdv_A5_NullIsNotAnObject': (
  'A5 and the garbage self-metric definition require a response that is not a JSON object to be counted as garbage.',
  '`ParseAnswer([]byte("null"), true)` returns garbage=false. JSON unmarshalling null into the response struct succeeds without an object.',
  'Product defect: reachable through a 200 response from a receiver; delivery can remain successful, but garbage telemetry is wrong.'),
 'TestAdv_A7_StaleSequenceAfterDelivery': (
  'A7 says nothing older than the last delivered snapshot is ever sent.',
  'After successfully delivering Seq=20, offering Seq=19 at the next due time produces ActSend with Seq=19. `lastSeq` is recorded but never used to filter sends.',
  'Over-broad claim / missing API precondition. Ordinary Collector.Publish supplies increasing sequences. This test calls the exported core with out-of-order input; it does not establish a normal shell path to reordering.'),
 'TestAdv_A7_InFlightPlusOneEncodedByteCap': (
  'D3 and the QueueBytes metric explicitly include waiting plus in-flight encoded bytes in the 4 MiB cap.',
  'A 4 MiB flight plus a one-byte encoded waiting entry reports 4,194,305 bytes. Encoded drops while queue length is greater than one, leaving this case over cap.',
  'Over-broad core-API bound, not a demonstrated shipped-runner defect. The attack calls Encoded for the known queued ID before Next requests its encoding. The shipped runner encodes waiting entries before sending and does not encode while a request is in flight; that scheduling excludes this construction. There is no core API validation enforcing that precondition.'),
 'TestAdv_B2_OverflowFold': (
  'Folded fidelity preserves nonnegative counter totals; the brief also requires counters never to decrease.',
  'Two tenants folded into other with values MaxInt64 and 1 encode and decode as -9223372036854775808.',
  'Product arithmetic-boundary defect shared with promtext: tenant folding adds int64 values without detecting overflow. The mathematical aggregate is outside signed-int64 range, so the implementation must define rejection/saturation or explicitly limit admissible aggregate totals; silently emitting a negative monotonic counter is not faithful. This does not imply a normal short run reaches that boundary.'),
 'TestAdv_C3_UnknownZeroBucket': (
  'C3 excludes every additional mg_ family except specifically documented differences.',
  'CompareChain passes with an invented zero-valued mg_invented_metric_bucket family alongside a valid control snapshot.',
  'Product validation defect: the comparator exempts any zero histogram-shaped series, including a name absent from the registry. Collector emission of such a family was not tested.'),
 'TestAdv_C3_NonzeroCollectorSum': (
  'The stated exception is the Collector-generated histogram _sum of zero, because the snapshot has no sum.',
  'CompareChain passes when a known histogram has an added _sum=123; the comparator checks only that a histogram with the corresponding name exists.',
  'Product validation defect / over-broad documented comparison: sum values and labels are discarded. The pinned Collector itself was not run; this attack proves a blind spot in the check, not incorrect Collector behavior.'),
 'TestAdv_F1_IntegerPrecisionCollision': (
  'F1 requires exact counter equality with CSV.',
  'Prometheus value 9007199254740992 and CSV value 9007199254740993 pass as equal because the CSV integer is converted to float64.',
  'Over-broad exactness claim with a comparator blind spot: Prometheus samples cannot preserve every integer above 2^53. The comparator should fail closed or declare and enforce a numeric exactness range. No evidence of wrong small counter comparisons.'),
 'TestAdv_F2_InfiniteBucketPrecisionCollision': (
  'F2 requires exact counts per histogram bound and total.',
  'A histogram entirely above the highest finite bound passes after CSV count is incremented from 2^53 to 2^53+1 while Prometheus stays at 2^53.',
  'Same float64 exactness limitation as F1, independently affecting count and +Inf cumulative bucket. Over-broad claim; comparison silently passes an unequal integer count.')
}
if set(findings) != {t for t, v in verdicts.items() if v == 'fail'}:
    raise RuntimeError('findings do not match failing attacks')
for test, (expected, observed, judgment) in findings.items():
    lines += [f'### {test}', '', f'Expected: {expected}', '', f'Observed: {observed}', '',
              f'Judgment: {judgment}', '', 'Seed: `151137` (fixed construction). Exact replay:', '',
              '```sh', f"PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s -run '^{test}$' ./agent_work/adversarial/c15-otlp/...", '```', '']
lines += ['## Coverage boundaries and unperformed work', '',
          '- **F6 could not be attacked.** Its three entries skip explicitly: clean-clone obs-up/down, run-up/down, and chain/cleanup require prohibited containers, the prohibited chain script, and a checkout outside the current directory. They are not included in HELD or BROKEN.',
          '- **C3 and F1–F3/F5:** tests exercise exported comparison code, synthetic Prometheus samples, registry-driven snapshots, obs.Merge, and core recovery. They do not validate the live Collector/Prometheus chain. Each comparison corruption has a passing positive control first.',
          '- **F4:** attacks exercise outage/supersede, overflow/recovery and closure health in the real Collector with the core attached, plus the separate A9 workload controls. They do not prove real-binary goodput, CSV outage timing, or late-response bounds against a live Collector.',
          '- **A9:** real proxy simulator workloads (rollback/write/read, hit/miss reads, commit) attach the core to a Collector populated by enginesrc.Sources. Enabled/control arms compare client traces, engine snapshots, simulator trace/state digests and every non-obs final point/histogram. Receiver faults are driven between workload steps; this is not an exhaustive interleaving exploration or a full simrun shell-wiring test.',
          '- **A1/A3/A6/E:** fake transport and deterministic core/synctest schedules attack response wait, partial upload, partial download, deadline ties and cancellation. No real network sockets, process signals or complete shell drain were run; no statement about those tiers is inferred from a core-only attack.',
          '- **A10:** allocation checks use every catalog declaration with 40 tenant names, compare not-due work with Folder.Update and due work with Update + Clone + 8. A separate closed-export check requires zero allocations. Export/promtext times are informational only and logged, not thresholds.',
          '- **D1/D2:** independent JSON configurations, real collector self metrics, Prometheus rendering, CSV write/read round-trip, and schema presence were checked. No external binary was started.',
          '- **G1:** runs only the extracted actual path_problems function, not extra.sh or any gate. It challenges deny precedence, go.mod and a forbidden core path mixed with allowed paths. The complete builder branch diff and held live-chain result are not independently revalidated.',
          '- **G2:** compares the saved baseline against the live registry for kind, unit, labels, merge policy, missing declarations and additions outside obs. Baseline metadata does not include Help, Headline or OpenLabels, so those fields cannot be verified from that record.',
          '- **G3:** runs the real importlint command against isolated fixtures under this directory, using the existing go.mod and actual rule file. Each fixture first passes without the forbidden import, then must fail for a deny rule. No new module requirement or product file was changed.', '',
          '## Handoff and reusable findings', '',
          'Keep the eight failing tests enabled for the builder/reviewer. Prioritize the garbage counter and comparator blind spots; decide explicit supported integer ranges and core API ordering before treating extreme-boundary failures as reachable shell defects. '
          'The harness itself is the reusable artifact; no VM/environment knowledge was discovered to store, and no project-knowledge file outside the authorized directory was written. '
          'The initial required kb searches failed before issuing IDs because neither local nor global kb configuration existed; no corpus was accessed and no feedback ID was available.', '']
(HERE / 'RESULTS.md').write_text('\n'.join(lines))
print(lines[0])
