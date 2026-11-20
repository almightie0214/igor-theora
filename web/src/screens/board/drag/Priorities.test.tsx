import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Document as DOMDocument } from 'happy-dom';
import { afterAll, afterEach, beforeAll, beforeEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../../data';
import { Requests } from '../../../data/test-helpers';
import { PanelLayout } from '../../../shell/PanelLayout';
import { ExecutionProvider, useExecution } from '../../detail/ExecutionControls';
import type { ExecutionControl, Task } from '../../detail/types';
import type { Project } from '../model';
import {
  eligiblePriorityItems, movePriorityOrder, priorityEligible, priorityRank,
  removePriorityOrder, reorderPriorityOrder, togglePriorityOrder, usePriorities,
} from './Priorities';
import type { PriorityGoal, PriorityRef, PriorityState } from './Priorities';
import { priorityPanelDetail } from './PriorityPanel';
import { removalFocusDestination } from './menu-handoff';
import { canStartPriorityDrag, priorityDragType, reorderedPriorityIds } from './priority-input';

const defaultLanguage = { langCode, languages, t };
const documentConstructor = window.Document;
beforeAll(() => Object.defineProperty(window, 'Document', { configurable: true, value: DOMDocument }));
afterAll(() => Object.defineProperty(window, 'Document', { configurable: true, value: documentConstructor }));
const projects: readonly Project[] = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
const control = (generation = 10, available = true): ExecutionControl => ({ available, generation, auto_start: false });
const accepted = (project: string, generation: number, extra: Record<string, unknown> = {}) =>
  ({ project, accepted: true, generation, control: control(generation), ...extra });
const goal = (id: string, extra: Partial<PriorityGoal> = {}): PriorityGoal =>
  ({ id, project: 'A', title: `Goal ${id}`, status: 'open', total: 2, done: 0, priority: 0, ...extra });
const body = (requests: Requests, index: number) => JSON.parse(String(requests.calls[index].init.body));

beforeEach(() => {
  localStorage.clear();
  applyLanguage({ ...defaultLanguage, t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, i: string) => String(args[Number(i)])) });
});
afterEach(() => applyLanguage(defaultLanguage));

const mixedGoals: readonly PriorityGoal[] = [
  goal('finished', { status: 'done', priority: 1 }),
  goal('b', { priority: 2 }),
  goal('c', { priority: 3 }),
  goal('closed-status', { status: 'closed', priority: 4 }),
  goal('closed-flag', { closed: true, priority: 5 }),
  goal('theora-compare-1', { priority: 6 }),
  goal('z', { priority: 0 }),
  goal('b', { project: 'B', priority: 2 }),
  goal('c', { project: 'B', priority: 1 }),
];

it.each([
  { name: 'normal gapped numbers 2,3 map to display ranks 1,2 and exclude ended/internal', project: 'A', pending: null, ids: ['b', 'c'],
    ranks: [['A', 'b', 1], ['A', 'c', 2], ['A', 'finished', 0], ['A', 'closed-status', 0], ['A', 'closed-flag', 0], ['A', 'theora-compare-1', 0], ['A', 'z', 0], ['B', 'b', 0]] as const },
  { name: 'same Goal ids in project B are isolated from project A', project: 'B', pending: null, ids: ['c', 'b'],
    ranks: [['B', 'c', 1], ['B', 'b', 2], ['A', 'c', 0], ['A', 'b', 0]] as const },
  { name: 'pending order uses list position during save and excludes ended/internal/duplicates', project: 'A', pending: ['z', 'c', 'finished', 'b', 'c', 'theora-compare-1'], ids: ['z', 'c', 'b'],
    ranks: [['A', 'z', 1], ['A', 'c', 2], ['A', 'b', 3], ['A', 'finished', 0], ['A', 'theora-compare-1', 0]] as const },
  { name: 'empty pending order yields empty display list and rank 0', project: 'A', pending: [] as string[], ids: [],
    ranks: [['A', 'b', 0], ['A', 'c', 0]] as const },
])('pure priority list and rank: $name', ({ project, pending, ids, ranks }) => {
  const items = eligiblePriorityItems(mixedGoals, project, pending);
  expect(items.map(item => item.id)).toEqual(ids);
  for (const [source, id, expected] of ranks) expect(priorityRank(items, source, id)).toBe(expected);
});

it.each([
  ['open', goal('g'), true],
  ['done', goal('g', { status: 'done' }), false],
  ['closed status', goal('g', { status: 'closed' }), false],
  ['closed flag', goal('g', { closed: true }), false],
  ['internal', goal('theora-wiki'), false],
  ['empty id', goal(''), false],
])('priority eligibility checks %s', (_label, item, expected) => {
  expect(priorityEligible(item)).toBe(expected);
});

