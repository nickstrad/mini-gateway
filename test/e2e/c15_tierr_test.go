package e2e

import (
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/csvflush"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

const (
	otlpTierRInterval   = time.Second
	otlpTierRClients    = 4
	otlpTierRStatements = 50
	otlpTierRGap        = 50 * time.Millisecond
	otlpTierRFailFirst  = 3
	otlpTierRStopMargin = 5 * time.Second
	otlpTierRSecondStop = time.Second
	otlpTierRHold       = 300 * time.Millisecond
	otlpTierRInstance   = "gw-tier-r"
)

type otlpBehaviour int

const (
	otlpNone otlpBehaviour = iota
	otlpRefused
	otlpUnavailableThenOK
	otlpNeverAnswers
	otlpStallsBody
)

type otlpReceiver struct {
	behaviour otlpBehaviour
	srv       *http.Server
	ln        net.Listener
	requests  atomic.Int64
	release   chan struct{}
	once      sync.Once
	wg        sync.WaitGroup
}

func startOTLPReceiver(t *testing.T, b otlpBehaviour) (*otlpReceiver, string) {
	t.Helper()
	r := &otlpReceiver{behaviour: b, release: make(chan struct{})}
	if b == otlpNone {
		return r, ""
	}
	if b == otlpRefused {
		addr, err := FreePort()
		if err != nil {
			t.Fatal(err)
		}
		return r, "http://" + addr + "/v1/metrics"
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r.ln = ln
	r.srv = &http.Server{Handler: http.HandlerFunc(r.serve), ReadHeaderTimeout: 10 * time.Second}
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		_ = r.srv.Serve(ln)
	}()
	t.Cleanup(r.close)
	return r, "http://" + ln.Addr().String() + "/v1/metrics"
}

func (r *otlpReceiver) serve(w http.ResponseWriter, req *http.Request) {
	n := r.requests.Add(1)
	_, _ = io.Copy(io.Discard, req.Body)
	switch r.behaviour {
	case otlpUnavailableThenOK:
		if n <= otlpTierRFailFirst {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}"))
	case otlpNeverAnswers:
		r.hold(req)
	case otlpStallsBody:
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		r.hold(req)
	}
}

func (r *otlpReceiver) hold(req *http.Request) {
	select {
	case <-r.release:
	case <-req.Context().Done():
	}
}

func (r *otlpReceiver) close() {
	r.once.Do(func() {
		close(r.release)
		if r.srv != nil {
			_ = r.srv.Close()
		}
		r.wg.Wait()
	})
}

func otlpScenario(b otlpBehaviour) string {
	return map[otlpBehaviour]string{otlpNone: "tierr-otlp-control", otlpRefused: "tierr-otlp-refused", otlpUnavailableThenOK: "tierr-otlp-unavailable",
		otlpNeverAnswers: "tierr-otlp-hang", otlpStallsBody: "tierr-otlp-stall"}[b]
}

func otlpGateway(t *testing.T, env *RealEnv, scenario, endpoint string) *Gateway {
	t.Helper()
	o := GatewayOpts{Scenario: scenario}
	if endpoint != "" {
		o.OTLP = map[string]any{"endpoint": endpoint, "interval": otlpTierRInterval.String()}
	}
	return gateway(t, env, o)
}

func runClosedSet(t *testing.T, env *RealEnv, g *Gateway) (served, failed int64) {
	t.Helper()
	var ok, bad atomic.Int64
	var wg sync.WaitGroup
	for i := range otlpTierRClients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := env.Dial(g, i, false)
			if err != nil {
				bad.Add(otlpTierRStatements)
				return
			}
			defer c.Close()
			for range otlpTierRStatements {
				if classify(c.Query("SELECT 1")) == "ok" {
					ok.Add(1)
				} else {
					bad.Add(1)
				}
				time.Sleep(otlpTierRGap)
			}
		}()
	}
	wg.Wait()
	return ok.Load(), bad.Load()
}

func otlpStopBound() time.Duration {
	return proxy.DefaultTimeouts().DrainBound() + otlp.FinalPushBound + otlpTierRStopMargin
}

