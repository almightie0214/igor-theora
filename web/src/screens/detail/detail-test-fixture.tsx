import { act, render } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useLayoutEffect, useState } from 'react';
import type { MouseEvent } from 'react';
import detailStyles from './detail.css?raw';
import workspaceLayoutStyles from '../workspace/layout.css?raw';
import { readAddress } from '../../app/address';
import type { Address } from '../../app/address';
import { applyLanguage } from '../../app/language';
import { CurrentProjectContext, useAddress, useNavigate } from '../../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import type { Fetch, SourceSnapshot } from '../../data';
import { deferred } from '../../data/test-helpers';
import { useMedia } from '../../shell/environment';
import { ShellServices } from '../../shell/ShellServices';
import { ResponsivePanes } from '../workspace/ResponsivePanes';
import type { Pane } from '../workspace/navigation';
import { WorkspaceLayout } from '../workspace/WorkspaceLayout';
import type { OverviewTask } from './OverviewTab';
import type { DetailTabRegistration, DetailTabSlotProps, DetailTabSlots } from './tabs';
import { TaskDetail } from './TaskDetail';
import type { GoalDetail } from './useTaskDetail';
import { WorkspaceDetail } from './WorkspaceDetail';
import type { WorkspaceDetailLifecycle } from './WorkspaceDetail';

export type TargetReply =
  | { kind: 'ok'; body: unknown }
  | { kind: 'error'; status: number; body?: unknown }
  | { kind: 'deferred'; onRequest: (resolve: (body: unknown, status?: number) => void, signal?: AbortSignal | null) => void };

export type DetailCall = {
  method: string;
  path: string;
  target: string;
  signal?: AbortSignal | null;
};

export type DetailDataConfig = {
  tasks?: Record<string, OverviewTask>;
  goals?: Record<string, GoalDetail>;
  responses?: Record<string, TargetReply | readonly TargetReply[]>;
  sources?: Record<string, SourceSnapshot>;
  currentProject?: string;
};

export const fixedClock = Date.parse('2026-11-18T12:00:00Z');

export function makeTaskDetail(project: string, goal: string, id: string, extra: Partial<OverviewTask> = {}): OverviewTask {
  return {
    project, goal, id, seq: id === 'T-1' ? 1 : 2, title: `${project} ${goal}/${id} title`,
    project_name: project === 'A' ? 'Alpha' : project === 'B' ? 'Beta' : project,
    goal_seq: goal === 'G-1' ? 1 : 2, goal_title: `${project} Goal ${goal}`,
    status: 'ready', attempt: 1, round: 2,
    spec: `SPEC_${project}_${goal}_${id}`,
    brief: { why: `WHY_${project}_${goal}_${id}`, what: `WHAT_${project}_${goal}_${id}`, how: `HOW_${project}_${goal}_${id}` },
    touches: [`${project}/${id}.ts`], merged_commit: '',
    before: [], after: [], related: [], runs: [],
    human_questions: [], pending_inputs: [],
    execution_control: { available: true, generation: 1 },
    execution: { generation: 1, selected: false, active: false },
    ...extra,
  };
}

export function makeGoalDetail(project: string, id: string, extra: Partial<GoalDetail> = {}): GoalDetail {
  return {
    project, id, seq: id === 'G-1' ? 1 : 2, title: `${project} Goal ${id}`,
    summary: `SUMMARY_${project}_${id}`, spec: `GOAL_SPEC_${project}_${id}`, design: `GOAL_DESIGN_${project}_${id}`,
    status: 'open', execution: { available: true, generation: 1 },
    tasks: [makeTaskDetail(project, id, 'T-1'), makeTaskDetail(project, id, 'T-2')],
    ...extra,
  };
}

function responseKey(url: URL): string {
  const project = url.searchParams.get('project') || '';
  if (url.pathname.startsWith('/api/task/')) {
    const rest = decodeURIComponent(url.pathname.slice('/api/task/'.length));
    return `task:${project}/${rest}`;
  }
  if (url.pathname.startsWith('/api/goal/')) {
    const goal = decodeURIComponent(url.pathname.slice('/api/goal/'.length));
    return `goal:${project}/${goal}`;
  }
  return `${url.pathname}${url.search}`;
}

function toResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status });
}

function defaultLogRead(path: string, method = 'GET') {
  if (method !== 'GET') return;
  if (path.startsWith('/api/log/')) return toResponse([], 200);
  if (path.startsWith('/log/')) return new Response('', { status: 200 });
}

