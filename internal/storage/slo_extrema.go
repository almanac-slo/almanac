package storage

import (
	"context"
	"math/big"
	"time"

	"github.com/almanac-slo/almanac/internal/projection"
	"github.com/almanac-slo/almanac/internal/sli"
	"github.com/almanac-slo/almanac/internal/slo"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
)

type extremaLanes struct {
	Window     *extremaLane       `json:"window"`
	Attainment *extremaLane       `json:"attainment"`
	Burn1h     *extremaLane       `json:"burn_1h"`
	Burn6h     *extremaLane       `json:"burn_6h"`
	Compliance *extremaCompliance `json:"compliance,omitempty"`
}

type extremaCompliance struct {
	DayEnd time.Time   `json:"day_end"`
	Mark   extremaMark `json:"mark"`
}

func extremaWindowInput(row dbgen.GetSloRow, source dbgen.GetSloOperationalContextRow, now, retention time.Time) slo.WindowInput {
	// These are server-owned snapshot times. Keep every retained consumer on
	// PostgreSQL precision before entering the strict shared calculator.
	now = now.UTC().Truncate(time.Microsecond)
	retention = retention.UTC().Truncate(time.Microsecond)
	cadence := time.Duration(row.CadenceSeconds) * time.Second
	return slo.WindowInput{Now: now, ValidFrom: row.EvaluationValidFrom.Time.UTC(), SliValidFrom: row.SliValidFrom.Time.UTC(),
		RetentionStart: retention, Duration: time.Duration(row.RollingWindowSeconds) * time.Second, Cadence: cadence,
		Target: sli.NormalizeDecimal(row.Target), FreshnessGrace: cadence + time.Duration(source.SettlingDelaySeconds)*time.Second + sli.DispatchPhase(row.SliID.String(), int(row.CadenceSeconds))}
}

func (lanes extremaLanes) list() [4]*extremaLane {
	return [4]*extremaLane{lanes.Window, lanes.Attainment, lanes.Burn1h, lanes.Burn6h}
}

func (lanes extremaLanes) tile(ctx context.Context, input slo.WindowInput, start, end time.Time, revision string) (projection.Tile, error) {
	var values [4][]projection.Sample
	for index, lane := range lanes.list() {
		if lane == nil {
			continue
		}
		base := input
		base.Duration = [4]time.Duration{input.Duration, input.Cadence, time.Hour, 6 * time.Hour}[index]
		var err error
		values[index], err = lane.samples(ctx, base, start, end, revision, [4]string{"budget", "attainment", "burn", "burn"}[index])
		if err != nil {
			return projection.Tile{}, err
		}
	}
	return projection.Tile{Budget: values[0], Attainment: values[1], Burn1h: values[2], Burn6h: values[3]}, nil
}

func makeExtremaLanes(values [4][]projection.Sample, start, end time.Time, target string, cadence time.Duration) (extremaLanes, error) {
	var lanes [4]*extremaLane
	for index, samples := range values {
		if index == 2 && time.Hour%cadence != 0 || index == 3 && 6*time.Hour%cadence != 0 {
			continue
		}
		metric := [4]string{"budget", "attainment", "burn", "burn"}[index]
		lane, err := makeExtremaLane(samples, start, end, target, metric)
		if err != nil {
			return extremaLanes{}, err
		}
		lanes[index] = &lane
	}
	return extremaLanes{Window: lanes[0], Attainment: lanes[1], Burn1h: lanes[2], Burn6h: lanes[3]}, nil
}

