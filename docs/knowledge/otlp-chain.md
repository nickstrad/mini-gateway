# OTLP push and the Collector → Prometheus chain (chunk 15, 2026-11-30)

Reference notes for the OTLP/HTTP exporter and the Collector-to-Prometheus verification chain. Full detail: `agent_work/chunks/c15-otlp/NOTES.md`.

## The adapter

- **Deterministic core (`internal/obs/otlp`, determinism-linted):** `otlp.New(Config)` creates the state machine. On the engine goroutine, `Export` updates tenant slots on every publish and takes one `Clone` (plus a frozen copy of the slot set) only when a push is due. The runner drives `Next(now)`, which returns an action (`ActEncode`, `ActSend`, `ActWait`, `ActIdle`, or `ActExit`), and reports completion with `Encoded` and `Done`. Tests drive the core directly with explicit `now` values.
- **HTTP runner (`internal/shell/otlphttp`):** exposes `New`, `Start(spawn)`, `Export`, `PushNext`, `Close(stop)`, and `Decode` (for tests and decoding).
- **Config:** `"obs": {"otlp": {"endpoint": "http://127.0.0.1:4318/v1/metrics", "interval": "10s"}}`. An empty `endpoint` disables the adapter. Both keys use `omitzero`, so existing configs without them keep their exact fingerprint.
- **Constants** (also in the generated tables `docs/capacity-table.md` and `docs/timeout-budget.md`): queue capacity 4 waiting snapshots / 4 MiB encoded, single payload cap 4 MiB, response body read cap 64 KiB, per-attempt push timeout `min(5s, interval/2)`, retry token bucket of 2 tokens refilling at 1 per interval, exponential backoff starting at 250 ms and doubling to `min(5s, interval/2)`, and a shutdown final-push bound of one attempt within 2 s.
- **Test-only plants and `testing/synctest`:** `otlp.SetPlant` lives in `internal/obs/otlp/export_test.go`, and `setPlant` lives in `internal/shell/otlphttp/export_test.go`. Under `testing/synctest`, a goroutine waiting on a `sync.Mutex` is not durably blocked: a test that holds the exporter's lock across a blocking call will never advance virtual time, so do not start a runner goroutine in such a test.

## What the pinned Collector does (contrib 0.145.0, Prometheus v3.9.1, `deploy/obs-dev/images.lock`)

- Accepts the hand-written OTLP JSON payload: string `int64` values, `"unit": ""`, integer `explicitBounds`, and omitted `sum`. Valid requests receive HTTP 200 with `{"partialSuccess":{}}`; non-OTLP bodies receive HTTP 400.
- With `translation_strategy: UnderscoreEscapingWithoutSuffixes`, metric names arrive in Prometheus as sent; the adapter sends `promtext.FamilyName` (including `_total` on counters).
- Labels added beyond `promtext`'s set: `job` (from `service.name`), `instance` (from `service.instance.id`, preserved by `honor_labels: true` in the scrape config), `otel_scope_name`, and—with `resource_to_telemetry_conversion` enabled—`service_name` and `service_instance_id`. The Collector also exposes one `target_info` series per instance and a `_sum` series of `0` for every histogram. Histogram `le` bounds are stored as float strings (such as `"16384.0"`), so compare them numerically.
- Because Prometheus aggregations drop `__name__`, the chain's fleet queries preserve the family name with `label_replace(..., "mg_family", ...)` before applying `sum` or `max without (instance, service_instance_id)`.

## Commands and ports

- `make obs-up` / `make obs-down`: starts and stops the Collector OTLP/HTTP receiver on `127.0.0.1:4318` and Prometheus on `127.0.0.1:9090`. Port and project overrides live in `deploy/obs-dev/env.sh` (`MG_OBS_PROJECT`, `MG_OBS_OTLP_PORT`, `MG_OBS_PROM_PORT`).
- `make run-up OTLP=1`: runs the gateway pushing to the `obs-dev` Collector/Prometheus pair (compose project `<MG_DEV_PROJECT>-obs`) and skips `deploy/dev`'s own Prometheus. `make run-down` removes both projects.
- `scripts/obs-chain.sh`: starts its own compose project (`mg-obs-chain-<pid>`) on free loopback ports, runs `TestObsChain` with `MG_OBS_CHAIN=1`, and writes a result JSON to `RESULT=` (about 70 s wall time on vm-1). The committed result lives at `agent_work/chunks/c15-otlp/obs-chain/result.json` and is checked by G10 (`agent_work/chunks/c15-otlp/gate/hold.py`): any change under the chain's paths fails G10 until `scripts/obs-chain.sh` is re-run. `gate/hold.py` validates every field (schema, version, every check's verdict, clean tree, full commit SHA, image refs and digests), and the watched chain paths include `internal/obs/promtext`, `internal/obs/self.go`, `internal/obs/merge.go`, `internal/obs/csvflush`, `test/e2e/realtier.go`, and `test/e2e/realenv.go`—so editing `promtext` also requires re-running the chain check.
- The chain comparator accepts a histogram `_sum` only when it equals `0` beside its matching `_count`, accepts an extra zero series only for a declared histogram with its declared labels, and rejects any value whose magnitude exceeds `2^53` (because Prometheus samples are `float64`).
- CSV `bucket_hi` is exclusive, so the chain comparator counts a CSV bucket at bound `B` when `bucket_hi - 1 <= B`.
