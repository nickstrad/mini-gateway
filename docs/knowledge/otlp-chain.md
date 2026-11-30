# OTLP push and the Collector → Prometheus chain (chunk 15, 2026-11-30)

Facts a later builder needs. Full detail: `agent_work/chunks/c15-otlp/NOTES.md`.

## The adapter

- Core `internal/obs/otlp` (determinism-linted): `otlp.New(Config)`, `Export` (engine goroutine:
  slot update every publish, one `Clone` when a push is due), then `Next(now)` returns an action
  (`ActEncode`, `ActSend`, `ActWait`, `ActIdle`, `ActExit`), answered with `Encoded`, `Done`.
  Runner `internal/shell/otlphttp`: `New`, `Start(spawn)`, `Export`, `PushNext`, `Close(stop)`,
  `Decode` (test/decoder side). Tests drive the core directly with explicit `now` values.
- Config: `"obs": {"otlp": {"endpoint": "http://127.0.0.1:4318/v1/metrics", "interval": "10s"}}`.
  Empty endpoint = off. Both keys are `omitzero`: old configs keep their fingerprint.
- Constants (generated tables `docs/capacity-table.md`, `docs/timeout-budget.md`): queue 4
  snapshots / 4 MiB, payload 4 MiB, answer read cap 64 KiB, push timeout `min(5s, interval/2)`,
  2 retry tokens + 1 per interval, backoff 250 ms doubling to `min(5s, interval/2)`, final push
  one attempt within 2 s.
- Plants (test-only): core `otlp.SetPlant` in `export_test.go`, runner `setPlant` in its
  `export_test.go`. Under `testing/synctest` a goroutine waiting on a `sync.Mutex` is not
  durably blocked: a test that holds the exporter's lock across a blocking call never advances
  virtual time (start no runner goroutine in such a test).

## What the pinned Collector does (contrib 0.145.0, Prometheus v3.9.1, `deploy/obs-dev/images.lock`)

- Accepts the hand-written JSON: string int64s, `"unit": ""`, integer `explicitBounds`, no `sum`.
  Answers 200 `{"partialSuccess":{}}`; a non-OTLP body gets 400.
- `translation_strategy: UnderscoreEscapingWithoutSuffixes`: names arrive as sent; the adapter
  sends `promtext.FamilyName` (with `_total` on counters).
- Added labels: `job` (service.name), `instance` (service.instance.id; needs `honor_labels: true`
  in the scrape), `otel_scope_name`, and with `resource_to_telemetry_conversion` also
  `service_name`, `service_instance_id`. One `target_info` series per instance. Every
  histogram gains a `_sum` of 0. `le` is stored as a float string (`"16384.0"`): compare numerically.
- Prometheus aggregation drops `__name__`; the chain's fleet queries use
  `label_replace(..., "mg_family", ...)` then `sum`/`max without (instance, service_instance_id)`.

## Commands and ports

- `make obs-up` / `make obs-down`: Collector OTLP/HTTP on `127.0.0.1:4318`, Prometheus on
  `127.0.0.1:9090`; overrides `MG_OBS_PROJECT`, `MG_OBS_OTLP_PORT`, `MG_OBS_PROM_PORT`
  (`deploy/obs-dev/env.sh`).
- `make run-up OTLP=1`: the gateway pushes to the obs-dev pair (project `<MG_DEV_PROJECT>-obs`);
  `deploy/dev`'s own Prometheus is not started. `make run-down` removes both projects.
- `scripts/obs-chain.sh`: own compose project `mg-obs-chain-<pid>` on free ports; runs
  `TestObsChain` (`MG_OBS_CHAIN=1`); writes a result JSON (`RESULT=`). About 70 s on vm-1. The
  recorded result is `agent_work/chunks/c15-otlp/obs-chain/result.json`, held by the chunk's G10
  extra: any change to the chain's paths turns G10 red until the check is re-run. The hold
  (`gate/hold.py`) checks every field of the result (schema, version, each check's verdict, a
  clean tree, a full commit id, image refs and digests) and the chain paths include
  `internal/obs/promtext`, `self.go`, `merge.go`, `csvflush`, `test/e2e/realtier.go` and
  `realenv.go`: touching promtext also means re-running the chain.
- The comparator accepts a histogram `_sum` only as 0 beside its own `_count`, a zero series only
  for a declared histogram with its declared labels, and refuses any value above 2^53 (a
  Prometheus sample is a float64).
- CSV `bucket_hi` is exclusive: the chain counts a bucket at bound B when `bucket_hi − 1 ≤ B`.
