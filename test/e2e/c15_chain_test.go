package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/catalog"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
	"github.com/nickstrad/mini-gateway/internal/proxy/proxysim"
)

const (
	chainTenants      = 40
	chainPeriod       = 400 * time.Millisecond
	chainLateAfter    = 2 * time.Second
	chainPushInterval = "1s"
	chainSteady       = 6 * time.Second
	chainOutage       = 6 * time.Second
	chainPause        = 4 * time.Second
	chainTail         = 4 * time.Second
	chainFleetLoad    = 8 * time.Second
	chainFleetSize    = 3
	chainSettle       = 45 * time.Second
	chainStopBound    = 60 * time.Second
	chainHealthEvery  = 250 * time.Millisecond
	chainPushedFamily = "mg_obs_publishes_total"
	chainIntervalNs   = int64(time.Second)
	chainFleetMatch   = "gw-c15-[0-9]+"
)

type chainEnv struct {
	otlp, prom, collector, dir, prefix string
	result                             string
	meta                               ChainResult
}

func chainEnvFrom(t *testing.T) chainEnv {
	if os.Getenv("MG_OBS_CHAIN") != "1" {
		t.Skip("the OTLP chain check runs only from scripts/obs-chain.sh (MG_OBS_CHAIN=1)")
	}
	e := chainEnv{otlp: os.Getenv("OBS_CHAIN_OTLP"), prom: os.Getenv("OBS_CHAIN_PROM"), collector: os.Getenv("OBS_CHAIN_COLLECTOR"),
		dir: os.Getenv("OBS_CHAIN_DIR"), prefix: os.Getenv("OBS_CHAIN_PROJECT"), result: os.Getenv("OBS_CHAIN_RESULT")}
	if e.otlp == "" || e.prom == "" || e.collector == "" || e.dir == "" || e.prefix == "" || e.result == "" {
		t.Fatal("OBS_CHAIN_OTLP, OBS_CHAIN_PROM, OBS_CHAIN_COLLECTOR, OBS_CHAIN_DIR, OBS_CHAIN_PROJECT and OBS_CHAIN_RESULT are required")
	}
	if m := os.Getenv("OBS_CHAIN_META"); m != "" {
		if err := json.Unmarshal([]byte(m), &e.meta); err != nil {
			t.Fatalf("OBS_CHAIN_META: %v", err)
		}
	}
	return e
}

type chainLoad struct {
	mu       sync.Mutex
	intended int
	served   int
	errors   int
	late     int
}

func (l *chainLoad) run(env *RealEnv, addr func(tenant int) string, d time.Duration, wg *sync.WaitGroup) {
	start := time.Now()
	n := int(d / chainPeriod)
	for tn := 0; tn < chainTenants; tn++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := proxysim.TenantName(tn)
			l.add(n, 0, 0, 0)
			c, err := DialReal(addr(tn), DialOptions{User: name, Password: proxysim.TenantPassword(name), Database: RealDatabase, TLS: env.ClientTLS()})
			if err != nil {
				l.add(0, 0, n, 0)
				return
			}
			defer c.Close()
			for k := 0; k < n; k++ {
				at := start.Add(time.Duration(k) * chainPeriod)
				time.Sleep(time.Until(at))
				got := c.Query("SELECT " + strconv.Itoa(tn))
				switch {
				case HasToken(got, "E:") || HasToken(got, "closed:") || !HasToken(got, "D:"+strconv.Itoa(tn)):
					l.add(0, 0, 1, 0)
				case time.Since(at) > chainLateAfter:
					l.add(0, 1, 0, 1)
				default:
					l.add(0, 1, 0, 0)
				}
			}
		}()
	}
}

func (l *chainLoad) add(intended, served, errs, late int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.intended += intended
	l.served += served
	l.errors += errs
	l.late += late
}

type healthSample struct {
	at        time.Time
	state     string
	collector string
	others    []string
}

type healthLog struct {
	mu      sync.Mutex
	samples []healthSample
	stop    chan struct{}
	done    chan struct{}
}

