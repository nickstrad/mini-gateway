# Adversarial checkpoint

Goal: finish `/root/briefs/zgateway-p2-c13-adversarial-2.md` against build 247aa86.
Status: runnable attacks for all 28 claims; final default run in progress, results pending.
Scope: only this directory, branch work/c13-adv. Root STATE.md intentionally untouched under the brief's narrower restriction.
Done: resumed 841 lines of helpers; corrected unsupported fake SQL, constrained config fixture, CSV flush frequency, shell listener synchronization, and plant choice; added named attacks, shell tests, and full fleet churn sampling.
Confirmed so far: strict joins exceed the claim's N-read burst bound; drain nesting only warns; retry fleet measurement is missing. These are builder-acknowledged limits, not newly discovered defects.
Next: finish default run, inspect all failures; execute ADV_LONG campaign; write RESULTS.md; commit final evidence.
Evidence: evidence/default.jsonl (active Go run, 170s timeout); earlier files are diagnostic and include invalid harness versions, not final findings.
No detached runs; Go commands are bounded by explicit timeouts. No product code changed.
Environment note: mandated kb search and its --global fallback both failed before yielding a search ID (no kb location configured); there is no search ID to judge. No corpus was opened.
