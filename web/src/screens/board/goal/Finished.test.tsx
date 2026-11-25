import { act, cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { Requests } from '../../../data/test-helpers';
import { fixture, language, task } from '../test-helpers';
import type { BoardGoal } from '../model';

beforeEach(() => language());
afterEach(cleanup);
const finished: BoardGoal[] = [
  { project: 'A', id: 'done', seq: 9, title: 'Finished goal', status: 'done', total: 2, done: 2 },
  { project: 'A', id: 'closed', seq: 2, title: 'Closed goal', status: 'closed', total: 2, done: 1 },
];
async function setup() {
  const requests = new Requests();
  const view = fixture([], { path: '/tasks?project=A&view=goals', fetch: requests.fetch });
  act(() => view.store.rows({ source: 'A', finished: { rev: 'one', goals: 2, total: 4, done: 3 }, goals: [] }));
  await screen.findByRole('grid', { name: 'Goal별' });
  return { ...view, requests };
}
const table = () => screen.getByRole('grid', { name: 'Goal별' });
const band = () => within(table()).getByRole('button', { name: /^끝난 Goal/ });
async function toggleGoal(id: string) { await userEvent.click(within(table()).getByRole('button', { name: `Alpha · ${id}` })); }
async function reply(requests: Requests, index: number, body: unknown, code = 200) {
  await act(async () => requests.calls[index].reply(body, code));
}
it('lazily reads heads once per revision, folds ended Goals by default, and caches completed children', async () => {
  const { requests, store } = await setup();
  expect(band().getAttribute('aria-expanded')).toBe('false'); expect(requests.calls).toHaveLength(0);
  await userEvent.click(band()); await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(requests.calls[0].path).toBe('/api/project-board?finished=1&project=A');
  const notice = within(table()).getByText('불러오는 중…').closest('tr')!;
  expect(notice.querySelectorAll('td')).toHaveLength(1); expect(notice.querySelector('td')?.colSpan).toBe(4);
  expect(within(notice).queryByRole('button')).toBeNull(); expect(notice.querySelector('[aria-expanded]')).toBeNull();
  await userEvent.click(notice); notice.focus(); await userEvent.keyboard('{Enter}'); expect(location.pathname).toBe('/tasks');
  expect(notice.getAttribute('aria-selected')).not.toBe('true');
  await reply(requests, 0, { goals: finished });
  expect(screen.getByRole('link', { name: 'Finished goal' })).toBeTruthy();
  expect(within(table()).getByRole('button', { name: 'Alpha · AL-9' }).getAttribute('aria-expanded')).toBe('false');
  await userEvent.click(band()); await userEvent.click(band()); expect(requests.calls).toHaveLength(1);
  await toggleGoal('AL-9'); await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(requests.calls[1].path).toBe('/api/goal-tasks/done?project=A');
  await reply(requests, 1, { status: 'done', tasks: [task('b', { seq: 2, status: 'done' }), task('a', { seq: 1, title: 'Completed task', status: 'done' })] });
  expect([...table().querySelectorAll('[data-board-key] a')].map(node => node.textContent)).toEqual(['Completed task', 'Task b']);
  await toggleGoal('AL-9'); await toggleGoal('AL-9'); expect(requests.calls).toHaveLength(2);
  act(() => store.tables({ project: 'A', tables: ['tasks'] })); expect(requests.calls).toHaveLength(2);
  await userEvent.click(screen.getByRole('link', { name: 'Completed task' }));
  expect(await screen.findByRole('heading', { name: 'Completed task' })).toBeTruthy();
  expect(requests.calls.map(call => call.path)).toEqual(['/api/project-board?finished=1&project=A', '/api/goal-tasks/done?project=A',
    '/api/project-board?finished=1&project=A', '/api/project-done?view=goals&sort=completed&dir=desc&page=1&project=A']);
  await reply(requests, 2, { goals: finished });
  await reply(requests, 3, { groups: [], total: 0, page: 1, projects: [{ id: 'A' }] });
  expect(screen.queryByText('대상을 찾을 수 없습니다.')).toBeNull();
  await userEvent.click(screen.getByRole('button', { name: /^(닫기|뒤로)$/ }));
  act(() => store.rows({ source: 'A', finished: { rev: 'two', goals: 2, total: 4, done: 3 } }));
  await waitFor(() => expect(requests.calls).toHaveLength(5));
  expect(requests.calls.slice(4).map(call => [call.init.method ?? 'GET', call.path])).toEqual([['GET', '/api/project-board?finished=1&project=A']]);
  await reply(requests, 4, { goals: finished.map(goal => goal.id === 'done' ? { ...goal, title: 'Updated finish' } : goal) });
  expect(screen.getByRole('link', { name: 'Updated finish' })).toBeTruthy();
  expect(screen.getByRole('link', { name: 'Completed task' })).toBeTruthy();
});
it('shows head failure without a retry loop and retries on re-expansion, preserving prior rows during revalidation', async () => {
  const { requests, store } = await setup();
  await userEvent.click(band()); await reply(requests, 0, { error: 'head unavailable' }, 500);
  await screen.findByText(/불러오지 못함 — 다시 펼치세요/); expect(requests.calls).toHaveLength(1);
  await userEvent.click(band()); await userEvent.click(band()); await waitFor(() => expect(requests.calls).toHaveLength(2));
  await reply(requests, 1, { goals: finished }); const original = screen.getByRole('link', { name: 'Finished goal' });
  act(() => store.rows({ source: 'A', finished: { rev: 'two', goals: 2, total: 4, done: 3 } }));
  await waitFor(() => expect(requests.calls).toHaveLength(3)); expect(original.isConnected).toBe(true);
  await reply(requests, 2, { error: 'new head failure' }, 500); expect(original.isConnected).toBe(true);
  expect(screen.getByText(/new head failure/)).toBeTruthy();
  act(() => store.rows({ source: 'A', goals: [{ ...finished[0], title: 'Reopened goal', status: 'open' }],
    finished: { rev: 'three', goals: 1, total: 2, done: 1 } }));
  expect(screen.getByRole('link', { name: 'Reopened goal' })).toBeTruthy();
  expect(screen.queryByRole('link', { name: 'Finished goal' })).toBeNull();
  act(() => store.rows({ source: 'A', finished: { rev: 'four', goals: 0, total: 0, done: 0 } }));
  expect(screen.queryByRole('link', { name: 'Closed goal' })).toBeNull();
  expect(screen.queryByRole('button', { name: /^끝난 Goal/ })).toBeNull();
});
it.each(['pending', 'failed', 'succeeded'] as const)('keeps %s project heads independent of a sibling finished band', async state => {
  const requests = new Requests(), view = fixture([], { path: '/tasks?view=goals', fetch: requests.fetch });
  act(() => {
    view.store.rows({ source: 'A', finished: { rev: 'A-one', goals: 1, total: 2, done: 2 } });
    view.store.rows({ source: 'B', finished: { rev: 'B-one', goals: 1, total: 2, done: 1 } });
  });
  await screen.findByRole('grid', { name: 'Goal별' });
  await userEvent.click(screen.getByRole('button', { name: '프로젝트로 묶기' }));
  const bands = within(table()).getAllByRole('button', { name: /^끝난 Goal/ });
  await userEvent.click(bands[0]); await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(requests.calls[0].path).toBe('/api/project-board?finished=1&project=A');
  if (state === 'failed') await reply(requests, 0, { error: 'Alpha heads failed' }, 500);
  if (state === 'succeeded') await reply(requests, 0, { goals: [finished[0]] });
  await userEvent.click(bands[1]); await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(requests.calls[1].path).toBe('/api/project-board?finished=1&project=B');
  await userEvent.click(bands[1]); expect(requests.calls).toHaveLength(2);
  expect(requests.calls[0].init.signal?.aborted).toBe(false); expect(requests.calls[1].init.signal?.aborted).toBe(false);
  await userEvent.click(bands[1]); expect(requests.calls).toHaveLength(2);
  if (state === 'pending') await reply(requests, 0, { goals: [finished[0]] });
  await reply(requests, 1, { error: 'Beta heads failed' }, 500);
  await userEvent.click(bands[1]); expect(requests.calls).toHaveLength(2);
  await userEvent.click(bands[1]); await waitFor(() => expect(requests.calls).toHaveLength(3));
  expect(requests.calls[2].path).toBe('/api/project-board?finished=1&project=B');
  await reply(requests, 2, { error: 'Beta still failed' }, 500);
  if (state === 'failed') {
    expect(screen.getByText(/Alpha heads failed/)).toBeTruthy();
    await userEvent.click(bands[0]); expect(requests.calls).toHaveLength(3);
    await userEvent.click(bands[0]); await waitFor(() => expect(requests.calls).toHaveLength(4));
    expect(requests.calls[3].path).toBe('/api/project-board?finished=1&project=A');
    await reply(requests, 3, { error: 'Alpha still failed' }, 500);
  }
  const count = requests.calls.length;
  act(() => view.store.rows({ source: 'A', finished: { rev: 'A-two', goals: 1, total: 2, done: 2 } }));
  await waitFor(() => expect(requests.calls).toHaveLength(count + 1));
  expect(requests.calls[count].path).toBe('/api/project-board?finished=1&project=A');
  await reply(requests, count, { goals: [finished[0]] });
  await userEvent.click(bands[0]); await userEvent.click(bands[0]); expect(requests.calls).toHaveLength(count + 1);
  expect(screen.getByText(/Beta still failed/)).toBeTruthy();
});
it('retries missing Goal tasks after refolding and rejects late results after the Goal is collapsed', async () => {
  const { requests } = await setup(); await userEvent.click(band()); await reply(requests, 0, { goals: finished });
  await toggleGoal('AL-2'); await waitFor(() => expect(requests.calls).toHaveLength(2));
  await reply(requests, 1, { error: 'not found' }, 404); await screen.findByText(/not found/);
  expect(requests.calls).toHaveLength(2); await toggleGoal('AL-2'); await toggleGoal('AL-2');
  await waitFor(() => expect(requests.calls).toHaveLength(3)); await toggleGoal('AL-2');
  expect(requests.calls[2].init.signal?.aborted).toBe(true);
  await reply(requests, 2, { tasks: [task('late', { title: 'Obsolete task' })] });
  expect(screen.queryByRole('link', { name: 'Obsolete task' })).toBeNull();
  await toggleGoal('AL-2'); await waitFor(() => expect(requests.calls).toHaveLength(4));
  await reply(requests, 3, { tasks: [task('fresh', { title: 'Closed child', status: 'blocked', blocked_reason: 'closed: user' })] });
  expect(await screen.findByRole('link', { name: 'Closed child' })).toBeTruthy();
});
it.each(['pending', 'failed', 'succeeded'] as const)('keeps a %s Goal read independent of a sibling fold and revision change', async state => {
  const { requests, store } = await setup(); await userEvent.click(band()); await reply(requests, 0, { goals: finished });
  await toggleGoal('AL-9'); await waitFor(() => expect(requests.calls).toHaveLength(2));
  const a = requests.calls[1];
  if (state === 'failed') await reply(requests, 1, { error: 'A read failed' }, 500);
  if (state === 'succeeded') await reply(requests, 1, { tasks: [task('a', { title: 'A cached child', status: 'done' })] });
  await toggleGoal('AL-2'); await waitFor(() => expect(requests.calls).toHaveLength(3));
  expect(requests.calls[2].path).toBe('/api/goal-tasks/closed?project=A');
  expect(a.init.signal?.aborted).toBe(false);
  const b = requests.calls[2];
  await toggleGoal('AL-2'); expect(b.init.signal?.aborted).toBe(true); expect(a.init.signal?.aborted).toBe(false);
  expect(requests.calls).toHaveLength(3);
  await toggleGoal('AL-2'); await waitFor(() => expect(requests.calls).toHaveLength(4));
  act(() => {
    store.tables({ project: 'A', tables: ['tasks'] });
    store.tables({ project: 'A', tables: ['goals'] });
  });
  expect(requests.calls).toHaveLength(4);
  expect(requests.calls[3].init.signal?.aborted).toBe(false); expect(a.init.signal?.aborted).toBe(false);
  await reply(requests, 3, { tasks: [task('b-old', { title: 'B first child', status: 'blocked', blocked_reason: 'closed: user' })] });
  await waitFor(() => expect(requests.calls).toHaveLength(5));
  expect(a.init.signal?.aborted).toBe(false);
  expect(requests.calls[4].path).toBe('/api/goal-tasks/closed?project=A');
  await reply(requests, 4, { tasks: [task('b', { title: 'B fresh child', status: 'blocked', blocked_reason: 'closed: user' })] });
  if (state === 'pending') await reply(requests, 1, { tasks: [task('a', { title: 'A delayed child', status: 'done' })] });
  expect(requests.calls).toHaveLength(5);
  act(() => store.tables({ project: 'A', tables: ['events', 'quotas'] }));
  expect(requests.calls).toHaveLength(5);
  act(() => store.tables({ project: 'A', tables: ['task_inputs'] }));
  await waitFor(() => expect(requests.calls).toHaveLength(6));
  expect(requests.calls[5].path).toBe('/api/goal-tasks/closed?project=A');
  await reply(requests, 5, { tasks: [task('b', { title: 'B fresh child', status: 'blocked', blocked_reason: 'closed: user' })] });
  if (state === 'failed') {
    expect(screen.getByText(/A read failed/)).toBeTruthy();
    await toggleGoal('AL-9'); await toggleGoal('AL-9'); await waitFor(() => expect(requests.calls).toHaveLength(7));
    expect(requests.calls[6].path).toBe('/api/goal-tasks/done?project=A');
  } else expect(screen.getByRole('link', { name: state === 'pending' ? 'A delayed child' : 'A cached child' })).toBeTruthy();
});
it('counts finished statuses from summaries, loads only eligible heads for a filter, and keeps ended band boundaries during sort', async () => {
  const { requests } = await setup();
  await userEvent.click(screen.getByRole('button', { name: '상태 필터' }));
  const done = screen.getByRole('option', { name: '완료' }); expect(within(done).getByText('3')).toBeTruthy();
  const blocked = screen.getByRole('option', { name: '막힘' }); expect(within(blocked).getByText('1')).toBeTruthy();
  await userEvent.click(screen.getByRole('option', { name: '대기' })); await userEvent.keyboard('{Escape}');
  expect(requests.calls).toHaveLength(0); expect(screen.queryByRole('button', { name: /^끝난 Goal/ })).toBeNull();
  await userEvent.click(screen.getByRole('button', { name: /^상태 필터/ }));
  await userEvent.click(screen.getByRole('button', { name: '지우기' })); await userEvent.click(screen.getByRole('option', { name: '완료' })); await userEvent.keyboard('{Escape}');
  await waitFor(() => expect(requests.calls).toHaveLength(1)); expect(band().textContent).toContain('—');
  await reply(requests, 0, { error: 'filtered head failure' }, 500);
  await userEvent.click(band()); await userEvent.click(band());
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  await reply(requests, 1, { goals: finished }); expect(band().textContent).toContain('2개');
  await userEvent.click(band());
  await userEvent.click(within(table()).getByRole('button', { name: 'ID' }));
  expect([...table().querySelectorAll('.goal-board-title > a')].map(node => node.textContent)).toEqual(['Closed goal', 'Finished goal']);
  await userEvent.click(within(table()).getByRole('button', { name: 'ID' }));
  expect([...table().querySelectorAll('.goal-board-title > a')].map(node => node.textContent)).toEqual(['Finished goal', 'Closed goal']);
});
it('keeps untouched Goal defaults when another group folds and an open Goal finishes', async () => {
  const requests = new Requests(), view = fixture([task('live', { goal: 'done' })], { path: '/tasks?project=A&view=goals', fetch: requests.fetch });
  act(() => view.store.rows({ source: 'A', goals: [{ ...finished[0], status: 'open' },
    { id: 'other', seq: 5, title: 'Other', status: 'open', total: 0, done: 0 }] }));
  await screen.findByRole('grid', { name: 'Goal별' });
  await toggleGoal('AL-5');
  act(() => view.store.rows({ source: 'A', removed: { goals: [{ id: 'done' }] }, finished: { rev: 'finished', goals: 1, total: 2, done: 2 } }));
  await userEvent.click(band()); await reply(requests, 0, { goals: [finished[0]] });
  expect(within(table()).getByRole('button', { name: 'Alpha · AL-9' }).getAttribute('aria-expanded')).toBe('false');
  expect(requests.calls).toHaveLength(1);
});
it('does not read hidden views or documents and resumes unfinished Task reads with late responses excluded', async () => {
  const { requests, store } = await setup(); await userEvent.click(band()); await reply(requests, 0, { goals: finished });
  await toggleGoal('AL-2'); await waitFor(() => expect(requests.calls).toHaveLength(2));
  await userEvent.click(screen.getByRole('radio', { name: '상태별' })); expect(requests.calls[1].init.signal?.aborted).toBe(true);
  await reply(requests, 1, { tasks: [task('stale', { title: 'Hidden result' })] });
  act(() => { store.setVisible(false); store.rows({ source: 'A', finished: { rev: 'two', goals: 2, total: 4, done: 3 } }); });
  expect(requests.calls).toHaveLength(2);
  await userEvent.click(screen.getByRole('radio', { name: 'Goal별' })); expect(requests.calls).toHaveLength(2);
  act(() => store.setVisible(true)); await waitFor(() => expect(requests.calls).toHaveLength(4));
  expect(screen.queryByRole('link', { name: 'Hidden result' })).toBeNull();
  for (const call of requests.calls.slice(2)) await act(async () => call.reply(call.path.includes('project-board') ? { goals: finished } : { tasks: [task('visible', { title: 'Visible result' })] }));
  await screen.findByRole('link', { name: 'Visible result' });
});
it('keeps in-flight head reads running across rev bursts, retries failed closed Goal tasks on the next signal, and skips done Goal task signals', async () => {
  const { requests, store } = await setup();
  await userEvent.click(band()); await waitFor(() => expect(requests.calls).toHaveLength(1));
  act(() => {
    store.rows({ source: 'A', finished: { rev: 'two', goals: 2, total: 4, done: 3 } });
    store.rows({ source: 'A', finished: { rev: 'three', goals: 2, total: 4, done: 3 } });
  });
  expect(requests.calls).toHaveLength(1);
  expect(requests.calls[0].init.signal?.aborted).toBe(false);
  await reply(requests, 0, { goals: finished });
  expect(screen.getByRole('link', { name: 'Finished goal' })).toBeTruthy();
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(requests.calls[1].path).toBe('/api/project-board?finished=1&project=A');
  // Previous heads remain rendered while the coalesced follow-up head read runs.
  expect(screen.getByRole('link', { name: 'Finished goal' }).isConnected).toBe(true);
  await reply(requests, 1, { goals: finished });

  await toggleGoal('AL-9'); await waitFor(() => expect(requests.calls).toHaveLength(3));
  await reply(requests, 2, { status: 'done', tasks: [task('d', { title: 'Done child', status: 'done' })] });
  await toggleGoal('AL-2'); await waitFor(() => expect(requests.calls).toHaveLength(4));
  await reply(requests, 3, { error: 'closed read down' }, 500);
  await screen.findByText(/closed read down/);
  act(() => store.tables({ project: 'A', tables: ['usage'] }));
  expect(requests.calls).toHaveLength(4);
  act(() => store.tables({ project: 'A', tables: ['tasks'] }));
  await waitFor(() => expect(requests.calls).toHaveLength(5));
  expect(requests.calls[4].path).toBe('/api/goal-tasks/closed?project=A');
  await reply(requests, 4, { status: 'closed', tasks: [task('c', { title: 'Recovered closed child', status: 'blocked', blocked_reason: 'closed: user' })] });
  expect(await screen.findByRole('link', { name: 'Recovered closed child' })).toBeTruthy();
  expect(requests.calls.filter(call => call.path.includes('/goal-tasks/done'))).toHaveLength(1);
});
