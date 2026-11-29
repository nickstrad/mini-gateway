package e2e

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/sim/workload"
)

const (
	limitSweepSeeds   = 10
	limitHeavySeeds   = 3
	limitP50Factor    = 4
	limitP99Slack     = 15 * time.Millisecond
	limitRecoverMax   = 200
	limitGoodputPct   = 80
	limitShedSharePct = 95
)

func limitReplay(name, arm string, seed int64) string {
	return fmt.Sprintf("REPLAY: go test ./test/e2e -run '^TestScenarioLimit' -seed=%d -count=1 (scenario %s, arm %s)", seed, name, arm)
}

func limitSeeds(t *testing.T) []int64 { return limitSeedsUpTo(t, limitSweepSeeds) }

func limitHeavySeedList(t *testing.T) []int64 { return limitSeedsUpTo(t, limitHeavySeeds) }

func limitSeedsUpTo(t *testing.T, n int) []int64 {
	s := fairSeeds(t)
	if len(s) > n {
		s = s[:n]
	}
	return s
}

func runLimit(t *testing.T, spec LimitSpec, seed int64) *LimitRun {
	t.Helper()
	replay := limitReplay(spec.Scenario, spec.Arm.Name, seed)
	a, err := RunLimit(spec, seed, runDir(t), replay)
	if err != nil {
		t.Fatalf("%v\n%s", err, replay)
	}
	if err := a.Flush.Check(); err != nil {
		t.Fatalf("%v\n%s", err, replay)
	}
	b, err := RunLimit(spec, seed, t.TempDir(), replay)
	if err != nil {
		t.Fatalf("second run: %v\n%s", err, replay)
	}
	if a.World.S.Digests() != b.World.S.Digests() {
		t.Fatalf("replay law: digests differ %s / %s\n%s", a.World.S.Digests(), b.World.S.Digests(), replay)
	}
	if !bytes.Equal(flushedFiles(t, a.Flush.RunDir), flushedFiles(t, b.Flush.RunDir)) {
		t.Fatalf("flushed files differ between two runs of one seed\n%s", replay)
	}
	if err := a.World.Proxy.Engine.Quiesce(); err != nil {
		t.Fatalf("steady state: %v\n%s", err, replay)
	}
	if l := a.Adm.Limit; l.On && (l.Outstanding != 0 || l.Limit < l.Floor || l.Limit > l.Ceiling) {
		t.Fatalf("steady state: limit %+v\n%s", l, replay)
	}
	if g := a.Adm.Gate; g.On && g.States.Value != 0 {
		t.Fatalf("steady state: %d gate states after shutdown\n%s", g.States.Value, replay)
	}
	a.World, a.Flush = nil, nil
	return a
}

func codeCount(t workload.TenantSnapshot, code string) int64 {
	for _, c := range t.ErrorsByCode {
		if c.Code == code {
			return c.Count
		}
	}
	return 0
}

func checkQuietUnderStall(got, alone workload.TenantSnapshot) error {
	if alone.OK == 0 || alone.OK != alone.Intended || alone.Errors+alone.Lost+alone.TimedOut+alone.Dropped != 0 {
		return failf("B alone: %d ok of %d intended, %d errors: the control must succeed in full", alone.OK, alone.Intended, alone.Errors)
	}
	if got.OK != alone.OK || got.Intended != alone.Intended || got.Errors+got.Lost+got.TimedOut+got.Dropped != 0 {
		return failf("B: %d ok of %d (errors %v) against %d ok alone", got.OK, got.Intended, got.ErrorsByCode, alone.OK)
	}
	p50, a50 := waitQuantile(got.Latency, 50), waitQuantile(alone.Latency, 50)
	if p50 > limitP50Factor*a50 {
		return failf("B: median latency %v, alone %v: above %d times", time.Duration(p50), time.Duration(a50), limitP50Factor)
	}
	p99, a99 := waitQuantile(got.Latency, 99), waitQuantile(alone.Latency, 99)
	if time.Duration(p99) > time.Duration(a99)+limitP99Slack {
		return failf("B: p99 latency %v, alone %v under the same stall: more than %v above", time.Duration(p99), time.Duration(a99), limitP99Slack)
	}
	return nil
}

func checkLimitBehaviour(r *LimitRun) error {
	tr, l := r.Trace, r.Adm.Limit
	if !l.On || l.Decreases[admission.CauseLatency] == 0 || l.Increases == 0 || l.Lowest >= l.Ceiling {
		return failf("the adaptive limit was not exercised: %+v", l)
	}
	if tr.RoseInStall {
		return failf("the limit rose during the stall: %+v", tr)
	}
	if most := int64(LimitDuration/LimitMinInterval) + 1; l.DecreasesTotal() > most {
		return failf("%d decreases in %v: at most one per %v allows %d", l.DecreasesTotal(), LimitDuration, LimitMinInterval, most)
	}
	if bound := 2*(int64(LimitDuration/LimitMinInterval)+1) + 1; l.Reversals > bound || l.Reversals > 2*l.DecreasesTotal()+1 {
		return failf("direction changes %d above the bound %d (decreases %d)", l.Reversals, bound, l.DecreasesTotal())
	}
	return nil
}

