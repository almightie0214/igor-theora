import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Document as DOMDocument } from 'happy-dom';
import { afterAll, afterEach, beforeAll, beforeEach, expect, it } from 'vitest';
import { applyLanguage, langCode, languages, t } from '../../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../../data';
import { Requests } from '../../../data/test-helpers';
import { PanelLayout } from '../../../shell/PanelLayout';
import { ExecutionProvider } from '../../detail/ExecutionControls';
import type { ExecutionControl } from '../../detail/types';
import type { Project } from '../model';
import { fixture, task } from '../test-helpers';
import type { PriorityGoal } from './Priorities';
import { priorityPanelDetail } from './PriorityPanel';
import { removalFocusDestination, resolvePriorityFocus } from './menu-handoff';
import { canStartPriorityDrag, priorityDragType, reorderedPriorityIds } from './priority-input';

const defaultLanguage = { langCode, languages, t };
const documentConstructor = window.Document;
beforeAll(() => Object.defineProperty(window, 'Document', { configurable: true, value: DOMDocument }));
afterAll(() => Object.defineProperty(window, 'Document', { configurable: true, value: documentConstructor }));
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
  const panelHost = document.createElement('div');
  panelHost.innerHTML = '<div class="shell-panels"><div class="shell-panel-detail"><div hidden inert><h2 tabindex="-1" data-layout-focus="panel-title">Hidden head</h2></div><div class="shell-panel-body"><h2 tabindex="-1" data-layout-focus="panel-title">Visible head</h2><div class="priority-body"></div></div></div></div>';
  document.body.append(panelHost);
  try {
    expect(resolvePriorityFocus(panelHost.querySelector('.priority-body'), { kind: 'title' })?.textContent).toBe('Visible head');
  } finally { panelHost.remove(); }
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

function boardHarness(options: { path?: string; width?: number; network?: boolean } = {}) {
  const original = HTMLDivElement.prototype.getBoundingClientRect;
  HTMLDivElement.prototype.getBoundingClientRect = () => DOMRect.fromRect({ width: options.width ?? 1400, height: 900 });
  const requests = new Requests();
  const view = fixture([task('T-1', { goal: 'G-2', title: 'Board task' })], {
    path: options.path ?? '/tasks?view=goals', beta: [task('T-2', { project: 'B', goal: 'G-2' })],
    fetch: (path, init) => options.network && path.startsWith('/execution/priority')
      ? Promise.reject(new Error('network lost')) : requests.fetch(path, init),
  });
  act(() => view.store.rows({ source: 'A', goals: [goal('first', { seq: 1, priority: 1 }),
    goal('G-2', { seq: 2, priority: 2 }), goal('c', { seq: 3, priority: 3 }), goal('z', { seq: 4 })], execution: control(10) }));
  act(() => view.store.rows({ source: 'B', goals: [goal('G-2', { project: 'B', priority: 1 }),
    goal('c', { project: 'B', priority: 2 })], execution: control(20) }));
  return { ...view, requests, restore: () => { HTMLDivElement.prototype.getBoundingClientRect = original; } };
}
const headToggle = (project: string, id: string) => [...document.querySelectorAll<HTMLButtonElement>('[data-priority-toggle]')]
  .find(node => node.dataset.source === project && node.dataset.priorityToggle === id && node.checkVisibility())!;
const visibleHeading = () => screen.getByRole('heading', { name: '우선순위' });
const wideToggle = () => screen.getByRole('button', { name: '우선순위' });
async function visit(path: string) {
  await act(async () => { history.pushState({}, '', path); window.dispatchEvent(new PopStateEvent('popstate')); });
}

it.each(['done', 'closed'] as const)('board heads and panel share ranks after the leading Goal becomes %s', async status => {
  const h = boardHarness({ path: '/tasks?project=A&view=goals' }), user = userEvent.setup();
  try {
    await screen.findByRole('grid', { name: 'Goal별' });
    act(() => h.store.rows({ source: 'A', goals: [goal('first', { status, priority: 0 })] }));
    const head = (id: string) => screen.getByRole('link', { name: `Goal ${id}` }).closest('.goal-board-title')!;
    expect(head('G-2').textContent).toContain('우선 1'); expect(head('c').textContent).toContain('우선 2');
    expect(headToggle('A', 'first')).toBeUndefined();
    await user.click(wideToggle());
    expect(rowOrder('A')).toEqual(['G-2', 'c']);
    expect(rowNode('A', 'G-2').getAttribute('aria-label')).toContain('우선 1');
    expect(rowNode('A', 'c').getAttribute('aria-label')).toContain('우선 2');
    expect(h.requests.calls).toHaveLength(0);
  } finally { h.restore(); }
});

