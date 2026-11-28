HELD: 59  BROKEN: 1

Product baseline: `d9fa4f25fcab6c8fe3cbdf293fb9869aa8526658`. Branch: `work/c10-adv`.
Sixty named attacks, three per claim. Executed on 2026-11-28 UTC.
A held attack means its specific observation held; it does not prove every input.

| Claim | Attack | Result | Evidence |
| --- | --- | --- | --- |
| 1 | `TestAdv_1_MaximumCeiling` | held | `default-final.jsonl` |
| 1 | `TestAdv_1_NarrowHighRange` | held | `default-final.jsonl` |
| 1 | `TestAdv_1_SingleSlot` | held | `default-final.jsonl` |
| 2 | `TestAdv_2_CompletionsBelowHalfAfterOddDecrease` | held | `default-final.jsonl` |
| 2 | `TestAdv_2_InterposedIncreaseDoesNotResetCooldown` | held | `default-final.jsonl` |
| 2 | `TestAdv_2_MixedFailuresSameTimestamp` | held | `default-final.jsonl` |
| 3 | `TestAdv_3_ClientAndShutdownAlternation` | held | `default-final.jsonl` |
| 3 | `TestAdv_3_ErrorRepliesDuringTimeoutCooldown` | held | `default-final.jsonl` |
| 3 | `TestAdv_3_TimeWithoutSamples` | held | `default-final.jsonl` |
| 4 | `TestAdv_4_HeldLeasesSurviveFloorDrop` | held | `default-final.jsonl` |
| 4 | `TestAdv_4_IncreaseDispatchesWithoutClockTick` | held | `default-final.jsonl` |
| 4 | `TestAdv_4_ReleaseOnlyToEquality` | held | `default-final.jsonl` |
| 5 | `TestAdv_5_SparseLatencySteps` | held | `default-final.jsonl` |
| 5 | `TestAdv_5_SubIntervalLatencyStorm` | held | `default-final.jsonl` |
| 5 | `TestAdv_5_TiedSlowCompletions` | held | `default-final.jsonl` |
| 6 | `TestAdv_6_LateFloodGoodput` | held | `default-final.jsonl` |
| 6 | `TestAdv_6_PostStallCompletionBudget` | held | `default-final.jsonl` |
| 6 | `TestAdv_6_RecoveryUnderControlLaw` | held | `default-final.jsonl` |
| 7 | `TestAdv_7_MedianAndShedAttribution` | held | `default-final.jsonl` |
| 7 | `TestAdv_7_QuietOutcomeVector` | held | `default-final.jsonl` |
| 7 | `TestAdv_7_TailMarginOnNewSeed` | held | `default-final.jsonl` |
| 8 | `TestAdv_8_ControlLawWithLock` | held | `long-recheck.jsonl` |
| 8 | `TestAdv_8_FloodConnectionsEstablishedFirst` | held | `long-recheck.jsonl` |
| 8 | `TestAdv_8_QuietConnectionsEstablishedFirst` | held | `long-recheck.jsonl` |
| 9 | `TestAdv_9_ControlLawReversalBound` | held | `default-final.jsonl` |
| 9 | `TestAdv_9_QueueExpirationCannotChangeLimit` | held | `default-final.jsonl` |
| 9 | `TestAdv_9_TimeoutReversalBound` | held | `default-final.jsonl` |
| 10 | `TestAdv_10_StaticMedianFailsProtection` | held | `default-final.jsonl` |
| 10 | `TestAdv_10_StaticPairedMedianAcrossSeeds` | held | `default-final.jsonl` |
| 10 | `TestAdv_10_StaticTailFailsProtection` | held | `default-final.jsonl` |
| 11 | `TestAdv_11_AlternatingQuietAndDebt` | held | `default-final.jsonl` |
| 11 | `TestAdv_11_PermutationIndependentTenants` | held | `default-final.jsonl` |
| 11 | `TestAdv_11_PrimeRateSlidingWindows` | held | `default-final.jsonl` |
| 12 | `TestAdv_12_OffUnderSaturation` | held | `default-final.jsonl` |
| 12 | `TestAdv_12_OpenGateHostileTenantNames` | held | `default-final.jsonl` |
| 12 | `TestAdv_12_ZeroRateWithNonzeroBurst` | held | `default-final.jsonl` |
| 13 | `TestAdv_13_GateRefusalsNeverEnterQueue` | held | `default-final.jsonl` |
| 13 | `TestAdv_13_PerTenantReplyConservation` | held | `default-final.jsonl` |
| 13 | `TestAdv_13_RefusalDoesNotForceReconnect` | held | `default-final.jsonl` |
| 14 | `TestAdv_14_DebtCannotBeDisplacedByChurn` | held | `default-final.jsonl` |
| 14 | `TestAdv_14_LazyEvictionFourArrivalPromise` | BROKEN | `default-final.jsonl` |
| 14 | `TestAdv_14_SweepAtExpiryAndHeapTies` | held | `default-final.jsonl` |
| 15 | `TestAdv_15_OneBelowFleetMinimumNamesKey` | held | `default-final.jsonl` |
| 15 | `TestAdv_15_PrimeDivisionPreservesBurst` | held | `default-final.jsonl` |
| 15 | `TestAdv_15_RemainderWarningIsExact` | held | `default-final.jsonl` |
| 16 | `TestAdv_16_FloorAccountingEndOfTime` | held | `default-final.jsonl` |
| 16 | `TestAdv_16_LaterNearMaximum` | held | `default-final.jsonl` |
| 16 | `TestAdv_16_SaturatedDebtNeverReopens` | held | `default-final.jsonl` |
| 17 | `TestAdv_17_ShutdownAfterCancelWave` | held | `default-final.jsonl` |
| 17 | `TestAdv_17_ShutdownAfterDisconnectWave` | held | `default-final.jsonl` |
| 17 | `TestAdv_17_ShutdownHeldTransactions` | held | `default-final.jsonl` |
| 18 | `TestAdv_18_DispatcherDivergenceDetected` | held | `default-final.jsonl` |
| 18 | `TestAdv_18_UnreportedGateDecisionDetected` | held | `default-final.jsonl` |
| 18 | `TestAdv_18_UnreportedStatementDetected` | held | `default-final.jsonl` |
| 19 | `TestAdv_19_FlushedGateCountersMatchSnapshot` | held | `default-final.jsonl` |
| 19 | `TestAdv_19_GateReplaySnapshots` | held | `default-final.jsonl` |
| 19 | `TestAdv_19_StallReplayDigests` | held | `long.jsonl` |
| 20 | `TestAdv_20_DecoderBoundsAndSeedSources` | held | `default-final.jsonl` |
| 20 | `TestAdv_20_GateFuzzerFindsHeapPlant` | held | `long-recheck.jsonl` |
| 20 | `TestAdv_20_LimitFuzzerFindsOrderingPlant` | held | `long-recheck.jsonl` |

