Goal: execute /root/briefs/zgateway-p2-c15-adversarial.md against c84d9bd0e8983cd3089cb9a9faa323b4bcfefdbd.
Status: COMPLETE. HELD: 82  BROKEN: 8; three F6 entries explicitly skipped because containers/chain/other checkouts are prohibited.
Done: harness committed as c1a7a26; RESULTS.md, raw JSON logs and run metadata committed as 21610ec. The report regenerator syntax was repaired and rerun successfully in the final follow-up checkpoint. Default, ADV_LONG=1 and race runs have identical verdicts. No DATA RACE diagnostics. Default 5.965s; long 7.379s; race 27.744s including command startup/build.
In progress: nothing; all invoked processes finished. No detached runs.
Next: builder/reviewer reads RESULTS.md, reproduces the eight failures, and decides product repairs versus explicit claim/input-range restrictions. No product edits were made here.
Open decisions: builder/orchestrator owns stale-input/Encoded ordering preconditions, integer exactness range and overflow handling; comparator and garbage-count findings are described separately.
Resume: branch work/c15-adv in /root/Software/mini-gateway-work/c15-adv. PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 150s ./agent_work/adversarial/c15-otlp/... intentionally exits 1. Regenerate the report with python3 agent_work/adversarial/c15-otlp/summarize.py after updating saved logs. No run needs relaunching.
Scope: only this directory was edited; no containers, gates, sweeps, whole-tier campaigns, pushes or merges.
Environment: required kb searches failed before producing a search ID, both local and --global (no kb location). No search feedback ID exists; no corpus accessed. No durable VM finding to save.
