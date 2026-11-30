import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useLayoutEffect, useState } from 'react';
import { expect, it } from 'vitest';
import { RouterProvider } from 'react-aria-components';
import { createRouter } from '../app/route';
import type { Route } from '../app/route';
import { readAddress } from '../app/address';
import { useAddress, useNavigate } from '../app/navigation';
import { HeaderToolsProvider } from '../header/HeaderTools';
import { DataTable } from '../parts/table/DataTable';
import type { TableColumn, TableItem } from '../parts/table/types';
import { ExecutionProvider } from '../screens/detail/ExecutionControls';
import boardRoute from '../screens/board/route';
import workspaceRoute from '../screens/workspace/route';
import { language } from '../screens/board/test-helpers';
import { screenFixture } from '../screens/workspace/screen-fixture';
import { PanelLayout } from './PanelLayout';
import { RegisteredScreens } from './ScreenRegion';

const routes = [boardRoute, workspaceRoute], match = createRouter(routes);
function Outlet() {
  const address = useAddress(), navigate = useNavigate();
  return <RouterProvider navigate={navigate}><ExecutionProvider><HeaderToolsProvider>
    <button>Header control</button><RegisteredScreens route={match(address)} address={address} fallback={null} />
  </HeaderToolsProvider></ExecutionProvider></RouterProvider>;
}
async function go(path: string) {
  await act(async () => { history.pushState({}, '', path); window.dispatchEvent(new PopStateEvent('popstate')); });
}

/** happy-dom has no native scroll range. Model only the browser scroll-property
 * boundary on the real PanelLayout owner; every row still comes from Aria.
 * Record the connected Task contents at each write to distinguish early restore. */
function observeListScroll(list: HTMLElement) {
  const descriptor = Object.getOwnPropertyDescriptor(list, 'scrollTop');
  let top = list.scrollTop;
  const writes: { top: number; tasks: string[] }[] = [];
  Object.defineProperty(list, 'scrollTop', { configurable: true, get: () => top, set: (value: number) => {
    const tasks = [...list.querySelectorAll<HTMLAnchorElement>('a[href]')]
      .filter(link => link.getAttribute('href')?.startsWith('/task/')).map(link => link.textContent ?? '');
    writes.push({ top: value, tasks });
    top = tasks.length ? value : 0;
  } });
  return { writes, detached: () => { top = 0; writes.length = 0; }, restore: () => {
    if (descriptor) Object.defineProperty(list, 'scrollTop', descriptor); else Reflect.deleteProperty(list, 'scrollTop');
  } };
}

it.each(['exact', 'removed', 'empty'] as const)('returns once through real board → Goal workspace → board after %s rows', async change => {
  localStorage.clear(); language(); window.innerWidth = 1440;
  history.replaceState({}, '', '/tasks?project=A');
  const f = screenFixture();
  f.tasks['A/g'].push(...Array.from({ length: 38 }, (_, index) => ({ ...f.tasks['A/g'][1],
    id: `extra-${index}`, title: `Extra ${index}`, seq: index + 3 })));
  f.seed('A', { goals: [f.goals['A/g'], f.goals['A/h']], tasks: [...f.tasks['A/g'], ...f.tasks['A/h']] });
  f.mount(<Outlet />);
  const grid = await screen.findByRole('grid', { name: 'Task 보드' });
  const opener = within(grid).getAllByRole('link').find(link => link.getAttribute('href') === '/goal/g?project=A')!;
  const scroll = grid.closest<HTMLElement>('.table-scroll')!;
  const list = grid.closest<HTMLElement>('.shell-panel-list')!, observed = observeListScroll(list);
  scroll.scrollLeft = 83; list.scrollTop = 61;
  try {
    await userEvent.setup().click(opener);
    await screen.findByRole('heading', { name: 'A g' });
    // The second screen owns focus while the first Activity is disconnected.
    const workspaceOpener = within(screen.getByRole('region', { name: 'Goal 진행' })).getByRole('button', { name: 'A g t' });
    workspaceOpener.focus();
    if (change !== 'exact') await act(async () => f.store.rows({ source: 'A', removed: {
      tasks: (change === 'empty' ? [...f.tasks['A/g'], ...f.tasks['A/h']] : [f.tasks['A/g'][0]])
        .map(row => ({ goal: row.goal, id: row.id })),
    } }));
    observed.detached();
    await go('/tasks?project=A');
    expect(screen.getByRole('grid')).toBe(grid);
    expect(document.activeElement).toBe(change === 'exact'
      ? (opener.isConnected ? opener : within(grid).getByRole('link', { name: 'A g t' }).closest('tr')) : scroll);
    const remaining = change === 'empty' ? [] : [...f.tasks['A/g'], ...f.tasks['A/h']]
      .filter(task => change !== 'removed' || task.id !== 't').map(task => task.title);
    expect(observed.writes).toEqual([{ top: 61, tasks: remaining }]);
    expect([scroll.scrollLeft, list.scrollTop]).toEqual([83, change === 'empty' ? 0 : 61]);
    const header = screen.getByRole('button', { name: 'Header control' }); header.focus();
    await act(async () => f.store.rows({ source: 'A', tasks: [{ ...f.tasks['A/g'][1], title: 'Late SSE' }] }));
    expect(document.activeElement).toBe(header);
    expect(observed.writes).toHaveLength(1);
    if (change === 'exact') {
      // The workspace has its own return memory, independent of the board row.
      // Leave focus in the outgoing screen, not in another valid shell owner.
      scroll.focus(); await go('/goal/g?project=A');
      expect(document.activeElement).toBe(workspaceOpener);
    }
  } finally { observed.restore(); }
});