func sampleHealth(admin string) *healthLog {
	h := &healthLog{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(h.done)
		c := http.Client{Timeout: time.Second}
		tick := time.NewTicker(chainHealthEvery)
		defer tick.Stop()
		for {
			select {
			case <-h.stop:
				return
			case <-tick.C:
			}
			resp, err := c.Get("http://" + admin + "/healthz")
			if err != nil {
				continue
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			var v struct {
				State  string                                 `json:"state"`
				Checks []struct{ Name, State, Reason string } `json:"checks"`
			}
			if json.Unmarshal(b, &v) != nil {
				continue
			}
			s := healthSample{at: time.Now(), state: v.State}
			for _, ch := range v.Checks {
				if ch.Name == obs.CheckCollector {
					s.collector = ch.State + ": " + ch.Reason
				} else if ch.State != "ok" {
					s.others = append(s.others, ch.Name+"="+ch.State+": "+ch.Reason)
				}
			}
			h.mu.Lock()
			h.samples = append(h.samples, s)
			h.mu.Unlock()
		}
	}()
	return h
}

func (h *healthLog) end() []healthSample {
	close(h.stop)
	<-h.done
	return h.samples
}

type chainRun struct {
	t      *testing.T
	e      chainEnv
	reg    *obs.Registry
	checks []ChainCheck
	timing map[string]string
}

func (r *chainRun) check(c ChainCheck) {
	r.checks = append(r.checks, verdict(c))
}

func (r *chainRun) docker(args ...string) {
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		r.t.Fatalf("docker %v: %v: %s", args, err, out)
	}
}

func runDirOf(t *testing.T, root, scenario, instance string) string {
	m, err := filepath.Glob(filepath.Join(root, scenario, instance, "*", "run.csv"))
	if err != nil || len(m) != 1 {
		t.Fatalf("run directory of %s/%s: %v %v", scenario, instance, m, err)
	}
	return filepath.Dir(m[0])
}

func (r *chainRun) finalRows(dirs ...string) ([]ChainMetricRow, []ChainHistRow) {
	ms, err := ChainSQL[ChainMetricRow](DuckDBPath(), "final-metrics.sql", dirs...)
	if err != nil {
		r.t.Fatal(err)
	}
	hs, err := ChainSQL[ChainHistRow](DuckDBPath(), "final-hist.sql", dirs...)
	if err != nil {
		r.t.Fatal(err)
	}
	return ms, hs
}

func (r *chainRun) waitPushed(instance string, publishes int64) time.Duration {
	start := time.Now()
	var last []PromSample
	for time.Since(start) < chainSettle {
		s, err := PromQuery(r.e.prom, chainPushedFamily+`{instance="`+instance+`"}`)
		if err == nil && len(s) == 1 && int64(s[0].Value) == publishes {
			return time.Since(start)
		}
		last = s
		time.Sleep(200 * time.Millisecond)
	}
	r.check(ChainCheck{Name: instance + "/final-push", Claim: "E4", Observed: fmt.Sprint(last), Expected: strconv.FormatInt(publishes, 10),
		Problems: []string{"Prometheus never showed the final flush's obs.publishes"}})
	return -1
}

func (r *chainRun) compare(instance string, ms []ChainMetricRow, hs []ChainHistRow) (obs.InstanceSnapshot, map[string]bool) {
	snap := SnapshotFromRows(instance, ms, hs)
	pub := snap.Value(obs.ComponentObs, obs.MetricPublishes, obs.Labels{})
	if d := r.waitPushed(instance, pub); d >= 0 {
		r.check(ChainCheck{Name: instance + "/final-push", Claim: "E4", Compared: 1, Observed: strconv.FormatInt(pub, 10) + " in Prometheus after " + d.Round(time.Millisecond).String(),
			Expected: strconv.FormatInt(pub, 10) + " (final CSV flush)"})
	}
	prom, err := PromQuery(r.e.prom, `{__name__=~"mg_.+",instance="`+instance+`"}`)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, c := range CompareChain(ChainInput{Registry: r.reg, Instance: instance, TenantMax: promtext.DefaultTenantMax, Prom: prom, CSV: snap}) {
		r.check(c)
	}
	return snap, LabelledTenants(prom)
}

type flushRow struct {
	Instance string `json:"instance"`
	FlushSeq int64  `json:"flush_seq"`
	TNs      int64  `json:"t_ns"`
	Metric   string `json:"metric"`
	Reason   string `json:"reason"`
	Value    int64  `json:"value"`
}

