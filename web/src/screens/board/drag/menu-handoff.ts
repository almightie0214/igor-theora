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
