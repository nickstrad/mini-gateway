package shell

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
)

type pipeClient struct {
	c   net.Conn
	mu  sync.Mutex
	buf bytes.Buffer
	eof bool
}

func connectClient(t *testing.T, l *pipeListener, tenant int) *pipeClient {
	t.Helper()
	c, err := l.Dial()
	if err != nil {
		t.Fatal(err)
	}
	p := &pipeClient{c: c}
	go p.read()
	go func() { _, _ = c.Write(startupMessage(proxysim.TenantName(tenant), proxysim.Database)) }()
	synctest.Wait()
	if !bytes.HasSuffix(p.bytes(), []byte{'Z', 0, 0, 0, 5, 'I'}) {
		t.Fatalf("startup: %q", p.bytes())
	}
	return p
}

func (p *pipeClient) read() {
	b := make([]byte, 4096)
	for {
		n, err := p.c.Read(b)
		p.mu.Lock()
		p.buf.Write(b[:n])
		if err != nil {
			p.eof = true
		}
		p.mu.Unlock()
		if err != nil {
			return
		}
	}
}

func (p *pipeClient) bytes() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return bytes.Clone(p.buf.Bytes())
}

func (p *pipeClient) closed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.eof
}

func (p *pipeClient) query(q string) {
	go func() { _, _ = p.c.Write(pgwire.AppendQuery(nil, []byte(q))) }()
	synctest.Wait()
}

type drainShell struct {
	s      *Shell
	e      *proxy.Engine
	l      *pipeListener
	drain  context.CancelFunc
	stop   context.CancelFunc
	result chan error
	began  time.Time
}

func startDrainShell(t *testing.T, edit func(*proxy.Config), keepOpen bool) *drainShell {
	t.Helper()
	return startDrainShellOn(t, edit, keepOpen, nil)
}

func startDrainShellOn(t *testing.T, edit func(*proxy.Config), keepOpen bool, wrap func(*pipeListener) net.Listener) *drainShell {
	t.Helper()
	w, err := proxysim.BuildWorld(proxysim.WorldConfig{Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	pc := w.Proxy.Engine.Config()
	pc.Connections = 1
	if edit != nil {
		edit(&pc)
	}
	e, err := proxy.New(pc)
	if err != nil {
		t.Fatal(err)
	}
	l := newPipeListener()
	cfg := testConfig(l)
	if wrap != nil {
		cfg.Listener = wrap(l)
	}
	cfg.Timeouts = pc.Timeouts
	cfg.Dial = func(ctx context.Context, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	cfg.Sources = func(c *obs.Collector, sh func() proxy.ShellSnapshot) error { return enginesrc.Register(c, e, sh) }
	cfg.HealthRules = enginesrc.HealthRules()
	s, err := New(e, cfg)
	if err != nil {
		t.Fatal(err)
	}
	s.dr.keepOpen = keepOpen
	d := &drainShell{s: s, e: e, l: l, result: make(chan error, 1)}
	drain, dcancel := context.WithCancel(context.Background())
	stop, scancel := context.WithCancel(context.Background())
	d.drain, d.stop = dcancel, scancel
	go func() { d.result <- s.RunDrain(drain, stop) }()
	synctest.Wait()
	return d
}

func (d *drainShell) signal() {
	d.began = time.Now()
	d.drain()
	synctest.Wait()
}

func (d *drainShell) exited(t *testing.T) (bool, error) {
	t.Helper()
	select {
	case err := <-d.result:
		return true, err
	default:
		return false, nil
	}
}

func checkOf(h obs.Health, name string) obs.CheckResult {
	for _, c := range h.Checks {
		if c.Name == name {
			return c
		}
	}
	return obs.CheckResult{}
}

// TestDrainSignalDegradesHealthClosesTheListenerAndRefusesNewWorkUntilWorkEnds proves
// cancelling drain degrades health, closes the listener, refuses new idle work with
// 53M05, waits for queued work to finish, and exits with zero leaked goroutines.
func TestDrainSignalDegradesHealthClosesTheListenerAndRefusesNewWorkUntilWorkEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, nil, false)
		queued := connectClient(t, d.l, 0)
		idle := connectClient(t, d.l, 1)
		queued.query("SELECT 1")
		d.signal()
		pub := d.s.pub.Load()
		if pub == nil || pub.health.State != obs.StateDegraded || checkOf(pub.health, enginesrc.CheckDraining).State != obs.StateDegraded {
			t.Fatalf("the snapshot published as the drain began: %+v", pub)
		}
		if h := d.s.Health(); h.State != obs.StateDegraded || checkOf(h, CheckListener).Reason != listenerDrainingReason {
			t.Fatalf("health while draining: %+v", h)
		}
		if _, err := d.l.Dial(); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("the client listener still accepts: %v", err)
		}
		idle.query("SELECT 2")
		if got := idle.bytes(); !bytes.Contains(got, []byte("53M05")) || !idle.closed() {
			t.Fatalf("new work while draining: %q closed %v", got, idle.closed())
		}
		if done, _ := d.exited(t); done {
			t.Fatal("exited with a request still queued")
		}
		time.Sleep(d.e.Config().Timeouts.QueueWait)
		synctest.Wait()
		done, err := d.exited(t)
		if !done || err != nil {
			t.Fatalf("exit after the queued request ended: %v %v", done, err)
		}
		if !bytes.Contains(queued.bytes(), []byte("53M01")) || !queued.closed() {
			t.Fatalf("the queued request: %q", queued.bytes())
		}
		s := d.e.Snapshot()
		if s.DrainTimedOut != 1 || s.DrainRefused != 1 || s.DrainIdleClosed != 1 || s.ReqCut+s.TxCut != 0 {
			t.Fatalf("classes: timed out %d refused %d idle closed %d cut %d", s.DrainTimedOut, s.DrainRefused, s.DrainIdleClosed, s.ReqCut+s.TxCut)
		}
		if g := d.s.Snapshot().Goroutines.Value; g != 0 {
			t.Fatalf("%d goroutines left", g)
		}
	})
}

