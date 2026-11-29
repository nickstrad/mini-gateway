package e2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/coalesce"
	"github.com/nickstrad/mini-gateway/internal/config"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/admsrc"
	"github.com/nickstrad/mini-gateway/internal/obs/clssrc"
	"github.com/nickstrad/mini-gateway/internal/obs/coalsrc"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/obs/fleetsrc"
	"github.com/nickstrad/mini-gateway/internal/obs/poolsrc"
	"github.com/nickstrad/mini-gateway/internal/obs/retrysrc"
	"github.com/nickstrad/mini-gateway/internal/obs/simrun"
	"github.com/nickstrad/mini-gateway/internal/obs/simsrc"
	"github.com/nickstrad/mini-gateway/internal/obs/wiresrc"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/pool"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
	"github.com/nickstrad/mini-gateway/internal/retry"
	"github.com/nickstrad/mini-gateway/internal/sim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
)

const (
	// FleetN is the default instance count for multi-instance fleet scenarios.
	FleetN              = 3
	fleetSeeds          = 2
	fleetSeedsEnv       = "MG_FLEET_SEEDS"
	fleetFlush          = time.Second
	fleetLogCap         = 1 << 17
	fleetFakeConns      = 512
	fleetTenantVerifier = "SCRAM-SHA-256$4096:YWxpY2Utc2FsdC0xNmJ5dA==$wFsWRjw4CdurXhNfUCJ5TYgWLpm7VaVe1BnlT3YMkHQ=:kigZ7dHs129bcEpWRXAE1OULr7tdMHWVvgKrM5fmcQU="
)

// FleetBudget holds the fleet-wide connection, dial-rate, and database max budgets
// written into each simulated instance's JSON configuration.
type FleetBudget struct {
	Connections int
	RatePerS    int
	Max         int
}

// FleetArm selects a scenario variant (such as base, undivided budgets, drain off,
// direct-to-database, or fault-injected canaries).
type FleetArm struct {
	Name       string
	Undivided  bool
	DrainOff   bool
	Plant      proxy.Plant
	PoolPlant  pool.Plant
	FleetPlant proxysim.FleetPlant
	Direct     bool
	Instances  int
	Edits      map[string]any
	RetryPlant retry.Plant
}

// EventKind identifies a scheduled lifecycle event on a fleet instance.
type EventKind uint8

const (
	// EventKill abruptly kills an instance via proxysim.Fleet.Kill.
	EventKill EventKind = iota + 1
	// EventRestart launches a replacement harness for a dead instance.
	EventRestart
	// EventDrain initiates a graceful drain (or immediate stop when Arm.DrainOff is set).
	EventDrain
)

// FleetEvent schedules a kill, restart, or drain on Instance at virtual time At.
type FleetEvent struct {
	At       time.Duration
	Kind     EventKind
	Instance int
}

// FleetSpec completely describes a deterministic multi-instance fleet scenario.
type FleetSpec struct {
	Scenario string
	Arm      FleetArm
	Budget   FleetBudget
	Edits    map[string]any
	Tenants  int
	Rows     []fakepg.Row
	Service  fakepg.Service
	Faults   []sim.Fault
	Clients  []FleetClientSpec
	Events   []FleetEvent
	Duration time.Duration
	Flush    time.Duration
	Fake     int
	Gate     string
	Limits   bool
	Settle   time.Duration
	OnStart  func(*FleetResult)
	FlushAt  []time.Duration
	Relay    *RelayPlan
	Watch    func(*FleetResult) error
}

// FleetResult holds the simulated fleet, parsed configs, client outcomes, flushed CSV
// metadata, and recorded event traces after a fleet scenario runs.
type FleetResult struct {
	Spec      FleetSpec
	Seed      int64
	Fleet     *proxysim.Fleet
	Files     []*config.File
	Clients   []FleetClientResult
	Flush     *simrun.FleetRun
	Dials     []sim.Time
	Gauges    []fleetSample
	Stops     []sim.Time
	Drained   []sim.Time
	Signalled []sim.Time
	errs      []error
	clients   []*fleetClient
	rng       *rand.Rand
	Allows    [][]sim.Time
	gateSeen  []int64
	LimitLow  []int64
	LimitSum  int64
	Ceilings  int64
	Ceiling   []sim.Time
	lowSeen   []bool
	Merged    int
	Sizes     [][]int64
	settled   bool
	Relay     *retryRelay
	Retry     *FleetRetry
}

type fleetSample struct {
	At     sim.Time
	Limits []int64
	Queued []int64
}

func (s FleetSpec) instances() int {
	if s.Arm.Instances > 0 {
		return s.Arm.Instances
	}
	return FleetN
}

