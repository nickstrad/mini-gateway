package proxy

import (
	"fmt"
	"math"
	"time"

	"github.com/nickstrad/mini-gateway/internal/pgwire"
)

// DrainSlack is added to Timeouts.Statement to form the drain bound so a
// statement that reaches its deadline finishes before the drain cuts it.
const DrainSlack = time.Second

const drainOuter = "drain (statement deadline + 1s)"

// DrainBound returns the maximum duration a graceful drain waits for accepted
// work to finish (Timeouts.Statement + DrainSlack, saturating at math.MaxInt64).
func (t Timeouts) DrainBound() time.Duration {
	if t.Statement > time.Duration(math.MaxInt64)-DrainSlack {
		return time.Duration(math.MaxInt64)
	}
	return t.Statement + DrainSlack
}

func (t Timeouts) drainNesting() []TimeoutNest {
	b := t.DrainBound()
	n := func(inner, key string, v time.Duration) TimeoutNest {
		return TimeoutNest{Inner: inner, Outer: drainOuter, InnerKey: key, OuterKey: "timeouts.statement", InnerValue: v, OuterValue: b}
	}
	return []TimeoutNest{
		n("queue wait", "timeouts.queue_wait", t.QueueWait),
		n("client idle inside a transaction", "timeouts.idle_in_transaction", t.IdleInTx),
		n("client write stalled", "timeouts.client_write", t.ClientWrite),
		n("cancel and clean-up of a dirty connection", "timeouts.cleanup", t.Cleanup),
		n("reset after a lease", "timeouts.reset", t.Reset),
	}
}

func drainTimeoutRows(t Timeouts) []TimeoutRow {
	return []TimeoutRow{
		{"Drain, from the instant draining begins (SIGTERM or SIGINT)", "engine, drain stage (the shell holds the same bound on its clock)",
			"timeouts.statement + 1s", t.DrainBound(), "Every client still holding an accepted request or an open transaction is closed and counted cut mid-answer; idle clients are closed; the process exits 0"},
	}
}

// DrainNestingErrors reports every inner wait that does not strictly precede
// DrainBound. Checked by config validation at load time; direct proxy.Config
// callers are not refused so tests can exercise arbitrary timer orderings.
func (t Timeouts) DrainNestingErrors() []error {
	var errs []error
	for _, n := range t.drainNesting() {
		if n.InnerValue >= n.OuterValue {
			errs = append(errs, fmt.Errorf("%w: %s: the %s wait (%s) must end before the %s (%s, from %s)", ErrConfig,
				n.InnerKey, n.Inner, n.InnerValue, n.Outer, n.OuterValue, n.OuterKey))
		}
	}
	return errs
}

type drainState struct {
	began    bool
	done     bool
	at       Instant
	t        *timer
	open0    int64
	cutting  bool
	deadline bool
	expect   int64
}

// Drained reports whether the engine has finished draining (either naturally
// with zero work left or by reaching the drain bound).
func (e *Engine) Drained() bool { return e.dr.done }

// closingDown is true once Shutdown was called, the drain finished, or the
// clock reached the drain bound. Checking the bound directly prevents other
// timers due at the same instant from lending, writing, dialing, or cancelling
// before tDrain runs.
func (e *Engine) closingDown() bool {
	return e.stopping || e.dr.done || (e.draining && e.now-e.dr.at >= Instant(e.cfg.Timeouts.DrainBound()))
}

// DrainStartedAt returns the engine instant at which draining began and whether
// a drain has started.
func (e *Engine) DrainStartedAt() (Instant, bool) { return e.dr.at, e.dr.began }

func (e *Engine) setDraining(on bool) {
	switch {
	case on && !e.draining:
		e.startDrain()
	case !on && e.draining:
		e.draining = false
		e.dr.done = false
		e.t.cancel(&e.dr.t)
		if e.core != nil {
			e.coreRun(e.core.p.Undrain(e.pnow(), nil))
		}
	}
}

func (e *Engine) startDrain() {
	e.draining = true
	e.snap.DrainStarts++
	s := &e.snap
	e.dr = drainState{began: true, at: e.now}
	e.dr.open0 = s.Queued.Value + s.InFlight.Value + s.Coalesced.Value - s.DrainOpen.Value
	e.dr.expect = s.DrainRequests + e.dr.open0 - s.Received
	for _, c := range e.clientList {
		if c.req != nil && !c.req.drain && !e.plantSkips(c) {
			e.snap.DrainRequests++
			e.drainAccept(c.req)
		}
	}
	if e.cfg.Plant&PlantDrainNoBound == 0 {
		e.t.arm(&e.dr.t, e.after(e.cfg.Timeouts.DrainBound()), tDrain, nil, nil)
	}
	if e.core != nil {
		e.coreRun(e.core.p.Drain(e.pnow(), nil))
	}
}

