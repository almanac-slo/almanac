import { providerInfo } from './providers.ts';
import { useEffect, useRef, useState, type Dispatch, type SetStateAction } from 'react';
import { type AuthContext } from '../auth/client.ts';
import { StatusMark, type MarkTone } from '../components/ui/index.ts';
import { DatasourceFailure, type Datasource, type Diagnostic, type Provider } from './client.ts';
import { client, safeError } from './page.tsx';
import { type Draft, asWrite, connectionDraftChanged, retainsConfiguredSecret } from './draft.ts';

type ProviderReadinessState = Provider['availability'] | 'loading' | 'still_applying' | 'error';
export const terminal = (value: Diagnostic) => ['succeeded', 'failed', 'canceled', 'timed_out', 'unknown'].includes(value.state);

/** Require the selected provider and an acknowledged configuration before enabling preview. */
function providerReadinessState(items: Provider[], providerID: string): ProviderReadinessState {
  const provider = items.find((item) => item.provider === providerID && item.configuration_format === `${providerID}-http-v1`);
  if (!provider) return 'unsupported';
  if (provider.availability === 'available') {
    return provider.desired_configuration_revision !== null && provider.applied_configuration_revision === provider.desired_configuration_revision
      ? 'available' : 'unreported';
  }
  return provider.availability;
}

/** Translate provider admission state into an actionable form message. */
export function providerReadinessMessage(state: ProviderReadinessState, provider: Provider | undefined): string {
  switch (state) {
    case 'loading': return 'Checking whether the assigned agent has applied these datasource settings.';
    case 'applying': {
      const progress = provider?.desired_configuration_revision && provider.applied_configuration_revision !== null
        ? ` (revision ${provider.applied_configuration_revision} of ${provider.desired_configuration_revision})` : '';
      return `The assigned agent is applying datasource settings${progress}. Preview will be available when it finishes.`;
    }
    case 'still_applying': return 'The assigned agent is still applying datasource settings. Preview remains unavailable; check readiness again shortly.';
    case 'offline': return 'The assigned agent is offline. Preview is unavailable until it reconnects.';
    case 'disabled': return 'The assigned agent is disabled. Preview is unavailable.';
    case 'unreported': return 'The assigned agent has not reported an applied datasource configuration yet.';
    case 'configuration_failed': return 'The assigned agent could not apply its latest configuration. Preview is unavailable until it recovers.';
    case 'incompatible': return 'The assigned agent is using an incompatible protocol.';
    case 'unsupported': case 'planned': return 'The assigned agent does not support this provider’s query previews.';
    case 'error': return 'Agent readiness could not be checked. Retry the readiness check before running a preview.';
    case 'available': return 'The assigned agent has applied the datasource settings. Preview runs on that agent and does not create observations.';
  }
}

/** Poll bounded provider readiness until the backend accepts the profile or the request is cancelled. */
async function pollProviderReadiness(agentID: string, signal: AbortSignal, deadline: number, onUpdate: (items: Provider[], state: ProviderReadinessState) => void, providerID: string): Promise<ProviderReadinessState> {
  while (!signal.aborted) {
    const items = await client.providers(agentID, signal);
    const state = providerReadinessState(items, providerID);
    onUpdate(items, state);
    if (state !== 'applying') return state;
    const remaining = deadline - Date.now();
    if (remaining <= 0) return 'still_applying';
    await new Promise<void>((resolve) => {
      let timer: number | undefined;
      const finish = () => {
        if (timer !== undefined) window.clearTimeout(timer);
        signal.removeEventListener('abort', finish);
        resolve();
      };
      timer = window.setTimeout(finish, Math.min(500, remaining));
      signal.addEventListener('abort', finish, { once: true });
    });
  }
  return 'error';
}

type DiagnosticSettings = {
  context: AuthContext;
  source: Datasource | null;
  etag: string;
  draft: Draft;
  setDraft: Dispatch<SetStateAction<Draft>>;
  canPreview: boolean;
  setPending: (pending: boolean) => void;
  setError: (error: string) => void;
  setNotice: (notice: string) => void;
};

