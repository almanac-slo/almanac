// Package backfill plans historical recovery independently of database leases.
package backfill

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/almanac-slo/almanac/internal/sli"
)

var (
	ErrRange              = errors.New("backfill requires an aligned, settled range within retained measurement history")
	ErrEarlierUnavailable = errors.New("earlier history requires the original active measurement definition")
	ErrEarlierChanged     = errors.New("earlier history changed; preview the range again")
	ErrEarlierRange       = errors.New("choose an earlier range within retention that reaches the start of existing measurement history")
)

type Request struct {
	SLIID, DatasourceID                                 string
	Revision, SourceVersion                             int64
	Start, End, ValidFrom                               time.Time
	CadenceSeconds, DelaySeconds, RetentionDays         int
	Active, CanBackfill, Preview, IncludeEarlierHistory bool
	EarlierHistoryContext                               string
}

type Bounds struct {
	Start, End, ExpectedStart, RecoveryStart, EarlierFrom, EarlierUntil time.Time
	EarlierContext                                                      string
}

func PlanRange(input Request, now time.Time) (Bounds, error) {
	start, end := input.Start.UTC(), input.End.UTC()
	cadence := time.Duration(input.CadenceSeconds) * time.Second
	latestSettled := sli.FloorBoundary(now.Add(-time.Duration(input.DelaySeconds)*time.Second), cadence)
	if !start.Before(end) || end.Sub(start) > 30*24*time.Hour ||
		end.After(latestSettled) || !start.Equal(sli.FloorBoundary(start, cadence)) || !end.Equal(sli.FloorBoundary(end, cadence)) {
		return Bounds{}, ErrRange
	}
	expectedStart := sli.CeilBoundary(input.ValidFrom, cadence)
	recoveryStart := sli.CeilBoundary(now.Add(-RecoveryLookback(input.RetentionDays)), cadence)
	var earlierFrom, earlierUntil time.Time
	var earlierContext string
	if input.IncludeEarlierHistory {
		if input.Revision != 1 || !input.Active || !input.CanBackfill {
			return Bounds{}, ErrEarlierUnavailable
		}
		earlierFrom, earlierUntil = start, input.ValidFrom.UTC()
		if recoveryStart.After(start) {
			earlierFrom = recoveryStart
		}
		if !earlierFrom.Before(expectedStart) || end.Before(expectedStart) {
			return Bounds{}, ErrEarlierRange
		}
		contextDigest := sha256.Sum256(fmt.Appendf(nil, "%s/%s/%d/%s/%s/%s/%s", input.SLIID, input.DatasourceID, input.SourceVersion,
			input.ValidFrom.UTC().Format(time.RFC3339Nano), start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano), earlierFrom.Format(time.RFC3339Nano)))
		earlierContext = hex.EncodeToString(contextDigest[:])
		if !input.Preview && input.EarlierHistoryContext != earlierContext {
			return Bounds{}, ErrEarlierChanged
		}
		expectedStart = start
	}
	return Bounds{start, end, expectedStart, recoveryStart, earlierFrom, earlierUntil, earlierContext}, nil
}

func RecoveryLookback(configuredDays int) time.Duration {
	if configuredDays <= 0 {
		configuredDays = 30
	}
	return time.Duration(min(configuredDays, 30)) * 24 * time.Hour
}

func ChunkSeconds(cadenceSeconds int) int {
	return min(86400/cadenceSeconds, 64) * cadenceSeconds
}

type Gap struct {
	Start     time.Time `json:"start"`
	End       time.Time `json:"end"`
	Intervals int       `json:"intervals"`
	State     string    `json:"state"`
}

type Plan struct {
	RecoveryStart    time.Time `json:"recovery_start"`
	RetentionDays    int       `json:"datasource_retention_days"`
	CadenceSeconds   int       `json:"cadence_seconds"`
	Covered          int       `json:"covered_intervals"`
	Eligible         int       `json:"eligible_intervals"`
	Automatic        int       `json:"automatic_intervals"`
	Manual           int       `json:"manual_intervals"`
	OutsideRetention int       `json:"outside_retention_intervals"`
	PreviousFailure  int       `json:"previous_failure_intervals"`
	Missing          int       `json:"missing_intervals"`
	GapCount         int       `json:"gap_count"`
	Chunks           int       `json:"chunk_count"`
	Gaps             []Gap     `json:"gaps"`
}

func (plan *Plan) Add(gap Gap) {
	switch gap.State {
	case "eligible":
		plan.Eligible += gap.Intervals
		step := ChunkSeconds(plan.CadenceSeconds) / plan.CadenceSeconds
		plan.Chunks += (gap.Intervals + step - 1) / step
	case "automatic":
		plan.Automatic += gap.Intervals
	case "manual":
		plan.Manual += gap.Intervals
	case "outside-retention":
		plan.OutsideRetention += gap.Intervals
	case "previous-failure":
		plan.PreviousFailure += gap.Intervals
	}
	plan.Missing += gap.Intervals
	plan.GapCount++
	if len(plan.Gaps) < 200 {
		plan.Gaps = append(plan.Gaps, gap)
	}
}

func ExpiredState(covered, intervals int) (state, reason string) {
	if covered == intervals {
		return "committed", ""
	}
	return "unavailable", "expired"
}

func FailureState(reason string) string {
	switch reason {
	case "authentication", "unsupported", "assignment_revoked":
		return "unavailable"
	default:
		return "retry-wait"
	}
}

func FailureReason(previous, code string) string {
	if previous == "" || previous == "expired" || code == "authentication" || code == "unsupported" {
		return code
	}
	return previous
}

// Sweep shares the budget across recent and retained discovery.
func Sweep(page func(string, int) (int, bool, error)) error {
	for _, sweep := range []string{"recent", "retained"} {
		// Share a 1,000-interval budget across both scans. Limit empty pages
		// too, so a large fleet cannot keep a sweep or its connection busy.
		remaining := 500
		for pages := 0; remaining > 0 && pages < 32; pages++ {
			examined, wrapped, err := page(sweep, remaining)
			if err != nil {
				return err
			}
			if wrapped {
				break
			}
			remaining -= examined
		}
	}
	return nil
}

func Page(now, validFrom time.Time, sweep string, budget, cadenceSeconds, delaySeconds, retentionDays int, next *time.Time) (start, end time.Time, continuation *time.Time) {
	cadence := time.Duration(cadenceSeconds) * time.Second
	since := now.Add(-24 * time.Hour)
	until := now.Add(-5 * time.Minute).Add(-time.Duration(delaySeconds) * time.Second)
	if sweep == "retained" {
		until = since
		since = now.Add(-RecoveryLookback(retentionDays))
	}
	lower := sli.CeilBoundary(since, cadence)
	if cutoff := sli.CeilBoundary(now.Add(-RecoveryLookback(retentionDays)), cadence); cutoff.After(lower) {
		lower = cutoff
	}
	if validFrom.After(lower) {
		lower = sli.CeilBoundary(validFrom, cadence)
	}
	end = sli.FloorBoundary(until, cadence)
	if next != nil && next.Before(end) {
		end = *next
	}
	// Scan newest gaps first and carry unused interval budget to the next SLI.
	start = end.Add(-time.Duration(budget) * cadence)
	if start.Before(lower) {
		start = lower
	}

	if start.After(lower) {
		continuation = &start
	}
	return start, end, continuation
}
