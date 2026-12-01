package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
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
	for i, line := range logs {
		head := fmt.Sprintf("storm %d of 5: 26 kills, %d operations, no statement lost in flight", i+1, 1001+i)
		if !strings.HasPrefix(line, head) {
			t.Fatalf("log %d is %q, want it to start with %q", i+1, line, head)
		}
		if repeats := strings.Contains(line, "repeating"); repeats != (i < 4) {
			t.Fatalf("log %d is %q: says repeating %v, want %v", i+1, line, repeats, i < 4)
		}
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

func drawGaps(seed uint64, n int) []time.Duration {
	g := newKillGaps(seed)
	out := make([]time.Duration, n)
	for i := range out {
		out[i] = g.next()
	}
	return out
}

func TestKillGapsStayWithinTheirBoundsAndReachBothEnds(t *testing.T) {
	for _, seed := range []uint64{0, 1, 42, 1 << 63, 18446744073709551615} {
		gaps := drawGaps(seed, 20000)
		lo, hi := gaps[0], gaps[0]
		for i, g := range gaps {
			if g < tierRRetryKillGapMin || g > tierRRetryKillGapMax {
				t.Fatalf("seed %d gap %d is %v, outside [%v, %v]", seed, i, g, tierRRetryKillGapMin, tierRRetryKillGapMax)
			}
			lo, hi = min(lo, g), max(hi, g)
		}
		if lo > tierRRetryKillGapMin+time.Millisecond || hi < tierRRetryKillGapMax-time.Millisecond {
			t.Fatalf("seed %d: gaps span only [%v, %v] over 20000 draws", seed, lo, hi)
		}
	}
}

func TestKillGapsAverageTheOldFixedGap(t *testing.T) {
	mean := (tierRRetryKillGapMin + tierRRetryKillGapMax) / 2
	if mean != 100*time.Millisecond {
		t.Fatalf("the bounds average %v, want the old fixed gap of 100ms", mean)
	}
	for _, seed := range []uint64{0, 1, 42, 1 << 63, 18446744073709551615} {
		var sum time.Duration
		gaps := drawGaps(seed, 20000)
		for _, g := range gaps {
			sum += g
		}
		avg := sum / time.Duration(len(gaps))
		if avg < mean-time.Millisecond || avg > mean+time.Millisecond {
			t.Fatalf("seed %d: mean gap %v over %d draws, want %v ± 1ms", seed, avg, len(gaps), mean)
		}
	}
}

func TestKillGapsRepeatForTheSameSeedAndDifferAcrossSeeds(t *testing.T) {
	a, b, c := drawGaps(7, 64), drawGaps(7, 64), drawGaps(8, 64)
	if !slices.Equal(a, b) {
		t.Fatal("seed 7 drew two different gap sequences")
	}
	if slices.Equal(a, c) {
		t.Fatal("seeds 7 and 8 drew the same gap sequence")
	}
}

func TestKillGapsFollowSplitMix64(t *testing.T) {
	for _, c := range []struct {
		seed uint64
		want []uint64
	}{{0, []uint64{0xe220a8397b1dcdaf, 0x6e789e6aa1b965f4, 0x06c45d188009454f}}, {1234567, []uint64{6457827717110365317, 3203168211198807973, 9817491932198370423}}} {
		g := newKillGaps(c.seed)
		for i, w := range c.want {
			if got := g.next64(); got != w {
				t.Fatalf("seed %d output %d is %d, want %d", c.seed, i, got, w)
			}
		}
	}
	span := uint64(tierRRetryKillGapMax - tierRRetryKillGapMin + 1)
	want := tierRRetryKillGapMin + time.Duration(0xe220a8397b1dcdaf%span)
	if got := newKillGaps(0).next(); got != want {
		t.Fatalf("seed 0 first gap %v, want %v", got, want)
	}
}

func TestStormSeedsOfOneArmDiffer(t *testing.T) {
	for _, first := range []uint64{0, 1, 42, 1 << 63, 18446744073709551615} {
		if got := tierRStormSeed(first, 1); got != first {
			t.Fatalf("storm 1 of first seed %d uses seed %d, want the first seed itself", first, got)
		}
		seen := map[uint64]int{}
		var runs [][]time.Duration
		for n := 1; n <= tierRRetryStorms; n++ {
			s := tierRStormSeed(first, n)
			if m, dup := seen[s]; dup {
				t.Fatalf("first seed %d: storms %d and %d share seed %d", first, m, n, s)
			}
			seen[s] = n
			gaps := drawGaps(s, 32)
			for m, prev := range runs {
				if slices.Equal(prev, gaps) {
					t.Fatalf("first seed %d: storms %d and %d draw the same gaps", first, m+1, n)
				}
			}
			runs = append(runs, gaps)
		}
	}
}

func TestStormFirstSeedTakesTheReplaySeed(t *testing.T) {
	got, err := tierRStormFirstSeed("18446744073709551615", 5)
	if err != nil || got != 18446744073709551615 {
		t.Fatalf("replay seed gave %d, %v", got, err)
	}
	if got, err := tierRStormFirstSeed("", 123456789); err != nil || got != 123456789 {
		t.Fatalf("no replay seed gave %d, %v, want the clock 123456789", got, err)
	}
	if _, err := tierRStormFirstSeed("off-1", 5); err == nil {
		t.Fatal("a malformed replay seed was accepted")
	}
}

func TestStormFirstSeedsDifferFromRunToRun(t *testing.T) {
	a, _ := tierRStormFirstSeed("", time.Now().UnixNano())
	time.Sleep(time.Microsecond)
	b, _ := tierRStormFirstSeed("", time.Now().UnixNano())
	if a == b {
		t.Fatalf("two runs without a replay seed both used seed %d", a)
	}
}
