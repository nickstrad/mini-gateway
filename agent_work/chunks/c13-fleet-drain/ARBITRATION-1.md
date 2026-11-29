VERDICT: FAIL

Interim ruling: REVIEW-2 finding 2 is real. The new synctest
TestDrainSecondSignalInterruptsFinalReplyFlush fails before any product change:
"second signal during flush: done=false err=<nil>". A queued SELECT times out,
the engine ends draining, and its unread final reply blocks the shell even after
the stop context is cancelled. This violates decision 6 and PLAN 8.3.

Findings 1 and 3 and the other shutdown paths are under examination. No final
acceptance is implied; this checkpoint preserves the reproduced ruling.
