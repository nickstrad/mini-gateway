package e2e

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
	"github.com/nickstrad/mini-gateway/internal/retry"
	"github.com/nickstrad/mini-gateway/internal/sim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
)

const (
	// FleetRetryScenario is the scenario directory name for the 3-instance retry storm.
	FleetRetryScenario = "fleet-retry-storm"
	// FleetRetryFloor is the fleet-wide retry floor divided across instances in base runs.
	FleetRetryFloor = retry.DefaultFloorTokens
	// FleetRetryWindow is the tumbling window length for retry-budget window accounting.
	FleetRetryWindow = time.Second
	// FleetRetryStormAt is the virtual time when the relay fault storm starts.
	FleetRetryStormAt = 1050 * time.Millisecond
	// FleetRetryStormFor is the duration of the relay fault storm.
	FleetRetryStormFor = time.Second
	// FleetRetryRecovery is the virtual time after which clients verify clean recovery.
	FleetRetryRecovery    = 7300 * time.Millisecond
	fleetRetryPerInstance = 8
	fleetRetryClients     = fleetRetryPerInstance * FleetN
	fleetRetryTenants     = 4
	fleetRetryBudget      = 4 * FleetN
	fleetRetryRate        = 1500
	fleetRetryMax         = 120
	fleetRetryWarmUp      = 60 * time.Millisecond
	fleetRetryBursts      = 8
	fleetRetryFirstBurst  = 100 * time.Millisecond
	fleetRetryBurstEvery  = 50 * time.Millisecond
	fleetRetrySpendAfter  = 20 * time.Millisecond
	fleetRetrySpendFor    = 5 * time.Millisecond
	fleetRetryUntil       = 7500 * time.Millisecond
	fleetRetryMaxWindows  = 64
	fleetRetryStatement   = 5 * time.Second
	fleetRetryStormEnd    = 2300 * time.Millisecond
	fleetRetryFastShed    = 10 * time.Millisecond
	fleetRetrySlowMargin  = 100 * time.Millisecond
	fleetRetrySettle      = time.Second
)

type retryPoint struct {
	A, R, L, Cap, Floor int64
}

func (p retryPoint) draw() int64 { return p.R*retry.WithdrawTenths - p.A*retry.DepositTenths }

// FleetRetryWindowStat records per-instance attempts, retries, and carried credit
// for one FleetRetryWindow slice.
type FleetRetryWindowStat struct {
	From     sim.Time
	Attempts []int64
	Retries  []int64
	Carried  []int64
}

// Sum aggregates attempts, retries, and carried credit across all instances in w.
func (w FleetRetryWindowStat) Sum() (attempts, retries, carried int64) {
	for i := range w.Attempts {
		attempts += w.Attempts[i]
		retries += w.Retries[i]
		carried += w.Carried[i]
	}
	return attempts, retries, carried
}

// FleetRetry tracks per-event retry budget observations and window summaries across a fleet.
type FleetRetry struct {
	Clients     []RetryClientResult
	WantShare   int64
	FloorDraw   int64
	FloorDrawAt sim.Time
	WorstBurst  int64
	Violations  int
	First       string
	last        []retryPoint
	cur         []retryPoint
	marks       [][]retryPoint
	minD        []int64
	minDL       []int64
	fleetMinD   int64
	fleetMinDL  int64
	lastWindow  int
}

// FleetRetrySpec builds the 3-instance retry-storm scenario with a fault-injecting
// relay between the proxies and fakepg; the undivided arm gives each instance the
// full fleet retry floor.
func FleetRetrySpec(arm FleetArm) FleetSpec {
	share := int64(FleetRetryFloor / FleetN)
	if arm.Undivided {
		arm.Undivided = false
		edits := maps.Clone(arm.Edits)
		if edits == nil {
			edits = map[string]any{}
		}
		edits["retry.floor"] = FleetRetryFloor * FleetN
		arm.Edits = edits
		share = FleetRetryFloor
	}
	plan := RelayPlan{From: FleetRetryStormAt, Until: FleetRetryStormAt + FleetRetryStormFor, Pattern: StormPattern, DoomAllAt: fleetRetryDooms()}
	sp := FleetSpec{Scenario: FleetRetryScenario, Arm: arm, Budget: FleetBudget{Connections: fleetRetryBudget, RatePerS: fleetRetryRate, Max: fleetRetryMax},
		Edits: map[string]any{"retry.policy": retry.KindPreForwardOnce.String(), "retry.floor": FleetRetryFloor,
			"timeouts.statement": fleetRetryStatement.String()},
		Tenants: fleetRetryTenants, Rows: clientRows(fleetRetryClients),
		Service:  fakepg.Service{PerKind: []fakepg.KindTime{{Kind: fakepg.KindUpdate, Time: retryWriteTime}}},
		Duration: fleetRetryUntil, Flush: FleetRetryWindow, Settle: fleetRetrySettle, Relay: &plan}
	sp.OnStart = func(r *FleetResult) { startFleetRetry(r, share) }
	sp.Watch = func(r *FleetResult) error {
		if r.Retry != nil {
			r.Retry.observe(r.Fleet)
		}
		return nil
	}
	return sp
}