it('board head and panel share pending order and locks across scopes, independent sources and either HTTP/SSE order', async () => {
  const h = boardHarness(), user = userEvent.setup();
  try {
    await screen.findByRole('grid', { name: 'Goal별' });
    await user.click(headToggle('A', 'z'));
    await waitFor(() => expect(h.requests.calls).toHaveLength(1));
    expect(body(h.requests, 0)).toEqual({ project: 'A', goals: ['first', 'G-2', 'c', 'z'], expected_generation: 10 });
    expect(screen.queryByRole('heading', { name: '우선순위' })).toBeNull();
    await user.click(wideToggle());
    expect(rowOrder('A')).toEqual(['first', 'G-2', 'c', 'z']);
    expect(headToggle('A', 'z').disabled).toBe(true);
    fireEvent.keyDown(rowNode('A', 'G-2'), { key: 'ArrowUp', altKey: true });
    expect(h.requests.calls).toHaveLength(1);
    fireEvent.keyDown(rowNode('B', 'c'), { key: 'ArrowUp', altKey: true });
    await waitFor(() => expect(h.requests.calls).toHaveLength(2));
    expect(h.requests.calls[1].path).toBe('/execution/priority?project=B');
    expect(body(h.requests, 1).goals).toEqual(['c', 'G-2']);
    await visit('/tasks?project=A&view=goals');
    expect(headToggle('A', 'z').disabled).toBe(true);
    await act(async () => h.requests.calls[0].reply(accepted('A', 11)));
    await visit('/tasks?view=goals');
    expect(groupNode('A').getAttribute('aria-busy')).toBe('true');
    act(() => h.store.rows({ source: 'A', execution: control(10) }));
    expect(headToggle('A', 'z').disabled).toBe(true);
    act(() => h.store.rows({ source: 'A', execution: control(11), goals: [goal('z', { priority: 4 })] }));
    expect(headToggle('A', 'z').disabled).toBe(false);
    act(() => h.store.rows({ source: 'B', execution: control(21), goals: [goal('c', { project: 'B', priority: 1 }), goal('G-2', { project: 'B', priority: 2 })] }));
    expect(headToggle('B', 'G-2').disabled).toBe(true);
    await act(async () => h.requests.calls[1].reply(accepted('B', 21)));
    expect(headToggle('B', 'G-2').disabled).toBe(false);
    expect(rowOrder('B')).toEqual(['c', 'G-2']);
    expect(h.calls.filter(call => call.path.includes('project-board'))).toHaveLength(0);
    expect(h.requests.calls).toHaveLength(2);
    await user.click(headToggle('A', 'z'));
    await waitFor(() => expect(h.requests.calls).toHaveLength(3));
    expect(body(h.requests, 2)).toEqual({ project: 'A', goals: ['first', 'G-2', 'c'], expected_generation: 11 });
    expect(rowOrder('A')).toEqual(['first', 'G-2', 'c']);
    await act(async () => h.requests.calls[2].reply(accepted('A', 12)));
    act(() => h.store.rows({ source: 'A', execution: control(12, false), goals: [goal('z', { priority: 0 })] }));
    expect(headToggle('A', 'G-2')).toBeUndefined();
    expect(within(groupNode('A')).getByText('실행 제어 불가')).toBeTruthy();
    fireEvent.keyDown(rowNode('A', 'G-2'), { key: 'ArrowUp', altKey: true });
    expect(h.requests.calls).toHaveLength(3);
  } finally { h.restore(); }
});

it.each([
  ['refused', 400, { project: 'A', accepted: false, error: 'refused' }, 'refused'],
  ['conflict', 409, { project: 'A', accepted: false, generation: 30, error: 'changed' }, 'changed'],
  ['unknown', 200, { project: 'A' }, '명령 접수를 확인할 수 없습니다.'],
  ['network', 0, null, 'network lost'],
] as const)('board connection rolls back %s and exposes persistent errors without extra reads', async (mode, status, reply, message) => {
  const h = boardHarness({ path: '/tasks?project=A&view=goals', network: mode === 'network' }), user = userEvent.setup();
  try {
    await screen.findByRole('grid', { name: 'Goal별' });
    await user.click(headToggle('A', 'z'));
    if (mode !== 'network') {
      await waitFor(() => expect(h.requests.calls).toHaveLength(1));
      await act(async () => h.requests.calls[0].reply(reply, status));
    }
    await screen.findByText(message);
    await waitFor(() => expect(headToggle('A', 'z').disabled).toBe(false));
    expect(headToggle('A', 'z').getAttribute('aria-pressed')).toBe('false');
    await user.click(wideToggle());
    expect(within(groupNode('A')).getByRole('alert').textContent).toContain(message);
    expect(rowOrder('A')).toEqual(['first', 'G-2', 'c']);
    expect(h.calls.filter(call => call.path.includes('project-board'))).toHaveLength(0);
    expect(h.calls.filter(call => call.init.method === 'POST')).toHaveLength(1);
  } finally { h.restore(); }
});

