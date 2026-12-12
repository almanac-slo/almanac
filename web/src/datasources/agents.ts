import { type ComboboxOption, type MarkTone } from '../components/ui/index.ts';
import { relativeAge } from '../slis/vocabulary.ts';
import { DatasourceFailure, type Datasource } from './client.ts';

export type Agent = { id: string; name: string; display_name: string; enabled: boolean; runtime?: { reachability?: string; protocol?: string; software_version?: string; last_heartbeat_at?: string | null; capabilities?: { provider: string; configuration_formats: string[]; operations: string[] }[] } | null };
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const object = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value);

export async function loadAgents(signal: AbortSignal): Promise<Agent[]> {
  const bounded = AbortSignal.any([signal, AbortSignal.timeout(30_000)]);
  const agents = new Map<string, Agent>();
  const seen = new Set<string>();
  let cursor = '';
  do {
    if (seen.has(cursor)) throw new Error('Agent assignments changed during loading. Refresh and try again.');
    seen.add(cursor);
    const params = new URLSearchParams({limit: '200'});
    if (cursor) params.set('cursor', cursor);
    let response: Response;
    try { response = await fetch(`/api/v1/agents?${params}`, { credentials: 'same-origin', cache: 'no-store', signal: bounded }); }
    catch { throw new Error('Agent assignments could not be loaded.'); }
    if (!response.ok) throw new DatasourceFailure(response.status === 401 ? 'unauthorized' : response.status === 403 ? 'forbidden' : 'request_failed', response.status === 403 ? 'Editor or administrator access is required to manage agent assignments.' : 'Agent assignments could not be loaded.', response.status);
    const value: unknown = await response.json();
    if (!object(value) || !Array.isArray(value.items) || value.items.length > 200 || typeof value.next_cursor !== 'string' || value.next_cursor.length > 512
      || !value.items.every((item) => object(item) && typeof item.id === 'string' && UUID.test(item.id) && typeof item.display_name === 'string' && typeof item.enabled === 'boolean')) {
      throw new Error('The server returned invalid agent assignment data.');
    }
    for (const item of value.items as Agent[]) agents.set(item.id, item);
    cursor = value.next_cursor;
  } while (cursor);
  return [...agents.values()];
}

type DatasourceAgentState = 'disabled' | 'unreported' | 'incompatible' | 'unsupported' | 'offline' | 'connected';

/** Classify reachability separately from explicit support for the chosen provider operation. */
export function datasourceAgentState(agent: Agent, forCollection: boolean | null = false, provider: string = 'prometheus'): DatasourceAgentState {
  if (!agent.enabled) return 'disabled';
  const runtime = agent.runtime;
  if (!runtime) return 'unreported';
  if (runtime.reachability === 'incompatible') return 'incompatible';
  const capabilities = Array.isArray(runtime.capabilities) ? runtime.capabilities : [];
  if (capabilities.length === 0) return 'unreported';
  const supported = capabilities.some((capability) => capability.provider === provider
    && capability.configuration_formats.includes(`${provider}-http-v1`)
    && (forCollection !== false && capability.operations.includes('collect') || forCollection !== true && capability.operations.includes('connection_test') && capability.operations.includes('query_preview')));
  if (!supported) return 'unsupported';
  if (runtime.reachability === 'connected') return 'connected';
  if (runtime.reachability === 'unreachable') return 'offline';
  return 'unreported';
}

/** Require both connection and preview capabilities for this provider before enabling diagnostics. */
export function supportsDatasourceDiagnostics(agent: Agent, provider: string = 'prometheus'): boolean {
  const state = datasourceAgentState(agent, false, provider);
  return state === 'connected' || state === 'offline';
}

