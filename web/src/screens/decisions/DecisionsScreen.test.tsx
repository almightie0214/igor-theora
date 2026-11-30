import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, beforeAll, beforeEach, expect, it } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { deferred } from '../../data/test-helpers';
import { language } from '../board/test-helpers';
import boardRoute from '../board/route';
import { makeGoalDetail, makeTaskDetail } from '../detail/detail-test-fixture';
import workspaceRoute from '../workspace/route';
import { readFixture } from '../workspace/test-harness';
import decisionsRoute from './route';
import type { DecisionView } from './types';

const rectDescriptor = Object.getOwnPropertyDescriptor(HTMLDivElement.prototype, 'getBoundingClientRect');
const readRect = HTMLDivElement.prototype.getBoundingClientRect;
beforeAll(() => {
  Object.defineProperty(HTMLDivElement.prototype, 'getBoundingClientRect', {
    configurable: true,
    value: function (this: HTMLDivElement) {
      if (this.matches('.shell-panels')) return DOMRect.fromRect({ width: 1440, height: 900 });
      return readRect.call(this);
    },
  });
});
afterAll(() => {
  if (rectDescriptor) Object.defineProperty(HTMLDivElement.prototype, 'getBoundingClientRect', rectDescriptor);
  else Reflect.deleteProperty(HTMLDivElement.prototype, 'getBoundingClientRect');
});

type FixtureDecision = DecisionView & { responseText?: string };

function makeDecision(seq: string | number, extra: Partial<FixtureDecision> = {}): FixtureDecision {
  const id = String(seq);
  return {
    seq: id, project: 'A', goal: 'G-1', task: 'T-1',
    goal_title: 'Goal 전문', task_title: 'Task 전문',
    situation: `상황 ${id}`, choice: `선택 ${id}`, verdict: 'ok',
    at: '2026-10-15T12:00:00Z', run_id: '1', attempt: 1, round: 1,
    reason: `D 전문 ${id}`, paths: [], advice: [], responses: [], questions: [],
    response_status: 'unrecorded', question_status: 'unlinked',
    ...extra,
  };
}

function initialDecisions(count = 50): FixtureDecision[] {
  return [
    makeDecision('9007199254740993'),
    makeDecision('9007199254740992'),
    ...Array.from({ length: count }, (_, i) => makeDecision(100 - i, {
      verdict: i % 2 ? 'redirect' : 'ok',
      responseText: i === 0 ? '응답에만 있는 말' : '',
    })),
    makeDecision(48, { goal: 'G-2', responseText: '응답에만 있는 말' }),
  ];
}

