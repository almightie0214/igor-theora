import { Profiler } from 'react';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { useAddress } from '../../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { HeaderToolsProvider } from '../../header/HeaderTools';
import { ExecutionProvider } from '../detail/ExecutionControls';
import { BoardScreen } from './BoardScreen';
import { defaultTasks, fixture, language, task } from './test-helpers';
import { deferred } from '../../data/test-helpers';

beforeEach(() => language());
const grid = () => screen.getByRole('grid', { name: 'Task 보드' });
const taskRows = () => within(grid()).getAllByRole('row').filter(row => row.querySelector('[data-board-key]'));
const ids = () => taskRows().map(row => JSON.parse(row.querySelector('[data-board-key]')!.getAttribute('data-board-key')!)[2]);

it('renders live display-state groups, Goal links and hints, excluding completed and closed predecessors without board GETs', async () => {
  const f = fixture(); await screen.findByRole('grid');
  expect(ids()).toEqual(['T-1', 'T-2', 'T-3', 'T-4', 'T-5']);
  expect(within(grid()).getAllByRole('columnheader').map(head => head.textContent)).toEqual(expect.arrayContaining([
    expect.stringContaining('Goal'), expect.stringContaining('Task'), expect.stringContaining('진행'), expect.stringContaining('동작'),
  ]));
  expect(screen.getByText('선행 대기: T-4', { exact: false })).toBeTruthy();
  expect(screen.getByText('choose branch')).toBeTruthy(); expect(screen.queryByText('second line')).toBeNull();
  const goalLink = within(taskRows()[0]).getByRole('link', { name: 'Alpha · AL-7 · Column Goal' });
  expect(goalLink.getAttribute('href')).toBe('/goal/G-7?project=A');
  expect(goalLink.querySelector('[title]')?.getAttribute('title')).toBe('Alpha');
  expect(taskRows()[0].textContent).not.toContain('Alpha');
  expect(f.calls.some(call => call.path.includes('project-board') || call.path.includes('project-search'))).toBe(false);
  act(() => f.store.rows({ source: 'A', tasks: [{ ...defaultTasks()[0], status: 'running', execution: { selected: true } }] }));
  await waitFor(() => expect(ids()).toEqual(['T-2', 'T-3', 'T-1', 'T-4', 'T-5']));
});
it('sorts within state groups and cycles Task seq order back to default Goal order', async () => {
  const user = userEvent.setup(); fixture([...defaultTasks(), task('peer', { goal: 'peer', seq: 99, goal_seq: 1 })]);
  await screen.findByRole('grid'); expect(ids().slice(-3)).toEqual(['peer', 'T-4', 'T-5']);
  const sort = within(grid()).getByRole('button', { name: 'Task' });
  await user.click(sort); expect(ids().slice(-3)).toEqual(['T-4', 'T-5', 'peer']);
  await user.click(sort); expect(ids().slice(-3)).toEqual(['peer', 'T-5', 'T-4']);
  await user.click(sort); expect(ids().slice(-3)).toEqual(['peer', 'T-4', 'T-5']);
});
it.each([false, true])('keeps a single global filter/input/zero-count selection through cross-project filtering and total rows removal (grouped: %s)', async grouped => {
  const user = userEvent.setup(); const a = task('a', { goal_title: 'Alpha Goal', goal_seq: 7 });
  const b = task('b', { project: 'B', goal_title: 'Beta Goal', goal_seq: 9 });
  const f = fixture([a], { path: '/tasks', beta: [b] }); const table = await screen.findByRole('grid');
  if (grouped) await user.click(screen.getByRole('button', { name: '프로젝트별' }));
  const trigger = screen.getByRole('button', { name: 'Goal 필터' }); await user.click(trigger);
  const input = screen.getByRole('combobox', { name: 'Goal 필터 값 찾기' });
  await user.type(input, 'Beta'); await user.keyboard('{ArrowDown}{Enter}');
  await waitFor(() => expect(ids()).toEqual(['b']));
  expect(screen.getByRole('grid')).toBe(table); expect(screen.getByRole('combobox')).toBe(input);
  expect(document.activeElement).toBe(input);
  act(() => f.store.rows({ source: 'A', removed: { tasks: [{ goal: 'G-7', id: 'a' }] } }));
  act(() => f.store.rows({ source: 'B', removed: { tasks: [{ goal: 'G-7', id: 'b' }] } }));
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
  await user.click(screen.getByRole('button', { name: '프로젝트별' }));
  await user.click(screen.getByRole('button', { name: 'Goal 필터' })); const input = screen.getByRole('combobox');
  await user.type(input, 'Alpha');
  act(() => f.store.rows({ source: 'A', tasks: [{ ...a, status: 'done' }] }));
  await waitFor(() => expect(ids()).toEqual(['b'])); expect(document.activeElement).toBe(input);
  await user.clear(input); await user.type(input, 'Beta'); await user.keyboard('{ArrowDown}{Enter}');
  expect(ids()).toEqual(['b']); expect(screen.getByRole('combobox')).toBe(input);
});
it('toggles running chips only within running groups and retains them across views', async () => {
  const user = userEvent.setup(); fixture(); await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: '일시정지 1' })); expect(ids()).toEqual(['T-2', 'T-3', 'T-4', 'T-5']);
  await user.click(screen.getByRole('button', { name: '실행 중 2' })); expect(ids()).toEqual(['T-3', 'T-4', 'T-5']);
  await user.click(screen.getByRole('radio', { name: 'Goal별' })); await screen.findByRole('grid', { name: 'Goal별' });
  await user.click(screen.getByRole('radio', { name: '상태별' })); await screen.findByRole('grid', { name: 'Task 보드' });
  expect(ids()).toEqual(['T-3', 'T-4', 'T-5']);
});
it('retains a menu, all DOM rows, selection and scroll across a 200-row merge', async () => {
  const started = performance.now();
  const mark = (stage: string, phase: 'start' | 'done') => console.info('BOARD_MERGE_STAGE', { stage, phase, elapsedMs: performance.now() - started });
  mark('fixture', 'start');
  const tasks = Array.from({ length: 200 }, (_, seq) => task('t' + seq, { seq: seq + 1, execution: {}, goal_seq: 7 }));
  const f = fixture(tasks, { screenOnly: true }), user = userEvent.setup();
  mark('fixture', 'done'); mark('grid', 'start');
  const table = await screen.findByRole('grid');
  mark('grid', 'done'); mark('rows', 'start');
  const currentRows = () => [...table.querySelectorAll('[data-board-key]')].map(cell => cell.closest('tr')!);
  const rows = currentRows(); expect(rows).toHaveLength(200);
  const row = rows[30], trigger = within(row).getByRole('button', { name: /더 보기/ });
  const scroller = table.closest('.table-scroll')!; scroller.scrollLeft = 111;
  mark('rows', 'done'); mark('menu', 'start');
  await user.click(trigger); const option = screen.getByRole('menuitem', { name: '상세' });
  mark('menu', 'done'); mark('focus', 'start');
  await act(async () => option.focus()); expect(document.activeElement).toBe(option);
  mark('focus', 'done'); mark('merge', 'start');
  await act(async () => f.store.rows({ source: 'A', tasks: [{ ...tasks[199], title: 'Changed last Task' }] }));
  mark('merge', 'done'); mark('assertions', 'start');
  expect(within(rows[199]).getByRole('link', { name: 'Changed last Task' })).toBeTruthy();
  expect(currentRows()).toEqual(rows); expect(document.activeElement).toBe(option); expect(scroller.scrollLeft).toBe(111);
  mark('assertions', 'done'); mark('escape', 'start');
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(trigger));
  mark('escape', 'done');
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
  await act(async () => f.store.base({ sources: [{ project: 'A', current: true, after: 1, snapshot: { project: { id: 'A', name: 'Alpha' } } }] }));
  expect(screen.queryByText('Task가 없습니다.')).toBeNull(); expect(screen.getByRole('status', { name: '불러오는 중' })).toBeTruthy();
  await act(async () => f.seed()); await screen.findByText('Task가 없습니다.');
  expect(screen.queryByRole('status', { name: '불러오는 중' })).toBeNull(); expect(screen.getByRole('grid')).toBe(table);
});
it('waits for the whole source registry and then each source base while preserving its table and open filter', async () => {
  const registry = deferred<Response>(), user = userEvent.setup(); let initial = true;
  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  const b = task('foreign', { project: 'B', goal_title: 'Beta Goal' });
  const f = fixture([], { path: '/tasks?view=status', seed: false, sources: ['A'], beta: [b], registryRead: () => {
    if (initial) { initial = false; return registry.promise; }
    return new Response(JSON.stringify({ projects }));
  } });
  const table = await screen.findByRole('grid');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1));
  await user.click(screen.getByRole('button', { name: 'Goal 필터' })); const input = screen.getByRole('combobox');
  await user.type(input, 'Beta');
  await act(async () => f.seed(['A']));
  expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1);
  expect(screen.queryByText('Task가 없습니다.')).toBeNull(); expect(screen.getByRole('status', { name: '불러오는 중' })).toBeTruthy();
  await act(async () => { registry.resolve(new Response(JSON.stringify({ projects }))); });
  expect(screen.queryByText('Task가 없습니다.')).toBeNull(); expect(screen.getByRole('status', { name: '불러오는 중' })).toBeTruthy();
  await act(async () => f.seed(['B'])); await screen.findByRole('link', { name: 'Task foreign' });
  expect(screen.getByRole('grid')).toBe(table); expect(screen.getByRole('combobox')).toBe(input);
  expect((input as HTMLInputElement).value).toBe('Beta'); expect(document.activeElement).toBe(input);
  expect(screen.queryByRole('status', { name: '불러오는 중' })).toBeNull(); expect(ids()).toEqual(['foreign']);
  expect(screen.queryByRole('alert')).toBeNull();
});
it.each(['failed', 'partial'] as const)('does not confirm whole-board zero on a %s registry read and recovers without replacing its open filter', async mode => {
  const first = deferred<Response>(), recovery = deferred<Response>(); let reply = first.promise;
  const user = userEvent.setup(), b = task('foreign', { project: 'B', goal_title: 'Beta Goal' });
  const f = fixture([], { path: '/tasks?view=status', sources: ['A'], beta: [b], registryRead: () => reply });
  const table = await screen.findByRole('grid'); await user.click(screen.getByRole('button', { name: 'Goal 필터' }));
  const input = screen.getByRole('combobox'); await user.type(input, 'Beta');
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1));
  expect(screen.queryByText('Task가 없습니다.')).toBeNull();
  await act(async () => { first.resolve(new Response(JSON.stringify(mode === 'failed' ? { error: 'registry offline' }
    : { projects: [{ id: 'A', name: 'Alpha' }], partial: true, registry_error: 'registry offline' }), { status: mode === 'failed' ? 500 : 200 })); });
  await within(table.closest('.board-content') as HTMLElement).findByText(/registry offline/);
  expect(screen.queryByText('Task가 없습니다.')).toBeNull(); expect(screen.queryByRole('status', { name: '불러오는 중' })).toBeNull();
  reply = recovery.promise; act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(2));
  expect(screen.getByRole('status', { name: '불러오는 중' })).toBeTruthy();
  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  await act(async () => { recovery.resolve(new Response(JSON.stringify({ projects }))); });
  expect(screen.queryByText('Task가 없습니다.')).toBeNull();
  reply = Promise.resolve(new Response(JSON.stringify({ projects })));
  await act(async () => f.seed(['B'])); await screen.findByRole('link', { name: 'Task foreign' });
  expect(screen.getByRole('grid')).toBe(table); expect(screen.getByRole('combobox')).toBe(input); expect(document.activeElement).toBe(input);
  expect(screen.queryByText(/registry offline/)).toBeNull();
  act(() => f.store.rows({ source: 'B', removed: { tasks: [{ goal: 'G-7', id: 'foreign' }] } }));
  await screen.findByText('Task가 없습니다.'); expect(screen.getByRole('combobox')).toBe(input);
});
it.each(['failed', 'partial'] as const)('keeps readable rows and selected zero-count values during a %s registry refresh and complete recovery', async mode => {
  const broken = deferred<Response>(), restored = deferred<Response>();
  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  let reply = Promise.resolve(new Response(JSON.stringify({ projects })));
  const a = task('kept', { goal_title: 'Alpha Goal' }), user = userEvent.setup();
  const f = fixture([a], { path: '/tasks?view=status', registryRead: () => reply });
  const table = await screen.findByRole('grid'); await user.click(screen.getByRole('button', { name: 'Goal 필터' }));
  const input = screen.getByRole('combobox'); await user.type(input, 'Alpha'); await user.keyboard('{ArrowDown}{Enter}');
  const row = screen.getByRole('link', { name: 'Task kept' }).closest('tr');
  reply = broken.promise; act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(2));
  expect(screen.getByRole('link', { name: 'Task kept' }).closest('tr')).toBe(row);
  await act(async () => { broken.resolve(new Response(JSON.stringify(mode === 'failed' ? { error: 'registry offline' }
    : { projects, partial: true, registry_error: 'registry offline' }), { status: mode === 'failed' ? 500 : 200 })); });
  await within(table.closest('.board-content') as HTMLElement).findByText(/registry offline/);
  expect(screen.getByRole('link', { name: 'Task kept' }).closest('tr')).toBe(row);
  act(() => f.store.rows({ source: 'A', removed: { tasks: [{ goal: 'G-7', id: 'kept' }] } }));
  const option = () => screen.getByRole('option', { name: 'Alpha Goal', selected: true });
  expect(option().querySelector('small')?.textContent).toBe('0'); expect(screen.queryByText('일치하는 Task가 없습니다.')).toBeNull();
  reply = restored.promise; act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(3));
  expect(option().querySelector('small')?.textContent).toBe('0');
  await act(async () => { restored.resolve(new Response(JSON.stringify({ projects }))); });
  await screen.findByText('일치하는 Task가 없습니다.');
  expect(screen.getByRole('grid')).toBe(table); expect(screen.getByRole('combobox')).toBe(input);
  expect((input as HTMLInputElement).value).toBe('Alpha'); expect(document.activeElement).toBe(input);
  expect(option().querySelector('small')?.textContent).toBe('0'); expect(screen.queryByText(/registry offline/)).toBeNull();
});
it.each(['A', 'B'].flatMap(project => [[], null, [task('observed', { project, goal_title: 'Observed Goal' })]]
  .map(rows => ({ project, rows }))))('shows explicit source $project base $rows independently of a pending or failed registry', async ({ project, rows }) => {
  const registry = deferred<Response>(), unreadable = deferred<Response>(); let reply = registry.promise;
  const user = userEvent.setup();
  const f = fixture(project === 'A' ? rows : [], { path: `/tasks?project=${project}&view=status`,
    sources: ['A', 'B'], beta: project === 'B' ? rows : [], registryRead: () => reply });
  const table = await screen.findByRole('grid');
  const observed = () => {
    expect(ids()).toEqual(rows?.length ? ['observed'] : []);
    expect(Boolean(screen.queryByText('Task가 없습니다.'))).toBe(!rows?.length);
    expect(screen.queryByRole('status', { name: '불러오는 중' })).toBeNull();
  };
  observed();
  await user.click(screen.getByRole('button', { name: 'Goal 필터' })); const input = screen.getByRole('combobox');
  await user.type(input, 'Observed');
  const row = rows?.length ? screen.getByRole('link', { name: 'Task observed' }).closest('tr') : null;
  expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1);
  await act(async () => { registry.resolve(new Response(JSON.stringify({ error: 'registry offline' }), { status: 500 })); });
  await screen.findByRole('alert'); observed();
  expect(screen.getByRole('grid')).toBe(table); expect(screen.getByRole('combobox')).toBe(input); expect(document.activeElement).toBe(input);
  expect((input as HTMLInputElement).value).toBe('Observed');
  if (row) expect(screen.getByRole('link', { name: 'Task observed' }).closest('tr')).toBe(row);
  reply = unreadable.promise; act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(2));
  observed();
  await act(async () => { unreadable.resolve(new Response(JSON.stringify({ projects: [{ id: project, name: 'Registered name', error: 'source unreadable' }], partial: true }))); });
  await within(table.closest('.board-content') as HTMLElement).findByText(/Registered name: source unreadable/);
  expect(screen.queryByText('Task가 없습니다.')).toBeNull(); expect(screen.queryByRole('status', { name: '불러오는 중' })).toBeNull();
  expect(screen.getByRole('grid')).toBe(table); expect(screen.getByRole('combobox')).toBe(input);
  expect(document.activeElement).toBe(input);
  if (row) {
    expect(screen.getByRole('link', { name: 'Task observed' }).closest('tr')).toBe(row);
    expect(within(row).getByRole('link', { name: /Registered name/ })).toBeTruthy();
  }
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
  await user.click(screen.getByRole('button', { name: '프로젝트별' }));
  const table = grid(); await user.click(screen.getByRole('button', { name: '막힘 1' }));
  const project = screen.getByRole('button', { name: /Alpha 5/ }); await user.click(project);
  expect(ids()).toEqual([]); expect(localStorage.getItem('boardProjectFolds')).toBe('["A"]'); expect(grid()).toBe(table);
  act(() => f.store.rows({ source: 'A', tasks: [{ ...defaultTasks()[3], title: 'Updated', execution: {} }] }));
  await user.click(project); expect(screen.getByRole('button', { name: '막힘 1' }).getAttribute('aria-expanded')).toBe('false');
  expect(ids()).toEqual(['T-1', 'T-2', 'T-4', 'T-5']); expect(localStorage.getItem('boardProjectFolds')).toBe('[]');
});
it('uses the selected platform language for progress and action labels', async () => {
  language('en'); fixture(); await screen.findByRole('grid', { name: 'Task board' });
  expect(screen.getAllByText('Waiting to start').length).toBeGreaterThan(0);
  expect(screen.getByRole('button', { name: /Task ready.*Start$/ })).toBeTruthy();
});
it('keeps registry names authoritative across unrelated SSE rows for project bands, row and action names', async () => {
  const a = task('one', { project_name: 'Stale row', execution: {} }), f = fixture([a], { path: '/tasks' });
  const user = userEvent.setup(); await screen.findByRole('grid'); await user.click(screen.getByRole('button', { name: '프로젝트별' }));
  await act(async () => f.setProjects([{ id: 'A', name: 'New name' }, { id: 'B', name: 'Beta' }]));
  await screen.findByRole('button', { name: /New name 1/ });
  expect(screen.getByRole('button', { name: /New name.*Task one.*시작$/ })).toBeTruthy();
  act(() => f.store.rows({ source: 'A', tasks: [{ ...a, title: 'Updated' }] }));
  expect(screen.getByRole('button', { name: /New name 1/ })).toBeTruthy();
  const updated = screen.getByRole('link', { name: 'Updated' }).closest('tr')!;
  expect(within(updated).getByRole('link', { name: /New name/ })).toBeTruthy();
  expect(screen.queryByRole('button', { name: /Stale row/ })).toBeNull();
});
it('announces the latest Task title when selecting a row updated in place by SSE', async () => {
  const first = task('first', { seq: 1, title: 'Original title', execution: {} });
  const second = task('second', { seq: 2, title: 'Second title', execution: {} });
  const f = fixture([first, second], { path: '/tasks' }), user = userEvent.setup();
  await screen.findByRole('grid');
  const before = taskRows();
  expect(before).toHaveLength(2);
  act(() => f.store.rows({ source: 'A', tasks: [{ ...first, title: 'Renamed SSE title' }] }));
  expect(within(before[0]).getByRole('link', { name: 'Renamed SSE title' })).toBeTruthy();
  expect(taskRows()).toEqual(before);

  await user.click(screen.getByRole('button', { name: 'Task 선택' }));
  await act(async () => { before[0].focus(); });
  await user.keyboard(' ');
  const announcements = () => [...document.querySelectorAll('[aria-live]')].map(node => node.textContent || '').join('\n');
  await waitFor(() => expect(announcements()).toContain('Renamed SSE title'));
  expect(announcements()).not.toContain('Original title');
});
it.each(['status', 'goals'] as const)('skips BoardScreen commits on tables notices and other-source rows in %s view while preserving sibling DOM rows on own updates', async view => {
  window.innerWidth = 1440; localStorage.clear();
  history.replaceState({}, '', `/tasks?project=A&view=${view}`);
  const first = task('first', { seq: 1, title: 'First A', goal_seq: 7, goal_title: 'Alpha Goal', execution: {} });
  const second = task('second', { seq: 2, title: 'Second A', goal_seq: 7, goal_title: 'Alpha Goal', execution: {} });
  const other = task('other', { project: 'B', seq: 1, title: 'Other B', goal_seq: 9, goal_title: 'Beta Goal', execution: {} });
  const store = new ConsoleStore(new ApiClient(async () => Response.json({})));
  store.setVisible(true);
  store.base({ sources: [
    { project: 'A', current: true, after: 1, snapshot: {
      project: { id: 'A', name: 'Alpha', prefix: 'AL' }, tasks: [first, second],
      goals: [{ id: 'G-7', seq: 7, title: 'Alpha Goal', status: 'open', total: 2, done: 0 }],
      execution: { generation: 10, available: true },
    } },
    { project: 'B', after: 1, snapshot: {
      project: { id: 'B', name: 'Beta', prefix: 'BE' }, tasks: [other],
      goals: [{ id: 'G-7', seq: 9, title: 'Beta Goal', status: 'open', total: 1, done: 0 }],
      execution: { generation: 20, available: true },
    } },
  ] });
  let commits = 0;
  function ProfiledBoard() {
    return <Profiler id="board" onRender={() => { commits++; }}><BoardScreen address={useAddress()} /></Profiler>;
  }
  render(<ConsoleDataProvider store={store}><ExecutionProvider><HeaderToolsProvider><ProfiledBoard /></HeaderToolsProvider></ExecutionProvider></ConsoleDataProvider>);
  const table = await screen.findByRole('grid', { name: view === 'status' ? 'Task 보드' : 'Goal별' });
  const rowsOf = () => [...table.querySelectorAll('[data-board-key]')].map(cell => cell.closest('tr')!);
  const beforeRows = rowsOf();
  expect(beforeRows).toHaveLength(2);
  await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
  commits = 0;

  await act(async () => {
    store.tables({ project: 'A', tables: ['tasks', 'goals', 'events'] });
    store.tables({ project: 'B', tables: ['tasks', 'goals'] });
    await new Promise(resolve => setTimeout(resolve, 0));
  });
  expect(commits).toBe(0);

  await act(async () => {
    store.rows({ source: 'B', tasks: [{ ...other, title: 'Updated B' }],
      goals: [{ id: 'G-7', seq: 9, title: 'Updated Beta Goal', status: 'open', total: 1, done: 0 }],
      execution: { generation: 21, available: true } });
    await new Promise(resolve => setTimeout(resolve, 0));
  });
  expect(commits).toBe(0);

  await act(async () => {
    store.rows({ source: 'A', tasks: [{ ...first, title: 'Updated First A' }] });
    await new Promise(resolve => setTimeout(resolve, 0));
  });
  expect(commits).toBeGreaterThan(0);
  expect(within(beforeRows[0]).getByRole('link', { name: 'Updated First A' })).toBeTruthy();
  expect(rowsOf()).toEqual(beforeRows);
});

