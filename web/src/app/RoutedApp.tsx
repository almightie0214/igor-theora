import { useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import type { Address } from './address';
import { AstryxRoot } from './AstryxRoot';
import type { AstryxLocaleLoader } from './AstryxRoot';
import { ErrorBoundary } from './ErrorBoundary';
import { t } from './language';
import { CurrentProjectContext, followInternalLink, useAddress } from './navigation';
import { createRouter, ScreenLoadError } from './route';
import type { Route } from './route';
import { Shell } from '../shell/Shell';
import { ShellServices } from '../shell/ShellServices';
import { RegisteredScreens } from '../shell/ScreenRegion';
import { Header } from '../header/Header';
import { HeaderServices } from '../header/HeaderServices';
import { PullRefresh } from '../header/PullRefresh';
import { useOptionalReload } from '../header/ReloadBoundary';
import { GestureServices } from '../screens/gestures/GestureServices';
import { PushServices } from '../screens/push/PushServices';

function heading(address: Address) {
  if (address.path === '/' && !address.query.has('view')) return t('로컬 콘솔');
  switch (address.legacyScreen) {
    case 'tasks': return t('Task 보드');
    case 'done': return t('작업 이력');
    case 'decisions': return t('결정');
    case 'design': return t('대화');
    case 'compare': return t('비교');
    case 'usage': return t('사용량');
    case 'settings': return t('설정');
    case 'projects': return t('프로젝트');
    default: return t('대상을 찾을 수 없습니다.');
  }
}

function scheduleIdle(run: () => void): () => void {
  if (typeof window.requestIdleCallback === 'function') {
    const id = window.requestIdleCallback(() => run());
    return () => window.cancelIdleCallback?.(id);
  }
  const id = window.setTimeout(run, 50);
  return () => window.clearTimeout(id);
}

function useIdlePreload(routes: readonly Route[], ready: boolean) {
  const preloaded = useRef(false);
  const routesRef = useRef(routes);
  useEffect(() => { routesRef.current = routes; }, [routes]);
  useEffect(() => {
    if (!ready || preloaded.current) return;
    let cancelIdle: (() => void) | undefined;
    const start = () => {
      cancelIdle = undefined;
      if (preloaded.current || document.hidden) return;
      preloaded.current = true;
      for (const route of routesRef.current) void route.preload?.();
    };
    const schedule = () => {
      if (preloaded.current || document.hidden || cancelIdle) return;
      cancelIdle = scheduleIdle(start);
    };
    const onVisible = () => { if (!document.hidden) schedule(); };
    schedule();
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      document.removeEventListener('visibilitychange', onVisible);
      cancelIdle?.();
    };
  }, [ready]);
}

function RouteOutlet({ address, routes }: { address: Address; routes: readonly Route[] }) {
  const match = useMemo(() => createRouter(routes), [routes]);
  const currentProject = useContext(CurrentProjectContext);
  const reload = useOptionalReload();
  const [ready, setReady] = useState(false);
  const markReady = useCallback(() => setReady(true), []);
  const handleError = useCallback((error: unknown) => {
    if (error instanceof ScreenLoadError) reload?.reportChunkError();
  }, [reload]);
  useIdlePreload(routes, ready);
  useEffect(() => {
    const follow = (event: MouseEvent) => followInternalLink(event, match, currentProject);
    document.addEventListener('click', follow);
    return () => document.removeEventListener('click', follow);
  }, [match, currentProject]);
  return <RegisteredScreens route={match(address)} address={address}
    onScreenReady={markReady} onScreenError={handleError}
    fallback={<main className="app-message"><h1>{heading(address)}</h1></main>} />;
}

export function RoutedApp({ routes, reload, loadAstryxLocale }: {
  routes: readonly Route[];
  reload?: () => void;
  loadAstryxLocale?: AstryxLocaleLoader;
}) {
  return (
    <AstryxRoot loadMessages={loadAstryxLocale}>
      <ShellServices><HeaderServices reload={reload}><PushServices><GestureServices><RoutedShell routes={routes} /></GestureServices></PushServices></HeaderServices></ShellServices>
    </AstryxRoot>
  );
}
function RoutedShell({ routes }: { routes: readonly Route[] }) {
  const address = useAddress();
  return (
    <Shell header={<Header />}><PullRefresh><ErrorBoundary resetKey={address.url.href}>
      <RouteOutlet address={address} routes={routes} />
    </ErrorBoundary></PullRefresh></Shell>
  );
}
