package adv_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestAdv_26_CrossProcessLong(t *testing.T) {
	if os.Getenv("ADV_LONG") != "1" {
		t.Skip("ADV_LONG=1")
	}
	if os.Getenv("ADV_REPLAY_CHILD") == "1" {
		r := run(t, spec(2), 1760)
		b, err := json.Marshal([]any{r.Clients, r.Engines()})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("fingerprint=%x\n", sha256.Sum256(b))
		return
	}
	t.Log("seed=1760")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var previous string
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		cmd := exec.CommandContext(ctx, exe, "-test.run=^TestAdv_26_CrossProcessLong$", "-test.timeout=40s", "-test.v")
		cmd.Env = append(os.Environ(), "ADV_REPLAY_CHILD=1")
		b, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("child %d: %v: %s", i, err, b)
		}
		fingerprint := ""
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "fingerprint=") {
				fingerprint = line
			}
		}
		if fingerprint == "" {
			t.Fatalf("child %d omitted fingerprint", i)
		}
		if i > 0 && fingerprint != previous {
			t.Fatalf("same seed in separate processes differs: %s vs %s", previous, fingerprint)
		}
		previous = fingerprint
	}
	t.Log(previous)
}
