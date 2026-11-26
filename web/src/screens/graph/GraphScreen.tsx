import { useCallback, useContext, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { RefObject } from 'react';
import { Link } from 'react-aria-components';
import type { ScreenProps } from '../../app/route';
import { CurrentProjectContext, useNavigate } from '../../app/navigation';
import { t } from '../../app/language';
import { useDataSelector } from '../../data';
import type { ConsoleState } from '../../data';
import { useHeaderProjects } from '../../header/HeaderServices';
import { Button } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { PanelLayout } from '../../shell/PanelLayout';
import { focusReady } from '../../shell/ScreenRegion';
import { boardHref, boardTaskHref } from '../board/addresses';
import { BoardTools } from '../board/BoardTools';
import { usePriorities } from '../board/drag/Priorities';
import { priorityPanelDetail } from '../board/drag/PriorityPanel';
import { usePriorityPanelFocus } from '../board/drag/menu-handoff';
import { useBoardSearch } from '../board/search';
import { searchMessage, taskKey } from '../board/model';
import type { Project } from '../board/model';
import { detailTargetKey } from '../detail/detail-state';
import { listReturnHref, resolveTaskRef } from '../detail/navigation';
import { taskPanelDetail } from '../detail/RetainedTaskDetail';
import { createGraphProjection } from './model';
import type { GraphTask } from './model';
import { GraphGoal } from './GraphGoal';
import type { Pick } from './GraphNode';
import type { Calculator } from './layout';
import { LastChecked } from './LastChecked';
import './graph.css';

function useGraphData(address: ScreenProps['address'], detailAddress: string) {
  const registry = useHeaderProjects();
  const metadata = useDataSelector(state => Object.entries(state.sources).map(([id, source]) => ({
    id, name: String(source.project?.name ?? id), prefix: String(source.project?.prefix ?? ''),
  })));
  const projectKey = JSON.stringify((registry.projects.length ? registry.projects : metadata).map(project => ({
    ...project, prefix: metadata.find(item => item.id === project.id)?.prefix || (project as Project).prefix,
  })));
  const projects = useMemo(() => JSON.parse(projectKey) as Project[], [projectKey]);
  const search = useBoardSearch(address.search, address.project, projects, detailAddress);
  const { project, search: query } = address;
  const projectGraph = useMemo(() => createGraphProjection(), []);
  const select = useMemo(() => (state: ConsoleState) => projectGraph(state, projects, project, query, search.result), [projectGraph, projects, project, query, search.result]);
  const selected = useDataSelector(select);
  const groups = Object.values(selected);
  const ready = useDataSelector(state => {
    const ids = address.project ? [address.project] : projects.filter(p => !p.error).map(p => p.id);
    return ids.length > 0 && ids.every(id => !!state.signals[id]?.base && Array.isArray(state.sources[id]?.tasks) && Array.isArray(state.sources[id]?.goals));
  });
  return { groups, ready, search, registry, projects };
}
function feedbackState(data: ReturnType<typeof useGraphData>, filtered: boolean) {
  const { ready, search, registry, projects } = data;
  const error = search.error?.message || searchMessage(search.result) || registry.error
    || projects.filter(p => p.error).map(p => `${p.name}: ${p.error}`).join(' · ');
  const loading = !ready || filtered && !search.result && !search.error;
  const complete = ready && !error && (!filtered || !!search.result && !search.result.partial);
  return { error, loading, complete };
}
function GraphFeedback({ data, address }: { data: ReturnType<typeof useGraphData>; address: ScreenProps['address'] }) {
  const navigate = useNavigate(), filtered = !!address.search, { search, groups } = data;
  const { error, loading, complete } = feedbackState(data, filtered);
  return <>
    {error && <Callout kind="error">{error}{filtered && <Button size="small" onPress={search.refresh}>{t('다시 시도')}</Button>}</Callout>}
    {loading && !groups.length && <div className="graph-loading" role="status" aria-label={t('불러오는 중')}><div /><div /><div /></div>}
    {search.loading && search.result && <p role="status">{t('새로고침 중')}</p>}
    {search.error && search.at && <p><LastChecked at={search.at} /></p>}
    {complete && !groups.length && <div className="graph-empty">{filtered ? t('일치하는 Task가 없습니다.') : t('열린 Goal이 없습니다.')}{' '}
      {filtered ? <Button onPress={() => {
        const url = new URL(address.url); url.searchParams.delete('q'); url.searchParams.delete('page'); navigate(url.pathname + url.search);
      }}>{t('필터 지우기')}</Button> : <Link href="/projects">{t('프로젝트 보기')}</Link>}
    </div>}
  </>;
}
function findGraphNode(root: HTMLElement | null, pick: Pick | null, key: string): HTMLElement | null {
  if (!root) return null;
  if (pick && pick.task === key) {
    const goal = [...root.querySelectorAll<HTMLElement>('[data-graph-goal]')]
      .find(section => section.dataset.graphGoal === pick.goal);
    const exact = [...goal?.querySelectorAll<HTMLElement>('.graph-node[data-task]') ?? []]
      .find(node => node.dataset.task === pick.task && focusReady(node));
    if (exact) return exact;
  }
  return [...root.querySelectorAll<HTMLElement>('.graph-node[data-task]')]
    .find(node => node.dataset.task === key && focusReady(node)) ?? null;
}
function GraphContent({ address, data, calculator, contentRef, pick, onPick, onClear, onOpen }: ScreenProps & {
  data: ReturnType<typeof useGraphData>; calculator?: Calculator; contentRef: RefObject<HTMLElement | null>;
  pick: Pick | null; onPick: (next: Pick) => void; onClear: () => void; onOpen: (task: GraphTask, next: Pick) => void;
}) {
  const { groups } = data;
  return <main className="graph-screen" ref={contentRef} onKeyDown={event => {
    if (event.key === 'Escape' && !event.defaultPrevented) onClear();
  }}>
    <h1 className="graph-sr-only">{t('Task 보드')}</h1>
    <GraphFeedback data={data} address={address} />
    {groups.map(group => <GraphGoal key={group.key} group={group} picked={pick?.goal === group.key ? pick.task : undefined}
      onPick={onPick} onClear={onClear} onOpen={onOpen} calculator={calculator} />)}
  </main>;
}
/** The graph is the third view of /tasks, so it shares the board's view menu,
 * priority toggle and right-side panel layout instead of a second tool set. */
export function GraphScreen({ address, calculator }: ScreenProps & { calculator?: Calculator }) {
  const navigate = useNavigate(), currentProject = useContext(CurrentProjectContext), content = useRef<HTMLElement>(null);
  const openTask = address.list === 'tasks' ? resolveTaskRef(address, currentProject) : null;
  const openTaskKey = openTask ? taskKey({ project: openTask.project, goal: openTask.goal, id: openTask.task }) : '';
  const lastTaskKey = useRef('');
  useLayoutEffect(() => { if (openTaskKey) lastTaskKey.current = openTaskKey; }, [openTaskKey]);
  const data = useGraphData(address, openTaskKey);
  const [pick, setPick] = useState<Pick | null>(null);
  const openerPick = useRef<Pick | null>(null);
  if (pick && !data.groups.some(group => group.key === pick.goal && !!group.nodes[pick.task])) setPick(null);
  const onPick = useCallback((next: Pick) => setPick(previous => previous?.goal === next.goal && previous.task === next.task ? null : next), []);
  const onClear = useCallback(() => setPick(null), []);
  const listHref = boardHref(address, 'graph');
  const closeTask = useCallback(() => { navigate(listReturnHref(address)); }, [address, navigate]);
  const onOpen = useCallback((task: GraphTask, next: Pick) => {
    if (openTaskKey === next.task) {
      setPick(null);
      closeTask();
      return;
    }
    setPick(next);
    openerPick.current = next;
    lastTaskKey.current = next.task;
    navigate(boardTaskHref(task, listHref));
  }, [openTaskKey, closeTask, navigate, listHref]);
  const priorities = usePriorities(data.projects, address.project), priorityShown = priorities.panelOpen && !openTask;
  const fallbackFocus = useCallback(() =>
    [...content.current?.querySelectorAll<HTMLElement>('.graph-scroll') ?? []].find(focusReady) ?? null, []);
  const graphReturnFocus = useCallback(
    () => (lastTaskKey.current ? findGraphNode(content.current, openerPick.current, lastTaskKey.current) : null) ?? fallbackFocus(),
    [fallbackFocus],
  );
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
  const detail = openTask
    ? taskPanelDetail(address, detailTargetKey(openTask), { onClose: closeTask })
    : priorityShown ? priorityPanelDetail(data.projects, address.project) : undefined;
  return <>
    <BoardTools address={address} priorityShown={priorityShown} onTogglePriority={togglePriority} />
    <PanelLayout detail={detail} onClose={openTask ? closeTask : () => priorities.setPanelOpen(false)}
      memoryKey="board" returnFocus={panelFocus.returnFocus}
      detailReturnFocus={openTask ? graphReturnFocus : undefined}>
      <GraphContent address={address} data={data} calculator={calculator} contentRef={content}
        pick={pick} onPick={onPick} onClear={onClear} onOpen={onOpen} />
    </PanelLayout>
  </>;
}
