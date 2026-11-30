#!/bin/bash
# Soak: a long steady-state run that asserts nothing grows (memory, goroutines, fds, queues, tables).
#
# Usage: scripts/soak.sh
#   SOAK_MINUTES=30     length of the real-binary part (default 30)
#   SOAK_SEGMENT=1m     a new window of 4 of the 8 tenants every segment (tenant churn)
#   SOAK_SKIP_SIM=1     skip the tier S part
#   RUN_DIR=<dir>       where both parts write (default /tmp/mini-gateway-soak/<time>)
#   VERBOSE=1           raw output
# Part 1: the real binary for SOAK_MINUTES under the load tool at a quarter of calibrated capacity,
# under the benchmark lock (scripts/bench.sh with BENCH_PHASE=soak); the gateway's size gauges and
# process levels are compared at three points (test/analysis/bench/sql/14-soak.sql).
# Part 2: TestSoakFleetSteadyStateLong (tier S, 300 s virtual) and test/analysis/fleet-steady-state/*.sql
# over its runs.
# Exit status: 0 green, 1 a check failed, 2 usage or setup error.
set -u
set -o pipefail
root=$(cd "$(dirname "$0")/.." && pwd -P)
PATH="$PATH:/usr/local/go/bin"
GO=${SOAK_GO:-go}
minutes=${SOAK_MINUTES:-30}
segment=${SOAK_SEGMENT:-1m}
verbose=${VERBOSE:-0}
[ $# -eq 0 ] || { [ "$1" = "-h" ] || [ "$1" = "--help" ] && { sed -n '2,15p' "$0"; exit 0; }; sed -n '2,15p' "$0" >&2; exit 2; }
[[ "$minutes" =~ ^[1-9][0-9]*$ ]] || { echo "soak: SOAK_MINUTES=$minutes (want a positive integer)" >&2; exit 2; }
[[ "$segment" =~ ^[1-9][0-9]*(s|m)$ ]] || { echo "soak: SOAK_SEGMENT=$segment (want a duration such as 60s or 1m)" >&2; exit 2; }
command -v "$GO" >/dev/null 2>&1 || { echo "soak: go is not installed" >&2; exit 2; }
out=${RUN_DIR:-/tmp/mini-gateway-soak/$(date -u +%Y%m%dT%H%M%SZ)}
mkdir -p "$out" || { echo "soak: cannot create $out" >&2; exit 2; }
fail=0
start=$(date +%s)
echo "soak: part 1, the real binary for $minutes min (segments of $segment), $out/real"
rc=0
BENCH_PHASE=soak BENCH_SOAK_MINUTES=$minutes BENCH_SOAK_SEGMENT=$segment RUN_DIR="$out/real" VERBOSE=$verbose \
  "$root/scripts/bench.sh" >"$out/real.log" 2>&1 || rc=$?
grep -E '^(ok|FAIL|VERDICT|bench:|Calibration)' "$out/real.log" | sed 's/^/  /'
if [ $rc -ne 0 ]; then
  echo "soak: part 1 failed (exit $rc); the end of $out/real.log:"
  tail -n 30 "$out/real.log" | sed 's/^/  /'
  [ $rc -eq 2 ] && exit 2
  fail=1
fi
if [ "${SOAK_SKIP_SIM:-0}" != 1 ]; then
  echo "soak: part 2, TestSoakFleetSteadyStateLong (tier S), $out/sim"
  mkdir -p "$out/sim"
  rc=0
  (cd "$root" && RUN_DIR="$out/sim" "$GO" test -count=1 -timeout 40m -run '^TestSoakFleetSteadyStateLong$' -v ./test/e2e/) >"$out/sim.log" 2>&1 || rc=$?
  if [ "$verbose" = 1 ]; then cat "$out/sim.log"; fi
  if [ $rc -ne 0 ] || ! grep -q -- '--- PASS: TestSoakFleetSteadyStateLong' "$out/sim.log"; then
    echo "  FAIL TestSoakFleetSteadyStateLong (exit $rc):"
    grep -E -- '--- FAIL|\.go:[0-9]+:|REPLAY:' "$out/sim.log" | head -n 40 | sed 's/^/    /'
    fail=1
  else
    echo "  ok   TestSoakFleetSteadyStateLong $(grep -- '--- PASS: TestSoakFleetSteadyStateLong' "$out/sim.log" | sed 's/.*(\(.*\))/\1/')"
    if ! "$root/scripts/csv-assert.sh" "$out/sim" "$root"/test/analysis/fleet-steady-state/*.sql >"$out/sim-sql.log" 2>&1; then
      echo "  FAIL the tier S soak's SQL assertions:"
      tail -n 20 "$out/sim-sql.log" | sed 's/^/    /'
      fail=1
    else
      echo "  ok   the tier S soak's SQL assertions"
    fi
  fi
fi
echo "soak: $(( $(date +%s) - start )) s, $([ $fail -eq 0 ] && echo PASS || echo FAIL)"
exit $fail
