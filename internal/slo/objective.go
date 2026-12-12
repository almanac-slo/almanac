package slo

import "time"

type Objective struct {
	ID, Name, DisplayName                                string
	Version, DefinitionRevision                          int64
	ServiceID, ServiceDisplayName, SliID, SliDisplayName string
	MeasurementRevision                                  int64
	Target                                               string
	RollingWindowSeconds                                 int64
	CadenceSeconds                                       int32
	ActivatedAt, EvaluationValidFrom, SliValidFrom       time.Time
	HistoricalRequestedBy                                *string
	HistoricalRequestedAt                                *time.Time
	CreatedAt, UpdatedAt                                 time.Time
}
