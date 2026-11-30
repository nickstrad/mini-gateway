package main

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	clockTicks     = 100
	milliPerCore   = 1000
	usecPerMilli   = 1000
	sampleEvery    = time.Second
	ringSamples    = 600
	procStatFields = 8
)

type cpuSample struct {
	at        time.Time
	busyMc    int64
	ownMc     int64
	foreignMc int64
	stealMc   int64
}

type tracked struct {
	pid   int
	last  int64
	final int64
	done  bool
}

type cpuSampler struct {
	mu       sync.Mutex
	cgroup   string
	procs    map[string]*tracked
	ring     []cpuSample
	run      []cpuSample
	stop     chan struct{}
	wg       sync.WaitGroup
	prevAt   time.Time
	prevBusy int64
	prevStl  int64
	prevOwn  int64
	retired  int64
}

func newSampler(cgroup string) *cpuSampler {
	s := &cpuSampler{cgroup: cgroup, procs: map[string]*tracked{}, stop: make(chan struct{})}
	s.procs["driver"] = &tracked{pid: os.Getpid()}
	s.prevAt = time.Now()
	s.prevBusy, s.prevStl = hostBusyMs()
	s.prevOwn = s.ownMs()
	s.wg.Add(1)
	go s.loop()
	return s
}

func (s *cpuSampler) close() {
	close(s.stop)
	s.wg.Wait()
}

func (s *cpuSampler) loop() {
	defer s.wg.Done()
	t := time.NewTicker(sampleEvery)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.sample()
		}
	}
}

func (s *cpuSampler) track(name string, pid int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Fold any prior process under the same role name into retired so ownMs stays
	// monotonic when a new gateway or loadgen starts in the next run.
	if old, ok := s.procs[name]; ok {
		s.retired += old.cpu()
	}
	s.procs[name] = &tracked{pid: pid, last: procCPUMs(pid)}
}

func (s *cpuSampler) exited(name string, totalMs int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.procs[name]; ok {
		p.final, p.done = max(totalMs, p.last), true
	}
}

func (p *tracked) cpu() int64 {
	if p.done {
		return p.final
	}
	return p.last
}

func (s *cpuSampler) ownMs() int64 {
	own := s.retired
	for _, p := range s.procs {
		if !p.done {
			if v := procCPUMs(p.pid); v > 0 {
				p.last = v
			}
		}
		own += p.cpu()
	}
	return own + cgroupCPUMs(s.cgroup)
}

func (s *cpuSampler) sample() {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	busy, steal := hostBusyMs()
	own := s.ownMs()
	elapsed := now.Sub(s.prevAt).Milliseconds()
	if elapsed <= 0 {
		return
	}
	perSec := func(d int64) int64 { return d * milliPerCore / elapsed }
	smp := cpuSample{at: now, busyMc: perSec(busy - s.prevBusy), ownMc: perSec(own - s.prevOwn), stealMc: perSec(steal - s.prevStl)}
	smp.foreignMc = max(smp.busyMc-smp.ownMc, 0)
	s.prevAt, s.prevBusy, s.prevStl, s.prevOwn = now, busy, steal, own
	s.ring = append(s.ring, smp)
	if len(s.ring) > ringSamples {
		s.ring = s.ring[len(s.ring)-ringSamples:]
	}
	if s.run != nil {
		s.run = append(s.run, smp)
	}
	for name, p := range s.procs {
		if p.done && name != "driver" {
			delete(s.procs, name)
			s.retired += p.final
		}
	}
}

func (s *cpuSampler) recent(n int) (int64, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.ring) < n {
		return 0, len(s.ring)
	}
	var sum int64
	for _, x := range s.ring[len(s.ring)-n:] {
		sum += x.foreignMc
	}
	return sum / int64(n), n
}

func (s *cpuSampler) beginRun() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.run = []cpuSample{}
}

func (s *cpuSampler) endRun() []cpuSample {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.run
	s.run = nil
	return out
}

func hostBusyMs() (int64, int64) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return 0, 0
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < procStatFields+1 || fields[0] != "cpu" {
		return 0, 0
	}
	v := func(i int) int64 {
		n, _ := strconv.ParseInt(fields[i], 10, 64)
		return n
	}
	// Count only user + nice + system ticks; irq and softirq are omitted because
	// softirq from the benchmark's own loopback/bridge traffic cannot be attributed per process.
	busy := v(1) + v(2) + v(3)
	return busy * milliPerCore / clockTicks, v(8) * milliPerCore / clockTicks
}

func procCPUMs(pid int) int64 {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 15 {
		return 0
	}
	ut, _ := strconv.ParseInt(f[11], 10, 64)
	st, _ := strconv.ParseInt(f[12], 10, 64)
	return (ut + st) * milliPerCore / clockTicks
}

func cgroupCPUMs(path string) int64 {
	if path == "" {
		return 0
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "usage_usec "); ok {
			n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
			return n / usecPerMilli
		}
	}
	return 0
}

func loadavg() string {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return ""
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return ""
	}
	return strings.Join(f[:3], " ")
}

func writeCPU(path string, base time.Time, samples []cpuSample) error {
	var b strings.Builder
	b.WriteString("t_ns,busy_mc,own_mc,foreign_mc,steal_mc\n")
	for _, x := range samples {
		fmt.Fprintf(&b, "%d,%d,%d,%d,%d\n", x.at.Sub(base).Nanoseconds(), x.busyMc, x.ownMc, x.foreignMc, x.stealMc)
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}
