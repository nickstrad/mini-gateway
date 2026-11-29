package e2e

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
)

type Culprit string

const (
	CulpritDatabase Culprit = "database"
	CulpritQueue    Culprit = "queue"
	CulpritDialling Culprit = "pool dialling"
	CulpritClient   Culprit = "client"
	CulpritNone     Culprit = "none"
)

const (
	ReaderSlowFloor   = 10 * time.Millisecond
	ReaderMinRequests = 50
)

type ReaderPlant uint8

const (
	ReaderPlantNone ReaderPlant = iota
	ReaderPlantAlwaysDatabase
)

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
}

func (r Reading) String() string {
	return fmt.Sprintf("%s (requests %d, shed %d, dials %d of capacity %d, dial failures %d, client stalls %d, statement p50 %v over %d, queue wait p50 %v over %d)",
		r.Culprit, r.Requests, r.Shed, r.Dials, r.Capacity, r.DialFailures, r.ClientStalls, r.Statement, r.Statements, r.QueueWait, r.Waits)
}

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
	r.Culprit = r.judge()
	if plant == ReaderPlantAlwaysDatabase {
		r.Culprit = CulpritDatabase
	}
	return r
}

func (r Reading) judge() Culprit {
	floor := ReaderSlowFloor
	switch {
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
