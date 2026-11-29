package proxy_test

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/coalesce"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
)

type limitJoin struct {
	*coreRig
	reads   []proxy.ConnID
	unacked map[proxy.ConnID]int
	got     map[proxy.ConnID][]byte
	breaker *switchBreaker
}

func limitJoinRig(t *testing.T, conns int, join coalesce.JoinMode, edit func(*proxy.Config)) *limitJoin {
	t.Helper()
	b := &switchBreaker{}
	r := fairRig(t, conns, func(c *proxy.Config) {
		coalesceOn(join)(c)
		adaptiveOn(c)
		retryOn(c)
		c.Pool.BreakerFailures = 1000
		c.Seams.Breaker = b
		if edit != nil {
			edit(c)
		}
	})
	return &limitJoin{coreRig: r, unacked: map[proxy.ConnID]int{}, got: map[proxy.ConnID][]byte{}, breaker: b}
}

func (r *limitJoin) step(k proxy.EventKind, id proxy.ConnID, b []byte, n int) []proxy.Action {
	r.t.Helper()
	return r.auto(r.ev(k, id, b, n))
}

func (r *limitJoin) auto(a []proxy.Action) []proxy.Action {
	r.t.Helper()
	all := a
	for _, x := range a {
		switch x.Kind {
		case proxy.ActClientWrite:
			r.got[x.Conn] = append(r.got[x.Conn], x.Data...)
			all = append(all, r.step(proxy.EvClientWrote, x.Conn, nil, len(x.Data))...)
		case proxy.ActDBOpen:
			r.dbs = append(r.dbs, x.Conn)
			all = append(all, r.step(proxy.EvDBOpened, x.Conn, nil, 0)...)
			all = append(all, r.step(proxy.EvDBData, x.Conn, pgwire.AppendReadyForQuery(pgwire.AppendAuthentication(nil, 0, nil), 'I'), 0)...)
		case proxy.ActDBCancel:
			r.cancels = append(r.cancels, x.Conn)
		case proxy.ActDBWrite:
			all = append(all, r.dbWrite(x)...)
		}
	}
	return all
}

func (r *limitJoin) dbWrite(x proxy.Action) []proxy.Action {
	r.t.Helper()
	if bytes.Contains(x.Data, query(sharedRead)) || bytes.Contains(x.Data, query(insertSQL)) {
		r.unacked[x.Conn] += len(x.Data)
		if bytes.Contains(x.Data, query(sharedRead)) {
			r.reads = append(r.reads, x.Conn)
		}
		return nil
	}
	a := r.step(proxy.EvDBWrote, x.Conn, nil, len(x.Data))
	for _, c := range []struct {
		sql   string
		reply []byte
	}{{"DISCARD ALL", complete("DISCARD ALL", 'I')}, {"", emptyReply()}, {"ROLLBACK", complete("ROLLBACK", 'I')}} {
		if bytes.HasSuffix(x.Data, query(c.sql)) {
			a = append(a, r.step(proxy.EvDBData, x.Conn, c.reply, 0)...)
		}
	}
	return a
}

func (r *limitJoin) ack(id proxy.ConnID) {
	r.t.Helper()
	if n := r.unacked[id]; n > 0 {
		delete(r.unacked, id)
		r.step(proxy.EvDBWrote, id, nil, n)
	}
}

func (r *limitJoin) send(client proxy.ConnID, tenant int, sql string) []proxy.Action {
	r.t.Helper()
	r.login(client, tenant)
	return r.step(proxy.EvClientData, client, query(sql), 0)
}

func (r *limitJoin) takeRead() proxy.ConnID {
	r.t.Helper()
	if len(r.reads) == 0 {
		r.t.Fatal("no shared read on the database")
	}
	id := r.reads[0]
	r.reads = r.reads[1:]
	return id
}

func (r *limitJoin) reply(id proxy.ConnID, b []byte) []proxy.Action {
	r.t.Helper()
	r.ack(id)
	return r.step(proxy.EvDBData, id, b, 0)
}

func (r *limitJoin) close(client proxy.ConnID) []proxy.Action {
	r.t.Helper()
	return r.step(proxy.EvClientClosed, client, nil, 0)
}

func (r *limitJoin) wait(d time.Duration) []proxy.Action {
	r.t.Helper()
	r.now += proxy.Instant(d)
	return r.step(proxy.EvTimer, 0, nil, 0)
}

func (r *limitJoin) refuse(id proxy.ConnID) []proxy.Action {
	r.t.Helper()
	delete(r.unacked, id)
	r.forgetRead(id)
	a := r.step(proxy.EvDBWriteRefused, id, nil, 0)
	return append(a, r.step(proxy.EvDBClosed, id, nil, 0)...)
}

