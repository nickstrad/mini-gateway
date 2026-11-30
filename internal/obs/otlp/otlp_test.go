package otlp_test

import (
	"errors"
	"flag"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/obstest"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
	"github.com/nickstrad/mini-gateway/internal/shell/otlphttp"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

const (
	fixedStart = int64(1_700_000_000_000_000_000)
	fixedNow   = int64(3_000_000_000)
	interval   = 10 * time.Second
)

type clock struct{ now int64 }

func (c *clock) read() int64 { return c.now }

func newCore(t testing.TB, reg *obs.Registry, cfg promtext.Config, ck *clock, instance string) *otlp.Core {
	t.Helper()
	c, err := otlp.New(otlp.Config{Registry: reg, Prom: cfg, Interval: interval, Instance: instance, StartUnixNano: fixedStart, Clock: ck.read})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func encodeQueued(c *otlp.Core, now int64) []byte {
	b, _ := encodeThen(c, now)
	return b
}

func encodeThen(c *otlp.Core, now int64) ([]byte, otlp.Action) {
	var last []byte
	for {
		a := c.Next(now)
		if a.Kind != otlp.ActEncode {
			return last, a
		}
		last = a.Job.Encode()
		c.Encoded(a.ID, last)
	}
}

func tenantPolicy(max int) func(obs.InstanceSnapshot) error {
	return func(s obs.InstanceSnapshot) error {
		ts := s.Tenants()
		if len(ts) > max+1 {
			return fmt.Errorf("%d tenant label values, bound %d", len(ts), max+1)
		}
		for _, tn := range ts {
			if tn != promtext.OtherTenant && !promtext.Labelable(tn) {
				return fmt.Errorf("tenant %q should have been folded", tn)
			}
		}
		return nil
	}
}

func subject(cfg promtext.Config) obstest.Subject {
	return obstest.Subject{
		Name:     otlp.AdapterName,
		Fidelity: obstest.Folded,
		New: func(t testing.TB, reg *obs.Registry) obstest.Instance {
			ck := &clock{now: fixedNow}
			c := newCore(t, reg, cfg, ck, "inst-1")
			var out []byte
			output := func(testing.TB) []byte {
				if out == nil {
					out = encodeQueued(c, ck.now)
				}
				return out
			}
			return obstest.Instance{
				Adapter: c,
				Output:  output,
				Decoded: func(t testing.TB) obs.InstanceSnapshot {
					d, err := otlphttp.Decode(reg, output(t))
					if err != nil {
						t.Fatal(err)
					}
					return d.Snapshot
				},
			}
		},
		NewFailing: func(t testing.TB, reg *obs.Registry) obs.Adapter {
			c := newCore(t, reg, cfg, &clock{}, "inst-1")
			c.Close(0)
			return c
		},
		LabelPolicy: tenantPolicy(max(cfg.TenantMax, 0)),
	}
}

// TestConformance proves that Core satisfies the shared folded-adapter
// conformance suite under default, bounded, and explicit tenant configurations.
func TestConformance(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		sub := subject(promtext.Config{})
		sub.LabelPolicy = tenantPolicy(promtext.DefaultTenantMax)
		obstest.Conformance(t, sub)
	})
	t.Run("max=3", func(t *testing.T) { obstest.Conformance(t, subject(promtext.Config{TenantMax: 3})) })
	t.Run("configured", func(t *testing.T) {
		obstest.Conformance(t, subject(promtext.Config{TenantMax: 4, Tenants: []string{"beta", "other", "new\nline", "zzz"}}))
	})
}

// TestGolden proves that encoded OTLP JSON matches the golden fixture and
// round-trips resource attributes, temporality, and offer-time timestamps.
func TestGolden(t *testing.T) {
	s, reg := obstest.FixtureSnapshot(t)
	ck := &clock{now: fixedNow}
	c := newCore(t, reg, promtext.Config{TenantMax: 4}, ck, "inst-1")
	if err := c.Export(s); err != nil {
		t.Fatal(err)
	}
	got := encodeQueued(c, ck.now)
	d, err := otlphttp.Decode(reg, got)
	if err != nil {
		t.Fatal(err)
	}
	if d.Service != otlp.ServiceName || d.Snapshot.Instance != "inst-1" || !d.Monotonic || !d.Cumulative {
		t.Fatalf("resource or temporality wrong: %+v", d)
	}
	for _, v := range d.Start {
		if v != fixedStart {
			t.Fatalf("startTimeUnixNano %d, want %d", v, fixedStart)
		}
	}
	for _, v := range d.Times {
		if v != fixedStart+fixedNow {
			t.Fatalf("timeUnixNano %d, want %d", v, fixedStart+fixedNow)
		}
	}
	obstest.Golden(t, *update, "fixture.otlp.json", got)
}

