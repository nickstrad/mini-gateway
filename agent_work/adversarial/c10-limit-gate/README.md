# Chunk 10 adversarial harness

This directory attacks the 20 claims in `/root/briefs/zgateway-p2-c10-limit-gate.md`
at product commit `d9fa4f25fcab6c8fe3cbdf293fb9869aa8526658`. There are three named
attacks per claim. Tests import exported core APIs and scenario construction;
they do not invoke the builder's assertion helpers or its named tests.

From the repository root, with `/usr/local/go/bin` on PATH:

```sh
go test -count=1 ./agent_work/adversarial/c10-limit-gate/...
ADV_LONG=1 go test -count=1 -timeout=8m ./agent_work/adversarial/c10-limit-gate/...
python3 agent_work/adversarial/c10-limit-gate/mutation.py
python3 agent_work/adversarial/c10-limit-gate/replay_fuzz.py
```

The ordinary suite intentionally fails the claim-14 eviction-deadline attack.
`RESULTS.md` distinguishes that wording defect from the actual bounded-heap rule.
Long mode adds real Postgres, full stall replay, and two fuzz searches. Docker is
required for the real tests. Unavailable Docker is explicitly skipped, not passed.
The recorded run used Docker successfully. Run long commands with output redirected
to a file on the shared host. The entire ordinary suite took approximately 33 seconds
before final verification; exact final elapsed time is in the report.

Fixed seeds are printed by every test. Core sequences and simulator executions
are deterministic. Real-network timings are threshold observations, not bitwise
replays. Go's native fuzz search does not expose a fixed seed; `corpus/` retains
its minimized discovered inputs. `replay_fuzz.py` checks those exact bytes with
and without their plant and needs no random search. The fuzz tests' printed seeds
2002/2003 identify the campaign, not Go's internal random seed.

`mutation.py` removes only the new invariant call in an isolated checkout and
requires an adversarial failure. Both scripts and the fuzz tests create disposable
copies under this directory; they never change product files. Test scratch dirs
are removed on completion. Core/script source uses only the standard library plus
existing project packages; go.mod is untouched.

The scope of evidence matters: finite scenario probes do not establish all seeds;
the real workload uses its own SQL and client scheduling; breaker-reopen and idle
connection recovery are not exhaustively covered. See the limitations in RESULTS.md.