func fleetRetryDooms() []time.Duration {
	var out []time.Duration
	for k := range fleetRetryBursts {
		out = append(out, fleetRetryFirstBurst+time.Duration(k)*fleetRetryBurstEvery)
	}
	return out
}

func fleetRetryPhases(spender bool) []Phase {
	out := []Phase{{0, fleetRetryWarmUp}}
	if spender {
		for _, at := range fleetRetryDooms() {
			from := at + fleetRetrySpendAfter
			out = append(out, Phase{from, from + fleetRetrySpendFor})
		}
	}
	return append(out, Phase{FleetRetryStormAt, fleetRetryStormEnd}, Phase{FleetRetryRecovery, fleetRetryUntil})
}

func startFleetRetry(r *FleetResult, share int64) {
	f := r.Fleet
	n := len(f.Proxies)
	st := &FleetRetry{Clients: make([]RetryClientResult, fleetRetryClients), WantShare: share, minD: make([]int64, n), minDL: make([]int64, n),
		cur: make([]retryPoint, n), lastWindow: int((r.Spec.Duration + r.Spec.settle()) / FleetRetryWindow)}
	st.last = st.read(f, make([]retryPoint, n))
	st.marks = [][]retryPoint{clonePoints(st.last)}
	for i, p := range st.last {
		st.minDL[i] = p.L
		st.fleetMinDL += p.L
	}
	r.Retry = st
	for i := range fleetRetryClients {
		c := &retryClient{s: f.S, net: f.Net, addr: f.Addr(SpreadInstance(i, n)), opts: proxysim.NetOptions(), idx: i, tenant: i % fleetRetryTenants,
			phases: fleetRetryPhases(i < n), gap: retryClientGap + time.Duration(i)*time.Millisecond, res: &st.Clients[i]}
		c.start()
	}
}

func clonePoints(p []retryPoint) []retryPoint { return append([]retryPoint(nil), p...) }

func (st *FleetRetry) read(f *proxysim.Fleet, into []retryPoint) []retryPoint {
	for i, h := range f.Proxies {
		s, ok := h.Engine.RetrySnapshot()
		if !ok {
			st.violate(fmt.Sprintf("instance %d runs no retry core", i))
		}
		into[i] = retryPoint{A: s.Attempts, R: s.Retries, L: s.Level.Value, Cap: s.Cap, Floor: s.Floor}
	}
	return into
}

func (st *FleetRetry) violate(msg string) {
	if st.Violations == 0 {
		st.First = msg
	}
	st.Violations++
}

func (st *FleetRetry) observe(f *proxysim.Fleet) {
	now := f.S.Now()
	cur := st.read(f, st.cur)
	k := min(int(time.Duration(now)/FleetRetryWindow), st.lastWindow)
	for len(st.marks) <= k {
		if len(st.marks) >= fleetRetryMaxWindows {
			st.violate(fmt.Sprintf("more than %d windows of %s", fleetRetryMaxWindows, FleetRetryWindow))
			break
		}
		st.marks = append(st.marks, clonePoints(st.last))
	}
	var fleetD, fleetL, fleetCap int64
	for i, p := range cur {
		d := p.draw()
		st.minD[i] = min(st.minD[i], d)
		st.minDL[i] = min(st.minDL[i], d+p.L)
		switch {
		case p.L > p.Cap:
			st.violate(fmt.Sprintf("instance %d at %s: level %d tenths above the cap %d", i, time.Duration(now), p.L, p.Cap))
		case d > st.minDL[i]:
			st.violate(fmt.Sprintf("instance %d at %s: a window drew %d tenths beyond its deposits, more than the %d carried into it", i,
				time.Duration(now), d-st.minD[i], st.minDL[i]-st.minD[i]))
		case d-st.minD[i] > p.Cap:
			st.violate(fmt.Sprintf("instance %d at %s: a window drew %d tenths beyond its deposits, above the cap %d", i, time.Duration(now),
				d-st.minD[i], p.Cap))
		case d > p.Floor:
			st.violate(fmt.Sprintf("instance %d at %s: %d retries for %d first attempts, beyond the floor %d tenths", i, time.Duration(now), p.R, p.A,
				p.Floor))
		}
		fleetD += d
		fleetL += p.L
		fleetCap += p.Cap
	}
	if fleetD > st.FloorDraw {
		st.FloorDraw, st.FloorDrawAt = fleetD, now
	}
	st.fleetMinD = min(st.fleetMinD, fleetD)
	st.fleetMinDL = min(st.fleetMinDL, fleetD+fleetL)
	st.WorstBurst = max(st.WorstBurst, fleetD-st.fleetMinD)
	if fleetD > st.fleetMinDL || fleetD-st.fleetMinD > fleetCap {
		st.violate(fmt.Sprintf("fleet at %s: a window drew %d tenths beyond its deposits; carried %d, caps %d", time.Duration(now),
			fleetD-st.fleetMinD, st.fleetMinDL-st.fleetMinD, fleetCap))
	}
	st.last, st.cur = cur, st.last
}

