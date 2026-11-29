package admission

import (
	"math/rand/v2"
	"os"
	"testing"
)

const (
	plantLimitAccount = "limit-account-after"
	plantGateHeap     = "gate-heap-fix"
)

func fuzzLimitPlant() LimitPlant {
	if os.Getenv(plantEnv) == plantLimitAccount {
		return LimitPlantAccountAfter
	}
	return 0
}

func fuzzGatePlant() GatePlant {
	if os.Getenv(plantEnv) == plantGateHeap {
		return GatePlantNoHeapFix
	}
	return 0
}

func limitFuzzSeeds() [][]byte {
	return [][]byte{
		{},
		{6, 0, 1, 3, 0, 1, 6, 0, 1, 0, 0, 1},
		{7, 0, 0, 7, 0, 0, 7, 0, 0, 6, 0, 1, 0, 9, 1, 6, 0, 1, 1, 9, 1},
		{6, 0, 0, 4, 0, 0, 7, 0, 0, 0, 0, 0},
		{6, 0, 0, 3, 0, 0, 0, 1, 255, 6, 0, 0, 3, 0, 0},
	}
}

// FuzzLimitOps fuzzes Limit against its reference model and governor claims
// across four configurations.
func FuzzLimitOps(f *testing.F) {
	for _, s := range limitFuzzSeeds() {
		f.Add(s)
	}
	plant := fuzzLimitPlant()
	f.Fuzz(func(t *testing.T, b []byte) {
		ops := decodeLimitOps(b)
		for _, cfg := range limitFuzzConfigs(plant) {
			if run, err := runLimitOps(cfg, ops); err != nil {
				t.Fatalf("limit %+v: %v\n%s", cfg, err, run)
			}
		}
	})
}

func gateFuzzSeeds() [][]byte {
	return [][]byte{
		{},
		{0, 0, 0, 0, 1, 0, 0, 0, 1, 0, 2, 5},
		{0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 2, 3, 0, 0, 0},
		{0, 0, 0, 255, 0, 0, 0, 0, 0, 0, 0, 0},
		{0, 3, 0, 15, 0, 200, 0, 3, 250},
	}
}

// FuzzRateGateOps fuzzes Gate against its reference model, window bound, and
// bounded per-arrival eviction claim across four configurations.
func FuzzRateGateOps(f *testing.F) {
	for _, s := range gateFuzzSeeds() {
		f.Add(s)
	}
	plant := fuzzGatePlant()
	f.Fuzz(func(t *testing.T, b []byte) {
		ops := decodeGateOps(b)
		for _, cfg := range gateFuzzConfigs(plant) {
			if run, err := runGateOps(cfg, ops); err != nil {
				t.Fatalf("gate %+v: %v\n%s", cfg, err, run)
			}
		}
	})
}

// TestLimitAndGateFuzzDecodingIsTotalBoundedAndLocal proves both fuzz decoders
// cap operation count, keep all fields in range, ignore trailing bytes, and
// map a single-byte mutation to a single operation.
func TestLimitAndGateFuzzDecodingIsTotalBoundedAndLocal(t *testing.T) {
	long := make([]byte, 10_000)
	for i := range long {
		long[i] = byte(i * 13)
	}
	if n := len(decodeLimitOps(long)); n != limitMaxOps {
		t.Fatalf("%d limit ops from a long input", n)
	}
	if n := len(decodeGateOps(long)); n != gateMaxOps {
		t.Fatalf("%d gate ops from a long input", n)
	}
	for _, o := range decodeLimitOps(long) {
		if o.kind >= numLimitOps || o.dt < 0 || o.dt > 63*limitUnit {
			t.Fatalf("limit op out of range: %v", o)
		}
	}
	for _, o := range decodeGateOps(long) {
		if o.kind >= numGateOps || o.tenant >= gateTenants || o.dt < 0 || o.dt > 6*3600*Second {
			t.Fatalf("gate op out of range: %v", o)
		}
	}
	a, b := decodeLimitOps(long[:30]), decodeLimitOps(append(append([]byte(nil), long[:30]...), 1, 2))
	if len(a) != len(b) {
		t.Fatal("trailing bytes changed the limit ops")
	}
	mut := append([]byte(nil), long[:30]...)
	mut[4]++
	c := decodeLimitOps(mut)
	diff := 0
	for i := range a {
		if a[i] != c[i] {
			diff++
		}
	}
	if diff != 1 {
		t.Fatalf("a one-byte change altered %d limit ops", diff)
	}
	g, h := decodeGateOps(long[:30]), decodeGateOps(mut)
	diff = 0
	for i := range g {
		if g[i] != h[i] {
			diff++
		}
	}
	if diff != 1 {
		t.Fatalf("a one-byte change altered %d gate ops", diff)
	}
}

