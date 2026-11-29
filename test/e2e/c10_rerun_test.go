package e2e

import (
	"fmt"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/admission"
)

func rerunReplay(name, arm string, seed int64) string {
	return fmt.Sprintf("REPLAY: go test ./test/e2e -run '^TestScenarioLimitReRun' -seed=%d -count=1 (scenario %s, arm %s)", seed, name, arm)
}

// TestScenarioLimitReRunNoisyNeighbourFairness proves the chunk 9 noisy-neighbour
// fairness scenario passes and replays identically with the adaptive limit enabled.
func TestScenarioLimitReRunNoisyNeighbourFairness(t *testing.T) {
	if testing.Short() {
		t.Skip("limit scenarios run in the full suite and the sweep")
	}
	t.Parallel()
	for _, seed := range limitSeeds(t) {
		fs, as := NoisySpec(FairArmFair), NoisySpec(FairArmAlone)
		fs.Stack, as.Stack = true, true
		fair := runFairTwice(t, fs, seed)
		alone := runFairTwice(t, as, seed)
		if err := checkNoisy(fair, alone); err != nil {
			t.Fatalf("%v\n%s", err, rerunReplay(fs.Scenario, "fair", seed))
		}
		if l := fair.Adm.Limit; !l.On || l.Sent == 0 || l.Outstanding != 0 {
			t.Fatalf("the adaptive limit did not run: %+v", l)
		}
	}
}

func runAdmTwice(t *testing.T, spec AdmSpec, seed int64) *AdmRun {
	t.Helper()
	replay := rerunReplay(spec.Scenario, spec.Arm.Name, seed)
	a, err := RunAdmission(spec, seed, "", replay)
	if err != nil {
		t.Fatalf("%v\n%s", err, replay)
	}
	b, err := RunAdmission(spec, seed, "", replay)
	if err != nil {
		t.Fatalf("second run: %v\n%s", err, replay)
	}
	if a.World.S.Digests() != b.World.S.Digests() {
		t.Fatalf("replay law: digests differ\n%s", replay)
	}
	if err := a.World.Proxy.Engine.Quiesce(); err != nil {
		t.Fatalf("steady state: %v\n%s", err, replay)
	}
	return a
}

// TestScenarioLimitReRunAdmissionHeadToHead proves the chunk 8 admission
// head-to-head scenarios pass and replay identically with the adaptive limit on.
func TestScenarioLimitReRunAdmissionHeadToHead(t *testing.T) {
	if testing.Short() {
		t.Skip("limit scenarios run in the full suite and the sweep")
	}
	t.Parallel()
	for _, load := range HeadToHeadLoads() {
		for _, seed := range admSeeds(t)[:1] {
			fs := HeadToHeadSpec(ArmFIFO, load)
			fs.Stack = true
			fifo := runAdmTwice(t, fs, seed)
			for _, arm := range AdmArms() {
				r := fifo
				if arm != ArmFIFO {
					sp := HeadToHeadSpec(arm, load)
					sp.Stack = true
					r = runAdmTwice(t, sp, seed)
				}
				if err := checkHeadToHead(r, fifo); err != nil {
					t.Fatalf("load %d %s: %v\n%s", load, arm.Name, err, rerunReplay(r.Spec.Scenario, arm.Name, seed))
				}
				if l := r.Final.Adm.Limit; !l.On || l.Ceiling != 1 || l.Limit != 1 {
					t.Fatalf("load %d %s: limit %+v", load, arm.Name, l)
				}
			}
		}
	}
}

// TestScenarioLimitReRunResultsEqualDirect proves proxied query results still
// equal direct database results and replay identically with the adaptive limit on.
func TestScenarioLimitReRunResultsEqualDirect(t *testing.T) {
	if testing.Short() {
		t.Skip("limit scenarios run in the full suite and the sweep")
	}
	t.Parallel()
	for _, seed := range limitSeeds(t) {
		sp := FairResultsSpec()
		sp.Name = "limit-results"
		sp.Limit = admission.LimitConfig{Adaptive: true}
		a, err := RunSim(sp, seed, SimOptions{Replay: rerunReplay(sp.Name, "", seed)})
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckFairResults(a); err != nil {
			t.Fatalf("%v\n%s", err, rerunReplay(sp.Name, "", seed))
		}
		b, err := RunSim(sp, seed, SimOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if a.World.S.Digests() != b.World.S.Digests() {
			t.Fatalf("replay law: digests differ\n%s", rerunReplay(sp.Name, "", seed))
		}
		if l := a.World.Proxy.Engine.AdmissionSnapshot().Limit; !l.On || l.Sent == 0 || l.Outstanding != 0 {
			t.Fatalf("the adaptive limit did not run: %+v", l)
		}
	}
}
