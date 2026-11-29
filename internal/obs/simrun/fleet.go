package simrun

import (
	"errors"
	"fmt"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/csvflush"
	"github.com/nickstrad/mini-gateway/internal/sim"
)

// FleetInstance pairs an instance ID with the observability sources collected for it.
type FleetInstance struct {
	ID      string
	Sources []obs.Source
}

// FleetRun captures collectors, final snapshots, and flushed CSV outputs for a multi-instance run.
type FleetRun struct {
	Collectors []*obs.Collector
	Final      []obs.InstanceSnapshot
	RunDir     string
	RunID      string
	CSV        *csvflush.Writer
	Publishes  int64
	PublishAt  []sim.Time
}

// Fleet executes a multi-instance simulated scenario, publishing and flushing all
// instances together on each interval tick, at explicit opt.FlushAt times, and at
// start and completion.
func Fleet(scenario string, seed int64, fingerprint string, opt Options, s *sim.Sim, instances []FleetInstance, run func() error) (*FleetRun, error) {
	if opt.Interval <= 0 {
		opt.Interval = CustomInterval
	}
	if opt.Arm == "" {
		opt.Arm = DefaultArm
	}
	if opt.Dir == "" || len(instances) == 0 {
		return nil, errors.New("simrun: a fleet run needs a CSV directory and at least one instance")
	}
	r := &FleetRun{RunID: RunID(scenario, seed, opt.Arm)}
	cfg := csvflush.Config{Dir: opt.Dir, Strict: true, Clock: func() int64 { return int64(s.Now()) }, Run: csvflush.RunInfo{RunID: r.RunID,
		Scenario: scenario, Tier: csvflush.TierSim, Seed: seed, Arm: opt.Arm, Instances: int64(len(instances)), Build: Build,
		ConfigFingerprint: fingerprint}}
	if opt.CSV != nil {
		opt.CSV(&cfg)
	}
	w, err := csvflush.New(cfg)
	if err != nil {
		return nil, err
	}
	r.CSV, r.RunDir = w, w.RunDir()
	for _, in := range instances {
		c := obs.NewCollector(obs.Config{Instance: in.ID, Build: Build, ConfigFingerprint: fingerprint, Detail: !opt.DetailOff})
		for _, src := range in.Sources {
			if err := c.Register(src); err != nil {
				return nil, errors.Join(fmt.Errorf("instance %s: %w", in.ID, err), w.Close())
			}
		}
		r.Collectors = append(r.Collectors, c)
	}
	var errs []error
	publish := func() {
		snaps := make([]obs.InstanceSnapshot, 0, len(r.Collectors))
		for _, c := range r.Collectors {
			snap, err := c.Publish()
			if err != nil {
				errs = append(errs, err)
				continue
			}
			snaps = append(snaps, snap)
		}
		if err := w.Flush(snaps...); err != nil {
			errs = append(errs, err)
		}
		r.Publishes++
		r.PublishAt = append(r.PublishAt, s.Now())
	}
	var tick func()
	tick = func() {
		if opt.StopFlushing != nil && opt.StopFlushing() {
			return
		}
		publish()
		if r.Publishes < MaxPublishes {
			t := s.After(opt.Interval, tick)
			t.MarkBackground()
		}
	}
	publish()
	t := s.After(opt.Interval, tick)
	t.MarkBackground()
	for _, at := range opt.FlushAt {
		ft := s.At(at, publish)
		ft.MarkBackground()
	}
	rerr := run()
	publish()
	for _, c := range r.Collectors {
		last, _ := c.Last()
		r.Final = append(r.Final, last)
	}
	cerr := w.Close()
	return r, errors.Join(rerr, errors.Join(errs...), cerr)
}

// Check verifies that the flushed CSV files round-trip to every instance's Final snapshot.
func (r *FleetRun) Check() error { return csvflush.RoundTrip(r.RunDir, r.Final...) }

func (o Options) instance() string {
	if o.Instance == "" {
		return Instance
	}
	return o.Instance
}

func (o Options) instances() int64 {
	if o.Instances < 1 {
		return 1
	}
	return int64(o.Instances)
}
