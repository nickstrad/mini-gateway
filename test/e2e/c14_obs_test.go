package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/csvflush"
	"github.com/nickstrad/mini-gateway/internal/obs/enginesrc"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

const (
	obsClients        = 4
	obsConns          = 8
	obsThink          = 2 * time.Millisecond
	obsWarmQueries    = 3
	obsWindow         = 4 * time.Second
	obsQueueClients   = 32
	obsQueueConns     = 2
	obsQueueSQL       = "SELECT pg_sleep(0.005)"
	obsFastSQL        = "SELECT 1"
	obsDownConns      = 2
	obsDownPace       = 20 * time.Millisecond
	obsPollEvery      = 10 * time.Millisecond
	obsDegradedMargin = 500 * time.Millisecond
	obsRecoverBy      = 30 * time.Second
	obsReadyBy        = 60 * time.Second
	obsDockerTimeout  = 60 * time.Second
	obsHealthTimeout  = time.Second
	obsDownSuffix     = "-c14-down"
)

func obsSnapshot(points map[string]int64, stmt, wait []obs.Bucket) obs.InstanceSnapshot {
	s := obs.InstanceSnapshot{Instance: "x"}
	full := map[string]int64{}
	for _, m := range readerCounters {
		full[m] = 0
	}
	for m, v := range points {
		full[m] = v
	}
	for m, v := range full {
		s.Points = append(s.Points, obs.Point{Component: obs.ComponentEngine, Metric: m, Kind: obs.KindCounter, Value: v})
	}
	s.Hists = append(s.Hists, obs.HistPoint{Component: obs.ComponentEngine, Metric: "statement_time", Unit: obs.UnitNs, Buckets: stmt},
		obs.HistPoint{Component: obs.ComponentEngine, Metric: "queue_wait", Unit: obs.UnitNs, Buckets: wait})
	s.Sort()
	return s
}

func ms(n int64) int64 { return n * int64(time.Millisecond) }

func readerCase(points map[string]int64, stmtMs, waitMs int64, n int64) Reading {
	before := obsSnapshot(map[string]int64{"database_capacity": 8}, nil, nil)
	p := map[string]int64{"requests_received": n, "database_capacity": 8}
	for k, v := range points {
		p[k] = v
	}
	after := obsSnapshot(p, []obs.Bucket{{Lo: ms(stmtMs) - 1000, Hi: ms(stmtMs), Count: n}}, []obs.Bucket{{Lo: ms(waitMs) - 1000, Hi: ms(waitMs), Count: n}})
	return ReadSlow(before, after, ReaderPlantNone)
}