it.each([
  { op: 'toggle add', result: togglePriorityOrder(mixedGoals, 'A', ['b', 'c'], 'z'), expected: ['b', 'c', 'z'] },
  { op: 'toggle remove', result: togglePriorityOrder(mixedGoals, 'A', ['b', 'c'], 'b'), expected: ['c'] },
  { op: 'toggle done rejected', result: togglePriorityOrder(mixedGoals, 'A', ['b', 'c'], 'finished'), expected: null },
  { op: 'toggle closed rejected', result: togglePriorityOrder(mixedGoals, 'A', ['b', 'c'], 'closed-status'), expected: null },
  { op: 'toggle internal rejected', result: togglePriorityOrder(mixedGoals, 'A', ['b', 'c'], 'theora-compare-1'), expected: null },
  { op: 'toggle unknown rejected', result: togglePriorityOrder(mixedGoals, 'A', ['b', 'c'], 'missing'), expected: null },
  { op: 'remove present', result: removePriorityOrder(mixedGoals, 'A', ['b', 'c'], 'c'), expected: ['b'] },
  { op: 'remove absent rejected', result: removePriorityOrder(mixedGoals, 'A', ['b', 'c'], 'z'), expected: null },
  { op: 'move up', result: movePriorityOrder(['b', 'c'], 'c', -1), expected: ['c', 'b'] },
  { op: 'move down', result: movePriorityOrder(['b', 'c'], 'b', 1), expected: ['c', 'b'] },
  { op: 'move top boundary no-op', result: movePriorityOrder(['b', 'c'], 'b', -1), expected: null },
  { op: 'move bottom boundary no-op', result: movePriorityOrder(['b', 'c'], 'c', 1), expected: null },
  { op: 'move absent no-op', result: movePriorityOrder(['b', 'c'], 'z', -1), expected: null },
  { op: 'reorder valid ids', result: reorderPriorityOrder(mixedGoals, 'A', ['b', 'c'], ['c', 'b']), expected: ['c', 'b'] },
  { op: 'reorder valid refs', result: reorderPriorityOrder(mixedGoals, 'A', ['b', 'c'], [{ project: 'A', id: 'c' }, { project: 'A', id: 'b' }]), expected: ['c', 'b'] },
  { op: 'reorder same order no-op', result: reorderPriorityOrder(mixedGoals, 'A', ['b', 'c'], ['b', 'c']), expected: null },
  { op: 'reorder cross-project ref with identical id rejected', result: reorderPriorityOrder(mixedGoals, 'A', ['b', 'c'], [{ project: 'B', id: 'c' }, { project: 'A', id: 'b' }]), expected: null },
  { op: 'reorder non-permutation rejected', result: reorderPriorityOrder(mixedGoals, 'A', ['b', 'c'], ['c', 'z']), expected: null },
  { op: 'reorder duplicate rejected', result: reorderPriorityOrder(mixedGoals, 'A', ['b', 'c'], ['b', 'b']), expected: null },
  { op: 'reorder length mismatch rejected', result: reorderPriorityOrder(mixedGoals, 'A', ['b', 'c'], ['c']), expected: null },
])('pure order transition: $op', ({ result, expected }) => {
  expect(result).toEqual(expected);
});

function harness(options: {
  goalsA?: readonly PriorityGoal[]; goalsB?: readonly PriorityGoal[];
  controlA?: ExecutionControl; controlB?: ExecutionControl; peerScope?: string;
  fetch?: (path: string, init: RequestInit) => Promise<Response>;
} = {}) {
  const requests = new Requests();
  const api = new ApiClient(options.fetch ?? requests.fetch);
  const store = new ConsoleStore(api);
  store.setVisible(true);
  store.base({
    sources: [
      { project: 'A', current: true, after: 1, snapshot: {
        project: { id: 'A', name: 'Alpha' }, execution: options.controlA ?? control(10),
        goals: options.goalsA ?? [
          goal('done-first', { status: 'done', priority: 1 }),
          goal('b', { priority: 2 }), goal('c', { priority: 3 }),
          goal('closed-goal', { status: 'closed', priority: 4 }),
          goal('theora-internal', { priority: 5 }), goal('z', { priority: 0 }),
        ],
      } },
      { project: 'B', after: 1, snapshot: {
        project: { id: 'B', name: 'Beta' }, execution: options.controlB ?? control(20),
        goals: options.goalsB ?? [goal('b', { project: 'B', priority: 2 }), goal('c', { project: 'B', priority: 1 })],
      } },
    ],
  });
  const states = new Map<string, PriorityState>();
  let execution!: ReturnType<typeof useExecution>;
  function Consumer({ scope = '', name = 'main' }: { scope?: string; name?: string }) {
    execution = useExecution();
    states.set(name, usePriorities(projects, scope));
    return null;
  }
  const tree = (scope = '', mounted = true) => (
    <ConsoleDataProvider store={store}><ExecutionProvider>
      {mounted ? <Consumer key={scope} scope={scope} /> : null}
      {options.peerScope !== undefined && <Consumer name="peer" scope={options.peerScope} />}
    </ExecutionProvider></ConsoleDataProvider>
  );
  const view = render(tree());
  return {
    requests, store,
    get state() { return states.get('main')!; },
    get peer() { return states.get('peer')!; },
    get execution() { return execution; },
    swap: (scope: string) => view.rerender(tree(scope, true)),
    unmountConsumer: () => view.rerender(tree('', false)),
    remountConsumer: (scope = '') => view.rerender(tree(scope, true)),
    unmount: view.unmount,
  };
}

