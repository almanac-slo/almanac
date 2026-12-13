package storage

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"

	"github.com/almanac-slo/almanac/internal/agentprotocol"
	"github.com/almanac-slo/almanac/internal/sourcesecret"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func ensureAgentConfiguration(ctx context.Context, queries *dbgen.Queries, agentID pgtype.UUID, createdAt time.Time) (dbgen.GetAgentConfigurationRow, error) {
	snapshot, err := encodeDatasourceConfigurationSnapshot(agentID.String(), 1, []agentprotocol.DatasourceAssignment{})
	if err != nil {
		return dbgen.GetAgentConfigurationRow{}, err
	}
	if err := queries.EnsureAgentConfiguration(ctx, dbgen.EnsureAgentConfigurationParams{
		AgentID: agentID, Snapshot: snapshot, CreatedAt: timestamp(createdAt),
	}); err != nil {
		return dbgen.GetAgentConfigurationRow{}, err
	}
	return queries.GetAgentConfiguration(ctx, agentID)
}

func RecordAgentConfigurationApplied(ctx context.Context, databaseURL, credentialID string, credentialVerifier, resumeVerifier [32]byte, generation, revision int64, clock func() time.Time, runtime *Runtime) error {
	return RecordAgentConfigurationAppliedProtocol(ctx, databaseURL, credentialID, credentialVerifier, resumeVerifier, generation, revision, agentprotocol.ProtocolV1, clock, runtime)
}

func RecordAgentConfigurationAppliedProtocol(ctx context.Context, databaseURL, credentialID string, credentialVerifier, resumeVerifier [32]byte, generation, revision int64, protocol string, clock func() time.Time, runtime *Runtime) error {
	credentialUUID, valid := canonicalUUID(credentialID)
	if !valid || generation <= 0 || revision <= 0 || clock == nil || (protocol != agentprotocol.ProtocolV1 && protocol != agentprotocol.ProtocolV2) {
		return ErrAgentOwnershipInput
	}
	state, err := beginAgentOwnershipTransaction(ctx, databaseURL, credentialUUID, credentialVerifier, runtime)
	if err != nil {
		return err
	}
	defer closeAgentOwnershipTransaction(state)
	owner, err := state.queries.LockLatestAgentOwnership(ctx, state.agentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAgentOwnershipDenied
	}
	if err != nil {
		return operationError(ctx, "storage: agent applied configuration owner lookup failed", err)
	}
	now := normalizedAgentNow(clock)
	if !currentAgentCredentialValid(state.installation, state.agent.Enabled, state.credential, credentialVerifier, now) {
		return ErrInvalidAgentCredential
	}
	if owner.Generation != generation || !now.Before(owner.ExpiresAt.Time) || subtle.ConstantTimeCompare(owner.ResumeVerifier, resumeVerifier[:]) != 1 {
		return ErrAgentOwnershipDenied
	}
	configuration, err := state.queries.GetAgentConfiguration(ctx, state.agentID)
	if err != nil || revision > configuration.Revision {
		return errors.Join(ErrAgentOwnershipDenied, err)
	}
	if revision != configuration.Revision {
		if protocol != agentprotocol.ProtocolV2 {
			return ErrAgentOwnershipDenied
		}
		known, knownErr := state.queries.AgentConfigurationRevisionExists(ctx, dbgen.AgentConfigurationRevisionExistsParams{AgentID: state.agentID, Revision: revision})
		if knownErr != nil || !known {
			return errors.Join(ErrAgentOwnershipDenied, knownErr)
		}
	}
	updated, err := state.queries.UpdateAgentAppliedConfiguration(ctx, dbgen.UpdateAgentAppliedConfigurationParams{
		AppliedConfigurationRevision: revision, ReceivedAt: timestamp(now), AgentID: state.agentID, Generation: generation,
	})
	if err != nil {
		return operationError(ctx, "storage: agent applied configuration update failed", err)
	}
	if updated != 1 {
		return ErrAgentOwnershipDenied
	}
	if err := completeAcknowledgedDatasourceReassignments(ctx, state.queries, state.agentID, revision, generation, now); err != nil {
		return operationError(ctx, "storage: datasource configuration acknowledgement failed", err)
	}
	if protocol == agentprotocol.ProtocolV2 {
		if _, err := state.queries.DeleteAcknowledgedAgentHandoffConfiguration(ctx, dbgen.DeleteAcknowledgedAgentHandoffConfigurationParams{AgentID: state.agentID, Revision: revision}); err != nil {
			return operationError(ctx, "storage: handoff configuration acknowledgment failed", err)
		}
		if _, err := state.queries.MarkDatasourceReassignmentDrained(ctx, dbgen.MarkDatasourceReassignmentDrainedParams{SourceAgentID: state.agentID, RemovalRevision: revision, DrainedAt: timestamp(now)}); err != nil {
			return operationError(ctx, "storage: datasource drain acknowledgment failed", err)
		}
	}
	if revision == configuration.Revision {
		if err := reconcilePendingSliActivation(ctx, state.queries, state.agentID, revision, now); err != nil {
			return operationError(ctx, "storage: SLI activation reconciliation failed", err)
		}
	}
	if err := state.tx.Commit(ctx); err != nil {
		return operationError(ctx, "storage: agent applied configuration commit failed", err)
	}
	return nil
}