func (r *limitJoin) lose(id proxy.ConnID) []proxy.Action {
	r.t.Helper()
	r.ack(id)
	r.forgetRead(id)
	return r.step(proxy.EvDBClosed, id, nil, 0)
}

func (r *limitJoin) forgetRead(id proxy.ConnID) {
	for i, c := range r.reads {
		if c == id {
			r.reads = append(r.reads[:i:i], r.reads[i+1:]...)
			return
		}
	}
}

func (r *limitJoin) drain() {
	r.t.Helper()
	for range 50 {
		for len(r.reads) > 0 {
			r.reply(r.takeRead(), readReply("v"))
		}
		for len(r.cancels) > 0 {
			id := r.cancels[0]
			r.cancels = r.cancels[1:]
			r.step(proxy.EvDBCancelDone, id, nil, 0)
		}
		r.wait(10 * time.Millisecond)
		if s := r.e.Snapshot(); s.InFlight.Value == 0 && s.Queued.Value == 0 && s.Coalesced.Value == 0 && len(r.reads) == 0 {
			return
		}
	}
	r.t.Fatalf("never drained: %+v", r.e.Snapshot().InFlight)
}

func (r *limitJoin) answered(clients ...proxy.ConnID) {
	r.t.Helper()
	for _, c := range clients {
		if n := bytes.Count(r.got[c], readyIdle); n != 1 {
			r.t.Fatalf("client %d got %d replies: %q", c, n, r.got[c])
		}
	}
}

func notSignals(l admission.LimitSnapshot) int64 {
	var n int64
	for _, v := range l.NotSignal {
		n += v
	}
	return n
}

func limitEnds(l admission.LimitSnapshot) int64 {
	return l.SamplesUnder + l.SamplesOver + l.Timeouts + l.ConnLost + notSignals(l)
}

func (r *coreRig) limitBooks() admission.LimitSnapshot {
	r.t.Helper()
	s, as := r.agree()
	l := as.Limit
	if !l.On {
		r.t.Fatal("the adaptive limit is off")
	}
	if fw := s.StagePassed[proxy.StageForward]; l.Sent != fw {
		r.t.Fatalf("the limit was told of %d statements, the engine forwarded %d", l.Sent, fw)
	}
	if l.Sent != limitEnds(l)+l.Outstanding || l.Outstanding != s.InFlight.Value {
		r.t.Fatalf("limit accounting: %d sent, %d ended, %d outstanding, %d in flight", l.Sent, limitEnds(l), l.Outstanding, s.InFlight.Value)
	}
	if l.Limit < l.Floor || l.Limit > l.Ceiling {
		r.t.Fatalf("limit %d outside [%d, %d]", l.Limit, l.Floor, l.Ceiling)
	}
	if rs, ok := r.e.RetrySnapshot(); ok && (l.Sent < rs.Attempts || l.Sent-rs.Attempts > s.RetryAsked) {
		r.t.Fatalf("the limit counted %d statements, the retry policy %d first attempts and %d retries", l.Sent, rs.Attempts, s.RetryAsked)
	}
	return l
}

func limitDelta(a, b admission.LimitSnapshot) admission.LimitSnapshot {
	d := admission.LimitSnapshot{Sent: b.Sent - a.Sent, SamplesUnder: b.SamplesUnder - a.SamplesUnder, SamplesOver: b.SamplesOver - a.SamplesOver,
		Timeouts: b.Timeouts - a.Timeouts, ConnLost: b.ConnLost - a.ConnLost, Increases: b.Increases - a.Increases}
	for i := range d.NotSignal {
		d.NotSignal[i] = b.NotSignal[i] - a.NotSignal[i]
	}
	for i := range d.Decreases {
		d.Decreases[i] = b.Decreases[i] - a.Decreases[i]
	}
	for i := range d.Held {
		d.Held[i] = b.Held[i] - a.Held[i]
	}
	return d
}

