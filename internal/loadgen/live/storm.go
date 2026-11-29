package live

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type stormEvent struct {
	conn int
	c    *conn
	err  error
}

func (r *runner) storm(ctx context.Context) (Result, error) {
	r.start = time.Now()
	n := r.tr.Config().Conns
	r.conns = make([]*conn, n)
	stopped := false
	for !r.tr.Done() {
		if !r.waitCycle(ctx) {
			r.tr.Stop()
			stopped = true
			break
		}
		r.tr.StartCycle(r.now())
		r.cycle(ctx)
		r.publish()
	}
	res := r.finish()
	res.Stopped = stopped
	if res.Snapshot.CompletedTotal() == 0 && res.Snapshot.ConnectFailures > 0 {
		return res, fmt.Errorf("%w: no storm connection to %s could log in", ErrSetup, r.o.Addr)
	}
	return res, nil
}

func (r *runner) waitCycle(ctx context.Context) bool {
	at, ok := r.tr.NextAt()
	if !ok {
		return false
	}
	t := time.NewTimer(max(time.Duration(at-r.now()), 0))
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (r *runner) cycle(ctx context.Context) {
	n := len(r.conns)
	events := make(chan stormEvent, n)
	var wg sync.WaitGroup
	slots := make(chan struct{}, r.dialSlots())
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			slots <- struct{}{}
			c, err := r.dial(ctx, i)
			<-slots
			events <- stormEvent{conn: i, c: c, err: err}
		}(i)
	}
	wg.Wait()
	close(events)
	for ev := range events {
		if ev.err != nil {
			fmt.Fprintf(r.o.Status, "loadgen: storm connection %d (%s): %v\n", ev.conn, r.user(ev.conn), ev.err)
			r.tr.ConnectFailed(ev.conn)
			continue
		}
		r.conns[ev.conn] = ev.c
		r.tr.ConnUp(ev.conn)
	}
	out := r.tr.DispatchCycle(nil)
	replies := make(chan event, 2*n+len(out))
	var qwg sync.WaitGroup
	for _, d := range out {
		c := r.conns[d.Conn]
		qwg.Add(1)
		go func(sql string) {
			defer qwg.Done()
			_ = c.nc.SetDeadline(time.Now().Add(r.o.DialTimeout + r.o.Drain))
			replies <- event{kind: evSent, conn: c.idx, at: r.now()}
			if err := c.sess.Write(testclientQuery(sql)); err != nil {
				replies <- event{kind: evDown, conn: c.idx}
				return
			}
			reply, err := c.sess.Receive()
			if err != nil {
				replies <- event{kind: evDown, conn: c.idx}
				return
			}
			replies <- event{kind: evReply, conn: c.idx, at: r.now(), res: classify(reply)}
		}(d.Op.SQL)
	}
	qwg.Wait()
	close(replies)
	for ev := range replies {
		r.apply(ev)
	}
	for i, c := range r.conns {
		if c != nil {
			_ = c.nc.Close()
			r.conns[i] = nil
		}
		r.tr.ConnDown(i)
	}
}
