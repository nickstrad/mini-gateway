package otlp_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/catalog"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
	"github.com/nickstrad/mini-gateway/internal/shell/otlphttp"
)

func catalogTenants() []string {
	out := []string{"other", `quo"te`, "new\nline", strings.Repeat("x", 70), "bad\xff", "ünï"}
	for i := 0; i < 40; i++ {
		out = append(out, "t"+strconv.Itoa(i))
	}
	return out
}

func labelValues(set obs.LabelSet, tenant string) obs.Labels {
	var l obs.Labels
	if set.Has(obs.LabelTenant) {
		l.Tenant = tenant
	}
	if set.Has(obs.LabelOutcome) {
		l.Outcome = "ok"
	}
	if set.Has(obs.LabelReason) {
		l.Reason = "r"
	}
	if set.Has(obs.LabelMode) {
		l.Mode = "m"
	}
	return l
}

func catalogSnapshot(reg *obs.Registry, round int, active func(round, i int) bool) obs.InstanceSnapshot {
	s := obs.InstanceSnapshot{Instance: "gw-cat", Seq: int64(round)}
	tenants := catalogTenants()
	for di, d := range reg.All() {
		ls := []obs.Labels{labelValues(d.Labels, "")}
		if d.Labels.Has(obs.LabelTenant) {
			ls = ls[:0]
			for i, tn := range tenants {
				if active(round, i) || round > 0 && active(round-1, i) {
					ls = append(ls, labelValues(d.Labels, tn))
				}
			}
		}
		for li, l := range ls {
			v := int64(100*di + li + round*(li%3))
			switch d.Kind {
			case obs.KindCounter:
				s.Points = append(s.Points, obs.Point{Component: d.Component, Metric: d.Name, Kind: d.Kind, Labels: l, Value: v})
			case obs.KindGauge:
				s.Points = append(s.Points, obs.Point{Component: d.Component, Metric: d.Name, Kind: d.Kind, Labels: l, Value: v - 50})
			default:
				h, _ := obs.NewHistogram(0, obs.DurationHi)
				h.RecordN(int64(1+li)*1000, int64(1+round))
				h.RecordN(int64(7+di)*3_000_000, 2)
				h.Record(100_000)
				h.Record(1)
				s.Hists = append(s.Hists, obs.HistPoint{Component: d.Component, Metric: d.Name, Labels: l, Unit: d.Unit, Buckets: h.Snapshot().Buckets})
			}
		}
	}
	s.Sort()
	return s
}

func churnActive(round, i int) bool {
	switch {
	case i < 10:
		return true
	case i < 30:
		return round < 4 || round%2 == 0
	default:
		return round >= 2 && (round+i)%3 != 0
	}
}

type promSeries struct {
	value  int64
	bounds []int64
	cum    []int64
	count  int64
	hist   bool
}

func seriesKey(family string, l obs.Labels, component string) string {
	return family + "|" + component + "|" + l.Tenant + "|" + l.Outcome + "|" + l.Reason + "|" + l.Mode
}

func fromProm(text []byte) (map[string]*promSeries, error) {
	fams, err := promtext.Parse(text)
	if err != nil {
		return nil, err
	}
	out := map[string]*promSeries{}
	for _, f := range fams {
		for _, x := range f.Samples {
			l := obs.Labels{Tenant: x.Label("tenant"), Outcome: x.Label("outcome"), Reason: x.Label("reason"), Mode: x.Label("mode")}
			k := seriesKey(f.Name, l, x.Label("component"))
			if f.Type != "histogram" {
				out[k] = &promSeries{value: x.Value}
				continue
			}
			s := out[k]
			if s == nil {
				s = &promSeries{hist: true}
				out[k] = s
			}
			switch {
			case x.Name == f.Name+"_count":
				s.count = x.Value
			case x.Label("le") != "+Inf":
				b, err := strconv.ParseInt(x.Label("le"), 10, 64)
				if err != nil {
					return nil, err
				}
				s.bounds = append(s.bounds, b)
				s.cum = append(s.cum, x.Value)
			}
		}
	}
	return out, nil
}

