package adv_test

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	a "github.com/nickstrad/mini-gateway/internal/admission"
)

const ms = a.Millisecond

func replay(t *testing.T, seed int64) {
	t.Helper()
	t.Logf("seed=%d; REPLAY: PATH=/usr/local/go/bin:$PATH go test -count=1 -timeout 120s -run '^%s$' ./agent_work/adversarial/cr04-head-to-head/...", seed, t.Name())
}

func queue(t *testing.T, rule a.RuleKind, lifo a.LIFOMode) *a.Queues {
	t.Helper()
	q, err := a.New(a.Config{Rule: rule, LIFO: lifo, Target: 2 * ms, Interval: 17 * ms, LIFOHold: 23 * ms, Capacity: 128, TenantCapacity: 64, MaxTenants: 8, Detail: true})
	if err != nil {
		t.Fatal(err)
	}
	f, err := a.NewFair(a.FairConfig{Limit: 8, MaxLeases: 32})
	if err != nil {
		t.Fatal(err)
	}
	q.SetDispatcher(f)
	l, err := a.NewLimit(a.LimitConfig{Adaptive: true, Floor: 2, Ceiling: 8, Threshold: 3 * ms, MinInterval: ms})
	if err != nil {
		t.Fatal(err)
	}
	if !q.SetAdaptive(l) {
		t.Fatal("attach limit")
	}
	return q
}

// Each entry is one isolated changed call. Outcomes have a real outstanding
// statement supplied by the fixture, so ignored samples cannot fake coverage.
var reports = []struct {
	name string
	call func(*a.Queues, int64)
}{
	{"start", func(q *a.Queues, n int64) { q.LeaseStart(n, "holder") }},
	{"end", func(q *a.Queues, n int64) { q.LeaseEnd(n, "holder") }},
	{"set", func(q *a.Queues, n int64) { q.SetLimit(n, 7) }},
	{"sent", func(q *a.Queues, n int64) { q.LimitSent(n) }},
	{"sample", func(q *a.Queues, n int64) { q.LimitSample(n, 4*ms, false) }},
	{"timeout", func(q *a.Queues, n int64) { q.LimitTimeout(n) }},
	{"lost", func(q *a.Queues, n int64) { q.LimitConnectionLost(n) }},
	{"ignore", func(q *a.Queues, n int64) { q.LimitIgnore(n, a.NotSignalClient) }},
}

func drain(q *a.Queues) (out []a.Shed) {
	for {
		s, ok := q.TakeShed()
		if !ok {
			return
		}
		out = append(out, s)
	}
}
func due(t *testing.T, q *a.Queues, n int64) {
	t.Helper()
	for i := 0; i < 10000; i++ {
		at := q.Next()
		if at == 0 || at > n {
			return
		}
		q.Sweep(at)
	}
	t.Fatal("timer does not advance")
}
func future(t *testing.T, q *a.Queues, n int64) {
	t.Helper()
	if at := q.Next(); at != 0 && at <= n {
		t.Fatalf("report at %d leaves due Next=%d depth=%d", n, at, q.Len())
	}
}
func deadline(t *testing.T, offset int64, stair bool) {
	replay(t, 0)
	for _, r := range reports {
		t.Run(r.name, func(t *testing.T) {
			q := queue(t, a.RuleTimeout, a.LIFOAdaptive)
			q.LeaseStart(0, "holder")
			q.LimitSent(0)
			q.Push(0, "a", 1)
			q.Push(3*ms, "b", 2)
			q.Push(8*ms, "a", 3)
			if stair {
				for n := 8*ms + 1; n < 17*ms; n += 123457 {
					q.SetLimit(n, 8)
					future(t, q, n)
				}
			}
			now := 17*ms + offset
			r.call(q, now)
			future(t, q, now)
			got := drain(q)
			want := []a.Shed{{ID: 1, Tenant: "a", Reason: a.ReasonRule, Wait: 17 * ms}, {ID: 3, Tenant: "a", Reason: a.ReasonRule, Wait: 9 * ms}}
			if now >= 20*ms {
				want = append(want, a.Shed{ID: 2, Tenant: "b", Reason: a.ReasonRule, Wait: 17 * ms})
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("at %d sheds=%v want exact deadlines %v", now, got, want)
			}
		})
	}
}
func TestAdv_1_ReportsAtDeadlineTie(t *testing.T)          { deadline(t, 0, false) }
func TestAdv_1_ReportsLeapAcrossTenants(t *testing.T)      { deadline(t, 1000*ms, false) }
func TestAdv_1_DenseReportsCannotStarveTimer(t *testing.T) { deadline(t, 0, true) }

