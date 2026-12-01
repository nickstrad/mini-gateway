package e2e

import (
	"fmt"
	"strings"
	"testing"
)

func scriptedStorms(hits ...bool) (func(n int) stormTry, *[]int) {
	var ran []int
	return func(n int) stormTry {
		ran = append(ran, n)
		return stormTry{hit: hits[n-1], kills: 26, ops: 1000 + n, codes: map[string]int{"08007": n}}
	}, &ran
}

func TestUntilStormHitsRepeatsANoHitStorm(t *testing.T) {
	try, ran := scriptedStorms(false, true, true)
	var logs []string
	err := untilStormHits(5, func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }, try)
	if err != nil {
		t.Fatalf("a hit on the second storm failed the arm: %v", err)
	}
	if len(*ran) != 2 || (*ran)[0] != 1 || (*ran)[1] != 2 {
		t.Fatalf("storms run %v, want [1 2]", *ran)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "storm 1 of 5: 26 kills, 1001 operations") {
		t.Fatalf("the no-hit storm was not logged: %q", logs)
	}
}

func TestUntilStormHitsFailsWhenNoStormHits(t *testing.T) {
	try, ran := scriptedStorms(false, false, false, false, false)
	var logs []string
	err := untilStormHits(5, func(f string, a ...any) { logs = append(logs, fmt.Sprintf(f, a...)) }, try)
	if err == nil {
		t.Fatal("five storms that hit nothing passed the arm")
	}
	if len(*ran) != 5 || len(logs) != 5 {
		t.Fatalf("ran %v storms and logged %d, want 5 and 5", *ran, len(logs))
	}
	for _, want := range []string{"the storm tested nothing", "in 5 storms", "map[08007:5]"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("message %q does not contain %q", err, want)
		}
	}
}

func TestUntilStormHitsStopsAtTheFirstHit(t *testing.T) {
	try, ran := scriptedStorms(true, false)
	if err := untilStormHits(5, func(string, ...any) {}, try); err != nil || len(*ran) != 1 {
		t.Fatalf("err %v after %v storms, want nil after [1]", err, *ran)
	}
}
