package proxysim_test

import (
	"errors"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/pool"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
	"github.com/nickstrad/mini-gateway/internal/sim/simnet"
)

const hopAddr = "pg-hop"

type hop struct {
	calls    int
	accepted int
	sawFake  bool
	keep     []*simnet.End
}

func (h *hop) listen(net *simnet.Net, srv *fakepg.Server) error {
	h.calls++
	h.sawFake = srv != nil && srv.Addr() != ""
	_, err := net.Listen(hopAddr, func(e *simnet.End) {
		h.accepted++
		h.keep = append(h.keep, e)
		e.SetHandler(simnet.HandlerFunc(func(*simnet.End, simnet.Event) {}))
	})
	return err
}

func hopFleet(t *testing.T, h *hop, addr string) *proxysim.Fleet {
	t.Helper()
	var engines []proxy.Config
	for range 3 {
		engines = append(engines, proxy.Config{Connections: 1, Pool: &pool.Config{RatePerSec: 1000, NoJitter: true}})
	}
	cfg := proxysim.FleetConfig{Seed: 1, Scenario: t.Name(), Engines: engines, Budget: 3, DBAddr: addr,
		Fake: fakepg.Config{Rows: []fakepg.Row{{Key: "slow", Value: "s"}}}}
	if h != nil {
		cfg.BeforeProxy = h.listen
	}
	f, err := proxysim.BuildFleet(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func queryEach(t *testing.T, f *proxysim.Fleet) {
	t.Helper()
	for i := range f.Proxies {
		if f.Live(i) {
			probe(t, f, i, i).Query(slow)
		}
	}
	if err := f.S.RunFor(50 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

// TestFleetEnginesDialTheHookAddressWhenOneIsGiven proves initial and restarted fleet
// engines dial FleetConfig.DBAddr after BeforeProxy registers its listener.
func TestFleetEnginesDialTheHookAddressWhenOneIsGiven(t *testing.T) {
	h := &hop{}
	f := hopFleet(t, h, hopAddr)
	if h.calls != 1 || !h.sawFake {
		t.Fatalf("the hook ran %d times, saw the database %v", h.calls, h.sawFake)
	}
	queryEach(t, f)
	if h.accepted != 3 {
		t.Fatalf("the hook accepted %d database connections of 3 engines", h.accepted)
	}
	if open := f.Fake.Snapshot().ConnsOpen.Value; open != 0 {
		t.Fatalf("the database holds %d connections, every engine should dial the hook", open)
	}
	f.Kill(1)
	if err := f.S.RunFor(50 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := f.Restart(1); err != nil {
		t.Fatal(err)
	}
	probe(t, f, 1, 1).Query(slow)
	if err := f.S.RunFor(50 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if h.accepted != 4 {
		t.Fatalf("the restarted engine did not dial the hook: %d accepted", h.accepted)
	}
}

// TestFleetWithoutTheHookDialsTheDatabase proves an empty DBAddr dials fakepg directly.
func TestFleetWithoutTheHookDialsTheDatabase(t *testing.T) {
	f := hopFleet(t, nil, "")
	queryEach(t, f)
	if open := f.Fake.Snapshot().ConnsOpen.Value; open != 3 {
		t.Fatalf("the database holds %d connections of 3 engines", open)
	}
}

// TestFleetHookErrorFailsTheBuild proves BuildFleet propagates any error returned by BeforeProxy.
func TestFleetHookErrorFailsTheBuild(t *testing.T) {
	_, err := proxysim.BuildFleet(proxysim.FleetConfig{Seed: 1, Engines: []proxy.Config{{Connections: 1}},
		BeforeProxy: func(*simnet.Net, *fakepg.Server) error { return errHook }})
	if err != errHook {
		t.Fatalf("build with a failing hook: %v", err)
	}
}

var errHook = errors.New("hook refused")
