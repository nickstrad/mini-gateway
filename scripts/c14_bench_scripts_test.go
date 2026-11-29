package scripts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type benchRun struct {
	out  string
	code int
}

func repo(t *testing.T) string {
	t.Helper()
	r, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func runBench(t *testing.T, script string, env ...string) benchRun {
	t.Helper()
	cmd := exec.Command("bash", filepath.Join(repo(t), "scripts", script))
	cmd.Env = append(cleanBenchEnv(), env...)
	b, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		code = ee.ExitCode()
	}
	return benchRun{out: string(b), code: code}
}

func cleanBenchEnv() []string {
	var out []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "BENCH_") || strings.HasPrefix(kv, "SOAK_") || strings.HasPrefix(kv, "VERBOSE=") || strings.HasPrefix(kv, "RUN_DIR=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func stub(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/bash\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func margins(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "margins.csv")
	if err := os.WriteFile(p, []byte("bench,metric,baseline_arm,aa_arm,candidate_arm,direction,margin_ratio,min_valid_runs,window_ns,foreign_avg_mc,foreign_window_mc,claim\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBenchUsageAndSetupErrorsExit2(t *testing.T) {
	m := margins(t)
	docker := stub(t, "docker", "exit 0")
	lock := filepath.Join(t.TempDir(), "lock")
	for _, c := range []struct {
		name string
		env  []string
		want string
	}{
		{"phase", []string{"BENCH_PHASE=later", "BENCH_MARGINS=" + m}, "BENCH_PHASE"},
		{"reps", []string{"BENCH_REPS=0", "BENCH_MARGINS=" + m}, "BENCH_REPS"},
		{"scale", []string{"BENCH_SCALE=x", "BENCH_MARGINS=" + m}, "BENCH_SCALE"},
		{"only", []string{"BENCH_ONLY=b1;b2", "BENCH_MARGINS=" + m}, "BENCH_ONLY"},
		{"soak minutes", []string{"BENCH_SOAK_MINUTES=0", "BENCH_MARGINS=" + m}, "BENCH_SOAK_MINUTES"},
		{"margins missing", []string{"BENCH_MARGINS=/nonexistent/margins.csv"}, "margins file"},
		{"report without manifest", []string{"BENCH_MARGINS=" + m, "BENCH_REPORT=" + t.TempDir()}, "no bench.csv"},
		{"docker missing", []string{"BENCH_MARGINS=" + m, "BENCH_DOCKER=/nonexistent/docker", "BENCH_LOCK=" + lock}, "docker"},
		{"main with an uncommitted margins file", []string{"BENCH_MARGINS=" + m, "BENCH_DOCKER=" + docker, "BENCH_LOCK=" + lock,
			"RUN_DIR=" + t.TempDir()}, "committed"},
	} {
		r := runBench(t, "bench.sh", c.env...)
		if r.code != 2 || !strings.Contains(r.out, c.want) {
			t.Errorf("%s: exit %d, want 2 and %q:\n%s", c.name, r.code, c.want, r.out)
		}
	}
	if r := runBench(t, "bench.sh", "BENCH_MARGINS="+m, "x"); r.code != 2 {
		t.Errorf("an argument: exit %d", r.code)
	}
}

func TestTwoBenchInvocationsSerialiseOnTheLock(t *testing.T) {
	m := margins(t)
	docker := stub(t, "docker", "exit 0")
	lock := filepath.Join(t.TempDir(), "lock")
	times := filepath.Join(t.TempDir(), "times")
	runner := stub(t, "runner", `echo "start $(date +%s%N)" >>`+times+`; sleep 1; echo "end $(date +%s%N)" >>`+times+`; exit 1`)
	var wg sync.WaitGroup
	res := make([]benchRun, 2)
	for i := range res {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i == 1 {
				time.Sleep(300 * time.Millisecond)
			}
			res[i] = runBench(t, "bench.sh", "BENCH_PHASE=pilot", "BENCH_MARGINS="+m, "BENCH_DOCKER="+docker, "BENCH_LOCK="+lock,
				"BENCH_RUNNER="+runner, "RUN_DIR="+t.TempDir())
		}()
	}
	wg.Wait()
	b, err := os.ReadFile(times)
	if err != nil {
		t.Fatal(err)
	}
	var marks []int64
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		f := strings.Fields(l)
		v, _ := strconv.ParseInt(f[1], 10, 64)
		marks = append(marks, v)
	}
	if len(marks) != 4 || !strings.HasPrefix(string(b), "start") || marks[1] > marks[2] {
		t.Fatalf("the two campaigns overlapped:\n%s", b)
	}
	if !strings.Contains(res[1].out, "waiting for the benchmark lock") || !strings.Contains(res[1].out, "held by: pid") {
		t.Fatalf("the second invocation did not say it waited and for whom:\n%s", res[1].out)
	}
	for i, r := range res {
		if r.code != 1 || !strings.Contains(r.out, "the campaign runner exited 1") {
			t.Fatalf("run %d: exit %d:\n%s", i, r.code, r.out)
		}
	}
	if _, err := os.Stat(lock + ".holder"); !os.IsNotExist(err) {
		t.Fatalf("the holder file stayed after both runs: %v", err)
	}
}

func TestSoakUsageErrorsAndFailureDetails(t *testing.T) {
	for _, env := range [][]string{{"SOAK_MINUTES=0"}, {"SOAK_MINUTES=x"}, {"SOAK_SEGMENT=5"}, {"SOAK_GO=/nonexistent/go"}} {
		if r := runBench(t, "soak.sh", env...); r.code != 2 {
			t.Errorf("%v: exit %d, want 2:\n%s", env, r.code, r.out)
		}
	}
	m := margins(t)
	docker := stub(t, "docker", "exit 0")
	runner := stub(t, "runner", `echo "segment failed: planted"; exit 1`)
	goPass := stub(t, "go", `echo "--- PASS: TestSoakFleetSteadyStateLong (634.00s)"; echo PASS`)
	goFail := stub(t, "go", `echo "--- FAIL: TestSoakFleetSteadyStateLong (634.00s)"; echo "    c13_steady.go:77: clients connected: 1, 2, 9 at the three points"; echo "REPLAY: go test -run X -seed 3"; exit 1`)
	common := []string{"BENCH_MARGINS=" + m, "BENCH_DOCKER=" + docker, "BENCH_LOCK=" + filepath.Join(t.TempDir(), "lock"), "BENCH_RUNNER=" + runner,
		"SOAK_MINUTES=1"}
	r := runBench(t, "soak.sh", append(common, "SOAK_GO="+goPass, "RUN_DIR="+t.TempDir())...)
	if r.code != 1 || !strings.Contains(r.out, "part 1 failed") || !strings.Contains(r.out, "segment failed: planted") ||
		!strings.Contains(r.out, "ok   TestSoakFleetSteadyStateLong") {
		t.Fatalf("a failed real-binary part: exit %d:\n%s", r.code, r.out)
	}
	r = runBench(t, "soak.sh", append(common, "SOAK_GO="+goFail, "RUN_DIR="+t.TempDir())...)
	if r.code != 1 || !strings.Contains(r.out, "FAIL TestSoakFleetSteadyStateLong") || !strings.Contains(r.out, "REPLAY: go test -run X -seed 3") ||
		!strings.Contains(r.out, "clients connected: 1, 2, 9") {
		t.Fatalf("a failed tier S part: exit %d:\n%s", r.code, r.out)
	}
}
