package e2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const (
	tierRFleetBudget  = 24
	tierRFleetMax     = 120
	tierRFleetWorkers = 30
	tierRFleetSQL     = "SELECT pg_sleep(0.005)"
	tierRDrainMargin  = 5 * time.Second
	tierRKillAt       = 1500 * time.Millisecond
	tierRKillFor      = 4 * time.Second
	tierRStormClients = 90
	tierRRollPause    = 300 * time.Millisecond
)

const tierRKilledScenario = "tierr-fleet-killed"

func tierRFleetOpts(i int, scenario string) GatewayOpts {
	return GatewayOpts{Scenario: scenario, Instance: fmt.Sprintf("gw-%d", i+1), MaxStartup: 256, MaxClients: 1024,
		Fleet: map[string]any{"instances": FleetN, "backend_connections": tierRFleetBudget, "connect_rate_per_s": 300,
			"backend_max_connections": tierRFleetMax}}
}

func startRealFleet(t *testing.T, env *RealEnv, scenario string) *RealFleet {
	t.Helper()
	if scenario == tierRKilledScenario {
		t.Cleanup(func() { dropUnfinishedRuns(t, filepath.Join(env.RunDir, scenario)) })
	}
	f := &RealFleet{}
	for i := range FleetN {
		f.Set(i, gateway(t, env, tierRFleetOpts(i, scenario)))
	}
	return f
}

func dropUnfinishedRuns(t *testing.T, root string) {
	dirs, _ := filepath.Glob(filepath.Join(root, "*", "*"))
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, "run.csv")); err != nil {
			if err := os.RemoveAll(d); err != nil {
				t.Error(err)
			}
		}
	}
}

type backendPeak struct {
	peak atomic.Int64
	stop context.CancelFunc
	done sync.WaitGroup
}

