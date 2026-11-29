package e2e

import (
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/simsrc"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
	"github.com/nickstrad/mini-gateway/internal/sim"
	"github.com/nickstrad/mini-gateway/internal/sim/simnet"
	"github.com/nickstrad/mini-gateway/internal/sim/workload"
	"github.com/nickstrad/mini-gateway/internal/testclient"
)

const (
	fleetRedial = 10 * time.Millisecond
	maxFleetOps = 1 << 14
	// OutcomeServed records a client operation whose full sequence completed cleanly.
	OutcomeServed = "served"
	// OutcomeCut records an in-progress operation whose connection dropped mid-reply or mid-transaction.
	OutcomeCut = "cut"
	// OutcomeRefusedC records a request refused fast by a draining proxy (SQLSTATE 53M05).
	OutcomeRefusedC = "53M05"
	// OutcomeCrossed records a standalone query that crossed an idle-client close with no reply.
	OutcomeCrossed = "crossed"
)

// FleetClientSpec defines one simulated client's tenant, instance assignment, schedule,
// reconnection behaviour, and SQL generator for a fleet scenario.
type FleetClientSpec struct {
	Tenant    int
	Instance  int
	Pinned    bool
	Start     time.Duration
	Until     time.Duration
	Think     time.Duration
	Count     int
	SQL       func(client, op int) []string
	Reconnect bool
	Vanish    bool
	Jitter    time.Duration
	Rehome    time.Duration
}

// FleetOp records the timing, target instance, outcome, and reply summary of one client operation.
type FleetOp struct {
	Start    sim.Time
	Done     sim.Time
	Instance int
	Outcome  string
	Steps    int
	Rows     string
}

// FleetClientResult holds all operations and connection counters recorded by one fleet client.
type FleetClientResult struct {
	Ops        []FleetOp
	Connects   int64
	Refused    int64
	Reconnects int64
	Overflow   int64
}

// Count returns how many recorded operations in r ended with the given outcome string.
func (r FleetClientResult) Count(outcome string) int {
	n := 0
	for _, op := range r.Ops {
		if op.Outcome == outcome {
			n++
		}
	}
	return n
}

type fleetClient struct {
	r        *FleetResult
	idx      int
	spec     FleetClientSpec
	res      *FleetClientResult
	inst     int
	tried    int
	end      *simnet.End
	sess     testclient.Session
	out      []byte
	buf      [proxy.MaxRead]byte
	ready    bool
	stopped  bool
	op       *FleetOp
	steps    []string
	step     int
	code     string
	inTx     bool
	timer    sim.Timer
	n        int
	gotReply bool
	home     int
	since    sim.Time
}

// SpreadInstance assigns client index client round-robin across n fleet instances.
func SpreadInstance(client, n int) int { return client % n }

func (r *FleetResult) startClients() {
	r.Clients = make([]FleetClientResult, len(r.Spec.Clients))
	n := len(r.Fleet.Proxies)
	r.clients = r.clients[:0]
	r.rng = r.Fleet.S.Stream("e2e/fleet-clients")
	for i, cs := range r.Spec.Clients {
		inst := SpreadInstance(i, n)
		if cs.Pinned {
			inst = cs.Instance % n
		}
		c := &fleetClient{r: r, idx: i, spec: cs, res: &r.Clients[i], inst: inst, home: inst}
		r.clients = append(r.clients, c)
		c.timer = r.Fleet.S.At(sim.Time(cs.Start), c.dial)
	}
}

func (r *FleetResult) stopClients() {
	for _, c := range r.clients {
		c.stopWhenIdle()
	}
}

func (c *fleetClient) addr() string {
	if c.r.Spec.Arm.Direct {
		return c.r.Fleet.Fake.Addr()
	}
	return c.r.Fleet.Addr(c.inst)
}

func (c *fleetClient) dial() {
	if c.stopped {
		return
	}
	c.ready, c.sess, c.out, c.inTx = false, testclient.Session{}, nil, false
	c.res.Connects++
	c.end = c.r.Fleet.Net.Dial(c.addr(), proxysim.NetOptions(), simnet.HandlerFunc(c.onEvent))
}

func (c *fleetClient) onEvent(e *simnet.End, ev simnet.Event) {
	if e != c.end {
		return
	}
	switch ev {
	case simnet.EvConnected:
		c.tried = 0
		c.since = c.r.Fleet.S.Now()
		params := []testclient.Param{{Name: "user", Value: proxysim.TenantName(c.spec.Tenant)}, {Name: "database", Value: proxysim.Database}}
		c.send(c.sess.Startup(nil, params))
	case simnet.EvRefused:
		c.refused()
	case simnet.EvReset:
		c.lost()
	case simnet.EvReadable:
		c.read()
	case simnet.EvWritable:
		c.flush()
	}
}

