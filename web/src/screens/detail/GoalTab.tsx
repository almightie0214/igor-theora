import { useRef, useState } from 'react';
import { t } from '../../app/language';
import { useApi, useDataSelector } from '../../data';
import { useProjectPrefix } from '../../header/HeaderServices';
import { Button, MultilineInput, SmallLabelButton, StatusIndicator } from '../../parts/controls';
import type { Status } from '../../parts/controls';
import { Callout, Dialog, Markdown } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import { progress } from '../../shell/names';
import { goalLabel } from '../board/model';
import { BulkExecutionControls, useExecution } from './ExecutionControls';
import { bulkExecutionNext, stamp, taskLabel, taskStatus } from './labels';
import type { ExecutionControl, Goal, TaskTarget } from './types';
import { useGoalDetail, useOwnedDraft } from './useTaskDetail';
import type { DetailOptions, DraftSnapshot, GoalDetail } from './useTaskDetail';
import type { OpenTask } from './OverviewTab';
import './content.css';

type ContentGoal = GoalDetail & { summary?: string; status?: Status; issue?: number; execution?: ExecutionControl; prefix?: string };
type GoalAction = 'close' | 'revert';
type Draft = ReturnType<typeof useOwnedDraft>;
type Plan = { action: GoalAction; goal: ContentGoal; draft: DraftSnapshot };
type WriteState = { busy?: boolean; error?: string; result?: string };
const ownerKey = (target: Pick<Goal, 'project' | 'id'>) => JSON.stringify([target.project, target.id]);
const actionName = (action: GoalAction) => action === 'close' ? t('Goal 닫기') : t('Goal 되돌리기');
const contentLabel = (goal: ContentGoal) => [goalLabel(goal, [{ id: goal.project, prefix: goal.prefix }]), goal.title].filter(Boolean).join(' | ');
function eligible(goal: ContentGoal | undefined, action: GoalAction) {
  if (!goal || goal.compare) return false;
  if (action === 'close') return goal.status !== 'done' && goal.status !== 'closed';
  return goal.status === 'done' || goal.status === 'closed' && goal.tasks.some(task => task.status === 'done');
}
function GoalCommand({ action, goal, draft, busy, send }: {
  action: GoalAction; goal?: ContentGoal; draft: Draft; busy: boolean; send: (plan: Plan) => void;
}) {
  const [plan, setPlan] = useState<Plan | null>(null), confirmed = useRef(false);
  const allowed = eligible(goal, action);
  const current = !!goal && !!plan && ownerKey(goal) === ownerKey(plan.goal) && allowed;
  return <Dialog title={actionName(action)} isOpen={!!plan}
    trigger={<SmallLabelButton variant="danger" hidden={!allowed} isDisabled={busy}>{actionName(action)}</SmallLabelButton>}
    onOpenChange={open => {
      if (!open) { setPlan(null); return; }
      if (!goal) return;
      confirmed.current = false; setPlan({ action, goal, draft: draft.capture() });
    }}
    description={plan ? `${plan.goal.project} · ${contentLabel(plan.goal)} · ${actionName(action)}` : ''}
    footer={close => <><Button autoFocus onPress={close}>{t('취소')}</Button>
      <Button variant="dangerConfirm" isDisabled={!current || busy} onPress={() => {
        if (!plan || !current || busy || confirmed.current) return;
        confirmed.current = true; close(); send(plan);
      }}>{actionName(action)}</Button></>}>
    {action === 'revert' ? <p>{t('이 Goal의 착륙한 변경을 되돌리는 Goal을 등록하고 시작할까요?')}</p> : <>
      <ul>{plan?.goal.tasks.filter(task => task.status !== 'done').map(task => <li key={task.id}>
        {taskLabel(task)} → {t('닫힘')}
      </li>)}</ul><p className="detail-user-text">{plan?.draft.value}</p>
    </>}
    {!current && <Callout kind="warning">{t('대상을 찾을 수 없습니다.')}</Callout>}
  </Dialog>;
}
function GoalWrites({ goal, target, draft }: { goal?: ContentGoal; target: Pick<Goal, 'project' | 'id'>; draft: Draft }) {
  const api = useApi(), key = ownerKey(target), pending = useRef(new Set<string>());
  const [states, setStates] = useState<Record<string, WriteState>>({});
  const state = states[key] ?? {};
  const send = async (plan: Plan) => {
    const owner = ownerKey(plan.goal);
    if (pending.current.has(owner)) return;
    pending.current.add(owner);
    const update = (value: WriteState) => setStates(before => ({ ...before, [owner]: value }));
    update({ busy: true });
    try {
      const body = plan.action === 'close' ? { goal: plan.goal.id, reason: plan.draft.value } : { goal: plan.goal.id };
      const response = await api.post<{ message: string }>(`/goal/${plan.action}`, body, { project: plan.goal.project, form: true });
      if (plan.action === 'close') draft.commit(plan.draft);
      update({ result: plan.action === 'revert' ? t('되돌림 Goal {0} 시작을 요청했습니다.', response.message.trim()) : response.message });
    } catch (failure) { update({ error: failure instanceof Error ? failure.message : String(failure) }); }
    finally { pending.current.delete(owner); }
  };
  return <section className="detail-goal-writes" hidden={!goal}>
    <div hidden={!eligible(goal, 'close') && !draft.value}>
      <MultilineInput label={t('Goal 닫기 사유')} placeholder={t('사유')} value={draft.value} onChange={draft.setValue} />
    </div>
    <div className="detail-content-actions">{(['close', 'revert'] as const).map(action => <GoalCommand key={action} action={action}
      goal={goal} draft={draft} busy={!!state.busy} send={plan => { void send(plan); }} />)}</div>
    {state.busy && <p role="status">{t('요청 중…')}</p>}
    {state.error && <Callout kind="error">{state.error}</Callout>}
    {state.result && <p role="status">{state.result}</p>}
  </section>;
}
function issueAddress(repo: unknown, issue?: number) {
  if (!issue || typeof repo !== 'string' || !repo.startsWith('https://')) return;
  try {
    const url = new URL(repo);
    if (url.username || url.password) return;
    return repo.replace(/\/$/, '') + '/issues/' + issue;
  } catch { return; }
}
function GoalContent({ goal, selected, onOpenTask }: { goal: ContentGoal; selected?: TaskTarget; onOpenTask: OpenTask }) {
  const owner = useExecution();
  const repo = useDataSelector(state => state.sources[goal.project]?.project?.repo);
  const issue = issueAddress(repo, goal.issue);
  const execution = goal.execution as ExecutionControl | undefined;
  const next = bulkExecutionNext(goal.tasks.map(task => owner.decorate({ ...task, project: goal.project, execution_control: execution })));
  return <>
    <h2>{contentLabel(goal)}</h2>
    <Markdown text={goal.summary} project={goal.project} scope={`goal-summary/${goal.id}`} />
    <div className="detail-content-actions">
      {goal.status && <StatusIndicator status={goal.status} />}
      {!!goal.issue && (issue ? <a href={issue} target="_blank" rel="noopener noreferrer">issue #{goal.issue}</a> : <span>issue #{goal.issue}</span>)}
      <span>{progress(goal.tasks.length, goal.tasks.filter(task => task.status === 'done').length)}</span>
      {!['done', 'closed'].includes(goal.status ?? '') && <BulkExecutionControls name={contentLabel(goal)} next={next}
        target={{ project: goal.project, goal: goal.id, compare: goal.compare, execution_scope: 'goal', execution_control: goal.execution }} />}
    </div>
    <DataTable label="Task" widthKey="detail-goal-tasks" room="task" saved={['status']} selectionMode="single"
      selectedKeys={selected?.project === goal.project && selected.goal === goal.id ? new Set([selected.id]) : new Set()}
      onRowAction={id => onOpenTask({ project: goal.project, goal: goal.id, id: String(id) })}
      columns={[
        { id: 'task', label: 'Task', minWidth: 240, rowHeader: true, render: task => <SmallLabelButton
          onPress={() => onOpenTask({ project: goal.project, goal: goal.id, id: task.id })}>
          {task.status === 'done' ? '[x]' : '[ ]'} {taskLabel(task)}</SmallLabelButton> },
        { id: 'status', label: t('상태'), minWidth: 80, render: task => <StatusIndicator status={taskStatus(task)} /> },
      ]} items={goal.tasks.map(task => ({ id: task.id, textValue: taskLabel(task), value: task }))} emptyState={t('Task가 없습니다.')} />
    <Markdown text={goal.design || goal.spec} project={goal.project} scope={`goal-spec/${goal.id}`} />
  </>;
}
export function GoalTab({ target, onOpenTask, selected, active = true, refreshToken = 0 }: {
  target: Pick<Goal, 'project' | 'id'>; selected?: TaskTarget; onOpenTask: OpenTask;
} & DetailOptions) {
  const read = useGoalDetail(target, { active, refreshToken });
  const draft = useOwnedDraft(ownerKey(target));
  const prefix = useProjectPrefix(target.project);
  const goal = read.data && { ...read.data, prefix };
  return <div className="detail-content">
    {read.loading && <p role="status">{t('Goal 불러오는 중…')}</p>}
    {read.refreshing && <p role="status">{t('새로고침 중')}</p>}
    {read.error && <Callout kind="error">{t('Goal을 불러오지 못했습니다. 탭을 다시 선택하세요.')} · {read.error.message}</Callout>}
    {read.error && read.updatedAt && <p>{t('마지막 확인 {0}', stamp(new Date(read.updatedAt).toISOString()))}</p>}
    {goal && <GoalContent goal={goal} onOpenTask={onOpenTask} selected={selected} />}
    <GoalWrites target={target} goal={goal} draft={draft} />
  </div>;
}
