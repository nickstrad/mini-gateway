package otlp_test

import (
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/catalog"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
)

func fullCatalog(t testing.TB) (*obs.Registry, obs.InstanceSnapshot) {
	reg, err := catalog.Registry()
	if err != nil {
		t.Fatal(err)
	}
	return reg, catalogSnapshot(reg, 1, func(int, int) bool { return true })
}

func slotUpdateAllocs(reg *obs.Registry, s obs.InstanceSnapshot) float64 {
	f := promtext.NewFolder(reg, promtext.Config{})
	return testing.AllocsPerRun(50, func() { f.Update(s) })
}

const allocsPerPushBeyondTheCopy = 8

// TestExportAllocatesOnlyTheSlotUpdateAndOneCopy proves that Export performs no
// encoding or I/O allocations on the engine goroutine: idle calls allocate no
// more than the slot update, and due calls allocate only the slot update, one
// snapshot clone, and bounded queueing overhead.
func TestExportAllocatesOnlyTheSlotUpdateAndOneCopy(t *testing.T) {
	reg, s := fullCatalog(t)
	slots := slotUpdateAllocs(reg, s)
	ck := &clock{}
	c, err := otlp.New(otlp.Config{Registry: reg, Interval: time.Hour, Instance: "gw", Clock: ck.read})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Export(s)
	idle := testing.AllocsPerRun(50, func() { _ = c.Export(s) })
	if idle > slots {
		t.Fatalf("Export with no push due made %.0f allocations, the slot update alone %.0f", idle, slots)
	}
	clone := testing.AllocsPerRun(50, func() { _ = s.Clone() })
	due := testing.AllocsPerRun(50, func() {
		c.PushNext()
		_ = c.Export(s)
	})
	bound := slots + clone + allocsPerPushBeyondTheCopy
	t.Logf("full catalog: %d points, %d histograms; allocations per Export: no push due %.0f (slot update %.0f), push due %.0f (bound %.0f = slots + clone %.0f + %d)",
		len(s.Points), len(s.Hists), idle, slots, due, bound, clone, allocsPerPushBeyondTheCopy)
	if due > bound {
		t.Fatalf("Export with a push due made %.0f allocations, bound %.0f", due, bound)
	}
}

// BenchmarkExportFullCatalog measures allocations and latency of OTLP Export,
// off-engine encoding, and promtext Export on a full catalog snapshot.
func BenchmarkExportFullCatalog(b *testing.B) {
	reg, s := fullCatalog(b)
	b.Run("otlp-no-push", func(b *testing.B) {
		c, _ := otlp.New(otlp.Config{Registry: reg, Interval: time.Hour, Instance: "gw", Clock: (&clock{}).read})
		_ = c.Export(s)
		b.ReportAllocs()
		for b.Loop() {
			_ = c.Export(s)
		}
	})
	b.Run("otlp-push-due", func(b *testing.B) {
		c, _ := otlp.New(otlp.Config{Registry: reg, Interval: time.Hour, Instance: "gw", Clock: (&clock{}).read})
		b.ReportAllocs()
		for b.Loop() {
			c.PushNext()
			_ = c.Export(s)
		}
	})
	b.Run("otlp-encode", func(b *testing.B) {
		c, _ := otlp.New(otlp.Config{Registry: reg, Interval: time.Hour, Instance: "gw", Clock: (&clock{}).read})
		_ = c.Export(s)
		a := c.Next(0)
		b.ReportAllocs()
		for b.Loop() {
			_ = a.Job.Encode()
		}
	})
	b.Run("promtext", func(b *testing.B) {
		p := promtext.New(reg, nil, promtext.Config{})
		b.ReportAllocs()
		for b.Loop() {
			_ = p.Export(s)
		}
	})
}
