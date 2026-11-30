package otlp

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/promtext"
)

const (
	AdapterName     = "otlp"
	ServiceName     = "mini-gateway"
	ScopeName       = "mini-gateway"
	QueueCap        = 4
	MaxQueueBytes   = 4 << 20
	MaxPayloadBytes = MaxQueueBytes
	MaxPushTimeout  = 5 * time.Second
	RetryBurst      = 2
	BackoffBase     = 250 * time.Millisecond
	MaxBackoff      = 5 * time.Second
	FinalPushBound  = 2 * time.Second
)

var (
	ErrClosed   = errors.New("otlp: adapter closed")
	ErrDropped  = errors.New("otlp: snapshot dropped")
	ErrConfig   = errors.New("otlp: bad configuration")
	errUnsentID = errors.New("otlp: no such push")
)

type plants struct {
	unboundedQueue bool
	noBudget       bool
	noJitter       bool
	retryAll       bool
	requeueLast    bool
	foldAtPush     bool
	bucketShift    bool
	noByteCap      bool
	staleSend      bool
}

var (
	plant      plants
	payloadCap int64 = MaxPayloadBytes
	queueCap   int64 = MaxQueueBytes
)

type Config struct {
	Registry      *obs.Registry
	Prom          promtext.Config
	Interval      time.Duration
	Instance      string
	StartUnixNano int64
	Clock         func() int64
}

type ActionKind uint8

const (
	ActIdle ActionKind = iota
	ActWait
	ActEncode
	ActSend
	ActExit
)

type Job struct {
	ID       int64
	Seq      int64
	Instance string
	Start    int64
	Time     int64
	Snap     obs.InstanceSnapshot
	Fold     *promtext.Folder
}

type Action struct {
	Kind     ActionKind
	ID       int64
	Seq      int64
	Until    int64
	Deadline int64
	Job      Job
	Payload  []byte
}

type Outcome uint8

const (
	Delivered Outcome = iota
	Transport
	Timeout
	Status
)

type Result struct {
	Outcome        Outcome
	Code           int
	RetryAfter     time.Duration
	PointsRejected int64
	Garbage        bool
}

type entry struct {
	id       int64
	seq      int64
	at       int64
	snap     obs.InstanceSnapshot
	fold     *promtext.Folder
	payload  []byte
	encoded  bool
	attempts int
	retryAt  int64
	failed   bool
	sentAt   int64
	deadline int64
}

type Core struct {
	cfg       Config
	fold      *promtext.Folder
	timeout   int64
	ceiling   int64
	interval  int64
	queue     []entry
	fly       *entry
	nextID    int64
	started   bool
	nextDue   int64
	force     bool
	closed    bool
	closing   bool
	aborted   bool
	closeBy   int64
	tokens    int64
	tokenAt   int64
	rng       *rand.Rand
	pending   bool
	delivered int64
	lastSeq   int64
	stats     obs.PushStats
}

func New(cfg Config) (*Core, error) {
	if cfg.Registry == nil || cfg.Clock == nil || cfg.Interval <= 0 {
		return nil, fmt.Errorf("%w: a registry, a clock and an interval above 0 are required", ErrConfig)
	}
	c := &Core{cfg: cfg, fold: promtext.NewFolder(cfg.Registry, cfg.Prom), interval: int64(cfg.Interval), tokens: RetryBurst, lastSeq: -1}
	c.timeout = PushTimeout(cfg.Interval).Nanoseconds()
	c.ceiling = min(int64(MaxBackoff), int64(cfg.Interval)/2)
	seed := Seed(cfg.Instance)
	c.rng = rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	c.stats.IntervalNs = int64(cfg.Interval)
	return c, nil
}

func PushTimeout(interval time.Duration) time.Duration { return min(MaxPushTimeout, interval/2) }

func Seed(instance string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(instance))
	return h.Sum64()
}

func (c *Core) Name() string { return AdapterName }

func (c *Core) Interval() time.Duration { return c.cfg.Interval }

func (c *Core) PushNext() { c.force = true }

