package main

import (
	"encoding/csv"
	"os"
	"strconv"
)

var manifestColumns = []string{"campaign", "phase", "bench", "arm", "rep", "pos", "order_seed", "plan_seed", "kind", "edit", "aa_of", "baseline",
	"dir", "gw_dir", "gw_run_id", "lg_dir", "lg_run_id", "calibration_id", "capacity", "rate_permille", "rate", "conns", "tenants", "profile",
	"closed_loop", "duration_ns", "warmup_ns", "after_ns", "late_after_ns", "plan_fingerprint", "pool", "queue_rule", "queue_interval",
	"queue_target", "queue_capacity", "coalesce_mode", "coalesce_join", "client_tls", "limit_threshold", "limit_floor", "retry_mode", "queue_interval_ns", "queue_target_ns", "limit_threshold_ns",
	"departures", "margins_commit", "load_start", "load_end", "foreign_avg_mc", "foreign_max10_mc", "foreign_samples", "steal_avg_mc",
	"lock_wait_ns", "lg_start_unix_ns", "gw_offset_ns", "lg_exit", "gw_exit", "gw_starts", "gw_cpu_ms", "lg_cpu_ms", "driver_flags", "start_unix_ns",
	"end_unix_ns", "key_type", "pg_settings"}

type manifest struct {
	f *os.File
	w *csv.Writer
}

func openManifest(path string) (*manifest, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	m := &manifest{f: f, w: csv.NewWriter(f)}
	if err := m.w.Write(manifestColumns); err != nil {
		return nil, err
	}
	m.w.Flush()
	return m, m.w.Error()
}

func (m *manifest) add(row map[string]string) error {
	rec := make([]string, len(manifestColumns))
	for i, c := range manifestColumns {
		rec[i] = row[c]
	}
	if err := m.w.Write(rec); err != nil {
		return err
	}
	m.w.Flush()
	if err := m.w.Error(); err != nil {
		return err
	}
	return m.f.Sync()
}

func (m *manifest) close() error {
	m.w.Flush()
	return m.f.Close()
}

func b2s(b bool) string { return strconv.FormatBool(b) }
