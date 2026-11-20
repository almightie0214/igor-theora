import { useRef } from 'react';
import type { DragEvent, KeyboardEvent, PointerEvent } from 'react';
import type { Key } from 'react-aria-components';

const NON_DRAG_CONTROL = 'button, a, input, select, textarea, label, [role="button"], [role="menuitem"]';
const PRIORITY_HANDLE = '[data-priority-handle]';

export type DragStartInput = {
  readonly target: EventTarget | null;
  readonly pointerType?: string;
  readonly button?: number;
  readonly disabled: boolean;
};

/** Lowercase UTF-8 hex keeps per-project MIME types distinct after browser DataTransfer lowercasing. */
export function priorityDragType(project: string): string {
  const bytes = new TextEncoder().encode(project);
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('');
  return `application/x-theora-priority-${hex}`;
}

export function canStartPriorityDrag({ target, pointerType, button, disabled }: DragStartInput): boolean {
  if (disabled) return false;
  const element = target instanceof Element ? target : target instanceof Node ? target.parentElement : null;
  if (!element) return false;
  const onHandle = Boolean(element.closest(PRIORITY_HANDLE));
  if (pointerType === 'touch') return onHandle;
  if (button !== undefined && button !== 0) return false;
  return onHandle || !element.closest(NON_DRAG_CONTROL);
}

export function priorityMoveDelta(
  event: Pick<KeyboardEvent, 'altKey' | 'ctrlKey' | 'metaKey' | 'shiftKey' | 'key'> & { readonly isComposing?: boolean },
): -1 | 1 | null {
  if (!event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.isComposing) return null;
  if (event.key === 'ArrowUp') return -1;
  if (event.key === 'ArrowDown') return 1;
  return null;
}

export function reorderedPriorityIds(
  currentIds: readonly string[],
  keys: ReadonlySet<Key>,
  targetKey: Key,
  dropPosition: 'before' | 'after' | 'on',
): readonly string[] | null {
  if (dropPosition === 'on') return null;
  const moving = currentIds.filter(id => keys.has(id));
  if (!moving.length) return null;
  const remaining = currentIds.filter(id => !keys.has(id));
  const index = remaining.indexOf(String(targetKey));
  if (index < 0) return null;
  const insertAt = dropPosition === 'after' ? index + 1 : index;
  const next = [...remaining.slice(0, insertAt), ...moving, ...remaining.slice(insertAt)];
  return next.every((id, position) => id === currentIds[position]) ? null : next;
}

/** Enforces drag-start eligibility without replacing React Aria's drag/drop lifecycle. */
export function usePriorityDragGate(disabled: boolean) {
  const allowed = useRef<boolean | null>(null);
  return {
    onPointerDownCapture(event: PointerEvent<HTMLElement>) {
      allowed.current = canStartPriorityDrag({
        target: event.target,
        pointerType: event.pointerType,
        button: event.button,
        disabled,
      });
    },
    onPointerEndCapture() {
      allowed.current = null;
    },
    onDragStartCapture(event: DragEvent<HTMLElement>) {
      const eligible = !disabled && (allowed.current ?? canStartPriorityDrag({ target: event.target, disabled }));
      allowed.current = null;
      if (!eligible) {
        event.preventDefault();
        event.stopPropagation();
      }
    },
  };
}
