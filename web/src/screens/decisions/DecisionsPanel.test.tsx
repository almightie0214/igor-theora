import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterAll, afterEach, beforeAll, beforeEach, expect, it } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { language } from '../board/test-helpers';
import { makeGoalDetail, makeTaskDetail } from '../detail/detail-test-fixture';
import workspaceRoute from '../workspace/route';
import { readFixture } from '../workspace/test-harness';
import decisionsRoute from './route';
import type { DecisionView } from './types';

const rectDescriptor = Object.getOwnPropertyDescriptor(HTMLDivElement.prototype, 'getBoundingClientRect');
const readRect = HTMLDivElement.prototype.getBoundingClientRect;
const widths = new WeakMap<Element, number>();
let activeWidth: number | undefined;

beforeAll(() => {
  Object.defineProperty(HTMLDivElement.prototype, 'getBoundingClientRect', {
    configurable: true,
    value: function (this: HTMLDivElement) {
      if (!this.matches('.shell-panels')) return readRect.call(this);
      const root = this.closest('body > *');
      const width = (root ? widths.get(root) : undefined) ?? activeWidth;
      if (width === undefined) return readRect.call(this);
      if (root) widths.set(root, width);
      return DOMRect.fromRect({ width, height: 900 });
    },
  });
});
afterAll(() => {
  if (rectDescriptor) Object.defineProperty(HTMLDivElement.prototype, 'getBoundingClientRect', rectDescriptor);
  else Reflect.deleteProperty(HTMLDivElement.prototype, 'getBoundingClientRect');
});
beforeEach(() => { language(); localStorage.clear(); activeWidth = 1440; });
afterEach(() => { activeWidth = undefined; history.replaceState({}, '', '/'); });

function makeDecision(seq: string | number, extra: Partial<DecisionView> = {}): DecisionView {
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

function createFixture(path = '/decisions?project=A&page=2', width = 1440) {
  history.replaceState({}, '', path);
  window.innerWidth = width;
  activeWidth = width;
  let rows = [
    ...Array.from({ length: 50 }, (_, index) => makeDecision(102 - index)),
    makeDecision(52),
    makeDecision(51, { source_decision: '52', task_chat: '7' }),
    makeDecision(50, { task: 'T-2' }),
  ];
  let listFailure = '';
  const tasks = Object.fromEntries(['T-1', 'T-2'].map(id => [
    `A/G-1/${id}`, makeTaskDetail('A', 'G-1', id, { title: `A Task ${id}` }),
  ]));
  const goal = makeGoalDetail('A', 'G-1', { title: 'A Goal', tasks: Object.values(tasks) });

  const replyDecisions = (url: URL, project: string): Response => {
    if (url.pathname.startsWith('/api/decision/')) {
      const seq = url.pathname.slice('/api/decision/'.length);
      return Response.json(rows.find(row => row.seq === seq) ?? makeDecision(seq));
    }
    if (!url.searchParams.has('task') && listFailure) return Response.json({ error: listFailure }, { status: 500 });
    const search = (url.searchParams.get('q') ?? '').toLowerCase();
    const page = Number(url.searchParams.get('page') ?? 1);
    const task = url.searchParams.get('task') ?? '';
    const filtered = rows.filter(row => (!task || row.task === task) && (!search || `${row.situation}\n${row.choice}`.toLowerCase().includes(search)));
    return Response.json({ project, rows: filtered.slice((page - 1) * 50, page * 50), page, total: filtered.length, goal_options: ['G-1'] });
  };

  const f = readFixture(async reqPath => {
    const url = new URL(reqPath, 'http://fixture');
    const project = url.searchParams.get('project') ?? 'A';
    if (url.pathname === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }] });
    if (url.pathname === '/api/settings') return Response.json({ roles: {}, models: {} });
    if (url.pathname === '/api/design') return Response.json({ chats: [{ id: 7, project: 'A', title: 'Goal Room', goal: 'G-1' }], projects: [{ id: 'A' }] });
    if (url.pathname.startsWith('/api/design/')) return Response.json({ chat: { id: 7, project, title: 'Goal Room', goal: 'G-1' }, turns: [], drafts: [] });
    if (url.pathname.startsWith('/api/goal/')) return Response.json(goal);
    if (url.pathname.startsWith('/api/task/')) return Response.json(tasks[`${project}/${url.pathname.slice('/api/task/'.length)}`]);
    if (url.pathname === '/api/decisions' || url.pathname.startsWith('/api/decision/')) return replyDecisions(url, project);
    return Response.json({ error: `unexpected ${reqPath}` }, { status: 404 });
  });

  f.seed('A', { project: { id: 'A', name: 'Alpha', prefix: 'A' }, goals: [goal], tasks: Object.values(tasks), execution: { available: true, generation: 1 } });
  const view = render(<f.Wrapper><RoutedApp routes={[decisionsRoute, workspaceRoute]} /></f.Wrapper>);
  widths.set(view.container, width);
  act(() => window.dispatchEvent(new Event('resize')));
  return {
    ...f,
    ...view,
    user: userEvent.setup(),
    setListFailure: (error: string) => { listFailure = error; },
    updateRows: (fn: (current: DecisionView[]) => DecisionView[]) => { rows = fn(rows); },
  };
}

