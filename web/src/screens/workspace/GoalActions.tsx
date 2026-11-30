import { useCallback, useEffect, useRef, useState } from 'react';
import type { RefObject } from 'react';
import { Button as AstryxButton } from '@astryxdesign/core/Button';
import { t } from '../../app/language';
import { useApi, useDataSelector } from '../../data';
import { Button, Icon, IconButton, MultilineInput } from '../../parts/controls';
import { Callout, Menu, ModalDialog, SourceBox } from '../../parts/surfaces';
import { useExecution } from '../detail/ExecutionControls';
import { bulkSentence } from '../detail/labels';
import type { ExecutionControl, ExecutionTarget } from '../detail/types';
import { useOwnedDraft } from '../detail/useTaskDetail';
import type { GoalDetail, TaskRow } from '../detail/useTaskDetail';
import type { WorkspaceTarget } from './types';

type Action = 'start' | 'stop' | 'close' | 'revert' | 'card';
const label = (action: Action) => ({ start: t('시작'), stop: t('일시정지'), close: t('Goal 닫기'),
  revert: t('Goal 되돌리기'), card: t('Goal 카드 보기') })[action];
function available(compare: boolean, status: string | undefined, tasks: readonly TaskRow[], action: Action) {
  if (action === 'card') return true;
  if (!status || compare) return false;
  if (action === 'revert') return status === 'done' || status === 'closed' && tasks.some(task => task.status === 'done');
  return status !== 'done' && status !== 'closed';
}
function ActionBody({ action, goal, target, reason, goalCode }: { action: Action; goal?: GoalDetail; target: { project: string; goal: string };
  reason: ReturnType<typeof useOwnedDraft>; goalCode?: string }) {
  const ref: ExecutionTarget = { ...target, execution_scope: 'goal' };
  const name = [goalCode, goal?.title].filter(Boolean).join(' · ');
  return <><p data-user>{[target.project, name].filter(Boolean).join(' · ')}</p>
    {action === 'card' && (goal ? <SourceBox text={JSON.stringify(goal, null, 2)} format="code" /> : <p>{t('미확인')}</p>)}
    {(action === 'start' || action === 'stop') && <p>{bulkSentence(ref, String(goal?.title ?? goalCode ?? ''), action)}</p>}
    {action === 'revert' && <p>{t('이 Goal의 착륙한 변경을 되돌리는 Goal을 등록하고 시작할까요?')}</p>}
    {action === 'close' && <><p>{t('미완료 Task를 닫습니다. 착륙한 변경은 남습니다.')}</p>
      <MultilineInput label={t('Goal 닫기 사유')} value={reason.value} onChange={reason.setValue} /></>}
  </>;
}
function needsExecution(action: Action) { return action === 'start' || action === 'stop'; }
function menuItems(compare: boolean, next: Action, status: string | undefined, tasks: readonly TaskRow[], busy: boolean, control?: ExecutionControl) {
  const actions: Action[] = [next, 'close', 'revert', 'card'];
  return actions.filter(action => available(compare, status, tasks, action)).map(action => ({ id: action, label: label(action),
    isDisabled: busy || needsExecution(action) && !control?.available, danger: action === 'close' || action === 'revert' }));
}
export type GoalActionProps = { target: Extract<WorkspaceTarget, { kind: 'goal' }>; goal?: GoalDetail; compare?: boolean; label?: string; status?: string; tasks: readonly TaskRow[] };
export function useGoalActions({ target, goal, compare, status, tasks }: GoalActionProps) {
  const api = useApi(), execution = useExecution();
  const isCompare = Boolean(compare || goal?.compare || tasks.some(task => task.compare));
  const control = useDataSelector(useCallback(
    state => state.sources[target.project]?.execution as ExecutionControl | undefined,
    [target.project],
  ));
  const ref: ExecutionTarget = { project: target.project, goal: target.goal, compare: isCompare, execution_scope: 'goal', execution_control: control };
  const view = execution.decorate(ref);
  const owner = JSON.stringify([target.project, target.goal]);
  const reason = useOwnedDraft(owner), trigger = useRef<HTMLButtonElement>(null), primaryTrigger = useRef<HTMLButtonElement>(null);
  const returnTrigger = useRef<HTMLButtonElement | null>(null), pending = useRef(false);
  const restore = useRef(false);
  const [plan, setPlan] = useState<{ owner: string; action: Action }>();
  const [result, setResult] = useState<{ owner: string; text?: string; error?: string }>({ owner });
  const [busy, setBusy] = useState(false);
  const action = plan?.action ?? 'card', current = plan?.owner === owner;
  const allowed = current && available(isCompare, status, tasks, action) && !view.execution_busy && !busy
    && (!needsExecution(action) || !!control?.available);
  const next: Action = tasks.some(task => task.execution?.selected || task.execution?.active) ? 'stop' : 'start';
  useEffect(() => {
    if (plan || !restore.current) return;
    restore.current = false;
    (returnTrigger.current ?? trigger.current)?.focus({ preventScroll: true });
    returnTrigger.current = null;
  }, [plan]);
  const openAction = (chosen: Action, opener: RefObject<HTMLButtonElement | null>) => {
    returnTrigger.current = opener.current;
    setResult({ owner });
    setPlan({ owner, action: chosen });
  };
  const close = () => { restore.current = true; setPlan(undefined); };
  async function send() {
    if (!allowed || pending.current) return;
    pending.current = true; setBusy(true); setResult({ owner });
    try {
      if (action === 'start' || action === 'stop') { await execution.command(ref, action); close(); }
      else {
        const sent = reason.capture();
        const response = await api.post<{ message: string }>(`/goal/${action}`,
          action === 'close' ? { goal: target.goal, reason: sent.value } : { goal: target.goal }, { project: target.project, form: true });
        if (action === 'close') reason.commit(sent);
        setResult({ owner, text: action === 'revert' ? t('되돌림 Goal {0} 시작을 요청했습니다.', response.message.trim()) : response.message }); close();
      }
    } catch (error) { setResult({ owner, error: String((error as Error).message) }); }
    finally { pending.current = false; setBusy(false); }
  }
  return {
    action, current, allowed, isCompare, next, status, tasks, close, send,
    trigger, primaryTrigger, openAction, reason, plan, result, owner, busy, view, control,
  };
}
export type GoalActionsState = ReturnType<typeof useGoalActions>;

