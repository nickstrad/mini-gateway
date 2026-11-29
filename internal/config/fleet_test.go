package config_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/config"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/pool"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/retry"
)

func fleetEdits(n, budget, rate, max int) map[string]any {
	return map[string]any{"fleet.instances": n, "fleet.backend_connections": budget, "fleet.connect_rate_per_s": rate,
		"fleet.backend_max_connections": max}
}

func merge(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func mustParse(t *testing.T, edits map[string]any) *config.File {
	t.Helper()
	f, err := parseEdited(t, edits)
	if err != nil {
		t.Fatalf("%v: %v", edits, err)
	}
	return f
}

func refusedNaming(t *testing.T, edits map[string]any, key string) error {
	t.Helper()
	_, err := parseEdited(t, edits)
	if err == nil {
		t.Fatalf("%v: accepted, want a refusal naming %s", edits, key)
	}
	if !errors.Is(err, config.ErrInvalid) && !errors.Is(err, proxy.ErrConfig) {
		t.Fatalf("%v: %v is not a configuration error", edits, err)
	}
	if !strings.Contains(err.Error(), key+":") {
		t.Fatalf("%v: %v does not name %s", edits, err, key)
	}
	return err
}

// TestFleetDivisionIsExactAtTheEdges proves floor division of connection and dial-rate
// budgets across boundary instance counts never exceeds the fleet budget.
func TestFleetDivisionIsExactAtTheEdges(t *testing.T) {
	r := &fixedRandom{}
	for _, c := range []struct {
		name               string
		n, budget, rate    int
		wantConns, wantDia int
	}{
		{"one instance", 1, 10, 10, 10, 10},
		{"two instances", 2, 10, 10, 5, 5},
		{"three instances, plan example", 3, 96, 30, 32, 10},
		{"seven instances with remainders", 7, 100, 50, 14, 7},
		{"budget equal to N", 7, 7, 7, 1, 1},
		{"largest per-instance pool", 3, 3 * proxy.MaxConnections, 3 * pool.MaxRatePerSec, proxy.MaxConnections, pool.MaxRatePerSec},
		{"largest instance count", proxy.MaxConnections, proxy.MaxConnections, proxy.MaxConnections, 1, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := mustParse(t, fleetEdits(c.n, c.budget, c.rate, c.budget+config.BackendReserve))
			cfg, err := f.Proxy(r, pgwire.NewKeyIssuer(r))
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Connections != c.wantConns || f.Pool.Connections != c.wantConns {
				t.Fatalf("pool %d (file %d), want %d", cfg.Connections, f.Pool.Connections, c.wantConns)
			}
			if cfg.Pool.RatePerSec != c.wantDia {
				t.Fatalf("connect rate %d, want %d", cfg.Pool.RatePerSec, c.wantDia)
			}
			if int64(cfg.Connections)*int64(c.n) > int64(c.budget) || int64(cfg.Pool.RatePerSec)*int64(c.n) > int64(c.rate) {
				t.Fatalf("shares exceed the fleet budget")
			}
		})
	}
}

// TestFleetRefusesNMoreThanABudgetNamingTheKey proves invalid instance counts or budgets
// smaller than fleet.instances are refused with an error naming the offending key.
func TestFleetRefusesNMoreThanABudgetNamingTheKey(t *testing.T) {
	refusedNaming(t, fleetEdits(5, 4, 10, 100), "fleet.backend_connections")
	refusedNaming(t, fleetEdits(5, 10, 4, 100), "fleet.connect_rate_per_s")
	refusedNaming(t, merge(fleetEdits(5, 10, 10, 100), map[string]any{"retry.policy": "pre-forward-once", "retry.floor": 4}), "retry.floor")
	refusedNaming(t, merge(fleetEdits(5, 10, 10, 100), map[string]any{"rate_gate.rate_per_s": 4}), "rate_gate.rate_per_s")
	refusedNaming(t, fleetEdits(proxy.MaxConnections+1, 10, 10, 100), "fleet.instances")
	refusedNaming(t, map[string]any{"fleet.instances": 1 << 62}, "fleet.instances")
	refusedNaming(t, map[string]any{"fleet.instances": 0, "fleet.backend_connections": -1}, "fleet.backend_connections")
	refusedNaming(t, fleetEdits(2, 2*proxy.MaxConnections+2, 10, 1<<30), "fleet.backend_connections")
	refusedNaming(t, map[string]any{"fleet.instances": 3, "pool.connections": proxy.MaxConnections + 1}, "pool.connections")
}

