package datasourceclient

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/almanac-slo/almanac/internal/api"
	"github.com/almanac-slo/almanac/internal/httpwire"
	"github.com/almanac-slo/almanac/internal/setupclient"
	"github.com/almanac-slo/almanac/internal/sli"
)

type SLIClient struct {
	ops setupclient.SLIOperations
	transport
}

func NewSLI(ops setupclient.SLIOperations, editor api.RequestEditorFn) *SLIClient {
	return &SLIClient{ops: ops, transport: transport{editor: editor}}
}

func (c *SLIClient) ListSLIs(ctx context.Context, limit int, cursor, query, datasourceID string) ([]byte, error) {
	if limit < 1 || limit > 200 || len(cursor) > 512 || !utf8.ValidString(query) || utf8.RuneCountInString(query) > 128 || strings.IndexFunc(query, unicode.IsControl) >= 0 || len(datasourceID) > 0 && !uuidPattern.MatchString(datasourceID) {
		return nil, invalid()
	}
	p := &api.ListSlisParams{Limit: pageLimit(limit)}
	if cursor != "" {
		p.Cursor = pageCursor(cursor)
	}
	if query != "" {
		p.Q = &query
	}
	if datasourceID != "" {
		id, err := parseID(datasourceID)
		if err != nil {
			return nil, err
		}
		p.DatasourceId = &id
	}
	r, err := c.ops.ListSlis(ctx, p, c.editor)
	return c.readLimit(r, err, http.StatusOK, validSliPage, maxSLIPageBody)
}

func (c *SLIClient) GetSLI(ctx context.Context, rawID string) ([]byte, string, error) {
	id, err := parseSliID(rawID)
	if err != nil {
		return nil, "", err
	}
	r, err := c.ops.GetSli(ctx, id, c.editor)
	data, err := c.read(r, err, http.StatusOK, validSli)
	if err != nil {
		return nil, "", err
	}
	var value api.Sli
	if json.Unmarshal(data, &value) != nil || uuidText(value.Id) != rawID {
		return nil, "", protocol()
	}
	etag := r.Header.Get("ETag")
	if etag != sliETag(rawID, value.Version) {
		return nil, "", protocol()
	}
	return data, etag, nil
}

func (c *SLIClient) CreateSLI(ctx context.Context, value api.SliCreateRequest, key string) ([]byte, string, error) {
	if !validKey(key) {
		return nil, "", invalid()
	}
	params := &api.CreateSliParams{IdempotencyKey: api.IdempotencyKey(key)}
	r, err := c.ops.CreateSli(ctx, params, value, c.mutationEditor(key, ""))
	data, err := c.read(r, err, http.StatusCreated, validSli)
	if failure, ok := errors.AsType[*Failure](err); ok && (failure.Status == 0 || failure.Status >= 500) {
		failure.Unknown = true
		failure.Code = "outcome_unknown"
		failure.Message = "SLI creation outcome is unknown; repeat the exact command with the same idempotency key and protected input file"
	}
	if err != nil {
		return nil, "", err
	}
	var created api.Sli
	if json.Unmarshal(data, &created) != nil {
		return nil, "", protocol()
	}
	etag := r.Header.Get("ETag")
	if etag != sliETag(uuidText(created.Id), created.Version) {
		return nil, "", &Failure{Code: "outcome_unknown", Message: "SLI creation succeeded but its resource version could not be confirmed; inspect the SLI list before continuing", Unknown: true}
	}
	return data, etag, nil
}

