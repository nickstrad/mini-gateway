package e2e

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/simrun"
	"github.com/nickstrad/mini-gateway/internal/obs/simsrc"
	"github.com/nickstrad/mini-gateway/internal/sim"
)

type answerScript struct {
	name   string
	answer func(n int, now sim.Time) (otlp.Result, time.Duration)
}

const (
	simPushInterval = 300 * time.Millisecond
	simLate         = 40 * time.Millisecond
)

func simScripts() []answerScript {
	ok := otlp.Result{Outcome: otlp.Delivered}
	return []answerScript{
		{"delivered", func(int, sim.Time) (otlp.Result, time.Duration) { return ok, time.Millisecond }},
		{"503-then-ok", func(n int, _ sim.Time) (otlp.Result, time.Duration) {
			if n%3 == 0 {
				return otlp.Result{Outcome: otlp.Status, Code: 503}, time.Millisecond
			}
			return ok, time.Millisecond
		}},
		{"429-retry-after", func(n int, _ sim.Time) (otlp.Result, time.Duration) {
			if n%2 == 0 {
				return otlp.Result{Outcome: otlp.Status, Code: 429, RetryAfter: 50 * time.Millisecond}, time.Millisecond
			}
			return ok, time.Millisecond
		}},
		{"400", func(int, sim.Time) (otlp.Result, time.Duration) {
			return otlp.Result{Outcome: otlp.Status, Code: 400}, time.Millisecond
		}},
		{"garbage", func(int, sim.Time) (otlp.Result, time.Duration) {
			return otlp.Result{Outcome: otlp.Delivered, Garbage: true, PointsRejected: 2}, time.Millisecond
		}},
		{"refused", func(int, sim.Time) (otlp.Result, time.Duration) { return otlp.Result{Outcome: otlp.Transport}, 0 }},
		{"no-answer", func(int, sim.Time) (otlp.Result, time.Duration) { return ok, time.Hour }},
		{"late", func(int, sim.Time) (otlp.Result, time.Duration) { return ok, simLate }},
	}
}

type simReceiver struct {
	s       *sim.Sim
	c       *otlp.Core
	script  answerScript
	sends   []int64
	answers []otlp.Result
	waking  sim.Time
	charge  bool
}

func (r *simReceiver) Name() string { return r.c.Name() }

func (r *simReceiver) Export(s obs.InstanceSnapshot) error {
	err := r.c.Export(s)
	r.kick()
	return err
}

func (r *simReceiver) PushStats() obs.PushStats { return r.c.PushStats() }

func (r *simReceiver) wakeAt(at sim.Time) {
	if r.waking > r.s.Now() && r.waking <= at {
		return
	}
	r.waking = at
	t := r.s.At(at, func() {
		if r.waking == at {
			r.waking = 0
		}
		r.kick()
	})
	t.MarkBackground()
}

func (r *simReceiver) kick() {
	for {
		now := int64(r.s.Now())
		a := r.c.Next(now)
		switch a.Kind {
		case otlp.ActEncode:
			r.c.Encoded(a.ID, a.Job.Encode())
			continue
		case otlp.ActSend:
			n := len(r.sends)
			r.sends = append(r.sends, a.Seq)
			res, delay := r.script.answer(n, r.s.Now())
			id := a.ID
			done := func() {
				if r.c.Done(id, int64(r.s.Now()), res) == nil {
					r.answers = append(r.answers, res)
				}
				r.kick()
			}
			t := r.s.After(delay, done)
			t.MarkBackground()
			if r.charge {
				r.s.Trace(sim.Kind{'o', 't', 'l', 'p'}, a.Seq, int64(delay), 0, 0)
			}
			r.wakeAt(sim.Time(a.Deadline))
		case otlp.ActWait:
			r.wakeAt(sim.Time(a.Until))
		}
		return
	}
}

type tierSRun struct {
	run   *SimRun
	recv  *simReceiver
	final obs.InstanceSnapshot
}

