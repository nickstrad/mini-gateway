package e2e

import (
	"fmt"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/coalesce"
	"github.com/nickstrad/mini-gateway/internal/config"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/obs/simrun"
	"github.com/nickstrad/mini-gateway/internal/obs/simsrc"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/pool"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
	"github.com/nickstrad/mini-gateway/internal/sim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
	"github.com/nickstrad/mini-gateway/internal/sim/workload"
	"github.com/nickstrad/mini-gateway/internal/work"
)

// Shared workload, pool, admission, adaptive-limit, and rate-gate parameters
// for the tier S adaptive-limit and rate-gate scenarios.
const (
	LimitConns           = 32
	LimitDBCapacity      = 2
	LimitService         = 3 * time.Millisecond
	LimitThreshold       = 6 * time.Millisecond
	LimitMinInterval     = 5 * time.Millisecond
	LimitFloor           = 2
	LimitMaxStep         = 8
	LimitDialRate        = 200
	LimitFloodClients    = 200
	LimitFloodPerS       = 5000
	LimitQuietClients    = 4
	LimitQuietPerS       = 50
	LimitStallFrom       = 400 * time.Millisecond
	LimitStall           = 200 * time.Millisecond
	LimitStallExtra      = 200 * time.Millisecond
	LimitDuration        = 1200 * time.Millisecond
	LimitWindow          = 200 * time.Millisecond
	LimitQueueInterval   = 300 * time.Millisecond
	LimitQueueTarget     = 5 * time.Millisecond
	LimitTenantCap       = 64
	LimitTotalCap        = 512
	LimitFlush           = 200 * time.Millisecond
	LimitSettle          = 1 * time.Second
	LimitGateRate        = 100
	LimitGateBurst       = 4
	LimitGateFloodPerS   = 400
	LimitGateRun         = time.Second
	LimitGateQuietPerS   = 20
	LimitGateQuietCount  = 2
	LimitCalmPerS        = 400
	LimitCalmThreshold   = 60 * time.Millisecond
	LimitShortStall      = 50 * time.Millisecond
	LimitDefaultsIdle    = 5 * time.Second
	LimitDefaultsStartup = 512
)

// LimitReplyGrace is the maximum one-way simulated network delay; replies
// already on the wire when a stall starts can arrive up to this grace period later.
var LimitReplyGrace = oneWayLatencyBound()

func oneWayLatencyBound() time.Duration {
	l := proxysim.NetOptions().Down.Latency
	return l.Base + l.Jitter
}

// LimitStallFlush returns the virtual timestamp just past stall start plus
// LimitReplyGrace at which scenario runs flush metrics to anchor the no-rise window.
func LimitStallFlush() time.Duration { return LimitStallFrom + LimitReplyGrace + time.Nanosecond }

// LimitArm selects one scenario arm's shedding rule, traffic shape, adaptive or
// static limit mode, rate gate, coalescer setting, and optional fault plants.
type LimitArm struct {
	Name       string
	Rule       admission.RuleKind
	Flood      bool
	Static     bool
	Gate       bool
	Plant      admission.LimitPlant
	ProxyPlant proxy.Plant
	FloodPerS  int
	Threshold  time.Duration
	Coalesce   bool
}

// Standard arms for the stall, calm fall-and-recovery, control-law, and rate-gate scenarios.
var (
	LimitArmAdaptive = LimitArm{Name: "adaptive", Rule: admission.RuleTimeout, Flood: true}
	LimitArmAlone    = LimitArm{Name: "alone", Rule: admission.RuleTimeout}
	LimitArmStatic   = LimitArm{Name: "static", Rule: admission.RuleTimeout, Flood: true, Static: true}
	LimitArmLawAdapt = LimitArm{Name: "adaptive-control-law", Rule: admission.RuleControlLaw, Flood: true}
	LimitArmLawAlone = LimitArm{Name: "alone-control-law", Rule: admission.RuleControlLaw}
	LimitArmGateOn   = LimitArm{Name: "gate-on", Rule: admission.RuleTimeout, Flood: true, Gate: true}
	LimitArmGateOff  = LimitArm{Name: "gate-off", Rule: admission.RuleTimeout, Flood: true}
	LimitArmGateCoal = LimitArm{Name: "gate-on-coalesce", Rule: admission.RuleTimeout, Flood: true, Gate: true, Coalesce: true}
	LimitArmCalm     = LimitArm{Name: "calm", Rule: admission.RuleTimeout, Flood: true, FloodPerS: LimitCalmPerS, Threshold: LimitCalmThreshold}
)

