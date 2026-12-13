package agentclient

import (
	"context"
	json "encoding/json/v2"
	"net/http"

	"github.com/almanac-slo/almanac/internal/api"
)

func (c *Client) Delete(ctx context.Context, id api.AgentId, etag, key string) ([]byte, error) {
	if !uuid.MatchString(uuidText(id)) || !validKey(key) || !validETag(etag, uuidText(id)) {
		return nil, invalidRequest()
	}
	if ctx.Err() != nil {
		return nil, network(ctx, false)
	}
	r, transportErr := c.ops.DeleteAgent(ctx, id, &api.DeleteAgentParams{IfMatch: etag, IdempotencyKey: key}, api.AgentLifecycleRequest{}, c.editorWith(key, etag))
	v, err := readLifecycle(ctx, id, r, transportErr)
	if err != nil {
		return nil, err
	}
	if v.Credential != nil || v.Agent.Enabled || !v.Changed {
		return nil, ambiguousMutationResponse(ctx)
	}
	return json.Marshal(v)
}

func (c *Client) Revoke(ctx context.Context, id, credential api.AgentId, body api.AgentLifecycleRequest, etag, key string) ([]byte, error) {
	if !uuid.MatchString(uuidText(id)) || !uuid.MatchString(uuidText(credential)) || !validKey(key) || !validETag(etag, uuidText(id)) {
		return nil, invalidRequest()
	}
	if ctx.Err() != nil {
		return nil, network(ctx, false)
	}
	r, transportErr := c.ops.PostAgentCredentialRevoke(ctx, id, credential, &api.PostAgentCredentialRevokeParams{IfMatch: etag, IdempotencyKey: key}, body, c.editorWith(key, etag))
	v, err := readLifecycle(ctx, id, r, transportErr)
	if err != nil {
		return nil, err
	}
	if v.Credential == nil || uuidText(v.Credential.AgentId) != uuidText(id) || uuidText(v.Credential.Id) != uuidText(credential) || v.Credential.RevokedAt == nil || v.Changed && v.RevokedCredentialCount != "1" || !v.Changed && v.RevokedCredentialCount != "0" {
		return nil, ambiguousMutationResponse(ctx)
	}
	return json.Marshal(v)
}

func (c *Client) Disable(ctx context.Context, id api.AgentId, body api.AgentLifecycleRequest, etag, key string) ([]byte, error) {
	if !uuid.MatchString(uuidText(id)) || !validKey(key) || !validETag(etag, uuidText(id)) {
		return nil, invalidRequest()
	}
	if ctx.Err() != nil {
		return nil, network(ctx, false)
	}
	r, transportErr := c.ops.PostAgentDisable(ctx, id, &api.PostAgentDisableParams{IfMatch: etag, IdempotencyKey: key}, body, c.editorWith(key, etag))
	v, err := readLifecycle(ctx, id, r, transportErr)
	if err != nil {
		return nil, err
	}
	if v.Credential != nil || v.Agent.Enabled || !v.Changed && v.RevokedCredentialCount != "0" {
		return nil, ambiguousMutationResponse(ctx)
	}
	return json.Marshal(v)
}

func readLifecycle(ctx context.Context, id api.AgentId, r *http.Response, transportErr error) (api.LifecycleResult, error) {
	var v api.LifecycleResult
	b, err := readMutation(ctx, r, transportErr)
	if err != nil {
		return v, err
	}
	if r.StatusCode != http.StatusOK {
		return v, mutationProblem(ctx, r, b)
	}
	if json.Unmarshal(b, &v) != nil || !validLifecycleRaw(b, v) || uuidText(v.Agent.Id) != uuidText(id) || !decimal(v.RevokedCredentialCount, false) {
		return api.LifecycleResult{}, ambiguousMutationResponse(ctx)
	}
	return v, nil
}