// TestJoinLimitOneFlightIsOneStatementAndItsFollowersAreNotInFlight proves a
// shared read counts as one statement and one in-flight lease for the adaptive
// limit regardless of follower count.
func TestJoinLimitOneFlightIsOneStatementAndItsFollowersAreNotInFlight(t *testing.T) {
	for _, join := range joinModes {
		r := limitJoinRig(t, 8, join, nil)
		lowerTo(t, r.coreRig, 100, 4)
		before := r.limitBooks()
		r.send(20, 0, sharedRead)
		on := r.takeRead()
		for i, c := range []proxy.ConnID{21, 22, 23, 24, 25} {
			r.send(c, i%3, sharedRead)
		}
		if len(r.reads) != 0 {
			t.Fatalf("%v: a follower's read reached the database on %v", join, r.reads)
		}
		mid := r.limitBooks()
		if d := limitDelta(before, mid); d.Sent != 1 || mid.Outstanding != 1 || r.inFlight() != 1 {
			t.Fatalf("%v: six waiters on the database: %d statements, %d outstanding, %d leases", join, d.Sent, mid.Outstanding, r.inFlight())
		}
		r.reply(on, readReply("v"))
		after := r.limitBooks()
		d := limitDelta(before, after)
		if d.SamplesUnder != 1 || d.Increases != 0 || d.Held[admission.LimitHeldInFlight] != 1 || after.Limit != 4 {
			t.Fatalf("%v: the flight's reply: %d samples, %d increases, held{in-flight} %d, limit %d; followers counted as in flight",
				join, d.SamplesUnder, d.Increases, d.Held[admission.LimitHeldInFlight], after.Limit)
		}
		r.drain()
		end := r.limitBooks()
		if d := limitDelta(before, end); d.Sent != d.SamplesUnder || (join == coalesce.JoinRelaxed && d.Sent != 1) || (join == coalesce.JoinStrict && d.Sent != 2) {
			t.Fatalf("%v: %d statements, %d samples", join, d.Sent, d.SamplesUnder)
		}
		r.answered(20, 21, 22, 23, 24, 25)
	}
}

type flightExit struct {
	name  string
	modes []coalesce.JoinMode
	edit  func(*proxy.Config)
	end   func(r *limitJoin, on proxy.ConnID)
	want  func(d admission.LimitSnapshot) int64
}

var relaxedOnly = []coalesce.JoinMode{coalesce.JoinRelaxed}

var strictOnly = []coalesce.JoinMode{coalesce.JoinStrict}

func flightExits() []flightExit {
	slow := proxy.Instant(limitThreshold + time.Millisecond)
	return []flightExit{
		{"shared-reply", joinModes, nil, func(r *limitJoin, on proxy.ConnID) { r.reply(on, readReply("v")) },
			func(d admission.LimitSnapshot) int64 { return d.SamplesUnder }},
		{"slow-shared-reply", joinModes, nil, func(r *limitJoin, on proxy.ConnID) { r.now += slow; r.reply(on, readReply("v")) },
			func(d admission.LimitSnapshot) int64 { return d.SamplesOver }},
		{"slow-shared-error", joinModes, nil, func(r *limitJoin, on proxy.ConnID) { r.now += slow; r.reply(on, errorReply) },
			func(d admission.LimitSnapshot) int64 { return d.NotSignal[admission.NotSignalErrorReply] }},
		{"flight-deadline", joinModes, func(c *proxy.Config) { c.Coalesce.Deadline = coalesce.Instant(joinStatement / 2) },
			func(r *limitJoin, on proxy.ConnID) { r.wait(joinStatement / 2) },
			func(d admission.LimitSnapshot) int64 { return d.Timeouts }},
		{"statement-deadline-of-a-live-flight", joinModes, func(c *proxy.Config) { c.Coalesce.Deadline = coalesce.Instant(2 * joinStatement) },
			func(r *limitJoin, on proxy.ConnID) { r.wait(joinStatement) },
			func(d admission.LimitSnapshot) int64 { return d.Timeouts }},
		{"last-waiter-leaves", joinModes, nil, func(r *limitJoin, on proxy.ConnID) {
			r.close(21)
			r.close(22)
			r.close(20)
		}, func(d admission.LimitSnapshot) int64 { return d.NotSignal[admission.NotSignalClient] }},
		{"handoff-then-reply", relaxedOnly, nil, func(r *limitJoin, on proxy.ConnID) {
			r.close(20)
			if r.e.Snapshot().CoalesceHandoffs != 1 {
				r.t.Fatal("premise: no handoff")
			}
			r.reply(on, readReply("v"))
		}, func(d admission.LimitSnapshot) int64 { return d.SamplesUnder }},
		{"slow-across-the-handoff", relaxedOnly, nil, func(r *limitJoin, on proxy.ConnID) {
			r.now += proxy.Instant(limitThreshold - 10*time.Millisecond)
			r.close(20)
			if r.e.Snapshot().CoalesceHandoffs != 1 {
				r.t.Fatal("premise: no handoff")
			}
			r.now += proxy.Instant(15 * time.Millisecond)
			r.reply(on, readReply("v"))
		}, func(d admission.LimitSnapshot) int64 { return d.SamplesOver }},
		{"handoff-twice-then-leave", relaxedOnly, nil, func(r *limitJoin, on proxy.ConnID) {
			r.close(20)
			r.close(22)
			r.close(21)
		}, func(d admission.LimitSnapshot) int64 { return d.NotSignal[admission.NotSignalClient] }},
		{"zero-byte-refusal-retried-for-the-flight", joinModes, nil, func(r *limitJoin, on proxy.ConnID) {
			r.refuse(on)
			if r.e.Snapshot().RetryAsked != 1 {
				r.t.Fatal("premise: the flight was not retried")
			}
		}, func(d admission.LimitSnapshot) int64 { return d.ConnLost }},
		{"connection-lost-after-the-write", joinModes, nil, func(r *limitJoin, on proxy.ConnID) { r.lose(on) },
			func(d admission.LimitSnapshot) int64 { return d.ConnLost }},
		{"promotion-refused-at-an-open-breaker", strictOnly, nil, func(r *limitJoin, on proxy.ConnID) {
			r.breaker.open = true
			r.reply(on, readReply("v"))
			r.breaker.open = false
			if r.e.Snapshot().CoalescePromotedRefused != 1 {
				r.t.Fatal("premise: the held flight was not refused at its promotion")
			}
		}, func(d admission.LimitSnapshot) int64 { return d.SamplesUnder }},
	}
}

