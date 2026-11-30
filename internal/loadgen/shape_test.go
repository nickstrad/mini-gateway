package loadgen_test

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/loadgen"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/randdist"
)

const sec = int64(1_000_000_000)

func zipfTable(t *testing.T, milli int64, keys int) *loadgen.ZipfTable {
	t.Helper()
	z, err := loadgen.NewZipfTable(milli, randdist.ZipfWeights(milli, keys))
	if err != nil {
		t.Fatal(err)
	}
	return z
}

func noisySchedule(t *testing.T, loads []loadgen.TenantLoad) *loadgen.NoisySchedule {
	t.Helper()
	n, err := loadgen.NewNoisySchedule(loads, "")
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func profilePlans(t *testing.T) map[string]loadgen.Plan {
	t.Helper()
	noisy := noisySchedule(t, []loadgen.TenantLoad{{Rate: 90, SleepMicros: 5000}, {Rate: 10}})
	storm := loadgen.StormShape{Conns: 8, Cycles: 3, PeriodNs: sec}
	return map[string]loadgen.Plan{
		"fan-in": {Seed: 3, Rate: 100, DurationNs: 3 * sec, Tenants: 2, Keys: 50, Profile: loadgen.ProfileFanIn},
		"zipf":   {Seed: 3, Rate: 100, DurationNs: 3 * sec, Tenants: 2, Keys: 200, Profile: loadgen.ProfileZipf, Zipf: zipfTable(t, 1100, 200), ReadFrom: "bench_kv"},
		"noisy":  {Seed: 3, Rate: 100, DurationNs: 3 * sec, Tenants: 2, Keys: 50, Profile: loadgen.ProfileNoisy, Noisy: noisy},
		"storm":  {Seed: 3, Rate: loadgen.StormRate(storm), DurationNs: 3 * sec, Tenants: 2, Keys: 50, Profile: loadgen.ProfileStorm, Storm: storm},
	}
}

// TestSimpleAndErrorsDigestsAndFingerprintsAreUnchanged proves adding the new
// benchmark profiles did not alter simple or errors plan digests or fingerprints.
func TestSimpleAndErrorsDigestsAndFingerprintsAreUnchanged(t *testing.T) {
	cases := []struct {
		p           loadgen.Plan
		digest, fpr string
	}{
		{loadgen.Plan{Seed: 42, Rate: 200, DurationNs: 10 * sec, Tenants: 2, Keys: 1000, Profile: loadgen.ProfileSimple}, "983f5fa06b1260cb", "cdcf361fc4484d0e"},
		{loadgen.Plan{Seed: 7, Rate: 1000, DurationNs: 3 * sec, Tenants: 5, Keys: 100, Profile: loadgen.ProfileErrors}, "52760e515a369daa", "91994d2fd7cd226"},
	}
	for _, c := range cases {
		if got := hex16(c.p.Digest(c.p.Count())); got != c.digest {
			t.Errorf("%s digest %s, want %s", c.p.Profile, got, c.digest)
		}
		if got := c.p.Fingerprint(); got != c.fpr {
			t.Errorf("%s fingerprint %s, want %s", c.p.Profile, got, c.fpr)
		}
	}
}

func hex16(v uint64) string {
	const digits = "0123456789abcdef"
	b := make([]byte, 16)
	for i := 15; i >= 0; i-- {
		b[i] = digits[v&15]
		v >>= 4
	}
	return string(b)
}

// TestEveryNewProfileIsValidPureAndStable proves every benchmark profile
// round-trips its name, produces order-independent operations, and varies its fingerprint with seed.
func TestEveryNewProfileIsValidPureAndStable(t *testing.T) {
	for name, p := range profilePlans(t) {
		if err := p.Validate(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p.Profile.String() != name {
			t.Fatalf("profile %d prints %q, want %q", p.Profile, p.Profile, name)
		}
		parsed, err := loadgen.ParseProfile(name)
		if err != nil || parsed != p.Profile {
			t.Fatalf("parse %q: %v %v", name, parsed, err)
		}
		n := p.Count()
		forward := make([]loadgen.Op, n)
		for i := int64(0); i < n; i++ {
			forward[i] = p.Op(i)
		}
		for i := n - 1; i >= 0; i-- {
			if got := p.Op(i); got != forward[i] {
				t.Fatalf("%s: Op(%d) differs when drawn in reverse order", name, i)
			}
		}
		if p.Digest(n) != p.Digest(n) {
			t.Fatalf("%s: digest is not stable", name)
		}
		q := p
		q.Seed++
		if q.Digest(n) == p.Digest(n) && p.Profile != loadgen.ProfileStorm {
			t.Fatalf("%s: a different seed gives the same digest", name)
		}
		if p.Fingerprint() == q.Fingerprint() {
			t.Fatalf("%s: the fingerprint does not cover the seed", name)
		}
		if strings.Contains(p.Fingerprint(), " ") {
			t.Fatalf("%s: fingerprint %q", name, p.Fingerprint())
		}
	}
}

// TestShapeParametersChangeTheFingerprint proves changing any profile-specific
// shape parameter alters both the plan fingerprint and operation digest.
func TestShapeParametersChangeTheFingerprint(t *testing.T) {
	plans := profilePlans(t)
	z := plans["zipf"]
	z2 := z
	z2.Zipf = zipfTable(t, 900, 200)
	n := plans["noisy"]
	n2 := n
	n2.Noisy = noisySchedule(t, []loadgen.TenantLoad{{Rate: 90, SleepMicros: 4000}, {Rate: 10}})
	s := plans["storm"]
	s2 := s
	s2.Storm.Conns, s2.Rate = 9, loadgen.StormRate(loadgen.StormShape{Conns: 9, Cycles: 3, PeriodNs: sec})
	r := plans["fan-in"]
	r2 := r
	r2.ReadFrom = "bench_kv"
	for _, pair := range [][2]loadgen.Plan{{z, z2}, {n, n2}, {s, s2}, {r, r2}} {
		if pair[0].Fingerprint() == pair[1].Fingerprint() {
			t.Fatalf("%s: shape change left the fingerprint %s", pair[0].Profile, pair[0].Fingerprint())
		}
		if pair[0].Digest(pair[0].Count()) == pair[1].Digest(pair[1].Count()) {
			t.Fatalf("%s: shape change left the digest", pair[0].Profile)
		}
	}
}

// TestFanInAndZipfAreReadsOnlyFromTheDeclaredRelation proves fan-in and zipf
// emit only SELECT statements targeting the configured relation.
func TestFanInAndZipfAreReadsOnlyFromTheDeclaredRelation(t *testing.T) {
	plans := profilePlans(t)
	for _, name := range []string{"fan-in", "zipf"} {
		p := plans[name]
		for i := int64(0); i < p.Count(); i++ {
			op := p.Op(i)
			want := "SELECT v FROM kv WHERE k = '" + loadgen.KeyName(op.Key) + "'"
			if p.ReadFrom != "" {
				want = "SELECT v FROM " + p.ReadFrom + " WHERE k = '" + loadgen.KeyName(op.Key) + "'"
			}
			if op.Kind != loadgen.KindRead || op.SQL != want {
				t.Fatalf("%s op %d: %v %q", name, i, op.Kind, op.SQL)
			}
		}
	}
}

// TestNoisyTenantRatesAreExactOverThePlan proves ProfileNoisy delivers each
// tenant's exact per-second rate evenly spaced with the expected sleep SQL.
func TestNoisyTenantRatesAreExactOverThePlan(t *testing.T) {
	loads := []loadgen.TenantLoad{{Rate: 700, SleepMicros: 5000}, {Rate: 250, SleepMicros: 0}, {Rate: 50, SleepMicros: 10000}}
	noisy := noisySchedule(t, loads)
	p := loadgen.Plan{Seed: 9, Rate: noisy.Total(), DurationNs: 4 * sec, Tenants: 3, Keys: 10, Profile: loadgen.ProfileNoisy, Noisy: noisy}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	counts := make([]int64, 3)
	perSecond := make([][]int64, 4)
	for i := range perSecond {
		perSecond[i] = make([]int64, 3)
	}
	gap := make([]int64, 3)
	last := []int64{-1, -1, -1}
	for i := int64(0); i < p.Count(); i++ {
		op := p.Op(i)
		counts[op.Tenant]++
		perSecond[op.At/sec][op.Tenant]++
		if last[op.Tenant] >= 0 {
			gap[op.Tenant] = max(gap[op.Tenant], i-last[op.Tenant])
		}
		last[op.Tenant] = i
		wantKind := loadgen.KindRead
		if loads[op.Tenant].SleepMicros > 0 {
			wantKind = loadgen.KindSleep
		}
		if op.Kind != wantKind {
			t.Fatalf("op %d of tenant %d is %v", i, op.Tenant, op.Kind)
		}
	}
	for j, l := range loads {
		if counts[j] != 4*l.Rate {
			t.Fatalf("tenant %d: %d ops over 4 s, want %d", j, counts[j], 4*l.Rate)
		}
		for s := range perSecond {
			if perSecond[s][j] != l.Rate {
				t.Fatalf("tenant %d second %d: %d ops, want %d", j, s, perSecond[s][j], l.Rate)
			}
		}
		if limit := p.Rate/l.Rate + 1; gap[j] > limit {
			t.Fatalf("tenant %d: largest gap %d slots, want at most %d (evenly spread)", j, gap[j], limit)
		}
	}
	if got := p.Op(0).SQL; got != "SELECT pg_sleep(0.005000)" {
		t.Fatalf("flooder statement %q", got)
	}
	withFrom, err := loadgen.NewNoisySchedule(loads, "bench_one")
	if err != nil {
		t.Fatal(err)
	}
	p.Noisy = withFrom
	if got := p.Op(0).SQL; got != "SELECT pg_sleep(0.005000) FROM bench_one" {
		t.Fatalf("flooder statement with -sleep-from %q", got)
	}
}

func zipfShareErrors(z *loadgen.ZipfTable, declared int64) []string {
	var bad []string
	s := float64(declared) / 1000
	var norm float64
	for k := int64(1); k <= z.Keys(); k++ {
		norm += math.Pow(float64(k), -s)
	}
	total := float64(z.Total())
	for k := int64(1); k <= z.Keys(); k++ {
		want := math.Pow(float64(k), -s) / norm
		got := float64(z.Weight(k)) / total
		if math.Abs(got-want) > 1e-9+want*1e-6 {
			bad = append(bad, "key "+loadgen.KeyName(k))
		}
	}
	return bad
}

// TestTheZipfTableSharesAreExactAgainstTheDeclaredExponent proves integer
// Zipf weights match k^-s / sum within 1e-9 and that a mismatched exponent fails the check.
func TestTheZipfTableSharesAreExactAgainstTheDeclaredExponent(t *testing.T) {
	for _, milli := range []int64{500, 1000, 1100, 2000} {
		z := zipfTable(t, milli, 200)
		if bad := zipfShareErrors(z, milli); len(bad) > 0 {
			t.Fatalf("exponent %d: %d keys off their share, first %s", milli, len(bad), bad[0])
		}
	}
	planted, err := loadgen.NewZipfTable(1100, randdist.ZipfWeights(1000, 200))
	if err != nil {
		t.Fatal(err)
	}
	if bad := zipfShareErrors(planted, planted.Exponent()); len(bad) == 0 {
		t.Fatal("a table built with exponent 1.000 and declared 1.100 passed the share check")
	}
}

// TestTheZipfPlanReportsItsShape proves KeyShape matches the Zipf table's
// hottest-key share and distinguishes skewed plans from uniform reads.
func TestTheZipfPlanReportsItsShape(t *testing.T) {
	z := zipfTable(t, 1100, 200)
	p := loadgen.Plan{Seed: 11, Rate: 1000, DurationNs: 3 * sec, Tenants: 4, Keys: 200, Profile: loadgen.ProfileZipf, Zipf: z}
	shape := p.KeyShape()
	if shape.Ops != 3000 || shape.HottestKey != 1 || shape.KeysUsed < 100 || shape.KeysUsed > 200 {
		t.Fatalf("shape %+v", shape)
	}
	want := 1e6 * float64(z.Weight(1)) / float64(z.Total())
	if got := float64(shape.HottestPPM()); math.Abs(got-want) > 0.1*want {
		t.Fatalf("hottest share %v ppm, the table gives %v ppm", got, want)
	}
	if shape.Top10PPM() <= shape.HottestPPM() || shape.Top10PPM() > 1_000_000 {
		t.Fatalf("top 10 share %d ppm", shape.Top10PPM())
	}
	u := loadgen.Plan{Seed: 11, Rate: 1000, DurationNs: 3 * sec, Tenants: 4, Keys: 200, Profile: loadgen.ProfileFanIn}
	if us := u.KeyShape(); us.HottestPPM() >= shape.HottestPPM()/4 {
		t.Fatalf("uniform keys %+v look as skewed as zipf %+v", us, shape)
	}
}

// TestShapeValidationNamesItsFlag proves invalid profile parameters wrap
// ErrPlan and identify the offending CLI flag.
func TestShapeValidationNamesItsFlag(t *testing.T) {
	plans := profilePlans(t)
	bad := func(name string, edit func(*loadgen.Plan), flag string) {
		t.Helper()
		p := plans[name]
		edit(&p)
		err := p.Validate()
		if !errors.Is(err, loadgen.ErrPlan) || !strings.Contains(err.Error(), flag) {
			t.Errorf("%s: %v (want an error naming %s)", name, err, flag)
		}
	}
	bad("zipf", func(p *loadgen.Plan) { p.Zipf = nil }, "-zipf-exponent")
	bad("zipf", func(p *loadgen.Plan) { p.Keys = 100 }, "-keys")
	bad("fan-in", func(p *loadgen.Plan) { p.Zipf = zipfTable(t, 1100, 50) }, "-profile zipf")
	bad("fan-in", func(p *loadgen.Plan) { p.ReadFrom = "Bad-Name" }, "-read-from")
	bad("noisy", func(p *loadgen.Plan) { p.Noisy = nil }, "-noisy")
	bad("noisy", func(p *loadgen.Plan) { p.Rate = 99 }, "-rate")
	bad("noisy", func(p *loadgen.Plan) { p.Tenants = 3 }, "-tenants")
	bad("simple-noisy", func(p *loadgen.Plan) {
		*p = plans["fan-in"]
		p.Noisy = plans["noisy"].Noisy
	}, "-profile noisy")
	bad("storm", func(p *loadgen.Plan) { p.Storm.Cycles = 0 }, "-storm-cycles")
	bad("storm", func(p *loadgen.Plan) { p.Storm.PeriodNs = 1000 }, "-storm-period")
	bad("storm", func(p *loadgen.Plan) { p.Storm.Conns = 0 }, "-conns")
	bad("storm", func(p *loadgen.Plan) { p.DurationNs = 2 * sec }, "-storm-cycles")
	for _, c := range []struct {
		loads []loadgen.TenantLoad
		from  string
	}{{nil, ""}, {[]loadgen.TenantLoad{{Rate: 0}}, ""}, {[]loadgen.TenantLoad{{Rate: 1, SleepMicros: -1}}, ""},
		{[]loadgen.TenantLoad{{Rate: 1, SleepMicros: loadgen.MaxSleepMicros + 1}}, ""}, {[]loadgen.TenantLoad{{Rate: loadgen.MaxNoisyRate + 1}}, ""},
		{[]loadgen.TenantLoad{{Rate: 1}}, "1bad"}} {
		if _, err := loadgen.NewNoisySchedule(c.loads, c.from); !errors.Is(err, loadgen.ErrPlan) {
			t.Errorf("noisy %+v from %q: %v", c.loads, c.from, err)
		}
	}
	for _, spec := range []string{"", "1", "1:2:3", "a:1", "1:b"} {
		if _, err := loadgen.ParseNoisy(spec); !errors.Is(err, loadgen.ErrPlan) || !strings.Contains(err.Error(), "-noisy") {
			t.Errorf("parse %q: %v", spec, err)
		}
	}
	if got, err := loadgen.ParseNoisy("400:5000,20:0"); err != nil || len(got) != 2 || got[0] != (loadgen.TenantLoad{Rate: 400, SleepMicros: 5000}) {
		t.Fatalf("parse: %v %v", got, err)
	}
	for _, c := range []struct {
		milli int64
		w     []uint64
	}{{0, []uint64{1}}, {loadgen.MaxZipfMilli + 1, []uint64{1}}, {1000, nil}, {1000, []uint64{2, 3}}, {1000, []uint64{2, 0}}} {
		if _, err := loadgen.NewZipfTable(c.milli, c.w); !errors.Is(err, loadgen.ErrPlan) {
			t.Errorf("zipf %d %v: %v", c.milli, c.w, err)
		}
	}
}

func sendBlockedServer(t *testing.T, tr *loadgen.Tracker, end int64, blockFrom, blockTo int64) loadgen.Snapshot {
	t.Helper()
	type queued struct {
		conn int
	}
	var held []queued
	var pending []served
	var out []loadgen.Dispatch
	for now := int64(0); now <= end; now += ms {
		keep := pending[:0]
		for _, s := range pending {
			if s.at <= now {
				tr.Completed(s.conn, now, loadgen.Result{Outcome: loadgen.OutcomeOK})
				continue
			}
			keep = append(keep, s)
		}
		pending = keep
		out = tr.Tick(now, out[:0])
		for _, d := range out {
			held = append(held, queued{conn: d.Conn})
		}
		if now >= blockFrom && now < blockTo {
			continue
		}
		for _, h := range held {
			tr.Sent(h.conn, now)
			pending = append(pending, served{conn: h.conn, at: now + ms})
		}
		held = held[:0]
		if err := tr.Snapshot().Check(); err != nil {
			t.Fatalf("at %d: %v", now, err)
		}
	}
	tr.Finish()
	return tr.Snapshot()
}

// TestEveryOpenLoopProfileShowsABlockedSendInLatencyAndNotInLatencyFromSend
// proves a 1 s send stall appears in intended-time latency (not send-time
// latency) across all open-loop profiles and that the canary plant catches omission.
func TestEveryOpenLoopProfileShowsABlockedSendInLatencyAndNotInLatencyFromSend(t *testing.T) {
	for name, p := range profilePlans(t) {
		if p.Profile.ClosedLoop() {
			continue
		}
		var got [2]loadgen.Snapshot
		for i, plant := range []loadgen.Plant{loadgen.PlantNone, loadgen.PlantLatencyFromSend} {
			tr := tracker(t, p, loadgen.TrackerConfig{Conns: 4, MaxOutstanding: 128, Plant: plant})
			got[i] = sendBlockedServer(t, tr, p.DurationNs+sec, 500*ms, 1500*ms)
		}
		s := got[0]
		if s.Intended != p.Count() || s.Sent != p.Count() || s.CouldNotSend != 0 {
			t.Fatalf("%s: the schedule slowed: intended %d sent %d could not send %d of %d", name, s.Intended, s.Sent, s.CouldNotSend, p.Count())
		}
		l, fs := loadgen.SnapshotLatencies(s.Latency), loadgen.SnapshotLatencies(s.LatencyFromSend)
		if l.Max < 990*ms || l.P99 < 500*ms {
			t.Fatalf("%s: a one-second send block does not show in latency from intended send: %+v", name, l)
		}
		if fs.Max > 2*ms {
			t.Fatalf("%s: latency from send shows the block: %+v", name, fs)
		}
		for _, ts := range s.Tenants {
			if ts.Latency.Count > 0 && ts.Latency.Max < 900*ms {
				t.Fatalf("%s: tenant %s does not show the block: max %d", name, ts.Name, ts.Latency.Max)
			}
		}
		if planted := loadgen.SnapshotLatencies(got[1].Latency); planted.Max > 2*ms {
			t.Fatalf("%s: the latency-from-send plant still shows the block (%+v): the check cannot fail", name, planted)
		}
	}
}

// TestPerTenantCountsConserveAgainstTheTotalsInEveryProfile proves per-tenant
// counters sum to global totals and that a dropped tenant send trips ErrConservation.
func TestPerTenantCountsConserveAgainstTheTotalsInEveryProfile(t *testing.T) {
	for name, p := range profilePlans(t) {
		if p.Profile.ClosedLoop() {
			continue
		}
		tr := tracker(t, p, loadgen.TrackerConfig{Conns: 4, MaxOutstanding: 2})
		s := runServer(t, tr, ms, p.DurationNs+sec, func(at int64) int64 { return at + 100*ms })
		if err := s.Check(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(s.Tenants) != p.Tenants || s.CouldNotSend == 0 {
			t.Fatalf("%s: %d tenants, could not send %d (the test needs some of each outcome)", name, len(s.Tenants), s.CouldNotSend)
		}
		var cns int64
		for _, ts := range s.Tenants {
			cns += ts.CouldNotSend
			if ts.Intended != ts.Sent+ts.CouldNotSend || ts.Sent != ts.CompletedTotal() || ts.Latency.Count != ts.Completed[loadgen.OutcomeOK] {
				t.Fatalf("%s tenant %s: %+v", name, ts.Name, ts)
			}
		}
		if cns != s.CouldNotSend {
			t.Fatalf("%s: tenant could-not-send %d, total %d", name, cns, s.CouldNotSend)
		}
		pl := tracker(t, p, loadgen.TrackerConfig{Conns: 4, MaxOutstanding: 2, Plant: loadgen.PlantTenantSentDropped})
		out := pl.Tick(0, nil)
		pl.Sent(out[0].Conn, 0)
		if err := pl.Snapshot().Check(); !errors.Is(err, loadgen.ErrConservation) {
			t.Fatalf("%s: a dropped tenant send passed the per-tenant check: %v", name, err)
		}
	}
}

// TestNoisyTenantsGetTheirOwnLabelledRows proves obs publishing exports
// separate tenant-labelled counters and histograms that sum to the totals.
func TestNoisyTenantsGetTheirOwnLabelledRows(t *testing.T) {
	p := profilePlans(t)["noisy"]
	tr := tracker(t, p, loadgen.TrackerConfig{Conns: 4, MaxOutstanding: 64, UserPrefix: "tenant"})
	s := runServer(t, tr, ms, p.DurationNs+sec, func(at int64) int64 { return at + ms })
	c := obs.NewCollector(obs.Config{Instance: "loadgen", Detail: true})
	if err := c.Register(loadgen.Source(func() loadgen.Snapshot { return s })); err != nil {
		t.Fatal(err)
	}
	snap, err := c.Publish()
	if err != nil {
		t.Fatal(err)
	}
	for j, want := range []int64{270, 30} {
		name := loadgen.TenantUser("tenant", j)
		if got := snap.Value(obs.ComponentLoadgen, "tenant_intended", obs.Labels{Tenant: name}); got != want {
			t.Fatalf("tenant %s intended %d, want %d", name, got, want)
		}
		if got := snap.Value(obs.ComponentLoadgen, "tenant_completed", obs.Labels{Tenant: name, Outcome: "ok"}); got != want {
			t.Fatalf("tenant %s completed %d, want %d", name, got, want)
		}
		if h, ok := snap.Hist(obs.ComponentLoadgen, "tenant_latency", obs.Labels{Tenant: name}); !ok || h.Count() != want {
			t.Fatalf("tenant %s latency histogram %v %v", name, ok, h)
		}
	}
	if snap.Sum(obs.ComponentLoadgen, "tenant_sent") != snap.Value(obs.ComponentLoadgen, "sent", obs.Labels{}) {
		t.Fatal("tenant sends do not sum to the total")
	}
}

// TestTheStormIsClosedLoopAndMeasuresFromTheCycleStart proves ProfileStorm
// ignores Tick, advances only via StartCycle/DispatchCycle, and measures latency
// from cycle start while latency_from_send measures only the statement.
func TestTheStormIsClosedLoopAndMeasuresFromTheCycleStart(t *testing.T) {
	p := profilePlans(t)["storm"]
	if !p.Profile.ClosedLoop() || loadgen.ProfileFanIn.ClosedLoop() || loadgen.ProfileSimple.ClosedLoop() {
		t.Fatal("only the storm is closed loop")
	}
	if p.Count() != 24 || p.At(7) != 0 || p.At(8) != sec || p.At(23) != 2*sec || p.Due(0) != 8 || p.Due(sec) != 16 || p.Due(10*sec) != 24 {
		t.Fatalf("storm schedule: count %d at %d %d %d due %d %d", p.Count(), p.At(7), p.At(8), p.At(23), p.Due(0), p.Due(sec))
	}
	if _, err := loadgen.NewTracker(p, loadgen.TrackerConfig{Conns: 7}); !errors.Is(err, loadgen.ErrTracker) {
		t.Fatalf("a storm with a different connection count: %v", err)
	}
	tr := tracker(t, p, loadgen.TrackerConfig{Conns: 8, MaxOutstanding: 1})
	if out := tr.Tick(10*sec, nil); len(out) != 0 {
		t.Fatalf("Tick dispatched %d storm ops", len(out))
	}
	for cycle := int64(0); cycle < 3; cycle++ {
		start := cycle*sec + 100*ms
		if !tr.StartCycle(start) {
			t.Fatalf("cycle %d did not start", cycle)
		}
		for c := 0; c < 8; c++ {
			tr.ConnDown(c)
		}
		for c := 0; c < 8; c++ {
			if c == 3 && cycle == 1 {
				tr.ConnectFailed(c)
				continue
			}
			tr.ConnUp(c)
		}
		out := tr.DispatchCycle(nil)
		seen := map[int]bool{}
		for _, d := range out {
			if seen[d.Conn] {
				t.Fatalf("cycle %d: two ops on connection %d", cycle, d.Conn)
			}
			seen[d.Conn] = true
			reconnected := start + 40*ms
			tr.Sent(d.Conn, reconnected)
			tr.Completed(d.Conn, reconnected+2*ms, loadgen.Result{Outcome: loadgen.OutcomeOK})
		}
		if err := tr.Snapshot().Check(); err != nil {
			t.Fatal(err)
		}
	}
	if tr.StartCycle(5*sec) || !tr.Done() {
		t.Fatal("a fourth cycle started")
	}
	s := tr.Snapshot()
	if s.Cycles != 3 || s.Intended != 24 || s.Completed[loadgen.OutcomeOK]+s.CouldNotSend != 24 {
		t.Fatalf("storm snapshot: cycles %d intended %d ok %d could not send %d", s.Cycles, s.Intended, s.Completed[loadgen.OutcomeOK], s.CouldNotSend)
	}
	l, fs := loadgen.SnapshotLatencies(s.Latency), loadgen.SnapshotLatencies(s.LatencyFromSend)
	if l.Max < 42*ms || l.Max > 43*ms || fs.Max < 2*ms || fs.Max > 3*ms {
		t.Fatalf("latency from cycle start %+v, from send %+v (want about 42 ms and 2 ms)", l, fs)
	}
}

// TestZipfTableRefusesWeightsWhoseSumOverflows proves NewZipfTable rejects
// weight slices whose cumulative sum overflows uint64 while accepting MaxUint64.
func TestZipfTableRefusesWeightsWhoseSumOverflows(t *testing.T) {
	for _, w := range [][]uint64{{1 << 63, 1 << 63}, {math.MaxUint64, 1}, {math.MaxUint64, math.MaxUint64, 2}} {
		z, err := loadgen.NewZipfTable(1100, w)
		if !errors.Is(err, loadgen.ErrPlan) || !strings.Contains(err.Error(), "overflow") {
			t.Fatalf("weights %v: table %v error %v, want an ErrPlan naming the overflow", w, z, err)
		}
	}
	for _, w := range [][]uint64{{math.MaxUint64}, {1 << 63, 1<<63 - 1}} {
		z, err := loadgen.NewZipfTable(1100, w)
		if err != nil || z.Total() != math.MaxUint64 {
			t.Fatalf("weights %v summing to exactly the largest uint64: %v %v", w, z, err)
		}
	}
}

// TestZipfFingerprintCoversTheTableWeights proves two Zipf tables with the
// same exponent but different weights produce distinct plan fingerprints.
func TestZipfFingerprintCoversTheTableWeights(t *testing.T) {
	table := func(w ...uint64) *loadgen.ZipfTable {
		z, err := loadgen.NewZipfTable(1100, w)
		if err != nil {
			t.Fatal(err)
		}
		return z
	}
	a := loadgen.Plan{Seed: 5, Rate: 37, DurationNs: sec, Tenants: 1, Keys: 2, Profile: loadgen.ProfileZipf, Zipf: table(100, 1)}
	b, same := a, a
	b.Zipf, same.Zipf = table(100, 99), table(100, 1)
	if a.Fingerprint() == b.Fingerprint() {
		t.Fatalf("tables [100 1] and [100 99] share the fingerprint %s", a.Fingerprint())
	}
	if a.Fingerprint() != same.Fingerprint() {
		t.Fatalf("two builds of one table fingerprint %s and %s", a.Fingerprint(), same.Fingerprint())
	}
	if strings.Contains(a.Fingerprint(), " ") {
		t.Fatalf("fingerprint %q", a.Fingerprint())
	}
}

// TestTheStormNeverGivesOneConnectionTwoStatementsInACycle proves failed storm
// connections count as CouldNotSend instead of redirecting work onto other connections.
func TestTheStormNeverGivesOneConnectionTwoStatementsInACycle(t *testing.T) {
	p := profilePlans(t)["storm"]
	failed := [][]int{{}, {1, 3, 4}, {0, 2, 4, 6}}
	for _, outstanding := range []int{4, loadgen.DefaultMaxOutstanding} {
		tr := tracker(t, p, loadgen.TrackerConfig{Conns: 8, MaxOutstanding: outstanding})
		for cycle, down := range failed {
			start := int64(cycle)*sec + 100*ms
			if !tr.StartCycle(start) {
				t.Fatalf("cycle %d did not start", cycle)
			}
			for c := 0; c < 8; c++ {
				tr.ConnDown(c)
				if slices.Contains(down, c) {
					tr.ConnectFailed(c)
					continue
				}
				tr.ConnUp(c)
			}
			out := tr.DispatchCycle(nil)
			if len(out) != 8-len(down) {
				t.Fatalf("outstanding %d cycle %d: %d dispatches with %d of 8 connections up", outstanding, cycle, len(out), 8-len(down))
			}
			seen := map[int]bool{}
			for _, d := range out {
				if seen[d.Conn] || slices.Contains(down, d.Conn) || d.Conn != int(d.Op.Index%8) || tr.ConnTenant(d.Conn) != d.Op.Tenant {
					t.Fatalf("outstanding %d cycle %d: op %d of tenant %d went to connection %d (seen %v, failed %v)",
						outstanding, cycle, d.Op.Index, d.Op.Tenant, d.Conn, seen, down)
				}
				seen[d.Conn] = true
				tr.Sent(d.Conn, start+ms)
				tr.Completed(d.Conn, start+2*ms, loadgen.Result{Outcome: loadgen.OutcomeOK})
			}
			if err := tr.Snapshot().Check(); err != nil {
				t.Fatal(err)
			}
		}
		s := tr.Snapshot()
		if s.Intended != 24 || s.Sent != 17 || s.CouldNotSend != 7 || s.Completed[loadgen.OutcomeOK] != 17 {
			t.Fatalf("outstanding %d: intended %d sent %d could not send %d ok %d, want 24 17 7 17",
				outstanding, s.Intended, s.Sent, s.CouldNotSend, s.Completed[loadgen.OutcomeOK])
		}
		if s.Tenants[0].CouldNotSend != 5 || s.Tenants[1].CouldNotSend != 2 || s.Tenants[0].Sent != 7 || s.Tenants[1].Sent != 10 {
			t.Fatalf("outstanding %d: tenants %+v", outstanding, s.Tenants)
		}
	}
}
