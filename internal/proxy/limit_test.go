package proxy_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/pool"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

const limitThreshold = 50 * time.Millisecond

func adaptiveOn(c *proxy.Config) {
	c.Limit = admission.LimitConfig{Adaptive: true, Floor: 1, MaxStep: 8, MinInterval: admission.Millisecond}
	c.Timeouts.LimitThreshold = limitThreshold
}

func limitRig(t *testing.T, conns int, edit func(*proxy.Config)) *coreRig {
	t.Helper()
	return fairRig(t, conns, func(c *proxy.Config) {
		adaptiveOn(c)
		if edit != nil {
			edit(c)
		}
	})
}

func fixedLimitRig(t *testing.T, edit func(*proxy.Config)) *rig {
	t.Helper()
	return newRig(t, func(c *proxy.Config) {
		c.Connections = 2
		c.QueueCap = 4
		c.Admission = quietRule
		adaptiveOn(c)
		if edit != nil {
			edit(c)
		}
	})
}

func limitOf(e *proxy.Engine) admission.LimitSnapshot { return e.AdmissionSnapshot().Limit }

var errorReply = pgwire.AppendReadyForQuery(pgwire.AppendErrorResponse(nil, "ERROR", "42P01", "relation does not exist"), 'I')

type causeCase struct {
	name     string
	after    func(r *rig, id proxy.ConnID, client proxy.ConnID)
	decrease admission.LimitCause
	moves    bool
	check    func(s admission.LimitSnapshot) bool
}

func causeCases() []causeCase {
	return []causeCase{
		{"latency-over-the-threshold", func(r *rig, id, _ proxy.ConnID) {
			r.now += proxy.Instant(limitThreshold + time.Millisecond)
			r.ack(r.ev(proxy.EvDBData, id, complete("SELECT 1", 'I'), 0))
		}, admission.CauseLatency, true, func(s admission.LimitSnapshot) bool { return s.SamplesOver == 1 }},
		{"latency-exactly-at-the-threshold", func(r *rig, id, _ proxy.ConnID) {
			r.now += proxy.Instant(limitThreshold)
			r.ack(r.ev(proxy.EvDBData, id, complete("SELECT 1", 'I'), 0))
		}, 0, false, func(s admission.LimitSnapshot) bool { return s.SamplesUnder == 1 }},
		{"statement-timeout", func(r *rig, id, _ proxy.ConnID) {
			r.now += proxy.Instant(proxy.DefaultStatement)
			r.ack(r.ev(proxy.EvTimer, 0, nil, 0))
		}, admission.CauseTimeout, true, func(s admission.LimitSnapshot) bool { return s.Timeouts == 1 }},
		{"connection-lost", func(r *rig, id, _ proxy.ConnID) {
			r.ack(r.ev(proxy.EvDBClosed, id, nil, 0))
		}, admission.CauseConnection, true, func(s admission.LimitSnapshot) bool { return s.ConnLost == 1 }},
		{"server-fatal", func(r *rig, id, _ proxy.ConnID) {
			r.ack(r.ev(proxy.EvDBData, id, pgwire.AppendErrorResponse(nil, "FATAL", "57P01", "terminating connection"), 0))
		}, admission.CauseConnection, true, func(s admission.LimitSnapshot) bool { return s.ConnLost == 1 }},
		{"slow-sql-error-is-not-a-signal", func(r *rig, id, _ proxy.ConnID) {
			r.now += proxy.Instant(2 * limitThreshold)
			r.ack(r.ev(proxy.EvDBData, id, errorReply, 0))
		}, 0, false, func(s admission.LimitSnapshot) bool { return s.NotSignal[admission.NotSignalErrorReply] == 1 }},
		{"fast-sql-error-is-a-completion", func(r *rig, id, _ proxy.ConnID) {
			r.ack(r.ev(proxy.EvDBData, id, errorReply, 0))
		}, 0, false, func(s admission.LimitSnapshot) bool { return s.SamplesUnder == 1 }},
		{"client-gone-mid-statement", func(r *rig, id, client proxy.ConnID) {
			r.now += proxy.Instant(2 * limitThreshold)
			r.ack(r.ev(proxy.EvClientClosed, client, nil, 0))
		}, 0, false, func(s admission.LimitSnapshot) bool { return s.NotSignal[admission.NotSignalClient] == 1 }},
		{"shutdown-mid-statement", func(r *rig, id, _ proxy.ConnID) {
			r.now += proxy.Instant(2 * limitThreshold)
			r.ack(r.e.Shutdown(r.now, nil))
		}, 0, false, func(s admission.LimitSnapshot) bool { return s.NotSignal[admission.NotSignalShutdown] == 1 }},
	}
}

