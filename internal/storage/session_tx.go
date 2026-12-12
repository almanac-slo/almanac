package storage

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/dsolsona/almanac/internal/storage/dbgen"
	"github.com/jackc/pgx/v5"
)

func beginAdminTx(ctx context.Context, databaseURL string, verifier [32]byte, clock func() time.Time) (*sessionTx, error) {
	return beginSessionTxWithRoles(ctx, databaseURL, verifier, clock, "administrator")
}

func beginSessionTxWithRoles(ctx context.Context, databaseURL string, verifier [32]byte, clock func() time.Time, roles ...string) (*sessionTx, error) {
	return beginSessionTxWithOptions(ctx, databaseURL, verifier, clock, pgx.TxOptions{}, roles...)
}

func beginSessionTxWithOptions(ctx context.Context, databaseURL string, verifier [32]byte, clock func() time.Time, options pgx.TxOptions, roles ...string) (*sessionTx, error) {
	return beginPooledSessionTx(ctx, databaseURL, nil, verifier, clock, options, roles...)
}

func beginPooledSessionTx(ctx context.Context, databaseURL string, runtime *Runtime, verifier [32]byte, clock func() time.Time, options pgx.TxOptions, roles ...string) (*sessionTx, error) {
	conn, err := acquireReadConnection(ctx, databaseURL, runtime)
	if err != nil {
		return nil, err
	}
	queries := dbgen.New(conn)
	userID, err := queries.FindAgentSessionUserID(ctx, verifier[:])
	if errors.Is(err, pgx.ErrNoRows) {
		closeInitialOwnerConnection(conn)
		return nil, ErrInvalidSession
	}
	if err != nil {
		closeInitialOwnerConnection(conn)
		return nil, operationError(ctx, "storage: session lookup failed", err)
	}
	tx, err := conn.BeginTx(ctx, options)
	if err != nil {
		closeInitialOwnerConnection(conn)
		return nil, operationError(ctx, "storage: session transaction start failed", err)
	}
	state := &sessionTx{conn: conn, tx: tx, clock: clock}
	fail := func(err error) (*sessionTx, error) {
		state.close()
		return nil, err
	}
	if err := conn.setTransactionBounds(ctx, tx, sessionBounds); err != nil {
		return fail(operationError(ctx, "storage: session transaction setup failed", err))
	}
	q := dbgen.New(tx)
	installation, err := q.LockSessionInstallation(ctx)
	if err != nil {
		return fail(readAuthorityError(ctx, err))
	}
	readUser, err := q.LockSessionUserRead(ctx, userID)
	if err != nil {
		return fail(readAuthorityError(ctx, err))
	}
	user := dbgen.LockSessionUserRow(readUser)
	session, err := q.LockAgentSessionRead(ctx, verifier[:])
	if err != nil {
		return fail(readAuthorityError(ctx, err))
	}
	now := normalizedAgentNow(clock)
	if now.IsZero() {
		return fail(ErrInvalidAgentInput)
	}
	if invalidSessionState(installation, user, session, now) {
		return fail(ErrInvalidSession)
	}
	if session.Restricted || user.MustChangePassword || !installation.OnboardingCompletedAt.Valid {
		return fail(ErrAgentForbidden)
	}
	if !slices.Contains(roles, user.Role) {
		return fail(ErrAgentForbidden)
	}
	state.q, state.user, state.installation, state.session, state.started = q, user, installation, session, now
	return state, nil
}

// A sessionTx holds authority locks until commit or rollback. Always defer close.
type sessionTx struct {
	conn         *readConnection
	q            *dbgen.Queries
	tx           pgx.Tx
	user         dbgen.LockSessionUserRow
	installation dbgen.LockSessionInstallationRow
	session      dbgen.AlmanacSession
	started      time.Time
	clock        func() time.Time
}

func (s *sessionTx) close() {
	rollbackTransaction(s.tx)
	closeInitialOwnerConnection(s.conn)
}

func (s *sessionTx) commit(ctx context.Context) error {
	ended := normalizedAgentNow(s.clock)
	if ended.IsZero() {
		return ErrInvalidAgentInput
	}
	if ended.Before(s.started) || invalidSessionState(s.installation, s.user, s.session, ended) {
		return ErrInvalidSession
	}
	if err := s.tx.Commit(ctx); err != nil {
		return readTransactionError(ctx, "storage: session transaction commit failed", err)
	}
	return nil
}

// A session touch can invalidate the snapshot. Retry the whole authorized read.
func readSessionSnapshot[T any](ctx context.Context, databaseURL string, runtime *Runtime, proof DatasourceProof, now func() time.Time, read func(*dbgen.Queries, string) (T, error)) (T, error) {
	var result T
	err := retryOperationalRead(ctx, func() error {
		tx, err := beginPooledSessionTx(ctx, databaseURL, runtime, proof.SessionVerifier, now, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, "administrator", "editor", "viewer")
		if err != nil {
			return err
		}
		defer tx.close()
		result, err = read(tx.q, tx.user.ID.String())
		if err != nil {
			return err
		}
		return tx.commit(ctx)
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return result, nil
}
