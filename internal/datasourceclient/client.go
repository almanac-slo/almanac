// Package datasourceclient implements the bounded authenticated CLI surface for
// datasource configuration and remote diagnostics.
package datasourceclient

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/almanac-slo/almanac/internal/agentprotocol"
	"github.com/almanac-slo/almanac/internal/api"
	"github.com/almanac-slo/almanac/internal/httpwire"
	"github.com/almanac-slo/almanac/internal/setupclient"
)

const (
	maxBody = 512 << 10
	// SLI pages may return a shorter complete projection prefix to respect this cap.
	maxSLIPageBody            = 10 << 20
	maxDiagnosticResponseBody = (1 << 20) + (1 << 18)
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Client struct {
	ops setupclient.DatasourceOperations
	transport
}

func New(ops setupclient.DatasourceOperations, editor api.RequestEditorFn) *Client {
	return &Client{ops: ops, transport: transport{editor: editor}}
}

func (c *Client) List(ctx context.Context, limit int, cursor string) ([]byte, error) {
	if limit < 1 || limit > 200 || len(cursor) > 512 {
		return nil, invalid()
	}
	p := &api.GetDatasourcesParams{Limit: &limit}
	if cursor != "" {
		p.Cursor = &cursor
	}
	r, err := c.ops.GetDatasources(ctx, p, c.editor)
	return c.read(r, err, http.StatusOK, func(data []byte) bool {
		var value api.DatasourcePage
		return json.Unmarshal(data, &value) == nil && len(value.Items) <= 200 && validDatasourcePage(data, value)
	})
}

// Providers lists agent-specific readiness for all supported datasource profiles.
func (c *Client) Providers(ctx context.Context, agentID string) ([]byte, error) {
	var params *api.GetProvidersParams
	if agentID != "" {
		id, err := parseID(agentID)
		if err != nil {
			return nil, err
		}
		params = &api.GetProvidersParams{AgentId: &id}
	}
	r, err := c.ops.GetProviders(ctx, params, c.editor)
	return c.read(r, err, http.StatusOK, func(data []byte) bool {
		var value api.ProviderPage
		var fields map[string]jsontext.Value
		var raw struct {
			Items []jsontext.Value `json:"items"`
		}
		if json.Unmarshal(data, &fields) != nil || !exactFields(fields, "items") || json.Unmarshal(data, &raw) != nil ||
			json.Unmarshal(data, &value) != nil || len(value.Items) > 256 || len(raw.Items) != len(value.Items) {
			return false
		}
		for index, descriptor := range value.Items {
			var descriptorFields map[string]jsontext.Value
			if json.Unmarshal(raw.Items[index], &descriptorFields) != nil || !exactFields(descriptorFields, "applied_configuration_revision", "availability", "configuration_failure_code", "configuration_failure_revision", "configuration_format", "desired_configuration_revision", "operations", "provider") {
				return false
			}
			if !agentprotocol.ValidProvider(string(descriptor.Provider), string(descriptor.ConfigurationFormat)) || !descriptor.Availability.Valid() || len(descriptor.Operations) > 16 {
				return false
			}
			for _, operation := range descriptor.Operations {
				if operation != "connection_test" && operation != "query_preview" {
					return false
				}
			}
		}
		return true
	})
}

func (c *Client) Get(ctx context.Context, rawID string) ([]byte, string, error) {
	id, err := parseID(rawID)
	if err != nil {
		return nil, "", err
	}
	r, err := c.ops.GetDatasource(ctx, id, nil, c.editor)
	data, err := c.read(r, err, http.StatusOK, validDatasource)
	if err != nil {
		return nil, "", err
	}
	var value api.Datasource
	if json.Unmarshal(data, &value) != nil || uuidText(value.Id) != rawID {
		return nil, "", protocol()
	}
	etag := r.Header.Get("ETag")
	if etag != `"datasource:`+rawID+":"+value.Version+`"` {
		return nil, "", protocol()
	}
	return data, etag, nil
}

func (c *Client) Create(ctx context.Context, value api.DatasourceWrite, key string) ([]byte, error) {
	if !validKey(key) {
		return nil, invalid()
	}
	params := &api.PostDatasourcesParams{IdempotencyKey: api.IdempotencyKey(key)}
	r, err := c.ops.PostDatasources(ctx, params, value, c.mutationEditor(key, ""))
	data, err := c.read(r, err, http.StatusCreated, validDatasource)
	if failure, ok := errors.AsType[*Failure](err); ok && (failure.Status == 0 || failure.Status >= 500) {
		failure.Unknown = true
		failure.Code = "outcome_unknown"
		failure.Message = "create outcome is unknown; repeat the exact command with the same idempotency key and protected input file"
	}
	if err == nil && r.Header.Get("ETag") != `"datasource:`+mustDatasourceID(data)+":"+mustDatasourceVersion(data)+`"` {
		return nil, &Failure{Code: "outcome_unknown", Message: "create succeeded but its resource version could not be confirmed; inspect the datasource list before continuing", Unknown: true}
	}
	return data, err
}

func (c *Client) Update(ctx context.Context, rawID, etag string, value api.DatasourceWrite) ([]byte, error) {
	id, err := parseID(rawID)
	if err != nil {
		return nil, err
	}
	if etag != `"datasource:`+rawID+":"+etagVersion(etag, rawID)+`"` || etagVersion(etag, rawID) == "" {
		return nil, invalid()
	}
	params := &api.PutDatasourceParams{IfMatch: api.DatasourceIfMatch(etag)}
	r, err := c.ops.PutDatasource(ctx, id, params, value, c.mutationEditor("", etag))
	data, err := c.read(r, err, http.StatusOK, validDatasource)
	if failure, ok := errors.AsType[*Failure](err); ok && (failure.Status == 0 || failure.Status >= 500) {
		failure.Unknown = true
		failure.Code = "outcome_unknown"
		failure.Message = "update outcome is unknown; retrieve the datasource and reconcile its current version before retrying"
	}
	if err == nil && r.Header.Get("ETag") != `"datasource:`+rawID+":"+mustDatasourceVersion(data)+`"` {
		return nil, &Failure{Code: "outcome_unknown", Message: "update may have completed but its resource version could not be confirmed; retrieve the datasource and reconcile its current version", Unknown: true}
	}
	return data, err
}

// validDatasource rejects incomplete or unsupported datasource responses before exposing them to CLI callers.
func validDatasource(data []byte) bool {
	var value api.Datasource
	var fields map[string]jsontext.Value
	if json.Unmarshal(data, &fields) != nil || json.Unmarshal(data, &value) != nil {
		return false
	}
	if reassignment, exists := fields["reassignment"]; exists {
		var nested map[string]jsontext.Value
		if json.Unmarshal(reassignment, &nested) != nil || !exactFields(nested, "source_agent_id", "target_agent_id", "requested_at", "authority_expires_at", "state") || value.Reassignment == nil || !uuidPattern.MatchString(uuidText(value.Reassignment.SourceAgentId)) || !uuidPattern.MatchString(uuidText(value.Reassignment.TargetAgentId)) || (value.Reassignment.SourceAgentId != value.AgentId && value.Reassignment.TargetAgentId != value.AgentId) || value.Reassignment.TargetAgentId == value.Reassignment.SourceAgentId || value.Reassignment.RequestedAt.IsZero() || value.Reassignment.AuthorityExpiresAt.IsZero() || !value.Reassignment.State.Valid() || ((value.Reassignment.State == api.WaitingForConfiguration || value.Reassignment.State == api.WaitingForCollection) && value.AgentId != value.Reassignment.TargetAgentId) {
			return false
		}
		delete(fields, "reassignment")
	}
	if raw, exists := fields["historical_retention_days"]; exists {
		var retention int
		if json.Unmarshal(raw, &retention) != nil || retention < 1 || retention > 36500 {
			return false
		}
		delete(fields, "historical_retention_days")
	}
	if !exactFields(fields, "id", "name", "display_name", "version", "provider", "configuration_format", "endpoint", "tls", "authentication", "polling_interval_seconds", "settling_delay_seconds", "agent_id", "created_at", "updated_at") {
		return false
	}
	var tlsFields, authFields map[string]jsontext.Value
	if json.Unmarshal(fields["tls"], &tlsFields) != nil || !exactFields(tlsFields, "insecure_skip_verify", "ca_pem") || json.Unmarshal(fields["authentication"], &authFields) != nil || !exactFields(authFields, "mode", "username", "password_configured", "token_configured") {
		return false
	}
	if !uuidPattern.MatchString(uuidText(value.Id)) || !uuidPattern.MatchString(uuidText(value.AgentId)) || !positiveDecimal(value.Version) || value.Name == "" || value.DisplayName == "" || value.PollingIntervalSeconds < 15 || value.SettlingDelaySeconds != 60 || !agentprotocol.ValidProvider(string(value.Provider), string(value.ConfigurationFormat)) || !value.Authentication.Mode.Valid() || value.CreatedAt.IsZero() || value.UpdatedAt.IsZero() || value.Tls.CaPem != nil && len(*value.Tls.CaPem) > 64<<10 {
		return false
	}
	if _, err := strconv.ParseInt(value.Version, 10, 64); err != nil {
		return false
	}
	endpoint, err := url.Parse(value.Endpoint)
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" || endpoint.User != nil || endpoint.Fragment != "" || strings.Contains(value.Endpoint, "#") {
		return false
	}
	return true
}

