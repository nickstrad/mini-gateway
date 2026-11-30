package otlphttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
)

// ErrPayload is returned by Decode when an OTLP JSON body fails structural or
// registry validation.
var ErrPayload = errors.New("otlphttp: bad OTLP JSON payload")

type wireRequest struct {
	ResourceMetrics []struct {
		Resource struct {
			Attributes []wireAttr `json:"attributes"`
		} `json:"resource"`
		ScopeMetrics []struct {
			Scope struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"scope"`
			Metrics []wireMetric `json:"metrics"`
		} `json:"scopeMetrics"`
	} `json:"resourceMetrics"`
}

type wireAttr struct {
	Key   string `json:"key"`
	Value struct {
		StringValue *string `json:"stringValue"`
	} `json:"value"`
}

type wireNumber struct {
	Attributes        []wireAttr `json:"attributes"`
	StartTimeUnixNano string     `json:"startTimeUnixNano"`
	TimeUnixNano      string     `json:"timeUnixNano"`
	AsInt             *string    `json:"asInt"`
}

type wireHist struct {
	Attributes        []wireAttr        `json:"attributes"`
	StartTimeUnixNano string            `json:"startTimeUnixNano"`
	TimeUnixNano      string            `json:"timeUnixNano"`
	Count             string            `json:"count"`
	Sum               *float64          `json:"sum"`
	BucketCounts      []string          `json:"bucketCounts"`
	ExplicitBounds    []json.RawMessage `json:"explicitBounds"`
}

type wireMetric struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Unit        string `json:"unit"`
	Sum         *struct {
		DataPoints             []wireNumber `json:"dataPoints"`
		AggregationTemporality int          `json:"aggregationTemporality"`
		IsMonotonic            bool         `json:"isMonotonic"`
	} `json:"sum"`
	Gauge *struct {
		DataPoints []wireNumber `json:"dataPoints"`
	} `json:"gauge"`
	Histogram *struct {
		DataPoints             []wireHist `json:"dataPoints"`
		AggregationTemporality int        `json:"aggregationTemporality"`
	} `json:"histogram"`
}

// HistSeries holds one decoded histogram series with its cumulative counts and
// explicit upper bounds for comparison against promtext output.
type HistSeries struct {
	Family string
	Labels obs.Labels
	Bounds []int64
	Cum    []int64
	Count  int64
}

// Decoded is the validated result of decoding an OTLP JSON metrics payload
// back into an obs.InstanceSnapshot and metadata.
type Decoded struct {
	Snapshot   obs.InstanceSnapshot
	Hists      []HistSeries
	Service    string
	Start      []int64
	Times      []int64
	Families   []string
	Monotonic  bool
	Cumulative bool
}

// Decode parses and validates an OTLP ExportMetricsServiceRequest JSON payload
// against the declared metrics in reg, rejecting unknown fields or unexpected attributes.
func Decode(reg *obs.Registry, payload []byte) (Decoded, error) {
	var req wireRequest
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return Decoded{}, fmt.Errorf("%w: %v", ErrPayload, err)
	}
	if len(req.ResourceMetrics) != 1 || len(req.ResourceMetrics[0].ScopeMetrics) != 1 {
		return Decoded{}, fmt.Errorf("%w: want one resource and one scope", ErrPayload)
	}
	out := Decoded{Monotonic: true, Cumulative: true}
	rm := req.ResourceMetrics[0]
	for _, a := range rm.Resource.Attributes {
		v := ""
		if a.Value.StringValue != nil {
			v = *a.Value.StringValue
		}
		switch a.Key {
		case "service.name":
			out.Service = v
		case "service.instance.id":
			out.Snapshot.Instance = v
		default:
			return Decoded{}, fmt.Errorf("%w: unexpected resource attribute %q", ErrPayload, a.Key)
		}
	}
	for _, m := range rm.ScopeMetrics[0].Metrics {
		if err := out.metric(reg, m); err != nil {
			return Decoded{}, err
		}
	}
	out.Snapshot.Sort()
	return out, nil
}

func (d *Decoded) metric(reg *obs.Registry, m wireMetric) error {
	desc, ok := familyDesc(reg, m.Name)
	if !ok {
		return fmt.Errorf("%w: metric %q is not declared", ErrPayload, m.Name)
	}
	d.Families = append(d.Families, m.Name)
	kinds := 0
	if m.Sum != nil {
		kinds++
		d.Monotonic = d.Monotonic && m.Sum.IsMonotonic
		d.Cumulative = d.Cumulative && m.Sum.AggregationTemporality == 2
		if desc.Kind != obs.KindCounter {
			return fmt.Errorf("%w: %s is a sum but declared %s", ErrPayload, m.Name, desc.Kind)
		}
		if err := d.numbers(desc, m.Sum.DataPoints, true); err != nil {
			return err
		}
	}
	if m.Gauge != nil {
		kinds++
		if desc.Kind != obs.KindGauge {
			return fmt.Errorf("%w: %s is a gauge but declared %s", ErrPayload, m.Name, desc.Kind)
		}
		if err := d.numbers(desc, m.Gauge.DataPoints, false); err != nil {
			return err
		}
	}
	if m.Histogram != nil {
		kinds++
		d.Cumulative = d.Cumulative && m.Histogram.AggregationTemporality == 2
		if desc.Kind != obs.KindHistogram {
			return fmt.Errorf("%w: %s is a histogram but declared %s", ErrPayload, m.Name, desc.Kind)
		}
		for _, p := range m.Histogram.DataPoints {
			if err := d.histogram(desc, p); err != nil {
				return err
			}
		}
	}
	if kinds != 1 {
		return fmt.Errorf("%w: %s carries %d data kinds", ErrPayload, m.Name, kinds)
	}
	return nil
}

func familyDesc(reg *obs.Registry, name string) (obs.MetricDesc, bool) {
	for _, d := range reg.All() {
		if promtext.FamilyName(d.Component, d.Name, d.Kind) == name {
			return d, true
		}
	}
	return obs.MetricDesc{}, false
}

func labelsFrom(desc obs.MetricDesc, attrs []wireAttr) (obs.Labels, error) {
	var l obs.Labels
	component := ""
	for _, a := range attrs {
		if a.Value.StringValue == nil {
			return l, fmt.Errorf("%w: attribute %q is not a string", ErrPayload, a.Key)
		}
		v := *a.Value.StringValue
		switch a.Key {
		case "component":
			component = v
		case "tenant":
			l.Tenant = v
		case "outcome":
			l.Outcome = v
		case "reason":
			l.Reason = v
		case "mode":
			l.Mode = v
		default:
			return l, fmt.Errorf("%w: unexpected attribute %q", ErrPayload, a.Key)
		}
	}
	if component != desc.Component {
		return l, fmt.Errorf("%w: component attribute %q on %s.%s", ErrPayload, component, desc.Component, desc.Name)
	}
	return l, nil
}

func (d *Decoded) stamps(start, at string, needStart bool) error {
	t, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: timeUnixNano %q", ErrPayload, at)
	}
	d.Times = append(d.Times, t)
	if needStart {
		s, err := strconv.ParseInt(start, 10, 64)
		if err != nil {
			return fmt.Errorf("%w: startTimeUnixNano %q", ErrPayload, start)
		}
		d.Start = append(d.Start, s)
	}
	return nil
}

func (d *Decoded) numbers(desc obs.MetricDesc, pts []wireNumber, cumulative bool) error {
	for _, p := range pts {
		l, err := labelsFrom(desc, p.Attributes)
		if err != nil {
			return err
		}
		if err := d.stamps(p.StartTimeUnixNano, p.TimeUnixNano, cumulative); err != nil {
			return err
		}
		if p.AsInt == nil {
			return fmt.Errorf("%w: %s has no asInt", ErrPayload, desc.Name)
		}
		v, err := strconv.ParseInt(*p.AsInt, 10, 64)
		if err != nil {
			return fmt.Errorf("%w: asInt %q", ErrPayload, *p.AsInt)
		}
		d.Snapshot.Points = append(d.Snapshot.Points, obs.Point{Component: desc.Component, Metric: desc.Name, Kind: desc.Kind, Labels: l, Value: v})
	}
	return nil
}

func (d *Decoded) histogram(desc obs.MetricDesc, p wireHist) error {
	l, err := labelsFrom(desc, p.Attributes)
	if err != nil {
		return err
	}
	if err := d.stamps(p.StartTimeUnixNano, p.TimeUnixNano, true); err != nil {
		return err
	}
	if p.Sum != nil {
		return fmt.Errorf("%w: %s carries a sum the snapshot does not hold", ErrPayload, desc.Name)
	}
	if len(p.BucketCounts) != len(p.ExplicitBounds)+1 {
		return fmt.Errorf("%w: %s has %d bucket counts for %d bounds", ErrPayload, desc.Name, len(p.BucketCounts), len(p.ExplicitBounds))
	}
	total, err := strconv.ParseInt(p.Count, 10, 64)
	if err != nil {
		return fmt.Errorf("%w: count %q", ErrPayload, p.Count)
	}
	h := obs.HistPoint{Component: desc.Component, Metric: desc.Name, Labels: l, Unit: desc.Unit}
	hs := HistSeries{Family: promtext.FamilyName(desc.Component, desc.Name, desc.Kind), Labels: l, Count: total}
	lo, sum := int64(1), int64(0)
	for i, raw := range p.BucketCounts {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return fmt.Errorf("%w: bucket count %q", ErrPayload, raw)
		}
		hi := obs.MaxValue
		if i < len(p.ExplicitBounds) {
			hi, err = strconv.ParseInt(string(p.ExplicitBounds[i]), 10, 64)
			if err != nil {
				return fmt.Errorf("%w: bound %s is not an integer", ErrPayload, p.ExplicitBounds[i])
			}
			hs.Bounds = append(hs.Bounds, hi)
		}
		if n > 0 {
			h.Buckets = append(h.Buckets, obs.Bucket{Lo: lo, Hi: hi, Count: n})
		}
		sum += n
		if i < len(p.ExplicitBounds) {
			hs.Cum = append(hs.Cum, sum)
		}
		lo = hi + 1
	}
	if sum != total {
		return fmt.Errorf("%w: %s bucket counts sum to %d, count %d", ErrPayload, desc.Name, sum, total)
	}
	d.Snapshot.Hists = append(d.Snapshot.Hists, h)
	d.Hists = append(d.Hists, hs)
	return nil
}
