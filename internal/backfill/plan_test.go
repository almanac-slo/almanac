package backfill

import (
	"testing"
	"time"
)

func TestBackfillRecoveryLookback(t *testing.T) {
	for _, tc := range []struct{ configured, days int }{
		{0, 30}, {7, 7}, {30, 30}, {90, 30}, {1, 1},
	} {
		want := time.Duration(tc.days) * 24 * time.Hour
		if got := RecoveryLookback(tc.configured); got != want {
			t.Errorf("retention %d: got %s, want %s", tc.configured, got, want)
		}
	}
}

func TestSweepBoundsEmptyAndBusyPages(t *testing.T) {
	var recent, retained int
	err := Sweep(func(scan string, budget int) (int, bool, error) {
		if scan == "recent" {
			recent++
			return 0, false, nil
		}
		retained += min(budget, 120)
		return min(budget, 120), false, nil
	})
	if err != nil || recent != 32 || retained != 500 {
		t.Fatalf("recent pages %d, retained intervals %d, err %v", recent, retained, err)
	}
}
