#!/bin/bash
# The chaos scenarios: tier S (every simulator scenario test, the sweep's ^TestScenario in
# every package), then tier R (the real binary and a real Postgres 17) when Docker is present,
# each followed by the SQL assertions of test/analysis/<scenario>/ over the flushed CSV files.
#
# Usage: scripts/chaos.sh            (make chaos)
#   CHAOS_SEEDS=5     seeds per tier S scenario (pinned seeds are always run too; a scenario
#                     with its own seed cap runs at most that many)
#   RUN_DIR=<dir>     where the runs go (default: a new folder under /tmp); tier S writes under
#                     <dir>/sweep, which also makes the three-instance scenarios run
#   VERBOSE=1         print the raw go test and csv-assert output
#   CHAOS_TIER_R=0    skip tier R even when Docker is present
#   CHAOS_GO=<cmd>    the command run as `go` for the go test steps (default go; the script
#                     tests set a stub)
# Concise by default: one line per scenario (tier, scenario, seeds, pass, FAIL or skip, its
# run folder or package), then one summary line. A tier S scenario is a test whose children
# are seed=N subtests (named by its run folder when test/analysis or the run has one), or a
# scenario test without seed subtests (seeds -). A scenario fails when a seed fails or its own
# test does; a failed test outside every scenario is a line of its own; a go test process that
# exits non-zero with no failed scenario is a failure, printed with the end of its log. A
# failed scenario is followed by its --- FAIL lines, error lines and REPLAY lines; a failed SQL
# assertion by the FAIL lines and violating rows of its .sql.log (csv-assert.sh prints up to
# 20 rows per file; scripts/report.sh prints all of them). A run folder that no scenario line
# names gets a line `<scenario> (SQL)` of its own. A skipped scenario is listed, not failed. A tier R run
# folder with no test/analysis/<scenario>/*.sql has nothing to assert and gets no SQL line.
# Exit status: 0 green, 1 a scenario or an assertion failed, 2 usage or setup error.
set -u
set -o pipefail
root=$(cd "$(dirname "$0")/.." && pwd -P)
cd "$root" || exit 2
command -v go >/dev/null 2>&1 || PATH="/usr/local/go/bin:$PATH"
case "${1:-}" in
  "") ;;
  -h|-help|--help) awk 'NR > 1 && /^#/ { print; next } NR > 1 { exit }' "$0"; exit 0 ;;
  *) echo "chaos.sh: unknown argument $1 (see scripts/chaos.sh -h)" >&2; exit 2 ;;
esac
seeds=${CHAOS_SEEDS:-5}
[[ "$seeds" =~ ^[1-9][0-9]*$ ]] || { echo "chaos.sh: CHAOS_SEEDS must be a positive whole number, got '$seeds'" >&2; exit 2; }
gocmd=${CHAOS_GO:-go}
command -v "$gocmd" >/dev/null 2>&1 || { echo "chaos.sh: $gocmd is not on PATH" >&2; exit 2; }
dir=${RUN_DIR:-}
if [ -z "$dir" ]; then dir=$(mktemp -d /tmp/chaos.XXXXXX) || exit 2; fi
mkdir -p "$dir/sweep" "$dir/tier-r" || exit 2
verbose=${VERBOSE:-0}
failed=0
module=$(awk '$1 == "module" { print $2; exit }' go.mod 2>/dev/null)
show() { if [ "$verbose" = 1 ]; then cat "$1"; fi; }
# details <log> <test>: the --- FAIL lines of <test> and the tests below it, with their error
# and REPLAY lines, indented; concise mode prints them under the scenario's line.
details() {
  awk -v t="$2" '
    /^=== (RUN|PAUSE|CONT|NAME) / { cur = $3; next }
    /^[ \t]*--- (PASS|FAIL|SKIP): / { cur = $3; if ($2 == "FAIL:" && (cur == t || index(cur, t "/") == 1)) { l = $0; sub(/^[ \t]+/, "", l); print "    " l } ; next }
    (cur == t || index(cur, t "/") == 1) && ($0 ~ /\.go:[0-9]+: / || $0 ~ /^[ \t]*(error|seed): / || $0 ~ /REPLAY: /) { l = $0; sub(/^[ \t]+/, "", l); print "      " l }' "$1"
}
# sql_details <sql.log>: the FAIL lines and violating rows csv-assert.sh wrote.
sql_details() { grep -E '^(FAIL: |  )' "$1" | sed 's/^/    /'; }

