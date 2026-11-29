package e2e

import (
	"bytes"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/sim/simtest"
)

func fleetReplay(name, arm string, seed int64) string {
	return fmt.Sprintf("REPLAY: go test ./test/e2e -run '^TestScenarioFleet' -seed=%d -count=1 (scenario %s, arm %s)", seed, name, arm)
}

func fleetSeedCap() int {
	if n, err := strconv.Atoi(os.Getenv(fleetSeedsEnv)); err == nil && n > 0 {
		return n
	}
	return fleetSeeds
}

func fleetSeedList(t *testing.T) []int64 {
	s := simtest.Seeds(t)
	if n := fleetSeedCap(); len(s) > n {
		s = s[:n]
	}
	return s
}

func replayedSeed(t *testing.T, seed int64) bool {
	s := simtest.Seeds(t)
	return len(s) > 0 && s[0] == seed
}

func runFleetReplayed(t *testing.T, spec FleetSpec, seed int64) *FleetResult {
	t.Helper()
	replay := fleetReplay(spec.Scenario, spec.Arm.Name, seed)
	a, err := RunFleet(spec, seed, runDir(t), replay)
	if err != nil {
		t.Fatalf("%v\n%s", err, replay)
	}
	if !replayedSeed(t, seed) {
		return a
	}
	b, err := RunFleet(spec, seed, t.TempDir(), replay)
	if err != nil {
		t.Fatalf("second run: %v\n%s", err, replay)
	}
	if a.Fleet.S.Digests() != b.Fleet.S.Digests() {
		t.Fatalf("replay law: digests differ %s / %s\n%s", a.Fleet.S.Digests(), b.Fleet.S.Digests(), replay)
	}
	if !bytes.Equal(flushedFiles(t, a.Flush.RunDir), flushedFiles(t, b.Flush.RunDir)) {
		t.Fatalf("flushed files of all %d instances differ between two runs of one seed\n%s", len(a.Fleet.Proxies), replay)
	}
	return a
}

func runFleetArm(t *testing.T, spec FleetSpec, seed int64) *FleetResult {
	t.Helper()
	replay := fleetReplay(spec.Scenario, spec.Arm.Name, seed)
	r, err := RunFleet(spec, seed, runDir(t), replay)
	if err != nil {
		t.Fatalf("%v\n%s", err, replay)
	}
	return r
}

func skipFleetShort(t *testing.T) {
	_, seeded, _ := simtest.Seed()
	if testing.Short() || (os.Getenv("RUN_DIR") == "" && !seeded) {
		t.Skip("three-instance scenario: runs in the sweep (RUN_DIR set) or with -seed=N, never under -short")
	}
}

// TestScenarioFleetStorm proves a 3-instance fleet holds database connections to the
// fleet budget under a 300+300 client storm while an undivided fleet exceeds the budget.
func TestScenarioFleetStorm(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	for _, seed := range fleetSeedList(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			r := runFleetReplayed(t, FleetStormSpec(FleetArm{}), seed)
			if err := checkFleetStorm(r); err != nil {
				t.Fatalf("%v\n%s", err, fleetReplay(r.Spec.Scenario, "", seed))
			}
			peak, _ := r.Fleet.Peak()
			t.Logf("fleet peak %d of %d, database sessions peak %d, dials %d", peak, stormBudget, r.Fleet.Fake.Snapshot().Sessions.Peak, len(r.Dials))
			u := runFleetArm(t, FleetStormSpec(FleetArm{Name: "undivided", Undivided: true}), seed)
			upeak, _ := u.Fleet.Peak()
			if upeak <= stormBudget || checkFleetBound(u) == nil {
				t.Fatalf("ablation: pools given the whole fleet budget peaked at %d, not above the budget %d", upeak, stormBudget)
			}
		})
	}
}

