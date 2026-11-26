import { t } from '../../app/language';
import { taskKey as dataTaskKey } from '../../data/types';
import type { Row, SourceSnapshot } from '../../data/types';
import type { ConsoleState } from '../../data/store';
import { mergeRows } from '../../data/merge';
import type { Project as HeaderProject } from '../../header/HeaderServices';
import { taskStatus } from '../../parts/controls/Status';
import type { TaskStatus } from '../../parts/controls/Status';
import { executionName, processText, stageName, statusName } from '../../shell/names';

export { taskStatus };
export type Project = HeaderProject & { readonly prefix?: string; readonly path?: string };
export type ProjectPrefix = Pick<Project, 'id' | 'prefix'> & { readonly name?: string };
export function sourceProjectKey(sources: Readonly<Record<string, SourceSnapshot>>) {
  return JSON.stringify(Object.entries(sources).map(([id, snapshot]) => [
    id,
    typeof snapshot.project?.name === 'string' ? snapshot.project.name : '',
    typeof snapshot.project?.prefix === 'string' ? snapshot.project.prefix : '',
  ]));
}
export function projectPrefixes(
  registry: readonly ProjectPrefix[],
  sources: Readonly<Record<string, SourceSnapshot>> | string,
): ProjectPrefix[] {
  const byId = new Map<string, ProjectPrefix>();
  if (typeof sources === 'string') {
    for (const [id, name, prefix] of JSON.parse(sources) as [string, string, string][]) {
      byId.set(id, { id, name: name || undefined, prefix: prefix || undefined });
    }
  } else {
    for (const [id, snapshot] of Object.entries(sources)) {
      const prefix = typeof snapshot.project?.prefix === 'string' ? snapshot.project.prefix : undefined;
      const name = typeof snapshot.project?.name === 'string' ? snapshot.project.name : undefined;
      byId.set(id, { id, name, prefix });
    }
  }
  for (const project of registry) {
    const existing = byId.get(project.id);
    byId.set(project.id, {
      id: project.id,
      name: project.name || existing?.name,
      prefix: project.prefix || existing?.prefix,
    });
  }
  return [...byId.values()];
}
export type BoardTask = Row & {
  readonly project: string; readonly goal: string; readonly status: TaskStatus;
  readonly title?: string; readonly project_name?: string; readonly goal_title?: string; readonly goal_seq?: number;
  readonly closed?: boolean; readonly blocked_reason?: string; readonly pause_reason?: string;
  readonly stage?: string; readonly attempt?: number; readonly round?: number; readonly switch_wait?: boolean;
  readonly execution?: { readonly active?: boolean; readonly stopping?: boolean; readonly selected?: boolean };
  readonly execution_control?: SourceSnapshot['execution'];
  readonly deps?: readonly string[]; readonly waits?: readonly string[]; readonly before?: readonly string[];
  readonly human_questions?: readonly { readonly seq: number; readonly chat?: number }[];
  readonly pending_inputs?: readonly { readonly id: number; readonly kind: string }[];
};
export type BoardGoal = Row & {
  readonly project: string; readonly project_name?: string; readonly title?: string; readonly status: string;
  readonly total?: number; readonly done?: number; readonly execution?: SourceSnapshot['execution'];
};
export type SearchResult = {
  readonly q: string; readonly matches: readonly BoardTask[]; readonly goals: readonly BoardGoal[];
  readonly projects: readonly Project[]; readonly partial: boolean; readonly registry_error?: string;
};
export const taskKey = (task: Pick<BoardTask, 'project' | 'goal' | 'id'>) =>
  dataTaskKey({ project: task.project, goal: task.goal, task: task.id });
export const goalKey = (goal: Pick<BoardGoal, 'project' | 'id'>) => JSON.stringify([goal.project, goal.id]);
export const taskLabel = (task: Pick<BoardTask, 'id' | 'seq'>) => task.seq ? `T-${task.seq}` : task.id;
export function goalLabel(goal: Pick<BoardGoal, 'project' | 'id' | 'seq'>, projects: readonly ProjectPrefix[]) {
  return goal.seq ? `${projects.find(project => project.id === goal.project)?.prefix || 'G'}-${goal.seq}` : goal.id;
}
export const taskEnded = (task: BoardTask) => task.status === 'done'
  || task.status === 'blocked' && !!task.blocked_reason?.startsWith('closed: ');
