import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, beforeEach, expect, it } from 'vitest';
import { Document as DOMDocument } from 'happy-dom';
import { applyLanguage, langCode, languages, t } from '../../app/language';
import { deferred } from '../../data/test-helpers';
import { at, first, group, mount, second, Server } from './test-helpers';

// Match the native Document relationship React Aria uses for focus-scope ownership.
const documentConstructor = window.Document;
beforeAll(() => { Object.defineProperty(window, 'Document', { configurable: true, value: DOMDocument }); });
afterAll(() => { Object.defineProperty(window, 'Document', { configurable: true, value: documentConstructor }); });
const language = { langCode, languages, t };
beforeEach(() => applyLanguage({ ...language, langCode: 'ko', t: (id, ...args) =>
  id.replace(/\{(\d+)\}/g, (_, index) => String(args[Number(index)] ?? '')) }));
afterEach(() => { applyLanguage(language); localStorage.clear(); window.history.replaceState(null, '', '/'); });
const goalRow = (title: string) => within(screen.getByRole('grid', { name: '작업 이력' })).getByText(title, { exact: true }).closest('tr')!;
const sortMark = (title: string) => screen.getByRole('button', { name: title }).closest('th')!.getAttribute('aria-sort');

it('shows collapsed independent Goal groups, whole-Goal completion and each Task merge/time, and preserves state through detail', async () => {
  const user = userEvent.setup();
  const { store, server } = mount();
  await screen.findByText('1–2 / 2 Goal');
  expect(document.querySelectorAll('tr[data-task]')).toHaveLength(0);
  const alpha = goalRow('Alpha Goal'), beta = goalRow('Beta Goal');
  expect(within(alpha).getByText('1/2').getAttribute('aria-label')).toBe('전체 2 / 완료 1');
  expect(alpha.querySelector('time')).toBeNull();
  expect(beta.querySelector('time')?.getAttribute('datetime')).toBe(new Date(second.updated_at!).toISOString());
  await user.click(within(alpha).getByRole('button'));
  await user.click(within(beta).getByRole('button', { name: /BE-10/ }));
  await user.click(screen.getByRole('rowheader', { name: 'Alpha Goal' }));
  expect(within(alpha).getByRole('button').getAttribute('aria-expanded')).toBe('false');
  await user.keyboard('{Enter}');
  expect(within(alpha).getByRole('button').getAttribute('aria-expanded')).toBe('true');
  const task = goalRow('Implementation');
  expect(within(task).getByText('0')).toBeTruthy();
  expect(within(task).getByText('—')).toBeTruthy();
  expect(task.querySelector('time')?.getAttribute('datetime')).toBe(new Date(at).toISOString());
  expect(within(goalRow('Final review')).getByText('0123456789ab')).toBeTruthy();
  expect(within(goalRow('Final review')).getByText('—')).toBeTruthy();
  await user.click(within(beta).getByRole('button', { name: /BE-10/ }));
  expect(screen.queryByText('Final review')).toBeNull();
  await user.click(screen.getByRole('rowheader', { name: 'Implementation' }));
  const detail = await screen.findByRole('region', { name: 'Task 상세' });
  await within(detail).findByRole('heading', { name: 'Implementation' });
  expect(new URLSearchParams(location.search).get('source')).toBe('A');
  expect(new URLSearchParams(location.search).get('from')).toBe('done');
  window.history.back();
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull());
  await within(screen.getByRole('grid', { name: '작업 이력' })).findByText('Implementation');
  expect(within(goalRow('Alpha Goal')).getByRole('button').getAttribute('aria-expanded')).toBe('true');
  server.data = { ...server.data, groups: [group(first, { goal_status: 'done', goal_done: 2, completed_at: second.updated_at })] };
  act(() => store.tables({ project: 'A', tables: ['tasks'] }));
  await waitFor(() => expect(goalRow('Alpha Goal').querySelector('time')?.getAttribute('datetime')).toBe(new Date(second.updated_at!).toISOString()));
  expect(goalRow('Implementation').querySelector('time')?.getAttribute('datetime')).toBe(new Date(at).toISOString());
  server.data = { ...server.data, groups: [group(first, { goal_status: 'closed', closed: true })] };
  act(() => store.tables({ project: 'A', tables: ['goals'] }));
  await screen.findByText('닫힘');
  expect(goalRow('Alpha Goal').querySelector('time')).toBeNull();
  server.data = { ...server.data, groups: [group(first, { goal_status: 'done', completed_at: '' })] };
  act(() => store.tables({ project: 'A', tables: ['goals'] }));
  await waitFor(() => expect(within(goalRow('Alpha Goal')).queryByText('1/2')).toBeNull());
  expect(goalRow('Alpha Goal').querySelector('time')).toBeNull();
});

