package datasourceclient

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"

	"github.com/almanac-slo/almanac/internal/api"
)

type Failure struct {
	Code        string
	BackendCode string
	Message     string
	Status      int
	RequestID   string
	Unknown     bool
}

func (f *Failure) Error() string { return f.Message }

type transport struct{ editor api.RequestEditorFn }

func (c *transport) mutationEditor(key, etag string) api.RequestEditorFn {
	return func(ctx context.Context, request *http.Request) error {
		if err := c.editor(ctx, request); err != nil {
			return err
		}
		request.GetBody = nil
		if key != "" {
			request.Header.Set("Idempotency-Key", key)
		}
		if etag != "" {
			request.Header.Set("If-Match", etag)
		}
		return nil
	}
}

func (c *transport) read(response *http.Response, err error, expected int, validate func([]byte) bool) ([]byte, error) {
	return c.readLimit(response, err, expected, validate, maxBody)
}

func (c *transport) readLimit(response *http.Response, err error, expected int, validate func([]byte) bool, limit int64) ([]byte, error) {
	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		return nil, network(ctxCanceled(err))
	}
	if response == nil {
		return nil, protocol()
	}
	defer response.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if readErr != nil || int64(len(data)) > limit {
		return nil, protocol()
	}
	if response.StatusCode != expected {
		var problem struct {
			Code      string `json:"code"`
			RequestID string `json:"request_id"`
		}
		if json.Unmarshal(data, &problem) != nil || problem.Code == "" {
			return nil, remote()
		}
		return nil, problemFailure(response.StatusCode, problem.Code, problem.RequestID)
	}
	if !validate(data) {
		return nil, protocol()
	}
	return data, nil
}

func ctxCanceled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
func invalid() *Failure {
	return &Failure{Code: "invalid_request", Message: "datasource command input is invalid"}
}
func protocol() *Failure {
	return &Failure{Code: "invalid_response", Message: "the backend returned an invalid or unsafe datasource response"}
}
func remote() *Failure {
	return &Failure{Code: "management_unavailable", Message: "datasource management is temporarily unavailable"}
}
func network(canceled bool) *Failure {
	if canceled {
		return &Failure{Code: "request_canceled", Message: "the datasource request was canceled"}
	}
	return remote()
}
func problemFailure(status int, code, requestID string) *Failure {
	messages := map[string]string{"reassignment_pending": "This agent is completing a datasource move. Wait for it to finish or cancel the move before changing collection settings.", "reassignment_settings_conflict": "Save connection changes before changing the assigned agent.", "unauthorized": "sign in before managing datasources", "unauthenticated": "sign in before managing datasources", "forbidden": "the current role is not allowed to perform this operation", "not_found": "the requested datasource, SLI or diagnostic was not found", "conflict": "the resource changed; retrieve it and review the current settings", "measurement_conflict": "the datasource cadence cannot change while an SLI uses it", "invalid_request": "request input is invalid", "invalid_datasource_input": "datasource settings were rejected", "configuration_pending": "the agent is applying configuration; wait until it is ready and try again", "configuration_failed": "the assigned agent could not apply its datasource configuration", "source_secret_unavailable": "the stored datasource credential is unavailable; update credentials before retrying", "invalid_agent": "the assigned agent is invalid or unavailable", "datasource_unavailable": "the datasource is unavailable for this operation", "unsupported": "the assigned agent does not support this diagnostic", "unsupported_measurement": "this measurement kind or component mode is not supported by the current SLI collector", "diagnostic_unavailable": "the assigned agent cannot run this diagnostic", "agent_unavailable": "the assigned agent is unavailable for this operation", "request_timeout": "the datasource request timed out", "configuration_too_large": "the datasource configuration exceeds the agent assignment limits", "sli_unavailable": "SLI management is temporarily unavailable", "observation_unavailable": "observation ingestion is temporarily unavailable", "management_unavailable": "management is temporarily unavailable"}
	message, known := messages[code]
	backendCode := ""
	if !known || !diagnosticCodePattern.MatchString(code) {
		code = "management_unavailable"
		message = messages[code]
	} else {
		backendCode = code
	}
	if !validRequestID(requestID) {
		requestID = ""
	}
	return &Failure{Code: code, BackendCode: backendCode, Message: message, Status: status, RequestID: requestID}
}

func validRequestID(value string) bool {
	if len(value) == 36 {
		for i, r := range value {
			if i == 8 || i == 13 || i == 18 || i == 23 {
				if r != '-' {
					return false
				}
				continue
			}
			if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
				return false
			}
		}
		return true
	}
	if len(value) != 32 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
