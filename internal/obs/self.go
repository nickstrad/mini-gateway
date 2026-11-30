package obs

// Metric names exported under ComponentObs for the collector and its adapters.
const (
	MetricPublishes          = "publishes"
	MetricExportErrors       = "export_errors"
	MetricEmitErrors         = "emit_errors"
	MetricAdapterFailing     = "adapter_failing"
	MetricEmitFailing        = "emit_failing"
	MetricSources            = "sources"
	MetricAdapters           = "adapters"
	MetricCSVFlushes         = "csv_flushes"
	MetricCSVFlushErrors     = "csv_flush_errors"
	MetricCSVRowsDropped     = "csv_rows_dropped"
	MetricCSVBytesWritten    = "csv_bytes_written"
	MetricCSVQueueDepth      = "csv_queue_depth"
	MetricPromTenantsTracked = "prom_tenants_tracked"

	// OTLP push adapter self-metrics under ComponentObs.
	MetricOTLPOffered        = "otlp_snapshots_offered"
	MetricOTLPPushes         = "otlp_pushes"
	MetricOTLPRetries        = "otlp_retries"
	MetricOTLPDelivered      = "otlp_snapshots_delivered"
	MetricOTLPRejected       = "otlp_snapshots_rejected"
	MetricOTLPDropped        = "otlp_snapshots_dropped"
	MetricOTLPFailures       = "otlp_push_failures"
	MetricOTLPPointsRejected = "otlp_points_rejected"
	MetricOTLPGarbage        = "otlp_responses_garbage"
	MetricOTLPQueueDepth     = "otlp_queue_depth"
	MetricOTLPInFlight       = "otlp_in_flight"
	MetricOTLPQueueBytes     = "otlp_queue_bytes"
	MetricOTLPLastLatency    = "otlp_push_latency_last"
	MetricOTLPInterval       = "otlp_interval"
	MetricOTLPTenantsTracked = "otlp_tenants_tracked"
)

// Drop reason indices into PushStats.Dropped and PushDropReasons.
const (
	DropQueueFull = iota
	DropSuperseded
	DropTooLarge
	DropClosed
	NumDropReasons
)

// Failure reason indices into PushStats.Failures and PushFailReasons.
const (
	FailTransport = iota
	FailDeadline
	FailThrottled
	FailUnavailable
	FailClientError
	FailServerError
	FailOtherStatus
	NumFailReasons
)

// Label values for MetricOTLPDropped and MetricOTLPFailures, indexed by the
// Drop* and Fail* constants above. Every reason row is emitted on every publish.
var (
	PushDropReasons = [NumDropReasons]string{"queue_full", "superseded", "too_large", "closed"}
	PushFailReasons = [NumFailReasons]string{"transport", "deadline", "throttled", "unavailable", "client_error", "server_error", "other_status"}
)

// PushStats holds the OTLP push adapter's counters and gauges reported to the
// collector's self-source.
type PushStats struct {
	Offered        int64
	Pushes         int64
	Retries        int64
	Delivered      int64
	Rejected       int64
	PointsRejected int64
	Garbage        int64
	Dropped        [NumDropReasons]int64
	Failures       [NumFailReasons]int64
	QueueDepth     int64
	InFlight       int64
	QueueBytes     int64
	LastLatencyNs  int64
	IntervalNs     int64
	TenantsTracked int64
}

// PushReporter is implemented by push adapters to expose PushStats to the
// collector without implementing TenantReporter (which tracks promtext slots).
type PushReporter interface {
	PushStats() PushStats
}

func (p *PushStats) add(x PushStats) {
	p.Offered += x.Offered
	p.Pushes += x.Pushes
	p.Retries += x.Retries
	p.Delivered += x.Delivered
	p.Rejected += x.Rejected
	p.PointsRejected += x.PointsRejected
	p.Garbage += x.Garbage
	for i := range p.Dropped {
		p.Dropped[i] += x.Dropped[i]
	}
	for i := range p.Failures {
		p.Failures[i] += x.Failures[i]
	}
	p.QueueDepth += x.QueueDepth
	p.InFlight += x.InFlight
	p.QueueBytes += x.QueueBytes
	p.LastLatencyNs = max(p.LastLatencyNs, x.LastLatencyNs)
	p.IntervalNs = max(p.IntervalNs, x.IntervalNs)
	p.TenantsTracked += x.TenantsTracked
}

