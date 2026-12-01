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

type samplingReports uint8

const (
	reportLeases samplingReports = iota
	reportAdaptiveLimit
	reportSetLimit
)

func (m samplingReports) String() string {
	switch m {
	case reportAdaptiveLimit:
		return "leases and adaptive limit"
	case reportSetLimit:
		return "leases and set limit"
	}
	return "leases"
}

type samplingPair struct {
	plain   *Queues
	fair    *Queues
	reports samplingReports
	signals *rand.Rand
	conns   [samplingConns]samplingConn
	trail   []string
}

func newSamplingPair(t *testing.T, rule RuleKind, lifo LIFOMode, reports samplingReports, seed uint64) *samplingPair {
	t.Helper()
	cfg := Config{Rule: rule, LIFO: lifo, Capacity: 64, TenantCapacity: 32, MaxTenants: 4}
	f, err := NewFair(FairConfig{Limit: samplingConns, MaxLeases: samplingConns})
	if err != nil {
		t.Fatal(err)
	}
	fair := mustNew(t, cfg)
	fair.SetDispatcher(f)
	if reports == reportAdaptiveLimit {
		l, err := NewLimit(LimitConfig{Adaptive: true, Floor: samplingConns, Ceiling: samplingConns})
		if err != nil {
			t.Fatal(err)
		}
		if !fair.SetAdaptive(l) {
			t.Fatal("premise: the adaptive limit attaches")
		}
	}
	return &samplingPair{
		plain: mustNew(t, cfg), fair: fair, reports: reports,
		signals: rand.New(rand.NewPCG(seed, 11)),
	}
}

func (p *samplingPair) reportStart(now Time) error {
	if !p.fair.LeaseStart(now, samplingTenant) {
		return fmt.Errorf("at %d lease start refused", now)
	}
	if p.reports == reportAdaptiveLimit {
		p.fair.LimitSent(now)
	}
	return nil
}

func (p *samplingPair) reportEnd(now Time) error {
	switch p.reports {
	case reportAdaptiveLimit:
		p.reportLimitOutcome(now)
	case reportSetLimit:
		if !p.fair.SetLimit(now, samplingConns) {
			return fmt.Errorf("at %d set limit refused", now)
		}
	}
	if !p.fair.LeaseEnd(now, samplingTenant) {
		return fmt.Errorf("at %d lease end refused", now)
	}
	return nil
}

func (p *samplingPair) reportLimitOutcome(now Time) {
	switch p.signals.IntN(5) {
	case 0:
		p.fair.LimitTimeout(now)
	case 1:
		p.fair.LimitConnectionLost(now)
	case 2:
		p.fair.LimitIgnore(now, NotSignalClient)
	case 3:
		p.fair.LimitSample(now, 2*DefaultLimitThreshold, false)
	default:
		p.fair.LimitSample(now, samplingService, false)
	}
}

func (p *samplingPair) sweepDue(now Time) {
	for _, q := range []*Queues{p.plain, p.fair} {
		if n := q.Next(); n != 0 && n <= now {
			q.Sweep(now)
		}
	}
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
		if err := p.reportStart(now); err != nil {
			return err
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
		if err := p.reportEnd(now); err != nil {
			return err
		}
		p.note("%d lease end", now)
	}
	return nil
}

func runSamplingPair(t *testing.T, rule RuleKind, lifo LIFOMode, reports samplingReports, seed uint64) (int64, error) {
	p := newSamplingPair(t, rule, lifo, reports, seed)
	r := rand.New(rand.NewPCG(seed, 7))
	gap := func() Time { return Time(1+r.IntN(5)) * Millisecond / 2 }
	arrival, id := gap(), int64(0)
	for range samplingEvents {
		now := p.nextEvent(arrival)
		p.sweepDue(now)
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
	if err := p.limitMoved(); err != nil {
		return 0, err
	}
	return a[ReasonRule], nil
}

func (p *samplingPair) limitMoved() error {
	if p.reports != reportAdaptiveLimit {
		return nil
	}
	s := p.fair.Adaptive().Snapshot()
	if s.Sent == 0 || s.SamplesUnder == 0 || s.SamplesOver == 0 || s.Timeouts == 0 || s.ConnLost == 0 {
		return fmt.Errorf("the adaptive limit did not see every signal: %+v", s)
	}
	if s.Limit != samplingConns {
		return fmt.Errorf("the adaptive limit moved to %d", s.Limit)
	}
	return nil
}

// TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds proves that reporting
// LeaseStart and LeaseEnd on a single-tenant fair queue produces the same pops,
// sheds, and next deadlines as an identical queue with no lease reports across
// FIFO, timeout, and control-law rules under LIFO off and adaptive LIFO.
func TestLeaseAccountingNeverChangesWhatTheQueueRuleSheds(t *testing.T) {
	assertReportsNeverChangeWhatTheQueueRuleSheds(t, reportLeases)
}

// TestLimitReportsNeverChangeWhatTheQueueRuleSheds proves that reporting
// adaptive-limit signals (LimitSent, LimitSample, LimitTimeout,
// LimitConnectionLost, and LimitIgnore) with a fixed limit produces the same
// pops, sheds, and next deadlines as a plain queue without lease or limit
// reports.
func TestLimitReportsNeverChangeWhatTheQueueRuleSheds(t *testing.T) {
	assertReportsNeverChangeWhatTheQueueRuleSheds(t, reportAdaptiveLimit)
}

// TestSetLimitNeverChangesWhatTheQueueRuleSheds proves that calling SetLimit
// at lease ends without changing the limit produces the same pops, sheds, and
// next deadlines as a plain queue without lease or limit reports.
func TestSetLimitNeverChangesWhatTheQueueRuleSheds(t *testing.T) {
	assertReportsNeverChangeWhatTheQueueRuleSheds(t, reportSetLimit)
}

func assertReportsNeverChangeWhatTheQueueRuleSheds(t *testing.T, reports samplingReports) {
	t.Helper()
	for _, rule := range fairRules() {
		for _, lifo := range []LIFOMode{LIFOOff, LIFOAdaptive} {
			ruleSheds := int64(0)
			for seed := range uint64(samplingSeeds) {
				n, err := runSamplingPair(t, rule, lifo, reports, seed)
				if err != nil {
					t.Fatalf("%s, %s lifo %d seed %d: %v", reports, rule, lifo, seed, err)
				}
				ruleSheds += n
			}
			if rule != RuleFIFO && ruleSheds == 0 {
				t.Fatalf("%s, %s lifo %d: the workload never made the rule shed", reports, rule, lifo)
			}
		}
	}
}
