#!/usr/bin/env python3
"""Source of the mini-gateway C4 set. Edit the tables in this file, then run:

    python3 docs/c4/gen.py

It writes docs/c4/model.json (a c4-sdk bundle, schemaVersion 1), one Markdown page per
diagram (Mermaid picture, element table, numbered relationship table), the Mermaid
sources under docs/c4/diagrams/, and the diagram table in docs/c4/README.md between its
markers. Standard library only. Validation steps are in docs/c4/README.md.

The tables describe the TARGET architecture of PLAN.md. What is already built is said in ONE
place, the AS BUILT block just below; at a chunk landing that block is the only edit
(how: docs/knowledge/c4-as-built.md).
"""
import json
import re
from pathlib import Path

# =========================================================================== AS BUILT
# The only part of this file to edit at a chunk landing. Statuses are the c4-sdk's:
# "existing" (drawn solid) for what is listed in BUILT, "planned" (drawn dashed) for the rest.
#
# LANDED    the last chunk that has landed (PLAN.md section 13). Chunk 0 built no element.
# BUILT     element id -> the chunk that built it. List an element only when ALL of its
#           description is true of the code. Never list a neighbour twin (id prefix "n-"):
#           it follows its container. A container is listed only when every one of its
#           components is.
# PARTIAL   element id -> one plain sentence saying what exists so far. The element stays
#           "planned" and the sentence becomes its plannedNotes entry. A container with a
#           built component must be here (or in BUILT); gen.py refuses otherwise.
# REL_BUILT relationship id -> chunk number, or None. Leave it empty unless the rule is
#           wrong for one arrow. The rule: a relationship is built when both its ends are.
#           A chunk number forces "built", None forces "planned".
# LANDED_LETTER  a lettered chunk that landed after chunk LANDED: "a" while chunk 6a is the last
#           landing, so the pages say "chunks 0–6a". A chunk number in BUILT and REL_BUILT is then
#           a whole number or such a name in quotes ("6a"). Set it back to "" when LANDED moves on.
# ALSO_LANDED  whole-numbered chunks that landed out of order, ahead of LANDED: [12] while chunk 12 (the
#           retry policy) had landed and chunks 10 and 11 had not; [11, 12] once chunk 11 (the
#           coalescer) had landed too. LANDED stays the end of the unbroken run, so the pages then
#           said "chunks 0–9 and chunks 11 and 12" and claimed nothing of chunk 10. A later
#           chunk that lands ahead of the run adds itself here. When the run reaches
#           the list, move LANDED on past it and empty the list: chunk 10 landed with 11 and 12
#           already in, so LANDED is 12 and the list is empty.
#           The device first served chunk 8, which landed before chunk 7.
LANDED = 15
LANDED_LETTER = ""
ALSO_LANDED = []

BUILT = {
    # chunk 1 — simulator kernel (diagram 11)
    "developer": 1,   # can run mgsim, the sweep and the fuzz scripts (chunk 6a added make run-up / load / run-down and make report; chunk 14 make bench, scripts/soak.sh and scripts/race-long.sh; chunk 15 make obs-up / obs-down, make run-up OTLP=1 and scripts/obs-chain.sh)
    "s-loop": 1,      # internal/sim: sim.go, queue.go, errors.go
    "s-clock": 1,     # internal/sim: time.go, Timer in sim.go
    "s-streams": 1,   # internal/sim: stream.go
    "s-trace": 1,     # internal/sim: trace.go
    "s-faults": 1,    # internal/sim: fault.go
    "s-inv": 1,       # internal/sim: RegisterInvariant, RegisterQuiesce in sim.go
    "s-net": 1,       # internal/sim/simnet
    "s-simtest": 1,   # internal/sim/simtest (chunk 6a: scripts/sweep.sh prints one line per scenario, raw output under VERBOSE=1)
    "s-toy": 1,       # internal/sim/simtoy
    "s-cli": 1,       # cmd/mgsim (chunk 2 added world.go: the world scenarios and their result table)
    # chunks 2 and 4 — simulated world (diagram 11)
    "s-fakepg": 4,    # internal/sim/fakepg (chunk 2); chunk 4 added SCRAM, the TLS answer and the simulated handshake in auth.go
    "s-workload": 4,  # internal/sim/workload (chunk 2); chunk 4 added SCRAM, the TLS request and the four TLS faults in startup.go
    "s-testclient": 4,  # internal/testclient (chunk 2); chunk 4 added Msg.Data in msg.go, which the workload's SCRAM reads
    "s-simtls": 4,    # internal/sim/simtls
    # chunk 2 — simulated world (diagram 11)
    "s-world": 2,     # internal/sim/world; tier R tests in tierr_test.go, run by scripts/tier-r.sh
    "s-randdist": 2,  # internal/randdist (chunk 14: ZipfWeights)
    "pgproto3": 2,    # in go.mod (github.com/jackc/pgx/v5); imported by fakepg/proto.go and testclient/msg.go
    # chunk 1 — measurement half of internal/obs (diagram 12)
    "o-hist": 1,      # internal/obs: histogram.go
    "o-conserve": 1,  # internal/obs: snapshot.go
    "o-obstest": 1,   # internal/obs/obstest (chunk 3 added conformance.go and golden.go)
    # chunk 3 — observability spine (diagram 12)
    "o-contract": 3,  # internal/obs: Snapshotter in snapshot.go (chunk 1); the import rules of chunk 3 in tools/lint-rules/imports.txt
    "o-registry": 3,  # internal/obs: metric.go (chunk 14: ComponentProcess)
    "o-instance": 3,  # internal/obs: instance.go
    "o-detail": 3,    # internal/obs: detail.go, Config.Detail and the emitter in collector.go
    "o-collector": 3, # internal/obs: collector.go, self.go (chunk 15: PushReporter, PushStats and the otlp_* metrics of component obs in self.go)
    "o-adapter": 3,   # internal/obs: Adapter in collector.go; the conformance test in obstest/conformance.go
    "o-merge": 3,     # internal/obs: merge.go (chunk 13: a second, independent implementation checks it in merge_reference_test.go)
    "o-prom": 3,      # internal/obs/promtext (promtext.go; the checker and decoder in check.go; chunk 15: Folder, Series and SatAdd, which the OTLP adapter uses too)
    "o-json": 3,      # internal/obs/jsonstats
    "o-csv": 3,       # internal/obs/csvflush (schema.go, writer.go, reader.go)
    "o-log": 3,       # internal/obs/logline
    "o-simsrc": 3,    # internal/obs/simsrc (chunk 4 added the fake's authentication counters and the clients' startup counters)
    "o-catalog": 3,   # internal/obs/catalog; scripts/gen-docs.sh, scripts/gen-docs.d/c03-csv-schema.sh; docs/csv-schema.md (chunk 5 added the classifier source, chunk 6 the engine and shell metrics, chunk 6a the load generator's metrics, chunk 7 the pool metrics, chunk 8 the admission metrics, chunk 9 the fairness metrics of component admission, chunk 12 component retry and the engine's retry metrics, chunk 11 component coalescer and the engine's coalesce metrics, chunk 10 the limit and gate metrics of component admission, chunk 13 component fleet, the engine's drain metrics and the pool's draining gauge, chunk 14 component process and the load generator's cycle and per-tenant metrics, chunk 15 the collector's otlp_* metrics; stability_test.go holds every declaration of testdata/base-registry.txt)
    "o-simrun": 6,    # internal/obs/simrun (chunk 3); chunk 4 added wire.go (the wire scenarios), chunk 5 classifier.go (the classifier scenarios), chunk 6 custom.go (a run handed its sources); chunk 7: its tests run the scenarios and their SQL on 4 workers and skip the four heavy pool scenarios under -short; chunk 8: its baseline test also runs the admission scenarios (e2e.AdmissionBaseline in engine_test.go); chunk 9: and the fairness scenarios (e2e.FairBaseline), skipped under -short; chunk 12: and the retry scenarios (e2e.RetryBaselineJobs), skipped under -short; chunk 11: and coalesce-caps-strict, with coalesce-hot-key-strict and its ablation arm outside -short; chunk 10: and the limit scenarios (e2e.LimitBaseline), skipped under -short; chunk 13: fleet.go (Fleet: N collectors, one run directory), Options.Instance, Instances and StopFlushing; chunk 15: Options.Extra, further adapters for a run
    "o-assert": 6,    # scripts/csv-assert.sh, test/analysis (views.sql, guard.sql, 317 assertion files: 5 of chunk 3, 57 of chunk 4, 3 of chunk 5, 130 of chunk 6, 27 of chunk 7, 15 of chunk 8, 8 of chunk 9, 8 of chunk 12, 27 of chunk 11, 8 of chunk 10, 26 of chunk 13 under fleet-*, 3 of chunk 14 under tierr-obs-acceptance, tierr-obs-degraded and tierr-overload); make csv-assert; scripts/chaos.sh (chunk 6a: one line per scenario, a failure's rows and REPLAY line under it; chunk 14: tier S runs every simulator scenario test)
    "o-wiresrc": 4,   # internal/obs/wiresrc
    "o-clssrc": 5,    # internal/obs/clssrc
    "csvfiles": 3,    # written by internal/obs/csvflush; described in docs/csv-schema.md
    "duckdb": 3,      # the command-line tool, pinned to 1.5.x in scripts/csv-assert.sh (chunk 14: and in scripts/bench.sh)
    # chunk 4 — wire sessions (diagram 6)
    "w-framer": 4,    # internal/pgwire: frame.go
    "w-msgs": 4,      # internal/pgwire: frame_encode.go, params.go
    "w-client": 4,    # internal/pgwire: client.go, prestartup.go, client_tenants.go
    "w-backend": 4,   # internal/pgwire: backend.go
    "w-scram": 4,     # internal/pgwire: scram.go, scram_server.go, scram_client.go
    "w-cycle": 4,     # internal/pgwire: CycleTracker in cycle.go
    "w-front": 4,     # internal/pgwire: FrontendTracker in cycle.go
    "w-fatal": 4,     # internal/pgwire: fatal.go
    "w-snapshot": 4,  # internal/pgwire: snapshot_wire.go
    "w-harness": 4,   # internal/pgwire/pgwiretest (proxy.go, fidelity.go, fidelity_sim.go); recording in testdata/startup-postgres17.txt
    "w-world": 4,     # internal/pgwire/pgwiretest/wireworld; run by internal/pgwire/client_sim_test.go and internal/obs/simrun/wire_test.go
    # chunk 5 — statement classifier and the contracts (diagrams 3 and 6)
    "c-work": 5,      # internal/work: work.go
    "w-lexer": 5,     # internal/pgwire: lex.go
    "w-rejects": 5,   # internal/pgwire: rejectlist.go, rejectlist_doc.go; docs/reject-list.md
    "w-classifier": 5,  # internal/pgwire: classify.go, snapshot_classifier.go
    "w-share": 5,     # internal/pgwire: share.go, share_doc.go; docs/safe-shape.md; tier R test in share_tierr_test.go (chunk 11: the section Limits of the generated document, in share_doc.go)
    "w-errors": 5,    # internal/pgwire: errors.go, errors_doc.go, reply.go; docs/error-contract.md (chunk 7 added the row lost-mid-statement-in-transaction; chunk 12 errors_retry.go and the column "Retried by the proxy?")
    "w-clsworld": 5,  # internal/pgwire/pgwiretest/clsworld; run by internal/pgwire/classify_e2e_test.go and internal/obs/simrun/classifier_test.go
    # chunk 6 — walking skeleton (diagrams 1, 2, 3, 5 and 12)
    "app": 6,         # a client connects, logs in and runs statements through cmd/mini-gateway (test/e2e tier R: psql, pgbench-style runs)
    "operator": 6,    # the config file (internal/config), /healthz, /stats and /metrics (internal/shell/admin.go), SIGTERM (cmd/mini-gateway/main.go); chunk 6a added cmd/mgctl; chunk 13: the first SIGTERM or SIGINT drains, a second stops (signalContext in main.go, internal/shell/drain.go); chunk 15: the keys obs.otlp.endpoint and obs.otlp.interval
    "pg": 6,          # the proxy now stands in front of it: tier R of test/e2e runs the binary against Postgres 17
    "c-shell": 6,     # cmd/mini-gateway (main.go); internal/shell (shell.go, engine.go, conn.go, io.go, admin.go, stats.go); chunk 7: cancel.go, keepAliveDialer in shell.go, the write deadline in conn.abort; chunk 13: drain.go (Drain, RunDrain, beginDrain, flushClients, listenerCheck), signalContext and the fleet source in main.go; chunk 14: wireObs in admin.go registers the process source, main.go adds its health rule; chunk 15: wireObs attaches the OTLP exporter when obs.otlp.endpoint is set, Run starts its goroutine through spawn, engineExit calls PushNext before the final publish, closeObs closes it with the stop context; the OTLP rows of contracts.go
    "e-transport": 6, # internal/proxy: api.go (events, actions, the read constants; chunk 7 added ActDBCancel and EvDBCancelDone)
    "e-sessions": 6,  # internal/proxy: client.go (chunk 7: the key map e.keys, the timer tClientIdleTx; chunk 11: the phase cpCoalesced, the flight fields of client and request, request.tenant and request.arrived; chunk 10: request.paused and request.errored, limitClientGone in activeGone; chunk 13: request.drain and request.late, countCut in closeClient)
    "e-backends": 6,  # internal/proxy: dbconn.go (chunk 7: the phases dpChecking and dpCleaning, the core path; chunk 10: pausedAt; chunk 13: the close reason drain, no dial once closing down)
    "e-pipeline": 6,  # internal/proxy: startRequest, gates, enqueue, dispatch, lend, forward in lease.go (chunk 7: the breaker seam now refuses with 53M03, one checkout per enqueue; chunk 8: the queueTouched calls, Expire and Unpop; chunk 9: lend reports the lease start, fairRedispatch at the top of finish in engine.go; chunk 12: forward reports each first attempt, the retry clamps in enqueue and forward, the breaker re-check at the top of dispatch; chunk 11: coalJoin in startRequest, coalSent in forward, the queue push, checkout and lease start under request.tenant; chunk 10: the rate gate's core behind the rate stage of gates, limitSent in forward, which also clears the per-attempt paused and errored; chunk 13: the draining stage counts its refusals for the drain, closingDown stops dispatch, lend and forward; chunk 14: enqueue counts a request as queued after the queue push, so the queued peak never passes the queue's capacity)
    "e-seams": 6,     # internal/proxy: seams.go (chunk 8 added ShedQueue, chunk 7's join its Refuse; chunk 12 the fields Attempt, BreakerOpen, Draining and Deadline of Failure; chunk 11: the extension FlightTable is in coalesce.go; chunk 10: CoreRate in limit.go implements RateGate)
    "e-reset": 6,     # internal/proxy: replyDone, release, startReset, resetJudge, judgeReset in lease.go (chunk 7: coreRelease in corepool.go, the re-seed in the judge; chunk 9: release reports the lease end; chunk 11: every lease end is reported for d.lastTenant; chunk 10: replyDone reports the round trip, limitReplied)
    "e-fail": 6,      # internal/proxy: leaseFailed, statementLost, reachedFor, lostRow in lease.go; reply in client.go (chunk 7: the row for a loss mid-statement inside a transaction; chunk 12: statementLost offers the failure before counting it, matrix.go and docs/fault-matrix.md; chunk 11: flightGone, coalRetried and coalFailed in statementLost, the flight rows of matrix.go; chunk 10: leaseFailed calls limitLost before statementLost)
    "e-clock": 6,     # internal/proxy: timers.go; fireTimers in engine.go (chunk 7 added the timer kinds tPool and tClientIdleTx, chunk 8 tAdmission, chunk 11 tCoalesce, chunk 13 tDrain and fireDeadline)
    "e-publish": 6,   # internal/proxy: snapshot.go; Snapshot and the EvPublish case in engine.go; chunk 7: PoolSnapshot in corepool.go; chunk 8: AdmissionSnapshot in admission.go; chunk 12: RetrySnapshot in retry.go and the retry counters; chunk 11: CoalesceSnapshot in coalesce.go, the gauge Coalesced and the Coalesce counters; chunk 10: AdmissionSnapshot carries the limit's and the gate's snapshots; chunk 13: the drain counters, ClientsByPhase, WorkInProgress, ReqCut and TxCut, drainConserved in drain.go
    "e-proxysim": 6,  # internal/proxy/proxysim (proxysim.go, world.go; chunk 7: the cancel connection; chunk 13: Config.Name, and Kill, Drain and Stop in kill.go)
    "o-enginesrc": 6, # internal/obs/enginesrc (chunk 7: mapPoolPath, the pool source and the breaker rule; chunk 8: the admission source and rule; chunk 12: the retry source and the engine's retry metrics; chunk 11: the coalescer source and rule, mapCoalesce; chunk 13: drain.go, the drain metrics and DrainRule)
    # chunk 6a — operator tools (diagrams 3 and 12)
    "c-mgctl": "6a",  # cmd/mgctl (main.go); internal/mgctl (commands.go, contract.go, session.go, password.go, tls.go)
    "c-dev": "6a",    # deploy/dev (docker-compose.yml, init.sql, env.sh, up.sh, load.sh, down.sh); the run-up, load and run-down blocks of the Makefile; chunk 15: deploy/obs-dev (docker-compose.yml, otelcol.yaml, prometheus.yml, images.lock, env.sh, up.sh, down.sh), the OTLP=1 mode of deploy/dev/up.sh and down.sh, the obs-up and obs-down targets
    "o-report": "6a", # scripts/report.sh; test/analysis/report (sections/*.sql, report_test.go, testdata); make report (chunk 13: section 4.10 and sections/fleet.sql)
    # chunk 7 — the pool (diagrams 2, 3, 5, 8 and 12)
    "c-pool": 7,      # internal/pool (pool.go, breaker.go, rate.go, config.go, snapshot.go; the reference model and FuzzPoolOps in its tests; chunk 13: drain.go)
    "p-acct": 7,      # internal/pool: State and counts in pool.go; Share in config.go; Invariants; Snapshot.Check in snapshot.go
    "p-create": 7,    # internal/pool: Demand, maybeDial and dial in pool.go; the limiter in rate.go
    "p-lease": 7,     # internal/pool: Checkout, pick, lend, Release and cleanEnd in pool.go; ResetMode in config.go
    "p-check": 7,     # internal/pool: needsCheck, startCheck, checkFailed and markSuspect in pool.go
    "p-breaker": 7,   # internal/pool: breaker.go; Allow, connFailure, trialFailed, checkTrial and refuseIfOpen in pool.go
    "p-dirty": 7,     # internal/pool: Release, rollback, StepDone, StepFailed and Lost in pool.go
    "p-reaper": 7,    # internal/pool: expire, expireOne and jitter in pool.go
    "p-cancel": 7,    # internal/pool: cancel, ClientCancel, CancelDone and cancelCleared in pool.go
    "p-snap": 7,      # internal/pool: snapshot.go (chunk 13: Draining)
    "e-corepool": 7,  # internal/proxy: corepool.go; the Pool field in config.go; the tPool case in engine.go (chunk 9: corePump passes the releasable demand, Checkout refreshes it below the pool size, coreRelease and coreDirty report the lease end; chunk 11: coalCancel in clientCancel, coalRefused in refuseWaiting; chunk 10: limitTimedOut in statementDeadline; chunk 13: Pool.Queued in corePump, only closes performed once closing down)
    "o-poolsrc": 7,   # internal/obs/poolsrc (chunk 13: the gauge draining)
    # chunk 8 — admission queues (diagrams 5, 7 and 12)
    "a-queues": 8,    # internal/admission: queues.go, ring.go; observeLIFO and loadGauge in tenant.go (chunk 7's join: Refuse and the shed reason breaker)
    "a-tenants": 9,   # internal/admission: tenantFor, dropQuiet, evictEmpty and statsFor in queues.go; tenant.go (chunk 8); chunk 9: the turn field. The rate gate keeps its own state (chunk 10), so none is here
    "a-rule": 8,      # internal/admission: QueueRule in rule.go; ParseProductRule in config.go; queue.rule in internal/config/queue.go
    "a-rule-timeout": 8,  # internal/admission: TimeoutRule in rule.go
    "a-rule-law": 8,  # internal/admission: ControlLaw, Law and IntervalOverSqrt in rule.go
    "a-arms": 8,      # internal/admission: fifoRule and FollyRule in rule.go; RuleKind.ComparisonArm in config.go
    "e-admq": 9,      # internal/proxy: admission.go; the Admission field in config.go; the tAdmission case and Shutdown in engine.go (chunk 7's join: Refuse); chunk 9: fairness.go (installFair, fairStarted, fairEnded, fairRedispatch, releasable, checkoutDemand, fairnessCheck), the Fairness field in config.go; chunk 10: the dispatcher's limit is the adaptive limit's (limit.go)
    "o-admsrc": 10,   # internal/obs/admsrc (chunk 8: admsrc.go); chunk 9 added fair.go: the fairness totals and the per-tenant in flight, share and time at share; chunk 10 limit.go: the limit and gate metrics and the health rule limit
    "o-h2h": 8,       # scripts/admission-head-to-head.sh; test/analysis/admission-head-to-head (head-to-head.query, head-to-head.md)
    # chunk 9 — fairness between tenants (diagrams 5, 7 and 12)
    "a-dispatch": 9,  # internal/admission: Fair, FairConfig, Pick, LeaseStart, LeaseEnd, SetLimit and Releasable in fair.go; takeTurn and untakeTurn there, the turn in queues.go; Dispatcher, OldestFirst and SetDispatcher in queues.go (chunk 8); the reference model and FuzzFairnessOps in its tests
    # chunk 10 — adaptive limit and rate gate (diagrams 2, 3, 5, 7 and 12). Landed after chunks 11 and 12.
    "c-adm": 10,      # internal/admission: every component of diagram 7 (chunks 8, 9 and 10); the reference models and FuzzLimitOps and FuzzRateGateOps in its tests
    "a-gate": 10,     # internal/admission: Gate, GateConfig, Allow, evict, evictOne, Sweep and Close in gate.go; the rate divided in internal/config/limit.go
    "a-limit": 10,    # internal/admission: Limit, LimitConfig, Sent, Sample, Timeout, ConnectionLost, Ignore, DecreaseStep in limit.go; Queues.SetAdaptive and the Queues.Limit* operations there (chunk 9: SetLimit and Limit in fair.go)
    "a-snap": 10,     # internal/admission: snapshot.go (chunk 8); FairSnapshot in fair.go (chunk 9); LimitSnapshot in limit.go and GateSnapshot in gate.go, each with its Check
    "e-limit": 10,    # internal/proxy: limit.go; the Limit and Rate fields and Timeouts.LimitThreshold in config.go; initGate, initLimit and limitAndGateCheck in engine.go; the hooks in lease.go, client.go, corepool.go
    # chunk 12 — retry policy (diagrams 2, 3, 5, 10 and 12). Landed before chunks 10 and 11.
    "c-retry": 12,    # internal/retry (retry.go, config.go; the reference model and FuzzRetryOps in its tests); internal/retry/retrytest
    "r-policy": 12,   # internal/retry: Policy, Failure, Reason and Decision in retry.go; New
    "r-off": 12,      # internal/retry: Off in retry.go; KindOff, the zero Config, in config.go
    "r-once": 12,     # internal/retry: PreForwardOnce, Decide and eligible in retry.go
    "r-budget": 12,   # internal/retry: Attempt, charge and withdraw in retry.go; the constants, Validate and Share in config.go
    "r-snap": 12,     # internal/retry: Snapshot and its Check in retry.go
    "r-everything": 12,  # internal/retry/retrytest: Everything in everything.go; the Plant bits in config.go
    "e-retry": 12,    # internal/proxy: retry.go; the Retry field in config.go; initRetry in engine.go; the retryEnded calls in lease.go, client.go and corepool.go
    "o-retrysrc": 12, # internal/obs/retrysrc
    # chunk 11 — coalescer (diagrams 2, 3, 5, 9 and 12). Landed before chunk 10.
    "c-coal": 11,     # internal/coalesce (table.go, lists.go, config.go, snapshot.go; the reference model in ref_test.go, FuzzCoalesceOps and FuzzShareKeyIsUnambiguous in its tests)
    "f-join": 11,     # internal/coalesce: Join, eligible and joinTarget in table.go; Mode and JoinMode in config.go
    "f-table": 11,    # internal/coalesce: Table, entry, flight, keyOf, newEntry, newFlight, Started and endFlight in table.go
    "f-waiters": 11,  # internal/coalesce: the followers of a flight, members, Leave and removeID in table.go
    "f-deadline": 11, # internal/coalesce: advance, expire, Sweep, Next and Shutdown in table.go; after in config.go
    "f-reply": 11,    # internal/coalesce: Stored, detach, Finish and deliverAll in table.go
    "f-neg": 11,      # internal/coalesce: noShareList in lists.go; addNoShare in table.go
    "f-notice": 11,   # internal/coalesce: Notice, notify and TakeNotice in table.go
    "f-snap": 11,     # internal/coalesce: snapshot.go; hotKeys and tenantStats in lists.go
    "e-coal": 11,     # internal/proxy: coalesce.go; the Coalesce field in config.go; initCoalesce and the tCoalesce case in engine.go (chunk 13: no promotion once closing down, drainHandoff)
    "e-relay": 11,    # internal/proxy: relay, relayEvents and relayed in lease.go; writeClient and the pauses in client.go (chunk 6); chunk 11: coalStoring and coalReady in coalesce.go, called from relay and relayEvents
    "o-coalsrc": 11,  # internal/obs/coalsrc
    # chunk 13 — fleet configuration and graceful drain (diagrams 1, 2, 3, 4, 5, 8 and 12)
    "c-engine": 13,   # internal/proxy, internal/proxy/proxysim: every component of diagram 5 (chunks 6 to 13)
    "e-drain": 13,    # internal/proxy: drain.go (startDrain, drainProgress, drainBoundFired, endDrain, closingDown, the class counters, drainCheck, drainQuiet); the EvDraining and tDrain cases in engine.go; Timeouts.DrainBound
    "e-fleetsim": 13, # internal/proxy/proxysim: fleet.go (BuildFleet, the invariant proxysim.fleet, Kill, Restart, Finish); Engine.DBInUse, CancelsOpen and PoolDials in internal/proxy/fleet.go
    "c-config": 13,   # internal/config (chunks 6 to 12); chunk 13: fleet.go (deriveFleetBudget, validateDrainNesting, the two fleet warnings, FleetSnapshot), the cap on fleet.instances in validate.go; chunk 15: OTLP in config.go, its checks and default in validate.go
    "p-drain": 13,    # internal/pool: drain.go (Drain, Undrain, Queued, drainIdle, drainCheck); CloseDrain and the drainQuiet test in maybeDial in pool.go
    "o-health": 13,   # internal/obs: health.go (chunk 3); the rules of chunks 6, 7, 8, 10 and 11; chunk 13: DrainRule in internal/obs/enginesrc/drain.go, listenerCheck in internal/shell/drain.go; chunk 14: the rule process in internal/shell/procsrc (HealthRules, checkFDs)
    "o-fleetsrc": 13, # internal/obs/fleetsrc; obs.ComponentFleet in internal/obs/metric.go; registered in cmd/mini-gateway/main.go and test/e2e/c13_fleet.go
    "d-clients": 13,  # the spreading test clients: test/e2e/c13_client.go (tier S), FleetDial in c13_real.go (tier R)
    "i-spread": 13,   # test/e2e/c13_client.go: SpreadInstance (client i to instance i mod N, the next instance after a refusal or a loss)
    "d-tier": 13,     # test/e2e/c13_tierr_test.go: three processes of the binary, ids gw-1 to gw-3, one fleet block; tier S: proxysim.BuildFleet
    "i-gw1": 13,      # as d-tier; the drain: internal/shell/drain.go and cmd/mini-gateway/main.go
    "i-gw2": 13,
    "i-gw3": 13,
    "d-db": 13,       # internal/config/validate.go: fleet.backend_connections + 3 must fit fleet.backend_max_connections; the cancel warning in fleet.go
    "i-pg": 13,       # TestTierRFleetStormStaysWithinTheFleetBudget counts the backends of a real Postgres 17; in tier S the invariant proxysim.fleet
    # chunk 14 — benchmarks and their evidence (diagrams 3, 11 and 12)
    "c-e2e": 14,      # test/e2e (chunks 6 to 15: 40 tier R tests; chunk 15: c15_tiers_test.go, c15_tierr_test.go, and TestObsChain with c15_chain.go and c15_compare.go); cmd/loadgen, internal/loadgen and internal/loadgen/live (chunk 6a; chunk 14: shape.go, tenants.go, calibrate.go, live/storm.go, live/calibrate.go); test/bench/benchrun, test/bench/gwarm, scripts/bench.sh, soak.sh, race-long.sh
    "h-procsrc": 14,  # internal/shell/procsrc (procsrc.go, fds.go); registered in internal/shell/admin.go (wireObs); the rule added in cmd/mini-gateway/main.go and test/bench/gwarm
    "o-bench": 14,    # the report half of scripts/bench.sh; scripts/bench-archive.sh, scripts/bench-provenance.sh; test/analysis/bench (sql/views.sql and 16 SQL files, margins.csv, bench_test.go)
    # chunk 15 — OTLP push exporter and the production chain (diagrams 1, 2, 3, 4 and 12). The last build chunk.
    "o-otlp": 15,     # internal/obs/otlp (otlp.go: Core; encode.go); the conformance, golden and whole-catalog tests beside it
    "h-otlphttp": 15, # internal/shell/otlphttp (otlphttp.go: Exporter; decode.go: Decode, used by tests); created in internal/shell/admin.go (wireObs)
    "o-chain": 15,    # scripts/obs-chain.sh; test/e2e/c15_chain.go, c15_compare.go and TestObsChain in c15_chain_test.go; test/analysis/obs-chain/sql (3 files); recorded inputs in test/e2e/testdata/obs-chain
    "otelcol": 15,    # deploy/obs-dev/otelcol.yaml and docker-compose.yml (otel/opentelemetry-collector-contrib 0.145.0, pinned by digest in images.lock)
    "prom": 15,       # deploy/obs-dev/prometheus.yml (v3.9.1, scrapes otelcol:8889); deploy/dev's Prometheus scrapes /metrics directly (chunk 6a)
    "telemetry": 15,  # the Collector and Prometheus of deploy/obs-dev; the flushed CSV files and DuckDB (chunk 3); deploy/dev's Prometheus (chunk 6a)
    "c-obs": 15,      # internal/obs and its sub-packages: every component of diagram 12 (chunks 1 and 3 to 15)
    "gw": 15,         # every build chunk has landed (chunks 1 to 15); what is still dashed inside it is said on the wire layer's and the simulator's rows
    "d-ops": 15,      # scripts/obs-chain.sh: one Collector and one Prometheus take the pushes of three running instances
    "i-tel": 15,      # test/e2e/c15_chain_test.go (the fleet phase) and c15_compare.go: sums and maxima over the instance label in Prometheus equal obs.Merge of the three final flushes; chunk 13: the same merge in SQL over the CSV files
}

