#!/bin/bash
# storm-loop.sh: run TestTierRRetryStorm many times against real Postgres 17.
#
# Usage: agent_work/chunks/issue1-jitter/storm-loop.sh <runs> <out-dir>
#
# Starts the same three containers as scripts/tier-r.sh (postgres:17; same flags and
# environment variables), named mg-storm-loop-<pid>-{main,burst,scram}, then runs
#   go test -p 1 -count=1 -timeout 10m -v -run '^TestTierRRetryStorm$' ./test/e2e/
# <runs> times, one after the other, each with its own RUN_DIR (<out-dir>/run<i>) and log
# (<out-dir>/run<i>.log). Removes its containers on exit, also on failure or interrupt.
# Prints a summary over this invocation's runs (run1..run<runs>) only: runs passed and failed,
# storms run, storms that were repeats (the "storm <n> of 5: ... no statement lost in flight;
# repeating ..." lines; the fifth miss of a failing arm is not a repeat), each storm's seed
# line, and each storm's lost-statement codes.
# Set MG_RETRY_STORM_SEED to pin storm 1 of every arm to one gap sequence.
#
# Exit status: 0 every run passed, 1 a run failed, 2 usage or setup error.
set -u
set -o pipefail
if [ $# -ne 2 ] || ! [[ $1 =~ ^[1-9][0-9]*$ ]]; then
  echo "usage: $0 <runs> <out-dir>" >&2
  exit 2
fi
runs=$1
out=$2
root=$(cd "$(dirname "$0")/../../.." && pwd -P)
cd "$root" || exit 2
command -v go >/dev/null 2>&1 || PATH="/usr/local/go/bin:$PATH"
command -v docker >/dev/null 2>&1 || { echo "storm-loop.sh: docker is not on PATH" >&2; exit 2; }
docker info >/dev/null 2>&1 || { echo "storm-loop.sh: the Docker daemon is not reachable" >&2; exit 2; }
mkdir -p "$out" || exit 2
out=$(cd "$out" && pwd -P)

image=postgres:17
prefix="mg-storm-loop-$$"
scram_pw=mg-tier-r-scram
names=()
cleanup() {
  local n
  for n in ${names[@]+"${names[@]}"}; do docker rm -f -v "$n" >/dev/null 2>&1 || true; done
  for n in $(docker ps -aq --filter "name=^${prefix}-" 2>/dev/null); do docker rm -f -v "$n" >/dev/null 2>&1 || true; done
}
trap cleanup EXIT
trap 'exit 2' INT TERM

free_port() {
  python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()'
}

start() {
  local name=$1 port=$2; shift 2
  names+=("$name")
  docker run -d --rm --name "$name" -p "127.0.0.1:$port:5432" \
    -e POSTGRES_HOST_AUTH_METHOD=trust -e POSTGRES_PASSWORD=unused \
    "$image" -c shared_buffers=32MB "$@" >/dev/null || { echo "storm-loop.sh: cannot start $name" >&2; return 1; }
}

start_scram() {
  local name=$1 port=$2
  names+=("$name")
  docker run -d --rm --name "$name" -p "127.0.0.1:$port:5432" \
    -e POSTGRES_HOST_AUTH_METHOD=scram-sha-256 -e POSTGRES_PASSWORD="$scram_pw" \
    "$image" -c shared_buffers=32MB -c ssl=on -c ssl_cert_file=/etc/ssl/certs/ssl-cert-snakeoil.pem \
    -c ssl_key_file=/etc/ssl/private/ssl-cert-snakeoil.key >/dev/null || { echo "storm-loop.sh: cannot start $name" >&2; return 1; }
}

wait_ready() {
  local name=$1 i
  for i in $(seq 1 120); do
    if docker exec "$name" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1 \
      && docker exec -e PGPASSWORD="$scram_pw" "$name" psql -h 127.0.0.1 -U postgres -tAc 'SELECT 1' >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.5
  done
  echo "storm-loop.sh: $name did not become ready" >&2
  return 1
}

main_port=$(free_port) && burst_port=$(free_port) && scram_port=$(free_port) || { echo "storm-loop.sh: no free port" >&2; exit 2; }
start "$prefix-main" "$main_port" -c max_connections=600 -c shared_preload_libraries=pg_stat_statements || exit 2
start "$prefix-burst" "$burst_port" -c max_connections=100 -c superuser_reserved_connections=0 || exit 2
start_scram "$prefix-scram" "$scram_port" || exit 2
wait_ready "$prefix-main" || exit 2
wait_ready "$prefix-burst" || exit 2
wait_ready "$prefix-scram" || exit 2
echo "storm-loop: $runs runs, containers $prefix-*, output $out; load average:$(uptime | sed 's/.*load average://')"

passed=0
failed=0
for i in $(seq 1 "$runs"); do
  dir="$out/run$i"
  log="$out/run$i.log"
  mkdir -p "$dir" || exit 2
  if MG_TIER_R=1 MG_TIER_R_PREFIX="$prefix" RUN_DIR="$dir" MG_PG_ADDR="127.0.0.1:$main_port" MG_PG_BURST_ADDR="127.0.0.1:$burst_port" \
    MG_PG_SCRAM_ADDR="127.0.0.1:$scram_port" MG_PG_SCRAM_PASSWORD="$scram_pw" \
    go test -p 1 -count=1 -timeout 10m -v -run '^TestTierRRetryStorm$' ./test/e2e/ >"$log" 2>&1 \
    && grep -qE '^--- PASS: TestTierRRetryStorm ' "$log"; then
    passed=$((passed + 1)); verdict=PASS
  else
    failed=$((failed + 1)); verdict=FAIL
  fi
  echo "run $i: $verdict ($log)"
done

logs=()
for i in $(seq 1 "$runs"); do logs+=("$out/run$i.log"); done
storms=$(cat "${logs[@]}" | grep -cE ': kill gap seed [0-9]+;' || true)
repeats=$(cat "${logs[@]}" | grep -cE 'storm [0-9]+ of [0-9]+: .*no statement lost in flight; repeating' || true)
echo "storm-loop: $passed passed, $failed failed of $runs runs; $storms storms, $repeats repeated (no statement lost in flight)"
for i in $(seq 1 "$runs"); do
  grep -hoE '(off|on)-[0-9]+: (kill gap seed [0-9]+|[0-9]+ kills, [0-9]+ operations, [0-9]+ ok, codes map\[[^]]*\])' "$out/run$i.log" | sed "s/^/run $i: /"
  grep -hoE 'storm [0-9]+ of [0-9]+: .*no statement lost in flight.*' "$out/run$i.log" | sed "s/^/run $i: /"
done
[ "$failed" = 0 ] || exit 1
exit 0
