package otlphttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
)

const (
	ContentType      = "application/json"
	MaxResponseBytes = 64 << 10
	CloseSlack       = 500 * time.Millisecond
	dialTimeout      = otlp.MaxPushTimeout
	wakeCap          = 1
	signalCap        = 1
)

var (
	ErrConfig = errors.New("otlphttp: bad configuration")
	ErrStuck  = errors.New("otlphttp: the push goroutine did not stop")
)

type Config struct {
	Endpoint      string
	Interval      time.Duration
	Instance      string
	Registry      *obs.Registry
	Prom          promtext.Config
	StartUnixNano int64
	Clock         func() int64
	Transport     http.RoundTripper
}

type Exporter struct {
	mu       sync.Mutex
	core     *otlp.Core
	endpoint string
	clock    func() int64
	client   *http.Client
	wake     chan struct{}
	closing  chan struct{}
	done     chan struct{}
	launched atomic.Bool
	runCtx   context.Context
	abort    context.CancelFunc
	once     sync.Once
}

func New(cfg Config) (*Exporter, error) {
	if cfg.Endpoint == "" {
		return nil, fmt.Errorf("%w: no endpoint", ErrConfig)
	}
	if cfg.Clock == nil {
		base := time.Now()
		cfg.Clock = func() int64 { return int64(time.Since(base)) }
	}
	core, err := otlp.New(otlp.Config{Registry: cfg.Registry, Prom: cfg.Prom, Interval: cfg.Interval, Instance: cfg.Instance,
		StartUnixNano: cfg.StartUnixNano, Clock: cfg.Clock})
	if err != nil {
		return nil, err
	}
	rt := cfg.Transport
	if rt == nil {
		rt = newTransport()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Exporter{core: core, endpoint: cfg.Endpoint, clock: cfg.Clock, client: &http.Client{Transport: rt, CheckRedirect: noRedirect},
		wake: make(chan struct{}, wakeCap), closing: make(chan struct{}, signalCap), done: make(chan struct{}, signalCap), runCtx: ctx, abort: cancel}, nil
}

func newTransport() *http.Transport {
	d := &net.Dialer{Timeout: dialTimeout}
	return &http.Transport{DialContext: d.DialContext, MaxIdleConns: 1, MaxIdleConnsPerHost: 1, MaxConnsPerHost: 1,
		IdleConnTimeout: 90 * time.Second, DisableCompression: true, ForceAttemptHTTP2: false}
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (e *Exporter) Name() string { return otlp.AdapterName }

type plants struct {
	syncSend    bool
	wholeBody   bool
	connectOnly bool
	ignoreStop  bool
	keepRunning bool
	noBackstop  bool
}

var plant plants

func (e *Exporter) Export(s obs.InstanceSnapshot) error {
	e.mu.Lock()
	err := e.core.Export(s)
	if plant.syncSend {
		e.pushInline()
	}
	e.mu.Unlock()
	e.signal()
	return err
}

func (e *Exporter) pushInline() {
	for {
		act := e.core.Next(e.clock())
		switch act.Kind {
		case otlp.ActEncode:
			e.core.Encoded(act.ID, act.Job.Encode())
		case otlp.ActSend:
			r := e.push(act)
			_ = e.core.Done(act.ID, e.clock(), r)
		default:
			return
		}
	}
}

func (e *Exporter) PushNext() {
	e.mu.Lock()
	e.core.PushNext()
	e.mu.Unlock()
}

func (e *Exporter) PushStats() obs.PushStats {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.core.PushStats()
}

func (e *Exporter) signal() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *Exporter) Start(spawn func(func())) {
	if e.launched.Swap(true) {
		return
	}
	spawn(e.run)
}

func (e *Exporter) Close(stop context.Context) error {
	if plant.keepRunning {
		return nil
	}
	if stop == nil {
		stop = context.Background()
	}
	stopped := stop.Err() != nil && !plant.ignoreStop
	e.once.Do(func() {
		e.mu.Lock()
		e.core.Close(e.clock())
		if stopped {
			e.core.Abort(e.clock())
			e.abort()
		}
		e.mu.Unlock()
		close(e.closing)
	})
	if !e.launched.Load() {
		e.abortNow()
		return nil
	}
	stopC := stop.Done()
	if plant.ignoreStop {
		stopC = nil
	} else if stop.Err() != nil {
		e.abortNow()
	}
	backstop := time.NewTimer(otlp.FinalPushBound)
	defer backstop.Stop()
	backstopC := backstop.C
	if plant.noBackstop {
		backstopC = nil
	}
	select {
	case <-e.done:
		return nil
	case <-stopC:
	case <-backstopC:
	}
	e.abortNow()
	last := time.NewTimer(CloseSlack)
	defer last.Stop()
	select {
	case <-e.done:
	case <-last.C:
		return ErrStuck
	}
	return nil
}

func (e *Exporter) abortNow() {
	e.mu.Lock()
	e.core.Abort(e.clock())
	e.mu.Unlock()
	e.abort()
	e.signal()
}

func (e *Exporter) run() {
	defer close(e.done)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()
	closing := e.closing
	for {
		e.mu.Lock()
		act := e.core.Next(e.clock())
		e.mu.Unlock()
		switch act.Kind {
		case otlp.ActExit:
			return
		case otlp.ActEncode:
			payload := act.Job.Encode()
			e.mu.Lock()
			e.core.Encoded(act.ID, payload)
			e.mu.Unlock()
		case otlp.ActSend:
			r := e.push(act)
			e.mu.Lock()
			_ = e.core.Done(act.ID, e.clock(), r)
			e.mu.Unlock()
		case otlp.ActWait:
			timer.Reset(time.Duration(max(act.Until-e.clock(), 0)))
			e.wait(timer.C, &closing)
			timer.Stop()
		default:
			e.wait(nil, &closing)
		}
	}
}

func (e *Exporter) wait(timer <-chan time.Time, closing *chan struct{}) {
	select {
	case <-e.wake:
	case <-timer:
	case <-*closing:
		*closing = nil
	case <-e.runCtx.Done():
	}
}

func (e *Exporter) push(act otlp.Action) otlp.Result {
	ctx, cancel := e.requestContext(act.Deadline)
	defer cancel()
	return e.exchange(ctx, act.Payload)
}

func (e *Exporter) requestContext(deadline int64) (context.Context, context.CancelFunc) {
	if plant.connectOnly {
		return context.WithCancel(e.runCtx)
	}
	return context.WithTimeout(e.runCtx, time.Duration(max(deadline-e.clock(), 0)))
}

func (e *Exporter) exchange(ctx context.Context, payload []byte) otlp.Result {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(payload))
	if err != nil {
		return otlp.Result{Outcome: otlp.Transport}
	}
	req.Header.Set("Content-Type", ContentType)
	resp, err := e.client.Do(req)
	if err != nil {
		return failure(ctx)
	}
	defer resp.Body.Close()
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, readLimit()))
	if rerr != nil && ctx.Err() != nil {
		return otlp.Result{Outcome: otlp.Timeout}
	}
	if resp.StatusCode != http.StatusOK {
		return otlp.Result{Outcome: otlp.Status, Code: resp.StatusCode, RetryAfter: RetryAfter(resp.Header.Get("Retry-After"))}
	}
	rejected, garbage := ParseAnswer(body, rerr == nil && len(body) <= MaxResponseBytes)
	return otlp.Result{Outcome: otlp.Delivered, PointsRejected: rejected, Garbage: garbage}
}

