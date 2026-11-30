package scripts_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func outputLines(out string) []string {
	return strings.Split(strings.TrimRight(out, "\n"), "\n")
}

func hasLine(out, want string) bool {
	for _, l := range outputLines(out) {
		if l == want {
			return true
		}
	}
	return false
}

func blockAfter(t *testing.T, out, header string) []string {
	t.Helper()
	lines := outputLines(out)
	for i, l := range lines {
		if l != header {
			continue
		}
		var b []string
		for _, x := range lines[i+1:] {
			if !strings.HasPrefix(x, "    ") {
				break
			}
			b = append(b, x)
		}
		return b
	}
	t.Fatalf("no line %q in:\n%s", header, out)
	return nil
}

func stubCalls(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return outputLines(string(b))
}

func racePackages(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "tools", "lint-rules", "race-packages.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var pkgs []string
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			pkgs = append(pkgs, l)
		}
	}
	if len(pkgs) == 0 {
		t.Fatal("race-packages.txt lists no package")
	}
	return pkgs
}

func raceGreenLog() string {
	return pkgLine("ok  ", "internal/obs/csvflush", "1.234s") +
		"?   \t" + mod + "/internal/shell/shelltest\t[no test files]\n" +
		pkgLine("ok  ", "internal/shell", "9.876s")
}

func raceFailLog() string {
	return "--- FAIL: TestMailboxBound (0.01s)\n" +
		"    mailbox_test.go:41: queued 9, want at most 8\n" +
		"--- FAIL: TestMailboxBound (0.02s)\n" +
		"    mailbox_test.go:41: queued 9, want at most 8\n" +
		"    testing.go:1617: race detected during execution of test\n" +
		"FAIL\n" + pkgLine("FAIL", "internal/shell", "9.876s") +
		pkgLine("ok  ", "internal/config", "0.500s") +
		"FAIL\n"
}

// TestRaceLongUsageAndSetupErrorsExit2 proves race-long.sh exits 2 without
// invoking go on invalid env vars, missing binaries, or unknown args, and 0 on -h.
func TestRaceLongUsageAndSetupErrorsExit2(t *testing.T) {
	cases := []struct {
		name string
		args []string
		env  []string
		want string
	}{
		{"count zero", nil, []string{"RACE_COUNT=0"}, "RACE_COUNT must be a positive whole number, got '0'"},
		{"count word", nil, []string{"RACE_COUNT=many"}, "RACE_COUNT must be a positive whole number, got 'many'"},
		{"count negative", nil, []string{"RACE_COUNT=-3"}, "RACE_COUNT must be a positive whole number, got '-3'"},
		{"timeout without unit", nil, []string{"RACE_TIMEOUT=90"}, "RACE_TIMEOUT must be a whole number of s, m or h, got '90'"},
		{"go missing", nil, []string{"RACE_GO=/nonexistent/go"}, "/nonexistent/go is not on PATH"},
		{"report unwritable", nil, []string{"RACE_REPORT=/nonexistent/dir/race.tsv"}, "cannot write RACE_REPORT /nonexistent/dir/race.tsv"},
		{"unknown argument", []string{"-count"}, nil, "unknown argument -count"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			r := runScriptArgs(t, "race-long.sh", c.args, raceGreenLog(), 0, append([]string{"STUB_ARGS=" + calls}, c.env...)...)
			if r.code != 2 || !strings.Contains(r.out, "race-long.sh: "+c.want) {
				t.Fatalf("exit %d, want 2 with %q:\n%s", r.code, c.want, r.out)
			}
			if got := stubCalls(t, calls); got != nil {
				t.Fatalf("go was run after a setup error: %q", got)
			}
		})
	}
	r := runScriptArgs(t, "race-long.sh", []string{"-h"}, raceGreenLog(), 0)
	if r.code != 0 || !strings.Contains(r.out, "Usage: scripts/race-long.sh") || !strings.Contains(r.out, "Exit status:") {
		t.Fatalf("-h: exit %d\n%s", r.code, r.out)
	}
}

