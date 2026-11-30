import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import type { ReactNode } from 'react';
import { applyLanguage } from '../app/language';
import { RoutedApp } from '../app/RoutedApp';
import { CurrentProjectContext, useAddress } from '../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../data';
import type { Fetch } from '../data';
import { base, deferred } from '../data/test-helpers';
import { CompareScreen } from '../screens/compare/CompareScreen';
import { ExecutionProvider } from '../screens/detail/ExecutionControls';
import { ProjectsScreen } from '../screens/projects/ProjectsScreen';
import { WorkspaceScreen } from '../screens/workspace/WorkspaceScreen';
import workspaceRoute from '../screens/workspace/route';
import { Shell } from '../shell/Shell';
import { Header } from './Header';
import { HeaderServices, useHeaderProjects, useProjectSelectionRevision } from './HeaderServices';
import { HeaderTools } from './HeaderTools';

beforeEach(() => {
  window.innerWidth = 1440; window.dispatchEvent(new Event('resize')); history.replaceState({}, '', '/tasks');
  applyLanguage({
    langCode: 'ko',
    languages: [
      { code: 'ko', name: '한국어' },
      { code: 'en', name: 'English' },
      { code: 'ja', name: '日本語' },
      { code: 'zh-CN', name: '简体中文' },
      { code: 'zh-TW', name: '繁體中文' },
    ],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

afterEach(() => {
  document.querySelectorAll('[data-astryx-live-region]').forEach(node => node.remove());
});

function fixture(fetcher?: Fetch, children?: ReactNode, application?: ReactNode, registryRead?: () => Response | Promise<Response>) {
  const calls: { path: string; init: RequestInit }[] = [];
  let reloads = 0;
  const api = new ApiClient(async (path, init) => {
    calls.push({ path, init });
    if (path === '/api/projects') return registryRead ? registryRead() : new Response(JSON.stringify({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] }));
    // Each read gets its own Response; the workspace summary and sidebar Goal list read independently per attempt.
    if (path === '/api/design' && init.method !== 'POST') return new Response(JSON.stringify({ chats: [], projects: [{ id: 'A' }, { id: 'B' }] }));
    if (path === '/api/quotas' && init.method !== 'POST') return Response.json([]);
    if (init.method !== 'POST') {
      const url = new URL(path, 'http://fixture.test');
      if (url.pathname === '/api/project-board' && url.searchParams.get('finished') === '1') {
        return new Response(JSON.stringify({ goals: [] }));
      }
      if (url.pathname === '/api/project-done') {
        const project = url.searchParams.get('project') || 'A';
        return new Response(JSON.stringify({ groups: [], total: 0, page: 1, projects: [{ id: project }] }));
      }
    }
    return fetcher ? fetcher(path, init) : new Response('{}');
  });
  const store = new ConsoleStore(api);
  store.base(base());
  store.base(base('B'));
  store.setVisible(true);
  const view = render(
    <ConsoleDataProvider store={store}>
      <CurrentProjectContext value="A">
        <ExecutionProvider>
          {application ?? (
            <HeaderServices reload={() => { reloads++; }}>
              <Shell header={<Header />}>{children ?? <main />}</Shell>
            </HeaderServices>
          )}
        </ExecutionProvider>
      </CurrentProjectContext>
    </ConsoleDataProvider>,
  );
  return { store, calls, reloads: () => reloads, ...view };
}

function RegistryProbe() { return <output aria-label="등록 조회">{JSON.stringify(useHeaderProjects())}</output>; }
const registryState = () => JSON.parse(screen.getByLabelText('등록 조회').textContent || '{}');
const posts = (f: ReturnType<typeof fixture>) => f.calls.filter(call => call.init.method === 'POST');
const listBar = () => within(document.querySelector<HTMLElement>('.header-list-bar')!);
async function resize(width: number) { await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); }); }

