package promtext_test

import (
	"math"
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
)

func foldRegistry(t *testing.T) *obs.Registry {
	t.Helper()
	r := new(obs.Registry)
	if err := r.Declare("pool", obs.CounterDesc("folded", obs.LabelTenant, "count"), obs.GaugeDesc("level", obs.LabelTenant, "level"),
		obs.HistogramDesc("lat", obs.LabelTenant, obs.UnitNs, "hist")); err != nil {
		t.Fatal(err)
	}
	return r
}

func overflowingSnapshot() obs.InstanceSnapshot {
	long := strings.Repeat("z", 65)
	s := obs.InstanceSnapshot{Instance: "gw", Seq: 1}
	for _, tn := range []string{promtext.OtherTenant, long} {
		v := int64(math.MaxInt64)
		g := int64(math.MinInt64)
		if tn == long {
			v, g = 1, -1
		}
		s.Points = append(s.Points,
			obs.Point{Component: "pool", Metric: "folded", Kind: obs.KindCounter, Value: v, Labels: obs.Labels{Tenant: tn}},
			obs.Point{Component: "pool", Metric: "level", Kind: obs.KindGauge, Value: g, Labels: obs.Labels{Tenant: tn}})
		s.Hists = append(s.Hists, obs.HistPoint{Component: "pool", Metric: "lat", Unit: obs.UnitNs, Labels: obs.Labels{Tenant: tn},
			Buckets: []obs.Bucket{{Lo: 0, Hi: 1, Count: v}}})
	}
	return s
}

// TestTheTenantFoldSaturatesInsteadOfWrapping proves that folding overflowing
// counters, gauges, and histograms into "other" clamps at int64 bounds in both
// Folder.Series and rendered Prometheus text.
func TestTheTenantFoldSaturatesInsteadOfWrapping(t *testing.T) {
	reg := foldRegistry(t)
	f := promtext.NewFolder(reg, promtext.Config{})
	s := overflowingSnapshot()
	f.Update(s)
	series := f.Series(s)
	if len(series) != 3 {
		t.Fatalf("%d series, want the three folded into other", len(series))
	}
	for _, x := range series {
		switch x.Kind {
		case obs.KindHistogram:
			if x.Count != math.MaxInt64 || x.Cum[0] != math.MaxInt64 {
				t.Fatalf("histogram fold %+v, want saturated at the largest int64", x)
			}
		case obs.KindGauge:
			if x.Value != math.MinInt64 {
				t.Fatalf("gauge fold %d, want saturated at the smallest int64", x.Value)
			}
		default:
			if x.Value != math.MaxInt64 {
				t.Fatalf("counter fold %d, want saturated at the largest int64", x.Value)
			}
		}
	}
	a := promtext.New(reg, nil, promtext.Config{})
	if err := a.Export(s); err != nil {
		t.Fatal(err)
	}
	out := string(a.Last())
	if !strings.Contains(out, `mg_pool_folded_total{component="pool",tenant="other"} 9223372036854775807`) || strings.Contains(out, "} -9223372036854775808\n"+"mg_pool_folded") {
		t.Fatalf("promtext output:\n%s", out)
	}
}

// TestSatAdd proves that SatAdd clamps positive and negative overflow without
// affecting in-range sums.
func TestSatAdd(t *testing.T) {
	for _, c := range [][3]int64{
		{1, 2, 3}, {math.MaxInt64, 1, math.MaxInt64}, {math.MaxInt64 - 1, 1, math.MaxInt64}, {math.MinInt64, -1, math.MinInt64},
		{-5, 3, -2}, {math.MaxInt64, math.MinInt64, -1},
	} {
		if got := promtext.SatAdd(c[0], c[1]); got != c[2] {
			t.Errorf("SatAdd(%d, %d) = %d, want %d", c[0], c[1], got, c[2])
		}
	}
}
