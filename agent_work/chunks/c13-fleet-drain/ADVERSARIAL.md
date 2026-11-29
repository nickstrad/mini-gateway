# Chunk 13 — adversarial record (Astra, gpt-6-astra)

Astra's first run was cut by its provider's content filter after the first attack files
were written; the one re-dispatch finished from the files left. 89 named attacks (87 in the
default suite, two long campaigns behind `ADV_LONG=1`), at least three for each of the 28
claims, against the build tip `247aa86`. First pass: **HELD 82, BROKEN 7**
(`agent_work/adversarial/c13-fleet-drain/RESULTS.md`). A held attack establishes only the
case it exercised.

The seven broken attacks: two on claim 3 and three on claim 16 showed the claims too broad
(the behaviour is right); one showed the drain-nesting rows warning where the plan says
refuse; one showed the retry-budget row of the guarantees unmeasured at three instances.
The review, not the harness, found the product fault of this build (a queued write
forwarded after the drain bound) and the SQL files that could not fail.

After the one repair round (tip `837524d`, main merged in afterwards), re-run by the
orchestrator with `ADV_LONG=1`: **84 pass, 5 settled by the orchestrator**
(default suite: 82 pass, 5 settled, the two long campaigns skipped).

## Fixed by the repair

- `TestAdv_21_TimeoutNesting`: `internal/config` now refuses a file whose waits do not end
  inside the drain bound, naming the key (orchestrator decision: PLAN.md 8.1, validation
  fails closed). The shipped defaults and the plan's example still load.
- `TestAdv_28_RetryMeasurement`: the retry storm at three instances is built and its row in
  `docs/fleet-guarantees.md` is measured (the split request was declined).

## Narrowed claims (accepted by the orchestrator, open to Nick's veto)

- **Claim 3** (`TestAdv_3_StrictBurst`, `TestAdv_3_SingleStrictBurst`, skipped with a
  pointer here). As written: a burst of identical reads inside one flight lifetime costs at
  most N database reads across N instances, in both join modes. As narrowed: at most one
  read per instance (N) with relaxed joins; at most two per instance (2N) with strict
  joins, because a strict join holds a second flight for arrivals after the first was sent
  (chunk 11's design, unchanged). Written so in NOTES.md and in the generated guarantees row.
- **Claim 16** (`TestAdv_16_DefaultQueueFirst`, `-Second`, `-Third`, skipped with a pointer
  here). As written: work accepted before a drain gets its normal reply if it can end
  inside the drain bound. As narrowed: if it ends inside the drain bound AND the queue rule
  does not shed it first — the queue rule stays in force while draining, so a request
  queued behind held transactions can still get `53M01` (observed: 16 of 18 served, two
  shed, none cut). Astra's separate attacks with a 500 ms queue interval show completion
  without that effect and pass.
