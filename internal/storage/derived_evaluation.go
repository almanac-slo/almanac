package storage

import (
	"context"
	"math/big"
	"time"

	"github.com/almanac-slo/almanac/internal/processing"
	"github.com/almanac-slo/almanac/internal/sli"
	"github.com/almanac-slo/almanac/internal/slo"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
	"github.com/jackc/pgx/v5/pgtype"
)

var ErrDerivedPending = processing.ErrDerivedPending
var ErrDerivedSourceFailed = processing.ErrDerivedSourceFailed

const derivedWindowBatchLimit = slo.WindowBatchLimit

func evaluateDerivedWindow(ctx context.Context, q *dbgen.Queries, sliID pgtype.UUID, revision int64, input slo.WindowInput) (slo.WindowResult, error) {
	if !input.ValidGeometry() {
		return slo.WindowResult{}, slo.ErrInvalidCalculation
	}
	params := derivedWindowParams(sliID, revision, input)
	counts, err := q.ReadDerivedWindowTotals(ctx, params)
	if err != nil {
		return slo.WindowResult{}, operationError(ctx, "storage: exact aggregate window read failed", err)
	}
	return evaluateDerivedCounts(ctx, input, counts)
}

func derivedWindowBatchParams(sliID pgtype.UUID, revision int64, inputs []slo.WindowInput) (dbgen.ReadRetainedWindowBatchParams, error) {
	if len(inputs) == 0 {
		return dbgen.ReadRetainedWindowBatchParams{}, slo.ErrInvalidCalculation
	}
	if len(inputs) > derivedWindowBatchLimit {
		return dbgen.ReadRetainedWindowBatchParams{}, ErrOperationalResource
	}
	params := dbgen.ReadRetainedWindowBatchParams{SliID: sliID, MeasurementRevision: revision, Now: timestamp(inputs[0].Now)}
	for _, input := range inputs {
		if !input.CompatibleWith(inputs[0]) {
			return params, slo.ErrInvalidCalculation
		}
		p := derivedWindowParams(sliID, revision, input)
		params.WindowEnds = append(params.WindowEnds, p.WindowEnd)
		params.FullStarts, params.FullEnds = append(params.FullStarts, p.FullStart), append(params.FullEnds, p.FullEnd)
		a, b, c, d := p.WindowEnd, p.WindowEnd, p.WindowEnd, p.WindowEnd
		if len(p.EdgeStarts) > 0 {
			a, b = p.EdgeStarts[0], p.EdgeEnds[0]
		}
		if len(p.EdgeStarts) > 1 {
			c, d = p.EdgeStarts[1], p.EdgeEnds[1]
		}
		params.EdgeAStarts, params.EdgeAEnds = append(params.EdgeAStarts, a), append(params.EdgeAEnds, b)
		params.EdgeBStarts, params.EdgeBEnds = append(params.EdgeBStarts, c), append(params.EdgeBEnds, d)
	}
	return params, nil
}

func evaluateDerivedWindows(ctx context.Context, q *dbgen.Queries, sliID pgtype.UUID, revision int64, inputs []slo.WindowInput) ([]slo.WindowResult, error) {
	return evaluateDerivedWindowsUsing(ctx, q, sliID, revision, inputs, slo.EvaluateOperationalTotals)
}

type derivedTotalsEvaluator func(context.Context, slo.WindowInput, slo.WindowTotals) (slo.WindowResult, error)

