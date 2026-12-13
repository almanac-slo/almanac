package storage

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/almanac-slo/almanac/internal/projection"
	"github.com/almanac-slo/almanac/internal/sli"
	"github.com/almanac-slo/almanac/internal/slo"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
	"github.com/google/uuid"
)

type retainedReadPart struct {
	start, end time.Time
	resolution int32
}

func retainedReadParts(start, end time.Time) ([]retainedReadPart, error) {
	if !start.Before(end) || end.Sub(start) > 365*24*time.Hour {
		return nil, ErrOperationalRange
	}
	var parts []retainedReadPart
	hourly := end.Sub(start) <= 28*24*time.Hour
	for start.Before(end) {
		part := retainedReadPart{start: start, end: end}
		if !hourly && start.Equal(utcDayStart(start)) && !start.Add(24*time.Hour).After(end) {
			part.end, part.resolution = start.Add(24*time.Hour), 86400
		} else if start.Equal(start.Truncate(time.Hour)) && !start.Add(time.Hour).After(end) {
			part.end, part.resolution = start.Add(time.Hour), 3600
		} else if nextHour := start.Truncate(time.Hour).Add(time.Hour); nextHour.Before(end) {
			part.end = nextHour
		}
		parts = append(parts, part)
		start = part.end
	}
	return parts, nil
}

// All database reads finish in extremaReader.prepare before display assembly.
type retainedSeriesReader struct {
	maintenance  *maintenanceConsumerSession
	q            *dbgen.Queries
	row          dbgen.GetSloRow
	source       dbgen.GetSloOperationalContextRow
	now          time.Time
	series       *projection.Tile
	first        *projection.Point
	days         *projection.DailyComplianceSeries
	daySummary   projection.DailyComplianceSummary
	readySeconds int64
	totalSeconds int64
	pending      bool
	failed       bool
}

func appendRetainedTile(to *projection.Tile, from projection.Tile) {
	to.Attainment = append(to.Attainment, from.Attainment...)
	to.Budget = append(to.Budget, from.Budget...)
	to.Burn1h = append(to.Burn1h, from.Burn1h...)
	to.Burn6h = append(to.Burn6h, from.Burn6h...)
}

func (c *retainedSeriesReader) beforeValidity(ctx context.Context, base slo.WindowInput, part retainedReadPart) (projection.Tile, error) {
	revision := strconv.FormatInt(c.row.DefinitionRevision, 10)
	points := []projection.Point{}
	first, last := sli.FloorBoundary(part.start, base.Cadence).Add(base.Cadence), sli.FloorBoundary(part.end, base.Cadence)
	valid := sli.CeilBoundary(maxTime(base.ValidFrom, base.SliValidFrom), base.Cadence)
	endpoints := []time.Time{first, last, valid, valid.Add(base.Cadence)}
	slices.SortFunc(endpoints, time.Time.Compare)
	for _, at := range slices.Compact(endpoints) {
		if at.Before(first) || at.After(last) {
			continue
		}
		point, err := c.unobservedPoint(ctx, base, at)
		if err != nil {
			return projection.Tile{}, err
		}
		points = append(points, point)
	}
	return projection.CompactPoints(points, part.start, part.end, c.row.Target, revision)
}

func (c *retainedSeriesReader) unobservedPoint(ctx context.Context, base slo.WindowInput, at time.Time) (projection.Point, error) {
	rolling, err := evaluateOperationalAt(ctx, base, at, time.Duration(c.row.RollingWindowSeconds)*time.Second)
	if err != nil {
		return projection.Point{}, err
	}
	interval, err := evaluateOperationalAt(ctx, base, at, base.Cadence)
	if err != nil {
		return projection.Point{}, err
	}
	point := projection.Point{Current: projection.WindowValue(rolling), Attainment: projection.AttainmentSample(interval, at.Add(-base.Cadence), at, strconv.FormatInt(c.row.DefinitionRevision, 10)), Burn1h: projection.UnavailableBurn(3600, at, "cadence_mismatch"), Burn6h: projection.UnavailableBurn(21600, at, "cadence_mismatch")}
	for _, duration := range []time.Duration{time.Hour, 6 * time.Hour} {
		if duration%base.Cadence != 0 {
			continue
		}
		burn, err := evaluateOperationalAt(ctx, base, at, duration)
		if err != nil {
			return projection.Point{}, err
		}
		if duration == time.Hour {
			point.Burn1h = projection.Burn(burn, 3600)
		} else {
			point.Burn6h = projection.Burn(burn, 21600)
		}
	}
	return point, nil
}

