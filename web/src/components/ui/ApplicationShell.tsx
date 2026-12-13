import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react';
import { Button } from './Button.tsx';
import './application-shell.css';

const mobileViewport = () => typeof window.matchMedia === 'function' && window.matchMedia('(max-width: 860px)').matches;
const paths = {
  services: 'M12 2 2 7l10 5 10-5-10-5ZM2 12l10 5 10-5M2 17l10 5 10-5',
  alerts: 'M4 17h16l-2-4V9a6 6 0 0 0-12 0v4l-2 4Zm6 3q2 3 4 0',
  maintenance: 'M3 5h18v16H3zM7 3v4m10-4v4M3 10h18M8 15h3',
  datasources: 'M4 6a8 3 0 1 0 16 0 8 3 0 1 0-16 0Zm0 0v12a8 3 0 0 0 16 0V6M4 12a8 3 0 0 0 16 0',
  agents: 'M3 4h18v12H3zM12 16v4m-4 0h8M7 9h3l2 3 2-4 2 2h1',
  settings: 'M4 7h5m4 0h7M4 17h9m4 0h3M9 5h4v4H9zm4 10h4v4h-4z',
  slos: 'M21 12a9 9 0 1 1-9-9 9 9 0 0 1 9 9Zm-5 0a4 4 0 1 1-4-4 4 4 0 0 1 4 4Z',
  slis: 'M2 12h5l3-9 4 18 3-9h5',
  menu: 'M3 6h18M3 12h18M3 18h18',
  collapse: 'M3 4h18v16H3zM9 4v16',
  signOut: 'M10 4H4v16h6m5-13 5 5-5 5M8 12h12',
  check: 'M4 12l5 5L20 6',
};

function NavIcon({ name }: { name: keyof typeof paths }) {
  return <svg className="app-navigation__icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d={paths[name]}/>
  </svg>;
}

