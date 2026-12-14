package bench_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const envRequireDuckDB = "MG_REQUIRE_DUCKDB"

var update = flag.Bool("update", false, "rewrite the golden files under testdata/")

const marginsHeader = "bench,metric,baseline_arm,aa_arm,candidate_arm,direction,margin_ratio,min_valid_runs,window_ns,foreign_avg_mc,foreign_window_mc,claim\n"

func duckdbPath() string {
	if p, err := exec.LookPath("duckdb"); err == nil {
		return p
	}
	if home, err := os.UserHomeDir(); err == nil {
		p := filepath.Join(home, ".local", "bin", "duckdb")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func heavy(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs DuckDB over recorded campaigns; run without -short")
	}
	if duckdbPath() != "" {
		return
	}
	if os.Getenv(envRequireDuckDB) == "1" {
		t.Fatalf("%s=1 and duckdb is not on PATH or in ~/.local/bin", envRequireDuckDB)
	}
	t.Skipf("duckdb not installed; set %s=1 to make this a failure", envRequireDuckDB)
}

func extract(t *testing.T, archive string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", archive))
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	tr := tar.NewReader(gz)
	top := ""
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dest, filepath.Clean(h.Name))
		if top == "" {
			top = strings.SplitN(filepath.Clean(h.Name), string(filepath.Separator), 2)[0]
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, body, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return filepath.Join(dest, top)
}

type campaign struct {
	t       *testing.T
	dir     string
	margins string
	plant   string
}

func recorded(t *testing.T) *campaign {
	t.Helper()
	heavy(t)
	c := &campaign{t: t, dir: extract(t, "campaign.tar.gz")}
	c.setMargins(baseMargins)
	return c
}

const baseMargins = `b1,goodput_per_s,proxy,proxy-aa,direct,not-higher,0.05,2,1000000000,2500,3000,direct goodput not above the proxy's
b2h,levels,strict,strict,strict,none,0,2,1000000000,2500,3000,exact counts only
b4,p50_ns,tls-off,tls-off-aa,tls-require,not-higher,0.5,2,1000000000,2500,3000,client TLS adds less than half the median latency
b4,p99_ns,tls-off,tls-off-aa,tls-require,not-higher,2.0,2,1000000000,2500,3000,client TLS adds less than twice the p99
b5,levels,overload,overload,overload,none,0,2,1000000000,2500,3000,levels only
`

func withMargin(bench, metric, candidate, row string) string {
	var out []string
	for _, l := range strings.SplitAfter(baseMargins, "\n") {
		if strings.HasPrefix(l, bench+","+metric+",") && strings.Split(l, ",")[4] == candidate {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "") + row + "\n"
}

func (c *campaign) setMargins(rows string) {
	c.t.Helper()
	p := filepath.Join(c.t.TempDir(), "margins.csv")
	if err := os.WriteFile(p, []byte(marginsHeader+rows), 0o644); err != nil {
		c.t.Fatal(err)
	}
	c.margins = p
}

func sqlFile(name string) string { return filepath.Join("sql", name) }

func (c *campaign) query(file string) [][]string {
	c.t.Helper()
	return c.queries(file)[file]
}

const markerPrefix = "=== "

func (c *campaign) queries(files ...string) map[string][][]string {
	c.t.Helper()
	var body strings.Builder
	for _, f := range files {
		fmt.Fprintf(&body, "\nSELECT '%s%s' AS marker;\n%s", markerPrefix, f, c.file(f))
	}
	return c.script(body.String())
}

func (c *campaign) file(name string) string {
	c.t.Helper()
	b, err := os.ReadFile(sqlFile(name))
	if err != nil {
		c.t.Fatal(err)
	}
	return string(b)
}

type mutation struct {
	name, sql, file, want string
}

func (c *campaign) check(m mutation) string {
	if strings.HasPrefix(m.file, "SELECT") {
		return m.file
	}
	return c.file(m.file)
}

func (c *campaign) mutated(cases []mutation) map[string][][]string {
	c.t.Helper()
	var body strings.Builder
	for _, m := range cases {
		fmt.Fprintf(&body, "\nBEGIN TRANSACTION;\n%s\nSELECT '%s%s' AS marker;\n%s\nROLLBACK;\n", m.sql, markerPrefix, m.name, c.check(m))
	}
	return c.script(body.String())
}

func (c *campaign) failClosed(cases []mutation) {
	c.t.Helper()
	var baseline []mutation
	for _, m := range cases {
		if !slices.ContainsFunc(baseline, func(b mutation) bool { return b.file == m.file }) {
			baseline = append(baseline, mutation{name: "baseline " + strconv.Itoa(len(baseline)), file: m.file})
		}
	}
	got := c.mutated(append(baseline, cases...))
	for _, b := range baseline {
		for _, m := range cases {
			if m.file == b.file && containsCell(got[b.name], m.want) {
				c.t.Fatalf("%s already holds %q before any mutation: %v", b.file, m.want, got[b.name])
			}
		}
	}
	for _, m := range cases {
		if !containsCell(got[m.name], m.want) {
			c.t.Errorf("%s: %s returned no row holding %q (fails open): %v", m.name, m.file, m.want, got[m.name])
		}
	}
}

func containsCell(rows [][]string, want string) bool {
	for i, r := range rows {
		if i == 0 {
			continue
		}
		for _, v := range r {
			if strings.Contains(v, want) {
				return true
			}
		}
	}
	return false
}

func (c *campaign) script(body string) map[string][][]string {
	c.t.Helper()
	views, err := os.ReadFile(sqlFile("views.sql"))
	if err != nil {
		c.t.Fatal(err)
	}
	carried, err := filepath.Abs(filepath.Join("..", "..", "..", "agent_work", "chunks", "c14-bench", "evidence", "carried.csv"))
	if err != nil {
		c.t.Fatal(err)
	}
	var in strings.Builder
	fmt.Fprintf(&in, "SET memory_limit = '1GB';\nSET threads = 1;\n")
	fmt.Fprintf(&in, "SET VARIABLE root = '%s';\nSET VARIABLE margins = '%s';\nSET VARIABLE carried = '%s';\n", c.dir, c.margins, carried)
	if c.plant != "" {
		fmt.Fprintf(&in, "SET VARIABLE plant = '%s';\n", c.plant)
	}
	in.Write(views)
	in.WriteString(body)
	cmd := exec.Command(duckdbPath(), "-no-agent", "-batch", "-bail", "-csv", ":memory:")
	cmd.Stdin = strings.NewReader(in.String())
	out, err := cmd.CombinedOutput()
	if err != nil {
		c.t.Fatalf("duckdb: %v\n%s", err, out)
	}
	r := csv.NewReader(bytes.NewReader(out))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		c.t.Fatalf("%v\n%s", err, out)
	}
	res := map[string][][]string{}
	cur := ""
	for i := 0; i < len(recs); i++ {
		if len(recs[i]) == 1 && recs[i][0] == "marker" && i+1 < len(recs) && strings.HasPrefix(recs[i+1][0], markerPrefix) {
			cur = strings.TrimPrefix(recs[i+1][0], markerPrefix)
			res[cur] = [][]string{}
			i++
			continue
		}
		res[cur] = append(res[cur], recs[i])
	}
	return res
}

func (c *campaign) rows(file string) []map[string]string {
	c.t.Helper()
	recs := c.query(file)
	if len(recs) == 0 {
		return nil
	}
	var out []map[string]string
	for _, r := range recs[1:] {
		m := map[string]string{}
		for i, k := range recs[0] {
			m[k] = r[i]
		}
		out = append(out, m)
	}
	return out
}

func (c *campaign) verdict(bench, metric, candidate string) map[string]string {
	c.t.Helper()
	for _, r := range c.rows("04-verdict.sql") {
		if r["bench"] == bench && r["metric"] == metric && r["candidate_arm"] == candidate {
			return r
		}
	}
	c.t.Fatalf("no verdict row for %s %s %s", bench, metric, candidate)
	return nil
}

func (c *campaign) invalidReasons(dir string) []string {
	c.t.Helper()
	var out []string
	for _, r := range c.rows("01-validity.sql") {
		if r["dir"] == dir {
			out = append(out, r["reason"])
		}
	}
	return out
}

func (c *campaign) problems() []string {
	c.t.Helper()
	var out []string
	for _, r := range c.rows("00-inputs.sql") {
		out = append(out, r["problem"]+":"+r["arm"])
	}
	return out
}

func (c *campaign) editCSV(rel string, edit func(header []string, rec []string) []string) {
	c.t.Helper()
	p := filepath.Join(c.dir, rel)
	b, err := os.ReadFile(p)
	if err != nil {
		c.t.Fatal(err)
	}
	recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if err != nil {
		c.t.Fatal(err)
	}
	out := [][]string{recs[0]}
	for _, r := range recs[1:] {
		if e := edit(recs[0], r); e != nil {
			out = append(out, e)
		}
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.WriteAll(out); err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		c.t.Fatal(err)
	}
}

func col(header []string, name string) int { return slices.Index(header, name) }

func (c *campaign) manifest() []map[string]string {
	c.t.Helper()
	b, err := os.ReadFile(filepath.Join(c.dir, "bench.csv"))
	if err != nil {
		c.t.Fatal(err)
	}
	recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if err != nil {
		c.t.Fatal(err)
	}
	var out []map[string]string
	for _, r := range recs[1:] {
		m := map[string]string{}
		for i, k := range recs[0] {
			m[k] = r[i]
		}
		out = append(out, m)
	}
	return out
}

func (c *campaign) run(bench, arm string, rep int) map[string]string {
	c.t.Helper()
	for _, m := range c.manifest() {
		if m["bench"] == bench && m["arm"] == arm && m["rep"] == strconv.Itoa(rep) {
			return m
		}
	}
	c.t.Fatalf("no run %s/%s/%d in the manifest", bench, arm, rep)
	return nil
}

func (c *campaign) setManifest(bench, arm string, rep int, column, value string) {
	c.t.Helper()
	c.editCSV("bench.csv", func(h, r []string) []string {
		if r[col(h, "bench")] == bench && (arm == "" || r[col(h, "arm")] == arm) && (rep < 0 || r[col(h, "rep")] == strconv.Itoa(rep)) {
			r[col(h, column)] = value
		}
		return r
	})
}

func (c *campaign) scaleLatency(bench, arm string, permille int64) {
	c.t.Helper()
	for _, m := range c.manifest() {
		if m["bench"] != bench || m["arm"] != arm {
			continue
		}
		c.editCSV(filepath.Join(m["lg_dir"], "histograms.csv"), func(h, r []string) []string {
			if r[col(h, "metric")] != "latency" {
				return r
			}
			for _, k := range []string{"bucket_lo", "bucket_hi"} {
				v, _ := strconv.ParseInt(r[col(h, k)], 10, 64)
				r[col(h, k)] = strconv.FormatInt(v*permille/1000, 10)
			}
			return r
		})
	}
}

func (c *campaign) finalLG(m map[string]string, metric string, set func(v int64) int64) {
	c.t.Helper()
	last := ""
	c.editCSV(filepath.Join(m["lg_dir"], "metrics.csv"), func(h, r []string) []string {
		last = r[col(h, "flush_seq")]
		return r
	})
	c.editCSV(filepath.Join(m["lg_dir"], "metrics.csv"), func(h, r []string) []string {
		if r[col(h, "flush_seq")] == last && r[col(h, "metric")] == metric && r[col(h, "tenant")] == "" {
			v, _ := strconv.ParseInt(r[col(h, "value")], 10, 64)
			r[col(h, "value")] = strconv.FormatInt(set(v), 10)
		}
		return r
	})
}

// TestTheRecordedCampaignPassesEveryCheckAndMatchesItsGolden proves all SQL
// gate queries return zero violations and all report tables match campaign.golden.
func TestTheRecordedCampaignPassesEveryCheckAndMatchesItsGolden(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	gates := []string{"00-inputs.sql", "10-interleave.sql", "11-generator-proxy.sql", "12-exact.sql", "09-overload.sql", "14-soak.sql"}
	tables := []string{"01-validity.sql", "02-arms.sql", "03-floor.sql", "04-verdict.sql", "05-h1.sql", "06-h2.sql", "13-gobench.sql"}
	all := c.queries(append(gates, tables...)...)
	for _, f := range gates {
		if rows := all[f]; len(rows) > 1 {
			t.Fatalf("%s returned %d rows on the recorded campaign: %v", f, len(rows)-1, rows[1:])
		}
	}
	var got strings.Builder
	for _, f := range tables {
		got.WriteString("== " + f + "\n")
		for _, r := range all[f] {
			got.WriteString(strings.Join(r, ",") + "\n")
		}
	}
	golden := filepath.Join("testdata", "campaign.golden")
	if *update || os.Getenv("MG_BENCH_UPDATE") == "1" {
		if err := os.WriteFile(golden, []byte(got.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != string(want) {
		t.Fatalf("the report differs from %s; rerun with -update after checking:\n%s", golden, got.String())
	}
}

// TestAnAAPairGivesNoDifference proves comparing a baseline arm against its own
// interleaved A/A arm produces the "no difference" verdict.
func TestAnAAPairGivesNoDifference(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.setMargins(baseMargins + "b4,p50_ns,tls-off,tls-off-aa,tls-off-aa,not-higher,3.0,2,1000000000,2500,3000,a/a\n")
	if v := c.verdict("b4", "p50_ns", "tls-off-aa"); v["verdict"] != "no difference" {
		t.Fatalf("the A/A pair: %v", v)
	}
}

// TestAPlantedDifferenceAboveTheMarginIsFound proves scaling latency above the
// declared margin produces "against" under not-higher and "in our favour" under higher.
func TestAPlantedDifferenceAboveTheMarginIsFound(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.scaleLatency("b4", "tls-require", 4000)
	if v := c.verdict("b4", "p50_ns", "tls-require"); v["verdict"] != "against" {
		t.Fatalf("a 4x planted latency with a 0.5 margin: %v", v)
	}
	c.setMargins(withMargin("b4", "p50_ns", "tls-require", "b4,p50_ns,tls-off,tls-off-aa,tls-require,higher,0.5,2,1000000000,2500,3000,planted higher"))
	if v := c.verdict("b4", "p50_ns", "tls-require"); v["verdict"] != "in our favour" {
		t.Fatalf("the same difference declared higher: %v", v)
	}
}

// TestADifferenceBelowTheFloorIsInconclusiveAndTheFloorCanaryMissesIt proves an
// effect smaller than twice the A/A floor comes out "inconclusive" and that the ignore-floor canary skips it.
func TestADifferenceBelowTheFloorIsInconclusiveAndTheFloorCanaryMissesIt(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.scaleLatency("b4", "tls-off-aa", 1500)
	c.scaleLatency("b4", "tls-require", 1100)
	c.setMargins(withMargin("b4", "p50_ns", "tls-require", "b4,p50_ns,tls-off,tls-off-aa,tls-require,higher,0.2,2,1000000000,2500,3000,below the floor"))
	if v := c.verdict("b4", "p50_ns", "tls-require"); v["verdict"] != "inconclusive" {
		t.Fatalf("a 10%% difference against a 50%% floor and a 20%% margin: %v", v)
	}
	c.plant = "ignore-floor"
	if v := c.verdict("b4", "p50_ns", "tls-require"); v["verdict"] == "inconclusive" {
		t.Fatalf("with the floor ignored the verdict is still inconclusive: the floor check cannot fail: %v", v)
	}
}

// TestAThrottledRunIsRejectedAndTheLateCanaryMissesIt proves a run with 10% late
// sends fails rate and late validity checks and is excluded unless ignore-late is planted.
func TestAThrottledRunIsRejectedAndTheLateCanaryMissesIt(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	m := c.run("b4", "tls-require", 1)
	c.finalLG(m, "late", func(int64) int64 {
		var intended int64
		c.editCSV(filepath.Join(m["lg_dir"], "metrics.csv"), func(h, r []string) []string {
			if r[col(h, "metric")] == "intended" && r[col(h, "tenant")] == "" {
				intended, _ = strconv.ParseInt(r[col(h, "value")], 10, 64)
			}
			return r
		})
		return intended / 10
	})
	got := c.invalidReasons(m["dir"])
	if !slices.Contains(got, "rate") || !slices.Contains(got, "late") {
		t.Fatalf("a run with 10%% of its sends late: reasons %v", got)
	}
	before := c.verdict("b4", "p50_ns", "tls-require")["y_runs"]
	c.plant = "ignore-late"
	if got := c.invalidReasons(m["dir"]); slices.Contains(got, "rate") || slices.Contains(got, "late") {
		t.Fatalf("the late canary still rejects the run: %v", got)
	}
	if after := c.verdict("b4", "p50_ns", "tls-require")["y_runs"]; after == before {
		t.Fatalf("the canary did not change the valid runs (%s): the late rule cannot fail", after)
	}
}

// TestALoadBoundBreachIsRejected proves exceeding either the average or 10 s
// window foreign-CPU bound invalidates the run with reason "foreign-cpu".
func TestALoadBoundBreachIsRejected(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.setManifest("b4", "tls-off", 0, "foreign_avg_mc", "2600")
	if got := c.invalidReasons(c.run("b4", "tls-off", 0)["dir"]); !slices.Contains(got, "foreign-cpu") {
		t.Fatalf("a run at 2600 mc of foreign CPU against a bound of 2500: %v", got)
	}
	c.setManifest("b4", "tls-off", 1, "foreign_max10_mc", "3100")
	if got := c.invalidReasons(c.run("b4", "tls-off", 1)["dir"]); !slices.Contains(got, "foreign-cpu") {
		t.Fatalf("a run with a 10 s window at 3100 mc against a bound of 3000: %v", got)
	}
}

// TestAConfigurationThatDidNotTakeEffectIsRejected proves mismatches between
// manifest settings (pool size, client TLS, plan fingerprint) and recorded metrics invalidate the run.
func TestAConfigurationThatDidNotTakeEffectIsRejected(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.setManifest("b4", "tls-off", 0, "pool", "99")
	if got := c.invalidReasons(c.run("b4", "tls-off", 0)["dir"]); !slices.Contains(got, "gateway-config") {
		t.Fatalf("a declared pool of 99 against the gateway's 16: %v", got)
	}
	c.setManifest("b4", "tls-off", 1, "client_tls", "require")
	if got := c.invalidReasons(c.run("b4", "tls-off", 1)["dir"]); !slices.Contains(got, "tls") {
		t.Fatalf("a plain run declared TLS: %v", got)
	}
	c.setManifest("b4", "tls-off", 2, "plan_fingerprint", "0")
	if got := c.invalidReasons(c.run("b4", "tls-off", 2)["dir"]); !slices.Contains(got, "loadgen-fingerprint") {
		t.Fatalf("a load tool plan other than the declared one: %v", got)
	}
}

// TestAMissingArmTooFewValidRunsAndAMissingDirectoryFailClosed proves absent
// arms, insufficient valid runs, deleted run directories, and unmeasured metrics fail closed.
func TestAMissingArmTooFewValidRunsAndAMissingDirectoryFailClosed(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.editCSV("bench.csv", func(h, r []string) []string {
		if r[col(h, "bench")] == "b4" && r[col(h, "arm")] == "tls-require" {
			return nil
		}
		return r
	})
	if p := c.problems(); !slices.Contains(p, "missing-arm:tls-require") {
		t.Fatalf("no run of a declared arm: %v", p)
	}
	if v := c.verdict("b4", "p50_ns", "tls-require"); v["verdict"] != "invalid" {
		t.Fatalf("a verdict for an arm the report could not read: %v", v)
	}
	d := recorded(t)
	d.setMargins(strings.ReplaceAll(baseMargins, ",not-higher,0.5,2,", ",not-higher,0.5,99,"))
	if p := d.problems(); !slices.Contains(p, "too-few-valid:tls-off") {
		t.Fatalf("an arm short of 99 valid runs: %v", p)
	}
	e := recorded(t)
	m := e.run("b4", "tls-off", 0)
	if err := os.RemoveAll(filepath.Join(e.dir, m["dir"])); err != nil {
		t.Fatal(err)
	}
	if p := e.problems(); !slices.Contains(p, "run-dir-missing:tls-off") {
		t.Fatalf("a run directory named in the manifest and absent: %v", p)
	}
	if got := e.invalidReasons(m["dir"]); !slices.Contains(got, "loadgen-run-missing") || !slices.Contains(got, "gateway-run-missing") {
		t.Fatalf("the absent run is not invalid: %v", got)
	}
	f := recorded(t)
	f.setMargins(baseMargins + "b4,p50_ns,tls-off,tls-off-aa,tls-missing,higher,0.5,2,1000000000,2500,3000,no such arm\n")
	if p := f.problems(); !slices.Contains(p, "missing-arm:tls-missing") {
		t.Fatalf("a margins row naming an arm without runs: %v", p)
	}
	g := recorded(t)
	g.setMargins(baseMargins + "b4,no_such_metric,tls-off,tls-off-aa,tls-require,higher,0.5,2,1000000000,2500,3000,no rows\n")
	if p := g.problems(); !slices.Contains(p, "no-metric-rows:tls-off") {
		t.Fatalf("a margins metric with no rows: %v", p)
	}
}

// TestBlocksOfOneArmAreCaughtByTheManifestCheck proves grouping runs by arm
// instead of interleaving fails both 10-interleave.sql and 00-inputs.sql.
func TestBlocksOfOneArmAreCaughtByTheManifestCheck(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	var b4 []map[string]string
	for _, m := range c.manifest() {
		if m["bench"] == "b4" {
			b4 = append(b4, m)
		}
	}
	slices.SortFunc(b4, func(a, b map[string]string) int { return strings.Compare(a["arm"]+a["rep"], b["arm"]+b["rep"]) })
	start, _ := strconv.Atoi(b4[0]["pos"])
	for _, m := range b4 {
		p, _ := strconv.Atoi(m["pos"])
		start = min(start, p)
	}
	pos := map[string]string{}
	for i, m := range b4 {
		pos[m["dir"]] = strconv.Itoa(start + i)
	}
	c.editCSV("bench.csv", func(h, r []string) []string {
		if p, ok := pos[r[col(h, "dir")]]; ok {
			r[col(h, "pos")] = p
		}
		return r
	})
	if rows := c.query("10-interleave.sql"); len(rows) < 2 {
		t.Fatal("runs reordered into blocks of one arm passed the interleaving check")
	}
	if p := c.problems(); !slices.ContainsFunc(p, func(s string) bool { return strings.HasPrefix(s, "not-interleaved") }) {
		t.Fatalf("00-inputs.sql does not fail closed on blocks: %v", p)
	}
}

// TestTheWarmUpIsExcludedAndItsCanaryChangesTheWindows proves excluding warm-up
// flushes changes the reported window medians relative to the no-warmup canary.
func TestTheWarmUpIsExcludedAndItsCanaryChangesTheWindows(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	windows := func() map[string]string {
		out := map[string]string{}
		for _, r := range c.rows("02-arms.sql") {
			out[r["bench"]+"/"+r["arm"]+"/"+r["metric"]] = r["median"]
		}
		return out
	}
	c.setManifest("b4", "", -1, "warmup_ns", "1500000000")
	base := windows()
	c.plant = "no-warmup"
	if planted := windows(); fmt.Sprint(planted) == fmt.Sprint(base) {
		t.Fatal("including the warm-up changed no median: the warm-up exclusion cannot fail")
	}
}

// TestComparisonArmsMustFailWithTheMechanismRemoved proves 12-exact.sql catches
// direct-within-pool, proxy-above-pool, and coalescer-off read sharing.
func TestComparisonArmsMustFailWithTheMechanismRemoved(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.editCSV(filepath.Join(c.run("b1", "direct", 1)["dir"], "db.csv"), func(h, r []string) []string {
		if r[0] == "backends_peak" {
			r[1] = "16"
		}
		return r
	})
	if rows := c.query("12-exact.sql"); !containsCell(rows, "direct-within-pool") {
		t.Fatalf("a direct arm within the pool passed: %v", rows)
	}
	d := recorded(t)
	d.editCSV(filepath.Join(d.run("b1", "proxy", 0)["dir"], "db.csv"), func(h, r []string) []string {
		if r[0] == "backends_peak" {
			r[1] = "17"
		}
		return r
	})
	if rows := d.query("12-exact.sql"); !containsCell(rows, "proxy-above-pool") {
		t.Fatalf("a proxy arm above its pool passed: %v", rows)
	}
	e := recorded(t)
	e.editCSV(filepath.Join(e.run("b2h", "off", 0)["dir"], "db.csv"), func(h, r []string) []string {
		if r[0] == "calls_bench_hot" {
			r[1] = "2"
		}
		return r
	})
	if rows := e.query("12-exact.sql"); !containsCell(rows, "off-not-one-read-per-request") {
		t.Fatalf("a coalescer-off arm that shared reads passed: %v", rows)
	}
}

// TestTheGeneratorAgainstProxyJoinCanFail proves 11-generator-proxy.sql flags
// an unexplained request count gap even when both sides internally conserve counts.
func TestTheGeneratorAgainstProxyJoinCanFail(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	run := "(SELECT agw FROM r WHERE bench = 'b4' AND arm = 'tls-off' AND rep = 0)"
	lose := "UPDATE allm SET value = value - 5 WHERE rdir = " + run + " AND component = 'engine' AND tenant = '' " +
		"AND metric IN ('requests_received', 'requests_accepted', 'requests_completed') " +
		"AND flush_seq = (SELECT max(flush_seq) FROM allm WHERE rdir = " + run + ");"
	got := c.mutated([]mutation{
		{name: "validity", sql: lose, file: "SELECT reason FROM invalid WHERE dir = 'runs/b4/tls-off/r0';"},
		{name: "join", sql: lose, file: "11-generator-proxy.sql"},
		{name: "clean", file: "11-generator-proxy.sql"},
	})
	if rows := got["validity"]; len(rows) > 1 {
		t.Fatalf("five requests the gateway never received broke a validity rule, so the join is not what catches them: %v", rows)
	}
	if !containsCell(got["join"], "unexplained-difference") {
		t.Fatalf("five sends the gateway never received, with both sides conserving, passed the generator against proxy join: %v", got["join"])
	}
	if rows := got["clean"]; len(rows) > 1 {
		t.Fatalf("the unmutated campaign fails the join: %v", rows)
	}
}

// TestAPlantedLeakFailsTheOverloadLevels proves 09-overload.sql passes on the
// recorded overload runs and catches a planted per-flush goroutine leak.
func TestAPlantedLeakFailsTheOverloadLevels(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	if rows := c.query("09-overload.sql"); len(rows) > 1 {
		t.Fatalf("the recorded overload runs fail their levels: %v", rows[1:])
	}
	c.plant = "leak"
	rows := c.query("09-overload.sql")
	if len(rows) < 2 || !slices.ContainsFunc(rows[1:], func(r []string) bool { return r[0] == "level" && r[2] == "process.goroutines" }) {
		t.Fatalf("a goroutine leak of 40 per flush passed the overload levels: %v", rows)
	}
}

// TestAPlantedLeakFailsTheSoakLevels proves 14-soak.sql passes on the recorded
// soak, catches a planted goroutine leak, and rejects a segment with zero completions.
func TestAPlantedLeakFailsTheSoakLevels(t *testing.T) {
	t.Parallel()
	heavy(t)
	c := &campaign{t: t, dir: extract(t, "soak.tar.gz")}
	c.setMargins("soak,levels,segment,segment,segment,none,0,1,1000000000,2500,3000,levels only\n")
	if rows := c.query("14-soak.sql"); len(rows) > 1 {
		t.Fatalf("the recorded soak fails its levels: %v", rows[1:])
	}
	c.plant = "leak"
	if rows := c.query("14-soak.sql"); len(rows) < 2 || rows[1][0] != "level" {
		t.Fatalf("a goroutine leak passed the soak levels: %v", rows)
	}
	c.plant = ""
	c.editCSV("bench.csv", func(h, r []string) []string {
		if r[col(h, "rep")] == "0" {
			return nil
		}
		return r
	})
	for _, m := range c.manifest() {
		c.editCSV(filepath.Join(m["lg_dir"], "metrics.csv"), func(h, r []string) []string {
			if r[col(h, "metric")] == "completed" {
				r[col(h, "value")] = "0"
			}
			return r
		})
		break
	}
	if rows := c.query("14-soak.sql"); len(rows) < 2 {
		t.Fatal("a segment that answered nothing passed the soak checks")
	}
}

var benchLine = regexp.MustCompile(`^Benchmark[A-Z0-9][^\s]*\s+[0-9]+(\s+[-+]?[0-9]+(\.[0-9]+)?\s+[^\s]+)+$`)

// TestTheGoBenchmarkTextParsesUnderTheTestingFormat proves 13-gobench.sql emits
// valid Go benchmark lines with unique value-unit pairs.
func TestTheGoBenchmarkTextParsesUnderTheTestingFormat(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	rows := c.query("13-gobench.sql")
	if len(rows) < 2 {
		t.Fatal("no benchmark line")
	}
	for _, r := range rows[1:] {
		line := r[0]
		if !benchLine.MatchString(line) {
			t.Fatalf("not a Go benchmark line: %q", line)
		}
		f := strings.Fields(line)
		if n, err := strconv.Atoi(f[1]); err != nil || n < 1 || len(f)%2 != 0 {
			t.Fatalf("iterations or value-unit pairs: %q", line)
		}
		units := map[string]bool{}
		for i := 2; i < len(f); i += 2 {
			if _, err := strconv.ParseFloat(f[i], 64); err != nil || strings.ContainsAny(f[i+1], " \t") || units[f[i+1]] {
				t.Fatalf("pair %q %q in %q (a unit may appear once)", f[i], f[i+1], line)
			}
			units[f[i+1]] = true
		}
	}
	if benchLine.MatchString("BenchmarkB4/tls-off 1 12 p50-ns 13") || benchLine.MatchString("benchmarkB4 1 2 x") {
		t.Fatal("the parser accepts malformed lines: it cannot fail")
	}
}

// TestTheEvidenceExportHasEveryColumnFilled proves 20-evidence.sql exports every
// expected column with non-empty values, unique IDs, and valid kind/verdict enums.
func TestTheEvidenceExportHasEveryColumnFilled(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	rows := c.query("20-evidence.sql")
	want := []string{"id", "claim", "number", "unit", "kind", "conditions", "arms", "runs_valid", "runs_total", "spread", "aa_floor", "margin",
		"verdict", "run_dirs", "confidence", "source"}
	if len(rows) < 2 || !slices.Equal(rows[0], want) {
		t.Fatalf("evidence header %v", rows[0])
	}
	kinds := []string{"measured-real-exact", "measured-real-timed", "simulated", "derived", "model", "not-measured"}
	verdicts := []string{"in our favour", "against", "no difference", "inconclusive", "invalid", "exact", "not measured"}
	ids := map[string]bool{}
	for _, r := range rows[1:] {
		for i, v := range r {
			if strings.TrimSpace(v) == "" {
				t.Fatalf("row %s: column %s is empty: %v", r[0], want[i], r)
			}
		}
		if ids[r[0]] {
			t.Fatalf("id %s twice", r[0])
		}
		ids[r[0]] = true
		if !slices.Contains(kinds, r[4]) || !slices.Contains(verdicts, r[12]) {
			t.Fatalf("row %s: kind %q verdict %q", r[0], r[4], r[12])
		}
	}
}

const (
	b5r0LG    = "(SELECT alg FROM r WHERE bench = 'b5' AND rep = 0)"
	b4r0GW    = "(SELECT agw FROM r WHERE dir = 'runs/b4/tls-off/r0')"
	b4LG      = "(SELECT alg FROM r WHERE bench = 'b4')"
	b5GW      = "(SELECT agw FROM r WHERE bench = 'b5')"
	invalidQ  = "SELECT reason || ': ' || detail AS problem FROM invalid;"
	lastFlush = "flush_seq = (SELECT max(flush_seq) FROM allm a WHERE a.rdir = allm.rdir)"
)

// TestEveryGateFailsClosedOnAnEmptyManifest proves every SQL gate script reports
// a violation when bench.csv contains zero runs.
func TestEveryGateFailsClosedOnAnEmptyManifest(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	var cases []mutation
	for _, f := range []string{"00-inputs.sql", "01-validity.sql", "09-overload.sql", "10-interleave.sql", "14-soak.sql"} {
		cases = append(cases, mutation{name: "empty manifest " + f, sql: "DELETE FROM manifest;", file: f, want: "bench.csv names no run"})
	}
	for _, f := range []string{"11-generator-proxy.sql", "12-exact.sql"} {
		cases = append(cases, mutation{name: "empty manifest " + f, sql: "DELETE FROM manifest;", file: f, want: "empty-manifest"})
	}
	c.failClosed(cases)
}

// TestMissingLoadToolAndGatewayEvidenceInvalidatesTheRun proves missing loadgen
// or gateway counters, clamped histograms, bad CPU strings, or stale configs invalidate runs.
func TestMissingLoadToolAndGatewayEvidenceInvalidatesTheRun(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.failClosed([]mutation{
		{name: "no load tool rows", sql: "DELETE FROM allm WHERE component = 'loadgen' AND rdir = " + b5r0LG + ";", file: invalidQ,
			want: "loadgen-metrics-missing: no load tool metric rows"},
		{name: "no load tool rows at all", sql: "DELETE FROM allm WHERE component = 'loadgen';", file: "SELECT bench, arm, rep FROM r WHERE dir NOT IN (SELECT dir FROM invalid) UNION ALL SELECT 'every run invalid', '', -1 WHERE NOT EXISTS (SELECT 1 FROM valid);",
			want: "every run invalid"},
		{name: "no target rate", sql: "DELETE FROM allm WHERE metric = 'target_rate';", file: invalidQ, want: "loadgen-config: target rate ?"},
		{name: "no sent", sql: "DELETE FROM allm WHERE component = 'loadgen' AND metric = 'sent';", file: invalidQ, want: "no value for sent"},
		{name: "an outcome row missing", sql: "DELETE FROM allm WHERE component = 'loadgen' AND metric = 'completed' AND outcome = 'lost' AND rdir IN " + b4LG + ";",
			file: invalidQ, want: "completed{ok,refused,db-error,lost}"},
		{name: "no clamp counters", sql: "DELETE FROM allm WHERE metric LIKE 'latency%clamped%' AND rdir IN " + b4LG + ";", file: invalidQ, want: "latency_clamped_*"},
		{name: "a sample above the histogram", sql: "UPDATE allm SET value = 3 WHERE metric = 'latency_clamped_high' AND rdir IN " + b4LG + " AND " + lastFlush + ";",
			file: invalidQ, want: "latency-out-of-range"},
		{name: "the quiet tenant successes missing", sql: "DELETE FROM allm WHERE metric = 'tenant_completed' AND tenant = 'tenant1';", file: invalidQ,
			want: "loadgen-conservation: tenants"},
		{name: "tenant refusals above the total", sql: "UPDATE allm SET value = value + 99999 WHERE metric = 'tenant_completed' AND outcome = 'refused';",
			file: invalidQ, want: "loadgen-conservation: tenants"},
		{name: "the flooder refusals missing", sql: "DELETE FROM allm WHERE metric = 'tenant_completed' AND tenant = 'tenant0' AND outcome = 'refused';",
			file: invalidQ, want: "loadgen-conservation: tenants"},
		{name: "a gateway counter missing", sql: "DELETE FROM allm WHERE rdir = " + b4r0GW + " AND metric = 'requests_shed';", file: invalidQ,
			want: "gateway-metrics-missing: no value for requests_shed"},
		{name: "no gateway rows", sql: "DELETE FROM allm WHERE rdir = " + b4r0GW + ";", file: invalidQ, want: "gateway-metrics-missing: no gateway metric rows"},
		{name: "an unknown 10 s foreign CPU", sql: "UPDATE manifest SET foreign_max10_mc = 'x' WHERE dir = 'runs/b4/tls-off/r0';", file: invalidQ, want: "foreign-cpu"},
		{name: "a manifest value missing", sql: "UPDATE manifest SET pool = '' WHERE dir = 'runs/b4/tls-off/r1';", file: invalidQ, want: "manifest: no value for pool"},
		{name: "a queue rule that did not take effect", sql: "UPDATE manifest SET queue_rule = 'control-law' WHERE dir = 'runs/b4/tls-off/r2';", file: invalidQ,
			want: "gateway-config"},
	})
}

// TestMissingHeadlineAndOverloadEvidenceFailsItsGate proves missing DB counters,
// process/queue gauges, or post-fix queue peaks above capacity fail their respective SQL gates.
func TestMissingHeadlineAndOverloadEvidenceFailsItsGate(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	direct := "(SELECT alg FROM r WHERE bench = 'b1' AND arm = 'direct')"
	c.failClosed([]mutation{
		{name: "no backends", sql: "DELETE FROM db WHERE key = 'backends_peak';", file: "12-exact.sql", want: "backends-missing"},
		{name: "no hot reads", sql: "DELETE FROM db WHERE key = 'calls_bench_hot';", file: "12-exact.sql", want: "hot-reads-missing"},
		{name: "no hot reads in the inputs", sql: "DELETE FROM db WHERE key = 'calls_bench_hot';", file: "00-inputs.sql", want: "has no value for hot_reads"},
		{name: "the direct arm refuses nobody", sql: "UPDATE allm SET value = 0 WHERE metric = 'connect_failures' AND rdir IN " + direct +
			"; UPDATE allm SET value = 500 WHERE metric = 'conns_open' AND rdir IN " + direct + ";", file: "12-exact.sql", want: "direct-refused-nobody"},
		{name: "no max_connections", sql: "DELETE FROM db WHERE key = 'max_connections';", file: "12-exact.sql", want: "no-max-connections"},
		{name: "no goroutine gauge", sql: "DELETE FROM allm WHERE component = 'process' AND metric = 'goroutines' AND rdir IN " + b5GW + ";",
			file: "09-overload.sql", want: "missing-point"},
		{name: "no process gauges", sql: "DELETE FROM allm WHERE component = 'process';", file: "09-overload.sql", want: "missing-point"},
		{name: "no admission peak", sql: "DELETE FROM allm WHERE component = 'admission' AND metric = 'queued_peak';", file: "09-overload.sql",
			want: "admission-above-capacity"},
		{name: "no engine queue gauges", sql: "DELETE FROM allm WHERE component = 'engine' AND metric IN ('requests_queued_peak', 'queue_capacity');",
			file: "09-overload.sql", want: "queue-above-capacity"},
		{name: "a campaign measured after the fix", sql: "UPDATE manifest SET campaign = 'main-20261201T000000Z';", file: "09-overload.sql",
			want: "257 > 256"},
		{name: "two above the capacity before the fix", sql: "UPDATE allm SET value = 258 WHERE metric = 'requests_queued_peak' AND rdir IN " + b5GW + ";",
			file: "09-overload.sql", want: "258 > 256"},
		{name: "no requests received", sql: "DELETE FROM allm WHERE component = 'engine' AND metric = 'requests_received';", file: "11-generator-proxy.sql",
			want: "missing-input"},
		{name: "no sent", sql: "DELETE FROM allm WHERE component = 'loadgen' AND metric = 'sent';", file: "11-generator-proxy.sql", want: "missing-input"},
		{name: "an unknown arm kind", sql: "UPDATE manifest SET kind = 'other' WHERE dir = 'runs/b4/tls-off/r0';", file: "11-generator-proxy.sql",
			want: "unknown-kind"},
	})
}

// TestHostileManifestAndMarginsValuesFailTheInputs proves malformed commit hashes,
// missing or inconsistent order seeds, mixed TLS key types, and duplicate margin rows fail 00-inputs.sql.
func TestHostileManifestAndMarginsValuesFailTheInputs(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.failClosed([]mutation{
		{name: "not a commit", sql: "UPDATE manifest SET margins_commit = 'this-is-not-a-commit';", file: "00-inputs.sql", want: "not a 40-digit"},
		{name: "the zero commit", sql: "UPDATE manifest SET margins_commit = repeat('0', 40) WHERE rep = '0';", file: "00-inputs.sql", want: "margins commits"},
		{name: "no commit", sql: "UPDATE manifest SET margins_commit = NULL WHERE rep = '1';", file: "00-inputs.sql", want: "records no margins commit"},
		{name: "no order seed", sql: "UPDATE manifest SET order_seed = '';", file: "00-inputs.sql", want: "order seed"},
		{name: "no order seed in the interleaving", sql: "UPDATE manifest SET order_seed = 'x' WHERE dir = 'runs/b4/tls-off/r0';", file: "10-interleave.sql",
			want: "order seed"},
		{name: "two order seeds", sql: "UPDATE manifest SET order_seed = '7' WHERE dir = 'runs/b4/tls-off/r0';", file: "10-interleave.sql", want: "order seed"},
		{name: "two key types", sql: "UPDATE manifest SET key_type = CASE WHEN rep = '0' THEN 'RSA-2048' ELSE key_type END WHERE bench = 'b4';",
			file: "00-inputs.sql", want: "key-type"},
		{name: "a duplicate margins row", sql: "INSERT INTO margins SELECT * FROM margins WHERE bench = 'b4' AND metric = 'p50_ns';", file: "00-inputs.sql",
			want: "duplicate-margins"},
		{name: "a row without a directory", sql: "UPDATE manifest SET dir = NULL WHERE dir = 'runs/b4/tls-off/r0';", file: "00-inputs.sql", want: "no-dir"},
	})
}

// TestTheSoakFailsClosedOnMissingGaugesAndRuns proves 14-soak.sql fails closed
// when FD gauges, tenant churn counters, soak rows, or valid segments are missing.
func TestTheSoakFailsClosedOnMissingGaugesAndRuns(t *testing.T) {
	t.Parallel()
	heavy(t)
	c := &campaign{t: t, dir: extract(t, "soak.tar.gz")}
	c.setMargins("soak,levels,segment,segment,segment,none,0,1,1000000000,2500,3000,levels only\n")
	c.failClosed([]mutation{
		{name: "no fd gauge", sql: "DELETE FROM allm WHERE component = 'process' AND metric = 'open_fds';", file: "14-soak.sql", want: "missing-point"},
		{name: "no churn counter", sql: "DELETE FROM allm WHERE metric = 'tenants_removed';", file: "14-soak.sql", want: "no-churn"},
		{name: "no soak run", sql: "UPDATE manifest SET bench = 'other';", file: "14-soak.sql", want: "no-soak-run"},
		{name: "no valid segment", sql: "DELETE FROM allm WHERE component = 'loadgen';", file: "14-soak.sql", want: "no-valid-segment"},
	})
}

// TestGoodputIsMeasuredWithoutAWarmUpAndItsWindowIsRequired proves goodput
// computes when warmup_ns is 0 and runs with only one post-warmup flush fail with no-window.
func TestGoodputIsMeasuredWithoutAWarmUpAndItsWindowIsRequired(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	got := c.mutated([]mutation{
		{name: "goodput", sql: "UPDATE manifest SET warmup_ns = '0' WHERE bench = 'b4';",
			file: "SELECT 'b4 goodput runs ' || count(*) AS n FROM run_values WHERE metric = 'goodput_per_s' AND bench = 'b4';"},
		{name: "windowed", file: "SELECT bench FROM windowed_benches ORDER BY bench;"},
	})
	if !containsCell(got["goodput"], "b4 goodput runs 9") {
		t.Fatalf("b4 run without a warm-up lost its goodput values: %v", got["goodput"])
	}
	if !containsCell(got["windowed"], "b1") {
		t.Fatalf("b1's only margins metric is goodput and b1 is not checked for a window: %v", got["windowed"])
	}
	if reasons := c.invalidReasons("runs/b1/direct/r0"); !slices.Contains(reasons, "no-window") {
		t.Fatalf("the fixture's b1 direct rep 0 has one flush after its warm-up and no window, and is valid: %v", reasons)
	}
}

// TestADuplicateMarginsRowIsAnInputProblem proves duplicate (bench, metric,
// baseline, candidate) rows in margins.csv report duplicate-margins.
func TestADuplicateMarginsRowIsAnInputProblem(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.setMargins(baseMargins + "b4,p50_ns,tls-off,tls-off-aa,tls-require,higher,0.5,2,1000000000,2500,3000,the same comparison twice\n")
	if p := c.problems(); !slices.Contains(p, "duplicate-margins:tls-require") {
		t.Fatalf("two margins rows for one comparison: %v", p)
	}
}

// TestArbitrationMissingInputs proves validity, input, and overload SQL checks
// fail closed when arm histograms, TLS counters, tenant rows, limit gauges, or manifest fields are omitted.
func TestArbitrationMissingInputs(t *testing.T) {
	c := recorded(t)
	c.failClosed([]mutation{
		{"arm histograms", "DELETE FROM allh WHERE rdir IN (SELECT alg FROM r WHERE bench='b4' AND arm='tls-require');", "01-validity.sql", "required-input"},
		{"invalid verdict", "DELETE FROM allh WHERE rdir IN (SELECT alg FROM r WHERE bench='b4' AND arm='tls-require');", "00-inputs.sql", "invalid-verdict"},
		{"TLS off counter", "DELETE FROM allm WHERE component='wire' AND metric='client_tls_completed' AND rdir IN (SELECT agw FROM r WHERE client_tls='off');", "01-validity.sql", "required-input"},
		{"unknown TLS", "UPDATE manifest SET client_tls='prefer' WHERE bench='b4';", "01-validity.sql", "manifest-domain"},
		{"whole tenant in one run", "DELETE FROM allm WHERE component='loadgen' AND tenant='tenant0' AND rdir IN (SELECT alg FROM r WHERE bench='b4' AND arm='tls-off' AND rep=0);", "00-inputs.sql", "missing-input"},
		{"tenant clamps", "DELETE FROM allm WHERE metric LIKE 'tenant_latency%clamped%';", "01-validity.sql", "required-input"},
		{"adaptive limits", "DELETE FROM allm WHERE component='admission' AND metric IN ('limit_lowest','limit_ceiling','limit_decreases','limit_time_at_floor');", "01-validity.sql", "required-input"},
		{"boolean", "UPDATE manifest SET closed_loop='yes';", "01-validity.sql", "manifest"},
		{"queue identity", "UPDATE manifest SET start_unix_ns='1796100000000000000';", "09-overload.sql", "queue-above-capacity"},
		{"queue commit", "UPDATE manifest SET margins_commit=repeat('a',40);", "09-overload.sql", "queue-above-capacity"},
		{"null detail", "DELETE FROM allm WHERE component='process' AND metric='goroutines';", "SELECT detail FROM (" + strings.TrimSuffix(strings.TrimSpace(c.file("09-overload.sql")), ";") + ") WHERE check_name='goroutines-after-load';", "missing"},
	})
}

// TestArbitrationInputDomains proves SQL checks reject NULL metrics/histograms,
// missing CPU rows, and out-of-domain manifest or margins values.
func TestArbitrationInputDomains(t *testing.T) {
	c := recorded(t)
	c.failClosed([]mutation{
		{"one first-flush config missing", "DELETE FROM allm WHERE component='coalescer' AND metric='mode' AND rdir IN " + b4r0GW + " AND flush_seq=0;", "00-inputs.sql", "missing-input"},
		{"CPU file rows", "DELETE FROM cpu;", "01-validity.sql", "required-input"},
		{"NULL metric", "UPDATE allm SET value=NULL WHERE metric='tenant_latency_clamped_low';", "01-validity.sql", "required-input"},
		{"NULL histogram", "UPDATE allh SET count=NULL WHERE metric='latency';", "01-validity.sql", "required-input"},
		{"manifest blank boolean", "UPDATE manifest SET closed_loop='';", "01-validity.sql", "manifest"},
		{"manifest NULL boolean", "UPDATE manifest SET closed_loop=NULL;", "01-validity.sql", "manifest"},
		{"manifest profile", "UPDATE manifest SET profile='unknown';", "01-validity.sql", "manifest-domain"},
		{"margins direction", "UPDATE margins SET direction='unknown';", "00-inputs.sql", "margins-domain"},
		{"margins NULL minimum", "UPDATE margins SET min_valid_runs=NULL;", "00-inputs.sql", "margins-domain"},
		{"margins missing window", "UPDATE margins SET window_ns=0;", "00-inputs.sql", "margins-domain"},
	})
}

// TestArbitrationReportRejectsAnEmptyHistogramArm proves bench.sh report mode
// exits non-zero with invalid-verdict when an arm's histogram files contain only headers.
func TestArbitrationReportRejectsAnEmptyHistogramArm(t *testing.T) {
	heavy(t)
	c := &campaign{t: t, dir: extract(t, "../../../../agent_work/chunks/c14-bench/campaign/main.tar.gz")}
	c.editCSV("bench.csv", func(h, r []string) []string {
		if r[slices.Index(h, "bench")] != "b4" {
			return nil
		}
		return r
	})
	entries, err := os.ReadDir(filepath.Join(c.dir, "runs"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "b4" {
			if err := os.RemoveAll(filepath.Join(c.dir, "runs", e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	script, err := filepath.Abs("../../../scripts/bench.sh")
	if err != nil {
		t.Fatal(err)
	}
	run := func() (string, error) {
		cmd := exec.Command("bash", script)
		for _, e := range os.Environ() {
			if !strings.HasPrefix(e, "BENCH_") {
				cmd.Env = append(cmd.Env, e)
			}
		}
		cmd.Env = append(cmd.Env, "BENCH_REPORT="+c.dir)
		b, err := cmd.CombinedOutput()
		return string(b), err
	}
	if out, err := run(); err != nil || !strings.Contains(out, "VERDICT: PASS") {
		t.Fatalf("baseline: %v\n%s", err, out)
	}
	err = filepath.WalkDir(filepath.Join(c.dir, "runs", "b4", "tls-require"), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() != "histograms.csv" {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(p, bytes.SplitAfterN(b, []byte("\n"), 2)[0], 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := run()
	if err == nil || !strings.Contains(out, "invalid-verdict") || !strings.Contains(out, "VERDICT: FAIL") {
		t.Fatalf("missing histogram arm accepted: %v\n%s", err, out)
	}
}

// TestArbitrationEvidenceRejectsAMissingCalibration proves 20-evidence.sql fails
// closed when an expected calibration JSON file is absent.
func TestArbitrationEvidenceRejectsAMissingCalibration(t *testing.T) {
	c := recorded(t)
	if err := os.Remove(filepath.Join(c.dir, "calibration", "calib-end.json")); err != nil {
		t.Fatal(err)
	}
	carried, err := filepath.Abs("../../../agent_work/chunks/c14-bench/evidence/carried.csv")
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("SET threads=1; SET memory_limit='1GB'; SET VARIABLE root='%s'; SET VARIABLE margins='%s'; SET VARIABLE carried='%s';\n", c.dir, c.margins, carried) + c.file("views.sql") + c.file("20-evidence.sql")
	cmd := exec.Command(duckdbPath(), "-no-agent", "-batch", "-bail", ":memory:")
	cmd.Stdin = strings.NewReader(body)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "missing evidence input: calibration calib/end") {
		t.Fatalf("missing calibration: %v\n%s", err, out)
	}
}