// Scenario names for the noisy-neighbour stall and calm fall-and-recovery worlds.
const (
	LimitStallScenario = "limit-noisy-stall"
	LimitCalmScenario  = "limit-calm-stall"
)

// LimitKind distinguishes stall scenarios from rate-gate scenarios.
type LimitKind uint8

const (
	// LimitStallKind runs the noisy-neighbour or calm backend stall world.
	LimitStallKind LimitKind = iota + 1
	// LimitGateKind runs the per-tenant rate-gate workload without a backend stall.
	LimitGateKind
)

// LimitSpec fully describes one tier S adaptive-limit or rate-gate scenario run.
type LimitSpec struct {
	Scenario string
	Kind     LimitKind
	Arm      LimitArm
	Stall    bool
	Defaults bool
	StallLen time.Duration
}

// StallSpec builds a LimitSpec for a stall arm, routing LimitArmCalm to LimitCalmScenario.
func StallSpec(arm LimitArm) LimitSpec {
	scenario := LimitStallScenario
	if arm.Name == LimitArmCalm.Name {
		scenario = LimitCalmScenario
	}
	return LimitSpec{Scenario: scenario, Kind: LimitStallKind, Arm: arm, Stall: true}
}

// DefaultsSpec builds a binary-defaults stall spec tagged short- or long- by stall duration.
func DefaultsSpec(arm LimitArm, stall time.Duration) LimitSpec {
	length := "long"
	if stall < LimitStall {
		length = "short"
	}
	arm.Name = length + "-" + arm.Name
	return LimitSpec{Scenario: "limit-defaults-stall", Kind: LimitStallKind, Arm: arm, Stall: true, Defaults: true, StallLen: stall}
}

// DefaultsSpecs returns the five binary-defaults arms (short and long stalls).
func DefaultsSpecs() []LimitSpec {
	return []LimitSpec{DefaultsSpec(LimitArmAdaptive, LimitShortStall), DefaultsSpec(LimitArmAlone, LimitShortStall), DefaultsSpec(LimitArmAdaptive, LimitStall),
		DefaultsSpec(LimitArmStatic, LimitStall), DefaultsSpec(LimitArmAlone, LimitStall)}
}

// GateSpec builds a LimitSpec for one rate-gate scenario arm.
func GateSpec(arm LimitArm) LimitSpec {
	return LimitSpec{Scenario: "limit-rate-gate", Kind: LimitGateKind, Arm: arm}
}

// Fingerprint returns a deterministic string identifying s's configuration for run metadata.
func (s LimitSpec) Fingerprint() string {
	f := fmt.Sprintf("%s-%s-r%d-f%v-s%v-g%v-p%d-x%d-st%v", s.Scenario, s.Arm.Name, s.Arm.Rule, s.Arm.Flood, s.Arm.Static, s.Arm.Gate, s.Arm.Plant,
		s.Arm.ProxyPlant, s.Stall)
	if s.Defaults || s.StallLen != 0 {
		f += fmt.Sprintf("-defaults%v-stall%d", s.Defaults, s.StallLen)
	}
	if s.Arm.Coalesce {
		f += "-coalesce"
	}
	if s.Arm.FloodPerS != 0 || s.Arm.Threshold != 0 {
		f += fmt.Sprintf("-fr%d-th%d", s.Arm.FloodPerS, s.Arm.Threshold)
	}
	return f
}

