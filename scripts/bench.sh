#!/bin/bash
# Benchmarks: the load tool against the real binary on real Postgres 17 (PLAN.md section 11).
#
# Usage: scripts/bench.sh            run a campaign, then its report
#   BENCH_PHASE=pilot|main|soak  pilot: each baseline arm against its A/A copy; main (default): every arm;
#                            soak: one gateway for BENCH_SOAK_MINUTES (30) with tenant churn (scripts/soak.sh)
#   BENCH_ONLY=b1,b2h,...    benchmarks to run (b1 b2h b2z b3 b4 b4s b5; default all of the phase)
#   BENCH_REPS=N             runs per arm (default 10)
#   BENCH_SCALE=P            run lengths in percent of the declared ones (default 100)
#   BENCH_SEED=N             order and plan seed (default 14)
#   BENCH_MARGINS=file       the margins file (default test/analysis/bench/margins.csv; main needs it committed)
#   BENCH_REPORT=dir         no campaign: print the report over the campaign already in dir
#   BENCH_ARCHIVE=file       after the report, write the reduced campaign as a .tar.gz
#   BENCH_EVIDENCE=file      after the report, write the evidence pack (20-evidence.sql) as CSV
#   RUN_DIR=dir              where the campaign is written (default /tmp/mini-gateway-bench/<phase>-<time>)
#   VERBOSE=1                the raw output of every step
# The whole run holds an exclusive flock on /tmp/mini-gateway-bench.lock (BENCH_LOCK); a second
# invocation waits for it and says who holds it.
# Exit status: 0 every check ran and every validity rule held (inconclusive or against verdicts are
# results), 1 a check failed or the campaign was invalid, 2 usage or setup error.
set -u
set -o pipefail
root=$(cd "$(dirname "$0")/.." && pwd -P)
sqldir="$root/test/analysis/bench/sql"
pinned='^v2\.[0-9]+\.'
command -v duckdb >/dev/null 2>&1 || PATH="$PATH:$HOME/.local/bin"
PATH="$PATH:/usr/local/go/bin"
GO=${BENCH_GO:-go}
DOCKER=${BENCH_DOCKER:-docker}
lock=${BENCH_LOCK:-/tmp/mini-gateway-bench.lock}
phase=${BENCH_PHASE:-main}
reps=${BENCH_REPS:-10}
scale=${BENCH_SCALE:-100}
seed=${BENCH_SEED:-14}
margins=${BENCH_MARGINS:-$root/test/analysis/bench/margins.csv}
carried=${BENCH_CARRIED:-$root/agent_work/chunks/c14-bench/evidence/carried.csv}
container=${BENCH_CONTAINER:-zgw-c14-bench-pg}
verbose=${VERBOSE:-0}

usage() { sed -n '2,20p' "$0" >&2; exit 2; }
setup() { echo "bench: $*" >&2; exit 2; }
[ $# -eq 0 ] || { [ "$1" = "-h" ] || [ "$1" = "--help" ] && { sed -n '2,20p' "$0"; exit 0; }; usage; }
case "$phase" in pilot|main|soak) ;; *) setup "BENCH_PHASE=$phase (want pilot, main or soak)" ;; esac
soakmin=${BENCH_SOAK_MINUTES:-30}
soakseg=${BENCH_SOAK_SEGMENT:-1m}
[[ "$soakmin" =~ ^[1-9][0-9]*$ ]] || setup "BENCH_SOAK_MINUTES=$soakmin (want a positive integer)"
[[ "$reps" =~ ^[1-9][0-9]*$ ]] || setup "BENCH_REPS=$reps (want a positive integer)"
[[ "$scale" =~ ^[1-9][0-9]*$ ]] || setup "BENCH_SCALE=$scale (want a positive integer)"
[[ "$seed" =~ ^[0-9]+$ ]] || setup "BENCH_SEED=$seed (want a non-negative integer)"
[ -z "${BENCH_ONLY:-}" ] || [[ "$BENCH_ONLY" =~ ^[a-z0-9]+(,[a-z0-9]+)*$ ]] || setup "BENCH_ONLY=$BENCH_ONLY (want ids separated by commas)"
[ -f "$margins" ] || setup "the margins file $margins does not exist"

command -v duckdb >/dev/null 2>&1 || setup "duckdb is not installed (the pinned family is 2.x)"
version=$(duckdb --version 2>/dev/null | head -n1)
[[ "$version" =~ $pinned ]] || setup "duckdb version '$version' is not the pinned family 2.x"