// TestLimitEachDecreaseCauseThroughTheEngineOnBothPools proves latency, timeout,
// connection loss, error-reply, and client-gone outcomes route to the right limit
// signals on both the pool core and fixed-connection engine paths.
func TestLimitEachDecreaseCauseThroughTheEngineOnBothPools(t *testing.T) {
	for _, c := range causeCases() {
		t.Run("core/"+c.name, func(t *testing.T) {
			r := limitRig(t, 3, nil)
			id := r.lease(10, 0, "SELECT 1")
			c.after(r.rig, id, 10)
			checkCause(t, r.e, c, 3)
		})
		t.Run("fixed/"+c.name, func(t *testing.T) {
			r := fixedLimitRig(t, nil)
			r.client(10)
			r.ack(r.query(10, "SELECT 1"))
			c.after(r, r.db, 10)
			checkCause(t, r.e, c, 2)
		})
	}
}

func checkCause(t *testing.T, e *proxy.Engine, c causeCase, ceiling int64) {
	t.Helper()
	s := limitOf(e)
	if err := e.Invariants(); err != nil {
		t.Fatal(err)
	}
	if !c.check(s) || s.Outstanding != 0 || s.Sent != 1 {
		t.Fatalf("%s: %+v", c.name, s)
	}
	if c.moves && (s.Decreases[c.decrease] != 1 || s.Limit != ceiling-1) {
		t.Fatalf("%s: decreases %v, limit %d", c.name, s.Decreases, s.Limit)
	}
	if !c.moves && (s.DecreasesTotal() != 0 || s.Limit != ceiling) {
		t.Fatalf("%s lowered the limit: decreases %v, limit %d", c.name, s.Decreases, s.Limit)
	}
}

// TestLimitASlowReadingClientDoesNotLowerTheLimit proves client back-pressure
// pause intervals are subtracted from RTT and PlantLimitCountsPause breaks this.
func TestLimitASlowReadingClientDoesNotLowerTheLimit(t *testing.T) {
	for name, plant := range map[string]proxy.Plant{"subtracts-the-pause": 0, "planted-counts-the-pause": proxy.PlantLimitCountsPause} {
		t.Run(name, func(t *testing.T) {
			r := fixedLimitRig(t, func(c *proxy.Config) { c.Plant |= plant })
			r.client(10)
			r.ack(r.query(10, "SELECT big"))
			row := message(pgwire.MsgDataRow, append([]byte{0, 1, 0, 0, 0x10, 0}, bytes.Repeat([]byte("x"), 0x1000)...))
			var a []proxy.Action
			for i := 0; !did(a, proxy.ActDBPause, r.db); i++ {
				if i > 64 {
					t.Fatal("premise: the database read was not paused for the slow client")
				}
				a = append(a, r.ev(proxy.EvDBData, r.db, row, 0)...)
			}
			r.now += proxy.Instant(4 * limitThreshold)
			r.ack(a)
			r.ack(r.ev(proxy.EvDBData, r.db, complete("SELECT 9", 'I'), 0))
			s := limitOf(r.e)
			if plant == 0 && (s.SamplesUnder != 1 || s.DecreasesTotal() != 0) {
				t.Fatalf("a client that read slowly for %s lowered the limit: %+v", 4*limitThreshold, s)
			}
			if plant != 0 && s.Decreases[admission.CauseLatency] != 1 {
				t.Fatalf("planted: the pause was not counted: %+v", s)
			}
		})
	}
}

func lowerTo(t *testing.T, r *coreRig, client proxy.ConnID, target int64) {
	t.Helper()
	for i := 0; limitOf(r.e).Limit > target; i++ {
		id := r.lease(client+proxy.ConnID(i), 0, "SELECT slow")
		r.now += proxy.Instant(limitThreshold + time.Millisecond)
		r.db(id, complete("SELECT 1", 'I'))
		r.db(id, complete("DISCARD ALL", 'I'))
		if i > 20 {
			t.Fatal("the limit does not fall")
		}
	}
}

// TestLimitAHeldBackRequestIsLentAtTheEventThatRaisesTheLimit proves a fast
// completion that raises the adaptive limit immediately redispatches queued work.
func TestLimitAHeldBackRequestIsLentAtTheEventThatRaisesTheLimit(t *testing.T) {
	r := limitRig(t, 3, nil)
	a1 := r.lease(10, 0, "BEGIN")
	a2 := r.lease(11, 0, "BEGIN")
	r.db(a1, complete("BEGIN", 'T'))
	r.db(a2, complete("BEGIN", 'T'))
	r.q(10, "COMMIT")
	r.q(11, "COMMIT")
	r.now += proxy.Instant(limitThreshold + time.Millisecond)
	r.db(a1, complete("COMMIT", 'I'))
	r.db(a1, complete("DISCARD ALL", 'I'))
	r.now += proxy.Instant(2 * time.Millisecond)
	r.db(a2, complete("COMMIT", 'I'))
	r.db(a2, complete("DISCARD ALL", 'I'))
	if l := limitOf(r.e).Limit; l != 1 || r.pool().Idle.Value != 2 {
		t.Fatalf("premise: limit %d, idle %d", l, r.pool().Idle.Value)
	}
	held := r.lease(12, 0, "BEGIN")
	r.login(13, 1)
	r.q(13, "SELECT 2")
	if _, as := r.agree(); as.Queued.Value != 1 || as.Fair.HeldLimit == 0 {
		t.Fatalf("premise: queued %d held{limit} %d", as.Queued.Value, as.Fair.HeldLimit)
	}
	a := r.db(held, complete("BEGIN", 'T'))
	if limitOf(r.e).Limit != 2 {
		t.Fatalf("a fast completion at full in flight left the limit at %d", limitOf(r.e).Limit)
	}
	lent := false
	for _, id := range r.dbs {
		lent = lent || bytes.HasSuffix(written(a, proxy.ActDBWrite, id), query("SELECT 2"))
	}
	if !lent {
		t.Fatal("the request held at the limit was not lent at the event that raised it")
	}
}

