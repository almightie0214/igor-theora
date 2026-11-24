import { useEffect, useMemo, useRef, useSyncExternalStore } from 'react';
import { RoundReader, useConsoleData, useDataSelector } from '../../../data';
import type { ApiClient, ConsoleStore } from '../../../data';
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
    const wanted = JSON.parse(serialized) as typeof demands;
    const before = observed.current?.store === store ? observed.current.demands : new Map<string, HeadDemand>();
    observed.current = { store, demands: new Map(wanted.map(item => [item.project, item])) };
    wanted.forEach(item => {
      const previous = before.get(item.project);
      if (!item.read) return;
      // An already-open sibling is not a new demand or an explicit retry.
      const changed = !previous || previous.rev !== item.rev || !previous.read || item.open && !previous.open;
      if (!changed && store.finished.get(item.project).error) return;
      void store.finished.load(item.project);
    });
  }, [store, serialized, visible]);
  const snapshot = useMemo(() => new HeadSnapshot(store, (JSON.parse(serialized) as HeadDemand[]).map(item => item.project)), [store, serialized]);
  return useSyncExternalStore(store.finished.subscribe, snapshot.read, snapshot.read);
}

export type TaskRead = { revision: string; rows?: readonly BoardTask[]; error?: string; loading: boolean; at?: string };
export type TaskDemand = { goal: BoardGoal; revision: string };
type Slot = { reader: RoundReader<readonly BoardTask[]>; revision: string; goal: BoardGoal };

/** Per-Goal RoundReader pool: folding pauses only that Goal while preserving confirmed rows;
 * signal changes finish the running read and run one follow-up. */
class EndedTaskPool {
  private slots = new Map<string, Slot>();
  private listeners = new Set<() => void>();
  private snapshot: Readonly<Record<string, TaskRead>> = {};
  constructor(private api: ApiClient) {}
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  getSnapshot = () => this.snapshot;
  sync(demands: readonly TaskDemand[], visible: boolean) {
    const wanted = new Map(demands.map(demand => [goalKey(demand.goal), demand]));
    this.slots.forEach((slot, key) => {
      if (wanted.has(key)) return;
      slot.reader.sync({ target: key, signal: slot.revision, visible: false, run: signal => this.read(slot.goal, signal) });
    });
    demands.forEach(({ goal, revision }) => {
      const key = goalKey(goal);
      let slot = this.slots.get(key);
      if (!slot) {
        const reader = new RoundReader<readonly BoardTask[]>();
        slot = { reader, revision, goal };
        this.slots.set(key, slot);
        reader.subscribe(this.publish);
      } else {
        slot.revision = revision;
        slot.goal = goal;
      }
      slot.reader.sync({ target: key, signal: revision, visible, run: signal => this.read(slot.goal, signal) });
    });
  }
  pause() { this.slots.forEach(slot => slot.reader.pause()); }
  private async read(goal: BoardGoal, signal: AbortSignal): Promise<readonly BoardTask[]> {
    const data = await this.api.get<{ tasks: readonly BoardTask[] }>(
      `/api/goal-tasks/${encodeURIComponent(goal.id)}`, { project: goal.project, signal });
    return data.tasks.map(task => ({
      ...task, project: goal.project, goal: goal.id,
      goal_seq: goal.seq, goal_title: goal.title, project_name: goal.project_name,
    }));
  }
  private publish = () => {
    const next: Record<string, TaskRead> = {};
    this.slots.forEach(({ reader, revision }, key) => {
      const state = reader.getSnapshot();
      next[key] = {
        revision, rows: state.data, error: state.error?.message, loading: state.running,
        at: state.updatedAt ? new Date(state.updatedAt).toISOString() : undefined,
      };
    });
    this.snapshot = next;
    this.listeners.forEach(listener => listener());
  };
}

/** The board retains completed Task rows across folds, but closed Goals revalidate on source changes. */
export function useEndedTasks(demands: readonly TaskDemand[]) {
  const store = useConsoleData(), visible = useDataSelector(state => state.visible);
  const pool = useMemo(() => new EndedTaskPool(store.api), [store]);
  const serialized = JSON.stringify(demands);
  useEffect(() => {
    pool.sync(visible ? JSON.parse(serialized) as TaskDemand[] : [], visible);
  }, [pool, serialized, visible]);
  useEffect(() => () => pool.pause(), [pool]);
  return useSyncExternalStore(pool.subscribe, pool.getSnapshot, pool.getSnapshot);
}
