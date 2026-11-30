// Command benchrun drives a benchmark or soak campaign against a dedicated
// Postgres 17 container: it runs calibration, interleaves arms per repetition
// from a recorded seed, gates runs on foreign host CPU, and writes bench.csv.
// It requires MG_BENCH=1 and is normally invoked through scripts/bench.sh.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash/fnv"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nickstrad/mini-gateway/internal/loadgen"
	"github.com/nickstrad/mini-gateway/internal/loadgen/live"
	"github.com/nickstrad/mini-gateway/internal/randdist"
)

const usage = `benchrun drives one benchmark campaign: a Postgres 17 container, a fresh gateway per run,
the load tool, the interleaved order, the host-load gate and the manifest bench.csv.
scripts/bench.sh is the way to run it.

Usage:
  benchrun -out <dir> -gateway <bin> -gwarm <bin> -loadgen <bin> [flags]

Flags:
  -phase pilot|main     pilot: every benchmark's baseline arm against its A/A copy; main: every arm
  -only list            comma-separated benchmark ids (b1,b2h,b2z,b3,b4,b4s,b5)
  -reps N               runs per arm (default 10)
  -seed N               order and plan seed (default 14)
  -scale P              run lengths in percent of the declared ones (default 100)
  -margins-commit c     the commit of the margins file, recorded in every manifest row
  -lock-wait D          how long the caller waited for the machine-wide lock, recorded
  -foreign-avg MC       foreign CPU bound in millicores averaged over a run (default 500)
  -foreign-window MC    foreign CPU bound in millicores over any 10 s window (default 1500)
  -foreign-wait D       how long to wait for the host to be quiet before a run (default 5m)
  -container name       the Postgres container's name (default zgw-c14-bench-pg)
  -phase soak           one gateway for -soak-minutes (default 30) under the load tool, a new tenant
                        window every -soak-segment (default 1m); the manifest has one row per segment

Environment: MG_BENCH=1 is required.
Exit status: 0 the campaign ran, 1 a run or the campaign failed, 2 usage or setup error.
`

const (
	exitOK       = 0
	exitFailed   = 1
	exitSetup    = 2
	benchEnv     = "MG_BENCH"
	windowSecs   = 10
	quietPoll    = 5 * time.Second
	pgSamplePace = 100 * time.Millisecond
	phasePilot   = "pilot"
	phaseMain    = "main"
	phaseSoak    = "soak"
	flagOK       = "ok"
)

type options struct {
	out, gatewayBin, gwarmBin, loadgenBin, phase, only, marginsCommit, container string
	reps                                                                         int
	soakMinutes                                                                  int64
	soakSegment                                                                  time.Duration
	seed, scale, foreignAvg, foreignWindow                                       int64
	lockWait, foreignWait                                                        time.Duration
}

type campaign struct {
	o        options
	id       string
	pg       *pgEnv
	ver      map[string]string
	cpu      *cpuSampler
	man      *manifest
	caps     map[string]calibResult
	defaults map[string]string
	pos      int
	failures int
	log      io.Writer
	ctx      context.Context
}