// TestLimitALoweredLimitPreemptsNothing proves lowering the limit below in-flight
// leases lets active transactions finish and blocks only new lends until below limit.
func TestLimitALoweredLimitPreemptsNothing(t *testing.T) {
	r := limitRig(t, 3, nil)
	var ids []proxy.ConnID
	for i, c := range []proxy.ConnID{10, 11, 12} {
		ids = append(ids, r.lease(c, i%2, "BEGIN"))
	}
	for _, id := range ids {
		r.db(id, complete("BEGIN", 'T'))
	}
	r.q(10, "SELECT 1")
	r.now += proxy.Instant(limitThreshold + time.Millisecond)
	r.db(ids[0], complete("SELECT 1", 'T'))
	r.q(11, "SELECT 1")
	r.now += proxy.Instant(limitThreshold + time.Millisecond)
	r.db(ids[1], complete("SELECT 1", 'T'))
	if s := limitOf(r.e); s.Limit != 1 || r.inFlight() != 3 {
		t.Fatalf("lowered to %d with %d in flight", s.Limit, r.inFlight())
	}
	r.login(13, 1)
	r.q(13, "SELECT 3")
	for _, c := range []proxy.ConnID{10, 11} {
		r.q(c, "COMMIT")
	}
	r.db(ids[0], complete("COMMIT", 'I'))
	r.db(ids[1], complete("COMMIT", 'I'))
	if _, as := r.agree(); as.Queued.Value != 1 || r.inFlight() != 1 {
		t.Fatalf("with 1 in flight at limit 1: queued %d, in flight %d", as.Queued.Value, r.inFlight())
	}
	r.q(12, "COMMIT")
	a := r.db(ids[2], complete("COMMIT", 'I'))
	a = append(a, r.db(ids[2], complete("DISCARD ALL", 'I'))...)
	if _, as := r.agree(); as.Queued.Value != 0 || r.inFlight() != 1 {
		t.Fatalf("after the last lease ended: queued %d, in flight %d", as.Queued.Value, r.inFlight())
	}
}

// TestLimitNoDialPastTheLimitAfterADecrease proves queued requests held by a
// lowered adaptive limit do not trigger pool dials past the current limit.
func TestLimitNoDialPastTheLimitAfterADecrease(t *testing.T) {
	r := limitRig(t, 4, nil)
	lowerTo(t, r, 10, 1)
	dials := len(r.dbs)
	for i := range 6 {
		r.login(proxy.ConnID(20+i), i%3)
		r.q(proxy.ConnID(20+i), "SELECT 5")
	}
	for range 10 {
		r.tick(10 * time.Millisecond)
	}
	if len(r.dbs) != dials || r.inFlight() != 1 {
		t.Fatalf("at limit 1: %d dials (was %d), %d in flight", len(r.dbs), dials, r.inFlight())
	}
}

