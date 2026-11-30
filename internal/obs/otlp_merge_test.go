package obs_test

import (
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
)

// TestTheOTLPIntervalAndLatencyMergeByMaxAcrossAFleet proves that fleet merge
// takes the maximum of obs.otlp_interval and obs.otlp_push_latency_last rather
// than summing them across instances.
func TestTheOTLPIntervalAndLatencyMergeByMaxAcrossAFleet(t *testing.T) {
	reg := new(obs.Registry)
	if err := reg.Declare(obs.ComponentObs, obs.SelfMetrics()...); err != nil {
		t.Fatal(err)
	}
	var snaps []obs.InstanceSnapshot
	for i, latency := range []int64{3, 7, 5} {
		snaps = append(snaps, obs.InstanceSnapshot{Instance: string(rune('a' + i)), Points: []obs.Point{
			{Component: obs.ComponentObs, Metric: obs.MetricOTLPInterval, Kind: obs.KindGauge, Value: int64(time.Second)},
			{Component: obs.ComponentObs, Metric: obs.MetricOTLPLastLatency, Kind: obs.KindGauge, Value: latency},
		}})
	}
	m, err := obs.Merge(reg, "fleet", snaps...)
	if err != nil {
		t.Fatal(err)
	}
	if iv := m.Value(obs.ComponentObs, obs.MetricOTLPInterval, obs.Labels{}); iv != int64(time.Second) {
		t.Fatalf("fleet interval %d, want one interval (max), not the sum", iv)
	}
	if l := m.Value(obs.ComponentObs, obs.MetricOTLPLastLatency, obs.Labels{}); l != 7 {
		t.Fatalf("fleet last latency %d, want the max 7", l)
	}
}