// TestFleetErrorsJoinAndEachNamesItsKey proves multiple fleet validation failures are
// joined and every failing key is named.
func TestFleetErrorsJoinAndEachNamesItsKey(t *testing.T) {
	err := refusedNaming(t, map[string]any{"fleet.instances": 4, "fleet.backend_connections": 3, "fleet.connect_rate_per_s": 2,
		"pool.max_connecting": -1}, "fleet.backend_connections")
	for _, key := range []string{"fleet.connect_rate_per_s:", "pool.max_connecting:"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("%v lacks %s", err, key)
		}
	}
}

// TestFleetDerivedBudgetHasNoOverflow proves deriving fleet.backend_connections handles
// maximum bounds cleanly and avoids blaming the derived budget when pool.connections overflows.
func TestFleetDerivedBudgetHasNoOverflow(t *testing.T) {
	f := mustParse(t, map[string]any{"fleet.instances": proxy.MaxConnections, "pool.connections": proxy.MaxConnections,
		"fleet.backend_max_connections": proxy.MaxConnections*proxy.MaxConnections + config.BackendReserve,
		"fleet.connect_rate_per_s":      proxy.MaxConnections})
	if f.Fleet.BackendConnections != proxy.MaxConnections*proxy.MaxConnections {
		t.Fatalf("derived budget %d", f.Fleet.BackendConnections)
	}
	refusedNaming(t, map[string]any{"fleet.instances": 3, "pool.connections": 1 << 62}, "pool.connections")
	if _, err := parseEdited(t, map[string]any{"fleet.instances": 3, "pool.connections": 1 << 62}); strings.Contains(err.Error(), "fleet.backend_connections") {
		t.Fatalf("an out-of-range pool also blamed the derived budget: %v", err)
	}
}

// TestFleetReserveIsExactAtItsLimit proves backend_max_connections accepts exactly
// backend_connections + BackendReserve and refuses one less.
func TestFleetReserveIsExactAtItsLimit(t *testing.T) {
	quiet := map[string]any{"pool.max_cancels": 1}
	mustParse(t, merge(fleetEdits(3, 96, 30, 96+config.BackendReserve), quiet))
	refusedNaming(t, merge(fleetEdits(3, 96, 30, 96+config.BackendReserve-1), quiet), "fleet.backend_max_connections")
	f := mustParse(t, fleetEdits(3, 96, 30, 120))
	if f.Pool.Connections != 32 {
		t.Fatalf("plan example: %d per instance", f.Pool.Connections)
	}
}

// TestFleetCancelConnectionsWarnBesideTheReserve proves the cancel-connection warning
// triggers whenever pooled + instances*max_cancels + reserve exceeds backend_max_connections.
func TestFleetCancelConnectionsWarnBesideTheReserve(t *testing.T) {
	plan := mustParse(t, fleetEdits(3, 96, 30, 120))
	w := strings.Join(plan.Warnings(), "\n")
	want := "fleet.backend_connections 96 + fleet.instances 3 x pool.max_cancels 16 + the reserve 3 is 147, more than fleet.backend_max_connections 120"
	if !strings.Contains(w, want) || !strings.Contains(w, "the largest pool.max_cancels that fits is 7") {
		t.Fatalf("warnings %q lack the cancel line", w)
	}
	exact := mustParse(t, merge(fleetEdits(3, 96, 30, 96+3*7+config.BackendReserve), map[string]any{"pool.max_cancels": 7}))
	if w := strings.Join(exact.Warnings(), "\n"); strings.Contains(w, "pool.max_cancels") {
		t.Fatalf("exactly at the limit warned: %q", w)
	}
	over := mustParse(t, merge(fleetEdits(3, 96, 30, 96+3*7+config.BackendReserve-1), map[string]any{"pool.max_cancels": 7}))
	if w := strings.Join(over.Warnings(), "\n"); !strings.Contains(w, "is 120, more than fleet.backend_max_connections 119") ||
		!strings.Contains(w, "the largest pool.max_cancels that fits is 6") {
		t.Fatalf("one over did not warn: %q", w)
	}
	none := mustParse(t, merge(fleetEdits(3, 96, 30, 96+config.BackendReserve+2), map[string]any{"pool.max_cancels": 1}))
	if w := strings.Join(none.Warnings(), "\n"); !strings.Contains(w, "no value of pool.max_cancels fits") {
		t.Fatalf("no room did not say so: %q", w)
	}
	big := mustParse(t, merge(fleetEdits(proxy.MaxConnections, proxy.MaxConnections, proxy.MaxConnections, proxy.MaxConnections+config.BackendReserve),
		map[string]any{"pool.max_cancels": pool.MaxCancelsLimit}))
	if w := strings.Join(big.Warnings(), "\n"); !strings.Contains(w, fmt.Sprintf("is %d,", proxy.MaxConnections+proxy.MaxConnections*pool.MaxCancelsLimit+config.BackendReserve)) {
		t.Fatalf("largest values: %q", w)
	}
}