// TestTheGoldenFamiliesAreThePromtextFamilies proves that OTLP emits the exact
// same metric family names and order as promtext for the fixture snapshot.
func TestTheGoldenFamiliesAreThePromtextFamilies(t *testing.T) {
	s, reg := obstest.FixtureSnapshot(t)
	p := promtext.New(reg, nil, promtext.Config{TenantMax: 4})
	if err := p.Export(s); err != nil {
		t.Fatal(err)
	}
	fams, err := promtext.Parse(p.Last())
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, f := range fams {
		want = append(want, f.Name)
	}
	ck := &clock{now: fixedNow}
	c := newCore(t, reg, promtext.Config{TenantMax: 4}, ck, "inst-1")
	if err := c.Export(s); err != nil {
		t.Fatal(err)
	}
	d, err := otlphttp.Decode(reg, encodeQueued(c, ck.now))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.Families, want) {
		t.Fatalf("families\n got %v\nwant %v", d.Families, want)
	}
}

func randomBuckets(r *rand.Rand) []obs.Bucket {
	h := obs.NewDurationHistogram()
	for i := 0; i < 1+r.IntN(200); i++ {
		h.RecordN(obs.DurationLo+r.Int64N(obs.DurationHi), 1+r.Int64N(5))
	}
	h.Record(obs.DurationHi + 5)
	return h.Snapshot().Buckets
}

// TestBucketCountsAgreeWithRebucket proves that per-bucket counts produced by
// BucketCounts are non-negative, sum to total, and reconstruct promtext's
// cumulative counts across randomized histograms.
func TestBucketCountsAgreeWithRebucket(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 500; i++ {
		buckets := randomBuckets(r)
		for _, bounds := range [][]int64{promtext.DefaultExportBuckets, promtext.SizeBuckets} {
			cum, total := promtext.Rebucket(bounds, buckets)
			per := otlp.BucketCounts(cum, total)
			if len(per) != len(bounds)+1 {
				t.Fatalf("%d bucket counts for %d bounds", len(per), len(bounds))
			}
			sum := int64(0)
			for k, n := range per {
				if n < 0 {
					t.Fatalf("negative bucket count %d", n)
				}
				sum += n
				if k < len(cum) && sum != cum[k] {
					t.Fatalf("cumulative %d at bound %d, Rebucket says %d", sum, bounds[k], cum[k])
				}
			}
			if sum != total {
				t.Fatalf("bucket counts sum to %d, total %d", sum, total)
			}
		}
	}
}

// TestTheBucketShiftPlantBreaksTheArithmetic proves that rotating bucket counts
// breaks cumulative equivalence against promtext.Rebucket.
func TestTheBucketShiftPlantBreaksTheArithmetic(t *testing.T) {
	defer otlp.SetPlant("bucket-shift")()
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 50; i++ {
		buckets := randomBuckets(r)
		cum, total := promtext.Rebucket(promtext.DefaultExportBuckets, buckets)
		per := otlp.BucketCounts(cum, total)
		sum := int64(0)
		for k := range cum {
			sum += per[k]
			if sum != cum[k] {
				return
			}
		}
	}
	t.Fatal("the shifted bucket counts still matched Rebucket")
}

type world struct {
	t      testing.TB
	ck     *clock
	c      *otlp.Core
	reg    *obs.Registry
	snap   obs.InstanceSnapshot
	seq    int64
	sent   []int64
	errs   int
	prev   obs.PushStats
	sends  []int64
	answer func(n int, now int64) otlp.Result
}

func newWorld(t testing.TB, instance string) *world {
	s, reg := obstest.FixtureSnapshot(t)
	w := &world{t: t, ck: &clock{}, reg: reg, snap: s}
	w.c = newCore(t, reg, promtext.Config{}, w.ck, instance)
	w.answer = func(int, int64) otlp.Result { return otlp.Result{Outcome: otlp.Delivered} }
	return w
}

func (w *world) publish() error {
	s := w.snap.Clone()
	s.Seq = w.seq
	w.seq++
	err := w.c.Export(s)
	if err != nil {
		w.errs++
	}
	w.check()
	return err
}

func (w *world) check() {
	w.t.Helper()
	st := w.c.PushStats()
	dropped := int64(0)
	for _, d := range st.Dropped {
		dropped += d
	}
	if st.Offered != st.Delivered+dropped+st.Rejected+st.QueueDepth+st.InFlight {
		w.t.Fatalf("conservation: offered %d != delivered %d + dropped %d + rejected %d + queued %d + in flight %d",
			st.Offered, st.Delivered, dropped, st.Rejected, st.QueueDepth, st.InFlight)
	}
	if st.QueueDepth > otlp.QueueCap && !plantedUnbounded {
		w.t.Fatalf("queue depth %d above the cap %d", st.QueueDepth, otlp.QueueCap)
	}
	if st.Pushes < st.Retries || st.InFlight > 1 {
		w.t.Fatalf("pushes %d, retries %d, in flight %d", st.Pushes, st.Retries, st.InFlight)
	}
	if decreased(w.prev, st) {
		w.t.Fatalf("a counter decreased: %+v then %+v", w.prev, st)
	}
	w.prev = st
}

