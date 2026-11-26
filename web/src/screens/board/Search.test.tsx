import { Activity, Profiler, StrictMode } from 'react';
import { act, render, screen } from '@testing-library/react';
import { beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { ConsoleDataProvider, useDataSelector } from '../../data';
import type { ConsoleStore } from '../../data';
import { base } from '../../data/test-helpers';
import { boardData, searchMessage } from './model';
import type { Project } from './model';
import { useBoardSearch } from './search';
import type { BoardSearchState } from './search';
import { fixture, projects, result, task } from './search-test-helpers';

beforeEach(() => applyLanguage({ langCode: 'ko', languages: [],
  t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, n: string) => String(args[Number(n)])) }));

function State({ value }: { value: BoardSearchState }) {
  return <><output data-testid="loading">{String(value.loading)}</output>
    <output data-testid="result">{value.result?.matches.map(row => row.project + '/' + row.id).join(',') ?? 'unconfirmed'}</output>
    <output data-testid="error">{value.error?.message || searchMessage(value.result)}</output>
    <output data-testid="at">{value.at}</output></>;
}
function Probe({ query = 'needle', project = '', sources = projects, detailAddress = '' }: {
  query?: string; project?: string; sources?: readonly Project[]; detailAddress?: string;
}) {
  const value = useBoardSearch(query, project, sources, detailAddress), state = useDataSelector(state => state);
  const data = boardData(state, sources, project, query, value.result);
  return <><State value={value} /><output data-testid="rows">{data.rows.map(row => row.project + '/' + row.title).join(',')}</output>
    <button onClick={value.refresh}>refresh</button></>;
}
const settle = () => act(async () => {});
const text = (id: string) => screen.getByTestId(id).textContent;
function signal(store: ConsoleStore, table = 'tasks', project = 'A') { store.tables({ project, tables: [table] }); }

it.each([
  ['initial', 'before', 200], ['initial', 'before', 500], ['initial', 'after', 200], ['initial', 'after', 500],
  ['refresh', 'before', 200], ['refresh', 'before', 500], ['refresh', 'after', 200], ['refresh', 'after', 500],
] as const)('resumes cancelled %s demand exactly once %s abort settlement (late %s)', async (phase, timing, status) => {
  const { requests, store } = fixture();
  const draw = (active: boolean) => <ConsoleDataProvider store={store}>
    <Activity mode={active ? 'visible' : 'hidden'}><Probe /></Activity></ConsoleDataProvider>;
  const view = render(draw(true)); await settle();
  if (phase === 'refresh') {
    await act(async () => requests.calls[0].reply(result()));
    act(() => signal(store)); await settle();
  }
  const cancelled = requests.calls.length - 1, confirmed = text('at');
  view.rerender(draw(false));
  expect(requests.calls[cancelled].init.signal?.aborted).toBe(true);
  if (timing === 'after') await settle();
  view.rerender(draw(true)); await settle();
  const resumed = cancelled + 1;
  expect(requests.calls).toHaveLength(resumed + 1);
  expect(text('loading')).toBe('true');
  expect(text('result')).toBe(phase === 'initial' ? 'unconfirmed' : 'A/t');
  await act(async () => requests.calls[cancelled].reply(status === 200 ? result('needle', [task({ id: 'obsolete' })]) : { error: 'obsolete error' }, status));
  expect(text('loading')).toBe('true');
  expect(text('error')).toBe('');
  expect(text('at')).toBe(confirmed);
  await act(async () => requests.calls[resumed].reply(result('needle', [task({ id: 'fresh' })])));
  expect(text('result')).toBe('A/fresh'); expect(text('loading')).toBe('false');
  expect(text('at')).not.toBe('');
  // An old cleanup cannot consume the resumed round or create an extra round.
  await settle(); expect(requests.calls).toHaveLength(resumed + 1);
  expect(store.api.errors.getSnapshot().notices).toHaveLength(0);
  view.rerender(draw(false)); view.rerender(draw(true)); await settle();
  expect(requests.calls).toHaveLength(resumed + 1);
});

