#!/usr/bin/env python3
"""Canary runs using Go overlays; never modify product files on disk."""
import json
from pathlib import Path
import subprocess
import tempfile

root = Path.cwd()
out = root / 'agent_work/adversarial/cr04-head-to-head'
scratch = Path('/tmp/zgw-cr04-head-to-head-adv')
scratch.mkdir(exist_ok=True)
plants = [
 ('engine-loses-wake', 'internal/proxy/admission.go', 'queueTouched', 'e.t.cancel(&e.admT)', 'TestAdv_3_CancelLeaseBeforeDeadlineStillWakes'),
 ('start-sweeps', 'internal/admission/fair.go', 'LeaseStart', 'q.advance(now)', 'TestAdv_2_LeaseStartsDoNotSample'),
 ('end-sweeps', 'internal/admission/fair.go', 'LeaseEnd', 'q.advance(now)', 'TestAdv_2_LeaseEndsDoNotSample'),
 ('set-sweeps', 'internal/admission/fair.go', 'SetLimit', 'q.advance(now)', 'TestAdv_2_SetLimitDoesNotSample'),
 ('limit-sweeps', 'internal/admission/limit.go', 'applyLimit', 'q.advance(now)', 'TestAdv_2_CompletionReportsDoNotSample'),
 ('start-skips-deadlines', 'internal/admission/fair.go', 'LeaseStart', 'q.fairAccount(now)', 'TestAdv_1_ReportsAtDeadlineTie'),
 ('end-skips-deadlines', 'internal/admission/fair.go', 'LeaseEnd', 'q.fairAccount(now)', 'TestAdv_1_ReportsAtDeadlineTie'),
 ('limit-skips-deadlines', 'internal/admission/limit.go', 'applyLimit', 'q.fairAccount(now)', 'TestAdv_1_ReportsAtDeadlineTie'),
]
lines=[]
for name, source, method, replacement, test in plants:
    text = (root/source).read_text()
    prefix = 'func (e *Engine) ' if source.startswith('internal/proxy/') else 'func (q *Queues) '
    original = 'e.t.arm(&e.admT, at, tAdmission, nil, nil)' if source.startswith('internal/proxy/') else 'q.stepDue(now)'
    start = text.index(prefix+method+'(')
    pos = text.index(original, start)
    assert pos < text.index('\n}', start)
    text = text[:pos]+replacement+text[pos+len(original):]
    with tempfile.TemporaryDirectory(prefix=name+'-', dir=scratch) as tmp:
        tmp=Path(tmp)
        modified=tmp/'modified.go'; modified.write_text(text)
        overlay=tmp/'overlay.json'; overlay.write_text(json.dumps({'Replace':{str(root/source):str(modified)}}))
        cmd=['/usr/local/go/bin/go','test','-count=1','-timeout','120s','-overlay',str(overlay),'-run','^'+test+'$', './agent_work/adversarial/cr04-head-to-head/...']
        run=subprocess.run(cmd,cwd=root,text=True,stdout=subprocess.PIPE,stderr=subprocess.STDOUT,timeout=150)
        failures=[l for l in run.stdout.splitlines() if ('_test.go:' in l and 'seed=' not in l) or '--- FAIL: '+test+'/' in l]
        caught=run.returncode==1 and '--- FAIL: '+test in run.stdout
        lines.append(f'{name}: {"CAUGHT" if caught else "MISSED"}; exit={run.returncode}; test={test}\n'+ '\n'.join(failures[:2]))
        print(lines[-1],flush=True)
(out/'mutation-results.txt').write_text('\n\n'.join(lines)+'\n')
if any('MISSED' in line for line in lines):raise SystemExit(1)