# units <log>: the tier S scenarios of a go test -v log, package by package. A U line per
# scenario (package, test path, seeds or -, verdict); D lines carry a failed scenario's
# details (its --- FAIL lines and their error and REPLAY lines).
units() {
  awk -v module="$module" '
    function seedpos(name,   n, p, i) { n = split(name, p, "/"); for (i = n; i >= 2; i--) if (p[i] ~ /^seed=-?[0-9]+$/) return i; return 0 }
    function inside(u, g) { return u == g || index(u, g "/") == 1 }
    function interesting(l) { return l ~ /\.go:[0-9]+: / || l ~ /^[ \t]*(error|seed): / || l ~ /REPLAY: / }
    function up(name) { sub(/\/[^\/]*$/, "", name); return name }
    function fails_in(g,   i) { for (i = 1; i <= nt; i++) if (st[order[i]] == "FAIL:" && inside(order[i], g)) return 1; return 0 }
    function emit(pk, g, n, v, own,   i, u, c, x, ls, l) {
      print "U\t" pk "\t" g "\t" n "\t" v
      if (v != "FAIL") return
      for (i = 1; i <= nt; i++) {
        u = order[i]
        if (own ? u != g : !inside(u, g)) continue
        if (st[u] == "FAIL:") print "D\t" pk "\t" g "\t    " fl[u]
        c = split(out[u], ls, "\n")
        for (x = 1; x <= c; x++) if (interesting(ls[x])) { l = ls[x]; sub(/^[ \t]+/, "", l); print "D\t" pk "\t" g "\t      " l }
      }
    }
    function block(pk,   i, j, n, p, s, u, g, key, a, isgrp, anc, ingrp, ran, passed, ng, gorder, v) {
      ng = 0
      for (i = 1; i <= nt; i++) {
        u = order[i]; s = seedpos(u); n = split(u, p, "/"); if (!s || s != n) continue
        key = p[1]; for (j = 2; j < s; j++) key = key "/" p[j]
        if (!(key in isgrp)) { isgrp[key] = 1; gorder[++ng] = key }
        if (st[u] != "SKIP:") ran[key]++
        if (st[u] == "PASS:") passed[key]++
      }
      for (g in isgrp) { a = g; while (index(a, "/")) { a = up(a); anc[a] = 1 } }
      for (i = 1; i <= nt; i++) { u = order[i]; for (g in isgrp) if (inside(u, g)) { ingrp[u] = 1; break } }
      for (i = 1; i <= ng; i++) {
        g = gorder[i]; v = "pass"
        if (fails_in(g)) v = "FAIL"; else if (!passed[g]) v = "skip"
        emit(pk, g, ran[g] + 0, v, 0)
      }
      for (i = 1; i <= nt; i++) {
        u = order[i]; if (u in ingrp) continue
        if (u in anc) {
          if (st[u] != "FAIL:") continue
          v = 0; for (g in isgrp) if (index(g, u "/") == 1 && fails_in(g)) { v = 1; break }
          if (!v) emit(pk, u, "-", "FAIL", 1)
          continue
        }
        if (index(u, "/") && !(up(u) in anc)) continue
        v = "pass"; if (fails_in(u)) v = "FAIL"; else if (st[u] == "SKIP:") v = "skip"
        emit(pk, u, "-", v, 0)
      }
      nt = 0; split("", st); split("", fl); split("", out); split("", order); split("", seen)
    }
    /^=== (RUN|PAUSE|CONT|NAME) / { cur = $3; next }
    /^[ \t]*--- (PASS|FAIL|SKIP): / {
      u = $3; st[u] = $2; cur = u; if (!(u in seen)) { seen[u] = 1; order[++nt] = u }
      if ($2 == "FAIL:") { fl[u] = $0; sub(/^[ \t]+/, "", fl[u]) }
      next
    }
    /^(ok|FAIL|\?)[ \t]+[^ \t]+\t/ {
      pk = $2; if (module != "" && index(pk, module) == 1) pk = "." substr(pk, length(module) + 1)
      block(pk); cur = ""; next
    }
    /^(PASS|FAIL)$/ { next }
    { if (cur != "") out[cur] = out[cur] $0 "\n" }
    END { if (nt) block("?") }' "$1"
}

slog="$dir/tier-s.log"
# process_failed <tier> <log> <exit status> <failures before the step>: a test process that
# exited non-zero though none of its scenarios failed (a panic after the last PASS line, a
# failing cleanup or TestMain) is a failure too, shown with the end of its log.
process_failed() {
  [ "$3" != 0 ] && [ "$failed" = "$4" ] || return 0
  echo "chaos: the tier $1 go test process exited $3 though no scenario failed; the end of $2:"
  grep -vE '^[ \t]*(=== |--- (PASS|SKIP): )' "$2" | tail -n 30 | sed 's/^/    /'
  failed=$((failed + 1))
}