func validDatasourcePage(data []byte, page api.DatasourcePage) bool {
	var fields map[string]jsontext.Value
	if json.Unmarshal(data, &fields) != nil || !exactFields(fields, "items", "next_cursor") || len(page.Items) > 200 || len(page.NextCursor) > 512 {
		return false
	}
	var raw struct {
		Items []jsontext.Value `json:"items"`
	}
	if json.Unmarshal(data, &raw) != nil || len(raw.Items) != len(page.Items) {
		return false
	}
	for _, value := range raw.Items {
		if !validDatasource(value) {
			return false
		}
	}
	return true
}

func exactFields(value map[string]jsontext.Value, names ...string) bool {
	if len(value) != len(names) {
		return false
	}
	for _, name := range names {
		if _, ok := value[name]; !ok {
			return false
		}
	}
	return true
}

func fieldsWithOptional(value map[string]jsontext.Value, required []string, optional ...string) bool {
	if len(value) < len(required) {
		return false
	}
	for _, name := range required {
		if _, ok := value[name]; !ok {
			return false
		}
	}
	allowed := make(map[string]struct{}, len(required)+len(optional))
	for _, name := range required {
		allowed[name] = struct{}{}
	}
	for _, name := range optional {
		allowed[name] = struct{}{}
	}
	for name := range value {
		if _, ok := allowed[name]; !ok {
			return false
		}
	}
	return true
}

func parseID(raw string) (api.DatasourceId, error) {
	if !uuidPattern.MatchString(raw) {
		return api.DatasourceId{}, invalid()
	}
	var id api.DatasourceId
	if json.Unmarshal([]byte(strconv.Quote(raw)), &id) != nil {
		return api.DatasourceId{}, invalid()
	}
	return id, nil
}
func validKey(value string) bool {
	return value != "" && len(value) <= 128 && !strings.ContainsAny(value, "\r\n\t ")
}
func positiveDecimal(version string) bool {
	if version == "" || version[0] == '0' {
		return false
	}
	for _, char := range version {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}
func mustDatasourceID(data []byte) string {
	var value api.Datasource
	_ = json.Unmarshal(data, &value)
	return uuidText(value.Id)
}
func mustDatasourceVersion(data []byte) string {
	var value api.Datasource
	_ = json.Unmarshal(data, &value)
	return value.Version
}
func uuidText(value api.DatasourceId) string {
	data, _ := json.Marshal(value)
	var result string
	_ = json.Unmarshal(data, &result)
	return result
}
func etagVersion(etag, id string) string {
	version, ok := httpwire.Version(etag, "datasource", id)
	if !ok {
		return ""
	}
	return strconv.FormatInt(version, 10)
}
