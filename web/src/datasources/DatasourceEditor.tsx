import { PROVIDERS, providerInfo } from './providers.ts';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { type AuthContext } from '../auth/client.ts';
import { Button, ChoiceChips, Combobox, FormActions, FormSection, PageHeader, Panel, QueryEditor, RefreshButton, SegmentedControl, StatusMark, TextareaField, TextField } from '../components/ui/index.ts';
import { relativeAge } from '../slis/vocabulary.ts';
import { DatasourceFailure, type Datasource, type DatasourceWrite } from './client.ts';
import { client, clockFormat, safeError, navigate, usePageFocus, PageTitle } from './page.tsx';
import { type Agent, loadAgents, datasourceAgentState, supportsDatasourceDiagnostics, agentOption, datasourceVocabulary, datasourceAvailabilityMessage } from './agents.ts';
import { type Draft, DATASOURCE_NAME, emptyDraft, suggestDatasourceName, validateDraft, tlsMode, asWrite, fromDatasource, connectionDraftChanged } from './draft.ts';
import { terminal, providerReadinessMessage, useDiagnostics, DiagnosticView } from './diagnostics.tsx';

type SaveIntent = { input: DatasourceWrite; key: string; etag?: string; isNew: boolean; cancelReassignment?: boolean };
const CADENCE_PRESETS = [['15', '15 s'], ['30', '30 s'], ['60', '60 s'], ['300', '5 min']] as const;

