package e2e

import (
	"errors"
	"sync"
	"syscall"
	"time"

	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
)

// Kill sends SIGKILL to the gateway subprocess and waits for it to terminate.
func (g *Gateway) Kill() error {
	var err error
	g.stopOnce.Do(func() {
		_ = g.cmd.Process.Signal(syscall.SIGKILL)
		select {
		case <-g.waitErr:
		case <-time.After(gatewayStop):
			err = errors.New("gateway did not die on SIGKILL")
		}
	})
	return err
}

// Signal delivers an OS signal (such as SIGTERM or SIGINT) to the gateway process.
func (g *Gateway) Signal(sig syscall.Signal) error { return g.cmd.Process.Signal(sig) }

// Exited waits up to timeout for the gateway process to exit on its own, returning
// its exit error and true; on timeout it kills the process and returns false.
func (g *Gateway) Exited(timeout time.Duration) (error, bool) {
	var err error
	ok := false
	g.stopOnce.Do(func() {
		select {
		case err = <-g.waitErr:
			ok = true
		case <-time.After(timeout):
			_ = g.cmd.Process.Kill()
			<-g.waitErr
		}
	})
	return err, ok
}

// RealFleet tracks a set of live tier-R gateway subprocesses and their addresses
// for concurrent client dialing during rolling restarts and kills.
type RealFleet struct {
	mu    sync.Mutex
	gws   []*Gateway
	addrs []string
}

// Set replaces slot i with g (or clears its address if g is nil).
func (f *RealFleet) Set(i int, g *Gateway) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(f.gws) <= i {
		f.gws, f.addrs = append(f.gws, nil), append(f.addrs, "")
	}
	f.gws[i] = g
	f.addrs[i] = ""
	if g != nil {
		f.addrs[i] = g.Addr
	}
}

// Gateway returns the current Gateway handle in slot i.
func (f *RealFleet) Gateway(i int) *Gateway {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gws[i]
}

// Addr returns the listening address for slot i modulo the fleet size.
func (f *RealFleet) Addr(i int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.addrs[i%len(f.addrs)]
}

// N returns the number of instance slots in f.
func (f *RealFleet) N() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.addrs)
}

// FleetDial dials a real gateway starting at slot inst and falling over across
// remaining live slots, returning the connected client and the chosen slot index.
func (env *RealEnv) FleetDial(f *RealFleet, inst, tenant int) (*RealClient, int, error) {
	var last error
	for k := range f.N() {
		i := (inst + k) % f.N()
		addr := f.Addr(i)
		if addr == "" {
			continue
		}
		c, err := DialReal(addr, DialOptions{User: tenantName(tenant), Password: tenantPassword(tenant), Database: RealDatabase, TLS: env.ClientTLS()})
		if err == nil {
			return c, i, nil
		}
		last = err
	}
	return nil, inst, errors.Join(errors.New("no live instance"), last)
}

func tenantName(i int) string { return proxysim.TenantName(i) }

func tenantPassword(i int) string { return proxysim.TenantPassword(proxysim.TenantName(i)) }
