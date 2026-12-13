package projection

import (
	"errors"
	"math/big"
	"slices"
	"time"

	"github.com/almanac-slo/almanac/internal/slo"
)

const SeriesLimit = 1500

var ErrRange = errors.New("storage: invalid operational range")

type Tile struct {
	Attainment []Sample            `json:"attainment"`
	Budget     []Sample            `json:"budget"`
	Burn1h     []Sample            `json:"burn_1h"`
	Burn6h     []Sample            `json:"burn_6h"`
	Compliance *DailyComplianceDay `json:"compliance,omitempty"`
}

func WindowResult(value Value) slo.WindowResult {
	q, p, w := value.Quality, value.Performance, value.Window
	result := slo.WindowResult{End: value.EvaluationAt, RequestedStart: w.RequestedStart, EffectiveStart: w.EffectiveStart,
		EligibleStart: w.EligibleStart, RetentionStart: w.RetentionStart, State: string(q.State), Freshness: string(q.Freshness),
		Performance: string(p.State), Provisional: p.Provisional, Expected: q.ExpectedIntervals, Observed: q.ObservedIntervals,
		KnownEmpty: q.KnownEmptyIntervals, Missing: q.MissingIntervals, Expired: q.ExpiredIntervals, ZeroTraffic: q.ZeroTrafficIntervals,
		Coverage: q.Coverage, FirstObservation: q.FirstObservationAt, LastObservation: q.LastObservationAt, LatestReceipt: q.LatestReceiptAt,
		Good: p.Good, Total: p.Total, Bad: p.Bad, Attainment: p.Attainment, Allowed: p.AllowedBudget, Remaining: p.RemainingBudget,
		Consumed: p.ConsumedFraction, RemainingFraction: p.RemainingFraction, Burn: p.Burn}
	if p.ObservedState != nil {
		result.ObservedPerformance = string(*p.ObservedState)
	}
	if p.Reason != nil {
		result.Reason = *p.Reason
	}
	return result
}

func RetainedSample(at time.Time, quality Quality, performance EvaluationPerformance, revision string) Sample {
	value := slo.WindowResult{End: at, State: string(quality.State), Freshness: string(quality.Freshness),
		Observed: int64(quality.ObservedIntervals), KnownEmpty: int64(quality.KnownEmptyIntervals), Missing: int64(quality.MissingIntervals),
		Expired: int64(quality.ExpiredIntervals), Expected: int64(quality.ExpectedIntervals), ZeroTraffic: int64(quality.ZeroTrafficIntervals),
		Coverage: quality.Coverage, FirstObservation: quality.FirstObservationAt, LastObservation: quality.LastObservationAt,
		LatestReceipt: quality.LatestReceiptAt, Good: performance.Good, Total: performance.Total, Attainment: performance.Attainment,
		Allowed: performance.AllowedBudget, Remaining: performance.RemainingBudget, RemainingFraction: performance.RemainingFraction,
		Burn: performance.Burn}
	if quality.Reason != nil {
		value.Reason = *quality.Reason
	}
	sample := WindowSample(value, at, at, revision)
	// Quality is already the exact public  Reconstructing it from
	// the legacy subset above would erase supplied excluded populations.
	sample.Quality = quality
	return sample
}

func CompactPoints(points []Point, start, end time.Time, target, revision string) (Tile, error) {
	var tile Tile
	attainment, budget, burn1h, burn6h := make([]Sample, 0, len(points)), make([]Sample, 0, len(points)), make([]Sample, 0, len(points)), make([]Sample, 0, len(points))
	for _, point := range points {
		at := point.Current.EvaluationAt
		if !at.Equal(point.Attainment.EvaluationAt) || !at.Equal(point.Burn1h.End) || !at.Equal(point.Burn6h.End) {
			return tile, slo.ErrOperationalFacts
		}
		attainment = append(attainment, point.Attainment)
		budgetSample := RetainedSample(at, point.Current.Quality, point.Current.Performance, revision)
		budgetSample.CalculationProvenance = point.Current.CalculationProvenance
		budget = append(budget, budgetSample)
		shortSample := RetainedSample(at, point.Burn1h.Quality, point.Burn1h.Performance, revision)
		shortSample.CalculationProvenance = point.Burn1h.CalculationProvenance
		burn1h = append(burn1h, shortSample)
		longSample := RetainedSample(at, point.Burn6h.Quality, point.Burn6h.Performance, revision)
		longSample.CalculationProvenance = point.Burn6h.CalculationProvenance
		burn6h = append(burn6h, longSample)
	}
	return CompactTile(Tile{Attainment: attainment, Budget: budget, Burn1h: burn1h, Burn6h: burn6h}, start, end, target)
}

