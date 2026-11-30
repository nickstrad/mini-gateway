package loadgen

import (
	"fmt"
	"hash/fnv"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Parameter bounds for the benchmark load profiles (Zipf, noisy neighbour, and storm).
const (
	MaxZipfKeys       = int64(1 << 20)
	MinZipfMilli      = int64(1)
	MaxZipfMilli      = int64(5000)
	MaxNoisyTenants   = 64
	MaxNoisyRate      = int64(200_000)
	MaxSleepMicros    = int64(1_000_000)
	MaxStormCycles    = int64(10_000)
	MinStormPeriodNs  = int64(10_000_000)
	MaxRelationName   = 63
	microsPerSecond   = int64(1_000_000)
	microDigits       = 6
	defaultRelation   = "kv"
	topKeys           = 10
	shareScale        = int64(1_000_000)
	shapeListSep      = ","
	shapeFieldSep     = ":"
	noisyFieldsPerArg = 2
)

// ZipfTable holds a precomputed cumulative integer weight table for drawing
// Zipf-distributed keys without floating-point arithmetic during plan generation.
type ZipfTable struct {
	milli int64
	cum   []uint64
}

// NewZipfTable validates and builds a cumulative table from non-increasing,
// positive integer weights for exponent milli/1000. It rejects zero weights
// (which occur if extreme tail weights round to 0) and uint64 sum overflow.
func NewZipfTable(milli int64, weights []uint64) (*ZipfTable, error) {
	if milli < MinZipfMilli || milli > MaxZipfMilli {
		return nil, fmt.Errorf("%w: -zipf-exponent %d thousandths (want %d to %d)", ErrPlan, milli, MinZipfMilli, MaxZipfMilli)
	}
	if len(weights) < 1 || int64(len(weights)) > MaxZipfKeys {
		return nil, fmt.Errorf("%w: zipf table of %d keys (want 1 to %d, the -keys flag)", ErrPlan, len(weights), MaxZipfKeys)
	}
	cum := make([]uint64, len(weights))
	var total uint64
	for k, w := range weights {
		if w == 0 || (k > 0 && w > weights[k-1]) {
			return nil, fmt.Errorf("%w: zipf weight %d of key %d is zero or above the key before it", ErrPlan, w, k+1)
		}
		if total+w < total {
			return nil, fmt.Errorf("%w: zipf weights overflow: their cumulative sum passes the uint64 limit %d at key %d", ErrPlan, ^uint64(0), k+1)
		}
		total += w
		cum[k] = total
	}
	return &ZipfTable{milli: milli, cum: cum}, nil
}

// Exponent returns the declared Zipf exponent in thousandths (e.g. 1100 for s=1.1).
func (z *ZipfTable) Exponent() int64 { return z.milli }

// Keys returns the number of keys covered by the table.
func (z *ZipfTable) Keys() int64 { return int64(len(z.cum)) }

// Total returns the cumulative weight across all keys.
func (z *ZipfTable) Total() uint64 { return z.cum[len(z.cum)-1] }

// Weight returns the integer weight of 1-based key k, or 0 if out of range.
func (z *ZipfTable) Weight(k int64) uint64 {
	if k < 1 || k > z.Keys() {
		return 0
	}
	if k == 1 {
		return z.cum[0]
	}
	return z.cum[k-1] - z.cum[k-2]
}

func (z *ZipfTable) weightsDigest() string {
	h := fnv.New64a()
	var buf []byte
	for _, c := range z.cum {
		buf = strconv.AppendUint(buf[:0], c, 10)
		buf = append(buf, ',')
		_, _ = h.Write(buf)
	}
	return strconv.FormatUint(h.Sum64(), 16)
}

func (z *ZipfTable) draw(u uint64) int64 {
	r := u % z.Total()
	return int64(sort.Search(len(z.cum), func(i int) bool { return z.cum[i] > r }))
}

// TenantLoad specifies one tenant's per-second request rate and optional
// pg_sleep duration in microseconds (0 selects a normal read) for ProfileNoisy.
type TenantLoad struct {
	Rate        int64
	SleepMicros int64
}

// NoisySchedule maps every slot within a one-second cycle to a tenant so each
// tenant receives its exact per-second rate spread evenly across the second.
type NoisySchedule struct {
	loads []TenantLoad
	slots []uint16
	from  string
	total int64
}

// NewNoisySchedule validates per-tenant rates and sleep durations (plus an
// optional FROM relation for pg_sleep) and builds the interleaved slot table.
func NewNoisySchedule(loads []TenantLoad, sleepFrom string) (*NoisySchedule, error) {
	if len(loads) < 1 || len(loads) > MaxNoisyTenants {
		return nil, fmt.Errorf("%w: -noisy lists %d tenants (want 1 to %d)", ErrPlan, len(loads), MaxNoisyTenants)
	}
	if sleepFrom != "" {
		if err := validRelation(sleepFrom, "-sleep-from"); err != nil {
			return nil, err
		}
	}
	var total int64
	for i, l := range loads {
		if l.Rate < 1 || l.SleepMicros < 0 || l.SleepMicros > MaxSleepMicros {
			return nil, fmt.Errorf("%w: -noisy tenant %d rate %d sleep %dus (want a rate of at least 1 and a sleep of 0 to %dus)",
				ErrPlan, i, l.Rate, l.SleepMicros, MaxSleepMicros)
		}
		total += l.Rate
		if total > MaxNoisyRate {
			return nil, fmt.Errorf("%w: -noisy rates sum past %d per second", ErrPlan, MaxNoisyRate)
		}
	}
	return &NoisySchedule{loads: slices.Clone(loads), slots: interleave(loads, total), from: sleepFrom, total: total}, nil
}

// interleave uses smooth weighted round-robin so every tenant hits its exact
// per-second rate without bunching its operations together.
func interleave(loads []TenantLoad, total int64) []uint16 {
	slots := make([]uint16, total)
	current := make([]int64, len(loads))
	for s := range slots {
		best := 0
		for j, l := range loads {
			current[j] += l.Rate
			if current[j] > current[best] {
				best = j
			}
		}
		current[best] -= total
		slots[s] = uint16(best)
	}
	return slots
}

// ParseNoisy parses a comma-separated list of "rate:sleep-microseconds" entries
// from the -noisy flag.
func ParseNoisy(spec string) ([]TenantLoad, error) {
	var out []TenantLoad
	for _, part := range strings.Split(spec, shapeListSep) {
		f := strings.Split(part, shapeFieldSep)
		if len(f) != noisyFieldsPerArg {
			return nil, fmt.Errorf("%w: -noisy %q: want rate:sleep-microseconds per tenant, comma separated", ErrPlan, spec)
		}
		rate, err1 := strconv.ParseInt(f[0], 10, 64)
		sleep, err2 := strconv.ParseInt(f[1], 10, 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("%w: -noisy %q: %q is not rate:sleep-microseconds", ErrPlan, spec, part)
		}
		out = append(out, TenantLoad{Rate: rate, SleepMicros: sleep})
	}
	return out, nil
}

// Loads returns a defensive copy of the per-tenant load specifications.
func (n *NoisySchedule) Loads() []TenantLoad { return slices.Clone(n.loads) }

// Total returns the combined per-second request rate across all tenants.
func (n *NoisySchedule) Total() int64 { return n.total }

// String formats the schedule in the canonical -noisy syntax for plan fingerprints and output.
func (n *NoisySchedule) String() string {
	parts := make([]string, len(n.loads))
	for i, l := range n.loads {
		parts[i] = strconv.FormatInt(l.Rate, 10) + shapeFieldSep + strconv.FormatInt(l.SleepMicros, 10)
	}
	s := strings.Join(parts, shapeListSep)
	if n.from != "" {
		s += " from " + n.from
	}
	return s
}

// StormShape configures the closed-loop connection-storm profile: Conns clients
// reconnect together Cycles times, paced at PeriodNs per cycle.
type StormShape struct {
	Conns    int
	Cycles   int64
	PeriodNs int64
}

// StormRate computes the nominal per-second rate (Conns / Period) used to
// populate Plan.Rate for a storm plan.
func StormRate(s StormShape) int64 {
	return max(1, int64(s.Conns)*NsPerSecond/max(s.PeriodNs, 1))
}

func validRelation(name, flag string) error {
	if name == "" || len(name) > MaxRelationName {
		return fmt.Errorf("%w: %s %q (want 1 to %d characters)", ErrPlan, flag, name, MaxRelationName)
	}
	for i, r := range name {
		ok := r == '_' || (r >= 'a' && r <= 'z') || (i > 0 && r >= '0' && r <= '9')
		if !ok {
			return fmt.Errorf("%w: %s %q (want lower-case letters, digits and underscores, not starting with a digit)", ErrPlan, flag, name)
		}
	}
	return nil
}

func (p Plan) validateShape() error {
	if p.ReadFrom != "" {
		if err := validRelation(p.ReadFrom, "-read-from"); err != nil {
			return err
		}
	}
	if p.Zipf != nil && p.Profile != ProfileZipf {
		return fmt.Errorf("%w: a zipf table needs -profile zipf", ErrPlan)
	}
	if p.Noisy != nil && p.Profile != ProfileNoisy {
		return fmt.Errorf("%w: -noisy needs -profile noisy", ErrPlan)
	}
	if p.Storm != (StormShape{}) && p.Profile != ProfileStorm {
		return fmt.Errorf("%w: -storm-cycles and -storm-period need -profile storm", ErrPlan)
	}
	switch p.Profile {
	case ProfileZipf:
		return p.validateZipf()
	case ProfileNoisy:
		return p.validateNoisy()
	case ProfileStorm:
		return p.validateStorm()
	}
	return nil
}

func (p Plan) validateZipf() error {
	switch {
	case p.Zipf == nil:
		return fmt.Errorf("%w: -profile zipf needs -zipf-exponent", ErrPlan)
	case p.Zipf.Keys() != p.Keys:
		return fmt.Errorf("%w: zipf table has %d keys, -keys is %d", ErrPlan, p.Zipf.Keys(), p.Keys)
	}
	return nil
}

func (p Plan) validateNoisy() error {
	switch {
	case p.Noisy == nil:
		return fmt.Errorf("%w: -profile noisy needs -noisy", ErrPlan)
	case p.Tenants != len(p.Noisy.loads):
		return fmt.Errorf("%w: -noisy lists %d tenants, -tenants is %d", ErrPlan, len(p.Noisy.loads), p.Tenants)
	case p.Rate != p.Noisy.total:
		return fmt.Errorf("%w: -noisy rates sum to %d per second, -rate is %d", ErrPlan, p.Noisy.total, p.Rate)
	}
	return nil
}

func (p Plan) validateStorm() error {
	s := p.Storm
	switch {
	case s.Conns < 1 || s.Conns > MaxConns:
		return fmt.Errorf("%w: storm connections %d (want 1 to %d, the -conns flag)", ErrPlan, s.Conns, MaxConns)
	case s.Conns < p.Tenants:
		return fmt.Errorf("%w: storm connections %d below -tenants %d", ErrPlan, s.Conns, p.Tenants)
	case s.Cycles < 1 || s.Cycles > MaxStormCycles:
		return fmt.Errorf("%w: -storm-cycles %d (want 1 to %d)", ErrPlan, s.Cycles, MaxStormCycles)
	case s.PeriodNs < MinStormPeriodNs || s.PeriodNs > MaxDurationNs/s.Cycles:
		return fmt.Errorf("%w: -storm-period %dns (want at least %dns, and cycles times period at most 24h)", ErrPlan, s.PeriodNs, MinStormPeriodNs)
	case p.DurationNs != s.Cycles*s.PeriodNs:
		return fmt.Errorf("%w: storm duration %dns is not -storm-cycles %d times -storm-period %dns", ErrPlan, p.DurationNs, s.Cycles, s.PeriodNs)
	}
	return nil
}

func (p Plan) drawKey(d *draws) int64 {
	if p.Profile == ProfileZipf && p.Zipf != nil {
		return 1 + p.Zipf.draw(d.next())
	}
	return 1 + d.below(p.Keys)
}

func (p Plan) reshape(op *Op) {
	switch p.Profile {
	case ProfileNoisy:
		if p.Noisy == nil {
			return
		}
		op.Tenant = int(p.Noisy.slots[op.Index%p.Noisy.total])
		op.Kind = KindRead
		if p.Noisy.loads[op.Tenant].SleepMicros > 0 {
			op.Kind = KindSleep
		}
	case ProfileStorm:
		op.Tenant = int(op.Index%int64(max(p.Storm.Conns, 1))) % p.Tenants
	}
}

func (p Plan) readRelation() string {
	if p.ReadFrom == "" {
		return defaultRelation
	}
	return p.ReadFrom
}

func (p Plan) sleepStatement(tenant int) string {
	us := int64(0)
	from := ""
	if p.Noisy != nil && tenant < len(p.Noisy.loads) {
		us, from = p.Noisy.loads[tenant].SleepMicros, p.Noisy.from
	}
	frac := strconv.FormatInt(us%microsPerSecond, 10)
	sql := "SELECT pg_sleep(" + strconv.FormatInt(us/microsPerSecond, 10) + "." + strings.Repeat("0", microDigits-len(frac)) + frac + ")"
	if from != "" {
		sql += " FROM " + from
	}
	return sql
}

func (p Plan) shapeFingerprint() string {
	var b strings.Builder
	if p.ReadFrom != "" {
		b.WriteString(" read_from=" + p.ReadFrom)
	}
	if p.Zipf != nil {
		b.WriteString(" zipf=" + strconv.FormatInt(p.Zipf.milli, 10) + " zipf_weights=" + p.Zipf.weightsDigest())
	}
	if p.Noisy != nil {
		b.WriteString(" noisy=" + p.Noisy.String())
	}
	if p.Storm != (StormShape{}) {
		b.WriteString(" storm=" + strconv.Itoa(p.Storm.Conns) + "x" + strconv.FormatInt(p.Storm.Cycles, 10) + "@" + strconv.FormatInt(p.Storm.PeriodNs, 10))
	}
	return b.String()
}

// KeyShape summarises the key-popularity skew realised by a Plan.
type KeyShape struct {
	Ops          int64
	KeysUsed     int64
	HottestKey   int64
	HottestCount int64
	Top10Count   int64
}

// HottestPPM returns the share of operations targeting the hottest key in parts per million.
func (k KeyShape) HottestPPM() int64 { return ratePPM(k.HottestCount, k.Ops) }

// Top10PPM returns the combined share of the ten hottest keys in parts per million.
func (k KeyShape) Top10PPM() int64 { return ratePPM(k.Top10Count, k.Ops) }

func ratePPM(n, of int64) int64 {
	if of == 0 {
		return 0
	}
	return n * shareScale / of
}

// KeyShape scans the plan's key draws to report distinct keys hit and top-key concentration.
func (p Plan) KeyShape() KeyShape {
	if p.Keys > MaxZipfKeys {
		return KeyShape{}
	}
	counts := make([]int64, p.Keys+1)
	out := KeyShape{Ops: p.Count()}
	for i := int64(0); i < out.Ops; i++ {
		d := p.stream(i)
		// Advance past the tenant draw so drawKey sees the exact same PRNG step as Plan.Op.
		d.below(int64(p.Tenants))
		counts[p.drawKey(&d)]++
	}
	order := make([]int64, 0, p.Keys)
	for k := int64(1); k <= p.Keys; k++ {
		if counts[k] > 0 {
			out.KeysUsed++
			order = append(order, k)
		}
	}
	slices.SortStableFunc(order, func(a, b int64) int {
		switch {
		case counts[a] > counts[b]:
			return -1
		case counts[a] < counts[b]:
			return 1
		}
		return 0
	})
	for i, k := range order {
		if i == 0 {
			out.HottestKey, out.HottestCount = k, counts[k]
		}
		if i < topKeys {
			out.Top10Count += counts[k]
		}
	}
	return out
}
