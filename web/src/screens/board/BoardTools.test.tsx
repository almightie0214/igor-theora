import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { fixture, language, task } from './test-helpers';
import { result } from './search-test-helpers';
import { Requests } from '../../data/test-helpers';
import { createRouter } from '../../app/route';
import { readAddress } from '../../app/address';
import graphRoute from '../graph/route';
import decisionsRoute from '../decisions/route';
import historyRoute from '../history/route';
import route from './route';
import workspaceRoute from '../workspace/route';

beforeEach(() => language());
it.each([
  ['/tasks?view=graph', 'graph'], ['/?view=graph', 'graph'], ['/tasks?view=status', 'board'],
  ['/tasks?view=goals', 'board'], ['/task/G-1/T-1?view=graph&from=tasks&source=A', 'graph'],
  ['/task/G-1/T-1?view=status&from=tasks&source=A', 'board'], ['/task/G-1/T-1?view=goals&from=tasks&source=A', 'board'],
  ['/task/G-1/T-1?source=A', 'workspace'], ['/task/G-1/T-1?from=workspace&source=A', 'workspace'],
  ['/task/G-1/T-1?from=done&source=A', 'done'], ['/task/G-1/T-1?from=decisions&source=A', 'decisions'],
])('registers %s without competing with the integrated graph screen', (path, name) => {
  expect(createRouter([route, graphRoute, historyRoute, decisionsRoute, workspaceRoute])(readAddress(new URL(path, 'http://localhost')))?.name).toBe(name);
});
async function resize(width: number) {
  await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
}
it('shares compact view and grouping actions with the wide tools, preserving an open menu and handing focus back after widening', async () => {
  const user = userEvent.setup(); fixture(undefined, { path: '/tasks' });
  const table = await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: '프로젝트별' })); await resize(390);
  const trigger = screen.getByRole('button', { name: '보드 보기 · 상태별' }); await user.click(trigger);
  const group = screen.getByRole('menuitemcheckbox', { name: '프로젝트별' });
  expect(group.getAttribute('aria-checked')).toBe('true'); await user.click(group);
  expect(group.getAttribute('aria-checked')).toBe('false'); expect(localStorage.getItem('boardProjectGroups')).toBe('off');
  const goal = screen.getByRole('menuitemradio', { name: 'Goal별' }); goal.focus();
  await resize(1440); expect(document.activeElement).toBe(goal);
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('radio', { name: '상태별' })));
  expect(screen.getByRole('grid')).toBe(table);
  await resize(390); await user.click(trigger); await user.click(screen.getByRole('menuitemradio', { name: 'Goal별' }));
  expect(new URLSearchParams(location.search).get('view')).toBe('goals'); expect(localStorage.getItem('boardView')).toBe('goals');
  await screen.findByRole('grid', { name: 'Goal별' });
  await user.click(screen.getByRole('button', { name: '보드 보기 · Goal별' }));
  await user.click(screen.getByRole('menuitemradio', { name: '상태별' }));
  expect(await screen.findByRole('grid', { name: 'Task 보드' })).toBe(table);
});

