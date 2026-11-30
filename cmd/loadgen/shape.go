package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/nickstrad/mini-gateway/internal/loadgen"
	"github.com/nickstrad/mini-gateway/internal/loadgen/live"
	"github.com/nickstrad/mini-gateway/internal/randdist"
)

type benchFlags struct {
	scenario, arm, runID, summaryJSON, readFrom, noisy, sleepFrom, calibrate string
	zipfMilli, stormCycles, calibStart, calibFactor, calibMax                int64
	calibSteps, dialAtOnce, tenantOffset, calibRetries                       int
	stormPeriod, calibStep, calibP99, calibPause                             time.Duration
	conditions                                                               conditionFlag
	set                                                                      map[string]bool
}

type conditionFlag []string

func (c *conditionFlag) String() string { return strings.Join(*c, ",") }

func (c *conditionFlag) Set(v string) error {
	if !strings.Contains(v, "=") {
		return fmt.Errorf("want key=value, got %q", v)
	}
	*c = append(*c, v)
	return nil
}

func (b *benchFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&b.scenario, "scenario", "", "")
	fs.StringVar(&b.arm, "arm", "", "")
	fs.StringVar(&b.runID, "run-id", "", "")
	fs.StringVar(&b.summaryJSON, "summary-json", "", "")
	fs.StringVar(&b.readFrom, "read-from", "", "")
	fs.StringVar(&b.noisy, "noisy", "", "")
	fs.StringVar(&b.sleepFrom, "sleep-from", "", "")
	fs.StringVar(&b.calibrate, "calibrate", "", "")
	fs.Int64Var(&b.zipfMilli, "zipf-exponent", 0, "")
	fs.Int64Var(&b.stormCycles, "storm-cycles", 0, "")
	fs.DurationVar(&b.stormPeriod, "storm-period", 0, "")
	fs.Int64Var(&b.calibStart, "calib-start", 50, "")
	fs.Int64Var(&b.calibFactor, "calib-factor", loadgen.DefaultCalibFactor, "")
	fs.Int64Var(&b.calibMax, "calib-max", loadgen.MaxRate, "")
	fs.IntVar(&b.calibSteps, "calib-steps", loadgen.DefaultCalibSteps, "")
	fs.IntVar(&b.dialAtOnce, "dial-at-once", 0, "")
	fs.IntVar(&b.calibRetries, "calib-retries", loadgen.DefaultCalibRetries, "")
	fs.IntVar(&b.tenantOffset, "tenant-offset", 0, "")
	fs.DurationVar(&b.calibStep, "calib-step", 5*time.Second, "")
	fs.DurationVar(&b.calibP99, "calib-p99", 100*time.Millisecond, "")
	fs.DurationVar(&b.calibPause, "calib-pause", live.DefaultCalibPause, "")
	fs.Var(&b.conditions, "calib-condition", "")
}

func (b *benchFlags) visit(fs *flag.FlagSet) {
	b.set = map[string]bool{}
	fs.Visit(func(fl *flag.Flag) { b.set[fl.Name] = true })
}

func (b *benchFlags) shape(f *flags, p *loadgen.Plan) error {
	p.ReadFrom = b.readFrom
	if b.set["zipf-exponent"] || p.Profile == loadgen.ProfileZipf {
		if p.Keys > loadgen.MaxZipfKeys || p.Keys < 1 {
			return fmt.Errorf("%w: -keys %d with -zipf-exponent (want 1 to %d)", loadgen.ErrPlan, p.Keys, loadgen.MaxZipfKeys)
		}
		if b.zipfMilli < loadgen.MinZipfMilli || b.zipfMilli > loadgen.MaxZipfMilli {
			return fmt.Errorf("%w: -zipf-exponent %d thousandths (want %d to %d)", loadgen.ErrPlan, b.zipfMilli, loadgen.MinZipfMilli, loadgen.MaxZipfMilli)
		}
		z, err := loadgen.NewZipfTable(b.zipfMilli, randdist.ZipfWeights(b.zipfMilli, int(p.Keys)))
		if err != nil {
			return err
		}
		p.Zipf = z
	}
	if b.noisy != "" || p.Profile == loadgen.ProfileNoisy {
		loads, err := loadgen.ParseNoisy(b.noisy)
		if err != nil {
			return err
		}
		n, err := loadgen.NewNoisySchedule(loads, b.sleepFrom)
		if err != nil {
			return err
		}
		p.Noisy = n
		// Derive -tenants and -rate from -noisy unless the caller set them explicitly,
		// so explicit mismatches still fail Plan.Validate instead of being silently overwritten.
		if !b.set["tenants"] {
			p.Tenants, f.tenants = len(loads), len(loads)
		}
		if !b.set["rate"] {
			p.Rate, f.rate = n.Total(), n.Total()
		}
	}
	if b.set["storm-cycles"] || b.set["storm-period"] || p.Profile == loadgen.ProfileStorm {
		p.Storm = loadgen.StormShape{Conns: f.conns, Cycles: b.stormCycles, PeriodNs: int64(b.stormPeriod)}
		if !b.set["duration"] {
			p.DurationNs = b.stormCycles * int64(b.stormPeriod)
			f.duration = time.Duration(p.DurationNs)
		}
		if !b.set["rate"] {
			p.Rate = loadgen.StormRate(p.Storm)
			f.rate = p.Rate
		}
	}
	return nil
}

