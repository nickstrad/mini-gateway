#!/bin/bash
# The margins declaration of a main campaign, checked against git (claim 11: declared before).
#
# Usage: scripts/bench-provenance.sh <campaign dir> <margins file>
# For the main-phase rows of <campaign dir>/bench.csv: exactly one margins_commit; it names a commit of this
# repository; its commit time is at or before the campaign's first run start (start_unix_ns); and that commit holds the
# margins file (external copies are compared to test/analysis/bench/margins.csv) with the same bytes the report reads.
# A campaign with no main-phase row has nothing to check. Prints "ok ..." or one line per problem.
# Exit status: 0 the declaration holds (or nothing to check), 1 it does not, 2 usage or setup error.
set -u
set -o pipefail
root=$(cd "$(dirname "$0")/.." && pwd -P)
command -v duckdb >/dev/null 2>&1 || PATH="$PATH:$HOME/.local/bin"
[ $# -eq 2 ] || { sed -n '2,9p' "$0" >&2; exit 2; }
dir=$1
margins=$2
[ -f "$dir/bench.csv" ] || { echo "provenance: $dir has no bench.csv" >&2; exit 2; }
[ -f "$margins" ] || { echo "provenance: the margins file $margins does not exist" >&2; exit 2; }
command -v duckdb >/dev/null 2>&1 || { echo "provenance: duckdb is not installed" >&2; exit 2; }
csv=${dir//\'/\'\'}/bench.csv
rows=$(duckdb -no-agent -batch -bail -csv -noheader :memory: \
  "SELECT coalesce(margins_commit, ''), CASE WHEN count(*) FILTER (WHERE try_cast(start_unix_ns AS BIGINT) > 0) = count(*) THEN min(try_cast(start_unix_ns AS BIGINT)) // 1000000000 END FROM read_csv('$csv', header = true, all_varchar = true)
   WHERE phase = 'main' GROUP BY 1 ORDER BY 1" 2>&1) || { echo "provenance: duckdb: $rows" >&2; exit 2; }
[ -n "$rows" ] || { echo "ok   no main-phase run to check"; exit 0; }
if [ "$(printf '%s\n' "$rows" | wc -l)" -ne 1 ]; then
  echo "the main campaign records $(printf '%s\n' "$rows" | wc -l) margins commits: $(printf '%s\n' "$rows" | cut -d, -f1 | tr '\n' ' ')"
  exit 1
fi
sha=${rows%%,*}
first=${rows#*,}
fail=0
if ! [[ "$sha" =~ ^[0-9a-f]{40}$ ]] || ! git -C "$root" cat-file -e "$sha^{commit}" 2>/dev/null; then
  echo "margins commit '$sha' is not a commit of this repository"
  exit 1
fi
if ! [[ "$first" =~ ^[0-9]+$ ]]; then
  echo "the main campaign records no run start (start_unix_ns)"
  exit 1
fi
at=$(git -C "$root" show -s --format=%ct "$sha")
if [ "$at" -gt "$first" ]; then
  echo "margins commit $sha (commit time $at) follows the campaign's first run start ($first)"
  fail=1
fi
abs=$(cd "$(dirname "$margins")" && pwd -P)/$(basename "$margins")
case "$abs" in
  "$root"/*)
    rel=${abs#"$root"/}
    if ! git -C "$root" show "$sha:$rel" 2>/dev/null | cmp -s - "$abs"; then
      echo "margins commit $sha does not hold $rel as the report reads it"
      fail=1
    fi ;;
  *)
    if ! git -C "$root" show "$sha:test/analysis/bench/margins.csv" 2>/dev/null | cmp -s - "$abs"; then
      echo "margins commit $sha does not hold test/analysis/bench/margins.csv as the report reads it"
      fail=1
    fi ;;
esac
[ "$fail" -eq 0 ] && echo "ok   margins commit $sha precedes the first run (commit time $at, first run $first)"
exit "$fail"
