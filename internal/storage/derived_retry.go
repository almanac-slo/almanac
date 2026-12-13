package storage

import (
	"context"
	"errors"
	"time"

	"github.com/almanac-slo/almanac/internal/projection"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
	"github.com/jackc/pgx/v5"
)

type RetrySloPreparationInput struct {
	Runtime   *Runtime
	Proof     DatasourceProof
	SloID     string
	JobID     string
	RequestID string
	Now       func() time.Time
}

// RetrySloPreparation gives the addressed exhausted job another finite budget.
// Unrelated objectives and source keys retain their failure state and counters.
func RetrySloPreparation(ctx context.Context, databaseURL string, input RetrySloPreparationInput) error {
	id, valid := canonicalUUID(input.SloID)
	jobID, jobValid := canonicalUUID(input.JobID)
	if !valid || !jobValid || input.Now == nil || input.RequestID == "" || input.Proof.SessionVerifier == ([32]byte{}) {
		return ErrObjectiveInvalid
	}
	authTx, err := beginPooledSessionTx(ctx, databaseURL, input.Runtime, input.Proof.SessionVerifier, input.Now, pgx.TxOptions{}, "administrator", "editor")
	if err != nil {
		return err
	}
	defer authTx.close()
	row, err := authTx.q.GetSlo(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrObjectiveNotFound
	} else if err != nil {
		return err
	}
	now := timestamp(normalizedAgentNow(input.Now))
	action := "slo.extrema.retry"
	var changed int64
	if jobID == id {
		action = "slo.current.retry"
		changed, err = authTx.q.RetryCurrentSloPreparation(ctx, dbgen.RetryCurrentSloPreparationParams{SloID: id, DefinitionRevision: row.DefinitionRevision, MeasurementRevision: row.MeasurementRevision, CalculationVersion: operationalCalculationVersion, Now: now})
	} else {
		changed, err = authTx.q.RetrySloExtrema(ctx, dbgen.RetrySloExtremaParams{JobID: jobID, SloID: id,
			DefinitionRevision: row.DefinitionRevision, MeasurementRevision: row.MeasurementRevision,
			CalculationVersion: operationalCalculationVersion, Now: now})
		if err == nil && changed == 0 {
			action = "sli.aggregate.retry"
			changed, err = authTx.q.RetrySourceAggregate(ctx, dbgen.RetrySourceAggregateParams{JobID: jobID, SliID: row.SliID, MeasurementRevision: row.MeasurementRevision, Now: now})
		}
	}
	if err != nil {
		return err
	}
	if changed != 1 {
		return ErrObjectiveConflict
	}
	if err := authTx.q.InsertAgentAudit(ctx, dbgen.InsertAgentAuditParams{Actor: authTx.user.ID.String(), SubjectID: jobID,
		Action: action, OccurredAt: now, RequestID: input.RequestID}); err != nil {
		return err
	}
	return authTx.commit(ctx)
}

func ReadSloPreparation(ctx context.Context, databaseURL string, input CurrentSloInput) (projection.PreparationPage, error) {
	id, valid := canonicalUUID(input.ID)
	if !valid || input.Now == nil || input.Proof.SessionVerifier == ([32]byte{}) {
		return projection.PreparationPage{}, ErrObjectiveInvalid
	}
	authTx, err := beginPooledSessionTx(ctx, databaseURL, input.Runtime, input.Proof.SessionVerifier, input.Now, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, "administrator", "editor", "viewer")
	if err != nil {
		return projection.PreparationPage{}, err
	}
	defer authTx.close()
	if _, err := authTx.q.GetSlo(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return projection.PreparationPage{}, ErrObjectiveNotFound
	} else if err != nil {
		return projection.PreparationPage{}, err
	}
	rows, err := authTx.q.ListSloPreparationJobs(ctx, dbgen.ListSloPreparationJobsParams{SloID: id, CalculationVersion: operationalCalculationVersion, Now: timestamp(normalizedAgentNow(input.Now))})
	if err != nil {
		return projection.PreparationPage{}, err
	}
	page := projection.PreparationPage{Items: []projection.PreparationJob{}, Truncated: len(rows) > 100}
	for _, row := range rows[:min(len(rows), 100)] {
		page.Items = append(page.Items, projection.PreparationJob{Id: row.ID.Bytes, Stage: string(row.Stage), State: string(row.State), Attempts: int(row.Attempts), NextAttemptAt: row.NextAttemptAt.Time, ErrorCode: row.LastError})
	}
	if err := authTx.commit(ctx); err != nil {
		return projection.PreparationPage{}, err
	}
	return page, nil
}
