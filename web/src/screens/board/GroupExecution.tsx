import { createContext, memo, useCallback, useContext, useEffect, useRef, useState } from 'react';
import type { RefObject } from 'react';
import { Tooltip, TooltipTrigger } from 'react-aria-components';
import { t } from '../../app/language';
import { useConsoleData } from '../../data';
import { Button, SmallLabelButton } from '../../parts/controls';
import { Callout, ModalDialog } from '../../parts/surfaces';
import { statusName } from '../../shell/names';
import { focusReady, focusVisible } from '../../shell/ScreenRegion';
import { latestExecutableTask, useExecution, useExecutionController } from '../detail/ExecutionControls';
import type { ExecutionController } from '../detail/execution';
import { executionExcluded, groupOutcomeText, groupReason, groupSentence, groupVerb, taskExecutionOn, taskLabel } from '../detail/labels';
import type { GroupResult, GroupStatus } from '../detail/types';
import { taskStatus } from './model';
import type { Project } from './model';
import { RunningChips } from './TaskCells';
import type { BoardRow } from './TaskCells';

export type BlockedTarget = { key: string; name: string; task: string; reason: string };
export type ProjectTaskGroup = { project: string; name: string; tasks: string[] };
export type GroupPlan = {
  key: string; status: GroupStatus; project: string; action: 'start' | 'stop';
  available: boolean; targets: BoardRow[]; groups: ProjectTaskGroup[]; blocked: BlockedTarget[];
};
type GroupResultState = { text: string; bad: boolean } | null;
type StatusGroupContextValue = {
  tasks: readonly BoardRow[]; projects: readonly Project[];
  chip: string; onChip: (chip: string) => void;
  busy: ReadonlyMap<string, 'start' | 'stop'>;
  onAsk: (plan: GroupPlan) => void;
};

export const StatusGroupContext = createContext<StatusGroupContextValue | null>(null);

const nameOf = (projects: readonly Project[], id: string) => projects.find(project => project.id === id)?.name || id;
const inStatus = (task: BoardRow, status: GroupStatus) =>
  taskStatus(task) === status || status === 'running' && taskStatus(task) === 'paused';

export function buildGroupPlan(
  tasks: readonly BoardRow[], projects: readonly Project[], owner: ExecutionController,
  status: GroupStatus, chip: string, project = '',
): GroupPlan {
  const base = tasks.filter(task => (!project || task.project === project) && !executionExcluded(task) && inStatus(task, status));
  const available = base.some(task => task.execution_control?.available);
  const shown = base.filter(task => status !== 'running' || !chip || taskStatus(task) === chip).map(task => owner.decorate(task));
  const runnable: (typeof shown)[number][] = [], blocked: BlockedTarget[] = [];
  for (const row of shown) {
    const reason = groupReason(row);
    if (reason) blocked.push({ key: `${row.project}/${row.goal}/${row.id}`, name: nameOf(projects, row.project), task: taskLabel(row, false), reason });
    else runnable.push(row);
  }
  const usable = shown.filter(row => row.execution_control?.available);
  const stop = status === 'pending' ? usable.length > 0 && usable.every(taskExecutionOn) : usable.some(taskExecutionOn);
  const action: 'start' | 'stop' = stop ? 'stop' : 'start';
  const targets = runnable.filter(row => taskExecutionOn(row) === (action === 'stop'));
  const byProject = new Map<string, ProjectTaskGroup>();
  for (const row of targets) {
    const entry = byProject.get(row.project) ?? { project: row.project, name: nameOf(projects, row.project), tasks: [] };
    entry.tasks.push(taskLabel(row, false));
    byProject.set(row.project, entry);
  }
  return { key: project ? `${project}|${status}` : status, status, project, action, available, targets, groups: [...byProject.values()], blocked };
}

function groupTooltip(verb: string, status: GroupStatus, targetCount: number, blockedCount: number) {
  return [
    t('{0} · 현재 필터에 맞는 {1} Task {2}개', verb, statusName(status), targetCount),
    blockedCount ? t('실행할 수 없는 {0}개', blockedCount) : '',
  ].filter(Boolean).join(' · ') + ' · ' + t('확인한 뒤 요청합니다.');
}

