import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { Dispatch, KeyboardEvent as ReactKeyboardEvent, PointerEvent as ReactPointerEvent, RefObject, SetStateAction } from 'react';
import { moveOrder, moveOrderWithinVisible } from './viewOrder';

const DRAG_THRESHOLD_PX = 5;
const HORIZONTAL_MARGIN_PX = 48;

export type DropPosition = 'before' | 'after';

export type DragState = {
  readonly groupId: string;
  readonly fromKey: string;
  readonly overKey: string | null;
  readonly position: DropPosition | null;
};

type ActiveDrag = {
  readonly groupId: string;
  readonly fromKey: string;
  readonly allKeys: readonly string[];
  readonly onCommit: (next: string[]) => void;
  readonly pointerId: number;
  readonly startX: number;
  readonly startY: number;
  readonly captureTarget: HTMLElement;
  started: boolean;
  overKey: string | null;
  position: DropPosition | null;
};

type PendingFocus = {
  readonly groupId: string;
  readonly itemKey: string;
  readonly onHandle: boolean;
};

export type DragStartEligibility = {
  readonly touchLayout: boolean;
  readonly pointerType: string;
  readonly button: number;
  readonly onHandle: boolean;
};

export function canStartWorkspaceDrag({
  touchLayout,
  pointerType,
  button,
  onHandle,
}: DragStartEligibility): boolean {
  if (pointerType === 'mouse' && button !== 0) return false;
  if (touchLayout || pointerType === 'touch') return onHandle;
  return true;
}

export function reorderMoveDelta(
  event: Pick<ReactKeyboardEvent, 'altKey' | 'ctrlKey' | 'metaKey' | 'shiftKey' | 'key'> & { readonly isComposing?: boolean },
): -1 | 1 | null {
  if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.isComposing) return null;
  if (event.key === 'ArrowUp') return -1;
  if (event.key === 'ArrowDown') return 1;
  return null;
}

type MeasuredBox = { readonly key: string; readonly index: number; readonly rect: DOMRect };

function measureGroupBoxes(root: HTMLElement, groupId: string): MeasuredBox[] {
  const boxes: MeasuredBox[] = [];
  let index = 0;
  for (const node of root.querySelectorAll<HTMLElement>('[data-reorder-box]')) {
    if (node.dataset.reorderBox !== groupId) continue;
    const rectNode = node.closest<HTMLElement>('tr[data-key], .astryx-side-nav-item') ?? node;
    const rect = rectNode.getBoundingClientRect();
    boxes.push({ key: node.dataset.reorderItem ?? '', index, rect });
    index++;
  }
  return boxes;
}

function dropTargetFor(
  fromIndex: number,
  fromKey: string,
  target: MeasuredBox | undefined,
): { key: string; position: DropPosition } | null {
  if (!target || !target.key || target.key === fromKey) return null;
  return { key: target.key, position: fromIndex < target.index ? 'after' : 'before' };
}

function insideEnvelope(boxes: readonly MeasuredBox[], clientX: number, clientY: number): boolean {
  let minTop = Infinity;
  let maxBottom = -Infinity;
  let minLeft = Infinity;
  let maxRight = -Infinity;
  for (const { rect } of boxes) {
    minTop = Math.min(minTop, rect.top);
    maxBottom = Math.max(maxBottom, rect.bottom);
    minLeft = Math.min(minLeft, rect.left);
    maxRight = Math.max(maxRight, rect.right);
  }
  return clientX >= minLeft - HORIZONTAL_MARGIN_PX
    && clientX <= maxRight + HORIZONTAL_MARGIN_PX
    && clientY >= minTop
    && clientY <= maxBottom;
}

function findDropTarget(
  root: HTMLElement | null,
  groupId: string,
  fromKey: string,
  clientX: number,
  clientY: number,
): { key: string; position: DropPosition } | null {
  if (!root) return null;
  const boxes = measureGroupBoxes(root, groupId).filter(({ rect }) => rect.width > 0 || rect.height > 0);
  if (boxes.length < 2) return null;
  const fromBox = boxes.find(entry => entry.key === fromKey);
  if (!fromBox) return null;

  const direct = boxes.find(({ rect }) => (
    clientX >= rect.left - HORIZONTAL_MARGIN_PX
    && clientX <= rect.right + HORIZONTAL_MARGIN_PX
    && clientY >= rect.top
    && clientY <= rect.bottom
  ));
  if (direct) return dropTargetFor(fromBox.index, fromKey, direct);
  if (!insideEnvelope(boxes, clientX, clientY)) return null;

  let closest: MeasuredBox | undefined;
  let closestDist = Infinity;
  for (const entry of boxes) {
    const dist = Math.abs(clientY - (entry.rect.top + entry.rect.bottom) / 2);
    if (dist < closestDist) {
      closestDist = dist;
      closest = entry;
    }
  }
  return dropTargetFor(fromBox.index, fromKey, closest);
}