var plantedUnbounded bool

func decreased(a, b obs.PushStats) bool {
	if b.Offered < a.Offered || b.Pushes < a.Pushes || b.Retries < a.Retries || b.Delivered < a.Delivered || b.Rejected < a.Rejected ||
		b.PointsRejected < a.PointsRejected || b.Garbage < a.Garbage {
		return true
	}
	for i := range a.Dropped {
		if b.Dropped[i] < a.Dropped[i] {
			return true
		}
	}
	for i := range a.Failures {
		if b.Failures[i] < a.Failures[i] {
			return true
		}
	}
	return false
}

func (w *world) pump(latency int64) {
	for {
		a := w.c.Next(w.ck.now)
		switch a.Kind {
		case otlp.ActEncode:
			w.c.Encoded(a.ID, a.Job.Encode())
		case otlp.ActSend:
			w.sent = append(w.sent, a.Seq)
			w.sends = append(w.sends, w.ck.now)
			r := w.answer(len(w.sent), w.ck.now)
			w.ck.now += latency
			_ = w.c.Done(a.ID, w.ck.now, r)
			w.check()
		default:
			return
		}
	}
}

func (w *world) runUntil(end, step, latency int64) {
	for w.ck.now < end {
		if w.ck.now%int64(time.Second) == 0 {
			_ = w.publish()
		}
		w.pump(latency)
		w.ck.now += step
	}
}

// TestPushesAreDueOncePerInterval proves that Export schedules pushes on the
// configured interval anchored at the first publish and reports the interval gauge.
func TestPushesAreDueOncePerInterval(t *testing.T) {
	w := newWorld(t, "gw-1")
	w.runUntil(int64(65*time.Second), int64(time.Second), 0)
	st := w.c.PushStats()
	if st.Offered != 7 || st.Delivered != 7 || st.Pushes != 7 {
		t.Fatalf("offered %d delivered %d pushes %d over 65 s at a 10 s interval, want 7 each", st.Offered, st.Delivered, st.Pushes)
	}
	for i, at := range w.sends {
		if at != int64(i)*int64(interval) {
			t.Fatalf("push %d at %d, want %d", i, at, int64(i)*int64(interval))
		}
	}
	if st.IntervalNs != int64(interval) {
		t.Fatalf("interval gauge %d", st.IntervalNs)
	}
}

// TestOnePushInFlightAndTheTimeoutEndsIt proves that at most one push is in
// flight, deadlines expire the flight as FailDeadline, and late Done calls fail.
func TestOnePushInFlightAndTheTimeoutEndsIt(t *testing.T) {
	w := newWorld(t, "gw-1")
	_ = w.publish()
	_, a := encodeThen(w.c, 0)
	if a.Kind != otlp.ActSend || a.Deadline != int64(otlp.PushTimeout(interval)) {
		t.Fatalf("first action %+v, want a send with deadline %d", a, otlp.PushTimeout(interval))
	}
	if b := w.c.Next(1); b.Kind != otlp.ActWait || b.Until != a.Deadline {
		t.Fatalf("second action while in flight: %+v", b)
	}
	if st := w.c.PushStats(); st.InFlight != 1 {
		t.Fatalf("in flight %d", st.InFlight)
	}
	w.c.Next(a.Deadline)
	st := w.c.PushStats()
	if st.InFlight != 0 || st.Failures[obs.FailDeadline] != 1 {
		t.Fatalf("at the deadline: in flight %d, timeouts %d", st.InFlight, st.Failures[obs.FailDeadline])
	}
	if err := w.c.Done(a.ID, a.Deadline+1, otlp.Result{Outcome: otlp.Delivered}); err == nil {
		t.Fatal("a late answer for a timed-out push was accepted")
	}
	w.check()
}

// TestAnAnswerAtTheDeadlineIsATimeout proves that a response arriving at or
// after the push deadline is classified as a deadline timeout, not a delivery.
func TestAnAnswerAtTheDeadlineIsATimeout(t *testing.T) {
	w := newWorld(t, "gw-1")
	_ = w.publish()
	_, a := encodeThen(w.c, 0)
	if err := w.c.Done(a.ID, a.Deadline, otlp.Result{Outcome: otlp.Delivered}); err != nil {
		t.Fatal(err)
	}
	st := w.c.PushStats()
	if st.Delivered != 0 || st.Failures[obs.FailDeadline] != 1 {
		t.Fatalf("an answer at the deadline: delivered %d timeouts %d", st.Delivered, st.Failures[obs.FailDeadline])
	}
}

