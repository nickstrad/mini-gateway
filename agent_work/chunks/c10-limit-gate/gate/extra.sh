#!/bin/bash
# Chunk 10 gate extra (G10): the adaptive limit and rate gate chunk's own list.
# 1. scripts/fuzz-plant.sh: every operation fuzz target, FuzzLimitOps and FuzzRateGateOps
#    included, finds its planted ordering bug within the budget (claim 20).
# 2. The planted-bug canaries, run on their own so a skip under -short elsewhere cannot hide
#    them: the floor, the ceiling, the minimum interval, the maximum step, the in-flight rule,
#    the time-at-floor ordering and the GCRA burst bound, eviction and heap (core property
#    runs); the signal source fed queue wait, the pause counted, the statement not reported and
#    the Engine.Invariants blocks (engine); the stall scenario with queue wait as its signal and
#    with the interval plant (scenario, TestCanaryLimitPlantsFailTheStallScenario).
# 3. The join with chunks 11 and 12: the limit's books on every flight exit and with retries,
#    work held back by a lowered limit, the gate before the coalesce stage, Quiesce and the
#    pool-core block, the randomized engine test (300 sequences), the defaults and keys of
#    every chunk together, and the limit's health rule beside the others.
set -u
root=$(cd "$(dirname "$0")/../../../.." && pwd -P)
cd "$root" || exit 2
command -v go >/dev/null 2>&1 || PATH="/usr/local/go/bin:$PATH"
scripts/fuzz-plant.sh || exit 1
go test -count=1 -run '^(TestLimitPlants.*|TestGatePlants.*|TestPlantedOrderingBugs.*|TestShrunk(Limit|Gate).*)$' ./internal/admission || exit 1
go test -count=1 -run '^(TestCanaryLimit.*|TestLimitEngineInvariants.*|TestGateEngineInvariants.*|TestLimitASlowReadingClient.*)$' ./internal/proxy ./test/e2e || exit 1
go test -count=1 -run '^(TestJoinLimit.*|TestJoinGate.*|TestJoinQuiesceChecksTheGateBooks.*|TestJoinInvariantsCatchAPoolCore.*)$' ./internal/proxy || exit 1
go test -count=1 -run '^TestJoin' ./internal/config ./internal/obs/admsrc || exit 1
echo "NOTE: limit and gate canaries, planted fuzz bugs and the join tests caught"