// TestLimitRecoversAfterIdleTimeoutClosedConnectionsInALowPeriod proves capacity
// recovers after idle closes at the slower of the adaptive limit rise and pool dial rate.
func TestLimitRecoversAfterIdleTimeoutClosedConnectionsInALowPeriod(t *testing.T) {
	r := limitRig(t, 4, func(c *proxy.Config) {
		c.Pool = &pool.Config{RatePerSec: 10, NoJitter: true, IdleTimeout: 200 * time.Millisecond}
		c.QueueCap = 16
	})
	var ids []proxy.ConnID
	for i := range 4 {
		ids = append(ids, r.lease(proxy.ConnID(10+i), i%3, "BEGIN"))
		r.tick(100 * time.Millisecond)
	}
	for _, id := range ids {
		r.db(id, complete("BEGIN", 'T'))
	}
	for i, id := range ids {
		r.q(proxy.ConnID(10+i), "COMMIT")
		r.now += proxy.Instant(limitThreshold + time.Millisecond)
		r.db(id, complete("COMMIT", 'I'))
		r.db(id, complete("DISCARD ALL", 'I'))
	}
	if l := limitOf(r.e).Limit; l != 1 {
		t.Fatalf("premise: limit %d", l)
	}
	for range 10 {
		r.tick(100 * time.Millisecond)
	}
	if p := r.pool(); p.Closes[pool.CloseIdle] < 3 {
		t.Fatalf("premise: %d idle closes in the low period", p.Closes[pool.CloseIdle])
	}
	opened := map[proxy.ConnID]bool{}
	for _, id := range r.dbs {
		opened[id] = true
	}
	dialsBefore := len(r.dbs)
	for i := range 4 {
		r.login(proxy.ConnID(40+i), i%3)
		r.q(proxy.ConnID(40+i), "SELECT 1")
	}
	start := r.now
	completions, peak := 0, int64(0)
	var limitAt, fullAt time.Duration
	for step := 0; step < 200 && (limitAt == 0 || fullAt == 0); step++ {
		r.tick(10 * time.Millisecond)
		for _, id := range r.dbs {
			if !opened[id] {
				opened[id] = true
				r.open(id)
			}
		}
		peak = max(peak, r.inFlight())
		if limitOf(r.e).Limit == 4 && limitAt == 0 {
			limitAt = time.Duration(r.now - start)
		}
		if peak == 4 && fullAt == 0 {
			fullAt = time.Duration(r.now - start)
		}
		for _, id := range r.dbs {
			c, ok := r.e.LentTo(id)
			if !ok {
				continue
			}
			r.db(id, complete("SELECT 1", 'I'))
			completions++
			r.db(id, complete("DISCARD ALL", 'I'))
			r.q(c, "SELECT 1")
		}
	}
	if limitAt == 0 || fullAt == 0 || len(r.dbs) < dialsBefore+3 {
		t.Fatalf("after %d completions over %s: limit %d at %s, 4 in flight at %s, dials %d (before %d)", completions,
			time.Duration(r.now-start), limitOf(r.e).Limit, limitAt, fullAt, len(r.dbs), dialsBefore)
	}
	if limitAt > fullAt || fullAt > 400*time.Millisecond || fullAt < 200*time.Millisecond {
		t.Fatalf("the limit was back at %s; 4 leases in flight at %s (three dials at 10/s: 200ms to 400ms)", limitAt, fullAt)
	}
}

// TestLimitEngineInvariantsCatchAStatementTheLimitWasNotTold proves Engine.Invariants
// detects divergence between in-flight leases and Limit.Outstanding via PlantLimitSkipsSent.
func TestLimitEngineInvariantsCatchAStatementTheLimitWasNotTold(t *testing.T) {
	r := limitRig(t, 2, func(c *proxy.Config) { c.Plant |= proxy.PlantLimitSkipsSent })
	r.login(10, 0)
	a := r.e.Step(r.now, proxy.Event{Kind: proxy.EvClientData, Conn: 10, Data: query("SELECT 1")}, nil)
	for _, x := range a {
		if x.Kind == proxy.ActDBOpen {
			r.e.Step(r.now, proxy.Event{Kind: proxy.EvDBOpened, Conn: x.Conn}, nil)
			r.e.Step(r.now, proxy.Event{Kind: proxy.EvDBData, Conn: x.Conn, Data: pgwire.AppendReadyForQuery(pgwire.AppendAuthentication(nil, 0, nil), 'I')}, nil)
		}
	}
	if r.e.Snapshot().InFlight.Value != 1 {
		t.Fatal("premise: the statement was not forwarded")
	}
	err := r.e.Invariants()
	if err == nil || !strings.HasPrefix(err.Error(), "limit:") {
		t.Fatalf("a statement the limit was not told of passed Engine.Invariants: %v", err)
	}
}

// TestLimitEngineInvariantsCatchALimitSetBehindTheAdaptiveState proves Engine.Invariants
// fails if the fair dispatcher's limit is changed without updating Limit.
func TestLimitEngineInvariantsCatchALimitSetBehindTheAdaptiveState(t *testing.T) {
	r := limitRig(t, 3, nil)
	ok := r.e.Admission().SetLimit(r.now, 2)
	err := r.e.Invariants()
	if !ok || err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("a limit set behind the adaptive state passed Engine.Invariants: %v", err)
	}
}

// TestGateEngineInvariantsCatchAnArrivalTheStageDidNotCount proves Engine.Invariants
// fails when Gate records an arrival that bypasses StageRate accounting.
func TestGateEngineInvariantsCatchAnArrivalTheStageDidNotCount(t *testing.T) {
	r := limitRig(t, 2, func(c *proxy.Config) { c.Rate = admission.GateConfig{Rate: 10} })
	r.e.RateGate().Allow(admission.Time(r.now), "x")
	err := r.e.Invariants()
	if err == nil || !strings.HasPrefix(err.Error(), "rate gate:") {
		t.Fatalf("an arrival the stage did not count passed Engine.Invariants: %v", err)
	}
}

