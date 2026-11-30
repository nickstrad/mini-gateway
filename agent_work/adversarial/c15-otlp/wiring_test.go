package adv_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/config"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/csvflush"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
)

func configBytes(t *testing.T, o map[string]any) []byte {
	t.Helper()
	v, e := pgwire.NewVerifier("adv-password", []byte("adversary-salt-15"), 4096)
	if e != nil {
		t.Fatal(e)
	}
	b, e := json.Marshal(map[string]any{"database": map[string]any{"address": "db:5432", "name": "app", "user": "gateway", "password": "secret"}, "tenants": []any{map[string]any{"user": "adv", "verifier": v.String()}}, "obs": o})
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func TestAdv_D1_EndpointSyntaxEdges(t *testing.T) {
	replay(t)
	for _, s := range []string{"http://collector:0/", "http://collector:65536/", "http://collector:/", "http://collector/v1/metrics?", "http://collector/v1/metrics#x", "http://name:pass@collector/", "https://collector/"} {
		_, e := config.Parse(configBytes(t, map[string]any{"otlp": map[string]any{"endpoint": s}}))
		if e == nil || !strings.Contains(e.Error(), "obs.otlp.endpoint") {
			t.Errorf("endpoint %q accepted or wrong-key error: %v", s, e)
		}
	}
}
func TestAdv_D1_IntervalExactEdges(t *testing.T) {
	replay(t)
	for _, s := range []string{"999999999ns", "1h1ns", "-1ns"} {
		_, e := config.Parse(configBytes(t, map[string]any{"publish_interval": "1s", "otlp": map[string]any{"endpoint": "http://collector/", "interval": s}}))
		if e == nil || !strings.Contains(e.Error(), "obs.otlp.interval") {
			t.Errorf("interval %s accepted or wrong-key error: %v", s, e)
		}
	}
	for _, s := range []string{"1s", "1h"} {
		_, e := config.Parse(configBytes(t, map[string]any{"publish_interval": "1s", "otlp": map[string]any{"endpoint": "http://collector/", "interval": s}}))
		if e != nil {
			t.Errorf("boundary %s refused: %v", s, e)
		}
	}
}
func TestAdv_D1_EmptyEndpointFingerprint(t *testing.T) {
	replay(t)
	a, e := config.Parse(configBytes(t, map[string]any{}))
	if e != nil {
		t.Fatal(e)
	}
	b, e := config.Parse(configBytes(t, map[string]any{"otlp": map[string]any{"endpoint": ""}}))
	if e != nil {
		t.Fatal(e)
	}
	if a.Fingerprint() != b.Fingerprint() || b.Obs.OTLP.Interval != 0 {
		t.Fatalf("disabled OTLP changes fingerprint/default: %+v", b.Obs.OTLP)
	}
}
func selfCollector(t *testing.T, n *int64) (*obs.Collector, *otlp.Core) {
	t.Helper()
	cl := obs.NewCollector(obs.Config{Instance: "adv"})
	c, e := otlp.New(otlp.Config{Registry: cl.Registry(), Interval: time.Second, Clock: func() int64 { return *n }})
	if e != nil {
		t.Fatal(e)
	}
	if e = cl.Attach(c); e != nil {
		t.Fatal(e)
	}
	return cl, c
}
func publish(t *testing.T, c *obs.Collector) obs.InstanceSnapshot {
	t.Helper()
	s, e := c.Publish()
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func localTemp(t *testing.T) string {
	t.Helper()
	d, e := os.MkdirTemp(".", ".adv-tmp-")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}
func visibility(t *testing.T, mode int) {
	replay(t)
	var n int64
	cl, c := selfCollector(t, &n)
	_ = publish(t, cl)
	a := next(t, c, n)
	metric := obs.MetricOTLPDelivered
	switch mode {
	case 0:
		finish(t, c, a, n, otlp.Result{Outcome: otlp.Delivered})
	case 1:
		finish(t, c, a, n, otlp.Result{Outcome: otlp.Status, Code: 403})
		metric = obs.MetricOTLPRejected
	case 2:
		finish(t, c, a, n, otlp.Result{Outcome: otlp.Delivered, PointsRejected: 31, Garbage: true})
		metric = obs.MetricOTLPPointsRejected
	}
	s := publish(t, cl)
	var value int64
	for _, p := range s.Points {
		if p.Component == "obs" && p.Metric == metric {
			value = p.Value
		}
	}
	if value == 0 {
		t.Fatalf("self metric %s did not move", metric)
	}
	p := promtext.New(cl.Registry(), nil, promtext.Config{})
	_ = p.Export(s)
	if !strings.Contains(string(p.Last()), "mg_obs_"+metric+"_total") {
		t.Fatalf("metric %s missing in prom", metric)
	}
	w, e := csvflush.New(csvflush.Config{Dir: localTemp(t), Run: csvflush.RunInfo{RunID: "adv", Scenario: "adv", Tier: "S", Seed: seed, Instances: 1}, Clock: func() int64 { return n }})
	if e != nil {
		t.Fatal(e)
	}
	if e = w.Export(s); e != nil {
		t.Fatal(e)
	}
	if e = w.Close(); e != nil {
		t.Fatal(e)
	}
	if e = csvflush.RoundTrip(w.RunDir(), s); e != nil {
		t.Fatal(e)
	}
	doc, e := os.ReadFile("../../../docs/csv-schema.md")
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(doc), metric) {
		t.Fatalf("schema missing %s", metric)
	}
}
func TestAdv_D2_DeliveredVisibleInCSVAndProm(t *testing.T)      { visibility(t, 0) }
func TestAdv_D2_RejectedVisibleInCSVAndProm(t *testing.T)       { visibility(t, 1) }
func TestAdv_D2_PartialSuccessVisibleInCSVAndProm(t *testing.T) { visibility(t, 2) }
func healthAttack(t *testing.T, mode int) {
	replay(t)
	var n int64
	cl, c := selfCollector(t, &n)
	var h obs.HealthTable
	if e := h.Add(obs.CollectorRule()); e != nil {
		t.Fatal(e)
	}
	_ = publish(t, cl)
	a := next(t, c, n)
	finish(t, c, a, n, otlp.Result{Outcome: otlp.Transport})
	switch mode {
	case 0:
		n = int64(time.Second)
		_ = publish(t, cl)
		if got := cl.Health(&h).State; got != obs.StateOK {
			t.Fatalf("supersede marked health %v", got)
		}
		if c.PushStats().Dropped[obs.DropSuperseded] != 1 {
			t.Fatal("outage drop missing")
		}
	case 1:
		for i := 0; i < 8; i++ {
			n += int64(time.Second)
			_ = publish(t, cl)
		}
		if got := cl.Health(&h).State; got != obs.StateDegraded {
			t.Fatalf("overflow health %v", got)
		}
	case 2:
		c.Abort(n)
		_ = publish(t, cl)
		if got := cl.Health(&h).State; got != obs.StateDegraded {
			t.Fatalf("closed health %v", got)
		}
		return
	}
	a = next(t, c, n)
	for a.Kind == otlp.ActSend {
		finish(t, c, a, n, otlp.Result{Outcome: otlp.Delivered})
		a = next(t, c, n)
	}
	_ = publish(t, cl)
	if got := cl.Health(&h).State; got != obs.StateOK {
		t.Fatalf("health failed to recover %v", got)
	}
}
func TestAdv_F4_SupersedingOutageHealth(t *testing.T)    { healthAttack(t, 0) }
func TestAdv_F4_OverflowThenRecoveryHealth(t *testing.T) { healthAttack(t, 1) }
func TestAdv_F4_ClosedExporterHealth(t *testing.T)       { healthAttack(t, 2) }
