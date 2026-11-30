package adv_test

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var root = "../../.."
var sqlOnce sync.Once
var sqlDir, sqlDB string
var sqlErr error

func read(t *testing.T, path string) string {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(root, path))
	if e != nil {
		t.Fatal(e)
	}
	return string(b)
}
func sqlCommand(db, query string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "duckdb", "-batch", "-bail", "-json", db)
	c.Stdin = strings.NewReader("SET threads=1; SET memory_limit='512MB';\n" + query)
	return c.CombinedOutput()
}
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
func initSQL() {
	sqlDir, sqlErr = os.MkdirTemp(".", ".scratch-")
	if sqlErr != nil {
		return
	}
	sqlDir, _ = filepath.Abs(sqlDir)
	f, e := os.Open(filepath.Join(root, "test/analysis/bench/testdata/campaign.tar.gz"))
	if e != nil {
		sqlErr = e
		return
	}
	defer f.Close()
	z, e := gzip.NewReader(f)
	if e != nil {
		sqlErr = e
		return
	}
	defer z.Close()
	tr := tar.NewReader(z)
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			sqlErr = e
			return
		}
		p := filepath.Join(sqlDir, h.Name)
		if !strings.HasPrefix(p, sqlDir+string(os.PathSeparator)) {
			sqlErr = fmt.Errorf("unsafe tar path")
			return
		}
		if h.Typeflag == tar.TypeDir {
			os.MkdirAll(p, 0755)
			continue
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0755)
		o, e := os.Create(p)
		if e != nil {
			sqlErr = e
			return
		}
		_, e = io.Copy(o, tr)
		o.Close()
		if e != nil {
			sqlErr = e
			return
		}
	}
	sqlDB = filepath.Join(sqlDir, "attack.duckdb")
	v, e := os.ReadFile(filepath.Join(root, "test/analysis/bench/sql/views.sql"))
	if e != nil {
		sqlErr = e
		return
	}
	m, _ := filepath.Abs(filepath.Join(root, "test/analysis/bench/margins.csv"))
	q := "SET VARIABLE root=" + quote(filepath.Join(sqlDir, "td-main")) + "; SET VARIABLE margins=" + quote(m) + ";" + string(v) + " UPDATE margins SET foreign_avg_mc=1000000, foreign_window_mc=1000000,min_valid_runs=1;"
	b, e := sqlCommand(sqlDB, q)
	if e != nil {
		sqlErr = fmt.Errorf("fixture SQL: %v %s", e, b)
	}
}
func query(t *testing.T, mutation, selectSQL string) []map[string]any {
	t.Helper()
	replay(t)
	sqlOnce.Do(initSQL)
	if sqlErr != nil {
		t.Fatal(sqlErr)
	}
	b, e := sqlCommand(sqlDB, "SET VARIABLE root="+quote(filepath.Join(sqlDir, "td-main"))+"; BEGIN TRANSACTION;"+mutation+"\n"+selectSQL+"\nROLLBACK;")
	if e != nil {
		t.Fatalf("SQL execution error (harness/setup, not claim): %v %s", e, b)
	}
	var rows []map[string]any
	if len(strings.TrimSpace(string(b))) > 0 {
		if e = json.Unmarshal(b, &rows); e != nil {
			t.Fatalf("decode: %v %s", e, b)
		}
	}
	return rows
}
func rejects(t *testing.T, mutation, q, why string) {
	t.Helper()
	if r := query(t, "", q); len(r) > 0 {
		t.Fatalf("fixture already violates target check before attack: %d rows, first=%v", len(r), r[0])
	}
	if r := query(t, mutation, q); len(r) == 0 {
		t.Fatalf("%s: check returned zero violations", why)
	}
}
func accepts(t *testing.T, mutation, q, why string) {
	t.Helper()
	if r := query(t, mutation, q); len(r) != 0 {
		t.Fatalf("%s: %d unexpected rows; first=%v", why, len(r), r[0])
	}
}
func checkSQL(t *testing.T, name string) string {
	return read(t, "test/analysis/bench/sql/"+name+".sql")
}
func TestMain(m *testing.M) {
	code := m.Run()
	if sqlDir != "" {
		os.RemoveAll(sqlDir)
	}
	os.Exit(code)
}