func (s FleetSpec) fleetJSON(i int) ([]byte, error) {
	n := s.instances()
	declared := n
	if s.Arm.Undivided {
		declared = 1
	}
	doc := map[string]any{
		"instance": proxysim.FleetInstance(i),
		"database": map[string]any{"address": "db:5432", "name": "app", "user": "gateway", "password": "pw"},
		"tenants":  []any{map[string]any{"user": "alice", "verifier": fleetTenantVerifier}},
		"fleet": map[string]any{"instances": declared, "backend_connections": s.budgetFor(n), "connect_rate_per_s": s.rateFor(n),
			"backend_max_connections": s.Budget.Max},
	}
	for _, edits := range []map[string]any{s.Edits, s.Arm.Edits} {
		for k, v := range edits {
			setPath(doc, k, v)
		}
	}
	return json.Marshal(doc)
}

func (s FleetSpec) budgetFor(n int) int {
	if s.Arm.Undivided {
		return s.Budget.Connections
	}
	return s.Budget.Connections * n / FleetN
}

func (s FleetSpec) rateFor(n int) int {
	if s.Arm.Undivided {
		return s.Budget.RatePerS
	}
	return max(s.Budget.RatePerS*n/FleetN, n)
}

func setPath(m map[string]any, key string, v any) {
	for {
		i := indexByte(key, '.')
		if i < 0 {
			m[key] = v
			return
		}
		next, ok := m[key[:i]].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[key[:i]] = next
		}
		m, key = next, key[i+1:]
	}
}

func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

// FleetEngine parses a JSON config file through internal/config and returns the
// derived proxy.Config and parsed File used to build one simulated fleet instance.
func FleetEngine(b []byte) (proxy.Config, *config.File, error) {
	f, err := config.Parse(b)
	if err != nil {
		return proxy.Config{}, nil, err
	}
	full, err := f.Proxy(fixedRandom{}, pgwire.NewKeyIssuer(fixedRandom{}))
	if err != nil {
		return proxy.Config{}, nil, err
	}
	return proxy.Config{Connections: full.Connections, QueueCap: full.QueueCap, MaxClients: full.MaxClients, MaxStartup: full.MaxStartup,
		ReplyBufferCap: full.ReplyBufferCap, Timeouts: full.Timeouts, Reset: full.Reset, Reseed: full.Reseed, Pool: full.Pool,
		Admission: full.Admission, Fairness: full.Fairness, Limit: full.Limit, Rate: full.Rate, Coalesce: full.Coalesce, KeyScope: full.KeyScope,
		Retry: full.Retry}, f, nil
}

func (s FleetSpec) engines() ([]proxy.Config, []*config.File, error) {
	var cfgs []proxy.Config
	var files []*config.File
	for i := range s.instances() {
		b, err := s.fleetJSON(i)
		if err != nil {
			return nil, nil, err
		}
		c, f, err := FleetEngine(b)
		if err != nil {
			return nil, nil, fmt.Errorf("instance %d: %w", i, err)
		}
		c.Plant |= s.Arm.Plant
		c.Retry.Plant |= s.Arm.RetryPlant
		if c.Pool != nil {
			p := *c.Pool
			p.Plant |= s.Arm.PoolPlant
			c.Pool = &p
		}
		cfgs, files = append(cfgs, c), append(files, f)
	}
	return cfgs, files, nil
}

func (s FleetSpec) fleetBudget() int64 {
	if s.Arm.Undivided {
		return 0
	}
	return int64(s.Budget.Connections * s.instances() / FleetN)
}

// BuildFleetRun parses configs, constructs the simulated fleet and optional relay,
// injects configured faults, and registers the per-step fleet observer invariant.
func BuildFleetRun(spec FleetSpec, seed int64, replay string) (*FleetResult, error) {
	engines, files, err := spec.engines()
	if err != nil {
		return nil, err
	}
	fakeConns := fleetFakeConns
	if spec.Fake > 0 {
		fakeConns = spec.Fake
	}
	fake := fakepg.Config{Rows: spec.Rows, Service: spec.Service, MaxConnections: fakeConns,
		StatementLog: fakepg.LogConfig{Cap: fleetLogCap}, WriteLog: fakepg.LogConfig{Cap: fleetLogCap}}
	fc := proxysim.FleetConfig{Seed: seed, Scenario: spec.Scenario, Replay: replay, Tenants: spec.Tenants,
		Fake: fake, Engines: engines, Budget: spec.fleetBudget(), Plant: spec.Arm.FleetPlant, DirectClients: spec.Arm.Direct}
	var relay *retryRelay
	if spec.Relay != nil {
		relay = newRetryRelay(*spec.Relay)
		fc.DBAddr, fc.BeforeProxy = retryAddr, relay.listen
	}
	f, err := proxysim.BuildFleet(fc)
	if err != nil {
		return nil, err
	}
	for _, fault := range spec.Faults {
		f.S.InjectAt(fault)
	}
	r := &FleetResult{Spec: spec, Seed: seed, Fleet: f, Files: files, Relay: relay}
	if err := f.S.RegisterInvariant("e2e.fleet-dials", r.watch); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *FleetResult) watch() error {
	var dials int64
	for i := range r.Fleet.Proxies {
		for _, h := range r.Fleet.Generations(i) {
			dials += h.Engine.PoolDials()
		}
	}
	for int64(len(r.Dials)) < dials {
		r.Dials = append(r.Dials, r.Fleet.S.Now())
	}
	if r.Spec.Gate != "" {
		r.watchGate()
	}
	if r.Spec.Watch != nil {
		if err := r.Spec.Watch(r); err != nil {
			return err
		}
	}
	if r.Spec.Limits {
		return r.watchLimits()
	}
	return nil
}

