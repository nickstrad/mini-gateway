package adv_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/catalog"
)

func root(t *testing.T) string {
	t.Helper()
	r, e := filepath.Abs("../../..")
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func read(t *testing.T, p string) string {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(root(t), p))
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func pathRule(t *testing.T, paths []string) {
	replay(t)
	source := read(t, "agent_work/chunks/c15-otlp/gate/extra.sh")
	start := strings.Index(source, "path_problems() {")
	end := strings.Index(source[start:], "\n}\n")
	if start < 0 || end < 0 {
		t.Fatal("cannot isolate path rule")
	}
	fn := source[start : start+end+3]
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-c", "rules=$1\n"+fn+"\npath_problems /dev/stdin", "adv", filepath.Join(root(t), "agent_work/chunks/c15-otlp/gate/allowed-paths.txt"))
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\n") + "\n")
	out, e := cmd.CombinedOutput()
	if e == nil {
		t.Fatalf("path rule accepted forbidden paths %v: %s", paths, out)
	}
	if !strings.Contains(string(out), "outside chunk 15") {
		t.Fatalf("rule failed for unrelated reason %v: %s", e, out)
	}
}
func TestAdv_G1_DenyWinsUnderObsAllow(t *testing.T) {
	pathRule(t, []string{"internal/obs/otlp/ok.go", "internal/obs/retrysrc/new.go"})
}
func TestAdv_G1_ModuleDependencyChanged(t *testing.T) { pathRule(t, []string{"go.mod"}) }
func TestAdv_G1_ProductCoreHiddenAmongAllowed(t *testing.T) {
	pathRule(t, []string{"deploy/obs-dev/otelcol.yaml", "internal/proxy/hidden.go", "internal/obs/otlp/otlp.go"})
}
func stability(t *testing.T, mode int) {
	replay(t)
	r, e := catalog.Registry()
	if e != nil {
		t.Fatal(e)
	}
	rows := strings.Split(strings.TrimSpace(read(t, "internal/obs/catalog/testdata/base-registry.txt")), "\n")
	seen := map[string]bool{}
	checked := 0
	for _, row := range rows {
		f := strings.Split(row, "\t")
		if len(f) != 6 {
			t.Fatalf("bad base row %q", row)
		}
		d, ok := r.Lookup(f[0], f[1])
		if !ok {
			t.Fatalf("base declaration removed %s", row)
		}
		seen[f[0]+"."+f[1]] = true
		switch mode {
		case 0:
			if d.Kind.String() != f[2] || string(d.Unit) != f[4] {
				t.Fatalf("kind/unit drift %s: %+v", row, d)
			}
		case 1:
			if strings.Join(d.Labels.Names(), ",") != f[3] || d.Merge.String() != f[5] {
				t.Fatalf("labels/merge drift %s: %+v", row, d)
			}
		}
		checked++
	}
	if checked < 100 {
		t.Fatal("truncated baseline")
	}
	if mode == 2 {
		for _, d := range r.All() {
			if !seen[d.Component+"."+d.Name] && d.Component != obs.ComponentObs {
				t.Fatalf("new component declaration %+v", d)
			}
		}
	}
}
func TestAdv_G2_PreexistingKindAndUnit(t *testing.T)    { stability(t, 0) }
func TestAdv_G2_PreexistingMergeAndLabels(t *testing.T) { stability(t, 1) }
func TestAdv_G2_AdditionsOutsideObs(t *testing.T)       { stability(t, 2) }
func lintPlant(t *testing.T, source, target, alias string) {
	replay(t)
	d, e := filepath.Abs(localTemp(t))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(d, "go.mod"), []byte(read(t, "go.mod")), 0600); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(d, source, "plant.go")
	if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	run := func() ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "run", "./cmd/importlint", "-root", d, "-rules", filepath.Join(root(t), "tools/lint-rules/imports.txt"))
		cmd.Dir = filepath.Join(root(t), "tools/detlint")
		return cmd.CombinedOutput()
	}
	if e = os.WriteFile(p, []byte("package planted\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if out, e := run(); e != nil {
		t.Fatalf("lint clean control failed %v: %s", e, out)
	}
	body := "package planted\nimport " + alias + " \"github.com/nickstrad/mini-gateway/" + target + "\"\n"
	if e = os.WriteFile(p, []byte(body), 0600); e != nil {
		t.Fatal(e)
	}
	out, e := run()
	if e == nil || !strings.Contains(string(out), "deny") {
		t.Fatalf("forbidden import %s -> %s not rejected by deny: %v %s", source, target, e, out)
	}
}
func TestAdv_G3_AliasedCollectorImport(t *testing.T) {
	lintPlant(t, "internal/obs", "internal/obs/otlp", "renamed")
}
func TestAdv_G3_BlankComponentImport(t *testing.T) {
	lintPlant(t, "internal/admission", "internal/shell/otlphttp", "_")
}
func TestAdv_G3_AdapterImportsEngine(t *testing.T) {
	lintPlant(t, "internal/obs/otlp", "internal/proxy", "engine")
}