it('shows project bulk toggle and auto-start with tooltip only when a project is selected, across views and searches', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const selected = task('hit', { seq: 1, status: 'ready', execution: { selected: true } });
  const unselected = task('other', { seq: 2, status: 'ready', execution: { selected: false } });
  const reserved = task('internal', { goal: 'theora-wiki', compare: true, seq: 3, status: 'ready', execution: { selected: false } });
  const done = task('done', { seq: 4, status: 'done', execution: { selected: false } });
  const f = fixture([selected, unselected, reserved, done], { path: '/tasks?view=status', fetch: requests.fetch, routes: [graphRoute] });
  await screen.findByRole('grid');
  expect(screen.queryByRole('button', { name: /전체 시작|전체 일시정지/ })).toBeNull();
  expect(screen.queryByRole('button', { name: /자동시작/ })).toBeNull();

  await act(async () => { history.pushState({}, '', '/tasks?project=A&view=status'); window.dispatchEvent(new PopStateEvent('popstate')); });
  // 보드 도구는 머리 줄 아래의 목록 줄(둘째 줄)에 있다.
  const banner = document.querySelector<HTMLElement>('.header-list-bar')!;
  const bulk = () => within(banner).getByRole('button', { name: /Alpha · 전체 (?:시작|일시정지)/ });
  const auto = () => within(banner).getByRole('button', { name: /Alpha · 자동시작/ });
  expect(bulk().getAttribute('aria-label')).toBe('Alpha · 전체 시작');
  expect(auto().textContent).toBe('자동시작 OFF');
  expect(auto().getAttribute('aria-pressed')).toBe('false');
  await user.hover(auto());
  expect((await screen.findByRole('tooltip')).textContent).toMatch(/기본 OFF.*ON 이후 새 등록만.*기존 작업 소급 시작 안 함/);
  await user.unhover(auto());
  await user.click(auto());
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(requests.calls[0].path).toBe('/execution?project=A');
  expect(JSON.parse(String(requests.calls[0].init.body))).toEqual({
    project: 'A', scope: 'project', action: 'auto', target: '', enabled: true, expected_generation: 10,
  });
  await act(async () => requests.calls[0].reply({ project: 'A', accepted: true, generation: 11, control: { available: true, generation: 11, auto_start: true } }));
  act(() => f.store.rows({ source: 'A', execution: { available: true, generation: 11, auto_start: true } }));
  expect(auto().textContent).toBe('자동시작 ON');
  expect(auto().getAttribute('aria-pressed')).toBe('true');

  act(() => f.store.rows({ source: 'A', tasks: [{ ...unselected, execution: { active: true } }] }));
  expect(bulk().getAttribute('aria-label')).toBe('Alpha · 전체 일시정지');
  act(() => f.store.rows({ source: 'A', tasks: [{ ...unselected, execution: { active: true, stopping: true } }] }));
  expect(bulk().getAttribute('aria-label')).toBe('Alpha · 전체 시작');

  await act(async () => { history.pushState({}, '', '/tasks?project=A&view=goals'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('grid', { name: 'Goal별' });
  expect(bulk().getAttribute('aria-label')).toBe('Alpha · 전체 시작');
  expect(auto().textContent).toBe('자동시작 ON');

  await act(async () => { history.pushState({}, '', '/tasks?project=A&view=graph'); window.dispatchEvent(new PopStateEvent('popstate')); });
  expect((await within(banner).findByRole('button', { name: /Alpha · 전체 (?:시작|일시정지)/ })).getAttribute('aria-label')).toBe('Alpha · 전체 시작');
  expect(auto().textContent).toBe('자동시작 ON');

  act(() => f.store.rows({ source: 'A', tasks: [selected, unselected] }));
  await act(async () => { history.pushState({}, '', '/tasks?project=A&view=status&q=hit'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  await act(async () => requests.calls[1].reply(result('hit', [selected])));
  await screen.findByRole('link', { name: 'Task hit' });
  expect(bulk().getAttribute('aria-label')).toBe('Alpha · 전체 시작');
  await user.click(bulk());
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '시작' }));
  await waitFor(() => expect(requests.calls).toHaveLength(3));
  expect(JSON.parse(String(requests.calls[2].init.body))).toEqual({
    project: 'A', scope: 'project', action: 'start', target: '', expected_generation: 11,
  });
});

it('links Task screen tabs across board, history, decisions and from=* details while preserving project/q and clearing q on /decisions project switch', async () => {
  const user = userEvent.setup();
  const seen: string[] = [];
  fixture([task('T-1', { goal: 'G-1', title: 'Alpha Task' })], {
    path: '/tasks?project=A&q=x',
    routes: [historyRoute, decisionsRoute, graphRoute],
    fetch: async path => {
      seen.push(path);
      const url = new URL(path, 'http://fixture');
      if (url.pathname === '/api/project-search') {
        return Response.json(result(url.searchParams.get('q') ?? '', [task('T-1', { goal: 'G-1', title: 'Alpha Task' })]));
      }
      if (url.pathname === '/api/project-done') {
        return Response.json({
          view: 'goals', groups: [], rows: [], total: 0, page: 1,
          projects: [{ id: 'A', name: 'Alpha', prefix: 'AL' }],
        });
      }
      if (url.pathname === '/api/decisions') {
        return Response.json({ project: url.searchParams.get('project') || 'A', rows: [], page: 1, total: 0, goal_options: [] });
      }
      return Response.json({});
    },
  });

  const banner = within(screen.getByRole('banner'));
  const nav = within(screen.getByRole('navigation', { name: '탐색' }));
  const tabs = () => within(screen.getByRole('navigation', { name: 'Task' }));

  await screen.findByRole('grid', { name: 'Task 보드' });
  expect(tabs().getByRole('link', { name: /^보드/ }).getAttribute('aria-current')).toBe('true');
  expect(tabs().getByRole('link', { name: '이력' }).getAttribute('href')).toBe('/done?project=A&q=x');
  expect(tabs().getByRole('link', { name: '결정' }).getAttribute('href')).toBe('/decisions?project=A&q=x');
  expect(nav.getByRole('link', { name: /^Task(?: ·|$)/ }).getAttribute('aria-current')).toBe('page');

  // ① Clicking '이력' from /tasks?project=A&q=x moves to /done with project=A&q=x, renders history, and keeps sidebar Task active.
  await user.click(tabs().getByRole('link', { name: '이력' }));
  await screen.findByRole('grid', { name: '작업 이력' });
  expect(location.pathname).toBe('/done');
  expect(new URLSearchParams(location.search).get('project')).toBe('A');
  expect(new URLSearchParams(location.search).get('q')).toBe('x');
  expect(tabs().getByRole('link', { name: '이력' }).getAttribute('aria-current')).toBe('true');
  expect(tabs().getByRole('link', { name: /^보드/ }).getAttribute('aria-current')).toBeNull();
  expect(nav.getByRole('link', { name: /^Task(?: ·|$)/ }).getAttribute('aria-current')).toBe('page');
  expect(seen.filter(path => path.startsWith('/api/project-done'))).toHaveLength(1);

  // ② On /decisions tab, switching project clears q.
  await user.click(tabs().getByRole('link', { name: '결정' }));
  await screen.findByRole('grid', { name: '결정' });
  expect(location.pathname).toBe('/decisions');
  expect(new URLSearchParams(location.search).get('project')).toBe('A');
  expect(new URLSearchParams(location.search).get('q')).toBe('x');
  expect(tabs().getByRole('link', { name: '결정' }).getAttribute('aria-current')).toBe('true');

  const heading = screen.getByRole('navigation', { name: '탐색' }).querySelector<HTMLElement>('.astryx-side-nav-heading')!;
  expect(within(heading).getByText('Alpha')).toBeTruthy();
  const projectTrigger = within(heading).getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
  projectTrigger.focus();
  await user.keyboard('{Enter}');
  await waitFor(() => expect(projectTrigger.getAttribute('aria-expanded')).toBe('true'));
  expect(screen.getByRole('menuitem', { name: 'Beta' })).toBeTruthy();
  await user.keyboard('{ArrowDown}{Enter}');
  expect(location.pathname + location.search).toBe('/decisions?project=B');
  expect(new URLSearchParams(location.search).has('q')).toBe(false);

  // ③ /task/G-1/T-1?from=done highlights the history tab; from=tasks/decisions and /?view=status match their tabs; direct /task has no tab strip.
  for (const [path, expected] of [
    ['/task/G-1/T-1?source=A&from=done', '이력'],
    ['/task/G-1/T-1?source=A&from=tasks', '보드'],
    ['/task/G-1/T-1?source=A&from=decisions', '결정'],
    ['/?view=status', '보드'],
  ] as const) {
    await act(async () => {
      history.pushState({}, '', path);
      window.dispatchEvent(new PopStateEvent('popstate'));
    });
    expect(tabs().getByRole('link', { name: expected }).getAttribute('aria-current')).toBe('true');
    expect(nav.getByRole('link', { name: /^Task(?: ·|$)/ }).getAttribute('aria-current')).toBe('page');
  }

  await act(async () => {
    history.pushState({}, '', '/task/G-1/T-1?source=A');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  expect(screen.queryByRole('navigation', { name: 'Task' })).toBeNull();
});
