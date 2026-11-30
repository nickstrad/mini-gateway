package live_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/loadgen"
	"github.com/nickstrad/mini-gateway/internal/loadgen/live"
	"github.com/nickstrad/mini-gateway/internal/loadgen/loadgentest"
	"github.com/nickstrad/mini-gateway/internal/randdist"
)

// TestTheStormReconnectsEveryCycleAndIsLabelledClosedLoop proves ProfileStorm
// reconnects every cycle, closes all connections afterward, and tags run.csv closed-loop.
func TestTheStormReconnectsEveryCycleAndIsLabelledClosedLoop(t *testing.T) {
	f := loadgentest.Start(t, loadgentest.Options{Delay: 2 * time.Millisecond})
	storm := loadgen.StormShape{Conns: 6, Cycles: 3, PeriodNs: int64(300 * time.Millisecond)}
	p := loadgen.Plan{Seed: 4, Rate: loadgen.StormRate(storm), DurationNs: storm.Cycles * storm.PeriodNs, Tenants: 2, Keys: 10,
		Profile: loadgen.ProfileStorm, Storm: storm}
	o := options(f, p, 6, 1)
	o.CSVDir = t.TempDir()
	res := run(t, o)
	s := res.Snapshot
	if s.Cycles != 3 || s.Intended != 18 || s.Completed[loadgen.OutcomeOK] != 18 || s.ConnsOpen != 0 {
		t.Fatalf("storm: cycles %d intended %d ok %d open %d", s.Cycles, s.Intended, s.Completed[loadgen.OutcomeOK], s.ConnsOpen)
	}
	for _, u := range []string{"t0", "t1"} {
		if n := len(f.Statements(u)); n != 9 {
			t.Fatalf("tenant %s sent %d statements, want 9 (3 connections over 3 cycles)", u, n)
		}
	}
	l, fs := loadgen.SnapshotLatencies(s.Latency), loadgen.SnapshotLatencies(s.LatencyFromSend)
	if l.P50 < fs.P50 {
		t.Fatalf("latency from the cycle start %+v is below the latency from send %+v", l, fs)
	}
	run, err := os.ReadFile(filepath.Join(res.RunDir, "run.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(run), live.ClosedLoopArmPrefix) || !strings.Contains(string(run), "load-storm") {
		t.Fatalf("run.csv does not label the storm closed loop:\n%s", run)
	}
}

// TestScenarioArmAndRunIDFlagsNameTheRun proves explicit Scenario, Arm, and RunID
// override run.csv labels and directory layout while leaving defaults unchanged.
func TestScenarioArmAndRunIDFlagsNameTheRun(t *testing.T) {
	f := loadgentest.Start(t, loadgentest.Options{})
	o := options(f, plan(1, 50, 300*time.Millisecond, 1, loadgen.ProfileFanIn), 1, 8)
	o.CSVDir, o.Scenario, o.Arm, o.RunID = t.TempDir(), "bench-b1", "proxy-aa", "bench-b1/proxy-aa/rep3"
	res := run(t, o)
	if !strings.HasSuffix(res.RunDir, filepath.Join("bench-b1", "proxy-aa", "rep3")) {
		t.Fatalf("run dir %s", res.RunDir)
	}
	b, err := os.ReadFile(filepath.Join(res.RunDir, "run.csv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bench-b1", "proxy-aa", "bench-b1/proxy-aa/rep3"} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("run.csv lacks %q:\n%s", want, b)
		}
	}
	d := options(f, plan(1, 50, 300*time.Millisecond, 1, loadgen.ProfileSimple), 1, 8)
	d.CSVDir = t.TempDir()
	def := run(t, d)
	b, err = os.ReadFile(filepath.Join(def.RunDir, "run.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "load-simple") || !strings.Contains(string(b), "rate-50") {
		t.Fatalf("default names changed:\n%s", b)
	}
}

// TestCalibrationAgainstTheFakeStaysWithinItsCapacityAndWritesItsFile proves
// live Calibrate stays within a fake server's capacity and detects tampering on decode.
func TestCalibrationAgainstTheFakeStaysWithinItsCapacityAndWritesItsFile(t *testing.T) {
	if testing.Short() {
		t.Skip("calibration steps take seconds")
	}
	const conns, delay = 2, 10 * time.Millisecond
	capacity := int64(conns) * int64(time.Second/delay)
	f := loadgentest.Start(t, loadgentest.Options{Delay: delay})
	cfg := loadgen.CalibrationConfig{StartRate: 60, FactorPermille: 1400, MaxRate: 10_000, MaxSteps: 12, P99BoundNs: int64(60 * time.Millisecond)}
	o := live.CalibrateOptions{Run: options(f, plan(2, 1, time.Second, 1, loadgen.ProfileFanIn), conns, 256), Config: cfg,
		StepDuration: 1500 * time.Millisecond, Pause: 100 * time.Millisecond, Conditions: map[string]string{"server": "fake"}}
	o.Run.Drain = 500 * time.Millisecond
	cal, err := live.Calibrate(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if cal.Capacity > capacity || cal.Capacity < cfg.StartRate {
		t.Fatalf("fake capacity %d/s, calibration found %d/s, want %d to %d: %+v", capacity, cal.Capacity, cfg.StartRate, capacity, cal.Steps)
	}
	if cal.Steps[len(cal.Steps)-1].Valid || cal.StoppedBy == "" || cal.Conditions["extra.server"] != "fake" || cal.Conditions["cpus"] == "" {
		t.Fatalf("calibration %+v", cal)
	}
	b, err := cal.Encode()
	if err != nil {
		t.Fatal(err)
	}
	back, err := live.DecodeCalibration(b)
	if err != nil || back.Capacity != cal.Capacity || !strings.HasPrefix(back.CalibrationID, "sha256:") {
		t.Fatalf("round trip: %v %+v", err, back)
	}
	var tampered map[string]any
	if err := json.Unmarshal(b, &tampered); err != nil {
		t.Fatal(err)
	}
	tampered["capacity"] = cal.Capacity + 1
	tb, _ := json.Marshal(tampered)
	if _, err := live.DecodeCalibration(tb); !errors.Is(err, live.ErrCalibrationFile) {
		t.Fatalf("a changed capacity kept its id: %v", err)
	}
}

// TestZipfAndNoisyRunLiveWithPerTenantCounts proves Zipf and noisy profiles execute
// end-to-end against fakepg and conserve per-tenant counts.
func TestZipfAndNoisyRunLiveWithPerTenantCounts(t *testing.T) {
	f := loadgentest.Start(t, loadgentest.Options{})
	z, err := loadgen.NewZipfTable(1100, randdist.ZipfWeights(1100, 50))
	if err != nil {
		t.Fatal(err)
	}
	zp := loadgen.Plan{Seed: 8, Rate: 200, DurationNs: int64(time.Second), Tenants: 2, Keys: 50, Profile: loadgen.ProfileZipf, Zipf: z, ReadFrom: "bench_kv"}
	s := run(t, options(f, zp, 2, 64)).Snapshot
	if s.Completed[loadgen.OutcomeOK] != zp.Count() || len(s.Tenants) != 2 || s.Tenants[0].Sent+s.Tenants[1].Sent != s.Sent {
		t.Fatalf("zipf live: %+v", s)
	}
	n, err := loadgen.NewNoisySchedule([]loadgen.TenantLoad{{Rate: 180, SleepMicros: 1000}, {Rate: 20}}, "")
	if err != nil {
		t.Fatal(err)
	}
	np := loadgen.Plan{Seed: 8, Rate: 200, DurationNs: int64(time.Second), Tenants: 2, Keys: 50, Profile: loadgen.ProfileNoisy, Noisy: n}
	ns := run(t, options(f, np, 4, 64)).Snapshot
	if ns.Tenants[0].Intended != 180 || ns.Tenants[1].Intended != 20 || ns.Tenants[1].Completed[loadgen.OutcomeOK] != 20 {
		t.Fatalf("noisy live: %+v", ns.Tenants)
	}
}

// TestDialAtOnceStillOpensEveryConnection proves capping concurrent dials to 1
// still establishes all connections without login failures.
func TestDialAtOnceStillOpensEveryConnection(t *testing.T) {
	f := loadgentest.Start(t, loadgentest.Options{})
	o := options(f, plan(3, 40, 500*time.Millisecond, 2, loadgen.ProfileFanIn), 12, 8)
	o.DialAtOnce = 1
	s := run(t, o).Snapshot
	if s.ConnectFailures != 0 || s.Completed[loadgen.OutcomeOK] != 20 {
		t.Fatalf("dial one at a time: failures %d ok %d", s.ConnectFailures, s.Completed[loadgen.OutcomeOK])
	}
}

// TestTenantOffsetShiftsTheUserNamesAndTheLabels proves TenantOffset shifts both
// PostgreSQL login names and exported tenant labels, rejecting negative offsets.
func TestTenantOffsetShiftsTheUserNamesAndTheLabels(t *testing.T) {
	f := loadgentest.Start(t, loadgentest.Options{})
	o := options(f, plan(3, 40, 500*time.Millisecond, 2, loadgen.ProfileFanIn), 2, 8)
	o.Tracker.TenantOffset = 3
	s := run(t, o).Snapshot
	if len(f.Statements("t3")) == 0 || len(f.Statements("t4")) == 0 || len(f.Statements("t0")) != 0 {
		t.Fatalf("offset 3: t3 %d t4 %d t0 %d statements", len(f.Statements("t3")), len(f.Statements("t4")), len(f.Statements("t0")))
	}
	if s.Tenants[0].Name != "t3" || s.Tenants[1].Name != "t4" {
		t.Fatalf("labels %s %s", s.Tenants[0].Name, s.Tenants[1].Name)
	}
	if _, err := loadgen.NewTracker(o.Plan, loadgen.TrackerConfig{Conns: 2, TenantOffset: -1}); err == nil {
		t.Fatal("a negative offset was accepted")
	}
}

type halfRefusingProxy struct {
	ln       net.Listener
	upstream string
	wg       sync.WaitGroup
	mu       sync.Mutex
	accepted int
	refused  int
	sent     []*bytes.Buffer
}

func startHalfRefusingProxy(t *testing.T, upstream string) *halfRefusingProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &halfRefusingProxy{ln: ln, upstream: upstream}
	p.wg.Add(1)
	go p.accept()
	t.Cleanup(func() {
		_ = ln.Close()
		p.wg.Wait()
	})
	return p
}

func (p *halfRefusingProxy) accept() {
	defer p.wg.Done()
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		p.mu.Lock()
		p.accepted++
		refuse := p.accepted%2 == 0
		var sent *bytes.Buffer
		if refuse {
			p.refused++
		} else {
			sent = &bytes.Buffer{}
			p.sent = append(p.sent, sent)
		}
		p.mu.Unlock()
		if refuse {
			_ = c.Close()
			continue
		}
		p.wg.Add(1)
		go p.forward(c, sent)
	}
}