// TestFleetEveryDividedBudgetReportsItsRemainder proves every fleet budget that leaves a
// floor-division remainder emits a warning naming the remainder and per-instance share.
func TestFleetEveryDividedBudgetReportsItsRemainder(t *testing.T) {
	f := mustParse(t, merge(fleetEdits(3, 100, 31, 200), map[string]any{"retry.policy": "pre-forward-once", "retry.floor": 10,
		"rate_gate.rate_per_s": 50, "pool.max_cancels": 1}))
	w := strings.Join(f.Warnings(), "\n")
	for _, want := range []string{"fleet.backend_connections 100 leaves a remainder of 1 over 3 instances; each takes 33",
		"fleet.connect_rate_per_s 31 leaves a remainder of 1 over 3 instances; each takes 10",
		"retry.floor 10 leaves a remainder of 1 over 3 instances; each takes 3",
		"rate_gate.rate_per_s 50 leaves a remainder of 2 over 3 instances; each takes 16"} {
		if !strings.Contains(w, want) {
			t.Errorf("warnings %q lack %q", w, want)
		}
	}
}

// TestFleetUnusedBudgetIsReported proves an explicit pool.connections below the fleet share
// emits an unused-budget warning, while a derived fleet budget does not.
func TestFleetUnusedBudgetIsReported(t *testing.T) {
	f := mustParse(t, merge(fleetEdits(3, 96, 30, 120), map[string]any{"pool.connections": 20, "pool.max_cancels": 1}))
	want := "pool.connections 20 is below the per-instance share 32 of fleet.backend_connections 96 over 3 instances; the fleet opens at most 60 and leaves 36 unused"
	if w := strings.Join(f.Warnings(), "\n"); !strings.Contains(w, want) {
		t.Fatalf("warnings %q lack %q", w, want)
	}
	derived := mustParse(t, map[string]any{"fleet.instances": 3, "pool.connections": 5})
	if derived.Fleet.BackendConnections != 15 {
		t.Fatalf("derived budget %d", derived.Fleet.BackendConnections)
	}
	for _, w := range derived.Warnings() {
		if strings.Contains(w, "unused") || strings.Contains(w, "fleet.backend_connections") {
			t.Fatalf("a derived budget warned: %q", w)
		}
	}
}

// TestFleetTimeoutsNestInsideTheDrainBound proves the loader refuses inner waits at or
// above the drain bound, accepts 1ns below, and saturates DrainBound on overflow.
func TestFleetTimeoutsNestInsideTheDrainBound(t *testing.T) {
	bound := proxy.DefaultStatement + proxy.DrainSlack
	if got := proxy.DefaultTimeouts().DrainBound(); got != bound {
		t.Fatalf("drain bound %s", got)
	}
	for _, key := range []string{"timeouts.queue_wait", "timeouts.idle_in_transaction", "timeouts.client_write", "timeouts.cleanup", "timeouts.reset"} {
		at := map[string]any{"timeouts.statement": "2s", key: "3s", "timeouts.queue_wait": "4s"}
		if key == "timeouts.queue_wait" {
			at[key] = "3s"
		}
		err := refusedNaming(t, at, key)
		if !strings.Contains(err.Error(), "drain (statement deadline + 1s)") {
			t.Errorf("%s at 3s against a drain bound of 3s: %v", key, err)
		}
	}
	quiet := mustParse(t, map[string]any{})
	if w := strings.Join(quiet.Warnings(), "\n"); strings.Contains(w, "drain") {
		t.Fatalf("the defaults warn about the drain: %q", w)
	}
	below := mustParse(t, map[string]any{"timeouts.statement": "5s", "timeouts.queue_wait": (6*time.Second - time.Nanosecond).String()})
	if w := strings.Join(below.Warnings(), "\n"); strings.Contains(w, "timeouts.queue_wait") {
		t.Fatalf("one below the bound warned: %q", w)
	}
	if b := (proxy.Timeouts{Statement: time.Duration(1<<63 - 1)}).DrainBound(); b != time.Duration(1<<63-1) {
		t.Fatalf("drain bound did not saturate: %d", b)
	}
	if n := len(proxy.DefaultTimeouts().Nesting()); n < 17 {
		t.Fatalf("%d nesting rows", n)
	}
}