type calibResult struct {
	id       string
	capacity int64
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func parse(args []string, stderr io.Writer) (options, int) {
	var o options
	fs := flag.NewFlagSet("benchrun", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	fs.StringVar(&o.out, "out", "", "")
	fs.StringVar(&o.gatewayBin, "gateway", "", "")
	fs.StringVar(&o.gwarmBin, "gwarm", "", "")
	fs.StringVar(&o.loadgenBin, "loadgen", "", "")
	fs.StringVar(&o.phase, "phase", phaseMain, "")
	fs.StringVar(&o.only, "only", "", "")
	fs.StringVar(&o.marginsCommit, "margins-commit", "", "")
	fs.StringVar(&o.container, "container", "zgw-c14-bench-pg", "")
	fs.IntVar(&o.reps, "reps", 10, "")
	fs.Int64Var(&o.seed, "seed", 14, "")
	fs.Int64Var(&o.scale, "scale", 100, "")
	fs.Int64Var(&o.foreignAvg, "foreign-avg", 500, "")
	fs.Int64Var(&o.foreignWindow, "foreign-window", 1500, "")
	fs.DurationVar(&o.lockWait, "lock-wait", 0, "")
	fs.DurationVar(&o.foreignWait, "foreign-wait", 5*time.Minute, "")
	fs.Int64Var(&o.soakMinutes, "soak-minutes", 30, "")
	fs.DurationVar(&o.soakSegment, "soak-segment", time.Minute, "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return o, exitOK
		}
		return o, exitSetup
	}
	switch {
	case os.Getenv(benchEnv) != "1":
		fmt.Fprintf(stderr, "benchrun: %s=1 is required\n", benchEnv)
	case fs.NArg() > 0:
		fmt.Fprintf(stderr, "benchrun: unexpected arguments %q\n", fs.Args())
	case o.out == "" || o.gatewayBin == "" || o.gwarmBin == "" || o.loadgenBin == "":
		fmt.Fprint(stderr, "benchrun: -out, -gateway, -gwarm and -loadgen are required\n")
	case o.phase != phasePilot && o.phase != phaseMain && o.phase != phaseSoak:
		fmt.Fprintf(stderr, "benchrun: -phase %q (want pilot, main or soak)\n", o.phase)
	case o.soakMinutes < 1 || o.soakSegment < time.Second:
		fmt.Fprint(stderr, "benchrun: -soak-minutes must be at least 1 and -soak-segment at least 1s\n")
	case o.reps < 1 || o.scale < 1 || o.scale > 1000:
		fmt.Fprint(stderr, "benchrun: -reps must be at least 1 and -scale 1 to 1000\n")
	default:
		if err := knownOnly(o.only); err != nil {
			fmt.Fprintf(stderr, "benchrun: %v\n", err)
			return o, exitSetup
		}
		return o, -1
	}
	return o, exitSetup
}

func knownOnly(only string) error {
	if only == "" {
		return nil
	}
	var ids []string
	for _, b := range benches() {
		ids = append(ids, b.ID)
	}
	for _, id := range strings.Split(only, ",") {
		if !slices.Contains(ids, id) {
			return fmt.Errorf("-only %q: unknown benchmark %q (have %s)", only, id, strings.Join(ids, ","))
		}
	}
	return nil
}

func run(args []string, stdout, stderr io.Writer) int {
	o, code := parse(args, stderr)
	if code >= 0 {
		return code
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	c := &campaign{o: o, id: o.phase + "-" + time.Now().UTC().Format("20060102T150405Z"), caps: map[string]calibResult{}, log: stdout, ctx: ctx}
	if err := c.setup(); err != nil {
		fmt.Fprintf(stderr, "benchrun: setup: %v\n", err)
		c.teardown()
		return exitSetup
	}
	err := c.campaign()
	c.teardown()
	if err != nil {
		fmt.Fprintf(stderr, "benchrun: %v\n", err)
		return exitFailed
	}
	if c.failures > 0 {
		fmt.Fprintf(stderr, "benchrun: %d runs failed to run (listed in bench.csv driver_flags)\n", c.failures)
		return exitFailed
	}
	return exitOK
}

func (c *campaign) setup() error {
	for _, b := range []string{c.o.gatewayBin, c.o.gwarmBin, c.o.loadgenBin} {
		if _, err := os.Stat(b); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Join(c.o.out, "env"), 0o755); err != nil {
		return err
	}
	pg, err := startPostgres(c.o.container, filepath.Join(c.o.out, "env"))
	c.pg = pg
	if err != nil {
		return err
	}
	if c.ver, err = verifiers(tenantRoles); err != nil {
		return err
	}
	if c.defaults, err = resolvedSettings(defaultsConfig(pg, c.ver), c.o.out); err != nil {
		return err
	}
	c.cpu = newSampler(pg.cgroup)
	c.man, err = openManifest(filepath.Join(c.o.out, "bench.csv"))
	if err != nil {
		return err
	}
	env := map[string]any{"campaign": c.id, "phase": c.o.phase, "pg_addr": pg.addr, "pg_settings": pg.settings, "key_type": pg.keyType,
		"seed": c.o.seed, "reps": c.o.reps, "scale_percent": c.o.scale, "foreign_avg_mc": c.o.foreignAvg, "foreign_window_mc": c.o.foreignWindow,
		"margins_commit": c.o.marginsCommit, "lock_wait_ns": c.o.lockWait.Nanoseconds(), "load_at_setup": loadavg(), "cpus": strconv.Itoa(numCPU())}
	_, err = writeJSON(filepath.Join(c.o.out, "campaign.json"), env)
	return err
}

func numCPU() int {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return 0
	}
	return strings.Count(string(b), "processor\t:")
}

func (c *campaign) teardown() {
	if c.cpu != nil {
		c.cpu.close()
	}
	if c.man != nil {
		_ = c.man.close()
	}
	if c.pg != nil {
		if err := c.pg.stop(); err != nil {
			fmt.Fprintf(c.log, "benchrun: %v\n", err)
		}
	}
}

func (c *campaign) selected() []benchSpec {
	var out []benchSpec
	for _, b := range benches() {
		if c.o.only != "" && !slices.Contains(strings.Split(c.o.only, ","), b.ID) {
			continue
		}
		if c.o.phase == phasePilot {
			if !b.Pilot {
				continue
			}
			b = pilotArms(b)
		}
		out = append(out, b)
	}
	return out
}

func pilotArms(b benchSpec) benchSpec {
	for _, a := range b.Arms {
		if a.Baseline {
			b.Arms = []armSpec{a, aa(a)}
			return b
		}
	}
	return b
}

func (c *campaign) campaign() error {
	if c.o.phase == phaseSoak {
		return c.soak()
	}
	sel := c.selected()
	if len(sel) == 0 {
		return errors.New("no benchmark selected")
	}
	if err := c.calibrateAll(sel, "start"); err != nil {
		return err
	}
	for _, b := range sel {
		if err := c.bench(b); err != nil {
			return err
		}
	}
	if c.o.phase == phaseMain {
		return c.calibrateAll(sel, "end")
	}
	return nil
}

func (c *campaign) calibrateAll(sel []benchSpec, when string) error {
	need := map[string]bool{}
	for _, b := range sel {
		if b.Capacity != "" {
			need[b.Capacity] = true
		}
	}
	for _, cs := range calibrations() {
		if !need[cs.ID] {
			continue
		}
		res, err := c.calibrate(cs, when)
		if err != nil {
			return fmt.Errorf("calibration %s at the %s: %w", cs.ID, when, err)
		}
		if when == "start" {
			c.caps[cs.ID] = res
		}
	}
	return nil
}

func (c *campaign) calibrate(cs calibSpec, when string) (calibResult, error) {
	dir := filepath.Join(c.o.out, "calibration")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return calibResult{}, err
	}
	if err := c.waitQuiet(); err != nil {
		return calibResult{}, err
	}
	if err := c.pg.reseed(); err != nil {
		return calibResult{}, err
	}
	arm := armSpec{Name: cs.ID, Kind: kindBinary, Gateway: cs.Gateway, Load: cs.Load}
	cfgPath := filepath.Join(dir, cs.ID+"-"+when+"-gateway.json")
	if _, err := writeJSON(cfgPath, gatewayConfig(c.pg, c.ver, arm, "", "")); err != nil {
		return calibResult{}, err
	}
	g, err := startGateway(c.o.gatewayBin, []string{"-config", cfgPath}, filepath.Join(dir, cs.ID+"-"+when+"-gateway.log"))
	if err != nil {
		return calibResult{}, err
	}
	c.cpu.track("gateway", g.cmd.Process.Pid)
	defer func() {
		_ = g.stop()
		c.cpu.exited("gateway", g.cpuMs)
	}()
	file := filepath.Join(dir, cs.ID+"-"+when+".json")
	args := append(loadArgs(cs.Load, g.addr, 1, c.o.seed), "-calibrate", file, "-calib-start", itoa(cs.Start), "-calib-factor", itoa(cs.Factor),
		"-calib-max", itoa(cs.Max), "-calib-p99", cs.P99.String(), "-calib-step", cs.Step.String(), "-calib-pause", cs.Pause.String(),
		"-calib-steps", strconv.Itoa(cs.MaxSteps), "-calib-condition", "target="+cs.ID, "-calib-condition", "when="+when,
		"-calib-condition", "path=bridge", "-calib-condition", "server=postgres:17 max_connections=200 shared_buffers=32MB",
		"-calib-condition", "gateway=pool 16, shipped defaults otherwise", "-calib-condition", "load="+loadavg())
	cmd := exec.CommandContext(c.ctx, c.o.loadgenBin, args...)
	logf, err := os.Create(filepath.Join(dir, cs.ID+"-"+when+"-loadgen.log"))
	if err != nil {
		return calibResult{}, err
	}
	defer logf.Close()
	cmd.Stdout, cmd.Stderr = logf, logf
	if err := cmd.Start(); err != nil {
		return calibResult{}, err
	}
	c.cpu.track("loadgen", cmd.Process.Pid)
	err = cmd.Wait()
	if ps := cmd.ProcessState; ps != nil {
		c.cpu.exited("loadgen", (ps.UserTime() + ps.SystemTime()).Milliseconds())
	}
	if err != nil {
		return calibResult{}, fmt.Errorf("loadgen -calibrate: %v (log %s)", err, logf.Name())
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return calibResult{}, err
	}
	cal, err := live.DecodeCalibration(b)
	if err != nil {
		return calibResult{}, err
	}
	fmt.Fprintf(c.log, "calibration %s (%s): capacity %d/s over %d steps, stopped by %s, id %s\n", cs.ID, when, cal.Capacity, len(cal.Steps),
		cal.StoppedBy, cal.CalibrationID)
	return calibResult{id: cal.CalibrationID, capacity: cal.Capacity}, nil
}

