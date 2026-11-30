import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { Requests } from '../../data/test-helpers';
import graphRoute from '../graph/route';
import projectsRoute from '../projects/route';
import { defaultTasks, fixture, language, task } from './test-helpers';

beforeEach(() => language());
it('sends a row-scoped source/generation command once, never selects the row, and waits for matching SSE generation', async () => {
  const requests = new Requests(), user = userEvent.setup(), ready = { ...defaultTasks()[3] };
  const f = fixture([ready], { fetch: requests.fetch }); await screen.findByRole('grid');
  const start = screen.getByRole('button', { name: /Task ready.*시작$/ }); await user.click(start);
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(requests.calls[0].path).toBe('/execution?project=A');
  expect(JSON.parse(String(requests.calls[0].init.body))).toEqual({ project: 'A', scope: 'task', action: 'start', target: 'G-7/T-4', expected_generation: 10 });
  expect(start.getAttribute('aria-busy')).toBe('true'); expect(start.hasAttribute('disabled')).toBe(true);
  await user.click(start); expect(requests.calls).toHaveLength(1); expect(location.pathname).toBe('/tasks');
  await act(async () => requests.calls[0].reply({ project: 'A', accepted: true, generation: 11, control: { available: true, generation: 11 } }));
  expect(start.hasAttribute('disabled')).toBe(true);
  act(() => f.store.rows({ source: 'A', tasks: [{ ...ready, execution: { selected: true, generation: 11 } }] }));
  await waitFor(() => expect(screen.getByRole('button', { name: /Task ready.*일시정지$/ }).hasAttribute('disabled')).toBe(false));
  await user.click(screen.getByRole('button', { name: /Task ready.*일시정지$/ }));
  await waitFor(() => expect(requests.calls).toHaveLength(2)); expect(JSON.parse(String(requests.calls[1].init.body)).action).toBe('stop');
});
async function selectScope(user: ReturnType<typeof userEvent.setup>, name: string) {
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const heading = nav.querySelector<HTMLElement>('.astryx-side-nav-heading')!;
  const trigger = within(heading).getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
  trigger.focus();
  await user.keyboard('{Enter}');
  await waitFor(() => expect(trigger.getAttribute('aria-expanded')).toBe('true'));
  const menu = screen.getByRole('menu', { name: 'Theora' });
  const items = within(menu).getAllByRole('menuitem');
  const index = items.findIndex(item => item.textContent?.includes(name));
  expect(index).toBeGreaterThanOrEqual(0);
  await user.keyboard(`${'{ArrowDown}'.repeat(index)}{Enter}`);
  expect(within(heading).getByText(name)).toBeTruthy();
}
const startFor = (id: string, project = 'Alpha') => screen.getByRole('button', { name: new RegExp(`${project}.*Task ${id}.*시작(?: 요청 중…)?$`) });
it('shares in-flight and accepted commands across A/all scopes and serializes another A Task with the acknowledged generation', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const one = task('one', { seq: 1, execution: {} }), peer = task('peer', { seq: 2, execution: {} });
  const f = fixture([one, peer], { fetch: requests.fetch }); await screen.findByRole('grid');
  const initial = startFor('one'); await user.click(initial);
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  await selectScope(user, '전체 프로젝트'); const current = startFor('one');
  expect(current).not.toBe(initial); expect(current.getAttribute('aria-busy')).toBe('true');
  await user.click(current); expect(requests.calls).toHaveLength(1); expect(location.pathname).toBe('/tasks');
  await user.click(startFor('peer')); expect(requests.calls).toHaveLength(1);
  expect(startFor('peer').getAttribute('aria-busy')).toBe('true');
  await act(async () => requests.calls[0].reply({ project: 'A', accepted: true, generation: 11, control: { available: true, generation: 11 } }));
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(requests.calls[1].path).toBe('/execution?project=A');
  expect(JSON.parse(String(requests.calls[1].init.body))).toMatchObject({ target: 'G-7/peer', expected_generation: 11 });
  await selectScope(user, 'Alpha'); expect(startFor('one').hasAttribute('disabled')).toBe(true);
  await selectScope(user, '전체 프로젝트'); const returned = startFor('one');
  expect(returned.hasAttribute('disabled')).toBe(true); expect(returned.getAttribute('aria-busy')).toBe('true');
  await user.click(returned); expect(requests.calls).toHaveLength(2);
  await act(async () => requests.calls[1].reply({ project: 'A', accepted: true, generation: 12, control: { available: true, generation: 12 } }));
  await act(async () => f.store.rows({ source: 'A', execution: { available: true, generation: 12 }, tasks: [
    { ...one, execution: { selected: true, generation: 11 } }, { ...peer, execution: { selected: true, generation: 12 } },
  ] }));
  expect(screen.getByRole('button', { name: /Task one.*일시정지$/ }).hasAttribute('disabled')).toBe(false);
  expect(screen.getByRole('button', { name: /Task peer.*일시정지$/ }).hasAttribute('disabled')).toBe(false);
});
it.each([
  ['refused', { project: 'A', accepted: false, generation: 20, error: 'stale generation' }, 409, 'stale generation', 20],
  ['unconfirmed', { project: 'A' }, 200, '명령 접수를 확인할 수 없습니다.', 10],
] as const)('shows the first scope %s result on the current Task and retains the source generation', async (_kind, reply, status, reason, generation) => {
  const requests = new Requests(), user = userEvent.setup();
  fixture([task('one', { seq: 1, execution: {} }), task('peer', { seq: 2, execution: {} })], { fetch: requests.fetch });
  await screen.findByRole('grid'); await user.click(startFor('one'));
  await waitFor(() => expect(requests.calls).toHaveLength(1)); await selectScope(user, '전체 프로젝트');
  await act(async () => requests.calls[0].reply(reply, status));
  await screen.findByText(reason); expect(startFor('one').hasAttribute('disabled')).toBe(false);
  await selectScope(user, 'Alpha'); await selectScope(user, '전체 프로젝트');
  expect(screen.getByText(reason)).toBeTruthy();
  await user.click(startFor('peer')); await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(JSON.parse(String(requests.calls[1].init.body))).toMatchObject({ target: 'G-7/peer', expected_generation: generation });
  await act(async () => requests.calls[1].reply({ project: 'A', accepted: true, generation: 21, control: { available: true, generation: 21 } }));
});
it('keeps equal Goal/Task ids in different sources independent and reads hidden-screen SSE with late replies on return', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const a = task('same', { execution: {} }), b = task('same', { project: 'B', execution: {} });
  const f = fixture([a], { beta: [b], fetch: requests.fetch }); await screen.findByRole('grid');
  await user.click(startFor('same')); await waitFor(() => expect(requests.calls).toHaveLength(1));
  await selectScope(user, 'Beta'); const foreign = startFor('same', 'Beta');
  expect(foreign.hasAttribute('disabled')).toBe(false); expect(foreign.getAttribute('aria-busy')).toBeNull();
  await user.click(foreign); await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(requests.calls.map(call => call.path)).toEqual(['/execution?project=A', '/execution?project=B']);
  await user.click(screen.getByRole('link', { name: 'Theora' })); expect(screen.queryByRole('grid')).toBeNull();
  await act(async () => {
    f.store.rows({ source: 'A', execution: { available: true, generation: 20 }, tasks: [{ ...a, execution: { selected: true, generation: 20 } }] });
    requests.calls[1].reply({ project: 'B', accepted: false, generation: 30, error: 'B refused' }, 409);
    requests.calls[0].reply({ project: 'A', accepted: true, generation: 20, control: { available: true, generation: 20 } });
  });
  await user.click(screen.getByRole('link', { name: /^Task(?: ·|$)/ }));
  await selectScope(user, 'Beta'); expect(startFor('same', 'Beta').hasAttribute('disabled')).toBe(false);
  expect(screen.getByText('B refused')).toBeTruthy();
  await selectScope(user, 'Alpha'); expect(screen.queryByText('B refused')).toBeNull();
  expect(screen.getByRole('button', { name: /Alpha.*Task same.*일시정지$/ }).hasAttribute('disabled')).toBe(false);
  expect(requests.calls).toHaveLength(2);
});
const traffic = (requests: { calls: readonly { path: string; init: RequestInit }[] }) => requests.calls.map(call => [call.init.method ?? 'GET', call.path]);
// Startup source A is supplemented by the registry's A/B list, invalidating the shared chat index once.
const shellReads = [['GET', '/api/projects'], ['GET', '/api/quotas'], ['GET', '/api/design'], ['GET', '/api/design']];
it('bounds normal Goal reads, same-revision revisits and related SSE independently from successful execution writes', async () => {
  const requests = new Requests(), user = userEvent.setup(), row = task('one', { execution: {} });
  const f = fixture([row], { fetch: requests.fetch, detailFetch: requests.fetch }); await screen.findByRole('grid');
  await waitFor(() => expect(traffic(f).toSorted()).toEqual(shellReads.toSorted()));
  await user.click(startFor('one')); await waitFor(() => expect(requests.calls).toHaveLength(1));
  await act(async () => requests.calls[0].reply({ project: 'A', accepted: true, generation: 11, control: { available: true, generation: 11 } }));
  expect(traffic(requests)).toEqual([['POST', '/execution?project=A']]);
  expect(traffic(f).toSorted()).toEqual([...shellReads, ['POST', '/execution?project=A']].toSorted());
  const visitGoal = async () => { await user.click(screen.getByRole('link', { name: 'Alpha' })); };
  await visitGoal(); await waitFor(() => expect(traffic(requests)).toEqual([['POST', '/execution?project=A'], ['GET', '/api/goal/G-7?project=A']]));
  const goal = { id: 'G-7', project: 'A', title: 'Goal A', spec: '', design: '', tasks: [{ ...row, human_questions: [], pending_inputs: [] }] };
  await act(async () => requests.calls[1].reply(goal)); await screen.findByRole('heading', { name: 'Goal A' });
  await user.click(screen.getByRole('link', { name: /^Task(?: ·|$)/ })); await screen.findByRole('grid');
  await visitGoal(); await screen.findByRole('heading', { name: 'Goal A' });
  expect(traffic(requests)).toEqual([['POST', '/execution?project=A'], ['GET', '/api/goal/G-7?project=A']]);
  act(() => f.store.tables({ project: 'B', tables: ['tasks'] }));
  expect(traffic(requests)).toEqual([['POST', '/execution?project=A'], ['GET', '/api/goal/G-7?project=A']]);
  act(() => f.store.tables({ project: 'A', tables: ['tasks'] }));
  await waitFor(() => expect(traffic(requests)).toEqual([['POST', '/execution?project=A'], ['GET', '/api/goal/G-7?project=A'], ['GET', '/api/goal/G-7?project=A']]));
  await act(async () => requests.calls[2].reply({ ...goal, title: 'Goal A updated' }));
  await screen.findByRole('heading', { name: 'Goal A updated' });
  // Also account for shell-owned reads: no method or extra GET is filtered out.
  expect(traffic(f).toSorted()).toEqual([
    ...shellReads, ['POST', '/execution?project=A'],
    // Model settings revalidate on each visible chat composer entry; Goal detail itself is cached.
    ['GET', '/api/settings'], ['GET', '/api/settings'], ['GET', '/api/goal/G-7?project=A'],
    ['GET', '/api/design'], ['GET', '/api/goal/G-7?project=A'], ['GET', '/api/design'],
  ].toSorted());
});
it('cancels unfinished Goal reads on leave and retries exactly once while preserving the two source execution commands', async () => {
  const requests = new Requests(), user = userEvent.setup(), a = task('same', { execution: {} }), b = task('same', { project: 'B', execution: {} });
  const f = fixture([a], { beta: [b], fetch: requests.fetch, detailFetch: requests.fetch }); await screen.findByRole('grid');
  await waitFor(() => expect(traffic(f).toSorted()).toEqual(shellReads.toSorted()));
  await user.click(startFor('same')); await selectScope(user, 'Beta'); await user.click(startFor('same', 'Beta'));
  await waitFor(() => expect(traffic(requests)).toEqual([['POST', '/execution?project=A'], ['POST', '/execution?project=B']]));
  expect(requests.calls.map(call => JSON.parse(String(call.init.body)).target)).toEqual(['G-7/same', 'G-7/same']);
  await user.click(screen.getByRole('link', { name: 'Beta' }));
  await waitFor(() => expect(requests.calls).toHaveLength(3));
  expect(traffic(requests)[2]).toEqual(['GET', '/api/goal/G-7?project=B']);
  await user.click(screen.getByRole('link', { name: /^Task(?: ·|$)/ })); await screen.findByRole('grid');
  expect(requests.calls[2].init.signal?.aborted).toBe(true);
  await user.click(screen.getByRole('link', { name: 'Beta' }));
  await waitFor(() => expect(traffic(requests)).toEqual([['POST', '/execution?project=A'], ['POST', '/execution?project=B'],
    ['GET', '/api/goal/G-7?project=B'], ['GET', '/api/goal/G-7?project=B']]));
  await act(async () => {
    requests.calls[2].reply({ id: 'G-7', title: 'Obsolete', tasks: [] });
    requests.calls[3].reply({ id: 'G-7', project: 'B', title: 'Current B', tasks: [{ ...b, human_questions: [], pending_inputs: [] }] });
    requests.calls[1].reply({ project: 'B', accepted: false, generation: 30, error: 'B refused' }, 409);
    requests.calls[0].reply({ project: 'A', accepted: true, generation: 20, control: { available: true, generation: 20 } });
    f.store.rows({ source: 'A', tasks: [{ ...a, execution: { generation: 20, selected: true } }], execution: { available: true, generation: 20 } });
  });
  await screen.findByRole('heading', { name: 'Current B' }); expect(screen.queryByText('Obsolete')).toBeNull();
  expect(requests.calls).toHaveLength(4);
  await user.click(screen.getByRole('link', { name: /^Task(?: ·|$)/ })); await screen.findByRole('grid');
  expect(within(screen.getByRole('grid')).getByText('B refused')).toBeTruthy(); expect(startFor('same', 'Beta').hasAttribute('disabled')).toBe(false);
  await selectScope(user, 'Alpha'); expect(screen.getByRole('button', { name: /Alpha.*Task same.*일시정지$/ }).hasAttribute('disabled')).toBe(false);
  expect(traffic(requests)).toEqual([['POST', '/execution?project=A'], ['POST', '/execution?project=B'],
    ['GET', '/api/goal/G-7?project=B'], ['GET', '/api/goal/G-7?project=B']]);
  expect(traffic(f).toSorted()).toEqual([
    ...shellReads, ['POST', '/execution?project=A'], ['POST', '/execution?project=B'],
    ['GET', '/api/settings'], ['GET', '/api/settings'], ['GET', '/api/goal/G-7?project=B'], ['GET', '/api/goal/G-7?project=B'],
  ].toSorted());
});
it('confirms destructive restart, preserves the row on refusal, and exposes the reason for retry', async () => {
  const requests = new Requests(), user = userEvent.setup(); fixture([defaultTasks()[2]], { fetch: requests.fetch });
  await screen.findByRole('grid'); const restart = screen.getByRole('button', { name: /Task blocked.*다시 시작$/ });
  await user.click(restart); expect(requests.calls).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: '취소' })); expect(requests.calls).toHaveLength(0);
  await user.click(restart); const dialog = screen.getByRole('dialog');
  await user.click(within(dialog).getByRole('button', { name: '다시 시작' }));
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(JSON.parse(String(requests.calls[0].init.body)).action).toBe('restart');
  await act(async () => requests.calls[0].reply({ project: 'A', accepted: false, generation: 10, error: 'stale generation' }, 409));
  await screen.findByText('stale generation'); expect(location.pathname).toBe('/tasks'); expect(restart.hasAttribute('disabled')).toBe(false);
});
it('shares one execution owner across /projects, the board and its graph view instead of a per-screen one', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const ready = task('ready', { seq: 1, execution: {} }), peer = task('peer', { seq: 2, execution: {} });
  const f = fixture([ready, peer], {
    path: '/projects', fetch: requests.fetch, routes: [graphRoute, projectsRoute],
  });
  const go = async (path: string) => act(async () => { history.pushState({}, '', path); window.dispatchEvent(new PopStateEvent('popstate')); });
  const alphaRow = async () => (await screen.findByRole('link', { name: 'Alpha' })).closest('[role=row]') as HTMLElement;
  await user.click(within(await alphaRow()).getByRole('button', { name: /Alpha · 전체 시작/ }));
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '시작' }));
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(JSON.parse(String(requests.calls[0].init.body))).toMatchObject({ project: 'A', scope: 'project', action: 'start', expected_generation: 10 });
  // Switching to /tasks?view=graph&project=A and all-project graph keeps the same owner while in-flight and after HTTP 200.
  await go('/tasks?project=A&view=graph'); await screen.findByRole('radio', { name: '그래프' });
  await act(async () => requests.calls[0].reply({ project: 'A', accepted: true, generation: 11, control: { available: true, generation: 11 } }));
  await go('/tasks?view=graph'); await screen.findByRole('radio', { name: '그래프' });
  await go('/tasks?project=A&view=status');
  await screen.findByRole('grid', { name: 'Task 보드' });
  // Subsequent command from the board uses the generation acknowledged on /projects instead of stale 10.
  await user.click(startFor('peer'));
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(JSON.parse(String(requests.calls[1].init.body))).toMatchObject({ project: 'A', target: 'G-7/peer', expected_generation: 11 });
  await act(async () => requests.calls[1].reply({ project: 'A', accepted: true, generation: 12, control: { available: true, generation: 12 } }));
  await go('/projects');
  expect(within(await alphaRow()).getByRole('button', { name: /Alpha · 전체 시작 요청 중…/ }).hasAttribute('disabled')).toBe(true);
  act(() => f.store.rows({ source: 'A', execution: { available: true, generation: 12 }, tasks: [
    { ...ready, execution: { selected: true, generation: 12 } }, { ...peer, execution: { selected: true, generation: 12 } },
  ] }));
  expect(within(await alphaRow()).getByRole('button', { name: /Alpha · 전체 일시정지/ }).hasAttribute('disabled')).toBe(false);
  expect(requests.calls).toHaveLength(2);
});
it('routes a foreign row command to its own project and excludes reserved, ended and unavailable controls', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const f = fixture([task('reserved', { goal: 'theora-maintenance', compare: true, execution: {} }), task('done', { status: 'done' })], {
    path: '/tasks', beta: [task('foreign', { project: 'B', execution: {} })], fetch: requests.fetch,
  });
  await screen.findByRole('grid'); expect(screen.queryByRole('button', { name: /Task reserved.*시작$/ })).toBeNull();
  const start = screen.getByRole('button', { name: /Beta.*Task foreign.*시작$/ }); await user.click(start);
  await waitFor(() => expect(requests.calls).toHaveLength(1)); expect(requests.calls[0].path).toBe('/execution?project=B');
  await act(async () => requests.calls[0].reply({ project: 'B', accepted: false, error: 'not available' }, 400));
  act(() => f.store.rows({ source: 'B', execution: { available: false } }));
  await screen.findByText('실행 제어 불가'); expect(start.hasAttribute('disabled')).toBe(true);
});