// TestJoinLimitEveryFlightExitEndsItsOneStatementInExactlyOneOutcome proves
// every coalesced flight exit (reply, slow error, flight/statement deadline,
// last-waiter leave, handoff, slow-across-handoff, refusal, connection loss,
// and refused promotion) reports exactly one matching outcome to Limit.
func TestJoinLimitEveryFlightExitEndsItsOneStatementInExactlyOneOutcome(t *testing.T) {
	for _, x := range flightExits() {
		for _, join := range x.modes {
			t.Run(fmt.Sprintf("%s/%v", x.name, join), func(t *testing.T) {
				r := limitJoinRig(t, 4, join, x.edit)
				before := r.limitBooks()
				r.send(20, 0, sharedRead)
				on := r.takeRead()
				r.now += proxy.Instant(time.Millisecond)
				r.send(21, 1, sharedRead)
				r.send(22, 2, sharedRead)
				if s := r.e.Snapshot(); s.Coalesced.Value == 0 || len(r.reads) != 0 {
					t.Fatalf("premise: coalesced %d, reads %v", s.Coalesced.Value, r.reads)
				}
				x.end(r, on)
				exit := limitDelta(before, r.limitBooks())
				if x.want(exit) != 1 || limitEnds(exit) != 1 || exit.Sent < 1 {
					t.Fatalf("the flight's one statement: %d sent, %d outcomes, %d of the named one: %+v", exit.Sent, limitEnds(exit), x.want(exit), exit)
				}
				r.drain()
				end := limitDelta(before, r.limitBooks())
				if end.Sent != limitEnds(end) || x.want(end) < 1 {
					t.Fatalf("after the drain: %d sent, %d outcomes", end.Sent, limitEnds(end))
				}
			})
		}
	}
}

// TestJoinLimitAZeroByteRefusalIsAConnectionDecreaseAndItsRetryASecondStatement
// proves a zero-byte write refusal lowers the limit with CauseConnection and
// its granted retry is accounted as a second forwarded statement.
func TestJoinLimitAZeroByteRefusalIsAConnectionDecreaseAndItsRetryASecondStatement(t *testing.T) {
	r := limitJoinRig(t, 4, coalesce.JoinStrict, nil)
	id := r.idleConn(10)
	r.now += proxy.Instant(2 * time.Millisecond)
	before := r.limitBooks()
	r.send(11, 1, insertSQL)
	a := r.refuse(id)
	mid := limitDelta(before, r.limitBooks())
	if mid.ConnLost != 1 || mid.Decreases[admission.CauseConnection] != 1 || mid.Sent != 2 || r.e.Snapshot().RetryAsked != 1 {
		t.Fatalf("refusal: %d lost, %d connection decreases, %d sent, %d retries", mid.ConnLost, mid.Decreases[admission.CauseConnection], mid.Sent, r.e.Snapshot().RetryAsked)
	}
	on, ok := retryForwardedOn(a)
	if !ok {
		t.Fatal("the retry was not forwarded")
	}
	r.reply(on, complete("INSERT 0 1", 'I'))
	end := limitDelta(before, r.limitBooks())
	if end.Sent != 2 || end.ConnLost != 1 || end.SamplesUnder != 1 || limitEnds(end) != 2 {
		t.Fatalf("a refused statement and its retry: %+v", end)
	}
	r.answered(11)
}

