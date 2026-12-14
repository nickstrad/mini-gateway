package scripts_test

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const chainStubDocker = `#!/bin/bash
echo "docker $*" >>"$STUB_DOCKER_LOG"
case "$*" in
  "info") [ "${STUB_DOCKER_DOWN:-}" = 1 ] && exit 1; exit 0 ;;
  "compose version") exit 0 ;;
  *" run "*validate*) exit 0 ;;
  *" up -d"*) touch "$STUB_STATE/up"; exit 0 ;;
  *" down "*) rm -f "$STUB_STATE/up"; exit 0 ;;
  *" logs "*) exit 0 ;;
  "ps -aq --filter name=^"*) [ -f "$STUB_STATE/leftover" ] && echo stub-leftover; exit 0 ;;
  "rm -f -v stub-leftover") rm -f "$STUB_STATE/leftover"; exit 0 ;;
  "network ls"* | "volume ls"*) exit 0 ;;
  "image inspect"*) echo "${@: -1}@sha256:0000"; exit 0 ;;
esac
exit 0
`

const chainStubGo = `#!/bin/bash
echo "go $*" >>"$STUB_DOCKER_LOG"
case "${STUB_GO:-pass}" in
  pass)
    echo "obs-chain: pass gw/counters-untenanted 10 series equal | want 10 series"
    printf '{"status":"pass","checks":[{"name":"a"}]}\n' >"$OBS_CHAIN_RESULT"
    exit 0 ;;
  fail)
    echo "obs-chain: fail gw/gauges 9 series equal | want 10 series"
    printf '{"status":"fail","checks":[{"name":"a"}]}\n' >"$OBS_CHAIN_RESULT"
    exit 1 ;;
  none) exit 1 ;;
  hang) echo $$ >"$STUB_STATE/gopid"; sleep 60 & wait ;;
esac
`

type chainRun struct {
	out    string
	code   int
	docker string
	state  string
}

