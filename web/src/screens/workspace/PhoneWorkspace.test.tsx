import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { applyLanguage } from '../../app/language';
import type { Route } from '../../app/route';
import type { Row } from '../../data';
import inboxRoute from '../inbox/route';
import workspaceRoute from './route';
import { head, task } from './screen-fixture';
import { readFixture } from './test-harness';

const threeProjects = [
  { id: 'A', name: 'Alpha', prefix: 'AL' },
  { id: 'B', name: 'Beta', prefix: 'BT' },
  { id: 'C', name: 'Gamma', prefix: 'GM' },
];

const tasksRoute: Route = {
  name: 'tasks',
  paths: ['/tasks'],
  Screen: () => <main aria-label="Task fixture"><h1>Task fixture</h1></main>,
};

const usageRoute: Route = {
  name: 'usage',
  paths: ['/usage'],
  Screen: () => <main aria-label="Usage fixture"><h1>사용량</h1></main>,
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

function makePhoneFixture() {
  setupLanguage();
  const goalsA = [
    makeGoal('G-1', 1, 'Alpha 실행 Goal', 'running', false),
    makeGoal('G-2', 2, 'Alpha 질문 Goal', 'open', true),
  ];
  const goalsB = [makeGoal('G-3', 3, 'Beta 정지 Goal', 'open', true)];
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
        chats: [
          { id: 10, project: 'A', title: 'Alpha 설계 대화' },
          { id: 20, project: 'B', title: 'Beta 질문 대화', asks: 1 },
          { id: 21, project: 'B', title: 'Beta 설계 대화 1' },
        ],
      });
    }
    if (url.pathname.startsWith('/api/design/')) {
      const id = Number(url.pathname.slice('/api/design/'.length));
      return Response.json({ chat: { id, project, title: `대화 ${id}` }, turns: [], drafts: [] });
    }
    if (url.pathname.startsWith('/api/goal/')) {
      const goalId = url.pathname.slice('/api/goal/'.length);
      const found = [...goalsA, ...goalsB].find(entry => entry.id === goalId) ?? head(goalId, project);
      return Response.json({ ...found, project, design: '', spec: '', tasks: [task('t', goalId, project)] });
    }
    if (url.pathname === '/api/project-board' && url.searchParams.get('finished') === '1') {
      return Response.json({
        goals: [{ id: 'G-90', seq: 90, title: `${project} 끝난 Goal`, status: 'done', done: 1, total: 1 }],
      });
    }
    if (url.pathname === '/api/project-done') {
      return Response.json({
        groups: [{ project, goal: 'G-90', activity_at: '2026-11-20T00:00:00Z' }],
        page: 1,
        total: 1,
        projects: threeProjects.filter(entry => entry.id === project),
      });
    }
    return Response.json({});
  });
  f.seed('A', {
    project: { id: 'A', name: 'Alpha', prefix: 'AL' },
    goals: goalsA,
    tasks: [{ ...task('t-q', 'G-2', 'A'), status: 'paused', human_questions: [{ seq: 1 }] }],
    inbox: [{ kind: 'human_question', goal: 'G-2', key: 'q-1' }],
    engine: { state: 'running', pid: 42 },
    execution: { available: true, generation: 1 },
    finished: { rev: 'rev-a', goals: 1 },
  });
  f.seed('B', {
    project: { id: 'B', name: 'Beta', prefix: 'BT' },
    goals: goalsB,
    tasks: [],
    execution: { available: true, generation: 1 },
    finished: { rev: 'rev-b', goals: 1 },
  });
  f.seed('C', {
    project: { id: 'C', name: 'Gamma', prefix: 'GM' },
    goals: [],
    tasks: [],
    execution: { available: true, generation: 1 },
    finished: { rev: 'rev-c', goals: 0 },
  });
  const mount = () => {
    const mounted = render(
      <f.Wrapper>
        <RoutedApp routes={[workspaceRoute, inboxRoute, tasksRoute, usageRoute]} />
      </f.Wrapper>,
    );
    act(() => window.dispatchEvent(new Event('resize')));
    return mounted;
  };
  const finishedCalls = (project: string) => calls.filter(path =>
    (path.startsWith('/api/project-board?finished=1') || path.startsWith('/api/project-done?'))
    && path.includes(`project=${project}`),
  );
  return { ...f, calls, finishedCalls, mount };
}

const initialWidth = window.innerWidth;

beforeEach(() => {
  localStorage.clear();
  window.innerWidth = 390;
  history.replaceState({}, '', '/');
});

afterEach(() => {
  vi.useRealTimers();
  localStorage.clear();
  window.innerWidth = initialWidth;
  history.replaceState({}, '', '/');
});

