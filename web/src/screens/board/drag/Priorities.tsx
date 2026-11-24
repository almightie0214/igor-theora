import { useCallback, useMemo, useState, useSyncExternalStore } from 'react';
import { t } from '../../../app/language';
import { useConsoleData } from '../../../data';
import type { ConsoleState, ConsoleStore, Row, SourceSnapshot } from '../../../data';
import { readPreference, writePreference } from '../../../shell/environment';
import type { ExecutionController } from '../../detail/execution';
import { useActiveSelector, useExecution, useViewActive } from '../../detail/ExecutionControls';
import type { CommandResult, ExecutionControl } from '../../detail/types';
import type { BoardGoal, Project } from '../model';

export type PriorityGoal = BoardGoal & { readonly priority?: number; readonly closed?: boolean };
export type PriorityRef = { readonly project: string; readonly id: string };
export type PriorityGroup = {
  readonly project: Project;
  readonly items: readonly PriorityGoal[];
  readonly busy: boolean;
  readonly unconfirmed: boolean;
  readonly error: string;
  readonly available: boolean;
};
export type PriorityState = {
  readonly groups: readonly PriorityGroup[];
  readonly panelOpen: boolean;
  readonly setPanelOpen: (open: boolean) => void;
  readonly togglePanel: () => void;
  readonly groupOf: (project: string) => PriorityGroup;
  readonly itemsOf: (project: string) => readonly PriorityGoal[];
  readonly rankOf: (project: string, goalId: string) => number;
  readonly toggle: (project: string, goalId: string) => Promise<CommandResult>;
  readonly remove: (project: string, goalId: string) => Promise<CommandResult>;
  readonly move: (project: string, goalId: string, delta: -1 | 1) => Promise<CommandResult>;
  readonly reorder: (project: string, nextOrder: readonly (string | PriorityRef)[]) => Promise<CommandResult>;
};

type SourceSlice = {
  readonly goals?: readonly Row[] | null;
  readonly execution?: SourceSnapshot['execution'];
  readonly name?: unknown;
};
type PendingPriority = { readonly ids: readonly string[]; readonly reply: number | null };

const PANEL_PREFERENCE = 'priorityPanel';
const notSent = (): CommandResult => ({ sent: false, accepted: null, generation: null, error: null });
const generationOf = (value: unknown): number | null => Number.isSafeInteger(value) ? value as number : null;
const priorityNumber = (value: unknown): number => {
  const rank = Number(value);
  return Number.isFinite(rank) && rank > 0 ? rank : 0;
};
const sourceGeneration = (source?: Pick<SourceSnapshot, 'execution'>) => generationOf(source?.execution?.generation);
const sourceAvailable = (source?: Pick<SourceSnapshot, 'execution'>) => Boolean(source?.execution?.available);
const sameIds = (a: readonly string[], b: readonly string[]) => a.length === b.length && a.every((id, index) => id === b[index]);

export function priorityEligible(goal: Pick<PriorityGoal, 'id' | 'status' | 'closed'>): boolean {
  return Boolean(goal.id) && goal.status !== 'done' && goal.status !== 'closed'
    && !goal.closed && !goal.id.startsWith('theora-');
}

export function eligiblePriorityItems(
  goals: readonly PriorityGoal[],
  project: string,
  pendingIds?: readonly string[] | null,
): readonly PriorityGoal[] {
  const eligible = new Map<string, PriorityGoal>();
  for (const goal of goals) {
    if (goal.project === project && priorityEligible(goal) && !eligible.has(goal.id)) eligible.set(goal.id, goal);
  }
  if (pendingIds != null) {
    const items: PriorityGoal[] = [], seen = new Set<string>();
    for (const id of pendingIds) {
      if (seen.has(id)) continue;
      seen.add(id);
      const goal = eligible.get(id);
      if (goal) items.push(goal);
    }
    return items;
  }
  return [...eligible.values()]
    .filter(goal => priorityNumber(goal.priority) > 0)
    .sort((a, b) => priorityNumber(a.priority) - priorityNumber(b.priority));
}