/** Pure data & transport fixture separated from React mounting. */
export function createDetailDataFixture(config: DetailDataConfig = {}) {
  const tasks: Record<string, OverviewTask> = {
    'A/G-1/T-1': makeTaskDetail('A', 'G-1', 'T-1', {
      after: ['T-2'],
      related: [makeTaskDetail('A', 'G-1', 'T-2')],
    }),
    'A/G-1/T-2': makeTaskDetail('A', 'G-1', 'T-2'),
    'B/G-1/T-1': makeTaskDetail('B', 'G-1', 'T-1'),
    'B/G-1/T-2': makeTaskDetail('B', 'G-1', 'T-2', {
      status: 'done', merged_commit: '1234567890abcdef', updated_at: '2026-11-18T11:55:00Z',
    }),
    ...config.tasks,
  };
  const goals: Record<string, GoalDetail> = {
    'A/G-1': makeGoalDetail('A', 'G-1', { tasks: [tasks['A/G-1/T-1'], tasks['A/G-1/T-2']] }),
    'B/G-1': makeGoalDetail('B', 'G-1', { tasks: [tasks['B/G-1/T-1'], tasks['B/G-1/T-2']] }),
    ...config.goals,
  };
  const calls: DetailCall[] = [];
  const counts = new Map<string, number>();
  const custom = config.responses ?? {};

  const pickReply = (key: string): TargetReply | undefined => {
    const entry = custom[key];
    if (!entry) return;
    if (!Array.isArray(entry)) return entry as TargetReply;
    const list = entry as readonly TargetReply[];
    const index = counts.get(key) ?? 0;
    counts.set(key, index + 1);
    return list[Math.min(index, list.length - 1)];
  };

  const fetch: Fetch = async (path, init) => {
    const url = new URL(path, 'http://console.local');
    const target = responseKey(url);
    calls.push({ method: init.method ?? 'GET', path, target, signal: init.signal });
    const configured = pickReply(target);
    if (configured?.kind === 'ok') return toResponse(configured.body, 200);
    if (configured?.kind === 'error') return toResponse(configured.body ?? { error: `HTTP ${configured.status}` }, configured.status);
    if (configured?.kind === 'deferred') {
      const wait = deferred<Response>();
      configured.onRequest((body, status = 200) => wait.resolve(toResponse(body, status)), init.signal);
      return wait.promise;
    }
    const logRead = defaultLogRead(url.pathname, init.method);
    if (logRead) return logRead;
    if (target.startsWith('task:')) {
      const item = tasks[target.slice('task:'.length)];
      return item ? toResponse(item, 200) : toResponse({ error: `not found: ${target}` }, 404);
    }
    if (target.startsWith('goal:')) {
      const item = goals[target.slice('goal:'.length)];
      return item ? toResponse(item, 200) : toResponse({ error: `not found: ${target}` }, 404);
    }
    return toResponse({ error: `unexpected request: ${path}` }, 404);
  };

  const store = new ConsoleStore(new ApiClient(fetch));
  store.setVisible(true);
  const currentProject = config.currentProject ?? 'A';
  const defaultSources: Record<string, SourceSnapshot> = {
    A: {
      project: { id: 'A', name: 'Alpha', prefix: 'AL' },
      execution: { available: true, generation: 1 },
      tasks: [tasks['A/G-1/T-1'], tasks['A/G-1/T-2']],
      goals: [{ id: 'G-1', seq: 1, title: 'Alpha Goal G-1', status: 'open' }],
      graph_tasks: [],
    },
    B: {
      project: { id: 'B', name: 'Beta', prefix: 'BE' },
      execution: { available: true, generation: 1 },
      tasks: [tasks['B/G-1/T-1'], tasks['B/G-1/T-2']],
      goals: [{ id: 'G-1', seq: 1, title: 'Beta Goal G-1', status: 'open' }],
      graph_tasks: [],
    },
    ...config.sources,
  };
  store.base({
    sources: Object.entries(defaultSources).map(([project, snapshot]) => ({
      project, current: project === currentProject, after: 1, snapshot,
    })),
  });
  return { store, calls, tasks, goals };
}

export type DetailDataFixture = ReturnType<typeof createDetailDataFixture>;

