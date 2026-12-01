package admission

import "testing"

func leasedWithAWaiter(t *testing.T) *Queues {
	t.Helper()
	q := mustNew(t, Config{Rule: RuleTimeout, Target: 5 * Millisecond, Interval: 100 * Millisecond, LIFO: LIFOOff})
	f, err := NewFair(FairConfig{Limit: 2, MaxLeases: 2})
	if err != nil {
		t.Fatal(err)
	}
	q.SetDispatcher(f)
	mustPush(t, q, 0, "a", 1)
	if id, ok := q.Pop(0); !ok || id != 1 || !q.LeaseStart(0, "a") {
		t.Fatal("premise: a leased")
	}
	mustPush(t, q, 0, "b", 3)
	return q
}

func assertShedAtTheDeadlineAndShareSplitThere(t *testing.T, q *Queues) {
	t.Helper()
	s, ok := q.TakeShed()
	if !ok || s.ID != 3 || s.Wait != 100*Millisecond {
		t.Fatalf("b's request must be shed at its deadline 100ms: %+v (%v)", s, ok)
	}
	if extra, more := q.TakeShed(); more {
		t.Fatalf("only b's request is shed: %+v", extra)
	}
	for _, row := range q.Snapshot().PerTenant {
		if row.Tenant != "a" {
			continue
		}
		if row.AtShare != 100*Millisecond {
			t.Fatalf("a was at its share while b waited, from 0 to the deadline at 100ms, and not after: %d", row.AtShare)
		}
		return
	}
	t.Fatal("a has no row in the snapshot")
}

// TestLeaseEndStepsAnUnsweptDeadlineAtItsOwnInstant proves that LeaseEnd steps
// an unswept shed deadline at the deadline's own instant and splits time at
// share there rather than at the later lease-end timestamp.
func TestLeaseEndStepsAnUnsweptDeadlineAtItsOwnInstant(t *testing.T) {
	q := leasedWithAWaiter(t)
	if !q.LeaseEnd(300*Millisecond, "a") {
		t.Fatal("premise: a's lease ends")
	}
	assertShedAtTheDeadlineAndShareSplitThere(t, q)
}

// TestLeaseStartStepsAnUnsweptDeadlineAtItsOwnInstant proves that LeaseStart
// steps an unswept shed deadline at the deadline's own instant and splits time
// at share there rather than at the later lease-start timestamp.
func TestLeaseStartStepsAnUnsweptDeadlineAtItsOwnInstant(t *testing.T) {
	q := leasedWithAWaiter(t)
	if !q.LeaseStart(300*Millisecond, "a") {
		t.Fatal("premise: a's second lease starts")
	}
	assertShedAtTheDeadlineAndShareSplitThere(t, q)
}

// TestUnpopIsRefusedOnceTheLeaseHasStarted proves that LeaseStart clears the
// undo slot so a popped request whose lease has started cannot be unpopped.
func TestUnpopIsRefusedOnceTheLeaseHasStarted(t *testing.T) {
	q := mustNew(t, Config{Rule: RuleTimeout, Target: 5 * Millisecond, Interval: 100 * Millisecond, LIFO: LIFOOff})
	f, err := NewFair(FairConfig{Limit: 2, MaxLeases: 2})
	if err != nil {
		t.Fatal(err)
	}
	q.SetDispatcher(f)
	mustPush(t, q, 0, "a", 1)
	if id, ok := q.Pop(Millisecond); !ok || id != 1 || !q.LeaseStart(Millisecond, "a") {
		t.Fatal("premise: a leased")
	}
	if q.Unpop() {
		t.Fatal("a pop whose lease has started must not be undone")
	}
}
