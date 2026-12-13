package agentclient

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"regexp"
	"strings"
	"time"

	"github.com/almanac-slo/almanac/internal/api"
	"github.com/almanac-slo/almanac/internal/setupclient"
)

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var dec = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

const maxInt64 = "9223372036854775807"

func decimal(s string, positive bool) bool {
	if !dec.MatchString(s) || positive && s == "0" {
		return false
	}
	return len(s) < len(maxInt64) || len(s) == len(maxInt64) && strings.Compare(s, maxInt64) <= 0
}

func validPageOptions(limit int, cursor string) bool {
	return limit >= 1 && limit <= 200 && validCursor(cursor)
}

func validKey(key string) bool {
	if len(key) < 1 || len(key) > 128 {
		return false
	}
	for _, c := range []byte(key) {
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}

func validETag(tag, id string) bool {
	prefix := "\"agent:" + id + ":"
	if !strings.HasPrefix(tag, prefix) || !strings.HasSuffix(tag, "\"") {
		return false
	}
	version := strings.TrimSuffix(strings.TrimPrefix(tag, prefix), "\"")
	return decimal(version, true)
}

func invalidRequest() error {
	return &Failure{Kind: setupclient.KindInvalid, Code: "invalid_request", Message: "agent command parameters are invalid"}
}

func validAgent(a api.Agent) bool {
	return uuid.MatchString(uuidText(a.Id)) && len(a.Name) > 0 && len(a.DisplayName) > 0 && decimal(a.Version, true) && !a.CreatedAt.IsZero() && !a.UpdatedAt.IsZero() && (a.Runtime == nil || validAgentRuntime(*a.Runtime))
}

func validAgentRuntime(runtime api.AgentRuntimeStatus) bool {
	if !runtime.Reachability.Valid() || !runtime.SchedulerHealth.Valid() || !runtime.CollectionProgress.Valid() || !runtime.CollectionExplanation.Valid() ||
		!validRuntimeText(runtime.Protocol) || !validRuntimeText(runtime.SoftwareVersion) || !decimal(runtime.DesiredConfigurationRevision, true) || !decimal(runtime.AppliedConfigurationRevision, false) ||
		!validOptionalRuntimeTime(runtime.LastHeartbeatAt) || !validOptionalRuntimeTime(runtime.LastAttemptAt) || !validOptionalRuntimeTime(runtime.LastSuccessfulQueryAt) || !validOptionalRuntimeTime(runtime.NextExpectedExecutionAt) ||
		len(runtime.Capabilities) > 256 {
		return false
	}
	if runtime.ConfigurationFailureCode == nil {
		if runtime.ConfigurationFailureRevision != nil {
			return false
		}
	} else if !runtime.ConfigurationFailureCode.Valid() || runtime.ConfigurationFailureRevision == nil || !decimal(*runtime.ConfigurationFailureRevision, true) {
		return false
	}
	for _, capability := range runtime.Capabilities {
		if !validRuntimeText(capability.Provider) || !validRuntimeStringList(capability.ConfigurationFormats, 64) || !validRuntimeStringList(capability.Operations, 16) {
			return false
		}
	}
	return true
}

func validRuntimeText(value string) bool { return value != "" && len(value) <= 128 }

func validRuntimeStringList(values []string, limit int) bool {
	if values == nil || len(values) > limit {
		return false
	}
	for _, value := range values {
		if !validRuntimeText(value) {
			return false
		}
	}
	return true
}

func validOptionalRuntimeTime(value *time.Time) bool { return value == nil || !value.IsZero() }

func validCredential(c api.AgentCredential) bool {
	return uuid.MatchString(uuidText(c.Id)) && uuid.MatchString(uuidText(c.AgentId)) && !c.IssuedAt.IsZero() && !c.ExpiresAt.IsZero() && (c.RevokedAt == nil || !c.RevokedAt.IsZero()) && (c.RetireAt == nil || !c.RetireAt.IsZero())
}

func uuidText(id api.AgentId) string {
	b, _ := json.Marshal(id)
	return strings.Trim(string(b), `"`)
}

func validPage(p api.AgentPage) bool {
	if len(p.Items) > 200 || !validCursor(p.NextCursor) {
		return false
	}
	for _, a := range p.Items {
		if !validAgent(a) {
			return false
		}
	}
	return true
}

func hasFields(raw []byte, names ...string) bool {
	var fields map[string]jsontext.Value
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	for _, name := range names {
		if _, ok := fields[name]; !ok {
			return false
		}
	}
	return true
}

func rawField(raw []byte, name string) jsontext.Value {
	var fields map[string]jsontext.Value
	_ = json.Unmarshal(raw, &fields)
	return fields[name]
}

func jsonNullField(raw []byte, name string) bool { return string(rawField(raw, name)) == "null" }

func rawString(value jsontext.Value) bool {
	var s string
	return len(value) >= 2 && value[0] == '"' && json.Unmarshal(value, &s) == nil
}

func rawBool(value jsontext.Value) bool { return string(value) == "true" || string(value) == "false" }

func validAgentRaw(raw []byte, a api.Agent) bool {
	if !hasFields(raw, "id", "name", "display_name", "enabled", "version", "created_at", "updated_at") || !rawString(rawField(raw, "id")) || !rawString(rawField(raw, "name")) || !rawString(rawField(raw, "display_name")) || !rawBool(rawField(raw, "enabled")) || !rawString(rawField(raw, "version")) || !rawString(rawField(raw, "created_at")) || !rawString(rawField(raw, "updated_at")) || !validAgent(a) {
		return false
	}
	if !hasField(raw, "runtime") {
		return a.Runtime == nil
	}
	if jsonNullField(raw, "runtime") {
		return a.Runtime == nil
	}
	return a.Runtime != nil && validAgentRuntimeRaw(rawField(raw, "runtime"), *a.Runtime)
}

func validAgentRuntimeRaw(raw jsontext.Value, runtime api.AgentRuntimeStatus) bool {
	if !hasFields(raw, "reachability", "protocol", "software_version", "capabilities", "last_heartbeat_at", "desired_configuration_revision", "applied_configuration_revision", "scheduler_health", "collection_progress", "configuration_failure_code", "configuration_failure_revision", "last_attempt_at", "last_successful_query_at", "next_expected_execution_at", "collection_explanation") ||
		!rawString(rawField(raw, "reachability")) || !rawString(rawField(raw, "protocol")) || !rawString(rawField(raw, "software_version")) ||
		!rawString(rawField(raw, "desired_configuration_revision")) || !rawString(rawField(raw, "applied_configuration_revision")) || !rawString(rawField(raw, "scheduler_health")) ||
		!rawString(rawField(raw, "collection_progress")) || !rawString(rawField(raw, "collection_explanation")) || !rawNullableRuntimeString(rawField(raw, "configuration_failure_code")) ||
		!rawNullableRuntimeString(rawField(raw, "configuration_failure_revision")) || !rawNullableRuntimeTime(rawField(raw, "last_heartbeat_at")) ||
		!rawNullableRuntimeTime(rawField(raw, "last_attempt_at")) || !rawNullableRuntimeTime(rawField(raw, "last_successful_query_at")) || !rawNullableRuntimeTime(rawField(raw, "next_expected_execution_at")) {
		return false
	}
	capabilities, ok := rawArray(rawField(raw, "capabilities"))
	if !ok || len(capabilities) != len(runtime.Capabilities) || len(capabilities) > 256 {
		return false
	}
	for i, rawCapability := range capabilities {
		if !validAgentCapabilityRaw(rawCapability, runtime.Capabilities[i]) {
			return false
		}
	}
	return validAgentRuntime(runtime)
}

func rawNullableRuntimeString(raw jsontext.Value) bool {
	return string(raw) == "null" || rawString(raw)
}

func validAgentCapabilityRaw(raw jsontext.Value, capability api.AgentCapability) bool {
	if !hasFields(raw, "provider", "configuration_formats", "operations") || !rawString(rawField(raw, "provider")) {
		return false
	}
	var formats, operations []string
	if !rawStringArray(rawField(raw, "configuration_formats"), &formats, 64) || !rawStringArray(rawField(raw, "operations"), &operations, 16) {
		return false
	}
	return len(formats) == len(capability.ConfigurationFormats) && len(operations) == len(capability.Operations)
}

func rawArray(raw jsontext.Value) ([]jsontext.Value, bool) {
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "[") {
		return nil, false
	}
	var values []jsontext.Value
	if json.Unmarshal(raw, &values) != nil || values == nil {
		return nil, false
	}
	return values, true
}

