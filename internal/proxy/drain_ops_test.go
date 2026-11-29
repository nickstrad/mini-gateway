package proxy_test

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/coalesce"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
)

const (
	drainOpsSequences      = 300
	drainOpsSequencesShort = 40
	drainOpsBefore         = 120
	drainOpsAfter          = 80
	txStatement            = "SELECT 7"
)

type txPhase uint8

const (
	txBegin txPhase = iota + 1
	txOpen
	txWaiting
	txCommit
)

type drainEnding uint8

const (
	endNatural drainEnding = iota
	endBound
	endSecondSignal
	numEndings
)

var endingNames = [numEndings]string{"natural", "bound", "second signal"}

type drainSeen struct {
	stages  [proxy.NumClientPhases]int64
	retry   int64
	held    int64
	mid     int64
	reset   int64
	endings [numEndings]int64
	cut     int64
	served  int64
	refused int64
	timed   int64
	other   int64
}

type drainOpsRig struct {
	*limitOps
	tx     map[proxy.ConnID]txPhase
	starts map[proxy.ConnID][]byte
	split  map[proxy.ConnID]bool
	ending drainEnding
	closed bool
}

var (
	readyTx     = []byte{'Z', 0, 0, 0, 5, 'T'}
	readyIdleTx = []byte{'Z', 0, 0, 0, 5, 'I'}
)

func newDrainOpsRig(t *testing.T, seed uint64) *drainOpsRig {
	o := &drainOpsRig{limitOps: newLimitOpsRig(t, seed, func(c *proxy.Config) { c.Pool.MaxCancels = 1 }), tx: map[proxy.ConnID]txPhase{}, split: map[proxy.ConnID]bool{},
		starts: map[proxy.ConnID][]byte{}}
	o.onWrite = o.txWrite
	o.onAction = o.watch
	o.ending = drainEnding(o.rng.IntN(int(numEndings)))
	return o
}

func (o *drainOpsRig) txWrite(x proxy.Action) bool {
	var reply []byte
	switch {
	case bytes.Equal(x.Data, query("BEGIN")):
		reply = complete("BEGIN", 'T')
	case bytes.Equal(x.Data, query(txStatement)):
		reply = complete("SELECT 1", 'T')
	case bytes.Equal(x.Data, query("COMMIT")):
		reply = complete("COMMIT", 'I')
	default:
		return false
	}
	o.needs[x.Conn] = reply
	o.take(o.ev(proxy.EvDBWrote, x.Conn, nil, len(x.Data)))
	return true
}

func (o *drainOpsRig) watch(x proxy.Action) {
	if (x.Kind == proxy.ActDBOpen || x.Kind == proxy.ActDBCancel || x.Kind == proxy.ActDBWrite) && (o.closed || o.e.Drained()) {
		o.t.Fatalf("database action %v on %d after closure", x.Kind, x.Conn)
	}
	switch x.Kind {
	case proxy.ActClientWrite:
		ph, ok := o.tx[x.Conn]
		if !ok {
			return
		}
		switch {
		case bytes.Contains(x.Data, readyTx) && ph != txCommit:
			o.tx[x.Conn] = txOpen
		case bytes.Contains(x.Data, readyIdleTx):
			delete(o.tx, x.Conn)
		}
	case proxy.ActClientClose:
		delete(o.tx, x.Conn)
		delete(o.starts, x.Conn)
	}
}

func (o *drainOpsRig) begin() {
	c, ok := pick(o.opsRig, o.idleClients())
	if !ok || len(o.tx) >= 3 {
		return
	}
	o.note("begin %d", c)
	o.busy[c] = true
	o.tx[c] = txBegin
	a := o.ev(proxy.EvClientData, c, query("BEGIN"), 0)
	if bytes.Contains(written(a, proxy.ActClientWrite, c), []byte("53M02")) {
		o.refused[proxysim.TenantName(int(c)%3)]++
	}
	o.take(a)
}

func (o *drainOpsRig) txStep(commit bool) {
	var open []proxy.ConnID
	for _, c := range sortedKeys(o.tx) {
		if o.tx[c] == txOpen {
			open = append(open, c)
		}
	}
	c, ok := pick(o.opsRig, open)
	if !ok {
		return
	}
	q := txStatement
	o.tx[c] = txWaiting
	if commit {
		q = "COMMIT"
		o.tx[c] = txCommit
	}
	o.note("tx %d %q", c, q)
	o.take(o.ev(proxy.EvClientData, c, query(q), 0))
}

func (o *drainOpsRig) splitReply() {
	d, ok := pick(o.opsRig, sortedKeys(o.reads))
	if !ok {
		return
	}
	full := readReply("v")
	cut := len(full) - len(readyIdle) - 1
	o.note("split reply %d", d)
	n := o.reads[d]
	delete(o.reads, d)
	o.take(o.ev(proxy.EvDBWrote, d, nil, n))
	o.split[d] = true
	o.needs[d] = full[cut:]
	o.take(o.ev(proxy.EvDBData, d, full[:cut], 0))
}

