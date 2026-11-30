package shell

import (
	"bytes"
	"encoding/json"
	"net/http"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/csvflush"
	"github.com/nickstrad/mini-gateway/internal/obs/jsonstats"
	"github.com/nickstrad/mini-gateway/internal/shell/procsrc"
)

// TestShellPublishesTheProcessSource proves Shell registers procsrc and exposes
// process metrics across /stats, /metrics, and CSV flushes.
func TestShellPublishesTheProcessSource(t *testing.T) {
	cfg := testConfig(listen(t))
	cfg.AdminListener = listen(t)
	cfg.Obs.CSVDir = t.TempDir()
	s := startShell(t, newCore(), cfg)
	deadline := time.Now().Add(wait)
	for s.pub.Load() == nil {
		if time.Now().After(deadline) {
			closeShell(t, s)
			t.Fatal("no first publish")
		}
		time.Sleep(time.Millisecond)
	}
	code, _, stats := get(t, s, "/stats")
	_, _, prom := get(t, s, "/metrics")
	closeShell(t, s)
	var doc jsonstats.Document
	if err := json.Unmarshal(stats, &doc); err != nil || code != http.StatusOK {
		t.Fatalf("/stats %d %v", code, err)
	}
	if !slices.ContainsFunc(doc.Metrics, func(m jsonstats.Metric) bool {
		return m.Component == obs.ComponentProcess && m.Metric == procsrc.MetricGoroutinesPeak && m.Value > 0
	}) {
		t.Errorf("/stats has no process goroutines_peak: %s", stats)
	}
	if !bytes.Contains(prom, []byte("mg_process_open_fds ")) || !bytes.Contains(prom, []byte("mg_process_heap_inuse_bytes ")) {
		t.Errorf("/metrics has no process gauges: %s", prom)
	}
	run, err := csvflush.Read(s.CSVRunDir())
	if err != nil {
		t.Fatal(err)
	}
	seqs := run.FlushSeqs(cfg.Obs.Instance)
	if len(seqs) == 0 {
		t.Fatal("no flush")
	}
	last := run.Snapshot(cfg.Obs.Instance, seqs[len(seqs)-1])
	g := last.Value(obs.ComponentProcess, procsrc.MetricGoroutines, obs.Labels{})
	peak := last.Value(obs.ComponentProcess, procsrc.MetricGoroutinesPeak, obs.Labels{})
	heap := last.Value(obs.ComponentProcess, procsrc.MetricHeapInuse, obs.Labels{})
	if g <= 0 || peak < g || heap <= 0 {
		t.Errorf("csv flush: goroutines %d, peak %d, heap %d", g, peak, heap)
	}
	if runtime.GOOS == "linux" {
		if last.Value(obs.ComponentProcess, procsrc.MetricFDSupported, obs.Labels{}) != 1 || last.Value(obs.ComponentProcess, procsrc.MetricOpenFDs, obs.Labels{}) <= 0 {
			t.Errorf("csv flush: open fds not read on linux")
		}
	}
}