func trouble(rows []flushRow, by time.Time, metrics ...string) int64 {
	last := int64(-1)
	for _, f := range rows {
		if f.TNs <= by.UnixNano() {
			last = max(last, f.FlushSeq)
		}
	}
	n := int64(0)
	for _, f := range rows {
		if f.FlushSeq == last && slices.Contains(metrics, f.Metric) {
			n += f.Value
		}
	}
	return n
}

func value(rows []flushRow, seq int64, metric, reason string) (int64, bool) {
	for _, f := range rows {
		if f.FlushSeq == seq && f.Metric == metric && f.Reason == reason {
			return f.Value, true
		}
	}
	return 0, false
}

// TestObsChain drives the end-to-end gateway -> Collector -> Prometheus chain
// under single-instance outage/pause faults and a three-instance fleet,
// comparing Prometheus against the final CSV flushes and writing ChainResult.
func TestObsChain(t *testing.T) {
	e := chainEnvFrom(t)
	started := time.Now()
	reg, err := catalog.Registry()
	if err != nil {
		t.Fatal(err)
	}
	r := &chainRun{t: t, e: e, reg: reg, timing: map[string]string{}}
	setup, err := StartRealEnv(e.prefix, filepath.Join(e.dir, "csv"))
	defer func() {
		if setup != nil {
			_ = setup.Close()
		}
	}()
	if err != nil {
		t.Fatal(err)
	}
	env := setup.Env
	if env.Verifier, err = TenantVerifiers(chainTenants); err != nil {
		t.Fatal(err)
	}
	otlp := map[string]any{"endpoint": e.otlp, "interval": chainPushInterval}
	r.single(env, otlp)
	r.fleet(env, otlp)
	r.finish(started)
}

func (r *chainRun) single(env *RealEnv, otlp map[string]any) {
	t := r.t
	const inst, scenario = "gw-c15-solo", "obs-chain-single"
	g, err := env.StartGateway(GatewayOpts{Scenario: scenario, Tenants: chainTenants, Conns: 4, Instance: inst, OTLP: otlp})
	if err != nil {
		t.Fatal(err)
	}
	health := sampleHealth(g.Admin)
	var load chainLoad
	var wg sync.WaitGroup
	total := chainSteady + chainOutage + chainPause + chainTail + chainSteady
	load.run(env, func(int) string { return g.Addr }, total, &wg)
	time.Sleep(chainSteady)
	stopAt := time.Now()
	r.docker("stop", "-t", "1", r.e.collector)
	time.Sleep(chainOutage)
	r.docker("start", r.e.collector)
	startAt := time.Now()
	time.Sleep(chainSteady)
	pauseAt := time.Now()
	r.docker("pause", r.e.collector)
	time.Sleep(chainPause)
	r.docker("unpause", r.e.collector)
	unpauseAt := time.Now()
	wg.Wait()
	samples := health.end()
	sigAt := time.Now()
	if err := g.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err, ok := g.Exited(chainStopBound); !ok || err != nil {
		t.Fatalf("the gateway did not exit cleanly on SIGTERM: %v %v", err, ok)
	}
	r.timing["single_stop"] = time.Since(sigAt).Round(time.Millisecond).String()
	r.timing["single_outage"] = stopAt.UTC().Format(time.RFC3339Nano) + " to " + startAt.UTC().Format(time.RFC3339Nano)
	r.timing["single_pause"] = pauseAt.UTC().Format(time.RFC3339Nano) + " to " + unpauseAt.UTC().Format(time.RFC3339Nano)
	dir := runDirOf(t, env.RunDir, scenario, inst)
	ms, hs := r.finalRows(dir)
	r.compare(inst, ms, hs)
	r.goodput(inst, &load)
	flushes, err := ChainSQL[flushRow](DuckDBPath(), "otlp-flushes.sql", dir)
	if err != nil {
		t.Fatal(err)
	}
	r.outage(inst, flushes, stopAt, startAt, pauseAt, unpauseAt)
	r.healthCheck(inst, samples)
	r.configCheck(inst, flushes)
}

func (r *chainRun) goodput(scope string, l *chainLoad) {
	c := ChainCheck{Name: scope + "/goodput", Claim: "F4", Compared: l.intended,
		Observed: fmt.Sprintf("%d served, %d errors, %d late beyond %v", l.served, l.errors, l.late, chainLateAfter),
		Expected: fmt.Sprintf("%d served, 0 errors, 0 late", l.intended)}
	if l.served != l.intended || l.errors != 0 || l.late != 0 || l.intended == 0 {
		c.Problems = append(c.Problems, c.Observed)
	}
	r.check(c)
}

