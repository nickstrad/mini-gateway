package proxysim_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/pool"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
	"github.com/nickstrad/mini-gateway/internal/sim/workload"
)

func fleet(t *testing.T, conns []int, budget int64, plant proxysim.FleetPlant) *proxysim.Fleet {
	t.Helper()
	var engines []proxy.Config
	for _, c := range conns {
		engines = append(engines, proxy.Config{Connections: c, Pool: &pool.Config{RatePerSec: 1000, NoJitter: true}})
	}
	f, err := proxysim.BuildFleet(proxysim.FleetConfig{Seed: 1, Scenario: t.Name(), Engines: engines, Budget: budget, Plant: plant,
		Fake: fakepg.Config{Rows: []fakepg.Row{{Key: "slow", Value: "s"}},
			Service: fakepg.Service{PerKey: []fakepg.KeyTime{{Key: "slow", Time: 200 * time.Millisecond}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func probe(t *testing.T, f *proxysim.Fleet, i, tenant int) *workload.Probe {
	t.Helper()
	p := workload.NewProbe(f.Net, f.Addr(i), proxysim.NetOptions())
	p.Startup(proxysim.TenantName(tenant), proxysim.Database)
	if err := f.S.RunFor(20 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(p.Trace(), "ZI") {
		t.Fatalf("instance %d startup: %s", i, p.Trace())
	}
	return p
}

const slow = "SELECT v FROM kv WHERE k = 'slow'"

// TestFleetRunsEnginesSideBySideAndFinishesOnce proves BuildFleet runs multiple proxy
// instances concurrently against one fakepg server, tracks fleet peak, and quiesces cleanly.
func TestFleetRunsEnginesSideBySideAndFinishesOnce(t *testing.T) {
	f := fleet(t, []int{2, 2, 2}, 6, 0)
	var ps []*workload.Probe
	for i := range 3 {
		for k := range 2 {
			p := probe(t, f, i, k)
			p.Query(slow)
			ps = append(ps, p)
		}
	}
	if err := f.S.RunFor(time.Second); err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if !strings.Contains(p.Trace(), "C:SELECT 1 ZI") {
			t.Fatalf("reply %q", p.Trace())
		}
		p.Terminate()
		p.Close()
	}
	if peak, _ := f.Peak(); peak != 6 {
		t.Fatalf("fleet peak %d", peak)
	}
	for i, h := range f.Proxies {
		if h.Name() != proxysim.FleetName(i) || h.Addr() != f.Addr(i) {
			t.Fatalf("instance %d is %s at %s", i, h.Name(), h.Addr())
		}
	}
	if err := f.Finish(); err != nil {
		t.Fatal(err)
	}
}

// TestFleetInvariantRefusesMoreThanTheBudgetAndItsPlantMissesIt proves the fleet
// invariant rejects pooled connections exceeding Budget and FleetPlantSumsOne masks it.
func TestFleetInvariantRefusesMoreThanTheBudgetAndItsPlantMissesIt(t *testing.T) {
	for _, plant := range []proxysim.FleetPlant{0, proxysim.FleetPlantSumsOne} {
		f := fleet(t, []int{2, 2}, 2, plant)
		var err error
		for i := range 2 {
			for k := range 2 {
				p := workload.NewProbe(f.Net, f.Addr(i), proxysim.NetOptions())
				p.Startup(proxysim.TenantName(k), proxysim.Database)
				if err == nil {
					err = f.S.RunFor(20 * time.Millisecond)
				}
				p.Query(slow)
			}
		}
		if err == nil {
			err = f.S.RunFor(time.Second)
		}
		if plant == 0 && (err == nil || !strings.Contains(err.Error(), "above the fleet budget 2")) {
			t.Fatalf("undivided pools: %v", err)
		}
		if plant != 0 && err != nil {
			t.Fatalf("the planted invariant still caught it: %v", err)
		}
	}
}

// TestFleetKillResetsEveryConnectionAndRestartServesAgain proves Kill drops all sockets
// of one instance without moving its engine, refuses Restart until fakepg releases them,
// and serves again after Restart.
func TestFleetKillResetsEveryConnectionAndRestartServesAgain(t *testing.T) {
	f := fleet(t, []int{1, 1}, 2, 0)
	a := probe(t, f, 0, 0)
	b := probe(t, f, 1, 1)
	a.Query(slow)
	b.Query(slow)
	if err := f.S.RunFor(50 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	f.Kill(0)
	if err := f.Restart(0); err == nil || !strings.Contains(err.Error(), "still holds") {
		t.Fatalf("restart before the database saw the reset: %v", err)
	}
	if err := f.S.RunFor(time.Second); err != nil {
		t.Fatal(err)
	}
	if !a.Closed() || !strings.Contains(b.Trace(), "C:SELECT 1 ZI") {
		t.Fatalf("killed client %q closed %v, survivor %q", a.Trace(), a.Closed(), b.Trace())
	}
	if s := f.Proxies[0].Engine.Snapshot(); s.InFlight.Value != 1 {
		t.Fatalf("the killed engine moved after its death: in flight %d", s.InFlight.Value)
	}
	if err := f.Restart(0); err != nil {
		t.Fatal(err)
	}
	c := probe(t, f, 0, 2)
	c.Query(slow)
	if err := f.S.RunFor(time.Second); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Trace(), "C:SELECT 1 ZI") {
		t.Fatalf("after the restart: %q", c.Trace())
	}
	for _, p := range []*workload.Probe{b, c} {
		p.Terminate()
		p.Close()
	}
	if err := f.Finish(); err != nil {
		t.Fatal(err)
	}
}

// TestFleetInvariantRefusesADatabaseHoldingMoreThanTheBudget proves the fleet invariant
// also bounds fakepg.ConnsOpen directly unless DirectClients is enabled.
func TestFleetInvariantRefusesADatabaseHoldingMoreThanTheBudget(t *testing.T) {
	for _, direct := range []bool{false, true} {
		f := fleet(t, []int{1, 1}, 2, 0)
		f.Cfg.DirectClients = direct
		var err error
		for range 3 {
			p := workload.NewProbe(f.Net, f.Fake.Addr(), proxysim.NetOptions())
			p.Startup(proxysim.BackendUser, proxysim.Database)
			if err == nil {
				err = f.S.RunFor(20 * time.Millisecond)
			}
		}
		if f.Fake.Snapshot().ConnsOpen.Value != 3 {
			t.Fatalf("premise: the database holds %d connections", f.Fake.Snapshot().ConnsOpen.Value)
		}
		if !direct && (err == nil || !strings.Contains(err.Error(), "fleet: the database holds 3 connections beside 0 cancel connections, above the fleet budget 2")) {
			t.Fatalf("a database above the budget: %v", err)
		}
		if direct && err != nil {
			t.Fatalf("direct clients counted against the fleet budget: %v", err)
		}
	}
}
