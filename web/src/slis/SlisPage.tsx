import { useEffect, useRef, useState } from 'react';
import { type AuthContext } from '../auth/client.ts';
import { UUID } from './page.tsx';
import { SliList } from './SliList.tsx';
import { type CreateIntent, SliCreate } from './SliCreate.tsx';
import { SliDetail } from './SliDetail.tsx';

import './slis.css';

type Route = { kind: 'list' | 'create' } | { kind: 'detail'; id: string };
function routeFromPath(pathname: string): Route {
  if (pathname === '/slis/new') return { kind: 'create' };
  const match = /^\/slis\/([0-9a-f-]{36})$/.exec(pathname);
  if (match?.[1] && UUID.test(match[1])) return { kind: 'detail', id: match[1] };
  return { kind: 'list' };
}

export function SlisPage({ context }: { context: AuthContext }) {
  const routeGeneration = useRef(0);
  const createIntent = useRef<CreateIntent | null>(null);
  const currentLocation = useRef(window.location.pathname + window.location.search);
  const listSort = useRef({ field: '', descending: false });
  const listHref = useRef('/slis');
  const [generation, setGeneration] = useState(0);
  const route = routeFromPath(currentLocation.current.split('?')[0]!);

  useEffect(() => {
    const changed = () => {
      const next = `${window.location.pathname}${window.location.search}`;
      if (next === currentLocation.current) return;
      if (routeFromPath(currentLocation.current.split('?')[0]!).kind === 'list') {
        listHref.current = currentLocation.current;
      }
      currentLocation.current = next;
      setGeneration(++routeGeneration.current);
    };
    window.addEventListener('popstate', changed);
    return () => window.removeEventListener('popstate', changed);
  }, []);

  const props = { context, routeGeneration };
  const screenKey = [generation, context.session?.user_id, context.session?.role, context.session?.restricted].join(':');
  switch (route.kind) {
    case 'create':
      return <SliCreate key={screenKey} {...props} listHref={listHref.current} createIntent={createIntent} />;
    case 'detail':
      return <SliDetail key={screenKey} {...props} listHref={listHref.current} id={route.id} />;
    case 'list':
      return <SliList key={screenKey} {...props} currentLocation={currentLocation} savedSort={listSort} createIntent={createIntent} />;
  }
}
