import { useResourceTable, ResourceTableHead, ResourceTableMobileSort, resourceRowClick, type ResourceColumn } from '../components/ui/ResourceTable.tsx';
import { providerInfo } from './providers.ts';
import { useCallback, useEffect, useRef, useState } from 'react';
import { type AuthContext } from '../auth/client.ts';
import { Button, PageHeader, Pager, Panel, RefreshButton, SearchField, SegmentedControl, StatusChip, Toolbar, ToolbarSpacer } from '../components/ui/index.ts';
import { type Datasource } from './client.ts';
import { client, clockFormat, safeError, navigate, usePageFocus, PageTitle } from './page.tsx';
import { type Agent, loadAgents, datasourceVocabulary } from './agents.ts';

type HealthFilter = 'all' | 'attention' | 'unused';

export function DatasourceList({ context, active }: { context: AuthContext; active: boolean }) {
  const [cursor, setCursor] = useState('');
  const [previousCursors, setPreviousCursors] = useState<string[]>([]);
  const [pageSize, setPageSize] = useState(20);
  const [listSearch, setListSearch] = useState('');
  const [healthFilter, setHealthFilter] = useState<HealthFilter>('all');
  const role = context.session?.role.toLowerCase() ?? 'viewer';
  const admin = role === 'administrator';
  const canPreview = admin || role === 'editor';
  const [items, setItems] = useState<Datasource[]>([]);
  const [nextCursor, setNextCursor] = useState('');
  const [agents, setAgents] = useState<Agent[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const agentMetadata = useRef<Promise<Agent[]>>(Promise.resolve([]));
  const table = useResourceTable({items, loadPage: async (cursor, signal) => {
    const metadata = !cursor && canPreview ? loadAgents(signal) : agentMetadata.current;
    agentMetadata.current = metadata;
    const agentItems = await metadata;
    if (signal.aborted) throw signal.reason;
    if (agentMetadata.current !== metadata) throw new Error('Agent metadata changed during sorting. Try again.');
    setAgents(agentItems); setError('');
    return client.list(200, cursor, signal);
  }, pageSize, scope: context.session?.user_id ?? '', enabled: active && !!context.session && !context.session.restricted});
  const [updatedAt, setUpdatedAt] = useState('');
  const { heading, errorSummary } = usePageFocus(!active || loading, error);
  const loaded = useRef(false);
  const listRequest = useRef<AbortController | null>(null);

  const { readGuard, readFailed } = table;
  const loadList = useCallback((next = '', size = 20, trailAfter?: string[]) => {
    listRequest.current?.abort();
    const request = new AbortController();
    listRequest.current = request;
    const acceptsRead = readGuard(); setLoading(true); setError('');
    const metadata = canPreview ? loadAgents(request.signal) : Promise.resolve([]);
    agentMetadata.current = metadata;
    void metadata.then(agentItems => {
      if (!request.signal.aborted && agentMetadata.current === metadata && acceptsRead()) setAgents(agentItems);
    }).catch(reason => {
      if (!request.signal.aborted && agentMetadata.current === metadata && acceptsRead()) {
        readFailed(reason);
        setError(`Agent metadata could not be loaded. ${safeError(reason)}`);
      }
    });
    void (async () => {
      try {
        const page = await client.list(size, next, request.signal);
        if (request.signal.aborted || !acceptsRead()) return;
        loaded.current = true;
        setItems(page.items); setCursor(next); setNextCursor(page.next_cursor); setUpdatedAt(clockFormat.format(new Date()));
        if (trailAfter) setPreviousCursors(trailAfter);
      } catch (reason) {
        if (request.signal.aborted || !acceptsRead()) return;
        const denied = readFailed(reason);
        setError(`${safeError(reason)}${!denied && loaded.current ? ' Showing previous results.' : ''}`);
      } finally {
        if (!request.signal.aborted) setLoading(false);
      }
    })();
  }, [canPreview, readGuard, readFailed]);

  useEffect(() => {
    if (!active) {
      setLoading(true);
      return;
    }
    // The pager loads changes directly and commits its cursor after success.
    loadList(cursor, pageSize);
    return () => listRequest.current?.abort();
  }, [active, loadList]);

  if (!active) return null;

  if (loading && !loaded.current) return <><PageTitle headingRef={heading} isList title="Datasources" /><span className="sr-only" role="status">Opening datasource</span></>;
  const agentName = (id: string) => agents.find((agent) => agent.id === id)?.display_name ?? null;
  const currentItems = loaded.current ? table.sourceItems : [];
  const term = listSearch.trim().toLowerCase();
  const rows = currentItems.map((item) => {
    const usage = item.sli_usage ?? null;
    return { item, vocabulary: canPreview ? datasourceVocabulary(item, agents, usage === null ? null : usage.count > 0) : null, usage };
  });
  const attention = rows.filter((row) => row.vocabulary?.attention).length;
  const usageAvailable = rows.length > 0 && rows.every(row => row.usage !== null);
  if (!usageAvailable && healthFilter === 'unused') setHealthFilter('all');
  const unused = rows.filter((row) => row.usage?.count === 0).length;
  const columns: ResourceColumn<Datasource>[] = [
    {id: 'name', label: 'Datasource', value: item => item.display_name},
    ...(canPreview ? [{id: 'health', label: 'Health', value: (item: Datasource) => datasourceVocabulary(item, agents, item.sli_usage ? item.sli_usage.count > 0 : null).label}, {id: 'agent', label: 'Agent', value: (item: Datasource) => item.reassignment ? `${agentName(item.reassignment.source_agent_id) ?? '…'} → ${agentName(item.reassignment.target_agent_id) ?? '…'}` : agentName(item.agent_id)}] : []),
    {id: 'cadence', label: 'Cadence', value: item => item.polling_interval_seconds},
    {id: 'slis', label: 'SLIs', value: item => item.sli_usage?.count ?? null},
  ];
  const rowsByID = new Map(rows.map(row => [row.item.id, row]));
  const sortedPage = table.rows(columns, item => { const row = rowsByID.get(item.id); return !!row && (!term || `${row.item.display_name} ${row.item.name} ${row.item.endpoint} ${agentName(row.item.agent_id) ?? ''}`.toLowerCase().includes(term))
    && (healthFilter === 'all' || (healthFilter === 'attention' ? !!row.vocabulary?.attention : row.usage?.count === 0)); });
  const visible = sortedPage.items.map(item => rowsByID.get(item.id)!);
  // Refresh stays available when the list is empty or its first read failed, so new records can be found without a reload.
  const refresh = <RefreshButton label="Refresh datasources" busy={loading} lastRefreshed={updatedAt} onClick={() => loadList(cursor, pageSize)} />;
  return <>
    <PageHeader title="Datasources" headingRef={heading} actions={admin ? <Button onClick={() => navigate('/datasources/new')}>New datasource</Button> : undefined} />
    {error && <p ref={errorSummary} role="alert" tabIndex={-1} className="datasource-alert">{error}</p>}
    {table.error && <p role="alert">{table.error}<Button variant="outline" disabled={loading || table.busy} onClick={() => table.active ? table.refresh() : loadList(cursor, pageSize)}>Try again</Button></p>}
    {loading && <span className="sr-only" role="status">Refreshing datasources</span>}
    {currentItems.length === 0 && !table.active && error && !loaded.current ? <Toolbar><ToolbarSpacer />{refresh}</Toolbar> : currentItems.length === 0 && !table.active && !table.error ? <><Toolbar><ToolbarSpacer />{refresh}</Toolbar><Panel heading="No datasources yet"><p>{admin ? 'Add a datasource to connect an agent.' : 'No datasources are available to your account.'}</p></Panel></> : <>
      <Toolbar>
        <SearchField id="datasource-search" label="Filter datasources" placeholder="Filter by name, endpoint or agent" value={listSearch} onChange={(event) => {setListSearch(event.target.value); table.resetPage();}} />
        <SegmentedControl label="Filter by health" value={healthFilter} onChange={value => {setHealthFilter(value); table.resetPage();}} options={[{ value: 'all', label: 'All', count: rows.length }, ...(admin ? [{ value: 'attention' as const, label: 'Needs attention', count: attention }] : []), ...(usageAvailable ? [{ value: 'unused' as const, label: 'Unused', count: unused }] : [])]} />
        <ToolbarSpacer />{refresh}
      </Toolbar>
      <ResourceTableMobileSort id="datasources-sort" columns={columns} sorting={table}/>
      <div className="ui-resource-panel" role="region" aria-label="Datasource table" tabIndex={0} aria-busy={loading || table.busy || undefined}>
      {table.busy && <span className="sr-only" role="status">Sorting datasources</span>}
      {visible.length === 0 ? table.error ? null : <p className="datasource-empty-filter">No datasources match these filters{table.active ? '.' : ' on this page.'}</p> : <table className="ds-table ui-list-table ui-resource-table" aria-label="Datasources">
        <ResourceTableHead columns={columns} sorting={table}/>
        <tbody>{visible.map(({ item, vocabulary, usage }) => <tr key={item.id} className="ds-row" onClick={event => resourceRowClick(event, () => navigate(`/datasources/${item.id}`))}>
          <td data-label="Datasource" className="ds-row__name"><a href={`/datasources/${item.id}`} data-app-route onClick={(event) => { if (event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return; event.preventDefault(); navigate(`/datasources/${item.id}`); }}>{item.display_name}</a><span className="ds-row__sub ui-list-table__sub">{providerInfo(item.provider).label} · {item.endpoint}{item.tls.insecure_skip_verify && <span className="ui-pill ds-pill--warning">TLS unverified</span>}</span></td>
          {canPreview && vocabulary && <td data-label="Health"><StatusChip tone={vocabulary.tone} label={vocabulary.label} reason={vocabulary.reason} /></td>}
          {canPreview && <td data-label="Agent" className="mono"><span className="ui-resource-wrap">{item.reassignment ? `${agentName(item.reassignment.source_agent_id) ?? '…'} → ${agentName(item.reassignment.target_agent_id) ?? '…'}` : agentName(item.agent_id) ?? 'Unknown'}</span></td>}
          <td data-label="Cadence" className="mono">{item.polling_interval_seconds} s</td>
          <td data-label="SLIs" className="num mono">{usage ? usage.count : '—'}</td>
        </tr>)}</tbody>
      </table>}
      <Pager id="datasource-page-size" label="Datasource result pages" position={table.active ? `Showing ${sortedPage.total ? sortedPage.start + 1 : 0}–${sortedPage.start + visible.length} of ${sortedPage.total}` : `Showing ${visible.length} of ${currentItems.length}${nextCursor || cursor ? ' on this page' : ''}`} pageSize={pageSize} onPageSizeChange={(size) => { setPageSize(size); table.resetPage(); if (!table.active) loadList('', size, []); }} hasPrevious={table.active ? sortedPage.hasPrevious : previousCursors.length > 0} hasNext={table.active ? sortedPage.hasNext : Boolean(nextCursor)} busy={loading || table.busy}
        onPrevious={() => { if (table.active) {table.previous(); return;} const previous = previousCursors[previousCursors.length - 1] ?? ''; loadList(previous, pageSize, previousCursors.slice(0, -1)); }}
        onNext={() => table.active ? table.next() : loadList(nextCursor, pageSize, [...previousCursors, cursor])} />
      </div>
    </>}
  </>;
}