it('replays the hook effect in StrictMode and does not read an empty query', async () => {
  const { requests, store } = fixture();
  const draw = (query: string) => <StrictMode><ConsoleDataProvider store={store}><Probe query={query} /></ConsoleDataProvider></StrictMode>;
  const view = render(draw('')); await settle();
  act(() => { signal(store); store.base(base()); }); await settle();
  expect(requests.calls).toHaveLength(0);
  view.rerender(draw('needle')); await settle(); expect(requests.calls).toHaveLength(1);
  await act(async () => requests.calls[0].reply(result()));
  expect(text('result')).toBe('A/t'); expect(text('loading')).toBe('false');
  view.rerender(draw('')); await settle();
  act(() => signal(store)); await settle(); expect(requests.calls).toHaveLength(1);
});

it.each(['query', 'project', 'membership', 'clear', 'unmount'] as const)('cancels on %s change and rejects obsolete completion', async change => {
  const { requests, store } = fixture();
  const draw = (query = 'needle', project = '', sources = projects) =>
    <ConsoleDataProvider store={store}><Probe query={query} project={project} sources={sources} /></ConsoleDataProvider>;
  const view = render(draw()); await settle();
  if (change === 'unmount') view.unmount();
  else if (change === 'clear') view.rerender(draw(''));
  else if (change === 'query') view.rerender(draw('new query'));
  else if (change === 'project') view.rerender(draw('needle', 'B'));
  else view.rerender(draw('needle', '', [projects[0], { ...projects[1], error: 'offline' }]));
  await settle();
  expect(requests.calls[0].init.signal?.aborted).toBe(true);
  const replacement = !['clear', 'unmount'].includes(change);
  expect(requests.calls).toHaveLength(replacement ? 2 : 1);
  if (replacement) {
    const params = new URL(requests.calls[1].path, 'http://console.local').searchParams;
    expect(params.get('q')).toBe(change === 'query' ? 'new query' : 'needle');
    expect(params.get('project')).toBe(change === 'project' ? 'B' : '');
    await act(async () => requests.calls[1].reply(result(params.get('q')!, [task({ project: change === 'membership' ? 'A' : 'B', id: 'new' })])));
  }
  await act(async () => requests.calls[0].reply({ error: 'old failure' }, 500));
  expect(store.api.errors.getSnapshot().notices).toHaveLength(0);
  if (replacement) { expect(text('result')).toBe(change === 'membership' ? 'A/new' : 'B/new'); expect(text('loading')).toBe('false'); }
  else if (change === 'clear') expect(text('result')).toBe('unconfirmed');
});

it('coalesces rows/base and relevant tables, queues one follow-up, and uses server keys with live metadata', async () => {
  const { requests, store } = fixture();
  render(<ConsoleDataProvider store={store}><Probe /></ConsoleDataProvider>); await settle();
  act(() => {
    store.rows({ source: 'A', tasks: [task({ title: 'Live nonmatching text' })] });
    signal(store); signal(store, 'goals'); signal(store, 'task_edges'); store.base(base('B'));
  }); await settle(); expect(requests.calls).toHaveLength(1);
  await act(async () => requests.calls[0].reply(result()));
  expect(requests.calls).toHaveLength(2);
  expect(text('rows')).toBe('A/Live nonmatching text');
  await act(async () => requests.calls[1].reply(result('needle', [task({ project: 'B' })])));
  expect(text('rows')).toBe('B/First');
  act(() => { signal(store, 'events'); signal(store, 'usage'); signal(store, 'quotas'); });
  await settle(); expect(requests.calls).toHaveLength(2);
  act(() => { signal(store); signal(store, 'goals'); signal(store, 'task_edges'); });
  await settle(); expect(requests.calls).toHaveLength(3);
  await act(async () => requests.calls[2].reply(result()));
  await settle(); expect(requests.calls).toHaveLength(3);
  for (const table of ['runs', 'run_control', 'human_questions', 'task_inputs']) {
    const before = requests.calls.length;
    act(() => signal(store, table)); await settle();
    expect(requests.calls).toHaveLength(before + 1);
    await act(async () => requests.calls[before].reply(result()));
  }
  const beforeBase = requests.calls.length;
  act(() => store.base(base())); await settle(); expect(requests.calls).toHaveLength(beforeBase + 1);
});