it.each([1400, 800, 390])('board priority/detail focus round trips and current-scope trigger at width %s', async width => {
  const h = boardHarness({ width }), user = userEvent.setup();
  try {
    await screen.findByRole('grid', { name: 'Goal별' });
    await visit('/tasks?project=A&view=goals'); await visit('/tasks?project=B&view=goals');
    await visit('/tasks?project=A&view=goals');
    act(() => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
    const menuTrigger = () => screen.getByRole('button', { name: '보드 보기 · Goal별' });
    const toggle = async () => {
      if (width < 760) {
        await user.click(menuTrigger());
        await user.click(screen.getByRole('menuitemcheckbox', { name: '우선순위' }));
      } else await user.click(wideToggle());
    };
    await toggle(); await waitFor(() => expect(document.activeElement).toBe(visibleHeading()));
    const heading = visibleHeading();
    const rowKey = screen.getByRole('link', { name: 'Board task', hidden: width < 900 }).closest('tr')!.dataset.key;
    const detailPath = '/task/G-2/T-1?project=A&source=A&from=tasks&view=goals';
    for (const browserBack of [false, true]) {
      if (width >= 900) await user.click(screen.getByRole('link', { name: 'Board task' })); else await visit(detailPath);
      expect(screen.queryByRole('heading', { name: '우선순위' })).toBeNull();
      if (browserBack) await act(async () => history.back());
      else await user.click(within(screen.getByRole('region', { name: 'Task 상세' })).getByRole('button', { name: width < 900 ? '뒤로' : '닫기' }));
      await waitFor(() => {
        if (width < 900) expect(document.activeElement).toBe(heading);
        else {
          const currentRow = screen.getByRole('link', { name: 'Board task' }).closest('tr')!;
          expect(currentRow.dataset.key).toBe(rowKey); expect(currentRow.contains(document.activeElement)).toBe(true);
        }
      });
    }
    if (width >= 900) {
      await user.click(screen.getByRole('button', { name: '확대' }));
      await visit(detailPath); await act(async () => history.back());
      await waitFor(() => expect(document.activeElement).toBe(heading));
      expect(screen.getByRole('link', { name: 'Board task', hidden: true }).closest('[inert]')).not.toBeNull();
    }
    await user.click(screen.getByRole('button', { name: /^(뒤로|닫기)$/ }));
    await waitFor(() => expect(document.activeElement).toBe(width < 760 ? menuTrigger() : wideToggle()));
    expect(localStorage.getItem('priorityPanel')).toBe('off');
    await toggle(); await waitFor(() => expect(document.activeElement).toBe(visibleHeading()));
    if (width < 760) await user.click(screen.getByRole('button', { name: '탐색 열기' }));
    await user.click(screen.getByRole('link', { name: 'Theora' }));
    await screen.findByRole('main', { name: 'Goal 작업 공간' });
    const navigation = width < 760
      ? screen.getByRole('button', { name: '탐색 열기' })
      : screen.getByRole('link', { name: 'Theora' });
    act(() => navigation.focus());
    await act(async () => history.back()); await screen.findByRole('heading', { name: '우선순위' });
    expect(document.activeElement).toBe(navigation);
  } finally { h.restore(); }
});

it('priority toggle takes the right panel from open Task detail and stays shared across board views while projects keeps its own panel', async () => {
  const original = HTMLDivElement.prototype.getBoundingClientRect;
  HTMLDivElement.prototype.getBoundingClientRect = () => DOMRect.fromRect({ width: 1400, height: 900 });
  const requests = new Requests(), user = userEvent.setup();
  const projectsRoute = (await import('../../projects/route')).default;
  const graphRoute = (await import('../../graph/route')).default;
  const view = fixture([task('T-1', { goal: 'G-2', title: 'Board task' })], {
    path: '/tasks?project=A&view=status',
    routes: [graphRoute, projectsRoute],
    fetch: (path, init) => requests.fetch(path, init),
  });
  act(() => view.store.rows({ source: 'A', goals: [goal('G-2', { seq: 2, priority: 1 })], execution: control(10) }));
  try {
    await screen.findByRole('grid', { name: 'Task 보드' });
    await user.click(screen.getByRole('link', { name: 'Board task' }));
    await screen.findByRole('region', { name: 'Task 상세' });
    expect(wideToggle().getAttribute('aria-pressed')).toBe('false');

    // Clicking Priority while Task detail is open closes Task detail and opens Priority in the right panel.
    await user.click(wideToggle());
    await waitFor(() => expect(visibleHeading()).toBeTruthy());
    expect(screen.queryByRole('region', { name: 'Task 상세' })).toBeNull();
    expect(location.pathname).toBe('/tasks');
    expect(wideToggle().getAttribute('aria-pressed')).toBe('true');

    // Switching across status, goals, and graph remembers the board priority panel.
    await visit('/tasks?project=A&view=goals');
    expect(await screen.findByRole('heading', { name: '우선순위' })).toBeTruthy();
    await visit('/tasks?project=A&view=graph');
    expect(await screen.findByRole('heading', { name: '우선순위' })).toBeTruthy();

    // /projects uses its own panel and does not show the board priority panel.
    await visit('/projects');
    expect(screen.queryByRole('heading', { name: '우선순위' })).toBeNull();
  } finally { HTMLDivElement.prototype.getBoundingClientRect = original; }
});