func (e *Engine) plantSkips(c *client) bool {
	return e.cfg.Plant&PlantDrainSkipsUnwritten != 0 && c.phase == cpActive && c.db != nil && c.req.relayed == 0 && c.db.got == 0
}

func (e *Engine) drainAccept(req *request) {
	if !e.draining || req.drain {
		return
	}
	req.drain = true
	e.snap.DrainOpen.Add(1)
}

func (e *Engine) drainReceived() bool {
	if e.draining {
		e.snap.DrainRequests++
	}
	return e.draining
}

func (e *Engine) drainRefused(stage Stage) {
	if !e.draining {
		return
	}
	if stage == StageDraining {
		e.snap.DrainRefused++
		return
	}
	e.snap.DrainOther++
}

func (e *Engine) drainEnded(req *request, served bool) {
	if req == nil || !req.drain {
		return
	}
	req.drain = false
	e.snap.DrainOpen.Add(-1)
	switch {
	case served:
		e.snap.DrainServed++
	case e.dr.cutting:
		e.snap.DrainCut++
	case e.dr.deadline:
		e.snap.DrainTimedOut++
	default:
		e.snap.DrainOther++
	}
}

func (e *Engine) drainHandoff(follower, moved *request) {
	if follower == nil || !follower.drain {
		return
	}
	if moved.drain {
		e.drainEnded(follower, false)
		return
	}
	follower.drain, moved.drain = false, true
}

func isDeadline(k timerKind) bool {
	return k == tQueueWait || k == tDBStatement || k == tClientIdleTx || k == tCoalesce
}

func (e *Engine) fireDeadline(t *timer) {
	prev := e.dr.deadline
	e.dr.deadline = isDeadline(t.kind)
	e.fireKind(t)
	e.dr.deadline = prev
}

func stopReason(r CloseReason) bool { return r == CloseClientShutdown || r == CloseClientDrainCut }

func (e *Engine) countCut(c *client, reason CloseReason) bool {
	if !stopReason(reason) {
		return e.dr.cutting
	}
	switch {
	case c.req != nil:
		e.snap.ReqCut++
	case c.inTx:
		e.snap.TxCut++
		if e.draining {
			e.snap.DrainTxCut++
		}
	}
	prev := e.dr.cutting
	e.dr.cutting = true
	return prev
}

func (e *Engine) drainTxTimedOut() {
	if e.draining {
		e.snap.DrainTxTimedOut++
	}
}

func (e *Engine) drainLend(req *request) {
	if req.late {
		e.snap.DrainLateLends++
	}
}

func (e *Engine) drainWorkLeft() bool {
	s := &e.snap
	if s.Queued.Value+s.InFlight.Value+s.Coalesced.Value+s.ClientsInTx.Value+s.RetryPending.Value+s.DBLent.Value != 0 {
		return true
	}
	return e.core != nil && (len(e.coreConns) > 0 || len(e.cancelConns) > 0)
}

func (e *Engine) drainProgress() {
	if !e.draining || e.dr.done || e.stopping || e.drainWorkLeft() {
		return
	}
	e.endDrain(CloseClientDrained)
}

func (e *Engine) drainBoundFired() {
	e.dr.t = nil
	if !e.draining || e.dr.done {
		return
	}
	// Yield to any other timer due at the same instant so a statement, queue,
	// or idle-in-transaction deadline fires and is classified as timed out
	// rather than cut by the drain bound.
	if next := e.t.next(); next != 0 && next <= e.now {
		e.t.arm(&e.dr.t, e.now, tDrain, nil, nil)
		return
	}
	e.endDrain(CloseClientDrainCut)
}

func (e *Engine) endDrain(busy CloseReason) {
	// Mark done before closing clients so releasing a lease or removing a client
	// cannot trigger dispatch, dials, or writes while tearing down.
	e.dr.done = true
	e.t.cancel(&e.dr.t)
	for i := len(e.clientList) - 1; i >= 0; i-- {
		if i >= len(e.clientList) {
			continue
		}
		c := e.clientList[i]
		reason := CloseClientDrained
		if c.req != nil || c.inTx || c.db != nil {
			reason = busy
		}
		if reason == CloseClientDrained {
			e.snap.DrainIdleClosed++
		}
		e.closeClient(c, reason)
	}
	if e.core != nil {
		e.coreShutdown()
	}
	for _, d := range e.slots {
		if d != nil {
			e.closeDB(d, CloseDBDrained)
		}
	}
	e.t.cancel(&e.redialT)
}

