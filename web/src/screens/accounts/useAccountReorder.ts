import { useContext } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent } from 'react';
import { insideScrollBounds, rowReorderHandle, useRowReorder } from '../../parts/table';
import type { Point } from '../../parts/table';
import { SettingsContext } from '../settings/contract';

type AccountItem = { readonly key: string; readonly provider: string };

const handles = (root: HTMLElement, provider?: string) => [...root.querySelectorAll<HTMLElement>('[data-account-order]')]
  .filter(handle => provider === undefined || handle.dataset.accountProvider === provider);

/** A provider band boundary is a drop boundary: only the dragged provider's rows accept the drop. */
function dropAccount(root: HTMLElement, item: AccountItem, point: Point): AccountItem | null {
  if (!insideScrollBounds(root, point)) return null;
  const hit = handles(root, item.provider).find(handle => {
    const rect = handle.closest('tr')?.getBoundingClientRect();
    return !!rect && point.x >= rect.left && point.x <= rect.right && point.y >= rect.top && point.y <= rect.bottom;
  });
  const key = hit?.dataset.accountOrder;
  return key && key !== item.key ? { key, provider: item.provider } : null;
}

/** Moves one account key to another key's place inside its provider's visible order. */
export function reorderKeys(keys: readonly string[], from: string, to: string) {
  const index = keys.indexOf(from), target = keys.indexOf(to);
  if (index < 0 || target < 0 || index === target) return null;
  const next = keys.filter(key => key !== from);
  next.splice(target, 0, from);
  return next;
}

export function nearby(keys: readonly string[], key: string, step: number) {
  const index = keys.indexOf(key);
  return index < 0 ? undefined : keys[index + step];
}

function arrowMove(event: ReactKeyboardEvent, ordered: boolean, keysOf: (provider: string) => readonly string[]) {
  if (!ordered || !event.altKey || (event.key !== 'ArrowUp' && event.key !== 'ArrowDown')) return undefined;
  const owner = event.target instanceof Element
    ? event.target.closest<HTMLElement>('[data-account-order]')
      ?? event.target.closest('tr')?.querySelector<HTMLElement>('[data-account-order]') : null;
  const key = owner?.dataset.accountOrder, provider = owner?.dataset.accountProvider;
  if (!key || !provider) return undefined;
  const target = nearby(keysOf(provider), key, event.key === 'ArrowUp' ? -1 : 1);
  return target === undefined ? undefined : { key, provider, target };
}

/** Shared table row reorder owns pointer drag; this screen owns provider drop boundaries and Alt+Arrow keys. */
export function useAccountReorder(ordered: boolean, move: (provider: string, from: string, to: string) => void,
  keysOf: (provider: string) => readonly string[]) {
  const settings = useContext(SettingsContext);
  const reorder = useRowReorder<AccountItem>({
    enabled: ordered, capturePointer: true,
    resolveItem: (target, root, touch) => {
      const owner = rowReorderHandle(target, root, '[data-account-order]', touch);
      const key = owner?.dataset.accountOrder, provider = owner?.dataset.accountProvider;
      return key && provider ? { key, provider } : null;
    },
    resolveDrop: dropAccount,
    sameItem: (a, b) => a.provider === b.provider && a.key === b.key,
    onCommit: (from, to) => move(from.provider, from.key, to.key),
    onActiveChange: active => settings?.controller.setPaused(active),
  });
  const keyboard = (event: ReactKeyboardEvent) => {
    const found = arrowMove(event, ordered, keysOf);
    if (!found) return;
    event.preventDefault(); event.stopPropagation();
    move(found.provider, found.key, found.target);
    // On a precise pointer the handle is hidden: return to the visible name instead.
    queueMicrotask(() => {
      const handle = reorder.root.current && handles(reorder.root.current, found.provider).find(item => item.dataset.accountOrder === found.key);
      const target = matchMedia('(hover: none), (pointer: coarse)').matches ? handle
        : handle?.closest('tr')?.querySelector<HTMLElement>('.accounts-name');
      target?.focus({ preventScroll: true });
    });
  };
  return {
    root: reorder.root,
    drag: reorder.drag ? { key: reorder.drag.item.key, target: reorder.drag.target?.key ?? null } : null,
    handlers: { ...reorder.handlers, onKeyDownCapture: keyboard },
  };
}