func fromOTLP(reg *obs.Registry, payload []byte) (map[string]*promSeries, error) {
	d, err := otlphttp.Decode(reg, payload)
	if err != nil {
		return nil, err
	}
	out := map[string]*promSeries{}
	for _, p := range d.Snapshot.Points {
		out[seriesKey(promtext.FamilyName(p.Component, p.Metric, p.Kind), p.Labels, p.Component)] = &promSeries{value: p.Value}
	}
	for i, h := range d.Hists {
		comp := d.Snapshot.Hists[i].Component
		out[seriesKey(h.Family, h.Labels, comp)] = &promSeries{hist: true, bounds: h.Bounds, cum: h.Cum, count: h.Count}
	}
	return out, nil
}

func compareRoutes(prom, push map[string]*promSeries) error {
	keys := func(m map[string]*promSeries) []string {
		var ks []string
		for k := range m {
			ks = append(ks, k)
		}
		slices.Sort(ks)
		return ks
	}
	pk, ok := keys(prom), keys(push)
	if !slices.Equal(pk, ok) {
		for _, k := range pk {
			if push[k] == nil {
				return fmt.Errorf("series %q only on the text route", k)
			}
		}
		for _, k := range ok {
			if prom[k] == nil {
				return fmt.Errorf("series %q only on the OTLP route", k)
			}
		}
	}
	for _, k := range pk {
		a, b := prom[k], push[k]
		if a.hist != b.hist || a.value != b.value || a.count != b.count || !slices.Equal(a.bounds, b.bounds) || !slices.Equal(a.cum, b.cum) {
			return fmt.Errorf("series %q differs: text %+v, OTLP %+v", k, *a, *b)
		}
	}
	return nil
}

func everyFamilyPresent(reg *obs.Registry, m map[string]*promSeries) error {
	for _, d := range reg.All() {
		fam := promtext.FamilyName(d.Component, d.Name, d.Kind) + "|"
		if !slices.ContainsFunc(keysOf(m), func(k string) bool { return strings.HasPrefix(k, fam) }) {
			return fmt.Errorf("%s.%s has no series", d.Component, d.Name)
		}
	}
	return nil
}

func keysOf(m map[string]*promSeries) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

