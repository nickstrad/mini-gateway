package adv_test

import (
	"bytes"
	"math/rand"
	"testing"

	a "github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	p "github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
)

// This driver feeds wire bytes and acknowledges output, but deliberately never
// supplies an unsolicited timer event. Only ActWake can wake a silent engine.
type engineRig struct {
	t         *testing.T
	e         *p.Engine
	q         *p.AdmissionQueue
	now, wake p.Instant
	db        p.ConnID
	errors    map[p.ConnID]int
	shedAt    map[p.ConnID]p.Instant
}

func newEngine(t *testing.T, rule a.RuleKind, lifo a.LIFOMode) *engineRig {
	t.Helper()
	replay(t, 741)
	aq, err := p.NewAdmissionQueue(a.Config{Rule: rule, Target: 2 * ms, Interval: 17 * ms, LIFO: lifo, LIFOHold: 23 * ms})
	if err != nil {
		t.Fatal(err)
	}
	f, err := a.NewFair(a.FairConfig{Limit: 1, MaxLeases: 1})
	if err != nil {
		t.Fatal(err)
	}
	aq.Core().SetDispatcher(f)
	tt, err := proxysim.TenantTable(2)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(741))
	e, err := p.New(p.Config{Connections: 1, Client: pgwire.ClientConfig{Auth: pgwire.AuthTrustForTestsOnly, Database: "app", Tenants: tt, Random: rng}, Backend: pgwire.BackendConfig{User: "gateway", Database: "app", Random: rng}, Admission: aq.Core().Config(), Limit: a.LimitConfig{Adaptive: true, Floor: 1}, Seams: p.Seams{Queue: aq}})
	if err != nil {
		t.Fatal(err)
	}
	r := &engineRig{t: t, e: e, q: aq, errors: map[p.ConnID]int{}, shedAt: map[p.ConnID]p.Instant{}}
	r.consume(e.Start(0, nil))
	if r.db == 0 {
		t.Fatal("no backend open")
	}
	r.event(0, p.Event{Kind: p.EvDBOpened, Conn: r.db})
	r.event(0, p.Event{Kind: p.EvDBData, Conn: r.db, Data: pgwire.AppendReadyForQuery(pgwire.AppendAuthentication(nil, pgwire.AuthOK, nil), 'I')})
	for _, id := range []p.ConnID{101, 102, 103} {
		r.event(0, p.Event{Kind: p.EvClientAccepted, Conn: id})
		r.event(0, p.Event{Kind: p.EvClientData, Conn: id, Data: pgwire.AppendStartupMessage(nil, []pgwire.Param{{Name: "user", Value: proxysim.TenantName(int(id % 2))}, {Name: "database", Value: "app"}})})
	}
	t.Cleanup(func() {
		r.consume(e.Shutdown(r.now, nil))
		if err := e.Quiesce(); err != nil {
			t.Error(err)
		}
	})
	return r
}
func (r *engineRig) consume(acts []p.Action) {
	for len(acts) > 0 {
		v := acts[0]
		acts = acts[1:]
		var ev p.Event
		switch v.Kind {
		case p.ActWake:
			r.wake = v.At
		case p.ActDBOpen:
			r.db = v.Conn
		case p.ActClientWrite:
			if bytes.Contains(v.Data, []byte("53M01")) {
				r.errors[v.Conn]++
				r.shedAt[v.Conn] = r.now
			}
			ev = p.Event{Kind: p.EvClientWrote, Conn: v.Conn, N: len(v.Data)}
		case p.ActDBWrite:
			ev = p.Event{Kind: p.EvDBWrote, Conn: v.Conn, N: len(v.Data)}
		}
		if ev.Kind != 0 {
			acts = append(acts, r.e.Step(r.now, ev, nil)...)
		}
	}
}
func (r *engineRig) event(now int64, ev p.Event) {
	r.t.Helper()
	r.now = p.Instant(now)
	r.consume(r.e.Step(r.now, ev, nil))
	if err := r.e.Invariants(); err != nil {
		r.t.Fatalf("at=%d event=%v: %v", now, ev.Kind, err)
	}
	if at := r.q.Next(); at != 0 && (r.wake == 0 || r.wake > at) {
		r.t.Fatalf("queue deadline=%d but shell wake=%d", at, r.wake)
	}
}
func (r *engineRig) query(now int64, id p.ConnID) {
	r.event(now, p.Event{Kind: p.EvClientData, Conn: id, Data: pgwire.AppendQuery(nil, []byte("SELECT 1"))})
}
func (r *engineRig) reply(now int64) {
	msg := pgwire.AppendMessageHeader(nil, 'C', 9)
	msg = append(msg, []byte("SELECT 1\x00")...)
	r.event(now, p.Event{Kind: p.EvDBData, Conn: r.db, Data: pgwire.AppendReadyForQuery(msg, 'I')})
}
func (r *engineRig) timersThrough(now int64) {
	r.t.Helper()
	for i := 0; i < 1000; i++ {
		if r.wake == 0 || r.wake > p.Instant(now) {
			return
		}
		r.event(int64(r.wake), p.Event{Kind: p.EvTimer})
	}
	r.t.Fatal("wake loop did not advance")
}

