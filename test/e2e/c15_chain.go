package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Schema constants and timeouts for the observability chain verification harness.
const (
	// ChainResultSchema is the JSON schema identifier written into chain result files.
	ChainResultSchema = "mini-gateway/obs-chain-result"
	// ChainResultVersion is the schema version of ChainResult.
	ChainResultVersion = 1
	chainHTTPTimeout   = 5 * time.Second
)

// DuckDBPath locates the DuckDB CLI binary from DUCKDB, PATH, or the local install path.
func DuckDBPath() string {
	if p := os.Getenv("DUCKDB"); p != "" {
		return p
	}
	if p, err := exec.LookPath("duckdb"); err == nil {
		return p
	}
	return "/root/.local/bin/duckdb"
}

func chainSQLDir() (string, error) {
	root, err := moduleRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "test", "analysis"), nil
}

func quoteList(paths []string) string {
	var q []string
	for _, p := range paths {
		q = append(q, "'"+strings.ReplaceAll(p, "'", "''")+"'")
	}
	return "[" + strings.Join(q, ", ") + "]"
}

// ChainSQL runs the named SQL query under test/analysis/obs-chain/sql against
// the CSV files in runDirs via DuckDB and decodes the JSON rows into T.
func ChainSQL[T any](duck, file string, runDirs ...string) ([]T, error) {
	dir, err := chainSQLDir()
	if err != nil {
		return nil, err
	}
	views, err := os.ReadFile(filepath.Join(dir, "views.sql"))
	if err != nil {
		return nil, err
	}
	query, err := os.ReadFile(filepath.Join(dir, "obs-chain", "sql", file))
	if err != nil {
		return nil, err
	}
	var m, h, r []string
	for _, d := range runDirs {
		m, h, r = append(m, filepath.Join(d, "metrics.csv")), append(h, filepath.Join(d, "histograms.csv")), append(r, filepath.Join(d, "run.csv"))
	}
	var script bytes.Buffer
	fmt.Fprintf(&script, "SET VARIABLE metrics_files = %s;\nSET VARIABLE histograms_files = %s;\nSET VARIABLE run_files = %s;\n", quoteList(m), quoteList(h), quoteList(r))
	script.Write(views)
	script.WriteString("\n")
	script.Write(query)
	cmd := exec.Command(duck, "-no-agent", "-json", "-bail")
	cmd.Stdin = &script
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("duckdb %s: %v: %s", file, err, stderr.String())
	}
	if stderr.Len() > 0 {
		return nil, fmt.Errorf("duckdb %s: %s", file, stderr.String())
	}
	var rows []T
	body := bytes.TrimSpace(out.Bytes())
	if len(body) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("duckdb %s output: %v", file, err)
	}
	return rows, nil
}

// PromQuery executes an instant PromQL query against base/api/v1/query and
// returns the parsed vector samples.
func PromQuery(base, query string) ([]PromSample, error) {
	c := http.Client{Timeout: chainHTTPTimeout}
	resp, err := c.PostForm(strings.TrimSuffix(base, "/")+"/api/v1/query", url.Values{"query": {query}})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prometheus %d: %s", resp.StatusCode, b)
	}
	return ParsePromVector(b)
}

// ChainImages records the container image references and resolved digests used
// in an observability chain run.
type ChainImages struct {
	Refs    []string `json:"refs"`
	Digests []string `json:"digests"`
}

// ChainResult is the machine-readable report written by TestObsChain.
type ChainResult struct {
	Schema          string            `json:"schema"`
	Version         int               `json:"version"`
	Status          string            `json:"status"`
	Commit          string            `json:"commit"`
	TreeClean       bool              `json:"tree_clean"`
	Images          ChainImages       `json:"images"`
	Started         string            `json:"started"`
	Ended           string            `json:"ended"`
	DurationS       float64           `json:"duration_s"`
	LoadStart       string            `json:"load_start"`
	LoadEnd         string            `json:"load_end"`
	Scenario        map[string]any    `json:"scenario"`
	CollectorLabels []string          `json:"collector_added_labels"`
	Differences     []string          `json:"differences"`
	Timings         map[string]string `json:"timings"`
	Checks          []ChainCheck      `json:"checks"`
}

// LoadAverage returns the 1-, 5-, and 15-minute load averages from /proc/loadavg,
// or "" if unavailable.
func LoadAverage() string {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return ""
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return ""
	}
	return strings.Join(f[:3], " ")
}