func (r *chainRun) outage(scope string, rows []flushRow, stopAt, startAt, pauseAt, unpauseAt time.Time) {
	moved := []string{obs.MetricOTLPFailures, obs.MetricOTLPDropped}
	before, after := trouble(rows, stopAt, moved...), trouble(rows, startAt, moved...)
	c := ChainCheck{Name: scope + "/outage-counters", Claim: "F4", Compared: 2,
		Observed: fmt.Sprintf("push failures + drops %d before the stop, %d at the restart", before, after), Expected: "moved during the stop"}
	if after <= before {
		c.Problems = append(c.Problems, c.Observed)
	}
	r.check(c)
	pb, pa := trouble(rows, pauseAt, obs.MetricOTLPFailures), trouble(rows, unpauseAt.Add(2*time.Second), obs.MetricOTLPFailures)
	p := ChainCheck{Name: scope + "/pause-counters", Claim: "F4", Compared: 2,
		Observed: fmt.Sprintf("push failures %d before the pause, %d after it", pb, pa), Expected: "moved during the pause (pushes end at the deadline)"}
	if pa <= pb {
		p.Problems = append(p.Problems, p.Observed)
	}
	r.check(p)
}

func (r *chainRun) healthCheck(scope string, samples []healthSample) {
	c := ChainCheck{Name: scope + "/health", Claim: "F4", Compared: len(samples), Expected: "ok, or degraded only with adapter export failing: otlp"}
	ok, degraded := 0, 0
	for _, s := range samples {
		switch {
		case s.state == "ok" && s.collector == "ok: publishing":
			ok++
		case s.state == "degraded" && s.collector == "degraded: adapter export failing: otlp" && len(s.others) == 0:
			degraded++
		default:
			c.Problems = append(c.Problems, fmt.Sprintf("%s: %s, collector %q, other checks %v", s.at.UTC().Format(time.RFC3339Nano), s.state, s.collector, s.others))
		}
	}
	if len(samples) == 0 {
		c.Problems = append(c.Problems, "no health sample was taken")
	}
	c.Observed = fmt.Sprintf("%d samples ok, %d degraded for the otlp adapter", ok, degraded)
	r.check(c)
}

func (r *chainRun) configCheck(scope string, rows []flushRow) {
	first, last := int64(-1), int64(-1)
	var t0, t1 int64
	for _, f := range rows {
		if first < 0 || f.FlushSeq < first {
			first, t0 = f.FlushSeq, f.TNs
		}
		if f.FlushSeq > last {
			last, t1 = f.FlushSeq, f.TNs
		}
	}
	adapters, _ := value(rows, first, obs.MetricAdapters, "")
	_, row := value(rows, first, obs.MetricExportErrors, "otlp")
	iv, _ := value(rows, first, obs.MetricOTLPInterval, "")
	offered, _ := value(rows, last, obs.MetricOTLPOffered, "")
	span := (t1 - t0) / chainIntervalNs
	c := ChainCheck{Name: scope + "/config", Claim: "D2", Compared: 4,
		Observed: fmt.Sprintf("adapters %d, export_errors{reason=otlp} row %v, otlp_interval %d, %d snapshots offered over %d s", adapters, row, iv, offered, span),
		Expected: fmt.Sprintf("adapters 4, the row present, otlp_interval %d, %d to %d offered", chainIntervalNs, span-1, span+3)}
	if adapters != 4 || !row || iv != chainIntervalNs || offered < span-1 || offered > span+3 {
		c.Problems = append(c.Problems, c.Observed)
	}
	r.check(c)
}

