VERDICT: NITS

## Findings

1. **MINOR — `test/e2e/c12_tierr_test.go:165` (`untilStormHits`)**
   - **What is wrong:** On the final storm (`n == storms`), when `!last.hit`, `untilStormHits` logs `storm 5 of 5: <kills> kills, <ops> operations, no statement lost in flight; repeating with a fresh gateway and storm`, then immediately exits the loop and fails the arm without repeating.
   - **How you know:** `test/e2e/c12_tierr_test.go:160-167` calls `logf` with the `repeating` message unconditionally on every miss in `for n := 1; n <= storms; n++`. `TestUntilStormHitsFailsWhenNoStormHits` (`test/e2e/c12_stormguard_test.go:39`) asserts `len(logs) == 5`, confirming storm 5 of 5 emits that line right before returning the failure error.
   - **What a fix must achieve:** Log the final missed storm without stating that another repeat will run (for example, include `; repeating with a fresh gateway and storm` only when `n < storms`), and keep `TestUntilStormHitsFailsWhenNoStormHits` checking all five log lines.

## Audit checks

- **Assertion parity (`git diff a240e4b..cad5ab7`):** Every assertion from the old arm body runs inside `tierRRetryStorm` (`test/e2e/c12_tierr_test.go:170-218`) before `untilStormHits` checks `last.hit`, so hit and no-hit storms alike fail immediately via `t.Fatalf`:
  - Duplicate writes (`c12_tierr_test.go:179-182`): `WHERE at = 'retry-' + tag` matches `INSERT INTO marks ... 'retry-%s'` at line 88. Within a storm, any statement applied twice executes the same SQL literal with `'retry-<arm>-<n>'` and triggers `count(*) > 1` (confirmed by M6c). A duplicate *across* the old shared tag `'retry-<arm>'` could not have caught anything now missed: before this change each arm ran once, `off` (`retry-off`) and `on` (`retry-on`) already used separate tags, and `DELETE FROM marks WHERE at LIKE 'retry-%'` (`c12_tierr_test.go:225`) cleared earlier runs. Keeping one shared tag across repeated storms would false-fail because every storm restarts `(client, round)` at `0`. The only cross-storm case not seen by storm `n`'s query — a backend statement surviving `g.Stop()` and committing after storm `n`'s `SELECT` finished — was already unseen between `off` and `on` before this change.
  - Goodput returns and `kills > 0` (`c12_tierr_test.go:197-199`): `s.kills == 0 || late == 0 || lateOK != late`, identical.
  - Fast refusals (`c12_tierr_test.go:200-202`): `len(s.slow) > 0`, identical.
  - Forwards/attempts/retries bound (`c12_tierr_test.go:203-210`): `forwards < attempts || forwards > attempts+retries-refusedAtForward || 10*retries > attempts+floor`, identical.
  - Zero retries with policy off (`c12_tierr_test.go:211-213`): `retry == nil && retries != 0`, identical and now enforced before the `offered > 0` check.
  - Conservation (`c12_tierr_test.go:214-216`, plus `test/e2e/tierr_test.go:101`): `realConservation(final)`, identical and enforced before the `offered > 0` check.
- **Guard can fail and misses are logged:** `untilStormHits` returns `nil` only on `final.Value(obs.ComponentRetry, "offered", none) > 0`, logs every missed storm through `t.Logf`, and returns the error checked by `t.Fatal(err)` (`c12_tierr_test.go:236-238`) after 5 misses.
- **No product code changed:** `git diff --stat a240e4b..cad5ab7` touches only `test/e2e/c12_tierr_test.go`, `test/e2e/c12_stormguard_test.go`, and `agent_work/chunks/issue1-storm-guard/NOTES.md`. G0, G1, and G2 (`GATE_BASE=a240e4b`) pass.
- **Gate G7 with repeated storms:** `internal/shell/admin.go:60,222-224` sets `run_id` to `tierr-retry-storm/gw-tier-r/<unix-ns>`, so every storm writes its own run directory. `stopAndRead` (`test/e2e/tierr_test.go:83-88`) sorts globbed paths and reads the latest run. Both `test/analysis/tierr-retry-storm/budget.sql` and `conservation.sql` check each `run_id` independently and distinguish arms by `retry.policy`. Confirmed against real repeated runs with `retry.offered = 0` in M7.
- **Notes claims (`agent_work/chunks/issue1-storm-guard/NOTES.md`):** Verified commit SHAs (`a240e4b`, `6493ec9`), exact log/error text, grep confirming no external consumer reads `retry-off`/`retry-on` tags, `book/chapters/12-retry-policy.md:309-311` transcript reference, G0/G1/G2 with `GATE_BASE=a240e4b`, unit tests, and miss-rate arithmetic (`1/43 ≈ 2.3%`; `(1/43)^5 ≈ 6.8×10⁻⁹`; `0.1^5 = 10⁻⁵` per arm, `≈ 2×10⁻⁵` per two-arm test).

## Mutation checks

All mutations ran in a scratch copy (`/tmp/zgw-issue1-review1/repo` exported from `cad5ab7`); the worktree `/root/Software/mini-gateway-work/issue1-review` was not modified.

