package e2e

import (
	"fmt"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/shell/procsrc"
)

type ProcessLevel struct {
	Goroutines int64
	HeapInuse  int64
	OpenFDs    int64
}

type LevelTolerance struct {
	Goroutines int64
	HeapInuse  int64
	OpenFDs    int64
}

func ProcessLevelOf(s obs.InstanceSnapshot) ProcessLevel {
	v := func(m string) int64 { return s.Value(obs.ComponentProcess, m, obs.Labels{}) }
	return ProcessLevel{Goroutines: v(procsrc.MetricGoroutines), HeapInuse: v(procsrc.MetricHeapInuse), OpenFDs: v(procsrc.MetricOpenFDs)}
}

func (p ProcessLevel) String() string {
	return fmt.Sprintf("goroutines %d, heap in use %d B, open fds %d", p.Goroutines, p.HeapInuse, p.OpenFDs)
}

func LevelOff(points [3]ProcessLevel, tol LevelTolerance) []string {
	type gauge struct {
		name    string
		a, b, c int64
		tol     int64
	}
	gs := []gauge{
		{"goroutines", points[0].Goroutines, points[1].Goroutines, points[2].Goroutines, tol.Goroutines},
		{"heap_inuse_bytes", points[0].HeapInuse, points[1].HeapInuse, points[2].HeapInuse, tol.HeapInuse},
		{"open_fds", points[0].OpenFDs, points[1].OpenFDs, points[2].OpenFDs, tol.OpenFDs},
	}
	var out []string
	for _, g := range gs {
		if d := g.c - g.b; d > g.tol || -d > g.tol {
			out = append(out, fmt.Sprintf("%s: %d, %d, %d at the three points; the last step %d is beyond the tolerance %d", g.name, g.a, g.b, g.c, d, g.tol))
			continue
		}
		if g.c > g.a+g.tol && g.c > g.b && g.b > g.a {
			out = append(out, fmt.Sprintf("%s keeps growing: %d, %d, %d (tolerance %d)", g.name, g.a, g.b, g.c, g.tol))
		}
	}
	return out
}