func (o *drainOpsRig) startup() {
	if c, ok := pick(o.opsRig, sortedKeys(o.starts)); ok && o.rng.IntN(2) == 0 {
		o.note("startup done %d", c)
		rest := o.starts[c]
		delete(o.starts, c)
		o.take(o.ev(proxy.EvClientData, c, rest, 0))
		if _, ok := o.e.Tenant(c); ok {
			o.clients = append(o.clients, c)
		}
		return
	}
	if len(o.starts) >= 2 {
		return
	}
	id := o.next
	o.next++
	o.note("startup begun %d", id)
	o.take(o.ev(proxy.EvClientAccepted, id, nil, 0))
	b := pgwire.AppendStartupMessage(nil, []pgwire.Param{{Name: "user", Value: proxysim.TenantName(int(id) % 3)}, {Name: "database", Value: proxysim.Database}})
	o.take(o.ev(proxy.EvClientData, id, b[:proxy.FirstClientRead], 0))
	o.starts[id] = b[proxy.FirstClientRead:]
}

func (o *drainOpsRig) randomStep() {
	switch o.rng.IntN(11) {
	case 10:
		o.startup()
	case 0:
		o.begin()
	case 1:
		o.txStep(o.rng.IntN(3) == 0)
	case 2:
		o.splitReply()
	default:
		o.step(o.chooseOp())
	}
}

func (o *drainOpsRig) post(seen *drainSeen) {
	s := o.e.Snapshot()
	for i, v := range s.ClientsByPhase {
		if v > 0 {
			seen.stages[i]++
		}
	}
	if s.RetryPending.Value > 0 {
		seen.retry++
	}
	if l := o.limitBooks(); s.Queued.Value > 0 && l.Outstanding >= l.Limit && l.Limit < int64(o.e.Config().Connections) {
		seen.held++
	}
	for d := range o.split {
		if _, ok := o.needs[d]; ok {
			seen.mid++
			break
		}
	}
	if p := o.pool(); p.Resetting.Value > 0 {
		seen.reset++
	}
	o.note("drain")
	o.take(o.ev(proxy.EvDraining, 0, nil, 0))
	a := o.e.Step(o.now, proxy.Event{Kind: proxy.EvDraining, On: true}, nil)
	if err := o.e.Invariants(); err != nil {
		o.t.Fatalf("at drain start: %v", err)
	}
	o.take(a)
}

func (o *drainOpsRig) finishNatural() {
	o.b.open = false
	for range opsDrainRounds {
		if o.e.Drained() {
			return
		}
		o.txStep(true)
		o.service()
	}
	o.t.Fatalf("the drain never ended: %+v", o.e.Snapshot().ClientsByPhase)
}

func (o *drainOpsRig) end(seen *drainSeen) {
	switch o.ending {
	case endNatural:
		o.finishNatural()
	case endBound:
		start, _ := o.e.DrainStartedAt()
		bound := start + proxy.Instant(o.e.Config().Timeouts.DrainBound())
		for o.now < bound && !o.e.Drained() {
			o.now = min(bound, o.now+proxy.Instant(time.Second))
			o.take(o.ev(proxy.EvTimer, 0, nil, 0))
		}
		if !o.e.Drained() {
			o.t.Fatalf("not drained at the bound %d", bound)
		}
	}
	seen.endings[o.ending]++
	start, _ := o.e.DrainStartedAt()
	inBound := o.now < start+proxy.Instant(o.e.Config().Timeouts.DrainBound())
	o.closed = true
	o.take(o.e.Shutdown(o.now, nil))
	s := o.e.Snapshot()
	if err := s.Check(); err != nil {
		o.t.Fatalf("after %s and Shutdown: %v", endingNames[o.ending], err)
	}
	if err := o.e.Invariants(); err != nil {
		o.t.Fatalf("after %s and Shutdown: %v", endingNames[o.ending], err)
	}
	if err := o.e.Quiesce(); err != nil {
		o.t.Fatalf("after %s and Shutdown: %v", endingNames[o.ending], err)
	}
	if o.ending == endNatural && inBound && s.ReqCut+s.TxCut != 0 {
		o.t.Fatalf("a drain that ended by itself cut %d requests and %d transactions", s.ReqCut, s.TxCut)
	}
	seen.cut += s.DrainCut + s.DrainTxCut
	seen.served += s.DrainServed
	seen.refused += s.DrainRefused
	seen.timed += s.DrainTimedOut + s.DrainTxTimedOut
	seen.other += s.DrainOther
}

