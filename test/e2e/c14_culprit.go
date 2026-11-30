package e2e

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
)

// Culprit names the bottleneck diagnosed from two /stats snapshots around a
// measurement window.
type Culprit string

// Culprit classifications returned by ReadSlow in precedence order.
const (
	CulpritDatabase Culprit = "database"
	CulpritQueue    Culprit = "queue"
	CulpritDialling Culprit = "pool dialling"
	CulpritClient   Culprit = "client"
	CulpritNone     Culprit = "none"
	CulpritUnread   Culprit = "unreadable"
)

var readerCounters = []string{"requests_received", "requests_shed", "database_dials", "database_dial_failures", "database_capacity",
	"relay_pauses", "clients_dropped"}

var readerHistograms = []string{"statement_time", "queue_wait"}

// Minimum median latency and window request count required before ReadSlow
// attributes slowness to the queue or database.
const (
	ReaderSlowFloor   = 10 * time.Millisecond
	ReaderMinRequests = 50
)

// ReaderPlant selects an optional test-only defect in ReadSlow for canary checks.
type ReaderPlant uint8

// ReaderPlant values; ReaderPlantAlwaysDatabase forces CulpritDatabase so
// control and queue checks prove they fail when the reader is broken.
const (
	ReaderPlantNone ReaderPlant = iota
	ReaderPlantAlwaysDatabase
)

// Reading holds the windowed deltas and diagnosed Culprit computed by ReadSlow.
type Reading struct {
	Culprit      Culprit
	Requests     int64
	Shed         int64
	Dials        int64
	DialFailures int64
	Capacity     int64
	ClientStalls int64
	Statements   int64
	Statement    time.Duration
	Waits        int64
	QueueWait    time.Duration
	Missing      []string
}

// String formats r as a single diagnostic line for test logs and failure messages.
func (r Reading) String() string {
	return fmt.Sprintf("%s (requests %d, shed %d, dials %d of capacity %d, dial failures %d, client stalls %d, statement p50 %v over %d, queue wait p50 %v over %d, missing %v)",
		r.Culprit, r.Requests, r.Shed, r.Dials, r.Capacity, r.DialFailures, r.ClientStalls, r.Statement, r.Statements, r.QueueWait, r.Waits, r.Missing)
}

// ReadSlow diagnoses the window between before and after using only /stats
// counters and histogram deltas, failing closed to CulpritUnread if any required
// signal is absent.
func ReadSlow(before, after obs.InstanceSnapshot, plant ReaderPlant) Reading {
	delta := func(metric string) int64 {
		return after.Sum(obs.ComponentEngine, metric) - before.Sum(obs.ComponentEngine, metric)
	}
	r := Reading{Requests: delta("requests_received"), Shed: delta("requests_shed"), Dials: delta("database_dials"),
		DialFailures: delta("database_dial_failures"), Capacity: after.Value(obs.ComponentEngine, "database_capacity", obs.Labels{}),
		ClientStalls: delta("relay_pauses") + delta("clients_dropped")}
	st, sn := histMedianDelta(before, after, "statement_time")
	qw, qn := histMedianDelta(before, after, "queue_wait")
	r.Statement, r.Statements, r.QueueWait, r.Waits = time.Duration(st), sn, time.Duration(qw), qn
	r.Missing = missingSignals(before, after)
	if r.Requests >= ReaderMinRequests && (r.Statements == 0 || r.Waits == 0) {
		r.Missing = append(r.Missing, "statement_time or queue_wait samples")
	}
	r.Culprit = r.judge()
	if plant == ReaderPlantAlwaysDatabase {
		r.Culprit = CulpritDatabase
	}
	return r
}

func missingSignals(before, after obs.InstanceSnapshot) []string {
	var out []string
	for _, s := range []obs.InstanceSnapshot{before, after} {
		for _, m := range readerCounters {
			if _, ok := s.Point(obs.ComponentEngine, m, obs.Labels{}); !ok && !slices.Contains(out, m) {
				out = append(out, m)
			}
		}
	}
	for _, m := range readerHistograms {
		if _, ok := after.Hist(obs.ComponentEngine, m, obs.Labels{}); !ok {
			out = append(out, m)
		}
	}
	return out
}

func (r Reading) judge() Culprit {
	floor := ReaderSlowFloor
	switch {
	case len(r.Missing) > 0:
		return CulpritUnread
	case r.Requests < ReaderMinRequests:
		return CulpritNone
	case r.ClientStalls > 0:
		return CulpritClient
	case r.DialFailures > 0 || r.Dials > r.Capacity:
		return CulpritDialling
	case r.Shed > 0 || (r.QueueWait >= floor && r.QueueWait > r.Statement):
		return CulpritQueue
	case r.Statement >= floor:
		return CulpritDatabase
	}
	return CulpritNone
}

func histMedianDelta(before, after obs.InstanceSnapshot, metric string) (int64, int64) {
	a, _ := after.Hist(obs.ComponentEngine, metric, obs.Labels{})
	b, _ := before.Hist(obs.ComponentEngine, metric, obs.Labels{})
	old := map[[2]int64]int64{}
	for _, k := range b.Buckets {
		old[[2]int64{k.Lo, k.Hi}] += k.Count
	}
	var buckets []obs.Bucket
	var total int64
	for _, k := range a.Buckets {
		n := k.Count - old[[2]int64{k.Lo, k.Hi}]
		if n > 0 {
			buckets = append(buckets, obs.Bucket{Lo: k.Lo, Hi: k.Hi, Count: n})
			total += n
		}
	}
	slices.SortFunc(buckets, func(x, y obs.Bucket) int { return cmp.Compare(x.Lo, y.Lo) })
	var seen int64
	for _, k := range buckets {
		seen += k.Count
		if 2*seen >= total {
			return k.Hi, total
		}
	}
	return 0, 0
}