func (c *Core) Export(s obs.InstanceSnapshot) error {
	if c.closed {
		return ErrClosed
	}
	now := c.cfg.Clock()
	c.expire(now)
	if !plant.foldAtPush {
		c.fold.Update(s)
	}
	err := c.takePending()
	if !c.due(now) {
		return err
	}
	if plant.foldAtPush {
		c.fold.Update(s)
	}
	c.stats.Offered++
	if s.Seq <= c.lastSeq && !plant.staleSend {
		c.stats.Dropped[obs.DropSuperseded]++
		return err
	}
	for i := 0; i < len(c.queue); {
		if c.queue[i].failed {
			c.drop(i, obs.DropSuperseded)
			continue
		}
		i++
	}
	c.queue = append(c.queue, entry{id: c.nextID, seq: s.Seq, at: now, snap: s.Clone(), fold: c.fold.Frozen()})
	c.nextID++
	if len(c.queue) > QueueCap && !plant.unboundedQueue {
		c.drop(0, obs.DropQueueFull)
		return errors.Join(err, fmt.Errorf("%w: queue full (%d)", ErrDropped, QueueCap))
	}
	return err
}

func (c *Core) takePending() error {
	if !c.pending {
		return nil
	}
	c.pending = false
	return fmt.Errorf("%w: since the previous export", ErrDropped)
}

func (c *Core) due(now int64) bool {
	switch {
	case c.force:
		c.force = false
	case !c.started:
	case now >= c.nextDue:
	default:
		return false
	}
	if !c.started {
		c.started = true
		c.nextDue = now
		c.tokenAt = now
	}
	for c.nextDue <= now {
		c.nextDue += c.interval
	}
	return true
}

func (c *Core) drop(i int, reason int) {
	c.stats.Dropped[reason]++
	c.queue = slices.Delete(c.queue, i, i+1)
}

func (c *Core) expire(now int64) {
	if c.fly != nil && now >= c.fly.deadline {
		c.finish(now, Result{Outcome: Timeout})
	}
}

func (c *Core) Next(now int64) Action {
	c.expire(now)
	if c.fly != nil {
		return Action{Kind: ActWait, Until: c.fly.deadline}
	}
	if c.aborted || c.closing && now >= c.closeBy {
		c.dropAll(obs.DropClosed)
		return Action{Kind: ActExit}
	}
	for i := range c.queue {
		if !c.queue[i].encoded {
			e := &c.queue[i]
			return Action{Kind: ActEncode, ID: e.id, Seq: e.seq, Job: Job{ID: e.id, Seq: e.seq, Instance: c.cfg.Instance, Start: c.cfg.StartUnixNano,
				Time: c.cfg.StartUnixNano + e.at, Snap: e.snap, Fold: e.fold}}
		}
	}
	if len(c.queue) == 0 {
		if c.closing {
			return Action{Kind: ActExit}
		}
		return Action{Kind: ActIdle}
	}
	if c.queue[0].seq <= c.lastSeq && !plant.staleSend {
		c.drop(0, obs.DropSuperseded)
		return c.Next(now)
	}
	e := &c.queue[0]
	at := e.retryAt
	if e.attempts > 0 {
		c.refill(now)
		if c.tokens == 0 && !plant.noBudget {
			at = max(at, c.tokenAt+c.interval)
		}
	}
	if at > now {
		until := at
		if c.closing {
			until = min(until, c.closeBy)
		}
		return Action{Kind: ActWait, Until: until}
	}
	if e.attempts > 0 {
		c.tokens = max(c.tokens-1, 0)
		c.stats.Retries++
	}
	e.attempts++
	e.sentAt = now
	e.deadline = now + c.timeout
	if c.closing {
		e.deadline = min(e.deadline, c.closeBy)
	}
	fly := *e
	c.queue = slices.Delete(c.queue, 0, 1)
	c.fly = &fly
	c.stats.Pushes++
	return Action{Kind: ActSend, ID: fly.id, Seq: fly.seq, Deadline: fly.deadline, Payload: fly.payload}
}

func (c *Core) refill(now int64) {
	if c.tokens >= RetryBurst {
		c.tokenAt = now
		return
	}
	n := (now - c.tokenAt) / c.interval
	if n <= 0 {
		return
	}
	c.tokens = min(RetryBurst, c.tokens+n)
	c.tokenAt += n * c.interval
}

func (c *Core) dropAll(reason int) {
	for len(c.queue) > 0 {
		c.drop(0, reason)
	}
}

func (c *Core) Encoded(id int64, payload []byte) {
	i := slices.IndexFunc(c.queue, func(e entry) bool { return e.id == id })
	if i < 0 || c.fly != nil || c.queue[i].encoded {
		return
	}
	if int64(len(payload)) > payloadCap {
		c.drop(i, obs.DropTooLarge)
		c.pending = true
		return
	}
	c.queue[i].payload, c.queue[i].encoded = payload, true
	for c.bytes() > queueCap && len(c.queue) > 1 && !plant.noByteCap {
		c.drop(0, obs.DropQueueFull)
		c.pending = true
	}
}

