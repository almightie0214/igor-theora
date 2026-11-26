import { createContext, useCallback, useContext, useMemo, useSyncExternalStore } from 'react';
import { boardView, normalizeListQuery, readAddress } from './address';
import type { Address, BoardView } from './address';
import type { Route } from './route';

export const CurrentProjectContext = createContext('');
const change = 'theora:navigate';
const leaveBlockers = new Set<symbol>();
let blockedLocation: { href: string; state: unknown } | null = null;

function onBlockedPopstate(event: PopStateEvent) {
  if (!blockedLocation || leaveBlockers.size === 0) return;
  event.stopImmediatePropagation();
  window.history.pushState(blockedLocation.state, '', blockedLocation.href);
}

export function isLeaveBlocked(): boolean {
  return leaveBlockers.size > 0;
}

export function blockLeave(): () => void {
  const token = Symbol('leave-block');
  if (leaveBlockers.size === 0) {
    blockedLocation = { href: window.location.href, state: window.history.state };
    window.addEventListener('popstate', onBlockedPopstate, true);
  }
  leaveBlockers.add(token);
  return () => {
    if (!leaveBlockers.delete(token) || leaveBlockers.size > 0) return;
    window.removeEventListener('popstate', onBlockedPopstate, true);
    blockedLocation = null;
  };
}

function subscribe(listener: () => void) {
  window.addEventListener(change, listener);
  window.addEventListener('popstate', listener);
  window.addEventListener('hashchange', listener);
  return () => {
    window.removeEventListener(change, listener);
    window.removeEventListener('popstate', listener);
    window.removeEventListener('hashchange', listener);
  };
}

const href = () => window.location.href;

function storedBoardView(): BoardView {
  const saved: unknown = window.history.state?.theoraBoardView;
  const entryView = typeof saved === 'string' ? boardView(saved) : undefined;
  if (entryView) return entryView;
  try { return boardView(window.localStorage.getItem('boardView')) ?? 'status'; }
  catch { return 'status'; }
}

function selectedProject(): string {
  const saved: unknown = window.history.state?.theoraSelectedProject;
  return typeof saved === 'string' ? saved : '';
}

function addressKey(): string {
  return JSON.stringify([href(), selectedProject(), storedBoardView()]);
}

function browserAddress(url: URL, currentProject: string): Address {
  return readAddress(url, {
    selectedProject: selectedProject(), currentProject, boardView: storedBoardView(),
  });
}

export function useAddress() {
  const currentProject = useContext(CurrentProjectContext);
  const key = useSyncExternalStore(subscribe, addressKey, addressKey);
  return useMemo(() => {
    const [url, selected, view] = JSON.parse(key) as [string, string, BoardView];
    return readAddress(new URL(url), { selectedProject: selected, currentProject, boardView: view });
  }, [key, currentProject]);
}

function carryDecisionList(query: URLSearchParams, current: Address) {
  const list = { project: current.project, q: current.search, page: String(current.page) };
  for (const [key, value] of Object.entries(list)) {
    if (!query.has(key)) query.set(key, value);
  }
  query.set('from', 'decisions');
}

function explicitBoardView(address: Address): BoardView | undefined {
  return address.list === 'done' ? undefined : boardView(address.query.get('view'));
}

function navigationAddress(url: URL, currentProject: string) {
  const current = browserAddress(new URL(href()), currentProject);
  const activeBoardView = explicitBoardView(current) ?? storedBoardView();
  const context = { selectedProject: current.project, currentProject, boardView: activeBoardView };
  const target = readAddress(url, context);
  if (target.legacyScreen === 'design' && !target.query.has('project')) {
    target.query.set('project', current.project);
  }
  if (current.list === 'decisions' && target.taskId && !target.query.has('from')) {
    carryDecisionList(target.query, current);
  } else {
    normalizeListQuery(target.query, target.list, activeBoardView);
  }
  return { address: readAddress(url, context), activeBoardView };
}

function commitAddress({ address, activeBoardView }: ReturnType<typeof navigationAddress>, replace = false) {
  if (isLeaveBlocked()) return;
  if (address.url.href === href()) { window.dispatchEvent(new Event(change)); return; }
  // Usage and decisions can retain a selection absent from their URL.
  const keepsSelection = address.path === '/usage' || address.list === 'decisions';
  const state = {
    theoraSelectedProject: keepsSelection ? address.project : undefined,
    theoraBoardView: explicitBoardView(address) ?? activeBoardView,
  };
  if (replace) window.history.replaceState(state, '', address.url);
  else window.history.pushState(state, '', address.url);
  window.dispatchEvent(new Event(change));
}

type NavigateOptions = { replace?: boolean };

export function useNavigate() {
  const currentProject = useContext(CurrentProjectContext);
  return useCallback((to: string, options: NavigateOptions = {}) => {
    const url = new URL(to, href());
    if (url.origin !== window.location.origin) throw new Error('Console navigation must stay on the same origin');
    commitAddress(navigationAddress(url, currentProject), options.replace);
  }, [currentProject]);
}

export function isCurrentTabClick(event: Pick<MouseEvent, 'defaultPrevented' | 'button' | 'metaKey' | 'ctrlKey' | 'shiftKey' | 'altKey'>) {
  return !event.defaultPrevented && event.button === 0
    && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
}

export function followInternalLink(event: MouseEvent, match: (address: Address) => Route | undefined, currentProject: string) {
  if (!isCurrentTabClick(event) || !(event.target instanceof Element)) return;
  const link = event.target.closest('a[href]');
  if (!(link instanceof HTMLAnchorElement) || link.hasAttribute('download') || link.hasAttribute('data-document-reload')) return;
  if (link.target && link.target !== '_self') return;
  const url = URL.parse(link.href);
  if (!url || url.origin !== window.location.origin || url.hash) return;
  const prepared = navigationAddress(url, currentProject);
  if (!match(prepared.address)) return;
  event.preventDefault();
  if (isLeaveBlocked()) return;
  commitAddress(prepared);
}