it('computes display ranks 1,2 from gapped stored numbers 2,3 both normally and during save, isolates identical ids across projects, and blocks no-op/ineligible actions', async () => {
  const h = harness();
  expect(h.state.groups.map(group => group.project.id)).toEqual(['A', 'B']);
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(['b', 'c']);
  expect(h.state.rankOf('A', 'b')).toBe(1);
  expect(h.state.rankOf('A', 'c')).toBe(2);
  for (const excluded of ['done-first', 'closed-goal', 'theora-internal', 'z']) expect(h.state.rankOf('A', excluded)).toBe(0);
  expect(h.state.itemsOf('B').map(item => item.id)).toEqual(['c', 'b']);
  expect(h.state.rankOf('B', 'c')).toBe(1);
  expect(h.state.rankOf('B', 'b')).toBe(2);

  const noopChecks = await Promise.all([
    h.state.toggle('A', 'done-first'), h.state.toggle('A', 'closed-goal'),
    h.state.toggle('A', 'theora-internal'), h.state.toggle('A', 'missing'),
    h.state.remove('A', 'z'), h.state.move('A', 'b', -1), h.state.move('A', 'c', 1),
    h.state.reorder('A', ['b', 'c']),
    h.state.reorder('A', [{ project: 'B', id: 'c' }, { project: 'A', id: 'b' }] as readonly PriorityRef[]),
  ]);
  expect(noopChecks.every(result => !result.sent)).toBe(true);
  expect(h.requests.calls).toHaveLength(0);

  let savePromise!: ReturnType<PriorityState['toggle']>;
  act(() => { savePromise = h.state.toggle('A', 'z'); });
  await waitFor(() => expect(h.requests.calls).toHaveLength(1));
  expect(h.requests.calls[0].path).toBe('/execution/priority?project=A');
  expect(body(h.requests, 0)).toEqual({ project: 'A', goals: ['b', 'c', 'z'], expected_generation: 10 });
  expect(h.state.groupOf('A')).toMatchObject({ busy: true, unconfirmed: true, error: '' });
  expect(h.state.rankOf('A', 'b')).toBe(1);
  expect(h.state.rankOf('A', 'c')).toBe(2);
  expect(h.state.rankOf('A', 'z')).toBe(3);
  expect(h.state.rankOf('A', 'done-first')).toBe(0);
  expect(h.state.groupOf('B')).toMatchObject({ busy: false, unconfirmed: false });

  // Project B remains independently editable while A is locked.
  let saveB!: ReturnType<PriorityState['move']>;
  act(() => { saveB = h.state.move('B', 'b', -1); });
  await waitFor(() => expect(h.requests.calls).toHaveLength(2));
  expect(body(h.requests, 1)).toEqual({ project: 'B', goals: ['b', 'c'], expected_generation: 20 });
  expect(h.state.rankOf('B', 'b')).toBe(1);
  expect(h.state.rankOf('B', 'c')).toBe(2);

  await act(async () => { h.requests.calls[0].reply(accepted('A', 11)); h.requests.calls[1].reply(accepted('B', 21)); await Promise.all([savePromise, saveB]); });
  act(() => {
    h.store.rows({ source: 'A', execution: control(11), goals: [goal('b', { priority: 1 }), goal('c', { priority: 2 }), goal('z', { priority: 3 })] });
    h.store.rows({ source: 'B', execution: control(21), goals: [goal('b', { project: 'B', priority: 1 }), goal('c', { project: 'B', priority: 2 })] });
  });
  expect(h.state.groupOf('A').busy).toBe(false);
  expect(h.state.groupOf('B').busy).toBe(false);
  expect(h.requests.calls).toHaveLength(2);
});

it('locks from HTTP acceptance until matching SSE generation arrives (late SSE) and never resurrects busy after settling', async () => {
  const h = harness();
  let save!: ReturnType<PriorityState['reorder']>;
  act(() => { save = h.state.reorder('A', ['c', 'b']); });
  await waitFor(() => expect(h.requests.calls).toHaveLength(1));
  expect((await h.state.toggle('A', 'z')).sent).toBe(false);

  await act(async () => { h.requests.calls[0].reply(accepted('A', 11)); await save; });
  expect(h.state.groupOf('A')).toMatchObject({ busy: true, unconfirmed: true, error: '' });
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(['c', 'b']);
  expect((await h.state.toggle('A', 'z')).sent).toBe(false);
  expect(h.requests.calls).toHaveLength(1);

  // Older generation on A and higher generation on B do not unlock A.
  act(() => {
    h.store.rows({ source: 'A', execution: control(10), goals: [goal('b', { title: 'Updated b', priority: 2 })] });
    h.store.rows({ source: 'B', execution: control(99) });
  });
  expect(h.state.groupOf('A')).toMatchObject({ busy: true, unconfirmed: true });
  expect(h.state.itemsOf('A').map(item => [item.id, item.title])).toEqual([['c', 'Goal c'], ['b', 'Updated b']]);

  act(() => {
    h.store.rows({ source: 'A', execution: control(11), goals: [goal('c', { priority: 1 }), goal('b', { title: 'Updated b', priority: 2 })] });
  });
  expect(h.state.groupOf('A')).toMatchObject({ busy: false, unconfirmed: false });
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(['c', 'b']);

  // Settled pending entry is permanently deleted and never resurrects on unavailable/missing generation.
  act(() => h.store.rows({ source: 'A', execution: { available: false } }));
  expect(h.state.groupOf('A')).toMatchObject({ busy: false, unconfirmed: false, available: false });
  expect((await h.state.toggle('A', 'z')).sent).toBe(false);

  act(() => h.store.rows({ source: 'A', execution: control(11) }));
  let next!: ReturnType<PriorityState['remove']>;
  act(() => { next = h.state.remove('A', 'c'); });
  await waitFor(() => expect(h.requests.calls).toHaveLength(2));
  expect(body(h.requests, 1)).toEqual({ project: 'A', goals: ['b'], expected_generation: 11 });
  await act(async () => { h.requests.calls[1].reply(accepted('A', 12)); await next; });
});