func chainScript(t *testing.T, args []string, env []string, during func(cmd *exec.Cmd, state string)) chainRun {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	bin, state := t.TempDir(), t.TempDir()
	for name, body := range map[string]string{"docker": chainStubDocker, "go": chainStubGo, "duckdb": "#!/bin/bash\necho 'v2.0.0 (Cyanoptera)'\n"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	prom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"success","data":{"activeTargets":[{"scrapeUrl":"http://otelcol:8889/metrics","health":"up"}]}}`))
	}))
	defer prom.Close()
	u, _ := url.Parse(prom.URL)
	dlog := filepath.Join(state, "docker.log")
	cmd := exec.Command("bash", append([]string{filepath.Join(root, "scripts", "obs-chain.sh")}, args...)...)
	var base []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "VERBOSE=") && !strings.HasPrefix(kv, "RUN_DIR=") && !strings.HasPrefix(kv, "RESULT=") {
			base = append(base, kv)
		}
	}
	cmd.Env = append(base, append([]string{"PATH=" + bin + ":" + os.Getenv("PATH"), "STUB_DOCKER_LOG=" + dlog, "STUB_STATE=" + state,
		"DUCKDB=" + filepath.Join(bin, "duckdb"), "RUN_DIR=" + filepath.Join(state, "run"), "OBS_CHAIN_PROM_PORT=" + u.Port(), "OBS_CHAIN_OTLP_PORT=1"}, env...)...)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if during != nil {
		during(cmd, state)
	}
	err = cmd.Wait()
	r := chainRun{out: buf.String(), state: state}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(dlog)
	r.docker = string(b)
	return r
}

func (r chainRun) cleanedUp(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(r.state, "up")); err == nil {
		t.Fatalf("the compose project was left up:\n%s", r.docker)
	}
	if _, err := os.Stat(filepath.Join(r.state, "leftover")); err == nil {
		t.Fatalf("a container with the project prefix was left:\n%s", r.docker)
	}
	if !strings.Contains(r.docker, "down -v --remove-orphans") {
		t.Fatalf("no compose down:\n%s", r.docker)
	}
}

// TestObsChainUsageAndSetupErrorsExitTwo proves that obs-chain.sh exits 2
// without starting Compose on bad arguments, unreachable Docker, or wrong DuckDB.
func TestObsChainUsageAndSetupErrorsExitTwo(t *testing.T) {
	if r := chainScript(t, []string{"extra"}, nil, nil); r.code != 2 || !strings.Contains(r.out, "Exit status: 0 green") || strings.Contains(r.docker, "up -d") {
		t.Fatalf("usage: exit %d\n%s", r.code, r.out)
	}
	r := chainScript(t, nil, []string{"STUB_DOCKER_DOWN=1"}, nil)
	if r.code != 2 || !strings.Contains(r.out, "obs-chain: setup: the Docker daemon is not reachable") || strings.Contains(r.docker, "up -d") {
		t.Fatalf("daemon down: exit %d\n%s", r.code, r.out)
	}
	r = chainScript(t, nil, []string{"DUCKDB=/bin/true"}, nil)
	if r.code != 2 || !strings.Contains(r.out, "obs-chain: setup: duckdb") {
		t.Fatalf("wrong duckdb: exit %d\n%s", r.code, r.out)
	}
}

// TestObsChainGreenRunShapeAndCleanup proves that a passing obs-chain.sh run
// emits only concise status lines, ends with VERDICT: PASS, tears down Compose,
// and removes any leftover prefixed containers.
func TestObsChainGreenRunShapeAndCleanup(t *testing.T) {
	r := chainScript(t, nil, nil, func(_ *exec.Cmd, state string) {
		_ = os.WriteFile(filepath.Join(state, "leftover"), nil, 0o644)
	})
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if !strings.HasPrefix(lines[0], "obs-chain: pass validate") || !strings.HasPrefix(lines[len(lines)-1], "VERDICT: PASS (1 checks") {
		t.Fatalf("output shape:\n%s", r.out)
	}
	for _, l := range lines {
		if !strings.HasPrefix(l, "obs-chain: ") && !strings.HasPrefix(l, "VERDICT: ") {
			t.Fatalf("a line outside the concise shape: %q\n%s", l, r.out)
		}
	}
	if !strings.Contains(r.docker, "go test -count=1 -timeout 15m -v -run ^TestObsChain$ ./test/e2e") || !strings.Contains(r.docker, "rm -f -v stub-leftover") {
		t.Fatalf("calls:\n%s", r.docker)
	}
	r.cleanedUp(t)
}

// TestObsChainAFailedCheckOrNoResultExitsOne proves that a failing check or
// missing result file exits 1 with VERDICT: FAIL and still tears down Compose.
func TestObsChainAFailedCheckOrNoResultExitsOne(t *testing.T) {
	for _, mode := range []string{"fail", "none"} {
		r := chainScript(t, nil, []string{"STUB_GO=" + mode}, nil)
		if r.code != 1 || !strings.Contains(r.out, "VERDICT: FAIL") {
			t.Fatalf("%s: exit %d\n%s", mode, r.code, r.out)
		}
		r.cleanedUp(t)
	}
}

// TestObsChainTermStopsTheTestAndCleansUp proves that SIGTERM stops the child
// go test process, tears down Compose, and exits 143.
func TestObsChainTermStopsTheTestAndCleansUp(t *testing.T) {
	r := chainScript(t, nil, []string{"STUB_GO=hang"}, func(cmd *exec.Cmd, state string) {
		pidFile := filepath.Join(state, "gopid")
		for i := 0; i < 200; i++ {
			if _, err := os.Stat(pidFile); err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
	})
	if r.code != 143 {
		t.Fatalf("exit %d after TERM\n%s", r.code, r.out)
	}
	r.cleanedUp(t)
	b, err := os.ReadFile(filepath.Join(r.state, "gopid"))
	if err != nil {
		t.Fatal(err)
	}
	pid := strings.TrimSpace(string(b))
	if out, _ := exec.Command("ps", "-o", "pid=", "-p", pid).Output(); strings.TrimSpace(string(out)) != "" {
		t.Fatalf("the stubbed go test %s still runs", pid)
	}
}
