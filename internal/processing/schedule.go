// Package processing schedules bounded backend work outside database transactions.
package processing

import (
	"context"
	"time"
)

// Run starts immediately. Recheck at least once a second for newly admitted work.
func Run(ctx context.Context, turn func(context.Context) time.Time) {
	for ctx.Err() == nil {
		next := turn(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(min(time.Second, time.Until(next))):
		}
	}
}

// Every preserves the ticker cadence even when a turn takes most of an interval.
func Every(ctx context.Context, interval time.Duration, turn func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		turn(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
