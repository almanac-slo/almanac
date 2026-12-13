package agentcmd

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"math"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/almanac-slo/almanac/internal/datasource"
	"github.com/almanac-slo/almanac/internal/prometheus"
	"github.com/almanac-slo/almanac/internal/sli"
	"github.com/almanac-slo/almanac/internal/telemetry"
	"github.com/google/uuid"
)

func (r *collectionRunner) collect(parent context.Context, definition collectionDefinition) {
	parent, span := telemetry.Tracer().Start(parent, "agent.collection")
	defer span.End()
	definition.traceContext = span.SpanContext()
	finished := false
	complete := func(outcome *sli.ExecutionOutcome, successfulQueryAt *time.Time) {
		r.finishCollection(definition, outcome, successfulQueryAt)
		finished = true
	}
	defer func() {
		if !finished {
			complete(nil, nil)
		}
	}()
	serverNow := r.client.currentServerTime().UTC()
	remaining := definition.lease.ValidUntil.Sub(serverNow)
	deadline := definition.leaseDeadline
	if !deadline.IsZero() {
		remaining = min(remaining, time.Until(deadline))
	}
	if remaining <= 0 {
		return
	}
	queryTimeout := min(maxCollectionQueryTime, remaining)
	ctx, cancel := context.WithTimeout(parent, queryTimeout)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return
	}
	r.mu.Lock()
	if active, exists := r.active[definition.key]; !exists || active.reservation != definition.reservation ||
		r.assignments[definition.assignment.DatasourceID] != definition.assignment || ctx.Err() != nil {
		r.mu.Unlock()
		return
	}
	attemptedAt := r.client.currentServerTime().UTC().Truncate(time.Microsecond)
	r.lastAttempt = &attemptedAt
	source, err := r.collectionClientLocked(definition)
	r.mu.Unlock()
	if err != nil {
		complete(failedCollectionOutcome("unsupported"), nil)
		return
	}
	good, goodErr := source.QueryAt(ctx, definition.sli.GoodQuery, definition.intervalEnd)
	if goodErr != nil {
		complete(failedCollectionOutcome(collectionErrorCode(goodErr)), nil)
		return
	}
	total, totalErr := source.QueryAt(ctx, definition.sli.TotalQuery, definition.intervalEnd)
	if totalErr != nil {
		complete(failedCollectionOutcome(collectionErrorCode(totalErr)), nil)
		return
	}
	successAt := r.client.currentServerTime().UTC().Truncate(time.Microsecond)
	outcome := collectedOutcomeAt(good, true, good.Class == "incomplete", total, true, total.Class == "incomplete", definition.intervalEnd)
	complete(outcome, &successAt)
}

// The runner lock serializes construction with configuration replacement.
func (r *collectionRunner) collectionClientLocked(definition collectionDefinition) (*prometheus.Client, error) {
	if source := r.sources[definition.assignment.DatasourceID]; source != nil {
		return source, nil
	}
	source, err := newCollectionSource(definition)
	if err == nil {
		r.sources[definition.assignment.DatasourceID] = source
	}
	return source, err
}

func newCollectionSource(definition collectionDefinition) (*prometheus.Client, error) {
	settings := datasource.Settings{Name: definition.assignment.Name, DisplayName: definition.assignment.Name,
		Provider: definition.assignment.Provider, ConfigurationFormat: definition.assignment.ConfigurationFormat,
		Endpoint:           definition.assignment.Endpoint,
		TLS:                datasource.TLSSettings{InsecureSkipVerify: definition.assignment.TLS.InsecureSkipVerify, CAPEM: definition.assignment.TLS.CAPEM},
		AuthenticationMode: definition.assignment.AuthenticationMode, AuthenticationUser: definition.assignment.Username,
		PollingIntervalSeconds: definition.assignment.PollingIntervalSeconds,
		SettlingDelaySeconds:   definition.assignment.SettlingDelaySeconds, AgentID: definition.agentID}
	tlsConfig, err := settings.ClientTLSConfig()
	if err != nil {
		return nil, err
	}
	endpoint, _ := url.Parse(definition.assignment.Endpoint)
	// Each collection's context carries its current lease deadline, not the pool.
	source, err := prometheus.NewClient(prometheus.Config{Endpoint: definition.assignment.Endpoint, Provider: definition.assignment.Provider, CadenceSeconds: definition.assignment.PollingIntervalSeconds,
		AuthMode: definition.assignment.AuthenticationMode, Username: definition.assignment.Username,
		Password: definition.assignment.Password, BearerToken: definition.assignment.BearerToken,
		TLSConfig: tlsConfig, Timeout: maxCollectionQueryTime, AllowedDestinations: []string{endpoint.Hostname()}})
	if err != nil {
		return nil, err
	}
	return source, nil
}

