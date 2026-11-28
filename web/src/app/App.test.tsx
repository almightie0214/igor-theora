import { act, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { useContext, useState } from 'react';
import type { PropsWithChildren } from 'react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it } from 'vitest';
import { RoutedApp as ConnectedApp } from './RoutedApp';
import { ConsoleDataProvider, ConsoleStore } from '../data';
import { CurrentProjectContext, useAddress, useNavigate } from './navigation';
import { createRouter } from './route';
import { readAddress } from './address';
import type { Route, ScreenProps } from './route';

function RoutedApp(props: { routes: readonly Route[] }) {
  const currentProject = useContext(CurrentProjectContext);
  const [store] = useState(() => {
    const value = new ConsoleStore();
    value.base({ sources: [{ project: currentProject, current: true, snapshot: {}, after: 0 }] });
    return value;
  });
  return <ConsoleDataProvider store={store}><ConnectedApp {...props} /></ConsoleDataProvider>;
}

const taskDetail = '/task/G-1/T-1?run=42';
const designPaths = ['/design?source=Beta', '/design/9?source=Beta', '/design/9?project=&source=Beta', '/design/9?project=Gamma&source=Beta'];
const detailPaths = [taskDetail, `${taskDetail}&project=&q=other`, `${taskDetail}&from=done`, `${taskDetail}&from=`];

function Tasks({ address }: ScreenProps) {
  return <main><h1>Tasks {address.boardView}</h1>
    <a href="/fixture">Open fixture</a>
    <a href="/done?view=done&sort=id&dir=asc&goal=g&q=needle">Open history</a>
    {[...designPaths, ...detailPaths, '/design/0'].map(path => <a key={path} href={path}>{path}</a>)}
  </main>;
}
function Design({ address }: ScreenProps) {
  return <main><h1>Design {address.chatId || 'list'} ({address.project || 'all'})</h1></main>;
}
function Usage({ address }: ScreenProps) {
  return <main><h1>Usage {address.query.get('project')}</h1><p>Selected {address.project || 'none'}</p><a href="/design">Open design</a></main>;
}
function Decisions({ address }: ScreenProps) {
  return <main><h1>Decisions</h1><p>Selected {address.project || 'none'}</p>
    {detailPaths.map(path => <a key={path} href={path}>{path}</a>)}
  </main>;
}
function TaskDetail({ address }: ScreenProps) {
  return <main><h1>Task from {address.list} (run {address.run})</h1><p>Board {address.boardView}</p></main>;
}
function History({ address }: ScreenProps) { return <main><h1>History {address.doneView}</h1></main>; }
function Fixture({ address }: ScreenProps) { return <main><h1>Fixture {address.project || 'all'}</h1></main>; }
function Broken(): never { throw new Error('Render failed'); }

const routes: readonly Route[] = [
  { name: 'tasks', paths: ['/', '/tasks'], Screen: Tasks },
  { name: 'fixture', paths: ['/fixture'], Screen: Fixture },
  { name: 'design', paths: ['/design', /^\/design\/\d+$/], Screen: Design },
  { name: 'usage', paths: ['/usage'], Screen: Usage },
  { name: 'decisions', paths: ['/decisions'], Screen: Decisions },
  { name: 'done', paths: ['/done'], Screen: History },
  { name: 'task', paths: [/^\/task\/[^/]+\/[^/]+$/], Screen: TaskDetail },
  { name: 'broken', paths: ['/broken'], Screen: Broken },
];
function mount(currentProject = '', onCaughtError?: (error: unknown) => void) {
  const Wrapper = ({ children }: PropsWithChildren) => <CurrentProjectContext.Provider value={currentProject}>
    <RoutedApp routes={routes} />{children}
  </CurrentProjectContext.Provider>;
  return renderHook(useNavigate, { wrapper: Wrapper, onCaughtError }).result.current;
}
afterEach(() => { window.history.replaceState(null, '', '/'); localStorage.clear(); });

describe('board selection', () => {
  it.each([
    ['/tasks', 'graph', 'graph'], ['/?view=wrong', 'goals', 'goals'], ['/tasks?view=status', 'graph', 'status'],
    ['/task/G-1/T-1?from=tasks', 'graph', 'graph'], ['/tasks', 'wrong', 'status'], ['/tasks', '', 'status'],
  ])('restores direct %s with stored %s to %s without rewriting the URL', (path, saved, view) => {
    localStorage.setItem('boardView', saved);
    window.history.replaceState(null, '', path);
    const navigate = mount();
    const expected = path.startsWith('/task/') ? `Board ${view}` : `Tasks ${view}`;
    expect(screen.getByText(expected)).toBeTruthy();
    expect(location.pathname + location.search).toBe(path);
    act(() => navigate('/settings'));
    act(() => navigate('/tasks'));
    expect(screen.getByRole('heading', { name: `Tasks ${view}` })).toBeTruthy();
  });

  it('retains the board view when entering history and then a Task', async () => {
    window.history.replaceState(null, '', '/tasks?view=graph');
    const navigate = mount();
    await userEvent.setup().click(screen.getByRole('link', { name: 'Open history' }));
    expect(screen.getByRole('heading', { name: 'History tasks' })).toBeTruthy();
    expect(Object.fromEntries(new URLSearchParams(location.search))).toEqual({ view: 'tasks', q: 'needle' });
    act(() => navigate(`${taskDetail}&from=tasks`));
    expect(screen.getByText('Board graph')).toBeTruthy();
  });
});

describe('design and usage project context', () => {
  it.each(designPaths)('only fills an omitted project in %s', async path => {
    window.history.replaceState(null, '', '/tasks?project=Alpha');
    render(<RoutedApp routes={routes} />);
    await userEvent.setup().click(screen.getByRole('link', { name: path }));
    const expected = new URL(path, location.href).searchParams.get('project') ?? 'Alpha';
    expect(new URLSearchParams(location.search).get('project')).toBe(expected);
    expect(screen.getByRole('heading', { name: `Design ${path.startsWith('/design?') ? 'list' : '9'} (${expected || 'all'})` })).toBeTruthy();
  });

  it('keeps direct design entry untouched and does not intercept invalid chat links', () => {
    window.history.replaceState(null, '', '/design/9?source=Beta');
    const navigate = mount();
    expect(screen.getByRole('heading', { name: 'Design 9 (all)' })).toBeTruthy();
    expect(new URLSearchParams(location.search).has('project')).toBe(false);
    act(() => navigate('/tasks'));
    expect(fireEvent.click(screen.getByRole('link', { name: '/design/0' }))).toBe(true);
  });

  it('shows the missing destination for invalid imperative navigation', () => {
    window.history.replaceState(null, '', '/tasks');
    const navigate = mount();
    act(() => navigate('/design/0'));
    expect(screen.getByRole('heading', { name: '대상을 찾을 수 없습니다.' })).toBeTruthy();
  });

  it('keeps usage filters separate from the earlier selected project, including Back', async () => {
    window.history.replaceState(null, '', '/tasks?project=Alpha');
    const navigate = mount();
    act(() => navigate('/usage?project=all'));
    act(() => navigate('/usage-view?project=Beta', { replace: true }));
    expect(screen.getByRole('heading', { name: 'Usage Beta' })).toBeTruthy();
    expect(screen.getByText('Selected Alpha')).toBeTruthy();
    act(() => navigate('/tasks?project=Gamma'));
    window.history.back();
    expect(await screen.findByText('Selected Alpha')).toBeTruthy();
    await userEvent.setup().click(screen.getByRole('link', { name: 'Open design' }));
    expect(screen.getByRole('heading', { name: 'Design list (Alpha)' })).toBeTruthy();
  });

  it('does not adopt a direct usage filter as the console selection', () => {
    window.history.replaceState(null, '', '/usage?project=Beta');
    const navigate = mount();
    act(() => navigate('/design'));
    expect(new URLSearchParams(location.search).get('project')).toBe('');
  });
});

describe('decisions context', () => {
  it.each([
    [taskDetail, { run: '42', project: 'Alpha', q: 'needle', page: '2', from: 'decisions' }],
    [`${taskDetail}&project=&q=other`, { run: '42', project: '', q: 'other', page: '2', from: 'decisions' }],
    [`${taskDetail}&from=done`, { run: '42', from: 'done', view: 'goals' }],
    [`${taskDetail}&from=`, { run: '42', from: '' }],
  ] as const)('inherits missing list query only without from: %s', async (path, query) => {
    window.history.replaceState(null, '', '/decisions?project=Alpha&q=needle&page=2');
    mount();
    await userEvent.setup().click(screen.getByRole('link', { name: path }));
    expect(Object.fromEntries(new URLSearchParams(location.search))).toEqual(query);
  });

  it.each([['project=Alpha&source=Beta', 'Alpha'], ['source=Beta', 'Beta'], ['project=&source=Beta', 'Current']])(
    'resolves effective project from a decision detail with %s', (query, project) => {
      window.history.replaceState(null, '', `/task/G-2/T-1?from=decisions&${query}&q=needle&page=2&run=3`);
      const navigate = mount('Current');
      act(() => navigate(taskDetail));
      expect(Object.fromEntries(new URLSearchParams(location.search))).toEqual({ run: '42', project, q: 'needle', page: '2', from: 'decisions' });
    },
  );

  it('retains selected project across a list without project and uses current project for explicit blank', () => {
    window.history.replaceState(null, '', '/tasks?project=Alpha');
    const navigate = mount('Current');
    act(() => navigate('/decisions?source=Beta'));
    expect(screen.getByText('Selected Alpha')).toBeTruthy();
    act(() => navigate('/decisions?project='));
    expect(screen.getByText('Selected Current')).toBeTruthy();
    act(() => navigate(taskDetail));
    expect(new URLSearchParams(location.search).get('project')).toBe('Current');
  });
});

describe('screen registry', () => {
  it('rejects duplicate names and ambiguous owners', () => {
    expect(() => createRouter([routes[0], { ...routes[0], paths: ['/other'] }])).toThrow(/already registered/);
    const match = createRouter([routes[0], { ...routes[0], name: 'other' }]);
    expect(() => match(readAddressFor('/tasks'))).toThrow(/Ambiguous/);
  });

  it('opens registered links and browser Back, leaving unknown addresses intact', async () => {
    window.history.replaceState(null, '', '/tasks?project=Alpha');
    const navigate = mount();
    await userEvent.setup().click(screen.getByRole('link', { name: 'Open fixture' }));
    expect(screen.getByRole('heading', { name: 'Fixture all' })).toBeTruthy();
    window.history.back();
    expect(await screen.findByRole('heading', { name: 'Tasks status' })).toBeTruthy();
    expect(location.search).toBe('?project=Alpha');
    act(() => navigate('/unknown'));
    expect(screen.getByRole('heading', { name: '대상을 찾을 수 없습니다.' })).toBeTruthy();
    expect(location.pathname).toBe('/unknown');
  });

  it('offers recovery after render failure and clears it on navigation', () => {
    window.history.replaceState(null, '', '/broken');
    const navigate = mount('', () => {});
    expect(screen.getByRole('alert').textContent).toBe('오류');
    expect(screen.getByRole('link', { name: '새로고침' }).getAttribute('href')).toBe(location.href);
    act(() => navigate('/tasks', { replace: true }));
    expect(screen.getByRole('heading', { name: 'Tasks status' })).toBeTruthy();
  });

  it('keeps the same Address object identity until the address or current project changes', () => {
    window.history.replaceState(null, '', '/tasks?project=Alpha');
    let current = 'Alpha';
    const Wrapper = ({ children }: PropsWithChildren) => <CurrentProjectContext.Provider value={current}>{children}</CurrentProjectContext.Provider>;
    const hook = renderHook(() => ({ address: useAddress(), navigate: useNavigate() }), { wrapper: Wrapper });
    const initial = hook.result.current.address;
    hook.rerender();
    expect(hook.result.current.address).toBe(initial);

    act(() => hook.result.current.navigate('/tasks?project=Beta'));
    const moved = hook.result.current.address;
    expect(moved).not.toBe(initial);
    expect(moved.project).toBe('Beta');
    hook.rerender();
    expect(hook.result.current.address).toBe(moved);

    current = 'Gamma';
    hook.rerender();
    expect(hook.result.current.address).not.toBe(moved);
    const switched = hook.result.current.address;
    hook.rerender();
    expect(hook.result.current.address).toBe(switched);
  });
});

function readAddressFor(path: string) { return readAddress(new URL(path, location.href)); }