func (s LimitSpec) engine() (proxy.Config, error) {
	if s.Defaults {
		return s.defaultsEngine()
	}
	c := proxy.Config{Connections: LimitConns, QueueCap: LimitTotalCap, MaxClients: 1024, MaxStartup: 512, Plant: s.Arm.ProxyPlant,
		Pool: &pool.Config{RatePerSec: LimitDialRate, MaxConnecting: 4, IdleTimeout: 5 * time.Second, MaxLifetime: 30 * time.Minute,
			CheckAfterIdle: 2 * time.Second, BreakerFailures: 3, BreakerOpenFor: time.Second, Seed: 7}}
	c.Timeouts.LimitThreshold = LimitThreshold
	if s.Arm.Threshold != 0 {
		c.Timeouts.LimitThreshold = s.Arm.Threshold
	}
	if s.Arm.Rule != 0 {
		c.Admission = admission.Config{Rule: s.Arm.Rule, Target: admission.Time(LimitQueueTarget), Interval: admission.Time(LimitQueueInterval),
			TenantCapacity: LimitTenantCap, Detail: true}
	}
	if !s.Arm.Static {
		c.Limit = admission.LimitConfig{Adaptive: true, Floor: LimitFloor, MaxStep: LimitMaxStep, MinInterval: admission.Time(LimitMinInterval),
			Plant: s.Arm.Plant}
	}
	if s.Arm.Gate {
		c.Rate = admission.GateConfig{Rate: LimitGateRate, Burst: LimitGateBurst}
	}
	// Keep the coalescer off in non-defaults stall arms so the flood's reads hit
	// the database at full rate instead of collapsing into shared flights.
	c.Coalesce, c.KeyScope = coalesce.Config{Mode: coalesce.ModeOff}, work.ScopeGlobal
	if s.Arm.Coalesce {
		c.Coalesce.Mode, c.Coalesce.Join = coalesce.ModeAuto, coalesce.JoinStrict
	}
	return c, nil
}

func (s LimitSpec) duration() time.Duration {
	if s.Kind == LimitGateKind {
		return LimitGateRun
	}
	return LimitDuration
}

func (s LimitSpec) floodPerS() int {
	if s.Kind == LimitGateKind {
		return LimitGateFloodPerS
	}
	if s.Arm.FloodPerS != 0 {
		return s.Arm.FloodPerS
	}
	return LimitFloodPerS
}

func (s LimitSpec) floodClients() int {
	if s.Kind == LimitGateKind {
		return 8
	}
	return LimitFloodClients
}

func (s LimitSpec) quiet() (clients, perS int) {
	if s.Kind == LimitGateKind {
		return LimitGateQuietCount, LimitGateQuietPerS
	}
	return LimitQuietClients, LimitQuietPerS
}

func (s LimitSpec) workload(addr string) workload.Config {
	cfg := workload.Config{Addr: addr, Options: proxysim.NetOptions()}
	qc, qr := s.quiet()
	qiv := time.Duration(int64(qc) * int64(time.Second) / int64(qr))
	quiet := workload.Tenant{Name: QuietTenant(0), Database: proxysim.Database, Clients: qc, Arrival: workload.ArrivalConstant, Interval: qiv,
		Requests: int(s.duration() / qiv), Spread: true, ConnectFirst: true, Keys: workload.Keys{N: 64}, Mix: writeMix()}
	if s.Arm.Flood {
		fc := s.floodClients()
		fiv := time.Duration(int64(fc) * int64(time.Second) / int64(s.floodPerS()))
		cfg.Tenants = append(cfg.Tenants, workload.Tenant{Name: FloodTenant(), Database: proxysim.Database, Clients: fc, Arrival: workload.ArrivalConstant,
			Interval: fiv, Requests: int(s.duration() / fiv), Spread: true, ConnectFirst: true, Keys: workload.Keys{N: 64}, Mix: readMix(),
			Backlog: workload.MaxBacklog})
	}
	cfg.Tenants = append(cfg.Tenants, quiet)
	return cfg
}

