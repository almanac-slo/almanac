package projection

import (
	"math/big"
	"time"

	"github.com/almanac-slo/almanac/internal/slo"
)

func exactBurn(result *slo.WindowResult) *big.Rat {
	if result == nil || result.ExactBurn == nil {
		return nil
	}
	return new(big.Rat).Set(result.ExactBurn)
}

// CurrentDetail assembles live or historical status using the same evaluated windows.
func CurrentDetail(objective Objective, requestedAt, effectiveAt time.Time, version string, live bool, currentProvenance map[time.Duration]*CalculationProvenance, evaluate func(time.Duration) (slo.WindowResult, error)) (Detail, error) {
	window := time.Duration(objective.RollingWindowSeconds) * time.Second
	cadence := time.Duration(objective.CadenceSeconds) * time.Second
	currentResult, err := evaluate(window)
	if err != nil {
		return Detail{}, err
	}
	burn1h := UnavailableBurn(3600, effectiveAt, "cadence_mismatch")
	burnEvaluation := Burn
	if live {
		burnEvaluation = EligibleBurn
	}
	var burn1hResult *slo.WindowResult
	if time.Hour%cadence == 0 {
		result, evalErr := evaluate(time.Hour)
		if evalErr != nil {
			return Detail{}, evalErr
		}
		burn1h = burnEvaluation(result, 3600)
		burn1hResult = &result
	}
	var sixHour slo.WindowResult
	burn6h := UnavailableBurn(21600, effectiveAt, "cadence_mismatch")
	if 6*time.Hour%cadence == 0 {
		result, evalErr := evaluate(6 * time.Hour)
		if evalErr != nil {
			return Detail{}, evalErr
		}
		sixHour = result
		burn6h = burnEvaluation(result, 21600)
	}
	current := WindowValue(currentResult)
	current.CalculationProvenance = currentProvenance[window]
	burn1h.CalculationProvenance = currentProvenance[time.Hour]
	burn6h.CalculationProvenance = currentProvenance[6*time.Hour]
	if current.CalculationProvenance != nil {
		current.Quality = WithExclusions(currentResult, current.Quality)
	}
	if burn1h.CalculationProvenance != nil {
		burn1h.Quality = WithExclusions(*burn1hResult, burn1h.Quality)
	}
	if burn6h.CalculationProvenance != nil {
		burn6h.Quality = WithExclusions(sixHour, burn6h.Quality)
	}
	current.EvaluationAt = effectiveAt
	current.Window.RequestedStart = requestedAt.Add(-time.Duration(objective.RollingWindowSeconds) * time.Second)
	current.Window.ActivatedAt, current.Window.EvaluationValidFrom = objective.ActivatedAt, objective.EvaluationValidFrom
	current.Window.HistoricalRequestedBy, current.Window.HistoricalRequestedAt = objective.HistoricalRequestedBy, objective.HistoricalRequestedAt
	urgency := slo.ClassifyOperational(slo.OperationalState{QualityState: currentResult.State, Freshness: currentResult.Freshness, PerformanceState: currentResult.Performance,
		Provisional: currentResult.Provisional, ShortenedEligibility: currentResult.EligibleStart.After(currentResult.EffectiveStart), RemainingBudget: currentResult.Remaining,
		RemainingFraction: currentResult.RemainingFraction, Burn1h: burn1h.Performance.Burn, Burn1hAvailable: burn1h.Performance.Burn != nil,
		Burn1hQualityState: string(burn1h.Quality.State), Burn1hFreshness: string(burn1h.Quality.Freshness), Burn1hProvisional: burn1h.Performance.Provisional,
		Burn1hShortenedEligibility: burn1hResult != nil && burn1hResult.EligibleStart.After(burn1hResult.EffectiveStart),
		RemainingExact:             currentResult.ExactRemaining, RemainingFractionExact: currentResult.ExactRemainingFraction,
		Burn1hExact: exactBurn(burn1hResult)})
	reasons, leading := Reasons(urgency.Reasons)

	return Detail{Objective: objective, RequestedAt: requestedAt, EffectiveAt: effectiveAt, CalculationVersion: version,
		Current: current, Urgency: Urgency(urgency.Group), LeadingReason: leading, Reasons: reasons,
		Burn1h: burn1h, Burn6h: burn6h, Exhaustion: Exhaustion(currentResult, burn1h, burn1hResult)}, nil
}
