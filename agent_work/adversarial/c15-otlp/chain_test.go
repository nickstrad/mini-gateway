package adv_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
	"github.com/nickstrad/mini-gateway/test/e2e"
)

func chainInput(t *testing.T, s obs.InstanceSnapshot) e2e.ChainInput {
	t.Helper()
	r := registry(t)
	p := promtext.New(r, nil, promtext.Config{})
	if err := p.Export(s); err != nil {
		t.Fatal(err)
	}
	fs, err := promtext.Parse(p.Last())
	if err != nil {
		t.Fatal(err)
	}
	in := e2e.ChainInput{Registry: r, Instance: s.Instance, TenantMax: 32, CSV: s}
	for _, f := range fs {
		for _, p := range f.Samples {
			l := map[string]string{"instance": s.Instance, "service_instance_id": s.Instance}
			for _, kv := range p.Labels {
				l[kv[0]] = kv[1]
			}
			in.Prom = append(in.Prom, e2e.PromSample{Name: p.Name, Labels: l, Value: float64(p.Value)})
		}
	}
	return in
}
func passes(in e2e.ChainInput) bool {
	for _, c := range e2e.CompareChain(in) {
		if !c.Pass() {
			return false
		}
	}
	return true
}
func assertControl(t *testing.T, in e2e.ChainInput) {
	t.Helper()
	if !passes(in) {
		t.Fatalf("positive control rejected: %+v", e2e.CompareChain(in))
	}
}
func TestAdv_C3_UnknownZeroBucket(t *testing.T) {
	replay(t)
	in := chainInput(t, snap(7))
	assertControl(t, in)
	in.Prom = append(in.Prom, e2e.PromSample{Name: "mg_invented_metric_bucket", Labels: map[string]string{"instance": "adv", "service_instance_id": "adv", "component": "pool", "le": "+Inf"}, Value: 0})
	if passes(in) {
		t.Fatal("chain accepted undeclared zero histogram family mg_invented_metric_bucket")
	}
}
func TestAdv_C3_NonzeroCollectorSum(t *testing.T) {
	replay(t)
	s := snap(7)
	s.Hists = []obs.HistPoint{{Component: "pool", Metric: "adv_hist", Unit: obs.UnitNs, Buckets: []obs.Bucket{{Lo: 0, Hi: 1, Count: 1}}}}
	in := chainInput(t, s)
	assertControl(t, in)
	in.Prom = append(in.Prom, e2e.PromSample{Name: "mg_pool_adv_hist_sum", Labels: map[string]string{"instance": "adv", "service_instance_id": "adv", "component": "pool"}, Value: 123})
	if passes(in) {
		t.Fatal("chain accepted histogram _sum=123; only documented exception is sum=0")
	}
}
func TestAdv_C3_ExtraReasonOnScalar(t *testing.T) {
	replay(t)
	in := chainInput(t, snap(7))
	assertControl(t, in)
	in.Prom[0].Labels["reason"] = "unrequested"
	if passes(in) {
		t.Fatal("unexpected scalar label accepted")
	}
}
func TestAdv_F1_IntegerPrecisionCollision(t *testing.T) {
	replay(t)
	in := chainInput(t, snap(1<<53))
	assertControl(t, in)
	in.CSV.Points[0].Value++
	if passes(in) {
		t.Fatal("CSV 9007199254740993 accepted as equal to Prometheus 9007199254740992")
	}
}
func TestAdv_F1_OtherWrongMergeRule(t *testing.T) {
	replay(t)
	s := snap(11)
	s.Points[0].Labels.Tenant = "other"
	p := s.Points[0]
	p.Value = 3
	p.Labels.Tenant = string(make([]byte, 70))
	s.Points = append(s.Points, p)
	in := chainInput(t, s)
	assertControl(t, in)
	in.Prom[0].Value = 11
	if passes(in) {
		t.Fatal("other max accepted instead of sum")
	}
}
func TestAdv_F1_NonfiniteGauge(t *testing.T) {
	replay(t)
	s := snap(7)
	s.Points[0].Metric = "adv_level"
	s.Points[0].Kind = obs.KindGauge
	s.Points[0].Labels = obs.Labels{}
	in := chainInput(t, s)
	assertControl(t, in)
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		in.Prom[0].Value = v
		if passes(in) {
			t.Fatalf("nonfinite gauge %v accepted", v)
		}
	}
}
func histogramInput(t *testing.T) e2e.ChainInput {
	s := snap(7)
	s.Hists = []obs.HistPoint{{Component: "pool", Metric: "adv_hist", Unit: obs.UnitNs, Buckets: []obs.Bucket{{Lo: 1, Hi: 2, Count: 9}, {Lo: 100000, Hi: 100001, Count: 4}}}}
	return chainInput(t, s)
}
func TestAdv_F2_EquivalentScientificBounds(t *testing.T) {
	replay(t)
	in := histogramInput(t)
	assertControl(t, in)
	for i := range in.Prom {
		if in.Prom[i].Labels["le"] == "100000" {
			in.Prom[i].Labels["le"] = "1e5"
		}
	}
	if !passes(in) {
		t.Fatalf("numeric equal le rejected: %+v", e2e.CompareChain(in))
	}
}
func TestAdv_F2_FractionalBoundCorruption(t *testing.T) {
	replay(t)
	in := histogramInput(t)
	assertControl(t, in)
	for i := range in.Prom {
		if in.Prom[i].Labels["le"] == "100000" {
			in.Prom[i].Labels["le"] = "100000.5"
		}
	}
	if passes(in) {
		t.Fatal("fractional bucket boundary accepted")
	}
}
func TestAdv_F2_InfiniteBucketPrecisionCollision(t *testing.T) {
	replay(t)
	s := snap(1)
	s.Hists = []obs.HistPoint{{Component: "pool", Metric: "adv_hist", Unit: obs.UnitNs, Buckets: []obs.Bucket{{Lo: 0, Hi: math.MaxInt64, Count: 1 << 53}}}}
	in := chainInput(t, s)
	assertControl(t, in)
	in.CSV.Hists[0].Buckets[0].Count++
	if passes(in) {
		t.Fatal("histogram count differing by one beyond 2^53 accepted")
	}
}
func fleetAttack(t *testing.T, mode int) {
	replay(t)
	r := registry(t)
	var ss []obs.InstanceSnapshot
	for i := 0; i < 3; i++ {
		s := snap(int64(7 + i))
		s.Instance = fmt.Sprintf("adv-%d", i)
		p := s.Points[0]
		p.Metric = "adv_peak"
		p.Kind = obs.KindGauge
		p.Value = int64(100 + i)
		s.Points = append(s.Points, p)
		ss = append(ss, s)
	}
	merged, err := obs.Merge(r, "fleet", ss...)
	if err != nil {
		t.Fatal(err)
	}
	in := chainInput(t, merged)
	in.Fleet = true
	in.Labelled = map[string]bool{"a": true}
	assertControl(t, in)
	switch mode {
	case 0:
		for i := range in.Prom {
			if in.Prom[i].Name == "mg_pool_adv_peak" {
				in.Prom[i].Value = 303
			}
		}
	case 1:
		for i := range in.Prom {
			if in.Prom[i].Name == "mg_pool_adv_count_total" {
				in.Prom[i].Value -= 8
			}
		}
	case 2:
		in.Prom = append(in.Prom, in.Prom[0])
	}
	if passes(in) {
		t.Fatalf("fleet corruption %d accepted", mode)
	}
}
func TestAdv_F3_MaxMetricSummedAcrossFleet(t *testing.T)  { fleetAttack(t, 0) }
func TestAdv_F3_OneInstanceContributionLost(t *testing.T) { fleetAttack(t, 1) }
func TestAdv_F3_DuplicateFleetSeries(t *testing.T)        { fleetAttack(t, 2) }
func recovery(t *testing.T, mode int) {
	var n int64
	c := core(t, &n, 1000000000)
	for i := 1; i <= 12; i++ {
		n = int64(i) * 1000000000
		_ = c.Export(snap(int64(i)))
		a := next(t, c, n)
		switch mode {
		case 0:
			finish(t, c, a, n, structResultTransport())
		case 1:
			finish(t, c, a, a.Deadline, structResultDelivered())
		case 2:
			if i%2 == 0 {
				finish(t, c, a, n, structResultTransport())
			} else {
				finish(t, c, a, n, structResultDelivered())
			}
		}
	}
	n += 1000000000
	_ = c.Export(snap(999))
	a := next(t, c, n)
	d := decode(t, registry(t), a.Payload)
	finish(t, c, a, n, structResultDelivered())
	if d.Snapshot.Points[0].Value != 999 {
		t.Fatalf("recovery sent stale cumulative value %+v", d.Snapshot.Points)
	}
	if c.LastDeliveredSeq() != 999 {
		t.Fatal("final snapshot not delivered")
	}
}
func TestAdv_F5_RecoveryAfterTransportOutage(t *testing.T) { recovery(t, 0) }
func TestAdv_F5_RecoveryAfterDeadlineOutage(t *testing.T)  { recovery(t, 1) }
func TestAdv_F5_RecoveryAfterFlapping(t *testing.T)        { recovery(t, 2) }
func TestAdv_F6_CleanObsUpDown(t *testing.T) {
	t.Skip("brief prohibits containers and work outside current worktree; clean-clone live stack not attacked")
}
func TestAdv_F6_CleanRunUpDown(t *testing.T) {
	t.Skip("brief prohibits containers and work outside current worktree; clean-clone gateway stack not attacked")
}
func TestAdv_F6_CleanChainCleanup(t *testing.T) {
	t.Skip("brief explicitly prohibits scripts/obs-chain.sh; live cleanup not attacked")
}
