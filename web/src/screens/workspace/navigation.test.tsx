import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { CurrentProjectContext, useNavigate } from '../../app/navigation';
import { Button } from '../../parts/controls';
import { useMedia } from '../../shell/environment';
import { WorkspaceLayout } from './WorkspaceLayout';
import { href, useSelection } from './navigation';
import type { WorkspaceItem } from './types';

const items: WorkspaceItem[] = [
  { key: 'first', target: { kind: 'goal', project: 'A', goal: 'first' }, title: 'First', fresh: true, reasons: [], notices: [] },
  { key: 'second', target: { project: 'A', kind: 'goal', goal: 'second' }, title: 'Second', fresh: true, reasons: [], notices: [],
    chat: { id: 8, project: 'A', title: 'Linked', goal: 'second' } },
  { key: 'third', target: { kind: 'goal', project: 'B', goal: 'third' }, title: 'Third', fresh: true, reasons: [], notices: [] },
  { key: 'chat', target: { kind: 'chat', project: 'A', chat: 9 }, title: 'Unlinked', fresh: true, reasons: [], notices: [],
    chat: { id: 9, project: 'A', title: 'Unlinked' } },
];
function Fixture({ rows = items, defaults = rows }: { rows?: readonly WorkspaceItem[]; defaults?: readonly WorkspaceItem[] }) {
  const selection = useSelection(rows, defaults), navigate = useNavigate(), phone = useMedia('(width < 760px)');
  const listButtons = <>
    {rows.map(item => <Button key={item.key} onPress={() => selection.select(item.target)}>{item.title}</Button>)}
    <Button onPress={() => selection.select({ kind: 'new', project: selection.project })}>New</Button>
  </>;
  return <>
    <Button onPress={() => navigate('/?project=A')}>Root A</Button>
    <Button onPress={() => navigate('/?project=B')}>Root B</Button>
    <Button onPress={() => navigate('/design/8?project=A')}>Linked</Button>
    <Button onPress={() => navigate('/?view=goals')}>Board</Button>
    {!phone && <div aria-label="Sidebar picks">{listButtons}</div>}
    <output aria-label="selection">{JSON.stringify(selection.target ?? null)}</output>
    <output aria-label="pane">{selection.initialPane}</output>
    <output aria-label="project filter">{selection.project || 'all'}</output>
    <WorkspaceLayout listVisible={selection.listVisible} onBack={selection.back} list={listButtons}><input aria-label="Compose" /></WorkspaceLayout>
  </>;
}
const selected = () => JSON.parse(screen.getByLabelText('selection').textContent ?? 'null');
async function resize(width: number) {
  await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
}
beforeEach(() => { localStorage.clear(); history.replaceState({}, '', '/?project=A'); window.innerWidth = 1440; });
afterEach(() => { localStorage.clear(); history.replaceState({}, '', '/'); });

it('keeps a desktop root default through phone resize, then respects explicit Back in the same instance', async () => {
  render(<Fixture />); const user = userEvent.setup();
  expect(selected()).toEqual(items[0].target);
  const url = location.href, length = history.length;
  await resize(750);
  expect(selected()).toEqual(items[0].target);
  expect(location.href).toBe(url); expect(history.length).toBe(length);
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  expect(selected()).toBeNull(); expect(screen.getByRole('button', { name: 'First' })).toBeTruthy();
  await resize(1440); await resize(750);
  expect(selected()).toBeNull(); expect(screen.queryByRole('textbox')).toBeNull();
});

it('restores the last Goal on same-project root revisits without reusing another project selection', async () => {
  render(<Fixture />); const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Second' }));
  expect(location.pathname).toBe('/goal/second');
  await user.click(screen.getByRole('button', { name: 'Root A' }));
  expect(selected()).toEqual(items[1].target);
  await user.click(screen.getByRole('button', { name: 'Root B' }));
  expect(selected()).toEqual(items[2].target);
  await user.click(screen.getByRole('button', { name: 'Root A' }));
  expect(selected()).toEqual(items[1].target);
  await user.click(screen.getByRole('button', { name: 'Board' }));
  expect(selected()).toBeNull();
});

it('opens new and unlinked chats from the phone list, and resolves a linked chat to its Goal', async () => {
  window.innerWidth = 390; render(<Fixture />); const user = userEvent.setup();
  expect(selected()).toBeNull();
  await user.click(screen.getByRole('button', { name: 'New' }));
  expect(selected()).toEqual({ kind: 'new', project: 'A' }); expect(location.pathname).toBe('/design');
  expect(screen.getByLabelText('pane').textContent).toBe('chat');
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  await user.click(screen.getByRole('button', { name: 'Unlinked' }));
  expect(selected()).toEqual(items[3].target); expect(location.pathname).toBe('/design/9');
  await user.click(screen.getByRole('button', { name: 'Linked' }));
  expect(selected()).toEqual(items[1].target); expect(location.pathname).toBe('/design/8');
});

