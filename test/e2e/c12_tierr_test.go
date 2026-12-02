package e2e

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nickstrad/mini-gateway/internal/obs"
	"github.com/nickstrad/mini-gateway/internal/proxy"
)

const (
	tierRRetryClients  = 12
	tierRRetryWarm     = time.Second
	tierRRetryErrors   = 3 * time.Second
	tierRRetryRecover  = 3 * time.Second
	tierRRetrySettle   = 1500 * time.Millisecond
	tierRRetryFastShed = 500 * time.Millisecond
	tierRRetryAttempts = 6
	tierRRetryStorms   = 5

	tierRRetryKillGapMin = 50 * time.Millisecond
	tierRRetryKillGapMax = 150 * time.Millisecond
)

const (
	splitMixGamma     = 0x9e3779b97f4a7c15
	stormSeedStep     = 0xd1b54a32d192ed03
	tierRStormSeedEnv = "MG_RETRY_STORM_SEED"
)

func splitMix(z uint64) uint64 {
	z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
	z = (z ^ z>>27) * 0x94d049bb133111eb
	return z ^ z>>31
}

type killGaps struct{ state uint64 }

func newKillGaps(seed uint64) *killGaps { return &killGaps{state: seed} }

func (g *killGaps) next64() uint64 {
	g.state += splitMixGamma
	return splitMix(g.state)
}

func (g *killGaps) next() time.Duration {
	span := uint64(tierRRetryKillGapMax - tierRRetryKillGapMin + 1)
	return tierRRetryKillGapMin + time.Duration(g.next64()%span)
}

func tierRStormSeed(first uint64, n int) uint64 {
	seed := first
	for range n - 1 {
		seed = splitMix(seed ^ stormSeedStep)
	}
	return seed
}

func tierRStormFirstSeed(replay string, clock int64) (uint64, error) {
	if replay == "" {
		return uint64(clock), nil
	}
	seed, err := strconv.ParseUint(replay, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s=%q is not a seed: %w", tierRStormSeedEnv, replay, err)
	}
	return seed, nil
}

func tierRArmTry(getenv func(string) string, clock func() int64, storm func(n int, seed uint64) stormTry) (func(n int) stormTry, error) {
	first, err := tierRStormFirstSeed(getenv(tierRStormSeedEnv), clock())
	if err != nil {
		return nil, err
	}
	return func(n int) stormTry { return storm(n, tierRStormSeed(first, n)) }, nil
}

type tierROp struct {
	client, n int
	ok        bool
	start     time.Time
	attempts  int
}

type tierRStorm struct {
	mu      sync.Mutex
	ops     []tierROp
	slow    []string
	codes   map[string]int
	kills   int
	started time.Time
}

func (s *tierRStorm) add(o tierROp) {
	s.mu.Lock()
	s.ops = append(s.ops, o)
	s.mu.Unlock()
}

func (s *tierRStorm) code(c string, d time.Duration) {
	s.mu.Lock()
	s.codes[c]++
	if (c == "53M01" || c == "53M03") && d > tierRRetryFastShed {
		s.slow = append(s.slow, fmt.Sprintf("%s after %v", c, d))
	}
	s.mu.Unlock()
}

func errCode(tokens []string) string {
	for _, tok := range tokens {
		if rest, ok := strings.CutPrefix(tok, "E:"); ok {
			return rest[strings.LastIndex(rest, ":")+1:]
		}
	}
	for _, tok := range tokens {
		if strings.HasPrefix(tok, "closed") {
			return "closed"
		}
	}
	return ""
}

func (s *tierRStorm) client(env *RealEnv, g *Gateway, tag string, idx int, end time.Time) {
	var c *RealClient
	dial := func() bool {
		var err error
		c, err = env.Dial(g, idx%2, false)
		return err == nil
	}
	if !dial() {
		return
	}
	defer func() {
		if c != nil {
			c.Close()
		}
	}()
	for n := 0; time.Now().Before(end); n++ {
		o := tierROp{client: idx, n: n, start: time.Now()}
		sql := fmt.Sprintf("INSERT INTO marks (client, round, txid, at) VALUES (%d, %d, 0, 'retry-%s')", idx, n, tag)
		for o.attempts < tierRRetryAttempts {
			o.attempts++
			sent := time.Now()
			code := errCode(c.Query(sql))
			if code == "" {
				o.ok = true
				break
			}
			s.code(code, time.Since(sent))
			if code == "closed" || code == "08007" || strings.HasPrefix(code, "08") && code != "08006" {
				c.Close()
				if !dial() {
					s.add(o)
					return
				}
				break
			}
			if code != "53M01" && code != "53M03" && code != "08006" {
				break
			}
			time.Sleep(time.Millisecond)
		}
		s.add(o)
		time.Sleep(10 * time.Millisecond)
	}
}

func (s *tierRStorm) killer(env *RealEnv, from, until time.Time, gaps *killGaps, n *int) {
	time.Sleep(time.Until(from))
	sup, err := env.Super()
	if err != nil {
		return
	}
	defer sup.Close()
	for time.Now().Before(until) {
		got := sup.Query("SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE usename = '" + RealBackendUser +
			"' AND pid <> pg_backend_pid() AND random() < 0.3")
		for _, tok := range got {
			if v, ok := strings.CutPrefix(tok, "D:"); ok {
				var k int
				fmt.Sscan(v, &k)
				*n += k
			}
		}
		time.Sleep(gaps.next())
	}
}