func gateRig(t *testing.T, rate int64) *coreRig {
	t.Helper()
	return limitRig(t, 2, func(c *proxy.Config) { c.Rate = admission.GateConfig{Rate: rate, Burst: 2} })
}

// TestGateRefusesWith53M02BeforeTheQueueAndTheConnectionStaysUsable proves the
// rate gate refuses excess arrivals with 53M02 before enqueueing and leaves the
// client session ready for subsequent queries.
func TestGateRefusesWith53M02BeforeTheQueueAndTheConnectionStaysUsable(t *testing.T) {
	r := gateRig(t, 10)
	r.login(10, 0)
	id := r.lease(11, 0, "SELECT 1")
	r.db(id, complete("SELECT 1", 'I'))
	r.db(id, complete("DISCARD ALL", 'I'))
	a := r.q(10, "SELECT 2")
	a = append(a, r.db(id, complete("SELECT 2", 'I'))...)
	r.db(id, complete("DISCARD ALL", 'I'))
	_, before := r.agree()
	a = r.q(10, "SELECT refused")
	if !replied(a, 10, "53M02") || bytes.Contains(written(a, proxy.ActDBWrite, id), []byte("refused")) {
		t.Fatalf("the third request inside 100ms at burst 2 was not refused 53M02 before the database: %q", written(a, proxy.ActClientWrite, 10))
	}
	if !bytes.HasSuffix(written(a, proxy.ActClientWrite, 10), pgwire.AppendReadyForQuery(nil, 'I')) {
		t.Fatal("the refusal did not end with ReadyForQuery")
	}
	s, after := r.agree()
	if after.Pushes != before.Pushes || s.StageRefuse[proxy.StageRate] != 1 || s.Accepted != 2 || s.Rejected != 1 {
		t.Fatalf("pushes %d->%d, refused %d, accepted %d, rejected %d", before.Pushes, after.Pushes, s.StageRefuse[proxy.StageRate], s.Accepted, s.Rejected)
	}
	g := after.Gate
	if g.Refused[admission.GateRefusedRate] != 1 || g.PerTenant[0].RefusedTotal() != 1 || r.e.ReplySnapshot().ByRow[pgwire.ErrRowRateGate] != 1 {
		t.Fatalf("gate %+v", g)
	}
	r.now += proxy.Instant(100 * time.Millisecond)
	a = r.q(10, "SELECT later")
	if !bytes.HasSuffix(written(a, proxy.ActDBWrite, id), query("SELECT later")) {
		t.Fatalf("the connection was not usable after the refusal: %q", written(a, proxy.ActClientWrite, 10))
	}
}

// TestGateDoesNotGateStatementsInsideATransaction proves statements sent on a
// held transaction lease bypass StageRate.
func TestGateDoesNotGateStatementsInsideATransaction(t *testing.T) {
	r := gateRig(t, 1)
	id := r.lease(10, 0, "BEGIN")
	r.db(id, complete("BEGIN", 'T'))
	for i := range 5 {
		a := r.q(10, "SELECT 1")
		if !bytes.HasSuffix(written(a, proxy.ActDBWrite, id), query("SELECT 1")) {
			t.Fatalf("statement %d inside the transaction was gated", i)
		}
		r.db(id, complete("SELECT 1", 'T'))
	}
	if s, _ := r.agree(); s.StageRefuse[proxy.StageRate] != 0 || r.e.RateGate().Snapshot().Arrivals != 1 {
		t.Fatalf("refused %d, arrivals %d", s.StageRefuse[proxy.StageRate], r.e.RateGate().Snapshot().Arrivals)
	}
}

// TestGateOffNeverRefusesAndKeepsNoState proves disabling the rate gate installs
// no Gate, refuses nothing, and keeps zero tenant state.
func TestGateOffNeverRefusesAndKeepsNoState(t *testing.T) {
	r := limitRig(t, 2, nil)
	if r.e.RateGate() != nil {
		t.Fatal("a gate exists with no rate")
	}
	id := r.lease(10, 0, "SELECT 0")
	for i := range 50 {
		r.db(id, complete("SELECT 0", 'I'))
		r.db(id, complete("DISCARD ALL", 'I'))
		a := r.q(10, "SELECT 0")
		if replied(a, 10, "53M02") {
			t.Fatalf("request %d refused with no gate", i)
		}
	}
	s, as := r.agree()
	if s.StageRefuse[proxy.StageRate] != 0 || as.Gate.On || as.Gate.States.Peak != 0 {
		t.Fatalf("off gate: refused %d, %+v", s.StageRefuse[proxy.StageRate], as.Gate)
	}
}

type exitPath struct {
	run     func(r *coreRig)
	premise func(s proxy.Snapshot, as admission.Snapshot) bool
}