func (c *campaign) waitQuiet() error {
	deadline := time.Now().Add(c.o.foreignWait)
	waited := false
	for {
		avg, n := c.cpu.recent(windowSecs)
		if n >= windowSecs && avg <= c.o.foreignAvg {
			if waited {
				fmt.Fprintf(c.log, "host quiet again: foreign CPU %d mc over %d s\n", avg, windowSecs)
			}
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("campaign stopped: foreign CPU %d mc over the last %d s stayed above %d mc for %s", avg, windowSecs, c.o.foreignAvg, c.o.foreignWait)
		}
		if n >= windowSecs && !waited {
			fmt.Fprintf(c.log, "waiting for the host: foreign CPU %d mc over %d s is above %d mc\n", avg, windowSecs, c.o.foreignAvg)
			waited = true
		}
		select {
		case <-c.ctx.Done():
			return c.ctx.Err()
		case <-time.After(quietPoll):
		}
	}
}

func (c *campaign) bench(b benchSpec) error {
	h := fnv.New32a()
	_, _ = h.Write([]byte(b.ID))
	orderSeed := c.o.seed*1_000_000 + int64(h.Sum32()%1_000_000)
	r := rand.New(rand.NewPCG(uint64(orderSeed), 14))
	for rep := 0; rep < c.o.reps; rep++ {
		order := r.Perm(len(b.Arms))
		for _, k := range order {
			if err := c.ctx.Err(); err != nil {
				return err
			}
			if err := c.waitQuiet(); err != nil {
				return err
			}
			row := c.runOne(b, b.Arms[k], rep, orderSeed)
			if err := c.man.add(row); err != nil {
				return err
			}
			c.pos++
		}
	}
	return nil
}

