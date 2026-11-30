// Package promtext implements the Prometheus text exposition adapter, bounded
// tenant-label tracking with quiet-tenant eviction, histogram re-bucketing onto
// a fixed short bound list, and an in-repo exposition grammar checker and decoder.
package promtext

import (
	"bytes"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nickstrad/mini-gateway/internal/obs"
)

const (
	// AdapterName is the name under which Adapter attaches to obs.Collector.
	AdapterName = "prom"
	// Prefix is prepended to every Prometheus metric family name.
	Prefix = "mg_"
	// OtherTenant is the folded label value for unslotted, evicted, or hostile tenants.
	OtherTenant = "other"
	// DefaultTenantMax is the default cap on individually labelled tenants (obs.prom_tenant_max).
	DefaultTenantMax = 32
	// MaxTenantMax clamps Config.TenantMax to bound exporter cardinality.
	MaxTenantMax = 1024
	// DefaultEvictAfter is the default number of quiet publishes before a tenant slot is evicted.
	DefaultEvictAfter = 60
	// MaxTenantLabelLen caps the byte length of any tenant name allowed to hold a slot.
	MaxTenantLabelLen = 64
	// MaxExportBuckets caps custom ExportBuckets slices.
	MaxExportBuckets = 32
)

// DefaultExportBuckets holds the 16 fixed nanosecond bounds (100 µs to 60 s)
// used when re-bucketing duration histograms for Prometheus exposition.
var DefaultExportBuckets = []int64{
	100_000, 250_000, 500_000, 1_000_000, 2_500_000, 5_000_000, 10_000_000, 25_000_000,
	50_000_000, 100_000_000, 250_000_000, 500_000_000, 1_000_000_000, 2_500_000_000, 10_000_000_000, 60_000_000_000,
}

// SizeBuckets holds the 16 powers-of-4 bounds used for bytes and count histograms.
var SizeBuckets = []int64{
	1, 4, 16, 64, 256, 1024, 4096, 16384, 65536, 262144, 1048576, 4194304, 16777216, 67108864, 268435456, 1073741824,
}

// Config configures tenant-label bounds, eviction, and export buckets for Adapter.
type Config struct {
	TenantMax     int
	Tenants       []string
	EvictAfter    int64
	ExportBuckets []int64
}

type slot struct {
	tenant     string
	signature  int64
	lastActive int64
}

// Folder tracks bounded tenant label slots across publishes and folds snapshots
// into sorted, rebucketed Series shared by promtext and OTLP adapters.
type Folder struct {
	cfg        Config
	reg        *obs.Registry
	slots      []slot
	publishes  int64
	configured []string
	prevTen    []string
	prevSig    []int64
}

// Adapter implements obs.Adapter and obs.TenantReporter, rendering snapshots as
// Prometheus text while enforcing the low-cardinality label policy.
//
// Because slot assignment and eviction depend on which tenants changed since
// prior publishes, output is a deterministic function of Config and the full
// history of exported snapshots.
type Adapter struct {
	fold *Folder
	w    io.Writer
	last []byte
}

func normalize(cfg Config) Config {
	if cfg.TenantMax <= 0 {
		cfg.TenantMax = DefaultTenantMax
	}
	cfg.TenantMax = min(cfg.TenantMax, MaxTenantMax)
	if cfg.EvictAfter <= 0 {
		cfg.EvictAfter = DefaultEvictAfter
	}
	if len(cfg.ExportBuckets) == 0 || len(cfg.ExportBuckets) > MaxExportBuckets || !strictlyIncreasing(cfg.ExportBuckets) {
		cfg.ExportBuckets = DefaultExportBuckets
	}
	return cfg
}

// NewFolder creates a Folder using reg for metric metadata and clamping
// TenantMax, EvictAfter, and ExportBuckets to safe defaults.
func NewFolder(reg *obs.Registry, cfg Config) *Folder {
	cfg = normalize(cfg)
	f := &Folder{cfg: cfg, reg: reg}
	for _, t := range cfg.Tenants {
		if len(f.configured) < cfg.TenantMax && Labelable(t) && !slices.Contains(f.configured, t) {
			f.configured = append(f.configured, t)
		}
	}
	slices.Sort(f.configured)
	return f
}

