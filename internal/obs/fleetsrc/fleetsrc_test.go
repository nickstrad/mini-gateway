package fleetsrc_test

import (
	"testing"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/fleetsrc"
	"github.com/nickstrad/mini-gateway/internal/obs/obstest"
)

func collect(t *testing.T, instance string, s fleetsrc.Snapshot) (obs.InstanceSnapshot, *obs.Registry) {
	t.Helper()
	c := obs.NewCollector(obs.Config{Instance: instance})
	if err := c.Register(fleetsrc.Source(func() fleetsrc.Snapshot { return s })); err != nil {
		t.Fatal(err)
	}
	snap, err := c.Publish()
	if err != nil {
		t.Fatal(err)
	}
	return snap, c.Registry()
}

// TestFleetSourceExportsEveryFieldAndMergesSharesBySum proves fleetsrc exports all
// fleet fields, merges fleet-wide budgets by max and instance shares by sum, and keeps
// Snapshot a plain value struct.
func TestFleetSourceExportsEveryFieldAndMergesSharesBySum(t *testing.T) {
	s := fleetsrc.Snapshot{Instances: 3, BackendConnections: 96, ConnectRate: 30, BackendMax: 120, Reserve: 3, MaxCancels: 16,
		RetryFloor: 30, GateRate: 300, PoolShare: 32, RateShare: 10, RetryFloorShare: 10, GateRateShare: 100}
	var snaps []obs.InstanceSnapshot
	var reg *obs.Registry
	for _, id := range []string{"gw-1", "gw-2", "gw-3"} {
		one, r := collect(t, id, s)
		snaps, reg = append(snaps, one), r
		if v := one.Value(obs.ComponentFleet, "pool_share", obs.Labels{}); v != 32 {
			t.Fatalf("pool_share %d", v)
		}
	}
	merged, err := obs.Merge(reg, "fleet", snaps...)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		m    string
		want int64
	}{{"instances", 3}, {"backend_connections", 96}, {"pool_share", 96}, {"connect_rate_share", 30}, {"gate_rate_share", 300},
		{"retry_floor_share", 30}, {"backend_max_connections", 120}, {"reserve", 3}, {"max_cancels", 16}, {"retry_floor", 30},
		{"gate_rate_per_s", 300}, {"connect_rate_per_s", 30}} {
		if v := merged.Value(obs.ComponentFleet, w.m, obs.Labels{}); v != w.want {
			t.Errorf("merged %s = %d, want %d", w.m, v, w.want)
		}
	}
	obstest.RequirePlain(t, fleetsrc.Snapshot{})
}