// TestRaceLongConciseOneLinePerPackage proves race-long.sh prints one summary
// line per package, writes RACE_REPORT TSV, and forwards VERBOSE=1 and flags to go test.
func TestRaceLongConciseOneLinePerPackage(t *testing.T) {
	tmp := t.TempDir()
	calls, report := filepath.Join(tmp, "calls"), filepath.Join(tmp, "race.tsv")
	r := runScript(t, "race-long.sh", raceGreenLog(), 0, "STUB_ARGS="+calls, "RACE_REPORT="+report)
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	pkgs := racePackages(t)
	lines := outputLines(r.out)
	want := []string{
		"NOTE: -race -count=20 over " + strconv.Itoa(len(pkgs)) + " package patterns",
		"pass  ./internal/obs/csvflush                      1.234s",
		"pass  ./internal/shell                             9.876s",
	}
	if len(lines) != len(want)+1 || strings.Join(lines[:len(want)], "\n") != strings.Join(want, "\n") {
		t.Fatalf("output:\n%s\nwant first lines:\n%s", r.out, strings.Join(want, "\n"))
	}
	if !regexp.MustCompile(`^race-long: 2 packages passed, 0 failed \(-race -count=20\); log \S+/race-long\.log$`).MatchString(lines[len(want)]) {
		t.Fatalf("summary line %q", lines[len(want)])
	}
	if got := stubCalls(t, calls); len(got) != 1 || !strings.HasSuffix(got[0], " test -race -count=20 -timeout 60m "+strings.Join(pkgs, " ")) {
		t.Fatalf("go was called as %q", got)
	}
	b, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "package\tresult\tseconds\tcount\n./internal/obs/csvflush\tpass\t1.234\t20\n./internal/shell\tpass\t9.876\t20\n" {
		t.Fatalf("RACE_REPORT:\n%s", b)
	}
	calls2 := filepath.Join(tmp, "calls2")
	v := runScript(t, "race-long.sh", raceGreenLog(), 0, "STUB_ARGS="+calls2, "RACE_COUNT=3", "RACE_TIMEOUT=5m", "VERBOSE=1")
	if v.code != 0 || !strings.Contains(v.out, raceGreenLog()) || !strings.Contains(v.out, "race-long: 2 packages passed, 0 failed (-race -count=3)") {
		t.Fatalf("VERBOSE=1: exit %d\n%s", v.code, v.out)
	}
	if got := stubCalls(t, calls2); len(got) != 1 || !strings.Contains(got[0], " test -race -count=3 -timeout 5m ./") {
		t.Fatalf("go was called as %q", got)
	}
}

// TestRaceLongFailureShowsTheFailingTestsAndTheirErrors proves race-long.sh
// deduplicates failing test headers and surfaces build errors under the package line.
func TestRaceLongFailureShowsTheFailingTestsAndTheirErrors(t *testing.T) {
	r := runScript(t, "race-long.sh", raceFailLog(), 1)
	if r.code != 1 {
		t.Fatalf("exit %d, want 1\n%s", r.code, r.out)
	}
	got := blockAfter(t, r.out, "FAIL  ./internal/shell                             9.876s")
	want := []string{
		"    --- FAIL: TestMailboxBound",
		"      mailbox_test.go:41: queued 9, want at most 8",
		"      testing.go:1617: race detected during execution of test",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("details under the FAIL line:\n%s\nwant:\n%s\nfull output:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"), r.out)
	}
	if !hasLine(r.out, "pass  ./internal/config                            0.500s") || !strings.Contains(r.out, "race-long: 1 packages passed, 1 failed (-race -count=20)") {
		t.Fatalf("output:\n%s", r.out)
	}
	build := "# " + mod + "/internal/shell\ninternal/shell/mailbox.go:3:2: undefined: bound\n" +
		"FAIL\t" + mod + "/internal/shell [build failed]\n"
	b := runScript(t, "race-long.sh", build, 1)
	if b.code != 1 {
		t.Fatalf("build failure: exit %d\n%s", b.code, b.out)
	}
	if got := blockAfter(t, b.out, "FAIL  ./internal/shell                             -"); len(got) != 2 || got[1] != "    internal/shell/mailbox.go:3:2: undefined: bound" {
		t.Fatalf("build failure details %q\n%s", got, b.out)
	}
}

// TestRaceLongProcessFailureOrNothingTestedFails proves race-long.sh exits 1
// on a nonzero go test exit with no failing package or when zero packages were tested.
func TestRaceLongProcessFailureOrNothingTestedFails(t *testing.T) {
	r := runScript(t, "race-long.sh", raceGreenLog()+"panic: race detected in TestMain\n", 66)
	if r.code != 1 || !strings.Contains(r.out, "race-long: go test exited 66 though no package failed") || !hasLine(r.out, "    panic: race detected in TestMain") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	n := runScript(t, "race-long.sh", "?   \t"+mod+"/internal/shell\t[no test files]\n", 0)
	if n.code != 1 || !strings.Contains(n.out, "race-long: no package was tested") {
		t.Fatalf("nothing tested: exit %d\n%s", n.code, n.out)
	}
}

