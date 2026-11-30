package otlphttp

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/obstest"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
)

const testInterval = 10 * time.Second

type fakeRT struct {
	mu      sync.Mutex
	starts  []time.Time
	ends    []time.Time
	bodies  []int
	read    atomic.Int64
	behave  func(n int, req *http.Request) (*http.Response, error)
	cancels int
}

func (f *fakeRT) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	n := len(f.starts)
	f.starts = append(f.starts, time.Now())
	f.mu.Unlock()
	b, _ := io.ReadAll(req.Body)
	f.mu.Lock()
	f.bodies = append(f.bodies, len(b))
	f.mu.Unlock()
	resp, err := f.behave(n, req)
	f.mu.Lock()
	f.ends = append(f.ends, time.Now())
	if req.Context().Err() != nil {
		f.cancels++
	}
	f.mu.Unlock()
	return resp, err
}

func (f *fakeRT) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.starts)
}

func ok(int, *http.Request) (*http.Response, error) { return reply(200, "{}"), nil }

func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func hang(_ int, req *http.Request) (*http.Response, error) {
	<-req.Context().Done()
	return nil, req.Context().Err()
}

func refused(int, *http.Request) (*http.Response, error) {
	return nil, errors.New("connection refused")
}

type rig struct {
	t   *testing.T
	e   *Exporter
	rt  *fakeRT
	wg  sync.WaitGroup
	reg *obs.Registry
	s   obs.InstanceSnapshot
	seq int64
}

func newRig(t *testing.T, behave func(int, *http.Request) (*http.Response, error), interval time.Duration) *rig {
	s, reg := obstest.FixtureSnapshot(t)
	r := &rig{t: t, rt: &fakeRT{behave: behave}, reg: reg, s: s}
	e, err := New(Config{Endpoint: "http://collector.test/v1/metrics", Interval: interval, Instance: "gw-1", Registry: reg,
		Prom: promtext.Config{}, StartUnixNano: 1, Transport: r.rt})
	if err != nil {
		t.Fatal(err)
	}
	r.e = e
	e.Start(func(f func()) {
		r.wg.Add(1)
		go func() {
			defer r.wg.Done()
			f()
		}()
	})
	return r
}

func (r *rig) publish() error {
	s := r.s.Clone()
	s.Seq = r.seq
	r.seq++
	return r.e.Export(s)
}

func (r *rig) stats() obs.PushStats { return r.e.PushStats() }

func (r *rig) close(ctx context.Context) {
	r.t.Helper()
	if err := r.e.Close(ctx); err != nil {
		r.t.Fatal(err)
	}
	r.wg.Wait()
}

// TestExportReturnsAtOnceWhateverTheReceiverDoes proves that Export never
// blocks on the calling goroutine whether the receiver hangs, refuses, or succeeds.
func TestExportReturnsAtOnceWhateverTheReceiverDoes(t *testing.T) {
	for _, name := range []string{"hang", "refused", "ok"} {
		behave := map[string]func(int, *http.Request) (*http.Response, error){"hang": hang, "refused": refused, "ok": ok}[name]
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t, behave, time.Second)
				for i := 0; i < 20; i++ {
					start := time.Now()
					_ = r.publish()
					if d := time.Since(start); d != 0 {
						t.Fatalf("export %d took %v of virtual time", i, d)
					}
					time.Sleep(time.Second)
				}
				r.close(context.Background())
			})
		})
	}
}

// TestTheSyncSendPlantBlocksExport proves that sending inline during Export
// causes Export to stall in virtual time against a hanging receiver.
func TestTheSyncSendPlantBlocksExport(t *testing.T) {
	defer setPlant("sync-send")()
	synctest.Test(t, func(t *testing.T) {
		s, reg := obstest.FixtureSnapshot(t)
		e, err := New(Config{Endpoint: "http://collector.test/v1/metrics", Interval: time.Second, Instance: "gw-1", Registry: reg,
			Transport: &fakeRT{behave: hang}})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_ = e.Export(s)
		if time.Since(start) == 0 {
			t.Fatal("with a synchronous send Export still returned at once; the test could not fail")
		}
		if err := e.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
	})
}

