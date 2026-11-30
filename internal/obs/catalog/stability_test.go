package catalog_test

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/catalog"
)

var updateBase = flag.Bool("update-base-registry", false, "rewrite testdata/base-registry.txt from the current catalog")

const baseRegistryFile = "base-registry.txt"

func registryLine(d obs.MetricDesc) string {
	return strings.Join([]string{d.Component, d.Name, d.Kind.String(), strings.Join(d.Labels.Names(), ","), string(d.Unit), d.Merge.String()}, "\t")
}

func registryLines(t testing.TB) []string {
	t.Helper()
	reg, err := catalog.Registry()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range reg.All() {
		out = append(out, registryLine(d))
	}
	return out
}

func stabilityProblems(base, now []string) []string {
	var problems []string
	for _, b := range base {
		if !slices.Contains(now, b) {
			problems = append(problems, "changed or removed: "+b)
		}
	}
	for _, n := range now {
		if slices.Contains(base, n) {
			continue
		}
		if !strings.HasPrefix(n, obs.ComponentObs+"\t") {
			problems = append(problems, "added outside component obs: "+n)
		}
	}
	return problems
}

// TestEveryBaseDeclarationIsUnchangedAndAdditionsAreUnderObs proves that adding
// the OTLP exporter left all existing component metric declarations unchanged
// and added new declarations only under ComponentObs.
func TestEveryBaseDeclarationIsUnchangedAndAdditionsAreUnderObs(t *testing.T) {
	path := filepath.Join("testdata", baseRegistryFile)
	now := registryLines(t)
	if *updateBase {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Join(now, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	base := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(base) < 100 {
		t.Fatalf("the base registry list holds %d lines; it cannot be the whole catalog", len(base))
	}
	for _, p := range stabilityProblems(base, now) {
		t.Error(p)
	}
}

// TestTheStabilityRuleCatchesAChangedKindAndAComponentAddition proves that
// stabilityProblems rejects modified declarations and additions outside obs
// while accepting new obs declarations.
func TestTheStabilityRuleCatchesAChangedKindAndAComponentAddition(t *testing.T) {
	base := []string{"pool\tconnections_open\tgauge\t\tcount\tsum", "obs\tpublishes\tcounter\t\tcount\tsum"}
	changed := []string{"pool\tconnections_open\tcounter\t\tcount\tsum", "obs\tpublishes\tcounter\t\tcount\tsum"}
	if len(stabilityProblems(base, changed)) == 0 {
		t.Fatal("a changed kind passed the stability rule")
	}
	added := append(slices.Clone(base), "pool\tnew_thing\tcounter\t\tcount\tsum")
	if len(stabilityProblems(base, added)) == 0 {
		t.Fatal("a pool addition passed the stability rule")
	}
	obsAdded := append(slices.Clone(base), "obs\totlp_new\tcounter\t\tcount\tsum")
	if p := stabilityProblems(base, obsAdded); len(p) != 0 {
		t.Fatalf("an obs addition was refused: %v", p)
	}
}
