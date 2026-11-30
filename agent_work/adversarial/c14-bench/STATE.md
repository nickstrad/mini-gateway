# c14 adversarial state

Goal/spec: `/root/briefs/zgateway-p2-c14-adversarial.md`; builder claims in `/root/briefs/zgateway-p2-c14-bench.md`.
Status: complete — 66 attacks executed, 41 held / 25 broken; broken tests retained and failing.

Done:
- `2bc4363`: external-package Go harness, recorded run.jsonl, README and scope controls.
- RESULTS.md and report.py: every attack tabulated, every failure explained with exact command and seed; durable findings assessed locally.
- Default suite executed with `-count=1 -timeout 170s -json`, 71.429 seconds, expected exit 1; no skips or harness/setup errors.

In progress: none. Next: orchestrator reviews the findings; no product fixes authorized in this task.
Open decisions: product-vs-claim judgments are in RESULTS.md, owned by the orchestrator. No blocker to this handoff.

Resume: branch `work/c14-adv`, worktree `/root/Software/mini-gateway-work/c14-adv`, base `29de5cfa4b0efb808ef6827d12d4d5e788cb27a6`.
No background runs remain. No worktree cleanup, push or merge performed: the caller owns this worktree.
Replay: `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s ./agent_work/adversarial/c14-bench/...`.
Report refresh: `python3 agent_work/adversarial/c14-bench/report.py`.

Scope: every task artifact is under this directory. Root STATE.md, INDEX.md and product files were not edited.
Environment limitation: kb default, --global and explicit /root/Raw/knowledge searches all failed before issuing IDs. No feedback could target an unissued search ID; no KB files changed.