func (c *SLIClient) UpdateSLIMetadata(ctx context.Context, rawID, etag string, value api.SliMetadataWrite) ([]byte, string, error) {
	id, err := parseSliID(rawID)
	if err != nil {
		return nil, "", err
	}
	if _, ok := httpwire.Version(etag, "sli", rawID); !ok {
		return nil, "", invalid()
	}
	params := &api.PatchSliMetadataParams{IfMatch: api.SliIfMatch(etag)}
	r, err := c.ops.PatchSliMetadata(ctx, id, params, value, c.mutationEditor("", etag))
	data, err := c.read(r, err, http.StatusOK, validSli)
	if failure, ok := errors.AsType[*Failure](err); ok && (failure.Status == 0 || failure.Status >= 500) {
		failure.Unknown = true
		failure.Code = "outcome_unknown"
		failure.Message = "SLI metadata update outcome is unknown; retrieve the SLI and reconcile its current version before retrying"
	}
	if err != nil {
		return nil, "", err
	}
	var updated api.Sli
	if json.Unmarshal(data, &updated) != nil {
		return nil, "", protocol()
	}
	newETag := r.Header.Get("ETag")
	if newETag != sliETag(rawID, updated.Version) {
		return nil, "", &Failure{Code: "outcome_unknown", Message: "SLI metadata update may have completed but its version could not be confirmed; retrieve the SLI before retrying", Unknown: true}
	}
	return data, newETag, nil
}

func (c *SLIClient) SLIObservations(ctx context.Context, rawID string, limit int, cursor string) ([]byte, error) {
	id, err := parseSliID(rawID)
	if err != nil || limit < 1 || limit > 200 || len(cursor) > 512 {
		return nil, invalid()
	}
	p := &api.ListSliObservationsParams{Limit: pageLimit(limit)}
	if cursor != "" {
		p.Cursor = pageCursor(cursor)
	}
	r, err := c.ops.ListSliObservations(ctx, id, p, c.editor)
	return c.read(r, err, http.StatusOK, validSliObservationPage)
}

func validSli(data []byte) bool {
	var value api.Sli
	var fields map[string]jsontext.Value
	if json.Unmarshal(data, &fields) != nil || !fieldsWithOptional(fields, []string{
		"activated_at", "activation_state", "agent_id", "agent_reachability", "collection_progress", "component_mode", "created_at",
		"datasource_id", "datasource_version", "display_name", "effective_from", "freshness", "good_query", "id",
		"last_attempt_at", "last_observation_at", "latest_observation", "measurement_kind", "measurement_revision",
		"name", "next_expected_execution_at", "polling_interval_seconds", "settling_delay_seconds", "total_query", "updated_at", "version",
	}, "datasource_display_name", "recent_measurement_window_start", "recent_measurement_window_end", "recent_measurements", "linked_slos") || json.Unmarshal(data, &value) != nil {
		return false
	}
	if !uuidPattern.MatchString(uuidText(value.Id)) || !uuidPattern.MatchString(uuidText(value.DatasourceId)) || !uuidPattern.MatchString(uuidText(value.AgentId)) ||
		!positiveDecimal(value.Version) || !positiveDecimal(value.MeasurementRevision) || !positiveDecimal(value.DatasourceVersion) ||
		value.MeasurementKind != "event_counts" || value.ComponentMode != "interval_count" || value.Name == "" || value.DisplayName == "" ||
		value.PollingIntervalSeconds < 15 || value.SettlingDelaySeconds != 60 || value.EffectiveFrom.IsZero() || value.ActivatedAt != nil && value.ActivatedAt.IsZero() || value.CreatedAt.IsZero() || value.UpdatedAt.IsZero() ||
		!value.ActivationState.Valid() || !value.AgentReachability.Valid() || !value.CollectionProgress.Valid() || !value.Freshness.Valid() {
		return false
	}
	if fields["latest_observation"].Kind() != jsontext.KindNull && !validSliObservation(fields["latest_observation"]) {
		return false
	}
	return validSliListProjection(fields, value)
}

func validSliList(values []byte) bool {
	var fields map[string]jsontext.Value
	var value api.Sli
	if json.Unmarshal(values, &fields) != nil || !validSli(values) || json.Unmarshal(values, &value) != nil {
		return false
	}
	_, hasDatasourceName := fields["datasource_display_name"]
	return hasDatasourceName && fields["recent_measurements"].Kind() == jsontext.KindBeginArray &&
		fields["linked_slos"].Kind() == jsontext.KindBeginObject
}

