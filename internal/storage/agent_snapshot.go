package storage

import (
	"context"
	"encoding/json/v2"
	"strconv"

	"github.com/almanac-slo/almanac/internal/agentprotocol"
	"github.com/almanac-slo/almanac/internal/sourcesecret"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
	"github.com/jackc/pgx/v5/pgtype"
)

func buildDatasourceConfigurationSnapshot(ctx context.Context, queries *dbgen.Queries, installationID string, agentID pgtype.UUID, revision int64, adapter *sourcesecret.Adapter) ([]byte, error) {
	rows, err := queries.ListAgentConfigurationDatasources(ctx, dbgen.ListAgentConfigurationDatasourcesParams{
		AgentID: agentID, RowLimit: agentprotocol.MaxDatasourceAssignments + 1,
	})
	if err != nil {
		return nil, operationError(ctx, "storage: agent datasource configuration read failed", err)
	}
	if len(rows) > agentprotocol.MaxDatasourceAssignments {
		return nil, ErrDatasourceConfigurationTooLarge
	}
	assignments := make([]agentprotocol.DatasourceAssignment, 0, len(rows))
	for _, item := range rows {
		row := item.AlmanacDatasource
		row.Version = item.ConfigVersion
		assignment, assignmentErr := releaseDatasourceAssignment(installationID, row, adapter)
		if assignmentErr != nil {
			return nil, ErrAgentOwnershipDenied
		}
		assignments = append(assignments, assignment)
	}
	sliRows, err := queries.ListSliConfigurationForAgent(ctx, agentID)
	if err != nil {
		return nil, operationError(ctx, "storage: agent SLI configuration read failed", err)
	}
	slis := make([]agentprotocol.SLICollection, 0, len(sliRows))
	for _, row := range sliRows {
		slis = append(slis, agentprotocol.SLICollection{
			SLIID: row.SliID.String(), MeasurementRevision: strconv.FormatInt(row.MeasurementRevision, 10),
			DatasourceID: row.DatasourceID.String(), DatasourceVersion: strconv.FormatInt(row.DatasourceVersion, 10),
			MeasurementKind: agentprotocol.MeasurementKind(row.MeasurementKind), ComponentMode: agentprotocol.ComponentMode(row.ComponentMode),
			GoodQuery: row.GoodQuery, TotalQuery: row.TotalQuery, EffectiveFrom: row.EffectiveFrom.Time.UTC(),
		})
	}
	snapshotBytes, err := encodeAgentConfigurationSnapshot(uuidFromPG(agentID), revision, assignments, slis)
	if err != nil {
		return nil, err
	}
	if _, err := agentprotocol.DecodeConfigurationSnapshot(snapshotBytes); err != nil {
		return nil, ErrDatasourceConfigurationTooLarge
	}
	return snapshotBytes, nil
}

func encodeDatasourceConfigurationSnapshot(agentID string, revision int64, assignments []agentprotocol.DatasourceAssignment) ([]byte, error) {
	return encodeAgentConfigurationSnapshot(agentID, revision, assignments, []agentprotocol.SLICollection{})
}

func encodeAgentConfigurationSnapshot(agentID string, revision int64, assignments []agentprotocol.DatasourceAssignment, slis []agentprotocol.SLICollection) ([]byte, error) {
	if len(assignments) > agentprotocol.MaxDatasourceAssignments || len(slis) > agentprotocol.MaxSLICollections {
		return nil, ErrDatasourceConfigurationTooLarge
	}
	snapshotBytes, err := json.Marshal(agentprotocol.ConfigurationSnapshot{
		AgentID: agentID, ConfigurationRevision: strconv.FormatInt(revision, 10), Assignments: assignments, SLIs: slis,
	})
	if err != nil || len(snapshotBytes) > agentprotocol.MaxConfigurationBytes {
		return nil, ErrDatasourceConfigurationTooLarge
	}
	return snapshotBytes, nil
}
