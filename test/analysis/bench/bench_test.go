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
	for _, f := range files {
		body, err := os.ReadFile(sqlFile(f))
		if err != nil {
			c.t.Fatal(err)
		}
		fmt.Fprintf(&in, "\nSELECT '%s%s' AS marker;\n", markerPrefix, f)
		in.Write(body)
	}
	cmd := exec.Command(duckdbPath(), "-batch", "-bail", "-csv", ":memory:")
	cmd.Stdin = strings.NewReader(in.String())
	out, err := cmd.CombinedOutput()
	if err != nil {
		c.t.Fatalf("%v: duckdb: %v\n%s", files, err, out)
	}
	r := csv.NewReader(bytes.NewReader(out))
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		c.t.Fatalf("%v: %v\n%s", files, err, out)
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

func TestAnAAPairGivesNoDifference(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.setMargins(baseMargins + "b4,p50_ns,tls-off,tls-off-aa,tls-off-aa,not-higher,3.0,2,1000000000,2500,3000,a/a\n")
	if v := c.verdict("b4", "p50_ns", "tls-off-aa"); v["verdict"] != "no difference" {
		t.Fatalf("the A/A pair: %v", v)
	}
}

func TestAPlantedDifferenceAboveTheMarginIsFound(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.scaleLatency("b4", "tls-require", 4000)
	if v := c.verdict("b4", "p50_ns", "tls-require"); v["verdict"] != "against" {
		t.Fatalf("a 4x planted latency with a 0.5 margin: %v", v)
	}
	c.setMargins(baseMargins + "b4,p50_ns,tls-off,tls-off-aa,tls-require,higher,0.5,2,1000000000,2500,3000,planted higher\n")
	if v := c.verdict("b4", "p50_ns", "tls-require"); v["verdict"] != "in our favour" {
		t.Fatalf("the same difference declared higher: %v", v)
	}
}

func TestADifferenceBelowTheFloorIsInconclusiveAndTheFloorCanaryMissesIt(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.scaleLatency("b4", "tls-off-aa", 1500)
	c.scaleLatency("b4", "tls-require", 1100)
	c.setMargins(baseMargins + "b4,p50_ns,tls-off,tls-off-aa,tls-require,higher,0.2,2,1000000000,2500,3000,below the floor\n")
	if v := c.verdict("b4", "p50_ns", "tls-require"); v["verdict"] != "inconclusive" {
		t.Fatalf("a 10%% difference against a 50%% floor and a 20%% margin: %v", v)
	}
	c.plant = "ignore-floor"
	if v := c.verdict("b4", "p50_ns", "tls-require"); v["verdict"] == "inconclusive" {
		t.Fatalf("with the floor ignored the verdict is still inconclusive: the floor check cannot fail: %v", v)
	}
}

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

func TestComparisonArmsMustFailWithTheMechanismRemoved(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.editCSV(filepath.Join(c.run("b1", "direct", 0)["dir"], "db.csv"), func(h, r []string) []string {
		if r[0] == "backends_peak" {
			r[1] = "16"
		}
		return r
	})
	if rows := c.query("12-exact.sql"); len(rows) < 2 || rows[1][0] != "direct-within-pool" {
		t.Fatalf("a direct arm within the pool passed: %v", rows)
	}
	d := recorded(t)
	d.editCSV(filepath.Join(d.run("b1", "proxy", 0)["dir"], "db.csv"), func(h, r []string) []string {
		if r[0] == "backends_peak" {
			r[1] = "17"
		}
		return r
	})
	if rows := d.query("12-exact.sql"); len(rows) < 2 || rows[1][0] != "proxy-above-pool" {
		t.Fatalf("a proxy arm above its pool passed: %v", rows)
	}
	e := recorded(t)
	e.editCSV(filepath.Join(e.run("b2h", "off", 0)["dir"], "db.csv"), func(h, r []string) []string {
		if r[0] == "calls_bench_hot" {
			r[1] = "2"
		}
		return r
	})
	if rows := e.query("12-exact.sql"); len(rows) < 2 || rows[1][0] != "off-not-one-read-per-request" {
		t.Fatalf("a coalescer-off arm that shared reads passed: %v", rows)
	}
}

func TestTheGeneratorAgainstProxyJoinCanFail(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	c.finalLG(c.run("b4", "tls-off", 0), "sent", func(v int64) int64 { return v + 5 })
	c.finalLG(c.run("b4", "tls-off", 0), "completed", func(v int64) int64 { return v })
	if rows := c.query("11-generator-proxy.sql"); len(rows) < 2 && len(c.invalidReasons(c.run("b4", "tls-off", 0)["dir"])) == 0 {
		t.Fatal("five sends the gateway never received passed both the join and the validity rules")
	}
}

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

func TestTheEvidenceExportHasEveryColumnFilled(t *testing.T) {
	t.Parallel()
	c := recorded(t)
	rows := c.query("20-evidence.sql")
	want := []string{"id", "claim", "number", "unit", "kind", "conditions", "arms", "runs_valid", "runs_total", "spread", "aa_floor", "margin",
		"verdict", "run_dirs", "confidence", "source"}
	if len(rows) < 2 || !slices.Equal(rows[0], want) {
		t.Fatalf("evidence header %v", rows[0])
	}
	kinds := []string{"measured-real-exact", "measured-real-timed", "simulated", "derived", "model"}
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