// TestScenarioFleetColdStart proves divided per-instance connect rates hold fleet
// dials within DialBound on cold start while undivided rates exceed it.
func TestScenarioFleetColdStart(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	for _, seed := range fleetSeedList(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			r := runFleetReplayed(t, FleetColdStartSpec(FleetArm{}), seed)
			if err := checkFleetDialRate(r); err != nil {
				t.Fatal(err)
			}
			u := runFleetArm(t, FleetColdStartSpec(FleetArm{Name: "undivided", Undivided: true}), seed)
			if checkFleetDialRate(u) == nil {
				t.Fatalf("ablation: undivided rates dialled %d in one window, within the fleet bound %d", FleetDialPeak(u),
					DialBound(FleetN, coldRate/FleetN, DialWindow))
			}
			t.Logf("dials in the busiest %s: %d (bound %d), undivided %d", DialWindow, FleetDialPeak(r), DialBound(FleetN, coldRate/FleetN, DialWindow), FleetDialPeak(u))
		})
	}
}

// TestScenarioFleetHotKey proves a burst of identical reads across 3 instances costs
// at most 2N database reads with strict joins and N with relaxed joins, vs more with coalescing off.
func TestScenarioFleetHotKey(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	for _, join := range []string{"strict", "relaxed"} {
		for _, seed := range fleetSeedList(t) {
			t.Run(fmt.Sprintf("%s/seed=%d", join, seed), func(t *testing.T) {
				r := runFleetReplayed(t, FleetHotKeySpec(join, FleetArm{}), seed)
				if err := checkFleetHotKey(r); err != nil {
					t.Fatal(err)
				}
				one := runFleetArm(t, FleetHotKeySpec(join, FleetArm{Name: "one", Instances: 1}), seed)
				off := runFleetArm(t, FleetHotKeySpec(join, FleetArm{Name: "coalesce-off", Edits: map[string]any{"coalesce.mode": "off"}}), seed)
				if HotReads(one) > HotBound(one) {
					t.Fatalf("one instance read the hot key %d times", HotReads(one))
				}
				if checkFleetHotKey(off) == nil || HotReads(off) <= HotBound(r) {
					t.Fatalf("ablation: with the coalescer off the fleet read the hot key %d times, within %d", HotReads(off), FleetN)
				}
				t.Logf("database reads of the hot key: %d at N=3, %d at N=1, %d with the coalescer off", HotReads(r), HotReads(one), HotReads(off))
			})
		}
	}
}

// TestScenarioFleetKill proves killing one of three instances under ~80% load leaves
// survivors serving inside the 55%-67% goodput band with bounded queue wait and full recovery after restart.
func TestScenarioFleetKill(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	for _, seed := range fleetSeedList(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			r := runFleetReplayed(t, FleetKillSpec(FleetArm{}, true), seed)
			control := runFleetArm(t, FleetKillSpec(FleetArm{Name: "control"}, false), seed)
			if err := checkFleetKill(r, control); err != nil {
				t.Fatalf("%v (%+v)", err, KillMeasure(r, control))
			}
			t.Logf("%+v", KillMeasure(r, control))
		})
	}
}

// TestScenarioFleetRollingRestart proves draining each instance in turn under mixed
// load cuts zero requests and finishes within the drain bound, while stopping without drain cuts work.
func TestScenarioFleetRollingRestart(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	for _, seed := range fleetSeedList(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			r := runFleetReplayed(t, FleetRollingSpec(FleetArm{}), seed)
			if err := checkFleetRolling(r); err != nil {
				t.Fatalf("%v (%+v)", err, RollMeasure(r))
			}
			off := runFleetArm(t, FleetRollingSpec(FleetArm{Name: "drain-off", DrainOff: true}), seed)
			if err := checkDrainOffCuts(off); err != nil || checkFleetRolling(off) == nil {
				t.Fatalf("ablation: the plain stop at each signal: %v (%+v)", err, RollMeasure(off))
			}
			t.Logf("drain %+v; drain off %+v", RollMeasure(r), RollMeasure(off))
		})
	}
}

// TestScenarioFleetFairShare proves per-instance fairness gives a spread heavy tenant
// its fleet share while pinning it to one instance strictly lowers its share.
func TestScenarioFleetFairShare(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	for _, seed := range fleetSeedList(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			spread := runFleetReplayed(t, FleetFairSpec(FleetArm{}, false), seed)
			pinned := runFleetArm(t, FleetFairSpec(FleetArm{Name: "pinned"}, true), seed)
			for _, r := range []*FleetResult{spread, pinned} {
				if err := checkFleetBound(r); err != nil {
					t.Fatal(err)
				}
			}
			ss, sa := TenantShare(spread, HeavyTenant)
			ps, pa := TenantShare(pinned, HeavyTenant)
			if ss == 0 || ps == 0 || ps*sa >= ss*pa {
				t.Fatalf("the pinned tenant's fleet share %d/%d is not below its spread share %d/%d: pinning did not weaken fair share", ps, pa, ss, sa)
			}
			t.Logf("heavy tenant share spread %d/%d p99 %s, pinned %d/%d p99 %s", ss, sa, TenantP99(spread, HeavyTenant), ps, pa, TenantP99(pinned, HeavyTenant))
		})
	}
}