func (r *chainRun) fleet(env *RealEnv, otlp map[string]any) {
	t := r.t
	const scenario = "obs-chain-fleet"
	var f RealFleet
	var names []string
	for i := 0; i < chainFleetSize; i++ {
		name := "gw-c15-" + strconv.Itoa(i+1)
		g, err := env.StartGateway(GatewayOpts{Scenario: scenario, Tenants: chainTenants, Instance: name, OTLP: otlp,
			Fleet: map[string]any{"instances": chainFleetSize, "backend_connections": 3 * chainFleetSize, "connect_rate_per_s": 30, "backend_max_connections": 100}})
		if err != nil {
			t.Fatal(err)
		}
		f.Set(i, g)
		names = append(names, name)
	}
	var load chainLoad
	var wg sync.WaitGroup
	load.run(env, func(tn int) string { return f.Addr(tn % chainFleetSize) }, chainFleetLoad, &wg)
	wg.Wait()
	sigAt := time.Now()
	for i := 0; i < chainFleetSize; i++ {
		if err := f.Gateway(i).Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < chainFleetSize; i++ {
		if err, ok := f.Gateway(i).Exited(chainStopBound); !ok || err != nil {
			t.Fatalf("gateway %d did not exit cleanly: %v %v", i, err, ok)
		}
	}
	r.timing["fleet_stop"] = time.Since(sigAt).Round(time.Millisecond).String()
	r.goodput("fleet", &load)
	var snaps []obs.InstanceSnapshot
	union := map[string]bool{}
	for _, n := range names {
		ms, hs := r.finalRows(runDirOf(t, env.RunDir, scenario, n))
		snap, labelled := r.compare(n, ms, hs)
		snaps = append(snaps, snap)
		for k := range labelled {
			union[k] = true
		}
	}
	merged, err := obs.Merge(r.reg, "fleet", snaps...)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := PromQuery(r.e.prom, FleetQuery("sum", chainFleetMatch))
	if err != nil {
		t.Fatal(err)
	}
	maxs, err := PromQuery(r.e.prom, FleetQuery("max", chainFleetMatch))
	if err != nil {
		t.Fatal(err)
	}
	prom, err := FleetProm(r.reg, sum, maxs)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range CompareChain(ChainInput{Registry: r.reg, Instance: "fleet", TenantMax: promtext.DefaultTenantMax, Prom: prom, CSV: merged, Fleet: true, Labelled: union}) {
		r.check(c)
	}
}

func (r *chainRun) finish(started time.Time) {
	res := r.e.meta
	res.Schema, res.Version = ChainResultSchema, ChainResultVersion
	res.Started = started.UTC().Format(time.RFC3339)
	if res.LoadStart == "" {
		res.LoadStart = LoadAverage()
	}
	res.Ended = time.Now().UTC().Format(time.RFC3339)
	res.DurationS = time.Since(started).Round(time.Second).Seconds()
	res.LoadEnd = LoadAverage()
	res.Scenario = map[string]any{"tenants": chainTenants, "tenant_max": promtext.DefaultTenantMax, "statement_period": chainPeriod.String(),
		"late_after": chainLateAfter.String(), "load": "tier R test clients, one connection per tenant, SELECT <n> every period",
		"otlp_interval": chainPushInterval, "publish_interval": "200ms", "steady": chainSteady.String(), "outage_docker_stop": chainOutage.String(),
		"pause_docker_pause": chainPause.String(), "fleet_instances": chainFleetSize, "fleet_load": chainFleetLoad.String()}
	res.CollectorLabels = slices.Clone(ChainCollectorLabels)
	res.Differences = []string{"<family>_sum series of 0 for every histogram (the payload carries no sum)",
		"target_info series per instance", "labels job, instance, otel_scope_name, service_name, service_instance_id on every series",
		"le written as a float (1.0, 1e+06) by Prometheus; compared as integers",
		"zero histogram series in Prometheus for histograms with no samples (the CSV flush has no rows for them)"}
	res.Timings = r.timing
	res.Checks = r.checks
	res.Status = "pass"
	for _, c := range r.checks {
		if !c.Pass() {
			res.Status = "fail"
		}
		fmt.Printf("obs-chain: %-4s %-34s %s | want %s\n", c.Verdict, c.Name, c.Observed, c.Expected)
		for _, p := range c.Problems {
			fmt.Printf("obs-chain:        %s\n", p)
		}
	}
	if len(r.checks) == 0 {
		res.Status = "fail"
	}
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(r.e.result, append(b, '\n'), 0o644); err != nil {
		r.t.Fatal(err)
	}
	if res.Status != "pass" {
		r.t.Fatalf("the chain check failed: %s", strings.Join(failedNames(r.checks), ", "))
	}
}
