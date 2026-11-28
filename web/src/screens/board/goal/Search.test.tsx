import { act, cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { Requests } from '../../../data/test-helpers';
import { fixture, language, task } from '../test-helpers';

beforeEach(() => language());
afterEach(cleanup);
async function go(path: string) {
  await act(async () => { history.pushState({}, '', path); window.dispatchEvent(new PopStateEvent('popstate')); });
}
it('uses server search membership and supplemental ended heads without finished or Task reads', async () => {
  const requests = new Requests(), view = fixture([task('unmatched')], { path: '/tasks?project=A&view=goals&q=spec', projects: [{ id: 'A', name: 'Alpha' }], fetch: requests.fetch });
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(requests.calls[0].path).toContain('project-search');
  expect(requests.calls[0].init.signal?.aborted).toBe(false);
  await act(async () => requests.calls[0].reply({ q: 'spec', matches: [task('match', { goal: 'ended', status: 'done', title: 'Spec match' })],
    goals: [{ id: 'ended', project: 'A', seq: 8, title: 'Search finished', status: 'done', total: 1, done: 1 }], projects: [], partial: false }));
  const table = await screen.findByRole('grid', { name: 'Goal별' });
  await userEvent.click(within(table).getByRole('button', { name: /^끝난 Goal/ }));
  await userEvent.click(within(table).getByRole('button', { name: 'Alpha · AL-8' }));
  expect(screen.getByRole('link', { name: 'Spec match' })).toBeTruthy();
  expect(screen.queryByRole('link', { name: 'Task unmatched' })).toBeNull(); expect(requests.calls).toHaveLength(1);
  act(() => view.store.rows({ source: 'A', tasks: [task('match', { goal: 'ended', status: 'done', title: 'Renamed match' })] }));
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(screen.getByRole('link', { name: 'Renamed match' })).toBeTruthy();
  await act(async () => requests.calls[1].reply({ q: 'spec', matches: [], goals: [], projects: [], partial: false }));
  await waitFor(() => expect(screen.getAllByRole('status').some(node => node.textContent?.includes('일치하는 Task가 없습니다.'))).toBe(true));
  expect(screen.queryByRole('link', { name: 'Renamed match' })).toBeNull();
});
it('keeps a filtered partial search unconfirmed rather than loading or confirmed empty', async () => {
  const requests = new Requests();
  fixture([], { path: '/tasks?project=A&view=goals&q=spec', projects: [{ id: 'A', name: 'Alpha' }], fetch: requests.fetch });
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  await act(async () => requests.calls[0].reply({ q: 'spec', matches: [task('match')],
    goals: [{ id: 'G-7', project: 'A', title: 'Partial goal', status: 'open', total: 1, done: 0 }],
    projects: [{ id: 'B', name: 'Beta', error: 'unavailable' }], partial: true }));
  const table = await screen.findByRole('grid', { name: 'Goal별' });
  await userEvent.click(within(table).getByRole('button', { name: '상태 필터' }));
  await userEvent.click(screen.getByRole('option', { name: '완료' })); await userEvent.keyboard('{Escape}');
  expect(within(table).getByText('일부 자료 미확인')).toBeTruthy();
  expect(within(table).queryByRole('status', { name: '불러오는 중' })).toBeNull();
  expect(within(table).queryByText('일치하는 Task가 없습니다.')).toBeNull();
  expect(requests.calls).toHaveLength(1);
});
it('resets transient status filter and order after project selection but preserves ordinary screen round trips', async () => {
  const view = fixture([task('a')], { path: '/tasks?project=A&view=goals' });
  act(() => view.store.rows({ source: 'A', goals: [{ id: 'G-7', title: 'Active goal', seq: 1, status: 'open', total: 1, done: 0 }] }));
  const table = await screen.findByRole('grid', { name: 'Goal별' });
  await userEvent.click(within(table).getByRole('button', { name: 'ID' }));
  await userEvent.click(screen.getByRole('button', { name: '상태 필터' }));
  await userEvent.click(screen.getByRole('option', { name: '대기' })); await userEvent.keyboard('{Escape}');
  await go('/settings'); await go('/tasks?project=A&view=goals');
  expect(screen.getByRole('grid', { name: 'Goal별' })).toBe(table);
  expect(screen.getByRole('button', { name: /상태 필터.*1개 선택/ })).toBeTruthy();
  expect(within(table).getByRole('columnheader', { name: /^ID/ }).getAttribute('aria-sort')).toBe('ascending');
  await go('/tasks?project=B&view=goals'); await go('/tasks?project=A&view=goals');
  expect(screen.getByRole('button', { name: '상태 필터' }).getAttribute('aria-pressed')).toBe('false');
  expect(within(table).getByRole('columnheader', { name: /^ID/ }).getAttribute('aria-sort')).toBe('none');
});