PARTIAL = {
    "c-sim": "Built in chunks 1, 2 and 4: every component drawn here — the kernel (internal/sim), simnet, simtest, the toy "
             "protocol (simtoy), cmd/mgsim, the fake Postgres, the simulated clients, the test client, the simulated TLS "
             "handshake (simtls), the scenario world with its five direct baselines (clients straight at the fake, no "
             "proxy) and the fidelity runner, and scripts/tier-r.sh. Since chunk 6 the engine runs on it, through the "
             "engine's own test package internal/proxy/proxysim. Not built: no synthetic workload drives the cores "
             "(the four cores built so far, the pool, admission, the retry policy and the coalescer, are driven by their own "
             "reference-model tests and through the engine). Chunk 13 changed no package here: the "
             "three-instance world is the engine's test package proxysim (the simulator fleet on the engine "
             "diagram). Chunk 14 added the Zipf weight table to internal/randdist.",
    "c-pgwire": "Built in chunks 4 and 5 (internal/pgwire): every component drawn here except the codec boundary. Chunk 4: "
                "the framer, the hand-written message coding, both session machines, the SCRAM-SHA-256 functions, the "
                "two trackers, the startup FATAL replies, the wire snapshot, and the test packages pgwiretest and "
                "wireworld. Chunk 5: the SQL lexer, the reject list, the statement classifier, the safe-shape "
                "recogniser, the error table with its reply builders, and the test package clsworld. Chunk 6: the "
                "engine drives this code, and the client session machine takes every FATAL from the error table "
                "(three startup rows added). Not built: the "
                "codec boundary (no file in the package imports pgproto3; the reply builders code their messages by "
                "hand). Nothing produces outcomes yet.",
}

REL_BUILT = {
    # The system is built, but its wire layer does not import pgproto3 (the codec boundary, see the wire layer's row).
    "r-gw-lib": None,
    # Arrows that are wholly true of the code although one end is only partly built (PARTIAL).
    "m16": 4,   # fakepg/auth.go and backend.go import internal/pgwire (ScramServer, Verifier, AppendNegotiateProtocolVersion)
    "m43": 4,   # workload/startup.go imports internal/pgwire (ScramClient)
    # Container arrows of the partly built simulator harness that are wholly true of the code:
    "s9": 2,    # the pgproto3 requirement entered go.mod in chunk 2
    "s13": 1,   # cmd/mgsim and go test run scenarios from a seed since chunk 1
    "s16": 2,   # scripts/tier-r.sh
    # Diagram 6 arrows from the wire layer's test packages to the partly built simulator harness:
    "w33": 4,   # pgwiretest/proxy.go and fidelity_sim.go import sim, simnet, simtls, fakepg
    "w35": 4,   # wireworld/wireworld.go imports sim, simnet, fakepg, workload
    "w50": 5,   # clsworld/clsworld.go imports sim, simnet, fakepg, workload and testclient
    # The query-cycle tracker (chunk 4) does not import internal/work: nothing produces outcomes yet.
    "w16": None,
    # Diagram 12 arrows that are wholly true of the code although one end is only partly built:
    "o4": 3,    # Collector.Health evaluates a HealthTable (obs/health.go)
    "o22": 2,   # simtoy, fakepg and workload tests call obstest.RequirePlain, MergeMoved, NeverMoved
    "o34": 3,   # simsrc maps sim.Snapshot, simnet.Snapshot, fakepg.Snapshot and AuthSnapshot, workload.Snapshot
    "o40": 3,   # simrun wraps world.SimDriver and calls world.Drive
    "o50": 2,   # obs.Gauge and obs.Conserve in fakepg/snapshot.go and workload/snapshot.go
    "o51": 2,   # obs.Histogram in workload/workload.go; obs.HistogramSnapshot in world/check.go
    "o52": 4,   # wiresrc/wiresrc.go maps pgwire.WireSnapshot
    "o55": 4,   # simrun/wire.go builds and runs a wireworld.World; simrun/classifier.go a clsworld.World (chunk 5)
    "o57": 5,   # clssrc/clssrc.go maps pgwire.ClassifierSnapshot, ReplySnapshot and SyncDiscardSnapshot
    # Chunk 6. Context arrows of the partly built system that are wholly true of the binary:
    "r-app-gw": 6,  # test/e2e tier R: psql and scripted clients through cmd/mini-gateway, client TLS on
    "r-op-gw": 6,   # internal/config (the file, the fleet block), internal/shell/admin.go, signalContext in cmd/mini-gateway/main.go
    "r-gw-pg": 6,   # pool.connections, lent per transaction (internal/proxy/lease.go); since chunk 7 opened on demand by the pool core
    "r-tel-gw": 6,  # /metrics and /stats on the admin port (internal/shell/admin.go)
    # Chunk 6. Container arrows with the partly built engine, wire layer, observability, config or suite at one end:
    "c3": 6,    # shell/engine.go: the mailbox, core.Step, execute
    "c4": 6,    # proxy/client.go, dbconn.go and lease.go import internal/pgwire
    "c11": 6,   # proxy/snapshot.go uses obs.Gauge, obs.Histogram and obs.Conserve; the EvPublish case in engine.go
    "c12": 6,   # shell/admin.go: wireObs, publish, the three handlers
    "c13": 6,   # shell/admin.go: /metrics and /stats
    "c15": 6,   # cmd/mini-gateway/main.go: config.Load, then File.Proxy and the TLS configs
    "s1": 6,    # proxysim/proxysim.go imports sim, simnet and simtls; world.go adds fakepg
    "s10": 6,   # test/e2e/simtier.go (RunSim), driver.go (ProxyDriver)
    "s11": 6,   # test/e2e/realtier.go and realenv.go start the binary; realclient.go drives it
    "s12": 6,   # test/e2e/realenv.go starts the container; tierr_test.go checks pg_stat_ssl and the dirty-check query
    "s17": 6,   # test/e2e/simtier.go and opfuzz.go build a proxysim.World; the canaries set proxy.Plant bits
    "s18": 6,   # proxy/seams.go, lease.go and client.go import internal/work
    # Chunk 6. Diagram 5 arrows that are wholly true although the relay, the drain controller or a neighbour is partly built:
    "e5": 6,    # client.go: pgwire.ClientSession, FrontendTracker, SyncDiscard
    "e6": 6,    # dbconn.go: pgwire.BackendSession, CycleTracker
    "e14": 6,   # lease.go: dbData hands reply bytes to relay
    "e15": 6,   # lease.go: relayed calls writeClient
    "e17": 6,   # client.go: reply builds the row's bytes with pgwire.ReplyBuilder
    "e19": 6,   # engine.go: EvDraining sets the input that gates reads
    "e73": 13,  # proxysim/fleet.go: BuildFleet makes one sim.Sim, one simnet.Net and one fakepg.Server; RegisterInvariant("proxysim.fleet")
    "e20": 6,   # snapshot.go: obs.Gauge, obs.HistogramSnapshot, obs.Conserve
    "e22": 6,   # proxysim.go imports sim, simnet, simtls; world.go fakepg
    "e27": 6,   # lease.go: startRequest calls the Classifier seam, a *pgwire.Classifier
    "e29": 6,   # lease.go: pgwire.AppendQuery and the pgwire.Framer inside resetJudge
    # Chunk 6. Diagram 6 arrows from the partly built engine to built wire components:
    "w1": 6,    # proxy/client.go: startupData drives pgwire.ClientSession
    "w2": 6,    # proxy/dbconn.go: backendActs drives pgwire.BackendSession
    "w3": 6,    # proxy/lease.go: relay feeds pgwire.CycleTracker
    "w4": 6,    # proxy/lease.go: startRequest
    "w5": 6,    # proxy/client.go: reply; the SyncDiscard rule in front
    "w17": 6,   # proxy/client.go: front feeds pgwire.FrontendTracker
    "w53": 6,   # proxy/lease.go: resetJudge holds a pgwire.Framer
    "w54": 6,   # proxy/engine.go: one pgwire.WireStats handed to both session configs
    "w55": 6,   # proxy/lease.go: pgwire.AppendQuery
    # Chunk 6. Diagram 11 arrows from the partly built engine (its test package proxysim) and suite to built simulator components:
    "m6": 6,    # proxysim.go: accept, dial, readChunk, flush on simnet ends
    "m17": 6,   # proxysim.go: Trace(kindClose, ...) in shut; writeState
    "m18": 6,   # proxysim.go: RegisterInvariant, RegisterQuiesce, RegisterState in New
    "m46": 6,   # proxysim.go: clientHandshake, dbHandshake
    "m47": 6,   # proxysim/world.go: BuildWorld calls fakepg.New
    "m48": 6,   # test/e2e/driver.go: ProxyDriver embeds world.SimDriver
    "m49": 6,   # test/e2e/simtier.go turns on the fake's statement and write logs; checks.go reads them
    "m50": 6,   # test/e2e/opfuzz.go: DecodeOps returns []sim.Fault
    "m51": 6,   # test/e2e/simclient.go and realclient.go import internal/testclient
    # Chunk 6. Diagram 12 arrows with the partly built engine, suite or health element at one end:
    "o7": 6,    # shell/admin.go: serveHealth, Health (the listener rule)
    "o18": 6,   # test/e2e/simtier.go (simrun.Custom); tierr_test.go (csvflush.Read, RoundTrip)
    "o19": 6,   # scripts/chaos.sh runs csv-assert.sh over every scenario of both tiers
    "o61": 6,   # enginesrc.go: Map(proxy.Snapshot), Sources(*proxy.Engine)
    "o66": 6,   # enginesrc.go: HealthRules
    "o69": 6,   # test/e2e/simtier.go: simrun.Custom
    # Chunk 6a. Arrows of the operator tools that are wholly true although one end is only partly built:
    "g3": "6a",  # mgctl/contract.go: pgwire.ErrorRows; session.go: pgwire.ScramClient; commands.go: the verifier
    "g4": "6a",  # mgctl/commands.go: config.Load in ConfigCheck and ConfigShow
    "g5": "6a",  # mgctl/session.go imports internal/testclient
    "g6": "6a",  # loadgen/live/live.go: mgctl.Login, mgctl.ProxyMade; cmd/loadgen/main.go: mgctl.ClientTLS, ReadPasswordLine
    "d4": "6a",  # deploy/dev/load.sh runs the loadgen binary up.sh built
    "d6": "6a",  # deploy/dev/docker-compose.yml (prometheus); up.sh writes prometheus.yml and waits on /api/v1/targets
    "o21": "6a", # deploy/dev: Prometheus scrapes the gateway's admin /metrics
    "o70": "6a", # loadgen/metrics.go: Source; loadgen/live/live.go: obs.NewCollector, Register, Publish
    "o71": "6a", # catalog/catalog.go: reg.Declare(obs.ComponentLoadgen, loadgen.Metrics()...)
    # Chunk 8. Arrows of the admission queues that are wholly true although one end is only partly built:
    "c16": 8,   # admission/snapshot.go and tenant.go: obs.Gauge, obs.Histogram, obs.Conserve; obs/admsrc reads the snapshot
    "e30": 8,   # proxy/admission.go: AdmissionQueue holds an *admission.Queues
    "a2": 8,    # proxy/admission.go: Push, Pop, RemoveAt, Expire, Refuse, Sweep, Next, TakeShed, Unpop, Close
    "a5": 8,    # proxy/admission.go: Engine.AdmissionSnapshot
    "a10": 8,   # admission/queues.go: pick calls Dispatcher.Pick over the tenants with waiting work
    "a14": 8,   # admission/queues.go: tenantFor; a tenantQueue holds the ring
    "a16": 8,   # admission/snapshot.go: obs.Gauge, obs.HistogramSnapshot, obs.Conserve
    # Chunk 9. Arrows of the fair dispatcher that are wholly true although one end is only partly built:
    "a3": 9,    # proxy/fairness.go: installFair (NewFair, SetDispatcher), fairStarted, fairEnded, releasable, checkoutDemand
    "a12": 9,   # admission/fair.go: before compares TenantView.Turn; waiting and activeWeight read the tenant queues
    # The fair dispatcher (chunk 9) does not import internal/work: it takes a tenant as a string.
    "a15": None,
    # Nor does any other file of internal/admission (the gate and the limit of chunk 10 take strings and integers too).
    "s4": None,
    # Chunk 10. Arrows of the limit and the gate that are wholly true although the engine is only partly built:
    "c5": 10,   # proxy/limit.go: CoreRate.Allow at the gate; proxy/admission.go: push and pop; the Queues.Limit* reports of every completion
    "a1": 10,   # proxy/limit.go: CoreRate.Allow calls Gate.Allow, from gates in lease.go
    "a4": 10,   # proxy/limit.go: limitSent, limitReplied, limitLost, limitTimedOut, limitClientGone call the Queues.Limit* operations
    "o76": 8,   # admsrc/admsrc.go: Map(admission.Snapshot)
    "o79": 10,  # admsrc/admsrc.go: HealthRules (chunk 8), with limitHealthRule of limit.go (chunk 10); appended in enginesrc.HealthRules
    "o82": 8,   # scripts/admission-head-to-head.sh: run() calls go test -run TestScenarioAdmissionHeadToHead ./test/e2e
    # Chunk 7. Arrows of the pool that are wholly true although the engine, observability or health is only partly built:
    "c7": 7,    # proxy/corepool.go: CorePool holds a *pool.Pool; engine.go and dbconn.go call it
    "c17": 7,   # pool/snapshot.go and pool.go: obs.Gauge, obs.Histogram; obs/poolsrc reads the snapshot
    "p1": 7,    # proxy/corepool.go: CorePool.Checkout; coreRelease and coreDirty call Release
    "p2": 7,    # proxy/corepool.go: CoreBreaker.Allow; dbconn.go: DialFailed; coreLost: Lost; coreExec: ActRefuseQueued
    "p3": 7,    # proxy/corepool.go: coreDirty (Release with an End), coreStepDone, coreStepFailed
    "p4": 7,    # proxy/corepool.go: clientCancel calls ClientCancel; cancelDone calls CancelDone
    "p5": 7,    # proxy/corepool.go: Engine.PoolSnapshot
    "p17": 7,   # proxy/corepool.go: coreExec performs ActCheck; coreStepDone and coreStepFailed report the result
    "p18": 7,   # pool/snapshot.go: obs.Gauge, obs.HistogramSnapshot; pool.go: obs.Histogram
    "p19": 7,   # proxy/corepool.go: corePump calls Demand, coreOpened calls Opened; dbconn.go: DialFailed
    "p20": 7,   # proxy/corepool.go: poolTimer calls Tick; corePump arms tPool at Next
    "o86": 7,   # poolsrc/poolsrc.go: HealthRules; appended in enginesrc.HealthRules
    # Chunk 12. Arrows of the retry policy that are wholly true although the engine, observability or the suite is only partly built:
    "c9": 12,   # proxy/retry.go: RetryCore holds a retry.Policy; attempted calls Attempt, offerRetry calls Decide through the seam
    "c18": 12,  # retry/retry.go: obs.Gauge and obs.Conserve; obs/retrysrc reads the snapshot
    "t1": 12,   # proxy/retry.go: RetryCore.Retry calls Policy.Decide with a retry.Failure
    "t2": 12,   # proxy/retry.go: attempted calls RetryCore.Attempt, from forward in lease.go
    "t3": 12,   # proxy/retry.go: Engine.RetrySnapshot
    "t8": 12,   # retry/retry.go: obs.Gauge (Level), obs.Conserve in Snapshot.Check
    "t10": 12,  # test/e2e/c12_retry.go: the arm everything hands retrytest.NewEverything to the engine's retry seam
    # Chunk 11. Arrows of the coalescer that are wholly true although the engine, observability or health is only partly built:
    "c6": 11,   # proxy/coalesce.go: CoreCoalescer holds a *coalesce.Table; coalJoin, coalStoring, coalReady, coalLeave, coalTimer, coalNotices
    "c19": 11,  # coalesce/snapshot.go and table.go: obs.Gauge, obs.Histogram, obs.Conserve; obs/coalsrc reads the snapshot
    "f1": 11,   # proxy/coalesce.go: coalJoin calls Admit (Table.Join) with the request's work unit
    "f2": 11,   # proxy/coalesce.go: coalLeave calls Depart (Table.Leave) with LeaveCancel or LeaveGone
    "f3": 11,   # proxy/coalesce.go: coalStoring calls Stored; coalReady and coalFailed call Finish
    "f4": 11,   # proxy/coalesce.go: Engine.CoalesceSnapshot
    "f14": 11,  # proxy/coalesce.go: coalNotices takes every notice after each call; coalNotice acts on it
    "f16": 11,  # proxy/coalesce.go: coalArm arms tCoalesce at Next; coalTimer calls Sweep; coalShutdown calls Shutdown
    "f18": 11,  # proxy/coalesce.go: coalSent calls Started, from forward in lease.go
    "f17": 11,  # coalesce/snapshot.go: obs.Gauge, obs.HistogramSnapshot, obs.Conserve; table.go: obs.Histogram
    "o93": 11,  # coalsrc/coalsrc.go: HealthRules; appended in enginesrc.HealthRules
}
# =========================================================================== end of AS BUILT

HERE = Path(__file__).resolve().parent
LANDED_NAME = "%d%s" % (LANDED, LANDED_LETTER)
assert all(isinstance(c, int) and c > LANDED + 1 for c in ALSO_LANDED) and ALSO_LANDED == sorted(set(ALSO_LANDED)), \
    "ALSO_LANDED holds whole chunks that landed past a chunk that has not: %s" % ALSO_LANDED
REVISION = "target-approved-2026-11-24-rulings+built-through-chunk-%s" % "+".join([LANDED_NAME] + ["%d" % c for c in ALSO_LANDED])
SRC = ["plan"]

E = {}      # id -> element
R = {}      # id -> relationship
D = []      # diagrams, in page order
IMPL = set()  # relationship ids that mean "implements"


def el(id, kind, name, desc, tech=None, parent=None, tags=(), **extra):
    e = {"id": id, "kind": kind, "name": name, "description": desc, "status": "planned",
         "tags": list(tags), "plannedNotes": [], "docIds": [], "sourceIds": SRC}
    if parent:
        e["parentId"] = parent
    if tech is not None:
        e["technology"] = tech
    e.update(extra)
    assert id not in E, id
    E[id] = e


def rel(id, src, dst, label, tech=None, kind=None):
    r = {"id": id, "sourceId": src, "targetId": dst, "label": label, "status": "planned",
         "plannedNotes": [], "docIds": [], "sourceIds": SRC}
    if tech:
        r["technology"] = tech
    if kind == "implementation":
        # c4-sdk 0.1.0 allows the "implementation" relationship kind between code elements only,
        # so the model records it in the technology text and the pictures draw it dashed.
        IMPL.add(id)
        r["technology"] = (tech + ", " if tech else "") + "interface implementation"
    assert id not in R, id
    assert src in E and dst in E, (id, src, dst)
    R[id] = r


def person(id, name, desc):
    el(id, "person", name, desc)


def system(id, name, desc, tech=None, tags=()):
    el(id, "softwareSystem", name, desc, tech=tech, tags=tags)


def container(id, name, desc, tech="Go package", tags=()):
    el(id, "container", name, desc, tech=tech, parent="gw", tags=tags, containerType="application")
    # A neighbour twin, used only inside other containers' component views (c4-sdk 0.1.0
    # accepts a container in a component view only when the element is tagged external).
    el("n-" + id[2:], "container", name, "Neighbour in a component view: stands for the container `%s`." % id,
       tech=tech, parent="gw", tags=("external", "neighbour"), containerType="application")


def comp(parent, id, name, desc, tech="Go", tags=()):
    el(id, "component", name, desc, tech=tech, parent=parent, tags=tags)


# --------------------------------------------------------------------------- people, systems
person("app", "Client application",
       "Any program that speaks the Postgres wire protocol. Its startup user name selects its tenant.")
person("operator", "Operator",
       "Runs proxy instances, writes the config file with its static fleet block, reads health and stats (directly "
       "or with mgctl), and stops an instance with SIGTERM or SIGINT: the first signal drains it, a second stops it at once.")
person("developer", "Developer or reader",
       "Runs simulator scenarios from a seed, replays a failure from its printed REPLAY line, runs make test / chaos / bench, "
       "starts the dev stack and puts load on it (make run-up / load / run-down), starts a Collector and a Prometheus "
       "(make obs-up / obs-down), reads a run as a report (make report).")
system("gw", "mini-gateway",
       "A proxy that speaks the Postgres wire protocol (simple-query subset) in front of one Postgres: a hard-capped "
       "connection pool lent per transaction, per-tenant admission with two CoDel modes, read coalescing, an "
       "off-by-default retry policy, snapshot observability. Terminates client TLS; logs clients in with "
       "SCRAM-SHA-256. Runs as N independent instances.",
       tech="Go; one external package (pgproto3)")
system("pg", "Postgres",
       "One ordinary Postgres server. Sees at most the fleet's connection budget, all logged in as one role.",
       tech="PostgreSQL 17", tags=("external",))
system("telemetry", "Metrics and log readers",
       "Everything that reads what the adapters produce: a Prometheus fed through an OpenTelemetry Collector or by "
       "direct scrape, and flushed CSV files read by tests and DuckDB. They merge across instances; no "
       "component knows about them. The observability component view shows them one by one.", tags=("external",))
system("csvfiles", "Flushed CSV files",
       "One directory per run on local disk: run.csv, metrics.csv, histograms.csv, schema version 1 (PLAN.md section "
       "7.7; columns in docs/csv-schema.md). Same columns in every flush; every tenant has its own rows; run.csv "
       "is written last, so a run without it did not finish. Nothing has to be running to read them.",
       tech="CSV files", tags=("external",))
system("duckdb", "DuckDB (analysis tool)",
       "The DuckDB command-line tool (version family 1.5.x), run after a run by scripts/csv-assert.sh, "
       "scripts/report.sh and scripts/bench.sh, and by hand. "
       "Reads the flushed files with read_csv and runs SQL over them. Never imported, linked or started by the proxy.",
       tech="DuckDB CLI, SQL", tags=("external",))
system("otelcol", "OpenTelemetry Collector",
       "Receives the proxy's OTLP/HTTP push on port 4318, batches it and exposes the metrics on a Prometheus "
       "endpoint, port 8889. It adds no suffix to a name and turns the resource attributes into labels, so the "
       "instance id arrives as the instance label. It adds a sum series of value 0 to every histogram. Dev setup: "
       "docker-compose in deploy/obs-dev, image pinned by digest (make obs-up).",
       tech="otlp receiver, batch processor, prometheus exporter", tags=("external",))
system("prom", "Prometheus",
       "End of the production path. Scrapes the Collector every second in the dev setup and keeps its instance "
       "label; sees low-cardinality labels and the bounded tenant label only. Fleet totals are sums over the "
       "instance label, or maxima for a high-water mark. It can scrape an instance's /metrics directly instead, "
       "as the dev stack's Prometheus does; one Prometheus should use one route.", tech="Prometheus", tags=("external",))
system("pgproto3", "pgproto3 (from pgx/v5)",
       "Go package github.com/jackc/pgx/v5/pgproto3: Postgres wire message structs with Encode and Decode. "
       "The one external dependency, used for message encoding only.", tech="Go library", tags=("external",))

