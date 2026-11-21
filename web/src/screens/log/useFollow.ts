import { useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react';
import type { RefObject } from 'react';

class Unread {
  private value = 0;
  private listeners = new Set<() => void>();
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  get = () => this.value;
  set(value: number) { if (value === this.value) return; this.value = value; this.listeners.forEach(listener => listener()); }
}
type Memory = { count: number; content: unknown; top: number; bottom: boolean; unread: number };
const initial = (): Memory => ({ count: 0, content: undefined, top: 0, bottom: true, unread: 0 });
const atBottom = (node: HTMLElement) => node.scrollHeight - node.scrollTop - node.clientHeight < 40;
function consumeEntry(node: HTMLElement, entry: { run: number; consumed: boolean }) {
  if (entry.consumed) return false;
  const target = node.querySelector<HTMLElement>(`section[data-run="${entry.run}"]`);
  if (!target) return true;
  target.scrollIntoView?.({ block: 'center' });
  entry.consumed = true;
  return true;
}
export function useFollow(boxRef: RefObject<HTMLDivElement | null>, mode: string, active: boolean, count: number, content: unknown, focusRun: number) {
  const [unread] = useState(() => new Unread());
  const memory = useRef(new Map<string, Memory>()), previousMode = useRef(mode);
  const current = useRef<Memory>(initial()), entryRef = useRef({ run: focusRun, consumed: !focusRun });
  const value = useSyncExternalStore(unread.subscribe, unread.get, unread.get);
  useLayoutEffect(() => {
    const node = boxRef.current;
    if (entryRef.current.run !== focusRun) entryRef.current = { run: focusRun, consumed: !focusRun };
    if (!node || !active) return;
    if (mode !== previousMode.current) {
      memory.current.set(previousMode.current, current.current);
      current.current = memory.current.get(mode) ?? initial();
      previousMode.current = mode; node.scrollTop = current.current.top; unread.set(current.current.unread);
    }
    if (consumeEntry(node, entryRef.current)) {
      current.current = { count, content, top: node.scrollTop, bottom: atBottom(node), unread: 0 };
      unread.set(0);
      return;
    }
    const before = current.current;
    if (before.content === content) return;
    if (before.bottom) node.scrollTop = node.scrollHeight;
    const added = before.count > 0 ? Math.max(0, count - before.count) : 0;
    const nextUnread = before.bottom ? 0 : before.unread + added;
    current.current = { ...before, count, content, top: node.scrollTop, unread: nextUnread };
    unread.set(nextUnread);
  }, [boxRef, mode, active, count, content, unread, focusRun]);
  const onScroll = () => {
    const node = boxRef.current;
    if (!node) return;
    const bottom = atBottom(node);
    current.current = { ...current.current, top: node.scrollTop, bottom, unread: bottom ? 0 : current.current.unread };
    if (bottom) unread.set(0);
  };
  const jump = () => {
    if (boxRef.current) boxRef.current.scrollTop = boxRef.current.scrollHeight;
    current.current = { ...current.current, bottom: true, unread: 0 }; unread.set(0);
  };
  return { unread: value, onScroll, jump };
}
