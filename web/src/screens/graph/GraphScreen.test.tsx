import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { ApiClient, ConsoleStore } from '../../data';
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
  for (const path of ['/tasks?view=graph', '/?view=graph']) expect(match(address(path))).toBe(route);
  for (const path of ['/', '/tasks?view=status', '/task/g/a?view=graph']) expect(match(address(path))).toBeUndefined();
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
  const user = userEvent.setup(), a = node(key('a'));
  const scroll = group().querySelector<HTMLElement>('.graph-scroll')!;
  scroll.scrollLeft = 41;
  a.focus(); await user.keyboard(' ');
  expect(a.getAttribute('aria-pressed')).toBe('true');
  expect(group().querySelectorAll('.graph-overlay path')).toHaveLength(5);
  expect(group('["B","g"]').querySelectorAll('.graph-overlay path')).toHaveLength(0);
  await user.keyboard('{Escape}');
  expect(a.getAttribute('aria-pressed')).toBe('false');
  await user.keyboard(' '); await user.click(scroll);
  expect(a.getAttribute('aria-pressed')).toBe('false');
  a.focus(); await user.keyboard(' ');
  await act(async () => store.rows({ source: 'A', tasks: [{ id: 'a', goal: 'g', seq: 1, title: 'Fresh title', status: 'done', links: [], execution: { active: false } }] }));
  expect(node(key('a'))).toBe(a);
  expect(a.textContent).toContain('Fresh title'); expect(a.textContent).toContain('DONE');
  expect(document.activeElement).toBe(a); expect(scroll.scrollLeft).toBe(41);
  await user.keyboard('{Enter}');
  expect(location.pathname).toBe('/task/g/a'); expect(new URLSearchParams(location.search).get('view')).toBe('graph');
});
it('expands phone Goal titles without clearing selection, links to workspace, and zooms without losing nodes', async () => {
  const store = new ConsoleStore(); seed(store); mount(store); await laidOut();
  const user = userEvent.setup(); node(key('a')).focus(); await user.keyboard(' ');
  const dom = window as unknown as { happyDOM: { setWindowSize: (size: { width: number; height: number }) => void } };
  dom.happyDOM.setWindowSize({ width: 390, height: 844 });
  try {
    const label = within(group()).getByRole('button', { name: 'A Goal' });
    await user.click(label); expect(label.getAttribute('aria-expanded')).toBe('true');
    await user.keyboard('{Enter}'); expect(label.getAttribute('aria-expanded')).toBe('false');
    await user.keyboard(' '); expect(label.getAttribute('aria-expanded')).toBe('true');
    expect(node(key('a')).getAttribute('aria-pressed')).toBe('true');
    expect(within(group()).getByRole('link', { name: 'AL-1' }).getAttribute('href')).toBe('/goal/g?project=A');
    const svg = group().querySelector('.graph-scroll > svg')!, initial = Number(svg.getAttribute('width'));
    await user.click(within(group()).getByRole('button', { name: '확대' }));
    expect(Number(svg.getAttribute('width'))).toBeGreaterThan(initial);
    expect(node(key('a')).getAttribute('aria-pressed')).toBe('true');
    await user.click(within(group()).getByRole('button', { name: '축소' }));
    expect(Number(svg.getAttribute('width'))).toBe(initial);
  } finally { dom.happyDOM.setWindowSize({ width: 1440, height: 900 }); }
});
it('isolates reference-node selection and keeps survivor scroll/focus when another Goal closes', async () => {
  const store = new ConsoleStore(); seed(store); mount(store); await laidOut();
  const user = userEvent.setup();
  await waitFor(() => expect(node(key('a'), '["A","h"]')).toBeTruthy());
  const markers = [...document.querySelectorAll('marker')].map(el => el.id);
  expect(new Set(markers).size).toBe(markers.length);
  const reference = node(key('a'), '["A","h"]');
  reference.focus(); await user.keyboard(' ');
  expect(reference.getAttribute('aria-pressed')).toBe('true');
  expect(node(key('a')).getAttribute('aria-pressed')).toBe('false');
  expect(group('["A","h"]').querySelectorAll('.graph-overlay path')).toHaveLength(2);
  const survivor = node(key('a', 'B'), '["B","g"]');
  survivor.focus(); await user.keyboard(' ');
  const scroll = group('["B","g"]').querySelector<HTMLElement>('.graph-scroll')!;
  scroll.scrollLeft = 87;
  await act(async () => store.rows({ source: 'A', goals: [{ id: 'g', seq: 1, title: 'Closed', status: 'closed' }] }));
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
  await act(async () => store.rows({ source: 'A', tasks: [{ id: 'a', goal: 'g', seq: 1, title: 'Latest', status: 'done', links: [] }] }));
  expect(node(key('a')).textContent).toContain('Latest'); expect(runs).toBe(before);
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
  const tasks = ['a', 'b', 'c'].map((id, i) => ({ id, goal: 'g', seq: i + 1, title: id, status: 'pending', links: id === 'b' ? ['a'] : [] }));
  store.base({ sources: [{ project: 'A', after: 1, snapshot: { project: { id: 'A', name: 'Alpha' },
    goals: [{ id: 'g', seq: 1, title: 'Goal', status: 'open' }], tasks, graph_tasks: [] } }] });
  const jobs: { input: Parameters<Calculator>[0]; resolve: (value: Geometry) => void; reject: (error: Error) => void }[] = [];
  let hold = false;
  const calculator: Calculator = input => hold ? new Promise((resolve, reject) => jobs.push({ input, resolve, reject })) : calculate(input);
  mount(store, '/tasks?view=graph', calculator); await laidOut();
  const user = userEvent.setup();
  node(key('a')).focus(); await user.keyboard(' ');
  expect(group().querySelectorAll('.graph-overlay path')).toHaveLength(2);
  hold = true;
  const updated = change === 'remove node' ? { ...tasks[1], closed: true, status: 'blocked', blocked_reason: 'closed: user' } : { ...tasks[1], links: ['c'] };
  await act(async () => store.rows({ source: 'A', tasks: [updated] }));
  await waitFor(() => expect(jobs).toHaveLength(1));
  expect(node(key('b'))).toBeTruthy();
  expect(group().querySelectorAll('.graph-overlay path')).toHaveLength(2);
  assertConnectedGraph();
  await act(async () => jobs[0].reject(new Error('layout refresh failed')));
  expect(screen.getByRole('alert').textContent).toContain('layout refresh failed');
  expect(node(key('b'))).toBeTruthy(); assertConnectedGraph();
  await user.click(within(group()).getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(jobs).toHaveLength(2));
  assertConnectedGraph();
  await act(async () => jobs[1].resolve(await calculate(jobs[1].input)));
  await waitFor(() => expect(group().querySelectorAll('.graph-overlay path')).toHaveLength(0));
  expect(Boolean(node(key('b')))).toBe(change !== 'remove node');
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
  await laidOut(); expect(group('["B","g"]')).toBeTruthy(); expect(group()).toBeUndefined();
  await act(async () => { jobs[0].resolve(await calculate(jobs[0].input)); jobs[1].reject(new Error('late failure')); });
  expect(screen.queryByText('late failure')).toBeNull(); expect(group()).toBeUndefined();
  await act(async () => store.rows({ source: 'B', tasks: [{ id: 'e', goal: 'g', seq: 6, title: 'New node', status: 'pending', links: ['a'] }] }));
  await waitFor(() => expect(jobs).toHaveLength(5));
  await act(async () => jobs[4].reject(new Error('refresh unavailable')));
  expect(screen.getByRole('alert').textContent).toContain('refresh unavailable');
  expect(screen.getByRole('alert').textContent).toContain('마지막 확인');
  expect(node(key('a', 'B'), '["B","g"]')).toBeTruthy();
});
