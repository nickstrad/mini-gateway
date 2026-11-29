package proxy_test

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/coalesce"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

func heldWriteBehindAnIdleConnection(t *testing.T) *limitJoin {
	t.Helper()
	r := limitJoinRig(t, 4, coalesce.JoinStrict, func(c *proxy.Config) {
		c.Timeouts.QueueWait = time.Minute
		c.Timeouts.IdleInTx = time.Minute
	})
	r.login(9, 1)
	r.heldTx(10, 0)
	lowerTo(t, r.coreRig, 100, 1)
	r.now += proxy.Instant(2 * time.Millisecond)
	if _, ok := writtenOn(r.step(proxy.EvClientData, 9, query(insertSQL), 0), insertSQL); ok {
		t.Fatal("premise: the write was not held back by the limit")
	}
	if r.pool().Idle.Value == 0 || r.e.Snapshot().Queued.Value != 1 {
		t.Fatalf("premise: idle %d queued %d", r.pool().Idle.Value, r.e.Snapshot().Queued.Value)
	}
	return r
}

func noQueuedWriteForwarded(t *testing.T, r *limitJoin, a []proxy.Action, reached0 int64) {
	t.Helper()
	for _, x := range a {
		if x.Kind == proxy.ActDBWrite && bytes.Contains(x.Data, query(insertSQL)) {
			t.Fatalf("the queued write was forwarded to database connection %d as the engine stopped", x.Conn)
		}
		if x.Kind == proxy.ActDBOpen {
			t.Fatalf("database connection %d dialled as the engine stopped", x.Conn)
		}
	}
	if s := r.e.Snapshot(); s.ReachedYes != reached0 || s.Queued.Value != 0 {
		t.Fatalf("reached yes %d (was %d), queued %d", s.ReachedYes, reached0, s.Queued.Value)
	}
}

// TestDrainBoundForwardsNoQueuedWriteWhileItClosesTheClients proves hitting the drain
// bound never dispatches a limit-held queued write to an idle database connection.
func TestDrainBoundForwardsNoQueuedWriteWhileItClosesTheClients(t *testing.T) {
	r := heldWriteBehindAnIdleConnection(t)
	r.post()
	start, _ := r.e.DrainStartedAt()
	reached := r.e.Snapshot().ReachedYes
	r.now = start + proxy.Instant(r.e.Config().Timeouts.DrainBound())
	a := r.step(proxy.EvTimer, 0, nil, 0)
	if !r.e.Drained() || !did(a, proxy.ActClientClose, 9) || !did(a, proxy.ActClientClose, 10) {
		t.Fatal("premise: the bound did not end the drain and close both clients")
	}
	noQueuedWriteForwarded(t, r, a, reached)
	if err := r.e.Invariants(); err != nil {
		t.Fatal(err)
	}
}

// TestShutdownForwardsNoQueuedWriteWhileItClosesTheClients proves Shutdown never
// dispatches a limit-held queued write while tearing down clients.
func TestShutdownForwardsNoQueuedWriteWhileItClosesTheClients(t *testing.T) {
	r := heldWriteBehindAnIdleConnection(t)
	reached := r.e.Snapshot().ReachedYes
	a := r.auto(r.e.Shutdown(r.now, nil))
	if !did(a, proxy.ActClientClose, 9) || !did(a, proxy.ActClientClose, 10) {
		t.Fatal("premise: shutdown did not close both clients")
	}
	noQueuedWriteForwarded(t, r, a, reached)
}

// TestPoolCoreStopWithCancelCapAndQueuedDemand proves neither the drain bound nor
// Shutdown emits any database open, write, or cancel when MaxCancels is saturated
// with queued demand, nor after late timer or connection events.
func TestPoolCoreStopWithCancelCapAndQueuedDemand(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		t.Run(fmt.Sprintf("shutdown=%v", shutdown), func(t *testing.T) {
			r := limitJoinRig(t, 2, coalesce.JoinStrict, func(c *proxy.Config) {
				c.Pool.MaxCancels = 1
				c.Seams.Queue = proxy.NewFIFO(16)
				c.Limit.Adaptive = false
				c.Timeouts.QueueWait = time.Minute
				c.Timeouts.IdleInTx = time.Minute
			})

			r.login(9, 0)
			r.heldTx(10, 0)
			r.now += proxy.Instant(2 * time.Millisecond)
			r.heldTx(11, 1)
			r.step(proxy.EvClientData, 9, query(insertSQL), 0)
			r.post()
			start, _ := r.e.DrainStartedAt()
			r.now = start + proxy.Instant(r.e.Config().Timeouts.DrainBound()) - 1
			r.step(proxy.EvClientData, 10, query(insertSQL), 0)
			r.step(proxy.EvClientData, 11, query(insertSQL), 0)
			if r.e.Snapshot().Queued.Value != 1 || r.e.Snapshot().InFlight.Value != 2 {
				t.Fatalf("premise: queued=%d active=%d", r.e.Snapshot().Queued.Value, r.e.Snapshot().InFlight.Value)
			}
			r.now++
			var a []proxy.Action
			if shutdown {
				a = r.e.Shutdown(r.now, nil)
			} else {
				a = r.e.Step(r.now, proxy.Event{Kind: proxy.EvTimer}, nil)
			}
			for _, x := range a {
				if x.Kind == proxy.ActDBOpen || x.Kind == proxy.ActDBWrite || x.Kind == proxy.ActDBCancel {
					t.Fatalf("database action %v on %d while closing", x.Kind, x.Conn)
				}
			}
			if p := r.pool(); p.Open.Value+p.Connecting.Value != 0 {
				t.Fatalf("pool still holds connections: %+v", p)
			}
			r.e.Shutdown(r.now, nil)
			if err := r.e.Quiesce(); err != nil {
				t.Fatal(err)
			}
			for _, ev := range []proxy.Event{{Kind: proxy.EvTimer}, {Kind: proxy.EvDBOpened, Conn: 1}, {Kind: proxy.EvDBClosed, Conn: 1}} {
				for _, x := range r.e.Step(r.now+proxy.Instant(time.Minute), ev, nil) {
					if x.Kind == proxy.ActDBOpen || x.Kind == proxy.ActDBWrite || x.Kind == proxy.ActDBCancel {
						t.Fatalf("late action: %v", x.Kind)
					}
				}
			}
		})
	}
}
