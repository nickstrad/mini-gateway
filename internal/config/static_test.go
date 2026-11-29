package config_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/proxy"
)

// TestFleetIsStaticTheEngineAndShellNeverReadTheFleetBlock proves no runtime package
// imports config or fleetsrc and engine config structs carry no fleet fields.
func TestFleetIsStaticTheEngineAndShellNeverReadTheFleetBlock(t *testing.T) {
	for _, dir := range []string{"../proxy", "../shell", "../pool", "../admission", "../retry", "../coalesce"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %v", dir, err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			file, err := parser.ParseFile(token.NewFileSet(), f, src, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range file.Imports {
				path, _ := strconv.Unquote(imp.Path.Value)
				if strings.HasSuffix(path, "/internal/config") || strings.HasSuffix(path, "/internal/obs/fleetsrc") {
					t.Errorf("%s imports %s: a running instance must not read fleet settings", f, path)
				}
			}
		}
	}
	for _, typ := range []reflect.Type{reflect.TypeFor[proxy.Config](), reflect.TypeFor[proxy.Timeouts]()} {
		for i := range typ.NumField() {
			name := strings.ToLower(typ.Field(i).Name)
			if strings.Contains(name, "fleet") || strings.Contains(name, "instances") {
				t.Errorf("%s.%s carries fleet settings into the engine", typ.Name(), typ.Field(i).Name)
			}
		}
	}
}
