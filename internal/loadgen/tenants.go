package loadgen

import (
	"errors"
	"fmt"

	"github.com/nickstrad/mini-gateway/internal/obs"
)

type tenantAcc struct {
	name         string
	intended     int64
	sent         int64
	couldNotSend int64
	completed    [outcomeCount]int64
	latency      *obs.Histogram
	fromSend     *obs.Histogram
	cached       bool
	latSnap      obs.HistogramSnapshot
	fromSnap     obs.HistogramSnapshot
}

func newTenantAccs(n int, prefix string, offset int) []tenantAcc {
	out := make([]tenantAcc, n)
	for i := range out {
		out[i] = tenantAcc{name: TenantUser(prefix, i+offset), latency: obs.NewDurationHistogram(), fromSend: obs.NewDurationHistogram()}
	}
	return out
}

func (a *tenantAcc) snapshot() TenantSnapshot {
	if !a.cached {
		a.latSnap, a.fromSnap, a.cached = a.latency.Snapshot(), a.fromSend.Snapshot(), true
	}
	return TenantSnapshot{Name: a.name, Intended: a.intended, Sent: a.sent, CouldNotSend: a.couldNotSend, Completed: a.completed,
		Latency: a.latSnap, LatencyFromSend: a.fromSnap}
}

func (a *tenantAcc) record(latency, fromSend int64) {
	a.latency.Record(latency)
	a.fromSend.Record(fromSend)
	a.cached = false
}

func (s Snapshot) checkTenants() error {
	var sum TenantSnapshot
	var lat, fromSend int64
	var errs []error
	for _, t := range s.Tenants {
		sum.Intended += t.Intended
		sum.Sent += t.Sent
		sum.CouldNotSend += t.CouldNotSend
		for o := range t.Completed {
			sum.Completed[o] += t.Completed[o]
		}
		lat += t.Latency.Count
		fromSend += t.LatencyFromSend.Count
		if t.Intended < t.Sent+t.CouldNotSend || t.Sent < t.CompletedTotal() {
			errs = append(errs, fmt.Errorf("%w: tenant %s intended %d, sent %d, could not send %d, completed %d", ErrConservation,
				t.Name, t.Intended, t.Sent, t.CouldNotSend, t.CompletedTotal()))
		}
		if t.Latency.Count != t.CompletedTotal()-t.Completed[OutcomeLost] {
			errs = append(errs, fmt.Errorf("%w: tenant %s has %d latency samples for %d answered requests", ErrConservation,
				t.Name, t.Latency.Count, t.CompletedTotal()-t.Completed[OutcomeLost]))
		}
	}
	if sum.Intended != s.Intended || sum.Sent != s.Sent || sum.CouldNotSend != s.CouldNotSend || sum.Completed != s.Completed {
		errs = append(errs, fmt.Errorf("%w: tenant sums intended %d sent %d could not send %d completed %v differ from the totals %d %d %d %v",
			ErrConservation, sum.Intended, sum.Sent, sum.CouldNotSend, sum.Completed, s.Intended, s.Sent, s.CouldNotSend, s.Completed))
	}
	if lat != s.Latency.Count || fromSend != s.LatencyFromSend.Count {
		errs = append(errs, fmt.Errorf("%w: tenant latency samples %d and %d differ from the totals %d and %d", ErrConservation,
			lat, fromSend, s.Latency.Count, s.LatencyFromSend.Count))
	}
	return errors.Join(errs...)
}

// StartCycle records the actual start timestamp of the next closed-loop storm
// cycle and returns false once all planned cycles have been dispatched or stopped.
func (t *Tracker) StartCycle(now int64) bool {
	if !t.plan.Profile.ClosedLoop() || t.Done() {
		return false
	}
	t.cycleAt = now
	return true
}

// DispatchCycle intends one cycle's worth of storm operations (one per
// connection), timestamped at the preceding StartCycle call.
func (t *Tracker) DispatchCycle(out []Dispatch) []Dispatch {
	if !t.plan.Profile.ClosedLoop() || t.Done() {
		return out
	}
	t.cycles++
	end := min(t.next+int64(t.plan.Storm.Conns), t.plan.Count())
	return t.intend(t.cycleAt, end, out)
}

func (t *Tracker) connFor(op Op) (int, bool) {
	if !t.plan.Profile.ClosedLoop() {
		return t.choose(op.Tenant)
	}
	// Each storm cycle sends at most one statement per connection on its fixed
	// slot (op.Index % conns). If that connection failed to reconnect or still
	// holds an earlier statement, the op counts as CouldNotSend rather than
	// spilling onto another connection.
	c := int(op.Index % int64(len(t.conns)))
	if cs := &t.conns[c]; !cs.up || cs.outstanding() > 0 {
		return 0, false
	}
	return c, true
}
