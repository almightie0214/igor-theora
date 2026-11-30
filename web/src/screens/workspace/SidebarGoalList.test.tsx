import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { applyLanguage } from '../../app/language';
import type { Route } from '../../app/route';
import type { Row } from '../../data';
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

function makeAppFixture(options: {
  goalsA?: Row[];
  goalsB?: Row[];
  finishedA?: { rev: string; goals: number };
  finishedB?: { rev: string; goals: number };
} = {}) {
  setupLanguage();
  const goalsA = options.goalsA ?? [makeGoal('G-1', 1, '첫 번째 Goal'), makeGoal('G-2', 2, '두 번째 Goal')];
  const goalsB = options.goalsB ?? [makeGoal('G-1', 1, 'B 프로젝트 Goal')];
  const calls: string[] = [];
  const f = readFixture(async path => {
    calls.push(path);
    const url = new URL(path, 'http://fixture');
    const project = url.searchParams.get('project') || 'A';
    if (url.pathname === '/api/projects') {
      return Response.json({ projects: [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'BT' }] });
    }
    if (url.pathname === '/api/quotas') return Response.json([]);
    if (url.pathname === '/api/settings') return Response.json({ roles: {}, models: {} });
    if (url.pathname === '/api/design') {
      return Response.json({
        projects: [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'BT' }],
        chats: [
          { id: 11, project: 'A', goal: 'G-1', goal_seq: 1, title: '첫 번째 대화' },
          { id: 12, project: 'A', goal: 'G-2', goal_seq: 2, title: '두 번째 대화' },
        ],
      });
    }
    if (url.pathname.startsWith('/api/design/')) {
      const id = Number(url.pathname.slice('/api/design/'.length));
      const goal = id === 12 ? 'G-2' : 'G-1';
      return Response.json({ chat: { id, project, goal, title: `대화 ${id}` }, turns: [], drafts: [] });
    }
    if (url.pathname.startsWith('/api/goal/')) {
      const goalId = url.pathname.slice('/api/goal/'.length);
      const list = project === 'B' ? goalsB : goalsA;
      const found = list.find(entry => entry.id === goalId) ?? head(goalId, project);
      return Response.json({ ...found, project, design: '', spec: '', tasks: [task('t', goalId, project)] });
    }
    if (url.pathname === '/api/project-board' && url.searchParams.get('finished') === '1') {
      return Response.json({ goals: [{ id: 'G-99', seq: 99, title: `${project} 끝난 Goal`, status: 'done', done: 1, total: 1 }] });
    }
    if (url.pathname === '/api/project-done') {
      return Response.json({
        groups: [{ project, goal: 'G-99', activity_at: '2026-11-20T00:00:00Z' }],
        page: 1,
        total: 1,
        projects: [{ id: project, name: project === 'B' ? 'Beta' : 'Alpha' }],
      });
    }
    return Response.json({});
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
  const g1Button = await within(sidebarList).findByRole('button', { name: /첫 번째 Goal/ });
  const g2Button = within(sidebarList).getByRole('button', { name: /두 번째 Goal/ });
  expect(g1Button.getAttribute('aria-current')).toBe('true');
  expect(g2Button.hasAttribute('aria-current')).toBe(false);

  const composer = await within(workspace).findByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(composer.disabled).toBe(false));
  await user.type(composer, 'G-1 대화 초안 보존');
  expect(composer.value).toBe('G-1 대화 초안 보존');

  await user.click(g2Button);
  expect(location.pathname).toBe('/goal/G-2');
  expect(g2Button.getAttribute('aria-current')).toBe('true');
  expect(g1Button.hasAttribute('aria-current')).toBe(false);
  await within(workspace).findByRole('heading', { name: '두 번째 Goal' });

  await user.click(g1Button);
  expect(location.pathname).toBe('/goal/G-1');
  expect(g1Button.getAttribute('aria-current')).toBe('true');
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
  const g2Button = await within(sidebarList).findByRole('button', { name: /두 번째 Goal/ });
  expect(g2Button.hasAttribute('aria-current')).toBe(false);

  await user.click(g2Button);
  expect(location.pathname).toBe('/goal/G-2');
  const workspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  await within(workspace).findByRole('heading', { name: '두 번째 Goal' });
  expect(g2Button.getAttribute('aria-current')).toBe('true');
});

it('caps each group at 5 rows with an overflow link to /?group=... showing a searchable table and project column in all-projects view', async () => {
  history.replaceState({}, '', '/goal/G-1?project=A');
  const sevenGoals = Array.from({ length: 7 }, (_, i) => makeGoal(`G-${i + 1}`, i + 1, `진행 Goal ${i + 1}`));
  const f = makeAppFixture({ goalsA: sevenGoals });
  f.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const sidebarList = within(nav).getByRole('region', { name: 'Goal 목록' });
  await within(sidebarList).findByRole('button', { name: /진행 Goal 1/ });

  const visibleButtons = within(sidebarList).getAllByRole('button', { name: /진행 Goal \d+/ });
  expect(visibleButtons).toHaveLength(5);
  const moreLink = within(sidebarList).getByRole('link', { name: '2개 더 보기' });
  expect(moreLink.getAttribute('href')).toBe('/?project=A&group=active');

  await user.click(moreLink);
  expect(location.pathname + location.search).toBe('/?project=A&group=active');

  const workspace = screen.getByRole('main', { name: 'Goal 작업 공간' });
  const grid = await within(workspace).findByRole('grid', { name: '진행 중' });
  expect(within(grid).getAllByRole('row')).toHaveLength(8); // 1 header + 7 data rows
  expect(within(grid).queryByRole('columnheader', { name: '프로젝트' })).toBeNull();

  const search = within(workspace).getByRole('textbox', { name: '번호·제목 찾기' });
  await user.type(search, 'AL-7');
  expect(within(grid).getAllByRole('row')).toHaveLength(2); // 1 header + 1 matched row
  expect(within(grid).getByText('진행 Goal 7')).toBeTruthy();

  await user.click(within(grid).getByText('진행 Goal 7'));
  expect(location.pathname).toBe('/goal/G-7');
  await within(workspace).findByRole('heading', { name: '진행 Goal 7' });

  // All-projects group table includes the project column.
  act(() => {
    history.pushState({}, '', '/?group=active');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  const allWorkspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  const allGrid = await within(allWorkspace).findByRole('grid', { name: '진행 중' });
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
  const g1 = await within(list).findByRole('button', { name: /첫 번째 Goal/ });
  expect(within(workspace).queryByRole('region', { name: 'Goal 진행' })).toBeNull();

  await user.click(g1);
  expect(location.pathname).toBe('/goal/G-1');
  await within(workspace).findByRole('heading', { name: '첫 번째 Goal' });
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
  await user.click(within(nav).getByRole('button', { name: /첫 번째 Goal/ }));
  await screen.findByRole('heading', { name: '첫 번째 Goal' });
  go('/tasks?project=A');
  await screen.findByRole('heading', { name: 'Task fixture' });

  expect(finishedCalls()).toHaveLength(2);
  expect(finishedCalls().some(path => path.includes('project=B'))).toBe(false);
});
