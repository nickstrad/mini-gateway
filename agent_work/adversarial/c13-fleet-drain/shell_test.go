package adv_test

import (
	"io"
	"math/rand"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/shell"
	"github.com/nickstrad/mini-gateway/internal/sim"
	"github.com/nickstrad/mini-gateway/test/e2e"
)

type observedListener struct {
	net.Listener
	closed chan struct{}
	once   sync.Once
}

func (l *observedListener) Close() error {
	err := l.Listener.Close()
	l.once.Do(func() { close(l.closed) })
	return err
}

func drainShell(t *testing.T, queued bool) *shell.Shell {
	t.Helper()
	t.Log("seed=1700")
	f := parsed(t, nil)
	rng := rand.New(rand.NewSource(1700))
	cfg, err := f.Proxy(rng, pgwire.NewKeyIssuer(rng))
	if err != nil {
		t.Fatal(err)
	}
	e, err := proxy.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	observed := &observedListener{Listener: l, closed: make(chan struct{})}
	a, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	s, err := shell.New(e, shell.Config{Listener: observed, AdminListener: a, PublishInterval: time.Hour, Timeouts: f.ProxyTimeouts(), Obs: shell.ObsConfig{Instance: "adv-shell"}, HealthRules: enginesrc.HealthRules(), Sources: func(c *obs.Collector, sh func() proxy.ShellSnapshot) error { return enginesrc.Register(c, e, sh) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	if queued {
		s.Drain()
	}
	if err = s.Start(); err != nil {
		t.Fatal(err)
	}
	if !queued {
		s.Drain()
	}
	select {
	case <-s.DrainDone():
	case <-time.After(3 * time.Second):
		t.Fatal("empty shell drain failed to complete")
	}
	select {
	case <-observed.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("listener never closed")
	}
	return s
}
func healthAttack(t *testing.T, v int) {
	s := drainShell(t, v == 1)
	if v == 2 {
		for i := 0; i < 100; i++ {
			s.Drain()
		}
	}
	h := s.Health()
	found := false
	for _, c := range h.Checks {
		if c.Name == "draining" && c.State == obs.StateDegraded && strings.Contains(c.Reason, "draining") {
			found = true
		}
	}
	if h.State != obs.StateDegraded || !found {
		t.Fatalf("first published drain health=%+v", h)
	}
	client := http.Client{Timeout: 2 * time.Second}
	for _, path := range []string{"/healthz", "/stats", "/metrics"} {
		resp, err := client.Get("http://" + s.AdminAddr().String() + path)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 200 || len(b) == 0 {
			t.Fatalf("%s status=%d bytes=%d", path, resp.StatusCode, len(b))
		}
	}
}
func listenerAttack(t *testing.T, v int) {
	if v < 2 {
		s := drainShell(t, v == 1)
		for i := 0; i < 10; i++ {
			c, err := net.DialTimeout("tcp", s.Addr().String(), time.Second)
			if err == nil {
				c.Close()
				t.Fatal("listener admitted TCP connection after drain completion")
			}
		}
		return
	}
	t.Log("seed=1")
	ops := []sim.Fault{op(e2e.OpConnect, 0, 0), op(e2e.OpSlowRead, 0, 10*time.Millisecond), op(e2e.OpConnect, 1, 20*time.Millisecond-time.Nanosecond), op(e2e.OpDrain, 0, 20*time.Millisecond), op(e2e.OpRead, 1, 25*time.Millisecond)}
	r := e2e.RunOps(ops, 0)
	if r.Failed() {
		t.Fatal(r.String())
	}
	if r.Engine.ByRow[pgwire.ErrRowDraining] != 1 {
		t.Fatalf("existing connection first request during drain: 53M05=%d want 1", r.Engine.ByRow[pgwire.ErrRowDraining])
	}
}
func TestAdv_13_ImmediatePublication(t *testing.T)           { healthAttack(t, 0) }
func TestAdv_13_DrainBeforeStart(t *testing.T)               { healthAttack(t, 1) }
func TestAdv_13_RepeatedSignalAdmin(t *testing.T)            { healthAttack(t, 2) }
func TestAdv_14_ClosedListener(t *testing.T)                 { listenerAttack(t, 0) }
func TestAdv_14_PreStartDrainListener(t *testing.T)          { listenerAttack(t, 1) }
func TestAdv_14_ExistingConnectionFirstRequest(t *testing.T) { listenerAttack(t, 2) }
