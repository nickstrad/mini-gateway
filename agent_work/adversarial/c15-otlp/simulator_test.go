package adv_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
	"github.com/nickstrad/mini-gateway/internal/sim/fakepg"
	"github.com/nickstrad/mini-gateway/internal/sim/workload"
)

func structResultTransport() otlp.Result { return otlp.Result{Outcome: otlp.Transport} }
func structResultDelivered() otlp.Result { return otlp.Result{Outcome: otlp.Delivered} }
func simulationAttack(t *testing.T, mode int) {
	replay(t)
	t.Logf("simulator seed=%d", seed+mode)
	var outputs []any
	for _, enabled := range []bool{false, true} {
		w, err := proxysim.BuildWorld(proxysim.WorldConfig{Seed: seed + int64(mode), Scenario: "adv-otlp", Engine: proxy.Config{Connections: 2}, Fake: fakepg.Config{Rows: []fakepg.Row{{Key: "probe", Value: "before"}}}})
		if err != nil {
			t.Fatal(err)
		}
		var n int64
		cl := obs.NewCollector(obs.Config{Instance: "adv", Detail: true})
		for _, src := range enginesrc.Sources(w.Proxy.Engine, func() proxy.ShellSnapshot { return proxy.ShellSnapshot{} }) {
			if err := cl.Register(src); err != nil {
				t.Fatal(err)
			}
		}
		c, err := otlp.New(otlp.Config{Registry: cl.Registry(), Instance: "adv", Interval: 10 * time.Millisecond, Clock: func() int64 { return n }})
		if err != nil {
			t.Fatal(err)
		}
		if enabled {
			if err := cl.Attach(c); err != nil {
				t.Fatal(err)
			}
		}
		p := workload.NewProbe(w.Net, w.Proxy.Addr(), proxysim.NetOptions())
		p.Startup(proxysim.TenantName(mode), proxysim.Database)
		if err = w.S.RunFor(20 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
		queries := [][]string{{"BEGIN", "UPDATE kv SET v = 'after' WHERE k = 'probe'", "ROLLBACK", "SELECT v FROM kv WHERE k = 'probe'"}, {"SELECT v FROM kv WHERE k = 'probe'", "SELECT v FROM kv WHERE k = 'missing'", "SELECT v FROM kv WHERE k = 'probe'"}, {"BEGIN", "SELECT v FROM kv WHERE k = 'probe'", "COMMIT"}}[mode]
		for _, q := range queries {
			p.Query(q)
			if err = w.S.RunFor(30 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			n = int64(w.S.Now())
			_ = publish(t, cl)
			if enabled {
				a := next(t, c, n)
				if a.Kind == otlp.ActSend {
					switch mode {
					case 0:
						finish(t, c, a, n, structResultTransport())
					case 1:
						finish(t, c, a, a.Deadline, otlp.Result{Outcome: otlp.Timeout})
					case 2:
						finish(t, c, a, n, otlp.Result{Outcome: otlp.Status, Code: 429})
					}
				}
			}
		}
		p.Terminate()
		if err = w.Proxy.Finish(); err != nil {
			t.Fatal(err)
		}
		s := w.Proxy.Engine.Snapshot()
		if s.Completed != int64(len(queries)) {
			t.Fatalf("served %d want %d", s.Completed, len(queries))
		}
		if enabled && c.PushStats().Pushes == 0 {
			t.Fatal("adapter not exercised")
		}
		final := publish(t, cl)
		var points []obs.Point
		var hists []obs.HistPoint
		for _, p := range final.Points {
			if p.Component != "obs" {
				points = append(points, p)
			}
		}
		for _, h := range final.Hists {
			if h.Component != "obs" {
				hists = append(hists, h)
			}
		}
		outputs = append(outputs, struct {
			Trace   string
			State   proxy.Snapshot
			Digests string
			Points  []obs.Point
			Hists   []obs.HistPoint
		}{p.TraceFrom(0), s, w.S.Digests().String(), points, hists})
	}
	if !reflect.DeepEqual(outputs[0], outputs[1]) {
		t.Fatalf("receiver changed simulation: control=%+v enabled=%+v", outputs[0], outputs[1])
	}
}
func TestAdv_A9_RefusalDuringRollbackTransaction(t *testing.T) { simulationAttack(t, 0) }
func TestAdv_A9_TimeoutDuringHitAndMissReads(t *testing.T)     { simulationAttack(t, 1) }
func TestAdv_A9_ThrottleDuringCommit(t *testing.T)             { simulationAttack(t, 2) }
