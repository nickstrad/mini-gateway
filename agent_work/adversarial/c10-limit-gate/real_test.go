package adv_test

import (
	"fmt"
	"github.com/nickstrad/mini-gateway/test/e2e"
	"os"
	"os/exec"
	"sort"
	"sync"
	"testing"
	"time"
)

// Independent real workload: 60 quiet requests at 50/s and 6,000 offered
// flood requests at 5,000/s. Workers are preconnected; offer drops are counted.
// Cases change ordering: flood first, quiet first, and control-law scheduling.
type realResult struct {
	ok, failed, dropped int
	lat                 []time.Duration
}

func realArm(t *testing.T, env *e2e.RealEnv, flood, quietFirst bool, rule string) realResult {
	t.Helper()
	g, e := env.StartGateway(e2e.GatewayOpts{Scenario: fmt.Sprintf("adv-%s-%v-%v", rule, flood, quietFirst), Conns: 16, QueueCap: 128, Tenants: 2, MaxClients: 256, MaxStartup: 256, Queue: map[string]any{"rule": rule, "interval": "500ms", "tenant_capacity": 64}, Limit: map[string]any{"threshold": "50ms"}})
	if e != nil {
		t.Fatal(e)
	}
	defer g.Stop()
	q := make([]*e2e.RealClient, 4)
	var f []*e2e.RealClient
	connect := func(tenant, n int) []*e2e.RealClient {
		cs := make([]*e2e.RealClient, n)
		for i := range cs {
			cs[i], e = env.Dial(g, tenant, false)
			if e != nil {
				t.Fatal(e)
			}
			deferDummy := cs[i]
			t.Cleanup(deferDummy.Close)
		}
		return cs
	}
	if quietFirst {
		q = connect(1, 4)
	}
	if flood {
		f = connect(0, 64)
	}
	if !quietFirst {
		q = connect(1, 4)
	}
	lock, e := env.Super()
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Close()
	var wg sync.WaitGroup
	var mu sync.Mutex
	result := realResult{}
	start := time.Now().Add(30 * time.Millisecond)
	launch := func(cs []*e2e.RealClient, count int, interval time.Duration, quiet bool) {
		capacity := len(cs)
		if quiet {
			capacity = count
		}
		jobs := make(chan time.Time, capacity)
		for _, c := range cs {
			wg.Add(1)
			go func(c *e2e.RealClient) {
				defer wg.Done()
				for at := range jobs {
					out := c.Query("SELECT id FROM adv_c10_stall WHERE id=1")
					if quiet {
						mu.Lock()
						if e2e.HasToken(out, "E:") || e2e.HasToken(out, "closed:") {
							result.failed++
						} else {
							result.ok++
							result.lat = append(result.lat, time.Since(at))
						}
						mu.Unlock()
					}
				}
			}(c)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(jobs)
			for i := 0; i < count; i++ {
				at := start.Add(time.Duration(i) * interval)
				time.Sleep(time.Until(at))
				select {
				case jobs <- at:
				default:
					if quiet {
						mu.Lock()
						result.dropped++
						mu.Unlock()
					}
				}
			}
		}()
	}
	launch(q, 60, 20*time.Millisecond, true)
	if flood {
		launch(f, 6000, 200*time.Microsecond, false)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		time.Sleep(time.Until(start.Add(400 * time.Millisecond)))
		out := lock.Query("BEGIN; LOCK TABLE adv_c10_stall IN ACCESS EXCLUSIVE MODE")
		if e2e.HasToken(out, "E:") {
			mu.Lock()
			result.failed += 1000
			mu.Unlock()
			return
		}
		time.Sleep(200 * time.Millisecond)
		lock.Query("ROLLBACK")
	}()
	wg.Wait()
	sort.Slice(result.lat, func(i, j int) bool { return result.lat[i] < result.lat[j] })
	return result
}
func realAttack(t *testing.T, quietFirst bool, rule string, s int64) {
	seed(t, s)
	if os.Getenv("ADV_LONG") != "1" {
		t.Skip("ADV_LONG=1: real Postgres paired arms")
	}
	if out, e := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); e != nil {
		t.Skipf("real Postgres unavailable: %v %s", e, out)
	}
	dir := localTemp(t)
	t.Setenv("TMPDIR", dir)
	setup, e := e2e.StartRealEnv(fmt.Sprintf("adv-c10-%d-%d", os.Getpid(), s), dir)
	if setup != nil {
		defer setup.Close()
	}
	if e != nil {
		t.Fatalf("real environment: %v", e)
	}
	if e = setup.Env.Exec("CREATE TABLE adv_c10_stall(id int PRIMARY KEY)", "INSERT INTO adv_c10_stall VALUES (1)", "GRANT SELECT ON adv_c10_stall TO gateway"); e != nil {
		t.Fatal(e)
	}
	alone := realArm(t, setup.Env, false, quietFirst, rule)
	busy := realArm(t, setup.Env, true, quietFirst, rule)
	t.Logf("alone=%+v busy=%+v", alone, busy)
	if alone.ok != 60 {
		t.Fatalf("baseline invalid: %+v", alone)
	}
	if busy.ok != 60 || busy.failed != 0 || busy.dropped != 0 {
		t.Fatalf("B success not >99%%: %+v", busy)
	}
	if busy.lat[len(busy.lat)-1] > 2*alone.lat[len(alone.lat)-1] {
		t.Fatalf("B p99=%s alone=%s exceeds 2x", busy.lat[len(busy.lat)-1], alone.lat[len(alone.lat)-1])
	}
}
func TestAdv_8_FloodConnectionsEstablishedFirst(t *testing.T) { realAttack(t, false, "timeout", 801) }
func TestAdv_8_QuietConnectionsEstablishedFirst(t *testing.T) { realAttack(t, true, "timeout", 802) }
func TestAdv_8_ControlLawWithLock(t *testing.T)               { realAttack(t, true, "control-law", 803) }
