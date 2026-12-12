package processing

import (
	"context"
	"errors"
	"time"
)

var (
	ErrAlertStale             = errors.New("storage: stale alert work or version")
	ErrDerivedFailed          = errors.New("storage: derived preparation exhausted")
	ErrDerivedPending         = errors.New("storage: derived data preparation pending")
	ErrDerivedSourceFailed    = errors.Join(ErrDerivedFailed, errors.New("storage: source aggregate preparation exhausted"))
	ErrAlertExclusionsPending = errors.Join(ErrDerivedPending, errors.New("storage: alert exclusion calculator not integrated"))
)

// AlertWork binds the fenced operations for a single leased policy.
type AlertWork struct {
	RecordGap      func() (bool, error)
	Pin            func() (cutoff time.Time, beforeActivation bool, err error)
	Repeated       func(time.Time) (bool, error)
	RecordRepeat   func(time.Time) error
	Prepare        func(time.Time) (needsPublication bool, err error)
	PublishPending func() error
	Commit         func() error
	Defer, Fail    func(string) error
	Backpressure   func(error) bool
}

type alertPreparationPublicationError struct{ cause error }

func (*alertPreparationPublicationError) Error() string {
	return "storage: alert preparation publication failed"
}

func (e *alertPreparationPublicationError) Unwrap() error { return e.cause }

func ProcessAlertClaim(ctx context.Context, work AlertWork) (string, error) {
	kind, err := work.evaluate()
	if err == nil {
		return kind, nil
	}
	if ctx.Err() != nil {
		return "stale", err
	} // expiry/restart recovers the claim
	if _, publicationFailed := errors.AsType[*alertPreparationPublicationError](err); publicationFailed {
		// Saving dependency work failed. Preserve the claim/pin for lease expiry;
		// a generic deferral must not release it as though requests were saved.
		return "pending", err
	}
	if errors.Is(err, ErrDerivedPending) || errors.Is(err, ErrAlertStale) || work.Backpressure(err) {
		reason := "aggregate_pending"
		if work.Backpressure(err) {
			reason = "database_backpressure"
		}
		if errors.Is(err, ErrAlertExclusionsPending) {
			reason = "exclusion_calculation_pending"
		}
		if errors.Is(err, ErrAlertStale) {
			reason = "snapshot_changed"
		}
		deferred := work.Defer(reason)
		if errors.Is(deferred, ErrAlertStale) {
			return "stale", nil
		}
		if deferred != nil {
			if work.Backpressure(deferred) {
				// Admission may still be unavailable. Preserve the lease for
				// expiry/reclaim rather than spending failure attempts merely
				// because even the pending-state write could not be admitted.
				return "pending", deferred
			}
			return "failed", deferred
		}
		return "pending", nil
	}
	reason := "evaluation_failed"
	if errors.Is(err, ErrDerivedSourceFailed) {
		reason = "calculation_failed"
	}
	// Store a safe code, never a raw database/source error or datasource query.
	failed := work.Fail(reason)
	if errors.Is(failed, ErrAlertStale) {
		return "stale", err
	}
	return "failed", errors.Join(err, failed)
}

func (work AlertWork) evaluate() (string, error) {
	if skipped, err := work.RecordGap(); err != nil {
		return "", err
	} else if skipped {
		return "gap", nil
	}
	cutoff, beforeActivation, err := work.Pin()
	if err != nil {
		return "", err
	}
	if beforeActivation {
		return "before_activation", nil
	}
	repeated, err := work.Repeated(cutoff)
	if err != nil {
		return "", err
	}
	if repeated {
		return "repeat", work.RecordRepeat(cutoff)
	}
	needsPublication, err := work.Prepare(cutoff)
	if err != nil {
		if needsPublication && errors.Is(err, ErrDerivedPending) {
			if pendingErr := work.PublishPending(); pendingErr != nil {
				if errors.Is(pendingErr, ErrAlertStale) {
					return "", pendingErr
				}
				return "pending", &alertPreparationPublicationError{cause: pendingErr}
			}
			return "pending", nil
		}
		return "", err
	}
	return "evaluation", work.Commit()
}
