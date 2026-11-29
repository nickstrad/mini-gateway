package admsrc

import (
	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/obs"
)

const (
	lo = obs.LabelOutcome

	// MetricLimitAtFloor is the gauge set to 1 while the adaptive limit sits at
	// its floor below its ceiling.
	MetricLimitAtFloor = "limit_at_floor"
	// CheckLimit is the health rule name registered for the adaptive limit.
	CheckLimit = "limit"
)

var limitOutcomes = [...]string{"under", "over", "timeout", "connection"}

func limitMetrics() []obs.MetricDesc {
	return []obs.MetricDesc{
		obs.GaugeDesc("limit_adaptive", 0, "1 when the limit adapts to database round-trip time (AIMD), 0 when it stays at pool.connections."),
		obs.GaugeDesc("limit_floor", 0, "Lowest value the adaptive limit may take (limit.floor)."),
		obs.GaugeDesc("limit_ceiling", 0, "Highest value the adaptive limit may take (pool.connections)."),
		obs.GaugeDesc("limit_lowest", 0, "Lowest value the adaptive limit has reached since start; it never rises."),
		obs.GaugeDesc("limit_threshold", 0, "Statement round trip above which the adaptive limit decreases (limit.threshold).").WithUnit(obs.UnitNs),
		obs.GaugeDesc("limit_max_step", 0, "Largest decrease of the adaptive limit at once (limit.max_step)."),
		obs.GaugeDesc("limit_min_interval", 0, "Shortest time between two decreases of the adaptive limit (limit.min_interval).").WithUnit(obs.UnitNs),
		obs.GaugeDesc(MetricLimitAtFloor, 0, "1 while the adaptive limit sits at its floor below its ceiling."),
		obs.CounterDesc("limit_statements", 0, "Statements forwarded to the database, each reported to the adaptive limit."),
		obs.GaugeDesc("limit_outstanding", 0, "Statements forwarded whose outcome the adaptive limit has not seen yet."),
		obs.CounterDesc("limit_signals", lo, "Statement outcomes the adaptive limit reads (outcome: under, over the threshold, timeout, connection lost)."),
		obs.CounterDesc("limit_not_signal", lr, "Statement outcomes that are not a signal (reason: error-reply over the threshold, client gone, shutdown)."),
		obs.CounterDesc("limit_increases", 0, "Increases of the adaptive limit, one step each."),
		obs.CounterDesc("limit_decreases", lr, "Decreases of the adaptive limit, by cause (reason: latency, timeout, connection)."),
		obs.CounterDesc("limit_decrease_steps", 0, "Sum of the steps of every decrease of the adaptive limit."),
		obs.CounterDesc("limit_held", lr, "Signals that moved nothing (reason: interval, floor, ceiling, in-flight below half the limit)."),
		obs.CounterDesc("limit_reversals", 0, "Changes of direction of the adaptive limit (a decrease after an increase or the reverse)."),
		obs.CounterDesc("limit_time_at_floor", 0, "Time the adaptive limit spent at its floor below its ceiling.").WithUnit(obs.UnitNs),
		obs.GaugeDesc("gate_on", 0, "1 when the per-tenant rate gate is configured (rate_gate.rate_per_s above 0)."),
		obs.GaugeDesc("gate_rate", 0, "Requests per second each tenant may start on this instance (rate_gate.rate_per_s / fleet.instances)."),
		obs.GaugeDesc("gate_burst", 0, "Requests a tenant may start at once (rate_gate.burst)."),
		obs.GaugeDesc("gate_max_states", 0, "Cap on rate gate tenant states (rate_gate.max_tenants)."),
		obs.GaugeDesc("gate_states", 0, "Rate gate tenant states held now."),
		obs.HighWaterDesc("gate_states_peak", 0, "Most rate gate tenant states at once."),
		obs.CounterDesc("gate_arrivals", 0, "Requests that reached the rate gate."),
		obs.CounterDesc("gate_allows", 0, "Requests the rate gate let through."),
		obs.CounterDesc("gate_refused", lr, "Requests the rate gate refused with ERROR 53M02 (reason: rate, cap: every state held debt)."),
		obs.CounterDesc("gate_states_created", 0, "Rate gate tenant states created."),
		obs.CounterDesc("gate_states_evicted", 0, "Rate gate tenant states evicted once their debt was paid."),
		obs.CounterDesc("tenant_gate_arrivals", lt, "Requests of this tenant that reached the rate gate."),
		obs.CounterDesc("tenant_gate_allows", lt, "Requests of this tenant the rate gate let through."),
		obs.CounterDesc("tenant_gate_refused", lt|lr, "Requests of this tenant the rate gate refused with ERROR 53M02, by reason."),
	}
}