export const taskAnswerWaiting = (task: BoardTask) => task.status === 'paused'
  && task.pause_reason === 'answer_wait' && !!task.human_questions?.length;

export type TaskIndex = ReadonlyMap<string, BoardTask>;
const refIndexKey = (project: string, ref: string) => JSON.stringify([project, ref]);

export function taskIndex(tasks: readonly BoardTask[]): TaskIndex {
  const index = new Map<string, BoardTask>();
  for (const row of tasks) {
    const key = refIndexKey(row.project, row.goal + '/' + row.id);
    if (!index.has(key)) index.set(key, row);
  }
  return index;
}

function references(ids: readonly string[], task: BoardTask, tasks: readonly BoardTask[] | TaskIndex, projects: readonly ProjectPrefix[]) {
  if (!ids.length) return '';
  const index: TaskIndex = Array.isArray(tasks) ? taskIndex(tasks) : tasks as TaskIndex;
  return ids.map(id => {
    const ref = id.includes('/') ? id : task.goal + '/' + id;
    const dep = index.get(refIndexKey(task.project, ref));
    if (!dep) return id;
    return dep.goal === task.goal ? taskLabel(dep)
      : goalLabel({ project: dep.project, id: dep.goal, seq: dep.goal_seq }, projects) + ' ' + taskLabel(dep);
  }).join(', ');
}
function stageProgress(task: BoardTask, fallback: string) {
  return (stageName(task.stage ?? '') || fallback) + ' · ' + processText(task.attempt, task.round);
}
function executionProgress(task: BoardTask, refs: (ids: readonly string[]) => string) {
  const execution = task.execution!;
  if (execution.stopping) return executionName('stopping') + ' · ' + t('중단·정리 확인 대기');
  if (execution.active) return stageProgress(task, statusName('running'));
  if (task.status === 'blocked') return (task.blocked_reason ?? '').split('\n')[0];
  if (task.waits?.length) return t('파일 대기: {0}', refs(task.waits));
  const waiting = execution.selected ? executionName('waiting') : t('시작 대기');
  if (task.status === 'paused') return statusName('paused') + ' · ' + waiting;
  return waiting + (task.status === 'pending' ? ' · ' + t('선행 대기: {0}', refs(task.deps ?? [])) : '');
}
export function taskProgress(task: BoardTask, tasks: readonly BoardTask[] | TaskIndex = [], projects: readonly ProjectPrefix[] = []) {
  if (taskAnswerWaiting(task)) return t('답 대기');
  if (task.switch_wait) return t('엔진 교체 대기');
  const refs = (ids: readonly string[]) => references(ids, task, tasks, projects);
  if (task.execution) return executionProgress(task, refs);
  if (task.status === 'blocked') return (task.blocked_reason ?? '').split('\n')[0];
  if (task.status === 'running') return stageProgress(task, t('단계 대기'));
  if (task.status === 'pending') return t('선행 대기: {0}', refs(task.deps ?? []));
  if (task.status === 'ready' && task.waits?.length) return t('파일 대기: {0}', refs(task.waits));
  return '';
}
export function taskHint(task: BoardTask, tasks: readonly BoardTask[] | TaskIndex = [], projects: readonly ProjectPrefix[] = []) {
  if (task.status === 'done') return '';
  const latest = task.pending_inputs?.reduce<(typeof task.pending_inputs)[number] | undefined>(
    (last, input) => !last || input.id > last.id ? input : last, undefined);
  const prefix = latest ? pendingInputText(latest.kind) : '';
  return [prefix, taskProgress(task, tasks, projects)].filter(Boolean).join(' · ');
}
function pendingInputText(kind: string) {
  if (kind === 'human_answer') return t('답 접수 · 전달 대기');
  return kind === 'tell' ? t('지시 접수 · 전달 대기') : t('입력 접수 · 전달 대기');
}
export function searchMessage(result: SearchResult | null) {
  if (!result?.partial) return '';
  const errors = [result.registry_error, ...result.projects.filter(project => project.error)
    .map(project => project.name + ': ' + project.error)].filter(Boolean).join(' · ');
  return t('일부 프로젝트 조회 불가: {0}', errors);
}

