package main

import (
	"strconv"
	"time"
)

const (
	kindBinary = "binary"
	kindArm    = "gwarm"
	kindDirect = "direct"
	editFull   = "full"
	editFIFO   = "fifo"
	tlsOff     = "off"
	tlsRequire = "require"
)

type loadSpec struct {
	Profile        string
	Conns          int
	Tenants        int
	Keys           int
	ReadFrom       string
	Zipf           int64
	Noisy          string
	SleepFrom      string
	StormCycles    int
	StormPeriod    time.Duration
	RatePermille   int64
	Rate           int64
	Duration       time.Duration
	LateAfter      time.Duration
	MaxOutstanding int
	DialAtOnce     int
	Drain          time.Duration
	TLS            string
}

type armSpec struct {
	Name     string
	Kind     string
	Edit     string
	Gateway  map[string]any
	Load     loadSpec
	AAOf     string
	Baseline bool
}

type benchSpec struct {
	ID         string
	Question   string
	Arms       []armSpec
	Warmup     time.Duration
	Settle     time.Duration
	After      time.Duration
	Capacity   string
	Counter    string
	ClosedLoop bool
	Pilot      bool
}

func gw(pool int, extra map[string]any) map[string]any {
	m := map[string]any{"pool": map[string]any{"connections": pool}}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func relaxedQueue() map[string]any {
	return map[string]any{"interval": "5s", "target": "1s", "capacity": 1024, "tenant_capacity": 512}
}

func withArm(a armSpec, name string, edit func(*armSpec)) armSpec {
	b := a
	b.Name = name
	b.Gateway = map[string]any{}
	for k, v := range a.Gateway {
		b.Gateway[k] = v
	}
	if edit != nil {
		edit(&b)
	}
	return b
}

func aa(a armSpec) armSpec {
	b := withArm(a, a.Name+"-aa", nil)
	b.AAOf, b.Baseline = a.Name, false
	return b
}

func benches() []benchSpec {
	// DialAtOnce 64 stays below limits.max_startup (128) so opening 500 client
	// connections succeeds without startup throttling.
	fan := loadSpec{Profile: "fan-in", Conns: 500, Tenants: 4, Keys: benchKeys, RatePermille: 60, Duration: 20 * time.Second,
		LateAfter: 25 * time.Millisecond, MaxOutstanding: 64, DialAtOnce: 64, Drain: 5 * time.Second, TLS: tlsOff}
	proxy := armSpec{Name: "proxy", Kind: kindBinary, Gateway: gw(16, nil), Load: fan, Baseline: true}
	direct := armSpec{Name: "direct", Kind: kindDirect, Load: fan}
	b1 := benchSpec{ID: "b1", Question: "database connections Postgres sees for 500 clients, direct against through a 16-connection pool",
		Arms: []armSpec{direct, proxy, aa(proxy)}, Warmup: 5 * time.Second, Settle: 2 * time.Second, Capacity: "calib", Counter: "backends", Pilot: true}

	hot := loadSpec{Profile: "fan-in", Conns: 100, Tenants: 4, Keys: 1, ReadFrom: "bench_hot", Rate: 2000, Duration: 150 * time.Millisecond,
		LateAfter: 25 * time.Millisecond, MaxOutstanding: 64, Drain: 20 * time.Second, TLS: tlsOff}
	// Relax queue and limit thresholds so the uncoalesced "off" arm serves all
	// 300 reads instead of shedding them under the 200 ms hot-key burst.
	hotGW := func(mode, join string) map[string]any {
		return gw(16, map[string]any{"coalesce": map[string]any{"mode": mode, "join": join}, "queue": relaxedQueue(),
			"limit": map[string]any{"threshold": "2500ms"}})
	}
	b2h := benchSpec{ID: "b2h", Question: "database reads for a burst of 300 identical reads, coalescer off, strict and relaxed",
		Arms: []armSpec{{Name: "off", Kind: kindBinary, Gateway: hotGW("off", "strict"), Load: hot},
			{Name: "strict", Kind: kindBinary, Gateway: hotGW("auto", "strict"), Load: hot, Baseline: true},
			{Name: "relaxed", Kind: kindBinary, Gateway: hotGW("auto", "relaxed"), Load: hot}},
		Settle: 2 * time.Second, Counter: "hot-reads"}

	zl := loadSpec{Profile: "zipf", Conns: 100, Tenants: 4, Keys: 200, ReadFrom: "bench_kv", Zipf: 1100, RatePermille: 120, Duration: 15 * time.Second,
		LateAfter: 25 * time.Millisecond, MaxOutstanding: 64, Drain: 5 * time.Second, TLS: tlsOff}
	zgw := func(mode, join string) map[string]any {
		return gw(16, map[string]any{"coalesce": map[string]any{"mode": mode, "join": join}})
	}
	strict := armSpec{Name: "strict", Kind: kindBinary, Gateway: zgw("auto", "strict"), Load: zl, Baseline: true}
	b2z := benchSpec{ID: "b2z", Question: "database reads and latency under Zipf s=1.1 reads over 200 keys, coalescer off, strict and relaxed",
		Arms: []armSpec{{Name: "off", Kind: kindBinary, Gateway: zgw("off", "strict"), Load: zl}, strict,
			{Name: "relaxed", Kind: kindBinary, Gateway: zgw("auto", "relaxed"), Load: zl}, aa(strict)},
		Warmup: 3 * time.Second, Settle: 2 * time.Second, Capacity: "calib", Counter: "zipf-reads", Pilot: true}

	// Pool of 8 at 20 ms per flooder query gives 400/s capacity; 800/s keeps a
	// standing queue while tenant1 sends 20/s of 10 ms queries.
	noisy := loadSpec{Profile: "noisy", Conns: 64, Noisy: "800:20000,20:10000", SleepFrom: stalledRelation, Duration: 15 * time.Second,
		LateAfter: 25 * time.Millisecond, MaxOutstanding: 1024, Drain: 5 * time.Second, TLS: tlsOff}
	full := armSpec{Name: "full-timeout", Kind: kindArm, Edit: editFull, Gateway: gw(8, nil), Load: noisy, Baseline: true}
	fullCL := armSpec{Name: "full-control-law", Kind: kindArm, Edit: editFull, Gateway: gw(8, map[string]any{"queue": map[string]any{"rule": "control-law"}}),
		Load: noisy, Baseline: true}
	b3 := benchSpec{ID: "b3", Question: "quiet tenant's p99 and successes beside a flooder at twice the pool's capacity, one FIFO against the full admission stack",
		Arms:   []armSpec{{Name: "fifo", Kind: kindArm, Edit: editFIFO, Gateway: gw(8, nil), Load: noisy}, full, aa(full), fullCL, aa(fullCL)},
		Warmup: 3 * time.Second, Settle: 2 * time.Second, Pilot: true}

	steady := loadSpec{Profile: "fan-in", Conns: 32, Tenants: 4, Keys: benchKeys, RatePermille: 250, Duration: 15 * time.Second,
		LateAfter: 25 * time.Millisecond, MaxOutstanding: 64, Drain: 5 * time.Second, TLS: tlsOff}
	off := armSpec{Name: "tls-off", Kind: kindBinary, Gateway: gw(16, nil), Load: steady, Baseline: true}
	on := withArm(off, "tls-require", func(a *armSpec) { a.Load.TLS, a.Baseline = tlsRequire, false })
	b4 := benchSpec{ID: "b4", Question: "cost per statement of client TLS on persistent connections",
		Arms: []armSpec{off, on, aa(off)}, Warmup: 3 * time.Second, Settle: 2 * time.Second, Capacity: "calib", Pilot: true}

	storm := loadSpec{Profile: "storm", Conns: 100, Tenants: 4, Keys: benchKeys, StormCycles: 6, StormPeriod: 1500 * time.Millisecond,
		LateAfter: 25 * time.Millisecond, MaxOutstanding: 1, Drain: 5 * time.Second, TLS: tlsOff}
	soff := armSpec{Name: "tls-off", Kind: kindBinary, Gateway: gw(16, nil), Load: storm, Baseline: true}
	son := withArm(soff, "tls-require", func(a *armSpec) { a.Load.TLS, a.Baseline = tlsRequire, false })
	b4s := benchSpec{ID: "b4s", Question: "cost per reconnect of client TLS when 100 connections drop and reconnect together (closed loop)",
		Arms: []armSpec{soff, son, aa(soff)}, Settle: 2 * time.Second, ClosedLoop: true, Pilot: true}

	over := loadSpec{Profile: "fan-in", Conns: 512, Tenants: 4, Keys: benchKeys, ReadFrom: "bench_slow", RatePermille: 10_000, Duration: 45 * time.Second,
		LateAfter: 25 * time.Millisecond, MaxOutstanding: 64, DialAtOnce: 64, Drain: 5 * time.Second, TLS: tlsOff}
	b5 := benchSpec{ID: "b5", Question: "process levels and queue depth at ten times calibrated capacity, and goroutines after the load",
		Arms:   []armSpec{{Name: "overload", Kind: kindBinary, Gateway: gw(16, map[string]any{"coalesce": map[string]any{"mode": "off"}}), Load: over, Baseline: true}},
		Warmup: 5 * time.Second, Settle: 3 * time.Second, After: 15 * time.Second, Capacity: "calib-slow"}
	return []benchSpec{b1, b2h, b2z, b3, b4, b4s, b5}
}

type calibSpec struct {
	ID       string
	Load     loadSpec
	Gateway  map[string]any
	Start    int64
	Factor   int64
	Max      int64
	P99      time.Duration
	Step     time.Duration
	Pause    time.Duration
	MaxSteps int
}

func calibrations() []calibSpec {
	return []calibSpec{
		{ID: "calib", Load: loadSpec{Profile: "fan-in", Conns: 32, Tenants: 4, Keys: benchKeys, LateAfter: 25 * time.Millisecond, MaxOutstanding: 64,
			Drain: 2 * time.Second, TLS: tlsOff}, Gateway: gw(16, nil), Start: 500, Factor: 1250, Max: 60_000, P99: 200 * time.Millisecond,
			Step: 3 * time.Second, Pause: time.Second, MaxSteps: 24},
		{ID: "calib-slow", Load: loadSpec{Profile: "fan-in", Conns: 64, Tenants: 4, Keys: benchKeys, ReadFrom: "bench_slow", LateAfter: 25 * time.Millisecond,
			MaxOutstanding: 64, Drain: 2 * time.Second, TLS: tlsOff}, Gateway: gw(16, map[string]any{"coalesce": map[string]any{"mode": "off"}}),
			Start: 100, Factor: 1250, Max: 20_000, P99: 500 * time.Millisecond, Step: 3 * time.Second, Pause: time.Second, MaxSteps: 24},
	}
}

func (l loadSpec) rate(capacity int64) int64 {
	if l.Rate > 0 {
		return l.Rate
	}
	return max(1, capacity*l.RatePermille/1000)
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