it('starts /api/projects before first base, keeps readiness across first base, and rereads on second base or projects notice', async () => {
  const first = deferred<Response>(), second = deferred<Response>(), third = deferred<Response>();
  const replies = [first.promise, second.promise, third.promise];
  const calls: string[] = [];
  const api = new ApiClient(async path => {
    calls.push(path);
    if (path === '/api/projects') return replies.shift() ?? new Response(JSON.stringify({ projects: [] }));
    if (path === '/api/design') return new Response(JSON.stringify({ chats: [], projects: [{ id: 'A' }, { id: 'B' }] }));
    return new Response('{}');
  });
  const store = new ConsoleStore(api); store.setVisible(true);
  render(<ConsoleDataProvider store={store}><HeaderServices><RegistryProbe /></HeaderServices></ConsoleDataProvider>);
  expect(calls.filter(path => path === '/api/projects')).toHaveLength(1);
  expect(registryState()).toMatchObject({ pending: true, complete: false, error: '' });

  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  await act(async () => first.resolve(new Response(JSON.stringify({ projects }))));
  expect(registryState()).toMatchObject({ projects, pending: false, complete: true, error: '' });

  act(() => store.base(base('A')));
  expect(calls.filter(path => path === '/api/projects')).toHaveLength(1);
  expect(registryState()).toMatchObject({ projects, pending: false, complete: true, error: '' });

  act(() => store.base(base('A')));
  expect(calls.filter(path => path === '/api/projects')).toHaveLength(2);
  expect(registryState()).toMatchObject({ pending: true, complete: false });
  await act(async () => second.resolve(new Response(JSON.stringify({ projects }))));
  expect(registryState()).toMatchObject({ projects, pending: false, complete: true, error: '' });

  act(() => store.tables({ project: 'A', tables: ['projects'] }));
  expect(calls.filter(path => path === '/api/projects')).toHaveLength(3);
  await act(async () => third.resolve(new Response(JSON.stringify({ projects }))));
  expect(registryState()).toMatchObject({ projects, pending: false, complete: true, error: '' });
});

it.each([
  ['http', 'signal'], ['partial', 'signal'], ['http', 'hidden'], ['partial', 'hidden'],
] as const)('publishes registry pending/completeness with preserved names and %s errors after %s, then clears them on full recovery', async (mode, refresh) => {
  const initial = deferred<Response>(), broken = deferred<Response>(), recovered = deferred<Response>();
  let reply = initial.promise;
  const f = fixture(undefined, <RegistryProbe />, undefined, () => reply);
  expect(registryState()).toMatchObject({ pending: true, complete: false, error: '' });
  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  await act(async () => { initial.resolve(new Response(JSON.stringify({ projects }))); });
  expect(registryState()).toMatchObject({ projects, pending: false, complete: true, error: '' });
  reply = broken.promise;
  if (refresh === 'hidden') {
    act(() => f.store.setVisible(false));
    act(() => f.store.setVisible(true));
    expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1);
    act(() => { f.store.setVisible(false); f.store.tables({ project: 'A', tables: ['projects'] }); });
    expect(registryState()).toMatchObject({ projects, pending: true, complete: false });
    expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1);
    act(() => f.store.setVisible(true));
  } else act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  expect(registryState()).toMatchObject({ projects, pending: true, complete: false });
  await act(async () => {
    broken.resolve(new Response(JSON.stringify(mode === 'http'
      ? { error: 'registry offline' }
      : { projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta', error: 'B unreadable' }], partial: true, registry_error: 'registry offline' }),
    { status: mode === 'http' ? 500 : 200 }));
  });
  expect(registryState()).toMatchObject({ pending: false, complete: false });
  expect(registryState().error).toContain('registry offline');
  expect(registryState().projects.map((project: { name: string }) => project.name)).toEqual(['Alpha', 'Beta']);
  if (mode === 'partial') expect(registryState().projects[1].error).toBe('B unreadable');
  reply = recovered.promise; act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  expect(registryState()).toMatchObject({ pending: true, complete: false });
  await act(async () => { recovered.resolve(new Response(JSON.stringify({ projects }))); });
  expect(registryState()).toMatchObject({ projects, pending: false, complete: true, error: '' });
  expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(3);
});

it.each([
  ['success', 'signal'], ['failure', 'signal'], ['success', 'hidden'], ['failure', 'hidden'],
] as const)('keeps signal refreshes non-aborting and aborts hidden registry %s after %s', async (completion, reason) => {
  const old = deferred<Response>(), current = deferred<Response>();
  let reply = old.promise;
  const f = fixture(undefined, <RegistryProbe />, undefined, () => reply);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1));
  reply = current.promise;
  if (reason === 'hidden') {
    act(() => f.store.setVisible(false));
    expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1);
    act(() => f.store.setVisible(true));
    const reads = f.calls.filter(call => call.path === '/api/projects'); expect(reads).toHaveLength(2); expect(reads[0].init.signal?.aborted).toBe(true);
    expect(registryState()).toMatchObject({ pending: true, complete: false });
    await act(async () => {
      old.resolve(new Response(JSON.stringify(completion === 'success'
        ? { projects: [{ id: 'A', name: 'Obsolete' }] } : { error: 'obsolete failure' }), { status: completion === 'success' ? 200 : 500 }));
    });
    expect(registryState()).toMatchObject({ pending: true, complete: false, error: '' });
  } else {
    act(() => { f.store.tables({ project: 'A', tables: ['projects'] }); f.store.tables({ project: 'A', tables: ['projects'] }); });
    const reads = f.calls.filter(call => call.path === '/api/projects'); expect(reads).toHaveLength(1); expect(reads[0].init.signal?.aborted).toBe(false);
    await act(async () => {
      old.resolve(new Response(JSON.stringify(completion === 'success'
        ? { projects: [{ id: 'A', name: 'First' }] } : { error: 'first failure' }), { status: completion === 'success' ? 200 : 500 }));
    });
    expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(2);
    expect(registryState()).toMatchObject({ pending: true, complete: false });
  }
  await act(async () => { current.resolve(new Response(JSON.stringify({ projects: [{ id: 'A', name: 'Current' }] }))); });
  expect(registryState()).toMatchObject({ projects: [{ id: 'A', name: 'Current' }], pending: false, complete: true, error: '' });
});

