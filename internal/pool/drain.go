package pool

import "fmt"

func (p *Pool) Drain(now Instant, out []Action) []Action {
	p.begin(now, out)
	p.draining = true
	p.snap.Draining = 1
	return p.end()
}

func (p *Pool) Draining() bool { return p.draining }

func (p *Pool) drainQuiet() bool { return p.draining && p.waiting == 0 && p.queued == 0 }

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

func (p *Pool) Undrain(now Instant, out []Action) []Action {
	p.begin(now, out)
	p.draining = false
	p.snap.Draining = 0
	return p.end()
}

func (p *Pool) Counts() Snapshot { return p.snap }