# --------------------------------------------------------------------------- containers
container("c-shell", "Shell and binary",
          "cmd/mini-gateway and internal/shell. The binary (-config, -check, -verifier) and the goroutine shell: the "
          "client listener, one reader and one writer goroutine per connection, one bounded mailbox into the engine's "
          "goroutine, a bounded write queue per connection, a deadline on every socket operation, TLS on both legs "
          "with crypto/tls (it reads exactly the 8 bytes of a client's first packet, upgrades the socket when the "
          "engine says so and buffers nothing across the upgrade), TCP keepalive on the database sockets by config, "
          "each cancel request sent on a database connection of its own, a short write deadline before every "
          "close so no close can wait, the admin listener on its own port, the collector "
          "with its JSON, Prometheus and CSV adapters, the OTLP exporter when obs.otlp.endpoint is set "
          "(internal/shell/otlphttp: one goroutine that pushes), the process source (internal/shell/procsrc), and signal handling. The first SIGTERM or SIGINT drains: the "
          "shell tells the engine, publishes at once and closes the client listener only, so health stays 200 "
          "and reads degraded. It exits when the engine reports the drain ended, after the last replies are "
          "written, or at the drain bound on its own clock. A second signal stops at once. At the stop the "
          "final snapshot is flushed to CSV first, then pushed once, for at most 2 seconds. "
          "Makes no decisions: it posts events to the engine and performs the actions the engine returns.",
          tech="Go, goroutines, TCP, crypto/tls")
container("c-engine", "Engine",
          "internal/proxy. One single-threaded, sans-I/O state machine per instance: events in, actions out. Holds the "
          "client and database connection tables, the request pipeline with its stage seams and the drain sequence. The simulator and the "
          "shell drive this same code; its test package proxysim is the simulator's driver.", tech="Go, pure state machine")
container("c-pgwire", "Wire layer",
          "internal/pgwire. Everything that knows Postgres: framing, both session state machines, the query-cycle "
          "tracker, the SQL lexer, the statement classifier with its courtesy reject list, the safe-shape recogniser that "
          "decides sharing, the error contract, the wire snapshot. The only product package allowed to import "
          "pgproto3. Its test packages pgwiretest, wireworld and clsworld run this code in the simulator.",
          tech="Go, pure state machines, pgproto3")
container("c-work", "Work vocabulary",
          "internal/work. Small plain types the cores are written against: tenant, unit of work with its class, reject "
          "reason and sharing flags, share key and its scope, outcome, refusal. Carries no Postgres type and imports "
          "only the standard library. This is the extension seam for a second protocol.",
          tech="Go types")
container("c-adm", "Admission",
          "internal/admission. Rate gate, per-tenant queues with two selectable queue rules, adaptive LIFO, a load "
          "gauge, a fair dispatcher (a share of the limit per tenant by weight, a tenant below its share served "
          "first, round robin), adaptive concurrency limit.",
          tech="Go, pure core")
container("c-pool", "Pool",
          "internal/pool. Hard-capped database connections opened on demand, a creation limiter, leases with two "
          "release policies, a check before reuse, the one breaker, the dirty-connection table, cancels. A "
          "deterministic core with no Postgres types and no I/O: every call takes the time and returns actions "
          "(dial, check, cancel, roll back, reset, close, refuse the queued requests), and it owns every pool "
          "deadline. While the instance drains it closes idle connections and opens none once nothing waits. Its tests check it against a reference model and with the fuzz target FuzzPoolOps.",
          tech="Go, pure core")
container("c-coal", "Coalescer",
          "internal/coalesce. Identical statements share one database read: in auto mode those the wire layer marks "
          "shareable (they fit the safe shape and arrive outside a transaction), so never a write; in hinted mode "
          "those carrying the client's mark, whatever the statement. It never reads SQL. Strict joins by default: "
          "no request gets a read that was already running when it arrived; relaxed joins are selectable. A "
          "deterministic core with no Postgres types and no I/O: every call takes the time, and what the engine "
          "must do next comes back as notices. It holds no reply bytes; the engine does. Its tests check it "
          "against a reference model and with the fuzz target FuzzCoalesceOps.",
          tech="Go, pure core")
container("c-retry", "Retry policy",
          "internal/retry. A policy interface with two policies. Off is the default. PreForwardOnce grants a "
          "request at most one retry, only when nothing of it reached the database, outside a transaction, "
          "within an integer token budget: a tenth of a token per first attempt, one token per retry, a cap and "
          "a starting floor. A deterministic core with no Postgres types and no I/O: every call takes the time. "
          "Its tests check it against a reference model and with the fuzz target FuzzRetryOps. The test-only "
          "retry-everything policy is in its test package retrytest, which the binary does not link.",
          tech="Go, pure core")
container("c-obs", "Observability",
          "internal/obs and its sub-packages; test/analysis; scripts/csv-assert.sh; scripts/report.sh; "
          "scripts/admission-head-to-head.sh; scripts/obs-chain.sh. Snapshot conventions (the one raw "
          "export), integer histogram, metric registry, collector, the adapter interface and its adapters (Prometheus "
          "text, JSON, CSV flush, log line, OTLP push), fleet merge, health, the SQL assertions over flushed files, and "
          "the story report and the admission head-to-head table over the same files, and the chain check "
          "that holds Prometheus against those files.",
          tech="Go, standard library")
container("c-config", "Configuration",
          "internal/config. The config file (JSON), the client_tls and backend_tls blocks, the obs block (publish "
          "interval, detail, the CSV directory, and the OTLP endpoint with its push interval: plain http only, "
          "10 seconds unless set, never below the publish interval), the queue block (the "
          "rule and its times, the capacities, adaptive LIFO), the pool keys (connect cap, idle timeout, "
          "lifetime, jitter, the check, the cancel cap), the lease keys (reset: always or on-switch; reseed), the "
          "breaker keys, the backend keys (TCP keepalive, server keepalive, the path's idle limit), the fairness "
          "block (a default weight and a weight per tenant), the limit block (the adaptive limit's floor, "
          "latency threshold, maximum step and minimum interval), the rate_gate block (a rate per second for "
          "the fleet, a burst, a cap on tenant states), the retry block (the policy, the budget's cap and "
          "its floor), the coalesce block (mode, key scope, join mode, the caps on flights, waiters and reply "
          "bytes, the do-not-share time and size, hot keys), the static "
          "fleet block (the instance count N, at most 4,096, the connection budget, the creation rate and the "
          "database's connection limit), the division by N at load, rounded down, of the connection budget, the "
          "creation rate, the retry floor and the gate rate, load-time validation that fails closed "
          "and names the key, warnings, and the config fingerprint. Refused at load: a share below 1; a "
          "connection budget that with the reserve of 3 does not fit the database's limit; a queue, "
          "idle-in-transaction, client-write, clean-up or reset wait that does not end inside the drain bound "
          "(timeouts.statement plus one second). Warned: every remainder of a division, budget left unused, "
          "and cancel connections that do not fit beside the reserve. The fleet block is read once, at load; "
          "the engine and the shell never see it.", tech="Go")
container("c-sim", "Simulator harness",
          "internal/sim and its sub-packages simnet, simtls, fakepg, workload, world, simtest and simtoy; internal/testclient; "
          "internal/randdist; cmd/mgsim; scripts/tier-r.sh. A deterministic single-threaded world: virtual clock, "
          "simulated byte streams, a simulated TLS handshake, a fake Postgres, simulated clients, scenarios with a driver interface, faults, "
          "replay. Its fake Postgres is checked against a real Postgres 17. Test code; built before any proxy code.",
          tech="Go test harness", tags=("test",))
container("c-e2e", "End-to-end suite and load generator",
          "test/e2e; cmd/loadgen with internal/loadgen; test/bench with scripts/bench.sh. Each scenario is written once and runs on the simulator "
          "(tier S) and on the real binary against a real Postgres (tier R), with the CSV flush on and SQL assertions "
          "over the files. Holds the engine's operation fuzz target and the canaries. The load generator is open-loop "
          "at a constant rate: every request has an intended send time that depends only on the rate, the duration "
          "and the seed, and it never waits for a reply before the next send. Operations, keys and payloads are drawn "
          "from the printed seed. Five open-loop profiles: simple, errors, fan-in (reads over many connections), "
          "zipf (reads with Zipf keys) and noisy (a rate and a statement time per tenant). A sixth, storm, is "
          "closed-loop: every connection reconnects together once per cycle and sends one statement. Latency is "
          "measured from the intended send time. "
          "Late and could-not-send requests are counted, and a SHORTFALL line with exit status 3 says when the "
          "achieved rate is below the target. A calibration mode steps the rate up until a step is invalid or its "
          "p99 passes a bound, and writes the highest rate that held to a file. Its own snapshot, with counts and latency per tenant, goes through a "
          "collector and the CSV flush. The benchmark driver (test/bench/benchrun, run by make bench under a "
          "machine-wide lock) calibrates, then runs the arms of each benchmark interleaved, with an A/A copy of "
          "the baseline arm: a fresh gateway process and a re-seeded Postgres 17 per run, the host's CPU sampled "
          "beside it. A second test binary, gwarm, is the gateway's shell and engine with the admission queues "
          "and the adaptive limit removed, for the FIFO comparison arm. The driver also runs the soak (scripts/soak.sh). scripts/race-long.sh repeats the "
          "tests under the race detector.",
          tech="Go test code, Go CLI", tags=("test",))
container("c-mgctl", "Operator client (mgctl)",
          "cmd/mgctl and internal/mgctl. A read-only client for a running gateway. Subcommands: health, stats (with "
          "-watch), metrics, tenants (the tenant-labelled points of the stats — the admission queues' per-tenant rows, "
          "present when obs.detail is on — and the configured tenant users), config show (instance, build, fingerprint and the "
          "capacity gauges; with a file, its effective settings and whether its fingerprint matches), config check "
          "(a file checked offline with the gateway's own validation), verifier (a tenant's SCRAM verifier from a "
          "password, which it never prints), and query (one statement through the proxy as a tenant: the rows, or the "
          "SQLSTATE with its error-contract row). Every admin request is a GET, so it changes nothing in a running "
          "gateway. Standard-library flag; the logic in internal/mgctl imports neither flag nor net/http. "
          "MGCTL_TRANSCRIPT=<file> writes a step log with passwords hidden.", tech="Go CLI, standard library")
container("c-dev", "Dev stack and run targets",
          "deploy/dev and the Makefile targets run-up, load and run-down. make run-up builds the gateway, mgctl and "
          "the load generator, starts a Postgres 17 and a Prometheus with docker-compose (pinned images, every port "
          "on 127.0.0.1 only, tmpfs data, names prefixed mg-), starts the gateway on the host with a generated "
          "config, waits until Prometheus reports the gateway's /metrics target up, and prints the URLs of three "
          "ready-made graphs. make load puts open-loop load on it; make run-down stops the gateway and removes every "
          "container, network and volume, keeping the CSV runs for the report. deploy/obs-dev holds the production "
          "route: make obs-up starts an OpenTelemetry Collector and a Prometheus that scrapes it (images pinned by "
          "digest), and make obs-down removes them. make run-up OTLP=1 starts that pair instead of the dev "
          "stack's Prometheus, turns the gateway's push on and waits until Prometheus holds a pushed series.",
          tech="Bash, docker-compose, make")

# --------------------------------------------------------------------------- context relationships
rel("r-app-gw", "app", "gw", "Connects, logs in, sends statements and transactions", "Postgres wire protocol v3, simple query; TCP, TLS when the client asks for it")
rel("r-op-gw", "operator", "gw", "Configures the instance and the fleet block; reads health and stats; drains an instance with one signal and stops it with a second", "Config file, HTTP admin port, SIGTERM or SIGINT")
rel("r-gw-pg", "gw", "pg", "Lends pooled connections per transaction; at most the configured budget", "Postgres wire protocol v3; TCP, TLS by config")
rel("r-tel-gw", "telemetry", "gw", "Scrapes metrics and stats from every instance and merges them", "HTTP: Prometheus text, JSON")
rel("r-gw-tel", "gw", "telemetry", "Pushes metrics to a Collector that feeds Prometheus; flushes CSV files", "OTLP/HTTP JSON, files")
rel("r-dev-gw", "developer", "gw", "Runs simulator scenarios and the test, chaos and benchmark commands", "go test, make, cmd/mgsim")
rel("r-gw-lib", "gw", "pgproto3", "Encodes and decodes wire messages", "Go import, wire layer only")

# --------------------------------------------------------------------------- container view A (request path)
rel("c1", "app", "c-shell", "Connects, logs in, sends statements", "Postgres wire protocol; TCP, TLS when the client asks for it")
rel("c2", "operator", "c-shell", "Reads health, stats and metrics; sends SIGTERM or SIGINT: the first drains, a second stops at once", "HTTP admin port, signal")
rel("c3", "c-shell", "c-engine", "Posts events (bytes arrived, bytes written, connection opened or closed, TLS result, clock) and performs the returned actions", "Go, one bounded mailbox")
rel("c4", "c-engine", "c-pgwire", "Runs the session machines and trackers over the bytes; turns each Query into a work unit; builds the replies the proxy makes itself", "Go, in-process")
rel("c5", "c-engine", "c-adm", "Gate, enqueue, pick the next request, report completions", "Go, in-process")
rel("c6", "c-engine", "c-coal", "Asks at the coalesce stage: lead, follow, hold, pass or refuse; reports the send, the bytes it stores, the end and every leave; takes the notices and the next deadline", "Go, in-process")
rel("c7", "c-engine", "c-pool", "Lend and release connections; performs the pool's open, check, clean-up, reset and close decisions; breaker state", "Go, in-process")
rel("c9", "c-engine", "c-retry", "Reports each first attempt it forwards; asks whether a failed statement may be retried", "Go, in-process")
rel("c10", "c-shell", "pg", "Opens the pooled connections, with TCP keepalive, and moves their bytes; sends each cancel request on a connection of its own", "Postgres wire protocol; TCP, TLS by config")
rel("c11", "c-engine", "c-obs", "Keeps its counters as one plain snapshot (histograms, gauges, a conservation check); answers each publish event with a publish action", "Go, plain structs")
rel("c12", "c-shell", "c-obs", "Creates the collector and publishes once per interval; the admin listener serves exporters and health from the last published snapshot; its push goroutine drives the OTLP adapter", "Go, in-process")
rel("c13", "telemetry", "c-shell", "Scrapes Prometheus text and JSON stats", "HTTP admin port")
rel("c14", "c-obs", "telemetry", "Its adapters' output: OTLP metrics, which the shell's push goroutine sends to a Collector that feeds Prometheus, and flushed CSV files. No log line leaves the binary: the log-line adapter is attached only in tests", "OTLP/HTTP JSON, files")
rel("c15", "c-shell", "c-config", "Loads and validates the config and the fleet block at start", "Go, in-process")
rel("c16", "c-adm", "c-obs", "Keeps its counters as one plain snapshot (gauges with peaks, queue-wait histograms, a conservation check); the admission source mapping reads it", "Go, plain structs")
rel("c18", "c-retry", "c-obs", "Keeps its counters as one plain snapshot (a gauge with its peak, two conservation checks); the retry source mapping reads it", "Go, plain structs")
rel("c19", "c-coal", "c-obs", "Keeps its counters as one plain snapshot (gauges with peaks, a waiters-per-flight histogram, four conservation checks); the coalescer source mapping reads it", "Go, plain structs")
rel("c17", "c-pool", "c-obs", "Keeps its counters as one plain snapshot (gauges with peaks, two histograms, a conservation check); the pool source mapping reads it", "Go, plain structs")

# --------------------------------------------------------------------------- container view B (drivers and seams)
rel("s1", "c-engine", "c-sim", "The engine's test package proxysim runs the same engine on the simulator's event loop, over simulated byte streams", "Go, transport seam, test code")
rel("s2", "c-pgwire", "pgproto3", "The codec boundary: message structs encoded and decoded here and nowhere else in product code", "Go import")
rel("s3", "c-pgwire", "c-work", "Produces work units and outcomes", "Go types")
rel("s4", "c-adm", "c-work", "Written against these types only", "Go types")
rel("s5", "c-pool", "c-work", "Written against these types only: so far it uses the tenant id", "Go types")
rel("s6", "c-coal", "c-work", "Written against these types only: it reads a work unit's sharing flags, share key and tenant", "Go types")
rel("s8", "c-retry", "c-work", "Written against these types only: so far it uses the three-valued reached-the-database fact", "Go types")
rel("s9", "c-sim", "pgproto3", "The fake Postgres and the test client encode and decode real wire messages, in one file each", "Go import, test code")
rel("s10", "c-e2e", "c-sim", "Tier S: runs each scenario on the simulator", "Go test")
rel("s11", "c-e2e", "c-shell", "Tier R: runs the real binary and drives it with test clients; the fleet tests run three processes of it. The load generator logs in as its tenants and sends its load. The benchmark driver starts a new process of it for every run", "Process, Postgres wire protocol")
rel("s12", "c-e2e", "pg", "Tier R: starts a real Postgres 17 container and checks its state. The benchmark driver starts its own, re-seeds it before every run and samples its backends and statement counts", "Docker, Postgres wire protocol")
rel("s13", "developer", "c-sim", "Runs a scenario from a seed; replays a failure", "cmd/mgsim, go test")
rel("s14", "developer", "c-e2e", "make test, make chaos, make bench", "make")
rel("s16", "c-sim", "pg", "Tier R of the simulated world: the fidelity script and three direct baselines run against a real Postgres 17, to show the fake is faithful", "scripts/tier-r.sh, Docker, TCP")
rel("s15", "c-sim", "c-work", "Synthetic workloads drive the cores directly, with no Postgres code", "Go types, test code")
rel("s17", "c-e2e", "c-engine", "Tier S: puts the engine between simulated clients and the fake Postgres with proxysim; the three-instance scenarios run three engines on one simulator; the operation fuzz target and the canaries set the engine's test-only switches", "Go test")
rel("s18", "c-engine", "c-work", "Stage seams are written against these types; work units pass between stages", "Go types")
# The operator tools of chunk 6a (drawn on container view B).
rel("g1", "operator", "c-mgctl", "Asks a running gateway how it is; checks a config file; derives a verifier; runs one statement as a tenant", "Command line")
rel("g2", "c-mgctl", "c-shell", "Reads /healthz, /stats and /metrics (GET only); logs in as a tenant and runs one statement", "HTTP admin port; Postgres wire protocol, TCP, TLS on request")
rel("g3", "c-mgctl", "c-pgwire", "Names an error reply by its error-contract row; uses the SCRAM client and the verifier functions", "Go import")
rel("g4", "c-mgctl", "c-config", "config check and config show load a file with the gateway's own validation and fingerprint", "Go import")
rel("g5", "c-mgctl", "c-sim", "Its session frames and decodes messages with the test client (internal/testclient)", "Go import")
rel("g6", "c-e2e", "c-mgctl", "The load generator logs in with mgctl's session and TLS settings and tells a proxy-made reply by its lookup; the benchmark driver's own database connection uses the same session", "Go import")
rel("g7", "c-mgctl", "c-work", "Prints whether an error-contract row says the statement reached the database (the three-valued type)", "Go types")
rel("d1", "developer", "c-dev", "make run-up (OTLP=1 for the push route), make load, make run-down; make obs-up, make obs-down", "make")
rel("d2", "c-dev", "c-shell", "Builds the binary and starts it on the host with a generated config", "Process")
rel("d3", "c-dev", "pg", "Starts a Postgres 17 container with the gateway's role and the table the load uses", "docker-compose")
rel("d4", "c-dev", "c-e2e", "make load runs the load generator against the gateway", "Process")
rel("d5", "c-dev", "c-mgctl", "Derives the tenants' verifiers, checks the generated config and waits for health with it", "Process")
rel("d6", "c-dev", "prom", "Starts a Prometheus that scrapes the gateway's /metrics every second, or with OTLP=1 and in make obs-up one that scrapes the Collector; waits until the target is up", "docker-compose, HTTP")
rel("d7", "c-dev", "otelcol", "make obs-up and make run-up OTLP=1 start a Collector; with OTLP=1 the generated config points the gateway's push at it", "docker-compose")
rel("d8", "c-shell", "otelcol", "Pushes a snapshot every obs.otlp.interval when obs.otlp.endpoint is set", "OTLP/HTTP JSON")

# --------------------------------------------------------------------------- engine components
P = "c-engine"
comp(P, "e-transport", "Transport seam",
     "The engine's contract with its driver, as plain events and actions (no Go interface). Events in: accepted, "
     "bytes arrived, bytes written, write refused, closed, dial failed, TLS result, cancel done, timer, publish. "
     "Actions out: write, close, start TLS, pause and resume reading, open a database connection, send a cancel "
     "request on a connection of its own, wake at a time, publish. "
     "Knows no protocol; its read rule (exactly 8 bytes of a new client, one unprocessed read per connection) keeps "
     "bytes from crossing a TLS upgrade. Two implementations: TCP in the shell, simulated streams in proxysim.",
     tech="Go types: events and actions")
comp(P, "e-sessions", "Client session table",
     "One entry per client connection: its wire state machines, tenant, phase (startup, idle, queued, active, "
     "holding a connection, waiting on a shared read), transaction status, the single request it may have inside the proxy, a bounded input "
     "buffer and the count of reply bytes not yet written. Caps the clients connected and the clients in startup. "
     "Keeps the map from proxy-issued key data to its client, which a cancel request is looked up in, and the "
     "idle-in-transaction deadline of a client that holds a connection (with the pool core).")
comp(P, "e-backends", "Database connection table",
     "One entry per database connection: its wire state machine, the query-cycle tracker, its phase (dialing, "
     "startup, idle, lent, resetting, checking, cleaning) and who holds it. With the pool core, every open and "
     "close is the core's decision and the phase mirrors the core's state. With the fixed set (tests only since "
     "chunk 7) the table keeps the set full itself: opens the configured number at start, one dial at a time, and "
     "dials again after a loss, after a short delay when the connect failed.")
comp(P, "e-pipeline", "Request pipeline",
     "The fixed order every request takes: classify, reject list, draining, breaker, rate gate, coalesce, queue, "
     "lease, forward, release. Each stage is counted as passed or refused, and each refusal is answered with its "
     "error-contract row: while the instance drains, 53M05 for new work from a client that holds no "
     "connection, which is closed after the reply; while the breaker is open, 53M03 at once and no dial; from the rate gate, when a "
     "rate is configured, 53M02 for a tenant over its rate. A queued request has a wait "
     "deadline, the outer bound whatever the queue rule; a request the queue sheds is answered at once with "
     "53M01. At the coalesce stage (through the coalescer adapter) a shareable request leads a shared read, "
     "waits on one, passes on unshared, or is refused 53M04; only the request that owns a shared read goes on "
     "to the queue. A request waits in one of two places, its tenant's queue or a shared read: a checkout "
     "that cannot lend leaves it in the queue, and so does a "
     "request the fair dispatcher holds back; while one is held back the dispatch is tried once more at the "
     "end of every event. A request is queued, checked out and lent under the tenant it arrived with, which "
     "it keeps when a shared read passes to another client. Statements inside an open transaction skip from "
     "the reject list straight to forward on the connection the client already holds. A request the retry "
     "policy grants a retry re-enters at the queue stage: the stages before it are not run again, so it is "
     "not gated twice. Every forward, a retry's too, is reported to the adaptive limit. Once a drain has "
     "ended or a stop has begun, nothing is lent and nothing is forwarded.")
comp(P, "e-seams", "Stage seams and stand-ins",
     "The small interfaces the pipeline calls: classifier, breaker, rate gate, coalescer, queue, pool, release "
     "policy, retry policy. The queue seam has an extension for a queue that sheds: remove, expire or refuse at an "
     "instant, sweep, next deadline, take the shed requests, put back a popped one, close. The retry seam is "
     "handed each failure with its facts: reached, in a transaction, the attempt, breaker open, draining, the "
     "request's deadline. The coalescer seam has an extension for a flight table: a verdict per request, the "
     "send, the stored bytes, the end, a leave, sweep, next deadline, take the notices. Also the stand-ins: a "
     "rate gate that always allows, which an engine with no rate configured uses (the config file's "
     "default); no coalescing, which an engine "
     "whose config leaves coalescing off uses (the config file's default is auto); a retry policy that "
     "never retries, which no engine uses by default any more (the engine builds the retry core from its "
     "config, and that core's default is Off); and a breaker "
     "that is always closed, a fixed set of connections, reset after every lease and one bounded first-come "
     "queue, which an engine configured without the pool core or without a queue rule still uses (tests only: "
     "the config file always gives both). The engine's config can replace any of them.", tech="Go interfaces")
comp(P, "e-reset", "Lease end and reset",
     "A lease ends when a reply ends with status idle; while the status is in-transaction or failed the client "
     "keeps its connection. At release the policy answers reset, lend as is, or close (close when the status is not "
     "idle or bytes are left unread). The reset is DISCARD ALL sent as the proxy's own Query: the connection is "
     "lent again only after exactly that tag and status idle, with nothing after them, inside the reset deadline. "
     "Anything else closes it, counted by reason. Nothing of the reset's reply reaches a client. With the pool "
     "core the release is the core's: under on-switch a clean connection is tagged with its tenant and not reset "
     "until another tenant needs it; with lease.reseed on, a SELECT setseed follows DISCARD ALL and its reply is "
     "judged too; and a lease that does not end clean goes to the dirty-connection table instead of being closed.")
comp(P, "e-relay", "Reply relay",
     "Streams database messages to the client as they arrive, through a "
     "bounded buffer per client, with back pressure in both directions: reading the database connection is paused "
     "while the client is behind, reading the client while its request is in progress. ErrorResponse and "
     "ReadyForQuery are held whole, so a FATAL from the database becomes an error-contract reply. "
     "Never sends a short reply that looks complete. The reply of a shared read is not streamed: its bytes go "
     "to the coalescer adapter, which stores them up to the cap and writes them out when the reply ends; no "
     "slow client pauses the database read meanwhile. Past the cap the stored bytes are written to the owner "
     "and the rest is streamed to it as usual.")
comp(P, "e-fail", "Failure classifier",
     "For every failure records whether the request may have reached the database (no only when the driver reports "
     "that its first write was refused with zero bytes accepted) and picks the error-contract row: 08006 for a safe "
     "read or when nothing reached, 08007 otherwise, FATAL 08006 when a transaction lost its connection (between "
     "statements, or mid-statement unless the message could have ended the transaction: then 08007), and a "
     "close with no message once part of the reply was sent. Offers every lost statement, with the fact, to the "
     "retry seam before it is counted failed: when a retry is granted the request runs again and this failure "
     "sends the client nothing. The lost statement of a shared read is offered once, for the whole flight, "
     "and only while the coalescer still has the flight (not at or after its flight deadline); when no retry "
     "is granted every waiter gets the owner's row once. The fault × path table (matrix.go) lists every fault and place with its row, "
     "its deadline, the reached fact and whether the proxy retries it; docs/fault-matrix.md is generated from it.")
comp(P, "e-clock", "Deadline table",
     "Every wait the engine has, as deadlines on the clock passed in with each event: one heap, and the next "
     "wake-up time returned as an action. The admission queues' next deadline is one timer in it, the pool core's next deadline another, and the coalescer's a third. Timers due at or before an event's time fire before the event is "
     "processed, so whatever arrives at the instant of its deadline is late. While the instance drains, the "
     "drain bound is one more timer; a deadline due at the same instant fires before it, so that request is "
     "timed out, not cut.")
