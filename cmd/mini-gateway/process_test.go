package main

import (
	"testing"

	"github.com/nickstrad/mini-gateway/internal/config"
	"github.com/nickstrad/mini-gateway/internal/shell/procsrc"
)

// TestTheBinaryCarriesTheProcessHealthRule proves the shipped binary attaches
// the procsrc "process" health rule to its shell config.
func TestTheBinaryCarriesTheProcessHealthRule(t *testing.T) {
	f, err := config.Load(exampleConfig(t, ephemeral))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range shellConfig(f, nil, nil, nil).HealthRules {
		if r.Name == procsrc.CheckProcess {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d health rules named %s, want 1", n, procsrc.CheckProcess)
	}
}