func rawStringArray(raw jsontext.Value, destination *[]string, limit int) bool {
	values, ok := rawArray(raw)
	if !ok || len(values) > limit {
		return false
	}
	result := make([]string, len(values))
	for i, value := range values {
		if !rawString(value) || json.Unmarshal(value, &result[i]) != nil {
			return false
		}
	}
	*destination = result
	return true
}

func rawNullableRuntimeTime(raw jsontext.Value) bool {
	if string(raw) == "null" {
		return true
	}
	if !rawString(raw) {
		return false
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return false
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	return err == nil && !parsed.IsZero()
}

func hasField(raw []byte, name string) bool {
	var fields map[string]jsontext.Value
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	_, ok := fields[name]
	return ok
}

func validAgentRawField(raw []byte, name string, a api.Agent) bool {
	return validAgentRaw(rawField(raw, name), a)
}

func validCredentialRaw(raw []byte, c api.AgentCredential) bool {
	return hasFields(raw, "id", "agent_id", "issued_at", "expires_at", "revoked_at", "retire_at") && rawString(rawField(raw, "id")) && rawString(rawField(raw, "agent_id")) && rawString(rawField(raw, "issued_at")) && rawString(rawField(raw, "expires_at")) && nullableString(rawField(raw, "revoked_at")) && nullableString(rawField(raw, "retire_at")) && validCredential(c)
}

func nullableString(v jsontext.Value) bool { return string(v) == "null" || rawString(v) }

func validCredentialRawField(raw []byte, name string, c api.AgentCredential) bool {
	return validCredentialRaw(rawField(raw, name), c)
}

func validLifecycleRaw(raw []byte, v api.LifecycleResult) bool {
	return hasFields(raw, "agent", "changed", "credential", "replayed", "revoked_credential_count") && rawBool(rawField(raw, "changed")) && rawBool(rawField(raw, "replayed")) && rawString(rawField(raw, "revoked_credential_count")) && validAgentRawField(raw, "agent", v.Agent) && (v.Credential == nil && jsonNullField(raw, "credential") || v.Credential != nil && validCredentialRawField(raw, "credential", *v.Credential))
}

func validAgentItems(raw []byte) bool {
	var page struct {
		Items []jsontext.Value `json:"items"`
	}
	if json.Unmarshal(raw, &page) != nil || string(rawField(raw, "items")) == "null" || !strings.HasPrefix(strings.TrimSpace(string(rawField(raw, "items"))), "[") {
		return false
	}
	for _, item := range page.Items {
		var a api.Agent
		if json.Unmarshal(item, &a) != nil || !validAgentRaw(item, a) {
			return false
		}
	}
	return true
}

func validCredentialItems(raw []byte) bool {
	var page struct {
		Items []jsontext.Value `json:"items"`
	}
	if json.Unmarshal(raw, &page) != nil || string(rawField(raw, "items")) == "null" || !strings.HasPrefix(strings.TrimSpace(string(rawField(raw, "items"))), "[") {
		return false
	}
	for _, item := range page.Items {
		var c api.AgentCredential
		if json.Unmarshal(item, &c) != nil || !validCredentialRaw(item, c) {
			return false
		}
	}
	return true
}

func validCursor(s string) bool {
	if len(s) > 512 {
		return false
	}
	for _, b := range []byte(s) {
		if b < 0x21 || b > 0x7e {
			return false
		}
	}
	return true
}