run() { if [ "$verbose" = 1 ]; then "$@"; else "$@" >>"$out/bench.log" 2>&1; fi; }
sqlq() {
  local file=$1; shift
  { printf "SET memory_limit = '2GB';\nSET threads = 2;\n"
    printf "SET VARIABLE root = '%s';\nSET VARIABLE margins = '%s';\nSET VARIABLE carried = '%s';\n" "${out//\'/\'\'}" "${margins//\'/\'\'}" "$carried"
    [ -n "${BENCH_PLANT:-}" ] && printf "SET VARIABLE plant = '%s';\n" "$BENCH_PLANT"
    cat "$sqldir/views.sql" "$file"; } | duckdb -no-agent -batch -bail "$@" :memory: 2>&1
}

if [ -n "${BENCH_REPORT:-}" ]; then
  [ -f "$BENCH_REPORT/bench.csv" ] || setup "BENCH_REPORT=$BENCH_REPORT has no bench.csv"
  out=$(cd "$BENCH_REPORT" && pwd -P)
  lockwait=0
else
  command -v "$GO" >/dev/null 2>&1 || setup "go is not installed"
  command -v "$DOCKER" >/dev/null 2>&1 || setup "docker is not installed"
  "$DOCKER" info >/dev/null 2>&1 || setup "docker is not running"
  command -v flock >/dev/null 2>&1 || setup "flock is not installed"
  out=${RUN_DIR:-/tmp/mini-gateway-bench/$phase-$(date -u +%Y%m%dT%H%M%SZ)}
  mkdir -p "$out" || setup "cannot create $out"
  out=$(cd "$out" && pwd -P)
  : >"$out/bench.log"
  exec 9>>"$lock" || setup "cannot open the lock $lock"
  t0=$(date +%s%N)
  if ! flock -n 9; then
    echo "bench: waiting for the benchmark lock $lock, held by: $(cat "$lock.holder" 2>/dev/null || echo unknown)"
    flock 9
  fi
  lockwait=$(( $(date +%s%N) - t0 ))
  echo "pid $$ $(date -u +%FT%TZ) $root phase $phase" >"$lock.holder"
  cleanup() {
    "$DOCKER" rm -f -v "$container" >/dev/null 2>&1 || true
    rm -f "$lock.holder"
  }
  trap cleanup EXIT
  trap 'exit 1' INT TERM
  commit=""
  if [ "$phase" = main ]; then
    if git -C "$root" ls-files --error-unmatch "$margins" >/dev/null 2>&1 && git -C "$root" diff --quiet HEAD -- "$margins"; then
      commit=$(git -C "$root" log -1 --format=%H -- "$margins")
    fi
    [ -n "$commit" ] || setup "the main campaign needs the margins file committed and unchanged: $margins"
  fi
  bin="$out/bin"
  mkdir -p "$bin"
  if [ -n "${BENCH_RUNNER:-}" ]; then
    runner=$BENCH_RUNNER
  else
    for p in mini-gateway:./cmd/mini-gateway loadgen:./cmd/loadgen gwarm:./test/bench/gwarm benchrun:./test/bench/benchrun; do
      (cd "$root" && run "$GO" build -o "$bin/${p%%:*}" "${p#*:}") || setup "go build ${p#*:} failed (log $out/bench.log)"
    done
    runner="$bin/benchrun"
  fi
  df -h "$out" | tail -n 1 >>"$out/bench.log"
  echo "bench: phase $phase, $reps runs per arm, scale $scale%, seed $seed, lock wait $((lockwait / 1000000)) ms, campaign $out"
  rc=0
  MG_BENCH=1 run "$runner" -out "$out" -gateway "$bin/mini-gateway" -gwarm "$bin/gwarm" -loadgen "$bin/loadgen" -phase "$phase" \
    -only "${BENCH_ONLY:-}" -reps "$reps" -seed "$seed" -scale "$scale" -margins-commit "$commit" -lock-wait "${lockwait}ns" \
    -container "$container" -soak-minutes "$soakmin" -soak-segment "$soakseg" || rc=$?
  if [ $rc -ne 0 ]; then
    echo "bench: the campaign runner exited $rc; the end of $out/bench.log:"
    tail -n 20 "$out/bench.log"
    [ -f "$out/bench.csv" ] || exit $(( rc == 2 ? 2 : 1 ))
  fi
  raw=$out
  "$root/scripts/bench-archive.sh" "$raw" "$raw/reduced" >>"$raw/bench.log" 2>&1 || { echo "bench: reducing the campaign failed (log $raw/bench.log)"; exit 1; }
  out="$raw/reduced/$(basename "$raw")"
  echo "bench: the report reads the reduced campaign $out"
fi