const (
	// PlantDrainAdmitsNew disables the draining refusal stage (drain canary).
	PlantDrainAdmitsNew Plant = 1 << (6 + iota)
	// PlantDrainNoBound omits arming the drain-bound timer (drain-bound canary).
	PlantDrainNoBound
	// PlantDrainMissesClass skips drain-outcome accounting on coalesced replies (conservation canary).
	PlantDrainMissesClass
	// PlantDrainSkipsUnwritten omits active requests with zero bytes relayed when drain starts (accounting canary).
	PlantDrainSkipsUnwritten
)

// NumClientPhases is the cardinality of client lifecycle phases in Snapshot.ClientsByPhase.
const NumClientPhases = int(cpCoalesced) + 1

var clientPhaseNames = [NumClientPhases]string{"startup", "idle", "queued", "active", "held", "closed", "coalesced"}

// ClientPhaseName returns the canonical metric label for client phase index i, or "?" if out of range.
func ClientPhaseName(i int) string {
	if i >= 0 && i < NumClientPhases {
		return clientPhaseNames[i]
	}
	return "?"
}

func (e *Engine) drainGauges(s *Snapshot) {
	s.ClientsByPhase = [NumClientPhases]int64{}
	for _, c := range e.clientList {
		s.ClientsByPhase[c.phase]++
	}
	s.WorkInProgress = s.Queued.Value + s.InFlight.Value + s.Coalesced.Value + s.ClientsByPhase[cpHeld]
}

func (s Snapshot) drainConserved() error {
	if ended := s.DrainServed + s.DrainRefused + s.DrainTimedOut + s.DrainCut + s.DrainOther; s.DrainRequests != ended+s.DrainOpen.Value {
		return fmt.Errorf("drain: %d requests since the drain began != served %d + refused fast %d + timed out %d + cut %d + other %d + open %d",
			s.DrainRequests, s.DrainServed, s.DrainRefused, s.DrainTimedOut, s.DrainCut, s.DrainOther, s.DrainOpen.Value)
	}
	if s.DrainRefused != s.StageRefuse[StageDraining] || s.ByRow[pgwire.ErrRowDraining] != s.StageRefuse[StageDraining] {
		return fmt.Errorf("drain: refused fast %d, draining stage refusals %d, 53M05 replies %d", s.DrainRefused,
			s.StageRefuse[StageDraining], s.ByRow[pgwire.ErrRowDraining])
	}
	if s.DrainCut > s.ReqCut || s.DrainTxCut > s.TxCut {
		return fmt.Errorf("drain: cut %d requests and %d transactions, above the %d and %d cut by any stop", s.DrainCut,
			s.DrainTxCut, s.ReqCut, s.TxCut)
	}
	if s.DrainIdleClosed > s.ClientCloses[CloseClientDrained] {
		return fmt.Errorf("drain: %d idle clients counted closed, %d closed as drained", s.DrainIdleClosed, s.ClientCloses[CloseClientDrained])
	}
	return nil
}

func (e *Engine) drainCheck() error {
	open := int64(0)
	for _, c := range e.clientList {
		if c.req != nil && c.req.drain {
			open++
		}
	}
	if open != e.snap.DrainOpen.Value {
		return fmt.Errorf("drain: %d live requests counted since the drain began, gauge says %d", open, e.snap.DrainOpen.Value)
	}
	if e.snap.DrainLateLends != 0 {
		return fmt.Errorf("drain: %d requests received after the drain began were lent a connection", e.snap.DrainLateLends)
	}
	if !e.draining {
		return nil
	}
	if want := e.dr.expect + e.snap.Received; e.snap.DrainRequests != want {
		return fmt.Errorf("drain: %d requests counted since the drain began, %d open at its start and received since", e.snap.DrainRequests, want)
	}
	if e.core != nil && e.seams.Queue.Len() == 0 && !e.stopping {
		if n := e.core.p.Lendable(); n > 0 {
			return fmt.Errorf("drain: the pool core keeps %d idle connections with the queue empty", n)
		}
	}
	return nil
}

func (e *Engine) drainQuiet() error {
	if n := e.snap.DrainOpen.Value; n != 0 {
		return fmt.Errorf("drain: %d requests still open", n)
	}
	if e.dr.t != nil {
		return fmt.Errorf("drain: the drain bound is still armed")
	}
	return nil
}
