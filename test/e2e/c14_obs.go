package e2e

import (
	"fmt"
	"time"
)

// Scenario, arm names, and injected reply delay for the tier R observability acceptance tests.
const (
	ObsScenario     = "tierr-obs-acceptance"
	ObsDownScenario = "tierr-obs-degraded"
	ObsArmDelay     = "gw-obs-delay"
	ObsArmControl   = "gw-obs-control"
	ObsArmQueue     = "gw-obs-queue"
	ObsArmDown      = "gw-obs-down"
	ObsDelay        = 25 * time.Millisecond
)

// ObsArmWant returns the expected Culprit for one observability acceptance arm.
func ObsArmWant(arm string) (Culprit, bool) {
	switch arm {
	case ObsArmDelay:
		return CulpritDatabase, true
	case ObsArmControl:
		return CulpritNone, true
	case ObsArmQueue:
		return CulpritQueue, true
	}
	return "", false
}

// CheckReading verifies that r.Culprit matches the expected answer for arm.
func CheckReading(arm string, r Reading) error {
	want, ok := ObsArmWant(arm)
	if !ok {
		return fmt.Errorf("%s: no expected answer for this arm", arm)
	}
	if r.Culprit != want {
		return fmt.Errorf("%s: the reader named %s, want %s", arm, r, want)
	}
	return nil
}

// DegradedBound sums the code-derived latency components for /healthz to report
// database degraded after docker stop begins, plus an explicit margin.
type DegradedBound struct {
	Stop        time.Duration
	RedialDelay time.Duration
	DialPace    time.Duration
	Publish     time.Duration
	Margin      time.Duration
}

// Derived returns the sum of the measured stop duration, redial delay, one
// dial-rate interval, and one stats publish interval.
func (b DegradedBound) Derived() time.Duration {
	return b.Stop + b.RedialDelay + b.DialPace + b.Publish
}

// Limit returns Derived plus Margin, the inclusive upper bound enforced by Check.
func (b DegradedBound) Limit() time.Duration { return b.Derived() + b.Margin }

// Check returns an error if took exceeds b.Limit().
func (b DegradedBound) Check(took time.Duration) error {
	if took > b.Limit() {
		return fmt.Errorf("health said degraded %v after the stop began; the bound is %v (stop %v + redial delay %v + dial pace %v + publish interval %v) + margin %v",
			took, b.Derived(), b.Stop, b.RedialDelay, b.DialPace, b.Publish, b.Margin)
	}
	return nil
}
