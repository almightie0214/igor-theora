import { useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import type { RefObject } from 'react';

class Unread {
  private value = 0;
  private listeners = new Set<() => void>();
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  get = () => this.value;
  set(value: number) { if (value === this.value) return; this.value = value; this.listeners.forEach(listener => listener()); }
}
export type FollowOptions = { startAtTop?: boolean };
type Memory = { count: number; content: unknown; top: number; bottom: boolean; unread: number };
const initial = (startAtTop: boolean): Memory => ({ count: 0, content: undefined, top: 0, bottom: !startAtTop, unread: 0 });
const atBottom = (node: HTMLElement) => node.scrollHeight - node.scrollTop - node.clientHeight < 40;
function consumeEntry(node: HTMLElement, entry: { run: number; consumed: boolean }) {
  if (entry.consumed) return false;
  const target = node.querySelector<HTMLElement>(`section[data-run="${entry.run}"]`);
  if (!target) return true;
  target.scrollIntoView?.({ block: 'center' });
  entry.consumed = true;
  return true;
}
function applyFollow(
  node: HTMLElement, before: Memory, count: number, content: unknown, resumed: boolean, startAtTop: boolean,
): Memory {
  if (before.content === content) {
    if (resumed && before.count > 0) {
      node.scrollTop = before.bottom ? node.scrollHeight : before.top;
      return { ...before, top: node.scrollTop };
    }
    return before;
  }
  if (startAtTop && before.count === 0) {
    node.scrollTop = 0;
    return { count, content, top: 0, bottom: count > 0 ? atBottom(node) : false, unread: 0 };
  }
  node.scrollTop = before.bottom ? node.scrollHeight : before.top;
  const added = before.count > 0 ? Math.max(0, count - before.count) : 0;
  return { ...before, count, content, top: node.scrollTop, unread: before.bottom ? 0 : before.unread + added };
}
export function useFollow(
  boxRef: RefObject<HTMLDivElement | null>, mode: string, active: boolean, count: number,
  content: unknown, focusRun: number, options?: FollowOptions,
) {
  const startAtTop = Boolean(options?.startAtTop);
  const [unread] = useState(() => new Unread());
  const memory = useRef(new Map<string, Memory>()), previousMode = useRef(mode);
  const current = useRef<Memory>(initial(startAtTop)), entryRef = useRef({ run: focusRun, consumed: !focusRun });
  const wasActive = useRef(false), activeRef = useRef(active);
  const value = useSyncExternalStore(unread.subscribe, unread.get, unread.get);
  useLayoutEffect(() => {
    activeRef.current = active;
    const node = boxRef.current;
    if (entryRef.current.run !== focusRun) entryRef.current = { run: focusRun, consumed: !focusRun };
    if (!node || !active) { wasActive.current = false; return; }
    const resumed = !wasActive.current;
    wasActive.current = true;
    if (mode !== previousMode.current) {
      memory.current.set(previousMode.current, current.current);
      current.current = memory.current.get(mode) ?? initial(startAtTop);
      previousMode.current = mode; node.scrollTop = current.current.top; unread.set(current.current.unread);
    }
    if (consumeEntry(node, entryRef.current)) {
      current.current = { count, content, top: node.scrollTop, bottom: atBottom(node), unread: 0 };
      unread.set(0);
      return;
    }
    const next = applyFollow(node, current.current, count, content, resumed, startAtTop);
    current.current = next;
    unread.set(next.unread);
  }, [boxRef, mode, active, count, content, unread, focusRun, startAtTop]);
  const capture = () => {
    const node = boxRef.current;
    if (!node || !activeRef.current || (startAtTop && current.current.count === 0)) return;
    const bottom = atBottom(node);
    current.current = { ...current.current, top: node.scrollTop, bottom, unread: bottom ? 0 : current.current.unread };
    if (bottom) unread.set(0);
  };
  const jump = () => {
    if (boxRef.current) boxRef.current.scrollTop = boxRef.current.scrollHeight;
    current.current = { ...current.current, top: boxRef.current?.scrollTop ?? current.current.top, bottom: true, unread: 0 };
    unread.set(0);
  };
  return { unread: value, onScroll: capture, capture, jump };
}
