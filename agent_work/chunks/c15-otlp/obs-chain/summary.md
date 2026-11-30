# Chain check summary

Command: `RUN_DIR=/tmp/zgw-c15/runs/chain RESULT=/tmp/zgw-c15/runs/chain-result.json scripts/obs-chain.sh` (exit 0), commit `4ab1203` (repair round, after `git merge main` brought chunk 14), clean tree, nothing else running on vm-1. Earlier recorded runs (`cf7e68f`, `49e0140`, `64b8822`) also passed 45 of 45; the merge and the repair touched the chain's paths.
Started 2026-11-30T15:13:59Z (test 47 s, script 60 s wall). Host load 1.80/2.56/3.28 at start, 2.16/2.48/3.20 at end.
Images: contrib 0.145.0@sha256:a7343f01…, Prometheus v3.9.1@sha256:1f0f50f0… (deploy/obs-dev/images.lock).
Scenario: 40 tenants (32 labelled), SELECT every 400 ms per tenant, publish 200 ms, otlp interval 1 s, steady 6 s, Collector stopped 6 s, steady, paused 4 s; then 3 instances 8 s.
Gauges are 8 more per instance than before the merge (chunk 14's `process.*` source); the comparator runs with the repair's fail-closed rules (declared histogram `_sum` = 0 beside its `_count`, values ≤ 2^53).

```
obs-chain: pass validate                           otelcol.yaml accepted by the pinned Collector
obs-chain: running TestObsChain (log /tmp/zgw-c15/runs/chain/go-test.log)
obs-chain: pass gw-c15-solo/final-push             131 in Prometheus after 15ms | want 131 (final CSV flush)
obs-chain: pass gw-c15-solo/labelled-tenants       32 | want 32
obs-chain: pass gw-c15-solo/counters-untenanted    608 series equal | want 608 series
obs-chain: pass gw-c15-solo/counters-tenants       512 series equal | want 512 series
obs-chain: pass gw-c15-solo/counters-other         16 series equal | want 16 series
obs-chain: pass gw-c15-solo/gauges                 593 series equal | want 593 series
obs-chain: pass gw-c15-solo/histograms             720 series equal | want 720 series
obs-chain: pass gw-c15-solo/join                   2449 Prometheus series, 40 _sum series and 0 zero series of histograms with no samples (listed differences) | want 2449 series from the CSV flush
obs-chain: pass gw-c15-solo/goodput                2600 served, 0 errors, 0 late beyond 2s | want 2600 served, 0 errors, 0 late
obs-chain: pass gw-c15-solo/outage-counters        push failures + drops 0 before the stop, 18 at the restart | want moved during the stop
obs-chain: pass gw-c15-solo/pause-counters         push failures 15 before the pause, 20 after it | want moved during the pause (pushes end at the deadline)
obs-chain: pass gw-c15-solo/health                 102 samples ok, 0 degraded for the otlp adapter | want ok, or degraded only with adapter export failing: otlp
obs-chain: pass gw-c15-solo/config                 adapters 4, export_errors{reason=otlp} row true, otlp_interval 1000000000, 26 snapshots offered over 25 s | want adapters 4, the row present, otlp_interval 1000000000, 24 to 28 offered
obs-chain: pass fleet/goodput                      800 served, 0 errors, 0 late beyond 2s | want 800 served, 0 errors, 0 late
obs-chain: pass gw-c15-1/final-push                41 in Prometheus after 3ms | want 41 (final CSV flush)
obs-chain: pass gw-c15-1/labelled-tenants          14 | want 14
obs-chain: pass gw-c15-1/counters-untenanted       608 series equal | want 608 series
obs-chain: pass gw-c15-1/counters-tenants          224 series equal | want 224 series
obs-chain: pass gw-c15-1/counters-other            0 series equal | want 0 series
obs-chain: pass gw-c15-1/gauges                    365 series equal | want 365 series
obs-chain: pass gw-c15-1/histograms                378 series equal | want 378 series
obs-chain: pass gw-c15-1/join                      1575 Prometheus series, 21 _sum series and 0 zero series of histograms with no samples (listed differences) | want 1575 series from the CSV flush
obs-chain: pass gw-c15-2/final-push                41 in Prometheus after 3ms | want 41 (final CSV flush)
obs-chain: pass gw-c15-2/labelled-tenants          13 | want 13
obs-chain: pass gw-c15-2/counters-untenanted       608 series equal | want 608 series
obs-chain: pass gw-c15-2/counters-tenants          208 series equal | want 208 series
obs-chain: pass gw-c15-2/counters-other            0 series equal | want 0 series
obs-chain: pass gw-c15-2/gauges                    353 series equal | want 353 series
obs-chain: pass gw-c15-2/histograms                360 series equal | want 360 series
obs-chain: pass gw-c15-2/join                      1529 Prometheus series, 20 _sum series and 0 zero series of histograms with no samples (listed differences) | want 1529 series from the CSV flush
obs-chain: pass gw-c15-3/final-push                41 in Prometheus after 2ms | want 41 (final CSV flush)
obs-chain: pass gw-c15-3/labelled-tenants          13 | want 13
obs-chain: pass gw-c15-3/counters-untenanted       608 series equal | want 608 series
obs-chain: pass gw-c15-3/counters-tenants          208 series equal | want 208 series
obs-chain: pass gw-c15-3/counters-other            0 series equal | want 0 series
obs-chain: pass gw-c15-3/gauges                    353 series equal | want 353 series
obs-chain: pass gw-c15-3/histograms                360 series equal | want 360 series
obs-chain: pass gw-c15-3/join                      1529 Prometheus series, 20 _sum series and 0 zero series of histograms with no samples (listed differences) | want 1529 series from the CSV flush
obs-chain: pass fleet/labelled-tenants             40 | want 40
obs-chain: pass fleet/counters-untenanted          608 series equal | want 608 series
obs-chain: pass fleet/counters-tenants             640 series equal | want 640 series
obs-chain: pass fleet/counters-other               0 series equal | want 0 series
obs-chain: pass fleet/gauges                       677 series equal | want 677 series
obs-chain: pass fleet/histograms                   846 series equal | want 846 series
obs-chain: pass fleet/join                         2771 Prometheus series, 47 _sum series and 0 zero series of histograms with no samples (listed differences) | want 2771 series from the CSV flush
VERDICT: PASS (45 checks, 60 s, result /tmp/zgw-c15/runs/chain-result.json)
```
