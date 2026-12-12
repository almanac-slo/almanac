import { type Sli, type SliObservation } from './client.ts';
import { useResourceTable, ResourceTableHead, ResourceTableMobileSort, resourceRowClick, type ResourceColumn } from '../components/ui/ResourceTable.tsx';
import { useEffect, useRef, useState, type RefObject } from 'react';
import { SliRecentStrip, type SliRecentSample } from '../components/charts/SliRecentStrip.tsx';
import { Button, FilterSelect, PageHeader, Pager, RefreshButton, SearchField, StatusChip, Toolbar, ToolbarSpacer } from '../components/ui/index.ts';
import { type Datasource } from '../datasources/client.ts';
import { clockFormat, clockTime, relativeAge, sliVocabulary } from './vocabulary.ts';
import { journeyContentReady } from '../telemetry/client.ts';
import { slis, safeError, roleCanWrite, loadSources, navigate, PageTitle, type ScreenProps, usePageHeading } from './page.tsx';
import { type CreateIntent } from './SliCreate.tsx';

function sliListPath(search: string, datasourceID: string, pageSize = 20, cursor = ''): string {
  const query = new URLSearchParams();
  if (search) query.set('q', search);
  if (datasourceID) query.set('datasource_id', datasourceID);
  if (pageSize === 10) query.set('page_size', '10');
  if (cursor) query.set('cursor', cursor);
  return `/slis${query.size ? `?${query}` : ''}`;
}

function outcomeLabel(value:SliObservation['outcome']):string {
  return {observed:'Observed',complete_empty:'Complete empty',incomplete:'Incomplete',failed:'Failed'}[value];
}
function shortTime(value: string): string {
  return new Date(value).toLocaleString(undefined, { dateStyle: 'short', timeStyle: 'short', timeZone: 'UTC' }) + ' UTC';
}
function ratioPercent(good: string, total: string): string {
  const [g, t] = [Number(good), Number(total)];
  if (!Number.isFinite(g) || !Number.isFinite(t) || t === 0) return '—';
  return `${(100 * g / t).toLocaleString(undefined, { maximumFractionDigits: g === t ? 0 : 2 })}%`;
}
// Groups the integer digits of an exact decimal string without converting it; every fractional digit is kept.
function count(value: string): string {
  const match = /^(-?)(\d+)(?:\.(\d+))?$/.exec(value);
  if (!match) return value;
  const grouped = match[2]!.replace(/\B(?=(\d{3})+(?!\d))/g, ',');
  return `${match[1]}${grouped}${match[3] ? `.${match[3]}` : ''}`;
}

function sliListHealth(item: Sli): 'healthy' | 'warning' | 'no-data' | 'stale' {
  const latest = item.latest_observation;
  if (item.freshness === 'stale') return 'stale';
  if (!latest || item.freshness === 'unknown' || latest.outcome === 'complete_empty' || latest.total_count === '0') return 'no-data';
  if (latest.outcome === 'failed' || latest.outcome === 'incomplete') return 'warning';
  return 'healthy';
}