export function priorityRank(items: readonly PriorityRef[], project: string, goalId: string): number {
  const index = items.findIndex(item => item.project === project && item.id === goalId);
  return index >= 0 ? index + 1 : 0;
}

export function togglePriorityOrder(
  goals: readonly PriorityGoal[],
  project: string,
  currentIds: readonly string[],
  goalId: string,
): readonly string[] | null {
  const goal = goals.find(item => item.project === project && item.id === goalId);
  if (!goal || !priorityEligible(goal)) return null;
  return currentIds.includes(goalId) ? currentIds.filter(id => id !== goalId) : [...currentIds, goalId];
}

export function removePriorityOrder(
  goals: readonly PriorityGoal[],
  project: string,
  currentIds: readonly string[],
  goalId: string,
): readonly string[] | null {
  const goal = goals.find(item => item.project === project && item.id === goalId);
  if (!goal || !priorityEligible(goal) || !currentIds.includes(goalId)) return null;
  return currentIds.filter(id => id !== goalId);
}

export function movePriorityOrder(currentIds: readonly string[], goalId: string, delta: -1 | 1): readonly string[] | null {
  const index = currentIds.indexOf(goalId), target = index + delta;
  if (index < 0 || target < 0 || target >= currentIds.length) return null;
  const next = [...currentIds];
  [next[index], next[target]] = [next[target], next[index]];
  return next;
}

export function reorderPriorityOrder(
  goals: readonly PriorityGoal[],
  project: string,
  currentIds: readonly string[],
  nextOrder: readonly (string | PriorityRef)[],
): readonly string[] | null {
  if (nextOrder.length !== currentIds.length) return null;
  const eligible = new Set(goals.filter(goal => goal.project === project && priorityEligible(goal)).map(goal => goal.id));
  const current = new Set(currentIds), seen = new Set<string>(), ids: string[] = [];
  for (const entry of nextOrder) {
    if (typeof entry !== 'string' && entry.project !== project) return null;
    const id = typeof entry === 'string' ? entry : entry.id;
    if (!id || seen.has(id) || !current.has(id) || !eligible.has(id)) return null;
    seen.add(id); ids.push(id);
  }
  return sameIds(currentIds, ids) ? null : ids;
}

function normalizeGoals(snapshot: SourceSlice | undefined, project: string, projectName?: string): readonly PriorityGoal[] {
  const name = projectName ?? String(snapshot?.name ?? project);
  return (snapshot?.goals ?? []).map(goal => ({
    ...goal, project, project_name: name, status: String(goal.status ?? ''), execution: snapshot?.execution,
  }));
}

/** One priority state owner per ConsoleStore/ExecutionController pair so state survives
 * all-project and single-project consumer swaps without leaking across stores. */
class PriorityOwner {
  private pending = new Map<string, PendingPriority>();
  private errors = new Map<string, string>();
  private listeners = new Set<() => void>();
  private unwatchStore: (() => void) | null = null;
  private panelOpen = readPreference(PANEL_PREFERENCE) === 'on';
  private revision = 0;

  constructor(private store: ConsoleStore, private execution: ExecutionController) {}

