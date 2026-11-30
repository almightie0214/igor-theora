import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { Profiler, useEffect } from 'react';
import { applyLanguage } from '../app/language';
import { RoutedApp } from '../app/RoutedApp';
import { CurrentProjectContext, useAddress } from '../app/navigation';
import type { Route, ScreenProps } from '../app/route';
import { Shell } from './Shell';
import { ShellServices } from './ShellServices';
import { RegisteredScreens } from './ScreenRegion';
import { Header } from '../header/Header';
import { HeaderServices, useHeaderProjects } from '../header/HeaderServices';
import { useWorkspaceSummary } from '../screens/workspace/summary';
import { ApiClient, ConsoleDataProvider, ConsoleEvents, ConsoleStore, useSource } from '../data';
import { Stream, VisibilityState, base, deferred } from '../data/test-helpers';

const tasks: Route = { name: 'tasks', paths: ['/tasks'], Screen: TaskScreen };
const inbox: Route = { name: 'inbox', paths: ['/inbox'], Screen: InboxScreen };
const usage: Route = { name: 'usage', paths: ['/usage'], Screen: UsageScreen };
const workspace: Route = { name: 'workspace', paths: ['/'], Screen: () => <main><h1>Goal fixture</h1></main> };
function mountScreens() {
  return render(
    <ConsoleDataProvider store={new ConsoleStore()}>
      <RoutedApp routes={[tasks, inbox, usage, workspace]} />
    </ConsoleDataProvider>,
  );
}
const effects = { active: 0 };
function TaskScreen({ address }: ScreenProps) {
  useEffect(() => { effects.active++; return () => { effects.active--; }; }, []);
  return (
    <main>
      <h1>Task fixture</h1>
      <label>Draft<input defaultValue={address.project} /></label>
      <a href="/usage">report</a>
      <a href="/tasks?project=B">other project</a>
      <a href={`/tasks?project=${address.project}&q=needle`}>query</a>
    </main>
  );
}
function InboxScreen() { return <main><h1>Inbox fixture</h1></main>; }
function UsageScreen() { return <main><h1>Usage fixture</h1></main>; }

