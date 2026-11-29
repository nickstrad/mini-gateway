package shell

import (
	"context"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

const listenerDrainingReason = "closed for the drain: no new clients; live connections continue"

type drainer interface {
	Drained() bool
}

type drainState struct {
	bell     chan struct{}
	done     chan struct{}
	started  bool
	finished bool
	bound    *time.Timer
	boundC   <-chan time.Time
	keepOpen bool
	flushBy  time.Time
}

func newDrainState() drainState {
	return drainState{bell: make(chan struct{}, bellCap), done: make(chan struct{}, bellCap)}
}

func (s *Shell) Drain() {
	select {
	case s.dr.bell <- struct{}{}:
	default:
	}
}

func (s *Shell) DrainDone() <-chan struct{} { return s.dr.done }

func (s *Shell) beginDrain() {
	if s.dr.started {
		return
	}
	s.dr.flushBy = time.Now().Add(s.cfg.Timeouts.DrainBound())
	s.dr.started = true
	s.listenerDraining.Store(true)
	s.stepOnce(proxy.Event{Kind: proxy.EvDraining, On: true})
	s.drainDeferred()
	s.publish()
	if !s.dr.keepOpen {
		_ = s.cfg.Listener.Close()
	}
	s.dr.bound = time.NewTimer(max(time.Until(s.dr.flushBy), 0))
	s.dr.boundC = s.dr.bound.C
	s.checkDrained()
}

func (s *Shell) stopBound() {
	s.dr.boundC = nil
	if s.dr.bound != nil {
		s.dr.bound.Stop()
	}
}

func (s *Shell) checkDrained() {
	if !s.dr.started || s.dr.finished {
		return
	}
	if d, ok := s.core.(drainer); ok && d.Drained() {
		s.endDrain()
	}
}

func (s *Shell) endDrain() {
	if s.dr.finished {
		return
	}
	s.dr.finished = true
	s.stopBound()
	close(s.dr.done)
}

func (s *Shell) RunDrain(drain, stop context.Context) error {
	if err := s.Start(); err != nil {
		return err
	}
	drainC := drain.Done()
	var lost bool
	for done := false; !done; {
		select {
		case <-drainC:
			drainC = nil
			s.Drain()
		case <-stop.Done():
			done = true
		case <-s.dr.done:
			s.flushClients(stop, s.dr.flushBy)
			done = true
		case <-s.lost:
			lost, done = true, true
		}
	}
	err := s.closeWithStop(stop)
	if lost {
		return errListenerDown(err)
	}
	return err
}

func (s *Shell) listenerCheck() obs.CheckResult {
	l := obs.CheckResult{Name: CheckListener, State: obs.StateOK, Reason: listenerUpReason}
	switch {
	case s.listenerUp.Load():
	case s.listenerDraining.Load():
		l.State, l.Reason = obs.StateDegraded, listenerDrainingReason
	default:
		l.State, l.Reason = obs.StateFailed, listenerDownReason
	}
	return l
}

func (s *Shell) flushClients(stop context.Context, by time.Time) {
	if stop.Err() != nil {
		return
	}
	s.mu.Lock()
	var writers []chan struct{}
	for c := range s.live {
		if c.side == sideClient && c.closedByEngine() {
			writers = append(writers, c.writerDone)
		}
	}
	s.mu.Unlock()
	wait := time.Until(by)
	if wait <= 0 {
		return
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	for _, w := range writers {
		select {
		case <-w:
		case <-stop.Done():
			return
		case <-t.C:
			return
		}
	}
}
