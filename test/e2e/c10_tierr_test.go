package e2e

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/admission"
	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

const (
	tierRLimitScenario     = "tierr-limit-stall"
	tierRLimitTable        = "c10_stall"
	tierRLimitFloodSQL     = "SELECT pg_sleep(0.005) FROM c10_stall"
	tierRLimitQuietSQL     = "SELECT pg_sleep(0.01) FROM c10_stall"
	tierRLimitFloodClients = 40
	tierRLimitQuietEvery   = 50 * time.Millisecond
	tierRLimitQuietSteps   = 60
	tierRLimitStallAt      = 1 * time.Second
	tierRLimitStall        = 200 * time.Millisecond
	tierRLimitWarmUp       = 300 * time.Millisecond
	tierRLimitP99Ratio     = 2
	tierRHeadlineMargin    = 2
	tierRHeadlineAttempts  = 3
	tierRLimitConns        = 8
)

type tierRLimitResult struct {
	quietOK, quietOther int
	floodOK, floodShed  int64
	latency             []time.Duration
	final               obs.InstanceSnapshot
}

func (r tierRLimitResult) p99() time.Duration {
	s := slices.Clone(r.latency)
	slices.Sort(s)
	if len(s) == 0 {
		return 0
	}
	return s[(len(s)*99+99)/100-1]
}

func tierRLimitPrepare(t *testing.T, env *RealEnv) {
	t.Helper()
	if err := env.Exec("DROP TABLE IF EXISTS "+tierRLimitTable, "CREATE TABLE "+tierRLimitTable+" (id int)", "INSERT INTO "+tierRLimitTable+" VALUES (1)",
		"GRANT SELECT ON "+tierRLimitTable+" TO "+RealBackendUser); err != nil {
		t.Fatal(err)
	}
}

func tierRStall(t *testing.T, env *RealEnv, at time.Duration, done *sync.WaitGroup) {
	t.Helper()
	c, err := env.Super()
	if err != nil {
		t.Fatal(err)
	}
	done.Add(1)
	go func() {
		defer done.Done()
		defer c.Close()
		time.Sleep(at)
		c.Query("BEGIN")
		c.Query("LOCK TABLE " + tierRLimitTable + " IN ACCESS EXCLUSIVE MODE")
		time.Sleep(tierRLimitStall)
		c.Query("COMMIT")
	}()
}

