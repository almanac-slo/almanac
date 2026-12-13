package agentcmd

import (
	"errors"
	"math"
	"sync"
	"time"

	"github.com/almanac-slo/almanac/internal/agentprotocol"
)

type serverClockEstimate struct {
	mu              sync.RWMutex
	serverTime      time.Time
	serverTimeUpper time.Time
	serverAt        time.Time
}

func (c *client) setServerTime(serverTime time.Time) {
	now := time.Now()
	c.setServerTimeAt(serverTime, now, now)
}

func (c *client) setServerTimeAt(serverTime, sentAt, receivedAt time.Time) {
	if c.serverClock == nil {
		c.serverClock = &serverClockEstimate{}
	}
	// The response timestamp is a lower bound when anchored at local receipt,
	// which keeps interval settling from starting early. The upper bound
	// accounts for the observed round trip when checking time limits.
	conservative := serverTime.Add(receivedAt.Sub(sentAt))
	c.serverClock.mu.Lock()
	c.serverClock.serverTime = serverTime
	c.serverClock.serverTimeUpper = conservative
	c.serverClock.serverAt = receivedAt
	c.serverClock.mu.Unlock()
}

func (c *client) serverClockTime() time.Time {
	if c.serverClock == nil {
		return time.Time{}
	}
	c.serverClock.mu.RLock()
	defer c.serverClock.mu.RUnlock()
	return c.serverClock.serverTime
}

func (c *client) currentServerTime() time.Time {
	return c.serverTimeAt(time.Now())
}

func (c *client) serverTimeAt(localTime time.Time) time.Time {
	if c.serverClock == nil {
		return time.Time{}
	}
	c.serverClock.mu.RLock()
	defer c.serverClock.mu.RUnlock()
	return c.serverClock.serverTime.Add(localTime.Sub(c.serverClock.serverAt))
}

func (c *client) serverTimeUpperBoundAt(localTime time.Time) time.Time {
	if c.serverClock == nil {
		return time.Time{}
	}
	c.serverClock.mu.RLock()
	defer c.serverClock.mu.RUnlock()
	serverTime := c.serverClock.serverTimeUpper
	if serverTime.IsZero() {
		serverTime = c.serverClock.serverTime
	}
	return serverTime.Add(localTime.Sub(c.serverClock.serverAt))
}

func leaseDeadlineFrom(lease agentprotocol.Lease, serverAtSend, sentAt time.Time) (time.Time, error) {
	if sentAt.IsZero() || serverAtSend.IsZero() || !lease.ValidUntil.After(serverAtSend) {
		return time.Time{}, errors.New("lease bounds do not establish remaining validity")
	}
	return sentAt.Add(lease.ValidUntil.Sub(serverAtSend)), nil
}

func leaseDeadlineFromResponse(lease agentprotocol.Lease, serverAtSend, sentAt, receivedAt time.Time) (time.Time, error) {
	if sentAt.IsZero() || receivedAt.Before(sentAt) || receivedAt.Sub(sentAt) > 5*time.Second {
		return time.Time{}, errors.New("lease response exceeded the safe round-trip window")
	}
	deadline, err := leaseDeadlineFrom(lease, serverAtSend, sentAt)
	if err != nil || !deadline.After(receivedAt) {
		return time.Time{}, errors.New("lease response leaves no conservative validity")
	}
	return deadline, nil
}

// A replay's latest round trip proves response freshness; the original send
// and its then-current server-time upper bound constrain the lease deadline.
func leaseDeadlineFromReplay(lease agentprotocol.Lease, originalServer, originalSend, latestSend, received time.Time) (time.Time, error) {
	if latestSend.IsZero() || latestSend.Before(originalSend) || received.Before(latestSend) || received.Sub(latestSend) > 5*time.Second {
		return time.Time{}, errors.New("lease replay response exceeded the safe round-trip window")
	}
	deadline, err := leaseDeadlineFrom(lease, originalServer, originalSend)
	if err != nil || !deadline.After(received) {
		return time.Time{}, errors.New("lease replay leaves no conservative validity")
	}
	return deadline, nil
}

func serverClockSkewed(serverTime, localTime time.Time) bool {
	delta := serverTime.Sub(localTime)
	if delta < 0 {
		delta = -delta
	}
	return delta > 5*time.Second
}

func (c *client) validateLease(lease agentprotocol.Lease, now time.Time) error {
	// The backend preserves the current grant interval across successful renewals;
	// if credential retirement would shorten it, renewal is denied. Update this
	// invariant together with storage semantics if a shorter renewal is introduced.
	if err := lease.Validate(); err != nil || lease.AgentID != c.agentID || lease.SessionGeneration != c.generation || lease.ConfigurationRevision != c.revision || lease.ValidFrom.After(now.Add(time.Minute)) || !lease.ValidUntil.After(now) ||
		(!c.lease.ValidUntil.IsZero() && lease.AgentID == c.lease.AgentID && lease.SessionGeneration == c.lease.SessionGeneration && lease.ValidUntil.Before(c.lease.ValidUntil)) {
		return errors.New("execution lease is invalid")
	}
	for _, grant := range lease.AllowedMeasurements {
		if grant.LastAttemptedIntervalEnd != nil && grant.LastAttemptedIntervalEnd.After(now) {
			return errors.New("execution lease cursor is in the future")
		}
	}
	if len(c.slis) != 0 && c.revision == lease.ConfigurationRevision {
		for _, grant := range lease.AllowedMeasurements {
			if grant.LastAttemptedIntervalEnd == nil {
				continue
			}
			for _, definition := range c.slis {
				if definition.SLIID != grant.SLIID || definition.MeasurementRevision != grant.MeasurementRevision {
					continue
				}
				for _, assignment := range c.assignments {
					if assignment.DatasourceID == definition.DatasourceID && (grant.LastAttemptedIntervalEnd.UnixMicro()%(int64(assignment.PollingIntervalSeconds)*1_000_000) != 0 || grant.LastAttemptedIntervalEnd.After(now.Add(-time.Duration(assignment.SettlingDelaySeconds)*time.Second))) {
						return errors.New("execution lease cursor is invalid")
					}
				}
			}
		}
	}
	return nil
}

// validateWelcomeSequence accepts unchanged renewal state or the one pending
// heartbeat whose acknowledgement may have been lost. It rejects unrelated
// backend progress and local state that cannot be reconciled by nonce replay.
func validateWelcomeSequence(current int64, pending *agentprotocol.Heartbeat, welcome int64) error {
	if current < 0 || welcome < current {
		return errors.New("renewal sequence regressed")
	}
	if pending == nil {
		if welcome != current {
			return errors.New("renewal sequence advanced without a pending heartbeat")
		}
		return nil
	}
	pendingSequence, err := parseDecimal(pending.RenewalSequence)
	if err != nil || pendingSequence != current || current == math.MaxInt64 || (welcome != current && welcome != current+1) {
		return errors.New("welcome does not match pending heartbeat")
	}
	return nil
}