fail=${rc:-0}
[ "$fail" -eq 0 ] || fail=1
gate() {
  local name=$1 file=$2 rows
  rows=$(sqlq "$file" -csv -noheader) || { echo "FAIL $name: duckdb: $rows"; fail=1; return; }
  if [ -n "$rows" ]; then
    echo "FAIL $name:"
    printf '%s\n' "$rows" | head -n 40 | sed 's/^/  /'
    fail=1
  else
    echo "ok   $name"
  fi
}
table() {
  local title=$1 file=$2 rows
  echo
  echo "## $title"
  awk '/^-- requires:/ { skip = 1; next } skip && /^--   / { next } /^-- / { skip = 0; sub(/^-- /, "   "); print }' "$file"
  rows=$(sqlq "$file" -box) || { echo "FAIL: duckdb: $rows"; fail=1; return; }
  printf '%s\n' "$rows"
}

echo
echo "# Benchmark report: $(basename "$out")"
echo
echo "How the data was collected: $(sed -n 's/.*"load_at_setup": "\([^"]*\)".*/host load at setup \1/p' "$out/campaign.json" 2>/dev/null | head -n1)," \
  "$(sed -n 's/.*"cpus": "\([^"]*\)".*/\1 CPUs shared with other work/p' "$out/campaign.json" 2>/dev/null | head -n1);" \
  "Postgres 17 on its bridge address; a fresh gateway and re-seeded tables per run; lock wait ${lockwait} ns."
for f in "$out"/calibration/*.json; do
  [ -f "$f" ] || continue
  case "$f" in *gateway.json) continue ;; esac
  echo "Calibration $(basename "$f" .json): capacity $(sed -n 's/.*"capacity": \([0-9]*\).*/\1/p' "$f" | head -n1)/s, stopped by $(sed -n 's/.*"stopped_by": "\([^"]*\)".*/\1/p' "$f"), $(sed -n 's/.*"calibration_id": "\([^"]*\)".*/\1/p' "$f")"
done
echo
echo "## Checks"
gate "inputs (00-inputs.sql)" "$sqldir/00-inputs.sql"
if prov=$("$root/scripts/bench-provenance.sh" "$out" "$margins" 2>&1); then
  echo "ok   margins declared before the campaign (bench-provenance.sh)"
else
  echo "FAIL margins declared before the campaign (bench-provenance.sh):"
  printf '%s\n' "$prov" | head -n 10 | sed 's/^/  /'
  fail=1
fi
if [ "$fail" -ne 0 ]; then
  echo "VERDICT: FAIL"
  exit 1
fi
gate "interleaving (10-interleave.sql)" "$sqldir/10-interleave.sql"
gate "generator against proxy (11-generator-proxy.sql)" "$sqldir/11-generator-proxy.sql"
gate "comparison arms (12-exact.sql)" "$sqldir/12-exact.sql"
gate "overload levels (09-overload.sql)" "$sqldir/09-overload.sql"
gate "soak levels (14-soak.sql)" "$sqldir/14-soak.sql"
table "Invalid runs and why" "$sqldir/01-validity.sql"
table "Arms" "$sqldir/02-arms.sql"
table "A/A noise floor" "$sqldir/03-floor.sql"
table "Headline 1" "$sqldir/05-h1.sql"
table "Headline 2" "$sqldir/06-h2.sql"
table "Headline 3 and shed attribution" "$sqldir/07-h3.sql"
table "TLS" "$sqldir/08-tls.sql"
table "Verdicts" "$sqldir/04-verdict.sql"
gobench=$(sqlq "$sqldir/13-gobench.sql" -list -noheader) || { echo "FAIL: gobench: $gobench"; fail=1; }
printf '%s\n' "$gobench" >"$out/bench.txt"
echo
echo "Go benchmark format: $out/bench.txt ($(grep -c '^Benchmark' "$out/bench.txt") lines)"
verdicts=$(sqlq "$sqldir/04-verdict.sql" -csv -noheader) || { verdicts=""; fail=1; }
if printf '%s\n' "$verdicts" | awk -F, '$6 == "invalid" { found=1 } END { exit !found }'; then
  fail=1
fi
echo
printf '%s\n' "$verdicts" | awk -F, 'NF > 6 { printf "VERDICT: %s %s %s against %s: %s\n", $1, $2, $4, $3, $6 }'
if [ -n "${BENCH_EVIDENCE:-}" ]; then
  sqlq "$sqldir/20-evidence.sql" -csv >"$BENCH_EVIDENCE" || { echo "FAIL: evidence: $(head -c 400 "$BENCH_EVIDENCE")"; fail=1; }
fi
if [ -n "${BENCH_ARCHIVE:-}" ]; then
  tar -C "$(dirname "$out")" -czf "$BENCH_ARCHIVE" "$(basename "$out")" && echo "bench: archive $BENCH_ARCHIVE $(du -h "$BENCH_ARCHIVE" | cut -f1)" ||
    { echo "FAIL: archive"; fail=1; }
fi
if [ "$fail" -eq 0 ]; then
  echo "VERDICT: PASS (every check ran and every validity rule held over $(($(wc -l <"$out/bench.csv") - 1)) runs)"
else
  echo "VERDICT: FAIL"
fi
exit "$fail"
