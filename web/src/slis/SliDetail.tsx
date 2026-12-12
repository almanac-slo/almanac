import { SliBackfills } from './SliBackfills.tsx';
import { SliMeasurementHistory } from './SliMeasurementHistory.tsx';
import { type SliMeasurementPeriod, type Sli, type SliObservation, type SliObservationPage } from './client.ts';
import { SliMeasurementsChart, intervalTime } from '../components/charts/SliMeasurementsChart.tsx';
import { buildMeasurements, countText, measurementLabels, measurementInterval } from './measurements.ts';
import { SliObjectives } from './SliObjectives.tsx';
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { createAgentClient, type Agent } from '../agents/client.ts';
import { Button, Dialog, Panel, RefreshButton, SegmentedControl, StatusMark, TextField } from '../components/ui/index.ts';
import { type Datasource } from '../datasources/client.ts';
import { clockFormat, clockTime, relativeAge, sliVocabulary } from './vocabulary.ts';
import { journeyContentReady } from '../telemetry/client.ts';
import { slis, safeError, roleCanWrite, loadSources, navigate, PageTitle, formatTime, type ScreenProps, usePageHeading } from './page.tsx';

function Breadcrumb({ current, parentHref }: { current: string; parentHref: string }) {
  return <nav className="app-breadcrumbs" aria-label="Breadcrumb"><a href={parentHref} data-app-route>SLIs</a><span aria-hidden="true">/</span><span aria-current="page">{current}</span></nav>;
}

// The list projection is found by following the bounded search pages until the SLI's own ID appears.
async function findProjection(name: string, id: string, signal?: AbortSignal): Promise<Sli | null> {
  let cursor = '';
  for (let page = 0; page < 5; page += 1) {
    const result = await slis.list(200, cursor, signal, name, '');
    const match = result.items.find((item) => item.id === id);
    if (match) return match;
    cursor = result.next_cursor;
    if (!cursor) break;
  }
  return null;
}

const measurementPeriods = (['1h', '3h', '6h', '24h', '7d', '30d'] as const).map(value => ({value, label: value}));

type HistoryFilter = 'all' | 'problems';