// TestAcceptanceReaderNamesEachCulprit proves ReadSlow maps every bottleneck
// pattern and precedence edge to its expected Culprit.
func TestAcceptanceReaderNamesEachCulprit(t *testing.T) {
	cases := []struct {
		name   string
		points map[string]int64
		stmt   int64
		wait   int64
		n      int64
		want   Culprit
	}{
		{"slow statements", nil, 26, 1, 500, CulpritDatabase},
		{"fast statements", nil, 1, 1, 500, CulpritNone},
		{"statements just under the floor", nil, 9, 1, 500, CulpritNone},
		{"statements at the floor", nil, 10, 1, 500, CulpritDatabase},
		{"waits longer than statements", nil, 6, 80, 500, CulpritQueue},
		{"a shed with fast statements", map[string]int64{"requests_shed": 1}, 1, 1, 500, CulpritQueue},
		{"a shed beats slow statements", map[string]int64{"requests_shed": 3}, 40, 1, 500, CulpritQueue},
		{"waits shorter than slow statements", nil, 40, 20, 500, CulpritDatabase},
		{"re-dialling past the pool size", map[string]int64{"database_dials": 9}, 40, 1, 500, CulpritDialling},
		{"dials within the pool size", map[string]int64{"database_dials": 8}, 40, 1, 500, CulpritDatabase},
		{"a failed dial", map[string]int64{"database_dial_failures": 1}, 1, 1, 500, CulpritDialling},
		{"a paused relay", map[string]int64{"relay_pauses": 2}, 40, 1, 500, CulpritClient},
		{"a dropped client", map[string]int64{"clients_dropped": 1, "requests_shed": 1}, 1, 1, 500, CulpritClient},
		{"too little traffic", nil, 40, 1, ReaderMinRequests - 1, CulpritNone},
		{"just enough traffic", nil, 40, 1, ReaderMinRequests, CulpritDatabase},
	}
	for _, c := range cases {
		if got := readerCase(c.points, c.stmt, c.wait, c.n); got.Culprit != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// TestAcceptanceReaderReadsTheWindowNotTheTotal proves ReadSlow computes
// histogram medians over the delta between before and after rather than cumulative totals.
func TestAcceptanceReaderReadsTheWindowNotTheTotal(t *testing.T) {
	slow := []obs.Bucket{{Lo: ms(40) - 1000, Hi: ms(40), Count: 1000}}
	before := obsSnapshot(map[string]int64{"requests_received": 1000, "database_capacity": 8}, slow, nil)
	after := obsSnapshot(map[string]int64{"requests_received": 1600, "database_capacity": 8},
		append([]obs.Bucket{{Lo: ms(1) - 1000, Hi: ms(1), Count: 600}}, slow...), []obs.Bucket{{Lo: 0, Hi: 1000, Count: 600}})
	r := ReadSlow(before, after, ReaderPlantNone)
	if r.Culprit != CulpritNone || r.Requests != 600 || r.Statements != 600 || r.Statement != time.Millisecond {
		t.Fatalf("the window holds 600 fast statements after 1000 slow ones: %s", r)
	}
	if ReadSlow(obsSnapshot(nil, nil, nil), after, ReaderPlantNone).Culprit != CulpritDatabase {
		t.Fatal("from zero the slow statements are the median")
	}
}

// TestAcceptanceReaderCanaryAlwaysDatabaseFailsTheChecks proves the always-database
// canary fails the control and queue arm checks and unknown arms are rejected.
func TestAcceptanceReaderCanaryAlwaysDatabaseFailsTheChecks(t *testing.T) {
	control := readerCase(nil, 1, 1, 500)
	queue := readerCase(map[string]int64{"requests_shed": 10}, 6, 80, 500)
	if err := CheckReading(ObsArmControl, control); err != nil {
		t.Fatal(err)
	}
	if err := CheckReading(ObsArmQueue, queue); err != nil {
		t.Fatal(err)
	}
	before := obsSnapshot(map[string]int64{"database_capacity": 8}, nil, nil)
	planted := ReadSlow(before, obsSnapshot(map[string]int64{"requests_received": 500, "database_capacity": 8},
		[]obs.Bucket{{Lo: 0, Hi: ms(1), Count: 500}}, []obs.Bucket{{Lo: 0, Hi: ms(1), Count: 500}}), ReaderPlantAlwaysDatabase)
	if CheckReading(ObsArmControl, planted) == nil || CheckReading(ObsArmQueue, planted) == nil {
		t.Fatalf("the reader that always answers database passed the control or the queue check: %s", planted)
	}
	if CheckReading("gw-unknown", control) == nil {
		t.Fatal("an arm without an expected answer passed")
	}
}

// TestDegradedBoundAddsItsParts proves DegradedBound sums its four derived
// components and enforces Limit() inclusively.
func TestDegradedBoundAddsItsParts(t *testing.T) {
	b := DegradedBound{Stop: 300 * time.Millisecond, RedialDelay: 100 * time.Millisecond, DialPace: 100 * time.Millisecond,
		Publish: 200 * time.Millisecond, Margin: 500 * time.Millisecond}
	if b.Derived() != 700*time.Millisecond || b.Limit() != 1200*time.Millisecond {
		t.Fatalf("derived %v limit %v, want 700ms and 1.2s", b.Derived(), b.Limit())
	}
	if b.Check(1200*time.Millisecond) != nil || b.Check(1201*time.Millisecond) == nil {
		t.Fatal("the bound is not inclusive at its limit")
	}
}

type obsArm struct {
	name    string
	delay   time.Duration
	clients int
	conns   int
	sql     string
	queue   map[string]any
}

func obsArms() []obsArm {
	return []obsArm{
		{name: ObsArmDelay, delay: ObsDelay, clients: obsClients, conns: obsConns, sql: obsFastSQL},
		{name: ObsArmControl, delay: 0, clients: obsClients, conns: obsConns, sql: obsFastSQL},
		{name: ObsArmQueue, delay: 0, clients: obsQueueClients, conns: obsQueueConns, sql: obsQueueSQL, queue: map[string]any{}},
	}
}

func statsAfter(t *testing.T, admin string, seq int64) obs.InstanceSnapshot {
	t.Helper()
	deadline := time.Now().Add(freshStatsDeadline)
	for {
		s := adminStats(t, admin)
		if s.Seq > seq {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("/stats did not publish after seq %d within %v", seq, freshStatsDeadline)
		}
		time.Sleep(obsPollEvery)
	}
}

func dialAll(t *testing.T, env *RealEnv, g *Gateway, n int) []*RealClient {
	t.Helper()
	out := make([]*RealClient, n)
	for i := range out {
		c, err := env.Dial(g, 0, false)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = c
	}
	t.Cleanup(func() {
		for _, c := range out {
			c.Close()
		}
	})
	return out
}

func loop(clients []*RealClient, sql string, think time.Duration, until time.Time) (int64, int64, error) {
	var ok, failed atomic.Int64
	var wg sync.WaitGroup
	var mu sync.Mutex
	var first error
	for _, c := range clients {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for time.Now().Before(until) {
				got := c.Query(sql)
				switch {
				case HasToken(got, "closed:"):
					mu.Lock()
					first = errors.Join(first, errors.New(strings.Join(got, " ")))
					mu.Unlock()
					return
				case HasToken(got, "ZI") && !strings.HasPrefix(got[0], "E:"):
					ok.Add(1)
				default:
					failed.Add(1)
				}
				time.Sleep(think)
			}
		}()
	}
	wg.Wait()
	return ok.Load(), failed.Load(), first
}

func instanceFinal(t *testing.T, env *RealEnv, scenario, instance string) obs.InstanceSnapshot {
	t.Helper()
	runs, err := filepath.Glob(filepath.Join(env.RunDir, scenario, instance, "*"))
	if err != nil || len(runs) == 0 {
		t.Fatalf("no CSV run for %s/%s: %v", scenario, instance, err)
	}
	sort.Strings(runs)
	run := runs[len(runs)-1]
	r, err := csvflush.Read(run)
	if err != nil {
		t.Fatal(err)
	}
	seqs := r.FlushSeqs(instance)
	if len(seqs) == 0 {
		t.Fatalf("%s: no flush", run)
	}
	final := r.Snapshot(instance, seqs[len(seqs)-1])
	if err := csvflush.RoundTrip(run, final); err != nil {
		t.Fatalf("round trip: %v", err)
	}
	if err := realConservation(final); err != nil {
		t.Fatalf("%s: %v", run, err)
	}
	return final
}

type obsWindowStats struct {
	before, after obs.InstanceSnapshot
}

func runObsArm(t *testing.T, env *RealEnv, a obsArm) obsWindowStats {
	t.Helper()
	relay, err := StartDelayRelay(env.PGAddr, a.delay)
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()
	g := gateway(t, env, GatewayOpts{Scenario: ObsScenario, Instance: a.name, Conns: a.conns, Tenants: 1, DBAddr: relay.Addr(), Queue: a.queue})
	clients := dialAll(t, env, g, a.clients)
	for range obsWarmQueries {
		for _, c := range clients {
			if got := c.Query(obsFastSQL); HasToken(got, "closed:") {
				t.Fatalf("%s warm-up: %v", a.name, got)
			}
		}
	}
	before := statsAfter(t, g.Admin, adminStats(t, g.Admin).Seq)
	ok, failed, err := loop(clients, a.sql, obsThink, time.Now().Add(obsWindow))
	if err != nil {
		t.Fatalf("%s: %v", a.name, err)
	}
	after := statsAfter(t, g.Admin, adminStats(t, g.Admin).Seq)
	r := ReadSlow(before, after, ReaderPlantNone)
	none := obs.Labels{}
	t.Logf("%s: relay delay %v over %d chunks; %d ok, %d error replies in %v; reader: %s; limit %d, lowest %d, decreases %d, over-threshold signals %d",
		a.name, a.delay, relay.DelayedChunks(), ok, failed, obsWindow, r, after.Value(obs.ComponentAdmission, "limit", none),
		after.Value(obs.ComponentAdmission, "limit_lowest", none), after.Sum(obs.ComponentAdmission, "limit_decreases"),
		after.Value(obs.ComponentAdmission, "limit_signals", obs.Labels{Outcome: "over"}))
	if a.delay > 0 && relay.DelayedChunks() == 0 {
		t.Fatalf("%s: the relay delayed nothing", a.name)
	}
	for _, c := range clients {
		c.Close()
	}
	if err := g.Stop(); err != nil {
		t.Fatal(err)
	}
	instanceFinal(t, env, ObsScenario, a.name)
	return obsWindowStats{before: before, after: after}
}

type ownPostgres struct {
	name string
	addr string
}

// startOwnPostgres launches a dedicated Postgres container without --rm so the
// degraded-health arm can run docker stop and docker start without deleting it.
func startOwnPostgres(env *RealEnv, name string) (*ownPostgres, error) {
	addr, err := FreePort()
	if err != nil {
		return nil, err
	}
	p := &ownPostgres{name: name, addr: addr}
	port := addr[strings.LastIndex(addr, ":")+1:]
	script := "cp /certs/server.crt /certs/server.key /tmp/ && chown postgres /tmp/server.crt /tmp/server.key && chmod 600 /tmp/server.key && " +
		"exec docker-entrypoint.sh postgres -c ssl=on -c ssl_cert_file=/tmp/server.crt -c ssl_key_file=/tmp/server.key -c shared_buffers=32MB"
	if out, err := dockerCtx("run", "-d", "--name", name, "-p", "127.0.0.1:"+port+":5432",
		"-e", "POSTGRES_PASSWORD="+RealSuperPass, "-e", "POSTGRES_HOST_AUTH_METHOD=scram-sha-256",
		"-e", "POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256", "-e", "POSTGRES_DB="+RealDatabase,
		"-v", env.CertDir+":/certs:ro", "--entrypoint", "bash", pgImage, "-c", script); err != nil {
		return p, errors.Join(err, errors.New(out))
	}
	return p, nil
}

func dockerCtx(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), obsDockerTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (p *ownPostgres) super() (*RealClient, error) {
	return DialReal(p.addr, DialOptions{User: "postgres", Password: RealSuperPass, Database: RealDatabase})
}

func (p *ownPostgres) ready(by time.Duration, setup bool) error {
	deadline := time.Now().Add(by)
	var last error
	for time.Now().Before(deadline) {
		c, err := p.super()
		if err == nil {
			got := c.Query("SELECT 1")
			if HasToken(got, "D:1") && setup {
				got = c.Query("CREATE ROLE " + RealBackendUser + " LOGIN PASSWORD '" + RealBackendPass + "'")
				c.Close()
				if HasToken(got, "E:") {
					return errors.New(strings.Join(got, " "))
				}
				return nil
			}
			c.Close()
			if HasToken(got, "D:1") {
				return nil
			}
		}
		last = err
		time.Sleep(readyPause)
	}
	return errors.Join(errors.New("own postgres did not become ready"), last)
}

type healthBody struct {
	State  string `json:"state"`
	Checks []struct {
		Name   string `json:"name"`
		State  string `json:"state"`
		Reason string `json:"reason"`
	} `json:"checks"`
}

func databaseCheck(client *http.Client, admin string) (string, error) {
	resp, err := client.Get("http://" + admin + "/healthz")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var h healthBody
	if err := json.Unmarshal(b, &h); err != nil {
		return "", err
	}
	for _, c := range h.Checks {
		if c.Name == enginesrc.CheckDatabase {
			return c.State, nil
		}
	}
	return "", errors.New("no database check in " + string(b))
}

func waitCheck(client *http.Client, admin, want string, by time.Duration) (time.Time, error) {
	deadline := time.Now().Add(by)
	for time.Now().Before(deadline) {
		if got, err := databaseCheck(client, admin); err == nil && got == want {
			return time.Now(), nil
		}
		time.Sleep(obsPollEvery)
	}
	return time.Time{}, errors.New("the database check did not say " + want + " within " + by.String())
}

func publishInterval(env *RealEnv) (time.Duration, error) {
	cfg := env.gatewayConfig(GatewayOpts{}, "")
	o, _ := cfg["obs"].(map[string]any)
	s, _ := o["publish_interval"].(string)
	return time.ParseDuration(s)
}

func dialPace(env *RealEnv) time.Duration {
	cfg := env.gatewayConfig(GatewayOpts{}, "")
	f, _ := cfg["fleet"].(map[string]any)
	rate, _ := f["connect_rate_per_s"].(int)
	if rate < 1 {
		return 0
	}
	return time.Second / time.Duration(rate)
}

type pacedClient struct {
	ok, failed atomic.Int64
	stop       chan struct{}
	done       chan struct{}
}

func startPaced(env *RealEnv, g *Gateway) *pacedClient {
	p := &pacedClient{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(p.done)
		var c *RealClient
		defer func() {
			if c != nil {
				c.Close()
			}
		}()
		for {
			select {
			case <-p.stop:
				return
			case <-time.After(obsDownPace):
			}
			if c == nil {
				var err error
				if c, err = env.Dial(g, 0, false); err != nil {
					c = nil
					p.failed.Add(1)
					continue
				}
			}
			got := c.Query(obsFastSQL)
			switch {
			case HasToken(got, "closed:"):
				c.Abort()
				c = nil
				p.failed.Add(1)
			case HasToken(got, "D:1"):
				p.ok.Add(1)
			default:
				p.failed.Add(1)
			}
		}
	}()
	return p
}

func (p *pacedClient) Stop() {
	close(p.stop)
	<-p.done
}

func runDegradedArm(t *testing.T, env *RealEnv, pg *ownPostgres) {
	t.Helper()
	publish, err := publishInterval(env)
	if err != nil {
		t.Fatal(err)
	}
	g := gateway(t, env, GatewayOpts{Scenario: ObsDownScenario, Instance: ObsArmDown, Conns: obsDownConns, Tenants: 1, DBAddr: pg.addr})
	client := &http.Client{Timeout: obsHealthTimeout}
	paced := startPaced(env, g)
	stopped := false
	defer func() {
		if !stopped {
			paced.Stop()
		}
	}()
	if _, err := waitCheck(client, g.Admin, "ok", obsRecoverBy); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(obsRecoverBy); paced.ok.Load() == 0; {
		if time.Now().After(deadline) {
			t.Fatal("no statement succeeded before the stop")
		}
		time.Sleep(obsPollEvery)
	}
	var degradedAt atomic.Int64
	pollStop := make(chan struct{})
	pollDone := make(chan struct{})
	go func() {
		defer close(pollDone)
		for {
			select {
			case <-pollStop:
				return
			default:
			}
			if got, err := databaseCheck(client, g.Admin); err == nil && got == "degraded" {
				degradedAt.CompareAndSwap(0, time.Now().UnixNano())
			}
			time.Sleep(obsPollEvery)
		}
	}()
	if got, err := databaseCheck(client, g.Admin); err != nil || got != "ok" {
		t.Fatalf("before the stop the database check says %q: %v", got, err)
	}
	t0 := time.Now()
	if out, err := dockerCtx("stop", pg.name); err != nil {
		t.Fatalf("docker stop: %v: %s", err, out)
	}
	t1 := time.Now()
	b := DegradedBound{Stop: t1.Sub(t0), RedialDelay: proxy.DefaultRedialDelay, DialPace: dialPace(env), Publish: publish, Margin: obsDegradedMargin}
	for deadline := t0.Add(b.Limit() + obsRecoverBy); degradedAt.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(obsPollEvery)
	}
	close(pollStop)
	<-pollDone
	if degradedAt.Load() == 0 {
		t.Fatalf("health never said degraded after docker stop (%v)", b.Stop)
	}
	took := time.Unix(0, degradedAt.Load()).Sub(t0)
	t.Logf("%s: docker stop took %v; database check degraded %v after the stop began (%v after it returned); derived bound %v, limit with margin %v, measured/derived %.2f; statements ok %d, failed %d",
		ObsArmDown, b.Stop, took, took-b.Stop, b.Derived(), b.Limit(), float64(took)/float64(b.Derived()), paced.ok.Load(), paced.failed.Load())
	if err := b.Check(took); err != nil {
		t.Fatal(err)
	}
	okBefore := paced.ok.Load()
	if out, err := dockerCtx("start", pg.name); err != nil {
		t.Fatalf("docker start: %v: %s", err, out)
	}
	if err := pg.ready(obsReadyBy, false); err != nil {
		t.Fatal(err)
	}
	if _, err := waitCheck(client, g.Admin, "ok", obsRecoverBy); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(obsRecoverBy); paced.ok.Load() == okBefore; {
		if time.Now().After(deadline) {
			t.Fatal("no statement succeeded after the database came back")
		}
		time.Sleep(obsPollEvery)
	}
	paced.Stop()
	stopped = true
	if err := g.Stop(); err != nil {
		t.Fatal(err)
	}
	final := instanceFinal(t, env, ObsDownScenario, ObsArmDown)
	if final.Value(obs.ComponentEngine, enginesrc.MetricDatabaseDown, obs.Labels{}) != 0 || final.Sum(obs.ComponentEngine, "database_connect_failures") == 0 {
		t.Fatalf("final flush: database_down %d, connect failures %d", final.Value(obs.ComponentEngine, enginesrc.MetricDatabaseDown, obs.Labels{}),
			final.Sum(obs.ComponentEngine, "database_connect_failures"))
	}
}

