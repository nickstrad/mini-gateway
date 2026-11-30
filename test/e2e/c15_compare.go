package e2e

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
)

// Constants shared by the Prometheus-vs-CSV chain comparator.
const (
	// ChainFamilyLabel is the temporary label used in FleetQuery to preserve __name__ across PromQL aggregations.
	ChainFamilyLabel = "mg_family"
	// ChainJob is the expected Prometheus job label set by the Collector's service.name conversion.
	ChainJob = "mini-gateway"
	// ChainSumSuffix identifies histogram _sum series synthesized by the Collector.
	ChainSumSuffix   = "_sum"
	chainOtherTenant = promtext.OtherTenant
	// ChainExactLimit is 2^53, the largest integer magnitude representable exactly in a float64 Prometheus sample.
	ChainExactLimit = 1 << 53
)

// FleetQuery builds a PromQL aggregation query (sum or max) across instances
// that preserves each metric's __name__ in ChainFamilyLabel.
func FleetQuery(agg, instances string) string {
	return agg + ` without (instance, service_instance_id) (label_replace({__name__=~"mg_.+",instance=~"` + instances + `"}, "` + ChainFamilyLabel + `", "$1", "__name__", "(.+)"))`
}

// ChainCollectorLabels lists labels added by the OTLP Collector and Prometheus
// beyond the gateway's promtext label set.
var ChainCollectorLabels = []string{"job", "instance", "otel_scope_name", "otel_scope_version", "otel_scope_schema_url", "service_name", "service_instance_id"}

// PromSample is one decoded sample from a Prometheus instant vector response.
type PromSample struct {
	Name   string
	Labels map[string]string
	Value  float64
}

// ChainCheck records the outcome of one comparator assertion in a ChainResult.
type ChainCheck struct {
	Name     string   `json:"name"`
	Claim    string   `json:"claim"`
	Compared int      `json:"compared"`
	Observed string   `json:"observed"`
	Expected string   `json:"expected"`
	Verdict  string   `json:"verdict"`
	Problems []string `json:"problems,omitempty"`
}

// Pass reports whether c passed without problems.
func (c ChainCheck) Pass() bool { return c.Verdict == "pass" }

