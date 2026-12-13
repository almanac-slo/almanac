package storage

import (
	"context"
	"errors"
	"time"

	"github.com/almanac-slo/almanac/internal/storage/dbgen"
	"github.com/jackc/pgx/v5"
)

type SessionPolicy struct {
	IdleMinutes int32
	Version     int32
}

func GetSessionPolicy(ctx context.Context, databaseURL string, verifier [32]byte, clock func() time.Time) (SessionPolicy, error) {
	authTx, err := beginAdminTx(ctx, databaseURL, verifier, clock)
	if err != nil {
		return SessionPolicy{}, err
	}
	defer authTx.close()

	row, err := authTx.q.ReadSessionPolicy(ctx)
	if err != nil {
		return SessionPolicy{}, operationError(ctx, "storage: session policy read failed", err)
	}
	if err := authTx.commit(ctx); err != nil {
		return SessionPolicy{}, err
	}
	return SessionPolicy(row), nil
}

func UpdateSessionPolicy(ctx context.Context, databaseURL string, verifier [32]byte, clock func() time.Time, idleMinutes, version int32, requestID string) (SessionPolicy, error) {
	if idleMinutes < 1 || idleMinutes > 720 || version < 1 || !validRequestID(requestID) {
		return SessionPolicy{}, ErrUserInvalid
	}
	authTx, err := beginAdminTx(ctx, databaseURL, verifier, clock)
	if err != nil {
		return SessionPolicy{}, err
	}
	defer authTx.close()

	row, err := authTx.q.UpdateSessionPolicy(ctx, dbgen.UpdateSessionPolicyParams{IdleMinutes: idleMinutes, ExpectedVersion: version})
	if errors.Is(err, pgx.ErrNoRows) {
		return SessionPolicy{}, ErrUserConflict
	}
	if err != nil {
		return SessionPolicy{}, operationError(ctx, "storage: session policy update failed", err)
	}
	if err := authTx.q.InsertSessionAudit(ctx, dbgen.InsertSessionAuditParams{
		Actor: authTx.user.ID.String(), SubjectID: authTx.user.ID, Action: "identity.session_policy.updated",
		OccurredAt: timestamp(authTx.started), RequestID: requestID,
	}); err != nil {
		return SessionPolicy{}, operationError(ctx, "storage: session policy audit failed", err)
	}
	if err := authTx.commit(ctx); err != nil {
		return SessionPolicy{}, err
	}
	return SessionPolicy(row), nil
}
