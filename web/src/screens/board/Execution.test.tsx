import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { Requests } from '../../data/test-helpers';
import { defaultTasks, fixture, language, task } from './test-helpers';

beforeEach(() => language());
it('sends a row-scoped source/generation command once, never selects the row, and waits for matching SSE generation', async () => {
  const requests = new Requests(), user = userEvent.setup(), ready = { ...defaultTasks()[3] };
  const f = fixture([ready], { fetch: requests.fetch }); await screen.findByRole('grid');
  const start = screen.getByRole('button', { name: /Task ready.*시작$/ }); await user.click(start);
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(requests.calls[0].path).toBe('/execution?project=A');
  expect(JSON.parse(String(requests.calls[0].init.body))).toEqual({ project: 'A', scope: 'task', action: 'start', target: 'g/ready', expected_generation: 10 });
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
  await user.click(screen.getByRole('button', { name: / 프로젝트$/ }));
  await user.click(await screen.findByRole('option', { name }));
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
  expect(JSON.parse(String(requests.calls[1].init.body))).toMatchObject({ target: 'g/peer', expected_generation: 11 });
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
  expect(JSON.parse(String(requests.calls[1].init.body))).toMatchObject({ target: 'g/peer', expected_generation: generation });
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
  await user.click(screen.getByRole('link', { name: 'Goal' })); expect(screen.queryByRole('grid')).toBeNull();
  await act(async () => {
    f.store.rows({ source: 'A', execution: { available: true, generation: 20 }, tasks: [{ ...a, execution: { selected: true, generation: 20 } }] });
    requests.calls[1].reply({ project: 'B', accepted: false, generation: 30, error: 'B refused' }, 409);
    requests.calls[0].reply({ project: 'A', accepted: true, generation: 20, control: { available: true, generation: 20 } });
  });
  await user.click(screen.getByRole('link', { name: 'Task 보드' }));
  await selectScope(user, 'Beta'); expect(startFor('same', 'Beta').hasAttribute('disabled')).toBe(false);
  expect(screen.getByText('B refused')).toBeTruthy();
  await selectScope(user, 'Alpha'); expect(screen.queryByText('B refused')).toBeNull();
  expect(screen.getByRole('button', { name: /Alpha.*Task same.*일시정지$/ }).hasAttribute('disabled')).toBe(false);
  expect(requests.calls).toHaveLength(2);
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
it('routes a foreign row command to its own project and excludes reserved, ended and unavailable controls', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const f = fixture([task('reserved', { goal: 'theora-maintenance', execution: {} }), task('done', { status: 'done' })], {
    path: '/tasks', beta: [task('foreign', { project: 'B', execution: {} })], fetch: requests.fetch,
  });
  await screen.findByRole('grid'); expect(screen.queryByRole('button', { name: /Task reserved.*시작$/ })).toBeNull();
  const start = screen.getByRole('button', { name: /Beta.*Task foreign.*시작$/ }); await user.click(start);
  await waitFor(() => expect(requests.calls).toHaveLength(1)); expect(requests.calls[0].path).toBe('/execution?project=B');
  await act(async () => requests.calls[0].reply({ project: 'B', accepted: false, error: 'not available' }, 400));
  act(() => f.store.rows({ source: 'B', execution: { available: false } }));
  await screen.findByText('실행 제어 불가'); expect(start.hasAttribute('disabled')).toBe(true);
});
