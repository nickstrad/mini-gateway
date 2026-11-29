package simrun_test

import (
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/fleetsrc"
)

func fleetSettingsRun() error {
	c := obs.NewCollector(obs.Config{Instance: "sim-1"})
	s := fleetsrc.Snapshot{Instances: 3, BackendConnections: 96, ConnectRate: 30, BackendMax: 120, Reserve: 3, MaxCancels: 16,
		RetryFloor: 30, GateRate: 30, PoolShare: 32, RateShare: 10, RetryFloorShare: 10, GateRateShare: 10}
	if err := c.Register(fleetsrc.Source(func() fleetsrc.Snapshot { return s })); err != nil {
		return err
	}
	snap, err := c.Collect()
	if err != nil {
		return err
	}
	baselineFinals = append(baselineFinals, snap)
	return nil
}
