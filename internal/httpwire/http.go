package httpwire

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/almanac-slo/almanac/internal/telemetry"
)

func ReadJSON(w http.ResponseWriter, r *http.Request, maxBytes int64) ([]byte, int) {
	if len(r.Header.Values("Content-Encoding")) != 0 || !JSONContent(r) {
		return nil, http.StatusUnsupportedMediaType
	}
	controller := http.NewResponseController(w)
	if err := controller.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return nil, http.StatusServiceUnavailable
	}
	defer controller.SetReadDeadline(time.Time{})
	return ReadBody(r, maxBytes)
}

func ReadBody(r *http.Request, maxBytes int64) ([]byte, int) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBytes+1))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, http.StatusRequestTimeout
		}
		return nil, http.StatusBadRequest
	}
	if len(body) > int(maxBytes) {
		return nil, http.StatusRequestEntityTooLarge
	}
	return body, 0
}

func JSONContent(r *http.Request) bool {
	values := r.Header.Values("Content-Type")
	if len(values) != 1 {
		return false
	}
	media, params, err := mime.ParseMediaType(values[0])
	return err == nil && media == "application/json" && (len(params) == 0 || len(params) == 1 && strings.EqualFold(params["charset"], "utf-8"))
}

func HasBody(r *http.Request) bool { return r.ContentLength > 0 || len(r.TransferEncoding) != 0 }

func HasIdempotencyKey(header http.Header) bool {
	values := header.Values("Idempotency-Key")
	if len(values) != 1 || len(values[0]) < 1 || len(values[0]) > 128 {
		return false
	}
	for _, value := range values[0] {
		if value < 33 || value > 126 {
			return false
		}
	}
	return true
}

func WriteJSON(w http.ResponseWriter, status int, value any) {
	defer telemetry.ResponseEncoding(w)()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, value)
}
