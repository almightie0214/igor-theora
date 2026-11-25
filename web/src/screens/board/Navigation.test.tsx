import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, beforeAll, beforeEach, expect, it } from 'vitest';
import { defaultTasks, fixture as renderBoard, language, task } from './test-helpers';
import { Requests } from '../../data/test-helpers';
import { result } from './search-test-helpers';

type Geometry = { width: number; views: ReturnType<typeof renderBoard>[] };
const widths = new WeakMap<Element, number>();
const rectDescriptor = Object.getOwnPropertyDescriptor(HTMLDivElement.prototype, 'getBoundingClientRect');
const readRect = HTMLDivElement.prototype.getBoundingClientRect;
let active: Geometry | undefined, rendering: Geometry | undefined;
beforeAll(() => Object.defineProperty(HTMLDivElement.prototype, 'getBoundingClientRect', {
  configurable: true, value: function (this: HTMLDivElement) {
    if (!this.matches('.shell-panels')) return readRect.call(this);
    const root = this.closest('body > *');
    if (!root) return readRect.call(this);
    const width = widths.get(root) ?? rendering?.width;
    if (width === undefined) return readRect.call(this);
    widths.set(root, width);
    return DOMRect.fromRect({ width, height: 900 });
  },
}));
afterAll(() => {
  if (rectDescriptor) Object.defineProperty(HTMLDivElement.prototype, 'getBoundingClientRect', rectDescriptor);
  else Reflect.deleteProperty(HTMLDivElement.prototype, 'getBoundingClientRect');
});
beforeEach(() => { language(); active = undefined; });
function fixture(...args: Parameters<typeof renderBoard>) {
  const owner = active;
  rendering = owner;
  try {
    const view = renderBoard(...args);
    if (owner) { widths.set(view.container, owner.width); owner.views.push(view); }
    return view;
  } finally { rendering = undefined; }
}
async function go(path: string) {
  await act(async () => { history.pushState({}, '', path); window.dispatchEvent(new PopStateEvent('popstate')); });
}
function wide(width = 1400) {
  const owner: Geometry = { width, views: [] };
  active = owner;
  return () => {
    for (const view of owner.views) { view.unmount(); widths.delete(view.container); }
    if (active === owner) active = undefined;
  };
}
it.each(['/tasks?project=A&goal=ignored', '/?view=status&project=A&goal=ignored'])('retains list identity, filters, sort, folds and scroll through foreign detail close on %s', async path => {
  const restore = wide();
  try {
    const user = userEvent.setup(); const f = fixture(undefined, { path, beta: [task('active', { project: 'B', title: 'Foreign Task' })] });
    const grid = await screen.findByRole('grid');
    await user.click(within(grid).getByRole('button', { name: '막힘 1' }));
    await user.click(within(grid).getByRole('button', { name: 'Task' }));
    await user.click(screen.getByRole('button', { name: 'Goal 필터' }));
    await user.keyboard('{ArrowDown}{Enter}{Escape}');
    await go('/settings'); await go(path);
    const current = () => within(screen.getByRole('grid', { name: 'Task 보드' }));
    expect(screen.getByRole('grid')).toBe(grid);
    expect(current().getByRole('button', { name: /Goal 필터.*1개 선택/ }).getAttribute('aria-pressed')).toBe('true');
    expect(current().getByRole('button', { name: '막힘 1' }).getAttribute('aria-expanded')).toBe('false');
    const row = within(grid).getAllByRole('row').find(row => row.textContent?.includes('Task active'))!;
    const box = grid.closest('.board-content')!; box.scrollTop = 81;
    await user.click(row); expect(location.pathname).toBe('/task/g/active'); expect(new URLSearchParams(location.search).has('goal')).toBe(false);
    await user.click(await screen.findByRole('button', { name: '답변 · 지시' }));
    const draftA = screen.getByRole('textbox', { name: '답변 · 지시' }); await user.type(draftA, 'A draft');
    act(() => f.store.rows({ source: 'A', tasks: [{ ...defaultTasks()[0], stage: 'review' }] }));
    expect(document.activeElement).toBe(draftA); expect((draftA as HTMLTextAreaElement).value).toBe('A draft');
    await go('/task/g/active?project=A&source=B&from=tasks&view=status');
    await screen.findByRole('heading', { name: 'Foreign Task' });
    const draftB = screen.getByRole('textbox', { name: '답변 · 지시' });
    expect((draftB as HTMLTextAreaElement).value).toBe(''); await user.type(draftB, 'B draft');
    await user.click(screen.getByRole('button', { name: '닫기' }));
    expect(screen.getByRole('grid')).toBe(grid); expect(box.scrollTop).toBe(81);
    expect(current().getByRole('button', { name: /Goal 필터.*1개 선택/ }).getAttribute('aria-pressed')).toBe('true');
    expect(current().getByRole('button', { name: '막힘 1' }).getAttribute('aria-expanded')).toBe('false');
    expect(within(grid).getByRole('columnheader', { name: /Task/ }).getAttribute('aria-sort')).toBe('ascending');
    await go('/task/g/active?project=A&source=A&from=tasks&view=status');
    expect(screen.getByRole('textbox', { name: '답변 · 지시' })).toBe(draftA); expect((draftA as HTMLTextAreaElement).value).toBe('A draft');
    await go('/task/g/active?project=A&source=B&from=tasks&view=status');
    expect(screen.getByRole('textbox', { name: '답변 · 지시' })).toBe(draftB); expect((draftB as HTMLTextAreaElement).value).toBe('B draft');
    await user.click(screen.getByRole('button', { name: '닫기' }));
    const returnedRow = screen.getByRole('link', { name: 'Task active' }).closest('tr')!;
    await user.click(returnedRow); expect(location.pathname).toBe('/task/g/active');
    await user.click(screen.getByRole('button', { name: '닫기' }));
    const keyboardRow = screen.getByRole('link', { name: 'Task active' }).closest('tr')!;
    keyboardRow.focus(); await user.keyboard('{Enter}'); expect(location.pathname).toBe('/task/g/active');
    await user.click(screen.getByRole('button', { name: '닫기' }));
    await waitFor(() => expect(screen.getByRole('link', { name: 'Task active' }).closest('tr')!.contains(document.activeElement)).toBe(true));
  } finally { restore(); }
});
it.each([false, true])('returns to the table scroll owner when SSE removes the detail opener (all rows: %s)', async all => {
  const restore = wide();
  try {
    const user = userEvent.setup(), f = fixture(); const table = await screen.findByRole('grid');
    const row = within(table).getAllByRole('row').find(row => row.textContent?.includes('Task active'))!;
    await user.click(row);
    await screen.findByRole('region', { name: 'Task 상세' });
    act(() => f.store.rows({ source: 'A', removed: { tasks: (all ? defaultTasks() : [defaultTasks()[0]]).map(row => ({ goal: row.goal, id: row.id })) } }));
    await user.click(screen.getByRole('button', { name: '닫기' }));
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('grid').closest('.table-scroll')));
  } finally { restore(); }
});
it.each(['row', 'title', 'menu'] as const)('returns by Task identity after the opener DOM is replaced (opened by %s)', async method => {
  const restore = wide();
  try {
    const user = userEvent.setup(); fixture(); const table = await screen.findByRole('grid');
    const original = screen.getByRole('link', { name: 'Task active' }).closest('tr')!;
    const box = table.closest('.board-content')!; box.scrollTop = 93;
    if (method === 'row') await user.click(original);
    else if (method === 'title') await user.click(screen.getByRole('link', { name: 'Task active' }));
    else {
      await user.click(within(original).getByRole('button', { name: /더 보기/ }));
      await user.click(screen.getByRole('menuitem', { name: '상세' }));
    }
    await user.click(await screen.findByRole('button', { name: '닫기' }));
    const replacement = screen.getByRole('link', { name: 'Task active' }).closest('tr')!;
    expect(replacement).not.toBe(original); expect(original.isConnected).toBe(false);
    await waitFor(() => expect(replacement.contains(document.activeElement)).toBe(true)); expect(box.scrollTop).toBe(93);
  } finally { restore(); }
});
it('keeps narrow detail lists inert and resets only transient filters/sort when changing project', async () => {
  const restore = wide(600);
  try {
    const user = userEvent.setup(); fixture(); const grid = await screen.findByRole('grid');
    await user.click(screen.getByRole('button', { name: '일시정지 1' }));
    await user.click(screen.getByRole('link', { name: 'Task paused' }));
    const detail = await screen.findByRole('region', { name: 'Task 상세' });
    expect(screen.queryByRole('grid')).toBeNull();
    expect(grid.isConnected).toBe(true);
    await user.click(within(detail).getByRole('button', { name: '닫기' }));
    expect(screen.getByRole('grid')).toBe(grid);
    await waitFor(() => expect(screen.getByRole('link', { name: 'Task paused' }).closest('tr')).toBe(document.activeElement));
    expect(screen.getByRole('button', { name: '일시정지 1' }).getAttribute('aria-pressed')).toBe('true');
    await go('/tasks?project=B'); await go('/tasks?project=A');
    expect(screen.getByRole('button', { name: '일시정지 1' }).getAttribute('aria-pressed')).toBe('false');
  } finally { restore(); }
});
it('keeps root for the workspace and makes Goal/chat links independent from the row selection', async () => {
  fixture([task('question', { status: 'paused', pause_reason: 'answer_wait', human_questions: [{ seq: 1, chat: 77 }] })]);
  const grid = await screen.findByRole('grid');
  expect(within(grid).getByRole('link', { name: 'Goal 대화' }).getAttribute('href')).toBe('/design/77?project=A');
  expect(within(grid).getByRole('link', { name: /Alpha.*g/ }).getAttribute('href')).toBe('/goal/g?project=A');
  await go('/'); expect(screen.queryByRole('grid')).toBeNull();
});
it.each(['initial', 'refresh'] as const)('resumes %s search through RegisteredScreens leave and same-address revisit without a new SSE signal', async phase => {
  const requests = new Requests(), path = '/tasks?project=A&q=needle';
  const f = fixture([task()], { path, fetch: requests.fetch, projects: [{ id: 'A', name: 'Alpha' }] });
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  if (phase === 'refresh') {
    await act(async () => requests.calls[0].reply(result('needle', [task()])));
    await screen.findByText('Task t'); act(() => f.store.tables({ project: 'A', tables: ['tasks'] }));
    await waitFor(() => expect(requests.calls).toHaveLength(2));
  }
  const old = requests.calls.length - 1;
  await go('/projects'); expect(requests.calls[old].init.signal?.aborted).toBe(true);
  await go(path); await waitFor(() => expect(requests.calls).toHaveLength(old + 2));
  expect(screen.getByText(phase === 'initial' ? '불러오는 중' : '새로고침 중')).toBeTruthy();
  await act(async () => requests.calls[old].reply({ error: 'obsolete failure' }, 500));
  await act(async () => requests.calls[old + 1].reply(result('needle', [task('fresh')])));
  await screen.findByText('Task fresh'); expect(screen.queryByText('obsolete failure')).toBeNull();
  expect(requests.calls).toHaveLength(old + 2);
});
it.each(['A', 'B'])('keeps default detail content for source %s independent of pending/excluding search and list scope', async source => {
  const requests = new Requests(), restore = wide(), user = userEvent.setup();
  try {
    const title = source === 'A' ? 'Local existing Task' : 'Foreign existing Task';
    fixture([task('same', { title: 'Local existing Task' })], { beta: [task('same', { project: 'B', title: 'Foreign existing Task' })], fetch: requests.fetch });
    await screen.findByRole('grid');
    await user.type(screen.getByRole('searchbox'), 'x');
    await waitFor(() => expect(requests.calls).toHaveLength(1));
    await go(`/task/g/same?project=A&source=${source}&from=tasks&view=status&q=x`);
    const heading = await screen.findByRole('heading', { name: title });
    expect(screen.queryByText('대상을 찾을 수 없습니다.')).toBeNull();
    expect(requests.calls[0].init.signal?.aborted).toBe(true); expect(heading.isConnected).toBe(true);
    await act(async () => requests.calls[0].reply(result('x', [])));
    expect(screen.queryByText('대상을 찾을 수 없습니다.')).toBeNull();
    expect(screen.getByRole('heading', { name: title })).toBe(heading);
    await user.click(screen.getByRole('button', { name: '닫기' }));
    expect(location.pathname).toBe('/tasks'); expect(new URLSearchParams(location.search).get('project')).toBe('A');
    expect(new URLSearchParams(location.search).get('q')).toBe('x');
    await waitFor(() => expect(requests.calls).toHaveLength(2));
    await act(async () => requests.calls[1].reply(result('x', [])));
  } finally { restore(); }
});
it('keeps a live list mounted beside server-only completed detail with equal ids in another source', async () => {
  const user = userEvent.setup(), f = fixture([task('same', { title: 'Live A' })], {
    serverTasks: [task('same', { project: 'B', title: 'Completed B', status: 'done' })],
  });
  const grid = await screen.findByRole('grid');
  await user.click(screen.getByRole('link', { name: 'Live A' })); await screen.findByRole('heading', { name: 'Live A' });
  await go('/task/g/same?project=A&source=B&from=tasks&view=status');
  await screen.findByRole('heading', { name: 'Completed B' }); expect(grid.isConnected).toBe(true);
  expect(f.store.getSnapshot().sources.B.tasks).toEqual([]);
  expect(screen.queryByRole('grid', { name: 'Task 보드' })).toBeNull();
  await user.click(within(screen.getByRole('region', { name: 'Task 상세' })).getByRole('button', { name: '닫기' }));
  expect(screen.getByRole('grid')).toBe(grid); expect(screen.getByRole('link', { name: 'Live A' })).toBeTruthy();
  expect(screen.queryByRole('link', { name: 'Completed B' })).toBeNull();
});
it.each(['Beta', '전체 프로젝트'])('resets filters and sort after hidden A to %s to A header selections, but not a plain round trip', async scope => {
  const user = userEvent.setup(); fixture(); const table = await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: '일시정지 1' }));
  await user.click(within(table).getByRole('button', { name: 'Task' }));
  await user.click(screen.getByRole('button', { name: 'Goal 필터' })); await user.keyboard('{ArrowDown}{Enter}{Escape}');
  await go('/settings'); await go('/tasks?project=A');
  expect(screen.getByRole('button', { name: /Goal 필터.*1개 선택/ }).getAttribute('aria-pressed')).toBe('true');
  await go('/?project=A');
  for (const name of [scope, 'Alpha']) {
    await user.click(screen.getByRole('button', { name: / 프로젝트$/ })); await user.click(await screen.findByRole('option', { name }));
  }
  await act(async () => history.back()); await waitFor(() => expect(new URLSearchParams(location.search).get('project')).toBe(scope === 'Beta' ? 'B' : ''));
  await act(async () => history.back()); await waitFor(() => expect(new URLSearchParams(location.search).get('project')).toBe('A'));
  await act(async () => history.back()); await screen.findByRole('grid');
  expect(screen.getByRole('grid')).toBe(table);
  expect(screen.getByRole('button', { name: 'Goal 필터' }).getAttribute('aria-pressed')).toBe('false');
  expect(screen.getByRole('button', { name: '일시정지 1' }).getAttribute('aria-pressed')).toBe('false');
  expect(within(table).getByRole('columnheader', { name: /Task/ }).getAttribute('aria-sort')).toBe('none');
});
it('moves row focus without navigation and opens detail once by Enter, current-row double-click or nested link', async () => {
  const restore = wide(), navigations: string[] = [];
  const navigated = () => { navigations.push(location.pathname); };
  window.addEventListener('theora:navigate', navigated);
  try {
    const user = userEvent.setup(); fixture(); await screen.findByRole('grid');
    const current = () => within(screen.getByRole('grid', { name: 'Task 보드' }));
    const row = current().getByRole('link', { name: 'Task active' }).closest('tr')!; row.focus();
    await user.keyboard('{ArrowDown}'); expect(location.pathname).toBe('/tasks'); expect(navigations).toEqual([]);
    await user.keyboard('{Enter}'); expect(location.pathname).toBe('/task/g/paused');
    await user.click(screen.getByRole('button', { name: '닫기' }));
    const returnedRow = current().getByRole('link', { name: 'Task active' }).closest('tr')!;
    expect(returnedRow.isConnected).toBe(true); expect(returnedRow).not.toBe(row); expect(row.isConnected).toBe(false);
    await user.dblClick(returnedRow); expect(location.pathname).toBe('/task/g/active');
    expect(await screen.findByRole('region', { name: 'Task 상세' })).toBeTruthy(); expect(screen.queryByRole('grid')).toBeNull();
    expect(navigations).toEqual(['/task/g/paused', '/tasks', '/task/g/active']);
    await user.click(screen.getByRole('button', { name: '닫기' }));
    await user.click(current().getByRole('link', { name: 'Task active' })); expect(location.pathname).toBe('/task/g/active');
    expect(navigations).toEqual(['/task/g/paused', '/tasks', '/task/g/active', '/tasks', '/task/g/active']);
  } finally { window.removeEventListener('theora:navigate', navigated); restore(); }
});