## Broken attack: claim 14's four-arrival eviction deadline

- Test: `TestAdv_14_LazyEvictionFourArrivalPromise`.
- Exact reproduction from the repository root (Go on PATH):
  `PATH=/usr/local/go/bin:$PATH go test -count=1 -run '^TestAdv_14_LazyEvictionFourArrivalPromise$' ./agent_work/adversarial/c10-limit-gate`.
- Seed: **1401**; the schedule itself is fixed and consumes no random numbers.
- Expected: NOTES.md, claim 14, says a state is evicted **at most four arrivals after its debt is paid**.
- Schedule: admit 40 distinct tenants at time 0, rate 1/s, burst 1, cap 64. All debt expires at 1 second. Admit four fresh tenants at that instant.
- Observed: `old39` still has a TAT entry. There are 28 states: 24 old states and four fresh states. Four operations removed only 16 old states.
- Judgment: **over-broad claim**, not a failure of the bounded-state algorithm. The mechanism description correctly says at most four states are evicted **per arrival**. Forty expired states can need ten arrivals. The brief's broad bounded-state promise held in the other probes, but its requirement for a stated eviction time is not supported by this particular four-arrival statement.
- The attack is unchanged and remains failing. No product code was edited.

## Execution and calibration

- Final default command: `PATH=/usr/local/go/bin:$PATH go test -count=1 -json -timeout=170s ./agent_work/adversarial/c10-limit-gate/...`. **26.034 seconds**, 53 held, one broken, six explicitly skipped long tests. Exit 1 is expected because the broken attack is retained.
- Full long command: `PATH=/usr/local/go/bin:$PATH ADV_LONG=1 go test -count=1 -json -timeout=8m ./agent_work/adversarial/c10-limit-gate/...`. The initial campaign took 90.921 seconds. Its three real probes exposed a harness defect: the quiet-job buffer could not retain ten arrivals during the lock. Baselines themselves dropped requests; those failures are not product findings.
- After fixing that harness buffer, the affected commands were rerun with `ADV_LONG=1 go test -count=1 -json -timeout=5m -run '^TestAdv_(8_|20_)' ./agent_work/adversarial/c10-limit-gate/...`: **40.076 seconds, all six tests pass**. Fuzz tests were repeated to preserve their minimized input files. `long-recheck.jsonl` supersedes the affected initial results, and `default-final.jsonl` covers the final ordinary source.
- All three real Postgres probes served **60/60 quiet requests** and held the paired p99 ratio of at most 2. Docker containers were stopped and scratch trees removed.
- `go vet ./agent_work/adversarial/c10-limit-gate/...`: exit 0.
- `python3 agent_work/adversarial/c10-limit-gate/mutation.py`: removed only the new `limitAndGateCheck` call in an isolated checkout. The phantom-statement and unreported-gate-decision attacks failed. Dispatcher divergence is also detected elsewhere, so that attack continued to pass. See `mutation.log`.
- Both native fuzz targets discovered their ordering plants within their 20-second budgets. The preserved inputs are `corpus/FuzzLimitOps/8ff6dc2ed4f52c4d` and `corpus/FuzzRateGateOps/db37b5fcbf1411be`.
- `python3 agent_work/adversarial/c10-limit-gate/replay_fuzz.py`: each exact retained input passes against unmodified product code and fails against its specified plant. See `corpus-replay.log`. This supplies deterministic replay independently of the random fuzz search.