func checkFallAndRecovery(r *LimitRun) error {
	tr, l := r.Trace, r.Adm.Limit
	if !l.On || tr.PreOver != 0 || tr.PreDecreases != 0 || tr.PreMin != l.Ceiling {
		return failf("before the stall: %d samples over the threshold, %d decreases, lowest %d of %d: the limit did not rest at its ceiling: %+v",
			tr.PreOver, tr.PreDecreases, tr.PreMin, l.Ceiling, tr)
	}
	if tr.RoseInStall {
		return failf("the limit rose during the stall: %+v", tr)
	}
	if tr.FellAt < LimitStallFrom+LimitStall || 4*tr.FallMin > 3*tr.PreMin || l.Decreases[admission.CauseLatency] == 0 {
		return failf("the stall did not lower the limit to three quarters of its pre-stall minimum %d or below: %+v", tr.PreMin, tr)
	}
	if tr.RecoveredAt <= tr.MinAt || tr.RecoverAfter == 0 || tr.RecoverAfter > limitRecoverMax {
		return failf("the limit did not return to its pre-stall minimum %d within %d completions after its minimum: %+v", tr.PreMin, limitRecoverMax, tr)
	}
	return checkGoodput(r)
}

func checkGoodput(r *LimitRun) error {
	warm, pre, late := TenantStats(r.Warm, FloodTenant()), TenantStats(r.Pre, FloodTenant()), TenantStats(r.Late, FloodTenant())
	post := TenantStats(r.Post, FloodTenant())
	before, after := pre.OK-warm.OK, late.OK-post.OK
	if before == 0 || 100*after < limitGoodputPct*before {
		return failf("goodput after the stall: %d ok in %v against %d before it", after, LimitWindow, before)
	}
	return nil
}

func checkFloodShed(r *LimitRun) error {
	var flood, all int64
	for _, t := range r.Final.Tenants {
		n := codeCount(t, "53M01")
		all += n
		if t.Name == FloodTenant() {
			flood += n
		}
	}
	if all == 0 || 100*flood <= limitShedSharePct*all {
		return failf("the flooder took %d of %d sheds", flood, all)
	}
	return nil
}

func checkStall(r, alone *LimitRun) error {
	if err := checkQuietUnderStall(TenantStats(r.Final, QuietTenant(0)), TenantStats(alone.Final, QuietTenant(0))); err != nil {
		return err
	}
	if err := checkFloodShed(r); err != nil {
		return err
	}
	if err := checkGoodput(r); err != nil {
		return err
	}
	return checkLimitBehaviour(r)
}

func logStall(t *testing.T, seed int64, r, alone *LimitRun) {
	if !testing.Verbose() {
		return
	}
	b, ba := TenantStats(r.Final, QuietTenant(0)), TenantStats(alone.Final, QuietTenant(0))
	t.Logf("seed %d %s: B p50 %v p99 %v (alone %v, %v); limit %+v; trace %+v", seed, r.Spec.Arm.Name, time.Duration(waitQuantile(b.Latency, 50)),
		time.Duration(waitQuantile(b.Latency, 99)), time.Duration(waitQuantile(ba.Latency, 50)), time.Duration(waitQuantile(ba.Latency, 99)), r.Adm.Limit, r.Trace)
}

// TestScenarioLimitNoisyNeighbourBackendStall proves the adaptive limit protects
// quiet tenant B through a 200ms backend stall under a 5,000/s flood (with
// queue.interval 300ms) while the static-limit ablation fails B's latency bound.
func TestScenarioLimitNoisyNeighbourBackendStall(t *testing.T) {
	if testing.Short() {
		t.Skip("limit scenarios run in the full suite and the sweep")
	}
	t.Parallel()
	for _, seed := range limitHeavySeedList(t) {
		r := runLimit(t, StallSpec(LimitArmAdaptive), seed)
		alone := runLimit(t, StallSpec(LimitArmAlone), seed)
		if err := checkStall(r, alone); err != nil {
			t.Fatalf("%v\n%s", err, limitReplay(r.Spec.Scenario, r.Spec.Arm.Name, seed))
		}
		logStall(t, seed, r, alone)
		static := runLimit(t, StallSpec(LimitArmStatic), seed)
		if err := checkQuietUnderStall(TenantStats(static.Final, QuietTenant(0)), TenantStats(alone.Final, QuietTenant(0))); err == nil {
			t.Fatalf("ablation: with a static limit B kept its bound\n%s", limitReplay(static.Spec.Scenario, "static", seed))
		}
		logStall(t, seed, static, alone)
	}
}

