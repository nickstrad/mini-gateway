package otlp

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
)

const (
	temporalityCumulative = "2"
	hexDigits             = "0123456789abcdef"
)

// MetricName returns the OTLP metric name for a promtext series. Names match
// promtext's family names directly; unit is sent empty so the Collector does
// not append suffixes.
func MetricName(s promtext.Series) string { return s.Family }

// Encode serializes j as an OTLP/HTTP ExportMetricsServiceRequest JSON body.
// Resource and scope versions are omitted so they do not become extra labels
// on every exported Prometheus series.
func (j Job) Encode() []byte {
	series := j.Fold.Series(j.Snap)
	b := make([]byte, 0, 256+len(series)*256)
	b = append(b, `{"resourceMetrics":[{"resource":{"attributes":[`...)
	b = appendAttr(b, "service.name", ServiceName)
	b = append(b, ',')
	b = appendAttr(b, "service.instance.id", j.Instance)
	b = append(b, `]},"scopeMetrics":[{"scope":{"name":`...)
	b = appendString(b, ScopeName)
	b = append(b, `},"metrics":[`...)
	start := strconv.FormatInt(j.Start, 10)
	at := strconv.FormatInt(j.Time, 10)
	// promtext.Folder.Series emits entries grouped by Family in stable order.
	for i := 0; i < len(series); {
		k := i + 1
		for k < len(series) && series[k].Family == series[i].Family {
			k++
		}
		if i > 0 {
			b = append(b, ',')
		}
		b = appendMetric(b, series[i:k], start, at)
		i = k
	}
	b = append(b, `]}]}]}`...)
	return b
}

func appendMetric(b []byte, group []promtext.Series, start, at string) []byte {
	head := group[0]
	b = append(b, `{"name":`...)
	b = appendString(b, MetricName(head))
	b = append(b, `,"description":`...)
	b = appendString(b, head.Help)
	b = append(b, `,"unit":""`...)
	switch head.Kind {
	case obs.KindCounter:
		b = append(b, `,"sum":{"dataPoints":[`...)
	case obs.KindGauge:
		b = append(b, `,"gauge":{"dataPoints":[`...)
	default:
		b = append(b, `,"histogram":{"dataPoints":[`...)
	}
	for i, s := range group {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendPoint(b, s, start, at)
	}
	b = append(b, ']')
	switch head.Kind {
	case obs.KindCounter:
		b = append(b, `,"aggregationTemporality":`+temporalityCumulative+`,"isMonotonic":true}}`...)
	case obs.KindGauge:
		b = append(b, `}}`...)
	default:
		b = append(b, `,"aggregationTemporality":`+temporalityCumulative+`}}`...)
	}
	return b
}

func appendPoint(b []byte, s promtext.Series, start, at string) []byte {
	b = append(b, `{"attributes":[`...)
	b = appendAttr(b, "component", s.Component)
	for _, kv := range [...][2]string{{"tenant", s.Labels.Tenant}, {"outcome", s.Labels.Outcome}, {"reason", s.Labels.Reason}, {"mode", s.Labels.Mode}} {
		if kv[1] != "" {
			b = append(b, ',')
			b = appendAttr(b, kv[0], kv[1])
		}
	}
	b = append(b, ']')
	if s.Kind != obs.KindGauge {
		b = append(b, `,"startTimeUnixNano":"`...)
		b = append(b, start...)
		b = append(b, '"')
	}
	b = append(b, `,"timeUnixNano":"`...)
	b = append(b, at...)
	b = append(b, '"')
	if s.Kind != obs.KindHistogram {
		b = append(b, `,"asInt":"`...)
		b = strconv.AppendInt(b, s.Value, 10)
		return append(b, `"}`...)
	}
	// Snapshots carry bucket counts and total count without a sum; OTLP allows
	// omitting sum, and the Collector exposes a zero _sum series for each histogram.
	b = append(b, `,"count":"`...)
	b = strconv.AppendInt(b, s.Count, 10)
	b = append(b, `","bucketCounts":[`...)
	for i, n := range BucketCounts(s.Cum, s.Count) {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '"')
		b = strconv.AppendInt(b, n, 10)
		b = append(b, '"')
	}
	b = append(b, `],"explicitBounds":[`...)
	for i, bound := range s.Bounds {
		if i > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendInt(b, bound, 10)
	}
	return append(b, `]}`...)
}

// BucketCounts converts cumulative bucket counts and a total count into the
// len(cum)+1 per-bucket counts required by OTLP HistogramDataPoint.
func BucketCounts(cum []int64, total int64) []int64 {
	out := make([]int64, len(cum)+1)
	prev := int64(0)
	for i, c := range cum {
		out[i] = c - prev
		prev = c
	}
	out[len(cum)] = total - prev
	if plant.bucketShift && len(out) > 1 {
		out = append(out[1:], out[0])
	}
	return out
}

func appendAttr(b []byte, key, value string) []byte {
	b = append(b, `{"key":`...)
	b = appendString(b, key)
	b = append(b, `,"value":{"stringValue":`...)
	b = appendString(b, value)
	return append(b, `}}`...)
}

func appendString(b []byte, s string) []byte {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	b = append(b, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b = append(b, '\\', c)
		case c == '\n':
			b = append(b, '\\', 'n')
		case c == '\r':
			b = append(b, '\\', 'r')
		case c == '\t':
			b = append(b, '\\', 't')
		case c < 0x20 || c == 0x7f:
			b = append(b, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
		default:
			b = append(b, c)
		}
	}
	return append(b, '"')
}
