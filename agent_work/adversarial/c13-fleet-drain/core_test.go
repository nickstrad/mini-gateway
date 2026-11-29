package adv_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/config"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/retry"
	"github.com/nickstrad/mini-gateway/internal/sim"
	"github.com/nickstrad/mini-gateway/internal/work"
	"github.com/nickstrad/mini-gateway/test/e2e"
)

const verifier = "SCRAM-SHA-256$4096:YWxpY2Utc2FsdC0xNmJ5dA==$wFsWRjw4CdurXhNfUCJ5TYgWLpm7VaVe1BnlT3YMkHQ=:kigZ7dHs129bcEpWRXAE1OULr7tdMHWVvgKrM5fmcQU="

func document(edits map[string]any) []byte {
	m := map[string]any{"database": map[string]any{"address": "db:5432", "name": "app", "user": "gateway", "password": "pw"}, "tenants": []any{map[string]any{"user": "alice", "verifier": verifier}}, "fleet": map[string]any{"instances": 3, "backend_connections": 9, "connect_rate_per_s": 12, "backend_max_connections": 120}}
	for k, v := range edits {
		bits := strings.Split(k, ".")
		at := m
		for _, part := range bits[:len(bits)-1] {
			next, ok := at[part].(map[string]any)
			if !ok {
				next = map[string]any{}
				at[part] = next
			}
			at = next
		}
		at[bits[len(bits)-1]] = v
	}
	b, _ := json.Marshal(m)
	return b
}
func parsed(t *testing.T, edits map[string]any) *config.File {
	t.Helper()
	f, e := config.Parse(document(edits))
	if e != nil {
		t.Fatal(e)
	}
	return f
}
func gateAttack(t *testing.T, v int) {
	seed := int64(1600 + v)
	t.Logf("seed=%d", seed)
	r := rand.New(rand.NewSource(seed))
	var gs []*admission.Gate
	const fleetRate = 17
	burst := int64(v + 1)
	for i := 0; i < 3; i++ {
		g, e := admission.NewGate(admission.GateConfig{Rate: fleetRate / 3, Burst: burst})
		if e != nil {
			t.Fatal(e)
		}
		gs = append(gs, g)
	}
	times := []int64{}
	now := int64(0)
	for j := 0; j < 3000; j++ {
		if v != 0 {
			now += int64(r.Intn(700000))
		}
		i := j % 3
		if v == 2 {
			i = 1
		}
		if gs[i].Allow(admission.Time(now), "same") {
			times = append(times, now)
		}
	}
	for i, a := range times {
		for _, w := range []int64{1, 100000000, 1000000000} {
			n := 0
			for _, b := range times[i:] {
				if b-a < w {
					n++
				}
			}
			bound := int64(fleetRate)*w/int64(time.Second) + 3*burst
			if int64(n) > bound {
				t.Fatalf("window=%d allows=%d fleet-bound=%d", w, n, bound)
			}
		}
	}
	if len(times) == 0 {
		t.Fatal("gate never allowed")
	}
}
func retryAttack(t *testing.T, v int) {
	seed := int64(1610 + v)
	t.Logf("seed=%d", seed)
	rng := rand.New(rand.NewSource(seed))
	var ps []retry.Policy
	for i := 0; i < 3; i++ {
		p, e := retry.New(retry.Config{Kind: retry.KindPreForwardOnce, FloorTokens: 2, CapTokens: 7})
		if e != nil {
			t.Fatal(e)
		}
		ps = append(ps, p)
	}
	attempts, grants := int64(0), int64(0)
	for j := 0; j < 600; j++ {
		i := rng.Intn(3)
		if v == 1 {
			i = 0
		}
		now := retry.Time(j + 1)
		if v == 2 && j < 300 {
			ps[i].Attempt(now)
			attempts++
			continue
		}
		if j%3 != 0 {
			ps[i].Attempt(now)
			attempts++
		}
		f := retry.Failure{Reached: work.No, Deadline: 10000}
		if v == 0 && j%7 == 0 {
			f.Draining = true
		}
		if ps[i].Decide(now, f).Retry {
			grants++
			if f.Draining {
				t.Fatal("draining retry granted")
			}
		}
		if grants > attempts/10+6 {
			t.Fatalf("fleet retries=%d first=%d startup floor=6", grants, attempts)
		}
		for _, p := range ps {
			if e := p.Snapshot().Check(); e != nil {
				t.Fatal(e)
			}
		}
	}
	if grants == 0 {
		t.Fatal("no retry exercised")
	}
}
func budgetsAttack(t *testing.T, v int) {
	t.Log("seed=0 (config matrix)")
	keys := [][]string{{"pool.max_connecting", "queue.capacity", "limits.max_clients"}, {"coalesce.max_waiters", "coalesce.max_reply_bytes", "retry.bucket_cap"}, {"rate_gate.burst", "limit.max_step", "limits.max_startup"}}[v]
	for _, key := range keys {
		ed := map[string]any{key: 17}
		if key == "limits.max_clients" {
			ed["limits.max_startup"] = 17
			ed["queue.capacity"] = 17
		}
		if key == "pool.max_connecting" {
			ed[key] = 2
		}
		a := parsed(t, ed)
		ed["fleet.instances"] = 1
		b := parsed(t, ed)
		ja, _ := json.Marshal(a)
		jb, _ := json.Marshal(b)
		var ma, mb map[string]any
		json.Unmarshal(ja, &ma)
		json.Unmarshal(jb, &mb)
		path := strings.Split(key, ".")
		va := ma[path[0]].(map[string]any)[path[1]]
		vb := mb[path[0]].(map[string]any)[path[1]]
		if va != vb {
			t.Fatalf("per-instance %s divided: %v vs %v", key, va, vb)
		}
	}
}
func validationAttack(t *testing.T, v int) {
	t.Log("seed=0 (enumerated edges)")
	switch v {
	case 0:
		for _, n := range []int{-1, 4097, math.MaxInt} {
			_, e := config.Parse(document(map[string]any{"fleet.instances": n}))
			if e == nil || !strings.Contains(e.Error(), "fleet.instances") {
				t.Fatalf("N=%d error=%v", n, e)
			}
		}
		for _, b := range []int{118, 120, math.MaxInt} {
			_, e := config.Parse(document(map[string]any{"fleet.backend_connections": b}))
			if e == nil {
				t.Fatalf("budget %d + reserve exceeds DB max 120 but accepted", b)
			}
		}
	case 1:
		f := parsed(t, map[string]any{"fleet.backend_connections": 10, "fleet.connect_rate_per_s": 13, "retry.policy": "pre-forward-once", "retry.floor": 10, "rate_gate.rate_per_s": 13})
		w := strings.Join(f.Warnings(), "\n")
		for _, key := range []string{"fleet.backend_connections", "fleet.connect_rate_per_s", "retry.floor", "rate_gate.rate_per_s"} {
			if !strings.Contains(w, key) {
				t.Errorf("missing remainder warning for %s: %s", key, w)
			}
		}
	case 2:
		for _, key := range []string{"timeouts.queue_wait", "timeouts.idle_in_transaction"} {
			f, e := config.Parse(document(map[string]any{key: "32s"}))
			if e == nil {
				t.Errorf("%s=32s accepted beyond default 31s drain; warnings=%v", key, f.Warnings())
			}
		}
	}
}
func mergeAttack(t *testing.T, v int) {
	t.Logf("seed=%d", 1620+v)
	switch v {
	case 0:
		p := func(n int64) obs.InstanceSnapshot {
			return obs.InstanceSnapshot{Points: []obs.Point{{Component: "engine", Metric: "received", Kind: obs.KindCounter, Value: n}}}
		}
		_, e := obs.Merge(nil, "all", p(math.MaxInt64), p(1))
		if !errors.Is(e, obs.ErrMergeOverflow) {
			t.Fatalf("overflow merge error=%v", e)
		}
	case 1:
		a := obs.InstanceSnapshot{Hists: []obs.HistPoint{{Component: "engine", Metric: "q", Unit: obs.UnitNs, Buckets: []obs.Bucket{{Lo: 0, Hi: 1, Count: 7}, {Lo: 3, Hi: 4, Count: 2}}}}}
		b := a.Clone()
		b.Hists[0].Buckets = []obs.Bucket{{Lo: 1, Hi: 2, Count: 11}, {Lo: 3, Hi: 4, Count: 5}}
		m, e := obs.Merge(nil, "all", a, b)
		if e != nil {
			t.Fatal(e)
		}
		want := []obs.Bucket{{Lo: 0, Hi: 1, Count: 7}, {Lo: 1, Hi: 2, Count: 11}, {Lo: 3, Hi: 4, Count: 7}}
		if !reflect.DeepEqual(m.Hists[0].Buckets, want) {
			t.Fatalf("buckets=%v want=%v", m.Hists[0].Buckets, want)
		}
		m.Hists[0].Buckets[0].Count = 99
		if a.Hists[0].Buckets[0].Count != 7 {
			t.Fatal("merge aliased source")
		}
	case 2:
		rng := rand.New(rand.NewSource(1622))
		var snaps []obs.InstanceSnapshot
		want := map[string]int64{}
		for i := 0; i < 7; i++ {
			s := obs.InstanceSnapshot{}
			for j := 0; j < 11; j++ {
				key := fmt.Sprintf("t%d", j)
				val := rng.Int63n(100000)
				want[key] += val
				s.Points = append(s.Points, obs.Point{Component: "engine", Metric: "n", Kind: obs.KindCounter, Labels: obs.Labels{Tenant: key}, Value: val})
			}
			snaps = append(snaps, s)
		}
		m, e := obs.Merge(nil, "all", snaps...)
		if e != nil {
			t.Fatal(e)
		}
		for _, p := range m.Points {
			if p.Value != want[p.Labels.Tenant] {
				t.Fatalf("tenant=%s got=%d want=%d", p.Labels.Tenant, p.Value, want[p.Labels.Tenant])
			}
		}
	}
}
func metricsAttack(t *testing.T, v int) {
	s := spec(v)
	s.Duration = 150 * time.Millisecond
	s.Flush = time.Hour
	for i := range s.Clients {
		s.Clients[i].Count = 1
	}
	t.Logf("seed=%d", 1630+v)
	r, e := e2e.RunFleet(s, int64(1630+v), t.TempDir(), t.Name())
	if e != nil {
		t.Fatal(e)
	}
	if len(r.Flush.Final) != 3 || r.Merged == 0 {
		t.Fatalf("final instances=%d merged rows=%d", len(r.Flush.Final), r.Merged)
	}
	if e = r.Flush.Check(); e != nil {
		t.Fatal(e)
	}
	for i, x := range r.Flush.Final {
		if x.Instance != fmt.Sprintf("sim-%d", i+1) {
			t.Fatalf("instance label=%s", x.Instance)
		}
	}
}
func staticAttack(t *testing.T, v int) {
	t.Logf("seed=%d", 1640+v)
	switch v {
	case 0: // Runtime fleet membership would require forbidden new dependencies.
		for _, dir := range []string{"../../../internal/proxy", "../../../internal/shell"} {
			files, _ := filepath.Glob(dir + "/*.go")
			for _, f := range files {
				if strings.HasSuffix(f, "_test.go") {
					continue
				}
				b, e := os.ReadFile(f)
				if e != nil {
					t.Fatal(e)
				}
				for _, term := range []string{"etcd/client", "consul/api", "hashicorp/memberlist", "redis/go-redis"} {
					if bytes.Contains(b, []byte(term)) {
						t.Errorf("runtime membership dependency %s in %s", term, f)
					}
				}
			}
		}
	case 1:
		a := parsed(t, nil)
		before := a.FleetSnapshot()
		b := parsed(t, map[string]any{"fleet.instances": 1})
		_ = b
		if a.FleetSnapshot() != before {
			t.Fatal("loading peer config changed first instance")
		}
	case 2:
		s := spec(0)
		s.Events = []e2e.FleetEvent{{At: 30 * time.Millisecond, Kind: e2e.EventKill, Instance: 1}}
		r := run(t, s, 1642)
		for _, f := range r.Files {
			if f.FleetSnapshot().PoolShare != 3 || f.FleetSnapshot().Instances != 3 {
				t.Fatal("loss redistributed budget")
			}
		}
	}
}
func steadyAttack(t *testing.T, v int) {
	s := spec(0)
	s.Tenants = 31
	s.Clients = nil
	s.Duration = 18 * time.Second
	s.Service.Fixed = 2 * time.Millisecond
	s.Edits["rate_gate.rate_per_s"] = 900
	s.Edits["rate_gate.burst"] = 3
	s.Edits["coalesce.mode"] = "auto"
	for cycle := 0; cycle < 18; cycle++ {
		for i := 0; i < 6; i++ {
			c := e2e.FleetClientSpec{Tenant: (cycle*3 + i/2) % 31, Start: time.Duration(cycle)*time.Second + time.Duration(i)*time.Millisecond, Until: time.Duration(cycle+1) * time.Second, Think: time.Duration(20+v*10) * time.Millisecond, SQL: func(int, int) []string { return []string{"SELECT v FROM kv WHERE k = 'a'"} }}
			if v == 1 {
				c.Pinned = true
				c.Instance = cycle % 3
			}
			if v == 2 {
				c.Vanish = i == 0
				c.Jitter = 5 * time.Millisecond
			}
			s.Clients = append(s.Clients, c)
		}
	}
	var samples [][9]int64
	s.OnStart = func(r *e2e.FleetResult) {
		for _, at := range []time.Duration{5500 * time.Millisecond, 11500 * time.Millisecond, 17500 * time.Millisecond} {
			r.Fleet.S.At(sim.Time(at), func() {
				var sum [9]int64
				for _, p := range r.Fleet.Proxies {
					e := p.Engine
					a := e.AdmissionSnapshot()
					c := e.CoalesceSnapshot()
					x := e.Snapshot()
					pool, _ := e.PoolSnapshot()
					vals := [9]int64{a.Tenants.Value, a.Fair.States.Value, a.Fair.Active.Value, a.Gate.States.Value, c.NoShareAdded - c.NoShareExpired - c.NoShareEvicted, x.ClientsConnected.Value, x.TimersPending.Value, pool.Open.Value, x.RetryPending.Value}
					for i, n := range vals {
						sum[i] += n
					}
				}
				samples = append(samples, sum)
			})
		}
	}
	r := run(t, s, int64(1650+v))
	if successes(r) == 0 || len(samples) != 3 {
		t.Fatalf("success=%d samples=%v", successes(r), samples)
	}
	tolerance := [9]int64{12, 12, 12, 12, 3, 24, 48, 3, 3}
	for i, tol := range tolerance {
		a, b, c := samples[0][i], samples[1][i], samples[2][i]
		if c-b > tol || b-c > tol || (c > a+tol && c > b && b > a) {
			t.Errorf("gauge %s grows: %d,%d,%d tolerance=%d", e2e.SteadyGauges[i], a, b, c, tol)
		}
	}
	t.Logf("three fleet size samples=%v", samples)
}
func invariantAttack(t *testing.T, v int) {
	t.Log("seed=0 (corrupt public snapshots)")
	s := proxy.Snapshot{}
	switch v {
	case 0:
		s.DrainRequests = 1
	case 1:
		s.DrainRefused = 1
		s.DrainRequests = 1
	case 2:
		s.DrainCut = 1
		s.DrainRequests = 1
	}
	if e := s.Check(); e == nil || !strings.Contains(e.Error(), "drain") {
		t.Fatalf("missing drain invariant, snapshot=%+v error=%v", s, e)
	}
}
func op(kind sim.FaultKind, client int64, at time.Duration) sim.Fault {
	return sim.Fault{Kind: kind, Target: client, At: sim.Time(at)}
}
func refusedAttack(t *testing.T, v int) {
	ops := []sim.Fault{op(e2e.OpConnect, 0, 0), op(e2e.OpConnect, 1, 0), op(e2e.OpSlowRead, 0, 10*time.Millisecond), op(e2e.OpDrain, 0, 20*time.Millisecond), op([]sim.FaultKind{e2e.OpRead, e2e.OpWrite, e2e.OpBegin}[v], 1, 21*time.Millisecond)}
	r := e2e.RunOps(ops, 0)
	t.Log("seed=1")
	if r.Failed() {
		t.Fatal(r.String())
	}
	if r.Engine.DrainRefused != 1 {
		t.Fatalf("new idle request refused-fast=%d want=1 (drain requests=%d)", r.Engine.DrainRefused, r.Engine.DrainRequests)
	}
	if r.Engine.DrainLateLends != 0 {
		t.Fatal("drain lent new request")
	}
}
func fuzzAttack(t *testing.T, v int) {
	t.Log("seed=1 (fuzz engine constant)")
	switch v {
	case 0:
		for _, n := range []int{0, 1, 3, 191, 192, 193, 1 << 20} {
			b := bytes.Repeat([]byte{255}, n)
			o := e2e.DecodeOps(b)
			if len(o) > 48 {
				t.Fatalf("input %d decodes %d ops", n, len(o))
			}
			for _, x := range o {
				if x.Target < 0 || x.Target >= 3 || x.At < 0 || x.At >= sim.Time(32*time.Millisecond) {
					t.Fatalf("unbounded op %+v", x)
				}
			}
		}
	case 1:
		b := bytes.Repeat([]byte{13, 7, 239, 19}, 48)
		a := e2e.DecodeOps(b)
		b[17] ^= 129
		c := e2e.DecodeOps(b)
		changed := 0
		for i := range a {
			if a[i] != c[i] {
				changed++
			}
		}
		if changed > 1 || e2e.OpSeed != 1 {
			t.Fatalf("decoder changed %d operations / seed=%d", changed, e2e.OpSeed)
		}
	case 2:
		delay := op(e2e.OpDBFirstByte, 0, 0)
		delay.Arg1 = 63
		ops := []sim.Fault{op(e2e.OpConnect, 0, 0), op(e2e.OpConnect, 1, 0), delay, op(e2e.OpSlowRead, 0, 10*time.Millisecond), op(e2e.OpSlowRead, 1, time.Millisecond), op(e2e.OpDrain, 0, time.Millisecond), op(e2e.OpAdvance, 0, 20*time.Millisecond)}
		a := e2e.RunOps(ops, 0)
		if a.Failed() {
			t.Fatal(a.String())
		}
		b := e2e.RunOps(ops, proxy.PlantDrainSkipsUnwritten)
		if !b.Failed() {
			t.Fatalf("drain unwritten-request plant escaped: received=%d drainRequests=%d starts=%d served=%d other=%d", b.Engine.Received, b.Engine.DrainRequests, b.Engine.DrainStarts, b.Engine.DrainServed, b.Engine.DrainOther)
		}
	}
}
func docAttack(t *testing.T, v int) {
	t.Log("seed=0 (tracked artifacts)")
	b, e := os.ReadFile("../../../docs/fleet-guarantees.md")
	if e != nil {
		t.Fatal(e)
	}
	s := string(b)
	switch v {
	case 0:
		for _, row := range strings.Split(s, "\n") {
			if strings.HasPrefix(row, "| Retry budget") && strings.Contains(row, "not measured") {
				t.Fatal("conditional retry-budget row has no fleet measurement: " + row)
			}
		}
	case 1:
		for _, key := range []string{"pool.max_connecting", "queue.capacity", "limits.max_clients", "limits.max_startup", "coalesce.max_flights", "coalesce.max_waiters", "coalesce.max_reply_bytes", "retry.bucket_cap", "rate_gate.burst", "limit.floor", "limit.max_step"} {
			if !strings.Contains(s, "`"+key+"`") {
				t.Errorf("missing per-instance budget row %s", key)
			}
		}
	case 2:
		b, e := os.ReadFile("../../../scripts/gen-docs.d/c13-fleet.sh")
		if e != nil {
			t.Fatal(e)
		}
		if !bytes.Contains(b, []byte("TestFleetGuaranteesDocument")) || !bytes.Contains(b, []byte("--check")) {
			t.Fatalf("generator not linked to measured scenario/check: %s", b)
		}
	}
}
