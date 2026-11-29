package proxy_test

import (
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/pool"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
	"github.com/nickstrad/mini-gateway/internal/sim/workload"
)

const (
	drainSlow     = "SELECT v FROM kv WHERE k = 'slow'"
	drainSlowTime = 300 * time.Millisecond
)

type drainPools struct {
	name string
	core bool
}

var bothPools = []drainPools{{"fixed set", false}, {"pool core", true}}

func drainWorld(t *testing.T, core bool, conns int) *proxysim.World {
	t.Helper()
	cfg := proxy.Config{Connections: conns}
	if core {
		cfg.Pool = &pool.Config{RatePerSec: 1000, NoJitter: true}
	}
	w, err := proxysim.BuildWorld(proxysim.WorldConfig{Seed: 1, Scenario: t.Name(), Engine: cfg,
		Fake: fakepg.Config{Rows: []fakepg.Row{{Key: "a", Value: "v"}, {Key: "slow", Value: "s"}},
			Service: fakepg.Service{PerKey: []fakepg.KeyTime{{Key: "slow", Time: drainSlowTime}}}}})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func send(p *workload.Probe, q string) int {
	mark := len(p.Events())
	p.Query(q)
	return mark
}

func runFor(t *testing.T, w *proxysim.World, d time.Duration) {
	t.Helper()
	if err := w.S.RunFor(d); err != nil {
		t.Fatal(err)
	}
}

func drainNow(w *proxysim.World) { w.Proxy.Post(proxy.Event{Kind: proxy.EvDraining, On: true}) }

// TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft proves both
// pool backends finish active, queued, and transactional work during drain, refuse
// new idle-client work with 53M05, and end cleanly once work reaches zero.
func TestDrainFinishesAcceptedWorkRefusesNewWorkAndEndsWhenNothingIsLeft(t *testing.T) {
	for _, pc := range bothPools {
		t.Run(pc.name, func(t *testing.T) {
			w := drainWorld(t, pc.core, 2)
			tx := ready(t, w, 1)
			if got := ask(t, w, tx, "BEGIN"); !strings.HasSuffix(got, "ZT") {
				t.Fatalf("begin: %q", got)
			}
			active, queued, idle := ready(t, w, 0), ready(t, w, 2), ready(t, w, 3)
			ma := send(active, drainSlow)
			runFor(t, w, time.Millisecond)
			mq := send(queued, drainSlow)
			runFor(t, w, time.Millisecond)
			if s := w.Proxy.Engine.Snapshot(); s.InFlight.Value != 1 || s.Queued.Value != 1 || s.ClientsInTx.Value != 1 {
				t.Fatalf("before the drain: in flight %d queued %d in tx %d", s.InFlight.Value, s.Queued.Value, s.ClientsInTx.Value)
			}
			drainNow(w)
			if got := ask(t, w, idle, "SELECT 1"); !strings.HasPrefix(got, "E:53M05 ZI") || !idle.Closed() {
				t.Fatalf("new work while draining: %q closed %v", got, idle.Closed())
			}
			runFor(t, w, 3*drainSlowTime)
			if got := active.TraceFrom(ma); !strings.Contains(got, "D C:SELECT 1 ZI") {
				t.Fatalf("the active request: %q", got)
			}
			if got := queued.TraceFrom(mq); !strings.Contains(got, "D C:SELECT 1 ZI") {
				t.Fatalf("the queued request: %q", got)
			}
			if w.Proxy.Engine.Drained() || active.Closed() {
				t.Fatal("the drain ended with a transaction open")
			}
			if got := ask(t, w, tx, "SELECT 1"); !strings.HasSuffix(got, "ZT") {
				t.Fatalf("a statement inside the open transaction: %q", got)
			}
			if got := ask(t, w, tx, "COMMIT"); !strings.HasPrefix(got, "C:COMMIT ZI") {
				t.Fatalf("commit: %q", got)
			}
			runFor(t, w, 50*time.Millisecond)
			e := w.Proxy.Engine
			if !e.Drained() || !tx.Closed() || !active.Closed() || !queued.Closed() {
				t.Fatalf("drained %v, clients closed %v %v %v", e.Drained(), tx.Closed(), active.Closed(), queued.Closed())
			}
			s := e.Snapshot()
			if s.DrainRequests != 5 || s.DrainServed != 4 || s.DrainRefused != 1 || s.DrainTimedOut != 0 || s.DrainCut != 0 || s.DrainOther != 0 {
				t.Fatalf("classes: requests %d served %d refused %d timed out %d cut %d other %d", s.DrainRequests, s.DrainServed,
					s.DrainRefused, s.DrainTimedOut, s.DrainCut, s.DrainOther)
			}
			if s.ClientCloses[proxy.CloseClientDrained] != 3 || s.DrainIdleClosed != 3 || s.ReqCut+s.TxCut != 0 {
				t.Fatalf("closes %v idle closed %d cut %d+%d", s.ClientCloses, s.DrainIdleClosed, s.ReqCut, s.TxCut)
			}
			if pc.core {
				if s.DBCloses[proxy.CloseDBDrained] != 2 || s.DBOpen.Value != 0 {
					t.Fatalf("pool core: %d closed by the drain, %d open", s.DBCloses[proxy.CloseDBDrained], s.DBOpen.Value)
				}
			} else if s.DBCloses[proxy.CloseDBDrained] != 2 || s.DBOpen.Value != 0 {
				t.Fatalf("fixed set: %d closed by the drain, %d open", s.DBCloses[proxy.CloseDBDrained], s.DBOpen.Value)
			}
			if err := s.Check(); err != nil {
				t.Fatal(err)
			}
			if err := w.Proxy.Finish(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestDrainWithNothingInProgressEndsAtOnce proves draining with only idle clients
// completes immediately and closes every idle client as drained.
func TestDrainWithNothingInProgressEndsAtOnce(t *testing.T) {
	for _, pc := range bothPools {
		t.Run(pc.name, func(t *testing.T) {
			w := drainWorld(t, pc.core, 2)
			a, b := ready(t, w, 0), ready(t, w, 1)
			if got := ask(t, w, a, "SELECT 1"); !strings.HasSuffix(got, "ZI") {
				t.Fatal(got)
			}
			runFor(t, w, 10*time.Millisecond)
			drainNow(w)
			e := w.Proxy.Engine
			at, began := e.DrainStartedAt()
			if !e.Drained() || !began || at != proxy.Instant(w.S.Now()) {
				t.Fatalf("drained %v began %v at %d now %d", e.Drained(), began, at, w.S.Now())
			}
			runFor(t, w, time.Millisecond)
			s := e.Snapshot()
			if !a.Closed() || !b.Closed() || s.DrainIdleClosed != 2 || !s.DrainComplete {
				t.Fatalf("idle clients closed %v %v, counted %d", a.Closed(), b.Closed(), s.DrainIdleClosed)
			}
			if err := w.Proxy.Finish(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestDrainLetsAClientInStartupFinishThenRefusesItsFirstRequest proves a client in
// startup finishes its handshake during a drain and gets 53M05 on its first query.
func TestDrainLetsAClientInStartupFinishThenRefusesItsFirstRequest(t *testing.T) {
	w := drainWorld(t, true, 1)
	tx := ready(t, w, 1)
	ask(t, w, tx, "BEGIN")
	late := workload.NewProbe(w.Net, w.Proxy.Addr(), proxysim.NetOptions())
	drainNow(w)
	late.Startup(proxysim.TenantName(0), proxysim.Database)
	runFor(t, w, 20*time.Millisecond)
	if !strings.HasSuffix(late.Trace(), "ZI") {
		t.Fatalf("startup during the drain: %q", late.Trace())
	}
	if got := ask(t, w, late, "SELECT 1"); !strings.HasPrefix(got, "E:53M05 ZI") || !late.Closed() {
		t.Fatalf("first request: %q", got)
	}
	ask(t, w, tx, "COMMIT")
	if err := w.Proxy.Finish(); err != nil {
		t.Fatal(err)
	}
}

type drainRig struct {
	*coreRig
	id proxy.ConnID
}

func newDrainRig(t *testing.T, edit func(*proxy.Config)) *drainRig {
	r := newCoreRig(t, edit)
	id := r.firstLease(11, "BEGIN")
	r.db(id, complete("BEGIN", 'T'))
	return &drainRig{coreRig: r, id: id}
}

// TestDrainBoundCutsATransactionStillOpenAndNotBefore proves a long transaction stays
// open until the exact drain bound and is then closed and counted as cut.
func TestDrainBoundCutsATransactionStillOpenAndNotBefore(t *testing.T) {
	r := newDrainRig(t, nil)
	r.post()
	start, _ := r.e.DrainStartedAt()
	bound := start + proxy.Instant(proxy.DefaultStatement+proxy.DrainSlack)
	for r.now+proxy.Instant(2*time.Second) < bound {
		r.now += proxy.Instant(2 * time.Second)
		r.q(11, "SELECT 1")
		r.db(r.id, complete("SELECT 1", 'T'))
	}
	r.now = bound - 1
	r.run(r.ev(proxy.EvTimer, 0, nil, 0))
	if r.e.Drained() {
		t.Fatal("drained before the bound")
	}
	r.now = bound
	a := r.run(r.ev(proxy.EvTimer, 0, nil, 0))
	if !r.e.Drained() || !did(a, proxy.ActClientClose, 11) {
		t.Fatal("the drain bound did not end the drain")
	}
	s := r.e.Snapshot()
	if s.TxCut != 1 || s.DrainTxCut != 1 || s.ReqCut != 0 || s.ClientCloses[proxy.CloseClientDrainCut] != 1 || s.DrainServed < 10 {
		t.Fatalf("cut %d/%d requests %d closes %v served %d", s.TxCut, s.DrainTxCut, s.ReqCut, s.ClientCloses, s.DrainServed)
	}
}

// TestDrainBoundNotArmedNeverEnds proves PlantDrainNoBound disables the drain bound
// timer so an active transaction keeps the drain open past the bound.
func TestDrainBoundNotArmedNeverEnds(t *testing.T) {
	r := newDrainRig(t, func(c *proxy.Config) { c.Plant |= proxy.PlantDrainNoBound })
	r.post()
	r.now += proxy.Instant(proxy.DefaultStatement + proxy.DrainSlack + time.Second)
	r.q(11, "SELECT 1")
	if r.e.Drained() {
		t.Fatal("the plant did not keep the drain open")
	}
}

// TestDrainAStatementWhoseDeadlineIsTheBoundTimesOutAndIsNotCut proves a statement
// deadline coinciding with the drain bound fires first and counts as timed out, not cut.
func TestDrainAStatementWhoseDeadlineIsTheBoundTimesOutAndIsNotCut(t *testing.T) {
	r := newDrainRig(t, nil)
	r.post()
	r.now += proxy.Instant(proxy.DrainSlack)
	r.q(11, "SELECT pg_sleep(60)")
	start, _ := r.e.DrainStartedAt()
	r.now = start + proxy.Instant(proxy.DefaultStatement+proxy.DrainSlack)
	r.run(r.ev(proxy.EvTimer, 0, nil, 0))
	s := r.e.Snapshot()
	if s.DrainTimedOut != 1 || s.DrainCut != 0 || s.ReqCut != 0 || s.TxCut != 0 || !r.e.Drained() {
		t.Fatalf("timed out %d cut %d/%d/%d drained %v", s.DrainTimedOut, s.DrainCut, s.ReqCut, s.TxCut, r.e.Drained())
	}
}

// TestDrainSecondSignalCutsWorkInProgressAndConserves proves Shutdown during an active
// drain cuts work in progress, conserves counters, and leaves the engine quiescent.
func TestDrainSecondSignalCutsWorkInProgressAndConserves(t *testing.T) {
	r := newDrainRig(t, nil)
	r.post()
	r.q(11, "SELECT 1")
	r.run(r.e.Shutdown(r.now, nil))
	s := r.e.Snapshot()
	if s.ReqCut != 1 || s.DrainCut != 1 || s.DrainOpen.Value != 0 || s.ClientCloses[proxy.CloseClientShutdown] != 1 {
		t.Fatalf("cut %d drain cut %d open %d closes %v", s.ReqCut, s.DrainCut, s.DrainOpen.Value, s.ClientCloses)
	}
	if err := s.Check(); err != nil {
		t.Fatal(err)
	}
	if err := r.e.Quiesce(); err != nil {
		t.Fatal(err)
	}
}

// TestShutdownWithoutDrainCountsWhatItCuts proves Shutdown without a preceding drain
// increments ReqCut and TxCut while leaving drain-specific counters at zero.
func TestShutdownWithoutDrainCountsWhatItCuts(t *testing.T) {
	r := newDrainRig(t, nil)
	r.login(12, 1)
	r.q(12, "SELECT 2")
	r.run(r.e.Shutdown(r.now, nil))
	s := r.e.Snapshot()
	if s.ReqCut != 1 || s.TxCut != 1 || s.DrainCut != 0 || s.DrainStarts != 0 {
		t.Fatalf("cut %d requests %d transactions, drain cut %d", s.ReqCut, s.TxCut, s.DrainCut)
	}
	if err := r.e.Quiesce(); err != nil {
		t.Fatal(err)
	}
}

// TestDrainClosesIdlePoolConnectionsAtOnceAndReleasedOnesAsTheyFreeUp proves the pool
// core closes idle connections at drain start and closes lent ones once reset finishes.
func TestDrainClosesIdlePoolConnectionsAtOnceAndReleasedOnesAsTheyFreeUp(t *testing.T) {
	r := newDrainRig(t, nil)
	r.login(12, 1)
	r.now += proxy.Instant(10 * time.Millisecond)
	r.q(12, "SELECT 2")
	second := r.dbs[len(r.dbs)-1]
	if second == r.id {
		t.Fatal("no second dial")
	}
	r.open(second)
	r.db(second, complete("SELECT 2", 'I'))
	r.db(second, complete("DISCARD ALL", 'I'))
	if r.pool().Idle.Value != 1 {
		t.Fatalf("idle %d: %+v", r.pool().Idle.Value, r.pool())
	}
	r.post()
	if s := r.e.Snapshot(); s.DBCloses[proxy.CloseDBDrained] != 1 || r.pool().Idle.Value != 0 {
		t.Fatalf("drain start closed %d, idle %d", s.DBCloses[proxy.CloseDBDrained], r.pool().Idle.Value)
	}
	r.q(11, "COMMIT")
	r.db(r.id, complete("COMMIT", 'I'))
	r.db(r.id, complete("DISCARD ALL", 'I'))
	s := r.e.Snapshot()
	if s.DBCloses[proxy.CloseDBDrained] != 2 || s.DBOpen.Value != 0 || !r.e.Drained() || r.pool().Dials != 2 {
		t.Fatalf("closed %d open %d drained %v dials %d", s.DBCloses[proxy.CloseDBDrained], s.DBOpen.Value, r.e.Drained(), r.pool().Dials)
	}
}

// TestDrainInvariantsCatchANewRequestLentWhileDraining proves Engine.Invariants detects
// a request received after drain start that is mistakenly lent a database connection.
func TestDrainInvariantsCatchANewRequestLentWhileDraining(t *testing.T) {
	r := newDrainRig(t, func(c *proxy.Config) { c.Plant |= proxy.PlantDrainAdmitsNew })
	r.login(12, 1)
	r.post()
	r.e.Step(r.now, proxy.Event{Kind: proxy.EvClientData, Conn: 12, Data: query("SELECT 2")}, nil)
	r.now += proxy.Instant(10 * time.Millisecond)
	a := r.e.Step(r.now, proxy.Event{Kind: proxy.EvTimer}, nil)
	if len(dials(a)) == 0 {
		t.Fatal("the admitted request got no dial")
	}
	for _, id := range dials(a) {
		r.e.Step(r.now, proxy.Event{Kind: proxy.EvDBOpened, Conn: id}, nil)
		r.e.Step(r.now, proxy.Event{Kind: proxy.EvDBData, Conn: id, Data: pgwire.AppendReadyForQuery(pgwire.AppendAuthentication(nil, 0, nil), 'I')}, nil)
	}
	err := r.e.Invariants()
	if err == nil || err.Error() != "drain: 1 requests received after the drain began were lent a connection" {
		t.Fatalf("invariants: %v", err)
	}
}

// TestDrainInvariantsCatchAnUnwrittenRequestLeftUncounted proves Engine.Invariants
// catches an active unwritten request omitted from drain accounting at drain start.
func TestDrainInvariantsCatchAnUnwrittenRequestLeftUncounted(t *testing.T) {
	r := newCoreRig(t, func(c *proxy.Config) { c.Plant |= proxy.PlantDrainSkipsUnwritten })
	r.login(11, 0)
	ds := dials(r.ev(proxy.EvClientData, 11, query("SELECT 1"), 0))
	if len(ds) != 1 {
		t.Fatalf("dials %v", ds)
	}
	id := ds[0]
	r.e.Step(r.now, proxy.Event{Kind: proxy.EvDBOpened, Conn: id}, nil)
	r.e.Step(r.now, proxy.Event{Kind: proxy.EvDBData, Conn: id, Data: pgwire.AppendReadyForQuery(pgwire.AppendAuthentication(nil, 0, nil), 'I')}, nil)
	r.e.Step(r.now, proxy.Event{Kind: proxy.EvDraining, On: true}, nil)
	err := r.e.Invariants()
	if err == nil || err.Error() != "drain: 0 requests counted since the drain began, 1 open at its start and received since" {
		t.Fatalf("invariants: %v", err)
	}
}

// TestDrainSnapshotCountsClientsByPhaseAndWorkInProgress proves Snapshot.ClientsByPhase,
// ClientPhaseName, and WorkInProgress accurately reflect active client states.
func TestDrainSnapshotCountsClientsByPhaseAndWorkInProgress(t *testing.T) {
	r := newDrainRig(t, nil)
	r.login(12, 1)
	s := r.e.Snapshot()
	if s.ClientsByPhase[4] != 1 || s.ClientsByPhase[1] != 1 || s.WorkInProgress != 1 {
		t.Fatalf("phases %v work %d", s.ClientsByPhase, s.WorkInProgress)
	}
	for i, want := range []string{"startup", "idle", "queued", "active", "held", "closed", "coalesced"} {
		if proxy.ClientPhaseName(i) != want {
			t.Fatalf("phase %d is %q", i, proxy.ClientPhaseName(i))
		}
	}
}

func dials(a []proxy.Action) []proxy.ConnID {
	var out []proxy.ConnID
	for _, x := range a {
		if x.Kind == proxy.ActDBOpen {
			out = append(out, x.Conn)
		}
	}
	return out
}

// TestDrainSnapshotConservationLine proves Snapshot.Check rejects unbalanced drain
// outcome totals, mismatched draining refusal counts, and drain cuts exceeding stop cuts.
func TestDrainSnapshotConservationLine(t *testing.T) {
	s := proxy.Snapshot{DrainRequests: 3, DrainServed: 1, DrainCut: 1}
	s.DrainOpen.Set(0)
	err := s.Check()
	if err == nil || !strings.Contains(err.Error(), "drain: 3 requests since the drain began != served 1 + refused fast 0 + timed out 0 + cut 1 + other 0 + open 0") {
		t.Fatalf("unbalanced classes: %v", err)
	}
	s = proxy.Snapshot{DrainRequests: 1, DrainRefused: 1}
	if err := s.Check(); err == nil || !strings.Contains(err.Error(), "drain: refused fast 1, draining stage refusals 0, 53M05 replies 0") {
		t.Fatalf("refused fast without its stage refusal: %v", err)
	}
	s = proxy.Snapshot{DrainCut: 1, DrainRequests: 1}
	if err := s.Check(); err == nil || !strings.Contains(err.Error(), "above the 0 and 0 cut by any stop") {
		t.Fatalf("a drain cut no stop counted: %v", err)
	}
}
