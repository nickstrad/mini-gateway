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
	return runBenchArgs(t, script, nil, env...)
}

func runBenchArgs(t *testing.T, script string, args []string, env ...string) benchRun {
	t.Helper()
	cmd := exec.Command("bash", append([]string{filepath.Join(repo(t), "scripts", script)}, args...)...)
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

// TestBenchUsageAndSetupErrorsExit2 proves bench.sh exits 2 on invalid env vars,
// missing inputs, uncommitted main-phase margins, or extra arguments, and exits 0 on -h.
func TestBenchUsageAndSetupErrorsExit2(t *testing.T) {
	needsGitAndDuckDB(t)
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
	if r := runBenchArgs(t, "bench.sh", []string{"x"}, "BENCH_MARGINS="+m); r.code != 2 || !strings.Contains(r.out, "BENCH_PHASE=") {
		t.Errorf("an argument: exit %d, want 2 and the usage:\n%s", r.code, r.out)
	}
	if r := runBenchArgs(t, "bench.sh", []string{"-h"}, "BENCH_MARGINS="+m); r.code != 0 || !strings.Contains(r.out, "BENCH_PHASE=") {
		t.Errorf("-h: exit %d, want 0 and the usage:\n%s", r.code, r.out)
	}
}

// TestTwoBenchInvocationsSerialiseOnTheLock proves concurrent bench.sh runs
// do not overlap, report who holds the flock, and remove the holder file afterward.
func TestTwoBenchInvocationsSerialiseOnTheLock(t *testing.T) {
	needsGitAndDuckDB(t)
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

// TestSoakUsageErrorsAndFailureDetails proves soak.sh exits 2 on bad settings
// and surfaces failure details and REPLAY lines from either its real-binary or tier S part.
func TestSoakUsageErrorsAndFailureDetails(t *testing.T) {
	needsGitAndDuckDB(t)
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

const declaredMargins = "f74c4623a21092045fd9bcb3070234d9cac70f4a"

func provenanceCampaign(t *testing.T, rows ...string) string {
	t.Helper()
	d := t.TempDir()
	body := "phase,bench,margins_commit,start_unix_ns\n" + strings.Join(rows, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(d, "bench.csv"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return d
}

// TestBenchProvenanceChecksTheMarginsCommitAgainstGit proves bench-provenance.sh
// verifies margins_commit exists in git, matches the file, and precedes the first main run.
func TestBenchProvenanceChecksTheMarginsCommitAgainstGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	duck := filepath.Join(os.Getenv("HOME"), ".local", "bin", "duckdb")
	if _, err := exec.LookPath("duckdb"); err != nil {
		if _, err := os.Stat(duck); err != nil {
			t.Skip("duckdb not installed")
		}
	}
	m := filepath.Join(repo(t), "test", "analysis", "bench", "margins.csv")
	after := "1795979603000000000"
	before := "1795975732000000000"
	for _, c := range []struct {
		name    string
		rows    []string
		margins string
		code    int
		want    string
	}{
		{"declared before the first run", []string{"main,b1," + declaredMargins + "," + after, "main,b4," + declaredMargins + ",1795980000000000000"}, m, 0, "ok   margins commit " + declaredMargins},
		{"declared after the first run", []string{"main,b1," + declaredMargins + "," + before}, m, 1, "follows the campaign's first run"},
		{"not a commit", []string{"main,b1,this-is-not-a-commit," + after}, m, 1, "not a commit of this repository"},
		{"no such commit", []string{"main,b1," + strings.Repeat("0", 40) + "," + after}, m, 1, "not a commit of this repository"},
		{"two commits", []string{"main,b1," + declaredMargins + "," + after, "main,b4," + strings.Repeat("0", 40) + "," + after}, m, 1, "records 2 margins commits"},
		{"no commit", []string{"main,b1,," + after}, m, 1, "not a commit"},
		{"no run start", []string{"main,b1," + declaredMargins + ","}, m, 1, "no run start"},
		{"another file than the declared one", []string{"main,b1," + declaredMargins + "," + after},
			filepath.Join(repo(t), "scripts", "bench-provenance.sh"), 1, "does not hold scripts/bench-provenance.sh"},
		{"no main phase", []string{"soak,soak,testdata," + before}, m, 0, "no main-phase run"},
	} {
		r := runBenchArgs(t, "bench-provenance.sh", []string{provenanceCampaign(t, c.rows...), c.margins})
		if r.code != c.code || !strings.Contains(r.out, c.want) {
			t.Errorf("%s: exit %d, want %d and %q:\n%s", c.name, r.code, c.code, c.want, r.out)
		}
	}
	r := runBenchArgs(t, "bench-provenance.sh", []string{provenanceCampaign(t, "main,b1,"+declaredMargins+","+after, "main,b1,"+declaredMargins+","), m})
	if r.code == 0 {
		t.Error("one missing start timestamp was hidden by the minimum")
	}
	if r := runBenchArgs(t, "bench-provenance.sh", nil); r.code != 2 {
		t.Errorf("no arguments: exit %d, want 2", r.code)
	}
}

// TestArbitrationExternalMargins proves bench-provenance.sh rejects an external
// margins file whose contents differ from the committed margins_commit.
func TestArbitrationExternalMargins(t *testing.T) {
	needsGitAndDuckDB(t)
	m := filepath.Join(t.TempDir(), "margins.csv")
	b, err := os.ReadFile(filepath.Join(repo(t), "test", "analysis", "bench", "margins.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m, []byte(strings.ReplaceAll(string(b), "0.35", "0.99")), 0600); err != nil {
		t.Fatal(err)
	}
	for _, sha := range []string{declaredMargins, "0dbbdcb7e4a448de79067157ff27cc50dddb8050"} {
		r := runBenchArgs(t, "bench-provenance.sh", []string{provenanceCampaign(t, "main,b4,"+sha+",1795979603000000000"), m})
		if r.code == 0 {
			t.Errorf("external tampered margins accepted at %s", sha)
		}
	}
}

// TestArbitrationExternalDeclaredMarginsPass proves bench-provenance.sh accepts
// an external copy whose contents match the committed margins_commit byte for byte.
func TestArbitrationExternalDeclaredMarginsPass(t *testing.T) {
	needsGitAndDuckDB(t)
	m := filepath.Join(t.TempDir(), "margins.csv")
	b, err := os.ReadFile(filepath.Join(repo(t), "test", "analysis", "bench", "margins.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(m, b, 0600); err != nil {
		t.Fatal(err)
	}
	r := runBenchArgs(t, "bench-provenance.sh", []string{provenanceCampaign(t, "main,b4,"+declaredMargins+",1795979603000000000"), m})
	if r.code != 0 {
		t.Fatalf("unchanged external copy rejected: %s", r.out)
	}
}

// needsGitAndDuckDB skips a test of the benchmark scripts on a machine without git or
// DuckDB: bench.sh and soak.sh stop at once without DuckDB, and GitHub's runner has none.
// The landing gate's machine has both and runs these tests.
func needsGitAndDuckDB(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("duckdb"); err != nil {
		if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".local", "bin", "duckdb")); err != nil {
			t.Skip("duckdb not installed")
		}
	}
}