// TestScenarioLimitFallsOnTheStallAndRecoversAfterIt proves in the calm arm
// (normal round trips under threshold) that the limit rests at ceiling before
// the stall, falls on the stall without rising during it, and recovers after.
func TestScenarioLimitFallsOnTheStallAndRecoversAfterIt(t *testing.T) {
	if testing.Short() {
		t.Skip("limit scenarios run in the full suite and the sweep")
	}
	t.Parallel()
	for _, seed := range limitSeeds(t) {
		r := runLimit(t, StallSpec(LimitArmCalm), seed)
		if err := checkFallAndRecovery(r); err != nil {
			t.Fatalf("%v\n%s", err, limitReplay(r.Spec.Scenario, r.Spec.Arm.Name, seed))
		}
		if testing.Verbose() {
			t.Logf("seed %d calm: limit %+v; trace %+v", seed, r.Adm.Limit, r.Trace)
		}
	}
}

// TestScenarioLimitAndTheControlLawDoNotFight proves the adaptive limit and
// control-law admission rule compose cleanly through the noisy-neighbour stall
// without excessive reversals or violating quiet tenant B's bounds.
func TestScenarioLimitAndTheControlLawDoNotFight(t *testing.T) {
	if testing.Short() {
		t.Skip("limit scenarios run in the full suite and the sweep")
	}
	t.Parallel()
	for _, seed := range limitHeavySeedList(t) {
		r := runLimit(t, StallSpec(LimitArmLawAdapt), seed)
		alone := runLimit(t, StallSpec(LimitArmLawAlone), seed)
		if err := checkStall(r, alone); err != nil {
			t.Fatalf("%v\n%s", err, limitReplay(r.Spec.Scenario, r.Spec.Arm.Name, seed))
		}
		logStall(t, seed, r, alone)
	}
}

func checkDefaults(r *LimitRun) error {
	b := TenantStats(r.Final, QuietTenant(0))
	shed := codeCount(b, "53M01")
	if r.Spec.StallLen < LimitStall {
		if b.OK != b.Intended || shed != 0 {
			return failf("binary defaults, %v stall (under queue.interval): B %d ok of %d, %d shed 53M01", r.Spec.StallLen, b.OK, b.Intended, shed)
		}
		return nil
	}
	if shed == 0 || b.OK == b.Intended {
		return failf("binary defaults, %v stall (over queue.interval): B %d ok of %d and no 53M01: the queue rule did not shed it", r.Spec.StallLen, b.OK, b.Intended)
	}
	return nil
}

// TestScenarioLimitUnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval
// proves under the shipped defaults (queue.interval 100ms, coalescer auto/strict)
// that quiet tenant B survives a 50ms stall intact but is shed by the queue rule
// through a 200ms stall in every arm.
func TestScenarioLimitUnderTheBinaryDefaultsProtectsBOnlyThroughAStallShorterThanTheQueueInterval(t *testing.T) {
	if testing.Short() {
		t.Skip("limit scenarios run in the full suite and the sweep")
	}
	t.Parallel()
	d, err := BinaryDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if time.Duration(d.Admission.Interval) != 2*LimitShortStall || time.Duration(d.Admission.Interval) >= LimitStall {
		t.Fatalf("premise: the binary's queue.interval is %v, the scenario's stalls are %v and %v", time.Duration(d.Admission.Interval), LimitShortStall, LimitStall)
	}
	for _, seed := range limitHeavySeedList(t) {
		for _, sp := range DefaultsSpecs() {
			r := runLimit(t, sp, seed)
			if err := checkDefaults(r); err != nil {
				t.Fatalf("%v\n%s", err, limitReplay(sp.Scenario, sp.Arm.Name, seed))
			}
			if testing.Verbose() {
				b := TenantStats(r.Final, QuietTenant(0))
				t.Logf("seed %d %s: B %d ok of %d, 53M01 %d, p99 %v; limit %d lowest %d", seed, sp.Arm.Name, b.OK, b.Intended, codeCount(b, "53M01"),
					time.Duration(waitQuantile(b.Latency, 99)), r.Adm.Limit.Limit, r.Adm.Limit.Lowest)
			}
		}
	}
}

