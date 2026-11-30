// Package procsrc exports runtime process gauges (goroutines, heap in use, and
// open file descriptors with their soft limit) under component "process".
// It lives under internal/shell rather than internal/obs so internal/obs stays
// free of os and runtime imports and preserves simulator determinism.
package procsrc

import (
	"math"
	"runtime"
	"runtime/metrics"
	"strconv"
	"sync"

	"github.com/nickstrad/mini-gateway/internal/obs"
)

// Metric names for component "process" and the health-check name registered by the binary.
const (
	MetricGoroutines     = "goroutines"
	MetricGoroutinesPeak = "goroutines_peak"
	MetricHeapInuse      = "heap_inuse_bytes"
	MetricHeapInusePeak  = "heap_inuse_peak_bytes"
	MetricOpenFDs        = "open_fds"
	MetricOpenFDsPeak    = "open_fds_peak"
	MetricFDLimit        = "fd_limit"
	MetricFDSupported    = "fd_supported"

	CheckProcess = "process"

	fdHeadroomDivisor = 10
)

var heapInuseSamples = [...]string{"/memory/classes/heap/objects:bytes", "/memory/classes/heap/unused:bytes"}

var none = obs.Labels{}

// Snapshot is the plain-value process reading mapped into component "process".
// Peak fields hold the highest value observed at a Snapshot call, not continuous maxima.
type Snapshot struct {
	Goroutines     int64
	GoroutinesPeak int64
	HeapInuse      int64
	HeapInusePeak  int64
	OpenFDs        int64
	OpenFDsPeak    int64
	FDLimit        int64
	FDSupported    int64
}

// Levels is the raw per-publish reading supplied by the OS/runtime reader before
// high-water tracking is applied.
type Levels struct {
	Goroutines  int64
	HeapInuse   int64
	OpenFDs     int64
	FDLimit     int64
	FDSupported bool
}

// Reader samples live process levels under a mutex and tracks per-process peaks
// across Snapshot calls.
type Reader struct {
	mu               sync.Mutex
	read             func() Levels
	peak             Snapshot
	freezeGoroutines bool
	frozen           bool
	frozenAt         int64
}

// New constructs a Reader wired to Go's runtime, runtime/metrics heap spans,
// and Linux /proc/self/fd and /proc/self/limits.
func New() *Reader {
	h := newHeapReader()
	return newReader(func() Levels { return readLevels(h) })
}

func newReader(read func() Levels) *Reader { return &Reader{read: read} }

// Snapshot reads current process levels, updates per-process peaks, and zeroes
// file-descriptor counts whenever FDSupported is false.
func (r *Reader) Snapshot() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	lv := r.read()
	if !lv.FDSupported {
		lv.OpenFDs, lv.FDLimit = 0, 0
	}
	if r.freezeGoroutines {
		if !r.frozen {
			r.frozen, r.frozenAt = true, lv.Goroutines
		}
		lv.Goroutines = r.frozenAt
	}
	r.peak.GoroutinesPeak = max(r.peak.GoroutinesPeak, lv.Goroutines)
	r.peak.HeapInusePeak = max(r.peak.HeapInusePeak, lv.HeapInuse)
	r.peak.OpenFDsPeak = max(r.peak.OpenFDsPeak, lv.OpenFDs)
	s := r.peak
	s.Goroutines, s.HeapInuse, s.OpenFDs, s.FDLimit = lv.Goroutines, lv.HeapInuse, lv.OpenFDs, lv.FDLimit
	if lv.FDSupported {
		s.FDSupported = 1
	}
	return s
}

type heapReader struct {
	samples []metrics.Sample
}

func newHeapReader() *heapReader {
	h := &heapReader{samples: make([]metrics.Sample, len(heapInuseSamples))}
	for i, name := range heapInuseSamples {
		h.samples[i].Name = name
	}
	return h
}

func (h *heapReader) read() int64 {
	metrics.Read(h.samples)
	var total uint64
	for _, s := range h.samples {
		if s.Value.Kind() == metrics.KindUint64 {
			total += s.Value.Uint64()
		}
	}
	return clamp(total)
}

func clamp(v uint64) int64 {
	if v > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(v)
}

func readLevels(h *heapReader) Levels {
	open, limit, ok := readFDs()
	return Levels{Goroutines: int64(runtime.NumGoroutine()), HeapInuse: h.read(), OpenFDs: open, FDLimit: limit, FDSupported: ok}
}

// Metrics declares every gauge and high-water mark exported under component "process".
func Metrics() []obs.MetricDesc {
	return []obs.MetricDesc{
		obs.GaugeDesc(MetricGoroutines, 0, "Goroutines in this process, read at each publish."),
		obs.HighWaterDesc(MetricGoroutinesPeak, 0, "The highest goroutines value read at a publish since the instance started."),
		obs.GaugeDesc(MetricHeapInuse, 0, "Bytes in heap spans in use: live and not yet swept objects plus free slots in those spans, read at each publish.").WithUnit(obs.UnitBytes),
		obs.HighWaterDesc(MetricHeapInusePeak, 0, "The highest heap_inuse_bytes value read at a publish since the instance started.").WithUnit(obs.UnitBytes),
		obs.GaugeDesc(MetricOpenFDs, 0, "Open file descriptors of this process, read at each publish (0 when fd_supported is 0)."),
		obs.HighWaterDesc(MetricOpenFDsPeak, 0, "The highest open_fds value read at a publish since the instance started."),
		obs.GaugeDesc(MetricFDLimit, 0, "The soft limit on open file descriptors, RLIMIT_NOFILE (0 when fd_supported is 0)."),
		obs.GaugeDesc(MetricFDSupported, 0, "1 when this process reads its open file descriptors and their limit (Linux), 0 on other platforms."),
	}
}

// Map emits every field of s as an unlabelled gauge on e.
func Map(s Snapshot, e *obs.Emitter) {
	for _, g := range []struct {
		name string
		v    int64
	}{{MetricGoroutines, s.Goroutines}, {MetricGoroutinesPeak, s.GoroutinesPeak}, {MetricHeapInuse, s.HeapInuse},
		{MetricHeapInusePeak, s.HeapInusePeak}, {MetricOpenFDs, s.OpenFDs}, {MetricOpenFDsPeak, s.OpenFDsPeak},
		{MetricFDLimit, s.FDLimit}, {MetricFDSupported, s.FDSupported}} {
		e.Gauge(g.name, none, g.v)
	}
}

// Source wraps a snapshot callback as an obs.Source for component "process".
func Source(snap func() Snapshot) obs.Source {
	return obs.NewSource(obs.ComponentProcess, Metrics(), snap, Map)
}

// HealthRules returns the "process" health rule, which degrades at 90% of the
// open-file-descriptor soft limit (and reports OK where FD reading is unsupported).
func HealthRules() []obs.Rule {
	return []obs.Rule{{Name: CheckProcess, Check: checkFDs}}
}

func checkFDs(s obs.InstanceSnapshot) (obs.State, string) {
	limit := s.Value(obs.ComponentProcess, MetricFDLimit, none)
	if s.Value(obs.ComponentProcess, MetricFDSupported, none) == 0 || limit <= 0 {
		return obs.StateOK, "open file descriptors are not read on this platform"
	}
	open := s.Value(obs.ComponentProcess, MetricOpenFDs, none)
	counts := strconv.FormatInt(open, 10) + " of " + strconv.FormatInt(limit, 10)
	if open >= limit-limit/fdHeadroomDivisor {
		return obs.StateDegraded, "open file descriptors near the limit: " + counts
	}
	return obs.StateOK, "open file descriptors below 90% of the limit: " + counts
}
