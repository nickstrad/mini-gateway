package proxy

import (
	"fmt"
	"math"
	"time"
)

const DrainSlack = time.Second

const drainOuter = "drain (statement deadline + 1s)"

func (t Timeouts) DrainBound() time.Duration {
	if t.Statement > time.Duration(math.MaxInt64)-DrainSlack {
		return time.Duration(math.MaxInt64)
	}
	return t.Statement + DrainSlack
}

func (t Timeouts) drainNesting() []TimeoutNest {
	b := t.DrainBound()
	n := func(inner, key string, v time.Duration) TimeoutNest {
		return TimeoutNest{Inner: inner, Outer: drainOuter, InnerKey: key, OuterKey: "timeouts.statement", InnerValue: v, OuterValue: b}
	}
	return []TimeoutNest{
		n("queue wait", "timeouts.queue_wait", t.QueueWait),
		n("client idle inside a transaction", "timeouts.idle_in_transaction", t.IdleInTx),
		n("client write stalled", "timeouts.client_write", t.ClientWrite),
		n("cancel and clean-up of a dirty connection", "timeouts.cleanup", t.Cleanup),
		n("reset after a lease", "timeouts.reset", t.Reset),
	}
}

func drainTimeoutRows(t Timeouts) []TimeoutRow {
	return []TimeoutRow{
		{"Drain, from the instant draining begins (SIGTERM or SIGINT)", "engine, drain stage (the shell holds the same bound on its clock)",
			"timeouts.statement + 1s", t.DrainBound(), "Every client still holding an accepted request or an open transaction is closed and counted cut mid-answer; idle clients are closed; the process exits 0"},
	}
}

func (t Timeouts) DrainNestingErrors() []error {
	var errs []error
	for _, n := range t.drainNesting() {
		if n.InnerValue >= n.OuterValue {
			errs = append(errs, fmt.Errorf("%w: %s: the %s wait (%s) must end before the %s (%s, from %s)", ErrConfig,
				n.InnerKey, n.Inner, n.InnerValue, n.Outer, n.OuterValue, n.OuterKey))
		}
	}
	return errs
}
