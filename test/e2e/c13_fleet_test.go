package e2e

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/sim/simtest"
)

func fleetReplay(name, arm string, seed int64) string {
	return fmt.Sprintf("REPLAY: go test ./test/e2e -run '^TestScenarioFleet' -seed=%d -count=1 (scenario %s, arm %s)", seed, name, arm)
}

func fleetSeedList(t *testing.T) []int64 {
	s := simtest.Seeds(t)
	if len(s) > fleetSeeds {
		s = s[:fleetSeeds]
	}
	return s
}

func runFleetReplayed(t *testing.T, spec FleetSpec, seed int64) *FleetResult {
	t.Helper()
	replay := fleetReplay(spec.Scenario, spec.Arm.Name, seed)
	a, err := RunFleet(spec, seed, runDir(t), replay)
	if err != nil {
		t.Fatalf("%v\n%s", err, replay)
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
	if testing.Short() {
		t.Skip("three-instance scenario: runs in the sweep and the full test run, never under -short")
	}
}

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
