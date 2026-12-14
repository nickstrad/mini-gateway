#!/bin/bash
# Reduce a benchmark campaign to the rows its SQL reads and pack it as a .tar.gz.
#
# Usage: scripts/bench-archive.sh <campaign-dir> <out.tar.gz>
#        scripts/bench-archive.sh <campaign-dir> <out-dir>     the reduced campaign as a directory, <out-dir>/<campaign>
# Keeps bench.csv, campaign.json, the calibration files, the margins file the campaign used (if
# copied in as margins.csv), and per run cpu.csv, pg.csv, db.csv, summary.json, gateway.json and
# both run.csv files; metrics.csv keeps every flush but only the metrics test/analysis/bench/sql
# reads; histograms.csv keeps a bucket's row only at the flushes where its cumulative count changed
# (the SQL reads the latest row at or before each window edge). The report over the archive
# equals the report over the campaign.
# Exit status: 0 written, 1 a step failed, 2 usage error.
set -u
set -o pipefail
command -v duckdb >/dev/null 2>&1 || PATH="$PATH:$HOME/.local/bin"
[ $# -eq 2 ] || { sed -n '2,10p' "$0" >&2; exit 2; }
src=$(cd "$1" 2>/dev/null && pwd -P) || { echo "bench-archive: no campaign at $1" >&2; exit 2; }
[ -f "$src/bench.csv" ] || { echo "bench-archive: $src has no bench.csv" >&2; exit 2; }
dest=$2
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
name=$(basename "$src")
top="$stage/$name"
mkdir -p "$top"
cp "$src/bench.csv" "$top/"
for f in campaign.json margins.csv; do [ -f "$src/$f" ] && cp "$src/$f" "$top/"; done
if [ -d "$src/calibration" ]; then
  mkdir -p "$top/calibration"
  find "$src/calibration" -maxdepth 1 -name '*.json' ! -name '*gateway.json' -exec cp {} "$top/calibration/" \;
fi
lgm="component = 'loadgen'"
lgh="(metric = 'latency' AND scenario <> 'bench-soak') OR (metric = 'latency_from_send' AND scenario = 'bench-b4s') OR (metric = 'tenant_latency' AND tenant = 'tenant1' AND scenario = 'bench-b3')"
gwm="(component = 'engine' AND (metric LIKE 'requests_%' OR metric IN ('database_capacity', 'database_open', 'database_open_peak', 'clients_by_tls',
      'queue_capacity', 'publishes', 'clients_connected', 'timers_pending', 'clients_accepted')))
  OR (component = 'wire' AND metric = 'client_tls_completed')
  OR (component = 'pool' AND metric = 'open_plus_connecting_peak')
  OR (component = 'admission' AND (metric LIKE 'limit%' OR metric IN ('rule', 'capacity', 'queued', 'queued_peak', 'shed', 'tenants', 'tenants_removed', 'fair_states', 'active_tenants')))
  OR (component = 'coalescer' AND metric IN ('mode', 'join_mode', 'table_size', 'no_share'))
  OR component = 'process'"
sql="$stage/reduce.sql"
: >"$sql"
while IFS= read -r run; do
  [ -n "$run" ] || continue
  mkdir -p "$top/$run"
  for f in cpu.csv pg.csv db.csv summary.json gateway.json; do [ -f "$src/$run/$f" ] && cp "$src/$run/$f" "$top/$run/"; done
  while IFS= read -r rc; do
    d=$(dirname "$rc")
    rel=${d#"$src"/}
    mkdir -p "$top/$rel"
    cp "$rc" "$top/$rel/run.csv"
    scen=$(awk -F, 'NR == 2 { print $3 }' "$rc")
    case "$rel" in */gw/*) mf=$gwm; hf="false" ;; *) mf=$lgm; hf=$lgh ;; esac
    for kind in metrics histograms; do
      [ -f "$d/$kind.csv" ] || continue
      filter=$mf
      keep=""
      if [ "$kind" = histograms ]; then
        filter=$hf
        keep=" QUALIFY count IS DISTINCT FROM lag(count) OVER (PARTITION BY component, metric, tenant, outcome, reason, mode, bucket_lo ORDER BY flush_seq::BIGINT)
          ORDER BY flush_seq::BIGINT, component, metric, tenant, bucket_lo::BIGINT"
      fi
      printf "COPY (SELECT * FROM read_csv('%s', header = true, all_varchar = true) WHERE %s%s) TO '%s' (HEADER, DELIMITER ',');\n" \
        "$d/$kind.csv" "${filter//scenario/\'$scen\'}" "$keep" "$top/$rel/$kind.csv" >>"$sql"
    done
  done < <(find "$src/$run" -name run.csv)
done < <(awk -F, 'NR == 1 { for (i = 1; i <= NF; i++) { if ($i == "dir") c = i; if ($i == "gw_dir") g = i }; next }
  { print $c; if ($g != "" && index($g, $c "/") != 1) { n = split($g, p, "/"); print p[1] "/" p[2] "/" p[3] } }' "$src/bench.csv" | sort -u)
{ echo "SET memory_limit = '1GB'; SET threads = 2;"; cat "$sql"; } | duckdb -no-agent -batch -bail :memory: >/dev/null || { echo "bench-archive: duckdb failed" >&2; exit 1; }
case "$dest" in
  *.tar.gz)
    tar -C "$stage" -czf "$dest" "$name" || exit 1
    echo "bench-archive: $dest $(du -h "$dest" | cut -f1) from $(du -sh "$src" | cut -f1)" ;;
  *)
    mkdir -p "$dest" && rm -rf "${dest:?}/$name" && mv "$top" "$dest/" || exit 1
    echo "bench-archive: $dest/$name $(du -sh "$dest/$name" | cut -f1) from $(du -sh "$src" | cut -f1)" ;;
esac