const stubDocker = `#!/bin/bash
case "$1" in
  info) exit "${STUB_DOCKER_INFO_RC:-0}" ;;
  exec) case "$*" in *"SHOW server_version"*) echo "17.9 (stub)" ;; esac; exit 0 ;;
  *) exit 0 ;;
esac
`

func dockerStubPath(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stubDocker), 0o755); err != nil {
		t.Fatal(err)
	}
	return "PATH=" + bin + ":" + os.Getenv("PATH")
}

func tierRLog(fail bool) string {
	var b strings.Builder
	b.WriteString("=== RUN   TestTierRSmoke\n    c06_tierr_test.go:30: tier R: smoke 1 statement in 3 ms\n--- PASS: TestTierRSmoke (0.40s)\n")
	b.WriteString("=== RUN   TestTierRPoolHeadline\n=== RUN   TestTierRPoolHeadline/burst\n")
	if fail {
		b.WriteString("    c07_tierr_test.go:120: refused 399, want 400\n" +
			"        trace tail (2 of 120):\n" +
			"        REPLAY: MG_TIER_R=1 scripts/tier-r.sh (go test ./test/e2e -run '^TestTierRPoolHeadline$/^burst$')\n" +
			"--- FAIL: TestTierRPoolHeadline (3.10s)\n    --- FAIL: TestTierRPoolHeadline/burst (3.00s)\n" +
			"FAIL\n" + pkgLine("FAIL", "test/e2e", "3.600s"))
	} else {
		b.WriteString("--- PASS: TestTierRPoolHeadline (3.10s)\n    --- PASS: TestTierRPoolHeadline/burst (3.00s)\n" +
			"PASS\n" + pkgLine("ok  ", "test/e2e", "3.600s"))
	}
	return b.String()
}

// TestScriptTierRSetupErrorsExit2 proves tier-r.sh exits 2 before running go
// when Docker is unreachable or TIER_R_GO is missing.
func TestScriptTierRSetupErrorsExit2(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	r := runScript(t, "tier-r.sh", tierRLog(false), 0, dockerStubPath(t), "STUB_DOCKER_INFO_RC=1", "STUB_ARGS="+calls)
	if r.code != 2 || !strings.Contains(r.out, "tier-r.sh: the Docker daemon is not reachable") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	g := runScript(t, "tier-r.sh", tierRLog(false), 0, dockerStubPath(t), "TIER_R_GO=/nonexistent/go", "STUB_ARGS="+calls)
	if g.code != 2 || !strings.Contains(g.out, "tier-r.sh: /nonexistent/go is not on PATH") {
		t.Fatalf("go missing: exit %d\n%s", g.code, g.out)
	}
	if got := stubCalls(t, calls); got != nil {
		t.Fatalf("go was run after a setup error: %q", got)
	}
}

// TestScriptTierRSuccessOutputIsTheSummary proves tier-r.sh runs ^TestTierR
// with -p 1 and prints only the Postgres header, counts line, and tier R log lines.
func TestScriptTierRSuccessOutputIsTheSummary(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	r := runScript(t, "tier-r.sh", tierRLog(false), 0, dockerStubPath(t), "STUB_ARGS="+calls)
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	lines := outputLines(r.out)
	if len(lines) != 3 || !regexp.MustCompile(`^NOTE: Postgres 17\.9 \(stub\) in mg-tier-r-\d+-main `).MatchString(lines[0]) ||
		!regexp.MustCompile(`^tier-r: 3 passed, 0 failed, 0 skipped; log \S+/tier-r\.log$`).MatchString(lines[1]) ||
		lines[2] != "c06_tierr_test.go:30: tier R: smoke 1 statement in 3 ms" {
		t.Fatalf("success output:\n%s", r.out)
	}
	if got := stubCalls(t, calls); len(got) != 1 || !strings.HasSuffix(got[0], " test -p 1 -count=1 -timeout 30m -v -run ^TestTierR ./...") {
		t.Fatalf("go was called as %q", got)
	}
}

