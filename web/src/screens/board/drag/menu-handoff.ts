import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { RefObject } from 'react';
import { focusReady, focusVisible } from '../../../shell/ScreenRegion';
import type { PriorityRef } from './Priorities';

export type PriorityFocusDestination =
  | { readonly kind: 'row'; readonly project: string; readonly goalId: string }
  | { readonly kind: 'trigger'; readonly project: string; readonly goalId: string }
  | { readonly kind: 'title' };

export type PriorityFocusHandoff = {
  readonly schedule: (destination: PriorityFocusDestination) => void;
  readonly afterMenuClose: (menuKey: string, destination: PriorityFocusDestination) => void;
  readonly menuOpened: (menuKey: string) => void;
  readonly menuClosed: (menuKey: string, fallback?: PriorityRef, fromCleanup?: boolean) => void;
};

type PendingHandoff = {
  readonly destination: PriorityFocusDestination;
  readonly waitForMenu: string | null;
  readonly onlyIfLost?: boolean;
  readonly retried?: boolean;
};

export function moveFocusDestination(project: string, goalId: string): PriorityFocusDestination {
  return { kind: 'row', project, goalId };
}

export function removalFocusDestination(
  project: string,
  items: readonly Pick<PriorityRef, 'id'>[],
  goalId: string,
): PriorityFocusDestination {
  const index = items.findIndex(item => item.id === goalId);
  const survivor = index >= 0 ? items[index + 1] ?? items[index - 1] : undefined;
  return survivor ? { kind: 'row', project, goalId: survivor.id } : { kind: 'title' };
}

function panelTitleOf(root: HTMLElement | null): HTMLElement | null {
  const title = root?.closest('.shell-panel-detail')?.querySelector<HTMLElement>('[data-layout-focus="panel-title"]')
    ?? root?.closest('.shell-panels')?.querySelector<HTMLElement>('[data-layout-focus="panel-title"]')
    ?? root?.querySelector<HTMLElement>('[data-layout-focus="panel-title"]')
    ?? null;
  return focusReady(title) ? title : null;
}

function rowOf(root: HTMLElement | null, project: string, goalId: string): HTMLElement | null {
  if (!root) return null;
  const group = [...root.querySelectorAll<HTMLElement>('[data-priority-project]')]
    .find(node => node.dataset.priorityProject === project);
  return [...group?.querySelectorAll<HTMLElement>('[data-priority-item]') ?? []]
    .find(node => node.dataset.priorityItem === goalId) ?? null;
}

export function resolvePriorityFocus(
  root: HTMLElement | null,
  destination: PriorityFocusDestination,
): HTMLElement | null {
  if (destination.kind === 'trigger') {
    const row = rowOf(root, destination.project, destination.goalId);
    const trigger = row?.querySelector<HTMLElement>('[data-priority-menu]') ?? null;
    if (focusReady(trigger)) return trigger;
    if (focusReady(row)) return row;
    return panelTitleOf(root);
  }
  if (destination.kind === 'row') {
    const row = rowOf(root, destination.project, destination.goalId);
    if (focusReady(row)) return row;
  }
  return panelTitleOf(root);
}

function shouldRestoreTrigger(root: HTMLElement | null, project: string, goalId: string): boolean {
  const active = document.activeElement;
  if (!active || active === document.body) return true;
  return active === rowOf(root, project, goalId) || Boolean(active.closest('.surface-popover,[role="menu"]'));
}

/** Hands focus to a moved/surviving row, menu trigger, or panel title after commit and menu close. */
export function usePriorityFocusHandoff(
  rootRef: RefObject<HTMLElement | null>,
  watch: unknown,
): PriorityFocusHandoff {
  const pendingRef = useRef<PendingHandoff | null>(null);
  const openMenuRef = useRef<string | null>(null);
  const [tick, setTick] = useState(0);

  const schedule = useCallback((destination: PriorityFocusDestination) => {
    pendingRef.current = { destination, waitForMenu: null };
    setTick(count => count + 1);
  }, []);

  const afterMenuClose = useCallback((menuKey: string, destination: PriorityFocusDestination) => {
    pendingRef.current = { destination, waitForMenu: menuKey };
    setTick(count => count + 1);
  }, []);

  const menuOpened = useCallback((menuKey: string) => {
    openMenuRef.current = menuKey;
  }, []);

  const menuClosed = useCallback((menuKey: string, fallback?: PriorityRef, fromCleanup = false) => {
    if (openMenuRef.current === menuKey) openMenuRef.current = null;
    if (fromCleanup) return;
    if (pendingRef.current?.waitForMenu === menuKey) {
      setTick(count => count + 1);
    } else if (!pendingRef.current && fallback) {
      pendingRef.current = {
        destination: { kind: 'trigger', project: fallback.project, goalId: fallback.id },
        waitForMenu: null,
        onlyIfLost: true,
      };
      setTick(count => count + 1);
    }
  }, []);

  const flush = useCallback((finalPass: boolean) => {
    const pending = pendingRef.current;
    if (!pending || pending.waitForMenu && openMenuRef.current === pending.waitForMenu) return;
    const root = rootRef.current;
    // Popover closes clear inert in child useEffect cleanup; defer from layout to effect pass.
    if (!finalPass && root?.closest('[inert]')) return;
    pendingRef.current = null;
    const dest = pending.destination;
    if (pending.onlyIfLost && dest.kind === 'trigger' && !shouldRestoreTrigger(root, dest.project, dest.goalId)) return;
    const target = resolvePriorityFocus(root, dest);
    if (target && !focusVisible(target) && !pending.retried) {
      pendingRef.current = { ...pending, waitForMenu: null, retried: true };
      setTick(count => count + 1);
    }
  }, [rootRef]);

  useLayoutEffect(() => flush(false), [flush, tick, watch]);
  useEffect(() => flush(true), [flush, tick, watch]);

  return useMemo(() => ({ schedule, afterMenuClose, menuOpened, menuClosed }),
    [schedule, afterMenuClose, menuOpened, menuClosed]);
}