it('switches Goal/Task views, retains separate column widths and exposes full times without opening the row', async () => {
  const user = userEvent.setup(); mount();
  await screen.findByText('1–2 / 2 Goal');
  const handle = screen.getByRole('slider', { name: /ID 열 너비/ });
  act(() => handle.focus()); await user.keyboard('{Shift>}{ArrowRight}{/Shift}');
  expect(localStorage.getItem('theora.table.done-goals')).toBeTruthy();
  expect(localStorage.getItem('theora.table.done')).toBeNull();
  await user.click(screen.getByRole('radio', { name: 'Task별' }));
  await screen.findByText('1–2 / 2 Task');
  expect(location.search).toContain('view=tasks');
  expect(document.querySelectorAll('tr[data-history-goal]')).toHaveLength(0);
  const row = goalRow('Implementation');
  expect(within(row).getByRole('link', { name: 'AL-2 · Alpha' }).getAttribute('href')).toBe('/goal/G-2?project=A');
  const time = row.querySelector('time')!.closest('button')!;
  await user.hover(time);
  expect((await screen.findByRole('tooltip')).textContent).toBe('2026-01-01 10:00 KST');
  await user.unhover(time);
  await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
  await user.keyboard('{Tab}');
  act(() => row.focus());
  await user.keyboard('{ArrowRight}{ArrowRight}{ArrowRight}{ArrowRight}{ArrowRight}{ArrowRight}');
  expect(document.activeElement).toBe(time);
  await screen.findByRole('tooltip');
  await user.keyboard('{Escape}');
  await user.click(time);
  expect(time.textContent).toContain('2026-01-01 10:00 KST');
  expect(location.pathname).toBe('/done');
  await user.click(within(row).getByRole('link', { name: 'AL-2 · Alpha' }));
  await screen.findByText('Workspace /goal/G-2');
});

it('sends three-state sorts, pages and search to the server, rejects stale responses, and keeps order out of URL/storage', async () => {
  const user = userEvent.setup(); const server = new Server();
  server.data = { ...server.data, total: 102, groups: Array.from({ length: 50 }, (_, index) => group({
    ...first, goal: `g-${index}`, goal_title: `History Goal ${index}`,
  })) };
  mount('/done', server); await screen.findByText('1–50 / 102 Goal');
  const attempt = screen.getByRole('button', { name: '시도' });
  for (const [sort, dir] of [['attempt', 'desc'], ['attempt', 'asc'], ['completed', 'desc']]) {
    const count = server.reads().length;
    await user.click(attempt);
    await waitFor(() => expect(server.reads()).toHaveLength(count + 1));
    expect(server.query().get('sort')).toBe(sort); expect(server.query().get('dir')).toBe(dir);
  }
  expect(sortMark('완료')).toBe('descending');
  for (const dir of ['desc', 'asc', 'desc', 'desc', 'asc']) {
    await user.click(screen.getByRole('button', { name: '완료' }));
    await waitFor(() => expect(server.query().get('dir')).toBe(dir));
  }
  await user.click(screen.getByRole('button', { name: '다음' }));
  await screen.findByText('51–100 / 102 Goal');
  await user.click(screen.getByRole('button', { name: '이전' }));
  await screen.findByText('1–50 / 102 Goal');
  const slow = deferred<Response>(); server.gate = slow;
  await user.click(screen.getByRole('button', { name: '제목' }));
  await waitFor(() => expect(server.query().get('sort')).toBe('task'));
  server.data = { ...server.data, total: 1, groups: [group({ ...first, goal_title: 'Latest response' })] };
  await user.click(screen.getByRole('button', { name: 'ID' }));
  await screen.findByText('Latest response');
  await act(async () => slow.resolve(new Response(JSON.stringify({ ...server.data, groups: [group(first)] }))));
  expect(screen.queryByText('Alpha Goal')).toBeNull();
  expect(sortMark('ID')).toBe('ascending');
  await user.type(screen.getByRole('searchbox', { name: '검색' }), 'needle');
  await waitFor(() => expect(server.query().get('q')).toBe('needle'));
  expect(new URLSearchParams(location.search).has('sort')).toBe(false);
  expect(Object.keys(localStorage).every(key => !/(sort|filter)/i.test(key))).toBe(true);
});

