package adv_test

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	a "github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/config"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/test/e2e"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func root(t *testing.T) string {
	t.Helper()
	p, e := filepath.Abs("../../..")
	if e != nil {
		t.Fatal(e)
	}
	return p
}
func localTemp(t *testing.T) string {
	t.Helper()
	p, e := os.MkdirTemp(".", "scratch-")
	if e != nil {
		t.Fatal(e)
	}
	p, e = filepath.Abs(p)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(p) })
	return p
}
func cfg(t *testing.T, rate int64, n int) *config.File {
	t.Helper()
	f, e := parseConfig(t, rate, n)
	if e != nil {
		t.Fatal(e)
	}
	return f
}
func parseConfig(t *testing.T, rate int64, n int) (*config.File, error) {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(root(t), "internal/config/testdata/example.json"))
	if e != nil {
		t.Fatal(e)
	}
	var m map[string]any
	if e = json.Unmarshal(b, &m); e != nil {
		t.Fatal(e)
	}
	m["client_tls"] = map[string]any{"mode": "off"}
	m["backend_tls"] = map[string]any{"mode": "disable"}
	m["fleet"] = map[string]any{"instances": n, "backend_connections": n * 4, "backend_max_connections": n*4 + 20, "connect_rate_per_s": n * 10}
	m["rate_gate"] = map[string]any{"rate_per_s": rate, "burst": 7}
	b, e = json.Marshal(m)
	if e != nil {
		t.Fatal(e)
	}
	return config.Parse(b)
}
func TestAdv_15_PrimeDivisionPreservesBurst(t *testing.T) {
	r := seed(t, 1501)
	for _, n := range []int{3, 7, 11, 31} {
		f := cfg(t, 1009, n)
		p, e := f.Proxy(r, pgwire.NewKeyIssuer(r))
		if e != nil {
			t.Fatal(e)
		}
		if p.Rate.Rate != 1009/int64(n) || p.Rate.Burst != 7 {
			t.Fatalf("N=%d gate=%+v", n, p.Rate)
		}
	}
}
func TestAdv_15_OneBelowFleetMinimumNamesKey(t *testing.T) {
	seed(t, 1502)
	for _, n := range []int{2, 17, 63} {
		_, e := parseConfig(t, int64(n-1), n)
		if e == nil || !strings.Contains(e.Error(), "rate_gate.rate_per_s") {
			t.Fatalf("N=%d below-minimum result=%v", n, e)
		}
	}
}
func TestAdv_15_RemainderWarningIsExact(t *testing.T) {
	seed(t, 1503)
	for _, n := range []int{3, 7, 31} {
		f := cfg(t, int64(n*19+2), n)
		found := false
		for _, w := range f.Warnings() {
			if strings.Contains(w, "rate_gate.rate_per_s") {
				found = true
				if !strings.Contains(w, "remainder of 2") || !strings.Contains(w, "each takes 19") {
					t.Fatalf("incorrect warning %q", w)
				}
			}
		}
		if !found {
			t.Fatalf("N=%d missing gate remainder warning", n)
		}
	}
}
func TestAdv_19_FlushedGateCountersMatchSnapshot(t *testing.T) {
	seed(t, 1903)
	r, e := e2e.RunLimit(e2e.GateSpec(e2e.LimitArmGateOn), 1903, localTemp(t), t.Name())
	if e != nil {
		t.Fatal(e)
	}
	f, e := os.Open(filepath.Join(r.Flush.RunDir, "metrics.csv"))
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	rows, e := csv.NewReader(f).ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	idx := map[string]int{}
	for i, k := range rows[0] {
		idx[k] = i
	}
	latest := map[string]int64{}
	for _, row := range rows[1:] {
		if row[idx["component"]] != "admission" || row[idx["tenant"]] != "" {
			continue
		}
		v, e := strconv.ParseInt(row[idx["value"]], 10, 64)
		if e != nil {
			t.Fatal(e)
		}
		latest[row[idx["metric"]]+"/"+row[idx["reason"]]] = v
	}
	want := map[string]int64{"gate_allows/": r.Adm.Gate.Allows, "gate_arrivals/": r.Adm.Gate.Arrivals, "gate_states/": r.Adm.Gate.States.Value, "gate_refused/rate": r.Adm.Gate.Refused[a.GateRefusedRate], "limit_statements/": r.Adm.Limit.Sent}
	for k, v := range want {
		if got, ok := latest[k]; !ok || got != v {
			t.Errorf("flushed %s=%d present=%v snapshot=%d", k, got, ok, v)
		}
	}
}
func TestAdv_20_DecoderBoundsAndSeedSources(t *testing.T) {
	seed(t, 2001)
	dir := filepath.Join(root(t), "internal/admission")
	files, e := filepath.Glob(filepath.Join(dir, "*limit*test.go"))
	if e != nil {
		t.Fatal(e)
	}
	files = append(files, filepath.Join(dir, "gate_model_test.go"))
	seen := map[string]bool{}
	for _, p := range files {
		f, e := parser.ParseFile(token.NewFileSet(), p, nil, 0)
		if e != nil {
			t.Fatal(e)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || (fn.Name.Name != "decodeGateOps" && fn.Name.Name != "decodeLimitOps") {
				continue
			}
			seen[fn.Name.Name] = true
			bounded := false
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "min" {
						for _, arg := range call.Args {
							if id, ok := arg.(*ast.Ident); ok && (id.Name == "gateMaxOps" || id.Name == "limitMaxOps") {
								bounded = true
							}
						}
					}
				}
				if sel, ok := n.(*ast.SelectorExpr); ok {
					if id, ok := sel.X.(*ast.Ident); ok && (strings.Contains(id.Name, "hash") || strings.Contains(id.Name, "sha") || id.Name == "rand") {
						t.Errorf("decoder %s uses input-derived randomness/hash: %s", fn.Name.Name, id.Name)
					}
				}
				return true
			})
			if !bounded {
				t.Errorf("decoder %s lacks explicit bounded min", fn.Name.Name)
			}
		}
	}
	if len(seen) != 2 {
		t.Fatalf("found only %v", seen)
	}
}
func fuzzPlant(t *testing.T, target, plant string, s int64) {
	seed(t, s)
	if os.Getenv("ADV_LONG") != "1" {
		t.Skip("ADV_LONG=1: isolated fuzz campaign")
	}
	dir := localTemp(t)
	archive := exec.Command("git", "archive", "HEAD", "go.mod", "go.sum", "internal")
	archive.Dir = root(t)
	b, e := archive.Output()
	if e != nil {
		t.Fatal(e)
	}
	untar := exec.Command("tar", "-x", "-C", dir)
	untar.Stdin = strings.NewReader(string(b))
	if out, e := untar.CombinedOutput(); e != nil {
		t.Fatalf("extract: %v %s", e, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "go", "test", "./internal/admission", "-run", "^$", "-fuzz", "^"+target+"$", "-fuzztime", "20s", "-parallel", "1")
	c.Dir = dir
	c.Env = append(os.Environ(), "MG_FUZZ_PLANT="+plant)
	out, e := c.CombinedOutput()
	corpus, err := filepath.Glob(filepath.Join(dir, "internal/admission/testdata/fuzz", target, "*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range corpus {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join("corpus", target)
		if err = os.MkdirAll(dest, 0755); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dest, filepath.Base(path)), data, 0644); err != nil {
			t.Fatal(err)
		}
	}

	os.WriteFile(filepath.Join(".", fmt.Sprintf("%s.log", target)), out, 0644)
	if e == nil || !strings.Contains(string(out), "Failing input written") {
		t.Fatalf("target %s failed to discover %s in 20s; err=%v output=%s", target, plant, e, out)
	}
}
func TestAdv_20_LimitFuzzerFindsOrderingPlant(t *testing.T) {
	fuzzPlant(t, "FuzzLimitOps", "limit-account-after", 2002)
}
func TestAdv_20_GateFuzzerFindsHeapPlant(t *testing.T) {
	fuzzPlant(t, "FuzzRateGateOps", "gate-heap-fix", 2003)
}
