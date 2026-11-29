package proxy_test

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/coalesce"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
)

const (
	limitOpsSequences      = 300
	limitOpsSequencesShort = 40
	limitOpsBurst          = 3
)

const (
	opErrorReply opsKind = numOps + iota
	opSlowReply
	opBurst
	opErrorThenRefuse
	numLimitOps
)

var limitOpsProfiles = [][numLimitOps]int{
	{opSend: 6, opLeave: 1, opRefuse: 3, opLose: 1, opReply: 3, opServer: 3, opOpen: 2, opDialFail: 1, opTime: 3, opBreaker: 1, opCancelDone: 1, opClose: 2,
		opErrorReply: 1, opSlowReply: 2, opBurst: 2, opErrorThenRefuse: 1},
	{opSend: 6, opLeave: 1, opRefuse: 2, opReply: 1, opServer: 4, opOpen: 3, opTime: 4, opBreaker: 1, opCancelDone: 2, opClose: 2,
		opErrorReply: 1, opSlowReply: 3, opBurst: 1, opErrorThenRefuse: 1},
}

var limitOpsIntervals = []time.Duration{time.Millisecond, 10 * time.Millisecond, 100 * time.Millisecond}

type limitOps struct {
	*opsRig
	weights  [numLimitOps]int
	interval proxy.Instant
	lastDec  proxy.Instant
	decs     int64
	refused  map[string]int64
	stale    int64
}

type limitOpsMoved struct {
	opsMoved
	decreases                       [admission.NumLimitCauses]int64
	increases, heldFloor, heldIntvl int64
	errorReplies, clientGone        int64
	gateRefused, gateAllowed        int64
	retriedAfterError               int64
}

func newLimitOpsRig(t *testing.T, seed uint64, edits ...func(*proxy.Config)) *limitOps {
	t.Helper()
	rng := rand.New(rand.NewPCG(seed, 0x6c696d74))
	join := coalesce.JoinStrict
	if rng.IntN(4) == 0 {
		join = coalesce.JoinRelaxed
	}
	flight := []time.Duration{joinStatement / 2, joinStatement, 2 * joinStatement}[rng.IntN(3)]
	interval := limitOpsIntervals[rng.IntN(len(limitOpsIntervals))]
	floor := 1 + rng.IntN(2)
	step := 1 + rng.IntN(8)
	rate, burst := int64(5+rng.IntN(40)), int64(1+rng.IntN(3))
	b := &switchBreaker{}
	r := fairRig(t, 3, func(c *proxy.Config) {
		coalesceOn(join)(c)
		retryOn(c)
		c.Coalesce.Deadline = coalesce.Instant(flight)
		c.Pool.BreakerFailures = 3
		c.Seams.Breaker = b
		c.Limit = admission.LimitConfig{Adaptive: true, Floor: floor, MaxStep: step, MinInterval: admission.Time(interval)}
		c.Timeouts.LimitThreshold = limitThreshold
		c.Rate = admission.GateConfig{Rate: rate, Burst: burst}
		for _, edit := range edits {
			edit(c)
		}
	})
	profile := rng.IntN(len(limitOpsProfiles))
	o := &opsRig{coreRig: r, rng: rng, b: b, maxStep: 150 / (1 + profile), busy: map[proxy.ConnID]bool{}, next: opsFirstClient,
		reads: map[proxy.ConnID]int{}, needs: map[proxy.ConnID][]byte{}, arrived: map[proxy.ConnID]proxy.Instant{},
		retried: map[proxy.ConnID]bool{}}
	o.note("join %v flight %v profile %d limit floor %d step %d interval %v gate %d/s burst %d", join, flight, profile, floor, step, interval, rate, burst)
	for range opsClients {
		o.newClient()
	}
	return &limitOps{opsRig: o, weights: limitOpsProfiles[profile], interval: proxy.Instant(interval), refused: map[string]int64{}}
}

func (o *limitOps) chooseOp() opsKind {
	total := 0
	for _, w := range o.weights {
		total += w
	}
	n := o.rng.IntN(total)
	for k, w := range o.weights {
		if n < w {
			return opsKind(k)
		}
		n -= w
	}
	return opTime
}

func (o *limitOps) step(k opsKind) {
	forwards, attempts := o.forwards()
	defer o.markRetries(forwards, attempts)
	o.actLimit(k)
	o.agree()
	o.books()
}

func (o *limitOps) send(c proxy.ConnID) {
	key := opsKeys[boolIndex(o.rng.IntN(5) == 0)]
	o.note("send %d %q", c, key)
	o.busy[c] = true
	o.arrived[c] = o.now
	a := o.ev(proxy.EvClientData, c, query(key), 0)
	if bytes.Contains(written(a, proxy.ActClientWrite, c), []byte("53M02")) {
		o.refused[proxysim.TenantName(int(c)%3)]++
	}
	o.take(a)
}

