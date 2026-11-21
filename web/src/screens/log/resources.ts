import { useEffect, useState, useSyncExternalStore } from 'react';
import { ApiError, useApi } from '../../data';
import type { ApiClient } from '../../data';

export type ReadState<T> = { data?: T; loading: boolean; error?: string; cancelledAt?: string };
const idle = { loading: false };
/** Immutable event bodies and ended ancestors are cached at the surface, not in a
 * global store. Requests are shared and cancelled when their last visible user leaves. */
export class LogResources<T> {
  private entries = new Map<string, ReadState<T>>();
  private requests = new Map<string, { controller: AbortController; users: number }>();
  private listeners = new Set<() => void>();
  private version = 0;
  getVersion = () => this.version;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  get = (key: string): ReadState<T> => this.entries.get(key) ?? idle;
  private publish(key: string, state: ReadState<T>) { this.entries.set(key, state); this.version++; this.listeners.forEach(listener => listener()); }
  retain(api: ApiClient, project: string, path: string, address: string) {
    const key = JSON.stringify([project, path]);
    const current = this.get(key);
    if (current.data !== undefined || current.error || current.cancelledAt === address) return;
    let request = this.requests.get(key);
    if (!request) {
      request = { controller: new AbortController(), users: 0 }; this.requests.set(key, request);
      this.publish(key, { loading: true });
      const options = { project, signal: request.controller.signal };
      const promise = api.get<T>(path, options);
      const owns = () => this.requests.get(key) === request;
      void promise.then(data => {
        if (!owns()) return;
        this.requests.delete(key); this.publish(key, { data, loading: false });
      }, error => {
        if (!owns()) return;
        this.requests.delete(key);
        this.publish(key, error instanceof ApiError && error.kind === 'cancelled'
          ? { loading: false, cancelledAt: address } : { loading: false, error: String(error.message) });
      });
    }
    request.users++;
    return () => {
      if (this.requests.get(key) !== request || --request.users > 0) return;
      this.requests.delete(key); request.controller.abort(); this.publish(key, idle);
    };
  }
  invalidate(key: string) { this.publish(key, idle); }
}
export function useLogResource<T>(cache: LogResources<T>, project: string, path: string, active: boolean, address: string) {
  const api = useApi(), key = JSON.stringify([project, path]);
  const state = useSyncExternalStore(cache.subscribe, () => cache.get(key), () => cache.get(key));
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    if (active) return cache.retain(api, project, path, address);
  }, [cache, api, project, path, address, active, retry, state.cancelledAt]);
  return { ...state, retry: () => { cache.invalidate(key); setRetry(value => value + 1); } };
}
