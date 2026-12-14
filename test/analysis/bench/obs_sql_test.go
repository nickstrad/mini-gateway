package bench_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const obsTables = `CREATE TABLE runs(run_id VARCHAR, scenario VARCHAR, schema_version INTEGER);
CREATE TABLE metrics(run_id VARCHAR, flush_seq BIGINT, t_ns BIGINT, component VARCHAR, metric VARCHAR, tenant VARCHAR, value BIGINT);
CREATE TABLE hist(run_id VARCHAR, flush_seq BIGINT, component VARCHAR, metric VARCHAR, tenant VARCHAR, outcome VARCHAR, reason VARCHAR, mode VARCHAR,
  bucket_lo BIGINT, bucket_hi BIGINT, count BIGINT);
`

var obsCounters = []string{"requests_received", "requests_shed", "database_dials", "database_dial_failures", "database_capacity", "relay_pauses", "clients_dropped"}

func acceptanceRuns() string {
	var b strings.Builder
	for _, arm := range []struct {
		name             string
		stmt, wait, shed int64
	}{{"gw-obs-delay", 25000000, 1000000, 0}, {"gw-obs-control", 1000000, 1000000, 0}, {"gw-obs-queue", 1000000, 50000000, 3}} {
		id := "tierr-obs-acceptance/" + arm.name + "/1"
		fmt.Fprintf(&b, "INSERT INTO runs VALUES ('%s', 'tierr-obs-acceptance', 1);\n", id)
		for seq := 0; seq < 2; seq++ {
			for _, m := range obsCounters {
				v := int64(0)
				switch {
				case m == "database_capacity":
					v = 16
				case seq == 1 && m == "requests_received":
					v = 100
				case seq == 1 && m == "requests_shed":
					v = arm.shed
				}
				fmt.Fprintf(&b, "INSERT INTO metrics VALUES ('%s', %d, %d, 'engine', '%s', '', %d);\n", id, seq, seq*1000000000, m, v)
			}
		}
		fmt.Fprintf(&b, "INSERT INTO hist VALUES ('%s', 1, 'engine', 'statement_time', '', '', '', '', %d, %d, 100), ('%s', 1, 'engine', 'queue_wait', '', '', '', '', %d, %d, 100);\n",
			id, arm.stmt-1000, arm.stmt, id, arm.wait-1000, arm.wait)
	}
	return b.String()
}

const degradedRun = `INSERT INTO runs VALUES ('outage', 'tierr-obs-degraded', 1);
INSERT INTO metrics SELECT 'outage', seq, seq * 1000000000, 'engine', metric, '', val FROM (VALUES
  (0, 'database_down', 0), (0, 'database_connect_failures', 0), (0, 'requests_completed', 10),
  (1, 'database_down', 1), (1, 'database_connect_failures', 1), (1, 'requests_completed', 10),
  (2, 'database_down', 0), (2, 'database_connect_failures', 1), (2, 'requests_completed', 11)) x(seq, metric, val);
`

func obsViolations(t *testing.T, file, setup, mutation string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", file))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(duckdbPath(), "-no-agent", "-batch", "-bail", "-csv", "-noheader", ":memory:")
	cmd.Stdin = strings.NewReader("SET threads = 1;\n" + obsTables + setup + mutation + "\n" + string(body))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: duckdb: %v\n%s", file, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestTheObservabilitySQLFailsClosedOnMissingSignals proves the culprit and
// degraded-health SQL assertions reject runs missing required histograms or engine counters.
func TestTheObservabilitySQLFailsClosedOnMissingSignals(t *testing.T) {
	t.Parallel()
	heavy(t)
	const culprit, health = "tierr-obs-acceptance/culprit.sql", "tierr-obs-degraded/health.sql"
	if got := obsViolations(t, culprit, acceptanceRuns(), ""); got != "" {
		t.Fatalf("three complete arms: %s", got)
	}
	if got := obsViolations(t, health, degradedRun, ""); got != "" {
		t.Fatalf("a complete outage run: %s", got)
	}
	for _, c := range []struct {
		name, file, setup, mutation, want string
	}{
		{"the control without histograms", culprit, acceptanceRuns(), "DELETE FROM hist WHERE run_id LIKE '%gw-obs-control%';", "statement_time histogram"},
		{"the delay arm without queue waits", culprit, acceptanceRuns(), "DELETE FROM hist WHERE run_id LIKE '%gw-obs-delay%' AND metric = 'queue_wait';", "queue_wait histogram"},
		{"the control without relay pauses", culprit, acceptanceRuns(), "DELETE FROM metrics WHERE run_id LIKE '%gw-obs-control%' AND metric = 'relay_pauses';",
			"engine counter"},
		{"the control without requests received", culprit, acceptanceRuns(), "DELETE FROM metrics WHERE run_id LIKE '%gw-obs-control%' AND metric = 'requests_received';",
			"engine counter"},
		{"an outage run without metrics", health, degradedRun, "DELETE FROM metrics;", "no engine metrics"},
		{"an outage flush without database_down", health, degradedRun, "DELETE FROM metrics WHERE flush_seq = 2 AND metric = 'database_down';", "flushes lack"},
	} {
		if got := obsViolations(t, c.file, c.setup, c.mutation); !strings.Contains(got, c.want) {
			t.Errorf("%s: %s gave %q, want a violation holding %q", c.name, c.file, got, c.want)
		}
	}
}
