package e2e

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/csvflush"
	"github.com/nickstrad/mini-gateway/internal/obs/obstest"
)

var recordChainCSV = flag.Bool("record-obs-chain-csv", false, "rewrite testdata/obs-chain/csv from obstest.FixtureSnapshot")

const chainFixtureDir = "testdata/obs-chain"

var chainFixtureInstances = []string{"inst-1", "inst-2", "inst-3"}

func chainFixtureSnapshot(t *testing.T, instance string) (obs.InstanceSnapshot, *obs.Registry) {
	s, reg := obstest.FixtureSnapshot(t)
	s.Instance = instance
	return s, reg
}

// TestRecordObsChainCSV regenerates the CSV fixture runs under
// testdata/obs-chain/csv when -record-obs-chain-csv is passed.
func TestRecordObsChainCSV(t *testing.T) {
	if !*recordChainCSV {
		t.Skip("records the fixture CSV runs only with -record-obs-chain-csv")
	}
	for _, inst := range chainFixtureInstances {
		s, _ := chainFixtureSnapshot(t, inst)
		dir := filepath.Join(chainFixtureDir, "csv", inst)
		_ = os.RemoveAll(dir)
		w, err := csvflush.New(csvflush.Config{Dir: dir, Clock: func() int64 { return 1 },
			Run: csvflush.RunInfo{RunID: "obs-chain-fixture", Scenario: "obs-chain-fixture", Tier: csvflush.TierReal, Instances: 1, Build: s.Build, ConfigFingerprint: s.ConfigFingerprint}})
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Flush(s); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func chainFixtureRows(t *testing.T, inst string) ([]ChainMetricRow, []ChainHistRow) {
	r, err := csvflush.Read(filepath.Join(chainFixtureDir, "csv", inst, "obs-chain-fixture"))
	if err != nil {
		t.Fatal(err)
	}
	var ms []ChainMetricRow
	for _, m := range r.Metrics {
		p := m.Point
		ms = append(ms, ChainMetricRow{Instance: m.Instance, Component: p.Component, Metric: p.Metric, Kind: p.Kind.String(), Tenant: p.Labels.Tenant,
			Outcome: p.Labels.Outcome, Reason: p.Labels.Reason, Mode: p.Labels.Mode, Value: p.Value})
	}
	var hs []ChainHistRow
	for _, h := range r.Hists {
		p := h.Point
		hs = append(hs, ChainHistRow{Instance: h.Instance, Component: p.Component, Metric: p.Metric, Tenant: p.Labels.Tenant, Outcome: p.Labels.Outcome,
			Reason: p.Labels.Reason, Mode: p.Labels.Mode, Unit: string(p.Unit), BucketLo: h.Bucket.Lo, BucketHi: h.Bucket.Hi + 1, Count: h.Bucket.Count})
	}
	return ms, hs
}

func recordedProm(t *testing.T, name string) []PromSample {
	b, err := os.ReadFile(filepath.Join(chainFixtureDir, "prom", name))
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParsePromVector(b)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func fixtureInput(t *testing.T) ChainInput {
	_, reg := chainFixtureSnapshot(t, "inst-1")
	ms, hs := chainFixtureRows(t, "inst-1")
	return ChainInput{Registry: reg, Instance: "inst-1", TenantMax: 4, Prom: recordedProm(t, "instance.json"), CSV: SnapshotFromRows("inst-1", ms, hs)}
}

func failing(cs []ChainCheck) []string {
	var out []string
	for _, c := range cs {
		if !c.Pass() {
			out = append(out, c.Name+": "+strings.Join(c.Problems, "; "))
		}
	}
	return out
}

func failedNames(cs []ChainCheck) []string {
	var out []string
	for _, c := range cs {
		if !c.Pass() {
			out = append(out, c.Name[strings.IndexByte(c.Name, '/')+1:])
		}
	}
	return out
}

// TestTheChainComparatorPassesOnTheRecordedRun proves that CompareChain passes
// all checks on the recorded single-instance CSV and Prometheus fixture.
func TestTheChainComparatorPassesOnTheRecordedRun(t *testing.T) {
	cs := CompareChain(fixtureInput(t))
	if f := failing(cs); len(f) != 0 {
		t.Fatal(f)
	}
	compared := 0
	for _, c := range cs {
		if c.Compared == 0 && !strings.HasSuffix(c.Name, "/labelled-tenants") {
			t.Fatalf("%s compared nothing", c.Name)
		}
		compared += c.Compared
	}
	if compared < 100 {
		t.Fatalf("only %d comparisons on the recorded run", compared)
	}
}

func mutate(samples []PromSample, f func(s *PromSample) bool) []PromSample {
	out := make([]PromSample, 0, len(samples))
	done := false
	for _, s := range samples {
		c := PromSample{Name: s.Name, Value: s.Value, Labels: copyLabels(s.Labels)}
		if !done && f(&c) {
			done = true
			if c.Name == "" {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

// TestEveryChainRuleFailsOnAMutation proves that each comparator check fails
// closed on value mismatches, missing or extra series, undeclared labels,
// nonzero or orphan _sum series, wrong instances, and values beyond 2^53.
func TestEveryChainRuleFailsOnAMutation(t *testing.T) {
	cases := []struct {
		name string
		want string
		f    func(in *ChainInput)
	}{
		{"untenanted counter off by one", "counters-untenanted", func(in *ChainInput) {
			in.Prom = mutate(in.Prom, func(s *PromSample) bool {
				if s.Name == "mg_admission_shed_total" && s.Labels["reason"] == "queue-full" {
					s.Value++
					return true
				}
				return false
			})
		}},
		{"tenant counter off by one", "counters-tenants", func(in *ChainInput) {
			in.Prom = mutate(in.Prom, func(s *PromSample) bool {
				if s.Name == "mg_admission_requests_total" && s.Labels["tenant"] == "alpha" {
					s.Value++
					return true
				}
				return false
			})
		}},
		{"other off by one", "counters-other", func(in *ChainInput) {
			in.Prom = mutate(in.Prom, func(s *PromSample) bool {
				if s.Name == "mg_admission_requests_total" && s.Labels["tenant"] == "other" {
					s.Value--
					return true
				}
				return false
			})
		}},
		{"a tenant moved into other", "labelled-tenants", func(in *ChainInput) {
			var moved []PromSample
			for _, s := range in.Prom {
				if s.Labels["tenant"] == "alpha" {
					continue
				}
				moved = append(moved, s)
			}
			in.Prom = moved
		}},
		{"a gauge changed", "gauges", func(in *ChainInput) {
			in.Prom = mutate(in.Prom, func(s *PromSample) bool {
				if s.Name == "mg_admission_depth_peak" {
					s.Value = 98
					return true
				}
				return false
			})
		}},
		{"one bucket off", "histograms", func(in *ChainInput) {
			in.Prom = mutate(in.Prom, func(s *PromSample) bool {
				if s.Name == "mg_admission_wait_bucket" && s.Labels["le"] != "+Inf" && s.Value > 0 {
					s.Value--
					return true
				}
				return false
			})
		}},
		{"a series only in the CSV flush", "gauges", func(in *ChainInput) {
			in.Prom = mutate(in.Prom, func(s *PromSample) bool {
				if s.Name == "mg_obs_sources" {
					s.Name = ""
					return true
				}
				return false
			})
		}},
		{"a series only in Prometheus", "join", func(in *ChainInput) {
			in.Prom = append(in.Prom, PromSample{Name: "mg_admission_zero_total", Labels: map[string]string{"component": "admission", "mode": "x",
				"instance": "inst-1", "service_instance_id": "inst-1", "job": ChainJob}, Value: 0})
		}},
		{"a CSV row missing", "join", func(in *ChainInput) {
			var ps []obs.Point
			for _, p := range in.CSV.Points {
				if p.Metric != "zero" {
					ps = append(ps, p)
				}
			}
			in.CSV.Points = ps
		}},
		{"a wrong instance label", "join", func(in *ChainInput) {
			in.Prom = mutate(in.Prom, func(s *PromSample) bool {
				s.Labels["instance"] = "other-host"
				return true
			})
		}},
		{"nothing in Prometheus", "join", func(in *ChainInput) { in.Prom = nil }},
		{"an undeclared zero histogram-shaped series", "join", func(in *ChainInput) {
			in.Prom = append(in.Prom, PromSample{Name: "mg_invented_metric_bucket", Labels: map[string]string{"component": "admission", "le": "+Inf",
				"instance": "inst-1", "service_instance_id": "inst-1", "job": ChainJob}, Value: 0})
		}},
		{"a zero bucket series with a label its histogram does not declare", "join", func(in *ChainInput) {
			in.Prom = append(in.Prom, PromSample{Name: "mg_admission_wait_count", Labels: map[string]string{"component": "admission", "mode": "x",
				"instance": "inst-1", "service_instance_id": "inst-1", "job": ChainJob}, Value: 0})
		}},
		{"a histogram _sum that is not zero", "join", func(in *ChainInput) {
			in.Prom = append(in.Prom, PromSample{Name: "mg_admission_wait_sum", Labels: map[string]string{"component": "admission", "tenant": "alpha",
				"instance": "inst-1", "service_instance_id": "inst-1", "job": ChainJob}, Value: 123})
		}},
		{"a _sum without its histogram's series", "join", func(in *ChainInput) {
			in.Prom = append(in.Prom, PromSample{Name: "mg_admission_wait_sum", Labels: map[string]string{"component": "admission", "tenant": "nobody",
				"instance": "inst-1", "service_instance_id": "inst-1", "job": ChainJob}, Value: 0})
		}},
		{"a _sum of an undeclared family", "join", func(in *ChainInput) {
			in.Prom = append(in.Prom, PromSample{Name: "mg_admission_invented_sum", Labels: map[string]string{"component": "admission",
				"instance": "inst-1", "service_instance_id": "inst-1", "job": ChainJob}, Value: 0})
		}},
		{"a counter beyond 2^53 on both sides", "counters-untenanted", func(in *ChainInput) {
			const big = 1<<53 + 2
			in.Prom = mutate(in.Prom, func(s *PromSample) bool {
				if s.Name == "mg_admission_shed_total" && s.Labels["reason"] == "queue-full" {
					s.Value = big
					return true
				}
				return false
			})
			for i, p := range in.CSV.Points {
				if p.Metric == "shed" && p.Labels.Reason == "queue-full" {
					in.CSV.Points[i].Value = big
				}
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := fixtureInput(t)
			c.f(&in)
			if got := failedNames(CompareChain(in)); !slices.Contains(got, c.want) {
				t.Fatalf("failed checks %v, want %s among them", got, c.want)
			}
		})
	}
}

func fleetInput(t *testing.T, sum, maxs []PromSample, instances []string) ChainInput {
	_, reg := chainFixtureSnapshot(t, "inst-1")
	var snaps []obs.InstanceSnapshot
	for _, inst := range instances {
		ms, hs := chainFixtureRows(t, inst)
		snaps = append(snaps, SnapshotFromRows(inst, ms, hs))
	}
	merged, err := obs.Merge(reg, "fleet", snaps...)
	if err != nil {
		t.Fatal(err)
	}
	prom, err := FleetProm(reg, sum, maxs)
	if err != nil {
		t.Fatal(err)
	}
	return ChainInput{Registry: reg, Instance: "fleet", TenantMax: 4, Prom: prom, CSV: merged, Fleet: true, Labelled: LabelledTenants(recordedProm(t, "instance.json"))}
}

// TestTheFleetMergeAgreesAndFailsOnMutations proves that fleet-level PromQL
// sum/max aggregation matches obs.Merge across three instances and catches
// missing instances or wrong merge rules.
func TestTheFleetMergeAgreesAndFailsOnMutations(t *testing.T) {
	sum, maxs := recordedProm(t, "fleet-sum.json"), recordedProm(t, "fleet-max.json")
	if f := failing(CompareChain(fleetInput(t, sum, maxs, chainFixtureInstances))); len(f) != 0 {
		t.Fatal(f)
	}
	if got := failedNames(CompareChain(fleetInput(t, sum, maxs, chainFixtureInstances[:2]))); !slices.Contains(got, "counters-untenanted") {
		t.Fatalf("one instance missing from the CSV side: failed %v", got)
	}
	maxSummed := mutate(maxs, func(s *PromSample) bool {
		if s.Name == "mg_admission_depth_peak" {
			for _, x := range sum {
				if x.Name == s.Name {
					s.Value = x.Value
				}
			}
			return true
		}
		return false
	})
	if got := failedNames(CompareChain(fleetInput(t, sum, maxSummed, chainFixtureInstances))); !slices.Contains(got, "gauges") {
		t.Fatalf("a max metric summed: failed %v", got)
	}
	single := recordedProm(t, "instance.json")
	if got := failedNames(CompareChain(fleetInput(t, single, single, chainFixtureInstances))); !slices.Contains(got, "counters-untenanted") {
		t.Fatalf("one instance's answer as the fleet: failed %v", got)
	}
}

// TestTheChainSQLGivesTheReaderRows proves that the DuckDB SQL queries under
// test/analysis/obs-chain/sql produce the exact rows read by csvflush.Read.
func TestTheChainSQLGivesTheReaderRows(t *testing.T) {
	duck := DuckDBPath()
	if _, err := exec.LookPath(duck); err != nil {
		t.Skip("duckdb is not installed")
	}
	dir := filepath.Join(chainFixtureDir, "csv", "inst-1", "obs-chain-fixture")
	ms, err := ChainSQL[ChainMetricRow](duck, "final-metrics.sql", dir)
	if err != nil {
		t.Fatal(err)
	}
	want, wantH := chainFixtureRows(t, "inst-1")
	if !sameRows(ms, want) {
		t.Fatalf("final-metrics.sql gave %d rows, the reader %d", len(ms), len(want))
	}
	got, err := ChainSQL[ChainHistRow](duck, "final-hist.sql", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !sameRows(got, wantH) {
		t.Fatalf("final-hist.sql gave %d rows, the reader %d", len(got), len(wantH))
	}
}

func sameRows[T any](a, b []T) bool {
	key := func(x T) string {
		j, _ := json.Marshal(x)
		return string(j)
	}
	ka, kb := make([]string, len(a)), make([]string, len(b))
	for i := range a {
		ka[i] = key(a[i])
	}
	for i := range b {
		kb[i] = key(b[i])
	}
	slices.Sort(ka)
	slices.Sort(kb)
	return slices.Equal(ka, kb) && len(a) > 0
}

// TestParsePromVectorRefusesNonVectors proves that ParsePromVector rejects
// error responses, non-vector result types, and malformed JSON.
func TestParsePromVectorRefusesNonVectors(t *testing.T) {
	for _, b := range [][]byte{[]byte(`{"status":"error"}`), []byte(`{"status":"success","data":{"resultType":"matrix","result":[]}}`), []byte(`x`)} {
		if _, err := ParsePromVector(b); err == nil {
			t.Fatalf("accepted %s", b)
		}
	}
	if !bytes.Contains([]byte(readableKey(seriesKey("a", map[string]string{"x": "1"}))), []byte("x=1")) {
		t.Fatal("series key")
	}
}