func exitPaths() map[string]exitPath {
	return map[string]exitPath{
		"shed-by-the-rule": {func(r *coreRig) {
			r.lease(10, 0, "SELECT 1")
			r.login(11, 0)
			r.q(11, "SELECT 2")
			r.login(12, 0)
			r.q(12, "SELECT 3")
			r.tick(20 * time.Second)
		}, func(_ proxy.Snapshot, as admission.Snapshot) bool { return as.Shed[admission.ReasonRule] > 0 }},
		"cancel-while-queued": {func(r *coreRig) {
			r.lease(10, 0, "SELECT 1")
			r.login(11, 0)
			r.q(11, "SELECT 2")
			r.run(r.cancelFrom(30, r.clientKey(11)))
		}, func(s proxy.Snapshot, as admission.Snapshot) bool {
			return as.Removed > 0 && as.ShedTotal() == 0 && s.CancelsQueued > 0
		}},
		"gone-while-queued": {func(r *coreRig) {
			r.lease(10, 0, "SELECT 1")
			r.login(11, 0)
			r.q(11, "SELECT 2")
			r.run(r.ev(proxy.EvClientClosed, 11, nil, 0))
		}, func(_ proxy.Snapshot, as admission.Snapshot) bool { return as.Removed > 0 && as.ShedTotal() == 0 }},
		"breaker-flush": {func(r *coreRig) {
			id := r.lease(10, 0, "SELECT 1")
			r.login(11, 0)
			r.q(11, "SELECT 2")
			r.run(r.ev(proxy.EvDBClosed, id, nil, 0))
			for range 40 {
				if r.e.Snapshot().BreakerFlushed > 0 {
					return
				}
				for _, d := range r.dbs {
					r.run(r.ev(proxy.EvDBDialFailed, d, nil, 0))
				}
				r.tick(5 * time.Millisecond)
			}
		}, func(s proxy.Snapshot, as admission.Snapshot) bool {
			return s.BreakerFlushed > 0 && as.Shed[admission.ReasonBreaker] > 0 && as.Shed[admission.ReasonRule] == 0
		}},
		"lease-ended-by-its-client": {func(r *coreRig) {
			id := r.lease(10, 0, "BEGIN")
			r.db(id, complete("BEGIN", 'T'))
			r.run(r.ev(proxy.EvClientClosed, 10, nil, 0))
		}, func(s proxy.Snapshot, _ admission.Snapshot) bool {
			return s.LeasesEnded == 1 && s.LeasesEndedReset == 0
		}},
		"gate-refusal": {func(r *coreRig) {
			for i := range 6 {
				r.login(proxy.ConnID(10+i), 0)
				r.q(proxy.ConnID(10+i), "SELECT 1")
			}
		}, func(s proxy.Snapshot, as admission.Snapshot) bool {
			return as.Gate.RefusedTotal() > 0 && s.StageRefuse[proxy.StageRate] == as.Gate.RefusedTotal()
		}},
	}
}

// TestLimitAndGateConserveOnEveryExitPath proves statement, gate, and shutdown
// conservation and Quiesce pass across every request exit path.
func TestLimitAndGateConserveOnEveryExitPath(t *testing.T) {
	for name, path := range exitPaths() {
		t.Run(name, func(t *testing.T) {
			r := limitRig(t, 1, func(c *proxy.Config) {
				c.Admission = admission.Config{Rule: admission.RuleTimeout, LIFO: admission.LIFOOff}
				c.Rate = admission.GateConfig{Rate: 1000, Burst: 4}
				c.Pool = &pool.Config{RatePerSec: 1000, NoJitter: true, BreakerFailures: 2}
			})
			path.run(r)
			if s, as := r.agree(); !path.premise(s, as) {
				t.Fatalf("premise: the exit %s did not occur: engine %+v, admission shed %v removed %d, gate %+v", name, s, as.Shed, as.Removed, as.Gate)
			}
			r.run(r.e.Shutdown(r.now, nil))
			s, as := r.e.Snapshot(), r.e.AdmissionSnapshot()
			if err := r.e.Invariants(); err != nil {
				t.Fatal(err)
			}
			if err := r.e.Quiesce(); err != nil {
				t.Fatal(err)
			}
			if as.Limit.Outstanding != 0 || as.Limit.Sent != as.Limit.SamplesUnder+as.Limit.SamplesOver+as.Limit.Timeouts+as.Limit.ConnLost+
				as.Limit.NotSignal[0]+as.Limit.NotSignal[1]+as.Limit.NotSignal[2] {
				t.Fatalf("%s: %+v", name, as.Limit)
			}
			if as.Gate.States.Value != 0 {
				t.Fatalf("%s: %d gate states after shutdown", name, as.Gate.States.Value)
			}
			if as.Gate.RefusedTotal() != s.StageRefuse[proxy.StageRate] || as.Gate.Arrivals != as.Gate.Allows+as.Gate.RefusedTotal() {
				t.Fatalf("%s: gate %+v, stage refused %d", name, as.Gate, s.StageRefuse[proxy.StageRate])
			}
		})
	}
}

