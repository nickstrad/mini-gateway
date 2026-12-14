#!/bin/bash
# Observability chain: the proxy's OTLP push through an OpenTelemetry Collector into Prometheus,
# compared number for number with the CSV flush of the same run (PLAN.md section 7.9, chunk 15).
#
# Usage: scripts/obs-chain.sh
# Needs Docker with compose, DuckDB 2.x (duckdb on PATH or /root/.local/bin/duckdb), Go, jq and
# python3. On demand only; not a gate stage.
#
# Environment:
#   RUN_DIR=<dir>   where the CSV runs, the logs and the result go (default /tmp/mg-obs-chain-<pid>)
#   RESULT=<file>   the result file (JSON; default $RUN_DIR/result.json)
#   VERBOSE=1       print the whole go test log and the container logs, not only the check lines
#   DUCKDB=<path>   the DuckDB command-line tool
#   OBS_CHAIN_OTLP_PORT, OBS_CHAIN_PROM_PORT   fixed 127.0.0.1 ports (default: two free ports)
#
# What it does: a compose project of its own (mg-obs-chain-<pid>, deploy/obs-dev's files) on free
# 127.0.0.1 ports; the Collector's `validate` on deploy/obs-dev/otelcol.yaml; then TestObsChain
# (test/e2e, MG_OBS_CHAIN=1) runs the real binary against a real Postgres 17: one instance with the
# Collector stopped and paused mid-run, then three instances; it compares Prometheus with DuckDB
# over the CSV runs and writes the result. Everything it started is removed on exit, INT and TERM.
#
# Exit status: 0 green, 1 a check failed, 2 usage or setup error.
set -u
set -o pipefail
root=$(cd "$(dirname "$0")/.." && pwd -P)
cd "$root" || exit 2
if [ $# -ne 0 ]; then
  sed -n '2,22p' "$0" | sed 's/^# \{0,1\}//' >&2
  exit 2
fi
command -v go >/dev/null 2>&1 || PATH="/usr/local/go/bin:$PATH"
command -v duckdb >/dev/null 2>&1 || PATH="$PATH:$HOME/.local/bin"
setup() { echo "obs-chain: setup: $*" >&2; exit 2; }
for c in docker go jq python3 curl git; do command -v "$c" >/dev/null 2>&1 || setup "$c is not on PATH"; done
duck=${DUCKDB:-$(command -v duckdb || true)}
[ -n "$duck" ] && [ -x "$duck" ] || setup "duckdb is not installed (the pinned family is 2.x)"
[[ "$("$duck" --version 2>/dev/null | head -n1)" =~ ^v2\.[0-9]+\. ]] || setup "duckdb $("$duck" --version 2>/dev/null | head -n1) is not the pinned family 2.x"
docker compose version >/dev/null 2>&1 || setup "docker compose is not available"
docker info >/dev/null 2>&1 || setup "the Docker daemon is not reachable"

project=mg-obs-chain-$$
RUN_DIR=${RUN_DIR:-/tmp/$project}
RESULT=${RESULT:-$RUN_DIR/result.json}
mkdir -p "$RUN_DIR" || setup "cannot create $RUN_DIR"
rm -f "$RESULT"
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()'; }
export MG_OBS_PROJECT=$project MG_OBS_OTLP_PORT=${OBS_CHAIN_OTLP_PORT:-$(free_port)} MG_OBS_PROM_PORT=${OBS_CHAIN_PROM_PORT:-$(free_port)}
. "$root/deploy/obs-dev/env.sh"
gopid=""

descendants() {
  local p
  for p in $(ps -o pid= --ppid "$1" 2>/dev/null); do
    echo "$p"
    descendants "$p"
  done
}

cleanup() {
  local rc=$? kids
  trap - EXIT INT TERM
  if [ -n "$gopid" ] && kill -0 "$gopid" 2>/dev/null; then
    kids=$(descendants "$gopid")
    kill -TERM "$gopid" $kids 2>/dev/null
    for _ in $(seq 1 40); do kill -0 "$gopid" 2>/dev/null || break; sleep 0.25; done
    kill -KILL "$gopid" $kids 2>/dev/null
  fi
  if [ "${VERBOSE:-}" = 1 ]; then "${obs_compose[@]}" logs --no-color >&2 2>&1 || true; fi
  "${obs_compose[@]}" logs --no-color >"$RUN_DIR/containers.log" 2>&1 || true
  obs_down || echo "obs-chain: something of project $project could not be removed" >&2
  exit "$rc"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

started=$(date -u +%Y-%m-%dT%H:%M:%SZ)
load_start=$(cut -d' ' -f1-3 /proc/loadavg)
t0=$SECONDS
"${obs_compose[@]}" run --rm --no-deps -T otelcol validate --config=/etc/otelcol/config.yaml </dev/null >"$RUN_DIR/validate.log" 2>&1 \
  || { cat "$RUN_DIR/validate.log" >&2; setup "the Collector refused deploy/obs-dev/otelcol.yaml"; }
echo "obs-chain: pass validate                           otelcol.yaml accepted by the pinned Collector"
"${obs_compose[@]}" up -d --quiet-pull >"$RUN_DIR/compose.log" 2>&1 || { cat "$RUN_DIR/compose.log" >&2; setup "docker compose up failed"; }
obs_wait_target 60 || setup "Prometheus did not report the Collector target up"

refs=$(grep -v '^#' deploy/obs-dev/images.lock | grep -v '^$')
digests=""
for r in $refs; do
  d=$(docker image inspect --format '{{index .RepoDigests 0}}' "${r%@*}" 2>/dev/null) || setup "image ${r%@*} is not pulled"
  digests="$digests $d"
done
clean=false
[ -z "$(git status --porcelain)" ] && clean=true
meta=$(jq -cn --arg commit "$(git rev-parse HEAD)" --argjson clean "$clean" --arg refs "$refs" --arg digests "$digests" \
  --arg load "$load_start" '{commit: $commit, tree_clean: $clean, images: {refs: ($refs | split("\n")), digests: ($digests | split(" ") | map(select(. != "")))}, load_start: $load}') \
  || setup "cannot build the run metadata"

echo "obs-chain: running TestObsChain (log $RUN_DIR/go-test.log)"
MG_OBS_CHAIN=1 DUCKDB="$duck" OBS_CHAIN_OTLP="http://127.0.0.1:$MG_OBS_OTLP_PORT/v1/metrics" OBS_CHAIN_PROM="http://127.0.0.1:$MG_OBS_PROM_PORT" \
  OBS_CHAIN_COLLECTOR="$project-otelcol" OBS_CHAIN_PROJECT="$project" OBS_CHAIN_DIR="$RUN_DIR" OBS_CHAIN_RESULT="$RESULT" OBS_CHAIN_META="$meta" \
  go test -count=1 -timeout 15m -v -run '^TestObsChain$' ./test/e2e >"$RUN_DIR/go-test.log" 2>&1 &
gopid=$!
wait "$gopid"
gorc=$?
gopid=""
if [ "${VERBOSE:-}" = 1 ]; then cat "$RUN_DIR/go-test.log"; else grep '^obs-chain:' "$RUN_DIR/go-test.log"; fi
if [ ! -s "$RESULT" ]; then
  tail -n 20 "$RUN_DIR/go-test.log" >&2
  echo "obs-chain: fail no result file (go test exit $gorc)"
  echo "VERDICT: FAIL (started $started, $((SECONDS - t0)) s)"
  exit 1
fi
status=$(jq -r .status "$RESULT" 2>/dev/null)
if [ "$status" = pass ] && [ "$gorc" = 0 ]; then
  echo "VERDICT: PASS ($(jq '.checks | length' "$RESULT") checks, $((SECONDS - t0)) s, result $RESULT)"
  exit 0
fi
echo "VERDICT: FAIL (status ${status:-unreadable}, go test exit $gorc, $((SECONDS - t0)) s, result $RESULT)"
exit 1
