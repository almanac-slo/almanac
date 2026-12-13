package agentcmd

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/almanac-slo/almanac/internal/api"
	"github.com/almanac-slo/almanac/internal/telemetry"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

func (r *collectionRunner) enqueue(deliveryID string, raw []byte, intervalStart time.Time, contexts ...trace.SpanContext) {
	if len(raw) > 1<<20 {
		r.recordDrop("encoding", intervalStart)
		return
	}
	entry := &pendingLiveResult{deliveryID: deliveryID, raw: bytes.Clone(raw), size: len(raw)*2 + 512, nextRetry: time.Now(), intervalStart: intervalStart}
	if len(contexts) > 0 {
		entry.traceContext = contexts[0]
	}
	r.mu.Lock()
	added := r.insertLocked(entry)
	r.mu.Unlock()
	if added {
		r.signal()
	}
}

func (r *collectionRunner) recordDrop(reason string, interval time.Time) {
	r.mu.Lock()
	r.recordDropLocked(reason, interval)
	r.mu.Unlock()
}

func (r *collectionRunner) reportLosses(force bool) {
	r.mu.Lock()
	if len(r.losses) == 0 || !force && time.Since(r.lossLastReport) < time.Minute {
		r.mu.Unlock()
		return
	}
	counts := r.losses
	earliest, latest := r.lossEarliest, r.lossLatest
	r.losses = make(map[string]uint64)
	r.lossEarliest, r.lossLatest, r.lossLastReport = time.Time{}, time.Time{}, time.Now()
	r.mu.Unlock()
	r.lossLogger.Warn("live observation loss", "buffer", counts["buffer"], "encoding", counts["encoding"], "terminal", counts["terminal"], "missed", counts["missed"], "earliest_interval_start", earliest, "latest_interval_start", latest)
}

func (r *collectionRunner) takeBatch() []*pendingLiveResult {
	now := time.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.batchLocked(now)
}

func (r *collectionRunner) retryAfter(entry *pendingLiveResult, guidance string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.retryAfterLocked(entry, guidance)
}

func (r *collectionRunner) finishUpload(entry *pendingLiveResult, terminal bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.finishUploadLocked(entry, terminal)
}

func (r *collectionRunner) upload(ctx context.Context) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	defer r.reportLosses(true)
	for {
		batch := r.takeBatch()
		if len(batch) > 0 {
			r.submit(ctx, batch)
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-r.notify:
		case <-ticker.C:
		}
	}
}

func (r *collectionRunner) submit(ctx context.Context, batch []*pendingLiveResult) {
	links := make([]trace.Link, 0, len(batch))
	for _, entry := range batch {
		if entry.traceContext.IsValid() {
			links = append(links, trace.Link{SpanContext: entry.traceContext})
		}
	}
	if len(links) > 0 {
		ctx = trace.ContextWithSpanContext(ctx, links[0].SpanContext)
	}
	ctx, span := telemetry.Tracer().Start(ctx, "agent.ingestion.batch", trace.WithLinks(links...))
	defer span.End()
	span.SetAttributes(attribute.Int("almanac.batch.count", len(batch)))
	size := len(`{"items":[]}`) + len(batch)
	for _, entry := range batch {
		size += len(entry.raw)
	}
	body := make([]byte, 0, size)
	body = append(body, `{"items":[`...)
	for index, entry := range batch {
		if index > 0 {
			body = append(body, ',')
		}
		body = append(body, entry.raw...)
	}
	body = append(body, `]}`...)
	u, err := url.Parse(r.client.opts.backendURL)
	if err == nil {
		u.Path = "/api/agent/v1/observations"
		u.RawQuery = ""
	}
	var response *http.Response
	if err == nil {
		request, requestErr := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
		if requestErr == nil {
			request.Header.Set("Authorization", "Bearer "+r.client.token)
			request.Header.Set("Content-Type", "application/json")
			response, err = r.client.http.Do(request)
		} else {
			err = requestErr
		}
	}
	if err != nil || response == nil {
		for _, entry := range batch {
			r.retry(entry)
		}
		return
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if response.StatusCode >= 400 && response.StatusCode < 500 && response.StatusCode != http.StatusTooManyRequests && response.StatusCode != http.StatusRequestTimeout {
			for _, entry := range batch {
				r.recordDrop("terminal", entry.intervalStart)
				r.finishUpload(entry, true)
			}
			return
		}
		for _, entry := range batch {
			r.retryAfter(entry, response.Header.Get("Retry-After"))
		}
		return
	}
	data, readErr := io.ReadAll(io.LimitReader(response.Body, (4<<20)+1))
	var result api.ObservationBatchResponse
	if readErr != nil || len(data) > 4<<20 || json.Unmarshal(data, &result) != nil || len(result.Items) != len(batch) {
		for _, entry := range batch {
			r.retry(entry)
		}
		return
	}
	for index, item := range result.Items {
		if item.DeliveryId.String() != batch[index].deliveryID || !item.Status.Valid() {
			r.retry(batch[index])
			continue
		}
		if item.Status == api.Retryable {
			r.retry(batch[index])
		} else {
			if item.Status != api.Accepted && item.Status != api.Duplicate {
				r.recordDrop("terminal", batch[index].intervalStart)
			}
			r.finishUpload(batch[index], true)
		}
	}
}

func (r *collectionRunner) retry(entry *pendingLiveResult) {
	r.retryAfter(entry, "")
}

func (r *collectionRunner) signal() {
	select {
	case r.notify <- struct{}{}:
	default:
	}
}
