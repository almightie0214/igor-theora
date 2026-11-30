import { Profiler } from 'react';
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { readAddress } from '../../../app/address';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../../data';
import { Requests } from '../../../data/test-helpers';
import { ReloadActivity } from '../../../header/ReloadBoundary';
import { ExecutionProvider } from '../../detail/ExecutionControls';
import { BoardView } from '../BoardScreen';
import type { BoardContext } from '../BoardScreen';
import { StatusBoard } from '../StatusBoard';
import { boardRows } from '../TaskCells';
import { fixture, language, task } from '../test-helpers';
import { boardData, taskIndex } from '../model';
import type { BoardGoal, BoardTask, Project } from '../model';
import { GoalBoard } from './GoalBoard';

beforeEach(() => language());
afterEach(cleanup);
const heads: BoardGoal[] = [
  { id: 'G-20', project: 'A', seq: 20, title: 'Later Goal', status: 'open', total: 2, done: 1, priority: 2, waits_for: [{ goal: 'G-3', seq: 3, kind: 'dep' }] },
  { id: 'G-3', project: 'A', seq: 3, title: 'Early Goal', status: 'open', total: 1, done: 0 },
];
const rows = [task('T-2', { goal: 'G-20', seq: 2, title: 'Apple', status: 'ready' }),
  task('T-1', { goal: 'G-20', seq: 1, title: 'Zebra', status: 'done' }), task('T-3', { goal: 'G-3', seq: 3, title: 'Task early' })];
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
    await screen.findByRole('grid', { name: 'Goal별' });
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
    await within(view.container.querySelector<HTMLElement>('.shell-stage')!).findByText(/Alpha: unavailable/);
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
    expect(screen.getByText('우선 1')).toBeTruthy(); expect(screen.getByText('선행 AL-3').getAttribute('title')).toBe('AL-3 | Early Goal');
    const title = screen.getByRole('link', { name: 'Later Goal' });
    expect(title.getAttribute('href')).toBe('/goal/G-20?project=A');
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
    const view = setup(); await screen.findByRole('grid', { name: 'Goal별' }); await sort('ID');
    await userEvent.click(within(grid()).getByRole('button', { name: 'Alpha · AL-3' }));
    expect(within(grid()).getByRole('button', { name: 'Alpha · AL-3' }).getAttribute('aria-expanded')).toBe('false');
    const row = screen.getByRole('link', { name: 'Apple' }).closest('tr');
    await userEvent.click(screen.getByRole('link', { name: 'Apple' }));
    await userEvent.click(await screen.findByRole('button', { name: /^(닫기|뒤로)$/ }));
    expect(row?.isConnected).toBe(true);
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
    setup(); await screen.findByRole('grid', { name: 'Goal별' });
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
    const beta: BoardTask[] = [task('T-1', { project: 'B', goal: 'G-20', title: 'Beta task' })];
    const view = fixture(rows, { path: '/tasks?view=goals', beta });
    act(() => { view.store.rows({ source: 'A', goals: heads }); view.store.rows({ source: 'B', goals: [{ ...heads[0], project: 'B', title: 'Beta goal' }] }); });
    await screen.findByRole('grid', { name: 'Goal별' });
    await userEvent.click(screen.getByRole('button', { name: '프로젝트로 묶기' }));
    await sort('ID'); expect(goalNames()).toEqual(['Early Goal', 'Later Goal', 'Beta goal']);
    await sort('ID'); expect(goalNames()).toEqual(['Later Goal', 'Early Goal', 'Beta goal']);
    await userEvent.click(within(grid()).getByRole('button', { name: 'Alpha 2' }));
    expect(taskNames()).toEqual(['Beta task']);
    expect(JSON.parse(localStorage.getItem('boardProjectFolds')!)).toEqual(['A']);
    expect(screen.getByRole('link', { name: 'Beta goal' }).getAttribute('href')).toBe('/goal/G-20?project=B');
  });
});

