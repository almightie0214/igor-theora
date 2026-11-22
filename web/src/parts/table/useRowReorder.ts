import { useEffect, useRef, useState } from 'react';
import type { MouseEvent, PointerEvent as ReactPointerEvent } from 'react';
import { useMove } from 'react-aria';

export type Point = { readonly x: number; readonly y: number };
export type RowReorderDrag<TItem> = { readonly item: TItem; readonly target: TItem | null };
type ActiveDrag<TItem> = {
  id: number; item: TItem; start: Point; x: number; y: number; active: boolean; cancelled: boolean;
};

const defaultInteractive = 'button,a,input,textarea,select,label,[role="button"],[contenteditable="true"]';

export type RowReorderOptions<TItem> = {
  readonly enabled: boolean;
  readonly capturePointer?: boolean;
  readonly resolveItem: (target: Element, root: HTMLElement, touch: boolean) => TItem | null;
  readonly resolveDrop: (root: HTMLElement, item: TItem, point: Point) => TItem | null;
  readonly sameItem?: (a: TItem, b: TItem) => boolean;
  readonly onCommit: (from: TItem, to: TItem) => void;
  readonly onActiveChange?: (active: boolean) => void;
};

/** Shared React Aria pointer drag-reorder lifecycle for grouped settings tables. */
export function useRowReorder<TItem>({
  enabled, capturePointer = false,
  resolveItem, resolveDrop, sameItem = Object.is, onCommit, onActiveChange,
}: RowReorderOptions<TItem>) {
  const root = useRef<HTMLDivElement>(null), pointer = useRef<ActiveDrag<TItem> | null>(null);
  const suppressClick = useRef(false);
  const [drag, setDrag] = useState<RowReorderDrag<TItem> | null>(null);
  const callbacks = useRef({ resolveDrop, sameItem, onCommit, onActiveChange, enabled });
  useEffect(() => { callbacks.current = { resolveDrop, sameItem, onCommit, onActiveChange, enabled }; });

  const finish = () => {
    const current = pointer.current;
    pointer.current = null;
    if (!current?.active) return;
    const { resolveDrop: drop, sameItem: same, onCommit: commit, onActiveChange: notify, enabled: allow } = callbacks.current;
    const target = root.current && !current.cancelled ? drop(root.current, current.item, current) : null;
    const accepted = allow && target !== null && !same(current.item, target);
    suppressClick.current = accepted;
    setDrag(null);
    if (accepted) commit(current.item, target);
    notify?.(false);
  };

  const { moveProps } = useMove({
    onMove: () => {
      const current = pointer.current;
      if (!current || current.cancelled || !root.current) return;
      if (!current.active && Math.hypot(current.x - current.start.x, current.y - current.start.y) < 6) return;
      if (!current.active) { current.active = true; callbacks.current.onActiveChange?.(true); }
      setDrag({ item: current.item, target: callbacks.current.resolveDrop(root.current, current.item, current) });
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
      if (pointer.current?.active) {
        pointer.current.cancelled = true; pointer.current.active = false; callbacks.current.onActiveChange?.(false);
      }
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
      if (pointer.current?.active) callbacks.current.onActiveChange?.(false);
      pointer.current = null; setDrag(null);
    };
  }, []);

  const onPointerDownCapture = (event: ReactPointerEvent<HTMLDivElement>) => {
    suppressClick.current = false;
    if (!enabled || event.button !== 0 || pointer.current || !(event.target instanceof Element) || !root.current) return;
    const touch = event.pointerType === 'touch' || matchMedia('(hover: none), (pointer: coarse)').matches;
    const item = resolveItem(event.target, root.current, touch);
    if (item === null) return;
    pointer.current = {
      id: event.pointerId, item, start: { x: event.clientX, y: event.clientY },
      x: event.clientX, y: event.clientY, active: false, cancelled: false,
    };
    if (capturePointer) event.currentTarget.setPointerCapture?.(event.pointerId);
    moveProps.onPointerDown?.(event);
  };

  const onClickCapture = (event: MouseEvent) => {
    if (!suppressClick.current) return;
    suppressClick.current = false; event.preventDefault(); event.stopPropagation();
  };

  const onLostPointerCaptureCapture = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!capturePointer || event.target !== root.current || pointer.current?.id !== event.pointerId) return;
    if (pointer.current.active) callbacks.current.onActiveChange?.(false);
    pointer.current.active = false; pointer.current.cancelled = true; setDrag(null);
  };

  return {
    root, drag,
    handlers: capturePointer
      ? { onPointerDownCapture, onClickCapture, onLostPointerCaptureCapture }
      : { onPointerDownCapture, onClickCapture },
  };
}

/** Shared check for whether a row drag may start from an element on pointer vs touch. */
export function rowReorderHandle(
  target: Element, root: HTMLElement, handleSelector: string, touch: boolean,
  interactiveSelector = defaultInteractive,
): HTMLElement | null {
  const handle = target.closest<HTMLElement>(handleSelector);
  if (!handle && (touch || target.closest(interactiveSelector))) return null;
  const owner = handle ?? target.closest('tr')?.querySelector<HTMLElement>(handleSelector) ?? null;
  return owner && root.contains(owner) ? owner : null;
}

/** Shared scroll-container hit boundary check for grouped row drops. */
export function insideScrollBounds(root: HTMLElement, point: Point): boolean {
  const area = root.querySelector('.table-scroll')?.getBoundingClientRect();
  return Boolean(area && point.x >= Math.max(0, area.left) && point.x <= Math.min(innerWidth, area.right)
    && point.y >= Math.max(0, area.top) && point.y <= Math.min(innerHeight, area.bottom));
}
