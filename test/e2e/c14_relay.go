package e2e

import (
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	relayChunkQueue  = 256
	relayChunkBytes  = 32 << 10
	relayMaxConns    = 64
	relayDialTimeout = 2 * time.Second
)

var errRelayFull = errors.New("delay relay: connection cap reached")

type delayedChunk struct {
	at time.Time
	b  []byte
}

// DelayRelay is a loopback TCP proxy placed between the gateway and Postgres
// that forwards client-to-server bytes immediately and delays every reply chunk
// by a fixed duration to simulate a slow database.
type DelayRelay struct {
	ln       net.Listener
	target   string
	delay    time.Duration
	mu       sync.Mutex
	conns    map[net.Conn]struct{}
	closed   bool
	wg       sync.WaitGroup
	accepted atomic.Int64
	refused  atomic.Int64
	chunks   atomic.Int64
}

// StartDelayRelay listens on 127.0.0.1:0 and forwards accepted connections to
// target, holding each upstream reply chunk for delay before writing downstream.
func StartDelayRelay(target string, delay time.Duration) (*DelayRelay, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &DelayRelay{ln: ln, target: target, delay: delay, conns: map[net.Conn]struct{}{}}
	r.wg.Add(1)
	go r.acceptLoop()
	return r, nil
}

// Addr returns the listener's host:port address.
func (r *DelayRelay) Addr() string { return r.ln.Addr().String() }

// Delay returns the configured per-chunk reply delay.
func (r *DelayRelay) Delay() time.Duration { return r.delay }

// Accepted returns the total number of downstream connections accepted.
func (r *DelayRelay) Accepted() int64 { return r.accepted.Load() }

// DelayedChunks returns the total number of upstream reply chunks queued through the delay path.
func (r *DelayRelay) DelayedChunks() int64 { return r.chunks.Load() }

// Close stops accepting new connections, closes active sockets, and waits for all relay goroutines to exit.
func (r *DelayRelay) Close() error {
	r.mu.Lock()
	r.closed = true
	open := make([]net.Conn, 0, len(r.conns))
	for c := range r.conns {
		open = append(open, c)
	}
	r.mu.Unlock()
	err := r.ln.Close()
	for _, c := range open {
		_ = c.Close()
	}
	r.wg.Wait()
	return err
}

func (r *DelayRelay) track(c net.Conn) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return net.ErrClosed
	}
	if len(r.conns) >= relayMaxConns {
		return errRelayFull
	}
	r.conns[c] = struct{}{}
	return nil
}

func (r *DelayRelay) untrack(c net.Conn) {
	r.mu.Lock()
	delete(r.conns, c)
	r.mu.Unlock()
	_ = c.Close()
}

func (r *DelayRelay) acceptLoop() {
	defer r.wg.Done()
	for {
		c, err := r.ln.Accept()
		if err != nil {
			return
		}
		if err := r.track(c); err != nil {
			r.refused.Add(1)
			_ = c.Close()
			continue
		}
		r.accepted.Add(1)
		r.wg.Add(1)
		go r.serve(c)
	}
}

func (r *DelayRelay) serve(down net.Conn) {
	defer r.wg.Done()
	defer r.untrack(down)
	up, err := net.DialTimeout("tcp", r.target, relayDialTimeout)
	if err != nil {
		return
	}
	if err := r.track(up); err != nil {
		_ = up.Close()
		return
	}
	defer r.untrack(up)
	var once sync.Once
	end := func() {
		once.Do(func() {
			_ = down.Close()
			_ = up.Close()
		})
	}
	chunks := make(chan delayedChunk, relayChunkQueue)
	var pair sync.WaitGroup
	pair.Add(3)
	go func() {
		defer pair.Done()
		defer end()
		copyPlain(up, down)
	}()
	go func() {
		defer pair.Done()
		defer close(chunks)
		r.readDelayed(up, chunks)
	}()
	go func() {
		defer pair.Done()
		defer end()
		writeDelayed(down, chunks, end)
	}()
	pair.Wait()
	end()
}

func copyPlain(dst, src net.Conn) {
	buf := make([]byte, relayChunkBytes)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (r *DelayRelay) readDelayed(src net.Conn, out chan<- delayedChunk) {
	buf := make([]byte, relayChunkBytes)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			r.chunks.Add(1)
			out <- delayedChunk{at: time.Now().Add(r.delay), b: append([]byte(nil), buf[:n]...)}
		}
		if err != nil {
			return
		}
	}
}

func writeDelayed(dst net.Conn, in <-chan delayedChunk, end func()) {
	for ch := range in {
		if wait := time.Until(ch.at); wait > 0 {
			time.Sleep(wait)
		}
		if _, err := dst.Write(ch.b); err != nil {
			end()
			for range in {
			}
			return
		}
	}
}
