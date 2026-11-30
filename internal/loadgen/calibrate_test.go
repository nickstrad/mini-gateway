package loadgen_test

import (
	"errors"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/loadgen"
)

func serialServer(t *testing.T, tr *loadgen.Tracker, end, service int64) loadgen.Snapshot {
	t.Helper()
	var pending []served
	var out []loadgen.Dispatch
	free := map[int]int64{}
	for now := int64(0); now <= end; now += ms / 4 {
		keep := pending[:0]
		for _, s := range pending {
			if s.at <= now {
				tr.Completed(s.conn, now, loadgen.Result{Outcome: loadgen.OutcomeOK})
				continue
			}
			keep = append(keep, s)
		}
		pending = keep
		out = tr.Tick(now, out[:0])
		for _, d := range out {
			tr.Sent(d.Conn, now)
			done := max(now, free[d.Conn]) + service
			free[d.Conn] = done
			pending = append(pending, served{conn: d.Conn, at: done})
		}
	}
	tr.Finish()
	return tr.Snapshot()
}

func calibrateAgainst(t *testing.T, cfg loadgen.CalibrationConfig, conns int, service int64) []loadgen.StepResult {
	t.Helper()
	var steps []loadgen.StepResult
	for {
		rate, ok := cfg.Next(steps)
		if !ok {
			return steps
		}
		p := loadgen.Plan{Seed: 5, Rate: rate, DurationNs: 2 * sec, Tenants: 1, Keys: 10, Profile: loadgen.ProfileFanIn}
		tr := tracker(t, p, loadgen.TrackerConfig{Conns: conns, MaxOutstanding: 64})
		steps = append(steps, loadgen.EvaluateStep(cfg, serialServer(t, tr, 3*sec, service)))
	}
}

// TestCalibrationFindsTheServersCapacityWithinOneStep proves the geometric ramp
// finds a fixed-service-time server's capacity within one step factor below it.
func TestCalibrationFindsTheServersCapacityWithinOneStep(t *testing.T) {
	cfg := loadgen.CalibrationConfig{StartRate: 50, FactorPermille: 1250, MaxRate: 100_000, MaxSteps: 30, P99BoundNs: 50 * ms}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		conns   int
		service int64
	}{{2, 10 * ms}, {4, 5 * ms}, {1, 2 * ms}} {
		capacity := int64(c.conns) * sec / c.service
		steps := calibrateAgainst(t, cfg, c.conns, c.service)
		found := loadgen.Capacity(steps)
		last := steps[len(steps)-1]
		if last.Valid {
			t.Fatalf("capacity %d/s: calibration stopped on a valid step %+v", capacity, last)
		}
		if found > capacity || found*cfg.FactorPermille/1000 < capacity*99/100 {
			t.Fatalf("capacity %d/s: found %d/s, not within one step (factor %d) below it; steps %+v", capacity, found, cfg.FactorPermille, steps)
		}
		for _, s := range steps[:len(steps)-1] {
			if !s.Valid || s.Reason != loadgen.ReasonValid {
				t.Fatalf("a step before the last is invalid: %+v", s)
			}
		}
	}
}

