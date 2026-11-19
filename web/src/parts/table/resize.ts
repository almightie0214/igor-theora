import { useCallback, useEffect, useRef, useState } from 'react';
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
  function update(key: string, width: number) {
    if (canceledPointer.current) return new Map(Object.entries(values));
    active.current ??= { before: values, current: values, canceled: false };
    const gesture = active.current;
    if (!gesture.canceled) gesture.current = resizeWidths(config, gesture.current, key, width, layout.area, layout.heads);
    return new Map(Object.entries(gesture.current));
  }
  function change(widths: Map<string | number, string | number>) {
    const gesture = active.current;
    if (gesture) setWorking(gesture.canceled ? gesture.before : Object.fromEntries(widths) as Widths);
  }
  function commit() {
    const gesture = active.current;
    if (!gesture) return;
    const changed = Object.keys(gesture.current).some(key => gesture.current[key] !== gesture.before[key]);
    if (!gesture.canceled && changed) save(gesture.current);
    active.current = undefined;
    setWorking(undefined);
  }
  const beginPointer = (id: number) => { pointer.current = id; canceledPointer.current = false; };
  const clearClick = () => { suppressed.current = false; };
  const consumeClick = () => { const result = suppressed.current; suppressed.current = false; return result; };
  return { values: working ?? values, update, change, commit, cancel, beginPointer, clearClick, consumeClick };
}
export type TableResize = ReturnType<typeof useTableResize>;
