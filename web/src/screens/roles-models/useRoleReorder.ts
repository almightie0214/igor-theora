import { useEffect, useRef, useState } from 'react';
import type { MouseEvent, PointerEvent as ReactPointerEvent } from 'react';
import { useMove } from 'react-aria';
import { useSettings } from '../settings/contract';

type Point = { x: number; y: number };
type Drag = Point & { id: number; name: string; index: number; start: Point; active: boolean; cancelled: boolean };
const interactive = 'button,a,input,textarea,select,label,[role="button"],[contenteditable="true"],.role-effort';
const handles = (root: HTMLElement) => [...root.querySelectorAll<HTMLElement>('[data-role-order]')];
function dropIndex(root: HTMLElement, drag: Drag): number | null {
  const area = root.querySelector('.table-scroll')?.getBoundingClientRect();
  if (!area || drag.x < Math.max(0, area.left) || drag.x > Math.min(innerWidth, area.right)
    || drag.y < Math.max(0, area.top) || drag.y > Math.min(innerHeight, area.bottom)) return null;
  const hit = handles(root).find(handle => {
    if (handle.dataset.roleOrder !== drag.name) return false;
    const rect = handle.closest('tr')!.getBoundingClientRect();
    return drag.x >= rect.left && drag.x <= rect.right && drag.y >= rect.top && drag.y <= rect.bottom;
  });
  return hit ? Number(hit.dataset.index) : null;
}
/** Aria owns gesture listeners; this screen owns row eligibility and the drop boundary. */
export function useRoleReorder(ordered: boolean, move: (name: string, from: number, to: number) => void) {
  const { controller } = useSettings(), root = useRef<HTMLDivElement>(null), pointer = useRef<Drag | null>(null);
  const suppressClick = useRef(false);
  const [preview, setPreview] = useState<{ name: string; from: number; to: number | null } | null>(null);
  const finish = () => {
    const drag = pointer.current; pointer.current = null;
    if (!drag?.active) return;
    const to = root.current && dropIndex(root.current, drag);
    const accepted = !drag.cancelled && ordered && to !== null && to !== undefined && to !== drag.index;
    suppressClick.current = accepted; setPreview(null);
    if (accepted) move(drag.name, drag.index, to);
    controller.setPaused(false);
  };
  const { moveProps } = useMove({
    onMove: () => {
      const drag = pointer.current;
      if (!drag || drag.cancelled || !root.current) return;
      if (!drag.active && Math.hypot(drag.x - drag.start.x, drag.y - drag.start.y) < 6) return;
      drag.active = true; controller.setPaused(true);
      setPreview({ name: drag.name, from: drag.index, to: dropIndex(root.current, drag) });
    },
    onMoveEnd: finish,
  });
  useEffect(() => {
    const position = (event: PointerEvent) => {
      const drag = pointer.current;
      if (drag?.id === event.pointerId) {
        drag.x = event.clientX; drag.y = event.clientY;
        if (event.type === 'pointerup' && !drag.active) pointer.current = null;
      }
    };
    const cancel = () => {
      if (pointer.current?.active) pointer.current.cancelled = true;
      else pointer.current = null;
      controller.setPaused(false); setPreview(null);
    };
    const escape = (event: KeyboardEvent) => { if (event.key === 'Escape') cancel(); };
    window.addEventListener('pointermove', position, true); window.addEventListener('pointerup', position, true);
    window.addEventListener('pointercancel', cancel, true); window.addEventListener('blur', cancel);
    window.addEventListener('keydown', escape, true);
    return () => {
      window.removeEventListener('pointermove', position, true); window.removeEventListener('pointerup', position, true);
      window.removeEventListener('pointercancel', cancel, true); window.removeEventListener('blur', cancel);
      window.removeEventListener('keydown', escape, true);
      if (pointer.current?.active) controller.setPaused(false);
      pointer.current = null;
    };
  }, [controller]);
  const start = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (!ordered || event.button !== 0 || pointer.current || !(event.target instanceof Element)) return;
    const handle = event.target.closest<HTMLElement>('[data-role-order]');
    const touch = event.pointerType === 'touch' || matchMedia('(hover: none), (pointer: coarse)').matches;
    if (!handle && (touch || event.target.closest(interactive))) return;
    const rowHandle = handle ?? event.target.closest('tr')?.querySelector<HTMLElement>('[data-role-order]');
    if (!rowHandle || !root.current?.contains(rowHandle)) return;
    pointer.current = { id: event.pointerId, name: rowHandle.dataset.roleOrder!, index: Number(rowHandle.dataset.index),
      start: { x: event.clientX, y: event.clientY }, x: event.clientX, y: event.clientY, active: false, cancelled: false };
    moveProps.onPointerDown?.(event);
  };
  const click = (event: MouseEvent) => { if (suppressClick.current) { suppressClick.current = false; event.preventDefault(); event.stopPropagation(); } };
  return { root, preview, handlers: { onPointerDownCapture: start, onClickCapture: click } };
}
