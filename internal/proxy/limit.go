package proxy

import (
	"fmt"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/work"
)

// Test-only engine plants for verifying adaptive-limit signal wiring.
const (
	// PlantLimitFeedsQueueWait feeds queue wait instead of database round-trip time to the limit.
	PlantLimitFeedsQueueWait Plant = 1 << 14
	// PlantLimitCountsPause omits subtracting slow-client back-pressure pause time from RTT.
	PlantLimitCountsPause Plant = 1 << 13
	// PlantLimitSkipsSent skips reporting forwarded statements to the adaptive limit.
	PlantLimitSkipsSent Plant = 1 << 12
)

// limitConfig derives the admission.LimitConfig from c, taking Ceiling from
// Connections and Threshold exclusively from Timeouts.LimitThreshold.
func (c Config) limitConfig() admission.LimitConfig {
	l := c.Limit
	l.Ceiling = c.Connections
	l.Threshold = admission.Time(c.Timeouts.LimitThreshold)
	return l.WithDefaults()
}

// LimitConfig returns the defaulted adaptive-limit configuration derived from c.
func (c Config) LimitConfig() admission.LimitConfig { return c.WithDefaults().limitConfig() }

func (c Config) validateLimit() []error {
	var errs []error
	if c.Limit.Adaptive {
		if c.Admission.Rule == 0 {
			errs = append(errs, fmt.Errorf("%w: limit: the adaptive limit needs the admission queues (queue.rule)", ErrConfig))
		}
		if err := c.limitConfig().Validate(); err != nil {
			errs = append(errs, err)
		}
	}
	if err := c.Rate.WithDefaults().Validate(); err != nil {
		errs = append(errs, err)
	}
	return errs
}

// CoreRate adapts admission.Gate to the proxy RateGate stage seam.
type CoreRate struct{ g *admission.Gate }

// Allow checks whether tenant may enter the pipeline at now.
func (r *CoreRate) Allow(now Instant, tenant work.TenantID) bool {
	return r.g.Allow(admission.Time(now), string(tenant))
}

// Gate returns the underlying admission.Gate.
func (r *CoreRate) Gate() *admission.Gate { return r.g }

func (e *Engine) initLimit() error {
	if e.cfg.Limit.Adaptive {
		q := e.fairCore()
		if q == nil {
			return fmt.Errorf("%w: limit: the adaptive limit needs the fair dispatcher", ErrConfig)
		}
		l, err := admission.NewLimit(e.cfg.limitConfig())
		if err != nil {
			return fmt.Errorf("%w: %w", ErrConfig, err)
		}
		if !q.SetAdaptive(l) {
			return fmt.Errorf("%w: pool.connections: the adaptive limit's ceiling is above the lease cap", ErrConfig)
		}
	}
	return nil
}

func (e *Engine) initGate() error {
	if e.cfg.Rate.On() && e.seams.Rate == nil {
		g, err := admission.NewGate(e.cfg.Rate)
		if err != nil {
			return fmt.Errorf("%w: %w", ErrConfig, err)
		}
		e.gate = g
		e.seams.Rate = &CoreRate{g: g}
	}
	return nil
}

func (e *Engine) adaptiveCore() *admission.Queues {
	if q := e.fairCore(); q != nil && q.Adaptive() != nil {
		return q
	}
	return nil
}

func (e *Engine) limitNow() admission.Time {
	if a, ok := e.seams.Queue.(*AdmissionQueue); ok {
		return a.at(e.now)
	}
	return admission.Time(e.now)
}

func (e *Engine) limitAccount() {
	if q := e.adaptiveCore(); q != nil {
		q.LimitAccount(e.limitNow())
	}
}

func (e *Engine) limitSent() {
	if q := e.adaptiveCore(); q != nil && e.cfg.Plant&PlantLimitSkipsSent == 0 {
		q.LimitSent(e.limitNow())
	}
}

// roundTrip computes the database round-trip time for req, subtracting any
// interval during which reads from d were paused for a slow-reading client.
func (e *Engine) roundTrip(d *dbConn, req *request) admission.Time {
	if e.cfg.Plant&PlantLimitFeedsQueueWait != 0 {
		return admission.Time(req.sent - req.enq)
	}
	rtt := e.now - req.sent
	if e.cfg.Plant&PlantLimitCountsPause == 0 {
		rtt -= req.paused
		if d.paused {
			rtt -= e.now - d.pausedAt
		}
	}
	return admission.Time(max(rtt, 0))
}

func (e *Engine) limitReplied(d *dbConn, req *request) {
	if q := e.adaptiveCore(); q != nil {
		q.LimitSample(e.limitNow(), e.roundTrip(d, req), req.errored)
	}
}

func (e *Engine) limitLost(reason CloseReason) {
	q := e.adaptiveCore()
	if q == nil {
		return
	}
	if reason == CloseDBStatementDeadline {
		q.LimitTimeout(e.limitNow())
		return
	}
	q.LimitConnectionLost(e.limitNow())
}

func (e *Engine) limitTimedOut() {
	if q := e.adaptiveCore(); q != nil {
		q.LimitTimeout(e.limitNow())
	}
}

func (e *Engine) limitClientGone() {
	q := e.adaptiveCore()
	if q == nil {
		return
	}
	why := admission.NotSignalClient
	if e.stopping {
		why = admission.NotSignalShutdown
	}
	q.LimitIgnore(e.limitNow(), why)
}

func (e *Engine) noteErrorReply(c *client) {
	if c != nil && c.req != nil {
		c.req.errored = true
	}
}

