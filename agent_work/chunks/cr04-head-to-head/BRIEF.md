# mini-gateway — change request CR-4: the admission head-to-head table no longer reproduces

You are a fresh builder (Opus seat). Work ONLY in the current directory, the worktree
`/root/Software/mini-gateway-work/cr04` (branch `work/cr04-head-to-head`, cut from main).
Read `agent_work/orch/BUILDER-RULES.md` first; it binds you. Commit on this branch
(subject `<area>: <imperative summary>`, message ending
`Co-Authored-By: Claude <noreply@anthropic.com>`). Do not push or merge. PATH needs
`/usr/local/go/bin:/root/.local/bin`. Never stop processes by name; give test commands a
`-timeout`. Keep this small: it is one question and its consequence.

## The defect

`scripts/admission-head-to-head.sh --check` exits 1 on main: the committed table
`test/analysis/admission-head-to-head/head-to-head.md` no longer matches a fresh
deterministic run. One row differs — load 2.0, `control-law`: committed p99 187.7 ms,
maximum 221.25 ms, 104 rule sheds; today 177.21 ms, 209.72 ms, 103. The other eleven rows
match. `git bisect --first-parent` names the merge of chunk 9, `d5dc685` (per-tenant
fairness), as the first commit where the check fails. Chunk 9's notes
(`agent_work/chunks/c09-fairness/NOTES.md`) do not mention it. Only chunk 8's own gate
extra (`agent_work/chunks/c08-admission/gate/extra.sh`) ever ran this check, so nothing
caught the drift. Book chapter 8 (`book/chapters/08-admission-queues.md`, near lines
121–134) says the table is reproduced exactly and quotes the old row.

## Do

1. **Find the cause.** Which change in `d5dc685` alters this single-tenant simulated run,
   and why only this row? Decide, with evidence: is the new behaviour the intended
   consequence of the fairness design (PLAN.md chunk 9 entry and the sections it cites),
   or a regression in the control-law path that chunk 9 should not have caused?
2. **If intended:** regenerate the committed table with the script (the script's own
   write mode — read its usage), and do not hand-edit it. **If a regression:** fix it in
   the product code with a test that holds it, and leave the table as committed if it then
   reproduces.
3. **Make the check permanent**, so the table cannot drift unseen again: run it wherever
   the repository's always-run checks live for DuckDB-backed table checks (see how
   `scripts/gen-docs.sh --check` or the fleet-guarantees check is wired into
   `scripts/gate.sh` / CI and follow that pattern; it must skip cleanly where DuckDB is
   absent if the neighbouring checks do). Prove it with a planted change that turns it red.
4. Look for the same disease once: any other committed, script-reproduced table under
   `test/analysis/` whose `--check` is run only by one chunk's `gate/extra.sh`. Run each
   such check; report results; fix only what fails for the same kind of reason, and list
   the rest.
5. Do NOT edit `book/`, `README.md`, `docs/` prose, PLAN.md or STATE.md. Write
   `agent_work/chunks/cr04-head-to-head/NOTES.md`: the cause in plain words, intended or
   regression and why, the exact new row values, what now runs the check, results of
   step 4, commands you ran. Add the brief's copy as `BRIEF.md` there (copy this file).
6. Before finishing: `gofmt -l .` empty; `go build ./... && go vet ./...`; the tests of
   the packages you touched and `go test -count=1 -timeout 20m ./internal/admission/...`;
   `scripts/admission-head-to-head.sh --check` exits 0;
   `scripts/gate.sh cr04-head-to-head` (build stage; `GATE_BASE` = the commit your branch
   started from if it asks) green, its `gate/result.json` committed; `git status` clean.

Finish by printing: cause, verdict (intended / regression), the new row, what runs the
check now, step 4's results, and a final line containing exactly AGENT-DONE.