func (c *Core) bytes() int64 {
	n := int64(0)
	for _, e := range c.queue {
		n += int64(len(e.payload))
	}
	if c.fly != nil {
		n += int64(len(c.fly.payload))
	}
	return n
}

func (c *Core) Done(id int64, now int64, r Result) error {
	if c.fly == nil || c.fly.id != id {
		return errUnsentID
	}
	if now >= c.fly.deadline && r.Outcome != Timeout {
		r = Result{Outcome: Timeout}
	}
	c.finish(now, r)
	return nil
}

func (c *Core) finish(now int64, r Result) {
	e := *c.fly
	c.fly = nil
	c.stats.LastLatencyNs = now - e.sentAt
	if r.Outcome == Delivered {
		c.stats.Delivered++
		c.stats.PointsRejected += max(r.PointsRejected, 0)
		if r.Garbage {
			c.stats.Garbage++
		}
		c.lastSeq = max(c.lastSeq, e.seq)
		return
	}
	reason, retry := classify(r)
	retry = retry || plant.retryAll
	c.stats.Failures[reason]++
	if !retry {
		c.stats.Rejected++
		return
	}
	switch {
	case c.aborted || c.closing:
		c.stats.Dropped[obs.DropClosed]++
		return
	case len(c.queue) > 0 && !plant.requeueLast:
		c.stats.Dropped[obs.DropSuperseded]++
		return
	}
	e.failed = true
	e.retryAt = c.retryAt(now, e.attempts, r.RetryAfter)
	if plant.requeueLast {
		e.failed = false
		c.queue = append(c.queue, e)
		return
	}
	c.queue = slices.Insert(c.queue, 0, e)
}

func classify(r Result) (int, bool) {
	switch r.Outcome {
	case Transport:
		return obs.FailTransport, true
	case Timeout:
		return obs.FailDeadline, true
	}
	switch {
	case r.Code == 429:
		return obs.FailThrottled, true
	case r.Code == 502 || r.Code == 503 || r.Code == 504:
		return obs.FailUnavailable, true
	case r.Code >= 400 && r.Code < 500:
		return obs.FailClientError, false
	case r.Code >= 500 && r.Code < 600:
		return obs.FailServerError, false
	}
	return obs.FailOtherStatus, false
}

func (c *Core) retryAt(now int64, attempts int, retryAfter time.Duration) int64 {
	b := Backoff(c.ceiling, attempts)
	d := b
	if !plant.noJitter {
		d = b/2 + c.rng.Int64N(b/2+1)
	}
	d = max(d, int64(retryAfter))
	d = min(d, c.ceiling)
	at := now + d
	if at+c.timeout > c.nextDue {
		at = max(now, c.nextDue)
	}
	return at
}

func Backoff(ceiling int64, attempts int) int64 {
	b := int64(BackoffBase)
	for i := 1; i < attempts && b < ceiling; i++ {
		b *= 2
	}
	return max(min(b, ceiling), 1)
}

func (c *Core) Close(now int64) {
	if c.closed {
		return
	}
	c.closed, c.closing = true, true
	c.closeBy = now + int64(FinalPushBound)
	for len(c.queue) > 1 {
		c.drop(0, obs.DropSuperseded)
	}
	if len(c.queue) == 1 && (c.queue[0].failed || c.queue[0].attempts > 0) {
		c.drop(0, obs.DropClosed)
	}
	if c.fly != nil {
		c.fly.deadline = min(c.fly.deadline, c.closeBy)
	}
}

func (c *Core) Abort(now int64) {
	c.Close(now)
	c.aborted = true
	c.dropAll(obs.DropClosed)
	if c.fly != nil {
		c.fly.deadline = min(c.fly.deadline, now)
	}
}

func (c *Core) Closed() bool { return c.closed }

func (c *Core) LastDeliveredSeq() int64 { return c.lastSeq }

func (c *Core) PushStats() obs.PushStats {
	s := c.stats
	s.QueueDepth = int64(len(c.queue))
	if c.fly != nil {
		s.InFlight = 1
	}
	s.QueueBytes = c.bytes()
	s.TenantsTracked = c.fold.TenantsTracked()
	return s
}

func (c *Core) Labelled() []string { return c.fold.Labelled() }
