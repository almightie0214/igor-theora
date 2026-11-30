import { useEffect } from 'react';
import { act, render, screen, waitFor, fireEvent } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { deferred } from '../../data/test-helpers';
import { ReloadBoundary, useReload } from '../../header/ReloadBoundary';
import type { ReloadWork } from '../../header/ReloadBoundary';
import { useAddress, useNavigate } from '../../app/navigation';
import { language, mountSettings } from '../settings/test-helpers';
import { GestureServices } from './GestureServices';
import { GesturePreferences } from './preferences';
import section from './settings';
import { pointer, scrollMetrics, stroke } from './test-helpers';
import { gesturePath } from './actions';
import { readAddress } from '../../app/address';

beforeEach(() => { localStorage.clear(); language(); });
it('runs on the first screen before settings is visited, then shares OFF and a single controller through navigation', async () => {
  localStorage.setItem('theora.gestures.browser', JSON.stringify({ enabled: true, bindings: [{ sequence: 'LR', action: 'settings' }] }));
  mountSettings('/tasks', { sections: [section] });
  await act(async () => stroke(screen.getByRole('heading', { name: 'Tasks' }), 'LR'));
  expect(location.pathname).toBe('/settings');
  const user = userEvent.setup(); await user.click(screen.getByRole('link', { name: '마우스 제스처' }));
  await user.click(screen.getByRole('button', { name: '마우스 제스처', pressed: true }));
  await user.click(screen.getAllByRole('link', { name: /^Task(?: ·|$)/ })[0]);
  await act(async () => stroke(screen.getByRole('heading', { name: 'Tasks' }), 'LR'));
  expect(location.pathname).toBe('/tasks');
  expect(pointer(screen.getByRole('heading', { name: 'Tasks' }), 'contextmenu').defaultPrevented).toBe(false);
  await waitFor(() => expect(JSON.parse(localStorage.getItem('theora.gestures.browser')!).enabled).toBe(false));
});
function Commands({ work }: { work: ReloadWork }) {
  const { register } = useReload(), address = useAddress(), navigate = useNavigate();
  useEffect(() => register(work), [register, work]);
  return <><p data-testid="target">surface</p><output data-testid="address">{address.url.href}</output>
    <button onClick={() => navigate('/tasks?project=B')}>Move</button>
    <button onClick={() => navigate(location.pathname + location.search)}>Stay</button><textarea aria-label="draft" /></>;
}
function mountAction(action: string, work: ReloadWork, reload = () => {}) {
  window.history.replaceState({ marker: 'kept' }, '', '/tasks?project=A&q=needle&view=status');
  const preferences = new GesturePreferences(false, () => ({ getItem: () => JSON.stringify({ enabled: true, bindings: [{ sequence: 'LR', action }] }), setItem() {} }));
  const view = render(<ConsoleDataProvider store={new ConsoleStore(new ApiClient(async () => Response.json({})))}>
    <ReloadBoundary reload={reload}><GestureServices preferences={preferences}><Commands work={work} /></GestureServices></ReloadBoundary>
  </ConsoleDataProvider>);
  return { ...view, preferences, target: screen.getByTestId('target') };
}
it.each(['finish', 'navigate', 'same URL navigation', 'hidden', 'Escape', 'preferences', 'failed', 'dirty'])(
  'waits for registered work before navigation, with %s outcome', async mode => {
    const idle = deferred<void>(); let calls = 0;
    const f = mountAction('usage', { settle: async () => { calls++; await idle.promise; if (mode === 'failed') throw new Error('save denied'); }, dirty: () => mode === 'dirty' });
    const before = location.href, length = history.length, state = history.state;
    await act(async () => { stroke(f.target, 'LR'); stroke(f.target, 'LR'); }); expect(calls).toBe(1); expect(location.href).toBe(before);
    if (mode === 'navigate') await userEvent.setup().click(screen.getByRole('button', { name: 'Move' }));
    if (mode === 'same URL navigation') {
      await userEvent.setup().click(screen.getByRole('button', { name: 'Stay' }));
      expect(location.href).toBe(before); expect(history.length).toBe(length); expect(history.state).toEqual(state);
    }
    if (mode === 'hidden') { Object.defineProperty(document, 'hidden', { configurable: true, value: true }); fireEvent(document, new Event('visibilitychange')); }
    if (mode === 'Escape') fireEvent.keyDown(f.target, { key: 'Escape' });
    if (mode === 'preferences') act(() => f.preferences.apply(f.preferences.read()));
    await act(async () => idle.resolve());
    expect(location.pathname).toBe(mode === 'finish' ? '/usage' : '/tasks');
    if (mode === 'failed') expect(screen.getByRole('alert').textContent).toContain('save denied');
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
  });
