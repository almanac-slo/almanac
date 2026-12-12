import { type SliCreateRequest } from './client.ts';
import { providerInfo } from '../datasources/providers.ts';
import { useEffect, useRef, useState, type FormEvent, type RefObject } from 'react';
import { createAgentClient, type Agent } from '../agents/client.ts';
import { Button, Combobox, FormActions, FormSection, PageHeader, Panel, QueryEditor, SegmentedControl, TextField, type ComboboxOption } from '../components/ui/index.ts';
import { type Datasource } from '../datasources/client.ts';
import { journeyContentReady } from '../telemetry/client.ts';
import { slis, UUID, safeError, roleCanWrite, loadSources, navigate, type ScreenProps, usePageHeading } from './page.tsx';

const SLI_NAME = /^[a-z0-9](?:[-a-z0-9]{0,61}[a-z0-9])?$/;
function suggestName(value: string) {
  return value.normalize('NFKD').replace(/\p{M}/gu, '').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 63).replace(/-+$/g, '');
}

type CreateDraft = { name: string; displayName: string; datasourceID: string; goodQuery: string; totalQuery: string };
export type CreateIntent = { body: string; key: string };
const emptyDraft: CreateDraft = { name: '', displayName: '', datasourceID: '', goodQuery: '', totalQuery: '' };

// Agents are read in bounded pages so datasources assigned beyond the first page keep their agent's name and state.
async function loadAgents(client: ReturnType<typeof createAgentClient>, signal: AbortSignal): Promise<Agent[]> {
  const items: Agent[] = [];
  let cursor = '';
  for (let page = 0; page < 5; page += 1) {
    const result = await client.list({ signal, limit: 200, ...(cursor ? { cursor } : {}) });
    items.push(...result.items);
    cursor = result.next_cursor;
    if (!cursor) break;
  }
  return items;
}

function makeIdempotencyKey(): string {
  if (typeof window.crypto?.randomUUID === 'function') return window.crypto.randomUUID();
  const random = Math.random().toString(36).slice(2);
  return `sli-${Date.now()}-${random}`;
}