  getSnapshot = () => this.revision;
  isPanelOpen = () => this.panelOpen;
  errorOf = (project: string) => this.errors.get(project) ?? '';

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    this.syncWatch();
    return () => {
      this.listeners.delete(listener);
      this.syncWatch();
    };
  };

  setPanelOpen = (open: boolean) => {
    if (open === this.panelOpen) return;
    this.panelOpen = open;
    writePreference(PANEL_PREFERENCE, open ? 'on' : 'off');
    this.publish();
  };

  togglePanel = () => { this.setPanelOpen(!this.panelOpen); };

  pendingIds(project: string, snapshot?: Pick<SourceSnapshot, 'execution'>): readonly string[] | null {
    const entry = this.pending.get(project);
    if (!entry) return null;
    if (entry.reply === null) return entry.ids;
    const observed = sourceGeneration(snapshot);
    return observed !== null && observed >= entry.reply ? null : entry.ids;
  }

  private publish() {
    this.revision++;
    this.listeners.forEach(listener => listener());
  }

  private syncWatch() {
    const needed = this.pending.size > 0 || this.listeners.size > 0;
    if (needed && !this.unwatchStore) this.unwatchStore = this.store.subscribe(this.settle);
    if (!needed && this.unwatchStore) { this.unwatchStore(); this.unwatchStore = null; }
  }

  private settle = () => {
    const sources = this.store.getSnapshot().sources;
    let changed = false;
    for (const [project, entry] of this.pending) {
      if (entry.reply === null) continue;
      const observed = sourceGeneration(sources[project]);
      if (observed !== null && observed >= entry.reply) { this.pending.delete(project); changed = true; }
    }
    if (changed) { this.syncWatch(); this.publish(); }
  };

  private currentGoals(project: string) {
    const snapshot = this.store.getSnapshot().sources[project];
    return { snapshot, goals: normalizeGoals(snapshot && { ...snapshot, name: snapshot.project?.name }, project) };
  }

  private mutate(project: string, compute: (goals: readonly PriorityGoal[], currentIds: readonly string[]) => readonly string[] | null) {
    this.settle();
    const { snapshot, goals } = this.currentGoals(project);
    const control = snapshot?.execution as ExecutionControl | undefined;
    if (!control?.available || this.pendingIds(project, snapshot) !== null) return Promise.resolve(notSent());
    const currentIds = eligiblePriorityItems(goals, project).map(goal => goal.id);
    const nextIds = compute(goals, currentIds);
    if (!nextIds || sameIds(currentIds, nextIds)) return Promise.resolve(notSent());
    return this.save(project, nextIds, control);
  }

  private async save(project: string, ids: readonly string[], control: ExecutionControl): Promise<CommandResult> {
    const entry: PendingPriority = { ids: [...ids], reply: null };
    this.pending.set(project, entry);
    this.errors.delete(project);
    this.syncWatch();
    this.publish();
    let result: CommandResult;
    try {
      result = await this.execution.priority(project, entry.ids, control);
    } catch (failure) {
      const error = failure instanceof Error ? failure : new Error(String(failure));
      result = { sent: true, accepted: null, generation: null, error };
    }
    if (this.pending.get(project) !== entry) return result;
    this.applyResult(project, entry, result);
    this.syncWatch();
    this.publish();
    return result;
  }

  private applyResult(project: string, entry: PendingPriority, result: CommandResult) {
    if (!result.sent) { this.pending.delete(project); return; }
    if (result.accepted === true && result.generation !== null) {
      if (result.error) this.errors.set(project, result.error.message);
      const observed = sourceGeneration(this.store.getSnapshot().sources[project]);
      if (observed !== null && observed >= result.generation) this.pending.delete(project);
      else this.pending.set(project, { ids: entry.ids, reply: result.generation });
      return;
    }
    this.pending.delete(project);
    this.errors.set(project, result.error?.message || t('우선순위 접수를 확인할 수 없습니다.'));
  }

  toggle = (project: string, goalId: string) =>
    this.mutate(project, (goals, currentIds) => togglePriorityOrder(goals, project, currentIds, goalId));
  remove = (project: string, goalId: string) =>
    this.mutate(project, (goals, currentIds) => removePriorityOrder(goals, project, currentIds, goalId));
  move = (project: string, goalId: string, delta: -1 | 1) =>
    this.mutate(project, (_goals, currentIds) => movePriorityOrder(currentIds, goalId, delta));
  reorder = (project: string, nextOrder: readonly (string | PriorityRef)[]) =>
    this.mutate(project, (goals, currentIds) => reorderPriorityOrder(goals, project, currentIds, nextOrder));
}

const owners = new WeakMap<ConsoleStore, WeakMap<ExecutionController, PriorityOwner>>();

function ownerFor(store: ConsoleStore, execution: ExecutionController): PriorityOwner {
  let byExecution = owners.get(store);
  if (!byExecution) { byExecution = new WeakMap(); owners.set(store, byExecution); }
  let owner = byExecution.get(execution);
  if (!owner) { owner = new PriorityOwner(store, execution); byExecution.set(execution, owner); }
  return owner;
}