// TestAHangingReceiverIsCutAtThePushTimeout proves that a stalled HTTP push is
// cancelled at PushTimeout and recorded as FailDeadline.
func TestAHangingReceiverIsCutAtThePushTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, hang, testInterval)
		_ = r.publish()
		time.Sleep(otlp.PushTimeout(testInterval) + time.Millisecond)
		synctest.Wait()
		r.rt.mu.Lock()
		ends, starts, cancels := len(r.rt.ends), r.rt.starts, r.rt.cancels
		var took time.Duration
		if ends > 0 {
			took = r.rt.ends[0].Sub(starts[0])
		}
		r.rt.mu.Unlock()
		if ends != 1 || cancels != 1 || took != otlp.PushTimeout(testInterval) {
			t.Fatalf("ends %d cancels %d after %v, want one request cancelled at %v", ends, cancels, took, otlp.PushTimeout(testInterval))
		}
		if st := r.stats(); st.Failures[obs.FailDeadline] != 1 || st.InFlight != 0 {
			t.Fatalf("stats %+v", st)
		}
		r.close(context.Background())
	})
}

// TestTheConnectOnlyPlantLetsAPushOutliveItsDeadline proves that omitting the
// per-request timeout allows a hanging push to outlive PushTimeout.
func TestTheConnectOnlyPlantLetsAPushOutliveItsDeadline(t *testing.T) {
	defer setPlant("connect-only")()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, hang, testInterval)
		_ = r.publish()
		time.Sleep(otlp.PushTimeout(testInterval) + time.Second)
		synctest.Wait()
		r.rt.mu.Lock()
		ends := len(r.rt.ends)
		r.rt.mu.Unlock()
		if ends != 0 {
			t.Fatal("the request ended at its deadline with the timeout planted away; the timeout test could not fail")
		}
		r.close(context.Background())
	})
}

// TestStatusesThroughTheRunner proves that the HTTP runner translates 503 with
// Retry-After, 200 partialSuccess, 400, and garbage 200 bodies into Core results.
func TestStatusesThroughTheRunner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, func(n int, _ *http.Request) (*http.Response, error) {
			switch n {
			case 0:
				resp := reply(503, "")
				resp.Header.Set("Retry-After", "2")
				return resp, nil
			case 1:
				return reply(200, `{"partialSuccess":{"rejectedDataPoints":"3","errorMessage":"x"}}`), nil
			case 2:
				return reply(400, "bad"), nil
			}
			return reply(200, "not json"), nil
		}, time.Second)
		for i := 0; i < 4; i++ {
			_ = r.publish()
			time.Sleep(3 * time.Second)
		}
		r.close(context.Background())
		st := r.stats()
		if st.Failures[obs.FailUnavailable] != 1 || st.Failures[obs.FailClientError] != 1 || st.Retries != 1 || st.PointsRejected != 3 ||
			st.Garbage < 1 || st.Rejected != 1 {
			t.Fatalf("stats %+v", st)
		}
		r.rt.mu.Lock()
		gap := r.rt.starts[1].Sub(r.rt.starts[0])
		r.rt.mu.Unlock()
		if gap != 500*time.Millisecond {
			t.Fatalf("the retry after a 503 with Retry-After 2 came after %v; the ceiling is %v", gap, 500*time.Millisecond)
		}
	})
}

type countingBody struct {
	rt    *fakeRT
	left  int64
	chunk []byte
}

func (b *countingBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, io.EOF
	}
	n := copy(p, b.chunk)
	n = int(min(int64(n), b.left))
	b.left -= int64(n)
	b.rt.read.Add(int64(n))
	return n, nil
}

func (b *countingBody) Close() error { return nil }

func bigBody(rt *fakeRT) func(int, *http.Request) (*http.Response, error) {
	return func(int, *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: &countingBody{rt: rt, left: 10 << 20, chunk: []byte(strings.Repeat("x", 4096))}}, nil
	}
}

