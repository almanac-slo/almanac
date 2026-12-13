package storage

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/almanac-slo/almanac/internal/projection"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
	"github.com/jackc/pgx/v5"
)

type SloHistoryValuesInput struct {
	Runtime      *Runtime
	Proof        DatasourceProof
	ID           string
	GenerationID string
	Lane         string
	Offset       int
	Limit        int
	Now          func() time.Time
}

func historySeriesPath(lane string) []string {
	switch lane {
	case "attainment":
		return []string{"attainment_series", "samples"}
	case "budget":
		return []string{"budget_series", "samples"}
	case "burn":
		return []string{"burn_series", "samples"}
	case "compliance":
		return []string{"compliance_series", "days"}
	default:
		return nil
	}
}

func ReadSloHistoryValues(ctx context.Context, databaseURL string, input SloHistoryValuesInput) (projection.HistoryValuePage, error) {
	id, valid := canonicalUUID(input.ID)
	generation, generationValid := canonicalUUID(input.GenerationID)
	path := historySeriesPath(input.Lane)
	if !valid || !generationValid || len(path) == 0 || input.Offset < 0 || input.Offset > 1500 || input.Limit < 1 || input.Limit > 100 || input.Now == nil || input.Proof.SessionVerifier == ([32]byte{}) {
		return projection.HistoryValuePage{}, ErrObjectiveInvalid
	}
	authTx, err := beginPooledSessionTx(ctx, databaseURL, input.Runtime, input.Proof.SessionVerifier, input.Now, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, "administrator", "editor", "viewer")
	if err != nil {
		return projection.HistoryValuePage{}, err
	}
	defer authTx.close()
	if _, err := authTx.q.GetSlo(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return projection.HistoryValuePage{}, ErrObjectiveNotFound
	} else if err != nil {
		return projection.HistoryValuePage{}, err
	}
	row, err := authTx.q.ReadPreparedSloValuePage(ctx, dbgen.ReadPreparedSloValuePageParams{SloID: id, GenerationID: generation, SeriesPath: path,
		PageOffset: int32(input.Offset), PageLimit: int32(input.Limit), Now: timestamp(normalizedAgentNow(input.Now)), CalculationVersion: operationalCalculationVersion})
	if errors.Is(err, pgx.ErrNoRows) {
		return projection.HistoryValuePage{}, ErrOperationalSnapshotOld
	}
	if err != nil {
		return projection.HistoryValuePage{}, err
	}
	if row.TotalValues < 0 || row.TotalValues > 1500 || input.Offset > int(row.TotalValues) {
		return projection.HistoryValuePage{}, ErrObjectiveInvalid
	}
	page := projection.HistoryValuePage{Lane: string(input.Lane), Offset: input.Offset, TotalValues: int(row.TotalValues),
		Generation: generationStamp(row.ID, row.SourceGeneration, row.DefinitionRevision, row.MeasurementRevision, row.CalculationVersion, row.EvaluatedThrough.Time, row.PublishedAt.Time, row.RetentionStart.Time),
		Samples:    []projection.Sample{}, Days: []projection.DailyComplianceDay{}}
	page.Generation.ExclusionRevision = strconv.FormatInt(row.ExclusionRevision, 10)
	if input.Lane == "compliance" {
		err = unmarshalReceiptMetadata(row.PageValues, &page.Days)
	} else {
		err = unmarshalReceiptMetadata(row.PageValues, &page.Samples)
	}
	if err != nil || len(page.Samples)+len(page.Days) != min(input.Limit, page.TotalValues-input.Offset) {
		return projection.HistoryValuePage{}, ErrDerivedFailed
	}
	if next := input.Offset + input.Limit; next < page.TotalValues {
		page.NextOffset = new(next)
	}
	if err := authTx.commit(ctx); err != nil {
		return projection.HistoryValuePage{}, err
	}
	return page, nil
}
