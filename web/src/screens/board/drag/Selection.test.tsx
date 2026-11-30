import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { Requests } from '../../../data/test-helpers';
import { fixture, language, task } from '../test-helpers';

beforeEach(() => language());
const rows = () => screen.getAllByRole('row').filter(row => row.querySelector('[data-board-key]'));
const bar = () => screen.getByRole('group', { name: 'Task 선택' });
const posts = (f: ReturnType<typeof fixture>) => f.calls.filter(call => call.init.method === 'POST');
const executionBody = (requests: Requests, index: number) => JSON.parse(String(requests.calls[index].init.body));

it.each(['status', 'goals'])('separates keyboard and pointer selection from detail navigation in the %s view, preserves rows and focus through SSE, and restores navigation outside selection mode', async view => {
  const a = task('T-1', { title: 'Task a', execution: {}, seq: 1 }), b = task('T-2', { title: 'Task b', execution: {}, seq: 2 });
  const f = fixture([a, b], { path: `/tasks?project=A&view=${view}` }), user = userEvent.setup();
  if (view === 'goals') act(() => f.store.rows({ source: 'A', goals: [{ id: 'G-7', title: 'Goal', status: 'active' }] }));
  await screen.findByRole('link', { name: 'Task a' });
  const toggle = screen.getByRole('button', { name: 'Task 선택' });
  expect(toggle.getAttribute('aria-pressed')).toBe('false');
  await user.click(toggle);
  expect(toggle.getAttribute('aria-pressed')).toBe('true');
  const [first, second] = rows();
  await act(async () => first.focus()); await user.keyboard(' ');
  await user.click(second.querySelector('[data-board-key]')!);
  expect(first.getAttribute('aria-selected')).toBe('true'); expect(second.getAttribute('aria-selected')).toBe('true');
  expect(location.pathname).toBe('/tasks'); expect(screen.queryByRole('heading', { name: 'Task a' })).toBeNull();
  const focus = document.activeElement;
  act(() => f.store.rows({ source: 'A', tasks: [{ ...a, title: 'Changed a' }] }));
  await screen.findByRole('link', { name: 'Changed a' });
  expect(rows()).toEqual([first, second]); expect(document.activeElement).toBe(focus);
  expect(within(bar()).getByText('선택 2개')).toBeTruthy();
  await user.click(within(bar()).getByRole('button', { name: '시작' }));
  const dialog = screen.getByRole('dialog');
  expect(within(dialog).getByText('A · G-7/T-1')).toBeTruthy(); expect(within(dialog).getByText('A · G-7/T-2')).toBeTruthy();
  await user.keyboard('{Escape}'); await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(posts(f)).toHaveLength(0); expect(within(bar()).getByText('선택 2개')).toBeTruthy();
  await user.click(within(bar()).getByRole('button', { name: '지우기' }));
  expect(within(bar()).getByText('선택 0개')).toBeTruthy();
  expect(first.getAttribute('aria-selected')).toBe('false'); expect(second.getAttribute('aria-selected')).toBe('false');
  await user.click(within(bar()).getByRole('button', { name: 'Task 선택' }));
  expect(toggle.getAttribute('aria-pressed')).toBe('false');
  await user.click(first.querySelector('[data-board-key]')!);
  await screen.findByRole('heading', { name: 'Changed a' });
  expect(location.pathname).toBe('/task/G-7/T-1');
});

