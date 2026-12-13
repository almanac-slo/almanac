package command

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/almanac-slo/almanac/internal/api"
	"github.com/almanac-slo/almanac/internal/datasourceclient"
	"github.com/almanac-slo/almanac/internal/sli"
)

func (o datasourceOptions) performSLI(parent context.Context, client *datasourceclient.SLIClient, identity *api.SafeIdentity, input []byte) ([]byte, error) {
	var data []byte
	var tag string
	var err error
	switch o.operation {
	case "slis list":
		return client.ListSLIs(parent, o.limit, o.cursor, o.query, o.id)
	case "slis get":
		data, tag, err = client.GetSLI(parent, o.sliID)

	case "slis create":
		if identity.Role != "administrator" && identity.Role != "editor" {
			return nil, datasourceForbidden()
		}
		var value api.SliCreateRequest
		if json.Unmarshal(input, &value) != nil || !validSliCreateInput(input) {
			clear(input)
			return nil, datasourceInvalid("SLI JSON must contain a supported event_counts interval_count definition and no unknown fields")
		}
		clear(input)
		data, tag, err = client.CreateSLI(parent, value, o.key)

	case "slis update":
		if identity.Role != "administrator" && identity.Role != "editor" {
			return nil, datasourceForbidden()
		}
		var value api.SliMetadataWrite
		if json.Unmarshal(input, &value) != nil || !validSliMetadataInput(input) {
			clear(input)
			return nil, datasourceInvalid("SLI updates may change display_name only")
		}
		clear(input)
		data, tag, err = client.UpdateSLIMetadata(parent, o.sliID, o.etag, value)

	case "slis observations":
		return client.SLIObservations(parent, o.sliID, o.limit, o.cursor)

	default:
		return nil, datasourceInvalid("unsupported SLI operation")
	}
	if err != nil {
		return nil, datasourceClientFailure(err)
	}
	return json.Marshal(struct {
		SLI  jsontext.Value `json:"sli"`
		ETag string         `json:"etag"`
	}{jsontext.Value(data), tag})
}
func validSliCreateInput(data []byte) bool {
	var fields map[string]jsontext.Value
	var value api.SliCreateRequest
	if json.Unmarshal(data, &fields) != nil || !exactFields(fields, "name", "display_name", "datasource_id", "measurement_kind", "component_mode", "good_query", "total_query") || json.Unmarshal(data, &value) != nil {
		return false
	}
	return sli.ValidName(value.Name) && strings.TrimSpace(value.Name) == value.Name && value.DisplayName != "" && strings.TrimSpace(value.DisplayName) == value.DisplayName &&
		validCLIUUID(datasourceUUID(value.DatasourceId)) && value.MeasurementKind == "event_counts" && value.ComponentMode == "interval_count" &&
		strings.TrimSpace(value.GoodQuery) != "" && strings.TrimSpace(value.TotalQuery) != ""
}

func validSliMetadataInput(data []byte) bool {
	var fields map[string]jsontext.Value
	var value api.SliMetadataWrite
	return json.Unmarshal(data, &fields) == nil && exactFields(fields, "display_name") && json.Unmarshal(data, &value) == nil &&
		value.DisplayName != "" && strings.TrimSpace(value.DisplayName) == value.DisplayName
}

func writeSLISuccess(stdout io.Writer, result jsontext.Value, operation string) int {
	var page struct {
		Items []jsontext.Value `json:"items"`
	}
	if json.Unmarshal(result, &page) == nil && page.Items != nil {
		if operation == "slis observations" {
			var history api.SliObservationPage
			if json.Unmarshal(result, &history) == nil {
				fmt.Fprintf(stdout, "Earliest queryable interval: %s\n", history.EarliestQueryableIntervalStart.Format(time.RFC3339Nano))
				for _, missing := range history.MissingIntervals {
					fmt.Fprintf(stdout, "%s – %s\tmissing\n", missing.IntervalStart.Format(time.RFC3339Nano), missing.IntervalEnd.Format(time.RFC3339Nano))
				}
				if history.NextCursor != "" {
					fmt.Fprintf(stdout, "Next cursor: %s\n", history.NextCursor)
				}
			}
		}
		if len(page.Items) == 0 {
			if operation == "slis observations" {
				fmt.Fprintln(stdout, "No SLI observations found.")
			} else {
				fmt.Fprintln(stdout, "No SLIs found.")
			}
			return 0
		}
		if operation == "slis observations" {
			for _, item := range page.Items {
				var observation api.SliObservation
				if json.Unmarshal(item, &observation) != nil {
					fmt.Fprintln(stdout, string(item))
					continue
				}
				good, total := "—", "—"
				if observation.GoodCount != nil {
					good = *observation.GoodCount
				}
				if observation.TotalCount != nil {
					total = *observation.TotalCount
				}
				fmt.Fprintf(stdout, "%s – %s\t%s\t%s / %s\n", observation.IntervalStart.Format(time.RFC3339Nano), observation.IntervalEnd.Format(time.RFC3339Nano), observation.Outcome, good, total)
			}
			return 0
		}
		for _, item := range page.Items {
			var sli api.Sli
			if json.Unmarshal(item, &sli) != nil {
				fmt.Fprintln(stdout, string(item))
				continue
			}
			fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\t%s\n", sli.DisplayName, sli.ActivationState, sli.AgentReachability, sli.CollectionProgress, sli.Freshness)
		}
		return 0
	}
	var envelope struct {
		SLI  api.Sli `json:"sli"`
		ETag string  `json:"etag"`
	}
	if json.Unmarshal(result, &envelope) == nil && datasourceUUID(envelope.SLI.Id) != "" {
		value := envelope.SLI
		fmt.Fprintf(stdout, "%s (%s)\n", value.DisplayName, value.Name)
		fmt.Fprintf(stdout, "SLI ID: %s\n", datasourceUUID(value.Id))
		fmt.Fprintf(stdout, "Activation: %s, effective %s UTC\n", value.ActivationState, value.EffectiveFrom.UTC().Format(time.RFC3339Nano))
		fmt.Fprintf(stdout, "Collection: %s; agent %s; freshness %s\n", value.CollectionProgress, value.AgentReachability, value.Freshness)
		fmt.Fprintf(stdout, "Measurement revision %s; resource version %s\n", value.MeasurementRevision, value.Version)
		if observation := value.LatestObservation; observation != nil {
			good, total := "—", "—"
			if observation.GoodCount != nil {
				good = *observation.GoodCount
			}
			if observation.TotalCount != nil {
				total = *observation.TotalCount
			}
			fmt.Fprintf(stdout, "Latest interval %s – %s: %s, %s / %s\n", observation.IntervalStart.Format(time.RFC3339Nano), observation.IntervalEnd.Format(time.RFC3339Nano), observation.Outcome, good, total)
		}
		if envelope.ETag != "" {
			fmt.Fprintf(stdout, "ETag: %s\n", envelope.ETag)
		}
		return 0
	}
	fmt.Fprintln(stdout, string(result))
	return 0
}