type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w lockedWriter) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(b)
}

func (p *halfRefusingProxy) forward(c net.Conn, sent *bytes.Buffer) {
	defer p.wg.Done()
	defer c.Close()
	up, err := net.Dial("tcp", p.upstream)
	if err != nil {
		return
	}
	defer up.Close()
	back := make(chan struct{})
	go func() {
		defer close(back)
		_, _ = io.Copy(c, up)
		_ = c.Close()
	}()
	_, _ = io.Copy(up, io.TeeReader(c, lockedWriter{mu: &p.mu, b: sent}))
	_ = up.Close()
	<-back
}

func queryMessages(t *testing.T, b []byte) int {
	t.Helper()
	const sslRequest = 80877103
	for {
		if len(b) < 8 {
			t.Fatalf("a connection ended inside its startup: % x", b)
		}
		n := int(binary.BigEndian.Uint32(b))
		code := binary.BigEndian.Uint32(b[4:])
		b = b[n:]
		if code != sslRequest {
			break
		}
	}
	queries := 0
	for len(b) >= 5 {
		if b[0] == 'Q' {
			queries++
		}
		b = b[1+int(binary.BigEndian.Uint32(b[1:])):]
	}
	return queries
}

// TestAStormWhoseDialsHalfFailNeverSharesAConnectionBetweenStatements proves that
// when half the storm dials fail, surviving connections each carry at most one statement per cycle.
func TestAStormWhoseDialsHalfFailNeverSharesAConnectionBetweenStatements(t *testing.T) {
	const conns, cycles, outstanding = 8, 3, 4
	f := loadgentest.Start(t, loadgentest.Options{Delay: 5 * time.Millisecond})
	px := startHalfRefusingProxy(t, f.Addr())
	storm := loadgen.StormShape{Conns: conns, Cycles: cycles, PeriodNs: int64(200 * time.Millisecond)}
	p := loadgen.Plan{Seed: 6, Rate: loadgen.StormRate(storm), DurationNs: storm.Cycles * storm.PeriodNs, Tenants: 2, Keys: 10,
		Profile: loadgen.ProfileStorm, Storm: storm}
	o := options(f, p, conns, outstanding)
	o.Addr = px.ln.Addr().String()
	s := run(t, o).Snapshot
	const refused = conns * cycles / 2
	if s.Cycles != cycles || s.Intended != conns*cycles || s.ConnectFailures != refused || s.CouldNotSend != refused ||
		s.Sent != conns*cycles-refused || s.Completed[loadgen.OutcomeOK] != s.Sent || s.ConnsOpen != 0 {
		t.Fatalf("storm through the proxy: cycles %d intended %d failures %d could not send %d sent %d ok %d open %d",
			s.Cycles, s.Intended, s.ConnectFailures, s.CouldNotSend, s.Sent, s.Completed[loadgen.OutcomeOK], s.ConnsOpen)
	}
	px.ln.Close()
	px.wg.Wait()
	if px.refused != refused || len(px.sent) != conns*cycles-refused {
		t.Fatalf("the proxy refused %d and forwarded %d connections", px.refused, len(px.sent))
	}
	total := 0
	for i, b := range px.sent {
		n := queryMessages(t, b.Bytes())
		if n > 1 {
			t.Errorf("forwarded connection %d carried %d statements in its one cycle", i, n)
		}
		total += n
	}
	if int64(total) != s.Sent {
		t.Fatalf("the proxy saw %d statements, the tracker sent %d", total, s.Sent)
	}
}