// TestTierRObservabilityAcceptanceWhatIsSlowAndTimeToDegraded proves ReadSlow
// identifies database delay, clean control, and queue overload from /stats alone,
// and that /healthz reports degraded within DegradedBound after docker stop and recovers on start.
func TestTierRObservabilityAcceptanceWhatIsSlowAndTimeToDegraded(t *testing.T) {
	env := tierR(t)
	if testing.Short() {
		t.Skip("tier R acceptance: not under -short")
	}
	pg, err := startOwnPostgres(env, realSetup.Container+obsDownSuffix)
	t.Cleanup(func() {
		if pg != nil {
			_, _ = dockerCtx("rm", "-f", "-v", pg.name)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	windows := map[string]obsWindowStats{}
	for _, a := range obsArms() {
		windows[a.name] = runObsArm(t, env, a)
	}
	for _, a := range obsArms() {
		w := windows[a.name]
		if err := CheckReading(a.name, ReadSlow(w.before, w.after, ReaderPlantNone)); err != nil {
			t.Error(err)
		}
		if err := CheckReading(a.name, ReadSlow(w.before, w.after, ReaderPlantAlwaysDatabase)); a.name != ObsArmDelay && err == nil {
			t.Errorf("%s: the reader that always answers database passed", a.name)
		}
	}
	if err := pg.ready(obsReadyBy, true); err != nil {
		t.Fatal(err)
	}
	runDegradedArm(t, env, pg)
}

// TestAcceptanceReaderFailsClosedWithoutItsSignals proves omitting any required
// counter, histogram, or histogram sample makes ReadSlow return CulpritUnread.
func TestAcceptanceReaderFailsClosedWithoutItsSignals(t *testing.T) {
	before := obsSnapshot(map[string]int64{"database_capacity": 8}, nil, nil)
	full := func() obs.InstanceSnapshot {
		return obsSnapshot(map[string]int64{"requests_received": 500, "database_capacity": 8},
			[]obs.Bucket{{Lo: 0, Hi: ms(1), Count: 500}}, []obs.Bucket{{Lo: 0, Hi: ms(1), Count: 500}})
	}
	if r := ReadSlow(before, full(), ReaderPlantNone); CheckReading(ObsArmControl, r) != nil {
		t.Fatalf("the complete control reading: %s", r)
	}
	for _, h := range readerHistograms {
		after := full()
		after.Hists = slices.DeleteFunc(after.Hists, func(p obs.HistPoint) bool { return p.Metric == h })
		if r := ReadSlow(before, after, ReaderPlantNone); r.Culprit != CulpritUnread || CheckReading(ObsArmControl, r) == nil {
			t.Errorf("the control without its %s histogram: %s", h, r)
		}
	}
	empty := full()
	for i := range empty.Hists {
		empty.Hists[i].Buckets = nil
	}
	if r := ReadSlow(before, empty, ReaderPlantNone); r.Culprit != CulpritUnread {
		t.Errorf("500 requests and no statement samples: %s", r)
	}
	for _, m := range readerCounters {
		after := full()
		after.Points = slices.DeleteFunc(after.Points, func(p obs.Point) bool { return p.Metric == m })
		if r := ReadSlow(before, after, ReaderPlantNone); r.Culprit != CulpritUnread {
			t.Errorf("the control without %s: %s", m, r)
		}
	}
}
