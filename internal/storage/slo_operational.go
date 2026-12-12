package storage

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dsolsona/almanac/internal/projection"
	"github.com/dsolsona/almanac/internal/sli"
	"github.com/dsolsona/almanac/internal/slo"
	"github.com/dsolsona/almanac/internal/storage/dbgen"
	"github.com/dsolsona/almanac/internal/telemetry"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	operationalCalculationVersion = "occurrences-operational-v1"
	sloOperationalFactsLimit      = 2_500_000
	sloOperationalSeriesLimit     = projection.SeriesLimit
	sloOperationalReadAttempts    = 3
)

var (
	ErrOperationalRange       = projection.ErrRange
	ErrOperationalRangeDense  = projection.ErrRangeDense
	ErrOperationalResource    = errors.New("storage: operational resource limit")
	ErrOperationalSnapshot    = errors.New("storage: invalid operational snapshot cursor")
	ErrOperationalSnapshotOld = errors.New("storage: operational snapshot expired")
)

func validOperationalQuery(query string) bool {
	return utf8.ValidString(query) && utf8.RuneCountInString(query) <= 128
}

func retryOperationalRead(ctx context.Context, attempt func() error) error {
	for range sloOperationalReadAttempts {
		if err := ctx.Err(); err != nil {
			return operationError(ctx, "storage: operational read cancelled", err)
		}
		err := attempt()
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "40001" {
			err = errReadSerialization
		}
		if !errors.Is(err, errReadSerialization) {
			return err
		}
	}
	return errReadSerialization
}

type OperationalOverviewInput struct {
	Runtime          *Runtime
	Proof            DatasourceProof
	Query, ServiceID string
	Urgency, Cursor  string
	Limit            int
	Now              func() time.Time
}

type OperationalDetailInput struct {
	maintenance        *maintenanceConsumerSession
	retainedReader     *retainedSeriesReader
	historyPublication *retainedHistoryPublication
	releaseSnapshot    func() error
	currentOnly        bool
	Runtime            *Runtime
	Proof              DatasourceProof
	ID                 string
	At, Start, End     *time.Time
	BurnWindow         int
	Period             string
	Now                func() time.Time
}

// ReadSloOperationalDetail loads one authorized repeatable-read snapshot, then
// reduces retained history without holding its connection and rechecks authority.
func ReadSloOperationalDetail(ctx context.Context, databaseURL string, input OperationalDetailInput) (projection.Detail, error) {
	var result projection.Detail
	err := retryOperationalRead(ctx, func() error {
		var attemptErr error
		result, attemptErr = readSloOperationalDetailAttempt(ctx, databaseURL, input)
		return attemptErr
	})
	return result, err
}

