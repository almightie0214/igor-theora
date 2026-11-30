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
  vi.restoreAllMocks();
});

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
  const g1 = await within(list).findByRole('button', { name: /Alpha 첫 번째 Goal/ });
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

  const g3 = within(list).getByRole('button', { name: /Alpha 세 번째 Goal/ });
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
  await within(nextList).findByRole('button', { name: /Alpha 세 번째 Goal/ });
  expect(goalRowIds(nextList, 'A')).toEqual(['G-2', 'G-3', 'G-1']);
  expect(second.calls.filter(path => path.includes('/execution/priority'))).toHaveLength(0);
});

it('keeps reordered view state in memory for the current screen when localStorage throws', async () => {
  vi.spyOn(localStorage, 'getItem').mockImplementation(() => { throw new Error('storage blocked'); });
  vi.spyOn(localStorage, 'setItem').mockImplementation(() => { throw new Error('storage blocked'); });
  expect(() => localStorage.setItem('probe', '1')).toThrow('storage blocked');

  const first = makeOrderFixture();
  const mounted = first.mount();
  const list = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('region', { name: 'Goal 목록' });
  const toggleA = await within(list).findByRole('button', { name: /Alpha.*진행 3/ });
  const g1 = within(list).getByRole('button', { name: /Alpha 첫 번째 Goal/ });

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
