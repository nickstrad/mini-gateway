package proxy_test

import (
	"bytes"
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

func TestShutdownForwardsNoQueuedWriteWhileItClosesTheClients(t *testing.T) {
	r := heldWriteBehindAnIdleConnection(t)
	reached := r.e.Snapshot().ReachedYes
	a := r.auto(r.e.Shutdown(r.now, nil))
	if !did(a, proxy.ActClientClose, 9) || !did(a, proxy.ActClientClose, 10) {
		t.Fatal("premise: shutdown did not close both clients")
	}
	noQueuedWriteForwarded(t, r, a, reached)
}
