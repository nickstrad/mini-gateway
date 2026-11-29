package adv_test

import (
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/sim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
	"github.com/nickstrad/mini-gateway/test/e2e"
)

// These specs are authored here, not derived from Fleet*Spec or builder tests.
// Three stresses: synchronized small pool, skewed arrivals, and vanishing clients.
func spec(v int) e2e.FleetSpec {
	s := e2e.FleetSpec{Scenario: fmt.Sprintf("adv-c13-%d", v), Budget: e2e.FleetBudget{Connections: 9, RatePerS: 99, Max: 120}, Tenants: 4,
		Rows: []fakepg.Row{{Key: "a", Value: "one"}, {Key: "b", Value: "two"}}, Service: fakepg.Service{Fixed: 7 * time.Millisecond},
		Duration: 600 * time.Millisecond, Settle: time.Second, Flush: 200 * time.Millisecond,
		Edits: map[string]any{"coalesce.mode": "off"}}
	for i := 0; i < 18; i++ {
		c := e2e.FleetClientSpec{Tenant: i % 4, Count: 4, Think: time.Millisecond, SQL: func(c, o int) []string {
			return []string{fmt.Sprintf("SELECT v FROM kv WHERE k = '%s'", []string{"a", "b"}[(c+o)%2])}
		}}
		if v == 1 {
			c.Start = time.Duration(i%7) * time.Millisecond
			c.Pinned = true
			c.Instance = i % 2
		}
		if v == 2 {
			c.Start = time.Duration(i%3) * time.Millisecond
			c.Vanish = i%5 == 0
			c.Jitter = 3 * time.Millisecond
		}
		s.Clients = append(s.Clients, c)
	}
	return s
}
func run(t *testing.T, s e2e.FleetSpec, seed int64) *e2e.FleetResult {
	t.Helper()
	t.Logf("seed=%d", seed)
	r, err := e2e.RunFleet(s, seed, "", fmt.Sprintf("REPLAY: go test -timeout 170s -count=1 -run '^%s$' .", t.Name()))
	if err != nil {
		t.Fatalf("seed=%d simulation/invariant failure: %v", seed, err)
	}
	return r
}
func successes(r *e2e.FleetResult) int {
	n := 0
	for _, c := range r.Clients {
		n += c.Count(e2e.OutcomeServed)
	}
	return n
}
func capAttack(t *testing.T, v int) {
	r := run(t, spec(v), int64(1300+v))
	p, _ := r.Fleet.Peak()
	if p > 9 || p == 0 || successes(r) == 0 {
		t.Fatalf("pooled peak=%d budget=9 successes=%d", p, successes(r))
	}
	if r.Fleet.Fake.Snapshot().ConnsOpen.Peak > 9 {
		t.Fatal("database sessions exceeded divided budget")
	}
}
func dialAttack(t *testing.T, v int) {
	s := spec(v)
	s.Budget.RatePerS = 10 + v
	s.Service.Fixed = 25 * time.Millisecond
	r := run(t, s, int64(1310+v))
	rate := s.Budget.RatePerS / 3
	for _, w := range []time.Duration{time.Nanosecond, 37 * time.Millisecond, 333 * time.Millisecond, time.Second} {
		bound := 3 * (int(w)*rate/int(time.Second) + 1)
		for i, start := range r.Dials {
			n := 0
			for _, end := range r.Dials[i:] {
				if end-start < sim.Time(w) {
					n++
				}
			}
			if n > bound {
				t.Fatalf("window=%s dials=%d bound=%d", w, n, bound)
			}
		}
	}
	if len(r.Dials) < 3 {
		t.Fatalf("only %d dials", len(r.Dials))
	}
}
func hotAttack(t *testing.T, v int) {
	s := spec(0)
	s.Edits["coalesce.mode"] = "auto"
	s.Edits["coalesce.join"] = []string{"relaxed", "strict", "strict"}[v]
	s.Service.Fixed = 70 * time.Millisecond
	for i := range s.Clients {
		s.Clients[i].Tenant = 0
		s.Clients[i].Count = 1
		s.Clients[i].Start = time.Duration(i/3) * time.Millisecond
		s.Clients[i].SQL = func(int, int) []string { return []string{"SELECT v FROM kv WHERE k = 'a'"} }
	}
	if v == 2 {
		s.Arm.Instances = 1
	}
	r := run(t, s, int64(1320+v))
	reads := 0
	for _, x := range r.Fleet.Fake.StatementLog() {
		if x.Kind == fakepg.KindRead {
			reads++
		}
	}
	n := len(r.Fleet.Proxies)
	if reads > n {
		t.Fatalf("one burst within 70ms flight: %d database reads, claim bound N=%d (join=%v)", reads, n, s.Edits["coalesce.join"])
	}
	if reads == 0 {
		t.Fatal("no hot-key read")
	}
}
func queueAttack(t *testing.T, v int) {
	s := spec(v)
	s.Service.Fixed = 35 * time.Millisecond
	if v == 1 {
		s.Edits["queue.rule"] = "control-law"
	}
	r := run(t, s, int64(1330+v))
	for i, x := range r.Engines() {
		if x.QueueWait.Max > int64(100*time.Millisecond) {
			t.Fatalf("instance=%d served queue max=%dns exceeds 100ms", i, x.QueueWait.Max)
		}
	}
	if successes(r) == 0 {
		t.Fatal("no successful replies")
	}
}
func fairAttack(t *testing.T, v int) {
	s := spec(0)
	s.Duration = time.Second
	s.Service.Fixed = 4 * time.Millisecond
	for i := range s.Clients {
		s.Clients[i].Count = 25
		s.Clients[i].Tenant = 0
		if i >= 9 {
			s.Clients[i].Tenant = 1
		}
		s.Clients[i].Think = 0
	}
	if v == 1 {
		s.Edits["fairness.weights"] = []any{map[string]any{"tenant": "alice", "weight": 2}}
	}
	// First compare aggregate isolation under an intentionally skewed placement.
	a := run(t, s, int64(1340+v))
	for i := 0; i < 9; i++ {
		s.Clients[i].Pinned = true
		s.Clients[i].Instance = v % 3
	}
	b := run(t, s, int64(1340+v))
	count := func(r *e2e.FleetResult) int {
		n := 0
		for _, c := range r.Clients[:9] {
			n += c.Count(e2e.OutcomeServed)
		}
		return n
	}
	if count(a) == 0 || count(b) == 0 {
		t.Fatalf("dead fairness workload spread=%d pinned=%d", count(a), count(b))
	}
	// At finite offered load completion counts may tie: the observable loss can be latency.
	var da, db sim.Time
	for i := 0; i < 9; i++ {
		for _, o := range a.Clients[i].Ops {
			da += o.Done - o.Start
		}
		for _, o := range b.Clients[i].Ops {
			db += o.Done - o.Start
		}
	}
	if count(b) > count(a) && db < da {
		t.Fatalf("pinning improved both completions and aggregate latency: %d/%d, %d/%d", count(b), count(a), db, da)
	}
	t.Logf("spread/pinned completions=%d/%d latency totals=%d/%d", count(a), count(b), da, db)
}
func stallAttack(t *testing.T, v int) {
	s := spec(v)
	s.Duration = 2 * time.Second
	s.Limits = true
	s.Edits["queue.interval"] = "500ms"
	s.Service.Stalls = []fakepg.Stall{{From: sim.Time(80 * time.Millisecond), To: sim.Time(300 * time.Millisecond), Extra: 120 * time.Millisecond}}
	for i := range s.Clients {
		s.Clients[i].Count = 80
	}
	r := run(t, s, int64(1350+v))
	if r.LimitSum > r.Ceilings || successes(r) == 0 {
		t.Fatalf("limit sum=%d ceiling=%d success=%d", r.LimitSum, r.Ceilings, successes(r))
	}
	t.Logf("limit lows=%v recovery=%v", r.LimitLow, r.Ceiling)
}
func safetyAttack(t *testing.T, v int) {
	s := spec(v)
	for i := range s.Clients {
		s.Clients[i].Vanish = false
		s.Clients[i].Count = 1
		s.Clients[i].SQL = func(c, o int) []string {
			switch v {
			case 0:
				return []string{"BEGIN", "SELECT v FROM kv WHERE k = 'b'", "COMMIT"}
			case 1:
				return []string{fmt.Sprintf("INSERT INTO kv (k, v) VALUES ('k%d', 'z')", c)}
			default:
				return []string{"SELECT v FROM kv WHERE k = 'a'"}
			}
		}
	}
	s.Edits["coalesce.mode"] = "auto"
	a := run(t, s, int64(1360+v))
	s.Arm.Direct = true
	b := run(t, s, int64(1360+v))
	if successes(a) != len(s.Clients) || successes(b) != len(s.Clients) {
		t.Fatalf("proxy/direct successes=%d/%d want %d", successes(a), successes(b), len(s.Clients))
	}
	for i := range a.Clients {
		if a.Clients[i].Ops[0].Rows != b.Clients[i].Ops[0].Rows {
			t.Fatalf("client %d differs: %+v / %+v", i, a.Clients[i], b.Clients[i])
		}
	}
}
func killAttack(t *testing.T, v int) {
	s := spec(v)
	s.Duration = time.Second
	for i := range s.Clients {
		s.Clients[i].Count = 50
		s.Clients[i].Reconnect = true
		s.Clients[i].Vanish = false
	}
	s.Events = []e2e.FleetEvent{{At: 100 * time.Millisecond, Kind: e2e.EventKill, Instance: v}, {At: 300 * time.Millisecond, Kind: e2e.EventRestart, Instance: v}}
	r := run(t, s, int64(1370+v))
	p, _ := r.Fleet.Peak()
	late := 0
	for _, c := range r.Clients {
		for _, o := range c.Ops {
			if o.Start > sim.Time(350*time.Millisecond) && o.Outcome == e2e.OutcomeServed {
				late++
			}
		}
	}
	if p > 9 || late == 0 {
		t.Fatalf("peak=%d budget=9 post-restart successful ops=%d", p, late)
	}
}
func drainSpec(v int) e2e.FleetSpec {
	s := spec(0)
	s.Service.Fixed = 20 * time.Millisecond
	s.Edits["queue.interval"] = "500ms"
	s.Events = []e2e.FleetEvent{{At: 35 * time.Millisecond, Kind: e2e.EventDrain, Instance: v}}
	for i := range s.Clients {
		s.Clients[i].Count = 1
		if i%3 == v {
			s.Clients[i].SQL = func(int, int) []string { return []string{"BEGIN", "SELECT v FROM kv WHERE k = 'a'", "COMMIT"} }
		}
	}
	return s
}
func acceptedAttack(t *testing.T, v int) {
	s := drainSpec(v)
	if v == 1 {
		s.Edits["coalesce.mode"] = "auto"
		s.Edits["coalesce.join"] = "relaxed"
		for i := range s.Clients {
			s.Clients[i].Tenant = 0
			s.Clients[i].SQL = func(int, int) []string { return []string{"SELECT v FROM kv WHERE k = 'a'"} }
		}
		s.Events[0].At = 10 * time.Millisecond
	}
	if v == 2 {
		s.Edits["limit.floor"] = 1
	}
	r := run(t, s, int64(1380+v))
	x := r.EngineSum()
	if x.DrainRequests == 0 {
		t.Fatal("drain never saw outstanding work")
	}
	if x.DrainCut != 0 {
		t.Fatalf("accepted short work cut=%d", x.DrainCut)
	}
	if successes(r) != len(s.Clients) {
		t.Fatalf("accepted short requests: served=%d want=%d; outcomes=%+v", successes(r), len(s.Clients), r.Clients)
	}
}
func boundAttack(t *testing.T, v int) {
	if v == 1 {
		t.Log("seed=1")
		ops := []sim.Fault{op(e2e.OpConnect, 0, 0), op(e2e.OpBegin, 0, 10*time.Millisecond), op(e2e.OpDrain, 0, 10*time.Millisecond)}
		for i := 0; i < 3; i++ {
			x := op(e2e.OpAdvance, 0, 0)
			x.Arg1 = 39
			ops = append(ops, x)
		}
		r := e2e.RunOps(ops, 0)
		if r.Failed() {
			t.Fatal(r.String())
		}
		if !r.Engine.DrainComplete || r.Engine.DrainTxCut != 1 {
			t.Fatalf("bound elapsed with held transaction: complete=%v cut=%d want true/1", r.Engine.DrainComplete, r.Engine.DrainTxCut)
		}
		return
	}

	s := drainSpec(v)
	if v == 0 {
		s.Clients = nil
	}
	if v == 1 {
		s.Service.Fixed = 150 * time.Millisecond
	}
	if v == 2 {
		s.Events = append(s.Events, e2e.FleetEvent{At: 36 * time.Millisecond, Kind: e2e.EventDrain, Instance: v})
	}
	r := run(t, s, int64(1390+v))
	if len(r.Drained) == 0 {
		t.Fatal("no drain completion")
	}
	bound := r.Files[0].FleetSnapshot()
	_ = bound
	for _, at := range r.Drained {
		if at > sim.Time(35*time.Millisecond+31*time.Second) {
			t.Fatalf("drained at %v exceeds bound", at)
		}
	}
	if v == 0 && r.Drained[0] != sim.Time(35*time.Millisecond) {
		t.Fatalf("empty drain delayed to %v", r.Drained[0])
	}
}
func idleAttack(t *testing.T, v int) {
	s := drainSpec(v)
	r := run(t, s, int64(1400+v))
	for _, x := range r.Engines() {
		if x.Draining && x.DBOpen.Value != 0 {
			t.Fatalf("drained engine keeps %d backends", x.DBOpen.Value)
		}
	}
	if len(r.Drained) == 0 {
		t.Fatal("never drained")
	}
}
func classAttack(t *testing.T, v int) {
	s := drainSpec(v)
	if v == 1 {
		s.Events = append(s.Events, e2e.FleetEvent{At: 40 * time.Millisecond, Kind: e2e.EventKill, Instance: v})
	}
	if v == 2 {
		for i := range s.Clients {
			s.Clients[i].Vanish = i%3 == v
		}
	}
	r := run(t, s, int64(1410+v))
	seen := int64(0)
	for i, x := range r.Engines() {
		seen += x.DrainRequests
		n := x.DrainServed + x.DrainRefused + x.DrainTimedOut + x.DrainCut + x.DrainOther + x.DrainOpen.Value
		if n != x.DrainRequests {
			t.Fatalf("instance=%d outcomes+open=%d requests=%d", i, n, x.DrainRequests)
		}
	}
	if seen == 0 {
		t.Fatal("no requests classified")
	}
}
func rollingAttack(t *testing.T, v int) {
	s := drainSpec(v)
	for i := range s.Clients {
		s.Clients[i].Count = 10
		s.Clients[i].Reconnect = true
	}
	r := run(t, s, int64(1420+v))
	if r.EngineSum().ReqCut != 0 {
		t.Fatalf("graceful roll cut %d accepted requests", r.EngineSum().ReqCut)
	}
	s.Arm.DrainOff = true
	b := run(t, s, int64(1420+v))
	if b.EngineSum().ReqCut+b.EngineSum().TxCut == 0 {
		t.Fatal("abrupt control did not cut work")
	}
}
func replayAttack(t *testing.T, v int) {
	s := spec(v)
	a := run(t, s, int64(1430+v))
	b := run(t, s, int64(1430+v))
	if !reflect.DeepEqual(a.Clients, b.Clients) || !reflect.DeepEqual(a.Engines(), b.Engines()) {
		t.Fatal("same seed changed replies or engine snapshots")
	}
}
func longCampaign(t *testing.T) {
	if os.Getenv("ADV_LONG") != "1" {
		t.Skip("ADV_LONG=1")
	}
	rng := rand.New(rand.NewSource(13999))
	for j := 0; j < 60; j++ {
		s := drainSpec(j % 3)
		s.Events[0].At = time.Duration(1+rng.Intn(150)) * time.Millisecond
		s.Service.JitterMax = 7 * time.Millisecond
		seed := int64(15000 + j)
		r := run(t, s, seed)
		if r.EngineSum().DrainCut != 0 {
			t.Errorf("seed=%d short accepted work cut=%d", seed, r.EngineSum().DrainCut)
		}
	}
}

