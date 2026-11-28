import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { Requests } from '../../data/test-helpers';
import { fixture, language, task } from './test-helpers';
import { result } from './search-test-helpers';
import type { BoardTask } from './model';

beforeEach(() => language());

const groupBtn = (key: string) => document.querySelector<HTMLButtonElement>(`[data-group-action="${key}"]`);
const bodyOf = (requests: Requests, index: number) => JSON.parse(String(requests.calls[index].init.body));
const ok = (project: string, generation: number) => ({
  project, generation, accepted: true, control: { available: true, generation },
});

it('confirms filtered and folded pending/running status heads, excludes blocked/reserved, cancels without sending and sends one atomic POST per project', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const alpha: BoardTask[] = [
    task('p1', { seq: 1, goal: 'g', goal_seq: 7, goal_title: 'Goal g', status: 'ready', execution: {} }),
    task('p2', { seq: 2, goal: 'h', goal_seq: 8, goal_title: 'Goal h', status: 'pending', execution: {} }),
    task('res', { seq: 3, goal: 'theora-compare', compare: true, goal_seq: 9, status: 'ready', execution: {} }),
    task('blk', { seq: 4, goal: 'g', status: 'blocked', execution: {} }),
    task('r1', { seq: 5, goal: 'g', status: 'running', execution: { selected: true, active: true } }),
  ];
  const beta: BoardTask[] = [
    task('bp1', { project: 'B', seq: 1, goal: 'g', goal_seq: 7, status: 'ready', execution: {} }),
    task('br1', { project: 'B', seq: 2, goal: 'g', status: 'running', execution: { selected: true, active: true } }),
  ];
  fixture(alpha, { path: '/tasks?view=status', beta, fetch: requests.fetch });
  await screen.findByRole('grid');
  expect(groupBtn('pending')?.textContent).toBe('시작');
  expect(groupBtn('running')?.textContent).toBe('정지');
  expect(groupBtn('blocked')).toBeNull();

  await user.click(groupBtn('pending')!);
  let dialog = screen.getByRole('dialog');
  expect(dialog.textContent).toContain('시작할 Task 3개');
  expect(dialog.textContent).toContain('Alpha');
  expect(dialog.textContent).toContain('Beta');
  expect(dialog.textContent).not.toContain('theora-');
  expect(location.pathname).toBe('/tasks');
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(requests.calls).toHaveLength(0);
  expect(document.activeElement).toBe(groupBtn('pending'));

  await user.keyboard('{Enter}');
  expect(screen.getByRole('dialog').textContent).toContain('시작할 Task 3개');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(requests.calls).toHaveLength(0);

  const pendingFold = screen.getByRole('button', { name: '대기 4' });
  await user.click(pendingFold);
  expect(pendingFold.getAttribute('aria-expanded')).toBe('false');
  await user.click(groupBtn('pending')!);
  dialog = screen.getByRole('dialog');
  await user.click(within(dialog).getByRole('button', { name: '시작' }));
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(requests.calls[0].path).toBe('/execution?project=A');
  expect(bodyOf(requests, 0)).toEqual({ project: 'A', scope: 'tasks', action: 'start', targets: ['g/p1', 'h/p2'], expected_generation: 10 });
  await act(async () => requests.calls[0].reply(ok('A', 11)));
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(requests.calls[1].path).toBe('/execution?project=B');
  expect(bodyOf(requests, 1)).toEqual({ project: 'B', scope: 'tasks', action: 'start', targets: ['g/bp1'], expected_generation: 10 });
  await act(async () => requests.calls[1].reply(ok('B', 11)));
  await screen.findByText(/시작 3개 중 접수 3/);
  expect(pendingFold.getAttribute('aria-expanded')).toBe('false');
});

it.each([1, 10, 54])('sends one atomic task-list request for %i pending Tasks and keeps pending state until SSE', async count => {
  const requests = new Requests(), user = userEvent.setup();
  const rows = Array.from({ length: count }, (_, i) => task(`t${i + 1}`, { seq: i + 1, status: 'ready', execution: { selected: false } }));
  const f = fixture(rows, { path: '/tasks?project=A&view=status', fetch: requests.fetch });
  await screen.findByRole('grid');
  await user.click(groupBtn('pending')!);
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '시작' }));
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(bodyOf(requests, 0)).toEqual({
    project: 'A', scope: 'tasks', action: 'start',
    targets: rows.map(row => `G-7/${row.id}`), expected_generation: 10,
  });
  expect(groupBtn('pending')?.getAttribute('aria-busy')).toBe('true');
  expect(groupBtn('pending')?.hasAttribute('disabled')).toBe(true);
  await act(async () => requests.calls[0].reply(ok('A', 11)));
  await screen.findByText(new RegExp(`시작 ${count}개 중 접수 ${count}`));
  expect(groupBtn('pending')?.textContent).toBe('정지');
  expect(requests.calls).toHaveLength(1);
  act(() => f.store.rows({ source: 'A', execution: { available: true, generation: 11 },
    tasks: rows.map(row => ({ ...row, execution: { selected: true, generation: 11 } })) }));
  expect(groupBtn('pending')?.textContent).toBe('정지');
});