it('keeps multi-Goal filtering, missing selected values, menu focus and empty-result clearing through SSE', async () => {
  const user = userEvent.setup(); const fixture = new Server(); fixture.data.total = 52;
  const { server, store } = mount('/done?view=tasks&page=2', fixture);
  await screen.findByText('51–52 / 52 Task');
  await user.click(screen.getByRole('button', { name: 'Goal 필터' }));
  const input = screen.getByRole('combobox', { name: 'Goal 필터 값 찾기' });
  await waitFor(() => expect(document.activeElement).toBe(input));
  await user.type(input, 'bEtA'); await user.keyboard('{ArrowDown}{Enter}');
  await waitFor(() => expect(server.query().getAll('goal')).toEqual(['B/G-10']));
  expect(server.query().get('page')).toBe('1');
  await user.clear(input); await user.type(input, 'Alpha'); await user.keyboard('{ArrowDown}{Enter}');
  await waitFor(() => expect(new Set(server.query().getAll('goal'))).toEqual(new Set(['B/G-10', 'A/G-2'])));
  server.data = { ...server.data, goal_options: [{ value: 'A/G-2', label: 'AL-2 | Alpha Goal', count: 1 }] };
  await user.clear(input); act(() => store.tables({ project: 'B', tables: ['tasks'] }));
  const beta = await screen.findByRole('option', { name: /BE-10/ });
  await waitFor(() => expect(within(beta).getByText('0')).toBeTruthy());
  expect(beta.getAttribute('aria-selected')).toBe('true'); expect(document.activeElement).toBe(input);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Goal 필터 · 2개 선택' })));
  await user.click(screen.getByRole('button', { name: 'Goal 필터 · 2개 선택' }));
  await user.click(screen.getByRole('button', { name: '지우기' })); await user.keyboard('{Escape}');
  await waitFor(() => expect(server.query().getAll('goal')).toEqual([]));
  server.data = { ...server.data, rows: [], groups: [], total: 0 };
  await user.type(screen.getByRole('searchbox', { name: '검색' }), 'absent');
  await screen.findByText('일치하는 Task가 없습니다.');
  await user.click(screen.getByRole('button', { name: '필터 지우기' }));
  await screen.findByText('완료한 Task가 없습니다.');
  expect(new URLSearchParams(location.search).has('goal')).toBe(false);
});

