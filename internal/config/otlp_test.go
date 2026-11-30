package config_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/config"
)

func withObs(t *testing.T, edit func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(minimal), &m); err != nil {
		t.Fatal(err)
	}
	edit(m)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestOTLPDefaults proves that OTLP is off and omitted from the fingerprinted
// form by default, defaults its interval to max(10s, obs.publish_interval), and
// includes endpoint and interval in the config fingerprint when set.
func TestOTLPDefaults(t *testing.T) {
	f, err := config.Parse([]byte(minimal))
	if err != nil {
		t.Fatal(err)
	}
	if f.Obs.OTLP.Endpoint != "" || f.Obs.OTLP.Interval != 0 {
		t.Fatalf("otlp is on by default: %+v", f.Obs.OTLP)
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "otlp") {
		t.Fatalf("an unset otlp section reaches the fingerprinted form: %s", b)
	}
	on, err := config.Parse(withObs(t, func(m map[string]any) { set(m, "obs.otlp.endpoint", "http://127.0.0.1:4318/v1/metrics") }))
	if err != nil {
		t.Fatal(err)
	}
	if on.Obs.OTLP.Interval.D() != config.DefaultOTLPInterval {
		t.Fatalf("default interval %v", on.Obs.OTLP.Interval.D())
	}
	slow, err := config.Parse(withObs(t, func(m map[string]any) {
		set(m, "obs.otlp.endpoint", "http://collector/v1/metrics")
		set(m, "obs.publish_interval", "20s")
	}))
	if err != nil {
		t.Fatal(err)
	}
	if slow.Obs.OTLP.Interval.D() != 20*time.Second {
		t.Fatalf("with a 20s publish interval the default push interval is %v", slow.Obs.OTLP.Interval.D())
	}
	other, err := config.Parse(withObs(t, func(m map[string]any) { set(m, "obs.otlp.endpoint", "http://127.0.0.1:4319/v1/metrics") }))
	if err != nil {
		t.Fatal(err)
	}
	if on.Fingerprint() == f.Fingerprint() || on.Fingerprint() == other.Fingerprint() {
		t.Fatal("the fingerprint does not cover obs.otlp.endpoint")
	}
	every, err := config.Parse(withObs(t, func(m map[string]any) {
		set(m, "obs.otlp.endpoint", "http://127.0.0.1:4318/v1/metrics")
		set(m, "obs.otlp.interval", "2s")
	}))
	if err != nil {
		t.Fatal(err)
	}
	if every.Obs.OTLP.Interval.D() != 2*time.Second || every.Fingerprint() == on.Fingerprint() {
		t.Fatal("obs.otlp.interval is not taken or not fingerprinted")
	}
}

// TestOTLPAcceptedEndpoints proves that valid plain http:// IPv4, hostname,
// IPv6, and root-path OTLP endpoints are accepted.
func TestOTLPAcceptedEndpoints(t *testing.T) {
	for _, ep := range []string{"http://127.0.0.1:4318/v1/metrics", "http://collector/v1/metrics", "http://[::1]:4318/v1/metrics", "http://otel.internal:80"} {
		if _, err := config.Parse(withObs(t, func(m map[string]any) { set(m, "obs.otlp.endpoint", ep) })); err != nil {
			t.Errorf("%s refused: %v", ep, err)
		}
	}
}

// TestOTLPRefusalsNameTheirKey proves that invalid endpoints, out-of-range
// intervals, and unknown obs.otlp keys return ErrInvalid naming the offending key.
func TestOTLPRefusalsNameTheirKey(t *testing.T) {
	cases := []struct {
		name string
		edit func(m map[string]any)
		key  string
		text string
	}{
		{"https", func(m map[string]any) { set(m, "obs.otlp.endpoint", "https://127.0.0.1:4318/v1/metrics") }, "obs.otlp.endpoint", "https"},
		{"other scheme", func(m map[string]any) { set(m, "obs.otlp.endpoint", "grpc://127.0.0.1:4317") }, "obs.otlp.endpoint", "http://"},
		{"relative", func(m map[string]any) { set(m, "obs.otlp.endpoint", "/v1/metrics") }, "obs.otlp.endpoint", "http://"},
		{"no host", func(m map[string]any) { set(m, "obs.otlp.endpoint", "http:///v1/metrics") }, "obs.otlp.endpoint", "host"},
		{"port only", func(m map[string]any) { set(m, "obs.otlp.endpoint", "http://:4318/v1/metrics") }, "obs.otlp.endpoint", "host"},
		{"user info", func(m map[string]any) { set(m, "obs.otlp.endpoint", "http://u:p@127.0.0.1:4318/v1/metrics") }, "obs.otlp.endpoint", "user"},
		{"query", func(m map[string]any) { set(m, "obs.otlp.endpoint", "http://127.0.0.1:4318/v1/metrics?x=1") }, "obs.otlp.endpoint", "query"},
		{"empty query", func(m map[string]any) { set(m, "obs.otlp.endpoint", "http://127.0.0.1:4318/v1/metrics?") }, "obs.otlp.endpoint", "query"},
		{"fragment", func(m map[string]any) { set(m, "obs.otlp.endpoint", "http://127.0.0.1:4318/v1/metrics#f") }, "obs.otlp.endpoint", "fragment"},
		{"bad port", func(m map[string]any) { set(m, "obs.otlp.endpoint", "http://127.0.0.1:99999/v1/metrics") }, "obs.otlp.endpoint", "port"},
		{"empty port", func(m map[string]any) { set(m, "obs.otlp.endpoint", "http://127.0.0.1:/v1/metrics") }, "obs.otlp.endpoint", "port"},
		{"not a URL", func(m map[string]any) { set(m, "obs.otlp.endpoint", "http://a b/\x7f") }, "obs.otlp.endpoint", "URL"},
		{"interval below publish", func(m map[string]any) {
			set(m, "obs.otlp.endpoint", "http://127.0.0.1:4318/v1/metrics")
			set(m, "obs.otlp.interval", "500ms")
		}, "obs.otlp.interval", "obs.publish_interval"},
		{"interval above an hour", func(m map[string]any) {
			set(m, "obs.otlp.endpoint", "http://127.0.0.1:4318/v1/metrics")
			set(m, "obs.otlp.interval", "2h")
		}, "obs.otlp.interval", "1h0m0s"},
		{"negative interval", func(m map[string]any) { set(m, "obs.otlp.interval", "-1s") }, "obs.otlp.interval", ""},
		{"unknown otlp key", func(m map[string]any) { set(m, "obs.otlp.timeout", "1s") }, "obs.otlp.timeout: unknown key", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, err := config.Parse(withObs(t, c.edit))
			if err == nil || f != nil {
				t.Fatalf("accepted (%v)", f)
			}
			if !errors.Is(err, config.ErrInvalid) {
				t.Fatalf("not ErrInvalid: %v", err)
			}
			if !strings.Contains(err.Error(), c.key) || !strings.Contains(err.Error(), c.text) {
				t.Fatalf("error does not name %q with %q: %v", c.key, c.text, err)
			}
		})
	}
}
