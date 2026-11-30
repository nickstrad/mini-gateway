package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/loadgen/live"
	"github.com/nickstrad/mini-gateway/internal/loadgen/loadgentest"
)

// TestThePlanOutputOfSimpleAndErrorsIsByteIdentical proves -plan output for
// simple and errors profiles matches the pre-existing golden files byte for byte.
func TestThePlanOutputOfSimpleAndErrorsIsByteIdentical(t *testing.T) {
	for _, c := range []struct {
		golden string
		args   []string
	}{
		{"plan-simple.golden", []string{"-plan", "20", "-seed", "42", "-profile", "simple", "-rate", "200"}},
		{"plan-errors.golden", []string{"-plan", "20", "-seed", "7", "-profile", "errors", "-tenants", "5", "-keys", "100", "-rate", "1000", "-duration", "3s"}},
	} {
		want, err := os.ReadFile(filepath.Join("testdata", c.golden))
		if err != nil {
			t.Fatal(err)
		}
		code, out, errs := runCmd(t, c.args...)
		if code != exitOK || out != string(want) {
			t.Fatalf("%s: exit %d %s\n got:\n%s\nwant:\n%s", c.golden, code, errs, out, want)
		}
	}
}

// TestTheBenchmarkProfilesPlanFromTheirFlags proves zipf, noisy, and storm plan
// from CLI flags and reject invalid flag combinations with exitUsage.
func TestTheBenchmarkProfilesPlanFromTheirFlags(t *testing.T) {
	code, out, errs := runCmd(t, "-plan", "5", "-seed", "1", "-profile", "zipf", "-zipf-exponent", "1100", "-keys", "200", "-read-from", "bench_kv")
	if code != exitOK || !strings.Contains(out, "zipf s=1.100 over 200 keys") || !strings.Contains(out, "SELECT v FROM bench_kv WHERE k = 'k") {
		t.Fatalf("zipf: %d %s\n%s", code, errs, out)
	}
	code, out, errs = runCmd(t, "-plan", "4", "-seed", "1", "-profile", "noisy", "-noisy", "300:5000,20:0", "-sleep-from", "bench_one")
	if code != exitOK || !strings.Contains(out, "rate 320/s") || !strings.Contains(out, "SELECT pg_sleep(0.005000) FROM bench_one") {
		t.Fatalf("noisy: %d %s\n%s", code, errs, out)
	}
	code, out, errs = runCmd(t, "-plan", "4", "-seed", "1", "-profile", "storm", "-storm-cycles", "5", "-storm-period", "1s", "-conns", "100")
	if code != exitOK || !strings.Contains(out, "500 operations planned") || !strings.Contains(out, "closed loop") {
		t.Fatalf("storm: %d %s\n%s", code, errs, out)
	}
	for _, bad := range [][]string{
		{"-profile", "zipf"}, {"-profile", "zipf", "-zipf-exponent", "9000"}, {"-profile", "noisy"}, {"-profile", "noisy", "-noisy", "x"},
		{"-profile", "noisy", "-noisy", "10:0,10:0", "-tenants", "3"}, {"-profile", "storm"}, {"-profile", "storm", "-storm-cycles", "2"},
		{"-profile", "simple", "-noisy", "10:0"}, {"-read-from", "Kv;"}, {"-calibrate", "x.json", "-calib-factor", "10"},
		{"-calibrate", "x.json", "-calib-step", "0s"}, {"-dial-at-once", "-1"},
	} {
		if code, _, _ := runCmd(t, append([]string{"-plan", "1"}, bad...)...); code != exitUsage && bad[0] != "-calibrate" && bad[0] != "-dial-at-once" {
			t.Errorf("%v: exit %d, want %d", bad, code, exitUsage)
		}
	}
	for _, bad := range [][]string{{"-calibrate", "x.json", "-calib-factor", "10"}, {"-calibrate", "x.json", "-calib-step", "0s"}, {"-dial-at-once", "-1"}} {
		if code, _, _ := runCmd(t, append([]string{"-addr", "127.0.0.1:1", "-password", "p"}, bad...)...); code != exitUsage {
			t.Errorf("%v: exit %d, want %d", bad, code, exitUsage)
		}
	}
}

// TestTheSummaryJSONAndTheRunNamesAreWritten proves -summary-json emits one
// JSON line with per-tenant counts and applies explicit -scenario/-arm/-run-id names.
func TestTheSummaryJSONAndTheRunNamesAreWritten(t *testing.T) {
	f := loadgentest.Start(t, loadgentest.Options{})
	dir := t.TempDir()
	sum := filepath.Join(dir, "summary.json")
	code, out, errs := runCmd(t, "-addr", f.Addr(), "-password", "-", "-rate", "40", "-duration", "500ms", "-conns", "4", "-tenants", "2",
		"-profile", "fan-in", "-seed", "5", "-late-after", "2s", "-csv-dir", dir, "-scenario", "bench-b1", "-arm", "proxy", "-run-id", "bench-b1/proxy/r1",
		"-summary-json", sum, "-quiet")
	if code != exitOK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	b, err := os.ReadFile(sum)
	if err != nil {
		t.Fatal(err)
	}
	var d summaryDoc
	if err := json.Unmarshal(b, &d); err != nil || strings.Count(string(b), "\n") != 1 {
		t.Fatalf("summary %v:\n%s", err, b)
	}
	if d.Seed != 5 || d.Profile != "fan-in" || d.Intended != 20 || d.OK != 20 || d.AchievedTenths != 400 || d.Exit != exitOK ||
		len(d.PerTenant) != 2 || d.PerTenant[0].Name != "t0" || d.PerTenant[0].Intended+d.PerTenant[1].Intended != 20 || d.CheckError != "" ||
		!strings.HasSuffix(d.RunDir, filepath.Join("bench-b1", "proxy", "r1")) || d.Conns != 4 || d.LateAfterNs != 2_000_000_000 {
		t.Fatalf("summary %+v", d)
	}
}

// TestCalibrateWritesAFileWhoseIDMatchesItsContent proves -calibrate writes a
// verifiable calibration file containing recorded extra conditions and capacity.
func TestCalibrateWritesAFileWhoseIDMatchesItsContent(t *testing.T) {
	if testing.Short() {
		t.Skip("calibration steps take seconds")
	}
	f := loadgentest.Start(t, loadgentest.Options{Delay: 5_000_000})
	path := filepath.Join(t.TempDir(), "cal.json")
	code, out, errs := runCmd(t, "-addr", f.Addr(), "-password", "-", "-conns", "1", "-tenants", "1", "-profile", "fan-in", "-seed", "1",
		"-calibrate", path, "-calib-start", "20", "-calib-factor", "2000", "-calib-step", "800ms", "-calib-pause", "50ms", "-calib-p99", "200ms",
		"-calib-condition", "server=fake", "-drain", "300ms", "-quiet")
	if code != exitOK || !strings.Contains(out, "calibration capacity") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errs)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cal, err := live.DecodeCalibration(b)
	if err != nil || cal.Capacity < 20 || cal.Capacity > 200 || cal.Conditions["extra.server"] != "fake" {
		t.Fatalf("calibration %v %+v", err, cal)
	}
}
