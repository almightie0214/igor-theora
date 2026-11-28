import { createContext, useContext, useEffect, useMemo, useRef, useSyncExternalStore } from 'react';
import type { ReactNode } from 'react';
import type { ConsoleEvents } from './events';
import { homeEngine, panelRevision } from './store';
import type { ConsoleState, ConsoleStore } from './store';
import type { LogRef } from './types';

export const ConsoleDataContext = createContext<ConsoleStore | null>(null);
export const ConsoleEventsContext = createContext<ConsoleEvents | null>(null);

/** The boot entry or shell supplies one store/events pair without starting it here. */
export function ConsoleDataProvider({ store, events, children }: {
  store: ConsoleStore; events?: ConsoleEvents; children: ReactNode;
}) {
  return <ConsoleDataContext value={store}>
    <ConsoleEventsContext value={events ?? null}>{children}</ConsoleEventsContext>
  </ConsoleDataContext>;
}
export function useConsoleEvents(): ConsoleEvents | null {
  return useContext(ConsoleEventsContext);
}
export function useConsoleData(): ConsoleStore {
  const store = useContext(ConsoleDataContext);
  if (!store) throw new Error('ConsoleDataProvider is required');
  return store;
}
export function useApi() { return useConsoleData().api; }

export function useDataSelector<T>(select: (state: ConsoleState) => T): T {
  const store = useConsoleData();
  const read = useMemo(() => store.select(select), [store, select]);
  return useSyncExternalStore(store.subscribe, read, read);
}
export function useSource(project: string) { return useDataSelector(state => state.sources[project]); }
export function useHomeEngine() { return useDataSelector(homeEngine); }

/** Only act on this revision while the panel and document are visible. A base always
 * changes it, even when equal rows were shared, to recover missed tables notices. */
export function usePanelRevision(project: string, tables: readonly string[]) {
  return useDataSelector(state => panelRevision(state, project, tables));
}
export function useTaskLog(ref: LogRef, visible = true) {
  const store = useConsoleData();
  const design = Boolean(ref.design);
  const project = ref.project;
  const goal = ref.design ? '' : ref.goal;
  const task = ref.design ? '' : ref.task;
  const run = ref.run;
  useEffect(() => {
    if (!visible) return;
    const next: LogRef = design ? { project, design: true, run: run ?? 0 } : { project, goal, task, run };
    return store.logs.retain(next);
  }, [store, design, project, goal, task, run, visible]);
  const read = () => store.logs.get(ref);
  return useSyncExternalStore(store.logs.subscribe, read, read);
}
export function useFinishedHeads(project: string, summary = false, visible = true) {
  const store = useConsoleData();
  const rev = useDataSelector(state => state.sources[project]?.finished?.rev);
  const goals = useDataSelector(state => state.sources[project]?.finished?.goals ?? 0);
  const documentVisible = useDataSelector(state => state.visible);
  const demandRef = useRef<AbortController | null>(null);
  useEffect(() => {
    if (!visible || !documentVisible) return;
    const demand = new AbortController();
    demandRef.current = demand;
    return () => {
      demand.abort();
      if (demandRef.current === demand) demandRef.current = null;
    };
  }, [store, project, summary, visible, documentVisible]);
  useEffect(() => {
    if (!visible || !documentVisible || !goals) return;
    void store.finished.load(project, summary, demandRef.current?.signal);
  }, [store, project, rev, goals, summary, visible, documentVisible]);
  const read = () => store.finished.get(project, summary);
  return useSyncExternalStore(store.finished.subscribe, read, read);
}
export function useDataErrors() {
  const errors = useApi().errors;
  return useSyncExternalStore(errors.subscribe, errors.getSnapshot, errors.getSnapshot);
}