it('handles mixed running/pending targets, running chip filtering, unavailable source blocking and vanished targets', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const rows: BoardTask[] = [
    task('run', { seq: 1, status: 'running', execution: { selected: false, active: true } }),
    task('held', { seq: 2, status: 'paused', execution: { selected: false, active: false } }),
    task('chosen', { seq: 3, status: 'ready', execution: { selected: true, active: false } }),
    task('off', { seq: 4, status: 'pending', execution: { selected: false, active: false } }),
  ];
  const f = fixture(rows, { path: '/tasks?project=A&view=status', fetch: requests.fetch });
  await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: '일시정지 1' }));
  expect(groupBtn('running')?.textContent).toBe('시작');
  await user.click(groupBtn('running')!);
  expect(screen.getByRole('dialog').textContent).toContain('시작할 Task 1개');
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '시작' }));
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(bodyOf(requests, 0)).toMatchObject({ action: 'start', targets: ['G-7/held'] });
  await act(async () => requests.calls[0].reply(ok('A', 11)));

  await user.click(groupBtn('pending')!);
  expect(screen.getByRole('dialog').textContent).toContain('시작할 Task 1개');
  act(() => f.store.rows({ source: 'A', removed: { tasks: [{ goal: 'G-7', id: 'off' }] } }));
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '시작' }));
  await screen.findByText(/보내지 않았습니다.*T-4.*대상을 찾을 수 없습니다/);
  expect(requests.calls).toHaveLength(1);

  act(() => f.store.rows({ source: 'A', execution: { available: false, generation: 11 } }));
  expect(groupBtn('pending')).toBeNull();
  expect(groupBtn('running')).toBeNull();
});

it('names unreadable mixed-source rows and blocks confirmation without sending', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const f = fixture([task('a1', { seq: 1, status: 'ready', execution: {} })], {
    path: '/tasks?view=status',
    beta: [task('b1', { project: 'B', seq: 2, status: 'ready', execution: { selected: true } })],
    fetch: requests.fetch,
  });
  act(() => f.store.rows({ source: 'B', execution: { available: false, generation: 10 } }));
  await screen.findByRole('grid');
  expect(groupBtn('pending')?.textContent).toBe('시작');
  await user.click(groupBtn('pending')!);
  const dialog = screen.getByRole('dialog');
  expect(dialog.textContent).toContain('시작할 Task 1개');
  expect(dialog.textContent).toContain('Beta T-2 · 실행 제어를 사용할 수 없습니다.');
  const confirm = within(dialog).getByRole('button', { name: '시작' });
  expect(confirm.hasAttribute('disabled')).toBe(true);
  await user.click(confirm);
  expect(requests.calls).toHaveLength(0);
});

