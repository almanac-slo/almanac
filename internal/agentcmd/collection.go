package agentcmd

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/almanac-slo/almanac/internal/agentprotocol"
	"github.com/almanac-slo/almanac/internal/prometheus"
	"github.com/almanac-slo/almanac/internal/sli"
	"go.opentelemetry.io/otel/trace"
)

const (
	maxCollectionQueries   = 8
	maxCollectionPerSource = 4
	maxLiveSubmissions     = 2
	maxLiveResultBytes     = 64 << 20
	maxUploadBatchItems    = 32
	maxCollectionQueryTime = 20 * time.Second
	collectionRetryMax     = 30 * time.Second
)

type collectionRunner struct {
	client *client

	mu                sync.Mutex
	assignments       map[string]agentprotocol.DatasourceAssignment
	sources           map[string]*prometheus.Client
	slis              []agentprotocol.SLICollection
	lease             agentprotocol.Lease
	leaseDeadline     time.Time
	clockSafe         bool
	paused            bool
	snapshotRevision  string
	transitionAllowed map[string]bool
	nextIntervalEnd   map[string]time.Time
	initialPending    map[string]bool
	active            map[string]activeCollection
	activeSources     map[string]int
	historicalSource  string
	cancelHistorical  context.CancelFunc

	liveBuffer
	lastAttempt      *time.Time
	lastSuccess      *time.Time
	notify           chan struct{}
	scheduleNotify   chan struct{}
	lastScheduled    string
	root             context.Context
	workers          *sync.WaitGroup
	launchCollection func(context.Context, collectionDefinition)
	nextReservation  uint64
}

type activeCollection struct {
	reservation uint64
	cancel      context.CancelFunc
	datasource  string
	done        chan struct{}
}

type collectionDefinition struct {
	traceContext  trace.SpanContext
	sli           agentprotocol.SLICollection
	assignment    agentprotocol.DatasourceAssignment
	lease         agentprotocol.Lease
	agentID       string
	intervalEnd   time.Time
	key           string
	reservation   uint64
	ctx           context.Context
	leaseDeadline time.Time
}

func newCollectionRunner(agent *client) *collectionRunner {
	return &collectionRunner{client: agent, assignments: make(map[string]agentprotocol.DatasourceAssignment), sources: make(map[string]*prometheus.Client),
		nextIntervalEnd: make(map[string]time.Time), initialPending: make(map[string]bool), active: make(map[string]activeCollection), activeSources: make(map[string]int),
		liveBuffer: liveBuffer{pending: make(map[string]*pendingLiveResult), losses: make(map[string]uint64), lossLogger: slog.Default()}, notify: make(chan struct{}, 1), scheduleNotify: make(chan struct{}, 1), clockSafe: true}
}

func (r *collectionRunner) start(ctx context.Context, workers *sync.WaitGroup) {
	r.mu.Lock()
	r.root = ctx
	r.workers = workers
	r.mu.Unlock()
	workers.Go(func() { r.schedule(ctx) })
	for range maxLiveSubmissions {
		workers.Go(func() { r.upload(ctx) })
	}
}

func (r *collectionRunner) SetLease(lease agentprotocol.Lease) {
	r.mu.Lock()
	deadline, clockSafe := r.leaseDeadline, r.clockSafe
	r.mu.Unlock()
	r.SetLeaseAuthority(lease, deadline, clockSafe)
}

func (r *collectionRunner) SetLeaseAuthority(lease agentprotocol.Lease, deadline time.Time, clockSafe bool) {
	r.mu.Lock()
	r.lease = lease
	r.leaseDeadline = deadline
	r.clockSafe = clockSafe
	if !clockSafe {
		for _, active := range r.active {
			active.cancel()
		}
	}
	r.mu.Unlock()
	r.signal()
	r.signalSchedule()
}

func (r *collectionRunner) SetConfiguration(snapshot agentprotocol.ConfigurationSnapshot) {
	r.setConfiguration(snapshot, nil)
}

