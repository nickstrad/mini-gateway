HELD: 53  BROKEN: 1

Checkpoint: default suite completed in 32.7 seconds; long campaigns and real-Postgres probes in progress. Skipped long tests are not counted as held.

| Claim | Attack | Result |
| --- | --- | --- |
| 15 | TestAdv_15_PrimeDivisionPreservesBurst | held |
| 15 | TestAdv_15_OneBelowFleetMinimumNamesKey | held |
| 15 | TestAdv_15_RemainderWarningIsExact | held |
| 19 | TestAdv_19_FlushedGateCountersMatchSnapshot | held |
| 20 | TestAdv_20_DecoderBoundsAndSeedSources | held |
| 20 | TestAdv_20_LimitFuzzerFindsOrderingPlant | pending |
| 20 | TestAdv_20_GateFuzzerFindsHeapPlant | pending |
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
| 6 | TestAdv_6_PostStallCompletionBudget | held |
| 6 | TestAdv_6_LateFloodGoodput | held |
| 6 | TestAdv_6_RecoveryUnderControlLaw | held |
| 7 | TestAdv_7_QuietOutcomeVector | held |
| 7 | TestAdv_7_TailMarginOnNewSeed | held |
| 7 | TestAdv_7_MedianAndShedAttribution | held |
| 9 | TestAdv_9_TimeoutReversalBound | held |
| 9 | TestAdv_9_ControlLawReversalBound | held |
| 9 | TestAdv_9_QueueExpirationCannotChangeLimit | held |
| 10 | TestAdv_10_StaticMedianFailsProtection | held |
| 10 | TestAdv_10_StaticTailFailsProtection | held |
| 10 | TestAdv_10_StaticPairedMedianAcrossSeeds | held |
| 12 | TestAdv_12_ZeroRateWithNonzeroBurst | held |
| 12 | TestAdv_12_OpenGateHostileTenantNames | held |
| 12 | TestAdv_12_OffUnderSaturation | held |
| 13 | TestAdv_13_GateRefusalsNeverEnterQueue | held |
| 13 | TestAdv_13_PerTenantReplyConservation | held |
| 13 | TestAdv_13_RefusalDoesNotForceReconnect | held |
| 17 | TestAdv_17_ShutdownAfterDisconnectWave | held |
| 17 | TestAdv_17_ShutdownAfterCancelWave | held |
| 17 | TestAdv_17_ShutdownHeldTransactions | held |
| 18 | TestAdv_18_UnreportedStatementDetected | held |
| 18 | TestAdv_18_DispatcherDivergenceDetected | held |
| 18 | TestAdv_18_UnreportedGateDecisionDetected | held |
| 19 | TestAdv_19_GateReplaySnapshots | held |
| 19 | TestAdv_19_StallReplayDigests | pending |

## Finding: eviction deadline

Seed 1401. Run `go test -count=1 -run ^TestAdv_14_LazyEvictionFourArrivalPromise$ ./agent_work/adversarial/c10-limit-gate`. NOTES claim 14 promises eviction within four arrivals after debt is paid. Forty states pay their debt at 1 second. Four arrivals remove only sixteen; old39 remains, with 28 total states. This is an over-broad written claim: the mechanism description correctly says at most four **states per arrival**, which is different. No unbounded-state defect was found. The failing test remains unchanged.
