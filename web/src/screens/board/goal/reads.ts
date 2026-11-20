import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { useConsoleData, useDataSelector } from '../../../data';
import type { FinishedHeads } from '../../../data/finished';
import type { BoardGoal, BoardTask } from '../model';
import { goalKey } from '../model';

type HeadDemand = { project: string; rev: string; open: boolean; read: boolean };
export function useHeads(demands: readonly HeadDemand[]) {
  const store = useConsoleData(), visible = useDataSelector(state => state.visible);
  const observed = useMemo(() => new Map<string, HeadDemand>(), [store]);
  const serialized = JSON.stringify(demands);
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    const wanted = JSON.parse(serialized) as typeof demands;
    const before = new Map(observed); observed.clear();
    wanted.forEach(item => {
      const previous = before.get(item.project); observed.set(item.project, item);
      if (!item.read) return;
      // An already-open sibling is not a new demand or an explicit retry.
      const changed = !previous || previous.rev !== item.rev || !previous.read || item.open && !previous.open;
      if (!changed && store.finished.get(item.project).error) return;
      void store.finished.load(item.project, false, controller.signal);
    });
    return () => controller.abort();
  }, [store, serialized, visible, observed]);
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
  const active = useRef(new Map<string, { revision: string; controller: AbortController }>());
  const required = useRef(new Map<string, string>());
  const [entries, setEntries] = useState(cache.current);
  const serialized = JSON.stringify(demands);
  useEffect(() => {
    const requests = active.current;
    return () => {
      requests.forEach(request => request.controller.abort()); requests.clear(); required.current.clear();
    };
  }, [store]);
  // Membership changes reconcile individual keys; only leaving the view cancels every request.
  useEffect(() => {
    const demands = visible ? JSON.parse(serialized) as TaskDemand[] : [];
    const next = new Map(demands.map(({ goal, revision }) => [goalKey(goal), revision]));
    active.current.forEach((request, key) => {
      if (next.get(key) === request.revision) return;
      request.controller.abort(); active.current.delete(key);
    });
    const previousDemand = required.current; required.current = next;
    const publish = (key: string, value: TaskRead) => {
      cache.current = { ...cache.current, [key]: value }; setEntries(cache.current);
    };
    demands.forEach(({ goal, revision }) => {
      const key = goalKey(goal), previous = cache.current[key];
      if (active.current.has(key)) return;
      if (previous?.revision === revision && !previous.loading) {
        if (previous.rows && !previous.error || previous.error && previousDemand.get(key) === revision) return;
      }
      const controller = new AbortController(); active.current.set(key, { revision, controller });
      publish(key, { ...previous, revision, loading: true, error: undefined });
      void store.api.get<{ tasks: readonly BoardTask[] }>(`/api/goal-tasks/${encodeURIComponent(goal.id)}`,
        { project: goal.project, signal: controller.signal }).then(data => {
          if (controller.signal.aborted) return;
          const rows = data.tasks.map(task => ({ ...task, project: goal.project, goal: goal.id,
            goal_seq: goal.seq, goal_title: goal.title, project_name: goal.project_name }));
          active.current.delete(key);
          publish(key, { revision, rows, loading: false, at: new Date().toISOString() });
        }, error => {
          if (controller.signal.aborted) return;
          active.current.delete(key);
          publish(key, { ...previous, revision, loading: false, error: String(error.message) });
        });
    });
  }, [store, serialized, visible]);
  return entries;
}