func (r *FleetResult) watchGate() {
	n := len(r.Fleet.Proxies)
	if r.Allows == nil {
		r.Allows, r.gateSeen = make([][]sim.Time, n), make([]int64, n)
	}
	for i, h := range r.Fleet.Proxies {
		g := h.Engine.RateGate()
		if g == nil {
			continue
		}
		var allows int64
		for _, row := range g.Snapshot().PerTenant {
			if row.Tenant == r.Spec.Gate {
				allows = row.Allows
			}
		}
		for ; r.gateSeen[i] < allows; r.gateSeen[i]++ {
			r.Allows[i] = append(r.Allows[i], r.Fleet.S.Now())
		}
	}
}

func (r *FleetResult) watchLimits() error {
	n := len(r.Fleet.Proxies)
	if r.LimitLow == nil {
		r.LimitLow, r.Ceiling, r.lowSeen = make([]int64, n), make([]sim.Time, n), make([]bool, n)
	}
	var sum, ceilings int64
	for i, h := range r.Fleet.Proxies {
		l := h.Engine.AdaptiveLimit()
		if l == nil {
			continue
		}
		s := l.Snapshot()
		sum += s.Limit
		ceilings += s.Ceiling
		if r.LimitLow[i] == 0 || s.Limit < r.LimitLow[i] {
			r.LimitLow[i] = s.Limit
		}
		if s.Limit < s.Ceiling {
			r.lowSeen[i] = true
			r.Ceiling[i] = 0
		} else if r.lowSeen[i] && r.Ceiling[i] == 0 {
			r.Ceiling[i] = r.Fleet.S.Now()
		}
	}
	r.LimitSum, r.Ceilings = max(r.LimitSum, sum), ceilings
	if sum > ceilings {
		return fmt.Errorf("fleet: the adaptive limits sum to %d, above the sum of their ceilings %d", sum, ceilings)
	}
	return nil
}

func (r *FleetResult) sources(i int) []obs.Source {
	f := r.Fleet
	eng := func() *proxy.Engine { return f.Proxies[i].Engine }
	file := r.Files[i]
	out := []obs.Source{
		enginesrc.Source(func() proxy.Snapshot { return eng().Snapshot() }, nil),
		poolsrc.Source(func() pool.Snapshot { s, _ := eng().PoolSnapshot(); return s }),
		wiresrc.Source(func() pgwire.WireSnapshot { return eng().WireSnapshot() }),
		clssrc.Source(func() clssrc.Snapshot {
			e := eng()
			return clssrc.Snapshot{Classifier: e.ClassifierSnapshot(), Replies: e.ReplySnapshot(), Sync: e.SyncSnapshot()}
		}),
		admsrc.Source(func() admission.Snapshot { return eng().AdmissionSnapshot() }),
		coalsrc.Source(func() coalesce.Snapshot { return eng().CoalesceSnapshot() }),
		retrysrc.Source(func() retry.Snapshot { s, _ := eng().RetrySnapshot(); return s }),
		fleetsrc.Source(file.FleetSnapshot),
	}
	if i == 0 {
		out = append(out, simsrc.Kernel(f.S), simsrc.Net(f.Net), simsrc.Fake(f.Fake), r.clientSource())
	}
	return out
}