it.each(['status', 'goals'])('combines bulk selection and priority ordering through the shared command queue and SSE in %s view', async view => {
  const original = HTMLDivElement.prototype.getBoundingClientRect;
  HTMLDivElement.prototype.getBoundingClientRect = () => DOMRect.fromRect({ width: 1400, height: 900 });
  try {
    const requests = new Requests(), user = userEvent.setup();
    const a = task('a', { seq: 1, execution: {} }), b = task('b', { goal: 'h', seq: 2, execution: {} });
    const f = fixture([a, b], { path: `/tasks?project=A&view=${view}`, fetch: requests.fetch });
    const goals = [{ id: 'G-7', title: 'First Goal', status: 'open', seq: 1, priority: 1 },
      { id: 'h', title: 'Second Goal', status: 'open', seq: 2, priority: 2 }];
    act(() => f.store.rows({ source: 'A', goals }));
    await screen.findByRole('link', { name: 'Task a' });
    await user.click(screen.getByRole('button', { name: 'Task 선택' }));
    await user.click(within(bar()).getByRole('button', { name: '전체' }));
    const taskRows = rows(); expect(within(bar()).getByText('선택 2개')).toBeTruthy();
    const toggle = screen.getByRole('button', { name: '우선순위' });
    await user.click(toggle);
    const grid = screen.getByRole('grid', { name: 'Alpha 우선순위' });
    const [first, second] = within(grid).getAllByRole('row');
    await act(async () => second.focus()); await user.keyboard('{Alt>}{ArrowUp}{/Alt}');
    await waitFor(() => expect(requests.calls).toHaveLength(1));
    expect(requests.calls[0].path).toBe('/execution/priority?project=A');
    expect(executionBody(requests, 0)).toEqual({ project: 'A', goals: ['h', 'G-7'], expected_generation: 10 });
    expect(within(grid).getAllByRole('row')).toEqual([second, first]);
    expect(document.activeElement).toBe(second);
    expect(within(bar()).getByText('선택 2개')).toBeTruthy();
    await user.click(within(bar()).getByRole('button', { name: '시작' }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getAllByRole('listitem').map(item => item.textContent)).toEqual(['A · G-7/a', 'A · h/b']);
    await user.click(within(dialog).getByRole('button', { name: '시작' }));
    expect(requests.calls).toHaveLength(1);
    await act(async () => requests.calls[0].reply({ project: 'A', accepted: true, generation: 11, control: { available: true, generation: 11 } }));
    await waitFor(() => expect(requests.calls).toHaveLength(2));
    expect(requests.calls[1].path).toBe('/execution?project=A');
    expect(executionBody(requests, 1)).toEqual({ project: 'A', scope: 'tasks', action: 'start', targets: ['G-7/a', 'h/b'], expected_generation: 11 });
    await act(async () => requests.calls[1].reply({ project: 'A', accepted: true, generation: 12, control: { available: true, generation: 12 } }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    const handle = within(second).getByRole('button', { name: '순서 이동' });
    expect(handle.hasAttribute('disabled')).toBe(true);
    await act(async () => second.focus());
    act(() => f.store.rows({ source: 'A', goals: [{ ...goals[1], title: 'Renamed second' }], tasks: [{ ...a, title: 'Renamed Task' }] }));
    expect(rows()).toEqual(taskRows); expect(taskRows.every(row => row.getAttribute('aria-selected') === 'true')).toBe(true);
    expect(within(grid).getAllByRole('row')).toEqual([second, first]); expect(document.activeElement).toBe(second);
    expect(handle.hasAttribute('disabled')).toBe(true);
    act(() => f.store.rows({ source: 'A', execution: { available: true, generation: 12 },
      goals: [{ ...goals[0], priority: 2 }, { ...goals[1], title: 'Renamed second', priority: 1 }],
      tasks: [a, b].map(item => ({ ...item, execution: { selected: true, generation: 12 } })) }));
    await waitFor(() => expect(handle.hasAttribute('disabled')).toBe(false));
    expect(within(bar()).getByRole('button', { name: '일시정지' }).hasAttribute('disabled')).toBe(false);
    expect(requests.calls).toHaveLength(2);
    await user.click(screen.getByRole('button', { name: '닫기' }));
    await waitFor(() => expect(document.activeElement).toBe(toggle));
    expect(rows()).toEqual(taskRows); expect(within(bar()).getByText('선택 2개')).toBeTruthy();
    expect(f.calls.filter(call => call.path.includes('project-board'))).toHaveLength(0);
  } finally { HTMLDivElement.prototype.getBoundingClientRect = original; }
});

it.each([
  { action: 'start' as const, execution: {}, next: { selected: true, generation: 11 }, prompt: /시작할 Task 2개/, opposite: '일시정지' },
  { action: 'stop' as const, execution: { selected: true }, next: { selected: false, generation: 11 }, prompt: /선택을 풀 Task 2개/, opposite: '시작' },
  { action: 'stop' as const, execution: { selected: true, active: true }, next: { selected: false, active: false, generation: 11 }, prompt: /일시정지할 Task 2개/, opposite: '시작' },
])('fixes $action confirmation across SSE, prevents duplicates, separates acceptance from SSE state and reports per-source refusal', async ({ action, execution, next, prompt, opposite }) => {
  const label = action === 'stop' ? '일시정지' : '시작';
  const requests = new Requests(), user = userEvent.setup();
  const a = task('same', { execution }), b = task('same', { project: 'B', execution });
  const f = fixture([a], { path: '/tasks', beta: [b], fetch: requests.fetch });
  await screen.findByRole('grid'); await user.click(screen.getByRole('button', { name: 'Task 선택' }));
  await user.click(within(bar()).getByRole('button', { name: '전체' }));
  expect(within(bar()).getByText('선택 2개')).toBeTruthy();
  await user.click(within(bar()).getByRole('button', { name: label }));
  const dialog = screen.getByRole('dialog'); expect(within(dialog).getByText(prompt)).toBeTruthy();
  act(() => f.store.rows({ source: 'A', tasks: [task('later', { execution: {} })] }));
  expect(within(dialog).queryByText('A · G-7/later')).toBeNull();
  const confirm = within(dialog).getByRole('button', { name: label });
  await user.click(confirm); await user.click(confirm);
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(requests.calls[0].path).toBe('/execution?project=A');
  expect(executionBody(requests, 0)).toEqual({ project: 'A', scope: 'tasks', action, targets: ['G-7/same'], expected_generation: 10 });
  expect(confirm.getAttribute('aria-busy')).toBe('true');
  await act(async () => requests.calls[0].reply({ project: 'A', accepted: true, generation: 11, control: { available: true, generation: 11 } }));
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(requests.calls[1].path).toBe('/execution?project=B');
  expect(executionBody(requests, 1)).toEqual({ project: 'B', scope: 'tasks', action, targets: ['G-7/same'], expected_generation: 10 });
  await act(async () => requests.calls[1].reply({ project: 'B', accepted: false, generation: 10, error: 'busy source' }, 409));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  await screen.findByText(/거부 1.*busy source/);
  expect(within(bar()).getByText(/실제 상태는 SSE로 확인합니다/)).toBeTruthy();
  expect(within(bar()).getByText('선택 2개')).toBeTruthy();
  expect(f.store.getSnapshot().sources.A.tasks?.find(row => row.id === 'same')?.execution).toEqual(execution);
  expect(f.store.getSnapshot().sources.B.tasks?.[0].execution).toEqual(execution);
  expect(within(bar()).getByRole('button', { name: opposite }).hasAttribute('disabled')).toBe(true);
  await user.click(within(bar()).getByRole('button', { name: label }));
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: label }));
  await screen.findByText(/이미 진행 중인 요청이 있습니다/);
  expect(requests.calls).toHaveLength(2);
  act(() => f.store.rows({ source: 'A', execution: { available: true, generation: 11 }, tasks: [{ ...a, execution: next }] }));
  expect(within(bar()).getByRole('button', { name: opposite }).hasAttribute('disabled')).toBe(false);
  expect(requests.calls).toHaveLength(2);
});

