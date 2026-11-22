import { act, cleanup, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { fixture, language, task } from '../test-helpers';
import type { BoardGoal, BoardTask } from '../model';

beforeEach(() => language());
afterEach(cleanup);
const heads: BoardGoal[] = [
  { id: 'later', project: 'A', seq: 20, title: 'Later Goal', status: 'open', total: 2, done: 1, priority: 2, waits_for: [{ goal: 'early', seq: 3, kind: 'dep' }] },
  { id: 'early', project: 'A', seq: 3, title: 'Early Goal', status: 'open', total: 1, done: 0 },
];
const rows = [task('second', { goal: 'later', seq: 2, title: 'Apple', status: 'ready' }),
  task('first', { goal: 'later', seq: 1, title: 'Zebra', status: 'done' }), task('early', { goal: 'early', seq: 3 })];
function setup(tasks = rows, goals = heads) {
  const view = fixture(tasks, { path: '/tasks?project=A&view=goals' });
  act(() => view.store.base({ sources: [{ project: 'A', after: 2, snapshot: { ...view.store.getSnapshot().sources.A, goals } }] }));
  return view;
}
const grid = () => screen.getByRole('grid', { name: 'Goal별' });
const taskNames = () => [...grid().querySelectorAll('[data-board-key] a')].map(node => node.textContent);
const goalNames = () => [...grid().querySelectorAll('.goal-board-title > a')].map(node => node.textContent);
async function sort(name: string) { await userEvent.click(within(grid()).getByRole('button', { name })); }
async function status(value: string) {
  await userEvent.click(screen.getByRole('button', { name: /^상태 필터/ }));
  await userEvent.click(screen.getByRole('option', { name: value }));
  await userEvent.keyboard('{Escape}');
}
describe('Goal board integration', () => {
  it('distinguishes unobserved sources from a confirmed empty board inside the table', async () => {
    const view = fixture([], { path: '/tasks?project=A&view=goals', seed: false });
    expect(screen.getByRole('status', { name: '불러오는 중' }).closest('table')).toBe(grid());
    expect(screen.queryByText('열린 Goal이 없습니다.')).toBeNull();
    act(() => view.store.base({ sources: [{ project: 'A', after: 1, snapshot: { tasks: [], goals: [], finished: { rev: 'empty', goals: 0 } } }] }));
    expect((await screen.findByText('열린 Goal이 없습니다.')).closest('table')).toBe(grid());
    expect(screen.queryByRole('status', { name: '불러오는 중' })).toBeNull();
  });
  it.each(['selected-failed', 'all-failed', 'partial-empty'] as const)('stops loading after project lookup finishes with %s', async kind => {
    const projects = [{ id: 'A', name: 'Alpha', error: 'unavailable' },
      { id: 'B', name: 'Beta', error: kind === 'partial-empty' ? '' : 'unavailable' }];
    const path = kind === 'selected-failed' ? '/tasks?project=A&view=goals' : '/tasks?view=goals';
    const view = fixture([], { path, projects, seed: false });
    act(() => view.store.base({ sources: [{ project: 'A', current: true, after: 1, snapshot: {} },
      ...kind === 'partial-empty' ? [{ project: 'B', after: 1, snapshot: { tasks: [], goals: [], finished: { rev: 'empty', goals: 0 } } }] : []] }));
    await screen.findByText(/Alpha: unavailable/);
    const body = within(grid());
    await waitFor(() => expect(body.queryByRole('status', { name: '불러오는 중' })).toBeNull());
    expect(body.getByText(kind === 'partial-empty' ? '일부 자료 미확인' : 'Goal 목록 미확인')).toBeTruthy();
    expect(body.queryByText('열린 Goal이 없습니다.')).toBeNull();
    expect(body.queryByText('일치하는 Task가 없습니다.')).toBeNull();
    expect(view.calls.some(call => call.path.includes('project-board') || call.path.includes('goal-tasks'))).toBe(false);
  });
  it('mounts the default slot with aligned heads, all open-Goal Tasks, source links, waits and priority', async () => {
    const view = setup();
    expect(await screen.findByRole('grid', { name: 'Goal별' })).toBeTruthy();
    expect(goalNames()).toEqual(['Later Goal', 'Early Goal']);
    expect(taskNames()).toEqual(['Zebra', 'Apple', 'Task early']);
    expect(screen.getByText('우선 1')).toBeTruthy(); expect(screen.getByText('선행 AL-3')).toBeTruthy();
    const title = screen.getByRole('link', { name: 'Later Goal' });
    expect(title.getAttribute('href')).toBe('/goal/later?project=A');
    const row = title.closest('tr')!;
    expect(row.children).toHaveLength(4); expect(within(row).getByText('전체 2 / 완료 1')).toBeTruthy();
    expect(view.calls.filter(call => call.path.includes('project-board') || call.path.includes('goal-tasks'))).toHaveLength(0);
  });
  it('sorts only Goal groups for ID in three states and only children for title and status', async () => {
    setup(); await screen.findByRole('grid', { name: 'Goal별' });
    await sort('ID'); expect(goalNames()).toEqual(['Early Goal', 'Later Goal']); expect(taskNames()).toEqual(['Task early', 'Zebra', 'Apple']);
    await sort('ID'); expect(goalNames()).toEqual(['Later Goal', 'Early Goal']); expect(taskNames()).toEqual(['Zebra', 'Apple', 'Task early']);
    await sort('ID'); expect(goalNames()).toEqual(['Later Goal', 'Early Goal']);
    expect(within(grid()).getByRole('columnheader', { name: /^ID/ }).getAttribute('aria-sort')).toBe('none');
    await sort('제목'); expect(taskNames()).toEqual(['Apple', 'Zebra', 'Task early']);
    await sort('상태'); expect(taskNames()).toEqual(['Apple', 'Zebra', 'Task early']);
    await sort('상태'); expect(taskNames()).toEqual(['Zebra', 'Apple', 'Task early']);
    expect(goalNames()).toEqual(['Later Goal', 'Early Goal']);
  });
  it('keeps fold, filter, sort and row identities through SSE, detail and view round trips', async () => {
    const view = setup(); await sort('ID');
    await userEvent.click(within(grid()).getByRole('button', { name: 'Alpha · AL-3' }));
    expect(within(grid()).getByRole('button', { name: 'Alpha · AL-3' }).getAttribute('aria-expanded')).toBe('false');
    const row = screen.getByRole('link', { name: 'Apple' }).closest('tr');
    await userEvent.click(screen.getByRole('link', { name: 'Apple' }));
    await userEvent.click(screen.getByRole('button', { name: /^(닫기|뒤로)$/ }));
    expect(row?.isConnected).toBe(false);
    await waitFor(() => expect(within(grid()).getByRole('link', { name: 'Apple' }).closest('tr')!.contains(document.activeElement)).toBe(true));
    expect(within(grid()).getByRole('button', { name: 'Alpha · AL-3' }).getAttribute('aria-expanded')).toBe('false');
    expect(taskNames()).toEqual(['Zebra', 'Apple']);
    await status('대기'); expect(taskNames()).toEqual(['Apple']);
    await userEvent.click(screen.getByRole('radio', { name: '상태별' }));
    await userEvent.click(screen.getByRole('radio', { name: 'Goal별' }));
    expect(taskNames()).toEqual(['Apple']);
    expect(within(grid()).getByRole('button', { name: 'Alpha · AL-3' }).getAttribute('aria-expanded')).toBe('false');
    const currentRow = screen.getByRole('link', { name: 'Apple' }).closest('tr')!;
    await userEvent.click(within(currentRow).getByRole('button', { name: 'T-2 · 더 보기' }));
    const menuItem = screen.getByRole('menuitem', { name: '상세' }); menuItem.focus();
    act(() => view.store.rows({ source: 'A', tasks: [{ ...rows[0], title: 'Updated apple' }] }));
    await screen.findByRole('link', { name: 'Updated apple' });
    expect(document.activeElement).toBe(menuItem); await userEvent.keyboard('{Escape}');
    expect(screen.getByRole('link', { name: 'Updated apple' }).closest('tr')).toBe(currentRow);
    expect(screen.getByRole('button', { name: /상태 필터.*1개 선택/ }).getAttribute('aria-pressed')).toBe('true');
    expect(goalNames()).toEqual(['Early Goal', 'Later Goal']);
  });
  it('keeps zero-count status options selectable, restores filter focus and clears only that column', async () => {
    setup();
    await status('닫힘'); expect(taskNames()).toEqual([]);
    expect(screen.getByText('일치하는 Task가 없습니다.')).toBeTruthy();
    const trigger = screen.getByRole('button', { name: /상태 필터.*1개 선택/ }); expect(document.activeElement).toBe(trigger);
    await userEvent.click(trigger);
    expect(screen.getByRole('option', { name: '닫힘' }).getAttribute('aria-selected')).toBe('true');
    await userEvent.click(screen.getByRole('button', { name: '지우기' })); await userEvent.keyboard('{Escape}');
    expect(taskNames()).toEqual(['Zebra', 'Apple', 'Task early']);
    expect(document.activeElement).toBe(screen.getByRole('button', { name: '상태 필터' }));
  });
  it('isolates identical Goal and Task ids by project and sorts within project bands', async () => {
    const beta: BoardTask[] = [task('first', { project: 'B', goal: 'later', title: 'Beta task' })];
    const view = fixture(rows, { path: '/tasks?view=goals', beta });
    act(() => { view.store.rows({ source: 'A', goals: heads }); view.store.rows({ source: 'B', goals: [{ ...heads[0], project: 'B', title: 'Beta goal' }] }); });
    await userEvent.click(screen.getByRole('button', { name: '프로젝트로 묶기' }));
    await sort('ID'); expect(goalNames()).toEqual(['Early Goal', 'Later Goal', 'Beta goal']);
    await sort('ID'); expect(goalNames()).toEqual(['Later Goal', 'Early Goal', 'Beta goal']);
    await userEvent.click(within(grid()).getByRole('button', { name: 'Alpha 2' }));
    expect(taskNames()).toEqual(['Beta task']);
    expect(JSON.parse(localStorage.getItem('boardProjectFolds')!)).toEqual(['A']);
    expect(screen.getByRole('link', { name: 'Beta goal' }).getAttribute('href')).toBe('/goal/later?project=B');
  });
});
