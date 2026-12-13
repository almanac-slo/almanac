package storage

import (
	"context"
	"errors"
	"testing"

	"github.com/almanac-slo/almanac/internal/projection"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestSloEvaluationRetry(t *testing.T) {
	t.Run("serialization succeeds", func(t *testing.T) {
		calls := 0
		result, err := retrySloEvaluation(t.Context(), func() (projection.Evaluation, error) {
			calls++
			if calls == 1 {
				return projection.Evaluation{}, &pgconn.PgError{Code: "40001", Detail: "private"}
			}
			return projection.Evaluation{CalculationVersion: "success"}, nil
		})
		if err != nil || calls != 2 || result.CalculationVersion != "success" {
			t.Fatalf("result=%+v calls=%d err=%v", result, calls, err)
		}
	})
	t.Run("exhaustion is bounded and sanitized", func(t *testing.T) {
		calls := 0
		_, err := retrySloEvaluation(t.Context(), func() (projection.Evaluation, error) {
			calls++
			return projection.Evaluation{}, &pgconn.PgError{Code: "40001", Detail: "private"}
		})
		if calls != sloEvaluationAttempts || !errors.Is(err, errReadSerialization) || err.Error() != errReadSerialization.Error() {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	})
	t.Run("other error is not retried", func(t *testing.T) {
		calls := 0
		failure := errors.New("failure")
		_, err := retrySloEvaluation(t.Context(), func() (projection.Evaluation, error) {
			calls++
			return projection.Evaluation{}, failure
		})
		if calls != 1 || !errors.Is(err, failure) {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	})
	t.Run("cancellation stops retry", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		calls := 0
		_, err := retrySloEvaluation(ctx, func() (projection.Evaluation, error) {
			calls++
			cancel()
			return projection.Evaluation{}, errReadSerialization
		})
		if calls != 1 || !errors.Is(err, ErrCancelled) || !errors.Is(err, context.Canceled) {
			t.Fatalf("calls=%d err=%v", calls, err)
		}
	})
}