func gracefulStop(t *testing.T, g *Gateway) time.Duration {
	t.Helper()
	began := time.Now()
	if err := g.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err, ok := g.Exited(otlpStopBound())
	took := time.Since(began)
	if !ok {
		t.Fatalf("the gateway did not exit within drain bound + final-push bound + margin = %v", otlpStopBound())
	}
	if err != nil {
		t.Fatalf("the gateway exited with %v: %s", err, g.stderr.String())
	}
	return took
}

func finalFlush(t *testing.T, env *RealEnv, scenario string) obs.InstanceSnapshot {
	t.Helper()
	runs, err := filepath.Glob(filepath.Join(env.RunDir, scenario, "*", "*"))
	if err != nil || len(runs) == 0 {
		t.Fatalf("no CSV run for %s: %v", scenario, err)
	}
	sort.Strings(runs)
	run := runs[len(runs)-1]
	if _, err := os.Stat(filepath.Join(run, csvflush.RunFile)); err != nil {
		t.Fatalf("%s did not finish: %v", run, err)
	}
	r, err := csvflush.Read(run)
	if err != nil {
		t.Fatal(err)
	}
	seqs := r.FlushSeqs(otlpTierRInstance)
	if len(seqs) == 0 {
		t.Fatalf("%s: no flush", run)
	}
	final := r.Snapshot(otlpTierRInstance, seqs[len(seqs)-1])
	if err := realConservation(final); err != nil {
		t.Fatalf("%s: %v", run, err)
	}
	return final
}

type otlpCounts struct {
	adapters, interval, pushes, delivered, inFlight, failures int64
	byReason                                                  map[string]int64
	row                                                       bool
}

func readOTLP(s obs.InstanceSnapshot) otlpCounts {
	v := func(m string, l obs.Labels) int64 { return s.Value(obs.ComponentObs, m, l) }
	c := otlpCounts{adapters: v(obs.MetricAdapters, obs.Labels{}), interval: v(obs.MetricOTLPInterval, obs.Labels{}),
		pushes: v(obs.MetricOTLPPushes, obs.Labels{}), delivered: v(obs.MetricOTLPDelivered, obs.Labels{}),
		inFlight: v(obs.MetricOTLPInFlight, obs.Labels{}), byReason: map[string]int64{}}
	_, c.row = s.Point(obs.ComponentObs, obs.MetricExportErrors, obs.Labels{Reason: otlp.AdapterName})
	for _, r := range obs.PushFailReasons {
		n := v(obs.MetricOTLPFailures, obs.Labels{Reason: r})
		c.byReason[r] = n
		c.failures += n
	}
	return c
}

type otlpArm struct {
	served, failed int64
	completed      int64
	counts         otlpCounts
	received       int64
	stopped        time.Duration
}

func runOTLPArm(t *testing.T, env *RealEnv, b otlpBehaviour) otlpArm {
	t.Helper()
	rec, endpoint := startOTLPReceiver(t, b)
	scenario := otlpScenario(b)
	g := otlpGateway(t, env, scenario, endpoint)
	var a otlpArm
	a.served, a.failed = runClosedSet(t, env, g)
	a.stopped = gracefulStop(t, g)
	rec.close()
	a.received = rec.requests.Load()
	final := finalFlush(t, env, scenario)
	a.completed = ev(final, "requests_completed", obs.Labels{})
	a.counts = readOTLP(final)
	t.Logf("%s: served %d failed %d completed %d; otlp %+v; receiver %d requests; stop took %v",
		scenario, a.served, a.failed, a.completed, a.counts, a.received, a.stopped)
	return a
}