it('does not mount hidden Goal view while on Status view, and keeps fold state with latest rows across view switches', async () => {
    const view = fixture(rows, { path: '/tasks?project=A&view=status' });
    act(() => view.store.base({ sources: [{ project: 'A', after: 2, snapshot: { ...view.store.getSnapshot().sources.A, goals: heads } }] }));
    await screen.findByRole('grid', { name: 'Task 보드' });
    expect(document.querySelector('table[aria-label="Goal별"]')).toBeNull();

    await act(async () => {
      view.store.rows({ source: 'A',
        tasks: [{ ...rows[0], title: 'Apple before first Goal visit' }],
        goals: [{ ...heads[0], title: 'Later before first Goal visit' }] });
      await new Promise(resolve => setTimeout(resolve, 0));
    });
    expect(document.querySelector('table[aria-label="Goal별"]')).toBeNull();

    await userEvent.click(screen.getByRole('radio', { name: 'Goal별' }));
    const goalTable = await screen.findByRole('grid', { name: 'Goal별' });
    expect(screen.getByRole('link', { name: 'Apple before first Goal visit' })).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Later before first Goal visit' })).toBeTruthy();
    await userEvent.click(within(goalTable).getByRole('button', { name: 'Alpha · AL-3' }));

    await userEvent.click(screen.getByRole('radio', { name: '상태별' }));
    await screen.findByRole('grid', { name: 'Task 보드' });
    await act(async () => {
      view.store.rows({ source: 'A',
        tasks: [{ ...rows[0], title: 'Apple updated while hidden' }],
        goals: [{ ...heads[0], title: 'Later updated while hidden' }] });
      await new Promise(resolve => setTimeout(resolve, 0));
    });
    expect(screen.getByRole('link', { name: 'Apple updated while hidden' })).toBeTruthy();

    await userEvent.click(screen.getByRole('radio', { name: 'Goal별' }));
    await screen.findByRole('link', { name: 'Apple updated while hidden' });
    expect(grid()).toBe(goalTable);
    expect(screen.getByRole('link', { name: 'Later updated while hidden' })).toBeTruthy();
    expect(within(goalTable).getByRole('button', { name: 'Alpha · AL-3' }).getAttribute('aria-expanded')).toBe('false');
  });
  it('records zero Profiler commits in hidden GoalBoard and hidden StatusBoard subtrees across rows updates until visible again', async () => {
    const projects: readonly Project[] = [{ id: 'A', name: 'Alpha', prefix: 'AL' }];
    const store = new ConsoleStore(new ApiClient(async () => Response.json({})));
    store.setVisible(true);
    store.base({ sources: [{ project: 'A', current: true, after: 1, snapshot: {
      project: { id: 'A', name: 'Alpha', prefix: 'AL' }, tasks: rows, goals: heads,
      finished: { rev: 'r1', goals: 0, total: 0, done: 0 }, execution: { generation: 1, available: true },
    } }] });
    let goalCommits = 0, statusCommits = 0;
    const makeContext = (view: 'status' | 'goals'): BoardContext => {
      const board = boardData(store.getSnapshot(), projects, 'A');
      return {
        address: readAddress(new URL(`http://localhost/tasks?project=A&view=${view}`)),
        projects, board, taskIndex: taskIndex(board.all), allTasks: board.all,
        tasks: boardRows(board.tasks, projects), onOpen: () => {},
        observation: { pending: false, complete: true },
      };
    };
    const tree = (view: 'status' | 'goals') => {
      const ctx = makeContext(view);
      return <ConsoleDataProvider store={store}><ExecutionProvider>
        <ReloadActivity mode={view === 'status' ? 'visible' : 'hidden'}>
          <BoardView active={view === 'status'}>
            <Profiler id="status-view" onRender={() => { statusCommits++; }}>
              <StatusBoard {...ctx} filter={new Set()} onFilter={() => {}} chip="" onChip={() => {}} grouped={false} />
            </Profiler>
          </BoardView>
        </ReloadActivity>
        <ReloadActivity mode={view === 'goals' ? 'visible' : 'hidden'}>
          <BoardView active={view === 'goals'}>
            <Profiler id="goal-view" onRender={() => { goalCommits++; }}>
              <GoalBoard {...ctx} />
            </Profiler>
          </BoardView>
        </ReloadActivity>
      </ExecutionProvider></ConsoleDataProvider>;
    };
    const { rerender } = render(tree('goals'));
    await screen.findByRole('grid', { name: 'Goal별' });
    rerender(tree('status'));
    await screen.findByRole('grid', { name: 'Task 보드' });
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); });
    goalCommits = 0;

    await act(async () => {
      store.rows({ source: 'A',
        tasks: [{ ...rows[0], title: 'Apple fresh' }],
        goals: [{ ...heads[0], title: 'Later fresh' }],
        finished: { rev: 'r2', goals: 0, total: 0, done: 0 },
        execution: { generation: 2, available: true } });
      store.tables({ project: 'A', tables: ['tasks', 'goals'] });
      rerender(tree('status'));
      await new Promise(resolve => setTimeout(resolve, 0));
    });
    expect(goalCommits).toBe(0);

    await act(async () => { rerender(tree('goals')); await new Promise(resolve => setTimeout(resolve, 0)); });
    expect(goalCommits).toBeGreaterThan(0);
    expect(screen.getByRole('link', { name: 'Apple fresh' })).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Later fresh' })).toBeTruthy();

    statusCommits = 0;
    await act(async () => {
      store.rows({ source: 'A', tasks: [{ ...rows[0], title: 'Apple status fresh' }] });
      rerender(tree('goals'));
      await new Promise(resolve => setTimeout(resolve, 0));
    });
    expect(statusCommits).toBe(0);

    await act(async () => { rerender(tree('status')); await new Promise(resolve => setTimeout(resolve, 0)); });
    expect(statusCommits).toBeGreaterThan(0);
    expect(screen.getByRole('link', { name: 'Apple status fresh' })).toBeTruthy();
  });