func (b *benchFlags) calibration() loadgen.CalibrationConfig {
	return loadgen.CalibrationConfig{StartRate: b.calibStart, FactorPermille: b.calibFactor, MaxRate: b.calibMax, MaxSteps: b.calibSteps,
		P99BoundNs: int64(b.calibP99), Retries: b.calibRetries}
}

func (b *benchFlags) conditionMap() map[string]string {
	m := map[string]string{}
	for _, kv := range b.conditions {
		k, v, _ := strings.Cut(kv, "=")
		m[k] = v
	}
	return m
}

func (b *benchFlags) validateCalibration() error {
	if b.calibrate == "" {
		return nil
	}
	if err := b.calibration().Validate(); err != nil {
		return err
	}
	if b.calibStep <= 0 || b.calibPause < 0 {
		return errors.New("-calib-step must be above 0 and -calib-pause must not be negative")
	}
	return nil
}

func runCalibration(ctx context.Context, b *benchFlags, o live.Options, stdout, stderr io.Writer) int {
	cal, err := live.Calibrate(ctx, live.CalibrateOptions{Run: o, Config: b.calibration(), StepDuration: b.calibStep, Pause: b.calibPause,
		Conditions: b.conditionMap()})
	if err != nil {
		fmt.Fprintf(stderr, "loadgen: calibration: %v\n", err)
		return exitRuntime
	}
	body, err := cal.Encode()
	if err != nil {
		fmt.Fprintf(stderr, "loadgen: calibration: %v\n", err)
		return exitRuntime
	}
	if err := os.WriteFile(b.calibrate, append(body, '\n'), 0o644); err != nil {
		fmt.Fprintf(stderr, "loadgen: calibration: %v\n", err)
		return exitRuntime
	}
	fmt.Fprintf(stdout, "loadgen: calibration capacity %d/s over %d steps (stopped by %s), written to %s\n", cal.Capacity, len(cal.Steps), cal.StoppedBy, b.calibrate)
	if cal.Capacity == 0 {
		fmt.Fprintln(stderr, "loadgen: calibration found no valid step")
		return exitRuntime
	}
	return exitOK
}

type tenantSummary struct {
	Name         string `json:"name"`
	Intended     int64  `json:"intended"`
	Sent         int64  `json:"sent"`
	CouldNotSend int64  `json:"could_not_send"`
	OK           int64  `json:"ok"`
	DBError      int64  `json:"db_error"`
	Refused      int64  `json:"refused"`
	Lost         int64  `json:"lost"`
	P50Ns        int64  `json:"p50_ns"`
	P99Ns        int64  `json:"p99_ns"`
}

type summaryDoc struct {
	Seed           int64           `json:"seed"`
	Profile        string          `json:"profile"`
	ClosedLoop     bool            `json:"closed_loop"`
	Fingerprint    string          `json:"plan_fingerprint"`
	Rate           int64           `json:"rate"`
	DurationNs     int64           `json:"duration_ns"`
	Conns          int             `json:"conns"`
	Tenants        int             `json:"tenants"`
	Keys           int64           `json:"keys"`
	LateAfterNs    int64           `json:"late_after_ns"`
	Planned        int64           `json:"planned"`
	Intended       int64           `json:"intended"`
	Sent           int64           `json:"sent"`
	Late           int64           `json:"late"`
	CouldNotSend   int64           `json:"could_not_send"`
	InFlight       int64           `json:"in_flight"`
	OK             int64           `json:"ok"`
	DBError        int64           `json:"db_error"`
	Refused        int64           `json:"refused"`
	Lost           int64           `json:"lost"`
	ConnectFails   int64           `json:"connect_failures"`
	Cycles         int64           `json:"cycles"`
	AchievedTenths int64           `json:"achieved_tenths"`
	P50Ns          int64           `json:"p50_ns"`
	P99Ns          int64           `json:"p99_ns"`
	MaxNs          int64           `json:"max_ns"`
	FromSendP50Ns  int64           `json:"from_send_p50_ns"`
	FromSendP99Ns  int64           `json:"from_send_p99_ns"`
	Shortfall      bool            `json:"shortfall"`
	CheckError     string          `json:"check_error"`
	RunError       string          `json:"run_error"`
	FlushErrors    int64           `json:"flush_errors"`
	RunDir         string          `json:"run_dir"`
	ElapsedNs      int64           `json:"elapsed_ns"`
	Exit           int             `json:"exit"`
	KeysUsed       int64           `json:"keys_used,omitempty"`
	HottestPPM     int64           `json:"hottest_key_ppm,omitempty"`
	Top10PPM       int64           `json:"top10_keys_ppm,omitempty"`
	PerTenant      []tenantSummary `json:"tenants_detail"`
}