const initialWidth = window.innerWidth;
async function resizeTo(width: number) {
  await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
}
beforeEach(() => {
  applyLanguage({
    langCode: 'ko',
    languages: [{ code: 'ko', name: '한국어' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});
afterEach(async () => {
  localStorage.clear();
  window.history.replaceState(null, '', '/');
  await resizeTo(initialWidth);
});

it('persists sidebar collapse, avoids forced collapse at 760-1024px, and exposes collapsed rail labels, counts and dots', async () => {
  const user = userEvent.setup();
  await resizeTo(900);
  window.history.replaceState(null, '', '/?view=goals');
  const api = new ApiClient(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }] });
    if (path === '/api/design') return Response.json({ projects: [{ id: 'A' }], chats: [] });
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.setVisible(true);
  store.base({
    sources: [{
      project: 'A', current: true, after: 1,
      snapshot: {
        project: { name: 'Alpha' },
        tasks: [{ id: 't1', goal: 'g1', status: 'blocked', human_questions: [{ seq: 1 }] }],
        inbox: [{ kind: 'failure_choice', goal: 'g2', key: 'f1' }, { kind: 'failure_choice', goal: 'g3', key: 'f2' }],
        counts: { running: 2, blocked: 1, pending: 0, done: 0 },
      },
    }],
  });
  const wrap = () => (
    <ConsoleDataProvider store={store}>
      <HeaderServices>
        <Shell><main /></Shell>
      </HeaderServices>
    </ConsoleDataProvider>
  );
  const mounted = render(wrap());
  const nav = screen.getByRole('navigation', { name: '탐색' });
  expect(nav.classList.contains('astryx-side-nav')).toBe(true);
  // 900px stays expanded by default (no forced collapse at 760-1024px).
  const collapse = within(nav).getByRole('button', { name: '사이드바 접기' });
  expect(collapse.getAttribute('aria-expanded')).toBe('true');
  const activeTask = within(nav).getByRole('link', { name: 'Task · 실행 2' });
  expect(activeTask.getAttribute('aria-current')).toBe('page');
  expect(activeTask.classList.contains('astryx-side-nav-item')).toBe(true);
  expect(within(nav).getByRole('link', { name: '받은편지함 2' }).hasAttribute('aria-current')).toBe(false);

  await user.click(collapse);
  expect(localStorage.getItem('shell:sidebar')).toBe('true');
  const expand = within(nav).getByRole('button', { name: '사이드바 펼치기' });
  expect(expand.getAttribute('aria-expanded')).toBe('false');
  expect(within(nav).getByRole('button', { name: '새 Goal 대화' })).toBeTruthy();
  expect(within(nav).getByRole('link', { name: '받은편지함 2' })).toBeTruthy();
  expect(within(nav).getByRole('link', { name: '답이 필요함 3' })).toBeTruthy();
  const collapsedTask = within(nav).getByRole('link', { name: 'Task · 실행 2' });
  expect(collapsedTask.getAttribute('aria-current')).toBe('page');
  expect(collapsedTask.querySelector('.shell-rail-dot')).toBeTruthy();

  mounted.unmount();
  render(wrap());
  expect(screen.getByRole('button', { name: '사이드바 펼치기' }).getAttribute('aria-expanded')).toBe('false');
});

it.each([
  ['/tasks', ['Task']],
  ['/done', ['Task']],
  ['/decisions', ['Task']],
  ['/?view=goals', ['Task']],
  ['/task/G-1/T-1?source=A&from=tasks', ['Task']],
  ['/task/G-1/T-1?source=A&from=done', ['Task']],
  ['/task/G-1/T-1?source=A&from=decisions', ['Task']],
  ['/inbox', ['받은편지함']],
  ['/task/G-1/T-1?source=A', []],
  ['/task/G-1/T-1?source=A&from=workspace', []],
  ['/task/G-1/T-1?source=A&from=other', []],
  ['/', []],
] as const)('marks %s active destinations as %j in expanded sidebar', (path, expected) => {
  window.history.replaceState(null, '', path);
  render(<Shell><main /></Shell>);
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const current = within(nav).getAllByRole('link').filter(link => link.getAttribute('aria-current') === 'page');
  expect(current.map(link => link.getAttribute('aria-label'))).toEqual([...expected]);
});

it('switches project query, drops all-projects and q on /decisions, opens new Goal chat target, and shows brand unread and choice markers', async () => {
  const user = userEvent.setup();
  await resizeTo(1440);
  window.history.replaceState(null, '', '/tasks?project=A&page=3');
  const api = new ApiClient(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] });
    if (path === '/api/design') return Response.json({ projects: [{ id: 'A' }, { id: 'B' }], chats: [] });
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.setVisible(true);
  store.base({
    sources: [
      { project: 'A', current: true, after: 1, snapshot: { project: { name: 'Alpha' }, design_unread: { '1': 3 }, design_choices: [1] } },
      { project: 'B', after: 1, snapshot: { project: { name: 'Beta' } } },
    ],
  });
  render(
    <ConsoleDataProvider store={store}>
      <CurrentProjectContext value="A">
        <HeaderServices>
          <Shell><main /></Shell>
        </HeaderServices>
      </CurrentProjectContext>
    </ConsoleDataProvider>,
  );
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const brand = await within(nav).findByRole('link', { name: 'Theora · 읽지 않은 답 3개 · 답할 결정 카드 1개' });
  expect(brand.getAttribute('href')).toBe('/');
  expect(nav.querySelector('[data-brand-choice]')).toBeTruthy();
  expect(within(nav).queryByRole('button', { name: 'Goal 추가' })).toBeNull();

  // Project picker in SideNavHeading updates ?project= and clears page.
  const openProjectMenu = async (label: string) => {
    const heading = nav.querySelector<HTMLElement>('.astryx-side-nav-heading')!;
    expect(within(heading).getByText(label)).toBeTruthy();
    const trigger = within(heading).getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
    trigger.focus();
    await user.keyboard('{Enter}');
    await waitFor(() => expect(trigger.getAttribute('aria-expanded')).toBe('true'));
  };
  await openProjectMenu('Alpha');
  await user.keyboard('{ArrowDown}{ArrowDown}{Enter}');
  expect(location.pathname + location.search).toBe('/tasks?project=B&view=status');

  // New Goal chat uses the same target/project href as GoalList create.
  await user.click(within(nav).getByRole('button', { name: '새 Goal 대화' }));
  expect(location.pathname + location.search).toBe('/design?project=B');

  // All-projects scope targets currentProject (A) as source while preserving empty list project.
  await openProjectMenu('Beta');
  await user.keyboard('{Enter}');
  expect(location.pathname + location.search).toBe('/design?project=');
  await user.click(within(nav).getByRole('button', { name: '새 Goal 대화' }));
  expect(location.pathname + location.search).toBe('/design?project=&source=A');

  // On /decisions, all-projects is omitted and changing project clears q.
  await act(async () => {
    window.history.pushState({}, '', '/decisions?project=A&q=needle&page=2');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await openProjectMenu('Alpha');
  expect(screen.queryByRole('menuitem', { name: '전체 프로젝트' })).toBeNull();
  await user.keyboard('{ArrowDown}{Enter}');
  expect(location.pathname + location.search).toBe('/decisions?project=B');

  // Same-tab click on brand heading link navigates to / without full reload.
  await user.click(within(nav).getByRole('link', { name: 'Theora · 읽지 않은 답 3개 · 답할 결정 카드 1개' }));
  expect(location.pathname + location.search).toBe('/');
});

it('navigates registered sidebar screens and Back with draft, selection, focus and scroll intact', async () => {
  window.history.replaceState(null, '', '/tasks?project=A');
  mountScreens();
  const user = userEvent.setup();
  const draft = screen.getByRole('textbox', { name: 'Draft' }) as HTMLInputElement;
  await user.type(draft, ' unsent');
  draft.setSelectionRange(1, 4, 'backward');
  const main = screen.getByRole('main'); main.scrollTop = 120;
  await user.click(within(screen.getByRole('navigation', { name: '탐색' })).getByRole('link', { name: '받은편지함' }));
  expect(screen.getByRole('heading', { name: 'Inbox fixture' })).toBe(document.activeElement);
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

it('opens Goal via sidebar brand without inheriting saved board view and returns with Back', async () => {
  localStorage.setItem('boardView', 'graph');
  window.history.replaceState(null, '', '/tasks?view=goals');
  mountScreens();
  await userEvent.setup().click(within(screen.getByRole('navigation', { name: '탐색' })).getByRole('link', { name: 'Theora' }));
  expect(location.pathname + location.search).toBe('/');
  expect(screen.getByRole('heading', { name: 'Goal fixture' })).toBeTruthy();
  await act(async () => window.history.back());
  await screen.findByRole('heading', { name: 'Task fixture' });
  expect(location.search).toBe('?view=goals');
});

it('uses a left mobile drawer without bottom nav at <760px, stays reachable while editing, and preserves content across width changes', async () => {
  await resizeTo(390);
  const user = userEvent.setup();
  const api = new ApiClient(async () => Response.json({ projects: [{ id: 'A', name: 'Alpha' }], chats: [] }));
  const store = new ConsoleStore(api);
  store.setVisible(true);
  store.base({ sources: [{ project: 'A', current: true, after: 1, snapshot: { inbox: [{ kind: 'human_question', key: 'q1' }] } }] });
  const mounted = render(
    <ConsoleDataProvider store={store}>
      <HeaderServices>
        <Shell><main><label>Message<input /></label></main></Shell>
      </HeaderServices>
    </ConsoleDataProvider>,
  );
  expect(document.querySelector('.shell-bottom-nav')).toBeNull();
  const input = screen.getByRole('textbox', { name: 'Message' }) as HTMLInputElement;
  await user.type(input, 'draft');
  // Even while editing, the drawer toggle stays reachable in ShellHeader and input is never remounted on resize.
  await resizeTo(1200);
  expect(screen.getByRole('textbox', { name: 'Message' })).toBe(input);
  expect(input.value).toBe('draft');
  await resizeTo(390);
  expect(screen.getByRole('textbox', { name: 'Message' })).toBe(input);
  expect(input.value).toBe('draft');

  const toggle = screen.getByRole('button', { name: '탐색 열기' });
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  await user.click(toggle);
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  const drawer = await screen.findByRole('dialog', { name: '탐색' });
  expect(within(drawer).getByRole('link', { name: '받은편지함 1' })).toBeTruthy();
  expect(within(drawer).getByRole('link', { name: 'Task' })).toBeTruthy();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(toggle.getAttribute('aria-expanded')).toBe('false'));
  await waitFor(() => expect(document.activeElement).toBe(toggle));
  mounted.unmount();
});

it('skips shell and hidden-screen commits on unrelated notices and updates only subscribed shell counters', async () => {
  await resizeTo(1440);
  window.history.replaceState(null, '', '/tasks?project=A');
  let quotaReads = 0;
  const api = new ApiClient(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] });
    if (path === '/api/design') return Response.json({ projects: [{ id: 'A' }, { id: 'B' }], chats: [] });
    if (path === '/api/quotas') { quotaReads++; return Response.json([]); }
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.setVisible(true);
  store.base({
    sources: [
      { project: 'A', current: true, after: 1, snapshot: { project: { name: 'Alpha' }, goals: [], tasks: [], counts: { running: 1, blocked: 0, pending: 0, done: 0 } } },
      { project: 'B', after: 1, snapshot: { project: { name: 'Beta' }, goals: [], tasks: [], counts: { running: 0, blocked: 0, pending: 0, done: 0 } } },
    ],
  });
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
    return (
      <Profiler id="shell" onRender={() => { commits.shell++; }}>
        <Shell header={<Profiler id="header" onRender={() => { commits.header++; }}><Header /></Profiler>}>
          <Profiler id="stage" onRender={() => { commits.stage++; }}>
            <RegisteredScreens route={active} address={address} fallback={<main />} />
          </Profiler>
        </Shell>
      </Profiler>
    );
  }

  render(<ConsoleDataProvider store={store}><ShellServices><HeaderServices><ProfiledShell /></HeaderServices></ShellServices></ConsoleDataProvider>);
  await flush();
  const user = userEvent.setup();
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const opener = within(nav).getByRole('button', { name: /엔진|상태 확인 불가/ });
  await user.click(opener);
  await waitFor(() => expect(opener.getAttribute('aria-expanded')).toBe('true'));
  // happy-dom has no hit testing, so the row is activated the way the keyboard does it: a synthesized click.
  const usageRow = within(document.getElementById(opener.getAttribute('aria-controls')!)!).getByRole('menuitem', { name: '사용량 자세히' });
  act(() => { fireEvent.click(usageRow); });
  await screen.findByRole('heading', { name: 'Usage fixture' });
  await flush();
  reset();

  // HeaderCounts only mounts on list screens and TaskNavItem tracks the selected project (A); unselected B counts and unrelated notices must not commit Header or Shell.
  act(() => {
    store.rows({ source: 'B', tasks: [{ id: 'tb', goal: 'gb', title: 'Other', status: 'running' }], counts: { running: 4, blocked: 0, pending: 0, done: 0 } });
    store.tables({ project: 'B', tables: ['usage', 'decisions', 'task_edges'] });
    store.tables({ project: 'A', tables: ['usage', 'decisions', 'task_edges', 'chat_marks'] });
  });
  await flush();
  expect(commits).toEqual({ shell: 0, header: 0, stage: 0, hidden: 0 });

  // A quotas notice rereads /api/quotas inside UsagePanelProvider without committing Header, stage, or hidden screens.
  const beforeQuotas = quotaReads;
  act(() => { store.tables({ project: 'A', tables: ['quotas'] }); });
  await flush();
  expect(quotaReads).toBe(beforeQuotas + 1);
  expect(commits.header).toBe(0);
  expect(commits.stage).toBe(0);
  expect(commits.hidden).toBe(0);
  reset();

  act(() => {
    store.rows({ source: 'A', counts: { running: 2, blocked: 1, pending: 0, done: 3 } });
  });
  await flush();
  expect(screen.getByRole('link', { name: 'Task · 실행 2' })).toBeTruthy();
  expect(commits.header).toBe(0);
  expect(commits.stage).toBe(0);
  expect(commits.hidden).toBe(0);

  // Collapsed rail attention badge updates without committing Header, stage, or hidden screens.
  await user.click(screen.getByRole('button', { name: '사이드바 접기' }));
  await flush(); reset();
  act(() => { store.rows({ source: 'B', tasks: [{ id: 't1', goal: 'g1', status: 'blocked', human_questions: [{ seq: 1 }] }] }); });
  await flush();
  expect(screen.getByRole('link', { name: '답이 필요함 1' })).toBeTruthy();
  expect([commits.header, commits.stage, commits.hidden]).toEqual([0, 0, 0]);
  expect(commits.shell).toBeGreaterThan(0);

  reset();
  act(() => {
    store.rows({ source: 'B', tasks: [
      { id: 't1', goal: 'g1', status: 'blocked', human_questions: [{ seq: 1 }] },
      { id: 't2', goal: 'g2', status: 'blocked', human_questions: [{ seq: 2 }] },
    ] });
  });
  await flush();
  expect(screen.getByRole('link', { name: '답이 필요함 2' })).toBeTruthy();
  expect([commits.header, commits.stage, commits.hidden]).toEqual([0, 0, 0]);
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
    render(
      <ConsoleDataProvider store={store} events={events}>
        <ShellServices><HeaderServices><Shell header={<Header />}><main /></Shell></HeaderServices></ShellServices>
      </ConsoleDataProvider>,
    );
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
  const tree = (store: ConsoleStore) => (
    <ConsoleDataProvider store={store}>
      <ShellServices><HeaderServices><Shell header={<Header />}><main /></Shell></HeaderServices></ShellServices>
    </ConsoleDataProvider>
  );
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

it('preserves GoalImport draft, selection, and in-flight request across width and collapse changes and opens cleanly from phone drawer', async () => {
  await resizeTo(1440);
  window.history.replaceState(null, '', '/tasks?project=A');
  const user = userEvent.setup();
  const submitDeferred = deferred<Response>();
  const posts: { path: string; body: string }[] = [];
  const api = new ApiClient(async (path, init) => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] });
    if (path === '/api/design') return Response.json({ projects: [{ id: 'A' }, { id: 'B' }], chats: [] });
    if (path.startsWith('/goal/add')) {
      posts.push({ path, body: String(init?.body ?? '') });
      return submitDeferred.promise;
    }
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  store.setVisible(true);
  store.base({
    sources: [
      { project: 'A', current: true, after: 1, snapshot: { project: { name: 'Alpha' } } },
      { project: 'B', after: 1, snapshot: { project: { name: 'Beta' } } },
    ],
  });
  const mounted = render(
    <ConsoleDataProvider store={store}>
      <HeaderServices>
        <Shell><main /></Shell>
      </HeaderServices>
    </ConsoleDataProvider>,
  );

  const openGoalImportFrom = async (container: HTMLElement) => {
    expect(within(container).queryByRole('button', { name: 'Goal 추가' })).toBeNull();
    await user.click(within(container).getByRole('button', { name: '찾기' }));
    const palette = await screen.findByRole('dialog', { name: '찾기' });
    await user.type(within(palette).getByRole('combobox', { name: '찾기' }), 'Goal 추가');
    await within(palette).findByRole('option', { name: /Goal 추가/ });
    await user.keyboard('{Enter}');
    return screen.findByRole('dialog', { name: 'Goal 추가' });
  };

  // Open on desktop via command palette, pick Beta, type draft JSON, then round-trip 1440 -> 390 -> 1440 while open.
  const dialog = await openGoalImportFrom(screen.getByRole('navigation', { name: '탐색' }));
  await user.click(within(dialog).getByRole('button', { name: /프로젝트/ }));
  await user.click(await screen.findByRole('option', { name: 'Beta' }));
  const jsonField = within(dialog).getByLabelText('Goal JSON') as HTMLTextAreaElement;
  await user.click(jsonField);
  await user.paste('{"title":"Keep draft"}');
  jsonField.setSelectionRange(2, 7);

  await resizeTo(390);
  expect(screen.getByLabelText('Goal JSON')).toBe(jsonField);
  expect(jsonField.value).toBe('{"title":"Keep draft"}');
  expect([jsonField.selectionStart, jsonField.selectionEnd]).toEqual([2, 7]);
  await resizeTo(1440);
  expect(screen.getByLabelText('Goal JSON')).toBe(jsonField);
  expect(jsonField.value).toBe('{"title":"Keep draft"}');

  // Close with uncommitted draft, collapse and expand sidebar, then reopen and verify draft + project choice survived.
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Goal 추가' })).toBeNull());
  const nav = screen.getByRole('navigation', { name: '탐색' });
  expect(document.activeElement).toBe(within(nav).getByRole('button', { name: '찾기' }));
  await user.click(within(nav).getByRole('button', { name: '사이드바 접기' }));
  await user.click(within(nav).getByRole('button', { name: '사이드바 펼치기' }));
  const reopened = await openGoalImportFrom(nav);
  expect((within(reopened).getByLabelText('Goal JSON') as HTMLTextAreaElement).value).toBe('{"title":"Keep draft"}');
  expect(within(reopened).getByRole('button', { name: /프로젝트/ }).textContent).toContain('Beta');

  // Start POST /goal/add and verify in-flight request lifetime survives 1440 -> 390 -> 1440 before settling.
  await user.click(within(reopened).getByRole('button', { name: '추가' }));
  await waitFor(() => expect(posts).toHaveLength(1));
  expect(posts[0].path).toBe('/goal/add?project=B');
  await resizeTo(390);
  await resizeTo(1440);
  expect(screen.getByRole('dialog', { name: 'Goal 추가' })).toBeTruthy();
  expect(within(screen.getByRole('dialog', { name: 'Goal 추가' })).getByRole('button', { name: '추가' }).getAttribute('aria-busy')).toBe('true');
  await act(async () => submitDeferred.resolve(Response.json({ id: 'G-99' })));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Goal 추가' })).toBeNull());

  // On phone (<760px), opening Goal 추가 via Find from the mobile drawer closes the modal drawer synchronously
  // so GoalImport opens above an active non-inert page, accepts input, and restores focus to 탐색 열기 on Escape.
  await resizeTo(390);
  const toggle = screen.getByRole('button', { name: '탐색 열기' });
  await user.click(toggle);
  const drawer = await screen.findByRole('dialog', { name: '탐색' }) as HTMLDialogElement;
  expect(drawer.open).toBe(true);
  const mobileDialog = await openGoalImportFrom(drawer);
  expect(drawer.open).toBe(false);
  expect(toggle.getAttribute('aria-expanded')).toBe('false');
  const mobileField = within(mobileDialog).getByLabelText('Goal JSON') as HTMLTextAreaElement;
  expect(mobileField.value).toBe('');
  await user.click(mobileField);
  await user.paste('{"title":"From phone"}');
  expect(mobileField.value).toBe('{"title":"From phone"}');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Goal 추가' })).toBeNull());
  expect(document.activeElement).toBe(toggle);

  // One-way desktop -> phone transition while GoalImport is open must restore focus to visible 탐색 열기 on close,
  // skipping the hidden find button inside the closed MobileNavigation dialog.
  await resizeTo(1440);
  await openGoalImportFrom(screen.getByRole('navigation', { name: '탐색' }));
  await resizeTo(390);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Goal 추가' })).toBeNull());
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '탐색 열기' }));
  mounted.unmount();
});
