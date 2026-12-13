package command

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/almanac-slo/almanac/internal/api"
	"github.com/almanac-slo/almanac/internal/datasourceclient"
)

func waitForDatasourceDiagnosticResult(parent context.Context, diagnostic api.Diagnostic, deadline time.Time, cancelOnTimeout bool,
	poll func(context.Context, string) ([]byte, error), cancel func(context.Context, string)) (jsontext.Value, error) {
	final, err := waitForDatasourceDiagnostic(parent, diagnostic, deadline, cancelOnTimeout, poll, cancel)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(final)
	if err != nil {
		return nil, datasourceClientFailure(errors.New("invalid diagnostic"))
	}
	return jsontext.Value(data), nil
}

func waitForDatasourceDiagnostic(parent context.Context, diagnostic api.Diagnostic, deadline time.Time, cancelOnTimeout bool,
	poll func(context.Context, string) ([]byte, error), cancel func(context.Context, string)) (api.Diagnostic, error) {
	id := datasourceUUID(diagnostic.Id)
	for !datasourceTerminal(diagnostic.State) {
		deadlineExpired := errors.Is(parent.Err(), context.DeadlineExceeded) || !time.Now().Before(deadline)
		if deadlineExpired || parent.Err() != nil {
			if parent.Err() != nil && !errors.Is(parent.Err(), context.DeadlineExceeded) {
				return api.Diagnostic{}, &datasourceclient.Failure{Code: "request_canceled", Message: "waiting for the diagnostic was interrupted; the remote diagnostic may still be running"}
			}
			if cancelOnTimeout && deadlineExpired {
				cancel(parent, id)
				return api.Diagnostic{}, &datasourceclient.Failure{Code: "request_timeout", Message: "diagnostic did not finish before the CLI deadline; a cancellation was requested and its final state may still be pending"}
			}
			return api.Diagnostic{}, &datasourceclient.Failure{Code: "request_timeout", Message: "diagnostic did not finish before the CLI deadline; inspect the datasource and retry deliberately"}
		}
		timer := time.NewTimer(500 * time.Millisecond)
		select {
		case <-parent.Done():
			timer.Stop()
			if errors.Is(parent.Err(), context.DeadlineExceeded) {
				message := "diagnostic polling reached its deadline; inspect its status before retrying"
				if cancelOnTimeout {
					cancel(parent, id)
					message = "diagnostic polling reached its deadline; a cancellation was requested and its final state may still be pending"
				}
				return api.Diagnostic{}, &datasourceclient.Failure{Code: "request_timeout", Message: message}
			}
			return api.Diagnostic{}, &datasourceclient.Failure{Code: "request_canceled", Message: "waiting for the diagnostic was interrupted; the remote diagnostic may still be running"}
		case <-timer.C:
		}
		data, err := poll(parent, id)
		if err != nil {
			if cancelOnTimeout && errors.Is(parent.Err(), context.DeadlineExceeded) {
				cancel(parent, id)
				return api.Diagnostic{}, &datasourceclient.Failure{Code: "request_timeout", Message: "diagnostic polling reached its deadline; a cancellation was requested and its final state may still be pending"}
			}
			return api.Diagnostic{}, datasourceClientFailure(err)
		}
		if json.Unmarshal(data, &diagnostic) != nil {
			return api.Diagnostic{}, datasourceClientFailure(errors.New("invalid diagnostic"))
		}
	}
	return diagnostic, nil
}

func cancelDatasourceDiagnostic(ctx context.Context, client *datasourceclient.Client, id string) {
	cancelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, _ = client.Cancel(cancelCtx, id)
}

func datasourceTerminal(state api.DiagnosticState) bool {
	return state == api.DiagnosticStateSucceeded || state == api.DiagnosticStateFailed || state == api.DiagnosticStateCanceled || state == api.DiagnosticStateTimedOut || state == api.DiagnosticStateUnknown
}
