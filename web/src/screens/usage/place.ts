import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { RefObject } from 'react';
import { ConsoleDataContext } from '../../data';
import type { ConsoleStore } from '../../data';

export type ScrollOffset = { readonly left: number; readonly top: number };
export type UsagePlace = {
  top: number;
  scroll: Map<string, ScrollOffset>;
  open: Set<string>;
  expanded: Set<string>;
};
export type UsagePlaceContextValue = {
  expanded: ReadonlySet<string>;
  toggleExpanded: (key: string) => void;
};

const sessions = new WeakMap<ConsoleStore, Map<string, UsagePlace>>();
const fallbackSession = new Map<string, UsagePlace>();
const emptySet: ReadonlySet<string> = new Set();

export const UsagePlaceContext = createContext<UsagePlaceContextValue | null>(null);

export function sessionPlaces(store: ConsoleStore | null): Map<string, UsagePlace> {
  if (!store) return fallbackSession;
  let map = sessions.get(store);
  if (!map) {
    map = new Map();
    sessions.set(store, map);
  }
  return map;
}

export function ensurePlace(places: Map<string, UsagePlace>, key: string): UsagePlace {
  let place = places.get(key);
  if (!place) {
    place = { top: 0, scroll: new Map(), open: new Set(), expanded: new Set() };
    places.set(key, place);
  }
  return place;
}

export function scrollKey(node: Element): string {
  const explicit = node.getAttribute('data-usage-scroll');
  if (explicit) return explicit;
  return node.classList.contains('table-scroll') ? `table:${node.getAttribute('aria-label') || ''}` : '';
}

export function recordScrollTarget(places: Map<string, UsagePlace>, key: string, target: EventTarget | null, shell: HTMLElement | null) {
  if (!(target instanceof HTMLElement)) return;
  if (target === shell) {
    ensurePlace(places, key).top = target.scrollTop;
    return;
  }
  const id = scrollKey(target);
  if (id) ensurePlace(places, key).scroll.set(id, { left: target.scrollLeft, top: target.scrollTop });
}

export function recordDetailsToggle(places: Map<string, UsagePlace>, key: string, target: EventTarget | null) {
  if (!(target instanceof HTMLDetailsElement)) return;
  const id = target.dataset.usageDetails;
  if (!id) return;
  const place = ensurePlace(places, key);
  if (target.open) place.open.add(id);
  else place.open.delete(id);
}

/** Captures the visible address's scroll and disclosure state once at a navigation or hide boundary. */
export function capturePlace(root: HTMLElement, place: UsagePlace) {
  const shell = root.closest<HTMLElement>('.shell-screen');
  if (shell) place.top = shell.scrollTop;
  for (const node of root.querySelectorAll<HTMLElement>('.table-scroll,[data-usage-scroll]')) {
    const id = scrollKey(node);
    if (id) place.scroll.set(id, { left: node.scrollLeft, top: node.scrollTop });
  }
  const open = new Set<string>();
  for (const node of root.querySelectorAll<HTMLDetailsElement>('details[data-usage-details]')) {
    const id = node.dataset.usageDetails;
    if (id && node.open) open.add(id);
  }
  place.open = open;
}

/** Applies a previously recorded place once when that address's data is rendered. */
export function restorePlace(root: HTMLElement, place: UsagePlace) {
  for (const node of root.querySelectorAll<HTMLDetailsElement>('details[data-usage-details]')) {
    const id = node.dataset.usageDetails;
    if (!id) continue;
    const shouldOpen = place.open.has(id);
    if (node.open !== shouldOpen) node.open = shouldOpen;
  }
  for (const node of root.querySelectorAll<HTMLElement>('.table-scroll,[data-usage-scroll]')) {
    const id = scrollKey(node);
    const saved = id ? place.scroll.get(id) : undefined;
    node.scrollLeft = saved?.left ?? 0;
    node.scrollTop = saved?.top ?? 0;
  }
  const shell = root.closest<HTMLElement>('.shell-screen');
  if (shell) shell.scrollTop = place.top;
}

export function useUsagePlace(mainRef: RefObject<HTMLElement | null>, placeKey: string, ready: boolean) {
  const store = useContext(ConsoleDataContext);
  const places = sessionPlaces(store);
  const [, bump] = useState(0);
  const restored = useRef<string | null>(null);
  const pendingPostLayout = useRef<string | null>(null);
  const movedFrom = useRef<string | null>(null);
  const keyRef = useRef(placeKey);

  useLayoutEffect(() => {
    keyRef.current = placeKey;
    const main = mainRef.current;
    const shell = main?.closest<HTMLElement>('.shell-screen') ?? null;
    const scrollHost = shell ?? main;
    const canRecord = () => restored.current === keyRef.current && pendingPostLayout.current !== keyRef.current;
    const onScroll = (event: Event) => {
      if (!canRecord()) return;
      movedFrom.current = null;
      recordScrollTarget(places, keyRef.current, event.target, shell);
    };
    const onToggle = (event: Event) => {
      if (!canRecord()) return;
      movedFrom.current = null;
      recordDetailsToggle(places, keyRef.current, event.target);
    };
    scrollHost?.addEventListener('scroll', onScroll, true);
    main?.addEventListener('toggle', onToggle, true);
    return () => {
      scrollHost?.removeEventListener('scroll', onScroll, true);
      main?.removeEventListener('toggle', onToggle, true);
      const wasRestored = restored.current === placeKey;
      const wasPending = pendingPostLayout.current === placeKey;
      if (movedFrom.current === placeKey) movedFrom.current = null;
      else if (main && wasRestored && !wasPending) capturePlace(main, ensurePlace(places, placeKey));
      restored.current = null;
      pendingPostLayout.current = null;
    };
  }, [mainRef, places, placeKey]);

  useLayoutEffect(() => {
    if (!ready || restored.current === placeKey || !mainRef.current) return;
    restored.current = placeKey;
    const saved = places.get(placeKey);
    if (!saved) return;
    pendingPostLayout.current = placeKey;
    restorePlace(mainRef.current, saved);
  }, [mainRef, places, placeKey, ready]);

  useEffect(() => {
    if (!ready || pendingPostLayout.current !== placeKey || !mainRef.current) return;
    pendingPostLayout.current = null;
    const saved = places.get(placeKey);
    if (saved) restorePlace(mainRef.current, saved);
  }, [mainRef, places, placeKey, ready]);

  const captureBeforeMove = useCallback(() => {
    const key = keyRef.current;
    if (restored.current !== key || pendingPostLayout.current === key) return;
    movedFrom.current = key;
    if (mainRef.current) capturePlace(mainRef.current, ensurePlace(places, key));
  }, [mainRef, places]);

  const toggleExpanded = useCallback((id: string) => {
    const place = ensurePlace(places, keyRef.current);
    const next = new Set(place.expanded);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    place.expanded = next;
    bump(n => n + 1);
  }, [places]);

  const expanded = places.get(placeKey)?.expanded ?? emptySet;
  const context = useMemo(() => ({ expanded, toggleExpanded }), [expanded, toggleExpanded]);
  return { context, captureBeforeMove };
}