// New creates a Prometheus text Adapter using reg for metric metadata and
// clamping TenantMax, EvictAfter, and ExportBuckets to safe defaults.
func New(reg *obs.Registry, w io.Writer, cfg Config) *Adapter {
	return &Adapter{fold: NewFolder(reg, cfg), w: w}
}

func strictlyIncreasing(b []int64) bool {
	for i := range b {
		if b[i] <= 0 || i > 0 && b[i] <= b[i-1] {
			return false
		}
	}
	return true
}

// Labelable reports whether t may hold its own Prometheus tenant label slot.
// Empty names, the reserved "other" bucket, names over 64 bytes, and invalid
// UTF-8 always fold into OtherTenant.
func Labelable(t string) bool {
	return t != "" && t != OtherTenant && len(t) <= MaxTenantLabelLen && utf8.ValidString(t)
}

// Name returns AdapterName ("prom").
func (a *Adapter) Name() string { return AdapterName }

// TenantsTracked implements obs.TenantReporter, returning the number of active
// tenant slots currently held (at most TenantMax).
func (a *Adapter) TenantsTracked() int64 { return a.fold.TenantsTracked() }

// Last returns the most recently rendered Prometheus exposition text.
func (a *Adapter) Last() []byte { return a.last }

// Export updates tenant slots and eviction state, renders s to Prometheus text,
// retains the output for Last, and writes it to w if set.
func (a *Adapter) Export(s obs.InstanceSnapshot) error {
	a.fold.Update(s)
	a.last = render(a.fold.Series(s))
	if a.w == nil {
		return nil
	}
	_, err := a.w.Write(a.last)
	return err
}

// Config returns the normalized configuration held by f.
func (f *Folder) Config() Config { return f.cfg }

// TenantsTracked returns the number of active tenant slots currently held.
func (f *Folder) TenantsTracked() int64 { return int64(len(f.slots)) }

// Labelled returns the tenant names currently holding labelled slots.
func (f *Folder) Labelled() []string {
	out := make([]string, len(f.slots))
	for i, s := range f.slots {
		out[i] = s.tenant
	}
	return out
}

// Frozen returns a shallow copy of f with an independent copy of its slot
// slice, safe to read on another goroutine while f continues updating.
func (f *Folder) Frozen() *Folder {
	c := *f
	c.slots = slices.Clone(f.slots)
	return &c
}

// Update advances the publish counter and updates tenant slot membership from s.
func (f *Folder) Update(s obs.InstanceSnapshot) {
	f.publishes++
	f.updateSlots(s)
}

func (f *Folder) slotOf(t string) int {
	for i, s := range f.slots {
		if s.tenant == t {
			return i
		}
	}
	return -1
}

// signatures summarizes each tenant's cumulative counter and histogram counts
// so updateSlots can tell whether a tenant was active since the prior publish.
func signatures(s obs.InstanceSnapshot) ([]string, []int64) {
	tenants := s.Tenants()
	sig := make([]int64, len(tenants))
	for _, p := range s.Points {
		if p.Labels.Tenant != "" && p.Kind == obs.KindCounter {
			i, _ := slices.BinarySearch(tenants, p.Labels.Tenant)
			sig[i] += p.Value
		}
	}
	for _, h := range s.Hists {
		if h.Labels.Tenant != "" {
			i, _ := slices.BinarySearch(tenants, h.Labels.Tenant)
			sig[i] += h.Count()
		}
	}
	return tenants, sig
}