func validSliListProjection(fields map[string]jsontext.Value, value api.Sli) bool {
	if raw, exists := fields["datasource_display_name"]; exists && raw.Kind() != jsontext.KindNull {
		var name string
		if json.Unmarshal(raw, &name) != nil || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 128 {
			return false
		}
	}
	start, hasStart := fields["recent_measurement_window_start"]
	end, hasEnd := fields["recent_measurement_window_end"]
	if hasStart != hasEnd || hasStart && (start.Kind() != end.Kind() || (value.RecentMeasurementWindowStart == nil) != (value.RecentMeasurementWindowEnd == nil)) {
		return false
	}
	if hasStart && start.Kind() != jsontext.KindNull && (value.RecentMeasurementWindowStart.IsZero() || value.RecentMeasurementWindowEnd.IsZero() || !value.RecentMeasurementWindowEnd.After(*value.RecentMeasurementWindowStart)) {
		return false
	}
	if value.RecentMeasurements != nil {
		if len(*value.RecentMeasurements) > 12 {
			return false
		}
		var rawItems []jsontext.Value
		if json.Unmarshal(fields["recent_measurements"], &rawItems) != nil || len(rawItems) != len(*value.RecentMeasurements) {
			return false
		}
		for _, raw := range rawItems {
			var sample api.SliRecentMeasurement
			var sampleFields map[string]jsontext.Value
			if json.Unmarshal(raw, &sampleFields) != nil || !exactFields(sampleFields, "interval_start", "interval_end", "state", "good_count", "total_count") ||
				json.Unmarshal(raw, &sample) != nil || sample.IntervalStart.IsZero() || !sample.IntervalEnd.After(sample.IntervalStart) || !sample.State.Valid() {
				return false
			}
			numeric := sample.State == "observed" || sample.State == "zero_traffic"
			if numeric {
				if sample.GoodCount == nil || sample.TotalCount == nil {
					return false
				}
				_, total, err := sli.ValidateIntervalCounts(*sample.GoodCount, *sample.TotalCount)
				if err != nil {
					return false
				}
				normalizedTotal := sli.NormalizeDecimal(total)
				if sample.State == "zero_traffic" && normalizedTotal != "0" || sample.State == "observed" && normalizedTotal == "0" {
					return false
				}
			} else if sample.GoodCount != nil || sample.TotalCount != nil {
				return false
			}
		}
	}
	if value.LinkedSlos != nil {
		var linkedFields map[string]jsontext.Value
		var linkedItems []jsontext.Value
		if json.Unmarshal(fields["linked_slos"], &linkedFields) != nil || !exactFields(linkedFields, "items", "total_count") ||
			json.Unmarshal(linkedFields["items"], &linkedItems) != nil || len(linkedItems) != len(value.LinkedSlos.Items) ||
			len(value.LinkedSlos.Items) > 5 || value.LinkedSlos.TotalCount < 0 || value.LinkedSlos.TotalCount < len(value.LinkedSlos.Items) {
			return false
		}
		for index, linked := range value.LinkedSlos.Items {
			var linkedFields map[string]jsontext.Value
			if json.Unmarshal(linkedItems[index], &linkedFields) != nil || !exactFields(linkedFields, "id", "name", "display_name") ||
				!uuidPattern.MatchString(uuidText(linked.Id)) || linked.Name == "" || len(linked.Name) > 63 || linked.DisplayName == "" || !utf8.ValidString(linked.DisplayName) || utf8.RuneCountInString(linked.DisplayName) > 128 {
				return false
			}
		}
	}
	return true
}

func validSliPage(data []byte) bool {
	var value api.SliPage
	var fields map[string]jsontext.Value
	var raw struct {
		Items []jsontext.Value `json:"items"`
	}
	if json.Unmarshal(data, &fields) != nil || !exactFields(fields, "items", "next_cursor") ||
		json.Unmarshal(data, &raw) != nil || json.Unmarshal(data, &value) != nil || len(raw.Items) != len(value.Items) || len(value.Items) > 200 || len(value.NextCursor) > 512 {
		return false
	}
	for _, item := range raw.Items {
		if !validSliList(item) {
			return false
		}
	}
	return true
}

