import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { defaultTasks, fixture, language, task } from './test-helpers';

beforeEach(() => language());
const grid = () => screen.getByRole('grid', { name: 'Task 보드' });
const taskRows = () => within(grid()).getAllByRole('row').filter(row => row.querySelector('[data-board-key]'));
const ids = () => taskRows().map(row => JSON.parse(row.querySelector('[data-board-key]')!.getAttribute('data-board-key')!)[2]);

it('renders live display-state groups, Goal links and hints, excluding completed and closed predecessors without board GETs', async () => {
  const f = fixture(); await screen.findByRole('grid');
  expect(ids()).toEqual(['active', 'paused', 'blocked', 'ready', 'pending']);
  expect(within(grid()).getAllByRole('columnheader').map(head => head.textContent)).toEqual(expect.arrayContaining([
    expect.stringContaining('Goal'), expect.stringContaining('Task'), expect.stringContaining('진행'), expect.stringContaining('동작'),
  ]));
  expect(screen.getByText('선행 대기: T-4', { exact: false })).toBeTruthy();
  expect(screen.getByText('choose branch')).toBeTruthy(); expect(screen.queryByText('second line')).toBeNull();
  expect(within(taskRows()[0]).getByRole('link', { name: /AL-7/ }).getAttribute('href')).toBe('/goal/g?project=A');
  expect(f.calls.some(call => call.path.includes('project-board') || call.path.includes('project-search'))).toBe(false);
  act(() => f.store.rows({ source: 'A', tasks: [{ ...defaultTasks()[0], status: 'running', execution: { selected: true } }] }));
  await waitFor(() => expect(ids()).toEqual(['paused', 'blocked', 'active', 'ready', 'pending']));
});
it('sorts within state groups and cycles Task seq order back to default Goal order', async () => {
  const user = userEvent.setup(); fixture([...defaultTasks(), task('peer', { goal: 'peer', seq: 99, goal_seq: 1 })]);
  await screen.findByRole('grid'); expect(ids().slice(-3)).toEqual(['peer', 'ready', 'pending']);
  const sort = within(grid()).getByRole('button', { name: 'Task' });
  await user.click(sort); expect(ids().slice(-3)).toEqual(['ready', 'pending', 'peer']);
  await user.click(sort); expect(ids().slice(-3)).toEqual(['peer', 'pending', 'ready']);
  await user.click(sort); expect(ids().slice(-3)).toEqual(['peer', 'ready', 'pending']);
});
it.each([false, true])('keeps a single global filter/input/zero-count selection through cross-project filtering and total rows removal (grouped: %s)', async grouped => {
  const user = userEvent.setup(); const a = task('a', { goal_title: 'Alpha Goal', goal_seq: 7 });
  const b = task('b', { project: 'B', goal_title: 'Beta Goal', goal_seq: 9 });
  const f = fixture([a], { path: '/tasks', beta: [b] }); const table = await screen.findByRole('grid');
  if (grouped) await user.click(screen.getByRole('button', { name: '프로젝트로 묶기' }));
  const trigger = screen.getByRole('button', { name: 'Goal 필터' }); await user.click(trigger);
  const input = screen.getByRole('combobox', { name: 'Goal 필터 값 찾기' });
  await user.type(input, 'Beta'); await user.keyboard('{ArrowDown}{Enter}');
  await waitFor(() => expect(ids()).toEqual(['b']));
  expect(screen.getByRole('grid')).toBe(table); expect(screen.getByRole('combobox')).toBe(input);
  expect(document.activeElement).toBe(input);
  act(() => f.store.rows({ source: 'A', removed: { tasks: [{ goal: 'g', id: 'a' }] } }));
  act(() => f.store.rows({ source: 'B', removed: { tasks: [{ goal: 'g', id: 'b' }] } }));
  await waitFor(() => expect(screen.getByRole('option', { name: 'BE-9 | Beta Goal', selected: true }).querySelector('small')?.textContent).toBe('0'));
  expect(screen.getByRole('grid')).toBe(table); expect(screen.getByRole('combobox')).toBe(input);
  expect((input as HTMLInputElement).value).toBe('Beta'); expect(document.activeElement).toBe(input);
  expect(ids()).toEqual([]); await user.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(trigger));
  expect(screen.getByText('일치하는 Task가 없습니다.')).toBeTruthy();
  await user.click(trigger); expect(screen.getByRole('option', { selected: true }).textContent).toContain('Beta Goal');
  await user.click(screen.getByRole('button', { name: '지우기' }));
  expect(screen.getByRole('button', { name: 'Goal 필터' }).getAttribute('aria-pressed')).toBe('false');
});
it('retains an open unselected filter when its last source row completes', async () => {
  const user = userEvent.setup(); const a = task('a', { goal_title: 'Alpha Goal' }), b = task('b', { project: 'B', goal_title: 'Beta Goal' });
  const f = fixture([a], { path: '/tasks', beta: [b] }); await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: '프로젝트로 묶기' }));
  await user.click(screen.getByRole('button', { name: 'Goal 필터' })); const input = screen.getByRole('combobox');
  await user.type(input, 'Alpha');
  act(() => f.store.rows({ source: 'A', tasks: [{ ...a, status: 'done' }] }));
  await waitFor(() => expect(ids()).toEqual(['b'])); expect(document.activeElement).toBe(input);
  await user.clear(input); await user.type(input, 'Beta'); await user.keyboard('{ArrowDown}{Enter}');
  expect(ids()).toEqual(['b']); expect(screen.getByRole('combobox')).toBe(input);
});
it('toggles running chips only within running groups and retains them across views', async () => {
  const user = userEvent.setup(); fixture(undefined, { slots: { view: () => <p>Goal view</p> } }); await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: '일시정지 1' })); expect(ids()).toEqual(['paused', 'blocked', 'ready', 'pending']);
  await user.click(screen.getByRole('button', { name: '실행 중 2' })); expect(ids()).toEqual(['blocked', 'ready', 'pending']);
  await user.click(screen.getByRole('radio', { name: 'Goal별' })); expect(screen.getByText('Goal view')).toBeTruthy();
  await user.click(screen.getByRole('radio', { name: '상태별' })); expect(ids()).toEqual(['blocked', 'ready', 'pending']);
});
it('retains a menu, all DOM rows, selection and scroll across a 200-row merge', async () => {
  const tasks = Array.from({ length: 200 }, (_, seq) => task('t' + seq, { seq: seq + 1, execution: {}, goal_seq: 7 }));
  const f = fixture(tasks, { screenOnly: true }), user = userEvent.setup();
  const table = await screen.findByRole('grid');
  const currentRows = () => [...table.querySelectorAll('[data-board-key]')].map(cell => cell.closest('tr')!);
  const rows = currentRows(); expect(rows).toHaveLength(200);
  const row = rows[30], trigger = within(row).getByRole('button', { name: /더 보기/ });
  const scroller = table.closest('.table-scroll')!; scroller.scrollLeft = 111;
  await user.click(trigger); const option = screen.getByRole('menuitem', { name: '상세' });
  await act(async () => option.focus()); expect(document.activeElement).toBe(option);
  await act(async () => f.store.rows({ source: 'A', tasks: [{ ...tasks[199], title: 'Changed last Task' }] }));
  expect(within(rows[199]).getByRole('link', { name: 'Changed last Task' })).toBeTruthy();
  expect(currentRows()).toEqual(rows); expect(document.activeElement).toBe(option); expect(scroller.scrollLeft).toBe(111);
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(trigger));
});
it.each([false, true])('keeps readable source rows and names unreadable projects instead of claiming complete zero (empty: %s)', async empty => {
  fixture(empty ? [] : undefined, { path: '/tasks', projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta', error: 'not found' }] });
  await screen.findByText('일부 프로젝트 조회 불가: Beta: not found'); expect(ids()).toHaveLength(empty ? 0 : 5);
  expect(screen.queryByText('Task가 없습니다.')).toBeNull(); expect(screen.queryByRole('status', { name: '불러오는 중' })).toBeNull();
});
it('waits for the first base without claiming zero, then shows a confirmed empty observation without replacing its table', async () => {
  const f = fixture([], { seed: false });
  const table = await screen.findByRole('grid'); expect(screen.getByRole('status', { name: '불러오는 중' })).toBeTruthy();
  expect(screen.queryByText('Task가 없습니다.')).toBeNull();
  await act(async () => f.seed()); await screen.findByText('Task가 없습니다.');
  expect(screen.queryByRole('status', { name: '불러오는 중' })).toBeNull(); expect(screen.getByRole('grid')).toBe(table);
});
it.each(['same', 'next', 'empty', 'outside'] as const)('hands focus from a disappearing chip to %s without overriding another owner', async destination => {
  const f = fixture(), user = userEvent.setup(); await screen.findByRole('grid');
  const chip = screen.getByRole('button', { name: '실행 중 1' });
  await user.click(chip); await user.click(chip); expect(document.activeElement).toBe(chip);
  const outside = screen.getByRole('searchbox', { name: '검색' });
  if (destination === 'outside') await user.click(outside);
  await act(async () => {
    if (destination === 'empty') f.store.rows({ source: 'A', removed: { tasks: defaultTasks() } });
    else if (destination === 'next') f.store.rows({ source: 'A', removed: { tasks: defaultTasks().slice(0, 2) } });
    else f.store.rows({ source: 'A', tasks: [{ ...defaultTasks()[1], status: 'ready', execution: {} }] });
  });
  await waitFor(() => {
    if (destination === 'outside') expect(document.activeElement).toBe(outside);
    else if (destination === 'empty') expect(document.activeElement).toBe(grid().closest('.table-scroll'));
    else expect(screen.getByRole('button', { name: destination === 'same' ? '실행 중 1' : '막힘 1' }).closest('tr')?.contains(document.activeElement)).toBe(true);
  });
  expect(document.activeElement).not.toBe(document.body);
});
it('persists project folds but keeps state folds through project hide/show and SSE without persisting them', async () => {
  const f = fixture(undefined, { path: '/tasks' }), user = userEvent.setup(); await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: '프로젝트로 묶기' }));
  const table = grid(); await user.click(screen.getByRole('button', { name: '막힘 1' }));
  const project = screen.getByRole('button', { name: /Alpha 5/ }); await user.click(project);
  expect(ids()).toEqual([]); expect(localStorage.getItem('boardProjectFolds')).toBe('["A"]'); expect(grid()).toBe(table);
  act(() => f.store.rows({ source: 'A', tasks: [{ ...defaultTasks()[3], title: 'Updated', execution: {} }] }));
  await user.click(project); expect(screen.getByRole('button', { name: '막힘 1' }).getAttribute('aria-expanded')).toBe('false');
  expect(ids()).toEqual(['active', 'paused', 'ready', 'pending']); expect(localStorage.getItem('boardProjectFolds')).toBe('[]');
});
it('uses the selected platform language for progress and action labels', async () => {
  language('en'); fixture(); await screen.findByRole('grid', { name: 'Task board' });
  expect(screen.getAllByText('Waiting to start').length).toBeGreaterThan(0);
  expect(screen.getByRole('button', { name: /Task ready.*Start$/ })).toBeTruthy();
});
it('keeps registry names authoritative across unrelated SSE rows for project bands, row and action names', async () => {
  const a = task('one', { project_name: 'Stale row', execution: {} }), f = fixture([a], { path: '/tasks' });
  const user = userEvent.setup(); await screen.findByRole('grid'); await user.click(screen.getByRole('button', { name: '프로젝트로 묶기' }));
  await act(async () => f.setProjects([{ id: 'A', name: 'New name' }, { id: 'B', name: 'Beta' }]));
  await screen.findByRole('button', { name: /New name 1/ });
  expect(screen.getByRole('button', { name: /New name.*Task one.*시작$/ })).toBeTruthy();
  act(() => f.store.rows({ source: 'A', tasks: [{ ...a, title: 'Updated' }] }));
  expect(screen.getByRole('button', { name: /New name 1/ })).toBeTruthy();
  const updated = screen.getByRole('link', { name: 'Updated' }).closest('tr')!;
  expect(within(updated).getByRole('link', { name: /New name/ })).toBeTruthy();
  expect(screen.queryByRole('button', { name: /Stale row/ })).toBeNull();
});