func checkGate(r *LimitRun) error {
	a, b := TenantStats(r.Final, FloodTenant()), TenantStats(r.Final, QuietTenant(0))
	g := r.Adm.Gate
	refused := map[string]int64{}
	for _, row := range g.PerTenant {
		refused[row.Tenant] = row.RefusedTotal()
	}
	if codeCount(a, "53M02") == 0 || codeCount(b, "53M02") != 0 {
		return failf("rate gate: A got %d 53M02, B %d: A sends %d/s against %d/s", codeCount(a, "53M02"), codeCount(b, "53M02"), LimitGateFloodPerS, LimitGateRate)
	}
	if codeCount(a, "53M02") != refused[FloodTenant()] || codeCount(b, "53M02") != refused[QuietTenant(0)] || g.RefusedTotal() != r.Engine.StageRefuse[proxy.StageRate] {
		return failf("rate gate: refusals per tenant %v, replies A %d B %d, stage %d", refused, codeCount(a, "53M02"), codeCount(b, "53M02"), r.Engine.StageRefuse[proxy.StageRate])
	}
	allowed := a.Intended - codeCount(a, "53M02")
	if bound := int64(LimitGateRun/time.Second)*LimitGateRate + 2*LimitGateRate/10 + LimitGateBurst; allowed > bound || b.OK != b.Intended {
		return failf("rate gate: A allowed %d over %v (bound %d), B %d ok of %d", allowed, LimitGateRun, bound, b.OK, b.Intended)
	}
	return nil
}

// TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff proves the rate gate
// caps flooder A with 53M02 while sparing B, refuses nothing when off, and runs
// before the coalescer in gate-on-coalesce.
func TestScenarioLimitRateGateRefusesWith53M02AndNeverWhenOff(t *testing.T) {
	if testing.Short() {
		t.Skip("limit scenarios run in the full suite and the sweep")
	}
	t.Parallel()
	for _, seed := range limitSeeds(t) {
		on := runLimit(t, GateSpec(LimitArmGateOn), seed)
		if err := checkGate(on); err != nil {
			t.Fatalf("%v\n%s", err, limitReplay(on.Spec.Scenario, "gate-on", seed))
		}
		off := runLimit(t, GateSpec(LimitArmGateOff), seed)
		for _, tn := range off.Final.Tenants {
			if n := codeCount(tn, "53M02"); n != 0 {
				t.Fatalf("gate off: %s got %d 53M02\n%s", tn.Name, n, limitReplay(off.Spec.Scenario, "gate-off", seed))
			}
		}
		if off.Adm.Gate.On || off.Engine.StageRefuse[proxy.StageRate] != 0 {
			t.Fatalf("gate off: %+v, stage refused %d", off.Adm.Gate, off.Engine.StageRefuse[proxy.StageRate])
		}
		if err := checkGate(off); err == nil {
			t.Fatal("gate off passed the gate's product check")
		}
		coal := runLimit(t, GateSpec(LimitArmGateCoal), seed)
		if err := checkGate(coal); err != nil {
			t.Fatalf("%v\n%s", err, limitReplay(coal.Spec.Scenario, coal.Spec.Arm.Name, seed))
		}
		if err := checkGateBeforeCoalesce(coal); err != nil {
			t.Fatalf("%v\n%s", err, limitReplay(coal.Spec.Scenario, coal.Spec.Arm.Name, seed))
		}
	}
}

func checkGateBeforeCoalesce(r *LimitRun) error {
	e, g := r.Engine, r.Adm.Gate
	entered := e.StagePassed[proxy.StageCoalesce] + e.StageRefuse[proxy.StageCoalesce]
	if e.CoalesceLed == 0 || entered != g.Allows || e.StagePassed[proxy.StageRate] != g.Allows {
		return failf("gate before coalesce: %d led, %d followed, %d entered the coalesce stage, the gate allowed %d", e.CoalesceLed, e.CoalesceFollowed, entered, g.Allows)
	}
	return nil
}

// TestCanaryLimitPlantsFailTheStallScenario proves the queue-wait and no-interval
// fault plants cause the noisy-neighbour stall scenario check to fail.
func TestCanaryLimitPlantsFailTheStallScenario(t *testing.T) {
	if testing.Short() {
		t.Skip("limit scenarios run in the full suite and the sweep")
	}
	t.Parallel()
	alone, err := RunLimit(StallSpec(LimitArmAlone), 1, "", "")
	if err != nil {
		t.Fatal(err)
	}
	plants := []struct {
		name  string
		plant admission.LimitPlant
		proxy proxy.Plant
	}{{"queue-wait", 0, proxy.PlantLimitFeedsQueueWait}, {"interval", admission.LimitPlantNoInterval, 0}}
	for _, p := range plants {
		arm := LimitArmAdaptive
		arm.Name, arm.Plant, arm.ProxyPlant = "planted-"+p.name, p.plant, p.proxy
		r, err := RunLimit(StallSpec(arm), 1, "", "")
		if err == nil {
			err = checkStall(r, alone)
		}
		if err == nil {
			t.Fatalf("plant %s: the stall scenario passed", p.name)
		}
		if testing.Verbose() {
			t.Logf("plant %s: %v", p.name, err)
		}
	}
}
