package slo

import (
	"math/big"
	"time"
)

// DailyCompliance requires a complete rolling window even when live status is available earlier.
func (result WindowResult) DailyCompliance(dayEnd, validFrom time.Time, window, cadence time.Duration) (string, string) {
	if !dayEnd.After(validFrom) || result.Performance == "not_applicable" && result.Expected == 0 {
		return "not_applicable", "before_evaluation_validity"
	}
	if result.State == "unavailable" {
		if result.Reason != "" {
			return "unknown", result.Reason
		}
		return "unknown", "unavailable"
	}
	if result.EligibleStart.After(result.RequestedStart) || result.Expected+result.Excluded != int64(window/cadence) {
		return "unknown", "shortened_window"
	}
	if result.State == "excluded" {
		return "unknown", "excluded"
	}
	if result.State == "zero_traffic" {
		return "unknown", "zero_traffic"
	}
	if result.KnownEmpty > 0 {
		return "unknown", "known_empty"
	}
	if result.Expired > 0 || result.State == "expired_history" {
		return "unknown", "expired_history"
	}
	if result.Missing > 0 || result.State == "partial" || result.State == "no_data" {
		return "unknown", "incomplete_measurements"
	}
	if result.Provisional {
		if result.Reason != "" {
			return "unknown", result.Reason
		}
		return "unknown", "unavailable"
	}
	if result.Performance == "met" {
		return "met", "target_met"
	}
	if result.Performance == "violated" {
		return "violated", "target_violated"
	}
	if result.Reason != "" {
		return "unknown", result.Reason
	}
	return "unknown", "performance_unknown"
}

type ExhaustionEstimate struct {
	State                                                           string
	Reason, RemainingEvents, BadEventsPerHour, HoursUntilExhaustion *string
}

// Exhaustion freezes the current allowance and continues the observed hourly loss.
func (current WindowResult) Exhaustion(oneHour *WindowResult) ExhaustionEstimate {
	result := ExhaustionEstimate{State: "unavailable"}
	complete := func(value *WindowResult) bool {
		return value != nil && value.State == "complete" && !value.Provisional && value.Freshness == "fresh" && !value.EligibleStart.After(value.EffectiveStart)
	}
	if !complete(&current) || !complete(oneHour) || current.ExactRemaining == nil || oneHour.ExactBad == nil {
		result.Reason = new("incomplete_or_stale_inputs")
		return result
	}
	remaining := current.ExactRemaining
	rate := oneHour.ExactBad
	result.RemainingEvents = new(FormatRational(remaining))
	result.BadEventsPerHour = new(FormatRational(rate))
	if remaining.Sign() <= 0 {
		result.State = "exhausted"
		result.HoursUntilExhaustion = new("0.000000000000")
		return result
	}
	if rate.Sign() == 0 {
		result.Reason = new("zero_bad_event_rate")
		return result
	}
	result.State = "estimated"
	hours := new(big.Rat).Quo(remaining, rate)
	result.HoursUntilExhaustion = new(FormatRational(hours))
	return result
}
