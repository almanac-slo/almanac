package projection

import (
	"encoding/json/jsontext"
	"strconv"
	"time"

	"github.com/almanac-slo/almanac/internal/sli"
	"github.com/almanac-slo/almanac/internal/slo"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

func ComplianceDay(result slo.WindowResult, end, validFrom time.Time, sloID uuid.UUID, revision, target string, window, cadence time.Duration) DailyComplianceDay {
	status, explanation := result.DailyCompliance(result.End, validFrom, window, cadence)
	quality, performance := WindowQuality(result), Performance(result)
	if status == "unknown" {
		if performance.ObservedState == nil && (performance.State == "met" || performance.State == "violated") {
			observed := string(performance.State)
			performance.ObservedState = &observed
		}
		performance.State, performance.Provisional = "unknown", true
		performance.Reason, quality.Reason = &explanation, &explanation
	}
	return DailyComplianceDay{UtcDate: openapi_types.Date{Time: end.Add(-24 * time.Hour)},
		DayStart: end.Add(-24 * time.Hour), DayEnd: end, RequestedAt: end, EffectiveAt: result.End, SloId: sloID,
		DefinitionRevision: revision, Target: sli.NormalizeDecimal(target), Quality: quality, Performance: performance,
		Status: status, Explanation: explanation}
}

func WindowQuality(result slo.WindowResult) Quality {
	quality := Quality{State: QualityState(result.State), Freshness: QualityFreshness(result.Freshness),
		ExpectedIntervals: result.Expected, ObservedIntervals: result.Observed, KnownEmptyIntervals: result.KnownEmpty,
		MissingIntervals: result.Missing, ExpiredIntervals: result.Expired, ZeroTrafficIntervals: result.ZeroTraffic,
		Coverage: result.Coverage, FirstObservationAt: result.FirstObservation, LastObservationAt: result.LastObservation,
		LatestReceiptAt: result.LatestReceipt, Reason: stringPointer(result.Reason)}
	if result.Excluded != 0 || result.ExcludedGood != nil || result.ExcludedTotal != nil {
		quality = WithExclusions(result, quality)
	}
	return quality
}

func Performance(result slo.WindowResult) EvaluationPerformance {
	performance := EvaluationPerformance{State: EvaluationPerformanceState(result.Performance), Provisional: result.Provisional,
		Reason: stringPointer(result.Reason), Good: result.Good, Total: result.Total, Bad: result.Bad, Attainment: result.Attainment,
		AllowedBudget: result.Allowed, RemainingBudget: result.Remaining, ConsumedFraction: result.Consumed,
		RemainingFraction: result.RemainingFraction, Burn: result.Burn, BudgetUnit: "events"}
	if result.ObservedPerformance != "" {
		state := string(result.ObservedPerformance)
		performance.ObservedState = &state
	}
	return performance
}

func WindowValue(result slo.WindowResult) Value {
	return Value{EvaluationAt: result.End, Quality: WindowQuality(result), Performance: Performance(result), Window: EvaluationWindow{RequestedStart: result.RequestedStart,
		EffectiveStart: result.EffectiveStart, End: result.End, EligibleStart: result.EligibleStart, RetentionStart: result.RetentionStart,
		ActivatedAt: result.End, EvaluationValidFrom: result.EligibleStart}}
}

func Burn(result slo.WindowResult, seconds int) BurnValue {
	value := EligibleBurn(result, seconds)
	if result.EligibleStart.After(result.EffectiveStart) {
		reason := "incomplete_measurements"
		value.Quality.Reason, value.Performance.Reason, value.Performance.Provisional = &reason, &reason, true
	}
	return value
}

func EligibleBurn(result slo.WindowResult, seconds int) BurnValue {
	return BurnValue{WindowSeconds: int(seconds), Start: result.RequestedStart, End: result.End,
		Quality: WindowQuality(result), Performance: Performance(result)}
}

func UnavailableBurn(seconds int, at time.Time, reason string) BurnValue {
	quality := Quality{State: "unavailable", Freshness: "unknown", Reason: &reason}
	performance := EvaluationPerformance{State: "unknown", BudgetUnit: "events", Reason: &reason}
	return BurnValue{WindowSeconds: int(seconds), Start: at.Add(-time.Duration(seconds) * time.Second), End: at, Quality: quality, Performance: performance}
}

func Exhaustion(current slo.WindowResult, burn BurnValue, oneHour *slo.WindowResult) ExhaustionEstimate {
	assumptions := []string{"freezes_current_allowed_budget", "continues_observed_one_hour_bad_event_rate", "rolling_window_expiry_can_change_result", "future_traffic_can_change_result"}
	estimate := current.Exhaustion(oneHour)
	return ExhaustionEstimate{State: ExhaustionEstimateState(estimate.State), CurrentQuality: WindowQuality(current), OneHourQuality: burn.Quality, Assumptions: assumptions,
		Reason: estimate.Reason, RemainingEvents: estimate.RemainingEvents, BadEventsPerHour: estimate.BadEventsPerHour, HoursUntilExhaustion: estimate.HoursUntilExhaustion}
}

func Reasons(values []slo.OperationalReason) ([]UrgencyReason, UrgencyReason) {
	reasons := make([]UrgencyReason, 0, len(values))
	for _, value := range values {
		reasons = append(reasons, UrgencyReason{Code: UrgencyReasonCode(value.Code), Provisional: value.Provisional})
	}
	if len(reasons) == 0 {
		reasons = append(reasons, UrgencyReason{Code: "on_track"})
	}
	return reasons, reasons[0]
}

func stringPointer(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func WindowSample(result slo.WindowResult, bucketStart, bucketEnd time.Time, revision string) Sample {
	state := SampleState("observed")
	switch result.State {
	case "unavailable":
		state = "missing"
	case "zero_traffic":
		state = "zero_traffic"
	case "excluded":
		state = "excluded"
	case "complete":
		if result.Observed == 0 && result.KnownEmpty > 0 {
			state = "known_empty"
		} else if result.Observed > 0 && (result.KnownEmpty > 0 || result.Expired > 0 || result.Missing > 0) {
			state = "partial"
		}
	case "no_data":
		state = "missing"
	case "expired_history":
		if result.Observed > 0 {
			state = "partial"
		} else {
			state = "expired"
		}
	case "not_applicable":
		state = "not_applicable"
	case "partial":
		state = "partial"
	}
	if state == "observed" && result.Freshness == "stale" {
		state = "stale"
	}
	return Sample{BucketStart: bucketStart, BucketEnd: bucketEnd, EvaluationAt: result.End, State: state,
		Quality: WindowQuality(result), Revision: revision, Good: result.Good, Total: result.Total,
		Attainment: result.Attainment, AllowedBudget: result.Allowed, RemainingBudget: result.Remaining,
		RemainingFraction: result.RemainingFraction, Burn: result.Burn, ReceivedAt: result.LatestReceipt,
		RetainedExtrema: []Extremum{}}
}
func WithExclusions(result slo.WindowResult, quality Quality) Quality {
	if result.State == "unavailable" || result.State == "not_yet_eligible" || result.State == "not_applicable" {
		return quality
	}
	quality.ExcludedIntervals = new(result.Excluded)
	quality.ExcludedGood, quality.ExcludedTotal = jsontext.Value("null"), jsontext.Value("null")
	if result.Excluded == 0 {
		quality.ExcludedGood, quality.ExcludedTotal = jsontext.Value(`"0"`), jsontext.Value(`"0"`)
	} else if result.ExcludedGood != nil && result.ExcludedTotal != nil {
		quality.ExcludedGood = jsontext.Value(strconv.Quote(*result.ExcludedGood))
		quality.ExcludedTotal = jsontext.Value(strconv.Quote(*result.ExcludedTotal))
	}
	return quality
}

type Point struct {
	Current    Value     `json:"current"`
	Burn1h     BurnValue `json:"burn_1h"`
	Burn6h     BurnValue `json:"burn_6h"`
	Attainment Sample    `json:"attainment"`
}

// Attainment reports interval counts, without rolling-window receipt provenance.
func AttainmentSample(value slo.WindowResult, start, end time.Time, revision string) Sample {
	sample := WindowSample(value, start, end, revision)
	sample.AllowedBudget, sample.RemainingBudget, sample.RemainingFraction, sample.Burn, sample.ReceivedAt = nil, nil, nil, nil, nil
	sample.Quality.Reason = nil
	if value.Observed == 0 {
		sample.Quality.LatestReceiptAt = nil
	}
	return sample
}
