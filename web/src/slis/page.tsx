import { createSliClient, SliFailure } from './client.ts';
import { useEffect, useRef, type RefObject } from 'react';
import { type AuthContext } from '../auth/client.ts';
import { createDatasourceClient, type Datasource } from '../datasources/client.ts';

export const slis = createSliClient();
const datasources = createDatasourceClient();
export const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
export const safeError = (error: unknown) => error instanceof SliFailure ? error.message : 'SLI management is temporarily unavailable.';
export const roleCanWrite = (context: AuthContext) => context.session?.role === 'administrator' || context.session?.role === 'editor';

export async function loadSources(signal?: AbortSignal): Promise<Datasource[]> {
  const items: Datasource[] = [];
  const seen = new Set<string>();
  let cursor = '';
  do {
    const page = await datasources.list(200, cursor, signal);
    items.push(...page.items);
    cursor = page.next_cursor;
    if (cursor && seen.has(cursor)) throw new Error('Datasource pagination did not advance.');
    if (cursor) seen.add(cursor);
  } while (cursor);
  return items;
}

export function navigate(path: string) {
  if (`${window.location.pathname}${window.location.search}` === path) return;
  window.history.pushState({}, '', path);
  window.dispatchEvent(new PopStateEvent('popstate'));
}

export function PageTitle({ title, subtitle, headingRef, isList = false, parentHref = '/slis' }: { title: string; subtitle?: string; headingRef?: RefObject<HTMLHeadingElement | null>; isList?: boolean; parentHref?: string }) {
  return <div className="sli-page-title"><nav className="app-breadcrumbs" aria-label="Breadcrumb">{isList ? <span aria-current="page">SLIs</span> : <><a href={parentHref} data-app-route>SLIs</a><span aria-hidden="true">/</span><span aria-current="page">{title}</span></>}</nav><h1 ref={headingRef} tabIndex={-1} className="app-page-heading">{title}</h1>{subtitle && <p>{subtitle}</p>}</div>;
}

export function formatTime(value: string | null): string {
  return value ? new Date(value).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'medium', timeZone: 'UTC' }) + ' UTC' : 'Not recorded';
}

export type ScreenProps = { context: AuthContext; routeGeneration: RefObject<number> };

export function usePageHeading(loading: boolean) {
  const titleRef = useRef<HTMLHeadingElement>(null);
  const focusHeading = useRef(true);
  useEffect(() => {
    if (!loading && focusHeading.current && titleRef.current) {
      titleRef.current.focus();
      focusHeading.current = false;
    }
  }, [loading]);
  return titleRef;
}
