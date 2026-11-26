import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { ApiError, RoundReader, panelRevision, useConsoleData, useDataSelector } from '../../data';
import type { ConsoleState } from '../../data';
import type { Project, SearchResult } from './model';

export type BoardSearchState = {
  readonly result: SearchResult | null; readonly loading: boolean;
  readonly error: ApiError | null; readonly at: string;
};
const tables = ['tasks', 'goals', 'task_edges', 'runs', 'run_control', 'human_questions', 'task_inputs'] as const;

function searchInputs(state: ConsoleState, ids: readonly string[]): readonly unknown[] {
  return [
    ...Object.keys(state.signals).sort().map(id => state.signals[id].tables.projects ?? 0),
    ...ids.flatMap(id => {
      const source = state.sources[id];
      return [source?.tasks, source?.goals, source?.graph_tasks, source?.project, panelRevision(state, id, tables)];
    }),
  ];
}

function createSearchSignal() {
  let observed: readonly unknown[] | undefined;
  let version = 0;
  return (state: ConsoleState, ids: readonly string[]): string => {
    const next = searchInputs(state, ids);
    if (!observed || next.length !== observed.length || next.some((value, index) => value !== observed![index])) {
      observed = next;
      version++;
    }
    return String(version);
  };
}

export function useBoardSearch(query: string, project: string, projects: readonly Project[], detailAddress = '') {
  const store = useConsoleData();
  const visible = useDataSelector(useCallback(state => (query ? state.visible : false), [query]));
  const sources = JSON.stringify(projects.filter(item => !item.error).map(item => item.id).sort());
  const ids = useMemo(() => (project ? [project] : JSON.parse(sources) as string[]), [project, sources]);
  const [selectSignal] = useState(createSearchSignal);
  const signal = useDataSelector(useCallback(state => (query ? selectSignal(state, ids) : ''), [query, selectSignal, ids]));
  const [refreshToken, setRefreshToken] = useState(0);
  const target = query ? JSON.stringify([query, project, sources]) : '';
  const path = '/api/project-search?' + new URLSearchParams({ project, q: query });
  const [reader] = useState(() => new RoundReader<SearchResult>());
  const lastAddress = useRef(detailAddress);

  useSyncExternalStore(reader.subscribe, reader.getSnapshot, reader.getSnapshot);
  useEffect(() => {
    // Opening or closing a Task beside an in-flight same-query search replaces that read.
    if (lastAddress.current !== detailAddress) {
      lastAddress.current = detailAddress;
      if (reader.getSnapshot().running) reader.pause();
    }
    reader.sync({
      target,
      signal,
      visible,
      refresh: refreshToken,
      run: async abort => {
        try {
          return await store.api.get<SearchResult>(path, { signal: abort });
        } catch (failure) {
          if (!abort.aborted && failure instanceof ApiError && failure.kind !== 'cancelled') {
            store.api.errors.report(failure, 'board-search');
          }
          throw failure;
        }
      },
    });
  }, [reader, target, signal, visible, refreshToken, store, path, detailAddress]);
  useEffect(() => () => reader.pause(), [reader]);

  const state = reader.project(target, signal, refreshToken);
  const refresh = useCallback(() => setRefreshToken(count => count + 1), []);
  return {
    result: state.data ?? null,
    loading: state.running,
    error: state.error instanceof ApiError ? state.error : null,
    at: state.updatedAt ? new Date(state.updatedAt).toISOString() : '',
    refresh,
  };
}
