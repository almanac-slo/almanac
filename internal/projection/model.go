// Package projection owns the durable, transport-independent operational read models.
// The JSON tags also describe existing stored receipts and prepared history.
package projection

import (
	"encoding/json/jsontext"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

type Objective struct {
	ActivatedAt           time.Time  `json:"activated_at"`
	CadenceSeconds        int        `json:"cadence_seconds"`
	CreatedAt             time.Time  `json:"created_at"`
	DefinitionRevision    string     `json:"definition_revision"`
	DisplayName           string     `json:"display_name"`
	EvaluationValidFrom   time.Time  `json:"evaluation_valid_from"`
	HistoricalRequestedAt *time.Time `json:"historical_requested_at"`
	HistoricalRequestedBy *uuid.UUID `json:"historical_requested_by"`
	Id                    uuid.UUID  `json:"id"`
	Name                  string     `json:"name"`
	RollingWindowSeconds  int64      `json:"rolling_window_seconds"`
	ServiceDisplayName    string     `json:"service_display_name"`
	ServiceId             uuid.UUID  `json:"service_id"`
	SliDisplayName        string     `json:"sli_display_name"`
	SliId                 uuid.UUID  `json:"sli_id"`
	Target                string     `json:"target"`
	UpdatedAt             time.Time  `json:"updated_at"`
	Version               string     `json:"version"`
}

type CurrentStatus struct {
	Burn1h        BurnValue          `json:"burn_1h"`
	Burn6h        BurnValue          `json:"burn_6h"`
	Current       Value              `json:"current"`
	CurrentState  *string            `json:"current_state,omitempty"`
	Exhaustion    ExhaustionEstimate `json:"exhaustion"`
	Generation    DerivedGeneration  `json:"generation"`
	LeadingReason UrgencyReason      `json:"leading_reason"`
	Reasons       []UrgencyReason    `json:"reasons"`
	Slo           Objective          `json:"slo"`
	Urgency       Urgency            `json:"urgency"`
}

type BurnValue struct {
	CalculationProvenance *CalculationProvenance `json:"calculation_provenance,omitempty"`
	End                   time.Time              `json:"end"`
	Performance           EvaluationPerformance  `json:"performance"`
	Quality               Quality                `json:"quality"`
	Start                 time.Time              `json:"start"`
	WindowSeconds         int                    `json:"window_seconds"`
}

type CalculationProvenance struct {
	BuildId           *uuid.UUID                `json:"build_id,omitempty"`
	Compatibility     *MaintenanceCompatibility `json:"compatibility,omitempty"`
	ComputedRevision  string                    `json:"computed_revision"`
	RequestedRevision string                    `json:"requested_revision"`
	SourceGeneration  string                    `json:"source_generation"`
}

type MaintenanceCompatibility struct {
	ComparisonId      *uuid.UUID `json:"comparison_id,omitempty"`
	ComputedRevision  string     `json:"computed_revision"`
	End               time.Time  `json:"end"`
	IndexedThrough    string     `json:"indexed_through"`
	Kind              string     `json:"kind"`
	RequestedRevision string     `json:"requested_revision"`
	Start             time.Time  `json:"start"`
}

type EvaluationPerformance struct {
	AllowedBudget     *string                         `json:"allowed_budget"`
	Attainment        *string                         `json:"attainment"`
	Bad               *string                         `json:"bad"`
	BudgetUnit        EvaluationPerformanceBudgetUnit `json:"budget_unit"`
	Burn              *string                         `json:"burn"`
	ConsumedFraction  *string                         `json:"consumed_fraction"`
	Good              *string                         `json:"good"`
	ObservedState     *string                         `json:"observed_state"`
	Provisional       bool                            `json:"provisional"`
	Reason            *string                         `json:"reason"`
	RemainingBudget   *string                         `json:"remaining_budget"`
	RemainingFraction *string                         `json:"remaining_fraction"`
	State             EvaluationPerformanceState      `json:"state"`
	Total             *string                         `json:"total"`
}

type EvaluationPerformanceBudgetUnit string

func (v EvaluationPerformanceBudgetUnit) Valid() bool {
	switch v {
	case "events":
		return true
	}
	return false
}

type EvaluationPerformanceState string

func (v EvaluationPerformanceState) Valid() bool {
	switch v {
	case "met", "not_applicable", "unknown", "violated":
		return true
	}
	return false
}

type Quality struct {
	Coverage             *string          `json:"coverage"`
	ExcludedGood         jsontext.Value   `json:"excluded_good,omitzero"`
	ExcludedIntervals    *int64           `json:"excluded_intervals,omitempty"`
	ExcludedTotal        jsontext.Value   `json:"excluded_total,omitzero"`
	ExpectedIntervals    int64            `json:"expected_intervals"`
	ExpiredIntervals     int64            `json:"expired_intervals"`
	FirstObservationAt   *time.Time       `json:"first_observation_at"`
	Freshness            QualityFreshness `json:"freshness"`
	KnownEmptyIntervals  int64            `json:"known_empty_intervals"`
	LastObservationAt    *time.Time       `json:"last_observation_at"`
	LatestReceiptAt      *time.Time       `json:"latest_receipt_at"`
	MissingIntervals     int64            `json:"missing_intervals"`
	ObservedIntervals    int64            `json:"observed_intervals"`
	Reason               *string          `json:"reason,omitempty"`
	State                QualityState     `json:"state"`
	ZeroTrafficIntervals int64            `json:"zero_traffic_intervals"`
}

type QualityFreshness string

func (v QualityFreshness) Valid() bool {
	switch v {
	case "fresh", "stale", "unknown":
		return true
	}
	return false
}

type QualityState string

func (v QualityState) Valid() bool {
	switch v {
	case "complete", "excluded", "expired_history", "no_data", "not_applicable", "not_yet_eligible", "partial", "unavailable", "zero_traffic":
		return true
	}
	return false
}

type Value struct {
	CalculationProvenance *CalculationProvenance `json:"calculation_provenance,omitempty"`
	EvaluationAt          time.Time              `json:"evaluation_at"`
	Performance           EvaluationPerformance  `json:"performance"`
	Quality               Quality                `json:"quality"`
	Window                EvaluationWindow       `json:"window"`
}

type EvaluationWindow struct {
	ActivatedAt           time.Time  `json:"activated_at"`
	EffectiveStart        time.Time  `json:"effective_start"`
	EligibleStart         time.Time  `json:"eligible_start"`
	End                   time.Time  `json:"end"`
	EvaluationValidFrom   time.Time  `json:"evaluation_valid_from"`
	HistoricalRequestedAt *time.Time `json:"historical_requested_at"`
	HistoricalRequestedBy *uuid.UUID `json:"historical_requested_by"`
	RequestedStart        time.Time  `json:"requested_start"`
	RetentionStart        time.Time  `json:"retention_start"`
}

type ExhaustionEstimate struct {
	Assumptions          []string                `json:"assumptions"`
	BadEventsPerHour     *string                 `json:"bad_events_per_hour"`
	CurrentQuality       Quality                 `json:"current_quality"`
	HoursUntilExhaustion *string                 `json:"hours_until_exhaustion"`
	OneHourQuality       Quality                 `json:"one_hour_quality"`
	Reason               *string                 `json:"reason,omitempty"`
	RemainingEvents      *string                 `json:"remaining_events"`
	State                ExhaustionEstimateState `json:"state"`
}

type ExhaustionEstimateState string

func (v ExhaustionEstimateState) Valid() bool {
	switch v {
	case "estimated", "exhausted", "unavailable":
		return true
	}
	return false
}

type DerivedGeneration struct {
	CalculationLagSeconds float32    `json:"calculation_lag_seconds"`
	CalculationVersion    string     `json:"calculation_version"`
	DefinitionRevision    string     `json:"definition_revision"`
	EvaluatedThrough      time.Time  `json:"evaluated_through"`
	ExclusionRevision     string     `json:"exclusion_revision"`
	GenerationId          uuid.UUID  `json:"generation_id"`
	MeasurementRevision   string     `json:"measurement_revision"`
	PublishedAt           time.Time  `json:"published_at"`
	RetentionStart        *time.Time `json:"retention_start,omitempty"`
	SourceGeneration      string     `json:"source_generation"`
}

type UrgencyReason struct {
	Code        UrgencyReasonCode `json:"code"`
	Provisional bool              `json:"provisional"`
}

type UrgencyReasonCode string

func (v UrgencyReasonCode) Valid() bool {
	switch v {
	case "budget_below_half", "complete_window_violation", "evaluation_unavailable", "excluded", "expired_history", "high_1h_burn", "incomplete_coverage", "low_observed_budget", "negative_observed_budget", "no_data", "not_yet_eligible", "on_track", "short_burn_unavailable", "stale_observations", "zero_traffic":
		return true
	}
	return false
}

type Urgency string

func (v Urgency) Valid() bool {
	switch v {
	case "healthy", "needs_attention", "watch":
		return true
	}
	return false
}

type OverviewPage struct {
	GroupCounts    UrgencyCounts  `json:"group_counts"`
	Items          []OverviewItem `json:"items"`
	NextCursor     string         `json:"next_cursor"`
	PreviousCursor string         `json:"previous_cursor"`
	SnapshotId     uuid.UUID      `json:"snapshot_id"`
}

type UrgencyCounts struct {
	Healthy        int64 `json:"healthy"`
	NeedsAttention int64 `json:"needs_attention"`
	Watch          int64 `json:"watch"`
}

type OverviewItem struct {
	BudgetHistoryGeneration *DerivedGeneration `json:"budget_history_generation,omitempty"`
	BudgetHistoryState      *string            `json:"budget_history_state,omitempty"`
	BudgetSparkline         []Sample           `json:"budget_sparkline"`
	Burn1h                  BurnValue          `json:"burn_1h"`
	Burn6h                  BurnValue          `json:"burn_6h"`
	Current                 Value              `json:"current"`
	CurrentState            *string            `json:"current_state,omitempty"`
	Exhaustion              ExhaustionEstimate `json:"exhaustion"`
	Generation              *DerivedGeneration `json:"generation,omitempty"`
	LeadingReason           UrgencyReason      `json:"leading_reason"`
	Reasons                 []UrgencyReason    `json:"reasons"`
	Slo                     Objective          `json:"slo"`
	Urgency                 Urgency            `json:"urgency"`
}

type Sample struct {
	AllowedBudget         *string                `json:"allowed_budget"`
	Attainment            *string                `json:"attainment"`
	BucketEnd             time.Time              `json:"bucket_end"`
	BucketStart           time.Time              `json:"bucket_start"`
	Burn                  *string                `json:"burn"`
	CalculationProvenance *CalculationProvenance `json:"calculation_provenance,omitempty"`
	DisplayCoverage       *DisplayCoverage       `json:"display_coverage,omitempty"`
	EvaluationAt          time.Time              `json:"evaluation_at"`
	Good                  *string                `json:"good"`
	Quality               Quality                `json:"quality"`
	ReceivedAt            *time.Time             `json:"received_at"`
	RemainingBudget       *string                `json:"remaining_budget"`
	RemainingFraction     *string                `json:"remaining_fraction"`
	RetainedExtrema       []Extremum             `json:"retained_extrema"`
	Revision              string                 `json:"revision"`
	State                 SampleState            `json:"state"`
	Total                 *string                `json:"total"`
}

type DisplayCoverage struct {
	Freshness     []string `json:"freshness"`
	QualityStates []string `json:"quality_states"`
	States        []string `json:"states"`
}

type Extremum string

func (v Extremum) Valid() bool {
	switch v {
	case "first", "last", "maximum", "minimum":
		return true
	}
	return false
}

type SampleState string

func (v SampleState) Valid() bool {
	switch v {
	case "excluded", "expired", "known_empty", "missing", "not_applicable", "observed", "partial", "stale", "zero_traffic":
		return true
	}
	return false
}

type Detail struct {
	AttainmentSeries   Series                 `json:"attainment_series"`
	BudgetSeries       Series                 `json:"budget_series"`
	Burn1h             BurnValue              `json:"burn_1h"`
	Burn6h             BurnValue              `json:"burn_6h"`
	BurnSeries         Series                 `json:"burn_series"`
	CalculationVersion string                 `json:"calculation_version"`
	ComplianceSeries   DailyComplianceSeries  `json:"compliance_series"`
	ComplianceSummary  DailyComplianceSummary `json:"compliance_summary"`
	Context            Source                 `json:"context"`
	Current            Value                  `json:"current"`
	EffectiveAt        time.Time              `json:"effective_at"`
	EvaluationId       uuid.UUID              `json:"evaluation_id"`
	Exhaustion         ExhaustionEstimate     `json:"exhaustion"`
	Generation         *DerivedGeneration     `json:"generation,omitempty"`
	HistoryPreparation *struct {
		Failed       bool  `json:"failed"`
		ReadySeconds int64 `json:"ready_seconds"`
		TotalSeconds int64 `json:"total_seconds"`
	} `json:"history_preparation,omitempty"`
	LeadingReason UrgencyReason   `json:"leading_reason"`
	Objective     Objective       `json:"objective"`
	Range         Range           `json:"range"`
	Reasons       []UrgencyReason `json:"reasons"`
	RequestedAt   time.Time       `json:"requested_at"`
	SnapshotKind  string          `json:"snapshot_kind"`
	Urgency       Urgency         `json:"urgency"`
}

type Series struct {
	BurnWindowSeconds *int     `json:"burn_window_seconds"`
	Kind              string   `json:"kind"`
	Samples           []Sample `json:"samples"`
}

type DailyComplianceSeries struct {
	Days []DailyComplianceDay `json:"days"`
	Kind string               `json:"kind"`
}

type DailyComplianceDay struct {
	CalculationProvenance *CalculationProvenance `json:"calculation_provenance,omitempty"`
	DayEnd                time.Time              `json:"day_end"`
	DayStart              time.Time              `json:"day_start"`
	DefinitionRevision    string                 `json:"definition_revision"`
	EffectiveAt           time.Time              `json:"effective_at"`
	Explanation           string                 `json:"explanation"`
	Performance           EvaluationPerformance  `json:"performance"`
	Quality               Quality                `json:"quality"`
	RequestedAt           time.Time              `json:"requested_at"`
	SloId                 uuid.UUID              `json:"slo_id"`
	Status                string                 `json:"status"`
	Target                string                 `json:"target"`
	UtcDate               openapi_types.Date     `json:"utc_date"`
}

type DailyComplianceSummary struct {
	EvaluableDays     int `json:"evaluable_days"`
	MetDays           int `json:"met_days"`
	NotApplicableDays int `json:"not_applicable_days"`
	UnknownDays       int `json:"unknown_days"`
	ViolatedDays      int `json:"violated_days"`
}

type Source struct {
	DatasourceDisplayName  string    `json:"datasource_display_name"`
	DatasourceId           uuid.UUID `json:"datasource_id"`
	GoodQuery              string    `json:"good_query"`
	MeasurementRevision    string    `json:"measurement_revision"`
	PollingIntervalSeconds int       `json:"polling_interval_seconds"`
	SettlingDelaySeconds   int       `json:"settling_delay_seconds"`
	SliDisplayName         string    `json:"sli_display_name"`
	SliId                  uuid.UUID `json:"sli_id"`
	SliName                string    `json:"sli_name"`
	TotalQuery             string    `json:"total_query"`
}

type Range struct {
	BucketBounds         string    `json:"bucket_bounds"`
	EffectiveEnd         time.Time `json:"effective_end"`
	EffectiveStart       time.Time `json:"effective_start"`
	MaxSamplesPerSeries  int       `json:"max_samples_per_series"`
	Reduced              bool      `json:"reduced"`
	RequestedEnd         time.Time `json:"requested_end"`
	RequestedStart       time.Time `json:"requested_start"`
	ResolutionSeconds    int       `json:"resolution_seconds"`
	SourceCadenceSeconds int       `json:"source_cadence_seconds"`
}

type Evaluation struct {
	CalculationVersion string                `json:"calculation_version"`
	EffectiveEnd       time.Time             `json:"effective_end"`
	EvaluationId       uuid.UUID             `json:"evaluation_id"`
	Objective          EvaluationObjective   `json:"objective"`
	Performance        EvaluationPerformance `json:"performance"`
	Quality            EvaluationQuality     `json:"quality"`
	RequestedAt        time.Time             `json:"requested_at"`
	SnapshotKind       string                `json:"snapshot_kind"`
	Timeline           EvaluationTimeline    `json:"timeline"`
	Window             EvaluationWindow      `json:"window"`
}

type EvaluationObjective struct {
	CadenceSeconds       int       `json:"cadence_seconds"`
	DefinitionRevision   string    `json:"definition_revision"`
	MeasurementRevision  string    `json:"measurement_revision"`
	Method               string    `json:"method"`
	RollingWindowSeconds int64     `json:"rolling_window_seconds"`
	SliId                uuid.UUID `json:"sli_id"`
	SloId                uuid.UUID `json:"slo_id"`
	Target               string    `json:"target"`
}

type EvaluationQuality struct {
	Coverage             *string    `json:"coverage"`
	ExpectedIntervals    int64      `json:"expected_intervals"`
	ExpiredIntervals     int64      `json:"expired_intervals"`
	FirstObservationAt   *time.Time `json:"first_observation_at"`
	Freshness            string     `json:"freshness"`
	KnownEmptyIntervals  int64      `json:"known_empty_intervals"`
	LastObservationAt    *time.Time `json:"last_observation_at"`
	LatestReceiptAt      *time.Time `json:"latest_receipt_at"`
	MissingIntervals     int64      `json:"missing_intervals"`
	ObservedIntervals    int64      `json:"observed_intervals"`
	State                string     `json:"state"`
	ZeroTrafficIntervals int64      `json:"zero_traffic_intervals"`
}

type EvaluationTimeline struct {
	CadenceSeconds int            `json:"cadence_seconds"`
	End            time.Time      `json:"end"`
	Items          []TimelineItem `json:"items"`
	MaxIntervals   int            `json:"max_intervals"`
	Start          time.Time      `json:"start"`
}

type TimelineItem struct {
	Attainment *string    `json:"attainment"`
	Burn       *string    `json:"burn"`
	End        time.Time  `json:"end"`
	Good       *string    `json:"good"`
	ReceivedAt *time.Time `json:"received_at"`
	Start      time.Time  `json:"start"`
	State      string     `json:"state"`
	Total      *string    `json:"total"`
}

type HistoryValuePage struct {
	Days        []DailyComplianceDay `json:"days"`
	Generation  DerivedGeneration    `json:"generation"`
	Lane        string               `json:"lane"`
	NextOffset  *int                 `json:"next_offset"`
	Offset      int                  `json:"offset"`
	Samples     []Sample             `json:"samples"`
	TotalValues int                  `json:"total_values"`
}

type PreparationPage struct {
	Items     []PreparationJob `json:"items"`
	Truncated bool             `json:"truncated"`
}

type PreparationJob struct {
	Attempts      int       `json:"attempts"`
	ErrorCode     string    `json:"error_code"`
	Id            uuid.UUID `json:"id"`
	NextAttemptAt time.Time `json:"next_attempt_at"`
	Stage         string    `json:"stage"`
	State         string    `json:"state"`
}

type SliMeasurementBucket struct {
	End         time.Time `json:"end"`
	Failed      int64     `json:"failed"`
	Good        *string   `json:"good"`
	Incomplete  int64     `json:"incomplete"`
	KnownEmpty  int64     `json:"known_empty"`
	Missing     int64     `json:"missing"`
	Observed    int64     `json:"observed"`
	Start       time.Time `json:"start"`
	Total       *string   `json:"total"`
	ZeroTraffic int64     `json:"zero_traffic"`
}
