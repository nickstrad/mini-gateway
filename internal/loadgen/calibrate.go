package loadgen

import (
	"errors"
	"fmt"
)

const (
	ValidityPermille       = int64(20)
	DefaultCalibFactor     = int64(1250)
	MinCalibFactor         = int64(1050)
	MaxCalibFactor         = int64(4000)
	MaxCalibSteps          = 64
	MaxCalibRetries        = 3
	DefaultCalibRetries    = 1
	DefaultCalibSteps      = 24
	ReasonValid            = "valid"
	ReasonRate             = "rate"
	ReasonLate             = "late"
	ReasonErrors           = "errors"
	ReasonP99              = "p99"
	ReasonNoReply          = "no-reply"
	ReasonConservationFail = "conservation"
)

var ErrCalibration = errors.New("loadgen: invalid calibration")

type CalibrationConfig struct {
	StartRate      int64
	FactorPermille int64
	MaxRate        int64
	MaxSteps       int
	P99BoundNs     int64
	Retries        int
}

func (c CalibrationConfig) Validate() error {
	switch {
	case c.StartRate < 1 || c.StartRate > MaxRate:
		return fmt.Errorf("%w: -calib-start %d (want 1 to %d per second)", ErrCalibration, c.StartRate, MaxRate)
	case c.FactorPermille < MinCalibFactor || c.FactorPermille > MaxCalibFactor:
		return fmt.Errorf("%w: -calib-factor %d thousandths (want %d to %d)", ErrCalibration, c.FactorPermille, MinCalibFactor, MaxCalibFactor)
	case c.MaxRate < c.StartRate || c.MaxRate > MaxRate:
		return fmt.Errorf("%w: -calib-max %d (want -calib-start %d to %d)", ErrCalibration, c.MaxRate, c.StartRate, MaxRate)
	case c.MaxSteps < 1 || c.MaxSteps > MaxCalibSteps:
		return fmt.Errorf("%w: -calib-steps %d (want 1 to %d)", ErrCalibration, c.MaxSteps, MaxCalibSteps)
	case c.P99BoundNs < 1:
		return fmt.Errorf("%w: -calib-p99 %dns (want above 0)", ErrCalibration, c.P99BoundNs)
	case c.Retries < 0 || c.Retries > MaxCalibRetries:
		return fmt.Errorf("%w: -calib-retries %d (want 0 to %d)", ErrCalibration, c.Retries, MaxCalibRetries)
	}
	return nil
}

type StepResult struct {
	Rate           int64
	Intended       int64
	Sent           int64
	Late           int64
	CouldNotSend   int64
	OK             int64
	NotOK          int64
	AchievedTenths int64
	P50Ns          int64
	P99Ns          int64
	MaxNs          int64
	Valid          bool
	Reason         string
}

func RateValid(s Snapshot) (bool, string) {
	switch {
	case s.Check() != nil:
		return false, ReasonConservationFail
	case s.Intended == 0 || s.CompletedTotal() == 0:
		return false, ReasonNoReply
	case AchievedTenths(s)*permille < s.TargetRate*tenths*(permille-ValidityPermille):
		return false, ReasonRate
	case (s.Late+s.CouldNotSend)*permille > s.Intended*ValidityPermille:
		return false, ReasonLate
	}
	return true, ReasonValid
}

func EvaluateStep(c CalibrationConfig, s Snapshot) StepResult {
	l := SnapshotLatencies(s.Latency)
	r := StepResult{Rate: s.TargetRate, Intended: s.Intended, Sent: s.Sent, Late: s.Late, CouldNotSend: s.CouldNotSend,
		OK: s.Completed[OutcomeOK], NotOK: s.CompletedTotal() - s.Completed[OutcomeOK], AchievedTenths: AchievedTenths(s),
		P50Ns: l.P50, P99Ns: l.P99, MaxNs: l.Max}
	r.Valid, r.Reason = RateValid(s)
	switch {
	case !r.Valid:
	case r.NotOK*permille > (r.OK+r.NotOK)*ValidityPermille:
		r.Valid, r.Reason = false, ReasonErrors
	case r.P99Ns > c.P99BoundNs:
		r.Valid, r.Reason = false, ReasonP99
	}
	return r
}

func (c CalibrationConfig) Next(steps []StepResult) (int64, bool) {
	if len(steps) == 0 {
		return c.StartRate, true
	}
	last := steps[len(steps)-1]
	if len(steps) >= c.MaxSteps {
		return 0, false
	}
	if !last.Valid {
		if attemptsAt(steps) <= c.Retries {
			return last.Rate, true
		}
		return 0, false
	}
	next := max(last.Rate*c.FactorPermille/permille, last.Rate+1)
	if next > c.MaxRate {
		return 0, false
	}
	return next, true
}

func attemptsAt(steps []StepResult) int {
	n := 0
	for i := len(steps) - 1; i >= 0 && steps[i].Rate == steps[len(steps)-1].Rate; i-- {
		n++
	}
	return n
}

func Capacity(steps []StepResult) int64 {
	var best int64
	for i := 0; i < len(steps); {
		j, ok := i, false
		for ; j < len(steps) && steps[j].Rate == steps[i].Rate; j++ {
			ok = ok || steps[j].Valid
		}
		if !ok {
			break
		}
		best = max(best, steps[i].Rate)
		i = j
	}
	return best
}
