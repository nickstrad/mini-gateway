package e2e

import (
	"context"
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/loadgen"
	"github.com/nickstrad/mini-gateway/internal/loadgen/live"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
)

// Scenario name, instance name, and load/sampling parameters for the tier R 10x overload test.
const (
	OverloadScenario   = "tierr-overload"
	OverloadInstance   = "gw-overload"
	overloadConns      = 4
	overloadSleepUs    = 20_000
	overloadFactor     = 10
	overloadClients    = 64
	overloadQueueCap   = 32
	overloadLength     = 12 * time.Second
	overloadLeakLength = 6 * time.Second
	overloadPeriod     = time.Second
	overloadDrain      = 2 * time.Second
	overloadSampleTick = 50 * time.Millisecond
	overloadBackBy     = 15 * time.Second
	overloadSentFloor  = 95
	overloadStartBy    = 30 * time.Second
	leakTick           = 100 * time.Millisecond
	leakGoroutines     = 50
	leakBytes          = 2 << 20
	leakFiles          = 2
)

var overloadTolerance = LevelTolerance{Goroutines: overloadClients / 2, HeapInuse: 16 << 20, OpenFDs: 8}

const overloadBaselineTolerance = 4

func overloadCapacity() int64 { return overloadConns * 1_000_000 / overloadSleepUs }

func overloadRate() int64 { return overloadFactor * overloadCapacity() }

func overloadOpts() GatewayOpts {
	return GatewayOpts{Scenario: OverloadScenario, Instance: OverloadInstance, Conns: overloadConns, Tenants: 1, QueueCap: overloadQueueCap,
		Queue: map[string]any{"tenant_capacity": overloadQueueCap}}
}

// OverloadPoints returns the three evenly spaced sample instants (each a third
// of length minus half a period) at which ProcessLevel is checked during overload.
func OverloadPoints(length time.Duration) [3]time.Duration {
	var out [3]time.Duration
	for i := range out {
		out[i] = length*time.Duration(i+1)/3 - overloadPeriod/2
	}
	return out
}

type overloadResult struct {
	baseline int64
	points   [3]ProcessLevel
	samples  [3]obs.InstanceSnapshot
	peak     obs.InstanceSnapshot
	load     loadgen.Snapshot
	back     int64
	returned bool
	backIn   time.Duration
}

type leakPlant struct {
	stop  chan struct{}
	done  chan struct{}
	mu    sync.Mutex
	held  [][]byte
	files []*os.File
	block chan struct{}
	wg    sync.WaitGroup
}

func startLeak() *leakPlant {
	l := &leakPlant{stop: make(chan struct{}), done: make(chan struct{}), block: make(chan struct{})}
	go func() {
		defer close(l.done)
		tick := time.NewTicker(leakTick)
		defer tick.Stop()
		for {
			select {
			case <-l.stop:
				return
			case <-tick.C:
			}
			for range leakGoroutines {
				l.wg.Add(1)
				go func() {
					defer l.wg.Done()
					<-l.block
				}()
			}
			b := make([]byte, leakBytes)
			for i := range b {
				b[i] = byte(i)
			}
			l.mu.Lock()
			l.held = append(l.held, b)
			for range leakFiles {
				if f, err := os.Open(os.DevNull); err == nil {
					l.files = append(l.files, f)
				}
			}
			l.mu.Unlock()
		}
	}()
	return l
}

func (l *leakPlant) Stop() {
	close(l.stop)
	<-l.done
	close(l.block)
	l.wg.Wait()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, f := range l.files {
		_ = f.Close()
	}
	l.held, l.files = nil, nil
}

func warmPool(t *testing.T, env *RealEnv, g *Gateway) {
	t.Helper()
	clients := dialAll(t, env, g, overloadConns)
	var wg sync.WaitGroup
	for _, c := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Query("SELECT pg_sleep(0.05)")
		}()
	}
	wg.Wait()
	for _, c := range clients {
		c.Close()
	}
}

func settledGoroutines(t *testing.T, admin string) int64 {
	t.Helper()
	s := statsAfter(t, admin, adminStats(t, admin).Seq)
	s = statsAfter(t, admin, s.Seq)
	return ProcessLevelOf(s).Goroutines
}

