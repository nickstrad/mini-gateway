package otlp_test

import (
	"errors"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
)

func closeDuringBackoff(t *testing.T, spendTokens bool) (*world, otlp.Action, int) {
	w := stalled(t)
	w.answer = down
	_ = w.publish()
	w.pump(0)
	if spendTokens {
		for i := 0; i < 2*otlp.RetryBurst && w.c.PushStats().Retries < otlp.RetryBurst; i++ {
			a := w.c.Next(w.ck.now)
			if a.Kind != otlp.ActWait {
				t.Fatalf("waiting for the retry: %+v", a)
			}
			w.ck.now = a.Until
			w.pump(0)
		}
	}
	if a := w.c.Next(w.ck.now); a.Kind != otlp.ActWait {
		t.Fatalf("the failed push is not waiting for a retry: %+v", a)
	}
	pushes := len(w.sent)
	w.c.Close(w.ck.now)
	w.check()
	return w, w.c.Next(w.ck.now), pushes
}

// TestCloseNeverRetriesNorWaitsOnABackoff proves that Close drops any queued
// snapshot already attempted and exits immediately without waiting on backoff
// or retry-token timers.
func TestCloseNeverRetriesNorWaitsOnABackoff(t *testing.T) {
	for _, spent := range []bool{false, true} {
		w, a, pushes := closeDuringBackoff(t, spent)
		if a.Kind != otlp.ActExit {
			t.Fatalf("tokens spent %v: after Close the core answers %+v, want exit at once", spent, a)
		}
		if len(w.sent) != pushes {
			t.Fatalf("tokens spent %v: a retry was sent while closing: %v", spent, w.sent)
		}
		if st := w.c.PushStats(); st.Dropped[obs.DropClosed] != 1 || st.QueueDepth != 0 {
			t.Fatalf("tokens spent %v: after close %+v", spent, st)
		}
	}
}

// TestCloseStillSendsTheFreshFinalSnapshotOnce proves that an untried final
// snapshot queued before Close still gets one send attempt even if an earlier
// snapshot failed.
func TestCloseStillSendsTheFreshFinalSnapshotOnce(t *testing.T) {
	w := stalled(t)
	w.answer = down
	_ = w.publish()
	w.pump(0)
	w.c.PushNext()
	_ = w.publish()
	w.c.Close(w.ck.now)
	w.pump(0)
	if len(w.sent) != 2 || w.sent[1] != 1 {
		t.Fatalf("sent %v, want the failed snapshot once and the final one once", w.sent)
	}
	if a := w.c.Next(w.ck.now); a.Kind != otlp.ActExit {
		t.Fatalf("after the final attempt: %+v", a)
	}
	w.check()
}

func byteCapWorld(t *testing.T) (*world, int64) {
	probe := stalled(t)
	_ = probe.publish()
	return stalled(t), int64(len(encodeQueued(probe.c, 0)))
}

func fillPastTheByteCap(t *testing.T) (*world, int64, []obs.PushStats, otlp.Action) {
	w, one := byteCapWorld(t)
	limit := one*2 + one/2
	defer otlp.SetQueueBytesCap(limit)()
	var seen []obs.PushStats
	for i := 0; i < 3; i++ {
		w.c.PushNext()
		_ = w.publish()
	}
	for {
		a := w.c.Next(w.ck.now)
		if a.Kind != otlp.ActEncode {
			return w, limit, seen, a
		}
		w.c.Encoded(a.ID, a.Job.Encode())
		w.check()
		seen = append(seen, w.c.PushStats())
	}
}