// TestAHugeAnswerIsReadOnlyUpToTheCap proves that an oversized 200 response is
// truncated at MaxResponseBytes+1, marked garbage, and still counted delivered.
func TestAHugeAnswerIsReadOnlyUpToTheCap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, nil, time.Second)
		r.rt.behave = bigBody(r.rt)
		_ = r.publish()
		time.Sleep(time.Second)
		r.close(context.Background())
		if n := r.rt.read.Load(); n > MaxResponseBytes+1 {
			t.Fatalf("read %d bytes of the answer, cap %d", n, MaxResponseBytes)
		}
		if st := r.stats(); st.Garbage != 1 || st.Delivered != 1 {
			t.Fatalf("stats %+v", st)
		}
	})
}

// TestTheWholeBodyPlantReadsPastTheCap proves that lifting the response read
// cap reads beyond MaxResponseBytes+1.
func TestTheWholeBodyPlantReadsPastTheCap(t *testing.T) {
	defer setPlant("whole-body")()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, nil, time.Second)
		r.rt.behave = bigBody(r.rt)
		_ = r.publish()
		time.Sleep(time.Second)
		r.close(context.Background())
		if r.rt.read.Load() <= MaxResponseBytes+1 {
			t.Fatal("the plant read no more than the cap; the cap test could not fail")
		}
	})
}

// TestCloseIsImmediateWhenIdle proves that Close returns in zero virtual time
// when no push is queued or in flight.
func TestCloseIsImmediateWhenIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, ok, time.Second)
		_ = r.publish()
		time.Sleep(100 * time.Millisecond)
		start := time.Now()
		r.close(context.Background())
		if d := time.Since(start); d != 0 {
			t.Fatalf("close from the idle wait took %v", d)
		}
	})
}

// TestCloseEndsABackoffWaitAndItsTimer proves that Close with a cancelled stop
// wakes the backoff wait immediately and sends no further requests.
func TestCloseEndsABackoffWaitAndItsTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, refused, testInterval)
		_ = r.publish()
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if r.rt.count() != 1 {
			t.Fatalf("%d requests before the backoff", r.rt.count())
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		start := time.Now()
		r.close(ctx)
		if d := time.Since(start); d != 0 {
			t.Fatalf("close during the backoff wait took %v", d)
		}
		n := r.rt.count()
		time.Sleep(10 * testInterval)
		if r.rt.count() != n {
			t.Fatal("a request after Close returned")
		}
	})
}

// TestTheFinalPushIsBoundedAndASecondSignalEndsIt proves that Close cuts a
// hanging push at FinalPushBound and aborts sooner when stop is cancelled.
func TestTheFinalPushIsBoundedAndASecondSignalEndsIt(t *testing.T) {
	t.Run("bound", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t, hang, testInterval)
			_ = r.publish()
			time.Sleep(time.Millisecond)
			start := time.Now()
			r.close(context.Background())
			if d := time.Since(start); d != otlp.FinalPushBound {
				t.Fatalf("close with a hanging final push took %v, bound %v", d, otlp.FinalPushBound)
			}
			if st := r.stats(); st.Dropped[obs.DropClosed] != 1 || st.InFlight != 0 || st.QueueDepth != 0 {
				t.Fatalf("stats %+v", st)
			}
		})
	})
	t.Run("stop", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t, hang, testInterval)
			_ = r.publish()
			time.Sleep(time.Millisecond)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan time.Duration, 1)
			start := time.Now()
			go func() {
				_ = r.e.Close(ctx)
				done <- time.Since(start)
			}()
			time.Sleep(500 * time.Millisecond)
			cancel()
			if d := <-done; d != 500*time.Millisecond {
				t.Fatalf("close returned %v after the start, the stop came at 500ms", d)
			}
			r.wg.Wait()
		})
	})
}