function SelectionProbe() { return <output aria-label="선택 판본">{useProjectSelectionRevision()}</output>; }
it('counts real project scope changes across screens via sidebar picker without bumping on reports, SSE, search or plain navigation', async () => {
  history.replaceState({}, '', '/tasks?project=A');
  const f = fixture(undefined, <SelectionProbe />), user = userEvent.setup();
  const epoch = () => Number(screen.getByLabelText('선택 판본').textContent);
  const go = async (path: string, state = {}) => {
    await act(async () => {
      history.pushState(state, '', path); window.dispatchEvent(new PopStateEvent('popstate'));
    });
  };
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const projectMenuName = /^Theora, (?:Open menu|메뉴 열기)$/;
  const select = async (name: string) => {
    const trigger = within(nav).getByRole('button', { name: projectMenuName });
    trigger.focus();
    await user.keyboard('{Enter}');
    await waitFor(() => expect(trigger.getAttribute('aria-expanded')).toBe('true'));
    expect(screen.getByRole('menuitem', { name })).toBeTruthy();
    const steps = name === '전체 프로젝트' ? '' : name === 'Alpha' ? '{ArrowDown}' : '{ArrowDown}{ArrowDown}';
    await user.keyboard(`${steps}{Enter}`);
  };
  await waitFor(() => {
    const heading = nav.querySelector<HTMLElement>('.astryx-side-nav-heading')!;
    expect(within(heading).getByRole('button', { name: projectMenuName })).toBeTruthy();
    expect(within(heading).getByText('Alpha')).toBeTruthy();
  });
  expect(epoch()).toBe(0); await select('Alpha'); expect(epoch()).toBe(0);
  act(() => f.store.rows({ source: 'A', counts: { running: 2 } })); expect(epoch()).toBe(0);
  for (const path of ['/tasks?project=A&q=x', '/task/G-1/T-1?project=A&source=B&from=tasks',
    '/settings', '/projects', '/usage?project=B', '/tasks?project=A']) {
    await go(path, { theoraSelectedProject: 'A' }); expect(epoch()).toBe(0);
  }
  for (const path of ['/inbox', '/task/G-1/T-1?source=A&from=tasks', '/task/G-1/T-1?source=B&from=done', '/tasks?project=A']) {
    await go(path); expect(epoch()).toBe(0);
  }
  await go('/?project=A'); await select('Beta'); expect(epoch()).toBe(1);
  await select('Alpha'); expect(epoch()).toBe(2); await select('전체 프로젝트'); expect(epoch()).toBe(3);
  await select('Alpha'); expect(epoch()).toBe(4);
  await act(async () => history.back()); await waitFor(() => expect(epoch()).toBe(5));
  await act(async () => history.forward()); await waitFor(() => expect(epoch()).toBe(6));
  await go('/decisions', { theoraSelectedProject: 'B' }); expect(epoch()).toBe(7);
  await go('/task/G-1/T-1?from=decisions&source=A', { theoraSelectedProject: 'B' }); expect(epoch()).toBe(7);
  await go('/decisions', { theoraSelectedProject: 'A' }); expect(epoch()).toBe(8);
});

it.each([
  ['/tasks', 'Task'],
  ['/done', 'Task'],
  ['/decisions', 'Task'],
  ['/usage', '사용량'],
  ['/projects', '프로젝트'],
  ['/compare', '비교'],
  ['/settings', '설정'],
] as const)('shows %s screen title in banner heading without console-header top bar', (path, title) => {
  history.replaceState({}, '', path);
  fixture();
  expect(document.querySelector('.console-header')).toBeNull();
  const banner = within(screen.getByRole('banner'));
  expect(banner.getByRole('heading', { name: title, level: 1 })).toBeTruthy();
  expect(banner.queryByRole('button', { name: '도구 더 보기' })).toBeNull();
  expect(banner.queryByRole('button', { name: '받은편지함' })).toBeNull();
  expect(banner.queryByRole('button', { name: /^엔진 상태/ })).toBeNull();
  expect(banner.queryByRole('button', { name: '언어' })).toBeNull();
  expect(banner.queryByRole('button', { name: '테마' })).toBeNull();
});