// TestScriptTierRFailureShowsErrorAndReplayLines proves tier-r.sh prints failing
// test headers, error lines, and REPLAY commands while filtering out noise lines.
func TestScriptTierRFailureShowsErrorAndReplayLines(t *testing.T) {
	r := runScript(t, "tier-r.sh", tierRLog(true), 1, dockerStubPath(t))
	if r.code != 1 || !strings.Contains(r.out, "tier-r: 1 passed, 2 failed, 0 skipped; log ") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	for _, want := range []string{
		"    --- FAIL: TestTierRPoolHeadline (3.10s)",
		"    --- FAIL: TestTierRPoolHeadline/burst (3.00s)",
		"      c07_tierr_test.go:120: refused 399, want 400",
		"      REPLAY: MG_TIER_R=1 scripts/tier-r.sh (go test ./test/e2e -run '^TestTierRPoolHeadline$/^burst$')",
	} {
		if !hasLine(r.out, want) {
			t.Fatalf("tier R failure output lacks the line %q:\n%s", want, r.out)
		}
	}
	if hasLine(r.out, "      trace tail (2 of 120):") {
		t.Fatalf("the details carry lines that are neither errors nor REPLAY lines:\n%s", r.out)
	}
}

var chaosAnyLine = regexp.MustCompile(`^S  (\S+) +seeds (\S+) +(pass|FAIL|skip|FAIL\(sql\)) +(\S+)$`)

func chaosLines(out string) []string {
	var got []string
	for _, l := range outputLines(out) {
		if m := chaosAnyLine.FindStringSubmatch(l); m != nil {
			got = append(got, m[1]+"|"+m[2]+"|"+m[3]+"|"+m[4])
		}
	}
	return got
}

const c14ExtraE2E = "=== RUN   TestScenarioFleetStorm\n=== RUN   TestScenarioFleetStorm/seed=1\n" +
	"    c13_fleet_test.go:88: fleet peak 40 of 40\n=== RUN   TestScenarioFleetStorm/seed=2\n" +
	"--- PASS: TestScenarioFleetStorm (1.00s)\n    --- PASS: TestScenarioFleetStorm/seed=1 (0.50s)\n    --- PASS: TestScenarioFleetStorm/seed=2 (0.50s)\n" +
	"=== RUN   TestScenarioFleetHotKey\n=== RUN   TestScenarioFleetHotKey/strict/seed=1\n=== RUN   TestScenarioFleetHotKey/relaxed/seed=1\n" +
	"--- PASS: TestScenarioFleetHotKey (0.40s)\n    --- PASS: TestScenarioFleetHotKey/strict/seed=1 (0.20s)\n    --- PASS: TestScenarioFleetHotKey/relaxed/seed=1 (0.20s)\n" +
	"=== RUN   TestScenarioFairNoisyNeighbour\n--- PASS: TestScenarioFairNoisyNeighbour (2.00s)\n" +
	"=== RUN   TestScenarioCoalesce\n=== RUN   TestScenarioCoalesce/coalesce-results-strict\n=== RUN   TestScenarioCoalesce/coalesce-results-strict/seed=1\n" +
	"=== RUN   TestScenarioCoalesce/coalesce-heavy\n    c11_coalesce_test.go:75: 1,000-client scenario: runs in the sweep\n" +
	"--- PASS: TestScenarioCoalesce (0.30s)\n    --- PASS: TestScenarioCoalesce/coalesce-results-strict (0.10s)\n" +
	"        --- PASS: TestScenarioCoalesce/coalesce-results-strict/seed=1 (0.10s)\n    --- SKIP: TestScenarioCoalesce/coalesce-heavy (0.00s)\n"

func chaosEveryScenarioLog() string {
	end := "PASS\n" + pkgLine("ok  ", "test/e2e", "4.682s")
	return strings.Replace(sweepLog(false), end, c14ExtraE2E+end, 1)
}