// TestTierROTLPCollectorFaultsLeaveTheDataPathAlone proves against real gateway
// and Postgres processes that refused, 503, hanging, and stalled-body OTLP
// receivers leave client query goodput and conservation unchanged.
func TestTierROTLPCollectorFaultsLeaveTheDataPathAlone(t *testing.T) {
	env := tierR(t)
	control := runOTLPArm(t, env, otlpNone)
	want := int64(otlpTierRClients * otlpTierRStatements)
	if control.served != want || control.failed != 0 {
		t.Fatalf("control served %d of %d (failed %d)", control.served, want, control.failed)
	}
	if c := control.counts; c.row || c.interval != 0 || c.pushes != 0 || c.adapters != 3 {
		t.Fatalf("control without an endpoint: %+v", c)
	}
	for _, b := range []otlpBehaviour{otlpRefused, otlpUnavailableThenOK, otlpNeverAnswers, otlpStallsBody} {
		t.Run(otlpScenario(b), func(t *testing.T) {
			a := runOTLPArm(t, env, b)
			if a.served != control.served || a.failed != 0 || a.completed != control.completed {
				t.Fatalf("served %d failed %d completed %d; control served %d completed %d", a.served, a.failed, a.completed, control.served, control.completed)
			}
			c := a.counts
			if !c.row || c.adapters != control.counts.adapters+1 || c.interval != int64(otlpTierRInterval) {
				t.Fatalf("the adapter is not attached as configured: %+v", c)
			}
			if c.pushes == 0 || c.pushes != c.delivered+c.failures+c.inFlight {
				t.Fatalf("pushes %d != delivered %d + failures %d + in flight %d", c.pushes, c.delivered, c.failures, c.inFlight)
			}
			switch b {
			case otlpRefused:
				if a.received != 0 || c.delivered != 0 || c.byReason["transport"] != c.failures || c.failures == 0 {
					t.Fatalf("refused: received %d, %+v", a.received, c)
				}
			case otlpUnavailableThenOK:
				if c.byReason["unavailable"] != otlpTierRFailFirst || c.failures != otlpTierRFailFirst || c.delivered == 0 || c.inFlight != 0 {
					t.Fatalf("503 then recovery: %+v", c)
				}
				if a.received < c.pushes+1 || a.received > c.pushes+2 {
					t.Fatalf("the receiver saw %d requests; the final flush counted %d pushes, then at most one regular push and the final push follow it", a.received, c.pushes)
				}
			case otlpNeverAnswers, otlpStallsBody:
				if c.delivered != 0 || c.byReason["deadline"] == 0 || c.byReason["deadline"] != c.failures {
					t.Fatalf("hanging receiver: %+v", c)
				}
				if a.received < c.pushes-c.inFlight+1 {
					t.Fatalf("the receiver saw %d requests; the final flush counted %d pushes (%d in flight) and a final push follows", a.received, c.pushes, c.inFlight)
				}
			}
			if b == otlpNeverAnswers || b == otlpStallsBody {
				if a.stopped < otlp.FinalPushBound {
					t.Logf("note: stop took %v, under the final-push bound %v", a.stopped, otlp.FinalPushBound)
				}
			}
		})
	}
}

// TestTierROTLPSecondSignalEndsAHangingFinalPush proves on a real gateway
// process that a second SIGTERM aborts a hanging final OTLP push before
// FinalPushBound while preserving the completed CSV flush.
func TestTierROTLPSecondSignalEndsAHangingFinalPush(t *testing.T) {
	env := tierR(t)
	rec, endpoint := startOTLPReceiver(t, otlpNeverAnswers)
	scenario := "tierr-otlp-second-signal"
	g := otlpGateway(t, env, scenario, endpoint)
	served, failed := runClosedSet(t, env, g)
	if served != otlpTierRClients*otlpTierRStatements || failed != 0 {
		t.Fatalf("served %d failed %d", served, failed)
	}
	before := rec.requests.Load()
	first := time.Now()
	if err := g.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	for (rec.requests.Load() == before || time.Since(first) < otlpTierRHold) && time.Since(first) < otlp.FinalPushBound {
		time.Sleep(5 * time.Millisecond)
	}
	if rec.requests.Load() == before {
		t.Fatal("no push reached the receiver after the first signal")
	}
	select {
	case err := <-g.waitErr:
		t.Fatalf("the gateway exited %v after the first signal with the final push hanging (%v)", time.Since(first), err)
	default:
	}
	began := time.Now()
	if err := g.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	err, ok := g.Exited(otlpTierRSecondStop)
	if !ok {
		t.Fatalf("the gateway did not exit within %v of the second signal during a hanging final push", otlpTierRSecondStop)
	}
	t.Logf("second signal: exit %v after %v; %v after the first signal", err, time.Since(began), time.Since(first))
	if total := time.Since(first); total >= otlp.FinalPushBound {
		t.Fatalf("the process ran %v after the first signal: the final push waited out its bound %v", total, otlp.FinalPushBound)
	}
	rec.close()
	finalFlush(t, env, scenario)
}
