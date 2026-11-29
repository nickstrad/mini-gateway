VERDICT: FAIL

Interim ruling: REVIEW-2 finding 2 is real. The new synctest
TestDrainSecondSignalInterruptsFinalReplyFlush fails before any product change:
"second signal during flush: done=false err=<nil>". A queued SELECT times out,
the engine ends draining, and its unread final reply blocks the shell even after
the stop context is cancelled. This violates decision 6 and PLAN 8.3.

Findings 1 and 3 and the other shutdown paths are under examination. No final
acceptance is implied; this checkpoint preserves the reproduced ruling.

Checkpoint: finding 1 is also reproduced. TestPoolCoreStopWithCancelCapAndQueuedDemand
uses two transaction clients above a queued client, a FIFO seam and MaxCancels=1.
Both drain-bound and Shutdown branches emit ActDBOpen for connection 4 before
the fix. The randomized test retains the real fair dispatcher and pool core,
now with MaxCancels=1; seed 5 emits db-open at the drain boundary. Removing
only the new coreExec guard also makes seed 5 fail.

Local fixes prepared: suppress non-close pool actions while closing, suppress
database writes and direct lending, stop held-flight promotion, close remaining
database/cancel connections at drain end, stop pumping a closed pool. Closing
includes the actual drain deadline, since due timers execute before tDrain.

Finding 2 is fixed locally, including a further reproduced wait in admin HTTP
Shutdown (TestDrainSecondSignalInterruptsAdminShutdown). RunDrain now carries
the second-signal context through both reply flushing and admin shutdown.
Finding 3 is confirmed by the missing file and its replacement is prepared.
Focused drain/shutdown tests pass. Full acceptance checks remain pending.