comp(P, "e-drain", "Drain controller",
     "internal/proxy/drain.go. Sequences the graceful drain. The draining event starts it, once: the draining "
     "stage refuses new work with 53M05, every request already inside the proxy is flagged as accepted, the "
     "pool core is told to drain, and one timer is armed at the drain bound, timeouts.statement plus one "
     "second. Accepted work finishes by its ordinary exits; the queue rule and every deadline stay in force, "
     "so it can still be shed or timed out. The drain ends when nothing is queued, in flight, waiting on a "
     "shared read, inside a transaction, pending a retry or lent, and with the pool core no database or "
     "cancel connection is open; the idle clients and those in startup are then closed. At the bound every "
     "client with work outstanding is closed and counted cut. From that end on nothing is lent, written to "
     "the database or dialed, and Drained() says so; the driver reads it after every step. Every flagged "
     "request ends in exactly one class: served, refused fast, timed out, cut or other. Transactions held "
     "open with no statement running are counted apart, and so is every client closed with work "
     "outstanding by any stop. The engine's invariants check the flags against the open gauge and refuse "
     "a connection lent to a request received after the drain began; its quiesce check refuses a request "
     "still flagged or a bound still armed.")
comp(P, "e-publish", "Snapshot publisher",
     "Snapshot(): the engine's counters as one plain struct — clients, requests by stage and outcome, replies by "
     "row, leases, resets, relay, connections, cancels, retries, requests waiting on shared reads and what the "
     "coalesce stage did, three histograms — with its conservation check (accepted = completed + failed + shed "
     "+ queued + in flight + waiting on a shared read), beside the wire, "
     "classifier, reply, pool, admission, retry and coalescer snapshots the engine holds. Since chunk 13 also the "
     "drain: whether it is on and complete, the requests since it began by class with those still open, "
     "the transactions it ended, the idle clients it closed, the clients cut at any stop, the clients by "
     "phase and the work in progress, with a second conservation check (requests since the drain began = "
     "the five classes + open; refused fast = the 53M05 replies). On a publish event the engine returns a publish action; its "
     "driver then has the collector read the snapshots, between events.")
comp(P, "e-proxysim", "Simulator driver",
     "internal/proxy/proxysim. The engine on the simulator: accepts and dials on simulated streams, keeps the same "
     "read rule as the shell, plays the simulated TLS handshake on both legs, reports writes and refused writes, "
     "sends a cancel request on a simulated connection of its own, "
     "and registers the engine's invariants, quiesce check and state with the simulator. Its World builds the "
     "simulator, the network, the fake Postgres and the engine for a scenario. A driver can be given a name, "
     "so several run on one simulator. It can be killed (listener closed, every socket reset, later events "
     "dropped), drained (listener closed, the draining event posted, a callback when the engine reports the "
     "drain ended) and stopped.", tags=("test",))
comp(P, "e-fleetsim", "Simulator fleet",
     "internal/proxy/proxysim (fleet.go). N simulator drivers, each with its own engine, config and address, "
     "on one simulator, one network and one fake Postgres: the three-instance world. Nothing connects the "
     "engines to each other. Registers the invariant proxysim.fleet, checked after every event: the engines' "
     "open and connecting database connections sum to at most the fleet budget, and the fake holds no more "
     "than the budget beside the engines' cancel connections. Kills an instance and restarts it as a new "
     "driver, refusing while the database still holds the dead one's connections. Records the fleet's peak. "
     "A relay can stand between the engines and the fake.", tags=("test",))
comp(P, "e-admq", "Admission queue adapter",
     "internal/proxy/admission.go. Puts the admission queues behind the queue seam and its shedding extension. "
     "After every queue operation the engine takes the sheds the core decided, answers each at once with 53M01 "
     "and an end marker, and arms its one admission timer at the core's next deadline. With it no connection is "
     "lent directly: every request is pushed and popped, so the rule sees zero-wait requests too. At a stop it "
     "sweeps first and answers what was due, then removes the rest as client-gone. When the breaker opens it "
     "sweeps, then refuses every queued request in arrival order: each is a shed with reason breaker, answered "
     "53M03. The engine's invariants require the core's shed count to equal the sheds answered. It installs the "
     "fair dispatcher on the queues it builds (fairness.go), with the limit starting at the pool size (the "
     "adaptive limit then moves it: the limit and gate adapter), and the engine "
     "reports to it every lease start (at the lend) and every lease end (a release on either pool, the "
     "dirty-connection table, a lost lease), so a transaction held open stays in flight until its lease ends. "
     "A lease starts and ends on the tenant its request was queued under, also when a shared read has passed "
     "to a client of another tenant. The invariants require the dispatcher's leases in flight, in total and per tenant, to equal the "
     "connections the engine has lent.")
comp(P, "e-corepool", "Pool core adapter",
     "internal/proxy/corepool.go. Puts the pool core behind the pool, breaker and release-policy seams and "
     "performs the actions the core returns: dial, the empty-query check, a cancel request, ROLLBACK, the reset "
     "with its re-seed, close, and refusing the queued requests with 53M03. It reports back every result, loss "
     "and lease end, drains a cancelled statement's reply, tells the core how many waiting requests the fair "
     "dispatcher would release now (a request held back opens no connection), and arms one "
     "timer at the core's next deadline. A client's cancel request goes to the connection that client holds; "
     "for a request still queued, or waiting on a shared read, the client gets 57014 at once. A breaker "
     "refusal of a queued request that owns a shared read answers every waiter on it 53M03. A client idle inside a transaction past its "
     "deadline gets FATAL 25P03 and its connection is rolled back, reset and reused. The engine's invariants "
     "require every connection's phase to agree with the core after every event. While the instance drains "
     "it also tells the core the queue length, so idle connections close once nothing waits; once a drain "
     "has ended or a stop has begun it performs only the core's closes.")
comp(P, "e-retry", "Retry adapter",
     "internal/proxy/retry.go. Puts the retry policy behind the retry seam. Reports each first attempt to it "
     "at the forward. When a statement is lost it offers the failure with its facts: whether anything "
     "reached the database, whether the request is inside a transaction, the attempt, whether the breaker is "
     "not closed (read without side effect; half-open counts as open), draining, and the request's deadline "
     "(its arrival plus timeouts.statement). A granted retry re-enters at the queue stage in the same step and "
     "waits in its tenant's admission queue like any request, with a new turn from the fair dispatcher. It "
     "holds one place in that queue and no connection: the failed one was already closed or sent to the "
     "dirty-connection table. Its queue wait and its statement deadline end at the request's deadline at the "
     "latest. Before every lend the breaker is read again, and a waiting retry behind a breaker that is not "
     "closed is answered 53M03; its token is not returned. The client gets one reply: the retry's outcome, or "
     "the failure's own row when the policy declines. The retry of a shared read is the flight's: its "
     "waiters stay on it and get the retry's outcome once, and its deadline counts from the arrival of the "
     "request that started the flight. Every retried request ends counted once (completed, "
     "failed, shed, gone, breaker). The engine's invariants require its counts to equal the policy's, and "
     "its quiesce check refuses a retry still pending.")
comp(P, "e-coal", "Coalescer adapter",
     "internal/proxy/coalesce.go. Puts the flight table behind the coalescer seam and its flight-table "
     "extension. At the coalesce stage it asks the core and acts on the verdict: lead (the request owns a new "
     "flight and goes on to its tenant's queue), follow or hold (the client waits on the flight, with no queue "
     "place and no connection; a held flight goes to the queue when the running read of its key ends), pass "
     "(on unshared) or refuse (53M04 at the waiter cap, before acceptance). It stores the owner's reply and "
     "reports the bytes to the core. When the reply ends, the owner gets the stored bytes and the database's "
     "end marker, and every follower the same bytes and an end marker of its own. Past the reply cap, or when "
     "the reply leaves a transaction open, the followers get 53M04 and the owner alone gets the reply. A "
     "flight that fails, is shed or is refused by the breaker answers every waiter once with the same row. A "
     "waiter's own cancel is answered 57014 and touches nobody else. When the owner leaves and others wait, "
     "its queue place or its lease passes to a waiter; when the last waiter leaves a running read, the cancel "
     "goes to the database as without coalescing. It arms one timer at the core's next deadline: at a flight "
     "deadline a queued owner is shed through the admission queue (53M01 to every waiter) and a running one "
     "takes the statement-deadline path (its row to every waiter). A held flight promoted while the breaker "
     "is not closed is refused 53M03 with all its waiters, never queued; none is promoted during a stop or "
     "once a drain has ended. The "
     "engine's invariants require every client on a flight to agree with the core and the timer to be armed "
     "at the core's next deadline; its quiesce check requires an empty table and no timer.")
comp(P, "e-limit", "Limit and gate adapter",
     "internal/proxy/limit.go. Puts the rate gate behind the rate gate seam when a rate is configured, and "
     "attaches the adaptive limit to the fair dispatcher (the config file always does; a static limit is a "
     "test arm). It reports every forwarded statement to the limit, then exactly one outcome for it: at the "
     "end of the reply its round trip, from the send to ReadyForQuery less the time the database read was "
     "paused for a slow client; a statement timeout; a lost connection; or not a signal (an error reply over "
     "the threshold, a client gone, a stop). Dial failures and failed checks are not reported. A shared read "
     "is one statement and one sample whatever its waiters. A write the database refused with zero bytes is "
     "a lost connection even when it is retried, and the retry is a second statement. The limit changes "
     "inside the report, so a raise lends a held-back request at that same event; a request the limit holds "
     "back asks the pool for no connection. A statement on a connection its client already holds is not "
     "gated. The engine's invariants require the limit inside its bounds and equal to the one the dispatcher "
     "enforces, the statements without an outcome to equal those in flight, and the gate's allows and "
     "refusals to equal the stage's counts and the 53M02 replies. A stop empties the gate.")
rel("e1", "n-shell", "e-transport", "Implements it with TCP sockets; posts events through one bounded mailbox", "Go", "implementation")
rel("e2", "e-proxysim", "e-transport", "Implements it with simulated byte streams on the simulator's event loop", "Go", "implementation")
rel("e22", "e-proxysim", "n-sim", "Runs on the simulator's loop, byte streams and simulated TLS handshake; starts the fake Postgres", "Go, test code")
rel("e3", "e-transport", "e-sessions", "Client bytes and connection events", "Go")
rel("e4", "e-transport", "e-backends", "Database bytes and connection events", "Go")
rel("e5", "e-sessions", "n-pgwire", "Client session machine; client query-phase tracker; the discard-until-Sync rule", "Go")
rel("e6", "e-backends", "n-pgwire", "Database session machine; query-cycle tracker", "Go")
rel("e7", "e-sessions", "e-pipeline", "One work unit at a time per client", "Go")
rel("e27", "e-pipeline", "n-pgwire", "Statement classifier: Query text in, work unit out", "Go")
rel("e23", "e-pipeline", "e-seams", "Calls each stage through its interface", "Go")
rel("e8", "e-pipeline", "n-adm", "Through the admission queue adapter and the limit and gate adapter: gate, queue, dispatch, limit", "Go")
rel("e59", "e-limit", "e-seams", "Implements the rate gate seam", "Go", "implementation")
rel("e60", "e-limit", "n-adm", "Asks the gate; attaches the limit; reports each statement sent and its outcome: round trip, timeout, connection lost, not a signal", "Go")
rel("e61", "e-pipeline", "e-limit", "The rate gate stage; each statement at the forward", "Go")
rel("e62", "e-relay", "e-limit", "Each pause and resume of the database read; an error reply seen", "Go")
rel("e63", "e-reset", "e-limit", "The reply ended: the statement's round trip", "Go")
rel("e64", "e-fail", "e-limit", "A statement lost with its lease, before the retry is offered: a timeout or a lost connection", "Go")
rel("e65", "e-corepool", "e-limit", "A statement deadline on the pool core's path: a timeout", "Go")
rel("e66", "e-sessions", "e-limit", "A client gone mid-statement: not a signal", "Go")
rel("e31", "e-admq", "e-seams", "Implements the queue seam and its shedding extension", "Go", "implementation")
rel("e30", "e-admq", "n-adm", "Push, pop, remove, expire, sweep; takes the sheds and the next deadline; installs the fair dispatcher; lease starts and ends; the demand it would release", "Go")
rel("e32", "e-admq", "e-fail", "Each shed request, answered at once with 53M01", "Go")
rel("e33", "e-clock", "e-admq", "The admission deadline was reached: sweep", "Go")
rel("e9", "e-pipeline", "n-coal", "Through the coalescer adapter: a verdict for each request at the coalesce stage; the send of a flight's statement", "Go")
rel("e49", "e-coal", "e-seams", "Implements the coalescer seam and its flight-table extension", "Go", "implementation")
rel("e50", "e-coal", "n-coal", "Join, started, stored, finish, leave, sweep; takes the notices and the next deadline", "Go")
rel("e51", "e-clock", "e-coal", "The coalescer's deadline was reached: sweep", "Go")
rel("e52", "e-relay", "e-coal", "The reply bytes of a flight's owner, to store; the end of that reply", "Go")
rel("e53", "e-coal", "e-sessions", "Writes the stored reply and an end marker to each waiter; moves a flight's request to a waiter when its owner leaves", "Go")
rel("e54", "e-coal", "e-fail", "Each waiter's shared error row; 53M04 at a cap; 57014 for a waiter's own cancel; 53M03 for a flight promoted behind an open breaker", "Go")
rel("e55", "e-coal", "e-admq", "At a flight deadline, sheds the queued owner through the queue", "Go")
rel("e56", "e-fail", "e-coal", "A flight's lost statement: kept for its one retry, or its row shared with every waiter", "Go")
rel("e57", "e-corepool", "e-coal", "A waiter's cancel request; a breaker refusal of a queued owner, shared with its waiters", "Go")
rel("e58", "e-coal", "e-pipeline", "Sends a flight's owner, and a promoted held flight, on to the queue stage", "Go")
rel("e10", "e-pipeline", "n-pool", "Through the pool core adapter: the breaker at the gate, a lend at dispatch, the release at the lease end", "Go")
rel("e34", "e-corepool", "e-seams", "Implements the pool, breaker and release-policy seams", "Go", "implementation")
rel("e35", "e-corepool", "n-pool", "Checkout, release, results, losses, cancels, demand, tick; takes the actions and the next deadline", "Go")
rel("e36", "e-corepool", "e-backends", "Opens, checks, cleans up, resets and closes connections as the core says; keeps each phase equal to the core's state", "Go")
rel("e37", "e-clock", "e-corepool", "The pool deadline was reached: tick", "Go")
rel("e38", "e-corepool", "e-fail", "Each queued request the breaker refuses, answered 53M03; 57014 for a cancelled queued request; 25P03 for a client idle in a transaction", "Go")
rel("e39", "e-corepool", "e-admq", "When the breaker opens: sweep, then refuse every queued request. Reports the lease ends of the core's paths; asks how many waiting requests the dispatcher would release", "Go")
rel("e41", "e-pipeline", "e-admq", "Reports each lease start at the lend; while a request is held back, dispatches again at the end of every event", "Go")
rel("e42", "e-reset", "e-admq", "Reports the lease end at a release", "Go")
rel("e40", "e-sessions", "e-corepool", "A client's cancel request, found by its key; a client idle inside a transaction past its deadline", "Go")
rel("e12", "e-pipeline", "n-retry", "Through the retry adapter: each first attempt at the forward, each lost statement", "Go")
rel("e43", "e-retry", "e-seams", "Implements the retry seam", "Go", "implementation")
rel("e44", "e-retry", "n-retry", "Attempt, Decide, Snapshot", "Go")
rel("e45", "e-fail", "e-retry", "Each lost statement, before it is counted failed; a granted one is run again instead of answered", "Go")
rel("e46", "e-retry", "e-pipeline", "Re-enters a granted retry at the queue stage; ends its queue wait and statement deadline at the request's deadline; counts first attempts at the forward", "Go")
rel("e47", "e-retry", "e-corepool", "Reads the breaker's state without side effect, at the offer and before every lend", "Go")
rel("e48", "e-retry", "e-admq", "Takes a waiting retry out of its tenant queue when the breaker is not closed; it is answered 53M03", "Go")
rel("e13", "e-pipeline", "e-backends", "Forwards the statement on the lent connection", "Go")
rel("e14", "e-backends", "e-relay", "Reply messages and the end-of-reply status byte", "Go")
rel("e15", "e-relay", "e-sessions", "Reply bytes for each recipient", "Go")
rel("e24", "e-relay", "e-reset", "The reply ended, with its status byte", "Go")
rel("e25", "e-reset", "e-backends", "Writes the reset on the connection; makes it idle or closes it", "Go")
rel("e26", "e-reset", "e-seams", "Asks the release policy; returns the connection to the pool seam (with the pool core: hands the lease end to the adapter)", "Go")
rel("e29", "e-reset", "n-pgwire", "Encodes the reset's Query; frames its reply", "Go")
rel("e16", "e-pipeline", "e-fail", "Every refusal and failure", "Go")
rel("e17", "e-fail", "n-pgwire", "Builds the error reply for its contract row", "Go")
rel("e28", "e-fail", "e-seams", "Hands each lost statement, with its reached fact, to the retry seam", "Go")
rel("e18", "e-clock", "e-pipeline", "A deadline was reached", "Go")
rel("e19", "e-drain", "e-pipeline", "Sets the draining input of the draining stage; once the drain has ended, stops every lend and forward", "Go")
rel("e67", "e-transport", "e-drain", "The draining event: from the shell at the first signal, from the simulator driver in a scenario", "Go")
rel("e68", "e-drain", "e-sessions", "Flags the requests already accepted; closes the idle clients when the drain ends, and the clients with work at the bound", "Go")
rel("e69", "e-drain", "e-corepool", "Tells the pool core to drain; closes the connections left when the drain ends", "Go")
rel("e70", "e-clock", "e-drain", "The drain bound was reached", "Go")
rel("e71", "e-drain", "e-publish", "The drain's state, its class counters and the cut counts", "Go")
rel("e72", "e-fleetsim", "e-proxysim", "Builds one named driver per engine; kills one and starts its replacement", "Go, test code")
rel("e73", "e-fleetsim", "n-sim", "One simulator, one network and one fake Postgres for all the engines; registers the fleet invariant", "Go, test code")
rel("e20", "e-publish", "n-obs", "Uses the histogram, the gauge and the conservation check; the engine source mapping reads its snapshot", "Go, plain structs")
rel("e21", "e-pipeline", "n-work", "Passes work units and outcomes between stages", "Go types")

# --------------------------------------------------------------------------- wire layer components
P = "c-pgwire"
comp(P, "w-framer", "Framer",
     "Ours. Cuts a byte stream into messages (type byte, 4-byte length, body) whatever the fragmentation, down to "
     "one byte at a time; also the untyped packets before startup. Enforces a maximum message size and refuses an "
     "oversized message from its header alone. Can skip the bodies of chosen message types instead of buffering them.")
comp(P, "w-msgs", "Message coding",
     "Ours, written by hand, no pgproto3. Appends each message the session machines write (TLS and startup "
     "packets, authentication, parameter status, key data, ready, query, terminate, cancel) and parses the startup "
     "packet and its parameters.")
comp(P, "w-codec", "Codec boundary",
     "The only product code that may touch pgproto3: message structs encoded and decoded in one place. "
     "pgproto3's own blocking reader is not used. Nothing passes through it so far: the session machines, the "
     "trackers and the reply builders all use the hand-written message coding.", tech="Go, pgproto3")
comp(P, "w-client", "Client session machine",
     "Client-facing, startup only: events in, actions out. Runs the exchange before startup: answers a TLS request S "
     "or N by client_tls.mode and asks its driver to start TLS (at most one upgrade; a byte before the handshake "
     "result is a violation), answers a GSS encryption request N. Reads the startup message, refuses plaintext when "
     "TLS is required, negotiates protocol 3.x down to 3.0, finds the tenant by user, runs SCRAM-SHA-256 (server "
     "side; trust only as a named test setting; an unknown user gets the wrong-password reply), sends the parameter "
     "set and proxy-issued key data, recognises cancel requests. Every failed startup ends under one reason. "
     "Consumes no byte after ready.")
comp(P, "w-backend", "Database session machine",
     "Database-facing, startup only: events in, actions out. Sends a TLS request first when backend_tls.mode asks "
     "for one (an N answer is a connect failure; a byte after S before the handshake result is a violation), then "
     "startup, SCRAM-SHA-256 (client side, never -PLUS), collects server parameters and key data, reaches ready. "
     "Every failed startup ends in one class (TLS refused or failed, authentication, too many connections, server "
     "FATAL, violation, deadline, connection lost).")
comp(P, "w-cycle", "Query-cycle tracker",
     "Follows a reply to its ReadyForQuery, reports the transaction status byte (idle, in transaction, failed), "
     "flags an unsolicited ParameterStatus (the connection is now dirty) and any protocol surprise, including a "
     "stream that ends without its marker. Never buffers row data. Unknown but well-framed message types are "
     "reported and passed through.")
comp(P, "w-front", "Client query-phase tracker",
     "Reads the client's bytes after login. Reports each Query (body copied, bounded), Terminate, and every "
     "extended-protocol message as one to refuse; any other message type is a violation.")
comp(P, "w-scram", "SCRAM-SHA-256 functions",
     "Pure functions on the standard library: verifier, key derivation, nonce, the GS2 header rule, and the server "
     "and client sides of the exchange with bounded messages. Shared with the simulator's fake Postgres and "
     "simulated clients.",
     tech="Go, crypto/pbkdf2, hmac, sha256")
comp(P, "w-fatal", "Startup FATAL replies",
     "The replies the session machines make themselves during startup: an ErrorResponse with severity, SQLSTATE and "
     "message, the old-format error for a protocol 2 client, and NegotiateProtocolVersion. Also parses the severity "
     "and SQLSTATE of an ErrorResponse from the database. The client session machine names a row of the error "
     "table for every FATAL it writes and takes the code from that row; the encoders stay here.")
comp(P, "w-snapshot", "Wire snapshot",
     "The wire layer's counters as one plain struct, per side: startups begun, completed, in progress and failed by "
     "reason; pre-startup requests by kind and answer; TLS handshakes by version and failure; plaintext refused; "
     "authentication failures by cause; messages and bytes each way; violations; oversized messages; what the "
     "trackers saw. Its check: begun = completed + failed + in startup, on each side.")
comp(P, "w-lexer", "SQL lexer",
     "Tokens only: words, quoted and Unicode identifiers, strings (escape, Unicode and bit strings, and a string "
     "continued across a newline, joined as Postgres does), dollar quotes, numbers, parameters, operators, "
     "punctuation, comments; anything else is a bad token. Not a parser. Linear time.")
comp(P, "w-rejects", "Reject list",
     "The courtesy list as one table: 16 reasons, each with the feature, why it cannot work under transaction "
     "pooling and an example, plus the transaction-scoped forms that are allowed. docs/reject-list.md is generated "
     "from it. Not a safety mechanism: no guarantee rests on it.")
comp(P, "w-classifier", "Statement classifier",
     "Turns one Query message into a work unit. Lexes it, splits it on semicolons and rejects the whole message "
     "when any statement uses a reject-list feature (first reason wins); otherwise the unit starts a lease, or "
     "continues one inside a transaction. Never refuses a message for being untokenisable: it is marked opaque and "
     "forwarded. Sets safe-read from the safe-shape recogniser, shareable (safe-read, outside a transaction, not "
     "rejected), hinted (the text begins with /* mg:share */) and the share key (exact text, tenant by "
     "config). Counts by class and reason in its own snapshot, with a conservation check.")
comp(P, "w-share", "Safe-shape recogniser",
     "Decides what may be shared, from the raw bytes alone: it uses neither the lexer nor the classifier and "
     "imports nothing. A text fits when it is at most 4,096 bytes of a small alphabet, starts with SELECT, has no "
     "word on the stop list, no time word in a string, and calls only functions on the allow-list. Allocates "
     "nothing. docs/safe-shape.md is generated from its tables. Stated limit, also in that document: it cannot "
     "see a view, an operator, a function that shadows an allow-listed name or a row-level security policy "
     "that hides a side effect.")
comp(P, "w-errors", "Error contract and reply builders",
     "One table of 24 rows: each refusal and failure, its reply form, its SQLSTATE, whether anything reached the "
     "database, whether a write may have applied, whether the proxy itself may retry it (one row may: "
     "lost-after-read, and only for a failure where nothing reached the database), and what happens to the "
     "client connection. The reply builder "
     "appends the ErrorResponse and the correct end marker for a row and counts replies by row. The "
     "discard-until-Sync rule refuses extended-protocol messages. docs/error-contract.md is generated from the "
     "table. The engine sends the rows of the walking skeleton, the admission shed row and the pool's rows "
     "(breaker open, cancelled while queued, idle in a transaction), the coalescer's cap row and the rate "
     "gate's row, and the client session machine the startup rows.")
comp(P, "w-harness", "Startup-only test proxy and startup fidelity runner",
     "internal/pgwire/pgwiretest. A proxy for tests on simulated streams: the two session machines back to back, "
     "one database connection per client, no pool; after login it relays queries and replies through both trackers. "
     "A database startup failure reaches the client as FATAL 08006. Also the startup fidelity runner: one script "
     "(TLS answers, SCRAM, protocol versions) played against the fake Postgres and compared with Postgres 17's "
     "transcript, recorded for CI or live in tier R.", tags=("test",))
comp(P, "w-world", "Wire scenarios",
     "internal/pgwire/pgwiretest/wireworld. 19 named scenarios with their exact checks: the test proxy between "
     "simulated clients and the fake Postgres, plaintext and TLS, one-byte delivery, and one startup fault each on "
     "the client side (TLS stall, bad hello, smuggled bytes, second TLS request, plaintext refused, wrong password, "
     "unknown user) or the database side (silence, connect stall, garbage, reset, connection limit, TLS refused, bad "
     "certificate, handshake stall). Each failure must be counted under its one reason within its deadline.",
     tags=("test",))
comp(P, "w-clsworld", "Classifier scenarios",
     "internal/pgwire/pgwiretest/clsworld. Two named scenarios and a small test gateway on simulated streams: it "
     "relays startup to the fake Postgres (trust login, no session machines), classifies each Query, answers a "
     "rejected one and every extended-protocol message itself, and forwards the rest. Simulated clients send every "
     "reject-list feature, plain and in padded spellings. Checks: each gets 0A000, no rejected statement reaches the fake, "
     "and the session's search_path is unchanged.", tags=("test",))