func (s LimitSpec) flushAt() []sim.Time {
	if !s.Stall || s.Defaults {
		return nil
	}
	return []sim.Time{sim.Time(LimitStallFlush())}
}

func (s LimitSpec) flushInterval() time.Duration {
	if s.Defaults {
		return LimitDuration + LimitSettle
	}
	return LimitFlush
}

func (s LimitSpec) service() fakepg.Service {
	sv := fakepg.Service{PerKind: []fakepg.KindTime{{Kind: fakepg.KindRead, Time: LimitService}, {Kind: fakepg.KindUpdate, Time: LimitService}}}
	if s.Stall {
		stall, extra := LimitStall, LimitStallExtra
		if s.StallLen != 0 {
			stall, extra = s.StallLen, s.StallLen
		}
		sv.Stalls = []fakepg.Stall{{From: sim.Time(LimitStallFrom), To: sim.Time(LimitStallFrom + stall), Extra: extra}}
	}
	return sv
}

// LimitTrace records the adaptive limit's trajectory across pre-stall, stall,
// and post-stall windows via a per-event simulator invariant hook.
type LimitTrace struct {
	AtStallStart int64
	PreOver      int64
	PreDecreases int64
	PreMin       int64
	PreMax       int64
	RoseInStall  bool
	RoseAt       time.Duration
	FallMin      int64
	FellAt       time.Duration
	MinAt        time.Duration
	RecoveredAt  time.Duration
	RecoverAfter int64
	minMark      int64
	last         int64
	seen         bool
}

// LimitRun holds the final snapshots, window checkpoints, trace, and optional
// CSV run output from one RunLimit execution.
type LimitRun struct {
	Spec    LimitSpec
	Seed    int64
	World   *proxysim.World
	Warm    workload.Snapshot
	Pre     workload.Snapshot
	Stalled workload.Snapshot
	Post    workload.Snapshot
	Late    workload.Snapshot
	Final   workload.Snapshot
	Adm     admission.Snapshot
	Engine  proxy.Snapshot
	Flush   *simrun.Run
	Trace   LimitTrace
}

func (r *LimitRun) watchLimit() error {
	e := r.World.Proxy.Engine
	tr := &r.Trace
	tr.PreMin, tr.FallMin = 1<<62, 1<<62
	from, to, effect := LimitStallFrom, LimitStallFrom+LimitStall, LimitStallFrom+LimitStall+2*LimitWindow
	return r.World.S.RegisterInvariant("limit-trace", func() error {
		l := e.AdaptiveLimit()
		if l == nil {
			return nil
		}
		now := time.Duration(r.World.S.Now())
		v := int64(l.Limit())
		s := l.Snapshot()
		done := s.SamplesUnder + s.SamplesOver
		if now < from {
			if now >= from-LimitWindow {
				tr.PreMin, tr.PreMax = min(tr.PreMin, v), max(tr.PreMax, v)
			}
			tr.AtStallStart, tr.PreOver, tr.PreDecreases = v, s.SamplesOver, s.DecreasesTotal()
		} else {
			if now > from+LimitReplyGrace && now <= to && tr.seen && v > tr.last {
				tr.RoseInStall, tr.RoseAt = true, now
			}
			if now <= effect && v < tr.FallMin {
				tr.FallMin, tr.MinAt, tr.minMark, tr.RecoveredAt = v, now, done, 0
			}
			if tr.FellAt == 0 && v < tr.AtStallStart {
				tr.FellAt = now
			}
			if tr.FellAt != 0 && tr.RecoveredAt == 0 && tr.MinAt > 0 && v >= tr.PreMin {
				tr.RecoveredAt, tr.RecoverAfter = now, done-tr.minMark
			}
		}
		tr.last, tr.seen = v, true
		return nil
	})
}