before=$failed
src=0
unset DST_SEED
DST_SEEDS=$seeds RUN_DIR="$dir/sweep" "$gocmd" test -count=1 -timeout 60m -v -run '^TestScenario' ./... >"$slog" 2>&1 || src=$?
show "$slog"
units "$slog" >"$dir/tier-s.units"
declare -A named=()
while IFS=$'\t' read -r name pk path n verdict; do
  last=${path##*/}
  where=$pk
  [ -d "$dir/sweep/$last" ] && where="$dir/sweep/$last"
  if [ "$name" = "$last" ]; then named[$last]=1; fi
  [ "$verdict" = FAIL ] && failed=$((failed + 1))
  if [ "$verdict" = pass ] && [ "$name" = "$last" ] && [ -d "$dir/sweep/$last" ] && [ -d "test/analysis/$last" ]; then
    alog="$dir/sweep/$last.sql.log"
    if ! scripts/csv-assert.sh "$dir/sweep/$last" test/analysis/"$last"/*.sql >"$alog" 2>&1; then verdict="FAIL(sql)"; failed=$((failed + 1)); fi
    show "$alog"
  fi
  printf 'S  %-28s seeds %-4s %-9s %s\n' "$name" "$n" "$verdict" "$where"
  case "$verdict" in
    FAIL) awk -F'\t' -v pk="$pk" -v p="$path" '$1 == "D" && $2 == pk && $3 == p { print $4 }' "$dir/tier-s.units" ;;
    "FAIL(sql)") sql_details "$alog" ;;
  esac
done < <(awk -F'\t' '$1 == "U" { n = split($3, p, "/"); print p[n] "\t" $2 "\t" $3 "\t" $4 "\t" $5 }' "$dir/tier-s.units" \
  | while IFS=$'\t' read -r last pk path n verdict; do
      name=$path
      if [ -d "test/analysis/$last" ] || [ -d "$dir/sweep/$last" ]; then name=$last; fi
      printf '%s\t%s\t%s\t%s\t%s\n' "$name" "$pk" "$path" "$n" "$verdict"
    done | LC_ALL=C sort -t$'\t' -k1,1 -k2,2)
for s in "$dir"/sweep/*/; do
  s=${s%/}; sc=$(basename "$s")
  if [ ! -d "$s" ] || [ ! -d "test/analysis/$sc" ] || [ -n "${named[$sc]:-}" ]; then continue; fi
  verdict=pass
  if ! scripts/csv-assert.sh "$s" test/analysis/"$sc"/*.sql >"$s.sql.log" 2>&1; then verdict="FAIL(sql)"; failed=$((failed + 1)); fi
  show "$s.sql.log"
  printf 'S  %-39s %-9s %s\n' "$sc (SQL)" "$verdict" "$s"
  [ "$verdict" = pass ] || sql_details "$s.sql.log"
done
if ! grep -qE -- '--- PASS: TestScenario' "$slog"; then
  echo "chaos: no tier S scenario ran; see $slog" >&2
  tail -n 30 "$slog" | sed 's/^/    /' >&2
  failed=$((failed + 1))
fi
process_failed S "$slog" "$src" "$before"

if [ "${CHAOS_TIER_R:-1}" != 0 ] && command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
  rlog="$dir/tier-r.log"
  prefix="mg-chaos-$$"
  trap 'for n in $(docker ps -aq --filter "name=^${prefix}-" 2>/dev/null); do docker rm -f -v "$n" >/dev/null 2>&1; done' EXIT
  before=$failed
  rrc=0
  MG_TIER_R=1 MG_TIER_R_PREFIX="$prefix" RUN_DIR="$dir/tier-r" "$gocmd" test -count=1 -timeout 30m -v -run '^TestTierR' ./test/e2e >"$rlog" 2>&1 || rrc=$?
  show "$rlog"
  for t in $(grep -oE -- '--- (PASS|FAIL): TestTierR[A-Za-z]+' "$rlog" | awk '{print $3}'); do
    verdict=pass
    if grep -qE -- "--- FAIL: $t( |$)" "$rlog"; then verdict=FAIL; failed=$((failed + 1)); fi
    printf 'R  %-50s %-9s %s\n' "$t" "$verdict" "$rlog"
    [ "$verdict" = FAIL ] && details "$rlog" "$t"
  done
  process_failed R "$rlog" "$rrc" "$before"
  for s in "$dir"/tier-r/tierr-*; do
    [ -d "$s" ] || continue
    sc=$(basename "$s")
    compgen -G "test/analysis/$sc/*.sql" >/dev/null || continue
    verdict=pass
    if ! scripts/csv-assert.sh "$s" test/analysis/"$sc"/*.sql >"$s.sql.log" 2>&1; then verdict="FAIL(sql)"; failed=$((failed + 1)); fi
    show "$s.sql.log"
    printf 'R  %-50s %-9s %s\n' "$sc (SQL)" "$verdict" "$s"
    [ "$verdict" = pass ] || sql_details "$s.sql.log"
  done
else
  echo "R  (skipped: no Docker)"
fi

if [ "$failed" != 0 ]; then
  echo "chaos: $failed failures; runs under $dir"
  exit 1
fi
echo "chaos: all green; runs under $dir"