export function applyDetailLanguage(code = 'ko') {
  const english: Record<string, string> = {
    'Task 상세': 'Task details', '로그': 'Log', '개요': 'Overview', '결정': 'Decisions',
    '원본 보기': 'View original', '복사': 'Copy', '뒤로': 'Back', '닫기': 'Close',
    '불러오는 중…': 'Loading…', '새로고침 중': 'Refreshing', '조회 실패': 'Query failed',
    '다시 시도': 'Try again', '대상을 찾을 수 없습니다.': 'Target not found.',
    '답변 · 지시': 'Answer · Instruction', '지시': 'Instruction', '완료': 'Done',
    '시도 {0} · 검토 {1}회차': 'Attempt {0} · Review round {1}',
  };
  applyLanguage({
    langCode: code,
    languages: [{ code: 'ko', name: '한국어' }, { code: 'en', name: 'English' }],
    t: (id, ...args) => (code === 'en' ? english[id] ?? id : id)
      .replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
}

export function setMediaMatch(matches: (query: string) => boolean) {
  const descriptor = Object.getOwnPropertyDescriptor(window, 'matchMedia');
  Object.defineProperty(window, 'matchMedia', {
    configurable: true,
    writable: true,
    value: (query: string) => ({
      matches: matches(query),
      media: query,
      onchange: null,
      addEventListener() { /* static in test */ },
      removeEventListener() { /* static in test */ },
      addListener() { /* static in test */ },
      removeListener() { /* static in test */ },
      dispatchEvent: () => false,
    }),
  });
  return () => {
    if (descriptor) Object.defineProperty(window, 'matchMedia', descriptor);
  };
}

export type MountDetailOptions = {
  path: string;
  active?: boolean;
  keepStorage?: boolean;
  tabSlots?: DetailTabSlots;
  registrations?: readonly DetailTabRegistration[];
  copy?: (text: string) => Promise<void>;
  now?: number;
};

/** Mounts a single real TaskDetail host under ConsoleDataProvider + real ShellServices. */
export function mountTaskDetail(data: DetailDataFixture, options: MountDetailOptions) {
  if (!options.keepStorage) localStorage.clear();
  window.history.replaceState({}, '', options.path);
  const copied: string[] = [];
  const copy = options.copy ?? (async (text: string) => { copied.push(text); });
  let updateActive!: (value: boolean) => void;

  function Host() {
    const address = useAddress();
    const [active, setActive] = useState(options.active ?? true);
    useLayoutEffect(() => { updateActive = setActive; }, []);
    return <TaskDetail address={address} active={active} copy={copy}
      tabSlots={options.tabSlots} registrations={options.registrations} now={options.now ?? fixedClock} />;
  }

  const rendered = render(
    <ConsoleDataProvider store={data.store}>
      <ShellServices><Host /></ShellServices>
    </ConsoleDataProvider>,
  );

  const navigate = async (href: string) => {
    await act(async () => {
      window.history.pushState({}, '', href);
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
  };
  const setHostActive = async (value: boolean) => {
    await act(async () => { updateActive(value); });
  };
  const setDocumentVisible = async (visible: boolean) => {
    await act(async () => { data.store.setVisible(visible); });
  };

  return {
    ...rendered,
    user: userEvent.setup(),
    data,
    copied,
    navigate,
    setHostActive,
    setDocumentVisible,
  };
}

/** Minimal probe slot consumer that exposes received contract fields and triggers callbacks. */
export function createSlotProbe(name: string, sentinel: string, received: DetailTabSlotProps[]) {
  return function SlotProbe(props: DetailTabSlotProps) {
    received.push(props);
    const { taskRef, task, selected, hostActive, documentVisible, raw, address, onRawChange, onNavigate, onOpenTask } = props;
    return <div data-testid={`slot-${name}`}>
      <p>{sentinel}</p>
      <output data-testid={`slot-${name}-state`}>{JSON.stringify({
        taskRef, loadedTitle: task?.title ?? null, selected, hostActive, documentVisible, raw,
        run: address.run, decision: address.query.get('decision') ?? '',
      })}</output>
      <button type="button" onClick={() => onRawChange(!raw)}>{`${name}-toggle-raw`}</button>
      <button type="button" onClick={() => onOpenTask({ project: 'B', goal: 'G-1', id: 'T-2' })}>{`${name}-open-b-u`}</button>
      <button type="button" onClick={() => onNavigate('/tasks?project=A&view=goals')}>{`${name}-go-list`}</button>
    </div>;
  };
}

const surfaceStyles = `${workspaceLayoutStyles}\n${detailStyles}`;

export type MountWorkspaceSurfaceOptions = {
  path: string;
  width?: number;
  initialPane?: Pane;
  listVisible?: boolean;
  screenVisible?: boolean;
  preservedGoalPath?: string;
  tabSlots?: DetailTabSlots;
  preservedTabSlots?: DetailTabSlots;
  registrations?: readonly DetailTabRegistration[];
  now?: number;
};

type ProgressFixtureProps = {
  lifecycle: WorkspaceDetailLifecycle;
  expanded: boolean;
  hidePrimaryLink: boolean;
  onToggleExpand: () => void;
  onOpenHref: (href: string) => void;
};

function SurfaceProgress({ lifecycle, expanded, hidePrimaryLink, onToggleExpand, onOpenHref }: ProgressFixtureProps) {
  const follow = (href: string) => (event: MouseEvent<HTMLAnchorElement>) => {
    event.preventDefault();
    onOpenHref(href);
  };
  return <section className="surface-progress" aria-label="Goal 진행">
    <output data-testid="progress-lifecycle">{JSON.stringify(lifecycle)}</output>
    <ul>
      <li>
        {!hidePrimaryLink && (
          <a href="/task/G-1/T-1?project=A&source=A" onClick={follow('/task/G-1/T-1?project=A&source=A')}>T-1</a>
        )}
        <button type="button" aria-expanded={expanded} onClick={onToggleExpand}>A G-1/T-1 펼침</button>
        <div hidden={!expanded} inert={!expanded}>
          <a href="/task/G-1/T-1?project=A&source=A" onClick={follow('/task/G-1/T-1?project=A&source=A')}>로그 전체</a>
          <textarea aria-label="진행 초안" defaultValue="" />
        </div>
      </li>
      <li>
        <a href="/task/G-1/T-2?project=A&source=A" onClick={follow('/task/G-1/T-2?project=A&source=A')}>T-2</a>
      </li>
    </ul>
  </section>;
}

type SurfaceControllers = {
  setPane: (next: Pane) => void;
  setListVisible: (next: boolean) => void;
  setScreenVisible: (next: boolean) => void;
  setActiveGoal: (next: 'primary' | 'preserved') => void;
  setExpanded: (next: boolean) => void;
  setHidePrimaryLink: (next: boolean) => void;
};

type PreservedSlotProps = {
  address: Address;
  active: boolean;
  pane: Pane;
  visible: boolean;
  onPaneChange: (next: Pane) => void;
  onClose: () => void;
  tabSlots?: DetailTabSlots;
  registrations?: readonly DetailTabRegistration[];
  now: number;
};

function PreservedGoalSlot({
  address, active, pane, visible, onPaneChange, onClose, tabSlots, registrations, now,
}: PreservedSlotProps) {
  return <div className="surface-goal-slot" hidden={!active} inert={!active}>
    <ResponsivePanes
      pane={pane}
      onPaneChange={onPaneChange}
      progress={
        <WorkspaceDetail
          address={address}
          visible={visible}
          onClose={onClose}
          tabSlots={tabSlots}
          registrations={registrations}
          now={now}
        >
          {lifecycle => <section aria-label="보존 Goal 진행">
            <output data-testid="preserved-lifecycle">{JSON.stringify(lifecycle)}</output>
          </section>}
        </WorkspaceDetail>
      }
      chat={<div className="surface-chat"><textarea aria-label="보존 대화 작성" defaultValue="" /></div>}
    />
  </div>;
}

type SurfaceHostProps = {
  options: MountWorkspaceSurfaceOptions;
  preservedInitial: Address | null;
  onBackPress: () => void;
  onReady: (next: SurfaceControllers) => void;
};

function WorkspaceSurfaceHost({ options, preservedInitial, onBackPress, onReady }: SurfaceHostProps) {
  const address = useAddress();
  const navigate = useNavigate();
  const wide = useMedia('(width >= 1100px)');
  const phone = useMedia('(width < 760px)');
  const [pane, setPane] = useState<Pane>(options.initialPane ?? 'progress');
  const [listVisible, setListVisible] = useState(options.listVisible ?? false);
  const [screenVisible, setScreenVisible] = useState(options.screenVisible ?? true);
  const [activeGoal, setActiveGoal] = useState<'primary' | 'preserved'>('primary');
  const [expanded, setExpanded] = useState(false);
  const [hidePrimaryLink, setHidePrimaryLink] = useState(false);

  useLayoutEffect(() => {
    onReady({ setPane, setListVisible, setScreenVisible, setActiveGoal, setExpanded, setHidePrimaryLink });
  }, [onReady]);

  const displayBase = screenVisible && !(phone && listVisible) && (wide || pane === 'progress');
  const primaryVisible = displayBase && activeGoal === 'primary';
  const preservedVisible = displayBase && activeGoal === 'preserved';
  const closeHref = `/goal/${encodeURIComponent(address.goal || 'G-1')}?project=${encodeURIComponent(address.project || 'A')}`;
  const now = options.now ?? fixedClock;

  return <>
    <style>{surfaceStyles}</style>
    <div className="surface-header-probe" role="search">
      <input aria-label="헤더 검색" defaultValue="" />
    </div>
    <div className="surface-screen-wrap" hidden={!screenVisible} inert={!screenVisible}>
      <WorkspaceLayout
        listVisible={listVisible}
        onBack={() => { onBackPress(); setListVisible(true); }}
        list={<button type="button" onClick={() => setListVisible(false)}>Goal G-1 열기</button>}
      >
        <div className="surface-goal-slot" hidden={activeGoal !== 'primary'} inert={activeGoal !== 'primary'}>
          <ResponsivePanes
            pane={pane}
            onPaneChange={setPane}
            progress={
              <WorkspaceDetail
                address={address}
                visible={primaryVisible}
                onClose={() => navigate(closeHref)}
                tabSlots={options.tabSlots}
                registrations={options.registrations}
                now={now}
              >
                {lifecycle => <SurfaceProgress
                  lifecycle={lifecycle}
                  expanded={expanded}
                  hidePrimaryLink={hidePrimaryLink}
                  onToggleExpand={() => setExpanded(open => !open)}
                  onOpenHref={href => navigate(href)}
                />}
              </WorkspaceDetail>
            }
            chat={<div className="surface-chat"><textarea aria-label="대화 작성" defaultValue="" /></div>}
          />
        </div>
        {preservedInitial && (
          <PreservedGoalSlot
            address={preservedInitial}
            active={activeGoal === 'preserved'}
            pane={pane}
            visible={preservedVisible}
            onPaneChange={setPane}
            onClose={() => navigate('/goal/G-1?project=A')}
            tabSlots={options.preservedTabSlots}
            registrations={options.registrations}
            now={now}
          />
        )}
      </WorkspaceLayout>
    </div>
  </>;
}

/**
 * Single-mount fixture combining WorkspaceLayout, ResponsivePanes, WorkspaceDetail,
 * an external header input, and an optional hidden preserved Goal using real CSS rules.
 */
export function mountWorkspaceDetailSurface(data: DetailDataFixture, options: MountWorkspaceSurfaceOptions) {
  localStorage.clear();
  window.innerWidth = options.width ?? 1200;
  window.history.replaceState({}, '', options.path);
  let backPresses = 0;
  let controls!: SurfaceControllers;
  const preservedInitial: Address | null = options.preservedGoalPath
    ? readAddress(new URL(options.preservedGoalPath, window.location.origin), { currentProject: 'A' })
    : null;
  const bindControls = (next: SurfaceControllers) => { controls = next; };

  const rendered = render(
    <ConsoleDataProvider store={data.store}>
      <CurrentProjectContext value="A">
        <ShellServices>
          <WorkspaceSurfaceHost
            options={options}
            preservedInitial={preservedInitial}
            onBackPress={() => { backPresses++; }}
            onReady={bindControls}
          />
        </ShellServices>
      </CurrentProjectContext>
    </ConsoleDataProvider>,
  );
  // Initialize happy-dom's native media listener state.
  act(() => { window.dispatchEvent(new Event('resize')); });

  const resize = async (width: number) => {
    await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
  };
  const navigate = async (href: string) => {
    await act(async () => {
      window.history.pushState({}, '', href);
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
  };
  const setDocumentVisible = async (visible: boolean) => {
    await act(async () => { data.store.setVisible(visible); });
  };

  return {
    ...rendered,
    user: userEvent.setup(),
    data,
    resize,
    navigate,
    setDocumentVisible,
    setPane: async (next: Pane) => { await act(async () => { controls.setPane(next); }); },
    setListVisible: async (next: boolean) => { await act(async () => { controls.setListVisible(next); }); },
    setScreenVisible: async (next: boolean) => { await act(async () => { controls.setScreenVisible(next); }); },
    setActiveGoal: async (next: 'primary' | 'preserved') => { await act(async () => { controls.setActiveGoal(next); }); },
    setExpanded: async (next: boolean) => { await act(async () => { controls.setExpanded(next); }); },
    setHidePrimaryLink: async (next: boolean) => { await act(async () => { controls.setHidePrimaryLink(next); }); },
    getBackPresses: () => backPresses,
  };
}