// RunLimit builds and runs a deterministic tier S world for spec and seed,
// optionally flushing metrics to dir, and checks engine and admission invariants.
func RunLimit(spec LimitSpec, seed int64, dir, replay string) (*LimitRun, error) {
	ec, err := spec.engine()
	if err != nil {
		return nil, err
	}
	w, err := proxysim.BuildWorld(proxysim.WorldConfig{Seed: seed, Scenario: spec.Scenario, Replay: replay, Tenants: 2,
		Fake: fakepg.Config{Rows: fairRows(), Service: spec.service(), MaxConnections: 64, Capacity: LimitDBCapacity}, Engine: ec})
	if err != nil {
		return nil, err
	}
	r := &LimitRun{Spec: spec, Seed: seed, World: w}
	if err := r.watchLimit(); err != nil {
		return nil, err
	}
	var wl *workload.Workload
	marks := []struct {
		at   time.Duration
		snap *workload.Snapshot
	}{{LimitStallFrom - LimitWindow, &r.Warm}, {LimitStallFrom, &r.Pre}, {LimitStallFrom + LimitStall, &r.Stalled}, {LimitStallFrom + LimitStall + LimitWindow, &r.Post},
		{LimitStallFrom + LimitStall + 2*LimitWindow, &r.Late}}
	run := func() error {
		wl, err = workload.New(w.Net, spec.workload(w.Proxy.Addr()))
		if err != nil {
			return err
		}
		wl.Start()
		var at time.Duration
		for _, m := range marks {
			if m.at > spec.duration() {
				break
			}
			if err := w.S.RunFor(m.at - at); err != nil {
				return err
			}
			at = m.at
			*m.snap = wl.Snapshot()
		}
		if err := w.S.RunFor(spec.duration() - at + LimitSettle); err != nil {
			return err
		}
		if err := w.Proxy.Finish(); err != nil {
			return err
		}
		r.Final = wl.Snapshot()
		r.Adm = w.Proxy.Engine.AdmissionSnapshot()
		r.Engine = w.Proxy.Engine.Snapshot()
		return nil
	}
	if dir == "" {
		err = run()
	} else {
		srcs := append(enginesrc.Sources(w.Proxy.Engine, nil), simsrc.Kernel(w.S), simsrc.Net(w.Net), simsrc.Fake(w.Fake),
			obs.NewSource(obs.ComponentWorkload, simsrc.WorkloadMetrics(), func() workload.Snapshot {
				if wl == nil {
					return workload.Snapshot{}
				}
				return wl.Snapshot()
			}, simsrc.MapWorkload))
		r.Flush, err = simrun.Custom(spec.Scenario, seed, spec.Fingerprint(), simrun.Options{Dir: dir, Arm: spec.Arm.Name, Replay: replay, Interval: spec.flushInterval(),
			FlushAt: spec.flushAt()},
			w.S, srcs, run)
	}
	if err != nil {
		return r, fmt.Errorf("%s/%s seed %d: %w", spec.Scenario, spec.Arm.Name, seed, err)
	}
	if err := w.S.Err(); err != nil {
		return r, err
	}
	if err := r.Engine.Check(); err != nil {
		return r, err
	}
	return r, r.Adm.Check()
}

// LimitScenarios returns the scenario names exercised by the adaptive-limit and
// rate-gate suites.
func LimitScenarios() []string {
	return []string{StallSpec(LimitArmAdaptive).Scenario, StallSpec(LimitArmCalm).Scenario, GateSpec(LimitArmGateOn).Scenario,
		DefaultsSpec(LimitArmAdaptive, LimitStall).Scenario}
}

