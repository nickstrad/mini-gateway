package config

import (
	"strconv"
	"strings"

	"github.com/nickstrad/mini-gateway/internal/obs/fleetsrc"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

func (f *File) deriveFleetBudget() {
	if f.Fleet.BackendConnections != 0 || f.Fleet.Instances < 1 {
		return
	}
	p, n := f.Pool.Connections, f.Fleet.Instances
	if p < 1 || p > proxy.MaxConnections || n > proxy.MaxConnections {
		f.res.budgetUnset = true
		return
	}
	f.Fleet.BackendConnections = p * n
}

func (f *File) drainWarnings() []string {
	var out []string
	for _, err := range f.poolTimeouts().DrainNestingErrors() {
		msg := err.Error()
		if i := strings.Index(msg, ": "); i >= 0 {
			msg = msg[i+2:]
		}
		out = append(out, msg+": a drain cuts what still waits at its bound")
	}
	return out
}

func (f *File) fleetWarnings() []string {
	var out []string
	if w := f.unusedBudgetWarning(); w != "" {
		out = append(out, w)
	}
	if w := f.cancelReserveWarning(); w != "" {
		out = append(out, w)
	}
	return append(out, f.drainWarnings()...)
}

func (f *File) unusedBudgetWarning() string {
	fl := f.Fleet
	if fl.Instances < 1 || fl.BackendConnections < fl.Instances {
		return ""
	}
	share := fl.BackendConnections / fl.Instances
	if f.Pool.Connections >= share {
		return ""
	}
	used := int64(f.Pool.Connections) * int64(fl.Instances)
	return "pool.connections " + itoa(f.Pool.Connections) + " is below the per-instance share " + itoa(share) +
		" of fleet.backend_connections " + itoa(fl.BackendConnections) + " over " + itoa(fl.Instances) +
		" instances; the fleet opens at most " + strconv.FormatInt(used, 10) + " and leaves " +
		strconv.FormatInt(int64(fl.BackendConnections)-used, 10) + " unused"
}

func (f *File) cancelReserveWarning() string {
	fl := f.Fleet
	n, cancels := int64(fl.Instances), int64(f.Pool.MaxCancels)
	if n < 1 || cancels < 1 {
		return ""
	}
	room := int64(fl.BackendMaxConnections) - int64(fl.BackendConnections) - BackendReserve
	if room >= n*cancels {
		return ""
	}
	fit := "no value of pool.max_cancels fits; lower fleet.backend_connections or raise fleet.backend_max_connections"
	if room >= n {
		fit = "the largest pool.max_cancels that fits is " + strconv.FormatInt(room/n, 10)
	}
	return "fleet.backend_connections " + itoa(fl.BackendConnections) + " + fleet.instances " + itoa(fl.Instances) +
		" x pool.max_cancels " + itoa(f.Pool.MaxCancels) + " + the reserve " + itoa(BackendReserve) + " is " +
		strconv.FormatInt(int64(fl.BackendConnections)+n*cancels+BackendReserve, 10) +
		", more than fleet.backend_max_connections " + itoa(fl.BackendMaxConnections) +
		": cancel connections open outside the pool could be refused by the database; " + fit
}

func itoa(v int) string { return strconv.Itoa(v) }

func (f *File) FleetSnapshot() fleetsrc.Snapshot {
	g := f.rateGate()
	return fleetsrc.Snapshot{Instances: int64(f.Fleet.Instances), BackendConnections: int64(f.Fleet.BackendConnections),
		ConnectRate: int64(f.Fleet.ConnectRatePerS), BackendMax: int64(f.Fleet.BackendMaxConnections), Reserve: BackendReserve,
		MaxCancels: int64(f.Pool.MaxCancels), RetryFloor: f.Retry.Floor, GateRate: f.RateGate.RatePerS,
		PoolShare: int64(f.Pool.Connections), RateShare: int64(f.ratePerInstance()), RetryFloorShare: f.retryCore().FloorTokens,
		GateRateShare: g.Rate}
}