func evaluateDerivedWindowsUsing(ctx context.Context, q *dbgen.Queries, sliID pgtype.UUID, revision int64, inputs []slo.WindowInput, evaluate derivedTotalsEvaluator) ([]slo.WindowResult, error) {
	if len(inputs) == 0 {
		return []slo.WindowResult{}, nil
	}
	params, err := derivedWindowBatchParams(sliID, revision, inputs)
	if err != nil {
		return nil, err
	}
	// Callers keep this check and the authoritative batch in their existing
	// repeatable-read snapshot. Only the first window may short-circuit: a later
	// pending window must not hide an earlier window's inconsistent facts.
	if params.FullStarts[0].Time.Before(params.FullEnds[0].Time) {
		readiness, err := q.ReadDerivedWindowReadiness(ctx, dbgen.ReadDerivedWindowReadinessParams{
			SliID: sliID, MeasurementRevision: revision, FullStart: params.FullStarts[0], FullEnd: params.FullEnds[0], Now: params.Now,
		})
		if err != nil {
			return nil, operationError(ctx, "storage: exact aggregate window batch read failed", err)
		}
		if readiness.Exhausted {
			return nil, ErrDerivedSourceFailed
		}
		if !readiness.Prepared {
			return nil, ErrDerivedPending
		}
	}
	counts, err := q.ReadRetainedWindowBatch(ctx, params)
	if err != nil {
		return nil, operationError(ctx, "storage: exact aggregate window batch read failed", err)
	}
	if len(counts) != len(inputs) {
		return nil, slo.ErrOperationalFacts
	}
	results := make([]slo.WindowResult, len(inputs))
	for index, count := range counts {
		if count.Ordinal != int32(index+1) {
			return nil, slo.ErrOperationalFacts
		}
		results[index], err = evaluateDerivedCountsUsing(ctx, inputs[index], dbgen.ReadDerivedWindowTotalsRow{Good: count.Good, Total: count.Total, Observed: count.Observed,
			KnownEmpty: count.KnownEmpty, ZeroTraffic: count.ZeroTraffic, FirstObservation: count.FirstObservation,
			LastObservation: count.LastObservation, LatestReceipt: count.LatestReceipt, Prepared: count.Prepared, Exhausted: count.Exhausted}, evaluate)
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

func evaluateDerivedCounts(ctx context.Context, input slo.WindowInput, counts dbgen.ReadDerivedWindowTotalsRow) (slo.WindowResult, error) {
	return evaluateDerivedCountsUsing(ctx, input, counts, slo.EvaluateOperationalTotals)
}

func evaluateDerivedCountsUsing(ctx context.Context, input slo.WindowInput, counts dbgen.ReadDerivedWindowTotalsRow, evaluate derivedTotalsEvaluator) (slo.WindowResult, error) {
	if counts.Exhausted {
		return slo.WindowResult{}, ErrDerivedSourceFailed
	}
	if !counts.Prepared {
		return slo.WindowResult{}, ErrDerivedPending
	}
	good, goodOK := new(big.Rat).SetString(counts.Good)
	total, totalOK := new(big.Rat).SetString(counts.Total)
	if !goodOK || !totalOK {
		return slo.WindowResult{}, slo.ErrOperationalFacts
	}
	optionalTime := func(value pgtype.Timestamptz) *time.Time {
		if !value.Valid {
			return nil
		}
		return new(value.Time.UTC())
	}
	input.Observations = nil
	return evaluate(ctx, input, slo.WindowTotals{
		Good: good, Total: total, Observed: counts.Observed, KnownEmpty: counts.KnownEmpty, ZeroTraffic: counts.ZeroTraffic,
		FirstObservation: optionalTime(counts.FirstObservation), LastObservation: optionalTime(counts.LastObservation), LatestReceipt: optionalTime(counts.LatestReceipt),
	})
}

func derivedWindowParams(sliID pgtype.UUID, revision int64, input slo.WindowInput) dbgen.ReadDerivedWindowTotalsParams {
	params := dbgen.ReadDerivedWindowTotalsParams{SliID: sliID, MeasurementRevision: revision, WindowEnd: timestamp(input.At), Now: timestamp(input.Now)}
	fullStart, fullEnd, edges := slo.SplitWindow(input)
	params.FullStart, params.FullEnd = timestamp(fullStart), timestamp(fullEnd)
	for _, edge := range edges {
		params.EdgeStarts = append(params.EdgeStarts, timestamp(edge.Start))
		params.EdgeEnds = append(params.EdgeEnds, timestamp(edge.End))
	}
	return params
}

func hasFailedSourceAt(ctx context.Context, q *dbgen.Queries, row dbgen.GetSloRow, now, at time.Time) (bool, error) {
	return q.HasExhaustedDerivedSource(ctx, failedSourceParams(row, now, at))
}

func failedSourceParams(row dbgen.GetSloRow, now, at time.Time) dbgen.HasExhaustedDerivedSourceParams {
	cadence := time.Duration(row.CadenceSeconds) * time.Second
	window := time.Duration(row.RollingWindowSeconds) * time.Second
	if 6*time.Hour%cadence == 0 {
		window = max(window, 6*time.Hour)
	}
	input := slo.WindowInput{Now: now, At: at, Duration: window, Cadence: cadence, ValidFrom: row.EvaluationValidFrom.Time, SliValidFrom: row.SliValidFrom.Time, RetentionStart: now.Add(-sli.ObservationRetention)}
	params := derivedWindowParams(row.SliID, row.MeasurementRevision, input)
	return dbgen.HasExhaustedDerivedSourceParams{SliID: row.SliID, MeasurementRevision: row.MeasurementRevision, FullStart: params.FullStart, FullEnd: params.FullEnd, Now: params.Now}
}