func (f *Folder) updateSlots(s obs.InstanceSnapshot) {
	tenants, sig := signatures(s)
	for i := range f.slots {
		sl := &f.slots[i]
		j, found := slices.BinarySearch(tenants, sl.tenant)
		if found && sig[j] != sl.signature {
			sl.signature, sl.lastActive = sig[j], f.publishes
		}
	}
	f.slots = slices.DeleteFunc(f.slots, func(sl slot) bool { return f.publishes-sl.lastActive >= f.cfg.EvictAfter })
	// Evict before admitting new tenants so freed slots are filled on the same publish.
	for i, t := range tenants {
		if len(f.slots) >= f.cfg.TenantMax {
			break
		}
		if !f.eligible(t) || f.slotOf(t) >= 0 || !f.active(t, sig[i]) {
			continue
		}
		f.slots = append(f.slots, slot{tenant: t, signature: sig[i], lastActive: f.publishes})
	}
	f.prevTen, f.prevSig = tenants, sig
}

func (f *Folder) active(t string, sig int64) bool {
	j, found := slices.BinarySearch(f.prevTen, t)
	if !found {
		return sig != 0
	}
	return f.prevSig[j] != sig
}

func (f *Folder) eligible(t string) bool {
	if !Labelable(t) {
		return false
	}
	if len(f.cfg.Tenants) == 0 {
		return true
	}
	_, found := slices.BinarySearch(f.configured, t)
	return found
}

func (f *Folder) labelTenant(t string) string {
	if t == "" || f.slotOf(t) >= 0 {
		return t
	}
	return OtherTenant
}

// Series is one folded, rebucketed metric series ready for exposition in
// Prometheus text or OTLP JSON.
type Series struct {
	Family    string
	Kind      obs.Kind
	Help      string
	Labels    obs.Labels
	Component string
	Metric    string
	Value     int64
	Merge     obs.MergeRule
	Cum       []int64
	Bounds    []int64
	Count     int64
}

// FamilyName returns the Prometheus metric family name mg_<component>_<metric>,
// appending _total for counters.
func FamilyName(component, metric string, k obs.Kind) string {
	n := Prefix + component + "_" + metric
	if k == obs.KindCounter {
		n += "_total"
	}
	return n
}

// Bounds returns the export histogram upper bounds for unit u.
func (f *Folder) Bounds(u obs.Unit) []int64 {
	if u == obs.UnitNs {
		return f.cfg.ExportBuckets
	}
	return SizeBuckets
}

// Rebucket maps full-resolution integer histogram buckets onto a strictly
// increasing export bound list and returns cumulative bucket counts plus total.
// Each bucket is placed at the first bound >= b.Hi (conservative upper bound,
// within the histogram's < 0.79% relative bucket width).
func Rebucket(bounds []int64, buckets []obs.Bucket) ([]int64, int64) {
	cum := make([]int64, len(bounds))
	total := int64(0)
	for _, b := range buckets {
		total = SatAdd(total, b.Count)
		i, _ := slices.BinarySearch(bounds, b.Hi)
		if i < len(bounds) {
			cum[i] = SatAdd(cum[i], b.Count)
		}
	}
	for i := 1; i < len(cum); i++ {
		cum[i] = SatAdd(cum[i], cum[i-1])
	}
	return cum, total
}

