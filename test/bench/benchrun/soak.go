package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	soakID        = "soak"
	soakTenants   = 4
	soakOffsets   = tenantRoles - soakTenants + 1
	soakPermille  = 250
	soakAfter     = 15 * time.Second
	soakSettle    = 3 * time.Second
	soakArm       = "segment"
	kindShared    = "binary-shared"
	soakScenario  = "bench-soak"
	soakSegmentDr = 2 * time.Second
	soakPublish   = "5s"
)

func soakBench() benchSpec {
	l := loadSpec{Profile: "fan-in", Conns: 32, Tenants: soakTenants, Keys: benchKeys, RatePermille: soakPermille, LateAfter: 25 * time.Millisecond,
		MaxOutstanding: 64, Drain: soakSegmentDr, TLS: tlsOff}
	// Disable per-label detail and publish every 5 s so a long soak's gateway CSV
	// stays well under the 1 GiB flush cap.
	return benchSpec{ID: soakID, Question: "sizes and process levels of one gateway under steady load with tenants coming and going",
		Arms: []armSpec{{Name: soakArm, Kind: kindShared, Gateway: gw(16, map[string]any{"obs": map[string]any{"detail": false, "publish_interval": soakPublish}}),
			Load: l, Baseline: true}}, Capacity: "calib", After: soakAfter, Settle: soakSettle}
}

