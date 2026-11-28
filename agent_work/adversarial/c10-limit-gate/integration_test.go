package adv_test

import (
	"fmt"
	a "github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
	"github.com/nickstrad/mini-gateway/internal/sim/workload"
	"github.com/nickstrad/mini-gateway/test/e2e"
	"os"
	"reflect"
	"testing"
	"time"
)

// Reuse only exported scenario construction, not builder assertions. Cache completed,
// immutable worlds to keep the default run affordable on the shared host.
var runs = map[string]*e2e.LimitRun{}

func scenario(t *testing.T, arm e2e.LimitArm, s int64) *e2e.LimitRun {
	t.Helper()
	seed(t, s)
	key := fmt.Sprint(arm.Name, "/", s)
	if r := runs[key]; r != nil {
		return r
	}
	spec := e2e.StallSpec(arm)
	if arm.Gate || arm.Name == "gate-off" {
		spec = e2e.GateSpec(arm)
	}
	r, e := e2e.RunLimit(spec, s, "", t.Name())
	if e != nil {
		t.Fatal(e)
	}
	runs[key] = r
	return r
}
func tenant(t *testing.T, s workload.Snapshot, n string) workload.TenantSnapshot {
	t.Helper()
	for _, r := range s.Tenants {
		if r.Name == n {
			return r
		}
	}
	t.Fatalf("missing tenant %s", n)
	return workload.TenantSnapshot{}
}
func quant(h obs.HistogramSnapshot, p int64) int64 {
	target := (h.Count*p + 99) / 100
	var n int64
	for _, b := range h.Buckets {
		n += b.Count
		if n >= target {
			return b.Hi
		}
	}
	return h.Max
}
func TestAdv_6_PostStallCompletionBudget(t *testing.T) {
	r := scenario(t, e2e.LimitArmAdaptive, 6101)
	if r.Trace.FellAt == 0 || r.Trace.RecoveredAt == 0 || r.Trace.RecoverAfter > 200 {
		t.Fatalf("recovery budget failed: %+v", r.Trace)
	}
}
func TestAdv_6_LateFloodGoodput(t *testing.T) {
	r := scenario(t, e2e.LimitArmAdaptive, 6102)
	pre := tenant(t, r.Pre, "tenant0").OK - tenant(t, r.Warm, "tenant0").OK
	post := tenant(t, r.Late, "tenant0").OK - tenant(t, r.Post, "tenant0").OK
	if pre <= 0 || post*5 < pre*4 {
		t.Fatalf("goodput pre=%d late=%d expected >=80%%", pre, post)
	}
}
func TestAdv_6_RecoveryUnderControlLaw(t *testing.T) {
	r := scenario(t, e2e.LimitArmLawAdapt, 6103)
	if r.Trace.RecoveredAt == 0 || r.Trace.RecoverAfter > 200 || r.Adm.Limit.Increases == 0 {
		t.Fatalf("control-law recovery: trace=%+v increases=%d", r.Trace, r.Adm.Limit.Increases)
	}
}
func TestAdv_7_QuietOutcomeVector(t *testing.T) {
	r := scenario(t, e2e.LimitArmAdaptive, 6101)
	b := scenario(t, e2e.LimitArmAlone, 6101)
	x, y := tenant(t, r.Final, "tenant1"), tenant(t, b.Final, "tenant1")
	if x.OK == 0 || x.OK != y.OK || x.Errors != y.Errors || x.Lost != y.Lost || x.Dropped != y.Dropped || x.TimedOut != y.TimedOut {
		t.Fatalf("outcome vector differs: flood=%+v alone=%+v", x, y)
	}
}
func TestAdv_7_TailMarginOnNewSeed(t *testing.T) {
	r := scenario(t, e2e.LimitArmAdaptive, 6102)
	b := scenario(t, e2e.LimitArmAlone, 6102)
	x, y := quant(tenant(t, r.Final, "tenant1").Latency, 99), quant(tenant(t, b.Final, "tenant1").Latency, 99)
	if x > y+int64(15*time.Millisecond) {
		t.Fatalf("p99=%d alone=%d exceeds +15ms", x, y)
	}
}
func TestAdv_7_MedianAndShedAttribution(t *testing.T) {
	r := scenario(t, e2e.LimitArmAdaptive, 6103)
	b := scenario(t, e2e.LimitArmAlone, 6103)
	x, y := quant(tenant(t, r.Final, "tenant1").Latency, 50), quant(tenant(t, b.Final, "tenant1").Latency, 50)
	if x > 4*y {
		t.Fatalf("p50=%d alone=%d exceeds 4x", x, y)
	}
	f, q := tenant(t, r.Final, "tenant0").Code("53M01"), tenant(t, r.Final, "tenant1").Code("53M01")
	if f == 0 || f*100 <= 95*(f+q) {
		t.Fatalf("shed attribution flood=%d quiet=%d", f, q)
	}
}
func TestAdv_9_TimeoutReversalBound(t *testing.T) {
	r := scenario(t, e2e.LimitArmAdaptive, 6103)
	s := r.Adm.Limit
	if s.DecreasesTotal() == 0 || s.Reversals > 2*s.DecreasesTotal()+1 || s.Reversals > 483 {
		t.Fatalf("reversal budget: %+v", s)
	}
}
func TestAdv_9_ControlLawReversalBound(t *testing.T) {
	r := scenario(t, e2e.LimitArmLawAdapt, 6103)
	s := r.Adm.Limit
	if s.DecreasesTotal() == 0 || s.Reversals > 2*s.DecreasesTotal()+1 || s.Reversals > 483 {
		t.Fatalf("reversal budget: %+v", s)
	}
}
func TestAdv_9_QueueExpirationCannotChangeLimit(t *testing.T) {
	seed(t, 903)
	q := queues(t, 13)
	l := limit(t, 1, 13)
	q.SetAdaptive(l)
	for i := int64(0); i < 100; i++ {
		q.Push(i, "x", i+1)
	}
	q.Sweep(10 * a.Second)
	if l.Limit() != 13 || l.Snapshot().Sent != 0 || q.ShedCount() == 0 {
		t.Fatalf("queue-only storm state: %+v sheds=%d", l.Snapshot(), q.ShedCount())
	}
}
func TestAdv_10_StaticMedianFailsProtection(t *testing.T) {
	r := scenario(t, e2e.LimitArmStatic, 6101)
	b := scenario(t, e2e.LimitArmAlone, 6101)
	x, y := quant(tenant(t, r.Final, "tenant1").Latency, 50), quant(tenant(t, b.Final, "tenant1").Latency, 50)
	if x <= 4*y {
		t.Fatalf("static arm unexpectedly protected p50=%d alone=%d", x, y)
	}
}
func TestAdv_10_StaticTailFailsProtection(t *testing.T) {
	r := scenario(t, e2e.LimitArmStatic, 6102)
	b := scenario(t, e2e.LimitArmAlone, 6102)
	x, y := quant(tenant(t, r.Final, "tenant1").Latency, 99), quant(tenant(t, b.Final, "tenant1").Latency, 99)
	if x <= y+int64(15*time.Millisecond) {
		t.Fatalf("static arm protected p99=%d alone=%d", x, y)
	}
}
func TestAdv_10_StaticPairedMedianAcrossSeeds(t *testing.T) {
	r := scenario(t, e2e.LimitArmStatic, 6103)
	b := scenario(t, e2e.LimitArmAdaptive, 6103)
	x, y := quant(tenant(t, r.Final, "tenant1").Latency, 50), quant(tenant(t, b.Final, "tenant1").Latency, 50)
	if x <= y {
		t.Fatalf("static median=%d no worse than adaptive=%d", x, y)
	}
}
func world(t *testing.T, rate a.GateConfig) *proxysim.World {
	t.Helper()
	w, e := proxysim.BuildWorld(proxysim.WorldConfig{Seed: 1801, Scenario: t.Name(), Engine: proxy.Config{Connections: 7, Admission: a.Config{Rule: a.RuleTimeout}, Limit: a.LimitConfig{Adaptive: true}, Rate: rate}})
	if e != nil {
		t.Fatal(e)
	}
	return w
}
func TestAdv_12_ZeroRateWithNonzeroBurst(t *testing.T) {
	seed(t, 1201)
	w := world(t, a.GateConfig{Burst: 999, MaxStates: 1})
	if w.Proxy.Engine.RateGate() != nil {
		t.Fatal("zero-rate config created state")
	}
	if e := w.Proxy.Finish(); e != nil {
		t.Fatal(e)
	}
}
func TestAdv_12_OpenGateHostileTenantNames(t *testing.T) {
	r := seed(t, 1202)
	var g proxy.OpenRate
	for i := 0; i < 10000; i++ {
		if !g.Allow(proxy.Instant(r.Int63()), "") {
			t.Fatalf("open gate refused at %d", i)
		}
	}
}
func TestAdv_12_OffUnderSaturation(t *testing.T) {
	r := scenario(t, e2e.LimitArmGateOff, 1203)
	if r.Adm.Gate.On || r.Adm.Gate.Arrivals != 0 || r.Adm.Gate.States.Peak != 0 || r.Final.Total.Code("53M02") != 0 || r.Final.Total.OK == 0 {
		t.Fatalf("off gate state=%+v outcomes=%+v", r.Adm.Gate, r.Final.Total)
	}
}
func TestAdv_13_GateRefusalsNeverEnterQueue(t *testing.T) {
	r := scenario(t, e2e.LimitArmGateOn, 1301)
	g := r.Adm.Gate
	reads := r.World.Fake.Snapshot().StatementsByKind[fakepg.KindRead]
	if reads <= 0 || reads > g.Allows || r.Engine.Accepted != g.Allows {
		t.Fatalf("pre-forward accounting: database reads=%d gate allows=%d accepted=%d", reads, g.Allows, r.Engine.Accepted)
	}
	if g.RefusedTotal() == 0 || r.Adm.Pushes != g.Allows || g.Arrivals != g.Allows+g.RefusedTotal() {
		t.Fatalf("gate/queue boundary: allows=%d refused=%d pushes=%d", g.Allows, g.RefusedTotal(), r.Adm.Pushes)
	}
}
func TestAdv_13_PerTenantReplyConservation(t *testing.T) {
	r := scenario(t, e2e.LimitArmGateOn, 1301)
	for _, g := range r.Adm.Gate.PerTenant {
		v := tenant(t, r.Final, g.Tenant)
		if g.RefusedTotal() != v.Code("53M02") {
			t.Fatalf("tenant=%s refused=%d replies=%d", g.Tenant, g.RefusedTotal(), v.Code("53M02"))
		}
	}
	if r.Adm.Gate.RefusedTotal() == 0 {
		t.Fatal("no refusals exercised")
	}
}
func TestAdv_13_RefusalDoesNotForceReconnect(t *testing.T) {
	r := scenario(t, e2e.LimitArmGateOn, 1302)
	v := tenant(t, r.Final, "tenant0")
	if v.Code("53M02") == 0 || v.OK == 0 || v.Reconnects != 0 {
		t.Fatalf("connection reuse outcomes: ok=%d refusals=%d reconnects=%d", v.OK, v.Code("53M02"), v.Reconnects)
	}
}
func shutdownCase(t *testing.T, how int) {
	seed(t, int64(1701+how))
	s := e2e.Spec{Name: t.Name(), Tenants: 1, Conns: 3, Duration: 2 * time.Second, Admission: a.Config{Rule: a.RuleTimeout}, Limit: a.LimitConfig{Adaptive: true}, Service: fakepg.Service{Fixed: 30 * time.Millisecond}}
	for i := 0; i < 12; i++ {
		step := e2e.Step{SQL: "SELECT 1"}
		switch how {
		case 0:
			step.Vanish = e2e.VanishAfterSend
		case 1:
			step.Cancel = 5 * time.Millisecond
		case 2:
			step.SQL = "BEGIN"
		}
		s.Clients = append(s.Clients, e2e.Script{Tenant: 0, Steps: []e2e.Step{step}})
	}
	r, e := e2e.RunSim(s, int64(1701+how), e2e.SimOptions{})
	if e != nil {
		t.Fatal(e)
	}
	eng := r.World.Proxy.Engine
	if e := eng.Invariants(); e != nil {
		t.Fatal(e)
	}
	if e := eng.Quiesce(); e != nil {
		t.Fatal(e)
	}
	if eng.AdaptiveLimit().Outstanding() != 0 {
		t.Fatal("statement accounting leaked")
	}
}
func TestAdv_17_ShutdownAfterDisconnectWave(t *testing.T) { shutdownCase(t, 0) }
func TestAdv_17_ShutdownAfterCancelWave(t *testing.T)     { shutdownCase(t, 1) }
func TestAdv_17_ShutdownHeldTransactions(t *testing.T)    { shutdownCase(t, 2) }
func TestAdv_18_UnreportedStatementDetected(t *testing.T) {
	seed(t, 1801)
	w := world(t, a.GateConfig{})
	if e := w.Proxy.Engine.Invariants(); e != nil {
		t.Fatal(e)
	}
	w.Proxy.Engine.AdaptiveLimit().Sent(0)
	if e := w.Proxy.Engine.Invariants(); e == nil {
		t.Fatal("engine accepted phantom outstanding statement")
	}
}
func TestAdv_18_DispatcherDivergenceDetected(t *testing.T) {
	seed(t, 1802)
	w := world(t, a.GateConfig{})
	w.Proxy.Engine.Admission().Core().SetLimit(0, 1)
	if e := w.Proxy.Engine.Invariants(); e == nil {
		t.Fatal("engine accepted dispatcher/adaptive disagreement")
	}
}
func TestAdv_18_UnreportedGateDecisionDetected(t *testing.T) {
	seed(t, 1803)
	w := world(t, a.GateConfig{Rate: 1})
	w.Proxy.Engine.RateGate().Allow(0, "phantom")
	if e := w.Proxy.Engine.Invariants(); e == nil {
		t.Fatal("engine accepted gate allow with no passed-stage count")
	}
}
func TestAdv_19_GateReplaySnapshots(t *testing.T) {
	seed(t, 1901)
	s := e2e.GateSpec(e2e.LimitArmGateOn)
	x, e := e2e.RunLimit(s, 1901, "", "replay")
	if e != nil {
		t.Fatal(e)
	}
	y, e := e2e.RunLimit(s, 1901, "", "replay")
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(x.Adm, y.Adm) || !reflect.DeepEqual(x.Final, y.Final) || x.World.S.Digests() != y.World.S.Digests() {
		t.Fatal("identical seed produced different snapshots/digests")
	}
}
func TestAdv_19_StallReplayDigests(t *testing.T) {
	seed(t, 1902)
	if os.Getenv("ADV_LONG") != "1" {
		t.Skip("ADV_LONG=1: paired full stall replay")
	}
	s := e2e.StallSpec(e2e.LimitArmLawAdapt)
	x, e := e2e.RunLimit(s, 1902, "", "replay")
	if e != nil {
		t.Fatal(e)
	}
	y, e := e2e.RunLimit(s, 1902, "", "replay")
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(x.Adm, y.Adm) || x.World.S.Digests() != y.World.S.Digests() {
		t.Fatal("control-law stall replay diverged")
	}
}
