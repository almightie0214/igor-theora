import { t } from '../../app/language';
import type { EngineState, Row, SourceSnapshot } from '../../data';
import { engineLabel } from '../../header/engine';
import { taskEnded } from '../detail/labels';
import type { ExecutionDecoration, Task } from '../detail/types';

export type Project = {
  id: string; name: string; path?: string; prefix?: string; branch?: string;
  error?: string; busy?: string;
};
export type ProjectView = Project & { snapshot?: SourceSnapshot };
export type Goal = Row & {
  title?: string; summary?: string; status?: string; done?: number; total?: number;
  issue?: number; issue_close_failed?: number;
};
export type Inspect = {
  state: string; branch?: string; head?: string; branches?: string[]; theora?: boolean;
  actions?: { init?: boolean; files?: string[]; guide?: boolean }; failures?: string[];
};
export type EditKind = 'add' | 'rename' | 'prefix' | 'move' | 'remove';
export type Edit = { kind: EditKind; project?: ProjectView };
export const editTitle = (kind: EditKind) => ({ add: t('프로젝트 추가'), rename: t('이름 수정'),
  prefix: t('Goal 접두 수정'), move: t('디렉터리 바꾸기'), remove: t('제거') })[kind];
export const pathName = (path: string) => path.split(/[/\\]/).filter(Boolean).at(-1) ?? '';
export const existingRepo = (data: Inspect) => !!data.head || !!data.branches?.length || data.state === 'git'
  || data.state === 'invalid' && data.actions?.init === false;
export function inspectBranches(data: Inspect) {
  const branches = [...data.branches ?? []];
  if (data.branch && data.branch === data.head && !branches.includes(data.branch)) branches.push(data.branch);
  return branches;
}
export const canClone = (data?: Inspect) => !!data && ['missing', 'empty', 'no_git'].includes(data.state);
export function inspectStatus(data: Inspect) {
  if (data.theora && data.state === 'git' && !data.actions?.init && !data.actions?.files?.length) return t('Theora 프로젝트 · 목록에만 추가');
  const labels: Record<string, string> = { missing: t('폴더 없음'), empty: t('빈 폴더'), no_git: t('git 없음'), git: t('git 있음') };
  return (labels[data.state] ?? '') + (data.state === 'git' && data.branch ? ' · ' + data.branch : '');
}
export function inspectActions(data: Inspect, clone: boolean) {
  if (clone) return t('clone 뒤 결정');
  if (data.state === 'invalid' || data.failures?.length) return '';
  const plan = data.actions ?? {}, files = plan.files ?? [];
  const parts = plan.init ? ['git init'] : [];
  parts.push([...files, data.theora ? t('설정 유지') : t('설정 생성')].join('·'));
  if (plan.guide) parts.push(t('gate 없음'));
  if (plan.init || files.length) parts.push(t('{0}에 commit 1개', data.branch || 'main'));
  return parts.join(' · ');
}
export function projectProgress(source?: SourceSnapshot) {
  return (source?.goals ?? []).filter(goal => !['done', 'closed'].includes(String(goal.status)))
    .reduce((sum, goal) => ({ done: sum.done + Number(goal.done ?? 0), total: sum.total + Number(goal.total ?? 0) }),
      { done: source?.finished?.done ?? 0, total: source?.finished?.total ?? 0 });
}
export function projectEngine(project: ProjectView) {
  const engine = project.snapshot?.engine;
  const members = engine?.projects as { path: string; status: string; reason?: string }[] | undefined;
  const member = members?.find(item => item.path === project.path);
  const label = engine?.state === 'running' && !engine.error
    ? member?.status === 'running' ? engineLabel(engine) : member?.status === 'leaving' ? t('내보내는 중') : t('맡지 못함')
    : engineLabel(engine as EngineState | undefined);
  return { label, reason: member?.reason };
}
export const issueURL = (goal: Goal, repo?: string) => goal.issue && repo?.startsWith('https://') ? `${repo}/issues/${goal.issue}` : '';

type BulkTask = Pick<Task, 'status' | 'closed' | 'goal' | 'blocked_reason' | 'execution'> & Partial<Pick<ExecutionDecoration, 'execution_pending'>>;
export function projectExecutionNext(tasks: readonly BulkTask[]): 'start' | 'stop' {
  const members = tasks.filter(task => !task.closed && !taskEnded(task) && !task.goal.startsWith('theora-'));
  const on = (task: BulkTask) => task.execution_pending ? task.execution_pending !== 'stop'
    : !task.execution?.stopping && !!(task.execution?.selected || task.execution?.active);
  return members.length && members.every(on) ? 'stop' : 'start';
}
