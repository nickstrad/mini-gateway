package adv_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
	"github.com/nickstrad/mini-gateway/internal/shell/otlphttp"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type blockedBody struct{ ctx context.Context }

func (b blockedBody) Read([]byte) (int, error) { <-b.ctx.Done(); return 0, b.ctx.Err() }
func (b blockedBody) Close() error             { return nil }
func runner(t *testing.T, rt http.RoundTripper) *otlphttp.Exporter {
	t.Helper()
	replay(t)
	e, err := otlphttp.New(otlphttp.Config{Endpoint: "http://fake.invalid/v1/metrics", Interval: 10 * time.Second, Registry: registry(t), Instance: "adv", Transport: rt})
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func hanging(mode int, count *atomic.Int64) roundTrip {
	return func(r *http.Request) (*http.Response, error) {
		count.Add(1)
		switch mode {
		case 0:
			<-r.Context().Done()
			return nil, r.Context().Err()
		case 1:
			var b [1]byte
			_, _ = r.Body.Read(b[:])
			<-r.Context().Done()
			return nil, r.Context().Err()
		default:
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: blockedBody{r.Context()}}, nil
		}
	}
}
func nonblocking(t *testing.T, mode int) {
	synctest.Test(t, func(t *testing.T) {
		var count atomic.Int64
		e := runner(t, hanging(mode, &count))
		if mode != 0 {
			e.Start(func(f func()) { go f() })
		}
		_ = e.Export(snap(1))
		synctest.Wait()
		start := time.Now()
		for i := 2; i < 1000; i++ {
			e.PushNext()
			_ = e.Export(snap(int64(i)))
		}
		if !time.Now().Equal(start) {
			t.Fatalf("Export advanced virtual time %v", time.Since(start))
		}
		if e.PushStats().QueueDepth > 4 {
			t.Fatal("unbounded queue")
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := e.Close(ctx); err != nil {
			t.Fatal(err)
		}
	})
}
func TestAdv_A1_RunnerNeverStarted(t *testing.T)               { nonblocking(t, 0) }
func TestAdv_A1_RequestReaderStalledDuringFlood(t *testing.T)  { nonblocking(t, 1) }
func TestAdv_A1_ResponseReaderStalledDuringFlood(t *testing.T) { nonblocking(t, 2) }
func bodyDeadline(t *testing.T, mode int) {
	synctest.Test(t, func(t *testing.T) {
		var count atomic.Int64
		e := runner(t, hanging(mode, &count))
		e.Start(func(f func()) { go f() })
		_ = e.Export(snap(1))
		synctest.Wait()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		s := e.PushStats()
		if s.Failures[obs.FailDeadline] != 1 || s.InFlight != 0 {
			t.Fatalf("body wait escaped deadline: %+v", s)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := e.Close(ctx); err != nil {
			t.Fatal(err)
		}
	})
}
func TestAdv_A6_NoResponseHeaders(t *testing.T)          { bodyDeadline(t, 0) }
func TestAdv_A6_OnlyOneRequestByteRead(t *testing.T)     { bodyDeadline(t, 1) }
func TestAdv_A6_HeadersWithoutResponseBody(t *testing.T) { bodyDeadline(t, 2) }
func shutdown(t *testing.T, mode int, interrupt bool) {
	synctest.Test(t, func(t *testing.T) {
		var count atomic.Int64
		e := runner(t, hanging(mode, &count))
		e.Start(func(f func()) { go f() })
		_ = e.Export(snap(1))
		synctest.Wait()
		e.PushNext()
		_ = e.Export(snap(2))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan error, 1)
		start := time.Now()
		go func() { done <- e.Close(ctx) }()
		synctest.Wait()
		if interrupt {
			time.Sleep(137 * time.Millisecond)
			cancel()
			synctest.Wait()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(time.Nanosecond):
				t.Fatal("close did not finish at cancellation instant")
			}
			if elapsed := time.Since(start); elapsed != 137*time.Millisecond {
				t.Fatalf("cancel added %v", elapsed-137*time.Millisecond)
			}
		} else {
			time.Sleep(otlp.FinalPushBound)
			synctest.Wait()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			default:
				t.Fatal("final push exceeded bound")
			}
		}
		before := count.Load()
		time.Sleep(100 * time.Second)
		synctest.Wait()
		if count.Load() != before {
			t.Fatalf("requests after close %d -> %d", before, count.Load())
		}
		if e.PushStats().QueueDepth != 0 || e.PushStats().InFlight != 0 {
			t.Fatalf("not quiescent %+v", e.PushStats())
		}
	})
}
func TestAdv_E1_CloseDuringConnect(t *testing.T)   { shutdown(t, 0, false) }
func TestAdv_E1_CloseDuringUpload(t *testing.T)    { shutdown(t, 1, false) }
func TestAdv_E1_CloseDuringDownload(t *testing.T)  { shutdown(t, 2, false) }
func TestAdv_E2_CancelDuringConnect(t *testing.T)  { shutdown(t, 0, true) }
func TestAdv_E2_CancelDuringUpload(t *testing.T)   { shutdown(t, 1, true) }
func TestAdv_E2_CancelDuringDownload(t *testing.T) { shutdown(t, 2, true) }
func closedReuse(t *testing.T, mode int) {
	synctest.Test(t, func(t *testing.T) {
		var count atomic.Int64
		e := runner(t, roundTrip(func(r *http.Request) (*http.Response, error) {
			count.Add(1)
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
		}))
		if mode != 0 {
			e.Start(func(f func()) { go f() })
		}
		_ = e.Export(snap(1))
		if err := e.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		before := count.Load()
		if mode == 0 {
			e.Start(func(f func()) { go f() })
		}
		for i := 0; i < 3; i++ {
			if mode == 2 {
				e.Start(func(f func()) { go f() })
				synctest.Wait()
			}
			e.PushNext()
			if e.Export(snap(10)) == nil {
				t.Fatal("export accepted after close")
			}
			if err := e.Close(context.Background()); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(100 * time.Second)
		synctest.Wait()
		if count.Load() != before {
			t.Fatal("request after close")
		}
	})
}
func TestAdv_E3_CloseBeforeStartThenStart(t *testing.T) { closedReuse(t, 0) }
func TestAdv_E3_ForcePushAfterClose(t *testing.T)       { closedReuse(t, 1) }
func TestAdv_E3_RepeatedCloseAndExport(t *testing.T)    { closedReuse(t, 2) }
func finalOrder(t *testing.T, mode int) {
	var n int64
	c := core(t, &n, 10*time.Second)
	_ = c.Export(snap(1))
	a := next(t, c, n)
	switch mode {
	case 0:
		finish(t, c, a, n, otlp.Result{Outcome: otlp.Delivered})
	case 1:
		finish(t, c, a, n, otlp.Result{Outcome: otlp.Transport})
	}
	for i := 2; i <= 9; i++ {
		c.PushNext()
		_ = c.Export(snap(int64(i)))
	}
	c.Close(n)
	if mode == 2 {
		finish(t, c, a, n, otlp.Result{Outcome: otlp.Delivered})
	}
	a = next(t, c, n)
	if a.Kind == otlp.ActWait {
		n = a.Until
		a = next(t, c, n)
	}
	if a.Kind != otlp.ActSend || a.Seq != 9 {
		t.Fatalf("final push %+v, expected seq9", a)
	}
	finish(t, c, a, n, otlp.Result{Outcome: otlp.Delivered})
	if a = next(t, c, n); a.Kind != otlp.ActExit {
		t.Fatalf("after final got %+v", a)
	}
}
func TestAdv_E4_FinalAfterQueueOverflow(t *testing.T)     { finalOrder(t, 0) }
func TestAdv_E4_FinalSupersedesBackoff(t *testing.T)      { finalOrder(t, 1) }
func TestAdv_E4_FinalBehindSuccessfulFlight(t *testing.T) { finalOrder(t, 2) }
func allocationAttack(t *testing.T, mode int) {
	var n int64
	replay(t)
	r, s := catalogSnapshot(t, 0)
	originalPoints := append([]obs.Point(nil), s.Points...)
	originalHists := append([]obs.HistPoint(nil), s.Hists...)
	for i := 1; i < 40; i++ {
		tenant := fmt.Sprintf("tenant-%02d", i)
		for _, p := range originalPoints {
			if p.Labels.Tenant != "" {
				p.Labels.Tenant = tenant
				s.Points = append(s.Points, p)
			}
		}
		for _, h := range originalHists {
			if h.Labels.Tenant != "" {
				h.Labels.Tenant = tenant
				s.Hists = append(s.Hists, h)
			}
		}
	}
	s.Sort()
	makeCore := func() *otlp.Core {
		c, e := otlp.New(otlp.Config{Registry: r, Interval: time.Hour, Clock: func() int64 { return n }})
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	c := makeCore()
	f := promtext.NewFolder(r, promtext.Config{})
	_ = c.Export(s)
	base := testing.AllocsPerRun(10, func() { f.Update(s) })
	clone := testing.AllocsPerRun(10, func() { _ = s.Clone() })
	var a float64
	switch mode {
	case 0:
		a = testing.AllocsPerRun(10, func() { _ = c.Export(s) })
		if a > base {
			t.Fatalf("not due allocations %.0f > update %.0f", a, base)
		}
	case 1:
		c2 := makeCore()
		a = testing.AllocsPerRun(10, func() { c2.PushNext(); _ = c2.Export(s) })
		if a > base+clone+8 {
			t.Fatalf("due offer allocations %.0f > %.0f", a, base+clone+8)
		}
	case 2:
		c.Close(n)
		a = testing.AllocsPerRun(10, func() { _ = c.Export(s) })
		if a != 0 {
			t.Fatalf("closed Export allocated %.0f", a)
		}
	}
	p := promtext.New(r, nil, promtext.Config{})
	begin := time.Now()
	_ = p.Export(s)
	pt := time.Since(begin)
	begin = time.Now()
	_ = c.Export(s)
	t.Logf("full catalog points=%d histograms=%d Export=%v promtext=%v (informational)", len(s.Points), len(s.Hists), time.Since(begin), pt)
	t.Logf("allocations=%.0f slot=%.0f clone=%.0f", a, base, clone)
}
func TestAdv_A10_NotDueManyTenantStrings(t *testing.T)    { allocationAttack(t, 0) }
func TestAdv_A10_DueOnSaturatedQueue(t *testing.T)        { allocationAttack(t, 1) }
func TestAdv_A10_ClosedExporterConstantWork(t *testing.T) { allocationAttack(t, 2) }
