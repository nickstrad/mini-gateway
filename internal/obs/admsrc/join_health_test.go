package admsrc_test

import (
	"testing"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/admsrc"
	"github.com/nickstrad/mini-gateway/internal/obs/coalsrc"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/obs/poolsrc"
)

// TestJoinTheLimitHealthRuleRunsBesideEveryOtherChunksRule proves CheckLimit is
// registered once alongside database, breaker, admission, and coalescer rules
// and degrades alone when the limit reaches its floor.
func TestJoinTheLimitHealthRuleRunsBesideEveryOtherChunksRule(t *testing.T) {
	var names []string
	for _, r := range enginesrc.HealthRules() {
		names = append(names, r.Name)
	}
	want := []string{enginesrc.CheckDatabase, poolsrc.CheckBreaker, admsrc.CheckShedding, admsrc.CheckLimit, coalsrc.CheckCoalescer}
	for _, n := range want {
		if count(names, n) != 1 {
			t.Fatalf("health rules %v: %q not there exactly once", names, n)
		}
	}
	for _, atFloor := range []bool{false, true} {
		q := fairBusy(t)
		l, _ := admission.NewLimit(admission.LimitConfig{Adaptive: true, Floor: 1, Ceiling: 2})
		q.SetAdaptive(l)
		if atFloor {
			q.LimitSent(5 * admission.Millisecond)
			q.LimitTimeout(5 * admission.Millisecond)
		}
		s := collect(t, q, false)
		var tbl obs.HealthTable
		for _, r := range enginesrc.HealthRules() {
			if err := tbl.Add(r); err != nil {
				t.Fatal(err)
			}
			st, why := r.Check(s)
			if wantDegraded := atFloor && r.Name == admsrc.CheckLimit; (st == obs.StateDegraded) != wantDegraded || st == obs.StateFailed {
				t.Fatalf("at floor %v: rule %s is %v (%s)", atFloor, r.Name, st, why)
			}
		}
	}
}

func count(xs []string, x string) int {
	n := 0
	for _, v := range xs {
		if v == x {
			n++
		}
	}
	return n
}
