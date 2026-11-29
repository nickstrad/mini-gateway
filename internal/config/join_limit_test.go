package config_test

import (
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/coalesce"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/retry"
	"github.com/nickstrad/mini-gateway/internal/work"
)

// TestJoinTheBinaryDefaultRunsTheAdaptiveLimitNoGateTheCoalescerTheFairDispatcherAndNoRetries
// proves the binary default wires the adaptive limit, fair dispatcher, auto
// strict coalescer, and timeout queue without the rate gate or retries, and
// builds cleanly with all features enabled together.
func TestJoinTheBinaryDefaultRunsTheAdaptiveLimitNoGateTheCoalescerTheFairDispatcherAndNoRetries(t *testing.T) {
	f, err := parseEdited(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := &fixedRandom{}
	cfg, err := f.Proxy(r, pgwire.NewKeyIssuer(r))
	if err != nil {
		t.Fatal(err)
	}
	e, err := proxy.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	l := e.AdaptiveLimit()
	if l == nil || l.Limit() != cfg.Connections || l.Config().Floor != min(admission.DefaultLimitFloor, cfg.Connections) {
		t.Fatalf("default: the adaptive limit %+v", l)
	}
	if e.RateGate() != nil || e.AdmissionSnapshot().Gate.On {
		t.Fatal("default: the rate gate is on")
	}
	if fs := e.AdmissionSnapshot().Fair; !fs.On || fs.Limit != int64(cfg.Connections) || e.AdmissionSnapshot().Limit.Limit != fs.Limit {
		t.Fatalf("default: fair %v limit %d, adaptive %d", fs.On, fs.Limit, e.AdmissionSnapshot().Limit.Limit)
	}
	if cfg.Coalesce.Mode != coalesce.ModeAuto || cfg.Coalesce.Join != coalesce.JoinStrict || cfg.KeyScope != work.ScopeGlobal || e.CoalesceSnapshot().Mode != coalesce.ModeAuto {
		t.Fatalf("default: coalescer mode %v join %v scope %v", cfg.Coalesce.Mode, cfg.Coalesce.Join, cfg.KeyScope)
	}
	if cfg.Retry.Kind != retry.KindOff || cfg.Admission.Rule != admission.RuleTimeout || cfg.Pool == nil {
		t.Fatalf("default: retry %v rule %v pool core %v", cfg.Retry.Kind, cfg.Admission.Rule, cfg.Pool != nil)
	}
	all, err := parseEdited(t, map[string]any{"retry.policy": "pre-forward-once", "coalesce.join": "relaxed", "rate_gate.rate_per_s": 50,
		"limit.floor": 1, "fairness.default_weight": 2})
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err = all.Proxy(r, pgwire.NewKeyIssuer(r)); err != nil {
		t.Fatal(err)
	}
	if e, err = proxy.New(cfg); err != nil || e.RateGate() == nil || e.AdaptiveLimit() == nil || cfg.Retry.Kind != retry.KindPreForwardOnce ||
		cfg.Coalesce.Join != coalesce.JoinRelaxed || !e.AdmissionSnapshot().Fair.On {
		t.Fatalf("every chunk on: %v", err)
	}
}

// TestJoinLimitGateCoalesceRetryAndFairnessKeysAreValidatedTogether proves
// validation reports errors from limit, rate_gate, coalesce, retry, fairness,
// and queue keys in one joined error.
func TestJoinLimitGateCoalesceRetryAndFairnessKeysAreValidatedTogether(t *testing.T) {
	_, err := parseEdited(t, map[string]any{"limit.floor": -1, "limit.max_step": -4, "rate_gate.burst": -3, "coalesce.mode": "always",
		"retry.policy": "everything", "fairness.default_weight": -2, "queue.rule": "fifo"})
	if err == nil {
		t.Fatal("accepted bad keys of every chunk")
	}
	for _, key := range []string{"limit.floor", "limit.max_step", "rate_gate.burst", "coalesce.mode", "retry.policy:", "fairness.default_weight:", "queue.rule:"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("the joined error does not name %s:\n%v", key, err)
		}
	}
}
