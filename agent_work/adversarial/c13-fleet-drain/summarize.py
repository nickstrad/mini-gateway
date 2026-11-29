#!/usr/bin/env python3
"""Regenerate RESULTS.md from completed, committed Go JSON evidence."""
import json
import re
from pathlib import Path

root = Path(__file__).resolve().parent
files = ['default-final.jsonl', 'default-queue.jsonl', 'long-final.jsonl']
results, logs, seeds = {}, {}, {}
for name in files:
    rows = [json.loads(line) for line in (root / 'evidence' / name).read_text().splitlines() if line.startswith('{')]
    assert rows[-1]['Action'] in ('pass', 'fail') and 'Test' not in rows[-1], name + ' incomplete'
    for d in rows:
        test = d.get('Test', '')
        if not test.startswith('TestAdv_'):
            continue
        if d['Action'] in ('pass', 'fail'):
            results[test] = d['Action']
        if d['Action'] == 'output':
            logs.setdefault(test, []).append(d['Output'])
            match = re.search(r'seed=(\d+)', d['Output'])
            if match:
                seeds.setdefault(test, []).append(match[1])
assert len(results) == 89, len(results)
held = sum(v == 'pass' for v in results.values())
broken = len(results) - held
order = sorted(results, key=lambda n: (int(n.split('_')[1]), n))
text = [f'HELD: {held}  BROKEN: {broken}', '',
        'Target: build `247aa860fb906c92dcea4e034f7fded02d2c177b`, branch `work/c13-adv`.',
        '89 distinct named attacks: 87 default attacks plus two opt-in campaigns. Counts are tests, not assertions or seeds. All 28 claims have at least three attacks. A held attack establishes only its exercised case.', '',
        'The seven failures are four claim-wording/deliverable gaps, all consistent with limitations already recorded by the builder. No new product implementation defect is asserted. Failing tests are retained unchanged.', '',
        '| Claim | Attack | Result | Seed |', '| --- | --- | --- | --- |']
for n in order:
    seed = ', '.join(dict.fromkeys(seeds.get(n, ['0'])))
    if n.endswith('LongDrainCampaign'):
        seed = '13999 schedule; 15000–15059 worlds'
    text.append(f'| {n.split("_")[1]} | `{n}` | {"held" if results[n] == "pass" else "BROKEN"} | {seed} |')
text += ['', '## Reproduce the broken attacks', '',
         'Run each command from `/root/Software/mini-gateway-work/c13-adv`. Seeds are constants in the tests; no extra seed flag is required. Every test command has a timeout.']
for n in order:
    if results[n] != 'fail':
        continue
    claim = int(n.split('_')[1])
    text += ['', f'### `{n}`', '',
             f'Command: `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -v -run "^{n}$" ./agent_work/adversarial/c13-fleet-drain/...`', '',
             f'Seed: {", ".join(dict.fromkeys(seeds[n]))}.']
    if claim == 3:
        count, bound = (6, 3) if n.endswith('_StrictBurst') else (2, 1)
        text += ['', f'Expected: claim 3 bounds a burst inside one flight lifetime by N reads, in both join modes. Observed: {count} reads for N={bound}, with 18 arrivals within 5 ms and 70 ms service. Strict join promotes its held flight, creating a second read per instance. Relaxed join passes.',
                 '', 'Judgment: **over-broad claim**, already identified in NOTES.md: strict join permits two reads per instance per burst. This is not a newly introduced coalescer defect.']
    elif claim == 16:
        text += ['', 'Expected: claim 16 says accepted work receives its normal reply if it can end within the drain bound. Observed: 16 of 18 operations served, two `53M01` queue sheds, zero drain cuts. Six clients on the draining instance execute short BEGIN/read/COMMIT sequences with 20 ms service, while its shipped queue rule remains active; the drain bound is 31 s.',
                 '', 'Judgment: **over-broad claim**, not a drain regression. NOTES.md explicitly retains ordinary queue exits, including shedding, while draining. Work fitting the outer drain bound does not guarantee it fits the queue rule. The original default-queue attacks remain failing; separate 500 ms queue cases test completion without that confounder.']
    elif claim == 21:
        text += ['', 'Expected: claim 21 and the validation deliverable require timeouts to nest inside the drain bound and invalid nesting to be refused. Observed: `timeouts.queue_wait=32s` and `timeouts.idle_in_transaction=32s` both parse successfully against the default 31 s drain bound, with warnings.',
                 '', 'Judgment: **over-broad claim / acknowledged validation deviation**. The builder chose compatibility with older short-statement configurations over refusal, and recorded the decision. No arithmetic or missing-warning defect is asserted.']
    elif claim == 28:
        text += ['', 'Expected: every conditional fleet-guarantee row carries a measured number. Observed: the retry-budget row explicitly says “not measured at 3 instances”; there is no three-instance retry-storm result.',
                 '', 'Judgment: **deliverable defect (incomplete measurement)**, already declared in SPLIT-REQUEST. It does not establish that the retry policy violates its budget. The three independent core-policy budget attacks pass.']
    else:
        raise AssertionError('unclassified failure: ' + n)