func RecordAgentConfigurationFailed(ctx context.Context, databaseURL, credentialID string, credentialVerifier, resumeVerifier [32]byte, generation, revision int64, failureCode string, clock func() time.Time, runtime *Runtime) error {
	credentialUUID, valid := canonicalUUID(credentialID)
	if !valid || generation <= 0 || revision <= 0 || clock == nil ||
		(failureCode != "invalid_snapshot" && failureCode != "incompatible" && failureCode != "apply_failed") {
		return ErrAgentOwnershipInput
	}
	state, err := beginAgentOwnershipTransaction(ctx, databaseURL, credentialUUID, credentialVerifier, runtime)
	if err != nil {
		return err
	}
	defer closeAgentOwnershipTransaction(state)
	owner, err := state.queries.LockLatestAgentOwnership(ctx, state.agentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAgentOwnershipDenied
	}
	if err != nil {
		return operationError(ctx, "storage: agent configuration failure owner lookup failed", err)
	}
	now := normalizedAgentNow(clock)
	if !currentAgentCredentialValid(state.installation, state.agent.Enabled, state.credential, credentialVerifier, now) {
		return ErrInvalidAgentCredential
	}
	if owner.Generation != generation || !now.Before(owner.ExpiresAt.Time) || subtle.ConstantTimeCompare(owner.ResumeVerifier, resumeVerifier[:]) != 1 {
		return ErrAgentOwnershipDenied
	}
	updated, err := state.queries.RecordAgentConfigurationFailed(ctx, dbgen.RecordAgentConfigurationFailedParams{
		ConfigurationFailureCode:    pgtype.Text{String: failureCode, Valid: true},
		FailedConfigurationRevision: pgtype.Int8{Int64: revision, Valid: true},
		ReceivedAt:                  timestamp(now), AgentID: state.agentID, Generation: generation,
	})
	if err != nil {
		return operationError(ctx, "storage: agent configuration failure update failed", err)
	}
	if updated != 1 {
		return ErrAgentOwnershipDenied
	}
	if err := state.tx.Commit(ctx); err != nil {
		return operationError(ctx, "storage: agent configuration failure commit failed", err)
	}
	return nil
}

type AgentConfigurationSnapshot struct {
	AgentID  string
	Revision int64
	Snapshot []byte
	Pending  bool
}

func ReadCurrentAgentConfiguration(ctx context.Context, databaseURL, credentialID string, credentialVerifier [32]byte, clock func() time.Time, adapters ...*sourcesecret.Adapter) (AgentConfigurationSnapshot, error) {
	return ReadCurrentAgentConfigurationWithRuntime(ctx, databaseURL, credentialID, credentialVerifier, clock, nil, adapters...)
}

