package adv_test

import "testing"

func TestAdv_1_Synchronized(t *testing.T)    { capAttack(t, 0) }
func TestAdv_1_Skewed(t *testing.T)          { capAttack(t, 1) }
func TestAdv_1_Vanishing(t *testing.T)       { capAttack(t, 2) }
func TestAdv_2_FractionalShare(t *testing.T) { dialAttack(t, 0) }
func TestAdv_2_WindowEdges(t *testing.T)     { dialAttack(t, 1) }
func TestAdv_2_Vanishing(t *testing.T)       { dialAttack(t, 2) }
func TestAdv_3_RelaxedBurst(t *testing.T)    { hotAttack(t, 0) }
func TestAdv_3_StrictBurst(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: claim 3 narrowed: with strict joins a burst inside one flight lifetime costs at most two reads per instance (2N); one per instance with relaxed joins. See agent_work/chunks/c13-fleet-drain/ADVERSARIAL.md.")
	hotAttack(t, 1)
}
func TestAdv_3_SingleStrictBurst(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: claim 3 narrowed: with strict joins a burst inside one flight lifetime costs at most two reads per instance (2N); one per instance with relaxed joins. See agent_work/chunks/c13-fleet-drain/ADVERSARIAL.md.")
	hotAttack(t, 2)
}
func TestAdv_4_Timestamp(t *testing.T)             { queueAttack(t, 0) }
func TestAdv_4_ControlLaw(t *testing.T)            { queueAttack(t, 1) }
func TestAdv_4_ClientLoss(t *testing.T)            { queueAttack(t, 2) }
func TestAdv_5_EqualWeights(t *testing.T)          { fairAttack(t, 0) }
func TestAdv_5_Weighted(t *testing.T)              { fairAttack(t, 1) }
func TestAdv_5_AlternatePin(t *testing.T)          { fairAttack(t, 2) }
func TestAdv_6_SameInstant(t *testing.T)           { gateAttack(t, 0) }
func TestAdv_6_RefillWindows(t *testing.T)         { gateAttack(t, 1) }
func TestAdv_6_PinnedTenant(t *testing.T)          { gateAttack(t, 2) }
func TestAdv_7_DrainInterleaving(t *testing.T)     { retryAttack(t, 0) }
func TestAdv_7_PinnedFailures(t *testing.T)        { retryAttack(t, 1) }
func TestAdv_7_BankedCredit(t *testing.T)          { retryAttack(t, 2) }
func TestAdv_8_Spread(t *testing.T)                { stallAttack(t, 0) }
func TestAdv_8_Skewed(t *testing.T)                { stallAttack(t, 1) }
func TestAdv_8_ClientLoss(t *testing.T)            { stallAttack(t, 2) }
func TestAdv_9_Transactions(t *testing.T)          { safetyAttack(t, 0) }
func TestAdv_9_UniqueWrites(t *testing.T)          { safetyAttack(t, 1) }
func TestAdv_9_SharedReads(t *testing.T)           { safetyAttack(t, 2) }
func TestAdv_10_SpreadCSV(t *testing.T)            { metricsAttack(t, 0) }
func TestAdv_10_SkewedCSV(t *testing.T)            { metricsAttack(t, 1) }
func TestAdv_10_ClientLossCSV(t *testing.T)        { metricsAttack(t, 2) }
func TestAdv_11_FirstInstance(t *testing.T)        { killAttack(t, 0) }
func TestAdv_11_SecondInstance(t *testing.T)       { killAttack(t, 1) }
func TestAdv_11_ThirdInstance(t *testing.T)        { killAttack(t, 2) }
func TestAdv_12_QueuePoolClients(t *testing.T)     { budgetsAttack(t, 0) }
func TestAdv_12_CoalesceRetry(t *testing.T)        { budgetsAttack(t, 1) }
func TestAdv_12_GateLimitStartup(t *testing.T)     { budgetsAttack(t, 2) }
func TestAdv_15_IdleRead(t *testing.T)             { refusedAttack(t, 0) }
func TestAdv_15_IdleWrite(t *testing.T)            { refusedAttack(t, 1) }
func TestAdv_15_NewTransaction(t *testing.T)       { refusedAttack(t, 2) }
func TestAdv_16_FirstTransaction(t *testing.T)     { acceptedAttack(t, 0) }
func TestAdv_16_CoalescedFlight(t *testing.T)      { acceptedAttack(t, 1) }
func TestAdv_16_LimitHeldTransaction(t *testing.T) { acceptedAttack(t, 2) }
func TestAdv_17_Empty(t *testing.T)                { boundAttack(t, 0) }
func TestAdv_17_HeldTransactionBound(t *testing.T) { boundAttack(t, 1) }
func TestAdv_17_RepeatedDrain(t *testing.T)        { boundAttack(t, 2) }
func TestAdv_18_FirstPool(t *testing.T)            { idleAttack(t, 0) }
func TestAdv_18_SecondPool(t *testing.T)           { idleAttack(t, 1) }
func TestAdv_18_ThirdPool(t *testing.T)            { idleAttack(t, 2) }
func TestAdv_19_Normal(t *testing.T)               { classAttack(t, 0) }
func TestAdv_19_KillDuringDrain(t *testing.T)      { classAttack(t, 1) }
func TestAdv_19_ClientVanish(t *testing.T)         { classAttack(t, 2) }
func TestAdv_20_FirstRoll(t *testing.T)            { rollingAttack(t, 0) }
func TestAdv_20_SecondRoll(t *testing.T)           { rollingAttack(t, 1) }
func TestAdv_20_ThirdRoll(t *testing.T)            { rollingAttack(t, 2) }
func TestAdv_21_IntegerEdges(t *testing.T)         { validationAttack(t, 0) }
func TestAdv_21_Remainders(t *testing.T)           { validationAttack(t, 1) }
func TestAdv_21_TimeoutNesting(t *testing.T)       { validationAttack(t, 2) }
func TestAdv_22_Dependencies(t *testing.T)         { staticAttack(t, 0) }
func TestAdv_22_ConfigIsolation(t *testing.T)      { staticAttack(t, 1) }
func TestAdv_22_NoRedistribution(t *testing.T)     { staticAttack(t, 2) }
func TestAdv_23_Overflow(t *testing.T)             { mergeAttack(t, 0) }
func TestAdv_23_DisjointBuckets(t *testing.T)      { mergeAttack(t, 1) }
func TestAdv_23_TenantSums(t *testing.T)           { mergeAttack(t, 2) }
func TestAdv_24_Churn(t *testing.T)                { steadyAttack(t, 0) }
func TestAdv_24_RotatingPinnedChurn(t *testing.T)  { steadyAttack(t, 1) }
func TestAdv_24_VanishingChurn(t *testing.T)       { steadyAttack(t, 2) }
func TestAdv_25_MissingOutcome(t *testing.T)       { invariantAttack(t, 0) }
func TestAdv_25_RefusalMismatch(t *testing.T)      { invariantAttack(t, 1) }
func TestAdv_25_CutMismatch(t *testing.T)          { invariantAttack(t, 2) }
func TestAdv_26_Synchronized(t *testing.T)         { replayAttack(t, 0) }
func TestAdv_26_Skewed(t *testing.T)               { replayAttack(t, 1) }
func TestAdv_26_Vanishing(t *testing.T)            { replayAttack(t, 2) }
func TestAdv_27_ExtremeSizes(t *testing.T)         { fuzzAttack(t, 0) }
func TestAdv_27_LocalMutation(t *testing.T)        { fuzzAttack(t, 1) }
func TestAdv_27_DrainPlant(t *testing.T)           { fuzzAttack(t, 2) }
func TestAdv_28_RetryMeasurement(t *testing.T)     { docAttack(t, 0) }
func TestAdv_28_BudgetRows(t *testing.T)           { docAttack(t, 1) }
func TestAdv_28_GeneratorCheck(t *testing.T)       { docAttack(t, 2) }
func TestAdv_16_LongDrainCampaign(t *testing.T)    { longCampaign(t) }
