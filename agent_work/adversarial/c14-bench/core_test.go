package adv_test

import (
	"encoding/json"
	"fmt"
	lg "github.com/nickstrad/mini-gateway/internal/loadgen"
	"github.com/nickstrad/mini-gateway/internal/loadgen/live"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"math"
	"math/rand"
	"testing"
)

const seed int64 = 140031

func replay(t *testing.T) {
	t.Helper()
	t.Logf("seed=%d; REPLAY: go test -count=1 -timeout 170s -run '^%s$' ./agent_work/adversarial/c14-bench", seed, t.Name())
}
func plan() lg.Plan {
	return lg.Plan{Seed: seed, Rate: 37, DurationNs: lg.NsPerSecond, Tenants: 1, Keys: 3, Profile: lg.ProfileFanIn}
}
func tracker(t *testing.T, p lg.Plan, cap int) *lg.Tracker {
	t.Helper()
	x, e := lg.NewTracker(p, lg.TrackerConfig{Conns: p.Tenants, MaxOutstanding: cap})
	if e != nil {
		t.Fatal(e)
	}
	for i := 0; i < p.Tenants; i++ {
		x.ConnUp(i)
	}
	return x
}
func TestAdv_1_SaturatedRingKeepsSchedule(t *testing.T) {
	replay(t)
	p := plan()
	x := tracker(t, p, 1)
	x.Tick(0, nil)
	x.Tick(lg.NsPerSecond, nil)
	s := x.Snapshot()
	if s.Intended != p.Count() || s.CouldNotSend != p.Count()-1 {
		t.Fatalf("saturation changed schedule: intended=%d dropped=%d", s.Intended, s.CouldNotSend)
	}
}
func TestAdv_1_OfflineTenantDoesNotShiftOtherTenant(t *testing.T) {
	replay(t)
	p := plan()
	p.Tenants = 2
	x := tracker(t, p, 64)
	x.ConnDown(0)
	for i := int64(0); i < p.Count(); i++ {
		for _, d := range x.Tick(p.At(i), nil) {
			if d.Op.Index != i || d.Op.Tenant != 1 {
				t.Fatalf("unexpected dispatch %+v", d)
			}
			x.Sent(d.Conn, p.At(i))
			x.Completed(d.Conn, p.At(i)+1000, lg.Result{})
		}
	}
	if x.Snapshot().Intended != p.Count() {
		t.Fatal("offline tenant delayed intentions")
	}
}
func TestAdv_1_LateTickUsesOriginalArrival(t *testing.T) {
	replay(t)
	p := plan()
	x := tracker(t, p, 64)
	ds := x.Tick(lg.NsPerSecond, nil)
	for _, d := range ds {
		x.Sent(d.Conn, lg.NsPerSecond)
		x.Completed(d.Conn, lg.NsPerSecond+1000, lg.Result{})
	}
	s := x.Snapshot()
	if s.Latency.Max != lg.NsPerSecond+1000 || s.LatencyFromSend.Max != 1000 {
		t.Fatalf("arrival timestamps lost: corrected=%d send=%d", s.Latency.Max, s.LatencyFromSend.Max)
	}
}
func TestAdv_2_CloseReopenWraparound(t *testing.T) {
	replay(t)
	p := plan()
	x := tracker(t, p, 2)
	for i := int64(0); i < p.Count(); i++ {
		for _, d := range x.Tick(p.At(i), nil) {
			x.Sent(d.Conn, p.At(i))
			if i%3 == 0 {
				x.ConnDown(d.Conn)
				x.ConnDown(d.Conn)
				x.ConnUp(d.Conn)
			} else {
				x.Completed(d.Conn, p.At(i)+1000, lg.Result{})
			}
		}
	}
	x.ConnDown(0)
	s := x.Snapshot()
	if e := s.Check(); e != nil {
		t.Fatal(e)
	}
	if s.Intended != s.CompletedTotal()+s.CouldNotSend || s.Latency.Count != s.CompletedTotal()-s.Completed[lg.OutcomeLost] {
		t.Fatalf("accounting %+v", s.Completed)
	}
}
func TestAdv_2_StopWithMixedQueuedAndInflight(t *testing.T) {
	replay(t)
	x := tracker(t, plan(), 64)
	x.Tick(lg.NsPerSecond, nil)
	x.Sent(0, lg.NsPerSecond)
	x.Stop()
	x.ConnDown(0)
	x.Finish()
	x.Finish()
	s := x.Snapshot()
	if e := s.Check(); e != nil {
		t.Fatal(e)
	}
	if s.Completed[lg.OutcomeLost] != 1 || s.CouldNotSend != 36 || s.Latency.Count != 0 {
		t.Fatalf("lost=%d non-send=%d samples=%d", s.Completed[lg.OutcomeLost], s.CouldNotSend, s.Latency.Count)
	}
}
func TestAdv_2_SeededErrorAndDisconnectInterleavings(t *testing.T) {
	replay(t)
	r := rand.New(rand.NewSource(seed))
	p := plan()
	p.Rate = 131
	p.Tenants = 3
	x := tracker(t, p, 4)
	for i := int64(0); i < p.Count(); i++ {
		for _, d := range x.Tick(p.At(i), nil) {
			if r.Intn(4) == 0 {
				x.ConnDown(d.Conn)
				x.ConnUp(d.Conn)
			} else {
				x.Sent(d.Conn, p.At(i))
				x.Completed(d.Conn, p.At(i)+12345, lg.Result{Outcome: lg.Outcome(r.Intn(4)), Code: fmt.Sprintf("%05d", i)})
			}
		}
		if e := x.Snapshot().Check(); e != nil {
			t.Fatal(e)
		}
	}
	for c := 0; c < 3; c++ {
		x.ConnDown(c)
	}
	s := x.Snapshot()
	if s.Intended != s.CompletedTotal()+s.CouldNotSend {
		t.Fatal("terminal partition incomplete")
	}
}
func TestAdv_3_ZipfCumulativeOverflow(t *testing.T) {
	replay(t)
	z, e := lg.NewZipfTable(1100, []uint64{1 << 63, 1 << 63})
	if e == nil {
		t.Fatalf("accepted overflowing cumulative weights: total=%d; valid plan subsequently divides by zero", z.Total())
	}
}
func TestAdv_3_ZipfFingerprintCollision(t *testing.T) {
	replay(t)
	a := plan()
	a.Profile = lg.ProfileZipf
	a.Keys = 2
	a.Zipf, _ = lg.NewZipfTable(1100, []uint64{100, 1})
	b := a
	b.Zipf, _ = lg.NewZipfTable(1100, []uint64{100, 99})
	if a.Fingerprint() == b.Fingerprint() && a.Digest(37) != b.Digest(37) {
		t.Fatal("different actual Zipf shapes share a manifest fingerprint")
	}
}
func TestAdv_3_NoiseFractionalSecondPrefix(t *testing.T) {
	replay(t)
	n, e := lg.NewNoisySchedule([]lg.TenantLoad{{Rate: 7}, {Rate: 3}}, "")
	if e != nil {
		t.Fatal(e)
	}
	p := plan()
	p.Profile = lg.ProfileNoisy
	p.Noisy = n
	p.Rate = 10
	p.Tenants = 2
	p.DurationNs = 1500000000
	counts := [2]int{}
	for i := int64(0); i < p.Count(); i++ {
		counts[p.Op(i).Tenant]++
	}
	if counts[0]+counts[1] != 15 || math.Abs(float64(counts[0])-10.5) > .5 || math.Abs(float64(counts[1])-4.5) > .5 {
		t.Fatalf("prefix allocation=%v; want nearest integral 10.5:4.5", counts)
	}
}
func TestAdv_4_ZeroRepliesCannotCalibrate(t *testing.T) {
	replay(t)
	s := lg.Snapshot{Planned: 1, Intended: 1, Sent: 1, InFlight: 1, TargetRate: 1}
	r := lg.EvaluateStep(lg.CalibrationConfig{P99BoundNs: 1000}, s)
	if r.Valid {
		t.Fatal("unanswered step accepted")
	}
}
func TestAdv_4_RetryBudgetStopsBeforeHigherStep(t *testing.T) {
	replay(t)
	c := lg.CalibrationConfig{StartRate: 17, FactorPermille: 1250, MaxRate: 1000, MaxSteps: 20, Retries: 2}
	s := []lg.StepResult{{Rate: 17, Valid: true}, {Rate: 21}, {Rate: 21}, {Rate: 21}}
	if n, ok := c.Next(s); ok {
		t.Fatalf("exhausted retries advanced to %d", n)
	}
	if lg.Capacity(s) != 17 {
		t.Fatalf("capacity=%d", lg.Capacity(s))
	}
}
func TestAdv_4_IDUnknownContentTamper(t *testing.T) {
	replay(t)
	c := live.Calibration{Schema: live.CalibrationSchema, Capacity: 17, Conditions: map[string]string{"path": "bridge"}}
	b, e := c.Encode()
	if e != nil {
		t.Fatal(e)
	}
	var m map[string]json.RawMessage
	json.Unmarshal(b, &m)
	m["undeclared_condition"] = json.RawMessage(`"different server"`)
	bad, _ := json.Marshal(m)
	if _, e = live.DecodeCalibration(bad); e == nil {
		t.Fatal("content changed by adding a condition, yet SHA-256 identity accepted")
	}
}
func histogramAttack(t *testing.T, values []int64) {
	t.Helper()
	replay(t)
	for _, v := range values {
		h := obs.NewDurationHistogram()
		h.Record(v)
		q := lg.SnapshotLatencies(h.Snapshot()).P99
		if q < v || float64(q-v) > float64(v)*.0079 {
			t.Fatalf("true=%d reported=%d exceeds one-sided 0.79%% claim (clamped low=%d high=%d)", v, q, h.ClampedLow(), h.ClampedHigh())
		}
	}
}
func TestAdv_5_SubMicrosecondSamples(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: claim 5 narrowed: the histogram's error bound holds for samples between 1 microsecond and 60 seconds; a run with a sample outside that range is rejected by the validity gate. See agent_work/chunks/c14-bench/ADVERSARIAL.md.")
	histogramAttack(t, []int64{1, 500, 999})
}
func TestAdv_5_OverSixtySecondSamples(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: claim 5 narrowed: the histogram's error bound holds for samples between 1 microsecond and 60 seconds; a run with a sample outside that range is rejected by the validity gate. See agent_work/chunks/c14-bench/ADVERSARIAL.md.")
	histogramAttack(t, []int64{60000000001, 90000000000})
}
func TestAdv_5_OctaveBoundaryQuantiles(t *testing.T) {
	v := []int64{}
	for n := int64(1024); n < obs.DurationHi/2; n *= 2 {
		v = append(v, n-1, n, n+1, n+n/128-1)
	}
	histogramAttack(t, v)
}
