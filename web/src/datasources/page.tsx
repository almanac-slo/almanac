import { useEffect, useRef, type RefObject } from 'react';
import { createDatasourceClient, DatasourceFailure } from './client.ts';
import { journeyContentReady } from '../telemetry/client.ts';

export const client = createDatasourceClient({ includeUsage: true });
export const clockFormat = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', second: '2-digit', timeZone: 'UTC', hour12: false });
export const safeError = (error: unknown) => error instanceof DatasourceFailure ? error.message : 'Datasource management is temporarily unavailable.';

export function navigate(path: string) {
  history.pushState({}, '', path);
  window.dispatchEvent(new PopStateEvent('popstate'));
}

export function usePageFocus(loading: boolean, error: string) {
  const heading = useRef<HTMLHeadingElement>(null);
  const errorSummary = useRef<HTMLParagraphElement>(null);
  useEffect(() => { if (!loading) heading.current?.focus(); }, [loading]);
  useEffect(() => { if (error) errorSummary.current?.focus(); }, [error]);
  useEffect(() => {
    if (!loading) journeyContentReady('management', !!error);
  }, [loading, error]);
  return { heading, errorSummary };
}

export function PageTitle({ title, headingRef, isList = false }: { title: string; headingRef: RefObject<HTMLHeadingElement | null>; isList?: boolean }) {
  return <div className="app-page-context">
    <nav className="app-breadcrumbs" aria-label="Breadcrumb">{isList ? <span aria-current="page">Datasources</span> : <><a href="/datasources" data-app-route>Datasources</a><span aria-hidden="true">/</span><span aria-current="page">{title}</span></>}</nav>
    <h1 ref={headingRef} className="app-page-heading" tabIndex={-1}>{title}</h1>
  </div>;
}
