VERDICT: PASS

## Rulings

All three REVIEW-2 findings are real. This verdict applies after the local
arbitration repairs, not to b500f6b. The loader's drain-nesting refusal and the
accepted narrowing of claims 3 and 16 stand unchanged.

1. **Pool core: real, major, repaired.** Before the fix,
   TestPoolCoreStopWithCancelCapAndQueuedDemand emitted ActDBOpen for connection
   4 in both branches (drain bound and Shutdown). The reproducer registers the
   queued client first, holds two transactions above it, then starts their
   statements just before the drain bound, with MaxCancels=1. It uses the
   supported FIFO queue seam to isolate stale pool demand. This is not evidence
   for the reviewer's additional claim about every shipped-default arrangement:
   the ordinary fair dispatcher reports zero releasable demand while full.
   Separately, the randomized test retains that real fair dispatcher and pool
   core, now with MaxCancels=1, and fails at seed 5 on a db-open at closure.
   Due timers can produce actions before tDrain runs at the same instant;
   closingDown must therefore recognize the absolute drain bound too.

   The regression now rejects opens, writes, and cancel connections, checks an
   empty pool, checks Quiesce after Shutdown, and delivers late timer/open/close
   events. Removing only the new coreExec guard makes both deterministic
   branches fail and makes randomized seed 5 fail with
   "database action db-open on 5 after closure". All 300 random sequences pass
   with the fix. The random action observer checks a batch before driving its
   acknowledgments, avoiding misclassifying earlier actions after a recursive
   acknowledgment advances the engine.

2. **Final reply flush: real, major, repaired.** Before the fix,
   TestDrainSecondSignalInterruptsFinalReplyFlush failed with
   "second signal during flush: done=false err=<nil>". The client stops reading,
   its queued SELECT reaches QueueWait, and the final 53M01 blocks the writer
   after the engine has drained. The stop context now interrupts this wait.
   flushBy is set before the engine step, publication, and listener close; the
   shell timer uses the remaining time to that same deadline.

   The independent wait audit also reproduced an active HTTP handler delaying
   stop in admin.Shutdown. TestDrainSecondSignalInterruptsAdminShutdown failed
   before the additional repair and passes afterward. RunDrain passes stop
   through closeWithStop to the admin shutdown context; cancellation falls back
   to the HTTP server's immediate Close.

3. **Missing retry-storm merge assertion: real, minor, repaired.** Added
   test/analysis/fleet-retry-storm/merge.sql using fleet-storm's complete scalar
   and histogram comparison. A fresh seed-7 run produced base and undivided
   arms; the assertion passed over both. Changing only the first merged
   admission.active_tenants value from 0 to 1 in the undivided arm produced
   exactly one violating row ("merge 1, SQL 0") and exit 1. The original CSV
   was restored. An earlier CSV reserialization mutation was also rejected,
   but the single-value byte-preserving mutation is the useful proof.

## Repairs and other paths

- 57f0b75: engine/pool closure and regressions. coreExec accepts only close
  actions while closing. writeDB rejects all writes, including maintenance
  writes. Both direct checkout and dispatch are guarded, and held-flight
  promotion uses closingDown. endDrain closes residual core/fixed connections
  and cancel connections; the closed core is no longer pumped. Fixed-set drain
  completion now leaves zero open connections, and its expectation was updated.
- a45d2fa: reply-flush and HTTP shutdown cancellation and synctest regressions.
- 58a17b0: complete retry-storm merge SQL.
- e2d9b14: regenerated the fleet guarantee measurements after the shutdown fix.
- b1facf3: early reproduced ruling, preserved before repairs.

The database action audit covered every production emission site: fixed
dialMore, coreDial through coreExec, sendCancel through coreExec, and writeDB.
Release, dirty close (including cancel cap, lifetime, and unread data), pool
checks/keepalive, cancellation completion, and armed pool timers all converge
on those guarded sites. Fixed redials are guarded and their timer is cancelled
at drain end. Existing connection timers are cancelled when residual connections
close. The request paths converge on the guarded direct checkout/dispatch:
waiting retries and requests held by the limit cannot get a new lease; held
coalescer flights cannot promote during closure.

