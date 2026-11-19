import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { useEffect } from 'react';
import { RoutedApp } from '../app/RoutedApp';
import type { Route, ScreenProps } from '../app/route';
import { Shell } from './Shell';
import { ConsoleDataProvider, ConsoleStore } from '../data';

const tasks: Route = { name: 'tasks', paths: ['/tasks'], Screen: TaskScreen };
const usage: Route = { name: 'usage', paths: ['/usage'], Screen: UsageScreen };
const workspace: Route = { name: 'workspace', paths: ['/'], Screen: () => <main><h1>Goal fixture</h1></main> };
function mountScreens() {
  return render(<ConsoleDataProvider store={new ConsoleStore()}><RoutedApp routes={[tasks, usage, workspace]} /></ConsoleDataProvider>);
}
const effects = { active: 0 };
function TaskScreen({ address }: ScreenProps) {
  useEffect(() => { effects.active++; return () => { effects.active--; }; }, []);
  return <main><h1>Task fixture</h1><label>Draft<input defaultValue={address.project} /></label>
    <a href="/usage">report</a><a href="/tasks?project=B">other project</a>
    <a href={`/tasks?project=${address.project}&q=needle`}>query</a></main>;
}
function UsageScreen() { return <main><h1>Usage fixture</h1></main>; }
afterEach(() => { localStorage.clear(); window.history.replaceState(null, '', '/'); });

it('keeps sidebar preference and marks the effective workspace or board destination', async () => {
  const user = userEvent.setup();
  window.history.replaceState(null, '', '/?view=goals');
  const mounted = render(<Shell><main /></Shell>);
  const board = screen.getByRole('link', { name: 'Task 보드' });
  expect(board.getAttribute('aria-current')).toBe('page');
  expect(screen.getByRole('link', { name: 'Goal' }).hasAttribute('aria-current')).toBe(false);
  await user.click(screen.getByRole('button', { name: '사이드바 접기' }));
  expect(screen.getByRole('button', { name: '사이드바 펼치기' }).getAttribute('aria-expanded')).toBe('false');
  mounted.unmount();
  render(<Shell><main /></Shell>);
  expect(screen.getByRole('button', { name: '사이드바 펼치기' })).toBeTruthy();
});

it('navigates registered sidebar screens and Back with draft, selection, focus and scroll intact', async () => {
  window.history.replaceState(null, '', '/tasks?project=A');
  mountScreens();
  const user = userEvent.setup();
  const draft = screen.getByRole('textbox', { name: 'Draft' }) as HTMLInputElement;
  await user.type(draft, ' unsent');
  draft.setSelectionRange(1, 4, 'backward');
  const main = screen.getByRole('main'); main.scrollTop = 120;
  // A sidebar press moves focus out of the screen before the transition.
  // The screen remembers the last content focus as well as cleanup focus.
  await user.click(screen.getByRole('link', { name: '사용량' }));
  expect(screen.getByRole('heading', { name: 'Usage fixture' })).toBe(document.activeElement);
  expect(effects.active).toBe(0);
  await act(async () => window.history.back());
  await screen.findByRole('heading', { name: 'Task fixture' });
  expect(screen.getByRole('textbox', { name: 'Draft' })).toBe(draft);
  expect(draft.value).toBe('A unsent');
  expect(draft.selectionStart).toBe(1); expect(draft.selectionDirection).toBe('backward');
  expect(document.activeElement).toBe(draft);
  expect(main.scrollTop).toBe(120); expect(effects.active).toBe(1);
});

it('retains per-project drafts and does not focus another screen on a query update', async () => {
  window.history.replaceState(null, '', '/tasks?project=A');
  mountScreens();
  const user = userEvent.setup();
  await user.type(screen.getByRole('textbox', { name: 'Draft' }), ' draft A');
  await user.click(screen.getByRole('link', { name: 'other project' }));
  const draftB = screen.getByRole('textbox', { name: 'Draft' }) as HTMLInputElement;
  expect(draftB.value).toBe('B');
  await user.type(draftB, ' draft B');
  await act(async () => window.history.back());
  expect((await screen.findByRole('textbox', { name: 'Draft' }) as HTMLInputElement).value).toBe('A draft A');
  const draft = screen.getByRole('textbox', { name: 'Draft' });
  const query = screen.getByRole('link', { name: 'query' });
  await user.click(query);
  expect(screen.getByRole('textbox', { name: 'Draft' })).toBe(draft);
  expect(document.activeElement).toBe(query);
});

it('opens Goal without inheriting the saved board view and returns with Back', async () => {
  localStorage.setItem('boardView', 'graph');
  window.history.replaceState(null, '', '/tasks?view=goals');
  mountScreens();
  await userEvent.setup().click(screen.getByRole('link', { name: 'Goal' }));
  expect(location.pathname + location.search).toBe('/');
  expect(screen.getByRole('heading', { name: 'Goal fixture' })).toBeTruthy();
  await act(async () => window.history.back());
  await screen.findByRole('heading', { name: 'Task fixture' });
  expect(location.search).toBe('?view=goals');
});

it('keeps phone destinations reachable from the header while editing and after width changes', async () => {
  const original = window.innerWidth;
  await act(async () => { window.innerWidth = 390; window.dispatchEvent(new Event('resize')); });
  const user = userEvent.setup();
  const mounted = render(<Shell attentionCount={3}><label>Message<input /></label></Shell>);
  expect(within(screen.getByRole('navigation')).getByText('3')).toBeTruthy();
  await user.click(screen.getByRole('textbox'));
  expect(screen.queryByRole('navigation')).toBeNull();
  await act(async () => { window.innerWidth = 1200; window.dispatchEvent(new Event('resize')); });
  await act(async () => { window.innerWidth = 390; window.dispatchEvent(new Event('resize')); });
  expect(screen.queryByRole('navigation')).toBeNull();
  await user.click(screen.getByRole('button', { name: '탐색 더 보기' }));
  expect(await screen.findByRole('menuitem', { name: 'Goal 3' })).toBeTruthy();
  mounted.rerender(<Shell attentionCount={4}><label>Message<input /></label></Shell>);
  expect(screen.getByRole('menuitem', { name: 'Goal 4' })).toBeTruthy();
  await user.keyboard('{Escape}');
  expect(screen.getByRole('button', { name: '탐색 더 보기' })).toBe(document.activeElement);
  mounted.unmount();
  await act(async () => { window.innerWidth = original; window.dispatchEvent(new Event('resize')); });
});
