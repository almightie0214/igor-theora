import { useEffect, useMemo, useSyncExternalStore } from 'react';
import { useApi, useDataSelector } from '../../data';
import type { ApiClient } from '../../data';
import { reconcile } from '../../data/merge';
import { panelRevision } from '../../data/store';
import type { JudgeUsage, UsageProviderInfo } from './charts';

export function useUsageHome() {
  return useDataSelector(state => {
    const home = state.sources[state.currentProject];
    return { engine: home?.engine?.state, judge: home?.judge as JudgeUsage | undefined,
      providers: (home?.providers ?? []) as readonly UsageProviderInfo[] };
  });
}

export type UsageRead<T> = { path: string; data?: T; busy: boolean; error?: string };
/** One in-flight read and at most one follow-up per burst. A changed target or
 * visibility boundary revokes ownership even when the transport ignores abort. */
class UsageReader<T> {
  private state: UsageRead<T> = { path: '', busy: false };
  private listeners = new Set<() => void>();
  private request?: AbortController;
  private revision = '';
  private again = false;
  constructor(private api: ApiClient) {}
  subscribe = (fn: () => void) => { this.listeners.add(fn); return () => { this.listeners.delete(fn); }; };
  getSnapshot = () => this.state;
  sync(path: string, revision: string, visible: boolean) {
    if (!visible) { this.pause(); return; }
    const changed = this.state.path !== path;
    if (!changed && this.revision === revision) return;
    this.revision = revision;
    if (!changed && this.request) { this.again = true; return; }
    if (changed) { this.pause(); this.state = { path, busy: false }; }
    this.start(path);
  }
  pause() {
    this.request?.abort(); this.request = undefined; this.again = false; this.revision = '';
  }
  private start(path: string) {
    const request = new AbortController(); this.request = request;
    this.state = { ...this.state, busy: true, error: undefined }; this.publish();
    void this.api.get<T>(path, { signal: request.signal }).then(data => {
      if (request.signal.aborted) return;
      this.state = { path, data: reconcile(this.state.data, data), busy: false };
    }, error => {
      if (!request.signal.aborted) this.state = { ...this.state, busy: false, error: String(error.message) };
    }).finally(() => {
      if (request.signal.aborted) return;
      this.request = undefined;
      if (this.again) { this.again = false; this.start(path); } else this.publish();
    });
  }
  private publish() { this.listeners.forEach(fn => fn()); }
}
export function useUsageRead<T>(path: string, revision: string, visible: boolean): UsageRead<T> {
  const api = useApi(), reader = useMemo(() => new UsageReader<T>(api), [api]);
  useEffect(() => { reader.sync(path, revision, visible); }, [reader, path, revision, visible]);
  useEffect(() => () => reader.pause(), [reader]);
  const result = useSyncExternalStore(reader.subscribe, reader.getSnapshot, reader.getSnapshot);
  return result.path === path ? result : { path, busy: visible };
}
export function useUsageRevision(tables: readonly string[]): string {
  return useDataSelector(state => JSON.stringify(Object.keys(state.signals).sort()
    .filter(project => state.signals[project].base > 0 || tables.some(name => state.signals[project].tables[name] > 0))
    .map(project => [project, panelRevision(state, project, tables)])));
}
