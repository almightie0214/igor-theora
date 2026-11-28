import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { Profiler, useEffect } from 'react';
import { RoutedApp } from '../app/RoutedApp';
import { useAddress } from '../app/navigation';
import type { Route, ScreenProps } from '../app/route';
import { Shell } from './Shell';
import { ShellServices } from './ShellServices';
import { RegisteredScreens } from './ScreenRegion';
import { Header } from '../header/Header';
import { HeaderServices, useHeaderProjects } from '../header/HeaderServices';
import { WorkspaceSummaryProvider, useWorkspaceSummary } from '../screens/workspace/summary';
import { ApiClient, ConsoleDataProvider, ConsoleEvents, ConsoleStore, useSource } from '../data';
import { Stream, VisibilityState, base } from '../data/test-helpers';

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

it.each([
  ['/task/G-1/T-1?source=A', 'Goal'],
  ['/task/G-1/T-1?source=A&from=workspace', 'Goal'],
  ['/task/G-1/T-1?source=A&from=other', 'Goal'],
  ['/task/G-1/T-1?source=A&from=tasks', 'Task 보드'],
  ['/task/G-1/T-1?source=A&from=done', '작업 이력'],
  ['/task/G-1/T-1?source=A&from=decisions', '결정'],
] as const)('marks %s as active on %s in navigation', (path, expected) => {
  window.history.replaceState(null, '', path);
  render(<Shell><main /></Shell>);
  const current = screen.getAllByRole('link').filter(link => link.getAttribute('aria-current') === 'page');
  expect(current.map(link => link.getAttribute('aria-label'))).toEqual([expected]);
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
  const api = new ApiClient(async () => Response.json({ projects: [{ id: 'A' }], chats: [] }));
  const store = new ConsoleStore(api);
  store.setVisible(true);
  store.base({ sources: [{ project: 'A', current: true, after: 1, snapshot: { design_choices: [1, 2, 3] } }] });
  const mounted = render(<ConsoleDataProvider store={store}><WorkspaceSummaryProvider projects={[{ id: 'A' }]}>
    <Shell><label>Message<input /></label></Shell>
  </WorkspaceSummaryProvider></ConsoleDataProvider>);
  expect(within(screen.getByRole('navigation')).getByText('3')).toBeTruthy();
  await user.click(screen.getByRole('textbox'));
  expect(screen.queryByRole('navigation')).toBeNull();
  await act(async () => { window.innerWidth = 1200; window.dispatchEvent(new Event('resize')); });
  await act(async () => { window.innerWidth = 390; window.dispatchEvent(new Event('resize')); });
  expect(screen.queryByRole('navigation')).toBeNull();
  await user.click(screen.getByRole('button', { name: '탐색 더 보기' }));
  expect(await screen.findByRole('menuitem', { name: 'Goal 3' })).toBeTruthy();
  act(() => store.rows({ source: 'A', design_choices: [1, 2, 3, 4] }));
  expect(screen.getByRole('menuitem', { name: 'Goal 4' })).toBeTruthy();
  await user.keyboard('{Escape}');
  expect(screen.getByRole('button', { name: '탐색 더 보기' })).toBe(document.activeElement);
  mounted.unmount();
  await act(async () => { window.innerWidth = original; window.dispatchEvent(new Event('resize')); });
});