// Picker status for an agent, from the same eligibility rules the assignment uses.
/** Describe agent readiness for the selected provider in the shared assignment picker. */
export function agentOption(agent: Agent, forCollection: boolean | null = false, provider: string = 'prometheus'): ComboboxOption {
  const state = datasourceAgentState(agent, forCollection, provider);
  const runtime = agent.runtime ?? undefined;
  const status: Record<DatasourceAgentState, [MarkTone, string]> = {
    connected: ['healthy', 'Connected'], offline: ['stale', 'Unreachable'], disabled: ['none', 'Disabled'],
    unreported: ['none', runtime ? 'Capabilities not reported' : 'Never connected'], incompatible: ['warning', 'Incompatible protocol'], unsupported: ['warning', forCollection ? 'Collection unsupported' : 'Diagnostics unsupported'],
  };
  const [tone, label] = status[state];
  const detail = [runtime?.protocol && runtime.software_version ? `${runtime.protocol} · ${runtime.software_version}` : '', runtime?.last_heartbeat_at ? `last heartbeat ${relativeAge(runtime.last_heartbeat_at)}` : '',
    state === 'connected' ? supportsDatasourceDiagnostics(agent, provider) ? 'can test & preview' : 'collection only' : state === 'offline' ? 'waiting for reconnection' : state === 'unreported' && !runtime ? 'start it with its token first' : ''].filter(Boolean).join(' · ');
  return { id: agent.id, label: agent.display_name, keywords: agent.name, tone, status: label, detail: detail || undefined, disabled: state !== 'connected' && state !== 'offline' };
}

// ADR-0028 vocabulary for a datasource row, from its assignment and the agent's runtime only.
/** Present datasource readiness using its own provider, assigned agent and configuration state. */
export function datasourceVocabulary(item: Datasource, agents: Agent[], forCollection: boolean | null = false): { tone: MarkTone; label: string; reason: string; attention: boolean } {
  const byID = (id: string) => agents.find((agent) => agent.id === id)?.display_name ?? 'another agent';
  if (item.reassignment) {
    const from = byID(item.reassignment.source_agent_id), to = byID(item.reassignment.target_agent_id);
    return item.reassignment.state === 'replacement_unavailable'
      ? { tone: 'stale', label: 'Not collecting', reason: `${to} unavailable`, attention: true }
      : { tone: 'warning', label: 'Updating', reason: `${from} → ${to} · applying configuration`, attention: true };
  }
  const agent = agents.find((candidate) => candidate.id === item.agent_id);
  if (!agent) return { tone: 'none', label: 'Unknown agent', reason: 'assigned agent not found', attention: true };
  switch (datasourceAgentState(agent, forCollection, item.provider)) {
    case 'connected': return { tone: 'healthy', label: 'Active', reason: 'agent connected', attention: false };
    case 'offline': return { tone: 'stale', label: 'Not collecting', reason: agent.runtime?.last_heartbeat_at ? `agent unreachable for ${relativeAge(agent.runtime.last_heartbeat_at).replace(' ago', '')}` : 'agent unreachable', attention: true };
    case 'disabled': return { tone: 'stale', label: 'Not collecting', reason: 'agent disabled', attention: true };
    case 'unreported': return { tone: 'none', label: 'Waiting', reason: agent.runtime ? 'agent capabilities not reported' : 'agent never connected', attention: false };
    case 'incompatible': return { tone: 'warning', label: 'Needs attention', reason: 'agent protocol incompatible', attention: true };
    case 'unsupported': return { tone: 'warning', label: 'Needs attention', reason: forCollection ? 'agent lacks provider collection' : 'agent lacks provider diagnostics', attention: true };
  }
}

/** Explain why the selected provider cannot currently run on the assigned agent. */
export function datasourceAvailabilityMessage(agent: Agent | undefined, agents: Agent[], provider: string = 'prometheus'): string {
  if (agent) {
    switch (datasourceAgentState(agent, false, provider)) {
      case 'disabled': return 'The assigned agent is disabled.';
      case 'unreported': return 'The assigned agent has not reported its datasource capabilities yet.';
      case 'incompatible': return 'The assigned agent is using an incompatible protocol.';
      case 'unsupported': return 'The assigned agent does not report the required provider diagnostic operations.';
      case 'offline': return 'The assigned agent is offline. Diagnostics require a connected agent.';
      case 'connected': return 'Runs on the assigned agent.';
    }
  }
  if (agents.length === 0) return 'No agents have been registered.';
  if (agents.some((item) => item.enabled && datasourceAgentState(item, false, provider) === 'unreported')) return 'Agent capabilities have not been reported yet.';
  if (agents.every((item) => !item.enabled)) return 'All registered agents are disabled.';
  if (agents.some((item) => datasourceAgentState(item, false, provider) === 'incompatible')) return 'An enabled agent is using an incompatible protocol.';
  if (agents.some((item) => datasourceAgentState(item, false, provider) === 'offline')) return 'Compatible agents are offline. Diagnostics require a connected agent.';
  return 'No enabled agent reports the required provider diagnostic operations.';
}
