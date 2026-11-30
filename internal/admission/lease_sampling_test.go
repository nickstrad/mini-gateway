package admission

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

const (
	samplingConns   = 4
	samplingService = 10 * Millisecond
	samplingReset   = 2 * Millisecond
	samplingEvents  = 3000
	samplingSeeds   = 60
	samplingTenant  = "a"
)

type samplingConn struct {
	busyUntil Time
	idleAt    Time
}

type samplingPair struct {
	plain *Queues
	fair  *Queues
	conns [samplingConns]samplingConn
	trail []string
}

func newSamplingPair(t *testing.T, rule RuleKind, lifo LIFOMode) *samplingPair {
	t.Helper()
	cfg := Config{Rule: rule, LIFO: lifo, Capacity: 64, TenantCapacity: 32, MaxTenants: 4}
	f, err := NewFair(FairConfig{Limit: samplingConns, MaxLeases: samplingConns})
	if err != nil {
		t.Fatal(err)
	}
	fair := mustNew(t, cfg)
	fair.SetDispatcher(f)
	return &samplingPair{plain: mustNew(t, cfg), fair: fair}
}

func (p *samplingPair) note(format string, args ...any) {
	p.trail = append(p.trail, fmt.Sprintf(format, args...))
	if len(p.trail) > 12 {
		p.trail = p.trail[1:]
	}
}

func (p *samplingPair) fail(err error) error {
	return fmt.Errorf("%w\nlast events:\n%s", err, strings.Join(p.trail, "\n"))
}

func (p *samplingPair) agree() error {
	for {
		a, okA := p.plain.TakeShed()
		b, okB := p.fair.TakeShed()
		if a != b || okA != okB {
			return fmt.Errorf("shed without leases %+v (%v), with leases %+v (%v)", a, okA, b, okB)
		}
		if !okA {
			break
		}
		p.note("shed %d", a.ID)
	}
	if a, b := p.plain.Next(), p.fair.Next(); a != b {
		return fmt.Errorf("next deadline without leases %d, with leases %d", a, b)
	}
	return nil
}

func (p *samplingPair) lend(now Time) error {
	for i := range p.conns {
		c := &p.conns[i]
		if c.busyUntil != 0 || c.idleAt != 0 {
			continue
		}
		a, okA := p.plain.Pop(now)
		b, okB := p.fair.Pop(now)
		if a != b || okA != okB {
			return fmt.Errorf("at %d pop without leases %d (%v), with leases %d (%v)", now, a, okA, b, okB)
		}
		if !okA {
			return nil
		}
		if !p.fair.LeaseStart(now, samplingTenant) {
			return fmt.Errorf("at %d lease start refused", now)
		}
		p.note("%d lend %d", now, a)
		c.busyUntil = now + samplingService
	}
	return nil
}

func (p *samplingPair) nextEvent(arrival Time) Time {
	at := arrival
	if n := p.plain.Next(); n != 0 && n < at {
		at = n
	}
	for _, c := range p.conns {
		for _, v := range []Time{c.busyUntil, c.idleAt} {
			if v != 0 && v < at {
				at = v
			}
		}
	}
	return at
}

func (p *samplingPair) endLeases(now Time) error {
	for i := range p.conns {
		c := &p.conns[i]
		if c.idleAt != 0 && c.idleAt <= now {
			c.idleAt = 0
		}
		if c.busyUntil != now {
			continue
		}
		c.busyUntil, c.idleAt = 0, now+samplingReset
		if !p.fair.LeaseEnd(now, samplingTenant) {
			return fmt.Errorf("at %d lease end refused", now)
		}
		p.note("%d lease end", now)
	}
	return nil
}

func runSamplingPair(t *testing.T, rule RuleKind, lifo LIFOMode, seed uint64) (int64, error) {
	p := newSamplingPair(t, rule, lifo)
	r := rand.New(rand.NewPCG(seed, 7))
	gap := func() Time { return Time(1+r.IntN(5)) * Millisecond / 2 }
	arrival, id := gap(), int64(0)
	for range samplingEvents {
		now := p.nextEvent(arrival)
		p.plain.Sweep(now)
		p.fair.Sweep(now)
		if err := p.endLeases(now); err != nil {
			return 0, p.fail(err)
		}
		if now == arrival {
			id++
			okA, okB := p.plain.Push(now, samplingTenant, id), p.fair.Push(now, samplingTenant, id)
			if okA != okB {
				return 0, p.fail(fmt.Errorf("at %d push %d without leases %v, with leases %v", now, id, okA, okB))
			}
			p.note("%d push %d", now, id)
			arrival = now + gap()
		}
		if err := p.agree(); err != nil {
			return 0, p.fail(err)
		}
		if err := p.lend(now); err != nil {
			return 0, p.fail(err)
		}
		if err := p.agree(); err != nil {
			return 0, p.fail(err)
		}
	}
	a, b := p.plain.Snapshot().Shed, p.fair.Snapshot().Shed
	if a != b {
		return 0, fmt.Errorf("shed counts without leases %v, with leases %v", a, b)
	}
	return a[ReasonRule], nil
}

func TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds(t *testing.T) {
	for _, rule := range fairRules() {
		for _, lifo := range []LIFOMode{LIFOOff, LIFOAdaptive} {
			ruleSheds := int64(0)
			for seed := range uint64(samplingSeeds) {
				n, err := runSamplingPair(t, rule, lifo, seed)
				if err != nil {
					t.Fatalf("%s lifo %d seed %d: %v", rule, lifo, seed, err)
				}
				ruleSheds += n
			}
			if rule != RuleFIFO && ruleSheds == 0 {
				t.Fatalf("%s lifo %d: the workload never made the rule shed", rule, lifo)
			}
		}
	}
}