func ReadCurrentAgentConfigurationWithRuntime(ctx context.Context, databaseURL, credentialID string, credentialVerifier [32]byte, clock func() time.Time, runtime *Runtime, adapters ...*sourcesecret.Adapter) (AgentConfigurationSnapshot, error) {
	credentialUUID, valid := canonicalUUID(credentialID)
	if !valid || clock == nil {
		return AgentConfigurationSnapshot{}, ErrAgentOwnershipInput
	}
	state, err := beginAgentOwnershipTransaction(ctx, databaseURL, credentialUUID, credentialVerifier, runtime)
	if err != nil {
		return AgentConfigurationSnapshot{}, err
	}
	defer closeAgentOwnershipTransaction(state)
	owner, err := state.queries.LockLatestAgentOwnership(ctx, state.agentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentConfigurationSnapshot{}, ErrAgentOwnershipDenied
	}
	if err != nil {
		return AgentConfigurationSnapshot{}, operationError(ctx, "storage: agent configuration owner lookup failed", err)
	}
	now := normalizedAgentNow(clock)
	if !currentAgentCredentialValid(state.installation, state.agent.Enabled, state.credential, credentialVerifier, now) || !now.Before(owner.ExpiresAt.Time) {
		return AgentConfigurationSnapshot{}, ErrInvalidAgentCredential
	}
	grant, err := state.queries.GetAgentExecutionGrantBySequence(ctx, dbgen.GetAgentExecutionGrantBySequenceParams{
		AgentID: state.agentID, Generation: owner.Generation, RenewalSequence: owner.RenewalSequence,
	})
	if err != nil || !owner.CurrentLeaseID.Valid || owner.CurrentLeaseID.String != grant.LeaseID {
		return AgentConfigurationSnapshot{}, errors.Join(ErrAgentOwnershipDenied, err)
	}
	configuration, err := ensureAgentConfiguration(ctx, state.queries, state.agentID, owner.AcquiredAt.Time.UTC())
	if err != nil {
		return AgentConfigurationSnapshot{}, operationError(ctx, "storage: agent configuration read failed", err)
	}
	if grant.ConfigurationRevision > configuration.Revision {
		return AgentConfigurationSnapshot{}, ErrAgentOwnershipDenied
	}
	if grant.ConfigurationRevision < configuration.Revision {
		runtime, runtimeErr := state.queries.GetAgentRuntimeStatus(ctx, state.agentID)
		transitionRevision, transitionErr := state.queries.GetAgentHandoffConfiguration(ctx, state.agentID)
		if runtimeErr != nil && !errors.Is(runtimeErr, pgx.ErrNoRows) {
			return AgentConfigurationSnapshot{}, runtimeErr
		}
		if transitionErr != nil && !errors.Is(transitionErr, pgx.ErrNoRows) {
			return AgentConfigurationSnapshot{}, transitionErr
		}
		if runtimeErr != nil || transitionErr != nil || runtime.Protocol != agentprotocol.ProtocolV2 || transitionRevision != configuration.Revision {
			if err := state.tx.Commit(ctx); err != nil {
				return AgentConfigurationSnapshot{}, operationError(ctx, "storage: pending agent configuration read commit failed", err)
			}
			return AgentConfigurationSnapshot{AgentID: state.agentID.String(), Revision: configuration.Revision, Pending: true}, nil
		}
	}
	var adapter *sourcesecret.Adapter
	if len(adapters) > 1 {
		return AgentConfigurationSnapshot{}, ErrAgentOwnershipInput
	}
	if len(adapters) == 1 {
		adapter = adapters[0]
	}
	installationID, err := loadInstallationID(ctx, state.tx)
	if err != nil {
		return AgentConfigurationSnapshot{}, operationError(ctx, "storage: agent datasource installation lookup failed", err)
	}
	snapshotBytes, err := buildDatasourceConfigurationSnapshot(ctx, state.queries, installationID, state.agentID, configuration.Revision, adapter)
	if err != nil {
		return AgentConfigurationSnapshot{}, err
	}
	if err := state.tx.Commit(ctx); err != nil {
		return AgentConfigurationSnapshot{}, operationError(ctx, "storage: agent configuration read commit failed", err)
	}
	return AgentConfigurationSnapshot{AgentID: state.agentID.String(), Revision: configuration.Revision, Snapshot: snapshotBytes}, nil
}
