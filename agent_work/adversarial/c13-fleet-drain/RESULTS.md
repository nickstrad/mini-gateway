HELD: 82  BROKEN: 7

Target: build `247aa860fb906c92dcea4e034f7fded02d2c177b`, branch `work/c13-adv`.
89 distinct named attacks: 87 default attacks plus two opt-in campaigns. Counts are tests, not assertions or seeds. All 28 claims have at least three attacks. A held attack establishes only its exercised case.

The seven failures are four claim-wording/deliverable gaps, all consistent with limitations already recorded by the builder. No new product implementation defect is asserted. Failing tests are retained unchanged.

| Claim | Attack | Result | Seed |
| --- | --- | --- | --- |
| 1 | `TestAdv_1_Skewed` | held | 1301 |
| 1 | `TestAdv_1_Synchronized` | held | 1300 |
| 1 | `TestAdv_1_Vanishing` | held | 1302 |
| 2 | `TestAdv_2_FractionalShare` | held | 1310 |
| 2 | `TestAdv_2_Vanishing` | held | 1312 |
| 2 | `TestAdv_2_WindowEdges` | held | 1311 |
| 3 | `TestAdv_3_RelaxedBurst` | held | 1320 |
| 3 | `TestAdv_3_SingleStrictBurst` | BROKEN | 1322 |
| 3 | `TestAdv_3_StrictBurst` | BROKEN | 1321 |
| 4 | `TestAdv_4_ClientLoss` | held | 1332 |
| 4 | `TestAdv_4_ControlLaw` | held | 1331 |
| 4 | `TestAdv_4_Timestamp` | held | 1330 |
| 5 | `TestAdv_5_AlternatePin` | held | 1342 |
| 5 | `TestAdv_5_EqualWeights` | held | 1340 |
| 5 | `TestAdv_5_Weighted` | held | 1341 |
| 6 | `TestAdv_6_PinnedTenant` | held | 1602 |
| 6 | `TestAdv_6_RefillWindows` | held | 1601 |
| 6 | `TestAdv_6_SameInstant` | held | 1600 |
| 7 | `TestAdv_7_BankedCredit` | held | 1612 |
| 7 | `TestAdv_7_DrainInterleaving` | held | 1610 |
| 7 | `TestAdv_7_PinnedFailures` | held | 1611 |
| 8 | `TestAdv_8_ClientLoss` | held | 1352 |
| 8 | `TestAdv_8_Skewed` | held | 1351 |
| 8 | `TestAdv_8_Spread` | held | 1350 |
| 9 | `TestAdv_9_SharedReads` | held | 1362 |
| 9 | `TestAdv_9_Transactions` | held | 1360 |
| 9 | `TestAdv_9_UniqueWrites` | held | 1361 |
| 10 | `TestAdv_10_ClientLossCSV` | held | 1632 |
| 10 | `TestAdv_10_SkewedCSV` | held | 1631 |
| 10 | `TestAdv_10_SpreadCSV` | held | 1630 |
| 11 | `TestAdv_11_FirstInstance` | held | 1370 |
| 11 | `TestAdv_11_SecondInstance` | held | 1371 |
| 11 | `TestAdv_11_ThirdInstance` | held | 1372 |
| 12 | `TestAdv_12_CoalesceRetry` | held | 0 |
| 12 | `TestAdv_12_GateLimitStartup` | held | 0 |
| 12 | `TestAdv_12_QueuePoolClients` | held | 0 |
| 13 | `TestAdv_13_DrainBeforeStart` | held | 1700 |
| 13 | `TestAdv_13_ImmediatePublication` | held | 1700 |
| 13 | `TestAdv_13_RepeatedSignalAdmin` | held | 1700 |
| 14 | `TestAdv_14_ClosedListener` | held | 1700 |
| 14 | `TestAdv_14_ExistingConnectionFirstRequest` | held | 1 |
| 14 | `TestAdv_14_PreStartDrainListener` | held | 1700 |
| 15 | `TestAdv_15_IdleRead` | held | 1 |
| 15 | `TestAdv_15_IdleWrite` | held | 1 |
| 15 | `TestAdv_15_NewTransaction` | held | 1 |
| 16 | `TestAdv_16_CoalescedFlight` | held | 1381 |
| 16 | `TestAdv_16_DefaultQueueFirst` | BROKEN | 1380 |
| 16 | `TestAdv_16_DefaultQueueSecond` | BROKEN | 1381 |
| 16 | `TestAdv_16_DefaultQueueThird` | BROKEN | 1382 |
| 16 | `TestAdv_16_FirstTransaction` | held | 1380 |
| 16 | `TestAdv_16_LimitHeldTransaction` | held | 1382 |
| 16 | `TestAdv_16_LongDrainCampaign` | held | 13999 schedule; 15000–15059 worlds |
| 17 | `TestAdv_17_Empty` | held | 1390 |
| 17 | `TestAdv_17_HeldTransactionBound` | held | 1 |
| 17 | `TestAdv_17_RepeatedDrain` | held | 1392 |
| 18 | `TestAdv_18_FirstPool` | held | 1400 |
| 18 | `TestAdv_18_SecondPool` | held | 1401 |
| 18 | `TestAdv_18_ThirdPool` | held | 1402 |
| 19 | `TestAdv_19_ClientVanish` | held | 1412 |
| 19 | `TestAdv_19_KillDuringDrain` | held | 1411 |
| 19 | `TestAdv_19_Normal` | held | 1410 |
| 20 | `TestAdv_20_FirstRoll` | held | 1420 |
| 20 | `TestAdv_20_SecondRoll` | held | 1421 |
| 20 | `TestAdv_20_ThirdRoll` | held | 1422 |
| 21 | `TestAdv_21_IntegerEdges` | held | 0 |
| 21 | `TestAdv_21_Remainders` | held | 0 |
| 21 | `TestAdv_21_TimeoutNesting` | BROKEN | 0 |
| 22 | `TestAdv_22_ConfigIsolation` | held | 1641 |
| 22 | `TestAdv_22_Dependencies` | held | 1640 |
| 22 | `TestAdv_22_NoRedistribution` | held | 1642 |
| 23 | `TestAdv_23_DisjointBuckets` | held | 1621 |
| 23 | `TestAdv_23_Overflow` | held | 1620 |
| 23 | `TestAdv_23_TenantSums` | held | 1622 |
| 24 | `TestAdv_24_Churn` | held | 1650 |
| 24 | `TestAdv_24_RotatingPinnedChurn` | held | 1651 |
| 24 | `TestAdv_24_VanishingChurn` | held | 1652 |
| 25 | `TestAdv_25_CutMismatch` | held | 0 |
| 25 | `TestAdv_25_MissingOutcome` | held | 0 |
| 25 | `TestAdv_25_RefusalMismatch` | held | 0 |
| 26 | `TestAdv_26_CrossProcessLong` | held | 1760 |
| 26 | `TestAdv_26_Skewed` | held | 1431 |
| 26 | `TestAdv_26_Synchronized` | held | 1430 |
| 26 | `TestAdv_26_Vanishing` | held | 1432 |
| 27 | `TestAdv_27_DrainPlant` | held | 1 |
| 27 | `TestAdv_27_ExtremeSizes` | held | 1 |
| 27 | `TestAdv_27_LocalMutation` | held | 1 |
| 28 | `TestAdv_28_BudgetRows` | held | 0 |
| 28 | `TestAdv_28_GeneratorCheck` | held | 0 |
| 28 | `TestAdv_28_RetryMeasurement` | BROKEN | 0 |