it.each([
  [1440, '/tasks?view=goals'], [390, '/tasks'],
] as const)('keeps the header heading on registered screens and history navigation at %ipx from %s', async (width, path) => {
  window.innerWidth = width; history.replaceState({}, '', path);
  const routes = ['/tasks', '/usage', '/projects'].map(route => ({
    name: route, paths: [route], Screen: () => <main><p>등록 화면 본문</p><a href="/usage">사용량 이동</a><a href="/projects">프로젝트 이동</a></main>,
  }));
  fixture(undefined, undefined, <RoutedApp routes={routes} />);
  const user = userEvent.setup(), banner = within(screen.getByRole('banner'));
  const expectTitle = (name: string) => {
    expect(banner.getByRole('heading', { name, level: 1 })).toBeTruthy();
    expect(within(screen.getByRole('main')).queryByRole('heading')).toBeNull();
    expect(within(screen.getByRole('main')).getByText('등록 화면 본문')).toBeTruthy();
  };
  expectTitle('Task');
  await resize(width === 1440 ? 390 : 1440); expectTitle('Task');
  await resize(width);
  await user.click(within(screen.getByRole('main')).getByRole('link', { name: '사용량 이동' }));
  expect(location.pathname).toBe('/usage'); expectTitle('사용량');
  await user.click(within(screen.getByRole('main')).getByRole('link', { name: '프로젝트 이동' }));
  expect(location.pathname).toBe('/projects'); expectTitle('프로젝트');
  await act(async () => history.back());
  await banner.findByRole('heading', { name: '사용량' }); expectTitle('사용량');
  await act(async () => history.back());
  await banner.findByRole('heading', { name: 'Task' }); expectTitle('Task');
  expect(location.pathname + location.search).toBe(path);
  await act(async () => history.forward());
  await banner.findByRole('heading', { name: '사용량' }); expectTitle('사용량');
});

it('shows tabs, counts and search in the /tasks list bar below a title-only header, keeps input and selection across SSE and folding, and supports folded Escape', async () => {
  const user = userEvent.setup();
  history.replaceState({}, '', '/tasks?page=3');
  const f = fixture();
  await waitFor(() => expect(f.calls.some(call => call.path === '/api/projects')).toBe(true));
  act(() => {
    f.store.rows({ source: 'A', counts: { running: 1, blocked: 2, pending: 3, ready: 1, done: 4 } });
    f.store.rows({ source: 'B', counts: { running: 2, blocked: 0, pending: 1, ready: 2, done: 5 } });
  });
  const header = screen.getByRole('banner');
  expect(within(header).getByRole('heading', { name: 'Task', level: 1 })).toBeTruthy();
  expect(within(header).queryByRole('searchbox')).toBeNull();
  expect(within(header).queryByRole('navigation', { name: 'Task' })).toBeNull();
  const banner = listBar();
  expect(banner.getByRole('link', { name: '보드 12' }).getAttribute('href')).toBe('/tasks');
  expect(banner.getByRole('link', { name: '완료 9' })).toBeTruthy();
  const field = banner.getByRole('searchbox', { name: '검색' }) as HTMLInputElement;
  await user.type(field, 'needle');
  field.setSelectionRange(1, 4, 'backward');
  expect(new URLSearchParams(location.search).get('q')).toBe('needle');
  expect(new URLSearchParams(location.search).has('page')).toBe(false);
  expect(banner.getByRole('link', { name: '완료 —' })).toBeTruthy();

  act(() => f.store.rows({ source: 'A', counts: { running: 4, blocked: 1, pending: 0, ready: 2, done: 6 } }));
  expect(banner.getByRole('searchbox', { name: '검색' })).toBe(field);
  expect(document.activeElement).toBe(field);
  expect([field.selectionStart, field.selectionEnd, field.selectionDirection]).toEqual([1, 4, 'backward']);

  await resize(800);
  expect(document.activeElement).toBe(field);
  expect(field.value).toBe('needle');
  expect([field.selectionStart, field.selectionEnd, field.selectionDirection]).toEqual([1, 4, 'backward']);

  await resize(1440);
  expect(banner.getByRole('searchbox', { name: '검색' })).toBe(field);
  expect(document.activeElement).toBe(field);

  await user.click(document.body);
  await user.keyboard('/');
  expect(document.activeElement).toBe(field);
  await user.type(field, '/');
  expect(field.value).toBe('needle/');
  await user.keyboard('{Control>}k{/Control}');
  expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull();

  await user.click(document.body);
  await resize(800);
  const trigger = banner.getByRole('button', { name: '검색' });
  await user.keyboard('/');
  expect(await screen.findByRole('dialog', { name: '검색' })).toBeTruthy();
  expect(document.activeElement).toBe(field);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '검색' })).toBeNull());
  expect(document.activeElement).toBe(trigger);

  await user.click(document.body);
  await user.keyboard('{Control>}k{/Control}');
  expect(await screen.findByRole('dialog', { name: '찾기' })).toBeTruthy();
  expect(screen.queryByRole('dialog', { name: '검색' })).toBeNull();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '찾기' })).toBeNull());
});

