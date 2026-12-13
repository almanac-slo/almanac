package datasourceclient

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"regexp"

	"github.com/almanac-slo/almanac/internal/agentprotocol"
	"github.com/almanac-slo/almanac/internal/api"
)

var diagnosticCodePattern = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

func (c *Client) Test(ctx context.Context, value api.ConnectionTestRequest) ([]byte, error) {
	r, err := c.ops.PostDatasourceConnectionTest(ctx, value, c.mutationEditor("", ""))
	data, err := c.read(r, err, http.StatusAccepted, validDiagnostic)
	if failure, ok := errors.AsType[*Failure](err); ok && (failure.Status == 0 || failure.Status >= 500) && !definiteNoDiagnostic(failure.Code) {
		failure.Unknown = true
		failure.Code = "outcome_unknown"
		failure.Message = "diagnostic outcome is unknown; it may still be running, so check agent and diagnostic status before starting another test"
	}
	if err != nil {
		return nil, err
	}
	return safeDiagnostic(data)
}

func (c *Client) TestSaved(ctx context.Context, rawID, etag, key string) ([]byte, error) {
	id, err := parseID(rawID)
	if err != nil {
		return nil, err
	}
	if etagVersion(etag, rawID) == "" || !validKey(key) {
		return nil, invalid()
	}
	params := &api.PostSavedDatasourceConnectionTestParams{IfMatch: api.DatasourceIfMatch(etag), IdempotencyKey: api.IdempotencyKey(key)}
	r, err := c.ops.PostSavedDatasourceConnectionTest(ctx, id, params, api.EmptyAuthRequest{}, c.mutationEditor(key, etag))
	data, err := c.read(r, err, http.StatusAccepted, validDiagnostic)
	if failure, ok := errors.AsType[*Failure](err); ok && (failure.Status == 0 || failure.Status >= 500) && !definiteNoDiagnostic(failure.Code) {
		failure.Unknown = true
		failure.Code = "outcome_unknown"
		failure.Message = "diagnostic outcome is unknown; it may still be running, so check agent and diagnostic status before starting another test"
	}
	if err != nil {
		return nil, err
	}
	return safeDiagnostic(data)
}

func (c *Client) Preview(ctx context.Context, rawID, query string) ([]byte, error) {
	id, err := parseID(rawID)
	if err != nil {
		return nil, err
	}
	if query == "" || len(query) > 4096 {
		return nil, invalid()
	}
	r, err := c.ops.PostDatasourceQueryPreview(ctx, id, api.QueryPreviewRequest{Query: query}, c.mutationEditor("", ""))
	data, err := c.read(r, err, http.StatusAccepted, validDiagnostic)
	if failure, ok := errors.AsType[*Failure](err); ok && (failure.Status == 0 || failure.Status >= 500) && !definiteNoDiagnostic(failure.Code) {
		failure.Unknown = true
		failure.Code = "outcome_unknown"
		failure.Message = "preview outcome is unknown; it may still be running, so check agent and diagnostic status before starting another preview"
	}
	if err != nil {
		return nil, err
	}
	return safeDiagnostic(data)
}

func definiteNoDiagnostic(code string) bool {
	switch code {
	case "configuration_pending", "configuration_failed", "source_secret_unavailable", "invalid_agent", "datasource_unavailable", "agent_unavailable", "diagnostic_unavailable", "unsupported", "configuration_too_large":
		return true
	default:
		return false
	}
}

func (c *Client) Diagnostic(ctx context.Context, rawID string) ([]byte, error) {
	id, err := parseID(rawID)
	if err != nil {
		return nil, err
	}
	r, err := c.ops.GetDiagnostic(ctx, id, c.editor)
	data, err := c.readLimit(r, err, http.StatusOK, validDiagnostic, maxDiagnosticResponseBody)
	if err != nil {
		return nil, err
	}
	return safeDiagnostic(data)
}

func (c *Client) Cancel(ctx context.Context, rawID string) ([]byte, error) {
	id, err := parseID(rawID)
	if err != nil {
		return nil, err
	}
	r, err := c.ops.PostDiagnosticCancel(ctx, id, api.EmptyAuthRequest{}, c.mutationEditor("", ""))
	data, err := c.readLimit(r, err, http.StatusOK, validDiagnostic, maxDiagnosticResponseBody)
	if err != nil {
		return nil, err
	}
	return safeDiagnostic(data)
}

func validDiagnostic(data []byte) bool {
	var value api.Diagnostic
	var fields map[string]jsontext.Value
	if json.Unmarshal(data, &fields) != nil || !exactFields(fields, "id", "state", "operation", "created_at", "deadline_at", "result_class", "result", "error_code", "message") || json.Unmarshal(data, &value) != nil || !uuidPattern.MatchString(uuidText(value.Id)) || !value.State.Valid() {
		return false
	}
	if value.Operation != api.ConnectionTest && value.Operation != api.QueryPreview || value.CreatedAt.IsZero() || value.DeadlineAt.IsZero() {
		return false
	}
	if value.ResultClass != nil && !value.ResultClass.Valid() {
		return false
	}
	if fields["result"].Kind() != jsontext.KindNull && !validDiagnosticResult(fields["result"], uuidText(value.Id)) {
		return false
	}
	return true
}

func validDiagnosticResult(data jsontext.Value, diagnosticID string) bool {
	var result agentprotocol.DiagnosticResult
	if json.Unmarshal(data, &result, json.RejectUnknownMembers(true)) != nil || result.DiagnosticID != diagnosticID || result.State != "succeeded" || result.ValidateHTTPS() != nil {
		return false
	}
	return true
}

func safeDiagnostic(data []byte) ([]byte, error) {
	var value api.Diagnostic
	if json.Unmarshal(data, &value) != nil {
		return nil, protocol()
	}
	knownCodes := map[string]bool{"authentication_failed": true, "network_failed": true, "tls_failed": true, "query_failed": true, "request_timeout": true, "assignment_revoked": true, "rate_limited": true, "unsupported": true, "diagnostic_failed": true}
	if value.ErrorCode != nil && (!diagnosticCodePattern.MatchString(string(*value.ErrorCode)) || !knownCodes[string(*value.ErrorCode)]) {
		value.ErrorCode = new(api.DiagnosticErrorCode("diagnostic_failed"))
	}
	if value.ErrorCode != nil {
		safeMessage := "The diagnostic failed. Check agent connectivity and datasource settings."
		value.Message = &safeMessage
	} else if value.State == api.DiagnosticStateSucceeded {
		safeMessage := "The diagnostic completed."
		value.Message = &safeMessage
	} else {
		value.Message = nil
	}
	return json.Marshal(value)
}