func share(q *a.Queues, name string) int64 {
	for _, s := range q.Snapshot().PerTenant {
		if s.Tenant == name {
			return s.AtShare
		}
	}
	return 0
}
func TestAdv_1_ShareIntegralAcrossMovingLimit(t *testing.T) {
	replay(t, 0)
	q := queue(t, a.RuleTimeout, a.LIFOOff)
	q.SetLimit(0, 2)
	q.LeaseStart(0, "holder")
	q.Push(0, "waiter", 1)
	q.SetLimit(5*ms, 4)
	q.SetLimit(11*ms, 2)
	q.LeaseEnd(25*ms, "holder")
	// Holder has share 1 for [0,5), share 2 for [5,11), share 1
	// for [11,17); waiter expires at 17, raising holder's share to 2.
	if got := share(q, "holder"); got != 11*ms {
		t.Fatalf("at-share=%d want %d", got, 11*ms)
	}
	future(t, q, 25*ms)
}
func TestAdv_1_FloorIntegralAcrossRecovery(t *testing.T) {
	replay(t, 0)
	q := queue(t, a.RuleTimeout, a.LIFOOff)
	for i := int64(0); i < 6; i++ {
		q.LimitSent(i * ms)
		q.LimitTimeout(i * ms)
	}
	if q.Limit() != 2 {
		t.Fatalf("limit=%d want floor 2", q.Limit())
	}
	q.LeaseStart(6*ms, "holder")
	q.Push(6*ms, "waiter", 1)
	q.LimitSent(7 * ms)
	q.LimitSample(31*ms, 1, false) // recover after crossing queue deadline
	if q.Limit() != 3 {
		t.Fatalf("recovery limit=%d", q.Limit())
	}
	q.LimitSent(32 * ms)
	q.LimitTimeout(40 * ms)
	q.LeaseEnd(50*ms, "holder")
	if got := q.Adaptive().Snapshot().TimeAtFloor; got != 36*ms {
		t.Fatalf("time-at-floor=%d want %d", got, 36*ms)
	}
	future(t, q, 50*ms)
}
func TestAdv_1_SameInstantReportsDoNotDoubleCount(t *testing.T) {
	replay(t, 0)
	q := queue(t, a.RuleTimeout, a.LIFOAdaptive)
	q.SetLimit(0, 1)
	q.LeaseStart(0, "holder")
	q.Push(0, "waiter", 1)
	for i := 0; i < 100; i++ {
		q.SetLimit(17*ms, 1)
		future(t, q, 17*ms)
	}
	if got := share(q, "holder"); got != 17*ms {
		t.Fatalf("at-share=%d want %d", got, 17*ms)
	}
	if got := drain(q); len(got) != 1 || got[0].Wait != 17*ms {
		t.Fatalf("duplicate/missing sheds: %v", got)
	}
}

