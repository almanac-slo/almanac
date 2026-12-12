import { useEffect, useState } from 'react';
import { type AuthContext } from '../auth/client.ts';
import { DatasourceList } from './DatasourceList.tsx';
import { DatasourceEditor } from './DatasourceEditor.tsx';
import './datasources.css';

export function DatasourcesPage({ context }: { context: AuthContext }) {
  const [locationKey, setLocationKey] = useState(() => `${location.pathname}${location.search}`);
  const url = new URL(locationKey, location.origin);
  const selectedID = /^\/datasources\/([0-9a-f-]{36})$/.exec(url.pathname)?.[1] ?? null;
  useEffect(() => {
    const changed = () => setLocationKey(`${location.pathname}${location.search}`);
    window.addEventListener('popstate', changed);
    return () => window.removeEventListener('popstate', changed);
  }, []);

  const showList = !selectedID && url.pathname !== '/datasources/new';
  const sessionKey = `${context.session?.user_id}/${context.session?.role}`;
  return <>
    <DatasourceList key={sessionKey} context={context} active={showList} />
    {!showList && <DatasourceEditor key={sessionKey + locationKey} context={context}
      selectedID={selectedID} returnToSLI={!selectedID && url.searchParams.get('return') === 'slis'} />}
  </>;
}
