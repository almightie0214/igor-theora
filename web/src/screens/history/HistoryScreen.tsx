import { useCallback, useContext, useLayoutEffect, useRef, useState } from 'react';
import type { RefObject } from 'react';
import { Menu, MenuItem, MenuTrigger, Text } from 'react-aria-components';
import type { ScreenProps } from '../../app/route';
import { CurrentProjectContext, useNavigate } from '../../app/navigation';
import { t } from '../../app/language';
import { useHeaderProjects, useProjectSelectionRevision } from '../../header/HeaderServices';
import { HeaderTools } from '../../header/HeaderTools';
import { Button, Icon, IconButton, Segments, TimeTag } from '../../parts/controls';
import { Callout, SurfacePopover } from '../../parts/surfaces';
import { LayoutFocus, layoutTarget } from '../../shell/LayoutFocus';
import { PanelLayout } from '../../shell/PanelLayout';
import { focusReady, focusVisible } from '../../shell/ScreenRegion';
import { useMedia } from '../../shell/environment';
import { mergeProjectPrefixes } from '../board/model';
import { detailTargetKey } from '../detail/detail-state';
import { relative } from '../detail/labels';
import { listReturnHref, resolveTaskRef, taskDetailHref } from '../detail/navigation';
import { taskPanelDetail } from '../detail/RetainedTaskDetail';
import { HistoryTable } from './HistoryTable';
import { FinishedGoals } from './FinishedGoals';
import { partialMessage, useHistoryClock, useHistoryPage } from './query';
import { defaultOrder, groupKey, nextOrder, taskKey } from './types';
import type { DonePage, Order, Task } from './types';
import './history.css';

function HistoryViewTools({ view, onChange }: { view: string; onChange: (view: string) => void }) {
  const phone = useMedia('(width < 760px)'), [open, setOpen] = useState(false);
  const views = [{ id: 'goals', label: t('Goal별'), icon: 'layers' }, { id: 'tasks', label: t('Task별'), icon: 'list' }] as const;
  const active = views.find(item => item.id === view) ?? views[0];
  return <HeaderTools><LayoutFocus mode={`${phone}:${open}`} resolve={(_saved, root) =>
    layoutTarget(root, 'history-view')?.querySelector<HTMLElement>('input:checked') ?? layoutTarget(root, 'history-view')}>
    <div hidden={phone || open} className="header-wide-tools" data-layout-focus="history-view">
      <Segments label={t('작업 이력 보기')} value={view} onChange={onChange} items={views} />
    </div>
    <MenuTrigger isOpen={open} onOpenChange={setOpen}>
      <IconButton icon={active.icon} hidden={!phone && !open}
        onFocus={event => {
          if (!phone && !open) focusVisible(event.currentTarget.parentElement?.querySelector<HTMLInputElement>('input:checked'));
        }}
        label={`${t('작업 이력 보기')} · ${active.label}`} data-layout-focus="history-view" />
      <SurfacePopover><Menu aria-label={t('작업 이력 보기')} aria-labelledby="" className="surface-menu"
        selectionMode="single" selectedKeys={[view]} onAction={key => onChange(String(key))}>
        {views.map(item => <MenuItem key={item.id} id={item.id} textValue={item.label} className="surface-item">
          {({ isSelected }) => <><span className="surface-check">{isSelected && <Icon name="check" />}</span><Text slot="label">{item.label}</Text></>}
        </MenuItem>)}
      </Menu></SurfacePopover>
    </MenuTrigger>
  </LayoutFocus></HeaderTools>;
}