func tierRLimitRun(t *testing.T, env *RealEnv, g *Gateway, scenario string, flood, stall bool) tierRLimitResult {
	t.Helper()
	var out tierRLimitResult
	ctx, stop := context.WithCancel(context.Background())
	var wg, stalls sync.WaitGroup
	var floodOK, floodShed atomic.Int64
	if flood {
		for range tierRLimitFloodClients {
			c, err := env.Dial(g, 0, false)
			if err != nil {
				t.Fatal(err)
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer c.Close()
				for ctx.Err() == nil {
					r := c.Query(tierRLimitFloodSQL)
					switch {
					case HasToken(r, "C:SELECT 1"):
						floodOK.Add(1)
					case slices.Equal(r, errTokens("53M01")):
						floodShed.Add(1)
						time.Sleep(time.Millisecond)
					default:
						return
					}
				}
			}()
		}
		time.Sleep(tierRLimitWarmUp)
	}
	q, err := env.Dial(g, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if stall {
		tierRStall(t, env, tierRLimitStallAt, &stalls)
	}
	next := time.Now()
	for range tierRLimitQuietSteps {
		time.Sleep(time.Until(next))
		next = next.Add(tierRLimitQuietEvery)
		start := time.Now()
		r := q.Query(tierRLimitQuietSQL)
		if HasToken(r, "C:SELECT 1") {
			out.quietOK++
			out.latency = append(out.latency, time.Since(start))
		} else {
			out.quietOther++
		}
	}
	q.Close()
	stop()
	wg.Wait()
	stalls.Wait()
	out.floodOK, out.floodShed = floodOK.Load(), floodShed.Load()
	if scenario != "" {
		out.final = stopAndRead(t, env, g, scenario)
	} else {
		_ = g.Stop()
	}
	return out
}

func tierRLimitOpts(scenario, rule string, conns int) GatewayOpts {
	return GatewayOpts{Scenario: scenario, Conns: conns, QueueCap: 128, Tenants: 2, MaxClients: 256,
		Queue: map[string]any{"rule": rule, "tenant_capacity": 16, "interval": "500ms"},
		Limit: map[string]any{"threshold": "50ms", "min_interval": "20ms"}}
}

// TestTierRLimitNoisyNeighbourBackendStall proves against real PostgreSQL under
// a 200ms ACCESS EXCLUSIVE table lock that the adaptive limit falls, recovers to
// ceiling after unlock, and keeps quiet tenant B within its success and p99 bounds.
func TestTierRLimitNoisyNeighbourBackendStall(t *testing.T) {
	env := tierR(t)
	tierRLimitPrepare(t, env)
	alone := tierRLimitRun(t, env, gateway(t, env, tierRLimitOpts(tierRLimitScenario+"-alone", "timeout", tierRLimitConns)), tierRLimitScenario+"-alone", false, true)
	r := tierRLimitRun(t, env, gateway(t, env, tierRLimitOpts(tierRLimitScenario, "timeout", tierRLimitConns)), tierRLimitScenario, true, true)
	t.Logf("B under the stall: %d ok of %d, p99 %v (alone %v); A: %d ok, %d shed; limit decreases by latency %d, lowest %d, final %d, increases %d",
		r.quietOK, tierRLimitQuietSteps, r.p99(), alone.p99(), r.floodOK, r.floodShed,
		ev2(r.final, "limit_decreases", obs.Labels{Reason: "latency"}), ev2(r.final, "limit_lowest", obs.Labels{}), ev2(r.final, "limit", obs.Labels{}),
		ev2(r.final, "limit_increases", obs.Labels{}))
	if alone.quietOK != tierRLimitQuietSteps || 100*r.quietOK <= 99*tierRLimitQuietSteps {
		t.Fatalf("B: %d ok alone, %d ok with the flood, of %d", alone.quietOK, r.quietOK, tierRLimitQuietSteps)
	}
	if r.p99() > tierRLimitP99Ratio*alone.p99() {
		t.Fatalf("B's p99 %v is more than %d times its p99 alone under the same stall (%v)", r.p99(), tierRLimitP99Ratio, alone.p99())
	}
	if ev2(r.final, "limit_decreases", obs.Labels{Reason: "latency"}) == 0 || ev2(r.final, "limit_adaptive", obs.Labels{}) != 1 ||
		ev2(r.final, "limit_lowest", obs.Labels{}) >= tierRLimitConns {
		t.Fatal("the adaptive limit did not fall under the stall")
	}
	if lim, lowest := ev2(r.final, "limit", obs.Labels{}), ev2(r.final, "limit_lowest", obs.Labels{}); lim <= lowest || lim != tierRLimitConns ||
		ev2(r.final, "limit_increases", obs.Labels{}) < lim-lowest {
		t.Fatalf("the adaptive limit did not recover after the lock was released: it ended at %d of %d, its lowest was %d", lim, tierRLimitConns, lowest)
	}
	if r.floodOK == 0 {
		t.Fatal("the flooder was never served")
	}
}

func ev2(s obs.InstanceSnapshot, metric string, l obs.Labels) int64 {
	return s.Value(obs.ComponentAdmission, metric, l)
}

// TestTierRHeadline3QuietP99FIFOAgainstTheFullStack proves against real PostgreSQL
// that the full stack beats a single FIFO queue on quiet-tenant p99 by at least
// tierRHeadlineMargin under both timeout and control-law rules. Each rule gets
// up to three attempts and passes as soon as one meets the ratio, while the
// quiet completion count check must hold on every attempt.
func TestTierRHeadline3QuietP99FIFOAgainstTheFullStack(t *testing.T) {
	env := tierR(t)
	tierRLimitPrepare(t, env)
	for _, rule := range []string{"timeout", "control-law"} {
		var attempts []string
		met := false
		for attempt := 1; attempt <= tierRHeadlineAttempts && !met; attempt++ {
			fifo, full := tierRHeadline3Arms(t, env, rule)
			line := fmt.Sprintf("attempt %d: quiet p99 %v behind one FIFO, %v with the full stack (%.1fx); quiet ok %d / %d of %d",
				attempt, fifo.p99(), full.p99(), float64(fifo.p99())/float64(max(full.p99(), 1)), fifo.quietOK, full.quietOK, tierRLimitQuietSteps)
			t.Logf("headline 3 (%s) %s", rule, line)
			if full.quietOK != tierRLimitQuietSteps {
				t.Fatalf("%s: attempt %d: the full stack served the quiet tenant %d of %d times", rule, attempt, full.quietOK, tierRLimitQuietSteps)
			}
			attempts = append(attempts, line)
			met = fifo.p99() >= tierRHeadlineMargin*full.p99()
		}
		if !met {
			t.Fatalf("%s: the FIFO arm's quiet p99 is not %d times the full stack's in any of %d attempts:\n%s", rule, tierRHeadlineMargin,
				tierRHeadlineAttempts, strings.Join(attempts, "\n"))
		}
	}
}

func tierRHeadline3Arms(t *testing.T, env *RealEnv, rule string) (tierRLimitResult, tierRLimitResult) {
	opts := tierRLimitOpts("", rule, 2)
	fifo := tierRLimitRun(t, env, startInProcessWith(t, env, opts, func(pc *proxy.Config) {
		pc.Admission = admission.Config{}
		pc.Limit = admission.LimitConfig{}
	}), "", true, false)
	full := tierRLimitRun(t, env, gateway(t, env, opts), "", true, false)
	return fifo, full
}
