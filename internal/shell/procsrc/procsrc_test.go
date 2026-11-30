package procsrc_test

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/catalog"
	"github.com/nickstrad/mini-gateway/internal/obs/obstest"
	"github.com/nickstrad/mini-gateway/internal/shell/procsrc"
)

const (
	parkedGoroutines = 64
	openedFiles      = 8
	heapBlock        = 32 << 20
	heapSlack        = 16 << 20
	pageSize         = 4096
	settle           = 5 * time.Second
)

var none = obs.Labels{}

func collect(t *testing.T, s procsrc.Snapshot) obs.InstanceSnapshot {
	t.Helper()
	c := obs.NewCollector(obs.Config{Instance: "i"})
	if err := c.Register(procsrc.Source(func() procsrc.Snapshot { return s })); err != nil {
		t.Fatal(err)
	}
	out, err := c.Collect()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func scripted(levels ...procsrc.Levels) func() procsrc.Levels {
	i := 0
	return func() procsrc.Levels {
		l := levels[min(i, len(levels)-1)]
		i++
		return l
	}
}

// TestPeaksHoldTheHighestLevelRead proves Reader peaks retain the maximum level
// seen across publishes and Snapshot remains a plain value struct.
func TestPeaksHoldTheHighestLevelRead(t *testing.T) {
	r := procsrc.NewWithLevels(scripted(
		procsrc.Levels{Goroutines: 5, HeapInuse: 100, OpenFDs: 10, FDLimit: 1024, FDSupported: true},
		procsrc.Levels{Goroutines: 9, HeapInuse: 300, OpenFDs: 7, FDLimit: 1024, FDSupported: true},
		procsrc.Levels{Goroutines: 4, HeapInuse: 200, OpenFDs: 12, FDLimit: 1024, FDSupported: true},
	))
	want := []procsrc.Snapshot{
		{Goroutines: 5, GoroutinesPeak: 5, HeapInuse: 100, HeapInusePeak: 100, OpenFDs: 10, OpenFDsPeak: 10, FDLimit: 1024, FDSupported: 1},
		{Goroutines: 9, GoroutinesPeak: 9, HeapInuse: 300, HeapInusePeak: 300, OpenFDs: 7, OpenFDsPeak: 10, FDLimit: 1024, FDSupported: 1},
		{Goroutines: 4, GoroutinesPeak: 9, HeapInuse: 200, HeapInusePeak: 300, OpenFDs: 12, OpenFDsPeak: 12, FDLimit: 1024, FDSupported: 1},
	}
	for i, w := range want {
		if got := r.Snapshot(); got != w {
			t.Fatalf("read %d: got %+v, want %+v", i+1, got, w)
		}
	}
	obstest.RequirePlain(t, procsrc.Snapshot{})
}

// TestUnsupportedPlatformReportsZeroFDsAndTheFlag proves unsupported platforms
// zero all FD metrics and emit fd_supported=0.
func TestUnsupportedPlatformReportsZeroFDsAndTheFlag(t *testing.T) {
	r := procsrc.NewWithLevels(scripted(procsrc.Levels{Goroutines: 3, HeapInuse: 50, OpenFDs: 40, FDLimit: 99}))
	want := procsrc.Snapshot{Goroutines: 3, GoroutinesPeak: 3, HeapInuse: 50, HeapInusePeak: 50}
	if got := r.Snapshot(); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	snap := collect(t, r.Snapshot())
	for _, m := range []string{procsrc.MetricOpenFDs, procsrc.MetricOpenFDsPeak, procsrc.MetricFDLimit, procsrc.MetricFDSupported} {
		if p, ok := snap.Point(obs.ComponentProcess, m, none); !ok || p.Value != 0 {
			t.Errorf("%s: point %+v present %v, want a 0 row", m, p, ok)
		}
	}
}

// TestMappingExportsEveryFieldAndEveryMetric proves Map exports every Snapshot
// field once and matches Metrics() 1-to-1.
func TestMappingExportsEveryFieldAndEveryMetric(t *testing.T) {
	var s procsrc.Snapshot
	v := reflect.ValueOf(&s).Elem()
	fields := map[int64]string{}
	for i := 0; i < v.NumField(); i++ {
		n := int64(i+1) * 1009
		v.Field(i).SetInt(n)
		fields[n] = v.Type().Field(i).Name
	}
	values := map[int64]bool{}
	names := map[string]int{}
	for _, p := range collect(t, s).Points {
		if p.Component == obs.ComponentProcess {
			values[p.Value] = true
			names[p.Metric]++
		}
	}
	for n, f := range fields {
		if !values[n] {
			t.Errorf("field %s is not exported", f)
		}
	}
	for _, d := range procsrc.Metrics() {
		if names[d.Name] != 1 {
			t.Errorf("metric %s emitted %d times, want 1", d.Name, names[d.Name])
		}
	}
	if len(names) != len(procsrc.Metrics()) || len(procsrc.Metrics()) != v.NumField() {
		t.Errorf("%d metrics emitted, %d declared, %d fields", len(names), len(procsrc.Metrics()), v.NumField())
	}
}

// TestPeaksMergeByMaxAndLevelsBySum proves obs.Merge takes max for peak metrics
// and sum for current-level metrics across instances.
func TestPeaksMergeByMaxAndLevelsBySum(t *testing.T) {
	a := procsrc.Snapshot{Goroutines: 10, GoroutinesPeak: 40, HeapInuse: 1000, HeapInusePeak: 5000, OpenFDs: 20, OpenFDsPeak: 30, FDLimit: 1024, FDSupported: 1}
	b := procsrc.Snapshot{Goroutines: 15, GoroutinesPeak: 25, HeapInuse: 3000, HeapInusePeak: 4000, OpenFDs: 5, OpenFDsPeak: 50, FDLimit: 1024, FDSupported: 1}
	var reg obs.Registry
	if err := errors.Join(reg.Declare(obs.ComponentObs, obs.SelfMetrics()...), reg.Declare(obs.ComponentProcess, procsrc.Metrics()...)); err != nil {
		t.Fatal(err)
	}
	merged, err := obs.Merge(&reg, "fleet", collect(t, a), collect(t, b))
	if err != nil {
		t.Fatal(err)
	}
	for m, want := range map[string]int64{
		procsrc.MetricGoroutines: 25, procsrc.MetricGoroutinesPeak: 40, procsrc.MetricHeapInuse: 4000, procsrc.MetricHeapInusePeak: 5000,
		procsrc.MetricOpenFDs: 25, procsrc.MetricOpenFDsPeak: 50, procsrc.MetricFDLimit: 2048, procsrc.MetricFDSupported: 2,
	} {
		if got := merged.Value(obs.ComponentProcess, m, none); got != want {
			t.Errorf("merged %s = %d, want %d", m, got, want)
		}
	}
}

func goroutineGaugeMoves(r *procsrc.Reader) error {
	before := r.Snapshot()
	release := make(chan struct{})
	var started, stopped sync.WaitGroup
	for range parkedGoroutines {
		started.Add(1)
		stopped.Add(1)
		go func() {
			defer stopped.Done()
			started.Done()
			<-release
		}()
	}
	started.Wait()
	during := r.Snapshot()
	close(release)
	stopped.Wait()
	if during.Goroutines <= before.Goroutines || during.Goroutines < parkedGoroutines+1 {
		return fmt.Errorf("goroutines %d with %d parked, %d before", during.Goroutines, parkedGoroutines, before.Goroutines)
	}
	if during.GoroutinesPeak < during.Goroutines {
		return fmt.Errorf("peak %d below the level %d", during.GoroutinesPeak, during.Goroutines)
	}
	after := r.Snapshot()
	for deadline := time.Now().Add(settle); after.Goroutines > during.Goroutines-parkedGoroutines/2; after = r.Snapshot() {
		if time.Now().After(deadline) {
			return fmt.Errorf("goroutines still %d after the parked ones exited (%d during)", after.Goroutines, during.Goroutines)
		}
		time.Sleep(time.Millisecond)
	}
	if after.GoroutinesPeak < during.Goroutines || after.GoroutinesPeak <= after.Goroutines {
		return fmt.Errorf("peak %d after the drop to %d, %d during", after.GoroutinesPeak, after.Goroutines, during.Goroutines)
	}
	return nil
}

// TestGoroutineGaugeAndPeakMove proves live goroutine spawning raises the gauge
// and leaves GoroutinesPeak elevated after those goroutines exit.
func TestGoroutineGaugeAndPeakMove(t *testing.T) {
	if err := goroutineGaugeMoves(procsrc.New()); err != nil {
		t.Fatal(err)
	}
}

// TestFrozenGoroutineGaugePlantFailsTheMoveCheck proves FreezeGoroutines trips
// the goroutine-movement check.
func TestFrozenGoroutineGaugePlantFailsTheMoveCheck(t *testing.T) {
	r := procsrc.New()
	procsrc.FreezeGoroutines(r)
	err := goroutineGaugeMoves(r)
	if err == nil {
		t.Fatal("the move check passed with the goroutine gauge frozen")
	}
	t.Logf("caught: %v", err)
}

// TestOpenFDsMoveWhenFilesOpen proves Linux /proc/self/fd reading tracks opened
// and closed files while holding OpenFDsPeak at the high water mark.
func TestOpenFDsMoveWhenFilesOpen(t *testing.T) {
	r := procsrc.New()
	before := r.Snapshot()
	if runtime.GOOS != "linux" {
		if before.FDSupported != 0 || before.OpenFDs != 0 || before.FDLimit != 0 {
			t.Fatalf("%s: %+v, want fds unsupported", runtime.GOOS, before)
		}
		t.Skip("open descriptors are read on Linux only")
	}
	if before.FDSupported != 1 || before.FDLimit <= 0 || before.OpenFDs <= 0 {
		t.Fatalf("linux: %+v, want fds read", before)
	}
	var files []*os.File
	for range openedFiles {
		f, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	during := r.Snapshot()
	for _, f := range files {
		f.Close()
	}
	after := r.Snapshot()
	if during.OpenFDs < before.OpenFDs+openedFiles {
		t.Errorf("open fds %d with %d opened, %d before", during.OpenFDs, openedFiles, before.OpenFDs)
	}
	if after.OpenFDs > during.OpenFDs-openedFiles {
		t.Errorf("open fds %d after closing %d, %d during", after.OpenFDs, openedFiles, during.OpenFDs)
	}
	if after.OpenFDsPeak < during.OpenFDs {
		t.Errorf("peak %d after closing, %d during", after.OpenFDsPeak, during.OpenFDs)
	}
}

var keep []byte

// TestHeapInuseMovesWithALiveAllocation proves runtime/metrics heap-in-use
// rises with a touched allocation and updates HeapInusePeak.
func TestHeapInuseMovesWithALiveAllocation(t *testing.T) {
	r := procsrc.New()
	runtime.GC()
	before := r.Snapshot()
	keep = make([]byte, heapBlock)
	for i := 0; i < len(keep); i += pageSize {
		keep[i] = 1
	}
	during := r.Snapshot()
	keep = nil
	if before.HeapInuse <= 0 {
		t.Fatalf("heap in use %d", before.HeapInuse)
	}
	if during.HeapInuse < before.HeapInuse+heapSlack {
		t.Errorf("heap in use %d with %d live bytes added, %d before", during.HeapInuse, heapBlock, before.HeapInuse)
	}
	if during.HeapInusePeak < during.HeapInuse {
		t.Errorf("heap peak %d below the level %d", during.HeapInusePeak, during.HeapInuse)
	}
}

func fdHealth(t *testing.T, s procsrc.Snapshot) obs.State {
	t.Helper()
	rules := procsrc.HealthRules()
	if len(rules) != 1 || rules[0].Name != procsrc.CheckProcess {
		t.Fatalf("rules %v", rules)
	}
	st, reason := rules[0].Check(collect(t, s))
	if reason == "" {
		t.Fatal("empty reason")
	}
	return st
}

// TestHealthDegradesAtNinetyPercentOfTheFDLimit proves the process health rule
// switches from OK to Degraded at 90% of FDLimit and stays OK when unsupported.
func TestHealthDegradesAtNinetyPercentOfTheFDLimit(t *testing.T) {
	for _, c := range []struct {
		open, limit, supported int64
		want                   obs.State
	}{
		{921, 1024, 1, obs.StateOK},
		{922, 1024, 1, obs.StateDegraded},
		{899, 1000, 1, obs.StateOK},
		{900, 1000, 1, obs.StateDegraded},
		{1000, 1000, 1, obs.StateDegraded},
		{0, 0, 0, obs.StateOK},
		{5, 0, 1, obs.StateOK},
	} {
		if got := fdHealth(t, procsrc.Snapshot{OpenFDs: c.open, FDLimit: c.limit, FDSupported: c.supported}); got != c.want {
			t.Errorf("open %d of %d (supported %d): %v, want %v", c.open, c.limit, c.supported, got, c.want)
		}
	}
}

// TestTheCatalogDeclaresTheProcessComponent proves catalog.Registry declares
// every metric exported by procsrc.Metrics with matching metadata.
func TestTheCatalogDeclaresTheProcessComponent(t *testing.T) {
	reg, err := catalog.Registry()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range procsrc.Metrics() {
		got, ok := reg.Lookup(obs.ComponentProcess, d.Name)
		if !ok || got.Kind != d.Kind || got.Merge != d.Merge || got.Unit != d.Unit || got.Help != d.Help {
			t.Errorf("%s: catalog %+v present %v", d.Name, got, ok)
		}
	}
}
