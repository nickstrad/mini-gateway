package proxy_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/coalesce"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/retry/retrytest"
)

var errorOnly = pgwire.AppendErrorResponse(nil, "ERROR", "42P01", "relation does not exist")

var bigRow = message(pgwire.MsgDataRow, append([]byte{0, 1, 0, 0, 0x10, 0}, bytes.Repeat([]byte("x"), 0x1000)...))

func retryEverything(c *proxy.Config) { c.Seams.Retry = proxy.NewRetryCore(retrytest.NewEverything()) }

func writtenOn(a []proxy.Action, sql string) (proxy.ConnID, bool) {
	for _, x := range a {
		if x.Kind == proxy.ActDBWrite && bytes.Contains(x.Data, query(sql)) {
			return x.Conn, true
		}
	}
	return 0, false
}

func (r *limitJoin) slowCleanRetry(t *testing.T, before admission.LimitSnapshot, on proxy.ConnID, finish []byte) {
	t.Helper()
	if s := r.e.Snapshot(); s.RetryAsked != 1 {
		t.Fatalf("premise: the retry was not granted: %d asked", s.RetryAsked)
	}
	mid := limitDelta(before, r.limitBooks())
	if mid.ConnLost != 1 || mid.Sent != 2 || mid.NotSignal[admission.NotSignalErrorReply] != 0 {
		t.Fatalf("premise: the first attempt did not end as one lost connection: %+v", mid)
	}
	r.now += proxy.Instant(limitThreshold + 10*time.Millisecond)
	r.reply(on, finish)
	d := limitDelta(before, r.limitBooks())
	if d.SamplesOver != 1 || d.SamplesUnder != 0 || d.NotSignal[admission.NotSignalErrorReply] != 0 || d.Decreases[admission.CauseLatency] != 1 {
		t.Fatalf("the second attempt's slow clean reply: %d over, %d under, %d error replies, %d latency decreases",
			d.SamplesOver, d.SamplesUnder, d.NotSignal[admission.NotSignalErrorReply], d.Decreases[admission.CauseLatency])
	}
}

// TestJoinLimitAnErrorSeenByAStoringFlightBeforeARefusalDoesNotMarkItsRetry
// proves forward clears req.errored so a storing flight that saw ErrorResponse
// before a zero-byte refusal reports its slow clean retry as CauseLatency.
func TestJoinLimitAnErrorSeenByAStoringFlightBeforeARefusalDoesNotMarkItsRetry(t *testing.T) {
	for _, join := range joinModes {
		t.Run(join.String(), func(t *testing.T) {
			r := limitJoinRig(t, 4, join, nil)
			before := r.limitBooks()
			r.send(20, 0, sharedRead)
			on := r.takeRead()
			r.send(21, 1, sharedRead)
			if r.e.Snapshot().Coalesced.Value != 1 {
				t.Fatal("premise: the second read did not join the flight")
			}
			r.step(proxy.EvDBData, on, errorOnly, 0)
			if len(r.got[20]) != 0 {
				t.Fatalf("premise: the storing flight relayed %q", r.got[20])
			}
			r.refuse(on)
			r.wait(time.Millisecond)
			r.slowCleanRetry(t, before, r.takeRead(), readReply("v"))
			r.drain()
			r.answered(20, 21)
		})
	}
}

func (r *limitJoin) unshared(t *testing.T) proxy.ConnID {
	t.Helper()
	led := r.e.Snapshot().CoalesceLed
	id, ok := writtenOn(r.send(11, 1, insertSQL), insertSQL)
	if !ok || r.e.Snapshot().CoalesceLed != led {
		t.Fatal("premise: the write was not forwarded as an unshared request")
	}
	r.ack(id)
	return id
}

func (r *limitJoin) refusedRetry(t *testing.T, id proxy.ConnID) proxy.ConnID {
	t.Helper()
	a := r.refuse(id)
	if _, ok := writtenOn(a, insertSQL); !ok {
		a = r.wait(time.Millisecond)
	}
	on, ok := writtenOn(a, insertSQL)
	if !ok {
		t.Fatal("the retry was not forwarded")
	}
	return on
}

// TestJoinLimitAnErrorRelayedBeforeARefusalDoesNotMarkTheRetryOfAnUnsharedRequest
// proves forward clears req.errored for an unshared request retried under a
// permissive retry seam after relaying ErrorResponse.
func TestJoinLimitAnErrorRelayedBeforeARefusalDoesNotMarkTheRetryOfAnUnsharedRequest(t *testing.T) {
	r := limitJoinRig(t, 4, coalesce.JoinStrict, retryEverything)
	before := r.limitBooks()
	id := r.unshared(t)
	r.step(proxy.EvDBData, id, errorOnly, 0)
	if !bytes.Contains(r.got[11], []byte("42P01")) {
		t.Fatal("premise: the error was not relayed")
	}
	r.slowCleanRetry(t, before, r.refusedRetry(t, id), complete("INSERT 0 1", 'I'))
}

// TestJoinLimitAPauseInTheFirstAttemptIsNotSubtractedFromItsRetry proves forward
// clears req.paused so slow-client pause time on attempt 1 is not deducted from
// attempt 2's round-trip sample.
func TestJoinLimitAPauseInTheFirstAttemptIsNotSubtractedFromItsRetry(t *testing.T) {
	r := limitJoinRig(t, 4, coalesce.JoinStrict, retryEverything)
	before := r.limitBooks()
	id := r.unshared(t)
	var a []proxy.Action
	for i := 0; !did(a, proxy.ActDBPause, id); i++ {
		if i > 64 {
			t.Fatal("premise: the database read was not paused for the slow client")
		}
		a = append(a, r.ev(proxy.EvDBData, id, bigRow, 0)...)
	}
	r.now += proxy.Instant(4 * limitThreshold)
	r.auto(a)
	r.slowCleanRetry(t, before, r.refusedRetry(t, id), complete("INSERT 0 1", 'I'))
}