func runOverload(t *testing.T, env *RealEnv, g *Gateway, length time.Duration, plant bool) overloadResult {
	t.Helper()
	warmPool(t, env, g)
	var res overloadResult
	res.baseline = settledGoroutines(t, g.Admin)
	start := adminStats(t, g.Admin)
	noisy, err := loadgen.NewNoisySchedule([]loadgen.TenantLoad{{Rate: overloadRate(), SleepMicros: overloadSleepUs}}, "")
	if err != nil {
		t.Fatal(err)
	}
	plan := loadgen.Plan{Seed: 14, Rate: overloadRate(), DurationNs: int64(length), Tenants: 1, Keys: 1, Profile: loadgen.ProfileNoisy, Noisy: noisy}
	ctx, cancel := context.WithTimeout(context.Background(), length+overloadStartBy)
	defer cancel()
	type outcome struct {
		r   live.Result
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		r, err := live.Run(ctx, live.Options{Addr: g.Addr, Database: RealDatabase, UserPrefix: "tenant", Password: proxysim.TenantPassword(proxysim.TenantName(0)),
			TLS: env.ClientTLS(), Plan: plan, Tracker: loadgen.TrackerConfig{Conns: overloadClients}, Drain: overloadDrain})
		done <- outcome{r, err}
	}()
	began := waitLoadStart(t, g.Admin, start)
	var leak *leakPlant
	if plant {
		leak = startLeak()
		t.Cleanup(leak.Stop)
	}
	for i, at := range OverloadPoints(length) {
		time.Sleep(time.Until(began.Add(at)))
		res.samples[i] = statsAfter(t, g.Admin, adminStats(t, g.Admin).Seq)
		res.points[i] = ProcessLevelOf(res.samples[i])
	}
	o := <-done
	if o.err != nil {
		t.Fatal(o.err)
	}
	res.load = o.r.Snapshot
	backStart := time.Now()
	for deadline := backStart.Add(overloadBackBy); ; {
		s := statsAfter(t, g.Admin, adminStats(t, g.Admin).Seq)
		res.back, res.peak = ProcessLevelOf(s).Goroutines, s
		if res.back <= res.baseline+overloadBaselineTolerance {
			res.returned, res.backIn = true, time.Since(backStart)
			break
		}
		if time.Now().After(deadline) {
			break
		}
	}
	return res
}

func waitLoadStart(t *testing.T, admin string, before obs.InstanceSnapshot) time.Time {
	t.Helper()
	deadline := time.Now().Add(overloadStartBy)
	for {
		s := adminStats(t, admin)
		if s.Value(obs.ComponentEngine, "requests_received", obs.Labels{}) > before.Value(obs.ComponentEngine, "requests_received", obs.Labels{})+overloadQueueCap {
			return time.Now()
		}
		if time.Now().After(deadline) {
			t.Fatalf("the load did not start within %v", overloadStartBy)
		}
		time.Sleep(overloadSampleTick)
	}
}

func checkQueueBound(s obs.InstanceSnapshot) []string {
	none := obs.Labels{}
	var out []string
	if peak, capacity := s.Value(obs.ComponentEngine, "requests_queued_peak", none), s.Value(obs.ComponentEngine, "queue_capacity", none); peak > capacity || peak < 1 {
		out = append(out, "engine requests_queued_peak "+itoa64(peak)+" against queue_capacity "+itoa64(capacity))
	}
	if peak, capacity := s.Value(obs.ComponentAdmission, "queued_peak", none), s.Value(obs.ComponentAdmission, "capacity", none); peak > capacity || peak < capacity {
		out = append(out, "admission queued_peak "+itoa64(peak)+" against capacity "+itoa64(capacity)+": above it, or the queue never filled")
	}
	if s.Sum(obs.ComponentEngine, "requests_shed") < 1 {
		out = append(out, "nothing was shed under overload")
	}
	return out
}

func logOverload(t *testing.T, arm string, length time.Duration, r overloadResult) {
	t.Helper()
	none := obs.Labels{}
	p := r.peak
	t.Logf("%s: %d/s against a capacity of %d/s (%d connections x %dus pg_sleep) for %v over %d client connections; load tool intended %d sent %d late %d could-not-send %d completed %d",
		arm, overloadRate(), overloadCapacity(), overloadConns, overloadSleepUs, length, overloadClients, r.load.Intended, r.load.Sent, r.load.Late, r.load.CouldNotSend, r.load.CompletedTotal())
	t.Logf("%s: points at %v: [%s] [%s] [%s]; tolerance goroutines %d heap %d B fds %d", arm, OverloadPoints(length), r.points[0], r.points[1], r.points[2],
		overloadTolerance.Goroutines, overloadTolerance.HeapInuse, overloadTolerance.OpenFDs)
	t.Logf("%s: goroutines baseline %d, after the load %d (returned %v in %v, tolerance %d); received %d completed %d shed %d; queued peak %d of %d, admission queued peak %d of %d; limit lowest %d decreases %d",
		arm, r.baseline, r.back, r.returned, r.backIn, overloadBaselineTolerance, p.Value(obs.ComponentEngine, "requests_received", none),
		p.Value(obs.ComponentEngine, "requests_completed", none), p.Value(obs.ComponentEngine, "requests_shed", none),
		p.Value(obs.ComponentEngine, "requests_queued_peak", none), p.Value(obs.ComponentEngine, "queue_capacity", none),
		p.Value(obs.ComponentAdmission, "queued_peak", none), p.Value(obs.ComponentAdmission, "capacity", none),
		p.Value(obs.ComponentAdmission, "limit_lowest", none), p.Sum(obs.ComponentAdmission, "limit_decreases"))
}