export function useDiagnostics({ context, source, etag, draft, setDraft, canPreview, setPending, setError, setNotice }: DiagnosticSettings) {
  const [providers, setProviders] = useState<Provider[]>([]);
  const [previewReadiness, setPreviewReadiness] = useState<ProviderReadinessState>('loading');
  const [providerRefresh, setProviderRefresh] = useState(0);
  const [query, setQuery] = useState('up');
  useEffect(() => { setQuery(draft.provider === 'prometheus' ? 'up' : providerInfo(draft.provider).example); }, [draft.provider]);
  const [diagnostic, setDiagnostic] = useState<Diagnostic | null>(null);
  const [cancelSubmitting, setCancelSubmitting] = useState(false);
  const diagnosticController = useRef<AbortController | null>(null);
  const providerRequest = useRef<AbortController | null>(null);
  const providerGeneration = useRef(0);
  useEffect(() => () => {
    diagnosticController.current?.abort();
    providerRequest.current?.abort();
  }, []);

  function refreshReadiness() {
    setProviders([]);
    setPreviewReadiness('loading');
    setProviderRefresh(value => value + 1);
  }

  useEffect(() => {
    if (!source || source.reassignment || !canPreview) return;
    const request = new AbortController();
    const deadline = Date.now() + 30_000;
    const timeout = window.setTimeout(() => request.abort(), 30_000);
    void pollProviderReadiness(source.agent_id, request.signal, deadline, (items, state) => {
      setProviders(items);
      setPreviewReadiness(state);
    }, source.provider).then((state) => {
      if (!request.signal.aborted) setPreviewReadiness(state);
      else if (Date.now() >= deadline) setPreviewReadiness('still_applying');
    }).catch((reason: unknown) => {
      if (request.signal.aborted && Date.now() >= deadline) setPreviewReadiness('still_applying');
      else if (!request.signal.aborted) {
        setPreviewReadiness('error');
        setError(safeError(reason));
      }
    });
    return () => {
      request.abort();
      window.clearTimeout(timeout);
    };
  }, [source?.agent_id, source?.provider, source?.reassignment, canPreview, providerRefresh]);

  function selectAgent(agentID: string) {
    setDraft((current) => ({ ...current, agent_id: agentID }));
    providerRequest.current?.abort();
    const generation = ++providerGeneration.current;
    if (!agentID) { setProviders([]); return; }
    const request = new AbortController(); providerRequest.current = request;
    void client.providers(agentID, request.signal).then((items) => {
      if (!request.signal.aborted && generation === providerGeneration.current) setProviders(items);
    }).catch((reason: unknown) => {
      if (!request.signal.aborted && generation === providerGeneration.current) setError(safeError(reason));
    });
  }

  async function runDiagnostic(kind: 'connection' | 'preview') {
    if (source?.reassignment) return;
    if (kind === 'preview' && previewReadiness !== 'available') return;
    setPending(true); setError(''); setNotice(''); setDiagnostic(null);
    const request = new AbortController(); diagnosticController.current = request;
    let deadlineTimer: number | undefined;
    try {
      const settings = asWrite(draft, !source);
      const connectionInput = { provider: settings.provider, configuration_format: settings.configuration_format, endpoint: settings.endpoint, tls: settings.tls, authentication: settings.authentication, agent_id: settings.agent_id };
      setDraft((current) => ({ ...current, password: '', token: '' }));
      let created: Diagnostic;
      if (kind === 'connection') {
        if (source && !connectionDraftChanged(draft, source)) {
          created = await client.savedConnectionTest(source.id, etag, context, crypto.randomUUID(), request.signal);
        } else {
          if (source && retainsConfiguredSecret(draft)) {
            setError('Save the connection settings before testing with the saved credential, or replace the credential to test unsaved settings.');
            return;
          }
          created = await client.connectionTest(connectionInput, context, request.signal);
        }
      } else {
        if (!source) return;
        const readinessDeadline = Date.now() + 30_000;
        let attempts = 0;
        while (true) {
          try {
            created = await client.preview(source.id, query, context, request.signal);
            break;
          } catch (reason) {
            if (!(reason instanceof DatasourceFailure) || reason.code !== 'configuration_pending') throw reason;
            setPreviewReadiness('applying');
            setNotice('No preview was started. The agent is applying datasource settings; waiting briefly before retrying this query.');
            let latestProvider: Provider | undefined;
            const state = await pollProviderReadiness(source.agent_id, request.signal, readinessDeadline, (items, nextState) => {
              setProviders(items);
              setPreviewReadiness(nextState);
              latestProvider = items.find((provider) => provider.provider === draft.provider && provider.configuration_format === draft.configuration_format);
            }, source.provider);
            if (state !== 'available' || attempts >= 2) {
              setError(state === 'available'
                ? 'The agent is ready, but the preview could not be admitted. Retry the preview.'
                : state === 'still_applying'
                ? 'No preview was started. The agent is still applying datasource settings. Check readiness and retry when it is ready.'
                : providerReadinessMessage(state, latestProvider));
              return;
            }
            attempts += 1;
          }
        }
      }
      if (request.signal.aborted) return;
      if (kind === 'preview') setNotice('');
      setDiagnostic(created);
      const cutoff = Math.min(Date.parse(created.deadline_at), Date.now() + 30_000);
      deadlineTimer = window.setTimeout(() => { setError('The diagnostic deadline passed before a final result arrived.'); request.abort(); }, Math.max(0, cutoff - Date.now()));
      let current = created;
      while (!terminal(current) && Date.now() < cutoff && !request.signal.aborted) {
        await new Promise<void>((resolve) => window.setTimeout(resolve, 700));
        current = await client.diagnostic(created.id, request.signal);
        if (!request.signal.aborted) setDiagnostic(current);
      }
      if (!terminal(current) && !request.signal.aborted) setError('The diagnostic deadline passed before a final result arrived.');
    } catch (reason) { if (!request.signal.aborted) setError(safeError(reason)); }
    finally {
      if (deadlineTimer !== undefined) window.clearTimeout(deadlineTimer);
      if (diagnosticController.current === request) diagnosticController.current = null;
      setPending(false);
    }
  }

  async function cancelDiagnostic() {
    if (!diagnostic || !context.session) return;
    setCancelSubmitting(true); setError('');
    try {
      const current = await client.cancelDiagnostic(diagnostic.id, context);
      setDiagnostic(current);
      if (terminal(current)) diagnosticController.current?.abort();
    }
    catch (reason) { setError(safeError(reason)); }
    finally { setCancelSubmitting(false); }
  }

  return { providers, setProviders, previewReadiness, refreshReadiness, selectAgent, query, setQuery,
    diagnostic, setDiagnostic, runDiagnostic, cancelDiagnostic, cancelSubmitting };
}

export function DiagnosticView({ value }: { value: Diagnostic }) {
  const labels: Record<Diagnostic['state'], string> = {
    pending: 'Pending', running: 'Running', succeeded: 'Succeeded', failed: 'Failed',
    canceled: 'Canceled', timed_out: 'Timed out', unknown: 'Unknown',
  };
  const tone: Record<Diagnostic['state'], MarkTone> = { pending: 'none', running: 'none', succeeded: 'healthy', failed: 'breached', canceled: 'stale', timed_out: 'breached', unknown: 'stale' };
  return <div className="diagnostic-result" aria-live="polite"><div><StatusMark tone={tone[value.state]} label={labels[value.state]} />{value.result_class && <span className={`ui-pill datasource-result-class datasource-result-class--${value.result_class}`}>{value.result_class}</span>}<span className="diagnostic-result__deadline">deadline {new Date(value.deadline_at).toLocaleTimeString()}</span></div>{value.message && <p>{value.message}</p>}{value.error_code && <p>Code: <code>{value.error_code}</code></p>}{value.result && <pre>{JSON.stringify(value.result, null, 2)}</pre>}<span className="sr-only">Diagnostic {labels[value.state].toLowerCase()}</span></div>;
}