func runTierS(t *testing.T, seed int64, script *answerScript, charge bool) tierSRun {
	t.Helper()
	spec := ResultsSpec("e2e-results", false)
	r, err := BuildSim(spec, seed, SimOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	w := r.World
	var recv *simReceiver
	var extra func(c *obs.Collector) []obs.Adapter
	if script != nil {
		recv = &simReceiver{s: w.S, script: *script, charge: charge}
		extra = func(c *obs.Collector) []obs.Adapter {
			core, err := otlp.New(otlp.Config{Registry: c.Registry(), Interval: simPushInterval, Instance: simrun.Instance,
				Clock: func() int64 { return int64(w.S.Now()) }})
			if err != nil {
				t.Fatal(err)
			}
			recv.c = core
			return []obs.Adapter{recv}
		}
	}
	r.Clients = make([]ClientResult, len(spec.Clients))
	run := func() error {
		for i, sc := range spec.Clients {
			newSimClient(w.S, w.Net, w.Proxy.Addr(), w.Cfg.Options, i, sc, &r.Clients[i]).start()
		}
		if err := w.S.RunFor(spec.Duration); err != nil {
			return err
		}
		return w.Proxy.Finish()
	}
	srcs := append(enginesrc.Sources(w.Proxy.Engine, nil), simsrc.Kernel(w.S), simsrc.Net(w.Net), simsrc.Fake(w.Fake), r.workloadSource())
	r.Flush, err = simrun.Custom(spec.Name, seed, fingerprint(spec), simrun.Options{Dir: t.TempDir(), Interval: FlushInterval, Extra: extra}, w.S, srcs, run)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.S.Err(); err != nil {
		t.Fatal(err)
	}
	r.Engine = w.Proxy.Engine.Snapshot()
	if err := r.Engine.Check(); err != nil {
		t.Fatal(err)
	}
	return tierSRun{run: r, recv: recv, final: r.Flush.Final}
}

var harnessTimerMetrics = []string{"background_timers", "fired", "heap_len", "heap_peak", "invariant_checks", "scheduled", "steps"}

func nonObs(s obs.InstanceSnapshot) obs.InstanceSnapshot {
	out := s.Clone()
	out.Points = slices.DeleteFunc(out.Points, func(p obs.Point) bool {
		return p.Component == obs.ComponentObs || p.Component == obs.ComponentSim && slices.Contains(harnessTimerMetrics, p.Metric)
	})
	out.Hists = slices.DeleteFunc(out.Hists, func(h obs.HistPoint) bool { return h.Component == obs.ComponentObs })
	return out
}

var tierSSeeds = []int64{1, 2, 3, 4, 5}

// TestOTLPLeavesTheSimulatedDataPathUntouched proves across five seeds and
// eight scripted receiver behaviours that attaching the OTLP core produces
// identical simulation digests and non-obs final snapshots as the control run.
func TestOTLPLeavesTheSimulatedDataPathUntouched(t *testing.T) {
	if testing.Short() {
		t.Skip("tier S data-path comparison: 5 seeds x 9 runs")
	}
	for _, seed := range tierSSeeds {
		base := runTierS(t, seed, nil, false)
		for _, sc := range simScripts() {
			t.Run(sc.name, func(t *testing.T) {
				got := runTierS(t, seed, &sc, false)
				if got.run.World.S.Digests() != base.run.World.S.Digests() {
					t.Fatalf("seed %d: digests %s without the adapter, %s with it", seed, base.run.World.S.Digests(), got.run.World.S.Digests())
				}
				if !obs.Equal(nonObs(got.final), nonObs(base.final)) {
					t.Fatalf("seed %d: the final non-obs points differ: %s", seed, pointDiff(nonObs(base.final), nonObs(got.final)))
				}
				checkPushBooks(t, got)
			})
		}
	}
}

func checkPushBooks(t *testing.T, r tierSRun) {
	t.Helper()
	f := r.final
	v := func(m string, reason string) int64 { return f.Value(obs.ComponentObs, m, obs.Labels{Reason: reason}) }
	st := r.recv.c.PushStats()
	if v(obs.MetricOTLPPushes, "") == 0 || st.Pushes != int64(len(r.recv.sends)) {
		t.Fatalf("pushes: final flush %d, core %d, receiver saw %d", v(obs.MetricOTLPPushes, ""), st.Pushes, len(r.recv.sends))
	}
	if !increasingSeqs(r.recv.sends) {
		t.Fatalf("sent seqs %v", r.recv.sends)
	}
	delivered := int64(0)
	for _, a := range r.recv.answers {
		if a.Outcome == otlp.Delivered {
			delivered++
		}
	}
	if st.Delivered != delivered {
		t.Fatalf("delivered %d, the receiver's script delivered %d", st.Delivered, delivered)
	}
	if v(obs.MetricOTLPDelivered, "") > st.Delivered || v(obs.MetricOTLPPushes, "") > st.Pushes {
		t.Fatal("the final flush is ahead of the core")
	}
	switch r.recv.script.name {
	case "delivered", "late":
		if st.Delivered == 0 || st.Failures != [obs.NumFailReasons]int64{} {
			t.Fatalf("%+v", st)
		}
	case "400":
		if st.Rejected == 0 || st.Retries != 0 || st.Failures[obs.FailClientError] != st.Pushes-st.InFlight {
			t.Fatalf("%+v", st)
		}
	case "refused":
		if st.Failures[obs.FailTransport] != st.Pushes-st.InFlight || st.Retries == 0 {
			t.Fatalf("%+v", st)
		}
	case "no-answer":
		if st.Failures[obs.FailDeadline] == 0 || st.Delivered != 0 {
			t.Fatalf("%+v", st)
		}
	case "503-then-ok":
		if st.Failures[obs.FailUnavailable] == 0 || st.Retries == 0 || st.Delivered == 0 {
			t.Fatalf("%+v", st)
		}
	case "429-retry-after":
		if st.Failures[obs.FailThrottled] == 0 || st.Retries == 0 {
			t.Fatalf("%+v", st)
		}
	case "garbage":
		if st.Garbage != st.Delivered || st.PointsRejected != 2*st.Delivered {
			t.Fatalf("%+v", st)
		}
	}
}

func increasingSeqs(s []int64) bool {
	for i := 1; i < len(s); i++ {
		if s[i] < s[i-1] {
			return false
		}
	}
	return true
}

// TestChargingTheReceiverDelayToTheEngineChangesTheDigests proves that tracing
// OTLP receiver activity into the simulation kernel alters its digests.
func TestChargingTheReceiverDelayToTheEngineChangesTheDigests(t *testing.T) {
	sc := simScripts()[len(simScripts())-1]
	base := runTierS(t, 1, nil, false)
	got := runTierS(t, 1, &sc, true)
	if got.run.World.S.Digests() == base.run.World.S.Digests() {
		t.Fatal("a receiver delay charged to the simulation left the digests equal; the data-path comparison could not fail")
	}
}

func pointDiff(a, b obs.InstanceSnapshot) string {
	var d []string
	for i := 0; i < min(len(a.Points), len(b.Points)); i++ {
		if a.Points[i] != b.Points[i] {
			d = append(d, fmt.Sprintf("%s.%s %d vs %d", a.Points[i].Component, a.Points[i].Metric, a.Points[i].Value, b.Points[i].Value))
		}
	}
	if len(d) > 0 {
		return fmt.Sprint(d)
	}
	return fmt.Sprintf("%d vs %d points, %d vs %d histograms", len(a.Points), len(b.Points), len(a.Hists), len(b.Hists))
}
