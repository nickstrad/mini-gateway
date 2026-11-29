package pool

import "fmt"

// Drain marks the pool as draining and closes any idle connections when no work
// is waiting or queued. In-flight, resetting, and cleaning connections finish first
// and close once they would otherwise return to idle.
func (p *Pool) Drain(now Instant, out []Action) []Action {
	p.begin(now, out)
	p.draining = true
	p.snap.Draining = 1
	return p.end()
}

// Draining reports whether the pool is currently draining.
func (p *Pool) Draining() bool { return p.draining }

// drainQuiet is true only when draining and neither the pool's waiters nor the
// caller's queue has work left; requests held back by an adaptive limit keep
// queued non-zero so idle connections stay open until those requests are lent.
func (p *Pool) drainQuiet() bool { return p.draining && p.waiting == 0 && p.queued == 0 }

// Queued records how many requests remain queued above the pool (including any
// held by an adaptive limit) so drain does not close idle connections they need.
func (p *Pool) Queued(n int) { p.queued = max(n, 0) }

func (p *Pool) drainIdle() {
	if !p.drainQuiet() || p.cfg.Plant&PlantDrainKeepsIdle != 0 {
		return
	}
	for i := len(p.list) - 1; i >= 0; i-- {
		if i < len(p.list) && p.list[i].state == StateIdle {
			p.remove(p.list[i], CloseDrain)
		}
	}
}

func (p *Pool) drainCheck() error {
	if !p.drainQuiet() {
		return nil
	}
	if n := p.Lendable(); n > 0 {
		return fmt.Errorf("pool: %d idle connections kept while draining with nothing waiting", n)
	}
	return nil
}

// Undrain clears draining mode and lets normal dialing and idle retention resume.
func (p *Pool) Undrain(now Instant, out []Action) []Action {
	p.begin(now, out)
	p.draining = false
	p.snap.Draining = 0
	return p.end()
}

// Counts returns the current counter and gauge snapshot without copying histograms.
func (p *Pool) Counts() Snapshot { return p.snap }
