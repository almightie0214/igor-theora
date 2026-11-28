import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import type { ReactElement, ReactNode } from 'react';
import { Tooltip, TooltipTrigger } from 'react-aria-components';
import { t } from '../../app/language';
import { useConsoleData } from '../../data/context';
import type { ConsoleState, ConsoleStore } from '../../data/store';
import type { Row, SourceSnapshot } from '../../data/types';
import { reconcile } from '../../data/merge';
import { Button, IconButton, SmallLabelButton } from '../../parts/controls';
import { Callout, Dialog } from '../../parts/surfaces';
import { actionLabel, bulkDescription, bulkSentence, groupOutcomeText, groupSentence, statusName, taskAction, taskDescription, taskEnded, taskExecutable, taskExecutionName, taskLabel, taskStatus } from './labels';
import { ExecutionController } from './execution';
import type { ExecutionAction, ExecutionControl, ExecutionTarget, GroupStatus, Task, TaskTarget } from './types';
import './execution.css';

const ExecutionContext = createContext<ExecutionController | null>(null);
const ViewActiveContext = createContext(true);
const noopSubscribe = () => () => {};
export function ViewVisibility({ active, children }: { active: boolean; children: ReactNode }) {
  return <ViewActiveContext value={active}>{children}</ViewActiveContext>;
}
export function useViewActive() { return useContext(ViewActiveContext); }

function createActiveCache<T>() {
  let prevStore: ConsoleStore | undefined;
  let prevValue: T | undefined;
  let has = false;
  return (store: ConsoleStore, select: (state: ConsoleState) => T, visible: boolean): T => {
    if (!visible && has && prevStore === store) return prevValue as T;
    prevStore = store; prevValue = select(store.getSnapshot()); has = true;
    return prevValue;
  };
}
export function useActiveSelector<T>(select: (state: ConsoleState) => T, enabled = true): T {
  const store = useConsoleData(), visible = useViewActive(), active = visible && enabled;
  const [read] = useState(createActiveCache<T>);
  const subscribe = useCallback((listener: () => void) => (active ? store.subscribe(listener) : noopSubscribe()), [store, active]);
  const snapshot = useCallback(() => read(store, select, visible), [read, store, select, visible]);
  return useSyncExternalStore(subscribe, snapshot, snapshot);
}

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
export function useExecutionController() {
  const owner = useContext(ExecutionContext);
  if (!owner) throw new Error('ExecutionProvider is required');
  return owner;
}
export function useExecution() {
  const owner = useExecutionController();
  useSyncExternalStore(owner.subscribe, owner.getSnapshot, owner.getSnapshot);
  return owner;
}
const sourceTaskIndexCache = new WeakMap<SourceSnapshot, ReadonlyMap<string, Row>>();
const rowRefKey = (goal: string | undefined, id: string | undefined) => JSON.stringify([goal ?? '', id ?? '']);
const hasRows = (source: SourceSnapshot | undefined) => Boolean(source && (source.tasks || source.graph_tasks));

