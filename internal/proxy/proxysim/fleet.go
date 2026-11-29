package proxysim

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/sim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
	"github.com/nickstrad/mini-gateway/internal/sim/simnet"
)

type FleetPlant uint8

const (
	FleetPlantSumsOne FleetPlant = 1 << iota
)

type FleetConfig struct {
	Seed      int64
	Scenario  string
	Replay    string
	Tenants   int
	Fake      fakepg.Config
	Engines   []proxy.Config
	Options   simnet.Options
	DBOptions simnet.Options
	Budget    int64
	Plant     FleetPlant
	Tap       func(sim.Record)

	DirectClients bool

	DBAddr      string
	BeforeProxy func(*simnet.Net, *fakepg.Server) error
}

type Fleet struct {
	S       *sim.Sim
	Net     *simnet.Net
	Fake    *fakepg.Server
	Proxies []*Harness
	Cfg     FleetConfig
	gone    []*Harness
	tenants *pgwire.TenantTable
	starts  []int
	peak    int64
	peakAt  sim.Time
	cancels int64
}

func FleetName(i int) string { return "proxy-" + strconv.Itoa(i+1) }

func FleetInstance(i int) string { return "sim-" + strconv.Itoa(i+1) }

func BuildFleet(cfg FleetConfig) (*Fleet, error) {
	if len(cfg.Engines) == 0 {
		return nil, errors.New("proxysim: a fleet needs at least one engine")
	}
	if cfg.Tenants <= 0 {
		cfg.Tenants = DefaultTenants
	}
	if cfg.Options.Window == 0 {
		cfg.Options = NetOptions()
	}
	if cfg.DBOptions.Window == 0 {
		cfg.DBOptions = cfg.Options
	}
	s := sim.New(sim.Config{Seed: cfg.Seed, Scenario: cfg.Scenario, Replay: cfg.Replay})
	if cfg.Tap != nil {
		s.SetTraceTap(cfg.Tap)
	}
	net := simnet.New(s)
	fc := cfg.Fake
	fc.Users = append(fc.Users, BackendUser)
	for i := 0; i < cfg.Tenants; i++ {
		fc.Users = append(fc.Users, TenantName(i))
	}
	fc.Databases = append(fc.Databases, Database)
	if fc.Options.Window == 0 {
		fc.Options = cfg.Options
	}
	srv, err := fakepg.New(net, fc)
	if err != nil {
		return nil, err
	}
	tt, err := TenantTable(cfg.Tenants)
	if err != nil {
		return nil, err
	}
	if cfg.BeforeProxy != nil {
		if err := cfg.BeforeProxy(net, srv); err != nil {
			return nil, err
		}
	}
	f := &Fleet{S: s, Net: net, Fake: srv, Cfg: cfg, tenants: tt, starts: make([]int, len(cfg.Engines))}
	for i := range cfg.Engines {
		h, err := f.start(i, FleetName(i))
		if err != nil {
			return nil, err
		}
		f.Proxies = append(f.Proxies, h)
	}
	if err := s.RegisterInvariant("proxysim.fleet", f.invariant); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *Fleet) engineConfig(i int) proxy.Config {
	ec := f.Cfg.Engines[i]
	ec.Client.Tenants = f.tenants
	ec.Client.Database = Database
	ec.Client.Auth = pgwire.AuthTrustForTestsOnly
	ec.Backend.User = BackendUser
	ec.Backend.Database = Database
	ec.Backend.Password = BackendPass
	return ec
}

func (f *Fleet) start(i int, name string) (*Harness, error) {
	return New(f.Net, Config{Addr: FleetName(i), Name: name, DBAddr: f.dbAddr(), Options: f.Cfg.DBOptions, Engine: f.engineConfig(i)})
}

func (f *Fleet) dbAddr() string {
	if f.Cfg.DBAddr != "" {
		return f.Cfg.DBAddr
	}
	return f.Fake.Addr()
}

