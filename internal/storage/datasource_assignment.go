package storage

import (
	"encoding/json/v2"
	"strconv"

	"github.com/almanac-slo/almanac/internal/agentprotocol"
	"github.com/almanac-slo/almanac/internal/datasource"
	"github.com/almanac-slo/almanac/internal/sourcesecret"
	"github.com/almanac-slo/almanac/internal/storage/dbgen"
)

func releaseDatasourceAssignment(installationID string, row dbgen.AlmanacDatasource, adapter *sourcesecret.Adapter) (agentprotocol.DatasourceAssignment, error) {
	var tlsSettings datasource.TLSSettings
	if json.Unmarshal(row.Tls, &tlsSettings) != nil {
		return agentprotocol.DatasourceAssignment{}, ErrSourceSecretUnavailable
	}
	assignment := agentprotocol.DatasourceAssignment{
		DatasourceID: row.ID.String(), DatasourceVersion: strconv.FormatInt(row.Version, 10), Name: row.Name,
		Provider: row.Provider, ConfigurationFormat: row.ConfigurationFormat, Endpoint: row.Endpoint,
		TLS:                agentprotocol.DatasourceTLS{InsecureSkipVerify: tlsSettings.InsecureSkipVerify, CAPEM: tlsSettings.CAPEM},
		AuthenticationMode: row.AuthenticationMode, PollingIntervalSeconds: int(row.PollingIntervalSeconds),
		SettlingDelaySeconds: int(row.SettlingDelaySeconds),
	}
	if row.AuthenticationUsername.Valid {
		assignment.Username = row.AuthenticationUsername.String
	}
	if row.AuthenticationMode == "basic" {
		plaintext, err := decryptDatasourceSecret(installationID, row, "auth.password", row.PasswordRevision, row.PasswordEnvelope, adapter)
		if err != nil {
			return agentprotocol.DatasourceAssignment{}, err
		}
		assignment.Password = string(plaintext)
		clear(plaintext)
	}
	if row.AuthenticationMode == "bearer" {
		plaintext, err := decryptDatasourceSecret(installationID, row, "auth.token", row.TokenRevision, row.TokenEnvelope, adapter)
		if err != nil {
			return agentprotocol.DatasourceAssignment{}, err
		}
		assignment.BearerToken = string(plaintext)
		clear(plaintext)
	}
	if assignment.Validate() != nil {
		return agentprotocol.DatasourceAssignment{}, ErrSourceSecretUnavailable
	}
	return assignment, nil
}

func decryptDatasourceSecret(installationID string, row dbgen.AlmanacDatasource, field string, revision int64, raw []byte, adapter *sourcesecret.Adapter) ([]byte, error) {
	if adapter == nil || revision <= 0 || len(raw) == 0 {
		return nil, ErrSourceSecretUnavailable
	}
	var envelope sourcesecret.Envelope
	if json.Unmarshal(raw, &envelope) != nil {
		return nil, ErrSourceSecretUnavailable
	}
	plaintext, err := adapter.Decrypt(sourcesecret.Binding{InstallationID: installationID, ResourceKind: "datasource", ResourceID: row.ID.String(), Field: field, Revision: uint64(revision)}, envelope)
	if err != nil {
		return nil, ErrSourceSecretUnavailable
	}
	return plaintext, nil
}