func sampleBackends(t *testing.T, env *RealEnv) *backendPeak {
	t.Helper()
	c, err := env.Super()
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	p := &backendPeak{stop: stop}
	p.done.Add(1)
	go func() {
		defer p.done.Done()
		defer c.Close()
		for ctx.Err() == nil {
			got := c.Query("SELECT count(*) FROM pg_stat_activity WHERE usename = '" + RealBackendUser + "' AND datname = '" + RealDatabase + "'")
			for _, tk := range got {
				if v, ok := strings.CutPrefix(tk, "D:"); ok {
					if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > p.peak.Load() {
						p.peak.Store(n)
					}
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	return p
}

func (p *backendPeak) Stop() int64 {
	p.stop()
	p.done.Wait()
	return p.peak.Load()
}

type realOutcomes struct {
	ok, refused, cut, crossed, other atomic.Int64
	okAt                             sync.Map
}

func classify(tokens []string) string {
	s := strings.Join(tokens, " ")
	switch {
	case strings.HasPrefix(s, "closed:"):
		return "crossed"
	case strings.Contains(s, "closed:"):
		return "cut"
	case strings.Contains(s, "53M05"):
		return "refused"
	case strings.Contains(s, "E:"):
		return "other"
	}
	return "ok"
}

func realWorker(env *RealEnv, f *RealFleet, idx int, until time.Time, out *realOutcomes, steps []string, served *[]time.Time, mu *sync.Mutex) {
	inst := idx % FleetN
	var c *RealClient
	defer func() {
		if c != nil {
			c.Close()
		}
	}()
	for time.Now().Before(until) {
		if c == nil {
			var err error
			c, inst, err = env.FleetDial(f, inst, idx%4)
			if err != nil {
				time.Sleep(20 * time.Millisecond)
				continue
			}
		}
		outcome := "ok"
		for k, sql := range steps {
			if o := classify(c.Query(sql)); o != "ok" {
				outcome = o
				if o == "crossed" && k > 0 {
					outcome = "cut"
				}
				break
			}
		}
		switch outcome {
		case "ok":
			out.ok.Add(1)
			mu.Lock()
			*served = append(*served, time.Now())
			mu.Unlock()
			continue
		case "refused":
			out.refused.Add(1)
		case "cut":
			out.cut.Add(1)
		case "crossed":
			out.crossed.Add(1)
		default:
			out.other.Add(1)
			continue
		}
		c.Close()
		c = nil
		inst = (inst + 1) % FleetN
	}
}

func runRealWorkers(env *RealEnv, f *RealFleet, n int, d time.Duration, steps []string) (*realOutcomes, []time.Time, func()) {
	out := &realOutcomes{}
	var served []time.Time
	var mu sync.Mutex
	var wg sync.WaitGroup
	until := time.Now().Add(d)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			realWorker(env, f, i, until, out, steps, &served, &mu)
		}()
	}
	return out, served, func() {
		wg.Wait()
		mu.Lock()
		defer mu.Unlock()
	}
}

// TestTierRFleetStormStaysWithinTheFleetBudget proves three real mini-gateway processes
// hold real PostgreSQL backend sessions within the configured fleet budget under a two-wave storm.
func TestTierRFleetStormStaysWithinTheFleetBudget(t *testing.T) {
	env := tierR(t)
	f := startRealFleet(t, env, "tierr-fleet")
	peak := sampleBackends(t, env)
	var wg sync.WaitGroup
	var ok atomic.Int64
	for wave := range 2 {
		for i := range tierRStormClients {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c, _, err := env.FleetDial(f, i, i%4)
				if err != nil {
					return
				}
				for range 3 {
					if classify(c.Query(tierRFleetSQL)) == "ok" {
						ok.Add(1)
					}
				}
				if wave == 0 {
					c.Abort()
					return
				}
				c.Close()
			}()
		}
		wg.Wait()
	}
	got := peak.Stop()
	t.Logf("Postgres saw at most %d proxy backends for a fleet budget of %d; %d queries served", got, tierRFleetBudget, ok.Load())
	if got > tierRFleetBudget || got == 0 || ok.Load() == 0 {
		t.Fatalf("backends peaked at %d (budget %d), served %d", got, tierRFleetBudget, ok.Load())
	}
}

// TestTierRFleetKillCutsAndTheSurvivorsServe proves SIGKILL of one real gateway process
// cuts in-flight work while surviving processes keep PostgreSQL backends within the fleet budget.
func TestTierRFleetKillCutsAndTheSurvivorsServe(t *testing.T) {
	env := tierR(t)
	f := startRealFleet(t, env, tierRKilledScenario)
	peak := sampleBackends(t, env)
	start := time.Now()
	out, _, wait := runRealWorkers(env, f, tierRFleetWorkers, tierRKillFor, []string{tierRFleetSQL})
	time.Sleep(tierRKillAt)
	if err := f.Gateway(FleetN - 1).Kill(); err != nil {
		t.Fatal(err)
	}
	f.Set(FleetN-1, nil)
	wait()
	got := peak.Stop()
	t.Logf("kill: ok %d cut %d crossed %d refused %d other %d; backends peak %d (budget %d); %s", out.ok.Load(), out.cut.Load(), out.crossed.Load(),
		out.refused.Load(), out.other.Load(), got, tierRFleetBudget, time.Since(start))
	if out.cut.Load()+out.crossed.Load() == 0 {
		t.Fatal("SIGKILL cut no request in flight")
	}
	if got > tierRFleetBudget {
		t.Fatalf("backends peaked at %d above the fleet budget %d", got, tierRFleetBudget)
	}
}

func rollingRestart(t *testing.T, env *RealEnv, drainOff bool) (*realOutcomes, []time.Duration) {
	t.Helper()
	scenario := "tierr-fleet"
	if drainOff {
		scenario = tierRKilledScenario
	}
	f := startRealFleet(t, env, scenario)
	out, _, wait := runRealWorkers(env, f, tierRFleetWorkers, time.Duration(FleetN+1)*time.Second,
		[]string{"BEGIN", tierRFleetSQL, "COMMIT"})
	var exits []time.Duration
	bound := 31 * time.Second
	for i := range FleetN {
		time.Sleep(tierRRollPause)
		g := f.Gateway(i)
		began := time.Now()
		sig := syscall.SIGTERM
		if drainOff {
			sig = syscall.SIGKILL
		}
		_ = g.Signal(sig)
		if _, ok := g.Exited(bound + tierRDrainMargin); !ok {
			t.Fatalf("instance %d did not exit within the drain bound %s + %s", i, bound, tierRDrainMargin)
		}
		exits = append(exits, time.Since(began))
		f.Set(i, gateway(t, env, tierRFleetOpts(i, scenario)))
	}
	wait()
	return out, exits
}

// TestTierRFleetRollingRestartWithDrainCutsNothing proves rolling SIGTERM restarts
// across three real gateways exit within the drain bound and cut zero transactions,
// whereas SIGKILL cuts in-flight work.
func TestTierRFleetRollingRestartWithDrainCutsNothing(t *testing.T) {
	env := tierR(t)
	out, exits := rollingRestart(t, env, false)
	t.Logf("drain: ok %d refused %d cut %d crossed %d other %d; exits %v", out.ok.Load(), out.refused.Load(), out.cut.Load(), out.crossed.Load(), out.other.Load(), exits)
	if out.cut.Load() != 0 || out.ok.Load() == 0 {
		t.Fatalf("rolling restart with drain cut %d requests (served %d)", out.cut.Load(), out.ok.Load())
	}
	off, offExits := rollingRestart(t, env, true)
	t.Logf("drain off: ok %d refused %d cut %d crossed %d other %d; exits %v", off.ok.Load(), off.refused.Load(), off.cut.Load(), off.crossed.Load(), off.other.Load(), offExits)
	if off.cut.Load()+off.crossed.Load() == 0 {
		t.Fatal("ablation: SIGKILL in turn cut nothing")
	}
}
