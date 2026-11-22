import { useLayoutEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import type { Address } from '../app/address';
import type { Route } from '../app/route';
import { ReloadActivity } from '../header/ReloadBoundary';
import { TablePublicationContext } from '../parts/table/types';
import { ScreenReturn, focusVisible } from './ScreenReturn';
export { focusReady, focusVisible } from './ScreenReturn';

type Position = { node: HTMLElement; top: number; left: number };

/** Activity keeps drafts/selection/DOM, while disconnecting hidden screens' effects.
 * Preserve real focus and scroll nodes instead of inferring replacement identities. */
export function ScreenRegion({ children, returnScope }: { children: ReactNode; returnScope?: string }) {
  return returnScope === undefined ? <RetainedRegion>{children}</RetainedRegion>
    : <ReturningRegion scope={returnScope}>{children}</ReturningRegion>;
}
function ReturningRegion({ children, scope }: { children: ReactNode; scope: string }) {
  const ref = useRef<HTMLDivElement>(null), [returning] = useState(() => new ScreenReturn());
  useLayoutEffect(() => {
    const root = ref.current;
    if (!root) return;
    returning.start(root, scope);
    return () => returning.leave(root);
  }, [returning, scope]);
  return <TablePublicationContext value={returning.publish}>
    <div className="shell-screen" ref={ref} tabIndex={-1} onFocusCapture={event => {
      if (event.target instanceof HTMLElement) returning.remember(event.target, scope);
    }}>{children}</div>
  </TablePublicationContext>;
}
function RetainedRegion({ children }: { children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const memory = useRef<{ focus: HTMLElement | null; positions: Position[] }>({ focus: null, positions: [] });
  useLayoutEffect(() => {
    const box = ref.current;
    if (!box) return;
    const saved = memory.current;
    const restore = () => {
      if (!box.checkVisibility() || box.closest('[hidden],[inert]')) return;
      const heading = box.querySelector<HTMLElement>('h1,h2');
      if (heading && !heading.hasAttribute('tabindex')) heading.tabIndex = -1;
      if (!focusVisible(saved.focus)) focusVisible(heading ?? box);
      saved.positions.forEach(({ node, top, left }) => { node.scrollTop = top; node.scrollLeft = left; });
    };
    restore();
    return () => {
      const active = document.activeElement;
      if (active instanceof HTMLElement && box.contains(active)) saved.focus = active;
      saved.positions = [box, ...box.querySelectorAll<HTMLElement>('*')]
        .filter(node => node.scrollTop !== 0 || node.scrollLeft !== 0)
        .map(node => ({ node, top: node.scrollTop, left: node.scrollLeft }));
    };
  }, []);
  return <div className="shell-screen" ref={ref} tabIndex={-1} onFocusCapture={event => {
    if (event.target instanceof HTMLElement) memory.current.focus = event.target;
  }}>{children}</div>;
}

function returnScope(route: Route, address: Address) {
  if (route.name === 'board') return JSON.stringify([address.project, address.boardView, address.search]);
  if (route.name === 'workspace') return JSON.stringify([address.project]);
  if (route.name === 'decisions') return JSON.stringify([address.project, address.search, address.page]);
}

type Entry = { key: string; route: Route; address: Address };
function screenKey(route: Route, address: Address) {
  // The board list owns route/project; PanelLayout owns source/Goal/Task details.
  if (route.name === 'workspace' || route.name === 'board' && address.list === 'tasks') return JSON.stringify([route.name, address.project]);
  const target = address.taskId || address.chatId || address.reportId || address.path?.startsWith('/goal/');
  return JSON.stringify([route.name, address.project, address.source, target ? address.path : '']);
}

/** Only visited destinations are mounted. Query changes update the current screen
 * without replacing its state; project/target identities never share a draft. */
export function RegisteredScreens({ route, address, fallback }: {
  route?: Route; address: Address; fallback: ReactNode;
}) {
  const key = route ? screenKey(route, address) : '';
  const [visited, setVisited] = useState<Entry[]>([]);
  const current = visited.find(entry => entry.key === key);
  if (route && current?.address.url.href !== address.url.href) {
    const entry = { key, route, address };
    setVisited([...visited.filter(item => item.key !== key), entry]);
  }
  return <>
    {visited.map(entry => <ReloadActivity key={entry.key} mode={entry.key === key ? 'visible' : 'hidden'}>
      <ScreenRegion returnScope={returnScope(entry.route, entry.key === key ? address : entry.address)}>
        <entry.route.Screen address={entry.key === key ? address : entry.address} />
      </ScreenRegion>
    </ReloadActivity>)}
    {!route && <ScreenRegion key={address.url.href}>{fallback}</ScreenRegion>}
  </>;
}
