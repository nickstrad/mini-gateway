#!/bin/bash
# Shows that each operation fuzz target finds its planted ordering bug within FUZZ_SECONDS
# (default 20, the gate's fuzz budget):
#   FuzzEngineOps (chunk 6): with MG_FUZZ_PLANT=queued-vanish the engine leaves a queue slot
#     taken when a client vanishes while its request is queued (proxy.PlantQueuedVanishKeepsSlot).
#     The minimised input is test/e2e/testdata/shrunk/queued-vanish.faults, replayed by
#     TestShrunkQueuedVanishScenarioReplays.
#   FuzzPoolOps (chunk 7): with MG_FUZZ_PLANT=reset-clears-suspect the pool core clears the
#     suspect flag when a reset completes, so a connection marked suspect while it was lent is
#     lent again without a check (pool.PlantResetClearsSuspect). The reference model reports
#     the lost flag as soon as it is lost, also while it settles the run, so ordinary inputs
#     reach it; no committed seed fails on its own. The shrunk operations are
#     resetClearsSuspectOps, replayed by TestShrunkResetClearsSuspectOrderingBugReplays.
#   FuzzAdmissionOps (chunk 8): with MG_FUZZ_PLANT=admission-remove-order a removal from the
#     middle of a tenant queue swaps the tail into the hole (admission.PlantRemoveSwapsTail), so
#     the queue order no longer matches the reference model. The seed corpus does not trigger
#     it; the fuzzer must.
#   FuzzCoalesceOps (chunk 11): with MG_FUZZ_PLANT=coalesce-leaver-result a waiter that leaves a
#     flight is dropped from the waiter index but stays on the flight's list, so a cancel at the
#     instant the result arrives still gets the shared result (coalesce.PlantLeaverGetsResult).
#     The table's own check (waiters on flights against members) or the driver (a waiter answered
#     after it left) reports it.
#   FuzzRetryOps (chunk 12): with MG_FUZZ_PLANT=retry-withdraw-first the retry budget withdraws a
#     token before it checks whether the failure may be retried at all (retry.PlantWithdrawFirst),
#     so a refused failure still costs budget and the level no longer matches the reference model.
#     A committed seed already reaches it.
#   FuzzFairnessOps (chunk 9): with MG_FUZZ_PLANT=fairness-unpop-turn an Unpop puts the request
#     back but keeps its tenant's round-robin turn (admission.FairPlantUnpopKeepsTurn), so the
#     next choice of tenant no longer matches the fairness reference model. The seed corpus
#     does not trigger it (TestPlantedUnpopTurnBugIsCaughtByTheFairnessModel holds that); the
#     fuzzer must.
#   FuzzLimitOps (chunk 10): with MG_FUZZ_PLANT=limit-account-after the adaptive limit accounts
#     time at its floor after applying a signal instead of before it
#     (admission.LimitPlantAccountAfter), so the time at floor no longer matches the reference
#     model. Shrunk: TestShrunkLimitAccountAfterReplays.
#   FuzzRateGateOps (chunk 10): with MG_FUZZ_PLANT=gate-heap-fix the rate gate does not restore
#     the order of its eviction heap after a tenant's theoretical arrival time moves
#     (admission.GatePlantNoHeapFix), so at the state cap a newcomer is refused while a state
#     with no debt is held, or a sweep stops at a root with debt and leaves paid-off states behind
#     ("after a sweep N states"). Shrunk: TestShrunkGateHeapFixReplays.
#   FuzzEngineOps (drain): with MG_FUZZ_PLANT=drain-unwritten a drain that begins after a lend
#     and before the first byte of its reply leaves that request out of the drain's books
#     (proxy.PlantDrainSkipsUnwritten), so the requests counted since the drain began no longer
#     equal those open at its start plus those received since. No committed seed reaches it.
# Every switch is reachable from tests only.
#
# Usage: scripts/fuzz-plant.sh
# Each run starts from the committed seed corpus with an empty fuzz cache, so earlier runs
# cannot change how fast it finds the bug. Any failing input a run writes under the package's
# testdata/fuzz/<target>/ is removed afterwards (it is a planted bug, not a finding).
# Exit status: 0 every planted bug was found in time, 1 one was not, 2 setup error.
set -u
set -o pipefail
root=$(cd "$(dirname "$0")/.." && pwd -P)
cd "$root" || exit 2
command -v go >/dev/null 2>&1 || PATH="/usr/local/go/bin:$PATH"
secs=${FUZZ_SECONDS:-20}
notes=()

plant() {
  local target=$1 pkg=$2 value=$3 pattern=$4 what=$5
  local corpus="$pkg/testdata/fuzz/$target"
  local before log cache start rc took
  before=$(ls "$corpus" 2>/dev/null | sort)
  log=$(mktemp)
  cache=$(mktemp -d)
  start=$(date +%s)
  MG_FUZZ_PLANT=$value go test -count=1 -run '^$' -fuzz "^${target}\$" -fuzztime "${secs}s" "./$pkg" -args -test.fuzzcachedir="$cache" >"$log" 2>&1
  rc=$?
  took=$(( $(date +%s) - start ))
  rm -rf "$cache"
  for f in $(ls "$corpus" 2>/dev/null | sort); do
    grep -qxF "$f" <<<"$before" || rm -f "$corpus/$f"
  done
  [ -d "$corpus" ] && [ -z "$(ls -A "$corpus")" ] && rmdir "$corpus" "$(dirname "$corpus")" "$(dirname "$(dirname "$corpus")")" 2>/dev/null
  if [ "$rc" = 0 ] || ! grep -qE "$pattern" "$log"; then
    tail -n 20 "$log"
    rm -f "$log"
    echo "fuzz-plant: $target did not find the planted $what bug in ${secs}s" >&2
    return 1
  fi
  rm -f "$log"
  notes+=("$target found the planted $what bug after ${took}s")
  return 0
}

fail=0
plant FuzzEngineOps test/e2e queued-vanish 'queue holds' queue-slot || fail=1
plant FuzzPoolOps internal/pool reset-clears-suspect 'lent suspect' reset-clears-suspect || fail=1
plant FuzzAdmissionOps internal/admission admission-remove-order 'position [0-9]+: core|reference' remove-order || fail=1
plant FuzzCoalesceOps internal/coalesce coalesce-leaver-result 'left its flight|waiters on flights' leaver-result || fail=1
plant FuzzRetryOps internal/retry retry-withdraw-first 'reference|withdrawn for' withdraw-first || fail=1
plant FuzzFairnessOps internal/admission fairness-unpop-turn 'the model gives|rounds [0-9]+, model' unpop-turn || fail=1
plant FuzzLimitOps internal/admission limit-account-after 'time at floor [0-9]+, the model gives' limit-account-after || fail=1
plant FuzzEngineOps test/e2e drain-unwritten 'drain: [0-9]+ requests counted since the drain began' drain-unwritten || fail=1
plant FuzzRateGateOps internal/admission gate-heap-fix 'the reference model gives|out of order|after a sweep [0-9]+ states' gate-heap-fix || fail=1
[ "$fail" = 0 ] || exit 1
note=$(printf '%s; ' "${notes[@]}")
echo "NOTE: ${note%; } (budget ${secs}s each)"
