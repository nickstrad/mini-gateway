package shell

import (
	"net"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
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