func mapLimit(l admission.LimitSnapshot, e *obs.Emitter) {
	e.Gauge("limit_adaptive", none, b(l.On))
	e.Gauge("limit_floor", none, l.Floor)
	e.Gauge("limit_ceiling", none, l.Ceiling)
	e.Gauge("limit_lowest", none, l.Lowest)
	e.Gauge("limit_threshold", none, l.Threshold)
	e.Gauge("limit_max_step", none, l.MaxStep)
	e.Gauge("limit_min_interval", none, l.MinInterval)
	e.Gauge(MetricLimitAtFloor, none, b(l.AtFloor))
	e.Counter("limit_statements", none, l.Sent)
	e.Gauge("limit_outstanding", none, l.Outstanding)
	for i, v := range [...]int64{l.SamplesUnder, l.SamplesOver, l.Timeouts, l.ConnLost} {
		e.Counter("limit_signals", obs.Labels{Outcome: limitOutcomes[i]}, v)
	}
	for r, v := range l.NotSignal {
		e.Counter("limit_not_signal", obs.Labels{Reason: admission.NotSignal(r).String()}, v)
	}
	e.Counter("limit_increases", none, l.Increases)
	for c, v := range l.Decreases {
		e.Counter("limit_decreases", obs.Labels{Reason: admission.LimitCause(c).String()}, v)
	}
	e.Counter("limit_decrease_steps", none, l.DecreaseSteps)
	for h, v := range l.Held {
		e.Counter("limit_held", obs.Labels{Reason: admission.LimitHeld(h).String()}, v)
	}
	e.Counter("limit_reversals", none, l.Reversals)
	e.Counter("limit_time_at_floor", none, l.TimeAtFloor)
}

func mapGate(g admission.GateSnapshot, e *obs.Emitter) {
	e.Gauge("gate_on", none, b(g.On))
	e.Gauge("gate_rate", none, g.Rate)
	e.Gauge("gate_burst", none, g.Burst)
	e.Gauge("gate_max_states", none, g.MaxStates)
	e.Gauge("gate_states", none, g.States.Value)
	e.Gauge("gate_states_peak", none, g.States.Peak)
	e.Counter("gate_arrivals", none, g.Arrivals)
	e.Counter("gate_allows", none, g.Allows)
	for r, v := range g.Refused {
		e.Counter("gate_refused", obs.Labels{Reason: admission.GateReason(r).String()}, v)
	}
	e.Counter("gate_states_created", none, g.Created)
	e.Counter("gate_states_evicted", none, g.Evicted)
	if !e.Detail() {
		return
	}
	for _, t := range g.PerTenant {
		l := obs.Labels{Tenant: t.Tenant}
		e.Counter("tenant_gate_arrivals", l, t.Arrivals)
		e.Counter("tenant_gate_allows", l, t.Allows)
		for r, v := range t.Refused {
			e.Counter("tenant_gate_refused", obs.Labels{Tenant: t.Tenant, Reason: admission.GateReason(r).String()}, v)
		}
	}
}

func limitHealthRule() obs.Rule {
	return obs.Rule{Name: CheckLimit, Check: func(s obs.InstanceSnapshot) (obs.State, string) {
		if s.Value(obs.ComponentAdmission, MetricLimitAtFloor, none) > 0 {
			return obs.StateDegraded, "limit: the adaptive limit is at its floor"
		}
		return obs.StateOK, "limit: the adaptive limit is above its floor"
	}}
}
