import { useContext, useEffect, useMemo, useRef, useState } from 'react';
import type { Key } from 'react-aria-components';
import { readAddress } from '../../app/address';
import type { Address } from '../../app/address';
import { t } from '../../app/language';
import { CurrentProjectContext, useNavigate } from '../../app/navigation';
import { ApiError, useDataSelector } from '../../data';
import { IconButton, IconToggle, SmallLabelButton, Tabs } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { useMedia } from '../../shell/environment';
import { DetailFacts } from './DetailFacts';
import { detailTabOrder, detailTargetKey, readDetailEntry, useDetailState } from './detail-state';
import { GoalTab } from './GoalTab';
import { stamp } from './labels';
import { listReturnHref, rawDetailHref, resolveTaskRef, taskDetailHref } from './navigation';
import { OverviewTab } from './OverviewTab';
import type { OverviewTask } from './OverviewTab';
import { resolveDetailTabs } from './tabs';
import type { DetailTabRegistration, DetailTabSlot, DetailTabSlotProps, DetailTabSlots, DetailTaskRef } from './tabs';
import { TaskCompose } from './TaskCompose';
import type { DetailTab, TaskTarget } from './types';
import { useTaskDetail } from './useTaskDetail';
import type { TaskRow } from './useTaskDetail';
import './detail.css';

export type TaskDetailProps = {
  address: Address;
  /** Host activity of this TaskDetail surface (separate from document visibility and tab selection). */
  active?: boolean;
  /** Optional explicit list-return handler; defaults to navigating to listReturnHref(address). */
  onClose?: () => void;
  /** Optional navigation override; defaults to console useNavigate(). */
  onNavigate?: (href: string, options?: { replace?: boolean }) => void;
  /** Optional clipboard writer override; defaults to navigator.clipboard.writeText. */
  copy?: (text: string) => Promise<void>;
  /** Optional tab slot overrides/registrations (defaults to glob-discovered detailTab.tsx exports). */
  tabSlots?: DetailTabSlots;
  registrations?: readonly DetailTabRegistration[];
  /** Optional deterministic clock instant for testing relative timestamps. */
  now?: number;
};

const emptyTarget: TaskTarget = { project: '', goal: '', id: '' };

function useDetailClock(running: boolean, fixedNow?: number) {
  const [tick, setTick] = useState(() => Date.now());
  useEffect(() => {
    if (!running || fixedNow !== undefined) return;
    const update = () => setTick(Date.now());
    const timer = window.setInterval(update, 60_000);
    const frame = window.requestAnimationFrame(update);
    return () => { window.clearInterval(timer); window.cancelAnimationFrame(frame); };
  }, [running, fixedNow]);
  return fixedNow ?? tick;
}

function readPanelText(panel: HTMLElement | null): string {
  if (!panel) return '';
  const inner = panel.innerText;
  return typeof inner === 'string' && inner.length ? inner : panel.textContent ?? '';
}

function errorSummary(error: Error): string {
  if (error instanceof ApiError && error.status === 404) return t('대상을 찾을 수 없습니다.');
  return `${t('조회 실패')} · ${error.message}`;
}

function fallbackComposeTask(ref: DetailTaskRef): TaskRow {
  return {
    project: ref.project, goal: ref.goal, id: ref.task, title: '', status: 'closed',
    closed: true, human_questions: [], pending_inputs: [],
  };
}

function tabLabel(id: DetailTab): string {
  if (id === 'log') return t('로그');
  if (id === 'task') return t('개요');
  if (id === 'decision') return t('결정');
  return 'Goal';
}

function DetailFeedback({ loading, refreshing, error, updatedAt, copyError, onRetry }: {
  loading: boolean; refreshing: boolean; error?: Error; updatedAt?: number; copyError: string; onRetry: () => void;
}) {
  return <>
    {loading && <p role="status" className="detail-status">{t('불러오는 중…')}</p>}
    {refreshing && <p role="status" className="detail-status">{t('새로고침 중')}</p>}
    {error && <Callout kind="error">
      <span>{errorSummary(error)}</span>
      {updatedAt !== undefined && <span> · {t('마지막 확인 {0}', stamp(new Date(updatedAt).toISOString()))}</span>}{' '}
      <SmallLabelButton onPress={onRetry}>{t('다시 시도')}</SmallLabelButton>
    </Callout>}
    {copyError && <Callout kind="error">{copyError}</Callout>}
  </>;
}

function renderSlot(
  id: DetailTabSlot,
  slots: DetailTabSlots,
  props: Omit<DetailTabSlotProps, 'selected'>,
  selectedTab: DetailTab,
) {
  const Slot = slots[id];
  return Slot ? <Slot {...props} selected={selectedTab === id} /> : null;
}

function isDetailTab(key: Key): key is DetailTab {
  return detailTabOrder.includes(key as DetailTab);
}

