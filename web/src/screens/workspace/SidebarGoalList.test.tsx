import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { applyLanguage } from '../../app/language';
import type { Route } from '../../app/route';
import type { Row } from '../../data';
import { deferred } from '../../data/test-helpers';
import workspaceRoute from './route';
import { head, task } from './screen-fixture';
import { readFixture } from './test-harness';

const tasksRoute: Route = {
  name: 'tasks',
  paths: ['/tasks'],
  Screen: () => <main aria-label="Task fixture"><h1>Task fixture</h1></main>,
};

function setupLanguage() {
  applyLanguage({
    langCode: 'ko',
    languages: [{ code: 'ko', name: '한국어' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
}

function makeGoal(id: string, seq: number, title: string): Row {
  return { id, seq, title, status: 'running', done: 0, total: 2 };
}

type AppFixtureOptions = {
  goalsA?: Row[];
  goalsB?: Row[];
  finishedA?: { rev: string; goals: number };
  finishedB?: { rev: string; goals: number };
  finishedGoals?: Row[];
  finishedHistory?: { project: string; goal: string; activity_at?: string }[];
  onDesign?: () => Response | Promise<Response>;
  onHistory?: (project: string) => Response | Promise<Response>;
};

const defaultProjects = [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'BT' }];

function handleFinishedRequest(
  url: URL,
  project: string,
  options: AppFixtureOptions,
): Response | Promise<Response> | null {
  if (url.pathname === '/api/project-board' && url.searchParams.get('finished') === '1') {
    const goals = options.finishedGoals ?? [{ id: 'G-99', seq: 99, title: `${project} 끝난 Goal`, status: 'done', done: 1, total: 1 }];
    return Response.json({ goals });
  }
  if (url.pathname === '/api/project-done') {
    if (options.onHistory) return options.onHistory(project);
    const groups = options.finishedHistory ?? [{ project, goal: 'G-99', activity_at: '2026-11-20T00:00:00Z' }];
    return Response.json({ groups, page: 1, total: groups.length, projects: [{ id: project, name: project === 'B' ? 'Beta' : 'Alpha' }] });
  }
  return null;
}

function handleDetailRequest(
  url: URL,
  project: string,
  goalsA: Row[],
  goalsB: Row[],
  options: AppFixtureOptions,
): Response | null {
  if (url.pathname.startsWith('/api/design/')) {
    const id = Number(url.pathname.slice('/api/design/'.length));
    return Response.json({ chat: { id, project, goal: id === 12 ? 'G-2' : 'G-1', title: `대화 ${id}` }, turns: [], drafts: [] });
  }
  if (url.pathname.startsWith('/api/goal/')) {
    const goalId = url.pathname.slice('/api/goal/'.length);
    const list = project === 'B' ? goalsB : [...goalsA, ...(options.finishedGoals ?? [])];
    const found = list.find(entry => entry.id === goalId) ?? head(goalId, project);
    return Response.json({ ...found, project, design: '', spec: '', tasks: [task('t', goalId, project)] });
  }
  return null;
}

function handleAppRequest(
  path: string,
  goalsA: Row[],
  goalsB: Row[],
  options: AppFixtureOptions,
): Response | Promise<Response> {
  const url = new URL(path, 'http://fixture');
  const project = url.searchParams.get('project') || 'A';
  if (url.pathname === '/api/projects') return Response.json({ projects: defaultProjects });
  if (url.pathname === '/api/quotas') return Response.json([]);
  if (url.pathname === '/api/settings') return Response.json({ roles: {}, models: {} });
  if (url.pathname === '/api/design') {
    return options.onDesign ? options.onDesign() : Response.json({
      projects: defaultProjects,
      chats: [
        { id: 11, project: 'A', goal: 'G-1', goal_seq: 1, title: '첫 번째 대화' },
        { id: 12, project: 'A', goal: 'G-2', goal_seq: 2, title: '두 번째 대화' },
      ],
    });
  }
  return handleDetailRequest(url, project, goalsA, goalsB, options)
    ?? handleFinishedRequest(url, project, options)
    ?? Response.json({});
}

function makeAppFixture(options: AppFixtureOptions = {}) {
  setupLanguage();
  const goalsA = options.goalsA ?? [makeGoal('G-1', 1, '첫 번째 Goal'), makeGoal('G-2', 2, '두 번째 Goal')];
  const goalsB = options.goalsB ?? [makeGoal('G-1', 1, 'B 프로젝트 Goal')];
  const calls: string[] = [];
  const f = readFixture(async path => {
    calls.push(path);
    return handleAppRequest(path, goalsA, goalsB, options);
  });
  f.seed('A', {
    project: { id: 'A', name: 'Alpha', prefix: 'AL' },
    goals: goalsA,
    tasks: goalsA.map(goal => task(`t-${goal.id}`, goal.id, 'A')),
    execution: { available: true, generation: 1 },
    finished: options.finishedA ?? { rev: 'empty', goals: 0 },
  });
  f.seed('B', {
    project: { id: 'B', name: 'Beta', prefix: 'BT' },
    goals: goalsB,
    tasks: goalsB.map(goal => task(`t-${goal.id}`, goal.id, 'B')),
    execution: { available: true, generation: 1 },
    finished: options.finishedB ?? { rev: 'empty', goals: 0 },
  });
  const mount = () => {
    const mounted = render(
      <f.Wrapper>
        <RoutedApp routes={[tasksRoute, workspaceRoute]} />
      </f.Wrapper>,
    );
    act(() => window.dispatchEvent(new Event('resize')));
    return mounted;
  };
  return { ...f, calls, mount };
}

beforeEach(() => {
  localStorage.clear();
  window.innerWidth = 1440;
  history.replaceState({}, '', '/');
});

it('shows Goal list only in sidebar on PC with current marker on /goal/G-1 and preserves chat draft when switching rows', async () => {
  history.replaceState({}, '', '/goal/G-1?project=A');
  const f = makeAppFixture();
  f.mount();
  const user = userEvent.setup();

  const workspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  expect(within(workspace).queryByRole('region', { name: 'Goal 목록' })).toBeNull();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const sidebarList = within(nav).getByRole('region', { name: 'Goal 목록' });
  const g1Button = await within(sidebarList).findByRole('link', { name: /AL-1 첫 번째 Goal/ });
  const g2Button = within(sidebarList).getByRole('link', { name: /AL-2 두 번째 Goal/ });
  expect(g1Button.getAttribute('aria-current')).toBe('page');
  expect(g2Button.hasAttribute('aria-current')).toBe(false);

  const composer = await within(workspace).findByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(composer.disabled).toBe(false));
  await user.type(composer, 'G-1 대화 초안 보존');
  expect(composer.value).toBe('G-1 대화 초안 보존');

  await user.click(g2Button);
  expect(location.pathname).toBe('/goal/G-2');
  expect(g2Button.getAttribute('aria-current')).toBe('page');
  expect(g1Button.hasAttribute('aria-current')).toBe(false);
  await screen.findByRole('heading', { name: '두 번째 Goal' });

  await user.click(g1Button);
  expect(location.pathname).toBe('/goal/G-1');
  expect(g1Button.getAttribute('aria-current')).toBe('page');
  const restored = within(workspace).getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  expect(restored).toBe(composer);
  expect(restored.value).toBe('G-1 대화 초안 보존');
});

it('shows sidebar Goal list on /tasks and navigates into workspace when clicking a row', async () => {
  history.replaceState({}, '', '/tasks?project=A');
  const f = makeAppFixture();
  f.mount();
  const user = userEvent.setup();

  expect(await screen.findByRole('heading', { name: 'Task fixture' })).toBeTruthy();
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const sidebarList = within(nav).getByRole('region', { name: 'Goal 목록' });
  const g2Button = await within(sidebarList).findByRole('link', { name: /AL-2 두 번째 Goal/ });
  expect(g2Button.hasAttribute('aria-current')).toBe(false);

  await user.click(g2Button);
  expect(location.pathname).toBe('/goal/G-2');
  await screen.findByRole('main', { name: 'Goal 작업 공간' });
  await screen.findByRole('heading', { name: '두 번째 Goal' });
  expect(g2Button.getAttribute('aria-current')).toBe('page');
});

it('caps each group at 5 rows with an overflow link to /?group=... showing a searchable table and project column in all-projects view', async () => {
  history.replaceState({}, '', '/goal/G-1?project=A');
  const sevenGoals = Array.from({ length: 7 }, (_, i) => makeGoal(`G-${i + 1}`, i + 1, `진행 Goal ${i + 1}`));
  const f = makeAppFixture({ goalsA: sevenGoals });
  f.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const sidebarList = within(nav).getByRole('region', { name: 'Goal 목록' });
  await within(sidebarList).findByRole('link', { name: /진행 Goal 1/ });

  const visibleButtons = within(sidebarList).getAllByRole('link', { name: /진행 Goal \d+/ });
  expect(visibleButtons).toHaveLength(5);
  const moreLink = within(sidebarList).getByRole('link', { name: '2개 더 보기' });
  expect(moreLink.getAttribute('href')).toBe('/?project=A&group=active');

  await user.click(moreLink);
  expect(location.pathname + location.search).toBe('/?project=A&group=active');

  const workspace = screen.getByRole('main', { name: 'Goal 작업 공간' });
  const grid = await within(workspace).findByRole('table', { name: '진행 중' });
  expect(within(grid).getAllByRole('row')).toHaveLength(8); // 1 header + 7 data rows
  expect(within(grid).queryByRole('columnheader', { name: '프로젝트' })).toBeNull();

  const search = within(workspace).getByRole('searchbox', { name: '번호·제목 찾기' });
  await user.type(search, 'AL-7');
  expect(within(grid).getAllByRole('row')).toHaveLength(2); // 1 header + 1 matched row
  expect(within(grid).getByText('진행 Goal 7')).toBeTruthy();

  await user.click(within(grid).getByText('진행 Goal 7'));
  expect(location.pathname).toBe('/goal/G-7');
  await screen.findByRole('heading', { name: '진행 Goal 7' });

  // All-projects group table includes the project column.
  act(() => {
    history.pushState({}, '', '/?group=active');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  const allWorkspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  const allGrid = await within(allWorkspace).findByRole('table', { name: '진행 중' });
  expect(within(allGrid).getByRole('columnheader', { name: /^프로젝트/ })).toBeTruthy();
  expect(within(allGrid).getAllByRole('row')).toHaveLength(9); // 1 header + 7 from A + 1 from B
});

it('shows Goal list as first screen on phone / and returns from Goal view via Back', async () => {
  window.innerWidth = 390;
  history.replaceState({}, '', '/?project=A');
  const f = makeAppFixture();
  f.mount();
  const user = userEvent.setup();

  const workspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  const list = within(workspace).getByRole('region', { name: 'Goal 목록' });
  const g1 = await within(list).findByRole('link', { name: /AL-1 첫 번째 Goal/ });
  expect(within(workspace).queryByRole('region', { name: 'Goal 진행' })).toBeNull();

  await user.click(g1);
  expect(location.pathname).toBe('/goal/G-1');
  await screen.findByRole('heading', { name: '첫 번째 Goal' });
  expect(within(workspace).queryByRole('region', { name: 'Goal 목록' })).toBeNull();

  await user.click(within(workspace).getByRole('button', { name: '뒤로' }));
  expect(within(workspace).getByRole('region', { name: 'Goal 목록' })).toBeTruthy();
  expect(within(workspace).queryByRole('region', { name: 'Goal 진행' })).toBeNull();
});

it('reads finished Goals only for selected project A and never increases finished reads across /tasks <-> / round trips', async () => {
  history.replaceState({}, '', '/tasks?project=A');
  const f = makeAppFixture({
    finishedA: { rev: 'rev-a', goals: 2 },
    finishedB: { rev: 'rev-b', goals: 2 },
  });
  f.mount();
  const user = userEvent.setup();

  await screen.findByRole('heading', { name: 'Task fixture' });
  const finishedCalls = () => f.calls.filter(path =>
    path.startsWith('/api/project-board?finished=1') || path.startsWith('/api/project-done?'),
  );
  await waitFor(() => expect(finishedCalls()).toHaveLength(2));
  expect(finishedCalls().every(path => path.includes('project=A'))).toBe(true);
  expect(finishedCalls().some(path => path.includes('project=B'))).toBe(false);

  // Navigate /tasks?project=A -> /?project=A -> /tasks?project=A -> /goal/G-1?project=A -> /tasks?project=A.
  const go = (path: string) => {
    act(() => {
      history.pushState({}, '', path);
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
  };
  go('/?project=A');
  await screen.findByRole('main', { name: 'Goal 작업 공간' });
  go('/tasks?project=A');
  await screen.findByRole('heading', { name: 'Task fixture' });
  const nav = screen.getByRole('navigation', { name: '탐색' });
  await user.click(within(nav).getByRole('link', { name: /첫 번째 Goal/ }));
  await screen.findByRole('heading', { name: '첫 번째 Goal' });
  go('/tasks?project=A');
  await screen.findByRole('heading', { name: 'Task fixture' });

  expect(finishedCalls()).toHaveLength(2);
  expect(finishedCalls().some(path => path.includes('project=B'))).toBe(false);
});

it('shows overflow link for recent ended Goals and searches all known recent items in /?group=recent', async () => {
  history.replaceState({}, '', '/goal/G-1?project=A');
  const finishedGoals = Array.from({ length: 7 }, (_, i) => ({
    id: `G-${101 + i}`, seq: 101 + i, title: `완료 Goal ${i + 1}`, status: 'done', done: 2, total: 2,
  }));
  const finishedHistory = finishedGoals.map((goal, i) => ({
    project: 'A', goal: goal.id, activity_at: `2026-11-${10 + i}T00:00:00Z`,
  }));
  const f = makeAppFixture({
    finishedA: { rev: 'recent-7', goals: 7 },
    finishedGoals,
    finishedHistory,
  });
  f.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const sidebarList = within(nav).getByRole('region', { name: 'Goal 목록' });
  await within(sidebarList).findByRole('link', { name: /완료 Goal 7/ });
  expect(within(sidebarList).getAllByRole('link', { name: /완료 Goal \d+/ })).toHaveLength(5);
  const moreRecent = within(sidebarList).getByRole('link', { name: '2개 더 보기' });
  expect(moreRecent.getAttribute('href')).toBe('/?project=A&group=recent');

  await user.click(moreRecent);
  expect(location.pathname + location.search).toBe('/?project=A&group=recent');
  const workspace = screen.getByRole('main', { name: 'Goal 작업 공간' });
  const grid = await within(workspace).findByRole('table', { name: '최근 끝남' });
  expect(within(grid).getAllByRole('row')).toHaveLength(8); // 1 header + 7 known recent rows

  // Search for the oldest of the 7 (outside the sidebar's 5-row cap) by Goal number.
  await user.type(within(workspace).getByRole('searchbox', { name: '번호·제목 찾기' }), 'AL-101');
  expect(within(grid).getAllByRole('row')).toHaveLength(2);
  expect(within(grid).getByText('완료 Goal 1')).toBeTruthy();
  await user.click(within(grid).getByText('완료 Goal 1'));
  expect(location.pathname).toBe('/goal/G-101');
  await screen.findByRole('heading', { name: '완료 Goal 1' });
});

it('distinguishes loading, failure, unconfirmed recent activity and confirmed empty in GroupTable while keeping prior rows', async () => {
  window.innerWidth = 390;
  history.replaceState({}, '', '/?project=A&group=designing');
  const firstDesign = deferred<Response>();
  let designMode: 'defer' | 'fail' | 'ok' | 'refresh-fail' = 'defer';
  const f = makeAppFixture({
    onDesign: () => {
      if (designMode === 'defer') {
        designMode = 'fail';
        return firstDesign.promise;
      }
      if (designMode === 'fail') return Response.json({ error: 'chats offline' }, { status: 500 });
      if (designMode === 'ok') {
        return Response.json({
          projects: defaultProjects,
          chats: [{ id: 21, project: 'A', title: '유지되는 설계 대화' }],
        });
      }
      return Response.json({ error: 'chats refresh down' }, { status: 500 });
    },
  });
  f.mount();
  const user = userEvent.setup();

  const workspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  const groupView = within(workspace).getByRole('region', { name: '설계 중' });
  expect(within(groupView).getByText('불러오는 중').closest('[role="status"]')).toBeTruthy();
  expect(within(groupView).queryByText('Goal이 없습니다.')).toBeNull();
  expect(within(groupView).queryByText('일치하는 항목이 없습니다.')).toBeNull();

  // Searching while loading must still report loading, never confirmed zero matches.
  expect(within(groupView).queryByRole('searchbox', { name: '번호·제목 찾기' })).toBeNull();
  await user.click(within(groupView).getByRole('button', { name: '번호·제목 찾기' }));
  const search = await screen.findByRole('searchbox', { name: '번호·제목 찾기' });
  await user.type(search, '없는검색어');
  expect(within(groupView).getByText('불러오는 중')).toBeTruthy();
  expect(within(groupView).queryByText('일치하는 항목이 없습니다.')).toBeNull();

  // Failing before any rows arrive reports failure + no loaded items, not confirmed empty.
  await act(async () => firstDesign.resolve(Response.json({ error: 'chats offline' }, { status: 500 })));
  await waitFor(() => expect(within(groupView).getByText(/일부 자료 미확인.*chats offline/)).toBeTruthy());
  expect(within(groupView).getByText('불러온 Goal이 없습니다.')).toBeTruthy();
  expect(within(groupView).queryByText('일치하는 항목이 없습니다.')).toBeNull();
  expect(within(groupView).queryByText('Goal이 없습니다.')).toBeNull();

  // Recovery loads the chat; clearing search shows it, and a later failure keeps the prior row visible.
  designMode = 'ok';
  await user.clear(search);
  await user.keyboard('{Escape}');
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
  await within(groupView).findByText('유지되는 설계 대화');
  expect(within(groupView).queryByText(/일부 자료 미확인/)).toBeNull();

  designMode = 'refresh-fail';
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
  await waitFor(() => expect(within(groupView).getByText(/일부 자료 미확인.*chats refresh down/)).toBeTruthy());
  expect(within(groupView).getByText('유지되는 설계 대화')).toBeTruthy();
});

it('shows unconfirmed recent notice instead of empty state when /?group=recent history fails', async () => {
  window.innerWidth = 390;
  history.replaceState({}, '', '/?project=A&group=recent');
  const f = makeAppFixture({
    finishedA: { rev: 'fail-hist', goals: 2 },
    onHistory: () => Response.json({ error: 'history down' }, { status: 500 }),
  });
  f.mount();

  const workspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  const groupView = within(workspace).getByRole('region', { name: '최근 끝남' });
  await waitFor(() => expect(within(groupView).getByText(/일부 자료 미확인.*history down/)).toBeTruthy());
  expect(within(groupView).getByText('최근 활동 미확인')).toBeTruthy();
  expect(within(groupView).queryByText('Goal이 없습니다.')).toBeNull();
});

it('preserves GroupTable search, sort, scroll, DOM and row focus across Goal navigation and Back', async () => {
  history.replaceState({}, '', '/?project=A&group=active');
  const sevenGoals = Array.from({ length: 7 }, (_, i) => makeGoal(`G-${i + 1}`, i + 1, `진행 Goal ${i + 1}`));
  const f = makeAppFixture({ goalsA: sevenGoals });
  f.mount();
  const user = userEvent.setup();

  const workspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  const grid = await within(workspace).findByRole('table', { name: '진행 중' });
  const scroll = grid.closest<HTMLElement>('.workspace-group-table')!;
  const search = within(workspace).getByRole('searchbox', { name: '번호·제목 찾기' }) as HTMLInputElement;
  await user.type(search, '진행 Goal');
  await user.click(within(grid).getByRole('button', { name: '제목' }));
  expect(within(grid).getByRole('columnheader', { name: /^제목/ }).getAttribute('aria-sort')).toBe('ascending');
  scroll.scrollTop = 120;

  const targetButton = within(grid).getByRole('button', { name: '진행 Goal 7' });
  const targetKeyAttr = targetButton.closest<HTMLElement>('tr[data-key]')!.dataset.key;
  await user.click(targetButton);
  expect(location.pathname).toBe('/goal/G-7');
  await screen.findByRole('heading', { name: '진행 Goal 7' });
  const composer = await within(workspace).findByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(composer.disabled).toBe(false));
  await user.type(composer, 'G-7 대화 초안');
  // Simulate browser blur when Activity hides the table subtree.
  scroll.scrollTop = 0;
  if (document.activeElement instanceof HTMLElement) document.activeElement.blur();

  await act(async () => { window.history.back(); });
  await waitFor(() => expect(location.pathname + location.search).toBe('/?project=A&group=active'));
  await waitFor(() => expect(scroll.scrollTop).toBe(120));
  expect(grid.isConnected).toBe(true);
  expect(search.isConnected).toBe(true);
  expect(search.value).toBe('진행 Goal');
  expect(within(grid).getByRole('columnheader', { name: /^제목/ }).getAttribute('aria-sort')).toBe('ascending');
  const restoredButton = within(grid).getByRole('button', { name: '진행 Goal 7' });
  expect(restoredButton.closest<HTMLElement>('tr[data-key]')!.dataset.key).toBe(targetKeyAttr);
  await waitFor(() => expect(document.activeElement).toBe(restoredButton));

  // Re-entering the Goal keeps the existing Goal area draft preserved alongside the GroupTable.
  await act(async () => { window.history.forward(); });
  await waitFor(() => expect(location.pathname).toBe('/goal/G-7'));
  const restoredComposer = await within(workspace).findByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  expect(restoredComposer).toBe(composer);
  expect(restoredComposer.value).toBe('G-7 대화 초안');
});

it('keeps a resized GroupTable column width under the same storage key across remount', async () => {
  history.replaceState({}, '', '/?project=A&group=active');
  const f = makeAppFixture();
  const first = f.mount();
  const table = await screen.findByRole('table', { name: '진행 중' });
  const handle = within(table).getAllByRole('separator').find(node => node.getAttribute('aria-label')?.includes('번호'))!;
  fireEvent.keyDown(handle, { key: 'ArrowRight' });
  fireEvent.keyDown(handle, { key: 'ArrowRight' });
  const saved = JSON.parse(localStorage.getItem('theora.table.workspace-group:active') ?? '{}') as Record<string, number>;
  expect(saved.id).toBeGreaterThan(88);
  first.unmount();

  f.mount();
  const again = await screen.findByRole('table', { name: '진행 중' });
  expect(again.querySelector<HTMLElement>('th[data-column-key="id"]')!.style.width).toBe(`${saved.id}px`);
});

it.each(['phone', 'collapsed-pc'] as const)('keeps finished reads zero-delta across / <-> /tasks round trips in %s mode when no signal changes', async mode => {
  if (mode === 'phone') window.innerWidth = 390;
  else localStorage.setItem('shell:sidebar', 'true');
  history.replaceState({}, '', '/?project=A');
  const f = makeAppFixture({
    finishedA: { rev: 'rev-a', goals: 2 },
    finishedB: { rev: 'rev-b', goals: 2 },
  });
  f.mount();
  const user = userEvent.setup();

  const finishedCalls = () => f.calls.filter(path =>
    path.startsWith('/api/project-board?finished=1') || path.startsWith('/api/project-done?'),
  );
  await waitFor(() => expect(finishedCalls()).toHaveLength(2));
  expect(finishedCalls().every(path => path.includes('project=A'))).toBe(true);

  if (mode === 'phone') {
    await user.click(screen.getByRole('button', { name: '탐색 열기' }));
    const drawer = screen.getByRole('dialog', { name: '탐색' });
    await user.click(within(drawer).getByRole('link', { name: /^Task/ }));
  } else {
    const nav = screen.getByRole('navigation', { name: '탐색' });
    await user.click(within(nav).getByRole('link', { name: /^Task/ }));
  }
  await screen.findByRole('heading', { name: 'Task fixture' });
  expect(finishedCalls()).toHaveLength(2);

  // Return to /?project=A with identical signals: must reuse completed reads with zero extra requests.
  act(() => {
    history.pushState({}, '', '/?project=A');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await screen.findByRole('main', { name: 'Goal 작업 공간' });
  expect(finishedCalls()).toHaveLength(2);

  // Leave again, change finished.rev while inactive (must not fetch while away), then return to refresh once.
  act(() => {
    history.pushState({}, '', '/tasks?project=A');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await screen.findByRole('heading', { name: 'Task fixture' });
  act(() => f.store.rows({ source: 'A', finished: { rev: 'rev-a-2', goals: 2 } }));
  expect(finishedCalls()).toHaveLength(2);

  act(() => {
    history.pushState({}, '', '/?project=A');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await screen.findByRole('main', { name: 'Goal 작업 공간' });
  await waitFor(() => expect(finishedCalls()).toHaveLength(4));
  expect(finishedCalls().every(path => path.includes('project=A'))).toBe(true);
});

it('folds GroupTable search on phone/narrow widths and preserves query, DOM and focus across Escape, Back and resize', async () => {
  window.innerWidth = 390;
  history.replaceState({}, '', '/?project=A&group=active');
  const sevenGoals = Array.from({ length: 7 }, (_, i) => makeGoal(`G-${i + 1}`, i + 1, `진행 Goal ${i + 1}`));
  const f = makeAppFixture({ goalsA: sevenGoals });
  f.mount();
  const user = userEvent.setup();

  const workspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  const groupView = within(workspace).getByRole('region', { name: '진행 중' });
  const grid = await within(groupView).findByRole('table', { name: '진행 중' });
  expect(within(groupView).queryByRole('searchbox', { name: '번호·제목 찾기' })).toBeNull();

  const trigger = within(groupView).getByRole('button', { name: '번호·제목 찾기' });
  await user.click(trigger);
  const input = await screen.findByRole('searchbox', { name: '번호·제목 찾기' }) as HTMLInputElement;
  await waitFor(() => expect(document.activeElement).toBe(input));

  await user.type(input, 'AL-7');
  expect(within(grid).getAllByRole('row')).toHaveLength(2);
  expect(within(grid).getByText('진행 Goal 7')).toBeTruthy();

  // Escape closes the popover, restores focus to the trigger and keeps the filter active.
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '번호·제목 찾기' })).toBeNull());
  expect(document.activeElement).toBe(trigger);
  expect(trigger.dataset.filtered).toBe('true');
  expect(within(grid).getAllByRole('row')).toHaveLength(2);

  // Navigating to the matched Goal and returning via Back keeps the active folded filter.
  await user.click(within(grid).getByText('진행 Goal 7'));
  expect(location.pathname).toBe('/goal/G-7');
  await screen.findByRole('heading', { name: '진행 Goal 7' });
  await act(async () => { window.history.back(); });
  await waitFor(() => expect(location.pathname + location.search).toBe('/?project=A&group=active'));
  expect(within(groupView).getByRole('button', { name: '번호·제목 찾기' }).dataset.filtered).toBe('true');
  expect(within(grid).getAllByRole('row')).toHaveLength(2);

  // Widening moves the exact same input inline; narrowing while focused opens the popover keeping node, selection and focus.
  const resizeTo = async (width: number) => {
    await act(async () => {
      window.innerWidth = width;
      window.dispatchEvent(new Event('resize'));
    });
  };
  await resizeTo(1440);
  const inlineInput = await within(groupView).findByRole('searchbox', { name: '번호·제목 찾기' }) as HTMLInputElement;
  expect(inlineInput).toBe(input);
  expect(inlineInput.value).toBe('AL-7');
  act(() => {
    inlineInput.focus();
    inlineInput.setSelectionRange(1, 3);
  });

  await resizeTo(390);
  const foldedInput = await screen.findByRole('searchbox', { name: '번호·제목 찾기' }) as HTMLInputElement;
  expect(foldedInput).toBe(input);
  expect(document.activeElement).toBe(input);
  expect([foldedInput.selectionStart, foldedInput.selectionEnd]).toEqual([1, 3]);

  await resizeTo(1440);
  const restoredInline = await within(groupView).findByRole('searchbox', { name: '번호·제목 찾기' }) as HTMLInputElement;
  expect(restoredInline).toBe(input);
  expect(document.activeElement).toBe(input);
  expect([restoredInline.selectionStart, restoredInline.selectionEnd]).toEqual([1, 3]);
});

it('hands focus from closed folded search button to inline search input when widening across the PC search fold boundary', async () => {
  window.innerWidth = 800;
  history.replaceState({}, '', '/?project=A&group=active');
  const sevenGoals = Array.from({ length: 7 }, (_, i) => makeGoal(`G-${i + 1}`, i + 1, `진행 Goal ${i + 1}`));
  const f = makeAppFixture({ goalsA: sevenGoals });
  f.mount();
  const user = userEvent.setup();

  const workspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  const groupView = within(workspace).getByRole('region', { name: '진행 중' });
  const head = groupView.querySelector<HTMLElement>('.workspace-group-bar')!;
  let headWidth = 500;
  Object.defineProperty(head, 'clientWidth', { configurable: true, get: () => headWidth });
  await act(async () => { window.dispatchEvent(new Event('resize')); });

  const trigger = await within(groupView).findByRole('button', { name: '번호·제목 찾기' });
  await user.click(trigger);
  const input = await screen.findByRole('searchbox', { name: '번호·제목 찾기' }) as HTMLInputElement;
  await user.type(input, 'AL-7');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '번호·제목 찾기' })).toBeNull());
  expect(document.activeElement).toBe(trigger);

  // Widen from 800 -> 1000 (both non-phone >= 760px) while the popover is closed and trigger has focus.
  headWidth = 700;
  await act(async () => {
    window.innerWidth = 1000;
    window.dispatchEvent(new Event('resize'));
  });
  const inlineInput = await within(groupView).findByRole('searchbox', { name: '번호·제목 찾기' }) as HTMLInputElement;
  expect(inlineInput).toBe(input);
  expect(inlineInput.value).toBe('AL-7');
  expect(document.activeElement).toBe(inlineInput);
});

it('puts Goal number, chat error/answering/unread count in accessible names and renders inbox notice kinds', async () => {
  history.replaceState({}, '', '/?project=A');
  const f = makeAppFixture({
    goalsA: [makeGoal('G-1', 1, '실행 Goal')],
    onDesign: () => Response.json({
      projects: defaultProjects,
      chats: [
        { id: 31, project: 'A', title: '오류 대화', error: 'turn failed', unread_answers: 1, unread_errors: 2 },
        { id: 32, project: 'A', title: '응답 대화', running: true },
      ],
    }),
  });
  f.seed('A', {
    project: { id: 'A', name: 'Alpha', prefix: 'AL' },
    goals: [makeGoal('G-1', 1, '실행 Goal'), makeGoal('G-2', 2, '실패 Goal')],
    tasks: [],
    inbox: [
      { key: 'retro-1', kind: 'retro', title: '회고 제안' },
      { key: 'fail-1', kind: 'failure_choice', goal: 'G-2', title: '실패 Goal' },
    ],
    execution: { available: true, generation: 1 },
    finished: { rev: 'empty', goals: 0 },
  });
  f.mount();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const list = within(nav).getByRole('region', { name: 'Goal 목록' });

  const runningRow = await within(list).findByRole('link', { name: 'AL-1 실행 Goal · 실행 중 · 0/2' });
  expect(within(runningRow).queryByText('AL-1')).toBeNull();
  const errorChat = within(list).getByRole('link', { name: '오류 대화 · 오류 · 읽지 않은 답 3개' });
  expect(within(errorChat).getByRole('img', { name: '오류' })).toBeTruthy();
  expect(within(errorChat).getByRole('img', { name: '읽지 않은 답 3개' }).textContent).toBe('3');
  const answeringChat = within(list).getByRole('link', { name: '응답 대화 · 답하는 중' });
  expect(within(answeringChat).getByRole('img', { name: '답하는 중' })).toBeTruthy();

  const retroRow = within(list).getByRole('link', { name: '회고 제안 · 답 대기 · 자가개선' });
  expect(within(retroRow).getByText('자가개선')).toBeTruthy();
  const failureRow = within(list).getByRole('link', { name: 'AL-2 실패 Goal · 막힘 · 실패 처리' });
  expect(within(failureRow).getByText('실패 처리')).toBeTruthy();
});
