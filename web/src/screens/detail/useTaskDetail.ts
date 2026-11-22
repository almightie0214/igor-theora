import { useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import { ApiError, panelRevision, useConsoleData, useDataSelector, usePanelRevision } from '../../data';
import type { ConsoleStore, Row, SourceSnapshot } from '../../data';
import { useReloadDraft } from '../../header/ReloadBoundary';
import type { Goal, Task, TaskTarget } from './types';

export type DetailQuestion = {
  seq: number; run: number; summary: string; instruction: string; reason: string; at: string; chat?: number;
};
export type PendingInput = { id: number; kind: string; question: number; at: string; body?: string };
export type TaskRow = Task & {
  human_questions: readonly DetailQuestion[]; pending_inputs: readonly PendingInput[];
  [key: string]: unknown;
};
export type TaskDetail = TaskRow & { spec: string };
export type GoalDetail = Goal & { spec: string; design: string; tasks: readonly TaskRow[]; [key: string]: unknown };
export type DetailOptions = {
  /** Keep the hook mounted; task/log consumers can share the same active demand. */
  active?: boolean;
  /** A monotonically increasing caller-owned token; only a successful read consumes it. */
  refreshToken?: number;
};
export type DetailResult<T> = {
  data?: T; loading: boolean; refreshing: boolean; stale: boolean; error?: Error; updatedAt?: number;
};
const taskTables = ['tasks', 'runs', 'events', 'task_inputs', 'design_chats', 'design_turns'];
const goalTables = ['goals', 'tasks'];
const taskSummaryFields = ['project', 'execution_control'];
const taskDetailFields = [...taskSummaryFields, 'spec', 'brief', 'runs', 'related', 'goal_summary', 'execution_before', 'pending_inputs'];
type ReadState<T> = {
  data?: T; reading: boolean; success?: string; error?: Error; updatedAt?: number;
};
type Projection<T> = (detail: T, before: SourceSnapshot | undefined, source: SourceSnapshot | undefined) => T;

/** One target in one mounted consumer, not a global cache. Demand and successful
 * revision are separate so cleanup never turns an unfinished read into a hit. */
class DetailRead<T extends { project: string }> {
  private state: ReadState<T> = { reading: false };
  private request?: { controller: AbortController; sources: (SourceSnapshot | undefined)[] };
  private source?: SourceSnapshot;
  private listeners = new Set<() => void>();
  constructor(private store: ConsoleStore, private project: string, private path: string, private projectData: Projection<T>) {
    this.source = store.getSnapshot().sources[project];
  }
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    const unsubscribe = this.store.subscribe(this.observe);
    this.observe();
    return () => { this.listeners.delete(listener); unsubscribe(); };
  };
  getSnapshot = () => this.state;
  private publish(state: ReadState<T>) { this.state = state; this.listeners.forEach(listener => listener()); }
  private observe = () => {
    const source = this.store.getSnapshot().sources[this.project];
    if (source === this.source) return;
    this.request?.sources.push(source);
    const data = this.state.data && this.projectData(this.state.data, this.source, source);
    this.source = source;
    if (data !== this.state.data) this.publish({ ...this.state, data });
  };
  load(tables: readonly string[], revision: string, stamp: string) {
    const store = this.store;
    if (this.state.success === stamp) return;
    const source = store.getSnapshot().sources[this.project];
    const request = { controller: new AbortController(), sources: [source] as (SourceSnapshot | undefined)[] };
    this.request = request;
    const owns = () => this.request === request && !request.controller.signal.aborted;
    const current = () => owns() && store.getSnapshot().visible && panelRevision(store.getSnapshot(), this.project, tables) === revision;
    this.publish({ ...this.state, reading: true, error: undefined });
    void store.api.get<T>(this.path, { project: this.project, signal: request.controller.signal }).then(data => {
      if (!current()) return;
      this.observe();
      // Replay observations since request start, including links omitted by a
      // later summary. This also works before the first full detail has arrived.
      let projected = { ...data, project: this.project };
      request.sources.forEach((next, index) => {
        if (index) projected = this.projectData(projected, request.sources[index - 1], next);
      });
      this.publish({ data: projected, reading: false, success: stamp, updatedAt: Date.now() });
    }, error => {
      if (!current()) return;
      const cancelled = error instanceof ApiError && error.kind === 'cancelled';
      this.publish({ ...this.state, reading: false, error: cancelled ? undefined : error as Error });
    }).finally(() => {
      request.sources.length = 0;
      if (!owns()) return;
      this.request = undefined;
      if (this.state.reading) this.publish({ ...this.state, reading: false });
    });
    return () => {
      if (this.request !== request) return;
      this.request = undefined;
      request.controller.abort();
      this.publish({ ...this.state, reading: false });
    };
  }
}

function useDetailRead<T extends { project: string }>(project: string, path: string, tables: readonly string[], projectData: Projection<T>, options: DetailOptions) {
  const store = useConsoleData();
  const visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(project, tables);
  const { active = true, refreshToken = 0 } = options;
  const stamp = JSON.stringify([revision, refreshToken]);
  const owner = useMemo(() => new DetailRead<T>(store, project, path, projectData), [store, project, path, projectData]);
  const state = useSyncExternalStore(owner.subscribe, owner.getSnapshot, owner.getSnapshot);
  useEffect(() => {
    if (active && visible) return owner.load(tables, revision, stamp);
  }, [owner, store, tables, revision, stamp, active, visible]);
  return { state, stale: state.success !== stamp };
}