- **M1 — `untilStormHits` returns `nil` when all storms miss** (`c12_tierr_test.go:167` changed from `return fmt.Errorf(...)` to `return nil`): **CAUGHT** by `TestUntilStormHitsFailsWhenNoStormHits` (`five storms that hit nothing passed the arm`).
- **M2 — `untilStormHits` omits `logf` on a missed storm** (`c12_tierr_test.go:165` removed): **CAUGHT** by `TestUntilStormHitsRepeatsANoHitStorm` (`the no-hit storm was not logged: []`) and `TestUntilStormHitsFailsWhenNoStormHits` (`ran [1 2 3 4 5] storms and logged 0, want 5 and 5`).
- **M3 — `untilStormHits` stops after 1 storm on miss** (`for n := 1; n <= 1; n++` at `c12_tierr_test.go:160`): **CAUGHT** by `TestUntilStormHitsRepeatsANoHitStorm` and `TestUntilStormHitsFailsWhenNoStormHits`.
- **M4 — `untilStormHits` ignores `last.hit` and keeps repeating** (`if last.hit { return nil }` removed): **CAUGHT** by `TestUntilStormHitsRepeatsANoHitStorm` (panics indexing past scripted storms).
- **M5 — Drop an assertion (`realConservation`) on a no-hit storm** (wrapped `c12_tierr_test.go:214-216` in `if final.Value(obs.ComponentRetry, "offered", none) > 0`): **NOT CAUGHT** by either `TestUntilStormHits*` (unit tests exercise `untilStormHits` with scripted stubs, not `tierRRetryStorm`) or `TestTierRRetryStorm` (healthy gateway passes conservation anyway).
- **M5b — Control for M5: inject an invariant violation on a genuine no-hit storm** (paused clients during the kill window on storm 1 so `retry.offered == 0` with `codes map[]`, and appended a slow refusal `"53M01 after 600ms"` on `n == 1`): **CAUGHT** immediately on storm 1 (`off-1: refusals were slow`, `on-1: refusals were slow`); `off-2` and `on-2` never ran.
- **M6a — Duplicate query ignores the tag (drops `WHERE at = 'retry-' + tag` at `c12_tierr_test.go:179`)**: **CAUGHT** by `TestTierRRetryStorm/on` against live Postgres 17 (`on-1: a statement was applied twice: [T D:2809 C:SELECT 1 ZI]`), because `off-1` and `on-1` collide on `(client, round)`.
- **M6b — Duplicate query uses mismatched old tag (`WHERE at = 'retry-' + arm` while `INSERT` writes `'retry-' + tag`)**: **NOT CAUGHT** by `TestTierRRetryStorm` (`PASS`), because the query matches 0 rows and returns `D:0`. (Pre-existing property of `SELECT count(*) ... HAVING count(*) > 1`; unmodified code passes the same `tag` variable to both line 88 and line 179.)
- **M6c — Control for per-storm duplicate detection: plant one duplicate row `(0, 0, 0, 'retry-' + tag)` in `marks` before line 179**: **CAUGHT** in both arms (`off-1: a statement was applied twice: [T D:1 C:SELECT 1 ZI]`, `on-1: a statement was applied twice: [T D:1 C:SELECT 1 ZI]`).
- **M7 — Forced real repeat with genuine `offered = 0` on storm 1 + Gate G7 check** (paused clients during the kill window on `*-1` so `off-1` and `on-1` had `4 kills`, `codes map[]`, and `retry.offered = 0` in `metrics.csv`, then ran unmodified `*-2`): **PASSED**. Both arms logged `storm 1 of 5: ... repeating with a fresh gateway and storm`, repeated cleanly (`off-2`: `retry.offered = 3`; `on-2`: `retry.offered = 5`), wrote 4 distinct run directories under `tierr-retry-storm/gw-tier-r/<ns>/`, and `scripts/csv-assert.sh` passed both `budget.sql` and `conservation.sql` over all 4 runs with 0 failures.

## What I ran

- `git diff a240e4b..cad5ab7` and `git show --stat 6493ec9 cad5ab7` — verified 3 files changed, 0 product files.
- `gofmt -l test/e2e` — empty output.
- `go vet ./test/e2e/` — exit 0.
- `go test -count=1 -timeout 2m -run UntilStormHits -v ./test/e2e/` — PASS (`3/3`, `0.009s`).
- `go test -short -count=1 -timeout 15m ./test/e2e/` — PASS (`60.328s`).
- `GATE_OUT=/tmp/zgw-issue1-review1/gate GATE_BASE=a240e4b GATE_ONLY=G0,G1,G2 scripts/gate.sh cr04-head-to-head` — `overall=pass` (G0 tools/gofmt/build/vet/tools-vet/tools-test/tidy, G1 detlint/importlint/boundlint/paniccheck, G2 comments vs `a240e4b`).
- 5 consecutive runs of `TestTierRRetryStorm` against live Postgres 17 containers (started with the same flags as `scripts/tier-r.sh` via `/tmp/zgw-issue1-review1/run-real.sh`, `-timeout 5m` each) — `5/5` PASS (10 storms, 0 repeats, 3 to 9 `08007` lost statements per storm), followed by `scripts/csv-assert.sh /tmp/zgw-issue1-review1/real-runs test/analysis/tierr-retry-storm/*.sql` — `ok` over 10 runs, 0 failures (DuckDB v1.5.5).
- Mutation scripts in `/tmp/zgw-issue1-review1/` (M1–M4 unit tests; M5, M5b, M6a, M6b, M6c, M7 against live Postgres 17 + `scripts/csv-assert.sh`) — results recorded above.
- `git status --short` and `git diff` in `/root/Software/mini-gateway-work/issue1-review` — clean (empty).

NITS CLOSED: finding 1 fixed in 080a93b
