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
			if g < 50*time.Millisecond || g > 150*time.Millisecond {
				t.Fatalf("seed %d gap %d is %v, outside [50ms, 150ms]", seed, i, g)
			}
			lo, hi = min(lo, g), max(hi, g)
		}
		if lo > 51*time.Millisecond || hi < 149*time.Millisecond {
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
	if got, want := newKillGaps(0).next(), 66524998*time.Nanosecond; got != want {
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

func readings(values ...int64) (func() int64, *int) {
	var reads int
	return func() int64 {
		reads++
		return values[reads-1]
	}, &reads
}

func noReplay(string) string { return "" }

func armSeeds(t *testing.T, getenv func(string) string, clock func() int64) []uint64 {
	t.Helper()
	var seeds []uint64
	try, err := tierRArmTry(getenv, clock, func(n int, seed uint64) stormTry {
		seeds = append(seeds, seed)
		return stormTry{hit: n == tierRRetryStorms}
	})
	if err != nil {
		t.Fatalf("arm seed: %v", err)
	}
	if err := untilStormHits(tierRRetryStorms, func(string, ...any) {}, try); err != nil {
		t.Fatalf("scripted arm failed: %v", err)
	}
	return seeds
}

func TestStormFirstSeedsDifferFromRunToRun(t *testing.T) {
	clock, reads := readings(1796170418131273967, 1796170426489865793)
	a, b := armSeeds(t, noReplay, clock), armSeeds(t, noReplay, clock)
	if *reads != 2 {
		t.Fatalf("two arms read the clock %d times, want once each", *reads)
	}
	if a[0] != 1796170418131273967 || b[0] != 1796170426489865793 {
		t.Fatalf("storm 1 seeds %d and %d, want the clock readings 1796170418131273967 and 1796170426489865793", a[0], b[0])
	}
	if a[0] == b[0] {
		t.Fatalf("two runs without a replay seed both used seed %d", a[0])
	}
}

func TestStormSeedsReachEveryStormOfTheArm(t *testing.T) {
	clock, _ := readings(42)
	seeds := armSeeds(t, noReplay, clock)
	if len(seeds) != tierRRetryStorms {
		t.Fatalf("the arm ran %d storms, want %d", len(seeds), tierRRetryStorms)
	}
	for n, s := range seeds {
		if want := tierRStormSeed(42, n+1); s != want {
			t.Fatalf("storm %d got seed %d, want %d", n+1, s, want)
		}
		if n > 0 && s == seeds[0] {
			t.Fatalf("storm %d reuses storm 1's seed %d", n+1, s)
		}
	}
}

func TestStormSeedsTakeTheReplayVariable(t *testing.T) {
	clock, _ := readings(5, 6)
	env := func(k string) string {
		if k == "MG_RETRY_STORM_SEED" {
			return "18446744073709551615"
		}
		return ""
	}
	if seeds := armSeeds(t, env, clock); seeds[0] != 18446744073709551615 {
		t.Fatalf("storm 1 seed %d with MG_RETRY_STORM_SEED=18446744073709551615", seeds[0])
	}
	bad := func(string) string { return "off-1" }
	if _, err := tierRArmTry(bad, clock, func(int, uint64) stormTry { return stormTry{} }); err == nil {
		t.Fatal("a malformed MG_RETRY_STORM_SEED was accepted")
	}
}