export function GoalActionControls({ state, className = 'workspace-goal-actions' }: {
  state: GoalActionsState; className?: string;
}) {
  const { isCompare, next, status, tasks, busy, view, control, trigger, primaryTrigger, openAction } = state;
  const showPrimary = available(isCompare, status, tasks, next);
  const primaryDisabled = busy || view.execution_busy || !control?.available;
  return <div className={className}>
    {showPrimary && (
      <AstryxButton
        ref={primaryTrigger}
        variant="secondary"
        size="sm"
        icon={<Icon name={next === 'start' ? 'play' : 'pause'} />}
        label={label(next)}
        isDisabled={primaryDisabled}
        onClick={() => openAction(next, primaryTrigger)}
      />
    )}
    <Menu label={t('Goal 메뉴')} trigger={<IconButton ref={trigger} icon="more" label={t('Goal 메뉴')} />}
      items={menuItems(isCompare, next, status, tasks, busy || view.execution_busy, control)}
      onAction={action => openAction(action as Action, trigger)} />
  </div>;
}

export function GoalActionFeedback({ state }: { state: GoalActionsState }) {
  const { view, result, owner } = state;
  return <>
    {view.execution_error && <Callout kind="error">{view.execution_error}</Callout>}
    {result.owner === owner && result.text && <p role="status">{result.text}</p>}
  </>;
}

export function GoalActionDialog({ state, target, goal, goalCode }: {
  state: GoalActionsState;
  target: Extract<WorkspaceTarget, { kind: 'goal' }>;
  goal?: GoalDetail;
  goalCode?: string;
}) {
  const { action, current, allowed, close, send, reason, plan, result, owner, busy } = state;
  return <ModalDialog title={label(action)} isOpen={!!plan} onOpenChange={open => { if (!open && !busy) close(); }}
    isKeyboardDismissDisabled={busy} footer={action === 'card' ? <Button onPress={close}>{t('닫기')}</Button> : <>
      <Button autoFocus isDisabled={busy} onPress={close}>{t('취소')}</Button>
      <Button variant="dangerConfirm" isDisabled={!allowed} isBusy={busy} onPress={() => { void send(); }}>{label(action)}</Button></>}>
    <ActionBody action={action} goal={goal} target={target} reason={reason} goalCode={goalCode} />
    {result.owner === owner && result.error && <Callout kind="error">{result.error}</Callout>}
    {!current && <Callout kind="warning">{t('대상을 찾을 수 없습니다.')}</Callout>}
  </ModalDialog>;
}

export function GoalActions(props: GoalActionProps) {
  const state = useGoalActions(props);
  return <>
    <GoalActionControls state={state} />
    <GoalActionFeedback state={state} />
    <GoalActionDialog state={state} target={props.target} goal={props.goal} goalCode={props.label} />
  </>;
}