func otlpMetrics() []MetricDesc {
	return []MetricDesc{
		CounterDesc(MetricOTLPOffered, 0, "Snapshots the OTLP adapter took for a push: every snapshot published when a push was due."),
		CounterDesc(MetricOTLPPushes, 0, "OTLP push requests started, first attempts and retries together."),
		CounterDesc(MetricOTLPRetries, 0, "OTLP push requests that repeated a snapshot after a failed attempt."),
		CounterDesc(MetricOTLPDelivered, 0, "Snapshots the OTLP receiver accepted with status 200."),
		CounterDesc(MetricOTLPRejected, 0, "Snapshots given up after a status that is never retried."),
		CounterDesc(MetricOTLPDropped, LabelReason, "Snapshots the OTLP adapter dropped unsent, by reason: queue_full, superseded, too_large, closed."),
		CounterDesc(MetricOTLPFailures, LabelReason, "OTLP push attempts that failed, by reason: transport, deadline, throttled, unavailable, client_error, server_error, other_status."),
		CounterDesc(MetricOTLPPointsRejected, 0, "Data points the OTLP receiver reported as rejected in a partial success."),
		CounterDesc(MetricOTLPGarbage, 0, "OTLP answers with status 200 whose body was not a JSON object or passed the read cap."),
		GaugeDesc(MetricOTLPQueueDepth, 0, "Snapshots waiting in the OTLP push queue, the one in flight not counted."),
		GaugeDesc(MetricOTLPInFlight, 0, "OTLP push requests in flight: 0 or 1."),
		GaugeDesc(MetricOTLPQueueBytes, 0, "Encoded bytes held by the OTLP push queue, the push in flight included.").WithUnit(UnitBytes),
		HighWaterDesc(MetricOTLPLastLatency, 0, "Duration of the latest finished OTLP push attempt.").WithUnit(UnitNs),
		HighWaterDesc(MetricOTLPInterval, 0, "The configured OTLP push interval; 0 when no OTLP adapter is attached.").WithUnit(UnitNs),
		GaugeDesc(MetricOTLPTenantsTracked, 0, "Tenants that hold a tenant label value in the OTLP adapter."),
	}
}

func emitPush(e *Emitter, p PushStats) {
	e.Counter(MetricOTLPOffered, Labels{}, p.Offered)
	e.Counter(MetricOTLPPushes, Labels{}, p.Pushes)
	e.Counter(MetricOTLPRetries, Labels{}, p.Retries)
	e.Counter(MetricOTLPDelivered, Labels{}, p.Delivered)
	e.Counter(MetricOTLPRejected, Labels{}, p.Rejected)
	for i, r := range PushDropReasons {
		e.Counter(MetricOTLPDropped, Labels{Reason: r}, p.Dropped[i])
	}
	for i, r := range PushFailReasons {
		e.Counter(MetricOTLPFailures, Labels{Reason: r}, p.Failures[i])
	}
	e.Counter(MetricOTLPPointsRejected, Labels{}, p.PointsRejected)
	e.Counter(MetricOTLPGarbage, Labels{}, p.Garbage)
	e.Gauge(MetricOTLPQueueDepth, Labels{}, p.QueueDepth)
	e.Gauge(MetricOTLPInFlight, Labels{}, p.InFlight)
	e.Gauge(MetricOTLPQueueBytes, Labels{}, p.QueueBytes)
	e.Gauge(MetricOTLPLastLatency, Labels{}, p.LastLatencyNs)
	e.Gauge(MetricOTLPInterval, Labels{}, p.IntervalNs)
	e.Gauge(MetricOTLPTenantsTracked, Labels{}, p.TenantsTracked)
}