it('uses /api/projects prefix across status board, Goal filter, Goal board, and priority panel when SSE snapshot omits prefix', async () => {
  const user = userEvent.setup();
  const f = fixture(undefined, {
    seed: false,
    projects: [{ id: 'A', name: 'Alpha', prefix: 'WM' }, { id: 'B', name: 'Beta', prefix: 'AW' }],
  });
  act(() => f.store.base({ sources: [{
    project: 'A', current: true, after: 1,
    snapshot: {
      project: { id: 'A', name: 'Alpha' },
      tasks: defaultTasks(),
      goals: [{ id: 'G-7', seq: 7, title: 'Column Goal', status: 'open', total: 5, done: 0, priority: 1 }],
      execution: { generation: 10, available: true },
    },
  }] }));
  await waitFor(() => expect(within(taskRows()[0]).getByRole('link', { name: 'Alpha · WM-7 · Column Goal' })).toBeTruthy());
  await user.click(screen.getByRole('button', { name: 'Goal 필터' }));
  expect(screen.getByRole('option', { name: /WM-7 \| Column Goal/ })).toBeTruthy();
  await user.keyboard('{Escape}');
  await user.click(screen.getByRole('radio', { name: 'Goal별' }));
  const goalGrid = await screen.findByRole('grid', { name: 'Goal별' });
  expect(within(goalGrid).getByText('WM-7')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '우선순위' }));
  expect(await screen.findByText('WM-7 | Column Goal')).toBeTruthy();
  act(() => f.setProjects([{ id: 'A', name: 'Alpha', prefix: 'NW' }, { id: 'B', name: 'Beta', prefix: 'AW' }]));
  expect(await screen.findByText('NW-7 | Column Goal')).toBeTruthy();
});