Coverage is a mix of deterministic closure regressions, the 300-sequence
pool-core random test (flights, retries, limit, transactions, partial replies,
resetting, all three endings), both-pool drain tests, and existing pool model,
release, check, cancel and timer tests. There is not a separate newly added
drain-bound test for every dirty EndKind or keepalive outcome. Their no-I/O
property follows from the shared action guard; this is a code-path argument,
not a claim that each combination has been independently randomized.

The shell audit covered RunDrain's select, the final writer joins, admin
Shutdown, dial cancellation, socket abort, engine exit, and goroutine joining.
Client/DB read and write loops and pending dials are released by stop/abort;
existing TestEngineCloseCancelsADialInProgress and the shell suite exercise
those exits. Close retains its existing resource-teardown contract: it joins
goroutines and performs final CSV close. This is not a proof of instantaneous
return under a blocked filesystem or a custom Listener/Dial implementation
that ignores cancellation; ordinary network graceful waits now observe stop.
No separate storage-fault or arbitrary-callback guarantee is inferred.

## Validation

All product changes were committed and the tracked tree was clean before the
acceptance commands began, at 58a17b0. Logs went to /tmp/zgw-c13-arb during
execution; their results are recorded here before scratch removal.

| Command | Result |
| --- | --- |
| `go build ./... && go vet ./...` | PASS |
| `go test -count=1 -timeout 20m ./internal/proxy/... ./internal/pool/... ./internal/shell/... ./internal/config/...` | PASS (proxy 18.6 s; pool 3.2 s; shell 2.1 s; config 0.4 s) |
| `go test -race -count=1 -timeout 20m ./internal/shell/...` | PASS, 10.0 s |
| `go test -count=1 -timeout 30m ./agent_work/adversarial/c13-fleet-drain/...` | PASS, 27.1 s; settled claim exceptions remain as supplied |
| `go test -count=1 -timeout 30m -run 'Fleet(Storm\|Kill\|RollingRestart)' ./test/e2e/` | Exit 0, but heavy scenarios skip without RUN_DIR or a seed |
| Same fleet command with `-seed=7 -v` | PASS, 105.0 s; all three simulator scenarios executed. Tier R tests explicitly skip without MG_TIER_R=1 |
| `RUN_DIR=/tmp/zgw-c13-arb/runs go test -count=1 -timeout 10m -run '^TestScenarioFleetRetryStorm$' ./test/e2e/ -seed=7` | PASS, 5.0 s |
| `scripts/csv-assert.sh /tmp/zgw-c13-arb/runs test/analysis/fleet-retry-storm/merge.sql` | PASS on two fresh runs; precise one-value mutation FAIL as required (one violation, exit 1) |
| `GATE_ONLY=G0,G1,G2,G3 scripts/gate.sh c13-fleet-drain` (once) | G0/G1/G2 PASS; G3 counted PASS (5 growth tests), race PASS (8 package patterns, 94 s). G3 unit FAIL solely on the stale generated fleet-guarantees row; all other packages, including full e2e (549.6 s), passed |
| `go test -count=1 -timeout 20m -run '^TestFleetGuaranteesDocument$' ./test/e2e -fleet-doc-out /tmp/zgw-c13-arb/generated` | PASS; output differs only in drain-off cut count, 9 → 13. Initial scratch run lacked its output directory; rerun after creating it succeeded |
| `go test -count=1 -timeout 5m -run '^TestAdv_9_GenDocsScriptCheckAndMutationSensitivity$' ./agent_work/adversarial/c05-classifier-neon` | PASS, 28.6 s, on clean committed e2d9b14 |

The gate was deliberately not run a second time: the brief asks for one scoped
run and assigns the landing gate to the orchestrator. Its original result was
FAIL, not retroactively green. The generated-document repair and targeted
recheck resolve its sole failure without further product changes.

Tracked evidence logs rewritten by the broad tests were restored with git
checkout. The untracked gate result was removed. No PLAN.md, STATE.md,
adversarial source, INDEX.md, book, or C4 file was edited. Scratch is removed
after recording these results. The final tree is committed and clean.

