#!/bin/bash
# Chunk 15 gate extra (G10): the OTLP push adapter's own list.
# 1. The path rule: every path this chunk changed matches allowed-paths.txt and no deny line
#    (base: GATE_BASE or the merge base with main; tip: HEAD, or GATE_PREPROSE at the final
#    stage). A canary feeds the rule a planted component path and an allowed list first. The
#    chunk's own adversarial directory (merged from the adversary's branch) is exempt only while
#    it is unchanged since the adversary's last commit.
# 2. The recorded chain check (obs-chain/result.json), held by gate/hold.py: schema and version,
#    status pass, every check pass, a clean tree, a full commit id that is an ancestor of the tip,
#    the chain's paths unchanged since that commit, image refs and digests equal to
#    deploy/obs-dev/images.lock. Its canaries plant each tampering class first.
# 3. The chunk's canaries on their own: core and runner plants, the catalog equality and the
#    tier S data path.
set -u
root=$(cd "$(dirname "$0")/../../../.." && pwd -P)
cd "$root" || exit 2
command -v go >/dev/null 2>&1 || PATH="/usr/local/go/bin:$PATH"
here=agent_work/chunks/c15-otlp
rules="$here/gate/allowed-paths.txt"

# path_problems <file of paths>: prints each path the rule refuses; exit 1 if any.
path_problems() {
  local p bad=0 ok re
  while IFS= read -r p; do
    [ -n "$p" ] || continue
    ok=0
    while read -r kind re; do
      [ "$kind" = allow ] && printf '%s\n' "$p" | grep -Eq -- "$re" && ok=1
    done < <(grep -E '^allow ' "$rules")
    while read -r kind re; do
      [ "$kind" = deny ] && printf '%s\n' "$p" | grep -Eq -- "$re" && ok=0
    done < <(grep -E '^deny ' "$rules")
    if [ $ok = 0 ]; then echo "path rule: $p is outside chunk 15's paths"; bad=1; fi
  done <"$1"
  return $bad
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
printf 'internal/obs/otlp/otlp.go\ninternal/pool/pool.go\n' >"$tmp/planted"
if path_problems "$tmp/planted" >/dev/null; then echo "canary: the path rule passed internal/pool/pool.go"; exit 1; fi
printf 'internal/obs/otlp/otlp.go\ninternal/obs/fleetsrc/fleetsrc.go\n' >"$tmp/planted"
if path_problems "$tmp/planted" >/dev/null; then echo "canary: the path rule ignored a deny line"; exit 1; fi
printf 'internal/obs/otlp/otlp.go\nagent_work/adversarial/c13-fleet-drain/RESULTS.md\n' >"$tmp/planted"
if path_problems "$tmp/planted" >/dev/null; then echo "canary: the path rule passed another chunk's adversarial file"; exit 1; fi
printf 'internal/obs/otlp/otlp.go\ndeploy/obs-dev/otelcol.yaml\ntest/e2e/c15_tierr_test.go\n' >"$tmp/allowed"
path_problems "$tmp/allowed" || { echo "canary: the path rule refused allowed paths"; exit 1; }

base=${GATE_BASE:-$(git merge-base HEAD main)} || exit 2
tip=HEAD
if [ "${GATE_STAGE:-build}" = final ]; then
  [ -n "${GATE_PREPROSE:-}" ] || { echo "GATE_STAGE=final needs GATE_PREPROSE"; exit 2; }
  tip=$GATE_PREPROSE
fi
git diff --name-only --no-renames "$base" "$tip" >"$tmp/changed" || exit 2
[ -s "$tmp/changed" ] || { echo "path rule: no changed paths between $base and $tip"; exit 1; }
adv=agent_work/adversarial/c15-otlp
adv_commit=0848231
if grep -q "^$adv/" "$tmp/changed"; then
  git merge-base --is-ancestor "$adv_commit" "$tip" && git diff --quiet "$adv_commit" "$tip" -- "$adv" ||
    { echo "path rule: $adv changed after the adversary's commit $adv_commit"; git diff --name-only "$adv_commit" "$tip" -- "$adv"; exit 1; }
  grep -v "^$adv/" "$tmp/changed" >"$tmp/judged"
  mv "$tmp/judged" "$tmp/changed"
fi
path_problems "$tmp/changed" || exit 1

res="$here/obs-chain/result.json"
[ -f "$res" ] || { echo "chain: $res is missing; run scripts/obs-chain.sh and commit its result"; exit 1; }
python3 "$here/gate/hold.py" --canaries "$res" deploy/obs-dev/images.lock "$tip" || { echo "canary: the chain-result hold passed a tampered or stale result"; exit 1; }
python3 "$here/gate/hold.py" "$res" deploy/obs-dev/images.lock "$tip" >"$tmp/chain" || { cat "$tmp/chain"; exit 1; }
commit=$(tail -n 1 "$tmp/chain")

go test -count=1 -run '^(TestThe.*Plant.*|TestTheCatalogEqualityCatches.*|TestFoldingFollowsPromtext.*|TestHealthIsDegradedExactly.*|TestThePlantedNetImportIsCaught)$' ./internal/obs/otlp/ || exit 1
go test -count=1 -race -run '^TestThe.*Plant.*$' ./internal/shell/otlphttp/ || exit 1
go test -count=1 -race -run '^(TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs|TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing)$' ./internal/shell/ || exit 1
go test -count=1 -run '^(TestOTLPLeavesTheSimulatedDataPathUntouched|TestChargingTheReceiverDelayToTheEngineChangesTheDigests)$' ./test/e2e/ || exit 1
go test -count=1 -run '^(TestEveryBaseDeclarationIsUnchangedAndAdditionsAreUnderObs|TestTheStabilityRuleCatches.*)$' ./internal/obs/catalog/ || exit 1
echo "NOTE: path rule green over $(wc -l <"$tmp/changed") paths; chain result $commit held; OTLP canaries caught"