func runDrainOpsSequence(t *testing.T, seed uint64, seen *drainSeen) {
	t.Helper()
	o := newDrainOpsRig(t, seed)
	defer func() {
		if t.Failed() {
			t.Logf("seed %d trail:\n%s", seed, joinLines(o.trail))
		}
	}()
	before := 1 + o.rng.IntN(drainOpsBefore)
	for range before {
		o.randomStep()
	}
	o.post(seen)
	for range o.rng.IntN(drainOpsAfter) {
		o.randomStep()
		if o.e.Drained() {
			break
		}
	}
	o.end(seen)
}

// TestDrainRandomStagesFlightsRetriesLimitAndTransactionsKeepTheInvariantsTheClassesAndQuiesce
// proves randomized full-stack sequences with drains ending naturally, at the bound, or
// by second signal preserve all engine invariants, outcome conservation, no post-closure
// database actions, and clean quiescence.
func TestDrainRandomStagesFlightsRetriesLimitAndTransactionsKeepTheInvariantsTheClassesAndQuiesce(t *testing.T) {
	n := drainOpsSequences
	if testing.Short() {
		n = drainOpsSequencesShort
	}
	var seen drainSeen
	for seed := range n {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { runDrainOpsSequence(t, uint64(seed), &seen) })
		if t.Failed() {
			return
		}
	}
	t.Logf("%d sequences: %+v", n, seen)
	if testing.Short() {
		return
	}
	for i, name := range []string{"startup", "idle", "queued", "active", "held", "", "coalesced"} {
		if name != "" && seen.stages[i] == 0 {
			t.Errorf("drain never began with a client %s", name)
		}
	}
	for name, v := range map[string]int64{"retry pending": seen.retry, "held by the limit": seen.held, "mid-reply": seen.mid,
		"resetting": seen.reset, "natural end": seen.endings[endNatural], "bound": seen.endings[endBound],
		"second signal": seen.endings[endSecondSignal], "cut": seen.cut, "served": seen.served, "refused fast": seen.refused,
		"timed out": seen.timed} {
		if v == 0 {
			t.Errorf("%s never happened over %d sequences", name, n)
		}
	}
}

// TestDrainInvariantsCatchAClassCounterMissedOnTheCoalescedReplyPath proves Engine.Invariants
// catches a coalesced reply that omits drain-outcome accounting under PlantDrainMissesClass.
func TestDrainInvariantsCatchAClassCounterMissedOnTheCoalescedReplyPath(t *testing.T) {
	for _, plant := range []proxy.Plant{0, proxy.PlantDrainMissesClass} {
		r := fairRig(t, 1, func(c *proxy.Config) {
			coalesceOn(coalesce.JoinRelaxed)(c)
			c.Plant |= plant
		})
		r.login(11, 0)
		r.login(12, 1)
		r.q(11, sharedRead)
		id := r.dbs[len(r.dbs)-1]
		r.open(id)
		r.q(12, sharedRead)
		if r.e.Snapshot().Coalesced.Value != 1 {
			t.Fatalf("no follower: %+v", r.e.Snapshot().Coalesced)
		}
		r.post()
		raw := func(ev proxy.Event) []proxy.Action {
			a := r.e.Step(r.now, ev, nil)
			for _, x := range a {
				if x.Kind == proxy.ActClientWrite {
					a = append(a, r.e.Step(r.now, proxy.Event{Kind: proxy.EvClientWrote, Conn: x.Conn, N: len(x.Data)}, nil)...)
				}
			}
			return a
		}
		raw(proxy.Event{Kind: proxy.EvDBWrote, Conn: id, N: len(query(sharedRead))})
		raw(proxy.Event{Kind: proxy.EvDBData, Conn: id, Data: readReply("v")})
		r.now += proxy.Instant(time.Millisecond)
		raw(proxy.Event{Kind: proxy.EvTimer})
		err := r.e.Invariants()
		if plant == 0 {
			if err != nil {
				t.Fatal(err)
			}
			if s := r.e.Snapshot(); s.DrainServed != 2 {
				t.Fatalf("served %d req %d other %d open %d completed %d coalReplies %d", s.DrainServed, s.DrainRequests, s.DrainOther, s.DrainOpen.Value, s.Completed, s.CoalesceReplies)
			}
			continue
		}
		if err == nil || err.Error() != "drain: 0 live requests counted since the drain began, gauge says 1" {
			t.Fatalf("invariants with the plant: %v", err)
		}
	}
}

func (r *coreRig) post() {
	r.t.Helper()
	a := r.e.Step(r.now, proxy.Event{Kind: proxy.EvDraining, On: true}, nil)
	if err := r.e.Invariants(); err != nil {
		r.t.Fatalf("after the drain began: %v", err)
	}
	r.run(a)
}
