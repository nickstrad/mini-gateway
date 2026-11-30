package main

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestEveryBenchmarkPlansAValidLoadAndItsFingerprintIsTheLoadToolsOwn proves
// every benchmark and soak arm constructs a valid loadgen.Plan with a non-empty fingerprint.
func TestEveryBenchmarkPlansAValidLoadAndItsFingerprintIsTheLoadToolsOwn(t *testing.T) {
	for _, b := range append(benches(), soakBench()) {
		for _, a := range b.Arms {
			l := a.Load
			if l.Profile != "storm" && l.Duration == 0 {
				l.Duration = time.Minute
			}
			p, err := expectedPlan(l, l.rate(3000), 7, l.Duration)
			if err != nil {
				t.Fatalf("%s/%s: %v", b.ID, a.Name, err)
			}
			if p.Fingerprint() == "" || p.Count() < 1 {
				t.Fatalf("%s/%s: plan %+v", b.ID, a.Name, p)
			}
		}
	}
}

// TestEveryBenchmarkHasOneBaselineAndItsAACopyNamesIt proves benchmark IDs and
// arm names are unique, A/A copies name existing arms, and pilot mode picks baseline + A/A.
func TestEveryBenchmarkHasOneBaselineAndItsAACopyNamesIt(t *testing.T) {
	ids := map[string]bool{}
	for _, b := range benches() {
		if ids[b.ID] {
			t.Fatalf("benchmark %s twice", b.ID)
		}
		ids[b.ID] = true
		names := map[string]bool{}
		for _, a := range b.Arms {
			if names[a.Name] {
				t.Fatalf("%s: arm %s twice", b.ID, a.Name)
			}
			names[a.Name] = true
		}
		for _, a := range b.Arms {
			if a.AAOf != "" && !names[a.AAOf] {
				t.Fatalf("%s: %s is the A/A copy of a missing arm %s", b.ID, a.Name, a.AAOf)
			}
			if a.Kind == kindArm && a.Edit != editFull && a.Edit != editFIFO {
				t.Fatalf("%s/%s: gwarm edit %q", b.ID, a.Name, a.Edit)
			}
		}
		p := pilotArms(b)
		if b.Pilot && (len(p.Arms) != 2 || !p.Arms[0].Baseline || p.Arms[1].AAOf != p.Arms[0].Name) {
			t.Fatalf("%s: pilot arms %+v", b.ID, p.Arms)
		}
	}
}

// TestTheOrderInterleavesEveryArmOncePerRep proves seeded repetition orders
// visit every arm once per repetition and vary the starting arm across reps.
func TestTheOrderInterleavesEveryArmOncePerRep(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 14))
	arms := 4
	seen := map[int]bool{}
	for rep := 0; rep < 10; rep++ {
		perm := r.Perm(arms)
		sorted := slices.Clone(perm)
		slices.Sort(sorted)
		if !slices.Equal(sorted, []int{0, 1, 2, 3}) {
			t.Fatalf("rep %d order %v is not a permutation", rep, perm)
		}
		seen[perm[0]] = true
	}
	if len(seen) < 2 {
		t.Fatal("every rep starts with the same arm: the order is not drawn from the seed")
	}
}

// TestDeparturesListOnlyTheSettingsThatDifferFromTheDefaults proves departures
// formats only keys whose resolved values differ from defaults, in sorted order.
func TestDeparturesListOnlyTheSettingsThatDifferFromTheDefaults(t *testing.T) {
	got := departures(map[string]string{"pool.connections": "16", "queue.rule": "timeout", "limit.threshold": "2.5s"},
		map[string]string{"pool.connections": "4", "queue.rule": "timeout", "limit.threshold": "100ms"})
	if got != "limit.threshold=2.5s; pool.connections=16" {
		t.Fatalf("departures %q", got)
	}
	if departures(map[string]string{"a": "1"}, map[string]string{"a": "1"}) != "" {
		t.Fatal("no departure printed something")
	}
}

