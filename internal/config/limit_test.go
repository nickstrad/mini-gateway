package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/config"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

// TestLimitAndGateKeysFailClosedNamingTheKey proves invalid limit and rate_gate
// keys (including an unsupported limit.mode and negative burst while off) fail
// closed with errors naming the offending key.
func TestLimitAndGateKeysFailClosedNamingTheKey(t *testing.T) {
	for _, c := range []struct {
		key  string
		v    any
		name string
	}{
		{"limit.floor", -1, "limit.floor:"},
		{"limit.floor", 99, "limit.floor:"},
		{"limit.max_step", -1, "limit.max_step:"},
		{"limit.min_interval", "-1s", "limit.min_interval:"},
		{"limit.threshold", "-5ms", "limit.threshold:"},
		{"limit.threshold", "30s", "limit.threshold:"},
		{"limit.threshold", "45s", "limit.threshold:"},
		{"limit.mode", "static", "limit.mode"},
		{"rate_gate.rate_per_s", -1, "rate_gate.rate_per_s:"},
		{"rate_gate.burst", -2, "rate_gate.burst:"},
		{"rate_gate.max_tenants", -1, "rate_gate.max_tenants:"},
		{"rate_gate.max_tenants", admission.MaxGateStates + 1, "rate_gate.max_tenants:"},
	} {
		_, err := parseWith(t, c.key, c.v)
		if err == nil || !strings.Contains(err.Error(), c.name) {
			t.Errorf("%s = %v: %v, want an error naming %s", c.key, c.v, err, c.name)
		}
	}
	f, err := parseWith(t, "rate_gate.burst", -2)
	if err == nil || f != nil {
		t.Fatal("a negative burst with the gate off was accepted")
	}
}

// TestLimitAndGateZeroOrOmittedMeansTheDefault proves omitted or zero limit and
// rate_gate fields resolve to package defaults in both File and ProxyCaps.
func TestLimitAndGateZeroOrOmittedMeansTheDefault(t *testing.T) {
	for _, key := range []string{"limit.floor", "limit.max_step", "limit.min_interval", "limit.threshold", "rate_gate.rate_per_s"} {
		values := []any{nil, 0}
		if key == "limit.min_interval" || key == "limit.threshold" {
			values = values[:1]
		}
		for _, v := range values {
			f, err := parseWith(t, key, v)
			if err != nil {
				t.Fatalf("%s = %v: %v", key, v, err)
			}
			c := f.ProxyCaps()
			l := c.LimitConfig()
			if !l.Adaptive || l.Floor != min(admission.DefaultLimitFloor, f.Pool.Connections) || l.MaxStep != admission.DefaultLimitMaxStep ||
				l.MinInterval != admission.DefaultLimitMinInterval || l.Threshold != admission.Time(proxy.DefaultLimitThreshold) || l.Ceiling != f.Pool.Connections {
				t.Fatalf("%s = %v: limit %+v", key, v, l)
			}
			if c.Rate.On() || f.RateGate.RatePerS != 0 {
				t.Fatalf("%s = %v: the gate is on: %+v", key, v, c.Rate)
			}
			if f.Limit.Floor != l.Floor || time.Duration(f.Limit.Threshold) != proxy.DefaultLimitThreshold || f.Limit.MaxStep != l.MaxStep {
				t.Fatalf("%s = %v: the file reports %+v", key, v, f.Limit)
			}
		}
	}
	f, err := parseWith(t, "rate_gate.rate_per_s", 40)
	if err != nil {
		t.Fatal(err)
	}
	if g := f.ProxyCaps().Rate; g.Rate != 40 || f.RateGate.Burst != admission.DefaultGateBurst || f.RateGate.MaxStates != admission.DefaultGateStates {
		t.Fatalf("gate %+v, file %+v", g, f.RateGate)
	}
}

// TestTheBinaryLimitIsAdaptiveAndItsGateIsOffByDefault proves an Engine built
// from JSON config enables the adaptive limit by default and installs the rate
// gate only when rate_per_s is positive.
func TestTheBinaryLimitIsAdaptiveAndItsGateIsOffByDefault(t *testing.T) {
	f, err := parseWith(t, "pool.connections", 6)
	if err != nil {
		t.Fatal(err)
	}
	r := &fixedRandom{}
	c, err := f.Proxy(r, pgwire.NewKeyIssuer(r))
	if err != nil {
		t.Fatal(err)
	}
	e, err := proxy.New(c)
	if err != nil {
		t.Fatal(err)
	}
	if l := e.AdaptiveLimit(); l == nil || l.Limit() != 6 || l.Config().Ceiling != 6 {
		t.Fatalf("the binary's limit is not adaptive: %+v", l)
	}
	if e.RateGate() != nil || e.AdmissionSnapshot().Gate.On {
		t.Fatal("the binary's gate is on with no rate configured")
	}
	f, err = parseWith(t, "rate_gate.rate_per_s", 25)
	if err != nil {
		t.Fatal(err)
	}
	c, err = f.Proxy(r, pgwire.NewKeyIssuer(r))
	if err != nil {
		t.Fatal(err)
	}
	e, err = proxy.New(c)
	if err != nil {
		t.Fatal(err)
	}
	if g := e.RateGate(); g == nil || g.Config().Rate != 25 {
		t.Fatal("a configured rate did not install the gate")
	}
}

// TestRateGateFleetRateIsDividedByTheInstances proves fleet rate division uses
// integer floor with remainder warnings, refuses per-instance rates below 1,
// and leaves burst undivided per instance.
func TestRateGateFleetRateIsDividedByTheInstances(t *testing.T) {
	f := parseFleet(t, map[string]any{"fleet.instances": 3, "fleet.backend_connections": 12, "fleet.connect_rate_per_s": 30, "rate_gate.rate_per_s": 100})
	if r := f.ProxyCaps().Rate.Rate; r != 33 {
		t.Fatalf("100 over 3 instances gave %d", r)
	}
	found := false
	for _, w := range f.Warnings() {
		found = found || strings.Contains(w, "rate_gate.rate_per_s 100 leaves a remainder of 1 over 3 instances; each takes 33")
	}
	if !found {
		t.Fatalf("no remainder warning: %v", f.Warnings())
	}
	if _, err := parseEdited(t, map[string]any{"fleet.instances": 3, "fleet.backend_connections": 12, "fleet.connect_rate_per_s": 30, "rate_gate.rate_per_s": 2}); err == nil ||
		!strings.Contains(err.Error(), "rate_gate.rate_per_s") {
		t.Fatalf("2 over 3 instances: %v", err)
	}
	f = parseFleet(t, map[string]any{"fleet.instances": 2, "fleet.backend_connections": 8, "fleet.connect_rate_per_s": 20, "rate_gate.rate_per_s": 50, "rate_gate.burst": 7})
	if g := f.ProxyCaps().Rate; g.Rate != 25 || g.Burst != 7 {
		t.Fatalf("rate %d burst %d: the burst is a count per instance and is not divided", g.Rate, g.Burst)
	}
}

func parseFleet(t *testing.T, kv map[string]any) *config.File {
	t.Helper()
	f, err := parseEdited(t, kv)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