func (c *fleetClient) send(b []byte) {
	c.out = append(c.out, b...)
	c.flush()
}

func (c *fleetClient) flush() {
	if len(c.out) == 0 || c.end == nil {
		return
	}
	n, err := c.end.Write(c.out)
	if err != nil {
		c.lost()
		return
	}
	c.out = c.out[n:]
	if len(c.out) > 0 {
		c.end.WaitWritable()
	}
}

func (c *fleetClient) read() {
	for c.end != nil {
		n, err := c.end.Read(c.buf[:])
		if n > 0 {
			c.sess.Feed(c.buf[:n])
			if !c.drain() {
				return
			}
			continue
		}
		if err == io.EOF || (err != nil && !errors.Is(err, simnet.ErrNotConnected)) {
			c.lost()
		}
		return
	}
}

func (c *fleetClient) drain() bool {
	for c.end != nil {
		m, ok, err := c.sess.Next()
		if err != nil {
			c.lost()
			return false
		}
		if !ok {
			return true
		}
		c.gotReply = true
		switch m.Type {
		case testclient.MsgError:
			if c.code == "" {
				c.code = m.Code
			}
		case testclient.MsgDataRow:
			if c.op != nil {
				for _, v := range m.Values {
					c.op.Rows += string(v) + ";"
				}
			}
		case testclient.MsgCommand:
			if c.op != nil {
				c.op.Rows += m.Tag + "|"
			}
		case testclient.MsgReady:
			if !c.ready {
				c.ready = true
				c.next()
				continue
			}
			c.inTx = m.Status != 'I'
			c.stepDone()
		}
	}
	return false
}

func (c *fleetClient) next() {
	if c.stopped || c.op != nil {
		if c.op != nil && c.ready {
			c.sendStep()
		}
		return
	}
	now := time.Duration(c.r.Fleet.S.Now())
	if (c.spec.Count > 0 && c.n >= c.spec.Count) || (c.spec.Until > 0 && now >= c.spec.Until) || len(c.res.Ops) >= maxFleetOps {
		c.finish()
		return
	}
	if c.spec.Rehome > 0 && c.inst != c.home && c.r.Fleet.S.Now().Sub(c.since) >= c.spec.Rehome {
		c.rehome()
		return
	}
	think := c.spec.Think
	if c.spec.Jitter > 0 {
		think += time.Duration(c.r.rng.Int64N(int64(c.spec.Jitter)))
	}
	c.timer = c.r.Fleet.S.After(think, c.newOp)
}

func (c *fleetClient) rehome() {
	c.send(testclient.EncodeTerminate(nil))
	_ = c.end.Close()
	c.end = nil
	c.inst = c.home
	c.res.Reconnects++
	c.timer = c.r.Fleet.S.After(fleetRedial, c.dial)
}

func (c *fleetClient) newOp() {
	if c.stopped || c.end == nil || !c.ready {
		return
	}
	c.steps = c.spec.SQL(c.idx, c.n)
	c.n++
	c.step = 0
	c.op = &FleetOp{Start: c.r.Fleet.S.Now(), Instance: c.inst}
	c.sendStep()
}

func (c *fleetClient) sendStep() {
	c.code = ""
	c.gotReply = false
	c.send(c.sess.Query(nil, c.steps[c.step]))
}

func (c *fleetClient) stepDone() {
	if c.op == nil {
		return
	}
	if c.code != "" {
		c.end_(c.code)
		return
	}
	c.step++
	c.op.Steps = c.step
	if c.step < len(c.steps) {
		c.sendStep()
		return
	}
	c.end_(OutcomeServed)
}

func (c *fleetClient) end_(outcome string) {
	c.op.Outcome, c.op.Done = outcome, c.r.Fleet.S.Now()
	c.res.Ops = append(c.res.Ops, *c.op)
	c.op = nil
	if outcome == OutcomeRefusedC {
		c.res.Refused++
	}
	if c.inTx && outcome != OutcomeServed {
		c.send(c.sess.Query(nil, "ROLLBACK"))
		c.op = &FleetOp{Start: c.r.Fleet.S.Now(), Instance: c.inst}
		c.steps, c.step = []string{"ROLLBACK"}, 0
		return
	}
	c.next()
}