type extremaMark struct {
	RetentionStart   time.Time                   `json:"retention_start,omitzero"`
	At               time.Time                   `json:"at"`
	Labels           []projection.Extremum       `json:"labels"`
	Good             string                      `json:"good"`
	Total            string                      `json:"total"`
	Observed         int64                       `json:"observed"`
	KnownEmpty       int64                       `json:"known_empty"`
	ZeroTraffic      int64                       `json:"zero_traffic"`
	FirstObservation *time.Time                  `json:"first_observation_at,omitempty"`
	LastObservation  *time.Time                  `json:"last_observation_at,omitempty"`
	LatestReceipt    *time.Time                  `json:"latest_receipt_at,omitempty"`
	State            projection.SampleState      `json:"state"`
	Quality          projection.QualityState     `json:"quality"`
	Freshness        projection.QualityFreshness `json:"freshness"`
	Maintenance      *retainedMaintenanceInputs  `json:"maintenance,omitempty"`
}

type extremaLane struct {
	Marks     []extremaMark `json:"marks"`
	States    []string      `json:"states"`
	Quality   []string      `json:"quality"`
	Freshness []string      `json:"freshness"`
	Coarse    bool          `json:"coarse,omitzero"`
}

func makeExtremaLane(samples []projection.Sample, start, end time.Time, target, metric string) (extremaLane, error) {
	selected, err := projection.ReduceLaneLimit(samples, start, end, target, metric, sloOperationalSeriesLimit)
	if err != nil {
		return extremaLane{}, err
	}
	return extremaLaneFromSelected(samples, selected)
}

func makeExtremaSummaryLane(values []slo.WindowResult, start, end time.Time, target, metric, revision string) (extremaLane, error) {
	samples := make([]projection.Sample, len(values))
	indices := make(map[time.Time]int, len(values))
	for index, value := range values {
		samples[index] = projection.WindowSample(value, start, end, revision)
		indices[value.End] = index
	}
	selected, err := projection.ReduceLaneWithKey(samples, start, end, target, sloOperationalSeriesLimit, func(index int, _ projection.Sample) (*big.Rat, error) {
		burn := values[index].ExactBurn
		if burn == nil {
			return nil, nil
		}
		switch metric {
		case "budget", "attainment":
			return new(big.Rat).Neg(burn), nil
		case "burn":
			return burn, nil
		default:
			return nil, slo.ErrOperationalFacts
		}
	})
	if err != nil {
		return extremaLane{}, err
	}
	for index, sample := range selected {
		formatted := projection.WindowSample(values[indices[sample.EvaluationAt]].WithValues(), start, end, revision)
		formatted.RetainedExtrema, formatted.DisplayCoverage = sample.RetainedExtrema, sample.DisplayCoverage
		selected[index] = formatted
	}
	return extremaLaneFromSelected(samples, selected)
}

func extremaLaneFromSelected(samples, selected []projection.Sample) (extremaLane, error) {
	presence, err := projection.Coverage(samples)
	if err != nil {
		return extremaLane{}, err
	}
	lane := extremaLane{States: presence.States, Quality: presence.QualityStates, Freshness: presence.Freshness}
	for _, sample := range selected {
		mark := extremaMark{At: sample.EvaluationAt, Labels: sample.RetainedExtrema,
			Good: "0", Total: "0", Observed: sample.Quality.ObservedIntervals,
			KnownEmpty: sample.Quality.KnownEmptyIntervals, ZeroTraffic: sample.Quality.ZeroTrafficIntervals,
			FirstObservation: sample.Quality.FirstObservationAt, LastObservation: sample.Quality.LastObservationAt,
			LatestReceipt: sample.Quality.LatestReceiptAt, State: sample.State, Quality: sample.Quality.State,
			Freshness: sample.Quality.Freshness}
		if sample.Good != nil {
			mark.Good = *sample.Good
		}
		if sample.Total != nil {
			mark.Total = *sample.Total
		}
		lane.Coarse = lane.Coarse || sample.DisplayCoverage != nil
		lane.Marks = append(lane.Marks, mark)
	}
	return lane, nil
}