it.each([
  ['removed', /대상을 찾을 수 없습니다/],
  ['done', /대상을 찾을 수 없습니다/],
  ['closed', /대상을 찾을 수 없습니다/],
  ['unavailable', /실행 제어를 사용할 수 없습니다/],
  ['stopping', /일시정지 확인을 기다리는 중입니다/],
] as const)('revalidates a fixed confirmation when SSE makes a selected Task %s while open', async (mode, expected) => {
  const a = task('a', { execution: {} }), f = fixture([a]), user = userEvent.setup();
  await screen.findByRole('grid'); await user.click(screen.getByRole('button', { name: 'Task 선택' }));
  await user.click(within(bar()).getByRole('button', { name: '전체' }));
  await user.click(within(bar()).getByRole('button', { name: '시작' }));
  const dialog = screen.getByRole('dialog');
  act(() => {
    if (mode === 'removed') f.store.rows({ source: 'A', removed: { tasks: [a] } });
    else if (mode === 'done') f.store.rows({ source: 'A', tasks: [{ ...a, status: 'done' }] });
    else if (mode === 'closed') f.store.rows({ source: 'A', tasks: [{ ...a, closed: true }] });
    else if (mode === 'unavailable') f.store.rows({ source: 'A', execution: { available: false, generation: 11 } });
    else f.store.rows({ source: 'A', tasks: [{ ...a, execution: { active: true, stopping: true } }] });
  });
  expect(screen.getByRole('dialog')).toBe(dialog);
  await user.click(within(dialog).getByRole('button', { name: '시작' }));
  await screen.findByText(expected); expect(posts(f)).toHaveLength(0);
  if (mode === 'removed') {
    act(() => f.store.rows({ source: 'A', tasks: [a] }));
    expect(within(bar()).getByText('선택 0개')).toBeTruthy();
  }
});

