#!/bin/bash
# Chunk 15 gate extra (G10): the OTLP push adapter's own list.
# 1. The path rule: every path this chunk changed matches allowed-paths.txt and no deny line
#    (base: GATE_BASE or the merge base with main; tip: HEAD, or GATE_PREPROSE at the final
#    stage). A canary feeds the rule a planted component path and an allowed list first.
# 2. The recorded chain check (obs-chain/result.json): it parses, its status is pass, its commit
#    is an ancestor of the tip, the chain's paths are unchanged since that commit, and its image
#    digests equal deploy/obs-dev/images.lock.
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
path_problems "$tmp/changed" || exit 1

res="$here/obs-chain/result.json"
[ -f "$res" ] || { echo "chain: $res is missing; run scripts/obs-chain.sh and commit its result"; exit 1; }
python3 - "$res" deploy/obs-dev/images.lock <<'PY' >"$tmp/chain" || { cat "$tmp/chain"; exit 1; }
import json, sys
r = json.load(open(sys.argv[1]))
if r.get("status") != "pass":
    print("chain: status is %r, not pass" % r.get("status")); sys.exit(1)
lock = sorted(l.strip() for l in open(sys.argv[2]) if l.strip() and not l.startswith("#"))
used = sorted(r.get("images", {}).get("refs", []))
if lock != used:
    print("chain: images %s differ from images.lock %s" % (used, lock)); sys.exit(1)
print(r["commit"])
PY
commit=$(tail -n 1 "$tmp/chain")
git merge-base --is-ancestor "$commit" "$tip" || { echo "chain: result commit $commit is not an ancestor of $tip"; exit 1; }
chain_paths=(internal/obs/otlp internal/shell internal/config cmd/mini-gateway deploy/obs-dev scripts/obs-chain.sh test/analysis/obs-chain)
if ! git diff --quiet "$commit" "$tip" -- "${chain_paths[@]}" ':(glob)test/e2e/c15_*'; then
  echo "chain: the chain's paths changed since $commit; run scripts/obs-chain.sh again:"
  git diff --name-only "$commit" "$tip" -- "${chain_paths[@]}" ':(glob)test/e2e/c15_*'
  exit 1
fi

go test -count=1 -run '^(TestThe.*Plant.*|TestTheCatalogEqualityCatches.*|TestFoldingFollowsPromtext.*|TestHealthIsDegradedExactly.*|TestThePlantedNetImportIsCaught)$' ./internal/obs/otlp/ || exit 1
go test -count=1 -race -run '^TestThe.*Plant.*$' ./internal/obs/otlp/otlphttp/ || exit 1
go test -count=1 -run '^(TestOTLPLeavesTheSimulatedDataPathUntouched|TestChargingTheReceiverDelayToTheEngineChangesTheDigests)$' ./test/e2e/ || exit 1
go test -count=1 -run '^(TestEveryBaseDeclarationIsUnchangedAndAdditionsAreUnderObs|TestTheStabilityRuleCatches.*)$' ./internal/obs/catalog/ || exit 1
echo "NOTE: path rule green over $(wc -l <"$tmp/changed") paths; chain result $commit held; OTLP canaries caught"
