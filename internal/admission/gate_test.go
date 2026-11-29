package admission

import (
	"errors"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

func randomGateOps(r *rand.Rand, n int) []gateOp {
	ops := make([]gateOp, n)
	for i := range ops {
		ops[i] = gateOp{tenant: r.IntN(gateTenants), dt: gateStep(byte(r.IntN(250)))}
		switch r.IntN(60) {
		case 0:
			ops[i].kind = gopSweep
		case 1:
			ops[i] = gateOp{kind: gopToEnd, arg: r.IntN(4)}
		}
		if r.IntN(3) == 0 {
			ops[i].dt = 0
		}
	}
	return ops
}

// TestGateAgreesWithTheReferenceModelAtEveryArrival proves Gate matches the
// reference model across 300 random 200-op runs per fuzz configuration.
func TestGateAgreesWithTheReferenceModelAtEveryArrival(t *testing.T) {
	for ci, cfg := range gateFuzzConfigs(0) {
		for seed := range 300 {
			r := rand.New(rand.NewPCG(uint64(seed), uint64(ci)+100))
			if run, err := runGateOps(cfg, randomGateOps(r, 200)); err != nil {
				t.Fatalf("config %d seed %d: %v\n%s", ci, seed, err, run)
			}
		}
	}
}

func gate(t *testing.T, cfg GateConfig) *Gate {
	t.Helper()
	g, err := NewGate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// TestGateWindowBoundHoldsForDenseArrivals proves every window of width w over
// 20,000 dense arrivals admits at most floor(w*rate) + burst requests.
func TestGateWindowBoundHoldsForDenseArrivals(t *testing.T) {
	g := gate(t, GateConfig{Rate: 100, Burst: 5})
	var allowed []Time
	r := rand.New(rand.NewPCG(3, 3))
	var now Time
	for range 20000 {
		now += Time(r.IntN(3)) * Millisecond
		if g.Allow(now, "a") {
			allowed = append(allowed, now)
		}
	}
	for i := range allowed {
		for j := i; j < len(allowed) && j < i+400; j++ {
			w := allowed[j] - allowed[i]
			if int64(j-i+1) > w*100/Second+5 {
				t.Fatalf("%d allowed in %dns at 100/s burst 5", j-i+1, w)
			}
		}
	}
	if len(allowed) < 900 {
		t.Fatalf("only %d allowed over %dns", len(allowed), now)
	}
}

// TestGateBurstAfterAQuietHourIsStillTheBurst proves idle time never banks
// credit beyond Burst.
func TestGateBurstAfterAQuietHourIsStillTheBurst(t *testing.T) {
	g := gate(t, GateConfig{Rate: 10, Burst: 4})
	for range 10 {
		g.Allow(0, "a")
	}
	n := 0
	for range 100 {
		if g.Allow(3600*Second, "a") {
			n++
		}
	}
	if n != 4 {
		t.Fatalf("a burst after a quiet hour allowed %d, burst 4", n)
	}
}

// TestGateArrivalExactlyAtItsTheoreticalArrivalTime proves exact boundary
// admission at TAT - Tolerance and at TAT itself.
func TestGateArrivalExactlyAtItsTheoreticalArrivalTime(t *testing.T) {
	g := gate(t, GateConfig{Rate: 10, Burst: 2})
	if !g.Allow(0, "a") || !g.Allow(0, "a") || g.Allow(0, "a") {
		t.Fatal("burst 2 at one instant")
	}
	tat, _ := g.TAT("a")
	if tat != 200*Millisecond {
		t.Fatalf("tat %d", tat)
	}
	if g.Allow(100*Millisecond-1, "a") {
		t.Fatal("allowed 1ns before tat - tolerance")
	}
	if !g.Allow(100*Millisecond, "a") {
		t.Fatal("refused exactly at tat - tolerance")
	}
	tat, _ = g.TAT("a")
	if !g.Allow(tat, "a") || !g.Allow(tat, "a") {
		t.Fatal("refused exactly at the theoretical arrival time")
	}
}

// TestGateQuietTenantStateIsRemovedAndRecreatedWithNoExtraCredit proves paid-off
// states are evicted on Sweep or later arrivals and recreate with exactly Burst.
func TestGateQuietTenantStateIsRemovedAndRecreatedWithNoExtraCredit(t *testing.T) {
	g := gate(t, GateConfig{Rate: 10, Burst: 3})
	for range 3 {
		g.Allow(0, "a")
	}
	if g.States() != 1 {
		t.Fatalf("%d states", g.States())
	}
	g.Sweep(300*Millisecond - 1)
	if g.States() != 1 {
		t.Fatal("state with debt removed")
	}
	g.Sweep(300 * Millisecond)
	if g.States() != 0 {
		t.Fatalf("a quiet tenant kept %d states at its tat", g.States())
	}
	n := 0
	for range 10 {
		if g.Allow(10*Second, "a") {
			n++
		}
	}
	if n != 3 || g.States() != 1 {
		t.Fatalf("re-created state allowed %d (burst 3), states %d", n, g.States())
	}
	g.Allow(20*Second, "b")
	s := g.Snapshot()
	if s.Evicted != 2 || s.Created != 3 {
		t.Fatalf("lazy eviction at an arrival: created %d evicted %d", s.Created, s.Evicted)
	}
}

// TestGateCapRefusesNewcomersWhileEveryStateCarriesDebt proves MaxStates fails
// closed with GateRefusedCap while all held tenants carry debt, admits once one
// expires, and that GatePlantEvictDebt breaks this protection.
func TestGateCapRefusesNewcomersWhileEveryStateCarriesDebt(t *testing.T) {
	cfg := GateConfig{Rate: 10, Burst: 1, MaxStates: 2}
	g := gate(t, cfg)
	g.Allow(0, "a")
	g.Allow(50*Millisecond, "b")
	if g.Allow(60*Millisecond, "c") {
		t.Fatal("a newcomer was allowed with the cap full of debt")
	}
	if s := g.Snapshot(); s.Refused[GateRefusedCap] != 1 || s.States.Value != 2 {
		t.Fatalf("%+v", s)
	}
	if !g.Allow(100*Millisecond, "c") {
		t.Fatal("refused once a state's debt was paid")
	}
	if _, ok := g.TAT("a"); ok {
		t.Fatal("a kept its state")
	}
	if g.Allow(110*Millisecond, "b") {
		t.Fatal("b's debt was forgiven")
	}
	cfg.Plant = GatePlantEvictDebt
	p := gate(t, cfg)
	p.Allow(0, "a")
	p.Allow(50*Millisecond, "b")
	if !p.Allow(60*Millisecond, "c") || !p.Allow(70*Millisecond, "a") {
		t.Fatal("the evict-debt plant did not let a tenant evict another's debt")
	}
}

// TestGateTenantCannotEvictAnothersDebtToGainCredit proves a flood of distinct
// tenant names cannot evict active debt from existing tenants.
func TestGateTenantCannotEvictAnothersDebtToGainCredit(t *testing.T) {
	g := gate(t, GateConfig{Rate: 1, Burst: 1, MaxStates: 2})
	g.Allow(0, "victim")
	g.Allow(0, "attacker")
	for i := range 50 {
		g.Allow(Time(i)*Millisecond, "x"+strconv.Itoa(i))
	}
	if g.Allow(500*Millisecond, "attacker") || g.Allow(500*Millisecond, "victim") {
		t.Fatal("debt lost to a stream of new tenants")
	}
}

// TestGateSaturatesNearTheLargestInstant proves TAT saturates at math.MaxInt64
// without overflow and never admits again once saturated.
func TestGateSaturatesNearTheLargestInstant(t *testing.T) {
	for _, now := range []Time{math.MaxInt64 - 1, math.MaxInt64, math.MaxInt64 - 3*Second/2} {
		g := gate(t, GateConfig{Rate: 1, Burst: 2})
		allowed := 0
		for range 5 {
			if g.Allow(now, "a") {
				allowed++
			}
		}
		tat, _ := g.TAT("a")
		if tat < now || allowed < 1 || allowed > 2 {
			t.Fatalf("at %d: %d allowed of burst 2, tat %d", now, allowed, tat)
		}
		if now == math.MaxInt64-3*Second/2 && (allowed != 2 || tat != math.MaxInt64) {
			t.Fatalf("1.5s before the end: %d allowed, tat %d", allowed, tat)
		}
		if g.Allow(math.MaxInt64, "a") && tat == math.MaxInt64 {
			t.Fatal("a saturated theoretical arrival time admitted again")
		}
		if err := g.Check(); err != nil {
			t.Fatal(err)
		}
	}
}

// TestGateBoundedWorkPerArrival proves a single arrival evicts at most
// GateEvictPerOp expired states while Sweep clears the rest.
func TestGateBoundedWorkPerArrival(t *testing.T) {
	g := gate(t, GateConfig{Rate: 1000, Burst: 1, MaxStates: 2000})
	for i := range 2000 {
		g.Allow(0, "t"+strconv.Itoa(i))
	}
	before := g.Snapshot().Evicted
	g.Allow(Second, "z")
	if got := g.Snapshot().Evicted - before; got != GateEvictPerOp {
		t.Fatalf("one arrival evicted %d states", got)
	}
	g.Sweep(Second)
	if g.States() != 1 {
		t.Fatalf("sweep left %d", g.States())
	}
}

// TestGateCountsPerTenantAndFoldsPastTheStatsCap proves per-tenant counters fold
// into OtherTenant past MaxTenantStats and Check detects broken conservation.
func TestGateCountsPerTenantAndFoldsPastTheStatsCap(t *testing.T) {
	g := gate(t, GateConfig{Rate: 1, Burst: 1, MaxStates: 16})
	for i := range MaxTenantStats + 5 {
		g.Allow(Time(i), "t"+strconv.Itoa(i))
		g.Allow(Time(i), "t"+strconv.Itoa(i))
	}
	s := g.Snapshot()
	if len(s.PerTenant) != MaxTenantStats+1 || s.Check() != nil {
		t.Fatalf("%d rows: %v", len(s.PerTenant), s.Check())
	}
	var other GateTenantSnapshot
	for _, r := range s.PerTenant {
		if r.Tenant == OtherTenant {
			other = r
		}
	}
	if other.Arrivals != 10 {
		t.Fatalf("other row %+v", other)
	}
	if s.Arrivals != s.Allows+s.RefusedTotal() || s.RefusedTotal() == 0 {
		t.Fatalf("%+v", s)
	}
	s.Allows++
	if s.Check() == nil {
		t.Fatal("broken conservation passed")
	}
	if (GateSnapshot{}).Check() != nil || (GateSnapshot{Arrivals: 1}).Check() == nil {
		t.Fatal("off gate check")
	}
}

// TestGateConfigFailsClosedNamingTheKey proves invalid GateConfig fields fail
// with ErrConfig naming the key, zero config is a valid off gate, and Emission rounds up.
func TestGateConfigFailsClosedNamingTheKey(t *testing.T) {
	cases := []struct {
		cfg GateConfig
		key string
	}{
		{GateConfig{Rate: -1}, "rate_gate.rate_per_s"},
		{GateConfig{Rate: MaxGateRate + 1}, "rate_gate.rate_per_s"},
		{GateConfig{Rate: 1, Burst: -1}, "rate_gate.burst"},
		{GateConfig{Rate: 1, MaxStates: -1}, "rate_gate.max_tenants"},
		{GateConfig{Rate: 1, MaxStates: MaxGateStates + 1}, "rate_gate.max_tenants"},
		{GateConfig{}, "rate_gate.rate_per_s"},
	}
	for _, c := range cases {
		_, e := NewGate(c.cfg)
		if e == nil || !errors.Is(e, ErrConfig) || !strings.Contains(e.Error(), c.key) {
			t.Fatalf("%+v: %v, want an error naming %s", c.cfg, e, c.key)
		}
	}
	if (GateConfig{}).On() || (GateConfig{}).WithDefaults().Validate() != nil {
		t.Fatal("the zero gate config is not a valid off gate")
	}
	if e := (GateConfig{Rate: 3}).Emission(); e != 333333334 {
		t.Fatalf("emission %d rounds down", e)
	}
}

// TestGatePlantsAreCaughtByTheReferenceModel proves every GatePlant fault
// injection is detected by the reference model.
func TestGatePlantsAreCaughtByTheReferenceModel(t *testing.T) {
	for name, p := range map[string]GatePlant{"burst": GatePlantNoBurstBound, "evict-debt": GatePlantEvictDebt, "heap-fix": GatePlantNoHeapFix} {
		t.Run(name, func(t *testing.T) {
			var found error
			for ci, cfg := range gateFuzzConfigs(p) {
				for seed := range 300 {
					r := rand.New(rand.NewPCG(uint64(seed), uint64(ci)+100))
					if _, err := runGateOps(cfg, randomGateOps(r, 200)); err != nil {
						found = err
						break
					}
				}
			}
			if found == nil {
				t.Fatalf("plant %s survived", name)
			}
		})
	}
}

// TestGateExpiredStatesAreGoneAfterAtMostACeilingOfAQuarterOfThemArrivals proves
// the lazy eviction bound is exact: after k arrivals, max(0, n - GateEvictPerOp*k)
// of n expired states remain.
func TestGateExpiredStatesAreGoneAfterAtMostACeilingOfAQuarterOfThemArrivals(t *testing.T) {
	for _, n := range []int{1, 3, 4, 5, 16, 39, 40, 41, 64} {
		g := gate(t, GateConfig{Rate: 1, Burst: 1, MaxStates: 128})
		for i := range n {
			g.Allow(0, "old"+strconv.Itoa(i))
		}
		bound := (n + GateEvictPerOp - 1) / GateEvictPerOp
		for k := 1; k <= bound; k++ {
			g.Allow(Second, "new"+strconv.Itoa(k))
			old := g.States() - k
			if want := max(0, n-GateEvictPerOp*k); old != want {
				t.Fatalf("n %d: after %d arrivals %d expired states remain, want %d (at most %d evicted per arrival)", n, k, old, want, GateEvictPerOp)
			}
		}
		if old := g.States() - bound; old != 0 {
			t.Fatalf("n %d: %d expired states remain after ceil(n/%d) = %d arrivals", n, old, GateEvictPerOp, bound)
		}
	}
}
