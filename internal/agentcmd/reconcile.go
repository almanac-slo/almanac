package agentcmd

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/almanac-slo/almanac/internal/agentprotocol"
	"github.com/almanac-slo/almanac/internal/telemetry"
	"github.com/coder/websocket"
)

func (c *client) reconcile(ctx context.Context, conn *websocket.Conn) error {
	ctx, span := telemetry.Tracer().Start(ctx, "agent.configuration.reconcile")
	defer span.End()
	u, _ := url.Parse(c.opts.backendURL)
	u.Path = "/api/agent/v1/configuration"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusServiceUnavailable {
		c.configurationPending = true
		if c.protocol == agentprotocol.ProtocolV2 && c.revision == "0" && c.pending == nil {
			return c.prepareHeartbeat()
		}
		if c.collections != nil && c.protocol != agentprotocol.ProtocolV2 {
			c.collections.SetPaused(true)
		}
		return nil
	}
	if response.StatusCode != http.StatusOK {
		return errors.New("configuration fetch failed")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, agentprotocol.MaxConfigurationBytes+1))
	if err != nil || len(body) > agentprotocol.MaxConfigurationBytes {
		return errors.New("configuration snapshot is invalid")
	}
	snapshot, err := agentprotocol.DecodeConfigurationSnapshot(body)
	if err != nil || snapshot.AgentID != c.lease.AgentID {
		return errors.New("configuration snapshot does not match execution lease")
	}
	wantETag := `"agent-config:` + snapshot.AgentID + `:` + snapshot.ConfigurationRevision + `"`
	if response.Header.Get("ETag") != wantETag {
		return errors.New("configuration validator is invalid")
	}
	if err := c.applyConfiguration(ctx, snapshot); err != nil {
		return err
	}
	messageID, err := newMessageID()
	if err != nil {
		return err
	}
	applied := agentprotocol.Envelope[agentprotocol.ConfigurationApplied]{Kind: agentprotocol.KindConfigurationApplied, MessageID: messageID, SessionGeneration: c.generation,
		Payload: agentprotocol.ConfigurationApplied{ConfigurationRevision: snapshot.ConfigurationRevision}}
	writeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := writeJSON(writeCtx, conn, applied); err != nil {
		return err
	}
	c.revision = snapshot.ConfigurationRevision
	c.desiredRevision = ""
	c.configurationPending = false
	c.assignments = append([]agentprotocol.DatasourceAssignment{}, snapshot.Assignments...)
	c.slis = append([]agentprotocol.SLICollection{}, snapshot.SLIs...)
	if c.collections != nil {
		c.collections.SetLease(c.lease)
	}
	return nil
}

func unchangedTransitionPairs(previous, next agentprotocol.ConfigurationSnapshot) (map[string]bool, error) {
	if previous.AgentID != next.AgentID || next.Validate() != nil {
		return nil, errors.New("invalid transition configuration")
	}
	assignments := make(map[string]agentprotocol.DatasourceAssignment, len(previous.Assignments))
	for _, a := range previous.Assignments {
		assignments[a.DatasourceID] = a
	}
	definitions := make(map[string]agentprotocol.SLICollection, len(previous.SLIs))
	for _, def := range previous.SLIs {
		definitions[def.SLIID] = def
	}
	nextAssignments := make(map[string]agentprotocol.DatasourceAssignment, len(next.Assignments))
	for _, a := range next.Assignments {
		nextAssignments[a.DatasourceID] = a
	}
	allowed := make(map[string]bool)
	for _, def := range next.SLIs {
		old, exists := definitions[def.SLIID]
		if !exists {
			continue
		}
		previousAssignment, nextAssignment := assignments[old.DatasourceID], nextAssignments[def.DatasourceID]
		if old == def && previousAssignment == nextAssignment {
			allowed[collectionKey(def)] = true
			continue
		}
		// Reassignment changes resource version and ownership start. Withhold
		// changed pairs until a matching grant arrives.
		previousAssignment.DatasourceVersion = nextAssignment.DatasourceVersion
		old.DatasourceVersion = def.DatasourceVersion
		old.EffectiveFrom = def.EffectiveFrom
		if old != def || previousAssignment != nextAssignment {
			return nil, errors.New("transition changed an existing collection")
		}
	}
	return allowed, nil
}

func retainBaselineAuthorized(allowed map[string]bool, baseline, next agentprotocol.ConfigurationSnapshot) {
	oldSLIs := make(map[string]agentprotocol.SLICollection, len(baseline.SLIs))
	oldAssignments := make(map[string]agentprotocol.DatasourceAssignment, len(baseline.Assignments))
	newAssignments := make(map[string]agentprotocol.DatasourceAssignment, len(next.Assignments))
	for _, value := range baseline.SLIs {
		oldSLIs[value.SLIID] = value
	}
	for _, value := range baseline.Assignments {
		oldAssignments[value.DatasourceID] = value
	}
	for _, value := range next.Assignments {
		newAssignments[value.DatasourceID] = value
	}
	for _, value := range next.SLIs {
		old, exists := oldSLIs[value.SLIID]
		if !exists || old != value || oldAssignments[value.DatasourceID] != newAssignments[value.DatasourceID] {
			delete(allowed, collectionKey(value))
		}
	}
}

// Drain superseded work before acknowledging a snapshot to the backend.
func (c *client) applyConfiguration(ctx context.Context, snapshot agentprotocol.ConfigurationSnapshot) error {
	var err error
	var transitionAllowed map[string]bool
	transition := snapshot.ConfigurationRevision != c.lease.ConfigurationRevision
	if transition {
		if c.protocol != agentprotocol.ProtocolV2 || c.revision == "" || revisionAfter(c.lease.ConfigurationRevision, snapshot.ConfigurationRevision) {
			return errors.New("configuration snapshot does not match execution lease")
		}
		current := agentprotocol.ConfigurationSnapshot{AgentID: c.lease.AgentID, ConfigurationRevision: c.revision, Assignments: c.assignments, SLIs: c.slis}
		if c.leaseBaseline == nil {
			if c.revision != c.lease.ConfigurationRevision {
				return errors.New("previous configuration is not authorized")
			}
			c.leaseBaseline = &current
		}
		if agentprotocol.ValidateSnapshotLease(*c.leaseBaseline, c.lease) != nil {
			return errors.New("previous configuration is not authorized")
		}
		transitionAllowed, err = unchangedTransitionPairs(current, snapshot)
		if err != nil {
			return err
		}
		retainBaselineAuthorized(transitionAllowed, *c.leaseBaseline, snapshot)
	} else if agentprotocol.ValidateSnapshotLease(snapshot, c.lease) != nil {
		return errors.New("configuration snapshot does not match execution lease")
	} else {
		c.leaseBaseline = nil
	}
	drainCtx, cancelDrain := context.WithTimeout(ctx, 5*time.Second)
	defer cancelDrain()
	if c.diagnostics != nil {
		if err := c.diagnostics.reconcileAssignmentsAndDrain(drainCtx, snapshot.Assignments); err != nil {
			return err
		}
	}
	if c.collections != nil {
		var err error
		if transition {
			err = c.collections.SetTransitionConfigurationAndDrain(drainCtx, snapshot, transitionAllowed)
		} else {
			err = c.collections.SetConfigurationAndDrain(drainCtx, snapshot)
		}
		if err != nil {
			return err
		}
		c.collections.SetLease(c.lease)
	}
	return nil
}