// TestFleetDrainNestingRefusesEveryViolationAtOnce proves all waits exceeding the drain
// bound are reported together in one joined error.
func TestFleetDrainNestingRefusesEveryViolationAtOnce(t *testing.T) {
	_, err := parseEdited(t, map[string]any{"timeouts.statement": "2s", "timeouts.queue_wait": "32s", "timeouts.idle_in_transaction": "32s"})
	if err == nil {
		t.Fatal("two waits past the drain bound loaded")
	}
	for _, key := range []string{"timeouts.queue_wait:", "timeouts.idle_in_transaction:"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("the refusal does not name %s: %v", key, err)
		}
	}
}

// TestFleetRetryFloorIsDividedOnlyWhileOn proves retry.floor divides across instances
// without overflow when retries are enabled.
func TestFleetRetryFloorIsDividedOnlyWhileOn(t *testing.T) {
	on := mustParse(t, merge(fleetEdits(3, 12, 30, 100), map[string]any{"retry.policy": "pre-forward-once", "retry.floor": 30}))
	if on.RetryFloorPerInstance() != 10 {
		t.Fatalf("floor per instance %d", on.RetryFloorPerInstance())
	}
	big := mustParse(t, merge(fleetEdits(7, 14, 70, 100), map[string]any{"retry.policy": "pre-forward-once", "retry.floor": retry.MaxTokens, "retry.bucket_cap": retry.MaxTokens}))
	if big.RetryFloorPerInstance() != retry.MaxTokens/7 {
		t.Fatalf("largest floor per instance %d", big.RetryFloorPerInstance())
	}
}

// TestFleetSnapshotCarriesTheBudgetsAndThisInstancesShares proves FleetSnapshot populates
// both fleet-wide budgets and this instance's divided shares.
func TestFleetSnapshotCarriesTheBudgetsAndThisInstancesShares(t *testing.T) {
	f := mustParse(t, merge(fleetEdits(3, 96, 30, 120), map[string]any{"retry.policy": "pre-forward-once", "retry.floor": 30,
		"rate_gate.rate_per_s": 300}))
	s := f.FleetSnapshot()
	if s.Instances != 3 || s.BackendConnections != 96 || s.ConnectRate != 30 || s.BackendMax != 120 || s.Reserve != config.BackendReserve ||
		s.PoolShare != 32 || s.RateShare != 10 || s.RetryFloorShare != 10 || s.GateRateShare != 100 || s.MaxCancels != 16 {
		t.Fatalf("%+v", s)
	}
}

// TestFleetErrorsJoinWhenThePoolLeavesTheBudgetUnset proves out-of-range fleet keys are
// still validated and joined when an invalid pool.connections leaves the budget unset.
func TestFleetErrorsJoinWhenThePoolLeavesTheBudgetUnset(t *testing.T) {
	_, err := parseEdited(t, map[string]any{"pool.connections": 5000, "fleet.instances": 2, "fleet.backend_connections": nil,
		"fleet.connect_rate_per_s": -1, "fleet.backend_max_connections": -1})
	if err == nil {
		t.Fatal("accepted")
	}
	for _, key := range []string{"pool.connections:", "fleet.connect_rate_per_s:", "fleet.backend_max_connections:"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("the refusal does not name %s: %v", key, err)
		}
	}
}