it.each(['back', 'forward'] as const)('waits for work before history %s and does not move after a stale navigation', async action => {
  const idle = deferred<void>(), work = { settle: () => idle.promise, dirty: () => false };
  const f = mountAction(action, work);
  const original = history[action], moves: string[] = [];
  history[action] = () => { moves.push(action); };
  try {
    await act(async () => stroke(f.target, 'LR')); expect(moves).toEqual([]);
    await act(async () => idle.resolve()); expect(moves).toEqual([action]);
    await act(async () => { stroke(f.target, 'LR'); fireEvent.click(screen.getByRole('button', { name: 'Stay' })); });
    expect(moves).toEqual([action]);
  } finally { history[action] = original; }
});
it('reuses reload settlement, dirty confirmation, cancel focus/selection, failure and retry without a server write', async () => {
  let reloads = 0, broken = false;
  const f = mountAction('reload', { settle: async () => {}, dirty: () => false }, () => { if (broken) throw new Error('reload denied'); reloads++; });
  const user = userEvent.setup();
  await act(async () => stroke(f.target, 'LR')); expect(reloads).toBe(1);
  const draft = screen.getByRole('textbox') as HTMLTextAreaElement; await user.type(draft, 'keep'); draft.setSelectionRange(1, 3);
  await act(async () => stroke(f.target, 'LR')); expect(screen.getByRole('dialog')).toBeTruthy(); expect(reloads).toBe(1);
  await user.click(screen.getByRole('button', { name: '취소' })); expect(document.activeElement).toBe(draft); expect(draft.value).toBe('keep'); expect([draft.selectionStart, draft.selectionEnd]).toEqual([1, 3]);
  await act(async () => stroke(f.target, 'LR')); await user.click(screen.getByRole('button', { name: '새로고침' })); expect(reloads).toBe(2);
  broken = true; await act(async () => stroke(f.target, 'LR')); await user.click(screen.getByRole('button', { name: '새로고침' }));
  expect(screen.getByRole('alert').textContent).toContain('reload denied'); expect(draft.value).toBe('keep');
  broken = false; await act(async () => stroke(f.target, 'LR')); await user.click(screen.getByRole('button', { name: '새로고침' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBe(null)); expect(reloads).toBe(3);
});
it.each(['saving', 'confirmation'])('cancels mouse reload during %s on actual same-URL navigation without altering history or draft', async phase => {
  const idle = deferred<void>(); let reloads = 0, events = 0;
  const f = mountAction('reload', { settle: () => idle.promise, dirty: () => false }, () => { reloads++; });
  const user = userEvent.setup(), draft = screen.getByRole('textbox') as HTMLTextAreaElement;
  await user.type(draft, 'retain'); draft.setSelectionRange(1, 4);
  const before = location.href, length = history.length, state = history.state;
  const observe = () => { events++; }; window.addEventListener('theora:navigate', observe);
  try {
    await act(async () => stroke(f.target, 'LR'));
    if (phase === 'confirmation') { await act(async () => idle.resolve()); await screen.findByRole('dialog'); }
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Stay' })); });
    expect(screen.queryByRole('dialog')).toBe(null); expect(f.target.closest('[inert]')).toBe(null);
    await act(async () => idle.resolve());
    expect(reloads).toBe(0); expect(events).toBe(1); expect(location.href).toBe(before);
    expect(history.length).toBe(length); expect(history.state).toEqual(state); expect(draft.value).toBe('retain');
    expect([draft.selectionStart, draft.selectionEnd]).toEqual([1, 4]);
  } finally { window.removeEventListener('theora:navigate', observe); }
});
it.each(['top', 'bottom'])('scrolls the start box %s without waiting or changing other panels', async action => {
  let calls = 0;
  const f = mountAction(action, { settle: async () => { calls++; }, dirty: () => false });
  const box = f.target.parentElement!; scrollMetrics(box);
  await act(async () => stroke(f.target, 'LR')); expect(box.scrollTop).toBe(action === 'top' ? 0 : 900); expect(calls).toBe(0);
});
it.each([
  ['tasks', '/task/G-1/T-1?project=B&q=needle&source=A', '/tasks?project=B&q=needle'],
  ['done', '/tasks?project=B&q=needle&page=4', '/done?project=B&q=needle&page=4'],
  ['tasks', '/task/G-1/T-1?project=B&q=needle&page=3&view=graph&from=tasks', '/tasks?project=B&q=needle&page=3&view=graph'],
  ['tasks', '/task/G-1/T-1?project=B&q=needle&page=3&view=graph', '/tasks?project=B&q=needle&page=3'],
  ['new-chat', '/task/G-1/T-1?project=B&source=A', '/design?source=A'],
  ['new-chat', '/usage', '/design'], ['settings', '/tasks?project=B', '/settings'], ['usage', '/tasks', '/usage'],
] as const)('navigation %s from %s preserves only its intended context', (action, from, expected) => {
  expect(gesturePath(action, readAddress(new URL(from, location.origin)))).toBe(expected);
});