// TestCanaryLimitFedQueueWaitIsCaughtByItsSignalSource proves a fast statement
// after a long queue wait counts as under threshold, while PlantLimitFeedsQueueWait
// misclassifies it as slow.
func TestCanaryLimitFedQueueWaitIsCaughtByItsSignalSource(t *testing.T) {
	for name, plant := range map[string]proxy.Plant{"round-trip": 0, "planted-queue-wait": proxy.PlantLimitFeedsQueueWait} {
		t.Run(name, func(t *testing.T) {
			r := limitRig(t, 2, func(c *proxy.Config) { c.Plant |= plant })
			first := r.lease(10, 0, "BEGIN")
			second := r.lease(11, 0, "BEGIN")
			r.db(first, complete("BEGIN", 'T'))
			r.db(second, complete("BEGIN", 'T'))
			r.login(12, 1)
			r.q(12, "SELECT 1")
			r.now += proxy.Instant(4 * limitThreshold)
			r.q(10, "COMMIT")
			r.db(first, complete("COMMIT", 'I'))
			a := r.db(first, complete("DISCARD ALL", 'I'))
			if !bytes.HasSuffix(written(a, proxy.ActDBWrite, first), query("SELECT 1")) {
				t.Fatal("premise: the queued request was not lent")
			}
			before := limitOf(r.e)
			r.db(first, complete("SELECT 1", 'I'))
			s := limitOf(r.e)
			if plant == 0 && (s.SamplesUnder != before.SamplesUnder+1 || s.DecreasesTotal() != before.DecreasesTotal()) {
				t.Fatalf("a fast statement after a long queue wait counted as slow: %+v", s)
			}
			if plant != 0 && s.SamplesOver != before.SamplesOver+1 {
				t.Fatalf("planted: queue wait was not the signal: %+v", s)
			}
		})
	}
}

// TestLimitThresholdDefaultNestsBelowAShortStatementDeadline proves omitted
// limit.threshold defaults to min(DefaultLimitThreshold, timeouts.statement/2),
// matches TimeoutRows, and rejects explicit values at or above Statement.
func TestLimitThresholdDefaultNestsBelowAShortStatementDeadline(t *testing.T) {
	c := proxy.Config{Timeouts: proxy.Timeouts{Statement: 100 * time.Millisecond, CheckTimeout: 50 * time.Millisecond}}.WithDefaults()
	if c.Timeouts.LimitThreshold != 50*time.Millisecond || c.Validate() != nil {
		t.Fatalf("threshold %v: %v", c.Timeouts.LimitThreshold, c.Validate())
	}
	if d := (proxy.Config{}).WithDefaults().Timeouts.LimitThreshold; d != proxy.DefaultLimitThreshold {
		t.Fatalf("default threshold %v", d)
	}
	for _, st := range []time.Duration{40 * time.Millisecond, 200 * time.Millisecond, time.Second} {
		got := proxy.Config{Timeouts: proxy.Timeouts{Statement: st, CheckTimeout: 10 * time.Millisecond}}.WithDefaults().Timeouts.LimitThreshold
		if want := min(proxy.DefaultLimitThreshold, st/2); got != want {
			t.Fatalf("statement %v: default threshold %v, want min(%v, statement / 2) = %v", st, got, proxy.DefaultLimitThreshold, want)
		}
	}
	rule := "defaults to min(" + proxy.DefaultLimitThreshold.String() + ", timeouts.statement / 2)"
	stated := false
	for _, row := range proxy.TimeoutRows(proxy.Config{}.WithDefaults().Timeouts) {
		stated = stated || (row.Key == "limit.threshold" && strings.Contains(row.Ends, rule))
	}
	if !stated {
		t.Fatalf("the timeout budget's limit.threshold row does not state %q", rule)
	}
	c = proxy.Config{Timeouts: proxy.Timeouts{Statement: 100 * time.Millisecond, CheckTimeout: 50 * time.Millisecond, LimitThreshold: 100 * time.Millisecond}}.WithDefaults()
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "limit.threshold") {
		t.Fatalf("an explicit threshold at the statement deadline: %v", err)
	}
}

