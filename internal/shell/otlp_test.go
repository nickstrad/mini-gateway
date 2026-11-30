package shell

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/shell/otlphttp"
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

// TestPublishingKeepsItsCadenceWhileTheReceiverHangs proves that a hanging OTLP
// receiver does not slow periodic publishing and adds only one runner goroutine.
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

// TestTheShellPushesTheFinalSnapshotLast proves that shell shutdown queues and
// delivers the final publish carrying the final obs.publishes count, then stops.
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

// TestShellCloseBoundsAHangingFinalPush proves that Close finishes within
// otlp.FinalPushBound with empty queue and zero in-flight pushes when the
// receiver hangs.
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

// TestASecondSignalEndsTheFinalPushAtOnce proves that cancelling the shutdown
// stop context immediately aborts a hanging final push and stops all goroutines.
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

// TestCloseBeforeStartClosesTheAdapter proves that closing a Shell before Start
// still closes the attached OTLP adapter cleanly.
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

// TestTheAdapterIsAttachedOnlyWithAnEndpoint proves that the OTLP adapter is
// attached and reports a non-zero obs.otlp_interval only when OTLPEndpoint is set.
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

type a1Result struct {
	publishes int64
	reply     time.Duration
	answered  bool
}

const a1Ping = "ping"

func a1Run(t *testing.T, endpoint bool) a1Result {
	var res a1Result
	synctest.Test(t, func(t *testing.T) {
		l := newPipeListener()
		cfg := testConfig(l)
		rec := &receiver{hang: true}
		if endpoint {
			cfg.Obs.OTLPEndpoint = "http://collector.test/v1/metrics"
			cfg.Obs.OTLPInterval = 2 * time.Second
			cfg.Obs.OTLPTransport = rec
		}
		core := newCore()
		core.onStep = func(_ proxy.Instant, ev proxy.Event) []proxy.Action {
			switch ev.Kind {
			case proxy.EvPublish:
				return []proxy.Action{{Kind: proxy.ActPublish}}
			case proxy.EvClientData:
				return []proxy.Action{writeAct(proxy.ActClientWrite, ev.Conn, []byte(a1Ping)), act(proxy.ActClientResume, ev.Conn)}
			}
			return nil
		}
		s := startShell(t, core, cfg)
		time.Sleep(10*time.Second + 500*time.Millisecond)
		c, err := l.Dial()
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_ = c.SetDeadline(start.Add(5 * time.Second))
		got := make([]byte, len(a1Ping))
		if _, err := c.Write(sslRequest()); err == nil {
			_, err = io.ReadFull(c, got)
			res.answered = err == nil && string(got) == a1Ping
		}
		res.reply = time.Since(start)
		_ = c.Close()
		time.Sleep(30*time.Second + time.Millisecond - time.Since(start) - 10*time.Second - 500*time.Millisecond)
		synctest.Wait()
		if p := s.pub.Load(); p != nil {
			res.publishes = p.seq
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := s.closeWithStop(ctx); err != nil {
			t.Fatal(err)
		}
		wantGoroutines(t, s, 0)
	})
	return res
}

func a1Check(control, otlp a1Result) error {
	if !control.answered || control.publishes != 31 {
		return fmt.Errorf("control arm: answered %v after %v, %d publishes in 30 s, want 31", control.answered, control.reply, control.publishes)
	}
	if !otlp.answered || otlp.reply != control.reply || otlp.publishes != control.publishes {
		return fmt.Errorf("with a hanging receiver: answered %v after %v (control %v), %d publishes (control %d)",
			otlp.answered, otlp.reply, control.reply, otlp.publishes, control.publishes)
	}
	return nil
}

// TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs proves
// that client replies and publish cadence match the control arm even when the
// OTLP receiver accepts connections and never responds.
func TestAClientStatementAndThePublishesKeepTheirTimeWhileTheReceiverHangs(t *testing.T) {
	control := a1Run(t, false)
	hanging := a1Run(t, true)
	t.Logf("control %+v, hanging receiver %+v", control, hanging)
	if err := a1Check(control, hanging); err != nil {
		t.Fatal(err)
	}
}

// TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing proves that
// sending OTLP synchronously on the engine goroutine stalls publishing and
// makes client statements fail the timing check.
func TestTheSyncSendPlantMakesTheStatementLateAndStallsPublishing(t *testing.T) {
	control := a1Run(t, false)
	defer setOTLPSyncSend()()
	planted := a1Run(t, true)
	t.Logf("control %+v, sync-send planted %+v", control, planted)
	if err := a1Check(control, planted); err == nil {
		t.Fatalf("the A1 check passed with Export sending synchronously: %+v", planted)
	}
	if planted.answered || planted.publishes >= control.publishes {
		t.Fatalf("with the plant: answered %v, %d publishes (control %d); want the statement unanswered and publishing stalled",
			planted.answered, planted.publishes, control.publishes)
	}
}
