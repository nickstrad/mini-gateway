package shell

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp/otlphttp"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

type receiver struct {
	mu     sync.Mutex
	bodies [][]byte
	hang   bool
}

func (r *receiver) RoundTrip(req *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.bodies = append(r.bodies, b)
	hang := r.hang
	r.mu.Unlock()
	if hang {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
}

func (r *receiver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.bodies)
}

func (r *receiver) last() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.bodies[len(r.bodies)-1]
}

func otlpShell(t *testing.T, rec *receiver, endpoint bool) *Shell {
	cfg := testConfig(newPipeListener())
	if endpoint {
		cfg.Obs.OTLPEndpoint = "http://collector.test/v1/metrics"
		cfg.Obs.OTLPInterval = 2 * time.Second
		cfg.Obs.OTLPTransport = rec
	}
	core := newCore()
	core.onStep = func(_ proxy.Instant, ev proxy.Event) []proxy.Action {
		if ev.Kind == proxy.EvPublish {
			return []proxy.Action{{Kind: proxy.ActPublish}}
		}
		return nil
	}
	return startShell(t, core, cfg)
}

func publishedSeq(s *Shell) int64 { return s.pub.Load().seq }

func TestPublishingKeepsItsCadenceWhileTheReceiverHangs(t *testing.T) {
	seqs := map[bool]int64{}
	for _, on := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			rec := &receiver{hang: true}
			s := otlpShell(t, rec, on)
			time.Sleep(30*time.Second + time.Millisecond)
			synctest.Wait()
			seqs[on] = publishedSeq(s)
			want := int64(engineAndAccept)
			if on {
				want++
			}
			wantGoroutines(t, s, want)
			if on && rec.count() == 0 {
				t.Fatal("no push reached the receiver")
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if err := s.closeWithStop(ctx); err != nil {
				t.Fatal(err)
			}
			wantGoroutines(t, s, 0)
		})
	}
	if seqs[true] != seqs[false] || seqs[false] != 31 {
		t.Fatalf("publishes after 30 s: %d with a hanging receiver, %d without the adapter, want 31", seqs[true], seqs[false])
	}
}

func TestTheShellPushesTheFinalSnapshotLast(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &receiver{}
		s := otlpShell(t, rec, true)
		time.Sleep(5 * time.Second)
		closeShell(t, s)
		final := publishedSeq(s)
		d, err := otlphttp.Decode(s.collector.Registry(), rec.last())
		if err != nil {
			t.Fatal(err)
		}
		if got := d.Snapshot.Value(obs.ComponentObs, obs.MetricPublishes, obs.Labels{}); got != final {
			t.Fatalf("the last push carries obs.publishes %d, the final publish was %d", got, final)
		}
		if d.Snapshot.Instance != "gw-test" {
			t.Fatalf("instance %q", d.Snapshot.Instance)
		}
		n := rec.count()
		time.Sleep(20 * time.Second)
		if rec.count() != n {
			t.Fatal("a push after Close")
		}
	})
}

func TestShellCloseBoundsAHangingFinalPush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &receiver{hang: true}
		s := otlpShell(t, rec, true)
		time.Sleep(4*time.Second + time.Millisecond)
		start := time.Now()
		closeShell(t, s)
		if d := time.Since(start); d > otlp.FinalPushBound || d < otlp.FinalPushBound/2 {
			t.Fatalf("close took %v with a hanging final push, bound %v", d, otlp.FinalPushBound)
		}
		st := s.otlp.PushStats()
		if st.InFlight != 0 || st.QueueDepth != 0 {
			t.Fatalf("after close: %+v", st)
		}
	})
}

func TestASecondSignalEndsTheFinalPushAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &receiver{hang: true}
		s := otlpShell(t, rec, true)
		time.Sleep(4*time.Second + time.Millisecond)
		stop, cancel := context.WithCancel(context.Background())
		done := make(chan time.Duration, 1)
		start := time.Now()
		go func() {
			_ = s.closeWithStop(stop)
			done <- time.Since(start)
		}()
		time.Sleep(300 * time.Millisecond)
		cancel()
		if d := <-done; d != 300*time.Millisecond {
			t.Fatalf("close returned %v after the start; the second signal came at 300ms", d)
		}
		wantGoroutines(t, s, 0)
	})
}

func TestCloseBeforeStartClosesTheAdapter(t *testing.T) {
	cfg := testConfig(newPipeListener())
	cfg.Obs.OTLPEndpoint = "http://127.0.0.1:1/v1/metrics"
	cfg.Obs.OTLPInterval = time.Second
	s, err := New(newCore(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.otlp.Export(obs.InstanceSnapshot{}); err == nil {
		t.Fatal("the adapter is still open after the shell closed without starting")
	}
}

func TestTheAdapterIsAttachedOnlyWithAnEndpoint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, on := range []bool{false, true} {
			s := otlpShell(t, &receiver{}, on)
			synctest.Wait()
			snap, err := s.collector.Last()
			if err != nil {
				t.Fatal(err)
			}
			adapters := snap.Value(obs.ComponentObs, obs.MetricAdapters, obs.Labels{})
			_, row := snap.Point(obs.ComponentObs, obs.MetricExportErrors, obs.Labels{Reason: otlp.AdapterName})
			iv := snap.Value(obs.ComponentObs, obs.MetricOTLPInterval, obs.Labels{})
			if on && (adapters != 3 || !row || iv != int64(2*time.Second)) || !on && (adapters != 2 || row || iv != 0) {
				t.Fatalf("endpoint %v: adapters %d, otlp row %v, interval %d", on, adapters, row, iv)
			}
			closeShell(t, s)
		}
	})
}