// TestChaosRunsEveryScenarioTestOfEveryPackage proves chaos.sh runs ^TestScenario
// across ./... at CHAOS_SEEDS and formats one concise line per scenario or subtest.
func TestChaosRunsEveryScenarioTestOfEveryPackage(t *testing.T) {
	calls := filepath.Join(t.TempDir(), "calls")
	r := runScript(t, "chaos.sh", chaosEveryScenarioLog(), 0, "STUB_ARGS="+calls)
	if r.code != 0 || !strings.Contains(r.out, "chaos: all green; runs under ") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	want := []string{
		"TestScenarioClassifierRejectList|5|pass|./internal/pgwire",
		"TestScenarioCoalesce/coalesce-heavy|-|skip|./test/e2e",
		"TestScenarioFairNoisyNeighbour|-|pass|./test/e2e",
		"TestScenarioFleetHotKey/relaxed|1|pass|./test/e2e",
		"TestScenarioFleetHotKey/strict|1|pass|./test/e2e",
		"TestScenarioFleetStorm|2|pass|./test/e2e",
		"TestScenarioRandomFaultSchedules|5|pass|./internal/sim/world",
		"coalesce-results-strict|1|pass|./test/e2e",
		"e2e-queue-full|3|pass|./test/e2e",
		"e2e-results|3|pass|./test/e2e",
	}
	if got := chaosLines(r.out); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("scenario lines:\n%s\nwant:\n%s\nfull output:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"), r.out)
	}
	if strings.Contains(r.out, "=== RUN") || strings.Contains(r.out, "fleet peak") {
		t.Fatalf("concise output carries raw test output:\n%s", r.out)
	}
	got := stubCalls(t, calls)
	if len(got) != 1 || !regexp.MustCompile(`^DST_SEEDS=5 RUN_DIR=\S+/runs/sweep test -count=1 -timeout 60m -v -run \^TestScenario \./\.\.\.$`).MatchString(got[0]) {
		t.Fatalf("go was called as %q", got)
	}
	calls7 := filepath.Join(t.TempDir(), "calls")
	runScript(t, "chaos.sh", chaosEveryScenarioLog(), 0, "STUB_ARGS="+calls7, "CHAOS_SEEDS=7")
	if got := stubCalls(t, calls7); len(got) != 1 || !strings.HasPrefix(got[0], "DST_SEEDS=7 ") {
		t.Fatalf("CHAOS_SEEDS=7: go was called as %q", got)
	}
}

// TestChaosFailureOutsideASeedScenarioIsShown proves chaos.sh reports failures
// in parent scenario tests and seedless scenarios alongside their error and REPLAY lines.
func TestChaosFailureOutsideASeedScenarioIsShown(t *testing.T) {
	log := "=== RUN   TestScenarioE2E\n=== RUN   TestScenarioE2E/e2e-results\n=== RUN   TestScenarioE2E/e2e-results/seed=1\n" +
		"=== NAME  TestScenarioE2E\n    scenario_test.go:90: cleanup: 1 timer left after the last scenario\n" +
		"--- FAIL: TestScenarioE2E (0.20s)\n    --- PASS: TestScenarioE2E/e2e-results (0.10s)\n        --- PASS: TestScenarioE2E/e2e-results/seed=1 (0.10s)\n" +
		"=== RUN   TestScenarioFairNoisyNeighbour\n" +
		"    c09_fairness_test.go:160: quiet tenant p99 9000000 ns, want at most 6000000 ns\n" +
		"        REPLAY: go test ./test/e2e -run '^TestScenarioFairNoisyNeighbour$' -seed=4 -count=1\n" +
		"--- FAIL: TestScenarioFairNoisyNeighbour (2.00s)\n" +
		"=== RUN   TestScenarioFleetStorm\n=== RUN   TestScenarioFleetStorm/seed=1\n" +
		"--- PASS: TestScenarioFleetStorm (0.50s)\n    --- PASS: TestScenarioFleetStorm/seed=1 (0.50s)\n" +
		"FAIL\n" + pkgLine("FAIL", "test/e2e", "3.000s")
	r := runScript(t, "chaos.sh", log, 1)
	if r.code != 1 || !strings.Contains(r.out, "chaos: 2 failures; runs under ") || strings.Contains(r.out, "though no scenario failed") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	want := []string{
		"TestScenarioE2E|-|FAIL|./test/e2e",
		"TestScenarioFairNoisyNeighbour|-|FAIL|./test/e2e",
		"TestScenarioFleetStorm|1|pass|./test/e2e",
		"e2e-results|1|pass|./test/e2e",
	}
	if got := chaosLines(r.out); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("scenario lines:\n%s\nwant:\n%s\nfull output:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"), r.out)
	}
	header := func(name string) string {
		for _, l := range outputLines(r.out) {
			if strings.HasPrefix(l, "S  "+name+" ") {
				return l
			}
		}
		t.Fatalf("no line for %s:\n%s", name, r.out)
		return ""
	}
	if got := blockAfter(t, r.out, header("TestScenarioE2E")); strings.Join(got, "\n") !=
		"    --- FAIL: TestScenarioE2E (0.20s)\n      scenario_test.go:90: cleanup: 1 timer left after the last scenario" {
		t.Fatalf("TestScenarioE2E details %q\n%s", got, r.out)
	}
	if got := blockAfter(t, r.out, header("TestScenarioFairNoisyNeighbour")); strings.Join(got, "\n") !=
		"    --- FAIL: TestScenarioFairNoisyNeighbour (2.00s)\n"+
			"      c09_fairness_test.go:160: quiet tenant p99 9000000 ns, want at most 6000000 ns\n"+
			"      REPLAY: go test ./test/e2e -run '^TestScenarioFairNoisyNeighbour$' -seed=4 -count=1" {
		t.Fatalf("TestScenarioFairNoisyNeighbour details %q\n%s", got, r.out)
	}
}