// TestOverloadPointsAreThirdsLessHalfAPeriod proves OverloadPoints computes the
// three sample times and verifies the 10x overload rate against the 4-conn capacity.
func TestOverloadPointsAreThirdsLessHalfAPeriod(t *testing.T) {
	got := OverloadPoints(12 * time.Second)
	want := [3]time.Duration{3500 * time.Millisecond, 7500 * time.Millisecond, 11500 * time.Millisecond}
	if got != want {
		t.Fatalf("points %v, want %v", got, want)
	}
	if overloadRate() != 2000 || overloadCapacity() != 200 {
		t.Fatalf("rate %d capacity %d, want 2000 and 200", overloadRate(), overloadCapacity())
	}
}

// TestLevelOffNamesEachGrowingGauge proves LevelOff accepts flat or plateaued
// gauges and flags both final-step jumps and monotonic creep past tolerance.
func TestLevelOffNamesEachGrowingGauge(t *testing.T) {
	flat := [3]ProcessLevel{{200, 10 << 20, 80}, {210, 12 << 20, 81}, {205, 11 << 20, 80}}
	if got := LevelOff(flat, overloadTolerance); len(got) != 0 {
		t.Fatalf("flat levels failed: %v", got)
	}
	step := [3]ProcessLevel{{200, 10 << 20, 80}, {200, 10 << 20, 80}, {200 + overloadTolerance.Goroutines + 1, 10<<20 + overloadTolerance.HeapInuse + 1, 80 + overloadTolerance.OpenFDs + 1}}
	if got := LevelOff(step, overloadTolerance); len(got) != 3 {
		t.Fatalf("a last step past every tolerance: %v", got)
	}
	creep := [3]ProcessLevel{{200, 10 << 20, 80}, {200 + overloadTolerance.Goroutines, 10<<20 + overloadTolerance.HeapInuse, 80 + overloadTolerance.OpenFDs},
		{200 + 2*overloadTolerance.Goroutines, 10<<20 + 2*overloadTolerance.HeapInuse, 80 + 2*overloadTolerance.OpenFDs}}
	if got := LevelOff(creep, overloadTolerance); len(got) != 3 {
		t.Fatalf("steady growth within the step tolerance: %v", got)
	}
	drop := [3]ProcessLevel{{200, 10 << 20, 80}, {400, 40 << 20, 120}, {400, 40 << 20, 120}}
	if got := LevelOff(drop, overloadTolerance); len(got) != 0 {
		t.Fatalf("a rise that then levels off failed: %v", got)
	}
}

// TestTierROverloadTenTimesCapacityLevelsOff proves that under 10x open-loop
// overload process gauges level off, queue peaks stay within capacity, goroutines
// return to baseline afterward, and a planted leak fails every level-off check.
func TestTierROverloadTenTimesCapacityLevelsOff(t *testing.T) {
	env := tierR(t)
	if testing.Short() {
		t.Skip("tier R overload: not under -short")
	}
	g := gateway(t, env, overloadOpts())
	r := runOverload(t, env, g, overloadLength, false)
	logOverload(t, "real binary", overloadLength, r)
	if r.load.Sent*100 < r.load.Intended*overloadSentFloor || r.load.Intended < overloadRate()*int64(overloadLength/time.Second)*overloadSentFloor/100 {
		t.Fatalf("the load tool sent %d of %d intended; the run is not at %dx", r.load.Sent, r.load.Intended, overloadFactor)
	}
	if bad := LevelOff(r.points, overloadTolerance); len(bad) > 0 {
		t.Errorf("process gauges did not level off: %v", bad)
	}
	for i, s := range r.samples {
		if bad := checkQueueBound(s); len(bad) > 0 {
			t.Errorf("point %d: %v", i+1, bad)
		}
	}
	if !r.returned {
		t.Errorf("goroutines did not return to the baseline %d (+%d) within %v: %d", r.baseline, overloadBaselineTolerance, overloadBackBy, r.back)
	}
	if err := g.Stop(); err != nil {
		t.Fatal(err)
	}
	final := instanceFinal(t, env, OverloadScenario, OverloadInstance)
	if bad := checkQueueBound(final); len(bad) > 0 {
		t.Errorf("final flush: %v", bad)
	}
	t.Run("planted leak", func(t *testing.T) {
		for _, plant := range []bool{false, true} {
			runtime.GC()
			g := startInProcessWith(t, env, overloadOpts(), func(*proxy.Config) {})
			r := runOverload(t, env, g, overloadLeakLength, plant)
			arm := "in process"
			if plant {
				arm = "in process, leak planted"
			}
			logOverload(t, arm, overloadLeakLength, r)
			bad := LevelOff(r.points, overloadTolerance)
			switch {
			case !plant && (len(bad) > 0 || !r.returned):
				t.Errorf("%s: without the plant the check fails: %v, returned %v", arm, bad, r.returned)
			case plant && (len(bad) != 3 || r.returned):
				t.Errorf("%s: the planted leak did not fail every gauge and the return to baseline: %v, returned %v", arm, bad, r.returned)
			}
			t.Logf("%s: level-off check says %v", arm, bad)
			if err := g.Stop(); err != nil {
				t.Fatal(err)
			}
		}
	})
}