it('isolates the selected source but observes project registry changes from any source', async () => {
  const { requests, store } = fixture();
  render(<ConsoleDataProvider store={store}><Probe project="B" /></ConsoleDataProvider>); await settle();
  await act(async () => requests.calls[0].reply(result('needle', [task({ project: 'B' })])));
  act(() => { signal(store); store.rows({ source: 'A', tasks: [task({ title: 'other' })] }); store.base(base()); });
  await settle(); expect(requests.calls).toHaveLength(1);
  act(() => signal(store, 'projects')); await settle(); expect(requests.calls).toHaveLength(2);
  await act(async () => requests.calls[1].reply(result('needle', [task({ project: 'B' })])));
  act(() => signal(store, 'tasks', 'B')); await settle(); expect(requests.calls).toHaveLength(3);
});

it.each([['initial', false], ['refresh', false], ['failed', false], ['refresh', true]] as const)(
  'defers hidden reads and resumes %s demand once (hidden changes: %s)', async (phase, changed) => {
  const { requests, store } = fixture(false);
  render(<ConsoleDataProvider store={store}><Probe project="B" /></ConsoleDataProvider>); await settle();
  expect(requests.calls).toHaveLength(0);
  act(() => store.setVisible(true)); await settle();
  if (phase !== 'initial') {
    await act(async () => requests.calls[0].reply(phase === 'failed' ? { error: 'failed' } : result('needle', [task({ project: 'B' })]), phase === 'failed' ? 500 : 200));
    if (phase === 'refresh') { act(() => signal(store, 'tasks', 'B')); await settle(); }
  }
  const before = requests.calls.length;
  act(() => store.setVisible(false));
  if (phase !== 'failed') expect(requests.calls[before - 1].init.signal?.aborted).toBe(true);
  expect(text('loading')).toBe('false');
  if (changed) act(() => { signal(store, 'tasks', 'B'); signal(store, 'goals', 'B'); });
  await settle(); expect(requests.calls).toHaveLength(before);
  act(() => store.setVisible(true)); await settle(); expect(requests.calls).toHaveLength(before + 1);
  await act(async () => requests.calls[before].reply(result('needle', [])));
  expect(text('result')).toBe(''); expect(text('error')).toBe('');
  await settle(); expect(requests.calls).toHaveLength(before + 1);
});

it('retains the last success and observation time on failure, distinguishes partial results from confirmed zero, and retries explicitly', async () => {
  const { requests, store } = fixture();
  render(<ConsoleDataProvider store={store}><Probe /></ConsoleDataProvider>); await settle();
  await act(async () => requests.calls[0].reply({ error: 'first failure' }, 500));
  expect(text('result')).toBe('unconfirmed'); expect(text('at')).toBe(''); expect(text('error')).toBe('first failure');
  await settle(); expect(requests.calls).toHaveLength(1);
  act(() => screen.getByRole('button', { name: 'refresh' }).click()); await settle();
  const partial = { ...result(), partial: true, registry_error: 'registry failed', projects: [projects[0], { ...projects[1], error: 'offline' }] };
  await act(async () => requests.calls[1].reply(partial));
  expect(text('result')).toBe('A/t'); expect(text('error')).toContain('Beta: offline'); expect(text('error')).toContain('registry failed');
  const at = text('at'); expect(at).not.toBe('');
  act(() => signal(store)); await settle();
  await act(async () => requests.calls[2].reply({ error: 'update failure' }, 500));
  expect(text('result')).toBe('A/t'); expect(text('at')).toBe(at); expect(text('error')).toBe('update failure');
  act(() => signal(store)); await settle();
  await act(async () => requests.calls[3].reply({ ...partial, matches: [], goals: [] }));
  expect(text('result')).toBe(''); expect(text('error')).toContain('offline');
  act(() => signal(store)); await settle();
  await act(async () => requests.calls[4].reply(result('needle', [])));
  expect(text('result')).toBe(''); expect(text('error')).toBe('');
  expect(store.api.errors.getSnapshot().area).toBeNull();
});