func writeSummary(path string, f *flags, plan loadgen.Plan, res live.Result, runErr error, code int) error {
	s := res.Snapshot
	l, fs := loadgen.SnapshotLatencies(s.Latency), loadgen.SnapshotLatencies(s.LatencyFromSend)
	d := summaryDoc{Seed: plan.Seed, Profile: plan.Profile.String(), ClosedLoop: plan.Profile.ClosedLoop(), Fingerprint: plan.Fingerprint(),
		Rate: plan.Rate, DurationNs: plan.DurationNs, Conns: f.conns, Tenants: plan.Tenants, Keys: plan.Keys, LateAfterNs: int64(f.lateAfter),
		Planned: s.Planned, Intended: s.Intended, Sent: s.Sent, Late: s.Late, CouldNotSend: s.CouldNotSend, InFlight: s.InFlight,
		OK: s.Completed[loadgen.OutcomeOK], DBError: s.Completed[loadgen.OutcomeDBError], Refused: s.Completed[loadgen.OutcomeRefused],
		Lost: s.Completed[loadgen.OutcomeLost], ConnectFails: s.ConnectFailures, Cycles: s.Cycles, AchievedTenths: loadgen.AchievedTenths(s),
		P50Ns: l.P50, P99Ns: l.P99, MaxNs: l.Max, FromSendP50Ns: fs.P50, FromSendP99Ns: fs.P99, Shortfall: s.Shortfall(),
		FlushErrors: res.FlushErrs, RunDir: res.RunDir, ElapsedNs: int64(res.Elapsed), Exit: code, PerTenant: []tenantSummary{}}
	if err := s.Check(); err != nil {
		d.CheckError = err.Error()
	}
	if runErr != nil {
		d.RunError = runErr.Error()
	}
	if plan.Zipf != nil {
		ks := plan.KeyShape()
		d.KeysUsed, d.HottestPPM, d.Top10PPM = ks.KeysUsed, ks.HottestPPM(), ks.Top10PPM()
	}
	for _, t := range s.Tenants {
		tl := loadgen.SnapshotLatencies(t.Latency)
		d.PerTenant = append(d.PerTenant, tenantSummary{Name: t.Name, Intended: t.Intended, Sent: t.Sent, CouldNotSend: t.CouldNotSend,
			OK: t.Completed[loadgen.OutcomeOK], DBError: t.Completed[loadgen.OutcomeDBError], Refused: t.Completed[loadgen.OutcomeRefused],
			Lost: t.Completed[loadgen.OutcomeLost], P50Ns: tl.P50, P99Ns: tl.P99})
	}
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func printShape(plan loadgen.Plan, stdout io.Writer) {
	if plan.Zipf != nil {
		ks := plan.KeyShape()
		fmt.Fprintf(stdout, "zipf s=%d.%03d over %d keys, %d operations: hottest key %s (%d ppm), top 10 keys %d ppm, %d keys used\n",
			plan.Zipf.Exponent()/1000, plan.Zipf.Exponent()%1000, plan.Keys, ks.Ops, loadgen.KeyName(ks.HottestKey), ks.HottestPPM(), ks.Top10PPM(), ks.KeysUsed)
	}
	if plan.Noisy != nil {
		fmt.Fprintf(stdout, "noisy tenants (rate:sleep-microseconds): %s\n", plan.Noisy)
	}
	if plan.Profile.ClosedLoop() {
		fmt.Fprintf(stdout, "storm: closed loop, %d connections reconnect together %d times, one cycle every %s\n", plan.Storm.Conns, plan.Storm.Cycles,
			loadgen.FormatNs(plan.Storm.PeriodNs))
	}
}