func (f *Fleet) Addr(i int) string { return FleetName(i) }

func (f *Fleet) Addrs() []string {
	out := make([]string, len(f.Proxies))
	for i := range out {
		out[i] = f.Addr(i)
	}
	return out
}

func (f *Fleet) Live(i int) bool { return !f.Proxies[i].dead }

func (f *Fleet) Kill(i int) { f.Proxies[i].Kill() }

func (f *Fleet) Restart(i int) error {
	old := f.Proxies[i]
	if !old.dead {
		return fmt.Errorf("proxysim: instance %d is running", i)
	}
	var others int64
	for j, h := range f.Proxies {
		if j != i {
			others += h.Engine.DBInUse() + h.Engine.CancelsOpen()
		}
	}
	if open := f.Fake.Snapshot().ConnsOpen.Value; open > others {
		return fmt.Errorf("proxysim: restart of instance %d while the database still holds %d connections, the live instances %d", i, open, others)
	}
	f.starts[i]++
	h, err := f.start(i, FleetName(i)+"-r"+strconv.Itoa(f.starts[i]))
	if err != nil {
		return err
	}
	f.gone = append(f.gone, old)
	f.Proxies[i] = h
	return nil
}

func (f *Fleet) InUse() (pooled, cancels int64) {
	for i, h := range f.Proxies {
		if f.Cfg.Plant&FleetPlantSumsOne != 0 && i > 0 {
			break
		}
		pooled += h.Engine.DBInUse()
		cancels += h.Engine.CancelsOpen()
	}
	return pooled, cancels
}

func (f *Fleet) invariant() error {
	pooled, cancels := f.InUse()
	if pooled > f.peak {
		f.peak, f.peakAt = pooled, f.S.Now()
	}
	f.cancels = max(f.cancels, pooled+cancels)
	if f.Cfg.Budget > 0 && pooled > f.Cfg.Budget {
		return fmt.Errorf("fleet: %d database connections open or connecting over %d instances, above the fleet budget %d", pooled,
			len(f.Proxies), f.Cfg.Budget)
	}
	return f.databaseBound()
}

func (f *Fleet) databaseBound() error {
	if f.Cfg.Budget <= 0 || f.Cfg.DirectClients || f.Cfg.Plant&FleetPlantSumsOne != 0 {
		return nil
	}
	var cancels int64
	for _, h := range f.gone {
		cancels += h.Engine.CancelsOpen()
	}
	for _, h := range f.Proxies {
		cancels += h.Engine.CancelsOpen()
	}
	if open := f.Fake.Snapshot().ConnsOpen.Value; open-cancels > f.Cfg.Budget {
		return fmt.Errorf("fleet: the database holds %d connections beside %d cancel connections, above the fleet budget %d", open-cancels,
			cancels, f.Cfg.Budget)
	}
	return nil
}

func (f *Fleet) Peak() (int64, sim.Time) { return f.peak, f.peakAt }

func (f *Fleet) PeakWithCancels() int64 { return f.cancels }

func (f *Fleet) Finish() error {
	if err := f.S.RunUntilQuiet(); err != nil {
		return err
	}
	var errs []error
	for _, h := range f.Proxies {
		if !h.dead {
			errs = append(errs, h.Engine.Quiesce())
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	for _, h := range f.Proxies {
		if !h.dead {
			h.Shutdown()
		}
	}
	if err := f.S.RunUntilQuiet(); err != nil {
		return err
	}
	if err := f.S.CheckQuiesce(); err != nil {
		return err
	}
	return f.S.Verify()
}

func (f *Fleet) Stop(i int) error { return f.Proxies[i].Stop() }

func (f *Fleet) Generations(i int) []*Harness {
	var out []*Harness
	for _, h := range f.gone {
		if h.cfg.Addr == FleetName(i) {
			out = append(out, h)
		}
	}
	return append(out, f.Proxies[i])
}
