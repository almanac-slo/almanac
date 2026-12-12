package processing

import (
	"context"
	"time"
)

type Due struct {
	Aggregate, Current, Metrics bool
	Next                        time.Time
}

type DerivedWork struct {
	Due     func(now, metricsAt time.Time) (Due, error)
	Rebuild func() bool
	Refresh func()
	Sample  func(time.Time)
	Repair  func()
}

// Turn rechecks current deadlines after the source connection is released,
// even if a rebuild failed. Full batches yield to metrics before draining more.
func (work DerivedWork) Turn(ctx context.Context, clock func() time.Time, nextMetrics time.Time) (time.Time, time.Time) {
	now := clock().UTC()
	due, err := work.Due(now, nextMetrics)
	if err != nil {
		return nextMetrics, now.Add(time.Second)
	}
	more := false
	if due.Aggregate {
		more = work.Rebuild()
		now = clock().UTC()
		due, err = work.Due(now, nextMetrics)
		if err != nil {
			return nextMetrics, now.Add(time.Second)
		}
	}
	if due.Current {
		work.Refresh()
	}
	if due.Metrics {
		work.Sample(now)
		nextMetrics = now.Add(30 * time.Second)
	}
	if ctx.Err() == nil {
		work.Repair()
	}
	if more {
		return nextMetrics, now
	}
	if minimum := now.Add(10 * time.Millisecond); minimum.After(due.Next) {
		return nextMetrics, minimum
	}
	return nextMetrics, due.Next
}
