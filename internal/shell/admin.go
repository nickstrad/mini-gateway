package shell

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/csvflush"
	"github.com/nickstrad/mini-gateway/internal/obs/jsonstats"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
	"github.com/nickstrad/mini-gateway/internal/shell/otlphttp"
	"github.com/nickstrad/mini-gateway/internal/shell/procsrc"
)

const (
	// CheckListener is the health check name reporting client listener availability.
	CheckListener = "listener"
	// PromContentType is the Content-Type header served by /metrics.
	PromContentType    = "text/plain; version=0.0.4"
	jsonContentType    = "application/json"
	notPublishedYet    = "nothing published yet"
	listenerUpReason   = "accepting clients"
	listenerDownReason = "the client listener is down"
)

func (s *Shell) wireObs() error {
	o := s.cfg.Obs
	s.collector = obs.NewCollector(obs.Config{Instance: o.Instance, Build: o.Build, ConfigFingerprint: o.ConfigFingerprint, Detail: o.Detail})
	if s.cfg.Sources != nil {
		if err := s.cfg.Sources(s.collector, s.Snapshot); err != nil {
			return err
		}
	}
	if err := s.collector.Register(procsrc.Source(procsrc.New().Snapshot)); err != nil {
		return err
	}
	if err := s.health.Add(obs.CollectorRule()); err != nil {
		return err
	}
	for _, r := range s.cfg.HealthRules {
		if err := s.health.Add(r); err != nil {
			return errors.Join(err, errors.New("shell: health rule "+strconv.Quote(r.Name)))
		}
	}
	s.json = jsonstats.New(nil)
	// Share one promtext.Config between both adapters so tenant folding and
	// histogram bounds match across Prometheus scrape and OTLP push routes.
	labels := promtext.Config{}
	s.prom = promtext.New(s.collector.Registry(), nil, labels)
	adapters := []obs.Adapter{s.json, s.prom}
	if o.CSVDir != "" {
		w, err := csvflush.New(csvflush.Config{Dir: o.CSVDir, MaxBytes: o.CSVMaxBytes, Async: true,
			Clock: func() int64 { return time.Now().UnixNano() },
			Run: csvflush.RunInfo{RunID: runID(o, s.base), Scenario: scenarioOf(o), Tier: csvflush.TierReal,
				Instances: 1, Build: o.Build, ConfigFingerprint: o.ConfigFingerprint}})
		if err != nil {
			return err
		}
		s.csv = w
		adapters = append(adapters, w)
	}
	if o.OTLPEndpoint != "" {
		base := s.base
		x, err := otlphttp.New(otlphttp.Config{Endpoint: o.OTLPEndpoint, Interval: o.OTLPInterval, Instance: o.Instance,
			Registry: s.collector.Registry(), Prom: labels, StartUnixNano: base.UnixNano(),
			Clock: func() int64 { return int64(time.Since(base)) }, Transport: o.OTLPTransport})
		if err != nil {
			return errors.Join(err, s.closeObs())
		}
		s.otlp = x
		adapters = append(adapters, s.otlpAdapter(x, o))
	}
	for _, a := range adapters {
		if err := s.collector.Attach(a); err != nil {
			return errors.Join(err, s.closeObs())
		}
	}
	return nil
}

// CSVRunDir returns the active CSV run directory, or "" if CSV flushing is off.
func (s *Shell) CSVRunDir() string {
	if s.csv == nil {
		return ""
	}
	return s.csv.RunDir()
}

func (s *Shell) closeObs() error {
	var errs []error
	// Close CSV before OTLP so the final CSV flush finishes even if a second
	// signal aborts the final OTLP push.
	if s.csv != nil {
		errs = append(errs, s.csv.Close())
	}
	if s.otlp != nil {
		stop := s.closeStop
		if stop == nil {
			stop = context.Background()
		}
		errs = append(errs, s.otlp.Close(stop))
	}
	return errors.Join(errs...)
}

func (s *Shell) publish() {
	_, _ = s.collector.Publish()
	s.pub.Store(&published{seq: s.collector.Seq(), health: s.collector.Health(&s.health), stats: bytes.Clone(s.json.Last()),
		metrics: bytes.Clone(s.prom.Last())})
}

// Health combines the last published collector health snapshot with the live
// listener status without touching the engine goroutine (decision D12).
func (s *Shell) Health() obs.Health {
	var h obs.Health
	if p := s.pub.Load(); p != nil {
		h.State = p.health.State
		h.Checks = append(h.Checks, p.health.Checks...)
	} else {
		h.State = obs.StateDegraded
		h.Checks = append(h.Checks, obs.CheckResult{Name: obs.CheckCollector, State: obs.StateDegraded, Reason: notPublishedYet})
	}
	l := s.listenerCheck()
	h.Checks = append(h.Checks, l)
	h.State = max(h.State, l.State)
	return h
}