it('keeps busy until HTTP reply when SSE arrives early, then unlocks immediately upon acceptance or rolls back to early SSE on conflict', async () => {
  const h = harness();
  let save!: ReturnType<PriorityState['reorder']>;
  act(() => { save = h.state.reorder('A', ['c', 'b']); });
  await waitFor(() => expect(h.requests.calls).toHaveLength(1));

  act(() => {
    h.store.rows({ source: 'A', execution: control(11), goals: [goal('c', { priority: 1 }), goal('b', { priority: 2 })] });
  });
  expect(h.state.groupOf('A')).toMatchObject({ busy: true, unconfirmed: true });
  expect((await h.state.toggle('A', 'z')).sent).toBe(false);

  await act(async () => { h.requests.calls[0].reply(accepted('A', 11)); await save; });
  expect(h.state.groupOf('A')).toMatchObject({ busy: false, unconfirmed: false });
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(['c', 'b']);

  let conflict!: ReturnType<PriorityState['toggle']>;
  act(() => { conflict = h.state.toggle('A', 'z'); });
  await waitFor(() => expect(h.requests.calls).toHaveLength(2));
  expect(body(h.requests, 1)).toEqual({ project: 'A', goals: ['c', 'b', 'z'], expected_generation: 11 });
  // Another writer updates SSE to generation 12 before our 409 reply arrives.
  act(() => {
    h.store.rows({ source: 'A', execution: control(12), goals: [goal('b', { priority: 1 }), goal('c', { priority: 0 }), goal('z', { priority: 0 })] });
  });
  expect(h.state.groupOf('A')).toMatchObject({ busy: true, unconfirmed: true });
  await act(async () => {
    h.requests.calls[1].reply({ project: 'A', accepted: false, generation: 12, error: 'generation changed' }, 409);
    await conflict;
  });
  expect(h.state.groupOf('A')).toMatchObject({ busy: false, unconfirmed: false, error: 'generation changed' });
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(['b']);
  expect(h.requests.calls).toHaveLength(2);
});

it.each([
  { mode: 'conflict 409', status: 409, reply: { project: 'A', accepted: false, generation: 25, error: 'generation changed' }, error: 'generation changed', nextGen: 25, lockedAfter: false },
  { mode: 'refused 400', status: 400, reply: { project: 'A', accepted: false, generation: 10, error: 'refused priority' }, error: 'refused priority', nextGen: 10, lockedAfter: false },
  { mode: 'foreign source', status: 200, reply: accepted('B', 99), error: '명령 출처가 일치하지 않습니다.', nextGen: 10, lockedAfter: false },
  { mode: 'missing generation', status: 200, reply: { project: 'A', accepted: true }, error: '명령 출처의 실행 상태를 확인할 수 없습니다.', nextGen: 10, lockedAfter: false },
  { mode: 'network failure', status: 0, reply: null, error: 'network lost', nextGen: 10, lockedAfter: false },
  { mode: 'accepted with wake error', status: 500, reply: accepted('A', 11, { error: 'wake failed' }), error: 'wake failed', nextGen: 11, lockedAfter: true },
])('handles $mode without follow-up GET', async ({ mode, status, reply, error, nextGen, lockedAfter }) => {
  const requests = new Requests();
  let failFirst = mode === 'network failure';
  const h = harness({
    fetch: async (path, init) => {
      if (failFirst) { failFirst = false; requests.calls.push({ path, init, reply: () => {} }); throw new Error('network lost'); }
      return requests.fetch(path, init);
    },
  });
  let save!: ReturnType<PriorityState['reorder']>;
  act(() => { save = h.state.reorder('A', ['c', 'b']); });
  await waitFor(() => expect(requests.calls).toHaveLength(1));
  await act(async () => {
    if (mode !== 'network failure') requests.calls[0].reply(reply, status);
    await save;
  });
  expect(requests.calls).toHaveLength(1);
  expect(h.state.groupOf('A').error).toBe(error);
  expect(h.state.groupOf('A').busy).toBe(lockedAfter);
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(lockedAfter ? ['c', 'b'] : ['b', 'c']);

  if (lockedAfter) {
    act(() => h.store.rows({ source: 'A', execution: control(11), goals: [goal('c', { priority: 1 }), goal('b', { priority: 2 })] }));
    expect(h.state.groupOf('A').busy).toBe(false);
  }
  let retry!: ReturnType<PriorityState['toggle']>;
  act(() => { retry = h.state.toggle('A', 'z'); });
  await waitFor(() => expect(requests.calls).toHaveLength(2));
  expect(h.state.groupOf('A').error).toBe('');
  expect(body(requests, 1).expected_generation).toBe(nextGen);
  await act(async () => {
    requests.calls[1].reply(accepted('A', nextGen + 1));
    await retry;
  });
});