func CompactTile(tile Tile, start, end time.Time, target string) (Tile, error) {
	return CompactTileLimit(tile, start, end, target, SeriesLimit)
}

func CompactTileLimit(tile Tile, start, end time.Time, target string, limit int) (Tile, error) {
	var err error
	tile.Attainment, err = ReduceLaneLimit(tile.Attainment, start, end, target, "attainment", limit)
	if err != nil {
		return tile, err
	}
	tile.Budget, err = ReduceLaneLimit(tile.Budget, start, end, target, "budget", limit)
	if err != nil {
		return tile, err
	}
	tile.Burn1h, err = ReduceLaneLimit(tile.Burn1h, start, end, target, "burn", limit)
	if err != nil {
		return tile, err
	}
	tile.Burn6h, err = ReduceLaneLimit(tile.Burn6h, start, end, target, "burn", limit)
	return tile, err
}

// At a fixed target, attainment and remaining budget increase together, while
// burn decreases. Their exact extrema need only the unrounded attainment ratio.
func ExtremumKey(sample Sample, metric string) (*big.Rat, error) {
	if sample.Good == nil && sample.Total == nil {
		return nil, nil
	}
	if sample.Good == nil || sample.Total == nil {
		return nil, slo.ErrOperationalFacts
	}
	value, err := slo.ExactAttainment(*sample.Good, *sample.Total)
	if errors.Is(err, slo.ErrNoTraffic) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch metric {
	case "attainment", "budget":
		return value, nil
	case "burn":
		return value.Neg(value), nil
	default:
		return nil, slo.ErrOperationalFacts
	}
}

// Keep exact extrema and both sides of quality changes; page boundaries never
// participate in selecting the points retained by a stable tile.
func ReduceLane(samples []Sample, start, end time.Time, target, metric string) ([]Sample, error) {
	return ReduceLaneLimit(samples, start, end, target, metric, SeriesLimit)
}

func ReduceLaneLimit(samples []Sample, start, end time.Time, target, metric string, limit int) ([]Sample, error) {
	return ReduceLaneWithKey(samples, start, end, target, limit, func(_ int, sample Sample) (*big.Rat, error) {
		return ExtremumKey(sample, metric)
	})
}

func ReduceLaneWithKey(samples []Sample, start, end time.Time, target string, limit int, key func(int, Sample) (*big.Rat, error)) ([]Sample, error) {
	if !start.Before(end) {
		return nil, ErrRange
	}
	if len(samples) == 0 {
		return []Sample{}, nil
	}
	if _, err := slo.CalculateOccurrences("0", "1", target, false); err != nil {
		return nil, err
	}
	selected := map[int]bool{0: true, len(samples) - 1: true}
	minimum, maximum := -1, -1
	var low, high *big.Rat
	for index, sample := range samples {
		if sample.EvaluationAt.Before(start) || sample.EvaluationAt.After(end) || !sample.State.Valid() || !sample.Quality.State.Valid() ||
			index > 0 && !samples[index-1].EvaluationAt.Before(sample.EvaluationAt) {
			return nil, slo.ErrOperationalFacts
		}
		if index > 0 {
			previous := samples[index-1]
			if previous.State != sample.State || previous.Quality.State != sample.Quality.State || previous.Quality.Freshness != sample.Quality.Freshness {
				selected[index-1], selected[index] = true, true
			}
		}
		value, err := key(index, sample)
		if err != nil {
			return nil, err
		}
		if value != nil {
			if low == nil || value.Cmp(low) < 0 {
				minimum, low = index, value
			}
			if high == nil || value.Cmp(high) > 0 {
				maximum, high = index, value
			}
		}
	}
	if minimum >= 0 {
		selected[minimum], selected[maximum] = true, true
	}
	var coverage *DisplayCoverage
	coarse := len(selected) > limit
	for _, sample := range samples {
		coarse = coarse || sample.DisplayCoverage != nil
	}
	if coarse {
		var err error
		coverage, err = Coverage(samples)
		if err != nil {
			return nil, err
		}
	}
	if len(selected) > limit {
		selected = map[int]bool{0: true, len(samples) - 1: true}
		if minimum >= 0 {
			selected[minimum], selected[maximum] = true, true
		}
	}
	result := make([]Sample, 0, len(selected))
	for index, sample := range samples {
		if !selected[index] {
			continue
		}
		sample.BucketStart, sample.BucketEnd = start, end
		sample.DisplayCoverage = coverage
		sample.RetainedExtrema = []Extremum{}
		for _, mark := range []struct {
			index int
			name  Extremum
		}{{0, "first"}, {len(samples) - 1, "last"}, {minimum, "minimum"}, {maximum, "maximum"}} {
			if mark.index == index {
				sample.RetainedExtrema = append(sample.RetainedExtrema, mark.name)
			}
		}
		result = append(result, sample)
	}
	return result, nil
}

