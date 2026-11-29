package adv_test

import (
	"fmt"
	a "github.com/nickstrad/mini-gateway/internal/admission"
	"math"
	"math/rand"
	"testing"
)

func limit(t *testing.T, floor, ceiling int) *a.Limit {
	t.Helper()
	l, e := a.NewLimit(a.LimitConfig{Adaptive: true, Floor: floor, Ceiling: ceiling, Threshold: 100 * a.Millisecond, MinInterval: 17, MaxStep: 3})
	if e != nil {
		t.Fatal(e)
	}
	return l
}
func gate(t *testing.T, rate, burst int64, cap int) *a.Gate {
	t.Helper()
	g, e := a.NewGate(a.GateConfig{Rate: rate, Burst: burst, MaxStates: cap})
	if e != nil {
		t.Fatal(e)
	}
	return g
}
func seed(t *testing.T, n int64) *rand.Rand {
	t.Helper()
	t.Logf("seed=%d REPLAY: go test -count=1 -run '^%s$' ./agent_work/adversarial/c10-limit-gate", n, t.Name())
	return rand.New(rand.NewSource(n))
}
func bounds(t *testing.T, f, c int, s int64) {
	r := seed(t, s)
	l := limit(t, f, c)
	var now int64
	for i := 0; i < 12000; i++ {
		now += int64(r.Intn(33))
		l.Sent(now)
		switch r.Intn(5) {
		case 0:
			l.Timeout(now)
		case 1:
			l.ConnectionLost(now)
		case 2:
			l.Ignore(now, a.NotSignalClient)
		default:
			l.Sample(now, int64(r.Intn(250))*a.Millisecond, r.Intn(c+1), false)
		}
		if l.Limit() < f || l.Limit() > c {
			t.Fatalf("op=%d limit=%d bounds=[%d,%d]", i, l.Limit(), f, c)
		}
		if e := l.Check(); e != nil {
			t.Fatal(e)
		}
	}
	if e := l.Quiesce(); e != nil {
		t.Fatal(e)
	}
}
func TestAdv_1_SingleSlot(t *testing.T)      { bounds(t, 1, 1, 101) }
func TestAdv_1_MaximumCeiling(t *testing.T)  { bounds(t, 1, a.MaxFairLimit, 102) }
func TestAdv_1_NarrowHighRange(t *testing.T) { bounds(t, a.MaxFairLimit-1, a.MaxFairLimit, 103) }
func TestAdv_2_InterposedIncreaseDoesNotResetCooldown(t *testing.T) {
	seed(t, 201)
	l := limit(t, 1, 31)
	l.Sent(0)
	l.Timeout(0)
	for i := int64(1); i < 17; i++ {
		l.Sent(i)
		l.Sample(i, 0, 31, false)
		before := l.Limit()
		l.Sent(i)
		l.ConnectionLost(i)
		if l.Limit() != before {
			t.Fatalf("cooldown bypass at %d: %d -> %d", i, before, l.Limit())
		}
	}
}
func TestAdv_2_CompletionsBelowHalfAfterOddDecrease(t *testing.T) {
	seed(t, 202)
	l := limit(t, 1, 32)
	l.Sent(0)
	l.Timeout(0)
	for i := int64(1); i < 200; i++ {
		b := l.Limit()
		l.Sent(i)
		l.Sample(i, 0, (b-1)/2, false)
		if l.Limit() != b {
			t.Fatalf("underloaded limit rose %d -> %d", b, l.Limit())
		}
	}
}
func TestAdv_2_MixedFailuresSameTimestamp(t *testing.T) {
	seed(t, 203)
	l := limit(t, 1, 65536)
	for i := 0; i < 2000; i++ {
		l.Sent(99)
		if i%2 == 0 {
			l.Timeout(99)
		} else {
			l.ConnectionLost(99)
		}
	}
	s := l.Snapshot()
	if s.DecreasesTotal() != 1 || s.DecreaseSteps != 3 {
		t.Fatalf("failure burst bypassed governor: %+v", s)
	}
}
func TestAdv_3_ErrorRepliesDuringTimeoutCooldown(t *testing.T) {
	seed(t, 301)
	l := limit(t, 1, 19)
	l.Sent(0)
	l.Timeout(0)
	b := l.Limit()
	for i := int64(1); i < 100; i++ {
		l.Sent(i * 100)
		l.Sample(i*100, math.MaxInt64, 19, true)
	}
	if l.Limit() != b {
		t.Fatalf("SQL error decreased %d -> %d", b, l.Limit())
	}
}
func TestAdv_3_ClientAndShutdownAlternation(t *testing.T) {
	seed(t, 302)
	l := limit(t, 1, 19)
	for i := int64(0); i < 100; i++ {
		l.Sent(i)
		l.Ignore(i, a.NotSignal(i%2+1))
	}
	if l.Limit() != 19 || l.Outstanding() != 0 {
		t.Fatalf("non-signals changed state: %+v", l.Snapshot())
	}
}
func TestAdv_3_TimeWithoutSamples(t *testing.T) {
	seed(t, 303)
	l := limit(t, 1, 19)
	l.Sent(0)
	l.Timeout(0)
	b := l.Limit()
	for _, n := range []int64{1, 1000000, math.MaxInt64} {
		l.Advance(n)
	}
	if l.Limit() != b {
		t.Fatalf("clock alone changed limit %d -> %d", b, l.Limit())
	}
}
func queues(t *testing.T, n int) *a.Queues {
	t.Helper()
	q, e := a.New(a.Config{Rule: a.RuleTimeout, Capacity: 64, TenantCapacity: 64})
	if e != nil {
		t.Fatal(e)
	}
	f, e := a.NewFair(a.FairConfig{Limit: n, MaxLeases: n})
	if e != nil {
		t.Fatal(e)
	}
	q.SetDispatcher(f)
	return q
}
func TestAdv_4_HeldLeasesSurviveFloorDrop(t *testing.T) {
	seed(t, 401)
	q := queues(t, 7)
	for i := 0; i < 7; i++ {
		if !q.LeaseStart(0, "holder") {
			t.Fatal("start")
		}
	}
	q.SetLimit(1, 1)
	q.Push(1, "new", 1)
	if _, ok := q.Pop(1); ok || q.InFlight() != 7 {
		t.Fatalf("lend/preemption with seven holders: inFlight=%d", q.InFlight())
	}
}
func TestAdv_4_ReleaseOnlyToEquality(t *testing.T) {
	seed(t, 402)
	q := queues(t, 7)
	for i := 0; i < 7; i++ {
		q.LeaseStart(0, "holder")
	}
	q.SetLimit(1, 2)
	q.Push(1, "holder", 99)
	for i := 0; i < 5; i++ {
		q.LeaseEnd(1, "holder")
	}
	if _, ok := q.Pop(1); ok {
		t.Fatal("lent at equality after releasing five leases")
	}
	q.LeaseEnd(1, "holder")
	if _, ok := q.Pop(1); !ok {
		t.Fatal("did not lend below limit")
	}
}
func TestAdv_4_IncreaseDispatchesWithoutClockTick(t *testing.T) {
	seed(t, 403)
	q := queues(t, 5)
	l := limit(t, 1, 5)
	q.SetAdaptive(l)
	q.LeaseStart(0, "x")
	q.LeaseStart(0, "x")
	q.LimitSent(0)
	q.LimitTimeout(0)
	q.LimitSent(17)
	q.LimitTimeout(17)
	q.LimitSent(34)
	q.LimitTimeout(34)
	q.Push(34, "x", 1)
	if _, ok := q.Pop(34); ok {
		t.Fatal("lent at limit")
	}
	q.LimitSent(34)
	q.LimitSample(34, 0, false)
	if _, ok := q.Pop(34); !ok {
		t.Fatalf("same-time increase failed to release: limit=%d held=%d", q.Limit(), q.InFlight())
	}
}
func step(t *testing.T, s int64, gap int64) {
	seed(t, s)
	l := limit(t, 2, 37)
	var n int64
	for i := 0; i < 2000; i++ {
		n += gap
		b := l.Limit()
		l.Sent(n)
		l.Sample(n, 200*a.Millisecond, 37, false)
		if l.Limit() > b {
			t.Fatalf("slow sample raised %d -> %d", b, l.Limit())
		}
	}
	for l.Limit() < 37 {
		n++
		b := l.Limit()
		l.Sent(n)
		l.Sample(n, 50*a.Millisecond, 37, false)
		if l.Limit() != b+1 {
			t.Fatalf("recovery step=%d expected %d", l.Limit(), b+1)
		}
	}
}
func TestAdv_5_SubIntervalLatencyStorm(t *testing.T) { step(t, 501, 1) }
func TestAdv_5_SparseLatencySteps(t *testing.T)      { step(t, 502, 1000000000) }
func TestAdv_5_TiedSlowCompletions(t *testing.T)     { step(t, 503, 0) }
func TestAdv_11_PrimeRateSlidingWindows(t *testing.T) {
	r := seed(t, 1101)
	g := gate(t, 997, 7, 4)
	var now int64
	var accepted []int64
	for i := 0; i < 4000; i++ {
		now += int64(r.Intn(1000000))
		if g.Allow(now, "x") {
			accepted = append(accepted, now)
		}
	}
	for i, x := range accepted {
		for j := i; j < len(accepted); j++ {
			bound := (accepted[j]-x)/g.Config().Emission() + 7
			if int64(j-i+1) > bound {
				t.Fatalf("window [%d,%d] allowed=%d bound=%d", x, accepted[j], j-i+1, bound)
			}
		}
	}
}
func TestAdv_11_AlternatingQuietAndDebt(t *testing.T) {
	seed(t, 1102)
	g := gate(t, 3, 11, 1)
	for h := int64(0); h < 12; h++ {
		now := h * 3600 * a.Second
		for i := 0; i < 11; i++ {
			if !g.Allow(now, "x") {
				t.Fatalf("burst short at hour=%d item=%d", h, i)
			}
		}
		if g.Allow(now, "x") {
			t.Fatalf("quiet time banked excess credit at hour=%d", h)
		}
	}
}
func TestAdv_11_PermutationIndependentTenants(t *testing.T) {
	r := seed(t, 1103)
	g := gate(t, 1, 5, 64)
	for round := 0; round < 6; round++ {
		for _, id := range r.Perm(64) {
			got := g.Allow(0, fmt.Sprint(id))
			if got != (round < 5) {
				t.Fatalf("tenant=%d round=%d allow=%v", id, round, got)
			}
		}
	}
}
func TestAdv_14_LazyEvictionFourArrivalPromise(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: claim 14 narrowed: the gate evicts at most four paid-off states per arrival, so n expired states are gone after at most ceil(n/4) later arrivals; state stays bounded by the cap. See agent_work/chunks/c10-limit-gate/ADVERSARIAL.md.")
	seed(t, 1401)
	g := gate(t, 1, 1, 64)
	for i := 0; i < 40; i++ {
		g.Allow(0, fmt.Sprintf("old%02d", i))
	}
	for i := 0; i < 4; i++ {
		g.Allow(a.Second, fmt.Sprint("fresh", i))
	}
	if _, ok := g.TAT("old39"); ok {
		t.Fatalf("paid state old39 survives four arrivals; states=%d (NOTES claim 14 promises eviction within four arrivals)", g.States())
	}
}
func TestAdv_14_DebtCannotBeDisplacedByChurn(t *testing.T) {
	seed(t, 1402)
	g := gate(t, 1, 3, 1)
	for i := 0; i < 3; i++ {
		g.Allow(0, "victim")
	}
	for i := 0; i < 10000; i++ {
		if g.Allow(0, fmt.Sprint(i)) {
			t.Fatalf("new tenant %d displaced debt", i)
		}
	}
	if g.Allow(0, "victim") {
		t.Fatal("victim gained extra credit")
	}
	if e := g.Check(); e != nil {
		t.Fatal(e)
	}
}
func TestAdv_14_SweepAtExpiryAndHeapTies(t *testing.T) {
	seed(t, 1403)
	g := gate(t, 7, 2, 64)
	for i := 63; i >= 0; i-- {
		g.Allow(0, fmt.Sprint(i))
	}
	g.Sweep(g.Config().Emission() - 1)
	if g.States() != 64 {
		t.Fatalf("premature eviction: %d", g.States())
	}
	g.Sweep(g.Config().Emission())
	if g.States() != 0 {
		t.Fatalf("expired heap ties remain: %d", g.States())
	}
}
func TestAdv_16_SaturatedDebtNeverReopens(t *testing.T) {
	seed(t, 1601)
	g := gate(t, 1, a.MaxGateBurst, 1)
	if !g.Allow(math.MaxInt64-2, "x") {
		t.Fatal("first refused")
	}
	for i := 0; i < 10; i++ {
		g.Sweep(math.MaxInt64)
		if g.Allow(math.MaxInt64, "x") {
			t.Fatal("saturated debt reopened")
		}
	}
	if e := g.Check(); e != nil {
		t.Fatal(e)
	}
}
func TestAdv_16_LaterNearMaximum(t *testing.T) {
	r := seed(t, 1602)
	for i := 0; i < 10000; i++ {
		d := r.Int63()
		off := r.Int63n(100000)
		n := int64(math.MaxInt64) - off
		want := int64(math.MaxInt64)
		if d <= off {
			want = n + d
		}
		if got := a.Later(n, d); got != want {
			t.Fatalf("Later(%d,%d)=%d want=%d", n, d, got, want)
		}
	}
}
func TestAdv_16_FloorAccountingEndOfTime(t *testing.T) {
	seed(t, 1603)
	l := limit(t, 1, 2)
	l.Sent(0)
	l.Timeout(0)
	l.Advance(math.MaxInt64)
	s := l.Snapshot()
	if s.TimeAtFloor != math.MaxInt64 {
		t.Fatalf("floor duration wrapped: %d", s.TimeAtFloor)
	}
	if e := s.Check(); e != nil {
		t.Fatal(e)
	}
}
