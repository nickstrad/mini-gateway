package main

import (
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/config"
)

const otlpConfig = `{
  "database": {"address": "db.internal:5432", "name": "app", "user": "gateway", "password": "pw"},
  "tenants": [{"user": "alice", "verifier": "SCRAM-SHA-256$4096:YWxpY2Utc2FsdC0xNmJ5dA==$wFsWRjw4CdurXhNfUCJ5TYgWLpm7VaVe1BnlT3YMkHQ=:kigZ7dHs129bcEpWRXAE1OULr7tdMHWVvgKrM5fmcQU="}],
  "obs": {"otlp": {"endpoint": "http://127.0.0.1:4318/v1/metrics", "interval": "3s"}}
}`

// TestShellConfigCarriesTheOTLPKeys proves that shellConfig forwards
// obs.otlp.endpoint and obs.otlp.interval when set and leaves both zero when unset.
func TestShellConfigCarriesTheOTLPKeys(t *testing.T) {
	f, err := config.Parse([]byte(otlpConfig))
	if err != nil {
		t.Fatal(err)
	}
	o := shellConfig(f, nil, nil, nil).Obs
	if o.OTLPEndpoint != "http://127.0.0.1:4318/v1/metrics" || o.OTLPInterval != 3*time.Second {
		t.Fatalf("obs config %+v", o)
	}
	off, err := config.Parse([]byte(`{
  "database": {"address": "db.internal:5432", "name": "app", "user": "gateway", "password": "pw"},
  "tenants": [{"user": "alice", "verifier": "SCRAM-SHA-256$4096:YWxpY2Utc2FsdC0xNmJ5dA==$wFsWRjw4CdurXhNfUCJ5TYgWLpm7VaVe1BnlT3YMkHQ=:kigZ7dHs129bcEpWRXAE1OULr7tdMHWVvgKrM5fmcQU="}]
}`))
	if err != nil {
		t.Fatal(err)
	}
	if o := shellConfig(off, nil, nil, nil).Obs; o.OTLPEndpoint != "" || o.OTLPInterval != 0 {
		t.Fatalf("otlp on without an endpoint: %+v", o)
	}
}