func (c *campaign) scaled(d time.Duration) time.Duration {
	return d * time.Duration(c.o.scale) / 100
}

func loadArgs(l loadSpec, addr string, rate, seed int64) []string {
	args := []string{"-addr", addr, "-database", pgDatabase, "-user-prefix", "tenant", "-password", tenantPass, "-tls", l.TLS,
		"-profile", l.Profile, "-conns", strconv.Itoa(l.Conns), "-keys", strconv.Itoa(max(l.Keys, 1)), "-seed", itoa(seed),
		"-late-after", l.LateAfter.String(), "-max-outstanding", strconv.Itoa(l.MaxOutstanding), "-drain", l.Drain.String(), "-quiet"}
	if l.Profile != "noisy" {
		args = append(args, "-tenants", strconv.Itoa(l.Tenants))
	}
	if l.Profile != "noisy" && l.Profile != "storm" {
		args = append(args, "-rate", itoa(rate))
	}
	if l.ReadFrom != "" {
		args = append(args, "-read-from", l.ReadFrom)
	}
	if l.Zipf > 0 {
		args = append(args, "-zipf-exponent", itoa(l.Zipf))
	}
	if l.Noisy != "" {
		args = append(args, "-noisy", l.Noisy)
	}
	if l.SleepFrom != "" {
		args = append(args, "-sleep-from", l.SleepFrom)
	}
	if l.DialAtOnce > 0 {
		args = append(args, "-dial-at-once", strconv.Itoa(l.DialAtOnce))
	}
	return args
}

