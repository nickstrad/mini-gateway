# Chunk 10 prose notes

## Run A — comments

Commented the Go files added or changed by chunk 10 across five packages (comments only; no code, names, imports, or test logic changed).

### Files commented

- `internal/admission` (commit `32c43ce`): `limit.go`, `gate.go` (checked existing edits and clarified lazy eviction wording on `Gate`, the sink-only heap fix in `Allow`, and `Quiesce`), `queues.go` (`advance` time-at-floor hook), `snapshot.go` (`Limit` and `Gate` fields), `limit_test.go`, `fuzz_limit_test.go`, `gate_test.go`.
- `internal/config` (commit `ee2b2a1`): `limit.go` (checked existing edits), `limit_test.go`, `join_limit_test.go`.
- `internal/obs/admsrc` (commit `338b7d0`): `limit.go` (checked existing edits), `limit_test.go`, `join_health_test.go`.
- `internal/proxy` (commit `919b2eb`): `limit.go` (checked existing edits), `lease.go` (gate-before-coalesce ordering, per-attempt reset of `req.paused`/`req.errored` in `forward`, `limitSent` accounting for forwards/retries vs. followers, and `limitLost` before retry offer in `leaseFailed`), `engine.go` (`limitAccount` on every event in `begin`), `client.go` (`limitClientGone` in `activeGone`), `limit_test.go`, `join_limit_test.go`, `join_limit_ops_test.go`, `join_limit_repair_test.go`.
- `test/e2e` (commit `3639023`): `c10_limit.go` (exported constants, arms, specs, runner, `BinaryDefaults`, and non-obvious scenario settings for `LimitReplyGrace`, `coalesce.ModeOff`, `LimitDefaultsIdle`, and `LimitDefaultsStartup`), `c10_limit_test.go`, `c10_rerun_test.go`, `c10_tierr_test.go`.

### Left out

- `internal/admission/limit_model_test.go` and `internal/admission/gate_model_test.go` contain only unexported reference-model helpers with no `Test*` or `Fuzz*` functions, so they were left unchanged.
- Already-landed files in `internal/proxy` where chunk 10's hooks are self-explanatory (`admission.go`, `config.go`, `fairness.go`, `contracts.go`, `corepool.go`, `dbconn.go`) were left unchanged to avoid clutter.
- Nothing in the comments went beyond what the code and `NOTES.md` support.

### Commands run

- `gofmt -w` and `go vet` per package before each commit.
- `gofmt -l internal test cmd` (empty).
- `go build ./... && go vet ./internal/admission/ ./internal/proxy/ ./internal/config/ ./internal/obs/admsrc/ ./test/e2e/` (green).
- `go test -count=1 -timeout 20m ./internal/admission/ ./internal/config/ ./internal/obs/admsrc/ 2>&1 | tail -n 8` (all three packages green: `internal/admission` 8.963s, `internal/config` 0.294s, `internal/obs/admsrc` 0.448s).
- Diff audit against `dea332a` confirming only comment lines and `gofmt` struct/const alignment changed across the 25 modified `.go` files.
