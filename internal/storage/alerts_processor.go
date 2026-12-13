package storage

import (
	"context"
	"errors"
	"time"

	"github.com/almanac-slo/almanac/internal/alert"
	"github.com/almanac-slo/almanac/internal/processing"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
	"github.com/almanac-slo/almanac/internal/telemetry"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// All options are explicit internal admission inputs. The ordinary runtime owns
// registration and bounded defaults; this turn does not own its own lifecycle.
type alertProcessorOptions struct {
	MaxPolicies, Concurrency                   int
	Lease, Horizon, PendingRetry, FailureRetry time.Duration
	MaxAttempts                                int32
	Limits                                     alert.Limits
	Maintenance                                *alertMaintenanceOptions
}

// Nil retains the pre-adoption gate. These are explicit internal caller limits,
// not a production configuration/default or runtime registration.
type alertMaintenanceOptions struct {
	Windows     maintenanceWindowLimits
	Preparation maintenancePreparationLimits
}

type alertProcessorResult = processing.AlertResult

func (options alertProcessorOptions) validate() bool {
	if options.MaxPolicies <= 0 || options.MaxPolicies > 200 || options.Concurrency <= 0 || options.Concurrency > options.MaxPolicies || options.MaxAttempts <= 0 || options.Limits.MaxConditions <= 0 || options.Limits.MaxDecimalBytes <= 0 {
		return false
	}
	if m := options.Maintenance; m != nil && (m.Windows.MaxSourceHours < 0 || m.Windows.MaxRawRows <= 0 || m.Windows.MaxFragments <= 0 || m.Preparation.MaxRequests < 1 || m.Preparation.MaxRequests > derivedWindowBatchLimit || m.Preparation.MaxSourceHours < 1 || m.Preparation.MaxSourceHours > 10000) {
		return false
	}
	for _, duration := range []time.Duration{options.Lease, options.Horizon, options.PendingRetry, options.FailureRetry} {
		if duration <= 0 || duration%time.Microsecond != 0 {
			return false
		}
	}
	return true
}

// processAlertTick executes bounded waves, claiming only workers that can start
// now. PostgreSQL preserves ordered heads and one attempt per policy per tick.
func (r *Runtime) processAlertTick(ctx context.Context, tick time.Time, options alertProcessorOptions, clock func() time.Time) (alertProcessorResult, error) {
	ctx, span := telemetry.Tracer().Start(ctx, "alert.processor.turn")
	defer span.End()
	var total alertProcessorResult
	if tick.IsZero() || clock == nil || !options.validate() {
		return total, ErrAlertInvalid
	}
	return processing.ProcessAlerts(ctx, options.MaxPolicies, options.Concurrency,
		func(count int) ([]alertClaim, error) {
			return r.claimAlertWork(ctx, tick, normalizedAgentNow(clock), options.Lease, int32(count))
		},
		func(claim alertClaim) (string, error) {
			return r.processAlertClaim(ctx, claim, options, clock)
		})
}

func (r *Runtime) processAlertClaim(ctx context.Context, claim alertClaim, options alertProcessorOptions, clock func() time.Time) (string, error) {
	var prepared alertPreparedEvidence
	return processing.ProcessAlertClaim(ctx, processing.AlertWork{
		RecordGap: func() (bool, error) { return r.recordAlertGap(ctx, claim, clock, options.Horizon) },
		Pin: func() (time.Time, bool, error) {
			pinned, err := r.pinAlertCutoff(ctx, claim, clock)
			return pinned.Cutoff, pinned.SkippedBeforeActivation, err
		},
		Repeated: func(cutoff time.Time) (bool, error) {
			var cursor dbgen.AlmanacAlertCursor
			err := r.alertTransaction(ctx, func(ctx context.Context, _ pgx.Tx, q *dbgen.Queries) error {
				id, _ := canonicalUUID(claim.PolicyID)
				var err error
				cursor, err = q.ReadAlertCursor(ctx, dbgen.ReadAlertCursorParams{PolicyID: id, Revision: claim.Revision})
				return err
			})
			return cursor.LastCutoff.Valid && cursor.LastCutoff.Time.Equal(cutoff), err
		},
		RecordRepeat: func(cutoff time.Time) error { return r.recordAlertRepeatedCutoff(ctx, claim, cutoff, clock) },
		Prepare: func(cutoff time.Time) (bool, error) {
			var err error
			var maintenance *maintenanceWindowLimits
			if options.Maintenance != nil {
				maintenance = &options.Maintenance.Windows
			}
			prepared, err = r.readAlertEvidenceUsing(ctx, claim, cutoff, options.Limits, clock, maintenance)
			return options.Maintenance != nil && len(prepared.Preparation) > 0, err
		},
		PublishPending: func() error {
			return r.deferAlertMaintenanceWork(ctx, claim, prepared, options.Maintenance.Preparation, clock, options.PendingRetry)
		},
		Commit: func() error {
			_, err := r.commitAlertEvaluation(ctx, claim, prepared.Input, options.Limits, clock)
			return err
		},
		Defer:        func(reason string) error { return r.deferAlertWork(ctx, claim, clock, options.PendingRetry, reason) },
		Fail:         func(reason string) error { return r.failAlertWork(ctx, claim, options, clock, reason) },
		Backpressure: alertBackpressure,
	})
}

// Unlike derivedTemporary, source exhaustion is not transient alert work: the
// canonical adapter turns it into per-window calculation_failed evidence.
func alertBackpressure(err error) bool {
	if errors.Is(err, ErrDerivedSourceFailed) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrCancelled) || errors.Is(err, errReadSerialization) || errors.Is(err, errDatabaseConflict) || errors.Is(err, ErrOperationalResource) {
		return true
	}
	if failure, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch failure.Code {
		case "40001", "40P01", "55P03", "57014":
			return true
		}
	}
	return false
}

func (r *Runtime) failAlertWork(ctx context.Context, claim alertClaim, options alertProcessorOptions, clock func() time.Time, reason string) error {
	if !validAlertClaim(claim) || clock == nil || !options.validate() {
		return ErrAlertInvalid
	}
	return r.alertTransaction(ctx, func(ctx context.Context, _ pgx.Tx, q *dbgen.Queries) error {
		id, _ := canonicalUUID(claim.PolicyID)
		cursor, err := q.LockAlertCursor(ctx, dbgen.LockAlertCursorParams{PolicyID: id, Revision: claim.Revision})
		if err != nil {
			return err
		}
		now := normalizedAgentNow(clock)
		if now.IsZero() || !cursor.ClaimUntil.Valid || !cursor.ClaimUntil.Time.After(now) || cursor.Exhausted {
			return ErrAlertStale
		}
		attempts := cursor.FailureAttempts + 1
		n, err := q.FailAlertCursor(ctx, dbgen.FailAlertCursorParams{PolicyID: id, Revision: claim.Revision, FailureAttempts: attempts, Now: timestamp(now), Exhausted: attempts >= options.MaxAttempts, AvailableAt: timestamp(now.Add(options.FailureRetry)), WaitingReason: reason, Epoch: claim.Epoch, ClaimToken: claim.Token, Version: claim.Version, NextScheduledAt: timestamp(claim.ScheduledAt)})
		if err != nil {
			return err
		}
		if n != 1 || !cursor.ClaimUntil.Time.After(normalizedAgentNow(clock)) {
			return ErrAlertStale
		}
		return nil
	})
}