it('opens detail beside the decisions list, switches between decisions on the same Task, toggles close on re-click, and preserves search/page/focus/scroll', async () => {
  const f = createFixture('/decisions?project=A&q=%EC%83%81%ED%99%A9+5&page=1');
  const { user } = f;
  const grid = await screen.findByRole('grid', { name: '결정' });
  const row51 = await screen.findByRole('row', { name: /D51/ });
  const row52 = screen.getByRole('row', { name: /D52/ });
  const list = grid.closest<HTMLElement>('.shell-panel-list')!;
  const tableScroll = grid.closest<HTMLElement>('.table-scroll')!;
  list.scrollTop = 160;
  tableScroll.scrollLeft = 92;

  await user.click(row51);
  const detail = await screen.findByRole('region', { name: 'Task 상세' });
  await within(detail).findByText(/D 전문 51/);
  expect(screen.getByRole('grid', { name: '결정' })).toBe(grid);
  expect(row51.getAttribute('aria-selected')).toBe('true');
  expect(row52.getAttribute('aria-selected')).toBe('false');

  // Clicking another decision row on the same Task switches detail without closing.
  await user.click(row52);
  await within(detail).findByText(/D 전문 52/);
  expect(row52.getAttribute('aria-selected')).toBe('true');
  expect(row51.getAttribute('aria-selected')).toBe('false');

  // Re-clicking the selected row closes detail and keeps q/page, row focus, and both scroll offsets.
  await user.click(row52);
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull());
  expect(location.pathname).toBe('/decisions');
  expect(new URLSearchParams(location.search).get('q')).toBe('상황 5');
  expect(row52.getAttribute('aria-selected')).toBe('false');
  expect(document.activeElement).toBe(row52);
  expect(list.scrollTop).toBe(160);
  expect(tableScroll.scrollLeft).toBe(92);
  f.unmount();
});

it('keeps direct decision-detail reload and back/forward beside the decisions list', async () => {
  const f = createFixture('/task/G-1/T-1?source=A&project=A&from=decisions&q=%EC%83%81%ED%99%A9+5&page=1&decision=51');
  const { user } = f;
  const grid = await screen.findByRole('grid', { name: '결정' });
  const detail = await screen.findByRole('region', { name: 'Task 상세' });
  await within(detail).findByText(/D 전문 51/);
  expect(await within(grid).findByRole('row', { name: /D51/ })).toBeTruthy();

  await user.click(within(detail).getByRole('button', { name: '닫기' }));
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull());
  expect(location.pathname).toBe('/decisions');
  expect(new URLSearchParams(location.search).get('q')).toBe('상황 5');
  expect(screen.getByRole('grid', { name: '결정' })).toBe(grid);
  expect(document.activeElement).toBe(screen.getByRole('row', { name: /D51/ }));

  await act(async () => { window.history.back(); });
  await within(await screen.findByRole('region', { name: 'Task 상세' })).findByText(/D 전문 51/);
  expect(screen.getByRole('grid', { name: '결정' })).toBe(grid);
  await act(async () => { window.history.forward(); });
  await waitFor(() => expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull());
  expect(screen.getByRole('grid', { name: '결정' })).toBe(grid);
  f.unmount();
});