it('preserves pending lock, order, error and panelOpen across all/single project consumer swaps and empty mounts', async () => {
  const h = harness();
  expect(h.state.panelOpen).toBe(false);
  act(() => h.state.togglePanel());
  expect(h.state.panelOpen).toBe(true);
  expect(localStorage.getItem('priorityPanel')).toBe('on');

  let save!: ReturnType<PriorityState['reorder']>;
  act(() => { save = h.state.reorder('A', ['c', 'b']); });
  await waitFor(() => expect(h.requests.calls).toHaveLength(1));

  // Swap from all-project consumer to single-project B consumer while A is in flight; trigger an error on B.
  h.swap('B');
  expect(h.state.panelOpen).toBe(true);
  expect(h.state.groups.map(group => group.project.id)).toEqual(['B']);
  expect(h.state.groupOf('A')).toMatchObject({ busy: true, unconfirmed: true });
  let failB!: ReturnType<PriorityState['move']>;
  act(() => { failB = h.state.move('B', 'b', -1); });
  await waitFor(() => expect(h.requests.calls).toHaveLength(2));

  await act(async () => {
    h.requests.calls[0].reply(accepted('A', 11));
    h.requests.calls[1].reply({ project: 'B', accepted: false, generation: 20, error: 'beta refused' }, 400);
    await Promise.all([save, failB]);
  });

  // Swap back to all-project consumer: A is still locked awaiting SSE generation 11, and B keeps its error.
  h.swap('');
  expect(h.state.panelOpen).toBe(true);
  expect(h.state.groupOf('A')).toMatchObject({ busy: true, unconfirmed: true });
  expect(h.state.groupOf('B').error).toBe('beta refused');
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(['c', 'b']);
  expect((await h.state.toggle('A', 'z')).sent).toBe(false);

  // Unmount all consumers while SSE settles, then remount single-project A consumer.
  h.unmountConsumer();
  act(() => h.store.rows({ source: 'A', execution: control(11), goals: [goal('c', { priority: 1 }), goal('b', { priority: 2 })] }));
  h.remountConsumer('A');
  expect(h.state.panelOpen).toBe(true);
  expect(h.state.groups.map(group => group.project.id)).toEqual(['A']);
  expect(h.state.groupOf('A')).toMatchObject({ busy: false, unconfirmed: false });
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(['c', 'b']);

  // Emptying a project's last priority keeps it visible in all-project groups while saving, then drops it on settle.
  const emptyHarness = harness({ goalsA: [goal('b', { priority: 1 })], goalsB: [] });
  expect(emptyHarness.state.panelOpen).toBe(true);
  expect(emptyHarness.state.groups.map(group => group.project.id)).toEqual(['A']);
  let clear!: ReturnType<PriorityState['remove']>;
  act(() => { clear = emptyHarness.state.remove('A', 'b'); });
  await waitFor(() => expect(emptyHarness.requests.calls).toHaveLength(1));
  expect(body(emptyHarness.requests, 0)).toEqual({ project: 'A', goals: [], expected_generation: 10 });
  expect(emptyHarness.state.itemsOf('A')).toEqual([]);
  expect(emptyHarness.state.rankOf('A', 'b')).toBe(0);
  expect(emptyHarness.state.groups.map(group => group.project.id)).toEqual(['A']);
  await act(async () => { emptyHarness.requests.calls[0].reply(accepted('A', 11)); await clear; });
  act(() => emptyHarness.store.rows({ source: 'A', execution: control(11), goals: [goal('b', { priority: 0 })] }));
  expect(emptyHarness.state.groups).toHaveLength(0);
  emptyHarness.swap('A');
  expect(emptyHarness.state.groups.map(group => group.project.id)).toEqual(['A']);
  expect(emptyHarness.state.groups[0].items).toEqual([]);
  act(() => emptyHarness.state.setPanelOpen(false));
  expect(emptyHarness.state.panelOpen).toBe(false);
  expect(localStorage.getItem('priorityPanel')).toBe('off');
  emptyHarness.unmount();
});

it.each(['normal', 'sending', 'accepted'] as const)('reranks eligible positions after SSE ends the leading Goal while %s', async phase => {
  const h = harness({ goalsA: [goal('first', { priority: 1 }), goal('b', { priority: 2 }), goal('c', { priority: 3 })] });
  expect(['first', 'b', 'c'].map(id => h.state.rankOf('A', id))).toEqual([1, 2, 3]);
  let save: ReturnType<PriorityState['move']> | undefined;
  if (phase !== 'normal') {
    act(() => { save = h.state.move('A', 'c', -1); });
    await waitFor(() => expect(h.requests.calls).toHaveLength(1));
    expect(body(h.requests, 0).goals).toEqual(['first', 'c', 'b']);
    if (phase === 'accepted') await act(async () => { h.requests.calls[0].reply(accepted('A', 11)); await save; });
  }
  act(() => h.store.rows({ source: 'A', goals: [goal('first', { status: 'done', priority: 1 })] }));
  const ordered = phase === 'normal' ? ['b', 'c'] : ['c', 'b'];
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(ordered);
  expect(ordered.map(id => h.state.rankOf('A', id))).toEqual([1, 2]);
  expect(h.state.rankOf('A', 'first')).toBe(0);
  expect(h.state.groupOf('A').busy).toBe(phase !== 'normal');
  expect((await h.state.toggle('A', 'first')).sent).toBe(false);
  // The server removes finished heads from the live snapshot; this must not alter the remaining order.
  act(() => h.store.rows({ source: 'A', removed: { goals: [{ id: 'first' }] } }));
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(ordered);
  expect(ordered.map(id => h.state.rankOf('A', id))).toEqual([1, 2]);
  if (phase === 'sending') await act(async () => { h.requests.calls[0].reply(accepted('A', 11)); await save; });
  if (phase !== 'normal') {
    expect(h.state.groupOf('A').busy).toBe(true);
    act(() => h.store.rows({ source: 'A', execution: control(12), goals: [goal('c', { priority: 2 }), goal('b', { priority: 3 })] }));
    expect(h.state.groupOf('A')).toMatchObject({ busy: false, unconfirmed: false });
    expect(['c', 'b', 'first'].map(id => h.state.rankOf('A', id))).toEqual([1, 2, 0]);
  }
  expect(h.requests.calls).toHaveLength(phase === 'normal' ? 0 : 1);
});

it('shares order, lock, error and panel preference between independent all/single project consumers', async () => {
  const h = harness({ peerScope: 'A' });
  act(() => h.peer.setPanelOpen(true));
  expect(h.state.panelOpen).toBe(true);
  let save!: ReturnType<PriorityState['reorder']>;
  act(() => { save = h.peer.reorder('A', ['c', 'b']); });
  await waitFor(() => expect(h.requests.calls).toHaveLength(1));
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(['c', 'b']);
  expect(h.state.groupOf('A').busy).toBe(true);
  expect((await h.state.toggle('A', 'z')).sent).toBe(false);
  h.unmountConsumer();
  await act(async () => {
    h.requests.calls[0].reply({ project: 'A', accepted: false, generation: 10, error: 'refused' }, 400);
    await save;
  });
  expect(h.peer.groupOf('A')).toMatchObject({ busy: false, unconfirmed: false, error: 'refused' });
  h.remountConsumer('A');
  expect(h.state.groupOf('A')).toMatchObject({ busy: false, unconfirmed: false, error: 'refused' });
  expect(h.state.itemsOf('A').map(item => item.id)).toEqual(['b', 'c']);
  act(() => h.state.togglePanel());
  expect(h.peer.panelOpen).toBe(false);
  expect(localStorage.getItem('priorityPanel')).toBe('off');
  expect(h.requests.calls).toHaveLength(1);
});