it('skips shell and hidden-screen commits on unrelated notices and updates only the Goal badge when attention changes', async () => {
  const originalWidth = window.innerWidth;
  await act(async () => { window.innerWidth = 1440; window.dispatchEvent(new Event('resize')); });
  try {
    window.history.replaceState(null, '', '/tasks?project=A');
    let quotas: unknown[] = [];
    const api = new ApiClient(async path => {
      if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] });
      if (path === '/api/design') return Response.json({ projects: [{ id: 'A' }, { id: 'B' }], chats: [] });
      if (path === '/api/quotas') return Response.json(quotas);
      return Response.json({});
    });
    const store = new ConsoleStore(api);
    store.setVisible(true);
    store.base({ sources: [
      { project: 'A', current: true, after: 1, snapshot: { project: { name: 'Alpha' }, goals: [], tasks: [], counts: { running: 1, blocked: 0, pending: 0, done: 0 } } },
      { project: 'B', after: 1, snapshot: { project: { name: 'Beta' }, goals: [], tasks: [], counts: { running: 0, blocked: 0, pending: 0, done: 0 } } },
    ] });
    const commits = { shell: 0, header: 0, stage: 0, hidden: 0 };
    const reset = () => { commits.shell = 0; commits.header = 0; commits.stage = 0; commits.hidden = 0; };
    const flush = async () => { await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); }); };

    function ScopedTasks({ address }: ScreenProps) {
      const source = useSource(address.project);
      const { projects } = useHeaderProjects();
      const summary = useWorkspaceSummary(address.project);
      return <main><h1>Tasks {source?.project?.name ?? address.project} ({projects.length}/{summary.attentionCount})</h1></main>;
    }
    function ProfiledTasks(props: ScreenProps) {
      return <Profiler id="hidden-tasks" onRender={() => { commits.hidden++; }}><ScopedTasks {...props} /></Profiler>;
    }
    const routeA: Route = { name: 'tasks', paths: ['/tasks'], Screen: ProfiledTasks };
    const routeB: Route = { name: 'usage', paths: ['/usage'], Screen: UsageScreen };
    function ProfiledShell() {
      const address = useAddress();
      const active = address.path === '/usage' ? routeB : routeA;
      return <Profiler id="shell" onRender={() => { commits.shell++; }}>
        <Shell header={<Profiler id="header" onRender={() => { commits.header++; }}><Header /></Profiler>}>
          <Profiler id="stage" onRender={() => { commits.stage++; }}>
            <RegisteredScreens route={active} address={address} fallback={<main />} />
          </Profiler>
        </Shell>
      </Profiler>;
    }

    render(<ConsoleDataProvider store={store}><ShellServices><HeaderServices><ProfiledShell /></HeaderServices></ShellServices></ConsoleDataProvider>);
    await flush();
    await userEvent.setup().click(screen.getByRole('link', { name: '사용량' }));
    await screen.findByRole('heading', { name: 'Usage fixture' });
    await flush();
    reset();

    // HeaderCounts on /usage tracks the selected project (A); unselected B counts and unrelated notices must not commit Header or Shell.
    act(() => {
      store.rows({ source: 'B', tasks: [{ id: 'tb', goal: 'gb', title: 'Other', status: 'running' }], counts: { running: 4, blocked: 0, pending: 0, done: 0 } });
      store.tables({ project: 'B', tables: ['usage', 'decisions', 'task_edges'] });
      store.tables({ project: 'A', tables: ['usage', 'decisions', 'task_edges', 'chat_marks'] });
    });
    await flush();
    expect(commits).toEqual({ shell: 0, header: 0, stage: 0, hidden: 0 });

    // A quotas table notice updates the sidebar usage summary without committing Header, stage, or hidden screens.
    quotas = [{ key: 'codex', rank: 1, name: 'al@example.invalid', provider: 'codex', connected: true, state: 'active', windows: [{ label: '5h', used_percent: 42, resets_at: '2099-01-01T00:00:00Z' }] }];
    act(() => { store.tables({ project: 'A', tables: ['quotas'] }); });
    await flush();
    expect(screen.getByRole('button', { name: '사용현황' }).textContent).toContain('42% · 5h');
    expect(commits.header).toBe(0);
    expect(commits.stage).toBe(0);
    expect(commits.hidden).toBe(0);
    reset();

    act(() => {
      store.rows({ source: 'A', counts: { running: 2, blocked: 1, pending: 0, done: 3 } });
    });
    await flush();
    expect(within(screen.getByRole('banner')).getByRole('link', { name: '완료 3' })).toBeTruthy();
    expect(commits.header).toBeGreaterThan(0);
    expect(commits.stage).toBe(0);
    expect(commits.hidden).toBe(0);
    reset();

    act(() => {
      store.rows({ source: 'B', tasks: [{ id: 't1', goal: 'g1', status: 'blocked', human_questions: [{ seq: 1 }] }] });
    });
    await flush();
    expect(screen.getByRole('link', { name: 'Goal 1' })).toBeTruthy();
    expect(commits.header).toBe(0);
    expect(commits.stage).toBe(0);
    expect(commits.hidden).toBe(0);
    expect(commits.shell).toBeGreaterThan(0);

    reset();
    act(() => {
      store.rows({ source: 'B', tasks: [
        { id: 't1', goal: 'g1', status: 'blocked', human_questions: [{ seq: 1 }] },
        { id: 't2', goal: 'g2', status: 'blocked', human_questions: [{ seq: 2 }] },
      ] });
    });
    await flush();
    expect(screen.getByRole('link', { name: 'Goal 2' })).toBeTruthy();
    expect(commits.header).toBe(0);
    expect(commits.stage).toBe(0);
    expect(commits.hidden).toBe(0);
  } finally {
    await act(async () => { window.innerWidth = originalWidth; window.dispatchEvent(new Event('resize')); });
  }
});

