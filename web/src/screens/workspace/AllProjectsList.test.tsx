import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { applyLanguage } from '../../app/language';
import type { Row } from '../../data';
import workspaceRoute from './route';
import { head, task } from './screen-fixture';
import { readFixture } from './test-harness';

const threeProjects = [
  { id: 'A', name: 'Alpha', prefix: 'AL' },
  { id: 'B', name: 'Beta', prefix: 'BT' },
  { id: 'C', name: 'Gamma', prefix: 'GM' },
];

type FixtureOptions = {
  goalsA?: Row[];
  goalsB?: Row[];
  goalsC?: Row[];
  tasksA?: Row[];
  chats?: { id: number; project: string; title: string; asks?: number }[];
  finishedA?: { rev: string; goals: number };
  finishedB?: { rev: string; goals: number };
  finishedC?: { rev: string; goals: number };
  onHistory?: (project: string) => Response | Promise<Response>;
};

function setupLanguage() {
  applyLanguage({
    langCode: 'ko',
    languages: [{ code: 'ko', name: '한국어' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
}

function makeGoal(id: string, seq: number, title: string, status = 'open', stopped = false): Row {
  return { id, seq, title, status, stopped, done: 0, total: 2 };
}

function defaultFinishedResponse(url: URL, project: string, options: FixtureOptions): Response | Promise<Response> | null {
  if (url.pathname === '/api/project-board' && url.searchParams.get('finished') === '1') {
    const count = project === 'C' ? 1 : 2;
    const goals = Array.from({ length: count }, (_, i) => ({
      id: `G-9${i}`, seq: 90 + i, title: `${project} 끝난 Goal ${i + 1}`, status: 'done', done: 1, total: 1,
    }));
    return Response.json({ goals });
  }
  if (url.pathname === '/api/project-done') {
    if (options.onHistory) return options.onHistory(project);
    const count = project === 'C' ? 1 : 2;
    const groups = Array.from({ length: count }, (_, i) => ({
      project, goal: `G-9${i}`, activity_at: `2026-11-2${i}T00:00:00Z`,
    }));
    return Response.json({ groups, page: 1, total: groups.length, projects: threeProjects.filter(p => p.id === project) });
  }
  return null;
}

function makeThreeProjectFixture(options: FixtureOptions = {}) {
  setupLanguage();
  const goalsA = options.goalsA ?? [makeGoal('G-1', 1, 'Alpha 실행 Goal', 'open', false), makeGoal('G-2', 2, 'Alpha 질문 Goal', 'open', true)];
  const goalsB = options.goalsB ?? [makeGoal('G-3', 3, 'Beta 정지 Goal', 'open', true)];
  const goalsC = options.goalsC ?? [];
  const calls: string[] = [];
  const f = readFixture(async path => {
    calls.push(path);
    const url = new URL(path, 'http://fixture');
    const project = url.searchParams.get('project') || 'A';
    if (url.pathname === '/api/projects') return Response.json({ projects: threeProjects });
    if (url.pathname === '/api/quotas') return Response.json([]);
    if (url.pathname === '/api/settings') return Response.json({ roles: {}, models: {} });
    if (url.pathname === '/api/design') {
      return Response.json({
        projects: threeProjects,
        chats: options.chats ?? [
          { id: 10, project: 'A', title: 'Alpha 설계 대화' },
          { id: 20, project: 'B', title: 'Beta 질문 대화', asks: 1 },
          { id: 21, project: 'B', title: 'Beta 설계 대화 1' },
          { id: 22, project: 'B', title: 'Beta 설계 대화 2' },
        ],
      });
    }
    if (url.pathname.startsWith('/api/design/')) {
      const id = Number(url.pathname.slice('/api/design/'.length));
      return Response.json({ chat: { id, project, title: `대화 ${id}` }, turns: [], drafts: [] });
    }
    if (url.pathname.startsWith('/api/goal/')) {
      const goalId = url.pathname.slice('/api/goal/'.length);
      const list = project === 'A' ? goalsA : project === 'B' ? goalsB : goalsC;
      const found = list.find(entry => entry.id === goalId) ?? head(goalId, project);
      return Response.json({ ...found, project, design: '', spec: '', tasks: [task('t', goalId, project)] });
    }
    return defaultFinishedResponse(url, project, options) ?? Response.json({});
  });
  f.seed('A', {
    project: { id: 'A', name: 'Alpha', prefix: 'AL' },
    goals: goalsA,
    tasks: options.tasksA ?? [{ ...task('t-q', 'G-2', 'A'), status: 'paused', human_questions: [{ seq: 1 }] }],
    execution: { available: true, generation: 1 },
    finished: options.finishedA ?? { rev: 'rev-a', goals: 2 },
  });
  f.seed('B', {
    project: { id: 'B', name: 'Beta', prefix: 'BT' },
    goals: goalsB,
    tasks: [],
    execution: { available: true, generation: 1 },
    finished: options.finishedB ?? { rev: 'rev-b', goals: 2 },
  });
  f.seed('C', {
    project: { id: 'C', name: 'Gamma', prefix: 'GM' },
    goals: goalsC,
    tasks: [],
    execution: { available: true, generation: 1 },
    finished: options.finishedC ?? { rev: 'rev-c', goals: 1 },
  });
  const mount = () => {
    const mounted = render(<f.Wrapper><RoutedApp routes={[workspaceRoute]} /></f.Wrapper>);
    act(() => window.dispatchEvent(new Event('resize')));
    return mounted;
  };
  const finishedCalls = (project?: string) => calls.filter(path =>
    (path.startsWith('/api/project-board?finished=1') || path.startsWith('/api/project-done?'))
    && (!project || path.includes(`project=${project}`)),
  );
  return { ...f, calls, finishedCalls, mount };
}

beforeEach(() => {
  localStorage.clear();
  window.innerWidth = 1440;
  history.replaceState({}, '', '/');
});

it('shows cross-project attention with prefix chips, expands only running project A, reads B only on expand, and opens group links', async () => {
  const f = makeThreeProjectFixture();
  f.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const list = within(nav).getByRole('region', { name: 'Goal 목록' });

  // ① Attention contains A's Goal row and B's unnumbered chat row, each with its project prefix chip.
  const goalAttention = await within(list).findByRole('button', { name: /Alpha 질문 Goal/ });
  const chatAttention = await within(list).findByRole('button', { name: /Beta 질문 대화/ });
  expect(goalAttention.querySelector('[data-project-chip="A"]')?.textContent).toBe('AL');
  expect(chatAttention.querySelector('[data-project-chip="B"]')?.textContent).toBe('BT');

  // ② Only A (running Goal) is expanded; B (stopped Goal only) and C (quiet) stay collapsed.
  const toggleA = within(list).getByRole('button', { name: /Alpha.*진행 1/ });
  const toggleB = within(list).getByRole('button', { name: /Beta.*진행 1/ });
  const toggleC = within(list).getByRole('button', { name: /Gamma.*조용함/ });
  expect(toggleA.getAttribute('aria-expanded')).toBe('true');
  expect(toggleB.getAttribute('aria-expanded')).toBe('false');
  expect(toggleC.getAttribute('aria-expanded')).toBe('false');

  await waitFor(() => expect(f.finishedCalls('A')).toHaveLength(2));
  expect(f.finishedCalls('B')).toHaveLength(0);
  expect(f.finishedCalls('C')).toHaveLength(0);

  const rowA = toggleA.closest<HTMLElement>('[data-project-row="A"]')!;
  await waitFor(() => expect(within(rowA).getByRole('link', { name: /최근 끝남.*2/ })).toBeTruthy());
  expect(within(rowA).getByRole('link', { name: /설계 중.*1/ }).getAttribute('href')).toBe('/?project=A&group=designing');
  expect(within(rowA).getByRole('link', { name: /최근 끝남.*2/ }).getAttribute('href')).toBe('/?project=A&group=recent');

  // Expanding B triggers B's finished reads once and shows B's designing/recent counts; C stays unread.
  await user.click(toggleB);
  expect(toggleB.getAttribute('aria-expanded')).toBe('true');
  await waitFor(() => expect(f.finishedCalls('B')).toHaveLength(2));
  expect(f.finishedCalls('A')).toHaveLength(2);
  expect(f.finishedCalls('C')).toHaveLength(0);

  const rowB = toggleB.closest<HTMLElement>('[data-project-row="B"]')!;
  const designLinkB = await within(rowB).findByRole('link', { name: /설계 중.*2/ });
  const recentLinkB = await within(rowB).findByRole('link', { name: /최근 끝남.*2/ });
  expect(designLinkB.getAttribute('href')).toBe('/?project=B&group=designing');
  expect(recentLinkB.getAttribute('href')).toBe('/?project=B&group=recent');

  await user.click(designLinkB);
  expect(location.pathname + location.search).toBe('/?project=B&group=designing');
  const grid = await screen.findByRole('grid', { name: '설계 중' });
  expect(within(grid).getByText('Beta 설계 대화 1')).toBeTruthy();
  expect(within(grid).getByText('Beta 설계 대화 2')).toBeTruthy();
});

it('refreshes only expanded B history on tasks signal with unchanged finished.rev, recovers after failure, and never reads collapsed C', async () => {
  let failBHistory = false;
  let bHistoryCount = 0;
  const f = makeThreeProjectFixture({
    onHistory: project => {
      if (project === 'B') {
        bHistoryCount++;
        if (failBHistory) return Response.json({ error: 'beta history down' }, { status: 500 });
      }
      return Response.json({
        groups: [
          { project, goal: 'G-90', activity_at: '2026-11-20T00:00:00Z' },
          { project, goal: 'G-91', activity_at: '2026-11-21T00:00:00Z' },
        ],
        page: 1,
        total: 2,
        projects: threeProjects.filter(p => p.id === project),
      });
    },
  });
  f.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const list = within(nav).getByRole('region', { name: 'Goal 목록' });
  await waitFor(() => expect(f.finishedCalls('A')).toHaveLength(2));

  await user.click(await within(list).findByRole('button', { name: /Beta.*진행 1/ }));
  await waitFor(() => expect(f.finishedCalls('B')).toHaveLength(2));
  expect(bHistoryCount).toBe(1);
  expect(f.finishedCalls('C')).toHaveLength(0);

  // ③ Unchanged finished.rev + B tasks signal -> re-reads only B history; fails first, then recovers on next tasks signal.
  failBHistory = true;
  act(() => f.store.tables({ project: 'B', tables: ['tasks'] }));
  await waitFor(() => expect(bHistoryCount).toBe(2));
  expect(f.calls.filter(path => path.startsWith('/api/project-board?finished=1') && path.includes('project=B'))).toHaveLength(1);
  expect(f.finishedCalls('A')).toHaveLength(2);
  expect(f.finishedCalls('C')).toHaveLength(0);
  await waitFor(() => expect(within(list).getByText('최근 활동 미확인')).toBeTruthy());

  // Signal on collapsed C must not trigger any read for C.
  act(() => f.store.tables({ project: 'C', tables: ['tasks'] }));
  expect(f.finishedCalls('C')).toHaveLength(0);

  failBHistory = false;
  act(() => f.store.tables({ project: 'B', tables: ['tasks'] }));
  await waitFor(() => expect(bHistoryCount).toBe(3));
  await waitFor(() => expect(within(list).queryByText('최근 활동 미확인')).toBeNull());
  expect(f.finishedCalls('A')).toHaveLength(2);
  expect(f.finishedCalls('C')).toHaveLength(0);
});

it('persists toggled project expand state across unmount and remount', async () => {
  const first = makeThreeProjectFixture();
  const mounted = first.mount();
  const user = userEvent.setup();

  const list = () => within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  const toggleA = await within(list()).findByRole('button', { name: /Alpha.*진행 1/ });
  const toggleB = within(list()).getByRole('button', { name: /Beta.*진행 1/ });
  expect(toggleA.getAttribute('aria-expanded')).toBe('true');
  expect(toggleB.getAttribute('aria-expanded')).toBe('false');

  await user.click(toggleA);
  await user.click(toggleB);
  expect(toggleA.getAttribute('aria-expanded')).toBe('false');
  expect(toggleB.getAttribute('aria-expanded')).toBe('true');
  mounted.unmount();

  // ④ Fresh remount restores A collapsed, B expanded, C collapsed, and reads finished Goals only for B.
  const second = makeThreeProjectFixture();
  second.mount();
  const nextToggleA = await within(list()).findByRole('button', { name: /Alpha.*진행 1/ });
  const nextToggleB = within(list()).getByRole('button', { name: /Beta.*진행 1/ });
  const nextToggleC = within(list()).getByRole('button', { name: /Gamma.*조용함/ });
  expect(nextToggleA.getAttribute('aria-expanded')).toBe('false');
  expect(nextToggleB.getAttribute('aria-expanded')).toBe('true');
  expect(nextToggleC.getAttribute('aria-expanded')).toBe('false');
  await waitFor(() => expect(second.finishedCalls('B')).toHaveLength(2));
  expect(second.finishedCalls('A')).toHaveLength(0);
  expect(second.finishedCalls('C')).toHaveLength(0);
});

it('shows project prefix chips in collapsed sidebar with running dot on A and navigates to that project active list', async () => {
  const f = makeThreeProjectFixture();
  f.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  await within(nav).findByRole('button', { name: /Alpha.*진행 1/ });
  await user.click(within(nav).getByRole('button', { name: '사이드바 접기' }));

  // ⑤ Collapsed sidebar chips expose project name + active count, prefix text, and running dot on A only.
  const chipA = await within(nav).findByRole('link', { name: 'Alpha · 진행 1' });
  const chipB = within(nav).getByRole('link', { name: 'Beta · 진행 1' });
  const chipC = within(nav).getByRole('link', { name: 'Gamma · 진행 0' });
  expect(chipA.querySelector('[data-project-chip="A"]')?.textContent).toBe('AL');
  expect(chipB.querySelector('[data-project-chip="B"]')?.textContent).toBe('BT');
  expect(chipC.querySelector('[data-project-chip="C"]')?.textContent).toBe('GM');
  expect(chipA.querySelector('.shell-rail-dot')).toBeTruthy();
  expect(chipB.querySelector('.shell-rail-dot')).toBeNull();
  expect(chipC.querySelector('.shell-rail-dot')).toBeNull();

  await user.click(chipA);
  expect(location.pathname + location.search).toBe('/?project=A&group=active');
  const grid = await screen.findByRole('grid', { name: '진행 중' });
  expect(within(grid).getByText('Alpha 실행 Goal')).toBeTruthy();
});

it('keeps single-project flat groups when project A is selected, caps per-project active rows at 5, and includes project column in all-projects table', async () => {
  const sixGoals = Array.from({ length: 6 }, (_, i) => makeGoal(`G-${i + 1}`, i + 1, `Alpha 진행 ${i + 1}`, 'running'));
  const f = makeThreeProjectFixture({ goalsA: [...sixGoals, makeGoal('G-9', 9, 'Alpha 질문 Goal', 'paused')] });
  f.seed('A', {
    project: { id: 'A', name: 'Alpha', prefix: 'AL' },
    goals: [...sixGoals, makeGoal('G-9', 9, 'Alpha 질문 Goal', 'paused')],
    tasks: [{ ...task('t-q', 'G-9', 'A'), status: 'paused', human_questions: [{ seq: 1 }] }],
    execution: { available: true, generation: 1 },
    finished: { rev: 'rev-a', goals: 2 },
  });
  f.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const list = within(nav).getByRole('region', { name: 'Goal 목록' });

  // Per-project active cap at 5 with overflow link to /?project=A&group=active.
  await within(list).findByRole('button', { name: /Alpha 진행 1/ });
  const rowA = within(list).getByRole('button', { name: /Alpha.*진행 6/ }).closest<HTMLElement>('[data-project-row="A"]')!;
  const itemsA = rowA.querySelector<HTMLElement>('.workspace-project-items')!;
  expect(within(itemsA).getAllByRole('button', { name: /Alpha 진행 \d+/ })).toHaveLength(5);
  expect(within(itemsA).getByRole('link', { name: '1개 더 보기' }).getAttribute('href')).toBe('/?project=A&group=active');

  // All-projects group table shows the project column.
  act(() => {
    history.pushState({}, '', '/?group=attention');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  const allGrid = await screen.findByRole('grid', { name: '답이 필요함' });
  expect(within(allGrid).getByRole('columnheader', { name: /^프로젝트/ })).toBeTruthy();
  expect(within(allGrid).getByText('Alpha')).toBeTruthy();
  expect(within(allGrid).getByText('Beta')).toBeTruthy();

  // ⑥ Selecting project A restores standard single-project flat groups without project chips or collapsible rows.
  act(() => {
    history.pushState({}, '', '/?project=A');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await waitFor(() => expect(within(list).queryByRole('heading', { name: /^프로젝트/ })).toBeNull());
  expect(within(list).getByRole('heading', { name: /답이 필요함/ })).toBeTruthy();
  expect(within(list).getByRole('heading', { name: /진행 중/ })).toBeTruthy();
  expect(within(list).getByRole('heading', { name: /설계 중/ })).toBeTruthy();
  expect(within(list).getByRole('heading', { name: /최근 끝남/ })).toBeTruthy();
  expect(list.querySelector('[data-project-chip]')).toBeNull();
  expect(list.querySelector('[data-project-row]')).toBeNull();

  // Clicking a designing item directly works in single-project mode.
  await user.click(within(list).getByRole('button', { name: /Alpha 설계 대화/ }));
  expect(location.pathname).toBe('/design/10');
});

it('keeps latched project expansion, keyboard focus, and finished-Goal scope across live SSE state changes while updating collapsed running dots', async () => {
  const f = makeThreeProjectFixture();
  f.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const list = within(nav).getByRole('region', { name: 'Goal 목록' });

  const toggleA = await within(list).findByRole('button', { name: /Alpha.*진행 1/ });
  const toggleB = within(list).getByRole('button', { name: /Beta.*진행 1/ });
  expect(toggleA.getAttribute('aria-expanded')).toBe('true');
  expect(toggleB.getAttribute('aria-expanded')).toBe('false');
  await waitFor(() => expect(f.finishedCalls('A')).toHaveLength(2));
  expect(f.finishedCalls('B')).toHaveLength(0);
  expect(localStorage.getItem('workspace:project-expanded')).toBeNull();

  // Focus a link inside expanded project A before its last running Goal stops/completes via SSE.
  const rowA = toggleA.closest<HTMLElement>('[data-project-row="A"]')!;
  const recentLinkA = await within(rowA).findByRole('link', { name: /최근 끝남.*2/ });
  act(() => recentLinkA.focus());
  expect(document.activeElement).toBe(recentLinkA);

  // Stop/complete A's last running Goal and start a running Goal in collapsed B.
  act(() => {
    f.store.rows({
      source: 'A',
      goals: [makeGoal('G-1', 1, 'Alpha 실행 Goal', 'open', true), makeGoal('G-2', 2, 'Alpha 질문 Goal', 'open', true)],
    });
    f.store.rows({
      source: 'B',
      goals: [makeGoal('G-3', 3, 'Beta 실행 Goal', 'running', false)],
    });
  });

  // Expansion, focus, and A's finished-Goal read scope remain stable; B stays collapsed and unread.
  expect(toggleA.getAttribute('aria-expanded')).toBe('true');
  expect(toggleB.getAttribute('aria-expanded')).toBe('false');
  expect(recentLinkA.isConnected).toBe(true);
  expect(document.activeElement).toBe(recentLinkA);
  expect(f.finishedCalls('B')).toHaveLength(0);
  expect(localStorage.getItem('workspace:project-expanded')).toBeNull();

  // A stays in the finished-Goal read scope: a tasks signal refreshes A's history, not B's.
  act(() => f.store.tables({ project: 'A', tables: ['tasks'] }));
  await waitFor(() => expect(f.finishedCalls('A')).toHaveLength(3));
  expect(f.finishedCalls('B')).toHaveLength(0);

  // Meanwhile, collapsed sidebar project chips reflect live running state in real time.
  await user.click(within(nav).getByRole('button', { name: '사이드바 접기' }));
  const chipA = await within(nav).findByRole('link', { name: 'Alpha · 진행 1' });
  const chipB = within(nav).getByRole('link', { name: 'Beta · 진행 1' });
  expect(chipA.querySelector('.shell-rail-dot')).toBeNull();
  expect(chipB.querySelector('.shell-rail-dot')).toBeTruthy();
});

it('does not show "Goal이 없습니다." when collapsed projects have known finished Goals, reads none while collapsed, and shows empty state only on confirmed zero', async () => {
  const f = makeThreeProjectFixture({
    goalsA: [],
    goalsB: [],
    goalsC: [],
    tasksA: [],
    chats: [],
    finishedA: { rev: 'rev-a', goals: 2 },
    finishedB: { rev: 'rev-b', goals: 0 },
    finishedC: { rev: 'rev-c', goals: 0 },
  });
  f.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const list = within(nav).getByRole('region', { name: 'Goal 목록' });

  const toggleA = await within(list).findByRole('button', { name: /Alpha.*조용함/ });
  const toggleB = within(list).getByRole('button', { name: /Beta.*조용함/ });
  const toggleC = within(list).getByRole('button', { name: /Gamma.*조용함/ });
  await waitFor(() => expect(within(list).queryByText('불러오는 중')).toBeNull());

  // All projects start collapsed, no finished-Goal request is sent, and no false empty state is shown.
  expect(toggleA.getAttribute('aria-expanded')).toBe('false');
  expect(toggleB.getAttribute('aria-expanded')).toBe('false');
  expect(toggleC.getAttribute('aria-expanded')).toBe('false');
  expect(f.finishedCalls()).toHaveLength(0);
  expect(within(list).queryByText('Goal이 없습니다.')).toBeNull();
  expect(within(list).queryByText('불러온 Goal이 없습니다.')).toBeNull();
  expect(within(list).queryByText('최근 활동 미확인')).toBeNull();

  // Expanding A loads A's finished Goals once and reveals '최근 끝남 2'.
  await user.click(toggleA);
  await waitFor(() => expect(f.finishedCalls('A')).toHaveLength(2));
  expect(f.finishedCalls('B')).toHaveLength(0);
  expect(f.finishedCalls('C')).toHaveLength(0);
  const rowA = toggleA.closest<HTMLElement>('[data-project-row="A"]')!;
  await waitFor(() => expect(within(rowA).getByRole('link', { name: /최근 끝남.*2/ })).toBeTruthy());
  expect(within(list).queryByText('Goal이 없습니다.')).toBeNull();

  // Collapsing A again keeps empty state absent without issuing new requests.
  await user.click(toggleA);
  expect(toggleA.getAttribute('aria-expanded')).toBe('false');
  expect(within(list).queryByText('Goal이 없습니다.')).toBeNull();
  expect(f.finishedCalls('A')).toHaveLength(2);

  // When snapshot confirms 0 finished Goals for A too, the confirmed empty state appears without fetching.
  act(() => f.store.rows({ source: 'A', finished: { rev: 'rev-a-empty', goals: 0 } }));
  expect(within(list).getByText('Goal이 없습니다.')).toBeTruthy();
  expect(f.finishedCalls()).toHaveLength(2);
});
