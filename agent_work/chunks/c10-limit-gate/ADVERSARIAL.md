# Chunk 10 — adversarial record (Astra, gpt-6-astra)

Astra's harness completed on its first run: 60 named attacks, three for each of the 20
claims, against the build tip `d9fa4f2`. First pass: **HELD 59, BROKEN 1**
(`agent_work/adversarial/c10-limit-gate/RESULTS.md`). Its own stated limits of evidence:
the stall claims were probed on three seeds, and recovery through the pool's idle timeout
and dial rate and across a breaker reopening was not attacked independently (the repair
round added engine tests for both).

The review, not the harness, found what was wrong with the first build (no end-to-end test
failed when the limit ignored the stall; time at floor not counted without a statement
event; a breaker-path test that never reached the breaker; a SQL check that passed with
its arm missing; the headline claim not true of the shipped defaults).

After the one repair round (tip `b630884`), re-run by the orchestrator, default suite and
the six long attacks (`ADV_LONG=1`): **59 pass, 1 settled by the orchestrator**.

## Narrowed claims (accepted by the orchestrator)

- **Claim 14** (`TestAdv_14_LazyEvictionFourArrivalPromise`, skipped with a pointer here).
  As written: a rate-gate state is evicted at most four arrivals after its debt is paid.
  As narrowed: the gate evicts at most four paid-off states per arrival, so n expired
  states are gone after at most ceil(n/4) later arrivals; the number of states stays
  bounded by the cap throughout. A test in the product suite shows exactly max(0, n − 4k)
  remain after k arrivals.
- **Claims 7 and 8** (narrowed by review 1 finding 5, not by an attack). As written: the
  quiet tenant is protected through a 200 ms database stall. As narrowed: under the shipped
  defaults (`queue.interval` 100 ms) a quiet request that waits through a stall longer than
  the queue interval is shed by the queue rule in every arm, with or without the adaptive
  limit; protection through a stall of length S needs `queue.interval` above S. A scenario
  under the binary's defaults holds both halves: none of 60 quiet requests lost through a
  50 ms stall; sheds in every arm through a 200 ms stall. Listed in STATE.md for Nick.