it('mounts ErrorToasts and AreaError in Shell for API and SSE failures and clears API errors on recovery', async () => {
  let fail = true;
  const api = new ApiClient(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }] });
    if (path === '/api/design') return Response.json({ projects: [{ id: 'A' }], chats: [] });
    if (path === '/api/quotas') return Response.json([]);
    return new Response(fail ? 'api read failed' : '{}', { status: fail ? 500 : 200 });
  });
  const store = new ConsoleStore(api), visibility = new VisibilityState(), stream = new Stream('/events');
  const events = new ConsoleEvents(store, () => stream, visibility), stop = events.start();
  try {
    render(<ConsoleDataProvider store={store} events={events}>
      <ShellServices><HeaderServices><Shell header={<Header />}><main /></Shell></HeaderServices></ShellServices>
    </ConsoleDataProvider>);
    act(() => stream.emit('base', base('A')));
    await act(async () => { await api.get('/api/sample?project=A').catch(error => api.errors.report(error)); });
    const toastRegion = screen.getByRole('region', { name: '알림' });
    expect(within(toastRegion).getByRole('alert').textContent).toContain('api read failed');
    expect(screen.getAllByRole('alert').filter(node => node.textContent?.includes('api read failed'))).toHaveLength(2);
    fail = false;
    await act(async () => { await api.get('/api/sample?project=A'); });
    expect(within(toastRegion).queryByRole('alert')).toBeNull();
    expect(screen.queryByText('api read failed')).toBeNull();

    // Broken SSE JSON shows the exact same message in both toast and area error.
    act(() => stream.dispatchEvent(new MessageEvent('rows', { data: '{"private":"sse-secret' })));
    const sseToast = within(toastRegion).getByRole('alert').textContent ?? '';
    expect(sseToast).toContain('SSE /events rows');
    expect(sseToast).toContain('SyntaxError');
    expect(sseToast).not.toContain('sse-secret');
    expect(screen.getAllByRole('alert').filter(node => node.textContent === sseToast)).toHaveLength(2);
  } finally { stop(); }
});

it('syncs initial path and store replacement in ShellErrors and clears notices after navigation or view switches', async () => {
  window.history.replaceState(null, '', '/tasks?q=needle');
  let fail = true;
  const makeStore = () => new ConsoleStore(new ApiClient(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }] });
    if (path === '/api/design') return Response.json({ projects: [{ id: 'A' }], chats: [] });
    if (path === '/api/quotas') return Response.json([]);
    return new Response(fail ? 'search failed' : '{}', { status: fail ? 500 : 200 });
  }));
  const firstStore = makeStore(), secondStore = makeStore();
  const tree = (store: ConsoleStore) => <ConsoleDataProvider store={store}>
    <ShellServices><HeaderServices><Shell header={<Header />}><main /></Shell></HeaderServices></ShellServices>
  </ConsoleDataProvider>;
  const mounted = render(tree(firstStore));
  const toastRegion = () => screen.getByRole('region', { name: '알림' });

  // Initial mount must sync ErrorStore.address to '/tasks?q=needle' before failures are reported.
  let reportedAddress = '';
  await act(async () => {
    await firstStore.api.get('/api/project-search?project=&q=needle').catch(error => {
      reportedAddress = error.request.address;
      firstStore.api.errors.report(error, 'board-search');
    });
  });
  expect(reportedAddress).toBe('/tasks?q=needle');
  expect(within(toastRegion()).getByRole('alert').textContent).toContain('search failed');
  expect(screen.getAllByRole('alert').filter(node => node.textContent?.includes('search failed'))).toHaveLength(2);

  // Navigating away and changing view/query clears area error, keeps toast, then clears toast on matching path recovery.
  await act(async () => { history.pushState({}, '', '/usage'); window.dispatchEvent(new PopStateEvent('popstate')); });
  expect(screen.getAllByRole('alert').filter(node => node.textContent?.includes('search failed'))).toHaveLength(1);
  await act(async () => { history.pushState({}, '', '/tasks?view=goals&q=needle'); window.dispatchEvent(new PopStateEvent('popstate')); });
  fail = false;
  await act(async () => { await firstStore.api.get('/api/project-search?project=&q=needle'); });
  expect(within(toastRegion()).queryByRole('alert')).toBeNull();

  // Replacing ConsoleStore at the same path must also sync ErrorStore.address on the new store.
  fail = true;
  mounted.rerender(tree(secondStore));
  let secondAddress = '';
  await act(async () => {
    await secondStore.api.get('/api/project-search?project=&q=needle').catch(error => {
      secondAddress = error.request.address;
      secondStore.api.errors.report(error, 'board-search');
    });
  });
  expect(secondAddress).toBe('/tasks?view=goals&q=needle');
  expect(screen.getAllByRole('alert').filter(node => node.textContent?.includes('search failed'))).toHaveLength(2);
  fail = false;
  await act(async () => { await secondStore.api.get('/api/project-search?project=&q=needle'); });
  expect(within(toastRegion()).queryByRole('alert')).toBeNull();
});
