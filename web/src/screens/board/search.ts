import { useEffect, useMemo, useSyncExternalStore } from 'react';
import { ApiError, panelRevision, useConsoleData } from '../../data';
import type { ConsoleState, ConsoleStore } from '../../data';
import type { Project, SearchResult } from './model';

export type BoardSearchState = {
  readonly result: SearchResult | null; readonly loading: boolean;
  readonly error: ApiError | null; readonly at: string;
};
const emptySearch: BoardSearchState = { result: null, loading: false, error: null, at: '' };
const tables = ['tasks', 'goals', 'task_edges', 'runs', 'run_control', 'human_questions', 'task_inputs'] as const;

/** A stopped consumer retains unfinished demand, but never retains publication rights. */
export class BoardSearch {
  private value = emptySearch;
  private listeners = new Set<() => void>();
  private session?: object;
  private request?: AbortController;
  private dirty = true;
  private scheduled = false;
  private observed: readonly unknown[] = [];
  private visible = false;
  constructor(private store: ConsoleStore, readonly query: string, readonly project: string, private sources: readonly string[]) {}
  getSnapshot = () => this.value;
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  start = () => {
    const session = {};
    this.session = session;
    const unsubscribe = this.store.subscribe(this.changed);
    this.changed();
    return () => {
      unsubscribe();
      if (this.session !== session) return;
      this.session = undefined;
      this.cancel();
    };
  };
  refresh = () => { this.dirty = true; this.schedule(); };
  private revision(state: ConsoleState): readonly unknown[] {
    const ids = this.project ? [this.project] : this.sources;
    return [
      ...Object.keys(state.signals).sort().map(id => state.signals[id].tables.projects ?? 0),
      ...ids.flatMap(id => {
        const source = state.sources[id];
        return [source?.tasks, source?.goals, source?.graph_tasks, source?.project, panelRevision(state, id, tables)];
      }),
    ];
  }
  private changed = () => {
    const state = this.store.getSnapshot(), revision = this.revision(state);
    if (revision.length !== this.observed.length || revision.some((value, index) => value !== this.observed[index])) this.dirty = true;
    this.observed = revision;
    if (this.visible && !state.visible) {
      this.dirty = true;
      this.cancel();
    }
    this.visible = state.visible;
    this.schedule();
  };
  private cancel() {
    const request = this.request;
    if (!request) return;
    this.request = undefined;
    this.dirty = true;
    request.abort();
    this.publish({ ...this.value, loading: false });
  }
  private schedule() {
    if (this.scheduled || !this.session || !this.visible || !this.query || !this.dirty || this.request) return;
    this.scheduled = true;
    queueMicrotask(() => {
      this.scheduled = false;
      if (this.session && this.visible && this.dirty && !this.request) void this.read();
    });
  }
  private async read() {
    const request = new AbortController();
    this.request = request;
    this.dirty = false;
    this.publish({ ...this.value, loading: true });
    const path = '/api/project-search?' + new URLSearchParams({ project: this.project, q: this.query });
    try {
      const result = await this.store.api.get<SearchResult>(path, { signal: request.signal });
      if (this.request !== request) return;
      this.publish({ result, loading: true, error: null, at: new Date().toISOString() });
    } catch (failure) {
      if (this.request !== request) return;
      const error = failure as ApiError;
      if (error.kind === 'cancelled') this.dirty = true;
      else {
        this.publish({ ...this.value, error });
        this.store.api.errors.report(error, 'board-search');
      }
    } finally {
      if (this.request === request) {
        this.request = undefined;
        this.publish({ ...this.value, loading: false });
        this.schedule();
      }
    }
  }
  private publish(value: BoardSearchState) { this.value = value; this.listeners.forEach(listener => listener()); }
}

export function useBoardSearch(query: string, project: string, projects: readonly Project[]) {
  const store = useConsoleData();
  const sources = JSON.stringify(projects.filter(item => !item.error).map(item => item.id).sort());
  const search = useMemo(() => new BoardSearch(store, query, project, JSON.parse(sources) as string[]), [store, query, project, sources]);
  useEffect(() => search.start(), [search]);
  const value = useSyncExternalStore(search.subscribe, search.getSnapshot, search.getSnapshot);
  return { ...value, refresh: search.refresh };
}