func (c *campaign) soak() error {
	b := soakBench()
	if err := c.calibrateAll([]benchSpec{b}, "start"); err != nil {
		return err
	}
	if err := c.waitQuiet(); err != nil {
		return err
	}
	if err := c.pg.reseed(); err != nil {
		return err
	}
	arm := b.Arms[0]
	dir := filepath.Join(c.o.out, "runs", soakID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	cfg := gatewayConfig(c.pg, c.ver, arm, filepath.Join(dir, "gw"), soakScenario)
	set, err := resolvedSettings(cfg, dir)
	if err != nil {
		return err
	}
	cfgPath := filepath.Join(dir, "gateway.json")
	if _, err := writeJSON(cfgPath, cfg); err != nil {
		return err
	}
	g, err := startGateway(c.o.gatewayBin, []string{"-config", cfgPath}, filepath.Join(dir, "gw.log"))
	if err != nil {
		return err
	}
	c.cpu.track("gateway", g.cmd.Process.Pid)
	sleepCtx(c.ctx, b.Settle)
	cal := c.caps[b.Capacity]
	l := arm.Load
	l.Duration = c.o.soakSegment
	rate := l.rate(cal.capacity)
	segments := int(time.Duration(c.o.soakMinutes) * time.Minute / c.o.soakSegment)
	var rows []map[string]string
	for seg := 0; seg < segments && c.ctx.Err() == nil; seg++ {
		rows = append(rows, c.soakSegment(b, arm, l, rate, cal, set, seg, g))
	}
	sleepCtx(c.ctx, b.After)
	stopErr := g.stop()
	c.cpu.exited("gateway", g.cpuMs)
	gwDir, gwID, dirErr := readFirstRunDir(filepath.Join(dir, "gw"))
	for _, row := range rows {
		row["gw_exit"], row["gw_cpu_ms"], row["gw_starts"] = strconv.Itoa(g.exit), itoa(g.cpuMs), "1"
		if dirErr == nil {
			row["gw_dir"], row["gw_run_id"] = relTo(c.o.out, gwDir), gwID
		}
		if stopErr != nil || dirErr != nil {
			row["driver_flags"] += ";gateway:" + fmt.Sprint(stopErr, dirErr)
			c.failures++
		}
		if err := c.man.add(row); err != nil {
			return err
		}
	}
	return nil
}

func (c *campaign) soakSegment(b benchSpec, arm armSpec, l loadSpec, rate int64, cal calibResult, set map[string]string, seg int, g *gateway) map[string]string {
	rel := filepath.Join("runs", soakID, "s"+strconv.Itoa(seg))
	sdir := filepath.Join(c.o.out, rel)
	row := map[string]string{"campaign": c.id, "phase": c.o.phase, "bench": b.ID, "arm": arm.Name, "rep": strconv.Itoa(seg), "pos": strconv.Itoa(c.pos),
		"kind": kindShared, "baseline": "true", "dir": rel, "calibration_id": cal.id, "capacity": itoa(cal.capacity), "rate_permille": itoa(l.RatePermille),
		"rate": itoa(rate), "conns": strconv.Itoa(l.Conns), "tenants": strconv.Itoa(l.Tenants), "profile": l.Profile, "closed_loop": "false",
		"duration_ns": itoa(int64(l.Duration)), "warmup_ns": "0", "after_ns": itoa(int64(b.After)), "late_after_ns": itoa(int64(l.LateAfter)),
		"margins_commit": c.o.marginsCommit, "lock_wait_ns": itoa(c.o.lockWait.Nanoseconds()), "key_type": c.pg.keyType, "client_tls": l.TLS,
		"load_start": loadavg(), "start_unix_ns": itoa(time.Now().UnixNano())}
	c.pos++
	c.recordSettings(row, set)
	flags := []string{}
	if err := os.MkdirAll(sdir, 0o755); err != nil {
		flags = append(flags, "mkdir")
	}
	planSeed := c.o.seed*100_000 + int64(seg)
	// Slide a 4-tenant window across the 8 configured tenant roles each segment
	// so idle tenant queues age out and get evicted during the soak.
	offset := seg % soakOffsets
	plan, err := expectedPlan(l, rate, planSeed, l.Duration)
	if err != nil {
		flags = append(flags, "plan:"+err.Error())
	}
	row["plan_seed"], row["plan_fingerprint"], row["order_seed"] = itoa(planSeed), plan.Fingerprint(), strconv.Itoa(offset)
	c.cpu.beginRun()
	base := time.Now()
	args := append(loadArgs(l, g.addr, rate, planSeed), "-duration", l.Duration.String(), "-csv-dir", filepath.Join(sdir, "lg"), "-scenario", soakScenario,
		"-arm", arm.Name, "-run-id", c.id+"/"+soakID+"/s"+strconv.Itoa(seg), "-summary-json", filepath.Join(sdir, "summary.json"),
		"-tenant-offset", strconv.Itoa(offset))
	row["lg_start_unix_ns"], row["gw_offset_ns"] = itoa(base.UnixNano()), itoa(base.Sub(g.started).Nanoseconds())
	pgs := startPGSampler(c.pg, base)
	lgExit, lgCPU := c.loadgen(args, filepath.Join(sdir, "lg.log"))
	peak, samples := pgs.stop()
	row["lg_exit"], row["lg_cpu_ms"] = strconv.Itoa(lgExit), itoa(lgCPU)
	cpu := c.cpu.endRun()
	c.recordCPU(row, cpu)
	_ = writeCPU(filepath.Join(sdir, "cpu.csv"), base, cpu)
	_ = writeSamples(filepath.Join(sdir, "pg.csv"), samples)
	_ = writeDB(filepath.Join(sdir, "db.csv"), [][2]string{{"backends_peak", itoa(peak)}})
	if lgDir, lgID, err := readFirstRunDir(filepath.Join(sdir, "lg")); err != nil {
		flags = append(flags, "loadgen-csv")
	} else {
		row["lg_dir"], row["lg_run_id"] = relTo(c.o.out, lgDir), lgID
	}
	if lgExit != 0 && lgExit != 3 {
		flags = append(flags, "loadgen-exit:"+strconv.Itoa(lgExit))
	}
	if len(flags) == 0 {
		flags = append(flags, flagOK)
	} else {
		c.failures++
	}
	row["driver_flags"] = joinFlags(flags)
	row["end_unix_ns"], row["load_end"] = itoa(time.Now().UnixNano()), loadavg()
	fmt.Fprintf(c.log, "soak segment %d (tenants %d..%d): %s\n", seg, offset, offset+soakTenants-1, row["driver_flags"])
	return row
}

func joinFlags(f []string) string {
	out := ""
	for i, s := range f {
		if i > 0 {
			out += ";"
		}
		out += s
	}
	return out
}