it('delegates writes through ExecutionController queue so priority follows an in-flight execution command generation', async () => {
  const h = harness();
  const task: Task = {
    project: 'A', goal: 'b', id: 't1', title: 'Task 1', status: 'ready',
    execution: { generation: 10 }, execution_control: control(10),
  };
  let start!: ReturnType<typeof h.execution.command>;
  let save!: ReturnType<PriorityState['toggle']>;
  act(() => {
    start = h.execution.command(task, 'start');
    save = h.state.toggle('A', 'z');
  });
  await waitFor(() => expect(h.requests.calls).toHaveLength(1));
  expect(h.requests.calls[0].path).toBe('/execution?project=A');
  expect(h.state.groupOf('A')).toMatchObject({ busy: true, unconfirmed: true });

  await act(async () => { h.requests.calls[0].reply(accepted('A', 11)); await start; });
  await waitFor(() => expect(h.requests.calls).toHaveLength(2));
  expect(h.requests.calls[1].path).toBe('/execution/priority?project=A');
  expect(body(h.requests, 1)).toEqual({ project: 'A', goals: ['b', 'c', 'z'], expected_generation: 11 });
  await act(async () => { h.requests.calls[1].reply(accepted('A', 12)); await save; });
  expect(h.state.groupOf('A')).toMatchObject({ busy: true, unconfirmed: true });
  act(() => h.store.rows({ source: 'A', execution: control(12), goals: [goal('b', { priority: 1 }), goal('c', { priority: 2 }), goal('z', { priority: 3 })] }));
  expect(h.state.groupOf('A')).toMatchObject({ busy: false, unconfirmed: false });
});

const panelProjects: readonly Project[] = [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'BE' }];
const groupNode = (project: string) => document.querySelector<HTMLElement>(`[data-priority-project="${project}"]`)!;
const rowNode = (project: string, id: string) => groupNode(project).querySelector<HTMLElement>(`[data-priority-item="${id}"]`)!;
const rowOrder = (project: string) => [...groupNode(project).querySelectorAll<HTMLElement>('[data-priority-item]')].map(n => n.dataset.priorityItem);
const waitFrame = () => new Promise<void>(resolve => requestAnimationFrame(() => resolve()));

function panelHarness(options: { scope?: string } = {}) {
  const requests = new Requests();
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  store.setVisible(true);
  store.base({
    sources: [
      { project: 'A', current: true, after: 1, snapshot: {
        project: { id: 'A', name: 'Alpha', prefix: 'AL' }, execution: control(10),
        goals: [goal('b', { seq: 2, priority: 2 }), goal('c', { seq: 3, priority: 3 })],
      } },
      { project: 'B', after: 1, snapshot: {
        project: { id: 'B', name: 'Beta', prefix: 'BE' }, execution: control(20),
        goals: [goal('b', { project: 'B', seq: 1, priority: 2 }), goal('c', { project: 'B', seq: 2, priority: 1 })],
      } },
    ],
  });
  const tree = (scope = options.scope ?? '') => (
    <ConsoleDataProvider store={store}><ExecutionProvider>
      <PanelLayout memoryKey="board" onClose={() => {}} detail={priorityPanelDetail(panelProjects, scope)}>
        <div>Board list</div>
      </PanelLayout>
    </ExecutionProvider></ConsoleDataProvider>
  );
  const view = render(tree());
  return { requests, store, ...view, swap: (scope: string) => view.rerender(tree(scope)) };
}

it('enforces drag-start eligibility, pure reorder transitions, per-project drag types and removal focus destinations', () => {
  expect(priorityDragType('A')).toMatch(/^[a-z0-9/+-]+$/);
  expect(priorityDragType('A')).not.toBe(priorityDragType('a'));
  const host = document.createElement('div');
  host.innerHTML = '<div class="row"><span class="label">AL-2</span><button data-priority-handle><svg><circle /></svg></button><button class="other">x</button><a href="#">g</a><input /></div>';
  for (const [sel, pointerType, button, disabled, expected] of [
    ['.label', 'mouse', 0, false, true], ['.label', 'pen', 0, false, true], ['.label', 'mouse', 2, false, false],
    ['.label', 'touch', 0, false, false], ['[data-priority-handle]', 'mouse', 0, false, true],
    ['[data-priority-handle] circle', 'pen', 0, false, true], ['[data-priority-handle] circle', 'touch', 0, false, true],
    ['.other', 'mouse', 0, false, false], ['a', 'mouse', 0, false, false], ['input', 'mouse', 0, false, false],
    ['.label', 'mouse', 0, true, false], ['[data-priority-handle]', 'touch', 0, true, false],
  ] as const) expect(canStartPriorityDrag({ target: host.querySelector(sel), pointerType, button, disabled })).toBe(expected);
  expect(reorderedPriorityIds(['b', 'c', 'd'], new Set(['d']), 'b', 'before')).toEqual(['d', 'b', 'c']);
  expect(reorderedPriorityIds(['b', 'c', 'd'], new Set(['b']), 'd', 'after')).toEqual(['c', 'd', 'b']);
  expect(reorderedPriorityIds(['b', 'c'], new Set(['b']), 'c', 'before')).toBeNull();
  expect(reorderedPriorityIds(['b', 'c'], new Set(['b']), 'b', 'after')).toBeNull();
  expect(reorderedPriorityIds(['b', 'c'], new Set(['b']), 'c', 'on')).toBeNull();
  expect(removalFocusDestination('A', [{ id: 'b' }, { id: 'c' }, { id: 'd' }], 'b')).toEqual({ kind: 'row', project: 'A', goalId: 'c' });
  expect(removalFocusDestination('A', [{ id: 'b' }, { id: 'c' }], 'c')).toEqual({ kind: 'row', project: 'A', goalId: 'b' });
  expect(removalFocusDestination('A', [{ id: 'b' }], 'b')).toEqual({ kind: 'title' });
});