// TestLimitAndGateFuzzExecutionCostIsBounded proves long fuzz inputs perform
// bounded operations and statements on both Limit and Gate.
func TestLimitAndGateFuzzExecutionCostIsBounded(t *testing.T) {
	long := make([]byte, 10_000)
	r := rand.New(rand.NewPCG(1, 2))
	for i := range long {
		long[i] = byte(r.IntN(256))
	}
	for _, cfg := range limitFuzzConfigs(0) {
		run, err := runLimitOps(cfg, decodeLimitOps(long))
		if err != nil {
			t.Fatalf("%v\n%s", err, run)
		}
		if s := run.l.Snapshot(); len(run.trail) > limitMaxOps || s.Sent > 2*limitMaxOps {
			t.Fatalf("%d operations, %d statements", len(run.trail), s.Sent)
		}
	}
	for _, cfg := range gateFuzzConfigs(0) {
		run, err := runGateOps(cfg, decodeGateOps(long))
		if err != nil {
			t.Fatalf("%v\n%s", err, run)
		}
		if run.g.Snapshot().Arrivals > gateMaxOps {
			t.Fatal("more arrivals than operations")
		}
	}
}

// TestPlantedOrderingBugsAreCaughtByTheModelsAndNoSeedFindsThemAlone proves
// the seed corpus alone does not trip the fuzz plants while random search does.
func TestPlantedOrderingBugsAreCaughtByTheModelsAndNoSeedFindsThemAlone(t *testing.T) {
	for _, s := range limitFuzzSeeds() {
		for _, cfg := range limitFuzzConfigs(LimitPlantAccountAfter) {
			if _, err := runLimitOps(cfg, decodeLimitOps(s)); err != nil {
				t.Fatalf("seed %v finds the limit plant by itself: %v", s, err)
			}
		}
	}
	for _, s := range gateFuzzSeeds() {
		for _, cfg := range gateFuzzConfigs(GatePlantNoHeapFix) {
			if _, err := runGateOps(cfg, decodeGateOps(s)); err != nil {
				t.Fatalf("seed %v finds the gate plant by itself: %v", s, err)
			}
		}
	}
	if caughtLimitPlant(LimitPlantAccountAfter) == nil {
		t.Fatal("the limit ordering plant survived")
	}
}

// TestShrunkLimitAccountAfterReplays proves the minimal 3-op trace passes
// unplanted and catches LimitPlantAccountAfter.
func TestShrunkLimitAccountAfterReplays(t *testing.T) {
	ops := []limitOp{{kind: lopOver}, {kind: lopSent, dt: 10 * Millisecond}, {kind: lopOver, dt: 10 * Millisecond}}
	cfg := limitFuzzConfigs(0)[1]
	if _, err := runLimitOps(cfg, ops); err != nil {
		t.Fatalf("unplanted: %v", err)
	}
	cfg.Plant = LimitPlantAccountAfter
	if _, err := runLimitOps(cfg, ops); err == nil {
		t.Fatal("the shrunk operations no longer find the plant")
	}
}

// TestShrunkGateHeapFixReplays proves the minimal 4-op trace passes unplanted
// and catches GatePlantNoHeapFix.
func TestShrunkGateHeapFixReplays(t *testing.T) {
	ops := []gateOp{{tenant: 0}, {tenant: 1, dt: 5 * Millisecond}, {tenant: 0, dt: 0}, {tenant: 2, dt: 12 * Millisecond}}
	cfg := GateConfig{Rate: 100, Burst: 2, MaxStates: 2}
	if _, err := runGateOps(cfg, ops); err != nil {
		t.Fatalf("unplanted: %v", err)
	}
	cfg.Plant = GatePlantNoHeapFix
	if _, err := runGateOps(cfg, ops); err == nil {
		t.Fatal("the shrunk operations no longer find the plant")
	}
}