// TestTheIgnoreStopPlantWaitsOutTheBound proves that ignoring stop cancellation
// prevents immediate abort during Close.
func TestTheIgnoreStopPlantWaitsOutTheBound(t *testing.T) {
	defer setPlant("ignore-stop")()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, hang, testInterval)
		_ = r.publish()
		time.Sleep(time.Millisecond)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		start := time.Now()
		_ = r.e.Close(ctx)
		if time.Since(start) == 0 {
			t.Fatal("the stop still ended the final push at once; the second-signal test could not fail")
		}
		r.wg.Wait()
	})
}

// TestTheNoBackstopPlantNeverEnds proves that removing the Close backstop timer
// lets a hanging final push block past FinalPushBound.
func TestTheNoBackstopPlantNeverEnds(t *testing.T) {
	defer setPlant("no-backstop")()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, hang, testInterval)
		_ = r.publish()
		time.Sleep(time.Millisecond)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			_ = r.e.Close(ctx)
			close(done)
		}()
		time.Sleep(10 * otlp.FinalPushBound)
		select {
		case <-done:
			t.Fatal("the final push ended without its bound; the bound test could not fail")
		default:
		}
		cancel()
		<-done
		r.wg.Wait()
	})
}

// TestNothingIsSentAfterClose proves that Export returns ErrClosed after Close
// and the runner issues no further HTTP requests.
func TestNothingIsSentAfterClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, ok, time.Second)
		_ = r.publish()
		time.Sleep(10 * time.Millisecond)
		r.close(context.Background())
		n := r.rt.count()
		if err := r.publish(); !errors.Is(err, otlp.ErrClosed) {
			t.Fatalf("export after close: %v", err)
		}
		time.Sleep(10 * time.Second)
		if r.rt.count() != n {
			t.Fatalf("%d requests after Close", r.rt.count()-n)
		}
	})
}

// TestTheKeepRunningPlantSendsAfterClose proves that a no-op Close allows
// subsequent exports to continue issuing HTTP requests.
func TestTheKeepRunningPlantSendsAfterClose(t *testing.T) {
	defer setPlant("keep-running")()
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t, ok, time.Second)
		_ = r.publish()
		time.Sleep(10 * time.Millisecond)
		_ = r.e.Close(context.Background())
		n := r.rt.count()
		time.Sleep(1100 * time.Millisecond)
		_ = r.publish()
		time.Sleep(10 * time.Millisecond)
		if r.rt.count() == n {
			t.Fatal("no request after Close with the runner left running; the test could not fail")
		}
		plant.keepRunning = false
		r.close(context.Background())
	})
}

// TestCloseBeforeStartReturnsAtOnce proves that closing an Exporter whose
// runner was never started drops queued work as closed without blocking.
func TestCloseBeforeStartReturnsAtOnce(t *testing.T) {
	s, reg := obstest.FixtureSnapshot(t)
	e, err := New(Config{Endpoint: "http://127.0.0.1:1/v1/metrics", Interval: time.Second, Instance: "gw-1", Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	_ = e.Export(s)
	if err := e.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := e.PushStats()
	if st.Pushes != 0 || st.QueueDepth != 0 || st.Dropped[obs.DropClosed] != 1 {
		t.Fatalf("stats %+v", st)
	}
}

// TestARequestBodyTheReceiverNeverReadsEndsAtTheTimeout proves that a push
// stalled while writing its request body to an unread pipe still ends at PushTimeout.
func TestARequestBodyTheReceiverNeverReadsEndsAtTheTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, reg := obstest.FixtureSnapshot(t)
		var held []net.Conn
		var mu sync.Mutex
		tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			a, b := net.Pipe()
			mu.Lock()
			held = append(held, b)
			mu.Unlock()
			return a, nil
		}}
		e, err := New(Config{Endpoint: "http://collector.test/v1/metrics", Interval: testInterval, Instance: "gw-1", Registry: reg, Transport: tr})
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		e.Start(func(f func()) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				f()
			}()
		})
		_ = e.Export(s)
		time.Sleep(otlp.PushTimeout(testInterval) - time.Millisecond)
		if st := e.PushStats(); st.InFlight != 1 {
			t.Fatalf("before the deadline: %+v", st)
		}
		time.Sleep(2 * time.Millisecond)
		synctest.Wait()
		if st := e.PushStats(); st.InFlight != 0 || st.Failures[obs.FailDeadline] != 1 {
			t.Fatalf("after the deadline: %+v", st)
		}
		if err := e.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		tr.CloseIdleConnections()
		mu.Lock()
		for _, c := range held {
			_ = c.Close()
		}
		mu.Unlock()
	})
}