## Reproduce the broken attacks

Run each command from `/root/Software/mini-gateway-work/c13-adv`. Seeds are constants in the tests; no extra seed flag is required. Every test command has a timeout.

### `TestAdv_3_SingleStrictBurst`

Command: `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -v -run "^TestAdv_3_SingleStrictBurst$" ./agent_work/adversarial/c13-fleet-drain/...`

Seed: 1322.

Expected: claim 3 bounds a burst inside one flight lifetime by N reads, in both join modes. Observed: 2 reads for N=1, with 18 arrivals within 5 ms and 70 ms service. Strict join promotes its held flight, creating a second read per instance. Relaxed join passes.

Judgment: **over-broad claim**, already identified in NOTES.md: strict join permits two reads per instance per burst. This is not a newly introduced coalescer defect.

### `TestAdv_3_StrictBurst`

Command: `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -v -run "^TestAdv_3_StrictBurst$" ./agent_work/adversarial/c13-fleet-drain/...`

Seed: 1321.

Expected: claim 3 bounds a burst inside one flight lifetime by N reads, in both join modes. Observed: 6 reads for N=3, with 18 arrivals within 5 ms and 70 ms service. Strict join promotes its held flight, creating a second read per instance. Relaxed join passes.

Judgment: **over-broad claim**, already identified in NOTES.md: strict join permits two reads per instance per burst. This is not a newly introduced coalescer defect.