// Windows returns per-window retry accounting slices derived from recorded boundary marks.
func (st *FleetRetry) Windows() []FleetRetryWindowStat {
	var out []FleetRetryWindowStat
	for k, start := range st.marks {
		end := st.last
		if k+1 < len(st.marks) {
			end = st.marks[k+1]
		}
		w := FleetRetryWindowStat{From: sim.Time(time.Duration(k) * FleetRetryWindow)}
		for i := range start {
			w.Attempts = append(w.Attempts, end[i].A-start[i].A)
			w.Retries = append(w.Retries, end[i].R-start[i].R)
			w.Carried = append(w.Carried, start[i].L)
		}
		out = append(out, w)
	}
	return out
}

// FleetFloorTenths returns the fleet retry floor expressed in tenths of a token.
func (st *FleetRetry) FleetFloorTenths() int64 { return FleetRetryFloor * retry.WithdrawTenths }

// Final returns the last observed retry-budget state for each instance.
func (st *FleetRetry) Final() []retryPoint { return st.last }

func checkFleetRetry(r *FleetResult) error {
	if r.Retry == nil || r.Relay == nil {
		return failf("the retry storm did not start (state %v, relay %v)", r.Retry != nil, r.Relay != nil)
	}
	for _, check := range []func(*FleetResult) error{checkFleetConfigTookEffect, checkFleetRetryConfig, checkFleetRetryProduct,
		checkFleetRetryPerInstance, checkFleetRetryWindows, checkFleetFloor, checkFleetRetryMoved} {
		if err := check(r); err != nil {
			return err
		}
	}
	return nil
}

func checkFleetRetryConfig(r *FleetResult) error {
	n := int64(len(r.Fleet.Proxies))
	for i, h := range r.Fleet.Proxies {
		c := h.Engine.Config().Retry
		if c.Kind != retry.KindPreForwardOnce || c.FloorTokens != r.Retry.WantShare || c.CapTokens != retry.DefaultCapTokens {
			return failf("instance %d retry policy %v floor %d cap %d, want pre-forward-once with the floor share %d and the default cap %d", i, c.Kind,
				c.FloorTokens, c.CapTokens, r.Retry.WantShare, retry.DefaultCapTokens)
		}
		if f := r.Files[i]; int64(f.Fleet.Instances) != n || f.RetryFloorPerInstance() != r.Retry.WantShare {
			return failf("instance %d declares %d instances and the floor share %d", i, f.Fleet.Instances, f.RetryFloorPerInstance())
		}
	}
	return nil
}

func fleetRetryForbidden(e proxy.Snapshot) int64 {
	var n int64
	for id, v := range e.RetryRows {
		if v > 0 && pgwire.ErrRowID(id).ProxyRetry() == pgwire.ProxyRetryNever {
			n += v
		}
	}
	return n
}

