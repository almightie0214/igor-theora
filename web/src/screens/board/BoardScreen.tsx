import { useCallback, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import { t } from '../../app/language';
import { useNavigate } from '../../app/navigation';
import type { ScreenProps } from '../../app/route';
import { useDataSelector } from '../../data';
import { reconcile } from '../../data/merge';
import { useHeaderProjects, useProjectSelectionRevision } from '../../header/HeaderServices';
import { ReloadActivity } from '../../header/ReloadBoundary';
import { Button, IconButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { TablePreferences, TablePreferencesProvider } from '../../parts/table';
import { focusReady } from '../../shell/ScreenRegion';
import { PanelLayout } from '../../shell/PanelLayout';
import type { PanelDetail } from '../../shell/PanelLayout';
import { readPreference } from '../../shell/environment';
import { boardData, goalKey, searchMessage, taskEnded, taskHint, taskKey, taskStatus } from './model';
import type { BoardTask, Project } from './model';
import { boardRows, TaskSummary } from './TaskCells';
import type { BoardRow } from './TaskCells';
import { useBoardSearch } from './search';
import type { BoardSearchState } from './search';
import { StatusBoard } from './StatusBoard';
import { BoardTools } from './BoardTools';
import { GoalBoard } from './goal/GoalBoard';
import { usePriorities } from './drag/Priorities';
import { priorityPanelDetail } from './drag/PriorityPanel';
import { usePriorityPanelFocus } from './drag/menu-handoff';
import { boardHref, boardTaskHref } from './addresses';
import './board.css';

export type BoardContext = {
  address: ScreenProps['address']; tasks: readonly BoardRow[]; allTasks: readonly BoardRow[];
  projects: readonly Project[]; onOpen: (task: BoardTask) => void;
  grouped?: boolean; search?: BoardSearchState; observation?: { pending: boolean; complete: boolean };
  selected?: string; onToggle?: (task: BoardTask) => void;
};
export type BoardSlots = {
  view?: (context: BoardContext) => ReactNode;
  detail?: (context: BoardContext, task: BoardRow | undefined, close: () => void) => PanelDetail;
  tools?: (context: BoardContext) => ReactNode;
};
export function BoardScreen({ address, slots = {} }: ScreenProps & { slots?: BoardSlots }) {
  return <ProjectScope key={address.project} address={address} slots={slots} />;
}
function useBoardData(address: ScreenProps['address']) {
  const header = useHeaderProjects(), registry = useBoardValue(header.projects);
  const projects = useDataSelector(useCallback(state => {
    const entries: Project[] = registry.length ? [...registry] : Object.keys(state.sources).map(id => ({ id, name: String(state.sources[id].project?.name ?? id) }));
    // An explicit list source is subscribed even before (or without) a registry result.
    const id = address.project;
    if (id && !entries.some(project => project.id === id)) entries.push({ id, name: String(state.sources[id]?.project?.name ?? id) });
    return entries.map(project => ({ ...project, prefix: String(state.sources[project.id]?.project?.prefix ?? 'G') }));
  }, [registry, address.project]));
  const search = useBoardSearch(address.search, address.project, projects);
  const observation = useDataSelector(useCallback(state => {
    const scoped = address.project ? projects.filter(project => project.id === address.project) : projects;
    const readable = scoped.filter(project => !project.error);
    const waiting = !scoped.length || readable.some(project => !state.signals[project.id]?.base
      || state.sources[project.id]?.tasks === undefined);
    const registryComplete = Boolean(address.project) || header.complete;
    const pending = address.project ? waiting : header.pending || registryComplete && waiting;
    return { pending, complete: registryComplete && !pending && readable.length === scoped.length };
  }, [address.project, projects, header.pending, header.complete]));
  const allTasks = useBoardValue(useDataSelector(useCallback(state => {
    // Detail presence is independent of list scope and server search membership.
    const sources = [...projects, ...Object.keys(state.sources).filter(id => !projects.some(project => project.id === id))
      .map(id => ({ id, name: String(state.sources[id].project?.name ?? id) }))];
    const stored = boardData(state, sources).rows;
    const found = address.search ? boardData(state, sources, '', address.search, search.result).rows : [];
    const rows = boardRows([...new Map([...found, ...stored].map(task => [taskKey(task), task])).values()], projects);
    return rows.map(task => ({ ...task, hint: taskHint(task, rows, projects) }));
  }, [projects, address.search, search.result])));
  const matches = useBoardValue(useDataSelector(useCallback(state =>
    boardData(state, projects, address.project, address.search, search.result).rows, [projects, address.project, address.search, search.result])));
  const tasks = useBoardValue(useMemo(() => {
    const byKey = new Map(allTasks.map(task => [taskKey(task), task]));
    return matches.map(task => byKey.get(taskKey(task)) ?? { ...boardRows([task], projects)[0], hint: taskHint(task, allTasks, projects) })
      .filter(task => !taskEnded(task) && !task.closed)
      .sort((a, b) => a.goalLabel.localeCompare(b.goalLabel, 'en', { numeric: true }) || (a.seq ?? 0) - (b.seq ?? 0));
  }, [matches, projects, allTasks]));
  return { projects, search, allTasks, tasks, observation, registryError: header.error };
}
function useBoardValue<T>(value: T): T {
  const [previous, remember] = useState(value);
  const next = reconcile(previous, value);
  if (next !== previous) remember(next);
  return next;
}
function rememberTaskOpener(root: HTMLElement | null, key: string) {
  const row = [...root?.querySelectorAll<HTMLElement>('[data-board-key]') ?? []]
    .find(cell => cell.dataset.boardKey === key && focusReady(cell.closest<HTMLElement>('tr')))?.closest<HTMLElement>('tr');
  const active = document.activeElement;
  if (row && !(active instanceof HTMLElement && row.contains(active) && focusReady(active))) row.focus({ preventScroll: true });
}
function useBoardNavigation(address: ScreenProps['address'], projects: readonly Project[], content: RefObject<HTMLDivElement | null>) {
  const navigate = useNavigate();
  const selected = address.taskId ? taskKey({ project: address.source || address.project || projects[0]?.id || '', goal: address.goal, id: address.taskId }) : '';
  const listHref = boardHref(address, address.boardView ?? 'status'), hasDetail = Boolean(address.taskId);
  const close = useCallback(() => navigate(listHref, { replace: true }), [navigate, listHref]);
  const open = useCallback((task: BoardTask) => {
    rememberTaskOpener(content.current, taskKey(task));
    navigate(boardTaskHref(task, listHref), { replace: hasDetail });
  }, [listHref, hasDetail, navigate, content]);
  const toggle = useCallback((task: BoardTask) => { if (taskKey(task) === selected) close(); else open(task); }, [selected, close, open]);
  return { selected, close, open, toggle };
}
function ProjectScope({ address, slots }: ScreenProps & { slots: BoardSlots }) {
  const navigate = useNavigate(), content = useRef<HTMLDivElement>(null);
  const [preferences] = useState(() => new TablePreferences());
  const [filter, onFilter] = useState<ReadonlySet<string>>(() => new Set());
  const [chip, onChip] = useState('');
  const revision = useProjectSelectionRevision(), consumed = useRef(revision);
  useLayoutEffect(() => {
    if (consumed.current === revision) return;
    consumed.current = revision;
    preferences.resetOrders(); onFilter(new Set()); onChip('');
  }, [revision, preferences]);
  const [grouped, setGrouped] = useState(() => readPreference('boardProjectGroups') === 'on');
  const { search, ...data } = useBoardData(address);
  const { selected, close, open, toggle } = useBoardNavigation(address, data.projects, content);
  const [returnKey, setReturnKey] = useState(selected);
  if (selected && returnKey !== selected) setReturnKey(selected);
  const returnTaskFocus = useCallback(() => {
    const cell = [...content.current?.querySelectorAll<HTMLElement>('[data-board-key]') ?? []]
      .find(node => node.dataset.boardKey === returnKey && focusReady(node.closest<HTMLElement>('tr')));
    const row = cell?.closest<HTMLElement>('tr');
    return focusReady(row) ? row : [...content.current?.querySelectorAll<HTMLElement>('.table-scroll') ?? []].find(focusReady) ?? null;
  }, [returnKey]);
  const priorities = usePriorities(data.projects, address.project), priorityShown = priorities.panelOpen && !selected;
  const panelFocus = usePriorityPanelFocus({ scope: address.project, selected, priorityShown, contentRef: content, returnTaskFocus });
  const closePanel = () => { if (selected) close(); else priorities.setPanelOpen(false); };
  const togglePriority = (fromMenu = false) => {
    const next = !priorityShown;
    priorities.setPanelOpen(next);
    if (next) {
      panelFocus.requestPriorityTitle(fromMenu);
      if (selected) close();
    }
  };
  const [readTask, setReadTask] = useState<BoardRow>();
  const openReadTask = useCallback((task: BoardTask) => {
    if (taskEnded(task) || task.closed) setReadTask({ ...boardRows([task], data.projects)[0], hint: taskHint(task) });
    open(task);
  }, [open, data.projects]);
  const toggleTask = useCallback((task: BoardTask) => {
    if (taskKey(task) === selected) close(); else openReadTask(task);
  }, [selected, close, openReadTask]);
  const context = { address, ...data, search, grouped, selected, onOpen: openReadTask, onToggle: toggleTask };
  const clear = () => { onFilter(new Set()); onChip(''); navigate(boardHref(address, address.boardView ?? 'status', true)); };
  const view = address.boardView ?? 'status', blocked = searchBlocked(search, address.search);
  const detail = resolveDetail(context, selected, slots, close, readTask)
    ?? (priorityShown ? priorityPanelDetail(data.projects, address.project) : undefined);
  return <TablePreferencesProvider preferences={preferences}>
    <BoardTools context={context} slots={slots} grouped={grouped} setGrouped={setGrouped}
      priorityShown={priorityShown} onTogglePriority={togglePriority} />
    <PanelLayout detail={detail} onClose={closePanel} memoryKey="board" returnFocus={panelFocus.returnFocus}>
      <div className="board-content" ref={content} onClickCapture={event => {
        // TaskCell's native Link bypasses onOpen; remember it before the router leaves.
        if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
        if (!(event.target instanceof Element) || !event.target.closest('.board-task a[href]')) return;
        const key = event.target.closest<HTMLElement>('[data-board-key]')?.dataset.boardKey;
        if (key) rememberTaskOpener(content.current, key);
      }}><ProjectErrors projects={data.projects.filter(project => !address.project || project.id === address.project)} />
        <SearchNotice search={search} active={Boolean(address.search)} />
        <BoardObservation address={address} pending={data.observation.pending} registryError={data.registryError} />
        <ReloadActivity mode={view === 'status' && !blocked ? 'visible' : 'hidden'}>
          <StatusBoard {...context} onToggle={toggle} selected={selected} filter={filter} onFilter={onFilter} chip={chip} onChip={onChip} grouped={grouped} />
          <EmptyBoard tasks={data.tasks} filter={filter} chip={chip} query={address.search} clear={clear}
            complete={address.search ? Boolean(search.result && !search.result.partial) : data.observation.complete} />
        </ReloadActivity>
        <ReloadActivity mode={(slots.view ? view !== 'status' : view === 'goals') && !blocked ? 'visible' : 'hidden'}>
          {slots.view ? slots.view(context) : <GoalBoard {...context} />}
        </ReloadActivity>
      </div>
    </PanelLayout>
  </TablePreferencesProvider>;
}
function resolveDetail(context: BoardContext, selected: string, slots: BoardSlots, close: () => void, readTask?: BoardRow) {
  if (!selected) return;
  const task = context.allTasks.find(task => taskKey(task) === selected) ?? (readTask && taskKey(readTask) === selected ? readTask : undefined);
  return slots.detail?.(context, task, close) ?? {
    id: selected, title: task?.title || context.address.taskId, context: task?.goal_title,
    children: task ? <TaskSummary task={task} /> : <p>{t('대상을 찾을 수 없습니다.')}</p>,
  };
}
function BoardObservation({ address, pending, registryError }: { address: ScreenProps['address']; pending: boolean; registryError: string }) {
  if (address.search) return null;
  return <>
    {!address.project && registryError && <Callout kind="error">{t('일부 프로젝트 조회 불가: {0}', registryError)}</Callout>}
    {(address.boardView ?? 'status') === 'status' && pending && <div className="board-loading" role="status" aria-label={t('불러오는 중')}><span /><span /><span /></div>}
  </>;
}
function ProjectErrors({ projects }: { projects: readonly Project[] }) {
  const failed = projects.filter(project => project.error);
  return failed.length ? <Callout kind="error">{t('일부 프로젝트 조회 불가: {0}', failed.map(project => `${project.name}: ${project.error}`).join(' · '))}</Callout> : null;
}
function searchBlocked(search: BoardSearchState, query: string) {
  return Boolean(query) && (!search.result || !search.result.matches.length && Boolean(search.error || searchMessage(search.result)));
}
function SearchNotice({ search, active }: { search: ReturnType<typeof useBoardSearch>; active: boolean }) {
  if (!active) return null;
  const error = search.error?.message || searchMessage(search.result);
  return <div role="status">{search.loading && t(search.result ? '새로고침 중' : '불러오는 중')}{error && <Callout kind="error">
    {search.at ? <time dateTime={search.at}>{t('마지막 확인 {0}', new Date(search.at).toLocaleString())}</time> : t('관측 없음')} · {error}
    <IconButton icon="refresh" label={t('새로고침')} onPress={search.refresh} />
  </Callout>}</div>;
}
function EmptyBoard({ tasks, filter, chip, query, clear, complete }: {
  tasks: readonly BoardTask[]; filter: ReadonlySet<string>; chip: string; query: string; clear: () => void; complete: boolean;
}) {
  const visible = tasks.filter(task => !filter.size || filter.has(goalKey({ project: task.project, id: task.goal }))).filter(task => {
    const status = taskStatus(task);
    return !chip || !['running', 'paused'].includes(status) || status === chip;
  });
  if (!complete || visible.length) return null;
  const filtered = Boolean(query || filter.size || chip);
  return <p role="status">{filtered ? t('일치하는 Task가 없습니다.') : t('Task가 없습니다.')}
    {filtered ? <Button onPress={clear}>{t('필터 지우기')}</Button> : <a href="/projects">{t('프로젝트 보기')}</a>}</p>;
}