// Presence survives repeated reduction; reduced samples cannot establish counts.
func Coverage(samples []Sample) (*DisplayCoverage, error) {
	coverage := &DisplayCoverage{}
	for _, sample := range samples {
		states := []string{string(sample.State)}
		qualities := []string{string(sample.Quality.State)}
		freshness := []string{string(sample.Quality.Freshness)}
		if sample.DisplayCoverage != nil {
			stored := sample.DisplayCoverage
			if len(stored.States) == 0 || len(stored.States) > 9 || len(stored.QualityStates) == 0 || len(stored.QualityStates) > 9 || len(stored.Freshness) == 0 || len(stored.Freshness) > 3 ||
				!slices.Contains(stored.States, states[0]) || !slices.Contains(stored.QualityStates, qualities[0]) || !slices.Contains(stored.Freshness, freshness[0]) {
				return nil, slo.ErrOperationalFacts
			}
			states = append(states, sample.DisplayCoverage.States...)
			qualities = append(qualities, sample.DisplayCoverage.QualityStates...)
			freshness = append(freshness, sample.DisplayCoverage.Freshness...)
		}
		for _, state := range states {
			if !SampleState(state).Valid() {
				return nil, slo.ErrOperationalFacts
			}
			if !slices.Contains(coverage.States, state) {
				coverage.States = append(coverage.States, state)
			}
		}
		for _, quality := range qualities {
			if !QualityState(quality).Valid() {
				return nil, slo.ErrOperationalFacts
			}
			if !slices.Contains(coverage.QualityStates, quality) {
				coverage.QualityStates = append(coverage.QualityStates, quality)
			}
		}
		for _, state := range freshness {
			if !QualityFreshness(state).Valid() {
				return nil, slo.ErrOperationalFacts
			}
			if !slices.Contains(coverage.Freshness, state) {
				coverage.Freshness = append(coverage.Freshness, state)
			}
		}
	}
	return coverage, nil
}

var ErrRangeDense = errors.New("storage: operational range too dense")

func ReduceDisplay(samples []Sample, start, end time.Time, target, metric string, buckets int) ([]Sample, error) {
	result, err := ReduceDisplayLimit(samples, start, end, target, metric, buckets, SeriesLimit)
	if errors.Is(err, ErrRangeDense) && buckets > 0 {
		return ReduceDisplayLimit(samples, start, end, target, metric, buckets, 4)
	}
	return result, err
}

func ReduceDisplayLimit(samples []Sample, start, end time.Time, target, metric string, buckets, perBucketLimit int) ([]Sample, error) {
	if len(samples) == 0 {
		return []Sample{}, nil
	}
	if buckets <= 0 {
		return nil, ErrRangeDense
	}
	result := make([]Sample, 0, min(len(samples), SeriesLimit))
	width := DisplayWidth(start, end, buckets)
	for first := 0; first < len(samples); {
		bucketStart := samples[first].EvaluationAt.Add(-time.Microsecond).Truncate(width)
		if samples[first].EvaluationAt.Equal(start) {
			bucketStart = start.Truncate(width)
		}
		from, to := bucketStart, bucketStart.Add(width)
		if start.After(from) {
			from = start
		}
		if end.Before(to) {
			to = end
		}
		last := first + 1
		for last < len(samples) && !samples[last].EvaluationAt.After(to) {
			last++
		}
		selected, err := ReduceLaneLimit(samples[first:last], from, to, target, metric, perBucketLimit)
		if err != nil {
			return nil, err
		}
		result = append(result, selected...)
		if len(result) > SeriesLimit {
			return nil, ErrRangeDense
		}
		first = last
	}
	return result, nil
}

func DisplayWidth(start, end time.Time, buckets int) time.Duration {
	grid := time.Hour
	if end.Sub(start) > 28*24*time.Hour {
		grid = 24 * time.Hour
	}
	ticks := (end.Sub(start.Truncate(grid)) + grid - 1) / grid
	return max(1, (ticks+time.Duration(buckets)-1)/time.Duration(buckets)) * grid
}
