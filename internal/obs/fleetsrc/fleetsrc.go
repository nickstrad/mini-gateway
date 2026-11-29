// Package fleetsrc exports static fleet configuration budgets and per-instance
// shares under the fleet observability component. Fleet-wide settings use high-water
// (merge-by-max) gauges and per-instance shares use merge-by-sum gauges; no runtime
// decision reads these values.
package fleetsrc

import "github.com/nickstrad/mini-gateway/internal/obs"

// Snapshot holds one instance's static fleet budgets and its divided shares.
type Snapshot struct {
	Instances          int64
	BackendConnections int64
	ConnectRate        int64
	BackendMax         int64
	Reserve            int64
	MaxCancels         int64
	RetryFloor         int64
	GateRate           int64
	PoolShare          int64
	RateShare          int64
	RetryFloorShare    int64
	GateRateShare      int64
}

var none = obs.Labels{}

// Metrics returns the metric descriptors for the fleet component.
func Metrics() []obs.MetricDesc {
	return []obs.MetricDesc{
		obs.HighWaterDesc("instances", 0, "fleet.instances: the instance count this instance's budgets were divided by at load."),
		obs.HighWaterDesc("backend_connections", 0, "fleet.backend_connections: the fleet's database connection budget."),
		obs.HighWaterDesc("connect_rate_per_s", 0, "fleet.connect_rate_per_s: the fleet's database connect rate budget."),
		obs.HighWaterDesc("backend_max_connections", 0, "fleet.backend_max_connections: what the database allows."),
		obs.HighWaterDesc("reserve", 0, "Connections kept free under fleet.backend_max_connections for admin sessions."),
		obs.HighWaterDesc("max_cancels", 0, "pool.max_cancels: cancel connections one instance may open outside its pool."),
		obs.HighWaterDesc("retry_floor", 0, "retry.floor: the fleet's retry floor (divided only while retry.policy is on)."),
		obs.HighWaterDesc("gate_rate_per_s", 0, "rate_gate.rate_per_s: the fleet's per-tenant gate rate (0 off)."),
		obs.GaugeDesc("pool_share", 0, "This instance's pool cap; summed over a fleet it stays at or below backend_connections."),
		obs.GaugeDesc("connect_rate_share", 0, "This instance's connect rate per second; summed over a fleet it stays at or below connect_rate_per_s."),
		obs.GaugeDesc("retry_floor_share", 0, "This instance's retry floor in tokens."),
		obs.GaugeDesc("gate_rate_share", 0, "This instance's gate rate per tenant per second (0 off)."),
	}
}

// Map emits all fleet budget and share gauges from s into e.
func Map(s Snapshot, e *obs.Emitter) {
	for _, g := range []struct {
		name string
		v    int64
	}{{"instances", s.Instances}, {"backend_connections", s.BackendConnections}, {"connect_rate_per_s", s.ConnectRate},
		{"backend_max_connections", s.BackendMax}, {"reserve", s.Reserve}, {"max_cancels", s.MaxCancels},
		{"retry_floor", s.RetryFloor}, {"gate_rate_per_s", s.GateRate}, {"pool_share", s.PoolShare},
		{"connect_rate_share", s.RateShare}, {"retry_floor_share", s.RetryFloorShare}, {"gate_rate_share", s.GateRateShare}} {
		e.Gauge(g.name, none, g.v)
	}
}

// Source wraps snap as an observability source for obs.ComponentFleet.
func Source(snap func() Snapshot) obs.Source {
	return obs.NewSource(obs.ComponentFleet, Metrics(), snap, Map)
}
