package config

import (
	"strconv"

	"github.com/nickstrad/mini-gateway/internal/admission"
)

type Limit struct {
	Floor       int      `json:"floor"`
	Threshold   Duration `json:"threshold"`
	MaxStep     int      `json:"max_step"`
	MinInterval Duration `json:"min_interval"`
}

type RateGate struct {
	RatePerS  int64 `json:"rate_per_s"`
	Burst     int64 `json:"burst"`
	MaxStates int   `json:"max_tenants"`
}

func (f *File) applyLimitDefaults(threshold Duration) {
	if f.Limit.Threshold == 0 {
		f.Limit.Threshold = threshold
	}
	l := f.limit().WithDefaults()
	if f.Limit.Floor == 0 {
		f.Limit.Floor = min(admission.DefaultLimitFloor, max(f.Pool.Connections, 1))
	}
	if f.Limit.MaxStep == 0 {
		f.Limit.MaxStep = l.MaxStep
	}
	if f.Limit.MinInterval == 0 {
		f.Limit.MinInterval = Duration(l.MinInterval)
	}
	if f.RateGate.RatePerS != 0 && f.RateGate.Burst == 0 {
		f.RateGate.Burst = admission.DefaultGateBurst
	}
	if f.RateGate.RatePerS != 0 && f.RateGate.MaxStates == 0 {
		f.RateGate.MaxStates = admission.DefaultGateStates
	}
}

func (f *File) limit() admission.LimitConfig {
	return admission.LimitConfig{Adaptive: true, Floor: f.Limit.Floor, MaxStep: f.Limit.MaxStep, MinInterval: admission.Time(f.Limit.MinInterval)}
}

func (f *File) instances() int64 { return int64(max(f.Fleet.Instances, 1)) }

func (f *File) rateGate() admission.GateConfig {
	rate := f.RateGate.RatePerS
	if rate > 0 {
		rate /= f.instances()
		if rate == 0 {
			rate = -1
		}
	}
	return admission.GateConfig{Rate: rate, Burst: f.RateGate.Burst, MaxStates: f.RateGate.MaxStates}
}

func (f *File) validateRateGate() error {
	r := f.RateGate.RatePerS
	n := f.instances()
	if r > 0 && r < n {
		return bad("rate_gate.rate_per_s", "%d over fleet.instances %d leaves less than 1 per instance", r, n)
	}
	if r > 0 && r/n > admission.MaxGateRate {
		return bad("rate_gate.rate_per_s", "%d over fleet.instances %d is more than %d per instance", r, n, admission.MaxGateRate)
	}
	return nil
}

func (f *File) rateGateWarnings() []string {
	r, n := f.RateGate.RatePerS, f.instances()
	if r <= 0 || r%n == 0 {
		return nil
	}
	return []string{"rate_gate.rate_per_s " + strconv.FormatInt(r, 10) + " leaves a remainder of " + strconv.FormatInt(r%n, 10) +
		" over " + strconv.FormatInt(n, 10) + " instances; each takes " + strconv.FormatInt(r/n, 10)}
}