func catalogRun(t *testing.T, rounds int) error {
	reg, err := catalog.Registry()
	if err != nil {
		t.Fatal(err)
	}
	cfg := promtext.Config{EvictAfter: 3}
	p := promtext.New(reg, nil, cfg)
	ck := &clock{}
	c, err := otlp.New(otlp.Config{Registry: reg, Prom: cfg, Interval: 4 * time.Second, Instance: "gw-cat", Clock: ck.read})
	if err != nil {
		t.Fatal(err)
	}
	for r := 0; r < rounds; r++ {
		ck.now = int64(r) * int64(time.Second)
		s := catalogSnapshot(reg, r, churnActive)
		if err := p.Export(s); err != nil {
			t.Fatal(err)
		}
		c.PushNext()
		if err := c.Export(s); err != nil {
			t.Fatal(err)
		}
		payload, a := encodeThen(c, ck.now)
		if a.Kind != otlp.ActSend {
			t.Fatalf("round %d: %+v", r, a)
		}
		if err := c.Done(a.ID, ck.now, otlp.Result{Outcome: otlp.Delivered}); err != nil {
			t.Fatal(err)
		}
		pm, err := fromProm(p.Last())
		if err != nil {
			t.Fatal(err)
		}
		om, err := fromOTLP(reg, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := everyFamilyPresent(reg, pm); err != nil {
			t.Fatalf("round %d, text route: %v", r, err)
		}
		if err := everyFamilyPresent(reg, om); err != nil {
			t.Fatalf("round %d, OTLP route: %v", r, err)
		}
		if err := compareRoutes(pm, om); err != nil {
			return fmt.Errorf("round %d: %w", r, err)
		}
		if r == rounds-1 && p.TenantsTracked() != c.PushStats().TenantsTracked {
			return fmt.Errorf("tenants tracked: text %d, OTLP %d", p.TenantsTracked(), c.PushStats().TenantsTracked)
		}
	}
	return nil
}

// TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog proves that promtext and
// OTLP emit identical families, labels, values, histograms, and tracked tenant
// counts across the full metric catalog under tenant churn.
func TestBothRoutesCarryTheSameSeriesOverTheWholeCatalog(t *testing.T) {
	rounds := 12
	if testing.Short() {
		rounds = 4
	}
	if err := catalogRun(t, rounds); err != nil {
		t.Fatal(err)
	}
}

// TestTheCatalogEqualityCatchesFoldingAtPushAndAShiftedBucket proves that the
// cross-route comparison detects both deferred slot updates and misindexed
// histogram buckets.
func TestTheCatalogEqualityCatchesFoldingAtPushAndAShiftedBucket(t *testing.T) {
	for _, plant := range []string{"fold-at-push", "bucket-shift"} {
		t.Run(plant, func(t *testing.T) {
			defer otlp.SetPlant(plant)()
			if plant == "fold-at-push" {
				if err := catalogRunEvery(t, 12, 4); err == nil {
					t.Fatal("updating slots only at push time gave equal routes; the test could not fail")
				}
				return
			}
			if err := catalogRun(t, 3); err == nil {
				t.Fatal("a shifted bucket gave equal routes; the test could not fail")
			}
		})
	}
}

func catalogRunEvery(t *testing.T, rounds, every int) error {
	reg, err := catalog.Registry()
	if err != nil {
		t.Fatal(err)
	}
	cfg := promtext.Config{EvictAfter: 3}
	p := promtext.New(reg, nil, cfg)
	ck := &clock{}
	c, err := otlp.New(otlp.Config{Registry: reg, Prom: cfg, Interval: time.Duration(every) * time.Second, Instance: "gw-cat", Clock: ck.read})
	if err != nil {
		t.Fatal(err)
	}
	for r := 0; r < rounds; r++ {
		ck.now = int64(r) * int64(time.Second)
		s := catalogSnapshot(reg, r, churnActive)
		_ = p.Export(s)
		_ = c.Export(s)
		payload, a := encodeThen(c, ck.now)
		if a.Kind != otlp.ActSend {
			continue
		}
		_ = c.Done(a.ID, ck.now, otlp.Result{Outcome: otlp.Delivered})
		pm, _ := fromProm(p.Last())
		om, err := fromOTLP(reg, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := compareRoutes(pm, om); err != nil {
			return err
		}
	}
	return nil
}

// TestOtherCanDecreaseOnBothRoutesWhenATenantGainsASlot proves that when a
// tenant moves from "other" into a labelled slot, the "other" counter drops
// identically on both promtext and OTLP routes.
func TestOtherCanDecreaseOnBothRoutesWhenATenantGainsASlot(t *testing.T) {
	reg, _ := churn(1)
	cfg := promtext.Config{TenantMax: 1, EvictAfter: 2}
	p := promtext.New(reg, nil, cfg)
	ck := &clock{}
	c, err := otlp.New(otlp.Config{Registry: reg, Prom: cfg, Interval: time.Second, Instance: "gw", Clock: ck.read})
	if err != nil {
		t.Fatal(err)
	}
	point := func(tn string, v int64) obs.Point {
		return obs.Point{Component: obs.ComponentAdmission, Metric: "requests", Kind: obs.KindCounter, Labels: obs.Labels{Tenant: tn}, Value: v}
	}
	snaps := []obs.InstanceSnapshot{
		{Points: []obs.Point{point("a", 1), point("b", 5)}},
		{Points: []obs.Point{point("a", 1), point("b", 5)}},
		{Points: []obs.Point{point("a", 1), point("b", 5)}},
		{Points: []obs.Point{point("a", 1), point("b", 6)}},
	}
	var promOther, pushOther []int64
	for i, s := range snaps {
		s.Seq = int64(i)
		s.Sort()
		ck.now = int64(i) * int64(time.Second)
		_ = p.Export(s)
		_ = c.Export(s)
		payload, a := encodeThen(c, ck.now)
		_ = c.Done(a.ID, ck.now, otlp.Result{Outcome: otlp.Delivered})
		pm, _ := fromProm(p.Last())
		om, _ := fromOTLP(reg, payload)
		k := seriesKey("mg_admission_requests_total", obs.Labels{Tenant: "other"}, "admission")
		promOther, pushOther = append(promOther, valueOr(pm[k])), append(pushOther, valueOr(om[k]))
	}
	if !slices.Equal(promOther, pushOther) {
		t.Fatalf("other on the text route %v, on the OTLP route %v", promOther, pushOther)
	}
	if !slices.ContainsFunc([]int{1, 2, 3}, func(i int) bool { return promOther[i] < promOther[i-1] }) {
		t.Fatalf("other never decreased: %v", promOther)
	}
}

func valueOr(s *promSeries) int64 {
	if s == nil {
		return 0
	}
	return s.value
}
