package otlp_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var netImporters = map[string][]string{
	"net/http": {"cmd/", "internal/mgctl", "internal/shell/otlphttp", "internal/shell", "test/"},
	"net": {"cmd/", "internal/mgctl", "internal/shell/otlphttp", "internal/shell", "test/", "internal/config", "internal/config/certtest",
		"internal/loadgen/live", "internal/loadgen/loadgentest"},
}

func allowedAt(dir string, allowed []string) bool {
	return slices.ContainsFunc(allowed, func(a string) bool {
		if strings.HasSuffix(a, "/") {
			return strings.HasPrefix(dir+"/", a)
		}
		return dir == a
	})
}

func netImportProblems(t *testing.T, root string) []string {
	t.Helper()
	var problems []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "tools", "agent_work", "vendor", "testdata", "_site":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		rel = filepath.ToSlash(rel)
		for _, im := range f.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			if allowed, ok := netImporters[p]; ok && !allowedAt(rel, allowed) {
				problems = append(problems, rel+" imports "+p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

// TestOnlyTheRunnerTheShellCmdAndTestsImportNetHTTP proves that non-test code
// imports net and net/http only in the designated shell, CLI, config, loadgen,
// and test packages—never inside the deterministic OTLP core or components.
func TestOnlyTheRunnerTheShellCmdAndTestsImportNetHTTP(t *testing.T) {
	if p := netImportProblems(t, filepath.Join("..", "..", "..")); len(p) != 0 {
		t.Fatalf("network imports outside the allowed packages: %v", p)
	}
}

// TestThePlantedNetImportIsCaught proves that the import checker detects a
// forbidden net/http import placed inside internal/obs/otlp.
func TestThePlantedNetImportIsCaught(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "internal", "obs", "otlp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package otlp\n\nimport _ \"net/http\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := netImportProblems(t, root); len(p) != 1 {
		t.Fatalf("a planted net/http import in the core gave %v", p)
	}
}