/** Server matches own membership: lean SSE rows cannot re-evaluate a spec search. */
export function boardData(state: ConsoleState, projects: readonly Project[], project = '', query = '', result: SearchResult | null = null) {
  result = query && result?.q === query ? result : null;
  const keys = new Set(result?.matches.map(taskKey));
  const sources = projects.filter(item => !project || item.id === project).map(item => {
    const view = state.sources[item.id];
    const matches = result?.matches.filter(task => task.project === item.id) ?? [];
    // This is a projection over the store's already-merged snapshots, not SSE merging.
    const rich = mergeRows(view?.tasks ?? [], view?.graph_tasks ?? []);
    const all = mergeRows(matches, rich).map(row => ({ ...row, project: item.id,
      project_name: item.name, execution_control: view?.execution }) as BoardTask);
    const rows = all.filter(task => !query || keys.has(taskKey(task)));
    const tasks = rows.filter(task => task.status !== 'done' && !task.closed);
    const heads = new Map((view?.goals ?? []).map(goal => [goal.id, goal]));
    result?.goals.filter(goal => goal.project === item.id).forEach(goal => { if (!heads.has(goal.id)) heads.set(goal.id, goal); });
    const goals = [...heads.values()].filter(goal => !query || rows.some(task => task.goal === goal.id))
      .map(goal => ({ ...goal, project: item.id, project_name: item.name, execution: view?.execution }) as BoardGoal);
    const open = new Set(goals.filter(goal => !['done', 'closed'].includes(goal.status)).map(goal => goal.id));
    const refs = new Set(tasks.flatMap(task => (task.before ?? []).map(id => id.includes('/') ? id : task.goal + '/' + id)));
    const active = new Set(tasks.map(taskKey));
    const graph_tasks = all.filter(task => !active.has(taskKey(task))
      && (open.has(task.goal) && task.status === 'done' || refs.has(task.goal + '/' + task.id)));
    return { project: item.id, all, rows, tasks, goals, graph_tasks };
  });
  return {
    all: sources.flatMap(source => source.all),
    rows: sources.flatMap(source => source.rows),
    tasks: sources.flatMap(source => source.tasks),
    goals: sources.flatMap(source => source.goals),
    graph_sources: sources,
  };
}

export type BoardDataResult = ReturnType<typeof boardData>;

type SourceWatch = {
  readonly id: string;
  readonly tasks: SourceSnapshot['tasks'];
  readonly graph_tasks: SourceSnapshot['graph_tasks'];
  readonly goals: SourceSnapshot['goals'];
  readonly execution: SourceSnapshot['execution'];
};

function sameWatch(prev: readonly SourceWatch[], scoped: readonly Project[], state: ConsoleState): boolean {
  if (prev.length !== scoped.length) return false;
  return prev.every((entry, index) => {
    const view = state.sources[scoped[index].id];
    return entry.id === scoped[index].id
      && entry.tasks === view?.tasks
      && entry.graph_tasks === view?.graph_tasks
      && entry.goals === view?.goals
      && entry.execution === view?.execution;
  });
}

/** Cache boardData across store updates that do not change any watched source snapshot or search result. */
export function createBoardProjection() {
  let prevProjects: readonly Project[] | undefined;
  let prevProject = '';
  let prevQuery = '';
  let prevResult: SearchResult | null = null;
  let prevSources: SourceWatch[] = [];
  let prevData: BoardDataResult | undefined;
  return (state: ConsoleState, projects: readonly Project[], project = '', query = '', result: SearchResult | null = null): BoardDataResult => {
    const effective = query && result?.q === query ? result : null;
    const scoped = projects.filter(item => !project || item.id === project);
    if (prevData && prevProjects === projects && prevProject === project && prevQuery === query
      && prevResult === effective && sameWatch(prevSources, scoped, state)) {
      return prevData;
    }
    prevProjects = projects; prevProject = project; prevQuery = query; prevResult = effective;
    prevSources = scoped.map(item => {
      const view = state.sources[item.id];
      return { id: item.id, tasks: view?.tasks, graph_tasks: view?.graph_tasks, goals: view?.goals, execution: view?.execution };
    });
    prevData = boardData(state, projects, project, query, effective);
    return prevData;
  };
}