function sourceTaskIndex(source: SourceSnapshot): ReadonlyMap<string, Row> {
  let index = sourceTaskIndexCache.get(source);
  if (!index) {
    const map = new Map<string, Row>();
    for (const row of source.tasks ?? []) map.set(rowRefKey(row.goal, row.id), row);
    for (const row of source.graph_tasks ?? []) {
      const key = rowRefKey(row.goal, row.id);
      map.set(key, reconcile(map.get(key), row));
    }
    index = map;
    sourceTaskIndexCache.set(source, index);
  }
  return index;
}
function sourceTask(source: SourceSnapshot | undefined, ref: ExecutionTarget) {
  return source ? sourceTaskIndex(source).get(rowRefKey(ref.goal, ref.id)) : undefined;
}
export function latestExecutableTask(store: ConsoleStore, ref: TaskTarget): Task | undefined {
  const source = store.getSnapshot().sources[ref.project];
  const row = sourceTask(source, ref);
  if (!row) return;
  const task = { ...row, project: ref.project, execution_control: source?.execution } as Task;
  return task.closed || taskEnded(task) || !!task.compare ? undefined : task;
}
function sourceGoalCompare(source: SourceSnapshot | undefined, target: ExecutionTarget) {
  return target.execution_scope === 'goal' && target.goal
    ? Boolean(target.compare || source?.goals?.find(goal => goal.id === target.goal)?.compare)
    : undefined;
}
function targetFromState<T extends ExecutionTarget>(state: ConsoleState, target: T, precomputed?: Row) {
  const source = state.sources[target.project];
  const isTask = !target.execution_scope || target.execution_scope === 'task';
  const row = isTask ? (precomputed !== undefined ? precomputed : sourceTask(source, target)) : undefined;
  const missing = Boolean(isTask && hasRows(source) && !row);
  const name = (target as ExecutionTarget & { project_name?: string }).project_name;
  const compare = sourceGoalCompare(source, target);
  return { ...target, ...row, project: target.project, missing,
    ...(name === undefined ? {} : { project_name: name }),
    ...(compare === undefined ? {} : { compare }),
    execution_control: source?.execution as ExecutionControl | undefined ?? target.execution_control };
}
type TargetSnapshot<T extends ExecutionTarget> = ReturnType<typeof targetFromState<T>>;
function createTargetReader<T extends ExecutionTarget>() {
  let prevTarget: T | null = null;
  let prevSource: SourceSnapshot | undefined;
  let prevRow: Row | undefined;
  let prevCompare: boolean | undefined;
  let prevExecution: SourceSnapshot['execution'];
  let prevResult: TargetSnapshot<T> | null = null;
  return (state: ConsoleState, target: T | null): TargetSnapshot<T> | null => {
    if (!target) return null;
    const sameInput = prevTarget === target && prevResult !== null;
    const source = state.sources[target.project];
    if (sameInput && prevSource === source) return prevResult;
    const isTask = !target.execution_scope || target.execution_scope === 'task';
    const row = isTask ? sourceTask(source, target) : undefined;
    const compare = sourceGoalCompare(source, target);
    const execution = source?.execution;
    if (sameInput && prevRow === row && prevCompare === compare && prevExecution === execution && hasRows(source) === hasRows(prevSource)) {
      prevSource = source;
      return prevResult;
    }
    prevTarget = target; prevSource = source; prevRow = row; prevCompare = compare; prevExecution = execution;
    prevResult = targetFromState(state, target, row);
    return prevResult;
  };
}
function useTarget<T extends ExecutionTarget>(target: T): TargetSnapshot<T>;
function useTarget<T extends ExecutionTarget>(target: T | null): TargetSnapshot<T> | null;
function useTarget<T extends ExecutionTarget>(target: T | null): TargetSnapshot<T> | null {
  const [read] = useState(createTargetReader<T>);
  const select = useCallback((state: ConsoleState) => read(state, target), [read, target]);
  return useActiveSelector(select, Boolean(target));
}
function ExecutionButton({ label, name, description, action, startIcon = 'play', disabled, busy, compact, hidden }: {
  label: string; name: string; description?: string; action: ExecutionAction; startIcon?: 'play' | 'playall';
  disabled: boolean; busy: boolean; compact?: boolean; hidden?: boolean;
}) {
  const props = { isDisabled: disabled, isBusy: busy, 'aria-description': description, hidden };
  if (compact) return <IconButton {...props} size="small" label={name} icon={action === 'stop' ? 'pause' : startIcon} />;
  return <SmallLabelButton {...props} aria-label={name}>{label}</SmallLabelButton>;
}
type BulkTarget = ExecutionTarget & { execution_scope: 'goal' | 'project' };
type ConfirmationTarget = Task | BulkTarget;
function confirmationReason(owner: ExecutionController, current: ConfirmationTarget & { missing: boolean }, action: string) {
  if (current.missing || bulkExcluded(current)) return t('대상을 찾을 수 없습니다.');
  if (!current.execution_control?.available) return t('실행 제어를 사용할 수 없습니다.');
  if (current.execution?.stopping) return t('일시정지 확인을 기다리는 중입니다.');
  if (owner.decorate(current).execution_busy) return t('이미 진행 중인 요청이 있습니다.');
  if ('status' in current && (!taskExecutable(current) || action === 'restart' && current.status !== 'blocked')) {
    return t('실행 제어 불가') + ' · ' + statusName(taskStatus(current));
  }
  return '';
}
type ConfirmationPlan = { target: ConfirmationTarget; action: 'start' | 'stop' | 'restart'; title: string; description: string };
function ConfirmedCommand({ trigger, target, action, title, description, requiresConfirmation = true }: ConfirmationPlan & {
  trigger: ReactElement; requiresConfirmation?: boolean;
}) {
  const owner = useExecution(), store = useConsoleData();
  const [plan, setPlan] = useState<ConfirmationPlan | null>(null);
  const fresh = useTarget(plan?.target ?? null);
  const reason = plan && fresh ? confirmationReason(owner, fresh, plan.action) : '';
  const confirmed = useRef(false);
  const confirm = (close: () => void) => {
    if (!plan || confirmed.current) return;
    const current = targetFromState(store.getSnapshot(), plan.target);
    if (confirmationReason(owner, current, plan.action)) return;
    confirmed.current = true; close();
    void owner.command(current, plan.action);
  };
  const openChange = (open: boolean) => {
    if (!open) { setPlan(null); return; }
    if (!requiresConfirmation) { void owner.command(target, action); return; }
    confirmed.current = false; setPlan({ target: { ...target }, action, title, description });
  };
  return <Dialog trigger={trigger} isOpen={!!plan} title={plan?.title ?? title} description={plan?.description ?? description}
    onOpenChange={openChange}
    footer={close => <><Button autoFocus onPress={close}>{t('취소')}</Button>
      <Button variant="dangerConfirm" isDisabled={!!reason} onPress={() => confirm(close)}>{actionLabel(plan?.action ?? action)}</Button></>}>
    {reason && <Callout kind="warning">{reason}</Callout>}
  </Dialog>;
}
const bulkExcluded = (target: ExecutionTarget) => target.execution_scope === 'goal' && !!target.compare;
function ExecutionFeedback({ error, note }: { error: string; note?: string }) {
  return <>{note && <small>{note}</small>}{error && <small role="status" className="detail-execution-error">{error}</small>}</>;
}
function taskNote(task: Task) {
  if (task.execution?.stopping) return t('일시정지 확인 대기');
  return task.execution_control?.available ? '' : t('실행 제어 불가');
}