rel("w1", "n-engine", "w-client", "Client bytes and events in; actions out, until the client is ready", "Go")
rel("w2", "n-engine", "w-backend", "Database bytes and events in; actions out, until the connection is ready", "Go")
rel("w3", "n-engine", "w-cycle", "Reply bytes in; status and message boundaries out", "Go")
rel("w4", "n-engine", "w-classifier", "Statement text in; work unit out", "Go")
rel("w5", "n-engine", "w-errors", "Contract row in; reply bytes out", "Go")
rel("w17", "n-engine", "w-front", "Client bytes after login in; queries and terminate out", "Go")
rel("w53", "n-engine", "w-framer", "Frames the replies of the statements it sends itself: the reset, the re-seed, the check, the rollback", "Go")
rel("w54", "n-engine", "w-snapshot", "Keeps one set of wire counters for all its sessions and trackers", "Go")
rel("w55", "n-engine", "w-msgs", "Encodes each Query it forwards, its own statements (reset, re-seed, check, rollback) and the cancel request", "Go")
rel("w9", "w-errors", "w-msgs", "Encodes ErrorResponse and ReadyForQuery by hand", "Go")
rel("w10", "w-codec", "w-framer", "Framed message bodies (no caller yet)", "Go")
rel("w11", "w-codec", "pgproto3", "Message structs: Encode, Decode", "Go import")
rel("w18", "w-client", "w-framer", "Cuts the client's startup packets and messages", "Go")
rel("w19", "w-backend", "w-framer", "Cuts the server's startup messages", "Go")
rel("w20", "w-cycle", "w-framer", "Message boundaries; row bodies skipped, not buffered", "Go")
rel("w21", "w-front", "w-framer", "Message boundaries; extended-protocol bodies skipped", "Go")
rel("w22", "w-client", "w-msgs", "Parses the startup packet; encodes its replies", "Go")
rel("w23", "w-backend", "w-msgs", "Encodes the TLS request, the startup message and the SASL responses", "Go")
rel("w24", "w-client", "w-fatal", "Builds each refusal it sends", "Go")
rel("w25", "w-backend", "w-fatal", "Reads the SQLSTATE of a server error during startup", "Go")
rel("w26", "w-cycle", "w-fatal", "Reads the severity and SQLSTATE of an ErrorResponse", "Go")
rel("w12", "w-client", "w-scram", "Server side of the exchange", "Go")
rel("w13", "w-backend", "w-scram", "Client side of the exchange", "Go")
rel("w27", "w-client", "w-snapshot", "Counts client startups, requests, handshakes and failures", "Go")
rel("w28", "w-backend", "w-snapshot", "Counts database startups, TLS answers and failures by class", "Go")
rel("w29", "w-cycle", "w-snapshot", "Counts replies, ready by status, errors and unsolicited messages", "Go")
rel("w30", "w-front", "w-snapshot", "Counts queries seen, terminates and extended messages refused", "Go")
rel("w14", "w-classifier", "w-lexer", "Tokens of the message; whether any was bad", "Go")
rel("w40", "w-classifier", "w-rejects", "The reason of each refusal; the lists of session lock functions and lexing settings", "Go")
rel("w41", "w-classifier", "w-share", "Raw text in; fits the safe shape or not", "Go")
rel("w15", "w-classifier", "n-work", "Produces work units with their reject reason and share key", "Go types")
rel("w42", "w-rejects", "n-work", "Names each rule by its reject reason", "Go types")
rel("w43", "w-errors", "n-work", "Maps a refusal to its row; records reached and write-applied as three-valued facts", "Go types")
rel("w44", "w-clsworld", "w-classifier", "Classifies every Query the clients send", "Go, test code")
rel("w45", "w-clsworld", "w-errors", "Builds each refusal; runs the discard-until-Sync rule on every client message", "Go, test code")
rel("w52", "w-clsworld", "w-rejects", "Takes every rule's example as a statement to send, plain and padded", "Go, test code")
rel("w46", "w-clsworld", "w-front", "Reads the clients' messages through it", "Go, test code")
rel("w47", "w-clsworld", "w-framer", "Cuts the startup packet and the database's replies, to follow ReadyForQuery", "Go, test code")
rel("w48", "w-clsworld", "w-msgs", "Encodes the queries it forwards", "Go, test code")
rel("w49", "w-clsworld", "w-snapshot", "Keeps wire counters; statements sent is its count of queries seen", "Go, test code")
rel("w50", "w-clsworld", "n-sim", "Starts the fake Postgres and the simulated clients on simulated streams", "Go, test code")
rel("w51", "w-share", "pg", "Tier R test: every corpus text that fits runs on a real Postgres 17 inside a read-only transaction, changes nothing and returns the same rows twice", "go test, scripts/tier-r.sh, Docker")
rel("w16", "w-cycle", "n-work", "Produces outcomes", "Go types")
rel("w31", "w-harness", "w-client", "Drives one per client connection, with the simulated handshake and a startup deadline", "Go, test code")
rel("w32", "w-harness", "w-backend", "Drives one per database connection, opened after the client is authenticated", "Go, test code")
rel("w37", "w-harness", "w-cycle", "Relays each reply through it", "Go, test code")
rel("w38", "w-harness", "w-front", "Relays each client message through it", "Go, test code")
rel("w39", "w-harness", "w-snapshot", "Registers its conservation check as a simulator invariant", "Go, test code")
rel("w33", "w-harness", "n-sim", "Listens and dials on simulated streams; plays the simulated TLS handshake; the fidelity runner dials the fake Postgres", "Go, test code")
rel("w34", "w-world", "w-harness", "Builds one test proxy per scenario and reads its wire snapshot", "Go, test code")
rel("w35", "w-world", "n-sim", "Starts the fake Postgres and the simulated clients; injects the scenario's fault", "Go, test code")
rel("w36", "w-harness", "pg", "Tier R: plays the startup fidelity script against two Postgres 17 servers, ssl off and ssl on with SCRAM; on request rewrites the recording CI replays", "scripts/tier-r.sh, Docker, go test")

# --------------------------------------------------------------------------- admission components
P = "c-adm"
comp(P, "a-gate", "Rate gate (GCRA)",
     "Optional outer gate, off unless a rate is configured. One rate and one burst for every tenant, kept "
     "as one theoretical arrival time per tenant, in integer nanoseconds. It refuses before the coalesce "
     "stage and before anything is queued; the engine answers 53M02. State is bounded: only a tenant with "
     "debt has a state, paid-off states are evicted at later arrivals (at most 4 per arrival), and at the "
     "cap a new tenant is refused while every state carries debt. A tenant's counters are kept apart, for "
     "at most 4,096 tenants; later ones are counted as other. It keeps no timer. The config divides the "
     "rate by the instance count; the burst is not divided. Its tests check it against a reference model "
     "and with the fuzz target FuzzRateGateOps.")
comp(P, "a-tenants", "Tenant table",
     "State for tenants that are active now: the queue with its round-robin turn. Created on "
     "first use, removed when quiet, so memory follows active tenants. A tenant's counters are kept apart and "
     "outlive its entry, up to a cap. The in-flight count is not here: the dispatcher keeps it, for tenants with "
     "a lease only. Nor is gate state: the rate gate keeps its own, for tenants with debt only.")
comp(P, "a-queues", "Per-tenant queues",
     "A fixed-capacity ring per tenant, under one total capacity. Age is measured on the oldest item; expired "
     "items are swept from the head, at every operation and at the core's own next deadline, and answered at once. "
     "A full ring sheds its head, not the arrival; a full total sheds the oldest request of all. Serves "
     "newest-first while the rule reports overload (adaptive LIFO), and oldest-first again once the rule has "
     "reported no overload for a hold time. Keeps folly's minimum-delay figure as a load gauge, 0 to 100. A "
     "queued request the caller refuses (the breaker opened) is counted as a shed with reason breaker and does "
     "not mark the queue as shedding.")
comp(P, "a-rule", "QueueRule",
     "The interface both shedding rules implement; chosen by config (queue.rule: timeout or control-law), per "
     "instance.", tech="Go interface")
comp(P, "a-rule-timeout", "Timeout rule",
     "Mode 1, from \"Fail at Scale\": one last-empty timestamp per queue; allowed wait is the short target while a "
     "standing queue exists, otherwise the interval. It is evaluated at the instant, on the oldest item, so the "
     "first burst after idle gets the interval.")
comp(P, "a-rule-law", "Control-law rule",
     "Mode 2, from the CoDel paper and RFC 8289: sojourn above target for an interval starts dropping; next drop after "
     "interval / sqrt(count), in integer arithmetic (an exact floor). Its checks run at every queue operation and "
     "at the core's next deadline, not only at a pop; a drop sheds the oldest request.")
comp(P, "a-arms", "Comparison arms",
     "Plain FIFO and folly's minimum-delay detector, for the head-to-head table. Only tests and the simulator "
     "can select them: the config file's parser accepts neither.", tags=("test",))
comp(P, "a-dispatch", "Dispatcher",
     "The interface the queues ask at each pop, and the fair dispatcher the engine installs behind it. It "
     "enforces one limit on leases in flight, fixed or moved by the adaptive limit, and lends nothing at the limit. Each active "
     "tenant (a request waiting or a lease in flight) has a share: the limit times its weight over the active "
     "tenants' weights, rounded down, at least 1. A waiting tenant below its share is chosen before any tenant "
     "at or above it; within each group the choice is round robin. The last free lease is held back only "
     "while an active tenant with nothing waiting is below its share; otherwise no lease idles while a request "
     "waits. It counts leases in flight per tenant from the lease starts and ends reported to it, so a "
     "transaction held open counts; keeps state only for tenants with a lease; and never takes a lease back. "
     "It also says how many waiting requests it would release now. Weights are checked at load. A second "
     "implementation, oldest head first, is what a core without it uses (tests only).")
comp(P, "a-limit", "Adaptive limit (AIMD)",
     "One integer limit on concurrent leases, starting at its ceiling, the pool size. Cut by a tenth (at "
     "least 1, at most the maximum step) on a statement round trip over the threshold, a statement timeout "
     "or a lost connection, at most once per minimum interval and never below the floor. An error reply is "
     "never a cause. Raised by one on a round trip at or under the threshold while leases in flight are at "
     "least half the limit. Each change is written into the fair dispatcher inside the same operation; "
     "nothing in flight is preempted. Every statement sent ends in exactly one outcome. Reads database "
     "round-trip time, never queue wait. Its tests check it against a reference model and with the fuzz "
     "target FuzzLimitOps.")
comp(P, "a-snap", "Admission snapshot",
     "Snapshot(): per tenant and total — depth, capacity, oldest-item age, queue-wait histogram, rule state, LIFO "
     "switches, sheds by reason, the load gauge, in flight, share, time at share, the dispatcher's totals "
     "(limit, active tenants, rounds, selections held back, lease starts and ends, saturated time), the limit's "
     "state and changes (floor, ceiling, lowest value, statements, signals by outcome, increases, decreases "
     "by cause, signals that moved nothing by reason, direction changes, time at floor) and the gate's "
     "(states, arrivals, allows and refusals by reason, per tenant too), each with its check. The engine, "
     "which owns the gate, adds the gate's part.")
rel("a1", "n-engine", "a-gate", "May this request enter", "Go")
rel("a2", "n-engine", "a-queues", "Enqueue, pop, remove, refuse; sweep expired; take the shed requests and the next deadline", "Go")
rel("a3", "n-engine", "a-dispatch", "Installs it with the limit and the weights; reports every lease start and end; asks how many waiting requests it would release", "Go")
rel("a4", "n-engine", "a-limit", "Every statement it forwards, then its one outcome: the round trip, a timeout, a lost connection, or not a signal", "Go")
rel("a5", "n-engine", "a-snap", "Snapshot()", "Go")
rel("a6", "a-queues", "a-rule", "Allowed wait; overloaded or not", "Go")
rel("a7", "a-rule-timeout", "a-rule", "Implements", "Go", "implementation")
rel("a8", "a-rule-law", "a-rule", "Implements", "Go", "implementation")
rel("a9", "a-arms", "a-rule", "Implement (simulator only)", "Go", "implementation")
rel("a10", "a-queues", "a-dispatch", "At each pop: which tenant's queue is served next, or none; a pop put back is undone there too", "Go")
rel("a11", "a-limit", "a-dispatch", "Writes each new value in as the limit the dispatcher enforces; reads its leases in flight for the increase rule", "Go")
rel("a12", "a-dispatch", "a-tenants", "Which tenants wait, and each one's turn; adds time at share to a tenant's counters", "Go")
rel("a14", "a-queues", "a-tenants", "Per-tenant queue", "Go")
rel("a15", "a-dispatch", "n-work", "Tenants as work-vocabulary types (so far a tenant is a string and the engine converts)", "Go types")
rel("a16", "a-snap", "n-obs", "Uses the gauge, the histogram and the conservation check; the admission source mapping reads the snapshot", "Go, plain structs")

# --------------------------------------------------------------------------- pool components
P = "c-pool"
comp(P, "p-acct", "Connection accounting",
     "Every database connection is connecting, idle, checking, lent, cleaning or resetting; a closed one is "
     "forgotten in the step that issues its close. Invariant: open + connecting never exceeds the cap, which is "
     "pool.connections or, when that is omitted, the fleet budget divided by the instance count (rounded down, "
     "never zero).")
comp(P, "p-create", "Creation limiter",
     "Opens connections only on demand: while more requests wait than connections are idle or being prepared. No "
     "prefill. Caps concurrent connects and the rate of new connections (consecutive dials at least 1/rate "
     "apart; the rate is the fleet's divided by the instance count), so a storm or a cold start cannot flood "
     "the database. The breaker's trial dial and the redials after a mass death pass through it too.")
comp(P, "p-lease", "Lease table",
     "Checkout and release. Lends the most recently used idle connection, and never one in doubt. A checkout "
     "that cannot lend is refused, so a request never waits inside the pool. Two release policies: always "
     "resets after every lease; on-switch tags the connection with its tenant, prefers a connection last held "
     "by the same tenant and lends it as is, and resets one that must switch tenants, at checkout. With the "
     "re-seed on, every reset carries a new random seed. The engine decides when a lease ends (the status byte) "
     "and holds the idle-in-transaction deadline; the pool is told how the lease ended.")
comp(P, "p-check", "Check before reuse",
     "An idle connection that is suspect, or idle for the check-after-idle time or longer, is sent an empty query "
     "before it is lent, off the request path and under its own short deadline; a failed check closes it and "
     "costs no client. The suspect rule: any connection-class failure marks every other connection suspect, "
     "and only a passed check clears the mark. At most four checks start per checkout.")
comp(P, "p-breaker", "Database-down breaker",
     "The one circuit breaker. Counts consecutive connection-class failures only (a failed dial, bytes on an idle "
     "connection, the loss of a connection in use); never SQL errors, a polite close of an idle connection, or "
     "a failed check that is not its trial. Open: requests are refused at once, no dial is made, and the queued "
     "requests are refused. Half-open after a set time: requests are admitted and wait behind exactly one trial "
     "— a dial, or a check of an idle connection when the pool is at its cap — sent only when work wants it. A "
     "failed trial opens it again.")
comp(P, "p-dirty", "Dirty-connection table",
     "What to do with a connection whose lease did not end clean (client gone, idle in a transaction, a statement "
     "or write deadline): cancel a statement still running and drain its reply, roll back an open transaction, "
     "reset, and wait for the cancel to finish, all inside the clean-up deadline; reuse only after every step "
     "succeeded, otherwise close. A lost connection or one with unread bytes is closed. Destroy on doubt.")
comp(P, "p-reaper", "Idle and lifetime reaper",
     "Closes a connection that has been idle past its idle timeout, or that is idle and older than its lifetime. "
     "Each connection draws its own two limits at dial time, spread by the jitter (10% either way by default), "
     "so connections made together do not expire together. Also ends a check, a reset or a clean-up at its "
     "deadline. Deadlines fire at equality: what arrives at its deadline is late.")
comp(P, "p-cancel", "Cancel table",
     "A client's cancel is accepted only for a lent connection, and the table's own cancels come from the "
     "dirty-connection table. Each goes out on a second connection that is outside the cap; at most a set "
     "number are in flight. A connection is not lent again until its cancel has finished, and one whose cancel "
     "never reported is closed at its next return. The engine, not the pool, maps a client's key data to the "
     "connection it holds.")
comp(P, "p-snap", "Pool snapshot",
     "Snapshot(): the caps; open, connecting, idle, lent, checking, cleaning, resetting and suspect, with peaks; "
     "dials, failures and waits for the creation rate; closes by reason; checkouts, exhaustion events, lends as "
     "is, tenant switches; lease ends and dirty-table outcomes by kind; resets by cause and outcome, re-seeds; "
     "checks by result; cancels; breaker state, transitions, trials and failures; whether it is draining; lease-time and idle-age "
     "histograms. Its check holds the cap and the conservation laws (every dial, checkout, check and cancel "
     "ends in exactly one outcome).")
comp(P, "p-drain", "Drain switch",
     "internal/pool/drain.go. Drain and Undrain turn it on and off. While it is on and nothing waits (no "
     "demand, and the engine's queue is empty) every idle connection is closed with the reason drain, a "
     "released connection is reset and then closed instead of going idle, and no dial and no half-open "
     "trial starts. While work still waits the pool lends and dials as before. An invariant refuses an "
     "idle connection kept while draining with nothing waiting. The reference model covers the drain; the "
     "fuzz target does not decode it.")
rel("p1", "n-engine", "p-lease", "Checkout for a tenant; release, with how the lease ended", "Go")
rel("p2", "n-engine", "p-breaker", "Asks at the gate whether a request may enter; reports failed dials and lost connections; is told to refuse the queued requests when it opens", "Go")
rel("p3", "n-engine", "p-dirty", "A lease that did not end clean; the result of each clean-up step", "Go")
rel("p4", "n-engine", "p-cancel", "A client's cancel for the connection it holds; a cancel connection finished", "Go")
rel("p5", "n-engine", "p-snap", "Snapshot()", "Go")
rel("p17", "n-engine", "p-check", "Performs the check; reports its result", "Go")
rel("p19", "n-engine", "p-create", "How many requests wait; performs the dial and reports opened or failed", "Go")
rel("p20", "n-engine", "p-reaper", "A tick at the pool's next deadline", "Go")
rel("p6", "p-lease", "p-acct", "Idle to lent and back", "Go")
rel("p13", "p-lease", "p-check", "Before a lend: must this connection be checked first", "Go")
rel("p7", "p-acct", "p-create", "May another connection be opened now", "Go")
rel("p8", "p-create", "p-breaker", "No dial while open; when half-open, the one trial dial", "Go")
rel("p9", "p-dirty", "p-acct", "Reuse or close", "Go")
rel("p16", "p-dirty", "p-cancel", "Cancel a statement still running", "Go")
rel("p10", "p-reaper", "p-acct", "Close idle and old connections", "Go")
rel("p14", "p-check", "p-acct", "Idle to checking and back, or close", "Go")
rel("p15", "p-breaker", "p-check", "At the cap, the half-open trial is a check", "Go")
rel("p11", "p-cancel", "p-lease", "Only a lent connection is cancelled; none with a cancel in flight is lent", "Go")
rel("p12", "p-lease", "n-work", "The tenant id: the tag of a connection's last holder", "Go types")
rel("p21", "n-engine", "p-drain", "Drain, when the instance begins to drain; the length of the engine's queue", "Go")
rel("p22", "p-drain", "p-acct", "Closes the idle connections", "Go")
rel("p23", "p-drain", "p-create", "No dial while draining with nothing waiting", "Go")
rel("p18", "p-snap", "n-obs", "Uses the gauge and the histogram; the pool source mapping reads the snapshot", "Go, plain structs")

# --------------------------------------------------------------------------- coalescer components
P = "c-coal"
comp(P, "f-join", "Join rule",
     "Join(): the verdict for one request. A request is eligible in auto mode when its work unit is marked "
     "shareable, in hinted mode when it is marked hinted; the rule reads those flags and the share key, never "
     "SQL. An eligible request leads a new flight, follows a flight, holds (leads a flight that waits behind "
     "the read already running for its key), passes on unshared, or is refused. Strict (default): never join "
     "a read already running on the database — follow the flight held behind it, or start that held flight. "
     "Relaxed: join the running read. A key on the do-not-share list passes unshared, and so does a new key "
     "when the table is full.")
comp(P, "f-table", "Flight table",
     "Flights by key: the tenant of the share key (empty when the key scope is all tenants) and the exact "
     "statement text, coded so that no two different pairs give one key. A key has at most a current flight "
     "(waiting for a connection, or running) and one held flight behind it, so of the flights the coalescer "
     "owns at most one per key is on the database at a time. At most coalesce.max_flights keys (1,024 by "
     "default). When the current flight ends, the held one takes its place and the engine is told to start "
     "it; a key is removed with its last flight.")
comp(P, "f-waiters", "Waiter set",
     "The callers of one flight: the owner, whose request runs the read, and the followers. Counted, and "
     "capped at coalesce.max_waiters (1,024 by default, the owner included); a caller past the cap is refused. "
     "A follower that leaves is taken off and does not disturb the rest; the engine gives it its own error. "
     "When the owner leaves and followers remain, the newest follower becomes the owner (a handoff). When "
     "the last waiter leaves, the flight ends at once and the engine cancels the database work. At one "
     "instant the order of events decides: a leave applied before the result gets nothing of it.")
comp(P, "f-deadline", "Flight deadline",
     "Each flight has its own deadline, fixed at its creation (timeouts.statement after it) and independent "
     "of every caller. Flights are listed in creation order, so the next deadline is the first one. At the "
     "deadline the flight ends and every waiter is told once; a result at that instant is late. A held "
     "flight can expire before it starts. A deadline past the largest instant saturates. Shutdown ends "
     "every flight the same way.")
comp(P, "f-reply", "Shared reply accounting",
     "The reply bytes are stored once, in the engine; the core counts them against coalesce.max_reply_bytes "
     "(64 KiB by default). Past the cap, or when the reply ends leaving a transaction open, the flight stops "
     "sharing: its followers are refused, its owner alone gets the reply, and the key goes on the "
     "do-not-share list. When the flight ends, every waiter still on it is told once: the reply, or the "
     "shared error of a failed flight. An error reply from the database is shared like any reply.")
comp(P, "f-neg", "Do-not-share list",
     "Keys whose reply was too large to share or left a transaction open. A request for a listed key passes "
     "on unshared. Bounded (coalesce.no_share_max, 256 by default; at the bound the oldest key is dropped) "
     "and expiring (coalesce.no_share_for, 10 s by default).")
comp(P, "f-notice", "Notice queue",
     "The core does no I/O and calls nothing. What the engine must do next is queued as notices, one per "
     "waiter: give it the reply, the shared error or a refusal, start a held flight whose turn has come, or "
     "end the request of an expired flight's owner. The engine takes them after every call.")
comp(P, "f-snap", "Coalescer snapshot",
     "Snapshot(): requests offered and not eligible, flights started, hits, refusals, passes by reason, "
     "flights held, promoted and sent, flight ends by outcome, shared errors, handoffs, waiter ends by "
     "outcome, overflows by cap, the do-not-share list's movements, gauges with peaks (waiting, flights, "
     "running, keys, stored bytes, listed keys), the waiters-per-flight histogram, hits per tenant (4,096 "
     "tenants, the rest as other) and, opt-in, the most offered keys. Its check holds four conservation laws "
     "(offers, waiters, flights, the list) and the caps; the quiesce check requires an empty table.")
rel("f1", "n-engine", "f-join", "Offers each request's work unit at the coalesce stage", "Go")
rel("f2", "n-engine", "f-waiters", "A waiter left: its own cancel, or the client is gone", "Go")
rel("f3", "n-engine", "f-reply", "Reports the reply bytes it stored; the reply's end or the flight's failure", "Go")
rel("f4", "n-engine", "f-snap", "Snapshot()", "Go")
rel("f18", "n-engine", "f-table", "The flight's statement was written to the database: it is running", "Go")
rel("f16", "n-engine", "f-deadline", "Asks for the next deadline and sweeps at it; shutdown", "Go")
rel("f14", "n-engine", "f-notice", "Takes the notices after every call and acts on each", "Go")
rel("f5", "f-join", "f-table", "Look up the key; create a flight or a held flight", "Go")
rel("f6", "f-join", "f-neg", "Is this key barred from sharing", "Go")
rel("f7", "f-join", "f-waiters", "Adds the caller as a follower, or refuses it at the cap", "Go")
rel("f13", "f-table", "f-deadline", "A new flight gets its deadline and its place in creation order", "Go")
rel("f12", "f-waiters", "f-table", "Last waiter gone: the flight ends", "Go")
rel("f8", "f-deadline", "f-waiters", "At the deadline every waiter of the flight is told once", "Go")
rel("f9", "f-reply", "f-waiters", "At the end of the flight every waiter is told the outcome once; at the cap the followers are refused", "Go")
rel("f10", "f-reply", "f-neg", "Reply over the cap, or unshareable: list the key", "Go")
rel("f15", "f-waiters", "f-notice", "One notice per waiter told", "Go")
rel("f19", "f-table", "f-notice", "A held flight's turn has come: start it", "Go")
rel("f11", "f-join", "n-work", "Reads the sharing flags and the share key of a work unit", "Go types")
rel("f17", "f-snap", "n-obs", "Uses the gauge, the histogram and the conservation check; the coalescer source mapping reads the snapshot", "Go, plain structs")

# --------------------------------------------------------------------------- retry components
P = "c-retry"
comp(P, "r-policy", "Policy",
     "The interface the engine calls: Attempt for each first attempt it forwards, Decide for each failed "
     "statement, Snapshot. A failure carries the facts a decision reads: did anything reach the database, is "
     "the request inside a transaction, which attempt this was, is the breaker open, is the instance "
     "draining, and the request's deadline. The answer is retry, or one refusal reason.", tech="Go interface")
comp(P, "r-off", "Off",
     "The default. Never retries: every failure offered is refused with the reason off. It still counts "
     "first attempts and offers.")
comp(P, "r-once", "PreForwardOnce",
     "Grants a retry only when all of these hold, checked in this order: the request has not been retried "
     "before, it is outside a transaction, nothing of it reached the database, the breaker is not open, the "
     "instance is not draining, the time is before the request's deadline (at the deadline is late), and the "
     "budget holds a whole token. Each refusal is counted under the first reason that applies.")
comp(P, "r-budget", "Retry budget",
     "An integer bucket counted in tenths of a token. It starts at the floor (from the config file: "
     "retry.floor, 10 tokens by default, divided by fleet.instances). Each first attempt deposits one tenth; "
     "a retry withdraws ten, and only when ten are held. Deposits above the cap (retry.bucket_cap, 100 tokens "
     "per instance by default) are lost and counted as expired; stored credit does not expire with time. So "
     "from the start of a run ten times the retries is at most the first attempts plus the floor, and the "
     "largest burst of retries after a quiet period is the cap.")
comp(P, "r-snap", "Retry snapshot",
     "Snapshot(): the policy in force, first attempts, failures offered, retries granted, refusals by reason "
     "(a refusal for budget is an exhaustion), the budget's level with its peak, its cap and floor, and the "
     "tenths deposited, withdrawn and expired. Its check holds the conservation laws (offered = retries + "
     "refusals; deposits = withdrawals + expired + level), the level within the cap, and the budget bound.")
comp(P, "r-everything", "Retry-everything policy and plants",
     "internal/retry/retrytest. A deliberately wrong policy for the ablation runs: it retries every failure, "
     "up to three times, whatever reached the database. The binary does not link it. Beside it the core has "
     "test-only plant bits (ignore the reached fact, no once bound, no withdrawal, no cap, ignore the "
     "breaker, withdraw first) that the config file can never set.", tags=("test",))
