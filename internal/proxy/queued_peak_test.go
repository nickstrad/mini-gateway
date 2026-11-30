package proxy_test

import (
	"testing"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/pgwire"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

// TestAdmissionOverflowNeverPeaksTheEngineQueuedGaugeAboveTheQueueCap proves
// that when Push evicts an older queued request at capacity, the engine's
// requests_queued_peak stays at or below the queue capacity.
func TestAdmissionOverflowNeverPeaksTheEngineQueuedGaugeAboveTheQueueCap(t *testing.T) {
	const queueCap = 2
	const extraArrivals = 3
	r := admissionRig(t, queueCap, admission.Config{Rule: admission.RuleControlLaw})
	first, last := proxy.ConnID(11), proxy.ConnID(11+1+queueCap+extraArrivals-1)
	for id := first; id <= last; id++ {
		r.client(id)
	}
	r.ack(r.query(first, "SELECT 1"))
	for id := first + 1; id <= first+queueCap; id++ {
		r.query(id, "SELECT 2")
	}
	for id := first + 1 + queueCap; id <= last; id++ {
		a := r.ack(r.query(id, "SELECT 3"))
		evicted := id - queueCap
		if !shedReply(written(a, proxy.ActClientWrite, evicted)) || len(written(a, proxy.ActClientWrite, id)) != 0 {
			t.Fatalf("arrival %d: evicted %d got %q, arrival got %q", id, evicted, written(a, proxy.ActClientWrite, evicted), written(a, proxy.ActClientWrite, id))
		}
		if s := r.e.Snapshot(); s.Queued.Value != queueCap || s.Queued.Peak > queueCap {
			t.Fatalf("arrival %d: queued %d peak %d with a queue of %d", id, s.Queued.Value, s.Queued.Peak, queueCap)
		}
	}
	s, as := r.e.Snapshot(), r.e.AdmissionSnapshot()
	if s.Shed != extraArrivals || s.ByRow[pgwire.ErrRowShed] != extraArrivals || as.Shed[admission.ReasonOverflow] != extraArrivals {
		t.Fatalf("engine shed %d row %d, admission %+v", s.Shed, s.ByRow[pgwire.ErrRowShed], as.Shed)
	}
	if s.Queued.Peak != queueCap {
		t.Fatalf("queued peak %d, want the queue capacity %d", s.Queued.Peak, queueCap)
	}
	if err := as.Check(); err != nil {
		t.Fatal(err)
	}
}
