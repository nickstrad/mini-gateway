package obs

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

type refKey struct {
	component, metric string
	kind              Kind
	unit              Unit
	labels            Labels
}

type refMerge struct {
	points map[refKey]int64
	hists  map[refKey]map[[2]int64]int64
}

func referenceMerge(reg *Registry, snaps ...InstanceSnapshot) refMerge {
	r := refMerge{points: map[refKey]int64{}, hists: map[refKey]map[[2]int64]int64{}}
	for _, s := range snaps {
		for _, p := range s.Points {
			k := refKey{component: p.Component, metric: p.Metric, kind: p.Kind, labels: p.Labels}
			d, _ := reg.Lookup(p.Component, p.Metric)
			old, seen := r.points[k]
			switch {
			case !seen:
				r.points[k] = p.Value
			case d.Merge == MergeMax:
				if p.Value > old {
					r.points[k] = p.Value
				}
			default:
				r.points[k] = old + p.Value
			}
		}
		for _, h := range s.Hists {
			k := refKey{component: h.Component, metric: h.Metric, kind: KindHistogram, unit: h.Unit, labels: h.Labels}
			if r.hists[k] == nil {
				r.hists[k] = map[[2]int64]int64{}
			}
			for _, b := range h.Buckets {
				r.hists[k][[2]int64{b.Lo, b.Hi}] += b.Count
			}
		}
	}
	return r
}

func asReference(s InstanceSnapshot) (refMerge, error) {
	r := refMerge{points: map[refKey]int64{}, hists: map[refKey]map[[2]int64]int64{}}
	for _, p := range s.Points {
		k := refKey{component: p.Component, metric: p.Metric, kind: p.Kind, labels: p.Labels}
		if _, dup := r.points[k]; dup {
			return r, fmt.Errorf("merged output holds %v twice", k)
		}
		r.points[k] = p.Value
	}
	for _, h := range s.Hists {
		k := refKey{component: h.Component, metric: h.Metric, kind: KindHistogram, unit: h.Unit, labels: h.Labels}
		if _, dup := r.hists[k]; dup {
			return r, fmt.Errorf("merged output holds histogram %v twice", k)
		}
		r.hists[k] = map[[2]int64]int64{}
		for i, b := range h.Buckets {
			if i > 0 && (h.Buckets[i-1].Lo > b.Lo || h.Buckets[i-1].Lo == b.Lo && h.Buckets[i-1].Hi >= b.Hi) {
				return r, fmt.Errorf("histogram %v buckets out of order", k)
			}
			r.hists[k][[2]int64{b.Lo, b.Hi}] = b.Count
		}
	}
	return r, nil
}

func sameReference(a, b refMerge) error {
	if len(a.points) != len(b.points) || len(a.hists) != len(b.hists) {
		return fmt.Errorf("%d points and %d histograms, reference %d and %d", len(a.points), len(a.hists), len(b.points), len(b.hists))
	}
	for k, v := range a.points {
		if w, ok := b.points[k]; !ok || w != v {
			return fmt.Errorf("%v: %d, reference %d (present %v)", k, v, w, ok)
		}
	}
	for k, bs := range a.hists {
		ws := b.hists[k]
		if len(ws) != len(bs) {
			return fmt.Errorf("%v: %d buckets, reference %d", k, len(bs), len(ws))
		}
		for lohi, c := range bs {
			if ws[lohi] != c {
				return fmt.Errorf("%v bucket %v: %d, reference %d", k, lohi, c, ws[lohi])
			}
		}
	}
	return nil
}

func randomSnapshot(r *rand.Rand, reg *Registry, instance string) InstanceSnapshot {
	s := InstanceSnapshot{Instance: instance, Build: "b", ConfigFingerprint: "f"}
	tenants := []string{"t0", "t1", "t2", "t3"}
	outcomes := []string{"ok", "err"}
	for range r.IntN(12) {
		switch r.IntN(4) {
		case 0:
			s.Points = append(s.Points, Point{Component: ComponentPool, Metric: "requests", Kind: KindCounter,
				Labels: Labels{Tenant: tenants[r.IntN(len(tenants))], Outcome: outcomes[r.IntN(2)]}, Value: r.Int64N(1000)})
		case 1:
			s.Points = append(s.Points, Point{Component: ComponentPool, Metric: "events", Kind: KindCounter, Value: r.Int64N(1000)})
		case 2:
			s.Points = append(s.Points, Point{Component: ComponentPool, Metric: "in_use", Kind: KindGauge, Value: r.Int64N(40) - 10})
		default:
			s.Points = append(s.Points, Point{Component: ComponentPool, Metric: "largest", Kind: KindGauge, Value: r.Int64N(500)})
		}
	}
	for range r.IntN(3) {
		h := HistPoint{Component: ComponentPool, Metric: "wait", Unit: UnitNs, Labels: Labels{Tenant: tenants[r.IntN(len(tenants))]}}
		lo := int64(0)
		for range 1 + r.IntN(6) {
			lo += 1 + r.Int64N(4)
			h.Buckets = append(h.Buckets, Bucket{Lo: lo, Hi: lo, Count: 1 + r.Int64N(9)})
		}
		s.Hists = append(s.Hists, h)
	}
	uniq := map[refKey]bool{}
	s.Points = slices.DeleteFunc(s.Points, func(p Point) bool {
		k := refKey{component: p.Component, metric: p.Metric, labels: p.Labels}
		defer func() { uniq[k] = true }()
		return uniq[k]
	})
	s.Hists = slices.DeleteFunc(s.Hists, func(h HistPoint) bool {
		k := refKey{component: h.Component, metric: h.Metric, labels: h.Labels, kind: KindHistogram}
		defer func() { uniq[k] = true }()
		return uniq[k]
	})
	s.Sort()
	return s
}

