package otlphttp

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/obstest"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
)

func refusedThenOK(n int, req *http.Request) (*http.Response, error) {
	if n == 0 {
		return refused(n, req)
	}
	return ok(n, req)
}

// TestCloseDuringABackoffNeitherRetriesNorWaits proves that Close exits
// immediately in virtual time without issuing retries when a failed snapshot is
// waiting on backoff or token refill.
func TestCloseDuringABackoffNeitherRetriesNorWaits(t *testing.T) {
	for _, name := range []string{"tokens available", "tokens spent"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t, refused, testInterval)
				_ = r.publish()
				time.Sleep(time.Millisecond)
				synctest.Wait()
				if name == "tokens spent" {
					for r.stats().Retries < otlp.RetryBurst {
						time.Sleep(10 * time.Millisecond)
						synctest.Wait()
					}
				}
				n := r.rt.count()
				start := time.Now()
				r.close(context.Background())
				if d := time.Since(start); d != 0 {
					t.Fatalf("close during the backoff wait took %v of virtual time", d)
				}
				if r.rt.count() != n {
					t.Fatalf("%d requests after Close began, want none", r.rt.count()-n)
				}
				if st := r.stats(); st.Dropped[obs.DropClosed] != 1 || st.QueueDepth != 0 || st.InFlight != 0 {
					t.Fatalf("after close: %+v", st)
				}
			})
		})
	}
}

// TestCloseSendsTheFinalSnapshotAfterAFailedOne proves that Close still sends a
// fresh final snapshot once even after an earlier snapshot failed.
func TestCloseSendsTheFinalSnapshotAfterAFailedOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, refusedThenOK, testInterval)
		_ = r.publish()
		time.Sleep(time.Millisecond)
		synctest.Wait()
		r.e.PushNext()
		_ = r.publish()
		r.close(context.Background())
		if r.rt.count() != 2 || r.stats().Delivered != 1 {
			t.Fatalf("requests %d, stats %+v: want the final snapshot delivered once", r.rt.count(), r.stats())
		}
	})
}

func deferredRig(t *testing.T) (*rig, func()) {
	s, reg := obstest.FixtureSnapshot(t)
	r := &rig{t: t, rt: &fakeRT{behave: ok}, reg: reg, s: s}
	e, err := New(Config{Endpoint: "http://collector.test/v1/metrics", Interval: testInterval, Instance: "gw-1", Registry: reg,
		Prom: promtext.Config{}, StartUnixNano: 1, Transport: r.rt})
	if err != nil {
		t.Fatal(err)
	}
	r.e = e
	var run func()
	e.Start(func(f func()) { run = f })
	return r, func() {
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			run()
		}()
	}
}

// TestAClosedStopStartsNoRequest proves that Close with an already-cancelled
// stop context aborts before the runner can start any HTTP request.
func TestAClosedStopStartsNoRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, launch := deferredRig(t)
		_ = r.publish()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.e.Close(ctx); err != nil {
				t.Error(err)
			}
		}()
		synctest.Wait()
		launch()
		wg.Wait()
		r.wg.Wait()
		if n := r.rt.count(); n != 0 {
			t.Fatalf("%d requests with the stop already cancelled", n)
		}
		if st := r.stats(); st.Dropped[obs.DropClosed] != 1 || st.Pushes != 0 {
			t.Fatalf("after close: %+v", st)
		}
	})
}

// TestACancelledStopStartsNoRequestBehindAHangingOne proves that Close with a
// cancelled stop aborts a hanging request immediately and sends no queued snapshot.
func TestACancelledStopStartsNoRequestBehindAHangingOne(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, hang, testInterval)
		_ = r.publish()
		synctest.Wait()
		r.e.PushNext()
		_ = r.publish()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		start := time.Now()
		r.close(ctx)
		if d := time.Since(start); d != 0 {
			t.Fatalf("close with a cancelled stop took %v", d)
		}
		time.Sleep(10 * testInterval)
		if n := r.rt.count(); n != 1 {
			t.Fatalf("%d requests, want only the one in flight before Close", n)
		}
	})
}

// TestANilStopIsAPlainClose proves that passing a nil stop context to Close
// behaves like context.Background() instead of panicking.
func TestANilStopIsAPlainClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, ok, testInterval)
		_ = r.publish()
		synctest.Wait()
		r.close(nil)
		if st := r.stats(); st.Delivered != 1 || st.InFlight != 0 {
			t.Fatalf("after close(nil): %+v", st)
		}
	})
}

// TestAReplyThatIsNotAJSONObjectIsGarbage proves that ParseAnswer rejects JSON
// primitives, arrays, invalid partialSuccess fields, and trailing bytes as
// garbage while accepting empty objects and null partialSuccess fields.
func TestAReplyThatIsNotAJSONObjectIsGarbage(t *testing.T) {
	for _, c := range []struct {
		body     string
		rejected int64
		garbage  bool
	}{
		{"null", 0, true},
		{"[]", 0, true},
		{`"ok"`, 0, true},
		{"7", 0, true},
		{"true", 0, true},
		{" {} ", 0, false},
		{`{"partialSuccess":null}`, 0, false},
		{`{"partialSuccess":{"rejectedDataPoints":null}}`, 0, false},
		{`{"partialSuccess":[]}`, 0, true},
		{`{"partialSuccess":{"rejectedDataPoints":"7"}} x`, 0, true},
	} {
		r, g := ParseAnswer([]byte(c.body), true)
		if r != c.rejected || g != c.garbage {
			t.Errorf("%q: %d %v, want %d %v", c.body, r, g, c.rejected, c.garbage)
		}
	}
}