### `TestAdv_16_DefaultQueueFirst`

Command: `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -v -run "^TestAdv_16_DefaultQueueFirst$" ./agent_work/adversarial/c13-fleet-drain/...`

Seed: 1380.

Expected: claim 16 says accepted work receives its normal reply if it can end within the drain bound. Observed: 16 of 18 operations served, two `53M01` queue sheds, zero drain cuts. Six clients on the draining instance execute short BEGIN/read/COMMIT sequences with 20 ms service, while its shipped queue rule remains active; the drain bound is 31 s.

Judgment: **over-broad claim**, not a drain regression. NOTES.md explicitly retains ordinary queue exits, including shedding, while draining. Work fitting the outer drain bound does not guarantee it fits the queue rule. The original default-queue attacks remain failing; separate 500 ms queue cases test completion without that confounder.

### `TestAdv_16_DefaultQueueSecond`

Command: `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -v -run "^TestAdv_16_DefaultQueueSecond$" ./agent_work/adversarial/c13-fleet-drain/...`

Seed: 1381.

Expected: claim 16 says accepted work receives its normal reply if it can end within the drain bound. Observed: 16 of 18 operations served, two `53M01` queue sheds, zero drain cuts. Six clients on the draining instance execute short BEGIN/read/COMMIT sequences with 20 ms service, while its shipped queue rule remains active; the drain bound is 31 s.

Judgment: **over-broad claim**, not a drain regression. NOTES.md explicitly retains ordinary queue exits, including shedding, while draining. Work fitting the outer drain bound does not guarantee it fits the queue rule. The original default-queue attacks remain failing; separate 500 ms queue cases test completion without that confounder.

### `TestAdv_16_DefaultQueueThird`

Command: `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -v -run "^TestAdv_16_DefaultQueueThird$" ./agent_work/adversarial/c13-fleet-drain/...`

Seed: 1382.

Expected: claim 16 says accepted work receives its normal reply if it can end within the drain bound. Observed: 16 of 18 operations served, two `53M01` queue sheds, zero drain cuts. Six clients on the draining instance execute short BEGIN/read/COMMIT sequences with 20 ms service, while its shipped queue rule remains active; the drain bound is 31 s.

Judgment: **over-broad claim**, not a drain regression. NOTES.md explicitly retains ordinary queue exits, including shedding, while draining. Work fitting the outer drain bound does not guarantee it fits the queue rule. The original default-queue attacks remain failing; separate 500 ms queue cases test completion without that confounder.

### `TestAdv_21_TimeoutNesting`

Command: `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -v -run "^TestAdv_21_TimeoutNesting$" ./agent_work/adversarial/c13-fleet-drain/...`

Seed: 0.

Expected: claim 21 and the validation deliverable require timeouts to nest inside the drain bound and invalid nesting to be refused. Observed: `timeouts.queue_wait=32s` and `timeouts.idle_in_transaction=32s` both parse successfully against the default 31 s drain bound, with warnings.

Judgment: **over-broad claim / acknowledged validation deviation**. The builder chose compatibility with older short-statement configurations over refusal, and recorded the decision. No arithmetic or missing-warning defect is asserted.

### `TestAdv_28_RetryMeasurement`

Command: `PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 170s -v -run "^TestAdv_28_RetryMeasurement$" ./agent_work/adversarial/c13-fleet-drain/...`

Seed: 0.

Expected: every conditional fleet-guarantee row carries a measured number. Observed: the retry-budget row explicitly says “not measured at 3 instances”; there is no three-instance retry-storm result.

Judgment: **deliverable defect (incomplete measurement)**, already declared in SPLIT-REQUEST. It does not establish that the retry policy violates its budget. The three independent core-policy budget attacks pass.

## Execution and scope

