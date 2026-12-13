package slo

import (
	"errors"
	"time"

	"github.com/almanac-slo/almanac/internal/sli"
)

const WindowBatchLimit = 960

var ErrOperationalResource = errors.New("storage: operational resource limit")

type WindowRange struct{ Start, End time.Time }

func (input WindowInput) ValidGeometry() bool {
	return input.Cadence > 0 && input.Duration > 0 && input.Duration%input.Cadence == 0 && !input.At.IsZero()
}

func (input WindowInput) CompatibleWith(first WindowInput) bool {
	return input.ValidGeometry() && input.Now.Equal(first.Now) && input.Cadence == first.Cadence
}

// Whole-hour sums are safe only when both boundaries also lie on the source
// cadence. The common grid leaves at most 7,200 raw intervals in both edges,
// even for a cadence that does not divide an hour or exceeds an hour.
func AggregateBounds(start, end time.Time, cadence time.Duration) (time.Time, time.Time) {
	a, b := time.Hour, cadence
	for b != 0 {
		a, b = b, a%b
	}
	grid := time.Hour / a * cadence
	return sli.CeilBoundary(start, grid), sli.FloorBoundary(end, grid)
}

// SplitWindow returns whole hours on the cadence grid and up to two raw edges.
func SplitWindow(input WindowInput) (time.Time, time.Time, []WindowRange) {
	start := input.At.Add(-input.Duration)
	for _, bound := range []time.Time{input.ValidFrom, input.SliValidFrom, input.RetentionStart} {
		if bound.After(start) {
			start = bound
		}
	}
	start = sli.CeilBoundary(start, input.Cadence)
	if start.After(input.At) {
		start = input.At
	}
	fullStart, fullEnd := AggregateBounds(start, input.At, input.Cadence)
	var edges []WindowRange
	addEdge := func(from, to time.Time) {
		if !from.Before(to) {
			return
		}
		edges = append(edges, WindowRange{from, to})
	}
	if fullStart.After(fullEnd) {
		fullStart, fullEnd = input.At, input.At
		addEdge(start, input.At)
	} else {
		addEdge(start, fullStart)
		addEdge(fullEnd, input.At)
	}
	return fullStart, fullEnd, edges
}