func expectedPlan(l loadSpec, rate, seed int64, d time.Duration) (loadgen.Plan, error) {
	prof, err := loadgen.ParseProfile(l.Profile)
	if err != nil {
		return loadgen.Plan{}, err
	}
	p := loadgen.Plan{Seed: seed, Rate: rate, DurationNs: int64(d), Tenants: l.Tenants, Keys: int64(max(l.Keys, 1)), Profile: prof, ReadFrom: l.ReadFrom}
	if l.Zipf > 0 {
		if p.Zipf, err = loadgen.NewZipfTable(l.Zipf, randdist.ZipfWeights(l.Zipf, int(p.Keys))); err != nil {
			return p, err
		}
	}
	if l.Noisy != "" {
		loads, err := loadgen.ParseNoisy(l.Noisy)
		if err != nil {
			return p, err
		}
		if p.Noisy, err = loadgen.NewNoisySchedule(loads, l.SleepFrom); err != nil {
			return p, err
		}
		p.Tenants, p.Rate = len(loads), p.Noisy.Total()
	}
	if l.Profile == "storm" {
		p.Storm = loadgen.StormShape{Conns: l.Conns, Cycles: int64(l.StormCycles), PeriodNs: int64(l.StormPeriod)}
		p.DurationNs = p.Storm.Cycles * p.Storm.PeriodNs
		p.Rate = loadgen.StormRate(p.Storm)
	}
	return p, p.Validate()
}

type summary struct {
	Fingerprint string `json:"plan_fingerprint"`
	Exit        int    `json:"exit"`
	RunDir      string `json:"run_dir"`
}