func (r *collectionRunner) closeSources() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, source := range r.sources {
		source.CloseIdleConnections()
	}
	clear(r.sources)
}

func (r *collectionRunner) finishCollection(definition collectionDefinition, outcome *sli.ExecutionOutcome, successfulQueryAt *time.Time) {
	r.mu.Lock()
	if successfulQueryAt != nil {
		value := *successfulQueryAt
		r.lastSuccess = &value
	}
	r.mu.Unlock()
	if outcome == nil {
		return
	}
	createdAt := r.client.currentServerTime().UTC().Truncate(time.Microsecond)
	if !createdAt.Before(definition.lease.ValidUntil) || createdAt.Before(definition.lease.ValidFrom) ||
		(!definition.leaseDeadline.IsZero() && !time.Now().Before(definition.leaseDeadline)) {
		return
	}
	intervalEnd := definition.intervalEnd.UTC().Truncate(time.Microsecond)
	intervalStart := intervalEnd.Add(-time.Duration(definition.assignment.PollingIntervalSeconds) * time.Second)
	executionID, err := newMessageIDUUID()
	if err != nil {
		r.recordDrop("encoding", intervalStart)
		return
	}
	deliveryID, err := newMessageIDUUID()
	if err != nil {
		r.recordDrop("encoding", intervalStart)
		return
	}
	var encodedOutcome jsontext.Value
	switch outcome.State {
	case sli.OutcomeObserved:
		encodedOutcome, err = json.Marshal(struct {
			State      string `json:"state"`
			GoodCount  string `json:"good_count"`
			TotalCount string `json:"total_count"`
		}{"observed", outcome.GoodCount, outcome.TotalCount})
	case sli.OutcomeCompleteEmpty:
		encodedOutcome, err = json.Marshal(struct {
			State string `json:"state"`
		}{"complete_empty"})
	case sli.OutcomeIncomplete:
		encodedOutcome, err = json.Marshal(struct {
			State   string   `json:"state"`
			Missing []string `json:"missing_components"`
		}{"incomplete", slices.Clone(outcome.MissingComponents)})
	case sli.OutcomeFailed:
		encodedOutcome, err = json.Marshal(struct {
			State     string `json:"state"`
			ErrorCode string `json:"error_code"`
		}{"failed", outcome.ErrorCode})
	default:
		r.recordDrop("encoding", intervalStart)
		return
	}
	if err != nil {
		r.recordDrop("encoding", intervalStart)
		return
	}
	created := struct {
		DeliveryID            string         `json:"delivery_id"`
		ExecutionID           string         `json:"execution_id"`
		CreatedAt             time.Time      `json:"created_at"`
		LeaseID               string         `json:"lease_id"`
		ConfigurationRevision string         `json:"configuration_revision"`
		SessionGeneration     string         `json:"session_generation"`
		SLIID                 string         `json:"sli_id"`
		MeasurementRevision   string         `json:"measurement_revision"`
		IntervalStart         time.Time      `json:"interval_start"`
		IntervalEnd           time.Time      `json:"interval_end"`
		Outcome               jsontext.Value `json:"outcome"`
	}{deliveryID, executionID, createdAt, definition.lease.LeaseID, definition.lease.ConfigurationRevision,
		definition.lease.SessionGeneration, definition.sli.SLIID, definition.sli.MeasurementRevision,
		intervalStart, intervalEnd, encodedOutcome}
	raw, err := json.Marshal(created)
	if err != nil || len(raw) > 1<<20 {
		r.recordDrop("encoding", intervalStart)
		return
	}
	r.enqueue(deliveryID, raw, intervalStart, definition.traceContext)
}

