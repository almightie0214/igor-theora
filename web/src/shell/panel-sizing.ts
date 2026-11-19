import { useLayoutEffect, useRef, useState } from 'react';
import type { KeyboardEvent, PointerEvent, RefObject } from 'react';
import { readPreference, writePreference } from './environment';

export function panelRange(width: number) {
  return { min: Math.max(35, 420 / width * 100), max: Math.min(75, (width - 480) / width * 100) };
}
export function clampShare(share: number, width: number) {
  if (width < 900) return 100;
  const { min, max } = panelRange(width);
  return Math.min(max, Math.max(min, share));
}
export function usePanelWidth(ref: RefObject<HTMLDivElement | null>) {
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const box = ref.current;
    if (!box) return;
    const measure = () => setWidth(box.getBoundingClientRect().width);
    const observer = new ResizeObserver(measure);
    observer.observe(box); measure();
    return () => observer.disconnect();
  }, [ref]);
  return width;
}

export function usePanelSizing(key: string, width: number) {
  const [preference, setPreference] = useState(() => ({ key, share: savedShare(key) }));
  if (preference.key !== key) setPreference({ key, share: savedShare(key) });
  const share = clampShare(preference.share, width);
  const drag = useRef<{ id: number; x: number; share: number } | null>(null);
  const set = (value: number) => {
    const next = clampShare(value, width);
    setPreference({ key, share: next });
    writePreference(key, String(next));
  };
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const range = panelRange(width);
    const values: Record<string, number> = { ArrowLeft: share + 1, ArrowRight: share - 1, Home: range.min, End: range.max };
    if (!(event.key in values)) return;
    event.preventDefault(); set(values[event.key]);
  };
  const onPointerDown = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return;
    event.preventDefault();
    drag.current = { id: event.pointerId, x: event.clientX, share };
    event.currentTarget.setPointerCapture(event.pointerId);
  };
  const onPointerMove = (event: PointerEvent<HTMLDivElement>) => {
    const start = drag.current;
    if (start?.id === event.pointerId) set(start.share + (start.x - event.clientX) / width * 100);
  };
  const onPointerCancel = () => {
    if (drag.current) set(drag.current.share);
    drag.current = null;
  };
  const finish = () => { drag.current = null; };
  return { share, handle: { onKeyDown, onPointerDown, onPointerMove, onPointerCancel,
    onPointerUp: finish, onLostPointerCapture: finish } };
}
function savedShare(key: string) {
  const share = Number(readPreference(key));
  return Number.isFinite(share) && share >= 35 && share <= 75 ? share : 50;
}
