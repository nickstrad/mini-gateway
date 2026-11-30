package adv_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/catalog"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
	"github.com/nickstrad/mini-gateway/internal/shell/otlphttp"
)

const seed = 151137

func replay(t *testing.T) {
	t.Helper()
	t.Logf("REPLAY: seed=%d go test -count=1 -timeout 150s -run '^%s$' ./agent_work/adversarial/c15-otlp", seed, t.Name())
}
func registry(t *testing.T) *obs.Registry {
	t.Helper()
	r := new(obs.Registry)
	if e := r.Declare("pool", obs.CounterDesc("adv_count", obs.LabelTenant, "count"), obs.GaugeDesc("adv_level", obs.LabelTenant, "level"), obs.HighWaterDesc("adv_peak", obs.LabelTenant, "peak"), obs.HistogramDesc("adv_hist", obs.LabelTenant, obs.UnitNs, "hist")); e != nil {
		t.Fatal(e)
	}
	return r
}
func snap(seq int64) obs.InstanceSnapshot {
	return obs.InstanceSnapshot{Instance: "adv", Seq: seq, Points: []obs.Point{{Component: "pool", Metric: "adv_count", Kind: obs.KindCounter, Value: seq, Labels: obs.Labels{Tenant: "a"}}}}
}
func core(t *testing.T, now *int64, interval time.Duration) *otlp.Core {
	t.Helper()
	replay(t)
	c, e := otlp.New(otlp.Config{Registry: registry(t), Interval: interval, Instance: "adv-151137", StartUnixNano: 1700000000000000000, Clock: func() int64 { return *now }})
	if e != nil {
		t.Fatal(e)
	}
	return c
}
func next(t *testing.T, c *otlp.Core, n int64) otlp.Action {
	t.Helper()
	for i := 0; i < 10; i++ {
		a := c.Next(n)
		if a.Kind != otlp.ActEncode {
			return a
		}
		c.Encoded(a.ID, a.Job.Encode())
	}
	t.Fatal("encoding failed to converge")
	return otlp.Action{}
}
func finish(t *testing.T, c *otlp.Core, a otlp.Action, n int64, r otlp.Result) {
	t.Helper()
	if a.Kind != otlp.ActSend {
		t.Fatalf("want send, got %+v", a)
	}
	if e := c.Done(a.ID, n, r); e != nil {
		t.Fatal(e)
	}
}
func transportCampaign(t *testing.T, mode int) {
	var now int64
	c := core(t, &now, time.Second)
	rounds := 150
	if os.Getenv("ADV_LONG") == "1" {
		rounds = 15000
	}
	rng := rand.New(rand.NewSource(seed))
	var windows []obs.PushStats
	for i := 0; i < rounds; i++ {
		now = int64(i) * int64(time.Second)
		_ = c.Export(snap(int64(i + 1)))
		a := next(t, c, now)
		if a.Kind != otlp.ActSend {
			t.Fatalf("recovery stalled at %d: %+v", i, a)
		}
		if mode == 0 || mode == 1 && i%3 != 0 || mode == 2 && i >= rounds/2 || mode == 3 && rng.Intn(4) != 0 {
			finish(t, c, a, now, otlp.Result{Outcome: otlp.Transport})
		} else {
			finish(t, c, a, now, otlp.Result{Outcome: otlp.Delivered})
		}
		for j := 0; j < 4; j++ {
			now += int64(rng.Intn(90000000) + 1)
			a = next(t, c, now)
			if a.Kind == otlp.ActSend {
				finish(t, c, a, now, otlp.Result{Outcome: otlp.Transport})
			}
		}
		s := c.PushStats()
		if mode == 3 {
			windows = append(windows, s)
			for _, width := range []int{1, 2, 7, 31} {
				if len(windows) > width {
					old := windows[len(windows)-1-width]
					if s.Pushes-old.Pushes > s.Offered-old.Offered+otlp.RetryBurst+int64(width+1) {
						t.Fatalf("sliding window %d exceeded allowance: old=%+v new=%+v", width, old, s)
					}
				}
			}
		}
		if s.Pushes > s.Offered+otlp.RetryBurst+int64(i+1) {
			t.Fatalf("budget exceeded: %+v", s)
		}
	}
	if c.PushStats().Failures[obs.FailTransport] == 0 {
		t.Fatal("no transport failures")
	}
	now += int64(2 * time.Second)
	c.PushNext()
	_ = c.Export(snap(99999))
	a := next(t, c, now)
	finish(t, c, a, now, otlp.Result{Outcome: otlp.Delivered})
	if c.LastDeliveredSeq() != 99999 {
		t.Fatal("no recovery")
	}
}
func TestAdv_A2_SustainedRefusal(t *testing.T)     { transportCampaign(t, 0) }
func TestAdv_A2_IntermittentRecovery(t *testing.T) { transportCampaign(t, 1) }
func TestAdv_A2_RefusalAfterSuccess(t *testing.T)  { transportCampaign(t, 2) }
func timeoutAttack(t *testing.T, mode int) {
	var n int64
	c := core(t, &n, 2*time.Second)
	_ = c.Export(snap(1))
	a := next(t, c, n)
	n = a.Deadline
	if mode == 0 {
		finish(t, c, a, n, otlp.Result{Outcome: otlp.Delivered})
	} else if mode == 1 {
		_ = c.Next(n)
		if c.Done(a.ID, n, otlp.Result{Outcome: otlp.Delivered}) == nil {
			t.Fatal("late completion accepted")
		}
	} else {
		n++
		_ = c.Export(snap(2))
	}
	s := c.PushStats()
	if s.Failures[obs.FailDeadline] != 1 || s.Delivered != 0 || s.InFlight != 0 {
		t.Fatalf("deadline tie lost: %+v", s)
	}
	n = int64(2 * time.Second)
	_ = c.Export(snap(3))
	a = next(t, c, n)
	finish(t, c, a, n, otlp.Result{Outcome: otlp.Delivered})
}
func TestAdv_A3_SuccessExactlyAtDeadline(t *testing.T)   { timeoutAttack(t, 0) }
func TestAdv_A3_StaleCompletionAfterExpiry(t *testing.T) { timeoutAttack(t, 1) }
func TestAdv_A3_PublishExpiresFlight(t *testing.T)       { timeoutAttack(t, 2) }
func statusAttack(t *testing.T, codes []int) {
	for _, code := range codes {
		var n int64
		c := core(t, &n, 10*time.Second)
		_ = c.Export(snap(1))
		a := next(t, c, n)
		finish(t, c, a, n, otlp.Result{Outcome: otlp.Status, Code: code, RetryAfter: time.Hour})
		s := c.PushStats()
		retry := code == 429 || code == 502 || code == 503 || code == 504
		if retry {
			a = next(t, c, n)
			if a.Kind != otlp.ActWait || a.Until > int64(5*time.Second) || s.Rejected != 0 {
				t.Fatalf("code %d retry %+v %+v", code, a, s)
			}
		} else if s.Rejected != 1 || next(t, c, n).Kind != otlp.ActIdle {
			t.Fatalf("code %d retried %+v", code, s)
		}
	}
}
func TestAdv_A4_RedirectAndInformational(t *testing.T) { statusAttack(t, []int{101, 301, 307, 308}) }
func TestAdv_A4_UnavailableVersusOtherServerErrors(t *testing.T) {
	statusAttack(t, []int{500, 501, 502, 503, 504, 505, 599})
}
func TestAdv_A4_RetryAfterOverflow(t *testing.T) {
	replay(t)
	for _, s := range []string{"9223372036854775807", "3601", "-9223372036854775808", "99999999999999999999"} {
		d := otlphttp.RetryAfter(s)
		if d < 0 || d > time.Hour {
			t.Fatalf("Retry-After %q became %v", s, d)
		}
	}
	statusAttack(t, []int{429, 408, 409, 418})
}
func TestAdv_A5_NullIsNotAnObject(t *testing.T) {
	replay(t)
	_, bad := otlphttp.ParseAnswer([]byte("null"), true)
	if !bad {
		t.Fatal("200 body null accepted without garbage count; expected JSON object")
	}
}
func TestAdv_A5_RejectedCountInt64Boundary(t *testing.T) {
	replay(t)
	n, bad := otlphttp.ParseAnswer([]byte(`{"partialSuccess":{"rejectedDataPoints":"9223372036854775807"}}`), true)
	if bad || n != math.MaxInt64 {
		t.Fatalf("max count %d garbage %v", n, bad)
	}
	for _, s := range []string{`{"partialSuccess":{"rejectedDataPoints":"9223372036854775808"}}`, `{"partialSuccess":{"rejectedDataPoints":-1}}`, `{"partialSuccess":[]}`} {
		_, bad = otlphttp.ParseAnswer([]byte(s), true)
		if !bad {
			t.Fatalf("accepted %s", s)
		}
	}
}
func TestAdv_A5_TruncatedValidPrefix(t *testing.T) {
	replay(t)
	for _, b := range []string{"{}", `{"partialSuccess":{"rejectedDataPoints":"3"}}`} {
		n, bad := otlphttp.ParseAnswer([]byte(b), false)
		if !bad || n != 0 {
			t.Fatalf("truncated body trusted: %d %v", n, bad)
		}
	}
}
func TestAdv_A7_StaleSequenceAfterDelivery(t *testing.T) {
	var n int64
	c := core(t, &n, time.Second)
	_ = c.Export(snap(20))
	finish(t, c, next(t, c, n), n, otlp.Result{Outcome: otlp.Delivered})
	n += int64(time.Second)
	_ = c.Export(snap(19))
	a := next(t, c, n)
	if a.Kind == otlp.ActSend {
		t.Fatalf("sent seq %d after delivered 20", a.Seq)
	}
}
func TestAdv_A7_FloodWhileFlightExpires(t *testing.T) {
	var n int64
	c := core(t, &n, time.Hour)
	_ = c.Export(snap(1))
	a := next(t, c, n)
	for i := 2; i <= 101; i++ {
		c.PushNext()
		err := c.Export(snap(int64(i)))
		s := c.PushStats()
		if s.QueueDepth > 4 {
			t.Fatalf("depth %+v", s)
		}
		if i > 5 && err == nil {
			t.Fatalf("overflow %d returned nil", i)
		}
	}
	finish(t, c, a, n, otlp.Result{Outcome: otlp.Transport})
	a = next(t, c, n)
	if a.Seq != 98 {
		t.Fatalf("oldest survivors: want 98 got %d", a.Seq)
	}
}
func TestAdv_A7_InFlightPlusOneEncodedByteCap(t *testing.T) {
	var n int64
	c := core(t, &n, time.Hour)
	_ = c.Export(snap(1))
	a := c.Next(n)
	c.Encoded(a.ID, make([]byte, otlp.MaxQueueBytes))
	a = c.Next(n)
	if a.Kind != otlp.ActSend {
		t.Fatal(a.Kind)
	}
	c.PushNext()
	_ = c.Export(snap(2)) // Direct API attack: Encoded accepts an ID not yet requested by Next.

	c.Encoded(a.ID+1, []byte{1})
	if s := c.PushStats(); s.QueueBytes > otlp.MaxQueueBytes {
		t.Fatalf("in-flight plus pending bytes=%d > cap=%d", s.QueueBytes, otlp.MaxQueueBytes)
	}
}
func TestAdv_A8_BackoffExtremeAttempt(t *testing.T) {
	replay(t)
	last := int64(0)
	for _, a := range []int{0, 1, 2, 3, 100, math.MaxInt} {
		b := otlp.Backoff(int64(5*time.Second), a)
		if b < last || b > int64(5*time.Second) {
			t.Fatalf("attempt %d backoff %d previous %d", a, b, last)
		}
		last = b
	}
}
func retrySequence(t *testing.T, id string) []int64 {
	var n int64
	c, e := otlp.New(otlp.Config{Registry: registry(t), Interval: 10 * time.Second, Instance: id, Clock: func() int64 { return n }})
	if e != nil {
		t.Fatal(e)
	}
	_ = c.Export(snap(1))
	var out []int64
	for i := 0; i < 8; i++ {
		a := next(t, c, n)
		if a.Kind == otlp.ActWait {
			n = a.Until
			a = next(t, c, n)
		}
		finish(t, c, a, n, otlp.Result{Outcome: otlp.Transport})
		a = next(t, c, n)
		out = append(out, a.Until-n)
		n = a.Until
	}
	return out
}
func TestAdv_A8_SeedReplayAndSeparation(t *testing.T) {
	replay(t)
	a := retrySequence(t, "\x00adv")
	b := retrySequence(t, "\x00adv")
	c := retrySequence(t, "adv\x00")
	if !reflect.DeepEqual(a, b) || reflect.DeepEqual(a, c) {
		t.Fatalf("jitter replay/separation %v %v %v", a, b, c)
	}
}
func TestAdv_A8_SlidingWindowBudget(t *testing.T) { transportCampaign(t, 3) }
func encode(t *testing.T, r *obs.Registry, s obs.InstanceSnapshot, cfg promtext.Config) []byte {
	t.Helper()
	f := promtext.NewFolder(r, cfg)
	f.Update(s)
	return (otlp.Job{Instance: s.Instance, Start: 1700000000000000000, Time: 1700000000000000001, Snap: s, Fold: f.Frozen()}).Encode()
}
func decode(t *testing.T, r *obs.Registry, b []byte) otlphttp.Decoded {
	t.Helper()
	d, e := otlphttp.Decode(r, b)
	if e != nil {
		t.Fatal(e)
	}
	return d
}
func TestAdv_B1_AllControlBytes(t *testing.T) {
	replay(t)
	s := snap(1)
	s.Instance = string([]byte{0, 1, 8, 9, 10, 12, 13, 31, 34, 92, 127, 0xff, 0xfe})
	b := encode(t, registry(t), s, promtext.Config{})
	if !json.Valid(b) {
		t.Fatalf("invalid JSON %q", b)
	}
	d := decode(t, registry(t), b)
	if d.Snapshot.Instance != strings.ToValidUTF8(s.Instance, "�") {
		t.Fatalf("resource changed %q", d.Snapshot.Instance)
	}
}
func TestAdv_B1_IntegerWireTypes(t *testing.T) {
	replay(t)
	b := encode(t, registry(t), snap(math.MaxInt64), promtext.Config{})
	if !bytes.Contains(b, []byte(`"asInt":"9223372036854775807"`)) || !bytes.Contains(b, []byte(`"aggregationTemporality":2`)) || !bytes.Contains(b, []byte(`"isMonotonic":true`)) {
		t.Fatalf("wrong int64 or enum representation: %s", b)
	}
}
func TestAdv_B1_EmptySnapshotValidEnvelope(t *testing.T) {
	replay(t)
	b := encode(t, registry(t), obs.InstanceSnapshot{Instance: "empty"}, promtext.Config{})
	d := decode(t, registry(t), b)
	if d.Service != "mini-gateway" || d.Snapshot.Instance != "empty" || len(d.Families) != 0 {
		t.Fatalf("empty envelope %+v", d)
	}
}
func TestAdv_B2_NegativeGaugeExtrema(t *testing.T) {
	replay(t)
	r := registry(t)
	s := snap(1)
	s.Points = []obs.Point{{Component: "pool", Metric: "adv_level", Kind: obs.KindGauge, Value: math.MinInt64}}
	d := decode(t, r, encode(t, r, s, promtext.Config{}))
	if len(d.Snapshot.Points) != 1 || d.Snapshot.Points[0].Value != math.MinInt64 {
		t.Fatalf("lost signed gauge %+v", d)
	}
}
func TestAdv_B2_OverflowFold(t *testing.T) {
	replay(t)
	r := registry(t)
	s := snap(math.MaxInt64)
	s.Points[0].Labels.Tenant = "other"
	p := s.Points[0]
	p.Labels.Tenant = strings.Repeat("z", 65)
	p.Value = 1
	s.Points = append(s.Points, p)
	d := decode(t, r, encode(t, r, s, promtext.Config{}))
	if d.Snapshot.Points[0].Value < 0 {
		t.Fatalf("nonnegative counter fold wrapped to %d", d.Snapshot.Points[0].Value)
	}
}
func TestAdv_B2_SnapshotMutationAfterOffer(t *testing.T) {
	var n int64
	c := core(t, &n, time.Second)
	s := snap(9)
	_ = c.Export(s)
	s.Points[0].Value = 777
	a := c.Next(n)
	d := decode(t, registry(t), a.Job.Encode())
	if d.Snapshot.Points[0].Value != 9 {
		t.Fatalf("retained snapshot reference %+v", d.Snapshot.Points)
	}
}
func histogramAttack(t *testing.T, mode int) {
	replay(t)
	r := registry(t)
	f := promtext.NewFolder(r, promtext.Config{})
	bounds := f.Bounds(obs.UnitNs)
	s := snap(1)
	s.Points = nil
	h := obs.HistPoint{Component: "pool", Metric: "adv_hist", Unit: obs.UnitNs}
	switch mode {
	case 0:
		for _, b := range bounds {
			for _, d := range []int64{-1, 0, 1} {
				h.Buckets = append(h.Buckets, obs.Bucket{Lo: b + d - 1, Hi: b + d, Count: 1})
			}
		}
	case 1:
		h.Buckets = []obs.Bucket{{Lo: 0, Hi: 1, Count: math.MaxInt64}}
	case 2:
		h.Buckets = []obs.Bucket{{Lo: bounds[len(bounds)-1], Hi: math.MaxInt64, Count: 17}}
	}
	s.Hists = []obs.HistPoint{h}
	d := decode(t, r, encode(t, r, s, promtext.Config{}))
	if len(d.Hists) != 1 {
		t.Fatal("hist missing")
	}
	got := d.Hists[0]
	if !reflect.DeepEqual(got.Bounds, bounds) || got.Count != h.Count() {
		t.Fatalf("count/bounds %+v", got)
	}
	for i, b := range bounds {
		var want int64
		for _, v := range h.Buckets {
			if v.Hi <= b {
				want += v.Count
			}
		}
		if got.Cum[i] != want {
			t.Fatalf("bound %d cumulative %d want %d", b, got.Cum[i], want)
		}
	}
}
func TestAdv_B3_AdjacentBucketEdges(t *testing.T)    { histogramAttack(t, 0) }
func TestAdv_B3_MaxInt64Count(t *testing.T)          { histogramAttack(t, 1) }
func TestAdv_B3_EntirelyInfiniteBucket(t *testing.T) { histogramAttack(t, 2) }
func foldingAttack(t *testing.T, mode int) {
	var n int64
	replay(t)
	r := registry(t)
	cfg := promtext.Config{TenantMax: 2, EvictAfter: 2}
	c, e := otlp.New(otlp.Config{Registry: r, Prom: cfg, Interval: time.Hour, Clock: func() int64 { return n }})
	if e != nil {
		t.Fatal(e)
	}
	f := promtext.NewFolder(r, cfg)
	for i := 0; i < 70; i++ {
		s := snap(int64(i + 1))
		switch mode {
		case 0:
			s.Points[0].Labels.Tenant = fmt.Sprintf("t%d", i%5)
		case 1:
			s.Points[0].Labels.Tenant = string([]byte{255, byte(i)})
		case 2:
			if i%3 == 0 {
				s.Points = nil
			} else {
				s.Points[0].Labels.Tenant = "returning"
			}
		}
		f.Update(s)
		_ = c.Export(s)
		if !reflect.DeepEqual(f.Labelled(), c.Labelled()) {
			t.Fatalf("publish %d slots %v want %v", i, c.Labelled(), f.Labelled())
		}
		n++
	}
}
func TestAdv_C1_ContinuousSlotChurnWithoutPush(t *testing.T)   { foldingAttack(t, 0) }
func TestAdv_C1_InvalidNamesNeverOccupySlots(t *testing.T)     { foldingAttack(t, 1) }
func TestAdv_C1_EmptyPublishesAndReturningTenant(t *testing.T) { foldingAttack(t, 2) }
func catalogSnapshot(t *testing.T, mode int) (*obs.Registry, obs.InstanceSnapshot) {
	t.Helper()
	r, e := catalog.Registry()
	if e != nil {
		t.Fatal(e)
	}
	s := obs.InstanceSnapshot{Instance: "adv", Seq: 1}
	for _, d := range r.All() {
		l := obs.Labels{}
		if d.Labels.Has(obs.LabelTenant) {
			l.Tenant = []string{"tenant", "other", strings.Repeat("q", 65)}[mode]
		}
		if d.Labels.Has(obs.LabelReason) {
			l.Reason = "x\n\""
		}
		if d.Labels.Has(obs.LabelOutcome) {
			l.Outcome = "out"
		}
		if d.Labels.Has(obs.LabelMode) {
			l.Mode = "mode"
		}
		if d.Kind == obs.KindHistogram {
			s.Hists = append(s.Hists, obs.HistPoint{Component: d.Component, Metric: d.Name, Labels: l, Unit: d.Unit, Buckets: []obs.Bucket{{Lo: 0, Hi: 1, Count: 7}}})
		} else {
			s.Points = append(s.Points, obs.Point{Component: d.Component, Metric: d.Name, Kind: d.Kind, Labels: l, Value: 7})
		}
	}
	s.Sort()
	return r, s
}
func catalogAttack(t *testing.T, mode int) {
	replay(t)
	r, s := catalogSnapshot(t, mode)
	b := encode(t, r, s, promtext.Config{})
	d := decode(t, r, b)
	if len(d.Families) != r.Len() {
		t.Fatalf("families %d declarations %d", len(d.Families), r.Len())
	}
	p := promtext.New(r, nil, promtext.Config{})
	if e := p.Export(s); e != nil {
		t.Fatal(e)
	}
	fs, e := promtext.Parse(p.Last())
	if e != nil {
		t.Fatal(e)
	}
	decodedProm, err := promtext.Decode(r, p.Last())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decodedProm.Points, d.Snapshot.Points) || !reflect.DeepEqual(decodedProm.Hists, d.Snapshot.Hists) {
		t.Fatal("OTLP/promtext values, labels or histogram series differ")
	}
	names := map[string]bool{}
	for _, f := range fs {
		names[f.Name] = true
	}
	for _, name := range d.Families {
		if !names[name] {
			t.Fatalf("OTLP-only family %s", name)
		}
	}
	for _, p := range d.Snapshot.Points {
		if p.Value != 7 {
			t.Fatalf("wrong scalar %+v", p)
		}
	}
}
func TestAdv_C2_EveryDeclarationEscapedLabels(t *testing.T) { catalogAttack(t, 0) }
func TestAdv_C2_EveryDeclarationOther(t *testing.T)         { catalogAttack(t, 1) }
func TestAdv_C2_EveryDeclarationUnlabelable(t *testing.T)   { catalogAttack(t, 2) }