func readLimit() int64 {
	if plant.wholeBody {
		return 1 << 40
	}
	return MaxResponseBytes + 1
}

func failure(ctx context.Context) otlp.Result {
	if ctx.Err() != nil {
		return otlp.Result{Outcome: otlp.Timeout}
	}
	return otlp.Result{Outcome: otlp.Transport}
}

func RetryAfter(v string) time.Duration {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return time.Duration(min(n, int64(time.Hour/time.Second))) * time.Second
}

type answer struct {
	PartialSuccess *struct {
		RejectedDataPoints json.RawMessage `json:"rejectedDataPoints"`
	} `json:"partialSuccess"`
}

func ParseAnswer(body []byte, complete bool) (int64, bool) {
	if !complete {
		return 0, true
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return 0, false
	}
	if trimmed[0] != '{' {
		return 0, true
	}
	var a answer
	if err := json.Unmarshal(body, &a); err != nil {
		return 0, true
	}
	if a.PartialSuccess == nil || len(a.PartialSuccess.RejectedDataPoints) == 0 || string(a.PartialSuccess.RejectedDataPoints) == "null" {
		return 0, false
	}
	raw := bytes.Trim(a.PartialSuccess.RejectedDataPoints, `"`)
	n, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil || n < 0 {
		return 0, true
	}
	return n, false
}
