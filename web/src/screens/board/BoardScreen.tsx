import { memo, useCallback, useContext, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { ReactNode, RefObject } from 'react';
import { t } from '../../app/language';
import { CurrentProjectContext, useNavigate } from '../../app/navigation';
import type { ScreenProps } from '../../app/route';
import { useDataSelector } from '../../data';
import type { ConsoleState, SourceSnapshot } from '../../data';
import { reconcile } from '../../data/merge';
import { useHeaderProjects, useProjectSelectionRevision } from '../../header/HeaderServices';
import { ReloadActivity } from '../../header/ReloadBoundary';
import { Button, IconButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { focusReady } from '../../shell/ScreenRegion';
import { PanelLayout } from '../../shell/PanelLayout';
import { readPreference } from '../../shell/environment';
import { ViewVisibility } from '../detail/ExecutionControls';
import { detailTargetKey } from '../detail/detail-state';
import { listReturnHref, resolveTaskRef } from '../detail/navigation';
import { taskPanelDetail } from '../detail/RetainedTaskDetail';
import { createBoardProjection, goalKey, searchMessage, taskEnded, taskHint, taskIndex, taskKey, taskStatus } from './model';
import type { BoardDataResult, BoardTask, Project, TaskIndex } from './model';
import { boardRows } from './TaskCells';
import type { BoardRow } from './TaskCells';
import { useBoardSearch } from './search';
import type { BoardSearchState } from './search';
import { StatusBoard } from './StatusBoard';
import { BoardTools } from './BoardTools';
import { GoalBoard } from './goal/GoalBoard';
import { usePriorityPanel } from './drag/Priorities';
import { priorityPanelDetail } from './drag/PriorityPanel';
import { usePriorityPanelFocus } from './drag/menu-handoff';
import { boardHref, boardTaskHref } from './addresses';
import './board.css';

/** The list body's projection; from=tasks Task details open beside it in PanelLayout. */
export type BoardContext = {
  address: ScreenProps['address']; tasks: readonly BoardRow[]; allTasks: readonly BoardTask[];
  board: BoardDataResult; taskIndex: TaskIndex;
  projects: readonly Project[]; selectedTask?: string; onOpen: (task: BoardTask) => void;
  grouped?: boolean; search?: BoardSearchState; observation?: { pending: boolean; complete: boolean };
};
/** Freeze hidden view subtrees so React Activity offscreen work skips inactive projections. */
export const BoardView = memo(
  function BoardView({ active, children }: { active: boolean; children: ReactNode }) {
    return <ViewVisibility active={active}>{children}</ViewVisibility>;
  },
  (prev, next) => !prev.active && !next.active,
);
export function BoardScreen({ address }: ScreenProps) {
  return <ProjectScope key={address.project} address={address} />;
}
function createProjectsSelector() {
  let prevRegistry: readonly Project[] | undefined;
  let prevScope = '';
  let prevIds: readonly string[] = [];
  let prevMeta: readonly (SourceSnapshot['project'] | undefined)[] = [];
  let prevValue: readonly Project[] | undefined;
  return (state: ConsoleState, registry: readonly Project[], scope: string): readonly Project[] => {
    const ids = scope ? [scope] : registry.length ? registry.map(project => project.id) : Object.keys(state.sources);
    if (prevValue && prevRegistry === registry && prevScope === scope && prevIds.length === ids.length
      && prevIds.every((id, index) => id === ids[index] && prevMeta[index] === state.sources[id]?.project)) {
      return prevValue;
    }
    const entries: Project[] = scope
      ? [registry.find(project => project.id === scope) ?? { id: scope, name: String(state.sources[scope]?.project?.name ?? scope) }]
      : registry.length ? [...registry] : ids.map(id => ({ id, name: String(state.sources[id]?.project?.name ?? id) }));
    const next = reconcile(prevValue, entries.map(project => {
      const fallback = state.sources[project.id]?.project?.prefix;
      return { ...project, prefix: project.prefix || (typeof fallback === 'string' && fallback ? fallback : 'G') };
    }));
    prevRegistry = registry; prevScope = scope; prevIds = ids;
    prevMeta = ids.map(id => state.sources[id]?.project); prevValue = next;
    return next;
  };
}
function reconcileRows(prev: readonly BoardRow[], next: readonly BoardRow[]): readonly BoardRow[] {
  const byKey = new Map(prev.map(row => [taskKey(row), row]));
  const result = next.map(row => reconcile(byKey.get(taskKey(row)), row));
  return prev.length === result.length && result.every((row, index) => row === prev[index]) ? prev : result;
}
function createStatusTasksProjection() {
  let prev: readonly BoardRow[] = [];
  return (active: boolean, rows: readonly BoardTask[], projects: readonly Project[], index: TaskIndex): readonly BoardRow[] => {
    if (!active) return prev;
    const next = boardRows(rows.filter(task => !taskEnded(task) && !task.closed), projects)
      .map(task => ({ ...task, hint: taskHint(task, index, projects) }))
      .sort((a, b) => a.goalLabel.localeCompare(b.goalLabel, 'en', { numeric: true })
        || a.goal.localeCompare(b.goal, 'en') || (a.seq ?? 0) - (b.seq ?? 0));
    prev = reconcileRows(prev, next);
    return prev;
  };
}
function useBoardData(address: ScreenProps['address'], detailAddress: string) {
  const header = useHeaderProjects(), registry = useBoardValue(header.projects);
  const [selectProjects] = useState(createProjectsSelector);
  const projects = useDataSelector(useCallback(
    state => selectProjects(state, registry, address.project),
    [selectProjects, registry, address.project],
  ));
  const search = useBoardSearch(address.search, address.project, projects, detailAddress);
  const headerPending = address.project ? false : header.pending;
  const headerComplete = address.project ? true : header.complete;
  const observation = useDataSelector(useCallback(state => {
    const readable = projects.filter(project => !project.error);
    const waiting = !projects.length || readable.some(project => !state.signals[project.id]?.base
      || state.sources[project.id]?.tasks === undefined);
    const pending = address.project ? waiting : headerPending || headerComplete && waiting;
    return { pending, complete: headerComplete && !pending && readable.length === projects.length };
  }, [address.project, projects, headerPending, headerComplete]));
  const view = address.boardView ?? 'status', blocked = searchBlocked(search, address.search);
  const statusVisible = view === 'status' && !blocked, goalsVisible = view === 'goals' && !blocked;
  const [projectBoard] = useState(createBoardProjection);
  const board = useDataSelector(useCallback(
    state => projectBoard(state, projects, address.project, address.search, search.result),
    [projectBoard, projects, address.project, address.search, search.result],
  ));
  const index = useMemo(() => taskIndex(board.all), [board.all]);
  const [projectTasks] = useState(createStatusTasksProjection);
  const tasks = useMemo(
    () => projectTasks(statusVisible, board.rows, projects, index),
    [projectTasks, statusVisible, board.rows, projects, index],
  );
  return {
    projects, search, board, taskIndex: index, allTasks: board.all, tasks,
    observation, registryError: header.error, statusVisible, goalsVisible,
  };
}
function useBoardValue<T>(value: T): T {
  const [previous, remember] = useState(value);
  const next = reconcile(previous, value);
  if (next !== previous) remember(next);
  return next;
}
function findTaskRow(root: HTMLElement | null, key: string) {
  return [...root?.querySelectorAll<HTMLElement>('[data-board-key]') ?? []]
    .find(cell => cell.dataset.boardKey === key && focusReady(cell.closest<HTMLElement>('tr')))
    ?.closest<HTMLElement>('tr') ?? null;
}
function rememberTaskOpener(root: HTMLElement | null, key: string) {
  const row = findTaskRow(root, key);
  const active = document.activeElement;
  if (row && !(active instanceof HTMLElement && row.contains(active) && focusReady(active))) row.focus({ preventScroll: true });
}
function useBoardPanel(
  address: ScreenProps['address'],
  content: RefObject<HTMLDivElement | null>,
) {
  const navigate = useNavigate(), currentProject = useContext(CurrentProjectContext);
  const openTask = address.list === 'tasks' ? resolveTaskRef(address, currentProject) : null;
  const openTaskKey = openTask ? taskKey({ project: openTask.project, goal: openTask.goal, id: openTask.task }) : '';
  const lastTaskKey = useRef('');
  useLayoutEffect(() => { if (openTaskKey) lastTaskKey.current = openTaskKey; }, [openTaskKey]);
  const listHref = boardHref(address, address.boardView ?? 'status');
  const closeTask = useCallback(() => { navigate(listReturnHref(address)); }, [address, navigate]);
  const open = useCallback((task: BoardTask) => {
    const key = taskKey(task);
    if (openTaskKey === key) { closeTask(); return; }
    lastTaskKey.current = key;
    rememberTaskOpener(content.current, key);
    navigate(boardTaskHref(task, listHref));
  }, [openTaskKey, closeTask, listHref, navigate, content]);
  const fallbackFocus = useCallback(() =>
    [...content.current?.querySelectorAll<HTMLElement>('.table-scroll') ?? []].find(focusReady) ?? null, [content]);
  const taskReturnFocus = useCallback(
    () => (lastTaskKey.current ? findTaskRow(content.current, lastTaskKey.current) : null) ?? fallbackFocus(),
    [content, fallbackFocus],
  );
  const priorities = usePriorityPanel(), priorityShown = priorities.panelOpen && !openTask;
  const panelFocus = usePriorityPanelFocus({ scope: address.project, priorityShown, contentRef: content, fallbackFocus });
  const togglePriority = (fromMenu = false) => {
    if (openTask) {
      priorities.setPanelOpen(true);
      panelFocus.requestPriorityTitle(fromMenu);
      closeTask();
      return;
    }
    const next = !priorityShown;
    priorities.setPanelOpen(next);
    if (next) panelFocus.requestPriorityTitle(fromMenu);
  };
  return {
    openTask, openTaskKey, closeTask, open, priorities, priorityShown,
    togglePriority, taskReturnFocus, panelFocus,
  };
}
function useMountedViews(statusVisible: boolean, goalsVisible: boolean) {
  const [mounted, setMounted] = useState(() => ({ status: statusVisible, goals: goalsVisible }));
  if (statusVisible && !mounted.status || goalsVisible && !mounted.goals) {
    setMounted({ status: mounted.status || statusVisible, goals: mounted.goals || goalsVisible });
  }
  return mounted;
}
function boardDetail(panel: ReturnType<typeof useBoardPanel>, address: ScreenProps['address'], projects: readonly Project[]) {
  if (panel.openTask) return taskPanelDetail(address, detailTargetKey(panel.openTask), { onClose: panel.closeTask });
  return panel.priorityShown ? priorityPanelDetail(projects, address.project) : undefined;
}
function ProjectScope({ address }: ScreenProps) {
  const navigate = useNavigate(), content = useRef<HTMLDivElement>(null);
  const [filter, onFilter] = useState<ReadonlySet<string>>(() => new Set());
  const [chip, onChip] = useState('');
  const revision = useProjectSelectionRevision(), consumed = useRef(revision);
  useLayoutEffect(() => {
    if (consumed.current === revision) return;
    consumed.current = revision;
    onFilter(new Set()); onChip('');
  }, [revision]);
  const [grouped, setGrouped] = useState(() => readPreference('boardProjectGroups') === 'on');
  const panel = useBoardPanel(address, content);
  const { search, statusVisible, goalsVisible, ...data } = useBoardData(address, panel.openTaskKey);
  const mountedViews = useMountedViews(statusVisible, goalsVisible);
  const context: BoardContext = { address, ...data, search, grouped, selectedTask: panel.openTaskKey, onOpen: panel.open };
  const clear = () => { onFilter(new Set()); onChip(''); navigate(boardHref(address, address.boardView ?? 'status', true)); };
  const detail = boardDetail(panel, address, data.projects);
  const onPanelClose = panel.openTask ? panel.closeTask : () => panel.priorities.setPanelOpen(false);
  return <>
    <BoardTools address={address} grouped={grouped} setGrouped={setGrouped}
      priorityShown={panel.priorityShown} onTogglePriority={panel.togglePriority} />
    <PanelLayout detail={detail} onClose={onPanelClose}
      memoryKey="board" returnFocus={panel.panelFocus.returnFocus}
      detailReturnFocus={panel.openTask ? panel.taskReturnFocus : undefined}>
      <div className="board-content" ref={content}>
        <ProjectErrors projects={data.projects.filter(project => !address.project || project.id === address.project)} />
        <SearchNotice search={search} active={Boolean(address.search)} />
        <BoardObservation address={address} pending={data.observation.pending} registryError={data.registryError} />
        <ReloadActivity mode={statusVisible ? 'visible' : 'hidden'}>
          {mountedViews.status && <BoardView active={statusVisible}>
            <StatusBoard {...context} filter={filter} onFilter={onFilter} chip={chip} onChip={onChip} grouped={grouped} />
            <EmptyBoard tasks={data.tasks} filter={filter} chip={chip} query={address.search} clear={clear}
              complete={address.search ? Boolean(search.result && !search.result.partial) : data.observation.complete} />
          </BoardView>}
        </ReloadActivity>
        <ReloadActivity mode={goalsVisible ? 'visible' : 'hidden'}>
          {mountedViews.goals && <BoardView active={goalsVisible}>
            <GoalBoard {...context} />
          </BoardView>}
        </ReloadActivity>
      </div>
    </PanelLayout>
  </>;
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