it('keeps sort and Goal filter across non-selection screens without re-fetching, and resets on a real selection change', async () => {
  const user = userEvent.setup(); const { server } = mount('/done?project=A'); await screen.findByText('1–2 / 2 Goal');
  await user.click(screen.getByRole('button', { name: '시도' }));
  await user.click(screen.getByRole('button', { name: 'ID 필터' }));
  await user.keyboard('{ArrowDown}{Enter}{Escape}');
  await screen.findByRole('button', { name: 'ID 필터 · 1개 선택' });
  const readsBefore = server.reads().length;
  for (const path of ['/settings', '/projects', '/compare', '/inbox', '/usage', '/task/G-1/T-1?source=A&from=tasks']) {
    await act(async () => { history.pushState({}, '', path); window.dispatchEvent(new PopStateEvent('popstate')); });
    await act(async () => { history.pushState({}, '', '/done?project=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
    await screen.findByText('1–2 / 2 Goal');
    expect(sortMark('시도')).toBe('descending');
    expect(screen.getByRole('button', { name: 'ID 필터 · 1개 선택' })).toBeTruthy();
  }
  expect(server.reads()).toHaveLength(readsBefore);
});

it('resets sort/filter on A → B → A and all → A → all but preserves them across detail and view changes', async () => {
  const user = userEvent.setup(); mount('/done?project=A', undefined, { sidebarCollapsed: false }); await screen.findByText('1–2 / 2 Goal');
  await user.click(screen.getByRole('button', { name: '시도' }));
  await user.click(screen.getByRole('button', { name: 'ID 필터' }));
  await user.keyboard('{ArrowDown}{Enter}{Escape}');
  await screen.findByRole('button', { name: 'ID 필터 · 1개 선택' });
  await user.click(screen.getByRole('radio', { name: 'Task별' }));
  await screen.findByText('Implementation');
  await user.click(screen.getByRole('rowheader', { name: 'Implementation' }));
  await within(await screen.findByRole('region', { name: 'Task 상세' })).findByRole('heading', { name: 'Implementation' });
  window.history.back();
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull());
  await within(screen.getByRole('grid', { name: '작업 이력' })).findByText('Implementation');
  await user.click(screen.getByRole('radio', { name: 'Goal별' }));
  await screen.findByRole('button', { name: 'ID 필터 · 1개 선택' });
  expect(sortMark('시도')).toBe('descending');
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const selectProject = async (from: string, to: string) => {
    const heading = nav.querySelector<HTMLElement>('.astryx-side-nav-heading')!;
    expect(within(heading).getByText(from)).toBeTruthy();
    const trigger = within(heading).getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
    trigger.focus();
    await user.keyboard('{Enter}');
    await waitFor(() => expect(trigger.getAttribute('aria-expanded')).toBe('true'));
    const items = screen.getAllByRole('menuitem');
    const index = items.findIndex(item => item.textContent?.includes(to));
    expect(index).toBeGreaterThanOrEqual(0);
    await user.keyboard(`${'{ArrowDown}'.repeat(index)}{Enter}`);
  };
  for (const [from, to] of [['Alpha', 'Beta'], ['Beta', 'Alpha']]) {
    await selectProject(from, to);
    await screen.findByRole('button', { name: 'ID 필터' });
  }
  expect(sortMark('완료')).toBe('descending');
  await selectProject('Alpha', '전체 프로젝트');
  await user.click(screen.getByRole('button', { name: '시도' }));
  for (const [from, to] of [['전체 프로젝트', 'Alpha'], ['Alpha', '전체 프로젝트']]) {
    await selectProject(from, to);
  }
  expect(sortMark('완료')).toBe('descending');
});

it('navigates a long Goal filter with Home/End and keeps virtual focus and selection on the final option', async () => {
  const user = userEvent.setup(); const server = new Server();
  server.data = { ...server.data, goal_options: Array.from({ length: 30 }, (_, index) => ({
    value: `A/goal-${index}`, label: `Goal ${index}`, count: index + 1,
  })) };
  mount('/done?view=tasks', server); await screen.findByText('1–2 / 2 Task');
  const trigger = screen.getByRole('button', { name: 'Goal 필터' }); await user.click(trigger);
  const input = screen.getByRole('combobox', { name: 'Goal 필터 값 찾기' });
  await user.keyboard('{ArrowDown}{End}');
  const last = screen.getByRole('option', { name: 'Goal 29' });
  await waitFor(() => expect(input.getAttribute('aria-activedescendant')).toBe(last.id));
  await user.keyboard('{Enter}');
  await waitFor(() => expect(server.query().getAll('goal')).toEqual(['A/goal-29']));
  await user.keyboard('{Home}');
  const first = screen.getByRole('option', { name: 'Goal 0' });
  await waitFor(() => expect(input.getAttribute('aria-activedescendant')).toBe(first.id));
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(trigger));
});

it.each(['', 'invalid', '0001-01-01T00:00:00Z'])('does not invent completion metadata for timestamp %s', async updated_at => {
  const server = new Server(); server.data = { ...server.data, rows: [{ ...first, updated_at }] };
  mount('/done?view=done', server); await screen.findByText('Implementation');
  const row = goalRow('Implementation');
  expect(row.querySelector('time')).toBeNull();
  expect(row.querySelector('[data-column="completed"]')?.textContent).toBe('—');
  expect(within(row).getByText('0')).toBeTruthy();
});

it('distinguishes initial/refresh errors, partial sources and healthy empty results, and pauses hidden reads', async () => {
  const user = userEvent.setup(); const server = new Server(); server.failure = 'history offline';
  const { store } = mount('/done?project=A', server);
  await screen.findByText('history offline'); expect(screen.queryByText('완료한 Task가 없습니다.')).toBeNull();
  server.failure = ''; await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await screen.findByText('Alpha Goal');
  server.failure = 'refresh offline'; act(() => store.tables({ project: 'A', tables: ['tasks'] }));
  await screen.findByText('refresh offline'); expect(screen.getByText('Alpha Goal')).toBeTruthy();
  expect(screen.getByRole('button', { name: /^마지막 확인/ })).toBeTruthy();
  server.failure = ''; server.data = { ...server.data, partial: true, projects: [{ id: 'A', name: 'Alpha', error: 'db locked' }],
    registry_error: 'registry offline', rows: [], groups: [], total: 0 };
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await screen.findAllByText('일부 프로젝트 조회 불가: registry offline · Alpha: db locked');
  expect(screen.queryByText('완료한 Task가 없습니다.')).toBeNull();
  const count = server.reads().length;
  act(() => { store.setVisible(false); store.tables({ project: 'A', tables: ['tasks'] }); });
  expect(server.reads()).toHaveLength(count);
  server.data = { ...server.data, partial: false, registry_error: '', projects: [] };
  act(() => store.setVisible(true));
  await screen.findByText('완료한 Task가 없습니다.'); expect(server.reads()).toHaveLength(count + 1);
});

it('keeps the refresh-error notice and its rows through the follow-up round instead of flickering', async () => {
  const server = new Server(), followUp = deferred<Response>();
  const { store } = mount('/done?project=A', server);
  await screen.findByText('Alpha Goal');
  server.failure = 'history offline';
  act(() => store.tables({ project: 'A', tables: ['tasks'] }));
  await screen.findByText('history offline');
  // A second signal starts the retry round; the failure must stay visible while it runs.
  server.failure = '';
  server.gate = followUp;
  act(() => store.tables({ project: 'A', tables: ['tasks'] }));
  await waitFor(() => expect(server.reads()).toHaveLength(3));
  expect(screen.getByText('history offline')).toBeTruthy();
  expect(screen.getByText('Alpha Goal')).toBeTruthy();
  await act(async () => followUp.resolve(Response.json(server.data)));
  await waitFor(() => expect(screen.queryByText('history offline')).toBeNull());
  expect(screen.getByText('Alpha Goal')).toBeTruthy();
});

it('does not abort an in-flight history read on SSE bursts and runs one follow-up round', async () => {
  const server = new Server(), firstRead = deferred<Response>(), secondRead = deferred<Response>();
  server.gate = firstRead;
  const { store } = mount('/done?project=A', server);
  await waitFor(() => expect(server.reads()).toHaveLength(1));
  act(() => {
    store.tables({ project: 'A', tables: ['tasks'] });
    store.tables({ project: 'A', tables: ['goals'] });
  });
  expect(server.reads()).toHaveLength(1);
  expect(server.signals[0]?.aborted).toBe(false);
  server.gate = secondRead;
  await act(async () => firstRead.resolve(Response.json({ ...server.data, groups: [group({ ...first, goal_title: 'First History' })], total: 1 })));
  expect(await screen.findByText('First History')).toBeTruthy();
  expect(server.reads()).toHaveLength(2);
  await act(async () => secondRead.resolve(Response.json({ ...server.data, groups: [group({ ...first, goal_title: 'Follow-up History' })], total: 1 })));
  expect(await screen.findByText('Follow-up History')).toBeTruthy();
  expect(server.reads()).toHaveLength(2);
  act(() => { store.tables({ project: 'A', tables: ['runs', 'events', 'usage'] }); });
  expect(server.reads()).toHaveLength(2);
});

it('repaints updated history rows while keeping an in-progress column resize width until commit', async () => {
  const server = new Server();
  const { store } = mount('/done?project=A', server);
  await screen.findByText('Alpha Goal');
  const handle = screen.getByRole('slider', { name: /ID 열 너비/ }) as HTMLInputElement;
  const resizer = handle.parentElement!;
  const before = Number(handle.value);
  const pointer = (type: string, target: Document | Element, x: number) => {
    const event = new PointerEvent(type, { pointerId: 1, pointerType: 'mouse', button: 0, bubbles: true, clientX: x });
    Object.defineProperties(event, { pageX: { value: x }, pageY: { value: 0 } });
    fireEvent(target, event);
  };
  pointer('pointerdown', resizer, 100);
  pointer('pointermove', document, 150);
  expect(Number(handle.value)).toBe(before + 50);

  server.data = { ...server.data, groups: [group({ ...first, goal_title: 'Updated During Resize' })], total: 1 };
  act(() => store.tables({ project: 'A', tables: ['tasks'] }));
  await screen.findByText('Updated During Resize');
  expect(Number((screen.getByRole('slider', { name: /ID 열 너비/ }) as HTMLInputElement).value)).toBe(before + 50);

  pointer('pointerup', document, 150);
  expect(Number((screen.getByRole('slider', { name: /ID 열 너비/ }) as HTMLInputElement).value)).toBe(before + 50);
  expect(JSON.parse(localStorage.getItem('theora.table.done-goals')!).goal).toBe(before + 50);
});
