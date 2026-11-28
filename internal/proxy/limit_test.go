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

func TestLimitEngineInvariantsCatchALimitSetBehindTheAdaptiveState(t *testing.T) {
	r := limitRig(t, 3, nil)
	ok := r.e.Admission().SetLimit(r.now, 2)
	err := r.e.Invariants()
	if !ok || err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("a limit set behind the adaptive state passed Engine.Invariants: %v", err)
	}
}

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

func TestLimitAndGateConserveOnEveryExitPath(t *testing.T) {
	paths := map[string]func(r *coreRig){
		"shed-by-the-rule": func(r *coreRig) {
			r.lease(10, 0, "SELECT 1")
			r.login(11, 0)
			r.q(11, "SELECT 2")
			r.login(12, 0)
			r.q(12, "SELECT 3")
			r.tick(20 * time.Second)
		},
		"cancel-while-queued": func(r *coreRig) {
			r.lease(10, 0, "SELECT 1")
			r.login(11, 0)
			r.q(11, "SELECT 2")
			r.run(r.cancelFrom(30, r.clientKey(11)))
		},
		"gone-while-queued": func(r *coreRig) {
			r.lease(10, 0, "SELECT 1")
			r.login(11, 0)
			r.q(11, "SELECT 2")
			r.run(r.ev(proxy.EvClientClosed, 11, nil, 0))
		},
		"breaker-flush": func(r *coreRig) {
			id := r.lease(10, 0, "SELECT 1")
			r.login(11, 0)
			r.q(11, "SELECT 2")
			r.run(r.ev(proxy.EvDBClosed, id, nil, 0))
			for range 6 {
				for _, d := range r.dbs {
					r.run(r.ev(proxy.EvDBDialFailed, d, nil, 0))
				}
				r.tick(200 * time.Millisecond)
			}
		},
		"lease-ended-by-its-client": func(r *coreRig) {
			id := r.lease(10, 0, "BEGIN")
			r.db(id, complete("BEGIN", 'T'))
			r.run(r.ev(proxy.EvClientClosed, 10, nil, 0))
		},
		"gate-refusal": func(r *coreRig) {
			for i := range 6 {
				r.login(proxy.ConnID(10+i), 0)
				r.q(proxy.ConnID(10+i), "SELECT 1")
			}
		},
	}
	for name, path := range paths {
		t.Run(name, func(t *testing.T) {
			r := limitRig(t, 1, func(c *proxy.Config) {
				c.Admission = admission.Config{Rule: admission.RuleTimeout, LIFO: admission.LIFOOff}
				c.Rate = admission.GateConfig{Rate: 1000, Burst: 4}
				c.Pool = &pool.Config{RatePerSec: 1000, NoJitter: true, BreakerFailures: 2}
			})
			path(r)
			r.agree()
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
			if name == "gate-refusal" && as.Gate.RefusedTotal() == 0 {
				t.Fatal("premise: no refusal")
			}
		})
	}
}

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

func TestLimitThresholdDefaultNestsBelowAShortStatementDeadline(t *testing.T) {
	c := proxy.Config{Timeouts: proxy.Timeouts{Statement: 100 * time.Millisecond, CheckTimeout: 50 * time.Millisecond}}.WithDefaults()
	if c.Timeouts.LimitThreshold != 50*time.Millisecond || c.Validate() != nil {
		t.Fatalf("threshold %v: %v", c.Timeouts.LimitThreshold, c.Validate())
	}
	if d := (proxy.Config{}).WithDefaults().Timeouts.LimitThreshold; d != proxy.DefaultLimitThreshold {
		t.Fatalf("default threshold %v", d)
	}
	c = proxy.Config{Timeouts: proxy.Timeouts{Statement: 100 * time.Millisecond, CheckTimeout: 50 * time.Millisecond, LimitThreshold: 100 * time.Millisecond}}.WithDefaults()
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "limit.threshold") {
		t.Fatalf("an explicit threshold at the statement deadline: %v", err)
	}
}
