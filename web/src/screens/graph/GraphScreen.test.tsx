import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { RoutedApp } from '../../app/RoutedApp';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { Requests } from '../../data/test-helpers';
import { calculate } from './layout';
import type { Calculator, Geometry } from './layout';
import { address, group, key, laidOut, mount, node, seed } from './test-helpers';
import route from './route';
import { createRouter } from '../../app/route';

beforeEach(() => applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) }));
afterEach(() => { history.replaceState(null, '', '/'); localStorage.clear(); });
it('owns only graph board addresses', () => {
  const match = createRouter([route]);
  for (const path of ['/tasks?view=graph', '/?view=graph', '/task/G-1/T-1?from=tasks&view=graph']) expect(match(address(path))).toBe(route);
  for (const path of ['/', '/tasks?view=status', '/task/G-1/T-1?view=graph', '/task/G-1/T-1?from=workspace&view=graph']) expect(match(address(path))).toBeUndefined();
});
it('distinguishes first base wait, complete empty, partial empty search, and failed search', async () => {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  store.setVisible(true);
  const mounted = mount(store);
  expect(screen.getByRole('status', { name: '불러오는 중' })).toBeTruthy();
  expect(screen.queryByText('열린 Goal이 없습니다.')).toBeNull();
  await act(async () => store.base({ sources: [{ project: 'A', after: 1, current: true, snapshot: { tasks: [], goals: [] } }] }));
  expect(screen.getByText('열린 Goal이 없습니다.')).toBeTruthy();
  mounted.change('/tasks?view=graph&q=needle');
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  expect(screen.queryByText('일치하는 Task가 없습니다.')).toBeNull();
  await act(async () => requests.calls[0].reply({ q: 'needle', matches: [], goals: [], partial: true,
    registry_error: 'registry unavailable', projects: [{ id: 'B', name: 'Beta', error: 'read failed' }] }));
  expect(screen.getByRole('alert').textContent).toContain('Beta: read failed');
  expect(screen.queryByText('일치하는 Task가 없습니다.')).toBeNull();
  const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  await act(async () => requests.calls[1].reply({ error: 'server read failed' }, 500));
  expect(screen.queryByText('일치하는 Task가 없습니다.')).toBeNull();
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(requests.calls).toHaveLength(3));
  await act(async () => requests.calls[2].reply({ q: 'needle', matches: [], goals: [], projects: [], partial: false }));
  expect(await screen.findByText('일치하는 Task가 없습니다.')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '필터 지우기' }));
  expect(location.search).toBe('?view=graph');
});
it('selects incident edges with Space, clears with Escape/blank, opens a Task with Enter and preserves SSE focus/scroll', async () => {
  const store = new ConsoleStore(); seed(store); mount(store); await laidOut();
  const user = userEvent.setup(), a = node(key('T-1'));
  const scroll = group().querySelector<HTMLElement>('.graph-scroll')!;
  scroll.scrollLeft = 41;
  a.focus(); await user.keyboard(' ');
  expect(a.getAttribute('aria-pressed')).toBe('true');
  expect(group().querySelectorAll('.graph-overlay path')).toHaveLength(5);
  expect(group('["B","G-1"]').querySelectorAll('.graph-overlay path')).toHaveLength(0);
  await user.keyboard('{Escape}');
  expect(a.getAttribute('aria-pressed')).toBe('false');
  await user.keyboard(' '); await user.click(scroll);
  expect(a.getAttribute('aria-pressed')).toBe('false');
  a.focus(); await user.keyboard(' ');
  await act(async () => store.rows({ source: 'A', tasks: [{ id: 'T-1', goal: 'G-1', seq: 1, title: 'Fresh title', status: 'done', links: [], execution: { active: false } }] }));
  expect(node(key('T-1'))).toBe(a);
  expect(a.textContent).toContain('Fresh title'); expect(a.textContent).toContain('DONE');
  expect(document.activeElement).toBe(a); expect(scroll.scrollLeft).toBe(41);
  await user.keyboard('{Enter}');
  expect(location.pathname).toBe('/task/G-1/T-1'); expect(new URLSearchParams(location.search).get('view')).toBe('graph');
});
it('expands phone Goal titles without clearing selection, links to workspace, and zooms without losing nodes', async () => {
  const store = new ConsoleStore(); seed(store); mount(store); await laidOut();
  const user = userEvent.setup(); node(key('T-1')).focus(); await user.keyboard(' ');
  const dom = window as unknown as { happyDOM: { setWindowSize: (size: { width: number; height: number }) => void } };
  dom.happyDOM.setWindowSize({ width: 390, height: 844 });
  try {
    const label = within(group()).getByRole('button', { name: 'A Goal' });
    await user.click(label); expect(label.getAttribute('aria-expanded')).toBe('true');
    await user.keyboard('{Enter}'); expect(label.getAttribute('aria-expanded')).toBe('false');
    await user.keyboard(' '); expect(label.getAttribute('aria-expanded')).toBe('true');
    expect(node(key('T-1')).getAttribute('aria-pressed')).toBe('true');
    expect(within(group()).getByRole('link', { name: 'AL-1' }).getAttribute('href')).toBe('/goal/G-1?project=A');
    const svg = group().querySelector('.graph-scroll > svg')!, initial = Number(svg.getAttribute('width'));
    await user.click(within(group()).getByRole('button', { name: '확대' }));
    expect(Number(svg.getAttribute('width'))).toBeGreaterThan(initial);
    expect(node(key('T-1')).getAttribute('aria-pressed')).toBe('true');
    await user.click(within(group()).getByRole('button', { name: '축소' }));
    expect(Number(svg.getAttribute('width'))).toBe(initial);
  } finally { dom.happyDOM.setWindowSize({ width: 1440, height: 900 }); }
});
it('isolates reference-node selection and keeps survivor scroll/focus when another Goal closes', async () => {
  const store = new ConsoleStore(); seed(store); mount(store); await laidOut();
  const user = userEvent.setup();
  await waitFor(() => expect(node(key('T-1'), '["A","G-2"]')).toBeTruthy());
  const markers = [...document.querySelectorAll('marker')].map(el => el.id);
  expect(new Set(markers).size).toBe(markers.length);
  const reference = node(key('T-1'), '["A","G-2"]');
  reference.focus(); await user.keyboard(' ');
  expect(reference.getAttribute('aria-pressed')).toBe('true');
  expect(node(key('T-1')).getAttribute('aria-pressed')).toBe('false');
  expect(group('["A","G-2"]').querySelectorAll('.graph-overlay path')).toHaveLength(2);
  const survivor = node(key('T-1', 'B'), '["B","G-1"]');
  survivor.focus(); await user.keyboard(' ');
  const scroll = group('["B","G-1"]').querySelector<HTMLElement>('.graph-scroll')!;
  scroll.scrollLeft = 87;
  await act(async () => store.rows({ source: 'A', goals: [{ id: 'G-1', seq: 1, title: 'Closed', status: 'closed' }] }));
  expect(group()).toBeUndefined(); expect(document.activeElement).toBe(survivor);
  expect(scroll.scrollLeft).toBe(87); expect(survivor.getAttribute('aria-pressed')).toBe('true');
});
it('retries failed ELK and never recomputes layout for metadata', async () => {
  const store = new ConsoleStore(); seed(store, ['A']);
  let fail = true, runs = 0;
  const calc: Calculator = input => { runs++; return fail ? Promise.reject(new Error('ELK unavailable')) : calculate(input); };
  mount(store, '/tasks?view=graph', calc);
  expect(await screen.findAllByRole('alert')).toHaveLength(2);
  fail = false;
  await userEvent.setup().click(within(group()).getByRole('button', { name: '다시 시도' })); await laidOut();
  const before = runs;
  await act(async () => store.rows({ source: 'A', tasks: [{ id: 'T-1', goal: 'G-1', seq: 1, title: 'Latest', status: 'done', links: [] }] }));
  expect(node(key('T-1')).textContent).toContain('Latest'); expect(runs).toBe(before);
});
function assertConnectedGraph() {
  const section = group();
  const cards = new Set([...section.querySelectorAll<HTMLElement>('[data-task]')].map(el => el.dataset.task));
  for (const edge of section.querySelectorAll<SVGElement>('[data-edge-source]')) {
    expect(cards.has(edge.dataset.edgeSource)).toBe(true);
    expect(cards.has(edge.dataset.edgeTarget)).toBe(true);
  }
  const bodiesAndTips = [...section.querySelectorAll('.graph-scroll > svg > path')].map(path => path.getAttribute('d'));
  for (const highlight of section.querySelectorAll('.graph-overlay path')) expect(bodiesAndTips).toContain(highlight.getAttribute('d'));
}
it.each(['remove node', 'change link'])('publishes consistent nodes and base/highlight edges through %s, delay, failure and retry', async change => {
  const store = new ConsoleStore();
  const tasks = ['T-1', 'T-2', 'T-3'].map((id, i) => ({ id, goal: 'G-1', seq: i + 1, title: id, status: 'pending', links: id === 'T-2' ? ['T-1'] : [] }));
  store.base({ sources: [{ project: 'A', after: 1, snapshot: { project: { id: 'A', name: 'Alpha' },
    goals: [{ id: 'G-1', seq: 1, title: 'Goal', status: 'open' }], tasks, graph_tasks: [] } }] });
  const jobs: { input: Parameters<Calculator>[0]; resolve: (value: Geometry) => void; reject: (error: Error) => void }[] = [];
  let hold = false;
  const calculator: Calculator = input => hold ? new Promise((resolve, reject) => jobs.push({ input, resolve, reject })) : calculate(input);
  mount(store, '/tasks?view=graph', calculator); await laidOut();
  const user = userEvent.setup();
  node(key('T-1')).focus(); await user.keyboard(' ');
  expect(group().querySelectorAll('.graph-overlay path')).toHaveLength(2);
  hold = true;
  const updated = change === 'remove node' ? { ...tasks[1], closed: true, status: 'blocked', blocked_reason: 'closed: user' } : { ...tasks[1], links: ['T-3'] };
  await act(async () => store.rows({ source: 'A', tasks: [updated] }));
  await waitFor(() => expect(jobs).toHaveLength(1));
  expect(node(key('T-2'))).toBeTruthy();
  expect(group().querySelectorAll('.graph-overlay path')).toHaveLength(2);
  assertConnectedGraph();
  await act(async () => jobs[0].reject(new Error('layout refresh failed')));
  expect(screen.getByRole('alert').textContent).toContain('layout refresh failed');
  expect(node(key('T-2'))).toBeTruthy(); assertConnectedGraph();
  await user.click(within(group()).getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(jobs).toHaveLength(2));
  assertConnectedGraph();
  await act(async () => jobs[1].resolve(await calculate(jobs[1].input)));
  await waitFor(() => expect(group().querySelectorAll('.graph-overlay path')).toHaveLength(0));
  expect(Boolean(node(key('T-2')))).toBe(change !== 'remove node');
  expect(group().querySelectorAll('[data-edge-source]')).toHaveLength(change === 'remove node' ? 0 : 1);
  assertConnectedGraph();
});
it('keeps last geometry on refresh error and ignores stale success/failure after a project switch', async () => {
  const store = new ConsoleStore(); seed(store);
  const jobs: { input: Parameters<Calculator>[0]; resolve: (result: Geometry) => void; reject: (error: Error) => void }[] = [];
  const calc: Calculator = input => new Promise((resolve, reject) => jobs.push({ input, resolve, reject }));
  const mounted = mount(store, '/tasks?view=graph&project=A', calc);
  await waitFor(() => expect(jobs).toHaveLength(2));
  mounted.change('/tasks?view=graph&project=B');
  await waitFor(() => expect(jobs).toHaveLength(4));
  await act(async () => { for (const job of jobs.slice(2)) job.resolve(await calculate(job.input)); });
  await laidOut(); expect(group('["B","G-1"]')).toBeTruthy(); expect(group()).toBeUndefined();
  await act(async () => { jobs[0].resolve(await calculate(jobs[0].input)); jobs[1].reject(new Error('late failure')); });
  expect(screen.queryByText('late failure')).toBeNull(); expect(group()).toBeUndefined();
  await act(async () => store.rows({ source: 'B', tasks: [{ id: 'T-6', goal: 'G-1', seq: 6, title: 'New node', status: 'pending', links: ['T-1'] }] }));
  await waitFor(() => expect(jobs).toHaveLength(5));
  await act(async () => jobs[4].reject(new Error('refresh unavailable')));
  expect(screen.getByRole('alert').textContent).toContain('refresh unavailable');
  expect(screen.getByRole('alert').textContent).toContain('마지막 확인');
  expect(node(key('T-1', 'B'), '["B","G-1"]')).toBeTruthy();
});