// TestAPushWhoseDeadlineIsTheNextDueTimeEndsBeforeTheNextPush proves that a
// push times out before the next due publish arrives, letting the new snapshot
// supersede the failed one without growing the queue.
func TestAPushWhoseDeadlineIsTheNextDueTimeEndsBeforeTheNextPush(t *testing.T) {
	s, reg := obstest.FixtureSnapshot(t)
	ck := &clock{}
	c, err := otlp.New(otlp.Config{Registry: reg, Interval: 2 * time.Second, Instance: "gw-1", Clock: ck.read})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Export(s); err != nil {
		t.Fatal(err)
	}
	_, first := encodeThen(c, 0)
	if first.Deadline != int64(time.Second) {
		t.Fatalf("deadline %d", first.Deadline)
	}
	ck.now = first.Deadline
	if err := c.Export(s); err != nil {
		t.Fatal(err)
	}
	ck.now = int64(2 * time.Second)
	s.Seq = 1
	if err := c.Export(s); err != nil {
		t.Fatal(err)
	}
	st := c.PushStats()
	if st.InFlight != 0 || st.Failures[obs.FailDeadline] != 1 || st.Dropped[obs.DropSuperseded] != 1 || st.QueueDepth != 1 {
		t.Fatalf("at the due instant: %+v", st)
	}
}

func classOf(t *testing.T, r otlp.Result) (obs.PushStats, int) {
	w := newWorld(t, "gw-1")
	w.answer = func(n int, _ int64) otlp.Result {
		if n == 1 {
			return r
		}
		return otlp.Result{Outcome: otlp.Delivered}
	}
	w.runUntil(int64(9*time.Second), int64(time.Millisecond), int64(time.Millisecond))
	return w.c.PushStats(), len(w.sent)
}

// TestEachResultClass proves that transport, timeout, 429, and 502-504 failures
// are retried while 4xx, other 5xx, and non-200 2xx/3xx statuses are rejected.
func TestEachResultClass(t *testing.T) {
	cases := []struct {
		name   string
		r      otlp.Result
		reason int
		retry  bool
	}{
		{"transport", otlp.Result{Outcome: otlp.Transport}, obs.FailTransport, true},
		{"timeout", otlp.Result{Outcome: otlp.Timeout}, obs.FailDeadline, true},
		{"429", otlp.Result{Outcome: otlp.Status, Code: 429}, obs.FailThrottled, true},
		{"502", otlp.Result{Outcome: otlp.Status, Code: 502}, obs.FailUnavailable, true},
		{"503", otlp.Result{Outcome: otlp.Status, Code: 503}, obs.FailUnavailable, true},
		{"504", otlp.Result{Outcome: otlp.Status, Code: 504}, obs.FailUnavailable, true},
		{"400", otlp.Result{Outcome: otlp.Status, Code: 400}, obs.FailClientError, false},
		{"404", otlp.Result{Outcome: otlp.Status, Code: 404}, obs.FailClientError, false},
		{"500", otlp.Result{Outcome: otlp.Status, Code: 500}, obs.FailServerError, false},
		{"302", otlp.Result{Outcome: otlp.Status, Code: 302}, obs.FailOtherStatus, false},
		{"204", otlp.Result{Outcome: otlp.Status, Code: 204}, obs.FailOtherStatus, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, sends := classOf(t, tc.r)
			if st.Failures[tc.reason] != 1 {
				t.Fatalf("failures %v, want one in %s", st.Failures, obs.PushFailReasons[tc.reason])
			}
			if tc.retry && (sends != 2 || st.Retries != 1 || st.Delivered != 1) {
				t.Fatalf("retryable: %d sends, %d retries, %d delivered", sends, st.Retries, st.Delivered)
			}
			if !tc.retry && (sends != 1 || st.Retries != 0 || st.Rejected != 1) {
				t.Fatalf("not retryable: %d sends, %d retries, %d rejected", sends, st.Retries, st.Rejected)
			}
		})
	}
}

// TestTheRetryAllPlantRetriesA400 proves that forcing retries on all failures
// causes a 400 response to be retried.
func TestTheRetryAllPlantRetriesA400(t *testing.T) {
	defer otlp.SetPlant("retry-all")()
	_, sends := classOf(t, otlp.Result{Outcome: otlp.Status, Code: 400})
	if sends == 1 {
		t.Fatal("the plant did not retry the 400; the class test could not see it")
	}
}

