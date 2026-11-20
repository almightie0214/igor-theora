import { useEffect, useRef, useState } from 'react';
import type { KeyboardEvent as ReactKeyboardEvent, MouseEvent, PointerEvent as ReactPointerEvent } from 'react';
import { useMove } from 'react-aria';

type Point = { x: number; y: number };
type Drag = Point & { id: number; key: string; provider: string; start: Point; active: boolean; cancelled: boolean };
const interactive = 'button,a,input,textarea,select,label,[role="button"],[contenteditable="true"]';

const handles = (root: HTMLElement, provider?: string) => [...root.querySelectorAll<HTMLElement>('[data-account-order]')]
  .filter(handle => provider === undefined || handle.dataset.accountProvider === provider);
/** A provider band boundary is a drop boundary: only the dragged provider's rows accept the drop. */
function dropKey(root: HTMLElement | null, drag: Drag): string | null {
  if (!root) return null;
  const area = root.querySelector('.table-scroll')?.getBoundingClientRect();
  if (!area || drag.x < Math.max(0, area.left) || drag.x > Math.min(innerWidth, area.right)
    || drag.y < Math.max(0, area.top) || drag.y > Math.min(innerHeight, area.bottom)) return null;
  const hit = handles(root, drag.provider).find(handle => {
    const rect = handle.closest('tr')?.getBoundingClientRect();
    return !!rect && drag.x >= rect.left && drag.x <= rect.right && drag.y >= rect.top && drag.y <= rect.bottom;
  });
  const key = hit?.dataset.accountOrder;
  return key && key !== drag.key ? key : null;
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

function dragHandle(event: ReactPointerEvent<HTMLDivElement>, ordered: boolean, busy: boolean) {
  if (!ordered || busy || event.button !== 0 || !(event.target instanceof Element)) return undefined;
  const handle = event.target.closest<HTMLElement>('[data-account-order]');
  const touch = event.pointerType === 'touch' || matchMedia('(hover: none), (pointer: coarse)').matches;
  if (!handle && (touch || event.target.closest(interactive))) return undefined;
  const owner = handle ?? event.target.closest('tr')?.querySelector<HTMLElement>('[data-account-order]');
  return owner?.dataset.accountProvider && owner.dataset.accountOrder ? owner : undefined;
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

/** React Aria owns gesture listeners; the screen owns row eligibility and the drop boundary. */
export function useAccountReorder(ordered: boolean, move: (provider: string, from: string, to: string) => void,
  keysOf: (provider: string) => readonly string[]) {
  const root = useRef<HTMLDivElement>(null), pointer = useRef<Drag | null>(null), suppressClick = useRef(false);
  const [drag, setDrag] = useState<{ key: string; target: string | null } | null>(null);
  const finish = () => {
    const current = pointer.current;
    pointer.current = null;
    if (!current?.active) return;
    const target = root.current && !current.cancelled ? dropKey(root.current, current) : null;
    suppressClick.current = Boolean(target) && ordered;
    setDrag(null);
    if (ordered && target) move(current.provider, current.key, target);
  };
  const { moveProps } = useMove({
    onMove: () => {
      const current = pointer.current;
      if (!current || current.cancelled || !root.current) return;
      if (!current.active && Math.hypot(current.x - current.start.x, current.y - current.start.y) < 6) return;
      current.active = true;
      setDrag({ key: current.key, target: dropKey(root.current, current) });
    },
    onMoveEnd: finish,
  });
  useEffect(() => {
    const position = (event: PointerEvent) => {
      const current = pointer.current;
      if (current?.id !== event.pointerId) return;
      current.x = event.clientX; current.y = event.clientY;
      if (event.type === 'pointerup' && !current.active) pointer.current = null;
    };
    const cancel = () => {
      if (pointer.current?.active) pointer.current.cancelled = true;
      else pointer.current = null;
      setDrag(null);
    };
    const escape = (event: KeyboardEvent) => { if (event.key === 'Escape') cancel(); };
    window.addEventListener('pointermove', position, true); window.addEventListener('pointerup', position, true);
    window.addEventListener('pointercancel', cancel, true); window.addEventListener('blur', cancel);
    window.addEventListener('keydown', escape, true);
    return () => {
      window.removeEventListener('pointermove', position, true); window.removeEventListener('pointerup', position, true);
      window.removeEventListener('pointercancel', cancel, true); window.removeEventListener('blur', cancel);
      window.removeEventListener('keydown', escape, true);
      pointer.current = null; setDrag(null);
    };
  }, []);
  const start = (event: ReactPointerEvent<HTMLDivElement>) => {
    suppressClick.current = false;
    const owner = dragHandle(event, ordered, pointer.current !== null);
    if (!owner) return;
    pointer.current = {
      id: event.pointerId, key: owner.dataset.accountOrder!, provider: owner.dataset.accountProvider!,
      start: { x: event.clientX, y: event.clientY }, x: event.clientX, y: event.clientY, active: false, cancelled: false,
    };
    event.currentTarget.setPointerCapture?.(event.pointerId);
    moveProps.onPointerDown?.(event);
  };
  const click = (event: MouseEvent) => {
    if (!suppressClick.current) return;
    suppressClick.current = false; event.preventDefault(); event.stopPropagation();
  };
  const keyboard = (event: ReactKeyboardEvent) => {
    const found = arrowMove(event, ordered, keysOf);
    if (!found) return;
    event.preventDefault(); event.stopPropagation();
    move(found.provider, found.key, found.target);
    // On a precise pointer the handle is hidden: return to the visible name instead.
    queueMicrotask(() => {
      const handle = root.current && handles(root.current, found.provider).find(item => item.dataset.accountOrder === found.key);
      const target = matchMedia('(hover: none), (pointer: coarse)').matches ? handle
        : handle?.closest('tr')?.querySelector<HTMLElement>('.accounts-name');
      target?.focus({ preventScroll: true });
    });
  };
  const lostCapture = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (event.target !== root.current || pointer.current?.id !== event.pointerId) return;
    pointer.current.cancelled = true; setDrag(null);
  };
  return { root, drag, handlers: { onPointerDownCapture: start, onClickCapture: click, onKeyDownCapture: keyboard,
    onLostPointerCaptureCapture: lostCapture } };
}