export function TaskExecutionControls({ task, compact = false }: { task: Task; compact?: boolean }) {
  const owner = useExecution(), current = useTarget(task), view = owner.decorate(current);
  const visible = !current.missing && taskExecutable(current);
  const stopping = !!current.execution?.stopping, waiting = view.execution_busy && !stopping;
  const action = taskAction(current, view);
  const label = stopping ? t('일시정지 중…') : actionLabel(action);
  const name = taskExecutionName(current, label, waiting);
  const description = taskDescription(action);
  const button = <ExecutionButton label={label} name={name} description={description} action={action} compact={compact} hidden={!visible}
    disabled={stopping || view.execution_busy || !current.execution_control?.available} busy={stopping || view.execution_busy} />;
  return <span className="detail-execution">
    <ConfirmedCommand trigger={button} target={current} action={action} title={label} requiresConfirmation={action === 'restart'}
      description={[taskLabel(current), description].filter(Boolean).join(' · ')} />
    {visible && <ExecutionFeedback note={taskNote(current)} error={view.execution_error} />}
  </span>;
}
function AutomaticStartControl({ target, name, disabled, busy }: {
  target: ExecutionTarget; name: string; disabled: boolean; busy: boolean;
}) {
  const owner = useExecution();
  const label = t('자동시작 {0}', target.execution_control?.auto_start ? 'ON' : 'OFF');
  const tip = t('기본 OFF · ON 이후 새 등록만 포함 (기존 작업 소급 시작 안 함)');
  return <TooltipTrigger delay={300} closeDelay={0}>
    <SmallLabelButton isDisabled={disabled} isBusy={busy} aria-label={name + ' · ' + label}
      aria-pressed={!!target.execution_control?.auto_start} aria-description={tip}
      onPress={() => { void owner.command(target, 'auto'); }}>{label}</SmallLabelButton>
    <Tooltip className="control-tooltip" placement="top" offset={6}>{tip}</Tooltip>
  </TooltipTrigger>;
}
export function BulkExecutionControls({ target, name, next = 'start', auto = false, compact = false }: {
  target: BulkTarget; name: string; next?: 'start' | 'stop'; auto?: boolean; compact?: boolean;
}) {
  const owner = useExecution(), current = useTarget(target), view = owner.decorate(current);
  const visible = !!current.execution_control?.available && !bulkExcluded(current);
  const action = view.execution_pending === 'start' || view.execution_pending === 'stop' ? view.execution_pending : next;
  const label = action === 'stop' ? t('전체 일시정지') : t('전체 시작');
  const busy = view.execution_pending === action;
  return <span className="detail-execution">
    <ConfirmedCommand title={label} target={current} action={action} description={bulkSentence(current, name, action)}
      trigger={<ExecutionButton label={label} name={name + ' · ' + label + (busy ? t(' 요청 중…') : '')}
        description={bulkDescription(current.execution_scope, action)} startIcon="playall"
        action={action} disabled={view.execution_busy} busy={busy} compact={compact} hidden={!visible} />}
      />
    {auto && visible && <AutomaticStartControl target={current} name={name} disabled={view.execution_busy} busy={view.execution_pending === 'auto'} />}
    {visible && <ExecutionFeedback error={view.execution_error} />}
  </span>;
}

/** The calling screen chooses members; execution owns the fixed confirmation,
 * reservation, per-source requests and partial outcome, not board filtering. */
export function GroupExecutionControls({ targets, action, status }: {
  targets: readonly TaskTarget[]; action: 'start' | 'stop'; status: GroupStatus;
}) {
  const store = useConsoleData(), owner = useExecution();
  const [plan, setPlan] = useState({ targets: [...targets], action, status });
  const [busy, setBusy] = useState(false), [result, setResult] = useState('');
  const pending = useRef(false);
  const label = actionLabel(action);
  const send = async (close: () => void) => {
    if (pending.current) return;
    pending.current = true; setBusy(true); setResult('');
    try {
      const outcome = await owner.commandGroup(plan.targets, plan.action, ref => latestExecutableTask(store, ref));
      setResult(groupOutcomeText(plan.action, outcome).text); close();
    } finally { pending.current = false; setBusy(false); }
  };
  return <span className="detail-execution">
    <Dialog title={actionLabel(plan.action)} description={groupSentence(plan.action, plan.targets.length, plan.status)}
      onOpenChange={open => { if (open) setPlan({ targets: targets.map(ref => ({ ...ref })), action, status }); }}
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
