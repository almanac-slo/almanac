package agentcmd

import (
	"log/slog"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/trace"
)

// liveBuffer is owned by collectionRunner under its mutex. Historical
// results never enter it. Evicted in-flight bytes stay charged until release.
type liveBuffer struct {
	pending        map[string]*pendingLiveResult
	pendingOrder   []*pendingLiveResult
	resultBytes    int
	dropped        uint64
	losses         map[string]uint64
	lossEarliest   time.Time
	lossLatest     time.Time
	lossLastReport time.Time
	lossLogger     *slog.Logger
}

type pendingLiveResult struct {
	traceContext  trace.SpanContext
	deliveryID    string
	raw           []byte
	size          int
	inFlight      bool
	evicted       bool
	attempts      int
	nextRetry     time.Time
	intervalStart time.Time
}

func (r *liveBuffer) insertLocked(entry *pendingLiveResult) bool {
	deliveryID, intervalStart := entry.deliveryID, entry.intervalStart
	if _, exists := r.pending[deliveryID]; exists || entry.size > maxLiveResultBytes {
		r.recordDropLocked("buffer", intervalStart)
		return false
	}
	r.pending[deliveryID] = entry
	index := len(r.pendingOrder)
	for i, existing := range r.pendingOrder {
		if intervalStart.Before(existing.intervalStart) {
			index = i
			break
		}
	}
	r.pendingOrder = slices.Insert(r.pendingOrder, index, entry)
	r.resultBytes += entry.size
	for r.resultBytes > maxLiveResultBytes {
		if !r.evictOldestLocked() {
			break
		}
	}
	if r.resultBytes > maxLiveResultBytes && r.pending[deliveryID] == entry {
		delete(r.pending, deliveryID)
		entry.evicted = true
		r.recordDropLocked("buffer", entry.intervalStart)
		r.resultBytes -= entry.size
		entry.raw = nil
	}
	r.compactOrderLocked()
	return true
}

func (r *liveBuffer) recordDropLocked(reason string, interval time.Time) {
	r.dropped++
	r.losses[reason]++
	if !interval.IsZero() {
		if r.lossEarliest.IsZero() || interval.Before(r.lossEarliest) {
			r.lossEarliest = interval
		}
		if r.lossLatest.IsZero() || interval.After(r.lossLatest) {
			r.lossLatest = interval
		}
	}
}

func (r *liveBuffer) recordMissedLocked(count uint64, first, last time.Time) {
	if count == 0 {
		return
	}
	r.recordDropLocked("missed", first)
	r.dropped += count - 1
	r.losses["missed"] += count - 1
	if r.lossLatest.IsZero() || last.After(r.lossLatest) {
		r.lossLatest = last
	}
}

func (r *liveBuffer) evictOldestLocked() bool {
	for len(r.pendingOrder) > 0 {
		entry := r.pendingOrder[0]
		r.pendingOrder[0] = nil
		r.pendingOrder = r.pendingOrder[1:]
		if r.pending[entry.deliveryID] != entry {
			continue
		}
		delete(r.pending, entry.deliveryID)
		entry.evicted = true
		r.recordDropLocked("buffer", entry.intervalStart)
		if !entry.inFlight {
			r.resultBytes -= entry.size
			entry.raw = nil
		}
		return true
	}
	return false
}

func (r *liveBuffer) compactOrderLocked() {
	if len(r.pendingOrder) <= len(r.pending)*2+64 {
		return
	}
	compacted := make([]*pendingLiveResult, 0, len(r.pending))
	for _, entry := range r.pendingOrder {
		if r.pending[entry.deliveryID] == entry {
			compacted = append(compacted, entry)
		}
	}
	r.pendingOrder = compacted
}

func (r *liveBuffer) batchLocked(now time.Time) []*pendingLiveResult {
	batch := make([]*pendingLiveResult, 0, maxUploadBatchItems)
	bodyBytes := len(`{"items":[]}`)
	for _, entry := range r.pendingOrder {
		if r.pending[entry.deliveryID] != entry || entry.inFlight || entry.nextRetry.After(now) {
			continue
		}
		if bodyBytes+len(entry.raw)+1 > 4<<20 {
			continue
		}
		bodyBytes += len(entry.raw) + 1
		entry.inFlight = true
		batch = append(batch, entry)
		if len(batch) >= maxUploadBatchItems {
			break
		}
	}
	return batch
}

func (r *liveBuffer) retryAfterLocked(entry *pendingLiveResult, guidance string) {
	if r.pending[entry.deliveryID] != entry {
		if entry.evicted {
			r.resultBytes -= entry.size
			entry.evicted = false
			entry.raw = nil
		}
		return
	}
	entry.inFlight = false
	entry.attempts++
	delay := min(time.Second<<min(entry.attempts-1, 5), collectionRetryMax)
	delay = delay/2 + time.Duration(rand.Int64N(int64(delay/2)+1))
	if seconds, err := strconv.Atoi(guidance); err == nil && seconds > 0 {
		delay = max(delay, time.Duration(min(seconds, int(collectionRetryMax/time.Second)))*time.Second)
	} else if deadline, err := http.ParseTime(guidance); err == nil {
		delay = max(delay, min(time.Until(deadline), collectionRetryMax))
	}
	entry.nextRetry = time.Now().Add(delay)
}

func (r *liveBuffer) finishUploadLocked(entry *pendingLiveResult, terminal bool) {
	if r.pending[entry.deliveryID] == entry {
		entry.inFlight = false
		if terminal {
			delete(r.pending, entry.deliveryID)
			r.resultBytes -= entry.size
			entry.raw = nil
			for i, pending := range r.pendingOrder {
				if pending == entry {
					r.pendingOrder = slices.Delete(r.pendingOrder, i, i+1)
					break
				}
			}
		}
	} else if entry.evicted {
		r.resultBytes -= entry.size
		entry.evicted = false
		entry.raw = nil
	}
}
