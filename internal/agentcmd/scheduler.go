package agentcmd

import (
	"context"
	"time"

	"github.com/almanac-slo/almanac/internal/agentprotocol"
	"github.com/almanac-slo/almanac/internal/sli"
)

func (r *collectionRunner) schedule(ctx context.Context) {
	defer r.reportLosses(true)
	for {
		r.dispatchDue(ctx)
		r.reportLosses(false)
		timer := time.NewTimer(r.nextScheduleDelay())
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-r.scheduleNotify:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (r *collectionRunner) nextScheduleDelay() time.Duration {
	now := r.client.currentServerTime().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	delay := time.Minute
	if r.paused || !r.clockSafe || now.IsZero() || !r.lease.ValidUntil.After(now) || !r.lease.ValidFrom.Before(now.Add(time.Minute)) || len(r.active) >= maxCollectionQueries {
		return delay
	}
	for _, current := range r.slis {
		key := collectionKey(current)
		assignment, grant := r.eligibleLocked(current, now)
		if grant == nil || r.activeSources[current.DatasourceID] >= r.liveDatasourceCapacity(current.DatasourceID) {
			continue
		}
		end := r.nextIntervalEnd[key]
		if end.IsZero() {
			continue
		}
		due := end.Add(time.Duration(assignment.SettlingDelaySeconds) * time.Second)
		if !r.initialPending[key] {
			due = due.Add(sli.DispatchPhase(current.SLIID, assignment.PollingIntervalSeconds))
		}
		delay = min(delay, max(0, due.Sub(now)))
	}
	return delay
}

// The caller holds r.mu while accounting for live and historical requests.
func (r *collectionRunner) liveDatasourceCapacity(id string) int {
	if r.historicalSource == id {
		return maxCollectionPerSource - 1
	}
	return maxCollectionPerSource
}

func (r *collectionRunner) signalSchedule() {
	select {
	case r.scheduleNotify <- struct{}{}:
	default:
	}
}

func (r *collectionRunner) dispatchDue(ctx context.Context) {
	now := r.client.currentServerTime().UTC().Truncate(time.Microsecond)
	if now.IsZero() {
		return
	}
	r.mu.Lock()
	definitions := r.reserveDueLocked(ctx, now)
	launch := r.launchCollection
	workers := r.workers
	r.mu.Unlock()
	for _, definition := range definitions {
		go func(definition collectionDefinition) {
			if workers != nil {
				defer workers.Done()
			}
			defer r.releaseCollection(definition)
			if launch != nil {
				launch(definition.ctx, definition)
				return
			}
			r.collect(definition.ctx, definition)
		}(definition)
	}
}

func (r *collectionRunner) releaseCollection(definition collectionDefinition) {
	r.mu.Lock()
	if active, exists := r.active[definition.key]; exists && active.reservation == definition.reservation {
		active.cancel()
		delete(r.active, definition.key)
		if r.activeSources[active.datasource] > 1 {
			r.activeSources[active.datasource]--
		} else {
			delete(r.activeSources, active.datasource)
		}
		close(active.done)
	}
	r.mu.Unlock()
	r.signalSchedule()
}

func nextIntervalEnd(now, effectiveFrom time.Time, cadenceSeconds int) time.Time {
	cadence := int64(cadenceSeconds) * 1_000_000
	nowMicro := now.UTC().UnixMicro()
	next := (nowMicro/cadence + 1) * cadence
	activationEnd := effectiveFrom.UTC().UnixMicro() + cadence
	if next < activationEnd {
		next = activationEnd
	}
	return time.UnixMicro(next).UTC()
}

// Both wakeup and reservation use the same grant and transition checks.
func (r *collectionRunner) eligibleLocked(current agentprotocol.SLICollection, now time.Time) (agentprotocol.DatasourceAssignment, *agentprotocol.MeasurementGrant) {
	key := collectionKey(current)
	assignment, exists := r.assignments[current.DatasourceID]
	if _, alreadyActive := r.active[key]; alreadyActive {
		return assignment, nil
	}

	if !exists || assignment.DatasourceVersion != current.DatasourceVersion {
		return assignment, nil
	}
	if r.snapshotRevision != "" && r.snapshotRevision != r.lease.ConfigurationRevision && !r.transitionAllowed[key] {
		return assignment, nil
	}
	grant := measurementGrant(r.lease, current.SLIID, current.MeasurementRevision)
	if grant == nil {
		return assignment, nil
	}
	if grant.LastAttemptedIntervalEnd != nil && (grant.LastAttemptedIntervalEnd.UnixMicro()%(int64(assignment.PollingIntervalSeconds)*1_000_000) != 0 || grant.LastAttemptedIntervalEnd.After(now.Add(-time.Duration(assignment.SettlingDelaySeconds)*time.Second))) {
		return assignment, nil
	}
	return assignment, grant
}

func (r *collectionRunner) reserveDueLocked(ctx context.Context, now time.Time) []collectionDefinition {
	if r.paused || !r.clockSafe || len(r.slis) == 0 ||
		!r.lease.ValidUntil.After(now) || !r.lease.ValidFrom.Before(now.Add(time.Minute)) {
		return nil
	}
	definitions := make([]collectionDefinition, 0)
	type candidate struct {
		current    agentprotocol.SLICollection
		assignment agentprotocol.DatasourceAssignment
		end        time.Time
	}
	candidates := make([]candidate, 0, len(r.slis))
	start := 0
	for i, current := range r.slis {
		if collectionKey(current) > r.lastScheduled {
			start = i
			break
		}
	}
	for i := range len(r.slis) {
		current := r.slis[(start+i)%len(r.slis)]
		key := collectionKey(current)
		assignment, grant := r.eligibleLocked(current, now)
		if grant == nil {
			continue
		}
		end := r.nextIntervalEnd[key]
		if end.IsZero() {
			cadence := time.Duration(assignment.PollingIntervalSeconds) * time.Second
			end = current.EffectiveFrom.Add(cadence)
			settled := now.Add(-time.Duration(assignment.SettlingDelaySeconds) * time.Second)
			if !settled.Before(end) {
				end = end.Add((settled.Sub(end) / cadence) * cadence)
			}
			if grant.LastAttemptedIntervalEnd != nil {
				afterLast := grant.LastAttemptedIntervalEnd.Add(cadence)
				if end.Before(afterLast) {
					end = afterLast
				}
			} else {
				r.initialPending[key] = true
			}
			r.nextIntervalEnd[key] = end
		}
		readyAt := end.Add(time.Duration(assignment.SettlingDelaySeconds) * time.Second)
		if now.Before(readyAt) {
			continue
		}
		cadence := time.Duration(assignment.PollingIntervalSeconds) * time.Second
		if now.Sub(readyAt) >= cadence {
			missed := int64(now.Sub(readyAt) / cadence)
			first := end.Add(-cadence)
			last := first.Add(time.Duration(missed-1) * cadence)
			r.recordMissedLocked(uint64(missed), first, last)
			end = end.Add(time.Duration(missed) * cadence)
			r.nextIntervalEnd[key] = end
			readyAt = end.Add(time.Duration(assignment.SettlingDelaySeconds) * time.Second)
		}
		if !r.initialPending[key] {
			readyAt = readyAt.Add(sli.DispatchPhase(current.SLIID, assignment.PollingIntervalSeconds))
		}
		if now.Before(readyAt) {
			continue
		}
		candidates = append(candidates, candidate{current, assignment, end})
	}
	for _, item := range candidates {
		if len(r.active) >= maxCollectionQueries {
			break
		}
		current, assignment, end := item.current, item.assignment, item.end
		key := collectionKey(current)
		if r.historicalSource == current.DatasourceID {
			r.cancelHistorical()
		}
		if r.activeSources[current.DatasourceID] >= r.liveDatasourceCapacity(current.DatasourceID) {
			continue
		}
		lease := r.lease
		collectionCtx, cancel := context.WithCancel(ctx)
		r.nextReservation++
		reservation := r.nextReservation
		r.active[key] = activeCollection{reservation: reservation, cancel: cancel, datasource: current.DatasourceID, done: make(chan struct{})}
		r.activeSources[current.DatasourceID]++
		r.lastScheduled = key
		delete(r.initialPending, key)
		cadence := time.Duration(assignment.PollingIntervalSeconds) * time.Second
		r.nextIntervalEnd[key] = end.Add(cadence)
		definitions = append(definitions, collectionDefinition{sli: current, assignment: assignment, lease: lease,
			agentID: lease.AgentID, intervalEnd: end, key: key, reservation: reservation, ctx: collectionCtx,
			leaseDeadline: r.leaseDeadline})
		if r.workers != nil {
			r.workers.Add(1)
		}
	}
	return definitions
}