it('carries project and q on list tabs, hosts list-screen tools in the list bar second row, and clears q when /decisions changes project', async () => {
  history.replaceState({}, '', '/tasks?project=A&q=x');
  const user = userEvent.setup();
  fixture(undefined, <HeaderTools create={<button type="button">Fixture create</button>}><button type="button">Fixture tool</button></HeaderTools>);
  const bar = listBar(), header = within(screen.getByRole('banner'));
  expect(bar.getByRole('link', { name: '이력' }).getAttribute('href')).toBe('/done?project=A&q=x');
  expect(bar.getByRole('link', { name: '결정' }).getAttribute('href')).toBe('/decisions?project=A&q=x');
  const tools = within(document.querySelector<HTMLElement>('.header-list-tools')!);
  expect(tools.getByRole('button', { name: 'Fixture create' }) && tools.getByRole('button', { name: 'Fixture tool' })).toBeTruthy();
  expect(header.queryByRole('button', { name: 'Fixture tool' })).toBeNull();

  await user.click(bar.getByRole('link', { name: '결정' })); expect(location.pathname).toBe('/decisions');
  expect(header.getByRole('heading', { name: 'Task', level: 1 })).toBeTruthy();
  const trigger = within(screen.getByRole('navigation', { name: '탐색' })).getByRole('button', { name: /^Theora, (?:Open menu|메뉴 열기)$/ });
  trigger.focus(); await user.keyboard('{Enter}');
  await waitFor(() => expect(trigger.getAttribute('aria-expanded')).toBe('true'));
  await user.keyboard('{ArrowDown}{Enter}');
  const query = new URLSearchParams(location.search); expect([query.get('project'), query.has('q')]).toEqual(['B', false]);
});

it('hosts CompareScreen and ProjectsScreen create tools in the header bar without changing HeaderTools API', async () => {
  history.replaceState({}, '', '/compare?project=A');
  function CompareRoute() { return <CompareScreen address={useAddress()} />; }
  const first = fixture(async path => {
    if (path.startsWith('/api/compare')) return Response.json({ compares: [] });
    if (path === '/api/settings') return Response.json({ models: {} });
    return Response.json({});
  }, <CompareRoute />);
  const compareBanner = within(screen.getByRole('banner'));
  expect(compareBanner.getByRole('heading', { name: '비교', level: 1 })).toBeTruthy();
  expect(await compareBanner.findByRole('button', { name: '비교 만들기' })).toBeTruthy();
  first.unmount();

  history.replaceState({}, '', '/projects');
  fixture(async path => {
    if (path.includes('/api/project-board')) return Response.json({ goals: [] });
    return Response.json({});
  }, <ProjectsScreen />);
  const projectsBanner = within(screen.getByRole('banner'));
  expect(projectsBanner.getByRole('heading', { name: '프로젝트', level: 1 })).toBeTruthy();
  expect(await projectsBanner.findByRole('button', { name: '프로젝트 추가' })).toBeTruthy();
});

it('projects Goal number, title heading, status pill, start/pause and Goal menu into banner on /goal/G-1 without repeating heading in progress pane', async () => {
  history.replaceState({}, '', '/goal/G-1?project=A');
  const goalRow = { id: 'G-1', seq: 1, title: '헤더 승격 목표', status: 'running', done: 1, total: 2 };
  const taskRow = {
    id: 'T-1', goal: 'G-1', project: 'A', seq: 1, title: '첫 작업', status: 'running',
    execution: { generation: 1, selected: true, active: true }, human_questions: [], pending_inputs: [],
  };
  const f = fixture(async path => {
    if (path.startsWith('/api/goal/G-1')) return Response.json({ ...goalRow, project: 'A', design: '', spec: '', tasks: [taskRow] });
    if (path.startsWith('/api/design/')) return Response.json({ chat: { id: 7, project: 'A', goal: 'G-1', title: '목표 대화' }, drafts: [], turns: [] });
    return Response.json({});
  }, <WorkspaceScreen />);
  act(() => {
    f.store.rows({
      source: 'A',
      goals: [goalRow],
      tasks: [taskRow],
      execution: { available: true, generation: 1 },
    });
  });

  const shellHeader = document.querySelector<HTMLElement>('header.shell-header');
  expect(shellHeader).toBeTruthy();
  expect(shellHeader!.closest('main')).toBeNull();
  const banner = within(shellHeader!);
  expect(await banner.findByRole('heading', { name: '헤더 승격 목표', level: 1 })).toBeTruthy();
  expect(banner.getByText('G-1')).toBeTruthy();
  expect(banner.getByText('실행 중')).toBeTruthy();
  expect(banner.getByRole('button', { name: '일시정지' })).toBeTruthy();
  expect(banner.getByRole('button', { name: 'Goal 메뉴' })).toBeTruthy();

  const progress = within(screen.getByRole('region', { name: 'Goal 진행' }));
  expect(progress.queryByRole('heading', { name: '헤더 승격 목표' })).toBeNull();
  expect(progress.queryByRole('button', { name: 'Goal 메뉴' })).toBeNull();
  expect(progress.getByRole('progressbar', { name: 'Goal 진행률' })).toBeTruthy();
});