// TestARealSocketWithHeadersThenAStalledBodyEndsAtTheTimeout proves over a real
// TCP socket that a 200 response stalling mid-body times out at PushTimeout.
func TestARealSocketWithHeadersThenAStalledBodyEndsAtTheTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	s, reg := obstest.FixtureSnapshot(t)
	interval := 400 * time.Millisecond
	e, err := New(Config{Endpoint: srv.URL + "/v1/metrics", Interval: interval, Instance: "gw-1", Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	e.Start(func(f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f()
		}()
	})
	_ = e.Export(s)
	deadline := time.Now().Add(10 * time.Second)
	for e.PushStats().Failures[obs.FailDeadline] == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	st := e.PushStats()
	if st.Failures[obs.FailDeadline] != 1 || st.Delivered != 0 {
		t.Fatalf("stats %+v", st)
	}
	if st.LastLatencyNs < int64(otlp.PushTimeout(interval)) {
		t.Fatalf("the push ended after %v, before its timeout %v", time.Duration(st.LastLatencyNs), otlp.PushTimeout(interval))
	}
	if err := e.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
}

// TestARealCollectorAnswerIsDelivered proves end-to-end HTTP POST delivery of
// an OTLP JSON payload against a real httptest server.
func TestARealCollectorAnswerIsDelivered(t *testing.T) {
	var got atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != ContentType || r.URL.Path != "/v1/metrics" {
			w.WriteHeader(400)
			return
		}
		b, _ := io.ReadAll(r.Body)
		got.Add(int64(len(b)))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"partialSuccess":{}}`))
	}))
	defer srv.Close()
	s, reg := obstest.FixtureSnapshot(t)
	e, err := New(Config{Endpoint: srv.URL + "/v1/metrics", Interval: time.Second, Instance: "gw-1", Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	e.Start(func(f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f()
		}()
	})
	_ = e.Export(s)
	if err := e.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if st := e.PushStats(); st.Delivered != 1 || st.Garbage != 0 || got.Load() == 0 {
		t.Fatalf("stats %+v, %d bytes received", st, got.Load())
	}
}

// TestParseAnswer proves response body classification for empty, valid,
// partialSuccess, negative, malformed, and incomplete bodies, plus RetryAfter clamping.
func TestParseAnswer(t *testing.T) {
	for _, c := range []struct {
		body     string
		complete bool
		rejected int64
		garbage  bool
	}{
		{"", true, 0, false},
		{"{}", true, 0, false},
		{`{"partialSuccess":{}}`, true, 0, false},
		{`{"partialSuccess":{"rejectedDataPoints":"7"}}`, true, 7, false},
		{`{"partialSuccess":{"rejectedDataPoints":7}}`, true, 7, false},
		{`{"partialSuccess":{"rejectedDataPoints":"-1"}}`, true, 0, true},
		{"<html>", true, 0, true},
		{"{}", false, 0, true},
	} {
		r, g := ParseAnswer([]byte(c.body), c.complete)
		if r != c.rejected || g != c.garbage {
			t.Errorf("%q complete=%v: %d %v, want %d %v", c.body, c.complete, r, g, c.rejected, c.garbage)
		}
	}
	if RetryAfter("3") != 3*time.Second || RetryAfter("x") != 0 || RetryAfter("-1") != 0 || RetryAfter("99999999") != time.Hour {
		t.Fatal("Retry-After parsing")
	}
}