it('toggles Goal head bulk execution only when all unfinished Tasks are on, excluding closed/ended/reserved Goals and isolating peers', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const goals: BoardGoal[] = [
    { id: 'g', project: 'A', seq: 7, title: 'Main Goal', status: 'open', total: 4, done: 1 },
    { id: 'peer', project: 'A', seq: 8, title: 'Peer Goal', status: 'open', total: 1, done: 0 },
    { id: 'theora-wiki', project: 'A', seq: 9, title: 'Reserved', status: 'open', compare: true, total: 1, done: 0 },
    { id: 'closed-g', project: 'A', seq: 10, title: 'Closed Goal', status: 'closed', total: 1, done: 0 },
  ];
  const initialTasks: BoardTask[] = [
    task('t1', { goal: 'g', seq: 1, status: 'ready', execution: { selected: true } }),
    task('t2', { goal: 'g', seq: 2, status: 'ready', execution: { selected: false } }),
    task('t3', { goal: 'g', seq: 3, status: 'done' }),
    task('t4', { goal: 'g', seq: 4, status: 'ready', closed: true }),
    task('p1', { goal: 'peer', seq: 5, status: 'ready', execution: { selected: false } }),
    task('r1', { goal: 'theora-wiki', compare: true, seq: 6, status: 'ready', execution: { selected: false } }),
  ];
  const view = fixture(initialTasks, { path: '/tasks?project=A&view=goals', fetch: requests.fetch });
  act(() => view.store.rows({ source: 'A', goals }));
  await screen.findByRole('grid', { name: 'Goal별' });
  const mainRow = () => screen.getByRole('link', { name: 'Main Goal' }).closest('tr')!;
  const mainToggle = () => within(mainRow()).getByRole('button', { name: /AL-7.*전체 (?:시작|일시정지)/ });
  expect(mainToggle().getAttribute('aria-label')).toContain('전체 시작');
  expect(within(screen.getByRole('link', { name: 'Reserved' }).closest('tr')!).queryByRole('button', { name: /전체/ })).toBeNull();

  act(() => view.store.rows({ source: 'A', tasks: [{ ...initialTasks[1], execution: { active: true } }] }));
  expect(mainToggle().getAttribute('aria-label')).toContain('전체 일시정지');
  expect(within(screen.getByRole('link', { name: 'Peer Goal' }).closest('tr')!)
    .getByRole('button', { name: /AL-8.*전체 시작/ })).toBeTruthy();

  act(() => view.store.rows({ source: 'A', tasks: [{ ...initialTasks[1], execution: { active: true, stopping: true } }] }));
  expect(mainToggle().getAttribute('aria-label')).toContain('전체 시작');

  act(() => view.store.rows({ source: 'A', tasks: [{ ...initialTasks[1], execution: { active: true, stopping: false } }] }));
  await user.click(mainToggle());
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '일시정지' }));
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(requests.calls[0].path).toBe('/execution?project=A');
  expect(JSON.parse(String(requests.calls[0].init.body))).toEqual({
    project: 'A', scope: 'goal', action: 'stop', target: 'g', expected_generation: 10,
  });
});