// TestDrainEndsAtTheBoundAndCountsTheCut proves a drain with work outlasting the bound
// exits at the exact DrainBound instant and counts the unfinished request as cut.
func TestDrainEndsAtTheBoundAndCountsTheCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, func(c *proxy.Config) {
			c.Timeouts.QueueWait = 10 * time.Minute
			c.Timeouts.ClientIdle = 20 * time.Minute
		}, false)
		queued := connectClient(t, d.l, 0)
		queued.query("SELECT 1")
		d.signal()
		bound := d.e.Config().Timeouts.DrainBound()
		time.Sleep(bound - time.Nanosecond)
		synctest.Wait()
		if done, _ := d.exited(t); done {
			t.Fatal("exited before the bound")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		done, err := d.exited(t)
		if !done || err != nil || time.Since(d.began) != bound {
			t.Fatalf("exit %v %v after %s, bound %s", done, err, time.Since(d.began), bound)
		}
		if s := d.e.Snapshot(); s.ReqCut != 1 || s.DrainCut != 1 || !queued.closed() {
			t.Fatalf("cut %d drain cut %d", s.ReqCut, s.DrainCut)
		}
	})
}

// TestDrainSecondSignalStopsAtOnce proves cancelling stop during a drain exits
// immediately without waiting for queued work or the bound.
func TestDrainSecondSignalStopsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, nil, false)
		queued := connectClient(t, d.l, 0)
		queued.query("SELECT 1")
		d.signal()
		d.stop()
		synctest.Wait()
		done, err := d.exited(t)
		if !done || err != nil || time.Since(d.began) != 0 {
			t.Fatalf("second signal: exit %v %v after %s", done, err, time.Since(d.began))
		}
		if s := d.e.Snapshot(); s.ReqCut != 1 || s.DrainCut != 1 {
			t.Fatalf("cut %d drain cut %d", s.ReqCut, s.DrainCut)
		}
	})
}

// TestDrainWithNothingInProgressExitsAtOnce proves draining with only an idle client
// closes the idle client and exits immediately.
func TestDrainWithNothingInProgressExitsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, nil, false)
		idle := connectClient(t, d.l, 0)
		d.signal()
		done, err := d.exited(t)
		if !done || err != nil || !idle.closed() {
			t.Fatalf("exit %v %v, idle client closed %v", done, err, idle.closed())
		}
	})
}

// TestDrainListenerLeftOpenIsCaught proves the keepOpen test fault keeps the listener
// accepting dials during drain so listener-closure assertions detect it.
func TestDrainListenerLeftOpenIsCaught(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, nil, true)
		queued := connectClient(t, d.l, 0)
		queued.query("SELECT 1")
		d.signal()
		c, err := d.l.Dial()
		if err != nil {
			t.Fatalf("the plant did not keep the listener open: %v", err)
		}
		_ = c.Close()
		d.stop()
		synctest.Wait()
	})
}

// TestDrainAdminAnswersAndHealthzStays200 proves /healthz stays HTTP 200 and reports
// the draining check while the shell is draining.
func TestDrainAdminAnswersAndHealthzStays200(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, nil, false)
		queued := connectClient(t, d.l, 0)
		queued.query("SELECT 1")
		d.signal()
		code, body := healthzOf(d.s)
		if code != 200 || !strings.Contains(body, `"draining"`) {
			t.Fatalf("healthz %d %s", code, body)
		}
		d.stop()
		synctest.Wait()
	})
}

func healthzOf(s *Shell) (int, string) {
	rec := httptest.NewRecorder()
	s.serveHealth(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	return rec.Code, rec.Body.String()
}