it('renders inside PanelLayout, preserves row DOM identity and focus across SSE, and shows empty/unavailable states', () => {
  const h = panelHarness();
  expect(screen.getByRole('heading', { name: '우선순위' })).toBeTruthy();
  expect(rowOrder('A')).toEqual(['b', 'c']); expect(rowOrder('B')).toEqual(['c', 'b']);
  expect(within(rowNode('A', 'b')).getByText('AL-2 | Goal b')).toBeTruthy();
  const rowB = rowNode('A', 'b'), removeB = within(rowB).getByRole('button', { name: /AL-2 \| Goal b · 우선순위에서 빼기/ });
  act(() => rowB.focus());
  act(() => h.store.rows({ source: 'A', goals: [goal('b', { seq: 2, title: 'Renamed b', priority: 2 })] }));
  expect(rowNode('A', 'b')).toBe(rowB); expect(document.activeElement).toBe(rowB);
  expect(within(rowB).getByText('AL-2 | Renamed b')).toBeTruthy();
  act(() => removeB.focus());
  act(() => h.store.rows({ source: 'A', goals: [goal('c', { seq: 3, title: 'Renamed c', priority: 3 })] }));
  expect(document.activeElement).toBe(removeB);
  act(() => h.store.rows({ source: 'A', execution: control(10, false) }));
  expect(within(groupNode('A')).getByText('실행 제어 불가')).toBeTruthy();
  expect(rowNode('A', 'b').getAttribute('draggable')).not.toBe('true'); expect(removeB.hasAttribute('disabled')).toBe(true);
  fireEvent.keyDown(rowNode('A', 'c'), { key: 'ArrowUp', altKey: true }); expect(h.requests.calls).toHaveLength(0);
  act(() => {
    h.store.rows({ source: 'A', goals: [goal('b', { priority: 0 }), goal('c', { priority: 0 })] });
    h.store.rows({ source: 'B', goals: [goal('b', { project: 'B', priority: 0 }), goal('c', { project: 'B', priority: 0 })] });
  });
  expect(screen.getByText(/넣은 Goal이 없습니다/)).toBeTruthy();
  h.swap('A');
  expect(within(groupNode('A')).getByText(/넣은 Goal이 없습니다/)).toBeTruthy();
});

it('gates dragStart by pointer/control, supports React Aria keyboard drag with Escape cancel and project boundary', async () => {
  const h = panelHarness(), user = userEvent.setup();
  const rowC = rowNode('A', 'c'), labelC = rowC.querySelector('.priority-label')!, handleC = rowC.querySelector<HTMLElement>('[data-priority-handle]')!;
  const removeC = within(rowC).getByRole('button', { name: /우선순위에서 빼기/ });
  const gateCheck = (target: Element, pointerType: string) => {
    fireEvent.pointerDown(target, { pointerType, button: 0 });
    const event = Object.assign(new Event('dragstart', { bubbles: true, cancelable: true }), {
      dataTransfer: { clearData() {}, items: { add() {} }, setDragImage() {}, effectAllowed: 'all' },
    });
    target.dispatchEvent(event); fireEvent.pointerCancel(target, { pointerType });
    return event.defaultPrevented;
  };
  expect([gateCheck(labelC, 'mouse'), gateCheck(handleC.querySelector('svg')!, 'pen'), gateCheck(handleC, 'touch')]).toEqual([false, false, false]);
  expect([gateCheck(labelC, 'touch'), gateCheck(removeC, 'mouse')]).toEqual([true, true]);
  expect(h.requests.calls).toHaveLength(0);
  // React Aria keyboard drag on slot="drag" handle: Escape cancels without writing.
  await act(async () => handleC.focus()); await user.keyboard('{Enter}'); await act(waitFrame);
  expect(groupNode('B').querySelector('[data-drop-target]')).toBeNull();
  await user.keyboard('{Escape}'); expect(h.requests.calls).toHaveLength(0); expect(rowOrder('A')).toEqual(['b', 'c']);
  // Dropping at the initial position is a no-op, not a save.
  await act(async () => handleC.focus()); await user.keyboard('{Enter}'); await act(waitFrame);
  await user.keyboard('{Enter}'); expect(h.requests.calls).toHaveLength(0);
  // Keyboard drag up and drop reorders project A once; project B is untouched.
  await act(async () => handleC.focus()); await user.keyboard('{Enter}'); await act(waitFrame);
  await user.keyboard('{ArrowUp}{ArrowUp}{Enter}');
  await waitFor(() => expect(h.requests.calls).toHaveLength(1));
  expect(h.requests.calls[0].path).toBe('/execution/priority?project=A');
  expect(body(h.requests, 0)).toEqual({ project: 'A', goals: ['c', 'b'], expected_generation: 10 });
  expect(rowOrder('A')).toEqual(['c', 'b']); expect(rowOrder('B')).toEqual(['c', 'b']);
  await act(async () => { h.requests.calls[0].reply(accepted('A', 11)); });
});

