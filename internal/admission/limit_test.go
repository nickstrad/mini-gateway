package admission

import (
	"errors"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

func randomLimitOps(r *rand.Rand, n int) []limitOp {
	ops := make([]limitOp, n)
	for i := range ops {
		ops[i] = limitOp{kind: limitOpKind(r.IntN(int(numLimitOps) - 1)), arg: r.IntN(256), dt: Time(r.IntN(24)) * limitUnit}
		if r.IntN(200) == 0 {
			ops[i] = limitOp{kind: lopToEnd, arg: r.IntN(3)}
		}
	}
	return ops
}

// TestLimitAgreesWithTheReferenceModelAndHoldsEveryClaim proves Limit matches
// the reference model and holds bounds, governor, and conservation claims across
// 300 random 200-op runs per fuzz configuration.
func TestLimitAgreesWithTheReferenceModelAndHoldsEveryClaim(t *testing.T) {
	for ci, cfg := range limitFuzzConfigs(0) {
		for seed := range 300 {
			r := rand.New(rand.NewPCG(uint64(seed), uint64(ci)))
			if run, err := runLimitOps(cfg, randomLimitOps(r, 200)); err != nil {
				t.Fatalf("config %d seed %d: %v\n%s", ci, seed, err, run)
			}
		}
	}
}

type sentLimit struct{ c *Limit }

func (l sentLimit) core() *Limit            { return l.c }
func (l sentLimit) Limit() int              { return l.c.Limit() }
func (l sentLimit) Snapshot() LimitSnapshot { return l.c.Snapshot() }
func (l sentLimit) Check() error            { return l.c.Check() }
func (l sentLimit) Advance(now Time)        { l.c.Advance(now) }
func (l sentLimit) AtFloor() bool           { return l.c.AtFloor() }

func (l sentLimit) Sample(now, rtt Time, inFlight int, errorReply bool) int {
	l.core().Sent(now)
	return l.core().Sample(now, rtt, inFlight, errorReply)
}

func (l sentLimit) Timeout(now Time) int {
	l.core().Sent(now)
	return l.core().Timeout(now)
}

func (l sentLimit) ConnectionLost(now Time) int {
	l.core().Sent(now)
	return l.core().ConnectionLost(now)
}

func (l sentLimit) Ignore(now Time, why NotSignal) {
	l.core().Sent(now)
	l.core().Ignore(now, why)
}

func adaptive(t *testing.T, floor, ceiling, maxStep int, threshold, interval Time) sentLimit {
	t.Helper()
	l, err := NewLimit(LimitConfig{Adaptive: true, Floor: floor, Ceiling: ceiling, Threshold: threshold, MaxStep: maxStep, MinInterval: interval})
	if err != nil {
		t.Fatal(err)
	}
	return sentLimit{c: l}
}

// TestLimitLatencyStepFrom50To200MillisecondsHoldsTheLimitUntilRecovery proves
// a step from 50ms to 200ms samples drives the limit down to its floor without
// violating MinInterval, and subsequent 50ms samples restore it +1 per completion.
func TestLimitLatencyStepFrom50To200MillisecondsHoldsTheLimitUntilRecovery(t *testing.T) {
	l := adaptive(t, 2, 32, 8, 100*Millisecond, 100*Millisecond)
	var now Time
	for range 5 {
		now += 100 * Millisecond
		l.Timeout(now)
	}
	low := l.Limit()
	if low >= 32 {
		t.Fatalf("five timeouts left the limit at %d", low)
	}
	for range 3 {
		now += Millisecond
		prev := l.Limit()
		if got := l.Sample(now, 50*Millisecond, prev, false); got != prev+1 {
			t.Fatalf("a 50ms sample at full in flight moved %d to %d", prev, got)
		}
	}
	stepAt := l.Limit()
	lastDecrease := Time(-1)
	for i := range 3000 {
		now += Millisecond
		prev := l.Limit()
		decs := l.Snapshot().DecreasesTotal()
		got := l.Sample(now, 200*Millisecond, prev, false)
		if got > prev {
			t.Fatalf("sample %d at 200ms raised the limit %d to %d", i, prev, got)
		}
		if l.Snapshot().DecreasesTotal() > decs {
			if lastDecrease >= 0 && now-lastDecrease < 100*Millisecond {
				t.Fatalf("two decreases %dns apart", now-lastDecrease)
			}
			lastDecrease = now
		}
	}
	if l.Limit() >= stepAt || l.Limit() != 2 {
		t.Fatalf("3s of 200ms samples left the limit at %d (from %d)", l.Limit(), stepAt)
	}
	for i := range 30 {
		now += Millisecond
		prev := l.Limit()
		if got := l.Sample(now, 50*Millisecond, prev, false); got != min(prev+1, 32) {
			t.Fatalf("recovery sample %d moved %d to %d", i, prev, got)
		}
	}
	if l.Limit() != 32 {
		t.Fatalf("30 completions at 50ms from the floor reached %d, want the ceiling 32", l.Limit())
	}
}

// TestLimitPathologicalSignalsStayInsideTheGovernor proves extreme signal
// streams (all slow, alternating, 2000 simultaneous timeouts, connection losses,
// and low-in-flight samples) stay within floor, ceiling, max step, and cooldown.
func TestLimitPathologicalSignalsStayInsideTheGovernor(t *testing.T) {
	type gen func(i int, now Time, l sentLimit) int
	cases := map[string]gen{
		"every-sample-over": func(i int, now Time, l sentLimit) int { return l.Sample(now, Second, l.Limit(), false) },
		"alternating": func(i int, now Time, l sentLimit) int {
			if i%2 == 0 {
				return l.Sample(now, Second, l.Limit(), false)
			}
			return l.Sample(now, Millisecond, l.Limit(), false)
		},
		"timeouts-at-one-instant": func(i int, now Time, l sentLimit) int { return l.Timeout(Second) },
		"connection-losses":       func(i int, now Time, l sentLimit) int { return l.ConnectionLost(now) },
		"under-half-in-flight": func(i int, now Time, l sentLimit) int {
			return l.Sample(now, Millisecond, (l.Limit()-1)/2, false)
		},
	}
	for name, g := range cases {
		t.Run(name, func(t *testing.T) {
			l := adaptive(t, 3, 40, 2, 20*Millisecond, 50*Millisecond)
			if name == "under-half-in-flight" {
				for i := range 6 {
					l.Timeout(Time(i) * 50 * Millisecond)
				}
			}
			start := l.Limit()
			var now Time = Second
			var decs []Time
			prev := l.Limit()
			for i := range 2000 {
				now += Millisecond
				before := l.Snapshot().DecreasesTotal()
				got := g(i, now, l)
				if got < 3 || got > 40 {
					t.Fatalf("limit %d outside [3, 40]", got)
				}
				if prev-got > 2 || got-prev > 1 {
					t.Fatalf("step from %d to %d", prev, got)
				}
				if l.Snapshot().DecreasesTotal() > before {
					decs = append(decs, max(now, l.c.last))
				}
				prev = got
			}
			for i := 1; i < len(decs); i++ {
				if decs[i]-decs[i-1] < 50*Millisecond {
					t.Fatalf("decreases at %d and %d", decs[i-1], decs[i])
				}
			}
			switch name {
			case "timeouts-at-one-instant":
				if len(decs) != 1 {
					t.Fatalf("2,000 timeouts at one instant made %d decreases", len(decs))
				}
			case "under-half-in-flight":
				if l.Limit() != start {
					t.Fatalf("samples below half the limit moved it from %d to %d", start, l.Limit())
				}
			}
			if err := l.Check(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestLimitEqualityCases proves exact boundary behavior at the latency threshold,
// the 2*inFlight >= limit half rule, MinInterval expiry, floor/ceiling, and floor == ceiling.
func TestLimitEqualityCases(t *testing.T) {
	t.Run("sample-exactly-at-the-threshold-is-under", func(t *testing.T) {
		l := adaptive(t, 2, 10, 8, 100*Millisecond, 100*Millisecond)
		l.Timeout(0)
		at := l.Limit()
		if got := l.Sample(Millisecond, 100*Millisecond, at, false); got != at+1 {
			t.Fatalf("a sample at the threshold moved %d to %d", at, got)
		}
		if got := l.Sample(2*Millisecond, 100*Millisecond+1, at, false); got != at+1 || l.Snapshot().SamplesOver != 1 {
			t.Fatalf("a sample 1ns over the threshold, inside the interval, gave %d", got)
		}
	})
	t.Run("in-flight-exactly-half", func(t *testing.T) {
		for _, c := range []struct{ limit, inFlight, want int }{{10, 5, 11}, {10, 4, 10}, {9, 5, 10}, {9, 4, 9}, {3, 2, 4}, {3, 1, 3}} {
			l := adaptive(t, 1, 20, 20, 100*Millisecond, Millisecond)
			var now Time
			for l.Limit() > c.limit {
				now += Second
				l.Timeout(now)
			}
			for l.Limit() < c.limit {
				l.Sample(now, 0, l.Limit(), false)
			}
			if got := l.Sample(now, 0, c.inFlight, false); got != c.want {
				t.Fatalf("limit %d with %d in flight became %d, want %d", c.limit, c.inFlight, got, c.want)
			}
		}
	})
	t.Run("second-decrease-exactly-at-the-end-of-the-interval", func(t *testing.T) {
		l := adaptive(t, 2, 30, 8, 100*Millisecond, 100*Millisecond)
		l.Timeout(Second)
		a := l.Limit()
		if got := l.Timeout(Second + 100*Millisecond - 1); got != a {
			t.Fatalf("a decrease 1ns before the end of the interval moved %d to %d", a, got)
		}
		if got := l.Timeout(Second + 100*Millisecond); got >= a {
			t.Fatalf("a decrease exactly at the end of the interval left %d", got)
		}
		if h := l.Snapshot().Held[LimitHeldInterval]; h != 1 {
			t.Fatalf("held{interval} %d", h)
		}
	})
	t.Run("at-the-floor-floor-plus-one-and-the-ceiling", func(t *testing.T) {
		l := adaptive(t, 4, 6, 8, 100*Millisecond, Millisecond)
		if got := l.Sample(0, 0, 6, false); got != 6 || l.Snapshot().Held[LimitHeldCeiling] != 1 {
			t.Fatalf("at the ceiling an increase gave %d", got)
		}
		if got := l.Timeout(Second); got != 5 {
			t.Fatalf("6 * 9 / 10 = 5, got %d", got)
		}
		if got := l.Timeout(2 * Second); got != 4 {
			t.Fatalf("floor + 1 goes to the floor, got %d", got)
		}
		if got := l.Timeout(3 * Second); got != 4 || l.Snapshot().Held[LimitHeldFloor] != 1 {
			t.Fatalf("at the floor a decrease gave %d", got)
		}
		if !l.AtFloor() {
			t.Fatal("not at floor")
		}
	})
	t.Run("floor-equal-to-ceiling-never-reports-at-floor", func(t *testing.T) {
		l := adaptive(t, 3, 3, 8, 100*Millisecond, Millisecond)
		l.Timeout(Second)
		l.Advance(5 * Second)
		if l.AtFloor() || l.Snapshot().TimeAtFloor != 0 || l.Limit() != 3 {
			t.Fatalf("floor = ceiling: at floor %v, time %d, limit %d", l.AtFloor(), l.Snapshot().TimeAtFloor, l.Limit())
		}
	})
}

// TestLimitDecreaseIsNineTenthsAtLeastOneAndAtMostTheMaxStep proves DecreaseStep
// computes the 1/10 integer reduction clamped to [1, maxStep].
func TestLimitDecreaseIsNineTenthsAtLeastOneAndAtMostTheMaxStep(t *testing.T) {
	for _, c := range []struct{ limit, maxStep, want int }{{100, 50, 10}, {100, 4, 4}, {9, 8, 1}, {10, 8, 1}, {11, 8, 2}, {2, 8, 1}, {65536, 100000, 6554}} {
		if got := DecreaseStep(c.limit, c.maxStep); got != c.want {
			t.Fatalf("DecreaseStep(%d, %d) = %d, want %d", c.limit, c.maxStep, got, c.want)
		}
	}
}

// TestLimitSaturatesNearTheLargestInstant proves interval checks, time-at-floor
// accounting, backward timestamps, and Later do not overflow near math.MaxInt64.
func TestLimitSaturatesNearTheLargestInstant(t *testing.T) {
	for _, base := range []Time{math.MaxInt64 - 1, math.MaxInt64} {
		l := adaptive(t, 2, 20, 8, 100*Millisecond, Second)
		l.Timeout(math.MaxInt64 - Second/2)
		a := l.Limit()
		if a != 18 {
			t.Fatalf("first decrease gave %d", a)
		}
		if got := l.Timeout(base); got != a {
			t.Fatalf("a decrease at %d, half a second after the last, moved %d to %d", base, a, got)
		}
		l.Advance(base)
		s := l.Snapshot()
		if s.TimeAtFloor != 0 || s.Check() != nil || s.Held[LimitHeldInterval] != 1 {
			t.Fatalf("at %d: %+v %v", base, s, s.Check())
		}
	}
	l := adaptive(t, 2, 3, 8, 100*Millisecond, Second)
	l.Timeout(0)
	l.Advance(math.MaxInt64)
	if got := l.Snapshot().TimeAtFloor; got != math.MaxInt64 {
		t.Fatalf("time at floor from 0 to the largest instant: %d", got)
	}
	l.Advance(5)
	if got := l.Snapshot().TimeAtFloor; got != math.MaxInt64 {
		t.Fatalf("time moving back changed time at floor to %d", got)
	}
	if got := l.Timeout(math.MaxInt64); got != 2 || l.Snapshot().Held[LimitHeldFloor] != 1 {
		t.Fatalf("a decrease at the largest instant at the floor gave %d", got)
	}
	if Later(math.MaxInt64-1, 5) != math.MaxInt64 || Later(math.MaxInt64, 1) != math.MaxInt64 || Later(1, 2) != 3 || Later(5, -1) != 4 {
		t.Fatal("Later does not saturate")
	}
}

func err(e error) string {
	if e == nil {
		return ""
	}
	return e.Error()
}

// TestLimitConservesEveryStatementAndEveryStep proves statement and step
// conservation across all outcome kinds, Quiesce refusal on outstanding work,
// and Check detection of corrupted step or outcome counts.
func TestLimitConservesEveryStatementAndEveryStep(t *testing.T) {
	l := adaptive(t, 2, 16, 3, 100*Millisecond, Millisecond).core()
	var now Time
	for i := range 50 {
		now += 7 * Millisecond
		l.Sent(now)
		switch i % 7 {
		case 0:
			l.Sample(now, Second, 16, false)
		case 1:
			l.Sample(now, Millisecond, 16, false)
		case 2:
			l.Sample(now, Second, 16, true)
		case 3:
			l.Timeout(now)
		case 4:
			l.ConnectionLost(now)
		case 5:
			l.Ignore(now, NotSignalClient)
		case 6:
			l.Ignore(now, NotSignalShutdown)
		}
	}
	l.Sent(now)
	s := l.Snapshot()
	if s.Outstanding != 1 || s.Sent != 51 || s.NotSignal[NotSignalErrorReply] == 0 || s.Decreases[CauseLatency] == 0 ||
		s.Decreases[CauseTimeout] == 0 || s.Decreases[CauseConnection] == 0 || s.Increases == 0 || s.Reversals == 0 {
		t.Fatalf("counters did not move: %+v", s)
	}
	if err := l.Quiesce(); err == nil || !strings.Contains(err.Error(), "1 statements") {
		t.Fatalf("quiesce with one outstanding: %v", err)
	}
	l.Ignore(now, NotSignalShutdown)
	if err := l.Quiesce(); err != nil {
		t.Fatal(err)
	}
	s = l.Snapshot()
	s.IncreaseSteps++
	if s.Check() == nil {
		t.Fatal("a broken step sum passed the check")
	}
	s = l.Snapshot()
	s.SamplesUnder++
	if s.Check() == nil {
		t.Fatal("a broken statement sum passed the check")
	}
}

// TestLimitConfigFailsClosedNamingTheKey proves invalid LimitConfig fields fail
// with ErrConfig naming the offending key and valid defaults fill zero fields.
func TestLimitConfigFailsClosedNamingTheKey(t *testing.T) {
	cases := []struct {
		cfg LimitConfig
		key string
	}{
		{LimitConfig{Floor: -1, Ceiling: 4}, "limit.floor"},
		{LimitConfig{Floor: 5, Ceiling: 4}, "limit.floor"},
		{LimitConfig{Ceiling: -1}, "pool.connections"},
		{LimitConfig{Ceiling: 4, Threshold: -1}, "limit.threshold"},
		{LimitConfig{Ceiling: 4, MaxStep: -2}, "limit.max_step"},
		{LimitConfig{Ceiling: 4, MinInterval: -5}, "limit.min_interval"},
		{LimitConfig{Ceiling: 4, MinInterval: MaxLimitMinInterval + 1}, "limit.min_interval"},
	}
	for _, c := range cases {
		_, e := NewLimit(c.cfg)
		if e == nil || !errors.Is(e, ErrConfig) || !strings.Contains(e.Error(), c.key) {
			t.Fatalf("%+v: %v, want an error naming %s", c.cfg, e, c.key)
		}
	}
	l, e := NewLimit(LimitConfig{Ceiling: 1})
	if e != nil || l.Config().Floor != 1 || l.Limit() != 1 {
		t.Fatalf("ceiling 1: %v %+v", e, l)
	}
	l, _ = NewLimit(LimitConfig{Ceiling: 32})
	c := l.Config()
	if c.Floor != DefaultLimitFloor || c.Threshold != DefaultLimitThreshold || c.MaxStep != DefaultLimitMaxStep || c.MinInterval != DefaultLimitMinInterval || l.Limit() != 32 {
		t.Fatalf("defaults %+v, limit %d", c, l.Limit())
	}
}

func fairQueues(t *testing.T, limit int) *Queues {
	t.Helper()
	q, e := New(smallConfig(RuleTimeout))
	if e != nil {
		t.Fatal(e)
	}
	f, e := NewFair(FairConfig{Limit: limit, MaxLeases: limit})
	if e != nil {
		t.Fatal(e)
	}
	q.SetDispatcher(f)
	return q
}

// TestQueuesApplyTheAdaptiveLimitInsideTheSameOperation proves Queues.Limit*
// signals update Fair's limit atomically, reject ceilings above MaxLeases, and
// fail Check if Fair's limit is changed behind Limit's back.
func TestQueuesApplyTheAdaptiveLimitInsideTheSameOperation(t *testing.T) {
	q := fairQueues(t, 8)
	l := adaptive(t, 2, 8, 8, 10*Millisecond, 10*Millisecond).core()
	if !q.SetAdaptive(l) || q.Adaptive() != l {
		t.Fatal("SetAdaptive refused")
	}
	big := adaptive(t, 2, 9, 8, 10*Millisecond, 10*Millisecond)
	if fairQueues(t, 8).SetAdaptive(big.core()) {
		t.Fatal("a ceiling above the lease cap was accepted")
	}
	for i := range 8 {
		q.LeaseStart(0, "a")
		q.LimitSent(Time(i))
	}
	q.LimitTimeout(Millisecond)
	if q.Limit() != 7 || l.Limit() != 7 {
		t.Fatalf("after a timeout the dispatcher enforces %d", q.Limit())
	}
	q.Push(2*Millisecond, "b", 1)
	if _, ok := q.Pop(2 * Millisecond); ok {
		t.Fatal("lent past a lowered limit")
	}
	for range 8 {
		q.LeaseEnd(3*Millisecond, "a")
	}
	q.LimitSample(3*Millisecond, Millisecond, false)
	if q.Limit() != 7 || l.Snapshot().Held[LimitHeldInFlight] != 1 {
		t.Fatalf("an under sample with nothing in flight raised the limit to %d", q.Limit())
	}
	q.LimitConnectionLost(20 * Millisecond)
	q.LimitIgnore(20*Millisecond, NotSignalClient)
	for range 4 {
		q.LimitIgnore(20*Millisecond, NotSignalClient)
	}
	if err := q.Check(); err != nil {
		t.Fatal(err)
	}
	if s := q.Snapshot(); !s.Limit.On || s.Limit.Limit != int64(q.Limit()) || s.Check() != nil {
		t.Fatalf("snapshot %+v: %v", s.Limit, s.Check())
	}
	q.SetLimit(30*Millisecond, 8)
	if err := q.Check(); err == nil || !strings.Contains(err.Error(), "the adaptive limit holds") {
		t.Fatalf("a limit set behind the adaptive state passed the check: %v", err)
	}
	q.SetLimit(30*Millisecond, l.Limit())
	q.Push(31*Millisecond, "b", 2)
	if id, ok := q.Pop(31 * Millisecond); !ok {
		t.Fatalf("pop %d %v", id, ok)
	}
	q.LeaseStart(31*Millisecond, "b")
	q.LeaseEnd(31*Millisecond, "b")
	q.Sweep(10 * Second)
	for _, ok := q.TakeShed(); ok; _, ok = q.TakeShed() {
	}
	if err := q.Quiesce(); err != nil {
		t.Fatal(err)
	}
	q.LimitSent(11 * Second)
	if err := q.Quiesce(); err == nil {
		t.Fatal("quiesce passed with a statement outstanding")
	}
}

// TestLimitPlantsAreCaughtByTheModelAndTheClaims proves every LimitPlant fault
// injection is detected by the reference model and property checks.
func TestLimitPlantsAreCaughtByTheModelAndTheClaims(t *testing.T) {
	plants := map[string]LimitPlant{"floor": LimitPlantNoFloor, "ceiling": LimitPlantNoCeiling, "interval": LimitPlantNoInterval,
		"max-step": LimitPlantNoMaxStep, "in-flight": LimitPlantNoInFlightRule, "account-after": LimitPlantAccountAfter}
	for name, p := range plants {
		t.Run(name, func(t *testing.T) {
			if caughtLimitPlant(p) == nil {
				t.Fatalf("plant %s survived the property test", name)
			}
		})
	}
}

func caughtLimitPlant(p LimitPlant) error {
	for ci, cfg := range limitFuzzConfigs(p) {
		for seed := range 300 {
			r := rand.New(rand.NewPCG(uint64(seed), uint64(ci)))
			if _, err := runLimitOps(cfg, randomLimitOps(r, 200)); err != nil {
				return err
			}
		}
	}
	return nil
}

// TestLimitIsTheSameWhetherOrNotTheQueueSheds proves admission queue shedding
// does not alter the adaptive limit's trajectory for the same statement signals.
func TestLimitIsTheSameWhetherOrNotTheQueueSheds(t *testing.T) {
	build := func() *Queues {
		q := fairQueues(t, 6)
		l, _ := NewLimit(LimitConfig{Adaptive: true, Floor: 1, Ceiling: 6, Threshold: 10 * Millisecond, MinInterval: 5 * Millisecond})
		q.SetAdaptive(l)
		for range 6 {
			q.LeaseStart(0, "a")
		}
		return q
	}
	quiet, shedding := build(), build()
	r := rand.New(rand.NewPCG(4, 4))
	var id int64
	for i := range 400 {
		now := Time(i) * Millisecond
		rtt := Time(r.IntN(20)) * Millisecond
		for _, q := range []*Queues{quiet, shedding} {
			q.LimitSent(now)
			q.LimitSample(now, rtt, false)
		}
		for range 4 {
			id++
			shedding.Push(now, "flood", id)
		}
		for _, ok := shedding.TakeShed(); ok; _, ok = shedding.TakeShed() {
		}
		if quiet.Limit() != shedding.Limit() {
			t.Fatalf("at %dms the limit is %d without sheds and %d with them", i, quiet.Limit(), shedding.Limit())
		}
	}
	if shedding.ShedCount() == 0 || quiet.Adaptive().Snapshot().DecreasesTotal() == 0 || quiet.Adaptive().Snapshot().Increases == 0 {
		t.Fatalf("premise: sheds %d, %+v", shedding.ShedCount(), quiet.Adaptive().Snapshot())
	}
}

// TestLimitTimeAtFloorAdvancesWithTheQueuesWithoutStatements proves time at
// floor advances on queue Sweep, Push, and Close even when no statement arrives.
func TestLimitTimeAtFloorAdvancesWithTheQueuesWithoutStatements(t *testing.T) {
	for _, path := range []string{"sweep", "push", "close"} {
		t.Run(path, func(t *testing.T) {
			q := fairQueues(t, 4)
			l := adaptive(t, 2, 4, 8, 10*Millisecond, Millisecond).core()
			if !q.SetAdaptive(l) {
				t.Fatal("SetAdaptive refused")
			}
			q.LimitTimeout(Millisecond)
			q.LimitTimeout(2 * Millisecond)
			if !l.AtFloor() || q.Limit() != 2 {
				t.Fatalf("premise: the limit %d is not at its floor", q.Limit())
			}
			end := 10 * Second
			switch path {
			case "sweep":
				q.Sweep(end / 2)
				q.Sweep(end)
			case "push":
				q.Push(end, "a", 1)
			case "close":
				q.Close(end)
			}
			if got, want := q.Snapshot().Limit.TimeAtFloor, int64(end-2*Millisecond); got != want {
				t.Fatalf("time at floor %d after %s at %d, want %d", got, path, end, want)
			}
		})
	}
}