func collectedOutcome(good prometheus.QueryResult, goodOK, goodIncomplete bool, total prometheus.QueryResult, totalOK, totalIncomplete bool) *sli.ExecutionOutcome {
	return collectedOutcomeAt(good, goodOK, goodIncomplete, total, totalOK, totalIncomplete, time.Time{})
}

func collectedOutcomeAt(good prometheus.QueryResult, goodOK, goodIncomplete bool, total prometheus.QueryResult, totalOK, totalIncomplete bool, evaluationEnd time.Time) *sli.ExecutionOutcome {
	if !evaluationEnd.IsZero() && (!resultAligned(good, evaluationEnd) || !resultAligned(total, evaluationEnd)) {
		return failedCollectionOutcome("query")
	}
	goodValue, hasGood, goodFailed := singleCount(good, goodOK, goodIncomplete)
	totalValue, hasTotal, totalFailed := singleCount(total, totalOK, totalIncomplete)
	if goodFailed || totalFailed {
		return failedCollectionOutcome("unsupported")
	}
	missing := make([]string, 0, 2)
	if !hasGood {
		missing = append(missing, "good")
	}
	if !hasTotal {
		missing = append(missing, "total")
	}
	if len(missing) == 2 && !goodIncomplete && !totalIncomplete {
		return &sli.ExecutionOutcome{State: sli.OutcomeCompleteEmpty}
	}
	if len(missing) > 0 {
		return &sli.ExecutionOutcome{State: sli.OutcomeIncomplete, MissingComponents: missing}
	}
	goodValue, totalValue, err := sli.ValidateIntervalCounts(goodValue, totalValue)
	if err != nil {
		return failedCollectionOutcome("query")
	}
	return &sli.ExecutionOutcome{State: sli.OutcomeObserved, GoodCount: goodValue, TotalCount: totalValue}
}

func resultAligned(result prometheus.QueryResult, evaluationEnd time.Time) bool {
	if result.Class != "complete" {
		return true
	}
	if len(result.Series) != 1 {
		return true // singleCount reports the shape as unsupported.
	}
	seconds, err := strconv.ParseFloat(result.Series[0].Time, 64)
	if err != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return false
	}
	actual := time.UnixMicro(int64(math.Round(seconds * 1_000_000))).UTC()
	return actual.Equal(evaluationEnd.UTC().Truncate(time.Microsecond))
}

func singleCount(result prometheus.QueryResult, success, incomplete bool) (string, bool, bool) {
	if incomplete || result.Class == "incomplete" {
		return "", false, false
	}
	if !success {
		return "", false, true
	}
	switch result.Class {
	case "empty":
		return "", false, false
	case "complete":
		if len(result.Series) != 1 {
			return "", false, true
		}
		return result.Series[0].Value, true, false
	default:
		return "", false, true
	}
}

func failedCollectionOutcome(code string) *sli.ExecutionOutcome {
	return &sli.ExecutionOutcome{State: sli.OutcomeFailed, ErrorCode: code}
}

func collectionErrorCode(err error) string {
	var sourceErr *prometheus.SourceError
	if errors.As(err, &sourceErr) {
		switch sourceErr.Code {
		case "authentication", "incomplete", "network", "query", "rate_limited", "tls", "timeout", "unsupported", "deadline":
			return sourceErr.Code
		}
	}
	return "network"
}

func newMessageIDUUID() (string, error) {
	value, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	return value.String(), nil
}
