import { Component, lazy, useEffect, useState, type ErrorInfo, type ReactNode } from 'react';
import { Button, Panel } from '../components/ui/index.ts';
import { journeyContentReady, routeName } from '../telemetry/client.ts';
import { preloadModule } from '../components/ModuleView.tsx';

export const loadAlertsPage=()=>import('../alerts/AlertsPage.tsx').then(module=>({default:module.AlertsPage}));
export const loadServicesPage=()=>import('../services/ServicesPage.tsx').then(module=>({default:module.ServicesPage}));
export const loadSettingsPage = () => import('../settings/SettingsPage.tsx').then(module => ({ default:module.SettingsPage }));
export const LazyAccountLinkDialog = lazy(() => import('../settings/SettingsPage.tsx').then(module => ({ default:module.AccountLinkDialog })));
export const LazyActivationPage = lazy(() => import('../settings/ActivationPage.tsx').then(module => ({ default:module.ActivationPage })));

export const LazyAgentsPage = lazy(() => import('../agents/AgentsPage.tsx').then((module) => ({ default: module.AgentsPage })));
export const loadDatasourcesPage = () => import('../datasources/DatasourcesPage.tsx').then((module) => ({ default: module.DatasourcesPage }));
export const loadSlisPage = () => import('../slis/SlisPage.tsx').then((module) => ({ default: module.SlisPage }));
export const loadMaintenancePage = () => import('../maintenance/MaintenancePage.tsx').then(module => ({ default: module.MaintenancePage }));
export const loadSlosPage = () => import('../slos/SlosPage.tsx').then((module) => ({ default: module.SlosPage }));

// Fetch public route code while checking the session; protected data still waits
// for authorization, and the screen boundary handles an actual module failure.
if (location.pathname.startsWith('/alerts')) void preloadModule(loadAlertsPage).catch(()=>{});
else if (location.pathname.startsWith('/slis')) void preloadModule(loadSlisPage).catch(() => {});
else if(location.pathname.startsWith('/services'))void preloadModule(loadServicesPage).catch(()=>{});
else if (location.pathname.startsWith('/maintenance')) void preloadModule(loadMaintenancePage).catch(() => {});
else if (location.pathname.startsWith('/slos')) void preloadModule(loadSlosPage).catch(() => {});
else if (location.pathname.startsWith('/datasources')) void preloadModule(loadDatasourcesPage).catch(() => {});
else if (location.pathname.startsWith('/settings')) void preloadModule(loadSettingsPage).catch(() => {});
export class ScreenBoundary extends Component<{ screen: string; children: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() { return { failed: true }; }
  componentDidCatch(_error: Error, _info: ErrorInfo) { journeyContentReady(routeName(location.pathname), true); }
  render() { return this.state.failed ? <Panel heading={`${this.props.screen} screen unavailable`}><p>{this.props.screen} could not be loaded.</p><Button variant="outline" onClick={() => location.reload()}>Reload page</Button></Panel> : this.props.children; }
}

export function useScreenLocation(operational: boolean) {
  const [pathname, setPathname] = useState(() => window.location.pathname);
  const [agentDetailRoute, setAgentDetailRoute] = useState(() => Boolean(new URLSearchParams(window.location.search).get('agent')));
  useEffect(() => {
    const changed = () => { setPathname(window.location.pathname); setAgentDetailRoute(Boolean(new URLSearchParams(window.location.search).get('agent'))); };
    window.addEventListener('popstate', changed);
    return () => window.removeEventListener('popstate', changed);
  }, []);

  useEffect(() => {
    if (!operational || pathname !== '/') return;
    const next = `/agents${location.search}${location.hash}`;
    history.replaceState({}, '', next);
    setPathname('/agents');
    window.dispatchEvent(new PopStateEvent('popstate'));
  }, [operational, pathname]);

  return { pathname, agentDetailRoute };
}
