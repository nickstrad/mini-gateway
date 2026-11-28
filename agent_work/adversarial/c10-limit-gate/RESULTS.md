HELD: 23  BROKEN: 1

Initial checkpoint; additional claim coverage is in progress.

| Claim | Attack | Result |
| --- | --- | --- |
| 1 | TestAdv_1_SingleSlot | held |
| 1 | TestAdv_1_MaximumCeiling | held |
| 1 | TestAdv_1_NarrowHighRange | held |
| 2 | TestAdv_2_InterposedIncreaseDoesNotResetCooldown | held |
| 2 | TestAdv_2_CompletionsBelowHalfAfterOddDecrease | held |
| 2 | TestAdv_2_MixedFailuresSameTimestamp | held |
| 3 | TestAdv_3_ErrorRepliesDuringTimeoutCooldown | held |
| 3 | TestAdv_3_ClientAndShutdownAlternation | held |
| 3 | TestAdv_3_TimeWithoutSamples | held |
| 4 | TestAdv_4_HeldLeasesSurviveFloorDrop | held |
| 4 | TestAdv_4_ReleaseOnlyToEquality | held |
| 4 | TestAdv_4_IncreaseDispatchesWithoutClockTick | held |
| 5 | TestAdv_5_SubIntervalLatencyStorm | held |
| 5 | TestAdv_5_SparseLatencySteps | held |
| 5 | TestAdv_5_TiedSlowCompletions | held |
| 11 | TestAdv_11_PrimeRateSlidingWindows | held |
| 11 | TestAdv_11_AlternatingQuietAndDebt | held |
| 11 | TestAdv_11_PermutationIndependentTenants | held |
| 14 | TestAdv_14_LazyEvictionFourArrivalPromise | BROKEN |
| 14 | TestAdv_14_DebtCannotBeDisplacedByChurn | held |
| 14 | TestAdv_14_SweepAtExpiryAndHeapTies | held |
| 16 | TestAdv_16_SaturatedDebtNeverReopens | held |
| 16 | TestAdv_16_LaterNearMaximum | held |
| 16 | TestAdv_16_FloorAccountingEndOfTime | held |

Failures:
=== RUN   TestAdv_14_LazyEvictionFourArrivalPromise
    core_test.go:35: seed=1401 REPLAY: go test -count=1 -run '^TestAdv_14_LazyEvictionFourArrivalPromise$' ./agent_work/adversarial/c10-limit-gate
    core_test.go:35: paid state old39 survives four arrivals; states=28 (NOTES claim 14 promises eviction within four arrivals)
--- FAIL: TestAdv_14_LazyEvictionFourArrivalPromise (0.00s)