func TestAdv_6_MissingReceivedCounter(t *testing.T) {
	rejects(t, "DELETE FROM allm WHERE component='engine' AND metric='requests_received';", checkSQL(t, "11-generator-proxy"), "missing received counter must fail closed")
}
func TestAdv_6_MissingSentCounter(t *testing.T) {
	rejects(t, "DELETE FROM allm WHERE component='loadgen' AND metric='sent';", checkSQL(t, "11-generator-proxy"), "missing sent counter must fail closed")
}
func TestAdv_6_OneExtraGatewayRequest(t *testing.T) {
	rejects(t, "UPDATE allm SET value=value+1 WHERE component='engine' AND metric IN ('requests_received','requests_rejected');", checkSQL(t, "11-generator-proxy"), "one unexplained extra gateway request")
}

// These construct an independent synthetic arm summary and execute the actual verdict view.
func verdict(t *testing.T, x, a, y, margin float64, want string) {
	t.Helper()
	setup := fmt.Sprintf(`DROP VIEW arm_stats; CREATE TABLE arm_stats AS SELECT 'adv' bench, arm, 'p99_ns' metric, 11 runs_valid, med, med lo, med hi, med worst_window FROM (VALUES ('base',%g),('aa',%g),('candidate',%g)) x(arm,med); DELETE FROM margins; INSERT INTO margins VALUES ('adv','p99_ns','base','aa','candidate','lower',%g,10,1000000000,500,1500,'synthetic adversarial claim'); UPDATE manifest SET bench='adv';`, x, a, y, margin)
	r := query(t, setup, "SELECT verdict FROM verdicts;")
	if len(r) != 1 || r[0]["verdict"] != want {
		t.Fatalf("base=%g aa=%g candidate=%g margin=%g: want %s got %v", x, a, y, margin, want, r)
	}
}
func TestAdv_7_IdenticalPairNonzeroScale(t *testing.T) {
	verdict(t, 1000, 1000, 1000, .2, "no difference")
}
func TestAdv_7_FloorTranslationInvariant(t *testing.T) {
	r := query(t, "UPDATE allh SET bucket_hi=bucket_hi+1234567,bucket_lo=bucket_lo+1234567;", "SELECT * FROM floor WHERE floor < 0 OR floor IS NULL;")
	if len(r) > 0 {
		t.Fatalf("invalid A/A floors after constant translation: %v", r)
	}
}
func TestAdv_7_EveryTimedMetricHasPublishedFloor(t *testing.T) {
	rows := evidence(t)
	floor := map[string]bool{}
	for _, r := range rows {
		if strings.HasSuffix(r["id"], ".aa_floor") {
			floor[strings.Split(r["id"], ".")[0]] = true
		}
	}
	for _, r := range rows {
		parts := strings.Split(r["source"], "margins row ")
		if len(parts) > 1 && !floor[strings.Fields(parts[1])[0]] {
			t.Fatalf("timed row %s lacks benchmark floor", r["id"])
		}
	}
}
func TestAdv_8_EqualityAtTwiceFloor(t *testing.T)       { verdict(t, 100, 110, 50, .2, "inconclusive") }
func TestAdv_8_ExactMarginCountsAsFound(t *testing.T)   { verdict(t, 100, 100, 80, .2, "in our favour") }
func TestAdv_8_AboveFloorAgainstDirection(t *testing.T) { verdict(t, 100, 101, 150, .2, "against") }
func TestAdv_9_NullForeignWindow(t *testing.T) {
	rejects(t, "UPDATE manifest SET foreign_max10_mc='not-a-number';", "SELECT * FROM invalid WHERE reason='foreign-cpu';", "unknown 10-second foreign CPU cannot be accepted")
}
func TestAdv_9_MissingRateMetric(t *testing.T) {
	rejects(t, "DELETE FROM allm WHERE component='loadgen' AND metric='target_rate';", "SELECT * FROM invalid WHERE reason IN ('rate','loadgen-config');", "unverifiable achieved-rate gate")
}
func TestAdv_9_NoLoadgenMetricRows(t *testing.T) {
	accepts(t, "DELETE FROM allm WHERE component='loadgen';", "SELECT bench,arm,rep FROM valid;", "runs with no generator metrics must all be invalid")
}
func TestAdv_10_DuplicatePosition(t *testing.T) {
	rejects(t, "UPDATE manifest SET pos='0';", "SELECT * FROM interleave;", "different runs sharing position")
}
func TestAdv_10_MissingRepInterior(t *testing.T) {
	rejects(t, "UPDATE margins SET min_valid_runs=3; DELETE FROM manifest WHERE rep='1';", "SELECT * FROM problems WHERE problem='too-few-valid';", "hole in repetition numbering")
}
func TestAdv_10_UnknownOrderSeed(t *testing.T) {
	rejects(t, "UPDATE manifest SET order_seed='';", "SELECT * FROM problems WHERE problem='not-interleaved';", "recorded order has no seed for replay")
}
func TestAdv_11_UnknownMarginsCommit(t *testing.T) {
	rejects(t, "UPDATE manifest SET margins_commit='this-is-not-a-commit';", "SELECT * FROM problems WHERE problem='margins-not-declared';", "nonexistent margins commit cannot establish prior declaration")
}
func TestAdv_11_MixedMarginsCommits(t *testing.T) {
	rejects(t, "UPDATE manifest SET margins_commit=CASE WHEN rep='0' THEN '0000000000000000000000000000000000000000' ELSE margins_commit END;", "SELECT * FROM problems WHERE problem='margins-not-declared';", "mixed unresolved margins identities")
}
func TestAdv_11_RecordedCommitPrecedesRun(t *testing.T) {
	replay(t)
	rows, e := csv.NewReader(strings.NewReader(archiveMember(t, "agent_work/chunks/c14-bench/campaign/main.tar.gz", "main/bench.csv"))).ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	cols := map[string]int{}
	for i, k := range rows[0] {
		cols[k] = i
	}
	cache := map[string]int64{}
	for _, r := range rows[1:] {
		sha := r[cols["margins_commit"]]
		sec, ok := cache[sha]
		if !ok {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			c := exec.CommandContext(ctx, "git", "show", "-s", "--format=%ct", sha)
			c.Dir = root
			b, e := c.Output()
			cancel()
			if e != nil {
				t.Fatalf("recorded margins commit %s cannot resolve: %v", sha, e)
			}
			fmt.Sscan(string(b), &sec)
			cache[sha] = sec
		}
		var start int64
		fmt.Sscan(r[cols["lg_start_unix_ns"]], &start)
		if sec > start/1000000000 {
			t.Fatalf("commit %s follows run", sha)
		}
	}
}

