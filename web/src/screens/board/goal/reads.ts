import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { useConsoleData, useDataSelector } from '../../../data';
import type { ConsoleStore } from '../../../data';
import type { FinishedHeads } from '../../../data/finished';
import type { BoardGoal, BoardTask } from '../model';
import { goalKey } from '../model';

type HeadDemand = { project: string; rev: string; open: boolean; read: boolean };
/** A cached immutable projection over the independently published finished-head entries. */
class HeadSnapshot {
  private snapshot: Readonly<Record<string, FinishedHeads>> = {};
  constructor(private store: ConsoleStore, private projects: readonly string[]) {}
  read = () => {
    const next = Object.fromEntries(this.projects.map(project => [project, this.store.finished.get(project)]));
    if (Object.keys(next).some(project => next[project] !== this.snapshot[project])) this.snapshot = next;
    return this.snapshot;
  };
}
export function useHeads(demands: readonly HeadDemand[]) {
  const store = useConsoleData(), visible = useDataSelector(state => state.visible);
  const observed = useRef<{ store: ConsoleStore; demands: ReadonlyMap<string, HeadDemand> } | undefined>(undefined);
  const serialized = JSON.stringify(demands);
  useEffect(() => {
    if (!visible) return;
    const controller = new AbortController();
    const wanted = JSON.parse(serialized) as typeof demands;
    const before = observed.current?.store === store ? observed.current.demands : new Map<string, HeadDemand>();
    observed.current = { store, demands: new Map(wanted.map(item => [item.project, item])) };
    wanted.forEach(item => {
      const previous = before.get(item.project);
      if (!item.read) return;
      // An already-open sibling is not a new demand or an explicit retry.
      const changed = !previous || previous.rev !== item.rev || !previous.read || item.open && !previous.open;
      if (!changed && store.finished.get(item.project).error) return;
      void store.finished.load(item.project, false, controller.signal);
    });
    return () => controller.abort();
  }, [store, serialized, visible]);
  const snapshot = useMemo(() => new HeadSnapshot(store, (JSON.parse(serialized) as HeadDemand[]).map(item => item.project)), [store, serialized]);
  return useSyncExternalStore(store.finished.subscribe, snapshot.read, snapshot.read);
}
export type TaskRead = { revision: string; rows?: readonly BoardTask[]; error?: string; loading: boolean; at?: string };
export type TaskDemand = { goal: BoardGoal; revision: string };
/** The board retains completed Task rows across folds, but closed Goals revalidate on source changes. */
export function useEndedTasks(demands: readonly TaskDemand[]) {
  const store = useConsoleData(), visible = useDataSelector(state => state.visible);
  const cache = useRef<Record<string, TaskRead>>({});
  const active = useRef(new Map<string, { revision: string; controller: AbortController }>());
  const required = useRef(new Map<string, string>());
  const [entries, setEntries] = useState<Record<string, TaskRead>>({});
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
