# Chunk 14 — adversarial record (Astra, gpt-6-astra)

Astra's harness completed on its first run: 66 named attacks against the build tip
`29de5cf`. First pass: **HELD 41, BROKEN 25**
(`agent_work/adversarial/c14-bench/RESULTS.md`). Nearly all broken attacks were one class:
incomplete, inconsistent or tampered benchmark evidence (a missing counter, metric row,
measurement, histogram or gauge; an unknown or mixed margins commit; an unknown order seed;
duplicate or tampered ids) was accepted where it had to be rejected. The review found the
same class from the other side (SQL that returns no rows on an empty manifest) and a data
race in the load tool's storm mode.

After the one repair round (tip `783ae4a`), re-run by the orchestrator: **59 pass, 7
settled by the orchestrator**.

## Fixed by the repair (18 attacks now pass)

Every benchmark SQL file and view fails closed (the cases per file are listed in NOTES.md,
"Repair round"); the manifest's values are validated; the margins commit is checked against
git by `scripts/bench-provenance.sh` inside every `bench.sh` report; the Zipf table rejects
an overflowing cumulative weight and the fingerprint covers the fields that collided.

## Narrowed claims (accepted by the orchestrator, open to Nick's veto)

- **Claim 5** (`TestAdv_5_SubMicrosecondSamples`, `TestAdv_5_OverSixtySecondSamples`,
  skipped with a pointer here). As written: every reported percentile is within 0.79% above
  the true sample. As narrowed: for samples inside the duration histogram's range, 1 µs to
  60 s; outside it the histogram clamps (the product-wide behaviour of `obs.Histogram`,
  unchanged), and a run whose load tool counted any clamped sample is now invalid
  (`latency-out-of-range`), so no reported percentile rests on a clamped sample.
- **Claim 21** (`TestAdv_21_FullCleanBenchmarkCompleted`, skipped with a pointer here). As
  written: `make test`, `make chaos` and `make bench` each run green from a clean clone. As
  shown: `make test` and `make chaos` green from a clean clone; `make bench` green from a
  clean clone for one benchmark (`BENCH_ONLY=b4`, 33 runs); the full campaign ran from the
  build worktree, and its report is taken over the reduced archive. A full clean-clone
  `make bench` (about 2.5 hours on an idle machine) has not been run; PLAN.md's landing line
  for this chunk asks for it — see STATE.md, Open decisions.

## Settled: the attack's setup no longer applies after the repair

- `TestAdv_14_MissingQuietSuccesses`, `TestAdv_15_NoFlooderRefusalMetric`,
  `TestAdv_16_MixedCertificateTypes`: each first checks that its fixture campaign is clean,
  then mutates it. The repair of review 1 finding 5 correctly made one run of that fixture
  invalid, so the attacks stop before their mutation. The same three mutations are applied
  and rejected by tests in `test/analysis/bench` (checked by review 2).
- `TestAdv_18_ThreeDistinctCulprits`: passed before the repair; its synthetic run lacks four
  counters the "what is slow?" SQL now requires before it names a culprit.
