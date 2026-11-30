# c14 adversarial state
Goal: /root/briefs/zgateway-p2-c14-adversarial.md; base 29de5cf, branch work/c14-adv.
Status: all 66 attacks executed in 71.429 seconds: 41 held, 25 broken; preparing final report.
Scope: only this directory; no product edits, heavy campaigns, merges or pushes.
Done: core_test.go, sql_test.go, records_test.go, README.md and raw run.jsonl.
Next: write RESULTS.md with judgments and replay commands; final scope check; commit.
Environment: all three attempted kb searches failed before issuing search IDs (default, --global, --root /root/Raw/knowledge); feedback cannot address an unissued ID. No KB files changed.
Resume: run PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s ./agent_work/adversarial/c14-bench/... . No background runs.