function groupAriaLabel(projects: readonly Project[], project: string, status: GroupStatus, count: number, verb: string, busy: boolean) {
  return [
    project ? nameOf(projects, project) : '',
    statusName(status), t('묶음'), t('{0}개', count), verb, busy ? t('요청 중…') : '',
  ].filter(Boolean).join(' ');
}

export const StatusGroupActions = memo(function StatusGroupActions({ status, project, withChips }: {
  status: GroupStatus; project: string; withChips: boolean;
}) {
  const ctx = useContext(StatusGroupContext);
  const owner = useExecution();
  if (!ctx) return null;
  const { tasks, projects, chip, onChip, busy, onAsk } = ctx;
  const groupRows = status === 'running' && withChips
    ? tasks.filter(task => (!project || task.project === project) && inStatus(task, 'running'))
    : [];
  const plan = buildGroupPlan(tasks, projects, owner, status, chip, project);
  const busyAction = busy.get(plan.key);
  const isBusy = Boolean(busyAction);
  const verb = groupVerb(busyAction ?? plan.action);
  const tip = groupTooltip(verb, status, plan.targets.length, plan.blocked.length);
  const ariaLabel = groupAriaLabel(projects, project, status, plan.targets.length, verb, isBusy);
  return <>
    {status === 'running' && withChips && <RunningChips tasks={groupRows} value={chip} onChange={onChip} />}
    {plan.available && <TooltipTrigger delay={300} closeDelay={0}>
      <SmallLabelButton data-group-action={plan.key} aria-label={ariaLabel} aria-description={tip}
        isDisabled={isBusy || !plan.targets.length && !plan.blocked.length} isBusy={isBusy}
        onPress={() => onAsk(plan)}>{verb}</SmallLabelButton>
      <Tooltip className="control-tooltip" placement="top" offset={6}>{tip}</Tooltip>
    </TooltipTrigger>}
  </>;
});

function projectBandFallback(root: HTMLElement, key: string): HTMLElement | null {
  if (!key.includes('|')) return null;
  const projectKey = encodeURIComponent(JSON.stringify(['project', key.split('|')[0]]));
  const band = [...root.querySelectorAll<HTMLElement>('tr.table-group')]
    .find(row => row.dataset.key === projectKey)?.querySelector<HTMLElement>('.table-group-toggle');
  return band && focusReady(band) ? band : null;
}

function findGroupFallback(root: HTMLElement, key: string): HTMLElement | null {
  const same = [...root.querySelectorAll<HTMLElement>('[data-group-action]')].find(node => node.dataset.groupAction === key);
  const fold = same?.closest<HTMLElement>('tr')?.querySelector<HTMLElement>('.table-group-toggle');
  if (same && focusReady(same)) return same;
  if (fold && focusReady(fold)) return fold;
  const groups = [...root.querySelectorAll<HTMLElement>('tr.table-group .table-group-toggle')];
  const index = fold ? groups.indexOf(fold) : -1;
  const next = (index >= 0 ? groups.slice(index + 1) : groups).find(focusReady);
  if (next) return next;
  const band = projectBandFallback(root, key);
  if (band) return band;
  const scroller = root.querySelector<HTMLElement>('.table-scroll');
  return scroller && focusReady(scroller) ? scroller : null;
}

function GroupConfirmDialog({ plan, onClose, onConfirm }: {
  plan: GroupPlan; onClose: () => void; onConfirm: (plan: GroupPlan) => void;
}) {
  const confirmed = useRef(false);
  const blockedNote = t('실행할 수 없는 Task가 있어 보내지 않습니다.');
  const verb = groupVerb(plan.action);
  const blocked = Boolean(plan.blocked.length);
  return <ModalDialog isOpen onOpenChange={open => { if (!open) onClose(); }}
    title={verb} description={groupSentence(plan.action, plan.targets.length, plan.status)}
    footer={close => <>
      <Button autoFocus onPress={close}>{t('취소')}</Button>
      <Button variant="dangerConfirm" isDisabled={blocked} aria-description={blocked ? blockedNote : undefined}
        onPress={() => {
          if (confirmed.current || plan.blocked.length) return;
          confirmed.current = true; close(); onConfirm(plan);
        }}>{verb}</Button>
    </>}>
    {plan.groups.map(group => <p key={group.project} className="board-group-confirm-row">
      <strong data-user>{group.name}</strong> {t('{0}개', group.tasks.length)}{' '}
      <span className="board-group-confirm-tasks">{group.tasks.join(', ')}</span>
    </p>)}
    {plan.blocked.length > 0 && <Callout kind="error">
      {plan.blocked.map((item, index) => <span key={item.key}>
        {index > 0 && <br />}{item.name} {item.task} · {item.reason}
      </span>)}
    </Callout>}
  </ModalDialog>;
}