it('renders all-projects Goal list as phone first screen without bottom nav, opens Goal and returns focus to opener on Back', async () => {
  const f = makePhoneFixture();
  f.mount();
  const user = userEvent.setup();

  // ① Phone root (/) shows header (drawer toggle + 'Goal'), Goal list first, and no bottom nav.
  expect(document.querySelector('.shell-bottom-nav')).toBeNull();
  const banner = screen.getByRole('banner');
  expect(within(banner).getByRole('button', { name: '탐색 열기' }).getAttribute('aria-expanded')).toBe('false');
  expect(within(banner).getByRole('heading', { name: 'Goal' })).toBeTruthy();

  const workspace = await screen.findByRole('main', { name: 'Goal 작업 공간' });
  const list = within(workspace).getByRole('region', { name: 'Goal 목록' });
  expect(within(workspace).queryByRole('region', { name: 'Goal 진행' })).toBeNull();
  expect(within(list).queryByRole('button', { name: 'Goal 추가' })).toBeNull();

  // ④ All-projects structure on phone matches sidebar: cross-project attention with chips + collapsible project rows.
  const goalAttention = await within(list).findByRole('link', { name: /Alpha 질문 Goal/ });
  const chatAttention = await within(list).findByRole('link', { name: /Beta 질문 대화/ });
  expect(goalAttention.querySelector('[data-project-chip="A"]')?.textContent).toBe('AL');
  expect(chatAttention.querySelector('[data-project-chip="B"]')?.textContent).toBe('BT');

  const toggleA = within(list).getByRole('button', { name: /Alpha.*진행 1/ });
  const toggleB = within(list).getByRole('button', { name: /Beta.*진행 1/ });
  const toggleC = within(list).getByRole('button', { name: /Gamma.*조용함/ });
  expect(toggleA.getAttribute('aria-expanded')).toBe('true');
  expect(toggleB.getAttribute('aria-expanded')).toBe('false');
  expect(toggleC.getAttribute('aria-expanded')).toBe('false');
  await waitFor(() => expect(f.finishedCalls('A')).toHaveLength(2));
  expect(f.finishedCalls('B')).toHaveLength(0);
  expect(f.finishedCalls('C')).toHaveLength(0);

  // Expanding Beta loads Beta's finished Goals and reveals its group links while keeping Gamma unread.
  await user.click(toggleB);
  expect(toggleB.getAttribute('aria-expanded')).toBe('true');
  await waitFor(() => expect(f.finishedCalls('B')).toHaveLength(2));
  expect(f.finishedCalls('C')).toHaveLength(0);
  const rowB = toggleB.closest<HTMLElement>('[data-project-row="B"]')!;
  expect(within(rowB).getByRole('link', { name: /설계 중.*1/ }).getAttribute('href')).toBe('/?project=B&group=designing');

  // ② Clicking a Goal row directly in the phone list enters Goal screen (progress/chat tabs + Back),
  // focuses the progress region, and Back restores focus to that opener.
  const opener = within(list).getByRole('link', { name: /Alpha 실행 Goal/ });
  await user.click(opener);
  expect(location.pathname).toBe('/goal/G-1');
  await waitFor(() => expect(within(banner).getByRole('heading', { name: 'Alpha 실행 Goal' })).toBeTruthy());
  expect(document.activeElement).toBe(within(workspace).getByRole('region', { name: '진행' }));
  expect(within(workspace).getByRole('tab', { name: '진행' })).toBeTruthy();
  expect(within(workspace).getByRole('tab', { name: '대화' })).toBeTruthy();
  expect(within(workspace).queryByRole('region', { name: 'Goal 목록' })).toBeNull();

  await user.click(within(workspace).getByRole('button', { name: '뒤로' }));
  expect(within(workspace).getByRole('region', { name: 'Goal 목록' })).toBeTruthy();
  expect(document.activeElement).toBe(opener);
  expect(within(banner).getByRole('heading', { name: 'Goal' })).toBeTruthy();
});

