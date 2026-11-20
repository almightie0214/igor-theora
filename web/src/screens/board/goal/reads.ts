import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { useConsoleData, useDataSelector } from '../../../data';
import type { FinishedHeads } from '../../../data/finished';
import type { BoardGoal, BoardTask } from '../model';
import { goalKey } from '../model';

export function useHeads(demands: readonly { project: string; rev: string; open: boolean; read: boolean }[]) {
  const store = useConsoleData(), visible = useDataSelector(state => state.visible);
  const serialized = JSON.stringify(demands);
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    const wanted = JSON.parse(serialized) as typeof demands;
    wanted.filter(item => item.read && (!store.finished.get(item.project).error || item.open))
      .forEach(({ project }) => { void store.finished.load(project, false, controller.signal); });
    return () => controller.abort();
  }, [store, serialized, visible]);
  const read = useMemo(() => {
    const wanted = JSON.parse(serialized) as typeof demands;
    let previous: Readonly<Record<string, FinishedHeads>> = {};
    return () => {
      const next = Object.fromEntries(wanted.map(({ project }) => [project, store.finished.get(project)]));
      if (Object.keys(next).some(project => next[project] !== previous[project])) previous = next;
      return previous;
    };
  }, [store, serialized]);
  return useSyncExternalStore(store.finished.subscribe, read, read);
}
export type TaskRead = { revision: string; rows?: readonly BoardTask[]; error?: string; loading: boolean; at?: string };
export type TaskDemand = { goal: BoardGoal; revision: string };
/** The board retains completed Task rows across folds, but closed Goals revalidate on source changes. */
export function useEndedTasks(demands: readonly TaskDemand[]) {
  const store = useConsoleData(), visible = useDataSelector(state => state.visible);
  const cache = useRef<Record<string, TaskRead>>({});
  const [entries, setEntries] = useState(cache.current);
  const serialized = JSON.stringify(demands);
  useEffect(() => {
    if (!visible) return;
    const controllers: AbortController[] = [];
    const publish = (key: string, value: TaskRead) => {
      cache.current = { ...cache.current, [key]: value }; setEntries(cache.current);
    };
    (JSON.parse(serialized) as TaskDemand[]).forEach(({ goal, revision }) => {
      const key = goalKey(goal), previous = cache.current[key];
      if (previous?.rows && !previous.error && previous.revision === revision && !previous.loading) return;
      const controller = new AbortController(); controllers.push(controller);
      publish(key, { ...previous, revision, loading: true, error: undefined });
      void store.api.get<{ tasks: readonly BoardTask[] }>(`/api/goal-tasks/${encodeURIComponent(goal.id)}`,
        { project: goal.project, signal: controller.signal }).then(data => {
          if (controller.signal.aborted) return;
          const rows = data.tasks.map(task => ({ ...task, project: goal.project, goal: goal.id,
            goal_seq: goal.seq, goal_title: goal.title, project_name: goal.project_name }));
          publish(key, { revision, rows, loading: false, at: new Date().toISOString() });
        }, error => {
          if (!controller.signal.aborted) publish(key, { ...previous, revision, loading: false, error: String(error.message) });
        });
    });
    return () => controllers.forEach(controller => controller.abort());
  }, [store, serialized, visible]);
  return entries;
}