export function SliList({ context, routeGeneration, currentLocation, savedSort, createIntent }: ScreenProps & {
  currentLocation: RefObject<string>;
  savedSort: RefObject<{ field: string; descending: boolean }>;
  createIntent: RefObject<CreateIntent | null>;
}) {
  const [items, setItems] = useState<Sli[]>([]);
  const [sources, setSources] = useState<Datasource[]>([]);
  const [listNextCursor, setListNextCursor] = useState('');
  const [listCursor, setListCursor] = useState(() => new URL(window.location.href).searchParams.get('cursor') ?? '');
  const [listPageSize, setListPageSize] = useState(() => new URL(window.location.href).searchParams.get('page_size') === '10' ? 10 : 20);
  const [listPreviousCursors, setListPreviousCursors] = useState<string[]>([]);
  const [listSearch, setListSearch] = useState(() => new URL(window.location.href).searchParams.get('q') ?? '');
  const [listDatasourceID, setListDatasourceID] = useState(() => new URL(window.location.href).searchParams.get('datasource_id') ?? '');
  const table = useResourceTable({items, savedSort, loadPage: async (cursor, signal) => {const page = await slis.list(200, cursor, signal, listSearch, listDatasourceID); if (!signal.aborted) setError(''); return page;}, pageSize: listPageSize, scope: `${context.session?.user_id ?? ''}:${listSearch}:${listDatasourceID}`, enabled: !!context.session && !context.session.restricted});
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [listBusy, setListBusy] = useState(false);
  const [sourceError, setSourceError] = useState('');
  const [sourceLoading, setSourceLoading] = useState(false);
  const [loadRevision, setLoadRevision] = useState(0);
  const [updatedAt, setUpdatedAt] = useState('');
  const listRequest = useRef(0);
  const listAbort = useRef<AbortController | null>(null);
  const titleRef = usePageHeading(loading);
  const canWrite = roleCanWrite(context);
  useEffect(() => { if (!loading && !listBusy) journeyContentReady('sli.list', !!error); }, [loading, listBusy, items, error]);

  useEffect(() => {
    const request = new AbortController();
    let active = true;
    const generation = routeGeneration.current;
    const current = () => active && generation === routeGeneration.current;
    setLoading(true);
    setError('');
    setSourceError('');
    setSourceLoading(true);
    listRequest.current++;
    listAbort.current?.abort();
    listAbort.current = null;
    setListBusy(false);
    setItems([]);
    setListNextCursor('');
    setSources([]);
    const load = async () => {
      try {
        void loadSources(request.signal).then((value) => { if (current()) setSources(value); }).catch(() => { if (current() && !request.signal.aborted) setSourceError('Datasources could not be loaded. Try again.'); }).finally(() => { if (current()) setSourceLoading(false); });
        const filters = new URL(window.location.href).searchParams;
        const search = filters.get('q') ?? '';
        const datasourceID = filters.get('datasource_id') ?? '';
        setListSearch(search);
        setListDatasourceID(datasourceID);
        const pageSize = filters.get('page_size') === '10' ? 10 : 20;
        const cursor = filters.get('cursor') ?? '';
        const previous: unknown = window.history.state?.sliPreviousCursors;
        setListPageSize(pageSize);
        setListCursor(cursor);
        setListPreviousCursors(Array.isArray(previous) ? previous.slice(0, 1000).filter((value): value is string => typeof value === 'string' && value.length <= 512) : []);
        const acceptsRead = table.readGuard();
        const page = await slis.list(pageSize, cursor, request.signal, search, datasourceID);
        if (!current() || !acceptsRead()) return;
        setItems(page.items);
        setListNextCursor(page.next_cursor);
        setUpdatedAt(clockFormat.format(new Date()));
      } catch (failure) {
        if (current() && !request.signal.aborted) {table.readFailed(failure); setError(safeError(failure));}
      } finally {
        if (current()) setLoading(false);
      }
    };
    void load();
    return () => { active = false; request.abort(); listAbort.current?.abort(); };
  }, [context.session?.role, context.session?.restricted, routeGeneration, loadRevision]);

  async function updateListPage(search: string, datasourceID: string, pageSize: number, cursor: string, previous: string[], push = false) {
    setListSearch(search);
    setListDatasourceID(datasourceID);
    setListPageSize(pageSize);
    setListCursor(cursor);
    setListPreviousCursors(previous);
    const path = sliListPath(search, datasourceID, pageSize, cursor);
    const state = { ...window.history.state, sliPreviousCursors: previous };
    if (push) window.history.pushState(state, '', path);
    else window.history.replaceState(state, '', path);
    currentLocation.current = path;
    const generation = routeGeneration.current;
    const requestID = ++listRequest.current;
    const controller = new AbortController();
    listAbort.current?.abort();
    listAbort.current = controller;
    setListBusy(true);
    setError('');
    const acceptsRead = table.readGuard();
    try {
      const page = await slis.list(pageSize, cursor, controller.signal, search, datasourceID);
      if (generation !== routeGeneration.current || requestID !== listRequest.current || !acceptsRead()) return;
      setItems(page.items);
      setListNextCursor(page.next_cursor);
      setUpdatedAt(clockFormat.format(new Date()));
    } catch (failure) {
      if (generation === routeGeneration.current && requestID === listRequest.current && !controller.signal.aborted && acceptsRead()) {table.readFailed(failure); setError(safeError(failure));}
    } finally {
      if (generation === routeGeneration.current && requestID === listRequest.current) setListBusy(false);
    }
  }

  async function updateListFilters(search: string, datasourceID: string) {
    await updateListPage(search, datasourceID, listPageSize, '', []);
  }

  if (loading) return <><PageTitle isList title="SLIs" /><span className="sr-only" role="status">Opening SLIs</span></>;
  const datasourceOptions = [{ value: '', label: 'Any' }, ...sources.map((source) => ({ value: source.id, label: source.display_name }))];
  const hasListFilters = listSearch.trim() !== '' || listDatasourceID !== '';
  const columns: ResourceColumn<Sli>[] = [
    {id: 'name', label: 'SLI', value: item => item.display_name},
    {id: 'health', label: 'Health', value: item => sliVocabulary(item).label},
    {id: 'recent', label: 'Last 12 intervals', title: 'Sort by the number of observed intervals', value: item => item.recent_measurements?.filter(sample => sample.state === 'observed').length ?? null},
    {id: 'sample', label: 'Last sample', title: 'Sort by the latest good-to-total ratio; unavailable values last', value: item => {const sample = item.latest_observation; return sample?.outcome === 'observed' && Number(sample.total_count) > 0 ? Number(sample.good_count) / Number(sample.total_count) : null;}},
    {id: 'slos', label: 'SLOs', value: item => item.linked_slos?.total_count ?? item.linked_slos?.items.length ?? 0},
  ];
  const sortedPage = table.rows(columns);
  const visibleItems = sortedPage.items;
  const paged = Boolean(listCursor || listNextCursor);
  const openCreate = () => { createIntent.current = null; navigate('/slis/new'); };
  return <>
    <PageHeader title="SLIs" headingRef={titleRef} actions={canWrite && !sourceError ? <Button onClick={openCreate}>New SLI</Button> : undefined} />
    {error && <p className="sli-error" role="alert">{error}</p>}
    {sourceError && <><p className="sli-error" role="alert">{sourceError}</p><Button variant="outline" onClick={() => setLoadRevision((revision) => revision + 1)}>Try again</Button></>}
    {sourceLoading && <span className="sr-only" role="status">Checking datasources</span>}
    <Toolbar className="sli-list-toolbar"><SearchField id="sli-list-search" label="Search SLIs" placeholder="Search by name or datasource" value={listSearch} onChange={(event) => void updateListFilters(event.target.value, listDatasourceID)} shortcut /><FilterSelect id="sli-list-datasource" label="Datasource" options={datasourceOptions} value={listDatasourceID} onChange={(value) => void updateListFilters(listSearch, value)} /><ToolbarSpacer /><RefreshButton label="Refresh SLIs" busy={listBusy} lastRefreshed={updatedAt} onClick={() => void updateListPage(listSearch, listDatasourceID, listPageSize, listCursor, listPreviousCursors)} />{listBusy && <span className="sr-only" role="status">Updating SLI results</span>}</Toolbar>
    <ResourceTableMobileSort id="slis-sort" columns={columns} sorting={table}/>
    {table.error && <p role="alert">{table.error}<Button variant="outline" disabled={listBusy || table.busy} onClick={() => table.active ? table.refresh() : void updateListPage(listSearch, listDatasourceID, listPageSize, listCursor, listPreviousCursors)}>Try again</Button></p>}
    <div className="ui-resource-panel" aria-busy={listBusy || table.busy || undefined}>
    {table.busy && <span className="sr-only" role="status">Sorting SLIs</span>}
        {visibleItems.length === 0 ? error || table.error || table.busy || sourceLoading ? null : hasListFilters ? <div className="sli-empty"><p>No SLIs match these filters.</p><Button variant="outline" onClick={() => void updateListFilters('', '')}>Clear filters</Button></div> : <div className="sli-empty">
      {!canWrite ? <p>No SLIs are available to your account.</p> : sourceError ? null : sources.length === 0 ? <><p>{context.session?.role === 'administrator' ? 'Add a datasource to create your first SLI.' : 'Ask an administrator to add a datasource before creating an SLI.'}</p></> : <p>Create your first SLI from a datasource with New SLI.</p>}
    </div>
      : <div className="sli-table-scroll sli-list-scroll" role="region" aria-label="Service level indicator table" tabIndex={0}><table className="sli-list-table ui-list-table ui-resource-table"><ResourceTableHead columns={columns} sorting={table}/><tbody>{visibleItems.map((item) => {
        const observation = item.latest_observation;
        const linked = item.linked_slos?.items ?? [];
        const totalLinked = item.linked_slos?.total_count ?? linked.length;
        const recent = (item.recent_measurements ?? []) as SliRecentSample[];
        const words = sliVocabulary(item);
        // One value per cell (ADR-0032): counts, the failure detail and the exact UTC time are in the tooltip.
        const sampleDetail = observation ? `${observation.outcome === 'observed' ? `${count(observation.good_count!)} / ${count(observation.total_count!)} good` : observation.outcome === 'failed' ? `query ${observation.error_code ?? 'failed'}` : observation.outcome === 'incomplete' ? `missing ${observation.missing_components.join(', ')}` : 'no count value'} · interval ending ${shortTime(observation.interval_end)}` : item.next_expected_execution_at ? `first query ${clockTime(item.next_expected_execution_at)}` : undefined;
        const linkedNames = linked.map((objective) => objective.display_name || objective.name).join(', ') + (totalLinked > linked.length ? `, and ${totalLinked - linked.length} more` : '');
        return <tr key={item.id} onClick={event => resourceRowClick(event, () => navigate(`/slis/${item.id}`))}>
          <td data-label="SLI" className="sli-list-name"><a href={`/slis/${item.id}`} data-app-route><strong>{item.display_name}</strong></a><small className="ui-list-table__sub"><span className="sli-list-source">{item.datasource_display_name ? <a href={`/datasources/${item.datasource_id}`} data-app-route>{item.datasource_display_name}</a> : 'datasource name unavailable'}</span></small></td>
          <td data-label="Health" className="sli-col-health"><StatusChip tone={words.tone} label={words.label} reason={words.reason} /><span className="sr-only">{sliListHealth(item)}</span></td>
          <td data-label="Last 12 intervals" className="sli-col-recent"><SliRecentStrip samples={recent} cadenceSeconds={item.polling_interval_seconds} exactValues={false} /></td>
          <td data-label="Last sample" className="sli-col-sample mono" title={sampleDetail}>{observation ? <><b className={observation.outcome === 'observed' ? '' : 'muted'}>{observation.outcome === 'observed' ? ratioPercent(observation.good_count!, observation.total_count!) : outcomeLabel(observation.outcome).toLowerCase()}</b> <span className="sli-muted">· <time dateTime={observation.interval_end}>{relativeAge(observation.interval_end)}</time></span><span className="sr-only">, {sampleDetail}</span></> : <><b className="muted">no sample yet</b>{sampleDetail && <span className="sr-only">, {sampleDetail}</span>}</>}</td>
          <td data-label="SLOs" className="sli-col-slos">{totalLinked > 0 ? <a className="sli-list-count" href={totalLinked === 1 && linked[0] ? `/slos/${linked[0].id}` : `/slis/${item.id}`} data-app-route title={linkedNames} aria-label={`${totalLinked} SLO${totalLinked === 1 ? '' : 's'}: ${linkedNames}`}>{totalLinked} SLO{totalLinked === 1 ? '' : 's'}</a> : canWrite ? <a className="sli-list-create" href="/slos/new" data-app-route>Create SLO</a> : <span className="sli-muted">No SLOs</span>}</td>
        </tr>;
      })}</tbody></table></div>}
    {(sortedPage.total > 0 || items.length > 0 || listCursor || listNextCursor) && <Pager id="sli-page-size" label="SLI result pages" position={table.active && table.busy ? 'Loading sorted results…' : table.active ? `Showing ${sortedPage.total ? sortedPage.start + 1 : 0}–${sortedPage.start + visibleItems.length} of ${sortedPage.total}` : paged ? `Showing ${items.length} on this page` : `Showing ${items.length} of ${items.length}`} pageSize={listPageSize} onPageSizeChange={(size) => {table.resetPage(); void updateListPage(listSearch, listDatasourceID, size, '', []);}} hasPrevious={table.active ? sortedPage.hasPrevious : Boolean(listCursor)} hasNext={table.active ? sortedPage.hasNext : Boolean(listNextCursor)} busy={listBusy || table.busy} onPrevious={() => table.active ? table.previous() : void updateListPage(listSearch, listDatasourceID, listPageSize, listPreviousCursors.at(-1) ?? '', listPreviousCursors.slice(0, -1), true)} onNext={() => table.active ? table.next() : void updateListPage(listSearch, listDatasourceID, listPageSize, listNextCursor, [...listPreviousCursors, listCursor], true)} />}
    </div>
  </>;
}