it.each(['update', 'failure', 'source', 'chat'] as const)(
  'keeps list DOM and both scroll offsets across expanded detail %s without hidden measurements',
  async action => {
    const f = createFixture('/decisions?project=A&page=2');
    const { user } = f;
    const grid = await screen.findByRole('grid', { name: '결정' });
    const row51 = await screen.findByRole('row', { name: /D51/ });
    const list = grid.closest<HTMLElement>('.shell-panel-list')!;
    const tableScroll = grid.closest<HTMLElement>('.table-scroll')!;

    await user.click(row51);
    const detail = await screen.findByRole('region', { name: 'Task 상세' });
    await within(detail).findByText(/D 전문 51/);
    list.scrollTop = 193;
    tableScroll.scrollLeft = 137;

    const scrollTopDesc = Object.getOwnPropertyDescriptor(Element.prototype, 'scrollTop');
    const scrollLeftDesc = Object.getOwnPropertyDescriptor(Element.prototype, 'scrollLeft');
    let occludedReads = 0;
    const isOccluded = (node: Element) => Boolean(node.closest('.shell-panel-list[inert]'));
    for (const [name, desc] of [['scrollTop', scrollTopDesc], ['scrollLeft', scrollLeftDesc]] as const) {
      if (!desc) continue;
      Object.defineProperty(Element.prototype, name, {
        ...desc,
        get() {
          if (isOccluded(this as Element)) { occludedReads++; return 0; }
          return desc.get!.call(this);
        },
        set(value: number) {
          if (!isOccluded(this as Element)) desc.set!.call(this, value);
        },
      });
    }

    try {
      await user.click(within(detail).getByRole('button', { name: '확대' }));
      expect(list.hasAttribute('inert')).toBe(true);
      if (action === 'update' || action === 'failure') {
        if (action === 'failure') f.setListFailure('Expanded refresh failed');
        f.updateRows(current => current.map(row => row.seq === '51' ? { ...row, choice: 'Expanded update' } : row));
        act(() => { f.store.tables({ project: 'A', tables: ['decisions'] }); });
        if (action === 'failure') {
          await waitFor(() => expect(list.textContent).toContain('Expanded refresh failed'));
        } else {
          await waitFor(() => expect(list.textContent).toContain('Expanded update'));
        }
        expect(list.querySelector('[role=grid]')).toBe(grid);
        await user.click(within(detail).getByRole('button', { name: '축소' }));
        expect(list.hasAttribute('inert')).toBe(false);
        if (action === 'update') expect(screen.getByRole('row', { name: /D51/ }).textContent).toContain('Expanded update');
        else expect(screen.getByRole('alert').textContent).toContain('Expanded refresh failed');
      } else if (action === 'source') {
        await user.click(within(detail).getByRole('link', { name: 'D52' }));
        await waitFor(() => expect(new URLSearchParams(location.search).get('decision')).toBe('52'));
        expect(list.querySelector('[role=grid]')).toBe(grid);
        await act(async () => { window.history.back(); });
        await waitFor(() => expect(new URLSearchParams(location.search).get('decision')).toBe('51'));
      } else {
        await user.click(within(detail).getByRole('link', { name: 'Goal 대화' }));
        await waitFor(() => expect(location.pathname).toBe('/design/7'));
        // Model browser display:none resetting hidden Activity scroll offsets to 0.
        scrollTopDesc?.set?.call(list, 0);
        scrollLeftDesc?.set?.call(tableScroll, 0);
        await act(async () => { window.history.back(); });
        await waitFor(() => expect(new URLSearchParams(location.search).get('decision')).toBe('51'));
      }

      expect(occludedReads).toBe(0);
      await user.click(within(screen.getByRole('region', { name: 'Task 상세' })).getByRole('button', { name: '닫기' }));
      await waitFor(() => expect(location.pathname).toBe('/decisions'));
      expect(list.scrollTop).toBe(193);
      expect(tableScroll.scrollLeft).toBe(137);
      expect(document.activeElement).toBe(screen.getByRole('row', { name: /D51/ }));
    } finally {
      if (scrollTopDesc) Object.defineProperty(Element.prototype, 'scrollTop', scrollTopDesc);
      if (scrollLeftDesc) Object.defineProperty(Element.prototype, 'scrollLeft', scrollLeftDesc);
      f.unmount();
    }
  },
);