export function TaskDetail({
  address, active: hostActive = true, onClose, onNavigate, copy = value => navigator.clipboard.writeText(value),
  tabSlots, registrations, now: fixedNow,
}: TaskDetailProps) {
  const defaultNavigate = useNavigate();
  const navigateTo = onNavigate ?? defaultNavigate;
  const currentProject = useContext(CurrentProjectContext);
  const documentVisible = useDataSelector(state => state.visible);
  const mobile = useMedia('(width < 689px)');
  const taskRef = resolveTaskRef(address, currentProject);
  const [refreshToken, setRefreshToken] = useState(0);
  const target: TaskTarget = taskRef ? { project: taskRef.project, goal: taskRef.goal, id: taskRef.task } : emptyTarget;
  const taskRead = useTaskDetail(target, { active: hostActive && Boolean(taskRef), refreshToken });
  const task = taskRead.data as OverviewTask | undefined;
  const { tab: selectedTab, raw, selectTab, setRaw } = useDetailState(taskRef, address);
  const now = useDetailClock(hostActive && documentVisible, fixedNow);
  const slots = useMemo(() => resolveDetailTabs(registrations, tabSlots), [registrations, tabSlots]);
  const tabsFrame = useRef<HTMLDivElement>(null);
  const targetKey = taskRef ? detailTargetKey(taskRef) : '';
  const [copyError, setCopyError] = useState<{ scope: string; message: string }>({ scope: '', message: '' });
  const copyScope = `${targetKey}:${selectedTab}`;

  const handleDismiss = () => {
    if (onClose) { onClose(); return; }
    navigateTo(listReturnHref(address));
  };
  const handleOpenTask = (next: TaskTarget) => {
    navigateTo(taskDetailHref(next, address));
  };
  const handleRawChange = (next: boolean) => {
    const nextHref = rawDetailHref(address, next);
    if (taskRef) {
      const nextAddress = readAddress(new URL(nextHref, address.url), { currentProject });
      setRaw(next, readDetailEntry(taskRef, nextAddress));
    }
    navigateTo(nextHref, { replace: true });
  };
  const handleCopy = async () => {
    try {
      const panel = tabsFrame.current?.querySelector<HTMLElement>(`[data-detail-panel="${selectedTab}"]`) ?? null;
      await copy(readPanelText(panel));
      setCopyError({ scope: copyScope, message: '' });
    } catch (failure) {
      const detail = failure instanceof Error ? failure.message : String(failure);
      setCopyError({ scope: copyScope, message: `${t('본문을 복사하지 못했습니다')} · ${detail}` });
    }
  };

  if (!taskRef) {
    return <section className="detail-frame" aria-label={t('Task 상세')}>
      <DetailFacts taskRef={null} now={now} mobile={mobile} onDismiss={handleDismiss} />
      <Callout kind="error">{t('대상을 찾을 수 없습니다.')}</Callout>
    </section>;
  }

  const slotBase: Omit<DetailTabSlotProps, 'selected'> = {
    taskRef, task, hostActive, documentVisible, address, raw,
    onRawChange: handleRawChange, onNavigate: navigateTo, onOpenTask: handleOpenTask,
  };
  const items = [
    { id: 'log', label: tabLabel('log'), content: <div data-detail-panel="log" className="detail-panel-content">
      {renderSlot('log', slots, slotBase, selectedTab)}
    </div> },
    { id: 'task', label: tabLabel('task'), content: <div data-detail-panel="task" className="detail-panel-content">
      {task && <OverviewTab task={task} onOpenTask={handleOpenTask} now={now} />}
    </div> },
    { id: 'decision', label: tabLabel('decision'), content: <div data-detail-panel="decision" className="detail-panel-content">
      {renderSlot('decision', slots, slotBase, selectedTab)}
    </div> },
    { id: 'goal', label: tabLabel('goal'), content: <div data-detail-panel="goal" className="detail-panel-content">
      <GoalTab target={{ project: taskRef.project, id: taskRef.goal }} selected={target}
        onOpenTask={handleOpenTask} active={hostActive && selectedTab === 'goal'} />
    </div> },
  ] as const;

  return <section className="detail-frame" aria-label={t('Task 상세')}>
    <DetailFacts taskRef={taskRef} task={task} now={now} mobile={mobile} onDismiss={handleDismiss} />
    <DetailFeedback loading={taskRead.loading} refreshing={taskRead.refreshing} error={taskRead.error}
      updatedAt={taskRead.updatedAt} copyError={copyError.scope === copyScope ? copyError.message : ''}
      onRetry={() => setRefreshToken(count => count + 1)} />
    <TaskCompose task={task ?? fallbackComposeTask(taskRef)} />
    <div ref={tabsFrame} className="detail-tabs-frame">
      <Tabs label={t('Task 상세')} selectedKey={selectedTab} items={items}
        onSelectionChange={key => { if (isDetailTab(key)) selectTab(key); }} />
      <div className="detail-tab-tools">
        {selectedTab === 'log' && (
          <IconToggle size="small" icon="code" label={t('원본 보기')} isSelected={raw} onChange={handleRawChange} />
        )}
        <IconButton size="small" icon="copy" label={t('복사')} onPress={() => { void handleCopy(); }} />
      </div>
    </div>
  </section>;
}