it('uses the actual Back/Forward address rather than the remembered Goal or a later project', async () => {
  window.innerWidth = 390; render(<Fixture />); const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Second' }));
  await user.click(screen.getByRole('button', { name: 'Root B' }));
  expect(selected()).toBeNull();
  await act(async () => history.back());
  await waitFor(() => expect(selected()).toEqual(items[1].target));
  await act(async () => history.back());
  await waitFor(() => expect(selected()).toBeNull());
  expect(location.search).toBe('?project=A');
  await act(async () => history.forward());
  await waitFor(() => expect(selected()).toEqual(items[1].target));
});

it('waits for root data once and remembers Goals across remounts without manufacturing a navigation', async () => {
  const view = render(<Fixture rows={[]} />); expect(selected()).toBeNull();
  const url = location.href; view.rerender(<Fixture />);
  expect(selected()).toEqual(items[0].target); expect(location.href).toBe(url);
  await userEvent.setup().click(screen.getByRole('button', { name: 'Second' }));
  view.unmount(); history.replaceState({}, '', '/?project=A'); render(<Fixture />);
  expect(selected()).toEqual(items[1].target);
});

it('preserves explicit list intent in browser history even after widening and selecting again', async () => {
  window.innerWidth = 390; render(<Fixture />); const user = userEvent.setup();
  await resize(390);
  await user.click(screen.getByRole('button', { name: 'Second' }));
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  await resize(1440); expect(selected()).toBeNull();
  await user.click(screen.getByRole('button', { name: 'First' }));
  await act(async () => history.back());
  await waitFor(() => expect(selected()).toBeNull());
  await act(async () => history.forward());
  await waitFor(() => expect(selected()).toEqual(items[0].target));
});

it.each([
  ['', 'A', 'all'], ['?project=', 'A', 'all'], ['?project=A', 'A', 'A'], ['?project=B', 'B', 'B'],
  ['?source=B', 'B', 'all'], ['?project=A&source=B', 'B', 'A'],
])('resolves a direct chat %s against its effective source when data arrives, without changing the root filter', async (query, project, filter) => {
  history.replaceState({}, '', `/design/8${query}`);
  // Same numeric chat id in two projects: never connect to a foreign Goal.
  const rows: WorkspaceItem[] = items.map(item => item.key === 'third'
    ? { ...item, chat: { id: 8, project: 'B', title: 'Other', goal: 'third' } } : item);
  const view = (data: readonly WorkspaceItem[]) => <CurrentProjectContext value="A"><Fixture rows={data} /></CurrentProjectContext>;
  const mounted = render(view([]));
  expect(selected()).toEqual({ kind: 'chat', project, chat: 8 });
  expect(screen.getByLabelText('project filter').textContent).toBe(filter);
  const url = location.href, expected = project === 'A' ? items[1].target : items[2].target;
  mounted.rerender(view(rows)); expect(selected()).toEqual(expected);
  expect(location.href).toBe(url);
  mounted.unmount(); history.replaceState({}, '', '/'); render(view(rows));
  expect(selected()).toEqual(expected);
  expect(screen.getByLabelText('project filter').textContent).toBe('all');
  await userEvent.setup().click(screen.getByRole('button', { name: `Root ${project}` }));
  expect(selected()).toEqual(expected);
});

it('keeps the all-project list filter while selecting a source-specific Goal and returning', async () => {
  history.replaceState({}, '', '/'); render(<Fixture />); const user = userEvent.setup();
  await user.click(screen.getByRole('button', { name: 'Third' }));
  expect(selected()).toEqual(items[2].target);
  expect(new URL(location.href).searchParams.get('project')).toBe('');
  expect(new URL(location.href).searchParams.get('source')).toBe('B');
  await resize(390); await user.click(screen.getByRole('button', { name: '뒤로' }));
  expect(selected()).toBeNull(); expect(screen.getByLabelText('project filter').textContent).toBe('all');
});

it('uses displayed defaults but restores remembered identities outside the bounded display list', async () => {
  const mounted = render(<Fixture defaults={[items[1]]} />);
  expect(selected()).toEqual(items[1].target);
  await userEvent.setup().click(screen.getByRole('button', { name: 'First' }));
  mounted.unmount(); history.replaceState({}, '', '/?project=A');
  render(<Fixture defaults={[items[1]]} />);
  expect(selected()).toEqual(items[0].target);
});

it('roundtrips encoded Goal and notice targets with explicit project context', async () => {
  render(<Fixture rows={[]} />);
  // Go through the same existing navigation boundary used by the real controller.
  const goal = { kind: 'goal' as const, project: 'repo & one', goal: 'goal name' };
  const notice = { kind: 'notice' as const, project: 'repo & one', notice: 'notice:1' };
  act(() => { history.replaceState({}, '', href(goal)); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(selected()).toEqual(goal));
  act(() => { history.replaceState({}, '', href(notice)); window.dispatchEvent(new PopStateEvent('popstate')); });
  expect(selected()).toEqual(notice);
});
