package agentclient

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"net/http"

	"github.com/almanac-slo/almanac/internal/api"
)

func (c *Client) Create(ctx context.Context, body api.CreateAgentRequest, key string) ([]byte, string, bool, error) {
	if !validKey(key) {
		return nil, "", false, invalidRequest()
	}
	if ctx.Err() != nil {
		return nil, "", false, network(ctx, false)
	}
	r, transportErr := c.ops.PostAgents(ctx, &api.PostAgentsParams{IdempotencyKey: key}, body, c.editorWith(key, ""))
	b, err := readMutation(ctx, r, transportErr)
	if err != nil {
		return nil, "", true, err
	}
	return validateIssuance(ctx, r, b, "", false)
}

func (c *Client) Rotate(ctx context.Context, id api.AgentId, body api.RotateAgentRequest, etag, key string) ([]byte, string, bool, error) {
	if !uuid.MatchString(uuidText(id)) || !validKey(key) || !validETag(etag, uuidText(id)) {
		return nil, "", false, invalidRequest()
	}
	if ctx.Err() != nil {
		return nil, "", false, network(ctx, false)
	}
	r, transportErr := c.ops.PostAgentCredentialRotate(ctx, id, &api.PostAgentCredentialRotateParams{IfMatch: etag, IdempotencyKey: key}, body, c.editorWith(key, etag))
	b, err := readMutation(ctx, r, transportErr)
	if err != nil {
		return nil, "", true, err
	}
	return validateIssuance(ctx, r, b, uuidText(id), true)
}

func validateIssuance(ctx context.Context, r *http.Response, b []byte, id string, rotation bool) ([]byte, string, bool, error) {
	if r.StatusCode != 200 && r.StatusCode != 201 {
		return nil, "", false, mutationProblem(ctx, r, b)
	}
	var fields map[string]jsontext.Value
	if json.Unmarshal(b, &fields) != nil {
		return nil, "", false, ambiguousMutationResponse(ctx)
	}
	var common struct {
		Agent       api.Agent            `json:"agent"`
		Credential  api.AgentCredential  `json:"credential"`
		Replayed    bool                 `json:"replayed"`
		SecretState string               `json:"secret_state"`
		Token       *string              `json:"token"`
		Previous    *api.AgentCredential `json:"previous_credential"`
	}
	if json.Unmarshal(b, &common) != nil || !hasFields(b, "agent", "credential", "replayed", "secret_state") || !rawBool(rawField(b, "replayed")) || !rawString(rawField(b, "secret_state")) || !validAgentRawField(b, "agent", common.Agent) || !validCredentialRawField(b, "credential", common.Credential) || uuidText(common.Credential.AgentId) != uuidText(common.Agent.Id) || id != "" && uuidText(common.Agent.Id) != id {
		return nil, "", false, ambiguousMutationResponse(ctx)
	}
	if rotation {
		if _, ok := fields["previous_credential"]; !ok {
			return nil, "", false, ambiguousMutationResponse(ctx)
		}
		if common.Previous == nil && !jsonNullField(b, "previous_credential") {
			return nil, "", false, ambiguousMutationResponse(ctx)
		}
		if common.Previous != nil && (!validCredentialRawField(b, "previous_credential", *common.Previous) || uuidText(common.Previous.AgentId) != uuidText(common.Agent.Id) || uuidText(common.Previous.Id) == uuidText(common.Credential.Id)) {
			return nil, "", false, ambiguousMutationResponse(ctx)
		}
	}
	if common.Replayed {
		_, hasToken := fields["token"]
		if r.StatusCode != 200 || common.SecretState != "secret_unavailable" || common.Token != nil || hasToken {
			return nil, "", true, ambiguousMutationResponse(ctx)
		}
	} else {
		expectedStatus := http.StatusCreated
		if rotation {
			expectedStatus = http.StatusOK
		}
		if !rawString(fields["token"]) || r.StatusCode != expectedStatus || common.SecretState != "issued" || common.Token == nil || *common.Token == "" {
			return nil, "", false, ambiguousMutationResponse(ctx)
		}
	}
	var safe []byte
	var e error
	if rotation {
		safe, e = json.Marshal(struct {
			Agent       api.Agent            `json:"agent"`
			Credential  api.AgentCredential  `json:"credential"`
			Previous    *api.AgentCredential `json:"previous_credential"`
			Replayed    bool                 `json:"replayed"`
			SecretState string               `json:"secret_state"`
		}{common.Agent, common.Credential, common.Previous, common.Replayed, common.SecretState})
	} else {
		safe, e = json.Marshal(struct {
			Agent       api.Agent           `json:"agent"`
			Credential  api.AgentCredential `json:"credential"`
			Replayed    bool                `json:"replayed"`
			SecretState string              `json:"secret_state"`
		}{common.Agent, common.Credential, common.Replayed, common.SecretState})
	}
	if e != nil {
		return nil, "", false, ambiguousMutationResponse(ctx)
	}
	token := ""
	if common.Token != nil {
		token = *common.Token
	}
	return safe, token, common.Replayed, nil
}