// TestPartialSuccessAndGarbageAreCountedAndDelivered proves that HTTP 200
// responses with rejected points or unparseable bodies still count as delivered
// while incrementing PointsRejected and Garbage.
func TestPartialSuccessAndGarbageAreCountedAndDelivered(t *testing.T) {
	w := newWorld(t, "gw-1")
	w.answer = func(n int, _ int64) otlp.Result {
		return otlp.Result{Outcome: otlp.Delivered, PointsRejected: 5, Garbage: n == 2}
	}
	w.runUntil(int64(25*time.Second), int64(time.Second), 0)
	st := w.c.PushStats()
	if st.Delivered != 3 || st.PointsRejected != 15 || st.Garbage != 1 {
		t.Fatalf("delivered %d points rejected %d garbage %d", st.Delivered, st.PointsRejected, st.Garbage)
	}
}

func down(int, int64) otlp.Result { return otlp.Result{Outcome: otlp.Transport} }

func attemptsWithin(w *world, from, to int64) int {
	n := 0
	for _, at := range w.sends {
		if at >= from && at < to {
			n++
		}
	}
	return n
}

// TestRetriesStayInsideTheBudget proves that the retry token bucket bounds
// total attempts in every sliding window during a sustained outage.
func TestRetriesStayInsideTheBudget(t *testing.T) {
	w := newWorld(t, "gw-1")
	w.answer = down
	w.runUntil(int64(120*time.Second), int64(10*time.Millisecond), 0)
	st := w.c.PushStats()
	for from := int64(0); from+int64(30*time.Second) <= int64(120*time.Second); from += int64(5 * time.Second) {
		window := int64(30 * time.Second)
		due := window/int64(interval) + 1
		allowance := int64(otlp.RetryBurst) + window/int64(interval)
		if n := int64(attemptsWithin(w, from, from+window)); n > due+allowance {
			t.Fatalf("%d attempts in [%d, %d): above %d due + %d retries", n, from, from+window, due, allowance)
		}
	}
	if st.Retries == 0 || st.Failures[obs.FailTransport] != st.Pushes {
		t.Fatalf("retries %d, transport failures %d of %d pushes", st.Retries, st.Failures[obs.FailTransport], st.Pushes)
	}
	if st.Delivered != 0 || st.Dropped[obs.DropSuperseded] == 0 {
		t.Fatalf("delivered %d superseded %d", st.Delivered, st.Dropped[obs.DropSuperseded])
	}
}

// TestTheNoBudgetPlantRetriesBeyondTheBudget proves that disabling the retry
// token bucket exceeds the sliding-window attempt bound.
func TestTheNoBudgetPlantRetriesBeyondTheBudget(t *testing.T) {
	defer otlp.SetPlant("no-budget")()
	w := newWorld(t, "gw-1")
	w.answer = down
	w.runUntil(int64(60*time.Second), int64(10*time.Millisecond), 0)
	window := int64(30 * time.Second)
	if n := int64(attemptsWithin(w, 0, window)); n <= window/int64(interval)+1+int64(otlp.RetryBurst)+window/int64(interval) {
		t.Fatalf("only %d attempts with the budget removed; the budget test could not fail", n)
	}
}

func retryDelays(t *testing.T, instance string) []int64 {
	w := newWorld(t, instance)
	w.answer = down
	_ = w.publish()
	w.pump(0)
	var out []int64
	for i := 0; i < 3; i++ {
		a := w.c.Next(w.ck.now)
		if a.Kind != otlp.ActWait {
			t.Fatalf("after a failure: %+v", a)
		}
		out = append(out, a.Until-w.ck.now)
		w.ck.now = a.Until
		w.pump(0)
	}
	return out
}

// TestBackoffIsPinnedForASeedAndDiffersBetweenInstances proves that retry
// backoff jitter is deterministic per instance ID, differs across instances,
// stays in [b/2, b], and waits for a token refill once the burst is spent.
func TestBackoffIsPinnedForASeedAndDiffersBetweenInstances(t *testing.T) {
	a, b := retryDelays(t, "gw-1"), retryDelays(t, "gw-2")
	want := []int64{182_738_054, 288_531_152, 9_711_468_848}
	if !slices.Equal(a, want) {
		t.Fatalf("delays for gw-1 %v, pinned %v", a, want)
	}
	if slices.Equal(a, b) {
		t.Fatalf("two instances share the delays %v", a)
	}
	for i, d := range a[:otlp.RetryBurst] {
		ceiling := otlp.Backoff(int64(otlp.PushTimeout(interval)), i+1)
		if d < ceiling/2 || d > ceiling {
			t.Fatalf("delay %d outside [%d, %d]", d, ceiling/2, ceiling)
		}
	}
	if waited := a[1] + a[2]; waited != int64(interval) {
		t.Fatalf("with the burst spent the third retry waits one interval after the first token was taken: %d, not %d", waited, int64(interval))
	}
}