function ownerVisible(node: HTMLElement | null): boolean {
  if (!node?.isConnected || node.closest('[hidden],[inert]')) return false;
  for (let current: HTMLElement | null = node; current; current = current.parentElement) {
    const style = getComputedStyle(current);
    if (style.display !== 'contents' && !current.checkVisibility({ visibilityProperty: true })) return false;
    if (style.contentVisibility === 'hidden') return false;
  }
  return true;
}

function visiblePriorityTrigger(scope: string, menuOnly = false): HTMLElement | null {
  const selectors = menuOnly ? ['[data-priority-menu-trigger]'] : ['[data-priority-panel]', '[data-priority-menu-trigger]'];
  for (const selector of selectors) {
    const node = [...document.querySelectorAll<HTMLElement>(selector)]
      .find(item => item.dataset.priorityScope === scope && ownerVisible(item));
    if (focusReady(node)) return node;
  }
  return null;
}

/** Wait for React Aria's menu focus restoration, cancelling if its owner hides or focus moves elsewhere. */
function afterToolMenu(resolve: () => HTMLElement | null, trigger: HTMLElement | null, owner: () => HTMLElement | null) {
  let stopped = false;
  const stop = () => {
    stopped = true; observer.disconnect(); cancelAnimationFrame(frame);
    document.removeEventListener('focusin', onFocus, true);
  };
  const flush = () => {
    if (stopped) return;
    if (!ownerVisible(owner())) { stop(); return; }
    if ([...document.querySelectorAll<HTMLElement>('.surface-popover [role="menu"]')].some(ownerVisible)) return;
    if (focusVisible(resolve())) stop();
  };
  const onFocus = (event: FocusEvent) => {
    const target = event.target instanceof HTMLElement ? event.target : null;
    if (!target || target === document.body || target.closest('.surface-popover')) return;
    if (target === trigger) flush();
    else if (focusReady(target)) stop();
  };
  const observer = new MutationObserver(flush);
  observer.observe(document.body, { subtree: true, childList: true, attributes: true,
    attributeFilter: ['hidden', 'inert', 'open', 'style', 'class', 'data-exiting'] });
  document.addEventListener('focusin', onFocus, true);
  const frame = requestAnimationFrame(flush);
  queueMicrotask(flush);
  return stop;
}

export function focusGoalToggleFallback(button: HTMLElement) {
  focusVisible(button.closest('tr')?.querySelector<HTMLElement>('.table-group-toggle'));
}

type PanelFocusArgs = {
  scope: string; selected: string; priorityShown: boolean;
  contentRef: RefObject<HTMLDivElement | null>;
  returnTaskFocus: () => HTMLElement | null;
};

export function usePriorityPanelFocus({ scope, selected, priorityShown, contentRef, returnTaskFocus }: PanelFocusArgs) {
  const previous = useRef({ selected, priorityShown });
  const lastPanel = useRef<'task' | 'priority' | null>(null);
  const request = useRef<{ fromMenu: boolean; trigger: HTMLElement | null } | null>(null);
  const cancel = useRef<(() => void) | null>(null);
  const requestPriorityTitle = (fromMenu = false) => {
    request.current = { fromMenu, trigger: fromMenu ? visiblePriorityTrigger(scope, true) : null };
  };
  useLayoutEffect(() => () => { cancel.current?.(); cancel.current = null; }, []);
  useLayoutEffect(() => {
    const prev = previous.current;
    previous.current = { selected, priorityShown };
    if (selected) lastPanel.current = 'task';
    else if (priorityShown) lastPanel.current = 'priority';
    if (!priorityShown || selected) { cancel.current?.(); cancel.current = null; return; }
    const title = () => panelTitleOf(contentRef.current);
    if (request.current) {
      const wanted = request.current; request.current = null;
      cancel.current?.();
      cancel.current = wanted.fromMenu ? afterToolMenu(title, wanted.trigger,
        () => contentRef.current?.closest('.shell-panels')?.querySelector<HTMLElement>('.shell-panel-detail') ?? null) : null;
      if (!wanted.fromMenu) focusVisible(title());
    } else if (prev.selected) {
      if (contentRef.current?.closest('[inert]') || !focusVisible(returnTaskFocus())) focusVisible(title());
    }
  }, [selected, priorityShown, contentRef, returnTaskFocus]);
  const returnFocus = () => lastPanel.current === 'priority'
    ? visiblePriorityTrigger(scope) ?? returnTaskFocus() : returnTaskFocus();
  return { returnFocus, requestPriorityTitle };
}
