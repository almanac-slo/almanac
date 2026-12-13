package agentclient

import (
	"context"
	"encoding/hex"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/almanac-slo/almanac/internal/api"
	"github.com/almanac-slo/almanac/internal/setupclient"
)

type Failure struct {
	Kind                     setupclient.Kind
	Code, Message, RequestID string
	RetryAfter               int
	Unknown                  bool
}

func (f *Failure) Error() string { return f.Message }

func problem(r *http.Response, b []byte) error {
	f, documented := decodeProblem(r, b)
	if !documented {
		return protocol(false)
	}
	return f
}

func mutationProblem(ctx context.Context, r *http.Response, b []byte) error {
	f, documented := decodeProblem(r, b)
	if documented && r.StatusCode != http.StatusRequestTimeout && r.StatusCode < http.StatusInternalServerError {
		return f
	}
	if ctx.Err() != nil {
		failure := network(ctx, true)
		if cancelled, ok := errors.AsType[*Failure](failure); ok {
			metadata := f
			if !documented || metadata == nil {
				if fallback := unknownProblem(r, b); fallback != nil {
					metadata = fallback
				}
			}
			if metadata != nil {
				cancelled.RequestID = metadata.RequestID
				cancelled.RetryAfter = metadata.RetryAfter
			}
		}
		return failure
	}
	if f == nil {
		f = unknownProblem(r, b)
	}
	if f == nil {
		return protocol(true)
	}
	f.Unknown = true
	if r.StatusCode == http.StatusRequestTimeout {
		f.Kind = setupclient.KindCancelled
		f.Code = "request_timeout"
		f.Message = "agent request timed out; the operation outcome is unknown"
	} else {
		f.Kind = setupclient.KindRemote
		f.Code = "outcome_unknown"
		f.Message = "agent operation outcome is unknown; inspect agent state before deciding what to do next"
	}
	return f
}

func ambiguousMutationResponse(ctx context.Context) error {
	if ctx.Err() != nil {
		return network(ctx, true)
	}
	return protocol(true)
}

func decodeProblem(r *http.Response, b []byte) (*Failure, bool) {
	var fields map[string]jsontext.Value
	if json.Unmarshal(b, &fields) != nil || !rawString(fields["code"]) || !rawString(fields["message"]) || !rawString(fields["request_id"]) || !requestID(stringValue(fields["request_id"])) || !fieldErrorsValid(fields["field_errors"]) {
		return nil, false
	}
	var p api.Problem
	if json.Unmarshal(b, &p) != nil {
		return nil, false
	}
	code := p.Code
	f := &Failure{Kind: setupclient.KindRemote, Message: "agent management request failed", RequestID: p.RequestId}
	switch r.StatusCode {
	case 400:
		if code != "invalid_request" {
			return f, false
		}
		f.Kind = setupclient.KindInvalid
		f.Code = code
		f.Message = "agent request parameters are invalid"
	case 401:
		if code != "unauthenticated" {
			return f, false
		}
		f.Kind = setupclient.KindAuthentication
		f.Code = code
		f.Message = "sign in before managing agents"
	case 403:
		if code != "forbidden" && code != "origin_rejected" && code != "secure_transport_required" && code != "csrf_invalid" {
			return f, false
		}
		f.Kind = setupclient.KindAuthentication
		f.Code = "forbidden"
		f.Message = "an unrestricted administrator session is required"
	case 404:
		if code != "not_found" {
			return f, false
		}
		f.Kind = setupclient.KindNotFound
		f.Code = code
		f.Message = "the requested agent was not found"
	case 408:
		if code != "request_timeout" {
			return f, false
		}
		f.Kind = setupclient.KindCancelled
		f.Code = code
		f.Message = "agent request timed out"
	case 409:
		if code != "conflict" && code != "agent_in_use" {
			return f, false
		}
		f.Kind = setupclient.KindConflict
		f.Code = code
		if code == "agent_in_use" {
			f.Message = "agent has assigned datasources; list dependencies and reassign them before deletion"
		} else {
			f.Message = "agent state changed; refresh it before trying again"
		}
	case 413:
		if code != "request_too_large" {
			return f, false
		}
		f.Kind = setupclient.KindInvalid
		f.Code = code
		f.Message = "agent request is too large"
	case 415:
		if code != "unsupported_media_type" {
			return f, false
		}
		f.Kind = setupclient.KindInvalid
		f.Code = code
		f.Message = "agent request format is unsupported"
	case 422:
		if code != "invalid_agent_input" {
			return f, false
		}
		f.Kind = setupclient.KindInvalid
		f.Code = code
		f.Message = "agent details were rejected"
	case 429:
		if code != "rate_limited" {
			return f, false
		}
		f.Code = code
		f.Message = "too many agent requests; wait before retrying"
	case 503:
		if code != "management_unavailable" {
			return f, false
		}
		f.Code = code
		f.Message = "agent management is temporarily unavailable"
	default:
		return f, false
	}
	if r.StatusCode == 429 || r.StatusCode == 503 || r.StatusCode == 408 {
		if n, e := strconv.Atoi(r.Header.Get("Retry-After")); e == nil && n > 0 && n <= 86400 {
			f.RetryAfter = n
		}
	}
	return f, true
}