- Default evidence: `evidence/default-final.jsonl`; the three preserved original default-queue failures are in `evidence/default-queue.jsonl`. The full default matrix takes about one minute on this host (see package elapsed times in those files), below the three-minute budget. Exit 1 is expected because the claim failures remain.
- Long campaign: `ADV_LONG=1 PATH=/usr/local/go/bin:$PATH go test -json -count=1 -timeout 170s -run "TestAdv_(16_LongDrainCampaign|26_CrossProcessLong)$" ./agent_work/adversarial/c13-fleet-drain/...`. All 60 drain schedules and both fresh-process fingerprints passed; `evidence/long-final.jsonl`.
- Race check: `PATH=/usr/local/go/bin:$PATH go test -race -json -count=1 -timeout 60s -run "^TestAdv_1[34]_" ./agent_work/adversarial/c13-fleet-drain/...`. All six shell/listener attacks passed; `evidence/race.jsonl`.
- The default tests use only standard-library imports plus existing repository APIs. They introduce no module requirements, call no builder test functions, and author their own fleet specs. The supplied first-run helper files were continued, not discarded.
- `evidence/*initial*`, `default.jsonl`, `followup.jsonl`, `shell.jsonl`, and `strengthened.jsonl` are diagnostic development runs, not final verdict sources. Their setup failures were investigated: unsupported fake SQL columns, coupled client/queue config caps, excessive background CSV publication, shell publication synchronization, and a plant not exercised before first reply bytes. The original valid default-queue failures were retained.

## Coverage limits and untested portions

No numbered claim was wholly omitted. Three attacks per claim are not exhaustive proof of every subclause:

- Claims 1–2 use small deterministic fleets, not the builder’s 3,000-connection campaign. Cancellation connections and actual PostgreSQL connection counts are not covered here.
- Claims 4–8 and 11 attack window/cap/placement/recovery behavior at independent workload shapes. They do not re-establish the builder’s exact 80%-load two-thirds goodput band or every stated fairness percentile. Claim 7 exercises three policy cores; the missing three-engine retry storm is reported under claim 28.
- Claim 9 compares transaction, unique-write and shared-read results to direct fake-Postgres execution. Real TLS negotiation and a real Postgres fleet were not run; this harness uses simulator and local shell TCP/admin tests.
- Claims 10, 23 and 26 check CSV round trips, all three instance labels, independent scalar/bucket arithmetic, merge overflow, and process replay. They do not execute DuckDB SQL or mutate the document generator to rerun G8.
- Claims 13–14 check publication and HTTP surfaces after an observed listener close, pre-start drain, repeat drain calls, and an existing connection’s first query. They do not claim coverage of every accept/startup race or actual process signals. The `RunOps` schedule uses relative delays; the existing-connection test is not a proof of an accept one nanosecond before drain.
- Claims 16–20 cover queued/held/coalesced work, held-transaction expiry, repeated drain, client disappearance, abrupt stop accounting and zero-cut drain controls. Retry-pending drain, second OS signals, and all partial-reply interleavings are not exhaustively covered.
- Claim 22 checks loaded-config isolation, no redistribution after a simulated kill, and selected coordination dependency imports. This is not a proof that no possible runtime peer-state channel exists.
- Claim 24 samples all nine listed size gauges across three independently constructed fleet churn shapes. Zero retry/no-share growth in these shapes does not exercise every eviction or retry path.
- Claim 25 attacks three distinct snapshot conservation checks; fleet scenarios invoke the engine/fleet invariant machinery. This run did not delete entire invariant blocks to prove mutation sensitivity of every registered block.
- Claim 27 catches `PlantDrainSkipsUnwritten` using a delayed first reply and an independently authored operation sequence; this is a deterministic canary, not a timed fuzz search.

The known base-branch `TestTierRCoalesceHotKey` failure was neither run nor reported against this chunk. The story-report fleet section and mgctl drain model step remain builder-declared omissions, not newly measured failures in these attack counts.

## Durable knowledge and reusable artifacts

The findings confirm existing NOTES.md limits; no new VM fact or product fix was created. Root STATE.md, docs/knowledge, work-scripts and agent_work/INDEX.md were not edited because the brief permits writes only here. This directory’s STATE.md carries the handoff; summarize.py regenerates this report from the final evidence. No push or merge was performed.