func readSloOperationalDetailAttempt(ctx context.Context, databaseURL string, input OperationalDetailInput) (projection.Detail, error) {
	if input.Now == nil || input.Proof.SessionVerifier == ([32]byte{}) || !canonicalUUIDCheck(input.ID) {
		return projection.Detail{}, ErrObjectiveInvalid
	}
	if input.BurnWindow == 0 {
		input.BurnWindow = 3600
	}
	if input.BurnWindow != 3600 && input.BurnWindow != 21600 || (input.Start == nil) != (input.End == nil) {
		return projection.Detail{}, ErrOperationalRange
	}
	id, _ := canonicalUUID(input.ID)
	authTx, err := beginPooledSessionTx(ctx, databaseURL, input.Runtime, input.Proof.SessionVerifier, input.Now, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, "administrator", "editor", "viewer")
	if err != nil {
		return projection.Detail{}, err
	}
	defer authTx.close()
	if input.Runtime != nil {
		// The bounded 20-MiB payload must fit each materialization/sort workspace.
		if _, err := authTx.tx.Exec(ctx, "SET LOCAL work_mem = '32MB'"); err != nil {
			return projection.Detail{}, readTransactionError(ctx, "storage: operational read memory setup failed", err)
		}
	}
	row, err := authTx.q.GetSlo(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return projection.Detail{}, ErrObjectiveNotFound
	}
	if err != nil {
		return projection.Detail{}, readTransactionError(ctx, "storage: operational SLO definition read failed", err)
	}
	contextRow, err := authTx.q.GetSloOperationalContext(ctx, dbgen.GetSloOperationalContextParams{SliID: row.SliID, Revision: row.MeasurementRevision})
	if err != nil {
		return projection.Detail{}, readTransactionError(ctx, "storage: operational SLI context read failed", err)
	}
	if contextRow.PollingIntervalSeconds != row.CadenceSeconds || contextRow.MeasurementRevision != row.MeasurementRevision {
		return projection.Detail{}, ErrObjectiveInvalid
	}
	input.maintenance, err = captureMaintenanceConsumer(ctx, authTx.tx, row, input.Runtime)
	if err != nil {
		return projection.Detail{}, err
	}
	released := false
	input.releaseSnapshot = func() error {
		if err := authTx.commit(ctx); err != nil {
			return err
		}
		authTx.close()
		released = true
		return nil
	}
	input.historyPublication = new(retainedHistoryPublication)
	result, err := loadRetainedSloHistory(ctx, authTx.q, row, contextRow, input)
	if err != nil {
		return projection.Detail{}, err
	}
	result.Context.SliDisplayName = contextRow.SliDisplayName
	result.Context.DatasourceDisplayName = contextRow.DatasourceDisplayName
	publication := input.historyPublication != nil && input.historyPublication.generation.SloID.Valid
	preparation := input.maintenance != nil && len(input.maintenance.preparation) > 0
	if released || publication || preparation {
		readStarted := authTx.started
		if !released {
			if err := authTx.commit(ctx); err != nil {
				return projection.Detail{}, err
			}
			authTx.close()
		}
		// Recheck authority after assembling the detached snapshot.
		authTx, err = beginPooledSessionTx(ctx, databaseURL, input.Runtime, input.Proof.SessionVerifier, input.Now, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, "administrator", "editor", "viewer")
		if err != nil {
			return projection.Detail{}, err
		}
		defer authTx.close()
		if authTx.started.Before(readStarted) {
			return projection.Detail{}, ErrInvalidSession
		}
	}
	if input.maintenance != nil && (publication || preparation) {
		if preparation {
			err = publishMaintenanceConsumerPreparation(ctx, authTx.tx, input.maintenance, maintenancePreparationHistorical, input.Now)
		} else {
			err = fenceMaintenanceConsumerSnapshot(ctx, authTx.tx, input.maintenance)
		}
		if err != nil {
			return projection.Detail{}, err
		}
	}
	if publication {
		result, err = publishRetainedHistory(input.Runtime.Bind(ctx), authTx.q, result, *input.historyPublication)
		if err != nil {
			return projection.Detail{}, err
		}
	}
	if err = authTx.commit(ctx); err != nil {
		return projection.Detail{}, err
	}
	return result, nil
}

func sampleBucketLimit(start, end time.Time, cadence time.Duration) int {
	ticks := int(end.Sub(start) / cadence)
	if ticks > sloOperationalSeriesLimit {
		return 375
	}
	return max(1, ticks)
}