// TestTheNoJitterPlantMakesInstancesRetryTogether proves that disabling jitter
// causes distinct instances to produce identical retry schedules.
func TestTheNoJitterPlantMakesInstancesRetryTogether(t *testing.T) {
	defer otlp.SetPlant("no-jitter")()
	if a, b := retryDelays(t, "gw-1"), retryDelays(t, "gw-2"); !slices.Equal(a, b) {
		t.Fatalf("without jitter the instances still differ: %v %v", a, b)
	}
}

// TestRetryAfterIsHonouredAndCapped proves that a server Retry-After delay
// extends backoff up to the push-timeout ceiling.
func TestRetryAfterIsHonouredAndCapped(t *testing.T) {
	for _, tc := range []struct {
		after time.Duration
		want  int64
	}{{3 * time.Second, int64(3 * time.Second)}, {time.Hour, int64(otlp.PushTimeout(interval))}} {
		w := newWorld(t, "gw-1")
		w.answer = func(int, int64) otlp.Result {
			return otlp.Result{Outcome: otlp.Status, Code: 429, RetryAfter: tc.after}
		}
		_ = w.publish()
		w.pump(0)
		a := w.c.Next(0)
		if a.Kind != otlp.ActWait || a.Until != tc.want {
			t.Fatalf("Retry-After %v: next action %+v, want a wait until %d", tc.after, a, tc.want)
		}
	}
}

// TestNoRetryOutlivesTheNextDuePush proves that no retry attempt is scheduled
// whose timeout window would extend past the next scheduled interval.
func TestNoRetryOutlivesTheNextDuePush(t *testing.T) {
	w := newWorld(t, "gw-1")
	w.answer = down
	w.runUntil(int64(60*time.Second), int64(10*time.Millisecond), 0)
	for i, at := range w.sends {
		due := at - at%int64(interval)
		if at != due && at+int64(otlp.PushTimeout(interval)) > due+int64(interval) {
			t.Fatalf("attempt %d at %d ends after the next due push", i, at)
		}
	}
}

func stalled(t *testing.T) *world {
	w := newWorld(t, "gw-1")
	c, err := otlp.New(otlp.Config{Registry: w.reg, Interval: time.Second, Instance: "gw-1", Clock: w.ck.read})
	if err != nil {
		t.Fatal(err)
	}
	w.c = c
	return w
}

// TestAFullQueueDropsTheOldestAndExportSaysSo proves that filling past QueueCap
// evicts the oldest waiting snapshot, returns ErrDropped, and recovers cleanly.
func TestAFullQueueDropsTheOldestAndExportSaysSo(t *testing.T) {
	w := stalled(t)
	for i := 0; i < 7; i++ {
		err := w.publish()
		if i < otlp.QueueCap && err != nil {
			t.Fatalf("publish %d: %v", i, err)
		}
		if i >= otlp.QueueCap && !errors.Is(err, otlp.ErrDropped) {
			t.Fatalf("publish %d dropped nothing: %v", i, err)
		}
		w.ck.now += int64(time.Second)
	}
	st := w.c.PushStats()
	if st.QueueDepth != otlp.QueueCap || st.Dropped[obs.DropQueueFull] != 3 {
		t.Fatalf("depth %d dropped %d", st.QueueDepth, st.Dropped[obs.DropQueueFull])
	}
	w.pump(0)
	if !slices.Equal(w.sent, []int64{3, 4, 5, 6}) {
		t.Fatalf("sent %v, want the four newest in order", w.sent)
	}
	if err := w.publish(); err != nil {
		t.Fatalf("the first publish after recovery still reports a drop: %v", err)
	}
}

// TestTheUnboundedQueuePlantPassesTheCap proves that disabling queue eviction
// allows queue depth to exceed QueueCap.
func TestTheUnboundedQueuePlantPassesTheCap(t *testing.T) {
	defer otlp.SetPlant("unbounded-queue")()
	plantedUnbounded = true
	defer func() { plantedUnbounded = false }()
	w := stalled(t)
	for i := 0; i < 7; i++ {
		_ = w.publish()
		w.ck.now += int64(time.Second)
	}
	if d := w.c.PushStats().QueueDepth; d <= otlp.QueueCap {
		t.Fatalf("depth %d with the cap removed", d)
	}
}

