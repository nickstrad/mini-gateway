# c14 adversarial harness

Run from the repository root:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s ./agent_work/adversarial/c14-bench/...
```

The suite deliberately fails on unresolved findings. `RESULTS.md` distinguishes code defects from overly broad claims and evidence gaps. Each test logs seed 140031 and its isolated replay command. There are three named attacks for each of the 22 claims in the builder brief.

Requirements: the repository's Go toolchain and DuckDB on PATH. No new module or third-party test library. Tests import product APIs and the existing test/e2e bound helper; they never launch Postgres, Docker, a gateway, or another Go test process. DuckDB runs with one thread, a 512 MB limit, and a 20-second command deadline. The Go suite also has the explicit timeout above.

SQL tests extract the small committed `test/analysis/bench/testdata/campaign.tar.gz` once into a temporary directory here, then load the unchanged production views into DuckDB. Each attack runs in a transaction that is rolled back. Its mutations are independent of the builder's test plants; none uses a built-in plant. Baseline checks run before rejection attacks to ensure an existing violation cannot satisfy the attack. Minimal synthetic tables exercise the actual verdict and observability SQL directly.

The small historical fixture uses `margins_commit=testdata`, three repetitions, and an earlier foreign-CPU formula. For these controlled attacks, the fixture declares one required valid repetition and generous CPU bounds; tests explicitly targeting repetitions and CPU replace those inputs. This is fixture construction, not a change to the product or the committed campaign. The real margins declaration test reads only `main/bench.csv` from the main archive and checks its git timestamps; it never unpacks or runs that campaign.

All tests are short (71.429 seconds total on the recorded run), so no ADV_LONG campaign is needed. `run.jsonl` preserves every named test's result, replay seed and observed failure. The historical-run audits inspect committed records: they cannot independently prove the past runs happened. No sweep, full campaign, soak, gate or heavy acceptance test was rerun.

The workload tests use deterministic timestamps, a fixed seed, bounded ring sizes and a seeded fault ordering. The SQL attacks use recorded data or exact synthetic counts; they do not infer statistical conclusions from live shared-host timings.

To refresh the report after intentional product changes:

```sh
PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -json ./agent_work/adversarial/c14-bench/... > agent_work/adversarial/c14-bench/run.jsonl
python3 agent_work/adversarial/c14-bench/report.py
```

A nonzero test exit is expected while the BROKEN attacks remain. Do not update expected outcomes to hide a finding.