func (c *fleetClient) lost() {
	if c.end == nil {
		return
	}
	_ = c.end.Close()
	c.end = nil
	if c.op != nil {
		c.op.Outcome, c.op.Done = OutcomeCut, c.r.Fleet.S.Now()
		// A non-transactional query whose socket closed before any reply byte arrived
		// crossed an idle-client close rather than being cut mid-answer.
		if !c.inTx && !c.gotReply {
			c.op.Outcome = OutcomeCrossed
		}
		c.res.Ops = append(c.res.Ops, *c.op)
		c.op = nil
	}
	if c.stopped || !c.spec.Reconnect {
		c.stopped = true
		return
	}
	c.moveOn()
}

func (c *fleetClient) refused() {
	if c.end == nil {
		return
	}
	c.end = nil
	if c.stopped {
		return
	}
	c.tried++
	if c.tried >= len(c.r.Fleet.Proxies) {
		c.tried = 0
		c.timer = c.r.Fleet.S.After(fleetRedial, c.moveOn)
		return
	}
	c.moveOn()
}

func (c *fleetClient) moveOn() {
	if c.stopped {
		return
	}
	if !c.spec.Pinned {
		c.inst = (c.inst + 1) % len(c.r.Fleet.Proxies)
	}
	c.res.Reconnects++
	c.timer = c.r.Fleet.S.After(fleetRedial, c.dial)
}

func (c *fleetClient) finish() {
	c.stopped = true
	c.timer.Cancel()
	if c.end == nil {
		return
	}
	if !c.spec.Vanish {
		c.send(testclient.EncodeTerminate(nil))
	}
	_ = c.end.Close()
	c.end = nil
}

func (c *fleetClient) stopWhenIdle() {
	if c.stopped {
		return
	}
	c.spec.Until = 1
	if c.op == nil {
		c.finish()
	}
}

// ClientTotals aggregates served, cut, 53M05-refused, and other operation counts across all clients.
func (r *FleetResult) ClientTotals() (served, cut, refused, other int) {
	for _, cr := range r.Clients {
		for _, op := range cr.Ops {
			switch op.Outcome {
			case OutcomeServed:
				served++
			case OutcomeCut:
				cut++
			case OutcomeCrossed:
				other++
			case OutcomeRefusedC:
				refused++
			default:
				other++
			}
		}
	}
	return
}

func (r *FleetResult) clientSource() obs.Source {
	return obs.NewSource(obs.ComponentWorkload, simsrc.WorkloadMetrics(), r.WorkloadSnapshot, simsrc.MapWorkload)
}

// WorkloadSnapshot builds a workload.Snapshot summarizing all fleet clients for CSV observability.
func (r *FleetResult) WorkloadSnapshot() workload.Snapshot {
	tenants := make([]workload.TenantSnapshot, max(r.Spec.Tenants, proxysim.DefaultTenants))
	lat := make([]*obs.Histogram, len(tenants))
	for i := range tenants {
		tenants[i].Name = proxysim.TenantName(i)
		lat[i] = obs.NewDurationHistogram()
	}
	out := workload.Snapshot{Clients: int64(len(r.Spec.Clients))}
	for i, cs := range r.Spec.Clients {
		if i >= len(r.Clients) {
			break
		}
		res := r.Clients[i]
		k := cs.Tenant % len(tenants)
		t := &tenants[k]
		if i < len(r.clients) && r.clients[i].stopped {
			out.Finished++
		}
		t.Connects += res.Connects
		t.Reconnects += res.Reconnects
		for _, op := range res.Ops {
			t.Intended++
			t.Sent++
			switch op.Outcome {
			case OutcomeServed:
				t.OK++
				lat[k].Record(int64(op.Done.Sub(op.Start)))
			case OutcomeCut:
				t.Lost++
			default:
				t.Errors++
				addCode(t, op.Outcome)
			}
		}
	}
	for i := range tenants {
		tenants[i].Latency = lat[i].Snapshot()
		tenants[i].LatencyFromSend = tenants[i].Latency
	}
	out.Tenants = tenants
	return out
}

func readSQL(key string) func(int, int) []string {
	return func(int, int) []string { return []string{"SELECT v FROM kv WHERE k = '" + key + "'"} }
}

func txSQL(statements int) func(int, int) []string {
	return func(c, op int) []string {
		out := []string{"BEGIN"}
		for i := range statements {
			out = append(out, "SELECT v FROM kv WHERE k = '"+key(c%4, string(rune('a'+i%2)))+"'")
		}
		return append(out, "COMMIT")
	}
}

func mixedSQL(c, op int) []string {
	if op%3 == 2 {
		return txSQL(2)(c, op)
	}
	return []string{read(c%4, "a")}
}

func joinCodes(r FleetClientResult) string {
	var parts []string
	for _, op := range r.Ops {
		parts = append(parts, op.Outcome)
	}
	return strings.Join(slices.Compact(parts), ",")
}
