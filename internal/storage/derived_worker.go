package storage

import (
	"context"
	"log/slog"
	"time"

	"github.com/almanac-slo/almanac/internal/processing"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
)

// DerivedWork tracks metrics deadlines across source and current calculation turns.
func (r *Runtime) DerivedWork(logger *slog.Logger, clock func() time.Time) func(context.Context) time.Time {
	var nextMetrics time.Time
	return func(ctx context.Context) time.Time {
		var nextDue time.Time
		nextMetrics, nextDue = r.runDerivedTurn(ctx, logger, clock, nextMetrics)
		return nextDue
	}
}

// runDerivedTurn returns the next metrics deadline and scheduler wakeup.
func (r *Runtime) runDerivedTurn(ctx context.Context, logger *slog.Logger, clock func() time.Time, nextMetrics time.Time) (time.Time, time.Time) {
	if profile := r.maintenanceConsumers.Load(); profile != nil && profile.pauseSource != nil && profile.pauseSource() {
		return nextMetrics, clock().UTC().Add(time.Second)
	}
	work := processing.DerivedWork{
		Due: func(now, metricsAt time.Time) (processing.Due, error) {
			due, err := r.readDerivedDue(ctx, now, metricsAt)
			if err != nil && ctx.Err() == nil {
				logger.ErrorContext(ctx, "derived scheduling failed", "error", derivedErrorDetail(err))
			}
			return due, err
		},
		Rebuild: func() bool {
			count, sourceErr := r.rebuildDerivedBatch(ctx, clock)
			if sourceErr != nil && ctx.Err() == nil && !derivedTemporary(ctx, sourceErr) {
				r.metrics.preparationErrors[0].Add(1)
				logger.ErrorContext(ctx, "derived aggregate rebuild failed", "error", derivedErrorDetail(sourceErr))
			}
			return count == 100 && sourceErr == nil
		},
		Refresh: func() {
			if err := r.refreshCurrentProjections(ctx, clock); err != nil && ctx.Err() == nil && !derivedTemporary(ctx, err) {
				logger.ErrorContext(ctx, "current SLO preparation failed", "error", derivedErrorDetail(err))
			}
		},
		Sample: func(now time.Time) {
			if err := r.sampleDerivedMetrics(ctx, now); err != nil && ctx.Err() == nil {
				logger.ErrorContext(ctx, "derived metrics sampling failed", "error", derivedErrorDetail(err))
			}
		},
		Repair: func() {
			if r.claimReceiptRepair(clock().UTC()) {
				if _, err := r.repairCanonicalReceipt(ctx); err != nil && ctx.Err() == nil && !derivedTemporary(ctx, err) {
					logger.ErrorContext(ctx, "canonical receipt repair failed", "error", derivedErrorDetail(err))
				}
			}
		},
	}
	return work.Turn(ctx, clock, nextMetrics)
}

func (r *Runtime) readDerivedDue(ctx context.Context, now, metricsAt time.Time) (processing.Due, error) {
	conn, err := r.Acquire(ctx, DerivedTraffic)
	if err != nil {
		return processing.Due{}, err
	}
	defer conn.Release()
	due, err := dbgen.New(conn).ReadDerivedDue(ctx, dbgen.ReadDerivedDueParams{Now: timestamp(now), CalculationVersion: operationalCalculationVersion, MetricsAt: timestamp(metricsAt)})

	return processing.Due{Aggregate: due.AggregateDue, Current: due.CurrentDue, Metrics: due.MetricsDue, Next: due.NextDue.Time}, err
}
