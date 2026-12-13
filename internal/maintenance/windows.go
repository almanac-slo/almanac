// Package maintenance plans exclusion windows and compiles coverage.
package maintenance

import (
	"context"
	"slices"
	"time"

	"github.com/almanac-slo/almanac/internal/datasource"
	"github.com/almanac-slo/almanac/internal/sli"
	"github.com/almanac-slo/almanac/internal/slo"
)

// Budgets are supplied by the admitted caller, never inferred from queue depth.
type WindowLimits struct {
	MaxSourceHours, MaxRawRows, MaxFragments int
}

type PlannedWindow struct {
	Input              slo.WindowInput
	FullStart, FullEnd time.Time
	Edges              []slo.WindowRange
}

type WindowPlan struct {
	Windows     []PlannedWindow
	SourceHours []time.Time
	Edges       []slo.WindowRange
	Limits      WindowLimits
}

func PlanWindows(ctx context.Context, inputs []slo.WindowInput, limits WindowLimits) (WindowPlan, error) {
	var empty WindowPlan
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	if len(inputs) == 0 {
		return empty, nil
	}
	if limits.MaxSourceHours < 0 || limits.MaxRawRows <= 0 || limits.MaxFragments <= 0 {
		return empty, slo.ErrOperationalResource
	}
	if len(inputs) > slo.WindowBatchLimit {
		return empty, slo.ErrOperationalResource
	}
	for _, input := range inputs {
		if input.Cadence < time.Duration(datasource.MinimumPollingInterval)*time.Second || input.Cadence > time.Duration(datasource.MaximumPollingInterval)*time.Second || input.Cadence%time.Second != 0 || !ValidTime(input.At.UTC()) || input.Now.IsZero() || !representable(input.Now) || !sli.FloorBoundary(input.At, input.Cadence).Equal(input.At) || len(input.Observations) > 0 || len(input.Exclusions) > 0 {
			return empty, slo.ErrInvalidCalculation
		}
		for _, at := range []time.Time{input.ValidFrom, input.SliValidFrom, input.RetentionStart} {
			if !at.IsZero() && !representable(at) {
				return empty, slo.ErrInvalidCalculation
			}
		}
		if !input.CompatibleWith(inputs[0]) {
			return empty, slo.ErrInvalidCalculation
		}
	}
	plan := WindowPlan{Limits: limits, Windows: make([]PlannedWindow, len(inputs))}
	full := make([]slo.WindowRange, 0, len(inputs))
	for i, input := range inputs {
		start, end, edges := slo.SplitWindow(input)
		if start.Before(end) {
			full = append(full, slo.WindowRange{Start: start, End: end})
		}
		plan.Edges = append(plan.Edges, edges...)
		plan.Windows[i] = PlannedWindow{Input: input, FullStart: start, FullEnd: end, Edges: edges}
	}
	full = mergeRanges(full)
	plan.Edges = mergeRanges(plan.Edges)
	var hours int
	for _, span := range full {
		// A union of many admitted windows can exceed a signed Duration. Exact
		// microsecond differences keep the pre-allocation admission check honest.
		count := (uint64(span.End.UnixMicro()) - uint64(span.Start.UnixMicro())) / uint64(time.Hour.Microseconds())
		if count > uint64(limits.MaxSourceHours-hours) {
			return empty, slo.ErrOperationalResource
		}
		hours += int(count)
	}
	plan.SourceHours = make([]time.Time, 0, hours)
	for _, span := range full {
		for at := span.Start; at.Before(span.End); at = at.Add(time.Hour) {
			if len(plan.SourceHours)%64 == 0 {
				if err := ctx.Err(); err != nil {
					return empty, err
				}
			}
			plan.SourceHours = append(plan.SourceHours, at)
		}
	}
	return plan, nil
}

func mergeRanges(spans []slo.WindowRange) []slo.WindowRange {
	if len(spans) < 2 {
		return spans
	}
	slices.SortFunc(spans, func(a, b slo.WindowRange) int {
		if order := a.Start.Compare(b.Start); order != 0 {
			return order
		}
		return a.End.Compare(b.End)
	})
	merged := spans[:0]
	for _, span := range spans {
		if len(merged) == 0 || span.Start.After(merged[len(merged)-1].End) {
			merged = append(merged, span)
			continue
		}
		last := &merged[len(merged)-1]
		if span.End.After(last.End) {
			last.End = span.End
		}
	}
	return merged
}

func representable(at time.Time) bool {
	return at.Nanosecond()%1000 == 0 && time.UnixMicro(at.UnixMicro()).Equal(at)
}

func ValidTime(at time.Time) bool {
	_, offset := at.Zone()
	return !at.IsZero() && at.Year() >= 1970 && at.Year() <= 9999 && offset == 0 && at.Nanosecond() == 0
}