func (o *limitOps) actLimit(k opsKind) {
	errors := o.limitBooks().NotSignal[admission.NotSignalErrorReply]
	defer o.cleanReplyIsNoError(k, errors)
	switch k {
	case opSend:
		if c, ok := pick(o.opsRig, o.idleClients()); ok {
			o.send(c)
		}
	case opBurst:
		for range limitOpsBurst {
			if c, ok := pick(o.opsRig, o.idleClients()); ok {
				o.send(c)
			}
		}
	case opErrorReply:
		if d, ok := pick(o.opsRig, sortedKeys(o.reads)); ok {
			o.note("error reply %d", d)
			n := o.reads[d]
			delete(o.reads, d)
			o.take(o.ev(proxy.EvDBWrote, d, nil, n))
			o.take(o.ev(proxy.EvDBData, d, errorReply, 0))
		}
	case opErrorThenRefuse:
		if d, ok := pick(o.opsRig, sortedKeys(o.reads)); ok {
			o.note("error then refuse %d", d)
			asked := o.e.Snapshot().RetryAsked
			o.take(o.ev(proxy.EvDBData, d, errorOnly, 0))
			o.take(o.ev(proxy.EvDBWriteRefused, d, nil, 0))
			o.forget(d)
			o.take(o.ev(proxy.EvDBClosed, d, nil, 0))
			o.stale += o.e.Snapshot().RetryAsked - asked
		}
	case opSlowReply:
		d := proxy.Instant(limitThreshold) + proxy.Instant(1+o.rng.IntN(100))*proxy.Instant(time.Millisecond)
		o.note("slow +%v", time.Duration(d))
		o.now += d
		o.take(o.ev(proxy.EvTimer, 0, nil, 0))
		o.act(opReply)
	default:
		o.act(k)
	}
}

func (o *limitOps) cleanReplyIsNoError(k opsKind, before int64) {
	o.t.Helper()
	if k != opReply && k != opSlowReply {
		return
	}
	if n := o.limitBooks().NotSignal[admission.NotSignalErrorReply] - before; n != 0 {
		o.t.Fatalf("a clean reply ended %d statements as error replies", n)
	}
}

func (o *limitOps) books() {
	o.t.Helper()
	l := o.limitBooks()
	if total := l.DecreasesTotal(); total != o.decs {
		if total-o.decs != 1 || (o.decs > 0 && o.now-o.lastDec < o.interval) {
			o.t.Fatalf("%d decreases at %d, the last at %d, minimum interval %d", total-o.decs, o.now, o.lastDec, o.interval)
		}
		o.decs, o.lastDec = total, o.now
	}
	for _, row := range o.e.RateGate().Snapshot().PerTenant {
		if row.RefusedTotal() != o.refused[row.Tenant] {
			o.t.Fatalf("tenant %s: %d gate refusals, %d 53M02 replies", row.Tenant, row.RefusedTotal(), o.refused[row.Tenant])
		}
	}
}

func (o *limitOps) moved(m *limitOpsMoved) {
	o.opsRig.moved(&m.opsMoved)
	l := o.limitBooks()
	for i, v := range l.Decreases {
		m.decreases[i] += v
	}
	m.increases += l.Increases
	m.heldFloor += l.Held[admission.LimitHeldFloor]
	m.heldIntvl += l.Held[admission.LimitHeldInterval]
	m.errorReplies += l.NotSignal[admission.NotSignalErrorReply]
	m.clientGone += l.NotSignal[admission.NotSignalClient]
	g := o.e.RateGate().Snapshot()
	m.gateRefused += g.Refused[admission.GateRefusedRate]
	m.gateAllowed += g.Allows
	m.retriedAfterError += o.stale
}

func runLimitOpsSequence(t *testing.T, seed uint64, m *limitOpsMoved) {
	t.Helper()
	o := newLimitOpsRig(t, seed)
	defer func() {
		if t.Failed() {
			t.Logf("seed %d trail:\n%s", seed, joinLines(o.trail))
		}
	}()
	for range opsPerSequence {
		o.step(o.chooseOp())
	}
	o.drain()
	if l := o.limitBooks(); l.Outstanding != 0 || l.Sent != limitEnds(l) {
		t.Fatalf("after the drain: %d statements, %d outcomes, %d outstanding", l.Sent, limitEnds(l), l.Outstanding)
	}
	o.moved(m)
}

// TestJoinLimitRandomFlightsRetriesGateArrivalsAndBreakerTransitionsKeepTheInvariantsAndTheLimitsBooks
// proves randomized sequences combining coalesced flights, retries, rate-gate
// arrivals, and breaker transitions preserve Engine.Invariants, Quiesce, and
// limit book conservation while exercising every tracked interaction.
func TestJoinLimitRandomFlightsRetriesGateArrivalsAndBreakerTransitionsKeepTheInvariantsAndTheLimitsBooks(t *testing.T) {
	n := limitOpsSequences
	if testing.Short() {
		n = limitOpsSequencesShort
	}
	var m limitOpsMoved
	for seed := range n {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) { runLimitOpsSequence(t, uint64(seed), &m) })
		if t.Failed() {
			return
		}
	}
	t.Logf("%d sequences: %+v", n, m)
	for name, v := range map[string]int64{"retries granted": m.asked, "flights expired": m.expired, "held flights promoted": m.promoted,
		"promotions refused at an open breaker": m.promotedRefused, "pool breaker flushes": m.flushed, "handoffs": m.handoffs,
		"latency decreases": m.decreases[admission.CauseLatency], "timeout decreases": m.decreases[admission.CauseTimeout],
		"connection decreases": m.decreases[admission.CauseConnection], "increases": m.increases, "decreases held at the floor": m.heldFloor,
		"decreases held by the interval": m.heldIntvl, "error replies": m.errorReplies, "statements ended by their client": m.clientGone,
		"gate refusals": m.gateRefused, "gate allows": m.gateAllowed, "retries granted after an error the flight stored": m.retriedAfterError} {
		if v == 0 {
			t.Errorf("%s never happened over %d sequences: the generator does not reach the combination", name, n)
		}
	}
}
