package enginesrc

import (
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

const (
	// MetricDraining is the engine gauge name reporting whether draining is active (0 or 1).
	MetricDraining = "draining"
	// CheckDraining is the health check name reported by DrainRule.
	CheckDraining = "draining"
)

func drainMetrics() []obs.MetricDesc {
	return []obs.MetricDesc{
		obs.GaugeDesc("drain_complete", 0, "1 once a drain found nothing left in progress or reached its bound; the process then exits."),
		obs.CounterDesc("drain_starts", 0, "Drains begun (SIGTERM or SIGINT)."),
		obs.CounterDesc("drain_requests", 0, "Requests open when the drain began or received during it; each ends in one class (outcome)."),
		obs.CounterDesc("drain_outcomes", lo, "Requests after the drain began, by class (outcome: served, refused_fast 53M05, timed_out by their own deadline, cut mid-answer, other: shed, cancel, client gone, Postgres errors)."),
		obs.GaugeDesc("drain_open", 0, "Requests counted since the drain began that have not ended yet."),
		obs.CounterDesc("drain_transactions", lo, "Open transactions with no statement running that the drain ended (outcome: timed_out at timeouts.idle_in_transaction, cut at the drain bound or a second signal)."),
		obs.CounterDesc("drain_idle_closed", 0, "Idle clients and clients in startup closed when the drain ended; they had nothing outstanding."),
		obs.CounterDesc("cut", lo, "Clients the proxy closed at the drain bound or at a stop with work outstanding (outcome: request: an accepted request without its complete reply, transaction: a transaction open between statements)."),
		obs.GaugeDesc("clients_by_phase", lm, "Client connections now by phase (mode: startup, idle, queued, active, held, closed, coalesced; closed is always 0)."),
		obs.HighWaterDesc("drain_open_peak", 0, "Most requests open at once since the drain began."),
		obs.CounterDesc("drain_late_lends", 0, "Requests received after the drain began that were lent a connection; always 0."),
		obs.GaugeDesc("work_in_progress", 0, "Requests queued, in flight or waiting on a flight, plus transactions held open between statements."),
	}
}

func mapDrain(s proxy.Snapshot, e *obs.Emitter) {
	e.Gauge("drain_complete", none, boolInt(s.DrainComplete))
	e.Counter("drain_starts", none, s.DrainStarts)
	e.Counter("drain_requests", none, s.DrainRequests)
	for _, c := range []struct {
		name string
		v    int64
	}{{"served", s.DrainServed}, {"refused_fast", s.DrainRefused}, {"timed_out", s.DrainTimedOut}, {"cut", s.DrainCut}, {"other", s.DrainOther}} {
		e.Counter("drain_outcomes", obs.Labels{Outcome: c.name}, c.v)
	}
	e.Gauge("drain_open", none, s.DrainOpen.Value)
	e.Counter("drain_transactions", obs.Labels{Outcome: "timed_out"}, s.DrainTxTimedOut)
	e.Counter("drain_transactions", obs.Labels{Outcome: "cut"}, s.DrainTxCut)
	e.Counter("drain_idle_closed", none, s.DrainIdleClosed)
	e.Counter("cut", obs.Labels{Outcome: "request"}, s.ReqCut)
	e.Counter("cut", obs.Labels{Outcome: "transaction"}, s.TxCut)
	for i, v := range s.ClientsByPhase {
		e.Gauge("clients_by_phase", obs.Labels{Mode: proxy.ClientPhaseName(i)}, v)
	}
	e.Gauge("drain_open_peak", none, s.DrainOpen.Peak)
	e.Counter("drain_late_lends", none, s.DrainLateLends)
	e.Gauge("work_in_progress", none, s.WorkInProgress)
}

// DrainRule returns the health rule that degrades instance health while
// engine.draining is 1 so load balancers stop sending new connections without
// marking /healthz failed.
func DrainRule() obs.Rule {
	return obs.Rule{Name: CheckDraining, Check: func(s obs.InstanceSnapshot) (obs.State, string) {
		if s.Value(obs.ComponentEngine, MetricDraining, none) > 0 {
			return obs.StateDegraded, "draining: new work is refused 53M05, work in progress finishes, then the instance exits"
		}
		return obs.StateOK, "not draining"
	}}
}
