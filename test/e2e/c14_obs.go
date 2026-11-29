package e2e

import (
	"fmt"
	"time"
)

const (
	ObsScenario     = "tierr-obs-acceptance"
	ObsDownScenario = "tierr-obs-degraded"
	ObsArmDelay     = "gw-obs-delay"
	ObsArmControl   = "gw-obs-control"
	ObsArmQueue     = "gw-obs-queue"
	ObsArmDown      = "gw-obs-down"
	ObsDelay        = 25 * time.Millisecond
)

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

type DegradedBound struct {
	Stop        time.Duration
	RedialDelay time.Duration
	DialPace    time.Duration
	Publish     time.Duration
	Margin      time.Duration
}

func (b DegradedBound) Derived() time.Duration {
	return b.Stop + b.RedialDelay + b.DialPace + b.Publish
}

func (b DegradedBound) Limit() time.Duration { return b.Derived() + b.Margin }

func (b DegradedBound) Check(took time.Duration) error {
	if took > b.Limit() {
		return fmt.Errorf("health said degraded %v after the stop began; the bound is %v (stop %v + redial delay %v + dial pace %v + publish interval %v) + margin %v",
			took, b.Derived(), b.Stop, b.RedialDelay, b.DialPace, b.Publish, b.Margin)
	}
	return nil
}