function taskRow(source: SourceSnapshot | undefined, goal: string, id: string) {
  return source?.tasks?.find(row => row.goal === goal && row.id === id)
    ?? source?.graph_tasks?.find(row => row.goal === goal && row.id === id);
}

function questions(detail: readonly DetailQuestion[], summary: readonly DetailQuestion[], ended: boolean) {
  const links = new Map(detail.map(question => [question.seq, question.chat]));
  // Lists project all question members but enrich only some links. Missing chat
  // is not a deletion. A completed/closed Task cannot expose an actionable link.
  return summary.map(question => {
    const { chat, ...fields } = question;
    const link = ended ? undefined : chat ?? links.get(question.seq);
    return link === undefined ? fields : { ...fields, chat: link };
  });
}

function mergeTask<T extends TaskRow>(detail: T, row: Row | undefined, baseline: Row | undefined, ownedFields: readonly string[]): T {
  if (!row || row === baseline) return detail;
  const summary = row as TaskRow;
  const owned = Object.fromEntries(Object.entries(detail).filter(([key]) => ownedFields.includes(key)));
  const ended = summary.status === 'done' || summary.closed === true;
  // Rows are complete summaries: omitted transient flags must disappear, while
  // only the detail endpoint can replace full definitions and input bodies.
  const next = { ...detail, ...summary, ...owned, project: detail.project,
    human_questions: questions(detail.human_questions, summary.human_questions, ended),
  };
  for (const key of Object.keys(detail)) {
    if (!ownedFields.includes(key) && !(key in summary)) delete next[key];
  }
  return next;
}

function projectTaskRow<T extends TaskRow>(detail: T, before: SourceSnapshot | undefined, source: SourceSnapshot | undefined, ownedFields: readonly string[]): T {
  const next = mergeTask(detail, taskRow(source, detail.goal, detail.id), taskRow(before, detail.goal, detail.id), ownedFields);
  return source?.execution !== before?.execution ? { ...next, execution_control: source?.execution as Task['execution_control'] } : next;
}

function taskDetailProjection(detail: TaskDetail, before: SourceSnapshot | undefined, source: SourceSnapshot | undefined): TaskDetail {
  return projectTaskRow(detail, before, source, taskDetailFields);
}

function goalProjection(detail: GoalDetail, before: SourceSnapshot | undefined, source: SourceSnapshot | undefined): GoalDetail {
  const row = source?.goals?.find(row => row.id === detail.id);
  const baseline = before?.goals?.find(row => row.id === detail.id);
  // Goal lists own live headers, never the full definition or Task membership.
  return { ...(row && row !== baseline ? row as Row & Goal : detail), project: detail.project,
    spec: detail.spec, design: detail.design,
    execution: source?.execution !== before?.execution ? source?.execution : detail.execution,
    // Goal Task rows are summaries: their input metadata follows SSE directly.
    tasks: detail.tasks.map(task => projectTaskRow({ ...task, project: detail.project }, before, source, taskSummaryFields)),
  };
}

function result<T>(state: ReadState<T>, data: T | undefined, stale: boolean): DetailResult<T> {
  return { data, loading: state.reading && !data, refreshing: state.reading && !!data,
    stale, error: state.error, updatedAt: state.updatedAt };
}

export function useTaskDetail(target: TaskTarget, options: DetailOptions = {}): DetailResult<TaskDetail> {
  const { project, goal, id } = target;
  const path = `/api/task/${encodeURIComponent(goal)}/${encodeURIComponent(id)}`;
  const { state, stale } = useDetailRead<TaskDetail>(project, path, taskTables, taskDetailProjection, options);
  return result(state, state.data, stale);
}

export function useGoalDetail(target: Pick<Goal, 'project' | 'id'>, options: DetailOptions = {}): DetailResult<GoalDetail> {
  const { project, id } = target;
  const { state, stale } = useDetailRead<GoalDetail>(project, `/api/goal/${encodeURIComponent(id)}`, goalTables, goalProjection, options);
  return result(state, state.data, stale);
}

export type DraftSnapshot = Readonly<{ owner: string; revision: number; value: string }>;
const emptyDraft: DraftSnapshot = { owner: '', revision: 0, value: '' };
class OwnedDrafts {
  private entries = new Map<string, DraftSnapshot>();
  private listeners = new Set<() => void>();
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  get = (owner: string) => this.entries.get(owner) ?? emptyDraft;
  hasDirty = () => {
    for (const entry of this.entries.values()) {
      if (entry.value !== '') return true;
    }
    return false;
  };
  set(owner: string, value: string) {
    this.entries.set(owner, { owner, revision: this.get(owner).revision + 1, value });
    this.listeners.forEach(listener => listener());
  }
  commit(sent: DraftSnapshot) {
    const now = this.get(sent.owner);
    if (now.revision === sent.revision && now.value === sent.value) this.set(sent.owner, '');
  }
}

/** Keep mounted at the detail host. Capture before sending; commit only on
 * accepted success. Failure does nothing, and later edits belong to the editor. */
export function useOwnedDraft(owner: string) {
  const [drafts] = useState(() => new OwnedDrafts());
  const snapshot = useSyncExternalStore(drafts.subscribe, () => drafts.get(owner), () => drafts.get(owner));
  useReloadDraft(drafts.hasDirty);
  return { value: snapshot.value, setValue: (value: string) => drafts.set(owner, value),
    capture: (): DraftSnapshot => ({ ...drafts.get(owner), owner }),
    commit: (sent: DraftSnapshot) => drafts.commit(sent),
  };
}
