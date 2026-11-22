import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { resizeWidths } from './widths';
import type { WidthConfig, Widths } from './widths';
import type { Layout } from './useSizing';

type Gesture = { before: Widths; current: Widths; canceled: boolean };
export function useTableResize(config: WidthConfig, values: Widths, layout: Layout, save: (values: Widths) => void) {
  const [working, setWorking] = useState<Widths>();
  const active = useRef<Gesture | undefined>(undefined);
  const suppressed = useRef(false);
  const pointer = useRef<number | undefined>(undefined);
  const canceledPointer = useRef(false);
  const current = useRef({ config, values, layout, save });
  useEffect(() => { current.current = { config, values, layout, save }; });
  const cancel = useCallback(() => {
    if (!active.current) return;
    canceledPointer.current = pointer.current !== undefined;
    active.current.canceled = true;
    active.current.current = active.current.before;
    setWorking(active.current.before);
  }, []);
  useEffect(() => {
    const cancelPointer = (event: PointerEvent) => {
      if (pointer.current === event.pointerId && active.current) {
        cancel();
      }
    };
    const endPointer = (event: PointerEvent) => {
      if (pointer.current !== event.pointerId) return;
      suppressed.current = true;
      pointer.current = undefined;
      canceledPointer.current = false;
    };
    window.addEventListener('pointercancel', cancelPointer, true);
    window.addEventListener('pointerup', endPointer, true);
    window.addEventListener('pointercancel', endPointer, true);
    return () => {
      window.removeEventListener('pointercancel', cancelPointer, true);
      window.removeEventListener('pointerup', endPointer, true);
      window.removeEventListener('pointercancel', endPointer, true);
    };
  }, [cancel]);
  const update = useCallback((key: string, width: number) => {
    const { config: cfg, values: vals, layout: lay } = current.current;
    if (canceledPointer.current) return new Map(Object.entries(vals));
    active.current ??= { before: vals, current: vals, canceled: false };
    const gesture = active.current;
    if (!gesture.canceled) gesture.current = resizeWidths(cfg, gesture.current, key, width, lay.area, lay.heads);
    return new Map(Object.entries(gesture.current));
  }, []);
  const change = useCallback((widths: Map<string | number, string | number>) => {
    const gesture = active.current;
    if (gesture) setWorking(gesture.canceled ? gesture.before : Object.fromEntries(widths) as Widths);
  }, []);
  const commit = useCallback(() => {
    const gesture = active.current;
    if (!gesture) return;
    const changed = Object.keys(gesture.current).some(key => gesture.current[key] !== gesture.before[key]);
    if (!gesture.canceled && changed) current.current.save(gesture.current);
    active.current = undefined;
    setWorking(undefined);
  }, []);
  const beginPointer = useCallback((id: number) => { pointer.current = id; canceledPointer.current = false; }, []);
  const clearClick = useCallback(() => { suppressed.current = false; }, []);
  const consumeClick = useCallback(() => { const result = suppressed.current; suppressed.current = false; return result; }, []);
  const resolved = working ?? values;
  return useMemo(
    () => ({ values: resolved, update, change, commit, cancel, beginPointer, clearClick, consumeClick }),
    [resolved, update, change, commit, cancel, beginPointer, clearClick, consumeClick],
  );
}
export type TableResize = ReturnType<typeof useTableResize>;