func (s *Shell) startAdmin() {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.serveHealth)
	mux.HandleFunc("/stats", s.serveStats)
	mux.HandleFunc("/metrics", s.serveMetrics)
	s.admin = &http.Server{Handler: mux, ReadHeaderTimeout: adminHeaderTimeout, WriteTimeout: adminWriteTimeout,
		IdleTimeout: adminIdleTimeout, MaxHeaderBytes: adminMaxHeaderBytes, ErrorLog: log.New(io.Discard, "", 0)}
	srv, ln := s.admin, s.cfg.AdminListener
	s.spawn(func() { _ = srv.Serve(ln) }, nil)
}

func (s *Shell) stopAdmin(stop context.Context) {
	if s.admin == nil {
		if s.cfg.AdminListener != nil {
			_ = s.cfg.AdminListener.Close()
		}
		return
	}
	// Derive from stop so a second signal interrupts graceful HTTP shutdown
	// and falls back to immediate Close instead of waiting out adminShutdownTimeout.
	ctx, cancel := context.WithTimeout(stop, adminShutdownTimeout)
	defer cancel()
	if err := s.admin.Shutdown(ctx); err != nil {
		_ = s.admin.Close()
	}
}

func (s *Shell) admitRequest(w http.ResponseWriter, r *http.Request) bool {
	s.stats.adminRequests.Add(1)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}

func (s *Shell) serveHealth(w http.ResponseWriter, r *http.Request) {
	if !s.admitRequest(w, r) {
		return
	}
	h := s.Health()
	code := http.StatusOK
	if h.State == obs.StateFailed {
		code = http.StatusServiceUnavailable
	}
	reply(w, code, jsonContentType, h.AppendJSON(nil))
}

func (s *Shell) serveStats(w http.ResponseWriter, r *http.Request) {
	if !s.admitRequest(w, r) {
		return
	}
	p := s.pub.Load()
	if p == nil || p.stats == nil {
		http.Error(w, notPublishedYet, http.StatusServiceUnavailable)
		return
	}
	reply(w, http.StatusOK, jsonContentType, p.stats)
}

func (s *Shell) serveMetrics(w http.ResponseWriter, r *http.Request) {
	if !s.admitRequest(w, r) {
		return
	}
	p := s.pub.Load()
	if p == nil || p.metrics == nil {
		http.Error(w, notPublishedYet, http.StatusServiceUnavailable)
		return
	}
	reply(w, http.StatusOK, PromContentType, p.metrics)
}

func reply(w http.ResponseWriter, code int, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(code)
	_, _ = w.Write(body)
}

func scenarioOf(o ObsConfig) string {
	if o.CSVScenario != "" {
		return o.CSVScenario
	}
	return "real"
}

func runID(o ObsConfig, base time.Time) string {
	return scenarioOf(o) + "/" + o.Instance + "/" + strconv.FormatInt(base.UnixNano(), 10)
}

var plantOTLPSyncSend bool

func (s *Shell) otlpAdapter(x *otlphttp.Exporter, o ObsConfig) obs.Adapter {
	if !plantOTLPSyncSend {
		return x
	}
	rt := o.OTLPTransport
	if rt == nil {
		rt = http.DefaultTransport
	}
	return syncSendOTLP{Exporter: x, rt: rt, url: o.OTLPEndpoint, stop: s.stop}
}

type syncSendOTLP struct {
	*otlphttp.Exporter
	rt   http.RoundTripper
	url  string
	stop <-chan struct{}
}

func (a syncSendOTLP) Export(snap obs.InstanceSnapshot) error {
	err := a.Exporter.Export(snap)
	req, rerr := http.NewRequestWithContext(stopContext{Context: context.Background(), done: a.stop}, http.MethodPost, a.url, http.NoBody)
	if rerr != nil {
		return errors.Join(err, rerr)
	}
	resp, rerr := a.rt.RoundTrip(req)
	if rerr == nil {
		_ = resp.Body.Close()
	}
	return err
}

type stopContext struct {
	context.Context
	done <-chan struct{}
}

func (c stopContext) Done() <-chan struct{} { return c.done }

func (c stopContext) Err() error {
	select {
	case <-c.done:
		return context.Canceled
	default:
		return nil
	}
}