const noopSubscribe = () => () => {};

function sliceOf(source: SourceSnapshot | undefined): SourceSlice {
  return { goals: source?.goals, execution: source?.execution, name: source?.project?.name };
}

function sameSlice(prev: SourceSlice | undefined, source: SourceSnapshot | undefined): boolean {
  return Boolean(prev) && prev!.goals === source?.goals && prev!.execution === source?.execution && prev!.name === source?.project?.name;
}

function createPrioritySourcesReader() {
  let prevIds: readonly string[] = [];
  let prevValue: Readonly<Record<string, SourceSlice>> | undefined;
  return (state: ConsoleState, ids: readonly string[] | null): Readonly<Record<string, SourceSlice>> => {
    const keys = ids ?? Object.keys(state.sources);
    if (prevValue && prevIds.length === keys.length
      && prevIds.every((id, index) => id === keys[index] && sameSlice(prevValue![id], state.sources[id]))) {
      return prevValue;
    }
    const next: Record<string, SourceSlice> = {};
    for (const id of keys) {
      const source = state.sources[id];
      next[id] = sameSlice(prevValue?.[id], source) ? prevValue![id] : sliceOf(source);
    }
    prevIds = keys; prevValue = next;
    return next;
  };
}

export function usePriorityPanel() {
  const owner = ownerFor(useConsoleData(), useExecution());
  const panelOpen = useSyncExternalStore(owner.subscribe, owner.isPanelOpen, owner.isPanelOpen);
  return { panelOpen, setPanelOpen: owner.setPanelOpen };
}

export function usePriorities(projects: readonly Project[], scopeProject = ''): PriorityState {
  const store = useConsoleData();
  const execution = useExecution();
  const active = useViewActive();
  const owner = ownerFor(store, execution);
  const subscribeOwner = useCallback((listener: () => void) => (active ? owner.subscribe(listener) : noopSubscribe()), [owner, active]);
  const revision = useSyncExternalStore(subscribeOwner, owner.getSnapshot, owner.getSnapshot);
  const watchIds = useMemo(() => (scopeProject ? [scopeProject] : projects.length ? projects.map(project => project.id) : null),
    [scopeProject, projects]);
  const [readSources] = useState(createPrioritySourcesReader);
  const sources = useActiveSelector(useCallback(state => readSources(state, watchIds), [readSources, watchIds]));

  const groupOf = useCallback((project: string): PriorityGroup => {
    void revision;
    const snapshot = Object.prototype.hasOwnProperty.call(sources, project)
      ? sources[project]
      : sliceOf(store.getSnapshot().sources[project]);
    const info = projects.find(item => item.id === project) ?? { id: project, name: String(snapshot?.name ?? project) };
    const goals = normalizeGoals(snapshot, project, info.name);
    const pendingIds = owner.pendingIds(project, snapshot);
    const items = eligiblePriorityItems(goals, project, pendingIds);
    const busy = pendingIds !== null;
    return { project: info, items, busy, unconfirmed: busy, error: owner.errorOf(project), available: sourceAvailable(snapshot) };
  }, [projects, sources, store, owner, revision]);

  const groups = useMemo(() => {
    if (scopeProject) return [groupOf(scopeProject)];
    return projects.map(project => groupOf(project.id))
      .filter(group => group.items.length > 0 || group.busy || Boolean(group.error));
  }, [projects, scopeProject, groupOf]);

  const itemsOf = useCallback((project: string) => groupOf(project).items, [groupOf]);
  const rankOf = useCallback((project: string, goalId: string) => priorityRank(groupOf(project).items, project, goalId), [groupOf]);

  return {
    groups, panelOpen: owner.isPanelOpen(),
    setPanelOpen: owner.setPanelOpen, togglePanel: owner.togglePanel,
    groupOf, itemsOf, rankOf,
    toggle: owner.toggle, remove: owner.remove, move: owner.move, reorder: owner.reorder,
  };
}