// TestJoinLimitARetryStormMovesTheLimitAtMostOncePerIntervalAndNeverBelowItsFloor
// proves repeated zero-byte refusals and retries respect MinInterval and Floor
// while counting every refusal as a connection outcome.
func TestJoinLimitARetryStormMovesTheLimitAtMostOncePerIntervalAndNeverBelowItsFloor(t *testing.T) {
	for _, interval := range []time.Duration{100 * time.Millisecond, time.Millisecond} {
		r := limitJoinRig(t, 8, coalesce.JoinStrict, func(c *proxy.Config) {
			c.Limit.Floor = 2
			c.Limit.MinInterval = admission.Time(interval)
		})
		start := r.now
		before := r.limitBooks()
		refusals := int64(0)
		for i := range 60 {
			r.send(proxy.ConnID(100+i), i%3, insertSQL)
			for len(r.unacked) > 0 {
				for _, id := range sortedKeys(r.unacked) {
					r.refuse(id)
					refusals++
				}
			}
			r.wait(5 * time.Millisecond)
		}
		end := r.limitBooks()
		d := limitDelta(before, end)
		elapsed := r.now - start
		most := int64(elapsed/proxy.Instant(interval)) + 1
		if d.ConnLost != refusals || d.Decreases[admission.CauseConnection] > most || d.Decreases[admission.CauseConnection] == 0 {
			t.Fatalf("interval %v: %d refusals, %d losses, %d connection decreases (at most %d)", interval, refusals, d.ConnLost, d.Decreases[admission.CauseConnection], most)
		}
		if r.e.Snapshot().RetryAsked == 0 || r.e.Snapshot().RetryEnds[proxy.RetryEndFailed] == 0 {
			t.Fatalf("interval %v: premise: %d retries, %d refusals, ends %v pending %d queued %d dials %d", interval, r.e.Snapshot().RetryAsked, refusals, r.e.Snapshot().RetryEnds, r.e.Snapshot().RetryPending.Value, r.e.Snapshot().Queued.Value, len(r.dbs))
		}
		if interval == time.Millisecond && (end.Limit != end.Floor || d.Held[admission.LimitHeldFloor] == 0) {
			t.Fatalf("a storm at a 1ms interval: limit %d (floor %d), held at the floor %d", end.Limit, end.Floor, d.Held[admission.LimitHeldFloor])
		}
		if interval != time.Millisecond && d.Held[admission.LimitHeldInterval] == 0 {
			t.Fatalf("interval %v: no loss was held by the interval", interval)
		}
	}
}

type loweredWait struct {
	*limitJoin
	fair       *admission.Queues
	tx, txConn proxy.ConnID
	other      proxy.ConnID
	dials      int
}

func loweredLimitWithOneLeaseInFlight(t *testing.T, edit func(*proxy.Config)) *loweredWait {
	t.Helper()
	return loweredLimit(t, 1, 2, edit)
}

func loweredLimit(t *testing.T, txs int, to int64, edit func(*proxy.Config)) *loweredWait {
	t.Helper()
	var q *admission.Queues
	r := limitJoinRig(t, 4, coalesce.JoinStrict, func(c *proxy.Config) {
		if edit != nil {
			edit(c)
		}
		q = seamFair(t, c)
	})
	w := &loweredWait{limitJoin: r, fair: q, tx: 10}
	w.txConn = r.heldTx(w.tx, 0)
	if txs > 1 {
		w.other = r.heldTx(12, 1)
	}
	lowerTo(t, r.coreRig, 100, to)
	r.now += proxy.Instant(2 * time.Millisecond)
	return w
}

func (w *loweredWait) heldBack(t *testing.T) {
	t.Helper()
	w.dials = w.dials0()
	for range 5 {
		a := w.wait(20 * time.Millisecond)
		if _, ok := retryForwardedOn(a); ok || len(w.reads) != 0 {
			t.Fatal("work held back by the lowered limit was forwarded")
		}
	}
	if l := w.limitBooks(); l.Limit != 1 || w.inFlight() != 1 || w.fair.Releasable() != 0 || w.dials0() != w.dials {
		t.Fatalf("held back: limit %d, in flight %d, releasable %d, %d dials", l.Limit, w.inFlight(), w.fair.Releasable(), w.dials0()-w.dials)
	}
}

func (w *loweredWait) dials0() int { return len(w.dbs) }

func (w *loweredWait) raise(t *testing.T) []proxy.Action {
	t.Helper()
	w.q(w.tx, "SELECT 1")
	was := w.limitBooks().Limit
	a := w.reply(w.txConn, complete("SELECT 1", 'T'))
	if l := w.limitBooks(); l.Limit != was+1 {
		t.Fatalf("a fast completion at full in flight left the limit at %d (was %d)", l.Limit, was)
	}
	return a
}