// ParsePromVector decodes a Prometheus /api/v1/query JSON vector response into PromSamples.
func ParsePromVector(b []byte) ([]PromSample, error) {
	var r struct {
		Status string `json:"status"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Metric map[string]string `json:"metric"`
				Value  [2]any            `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Status != "success" || r.Data.ResultType != "vector" {
		return nil, fmt.Errorf("prometheus answer status %q type %q", r.Status, r.Data.ResultType)
	}
	var out []PromSample
	for _, x := range r.Data.Result {
		s, ok := x.Value[1].(string)
		if !ok {
			return nil, fmt.Errorf("sample value %v is not a string", x.Value[1])
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, err
		}
		l := map[string]string{}
		name := ""
		for k, val := range x.Metric {
			if k == "__name__" {
				name = val
				continue
			}
			l[k] = val
		}
		if f, ok := l[ChainFamilyLabel]; ok && name == "" {
			name = f
			delete(l, ChainFamilyLabel)
		}
		out = append(out, PromSample{Name: name, Labels: l, Value: v})
	}
	return out, nil
}

func seriesKey(name string, l map[string]string) string {
	var keys []string
	for k := range l {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	b.WriteString(name)
	for _, k := range keys {
		b.WriteString("\x00" + k + "=" + l[k])
	}
	return b.String()
}

func readableKey(k string) string { return strings.ReplaceAll(k, "\x00", " ") }

func pointLabels(component string, l obs.Labels, tenant string) map[string]string {
	m := map[string]string{"component": component}
	for _, kv := range [][2]string{{"tenant", tenant}, {"outcome", l.Outcome}, {"reason", l.Reason}, {"mode", l.Mode}} {
		if kv[1] != "" {
			m[kv[0]] = kv[1]
		}
	}
	return m
}

func chainBounds(u obs.Unit) []int64 {
	if u == obs.UnitNs {
		return promtext.DefaultExportBuckets
	}
	return promtext.SizeBuckets
}

type expectedSeries struct {
	kind  obs.Kind
	value int64
}

func foldTenant(t string, labelled map[string]bool) string {
	if t == "" || labelled[t] {
		return t
	}
	return chainOtherTenant
}

// ChainExpected projects a raw CSV snapshot into the Prometheus series expected
// after folding unlabelled tenants into "other" and rebucketing histograms.
func ChainExpected(reg *obs.Registry, s obs.InstanceSnapshot, labelled map[string]bool) (map[string]expectedSeries, error) {
	out := map[string]expectedSeries{}
	add := func(key string, k obs.Kind, v int64, rule obs.MergeRule) {
		x, ok := out[key]
		switch {
		case !ok:
			out[key] = expectedSeries{kind: k, value: v}
		case rule == obs.MergeMax:
			x.value = max(x.value, v)
			out[key] = x
		default:
			x.value = promtext.SatAdd(x.value, v)
			out[key] = x
		}
	}
	for _, p := range s.Points {
		d, ok := reg.Lookup(p.Component, p.Metric)
		if !ok || d.Kind != p.Kind {
			return nil, fmt.Errorf("%s.%s is not declared as a %s", p.Component, p.Metric, p.Kind)
		}
		name := promtext.FamilyName(p.Component, p.Metric, p.Kind)
		add(seriesKey(name, pointLabels(p.Component, p.Labels, foldTenant(p.Labels.Tenant, labelled))), p.Kind, p.Value, d.Merge)
	}
	for _, h := range s.Hists {
		d, ok := reg.Lookup(h.Component, h.Metric)
		if !ok || d.Kind != obs.KindHistogram {
			return nil, fmt.Errorf("%s.%s is not declared as a histogram", h.Component, h.Metric)
		}
		fam := promtext.FamilyName(h.Component, h.Metric, obs.KindHistogram)
		l := pointLabels(h.Component, h.Labels, foldTenant(h.Labels.Tenant, labelled))
		total := int64(0)
		for _, b := range h.Buckets {
			total = promtext.SatAdd(total, b.Count)
		}
		for _, bound := range chainBounds(d.Unit) {
			cum := int64(0)
			for _, b := range h.Buckets {
				if b.Hi <= bound {
					cum = promtext.SatAdd(cum, b.Count)
				}
			}
			bl := copyLabels(l)
			bl["le"] = strconv.FormatInt(bound, 10)
			add(seriesKey(fam+"_bucket", bl), obs.KindHistogram, cum, obs.MergeSum)
		}
		inf := copyLabels(l)
		inf["le"] = "+Inf"
		add(seriesKey(fam+"_bucket", inf), obs.KindHistogram, total, obs.MergeSum)
		add(seriesKey(fam+"_count", l), obs.KindHistogram, total, obs.MergeSum)
	}
	return out, nil
}

func copyLabels(l map[string]string) map[string]string {
	m := make(map[string]string, len(l)+1)
	for k, v := range l {
		m[k] = v
	}
	return m
}

func normLe(v string) (string, error) {
	if v == "+Inf" {
		return v, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f != math.Trunc(f) || math.Abs(f) > 1<<53 {
		return "", fmt.Errorf("le %q is not an integer bound", v)
	}
	return strconv.FormatInt(int64(f), 10), nil
}

// LabelledTenants returns the set of non-"other" tenant labels present on mg_
// series in samples.
func LabelledTenants(samples []PromSample) map[string]bool {
	out := map[string]bool{}
	for _, s := range samples {
		if t := s.Labels["tenant"]; t != "" && t != chainOtherTenant && strings.HasPrefix(s.Name, promtext.Prefix) {
			out[t] = true
		}
	}
	return out
}

type promSum struct {
	name   string
	labels map[string]string
	value  float64
}

type promSide struct {
	values   map[string]float64
	sums     []promSum
	problems []string
	labelled map[string]bool
}

func declaredHistogram(reg *obs.Registry, name string) (obs.MetricDesc, string, bool) {
	for _, d := range reg.All() {
		if d.Kind != obs.KindHistogram {
			continue
		}
		f := promtext.FamilyName(d.Component, d.Name, d.Kind)
		for _, suffix := range []string{"_bucket", "_count", ChainSumSuffix} {
			if name == f+suffix {
				return d, suffix, true
			}
		}
	}
	return obs.MetricDesc{}, "", false
}

func histogramLabelsAllowed(d obs.MetricDesc, suffix string, l map[string]string) bool {
	allowed := map[string]bool{"component": true}
	for _, n := range d.Labels.Names() {
		allowed[n] = true
	}
	if suffix == "_bucket" {
		if _, ok := l["le"]; !ok {
			return false
		}
		allowed["le"] = true
	}
	if l["component"] != d.Component {
		return false
	}
	for k := range l {
		if !allowed[k] {
			return false
		}
	}
	return true
}

func splitKey(k string) (string, map[string]string) {
	parts := strings.Split(k, "\x00")
	l := map[string]string{}
	for _, kv := range parts[1:] {
		key, v, _ := strings.Cut(kv, "=")
		l[key] = v
	}
	return parts[0], l
}

func stripCollector(reg *obs.Registry, samples []PromSample, instance string, fleet bool) promSide {
	p := promSide{values: map[string]float64{}, labelled: map[string]bool{}}
	for _, s := range samples {
		if !strings.HasPrefix(s.Name, promtext.Prefix) {
			continue
		}
		if !fleet && (s.Labels["instance"] != instance || s.Labels["service_instance_id"] != instance) {
			p.problems = append(p.problems, fmt.Sprintf("%s: instance %q service_instance_id %q, want %q", s.Name, s.Labels["instance"], s.Labels["service_instance_id"], instance))
			continue
		}
		if j, ok := s.Labels["job"]; ok && j != ChainJob {
			p.problems = append(p.problems, fmt.Sprintf("%s: job %q", s.Name, j))
		}
		l := map[string]string{}
		for k, v := range s.Labels {
			if !slices.Contains(ChainCollectorLabels, k) {
				l[k] = v
			}
		}
		if le, ok := l["le"]; ok {
			n, err := normLe(le)
			if err != nil {
				p.problems = append(p.problems, s.Name+": "+err.Error())
				continue
			}
			l["le"] = n
		}
		if _, suffix, ok := declaredHistogram(reg, s.Name); ok && suffix == ChainSumSuffix {
			p.sums = append(p.sums, promSum{name: s.Name, labels: l, value: s.Value})
			continue
		}
		if t := l["tenant"]; t != "" && t != chainOtherTenant {
			p.labelled[t] = true
		}
		k := seriesKey(s.Name, l)
		if _, dup := p.values[k]; dup {
			p.problems = append(p.problems, "duplicate series "+readableKey(k))
		}
		p.values[k] = s.Value
	}
	return p
}

// ChainInput supplies the Prometheus samples and CSV ground truth for one
// instance or fleet comparison in CompareChain.
type ChainInput struct {
	Registry  *obs.Registry
	Instance  string
	TenantMax int
	Prom      []PromSample
	CSV       obs.InstanceSnapshot
	Fleet     bool
	Labelled  map[string]bool
}

// CompareChain compares Prometheus samples against the CSV flush for counters,
// gauges, histograms, tenant folding, and series membership. Values beyond 2^53
// fail closed because float64 Prometheus samples lose integer precision there.
func CompareChain(in ChainInput) []ChainCheck {
	scope := in.Instance
	p := stripCollector(in.Registry, in.Prom, in.Instance, in.Fleet)
	labelled := p.labelled
	if in.Labelled != nil {
		labelled = in.Labelled
	}
	var checks []ChainCheck
	csvTenants := in.CSV.Tenants()
	labelable := 0
	for _, t := range csvTenants {
		if promtext.Labelable(t) {
			labelable++
		}
	}
	var tp []string
	for t := range labelled {
		if !slices.Contains(csvTenants, t) {
			tp = append(tp, "labelled tenant "+strconv.Quote(t)+" has no rows in the CSV flush")
		}
	}
	slices.Sort(tp)
	want := min(in.TenantMax, labelable)
	if in.Fleet {
		want = len(in.Labelled)
		for t := range p.labelled {
			if !in.Labelled[t] {
				tp = append(tp, "tenant "+strconv.Quote(t)+" is labelled in the fleet answer but on no instance")
			}
		}
		for t := range in.Labelled {
			if !p.labelled[t] {
				tp = append(tp, "tenant "+strconv.Quote(t)+" is labelled on an instance but not in the fleet answer")
			}
		}
	}
	if len(labelled) != want {
		tp = append(tp, fmt.Sprintf("%d labelled tenants, want %d (tenant max %d, %d labelable tenants in the CSV flush)", len(labelled), want, in.TenantMax, labelable))
	}
	checks = append(checks, verdict(ChainCheck{Name: scope + "/labelled-tenants", Claim: "F1", Compared: len(labelled),
		Observed: strconv.Itoa(len(labelled)), Expected: strconv.Itoa(want), Problems: tp}))
	exp, err := ChainExpected(in.Registry, in.CSV, labelled)
	if err != nil {
		return append(checks, verdict(ChainCheck{Name: scope + "/csv", Claim: "F1", Problems: []string{err.Error()}}))
	}
	type cat struct {
		name, claim string
		match       func(key string, k obs.Kind) bool
	}
	isOther := func(key string) bool {
		return strings.Contains(key, "\x00tenant="+chainOtherTenant+"\x00") || strings.HasSuffix(key, "\x00tenant="+chainOtherTenant)
	}
	isTenant := func(key string) bool { return strings.Contains(key, "\x00tenant=") }
	cats := []cat{
		{"counters-untenanted", "F1", func(k string, kind obs.Kind) bool { return kind == obs.KindCounter && !isTenant(k) }},
		{"counters-tenants", "F1", func(k string, kind obs.Kind) bool { return kind == obs.KindCounter && isTenant(k) && !isOther(k) }},
		{"counters-other", "F1", func(k string, kind obs.Kind) bool { return kind == obs.KindCounter && isOther(k) }},
		{"gauges", "F1", func(k string, kind obs.Kind) bool { return kind == obs.KindGauge }},
		{"histograms", "F2", func(k string, kind obs.Kind) bool { return kind == obs.KindHistogram }},
	}
	if in.Fleet {
		for i := range cats {
			cats[i].claim = "F3"
		}
	}
	seen := map[string]bool{}
	for _, c := range cats {
		ch := ChainCheck{Name: scope + "/" + c.name, Claim: c.claim}
		mism := 0
		var keys []string
		for k, e := range exp {
			if c.match(k, e.kind) {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		for _, k := range keys {
			seen[k] = true
			ch.Compared++
			v, ok := p.values[k]
			e := exp[k].value
			switch {
			case !ok:
				mism++
				ch.Problems = append(ch.Problems, "in the CSV flush, not in Prometheus: "+readableKey(k))
			case e > ChainExactLimit || e < -ChainExactLimit || math.Abs(v) > ChainExactLimit:
				mism++
				ch.Problems = append(ch.Problems, fmt.Sprintf("%s: Prometheus %v, CSV %d: beyond 2^53 a Prometheus sample cannot hold the integer, so the run is refused", readableKey(k), v, e))
			case v != float64(e):
				mism++
				ch.Problems = append(ch.Problems, fmt.Sprintf("%s: Prometheus %v, CSV %d", readableKey(k), v, e))
			}
		}
		ch.Observed = fmt.Sprintf("%d series equal", ch.Compared-mism)
		ch.Expected = fmt.Sprintf("%d series", ch.Compared)
		checks = append(checks, verdict(ch))
	}
	join := ChainCheck{Name: scope + "/join", Claim: "C3", Problems: p.problems}
	var extra []string
	empty := 0
	for k, v := range p.values {
		join.Compared++
		if seen[k] {
			continue
		}
		if v == 0 && emptyHistogramSeries(in.Registry, k) {
			empty++
			continue
		}
		extra = append(extra, "in Prometheus, not in the CSV flush: "+readableKey(k))
	}
	slices.Sort(extra)
	join.Problems = append(join.Problems, extra...)
	// The adapter omits histogram sums; the Collector synthesizes a zero _sum
	// series per histogram, so accept _sum only when value == 0 beside its _count.
	for _, s := range p.sums {
		count := seriesKey(strings.TrimSuffix(s.name, ChainSumSuffix)+"_count", s.labels)
		if _, ok := p.values[count]; !ok {
			join.Problems = append(join.Problems, "a _sum series without its histogram's _count: "+readableKey(seriesKey(s.name, s.labels)))
		}
		if s.value != 0 {
			join.Problems = append(join.Problems, fmt.Sprintf("%s: _sum %v, want 0 (the adapter sends no sum)", readableKey(seriesKey(s.name, s.labels)), s.value))
		}
	}
	if len(exp) == 0 || len(p.values) == 0 {
		join.Problems = append(join.Problems, fmt.Sprintf("nothing to compare: %d CSV series, %d Prometheus series", len(exp), len(p.values)))
	}
	join.Observed = fmt.Sprintf("%d Prometheus series, %d _sum series and %d zero series of histograms with no samples (listed differences)", len(p.values), len(p.sums), empty)
	join.Expected = fmt.Sprintf("%d series from the CSV flush", len(exp))
	return append(checks, verdict(join))
}

func emptyHistogramSeries(reg *obs.Registry, k string) bool {
	name, l := splitKey(k)
	d, suffix, ok := declaredHistogram(reg, name)
	return ok && suffix != ChainSumSuffix && histogramLabelsAllowed(d, suffix, l)
}

func verdict(c ChainCheck) ChainCheck {
	c.Verdict = "pass"
	if len(c.Problems) > 0 {
		c.Verdict = "fail"
		if len(c.Problems) > 20 {
			n := len(c.Problems)
			c.Problems = append(c.Problems[:20:20], fmt.Sprintf("... and %d more", n-20))
		}
	}
	return c
}

// FleetProm combines sum-aggregated and max-aggregated PromQL results by
// selecting each metric family according to its registry MergeRule.
func FleetProm(reg *obs.Registry, sum, maxs []PromSample) ([]PromSample, error) {
	var out []PromSample
	for _, s := range sum {
		rule, err := familyRule(reg, s.Name)
		if err != nil {
			return nil, err
		}
		if rule == obs.MergeSum {
			out = append(out, s)
		}
	}
	for _, s := range maxs {
		rule, err := familyRule(reg, s.Name)
		if err != nil {
			return nil, err
		}
		if rule == obs.MergeMax {
			out = append(out, s)
		}
	}
	return out, nil
}

func familyRule(reg *obs.Registry, name string) (obs.MergeRule, error) {
	for _, d := range reg.All() {
		f := promtext.FamilyName(d.Component, d.Name, d.Kind)
		if f == name || d.Kind == obs.KindHistogram && (name == f+"_bucket" || name == f+"_count" || name == f+"_sum") {
			return d.Merge, nil
		}
	}
	if !strings.HasPrefix(name, promtext.Prefix) {
		return obs.MergeSum, nil
	}
	return 0, fmt.Errorf("family %s is not declared", name)
}

// SnapshotFromRows reconstructs an obs.InstanceSnapshot for instance from
// DuckDB-exported metric and histogram CSV rows.
func SnapshotFromRows(instance string, metrics []ChainMetricRow, hists []ChainHistRow) obs.InstanceSnapshot {
	s := obs.InstanceSnapshot{Instance: instance}
	for _, m := range metrics {
		if m.Instance != instance {
			continue
		}
		k := obs.KindGauge
		if m.Kind == "counter" {
			k = obs.KindCounter
		}
		s.Points = append(s.Points, obs.Point{Component: m.Component, Metric: m.Metric, Kind: k,
			Labels: obs.Labels{Tenant: m.Tenant, Outcome: m.Outcome, Reason: m.Reason, Mode: m.Mode}, Value: m.Value})
	}
	idx := map[string]int{}
	for _, h := range hists {
		if h.Instance != instance {
			continue
		}
		l := obs.Labels{Tenant: h.Tenant, Outcome: h.Outcome, Reason: h.Reason, Mode: h.Mode}
		key := h.Component + "\x00" + h.Metric + "\x00" + seriesKey("", pointLabels(h.Component, l, l.Tenant))
		i, ok := idx[key]
		if !ok {
			i = len(s.Hists)
			idx[key] = i
			s.Hists = append(s.Hists, obs.HistPoint{Component: h.Component, Metric: h.Metric, Labels: l, Unit: obs.Unit(h.Unit)})
		}
		// CSV stores half-open [bucket_lo, bucket_hi) bounds; obs.Bucket.Hi is inclusive.
		s.Hists[i].Buckets = append(s.Hists[i].Buckets, obs.Bucket{Lo: h.BucketLo, Hi: h.BucketHi - 1, Count: h.Count})
	}
	s.Sort()
	return s
}

// ChainMetricRow mirrors one row returned by the obs-chain DuckDB metrics query.
type ChainMetricRow struct {
	Instance  string `json:"instance"`
	Component string `json:"component"`
	Metric    string `json:"metric"`
	Kind      string `json:"kind"`
	Tenant    string `json:"tenant"`
	Outcome   string `json:"outcome"`
	Reason    string `json:"reason"`
	Mode      string `json:"mode"`
	Value     int64  `json:"value"`
}

// ChainHistRow mirrors one row returned by the obs-chain DuckDB histograms query.
type ChainHistRow struct {
	Instance  string `json:"instance"`
	Component string `json:"component"`
	Metric    string `json:"metric"`
	Tenant    string `json:"tenant"`
	Outcome   string `json:"outcome"`
	Reason    string `json:"reason"`
	Mode      string `json:"mode"`
	Unit      string `json:"unit"`
	BucketLo  int64  `json:"bucket_lo"`
	BucketHi  int64  `json:"bucket_hi"`
	Count     int64  `json:"count"`
}