func TestAdv_3_LeaseEndExactlyAtHeadExpiry(t *testing.T) {
	for _, lifo := range []a.LIFOMode{a.LIFOOff, a.LIFOAdaptive} {
		t.Run(lifo.String(), func(t *testing.T) {
			r := newEngine(t, a.RuleTimeout, lifo)
			r.query(0, 101)
			r.query(ms, 102)
			if r.e.Snapshot().LeasesStarted != 1 || r.q.Len() != 1 {
				t.Fatal("fixture did not hold a queued request behind a lease")
			}
			// No EvTimer is delivered: backend completion itself must respect the tie.
			r.reply(18 * ms)
			if r.errors[102] != 1 || r.shedAt[102] != p.Instant(18*ms) || r.q.Len() != 0 {
				t.Fatalf("expired client errors=%v queue=%d", r.errors, r.q.Len())
			}
			if r.e.Snapshot().LeasesStarted != 1 {
				t.Fatal("expired request received a lease")
			}
		})
	}
}
func TestAdv_3_CancelLeaseBeforeDeadlineStillWakes(t *testing.T) {
	r := newEngine(t, a.RuleTimeout, a.LIFOAdaptive)
	r.query(0, 101)
	r.query(ms, 102)
	r.event(18*ms-1, p.Event{Kind: p.EvClientClosed, Conn: 101})
	r.timersThrough(18 * ms)
	if r.errors[102] != 1 || r.shedAt[102] != p.Instant(18*ms) || r.q.Len() != 0 {
		t.Fatalf("lease cancellation lost expiry wake: errors=%v queue=%d wake=%d", r.errors, r.q.Len(), r.wake)
	}
}
func TestAdv_3_ResetStallPreservesControlLawWake(t *testing.T) {
	for _, lifo := range []a.LIFOMode{a.LIFOOff, a.LIFOAdaptive} {
		t.Run(lifo.String(), func(t *testing.T) {
			r := newEngine(t, a.RuleControlLaw, lifo)
			r.query(0, 101)
			r.query(ms, 102)
			r.query(2*ms, 103)
			r.timersThrough(3 * ms) // FirstAbove armed for 20 ms.
			r.reply(9 * ms)         // LeaseEnd occurs off-timer; DISCARD ALL is never answered.
			if r.e.Snapshot().LeasesEnded != 1 {
				t.Fatal("lease did not end")
			}
			r.timersThrough(100 * ms)
			if r.errors[102] != 1 || r.errors[103] != 1 || r.q.Len() != 0 || r.shedAt[102] != p.Instant(20*ms) || r.shedAt[103] != p.Instant(21*ms) {
				t.Fatalf("reset stall buried heads: errors=%v shedAt=%v queue=%d next=%d wake=%d", r.errors, r.shedAt, r.q.Len(), r.q.Next(), r.wake)
			}
		})
	}
}

func TestAdv_3_LeaseEndWithoutAdmissionTimer(t *testing.T) {
	for _, rule := range []a.RuleKind{a.RuleFIFO, a.RuleFolly} {
		for _, lifo := range []a.LIFOMode{a.LIFOOff, a.LIFOAdaptive} {
			t.Run(rule.String()+"/"+lifo.String(), func(t *testing.T) {
				r := newEngine(t, rule, lifo)
				r.query(0, 101)
				r.query(ms, 103) // Same tenant: no empty-tenant cleanup timer remains.
				if r.q.Next() != 0 || r.q.Len() != 1 {
					t.Fatalf("expected queued head without internal timer, next=%d depth=%d", r.q.Next(), r.q.Len())
				}
				r.reply(18 * ms)
				if r.e.Snapshot().LeasesEnded != 1 || r.e.Snapshot().ResetsStarted != 1 {
					t.Fatal("completion did not end lease and begin reset")
				}
				// Reset completion is the only external event that makes the slot reusable.
				// A timer-free queue must dispatch from it, without a polling wake.
				msg := pgwire.AppendMessageHeader(nil, 'C', 12)
				msg = append(msg, []byte("DISCARD ALL\x00")...)
				r.event(19*ms, p.Event{Kind: p.EvDBData, Conn: r.db, Data: pgwire.AppendReadyForQuery(msg, 'I')})
				if r.e.Snapshot().LeasesStarted != 2 || r.q.Len() != 0 {
					t.Fatalf("timer-free waiter stranded: starts=%d queued=%d wake=%d", r.e.Snapshot().LeasesStarted, r.q.Len(), r.wake)
				}
			})
		}
	}
}