// Series folds s using f's current slot set into sorted Series. Summing folded
// tenant values and histogram counts saturates at int64 bounds instead of wrapping.
func (f *Folder) Series(s obs.InstanceSnapshot) []Series {
	var out []Series
	add := func(x Series) {
		i, found := slices.BinarySearchFunc(out, x, compareSeries)
		if !found {
			out = slices.Insert(out, i, x)
			return
		}
		y := &out[i]
		switch {
		case x.Kind == obs.KindHistogram:
			for k := range y.Cum {
				y.Cum[k] = SatAdd(y.Cum[k], x.Cum[k])
			}
			y.Count = SatAdd(y.Count, x.Count)
		case y.Merge == obs.MergeMax:
			y.Value = max(y.Value, x.Value)
		default:
			y.Value = SatAdd(y.Value, x.Value)
		}
	}
	for _, p := range s.Points {
		d, ok := f.reg.Lookup(p.Component, p.Metric)
		// Skip points whose kind disagrees with the registry so a forged
		// snapshot cannot synthesize a colliding series name or negative counter.
		if !ok || d.Kind != p.Kind {
			continue
		}
		l := p.Labels
		l.Tenant = f.labelTenant(l.Tenant)
		add(Series{Family: FamilyName(p.Component, p.Metric, p.Kind), Kind: p.Kind, Help: d.Help, Labels: l, Component: p.Component, Metric: p.Metric, Value: p.Value, Merge: d.Merge})
	}
	for _, h := range s.Hists {
		d, ok := f.reg.Lookup(h.Component, h.Metric)
		if !ok || d.Kind != obs.KindHistogram {
			continue
		}
		l := h.Labels
		l.Tenant = f.labelTenant(l.Tenant)
		bounds := f.Bounds(h.Unit)
		cum, total := Rebucket(bounds, h.Buckets)
		add(Series{Family: FamilyName(h.Component, h.Metric, obs.KindHistogram), Kind: obs.KindHistogram, Help: d.Help, Labels: l, Component: h.Component, Metric: h.Metric, Cum: cum, Bounds: bounds, Count: total})
	}
	return out
}

func compareSeries(x, y Series) int {
	if c := strings.Compare(x.Family, y.Family); c != 0 {
		return c
	}
	return obs.CompareLabels(x.Labels, y.Labels)
}

func render(series []Series) []byte {
	var b bytes.Buffer
	prev := ""
	for _, x := range series {
		if x.Family != prev {
			prev = x.Family
			b.WriteString("# HELP " + x.Family + " " + escapeHelp(x.Help) + "\n")
			b.WriteString("# TYPE " + x.Family + " " + x.Kind.String() + "\n")
		}
		if x.Kind != obs.KindHistogram {
			b.WriteString(x.Family + labelText(x.Component, x.Labels, "") + " " + strconv.FormatInt(x.Value, 10) + "\n")
			continue
		}
		for i, bound := range x.Bounds {
			b.WriteString(x.Family + "_bucket" + labelText(x.Component, x.Labels, strconv.FormatInt(bound, 10)) + " " + strconv.FormatInt(x.Cum[i], 10) + "\n")
		}
		b.WriteString(x.Family + "_bucket" + labelText(x.Component, x.Labels, "+Inf") + " " + strconv.FormatInt(x.Count, 10) + "\n")
		// _sum is omitted deliberately: the snapshot carries no exact sum, and a bucket-midpoint estimate would fabricate data.
		b.WriteString(x.Family + "_count" + labelText(x.Component, x.Labels, "") + " " + strconv.FormatInt(x.Count, 10) + "\n")
	}
	return b.Bytes()
}

func labelText(comp string, l obs.Labels, le string) string {
	var b strings.Builder
	b.WriteString(`{component="` + escapeLabel(comp) + `"`)
	for _, kv := range [][2]string{{"tenant", l.Tenant}, {"outcome", l.Outcome}, {"reason", l.Reason}, {"mode", l.Mode}, {"le", le}} {
		if kv[1] != "" {
			b.WriteString(`,` + kv[0] + `="` + escapeLabel(kv[1]) + `"`)
		}
	}
	b.WriteString("}")
	return b.String()
}

func escapeLabel(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	return labelEscaper.Replace(s)
}

var (
	labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	helpEscaper  = strings.NewReplacer(`\`, `\\`, "\n", `\n`)
)

func escapeHelp(s string) string {
	return helpEscaper.Replace(s)
}

// SatAdd returns a + b clamped to [math.MinInt64, math.MaxInt64] so folding
// many large tenant values into "other" never wraps signed integer arithmetic.
func SatAdd(a, b int64) int64 {
	switch {
	case b > 0 && a > math.MaxInt64-b:
		return math.MaxInt64
	case b < 0 && a < math.MinInt64-b:
		return math.MinInt64
	}
	return a + b
}