// SelfMetrics returns the declarations of the collector's own metrics under
// ComponentObs.
func SelfMetrics() []MetricDesc {
	out := []MetricDesc{
		CounterDesc(MetricPublishes, 0, "Snapshots published by the collector, this one included.").AsHeadline(),
		CounterDesc(MetricExportErrors, LabelReason, "Exports an adapter failed; reason is the adapter name, one row per attached adapter. Never propagated to the collector.").WithOpenLabels(),
		CounterDesc(MetricEmitErrors, 0, "Publishes whose sources emitted an undeclared, mistyped, duplicate or missing metric.").AsHeadline(),
		GaugeDesc(MetricAdapterFailing, LabelReason, "1 while the adapter's latest export failed, else 0; reason is the adapter name.").WithOpenLabels(),
		GaugeDesc(MetricEmitFailing, 0, "1 when the latest publish had metric errors, else 0."),
		GaugeDesc(MetricSources, 0, "Sources registered with the collector."),
		GaugeDesc(MetricAdapters, 0, "Adapters attached to the collector."),
		CounterDesc(MetricCSVFlushes, 0, "CSV flushes written to disk.").AsHeadline(),
		CounterDesc(MetricCSVFlushErrors, 0, "CSV flushes not written: size cap reached, write error or full queue.").AsHeadline(),
		CounterDesc(MetricCSVRowsDropped, 0, "CSV rows not written because their flush was not written.").AsHeadline(),
		GaugeDesc(MetricCSVBytesWritten, 0, "Bytes written to the CSV run directory.").WithUnit(UnitBytes),
		GaugeDesc(MetricCSVQueueDepth, 0, "Flushes waiting in the CSV writer queue (real-process mode)."),
		GaugeDesc(MetricPromTenantsTracked, 0, "Tenants that hold a tenant label value in the Prometheus text adapter."),
	}
	return append(out, otlpMetrics()...)
}

func (c *Collector) selfSource() Source {
	return Source{Component: ComponentObs, Metrics: SelfMetrics(), Collect: c.emitSelf}
}

// emitSelf counts the in-progress publish in obs.publishes (c.seq+1); adapter
// stats and error gauges reflect the state accumulated before this publish runs.
func (c *Collector) emitSelf(e *Emitter) {
	c.emitSelfAt(e, c.seq+1)
}

func (c *Collector) emitSelfAt(e *Emitter, publishes int64) {
	e.Counter(MetricPublishes, Labels{}, publishes)
	e.Counter(MetricEmitErrors, Labels{}, c.emitErrors)
	e.Gauge(MetricEmitFailing, Labels{}, boolValue(c.lastEmit != nil))
	e.Gauge(MetricSources, Labels{}, int64(len(c.sources)))
	e.Gauge(MetricAdapters, Labels{}, int64(len(c.adapters)))
	var fs FlushStats
	var ps PushStats
	tracked := int64(0)
	for _, s := range c.adapters {
		e.Counter(MetricExportErrors, Labels{Reason: s.a.Name()}, s.errors)
		e.Gauge(MetricAdapterFailing, Labels{Reason: s.a.Name()}, boolValue(s.failed))
		if r, ok := s.a.(FlushReporter); ok {
			x := r.FlushStats()
			fs.Flushes += x.Flushes
			fs.FlushErrors += x.FlushErrors
			fs.RowsDropped += x.RowsDropped
			fs.BytesWritten += x.BytesWritten
			fs.QueueDepth += x.QueueDepth
		}
		if r, ok := s.a.(TenantReporter); ok {
			tracked += r.TenantsTracked()
		}
		if r, ok := s.a.(PushReporter); ok {
			ps.add(r.PushStats())
		}
	}
	e.Counter(MetricCSVFlushes, Labels{}, fs.Flushes)
	e.Counter(MetricCSVFlushErrors, Labels{}, fs.FlushErrors)
	e.Counter(MetricCSVRowsDropped, Labels{}, fs.RowsDropped)
	e.Gauge(MetricCSVBytesWritten, Labels{}, fs.BytesWritten)
	e.Gauge(MetricCSVQueueDepth, Labels{}, fs.QueueDepth)
	e.Gauge(MetricPromTenantsTracked, Labels{}, tracked)
	emitPush(e, ps)
}

func boolValue(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// selfView replaces the obs points in c.last with the collector's live post-publish
// state so Collector.Health reflects publish N right after publish N instead of
// lagging by one publish interval.
func (c *Collector) selfView() InstanceSnapshot {
	e := Emitter{reg: &c.reg, component: ComponentObs, detail: c.cfg.Detail}
	c.emitSelfAt(&e, c.seq)
	e.finish()
	out := c.last.Clone()
	out.Points = out.Points[:0]
	for _, p := range c.last.Points {
		if p.Component != ComponentObs {
			out.Points = append(out.Points, p)
		}
	}
	out.Points = append(out.Points, e.points...)
	out.Sort()
	return out
}
