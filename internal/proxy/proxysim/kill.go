package proxysim

import (
	"slices"

	"github.com/nickstrad/mini-gateway/internal/proxy"
)

const defaultStream = "proxysim/engine"

func (c Config) name() string {
	if c.Name == "" {
		return "proxy"
	}
	return c.Name
}

func (c Config) streamLabel() string {
	if c.Name == "" {
		return defaultStream
	}
	return defaultStream + "/" + c.Name
}

// Name returns the harness's configured name (default "proxy").
func (h *Harness) Name() string { return h.cfg.name() }

// Dead reports whether the harness has been killed or stopped.
func (h *Harness) Dead() bool { return h.dead }

// Kill simulates an abrupt process death (SIGKILL): closes the listener, cancels
// timers, drops queued events, and resets every open client and database socket.
func (h *Harness) Kill() {
	if h.dead {
		return
	}
	h.dead = true
	h.l.Close()
	h.wake.Cancel()
	h.queue, h.readers = nil, nil
	for _, m := range []map[proxy.ConnID]*conn{h.clients, h.dbs} {
		ids := make([]proxy.ConnID, 0, len(m))
		for id := range m {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			c := m[id]
			c.closed = true
			c.hsTimer.Cancel()
			if c.end != nil {
				_ = c.end.Reset()
			}
			delete(m, id)
		}
	}
}

// Drain closes the listener, begins draining the engine, and invokes done once
// Engine.Drained becomes true.
func (h *Harness) Drain(done func()) {
	h.onDrain = done
	h.l.Close()
	h.post(proxy.Event{Kind: proxy.EvDraining, On: true})
}

func (h *Harness) drained() {
	if h.onDrain == nil || h.dead || !h.Engine.Drained() {
		return
	}
	done := h.onDrain
	h.onDrain = nil
	done()
}

// Stop shuts down the engine cleanly, checks quiescence, and marks the harness dead.
func (h *Harness) Stop() error {
	h.onDrain = nil
	h.Shutdown()
	err := h.Engine.Quiesce()
	h.dead = true
	h.wake.Cancel()
	return err
}
