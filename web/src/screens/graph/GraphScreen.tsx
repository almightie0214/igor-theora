import { useCallback, useMemo, useRef, useState } from 'react';
import type { RefObject } from 'react';
import { Link } from 'react-aria-components';
import type { ScreenProps } from '../../app/route';
import { taskHref } from '../../app/address';
import { useNavigate } from '../../app/navigation';
import { t } from '../../app/language';
import { useDataSelector } from '../../data';
import type { ConsoleState } from '../../data';
import { useHeaderProjects } from '../../header/HeaderServices';
import { Button } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { PanelLayout } from '../../shell/PanelLayout';
import { focusReady } from '../../shell/ScreenRegion';
import { BoardTools } from '../board/BoardTools';
import { usePriorities } from '../board/drag/Priorities';
import { priorityPanelDetail } from '../board/drag/PriorityPanel';
import { usePriorityPanelFocus } from '../board/drag/menu-handoff';
import { useBoardSearch } from '../board/search';
import { searchMessage } from '../board/model';
import type { Project } from '../board/model';
import { createGraphProjection } from './model';
import type { GraphTask } from './model';
import { GraphGoal } from './GraphGoal';
import type { Pick } from './GraphNode';
import type { Calculator } from './layout';
import { LastChecked } from './LastChecked';
import './graph.css';

function useGraphData(address: ScreenProps['address']) {
  const registry = useHeaderProjects();
  const metadata = useDataSelector(state => Object.entries(state.sources).map(([id, source]) => ({
    id, name: String(source.project?.name ?? id), prefix: String(source.project?.prefix ?? ''),
  })));
  const projectKey = JSON.stringify((registry.projects.length ? registry.projects : metadata).map(project => ({
    ...project, prefix: metadata.find(item => item.id === project.id)?.prefix || (project as Project).prefix,
  })));
  const projects = useMemo(() => JSON.parse(projectKey) as Project[], [projectKey]);
  const search = useBoardSearch(address.search, address.project, projects);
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
function GraphContent({ address, data, calculator, contentRef }: ScreenProps & {
  data: ReturnType<typeof useGraphData>; calculator?: Calculator; contentRef: RefObject<HTMLElement | null>;
}) {
  const navigate = useNavigate();
  const { groups } = data;
  const [pick, setPick] = useState<Pick | null>(null);
  if (pick && !groups.some(group => group.key === pick.goal && !!group.nodes[pick.task])) setPick(null);
  const onPick = useCallback((next: Pick) => setPick(previous => previous?.goal === next.goal && previous.task === next.task ? null : next), []);
  const onClear = useCallback(() => setPick(null), []);
  const query = address.url.search;
  const onOpen = useCallback((task: GraphTask, next: Pick) => {
    setPick(next);
    navigate(taskHref(`${task.goal}/${task.id}`, task.project, 'tasks', new URLSearchParams(query)));
  }, [navigate, query]);
  return <main className="graph-screen" ref={contentRef} onKeyDown={event => {
    if (event.key === 'Escape' && !event.defaultPrevented) setPick(null);
  }}>
    <h1 className="graph-sr-only">{t('Task 보드')}</h1>
    <GraphFeedback data={data} address={address} />
    {groups.map(group => <GraphGoal key={group.key} group={group} picked={pick?.goal === group.key ? pick.task : undefined}
      onPick={onPick} onClear={onClear} onOpen={onOpen} calculator={calculator} />)}
  </main>;
}
/** The graph is the third view of /tasks, so it shares the board's view menu,
 * priority toggle and right-side priority panel instead of a second tool set. */
export function GraphScreen({ address, calculator }: ScreenProps & { calculator?: Calculator }) {
  const data = useGraphData(address), content = useRef<HTMLElement>(null);
  const priorities = usePriorities(data.projects, address.project), priorityShown = priorities.panelOpen;
  const fallbackFocus = useCallback(() =>
    [...content.current?.querySelectorAll<HTMLElement>('.graph-scroll') ?? []].find(focusReady) ?? null, []);
  const panelFocus = usePriorityPanelFocus({ scope: address.project, priorityShown, contentRef: content, fallbackFocus });
  const togglePriority = (fromMenu = false) => {
    const next = !priorityShown;
    priorities.setPanelOpen(next);
    if (next) panelFocus.requestPriorityTitle(fromMenu);
  };
  const detail = priorityShown ? priorityPanelDetail(data.projects, address.project) : undefined;
  return <>
    <BoardTools address={address} priorityShown={priorityShown} onTogglePriority={togglePriority} />
    <PanelLayout detail={detail} onClose={() => priorities.setPanelOpen(false)} memoryKey="board" returnFocus={panelFocus.returnFocus}>
      <GraphContent address={address} data={data} calculator={calculator} contentRef={content} />
    </PanelLayout>
  </>;
}