func checkFleetRetryProduct(r *FleetResult) error {
	for i, e := range r.Engines() {
		if n := fleetRetryForbidden(e); n > 0 {
			return failf("instance %d: %d retries on error rows that never allow one: %v", i, n, e.RetryRows)
		}
	}
	log := r.Fleet.Fake.WriteLog()
	if len(log) >= fleetLogCap {
		return failf("write log full: %d records", fleetLogCap)
	}
	applied := map[string]int{}
	for _, rec := range log {
		applied[rec.Text]++
	}
	for text, n := range applied {
		if n > 1 {
			return failf("statement applied %d times: %s", n, text)
		}
	}
	var ops, ok int
	for _, c := range r.Retry.Clients {
		if c.Overflow > 0 {
			return failf("client error log overflowed")
		}
		for _, o := range c.Ops {
			ops++
			if o.OK {
				ok++
				if applied[o.Text] != 1 {
					return failf("acknowledged statement applied %d times: %s", applied[o.Text], o.Text)
				}
			}
		}
	}
	if ops == 0 || ok == 0 {
		return failf("%d operations, %d acknowledged", ops, ok)
	}
	if err := checkFleetRetryFast(r); err != nil {
		return err
	}
	rr := &RetryRun{Spec: RetrySpec{Recovery: FleetRetryRecovery}, Clients: r.Retry.Clients}
	return rr.checkRecovery()
}

func checkFleetRetryFast(r *FleetResult) error {
	t := r.Fleet.Proxies[0].Engine.Config().Timeouts
	for i, c := range r.Retry.Clients {
		for _, e := range c.Errors {
			bound := t.Statement + fleetRetrySlowMargin
			switch e.Code {
			case "53M03":
				bound = fastBreakerBest
			case "53M01":
				bound = t.QueueWait + fleetRetryFastShed
			}
			if e.Elapsed > bound {
				return failf("client %d: %s answered after %s, bound %s", i, e.Code, e.Elapsed, bound)
			}
		}
	}
	return nil
}

func checkFleetRetryPerInstance(r *FleetResult) error {
	if st := r.Retry; st.Violations > 0 {
		return failf("%d budget violations, first: %s", st.Violations, st.First)
	}
	for i, h := range r.Fleet.Proxies {
		e := h.Engine.Snapshot()
		p, _ := h.Engine.RetrySnapshot()
		if p.Offered != e.RetryOffered || p.Retries != e.RetryAsked {
			return failf("instance %d: policy offered %d retried %d, engine %d %d", i, p.Offered, p.Retries, e.RetryOffered, e.RetryAsked)
		}
		if e.RetryPending.Value != 0 {
			return failf("instance %d: %d retries pending after the run", i, e.RetryPending.Value)
		}
		if fw := e.StagePassed[proxy.StageForward]; fw < p.Attempts || fw > p.Attempts+p.Retries-e.RetryEnds[proxy.RetryEndBreaker] {
			return failf("instance %d: %d statements forwarded for %d first attempts and %d retries (%d refused at the forward)", i, fw, p.Attempts,
				p.Retries, e.RetryEnds[proxy.RetryEndBreaker])
		}
		for _, w := range r.Retry.Windows() {
			if w.Retries[i]*retry.WithdrawTenths > w.Attempts[i]*retry.DepositTenths+w.Carried[i] || w.Carried[i] > p.Cap {
				return failf("instance %d window at %s: %d retries for %d first attempts with %d tenths carried in (cap %d)", i, time.Duration(w.From),
					w.Retries[i], w.Attempts[i], w.Carried[i], p.Cap)
			}
		}
	}
	return nil
}

// FleetRetryCapsTenths returns the sum of retry bucket caps (in tenths) across all instances.
func FleetRetryCapsTenths(r *FleetResult) int64 {
	var caps int64
	for _, p := range r.Retry.Final() {
		caps += p.Cap
	}
	return caps
}

func checkFleetRetryWindows(r *FleetResult) error {
	caps := FleetRetryCapsTenths(r)
	for _, w := range r.Retry.Windows() {
		a, rt, carried := w.Sum()
		if rt*retry.WithdrawTenths > a*retry.DepositTenths+carried || rt*retry.WithdrawTenths > a*retry.DepositTenths+caps {
			return failf("fleet window at %s: %d retries for %d first attempts with %d tenths carried in (N x cap %d)", time.Duration(w.From), rt, a,
				carried, caps)
		}
	}
	if r.Retry.WorstBurst > caps {
		return failf("the fleet drew %d tenths beyond its deposits in one window, above N x cap %d", r.Retry.WorstBurst, caps)
	}
	return nil
}

// FleetRetryShares returns the sum of per-instance retry floors (in tenths) across all instances.
func FleetRetryShares(r *FleetResult) int64 {
	var floors int64
	for _, p := range r.Retry.Final() {
		floors += p.Floor
	}
	return floors
}