rel("t1", "n-engine", "r-policy", "Offers each failed statement with its facts: may it be retried", "Go")
rel("t2", "n-engine", "r-budget", "Reports each first attempt it forwards, which deposits a tenth of a token", "Go")
rel("t3", "n-engine", "r-snap", "Snapshot()", "Go")
rel("t4", "r-off", "r-policy", "Implements", "Go", "implementation")
rel("t5", "r-once", "r-policy", "Implements", "Go", "implementation")
rel("t6", "r-once", "r-budget", "Withdraws one token per retry; refuses when less than one is held", "Go")
rel("t7", "r-policy", "n-work", "The reached-the-database fact of a failure is the work vocabulary's three-valued type", "Go types")
rel("t8", "r-snap", "n-obs", "Uses the gauge and the conservation check; the retry source mapping reads the snapshot", "Go, plain structs")
rel("t9", "r-everything", "r-policy", "Implements", "Go, test code", "implementation")
rel("t10", "n-e2e", "r-everything", "The ablation arm of each retry scenario runs the engine with it; the canaries set the plant bits", "Go test")

# --------------------------------------------------------------------------- simulator components
P = "c-sim"
comp(P, "s-loop", "Event loop",
     "internal/sim. One thread, one heap ordered by (time, sequence). An event is a closure, or an opaque handler "
     "with an integer code. Step, run until a time, run until quiet. A step budget, typed stall errors (budget "
     "spent, time frozen, heap full) and a panic guard, each carrying the REPLAY line.")
comp(P, "s-clock", "Virtual clock and timers",
     "internal/sim. 64-bit nanoseconds that saturate instead of overflowing. Cancellable timers: a cancel removes "
     "the event from the heap. A timer marked background does not count in the quiesce check. Time moves only "
     "when the loop moves it.")
comp(P, "s-streams", "Named random streams",
     "internal/sim. One generator per (seed, label), so a new draw in one place does not shift any other.")
comp(P, "s-net", "Simulated byte streams",
     "internal/sim/simnet. Listeners and ordered byte connections with chosen fragmentation (down to one byte), "
     "latency per direction, a bounded send window (back pressure), half-close and reset. Its faults: reset, "
     "stall, half-open, half-close, chunk, refuse, dial stall, accept-then-silence, and clear. Its own snapshot.")
comp(P, "s-fakepg", "Fake Postgres",
     "internal/sim/fakepg. Speaks the simple-query subset in real wire bytes with its own framer; login by trust or "
     "SCRAM-SHA-256; answers a TLS request S or N and plays the simulated handshake; a max_connections limit with "
     "Postgres's refusal; transaction status; a small keyed table with "
     "write, statement and transaction logs; service-time models and a capacity limit; cancel requests; every "
     "database-side fault (the TLS ones — answers N, a handshake that fails or stalls, a certificate that fails "
     "verification — are a setting that can change during a run, not fault kinds); its own snapshots.",
     tech="Go, pgproto3")
comp(P, "s-workload", "Clients and tenants",
     "internal/sim/workload. Simulated clients grouped in tenants: open-loop arrivals (constant or Poisson) and "
     "closed-loop think time, latency measured from the intended send time, uniform, Zipf or fixed keys, "
     "transactions of several statements, retries with backoff; login by trust or SCRAM-SHA-256, with a TLS request "
     "first when the tenant asks; every client-side fault (the four TLS ones — stall after the request, bad hello, "
     "plaintext after the request, a second request — are a per-tenant setting); its own snapshot. A "
     "client sends one request at a time; later arrivals wait in its bounded backlog. Also a hand-driven client "
     "(Probe) for tests.")
comp(P, "s-testclient", "Test client",
     "internal/testclient. A Postgres client with no I/O: bytes in, messages out. Its own framer, a message codec, "
     "and a session machine (phase, status byte, key data, parameters) with trust login. It hands the data of "
     "each authentication message to its caller, which is how the simulated clients run SCRAM. Used "
     "by the simulated clients on simulated streams and by the tier R tests on TCP.", tech="Go, pgproto3")
comp(P, "s-simtls", "Simulated TLS handshake",
     "internal/sim/simtls. A handshake as an exchange with an outcome, not cryptography: a 16-byte client hello (or "
     "a bad one) and a 16-byte server reply that says completed with a TLS version, bad certificate, or alert. "
     "Models the outcome and the duration only.")
comp(P, "s-randdist", "Float generators",
     "internal/randdist. The only three functions that use floating point: exponential gaps for Poisson arrivals, "
     "a Zipf generator, and a table of Zipf weights as integers. Kept outside internal/sim, where float syntax is forbidden.")
comp(P, "s-world", "Scenario world",
     "internal/sim/world. The scenario type; the driver interface (start, connect, inject, run, observe, stop) and "
     "its simulator implementation; five direct baselines with no proxy (500 connections, reconnect burst, 1,000 "
     "identical reads, open-loop overload, mixed transactions); the write-log and transaction checks; the "
     "fidelity runner, which plays one script against the fake and compares the transcript with Postgres 17's, "
     "recorded for CI or live in tier R.")
comp(P, "s-faults", "Fault schedule and shrinker",
     "internal/sim. Timed faults, each recorded in the trace when it is applied. A package registers the fault "
     "kinds it can apply. A schedule can be decoded from bytes for the fuzzer, and a delete-one-fault shrinker "
     "cuts a failing schedule down. Faults are injected only from outside the code under test.")
comp(P, "s-trace", "Decision trace and digests",
     "internal/sim. Any actor appends a record (time, kind, four integers) in order; the last records are kept in "
     "a ring for failure reports. Two digests: one of the trace, one of final state as written by registered "
     "state writers. Same seed, same digests.")
comp(P, "s-inv", "Invariants and quiesce check",
     "internal/sim. A package registers its checks. Invariants run after every event (or every Nth); the quiesce "
     "checks run at the end of a run: nothing in use, nothing in flight, no timer left. A failed check fails "
     "the run.")
comp(P, "s-simtest", "Seeds, replay, sweep",
     "internal/sim/simtest. The seed flag and variables, pinned seeds, the sweep over seeds, the run-twice check, "
     "the failure report with the trace tail and the REPLAY line. scripts/sweep.sh and scripts/fuzz.sh run the "
     "scenario tests and fuzz targets through it; sweep.sh prints one line per scenario and a failure's lines "
     "under it (the raw output under VERBOSE=1).")
comp(P, "s-cli", "cmd/mgsim",
     "Lists the named scenarios (toy and world); runs one from a seed outside go test, prints its digests (and the "
     "trace on request; for a world scenario also its result table) and exits 1 with the REPLAY line when it fails.",
     tech="Go CLI")
comp(P, "s-toy", "Toy echo protocol",
     "internal/sim/simtoy. A line-echo client and server with a planted-bug switch, and eleven named scenarios "
     "that cover every network fault. Used only to test the harness itself.")
rel("m1", "developer", "s-cli", "Runs a scenario with a seed", "Command line")
rel("m2", "s-cli", "s-toy", "Looks up a toy scenario by name and runs it", "Go")
rel("m3", "s-simtest", "s-loop", "Runs a scenario twice from one seed", "Go")
rel("m4", "s-loop", "s-clock", "Advances time to the next event", "Go")
rel("m5", "s-net", "s-loop", "Schedules every delivery and notification as its own event", "Go")
rel("m6", "n-engine", "s-net", "The engine's simulator driver (proxysim) implements the transport seam on these streams: listens, dials, reads, writes, closes, sends cancel requests", "Go, test code")
rel("m7", "s-workload", "s-net", "Opens client connections; sends and reads", "Go")
rel("m8", "s-fakepg", "s-net", "Accepts database connections; replies", "Go")
rel("m9", "s-faults", "s-net", "Applies the network faults at their instants", "Go")
rel("m10", "s-faults", "s-fakepg", "Applies the database fault kinds the fake registered: refuse, silence, slow, reset, garbage, kill, freeze, restart and more", "Go")
rel("m11", "s-faults", "s-workload", "Applies the client fault kinds the workload registered: half a message, stop reading, disconnect, reconnect burst, cancel", "Go")
rel("m12", "s-workload", "s-streams", "Arrivals, keys, request mix and retries, one stream each per client", "Go")
rel("m13", "s-fakepg", "s-streams", "Service-time jitter, one stream per connection; cancel keys", "Go")
rel("m14", "s-fakepg", "pgproto3", "Wire messages", "Go import")
rel("m15", "s-testclient", "pgproto3", "Wire messages", "Go import")
rel("m16", "s-fakepg", "n-pgwire", "Reuses the SCRAM functions (server side) and the NegotiateProtocolVersion encoder", "Go")
rel("m29", "s-workload", "s-testclient", "Every client frames, decodes and tracks its session with it", "Go")
rel("m30", "s-workload", "s-randdist", "Poisson gaps and Zipf keys", "Go")
rel("m43", "s-workload", "n-pgwire", "Reuses the SCRAM functions (client side)", "Go")
rel("m44", "s-fakepg", "s-simtls", "Reads the client hello; replies with the configured outcome", "Go")
rel("m45", "s-workload", "s-simtls", "Sends the client hello, or a bad one; reads the reply", "Go")
rel("m32", "s-world", "s-fakepg", "Starts the fake for a scenario; reads its snapshot and logs for the checks", "Go")
rel("m33", "s-world", "s-workload", "Starts the scenario's clients; reads their snapshot; the fidelity runner drives a Probe", "Go")
rel("m34", "s-world", "s-testclient", "Turns the messages of a fidelity exchange into transcript tokens", "Go")
rel("m35", "s-world", "s-simtest", "Its scenario tests run the pinned seeds and the sweep, every seed twice", "Go test")
rel("m36", "s-world", "pg", "Tier R: plays the fidelity script and three baselines over TCP; on request rewrites the recorded transcript that CI replays", "scripts/tier-r.sh, Docker, go test")
rel("m37", "s-cli", "s-world", "Looks up a world scenario by name, runs it and prints its result table", "Go")
rel("m38", "s-fakepg", "s-trace", "Appends accepts, statements, writes, cancels and fired faults; writes its state for the state digest", "Go")
rel("m39", "s-workload", "s-trace", "Appends arrivals, sends, completions and retries; writes its state for the state digest", "Go")
rel("m40", "s-fakepg", "s-inv", "Registers its conservation laws, the connection limit and its quiesce check", "Go")
rel("m41", "s-workload", "s-inv", "Registers request conservation per tenant and its quiesce check", "Go")
rel("m42", "s-world", "s-faults", "Scenario fault schedules; random schedules decoded from fuzz input", "Go")
rel("m17", "n-engine", "s-trace", "The engine's simulator driver appends a record for each connection it closes and writes the engine's counters for the state digest", "Go, test code")
rel("m18", "n-engine", "s-inv", "The engine's simulator driver registers the engine's invariants (snapshot conservation, one client per lent connection, the pool's and the admission queues' checks) and its quiesce check, under the driver's name; the simulator fleet registers the fleet budget invariant", "Go, test code")
rel("m19", "s-simtest", "s-trace", "Compares the digests of the two runs; prints the trace tail on failure", "Go")
rel("m20", "s-toy", "s-net", "Echo over simulated streams, for the meta-tests", "Go")
rel("m21", "s-net", "s-streams", "Latency and fragment sizes, one stream per connection and direction", "Go")
rel("m22", "s-net", "s-trace", "Appends dials, writes, deliveries, resets and closes; writes its state for the state digest", "Go")
rel("m23", "s-net", "s-inv", "Registers byte conservation and its quiesce check", "Go")
rel("m24", "s-loop", "s-inv", "Runs the registered checks after every event", "Go")
rel("m25", "s-toy", "s-faults", "Scenario fault schedules; schedules decoded from fuzz input; shrinks a failing one", "Go")
rel("m26", "s-toy", "s-simtest", "Its scenario tests sweep seeds and run every seed twice", "Go test")
rel("m27", "developer", "s-simtest", "Runs seed sweeps and fuzz targets", "scripts/sweep.sh, scripts/fuzz.sh, go test")
rel("m28", "s-cli", "s-trace", "Prints the digests and, on request, every trace record", "Go")
rel("m46", "n-engine", "s-simtls", "The engine's simulator driver plays the handshake on both legs: server for clients, client for the database", "Go, test code")
rel("m47", "n-engine", "s-fakepg", "The simulator driver's World starts the fake as the engine's database; the simulator fleet starts one fake for all its engines", "Go, test code")
rel("m48", "n-e2e", "s-world", "Implements the driver interface with the proxy between the clients and the fake, and runs a direct baseline through it", "Go test")
rel("m49", "n-e2e", "s-fakepg", "Tier S checks read the fake's statement and write logs: transaction integrity, session state, what ran after a fault", "Go test")
rel("m50", "n-e2e", "s-faults", "Scenario fault schedules; the operation fuzz target decodes its input into a timed operation list in the schedule's form", "Go test")
rel("m52", "n-e2e", "s-randdist", "The load generator and the benchmark driver build the zipf profile's key table from its integer weights", "Go")
rel("m51", "n-e2e", "s-testclient", "The scripted clients of both tiers frame, decode and track their session with it; the load generator encodes its statements with it", "Go test")

# --------------------------------------------------------------------------- observability components
P = "c-obs"
comp(P, "o-contract", "Snapshot conventions",
     "The one common raw export. What every component's Snapshot() returns: a plain struct of monotonic counters and "
     "current gauges. No wall-clock time, no map order, no telemetry imports. Nothing else leaves a component; an "
     "import rule keeps components and the simulator from importing any adapter.")
comp(P, "o-hist", "Integer histogram",
     "Fixed array, fixed relative error, no allocation on record; record, merge, percentile. Out-of-range values are "
     "clamped and counted.")
comp(P, "o-conserve", "Conservation check and gauge",
     "A check that a total equals the sum of its parts (for example written = delivered + discarded + in flight); "
     "its error names each term and which side is higher. A gauge type that keeps a value and its peak.")
comp(P, "o-obstest", "Snapshot and adapter test helpers",
     "internal/obs/obstest. Test plumbing: checks that a snapshot is a plain struct of integers (no time, no map), "
     "and that every counter in it moved in at least one test. Also the conformance test every adapter must pass "
     "(values, labels, determinism, no kept reference, errors counted), its shared fixture, and the golden-file "
     "helper.", tags=("test",))
comp(P, "o-registry", "Metric registry",
     "Every exported metric is declared first: component, name, kind (counter, gauge, histogram), which of the four "
     "labels it has (tenant, outcome, reason, mode), unit, merge rule (sum, or max for a high-water mark), and "
     "whether it is a headline metric. Refuses a bad or repeated name and names that would clash in Prometheus.")
comp(P, "o-instance", "Instance snapshot",
     "What the collector publishes and all an adapter gets: instance id, build, config fingerprint, publish "
     "sequence number, and sorted lists of points (integer values) and histogram points. No time, no map.")
comp(P, "o-detail", "Detail gate",
     "The obs.detail setting. Off: the collector folds every tenant into one and drops histogram points, and a "
     "detail histogram holds no buckets (a record is one nil check). On: per-tenant rows and full histograms.")
comp(P, "o-collector", "Collector",
     "Components register as sources: their metric declarations, their Snapshot and a mapping from it to points. "
     "At each publish it assembles one instance snapshot (with instance id, build and config fingerprint), refusing "
     "an undeclared, mistyped, duplicate or missing metric, and hands it to every attached adapter. Keeps the last "
     "published snapshot and gives out copies. Counts its own work (publishes, emit errors, export errors per "
     "adapter, CSV flushes and drops, OTLP pushes, failures and drops by reason) as component obs. The only path from a component snapshot to an adapter.")
comp(P, "o-adapter", "Adapter interface",
     "The one interface every output form implements: a name, and take the published instance snapshot and produce "
     "output. A failed export is counted by the collector and never reaches the publisher. One conformance test for "
     "all adapters. Components cannot see past it, so none knows about CSV, DuckDB, OTel or Prometheus.")
comp(P, "o-merge", "Fleet merge",
     "Merges instance snapshots: each metric by its declared rule (sum, or max for a high-water mark), histograms "
     "bucket by bucket. Refuses an undeclared metric, a kind or unit clash and an integer overflow. Ratios are "
     "never stored, so they are recomputed from the merged counts, never averaged.")
comp(P, "o-health", "Health",
     "Three states, the worst over a table of named rules, with a reason per rule and a JSON body. The collector "
     "rule: degraded before the first publish, and while the latest publish had metric errors or an adapter's export "
     "failed. Other rules: degraded while shedding, while the breaker is open, at the limit's floor, draining, or "
     "with open file descriptors at 90% of their limit; "
     "failed only when this instance cannot work (its client listener is down). A database outage is degraded. "
     "A listener closed for a drain is degraded, not failed, so /healthz answers 200 while the instance drains. "
     "The coalescer rule is always ok: a refusal at one of its caps is per request.")
comp(P, "o-prom", "Prometheus text exporter",
     "internal/obs/promtext. Names mg_<component>_<metric>, low-cardinality labels and a bounded tenant label: "
     "configured tenants, or the first active ones, up to a cap; quiet tenants lose their slot; the rest are summed "
     "as other. Histograms are re-bucketed onto a short bound list. The tenant slots, the fold and the "
     "re-bucketing are one type, the folder, which the OTLP adapter uses too, so both routes carry the same "
     "series; the fold saturates and never wraps. Holds the exposition-grammar checker the tests use.")
comp(P, "o-json", "JSON stats exporter",
     "internal/obs/jsonstats. The full snapshot, including every active tenant; it decodes back to an equal snapshot.")
comp(P, "o-csv", "CSV flush adapter",
     "internal/obs/csvflush. Flushes snapshots to disk at each publish and at the end of a run, in a stable versioned "
     "schema with unbounded per-tenant rows. The testing path: tests assert on the files with no Collector or "
     "Prometheus running. Bounded size; drop-and-count at the cap, on a write error and on a full queue. Writes in "
     "the caller (simulator and tests) or through a bounded queue that never blocks the caller (real process). "
     "Holds the reader and the round-trip check: the final flush read back equals the snapshot.")
comp(P, "o-log", "Log-line exporter",
     "internal/obs/logline. One structured line per publish: sequence number, instance, build, config fingerprint "
     "and the headline metrics. At most 1,024 bytes.")
comp(P, "o-otlp", "OTLP push adapter core",
     "internal/obs/otlp. The final adapter and the proxy's end of the production path, added without touching "
     "a component. Hand-written on the standard library, no SDK. A deterministic core with no I/O: every call "
     "takes the time, and its answers tell a runner what to do (encode, send, wait, exit). At a publish it "
     "updates the tenant slots; when a push is due (the first publish, then every obs.otlp.interval) it copies "
     "the snapshot onto a queue of at most 4 snapshots and 4 MiB and returns. A full queue drops the oldest; a "
     "newer snapshot replaces a failed one; every drop is counted by reason. It owns the push timeout (at most "
     "5 s and half the interval), the retry budget (2 tokens, one more per interval) and the backoff with "
     "seeded jitter. Holds the encoder: OTLP/HTTP JSON with cumulative sums, gauges, short-list histogram "
     "buckets and the bounded tenant label, under the names of the Prometheus text exporter; timestamps are "
     "the publish instant.")
comp(P, "o-simsrc", "Simulator source mappings",
     "internal/obs/simsrc. The metric declarations and the snapshot-to-points mappings of the four simulator "
     "components that exist: the kernel, simnet, the fake Postgres (its authentication and TLS counters too) and "
     "the workload (its startup counters too). It lives here because the "
     "simulator packages are frozen; a later component writes the same two functions in its own package.",
     tags=("test",))
comp(P, "o-wiresrc", "Wire source mapping",
     "internal/obs/wiresrc. The metric declarations of component wire and the mapping from the wire snapshot to "
     "points. The side is in the metric name (client_..., database_...); labels are reason, outcome and mode; "
     "every known label value is emitted, zero included; no tenant label.")
comp(P, "o-clssrc", "Classifier source mapping",
     "internal/obs/clssrc. The metric declarations of component classifier and the mapping to points from three "
     "wire-layer snapshots: the classifier's (statements, by class, rejects by reason, opaque, safe-read, "
     "shareable, hinted, share keys), the reply builder's (replies by error-table row, failures) and the "
     "discard-until-Sync counters. All counters; every known label value is emitted, zero included; no tenant label.")
comp(P, "o-enginesrc", "Engine source mapping",
     "internal/obs/enginesrc. The metric declarations of component engine and the mapping to points from two "
     "snapshots: the engine's, and the shell's (mailbox depth and peak, goroutines, readers and writers, deadlines; "
     "names shell_...). Labels are outcome, reason and mode; no tenant label so far. Registers the engine's wire, "
     "classifier, pool, admission, retry and coalescer sources beside its own. Its retry metrics: failures offered and "
     "granted, requests run again, those still pending with their peak, retries by error-contract row, and "
     "retried requests by how they ended. Its coalesce metrics: requests waiting on a shared read with their "
     "peak, what the coalesce stage did (led, followed, passed), answers from a flight (reply, error, "
     "refused), handoffs, held flights promoted and those refused at an open breaker, flights expired, "
     "refusals at the waiter cap, and waiters' cancels. Its drain metrics: draining, drain complete, drains "
     "begun, requests since the drain began in total and by class, those still open with their peak, "
     "transactions the drain ended, idle clients closed, clients cut at any stop, clients by phase, and "
     "work in progress. Holds two health rules. Database: degraded while no "
     "database connection is usable and the last connect failed or the breaker is not closed. Draining: "
     "degraded while the engine drains. Hands on the "
     "breaker rule, the admission and limit rules and the coalescer rule with them.")
comp(P, "o-fleetsrc", "Fleet settings source",
     "internal/obs/fleetsrc. The metric declarations of component fleet and the mapping from one plain "
     "struct, which the config fills once at load. The fleet's settings — instance count, connection "
     "budget, creation rate, the database's limit, the reserve, the cancel cap, retry floor, gate rate — "
     "merge by max, so a merged fleet shows each once. This instance's shares of the four divided budgets "
     "merge by sum, so the sum can be held against the budget. Gauges with no label. No decision reads them.")
comp(P, "o-poolsrc", "Pool source mapping",
     "internal/obs/poolsrc. The metric declarations of component pool and the mapping from the pool snapshot to "
     "points: every field of the snapshot, with labels reason (closes, lease ends, dirty-table outcomes), "
     "outcome (checkouts, checks) and mode (resets, breaker transitions); no tenant label. The two histograms "
     "only with obs.detail on. Holds the health rule breaker: degraded while the breaker is open or half-open.")
comp(P, "o-retrysrc", "Retry source mapping",
     "internal/obs/retrysrc. The metric declarations of component retry and the mapping from the retry "
     "snapshot to points: the policy in force, first attempts, offers, retries, refusals by reason, "
     "exhaustions, the budget's level with its peak, cap and floor, and the tenths deposited, withdrawn and "
     "expired. The one label is reason; no tenant label. Holds no health rule.")
comp(P, "o-coalsrc", "Coalescer source mapping",
     "internal/obs/coalsrc. The metric declarations of component coalescer and the mapping from the coalescer "
     "snapshot to points: its counters, its gauges with their peaks and its caps, with labels mode (the coalesce mode, the join mode, "
     "the rank of a hot key), reason (passes, overflows, do-not-share ends) and outcome (flight ends, waiter "
     "ends). Hits per tenant and the waiters-per-flight histogram only with obs.detail on. Hot keys are "
     "exported by rank only, never by statement text. Holds the health rule coalescer: always ok, its reason "
     "states how many requests wait on flights.")
comp(P, "o-admsrc", "Admission source mapping",
     "internal/obs/admsrc. The metric declarations of component admission and the mapping from the admission "
     "snapshot to points. Totals always: the rule, capacities, queued, tenant queues, pushes, served, removed, sheds "
     "by reason, LIFO switches, queues by rule state, the load gauge, shedding. With obs.detail on: the queue-wait "
     "histogram and a row set per tenant, the gateway's first metrics with a tenant label. Since chunk 9 also "
     "the fair dispatcher's totals (limit, in flight, active tenants, tenants with a lease, rounds, selections "
     "held back by reason, lease starts and ends, saturated time) and, per tenant, in flight, share and time "
     "at share. Since chunk 10 also the adaptive limit (its floor, ceiling, lowest value, threshold, "
     "statements, signals by outcome, increases, decreases by cause, signals that moved nothing by reason, "
     "direction changes, time at floor) and the rate gate (on, rate, burst, states with their peak and cap, "
     "arrivals, allows, refusals by reason; per tenant with obs.detail on). Holds two health rules. "
     "Admission: degraded while a tenant queue shed within the last interval. Limit: degraded while the "
     "adaptive limit is at its floor below its ceiling.")
comp(P, "o-h2h", "Admission head-to-head table",
     "scripts/admission-head-to-head.sh and test/analysis/admission-head-to-head. One DuckDB query over the "
     "flushed runs of the head-to-head scenarios prints the table: both rules and the two comparison arms at 1.2×, "
     "2× and 10× load, with served-wait percentiles, depth, served, shed, shed by the rule, and idle share. "
     "--check reruns the scenarios and requires the output to equal the committed table.",
     tech="Bash, SQL", tags=("test",))
comp("c-shell", "h-otlphttp", "OTLP push runner",
     "internal/shell/otlphttp. Part of the shell, which creates it when obs.otlp.endpoint is set and attaches "
     "it to the collector as the adapter otlp. It wraps the adapter core: one goroutine asks the core what to "
     "do, encodes off the engine's goroutine, and POSTs with net/http under the core's deadline. Only a 200 "
     "is a delivery; it reads at most 64 KiB of an answer and counts rejected points and garbage. Close keeps "
     "the newest waiting snapshot, gives it one attempt and ends within 2 seconds, or at once on a second "
     "signal; nothing is sent after it. No TLS to the Collector. Holds a decoder of the payload, which the "
     "tests use. It is not under internal/obs because the determinism tests allow no net import and no channel there.",
     tech="Go, net/http",
     tags=("external",))  # c4-sdk 0.1.0: a component of another container in a component view must be tagged external
comp(P, "o-chain", "Chain check",
     "scripts/obs-chain.sh, TestObsChain in test/e2e, and test/analysis/obs-chain. On demand, with Docker; the "
     "one check that runs a live Prometheus. It starts a Collector and a Prometheus of its own from the files "
     "of deploy/obs-dev, then runs the real binary against a Postgres 17 with the CSV flush and the push both "
     "on. One instance with 40 tenants: the Collector is stopped, then paused, mid-run. Then three instances. "
     "After the final push it compares Prometheus with DuckDB's rows from the final flush, in both "
     "directions: counters, labelled tenants, other, gauges, histogram buckets per bound, each instance, and "
     "the fleet's sums and maxima against the fleet merge. It also requires every statement served on time "
     "through the outage and the push counters to have moved. Exact up to 2^53; a larger value fails the run. "
     "Writes a result file; exits 1 on any failed check.",
     tech="Bash, Go test, SQL", tags=("test",))
comp("c-shell", "h-procsrc", "Process source",
     "internal/shell/procsrc. Part of the shell, which registers it with the collector in every real process. "
     "The metric declarations of component process and the mapping from one plain struct, read at each "
     "publish: goroutines, heap bytes in use, open file descriptors and their soft limit. Each level has a "
     "peak that merges by max; a spike between two publishes is missed. File descriptors are read from "
     "/proc/self, so off Linux they are 0 and fd_supported is 0. Holds the health rule process: degraded at "
     "90% of the limit. Gauges with no label. No decision reads them. It is not under internal/obs because "
     "no file there may import os or runtime.",
     tags=("external",))  # c4-sdk 0.1.0: a component of another container in a component view must be tagged external