it('handles Alt+Arrow boundaries, busy locks, independent project edits, and conflict rollback alerts', async () => {
  const h = panelHarness();
  act(() => rowNode('A', 'b').focus());
  fireEvent.keyDown(rowNode('A', 'b'), { key: 'ArrowUp', altKey: true });
  fireEvent.keyDown(rowNode('A', 'c'), { key: 'ArrowDown', altKey: true });
  expect(h.requests.calls).toHaveLength(0);
  const handleC = rowNode('A', 'c').querySelector<HTMLElement>('[data-priority-handle]')!;
  act(() => handleC.focus()); fireEvent.keyDown(handleC, { key: 'ArrowUp', altKey: true });
  await waitFor(() => expect(h.requests.calls).toHaveLength(1));
  expect(body(h.requests, 0)).toEqual({ project: 'A', goals: ['c', 'b'], expected_generation: 10 });
  expect(groupNode('A').getAttribute('aria-busy')).toBe('true'); expect(within(groupNode('A')).getByText('저장 중…')).toBeTruthy();
  expect(document.activeElement).toBe(rowNode('A', 'c'));
  fireEvent.keyDown(rowNode('A', 'c'), { key: 'ArrowDown', altKey: true }); expect(h.requests.calls).toHaveLength(1);
  fireEvent.keyDown(rowNode('B', 'b'), { key: 'ArrowUp', altKey: true });
  await waitFor(() => expect(h.requests.calls).toHaveLength(2));
  expect(body(h.requests, 1)).toEqual({ project: 'B', goals: ['b', 'c'], expected_generation: 20 });
  await act(async () => {
    h.requests.calls[0].reply({ project: 'A', accepted: false, generation: 10, error: 'conflict saved' }, 409);
    h.requests.calls[1].reply(accepted('B', 21));
  });
  expect(within(groupNode('A')).getByRole('alert').textContent).toContain('conflict saved');
  expect(rowOrder('A')).toEqual(['b', 'c']);
});

it('supports row menu move/remove with post-close focus handoff and direct removal to survivor then panel title', async () => {
  const h = panelHarness(), user = userEvent.setup();
  const triggerB = within(rowNode('A', 'b')).getByRole('button', { name: /행 동작 더 보기/ });
  await user.click(triggerB);
  const menu = screen.getByRole('menu');
  const down = screen.getByRole('menuitem', { name: '아래로' });
  act(() => down.focus());
  act(() => h.store.rows({ source: 'A', goals: [goal('b', { seq: 2, title: 'Updated b', priority: 2 })] }));
  expect(screen.getByRole('menu')).toBe(menu);
  expect(document.activeElement).toBe(down);
  expect(within(rowNode('A', 'b')).getByRole('button', { name: /행 동작 더 보기/ })).toBe(triggerB);
  expect(screen.getByRole('menuitem', { name: '위로' }).getAttribute('aria-disabled')).toBe('true');
  await user.tab(); await user.keyboard('{End}');
  expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: '우선순위에서 빼기' }));
  await user.keyboard('{Home}');
  expect(document.activeElement).toBe(screen.getByRole('menuitem', { name: '아래로' }));
  await user.keyboard('{Escape}'); await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
  await act(waitFrame); expect(document.activeElement).toBe(triggerB); expect(h.requests.calls).toHaveLength(0);
  await user.click(triggerB); await user.click(screen.getByRole('menuitem', { name: '아래로' }));
  await waitFor(() => expect(h.requests.calls).toHaveLength(1));
  expect(body(h.requests, 0)).toEqual({ project: 'A', goals: ['c', 'b'], expected_generation: 10 });
  await act(waitFrame); expect(document.activeElement).toBe(rowNode('A', 'b'));
  await act(async () => { h.requests.calls[0].reply(accepted('A', 11)); });
  act(() => h.store.rows({ source: 'A', execution: control(11), goals: [goal('c', { seq: 3, priority: 1 }), goal('b', { seq: 2, priority: 2 })] }));
  await user.click(within(rowNode('A', 'c')).getByRole('button', { name: /행 동작 더 보기/ }));
  await user.click(screen.getByRole('menuitem', { name: '우선순위에서 빼기' }));
  await waitFor(() => expect(h.requests.calls).toHaveLength(2));
  expect(body(h.requests, 1)).toEqual({ project: 'A', goals: ['b'], expected_generation: 11 });
  await act(waitFrame); expect(document.activeElement).toBe(rowNode('A', 'b'));
  await act(async () => { h.requests.calls[1].reply(accepted('A', 12)); });
  act(() => h.store.rows({ source: 'A', execution: control(12), goals: [goal('b', { seq: 2, priority: 1 }), goal('c', { seq: 3, priority: 0 })] }));
  await user.click(within(rowNode('A', 'b')).getByRole('button', { name: /우선순위에서 빼기/ }));
  await waitFor(() => expect(h.requests.calls).toHaveLength(3));
  expect(body(h.requests, 2)).toEqual({ project: 'A', goals: [], expected_generation: 12 });
  await act(waitFrame); expect(document.activeElement).toBe(screen.getByRole('heading', { name: '우선순위' }));
  await act(async () => { h.requests.calls[2].reply(accepted('A', 13)); });
  act(() => h.store.rows({ source: 'A', execution: control(13), goals: [goal('b', { seq: 2, priority: 0 }), goal('c', { seq: 3, priority: 0 })] }));
  expect(document.activeElement).toBe(screen.getByRole('heading', { name: '우선순위' }));
});
