import { createContext, useContext, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import type { ReactElement, ReactNode } from 'react';
import { t } from '../../app/language';
import { useConsoleData, useDataSelector } from '../../data/context';
import type { ConsoleState, ConsoleStore } from '../../data/store';
import type { SourceSnapshot } from '../../data/types';
import { mergeRows } from '../../data/merge';
import { Button, IconButton, SmallLabelButton } from '../../parts/controls';
import { Dialog } from '../../parts/surfaces';
import { actionLabel, bulkSentence, groupOutcomeText, groupSentence, taskAction, taskDescription, taskEnded, taskExecutable, taskExecutionName, taskLabel } from './labels';
import { ExecutionController } from './execution';
import type { ExecutionAction, ExecutionControl, ExecutionTarget, Task, TaskTarget } from './types';
import './execution.css';

const ExecutionContext = createContext<ExecutionController | null>(null);
/** Mount once around all execution surfaces, alongside ConsoleDataProvider. */
export function ExecutionProvider({ children }: { children: ReactNode }) {
  const store = useConsoleData();
  const owner = useMemo(() => new ExecutionController(store.api), [store]);
  useEffect(() => {
    const observe = () => Object.entries(store.getSnapshot().sources).forEach(([project, source]) => {
      owner.observe({ project, execution: source.execution as ExecutionControl | undefined });
    });
    observe();
    return store.subscribe(observe);
  }, [store, owner]);
  return <ExecutionContext value={owner}>{children}</ExecutionContext>;
}
export function useExecution() {
  const owner = useContext(ExecutionContext);
  if (!owner) throw new Error('ExecutionProvider is required');
  useSyncExternalStore(owner.subscribe, owner.getSnapshot, owner.getSnapshot);
  return owner;
}
function sourceTask(source: SourceSnapshot | undefined, ref: ExecutionTarget) {
  return mergeRows(source?.tasks ?? [], source?.graph_tasks ?? []).find(row => row.goal === ref.goal && row.id === ref.id);
}
function latestTask(store: ConsoleStore, ref: TaskTarget): Task | undefined {
  const source = store.getSnapshot().sources[ref.project];
  const row = sourceTask(source, ref);
  if (!row) return;
  const task = { ...row, project: ref.project, execution_control: source?.execution } as Task;
  return task.closed || taskEnded(task) || task.goal.startsWith('theora-') ? undefined : task;
}
function useTarget<T extends ExecutionTarget>(target: T): T {
  const select = useMemo(() => (state: ConsoleState) => {
    const source = state.sources[target.project];
    const row = !target.execution_scope || target.execution_scope === 'task' ? sourceTask(source, target) : undefined;
    return { ...target, ...row, project: target.project,
      execution_control: source?.execution as ExecutionControl | undefined ?? target.execution_control };
  }, [target]);
  return useDataSelector(select);
}
function ExecutionButton({ label, name, description, action, disabled, busy, compact, onPress }: {
  label: string; name: string; description?: string; action: ExecutionAction; disabled: boolean; busy: boolean;
  compact?: boolean; onPress?: () => void;
}) {
  const props = { isDisabled: disabled, isBusy: busy, 'aria-description': description, onPress };
  if (compact) return <IconButton {...props} size="small" label={name} icon={action === 'stop' ? 'pause' : 'play'} />;
  return <SmallLabelButton {...props} aria-label={name}>{label}</SmallLabelButton>;
}
function ConfirmedCommand({ trigger, target, action, title, description }: {
  trigger: ReactElement; target: ExecutionTarget; action: 'start' | 'stop' | 'restart'; title: string; description: string;
}) {
  const owner = useExecution(), store = useConsoleData();
  const [plan, setPlan] = useState({ target, action, title, description });
  const confirmed = useRef(false);
  const confirm = (close: () => void) => {
    if (confirmed.current) return;
    confirmed.current = true;
    const control = store.getSnapshot().sources[plan.target.project]?.execution as ExecutionControl | undefined;
    close();
    void owner.command({ ...plan.target, execution_control: control ?? plan.target.execution_control }, plan.action);
  };
  return <Dialog trigger={trigger} title={plan.title} description={plan.description}
    onOpenChange={open => { if (open) { confirmed.current = false; setPlan({ target: { ...target }, action, title, description }); } }}
    footer={close => <><Button autoFocus onPress={close}>{t('취소')}</Button>
      <Button variant="dangerConfirm" onPress={() => confirm(close)}>{actionLabel(plan.action)}</Button></>}>
    {null}
  </Dialog>;
}
const bulkExcluded = (target: ExecutionTarget) => target.execution_scope === 'goal' && !!target.goal?.startsWith('theora-');
function ExecutionFeedback({ error, note }: { error: string; note?: string }) {
  return <>{note && <small>{note}</small>}{error && <small role="status" className="detail-execution-error">{error}</small>}</>;
}
function taskNote(task: Task) {
  if (task.execution?.stopping) return t('일시정지 확인 대기');
  return task.execution_control?.available ? '' : t('실행 제어 불가');
}

export function TaskExecutionControls({ task, compact = false }: { task: Task; compact?: boolean }) {
  const owner = useExecution(), current = useTarget(task), view = owner.decorate(current);
  if (!taskExecutable(current)) return null;
  const stopping = !!current.execution?.stopping, waiting = view.execution_busy && !stopping;
  const action = taskAction(current, view);
  const label = stopping ? t('일시정지 중…') : actionLabel(action);
  const name = taskExecutionName(current, label, waiting);
  const description = taskDescription(action);
  const button = <ExecutionButton label={label} name={name} description={description} action={action} compact={compact}
    disabled={stopping || view.execution_busy || !current.execution_control?.available} busy={stopping || view.execution_busy}
    onPress={action === 'restart' ? undefined : () => { void owner.command(current, action); }} />;
  return <span className="detail-execution">
    {action === 'restart' ? <ConfirmedCommand trigger={button} target={current} action={action} title={label}
      description={taskLabel(current) + ' · ' + description} /> : button}
    <ExecutionFeedback note={taskNote(current)} error={view.execution_error} />
  </span>;
}
export function BulkExecutionControls({ target, name, next = 'start', auto = false, compact = false }: {
  target: ExecutionTarget & { execution_scope: 'goal' | 'project' }; name: string; next?: 'start' | 'stop'; auto?: boolean; compact?: boolean;
}) {
  const owner = useExecution(), current = useTarget(target), view = owner.decorate(current);
  if (!current.execution_control?.available || bulkExcluded(current)) return null;
  const action = view.execution_pending === 'start' || view.execution_pending === 'stop' ? view.execution_pending : next;
  const label = action === 'stop' ? t('전체 일시정지') : t('전체 시작');
  const busy = view.execution_pending === action;
  const autoLabel = t('자동시작 {0}', current.execution_control.auto_start ? 'ON' : 'OFF');
  return <span className="detail-execution">
    <ConfirmedCommand title={label} target={current} action={action} description={bulkSentence(current, name, action)}
      trigger={<ExecutionButton label={label} name={name + ' · ' + label + (busy ? t(' 요청 중…') : '')}
        action={action} disabled={view.execution_busy} busy={busy} compact={compact} />}
      />
    {auto && <SmallLabelButton isDisabled={view.execution_busy} isBusy={view.execution_pending === 'auto'}
      aria-label={name + ' · ' + autoLabel} aria-pressed={!!current.execution_control.auto_start}
      aria-description={t('기본 OFF · ON 이후 새 등록만 포함 (기존 작업 소급 시작 안 함)')}
      onPress={() => { void owner.command(current, 'auto'); }}>{autoLabel}</SmallLabelButton>}
    <ExecutionFeedback error={view.execution_error} />
  </span>;
}

/** The calling screen chooses members; execution owns the fixed confirmation,
 * reservation, per-source requests and partial outcome, not board filtering. */
export function GroupExecutionControls({ targets, action }: { targets: readonly TaskTarget[]; action: 'start' | 'stop' }) {
  const store = useConsoleData(), owner = useExecution();
  const [plan, setPlan] = useState({ targets: [...targets], action });
  const [busy, setBusy] = useState(false), [result, setResult] = useState('');
  const pending = useRef(false);
  const label = actionLabel(action);
  const send = async (close: () => void) => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setResult('');
    try {
      const outcome = await owner.commandGroup(plan.targets, plan.action, ref => latestTask(store, ref));
      setResult(groupOutcomeText(plan.action, outcome).text); close();
    } finally { pending.current = false; setBusy(false); }
  };
  return <span className="detail-execution">
    <Dialog title={actionLabel(plan.action)} description={groupSentence(plan.action, plan.targets.length)}
      onOpenChange={open => { if (open) setPlan({ targets: targets.map(ref => ({ ...ref })), action }); }}
      trigger={<SmallLabelButton isDisabled={!targets.length || busy} isBusy={busy}>{label}</SmallLabelButton>}
      isKeyboardDismissDisabled={busy} footer={close => <>
        <Button autoFocus isDisabled={busy} onPress={close}>{t('취소')}</Button>
        <Button variant="dangerConfirm" isBusy={busy} onPress={() => { void send(close); }}>{actionLabel(plan.action)}</Button>
      </>}>
      <ul>{plan.targets.map(ref => <li key={JSON.stringify(ref)}>{ref.project} · {ref.goal}/{ref.id}</li>)}</ul>
    </Dialog>
    {result && <small role="status">{result}</small>}
  </span>;
}