it('shows Goal wait chips for dep, touches and missing references with safe title tooltips even when filtered', async () => {
  const goals: BoardGoal[] = [
    {
      id: 'later', project: 'A', seq: 20, title: 'Later Goal', status: 'open', total: 1, done: 0,
      waits_for: [
        { goal: 'peer', seq: 42, kind: 'dep' },
        { goal: 'missing-seq', seq: 99, kind: 'touches' },
        { goal: 'missing-id', kind: 'touches' },
      ],
    },
    { id: 'peer', project: 'A', seq: 42, title: '<img> "', status: 'open', total: 1, done: 0 },
  ];
  const tasks: BoardTask[] = [
    task('t1', { goal: 'later', seq: 1, status: 'pending' }),
    task('t2', { goal: 'peer', seq: 2, status: 'blocked' }),
  ];
  setup(tasks, goals);
  await screen.findByRole('grid', { name: 'Goal별' });
  const dep = screen.getByText('선행 AL-42');
  const touchesSeq = screen.getByText('파일 대기 AL-99');
  const touchesMissing = screen.getByText('파일 대기');
  expect(dep.getAttribute('title')).toBe('AL-42 | <img> "');
  expect(grid().querySelector('img')).toBeNull();
  expect(touchesSeq.getAttribute('title')).toBe('AL-99');
  expect(touchesMissing.getAttribute('title')).toBeNull();
  expect(grid().textContent).not.toContain('missing-id');

  // Filtering out the referenced Goal row still keeps its title in the waiting Goal's chip tooltip.
  await status('대기');
  expect(screen.getByText('선행 AL-42').getAttribute('title')).toBe('AL-42 | <img> "');
});

it('opens Goal board Task detail beside the grid, toggles on re-click and Enter, switches rows, and retains drafts/tabs', async () => {
  const original = HTMLDivElement.prototype.getBoundingClientRect;
  HTMLDivElement.prototype.getBoundingClientRect = function (this: HTMLDivElement) {
    return this.matches('.shell-panels') ? DOMRect.fromRect({ width: 1400, height: 900 }) : original.call(this);
  };
  try {
    const user = userEvent.setup();
    setup();
    const table = await screen.findByRole('grid', { name: 'Goal별' });
    const appleRow = () => within(table).getByRole('link', { name: 'Apple' }).closest('tr')!;
    const earlyRow = () => within(table).getByRole('link', { name: 'Task early' }).closest('tr')!;

    await user.click(appleRow());
    const detail = () => screen.getByRole('region', { name: 'Task 상세' });
    await within(detail()).findByRole('heading', { name: 'Apple' });
    expect(screen.getByRole('grid', { name: 'Goal별' })).toBe(table);
    expect(appleRow().getAttribute('aria-selected')).toBe('true');

    await user.click(within(detail()).getByRole('button', { name: '답변 · 지시' }));
    const draft = within(detail()).getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
    await user.type(draft, 'goal board draft');
    await user.click(within(detail()).getByRole('tab', { name: '개요' }));

    await user.click(earlyRow());
    await within(detail()).findByRole('heading', { name: 'Task early' });
    expect(earlyRow().getAttribute('aria-selected')).toBe('true');
    expect(appleRow().getAttribute('aria-selected')).toBe('false');
    expect(within(detail()).getByRole('tab', { name: '로그' }).getAttribute('aria-selected')).toBe('true');

    await user.click(appleRow());
    await within(detail()).findByRole('heading', { name: 'Apple' });
    expect(within(detail()).getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' })).toBe(draft);
    expect(draft.value).toBe('goal board draft');
    expect(within(detail()).getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');

    await user.click(appleRow());
    expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull();
    expect(location.pathname).toBe('/tasks');

    appleRow().focus();
    await user.keyboard('{Enter}');
    await within(detail()).findByRole('heading', { name: 'Apple' });
    await user.keyboard('{Enter}');
    expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull();
  } finally { HTMLDivElement.prototype.getBoundingClientRect = original; }
});
