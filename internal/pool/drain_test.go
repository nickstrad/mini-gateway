package pool

import (
	"math/rand/v2"
	"testing"
	"time"
)

func drainOps(r *rand.Rand) []op {
	ops := randomOps(r)
	at := r.IntN(len(ops))
	ops = append(ops[:at:at], append([]op{{kind: opDrain}}, ops[at:]...)...)
	return ops
}

// TestPoolDrainAgreesWithTheModel proves randomized operation sequences containing a
// drain satisfy every pool model invariant across all pool configurations.
func TestPoolDrainAgreesWithTheModel(t *testing.T) {
	r := rand.New(rand.NewPCG(propertySeed, 13))
	drained := 0
	for name, cfg := range configs() {
		for i := 0; i < 400; i++ {
			ops := drainOps(r)
			res := run(cfg, ops, false)
			if res.violation != "" {
				t.Fatalf("%s: %s\nREPLAY: ops %s", name, res.violation, res)
			}
			drained++
		}
	}
	if drained == 0 {
		t.Fatal("no sequence drained")
	}
}

// TestPoolDrainClosesIdleAtOnceAndReleasedOnesAsTheyFreeUp proves Drain closes idle
// connections immediately and closes lent ones after release and reset.
func TestPoolDrainClosesIdleAtOnceAndReleasedOnesAsTheyFreeUp(t *testing.T) {
	cfg := modelConfig()
	cfg.NoJitter = true
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	now := Instant(0)
	var dialed []ConnID
	for i := 0; i < 2; i++ {
		for _, a := range p.Demand(now, 2, nil) {
			if a.Kind == ActDial {
				dialed = append(dialed, a.Conn)
			}
		}
		now += Instant(time.Second)
	}
	if len(dialed) != 2 {
		t.Fatalf("dials %v", dialed)
	}
	for _, id := range dialed {
		p.Opened(now, id, nil)
	}
	p.Demand(now, 1, nil)
	lent, ok, _ := p.Checkout(now, "a", nil)
	if !ok {
		t.Fatal("no checkout")
	}
	acts := p.Drain(now, p.Demand(now, 0, nil))
	closes := 0
	for _, a := range acts {
		if a.Kind == ActClose && a.Reason == CloseDrain {
			closes++
		}
		if a.Kind == ActDial {
			t.Fatalf("dial while draining: %v", acts)
		}
	}
	if closes != 1 || p.State(lent) != StateLent {
		t.Fatalf("drain start closed %d, lent state %s", closes, p.State(lent))
	}
	acts = p.Release(now+Instant(time.Millisecond), lent, End{Kind: EndClean, Tenant: "a"}, nil)
	if p.State(lent) != StateResetting {
		t.Fatalf("released connection is %s, want resetting", p.State(lent))
	}
	acts = p.StepDone(now+Instant(2*time.Millisecond), lent, 'I', nil)
	if p.State(lent) != 0 || len(acts) != 1 || acts[0].Reason != CloseDrain {
		t.Fatalf("reset connection is %s after %v, want closed by drain", p.State(lent), acts)
	}
	s := p.Snapshot()
	if s.Closes[CloseDrain] != 2 || s.Open.Value != 0 || s.Draining != 1 {
		t.Fatalf("closes %v open %d draining %d", s.Closes, s.Open.Value, s.Draining)
	}
	if err := p.Invariants(); err != nil {
		t.Fatal(err)
	}
	if err := p.Quiesce(); err != nil {
		t.Fatal(err)
	}
}

// TestPoolDrainKeepsIdleWhileWorkWaits proves draining retains idle connections and
// continues dialing while waiting demand remains non-zero.
func TestPoolDrainKeepsIdleWhileWorkWaits(t *testing.T) {
	cfg := modelConfig()
	cfg.NoJitter = true
	p, _ := New(cfg)
	acts := p.Demand(0, 1, nil)
	p.Opened(0, acts[0].Conn, nil)
	p.Drain(0, nil)
	if p.Lendable() != 1 {
		t.Fatalf("drain closed the connection a waiting request needs")
	}
	if _, ok, _ := p.Checkout(0, "a", nil); !ok {
		t.Fatal("the waiting request found no connection")
	}
	acts = p.Demand(Instant(time.Second), 2, nil)
	if len(acts) != 1 || acts[0].Kind != ActDial {
		t.Fatalf("a request still waiting while draining got no dial: %v", acts)
	}
}

// TestPoolDrainPlantIsCaughtByTheModel proves the model detects a pool that fails to
// close idle connections during a quiet drain.
func TestPoolDrainPlantIsCaughtByTheModel(t *testing.T) {
	cfg := modelConfig()
	cfg.Plant = PlantDrainKeepsIdle
	r := rand.New(rand.NewPCG(propertySeed, 17))
	for i := 0; i < 400; i++ {
		res := run(cfg, drainOps(r), false)
		if res.violation != "" {
			return
		}
	}
	t.Fatal("the model missed a pool that keeps idle connections while draining")
}

// TestPoolDrainIsNotDecodedFromFuzzInput proves FuzzPoolOps byte decoding never
// produces opDrain so fuzz inputs remain compatible with non-drain sequences.
func TestPoolDrainIsNotDecodedFromFuzzInput(t *testing.T) {
	for b := 0; b < 256; b++ {
		if decodeOps([]byte{byte(b), 0, 0})[0].kind == opDrain {
			t.Fatalf("byte %d decodes to drain", b)
		}
	}
}
