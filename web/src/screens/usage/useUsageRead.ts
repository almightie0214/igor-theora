import { useApi, useDataSelector, useRoundRead } from '../../data';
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

export function useUsageRead<T>(path: string, revision: string, visible: boolean): UsageRead<T> {
  const api = useApi();
  const state = useRoundRead<T>({
    target: path,
    signal: revision,
    visible,
    run: async (signal, previous) => reconcile(previous, await api.get<T>(path, { signal })),
  });
  return { path, data: state.data, busy: state.running, error: state.error?.message };
}

export function useUsageRevision(tables: readonly string[]): string {
  return useDataSelector(state => JSON.stringify(Object.keys(state.signals).sort()
    .filter(project => state.signals[project].base > 0 || tables.some(name => state.signals[project].tables[name] > 0))
    .map(project => [project, panelRevision(state, project, tables)])));
}