export function DatasourceEditor({ context, selectedID, returnToSLI }: {
  context: AuthContext;
  selectedID: string | null;
  returnToSLI: boolean;
}) {
  const role = context.session?.role.toLowerCase() ?? 'viewer';
  const admin = role === 'administrator';
  const canPreview = admin || role === 'editor';
  const isNew = !selectedID;
  const [updatedAt, setUpdatedAt] = useState('');
  const [createAndAddSli, setCreateAndAddSli] = useState(false);
  const continueToSli = useRef(false);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [source, setSource] = useState<Datasource | null>(null);
  const [etag, setEtag] = useState('');
  const [draft, setDraft] = useState<Draft>(emptyDraft);
  const [loading, setLoading] = useState(true);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [reassignmentStale, setReassignmentStale] = useState(false);
  const [nameValidationAttempted, setNameValidationAttempted] = useState(false);
  const saveIntent = useRef<SaveIntent | null>(null);
  const saveController = useRef<AbortController | null>(null);
  const [uncertainSave, setUncertainSave] = useState(false);
  const { heading, errorSummary } = usePageFocus(loading, error);
  const { providers, setProviders, previewReadiness, refreshReadiness, selectAgent, query, setQuery,
    diagnostic, setDiagnostic, runDiagnostic, cancelDiagnostic, cancelSubmitting } =
    useDiagnostics({ context, source, etag, draft, setDraft, canPreview, setPending, setError, setNotice });

  useEffect(() => () => {
    saveIntent.current = null;
    saveController.current?.abort();
  }, []);

  useEffect(() => {
    if (selectedID) {
      const request = new AbortController(); setLoading(true); setError(''); setNotice(''); setReassignmentStale(false);
      void client.get(selectedID, request.signal).then(({ datasource, etag: tag }) => {
        if (request.signal.aborted) return [] as Agent[];
        setSource(datasource); setEtag(tag); setDraft(fromDatasource(datasource)); setUpdatedAt(clockFormat.format(new Date()));
        return canPreview ? loadAgents(request.signal) : Promise.resolve([] as Agent[]);
      }).then((agentItems) => { if (!request.signal.aborted) setAgents(agentItems); })
        .catch((reason: unknown) => { if (!request.signal.aborted) setError(safeError(reason)); }).finally(() => { if (!request.signal.aborted) setLoading(false); });
      return () => request.abort();
    }
    const request = new AbortController(); setLoading(true);
    void loadAgents(request.signal).then(async (result) => {
      if (request.signal.aborted) return;
      const eligible = result.filter((agent) => supportsDatasourceDiagnostics(agent));
      setAgents(result); setDraft((current) => ({ ...current, agent_id: eligible[0]?.id ?? '' }));
      if (eligible[0]) {
        const items = await client.providers(eligible[0].id, request.signal);
        if (!request.signal.aborted) setProviders(items);
      }
    }).catch((reason: unknown) => { if (!request.signal.aborted) setError(safeError(reason)); }).finally(() => { if (!request.signal.aborted) setLoading(false); });
    return () => request.abort();
  }, [selectedID, canPreview, setProviders]);

  useEffect(() => {
    if (!source?.reassignment || source.id !== selectedID || loading || pending || uncertainSave || reassignmentStale || draft.agent_id !== source.agent_id) return;
    const request = new AbortController();
    let timer: number | undefined;
    const poll = async () => {
      try {
        const result = await client.get(source.id, request.signal);
        if (request.signal.aborted) return;
        if (result.datasource.version !== source.version) {
          setReassignmentStale(true); setNotice('Datasource settings changed. Refresh to review the current assignment.'); return;
        }
        if (!result.datasource.reassignment && canPreview) {
          const agentItems = await loadAgents(request.signal);
          if (request.signal.aborted) return;
          setAgents(agentItems);
        }
        setSource(result.datasource); setEtag(result.etag);
        setUpdatedAt(clockFormat.format(new Date()));
        if (result.datasource.reassignment) timer = window.setTimeout(() => void poll(), 1000);
      } catch (reason) {
        if (!request.signal.aborted) setError(safeError(reason));
      }
    };
    timer = window.setTimeout(() => void poll(), 1000);
    return () => { request.abort(); window.clearTimeout(timer); };
  }, [source?.id, source?.version, source?.reassignment, selectedID, loading, pending, uncertainSave, reassignmentStale, draft.agent_id, source?.agent_id, canPreview]);

  const selectedAgent = agents.find((agent) => agent.id === draft.agent_id);
  const connectionAvailable = selectedAgent !== undefined && selectedAgent.enabled && datasourceAgentState(selectedAgent, false, draft.provider) === 'connected' && (providers.some((provider) => provider.provider === draft.provider && provider.availability === 'available' && provider.operations.includes('connection_test'))
    || (selectedAgent.runtime?.capabilities ?? []).some((cap) => cap.provider === draft.provider && cap.configuration_formats.includes(draft.configuration_format) && cap.operations.includes('connection_test')));

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (uncertainSave) { await retryUncertainSave(); return; }
    if (!DATASOURCE_NAME.test(draft.name)) {
      setNameValidationAttempted(true);
      document.getElementById('datasource-name')?.focus();
      return;
    }
    const problem = validateDraft(draft);
    if (problem) { setError(problem.message); document.getElementById(problem.field)?.focus(); return; }
    const cancelReassignment = Boolean(source?.reassignment && source.agent_id === source.reassignment.target_agent_id && draft.agent_id === source.reassignment.source_agent_id);
    const intent = { input: { ...asWrite(draft, isNew), ...(cancelReassignment ? { cancel_reassignment: true } : {}) }, key: crypto.randomUUID(), ...(isNew ? {} : { etag }), isNew, cancelReassignment } satisfies SaveIntent;
    saveIntent.current = intent;
    await executeSave(intent);
  }

  async function executeSave(intent: SaveIntent) {
    setPending(true); setError(''); setNotice('');
    const request = new AbortController(); saveController.current = request;
    const activeRequest = () => saveController.current === request && !request.signal.aborted;
    const activeIntent = () => activeRequest() && saveIntent.current === intent;
    try {
      if (admin && !intent.input.agent_id) throw new Error('Choose an assigned agent before saving.');
      const saved = await client.save(intent.input, context, intent.key, intent.etag, request.signal);
      if (!activeIntent()) return;
      saveIntent.current = null; setUncertainSave(false); setNotice(intent.isNew ? 'Datasource created.' : saved.reassignment ? '' : intent.cancelReassignment ? 'Reassignment canceled.' : 'Datasource settings saved.'); setDiagnostic(null);
      setDraft((current) => ({ ...current, password: '', token: '' }));
      if (intent.isNew) { setPending(false); navigate(returnToSLI || continueToSli.current ? `/slis/new?datasource=${encodeURIComponent(saved.id)}` : `/datasources/${saved.id}`); }
      else {
        setSource(previous => ({ ...saved, sli_usage: previous?.id === saved.id ? previous.sli_usage : undefined })); setEtag(`"datasource:${saved.id}:${saved.version}"`); setDraft(fromDatasource(saved));
        refreshReadiness();
      }
    } catch (reason) {
      if (!activeIntent()) return;
      if (reason instanceof DatasourceFailure && reason.uncertain) {
        setUncertainSave(true);
        setError(intent.isNew ? 'The create response was lost. Retry the same request to safely recover its result.' : 'The save outcome is unknown. Refresh this datasource to reconcile its current version before continuing.');
      } else {
        saveIntent.current = null; setUncertainSave(false);
        if (intent.input.cancel_reassignment && reason instanceof DatasourceFailure && reason.code === 'conflict') {
          try {
            const [current, agentItems] = await Promise.all([client.get(selectedID!, request.signal), loadAgents(request.signal)]);
            if (!activeRequest()) return;
            setSource(current.datasource); setEtag(current.etag); setDraft(fromDatasource(current.datasource)); setAgents(agentItems); setReassignmentStale(false);
            refreshReadiness();
            setNotice(current.datasource.reassignment ? 'The assignment changed. Showing its current status.' : 'The move completed before cancellation. Showing the current assignment.');
          } catch (refreshError) {
            if (activeRequest()) { setReassignmentStale(true); setError(safeError(refreshError)); }
          }
        } else {
          if (source?.reassignment && reason instanceof DatasourceFailure && ['conflict', 'reassignment_pending'].includes(reason.code)) setReassignmentStale(true);
          setError(reason instanceof Error && !(reason instanceof DatasourceFailure) ? reason.message : safeError(reason));
        }
      }
    }
    finally {
      if (activeRequest()) {
        setDraft((current) => ({ ...current, password: '', token: '' }));
        setPending(false);
      }
      if (saveController.current === request) saveController.current = null;
    }
  }

  async function cancelReassignment() {
    if (!source?.reassignment || !etag || pending || uncertainSave || reassignmentStale) return;
    const intent: SaveIntent = { input: { ...asWrite(fromDatasource(source), false), agent_id: source.reassignment.source_agent_id, ...(source.agent_id === source.reassignment.target_agent_id ? { cancel_reassignment: true } : {}) }, key: crypto.randomUUID(), etag, isNew: false, cancelReassignment: true };
    saveIntent.current = intent; await executeSave(intent);
  }

  async function refreshReassignment() {
    if (!selectedID || pending || uncertainSave) return;
    setPending(true); setError('');
    const request = new AbortController(); saveController.current = request;
    try {
      const [current, agentItems] = await Promise.all([client.get(selectedID, request.signal), canPreview ? loadAgents(request.signal) : Promise.resolve([])]);
      if (request.signal.aborted) return;
      setSource(current.datasource); setEtag(current.etag); setDraft(fromDatasource(current.datasource)); setAgents(agentItems); setReassignmentStale(false); setUpdatedAt(clockFormat.format(new Date())); setNotice('Datasource status refreshed.');
      refreshReadiness();
    } catch (reason) { if (!request.signal.aborted) setError(safeError(reason)); }
    finally { if (!request.signal.aborted) setPending(false); if (saveController.current === request) saveController.current = null; }
  }

  async function retryUncertainSave() {
    const intent = saveIntent.current;
    if (!intent) { setUncertainSave(false); setError('The original request is unavailable. Refresh the datasource before continuing.'); return; }
    if (!intent.isNew) {
      setPending(true); setError('');
      const request = new AbortController(); saveController.current = request;
      const activeRequest = () => saveController.current === request && !request.signal.aborted;
      const activeIntent = () => activeRequest() && saveIntent.current === intent;
      try {
        const current = await client.get(selectedID!, request.signal);
        if (!activeIntent()) return;
        setSource(current.datasource); setEtag(current.etag); setDraft(fromDatasource(current.datasource));
        saveIntent.current = null; setUncertainSave(false); setNotice(intent.cancelReassignment ? current.datasource.reassignment ? 'The reassignment is still pending. Review its current status before trying again.' : 'The datasource was refreshed. Review its current assignment.' : 'The datasource was refreshed after an uncertain save. Review its current version and settings.');
      } catch (reason) { if (activeIntent()) setError(safeError(reason)); }
      finally {
        if (activeRequest()) setPending(false);
        if (saveController.current === request) saveController.current = null;
      }
      return;
    }
    await executeSave(intent);
  }

  const listCrumb = { label: 'Datasources', href: '/datasources' };
  const createHeader = <PageHeader title="New datasource" summary="Three steps: name it, choose its provider and endpoint, pick the agent that can reach it." breadcrumb={{ ...listCrumb, current: 'New datasource' }} headingRef={heading} />;
  if (loading) return <>{isNew ? createHeader : <PageTitle headingRef={heading} title="Datasource" />}<span className="sr-only" role="status">Opening datasource</span></>;
  if (error && !source && selectedID) return <><PageTitle headingRef={heading} title="Datasources" /><Panel heading="Datasource unavailable"><p ref={errorSummary} role="alert" tabIndex={-1}>{error}</p><Button variant="outline" onClick={() => navigate('/datasources')}>Back to datasources</Button></Panel></>;
  const agentName = (id: string) => agents.find((agent) => agent.id === id)?.display_name ?? null;
  const readonly = !admin;
  const formDisabled = readonly || pending || uncertainSave || Boolean(source?.reassignment);
  const selectedUsage = source?.sli_usage ?? null;
  const forCollection = source && selectedUsage === null ? null : (selectedUsage?.count ?? 0) > 0;
  const vocabulary = source && canPreview ? datasourceVocabulary(source, agents, forCollection) : null;
  const sourceAgent = source ? agents.find((agent) => agent.id === source.agent_id) : undefined;
  const selectedProvider = providers.find((provider) => provider.provider === draft.provider && provider.configuration_format === draft.configuration_format);
  const dirty = source ? draft.agent_id !== source.agent_id || connectionDraftChanged(draft, source) || draft.display_name !== source.display_name || Number(draft.polling_interval_seconds) !== source.polling_interval_seconds || (draft.historical_retention_days ?? 0) !== (source.historical_retention_days ?? 0) : false;
  const agentOptions = agents.map((agent) => agentOption(agent, forCollection, draft.provider));
  const agentPicker = <Combobox id="datasource-agent" label="Assigned agent" options={agentOptions} value={draft.agent_id || null} onChange={(id) => selectAgent(id ?? '')} disabled={!canPreview || pending || uncertainSave || reassignmentStale} placeholder="Type an agent name…" hint={source ? 'Saving immediately assigns this datasource to the new agent. Results from the previous agent are no longer accepted.' : 'The agent runs every query for this datasource, so it must have network access to the endpoint.'} />;
  const secretField = (kind: 'password' | 'token') => {
    const action = kind === 'password' ? draft.passwordAction : draft.tokenAction;
    const configured = kind === 'password' ? draft.passwordConfigured : draft.tokenConfigured;
    const value = kind === 'password' ? draft.password : draft.token;
    const label = kind === 'password' ? 'Password' : 'Token';
    const setAction = (next: Draft['passwordAction']) => setDraft((current) => kind === 'password' ? { ...current, passwordAction: next, password: '' } : { ...current, tokenAction: next, token: '' });
    if (configured && action !== 'replace') return <div className="ui-field"><span className="ui-label">{label}</span><div className={`ds-secret ${action === 'clear' ? 'ds-secret--clearing' : ''}`.trim()}>
      <StatusMark tone={action === 'clear' ? 'warning' : 'healthy'} label={action === 'clear' ? 'Will be cleared on save' : 'Set'} />
      <span className="ds-secret__sub">{action === 'clear' ? 'the saved value is removed when you save' : `saved ${source ? new Date(source.updated_at).toLocaleDateString(undefined, { dateStyle: 'medium' }) : ''} · never shown`}</span>
      <span className="ds-secret__actions">{action === 'clear' ? <button type="button" className="ui-summary__action" disabled={formDisabled} onClick={() => setAction('retain')}>Keep saved {label.toLowerCase()}</button> : <><button type="button" className="ui-summary__action" disabled={formDisabled} onClick={() => setAction('replace')}>Replace</button><button type="button" className="ui-summary__action" disabled={formDisabled} onClick={() => setAction('clear')}>Clear</button></>}</span>
    </div></div>;
    return <div className="ds-secret-input"><TextField id={`datasource-${kind}`} label={label} type="password" autoComplete="new-password" value={value} disabled={formDisabled} hint={configured ? 'Replaces the saved value when you save. Never shown again.' : 'Encrypted at rest and sent only to the assigned agent. Never shown again.'} onChange={(event) => { const next = event.target.value; setDraft((current) => kind === 'password' ? { ...current, password: next, passwordAction: 'replace' } : { ...current, token: next, tokenAction: 'replace' }); }} />{configured && <button type="button" className="ui-summary__action" disabled={formDisabled} onClick={() => setAction('retain')}>Keep saved {label.toLowerCase()}</button>}</div>;
  };
  const connectionFields = <>
    <div className="ui-form-grid">
      <TextField id="datasource-display-name" label="Display name" value={draft.display_name} disabled={formDisabled} hint={isNew ? 'Name the system, not the URL.' : undefined} onChange={(event) => {
        const display_name = event.target.value;
        setDraft((current) => ({ ...current, display_name, ...(isNew && !current.nameEdited ? { name: suggestDatasourceName(display_name) } : {}) }));
      }} />
      <TextField id="datasource-name" label="Identifier" hint={source ? 'Fixed after creation.' : 'Used in the API and CLI. Suggested from the display name; fixed after creation.'} error={(draft.nameEdited || nameValidationAttempted) && !DATASOURCE_NAME.test(draft.name) ? 'Use 1–63 characters: start with a lowercase letter, then use lowercase letters, numbers, or hyphens.' : undefined} value={draft.name} disabled={formDisabled || Boolean(source)} autoComplete="off" onChange={(event) => setDraft((current) => ({ ...current, name: event.target.value, nameEdited: true }))} />
    </div>
  </>;
  const providerChoice = isNew
    ? <div className="ui-field"><span className="ui-label" id="datasource-provider-label">Provider</span><div role="radiogroup" aria-labelledby="datasource-provider-label" className="ds-providers">
        {PROVIDERS.map((provider) => <label key={provider.id} className={`ds-provider${draft.provider === provider.id ? ' is-selected' : ''}`}><input className="ds-provider__input" type="radio" name="datasource-provider" aria-labelledby={`provider-${provider.id}-title`} aria-describedby={`provider-${provider.id}-description`} checked={draft.provider === provider.id} disabled={formDisabled} onChange={() => {
          setDraft((current) => ({ ...current, provider: provider.id, configuration_format: `${provider.id}-http-v1`, agent_id: agents.find((agent) => agent.id === current.agent_id && supportsDatasourceDiagnostics(agent, provider.id))?.id ?? agents.find((agent) => supportsDatasourceDiagnostics(agent, provider.id))?.id ?? '' }));
          setDiagnostic(null); setError('');
        }} /><span id={`provider-${provider.id}-title`} className="ds-provider__title">{provider.label}</span><span id={`provider-${provider.id}-description`} className="ds-provider__text">{provider.description}</span></label>)}
      </div></div>
    : <div className="ui-field"><span className="ui-label">Provider</span><div className="ds-provider-fixed"><strong>{providerInfo(draft.provider).label}</strong><span>fixed after creation · create a new datasource to use another provider</span></div></div>;
  const connectionDetails = <>
    <TextField id="datasource-endpoint" className="datasource-endpoint" label={`${providerInfo(draft.provider).label} endpoint`} type="url" hint={`The base URL the agent will call, for example ${providerInfo(draft.provider).endpoint}. No credentials in the URL.`} value={draft.endpoint} disabled={formDisabled} onChange={(event) => setDraft({ ...draft, endpoint: event.target.value })} />
    <div className="ui-field"><span className="ui-label" id="datasource-auth-label">Authentication</span><div className="ds-authbox">
      <SegmentedControl label="Authentication" value={draft.authMode} onChange={(authMode) => { if (formDisabled) return; setDraft({ ...draft, authMode, ...(authMode === 'basic' && !draft.passwordConfigured ? { passwordAction: 'replace' as const } : {}), ...(authMode === 'bearer' && !draft.tokenConfigured ? { tokenAction: 'replace' as const } : {}) }); }} options={[{ value: 'none', label: 'None', disabled: formDisabled }, { value: 'basic', label: 'Basic', disabled: formDisabled }, { value: 'bearer', label: 'Bearer token', disabled: formDisabled }]} />
      {draft.authMode !== 'none' && draft.endpoint.trim().toLowerCase().startsWith('http:') && <p className="ui-hint" role="alert">This HTTP endpoint sends credentials without encryption. Choose HTTPS to protect them; certificate verification applies only to HTTPS.</p>}
      {draft.authMode === 'basic' && <div className="ui-form-grid ds-authfields"><TextField id="datasource-username" label="Username" value={draft.username} disabled={formDisabled} autoComplete="off" onChange={(event) => setDraft({ ...draft, username: event.target.value })} />{secretField('password')}</div>}
      {draft.authMode === 'bearer' && <div className="ui-form-grid ds-authfields">{secretField('token')}</div>}
    </div></div>
    <div className="ui-form-grid">
      <ChoiceChips id="datasource-polling" label="Query every" value={String(draft.polling_interval_seconds)} disabled={formDisabled} onChange={(value) => setDraft({ ...draft, polling_interval_seconds: Number(value) })} options={CADENCE_PRESETS.map(([value, label]) => ({ value, label }))} custom={{ unit: 'seconds', placeholder: 'e.g. 45', inputMode: 'numeric', format: (value) => `${value} s`, validate: (value) => /^\d+$/.test(value) && Number(value) >= 15 && Number(value) <= 86400 ? undefined : 'Enter whole seconds from 15 to 86400.' }} hint={source && selectedUsage?.count ? `Every SLI on this datasource measures one interval of this length; ${selectedUsage.count} SLI${selectedUsage.count === 1 ? '' : 's'} use it.` : 'Every SLI on this datasource measures one interval of this length.'} />
      <TextField id="datasource-retention" label="Historical retention (days)" type="number" min={1} max={36500} step={1} value={draft.historical_retention_days || ''} disabled={formDisabled} onChange={event => setDraft({ ...draft, historical_retention_days: Number(event.target.value) })} hint="How long the source keeps history. Leave blank if unknown. Almanac requests at most 30 days." />
      <div className="ui-field"><span className="ui-label">TLS</span><SegmentedControl label="TLS" value={tlsMode(draft.tls)} onChange={(mode) => { if (formDisabled) return; setDraft({ ...draft, tls: mode === 'skip' ? { ...draft.tls, insecure_skip_verify: true } : mode === 'ca' ? { insecure_skip_verify: false, ca_pem: draft.tls.ca_pem ?? '' } : { insecure_skip_verify: false, ca_pem: null } }); }} options={[{ value: 'verify', label: 'Verify certificate', disabled: formDisabled }, { value: 'ca', label: 'Custom CA', disabled: formDisabled }, { value: 'skip', label: 'Skip verification', disabled: formDisabled }]} /><p className="ui-hint">{draft.endpoint.trim().toLowerCase().startsWith('http:') ? 'HTTP does not use TLS or verify a certificate.' : tlsMode(draft.tls) === 'skip' ? 'Insecure: the certificate is not checked and the datasource is marked in lists.' : tlsMode(draft.tls) === 'ca' ? 'Paste the PEM bundle that signs the endpoint’s certificate.' : 'Verifying against the system roots.'}</p></div>
    </div>
    {tlsMode(draft.tls) === 'ca' && <TextareaField id="datasource-ca" label="Custom CA PEM" rows={4} value={draft.tls.ca_pem ?? ''} disabled={formDisabled} className="mono" onChange={(event) => setDraft({ ...draft, tls: { ...draft.tls, ca_pem: event.target.value } })} />}
  </>;
  const testTools = admin && <Button variant="outline" pending={pending} disabled={!connectionAvailable || !draft.agent_id || uncertainSave || Boolean(source?.reassignment)} onClick={() => void runDiagnostic('connection')}><span aria-hidden="true">▶ </span>Test connection</Button>;
  const testAvailability = source?.reassignment ? 'Waiting for the agent to acknowledge the configuration.' : connectionAvailable ? 'Runs on the assigned agent.' : datasourceAvailabilityMessage(selectedAgent, agents, draft.provider);
  const diagnosticResult = diagnostic && <div className="ds-preview"><h3>{diagnostic.operation === 'connection_test' ? 'Connection test' : 'Query preview'}</h3><DiagnosticView value={diagnostic} /></div>;
  const eligibilityAlert = isNew && admin && !agents.some((agent) => supportsDatasourceDiagnostics(agent, draft.provider)) && <p className="datasource-alert">{agents.length === 0 ? 'Register and start an Almanac agent before adding a datasource.' : agents.some((agent) => agent.enabled && datasourceAgentState(agent, false, draft.provider) === 'unreported') ? 'Start your registered agent before assigning this datasource.' : datasourceAvailabilityMessage(undefined, agents, draft.provider)} <Button variant="outline" onClick={() => navigate('/agents')}>View agents</Button></p>;

  if (isNew) {
    return <>
      {createHeader}
      {error && <p ref={errorSummary} role="alert" tabIndex={-1} className="datasource-alert">{error}</p>}{notice && <p role="status" className="datasource-notice">{notice}</p>}
      {readonly ? <Panel heading="Access required"><p>Administrators create datasources and manage connection settings and credentials.</p></Panel> : <form className="ui-form ds-form" onSubmit={(event) => void submit(event)} noValidate>
        <FormSection step={1} title="Identity" hint="What is this source?">{connectionFields}</FormSection>
        <FormSection step={2} title="Connection" hint="Where and how to reach it?">{providerChoice}{connectionDetails}</FormSection>
        <FormSection step={3} title="Agent" hint="Which agent can reach it?" tools={testTools}>
          {eligibilityAlert}
          {agentPicker}
          <p className="ui-form-note"><span>{testAvailability}</span> Tests run on the agent and do not save anything.</p>
          {diagnosticResult}
        </FormSection>
        <FormActions note="The agent receives the configuration as soon as you save.">
          <Button variant="outline" onClick={() => navigate(returnToSLI ? '/slis/new' : '/datasources')}>{returnToSLI ? 'Back to SLI' : 'Cancel'}</Button>
          <Button type="submit" variant={returnToSLI ? 'primary' : 'outline'} pending={pending && !createAndAddSli} disabled={pending && createAndAddSli} onClick={() => { continueToSli.current = false; setCreateAndAddSli(false); }}>{uncertainSave ? 'Retry same create' : 'Create datasource'}</Button>
          {!returnToSLI && !uncertainSave && <Button type="submit" pending={pending && createAndAddSli} disabled={pending && !createAndAddSli} onClick={() => { continueToSli.current = true; setCreateAndAddSli(true); }}>Create and add an SLI</Button>}
        </FormActions>
      </form>}
    </>;
  }

  const reassignment = source?.reassignment;
  return <>
    <div className="ds-head">
      <div className="ds-head__copy">
        <nav className="app-breadcrumbs" aria-label="Breadcrumb"><a href="/datasources" data-app-route onClick={(event) => { event.preventDefault(); navigate('/datasources'); }}>Datasources</a><span aria-hidden="true">/</span><span aria-current="page">{source?.display_name ?? 'Datasource'}</span></nav>
        <h1 ref={heading} className="app-page-heading ds-head__title" tabIndex={-1}>{source?.display_name ?? 'Datasource'}</h1>
        {vocabulary && <p className="ds-head__status"><StatusMark tone={vocabulary.tone} label={`${vocabulary.label} · ${vocabulary.reason}`} /></p>}
        {source && <p className="ds-head__meta">{providerInfo(source.provider).label} · <span className="mono">{source.endpoint}</span> · every {source.polling_interval_seconds} s{selectedUsage ? ` · ${selectedUsage.count} SLI${selectedUsage.count === 1 ? '' : 's'}` : ''} · version {source.version}</p>}
      </div>
      <div className="ds-head__actions"><RefreshButton label="Refresh datasource" busy={pending} disabled={uncertainSave} lastRefreshed={updatedAt} onClick={() => void refreshReassignment()} />{testTools}</div>
    </div>
    {error && <p ref={errorSummary} role="alert" tabIndex={-1} className="datasource-alert">{error}</p>}{notice && <p role="status" className="datasource-notice">{notice}</p>}
    {reassignment && <section className="ds-banner" aria-labelledby="ds-updating-title"><h2 id="ds-updating-title">{reassignment.state === 'replacement_unavailable' ? 'Agent unavailable' : 'Updating datasource'}</h2>{reassignment.state === 'replacement_unavailable' ? <p>{agentName(reassignment.target_agent_id) ?? 'The replacement collector'} is unavailable. Choose another agent below or refresh after it recovers.</p> : <p>{`Waiting for ${agentName(reassignment.target_agent_id) ?? 'the replacement collector'} to apply its configuration.`}</p>}<p>The replacement can start without waiting for the previous agent. Results submitted by the previous agent are rejected.</p><div className="ds-banner__actions"><Button variant="outline" disabled={pending || uncertainSave} onClick={() => void refreshReassignment()}>Refresh reassignment</Button>{canPreview && <Button variant="outline" disabled={pending || uncertainSave || reassignmentStale} onClick={() => void cancelReassignment()}>{source?.agent_id === reassignment.target_agent_id ? 'Move back to previous agent' : 'Cancel reassignment'}</Button>}</div></section>}
    {!reassignment && sourceAgent && datasourceAgentState(sourceAgent, forCollection, source?.provider) === 'offline' && <section className="ds-banner" aria-label="Agent unreachable"><p>The assigned agent <b>{sourceAgent.display_name}</b> has not sent a heartbeat{sourceAgent.runtime?.last_heartbeat_at ? ` since ${clockFormat.format(new Date(sourceAgent.runtime.last_heartbeat_at))} UTC` : ''}. {selectedUsage?.count ? `Its ${selectedUsage.count} SLI${selectedUsage.count === 1 ? ' is' : 's are'} not collecting; intervals since then will show as missing. ` : ''}<a href={`/agents?agent=${sourceAgent.id}`} data-app-route>Open the agent</a> or move this datasource to another agent below.</p></section>}
    {source && <div className="ds-tiles">
      <div className="ds-tile"><span className="ds-tile__k">Agent</span><span className="ds-tile__v">{canPreview ? <StatusMark tone={sourceAgent ? agentOption(sourceAgent, forCollection, source.provider).tone ?? 'none' : 'none'} label={sourceAgent?.display_name ?? 'Unknown'} /> : 'Assigned'}</span><span className="ds-tile__s">{canPreview ? (sourceAgent?.runtime?.last_heartbeat_at ? `last heartbeat ${clockFormat.format(new Date(sourceAgent.runtime.last_heartbeat_at))} UTC · ${relativeAge(sourceAgent.runtime.last_heartbeat_at)}` : sourceAgent ? agentOption(sourceAgent, forCollection, source.provider).status : 'assigned agent not found') : 'agent details need editor or administrator access'}</span></div>
      <div className="ds-tile"><span className="ds-tile__k">Configuration</span><span className="ds-tile__v">{reassignment ? reassignment.state === 'replacement_unavailable' ? 'not confirmed' : 'updating' : canPreview ? previewReadiness === 'loading' ? 'checking…' : previewReadiness === 'available' ? `applied${selectedProvider?.applied_configuration_revision ? ` · rev ${selectedProvider.applied_configuration_revision}` : ''}` : previewReadiness === 'applying' || previewReadiness === 'still_applying' ? `applying${selectedProvider?.desired_configuration_revision ? ` · rev ${selectedProvider.applied_configuration_revision ?? '—'} of ${selectedProvider.desired_configuration_revision}` : ''}` : previewReadiness.replaceAll('_', ' ') : 'not checked'}</span><span className="ds-tile__s">{reassignment ? reassignment.state === 'replacement_unavailable' ? 'assigned agent unavailable' : 'waiting for configuration acknowledgement' : canPreview ? previewReadiness === 'available' ? 'agent has the current settings' : previewReadiness === 'loading' ? 'reading agent readiness' : 'agent does not confirm the current settings' : 'editor or administrator access required'}</span></div>
      <div className="ds-tile"><span className="ds-tile__k">Collection</span><span className="ds-tile__v">every {source.polling_interval_seconds} s</span><span className="ds-tile__s">auth {source.authentication.mode}{source.tls.insecure_skip_verify ? ' · TLS unverified' : source.tls.ca_pem ? ' · custom CA' : ''}</span></div>
      <div className="ds-tile"><span className="ds-tile__k">Used by</span><span className="ds-tile__v">{selectedUsage ? `${selectedUsage.count} SLI${selectedUsage.count === 1 ? '' : 's'}` : '—'}</span><span className="ds-tile__s">{selectedUsage ? selectedUsage.count === 0 ? 'no SLI uses it yet' : `${selectedUsage.names.join(', ')}${selectedUsage.count > selectedUsage.names.length ? `, +${selectedUsage.count - selectedUsage.names.length}` : ''}` : 'usage unavailable'}</span></div>
    </div>}
    <form className="ui-form ds-form" onSubmit={(event) => void submit(event)} noValidate>
      <FormSection title="Connection" hint="Where and how to reach it">{connectionFields}{providerChoice}{connectionDetails}{readonly && <p className="ui-form-note">Your role can view redacted connection settings. Administrators manage connection settings and credentials. Editors can change the assigned agent.</p>}</FormSection>
      {canPreview && <FormSection title="Agent" hint="Which agent runs the queries">{agentPicker}</FormSection>}
      {source && canPreview && <FormSection title="Test" hint="Runs on the assigned agent · nothing is saved">
        {admin && <p className="ui-form-note">{testAvailability}</p>}
        {!reassignment && <>
          <p role="status" className={previewReadiness === 'loading' ? 'sr-only' : 'datasource-readiness'}>{providerReadinessMessage(previewReadiness, selectedProvider)}</p>
          {previewReadiness !== 'available' && previewReadiness !== 'loading' && <div><Button variant="outline" disabled={pending} onClick={() => { setError(''); refreshReadiness(); }}>Check readiness</Button></div>}
          <QueryEditor id="datasource-query" language={providerInfo(draft.provider).language} label={`${providerInfo(draft.provider).language} query`} placeholder={providerInfo(draft.provider).example} value={query} disabled={pending} onChange={setQuery} rows={2} />
          <p className="ui-hint">{draft.provider === 'prometheus' ? 'Returns the latest value per series; use it to check labels before writing SLI queries.' : `Evaluates one settled ${draft.polling_interval_seconds}-second interval. ${draft.provider === 'loki' ? '$interval expands to this cadence.' : 'Almanac supplies the start and end bounds.'}`} Results are diagnostic only and do not create observations.</p>
          <div className="ds-banner__actions"><Button pending={pending} disabled={pending || previewReadiness !== 'available'} onClick={() => void runDiagnostic('preview')}><span aria-hidden="true">▶ </span>Run preview</Button>{diagnostic && !terminal(diagnostic) && <Button variant="outline" pending={cancelSubmitting} disabled={cancelSubmitting} onClick={() => void cancelDiagnostic()}>Cancel diagnostic</Button>}</div>
        </>}
        {diagnosticResult}
      </FormSection>}
      {canPreview && <FormActions note="Changing agent sends configuration immediately; Updating clears when the agent acknowledges it. Collection freshness is shown separately.">
        <Button variant="outline" disabled={!dirty || pending || uncertainSave} onClick={() => { if (source) setDraft(fromDatasource(source)); }}>Discard changes</Button>
        <Button type="submit" pending={pending} disabled={Boolean(reassignment) && draft.agent_id === source?.agent_id && !uncertainSave}>{uncertainSave ? 'Reconcile save' : 'Save settings'}</Button>
      </FormActions>}
    </form>
  </>;
}
