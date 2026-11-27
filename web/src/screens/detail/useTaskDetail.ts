import { useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import { RoundReader, useConsoleData, useDataSelector, usePanelRevision } from '../../data';
import type { ConsoleStore, RoundState, Row, SourceSnapshot } from '../../data';
import { useReloadDraft } from '../../header/ReloadBoundary';
import type { AnswerSource } from './AnswerSource';
import type { Goal, Task, TaskTarget } from './types';

export type DetailQuestion = {
  seq: number; run: number; summary: string; instruction: string; reason: string; at: string; chat?: number;
};
export type PendingInput = {
  id: number; kind: string; question: number; at: string;
  body?: string; source_turn?: number; source?: AnswerSource;
};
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
  data?: T; loading: boolean; refreshing: boolean; stale: boolean; confirmed?: boolean; error?: Error; updatedAt?: number;
};
const taskTables = ['tasks', 'goals', 'runs', 'usage', 'task_edges', 'human_questions', 'task_inputs', 'design_chats', 'design_turns', 'run_control'];
const goalTables = ['goals', 'tasks', 'task_edges', 'runs', 'run_control', 'human_questions', 'task_inputs'];
const taskSummaryFields = ['project', 'execution_control'];
const taskDetailFields = [...taskSummaryFields, 'spec', 'brief', 'runs', 'related', 'goal_summary', 'execution_before', 'pending_inputs', 'touches'];
type Projection<T> = (detail: T, before: SourceSnapshot | undefined, source: SourceSnapshot | undefined) => T;

/** One target in one mounted consumer, built on RoundReader with live SSE observation replay. */
class DetailRead<T extends { project: string }> {
  readonly reader = new RoundReader<T>();
  private source?: SourceSnapshot;
  private activeSources?: (SourceSnapshot | undefined)[];
  private listeners = new Set<() => void>();
  private unsubscribeReader?: () => void;
  private unsubscribeStore?: () => void;
  constructor(private store: ConsoleStore, private project: string, private path: string, private projectData: Projection<T>) {
    this.source = store.getSnapshot().sources[project];
  }
  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    if (this.listeners.size === 1) {
      this.unsubscribeReader = this.reader.subscribe(this.notify);
      this.unsubscribeStore = this.store.subscribe(this.observe);
      this.observe();
    }
    return () => {
      this.listeners.delete(listener);
      if (this.listeners.size === 0) {
        this.unsubscribeReader?.(); this.unsubscribeReader = undefined;
        this.unsubscribeStore?.(); this.unsubscribeStore = undefined;
      }
    };
  };
  getSnapshot = () => this.reader.getSnapshot();
  private notify = () => { this.listeners.forEach(listener => listener()); };
  private observe = () => {
    const source = this.store.getSnapshot().sources[this.project];
    if (source === this.source) return;
    this.activeSources?.push(source);
    const before = this.source;
    this.source = source;
    this.reader.update(data => data && this.projectData(data, before, source));
  };
  sync(revision: string, refreshToken: number, visible: boolean) {
    this.reader.sync({
      target: JSON.stringify([this.project, this.path]),
      signal: revision,
      refresh: refreshToken,
      visible,
      run: async signal => {
        this.observe();
        const sources: (SourceSnapshot | undefined)[] = [this.source];
        this.activeSources = sources;
        try {
          const data = await this.store.api.get<T>(this.path, { project: this.project, signal });
          if (signal.aborted) return data;
          this.observe();
          // Replay observations since request start, including links omitted by a
          // later summary. This also works before the first full detail has arrived.
          let projected = { ...data, project: this.project };
          for (let index = 1; index < sources.length; index++) {
            projected = this.projectData(projected, sources[index - 1], sources[index]);
          }
          return projected;
        } finally {
          if (this.activeSources === sources) this.activeSources = undefined;
        }
      },
    });
  }
  pause() { this.reader.pause(); }
}

function useDetailRead<T extends { project: string }>(project: string, path: string, tables: readonly string[], projectData: Projection<T>, options: DetailOptions) {
  const store = useConsoleData();
  const visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(project, tables);
  const { active = true, refreshToken = 0 } = options;
  const target = JSON.stringify([project, path]);
  const owner = useMemo(() => new DetailRead<T>(store, project, path, projectData), [store, project, path, projectData]);
  useSyncExternalStore(owner.subscribe, owner.getSnapshot, owner.getSnapshot);
  useEffect(() => {
    owner.sync(revision, refreshToken, active && visible);
  }, [owner, revision, refreshToken, active, visible]);
  useEffect(() => () => owner.pause(), [owner]);
  return owner.reader.project(target, revision, refreshToken);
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
  const owned = Object.fromEntries(
    Object.entries(detail).filter(([key]) => ownedFields.includes(key) && (key !== 'touches' || !(key in summary))),
  );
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
  const headChanged = Boolean(row && row !== baseline);
  const execChanged = source?.execution !== before?.execution;
  let tasksChanged = false;
  const tasks = detail.tasks.map(task => {
    const next = projectTaskRow(task, before, source, taskSummaryFields);
    if (next === task) return task;
    tasksChanged = true;
    return next.project === detail.project ? next : { ...next, project: detail.project };
  });
  if (!headChanged && !execChanged && !tasksChanged) return detail;
  // Goal lists own live headers, never the full definition or Task membership.
  return { ...(headChanged ? row as Row & Goal : detail), project: detail.project,
    spec: detail.spec, design: detail.design,
    execution: execChanged ? source?.execution : detail.execution,
    // Goal Task rows are summaries: their input metadata follows SSE directly.
    tasks: tasks.map(task => (task.project === detail.project ? task : { ...task, project: detail.project })),
  };
}

function result<T>(state: RoundState<T>): DetailResult<T> {
  return { data: state.data, loading: state.running && !state.data, refreshing: state.running && !!state.data,
    stale: !state.fresh, confirmed: state.confirmed, error: state.running ? undefined : state.error, updatedAt: state.updatedAt };
}

export function useTaskDetail(target: TaskTarget, options: DetailOptions = {}): DetailResult<TaskDetail> {
  const { project, goal, id } = target;
  const path = `/api/task/${encodeURIComponent(goal)}/${encodeURIComponent(id)}`;
  return result(useDetailRead<TaskDetail>(project, path, taskTables, taskDetailProjection, options));
}

export function useGoalDetail(target: Pick<Goal, 'project' | 'id'>, options: DetailOptions = {}): DetailResult<GoalDetail> {
  const { project, id } = target;
  return result(useDetailRead<GoalDetail>(project, `/api/goal/${encodeURIComponent(id)}`, goalTables, goalProjection, options));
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