it('coalesces in-flight refresh clicks into one follow-up without aborting the running search', async () => {
  const { requests, store } = fixture();
  render(<ConsoleDataProvider store={store}><Probe /></ConsoleDataProvider>); await settle();
  expect(requests.calls).toHaveLength(1);
  expect(requests.calls[0].init.signal?.aborted).toBe(false);
  act(() => {
    screen.getByRole('button', { name: 'refresh' }).click();
    screen.getByRole('button', { name: 'refresh' }).click();
  });
  await settle();
  expect(requests.calls).toHaveLength(1);
  expect(requests.calls[0].init.signal?.aborted).toBe(false);
  await act(async () => requests.calls[0].reply(result('needle', [task({ id: 'first' })])));
  expect(requests.calls).toHaveLength(2);
  expect(text('result')).toBe('A/first');
  expect(text('loading')).toBe('true');
  await act(async () => requests.calls[1].reply(result('needle', [task({ id: 'second' })])));
  expect(requests.calls).toHaveLength(2);
  expect(text('result')).toBe('A/second');
  expect(text('loading')).toBe('false');
});

it('skips host commits on tables, rows, base and visibility changes while the query is empty', async () => {
  const { requests, store } = fixture();
  let commits = 0;
  function IdleSearch() {
    useBoardSearch('', 'A', projects);
    return null;
  }
  render(<ConsoleDataProvider store={store}><Profiler id="idle-search" onRender={() => { commits++; }}><IdleSearch /></Profiler></ConsoleDataProvider>);
  await settle();
  commits = 0;
  act(() => {
    signal(store, 'tasks', 'A');
    signal(store, 'goals', 'A');
    signal(store, 'projects', 'B');
    store.rows({ source: 'A', tasks: [task({ title: 'Changed' })] });
    store.base(base('A'));
    store.setVisible(false);
    store.setVisible(true);
  });
  await settle();
  expect(commits).toBe(0);
  expect(requests.calls).toHaveLength(0);
});

it.each(['initial', 'refresh'] as const)('replaces an in-flight same-query %s search when detail opens or closes and discards cancelled success/error', async phase => {
  const { requests, store } = fixture();
  const draw = (detailAddress: string) => <ConsoleDataProvider store={store}><Probe detailAddress={detailAddress} /></ConsoleDataProvider>;
  const view = render(draw(phase === 'initial' ? '["A","g","t"]' : ''));
  await settle();
  if (phase === 'refresh') {
    await act(async () => requests.calls[0].reply(result('needle', [task({ project: 'A', id: 'before' })])));
    expect(text('result')).toBe('A/before');
    act(() => signal(store)); await settle();
  }
  const stale = requests.calls.length - 1;
  expect(text('loading')).toBe('true');

  // Closing detail (initial) or opening detail (refresh) aborts and replaces the in-flight search.
  view.rerender(draw(phase === 'initial' ? '' : '["A","g","t"]'));
  await settle();
  expect(requests.calls[stale].init.signal?.aborted).toBe(true);
  expect(requests.calls).toHaveLength(stale + 2);
  expect(text('loading')).toBe('true');

  await act(async () => requests.calls[stale + 1].reply(result('needle', [task({ project: 'B', id: 'fresh' })])));
  expect(text('result')).toBe('B/fresh');
  expect(text('loading')).toBe('false');

  // Late cancelled response (success or 500 error) never overwrites or reports an error.
  await act(async () => requests.calls[stale].reply(
    phase === 'initial' ? result('needle', [task({ project: 'A', id: 'obsolete' })]) : { error: 'late detail search error' },
    phase === 'initial' ? 200 : 500,
  ));
  expect(text('result')).toBe('B/fresh');
  expect(text('error')).toBe('');
  expect(store.api.errors.getSnapshot().notices).toHaveLength(0);

  // Settled search does not re-fetch when detail opens or closes on the same query.
  const settledCount = requests.calls.length;
  view.rerender(draw(phase === 'initial' ? '["A","g","t"]' : ''));
  await settle();
  expect(requests.calls).toHaveLength(settledCount);
});
