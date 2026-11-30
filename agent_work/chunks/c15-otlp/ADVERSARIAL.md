# Chunk 15 — adversarial record (Astra, gpt-6-astra)

Astra's harness completed on its first run: 93 named attacks against the build tip
`c84d9bd`, three of them (claim F6, the clean-clone make targets) skipped by design because
the run was not allowed containers. First pass: **HELD 82, BROKEN 8**
(`agent_work/adversarial/c15-otlp/RESULTS.md`).

After the one repair round (tip `a957b0c`, chunk 14 merged in), re-run by the orchestrator:
**90 pass, 0 fail, 3 skipped by design (F6)**. No attack test was edited or skipped by the
orchestrator.

## Fixed by the repair

- `TestAdv_A5_NullIsNotAnObject`: a receiver's reply is validated before a push counts as
  delivered.
- `TestAdv_A7_StaleSequenceAfterDelivery`: the core refuses to send a sequence that is not
  above the last one delivered.
- `TestAdv_A7_InFlightPlusOneEncodedByteCap`: a guard in the core holds the encoded byte cap
  on that path too.
- `TestAdv_B2_OverflowFold`: the tenant fold saturates at the largest int64 where it used
  to wrap — one shared code path, so the earlier Prometheus text adapter changes with it
  (its golden file and tests are unchanged).
- `TestAdv_C3_NonzeroCollectorSum`, `TestAdv_C3_UnknownZeroBucket`: the chain comparator
  compares sums and refuses an undeclared series.

## Narrowed claims (accepted by the orchestrator, open to Nick's veto)

- **Claims F1 and F2** (`TestAdv_F1_IntegerPrecisionCollision`,
  `TestAdv_F2_InfiniteBucketPrecisionCollision`; both attacks now pass because the check
  fails closed). As written: every counter, gauge and histogram count in Prometheus equals
  the CSV flush. As narrowed: equal for values up to 2^53 — a Prometheus sample is a 64-bit
  float and cannot hold every larger integer — and the comparator rejects a run that holds
  a larger value.

## Not attacked

- **Claim F6** (the make targets and the chain check from a clean clone) needs containers.
  The repair's builder ran it once from a clean clone on the final code: `make obs-up`,
  `make obs-down`, `make run-up OTLP=1`, `make run-down` and `scripts/obs-chain.sh` each
  exited 0 and nothing was left in Docker (NOTES.md, "Repair round").