func validSliObservationPage(data []byte) bool {
	var value api.SliObservationPage
	var fields map[string]jsontext.Value
	var raw struct {
		Items []jsontext.Value `json:"items"`
	}
	if json.Unmarshal(data, &fields) != nil || !exactFields(fields, "items", "next_cursor", "earliest_queryable_interval_start", "inspected_start", "inspected_end", "missing_intervals") ||
		json.Unmarshal(data, &raw) != nil || json.Unmarshal(data, &value) != nil || len(raw.Items) != len(value.Items) || len(value.Items) > 200 || len(value.NextCursor) > 512 {
		return false
	}
	if value.EarliestQueryableIntervalStart.IsZero() || len(value.MissingIntervals) > 200 || (value.InspectedStart == nil) != (value.InspectedEnd == nil) {
		return false
	}
	if value.InspectedStart != nil && !value.InspectedStart.Before(*value.InspectedEnd) {
		return false
	}
	for _, interval := range value.MissingIntervals {
		if interval.IntervalStart.IsZero() || !interval.IntervalStart.Before(interval.IntervalEnd) {
			return false
		}
	}
	for _, item := range raw.Items {
		if !validSliObservation(item) {
			return false
		}
	}
	return true
}

func validSliObservation(data []byte) bool {
	var value api.SliObservation
	var fields map[string]jsontext.Value
	if json.Unmarshal(data, &fields) != nil || !exactFields(fields, "error_code", "good_count", "interval_end", "interval_start", "measurement_revision", "missing_components", "observation_id", "outcome", "recorded_at", "total_count") || json.Unmarshal(data, &value) != nil ||
		!uuidPattern.MatchString(uuidText(value.ObservationId)) || !positiveDecimal(value.MeasurementRevision) || value.IntervalStart.IsZero() || value.IntervalEnd.IsZero() || value.RecordedAt.IsZero() || !value.Outcome.Valid() {
		return false
	}
	for _, component := range value.MissingComponents {
		if !component.Valid() {
			return false
		}
	}
	if value.ErrorCode != nil && !value.ErrorCode.Valid() {
		return false
	}
	switch value.Outcome {
	case api.SliObservationOutcomeObserved:
		if value.GoodCount == nil || value.TotalCount == nil || value.ErrorCode != nil || len(value.MissingComponents) != 0 {
			return false
		}
		_, _, err := sli.ValidateCounts(*value.GoodCount, *value.TotalCount)
		return err == nil
	case api.SliObservationOutcomeCompleteEmpty:
		return value.GoodCount == nil && value.TotalCount == nil && value.ErrorCode == nil && len(value.MissingComponents) == 0
	case api.SliObservationOutcomeIncomplete:
		return value.GoodCount == nil && value.TotalCount == nil && value.ErrorCode == nil && len(value.MissingComponents) > 0
	case api.SliObservationOutcomeFailed:
		return value.GoodCount == nil && value.TotalCount == nil && value.ErrorCode != nil && len(value.MissingComponents) == 0
	default:
		return false
	}
}

func pageLimit(value int) *api.PageLimit {
	converted := api.PageLimit(value)
	return &converted
}

func pageCursor(value string) *api.PageCursor {
	converted := api.PageCursor(value)
	return &converted
}

func parseSliID(raw string) (api.SliId, error) {
	if !uuidPattern.MatchString(raw) {
		return api.SliId{}, invalid()
	}
	var id api.SliId
	if json.Unmarshal([]byte(strconv.Quote(raw)), &id) != nil {
		return api.SliId{}, invalid()
	}
	return id, nil
}

func sliETag(id, version string) string { return `"sli:` + id + ":" + version + `"` }