comp(P, "o-bench", "Benchmark report",
     "scripts/bench.sh, scripts/bench-archive.sh, scripts/bench-provenance.sh and test/analysis/bench. SQL "
     "run by DuckDB over a campaign: the benchmark driver's manifest and samples, and each run's flushed "
     "files from the gateway and the load generator, which bench-archive.sh reduces to the rows the SQL reads. Checks: the "
     "inputs, the validity of each run, interleaving, the load generator's sent against the gateway's "
     "received, comparison arms that must differ, and level gauges at three points of the overload and soak "
     "runs. Tables: medians and spread per arm, the A/A noise floor, three headline tables, TLS on against "
     "off, and one verdict per row of a margins file committed before the campaign: in our favour, against, no "
     "difference, inconclusive or invalid. Also Go benchmark text and the evidence table. Fails closed: a "
     "missing input is a failed check. Ends in one VERDICT line; exits 1 on any failed check.",
     tech="Bash, SQL", tags=("test",))
comp(P, "o-catalog", "Metric catalog and schema document",
     "internal/obs/catalog. The registry of every source the product registers, with the load generator's "
     "metrics beside them, and the generator of "
     "docs/csv-schema.md (columns of the three files and every metric). Its test fails when the committed document "
     "differs from the code; scripts/gen-docs.sh regenerates or checks it.")
comp(P, "o-simrun", "Scenario flush harness",
     "internal/obs/simrun. Runs a simulator world scenario, a wire scenario, a classifier scenario, or any run "
     "handed its simulator and sources (the end-to-end suite's tier S scenarios), with a "
     "collector that publishes on the virtual clock and "
     "with the CSV, JSON, Prometheus and log adapters attached (a run can add more: the end-to-end suite adds "
     "the OTLP adapter core in its tier S tests), then checks every output against the final "
     "snapshot. Its tests run the five direct baselines, every wire scenario and both classifier scenarios twice "
     "per seed and compare the files byte for byte. For a fleet scenario it runs one collector per instance on "
     "the one simulator and flushes all their snapshots into one run directory, whose run.csv records the "
     "instance count.",
     tags=("test",))
comp(P, "o-assert", "SQL assertions and their runner",
     "scripts/csv-assert.sh and test/analysis. The runner finds run directories, checks them with "
     "guard.sql, loads views.sql and runs each assertion file; a returned row is a violation. Fails closed "
     "and never skips. The files check the direct baselines' counts. Wire scenarios: startup failures, TLS "
     "requests and handshake failures = what was injected and sent. Classifier scenarios: rejects = the "
     "statements sent, and the fake Postgres started only what was forwarded. End-to-end scenarios: "
     "conservation per instance, resets against leases ended and error-contract replies by row = faults "
     "injected; in tier S also proxy completed = workload completed and replies by row = what clients saw. "
     "Admission: engine sheds = queue sheds, served-wait bounds, depth, 53M01 replies = sheds. Fairness: "
     "lease starts - ends = in flight = the sum over tenants, at most the limit; the quiet tenant against "
     "its run alone; time at share for a tenant holding transactions. Retry: per flush window ten times "
     "the retries is at most the first attempts plus the credit carried in; a retried request ends in "
     "exactly one way; writes applied never exceed the distinct writes sent, except in the "
     "retry-everything arm. Coalescer: every offered request, waiter and flight ends in exactly one way; "
     "for the hot key, 1 or 2 database reads against 1,000 in the ablation arm. Limit: the limit never "
     "rises inside the stall; direction changes stay under its bound; the quiet tenant against its run "
     "alone and the static-limit arm; gate refusals per tenant = 53M02 replies. Pool: open + connecting is "
     "at most the cap, every dial and checkout has one outcome, nothing is lent at the end, and each "
     "scenario's own claim. Fleet, over the three instances' rows: connections within the fleet budget, "
     "dials within the fleet's rate bound, hot-key reads at most N (relaxed) or 2N (strict), requests cut "
     "in a rolling restart with drain = 0, size gauges level at three points, and the SQL merge = the "
     "fleet merge function's output.",
     tech="Bash, SQL", tags=("test",))
comp(P, "o-report", "Story report",
     "scripts/report.sh and test/analysis/report; make report RUNS=<dirs> or SEEDS=N. Reads the flushed files of "
     "any set of runs and prints seven sections for people: what the runs prove, how the data was collected, the "
     "inputs, coverage (requests by outcome, replies by error-contract row, statements by class, the load "
     "generator's totals), every failed assertion in full, every oracle mismatch in full, and a verdict table that "
     "ends in one VERDICT line. Runs each scenario's assertion files and five built-in checks of the load "
     "generator's numbers. For runs that hold more than one instance, coverage gains a fleet table "
     "(headline metrics per instance and merged) and the verdict two fleet checks: the instance count, and "
     "the SQL merge against the run's merge file. Fails closed; exits 1 on any failed check; the same runs give byte-identical output. "
     "The assertions stay the gate.",
     tech="Bash, SQL", tags=("test",))
rel("o1", "n-shell", "o-collector", "Creates it in the real process, attaches the JSON, Prometheus, (when obs.csv.dir is set) CSV and (when obs.otlp.endpoint is set) OTLP adapters, and publishes when the engine returns a publish action, once per interval and at the stop, and at once when a drain begins", "Go")
rel("o2", "o-collector", "o-contract", "Calls every source's Snapshot and mapping at each publish", "Go")
rel("o3", "o-contract", "o-hist", "Histograms inside snapshots", "Go")
rel("o4", "o-collector", "o-health", "Evaluates the rule table on its last snapshot", "Go")
rel("o5", "n-shell", "o-prom", "Admin listener serves /metrics", "HTTP")
rel("o6", "n-shell", "o-json", "Admin listener serves /stats", "HTTP")
rel("o7", "n-shell", "o-health", "Admin listener serves /healthz; adds the rule listener (failed while the client listener is down; degraded while it is closed for a drain)", "HTTP")
rel("o8", "o-prom", "o-adapter", "Implements the adapter interface", "Go", "implementation")
rel("o9", "o-json", "o-adapter", "Implements the adapter interface", "Go", "implementation")
rel("o10", "o-csv", "o-adapter", "Implements the adapter interface", "Go", "implementation")
rel("o11", "o-log", "o-adapter", "Implements the adapter interface", "Go", "implementation")
rel("o12", "o-otlp", "o-adapter", "Implements the adapter interface", "Go", "implementation")
rel("o13", "h-otlphttp", "otelcol", "POSTs one snapshot per push interval, with a deadline and bounded retries; counts and drops when the Collector is down, slow or answers an error", "OTLP/HTTP JSON")
rel("o105", "h-otlphttp", "o-otlp", "Wraps the core and passes Export to it; its goroutine takes the core's next action, encodes with it and reports each result", "Go")
rel("o106", "h-otlphttp", "o-adapter", "Is the adapter value the shell attaches, under the name otlp", "Go", "implementation")
rel("o107", "o-otlp", "o-prom", "Uses its folder for the tenant slots, the fold and the re-bucketing; each series comes with its family name, kind and help text", "Go")
rel("o109", "o-collector", "o-otlp", "Reads its push counters at each publish and emits them as component obs; the runner hands them on", "Go")
rel("o110", "o-chain", "n-e2e", "Runs TestObsChain, which starts the binary, the Postgres and the tenants' clients, and holds the comparator", "go test")
rel("o111", "o-chain", "otelcol", "Starts one from deploy/obs-dev's files on free ports, validates its config, stops and pauses it mid-run", "docker compose")
rel("o112", "o-chain", "prom", "Starts one beside the Collector; reads the final series over its HTTP API", "docker compose, HTTP")
rel("o113", "o-chain", "duckdb", "Reads the final flush of each run with its three SQL files", "DuckDB CLI")
rel("o114", "o-chain", "csvfiles", "The reference: the flushed files of the same runs", "read_csv")
rel("o115", "o-chain", "o-merge", "The fleet totals in Prometheus must equal its merge of the three instances", "Go test")
rel("o116", "n-e2e", "o-otlp", "Tier S attaches the core to simulator runs with eight scripted receivers and requires the data path's digests unchanged; tier R runs the binary against failing receivers", "Go test")
rel("o14", "o-merge", "o-instance", "Merges the snapshots of several instances into one", "Go")
rel("o15", "o-adapter", "o-collector", "Is attached to it and receives each published snapshot; all an adapter can read", "Go")
rel("o16", "o-csv", "csvfiles", "Flushes rows at each publish and at the end of a run", "Files, schema version 1")
rel("o17", "duckdb", "csvfiles", "Reads the files directly", "read_csv, SQL")
rel("o18", "n-e2e", "o-csv", "Turns the flush on for every run in both tiers; checks the final flush equals the snapshot (tier R: reads the binary's files back and runs the round-trip check on them). The load generator flushes its own snapshot through the bounded queue", "Go test, Go")
rel("o19", "n-e2e", "o-assert", "Runs the SQL assertions over the run directories of every scenario, both tiers", "scripts/chaos.sh, scripts/csv-assert.sh")
rel("o20", "prom", "otelcol", "Scrapes the Collector's Prometheus endpoint, keeping its instance label", "HTTP")
rel("o21", "prom", "n-shell", "Can scrape /metrics directly instead (no Collector)", "HTTP admin port")
rel("o22", "n-sim", "o-obstest", "Scenario tests check that snapshots are plain and that every counter moves", "Go test")
rel("o23", "o-obstest", "o-contract", "Checks a snapshot against the conventions", "Go test")
rel("o24", "o-contract", "o-conserve", "Counters in a snapshot are checked for conservation; gauges keep their peak", "Go")
rel("o25", "o-collector", "o-instance", "Assembles, sorts and publishes one; keeps the last", "Go")
rel("o26", "o-collector", "o-registry", "Checks every emitted point against its declaration", "Go")
rel("o27", "o-collector", "o-detail", "Folds tenants and drops histogram points when detail is off", "Go")
rel("o28", "o-detail", "o-hist", "A detail histogram wraps one when detail is on", "Go")
rel("o29", "o-instance", "o-hist", "Histogram points carry its bucket lists", "Go")
rel("o31", "o-prom", "o-registry", "Reads each metric's kind, unit and help text", "Go")
rel("o32", "o-log", "o-registry", "Reads which metrics are headline", "Go")
rel("o33", "o-merge", "o-registry", "Reads each metric's merge rule", "Go")
rel("o34", "o-simsrc", "n-sim", "Reads the snapshots of the kernel, simnet, the fake Postgres (both of its snapshots) and the workload", "Go")
rel("o35", "o-simsrc", "o-collector", "Registers one source per simulator component, with its metric declarations", "Go")
rel("o37", "o-catalog", "o-simsrc", "Lists every metric it declares", "Go")
rel("o38", "o-catalog", "o-csv", "Reads the column lists of the three files", "Go")
rel("o39", "o-catalog", "o-registry", "Builds the full registry, the collector's own metrics included", "Go")
rel("o40", "o-simrun", "n-sim", "Runs a world scenario through the simulator driver; publishes from a timer on the virtual clock", "Go")
rel("o41", "o-simrun", "o-collector", "Creates it, attaches the four adapters, publishes every 100 ms of virtual time (every 5 s and at the deadline check for a wire scenario) and at the end", "Go")
rel("o42", "o-simrun", "o-simsrc", "Takes the sources of the scenario's world", "Go")
rel("o43", "o-simrun", "o-csv", "Checks the final flush read back equals the final snapshot", "Go")
rel("o44", "o-simrun", "o-prom", "Checks the text with the grammar checker", "Go")
rel("o45", "o-simrun", "o-json", "Checks the document decodes to the final snapshot", "Go")
rel("o46", "o-simrun", "o-assert", "Its tests run the runner over the baseline runs and over planted bad runs", "Go test")
rel("o47", "o-assert", "duckdb", "Runs the guard, the views and each assertion file", "DuckDB CLI")
rel("o48", "o-assert", "csvfiles", "Finds the run directories and checks the three headers", "Bash")
rel("o52", "o-wiresrc", "n-pgwire", "Reads the wire snapshot", "Go")
rel("o53", "o-wiresrc", "o-collector", "Gives it one source for component wire, with its metric declarations", "Go")
rel("o54", "o-catalog", "o-wiresrc", "Lists every metric it declares", "Go")
rel("o55", "o-simrun", "n-pgwire", "Builds and runs a wire scenario (wireworld) or a classifier scenario (clsworld) and checks it with the scenario's own assertions", "Go")
rel("o56", "o-simrun", "o-wiresrc", "Takes the wire source of the scenario's test proxy or test gateway", "Go")
rel("o57", "o-clssrc", "n-pgwire", "Reads the classifier, reply-builder and discard-until-Sync snapshots", "Go")
rel("o58", "o-clssrc", "o-collector", "Gives it one source for component classifier, with its metric declarations", "Go")
rel("o59", "o-catalog", "o-clssrc", "Lists every metric it declares", "Go")
rel("o60", "o-simrun", "o-clssrc", "Takes the classifier source of the scenario's test gateway", "Go")
rel("o61", "o-enginesrc", "n-engine", "Reads the engine snapshot and the wire, classifier, reply, pool, admission, retry and coalescer snapshots the engine holds", "Go")
rel("o62", "o-enginesrc", "n-shell", "Reads the shell's counters through a function the shell hands over", "Go")
rel("o63", "o-enginesrc", "o-collector", "Registers the engine source (shell metrics included) and the engine's wire, classifier, pool, admission, retry and coalescer sources", "Go")
rel("o64", "o-enginesrc", "o-wiresrc", "Takes the wire source for the engine's wire snapshot", "Go")
rel("o65", "o-enginesrc", "o-clssrc", "Takes the classifier source for the engine's classifier and reply snapshots", "Go")
rel("o66", "o-enginesrc", "o-health", "Supplies the rules database and draining", "Go")
rel("o67", "o-catalog", "o-enginesrc", "Lists every metric it declares", "Go")
rel("o68", "n-shell", "o-csv", "The real process flushes through the bounded queue when obs.csv.dir is set", "Go")
rel("o69", "n-e2e", "o-simrun", "Tier S runs every scenario under it, with the engine's and the simulator's sources", "Go test")
rel("o70", "n-e2e", "o-collector", "The load generator registers its own source (component loadgen), publishes once a second and at the end of the run", "Go")
rel("o71", "o-catalog", "n-e2e", "Lists every metric the load generator declares", "Go")
rel("o72", "n-mgctl", "o-json", "Decodes the /stats document back into a snapshot", "Go")
rel("o73", "o-report", "o-assert", "Uses its guard and views, and runs each scenario's assertion files", "Bash, SQL")
rel("o74", "o-report", "duckdb", "Runs the guard, the views, its section queries and every check", "DuckDB CLI")
rel("o75", "o-report", "csvfiles", "Finds the run directories and reads the three files of each", "Bash, read_csv")
rel("o76", "o-admsrc", "n-adm", "Reads the admission snapshot", "Go")
rel("o77", "o-enginesrc", "o-admsrc", "Takes the admission source for the engine's admission snapshot", "Go")
rel("o78", "o-catalog", "o-admsrc", "Lists every metric it declares", "Go")
rel("o79", "o-admsrc", "o-health", "Supplies the rules admission and limit", "Go")
rel("o83", "o-poolsrc", "n-pool", "Reads the pool snapshot", "Go")
rel("o84", "o-enginesrc", "o-poolsrc", "Takes the pool source for the engine's pool snapshot", "Go")
rel("o85", "o-catalog", "o-poolsrc", "Lists every metric it declares", "Go")
rel("o86", "o-poolsrc", "o-health", "Supplies the rule breaker", "Go")
rel("o87", "o-retrysrc", "n-retry", "Reads the retry snapshot", "Go")
rel("o88", "o-enginesrc", "o-retrysrc", "Takes the retry source for the engine's retry snapshot", "Go")
rel("o89", "o-catalog", "o-retrysrc", "Lists every metric it declares", "Go")
rel("o90", "o-coalsrc", "n-coal", "Reads the coalescer snapshot", "Go")
rel("o91", "o-enginesrc", "o-coalsrc", "Takes the coalescer source for the engine's coalescer snapshot", "Go")
rel("o92", "o-catalog", "o-coalsrc", "Lists every metric it declares", "Go")
rel("o93", "o-coalsrc", "o-health", "Supplies the rule coalescer", "Go")
rel("o94", "o-fleetsrc", "o-collector", "Gives it one source for component fleet, with its metric declarations", "Go")
rel("o95", "o-catalog", "o-fleetsrc", "Lists every metric it declares", "Go")
rel("o96", "n-config", "o-fleetsrc", "Fills its struct from the loaded file: the fleet block and this instance's shares", "Go")
rel("o97", "n-shell", "o-fleetsrc", "The binary registers the source with the settings of the file it loaded", "Go")
rel("o98", "n-e2e", "o-fleetsrc", "The fleet scenarios register it for each instance", "Go test")
rel("o99", "h-procsrc", "o-collector", "Gives it one source for component process, with its metric declarations; the shell registers it after the configured sources", "Go")
rel("o100", "o-catalog", "h-procsrc", "Lists every metric it declares", "Go")
rel("o101", "h-procsrc", "o-health", "Supplies the rule process, which the binary adds to its rule table", "Go")
rel("o102", "o-bench", "duckdb", "Runs the views with each check and table file, under a memory limit", "DuckDB CLI")
rel("o103", "o-bench", "csvfiles", "Reads the flushed files of every run of a campaign, the gateway's and the load generator's", "read_csv")
rel("o104", "o-bench", "n-e2e", "make bench builds the gateway, the load generator and the benchmark driver, and runs the driver to write the campaign", "Bash, go build, Process")
rel("o80", "o-h2h", "duckdb", "Runs its one query", "DuckDB CLI")
rel("o81", "o-h2h", "csvfiles", "Reads the flushed runs of every arm and load", "read_csv")
rel("o82", "o-h2h", "n-e2e", "--run and --check run the head-to-head scenarios into a run directory", "go test")
rel("o50", "n-sim", "o-conserve", "The fake Postgres and the workload keep gauges with peaks and check conservation", "Go")
rel("o51", "n-sim", "o-hist", "The workload records latencies in it; the world checks read its snapshots", "Go")

# --------------------------------------------------------------------------- deployment (N = 3)
ENV = "fleet-of-3"
el("d-clients", "deploymentNode", "Application hosts", "Clients of every tenant. They spread their connections over "
   "the instances themselves, or through any TCP balancer; we build none.", tech="Any", environment=ENV)
el("d-tier", "deploymentNode", "Proxy tier, N = 3", "Three independent mini-gateway processes with the same static "
   "config: fleet.instances = 3, so each takes a third of every fleet budget at load. No instance knows about the "
   "others: there is no membership, no discovery and no shared store.",
   tech="Linux hosts or containers", environment=ENV)
el("d-db", "deploymentNode", "Database host", "One Postgres. Its connection limit must cover the fleet budget plus a "
   "reserve of 3; config validation refuses a file where it does not, and warns when the instances' cancel "
   "connections do not fit as well.", tech="Linux host or container", environment=ENV)
el("d-ops", "deploymentNode", "Operations", "Where metrics are pushed to or scraped from, and merged across instances.",
   tech="Any", environment=ENV)
el("i-spread", "infrastructureNode", "Client connections", "Each client connects to one instance; after a refusal or a lost connection it connects to another.",
   tech="Postgres wire protocol", parent="d-clients")
for k in (1, 2, 3):
    el("i-gw%d" % k, "instance", "mini-gateway instance %d" % k,
       "Own engine, pool (fleet budget / 3), queues, flights, limit, retry budget and snapshots, under its own "
       "instance id. Drains on the first SIGTERM or SIGINT and stops at once on a second.",
       parent="d-tier", instanceOf="c-shell", environment=ENV)
el("i-pg", "infrastructureNode", "Postgres 17", "Sees at most the fleet connection budget (for example 3 x 32 = 96), "
   "all as one role; cancel connections come on top.", tech="PostgreSQL", parent="d-db")
el("i-tel", "infrastructureNode", "Collector and Prometheus", "One OpenTelemetry Collector takes every instance's push "
   "and one Prometheus scrapes it; a Prometheus can scrape each instance instead. Each series carries its "
   "instance label. The fleet view is a query: counters and histogram buckets summed over the label, "
   "high-water marks by maximum, ratios computed from the summed counts.", tech="Prometheus, OpenTelemetry Collector", parent="d-ops")
for k in (1, 2, 3):
    rel("x%d" % k, "i-spread", "i-gw%d" % k, "About a third of the client connections", "Postgres wire protocol, TCP")
for k in (1, 2, 3):
    rel("x%d" % (k + 3), "i-gw%d" % k, "i-pg", "At most budget / 3 pooled connections; dials at most rate / 3", "Postgres wire protocol, TCP")
for k in (1, 2, 3):
    rel("x%d" % (k + 6), "i-tel", "i-gw%d" % k, "Takes this instance's pushed snapshots, or scrapes its /metrics", "OTLP/HTTP JSON push, or HTTP admin port")


# --------------------------------------------------------------------------- diagrams
def diagram(id, kind, title, file, shows, intro, nodes, rels, scope=None, parent=None, direction="TB",
            detail=None, boundary=None, groups=None, env=None):
    D.append(dict(id=id, kind=kind, title=title, file=file, shows=shows, intro=intro, nodes=nodes, rels=rels,
                  scope=scope, parent=parent, direction=direction, detail=detail or {}, boundary=boundary,
                  groups=groups, env=env))


diagram("context", "context", "System context", "01-system-context", scope="gw",
        shows="mini-gateway, its clients, its operator, the one Postgres behind it, the readers of its metrics, and its one external library",
        intro="Clients speak the Postgres wire protocol to mini-gateway as if it were the database. The proxy holds the "
              "only connections to Postgres. Metrics leave through exporters; nothing inside the proxy depends on who reads them.",
        nodes=["app", "operator", "developer", "gw", "pg", "telemetry", "pgproto3"],
        rels=["r-app-gw", "r-op-gw", "r-dev-gw", "r-gw-pg", "r-tel-gw", "r-gw-tel", "r-gw-lib"],
        detail={"gw": "container"})

diagram("container", "container", "Containers: the request path", "02-container-request-path", scope="gw", parent="context",
        shows="The Go packages inside one mini-gateway process and how a request passes through them",
        intro="Containers are Go packages inside one process. The shell does all socket I/O and makes no decisions. The "
              "engine is one single-threaded state machine that calls the wire layer and the four pure cores. "
              "Observability hangs off the side: the engine publishes snapshots, and the admin listener serves them.",
        nodes=["app", "operator", "c-shell", "c-engine", "c-pgwire", "c-adm", "c-coal", "c-pool", "c-retry",
               "c-obs", "c-config", "pg", "telemetry"],
        rels=["c%d" % i for i in range(1, 20) if i != 8], boundary="mini-gateway process",
        detail={"c-engine": "component-engine", "c-pgwire": "component-wire", "c-adm": "component-admission",
                "c-pool": "component-pool", "c-coal": "component-coalescer",
                "c-retry": "component-retry", "c-obs": "component-observability"})

diagram("container-seams", "container", "Containers: drivers and seams", "03-container-drivers-and-seams", scope="gw", parent="context",
        shows="Who drives the engine (the shell or the simulator), where the Postgres codec boundary is, the work vocabulary the cores are written against, and the operator tools that drive a running gateway",
        intro="This diagram shows the verdict on the backend interface: there is no generic backend interface. Instead, "
              "there are three seams. The first is the engine's byte transport, which the shell implements over TCP "
              "and the engine's test package proxysim implements on the simulator. The second is the wire layer, the "
              "only product package allowed to import pgproto3. The third is the work vocabulary, the only thing the "
              "cores see. A second protocol would be a sibling of the wire layer producing the same vocabulary. "
              "Chunk 6a added the tools that drive the running binary from outside: the client mgctl, the load "
              "generator, and the dev stack, whose run targets start a gateway, a Postgres and a Prometheus. "
              "Chunk 15 added the Collector and its Prometheus to the dev stack, and the gateway's push to it. "
              "Chunk 14 completed the load generator and added the benchmark driver; both are test code "
              "and are drawn inside the end-to-end suite.",
        nodes=["developer", "operator", "c-sim", "c-e2e", "c-mgctl", "c-dev", "c-shell", "c-engine", "c-pgwire", "c-work",
               "c-adm", "c-pool", "c-coal", "c-retry", "c-config", "pgproto3", "pg", "prom", "otelcol"],
        rels=["c3", "s1", "c4", "s2", "s3", "s18", "s4", "s5", "s6", "s8", "s9", "s10", "s17", "s11", "s12", "s13", "s14", "s15", "c10", "s16",
              "g1", "g2", "g3", "g4", "g5", "g6", "g7", "d1", "d2", "d3", "d4", "d5", "d6", "d7", "d8", "o20"],
        boundary="mini-gateway repository",
        detail={"c-sim": "component-simulator", "c-engine": "component-engine", "c-pgwire": "component-wire"})

diagram("deployment", "deployment", "Deployment: three instances, one database", "04-deployment-fleet", parent="container",
        shows="The supported multi-instance deployment: static fleet config, per-instance enforcement, no run-time coordination",
        intro="Each instance enforces its own limits. The config declares the instance count and divides the fleet "
              "budgets. The table in PLAN.md section 8.2 lists what multiplies, weakens, or survives at N instances. "
              "Chunk 13 measured each row in three-instance scenarios, on the simulator and with three real "
              "processes; the numbers are in docs/fleet-guarantees.md, which is generated from those runs. "
              "Chunk 15's chain check ran three instances pushing to one Collector and held Prometheus's "
              "fleet totals against the fleet merge. "
              "Nothing is coordinated at run time, so no arrow joins two instances.",
        nodes=["d-clients", "i-spread", "d-tier", "i-gw1", "i-gw2", "i-gw3", "d-db", "i-pg", "d-ops", "i-tel"],
        rels=["x%d" % i for i in range(1, 10)], env=ENV, direction="LR",
        groups=[("d-clients", ["i-spread"]), ("d-tier", ["i-gw1", "i-gw2", "i-gw3"]), ("d-db", ["i-pg"]), ("d-ops", ["i-tel"])])


def component_diagram(id, title, file, scope, shows, intro, extra_nodes, rels):
    own = [e["id"] for e in E.values() if e["kind"] == "component" and e.get("parentId") == scope]
    diagram(id, "component", title, file, scope=scope, parent="container", shows=shows, intro=intro,
            nodes=own + extra_nodes, rels=rels, boundary=E[scope]["name"])