function restoreReorderFocus(root: HTMLElement | null, pending: PendingFocus) {
  if (!root) return;
  let target: HTMLElement | null = null;
  if (pending.onHandle) {
    target = [...root.querySelectorAll<HTMLElement>('[data-reorder-handle-box]')]
      .find(node => node.dataset.reorderHandleBox === pending.groupId && node.dataset.reorderHandleItem === pending.itemKey)
      ?? null;
  }
  if (!target) {
    const box = [...root.querySelectorAll<HTMLElement>('[data-reorder-box]')]
      .find(node => node.dataset.reorderBox === pending.groupId && node.dataset.reorderItem === pending.itemKey);
    if (!box) return;
    if (pending.onHandle) {
      target = box.querySelector<HTMLElement>('[data-reorder-handle]');
    } else {
      target = box.closest<HTMLElement>('tr[data-key]')
        ?? (box.matches('a[href], button:not([data-reorder-handle])')
          ? box
          : box.querySelector<HTMLElement>('a[href], button:not([data-reorder-handle])'));
    }
  }
  if (target && document.activeElement !== target) {
    target.focus({ preventScroll: true });
  }
}

function sameDragState(prev: DragState | null, next: DragState): boolean {
  return Boolean(
    prev
    && prev.groupId === next.groupId
    && prev.fromKey === next.fromKey
    && prev.overKey === next.overKey
    && prev.position === next.position,
  );
}

function useReorderListeners({
  rootRef,
  activeRef,
  suppressPressRef,
  clearSuppressTimer,
  stopSession,
  setDrag,
}: {
  rootRef: RefObject<HTMLElement | null>;
  activeRef: RefObject<ActiveDrag | null>;
  suppressPressRef: RefObject<boolean>;
  clearSuppressTimer: () => void;
  stopSession: (commit: boolean) => void;
  setDrag: Dispatch<SetStateAction<DragState | null>>;
}) {
  useEffect(() => {
    const onMove = (event: PointerEvent) => {
      const session = activeRef.current;
      if (!session || event.pointerId !== session.pointerId) return;
      if (!session.started) {
        if (Math.hypot(event.clientX - session.startX, event.clientY - session.startY) < DRAG_THRESHOLD_PX) return;
        session.started = true;
        suppressPressRef.current = true;
        window.getSelection()?.removeAllRanges();
        try { session.captureTarget.setPointerCapture?.(session.pointerId); } catch { /* Ignore capture failures. */ }
      }
      const target = findDropTarget(rootRef.current, session.groupId, session.fromKey, event.clientX, event.clientY);
      session.overKey = target?.key ?? null;
      session.position = target?.position ?? null;
      const next: DragState = {
        groupId: session.groupId,
        fromKey: session.fromKey,
        overKey: session.overKey,
        position: session.position,
      };
      setDrag(prev => (sameDragState(prev, next) ? prev : next));
    };
    const onUp = (event: PointerEvent) => {
      if (activeRef.current?.pointerId === event.pointerId) stopSession(true);
    };
    const onCancel = (event: PointerEvent) => {
      if (activeRef.current?.pointerId === event.pointerId) stopSession(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && activeRef.current) {
        event.preventDefault();
        stopSession(false);
      }
    };
    const onClickCapture = (event: MouseEvent) => {
      if (!suppressPressRef.current) return;
      event.preventDefault();
      event.stopPropagation();
      suppressPressRef.current = false;
      clearSuppressTimer();
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    window.addEventListener('pointercancel', onCancel);
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('click', onClickCapture, true);
    return () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      window.removeEventListener('pointercancel', onCancel);
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('click', onClickCapture, true);
      clearSuppressTimer();
    };
  }, [rootRef, activeRef, suppressPressRef, clearSuppressTimer, stopSession, setDrag]);
}

export type ReorderRowSpec = {
  readonly groupId: string;
  readonly itemKey: string;
  readonly visibleKeys: readonly string[];
  readonly allKeys: readonly string[];
  readonly onCommit: (next: string[]) => void;
};

export function reorderSpecKey(groupId: string, itemKey: string): string {
  return `${groupId}\0${itemKey}`;
}