type Value = { title: string };
const columns: readonly TableColumn<Value>[] = [{ id: 'task', label: 'Task', minWidth: 120, rowHeader: true, render: value => value.title }];
const row = (id: string) => ({ id: encodeURIComponent(JSON.stringify(['A', 'g', id])), textValue: id, value: { title: id } });

/** Keep the real grid mounted while Activity disconnects/reconnects its row refs.
 * Input changes use DataTable's normal collection path, not a simulated grid. */
async function collectionFixture() {
  language();
  let items: readonly TableItem<Value>[] = [row('t'), row('u')], folded = new Set<string | number>();
  let handoff: (() => void) | undefined;
  function Cell({ title }: { title: string }) {
    useLayoutEffect(() => { handoff?.(); }, []);
    return title;
  }
  const cellColumns = [{ ...columns[0], render: (value: Value) => <Cell title={value.title} /> }];
  function Board() {
    const [panel, setPanel] = useState<'none' | 'priority' | 'task'>('none');
    const detail = panel === 'priority'
      ? { id: 'priority', title: 'Priority title', children: <button>Panel control</button> }
      : panel === 'task'
        ? {
            id: 'task', focusKey: 'A/g/t', title: 'Task 상세', keepListFocus: true,
            render: ({ canExpand, expanded, onExpand, onClose }: { canExpand: boolean; expanded: boolean; onExpand: () => void; onClose: () => void }) => (
              <section aria-label="Task 상세">
                <div hidden inert><h2 tabIndex={-1} data-layout-focus="panel-title">Hidden retained Task</h2></div>
                <h2 tabIndex={-1} data-layout-focus="panel-title">Custom Task title</h2>
                {canExpand && <button onClick={onExpand}>{expanded ? '축소' : '확대'}</button>}
                <button onClick={onClose}>{canExpand ? '닫기' : '뒤로'}</button>
                <button>Panel control</button>
              </section>
            ),
          }
        : undefined;
    return <PanelLayout memoryKey="return-test" onClose={() => setPanel('none')} detail={detail}>
      <button onClick={() => setPanel('priority')}>Cover list</button>
      <button onClick={() => setPanel('task')}>Cover custom</button>
      <button>Local control</button>
      <DataTable label="Tasks" widthKey="return-test" columns={cellColumns} room="task" saved={[]} items={items} collapsedKeys={folded} />
    </PanelLayout>;
  }
  const board: Route = { name: 'board', paths: ['/tasks'], Screen: Board };
  const other: Route = { name: 'workspace', paths: ['/goal/g'], Screen: () => <button>Workspace control</button> };
  const element = (path: string) => {
    const address = readAddress(new URL(path, 'http://localhost'));
    return <><button>Header control</button><RegisteredScreens route={path.startsWith('/tasks') ? board : other} address={address} fallback={null} /></>;
  };
  let path = '/tasks?project=A', view!: ReturnType<typeof render>;
  await act(async () => { view = render(element(path)); });
  const update = async () => { await act(async () => view.rerender(element(path))); };
  const visit = async (next: string) => { path = next; await update(); };
  const leave = async () => { await visit('/goal/g?project=A'); screen.getByRole('button', { name: 'Workspace control' }).focus(); };
  return { ...view, leave, visit, update,
    rows: (next: readonly TableItem<Value>[]) => { items = next; },
    fold: () => { folded = new Set(['group']); },
    handoff: (next: () => void) => { handoff = next; } };
}