func limitBaselineSpecs() []LimitSpec {
	specs := []LimitSpec{StallSpec(LimitArmAdaptive), StallSpec(LimitArmAlone), StallSpec(LimitArmStatic), StallSpec(LimitArmLawAdapt),
		StallSpec(LimitArmLawAlone), StallSpec(LimitArmCalm), GateSpec(LimitArmGateOn), GateSpec(LimitArmGateOff), GateSpec(LimitArmGateCoal)}
	return append(specs, DefaultsSpecs()...)
}

// limitShortBaselineSpecs returns the cheap scenario subset run by
// LimitBaseline when run is false, ensuring the rate gate's per-tenant metrics
// are emitted during short test runs.
func limitShortBaselineSpecs() []LimitSpec {
	return []LimitSpec{GateSpec(LimitArmGateOn)}
}

// LimitBaseline runs seed 1 of every limit and rate-gate arm when run is true,
// or limitShortBaselineSpecs otherwise, writing CSV output under dir and
// returning each arm's final snapshot.
func LimitBaseline(dir string, run bool) ([]obs.InstanceSnapshot, error) {
	var out []obs.InstanceSnapshot
	specs := limitShortBaselineSpecs()
	if run {
		specs = limitBaselineSpecs()
	}
	for _, sp := range specs {
		r, err := RunLimit(sp, 1, dir, "")
		if err == nil {
			err = r.Flush.Check()
		}
		if err != nil {
			return nil, err
		}
		out = append(out, r.Flush.Final)
	}
	return out, nil
}

const limitDefaultsFile = `{"database": {"address": "db:5432", "name": "app", "user": "gateway", "password": "pw"},
  "tenants": [{"user": "alice", "verifier": "SCRAM-SHA-256$4096:YWxpY2Utc2FsdC0xNmJ5dA==$wFsWRjw4CdurXhNfUCJ5TYgWLpm7VaVe1BnlT3YMkHQ=:kigZ7dHs129bcEpWRXAE1OULr7tdMHWVvgKrM5fmcQU="}]}`

type fixedRandom struct{}

func (fixedRandom) Uint64() uint64 { return 7 }

// BinaryDefaults parses a minimal JSON config through internal/config to obtain
// the exact proxy.Config defaults shipped by the binary.
func BinaryDefaults() (proxy.Config, error) {
	f, err := config.Parse([]byte(limitDefaultsFile))
	if err != nil {
		return proxy.Config{}, err
	}
	full, err := f.Proxy(fixedRandom{}, pgwire.NewKeyIssuer(fixedRandom{}))
	if err != nil {
		return proxy.Config{}, err
	}
	return proxy.Config{Connections: full.Connections, QueueCap: full.QueueCap, MaxClients: full.MaxClients, MaxStartup: full.MaxStartup,
		ReplyBufferCap: full.ReplyBufferCap, Timeouts: full.Timeouts, Reset: full.Reset, Reseed: full.Reseed, Pool: full.Pool,
		Admission: full.Admission, Fairness: full.Fairness, Limit: full.Limit, Rate: full.Rate, Coalesce: full.Coalesce, KeyScope: full.KeyScope,
		Retry: full.Retry}, nil
}

func (s LimitSpec) defaultsEngine() (proxy.Config, error) {
	c, err := BinaryDefaults()
	if c.Pool != nil {
		p := *c.Pool
		// Shorten idle timeout only to speed post-run drain; nothing idles 5s during the 1.2s workload.
		p.IdleTimeout = min(p.IdleTimeout, LimitDefaultsIdle)
		c.Pool = &p
	}
	// Raise startup cap so all 204 clients connect at t=0 without 53300 startup refusals.
	c.MaxStartup = max(c.MaxStartup, LimitDefaultsStartup)
	c.Plant = s.Arm.ProxyPlant
	if s.Arm.Static {
		c.Limit = admission.LimitConfig{}
	}
	return c, err
}

func fullStack(c *proxy.Config) {
	c.Limit = admission.LimitConfig{Adaptive: true}
	if c.Pool == nil {
		c.Pool = corePool(nil)
	}
}