func TestAdv_12_MissingBackendMeasurement(t *testing.T) {
	rejects(t, "DELETE FROM db WHERE key='backends_peak';", checkSQL(t, "12-exact"), "headline 1 without measured Postgres backends")
}
func TestAdv_12_ProxyOneAbovePool(t *testing.T) {
	rejects(t, "UPDATE db SET value='17' WHERE key='backends_peak';", checkSQL(t, "12-exact"), "proxy exceeds 16-connection pool")
}
func TestAdv_12_DirectRefusesNobody(t *testing.T) {
	rejects(t, "UPDATE allm SET value=0 WHERE metric='connect_failures' AND rdir IN (SELECT alg FROM r WHERE bench='b1' AND arm='direct'); UPDATE allm SET value=500 WHERE metric='conns_open' AND rdir IN (SELECT alg FROM r WHERE bench='b1' AND arm='direct');", checkSQL(t, "12-exact"), "direct arm accepts every client despite stated refusals")
}
func TestAdv_13_MissingHotReadMeasurement(t *testing.T) {
	rejects(t, "DELETE FROM db WHERE key='calls_bench_hot';", checkSQL(t, "12-exact"), "hot-key headline without database read count")
}
func TestAdv_13_OffExtraRead(t *testing.T) {
	rejects(t, "UPDATE db SET value=CAST(CAST(value AS BIGINT)+1 AS VARCHAR) WHERE key='calls_bench_hot';", checkSQL(t, "12-exact"), "off arm has extra applied read")
}
func TestAdv_13_ZipfReadShareBound(t *testing.T) {
	r := query(t, "", "SELECT * FROM exact_values WHERE bench='b2z' AND metric='read_share_ppm' AND (value<0 OR value>1000000);")
	if len(r) != 0 {
		t.Fatalf("recorded read shares out of bounds: %v", r)
	}
}
func TestAdv_14_MissingQuietSuccesses(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: the attack's setup no longer applies after the repair: its fixture run is now rejected as invalid before the attack's own mutation (review 1 finding 5 fixed); the same mutation is rejected by a test in test/analysis/bench. See agent_work/chunks/c14-bench/ADVERSARIAL.md.")
	rejects(t, "DELETE FROM allm WHERE metric='tenant_completed' AND tenant='tenant1';", "SELECT * FROM problems UNION ALL SELECT reason,bench,arm,detail FROM invalid;", "quiet-tenant success evidence missing")
}
func TestAdv_14_QuietRatioReversal(t *testing.T) { verdict(t, 1000, 1001, 2500, .5, "against") }
func TestAdv_14_QuietArmTooFewSamples(t *testing.T) {
	r := query(t, "DELETE FROM allh WHERE metric='tenant_latency' AND tenant='tenant1';", "SELECT * FROM verdicts WHERE bench='b3' AND verdict<>'invalid';")
	if len(r) > 0 {
		t.Fatalf("quiet latency absent but verdict not invalid: %v", r)
	}
}
func TestAdv_15_QuietRefusalsReduceFlooderShare(t *testing.T) {
	r := query(t, "UPDATE allm SET value=value+7 WHERE metric='tenant_completed' AND tenant='tenant1' AND outcome='refused';", "SELECT * FROM exact_values WHERE bench='b3' AND metric='flooder_shed_share_ppm' AND value>=1000000;")
	if len(r) > 0 {
		t.Fatalf("quiet refusals hidden in flooder share %v", r)
	}
}
func TestAdv_15_NoFlooderRefusalMetric(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: the attack's setup no longer applies after the repair: its fixture run is now rejected as invalid before the attack's own mutation (review 1 finding 5 fixed); the same mutation is rejected by a test in test/analysis/bench. See agent_work/chunks/c14-bench/ADVERSARIAL.md.")
	rejects(t, "DELETE FROM allm WHERE metric='tenant_completed' AND tenant='tenant0' AND outcome='refused';", "SELECT * FROM problems UNION ALL SELECT reason,bench,arm,detail FROM invalid;", "missing flooder refusal evidence")
}
func TestAdv_15_TenantRefusalsExceedTotal(t *testing.T) {
	rejects(t, "UPDATE allm SET value=value+99999 WHERE metric='tenant_completed' AND outcome='refused';", "SELECT * FROM invalid WHERE reason='loadgen-conservation';", "tenant refusal counts do not conserve with global counts")
}
func TestAdv_16_NegativeCostDirection(t *testing.T) { verdict(t, 1000, 1001, 400, .2, "in our favour") }
func TestAdv_16_MixedCertificateTypes(t *testing.T) {
	t.Skip("SETTLED by the orchestrator: the attack's setup no longer applies after the repair: its fixture run is now rejected as invalid before the attack's own mutation (review 1 finding 5 fixed); the same mutation is rejected by a test in test/analysis/bench. See agent_work/chunks/c14-bench/ADVERSARIAL.md.")
	rejects(t, "UPDATE manifest SET key_type=CASE WHEN rep='0' THEN 'RSA-2048' ELSE 'ECDSA-P256' END WHERE bench IN ('b4','b4s');", "SELECT * FROM problems UNION ALL SELECT reason,bench,arm,detail FROM invalid;", "heterogeneous TLS key types silently collapsed by max(key_type)")
}
func TestAdv_16_TLSHandshakeShortByOne(t *testing.T) {
	rejects(t, "UPDATE allm SET value=greatest(value-1,0) WHERE component='wire' AND metric='client_tls_completed';", "SELECT * FROM invalid WHERE reason='tls';", "required TLS missing one completed handshake")
}
func TestAdv_17_MissingProcessGauges(t *testing.T) {
	rejects(t, "DELETE FROM allm WHERE component='process';", checkSQL(t, "09-overload"), "no process gauges cannot prove bounded resources")
}
func TestAdv_17_AdmissionPeakOneOverCapacity(t *testing.T) {
	rejects(t, "UPDATE allm SET value=999999 WHERE component='admission' AND metric='queued_peak';", checkSQL(t, "09-overload"), "admission exceeds actual capacity")
}
func TestAdv_17_MissingAllQueueGauges(t *testing.T) {
	rejects(t, "DELETE FROM allm WHERE (component='engine' AND metric IN ('requests_queued_peak','queue_capacity')) OR (component='admission' AND metric IN ('queued_peak','capacity'));", checkSQL(t, "09-overload"), "missing queue measurements")
}