// TestJoinLimitARetryHeldBackByALoweredLimitIsNoDemandAndIsLentAtTheRaise
// proves a queued retry held by a lowered limit produces zero dial demand and
// is forwarded at the event that raises the limit.
func TestJoinLimitARetryHeldBackByALoweredLimitIsNoDemandAndIsLentAtTheRaise(t *testing.T) {
	w := loweredLimitWithOneLeaseInFlight(t, nil)
	if l := w.limitBooks(); l.Limit != 2 {
		t.Fatalf("premise: limit %d", l.Limit)
	}
	a := w.send(11, 1, insertSQL)
	on, ok := retryForwardedOn(a)
	if !ok {
		t.Fatal("premise: the write was not lent")
	}
	w.refuse(on)
	if s := w.e.Snapshot(); s.RetryPending.Value != 1 || w.queuedOf(1) != 1 {
		t.Fatalf("premise: pending %d queued %d", s.RetryPending.Value, w.queuedOf(1))
	}
	w.heldBack(t)
	on, ok = retryForwardedOn(w.raise(t))
	if !ok {
		t.Fatal("the retry held at the limit was not lent at the event that raised it")
	}
	w.reply(on, complete("INSERT 0 1", 'I'))
	if s := w.e.Snapshot(); s.RetryEnds[proxy.RetryEndCompleted] != 1 {
		t.Fatalf("retry ends %v", s.RetryEnds)
	}
	w.limitBooks()
	w.answered(11)
}

// TestJoinLimitARetryHeldBackByALoweredLimitEndsAtItsRequestDeadline proves a
// held-back retry is shed with 53M01 at arrival + timeouts.statement.
func TestJoinLimitARetryHeldBackByALoweredLimitEndsAtItsRequestDeadline(t *testing.T) {
	w := loweredLimitWithOneLeaseInFlight(t, nil)
	arrived := w.now
	on, _ := retryForwardedOn(w.send(11, 1, insertSQL))
	w.refuse(on)
	w.heldBack(t)
	deadline := arrived + proxy.Instant(joinStatement)
	w.now = deadline - 1
	w.wait(0)
	if len(w.got[11]) != 0 {
		t.Fatalf("answered before its deadline: %q", w.got[11])
	}
	w.now = deadline
	w.wait(0)
	if !shedReply(w.got[11]) || w.e.Snapshot().RetryEnds[proxy.RetryEndShed] != 1 {
		t.Fatalf("at its deadline: %q, ends %v", w.got[11], w.e.Snapshot().RetryEnds)
	}
	w.limitBooks()
}

// TestJoinLimitAFlightOwnerHeldBackByALoweredLimitEndsAtItsFlightDeadlineOrIsLentAtTheRaise
// proves a coalesced flight held by a lowered limit generates no dials and
// either sheds all waiters at its flight deadline or forwards once at a raise.
func TestJoinLimitAFlightOwnerHeldBackByALoweredLimitEndsAtItsFlightDeadlineOrIsLentAtTheRaise(t *testing.T) {
	for _, raise := range []bool{true, false} {
		w := loweredLimit(t, 2, 2, func(c *proxy.Config) { c.Coalesce.Deadline = coalesce.Instant(joinStatement / 2) })
		if l := w.limitBooks(); l.Limit != 2 || w.inFlight() != 2 {
			t.Fatalf("premise: limit %d, in flight %d", l.Limit, w.inFlight())
		}
		sent := w.limitBooks().Sent
		start := w.now
		w.send(20, 0, sharedRead)
		w.send(21, 1, sharedRead)
		w.send(22, 2, sharedRead)
		if s := w.e.Snapshot(); s.Queued.Value != 1 || s.Coalesced.Value != 2 || w.fair.Releasable() != 0 {
			t.Fatalf("premise: queued %d coalesced %d releasable %d", s.Queued.Value, s.Coalesced.Value, w.fair.Releasable())
		}
		w.heldBackFlight(t)
		if !raise {
			w.now = start + proxy.Instant(joinStatement/2)
			w.wait(0)
			for _, c := range []proxy.ConnID{20, 21, 22} {
				if !shedReply(w.got[c]) {
					t.Fatalf("client %d at the flight deadline: %q", c, w.got[c])
				}
			}
			if len(w.reads) != 0 || w.limitBooks().Sent != sent {
				t.Fatal("the expired flight was sent")
			}
			continue
		}
		w.raise(t)
		if len(w.reads) != 1 {
			t.Fatalf("the flight held at the limit was sent %d times at the raise", len(w.reads))
		}
		w.reply(w.takeRead(), readReply("v"))
		w.limitBooks()
		w.answered(20, 21, 22)
	}
}

func (w *loweredWait) heldBackFlight(t *testing.T) {
	t.Helper()
	dials := w.dials0()
	for range 3 {
		w.wait(20 * time.Millisecond)
		if len(w.reads) != 0 {
			t.Fatal("a flight held back by the lowered limit was forwarded")
		}
	}
	if w.fair.Releasable() != 0 || w.dials0() != dials {
		t.Fatalf("held flight: releasable %d, %d dials", w.fair.Releasable(), w.dials0()-dials)
	}
}

