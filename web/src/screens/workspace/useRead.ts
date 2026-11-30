import { useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import { ApiError, RoundReader, useApi } from '../../data';
import type { ApiClient, RoundState } from '../../data';
import type { ReadQuery, ReadState } from './types';
import { unread } from './types';

type Slot<T> = { reader: RoundReader<T>; stop: () => void };
const queryTarget = (query: ReadQuery) => JSON.stringify([query.key, query.path, query.project ?? '']);

function toReadState<T>(state: RoundState<T>, visible: boolean): ReadState<T> {
  const errorKind = state.error instanceof ApiError ? state.error.kind : undefined;
  if (state.running) {
    return {
      data: state.data,
      phase: state.data === undefined ? 'loading' : 'refreshing',
      ...(state.error ? { error: state.error.message, errorKind } : {}),
      fresh: false,
      confirmed: state.confirmed,
    };
  }
  if (state.error) {
    return { data: state.data, phase: 'error', error: state.error.message, errorKind, fresh: false, confirmed: false };
  }
  if (state.fresh) {
    return visible
      ? { data: state.data, phase: 'ready', fresh: true, confirmed: state.confirmed }
      : { data: state.data, phase: 'stale', fresh: false, confirmed: state.confirmed };
  }
  if (state.data !== undefined) {
    return { data: state.data, phase: 'stale', fresh: false, confirmed: state.confirmed };
  }
  return { phase: 'unread', fresh: false, confirmed: false };
}

/** Multi-target pool built on RoundReader: target changes abort, signal changes coalesce. */
class ReadPool<T> {
  private slots = new Map<string, Slot<T>>();
  private listeners = new Set<() => void>();
  private version = 0;
  constructor(private api: ApiClient, private merge?: (next: T, previous?: T) => T) {}
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  getVersion = () => this.version;
  reader(key: string) { return this.slots.get(key)?.reader; }
  sync(queries: readonly ReadQuery[], visible: boolean) {
    const wanted = new Set(queries.map(query => query.key));
    let removed = false;
    this.slots.forEach((slot, key) => {
      if (wanted.has(key)) return;
      slot.stop(); slot.reader.pause();
      this.slots.delete(key);
      removed = true;
    });
    for (const query of queries) {
      const queryVisible = visible && query.active !== false;
      let slot = this.slots.get(query.key);
      if (!slot) {
        if (!queryVisible) continue;
        const reader = new RoundReader<T>();
        slot = { reader, stop: reader.subscribe(this.notify) };
        this.slots.set(query.key, slot);
      }
      slot.reader.sync({
        target: queryTarget(query),
        signal: query.revision,
        visible: queryVisible,
        run: async (signal, previous) => {
          const data = await this.api.get<T>(query.path, { project: query.project, signal });
          return this.merge ? this.merge(data, previous) : data;
        },
      });
    }
    if (removed) this.notify();
  }
  pause() { this.slots.forEach(slot => slot.reader.pause()); }
  private notify = () => { this.version++; this.listeners.forEach(listener => listener()); };
}

/** Bounded list reads only; target inputs belong in key/path/project and change signals in revision. */
export function useRead<T>(queries: readonly ReadQuery[], visible: boolean, merge?: (next: T, previous?: T) => T): Readonly<Record<string, ReadState<T>>> {
  const api = useApi();
  const pool = useMemo(() => new ReadPool<T>(api, merge), [api, merge]);
  const serialized = JSON.stringify(queries);
  const [empty] = useState(() => unread<T>());
  useEffect(() => {
    pool.sync(JSON.parse(serialized) as ReadQuery[], visible);
  }, [pool, serialized, visible]);
  useEffect(() => () => pool.pause(), [pool]);
  useSyncExternalStore(pool.subscribe, pool.getVersion, pool.getVersion);
  return Object.fromEntries(queries.map(query => {
    const reader = pool.reader(query.key);
    if (!reader) return [query.key, empty];
    return [query.key, toReadState(reader.project(queryTarget(query), query.revision), visible && query.active !== false)];
  }));
}