// TestTheQueueByteCapDropsTheOldestEncoded proves that exceeding the encoded
// queue byte cap evicts the oldest entry, preserves sequence order, and reports
// ErrDropped on the next Export.
func TestTheQueueByteCapDropsTheOldestEncoded(t *testing.T) {
	w, limit, seen, a := fillPastTheByteCap(t)
	for _, st := range seen {
		if st.QueueBytes > limit {
			t.Fatalf("queue bytes %d above the cap %d", st.QueueBytes, limit)
		}
	}
	st := w.c.PushStats()
	if st.Dropped[obs.DropQueueFull] != 1 || st.QueueDepth+st.InFlight != 2 {
		t.Fatalf("after the byte cap bound: %+v", st)
	}
	if a.Kind != otlp.ActSend || a.Seq != 1 {
		t.Fatalf("first send %+v, want the oldest kept snapshot (Seq 1)", a)
	}
	w.ck.now = int64(time.Second)
	if err := w.publish(); !errors.Is(err, otlp.ErrDropped) {
		t.Fatalf("the next export did not report the byte-cap drop: %v", err)
	}
}

// TestTheNoByteCapPlantPassesTheCap proves that disabling byte-cap eviction
// causes the byte-cap bound to be exceeded.
func TestTheNoByteCapPlantPassesTheCap(t *testing.T) {
	defer otlp.SetPlant("no-byte-cap")()
	_, limit, seen, _ := fillPastTheByteCap(t)
	if last := seen[len(seen)-1]; last.QueueBytes <= limit {
		t.Fatalf("queue bytes %d within the cap %d with the cap removed; the byte-cap test could not fail", last.QueueBytes, limit)
	}
}

// TestAnEncodingOfferedWhileAPushIsInFlightIsRefused proves that Core.Encoded
// ignores payloads offered during an active flight so in-flight plus queued
// bytes cannot exceed MaxQueueBytes.
func TestAnEncodingOfferedWhileAPushIsInFlightIsRefused(t *testing.T) {
	w := stalled(t)
	_ = w.publish()
	_, a := encodeThen(w.c, 0)
	if a.Kind != otlp.ActSend {
		t.Fatal(a)
	}
	w.c.PushNext()
	_ = w.publish()
	w.c.Encoded(a.ID+1, make([]byte, otlp.MaxQueueBytes))
	if st := w.c.PushStats(); st.QueueBytes > otlp.MaxQueueBytes || st.QueueDepth != 1 {
		t.Fatalf("in flight plus waiting: %+v", st)
	}
	_ = w.c.Done(a.ID, 1, otlp.Result{Outcome: otlp.Delivered})
	if n := w.c.Next(1); n.Kind != otlp.ActEncode || n.Seq != 1 {
		t.Fatalf("the refused entry is not encoded after the flight: %+v", n)
	}
	w.check()
}

func staleWorld(t *testing.T) *world {
	w := stalled(t)
	w.seq = 20
	_ = w.publish()
	w.pump(0)
	w.ck.now += int64(time.Second)
	w.seq = 19
	_ = w.publish()
	w.pump(0)
	return w
}

// TestASequenceNotAboveTheLastDeliveredIsNeverSent proves that snapshots with
// sequence numbers at or below the last delivered sequence are dropped as
// superseded instead of being sent.
func TestASequenceNotAboveTheLastDeliveredIsNeverSent(t *testing.T) {
	w := staleWorld(t)
	if len(w.sent) != 1 || w.sent[0] != 20 {
		t.Fatalf("sent %v after delivering 20, want nothing older", w.sent)
	}
	if st := w.c.PushStats(); st.Dropped[obs.DropSuperseded] != 1 {
		t.Fatalf("the stale snapshot is not counted: %+v", st)
	}
}

// TestTheStaleSendPlantSendsAnOlderSequence proves that disabling the sequence
// guard allows an older snapshot to be sent.
func TestTheStaleSendPlantSendsAnOlderSequence(t *testing.T) {
	defer otlp.SetPlant("stale-send")()
	w := staleWorld(t)
	if len(w.sent) != 2 || w.sent[1] != 19 {
		t.Fatalf("sent %v with the plant; the sequence test could not fail", w.sent)
	}
}