it('opens and toggles side Task detail on graph node click/Enter, preserves drafts/tabs, scrollLeft per graph, and exact reference-node return focus', async () => {
  const originalRect = HTMLDivElement.prototype.getBoundingClientRect;
  HTMLDivElement.prototype.getBoundingClientRect = function (this: HTMLDivElement) {
    return this.matches('.shell-panels') ? DOMRect.fromRect({ width: 1400, height: 900 }) : originalRect.call(this);
  };
  try {
    history.replaceState({}, '', '/tasks?view=graph');
    const api = new ApiClient(async path => {
      const url = new URL(path, 'http://fixture');
      const project = url.searchParams.get('project') ?? 'A';
      if (url.pathname === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'A' }, { id: 'B', name: 'B' }] });
      if (url.pathname === '/api/design') return Response.json({ chats: [], projects: [{ id: 'A' }, { id: 'B' }] });
      if (url.pathname.startsWith('/api/log/')) return Response.json([]);
      if (url.pathname.startsWith('/api/task/')) {
        const [, , , goal, id] = url.pathname.split('/');
        return Response.json({
          project, goal, id, seq: 1, title: `${project} ${goal}/${id}`, status: 'pending',
          spec: `spec ${id}`, human_questions: [], pending_inputs: [], runs: [], related: [],
        });
      }
      if (url.pathname.startsWith('/api/goal/')) {
        const id = url.pathname.slice('/api/goal/'.length);
        return Response.json({ id, project, title: `${project} Goal`, status: 'open', spec: '', design: '', tasks: [] });
      }
      return Response.json({});
    });
    const store = new ConsoleStore(api);
    store.setVisible(true);
    seed(store);
    const user = userEvent.setup();
    render(<ConsoleDataProvider store={store}><RoutedApp routes={[route]} /></ConsoleDataProvider>);
    await laidOut();

    const scrollA = group('["A","G-1"]').querySelector<HTMLElement>('.graph-scroll')!;
    const scrollH = group('["A","G-2"]').querySelector<HTMLElement>('.graph-scroll')!;
    const scrollB = group('["B","G-1"]').querySelector<HTMLElement>('.graph-scroll')!;
    scrollA.scrollLeft = 41; scrollH.scrollLeft = 22; scrollB.scrollLeft = 87;

    // Click highlights incident edges AND opens Task detail beside the graph.
    const nodeA = node(key('T-1'), '["A","G-1"]');
    await user.click(nodeA);
    const detail = () => screen.getByRole('region', { name: 'Task 상세' });
    await within(detail()).findByRole('heading', { name: 'A G-1/T-1' });
    expect(nodeA.getAttribute('aria-pressed')).toBe('true');
    expect(group('["A","G-1"]').querySelectorAll('.graph-overlay path')).toHaveLength(5);
    expect(location.pathname).toBe('/task/G-1/T-1');
    expect(new URLSearchParams(location.search).get('from')).toBe('tasks');

    // Type a draft and switch tab on A/G-1/T-1 (default is 로그), then click A/G-1/T-2 to verify isolation and stripped tab query.
    await user.click(within(detail()).getByRole('button', { name: '답변 · 지시' }));
    const draftA = within(detail()).getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' });
    await user.type(draftA, 'graph draft a');
    await user.click(within(detail()).getByRole('tab', { name: '개요' }));

    const nodeB = node(key('T-2'), '["A","G-1"]');
    await user.click(nodeB);
    await within(detail()).findByRole('heading', { name: 'A G-1/T-2' });
    expect(nodeB.getAttribute('aria-pressed')).toBe('true');
    expect(nodeA.getAttribute('aria-pressed')).toBe('false');
    expect(within(detail()).getByRole('tab', { name: '로그' }).getAttribute('aria-selected')).toBe('true');

    // Returning to A/G-1/T-1 preserves draft and tab.
    await user.click(nodeA);
    await within(detail()).findByRole('heading', { name: 'A G-1/T-1' });
    expect(within(detail()).getByRole<HTMLTextAreaElement>('textbox', { name: '답변 · 지시' })).toBe(draftA);
    expect(draftA.value).toBe('graph draft a');
    expect(within(detail()).getByRole('tab', { name: '개요' }).getAttribute('aria-selected')).toBe('true');

    // Re-clicking the same node clears highlight AND closes detail while preserving each graph's scrollLeft.
    await user.click(nodeA);
    expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull();
    expect(nodeA.getAttribute('aria-pressed')).toBe('false');
    expect(group('["A","G-1"]').querySelectorAll('.graph-overlay path')).toHaveLength(0);
    expect(location.pathname).toBe('/tasks');
    expect([scrollA.scrollLeft, scrollH.scrollLeft, scrollB.scrollLeft]).toEqual([41, 22, 87]);

    // Enter opens highlight + detail, Space on another node only changes highlight, and repeated Enter closes both.
    nodeB.focus();
    await user.keyboard('{Enter}');
    await within(detail()).findByRole('heading', { name: 'A G-1/T-2' });
    expect(nodeB.getAttribute('aria-pressed')).toBe('true');
    nodeA.focus();
    await user.keyboard(' ');
    expect(nodeA.getAttribute('aria-pressed')).toBe('true');
    expect(within(detail()).getByRole('heading', { name: 'A G-1/T-2' })).toBeTruthy();
    nodeB.focus();
    await user.keyboard('{Enter}');
    expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull();
    expect(nodeB.getAttribute('aria-pressed')).toBe('false');

    // Opening a reference node in A/G-2 and closing via Close returns focus to A/G-2's node (not A/G-1's) and preserves scrolls.
    const refNode = node(key('T-1'), '["A","G-2"]');
    await user.click(refNode);
    await within(detail()).findByRole('heading', { name: 'A G-1/T-1' });
    await user.click(within(detail()).getByRole('button', { name: '닫기' }));
    expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull();
    expect(document.activeElement).toBe(refNode);
    expect(refNode.getAttribute('aria-pressed')).toBe('true');
    expect([scrollA.scrollLeft, scrollH.scrollLeft, scrollB.scrollLeft]).toEqual([41, 22, 87]);
  } finally { HTMLDivElement.prototype.getBoundingClientRect = originalRect; }
});