function Pager({ data, onPage }: { data: DonePage; onPage: (page: number) => void }) {
  const count = data.view === 'goals' ? data.groups.length : data.rows.length;
  const first = count ? (data.page - 1) * 50 + 1 : 0;
  return <div className="history-pager">
    <Button size="small" isDisabled={data.page <= 1} onPress={() => onPage(data.page - 1)}>{t('이전')}</Button>
    <span>{first}–{count ? first + count - 1 : 0} / {data.total} {data.view === 'goals' ? 'Goal' : 'Task'}</span>
    <Button size="small" isDisabled={data.page * 50 >= data.total} onPress={() => onPage(data.page + 1)}>{t('다음')}</Button>
  </div>;
}
function Feedback({ page, partial, now }: { page: ReturnType<typeof useHistoryPage>; partial: string; now: number }) {
  const { data, error, pending, confirmedAt, retry } = page;
  const failure = error || partial;
  return <>
    {failure && <Callout kind="error"><span>{failure}</span> <Button size="small" onPress={retry}>{t('다시 시도')}</Button></Callout>}
    {error && data && confirmedAt && <TimeTag at={confirmedAt} now={now} text={t('마지막 확인 {0}', relative(confirmedAt, now))} />}
    {pending && <div role="status" aria-label={t('불러오는 중…')}>{data ? <Icon name="spinner" /> : t('불러오는 중…')}</div>}
  </>;
}
function findHistoryRow(root: HTMLElement | null, key: string) {
  return [...root?.querySelectorAll<HTMLElement>('tr[data-task]') ?? []]
    .find(row => row.dataset.task === key && focusReady(row)) ?? null;
}
function rememberHistoryOpener(root: HTMLElement | null, key: string) {
  const row = findHistoryRow(root, key);
  const active = document.activeElement;
  if (row && !(active instanceof HTMLElement && row.contains(active) && focusReady(active))) row.focus({ preventScroll: true });
}
function useHistoryPanel(address: ScreenProps['address'], content: RefObject<HTMLElement | null>) {
  const navigate = useNavigate(), currentProject = useContext(CurrentProjectContext);
  const openTask = address.list === 'done' ? resolveTaskRef(address, currentProject) : null;
  const openTaskKey = openTask ? taskKey({ project: openTask.project, goal: openTask.goal, id: openTask.task }) : '';
  const lastTaskKey = useRef('');
  useLayoutEffect(() => { if (openTaskKey) lastTaskKey.current = openTaskKey; }, [openTaskKey]);
  const closeTask = useCallback(() => { navigate(listReturnHref(address)); }, [address, navigate]);
  const open = useCallback((task: Task) => {
    const key = taskKey(task);
    if (openTaskKey === key) { closeTask(); return; }
    lastTaskKey.current = key;
    rememberHistoryOpener(content.current, key);
    navigate(taskDetailHref({ project: task.project, goal: task.goal, id: task.id }, address));
  }, [openTaskKey, closeTask, address, navigate, content]);
  const taskReturnFocus = useCallback(
    () => (lastTaskKey.current ? findHistoryRow(content.current, lastTaskKey.current) : null),
    [content],
  );
  const detail = openTask ? taskPanelDetail(address, detailTargetKey(openTask), { onClose: closeTask }) : undefined;
  return { openTask, openTaskKey, closeTask, open, taskReturnFocus, detail };
}
function useGoalExpansion(openTask: ReturnType<typeof resolveTaskRef>, openTaskKey: string, doneView: string, pathname: string) {
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() => new Set());
  const [revealed, setRevealed] = useState('');
  const revealKey = openTask && doneView === 'goals' ? `${openTaskKey}:${pathname}` : '';
  if (revealKey !== revealed) {
    setRevealed(revealKey);
    if (openTask && doneView === 'goals') {
      const key = groupKey({ project: openTask.project, goal: openTask.goal });
      if (!expanded.has(key)) setExpanded(new Set([...expanded, key]));
    }
  }
  const toggle = useCallback((key: string) => {
    setExpanded(current => {
      const next = new Set(current);
      if (next.has(key)) next.delete(key); else next.add(key);
      return next;
    });
  }, []);
  return { expanded, toggle };
}
export function HistoryScreen({ address }: ScreenProps) {
  const navigate = useNavigate(), scope = useProjectSelectionRevision(), content = useRef<HTMLElement>(null);
  const headerProjects = useHeaderProjects().projects;
  const [epoch, setEpoch] = useState(scope);
  const [order, setOrder] = useState<Order>();
  const [selected, setSelected] = useState<ReadonlyMap<string, string>>(() => new Map());
  if (epoch !== scope) { setEpoch(scope); setOrder(undefined); setSelected(new Map()); }
  const panel = useHistoryPanel(address, content);
  const { expanded, toggle } = useGoalExpansion(panel.openTask, panel.openTaskKey, address.doneView, address.url.pathname);
  const page = useHistoryPage(address, order, selected);
  const { data } = page;
  const now = useHistoryClock(page.visible);
  const changeQuery = (change: (params: URLSearchParams) => void) => {
    const url = new URL(address.url);
    change(url.searchParams);
    navigate(url.pathname + url.search);
  };
  const resetPage = () => { if (address.page !== 1) changeQuery(params => params.delete('page')); };
  const clear = () => {
    setSelected(new Map());
    changeQuery(params => { params.delete('q'); params.delete('page'); });
  };
  const effective = order ?? defaultOrder;
  const partial = partialMessage(data);
  const filtered = !!address.search || selected.size > 0;
  const empty = <div className="history-empty">
    {partial || (filtered ? t('일치하는 Task가 없습니다.') : t('완료한 Task가 없습니다.'))}
    {filtered && <Button size="small" onPress={clear}>{t('필터 지우기')}</Button>}
  </div>;
  return <>
    <HistoryViewTools view={address.doneView}
      onChange={view => changeQuery(params => { params.set('view', view); params.delete('page'); })} />
    <PanelLayout detail={panel.detail} onClose={panel.closeTask} memoryKey="done"
      listScope={`${address.project}:${address.doneView}:${address.search}:${address.page}`}
      detailReturnFocus={panel.openTask ? panel.taskReturnFocus : undefined}>
      <main className="history-screen" ref={content}>
        <h1 className="history-sr-only">{t('작업 이력')}</h1>
        <Feedback page={page} partial={partial} now={now} />
        {data && <>
          <HistoryTable data={data} grouped={data.view === 'goals'} sort={{ column: effective.sort, direction: effective.dir === 'asc' ? 'ascending' : 'descending' }}
            onSort={field => { setOrder(current => nextOrder(current, field)); resetPage(); }}
            selected={selected} onFilter={values => { setSelected(values); resetPage(); }} expanded={expanded}
            selectedTask={panel.openTaskKey}
            onToggle={toggle} onOpen={panel.open} now={now} empty={empty} />
          <Pager data={data} onPage={page => changeQuery(params => params.set('page', String(page)))} />
        </>}
        <FinishedGoals address={address} projects={mergeProjectPrefixes(data?.projects, headerProjects)} now={now} />
      </main>
    </PanelLayout>
  </>;
}
