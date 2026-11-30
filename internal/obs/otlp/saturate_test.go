package otlp_test

import (
	"math"
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
	"github.com/nickstrad/mini-gateway/internal/shell/otlphttp"
)

// TestTheOTLPTenantFoldSaturatesLikePromtext proves that folding overflowing
// tenant values into "other" saturates at math.MaxInt64 on the OTLP route.
func TestTheOTLPTenantFoldSaturatesLikePromtext(t *testing.T) {
	reg := new(obs.Registry)
	if err := reg.Declare("pool", obs.CounterDesc("folded", obs.LabelTenant, "count")); err != nil {
		t.Fatal(err)
	}
	s := obs.InstanceSnapshot{Instance: "gw", Seq: 1, Points: []obs.Point{
		{Component: "pool", Metric: "folded", Kind: obs.KindCounter, Value: math.MaxInt64, Labels: obs.Labels{Tenant: promtext.OtherTenant}},
		{Component: "pool", Metric: "folded", Kind: obs.KindCounter, Value: 1, Labels: obs.Labels{Tenant: strings.Repeat("z", 65)}},
	}}
	f := promtext.NewFolder(reg, promtext.Config{})
	f.Update(s)
	b := otlp.Job{Instance: s.Instance, Start: fixedStart, Time: fixedStart + 1, Snap: s, Fold: f.Frozen()}.Encode()
	d, err := otlphttp.Decode(reg, b)
	if err != nil {
		t.Fatal(err)
	}
	if v := d.Snapshot.Value("pool", "folded", obs.Labels{Tenant: promtext.OtherTenant}); v != math.MaxInt64 {
		t.Fatalf("the OTLP route folds MaxInt64 + 1 into %d, want the largest int64", v)
	}
}