// TestLimitRestartsWhereItIsAfterABreakerOpenAndCloseAndRisesOnePerCompletion
// proves the limit stays frozen while the pool breaker is open and climbs +1 per
// fast completion from its prior value once a half-open trial closes the breaker.
func TestLimitRestartsWhereItIsAfterABreakerOpenAndCloseAndRisesOnePerCompletion(t *testing.T) {
	r := limitRig(t, 4, func(c *proxy.Config) {
		c.Pool = &pool.Config{RatePerSec: 1000, NoJitter: true, BreakerFailures: 2}
		c.QueueCap = 16
	})
	var ids []proxy.ConnID
	for i := range 4 {
		ids = append(ids, r.lease(proxy.ConnID(10+i), i%3, "SELECT 1"))
	}
	for _, id := range ids {
		r.now += proxy.Instant(2 * time.Millisecond)
		r.run(r.ev(proxy.EvDBClosed, id, nil, 0))
	}
	before := limitOf(r.e)
	if before.Limit != 1 || before.Decreases[admission.CauseConnection] != 3 {
		t.Fatalf("premise: four lost statements left the limit at %d with decreases %v", before.Limit, before.Decreases)
	}
	r.login(20, 0)
	r.q(20, "SELECT 2")
	for i := 0; i < 8 && r.pool().Breaker != int64(pool.BreakerOpen); i++ {
		r.run(r.ev(proxy.EvDBDialFailed, r.dbs[len(r.dbs)-1], nil, 0))
		r.tick(time.Millisecond)
	}
	if r.pool().Breaker != int64(pool.BreakerOpen) {
		t.Fatalf("premise: the breaker did not open, state %d", r.pool().Breaker)
	}
	r.tick(pool.DefaultBreakerOpenFor / 2)
	if s := limitOf(r.e); s.Limit != before.Limit || s.Sent != before.Sent {
		t.Fatalf("the limit moved while the breaker was open: %+v", s)
	}
	r.tick(pool.DefaultBreakerOpenFor)
	r.login(21, 1)
	r.q(21, "SELECT 1")
	trial := r.dbs[len(r.dbs)-1]
	a := r.open(trial)
	if !bytes.HasSuffix(written(a, proxy.ActDBWrite, trial), query("SELECT 1")) || r.pool().Breaker != int64(pool.BreakerClosed) || r.pool().BreakerTrials != 1 {
		t.Fatalf("premise: the half-open trial did not close the breaker: wrote %q, state %d, trials %d", written(a, proxy.ActDBWrite, trial),
			r.pool().Breaker, r.pool().BreakerTrials)
	}
	if l := limitOf(r.e).Limit; l != before.Limit {
		t.Fatalf("after the breaker closed the limit is %d, it was %d", l, before.Limit)
	}
	for i := range 3 {
		r.login(proxy.ConnID(30+i), i%3)
		r.q(proxy.ConnID(30+i), "SELECT 1")
	}
	opened := map[proxy.ConnID]bool{trial: true}
	completions, last := int64(0), before.Limit
	for step := 0; step < 200 && limitOf(r.e).Limit < 4; step++ {
		r.tick(time.Millisecond)
		for _, id := range r.dbs {
			if !opened[id] {
				opened[id] = true
				r.open(id)
			}
		}
		for _, id := range r.dbs {
			c, ok := r.e.LentTo(id)
			if !ok {
				continue
			}
			r.db(id, complete("SELECT 1", 'I'))
			completions++
			if l := limitOf(r.e).Limit; l > last+1 || l < last {
				t.Fatalf("completion %d moved the limit from %d to %d", completions, last, l)
			}
			last = limitOf(r.e).Limit
			r.db(id, complete("DISCARD ALL", 'I'))
			r.q(c, "SELECT 1")
		}
	}
	s := limitOf(r.e)
	if s.Limit != 4 || s.Increases != before.Increases+3 || s.DecreasesTotal() != before.DecreasesTotal() || completions < 3 {
		t.Fatalf("after %d completions the limit is %d (increases %d -> %d, decreases %d -> %d), want 4 by one per completion", completions, s.Limit,
			before.Increases, s.Increases, before.DecreasesTotal(), s.DecreasesTotal())
	}
	r.agree()
}

// TestLimitTimeAtFloorCountsQuietTimeAndShutdownWithNoStatements proves
// TimeAtFloor accrues across idle timer ticks and Shutdown with no statements.
func TestLimitTimeAtFloorCountsQuietTimeAndShutdownWithNoStatements(t *testing.T) {
	r := limitRig(t, 2, nil)
	id := r.lease(10, 0, "SELECT 1")
	r.now += proxy.Instant(limitThreshold + time.Millisecond)
	r.db(id, complete("SELECT 1", 'I'))
	r.db(id, complete("DISCARD ALL", 'I'))
	s := limitOf(r.e)
	if !s.AtFloor || s.TimeAtFloor != 0 {
		t.Fatalf("premise: the slow statement did not put the limit at its floor: %+v", s)
	}
	floorAt := r.now
	for range 5 {
		r.tick(time.Second)
	}
	if got, want := limitOf(r.e).TimeAtFloor, int64(r.now-floorAt); got != want {
		t.Fatalf("after a quiet period of %v the time at floor is %d, want %d", time.Duration(r.now-floorAt), got, want)
	}
	r.now += proxy.Instant(3 * time.Second)
	r.run(r.e.Shutdown(r.now, nil))
	if got, want := limitOf(r.e).TimeAtFloor, int64(r.now-floorAt); got != want {
		t.Fatalf("after shutdown the time at floor is %d, want %d", got, want)
	}
}