func tierRRetryRun(t *testing.T, env *RealEnv, tag string, retry map[string]any, seed uint64) (*tierRStorm, obs.InstanceSnapshot) {
	t.Helper()
	g := gateway(t, env, GatewayOpts{Scenario: "tierr-retry-storm", Conns: 4, QueueCap: 64, Tenants: 2, Retry: retry})
	s := &tierRStorm{codes: map[string]int{}, started: time.Now()}
	end := s.started.Add(tierRRetryWarm + tierRRetryErrors + tierRRetryRecover)
	var wg sync.WaitGroup
	for i := range tierRRetryClients {
		wg.Add(1)
		go func() { defer wg.Done(); s.client(env, g, tag, i, end) }()
	}
	s.killer(env, s.started.Add(tierRRetryWarm), s.started.Add(tierRRetryWarm+tierRRetryErrors), newKillGaps(seed), &s.kills)
	wg.Wait()
	return s, stopAndRead(t, env, g, "tierr-retry-storm")
}

type stormTry struct {
	hit        bool
	kills, ops int
	codes      map[string]int
}

func untilStormHits(storms int, logf func(string, ...any), try func(n int) stormTry) error {
	var last stormTry
	for n := 1; n <= storms; n++ {
		last = try(n)
		if last.hit {
			return nil
		}
		next := ""
		if n < storms {
			next = "; repeating with a fresh gateway and storm"
		}
		logf("storm %d of %d: %d kills, %d operations, no statement lost in flight%s", n, storms, last.kills, last.ops, next)
	}
	return fmt.Errorf("no statement was lost in flight during the faults (codes %v) in %d storms: the storm tested nothing", last.codes, storms)
}

func tierRRetryStorm(t *testing.T, env *RealEnv, arm string, retry map[string]any, n int, seed uint64) stormTry {
	t.Helper()
	tag := fmt.Sprintf("%s-%d", arm, n)
	t.Logf("%s: kill gap seed %d; REPLAY: %s=%d MG_TIER_R=1 go test -count=1 -v -run '^TestTierRRetryStorm$/^%s$' ./test/e2e (needs Docker; storm 1 of the arm draws these gaps)", tag, seed, tierRStormSeedEnv, seed, arm)
	s, final := tierRRetryRun(t, env, tag, retry, seed)
	sup, err := env.Super()
	if err != nil {
		t.Fatal(err)
	}
	defer sup.Close()
	dup := sup.Query("SELECT count(*) FROM (SELECT client, round FROM marks WHERE at = 'retry-" + tag + "' GROUP BY client, round HAVING count(*) > 1) d")
	if !HasToken(dup, "D:0") {
		t.Fatalf("%s: a statement was applied twice: %v", tag, dup)
	}
	recoverFrom := s.started.Add(tierRRetryWarm + tierRRetryErrors + tierRRetrySettle)
	var ok, late, lateOK int
	for _, o := range s.ops {
		if o.ok {
			ok++
		}
		if o.start.After(recoverFrom) {
			late++
			if o.ok {
				lateOK++
			}
		}
	}
	t.Logf("%s: %d kills, %d operations, %d ok, codes %v; after the errors %d of %d ok", tag, s.kills, len(s.ops), ok, s.codes, lateOK, late)
	if s.kills == 0 || late == 0 || lateOK != late {
		t.Fatalf("%s: goodput did not return: %d of %d operations ok after the errors stopped (%d kills)", tag, lateOK, late, s.kills)
	}
	if len(s.slow) > 0 {
		t.Fatalf("%s: refusals were slow: %v", tag, s.slow)
	}
	none := obs.Labels{}
	attempts, retries := final.Value(obs.ComponentRetry, "attempts", none), final.Value(obs.ComponentRetry, "retries", none)
	floor := final.Value(obs.ComponentRetry, "budget_floor", none)
	forwards := ev(final, "stage_passed", obs.Labels{Mode: "forward"})
	refusedAtForward := ev(final, "retry_ends", obs.Labels{Outcome: proxy.RetryEndBreaker.String()})
	if forwards < attempts || forwards > attempts+retries-refusedAtForward || 10*retries > attempts+floor {
		t.Fatalf("%s: forwards %d attempts %d retries %d (%d refused at the forward) floor %d", tag, forwards, attempts, retries, refusedAtForward, floor)
	}
	if retry == nil && retries != 0 {
		t.Fatalf("%s: %d retries with the policy off", tag, retries)
	}
	if err := realConservation(final); err != nil {
		t.Fatalf("%s: %v", tag, err)
	}
	return stormTry{hit: final.Value(obs.ComponentRetry, "offered", none) > 0, kills: s.kills, ops: len(s.ops), codes: s.codes}
}

// TestTierRRetryStorm proves against live Postgres 17 that terminating 30% of
// backends leaves zero duplicate writes, bounds forwards within the budget,
// keeps refusals fast, and restores full goodput under both off and on policies.
func TestTierRRetryStorm(t *testing.T) {
	env := tierR(t)
	if err := env.Exec("DELETE FROM marks WHERE at LIKE 'retry-%'"); err != nil {
		t.Fatal(err)
	}
	for _, arm := range []struct {
		name  string
		retry map[string]any
	}{{"off", nil}, {"on", map[string]any{"policy": "pre-forward-once", "bucket_cap": 20, "floor": 4}}} {
		t.Run(arm.name, func(t *testing.T) {
			try, err := tierRArmTry(os.Getenv, time.Now().UnixNano, func(n int, seed uint64) stormTry {
				return tierRRetryStorm(t, env, arm.name, arm.retry, n, seed)
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := untilStormHits(tierRRetryStorms, t.Logf, try); err != nil {
				t.Fatal(err)
			}
		})
	}
}