// TestScenarioFleetRateGate proves divided per-tenant GCRA gates hold fleet allows
// within rate*W + N*burst for spread and pinned traffic while undivided rates exceed it.
func TestScenarioFleetRateGate(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	for _, seed := range fleetSeedList(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			spread := runFleetReplayed(t, FleetGateSpec(FleetArm{}, false), seed)
			pinned := runFleetArm(t, FleetGateSpec(FleetArm{Name: "pinned"}, true), seed)
			undivided := runFleetArm(t, FleetGateSpec(FleetArm{Name: "undivided", Undivided: true}, false), seed)
			for _, r := range []*FleetResult{spread, pinned} {
				if err := checkFleetGate(r); err != nil {
					t.Fatal(err)
				}
			}
			if checkFleetGate(withRate(undivided)) == nil {
				t.Fatalf("ablation: undivided gate rates allowed %d in one window, within the fleet bound %d", FleetAllowedPeak(undivided, GateWindow),
					GateBound(gateFleetRate/FleetN, FleetN, GateWindow))
			}
			t.Logf("allowed per %s: spread %d, pinned %d, undivided %d; fleet bound %d", GateWindow, FleetAllowedPeak(spread, GateWindow),
				FleetAllowedPeak(pinned, GateWindow), FleetAllowedPeak(undivided, GateWindow), GateBound(gateFleetRate/FleetN, FleetN, GateWindow))
		})
	}
}

func withRate(r *FleetResult) *FleetResult {
	c := *r
	c.Spec.Arm.Undivided = false
	c.Spec.Budget.Connections = r.Spec.Budget.Connections * FleetN
	return &c
}

// TestScenarioFleetStall proves every instance's AIMD adaptive limit reduces during a
// database stall, keeps the sum within ceiling sum, and recovers once the stall ends.
func TestScenarioFleetStall(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	for _, seed := range fleetSeedList(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			r := runFleetReplayed(t, FleetStallSpec(FleetArm{}), seed)
			if err := checkFleetStall(r); err != nil {
				t.Fatal(err)
			}
			t.Logf("lowest limits %v, sum peak %d of ceilings %d, back at the ceiling at %v", r.LimitLow, r.LimitSum, r.Ceilings, r.Ceiling)
		})
	}
}

// TestScenarioFleetResultsEqualDirect proves reads, updates, and transactions through
// a 3-instance fleet produce identical results to direct fakepg and never split a transaction across backends.
func TestScenarioFleetResultsEqualDirect(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	for _, seed := range fleetSeedList(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			r := runFleetReplayed(t, FleetResultsSpec(FleetArm{}), seed)
			direct := runFleetArm(t, FleetResultsSpec(FleetArm{Name: "direct", Direct: true}), seed)
			if err := checkFleetResultsEqual(r, direct); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestScenarioFleetSteadyState proves internal tables and gauges remain bounded across
// 30s of rotating tenants on a full-stack instance.
func TestScenarioFleetSteadyState(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	seed := fleetSeedList(t)[0]
	r := runFleetReplayed(t, FleetSteadySpec(SteadyGate), seed)
	if err := checkSteady(r); err != nil {
		t.Fatal(err)
	}
	t.Logf("%v at %s: %v", SteadyGauges, SteadyGate, r.Sizes)
}

// TestSoakFleetSteadyStateLong proves internal tables stay bounded over an extended 300s soak run.
func TestSoakFleetSteadyStateLong(t *testing.T) {
	skipFleetShort(t)
	r := runFleetArm(t, FleetSteadySpec(SteadyLong), 1)
	if err := checkSteady(r); err != nil {
		t.Fatal(err)
	}
	t.Logf("%v at %s: %v", SteadyGauges, SteadyLong, r.Sizes)
}