text += ['', '## Execution and scope', '',
         '- Default evidence: `evidence/default-final.jsonl`; the three preserved original default-queue failures are in `evidence/default-queue.jsonl`. The full default matrix takes about one minute on this host (see package elapsed times in those files), below the three-minute budget. Exit 1 is expected because the claim failures remain.',
         '- Long campaign: `ADV_LONG=1 PATH=/usr/local/go/bin:$PATH go test -json -count=1 -timeout 170s -run "TestAdv_(16_LongDrainCampaign|26_CrossProcessLong)$" ./agent_work/adversarial/c13-fleet-drain/...`. All 60 drain schedules and both fresh-process fingerprints passed; `evidence/long-final.jsonl`.',
         '- Race check: `PATH=/usr/local/go/bin:$PATH go test -race -json -count=1 -timeout 60s -run "^TestAdv_1[34]_" ./agent_work/adversarial/c13-fleet-drain/...`. All six shell/listener attacks passed; `evidence/race.jsonl`.',
         '- The default tests use only standard-library imports plus existing repository APIs. They introduce no module requirements, call no builder test functions, and author their own fleet specs. The supplied first-run helper files were continued, not discarded.',
         '- `evidence/*initial*`, `default.jsonl`, `followup.jsonl`, `shell.jsonl`, and `strengthened.jsonl` are diagnostic development runs, not final verdict sources. Their setup failures were investigated: unsupported fake SQL columns, coupled client/queue config caps, excessive background CSV publication, shell publication synchronization, and a plant not exercised before first reply bytes. The original valid default-queue failures were retained.', '',
         '## Coverage limits and untested portions', '',
         'No numbered claim was wholly omitted. Three attacks per claim are not exhaustive proof of every subclause:', '',
         '- Claims 1–2 use small deterministic fleets, not the builder’s 3,000-connection campaign. Cancellation connections and actual PostgreSQL connection counts are not covered here.',
         '- Claims 4–8 and 11 attack window/cap/placement/recovery behavior at independent workload shapes. They do not re-establish the builder’s exact 80%-load two-thirds goodput band or every stated fairness percentile. Claim 7 exercises three policy cores; the missing three-engine retry storm is reported under claim 28.',
         '- Claim 9 compares transaction, unique-write and shared-read results to direct fake-Postgres execution. Real TLS negotiation and a real Postgres fleet were not run; this harness uses simulator and local shell TCP/admin tests.',
         '- Claims 10, 23 and 26 check CSV round trips, all three instance labels, independent scalar/bucket arithmetic, merge overflow, and process replay. They do not execute DuckDB SQL or mutate the document generator to rerun G8.',
         '- Claims 13–14 check publication and HTTP surfaces after an observed listener close, pre-start drain, repeat drain calls, and an existing connection’s first query. They do not claim coverage of every accept/startup race or actual process signals. The `RunOps` schedule uses relative delays; the existing-connection test is not a proof of an accept one nanosecond before drain.',
         '- Claims 16–20 cover queued/held/coalesced work, held-transaction expiry, repeated drain, client disappearance, abrupt stop accounting and zero-cut drain controls. Retry-pending drain, second OS signals, and all partial-reply interleavings are not exhaustively covered.',
         '- Claim 22 checks loaded-config isolation, no redistribution after a simulated kill, and selected coordination dependency imports. This is not a proof that no possible runtime peer-state channel exists.',
         '- Claim 24 samples all nine listed size gauges across three independently constructed fleet churn shapes. Zero retry/no-share growth in these shapes does not exercise every eviction or retry path.',
         '- Claim 25 attacks three distinct snapshot conservation checks; fleet scenarios invoke the engine/fleet invariant machinery. This run did not delete entire invariant blocks to prove mutation sensitivity of every registered block.',
         '- Claim 27 catches `PlantDrainSkipsUnwritten` using a delayed first reply and an independently authored operation sequence; this is a deterministic canary, not a timed fuzz search.', '',
         'The known base-branch `TestTierRCoalesceHotKey` failure was neither run nor reported against this chunk. The story-report fleet section and mgctl drain model step remain builder-declared omissions, not newly measured failures in these attack counts.', '',
         '## Durable knowledge and reusable artifacts', '',
         'The findings confirm existing NOTES.md limits; no new VM fact or product fix was created. Root STATE.md, docs/knowledge, work-scripts and agent_work/INDEX.md were not edited because the brief permits writes only here. This directory’s STATE.md carries the handoff; summarize.py regenerates this report from the final evidence. No push or merge was performed.', '']
(root / 'RESULTS.md').write_text('\n'.join(text))
print(text[0])
