package storage

import (
	"context"
	"errors"
	"time"

	"github.com/almanac-slo/almanac/internal/alert"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
	"github.com/jackc/pgx/v5"
)

type ReadAlertInput struct {
	Runtime *Runtime
	Proof   DatasourceProof
	ID      string
	Now     func() time.Time
}

type ReadAlertCommandInput struct {
	Runtime                   *Runtime
	Proof                     DatasourceProof
	Operation, IdempotencyKey string
	Now                       func() time.Time
}

type AlertCommandLookup struct {
	Found, Expired bool
	Result         *AlertCommandResult
}

func readAlertPolicyRecord(ctx context.Context, q *dbgen.Queries, id string) (AlertPolicyRecord, error) {
	pgID, valid := canonicalUUID(id)
	if !valid {
		return AlertPolicyRecord{}, ErrAlertInvalid
	}
	row, err := q.ReadAlertPolicy(ctx, pgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return AlertPolicyRecord{}, ErrAlertNotFound
	}
	if err != nil {
		return AlertPolicyRecord{}, err
	}
	var conditions []alert.Condition
	if err := unmarshalAlertData(row.Conditions, &conditions); err != nil {
		return AlertPolicyRecord{}, err
	}
	return AlertPolicyRecord{ID: row.ID.String(), Name: row.Name, SLOID: row.SloID.String(), Severity: row.Severity, Version: row.Version, EvaluationRevision: row.EvaluationRevision, Enabled: row.Enabled, Conditions: conditions, CreatedAt: row.CreatedAt.Time.UTC(), UpdatedAt: row.UpdatedAt.Time.UTC()}, nil
}

func readAlertRecord(ctx context.Context, q *dbgen.Queries, id string) (AlertRecord, error) {
	pgID, valid := canonicalUUID(id)
	if !valid {
		return AlertRecord{}, ErrAlertInvalid
	}
	row, err := q.ReadAlertOccurrence(ctx, pgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return AlertRecord{}, ErrAlertNotFound
	}
	if err != nil {
		return AlertRecord{}, err
	}
	stored, err := decodeAlertOccurrence(row)
	if err != nil {
		return AlertRecord{}, err
	}
	var original AlertOriginalPolicy
	if err := unmarshalAlertData(row.PolicySnapshot, &original); err != nil {
		return AlertRecord{}, err
	}
	return AlertRecord{Occurrence: *stored.Occurrence, Version: stored.Version, Sequence: stored.Sequence, OriginalPolicy: original}, nil
}

func readAlertSnapshot[T any](ctx context.Context, databaseURL string, runtime *Runtime, proof DatasourceProof, clock func() time.Time, read func(*dbgen.Queries, string) (T, error)) (T, error) {
	if clock == nil || proof.SessionVerifier == ([32]byte{}) {
		var zero T
		return zero, ErrAlertInvalid
	}
	result, err := readSessionSnapshot(ctx, databaseURL, runtime, proof, clock, func(tx *sessionTx) (T, error) {
		return read(tx.q, tx.user.ID.String())
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrAlertNotFound
	}
	return result, err
}

func ReadAlertPolicy(ctx context.Context, databaseURL string, input ReadAlertInput) (AlertPolicyRecord, error) {
	return readAlertSnapshot(ctx, databaseURL, input.Runtime, input.Proof, input.Now, func(q *dbgen.Queries, _ string) (AlertPolicyRecord, error) {
		return readAlertPolicyRecord(ctx, q, input.ID)
	})
}

func ReadAlert(ctx context.Context, databaseURL string, input ReadAlertInput) (AlertRecord, error) {
	return readAlertSnapshot(ctx, databaseURL, input.Runtime, input.Proof, input.Now, func(q *dbgen.Queries, _ string) (AlertRecord, error) {
		return readAlertRecord(ctx, q, input.ID)
	})
}

func ReadAlertCommand(ctx context.Context, databaseURL string, input ReadAlertCommandInput) (AlertCommandLookup, error) {
	if !validAlertOperation(input.Operation) || !validPrintableASCII(input.IdempotencyKey, 1, 128) {
		return AlertCommandLookup{}, ErrAlertInvalid
	}
	return readAlertSnapshot(ctx, databaseURL, input.Runtime, input.Proof, input.Now, func(q *dbgen.Queries, actor string) (AlertCommandLookup, error) {
		var result AlertCommandLookup
		actorID, _ := canonicalUUID(actor)
		row, err := q.LookupAlertCommand(ctx, dbgen.LookupAlertCommandParams{ActorID: actorID, Operation: input.Operation, IdempotencyKey: input.IdempotencyKey})
		if errors.Is(err, pgx.ErrNoRows) {
			return result, nil
		}
		if err != nil {
			return result, err
		}
		result.Found = true
		if !normalizedAgentNow(input.Now).Before(row.ExpiresAt.Time) {
			result.Expired = true
			return result, nil
		}
		var saved AlertCommandResult
		if err := unmarshalAlertData(row.Result, &saved); err != nil || saved.FormatVersion != 1 || saved.Operation != input.Operation || saved.RequestID == "" {
			return result, ErrAlertInvalid
		}
		result.Result = &saved
		return result, nil
	})
}