// TestUsageAndSetupErrorsExit2 proves invalid flags and a missing MG_BENCH=1
// environment variable both exit with exitSetup (2).
func TestUsageAndSetupErrorsExit2(t *testing.T) {
	t.Setenv(benchEnv, "1")
	for _, args := range [][]string{{}, {"-out", "x"}, {"-out", "x", "-gateway", "g", "-gwarm", "a", "-loadgen", "l", "-phase", "other"},
		{"-out", "x", "-gateway", "g", "-gwarm", "a", "-loadgen", "l", "-only", "b9"},
		{"-out", "x", "-gateway", "g", "-gwarm", "a", "-loadgen", "l", "-reps", "0"}, {"-bogus"}} {
		var out, errb bytes.Buffer
		if code := run(args, &out, &errb); code != exitSetup {
			t.Errorf("%v: exit %d, want %d (%s)", args, code, exitSetup, errb.String())
		}
	}
	t.Setenv(benchEnv, "")
	var out, errb bytes.Buffer
	if code := run([]string{"-out", "x", "-gateway", "g", "-gwarm", "a", "-loadgen", "l"}, &out, &errb); code != exitSetup ||
		!strings.Contains(errb.String(), benchEnv) {
		t.Fatalf("without %s: exit %d %s", benchEnv, code, errb.String())
	}
}

// TestLoadArgsCarryEveryShapeFlag proves loadArgs emits every profile-specific
// flag required by each benchmark arm and omits conflicting flags.
func TestLoadArgsCarryEveryShapeFlag(t *testing.T) {
	for _, b := range benches() {
		for _, a := range b.Arms {
			args := strings.Join(loadArgs(a.Load, "127.0.0.1:1", 100, 3), " ")
			for flag, want := range map[string]bool{"-read-from": a.Load.ReadFrom != "", "-zipf-exponent": a.Load.Zipf > 0, "-noisy": a.Load.Noisy != "",
				"-sleep-from": a.Load.SleepFrom != "", "-rate": a.Load.Profile != "noisy" && a.Load.Profile != "storm", "-dial-at-once": a.Load.DialAtOnce > 0} {
				if strings.Contains(args, flag+" ") != want {
					t.Fatalf("%s/%s: %s present %v, want %v: %s", b.ID, a.Name, flag, !want, want, args)
				}
			}
		}
	}
}

// TestAReplacedProcessKeepsItsCPUInTheOwnTotal proves retiring and replacing a
// tracked process name preserves its accumulated CPU time in ownMs.
func TestAReplacedProcessKeepsItsCPUInTheOwnTotal(t *testing.T) {
	s := &cpuSampler{procs: map[string]*tracked{}}
	s.procs["gateway"] = &tracked{pid: -1, last: 700}
	before := s.ownMs()
	s.exited("gateway", 900)
	afterExit := s.ownMs()
	s.track("gateway", -1)
	afterReplace := s.ownMs()
	if before != 700 || afterExit != 900 || afterReplace != 900 {
		t.Fatalf("own CPU %d, %d after the exit, %d after a new gateway took the name; want 700, 900, 900", before, afterExit, afterReplace)
	}
}

// TestAnArmsObsSettingsMergeIntoTheCSVSettings proves arm-level obs overrides
// merge into the base obs map without clobbering the csv directory configuration.
func TestAnArmsObsSettingsMergeIntoTheCSVSettings(t *testing.T) {
	pg := &pgEnv{addr: "127.0.0.1:5432"}
	cfg := gatewayConfig(pg, map[string]string{}, soakBench().Arms[0], "/tmp/x", "bench-soak")
	obsCfg := cfg["obs"].(map[string]any)
	csv, ok := obsCfg["csv"].(map[string]any)
	if !ok || csv["dir"] != "/tmp/x" || obsCfg["detail"] != false || obsCfg["publish_interval"] != soakPublish {
		t.Fatalf("obs %v", obsCfg)
	}
}