func utcDayStart(value time.Time) time.Time {
	value = value.UTC()
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

func dailyComplianceStatus(result slo.WindowResult, dayEnd, validFrom time.Time, window, cadence time.Duration) (string, string) {
	status, reason := result.DailyCompliance(dayEnd, validFrom, window, cadence)
	return status, reason
}

func bucketBoundaries(start, end time.Time, ticks, buckets int, cadence time.Duration) []time.Time {
	boundaries := make([]time.Time, buckets+1)
	for index := range boundaries {
		boundaries[index] = start.Add(time.Duration(ticks*index/buckets) * cadence)
	}
	boundaries[len(boundaries)-1] = end
	return boundaries
}

func unavailableOperationalSamples(start, end time.Time, cadence time.Duration, revision string, buckets int, reason string) []projection.Sample {
	ticks := int(floorSliBoundary(end, cadence).Sub(floorSliBoundary(start, cadence)) / cadence)
	if ticks <= 0 {
		return []projection.Sample{}
	}
	buckets = min(max(1, buckets), ticks)
	boundaries := bucketBoundaries(start, end, ticks, buckets, cadence)
	samples := make([]projection.Sample, 0, buckets)
	for index := range buckets {
		reasonValue := reason
		samples = append(samples, projection.Sample{BucketStart: boundaries[index], BucketEnd: boundaries[index+1], EvaluationAt: boundaries[index+1],
			State: "missing", Quality: projection.Quality{State: "unavailable", Freshness: "unknown", Reason: &reasonValue}, Revision: revision,
			RetainedExtrema: []projection.Extremum{}})
	}
	return samples
}

type overviewCursor struct {
	Rank    int    `json:"r"`
	Name    string `json:"n"`
	ID      string `json:"i"`
	Filter  string `json:"f"`
	Reverse bool   `json:"b"`
}

// ReadSloOperationalOverview reads one authorized page and its current group counts.
func ReadSloOperationalOverview(ctx context.Context, databaseURL string, input OperationalOverviewInput) (projection.OverviewPage, error) {
	ctx, span := telemetry.Tracer().Start(ctx, "slo.overview.read")
	defer span.End()
	if input.Now == nil || input.Proof.SessionVerifier == ([32]byte{}) || input.Limit < 0 || input.Limit > 200 || !validOperationalQuery(input.Query) || len(input.Cursor) > 512 {
		return projection.OverviewPage{}, ErrOperationalRange
	}
	if input.Limit == 0 {
		input.Limit = 50
	}
	input.Query = strings.ToLower(strings.TrimSpace(input.Query))
	if input.Urgency != "" && input.Urgency != "needs_attention" && input.Urgency != "watch" && input.Urgency != "healthy" {
		return projection.OverviewPage{}, ErrOperationalRange
	}
	if input.ServiceID != "" {
		id, ok := canonicalUUID(input.ServiceID)
		if !ok {
			return projection.OverviewPage{}, ErrOperationalRange
		}
		input.ServiceID = id.String()
	}
	var result projection.OverviewPage
	err := retryOperationalRead(ctx, func() error {
		var err error
		result, err = readSloOverviewPage(ctx, databaseURL, input)
		return err
	})
	return result, err
}

func readSloOverviewPage(ctx context.Context, databaseURL string, input OperationalOverviewInput) (projection.OverviewPage, error) {
	filters, _ := json.Marshal([]any{input.Query, input.ServiceID, input.Urgency, input.Limit})
	digest := sha256.Sum256(filters)
	filter := hex.EncodeToString(digest[:])
	cursor := overviewCursor{Filter: filter}
	var afterID pgtype.UUID
	if input.Cursor != "" {
		var valid bool
		cursor, valid = decodeOverviewCursor(input.Cursor)
		if !valid || cursor.Filter != filter {
			return projection.OverviewPage{}, ErrOperationalSnapshot
		}
		afterID, _ = canonicalUUID(cursor.ID)
	}
	authTx, err := beginPooledSessionTx(ctx, databaseURL, input.Runtime, input.Proof.SessionVerifier, input.Now, pgx.TxOptions{IsoLevel: pgx.RepeatableRead}, "administrator", "editor", "viewer")
	if err != nil {
		return projection.OverviewPage{}, err
	}
	defer authTx.close()
	now := normalizedAgentNow(input.Now)
	serviceID, urgency := overviewScopeFilters(input)
	query := pgtype.Text{String: input.Query, Valid: input.Query != ""}
	totals, err := authTx.q.CountSloOverviewGroups(ctx, dbgen.CountSloOverviewGroupsParams{CalculationVersion: operationalCalculationVersion, Now: timestamp(now), ServiceID: serviceID, QueryText: query})
	if err != nil {
		return projection.OverviewPage{}, readTransactionError(ctx, "storage: overview counts read failed", err)
	}
	counts := projection.UrgencyCounts{NeedsAttention: totals.NeedsAttention, Watch: totals.Watch, Healthy: totals.Healthy}
	rows, err := authTx.q.ListSloOverviewPage(ctx, dbgen.ListSloOverviewPageParams{CalculationVersion: operationalCalculationVersion, Now: timestamp(now), ServiceID: serviceID, QueryText: query, Urgency: urgency, AfterRank: int32(cursor.Rank), AfterSortName: cursor.Name, AfterID: afterID, Reverse: cursor.Reverse, PageLimit: int32(input.Limit + 1)})
	if err != nil {
		return projection.OverviewPage{}, readTransactionError(ctx, "storage: overview page read failed", err)
	}
	more := len(rows) > input.Limit
	if more {
		rows = rows[:input.Limit]
	}
	if cursor.Reverse {
		slices.Reverse(rows)
	}
	items := make([]projection.OverviewItem, 0, len(rows))
	for _, row := range rows {
		var item projection.OverviewItem
		if unmarshalReceiptMetadata(row.Payload, &item) != nil || !item.Urgency.Valid() {
			return projection.OverviewPage{}, errors.New("storage: invalid overview snapshot item")
		}
		item.Slo.Target = sli.NormalizeDecimal(item.Slo.Target)
		if row.ProjectionCurrent {
			if item.Generation != nil {
				item.CurrentState = new("ready")
			}
		} else if row.ProjectionValid && item.Generation != nil && item.CurrentState != nil && (*item.CurrentState == "stale" || *item.CurrentState == "failed") {
			boundary := floorSliBoundary(now, time.Duration(item.Slo.CadenceSeconds)*time.Second)
			item.Generation.CalculationLagSeconds = float32(max(0, boundary.Sub(item.Generation.EvaluatedThrough).Seconds()))
			history := "preparing"
			if *item.CurrentState == "failed" {
				history = "unavailable"
			}
			item.BudgetHistoryState = &history
		} else {
			reason := "current_calculation_pending"
			if row.PreparationFailed {
				reason = "current_calculation_failed"
			} else if row.SourceFailed {
				reason = "source_aggregate_failed"
			}
			item = unavailableOverviewItem(item, now, reason)
		}
		items = append(items, item)
	}

	next, previous := "", ""
	if len(rows) > 0 {
		key := func(row dbgen.ListSloOverviewPageRow, reverse bool) string {
			return encodeOverviewCursor(overviewCursor{Rank: int(row.Rank), Name: row.SortName, ID: row.ID.String(), Filter: filter, Reverse: reverse})
		}
		if (!cursor.Reverse && more) || (cursor.Reverse && input.Cursor != "") {
			next = key(rows[len(rows)-1], false)
		}
		if (cursor.Reverse && more) || (!cursor.Reverse && input.Cursor != "") {
			previous = key(rows[0], true)
		}
	} else if input.Cursor != "" {
		cursor.Reverse = !cursor.Reverse
		if cursor.Reverse {
			previous = encodeOverviewCursor(cursor)
		} else {
			next = encodeOverviewCursor(cursor)
		}
	}
	responseID, err := uuid.NewRandom()
	if err != nil {
		return projection.OverviewPage{}, errors.New("storage: overview response identifier unavailable")
	}
	if err := authTx.commit(ctx); err != nil {
		return projection.OverviewPage{}, err
	}
	return projection.OverviewPage{SnapshotId: responseID, Items: items, GroupCounts: counts, NextCursor: next, PreviousCursor: previous}, nil
}

func encodeOverviewCursor(value overviewCursor) string {
	raw, _ := json.Marshal(value)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeOverviewCursor(value string) (overviewCursor, bool) {
	var cursor overviewCursor
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(value) > 512 || base64.RawURLEncoding.EncodeToString(raw) != value || json.Unmarshal(raw, &cursor, json.RejectUnknownMembers(true)) != nil {
		return cursor, false
	}
	digest, err := hex.DecodeString(cursor.Filter)
	return cursor, err == nil && len(digest) == 32 && cursor.Rank >= 0 && cursor.Rank <= 2 && sli.ValidName(cursor.Name) && canonicalUUIDCheck(cursor.ID)
}

func evaluateOperationalAt(ctx context.Context, base slo.WindowInput, at time.Time, duration time.Duration) (slo.WindowResult, error) {
	base.At, base.Duration = at, duration
	// Short burn windows must not validate and walk months of history loaded
	// for the budget chart. Eligibility and missing counts remain arithmetic.
	first, _ := slices.BinarySearchFunc(base.Observations, maxTime(at.Add(-duration), base.ValidFrom, base.SliValidFrom, base.RetentionStart), func(fact slo.Observation, at time.Time) int { return fact.Start.Compare(at) })
	base.Observations = base.Observations[first:]
	return slo.EvaluateOperationalWindowContext(ctx, base)
}

func applyOperationalDefinitionWindow(value *projection.Value, activatedAt, validFrom time.Time, requestedBy pgtype.UUID, requestedAt pgtype.Timestamptz) {
	value.Window.ActivatedAt = activatedAt
	value.Window.EvaluationValidFrom = validFrom
	if requestedAt.Valid {
		value.Window.HistoricalRequestedAt = optionalTime(requestedAt)
	}
	if requestedBy.Valid {
		value.Window.HistoricalRequestedBy = new(uuid.UUID(requestedBy.Bytes))
	}
}

func buildSloOperationalDetail(ctx context.Context, q *dbgen.Queries, row dbgen.GetSloRow, contextRow dbgen.GetSloOperationalContextRow, input OperationalDetailInput) (projection.Detail, error) {
	ctx, span := telemetry.Tracer().Start(ctx, "slo.operational.assemble")
	defer span.End()
	now := normalizedAgentNow(input.Now)
	cadence := time.Duration(row.CadenceSeconds) * time.Second
	bound, err := resolveOperationalBounds(input, cadence, row.RollingWindowSeconds)
	if err != nil {
		return projection.Detail{}, err
	}
	requestedAt, effectiveAt, rangeStart, rangeEnd := bound.requestedAt, bound.effectiveAt, bound.start, bound.end
	measurementEnd := effectiveAt
	if input.At == nil {
		measurementEnd, err = liveSloEvaluationEnd(ctx, q, row, requestedAt, contextRow.SettlingDelaySeconds)
		if err != nil {
			return projection.Detail{}, err
		}
	}
	if input.currentOnly && input.maintenance == nil {
		start := measurementEnd.Add(-time.Duration(max(row.RollingWindowSeconds, 21600)) * time.Second)
		if err := requireServiceMaintenanceReady(ctx, q, row.ID, start, measurementEnd); err != nil {
			return projection.Detail{}, err
		}
	}
	window := time.Duration(row.RollingWindowSeconds) * time.Second
	base := slo.WindowInput{Now: now, ValidFrom: row.EvaluationValidFrom.Time.UTC(), SliValidFrom: row.SliValidFrom.Time.UTC(),
		RetentionStart: now.Add(-sli.ObservationRetention), Cadence: cadence,
		FreshnessGrace: cadence + time.Duration(contextRow.SettlingDelaySeconds)*time.Second + sli.DispatchPhase(row.SliID.String(), int(row.CadenceSeconds)),
		Target:         sli.NormalizeDecimal(row.Target)}
	rolling, attainment, daily := input.retainedReader.rolling, input.retainedReader.attainment, input.retainedReader.daily
	var currentWindows map[time.Duration]slo.WindowResult
	var currentProvenance map[time.Duration]*projection.CalculationProvenance
	if input.maintenance != nil {
		currentProvenance = make(map[time.Duration]*projection.CalculationProvenance)
	}
	if input.currentOnly || input.retainedReader != nil {
		currentWindows = make(map[time.Duration]slo.WindowResult)
		durations := []time.Duration{window}
		if time.Hour%cadence == 0 {
			durations = append(durations, time.Hour)
		}
		if 6*time.Hour%cadence == 0 {
			durations = append(durations, 6*time.Hour)
		}
		var inputs []slo.WindowInput
		for _, duration := range durations {
			if _, exists := currentWindows[duration]; exists {
				continue
			}
			value := base
			value.At, value.Duration = measurementEnd, duration
			inputs = append(inputs, value)
			currentWindows[duration] = slo.WindowResult{}
		}
		var values []slo.WindowResult
		var err error
		var currentBatch *maintenanceConsumerBatch
		if input.maintenance != nil {
			batch, calculationErr := input.maintenance.evaluate(ctx, row, inputs, false, false)
			values, err = batch.values, calculationErr
			if calculationErr == nil {
				currentBatch = &batch
			}
		} else {
			values, err = evaluateDerivedWindows(ctx, q, row.SliID, row.MeasurementRevision, inputs)
		}
		if input.retainedReader != nil && (errors.Is(err, ErrDerivedPending) || errors.Is(err, ErrDerivedSourceFailed)) {
			input.retainedReader.pending = true
			input.retainedReader.failed = errors.Is(err, ErrDerivedSourceFailed)
			values = make([]slo.WindowResult, len(inputs))
			for index, value := range inputs {
				values[index] = slo.WindowResult{End: value.At, RequestedStart: value.At.Add(-value.Duration),
					EffectiveStart: value.At.Add(-value.Duration), EligibleStart: maxTime(value.At.Add(-value.Duration), value.ValidFrom, value.SliValidFrom), RetentionStart: value.RetentionStart,
					State: "unavailable", Freshness: "unknown", Performance: "unknown", Reason: "history_preparing"}
			}
			err = nil
		}
		if err != nil {
			return projection.Detail{}, err
		}
		for index, value := range values {
			currentWindows[inputs[index].Duration] = value
			if currentBatch != nil {
				currentProvenance[inputs[index].Duration], err = currentBatch.provenance(index)
				if err != nil {
					return projection.Detail{}, err
				}
			}
		}
	}
	evaluate := func(duration time.Duration) (slo.WindowResult, error) {
		var result slo.WindowResult
		var err error
		if currentWindows != nil {
			result = currentWindows[duration]
		} else {
			result, err = evaluateOperationalAt(ctx, base, measurementEnd, duration)
		}
		if input.maintenance == nil && input.At == nil && result.LastObservation != nil {
			result.Freshness = "fresh"
			if requestedAt.After(result.LastObservation.Add(base.FreshnessGrace)) {
				result.Freshness = "stale"
			}
		}
		return result, err
	}
	result, err := projection.CurrentDetail(projection.FromObjective(sloRecord(row)), requestedAt, effectiveAt, operationalCalculationVersion, input.At == nil, currentProvenance, evaluate)
	if err != nil || input.currentOnly {
		return result, err
	}
	if reader := input.retainedReader; reader != nil && input.releaseSnapshot != nil {
		days, summary, err := daily(ctx, base, rangeStart, rangeEnd, effectiveAt,
			uuid.UUID(row.ID.Bytes), strconv.FormatInt(row.DefinitionRevision, 10), sli.NormalizeDecimal(row.Target), window, cadence)
		if err != nil {
			return projection.Detail{}, err
		}
		reader.days, reader.daySummary = &days, summary
		if err := input.releaseSnapshot(); err != nil {
			return projection.Detail{}, err
		}
	}
	budgetSamples, err := rolling(ctx, base, rangeStart, rangeEnd, time.Duration(row.RollingWindowSeconds)*time.Second, cadence, strconv.FormatInt(row.DefinitionRevision, 10), "remaining_fraction", sampleBucketLimit(rangeStart, rangeEnd, cadence))
	if err != nil {
		return projection.Detail{}, err
	}
	selectedBurn := time.Duration(input.BurnWindow) * time.Second
	var burnSamples []projection.Sample
	if selectedBurn%cadence != 0 {
		burnSamples = unavailableOperationalSamples(rangeStart, rangeEnd, cadence, strconv.FormatInt(row.DefinitionRevision, 10), sampleBucketLimit(rangeStart, rangeEnd, cadence), "cadence_mismatch")
	} else {
		burnSamples, err = rolling(ctx, base, rangeStart, rangeEnd, selectedBurn, cadence, strconv.FormatInt(row.DefinitionRevision, 10), "burn", sampleBucketLimit(rangeStart, rangeEnd, cadence))
		if err != nil {
			return projection.Detail{}, err
		}
	}
	attainmentSamples, resolution, reduced, err := attainment(ctx, base, rangeStart, rangeEnd, cadence, strconv.FormatInt(row.DefinitionRevision, 10))
	if err != nil {
		return projection.Detail{}, err
	}
	complianceSeries, complianceSummary, err := daily(ctx, base, rangeStart, rangeEnd, effectiveAt,
		uuid.UUID(row.ID.Bytes), strconv.FormatInt(row.DefinitionRevision, 10), sli.NormalizeDecimal(row.Target), window, cadence)
	if err != nil {
		return projection.Detail{}, err
	}
	evaluationID, err := uuid.NewRandom()
	if err != nil {
		return projection.Detail{}, errors.New("storage: operational evaluation identifier unavailable")
	}
	result.EvaluationId, result.SnapshotKind = evaluationID, "current_operational_read"
	result.Context = projection.Source{SliId: uuid.UUID(contextRow.SliID.Bytes), SliName: contextRow.SliName, SliDisplayName: contextRow.SliDisplayName,
		DatasourceId: uuid.UUID(contextRow.DatasourceID.Bytes), DatasourceDisplayName: contextRow.DatasourceDisplayName,
		MeasurementRevision: strconv.FormatInt(contextRow.MeasurementRevision, 10), PollingIntervalSeconds: int(contextRow.PollingIntervalSeconds),
		SettlingDelaySeconds: int(contextRow.SettlingDelaySeconds), GoodQuery: contextRow.GoodQuery, TotalQuery: contextRow.TotalQuery}
	result.Range = projection.Range{RequestedStart: rangeStart, RequestedEnd: rangeEnd, EffectiveStart: rangeStart, EffectiveEnd: rangeEnd,
		SourceCadenceSeconds: int(row.CadenceSeconds), ResolutionSeconds: int(resolution / time.Second), Reduced: reduced,
		MaxSamplesPerSeries: projection.SeriesLimit, BucketBounds: "half_open"}
	result.AttainmentSeries = projection.Series{Kind: "attainment", Samples: attainmentSamples}
	result.BudgetSeries = projection.Series{Kind: "rolling_budget", Samples: budgetSamples}
	result.BurnSeries = projection.Series{Kind: "burn", BurnWindowSeconds: new(input.BurnWindow), Samples: burnSamples}
	result.ComplianceSeries, result.ComplianceSummary = complianceSeries, complianceSummary
	if reader := input.retainedReader; reader != nil && reader.pending {
		result.HistoryPreparation = &struct {
			Failed       bool  `json:"failed"`
			ReadySeconds int64 `json:"ready_seconds"`
			TotalSeconds int64 `json:"total_seconds"`
		}{Failed: reader.failed, ReadySeconds: reader.readySeconds, TotalSeconds: max(1, reader.totalSeconds)}
	}
	return result, nil
}
