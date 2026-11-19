import { t } from '../../app/language';
import type { ExecutionAction, ExecutionDecoration, ExecutionTarget, Goal, GroupResult, GroupStatus, Task, TaskAction } from './types';
export { taskStatus } from '../../parts/controls/Status';
export { executionName, processText, roleName, stageName, statusName } from '../../shell/names';

export const taskEnded = (task: Pick<Task, 'status' | 'blocked_reason'>) =>
  task.status === 'done' || (task.status === 'blocked' && !!task.blocked_reason?.startsWith('closed: '));
export function taskLabel(task: Pick<Task, 'id' | 'seq' | 'title'>, withTitle = true) {
  const number = task.seq ? `T-${task.seq}` : task.id;
  return withTitle ? `${number} | ${task.title}` : number;
}
export function goalLabel(goal: Goal, withTitle = false, prefix = 'G') {
  const number = goal.seq ? `${prefix}-${goal.seq}` : goal.id;
  return withTitle ? `${number} | ${goal.title}` : number;
}
export const actionLabel = (action: ExecutionAction) => {
  if (action === 'stop') return t('일시정지');
  if (action === 'restart') return t('다시 시작');
  return t('시작');
};
export const taskExecutable = (task: Task) => !!task.execution && !taskEnded(task) && !task.closed && !task.goal.startsWith('theora-');
export function taskAction(task: Task, view: ExecutionDecoration): TaskAction {
  if (view.execution_busy && !task.execution?.stopping) return view.execution_pending as TaskAction;
  if (task.status === 'blocked') return 'restart';
  return task.execution?.selected ? 'stop' : 'start';
}
export function taskExecutionName(task: Task, label: string, waiting: boolean) {
  return [task.project_name || task.project, task.goal_title || task.goal, taskLabel(task), label + (waiting ? t(' 요청 중…') : '')].join(' · ');
}
export function taskDescription(action: ExecutionAction) {
  if (action === 'restart') return t('막힘을 풀고 이 Task를 처음부터 다시 시작합니다. 남은 질문·작업은 버립니다.');
  if (action === 'start') return t('이 Task와 필요한 미완료 선행 Task를 시작합니다. 상세 개요에서 범위를 확인하세요.');
  return t('이 Task만 일시정지합니다. 함께 시작한 선행 Task는 계속합니다.');
}
export function bulkSentence(target: ExecutionTarget, name: string, action: 'start' | 'stop') {
  const extra = action === 'start' ? t(' 필요한 미완료 선행 Task도 함께 시작합니다.') :
    target.execution_scope === 'project' ? t(' 자동시작도 꺼집니다.') : '';
  return t('{0} 의 미완료 Task 전체를 {1}할까요?{2}', name, actionLabel(action), extra);
}
export function groupSentence(action: 'start' | 'stop', count: number, status: GroupStatus) {
  if (action === 'stop' && status === 'pending') return t('선택을 풀 Task {0}개를 확인하세요. 시작한 적 없는 Task는 대기로 돌아가고, 이미 시작했던 Task는 일시정지됩니다. 엔진과 자동시작은 끄지 않습니다.', count);
  return action === 'stop' ? t('일시정지할 Task {0}개를 확인하세요. ', count) + t('Task만 일시정지하며 엔진과 자동시작은 끄지 않습니다.') :
    t('시작할 Task {0}개를 확인하세요. ', count) + t('필터 밖의 필요한 미완료 선행 Task도 함께 시작합니다.');
}
export function groupOutcomeText(action: 'start' | 'stop', outcome: GroupResult, projectName = (id: string) => id) {
  const verb = action === 'stop' ? t('정지') : t('시작');
  const parts = [t('{0} {1}개 중 접수 {2}', verb, outcome.total, outcome.accepted)];
  for (const [count, label] of [[outcome.refused, t('거부')], [outcome.unconfirmed, t('미확인')], [outcome.unsent, t('미전송')]] as const) {
    if (count) parts.push(`${label} ${count}`);
  }
  if (outcome.accepted) parts.push(t('실제 상태는 SSE로 확인합니다'));
  const fail = outcome.failed;
  return { text: parts.join(' · ') + (fail ? ` · ${projectName(fail.project)} ${fail.target}: ${fail.reason}` : ''), bad: !!fail };
}

export function dateAt(at?: string) {
  if (!at || at.startsWith('0001')) return null;
  const date = new Date(at);
  return Number.isFinite(date.getTime()) ? date : null;
}
const pad = (value: number) => String(value).padStart(2, '0');
export function clock(at?: string) {
  const date = dateAt(at);
  return date ? `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}` : '—';
}
export function stamp(at?: string) {
  const date = dateAt(at);
  if (!date) return '—';
  const kst = new Date(date.getTime() + 9 * 3600000);
  return `${String(kst.getUTCFullYear()).padStart(4, '0')}-${pad(kst.getUTCMonth() + 1)}-${pad(kst.getUTCDate())} ${pad(kst.getUTCHours())}:${pad(kst.getUTCMinutes())} KST`;
}
export function relative(at: string, now = Date.now()) {
  const date = dateAt(at);
  if (!date) return t('관측 없음');
  const seconds = Math.floor((now - date.getTime()) / 1000), ahead = seconds < 0, abs = Math.abs(seconds);
  if (abs < 60) return ahead ? t('1분 이내 후') : t('방금');
  if (abs < 3600) return ahead ? t('{0}분 후', Math.floor(abs / 60)) : t('{0}분 전', Math.floor(abs / 60));
  if (abs < 86400) return relativeHours(abs, ahead);
  const days = Math.floor(abs / 86400), hours = Math.floor(abs % 86400 / 3600);
  if (hours) return ahead ? t('{0}일 {1}시간 후', days, hours) : t('{0}일 {1}시간 전', days, hours);
  return ahead ? t('{0}일 후', days) : t('{0}일 전', days);
}
function relativeHours(seconds: number, ahead: boolean) {
  const hours = Math.floor(seconds / 3600), minutes = Math.floor(seconds % 3600 / 60);
  if (minutes) return ahead ? t('{0}시간 {1}분 후', hours, minutes) : t('{0}시간 {1}분 전', hours, minutes);
  return ahead ? t('{0}시간 후', hours) : t('{0}시간 전', hours);
}
