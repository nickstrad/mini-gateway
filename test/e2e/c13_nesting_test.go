package e2e

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/config"
)

func timeoutRefusals(t *testing.T, o GatewayOpts) string {
	t.Helper()
	b, err := json.Marshal((&RealEnv{}).gatewayConfig(o, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	_, err = config.Parse(b)
	if err == nil {
		return ""
	}
	var out []string
	for _, line := range strings.Split(err.Error(), "\n") {
		if strings.Contains(line, "timeouts.") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// TestTierRGatewayTimeoutsNestInsideTheDrainBound proves tier-R gateway presets
// load cleanly through config.Parse and that an unnested queue wait is refused.
func TestTierRGatewayTimeoutsNestInsideTheDrainBound(t *testing.T) {
	for name, o := range map[string]GatewayOpts{
		"coalescer hot key": c11GatewayOpts("c11-check", "on", "strict"),
		"silent statement":  silentStatementOpts(),
	} {
		if got := timeoutRefusals(t, o); got != "" {
			t.Errorf("%s: %s", name, got)
		}
	}
	old := c11GatewayOpts("c11-check", "on", "strict")
	delete(old.Timeouts, "statement")
	if got := timeoutRefusals(t, old); !strings.Contains(got, "timeouts.queue_wait:") {
		t.Fatalf("a 60s queue wait beside the default statement deadline: %q", got)
	}
}