function createDecisionsFixture(path = '/decisions?project=A', count = 50) {
  history.replaceState({}, '', path);
  window.innerWidth = 1440;
  let allA = initialDecisions(count);
  const bRows = [makeDecision(8, { project: 'B', choice: '외부 선택' })];
  const details = new Map<string, FixtureDecision>([
    ['A/51', makeDecision(51, { source_decision: '52', task_chat: '7' })],
    ['A/52', makeDecision(52)],
    ['A/55', makeDecision(55, { task: 'T-2' })],
    ['A/100', makeDecision(100)],
  ]);
  const calls: { method: string; path: string; signal?: AbortSignal | null }[] = [];
  let listOverride: ((url: URL) => Promise<Response>) | null = null;
  let taskDecisionOverride: ((url: URL) => Promise<Response>) | null = null;

  const tasks = Object.fromEntries(['A', 'B'].flatMap(project => ['T-1', 'T-2'].map(id => [
    `${project}/G-1/${id}`, makeTaskDetail(project, 'G-1', id, { title: `${project} Task ${id}` }),
  ])));
  const goals = Object.fromEntries(['A', 'B'].map(project => [
    `${project}/G-1`, makeGoalDetail(project, 'G-1', { title: `${project} Goal`, tasks: [tasks[`${project}/G-1/T-1`]] }),
  ]));

  const defaultList = (url: URL): Response => {
    const q = url.searchParams;
    const project = q.get('project') ?? '';
    if (project === 'missing') return Response.json({ error: '등록 출처 없음' }, { status: 400 });
    const search = (q.get('q') ?? '').toLowerCase();
    const number = Number(q.get('page') ?? 1);
    const goal = q.get('goal') ?? '';
    const task = q.get('task') ?? '';
    const verdict = q.get('verdict') ?? '';
    const source = project === 'B' ? bRows : allA;
    const filtered = source.filter(row =>
      (!goal || row.goal === goal)
      && (!task || row.task === task)
      && (!verdict || row.verdict === verdict)
      && (!search || [row.situation, row.choice, row.responseText ?? ''].join('\n').toLowerCase().includes(search)),
    );
    return Response.json({
      project,
      rows: filtered.slice((number - 1) * 50, number * 50),
      page: number,
      total: filtered.length,
      goal_options: ['G-1', 'G-2'],
    });
  };

  const replyDecisions = (url: URL, project: string): Promise<Response> | Response => {
    if (url.pathname === '/api/decisions') {
      const override = url.searchParams.has('task') ? taskDecisionOverride : listOverride;
      return override ? override(url) : defaultList(url);
    }
    if (taskDecisionOverride) return taskDecisionOverride(url);
    const seq = url.pathname.slice('/api/decision/'.length);
    return Response.json(details.get(`${project}/${seq}`) ?? makeDecision(seq, { project }));
  };

  const f = readFixture(async (reqPath, init) => {
    calls.push({ method: init.method ?? 'GET', path: reqPath, signal: init.signal });
    const url = new URL(reqPath, 'http://fixture');
    const project = url.searchParams.get('project') ?? 'A';
    if (url.pathname === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] });
    if (url.pathname === '/api/settings') return Response.json({ roles: {}, models: {} });
    if (url.pathname === '/api/design') return Response.json({ chats: [{ id: 7, project: 'A', title: 'Goal Room', goal: 'G-1' }], projects: [{ id: 'A' }, { id: 'B' }] });
    if (url.pathname.startsWith('/api/design/')) return Response.json({ chat: { id: 7, project, title: 'Goal Room', goal: 'G-1' }, turns: [], drafts: [] });
    if (url.pathname.startsWith('/api/goal/')) return Response.json(goals[`${project}/${url.pathname.slice('/api/goal/'.length)}`]);
    if (url.pathname.startsWith('/api/task/')) return Response.json(tasks[`${project}/${url.pathname.slice('/api/task/'.length)}`]);
    if (url.pathname === '/api/decisions' || url.pathname.startsWith('/api/decision/')) return replyDecisions(url, project);
    return Response.json({ error: `unexpected ${reqPath}` }, { status: 404 });
  });

  for (const project of ['A', 'B']) {
    f.seed(project, {
      project: { id: project, name: project === 'A' ? 'Alpha' : 'Beta', prefix: project },
      goals: [goals[`${project}/G-1`]],
      tasks: [tasks[`${project}/G-1/T-1`]],
      execution: { available: true, generation: 1 },
    });
  }

  const settingsStub = { name: 'settings', paths: ['/settings/gestures'], Screen: () => <main><h1>Gestures</h1></main> };
  render(<f.Wrapper><RoutedApp routes={[decisionsRoute, workspaceRoute, boardRoute, settingsStub]} /></f.Wrapper>);
  act(() => window.dispatchEvent(new Event('resize')));

  return {
    ...f,
    calls,
    user: userEvent.setup(),
    setListOverride: (fn: ((url: URL) => Promise<Response>) | null) => { listOverride = fn; },
    setTaskDecisionOverride: (fn: ((url: URL) => Promise<Response>) | null) => { taskDecisionOverride = fn; },
    setDetail: (project: string, item: FixtureDecision) => { details.set(`${project}/${item.seq}`, item); },
    updateA: (fn: (rows: FixtureDecision[]) => FixtureDecision[]) => { allA = fn(allA); },
    listReads: () => calls.filter(call => call.path.startsWith('/api/decisions?') && !new URL(call.path, 'http://fixture').searchParams.has('task')),
  };
}

function decisionRowIds() {
  const grid = screen.getByRole('grid', { name: '결정' });
  return [...grid.querySelectorAll<HTMLElement>('tbody tr[data-key]')].map(row => row.dataset.key ?? '');
}

beforeEach(() => {
  language();
  localStorage.clear();
  window.innerWidth = 1440;
});

