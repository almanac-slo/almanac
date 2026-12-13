package agentclient

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/almanac-slo/almanac/internal/api"
)

const maxBody = 512 << 10

func (c *Client) editorWith(key, etag string) api.RequestEditorFn {
	return func(ctx context.Context, r *http.Request) error {
		if err := c.editor(ctx, r); err != nil {
			return err
		}
		// Mutations must never be replayed by net/http after a reused-connection
		// failure. Keep the idempotency header for caller-visible receipts, but
		// remove GetBody so Transport cannot reconstruct and resend the request.
		r.GetBody = nil
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if etag != "" {
			r.Header.Set("If-Match", etag)
		}
		return nil
	}
}

func readResponse(ctx context.Context, r *http.Response, err error) ([]byte, error) {
	if err != nil {
		return nil, network(ctx, false)
	}
	body, err := read(r)
	if err != nil {
		return nil, network(ctx, false)
	}
	if r.StatusCode != http.StatusOK {
		return nil, problem(r, body)
	}
	return body, nil
}

// Once sent, even a body read failure can leave a mutation committed.
func readMutation(ctx context.Context, r *http.Response, err error) ([]byte, error) {
	if err != nil {
		return nil, network(ctx, true)
	}
	body, err := read(r)
	if err != nil {
		return nil, ambiguousMutationResponse(ctx)
	}
	return body, nil
}

func read(r *http.Response) ([]byte, error) {
	defer r.Body.Close()
	b, e := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if e != nil || len(b) > maxBody {
		return nil, errors.New("body unavailable")
	}
	return b, nil
}