export function ApplicationShell({ login, role, pending, showCheckSession, onCheckSession, onSignOut, embedded = false, children }: {
  login: string;
  role: string;
  pending: boolean;
  showCheckSession: boolean;
  onCheckSession: () => void;
  onSignOut: () => void;
  embedded?: boolean;
  children: ReactNode;
}) {
  const [compact, setCompact] = useState(false);
  const [open, setOpen] = useState(false);
  const [pathname, setPathname] = useState(() => window.location.pathname);
  const menuTrigger = useRef<HTMLButtonElement>(null);
  const closeTrigger = useRef<HTMLButtonElement>(null);
  const currentDestination = useRef<HTMLAnchorElement>(null);
  const wasOpen = useRef(false);
  const datasourceCurrent = pathname.startsWith('/datasources');
  const sliCurrent = pathname.startsWith('/slis');
  const maintenanceCurrent = pathname.startsWith('/maintenance');
  const sloCurrent = pathname.startsWith('/slos');
  const serviceCurrent=pathname.startsWith('/services');
  const agentCurrent = embedded || pathname === '/' || pathname.startsWith('/agents');
  const settingsCurrent = pathname.startsWith('/settings');
  const alertCurrent = pathname.startsWith('/alerts');

  useEffect(() => {
    const changed = () => setPathname(window.location.pathname);
    window.addEventListener('popstate', changed);
    return () => window.removeEventListener('popstate', changed);
  }, []);

  useLayoutEffect(() => {
    if (open) {
      wasOpen.current = true;
      closeTrigger.current?.focus();
    } else if (wasOpen.current) {
      wasOpen.current = false;
      if (mobileViewport()) menuTrigger.current?.focus();
      else currentDestination.current?.focus();
    }
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const closeForDesktop = () => {
      if (!mobileViewport()) setOpen(false);
    };
    window.addEventListener('resize', closeForDesktop);
    return () => window.removeEventListener('resize', closeForDesktop);
  }, [open]);

  function navigate(event: MouseEvent<HTMLElement>) {
    const anchor = event.currentTarget instanceof HTMLAnchorElement
      ? event.currentTarget
      : event.target instanceof Element ? event.target.closest<HTMLAnchorElement>('a[data-app-route]') : null;
    if (!anchor) return;
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    if ((anchor.target && anchor.target !== '_self') || anchor.hasAttribute('download')) return;
    if (embedded) {
      event.preventDefault();
      return;
    }
    const next = new URL(anchor.href, window.location.href);
    if (next.origin !== window.location.origin || !(/^\/(?:agents|settings(?:\/account|\/password|\/sessions|\/users(?:\/new|\/[0-9a-f-]{36})?)?|datasources(?:\/new|\/[0-9a-f-]{36})?|slis(?:\/new|\/[0-9a-f-]{36})?|slos(?:\/new|\/[0-9a-f-]{36})?|maintenance(?:\/new|\/[0-9a-f-]{36})?|alerts(?:\/policies(?:\/new|\/[0-9a-f-]{36})?|\/[0-9a-f-]{36})?|services(?:\/new|\/dependencies|\/[0-9a-f-]{36}(?:\/edit)?)?)?$/.test(next.pathname))) return;
    event.preventDefault();
    const query = new URLSearchParams(next.search);
    const path = `${next.pathname === '/' ? '/agents' : next.pathname}${query.size ? `?${query}` : ''}${next.hash}`;
    if (`${window.location.pathname}${window.location.search}${window.location.hash}` !== path) {
      window.history.pushState({}, '', path);
      window.dispatchEvent(new PopStateEvent('popstate'));
    }
    setOpen(false);
  }

  function destination(name: Exclude<keyof typeof paths, 'menu' | 'collapse' | 'signOut' | 'check'>, label: string, current: boolean) {
    return <a ref={current ? currentDestination : undefined} title={label} aria-label={label}
      href={name === 'settings' ? '/settings/account' : '/'+name} aria-current={current ? 'page' : undefined} onClick={navigate}>
      <NavIcon name={name}/><span>{label}</span>
    </a>;
  }

  function containDrawerFocus(event: KeyboardEvent<HTMLElement>) {
    if (!open) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      setOpen(false);
      return;
    }
    if (event.key !== 'Tab') return;
    const controls = Array.from(event.currentTarget.querySelectorAll<HTMLElement>('button:not(:disabled), a[href], [tabindex="0"]'));
    if (!controls.length) return;
    const first = controls[0]!;
    const last = controls[controls.length - 1]!;
    if (event.shiftKey && (document.activeElement === first || !event.currentTarget.contains(document.activeElement))) {
      event.preventDefault();
      last.focus();
    } else if (!event.shiftKey && (document.activeElement === last || !event.currentTarget.contains(document.activeElement))) {
      event.preventDefault();
      first.focus();
    }
  }

  const brand = <a className="wordmark" href="/agents" onClick={navigate} aria-label="Almanac">
    <span>Almanac</span>
  </a>;

  return <div className={`application-shell${compact ? ' application-shell--compact' : ''}${embedded ? ' application-shell--embedded' : ''}${settingsCurrent ? ' application-shell--settings' : ''}${serviceCurrent ? ' application-shell--services' : ''}`}>
    {!embedded && <a className="skip-link" href="#main">Skip to content</a>}
    <header className="app-mobile-header" inert={open || undefined}>
      {brand}
      <button ref={menuTrigger} className="app-menu-trigger" type="button" aria-expanded={open} aria-controls="app-navigation" onClick={() => setOpen(true)}>
        <NavIcon name="menu"/><span>Menu</span>
      </button>
    </header>
    <div className={`app-drawer-scrim${open ? ' is-open' : ''}`} aria-hidden="true" onClick={() => setOpen(false)} />
    <aside id="app-navigation" className={`app-sidebar${open ? ' is-open' : ''}`} role={open && !embedded ? 'dialog' : undefined} aria-modal={open && !embedded ? 'true' : undefined} aria-label={open && !embedded ? 'Navigation menu' : undefined} onKeyDown={containDrawerFocus}>
      <div className="app-sidebar__brand">
        <button ref={closeTrigger} className="app-drawer-close" type="button" aria-label="Close navigation" onClick={() => setOpen(false)}>×</button>
        {brand}
        <Button className="app-sidebar__toggle" variant="ghost" aria-label="Toggle sidebar" aria-expanded={!compact}
          aria-controls="app-navigation-list" title={compact ? 'Expand sidebar' : 'Collapse sidebar'} onClick={() => setCompact(!compact)}>
          <NavIcon name="collapse"/>
        </Button>
      </div>
      <nav id="app-navigation-list" className="app-navigation" aria-label="Primary navigation">
        <div className="app-navigation__group"><h2>Reliability</h2>
          <div className="app-navigation__items">
            {destination('slos', 'SLOs', sloCurrent)}
            {destination('slis', 'SLIs', sliCurrent)}
            {destination('services', 'Services', serviceCurrent)}
          </div>
        </div>
        <div className="app-navigation__group"><h2>Operations</h2>
          <div className="app-navigation__items">
            {destination('alerts', 'Alerts', alertCurrent)}
            {destination('maintenance', 'Maintenance', maintenanceCurrent)}
          </div>
        </div>
        <div className="app-navigation__group"><h2>Administration</h2>
          <div className="app-navigation__items">
            {destination('datasources', 'Datasources', datasourceCurrent)}
            {destination('agents', 'Agents', agentCurrent)}
            {destination('settings', 'Settings', settingsCurrent)}
          </div>
        </div>
      </nav>
      <footer className="app-account">
        <div className="app-account__identity" title={`${login} · ${role}`}><span className="app-account__avatar" aria-hidden="true">{login.slice(0, 1).toUpperCase()}</span><span className="app-account__copy"><strong>{login}</strong><small>{role==='administrator'?'Admin':role}</small></span></div>
        {showCheckSession && <Button variant="outline" onClick={() => { setOpen(false); onCheckSession(); }} pending={pending} aria-label="Check session" title="Check session"><NavIcon name="check"/><span>Check session</span></Button>}
        <Button variant="outline" onClick={() => { setOpen(false); onSignOut(); }} pending={pending} aria-label="Sign out" title="Sign out"><NavIcon name="signOut"/><span>Sign out</span></Button>
      </footer>
    </aside>
    <div className="app-workspace" inert={open || undefined} onClick={!embedded ? navigate : undefined}>
      {embedded ? <div id="app-shell-preview-main" className="app-main">{children}</div> : <main id="main" className="app-main">{children}</main>}
    </div>
  </div>;
}
