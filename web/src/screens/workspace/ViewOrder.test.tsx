import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { applyLanguage } from '../../app/language';
import type { Row } from '../../data';
import { canStartWorkspaceDrag } from './reorder';
import workspaceRoute from './route';
import { head, task } from './screen-fixture';
import { readFixture } from './test-harness';
import { CHAT_WIDTH_KEY } from './paneWidth';
import { PROJECT_ORDER_KEY, goalOrderKey, mergeOrder, moveOrder } from './viewOrder';

type ProjectInfo = { id: string; name: string; prefix: string };

const defaultProjects: ProjectInfo[] = [
  { id: 'A', name: 'Alpha', prefix: 'AL' },
  { id: 'B', name: 'Beta', prefix: 'BT' },
  { id: 'C', name: 'Gamma', prefix: 'GM' },
];

function setupLanguage() {
  applyLanguage({
    langCode: 'ko',
    languages: [{ code: 'ko', name: '한국어' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
}

function makeGoal(id: string, seq: number, title: string, status = 'running'): Row {
  return { id, seq, title, status, stopped: false, done: 0, total: 2 };
}

type OrderFixtureOptions = {
  projects?: ProjectInfo[];
  goalsByProject?: Record<string, Row[]>;
};

function makeOrderFixture(options: OrderFixtureOptions = {}) {
  setupLanguage();
  const projects = options.projects ?? defaultProjects;
  const goalsByProject: Record<string, Row[]> = options.goalsByProject ?? {
    A: [
      makeGoal('G-1', 1, 'Alpha 첫 번째 Goal'),
      makeGoal('G-2', 2, 'Alpha 두 번째 Goal'),
      makeGoal('G-3', 3, 'Alpha 세 번째 Goal'),
    ],
    B: [
      makeGoal('G-10', 10, 'Beta 첫 번째 Goal'),
      makeGoal('G-11', 11, 'Beta 두 번째 Goal'),
    ],
    C: [
      makeGoal('G-20', 20, 'Gamma 첫 번째 Goal'),
    ],
  };
  const calls: string[] = [];
  const f = readFixture(async path => {
    calls.push(path);
    const url = new URL(path, 'http://fixture');
    const project = url.searchParams.get('project') || projects[0]?.id || 'A';
    if (url.pathname === '/api/projects') return Response.json({ projects });
    if (url.pathname === '/api/quotas') return Response.json([]);
    if (url.pathname === '/api/settings') return Response.json({ roles: {}, models: {} });
    if (url.pathname === '/api/design') return Response.json({ projects, chats: [] });
    if (url.pathname === '/api/project-board' && url.searchParams.get('finished') === '1') {
      return Response.json({ goals: [] });
    }
    if (url.pathname === '/api/project-done') {
      return Response.json({ groups: [], page: 1, total: 0, projects: projects.filter(p => p.id === project) });
    }
    if (url.pathname.startsWith('/api/goal/')) {
      const goalId = url.pathname.slice('/api/goal/'.length);
      const list = goalsByProject[project] ?? [];
      const found = list.find(entry => entry.id === goalId) ?? head(goalId, project);
      return Response.json({ ...found, project, design: '', spec: '', tasks: [task('t', goalId, project)] });
    }
    return Response.json({});
  });
  for (const project of projects) {
    f.seed(project.id, {
      project,
      goals: goalsByProject[project.id] ?? [],
      tasks: [],
      execution: { available: true, generation: 1 },
      finished: { rev: `rev-${project.id}`, goals: 0 },
    });
  }
  const mount = () => {
    const mounted = render(<f.Wrapper><RoutedApp routes={[workspaceRoute]} /></f.Wrapper>);
    act(() => window.dispatchEvent(new Event('resize')));
    return mounted;
  };
  return { ...f, calls, mount };
}

function projectRowIds(list: HTMLElement): string[] {
  return [...list.querySelectorAll<HTMLElement>('[data-project-row]')].map(node => node.dataset.projectRow ?? '');
}

function goalRowIds(container: HTMLElement, projectId: string): string[] {
  return [...container.querySelectorAll<HTMLElement>(`[data-reorder-box="goals:${projectId}"]`)]
    .map(node => node.dataset.reorderItem ?? '');
}

beforeEach(() => {
  localStorage.clear();
  window.innerWidth = 1440;
  history.replaceState({}, '', '/');
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function blockLocalStorage() {
  vi.stubGlobal('localStorage', {
    length: 0,
    clear() {},
    key() { return null; },
    removeItem() { throw new Error('storage blocked'); },
    getItem() { throw new Error('storage blocked'); },
    setItem() { throw new Error('storage blocked'); },
  });
}

it('reorders project row A after B with Alt+ArrowDown, preserves focus, syncs collapsed chips, and persists across remount', async () => {
  const first = makeOrderFixture();
  const mounted = first.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const list = within(nav).getByRole('region', { name: 'Goal 목록' });
  const toggleA = await within(list).findByRole('button', { name: /Alpha.*진행 3/ });

  expect(projectRowIds(list)).toEqual(['A', 'B', 'C']);

  act(() => toggleA.focus());
  expect(document.activeElement).toBe(toggleA);
  fireEvent.keyDown(toggleA, { key: 'ArrowDown', altKey: true });

  expect(projectRowIds(list)).toEqual(['B', 'A', 'C']);
  expect(document.activeElement).toBe(toggleA);
  expect(JSON.parse(localStorage.getItem(PROJECT_ORDER_KEY) ?? '[]')).toEqual(['B', 'A', 'C']);

  // Collapsed sidebar project chips follow the same saved project order.
  await user.click(within(nav).getByRole('button', { name: '사이드바 접기' }));
  const chips = [...nav.querySelectorAll<HTMLElement>('[data-project-chip]')].map(node => node.dataset.projectChip);
  expect(chips).toEqual(['B', 'A', 'C']);

  mounted.unmount();

  // Reopen expanded sidebar on fresh mount and verify persisted order remains.
  localStorage.setItem('shell:sidebar', 'false');
  const second = makeOrderFixture();
  second.mount();
  const nextList = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  await within(nextList).findByRole('button', { name: /Alpha.*진행 3/ });
  expect(projectRowIds(nextList)).toEqual(['B', 'A', 'C']);
});

it('appends newly appeared project C after saved order and drops disappeared projects', async () => {
  expect(mergeOrder(['B', 'A'], ['A', 'B', 'C'])).toEqual(['B', 'A', 'C']);
  expect(mergeOrder(['B', 'missing', 'A'], ['A', 'C'])).toEqual(['A', 'C']);
  expect(moveOrder(['A', 'B', 'C'], 'A', 'B')).toEqual(['B', 'A', 'C']);
  expect(moveOrder(['A', 'B', 'C'], 'C', 'A')).toEqual(['C', 'A', 'B']);

  // Save order for [A, B] -> [B, A].
  const first = makeOrderFixture({
    projects: [
      { id: 'A', name: 'Alpha', prefix: 'AL' },
      { id: 'B', name: 'Beta', prefix: 'BT' },
    ],
  });
  const mounted = first.mount();
  const list = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  const toggleA = await within(list).findByRole('button', { name: /Alpha.*진행 3/ });
  fireEvent.keyDown(toggleA, { key: 'ArrowDown', altKey: true });
  expect(projectRowIds(list)).toEqual(['B', 'A']);
  mounted.unmount();

  // Remount with C added: C is appended at the end -> [B, A, C].
  const withC = makeOrderFixture();
  const mountedC = withC.mount();
  const listC = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  await within(listC).findByRole('button', { name: /Gamma.*진행 1/ });
  expect(projectRowIds(listC)).toEqual(['B', 'A', 'C']);
  mountedC.unmount();

  // Remount with B removed: B is dropped, A stays ahead of C -> [A, C].
  const withoutB = makeOrderFixture({
    projects: [
      { id: 'A', name: 'Alpha', prefix: 'AL' },
      { id: 'C', name: 'Gamma', prefix: 'GM' },
    ],
  });
  withoutB.mount();
  const listNoB = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  await within(listNoB).findByRole('button', { name: /Gamma.*진행 1/ });
  expect(projectRowIds(listNoB)).toEqual(['A', 'C']);
});

it('reorders active Goals within a project in all-projects and single-project views without affecting other projects or sending /execution/priority', async () => {
  const f = makeOrderFixture();
  const mounted = f.mount();

  const list = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  const g1 = await within(list).findByRole('link', { name: /Alpha 첫 번째 Goal/ });
  expect(projectRowIds(list)).toEqual(['A', 'B', 'C']);
  expect(goalRowIds(list, 'A')).toEqual(['G-1', 'G-2', 'G-3']);
  expect(goalRowIds(list, 'B')).toEqual(['G-10', 'G-11']);

  // Move A's G-1 down after G-2 via Alt+ArrowDown.
  act(() => g1.focus());
  fireEvent.keyDown(g1, { key: 'ArrowDown', altKey: true });

  expect(goalRowIds(list, 'A')).toEqual(['G-2', 'G-1', 'G-3']);
  expect(document.activeElement).toBe(g1);
  // Project order and project B's Goal order remain untouched.
  expect(projectRowIds(list)).toEqual(['A', 'B', 'C']);
  expect(goalRowIds(list, 'B')).toEqual(['G-10', 'G-11']);
  expect(localStorage.getItem(PROJECT_ORDER_KEY)).toBeNull();
  expect(localStorage.getItem(goalOrderKey('B'))).toBeNull();
  expect(JSON.parse(localStorage.getItem(goalOrderKey('A')) ?? '[]')).toEqual(['G-2', 'G-1', 'G-3']);

  // Switch to single-project view (?project=A): preserves saved Goal order and supports Alt+ArrowUp.
  act(() => {
    history.pushState({}, '', '/?project=A');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await waitFor(() => expect(list.querySelector('[data-project-row]')).toBeNull());
  expect(goalRowIds(list, 'A')).toEqual(['G-2', 'G-1', 'G-3']);

  const g3 = within(list).getByRole('link', { name: /Alpha 세 번째 Goal/ });
  act(() => g3.focus());
  fireEvent.keyDown(g3, { key: 'ArrowUp', altKey: true });
  expect(goalRowIds(list, 'A')).toEqual(['G-2', 'G-3', 'G-1']);
  expect(document.activeElement).toBe(g3);

  // Zero /execution/priority requests across all Goal reorders.
  expect(f.calls.filter(path => path.includes('/execution/priority'))).toHaveLength(0);
  mounted.unmount();

  // Remounting in single-project view keeps the saved order for project A only.
  history.replaceState({}, '', '/?project=A');
  const second = makeOrderFixture();
  second.mount();
  const nextList = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  await within(nextList).findByRole('link', { name: /Alpha 세 번째 Goal/ });
  expect(goalRowIds(nextList, 'A')).toEqual(['G-2', 'G-3', 'G-1']);
  expect(second.calls.filter(path => path.includes('/execution/priority'))).toHaveLength(0);
});

it('keeps reordered view state in memory for the current screen when localStorage throws', async () => {
  blockLocalStorage();
  expect(() => localStorage.setItem('probe', '1')).toThrow('storage blocked');

  const first = makeOrderFixture();
  const mounted = first.mount();
  const list = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  const toggleA = await within(list).findByRole('button', { name: /Alpha.*진행 3/ });
  const g1 = within(list).getByRole('link', { name: /Alpha 첫 번째 Goal/ });

  expect(projectRowIds(list)).toEqual(['A', 'B', 'C']);
  fireEvent.keyDown(toggleA, { key: 'ArrowDown', altKey: true });
  expect(projectRowIds(list)).toEqual(['B', 'A', 'C']);

  fireEvent.keyDown(g1, { key: 'ArrowDown', altKey: true });
  expect(goalRowIds(list, 'A')).toEqual(['G-2', 'G-1', 'G-3']);
  mounted.unmount();

  // Because storage threw, a fresh mount starts from default order without error.
  const second = makeOrderFixture();
  second.mount();
  const nextList = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  await within(nextList).findByRole('button', { name: /Alpha.*진행 3/ });
  expect(projectRowIds(nextList)).toEqual(['A', 'B', 'C']);
  expect(goalRowIds(nextList, 'A')).toEqual(['G-1', 'G-2', 'G-3']);
});

it('gates drag start by pointer type and touch layout handle contract', () => {
  expect(canStartWorkspaceDrag({ touchLayout: false, pointerType: 'mouse', button: 0, onHandle: false })).toBe(true);
  expect(canStartWorkspaceDrag({ touchLayout: false, pointerType: 'mouse', button: 2, onHandle: false })).toBe(false);
  expect(canStartWorkspaceDrag({ touchLayout: false, pointerType: 'pen', button: 0, onHandle: false })).toBe(true);
  expect(canStartWorkspaceDrag({ touchLayout: false, pointerType: 'touch', button: 0, onHandle: false })).toBe(false);
  expect(canStartWorkspaceDrag({ touchLayout: true, pointerType: 'touch', button: 0, onHandle: false })).toBe(false);
  expect(canStartWorkspaceDrag({ touchLayout: true, pointerType: 'mouse', button: 0, onHandle: false })).toBe(false);
  expect(canStartWorkspaceDrag({ touchLayout: true, pointerType: 'touch', button: 0, onHandle: true })).toBe(true);
  expect(canStartWorkspaceDrag({ touchLayout: true, pointerType: 'mouse', button: 0, onHandle: true })).toBe(true);
  expect(canStartWorkspaceDrag({ touchLayout: true, pointerType: 'pen', button: 0, onHandle: true })).toBe(true);
  expect(canStartWorkspaceDrag({ touchLayout: true, pointerType: 'mouse', button: 2, onHandle: true })).toBe(false);
});

it('reorders 6th+ active Goals via the full active GroupTable while keeping the sidebar capped at 5 and restores across remount', async () => {
  const sevenGoals = Array.from({ length: 7 }, (_, i) => makeGoal(`G-${i + 1}`, i + 1, `Alpha 진행 Goal ${i + 1}`));
  const first = makeOrderFixture({
    goalsByProject: {
      A: sevenGoals,
      B: [makeGoal('G-10', 10, 'Beta 첫 번째 Goal')],
      C: [],
    },
  });
  const mounted = first.mount();
  const user = userEvent.setup();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const list = within(nav).getByRole('region', { name: 'Goal 목록' });
  await within(list).findByRole('link', { name: /Alpha 진행 Goal 1/ });

  // Sidebar stays capped at 5 rows and links to the full active list.
  expect(goalRowIds(list, 'A')).toEqual(['G-1', 'G-2', 'G-3', 'G-4', 'G-5']);
  const moreLink = within(list).getByRole('link', { name: '2개 더 보기' });
  expect(moreLink.getAttribute('href')).toBe('/?project=A&group=active');
  await user.click(moreLink);

  const grid = await screen.findByRole('grid', { name: '진행 중' });
  const tableGoalOrder = () => [...grid.querySelectorAll<HTMLElement>('[data-reorder-box="goals:A"]')]
    .map(node => node.dataset.reorderItem ?? '');
  expect(tableGoalOrder()).toEqual(['G-1', 'G-2', 'G-3', 'G-4', 'G-5', 'G-6', 'G-7']);

  // Move hidden G-6 up to position 1 via Alt+ArrowUp and keep focus on G-6's row.
  const rowOf = (goalId: string) => grid.querySelector<HTMLElement>(`[data-reorder-box="goals:A"][data-reorder-item="${goalId}"]`)!
    .closest<HTMLElement>('tr[data-key]')!;
  act(() => rowOf('G-6').focus());
  for (let step = 0; step < 5; step++) {
    fireEvent.keyDown(rowOf('G-6'), { key: 'ArrowUp', altKey: true });
    expect(document.activeElement).toBe(rowOf('G-6'));
  }
  expect(tableGoalOrder()).toEqual(['G-6', 'G-1', 'G-2', 'G-3', 'G-4', 'G-5', 'G-7']);
  // Sidebar top 5 updates immediately to show G-6 first.
  expect(goalRowIds(list, 'A')).toEqual(['G-6', 'G-1', 'G-2', 'G-3', 'G-4']);

  // Move G-5 past G-7 via Alt+ArrowDown.
  act(() => rowOf('G-5').focus());
  fireEvent.keyDown(rowOf('G-5'), { key: 'ArrowDown', altKey: true });
  expect(tableGoalOrder()).toEqual(['G-6', 'G-1', 'G-2', 'G-3', 'G-4', 'G-7', 'G-5']);
  expect(document.activeElement).toBe(rowOf('G-5'));

  // Active column sort disables view-order edits until cleared.
  await user.click(within(grid).getByRole('button', { name: '제목' }));
  expect(within(grid).getByRole('columnheader', { name: /^제목/ }).getAttribute('aria-sort')).toBe('ascending');
  fireEvent.keyDown(rowOf('G-1'), { key: 'ArrowDown', altKey: true });
  expect(JSON.parse(localStorage.getItem(goalOrderKey('A')) ?? '[]')).toEqual(['G-6', 'G-1', 'G-2', 'G-3', 'G-4', 'G-7', 'G-5']);

  expect(first.calls.filter(path => path.includes('/execution/priority'))).toHaveLength(0);
  mounted.unmount();

  // Fresh remount restores G-6 first in both single-project sidebar and full GroupTable.
  history.replaceState({}, '', '/?project=A&group=active');
  const second = makeOrderFixture({
    goalsByProject: {
      A: sevenGoals,
      B: [makeGoal('G-10', 10, 'Beta 첫 번째 Goal')],
      C: [],
    },
  });
  second.mount();
  const nextList = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  await within(nextList).findByRole('link', { name: /Alpha 진행 Goal 6/ });
  expect(goalRowIds(nextList, 'A')).toEqual(['G-6', 'G-1', 'G-2', 'G-3', 'G-4']);
  const nextGrid = await screen.findByRole('grid', { name: '진행 중' });
  expect([...nextGrid.querySelectorAll<HTMLElement>('[data-reorder-box="goals:A"]')].map(node => node.dataset.reorderItem))
    .toEqual(['G-6', 'G-1', 'G-2', 'G-3', 'G-4', 'G-7', 'G-5']);
});

it.each(['persisted', 'storage-blocked'] as const)(
  'shares updated chat pane width immediately when returning to a ReloadActivity-preserved Goal (%s)',
  async mode => {
    if (mode === 'storage-blocked') blockLocalStorage();
    history.replaceState({}, '', '/goal/G-1?project=A');
    const f = makeOrderFixture();
    f.mount();
    const user = userEvent.setup();

    const nav = screen.getByRole('navigation', { name: '탐색' });
    const list = within(nav).getByRole('region', { name: 'Goal 목록' });
    await screen.findByRole('heading', { name: 'Alpha 첫 번째 Goal' });

    const visibleSeparator = () => screen.getAllByRole('separator', { name: '대화 칸 폭 조절' })
      .find(node => !node.closest('[hidden]') && !node.closest('[inert]'))!;
    expect(visibleSeparator().getAttribute('aria-valuenow')).toBe('460');

    // Visit G-2 (G-1 stays preserved inside hidden ReloadActivity) and widen chat pane to 600.
    await user.click(within(list).getByRole('link', { name: /Alpha 두 번째 Goal/ }));
    await screen.findByRole('heading', { name: 'Alpha 두 번째 Goal' });
    const sepB = visibleSeparator();
    for (let step = 0; step < 7; step++) fireEvent.keyDown(sepB, { key: 'ArrowLeft' });
    expect(sepB.getAttribute('aria-valuenow')).toBe('600');
    if (mode === 'persisted') expect(localStorage.getItem(CHAT_WIDTH_KEY)).toBe('600');

    // Return to previously visited G-1: must immediately reflect 600, not stale 460.
    await user.click(within(list).getByRole('link', { name: /Alpha 첫 번째 Goal/ }));
    await screen.findByRole('heading', { name: 'Alpha 첫 번째 Goal' });
    const sepA = visibleSeparator();
    expect(sepA.getAttribute('aria-valuenow')).toBe('600');
    expect(sepA.closest<HTMLElement>('.workspace-panes')!.style.getPropertyValue('--workspace-chat-width')).toBe('600px');

    // Adjusting from G-1 steps from 600 -> 620 instead of overwriting with stale 460 -> 480.
    fireEvent.keyDown(sepA, { key: 'ArrowLeft' });
    expect(sepA.getAttribute('aria-valuenow')).toBe('620');
    if (mode === 'persisted') expect(localStorage.getItem(CHAT_WIDTH_KEY)).toBe('620');
  },
);

it('reorders Goal and project rows via touch handle Alt+ArrowDown with handle focus restore and rejects body drags on touch layout', async () => {
  const realMatchMedia = window.matchMedia;
  vi.spyOn(window, 'matchMedia').mockImplementation(query => {
    const mql = realMatchMedia.call(window, query);
    if (query.includes('pointer: coarse')) {
      Object.defineProperty(mql, 'matches', { configurable: true, get: () => true });
    }
    return mql;
  });

  const f = makeOrderFixture();
  f.mount();
  const list = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  const body = list.querySelector<HTMLElement>('.workspace-list-body')!;
  const g1Link = await within(list).findByRole('link', { name: /Alpha 첫 번째 Goal/ });
  const toggleA = within(list).getByRole('button', { name: /Alpha.*진행 3/ });

  const goalHandle = (goalId: string) =>
    list.querySelector<HTMLElement>(`[data-reorder-handle-box="goals:A"][data-reorder-handle-item="${goalId}"]`)!;
  const projectHandle = (projectId: string) =>
    list.querySelector<HTMLElement>(`[data-reorder-handle-box="projects"][data-reorder-handle-item="${projectId}"]`)!;

  // Goal handle Alt+ArrowDown reorders, saves, and restores focus to that Goal's handle.
  const g1Handle = goalHandle('G-1');
  expect(g1Handle.getAttribute('aria-label')).toBe('순서 이동');
  act(() => g1Handle.focus());
  expect(document.activeElement).toBe(g1Handle);
  fireEvent.keyDown(g1Handle, { key: 'ArrowDown', altKey: true });
  expect(goalRowIds(list, 'A')).toEqual(['G-2', 'G-1', 'G-3']);
  expect(JSON.parse(localStorage.getItem(goalOrderKey('A')) ?? '[]')).toEqual(['G-2', 'G-1', 'G-3']);
  expect(document.activeElement).toBe(goalHandle('G-1'));

  // Project handle Alt+ArrowDown reorders, saves, and restores focus to that project's handle.
  const projAHandle = projectHandle('A');
  act(() => projAHandle.focus());
  expect(document.activeElement).toBe(projAHandle);
  fireEvent.keyDown(projAHandle, { key: 'ArrowDown', altKey: true });
  expect(projectRowIds(list)).toEqual(['B', 'A', 'C']);
  expect(JSON.parse(localStorage.getItem(PROJECT_ORDER_KEY) ?? '[]')).toEqual(['B', 'A', 'C']);
  expect(document.activeElement).toBe(projectHandle('A'));

  // Touch layout ignores row-body pointer drags on both Goal link and project button, but starts on handles.
  const mockRect = (node: HTMLElement, top: number) => {
    vi.spyOn(node, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, top, 240, 44));
  };
  mockRect(list.querySelector<HTMLElement>('[data-reorder-box="goals:A"][data-reorder-item="G-2"]')!.closest<HTMLElement>('.astryx-side-nav-item')!, 0);
  mockRect(list.querySelector<HTMLElement>('[data-reorder-box="goals:A"][data-reorder-item="G-1"]')!.closest<HTMLElement>('.astryx-side-nav-item')!, 48);
  mockRect(list.querySelector<HTMLElement>('[data-reorder-box="projects"][data-reorder-item="B"]')!.closest<HTMLElement>('.astryx-side-nav-item')!, 200);
  mockRect(list.querySelector<HTMLElement>('[data-reorder-box="projects"][data-reorder-item="A"]')!.closest<HTMLElement>('.astryx-side-nav-item')!, 248);

  // Body drag on Goal link does not start reordering.
  fireEvent.pointerDown(g1Link, { pointerId: 1, pointerType: 'touch', button: 0, clientX: 40, clientY: 60 });
  fireEvent.pointerMove(window, { pointerId: 1, pointerType: 'touch', clientX: 40, clientY: 10 });
  expect(body.dataset.reordering).toBeUndefined();
  fireEvent.pointerUp(window, { pointerId: 1, pointerType: 'touch', clientX: 40, clientY: 10 });
  expect(goalRowIds(list, 'A')).toEqual(['G-2', 'G-1', 'G-3']);

  // Body drag on project toggle does not start reordering.
  fireEvent.pointerDown(toggleA, { pointerId: 2, pointerType: 'touch', button: 0, clientX: 40, clientY: 260 });
  fireEvent.pointerMove(window, { pointerId: 2, pointerType: 'touch', clientX: 40, clientY: 210 });
  expect(body.dataset.reordering).toBeUndefined();
  fireEvent.pointerUp(window, { pointerId: 2, pointerType: 'touch', clientX: 40, clientY: 210 });
  expect(projectRowIds(list)).toEqual(['B', 'A', 'C']);

  // Handle drag on Goal starts and commits reorder.
  fireEvent.pointerDown(goalHandle('G-1'), { pointerId: 3, pointerType: 'touch', button: 0, clientX: 220, clientY: 60 });
  fireEvent.pointerMove(window, { pointerId: 3, pointerType: 'touch', clientX: 220, clientY: 10 });
  expect(body.dataset.reordering).toBe('true');
  fireEvent.pointerUp(window, { pointerId: 3, pointerType: 'touch', clientX: 220, clientY: 10 });
  expect(goalRowIds(list, 'A')).toEqual(['G-1', 'G-2', 'G-3']);

  // Handle drag on project starts and commits reorder.
  fireEvent.pointerDown(projectHandle('A'), { pointerId: 4, pointerType: 'touch', button: 0, clientX: 220, clientY: 260 });
  fireEvent.pointerMove(window, { pointerId: 4, pointerType: 'touch', clientX: 220, clientY: 210 });
  expect(body.dataset.reordering).toBe('true');
  fireEvent.pointerUp(window, { pointerId: 4, pointerType: 'touch', clientX: 220, clientY: 210 });
  expect(projectRowIds(list)).toEqual(['A', 'B', 'C']);
});
