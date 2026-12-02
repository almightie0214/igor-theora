import { createContext, Suspense, useCallback, useContext, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { Address } from '../app/address';
import { ErrorBoundary } from '../app/ErrorBoundary';
import { t } from '../app/language';
import type { Route } from '../app/route';
import { hasEdits, ReloadActivity, useActivityDirty } from '../header/ReloadBoundary';
import { TablePublicationContext } from '../parts/table/types';
import { ScreenReturn, focusVisible, visibleHeading } from './ScreenReturn';
export { activePanelTitle, focusReady, focusVisible, screenHeading, visibleHeading } from './ScreenReturn';

type Position = { node: HTMLElement; top: number; left: number };
export type DrawerFocusController = { isPending: () => boolean; notifyReady: () => void };
export const DrawerFocusContext = createContext<DrawerFocusController | null>(null);
const ScreenReadyContext = createContext<(() => void) | null>(null);

/** Activity keeps drafts/selection/DOM, while disconnecting hidden screens' effects.
 * Preserve real focus and scroll nodes instead of inferring replacement identities. */
export function ScreenRegion({ children, returnScope }: { children: ReactNode; returnScope?: string }) {
  return returnScope === undefined ? <RetainedRegion>{children}</RetainedRegion>
    : <ReturningRegion scope={returnScope}>{children}</ReturningRegion>;
}
function ReturningRegion({ children, scope }: { children: ReactNode; scope: string }) {
  const ref = useRef<HTMLDivElement>(null), retained = useRef<HTMLDivElement | null>(null);
  const [returning] = useState(() => new ScreenReturn());
  const drawerFocus = useContext(DrawerFocusContext);
  const bindRef = useCallback((node: HTMLDivElement | null) => {
    ref.current = node;
    if (node) retained.current = node;
  }, []);
  useActivityDirty(() => (retained.current?.isConnected ? hasEdits(retained.current) : false));
  useLayoutEffect(() => {
    const root = ref.current;
    if (!root) return;
    returning.start(root, scope, Boolean(drawerFocus?.isPending()));
    return () => returning.leave(root);
  }, [returning, scope, drawerFocus]);
  return <ScreenReadyContext value={returning.promoteHeading}>
    <TablePublicationContext value={returning.publish}>
      <div className="shell-screen" ref={bindRef} tabIndex={-1} onFocusCapture={event => {
        if (event.target instanceof HTMLElement) returning.remember(event.target, scope);
      }}>{children}</div>
    </TablePublicationContext>
  </ScreenReadyContext>;
}
function RetainedRegion({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null), retained = useRef<HTMLDivElement | null>(null);
  const memory = useRef<{ focus: HTMLElement | null; positions: Position[] }>({ focus: null, positions: [] });
  const fellBackToBox = useRef(false);
  const drawerFocus = useContext(DrawerFocusContext);
  const bindRef = useCallback((node: HTMLDivElement | null) => {
    ref.current = node;
    if (node) retained.current = node;
  }, []);
  useActivityDirty(() => (retained.current?.isConnected ? hasEdits(retained.current) : false));
  const promoteHeading = useCallback(() => {
    const box = ref.current;
    if (!box || !fellBackToBox.current || drawerFocus?.isPending()) return;
    fellBackToBox.current = false;
    if (!box.checkVisibility() || box.closest('[hidden],[inert]')) return;
    if (document.activeElement !== box && document.activeElement !== document.body) return;
    focusVisible(visibleHeading(box));
  }, [drawerFocus]);
  useLayoutEffect(() => {
    const box = ref.current;
    if (!box) return;
    const saved = memory.current;
    const restore = () => {
      if (!box.checkVisibility() || box.closest('[hidden],[inert]')) return;
      if (drawerFocus?.isPending()) {
        fellBackToBox.current = false;
      } else if (focusVisible(saved.focus)) {
        fellBackToBox.current = false;
      } else if (focusVisible(visibleHeading(box))) {
        fellBackToBox.current = false;
      } else {
        fellBackToBox.current = focusVisible(box);
      }
      saved.positions.forEach(({ node, top, left }) => { node.scrollTop = top; node.scrollLeft = left; });
    };
    restore();
    return () => {
      fellBackToBox.current = false;
      const active = document.activeElement;
      if (active instanceof HTMLElement && box.contains(active)) saved.focus = active;
      saved.positions = [box, ...box.querySelectorAll<HTMLElement>('*')]
        .filter(node => node.scrollTop !== 0 || node.scrollLeft !== 0)
        .map(node => ({ node, top: node.scrollTop, left: node.scrollLeft }));
    };
  }, [drawerFocus]);
  return <ScreenReadyContext value={promoteHeading}>
    <div className="shell-screen" ref={bindRef} tabIndex={-1} onFocusCapture={event => {
      if (event.target instanceof HTMLElement) memory.current.focus = event.target;
    }}>{children}</div>
  </ScreenReadyContext>;
}

function returnScope(route: Route, address: Address) {
  if (route.name === 'board' || route.name === 'graph') return JSON.stringify([address.project, address.boardView, address.search]);
  if (route.name === 'workspace') return JSON.stringify([address.project]);
  if (route.name === 'done') return JSON.stringify([address.project, address.doneView, address.search, address.page]);
  if (route.name === 'decisions') return JSON.stringify([address.project, address.search, address.page]);
}

export const MAX_RETAINED_SCREENS = 12;

type Entry = { key: string; route: Route; address: Address; visit: number; lastUsed: number };
function screenKey(route: Route, address: Address) {
  // List screens own route/project; PanelLayout owns source/Goal/Task details.
  if (route.name === 'workspace'
    || (route.name === 'board' || route.name === 'graph') && address.list === 'tasks'
    || route.name === 'done' && address.list === 'done'
    || route.name === 'decisions' && address.list === 'decisions') {
    return JSON.stringify([route.name, address.project]);
  }
  const target = address.taskId || address.chatId || address.path?.startsWith('/goal/');
  return JSON.stringify([route.name, address.project, address.source, target ? address.path : '']);
}

function selectEvictedKeys(
  visited: Entry[],
  activeKey: string,
  limit: number,
  isDirty: (key: string) => boolean,
): Set<string> {
  const excess = visited.length - limit;
  if (excess <= 0) return new Set();
  const clean = visited
    .filter(entry => entry.key !== activeKey && !isDirty(entry.key))
    .sort((a, b) => a.lastUsed - b.lastUsed);
  return new Set(clean.slice(0, excess).map(entry => entry.key));
}

function ScreenContent({ route, address, onReady }: { route: Route; address: Address; onReady?: () => void }) {
  const promoteHeading = useContext(ScreenReadyContext);
  const drawerFocus = useContext(DrawerFocusContext);
  useLayoutEffect(() => { promoteHeading?.(); }, [promoteHeading]);
  useEffect(() => {
    onReady?.();
    drawerFocus?.notifyReady();
  }, [onReady, drawerFocus]);
  return <route.Screen address={address} />;
}

/** Only visited destinations are mounted. Query changes update the current screen
 * without replacing its state; project/target identities never share a draft.
 * Clean hidden screens above maxRetained are evicted in LRU order while dirty drafts stay mounted. */
export function RegisteredScreens({ route, address, fallback, maxRetained = MAX_RETAINED_SCREENS, onScreenReady, onScreenError }: {
  route?: Route; address: Address; fallback: ReactNode; maxRetained?: number;
  onScreenReady?: () => void; onScreenError?: (error: unknown) => void;
}) {
  const key = route ? screenKey(route, address) : '';
  const limit = Math.max(1, maxRetained);
  const [nav, setNav] = useState<{ visited: Entry[]; activeKey: string; seq: number }>({ visited: [], activeKey: '', seq: 0 });
  const probes = useRef(new Map<string, () => boolean>());
  const current = nav.visited.find(entry => entry.key === key);
  if (route && (nav.activeKey !== key || current?.address.url.href !== address.url.href)) {
    const seq = nav.seq + 1;
    const visit = current ? (nav.activeKey !== key ? current.visit + 1 : current.visit) : 1;
    const entry = { key, route, address, visit, lastUsed: seq };
    const visited = current
      ? nav.visited.map(item => (item.key === key ? entry : item))
      : [...nav.visited, entry];
    setNav({ visited, activeKey: key, seq });
  } else if (!route && nav.activeKey !== '') {
    setNav({ visited: nav.visited, activeKey: '', seq: nav.seq });
  }
  useEffect(() => {
    const evict = selectEvictedKeys(nav.visited, nav.activeKey, limit, entryKey => Boolean(probes.current.get(entryKey)?.()));
    if (evict.size === 0) return;
    setNav(prev => {
      const next = prev.visited.filter(entry => entry.key === prev.activeKey || !evict.has(entry.key));
      return next.length === prev.visited.length ? prev : { ...prev, visited: next };
    });
  }, [nav.visited, nav.activeKey, limit]);
  const registerProbe = useCallback((entryKey: string, probe: (() => boolean) | null) => {
    if (probe) probes.current.set(entryKey, probe);
    else probes.current.delete(entryKey);
  }, []);
  return <>
    {nav.visited.map(entry => {
      const active = entry.key === key;
      const entryAddress = active ? address : entry.address;
      return <ReloadActivity key={entry.key} mode={active ? 'visible' : 'hidden'} onDirtyProbe={probe => registerProbe(entry.key, probe)}>
        <ScreenRegion returnScope={returnScope(entry.route, entryAddress)}>
          <ErrorBoundary resetKey={`${entry.visit}:${entryAddress.url.href}`} onError={onScreenError}>
            <Suspense fallback={<main role="status" className="app-message" data-screen-loading="">{t('불러오는 중')}</main>}>
              <ScreenContent route={entry.route} address={entryAddress} onReady={active ? onScreenReady : undefined} />
            </Suspense>
          </ErrorBoundary>
        </ScreenRegion>
      </ReloadActivity>;
    })}
    {!route && <ScreenRegion key={address.url.href}>{fallback}</ScreenRegion>}
  </>;
}