it('closes the phone drawer and moves focus to the /inbox heading (and bottom-menu destinations) without stealing it back', async () => {
  const f = makePhoneFixture();
  f.mount();
  const user = userEvent.setup();

  const toggle = screen.getByRole('button', { name: '탐색 열기' });
  await user.click(toggle);
  const drawer = await screen.findByRole('dialog', { name: '탐색' }) as HTMLDialogElement;
  expect(drawer.open).toBe(true);
  expect(within(drawer).getByRole('link', { name: /^Task/ })).toBeTruthy();
  expect(within(drawer).getByRole('button', { name: '찾기' })).toBeTruthy();
  expect(within(drawer).getByRole('button', { name: /엔진 실행 중/ })).toBeTruthy();

  // ③ Choosing 받은편지함 from the drawer closes the drawer synchronously and focuses /inbox's heading.
  // Use fake timers before triggering drawer close so any MobileNav delayed close timer (<=250ms) runs deterministically.
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  fireEvent.click(within(drawer).getByRole('link', { name: /^받은편지함/ }));
  expect(drawer.open).toBe(false);
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  expect(location.pathname).toBe('/inbox');

  await act(async () => { await vi.advanceTimersByTimeAsync(350); });
  vi.useRealTimers();
  const inboxRegion = await screen.findByRole('region', { name: '받은편지함' });
  const screenHeading = within(inboxRegion).getByRole('heading', { name: '받은편지함', level: 1 });
  expect(within(screen.getByRole('banner')).getByRole('heading', { name: '받은편지함', level: 1 })).toBeTruthy();
  await waitFor(() => expect(document.activeElement).toBe(screenHeading));

  // Opening the drawer and navigating via the bottom menu (사용량 자세히) also closes the drawer and focuses /usage heading.
  await user.click(toggle);
  expect(drawer.open).toBe(true);
  const sideMenuTrigger = within(drawer).getByRole('button', { name: /엔진 실행 중/ });
  await user.click(sideMenuTrigger);
  await waitFor(() => expect(sideMenuTrigger.getAttribute('aria-expanded')).toBe('true'));
  const sideMenu = document.getElementById(sideMenuTrigger.getAttribute('aria-controls')!)!;
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  fireEvent.click(within(sideMenu).getByRole('menuitem', { name: '사용량 자세히' }));
  expect(drawer.open).toBe(false);
  expect(location.pathname).toBe('/usage');
  await act(async () => { await vi.advanceTimersByTimeAsync(350); });
  const usageHeading = within(screen.getByRole('main', { name: 'Usage fixture' })).getByRole('heading', { name: '사용량' });
  expect(document.activeElement).toBe(usageHeading);
  vi.useRealTimers();
});

it('focuses the portalled Goal heading when navigating from the phone drawer on / and between Goals', async () => {
  const f = makePhoneFixture();
  f.mount();
  const user = userEvent.setup();

  const banner = screen.getByRole('banner');
  const toggle = within(banner).getByRole('button', { name: '탐색 열기' });

  // From /, open the phone drawer and pick Alpha 실행 Goal: focus lands on its portalled header heading, not .workspace-area.
  await user.click(toggle);
  const drawer = await screen.findByRole('dialog', { name: '탐색' }) as HTMLDialogElement;
  const firstGoalBtn = await within(drawer).findByRole('link', { name: /Alpha 실행 Goal/ });

  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  fireEvent.click(firstGoalBtn);
  expect(drawer.open).toBe(false);
  expect(location.pathname).toBe('/goal/G-1');
  await act(async () => { await vi.advanceTimersByTimeAsync(350); });
  const firstHeading = within(banner).getByRole('heading', { name: 'Alpha 실행 Goal', level: 1 });
  expect(document.activeElement).toBe(firstHeading);
  vi.useRealTimers();

  // From /goal/G-1, open the phone drawer and pick Alpha 질문 Goal: focus moves to the new Goal's portalled heading.
  await user.click(toggle);
  expect(drawer.open).toBe(true);
  const secondGoalBtn = await within(drawer).findByRole('link', { name: /Alpha 질문 Goal/ });

  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  fireEvent.click(secondGoalBtn);
  expect(drawer.open).toBe(false);
  expect(location.pathname).toBe('/goal/G-2');
  await act(async () => { await vi.advanceTimersByTimeAsync(350); });
  const secondHeading = within(banner).getByRole('heading', { name: 'Alpha 질문 Goal', level: 1 });
  expect(document.activeElement).toBe(secondHeading);
  vi.useRealTimers();

  // Navigating away to /inbox and returning via drawer to /goal/G-1 also focuses the portalled Goal heading.
  await user.click(toggle);
  expect(drawer.open).toBe(true);
  await user.click(within(drawer).getByRole('link', { name: /^받은편지함/ }));
  await screen.findByRole('region', { name: '받은편지함' });
  await user.click(toggle);
  expect(drawer.open).toBe(true);
  const backToFirstBtn = await within(drawer).findByRole('link', { name: /Alpha 실행 Goal/ });

  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
  fireEvent.click(backToFirstBtn);
  expect(drawer.open).toBe(false);
  expect(location.pathname).toBe('/goal/G-1');
  await act(async () => { await vi.advanceTimersByTimeAsync(350); });
  expect(document.activeElement).toBe(within(banner).getByRole('heading', { name: 'Alpha 실행 Goal', level: 1 }));
  vi.useRealTimers();
});