it('opens single-source /decisions, marks Task active in navigation, and sorts full 64-bit decimal D seqs in 3 states', async () => {
  const f = createDecisionsFixture('/tasks?project=', 5);
  const { user } = f;

  act(() => {
    window.history.pushState({}, '', '/decisions');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  expect(location.pathname).toBe('/decisions');
  const taskNav = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('link', { name: /^Task(?: ·|$)/ });
  expect(taskNav.getAttribute('aria-current')).toBe('page');
  await waitFor(() => expect(decisionRowIds()).toHaveLength(8));
  expect(screen.getByText('정렬은 현재 페이지 안에만 적용됩니다.')).toBeTruthy();

  const nav = screen.getByRole('navigation', { name: '탐색' });
  const heading = nav.querySelector<HTMLElement>('.astryx-side-nav-heading')!;
  expect(within(heading).getByText('Alpha')).toBeTruthy();
  const projectTrigger = within(heading).getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
  projectTrigger.focus();
  await user.keyboard('{Enter}');
  await waitFor(() => expect(projectTrigger.getAttribute('aria-expanded')).toBe('true'));
  const menu = screen.getByRole('menu', { name: 'Theora' });
  expect(within(menu).getByRole('menuitem', { name: 'Alpha' })).toBeTruthy();
  expect(within(menu).getByRole('menuitem', { name: 'Beta' })).toBeTruthy();
  expect(within(menu).queryByRole('menuitem', { name: '전체 프로젝트' })).toBeNull();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(projectTrigger.getAttribute('aria-expanded')).toBe('false'));

  const original = decisionRowIds();
  const sortSeq = screen.getByRole('button', { name: 'D번호' });
  await user.click(sortSeq);
  expect(decisionRowIds().at(-1)).toBe('9007199254740993');
  expect(decisionRowIds().at(-2)).toBe('9007199254740992');
  expect(sortSeq.closest('th')?.getAttribute('aria-sort')).toBe('ascending');
  await user.click(sortSeq);
  expect(decisionRowIds()[0]).toBe('9007199254740993');
  expect(sortSeq.closest('th')?.getAttribute('aria-sort')).toBe('descending');
  await user.click(sortSeq);
  expect(decisionRowIds()).toEqual(original);
  expect(sortSeq.closest('th')?.getAttribute('aria-sort')).toBe('none');
  expect(f.calls.filter(call => call.method !== 'GET')).toHaveLength(0);
});

it('combines Goal filter, verdict filter and response-text search, handles empty match and clears all filters', async () => {
  const f = createDecisionsFixture('/decisions?project=A', 5);
  const { user } = f;
  await waitFor(() => expect(decisionRowIds()).toHaveLength(8));

  await user.click(screen.getByRole('button', { name: /결정 Goal 필터$/ }));
  await user.click(screen.getByRole('option', { name: 'G-1' }));
  await user.click(screen.getByRole('button', { name: /결정 판정 필터$/ }));
  await user.click(screen.getByRole('option', { name: '통과' }));
  const search = screen.getByRole<HTMLInputElement>('searchbox', { name: '검색' });
  fireEvent.change(search, { target: { value: '응답에만 있는 말' } });
  await waitFor(() => expect(decisionRowIds()).toEqual(['100']));
  const lastQuery = new URL(f.listReads().at(-1)!.path, 'http://fixture').searchParams;
  expect(lastQuery.get('goal')).toBe('G-1');
  expect(lastQuery.get('verdict')).toBe('ok');
  expect(lastQuery.get('q')).toBe('응답에만 있는 말');
  expect(lastQuery.get('page')).toBe('1');
  expect(screen.getAllByRole('button', { name: '필터 지우기' })).toHaveLength(1);

  await user.click(screen.getByRole('button', { name: /결정 판정 필터$/ }));
  await user.click(screen.getByRole('option', { name: '변경 요청' }));
  await screen.findByText('일치하는 결정이 없습니다.');
  expect(screen.getAllByRole('button', { name: '필터 지우기' })).toHaveLength(1);
  await user.click(screen.getByRole('button', { name: '필터 지우기' }));
  await waitFor(() => expect(decisionRowIds()).toHaveLength(8));
  expect(screen.queryByRole('button', { name: '필터 지우기' })).toBeNull();
  expect(search.value).toBe('');
});

it('paginates 50+ decisions, opens D51 by keyboard/click with D52/chat round-trips, ignores TimeTag clicks, and restores focus/scroll on close and back', async () => {
  const f = createDecisionsFixture('/decisions?project=A&page=2', 50);
  const { user } = f;
  await waitFor(() => expect(decisionRowIds()).toEqual(['52', '51', '48']));

  await user.click(screen.getByRole('button', { name: /결정 Goal 필터$/ }));
  await user.click(screen.getByRole('option', { name: 'G-1' }));
  // Goal filter resets to page 1 (50 rows); move to page 2 (2 rows).
  await waitFor(() => expect(screen.getByText(/1 \/ 2 페이지/)).toBeTruthy());
  await user.click(screen.getByRole('button', { name: '다음' }));
  await waitFor(() => expect(decisionRowIds()).toEqual(['52', '51']));
  await user.click(screen.getByRole('button', { name: 'D번호' }));
  expect(decisionRowIds()).toEqual(['51', '52']);

  // Clicking TimeTag inside a row expands its timestamp without navigating away.
  const row51 = screen.getByRole('row', { name: /D51/ });
  const timeBtn = within(row51).getByRole('button');
  await user.click(timeBtn);
  expect(timeBtn.getAttribute('aria-expanded')).toBe('true');
  expect(location.pathname).toBe('/decisions');

  // Record both vertical and horizontal scroll positions before keyboard Enter activation.
  const screenWrap = row51.closest<HTMLElement>('.shell-panel-list')!;
  const tableScroll = row51.closest<HTMLElement>('.table-scroll')!;
  screenWrap.scrollTop = 173;
  tableScroll.scrollLeft = 119;
  row51.focus();
  await user.keyboard('{Enter}');
  await waitFor(() => expect(location.pathname).toBe('/task/G-1/T-1'));
  const detailParams = new URLSearchParams(location.search);
  expect(detailParams.get('from')).toBe('decisions');
  expect(detailParams.get('decision')).toBe('51');
  expect(detailParams.get('page')).toBe('2');

  const detailRegion = screen.getByRole('region', { name: 'Task 상세' });
  expect(within(detailRegion).getByRole('tab', { name: '결정' }).getAttribute('aria-selected')).toBe('true');
  const decisionPanel = within(detailRegion).getByRole('tabpanel', { name: '결정' });
  await within(decisionPanel).findByText(/D 전문 51/);

  // Navigate to source D52, back to D51, then to Goal 대화 and back, then close to /decisions.
  await user.click(within(decisionPanel).getByRole('link', { name: 'D52' }));
  await waitFor(() => expect(new URLSearchParams(location.search).get('decision')).toBe('52'));
  expect(new URLSearchParams(location.search).get('from')).toBe('decisions');
  expect(new URLSearchParams(location.search).get('page')).toBe('2');
  await act(async () => { history.back(); });
  await waitFor(() => expect(new URLSearchParams(location.search).get('decision')).toBe('51'));
  await user.click(within(decisionPanel).getByRole('link', { name: 'Goal 대화' }));
  await waitFor(() => expect(location.pathname).toBe('/design/7'));
  await act(async () => { history.back(); });
  await waitFor(() => expect(new URLSearchParams(location.search).get('decision')).toBe('51'));

  await user.click(within(detailRegion).getByRole('button', { name: '닫기' }));
  await waitFor(() => expect(location.pathname).toBe('/decisions'));
  expect(decisionRowIds()).toEqual(['51', '52']);
  const returnedRow51 = screen.getByRole('row', { name: /D51/ });
  expect(document.activeElement).toBe(returnedRow51);
  expect(screenWrap.scrollTop).toBe(173);
  expect(tableScroll.scrollLeft).toBe(119);

  // Space activation also opens detail, and browser back preserves row focus, scroll and sort.
  await user.keyboard(' ');
  await waitFor(() => expect(location.pathname).toBe('/task/G-1/T-1'));
  await act(async () => { history.back(); });
  await waitFor(() => expect(location.pathname).toBe('/decisions'));
  expect(decisionRowIds()).toEqual(['51', '52']);
  expect(document.activeElement).toBe(screen.getByRole('row', { name: /D51/ }));
  expect(screenWrap.scrollTop).toBe(173);
  expect(tableScroll.scrollLeft).toBe(119);

  // When the opened row disappears before return, focus falls back to the table scroll region.
  await user.keyboard(' ');
  await waitFor(() => expect(location.pathname).toBe('/task/G-1/T-1'));
  await user.click(within(screen.getByRole('region', { name: 'Task 상세' })).getByRole('tab', { name: '결정' }));
  f.updateA(rows => rows.filter(row => row.seq !== '51'));
  act(() => { f.store.tables({ project: 'A', tables: ['decisions'] }); });
  await waitFor(() => expect(decisionRowIds()).toEqual(['52']));
  await act(async () => { history.back(); });
  expect(document.activeElement).toBe(tableScroll);
  expect(f.calls.filter(call => call.method !== 'GET')).toHaveLength(0);
});

it('retains rows and last-confirmed time on refresh error, updates on SSE tables, and resets filters on project switch without late cross-source leakage', async () => {
  const f = createDecisionsFixture('/decisions?project=A', 5);
  const { user } = f;
  await waitFor(() => expect(decisionRowIds()).toHaveLength(8));

  const beforeEvents = f.listReads().length;
  act(() => { f.store.tables({ project: 'A', tables: ['events'] }); });
  expect(f.listReads()).toHaveLength(beforeEvents);

  f.updateA(rows => rows.map(row => row.seq === '100' ? { ...row, choice: '바뀐 선택' } : row));
  act(() => { f.store.tables({ project: 'A', tables: ['decisions'] }); });
  await screen.findByText('바뀐 선택');

  f.setListOverride(async () => Response.json({ error: '목록 fixture 실패' }, { status: 500 }));
  await user.click(screen.getByRole('button', { name: '결정 다시 읽기' }));
  await screen.findByRole('alert');
  expect(screen.getByText('결정을 불러오지 못했습니다.')).toBeTruthy();
  expect(screen.getByText(/마지막 확인/)).toBeTruthy();
  expect(decisionRowIds()).toContain('100');

  f.setListOverride(null);
  await user.click(screen.getByRole('button', { name: '결정 다시 읽기' }));
  await waitFor(() => expect(screen.queryByRole('alert')).toBeNull());

  // Switch project while A refresh is pending; header clears q/page, sends 1 GET for B, and discards late A success/error.
  for (const rejected of [false, true]) {
    await user.click(screen.getByRole('button', { name: /결정 Goal 필터$/ }));
    await user.click(screen.getByRole('option', { name: 'G-1' }));
    const search = screen.getByRole<HTMLInputElement>('searchbox', { name: '검색' });
    fireEvent.change(search, { target: { value: '응답에만 있는 말' } });
    await waitFor(() => expect(decisionRowIds()).toEqual(['100']));
    const lateA = deferred<Response>();
    f.setListOverride(() => lateA.promise);
    await user.click(screen.getByRole('button', { name: '결정 다시 읽기' }));
    f.setListOverride(null);

    if (rejected) act(() => { f.store.tables({ project: 'B', tables: ['decisions'] }); });
    const nav = screen.getByRole('navigation', { name: '탐색' });
    const heading = nav.querySelector<HTMLElement>('.astryx-side-nav-heading')!;
    expect(within(heading).getByText('Alpha')).toBeTruthy();
    const selectProject = async (name: string) => {
      const trigger = within(heading).getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
      trigger.focus();
      await user.keyboard('{Enter}');
      await waitFor(() => expect(trigger.getAttribute('aria-expanded')).toBe('true'));
      const menu = screen.getByRole('menu', { name: 'Theora' });
      const items = within(menu).getAllByRole('menuitem');
      const index = items.findIndex(item => item.textContent?.includes(name));
      expect(index).toBeGreaterThanOrEqual(0);
      await user.keyboard(`${'{ArrowDown}'.repeat(index)}{Enter}`);
      expect(within(heading).getByText(name)).toBeTruthy();
    };
    const beforeSwitch = f.listReads().length;
    await selectProject('Beta');
    await waitFor(() => expect(decisionRowIds()).toEqual(['8']));
    await waitFor(() => expect(f.listReads()).toHaveLength(beforeSwitch + 1));
    const bParams = new URL(f.listReads().at(-1)!.path, 'http://fixture').searchParams;
    expect(bParams.get('project')).toBe('B');
    expect(bParams.get('q')).toBe('');
    expect(bParams.get('page')).toBe('1');
    expect(new URLSearchParams(location.search).has('q')).toBe(false);
    expect(new URLSearchParams(location.search).has('page')).toBe(false);
    expect(search.value).toBe('');

    await act(async () => {
      if (rejected) lateA.resolve(Response.json({ error: '늦은 A 실패' }, { status: 500 }));
      else lateA.resolve(Response.json({ project: 'A', rows: [makeDecision(999)], total: 1, page: 1, goal_options: [] }));
    });
    expect(decisionRowIds()).toEqual(['8']);
    expect(screen.queryByRole('alert')).toBeNull();
    if (!rejected) {
      await selectProject('Alpha');
      await waitFor(() => expect(decisionRowIds()).toHaveLength(8));
    }
  }
});

it('restarts cancelled first reads on return, defers while hidden, coalesces in-flight tables, and separates missing/error from empty', async () => {
  const f = createDecisionsFixture('/decisions?project=B', 5);
  await waitFor(() => expect(decisionRowIds()).toEqual(['8']));

  // Changing query clears old rows immediately; navigating away and back restarts the read.
  const cancelled = deferred<Response>();
  f.setListOverride(() => cancelled.promise);
  const search = screen.getByRole<HTMLInputElement>('searchbox', { name: '검색' });
  fireEvent.change(search, { target: { value: '외부' } });
  await waitFor(() => expect(decisionRowIds()).toHaveLength(0));

  f.setListOverride(null);
  await act(async () => { history.pushState({}, '', '/settings/gestures'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('heading', { name: 'Gestures' });
  await act(async () => { history.back(); });
  await waitFor(() => expect(decisionRowIds()).toEqual(['8']));
  await act(async () => { cancelled.resolve(Response.json({ project: 'B', rows: [makeDecision(777, { project: 'B' })], total: 1, page: 1, goal_options: [] })); });
  expect(decisionRowIds()).toEqual(['8']);

  // Hidden document defers reads; second tables during in-flight read triggers follow-up round.
  const beforeHidden = f.listReads().length;
  act(() => { f.store.setVisible(false); });
  act(() => { f.store.tables({ project: 'B', tables: ['decisions'] }); });
  expect(f.listReads()).toHaveLength(beforeHidden);

  const twice = deferred<Response>();
  f.setListOverride(() => twice.promise);
  act(() => { f.store.setVisible(true); });
  await waitFor(() => expect(f.listReads().length).toBeGreaterThan(beforeHidden));
  const duringFlight = f.listReads().length;
  act(() => { f.store.tables({ project: 'B', tables: ['runs'] }); });
  f.setListOverride(null);
  await act(async () => { twice.resolve(Response.json({ project: 'B', rows: [], total: 0, page: 1, goal_options: [] })); });
  await waitFor(() => expect(f.listReads().length).toBeGreaterThan(duringFlight));
  await waitFor(() => expect(decisionRowIds()).toEqual(['8']));

  // Missing project shows error alert without empty message; truly empty source shows empty message.
  await act(async () => { history.pushState({}, '', '/decisions?project=missing'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('alert');
  expect(screen.queryByText('결정 기록이 없습니다.')).toBeNull();

  // Direct URL entry with search query preserves q in URL, search input and API request.
  await act(async () => { history.pushState({}, '', '/decisions?project=A&q=%EC%9D%91%EB%8B%B5%EC%97%90%EB%A7%8C+%EC%9E%88%EB%8A%94+%EB%A7%90'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(decisionRowIds()).toEqual(['100', '48']));
  expect(screen.getByRole<HTMLInputElement>('searchbox', { name: '검색' }).value).toBe('응답에만 있는 말');
  expect(new URL(f.listReads().at(-1)!.path, 'http://fixture').searchParams.get('q')).toBe('응답에만 있는 말');

  // Direct off-page D and foreign-Task D URLs open in Task detail without first-page membership.
  await act(async () => { history.pushState({}, '', '/task/G-1/T-1?source=A&project=A&from=decisions&decision=51'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByText(/D 전문 51/);
  await act(async () => { history.pushState({}, '', '/task/G-1/T-1?source=A&project=A&from=decisions&decision=55'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByText('다른 Task의 결정입니다.');

  f.updateA(() => []);
  act(() => { f.store.tables({ project: 'A', tables: ['decisions'] }); });
  await act(async () => { history.pushState({}, '', '/decisions?project=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await within(screen.getByRole('grid', { name: '결정' })).findByText('결정 기록이 없습니다.');
  expect(f.calls.filter(call => call.method !== 'GET')).toHaveLength(0);
});

it('re-runs a full decision-tab refresh cancelled by Activity detach on return without a new tables signal', async () => {
  const f = createDecisionsFixture('/task/G-1/T-1?source=A&project=A&from=decisions&decision=51', 5);
  const detailRegion = screen.getByRole('region', { name: 'Task 상세' });
  const panel = within(detailRegion).getByRole('tabpanel', { name: '결정' });
  await within(panel).findByText(/D 전문 51/);
  expect(within(panel).getByRole('button', { name: /D51/ }).textContent).toContain('선택 51');

  // Start a full refresh (list + open D51) while both are already cached, then leave via Activity hide before it finishes.
  const heldList = deferred<Response>();
  const heldDetail = deferred<Response>();
  let heldCount = 0;
  f.setTaskDecisionOverride(url => {
    heldCount++;
    return url.pathname.startsWith('/api/decision/') ? heldDetail.promise : heldList.promise;
  });
  act(() => { f.store.tables({ project: 'A', tables: ['decisions'] }); });
  await waitFor(() => expect(heldCount).toBe(2));

  // Navigate to another route so RegisteredScreens hides the workspace Activity and detaches DecisionTabReader.
  await act(async () => { history.pushState({}, '', '/settings/gestures'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('heading', { name: 'Gestures' });

  // Update server data and remove override; return via browser Back with NO new tables signal.
  const fresh51 = makeDecision(51, { choice: '복귀 후 목록 갱신', reason: '복귀 후 본문 갱신', source_decision: '52', task_chat: '7' });
  f.updateA(rows => [fresh51, ...rows.filter(row => row.seq !== '51')]);
  f.setDetail('A', fresh51);
  f.setTaskDecisionOverride(null);

  await act(async () => { history.back(); });
  const returnedPanel = within(screen.getByRole('region', { name: 'Task 상세' })).getByRole('tabpanel', { name: '결정' });
  await waitFor(() => {
    expect(within(returnedPanel).getByRole('button', { name: /D51/ }).textContent).toContain('복귀 후 목록 갱신');
  });
  await within(returnedPanel).findByText(/복귀 후 본문 갱신/);
  await act(async () => {
    heldList.resolve(Response.json({ project: 'A', rows: [makeDecision(51, { choice: '취소된 옛 목록' })], total: 1, page: 1, goal_options: ['G-1'] }));
    heldDetail.resolve(Response.json(makeDecision(51, { reason: '취소된 옛 본문' })));
  });
  expect(within(returnedPanel).getByRole('button', { name: /D51/ }).textContent).toContain('복귀 후 목록 갱신');
  expect(returnedPanel.textContent).toContain('복귀 후 본문 갱신');
  expect(returnedPanel.textContent).not.toContain('취소된 옛');
  expect(f.calls.filter(call => call.method !== 'GET')).toHaveLength(0);
});

it('coalesces in-flight decision list refresh clicks into one follow-up without aborting', async () => {
  const f = createDecisionsFixture('/decisions?project=B', 5);
  const { user } = f;
  await waitFor(() => expect(decisionRowIds()).toEqual(['8']));

  const held = deferred<Response>();
  f.setListOverride(() => held.promise);
  await user.click(screen.getByRole('button', { name: '결정 다시 읽기' }));
  await waitFor(() => expect(f.listReads()).toHaveLength(2));
  const inFlight = f.listReads().at(-1)!;
  expect(inFlight.signal?.aborted).toBe(false);

  f.setListOverride(null);
  await user.click(screen.getByRole('button', { name: '결정 다시 읽기' }));
  await user.click(screen.getByRole('button', { name: '결정 다시 읽기' }));
  expect(inFlight.signal?.aborted).toBe(false);
  expect(f.listReads()).toHaveLength(2);

  await act(async () => {
    held.resolve(Response.json({ project: 'B', rows: [makeDecision(9, { project: 'B', choice: '중간 선택' })], total: 1, page: 1, goal_options: [] }));
  });
  await waitFor(() => expect(f.listReads()).toHaveLength(3));
  await waitFor(() => expect(decisionRowIds()).toEqual(['8']));
});
