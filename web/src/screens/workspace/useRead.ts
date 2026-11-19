import { useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import { useApi } from '../../data';
import type { ApiClient } from '../../data';
import type { ReadQuery, ReadState } from './types';
import { unread } from './types';

type Entry<T> = { query: ReadQuery; state: ReadState<T>; request?: AbortController };
const identity = (query: ReadQuery) => JSON.stringify(query);

/** Each transport belongs to one query generation. Hiding also invalidates its result. */
class ReadPool<T> {
  private entries = new Map<string, Entry<T>>();
  private listeners = new Set<() => void>();
  private snapshot: Readonly<Record<string, Entry<T>>> = {};
  constructor(private api: ApiClient, private merge?: (next: T, previous?: T) => T) {}
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  getSnapshot = () => this.snapshot;
  sync(queries: readonly ReadQuery[], visible: boolean) {
    const wanted = new Set(queries.map(query => query.key));
    this.entries.forEach((entry, key) => {
      if (!wanted.has(key)) { entry.request?.abort(); this.entries.delete(key); }
    });
    queries.forEach(query => this.syncQuery(query, visible));
    if (!visible) this.entries.forEach(entry => this.suspend(entry));
    this.publish();
  }
  pause() {
    this.entries.forEach(entry => this.suspend(entry));
    this.publish();
  }
  private suspend(entry: Entry<T>) {
    entry.request?.abort(); entry.request = undefined;
    entry.state = { ...entry.state, phase: 'stale', fresh: false };
  }
  private syncQuery(query: ReadQuery, visible: boolean) {
    const old = this.entries.get(query.key);
    if (!visible) return;
    if (old && identity(old.query) === identity(query) && old.state.phase !== 'stale') return;
    old?.request?.abort();
    const sameTarget = old?.query.path === query.path && old?.query.project === query.project;
    const data = sameTarget ? old?.state.data : undefined;
    const request = new AbortController();
    const entry: Entry<T> = { query, request, state: { data, phase: data === undefined ? 'loading' : 'refreshing', fresh: false } };
    this.entries.set(query.key, entry);
    void this.api.get<T>(query.path, { project: query.project, signal: request.signal }).then(data => {
      if (this.owns(entry, request)) entry.state = { data: this.merge ? this.merge(data, entry.state.data) : data, phase: 'ready', fresh: true };
    }, error => {
      if (this.owns(entry, request)) entry.state = { data, phase: 'error', fresh: false, error: String(error.message) };
    }).finally(() => {
      if (!this.owns(entry, request)) return;
      entry.request = undefined; this.publish();
    });
  }
  private owns(entry: Entry<T>, request: AbortController) {
    return !request.signal.aborted && this.entries.get(entry.query.key) === entry && entry.request === request;
  }
  private publish() { this.snapshot = Object.fromEntries(this.entries); this.listeners.forEach(listener => listener()); }
}

/** Bounded list reads only; callers supply every input affecting freshness in revision. */
export function useRead<T>(queries: readonly ReadQuery[], visible: boolean, merge?: (next: T, previous?: T) => T): Readonly<Record<string, ReadState<T>>> {
  const api = useApi();
  const pool = useMemo(() => new ReadPool<T>(api, merge), [api, merge]);
  // Stabilize query values, not caller array identity.
  const serialized = JSON.stringify(queries);
  const [empty] = useState(() => unread<T>());
  useEffect(() => {
    pool.sync(JSON.parse(serialized) as ReadQuery[], visible);
  }, [pool, serialized, visible]);
  useEffect(() => () => pool.pause(), [pool]);
  const entries = useSyncExternalStore(pool.subscribe, pool.getSnapshot, pool.getSnapshot);
  return Object.fromEntries(queries.map(query => {
    const entry = entries[query.key];
    if (!entry || entry.query.path !== query.path || entry.query.project !== query.project) return [query.key, empty];
    if (!visible || identity(entry.query) !== identity(query)) {
      return [query.key, { ...entry.state, phase: 'stale', fresh: false }];
    }
    return [query.key, entry.state];
  }));
}
