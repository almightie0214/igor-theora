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
    const user = userEvent.setup(); const f = fixture(undefined, { path, beta: [task('T-1', { project: 'B', title: 'Foreign Task' })] });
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
    await user.click(row); expect(location.pathname).toBe('/task/G-7/T-1'); expect(new URLSearchParams(location.search).has('goal')).toBe(false);
    await user.click(await screen.findByRole('button', { name: '답변 · 지시' }));
    const draftA = screen.getByRole('textbox', { name: '답변 · 지시' }); await user.type(draftA, 'A draft');
    act(() => f.store.rows({ source: 'A', tasks: [{ ...defaultTasks()[0], stage: 'review' }] }));
    expect(document.activeElement).toBe(draftA); expect((draftA as HTMLTextAreaElement).value).toBe('A draft');
    await go('/task/G-7/T-1?project=A&source=B&from=tasks&view=status');
    await screen.findByRole('heading', { name: 'Foreign Task' });
    const draftB = screen.getByRole('textbox', { name: '답변 · 지시' });
    expect((draftB as HTMLTextAreaElement).value).toBe(''); await user.type(draftB, 'B draft');
    await user.click(screen.getByRole('button', { name: '닫기' }));
    expect(screen.getByRole('grid')).toBe(grid); expect(box.scrollTop).toBe(81);
    expect(current().getByRole('button', { name: /Goal 필터.*1개 선택/ }).getAttribute('aria-pressed')).toBe('true');
    expect(current().getByRole('button', { name: '막힘 1' }).getAttribute('aria-expanded')).toBe('false');
    expect(within(grid).getByRole('columnheader', { name: /Task/ }).getAttribute('aria-sort')).toBe('ascending');
    await go('/task/G-7/T-1?project=A&source=A&from=tasks&view=status');
    expect(screen.getByRole('textbox', { name: '답변 · 지시' })).toBe(draftA); expect((draftA as HTMLTextAreaElement).value).toBe('A draft');
    await go('/task/G-7/T-1?project=A&source=B&from=tasks&view=status');
    expect(screen.getByRole('textbox', { name: '답변 · 지시' })).toBe(draftB); expect((draftB as HTMLTextAreaElement).value).toBe('B draft');
    await user.click(screen.getByRole('button', { name: '닫기' }));
    const returnedRow = screen.getByRole('link', { name: 'Task active' }).closest('tr')!;
    await user.click(returnedRow); expect(location.pathname).toBe('/task/G-7/T-1');
    await user.click(screen.getByRole('button', { name: '닫기' }));
    const keyboardRow = screen.getByRole('link', { name: 'Task active' }).closest('tr')!;
    keyboardRow.focus(); await user.keyboard('{Enter}'); expect(location.pathname).toBe('/task/G-7/T-1');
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
it.each(['row', 'title', 'menu'] as const)('keeps the opener row mounted beside side detail and restores focus and scroll on close (opened by %s)', async method => {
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
    await screen.findByRole('region', { name: 'Task 상세' });
    expect(screen.getByRole('grid')).toBe(table);
    expect(original.isConnected).toBe(true);
    expect(original.getAttribute('aria-selected')).toBe('true');
    await user.click(await screen.findByRole('button', { name: '닫기' }));
    const current = screen.getByRole('link', { name: 'Task active' }).closest('tr')!;
    expect(current).toBe(original);
    await waitFor(() => expect(current.contains(document.activeElement)).toBe(true)); expect(box.scrollTop).toBe(93);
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
    await user.click(within(detail).getByRole('button', { name: '뒤로' }));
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
  expect(within(grid).getByRole('link', { name: 'Alpha' }).getAttribute('href')).toBe('/goal/G-7?project=A');
  await go('/'); expect(screen.queryByRole('grid')).toBeNull();
});
it.each(['initial', 'refresh'] as const)('resumes %s search through RegisteredScreens leave and same-address revisit without a new SSE signal', async phase => {
  const requests = new Requests(), path = '/tasks?project=A&q=needle';
  const f = fixture([task()], { path, fetch: requests.fetch, projects: [{ id: 'A', name: 'Alpha' }] });
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  if (phase === 'refresh') {
    await act(async () => requests.calls[0].reply(result('needle', [task()])));
    await screen.findByText('Task T-1'); act(() => f.store.tables({ project: 'A', tables: ['tasks'] }));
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
it.each(['A', 'B'])('replaces in-flight same-query search on detail open/close for source %s and ignores cancelled late replies', async source => {
  const requests = new Requests(), restore = wide(), user = userEvent.setup();
  try {
    const title = source === 'A' ? 'Local existing Task' : 'Foreign existing Task';
    fixture([task('T-10', { title: 'Local existing Task' })], { beta: [task('T-10', { project: 'B', title: 'Foreign existing Task' })], fetch: requests.fetch });
    await screen.findByRole('grid');
    await user.type(screen.getByRole('searchbox'), 'x');
    await waitFor(() => expect(requests.calls).toHaveLength(1));
    await go(`/task/G-7/T-10?project=A&source=${source}&from=tasks&view=status&q=x`);
    const heading = await screen.findByRole('heading', { name: title });
    expect(screen.queryByText('대상을 찾을 수 없습니다.')).toBeNull();
    expect(requests.calls[0].init.signal?.aborted).toBe(true); expect(heading.isConnected).toBe(true);
    await waitFor(() => expect(requests.calls).toHaveLength(2));
    await act(async () => requests.calls[0].reply({ error: 'cancelled open failure' }, 500));
    expect(screen.queryByText(/cancelled open failure/)).toBeNull();
    expect(screen.queryByText('대상을 찾을 수 없습니다.')).toBeNull();
    expect(screen.getByRole('heading', { name: title })).toBe(heading);
    await user.click(screen.getByRole('button', { name: '닫기' }));
    expect(location.pathname).toBe('/tasks'); expect(new URLSearchParams(location.search).get('project')).toBe('A');
    expect(new URLSearchParams(location.search).get('q')).toBe('x');
    expect(requests.calls[1].init.signal?.aborted).toBe(true);
    await waitFor(() => expect(requests.calls).toHaveLength(3));
    await act(async () => requests.calls[1].reply(result('x', [task('stale', { title: 'Stale cancelled hit' })])));
    expect(screen.queryByText('Stale cancelled hit')).toBeNull();
    await act(async () => requests.calls[2].reply(result('x', [])));
  } finally { restore(); }
});
it('keeps a live list mounted beside server-only completed detail with equal ids in another source', async () => {
  const restore = wide();
  try {
    const user = userEvent.setup(), f = fixture([task('T-10', { title: 'Live A' })], {
      serverTasks: [task('T-10', { project: 'B', title: 'Completed B', status: 'done' })],
    });
    const grid = await screen.findByRole('grid');
    await user.click(screen.getByRole('link', { name: 'Live A' })); await screen.findByRole('heading', { name: 'Live A' });
    await go('/task/G-7/T-10?project=A&source=B&from=tasks&view=status');
    await screen.findByRole('heading', { name: 'Completed B' }); expect(grid.isConnected).toBe(true);
    expect(f.store.getSnapshot().sources.B.tasks).toEqual([]);
    expect(screen.getByRole('grid', { name: 'Task 보드' })).toBe(grid);
    await user.click(within(screen.getByRole('region', { name: 'Task 상세' })).getByRole('button', { name: '닫기' }));
    expect(screen.getByRole('grid')).toBe(grid); expect(screen.getByRole('link', { name: 'Live A' })).toBeTruthy();
    expect(screen.queryByRole('link', { name: 'Completed B' })).toBeNull();
  } finally { restore(); }
});
it.each(['Beta', '전체 프로젝트'])('resets filters and sort after hidden A to %s to A sidebar selections, but not a plain round trip', async scope => {
  const user = userEvent.setup(); fixture(); const table = await screen.findByRole('grid');
  await user.click(screen.getByRole('button', { name: '일시정지 1' }));
  await user.click(within(table).getByRole('button', { name: 'Task' }));
  await user.click(screen.getByRole('button', { name: 'Goal 필터' })); await user.keyboard('{ArrowDown}{Enter}{Escape}');
  await go('/settings'); await go('/tasks?project=A');
  expect(screen.getByRole('button', { name: /Goal 필터.*1개 선택/ }).getAttribute('aria-pressed')).toBe('true');
  await go('/?project=A');
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const heading = nav.querySelector<HTMLElement>('.astryx-side-nav-heading')!;
  expect(within(heading).getByText('Alpha')).toBeTruthy();
  for (const name of [scope, 'Alpha']) {
    const trigger = within(heading).getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
    trigger.focus();
    await user.keyboard('{Enter}');
    await waitFor(() => expect(trigger.getAttribute('aria-expanded')).toBe('true'));
    const menu = screen.getByRole('menu', { name: 'Theora' });
    expect(within(menu).getByRole('menuitem', { name })).toBeTruthy();
    const steps = name === '전체 프로젝트' ? '' : name === 'Alpha' ? '{ArrowDown}' : '{ArrowDown}{ArrowDown}';
    await user.keyboard(`${steps}{Enter}`);
    expect(within(heading).getByText(name)).toBeTruthy();
  }
  await act(async () => history.back()); await waitFor(() => expect(new URLSearchParams(location.search).get('project')).toBe(scope === 'Beta' ? 'B' : ''));
  await act(async () => history.back()); await waitFor(() => expect(new URLSearchParams(location.search).get('project')).toBe('A'));
  await act(async () => history.back()); await screen.findByRole('grid');
  expect(screen.getByRole('grid')).toBe(table);
  expect(screen.getByRole('button', { name: 'Goal 필터' }).getAttribute('aria-pressed')).toBe('false');
  expect(screen.getByRole('button', { name: '일시정지 1' }).getAttribute('aria-pressed')).toBe('false');
  expect(within(table).getByRole('columnheader', { name: /Task/ }).getAttribute('aria-sort')).toBe('none');
});
it('toggles side detail on same-row re-click and repeated Enter, switches on another row, and expands/collapses wide detail with inert list', async () => {
  const restore = wide(), navigations: string[] = [];
  const navigated = () => { navigations.push(location.pathname); };
  window.addEventListener('theora:navigate', navigated);
  try {
    const user = userEvent.setup(); fixture(); const table = await screen.findByRole('grid');
    const current = () => within(screen.getByRole('grid', { name: 'Task 보드' }));
    const activeRow = () => current().getByRole('link', { name: 'Task active' }).closest('tr')!;
    const pausedRow = () => current().getByRole('link', { name: 'Task paused' }).closest('tr')!;

    // Arrow moves focus without navigation; Enter opens side detail beside the visible grid; second Enter closes it.
    activeRow().focus();
    await user.keyboard('{ArrowDown}'); expect(location.pathname).toBe('/tasks'); expect(navigations).toEqual([]);
    await user.keyboard('{Enter}'); expect(location.pathname).toBe('/task/G-7/T-2');
    await screen.findByRole('heading', { name: 'Task paused' });
    expect(screen.getByRole('grid', { name: 'Task 보드' })).toBe(table);
    expect(pausedRow().getAttribute('aria-selected')).toBe('true');
    await user.keyboard('{Enter}');
    expect(location.pathname).toBe('/tasks');
    expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull();
    expect(pausedRow().getAttribute('aria-selected')).toBe('false');

    // Click opens detail, another row switches detail, re-clicking the selected row closes detail.
    await user.click(activeRow());
    await screen.findByRole('heading', { name: 'Task active' });
    expect(activeRow().getAttribute('aria-selected')).toBe('true');
    await user.click(pausedRow());
    await screen.findByRole('heading', { name: 'Task paused' });
    expect(pausedRow().getAttribute('aria-selected')).toBe('true');
    expect(activeRow().getAttribute('aria-selected')).toBe('false');
    await user.click(pausedRow());
    expect(location.pathname).toBe('/tasks');
    expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull();

    // Nested title link opens once and re-clicking it toggles close; wide expand makes the list inert and collapse restores it.
    await user.click(current().getByRole('link', { name: 'Task active' }));
    const detail = await screen.findByRole('region', { name: 'Task 상세' });
    expect(location.pathname).toBe('/task/G-7/T-1');
    await user.click(within(detail).getByRole('button', { name: '확대' }));
    expect(table.closest('[inert]')).toBeTruthy();
    await user.click(within(detail).getByRole('button', { name: '축소' }));
    expect(table.closest('[inert]')).toBeNull();
    await user.click(within(detail).getByRole('button', { name: '닫기' }));
    await waitFor(() => expect(activeRow().contains(document.activeElement)).toBe(true));
  } finally { window.removeEventListener('theora:navigate', navigated); restore(); }
});

it('opens direct and workspace Task URLs in Goal workspace while keeping from=tasks Task URLs beside the board on reload', async () => {
  const restore = wide();
  try {
    const direct = fixture(undefined, { path: '/task/G-7/T-1?project=A&source=A' });
    await screen.findByRole('heading', { name: 'Task active' });
    expect(screen.getByRole('main', { name: 'Goal 작업 공간' })).toBeTruthy();
    expect(screen.queryByRole('grid', { name: 'Task 보드' })).toBeNull();
    direct.unmount();

    const reloaded = fixture(undefined, { path: '/task/G-7/T-1?project=A&source=A&from=tasks&view=status' });
    await screen.findByRole('heading', { name: 'Task active' });
    expect(screen.getByRole('grid', { name: 'Task 보드' })).toBeTruthy();
    expect(screen.queryByRole('main', { name: 'Goal 작업 공간' })).toBeNull();
    reloaded.unmount();
  } finally { restore(); }
});