export function SliDetail({ context, routeGeneration, id, listHref }: ScreenProps & { id: string; listHref: string }) {
  const agentClient = useRef<ReturnType<typeof createAgentClient> | null>(null);
  if (!agentClient.current) agentClient.current = createAgentClient();
  const [sources, setSources] = useState<Datasource[]>([]);
  const [sli, setSli] = useState<Sli | null>(null);
  const [projection, setProjection] = useState<Sli | null>(null);
  const [projectionMissing, setProjectionMissing] = useState(false);
  const [agent, setAgent] = useState<Agent | null>(null);
  const [agentError, setAgentError] = useState(false);
  const [etag, setETag] = useState('');
  const [measurementSelection, setMeasurementSelection] = useState<{id: string; period: '1h' | SliMeasurementPeriod} | null>(null);
  const measurementPeriod = measurementSelection && measurementSelection.id === id ? measurementSelection.period : '1h';
  const [measurementRefresh, setMeasurementRefresh] = useState(0);
  const [history, setHistory] = useState<SliObservation[]>([]);
  const [missing, setMissing] = useState<SliObservationPage['missing_intervals']>([]);
  const [earliest, setEarliest] = useState('');
  const [nextCursor, setNextCursor] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [loading, setLoading] = useState(true);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  const [historyBusy, setHistoryBusy] = useState(false);
  const [historyLoaded, setHistoryLoaded] = useState(false);
  const [formError, setFormError] = useState('');
  const [historyError, setHistoryError] = useState('');
  const [sourceError, setSourceError] = useState('');
  const [updatedAt, setUpdatedAt] = useState('');
  const [editOpen, setEditOpen] = useState(false);
  const [historyFilter, setHistoryFilter] = useState<HistoryFilter>('all');
  const [historyWindow, setHistoryWindow] = useState<{start:string|null;end:string|null}>({start:null,end:null});
  const [historyStart,setHistoryStart]=useState<string|null>(null);
  const [supportOpen,setSupportOpen]=useState(false);
  const supportTrigger=useRef<HTMLElement|null>(null);
  const editTrigger = useRef<HTMLElement>(null);
  const historyRequest = useRef(0);
  const detailSignal = useRef<AbortSignal | undefined>(undefined);
  const loadedHistory = useRef<{ start: string | null; end: string | null; paginated: boolean } | null>(null);
  const titleRef = usePageHeading(loading);
  const canWrite = roleCanWrite(context);
  const measurements=useMemo(()=>buildMeasurements(history,historyWindow.start,historyWindow.end,sli?.polling_interval_seconds??60),[history,historyWindow,sli?.polling_interval_seconds]);
  const exactRows=useMemo(()=>buildMeasurements(history,historyStart,historyWindow.end,sli?.polling_interval_seconds??60).intervals.reverse(),[history,historyStart,historyWindow.end,sli?.polling_interval_seconds]);
  useEffect(() => {
    if (loading) return;
    if (!historyBusy && (historyLoaded || error || historyError)) journeyContentReady('sli.detail', !!error || !!historyError);
  }, [loading, historyBusy, historyLoaded, error, historyError]);

  useEffect(() => {
    const request = new AbortController();
    detailSignal.current = request.signal;
    loadedHistory.current = null;
    let active = true;
    const generation = routeGeneration.current;
    const current = () => active && generation === routeGeneration.current;
    const load = async () => {
      try {
        const resource = await slis.get(id, request.signal);
        if (!current()) return;
        setSli(resource.sli);
        setDisplayName(resource.sli.display_name);
        setETag(resource.etag);
        setUpdatedAt(clockFormat.format(new Date()));
        if (context.session?.role === 'administrator' && !context.session.restricted) {
          void agentClient.current!.get(resource.sli.agent_id, { signal: request.signal }).then((value) => { if (current()) setAgent(value.agent); }).catch(() => { if (current() && !request.signal.aborted) setAgentError(true); });
        }
        const historyID = ++historyRequest.current;
        setHistoryBusy(true);
        void fetchHistory(id, historyID, generation, '', request.signal, resource.sli.polling_interval_seconds);
        void loadSources(request.signal).then((value) => { if (current()) setSources(value); }).catch(() => { if (current() && !request.signal.aborted) setSourceError('Datasource names could not be loaded.'); });
        // The list projection carries the bounded recent strip and linked objectives; the detail read omits them.
        void findProjection(resource.sli.name, resource.sli.id, request.signal).then((found) => { if (current()) { setProjection(found); setProjectionMissing(!found); } }).catch(() => { if (current() && !request.signal.aborted) setProjectionMissing(true); });
      } catch (failure) {
        if (current() && !request.signal.aborted) {setError(safeError(failure));}
      } finally {
        if (current()) setLoading(false);
      }
    };
    void load();
    return () => { active = false; request.abort(); };
  }, [context.session?.role, context.session?.restricted, routeGeneration, id]);

  const fetchHistory = useCallback(async (id: string, requestID: number, generation: number, cursor: string,
    signal: AbortSignal | undefined, cadence: number, preserveOlder = false) => {
    const current = () => generation === routeGeneration.current && requestID === historyRequest.current && !signal?.aborted;
    try {
      const requested=cursor?50:Math.max(1,Math.ceil(3600/cadence));
      const page = await slis.observations(id, Math.min(200,requested), cursor, signal);
      if (!current()) return;
      let items=page.items,missingIntervals=page.missing_intervals,next=page.next_cursor,start=page.inspected_start;
      // The history API counts canonical intervals, including gaps; 15-second cadence needs two pages.
      if(!cursor&&requested>200&&next&&start&&page.inspected_end&&Date.parse(page.inspected_end)-Date.parse(start)===200*cadence*1000) {
        const older=await slis.observations(id,requested-200,next,signal);
        if(!current())return;
        if(Date.parse(older.inspected_end??'')!==Date.parse(start))throw new Error('Observation history did not continue its inspected range.');
        items=[...items,...older.items];missingIntervals=[...missingIntervals,...older.missing_intervals];next=older.next_cursor;start=older.inspected_start??start;
      }
      const loaded = loadedHistory.current;
      const first = Date.parse(start ?? '');
      const keepOlder = preserveOlder && loaded?.paginated && Date.parse(loaded.start ?? '') < first &&
        Date.parse(loaded.end ?? '') >= first;
      setHistory(previous => cursor ? [...previous, ...items] :
        keepOlder ? [...items, ...previous.filter(row => Date.parse(row.interval_end) <= first)] : items);
      setMissing(previous => cursor ? [...previous, ...missingIntervals] : keepOlder ? [...missingIntervals, ...previous
        .filter(range => Date.parse(range.interval_start) < first)
        .map(range => Date.parse(range.interval_end) > first ? { ...range, interval_end: start! } : range)] : missingIntervals);
      if (!cursor) setHistoryWindow({start, end:page.inspected_end});
      const oldest = keepOlder || (cursor && loaded?.start && (!start || Date.parse(loaded.start) < first))
        ? loaded!.start : start;
      setHistoryStart(oldest);
      loadedHistory.current = { start: oldest, end: cursor ? loaded?.end ?? page.inspected_end : page.inspected_end,
        paginated: Boolean(cursor || keepOlder) };
      setEarliest(page.earliest_queryable_interval_start);
      if (!keepOlder) setNextCursor(next);
      setHistoryLoaded(true);
    } catch (failure) {
      if (current()) setHistoryError(safeError(failure));
    } finally {
      if (current()) setHistoryBusy(false);
    }
  }, []);

  const cadence = sli?.polling_interval_seconds ?? 60;
  const refreshBackfilledMeasurements = useCallback((earlierFrom?: string) => {
    setMeasurementRefresh(value => value + 1);
    if (earlierFrom) {
      setSli(current => current && { ...current, effective_from: earlierFrom });
    } else {
      setHistoryBusy(true);
      setHistoryError('');
      void fetchHistory(id, ++historyRequest.current, routeGeneration.current, '', detailSignal.current, cadence, true);
    }
  }, [id, cadence, fetchHistory]);

  async function refreshDetail() {
    const generation = routeGeneration.current;
    const historyID = ++historyRequest.current;
    setPending(true);
    setHistoryBusy(true);
    setError('');
    setHistoryError('');
    try {
      const resource = await slis.get(id);
      if (generation !== routeGeneration.current) return;
      setSli(resource.sli);
      setDisplayName((current) => current === sli?.display_name ? resource.sli.display_name : current);
      setETag(resource.etag);
      setMeasurementRefresh(value => value + 1);
      setUpdatedAt(clockFormat.format(new Date()));
      void loadSources().then((value) => { if (generation === routeGeneration.current) { setSources(value); setSourceError(''); } }).catch(() => { if (generation === routeGeneration.current) setSourceError('Datasource names could not be loaded. Refresh to try again.'); });
      if (context.session?.role === 'administrator' && !context.session.restricted) {
        void agentClient.current!.get(resource.sli.agent_id).then((value) => { if (generation === routeGeneration.current) { setAgent(value.agent); setAgentError(false); } }).catch(() => { if (generation === routeGeneration.current) setAgentError(true); });
      }
      void findProjection(resource.sli.name, resource.sli.id).then((found) => { if (generation === routeGeneration.current) { setProjection(found); setProjectionMissing(!found); } }).catch(() => { if (generation === routeGeneration.current) setProjectionMissing(true); });
      await fetchHistory(id, historyID, generation, '', undefined, resource.sli.polling_interval_seconds);
    } catch (failure) {
      if (generation === routeGeneration.current) setError(safeError(failure));
      if (generation === routeGeneration.current && historyID === historyRequest.current) {
        setHistoryError('Observation history could not be refreshed.');
        setHistoryBusy(false);
      }
    }
    finally { if (generation === routeGeneration.current) setPending(false); }
  }

  async function loadMoreHistory() {
    if (!nextCursor) return;
    const generation = routeGeneration.current;
    const historyID = ++historyRequest.current;
    setHistoryBusy(true);
    setHistoryError('');
    await fetchHistory(id, historyID, generation, nextCursor, undefined, cadence);
  }

  async function saveMetadata(event: FormEvent<HTMLFormElement>): Promise<boolean> {
    event.preventDefault();
    if (!sli || !canWrite) return false;
    if (!displayName.trim()) { setFormError('Enter a display name.'); return false; }
    const generation = routeGeneration.current;
    setPending(true);
    setError('');
    try {
      const updated = await slis.updateMetadata(sli.id, etag, displayName, context);
      if (generation !== routeGeneration.current) return false;
      setSli(updated);
      setETag(`"sli:${updated.id}:${updated.version}"`);
      setFormError('');
      return true;
    } catch (failure) { if (generation === routeGeneration.current) setFormError(safeError(failure)); return false; }
    finally { if (generation === routeGeneration.current) setPending(false); }
  }

  if (loading) return <><PageTitle title="SLI details" /><span className="sr-only" role="status">Opening SLIs</span></>;
  if (error && !sli) return <><PageTitle title="SLI unavailable" headingRef={titleRef} /><Panel heading="SLI could not be loaded"><p role="alert">{error}</p><Button variant="outline" onClick={() => navigate('/slis')}>Back to SLIs</Button></Panel></>;
  if (!sli) return null;
  const datasource=sources.find(item=>item.id===sli.datasource_id),latest=sli.latest_observation,words=sliVocabulary(sli);
  const latestInterval=latest?measurementInterval(latest):null;
  const wholeHour=historyWindow.start&&historyWindow.end&&Date.parse(historyWindow.end)-Date.parse(historyWindow.start)===3600_000;
  const visibleRows=historyFilter==='problems'?exactRows.filter(row=>row.state!=='observed'&&row.state!=='zero'):exactRows;
  const problems=exactRows.filter(row=>row.state!=='observed'&&row.state!=='zero').length;
  const withoutRatio=exactRows.filter(row=>row.ratio===null).length;
  const openDetails=(id:string)=>{const details=document.getElementById(id) as HTMLDetailsElement|null;if(details){details.open=true;details.scrollIntoView?.({block:'start'});details.querySelector('summary')?.focus();}};
  const openEdit=()=>{editTrigger.current=document.activeElement instanceof HTMLElement?document.activeElement:null;setFormError('');setEditOpen(true);};
  const date=historyWindow.start?new Date(historyWindow.start).toLocaleDateString('en-GB',{day:'2-digit',month:'short',year:'numeric',timeZone:'UTC'}):null;
  const latestMeasurement = <div><dt>{sli.polling_interval_seconds===60?'Latest minute':'Latest interval'}</dt><dd>{latestInterval?.ratio!==null&&latestInterval?.ratio!==undefined?`${latestInterval.ratio}%`:latestInterval?measurementLabels[latestInterval.state]:'Waiting for data'}</dd><p>{latestInterval?.good!==null&&latestInterval?.good!==undefined&&latestInterval.total!==null?`${countText(latestInterval.good)} / ${countText(latestInterval.total)} good · ${intervalTime(latestInterval)}`:latestInterval?latestInterval.detail:'No observation has been recorded yet; this does not mean the counts are zero. The first saved interval can precede creation.'}</p></div>;
  return <article className="sli-detail" key={sli.id}>
    <Breadcrumb current={sli.display_name} parentHref={listHref}/>
    <div className="sli-detail-head"><div className="sli-detail-head__copy"><h1 ref={titleRef} tabIndex={-1} className="app-page-heading sli-detail-head__title">{sli.display_name}</h1><div className="sli-detail-head__status"><StatusMark tone={words.tone} label={words.label}/><span>{latest?`Latest interval ended ${clockTime(latest.interval_end)} · ${relativeAge(latest.interval_end)}`:words.reason}</span></div></div><div className="sli-detail-head__actions"><RefreshButton label="Refresh SLI" busy={pending} lastRefreshed={updatedAt} onClick={()=>void refreshDetail()}/><Button variant="ghost" onClick={()=>openDetails('sli-definition')}>View queries</Button>{canWrite&&<Button variant="outline" onClick={openEdit}>Edit SLI</Button>}{canWrite&&<Button variant="outline" onClick={()=>navigate(`/slos/new?sli=${sli.id}`)}>New SLO</Button>}</div></div>
    <p className="sli-definition-line"><strong>Good events ÷ total events.</strong> Each query defines which events count. Measured every {sli.polling_interval_seconds===60?'minute':`${sli.polling_interval_seconds} seconds`}.</p>
    {error&&<p className="sli-error" role="alert">{error}</p>}{sourceError&&<p className="sli-error" role="alert">{sourceError}</p>}{agentError&&<p className="sli-error" role="alert">Agent name could not be refreshed. Refresh to try again.</p>}
    <div className="sli-measurement-ranges">
      <SegmentedControl size="sm" label="Measurement history range" options={measurementPeriods} value={measurementPeriod}
        onChange={period => setMeasurementSelection({id: sli.id, period})}/>
      {datasource?.provider==='prometheus'&&<Button variant="ghost" onClick={()=>openDetails('sli-backfills')}>Review backfill</Button>}
    </div>
    <section className="sli-detail-card sli-measurements-panel" aria-labelledby="sli-measurements-title" aria-busy={historyBusy}>
      <header><h2 id="sli-measurements-title">Measurements</h2><span className="hint">{measurementPeriod!=='1h'?null:date&&measurements.intervals.length?`${date} · ${intervalTime({start:historyWindow.start!,end:historyWindow.end!})}`:'No inspected intervals yet'}</span><div className="tools"><Button variant="ghost" onClick={()=>openDetails('sli-intervals')}>{measurementPeriod==='1h'?'Exact values ↓':'Recent intervals ↓'}</Button></div></header>
      {measurementPeriod !== '1h'
        ? <div className="sli-measurements-body"><SliMeasurementHistory key={`${sli.id}:${measurementPeriod}`} id={sli.id} period={measurementPeriod} cadence={sli.polling_interval_seconds} refresh={measurementRefresh} latest={latestMeasurement}/></div>
        : <>
      <div className="sli-measurements-body">
        <dl className="sli-measurement-summary">{latestMeasurement}<div><dt>{`Observed requests · ${wholeHour?'this hour':'shown period'}`}</dt><dd>{measurements.ratio!==null?`${measurements.ratio}%`:'—'}</dd><p>{measurements.total!=='0'?`${countText(measurements.bad)} unsuccessful / ${countText(measurements.total)} total`:'No observed traffic in this period.'}</p></div><div><dt>{`Data coverage · ${wholeHour?'this hour':'shown period'}`}</dt><dd className={measurements.counts.failed+measurements.counts.missing+measurements.counts.partial?'is-warning':''}>{measurements.counts.observed+measurements.counts.zero+measurements.counts.empty} <small>/ {measurements.intervals.length} {sli.polling_interval_seconds===60?'min':'intervals'}</small></dd><p>{measurements.counts.failed} query errors · {measurements.counts.missing} missing{measurements.counts.partial?` · ${measurements.counts.partial} partial`:''}{measurements.counts.empty?` · ${measurements.counts.empty} known empty`:''}{measurements.counts.zero?` · ${measurements.counts.zero} zero traffic`:''}</p></div></dl>
        {!latest&&<p className="sli-first-result">Almanac saves the most recent complete interval, allowing {sli.settling_delay_seconds} seconds for source data to settle. {sli.agent_reachability==='unreachable'||sli.agent_reachability==='disabled'?'The assigned agent is unavailable.':sli.activation_state==='blocked'||sli.collection_progress==='blocked'?'Collection is blocked. Check the agent and datasource.':'The first query runs after the assigned agent receives its configuration and is ready.'}</p>}
        {historyBusy&&<span className="sr-only" role="status">Refreshing observation history</span>}
        {historyError&&<p className="sli-error" role="alert">{historyError}</p>}
        {measurements.intervals.length>0?<SliMeasurementsChart intervals={measurements.intervals}/>:historyLoaded&&!historyError?<p className="sli-muted">No observations have been recorded in this range.</p>:null}
      </div>
      <div className="sli-measurements-legend">{(Object.keys(measurements.counts) as (keyof typeof measurements.counts)[]).filter(state=>measurements.counts[state]>0||['observed','failed','missing'].includes(state)).map(state=><span key={state}><i className={`state-key ${state}`}/>{`${measurements.counts[state]} ${state==='failed'?'query errors':measurementLabels[state].toLowerCase()}`}</span>)}<span>Observed means counts received, not an SLO verdict.</span></div>
      <div className="sli-detail-inline-note"><span>{measurements.minimum?<>{sli.polling_interval_seconds===60?'Lowest minute':'Lowest interval'} <strong className="mono">{measurements.minimum.ratio}%</strong>{` · ${intervalTime(measurements.minimum)}. Ratios use observed requests only.`}</>:'Ratios use observed requests only.'}</span><Button variant="ghost" onClick={()=>{setHistoryFilter('problems');openDetails('sli-intervals');}}>Inspect gaps ↓</Button></div>
        </>}
    </section>
    {datasource?.provider === 'prometheus' && <SliBackfills key={sli.id} sli={sli} datasourceName={datasource.display_name} context={context} canWrite={canWrite} onMeasurementsChanged={refreshBackfilledMeasurements} />}
    <SliObjectives projection={projection} unavailable={projectionMissing}/>
    <details className="sli-detail-disclosure" id="sli-intervals"><summary>Recent intervals<span>{exactRows.length} inspected · {withoutRatio} without a ratio · exact values</span></summary>
      {measurementPeriod !== '1h' && historyError && <p className="sli-error" role="alert">{historyError}</p>}
      <div className="sli-interval-filter"><SegmentedControl size="sm" label="Show intervals" value={historyFilter} onChange={setHistoryFilter} options={[{value:'all',label:'All loaded',count:exactRows.length},{value:'problems',label:'Failed & missing',count:problems}]}/><span>Newest first · event counts per interval</span></div>
      {earliest&&<p className="sli-detail-note sli-muted">History before {formatTime(earliest)} is unavailable.</p>}
      {missing.length>0&&<p className="sr-only">Missing intervals: {missing.map(range=>`${formatTime(range.interval_start)} – ${formatTime(range.interval_end)}`).join('; ')}</p>}
      {visibleRows.length?<div className="sli-detail-table-wrap" role="region" aria-label="Observation history" tabIndex={0}><table className="sli-intervals-table"><caption>Exact counts · UTC · Observed means counts are available, not that an SLO target was met.</caption><thead><tr><th scope="col">Interval (UTC)</th><th scope="col">Outcome</th><th scope="col">Good</th><th scope="col">Total</th><th scope="col">Good ÷ total</th><th scope="col">Details</th></tr></thead><tbody>{visibleRows.map(row=><tr key={row.start}><td className="mono" title={`${row.start} – ${row.end}`}>{new Date(row.start).toLocaleDateString('en-GB',{day:'2-digit',month:'short',timeZone:'UTC'})} {intervalTime(row).replace(' UTC','')}</td><td><StatusMark tone={row.state==='observed'?'healthy':row.state==='failed'||row.state==='partial'?'warning':'none'} label={measurementLabels[row.state]}/></td><td className="mono">{row.good===null?'—':countText(row.good)}</td><td className="mono">{row.total===null?'—':countText(row.total)}</td><td className="mono">{row.ratio===null?'—':`${row.ratio}%`}</td><td>{row.detail||'—'}</td></tr>)}</tbody></table></div>:historyLoaded&&!historyError?<p className="sli-detail-note">{historyFilter==='problems'?'Every loaded interval has observed counts.':'No exact interval rows are available.'}</p>:null}
      {nextCursor&&<div className="sli-detail-note"><Button variant="outline" onClick={()=>void loadMoreHistory()} pending={historyBusy}>Load more intervals</Button></div>}
    </details>
    <details className="sli-detail-disclosure" id="sli-definition"><summary>Measurement definition<span>Source, queries and collection timing</span></summary><div className="sli-definition-source"><span>Datasource: <a href={`/datasources/${sli.datasource_id}`} data-app-route>{datasource?.display_name??'View datasource'}</a></span><span>{sli.polling_interval_seconds} s intervals · {sli.settling_delay_seconds} s settling delay</span></div><div className="sli-definition-queries"><div><h3>Good events</h3><pre>{sli.good_query}</pre></div><div><h3>Total events</h3><pre>{sli.total_query}</pre></div><p>Queries return event counts for each completed interval. A {sli.settling_delay_seconds}-second delay allows source data to settle.</p></div></details>
    <details className="sli-detail-disclosure" id="sli-collection"><summary>Collection diagnostics<span>Agent {sli.agent_reachability} · {sli.collection_progress.replaceAll('_',' ')} · {sli.freshness}</span></summary><dl className="sli-collection-facts"><div><dt>Assigned agent</dt><dd>{context.session?.role!=='administrator'||context.session.restricted?'Agent details are available to administrators.':<a href={`/agents?agent=${sli.agent_id}`} data-app-route>{agent?.id===sli.agent_id?agent.display_name:'View assigned agent'}</a>} · {sli.agent_reachability}</dd></div><div><dt>Configuration</dt><dd>{sli.activation_state}</dd></div><div><dt>Collection progress</dt><dd>{sli.collection_progress.replaceAll('_',' ')}</dd></div><div><dt>Observation freshness</dt><dd>{sli.freshness}</dd></div><div><dt>Collection activated</dt><dd>{sli.activated_at?formatTime(sli.activated_at):'Not activated yet'}</dd></div><div><dt>Last attempt</dt><dd>{formatTime(sli.last_attempt_at)}</dd></div><div><dt>Last observation</dt><dd>{formatTime(sli.last_observation_at)}</dd></div><div><dt>Next scheduled query</dt><dd>{formatTime(sli.next_expected_execution_at)}</dd></div></dl></details>
    <footer className="sli-detail-footer"><Button variant="ghost" onClick={()=>{supportTrigger.current=document.activeElement as HTMLElement;setSupportOpen(true);}}>Support identifiers</Button></footer>
    <Dialog open={supportOpen} onClose={()=>setSupportOpen(false)} title="Support identifiers" triggerRef={supportTrigger}><p>For API, CLI and support use. These do not describe measurement quality.</p><dl className="sli-facts"><div><dt>Identifier</dt><dd>{sli.name}</dd></div><div><dt>SLI ID</dt><dd>{sli.id}</dd></div><div><dt>Assigned agent ID</dt><dd>{sli.agent_id}</dd></div><div><dt>Measurement revision</dt><dd>{sli.measurement_revision}</dd></div><div><dt>Resource version</dt><dd>{sli.version}</dd></div></dl><Button variant="outline" onClick={()=>setSupportOpen(false)}>Close</Button></Dialog>
    <Dialog open={editOpen} onClose={()=>setEditOpen(false)} title="Edit SLI" triggerRef={editTrigger}><form className="sli-metadata-form" onSubmit={event=>{void saveMetadata(event).then(saved=>{if(saved)setEditOpen(false);});}}><p className="sli-muted">Identifier <code>{sli.name}</code> · measurement revision {sli.measurement_revision}. Queries, datasource and cadence are immutable here.</p><TextField id="sli-edit-display-name" label="Display name" value={displayName} onChange={event=>{setDisplayName(event.target.value);setFormError('');}} error={formError||undefined}/><div className="sli-actions"><Button variant="outline" onClick={()=>setEditOpen(false)}>Cancel</Button><Button type="submit" pending={pending}>Save display name</Button></div></form></Dialog>
  </article>;
}
