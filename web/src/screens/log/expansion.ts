import { useSyncExternalStore } from 'react';

export class LogExpansion {
  private values = new Map<string, boolean>();
  private listeners = new Set<() => void>();
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  get = (key: string, fallback: boolean) => this.values.get(key) ?? fallback;
  toggle(key: string, fallback: boolean) {
    this.values.set(key, !this.get(key, fallback)); this.listeners.forEach(listener => listener());
  }
}
export function useExpansion(store: LogExpansion, key: string, fallback = false) {
  const read = () => store.get(key, fallback);
  return [useSyncExternalStore(store.subscribe, read, read), () => store.toggle(key, fallback)] as const;
}
