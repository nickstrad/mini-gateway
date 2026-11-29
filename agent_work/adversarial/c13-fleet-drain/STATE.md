# Adversarial checkpoint

Goal: finish `/root/briefs/zgateway-p2-c13-adversarial-2.md` against build 247aa86.
Status: COMPLETE — 82 held, 7 broken across 89 named attacks; report and evidence on disk.
Scope: only this directory; branch work/c13-adv. Root STATE.md intentionally untouched under the brief's narrower write restriction.

Done:
- Checkpoint commit `4b5090e`: continued first-run helpers into a runnable claim-indexed harness.
- Final files: RESULTS.md (all verdicts, replay commands, classifications and coverage limits), README.md (commands/artifact index), summarize.py (report regeneration), four test/helper files plus attacks_test.go.
- Default matrix: evidence/default-final.jsonl, 72.943 s, four claim failures; three preserved original default-queue attacks: evidence/default-queue.jsonl, 0.203 s, three claim failures. Two opt-in tests skip by default.
- Long campaign: evidence/long-final.jsonl, 5.769 s, 60 drain seeds and fresh-process replay passed.
- Shell/listener race check: evidence/race.jsonl, 3.730 s, six attacks passed.
- Seven broken tests remain failing: strict hot-key reads at N=3 and N=1; ordinary queue sheds versus claim 16's normal-reply wording (three placements); timeout nesting warning instead of refusal; missing retry fleet measurement. All align with builder-recorded limitations; no new implementation defect asserted.

Next: coordinator reviews RESULTS.md and resolves/narrows the claims before landing. No product change, push or merge was made. No active test processes or detached runs remain.
Open decisions: owner coordinator/Nick — claim wording, nesting validation policy, completion of the builder's SPLIT-REQUEST.
Resume: this worktree and branch; run the README commands. summarize.py reads only final evidence, not diagnostic logs. The expected default exit is nonzero.

Durable/reusable assessment: findings confirm existing project notes; no new VM knowledge. Reusable harness and report script are indexed by this directory's README, within the write restriction. No docs/knowledge, work-scripts or global index changes.
Environment note: mandated kb search and its --global fallback both failed before yielding a search ID (no kb location configured). There is no search ID to judge. No corpus was opened.