## Scope and limitations

No numbered claim was wholly unattempted. These are the limits of the evidence:

- Claims 1–5, 11, 14 and 16 have direct core/API attacks. Core checks alone cannot prove all engine signal wiring. Claim 4 drives the dispatcher's Pop path; it does not claim LeaseStart is an admission check.
- Claims 6, 7, 9 and 10 use exported construction of the stated simulator shape, new seeds 6101–6103, and independent assertions. Three seeds are not a 200-seed campaign. Recovery probes cover post-stall recovery and goodput; they do not independently establish the separate idle-timeout/dial-rate or breaker-reopen subclaims. Those require additional fault scenarios beyond these probes.
- Claim 8 uses independently written real scheduling, SELECT of the locked one-row table, four quiet and 64 flood connections, 50/s and 5,000/s offered traffic, and a 200 ms lock. It checks outcomes and p99; it does not reproduce the builder's pg_sleep query or establish every published tier-R measurement. Its case seeds identify deterministic scheduling choices; real OS timing is not bit-identical.
- Claim 13 observes queue admission, accepted requests, database read counts, per-tenant 53M02 replies and reconnects. There is no coalescer on this baseline, so the coalescing clause cannot be exercised here.
- Claim 17 probes disconnects, cancellation and shutdown of held transactions. It checks engine conservation and quiescence after each scenario, rather than exhaustively combining every possible exit ordering.
- Claim 19 checks one gate replay, a control-law stall replay, and final gate/limit scalar CSV agreement. It does not compare every intermediate histogram row or every scenario in the repository.
- Claim 20's decoder check inspects explicit bounded decoding and absence of decoder hash/random calls; the campaigns execute the shipped targets. Native Go fuzz search has no fixed external seed. Exact discovered inputs, rather than the campaign labels 2002/2003, are the replay authority.

The only durable finding is project-specific claim wording, recorded here under the authorized directory. Root STATE.md, agent_work/INDEX.md and product files were left untouched. The knowledge-store lookup could not initialize in either local or global mode; it returned no search ID, so no feedback command could be issued.