export function SliCreate({ context, routeGeneration, listHref, createIntent }: ScreenProps & {
  listHref: string;
  createIntent: RefObject<CreateIntent | null>;
}) {
  const agentClient = useRef<ReturnType<typeof createAgentClient> | null>(null);
  if (!agentClient.current) agentClient.current = createAgentClient();
  const [sources, setSources] = useState<Datasource[]>([]);
  const [agents, setAgents] = useState<Agent[]>([]);
  const [fieldErrors, setFieldErrors] = useState<Partial<Record<keyof CreateDraft, string>>>({});
  const [pendingAction, setPendingAction] = useState<'create' | 'create-slo' | null>(null);
  const [draft, setDraft] = useState<CreateDraft>(emptyDraft);
  const [loading, setLoading] = useState(true);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  const [formError, setFormError] = useState('');
  const [sourceError, setSourceError] = useState('');
  const [loadRevision, setLoadRevision] = useState(0);
  const nameEdited = useRef(false);
  const previousSource = useRef<Datasource | undefined>(undefined);
  const titleRef = usePageHeading(loading);
  const canWrite = roleCanWrite(context);
  useEffect(() => {
    if (loading) return;
    journeyContentReady('management', !!error || !!sourceError);
  }, [loading, error, sourceError]);

  useEffect(() => {
    const request = new AbortController();
    let active = true;
    const generation = routeGeneration.current;
    const current = () => active && generation === routeGeneration.current;
    setLoading(true);
    setError('');
    setFormError('');
    setSourceError('');
    setPending(false);
    setSources([]);
    setAgents([]);
    setFieldErrors({});
    setPendingAction(null);
    const load = async () => {
      try {
        if (!canWrite) throw new Error('Editor or administrator access is required to create an SLI.');
        try {
          const page = await loadSources(request.signal);
          if (!current()) return;
          setSources(page);
          const selected = new URL(window.location.href).searchParams.get('datasource');
          previousSource.current = undefined;
          setDraft({ ...emptyDraft, datasourceID: selected ? (page.some((source) => source.id === selected) ? selected : '') : page.length === 1 ? page[0]!.id : '' });
          nameEdited.current = false;
          if (context.session?.role === 'administrator' && !context.session.restricted) {
            void loadAgents(agentClient.current!, request.signal).then((value) => { if (current()) setAgents(value); }).catch(() => undefined);
          }
        } catch { if (current() && !request.signal.aborted) setSourceError('Datasources could not be loaded. Try again.'); }
      } catch (failure) {
        if (current() && !request.signal.aborted) {setError(safeError(failure));}
      } finally {
        if (current()) setLoading(false);
      }
    };
    void load();
    return () => { active = false; request.abort(); };
  }, [context.session?.role, context.session?.restricted, routeGeneration, canWrite, loadRevision]);

  function updateDraft(key: keyof CreateDraft, value: string) {
    setDraft((current) => ({ ...current, [key]: value }));
    setFormError('');
    setFieldErrors((current) => (current[key] ? { ...current, [key]: undefined } : current));
  }

  async function submitCreate(event: FormEvent<HTMLFormElement> | undefined, thenSlo = false) {
    event?.preventDefault();
    setFormError('');
    const problems: Partial<Record<keyof CreateDraft, string>> = {};
    if (!draft.displayName.trim()) problems.displayName = 'Enter a display name.';
    if (!SLI_NAME.test(draft.name)) problems.name = 'Use lowercase letters, numbers, or hyphens for the identifier, starting and ending with a letter or number.';
    if (!UUID.test(draft.datasourceID)) problems.datasourceID = 'Choose an existing datasource.';
    if (!draft.goodQuery.trim()) problems.goodQuery = 'Enter a good events query.';
    if (!draft.totalQuery.trim()) problems.totalQuery = 'Enter a total events query.';
    const errors = Object.values(problems);
    setFieldErrors(problems);
    if (errors.length) { setFormError(errors.join(' ')); titleRef.current?.focus(); return; }
    const input: SliCreateRequest = {
      name: draft.name,
      display_name: draft.displayName.trim(),
      datasource_id: draft.datasourceID,
      measurement_kind: 'event_counts',
      component_mode: 'interval_count',
      good_query: draft.goodQuery.trim(),
      total_query: draft.totalQuery.trim(),
    };
    const body = JSON.stringify(input);
    if (createIntent.current?.body !== body) createIntent.current = { body, key: makeIdempotencyKey() };
    setPending(true);
    setPendingAction(thenSlo ? 'create-slo' : 'create');
    const generation = routeGeneration.current;
    try {
      const created = await slis.create(input, context, createIntent.current.key);
      if (generation !== routeGeneration.current) return;
      createIntent.current = null;
      navigate(thenSlo ? `/slos/new?sli=${created.id}` : `/slis/${created.id}`);
    } catch (failure) {
      if (generation !== routeGeneration.current) return;
      setFormError(safeError(failure));
      titleRef.current?.focus();
    } finally { if (generation === routeGeneration.current) { setPending(false); setPendingAction(null); } }
  }

  if (loading) return <><PageHeader title="New SLI" summary="Three steps: name it, choose where the data lives, write the two queries." breadcrumb={{ label: 'SLIs', href: listHref, current: 'New SLI' }} headingRef={titleRef} /><span className="sr-only" role="status">Opening SLIs</span></>;
  const selectedSource = sources.find((source) => source.id === draft.datasourceID);
  const querySource = selectedSource ?? previousSource.current;
  const provider = providerInfo(querySource?.provider ?? 'prometheus');
  const interval = querySource?.polling_interval_seconds ?? 60;
  const agentByID = new Map(agents.map((item) => [item.id, item] as const));
  const options: ComboboxOption[] = sources.map((source) => {
    const agent = agentByID.get(source.agent_id);
    // A disabled agent is not operational whatever its last report said.
    const disabled = agent ? !agent.enabled : false;
    const reach = agent && !disabled ? agent.runtime?.reachability : undefined;
    const cadence = `${providerInfo(source.provider).label} · ${source.polling_interval_seconds} s cadence`;
    return {
      id: source.id,
      label: source.display_name,
      keywords: `${source.name} ${source.provider} ${agent?.display_name ?? ''}`,
      tone: disabled ? 'stale' : reach === 'connected' ? 'healthy' : reach ? 'stale' : 'none',
      status: !agent ? providerInfo(source.provider).label : disabled ? 'Agent disabled' : reach === 'connected' ? 'Healthy' : reach === 'unreachable' ? 'Agent unreachable' : reach === 'incompatible' ? 'Agent incompatible' : 'Agent not yet reporting',
      detail: agent ? `${cadence} · agent ${agent.display_name} · ${disabled ? 'disabled' : reach ?? 'not yet reporting'}` : cadence,
      summaryMessage: disabled ? 'The assigned agent is disabled. Collection cannot start until the datasource is moved to an enabled agent.' : reach && reach !== 'connected' ? 'You can still create the SLI. Collection starts when the agent reconnects.' : undefined,
    };
  });
  const administrator = context.session?.role === 'administrator';
  return <>
    <PageHeader title="New SLI" summary="Three steps: name it, choose where the data lives, write the two queries." breadcrumb={{ label: 'SLIs', href: listHref, current: 'New SLI' }} headingRef={titleRef} />
    {error && <p className="sli-error" role="alert">{error}</p>}
    {!canWrite ? <Panel heading="Access required"><p>Editor or administrator access is required to create SLIs.</p></Panel>
      : sourceError ? <div className="sli-empty"><p role="alert">{sourceError}</p><Button variant="outline" onClick={() => setLoadRevision((revision) => revision + 1)}>Try again</Button></div>
      : sources.length === 0 ? <div className="sli-empty"><p>{administrator ? 'Add a datasource to create an SLI.' : 'Ask an administrator to add a datasource before creating an SLI.'}</p>{administrator && <Button onClick={() => navigate('/datasources/new?return=slis')}>Add datasource</Button>}<Button variant="outline" onClick={() => navigate('/slis')}>Back to SLIs</Button></div>
        : <form className="ui-form sli-form" onSubmit={(event) => void submitCreate(event)} noValidate>
          <FormSection step={1} title="Identity" hint="What is this indicator?">
            <div className="ui-form-grid">
              <TextField id="sli-display-name" label="Display name" value={draft.displayName} onChange={(event) => { const value = event.target.value; setDraft((current) => ({ ...current, displayName: value, ...(!nameEdited.current ? { name: suggestName(value) } : {}) })); setFormError(''); setFieldErrors((current) => ({ ...current, displayName: undefined, ...(!nameEdited.current ? { name: undefined } : {}) })); }} hint="Name what you measure, not the query." error={fieldErrors.displayName} />
              <TextField id="sli-name" label="Identifier" value={draft.name} onChange={(event) => { nameEdited.current = true; updateDraft('name', event.target.value); }} hint="Suggested from the display name; lowercase letters, numbers and hyphens. Used in the API and CLI, fixed after creation." autoComplete="off" error={fieldErrors.name} />
            </div>
          </FormSection>
          <FormSection step={2} title="Source" hint="Where does the data live?">
            <Combobox id="sli-datasource" label="Datasource" options={options} value={draft.datasourceID || null} onChange={(id) => { const next = sources.find((source) => source.id === id); const previous = selectedSource ?? previousSource.current; const previousProvider = previous?.provider ?? 'prometheus'; if (!id) previousSource.current = previous; if (next) previousSource.current = next; if (previousProvider && next && previousProvider !== next.provider) { setDraft((current) => ({ ...current, datasourceID: id ?? '', goodQuery: '', totalQuery: '' })); setFieldErrors({}); setFormError(''); } else updateDraft('datasourceID', id ?? ''); }} placeholder="Type a datasource name, provider or agent…" hint="Queries run on the agent assigned to the datasource you pick, at the datasource’s cadence." error={fieldErrors.datasourceID} noMatch={{ text: (term) => `No datasource matches “${term}”.`, ...(administrator ? { action: { label: () => 'Add a datasource', onSelect: () => navigate('/datasources/new?return=slis') } } : {}) }} />
          </FormSection>
          <FormSection step={3} title="Measurement" hint="What is good, what is total?" tools={<SegmentedControl size="sm" label="Measurement kind" value="event_counts" onChange={() => undefined} options={[{ value: 'event_counts', label: 'Ratio · two queries' }, { value: 'fraction', label: 'Single fraction', disabled: true, title: 'Not available yet · needs collector support' }, { value: 'threshold', label: 'Threshold', disabled: true, title: 'Not available yet · needs collector support' }]} />}>
            <p className="ui-form-note">The SLI is <b>good ÷ total</b> for every interval. Write a {provider.language} query for each; both must return one integral count per {interval}-second interval, and good must be a subset of total.</p>
            <div className="ui-form-grid sli-queries">
              <div className={fieldErrors.goodQuery ? 'sli-query--invalid' : undefined}><QueryEditor language={provider.language} placeholder={provider.example.replaceAll('$interval', `${interval}s`)} id="sli-good-query" label="Good events" value={draft.goodQuery} onChange={(value) => updateDraft('goodQuery', value)} aria-invalid={fieldErrors.goodQuery ? true : undefined} aria-describedby={fieldErrors.goodQuery ? 'sli-good-query-error' : undefined} />{fieldErrors.goodQuery && <p className="ui-error" id="sli-good-query-error">{fieldErrors.goodQuery}</p>}</div>
              <div className={fieldErrors.totalQuery ? 'sli-query--invalid' : undefined}><QueryEditor language={provider.language} placeholder={provider.example.replaceAll('$interval', `${interval}s`)} id="sli-total-query" label="Total events" value={draft.totalQuery} onChange={(value) => updateDraft('totalQuery', value)} aria-invalid={fieldErrors.totalQuery ? true : undefined} aria-describedby={fieldErrors.totalQuery ? 'sli-total-query-error' : undefined} />{fieldErrors.totalQuery && <p className="ui-error" id="sli-total-query-error">{fieldErrors.totalQuery}</p>}</div>
            </div>
            {querySource && querySource.provider !== 'prometheus' && <p className="ui-form-note">{querySource.provider === 'loki' ? 'Count one log event per request. Use [$interval] in count_over_time; Almanac replaces it with the datasource cadence. Missing results stay unknown; return an explicit zero for no matching good events.' : 'Count one server or root span per request. Sampling and dropped spans change the measured population; Almanac does not extrapolate. Filter individual durations for latency SLOs; do not use a percentile as a count.'} {querySource.provider === 'victoriatraces' ? 'End each component with an ungrouped stats count(); Almanac supplies the interval bounds.' : querySource.provider === 'tempo' ? 'End each component with ungrouped count_over_time(); Almanac supplies the interval bounds.' : ''}</p>}
            <div className="sli-query-foot">
              <span>{querySource?.provider === 'victoriatraces' ? 'Use ungrouped stats count() for one count. Query options are not supported.' : querySource?.provider === 'tempo' ? 'Use ungrouped count_over_time() for one count.' : 'Returns more than one series? Aggregate it with sum().'}</span>
              <span>{querySource?.provider === 'loki' ? 'Use count_over_time with [$interval] to count log events.' : querySource?.provider === 'victoriatraces' || querySource?.provider === 'tempo' ? 'Almanac supplies the canonical interval bounds.' : 'Return an explicit integer event count for the interval; rates and interpolated estimates are not counts.'}</span>
            </div>
            <p className="ui-form-note">Create saves a result from recent data already in your datasource, then continues at the datasource’s cadence. The first interval can precede creation.</p>
          </FormSection>
          {formError && <p className="sli-error" role="alert">{formError}</p>}
          <FormActions note="Collection starts as soon as you save.">
            <Button variant="outline" onClick={() => navigate(listHref)}>Cancel</Button>
            <Button type="submit" variant="outline" pending={pendingAction === 'create'} disabled={pending && pendingAction !== 'create'}>Create SLI</Button>
            <Button pending={pendingAction === 'create-slo'} disabled={pending && pendingAction !== 'create-slo'} onClick={() => void submitCreate(undefined, true)}>Create SLI and add an SLO</Button>
          </FormActions>
        </form>}
  </>;
}