// The queue-event workload is fixed independently of report outcomes. Every
// report burst ends with the same dispatcher limit and lease occupancy as the
// reference, so later dispatch decisions have a meaningful twin oracle.
func sampling(t *testing.T, which []int) {
	for _, rule := range a.RuleKinds() {
		for _, lifo := range []a.LIFOMode{a.LIFOOff, a.LIFOAdaptive} {
			for seed := int64(41); seed < 49; seed++ {
				t.Run(fmt.Sprintf("%s/%s/seed=%d", rule, lifo, seed), func(t *testing.T) {
					replay(t, seed)
					rng := rand.New(rand.NewSource(seed))
					x, y := queue(t, rule, lifo), queue(t, rule, lifo)
					// Keep Fair attached. Transient leases end before each queue event.
					var now int64
					var id int64
					for phase := 0; phase < 30; phase++ {
						for j := 0; j < 18; j++ {
							name := fmt.Sprintf("tenant%d", (phase+j)%3)
							now += int64(rng.Intn(4)+1) * ms
							due(t, x, now)
							due(t, y, now)
							id++
							if x.Push(now, name, id) != y.Push(now, name, id) {
								t.Fatal("push diverged")
							}
							if j%3 != 0 {
								ix, ox := x.Pop(now)
								iy, oy := y.Pop(now)
								if ix != iy || ox != oy {
									t.Fatalf("pop differs: %d/%v vs %d/%v", ix, ox, iy, oy)
								}
							}
							if j%5 == 0 {
								x.Remove(now, id-1)
								y.Remove(now, id-1)
							}
							// Reports arrive strictly between queue events, often after a pop exposed
							// a younger head. Reference only wakes at Next, never at report instants.
							now += int64(rng.Intn(999999) + 1)
							due(t, x, now)
							for _, k := range which {
								// Supply isolated reports with valid lease / statement lifecycle, then
								// end transient leases immediately so the next queue event is equivalent.
								if k == 1 {
									y.LeaseStart(now, "holder")
								}
								if k >= 4 {
									y.LimitSent(now)
								}
								reports[k].call(y, now)
								future(t, y, now)
								if k == 0 {
									y.LeaseEnd(now, "holder")
								}
								// Restore dispatch capacity without sampling the head.
								y.SetLimit(now, 8)
							}
							sx, sy := drain(x), drain(y)
							if !reflect.DeepEqual(sx, sy) {
								t.Fatalf("phase=%d j=%d at=%d sheds plain=%v reports=%v", phase, j, now, sx, sy)
							}
							if x.Next() != y.Next() {
								t.Fatalf("phase=%d j=%d Next plain=%d reports=%d", phase, j, x.Next(), y.Next())
							}
						}
						now += 3000 * ms
						due(t, x, now)
						due(t, y, now)
						if !reflect.DeepEqual(drain(x), drain(y)) {
							t.Fatal("idle-gap sheds differ")
						}
						// FIFO/folly intentionally have no head deadlines; drain remaining work.
						for x.Len() > 0 || y.Len() > 0 {
							ix, ox := x.Pop(now)
							iy, oy := y.Pop(now)
							if ix != iy || ox != oy {
								t.Fatalf("drain differs %d/%v %d/%v", ix, ox, iy, oy)
							}
						}
						if !reflect.DeepEqual(drain(x), drain(y)) {
							t.Fatal("pop sheds differ")
						}
					}
					if x.Snapshot().Served == 0 {
						t.Fatal("workload served nothing")
					}
					if (rule == a.RuleTimeout || rule == a.RuleControlLaw) && x.ShedCount() == 0 {
						t.Fatal("workload did not exercise rule shedding")
					}
					for _, q := range []*a.Queues{x, y} {
						for q.Adaptive().Outstanding() > 0 {
							q.LimitIgnore(now, a.NotSignalShutdown)
						}
						q.SetLimit(now, q.Adaptive().Limit()) // End the explicit static-dispatch override.
						q.Close(now)
						if err := q.Check(); err != nil {
							t.Fatal(err)
						}
						if err := q.Quiesce(); err != nil {
							t.Fatal(err)
						}
					}
				})
			}
		}
	}
}
func TestAdv_2_LeaseStartsDoNotSample(t *testing.T)       { sampling(t, []int{0}) }
func TestAdv_2_LeaseEndsDoNotSample(t *testing.T)         { sampling(t, []int{1}) }
func TestAdv_2_SetLimitDoesNotSample(t *testing.T)        { sampling(t, []int{2}) }
func TestAdv_2_SentAndIgnoredDoNotSample(t *testing.T)    { sampling(t, []int{3, 7}) }
func TestAdv_2_CompletionReportsDoNotSample(t *testing.T) { sampling(t, []int{4, 5, 6}) }
func TestAdv_2_MixedReportsDoNotSample(t *testing.T)      { sampling(t, []int{0, 3, 4, 2, 1, 5, 6, 7}) }
