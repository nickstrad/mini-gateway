// Command gwarm runs mini-gateway's shell and proxy engine with a single
// benchmark-arm modification (-arm full or -arm fifo) so comparison arms run as
// identical process types from the same build. It requires MG_BENCH=1.
package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/config"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/obs/fleetsrc"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/shell"
	"github.com/nickstrad/mini-gateway/internal/shell/procsrc"
)

const usage = `gwarm runs the gateway's shell and engine from a configuration file with one arm edit applied,
so two benchmark arms run as the same kind of process from the same build. It is a benchmark
tool, not the shipped binary.

Usage:
  gwarm -config <file> -arm full|fifo

  full   the configuration as loaded
  fifo   the admission queues and the adaptive limit removed (one FIFO wait for a connection)

Environment: MG_BENCH=1 is required.
Exit status: 0 clean stop, 1 runtime failure, 2 usage or configuration error.
`

const (
	exitOK      = 0
	exitRuntime = 1
	exitUsage   = 2
	armFull     = "full"
	armFIFO     = "fifo"
	benchEnv    = "MG_BENCH"
)

type cryptoRandom struct{}

func (cryptoRandom) Uint64() uint64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return binary.LittleEndian.Uint64(b[:])
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func edit(arm string) (func(*proxy.Config), error) {
	switch arm {
	case armFull:
		return func(*proxy.Config) {}, nil
	case armFIFO:
		// Zeroing Admission and Limit strips per-tenant queues, shedding, and
		// adaptive concurrency so all traffic falls back to a single FIFO wait.
		return func(pc *proxy.Config) {
			pc.Admission = admission.Config{}
			pc.Limit = admission.LimitConfig{}
		}, nil
	}
	return nil, fmt.Errorf("-arm %q (want full or fifo)", arm)
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gwarm", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	path := fs.String("config", "", "")
	arm := fs.String("arm", "", "")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if os.Getenv(benchEnv) != "1" {
		fmt.Fprintf(stderr, "gwarm: %s=1 is required\n", benchEnv)
		return exitUsage
	}
	apply, err := edit(*arm)
	if err != nil || *path == "" || fs.NArg() > 0 {
		fmt.Fprintf(stderr, "gwarm: %v\n%s", err, usage)
		return exitUsage
	}
	f, err := config.Load(*path)
	if err != nil {
		fmt.Fprintf(stderr, "gwarm: %s: %v\n", *path, err)
		return exitUsage
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return serve(ctx, f, *arm, apply, stdout, stderr)
}

func serve(ctx context.Context, f *config.File, arm string, apply func(*proxy.Config), stdout, stderr io.Writer) int {
	r := cryptoRandom{}
	pc, err := f.Proxy(r, pgwire.NewKeyIssuer(r))
	if err != nil {
		fmt.Fprintf(stderr, "gwarm: %v\n", err)
		return exitUsage
	}
	apply(&pc)
	engine, err := proxy.New(pc)
	if err != nil {
		fmt.Fprintf(stderr, "gwarm: %v\n", err)
		return exitUsage
	}
	ln, err := net.Listen("tcp", f.Listen)
	if err != nil {
		fmt.Fprintf(stderr, "gwarm: listen: %v\n", err)
		return exitRuntime
	}
	admin, err := net.Listen("tcp", f.AdminListen)
	if err != nil {
		_ = ln.Close()
		fmt.Fprintf(stderr, "gwarm: admin_listen: %v\n", err)
		return exitRuntime
	}
	fleet := f.FleetSnapshot()
	sh, err := shell.New(engine, shell.Config{Listener: ln, AdminListener: admin, DBAddress: f.Database.Address,
		ClientTLS: f.ClientTLSConfig(), BackendTLS: f.BackendTLSConfig(), Timeouts: f.ProxyTimeouts(), PublishInterval: f.PublishInterval(),
		Obs: shell.ObsConfig{Instance: f.Instance, Build: "gwarm-" + arm, ConfigFingerprint: f.Fingerprint() + "+" + arm, Detail: f.Obs.Detail,
			CSVDir: f.Obs.CSV.Dir, CSVMaxBytes: f.Obs.CSV.MaxBytes, CSVScenario: f.Obs.CSV.Scenario},
		Sources: func(c *obs.Collector, s func() proxy.ShellSnapshot) error {
			return errors.Join(enginesrc.Register(c, engine, s), c.Register(fleetsrc.Source(func() fleetsrc.Snapshot { return fleet })))
		},
		HealthRules: append(enginesrc.HealthRules(), procsrc.HealthRules()...), KeepAlive: f.KeepAlive()})
	if err != nil {
		_ = ln.Close()
		_ = admin.Close()
		fmt.Fprintf(stderr, "gwarm: %v\n", err)
		return exitRuntime
	}
	fmt.Fprintf(stdout, "gwarm %s listening on %s, admin on %s, config fingerprint %s arm %s\n", f.Instance, ln.Addr(), admin.Addr(), f.Fingerprint(), arm)
	if err := sh.Run(ctx); err != nil {
		fmt.Fprintf(stderr, "gwarm: %v\n", err)
		return exitRuntime
	}
	return exitOK
}