var _ = strings.Contains
var _ = proxy.DrainSlack

// Preserve the original short-transaction attack with the shipped queue bound.
// Queue shedding is an ordinary exit, but contradicts claim 16's unqualified
// normal-reply wording even though all this work fits within the 31s drain bound.
func defaultQueueAcceptedAttack(t *testing.T, v int) {
	s := drainSpec(v)
	delete(s.Edits, "queue.interval")
	r := run(t, s, int64(1380+v))
	outcomes := map[string]int{}
	for _, c := range r.Clients {
		for _, o := range c.Ops {
			outcomes[o.Outcome]++
		}
	}
	if successes(r) != len(s.Clients) {
		t.Fatalf("short accepted work inside 31s drain bound: served=%d want=%d outcomes=%v; drain cut=%d", successes(r), len(s.Clients), outcomes, r.EngineSum().DrainCut)
	}
}
func TestAdv_16_DefaultQueueFirst(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: claim 16 narrowed: work accepted before the drain gets its normal reply if it ends inside the drain bound and the queue rule does not shed it first; the queue rule stays in force while draining. See agent_work/chunks/c13-fleet-drain/ADVERSARIAL.md.")
	defaultQueueAcceptedAttack(t, 0)
}
func TestAdv_16_DefaultQueueSecond(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: claim 16 narrowed: work accepted before the drain gets its normal reply if it ends inside the drain bound and the queue rule does not shed it first; the queue rule stays in force while draining. See agent_work/chunks/c13-fleet-drain/ADVERSARIAL.md.")
	defaultQueueAcceptedAttack(t, 1)
}
func TestAdv_16_DefaultQueueThird(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: claim 16 narrowed: work accepted before the drain gets its normal reply if it ends inside the drain bound and the queue rule does not shed it first; the queue rule stays in force while draining. See agent_work/chunks/c13-fleet-drain/ADVERSARIAL.md.")
	defaultQueueAcceptedAttack(t, 2)
}