it.each(['reconnected', 'replaced', 'removed', 'empty', 'folded', 'foreign'] as const)('waits for actual current collection publication: %s', async change => {
  const f = await collectionFixture(), grid = screen.getByRole('grid');
  const original = screen.getByRole('row', { name: 't' }), scroll = screen.getByRole('region', { name: /Tasks 표/ });
  original.focus(); scroll.scrollLeft = 97;
  await f.leave();
  if (change === 'replaced') f.rows([{ ...row('t'), value: { title: 't updated' } }, row('u')]);
  if (change === 'foreign') f.rows([{ ...row('t'), id: encodeURIComponent(JSON.stringify(['B', 'g', 't'])), value: { title: 'B t' } }]);
  if (change === 'removed') f.rows([row('u')]);
  if (change === 'empty') f.rows([]);
  if (change === 'folded') { f.rows([{ type: 'group', id: 'group', label: 'Group', rows: [row('t')] }]); f.fold(); }
  await f.visit('/tasks?project=A');
  expect(screen.getByRole('grid')).toBe(grid);
  const exact = change === 'reconnected' || change === 'replaced';
  const destination = exact ? screen.getByRole('row', { name: change === 'replaced' ? 't updated' : 't' }) : screen.getByRole('region', { name: /Tasks 표/ });
  expect(document.activeElement).toBe(destination);
  if (exact) { expect(destination).not.toBe(original); expect(original.isConnected).toBe(false); }
  expect(scroll.scrollLeft).toBe(97);
  const next = screen.getByRole('button', { name: 'Local control' }); next.focus();
  f.rows([row('t'), row('late')]); await f.update();
  expect(document.activeElement).toBe(next);
});

it.each(['Header control', 'Local control'])('preserves a different owner handoff to %s before rows reconnect', async name => {
  const f = await collectionFixture(); screen.getByRole('row', { name: 't' }).focus();
  await f.leave();
  f.handoff(() => screen.getByRole('button', { name }).focus());
  await f.visit('/tasks?project=A');
  expect(document.activeElement).toBe(screen.getByRole('button', { name }));
  f.rows([row('t'), row('late')]); await f.update();
  expect(document.activeElement).toBe(screen.getByRole('button', { name }));
});

it.each([
  ['default', 'narrow', 'Cover list', 'Priority title'],
  ['default', 'expanded', 'Cover list', 'Priority title'],
  ['custom', 'narrow', 'Cover custom', 'Custom Task title'],
  ['custom', 'expanded', 'Cover custom', 'Custom Task title'],
] as const)('returns to the exact %s panel heading rather than its last control or inert table (%s)', async (_kind, mode, trigger, heading) => {
  const descriptor = Object.getOwnPropertyDescriptor(HTMLDivElement.prototype, 'getBoundingClientRect');
  if (mode === 'expanded') Object.defineProperty(HTMLDivElement.prototype, 'getBoundingClientRect', {
    configurable: true, value: () => DOMRect.fromRect({ width: 1200, height: 900 }),
  });
  try {
    const f = await collectionFixture(), user = userEvent.setup();
    // Leave saved.table pointing at a row before covering the list, and verify both table-saved and panel-control returns.
    screen.getByRole('row', { name: 't' }).focus();
    await user.click(screen.getByRole('button', { name: trigger }));
    if (mode === 'expanded') await user.click(screen.getByRole('button', { name: '확대' }));
    await f.leave(); await f.visit('/tasks?project=A');
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: heading }));
    screen.getByRole('button', { name: 'Panel control' }).focus();
    await f.leave(); await f.visit('/tasks?project=A');
    expect(document.activeElement).toBe(screen.getByRole('heading', { name: heading }));
    screen.getByRole('button', { name: 'Panel control' }).focus();
    await f.update(); expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Panel control' }));
  } finally {
    if (descriptor) Object.defineProperty(HTMLDivElement.prototype, 'getBoundingClientRect', descriptor);
    else Reflect.deleteProperty(HTMLDivElement.prototype, 'getBoundingClientRect');
  }
});
