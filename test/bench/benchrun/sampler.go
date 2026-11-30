package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

type pgSample struct {
	at       time.Duration
	backends int64
}

type pgSampler struct {
	stopCh  chan struct{}
	wg      sync.WaitGroup
	mu      sync.Mutex
	peak    int64
	samples []pgSample
}

func startPGSampler(pg *pgEnv, base time.Time) *pgSampler {
	s := &pgSampler{stopCh: make(chan struct{}), peak: -1}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		c, err := pg.super()
		if err != nil {
			return
		}
		defer c.close()
		t := time.NewTicker(pgSamplePace)
		defer t.Stop()
		for {
			n, err := c.backends()
			if err == nil {
				s.mu.Lock()
				s.peak = max(s.peak, n)
				s.samples = append(s.samples, pgSample{at: time.Since(base), backends: n})
				s.mu.Unlock()
			}
			select {
			case <-s.stopCh:
				return
			case <-t.C:
			}
		}
	}()
	return s
}

func (s *pgSampler) stop() (int64, []pgSample) {
	close(s.stopCh)
	s.wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peak, s.samples
}

func writeSamples(path string, samples []pgSample) error {
	var b strings.Builder
	b.WriteString("t_ns,backends\n")
	for _, x := range samples {
		fmt.Fprintf(&b, "%d,%d\n", x.at.Nanoseconds(), x.backends)
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeDB(path string, rows [][2]string) error {
	var b strings.Builder
	b.WriteString("key,value\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "%s,%q\n", r[0], r[1])
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}