export function lookupReorderSpec(
  target: EventTarget | null,
  specs: ReadonlyMap<string, ReorderRowSpec>,
): ReorderRowSpec | undefined {
  const element = target instanceof Element ? target : null;
  if (!element) return undefined;
  const handle = element.closest<HTMLElement>('[data-reorder-handle-box]');
  if (handle) {
    const { reorderHandleBox: box, reorderHandleItem: item } = handle.dataset;
    return box && item ? specs.get(reorderSpecKey(box, item)) : undefined;
  }
  const primary = element.closest<HTMLElement>('[data-reorder-box]');
  if (!primary) return undefined;
  const { reorderBox: box, reorderItem: item } = primary.dataset;
  return box && item ? specs.get(reorderSpecKey(box, item)) : undefined;
}

export function useWorkspaceReorder(rootRef: RefObject<HTMLElement | null>, touchLayout: boolean) {
  const [drag, setDrag] = useState<DragState | null>(null);
  const activeRef = useRef<ActiveDrag | null>(null);
  const suppressPressRef = useRef(false);
  const suppressTimerRef = useRef<number | null>(null);
  const pendingFocusRef = useRef<PendingFocus | null>(null);
  const [focusTick, setFocusTick] = useState(0);

  const clearSuppressTimer = useCallback(() => {
    if (suppressTimerRef.current === null) return;
    window.clearTimeout(suppressTimerRef.current);
    suppressTimerRef.current = null;
  }, []);

  const stopSession = useCallback((commit: boolean) => {
    const session = activeRef.current;
    if (!session) return;
    activeRef.current = null;
    try {
      if (session.captureTarget.hasPointerCapture?.(session.pointerId)) {
        session.captureTarget.releasePointerCapture(session.pointerId);
      }
    } catch { /* Pointer capture may not be active in synthetic environments. */ }
    setDrag(null);
    if (!session.started) return;
    suppressPressRef.current = true;
    clearSuppressTimer();
    suppressTimerRef.current = window.setTimeout(() => {
      suppressPressRef.current = false;
      suppressTimerRef.current = null;
    }, 0);
    if (commit && session.overKey) {
      const next = moveOrder(session.allKeys, session.fromKey, session.overKey, session.position ?? undefined);
      if (next) session.onCommit(next);
    }
  }, [clearSuppressTimer]);

  useReorderListeners({ rootRef, activeRef, suppressPressRef, clearSuppressTimer, stopSession, setDrag });

  useLayoutEffect(() => {
    const pending = pendingFocusRef.current;
    if (!pending) return;
    pendingFocusRef.current = null;
    restoreReorderFocus(rootRef.current, pending);
  }, [rootRef, focusTick]);

  const consumeDragged = useCallback(() => {
    if (!suppressPressRef.current) return false;
    suppressPressRef.current = false;
    clearSuppressTimer();
    return true;
  }, [clearSuppressTimer]);

  const beginPointer = useCallback((event: ReactPointerEvent<HTMLElement>, spec: ReorderRowSpec) => {
    if (spec.visibleKeys.length < 2) return;
    const targetEl = event.target instanceof Element ? event.target : null;
    const onHandle = Boolean(targetEl?.closest('[data-reorder-handle]'));
    if (!canStartWorkspaceDrag({
      touchLayout, pointerType: event.pointerType || 'mouse', button: event.button, onHandle,
    })) {
      return;
    }
    suppressPressRef.current = false;
    clearSuppressTimer();
    if (onHandle) {
      event.preventDefault();
      try { event.currentTarget.setPointerCapture?.(event.pointerId); } catch { /* Ignore capture failures. */ }
    }
    activeRef.current = {
      groupId: spec.groupId,
      fromKey: spec.itemKey,
      allKeys: spec.allKeys,
      onCommit: spec.onCommit,
      pointerId: event.pointerId,
      startX: event.clientX,
      startY: event.clientY,
      captureTarget: event.currentTarget,
      started: false,
      overKey: null,
      position: null,
    };
  }, [touchLayout, clearSuppressTimer]);

  const handleKeyDown = useCallback((event: ReactKeyboardEvent<HTMLElement>, spec: ReorderRowSpec) => {
    const delta = reorderMoveDelta({
      altKey: event.altKey, ctrlKey: event.ctrlKey, metaKey: event.metaKey,
      shiftKey: event.shiftKey, key: event.key, isComposing: event.nativeEvent.isComposing,
    });
    if (delta === null) return;
    event.preventDefault();
    event.stopPropagation();
    const next = moveOrderWithinVisible(spec.allKeys, spec.visibleKeys, spec.itemKey, delta);
    if (!next) return;
    const targetEl = event.target instanceof Element ? event.target : null;
    pendingFocusRef.current = {
      groupId: spec.groupId,
      itemKey: spec.itemKey,
      onHandle: Boolean(targetEl?.closest('[data-reorder-handle]')),
    };
    spec.onCommit(next);
    setFocusTick(tick => tick + 1);
  }, []);

  return { drag, touchLayout, consumeDragged, beginPointer, handleKeyDown };
}