func checkFleetFloor(r *FleetResult) error {
	st := r.Retry
	if st.FloorDraw > FleetRetryShares(r) || st.FloorDraw > st.FleetFloorTenths() {
		return failf("the fleet drew %d tenths beyond its deposits at %s, above the fleet floor %d tenths (shares %d)", st.FloorDraw,
			time.Duration(st.FloorDrawAt), st.FleetFloorTenths(), FleetRetryShares(r))
	}
	if st.FloorDraw <= 0 {
		return failf("the fleet never drew on its floor: the storm did not exercise it")
	}
	return nil
}

// FleetRetryRefused sums retry refusals for reason across every instance in r.
func FleetRetryRefused(r *FleetResult, reason retry.Reason) int64 {
	var n int64
	for _, h := range r.Fleet.Proxies {
		p, _ := h.Engine.RetrySnapshot()
		n += p.Refused[reason]
	}
	return n
}

func checkFleetRetryMoved(r *FleetResult) error {
	for i, h := range r.Fleet.Proxies {
		p, _ := h.Engine.RetrySnapshot()
		if p.Retries == 0 || p.Attempts == 0 {
			return failf("instance %d: %d retries for %d first attempts: the storm did not reach it", i, p.Retries, p.Attempts)
		}
	}
	for _, reason := range []retry.Reason{retry.RefusedBudget, retry.RefusedReached} {
		if FleetRetryRefused(r, reason) == 0 {
			return failf("no retry refused for %s over the fleet", reason)
		}
	}
	if s := r.Relay.Stats(); s.Dooms == 0 || s.Faulted == 0 {
		return failf("the relay faulted %d queries and doomed %d connections", s.Faulted, s.Dooms)
	}
	return nil
}

func ratioText(num, den int64) string {
	if den == 0 {
		return fmt.Sprintf("%d/0", num)
	}
	return fmt.Sprintf("%d/%d (%d.%d%%)", num, den, num*100/den, num*1000/den%10)
}

func worstWindow(r *FleetResult, instance int) (int64, int64) {
	var br, ba int64
	for _, w := range r.Retry.Windows() {
		a, rt, _ := w.Sum()
		if instance >= 0 {
			a, rt = w.Attempts[instance], w.Retries[instance]
		}
		if a > 0 && (ba == 0 || rt*ba > br*a) {
			br, ba = rt, a
		}
	}
	return br, ba
}

// FleetRetrySummary formats a concise diagnostic line for a retry-storm run.
func FleetRetrySummary(r *FleetResult) string {
	if r.Retry == nil {
		return "no retry storm"
	}
	var per []string
	for i, p := range r.Retry.Final() {
		per = append(per, fmt.Sprintf("%d: %d retries / %d attempts, level %d", i, p.R, p.A, p.L))
	}
	s := r.Relay.Stats()
	return fmt.Sprintf("seed %d: floor draw %d tenths at %s, worst burst %d; refused budget %d reached %d; relay queries %d faulted %d dooms %d; %s",
		r.Seed, r.Retry.FloorDraw, time.Duration(r.Retry.FloorDrawAt), r.Retry.WorstBurst, FleetRetryRefused(r, retry.RefusedBudget),
		FleetRetryRefused(r, retry.RefusedReached), s.Queries, s.Faulted, s.Dooms, strings.Join(per, "; "))
}

func fleetRetryRow(base, undivided *FleetResult) string {
	rt, a := worstWindow(base, -1)
	var whole, worst []string
	for i, p := range base.Retry.Final() {
		whole = append(whole, ratioText(p.R, p.A))
		wr, wa := worstWindow(base, i)
		worst = append(worst, ratioText(wr, wa))
	}
	return fmt.Sprintf("fleet retries / first attempts in the worst %s window %s (bound: 10 x retries <= attempts + carried credit <= attempts + N x cap = attempts + %d tenths); "+
		"per instance over the run %s, in its worst window %s; fleet retries beyond deposits (10 x retries - attempts, largest at any event) %d tenths, fleet floor %d tenths (shares %d); "+
		"undivided arm %d tenths; refused for budget %d, for reached %d",
		FleetRetryWindow, ratioText(rt, a), FleetRetryCapsTenths(base), strings.Join(whole, ", "), strings.Join(worst, ", "), base.Retry.FloorDraw,
		base.Retry.FleetFloorTenths(), FleetRetryShares(base), undivided.Retry.FloorDraw, FleetRetryRefused(base, retry.RefusedBudget),
		FleetRetryRefused(base, retry.RefusedReached))
}