// TestJoinLimitAHeldFlightPromotedWithTheLimitAtItsFloorWaitsForALeaseAndIsSentOnce
// proves a strict-mode held flight promoted while the limit is at its floor
// waits as one queued entry without dialing and sends once when a lease frees.
func TestJoinLimitAHeldFlightPromotedWithTheLimitAtItsFloorWaitsForALeaseAndIsSentOnce(t *testing.T) {
	w := loweredLimit(t, 2, 3, func(c *proxy.Config) { c.Limit.Floor = 2 })
	if l := w.limitBooks(); l.Limit != 3 || w.inFlight() != 2 {
		t.Fatalf("premise: limit %d, in flight %d", l.Limit, w.inFlight())
	}
	w.send(20, 0, sharedRead)
	on := w.takeRead()
	w.now += proxy.Instant(time.Millisecond)
	w.send(21, 1, sharedRead)
	w.send(22, 2, sharedRead)
	if len(w.reads) != 0 || w.e.CoalesceSnapshot().Held == 0 {
		t.Fatalf("premise: strict reads behind a running one were not held: reads %v", w.reads)
	}
	w.now += proxy.Instant(limitThreshold + time.Millisecond)
	w.reply(on, readReply("v"))
	l := w.limitBooks()
	if l.Limit != 2 || !l.AtFloor || w.inFlight() != 2 || w.e.Snapshot().CoalescePromoted != 1 {
		t.Fatalf("premise: limit %d at floor %v, in flight %d, promoted %d", l.Limit, l.AtFloor, w.inFlight(), w.e.Snapshot().CoalescePromoted)
	}
	w.heldBackFlight(t)
	if w.queuedOf(1) != 1 || w.e.Snapshot().Coalesced.Value != 1 {
		t.Fatalf("the promoted flight is not one queue entry with its follower: queued %d, coalesced %d", w.queuedOf(1), w.e.Snapshot().Coalesced.Value)
	}
	w.auto(w.commit(12, w.other))
	if len(w.reads) != 1 {
		t.Fatalf("a lease ended at the floor: the promoted flight was sent %d times", len(w.reads))
	}
	w.reply(w.takeRead(), readReply("v"))
	w.limitBooks()
	w.answered(20, 21, 22)
}

func gateRefusalsByTenant(r *limitJoin, tenants map[proxy.ConnID]int) map[string]int64 {
	out := map[string]int64{}
	for c, tn := range tenants {
		if bytes.Contains(r.got[c], []byte("53M02")) {
			out[proxysim.TenantName(tn)]++
		}
	}
	return out
}

// TestJoinGateStandsBeforeTheCoalesceStageSoARefusedRequestNeverJoinsAFlight
// proves rate-gate refusals (53M02) happen before coalescing so refused requests
// never join or alter a flight and per-tenant refusals match 53M02 replies.
func TestJoinGateStandsBeforeTheCoalesceStageSoARefusedRequestNeverJoinsAFlight(t *testing.T) {
	for _, join := range joinModes {
		r := limitJoinRig(t, 4, join, func(c *proxy.Config) { c.Rate = admission.GateConfig{Rate: 10, Burst: 1} })
		tenants := map[proxy.ConnID]int{20: 0, 21: 1, 22: 1, 23: 2, 24: 0, 25: 2}
		r.send(20, 0, sharedRead)
		on := r.takeRead()
		r.now += proxy.Instant(time.Millisecond)
		for _, c := range []proxy.ConnID{21, 22, 23, 24, 25} {
			before := r.e.Snapshot()
			r.send(c, tenants[c], sharedRead)
			after := r.e.Snapshot()
			refused := bytes.Contains(r.got[c], []byte("53M02"))
			joined := after.CoalesceLed + after.CoalesceFollowed - before.CoalesceLed - before.CoalesceFollowed
			if refused == (joined == 1) || (refused && after.Coalesced.Value != before.Coalesced.Value) {
				t.Fatalf("%v: client %d refused %v, entered the coalesce stage %d times, waiters %d -> %d", join, c, refused, joined,
					before.Coalesced.Value, after.Coalesced.Value)
			}
		}
		if len(r.reads) != 0 {
			t.Fatalf("%v: a second read reached the database: %v", join, r.reads)
		}
		r.reply(on, readReply("v"))
		r.drain()
		s := r.e.Snapshot()
		g := r.e.RateGate().Snapshot()
		if g.Allows != 3 || g.Refused[admission.GateRefusedRate] != 3 || s.CoalesceLed+s.CoalesceFollowed != g.Allows {
			t.Fatalf("%v: gate allows %d refusals %v, coalesce stage entries %d", join, g.Allows, g.Refused, s.CoalesceLed+s.CoalesceFollowed)
		}
		replies := gateRefusalsByTenant(r, tenants)
		for _, row := range g.PerTenant {
			if row.RefusedTotal() != replies[row.Tenant] {
				t.Fatalf("%v: tenant %s: %d gate refusals, %d 53M02 replies", join, row.Tenant, row.RefusedTotal(), replies[row.Tenant])
			}
		}
		for _, c := range []proxy.ConnID{20, 21, 23} {
			if !bytes.Contains(r.got[c], opsRow) {
				t.Fatalf("%v: allowed client %d did not get the shared row: %q", join, c, r.got[c])
			}
		}
		r.limitBooks()
	}
}

