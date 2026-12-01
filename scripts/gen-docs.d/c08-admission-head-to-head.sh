#!/bin/bash
# Chunk 8 part of scripts/gen-docs.sh: test/analysis/admission-head-to-head/head-to-head.md, the
# admission head-to-head table, printed by scripts/admission-head-to-head.sh (one DuckDB query over
# freshly flushed runs at seed 1). With --check the committed table must equal a fresh run, so a
# change anywhere that moves one of its numbers fails the gate (G8), not only chunk 8's own extra.
# Needs DuckDB, like the gate's csv check: without it the check is red, not skipped.
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd -P)
cd "$root"
table=test/analysis/admission-head-to-head/head-to-head.md
if [ "${1:-}" = "--check" ]; then
  scripts/admission-head-to-head.sh --check
else
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  scripts/admission-head-to-head.sh --run "$tmp/runs" >"$tmp/head-to-head.md"
  mv "$tmp/head-to-head.md" "$table"
fi
