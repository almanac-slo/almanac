//go:build integration

package storage

import (
	"context"
	"errors"
	"time"

	"github.com/almanac-slo/almanac/internal/projection"
	"github.com/almanac-slo/almanac/internal/sli"
	"github.com/almanac-slo/almanac/internal/slo"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
	"github.com/jackc/pgx/v5"
)

// Runtime-free reads are independent raw-fact oracles, never application paths.
func readOperationalDetailForTest(ctx context.Context, databaseURL string, input OperationalDetailInput) (projection.Detail, error) {
	if input.Runtime != nil {
		return ReadSloOperationalDetail(ctx, databaseURL, input)
	}
	id, valid := canonicalUUID(input.ID)
	if !valid || input.Now == nil || input.Proof.SessionVerifier == ([32]byte{}) {
		return projection.Detail{}, ErrObjectiveInvalid
	}
	if input.BurnWindow == 0 {
		input.BurnWindow = 3600
	}
	if input.BurnWindow != 3600 && input.BurnWindow != 21600 {
		return projection.Detail{}, ErrOperationalRange
	}
	authTx, err := beginPooledSessionTx(ctx, databaseURL, nil, input.Proof.SessionVerifier, input.Now, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, "administrator", "editor", "viewer")
	if err != nil {
		return projection.Detail{}, err
	}
	defer authTx.close()
	row, err := authTx.q.GetSlo(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return projection.Detail{}, ErrObjectiveNotFound
	}
	if err != nil {
		return projection.Detail{}, err
	}
	source, err := authTx.q.GetSloOperationalContext(ctx, dbgen.GetSloOperationalContextParams{SliID: row.SliID, Revision: row.MeasurementRevision})
	if err != nil {
		return projection.Detail{}, err
	}
	cadence := time.Duration(row.CadenceSeconds) * time.Second
	bounds, err := resolveOperationalBounds(input, cadence, row.RollingWindowSeconds)
	if err != nil {
		return projection.Detail{}, err
	}
	window := time.Duration(row.RollingWindowSeconds) * time.Second
	start := canonicalFactsStart(bounds.effectiveAt, window, 6*time.Hour, bounds.start, window,
		time.Duration(input.BurnWindow)*time.Second, row.EvaluationValidFrom.Time, row.SliValidFrom.Time,
		input.Now().Add(-sli.ObservationRetention), cadence)
	rows, err := authTx.q.ListSloTimelineFacts(ctx, dbgen.ListSloTimelineFactsParams{SliID: row.SliID,
		MeasurementRevision: row.MeasurementRevision, IntervalStart: timestamp(start), IntervalEnd: timestamp(bounds.effectiveAt)})
	if err != nil {
		return projection.Detail{}, err
	}
	facts := make([]slo.Observation, 0, len(rows))
	for _, fact := range rows {
		facts = append(facts, slo.Observation{Start: fact.IntervalStart.Time.UTC(), End: fact.IntervalEnd.Time.UTC(),
			Received: fact.RecordedAt.Time.UTC(), Outcome: fact.Outcome, Good: fact.Good, Total: fact.Total})
	}
	value, err := buildCanonicalOperationalDetail(ctx, facts, row, source, input)
	if err != nil {
		return projection.Detail{}, err
	}
	if err := authTx.commit(ctx); err != nil {
		return projection.Detail{}, err
	}
	return value, nil
}

func readOperationalOverviewForTest(ctx context.Context, databaseURL string, input OperationalOverviewInput) (projection.OverviewPage, error) {
	if input.Runtime != nil {
		return ReadSloOperationalOverview(ctx, databaseURL, input)
	}
	runtime, err := OpenRuntime(ctx, databaseURL)
	if err != nil {
		return projection.OverviewPage{}, err
	}
	defer runtime.Close()
	for range 1000 {
		count, err := runtime.rebuildDerivedBatch(ctx, input.Now)
		if err != nil {
			return projection.OverviewPage{}, err
		}
		if count == 0 {
			break
		}
	}
	if err := runtime.refreshCurrentProjections(ctx, input.Now); err != nil {
		return projection.OverviewPage{}, err
	}
	for range 1000 {
		worked, err := runtime.buildSloExtrema(ctx, input.Now)
		if err != nil {
			return projection.OverviewPage{}, err
		}
		if !worked {
			break
		}
	}
	if err := runtime.refreshCurrentProjections(ctx, input.Now); err != nil {
		return projection.OverviewPage{}, err
	}
	input.Runtime = runtime
	return ReadSloOperationalOverview(ctx, databaseURL, input)
}