func (c *campaign) runOne(b benchSpec, arm armSpec, rep int, orderSeed int64) map[string]string {
	rel := filepath.Join("runs", b.ID, arm.Name, "r"+strconv.Itoa(rep))
	dir := filepath.Join(c.o.out, rel)
	row := map[string]string{"campaign": c.id, "phase": c.o.phase, "bench": b.ID, "arm": arm.Name, "rep": strconv.Itoa(rep), "pos": strconv.Itoa(c.pos),
		"order_seed": itoa(orderSeed), "kind": arm.Kind, "edit": arm.Edit, "aa_of": arm.AAOf, "baseline": b2s(arm.Baseline), "dir": rel,
		"margins_commit": c.o.marginsCommit, "lock_wait_ns": itoa(c.o.lockWait.Nanoseconds()), "key_type": c.pg.keyType,
		"closed_loop": b2s(b.ClosedLoop), "client_tls": arm.Load.TLS, "load_start": loadavg(), "start_unix_ns": itoa(time.Now().UnixNano())}
	flags := []string{}
	fail := func(f string) {
		flags = append(flags, f)
	}
	defer func() {
		if len(flags) == 0 {
			flags = append(flags, flagOK)
		} else {
			c.failures++
		}
		row["driver_flags"] = strings.Join(flags, ";")
		row["end_unix_ns"] = itoa(time.Now().UnixNano())
		row["load_end"] = loadavg()
		fmt.Fprintf(c.log, "run %d %s/%s rep %d: %s\n", c.pos, b.ID, arm.Name, rep, row["driver_flags"])
	}()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail("mkdir:" + err.Error())
		return row
	}
	l := arm.Load
	if !b.ClosedLoop {
		l.Duration = c.scaled(l.Duration)
	}
	capacity := int64(0)
	if b.Capacity != "" {
		cal := c.caps[b.Capacity]
		capacity = cal.capacity
		row["calibration_id"], row["capacity"] = cal.id, itoa(cal.capacity)
	}
	rate := l.rate(capacity)
	planSeed := c.o.seed*100_000 + int64(rep)
	plan, err := expectedPlan(l, rate, planSeed, l.Duration)
	if err != nil {
		fail("plan:" + err.Error())
		return row
	}
	row["plan_seed"], row["rate_permille"], row["rate"] = itoa(planSeed), itoa(l.RatePermille), itoa(plan.Rate)
	row["conns"], row["tenants"], row["profile"] = strconv.Itoa(l.Conns), strconv.Itoa(plan.Tenants), l.Profile
	row["duration_ns"], row["warmup_ns"], row["after_ns"] = itoa(plan.DurationNs), itoa(int64(c.scaled(b.Warmup))), itoa(int64(b.After))
	row["late_after_ns"], row["plan_fingerprint"] = itoa(int64(l.LateAfter)), plan.Fingerprint()
	if err := c.pg.reseed(); err != nil {
		fail("reseed:" + err.Error())
		return row
	}
	scenario := "bench-" + b.ID
	addr := c.pg.addr
	var g *gateway
	if arm.Kind != kindDirect {
		cfg := gatewayConfig(c.pg, c.ver, arm, filepath.Join(dir, "gw"), scenario)
		set, err := resolvedSettings(cfg, dir)
		if err != nil {
			fail("config:" + err.Error())
			return row
		}
		c.recordSettings(row, set)
		cfgPath := filepath.Join(dir, "gateway.json")
		if _, err := writeJSON(cfgPath, cfg); err != nil {
			fail("config:" + err.Error())
			return row
		}
		bin, args := c.o.gatewayBin, []string{"-config", cfgPath}
		if arm.Kind == kindArm {
			bin, args = c.o.gwarmBin, append(args, "-arm", arm.Edit)
		}
		g, err = startGateway(bin, args, filepath.Join(dir, "gw.log"))
		if err != nil {
			fail("gateway-start:" + err.Error())
			return row
		}
		row["gw_starts"] = "1"
		c.cpu.track("gateway", g.cmd.Process.Pid)
		addr = g.addr
	}
	c.cpu.beginRun()
	base := time.Now()
	sleepCtx(c.ctx, b.Settle)
	pgs := startPGSampler(c.pg, base)
	args := append(loadArgs(l, addr, rate, planSeed), "-duration", time.Duration(plan.DurationNs).String(), "-csv-dir", filepath.Join(dir, "lg"),
		"-scenario", scenario, "-arm", arm.Name, "-run-id", c.id+"/"+b.ID+"/"+arm.Name+"/r"+strconv.Itoa(rep), "-summary-json", filepath.Join(dir, "summary.json"))
	if l.Profile == "storm" {
		args = append(args, "-storm-cycles", strconv.Itoa(l.StormCycles), "-storm-period", l.StormPeriod.String())
	}
	lgStart := time.Now()
	row["lg_start_unix_ns"] = itoa(lgStart.UnixNano())
	row["gw_offset_ns"] = "0"
	if g != nil {
		row["gw_offset_ns"] = itoa(lgStart.Sub(g.started).Nanoseconds())
	}
	lgExit, lgCPU := c.loadgen(args, filepath.Join(dir, "lg.log"))
	row["lg_exit"], row["lg_cpu_ms"] = strconv.Itoa(lgExit), itoa(lgCPU)
	sleepCtx(c.ctx, b.After)
	peak, samples := pgs.stop()
	dbRows := c.dbCounters(peak)
	if g != nil {
		if err := g.stop(); err != nil {
			fail("gateway-stop:" + err.Error())
		}
		c.cpu.exited("gateway", g.cpuMs)
		row["gw_exit"], row["gw_cpu_ms"] = strconv.Itoa(g.exit), itoa(g.cpuMs)
		gwDir, gwID, err := readFirstRunDir(filepath.Join(dir, "gw"))
		if err != nil {
			fail("gateway-csv:" + err.Error())
		} else {
			row["gw_dir"], row["gw_run_id"] = relTo(c.o.out, gwDir), gwID
		}
	}
	cpu := c.cpu.endRun()
	c.recordCPU(row, cpu)
	if err := writeCPU(filepath.Join(dir, "cpu.csv"), base, cpu); err != nil {
		fail("cpu:" + err.Error())
	}
	if err := writeSamples(filepath.Join(dir, "pg.csv"), samples); err != nil {
		fail("pg:" + err.Error())
	}
	if err := writeDB(filepath.Join(dir, "db.csv"), dbRows); err != nil {
		fail("db:" + err.Error())
	}
	lgDir, lgID, err := readFirstRunDir(filepath.Join(dir, "lg"))
	if err != nil {
		fail("loadgen-csv:" + err.Error())
	} else {
		row["lg_dir"], row["lg_run_id"] = relTo(c.o.out, lgDir), lgID
	}
	var s summary
	if b, err := os.ReadFile(filepath.Join(dir, "summary.json")); err != nil || json.Unmarshal(b, &s) != nil {
		fail("summary")
	} else if s.Fingerprint != plan.Fingerprint() {
		fail("plan-fingerprint:" + s.Fingerprint)
	}
	if lgExit != 0 && lgExit != 3 {
		fail("loadgen-exit:" + strconv.Itoa(lgExit))
	}
	return row
}