export function useStatusGroupExecution(projects: readonly Project[], rootRef: RefObject<HTMLDivElement | null>) {
  const store = useConsoleData(), owner = useExecutionController();
  const [plan, setPlan] = useState<GroupPlan | null>(null);
  const [busy, setBusy] = useState<Map<string, 'start' | 'stop'>>(() => new Map());
  const [result, setResult] = useState<GroupResultState>(null);
  const projectsRef = useRef(projects);
  const busyRef = useRef(busy);
  const lastKey = useRef('');
  useEffect(() => { projectsRef.current = projects; }, [projects]);
  useEffect(() => { busyRef.current = busy; }, [busy]);
  useEffect(() => {
    if (plan) { lastKey.current = plan.key; return; }
    const closed = lastKey.current;
    if (!closed) return;
    lastKey.current = '';
    queueMicrotask(() => {
      const root = rootRef.current;
      if (!root) return;
      const active = document.activeElement;
      if (active instanceof HTMLElement && root.contains(active) && focusReady(active)) return;
      focusVisible(findGroupFallback(root, closed));
    });
  }, [plan, rootRef]);

  const onAsk = useCallback((next: GroupPlan) => {
    if (busyRef.current.has(next.key) || !next.targets.length && !next.blocked.length) return;
    setPlan(current => current ?? {
      ...next,
      targets: next.targets.map(item => ({ ...item })),
      groups: next.groups.map(group => ({ ...group, tasks: [...group.tasks] })),
      blocked: next.blocked.map(item => ({ ...item })),
    });
  }, []);

  const execute = useCallback(async (fixed: GroupPlan) => {
    const verb = groupVerb(fixed.action);
    const projectName = (id: string) => nameOf(projectsRef.current, id);
    setBusy(before => { const next = new Map(before); next.set(fixed.key, fixed.action); return next; });
    setResult(null);
    let outcome: GroupResult | null = null, text = '', bad = false;
    try {
      const stale = fixed.targets.map(target => {
        const latest = latestExecutableTask(store, target);
        return { target, reason: groupReason(latest ? owner.decorate(latest) : undefined) };
      }).find(item => Boolean(item.reason));
      if (stale) {
        bad = true;
        text = `${t('{0} 요청을 보내지 않았습니다', verb)} · ${projectName(stale.target.project)} ${taskLabel(stale.target, false)}: ${stale.reason}`;
      } else {
        outcome = await owner.commandGroup(
          fixed.targets.map(target => ({ project: target.project, goal: target.goal, id: target.id, seq: target.seq ?? 0 })),
          fixed.action, ref => latestExecutableTask(store, ref),
        );
      }
    } catch (error) {
      bad = true;
      text = t('{0} 요청을 시작하지 못했습니다: {1}', verb, error instanceof Error ? error.message : String(error));
    }
    if (outcome) { const summary = groupOutcomeText(fixed.action, outcome, projectName); text = summary.text; bad = summary.bad; }
    setBusy(before => { const next = new Map(before); next.delete(fixed.key); return next; });
    setResult({ text, bad });
  }, [store, owner]);

  const onClose = useCallback(() => setPlan(null), []);
  const onConfirm = useCallback((fixed: GroupPlan) => { setPlan(null); void execute(fixed); }, [execute]);
  const dialog = plan ? <GroupConfirmDialog key={plan.key} plan={plan} onClose={onClose} onConfirm={onConfirm} /> : null;
  const resultNode = result
    ? <p role="status" className={result.bad ? 'board-group-result board-group-result-error' : 'board-group-result'}>{result.text}</p>
    : null;
  return { busy, onAsk, dialog, resultNode };
}
