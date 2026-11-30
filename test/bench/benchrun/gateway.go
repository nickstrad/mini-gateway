package main

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/nickstrad/mini-gateway/internal/config"
)

const (
	gatewayStart  = 30 * time.Second
	gatewayStop   = 40 * time.Second
	verifierIters = 4096
	saltBytes     = 16
	instanceName  = "gw-bench"
)

var startLine = regexp.MustCompile(`listening on (\S+), admin on (\S+),`)

type gateway struct {
	addr    string
	admin   string
	cmd     *exec.Cmd
	waitErr chan error
	started time.Time
	log     *os.File
	exit    int
	cpuMs   int64
}

func verifiers(n int) (map[string]string, error) {
	out := map[string]string{}
	for i := 0; i < n; i++ {
		salt := make([]byte, saltBytes)
		_, _ = rand.Read(salt)
		v, err := config.DeriveVerifier(tenantPass, salt, verifierIters)
		if err != nil {
			return nil, err
		}
		out[tenantName(i)] = v
	}
	return out, nil
}

// defaultsConfig builds the shipped-defaults baseline used by departures();
// dropping obs ensures benchmark overrides like obs.detail=true are reported.
func defaultsConfig(pg *pgEnv, ver map[string]string) map[string]any {
	cfg := baseConfig(pg, ver, "", "")
	delete(cfg, "obs")
	return cfg
}

func baseConfig(pg *pgEnv, ver map[string]string, csvDir, scenario string) map[string]any {
	var tenants []map[string]string
	for i := 0; i < tenantRoles; i++ {
		tenants = append(tenants, map[string]string{"user": tenantName(i), "verifier": ver[tenantName(i)]})
	}
	cfg := map[string]any{
		"listen": "127.0.0.1:0", "admin_listen": "127.0.0.1:0", "instance": instanceName,
		"database": map[string]any{"address": pg.addr, "name": pgDatabase, "user": backendUser, "password": backendPass},
		"tenants":  tenants,
		"obs":      map[string]any{"detail": true},
	}
	if csvDir != "" {
		cfg["obs"] = map[string]any{"detail": true, "csv": map[string]any{"dir": csvDir, "scenario": scenario}}
	}
	return cfg
}

func gatewayConfig(pg *pgEnv, ver map[string]string, arm armSpec, csvDir, scenario string) map[string]any {
	cfg := baseConfig(pg, ver, csvDir, scenario)
	for k, v := range arm.Gateway {
		if over, ok := v.(map[string]any); ok && k == "obs" {
			obsCfg := cfg["obs"].(map[string]any)
			for ok2, ov := range over {
				obsCfg[ok2] = ov
			}
			continue
		}
		cfg[k] = v
	}
	if arm.Load.TLS == tlsRequire {
		cfg["client_tls"] = map[string]any{"mode": "require", "cert_file": pg.certFile, "key_file": pg.keyFile}
	}
	return cfg
}

func writeJSON(path string, v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return b, os.WriteFile(path, b, 0o600)
}

func startGateway(bin string, args []string, logPath string) (*gateway, error) {
	lf, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	g := &gateway{waitErr: make(chan error, 1), log: lf}
	g.cmd = exec.Command(bin, args...)
	g.cmd.Env = append(os.Environ(), "MG_BENCH=1")
	g.cmd.Stderr = lf
	out, err := g.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := g.cmd.Start(); err != nil {
		return nil, err
	}
	g.started = time.Now()
	lines := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(out)
		first := true
		for sc.Scan() {
			if first {
				lines <- sc.Text()
				first = false
			}
			fmt.Fprintln(lf, sc.Text())
		}
	}()
	go func() { g.waitErr <- g.cmd.Wait() }()
	select {
	case l := <-lines:
		m := startLine.FindStringSubmatch(l)
		if m == nil {
			_ = g.stop()
			return nil, fmt.Errorf("unexpected gateway start line %q", l)
		}
		g.addr, g.admin = m[1], m[2]
		return g, nil
	case err := <-g.waitErr:
		lf.Close()
		b, _ := os.ReadFile(logPath)
		return nil, fmt.Errorf("gateway exited at start: %v: %s", err, b)
	case <-time.After(gatewayStart):
		_ = g.stop()
		return nil, errors.New("gateway did not start")
	}
}

func (g *gateway) stop() error {
	_ = g.cmd.Process.Signal(syscall.SIGTERM)
	var err error
	select {
	case err = <-g.waitErr:
	case <-time.After(gatewayStop):
		_ = g.cmd.Process.Kill()
		err = <-g.waitErr
		err = errors.Join(errors.New("gateway did not stop on SIGTERM"), err)
	}
	if ps := g.cmd.ProcessState; ps != nil {
		g.exit = ps.ExitCode()
		g.cpuMs = (ps.UserTime() + ps.SystemTime()).Milliseconds()
	}
	g.log.Close()
	return err
}

func resolvedSettings(cfg map[string]any, dir string) (map[string]string, error) {
	b, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "resolve.json")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return nil, err
	}
	defer os.Remove(path)
	f, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	sections := map[string]any{"pool": f.Pool, "queue": f.Queue, "limits": f.Limits, "timeouts": f.Timeouts, "lease": f.Lease,
		"coalesce": f.Coalesce, "retry": f.Retry, "fairness": f.Fairness, "limit": f.Limit, "rate_gate": f.RateGate,
		"client_tls.mode": f.ClientTLS.Mode, "backend_tls.mode": f.BackendTLS.Mode, "obs.publish_interval": f.Obs.PublishInterval,
		"obs.detail": f.Obs.Detail, "breaker": f.Breaker, "fleet": f.Fleet}
	out := map[string]string{}
	for name, v := range sections {
		flatten(out, name, v)
	}
	return out, nil
}

func flatten(out map[string]string, prefix string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		out[prefix] = fmt.Sprint(v)
		return
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		out[prefix] = strings.Trim(string(b), `"`)
		return
	}
	for k, x := range m {
		flatten(out, prefix+"."+k, x)
	}
}

func departures(got, defaults map[string]string) string {
	var keys []string
	for k := range got {
		if got[k] != defaults[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + got[k]
	}
	return strings.Join(parts, "; ")
}

func readFirstRunDir(root string) (string, string, error) {
	var found []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == "run.csv" {
			found = append(found, filepath.Dir(p))
		}
		return nil
	})
	if err != nil {
		return "", "", err
	}
	if len(found) != 1 {
		return "", "", fmt.Errorf("%s holds %d finished run directories, want 1", root, len(found))
	}
	b, err := os.ReadFile(filepath.Join(found[0], "run.csv"))
	if err != nil {
		return "", "", err
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 {
		return found[0], "", fmt.Errorf("%s/run.csv has %d lines", found[0], len(lines))
	}
	return found[0], strings.Split(lines[1], ",")[1], nil
}