func unknownProblem(r *http.Response, b []byte) *Failure {
	var fields map[string]jsontext.Value
	if json.Unmarshal(b, &fields) != nil || !rawString(fields["code"]) || !rawString(fields["message"]) || !rawString(fields["request_id"]) || !requestID(stringValue(fields["request_id"])) || !fieldErrorsValid(fields["field_errors"]) {
		return nil
	}
	f := &Failure{Kind: setupclient.KindRemote, Code: "outcome_unknown", Message: "agent operation outcome is unknown; inspect agent state before deciding what to do next", RequestID: stringValue(fields["request_id"]), Unknown: true}
	if n, e := strconv.Atoi(r.Header.Get("Retry-After")); e == nil && n > 0 && n <= 86400 {
		f.RetryAfter = n
	}
	return f
}

func stringValue(v jsontext.Value) string { var s string; _ = json.Unmarshal(v, &s); return s }

func fieldErrorsValid(v jsontext.Value) bool {
	if !strings.HasPrefix(strings.TrimSpace(string(v)), "[") {
		return false
	}
	var items []map[string]jsontext.Value
	if json.Unmarshal(v, &items) != nil {
		return false
	}
	for _, item := range items {
		if !rawString(item["field"]) || !rawString(item["code"]) || !rawString(item["message"]) {
			return false
		}
	}
	return true
}

func network(ctx context.Context, unknown bool) error {
	if ctx.Err() != nil {
		message := "agent operation was cancelled or timed out"
		if unknown {
			message = "agent operation was cancelled or timed out; the mutation may have completed; inspect agent state before deciding what to do next"
		}
		return &Failure{Kind: setupclient.KindCancelled, Code: "cancelled", Message: message, Unknown: unknown}
	}
	if unknown {
		return &Failure{Kind: setupclient.KindRemote, Code: "outcome_unknown", Message: "agent operation outcome is unknown; inspect agent state before deciding what to do next", Unknown: true}
	}
	return &Failure{Kind: setupclient.KindRemote, Code: "connection_failed", Message: "agent management could not be reached"}
}

func protocol(unknown bool) error {
	if unknown {
		return &Failure{Kind: setupclient.KindRemote, Code: "outcome_unknown", Message: "agent operation outcome is unknown; inspect agent state before deciding what to do next", Unknown: true}
	}
	return &Failure{Kind: setupclient.KindRemote, Code: "invalid_response", Message: "agent service returned an invalid response"}
}

func requestID(s string) bool {
	if len(s) != 32 {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