it('keeps header-bar Goal execution errors and close results visible when progress pane is hidden by chat tab or Task detail', async () => {
  const user = userEvent.setup();
  const goalRow = { id: 'G-1', seq: 1, title: '피드백 가시 목표', status: 'running', done: 1, total: 2 };
  const taskRow = {
    id: 'T-1', goal: 'G-1', project: 'A', seq: 1, title: '첫 작업', status: 'running',
    execution: { generation: 1, selected: true, active: true }, human_questions: [], pending_inputs: [],
  };
  let rejectMessage = '대화 탭 중 거절';

  // 1. Narrow (< 1100px) on 대화 tab: progress pane is hidden/inert, yet header-bar execution rejection and close status remain visible.
  window.innerWidth = 900; window.dispatchEvent(new Event('resize'));
  history.replaceState({}, '', '/goal/G-1?project=A');
  const first = fixture(async (path, init) => {
    if (path.startsWith('/api/goal/G-1')) return Response.json({ ...goalRow, project: 'A', design: '', spec: '', tasks: [taskRow] });
    if (path.startsWith('/api/design/')) return Response.json({ chat: { id: 7, project: 'A', goal: 'G-1', title: '목표 대화' }, drafts: [], turns: [] });
    if (path.startsWith('/api/task/G-1/T-1')) return Response.json({ ...taskRow, spec: '' });
    if (path.startsWith('/api/log/')) return Response.json([]);
    if (path.startsWith('/execution') && init.method === 'POST') {
      return Response.json({ project: 'A', accepted: false, error: rejectMessage, control: { available: true, generation: 1 } }, { status: 409 });
    }
    if (path.startsWith('/goal/close') && init.method === 'POST') {
      return Response.json({ message: '목표가 닫혔습니다.' });
    }
    return Response.json({});
  }, undefined, <RoutedApp routes={[workspaceRoute]} />);
  act(() => {
    first.store.rows({ source: 'A', goals: [goalRow], tasks: [taskRow], execution: { available: true, generation: 1 } });
  });

  const banner1 = within(document.querySelector<HTMLElement>('header.shell-header')!);
  await banner1.findByRole('heading', { name: '피드백 가시 목표', level: 1 });
  await user.click(screen.getByRole('tab', { name: '대화' }));
  const hiddenProgress1 = document.querySelector<HTMLElement>('.workspace-progress')!;
  expect(hiddenProgress1.closest('[hidden][inert]')).not.toBeNull();

  await user.click(banner1.getByRole('button', { name: '일시정지' }));
  const stopDialog1 = await screen.findByRole('dialog', { name: '일시정지' });
  await user.click(within(stopDialog1).getByRole('button', { name: '일시정지' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '일시정지' })).toBeNull());
  expect(first.calls.filter(call => call.path.startsWith('/execution') && call.init.method === 'POST')).toHaveLength(1);
  const chatAlert = await screen.findByRole('alert');
  expect(chatAlert.textContent).toContain('대화 탭 중 거절');
  expect(chatAlert.closest('[hidden], [inert]')).toBeNull();
  expect(chatAlert.closest('.header-notice-slot')).toBeTruthy();

  await user.click(banner1.getByRole('button', { name: 'Goal 메뉴' }));
  await user.click(await screen.findByRole('menuitem', { name: 'Goal 닫기' }));
  const closeDialog = await screen.findByRole('dialog', { name: 'Goal 닫기' });
  await user.click(within(closeDialog).getByRole('button', { name: 'Goal 닫기' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Goal 닫기' })).toBeNull());
  expect(first.calls.filter(call => call.path.startsWith('/goal/close') && call.init.method === 'POST')).toHaveLength(1);
  const closeStatus = await waitFor(() => {
    const node = document.querySelector<HTMLElement>('.header-notice-slot [role="status"]');
    if (!node) throw new Error('Missing header notice status');
    return node;
  });
  expect(closeStatus.textContent).toContain('목표가 닫혔습니다.');
  expect(closeStatus.closest('[hidden], [inert]')).toBeNull();
  first.unmount();

  // 2. Wide (1440px) with Task detail open: progress pane is hidden/inert behind detail, yet header-bar execution rejection stays visible.
  window.innerWidth = 1440; window.dispatchEvent(new Event('resize'));
  history.replaceState({}, '', '/goal/G-1?project=A');
  rejectMessage = 'Task 상세 중 거절';
  const second = fixture(async (path, init) => {
    if (path.startsWith('/api/goal/G-1')) return Response.json({ ...goalRow, project: 'A', design: '', spec: '', tasks: [taskRow] });
    if (path.startsWith('/api/design/')) return Response.json({ chat: { id: 7, project: 'A', goal: 'G-1', title: '목표 대화' }, drafts: [], turns: [] });
    if (path.startsWith('/api/task/G-1/T-1')) return Response.json({ ...taskRow, spec: '' });
    if (path.startsWith('/api/log/')) return Response.json([]);
    if (path.startsWith('/execution') && init.method === 'POST') {
      return Response.json({ project: 'A', accepted: false, error: rejectMessage, control: { available: true, generation: 1 } }, { status: 409 });
    }
    return Response.json({});
  }, undefined, <RoutedApp routes={[workspaceRoute]} />);
  act(() => {
    second.store.rows({ source: 'A', goals: [goalRow], tasks: [taskRow], execution: { available: true, generation: 1 } });
  });

  const banner2 = within(document.querySelector<HTMLElement>('header.shell-header')!);
  await banner2.findByRole('heading', { name: '피드백 가시 목표', level: 1 });
  const progressArea = screen.getByRole('region', { name: 'Goal 진행' });
  await user.click(within(progressArea).getByRole('link', { name: 'T-1' }));
  await screen.findByRole('region', { name: 'Task 상세' });
  expect(document.querySelector<HTMLElement>('.workspace-progress')!.closest('[hidden][inert]')).not.toBeNull();

  await user.click(banner2.getByRole('button', { name: '일시정지' }));
  const stopDialog2 = await screen.findByRole('dialog', { name: '일시정지' });
  await user.click(within(stopDialog2).getByRole('button', { name: '일시정지' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '일시정지' })).toBeNull());
  expect(second.calls.filter(call => call.path.startsWith('/execution') && call.init.method === 'POST')).toHaveLength(1);
  const detailAlert = await screen.findByRole('alert');
  expect(detailAlert.textContent).toContain('Task 상세 중 거절');
  expect(detailAlert.closest('[hidden], [inert]')).toBeNull();
  expect(detailAlert.closest('.header-notice-slot')).toBeTruthy();
  expect(screen.getByRole('region', { name: 'Task 상세' })).toBeTruthy();
});

it('shows registry error as area error below the header bar and clears it on recovery', async () => {
  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  const initial = deferred<Response>(), staleNonPartial = deferred<Response>(), freshFull = deferred<Response>();
  let reply: Promise<Response> = initial.promise;
  const f = fixture(undefined, <RegistryProbe />, undefined, () => reply);
  await act(async () => initial.resolve(new Response(JSON.stringify({ projects, partial: true, registry_error: 'registry offline' }))));
  expect(registryState()).toMatchObject({ pending: false, complete: false, error: 'registry offline' });

  const banner = screen.getByRole('banner');
  const alert = screen.getByRole('alert');
  expect(alert.textContent).toContain('registry offline');
  expect(banner.contains(alert)).toBe(false);
  expect(alert.closest('.surface-area-error')).toBeTruthy();

  act(() => f.store.rows({ source: 'A', counts: { running: 2 } }));
  expect(registryState()).toMatchObject({ complete: false, error: 'registry offline' });

  reply = Promise.resolve(new Response(JSON.stringify({ error: 'board unavailable' }), { status: 500 }));
  act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  await waitFor(() => expect(registryState().error).toContain('board unavailable'));
  expect(registryState().complete).toBe(false);

  reply = staleNonPartial.promise;
  act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  act(() => f.store.setVisible(false));
  await act(async () => staleNonPartial.resolve(new Response(JSON.stringify({ projects, partial: false }))));
  expect(registryState().complete).toBe(false);

  reply = freshFull.promise;
  act(() => f.store.setVisible(true));
  await act(async () => freshFull.resolve(new Response(JSON.stringify({ projects, partial: false }))));
  expect(registryState()).toMatchObject({ pending: false, complete: true, error: '' });
  expect(screen.queryByRole('alert')).toBeNull();
});

it('treats direct and workspace Task URLs as Goal workspace vs list screen in header title, search, and counts', async () => {
  history.replaceState({}, '', '/task/G-1/T-1?source=A&q=needle');
  const f = fixture();
  await waitFor(() => expect(f.calls.some(call => call.path === '/api/projects')).toBe(true));
  act(() => {
    f.store.rows({ source: 'A', counts: { running: 2, blocked: 1, pending: 3, ready: 0, done: 4 } });
    f.store.rows({ source: 'B', counts: { running: 0, blocked: 0, pending: 0, ready: 0, done: 1 } });
  });
  const banner = within(screen.getByRole('banner'));
  expect(banner.getByRole('heading', { name: 'Goal', level: 1 })).toBeTruthy();
  expect(document.querySelector('.header-list-bar')).toBeNull();
  expect(screen.queryByRole('searchbox', { name: '검색' })).toBeNull();

  act(() => { history.pushState({}, '', '/task/G-1/T-1?source=A&from=tasks&q=needle'); window.dispatchEvent(new PopStateEvent('popstate')); });
  expect(banner.getByRole('heading', { name: 'Task', level: 1 })).toBeTruthy();
  expect(listBar().getByRole('searchbox', { name: '검색' })).toBeTruthy();
  expect(listBar().getByRole('link', { name: '완료 —' })).toBeTruthy();
});

it('shows unavailable status in SideMenu and isolates conflict vs action toasts by key', async () => {
  const user = userEvent.setup();
  let startStatus = 200, restartStatus = 500;
  const initialStart = deferred<Response>();
  let firstStart = true;
  const f = fixture(async path => {
    if (path === '/engine/start') {
      if (firstStart) { firstStart = false; return initialStart.promise; }
      return new Response(JSON.stringify(startStatus === 200 ? {} : { error: 'start failed' }), { status: startStatus });
    }
    if (path === '/ui/restart') {
      return new Response(JSON.stringify(restartStatus === 200 ? {} : { error: 'restart failed' }), { status: restartStatus });
    }
    return new Response('{}');
  });
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const trigger = () => within(nav).getByRole('button', { name: /엔진|상태 확인 불가|켜는 중|끄는 중/ });
  const alerts = () => within(screen.getByRole('region', { name: '알림' })).queryAllByRole('alert');

  act(() => f.store.rows({ source: 'A', engine: { state: undefined, error: 'unreadable', rebuild: { stage: 'ready', head: 'abc' } } }));
  expect(trigger().textContent).toContain('상태 확인 불가');
  await user.click(trigger());
  const unavailableDialog = await screen.findByRole('dialog', { name: '메뉴' });
  expect(within(unavailableDialog).queryByRole('button', { name: /엔진 켜기|엔진 끄기/ })).toBeNull();
  expect(within(unavailableDialog).getByRole('button', { name: 'UI 재시작' })).toBeTruthy();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '메뉴' })).toBeNull());

  act(() => f.store.rows({ source: 'A', engine: { state: 'stopped', error: '' } }));
  await user.click(trigger());
  await user.click(within(await screen.findByRole('dialog', { name: '메뉴' })).getByRole('button', { name: '엔진 켜기' }));
  await user.click(trigger());
  await user.click(within(await screen.findByRole('dialog', { name: '메뉴' })).getByRole('button', { name: 'UI 재시작' }));
  expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('엔진 켜기 진행 중에는 UI 재시작 동작을 실행할 수 없습니다.')]);
  await act(async () => initialStart.resolve(new Response('{}')));
  act(() => f.store.rows({ source: 'A', engine: { state: 'running' } }));
  expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('엔진 켜기 진행 중에는 UI 재시작 동작을 실행할 수 없습니다.')]);
  await user.click(within(alerts()[0]).getByRole('button', { name: '알림 닫기' }));
  expect(alerts()).toHaveLength(0);

  await user.click(trigger());
  await user.click(within(await screen.findByRole('dialog', { name: '메뉴' })).getByRole('button', { name: 'UI 재시작' }));
  await waitFor(() => expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('restart failed')]));
  await user.click(trigger());
  await user.click(within(await screen.findByRole('dialog', { name: '메뉴' })).getByRole('button', { name: '엔진 끄기' }));
  await user.click(within(await screen.findByRole('dialog', { name: '엔진 끄기' })).getByRole('button', { name: '엔진 끄기' }));
  act(() => f.store.rows({ source: 'A', engine: { state: 'stopped' } }));
  expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('restart failed')]);
  restartStatus = 200;
  await user.click(trigger());
  await user.click(within(await screen.findByRole('dialog', { name: '메뉴' })).getByRole('button', { name: 'UI 재시작' }));
  await waitFor(() => expect(alerts()).toHaveLength(0));

  startStatus = 500;
  await user.click(trigger());
  await user.click(within(await screen.findByRole('dialog', { name: '메뉴' })).getByRole('button', { name: '엔진 켜기' }));
  await waitFor(() => expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('start failed')]));
  await user.click(trigger());
  await user.click(within(await screen.findByRole('dialog', { name: '메뉴' })).getByRole('button', { name: 'UI 재시작' }));
  expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('start failed')]);
  startStatus = 200;
  await user.click(trigger());
  await user.click(within(await screen.findByRole('dialog', { name: '메뉴' })).getByRole('button', { name: '엔진 켜기' }));
  act(() => f.store.rows({ source: 'A', engine: { state: 'running' } }));
  await waitFor(() => expect(alerts()).toHaveLength(0));
  expect(posts(f).filter(call => call.path === '/engine/start')).toHaveLength(3);
});