func (c *retainedSeriesReader) load(ctx context.Context, _ slo.WindowInput, _, _ time.Time) (projection.Tile, error) {
	if err := ctx.Err(); err != nil {
		return projection.Tile{}, err
	}
	if c.series == nil {
		return projection.Tile{}, slo.ErrOperationalFacts
	}
	return *c.series, nil
}

func (c *retainedSeriesReader) unpreparedTile(base slo.WindowInput, part retainedReadPart) projection.Tile {
	reason := "history_preparing"
	if c.failed {
		reason = "history_preparation_failed"
	}
	samples := unavailableOperationalSamples(part.start, part.end, base.Cadence, strconv.FormatInt(c.row.DefinitionRevision, 10), 1, reason)
	return projection.Tile{Attainment: samples, Budget: samples, Burn1h: samples, Burn6h: samples}
}

// Re-reduce exact extrema only within their display buckets.
func (c *retainedSeriesReader) rolling(ctx context.Context, base slo.WindowInput, start, end time.Time, duration, cadence time.Duration, revision, metric string, maxBuckets int) ([]projection.Sample, error) {
	tile, err := c.load(ctx, base, start, end)
	if err != nil {
		return nil, err
	}
	samples, selectedMetric := tile.Budget, "budget"
	if metric == "burn" {
		samples, selectedMetric = tile.Burn1h, "burn"
		if duration == 6*time.Hour {
			samples = tile.Burn6h
		}
	}
	if c.first == nil {
		missing := c.unpreparedTile(base, retainedReadPart{start: start.Add(-cadence), end: start})
		samples = append(missing.Budget, samples...)
		return projection.ReduceDisplay(samples, start, end, c.row.Target, selectedMetric, min(maxBuckets, 375))
	}
	first := c.first.Current
	if metric == "burn" {
		burn := c.first.Burn1h
		if duration == 6*time.Hour {
			burn = c.first.Burn6h
		}
		first.Quality, first.Performance = burn.Quality, burn.Performance
		first.CalculationProvenance = burn.CalculationProvenance
	}
	firstSample := projection.RetainedSample(start, first.Quality, first.Performance, revision)
	firstSample.CalculationProvenance = first.CalculationProvenance
	samples = append([]projection.Sample{firstSample}, samples...)
	return projection.ReduceDisplay(samples, start, end, c.row.Target, selectedMetric, min(maxBuckets, 375))
}

func (c *retainedSeriesReader) attainment(ctx context.Context, base slo.WindowInput, start, end time.Time, cadence time.Duration, revision string, _ ...[]time.Time) ([]projection.Sample, time.Duration, bool, error) {
	tile, err := c.load(ctx, base, start, end)
	if err != nil {
		return nil, 0, false, err
	}
	samples, err := projection.ReduceDisplay(tile.Attainment, start, end, c.row.Target, "attainment", min(sampleBucketLimit(start, end, cadence), 375))
	resolution := projection.DisplayWidth(start, end, min(sampleBucketLimit(start, end, cadence), 375))
	return samples, max(cadence, resolution), true, err
}

func (c *retainedSeriesReader) daily(ctx context.Context, _ slo.WindowInput, _, _, _ time.Time, _ uuid.UUID, _, _ string, _, _ time.Duration) (projection.DailyComplianceSeries, projection.DailyComplianceSummary, error) {
	if err := ctx.Err(); err != nil {
		return projection.DailyComplianceSeries{}, projection.DailyComplianceSummary{}, err
	}
	if c.days == nil {
		return projection.DailyComplianceSeries{}, projection.DailyComplianceSummary{}, slo.ErrOperationalFacts
	}
	return *c.days, c.daySummary, nil
}

func (c *retainedSeriesReader) unpreparedDay(part retainedReadPart, validFrom time.Time, id uuid.UUID, revision, target string, window, cadence time.Duration) projection.DailyComplianceDay {
	reason := "history_preparing"
	if c.failed {
		reason = "history_preparation_failed"
	}
	day := projection.ComplianceDay(slo.WindowResult{End: sli.FloorBoundary(part.end, cadence), State: "unavailable", Freshness: "unknown", Performance: "unknown"}, part.end, validFrom, id, revision, target, window, cadence)
	day.Status, day.Explanation = "unknown", reason
	day.Quality.Reason, day.Performance.Reason = &reason, &reason
	return day
}