// TestNothingOlderThanTheLastDeliveredIsSent proves that supersession keeps
// delivered sequences monotonic and never sends an older snapshot after a newer one.
func TestNothingOlderThanTheLastDeliveredIsSent(t *testing.T) {
	w := stalled(t)
	w.answer = func(n int, _ int64) otlp.Result {
		if n <= 2 {
			return otlp.Result{Outcome: otlp.Transport}
		}
		return otlp.Result{Outcome: otlp.Delivered}
	}
	for i := 0; i < 3; i++ {
		_ = w.publish()
		w.ck.now += int64(time.Second)
	}
	w.pump(0)
	for w.ck.now < int64(5*time.Second) {
		w.ck.now += int64(100 * time.Millisecond)
		w.pump(0)
	}
	if !increasing(w.sent) {
		t.Fatalf("sent %v: a lower Seq after a higher one", w.sent)
	}
	if w.c.LastDeliveredSeq() != 2 {
		t.Fatalf("last delivered %d", w.c.LastDeliveredSeq())
	}
}

func increasing(seqs []int64) bool {
	for i := 1; i < len(seqs); i++ {
		if seqs[i] < seqs[i-1] {
			return false
		}
	}
	return true
}

// TestTheRequeuePlantSendsAnOlderSnapshotLate proves that requeueing failed
// snapshots at the tail breaks sequence monotonicity.
func TestTheRequeuePlantSendsAnOlderSnapshotLate(t *testing.T) {
	defer otlp.SetPlant("requeue-last")()
	w := stalled(t)
	w.answer = func(n int, _ int64) otlp.Result {
		if n == 1 {
			return otlp.Result{Outcome: otlp.Transport}
		}
		return otlp.Result{Outcome: otlp.Delivered}
	}
	_ = w.publish()
	w.ck.now += int64(time.Second)
	_ = w.publish()
	for w.ck.now < int64(4*time.Second) {
		w.pump(0)
		w.ck.now += int64(100 * time.Millisecond)
	}
	if increasing(w.sent) {
		t.Fatalf("sent %v in order with the plant; the order test could not fail", w.sent)
	}
}

// TestACapSmallerThanThePayloadDropsTheFirstPush proves that an encoded payload
// exceeding payloadCap is dropped unsent as too_large and surfaces ErrDropped on
// the following Export.
func TestACapSmallerThanThePayloadDropsTheFirstPush(t *testing.T) {
	defer otlp.SetPayloadCap(100)()
	w := newWorld(t, "gw-1")
	if err := w.publish(); err != nil {
		t.Fatal(err)
	}
	w.pump(0)
	st := w.c.PushStats()
	if st.Dropped[obs.DropTooLarge] != 1 || st.Pushes != 0 || len(w.sent) != 0 {
		t.Fatalf("too large: %+v sent %v", st, w.sent)
	}
	w.ck.now = int64(interval)
	if err := w.publish(); !errors.Is(err, otlp.ErrDropped) {
		t.Fatalf("the next export did not report the drop: %v", err)
	}
}

// TestExportAfterCloseQueuesNothing proves that Export returns ErrClosed and
// leaves push statistics unchanged once Close has been called.
func TestExportAfterCloseQueuesNothing(t *testing.T) {
	w := newWorld(t, "gw-1")
	_ = w.publish()
	w.c.Close(0)
	before := w.c.PushStats()
	if err := w.c.Export(w.snap); !errors.Is(err, otlp.ErrClosed) {
		t.Fatalf("export after close: %v", err)
	}
	if after := w.c.PushStats(); after != before {
		t.Fatalf("export after close changed the stats: %+v then %+v", before, after)
	}
}

// TestCloseKeepsTheNewestAndStopsAtTheBound proves that Close drops older
// waiting snapshots as superseded, attempts only the newest once, and exits
// within FinalPushBound with empty queue and zero in-flight pushes.
func TestCloseKeepsTheNewestAndStopsAtTheBound(t *testing.T) {
	w := stalled(t)
	w.answer = down
	for i := 0; i < 3; i++ {
		_ = w.publish()
		w.ck.now += int64(time.Second)
	}
	closedAt := w.ck.now
	w.c.Close(closedAt)
	st := w.c.PushStats()
	if st.QueueDepth != 1 || st.Dropped[obs.DropSuperseded] != 2 {
		t.Fatalf("after close: %+v", st)
	}
	for w.ck.now < closedAt+int64(otlp.FinalPushBound)+int64(time.Second) {
		w.pump(0)
		if a := w.c.Next(w.ck.now); a.Kind == otlp.ActExit {
			break
		}
		w.ck.now += int64(10 * time.Millisecond)
	}
	if a := w.c.Next(w.ck.now); a.Kind != otlp.ActExit || w.ck.now > closedAt+int64(otlp.FinalPushBound) {
		t.Fatalf("at %d the core still works: %+v", w.ck.now, a)
	}
	if !slices.Equal(slices.Compact(slices.Clone(w.sent)), []int64{2}) {
		t.Fatalf("sent %v after close, want only the newest", w.sent)
	}
	w.check()
	if st := w.c.PushStats(); st.QueueDepth != 0 || st.InFlight != 0 || st.Dropped[obs.DropClosed] != 1 {
		t.Fatalf("at exit: %+v", st)
	}
}

