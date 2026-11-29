package shell

import (
	"bytes"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
)

type orderListener struct {
	*pipeListener
	s      atomic.Pointer[Shell]
	late   atomic.Bool
	unseen atomic.Bool
	closes atomic.Int64
}

func (o *orderListener) Close() error {
	if s := o.s.Load(); s != nil && o.closes.Add(1) == 1 {
		select {
		case <-s.dr.done:
			o.late.Store(true)
		default:
		}
		if pub := s.pub.Load(); pub == nil || checkOf(pub.health, enginesrc.CheckDraining).State != obs.StateDegraded {
			o.unseen.Store(true)
		}
	}
	return o.pipeListener.Close()
}

func boundLeft(s *Shell) bool { return s.dr.bound != nil && s.dr.bound.Stop() }

// TestDrainWithNothingInProgressPublishesAndClosesTheListenerBeforeItEnds proves
// beginDrain publishes degraded health, closes the listener, and stops the bound
// timer before marking an empty drain complete.
func TestDrainWithNothingInProgressPublishesAndClosesTheListenerBeforeItEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var o *orderListener
		d := startDrainShellOn(t, nil, false, func(l *pipeListener) net.Listener {
			o = &orderListener{pipeListener: l}
			return o
		})
		o.s.Store(d.s)
		d.signal()
		done, err := d.exited(t)
		if !done || err != nil {
			t.Fatalf("exit %v %v", done, err)
		}
		if o.late.Load() || o.unseen.Load() {
			t.Fatalf("the drain ended before the listener closed (%v) or before the draining snapshot was published (%v)", o.late.Load(), o.unseen.Load())
		}
		if boundLeft(d.s) {
			t.Fatal("the drain bound timer was left running after the drain ended")
		}
	})
}

// TestDrainSecondSignalStopsTheBoundTimer proves aborting a drain via stop stops the
// shell's drain-bound timer cleanly.
func TestDrainSecondSignalStopsTheBoundTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, nil, false)
		queued := connectClient(t, d.l, 0)
		queued.query("SELECT 1")
		d.signal()
		d.stop()
		synctest.Wait()
		if done, err := d.exited(t); !done || err != nil {
			t.Fatalf("second signal: exit %v %v", done, err)
		}
		if boundLeft(d.s) {
			t.Fatal("the drain bound timer was left running after the second signal")
		}
	})
}

func connectUnread(t *testing.T, l *pipeListener, tenant int) *pipeClient {
	t.Helper()
	c, err := l.Dial()
	if err != nil {
		t.Fatal(err)
	}
	p := &pipeClient{c: c}
	go func() { _, _ = c.Write(startupMessage(proxysim.TenantName(tenant), proxysim.Database)) }()
	ready := []byte{'Z', 0, 0, 0, 5, 'I'}
	go func() {
		b := make([]byte, 1)
		for !bytes.HasSuffix(p.bytes(), ready) {
			if _, err := c.Read(b); err != nil {
				return
			}
			p.mu.Lock()
			p.buf.Write(b)
			p.mu.Unlock()
		}
	}()
	synctest.Wait()
	if !bytes.HasSuffix(p.bytes(), ready) {
		t.Fatalf("startup: %q", p.bytes())
	}
	return p
}

// TestDrainEndWritesTheLastRepliesBeforeItCloses proves a naturally ending drain
// waits for a slow-reading client to receive its final reply before closing sockets.
func TestDrainEndWritesTheLastRepliesBeforeItCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, nil, false)
		slow := connectUnread(t, d.l, 0)
		slow.query("SELECT 1")
		d.signal()
		time.Sleep(d.e.Config().Timeouts.QueueWait)
		synctest.Wait()
		if done, _ := d.exited(t); done {
			t.Fatal("exited before the last reply was read")
		}
		time.Sleep(time.Millisecond)
		go slow.read()
		synctest.Wait()
		done, err := d.exited(t)
		if !done || err != nil {
			t.Fatalf("exit %v %v", done, err)
		}
		if !bytes.Contains(slow.bytes(), []byte("53M01")) || !slow.closed() {
			t.Fatalf("the last reply of the drain: %q closed %v", slow.bytes(), slow.closed())
		}
		if s := d.e.Snapshot(); s.DrainTimedOut != 1 || s.ReqCut+s.TxCut != 0 {
			t.Fatalf("timed out %d cut %d", s.DrainTimedOut, s.ReqCut+s.TxCut)
		}
	})
}

// TestDrainEndAtTheBoundWaitsForNoWrite proves reaching the drain bound exits
// immediately without waiting further for unread client replies.
func TestDrainEndAtTheBoundWaitsForNoWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, func(c *proxy.Config) {
			c.Timeouts.QueueWait = 10 * time.Minute
			c.Timeouts.ClientIdle = 20 * time.Minute
		}, false)
		slow := connectUnread(t, d.l, 0)
		slow.query("SELECT 1")
		d.signal()
		bound := d.e.Config().Timeouts.DrainBound()
		time.Sleep(bound)
		synctest.Wait()
		done, err := d.exited(t)
		if !done || err != nil || time.Since(d.began) != bound {
			t.Fatalf("exit %v %v after %s, bound %s", done, err, time.Since(d.began), bound)
		}
	})
}

// TestDrainSecondSignalInterruptsFinalReplyFlush proves cancelling stop interrupts
// flushClients while waiting on a blocked client writer.
func TestDrainSecondSignalInterruptsFinalReplyFlush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, nil, false)
		slow := connectUnread(t, d.l, 0)
		slow.query("SELECT 1")
		d.signal()
		time.Sleep(d.e.Config().Timeouts.QueueWait)
		synctest.Wait()
		if done, _ := d.exited(t); done {
			t.Fatal("premise: final reply must still be blocked")
		}
		d.stop()
		synctest.Wait()
		if done, err := d.exited(t); !done || err != nil {
			t.Fatalf("second signal during flush: done=%v err=%v", done, err)
		}
	})
}

// TestDrainSecondSignalInterruptsAdminShutdown proves cancelling stop aborts an
// active HTTP handler during admin server shutdown instead of waiting for its timeout.
func TestDrainSecondSignalInterruptsAdminShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := startDrainShell(t, nil, false)
		l := newPipeListener()
		entered := make(chan struct{})
		d.s.admin = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(entered)
			<-r.Context().Done()
		})}
		go func() { _ = d.s.admin.Serve(l) }()
		c, err := l.Dial()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		go func() { _, _ = c.Write([]byte("GET /healthz HTTP/1.1\r\nHost: localhost\r\n\r\n")) }()
		<-entered
		d.signal()
		synctest.Wait()
		if done, _ := d.exited(t); done {
			t.Fatal("premise: admin shutdown was not waiting")
		}
		d.stop()
		synctest.Wait()
		if done, err := d.exited(t); !done || err != nil {
			t.Fatalf("second signal during admin shutdown: done=%v err=%v", done, err)
		}
	})
}
