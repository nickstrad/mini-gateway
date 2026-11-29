package e2e

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/obs/csvflush"
)

const (
	// MergeFile is the CSV file storing fleet-merged scalar metrics beside a run.
	MergeFile = "merge.csv"
	// MergeHistFile is the CSV file storing fleet-merged histogram buckets beside a run.
	MergeHistFile = "merge_hist.csv"
)

// FlushedFinals reads each instance's last flushed snapshot from dir and restores
// its build and config fingerprint metadata for fleet merging.
func FlushedFinals(dir string, finals []obs.InstanceSnapshot) ([]obs.InstanceSnapshot, error) {
	run, err := csvflush.Read(dir)
	if err != nil {
		return nil, err
	}
	out := make([]obs.InstanceSnapshot, 0, len(finals))
	for _, f := range finals {
		s := run.Snapshot(f.Instance, f.Seq)
		s.Build, s.ConfigFingerprint = f.Build, f.ConfigFingerprint
		out = append(out, s)
	}
	return out, nil
}

// WriteMerge merges finals via obs.Merge and writes merge.csv and merge_hist.csv
// into dir, returning the number of merged scalar points written.
func WriteMerge(dir, runID string, reg *obs.Registry, finals []obs.InstanceSnapshot) (int, error) {
	m, err := obs.Merge(reg, "fleet", finals...)
	if err != nil {
		return 0, err
	}
	var pb, hb bytes.Buffer
	pw, hw := csv.NewWriter(&pb), csv.NewWriter(&hb)
	_ = pw.Write([]string{"run_id", "component", "metric", "kind", "merge", "tenant", "outcome", "reason", "mode", "value"})
	for _, p := range m.Points {
		d, _ := reg.Lookup(p.Component, p.Metric)
		_ = pw.Write([]string{runID, p.Component, p.Metric, p.Kind.String(), d.Merge.String(), p.Labels.Tenant, p.Labels.Outcome, p.Labels.Reason,
			p.Labels.Mode, strconv.FormatInt(p.Value, 10)})
	}
	_ = hw.Write([]string{"run_id", "component", "metric", "tenant", "outcome", "reason", "mode", "unit", "bucket_lo", "bucket_hi", "count"})
	for _, h := range m.Hists {
		for _, b := range h.Buckets {
			_ = hw.Write([]string{runID, h.Component, h.Metric, h.Labels.Tenant, h.Labels.Outcome, h.Labels.Reason, h.Labels.Mode, string(h.Unit),
				strconv.FormatInt(b.Lo, 10), strconv.FormatInt(b.Hi, 10), strconv.FormatInt(b.Count, 10)})
		}
	}
	pw.Flush()
	hw.Flush()
	if err := os.WriteFile(filepath.Join(dir, MergeFile), pb.Bytes(), 0o644); err != nil {
		return 0, err
	}
	return len(m.Points), os.WriteFile(filepath.Join(dir, MergeHistFile), hb.Bytes(), 0o644)
}
