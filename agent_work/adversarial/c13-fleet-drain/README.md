# Fleet/drain adversarial harness

Run from the worktree root:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s ./agent_work/adversarial/c13-fleet-drain/...
ADV_LONG=1 PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -run 'TestAdv_(16_LongDrainCampaign|26_CrossProcessLong)$' ./agent_work/adversarial/c13-fleet-drain/...
python3 agent_work/adversarial/c13-fleet-drain/summarize.py
```

The default suite intentionally fails on the claims identified in RESULTS.md. It has 87 named attacks, at least three for each of the 28 claims, plus two opt-in campaign tests. All seeds are fixed and logged. The replay campaign launches only its own test-binary subprocesses, each with a timeout.

`attacks_test.go` maps claim numbers to helpers. `fleet_test.go` contains independent simulated fleet workloads; `core_test.go` contains configuration, budget, telemetry and fuzz-interface attacks; `shell_test.go` exercises real local TCP/admin sockets; `process_test.go` checks identical snapshots in separate processes. No product code is modified.

Evidence is indexed by RESULTS.md. Early diagnostic logs deliberately remain for auditability; do not count their setup failures as product findings. The final report distinguishes observed claim failures, known deviations and portions not covered by this harness.
