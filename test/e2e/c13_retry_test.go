package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nickstrad/mini-gateway/internal/retry"
)

// TestScenarioFleetRetryStorm proves divided retry floors bound fleet retry draw
// within the fleet floor and per-window cap while preventing duplicate writes, and
// an undivided floor exceeds the fleet floor.
func TestScenarioFleetRetryStorm(t *testing.T) {
	skipFleetShort(t)
	t.Parallel()
	for _, seed := range fleetSeedList(t) {
		t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
			r := runFleetReplayed(t, FleetRetrySpec(FleetArm{}), seed)
			if err := checkFleetRetry(r); err != nil {
				t.Fatalf("%v\n%s\n%s", err, FleetRetrySummary(r), fleetReplay(r.Spec.Scenario, "", seed))
			}
			u := runFleetArm(t, FleetRetrySpec(FleetArm{Name: "undivided", Undivided: true}), seed)
			if err := checkFleetRetryPerInstance(u); err != nil {
				t.Fatalf("undivided arm, per instance: %v\n%s", err, FleetRetrySummary(u))
			}
			if checkFleetFloor(u) == nil || checkFleetRetry(u) == nil || u.Retry.FloorDraw <= u.Retry.FleetFloorTenths() {
				t.Fatalf("ablation: every instance given the whole fleet floor drew %d tenths, within the fleet floor %d\n%s", u.Retry.FloorDraw,
					u.Retry.FleetFloorTenths(), FleetRetrySummary(u))
			}
			t.Log(fleetRetryRow(r, u))
		})
	}
}

// TestCanaryFleetRetryStormCatchesAPolicyThatIgnoresReached proves checkFleetRetry
// catches retry.PlantIgnoreReached retrying a non-retryable error row.
func TestCanaryFleetRetryStormCatchesAPolicyThatIgnoresReached(t *testing.T) {
	if testing.Short() {
		t.Skip("three-instance canary: runs in the full test set, not under -short")
	}
	t.Parallel()
	r, err := RunFleet(FleetRetrySpec(FleetArm{Name: "plant-reached", RetryPlant: retry.PlantIgnoreReached}), 1, "", "")
	if err != nil {
		t.Fatal(err)
	}
	err = checkFleetRetry(r)
	if err == nil || !strings.Contains(err.Error(), "retries on error rows that never allow one") {
		t.Fatalf("the fleet retry storm with the reached-no condition removed: %v\n%s", err, FleetRetrySummary(r))
	}
}
