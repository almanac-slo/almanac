package storage

import (
	"strconv"
	"time"

	"github.com/almanac-slo/almanac/internal/projection"
	"github.com/almanac-slo/almanac/internal/sli"
	"github.com/almanac-slo/almanac/internal/slo"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func generationStamp(id pgtype.UUID, source, definition, measurement int64, version string, at, published, retention time.Time) projection.DerivedGeneration {
	return projection.DerivedGeneration{GenerationId: uuid.UUID(id.Bytes), SourceGeneration: strconv.FormatInt(source, 10), DefinitionRevision: strconv.FormatInt(definition, 10),
		MeasurementRevision: strconv.FormatInt(measurement, 10), ExclusionRevision: "0", CalculationVersion: version, EvaluatedThrough: at.UTC(), PublishedAt: published.UTC(), RetentionStart: new(retention.UTC()), CalculationLagSeconds: 0}
}

func overviewScopeFilters(input OperationalOverviewInput) (pgtype.UUID, pgtype.Text) {
	var serviceID pgtype.UUID
	if input.ServiceID != "" {
		serviceID, _ = canonicalUUID(input.ServiceID)
	}
	return serviceID, pgtype.Text{String: input.Urgency, Valid: input.Urgency != ""}
}

func unavailableOverviewItem(previous projection.OverviewItem, now time.Time, reason string) projection.OverviewItem {
	objective := previous.Slo
	at := sli.FloorBoundary(now, time.Duration(objective.CadenceSeconds)*time.Second)
	start := at.Add(-time.Duration(objective.RollingWindowSeconds) * time.Second)
	eligible := maxTime(start, objective.EvaluationValidFrom)
	if eligible.After(at) {
		eligible = at
	}
	history := "preparing"
	if reason != "current_calculation_pending" {
		history = "unavailable"
	}
	value := slo.WindowResult{End: at, RequestedStart: start, EffectiveStart: start, EligibleStart: eligible,
		RetentionStart: maxTime(eligible, now.Add(-sli.ObservationRetention)), State: "unavailable", Freshness: "unknown", Performance: "unknown", Reason: reason, Provisional: true}
	current := projection.WindowValue(value)
	current.Window.ActivatedAt, current.Window.EvaluationValidFrom = objective.ActivatedAt, objective.EvaluationValidFrom
	current.Window.HistoricalRequestedBy, current.Window.HistoricalRequestedAt = objective.HistoricalRequestedBy, objective.HistoricalRequestedAt
	burn1h, burn6h := projection.UnavailableBurn(3600, at, reason), projection.UnavailableBurn(21600, at, reason)
	urgency := slo.ClassifyOperational(slo.OperationalState{QualityState: "unavailable", Freshness: "unknown", PerformanceState: "unknown", Provisional: true})
	reasons, leading := projection.Reasons(urgency.Reasons)
	return projection.OverviewItem{Slo: objective, CurrentState: new("unavailable"), Current: current, Burn1h: burn1h, Burn6h: burn6h,
		Urgency: projection.Urgency(urgency.Group), Reasons: reasons, LeadingReason: leading,
		Exhaustion: projection.Exhaustion(value, burn1h, nil), BudgetHistoryState: &history,
		BudgetSparkline: previous.BudgetSparkline, BudgetHistoryGeneration: previous.BudgetHistoryGeneration}
}