component_diagram("component-engine", "Components: engine", "05-component-engine", "c-engine",
                  "internal/proxy: the transport seam, its simulator driver and the simulator fleet, the two connection tables, the request pipeline and its stage seams, the pool core adapter, the admission queue adapter, the limit and gate adapter, the retry adapter, the coalescer adapter, the lease end with its reset, the reply relay, the failure classifier, deadlines, the drain controller, the snapshot",
                  "The engine is where the seams meet. Below it, the transport seam has two implementations. Above it, "
                  "the pipeline calls each core through a small stage interface, so a core can be replaced by a "
                  "pass-through. That is how each scenario's ablation run is made. Chunk 6 built the walking skeleton: "
                  "the whole path of a request, with a stand-in at every stage whose core is not built yet. Chunk 7 "
                  "put the pool core behind the pool, breaker and release seams, through the pool core adapter, "
                  "and chunk 8 the admission queues behind the queue seam, through the admission queue adapter. "
                  "Where the two meet, a request waits in one place, its tenant's queue, and a breaker that opens "
                  "refuses the queue through the admission queues. Chunk 9 installed the fair dispatcher on those "
                  "queues: the engine reports every lease start and end to it, and tells the pool only the demand "
                  "the dispatcher would release. Chunk 12 put the retry policy behind the retry seam, through the "
                  "retry adapter: a granted retry goes back to its tenant's queue holding no connection, so "
                  "the fair dispatcher and the pool treat it as any waiting request. Chunk 11 put the flight table "
                  "behind the coalescer seam, through the coalescer adapter: a follower waits on its flight "
                  "and holds no queue place and no connection, and only the flight's owner is queued, so the "
                  "queue, the dispatcher, the pool and the retry policy see one request per shared read. Chunk 10 "
                  "put the rate gate's core behind the rate gate seam and attached the adaptive limit to the "
                  "dispatcher, through the limit and gate adapter: every forwarded statement is reported to "
                  "the limit with exactly one outcome, so a shared read is one sample and a retry is a second "
                  "statement. Chunk 13 built the drain controller, the last part: one draining event refuses new "
                  "work, lets accepted work finish inside a bound, and then closes every client and "
                  "connection. It also built the simulator fleet, which runs three of these engines on one "
                  "simulator against one fake Postgres. Nothing connects the engines: each has only its own "
                  "share of the fleet's budgets, set in its config before it starts.",
                  ["n-shell", "n-sim", "n-pgwire", "n-adm", "n-coal", "n-pool", "n-retry", "n-obs", "n-work"],
                  ["e%d" % i for i in (1, 2, 22, 3, 4, 5, 6, 7, 27, 23, 8, 31, 30, 32, 33, 41, 42, 9, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 60, 61, 62, 63, 64, 65, 66, 10, 34, 35, 36, 37, 38, 39, 40, 12, 43, 44, 45, 46, 47, 48, 13, 14, 15, 24, 25, 26, 29, 16, 17, 28, 18, 19, 67, 68, 69, 70, 71, 72, 73, 20, 21)])
component_diagram("component-wire", "Components: wire layer", "06-component-wire-layer", "c-pgwire",
                  "internal/pgwire: our framer and message coding, both session machines, SCRAM, the two trackers, the wire snapshot, the SQL lexer, the classifier with its courtesy reject list, the safe-shape recogniser, the error contract and reply builders, the test proxies and their scenarios; planned: the pgproto3 codec boundary",
                  "pgproto3 provides message structs and nothing else. The framer, session machines, SCRAM, "
                  "transaction tracking, classification, and error mapping are ours. Everything here is a pure state "
                  "machine or a pure function. Chunk 4 built the sessions, and chunk 5 built the classifier and the "
                  "contracts. Because a connection is reset before another tenant can get it (after every lease by "
                  "default), session safety does not "
                  "depend on reading SQL, so the reject list is a courtesy. A recogniser that does not use the lexer "
                  "decides what may be shared. The machines, trackers, and reply builders code their messages "
                  "by hand, so no file in the package imports pgproto3 and the codec boundary has no caller yet. Since "
                  "chunk 6 the engine drives this code. The two test proxies remain as the wire layer's own scenarios "
                  "in the simulator, between simulated clients and the fake Postgres.",
                  ["n-engine", "n-work", "n-sim", "pgproto3", "pg"],
                  ["w%d" % i for i in (1, 2, 3, 17, 4, 5, 53, 54, 55, 18, 19, 20, 21, 22, 23, 24, 25, 26, 12, 13, 27, 28, 29, 30,
                                         9, 10, 11, 14, 40, 41, 15, 42, 43, 16, 31, 32, 37, 38, 39, 33, 34, 35, 36,
                                         44, 45, 52, 46, 47, 48, 49, 50, 51)])
component_diagram("component-admission", "Components: admission", "07-component-admission", "c-adm",
                  "internal/admission: the rate gate, per-tenant queues, both CoDel modes behind one interface, the dispatcher, the adaptive limit",
                  "Decisions run in order: gate, then queue, then dispatch under the limit. The two queue rules are "
                  "equal, selectable implementations of one interface. Two control loops read two different signals: "
                  "the queue rule reads queue wait, and the adaptive limit reads database round-trip time. Chunk 8 "
                  "built the queues, both rules, the comparison arms, and the seam the dispatcher plugs into. Chunk 9 "
                  "built the fair dispatcher: shares by weight, a tenant below its share first, round robin, and "
                  "leases counted per tenant. Chunk 10 built the adaptive limit, which moves the limit the "
                  "dispatcher enforces between a floor and the pool size, and the rate gate, which is off "
                  "unless a rate is configured and keeps its own per-tenant state. "
                  "The core takes a tenant as a string and a request as an integer id, so "
                  "nothing in it imports the work vocabulary yet.",
                  ["n-engine", "n-work", "n-obs"], ["a%d" % i for i in range(1, 17) if i != 13])
component_diagram("component-pool", "Components: pool", "08-component-pool", "c-pool",
                  "internal/pool: the hard cap, the creation limiter, leases with their release policies, the check before reuse, the breaker, the dirty-connection table, the reaper, cancels, the drain switch, the snapshot",
                  "A request never waits inside the pool: a checkout either lends a connection or is refused, and "
                  "the request stays in the engine's queue. The pool enforces the cap, controls the creation rate, "
                  "and lends a connection only when it is idle, clean, and not in doubt. Chunk 7 built all of it "
                  "as one deterministic state machine, the type Pool; the components drawn here are its parts, not "
                  "separate types. It does no I/O: the engine performs the actions it returns and reports each "
                  "result, and one engine timer wakes it at its next deadline. Chunk 13 added the "
                  "drain switch: a draining pool keeps no idle connection once nothing waits.",
                  ["n-engine", "n-work", "n-obs"],
                  ["p%d" % i for i in (1, 2, 3, 4, 5, 17, 19, 20, 21, 6, 13, 7, 8, 9, 16, 10, 14, 15, 11, 22, 23, 12, 18)])
component_diagram("component-coalescer", "Components: coalescer", "09-component-coalescer", "c-coal",
                  "internal/coalesce: the join rule, the flight table, waiters, the flight's own deadline, the shared reply's accounting, the do-not-share list, the notice queue, the snapshot",
                  "Followers take no queue slot and no connection. The owner of a flight passes through admission "
                  "like any request. Chunk 11 built all of it as one deterministic state machine, the type Table; "
                  "the components drawn here are its parts, not separate types. It does no I/O and holds no reply "
                  "bytes: the engine stores the reply, reports each step and acts on the notices the core queues "
                  "(the coalescer adapter on the engine diagram), and one engine timer wakes it at its next "
                  "deadline. Three cases are outside the one-read-per-key rule, each counted: a cancelled read "
                  "still finishing on the database, a key on the do-not-share list, and a new key at a full "
                  "table. Flights are per instance, so N instances can run N reads of one hot key.",
                  ["n-engine", "n-work", "n-obs"],
                  ["f%d" % i for i in (1, 2, 3, 4, 18, 16, 14, 5, 6, 7, 13, 12, 8, 9, 10, 15, 19, 11, 17)])
component_diagram("component-retry", "Components: retry policy", "10-component-retry", "c-retry",
                  "internal/retry: the policy interface, its two policies, the budget, the snapshot, and the test-only retry-everything policy",
                  "The default policy is Off. A failure after anything reached the database, or inside a "
                  "transaction, is never retried under either policy. Chunk 12 built all of it as one "
                  "deterministic core: it does no I/O and keeps no clock, and the engine tells it of each first "
                  "attempt and asks it about each failed statement. Where a granted retry waits, and what it "
                  "holds while it waits, is the engine's part (the retry adapter on the engine diagram). The "
                  "floor is divided by fleet.instances in the config; the cap is per instance.",
                  ["n-engine", "n-work", "n-obs", "n-e2e"], ["t%d" % i for i in range(1, 11)])
component_diagram("component-simulator", "Components: simulator harness", "11-component-simulator", "c-sim",
                  "internal/sim and its sub-packages, internal/testclient and internal/randdist: the loop, the clock, simulated byte streams, the simulated TLS handshake, the fake Postgres, simulated clients, the test client, the scenario world with its baselines and fidelity runner, faults and the shrinker, the trace, invariants and the quiesce check, replay, the toy protocol",
                  "The harness owns the world around the engine. The engine's own test package, proxysim, implements "
                  "the transport seam on simulated streams, so the engine under test is the same engine that ships. "
                  "Several engines run on one loop: the three-instance scenarios of chunk 13 are made that way, by the "
                  "simulator fleet in proxysim (drawn on the engine diagram), with no change to any package here. The "
                  "kernel came first (chunk 1) and is proved on a toy echo protocol. Chunk 2 added the world the proxy "
                  "stands in: the fake Postgres, the simulated clients, and scenarios that run the clients straight at "
                  "the fake. Chunk 4 added SCRAM login, plus the TLS request, answer, and simulated handshake, to both "
                  "the fake and the clients. Chunk 6 placed the engine between the clients and the fake without "
                  "changing the simulator packages themselves. The direct baselines serve as the control arms.",
                  ["developer", "n-engine", "n-e2e", "n-pgwire", "pgproto3", "pg"], ["m%d" % i for i in range(1, 53) if i != 31])
component_diagram("component-observability", "Components: observability", "12-component-observability", "c-obs",
                  "internal/obs: the one raw export (snapshots), the metric registry, the collector, the adapter interface and its five adapters, and where each output goes: the CSV flush read by tests, DuckDB, the story report and the benchmark report, and OTLP to a Collector to Prometheus, with the chain check that compares the two ends",
                  "The hard rule is one common raw export, then the collector interface, then adapters. Components "
                  "fill plain structs, the collector assembles them, and every output form is an adapter that reads "
                  "only what the collector publishes. No component knows about CSV, DuckDB, OTel, or Prometheus, and "
                  "adding an adapter touches no component. Two paths leave the process. On the testing path, the CSV "
                  "flush adapter writes files that tests and DuckDB read with nothing else running. On the production "
                  "path, the OTLP adapter queues snapshots and the shell's runner pushes them to an OpenTelemetry Collector, which Prometheus scrapes. DuckDB is an "
                  "analysis tool over files, never a dependency of the proxy. Chunk 3 built this spine before the "
                  "proxy's components, starting with sources for the simulator's kernel, network, fake Postgres, and "
                  "workload. Later chunks added the wire layer's snapshot (chunk 4, the first product source), the "
                  "classifier's and reply builders' counters (chunk 5), and the engine with its shell (chunk 6). In "
                  "the real process, the shell creates the collector and publishes; in the simulator, the scenario "
                  "flush harness does. Chunk 6a added the story report over the flushed files, the load "
                  "generator's own source, and a Prometheus in the dev stack that scrapes /metrics directly. "
                  "Chunk 7 added the pool source and its health rule for the breaker. "
                  "Chunk 8 added the admission source, the gateway's first with per-tenant rows, its health rule for "
                  "shedding, and the head-to-head table. Chunk 9 added the fairness metrics to the admission source. "
                  "Chunk 12 added the retry source and the engine's retry metrics. Chunk 11 added the coalescer "
                  "source, with hits per tenant, the engine's coalesce metrics, and a health rule that is always ok. "
                  "Chunk 10 added the limit and gate metrics to the admission source and the health rule for "
                  "the limit at its floor. Chunk 13 added the fleet settings source, the engine's drain "
                  "metrics, and the health rule for draining. It also gave the scenario flush harness a "
                  "fleet run: one collector per instance, one run directory, and SQL sums over the "
                  "instance column checked against the fleet merge. Chunk 14 added the process source, "
                  "which is a package of the shell and is drawn here beside it, its health rule for file "
                  "descriptors, and the benchmark report over the flushed files of a campaign. Chunk 15, the last "
                  "build chunk, added the OTLP adapter in two parts: a deterministic core here, and a runner "
                  "that does the HTTP, which is a package of the shell and is drawn beside it. It changed no "
                  "component. The chain check compares what Prometheus holds at the end of the production path "
                  "with the flushed files of the same run.",
                  ["h-procsrc", "h-otlphttp", "n-engine", "n-shell", "n-config", "n-e2e", "n-mgctl", "n-sim", "n-pgwire", "n-adm", "n-pool", "n-retry", "n-coal", "csvfiles", "duckdb", "otelcol", "prom"],
                  ["o%d" % i for i in (1, 2, 25, 26, 27, 3, 24, 28, 29, 4, 15, 8, 9, 10, 11, 12, 31, 32, 5, 6, 7, 16, 18, 17, 19,
                                         13, 20, 21, 14, 33, 22, 23, 50, 51, 34, 35, 52, 53, 57, 58, 61, 62, 63, 64, 65, 66, 68, 37, 54, 59, 67, 38, 39, 40, 41, 42, 55, 56, 60, 69, 43, 44, 45, 46, 47, 48, 70, 71, 72, 73, 74, 75, 76, 77, 78, 79, 83, 84, 85, 86, 87, 88, 89, 90, 91, 92, 93, 94, 95, 96, 97, 98, 99, 100, 101, 102, 103, 104, 105, 106, 107, 109, 110, 111, 112, 113, 114, 115, 116, 80, 81, 82)])


# --------------------------------------------------------------------------- output
def landed(chunk):
    """True for a chunk that has landed: a whole number up to LANDED or in ALSO_LANDED, or a lettered name such as "6a"."""
    if isinstance(chunk, int) and not isinstance(chunk, bool):
        return 0 <= chunk <= LANDED or chunk in ALSO_LANDED
    m = re.fullmatch(r"(\d+)([a-z])", chunk) if isinstance(chunk, str) else None
    return bool(m) and (int(m.group(1)) < LANDED or (int(m.group(1)) == LANDED and m.group(2) <= LANDED_LETTER))


def apply_built():
    """Turns the AS BUILT block into statuses and plannedNotes. Fails on a claim that cannot be right."""
    assert not set(BUILT) & set(PARTIAL), sorted(set(BUILT) & set(PARTIAL))
    for i in list(BUILT) + list(PARTIAL):
        assert i in E, "AS BUILT names an unknown element: %s" % i
        assert "neighbour" not in E[i]["tags"], "list the container, not its twin: %s" % i
    for i, chunk in BUILT.items():
        assert landed(chunk), "BUILT[%s] is not a landed chunk" % i
        E[i]["status"] = "existing"
    for i, note in PARTIAL.items():
        E[i]["plannedNotes"] = [note]
    for i, e in E.items():
        if e["kind"] == "component" and i in BUILT:
            assert e["parentId"] in BUILT or e["parentId"] in PARTIAL, \
                "%s is built, so its container %s must be in BUILT or PARTIAL" % (i, e["parentId"])
        if e["kind"] == "container" and i in BUILT:
            missing = [c for c, x in E.items() if x["kind"] == "component" and x.get("parentId") == i and c not in BUILT]
            assert not missing, "%s is in BUILT but these components are not: %s" % (i, missing)
    for i, e in E.items():
        if "neighbour" in e["tags"]:
            real = E["c-" + i[2:]]
            e["status"], e["plannedNotes"] = real["status"], list(real["plannedNotes"])
    for i, v in REL_BUILT.items():
        assert i in R, "REL_BUILT names an unknown relationship: %s" % i
        assert v is None or landed(v), "REL_BUILT[%s] is not a landed chunk" % i
    for i, r in R.items():
        built = REL_BUILT[i] is not None if i in REL_BUILT else built_el(r["sourceId"]) and built_el(r["targetId"])
        r["status"] = "existing" if built else "planned"


def built_el(i):
    return E[i]["status"] == "existing"


def built_rel(i):
    return R[i]["status"] == "existing"


def built_line():
    if LANDED == 0:
        return "Built so far: chunk 0, which built no part of these diagrams. Dashed parts are planned."
    if not ALSO_LANDED:
        return "Built so far: chunks 0–%s. Dashed parts are planned." % LANDED_NAME

    def names(chunks):
        t = ["%d" % c for c in chunks]
        return ("chunk " if len(t) == 1 else "chunks ") + (t[0] if len(t) == 1 else ", ".join(t[:-1]) + " and " + t[-1])
    missing = [c for c in range(LANDED + 1, ALSO_LANDED[-1]) if c not in ALSO_LANDED]
    return "Built so far: chunks 0–%s and %s (%s %s not landed yet). Dashed parts are planned." % (
        LANDED_NAME, names(ALSO_LANDED), names(missing), "has" if len(missing) == 1 else "have")


def counts(d):
    return (sum(built_el(n) for n in d["nodes"]), len(d["nodes"]),
            sum(built_rel(r) for r in d["rels"]), len(d["rels"]))


def diagram_status(d):
    be, ne, br, nr = counts(d)
    if be + br == 0:
        return "planned"
    return "existing" if (be, br) == (ne, nr) else "mixed"


def legend(kind, node_ids):
    entries = []
    kinds = {E[n]["kind"] for n in node_ids}
    ext = any("external" in E[n]["tags"] for n in node_ids)
    if "person" in kinds:
        entries.append({"id": "person", "label": "Person or client", "description": "A user or client of the system",
                        "swatch": {"shape": "person", "tone": "default", "stroke": "solid"}})
    if kind == "context":
        entries.append({"id": "accent", "label": "System in focus", "description": "The scope of this view",
                        "swatch": {"shape": "box", "tone": "accent", "stroke": "solid"}})
    if kind == "deployment":
        entries.append({"id": "boundary", "label": "Deployment node", "description": "A host or group of hosts",
                        "swatch": {"shape": "boundary", "tone": "default", "stroke": "solid"}})
    if ext:
        entries.append({"id": "external", "label": "External or neighbouring element",
                        "description": "Outside the scope of this view",
                        "swatch": {"shape": "box", "tone": "external", "stroke": "solid"}})
    entries.append({"id": "built", "label": "Built", "description": "Solid outline: exists in the code",
                    "swatch": {"shape": "box", "tone": "default", "stroke": "solid"}})
    entries.append({"id": "planned", "label": "Planned", "description": "Dashed outline: target architecture, not built yet",
                    "swatch": {"shape": "box", "tone": "default", "stroke": "dashed"}})
    entries.append({"id": "edge", "label": "Relationship, built", "description": "Solid line. The arrow points to the supplier",
                    "swatch": {"shape": "line", "tone": "default", "stroke": "solid", "arrow": "forward"}})
    entries.append({"id": "edge-planned", "label": "Relationship, planned", "description": "Dashed line. The arrow points to the supplier",
                    "swatch": {"shape": "line", "tone": "default", "stroke": "dashed", "arrow": "forward"}})
    return {"title": "Key", "entries": entries}


def model():
    diagrams = []
    for d in D:
        nodes = []
        for n in d["nodes"]:
            node = {"elementId": n}
            if n in d["detail"]:
                node["detail"] = {"diagramId": d["detail"][n]}
            nodes.append(node)
        dj = {"id": d["id"], "kind": d["kind"], "title": d["title"], "status": diagram_status(d), "nodes": nodes,
              "edges": [{"relationshipId": r} for r in d["rels"]], "legend": legend(d["kind"], d["nodes"]),
              "docIds": [], "sourceIds": SRC, "layout": {"mode": "auto", "direction": d["direction"]}}
        if d["scope"]:
            dj["scopeId"] = d["scope"]
        if d["parent"]:
            dj["parent"] = {"diagramId": d["parent"]}
        if d["env"]:
            dj["environment"] = d["env"]
        diagrams.append(dj)
    return {"schemaVersion": 1, "id": "mini-gateway", "title": "mini-gateway — target architecture",
            "revision": REVISION, "defaultDiagramId": "context",
            "model": {"elements": list(E.values()), "relationships": list(R.values())},
            "diagrams": diagrams, "documents": [],
            "sources": [{"id": "plan", "title": "mini-gateway PLAN.md (approved 2026-11-24)",
                         "url": "https://github.com/nickstrad/mini-gateway/blob/main/PLAN.md",
                         "notes": "Target architecture. " + built_line() + " Status existing means the element is in the "
                                  "code; status planned means it is not, or not all of it (see its plannedNotes)."}]}


def mid(x):
    return re.sub(r"[^A-Za-z0-9]", "_", x).upper()


def mlabel(e):
    name = e["name"].replace('"', "'")
    sub = ""
    m = re.match(r"((?:cmd|internal|test)/[\w/.-]+)", e["description"])
    if m and e["kind"] == "container":
        sub = "<br/>" + m.group(1).rstrip(".")
    return name + sub


def mnode(n):
    e = E[n]
    lab = mlabel(e)
    cls = ":::built" if built_el(n) else ":::planned"
    if e["kind"] == "person":
        return '%s(["%s"])%s' % (mid(n), lab, cls)
    if n == "pg" or n == "i-pg":
        return '%s[("%s")]%s' % (mid(n), lab, cls)
    if "external" in e["tags"] and "neighbour" not in e["tags"] and e["kind"] != "component":
        return '%s[["%s"]]%s' % (mid(n), lab, cls)
    return '%s["%s"]%s' % (mid(n), lab, cls)


DASH = "stroke-dasharray:6 4"


def mermaid(d):
    out = ["flowchart %s" % d["direction"]]
    inside = []
    dashed_groups = []
    if d["kind"] == "deployment":
        grouped = set()
        for g, members in d["groups"]:
            out.append('  subgraph %s["%s"]' % (mid(g), E[g]["name"]))
            for m in members:
                out.append("    " + mnode(m))
                grouped.add(m)
            out.append("  end")
            if not built_el(g):
                dashed_groups.append(mid(g))
    else:
        for n in d["nodes"]:
            e = E[n]
            if d["boundary"] and e.get("parentId") in (d["scope"],) and "neighbour" not in e["tags"]:
                inside.append(n)
        for n in d["nodes"]:
            if n not in inside:
                out.append("  " + mnode(n))
        if inside:
            out.append('  subgraph SCOPE["%s"]' % d["boundary"])
            for n in inside:
                out.append("    " + mnode(n))
            out.append("  end")
            if not built_el(d["scope"]):
                dashed_groups.append("SCOPE")
    for i, r in enumerate(d["rels"], 1):
        x = R[r]
        arrow = "-->" if built_rel(r) else "-.->"
        label = "%d implements" % i if r in IMPL else "%d" % i
        out.append("  %s %s|%s| %s" % (mid(x["sourceId"]), arrow, label, mid(x["targetId"])))
    out.append('  subgraph KEY["Key"]')
    out.append('    KEY_BUILT["Built"]:::built')
    out.append('    KEY_PLANNED["Planned"]:::planned')
    out.append("  end")
    out.append("  classDef built fill:#d9ecd9,stroke:#2e6b34,stroke-width:2px,color:#1c1e21")
    out.append("  classDef planned stroke-width:1px,%s" % DASH)
    for g in dashed_groups:
        out.append("  style %s %s" % (g, DASH))
    return "\n".join(out) + "\n"


LEVEL = {"context": "Level 1 — System context", "container": "Level 2 — Containers",
         "component": "Level 3 — Components", "deployment": "Deployment"}


def page(d, n):
    mm = mermaid(d)
    (HERE / "diagrams").mkdir(exist_ok=True)
    (HERE / "diagrams" / (d["file"] + ".mmd")).write_text(mm)
    L = ["# C4 %s: %s" % (LEVEL[d["kind"]].split(" — ")[0] if d["kind"] != "deployment" else "Deployment", d["title"]), ""]
    be, ne, br, nr = counts(d)
    L += ["**%s** In this diagram %d of %d elements and %d of %d relationships are built. Model: diagram `%s` in "
          "[model.json](model.json). Source of this page: [gen.py](gen.py)." % (built_line(), be, ne, br, nr, d["id"]),
          "", d["intro"], ""]
    key = "A solid box or arrow is built; a dashed one is planned. An arrow points to the supplier."
    if any(r in IMPL for r in d["rels"]):
        key += " An arrow marked \"implements\" means the source implements the target's interface; every other arrow means \"uses\"."
    L += [key, ""]
    L += ["```mermaid", mm.rstrip("\n"), "```", ""]
    L += ["## Elements", "", "| Element | Kind | Status | What it is |", "| --- | --- | --- | --- |"]
    for nid in d["nodes"]:
        e = E[nid]
        kind = e["kind"]
        if "neighbour" in e["tags"]:
            kind = "neighbouring container"
            desc = E["c-" + nid[2:]]["description"]
        else:
            desc = e["description"]
            if "external" in e["tags"] and kind == "component":
                kind += " of the neighbouring container " + E[e["parentId"]]["name"]
            elif "external" in e["tags"]:
                kind += ", external"
            if "test" in e["tags"]:
                kind += ", test code"
        real = "c-" + nid[2:] if "neighbour" in e["tags"] else nid
        status = "built (chunk %s)" % BUILT[real] if real in BUILT else "planned"
        if e["plannedNotes"]:
            desc += " **So far:** " + " ".join(e["plannedNotes"])
        L.append("| %s | %s | %s | %s |" % (e["name"], kind, status, desc.replace("|", "\\|")))
    L += ["", "## Relationships", "", "| # | From | To | Status | What | How |", "| --- | --- | --- | --- | --- | --- |"]
    for i, r in enumerate(d["rels"], 1):
        x = R[r]
        L.append("| %d | %s | %s | %s | %s | %s |" % (i, E[x["sourceId"]]["name"], E[x["targetId"]]["name"],
                                                     "built" if built_rel(r) else "planned",
                                                     x["label"].replace("|", "\\|"), x.get("technology", "")))
    L.append("")
    (HERE / (d["file"] + ".md")).write_text("\n".join(L))


def main():
    apply_built()
    for d in D:
        for n in d["nodes"]:
            assert n in E, (d["id"], n)
        ids = set(d["nodes"])
        for r in d["rels"]:
            assert R[r]["sourceId"] in ids and R[r]["targetId"] in ids, (d["id"], r)
    used = {r for d in D for r in d["rels"]}
    assert used == set(R), sorted(set(R) - used)
    (HERE / "model.json").write_text(json.dumps(model(), indent=1, ensure_ascii=False) + "\n")
    rows = ["**%s** The Built column counts the elements of each diagram that exist in the code." % built_line(), "",
            "| # | Level | File | Built | Shows |", "| --- | --- | --- | --- | --- |"]
    for n, d in enumerate(D, 1):
        page(d, n)
        rows.append("| %d | %s | [%s.md](%s.md) | %d of %d | %s |" % (n, LEVEL[d["kind"]].split(" — ")[-1], d["file"], d["file"],
                                                                 counts(d)[0], counts(d)[1], d["shows"]))
    readme = HERE / "README.md"
    text = readme.read_text()
    a, b = "<!-- diagram-table:start -->", "<!-- diagram-table:end -->"
    text = text[:text.index(a) + len(a)] + "\n" + "\n".join(rows) + "\n" + text[text.index(b):]
    readme.write_text(text)
    print("%d elements (%d built), %d relationships (%d built), %d diagrams; %s"
          % (len(E), sum(built_el(i) for i in E), len(R), sum(built_rel(i) for i in R), len(D), built_line()))


if __name__ == "__main__":
    main()