func (lane extremaLane) samples(ctx context.Context, input slo.WindowInput, start, end time.Time, revision, metric string) ([]projection.Sample, error) {
	if len(lane.Marks) > sloOperationalSeriesLimit {
		return nil, ErrDerivedFailed
	}
	samples := make([]projection.Sample, 0, len(lane.Marks))
	for index, mark := range lane.Marks {
		if !mark.At.After(start) || mark.At.After(end) ||
			index > 0 && !lane.Marks[index-1].At.Before(mark.At) {
			return nil, ErrDerivedFailed
		}
		value, err := mark.result(ctx, input)
		if err != nil {
			return nil, err
		}
		sample := projection.WindowSample(value, start, end, revision)
		if metric == "attainment" {
			sample = projection.AttainmentSample(value, start, end, revision)
		} else if metric == "burn" {
			burn := projection.Burn(value, int(input.Duration/time.Second))
			sample = projection.RetainedSample(mark.At, burn.Quality, burn.Performance, revision)
			sample.BucketStart, sample.BucketEnd = start, end
		}
		if sample.State != mark.State || sample.Quality.State != mark.Quality || sample.Quality.Freshness != mark.Freshness {
			return nil, ErrDerivedFailed
		}
		for _, label := range mark.Labels {
			if !label.Valid() {
				return nil, ErrDerivedFailed
			}
		}
		sample.RetainedExtrema = mark.Labels
		if value.Expected != 0 || value.Excluded != 0 {
			sample.CalculationProvenance, err = mark.Maintenance.publicProvenance()
			if err != nil {
				return nil, err
			}
		}
		if sample.CalculationProvenance != nil {
			sample.Quality = projection.WithExclusions(value, sample.Quality)
		}
		if lane.Coarse {
			sample.DisplayCoverage = &projection.DisplayCoverage{States: lane.States, QualityStates: lane.Quality, Freshness: lane.Freshness}
		}
		samples = append(samples, sample)
	}
	if _, err := projection.Coverage(samples); err != nil {
		return nil, err
	}
	return samples, nil
}

func (mark extremaMark) result(ctx context.Context, input slo.WindowInput) (slo.WindowResult, error) {
	good, goodOK := new(big.Rat).SetString(mark.Good)
	total, totalOK := new(big.Rat).SetString(mark.Total)
	if !goodOK || !totalOK {
		return slo.WindowResult{}, ErrDerivedFailed
	}
	input.At = mark.At
	if !mark.RetentionStart.IsZero() {
		input.RetentionStart = mark.RetentionStart
	}
	totals := slo.WindowTotals{Good: good, Total: total, Observed: mark.Observed,
		KnownEmpty: mark.KnownEmpty, ZeroTraffic: mark.ZeroTraffic, FirstObservation: mark.FirstObservation,
		LastObservation: mark.LastObservation, LatestReceipt: mark.LatestReceipt}
	if mark.Maintenance == nil {
		return slo.EvaluateOperationalTotals(ctx, input, totals)
	}
	if err := mark.Maintenance.validate(input); err != nil {
		return slo.WindowResult{}, err
	}
	if reason := mark.Maintenance.UnavailableReason; reason != "" {
		if good.Sign() != 0 || total.Sign() != 0 || mark.Observed != 0 || mark.KnownEmpty != 0 || mark.ZeroTraffic != 0 || mark.FirstObservation != nil || mark.LastObservation != nil || mark.LatestReceipt != nil {
			return slo.WindowResult{}, ErrDerivedFailed
		}
		if err := ctx.Err(); err != nil {
			return slo.WindowResult{}, err
		}
		return unavailableMaintenanceWindow(input, reason)
	}
	if mark.Maintenance.ComputedRevision == 0 {
		return slo.EvaluateOperationalTotals(ctx, input, totals)
	}
	excluded, err := mark.Maintenance.excludedTotals()
	if err != nil {
		return slo.WindowResult{}, err
	}
	totals.Excluded = excluded
	return slo.EvaluateOperationalCoveredTotals(ctx, input, totals, *mark.Maintenance.Coverage)
}
