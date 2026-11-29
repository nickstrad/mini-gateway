#!/bin/bash
# Long race run: the packages of tools/lint-rules/race-packages.txt, repeated under the race
# detector (go test -race -count=$RACE_COUNT). On demand only; the gate's G3 runs them once.
#
# Usage: scripts/race-long.sh
#   RACE_COUNT=20        repetitions of each package's tests (a positive whole number)
#   RACE_TIMEOUT=60m     go test -timeout, per test binary
#   RUN_DIR=<dir>        where the log (race-long.log) goes (default: a new folder under /tmp)
#   RACE_REPORT=<file>   also write a TSV summary: package, result, seconds, count
#   VERBOSE=1            also print the raw go test output
#   RACE_GO=<cmd>        the command run as `go` (default go; the script tests set a stub)
# Concise by default: one line per tested package (pass or FAIL, test time), then a summary.
# A failed package is followed by its --- FAIL lines and their error and REPLAY lines; a
# failure that names no test (a build failure, a race or panic outside a test) by the end of
# that package's output.
#
# Exit status: 0 green, 1 a test failed (or nothing was tested), 2 usage or setup error.
set -u
set -o pipefail
root=$(cd "$(dirname "$0")/.." && pwd -P)
cd "$root" || exit 2
command -v go >/dev/null 2>&1 || PATH="/usr/local/go/bin:$PATH"

usage() { awk 'NR > 1 && /^#/ { print; next } NR > 1 { exit }' "$0"; }
die() { echo "race-long.sh: $*" >&2; exit 2; }
case "${1:-}" in
  "") ;;
  -h|-help|--help) usage; exit 0 ;;
  *) usage >&2; die "unknown argument $1" ;;
esac

count=${RACE_COUNT:-20}
timeout=${RACE_TIMEOUT:-60m}
gocmd=${RACE_GO:-go}
list=tools/lint-rules/race-packages.txt
[[ "$count" =~ ^[1-9][0-9]*$ ]] || die "RACE_COUNT must be a positive whole number, got '$count'"
[[ "$timeout" =~ ^[1-9][0-9]*(s|m|h)$ ]] || die "RACE_TIMEOUT must be a whole number of s, m or h, got '$timeout'"
command -v "$gocmd" >/dev/null 2>&1 || die "$gocmd is not on PATH"
[ -f "$list" ] || die "$list is missing"
mapfile -t pkgs < <(grep -vE '^[[:space:]]*(#|$)' "$list")
[ ${#pkgs[@]} -gt 0 ] || die "$list lists no package"

dir=${RUN_DIR:-}
if [ -z "$dir" ]; then dir=$(mktemp -d /tmp/race-long.XXXXXX) || exit 2; fi
mkdir -p "$dir" || die "cannot create $dir"
log="$dir/race-long.log"
report=${RACE_REPORT:-}
if [ -n "$report" ]; then printf 'package\tresult\tseconds\tcount\n' 2>/dev/null >"$report" || die "cannot write RACE_REPORT $report"; fi
module=$(awk '$1 == "module" { print $2; exit }' go.mod 2>/dev/null)

echo "NOTE: -race -count=$count over ${#pkgs[@]} package patterns"
rc=0
if [ "${VERBOSE:-0}" = 1 ]; then
  "$gocmd" test -race -count="$count" -timeout "$timeout" "${pkgs[@]}" 2>&1 | tee "$log" || rc=$?
else
  "$gocmd" test -race -count="$count" -timeout "$timeout" "${pkgs[@]}" >"$log" 2>&1 || rc=$?
fi

# digest: one P line per tested package (verdict, package, time), each followed for a failed
# package by D lines: its --- FAIL lines and their error lines, or the end of its output.
digest() {
  awk -v module="$module" '
    function interesting(l) { return l ~ /\.go:[0-9]+: / || l ~ /^[ \t]*(error|seed): / || l ~ /REPLAY: / }
    function trim(l) { sub(/^[ \t]+/, "", l); return l }
    function flush_details(   i, n, shown, l, name, seenf, seenl) {
      n = 0
      for (i = 1; i <= nb; i++) {
        l = buf[i]
        if (l ~ /^[ \t]*--- FAIL: /) { split(trim(l), w, " "); name = w[3]; if (!(name in seenf)) { seenf[name] = 1; out[++n] = "    --- FAIL: " name } ; continue }
        if (interesting(l)) { l = trim(l); if (!(l in seenl)) { seenl[l] = 1; out[++n] = "      " l } }
      }
      if (n == 0) { for (i = (nb > 20 ? nb - 19 : 1); i <= nb; i++) out[++n] = "    " buf[i] }
      shown = (n > maxd ? maxd : n)
      for (i = 1; i <= shown; i++) print "D\t" out[i]
      if (n > shown) print "D\t    ... " n - shown " more lines in the log"
    }
    BEGIN { maxd = 40 }
    /^(ok|FAIL)[ \t]+[^ \t]+([ \t]|$)/ && NF >= 2 && $2 ~ /\// {
      pk = $2; if (module != "" && index(pk, module) == 1) pk = "." substr(pk, length(module) + 1)
      t = ($3 ~ /^[0-9.]+s$/) ? $3 : "-"
      v = ($1 == "ok") ? "pass" : "FAIL"
      print "P\t" v "\t" pk "\t" t
      if (v == "FAIL") flush_details()
      nb = 0; next
    }
    /^\?[ \t]/ { nb = 0; next }
    /^(PASS|FAIL)$/ { next }
    { buf[++nb] = $0 }' "$log"
}

passed=0
failed=0
while IFS= read -r line; do
  case "$line" in
    P$'\t'*)
      IFS=$'\t' read -r _ verdict pkg secs <<<"$line"
      printf '%-4s  %-44s %s\n' "$verdict" "$pkg" "$secs"
      if [ "$verdict" = pass ]; then passed=$((passed + 1)); else failed=$((failed + 1)); fi
      [ -z "$report" ] || printf '%s\t%s\t%s\t%s\n' "$pkg" "$verdict" "${secs%s}" "$count" >>"$report"
      ;;
    D$'\t'*) printf '%s\n' "${line#D$'\t'}" ;;
  esac
done < <(digest)

echo "race-long: $passed packages passed, $failed failed (-race -count=$count); log $log"
if [ "$rc" != 0 ] && [ "$failed" = 0 ]; then
  echo "race-long: go test exited $rc though no package failed; the end of $log:"
  tail -n 30 "$log" | sed 's/^/    /'
  exit 1
fi
[ "$failed" = 0 ] || exit 1
if [ "$passed" = 0 ]; then
  echo "race-long: no package was tested" >&2
  exit 1
fi
exit 0