// TestCalibrationStopsAtTheP99BoundAndTheCapacityIsTheHighestValidStep proves
// p99 rejection, retry handling, max-rate/max-steps caps, and contiguous capacity selection.
func TestCalibrationStopsAtTheP99BoundAndTheCapacityIsTheHighestValidStep(t *testing.T) {
	cfg := loadgen.CalibrationConfig{StartRate: 10, FactorPermille: 2000, MaxRate: 100_000, MaxSteps: 30, P99BoundNs: 5 * ms}
	steps := calibrateAgainst(t, cfg, 4, 8*ms)
	last := steps[len(steps)-1]
	if last.Valid || last.Reason != loadgen.ReasonP99 || len(steps) != 1 {
		t.Fatalf("an 8 ms service time against a 5 ms bound must stop at the first step on p99: %+v", steps)
	}
	if loadgen.Capacity(steps) != 0 {
		t.Fatalf("no valid step, capacity %d", loadgen.Capacity(steps))
	}
	mixed := []loadgen.StepResult{{Rate: 10, Valid: true}, {Rate: 20, Valid: true}, {Rate: 40, Valid: false}, {Rate: 80, Valid: true}}
	if loadgen.Capacity(mixed) != 20 {
		t.Fatalf("capacity over %+v is %d, want 20 (the highest valid step before the first invalid one)", mixed, loadgen.Capacity(mixed))
	}
	retried := []loadgen.StepResult{{Rate: 10, Valid: true}, {Rate: 20, Valid: false}, {Rate: 20, Valid: true}, {Rate: 40, Valid: false}, {Rate: 40, Valid: false}}
	if loadgen.Capacity(retried) != 20 {
		t.Fatalf("capacity over %+v is %d, want 20 (a rate counts when one of its attempts is valid)", retried, loadgen.Capacity(retried))
	}
	once := loadgen.CalibrationConfig{StartRate: 10, FactorPermille: 2000, MaxRate: 1000, MaxSteps: 30, P99BoundNs: sec, Retries: 1}
	if r, ok := once.Next(retried[:4]); !ok || r != 40 {
		t.Fatalf("one failed attempt at 40 with one retry: next %d %v, want 40 again", r, ok)
	}
	if r, ok := once.Next(retried); ok {
		t.Fatalf("two failed attempts at 40 with one retry: ran %d", r)
	}
	if r, ok := once.Next(retried[:3]); !ok || r != 40 {
		t.Fatalf("a retried 20 that passed: next %d %v, want 40", r, ok)
	}
	if err := (loadgen.CalibrationConfig{StartRate: 10, FactorPermille: 2000, MaxRate: 1000, MaxSteps: 3, P99BoundNs: 1, Retries: 9}).Validate(); err == nil {
		t.Fatal("nine retries were accepted")
	}
	capped := loadgen.CalibrationConfig{StartRate: 10, FactorPermille: 2000, MaxRate: 30, MaxSteps: 30, P99BoundNs: sec}
	if r, ok := capped.Next([]loadgen.StepResult{{Rate: 20, Valid: true}}); ok {
		t.Fatalf("a step past -calib-max ran at %d", r)
	}
	few := loadgen.CalibrationConfig{StartRate: 10, FactorPermille: 2000, MaxRate: 1000, MaxSteps: 1, P99BoundNs: sec}
	if r, ok := few.Next([]loadgen.StepResult{{Rate: 10, Valid: true}}); ok {
		t.Fatalf("a step past -calib-steps ran at %d", r)
	}
}

// TestAStepIsInvalidOnRateLateErrorsAndMissingReplies proves each step-validity
// rejection reason and CalibrationConfig validation bound triggers at its exact edge.
func TestAStepIsInvalidOnRateLateErrorsAndMissingReplies(t *testing.T) {
	cfg := loadgen.CalibrationConfig{StartRate: 10, FactorPermille: 1250, MaxRate: 1000, MaxSteps: 5, P99BoundNs: sec}
	base := loadgen.Snapshot{Planned: 1000, TargetRate: 100, Intended: 1000, Sent: 1000}
	base.Completed[loadgen.OutcomeOK] = 1000
	cases := []struct {
		edit func(*loadgen.Snapshot)
		want string
	}{
		{func(s *loadgen.Snapshot) {}, loadgen.ReasonValid},
		{func(s *loadgen.Snapshot) { s.Late = 20 }, loadgen.ReasonValid},
		{func(s *loadgen.Snapshot) { s.Late = 21 }, loadgen.ReasonRate},
		{func(s *loadgen.Snapshot) {
			s.Sent, s.CouldNotSend = 979, 21
			s.Completed[loadgen.OutcomeOK] = 979
		}, loadgen.ReasonRate},
		{func(s *loadgen.Snapshot) {
			s.Completed[loadgen.OutcomeOK], s.Completed[loadgen.OutcomeRefused] = 980, 20
		}, loadgen.ReasonValid},
		{func(s *loadgen.Snapshot) {
			s.Completed[loadgen.OutcomeOK], s.Completed[loadgen.OutcomeRefused] = 979, 21
		}, loadgen.ReasonErrors},
		{func(s *loadgen.Snapshot) {
			s.Sent, s.CouldNotSend, s.Completed[loadgen.OutcomeOK] = 0, 1000, 0
		}, loadgen.ReasonNoReply},
		{func(s *loadgen.Snapshot) { s.Sent = 999 }, loadgen.ReasonConservationFail},
	}
	for i, c := range cases {
		s := base
		c.edit(&s)
		if r := loadgen.EvaluateStep(cfg, s); r.Reason != c.want || r.Valid != (c.want == loadgen.ReasonValid) {
			t.Errorf("case %d: %+v, want %s", i, r, c.want)
		}
	}
	for _, bad := range []loadgen.CalibrationConfig{{}, {StartRate: 10, FactorPermille: 1000, MaxRate: 100, MaxSteps: 2, P99BoundNs: 1},
		{StartRate: 10, FactorPermille: 1250, MaxRate: 5, MaxSteps: 2, P99BoundNs: 1}, {StartRate: 10, FactorPermille: 1250, MaxRate: 100, MaxSteps: 0, P99BoundNs: 1},
		{StartRate: 10, FactorPermille: 1250, MaxRate: 100, MaxSteps: 2}} {
		if err := bad.Validate(); !errors.Is(err, loadgen.ErrCalibration) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}