func randomFleet(r *rand.Rand, reg *Registry, n int) []InstanceSnapshot {
	out := make([]InstanceSnapshot, n)
	for i := range out {
		out[i] = randomSnapshot(r, reg, fmt.Sprintf("sim-%d", i+1))
	}
	return out
}

func checkAgainstReference(t *testing.T, reg *Registry, label string, snaps ...InstanceSnapshot) InstanceSnapshot {
	t.Helper()
	got, err := Merge(reg, "fleet", snaps...)
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	as, err := asReference(got)
	if err != nil {
		t.Fatalf("%s: %v", label, err)
	}
	if err := sameReference(as, referenceMerge(reg, snaps...)); err != nil {
		t.Fatalf("%s: Merge differs from the reference: %v", label, err)
	}
	return got
}

// TestMergeEqualsAnIndependentReferenceForOneToEightInstances proves obs.Merge
// agrees with an independent map-based reference over random 1-to-8-instance fleets.
func TestMergeEqualsAnIndependentReferenceForOneToEightInstances(t *testing.T) {
	reg := synthRegistry(t)
	for seed := uint64(0); seed < uint64(seeds()); seed++ {
		r := rand.New(rand.NewPCG(seed, 0x6d657267))
		n := 1 + r.IntN(8)
		snaps := randomFleet(r, reg, n)
		checkAgainstReference(t, reg, fmt.Sprintf("seed %d, %d instances", seed, n), snaps...)
	}
	t.Logf("%d random fleets of 1 to 8 instances", seeds())
}

// TestMergeLawsAgainstTheReference proves obs.Merge satisfies identity, commutativity,
// associativity, and high-water-by-max across randomized 3-instance fleets.
func TestMergeLawsAgainstTheReference(t *testing.T) {
	reg := synthRegistry(t)
	for seed := uint64(0); seed < uint64(seeds()); seed++ {
		r := rand.New(rand.NewPCG(seed, 0x6c617773))
		snaps := randomFleet(r, reg, 3)
		a, b, c := snaps[0], snaps[1], snaps[2]
		one := checkAgainstReference(t, reg, "identity", a)
		if err := sameReference(mustRef(t, one), mustRef(t, a)); err != nil {
			t.Fatalf("seed %d: identity: %v", seed, err)
		}
		ab := checkAgainstReference(t, reg, "ab", a, b)
		ba := checkAgainstReference(t, reg, "ba", b, a)
		if err := sameReference(mustRef(t, ab), mustRef(t, ba)); err != nil {
			t.Fatalf("seed %d: commutativity: %v", seed, err)
		}
		left := checkAgainstReference(t, reg, "(ab)c", ab, c)
		bc := checkAgainstReference(t, reg, "bc", b, c)
		right := checkAgainstReference(t, reg, "a(bc)", a, bc)
		if err := sameReference(mustRef(t, left), mustRef(t, right)); err != nil {
			t.Fatalf("seed %d: associativity: %v", seed, err)
		}
		var hw int64
		for _, s := range snaps {
			hw = max(hw, s.Value(ComponentPool, "largest", Labels{}))
		}
		if got := left.Value(ComponentPool, "largest", Labels{}); got != hw {
			t.Fatalf("seed %d: high-water %d, largest instance %d", seed, got, hw)
		}
	}
	t.Logf("%d cases of identity, commutativity, associativity and high-water by max", 4*seeds())
}

// TestTheMergeReferenceCatchesAWrongMerge proves the reference comparator detects a
// high-water gauge perturbed below the fleet maximum.
func TestTheMergeReferenceCatchesAWrongMerge(t *testing.T) {
	reg := synthRegistry(t)
	r := rand.New(rand.NewPCG(1, 2))
	for range 50 {
		snaps := randomFleet(r, reg, 3)
		got, err := Merge(reg, "fleet", snaps...)
		if err != nil {
			t.Fatal(err)
		}
		for i := range got.Points {
			if got.Points[i].Metric == "largest" && got.Points[i].Value > 0 {
				got.Points[i].Value--
				if sameReference(mustRef(t, got), referenceMerge(reg, snaps...)) == nil {
					t.Fatal("a high-water mark one below its maximum passed")
				}
				return
			}
		}
	}
	t.Fatal("no case had a high-water mark")
}

func mustRef(t *testing.T, s InstanceSnapshot) refMerge {
	t.Helper()
	r, err := asReference(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