func relTo(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	return r
}

func (c *campaign) recordSettings(row map[string]string, set map[string]string) {
	row["departures"] = departures(set, c.defaults)
	row["pool"] = set["pool.connections"]
	row["queue_rule"] = set["queue.rule"]
	row["queue_interval"] = set["queue.interval"]
	row["queue_target"] = set["queue.target"]
	row["queue_capacity"] = set["queue.capacity"]
	row["coalesce_mode"] = set["coalesce.mode"]
	row["coalesce_join"] = set["coalesce.join"]
	row["limit_threshold"] = set["limit.threshold"]
	row["limit_floor"] = set["limit.floor"]
	row["retry_mode"] = set["retry.policy"]
	for _, k := range []string{"queue_interval", "queue_target", "limit_threshold"} {
		if d, err := time.ParseDuration(row[k]); err == nil {
			row[k+"_ns"] = itoa(int64(d))
		}
	}
	if row["client_tls"] == "" {
		row["client_tls"] = set["client_tls.mode"]
	}
	keys := make([]string, 0, len(c.pg.settings))
	for k := range c.pg.settings {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, k+"="+c.pg.settings[k])
	}
	row["pg_settings"] = strings.Join(parts, " ")
}

func (c *campaign) recordCPU(row map[string]string, cpu []cpuSample) {
	var sum, steal, worst int64
	for i, x := range cpu {
		sum += x.foreignMc
		steal += x.stealMc
		if i+1 >= windowSecs {
			var w int64
			for _, y := range cpu[i+1-windowSecs : i+1] {
				w += y.foreignMc
			}
			worst = max(worst, w/windowSecs)
		}
	}
	if len(cpu) > 0 {
		sum /= int64(len(cpu))
		steal /= int64(len(cpu))
		if len(cpu) < windowSecs {
			worst = sum
		}
	}
	row["foreign_avg_mc"], row["foreign_max10_mc"], row["foreign_samples"], row["steal_avg_mc"] = itoa(sum), itoa(worst), strconv.Itoa(len(cpu)), itoa(steal)
}

func (c *campaign) loadgen(args []string, logPath string) (int, int64) {
	lf, err := os.Create(logPath)
	if err != nil {
		return -1, 0
	}
	defer lf.Close()
	cmd := exec.CommandContext(c.ctx, c.o.loadgenBin, args...)
	cmd.Stdout, cmd.Stderr = lf, lf
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(lf, err)
		return -1, 0
	}
	c.cpu.track("loadgen", cmd.Process.Pid)
	_ = cmd.Wait()
	var cpuMs int64
	if ps := cmd.ProcessState; ps != nil {
		cpuMs = (ps.UserTime() + ps.SystemTime()).Milliseconds()
	}
	c.cpu.exited("loadgen", cpuMs)
	if cmd.ProcessState == nil {
		return -1, cpuMs
	}
	return cmd.ProcessState.ExitCode(), cpuMs
}

func (c *campaign) dbCounters(peak int64) [][2]string {
	rows := [][2]string{{"backends_peak", itoa(peak)}, {"max_connections", strconv.Itoa(pgMaxConns)}}
	s, err := c.pg.super()
	if err != nil {
		return append(rows, [2]string{"error", err.Error()})
	}
	defer s.close()
	for _, q := range []struct{ key, prefix string }{{"calls_bench_hot", "SELECT v FROM bench_hot"}, {"calls_bench_kv", "SELECT v FROM bench_kv"},
		{"calls_bench_slow", "SELECT v FROM bench_slow"}, {"calls_kv", "SELECT v FROM kv"}, {"calls_sleep", "SELECT pg_sleep"}} {
		n, err := s.calls(q.prefix)
		if err != nil {
			rows = append(rows, [2]string{"error", err.Error()})
			continue
		}
		rows = append(rows, [2]string{q.key, itoa(n)})
	}
	return rows
}

func sleepCtx(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
