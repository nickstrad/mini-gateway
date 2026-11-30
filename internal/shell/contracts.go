package shell

import (
	"strconv"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs/otlp"
	"github.com/nickstrad/mini-gateway/internal/proxy"
	"github.com/nickstrad/mini-gateway/internal/shell/otlphttp"
)

// CapacityRows returns the shell's bounded-resource rows appended to
// proxy.CapacityRows when generating docs/capacity-table.md.
func CapacityRows() []proxy.CapacityRow {
	return []proxy.CapacityRow{
		{Thing: "Engine mailbox", Protects: "proxy memory between socket goroutines and the engine", Capacity: strconv.Itoa(mailboxCap) + " events",
			Key: "(constant)", Full: "Readers and writers wait to post (back pressure)", Deadline: "-", Gauge: "engine.shell_mailbox_depth"},
		{Thing: "Unprocessed reads per connection", Protects: "proxy memory: a pause takes effect before the next read", Capacity: "1 read of " + strconv.Itoa(proxy.MaxRead) + " bytes",
			Key: "(constant)", Full: "The reader waits until the engine has taken the read", Deadline: "-", Gauge: "-"},
		{Thing: "Write queue per connection", Protects: "proxy memory if the engine's own bound were broken", Capacity: strconv.Itoa(writeQueueCap) + " bytes, " + strconv.Itoa(maxQueueItems) + " items",
			Key: "(constant)", Full: "Connection closed", Deadline: "timeouts.client_write per write", Gauge: "engine.shell_write_queue_overflows"},
		{Thing: "Live sockets", Protects: "file descriptors", Capacity: strconv.Itoa(maxLiveConns),
			Key: "(constant)", Full: "New sockets closed at once", Deadline: "-", Gauge: "engine.shell_accept_refused"},
		{Thing: "OTLP push queue", Protects: "proxy memory while the Collector is slow or down", Capacity: strconv.Itoa(otlp.QueueCap) + " snapshots and " + strconv.Itoa(otlp.MaxQueueBytes) + " encoded bytes",
			Key: "(constant)", Full: "The oldest waiting snapshot is dropped and counted (queue_full); the publish that dropped reports an export error", Deadline: "-", Gauge: "obs.otlp_queue_depth"},
		{Thing: "One OTLP payload", Protects: "proxy memory and the Collector's request limit", Capacity: strconv.Itoa(otlp.MaxPayloadBytes) + " bytes",
			Key: "(constant)", Full: "The snapshot is dropped unsent (too_large)", Deadline: "-", Gauge: "obs.otlp_snapshots_dropped"},
		{Thing: "OTLP answer body read", Protects: "proxy memory against a huge answer", Capacity: strconv.Itoa(otlphttp.MaxResponseBytes) + " bytes",
			Key: "(constant)", Full: "The rest is not read; the answer is counted as garbage", Deadline: "-", Gauge: "obs.otlp_responses_garbage"},
		{Thing: "OTLP retries", Protects: "the Collector against a retry storm", Capacity: strconv.Itoa(otlp.RetryBurst) + " banked, one more per obs.otlp.interval",
			Key: "(constant)", Full: "The retry waits for a token or is superseded by the next snapshot", Deadline: "-", Gauge: "obs.otlp_retries"},
	}
}

// TimeoutRows returns the OTLP push, backoff, and shutdown wait rows appended
// to proxy.TimeoutRows when generating docs/timeout-budget.md.
func TimeoutRows() []proxy.TimeoutRow {
	iv := 10 * time.Second
	return []proxy.TimeoutRow{
		{Wait: "One OTLP push: connect, request body, answer headers and answer body together", Where: "OTLP runner (request context)", Key: "obs.otlp.interval / 2, at most 5s",
			Value: otlp.PushTimeout(iv), Ends: "The push ends as deadline, counted; the next push is due on schedule"},
		{Wait: "Backoff before an OTLP retry (doubling from 250ms, jittered by instance)", Where: "OTLP core", Key: "obs.otlp.interval / 2, at most 5s",
			Value: time.Duration(otlp.Backoff(int64(otlp.PushTimeout(iv)), 99)), Ends: "The retry, or the next due snapshot supersedes it"},
		{Wait: "Final OTLP push: at most " + otlp.FinalPushBound.String() + " after the final publish; a second signal ends it at once", Where: "shell shutdown, after the final publish", Key: "(constant)",
			Value: otlp.FinalPushBound, Ends: "Anything still unsent is dropped and counted (closed)"},
	}
}