// RunFleet executes spec on seed, optionally flushing per-instance CSVs and merged
// fleet CSVs into dir, and returns the completed FleetResult.
func RunFleet(spec FleetSpec, seed int64, dir, replay string) (*FleetResult, error) {
	r, err := BuildFleetRun(spec, seed, replay)
	if err != nil {
		return nil, err
	}
	run := func() error {
		r.startClients()
		r.schedule()
		if spec.OnStart != nil {
			spec.OnStart(r)
		}
		if err := r.Fleet.S.RunFor(spec.Duration); err != nil {
			return err
		}
		r.stopClients()
		if err := r.Fleet.S.RunFor(spec.settle()); err != nil {
			return err
		}
		r.settled = true
		return errors.Join(errors.Join(r.errs...), r.Fleet.Finish())
	}
	if dir == "" {
		return r, run()
	}
	var ins []simrun.FleetInstance
	for i := range r.Fleet.Proxies {
		ins = append(ins, simrun.FleetInstance{ID: proxysim.FleetInstance(i), Sources: r.sources(i)})
	}
	interval := fleetFlush
	if spec.Flush > 0 {
		interval = spec.Flush
	}
	arm := spec.Arm.Name
	if arm == "" {
		arm = simrun.DefaultArm
	}
	var at []sim.Time
	for _, d := range spec.FlushAt {
		at = append(at, sim.Time(d))
	}
	r.Flush, err = simrun.Fleet(spec.Scenario, seed, r.Files[0].Fingerprint(), simrun.Options{Dir: dir, Arm: arm, Replay: replay,
		Interval: interval, FlushAt: at, StopFlushing: func() bool { return r.settled }}, r.Fleet.S, ins, run)
	if err != nil {
		return r, err
	}
	if err := r.Flush.Check(); err != nil {
		return r, err
	}
	flushed, err := FlushedFinals(r.Flush.RunDir, r.Flush.Final)
	if err != nil {
		return r, err
	}
	r.Merged, err = WriteMerge(r.Flush.RunDir, r.Flush.RunID, r.Flush.Collectors[0].Registry(), flushed)
	return r, err
}

const fleetSettle = 5 * time.Second

func (s FleetSpec) settle() time.Duration {
	if s.Settle > 0 {
		return s.Settle
	}
	return fleetSettle
}

func (r *FleetResult) schedule() {
	f := r.Fleet
	for _, ev := range r.Spec.Events {
		ev := ev
		f.S.At(sim.Time(ev.At), func() { r.apply(ev) })
	}
}

func (r *FleetResult) apply(ev FleetEvent) {
	f := r.Fleet
	switch ev.Kind {
	case EventKill:
		f.Kill(ev.Instance)
		r.Stops = append(r.Stops, f.S.Now())
	case EventRestart:
		if err := f.Restart(ev.Instance); err != nil {
			r.errs = append(r.errs, err)
		}
	case EventDrain:
		r.Signalled = append(r.Signalled, f.S.Now())
		if r.Spec.Arm.DrainOff {
			r.stop(ev.Instance)
			return
		}
		f.Proxies[ev.Instance].Drain(func() {
			r.Drained = append(r.Drained, f.S.Now())
			r.stop(ev.Instance)
		})
	}
}

func (r *FleetResult) stop(i int) {
	if err := r.Fleet.Stop(i); err != nil {
		r.errs = append(r.errs, fmt.Errorf("instance %d after its stop: %w", i, err))
	}
	r.Stops = append(r.Stops, r.Fleet.S.Now())
}

// Engines returns the final proxy.Snapshot for every instance generation in the run.
func (r *FleetResult) Engines() []proxy.Snapshot {
	var out []proxy.Snapshot
	for i := range r.Fleet.Proxies {
		for _, h := range r.Fleet.Generations(i) {
			out = append(out, h.Engine.Snapshot())
		}
	}
	return out
}

// EngineSum returns a proxy.Snapshot summing additive counters across every instance generation.
func (r *FleetResult) EngineSum() proxy.Snapshot {
	var t proxy.Snapshot
	for _, s := range r.Engines() {
		t.Received += s.Received
		t.Completed += s.Completed
		t.Failed += s.Failed
		t.Shed += s.Shed
		t.Rejected += s.Rejected
		t.ReqCut += s.ReqCut
		t.TxCut += s.TxCut
		t.DrainRequests += s.DrainRequests
		t.DrainServed += s.DrainServed
		t.DrainRefused += s.DrainRefused
		t.DrainTimedOut += s.DrainTimedOut + s.DrainTxTimedOut
		t.DrainCut += s.DrainCut + s.DrainTxCut
		t.DrainOther += s.DrainOther
		t.DrainStarts += s.DrainStarts
		t.RetryAsked += s.RetryAsked
		t.DBDials += s.DBDials
	}
	return t
}

// MaxInWindow returns the maximum number of sorted timestamps falling inside any half-open interval of length w.
func MaxInWindow(times []sim.Time, w time.Duration) int {
	best, j := 0, 0
	for i := range times {
		for times[i].Sub(times[j]) >= w {
			j++
		}
		best = max(best, i-j+1)
	}
	return best
}

func sortedTimes(ts []sim.Time) []sim.Time {
	out := slices.Clone(ts)
	slices.Sort(out)
	return out
}