// TestAbortEndsTheInFlightPushAtOnce proves that Abort immediately expires an
// in-flight push, counts it as closed, and makes Next return ActExit.
func TestAbortEndsTheInFlightPushAtOnce(t *testing.T) {
	w := newWorld(t, "gw-1")
	_ = w.publish()
	_, a := encodeThen(w.c, 0)
	if a.Kind != otlp.ActSend {
		t.Fatal(a)
	}
	w.c.Abort(5)
	if n := w.c.Next(5); n.Kind != otlp.ActExit {
		t.Fatalf("after abort: %+v", n)
	}
	w.check()
	if st := w.c.PushStats(); st.Dropped[obs.DropClosed] != 1 || st.InFlight != 0 {
		t.Fatalf("after abort: %+v", st)
	}
}

// TestHealthIsDegradedExactlyWhileSnapshotsAreLost proves that CollectorRule
// reports degraded with "adapter export failing: otlp" while the queue drops
// snapshots and returns to ok once delivery resumes.
func TestHealthIsDegradedExactlyWhileSnapshotsAreLost(t *testing.T) {
	c, step := obstest.Fixture(t)
	ck := &clock{}
	core, err := otlp.New(otlp.Config{Registry: c.Registry(), Interval: time.Second, Instance: "inst-1", Clock: ck.read})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Attach(core); err != nil {
		t.Fatal(err)
	}
	var table obs.HealthTable
	if err := table.Add(obs.CollectorRule()); err != nil {
		t.Fatal(err)
	}
	states := ""
	for i := 0; i < 8; i++ {
		step()
		if _, err := c.Publish(); err != nil {
			t.Fatal(err)
		}
		h := c.Health(&table)
		if h.State == obs.StateDegraded && h.Checks[0].Reason != "adapter export failing: otlp" {
			t.Fatalf("degraded for another reason: %+v", h)
		}
		states += h.State.String()[:1]
		ck.now += int64(time.Second)
		if i == 5 {
			for {
				a := core.Next(ck.now)
				if a.Kind == otlp.ActEncode {
					core.Encoded(a.ID, a.Job.Encode())
					continue
				}
				if a.Kind != otlp.ActSend {
					break
				}
				_ = core.Done(a.ID, ck.now, otlp.Result{Outcome: otlp.Delivered})
			}
		}
	}
	if states != "ooooddoo" {
		t.Fatalf("health per publish %q, want ooooddoo (o ok, d degraded)", states)
	}
}

// TestFoldingFollowsPromtextAtEveryPublishAndThePlantBreaksIt proves that
// updating slots on every Export keeps OTLP's labelled tenants identical to
// promtext's, whereas deferring updates to push instants diverges.
func TestFoldingFollowsPromtextAtEveryPublishAndThePlantBreaksIt(t *testing.T) {
	if n := slotDivergence(t); n != 0 {
		t.Fatalf("the OTLP slots differ from promtext's at %d publishes", n)
	}
	defer otlp.SetPlant("fold-at-push")()
	if slotDivergence(t) == 0 {
		t.Fatal("updating the slots only at push time gave promtext's slots; the test could not fail")
	}
}

func slotDivergence(t *testing.T) int {
	reg, snaps := churn(60)
	ck := &clock{}
	c := newCore(t, reg, promtext.Config{TenantMax: 4, EvictAfter: 3}, ck, "gw-1")
	p := promtext.NewFolder(reg, promtext.Config{TenantMax: 4, EvictAfter: 3})
	bad := 0
	for i, s := range snaps {
		ck.now = int64(i) * int64(time.Second)
		_ = c.Export(s)
		p.Update(s)
		got, want := c.Labelled(), p.Labelled()
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			bad++
		}
	}
	return bad
}

func churn(n int) (*obs.Registry, []obs.InstanceSnapshot) {
	var reg obs.Registry
	_ = reg.Declare(obs.ComponentAdmission, obs.CounterDesc("requests", obs.LabelTenant, "Requests."))
	var out []obs.InstanceSnapshot
	counts := map[string]int64{}
	for i := 0; i < n; i++ {
		var s obs.InstanceSnapshot
		s.Seq = int64(i)
		for k := 0; k < 8; k++ {
			tn := "t" + strconv.Itoa(k)
			if (i/5+k)%3 == 0 {
				counts[tn]++
			}
			if counts[tn] > 0 {
				s.Points = append(s.Points, obs.Point{Component: obs.ComponentAdmission, Metric: "requests", Kind: obs.KindCounter,
					Labels: obs.Labels{Tenant: tn}, Value: counts[tn]})
			}
		}
		s.Sort()
		out = append(out, s)
	}
	return &reg, out
}
