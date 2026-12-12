// Package sloview maps objective metadata for HTTP responses and retained projections.
package sloview

import (
	"strconv"

	"github.com/dsolsona/almanac/internal/api"
	"github.com/dsolsona/almanac/internal/slo"
	"github.com/google/uuid"
)

func Objective(value slo.Objective) api.Slo {
	result := api.Slo{Id: uuid.MustParse(value.ID), Name: value.Name, DisplayName: value.DisplayName, Version: strconv.FormatInt(value.Version, 10),
		DefinitionRevision: strconv.FormatInt(value.DefinitionRevision, 10), ServiceId: uuid.MustParse(value.ServiceID), ServiceDisplayName: value.ServiceDisplayName,
		SliId: uuid.MustParse(value.SliID), SliDisplayName: value.SliDisplayName, Target: value.Target, RollingWindowSeconds: value.RollingWindowSeconds,
		CadenceSeconds: int(value.CadenceSeconds), ActivatedAt: value.ActivatedAt, EvaluationValidFrom: value.EvaluationValidFrom,
		HistoricalRequestedAt: value.HistoricalRequestedAt, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
	if value.HistoricalRequestedBy != nil {
		result.HistoricalRequestedBy = new(uuid.MustParse(*value.HistoricalRequestedBy))
	}
	return result
}