// TestJoinGateARetryIsTheSameRequestAndIsNotGatedASecondTime proves a granted
// retry (unshared or shared flight) re-enters at enqueue and does not hit StageRate again.
func TestJoinGateARetryIsTheSameRequestAndIsNotGatedASecondTime(t *testing.T) {
	for _, flight := range []bool{false, true} {
		r := limitJoinRig(t, 4, coalesce.JoinStrict, func(c *proxy.Config) { c.Rate = admission.GateConfig{Rate: 1, Burst: 1} })
		id := r.idleConn(10)
		sql := insertSQL
		if flight {
			sql = sharedRead
		}
		r.send(11, 1, sql)
		if flight {
			r.takeRead()
			r.send(12, 2, sql)
		}
		before := r.e.RateGate().Snapshot()
		a := r.refuse(id)
		if r.e.Snapshot().RetryAsked != 1 {
			t.Fatalf("flight %v: premise: no retry", flight)
		}
		after := r.e.RateGate().Snapshot()
		if after.Arrivals != before.Arrivals || after.Refused != before.Refused {
			t.Fatalf("flight %v: the retry passed the gate again: arrivals %d -> %d", flight, before.Arrivals, after.Arrivals)
		}
		a = append(a, r.wait(2*time.Millisecond)...)
		var on proxy.ConnID
		if flight {
			on = r.takeRead()
		} else if on, _ = retryForwardedOn(a); on == 0 {
			t.Fatalf("flight %v: the retry was not forwarded", flight)
		}
		r.reply(on, readReply("v"))
		r.send(13, 1, "SELECT 13")
		if !bytes.Contains(r.got[13], []byte("53M02")) {
			t.Fatalf("flight %v: premise: a second arrival of tenant 1 was not refused: %q", flight, r.got[13])
		}
		r.answered(11)
		r.limitBooks()
	}
}

// TestJoinQuiesceChecksTheGateBooksAndShutdownEmptiesTheGate proves Engine.Quiesce
// checks gate-stage agreement and Shutdown clears all held gate tenant states.
func TestJoinQuiesceChecksTheGateBooksAndShutdownEmptiesTheGate(t *testing.T) {
	r := limitJoinRig(t, 2, coalesce.JoinStrict, func(c *proxy.Config) { c.Rate = admission.GateConfig{Rate: 10, Burst: 2} })
	r.send(11, 1, sharedRead)
	r.reply(r.takeRead(), readReply("v"))
	r.close(11)
	quiet := time.Duration(r.e.Config().AdmissionConfig().Quiet())
	for range 40 {
		r.wait(quiet)
		if r.e.Quiesce() == nil {
			break
		}
	}
	if err := r.e.Quiesce(); err != nil {
		t.Fatalf("premise: never quiet: %v", err)
	}
	r.e.RateGate().Allow(admission.Time(r.now), "x")
	if err := r.e.Quiesce(); err == nil || !bytes.Contains([]byte(err.Error()), []byte("rate gate:")) {
		t.Fatalf("Quiesce passed with an arrival the gate stage never counted: %v", err)
	}
	if r.e.RateGate().Snapshot().States.Value == 0 {
		t.Fatal("premise: no gate state")
	}
	r.e.Shutdown(r.now, nil)
	if n := r.e.RateGate().Snapshot().States.Value; n != 0 {
		t.Fatalf("%d gate states after Shutdown", n)
	}
}

// TestJoinInvariantsCatchAPoolCoreThatDisagreesWithTheEngine proves Engine.Invariants
// catches a connection checked out from CorePool behind the engine's back.
func TestJoinInvariantsCatchAPoolCoreThatDisagreesWithTheEngine(t *testing.T) {
	var cp *proxy.CorePool
	r := limitJoinRig(t, 2, coalesce.JoinStrict, func(c *proxy.Config) {
		pc := *c.Pool
		pc.Cap = c.Connections
		p, err := proxy.NewCorePool(pc)
		if err != nil {
			t.Fatal(err)
		}
		cp = p
		c.Seams.Pool = cp
	})
	r.idleConn(10)
	if err := r.e.Invariants(); err != nil {
		t.Fatalf("premise: %v", err)
	}
	if _, ok := cp.Checkout(r.now, "x"); !ok {
		t.Fatal("premise: no idle connection to take behind the engine's back")
	}
	if err := r.e.Invariants(); err == nil || !bytes.Contains([]byte(err.Error()), []byte("pool core")) {
		t.Fatalf("a connection the pool core lent behind the engine's back passed Engine.Invariants: %v", err)
	}
}