// TestChaosUsageAndSetupErrorsExit2 proves chaos.sh exits 2 without running go
// on bad CHAOS_SEEDS, missing CHAOS_GO, or unknown arguments.
func TestChaosUsageAndSetupErrorsExit2(t *testing.T) {
	cases := []struct {
		name string
		args []string
		env  []string
		want string
	}{
		{"seeds zero", nil, []string{"CHAOS_SEEDS=0"}, "CHAOS_SEEDS must be a positive whole number, got '0'"},
		{"seeds word", nil, []string{"CHAOS_SEEDS=few"}, "CHAOS_SEEDS must be a positive whole number, got 'few'"},
		{"go missing", nil, []string{"CHAOS_GO=/nonexistent/go"}, "/nonexistent/go is not on PATH"},
		{"unknown argument", []string{"-seeds"}, nil, "unknown argument -seeds"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := filepath.Join(t.TempDir(), "calls")
			r := runScriptArgs(t, "chaos.sh", c.args, e2eBlock(false), 0, append([]string{"STUB_ARGS=" + calls}, c.env...)...)
			if r.code != 2 || !strings.Contains(r.out, "chaos.sh: "+c.want) {
				t.Fatalf("exit %d, want 2 with %q:\n%s", r.code, c.want, r.out)
			}
			if got := stubCalls(t, calls); got != nil {
				t.Fatalf("go was run after a setup error: %q", got)
			}
		})
	}
}

// TestChaosRunFolderWithoutAScenarioLineGetsItsSQL proves chaos.sh runs SQL
// assertions on every scenario run folder and fails when a mutated CSV violates them.
func TestChaosRunFolderWithoutAScenarioLineGetsItsSQL(t *testing.T) {
	if testing.Short() {
		t.Skip("runs csv-assert.sh with DuckDB; run without -short")
	}
	if !duckdbInstalled() {
		if os.Getenv("MG_REQUIRE_DUCKDB") == "1" {
			t.Fatal("MG_REQUIRE_DUCKDB=1 and duckdb is not on PATH or in ~/.local/bin")
		}
		t.Skip("duckdb not installed; set MG_REQUIRE_DUCKDB=1 to make this a failure")
	}
	runs := t.TempDir()
	extractRun(t, filepath.Join("..", "test", "analysis", "report", "testdata", "e2e-runs.tar.gz"), "e2e-queue-full/2/base/", runs)
	log := "=== RUN   TestScenarioOther\n=== RUN   TestScenarioOther/seed=1\n--- PASS: TestScenarioOther (0.10s)\n" +
		"    --- PASS: TestScenarioOther/seed=1 (0.10s)\nPASS\n" + pkgLine("ok  ", "test/e2e", "0.200s")
	r := runScript(t, "chaos.sh", log, 0, "STUB_RUNS="+runs)
	if r.code != 0 || !regexp.MustCompile(`(?m)^S  e2e-queue-full \(SQL\) +pass +\S+/sweep/e2e-queue-full$`).MatchString(r.out) {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	p := filepath.Join(runs, "e2e-queue-full", "2", "base", "metrics.csv")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	old := "1,e2e-queue-full/2/base,1,3000215352,sim-1,engine,replies,counter,,,shed,,3\n"
	if bytes.Count(b, []byte(old)) != 1 {
		t.Fatalf("%s has no line %q", p, old)
	}
	if err := os.WriteFile(p, bytes.Replace(b, []byte(old), []byte(strings.Replace(old, ",3\n", ",2\n", 1)), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	f := runScript(t, "chaos.sh", log, 0, "STUB_RUNS="+runs)
	if f.code != 1 || !regexp.MustCompile(`(?m)^S  e2e-queue-full \(SQL\) +FAIL\(sql\) +\S+$`).MatchString(f.out) ||
		!strings.Contains(f.out, "test/analysis/e2e-queue-full/faults.sql: 1 violating rows over 1 runs:\n") {
		t.Fatalf("exit %d\n%s", f.code, f.out)
	}
}