func (e *Engine) notePause(d *dbConn) { d.pausedAt = e.now }

func (e *Engine) noteResume(d *dbConn) {
	if c := d.client; c != nil && c.req != nil && d.pausedAt <= e.now {
		c.req.paused += e.now - d.pausedAt
	}
}

func (e *Engine) gateSnapshot() admission.GateSnapshot {
	if e.gate == nil {
		return admission.GateSnapshot{}
	}
	return e.gate.Snapshot()
}

func (e *Engine) limitAndGateCheck() error {
	if q := e.adaptiveCore(); q != nil {
		l := q.Adaptive()
		c := l.Config()
		if l.Limit() < c.Floor || l.Limit() > c.Ceiling {
			return fmt.Errorf("limit: %d outside its floor %d and ceiling %d", l.Limit(), c.Floor, c.Ceiling)
		}
		if l.Limit() != q.Limit() {
			return fmt.Errorf("limit: the adaptive state holds %d, the dispatcher enforces %d", l.Limit(), q.Limit())
		}
		if n := l.Outstanding(); n != e.snap.InFlight.Value {
			return fmt.Errorf("limit: %d statements outstanding at the limit, the engine has %d in flight", n, e.snap.InFlight.Value)
		}
	}
	return e.gateAgrees()
}

func (e *Engine) gateAgrees() error {
	refused := e.snap.StageRefuse[StageRate]
	if rows := e.replies.Snapshot().ByRow[pgwire.ErrRowRateGate]; rows != refused {
		return fmt.Errorf("rate gate: %d refusals at the stage, %d rate-gate replies", refused, rows)
	}
	if e.gate == nil {
		return nil
	}
	if n := e.gate.Refused(); n != refused {
		return fmt.Errorf("rate gate: the gate refused %d, the stage counted %d", n, refused)
	}
	s := e.gate.Snapshot()
	if s.Allows != e.snap.StagePassed[StageRate] {
		return fmt.Errorf("rate gate: the gate allowed %d, the stage passed %d", s.Allows, e.snap.StagePassed[StageRate])
	}
	return e.gate.Check()
}

func (e *Engine) gateQuiet() error {
	if err := e.gateAgrees(); err != nil || e.gate == nil {
		return err
	}
	return e.gate.Quiesce()
}

func (e *Engine) gateShutdown() {
	if e.gate != nil {
		e.gate.Close()
	}
}

func limitCapacityRows(c Config) []CapacityRow {
	l := c.limitConfig()
	g := c.Rate.WithDefaults()
	return []CapacityRow{
		{"Adaptive limit on leases in flight (AIMD: -max(1, limit - limit x 9 / 10) at most limit.max_step per decrease, at most one decrease per limit.min_interval; +1 per completion under limit.threshold with leases in flight at least half the limit)",
			"the database under a slowdown: less concurrent work while statements are slow, timing out or losing connections",
			"floor " + configured(itoa(l.Floor)) + "; ceiling " + itoa(l.Ceiling) + " (pool.connections); max step " + configured(itoa(l.MaxStep)),
			"limit.floor, limit.max_step, limit.min_interval, limit.threshold",
			"The request waits in its tenant queue and leaves by an existing exit; nothing in flight is preempted",
			"queue.interval / queue.target", "admission.limit"},
		{"Rate gate tenant states (GCRA: one theoretical arrival time per tenant with debt)", "proxy memory",
			configured(itoa(g.MaxStates)) + "; off unless rate_gate.rate_per_s is set", "rate_gate.max_tenants",
			"A tenant with no state is refused ERROR 53M02 (rate-gate, reason cap) while every state carries debt; a state with no debt is evicted for it",
			"rate_gate.burst / rate_gate.rate_per_s (a state is evicted once its debt is paid)", "admission.gate_states"},
	}
}

func limitThresholdDefault(def, statement time.Duration) time.Duration {
	return min(def, max(statement/2, 1))
}

func limitThresholdDefaultRule() string {
	return "when omitted it defaults to min(" + DefaultLimitThreshold.String() + ", timeouts.statement / 2)"
}

func limitTimeoutRows(t Timeouts) []TimeoutRow {
	l := admission.LimitConfig{}.WithDefaults()
	return []TimeoutRow{
		{"Adaptive limit's latency threshold: a statement round trip (send to ReadyForQuery, less time paused for a slow client) above it lowers the limit", "admission, adaptive limit (at each completion)", "limit.threshold", t.LimitThreshold, "Not a timer: the limit decreases (at most once per limit.min_interval); the statement itself runs on to timeouts.statement; " + limitThresholdDefaultRule()},
		{"Minimum interval between two decreases of the adaptive limit", "admission, adaptive limit", "limit.min_interval", durationOf(l.MinInterval), "Not a timer: a decrease cause inside the interval is counted and ignored"},
	}
}

func durationOf(t admission.Time) time.Duration { return time.Duration(t) }

// AdaptiveLimit returns the engine's attached adaptive Limit, or nil when static.
func (e *Engine) AdaptiveLimit() *admission.Limit {
	if q := e.adaptiveCore(); q != nil {
		return q.Adaptive()
	}
	return nil
}

// RateGate returns the engine's built-in GCRA Gate, or nil when off or replaced
// by a custom Seams.Rate implementation.
func (e *Engine) RateGate() *admission.Gate { return e.gate }

// Admission returns the engine's AdmissionQueue seam, or nil on the plain FIFO queue.
func (e *Engine) Admission() *AdmissionQueue {
	a, _ := e.seams.Queue.(*AdmissionQueue)
	return a
}