it('freezes searched targets, locks before send, stops on first failure and preserves partial result across view round trips', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const f = fixture([task('a1', { seq: 1, status: 'ready', execution: {} }), task('a2', { seq: 2, status: 'ready', execution: {} })], {
    path: '/tasks?view=status',
    beta: [task('b1', { project: 'B', seq: 1, status: 'ready', execution: {} }), task('b2', { project: 'B', seq: 2, status: 'ready', execution: {} })],
    fetch: requests.fetch,
  });
  await screen.findByRole('grid');
  await act(async () => { history.pushState({}, '', '/tasks?view=status&q=a1'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  await act(async () => requests.calls[0].reply(result('a1', [
    task('a1', { seq: 1, status: 'ready' }),
    task('b1', { project: 'B', seq: 1, status: 'ready' }),
    task('b2', { project: 'B', seq: 2, status: 'ready' }),
  ])));
  await screen.findByRole('link', { name: 'Task a1' });
  await waitFor(() => expect(screen.queryByRole('link', { name: 'Task a2' })).toBeNull());
  await user.click(groupBtn('pending')!);
  expect(screen.getByRole('dialog').textContent).toContain('시작할 Task 3개');
  await act(async () => { history.pushState({}, '', '/tasks?view=status'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('link', { name: 'Task a2' });
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '시작' }));
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(bodyOf(requests, 1)).toMatchObject({ project: 'A', targets: ['G-7/a1'] });
  expect(groupBtn('pending')?.getAttribute('aria-busy')).toBe('true');
  expect(screen.getByRole('button', { name: /Beta.*Task b1.*시작/ }).hasAttribute('disabled')).toBe(true);

  await act(async () => requests.calls[1].reply(ok('A', 11)));
  await waitFor(() => expect(requests.calls).toHaveLength(3));
  await act(async () => requests.calls[2].reply({ project: 'B', accepted: false, error: 'generation changed' }, 409));
  await screen.findByText(/시작 3개 중 접수 1 · 거부 2.*generation changed/);

  await user.click(screen.getByRole('radio', { name: 'Goal별' }));
  await screen.findByRole('grid', { name: 'Goal별' });
  await user.click(screen.getByRole('radio', { name: '상태별' }));
  await screen.findByRole('grid', { name: 'Task 보드' });
  expect(screen.getByText(/거부 2/)).toBeTruthy();
  expect(f.calls.filter(call => call.path.includes('project-board'))).toHaveLength(0);
});

it('starts Alpha pending group inside project grouping with one atomic write while keeping Beta excluded and available', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const alpha: BoardTask[] = [
    task('active', { seq: 1, status: 'running', execution: { selected: true, active: true } }),
    task('wait', { seq: 2, status: 'ready', execution: {} }),
    task('later', { seq: 3, status: 'pending', execution: {} }),
  ];
  const beta: BoardTask[] = [
    task('bwait', { project: 'B', seq: 2, status: 'ready', execution: {} }),
  ];
  const f = fixture(alpha, { path: '/tasks?view=status', beta, fetch: requests.fetch });
  await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: '프로젝트로 묶기' }));

  const alphaPending = groupBtn('A|pending')!;
  const betaPending = groupBtn('B|pending')!;
  expect(alphaPending.textContent).toBe('시작');
  await user.click(alphaPending);
  const dialog = screen.getByRole('dialog');
  expect(dialog.textContent).toContain('시작할 Task 2개');
  expect(dialog.textContent).toContain('Alpha');
  expect(dialog.textContent).not.toContain('Beta');
  expect(dialog.textContent).toContain('T-2');
  expect(dialog.textContent).toContain('T-3');
  expect(dialog.textContent).not.toContain('T-1');

  await user.click(within(dialog).getByRole('button', { name: '시작' }));
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(requests.calls[0].path).toBe('/execution?project=A');
  expect(bodyOf(requests, 0)).toEqual({
    project: 'A', scope: 'tasks', action: 'start', targets: ['G-7/wait', 'G-7/later'], expected_generation: 10,
  });
  expect(groupBtn('A|pending')?.getAttribute('aria-busy')).toBe('true');
  expect(betaPending.hasAttribute('disabled')).toBe(false);
  expect(betaPending.getAttribute('aria-busy')).toBeNull();

  act(() => f.store.rows({ source: 'A', tasks: [{ ...alpha[0], title: 'Active updated' }] }));
  expect(groupBtn('B|pending')?.hasAttribute('disabled')).toBe(false);
  await act(async () => requests.calls[0].reply(ok('A', 11)));
  await screen.findByText(/시작 2개 중 접수 2/);
  expect(requests.calls).toHaveLength(1);
});

it('limits pending group targets to the Goal column filter and confirms pending deselect when all visible targets are selected', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const rows: BoardTask[] = [
    task('f1', { seq: 1, goal: 'g', goal_seq: 7, goal_title: 'Goal g', status: 'ready', execution: { selected: false } }),
    task('f2', { seq: 2, goal: 'h', goal_seq: 8, goal_title: 'Goal h', status: 'ready', execution: { selected: true } }),
  ];
  fixture(rows, { path: '/tasks?project=A&view=status', fetch: requests.fetch });
  await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: 'Goal 필터' }));
  const input = screen.getByRole('combobox', { name: 'Goal 필터 값 찾기' });
  await user.type(input, 'Goal h');
  await user.keyboard('{ArrowDown}{Enter}{Escape}');
  expect(groupBtn('pending')?.textContent).toBe('정지');

  await user.click(groupBtn('pending')!);
  const dialog = screen.getByRole('dialog');
  expect(dialog.textContent).toContain('선택을 풀 Task 1개');
  expect(dialog.textContent).toContain('T-2');
  expect(dialog.textContent).not.toContain('T-1');
  await user.click(within(dialog).getByRole('button', { name: '정지' }));
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(bodyOf(requests, 0)).toEqual({
    project: 'A', scope: 'tasks', action: 'stop', targets: ['h/f2'], expected_generation: 10,
  });
  await act(async () => requests.calls[0].reply(ok('A', 11)));
  expect(groupBtn('pending')?.textContent).toBe('시작');
});
