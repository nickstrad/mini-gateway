package e2e

import (
	"errors"
	"sync"
	"syscall"
	"time"

	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
)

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

func (g *Gateway) Signal(sig syscall.Signal) error { return g.cmd.Process.Signal(sig) }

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

type RealFleet struct {
	mu    sync.Mutex
	gws   []*Gateway
	addrs []string
}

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

func (f *RealFleet) Gateway(i int) *Gateway {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gws[i]
}

func (f *RealFleet) Addr(i int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.addrs[i%len(f.addrs)]
}

func (f *RealFleet) N() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.addrs)
}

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