it.each(['status', 'goals'])('excludes internal, completed and closed Tasks and separates identical project/Task ids in %s view', async view => {
  const sameA = task('same', { seq: 1, execution: {} }), sameB = task('same', { project: 'B', seq: 2, execution: {} });
  const internal = task('internal', { goal: 'theora-wiki', compare: true, seq: 3, execution: {} });
  const done = task('done', { seq: 4, status: 'done' }), closed = task('closed', { seq: 5, closed: true });
  const f = fixture([sameA, internal, done, closed], { path: `/tasks?view=${view}`, beta: [sameB] });
  if (view === 'goals') {
    act(() => {
      f.store.rows({ source: 'A', goals: [{ id: 'G-7', title: 'Alpha Goal', status: 'open' }, { id: 'theora-wiki', compare: true, title: 'Wiki', status: 'open' }] });
      f.store.rows({ source: 'B', goals: [{ id: 'G-7', title: 'Beta Goal', status: 'open' }] });
    });
  }
  const user = userEvent.setup(); await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: 'Task 선택' }));
  await user.click(within(bar()).getByRole('button', { name: '전체' }));
  expect(within(bar()).getByText('선택 2개')).toBeTruthy();
  const internalRow = screen.getByRole('link', { name: 'Task internal' }).closest('tr')!;
  await user.click(internalRow.querySelector('[data-board-key]')!);
  expect(internalRow.getAttribute('aria-selected')).toBe('false');
  if (view === 'goals') {
    const doneRow = screen.getByRole('link', { name: 'Task done' }).closest('tr')!;
    await user.click(doneRow.querySelector('[data-board-key]')!);
    expect(doneRow.getAttribute('aria-selected')).toBe('false');
  }
  const sameRows = rows().filter(row => row.textContent?.includes('Task same'));
  expect(sameRows).toHaveLength(2);
  await user.click(sameRows[0].querySelector('[data-board-key]')!);
  expect(sameRows[0].getAttribute('aria-selected')).toBe('false');
  expect(sameRows[1].getAttribute('aria-selected')).toBe('true');
  expect(within(bar()).getByText('선택 1개')).toBeTruthy();
});