it('shows a project column on status and Goal boards only when viewing all projects', async () => {
  const user = userEvent.setup();
  const alpha = task('a1', { project: 'A', goal: 'G-7', goal_seq: 7, goal_title: 'Alpha Goal', title: 'Alpha Task', execution: {} });
  const beta = task('b1', { project: 'B', goal: 'G-9', goal_seq: 9, goal_title: 'Beta Goal', title: 'Beta Task', execution: {} });
  const f = fixture([alpha], { path: '/tasks?view=status', beta: [beta] });
  act(() => {
    f.store.rows({ source: 'A', goals: [{ id: 'G-7', seq: 7, title: 'Alpha Goal', status: 'open', total: 1, done: 0 }] });
    f.store.rows({ source: 'B', goals: [{ id: 'G-9', seq: 9, title: 'Beta Goal', status: 'open', total: 1, done: 0 }] });
  });

  // All projects: StatusBoard has 프로젝트 column with project names.
  await screen.findByRole('grid', { name: 'Task 보드' });
  expect(within(grid()).getByRole('columnheader', { name: /^프로젝트/ })).toBeTruthy();
  const alphaRow = screen.getByRole('link', { name: 'Alpha Task' }).closest('tr')!;
  const betaRow = screen.getByRole('link', { name: 'Beta Task' }).closest('tr')!;
  expect(alphaRow.querySelector('[data-column="project"]')?.textContent).toBe('Alpha');
  expect(betaRow.querySelector('[data-column="project"]')?.textContent).toBe('Beta');

  // All projects: GoalBoard also has 프로젝트 column on both Goal header and Task rows.
  await user.click(screen.getByRole('radio', { name: 'Goal별' }));
  const goalGrid = await screen.findByRole('grid', { name: 'Goal별' });
  expect(within(goalGrid).getByRole('columnheader', { name: /^프로젝트/ })).toBeTruthy();
  expect(within(goalGrid).getByRole('link', { name: 'Beta Task' }).closest('tr')?.querySelector('[data-column="project"]')?.textContent).toBe('Beta');

  // Single project: 프로젝트 column disappears on both GoalBoard and StatusBoard.
  await act(async () => {
    history.pushState({}, '', '/tasks?project=A&view=goals');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  const scopedGoalGrid = await screen.findByRole('grid', { name: 'Goal별' });
  expect(within(scopedGoalGrid).queryByRole('columnheader', { name: /^프로젝트/ })).toBeNull();

  await user.click(screen.getByRole('radio', { name: '상태별' }));
  await screen.findByRole('grid', { name: 'Task 보드' });
  expect(within(grid()).queryByRole('columnheader', { name: /^프로젝트/ })).toBeNull();
});
