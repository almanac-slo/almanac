import { type Datasource, type DatasourceWrite } from './client.ts';

type TlsMode = 'verify' | 'ca' | 'skip';
export type Draft = Omit<DatasourceWrite, 'authentication'> & { authMode: 'none' | 'basic' | 'bearer'; username: string; password: string; token: string; passwordAction: 'replace' | 'retain' | 'clear'; tokenAction: 'replace' | 'retain' | 'clear'; passwordConfigured: boolean; tokenConfigured: boolean; nameEdited: boolean };

export const DATASOURCE_NAME = /^[a-z][a-z0-9-]{0,62}$/;
export const emptyDraft = (): Draft => ({ name: '', display_name: '', provider: 'prometheus', configuration_format: 'prometheus-http-v1', endpoint: '', tls: { insecure_skip_verify: false, ca_pem: null }, polling_interval_seconds: 60, historical_retention_days: 0, agent_id: '', authMode: 'none', username: '', password: '', token: '', passwordAction: 'retain', tokenAction: 'retain', passwordConfigured: false, tokenConfigured: false, nameEdited: false });
export function suggestDatasourceName(displayName: string): string {
  let suggestion = displayName.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 63).replace(/-+$/g, '');
  if (!suggestion) return '';
  if (suggestion[0] < 'a' || suggestion[0] > 'z') suggestion = `source-${suggestion}`.slice(0, 63).replace(/-+$/g, '');
  return suggestion;
}

/** Validate user-editable settings before sending a create or update request. */
export function validateDraft(draft: Draft): { field: string; message: string } | null {
  let endpoint: URL | null = null;
  try { endpoint = new URL(draft.endpoint.trim()); } catch { endpoint = null; }
  if (!endpoint || !['http:', 'https:'].includes(endpoint.protocol)) return { field: 'datasource-endpoint', message: 'Enter the datasource endpoint as an HTTP or HTTPS URL.' };
  if (endpoint.username || endpoint.password) return { field: 'datasource-endpoint', message: 'Remove credentials from the endpoint URL; use the authentication settings instead.' };
  const cadence = Number(draft.polling_interval_seconds);
  if (!Number.isInteger(cadence) || cadence < 15 || cadence > 86400) return { field: 'datasource-polling', message: 'Query every must be a whole number of seconds from 15 to 86400.' };
  const retention = draft.historical_retention_days ?? 0;
  if (!Number.isInteger(retention) || retention < 0 || retention > 36500) return { field: 'datasource-retention', message: 'Enter whole days from 1 to 36500, or leave it blank.' };
  if (draft.authMode === 'basic' && !draft.username.trim()) return { field: 'datasource-username', message: 'Enter the username for basic authentication.' };
  if (draft.authMode === 'basic' && draft.passwordAction === 'replace' && !draft.password) return { field: 'datasource-password', message: 'Enter the password, or keep the saved one.' };
  if (draft.authMode === 'bearer' && draft.tokenAction === 'replace' && !draft.token) return { field: 'datasource-token', message: 'Enter the bearer token, or keep the saved one.' };
  return null;
}

// An empty PEM keeps the Custom CA choice open in the form; it is sent as null.
export function tlsMode(tls: DatasourceWrite['tls']): TlsMode {
  return tls.insecure_skip_verify ? 'skip' : tls.ca_pem !== null ? 'ca' : 'verify';
}
function normalizeTls(tls: DatasourceWrite['tls']): DatasourceWrite['tls'] {
  return { insecure_skip_verify: tls.insecure_skip_verify, ca_pem: tls.ca_pem ? tls.ca_pem : null };
}

/** Build the versioned provider payload while preserving explicit secret replacement actions. */
export function asWrite(draft: Draft, isNew: boolean): DatasourceWrite {
  const secret = (action: Draft['passwordAction'], value: string) => action === 'replace' ? { action, value } : { action };
  const passwordAction = draft.authMode === 'basic' ? (isNew && draft.passwordAction === 'retain' ? 'clear' : draft.passwordAction) : 'clear';
  const tokenAction = draft.authMode === 'bearer' ? (isNew && draft.tokenAction === 'retain' ? 'clear' : draft.tokenAction) : 'clear';
  return { name: draft.name.trim(), display_name: draft.display_name.trim(), provider: draft.provider, configuration_format: draft.configuration_format, endpoint: draft.endpoint.trim(), tls: normalizeTls(draft.tls),
      authentication: { mode: draft.authMode, username: draft.authMode === 'basic' ? draft.username : null, password_secret: secret(passwordAction, draft.password), token_secret: secret(tokenAction, draft.token) },
    polling_interval_seconds: Number(draft.polling_interval_seconds), historical_retention_days: draft.historical_retention_days ?? 0, agent_id: draft.agent_id };
}

/** Restore editable fields without exposing saved credentials. */
export function fromDatasource(source: Datasource): Draft {
  return { ...emptyDraft(), provider: source.provider, configuration_format: source.configuration_format, name: source.name, display_name: source.display_name, endpoint: source.endpoint, tls: source.tls, polling_interval_seconds: source.polling_interval_seconds, historical_retention_days: source.historical_retention_days ?? 0, agent_id: source.agent_id,
    authMode: source.authentication.mode, username: source.authentication.username ?? '', passwordConfigured: source.authentication.password_configured, tokenConfigured: source.authentication.token_configured };
}

export function connectionDraftChanged(draft: Draft, source: Datasource): boolean {
  const authChanged = draft.authMode !== source.authentication.mode
    || (draft.authMode === 'basic' && (draft.username !== (source.authentication.username ?? '') || draft.passwordAction !== 'retain' || draft.password !== ''))
    || (draft.authMode === 'bearer' && (draft.tokenAction !== 'retain' || draft.token !== ''));
  return draft.endpoint.trim() !== source.endpoint || JSON.stringify(normalizeTls(draft.tls)) !== JSON.stringify(normalizeTls(source.tls))
    || draft.agent_id !== source.agent_id || authChanged;
}

export function retainsConfiguredSecret(draft: Draft): boolean {
  return draft.authMode === 'basic' && draft.passwordConfigured && draft.passwordAction === 'retain'
    || draft.authMode === 'bearer' && draft.tokenConfigured && draft.tokenAction === 'retain';
}
