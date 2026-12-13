// Package agentclient implements the bounded, authenticated agent-management API.
package agentclient

import (
	"context"
	json "encoding/json/v2"
	"strings"

	"github.com/almanac-slo/almanac/internal/api"
	"github.com/almanac-slo/almanac/internal/setupclient"
)

type Client struct {
	ops    setupclient.AgentOperations
	editor api.RequestEditorFn
}

func New(ctx context.Context, session *setupclient.SessionClient) (*Client, error) {
	ops, editor, err := session.AgentContext(ctx)
	if err != nil {
		return nil, err
	}
	return &Client{ops: ops, editor: editor}, nil
}

func (c *Client) List(ctx context.Context, limit int, cursor string) ([]byte, error) {
	if !validPageOptions(limit, cursor) {
		return nil, invalidRequest()
	}
	params := &api.GetAgentsParams{Limit: &limit}
	if cursor != "" {
		params.Cursor = &cursor
	}
	r, transportErr := c.ops.GetAgents(ctx, params, c.editor)
	b, err := readResponse(ctx, r, transportErr)
	if err != nil {
		return nil, err
	}
	var page api.AgentPage
	if json.Unmarshal(b, &page) != nil || !hasFields(b, "items", "next_cursor") || !strings.HasPrefix(strings.TrimSpace(string(rawField(b, "items"))), "[") || !rawString(rawField(b, "next_cursor")) || !validPage(page) || !validAgentItems(b) {
		return nil, protocol(false)
	}
	return json.Marshal(page)
}

func (c *Client) Get(ctx context.Context, id api.AgentId) ([]byte, string, error) {
	if !uuid.MatchString(uuidText(id)) {
		return nil, "", invalidRequest()
	}
	r, transportErr := c.ops.GetAgent(ctx, id, c.editor)
	b, err := readResponse(ctx, r, transportErr)
	if err != nil {
		return nil, "", err
	}
	var a api.Agent
	if json.Unmarshal(b, &a) != nil || !validAgentRaw(b, a) || uuidText(a.Id) != uuidText(id) {
		return nil, "", protocol(false)
	}
	etag := r.Header.Get("ETag")
	if etag != `"agent:`+uuidText(id)+":"+a.Version+`"` {
		return nil, "", protocol(false)
	}
	data, err := json.Marshal(a)
	return data, etag, err
}

func (c *Client) Credentials(ctx context.Context, id api.AgentId, limit int, cursor string) ([]byte, error) {
	if !uuid.MatchString(uuidText(id)) || !validPageOptions(limit, cursor) {
		return nil, invalidRequest()
	}
	p := &api.GetAgentCredentialsParams{Limit: &limit}
	if cursor != "" {
		p.Cursor = &cursor
	}
	r, transportErr := c.ops.GetAgentCredentials(ctx, id, p, c.editor)
	b, err := readResponse(ctx, r, transportErr)
	if err != nil {
		return nil, err
	}
	var page api.CredentialPage
	if json.Unmarshal(b, &page) != nil || !hasFields(b, "items", "next_cursor") || !strings.HasPrefix(strings.TrimSpace(string(rawField(b, "items"))), "[") || !rawString(rawField(b, "next_cursor")) || len(page.Items) > 200 || !validCursor(page.NextCursor) || !validCredentialItems(b) {
		return nil, protocol(false)
	}
	for _, v := range page.Items {
		if !validCredential(v) || uuidText(v.AgentId) != uuidText(id) {
			return nil, protocol(false)
		}
	}
	return json.Marshal(page)
}

func (c *Client) Dependencies(ctx context.Context, id api.AgentId, limit int, cursor string) ([]byte, error) {
	if !uuid.MatchString(uuidText(id)) || !validPageOptions(limit, cursor) {
		return nil, invalidRequest()
	}
	params := &api.GetAgentDatasourcesParams{Limit: &limit}
	if cursor != "" {
		params.Cursor = &cursor
	}
	r, transportErr := c.ops.GetAgentDatasources(ctx, id, params, c.editor)
	b, err := readResponse(ctx, r, transportErr)
	if err != nil {
		return nil, err
	}
	var page api.AgentDatasourcePage
	if json.Unmarshal(b, &page) != nil || !hasFields(b, "items", "next_cursor") || !strings.HasPrefix(strings.TrimSpace(string(rawField(b, "items"))), "[") || !rawString(rawField(b, "next_cursor")) || len(page.Items) > 200 || !validCursor(page.NextCursor) {
		return nil, protocol(false)
	}
	for _, item := range page.Items {
		if !uuid.MatchString(uuidText(item.Id)) || item.Name == "" || item.DisplayName == "" {
			return nil, protocol(false)
		}
	}
	return json.Marshal(page)
}