it('routes mixed selected Tasks to separate start and stop batches, ignores stopping Tasks, excludes collapsed groups and resets on project change', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const idle = task('idle', { seq: 1, status: 'ready', execution: {} });
  const active = task('active', { seq: 2, status: 'running', execution: { selected: true, active: true } });
  const stopping = task('stopping', { seq: 3, status: 'running', execution: { active: true, stopping: true } });
  fixture([idle, active, stopping], { path: '/tasks?project=A&view=status', fetch: requests.fetch });
  await screen.findByRole('grid'); await user.click(screen.getByRole('button', { name: 'Task 선택' }));
  await user.click(within(bar()).getByRole('button', { name: '전체' }));
  expect(within(bar()).getByText('선택 3개')).toBeTruthy();
  await user.click(within(bar()).getByRole('button', { name: '시작' }));
  expect(within(screen.getByRole('dialog')).getAllByRole('listitem').map(item => item.textContent)).toEqual(['A · G-7/idle']);
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '취소' }));
  expect(requests.calls).toHaveLength(0);
  await user.click(within(bar()).getByRole('button', { name: '일시정지' }));
  expect(within(screen.getByRole('dialog')).getAllByRole('listitem').map(item => item.textContent)).toEqual(['A · G-7/active']);
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '일시정지' }));
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(executionBody(requests, 0)).toEqual({ project: 'A', scope: 'tasks', action: 'stop', targets: ['G-7/active'], expected_generation: 10 });
  await act(async () => requests.calls[0].reply({ project: 'A', accepted: true, generation: 11, control: { available: true, generation: 11 } }));
  await user.click(screen.getByRole('button', { name: '대기 1' }));
  expect(within(bar()).getByText('선택 2개')).toBeTruthy();
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const heading = nav.querySelector<HTMLElement>('.astryx-side-nav-heading')!;
  expect(within(heading).getByText('Alpha')).toBeTruthy();
  const projectTrigger = within(heading).getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
  projectTrigger.focus();
  await user.keyboard('{Enter}');
  await waitFor(() => expect(projectTrigger.getAttribute('aria-expanded')).toBe('true'));
  const menu = screen.getByRole('menu', { name: 'Theora' });
  const items = within(menu).getAllByRole('menuitem');
  const betaIndex = items.findIndex(item => item.textContent?.includes('Beta'));
  expect(betaIndex).toBeGreaterThanOrEqual(0);
  await user.keyboard(`${'{ArrowDown}'.repeat(betaIndex)}{Enter}`);
  expect(within(heading).getByText('Beta')).toBeTruthy();
  expect(screen.getByRole('button', { name: 'Task 선택' }).getAttribute('aria-pressed')).toBe('false');
});

it('keeps a bulk confirmation fixed to server-key search matches even after clearing the search query', async () => {
  const requests = new Requests(), user = userEvent.setup();
  const matched = task('matched', { seq: 1, title: 'Alpha target', execution: {} });
  const hidden = task('other', { seq: 2, title: 'Unmatched task', execution: {} });
  fixture([matched, hidden], {
    path: '/tasks?project=A&view=status&q=spec-needle',
    fetch: (path, init) => path.startsWith('/api/project-search')
      ? Promise.resolve(Response.json({
        q: 'spec-needle', partial: false, projects: [{ id: 'A', name: 'Alpha' }],
        matches: [{ project: 'A', goal: 'G-7', id: 'matched', seq: 1, title: 'Alpha target', status: 'ready' }],
        goals: [],
      }))
      : requests.fetch(path, init),
  });
  await screen.findByRole('link', { name: 'Alpha target' });
  await waitFor(() => expect(screen.queryByRole('link', { name: 'Unmatched task' })).toBeNull());

  await user.click(screen.getByRole('button', { name: 'Task 선택' }));
  await user.click(within(bar()).getByRole('button', { name: '전체' }));
  expect(within(bar()).getByText('선택 1개')).toBeTruthy();

  await user.click(within(bar()).getByRole('button', { name: '시작' }));
  const dialog = screen.getByRole('dialog');
  expect(within(dialog).getAllByRole('listitem').map(item => item.textContent)).toEqual(['A · G-7/matched']);

  // Clearing the search query restores all board rows, but the opened confirmation list must not grow.
  await act(async () => {
    history.pushState({}, '', '/tasks?project=A&view=status');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await screen.findByRole('link', { name: 'Unmatched task', hidden: true });
  expect(within(dialog).getAllByRole('listitem').map(item => item.textContent)).toEqual(['A · G-7/matched']);

  await user.click(within(dialog).getByRole('button', { name: '시작' }));
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(executionBody(requests, 0)).toEqual({
    project: 'A', scope: 'tasks', action: 'start', targets: ['G-7/matched'], expected_generation: 10,
  });
  await act(async () => requests.calls[0].reply({ project: 'A', accepted: true, generation: 11, control: { available: true, generation: 11 } }));
});