func (r *collectionRunner) SetConfigurationAndDrain(ctx context.Context, snapshot agentprotocol.ConfigurationSnapshot) error {
	removed := r.setConfiguration(snapshot, nil)
	for _, done := range removed {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (r *collectionRunner) SetTransitionConfigurationAndDrain(ctx context.Context, snapshot agentprotocol.ConfigurationSnapshot, allowed map[string]bool) error {
	removed := r.setConfiguration(snapshot, allowed)
	for _, done := range removed {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (r *collectionRunner) setConfiguration(snapshot agentprotocol.ConfigurationSnapshot, allowed map[string]bool) []<-chan struct{} {
	r.mu.Lock()
	removed := make([]<-chan struct{}, 0)
	assignments := make(map[string]agentprotocol.DatasourceAssignment, len(snapshot.Assignments))
	for _, assignment := range snapshot.Assignments {
		assignments[assignment.DatasourceID] = assignment
	}
	allowedNext := make(map[string]struct{}, len(snapshot.SLIs))
	for _, definition := range snapshot.SLIs {
		allowedNext[collectionKey(definition)] = struct{}{}
	}
	for key, active := range r.active {
		_, exists := allowedNext[key]
		if !exists || assignments[active.datasource] != r.assignments[active.datasource] || (allowed != nil && !allowed[key]) {
			active.cancel()
			removed = append(removed, active.done)
		}
	}
	for id, source := range r.sources {
		assignment, exists := assignments[id]
		if !exists || assignment != r.assignments[id] {
			source.CloseIdleConnections()
			delete(r.sources, id)
		}
	}
	for key := range r.nextIntervalEnd {
		_, exists := allowedNext[key]
		if !exists || (allowed != nil && !allowed[key]) {
			delete(r.nextIntervalEnd, key)
			delete(r.initialPending, key)
		}
	}
	r.snapshotRevision = snapshot.ConfigurationRevision
	r.transitionAllowed = allowed
	r.assignments = assignments
	r.slis = append([]agentprotocol.SLICollection(nil), snapshot.SLIs...)
	slices.SortFunc(r.slis, func(a, b agentprotocol.SLICollection) int { return cmp.Compare(collectionKey(a), collectionKey(b)) })
	r.paused = false
	r.mu.Unlock()
	r.signal()
	r.signalSchedule()
	return removed
}

func (r *collectionRunner) SetPaused(paused bool) {
	r.mu.Lock()
	r.paused = paused
	r.mu.Unlock()
	r.signal()
	r.signalSchedule()
}

func (r *collectionRunner) Heartbeat() (progress string, lastAttempt, lastSuccess, nextExpected *time.Time) {
	if r == nil {
		return "not_started", nil, nil, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	progress = "idle"
	if len(r.active) > 0 || len(r.pending) > 0 {
		progress = "running"
	}
	if len(r.slis) == 0 {
		progress = "not_started"
	}
	if r.lastAttempt != nil {
		value := *r.lastAttempt
		lastAttempt = &value
	}
	if r.lastSuccess != nil {
		value := *r.lastSuccess
		lastSuccess = &value
	}
	for _, definition := range r.slis {
		if next := r.nextIntervalEnd[collectionKey(definition)]; !next.IsZero() {
			assignment := r.assignments[definition.DatasourceID]
			expected := next.Add(time.Duration(assignment.SettlingDelaySeconds) * time.Second)
			if !r.initialPending[collectionKey(definition)] {
				expected = expected.Add(sli.DispatchPhase(definition.SLIID, assignment.PollingIntervalSeconds))
			}
			if nextExpected == nil || expected.Before(*nextExpected) {
				nextExpected = &expected
			}
		}
	}
	return progress, lastAttempt, lastSuccess, nextExpected
}

func hasGrant(lease agentprotocol.Lease, sliID, revision string) bool {
	return measurementGrant(lease, sliID, revision) != nil
}

func measurementGrant(lease agentprotocol.Lease, sliID, revision string) *agentprotocol.MeasurementGrant {
	for i := range lease.AllowedMeasurements {
		grant := &lease.AllowedMeasurements[i]
		if grant.SLIID == sliID && grant.MeasurementRevision == revision {
			return grant
		}
	}
	return nil
}

func collectionKey(definition agentprotocol.SLICollection) string {
	return definition.SLIID + ":" + definition.MeasurementRevision
}
