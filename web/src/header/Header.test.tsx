import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import type { ReactNode } from 'react';
import { applyLanguage } from '../app/language';
import { RoutedApp } from '../app/RoutedApp';
import { CurrentProjectContext } from '../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../data';
import type { Fetch } from '../data';
import { base, deferred } from '../data/test-helpers';
import { Shell } from '../shell/Shell';
import { Header } from './Header';
import { HeaderServices, useHeaderProjects, useProjectSelectionRevision } from './HeaderServices';

beforeEach(() => {
  window.innerWidth = 1440; window.dispatchEvent(new Event('resize')); history.replaceState({}, '', '/tasks');
  applyLanguage({ langCode: 'ko', languages: [{ code: 'ko', name: '한국어' }, { code: 'en', name: 'English' }, { code: 'ja', name: '日本語' },
    { code: 'zh-CN', name: '简体中文' }, { code: 'zh-TW', name: '繁體中文' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
});
function fixture(fetcher?: Fetch, children?: ReactNode, application?: ReactNode, registryRead?: () => Response | Promise<Response>) {
  const calls: { path: string; init: RequestInit }[] = []; let reloads = 0;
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
  const store = new ConsoleStore(api); store.base(base()); store.base(base('B')); store.setVisible(true);
  const view = render(<ConsoleDataProvider store={store}><CurrentProjectContext value="A">{application ?? <HeaderServices reload={() => { reloads++; }}>
    <Shell header={<Header />}>{children ?? <main />}</Shell>
  </HeaderServices>}</CurrentProjectContext></ConsoleDataProvider>);
  return { store, calls, reloads: () => reloads, ...view };
}
function RegistryProbe() { return <output aria-label="등록 조회">{JSON.stringify(useHeaderProjects())}</output>; }
const registryState = () => JSON.parse(screen.getByLabelText('등록 조회').textContent || '{}');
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

  // First base counts as the startup read: no second request and no readiness regression.
  act(() => store.base(base('A')));
  expect(calls.filter(path => path === '/api/projects')).toHaveLength(1);
  expect(registryState()).toMatchObject({ projects, pending: false, complete: true, error: '' });

  // Second base triggers a fresh read.
  act(() => store.base(base('A')));
  expect(calls.filter(path => path === '/api/projects')).toHaveLength(2);
  expect(registryState()).toMatchObject({ pending: true, complete: false });
  await act(async () => second.resolve(new Response(JSON.stringify({ projects }))));
  expect(registryState()).toMatchObject({ projects, pending: false, complete: true, error: '' });

  // A projects table signal triggers a fresh read.
  act(() => store.tables({ project: 'A', tables: ['projects'] }));
  expect(calls.filter(path => path === '/api/projects')).toHaveLength(3);
  await act(async () => third.resolve(new Response(JSON.stringify({ projects }))));
  expect(registryState()).toMatchObject({ projects, pending: false, complete: true, error: '' });
});
it.each([
  ['http', 'signal'], ['partial', 'signal'], ['http', 'hidden'], ['partial', 'hidden'],
] as const)('publishes registry pending/completeness with preserved names and %s errors after %s, then clears them on full recovery', async (mode, refresh) => {
  const initial = deferred<Response>(), broken = deferred<Response>(), recovered = deferred<Response>(); let reply = initial.promise;
  const f = fixture(undefined, <RegistryProbe />, undefined, () => reply);
  expect(registryState()).toMatchObject({ pending: true, complete: false, error: '' });
  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  await act(async () => { initial.resolve(new Response(JSON.stringify({ projects }))); });
  expect(registryState()).toMatchObject({ projects, pending: false, complete: true, error: '' });
  reply = broken.promise;
  if (refresh === 'hidden') {
    act(() => f.store.setVisible(false));
    act(() => f.store.setVisible(true));
    // Clean visibility return without any intervening signal does not reread.
    expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1);
    act(() => { f.store.setVisible(false); f.store.tables({ project: 'A', tables: ['projects'] }); });
    expect(registryState()).toMatchObject({ projects, pending: true, complete: false });
    expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1);
    act(() => f.store.setVisible(true));
  } else act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  expect(registryState()).toMatchObject({ projects, pending: true, complete: false });
  await act(async () => { broken.resolve(new Response(JSON.stringify(mode === 'http' ? { error: 'registry offline' }
    : { projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta', error: 'B unreadable' }], partial: true, registry_error: 'registry offline' }),
    { status: mode === 'http' ? 500 : 200 })); });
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
  const old = deferred<Response>(), current = deferred<Response>(); let reply = old.promise;
  const f = fixture(undefined, <RegistryProbe />, undefined, () => reply);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1));
  reply = current.promise;
  if (reason === 'hidden') {
    act(() => f.store.setVisible(false));
    expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(1);
    act(() => f.store.setVisible(true));
    const reads = f.calls.filter(call => call.path === '/api/projects'); expect(reads).toHaveLength(2); expect(reads[0].init.signal?.aborted).toBe(true);
    expect(registryState()).toMatchObject({ pending: true, complete: false });
    await act(async () => { old.resolve(new Response(JSON.stringify(completion === 'success'
      ? { projects: [{ id: 'A', name: 'Obsolete' }] } : { error: 'obsolete failure' }), { status: completion === 'success' ? 200 : 500 })); });
    expect(registryState()).toMatchObject({ pending: true, complete: false, error: '' });
  } else {
    act(() => { f.store.tables({ project: 'A', tables: ['projects'] }); f.store.tables({ project: 'A', tables: ['projects'] }); });
    const reads = f.calls.filter(call => call.path === '/api/projects'); expect(reads).toHaveLength(1); expect(reads[0].init.signal?.aborted).toBe(false);
    await act(async () => { old.resolve(new Response(JSON.stringify(completion === 'success'
      ? { projects: [{ id: 'A', name: 'First' }] } : { error: 'first failure' }), { status: completion === 'success' ? 200 : 500 })); });
    expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(2);
    expect(registryState()).toMatchObject({ pending: true, complete: false });
  }
  await act(async () => { current.resolve(new Response(JSON.stringify({ projects: [{ id: 'A', name: 'Current' }] }))); });
  expect(registryState()).toMatchObject({ projects: [{ id: 'A', name: 'Current' }], pending: false, complete: true, error: '' });
});
function SelectionProbe() { return <output aria-label="선택 판본">{useProjectSelectionRevision()}</output>; }
it('counts real header scope changes across screens but not report filters, same selection, SSE, source, search or plain navigation', async () => {
  history.replaceState({}, '', '/tasks?project=A');
  const f = fixture(undefined, <SelectionProbe />), user = userEvent.setup();
  const epoch = () => Number(screen.getByLabelText('선택 판본').textContent);
  const go = async (path: string, state = {}) => { await act(async () => {
    history.pushState(state, '', path); window.dispatchEvent(new PopStateEvent('popstate'));
  }); };
  const select = async (name: string) => {
    await user.click(screen.getByRole('button', { name: / 프로젝트$/ })); await user.click(await screen.findByRole('option', { name }));
  };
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
const posts = (f: ReturnType<typeof fixture>) => f.calls.filter(call => call.init.method === 'POST');
async function resize(width: number) { await act(async () => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); }); }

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
  expectTitle('Task 보드');
  await resize(width === 1440 ? 390 : 1440); expectTitle('Task 보드');
  await resize(width);
  await user.click(within(screen.getByRole('main')).getByRole('link', { name: '사용량 이동' }));
  expect(location.pathname).toBe('/usage'); expectTitle('사용량');
  await user.click(within(screen.getByRole('main')).getByRole('link', { name: '프로젝트 이동' }));
  expect(location.pathname).toBe('/projects'); expectTitle('프로젝트');
  await act(async () => history.back());
  await banner.findByRole('heading', { name: '사용량' }); expectTitle('사용량');
  await act(async () => history.back());
  await banner.findByRole('heading', { name: 'Task 보드' }); expectTitle('Task 보드');
  expect(location.pathname + location.search).toBe(path);
  await act(async () => history.forward());
  await banner.findByRole('heading', { name: '사용량' }); expectTitle('사용량');
});

it('opens language by keyboard, navigates Home and End, dismisses without writing and returns focus', async () => {
  const user = userEvent.setup(), f = fixture(), trigger = screen.getByRole('button', { name: '언어' });
  trigger.focus(); await user.keyboard('{Enter}'); await user.tab();
  expect(screen.getAllByRole('menuitemradio')).toHaveLength(5);
  expect(screen.getByRole('menuitemradio', { name: '한국어' }).getAttribute('aria-checked')).toBe('true');
  await user.keyboard('{End}'); expect(document.activeElement).toBe(screen.getByRole('menuitemradio', { name: '繁體中文' }));
  await user.keyboard('{Home}'); expect(document.activeElement).toBe(screen.getByRole('menuitemradio', { name: '한국어' }));
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(trigger));
  expect(screen.queryByRole('menu', { name: '언어' })).toBeNull(); expect(posts(f)).toHaveLength(0);
});
it('confirms dirty language change, preserves edits on Escape and failure, and sends one request', async () => {
  const user = userEvent.setup(), f = fixture(async () => new Response(JSON.stringify({ error: 'disk full' }), { status: 500 }), <textarea aria-label="작성" />);
  const field = screen.getByRole('textbox', { name: '작성' }) as HTMLTextAreaElement;
  await user.type(field, '남길 글'); field.setSelectionRange(1, 3, 'backward');
  const choose = async () => { await user.click(screen.getByRole('button', { name: '언어' })); await user.click(screen.getByRole('menuitemradio', { name: 'English' })); };
  await choose(); expect(screen.getByRole('dialog', { name: '언어 변경' })).toBeTruthy();
  await user.keyboard('{Escape}'); await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(posts(f)).toHaveLength(0); expect(field.value).toBe('남길 글'); expect(field.selectionDirection).toBe('backward');
  await choose(); await user.click(screen.getByRole('button', { name: '변경' }));
  await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('disk full'));
  expect(field.value).toBe('남길 글'); expect(f.reloads()).toBe(0);
  expect(posts(f).map(call => [call.path, JSON.parse(String(call.init.body))])).toEqual([['/settings/language', { language: 'en' }]]);
});
it('reloads a clean language change only after its single acknowledgement', async () => {
  const user = userEvent.setup(), response = deferred<Response>(), f = fixture(() => response.promise);
  await user.click(screen.getByRole('button', { name: '언어' })); await user.click(screen.getByRole('menuitemradio', { name: 'English' }));
  expect(f.reloads()).toBe(0); expect(posts(f)).toHaveLength(1);
  await act(async () => response.resolve(new Response('{}'))); await waitFor(() => expect(f.reloads()).toBe(1));
});
it('keeps engine admission pending through HTTP and foreign SSE until home engine reaches the target', async () => {
  const user = userEvent.setup(), response = deferred<Response>(), f = fixture(() => response.promise);
  act(() => f.store.rows({ source: 'A', engine: { state: 'stopped' } }));
  const trigger = () => screen.getByRole('button', { name: /^엔진 상태/ });
  await user.click(trigger()); await user.click(screen.getByRole('menuitem', { name: /엔진 켜기/ }));
  expect(trigger().textContent).toContain('켜는 중…');
  await user.click(trigger()); expect(screen.getByRole('menuitem', { name: '켜는 중…' }).getAttribute('aria-disabled')).toBe('true');
  await user.keyboard('{Escape}'); await act(async () => response.resolve(new Response('{}')));
  act(() => f.store.rows({ source: 'B', engine: { state: 'running' } })); expect(trigger().textContent).toContain('켜는 중…');
  act(() => f.store.rows({ source: 'A', engine: { state: 'running', rebuild: { stage: 'ready' } } }));
  expect(trigger().textContent).toContain('엔진 재시작 대기 중'); expect(posts(f).map(call => call.path)).toEqual(['/engine/start']);
});
it('confirms engine stop, shows full observations and failures, restores focus, and posts UI restart once', async () => {
  const user = userEvent.setup(), f = fixture();
  act(() => f.store.rows({ source: 'A', engine: { state: 'running', rebuild: { stage: 'ready' }, projects: [
    { name: 'Alpha <repo>', status: 'running', observation: { background: [{ stage: 'wiki', run: 17 }], switch_waits: [{ task: 'g/t', stage: 'gate' }] } },
    { name: 'Beta', status: 'leaving', reason: 'worker pending' },
  ] } }));
  const trigger = screen.getByRole('button', { name: /엔진 상태.*사서/ });
  await user.click(trigger); await user.tab(); await user.keyboard('{End}{Escape}'); await waitFor(() => expect(document.activeElement).toBe(trigger));
  await user.click(trigger); expect(screen.getByText('Alpha <repo> · 사서 · run 17')).toBeTruthy();
  expect(screen.getByText(/교체 대기.*g\/t Gate/)).toBeTruthy(); expect(screen.getByText(/Beta.*내보내는 중.*worker pending/)).toBeTruthy();
  await user.click(screen.getByRole('menuitem', { name: '엔진 끄기' })); expect(posts(f)).toHaveLength(0);
  await user.click(within(screen.getByRole('dialog', { name: '엔진 끄기' })).getByRole('button', { name: '엔진 끄기' }));
  await waitFor(() => expect(posts(f)).toHaveLength(1)); expect(posts(f)[0].path).toBe('/engine/stop');
  act(() => f.store.rows({ source: 'A', engine: { state: 'stopped' } })); expect(trigger.textContent).toContain('엔진 꺼짐');
  await user.click(trigger); await user.click(screen.getByRole('menuitem', { name: 'UI 재시작' }));
  await waitFor(() => expect(posts(f).map(call => call.path)).toEqual(['/engine/stop', '/ui/restart']));
});
it('filters projects and search through the route, clears pagination and retains the input on SSE', async () => {
  const user = userEvent.setup(); history.replaceState({}, '', '/tasks?page=3'); const f = fixture();
  await user.click(screen.getByRole('button', { name: /전체 프로젝트 프로젝트/ }));
  await user.click(await screen.findByRole('option', { name: 'Beta' }));
  expect(new URLSearchParams(location.search).get('project')).toBe('B'); expect(new URLSearchParams(location.search).has('page')).toBe(false);
  const field = screen.getByRole('searchbox', { name: '검색' }) as HTMLInputElement;
  await user.type(field, 'needle'); field.setSelectionRange(1, 4);
  act(() => f.store.rows({ source: 'A', counts: { running: 1 } }));
  expect(screen.getByRole('searchbox')).toBe(field); expect(document.activeElement).toBe(field);
  expect([field.selectionStart, field.selectionEnd]).toEqual([1, 4]); expect(new URLSearchParams(location.search).get('q')).toBe('needle');
});
it('aggregates unread and decisions by readable source without navigating, remounting or closing menus', async () => {
  const user = userEvent.setup(), f = fixture(); await waitFor(() => expect(f.calls.some(call => call.path === '/api/projects')).toBe(true));
  act(() => {
    f.store.rows({ source: 'A', design_unread: { '7': 2 }, design_choices: [7], inbox: [{ key: 'one' }], counts: { running: 1, pending: 2, ready: 1, done: 2 } });
    f.store.rows({ source: 'B', design_unread: { '7': 5 }, design_choices: [8], inbox: [{ key: 'one' }], counts: { running: 2, pending: 1, ready: 3, done: 7 } });
  });
  expect(screen.getByRole('link', { name: '대화 · 읽지 않은 답 7개 · 답할 결정 카드 2개' })).toBeTruthy();
  expect(screen.getByRole('link', { name: '완료 9' })).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '언어' })); const option = screen.getByRole('menuitemradio', { name: 'English' }); option.focus();
  act(() => f.store.rows({ source: 'B', design_unread: {} })); expect(document.activeElement).toBe(option); expect(location.pathname).toBe('/tasks');
  await user.keyboard('{Escape}'); expect(screen.getByRole('link', { name: '대화 · 읽지 않은 답 2개 · 답할 결정 카드 2개' })).toBeTruthy();
});
it('preserves search selection across folding and supports folded search Escape', async () => {
  const user = userEvent.setup(); fixture(); const input = screen.getByRole('searchbox') as HTMLInputElement;
  await user.type(input, 'needle'); input.setSelectionRange(1, 4, 'backward'); await resize(800);
  expect(document.activeElement).toBe(input); expect(input.selectionDirection).toBe('backward');
  await resize(1440); expect(screen.getByRole('searchbox')).toBe(input); expect(document.activeElement).toBe(input);
  await user.click(document.body); await resize(800); const trigger = screen.getByRole('button', { name: '검색' });
  await user.click(trigger); expect(document.activeElement).toBe(input); await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '검색' })).toBeNull()); expect(document.activeElement).toBe(trigger);
});
it.each([770, 1000])('preserves the project list on phone to %ipx transition and returns to the visible bar trigger', async width => {
  const user = userEvent.setup(); window.innerWidth = 390; fixture();
  await user.click(screen.getByRole('button', { name: '도구 더 보기' }));
  const trigger = screen.getByRole('button', { name: /전체 프로젝트 프로젝트/ });
  await user.click(trigger); await user.tab(); await user.keyboard('{End}');
  const option = screen.getByRole('option', { name: 'Beta' }); expect(document.activeElement).toBe(option);
  await resize(width); expect(document.activeElement).toBe(option); await user.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(trigger)); expect(screen.queryByRole('dialog', { name: '도구 더 보기' })).toBeNull();
});
it('preserves language and project menus on narrowing and returns into the folded parent before closing it', async () => {
  const user = userEvent.setup(); fixture();
  const language = screen.getByRole('button', { name: '언어' });
  await user.click(language); await user.tab(); await user.keyboard('{End}'); const option = screen.getByRole('menuitemradio', { name: '繁體中文' });
  await resize(1000); expect(document.activeElement).toBe(option); await resize(1440); expect(document.activeElement).toBe(option); await resize(1000);
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(language));
  expect(screen.getByRole('dialog', { name: '도구 더 보기' }).contains(language)).toBe(true);
  await user.keyboard('{Escape}{Escape}'); await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '도구 더 보기' })));
  const project = screen.getByRole('button', { name: /전체 프로젝트 프로젝트/ }); await user.click(project); await user.tab(); await user.keyboard('{End}');
  const active = screen.getByRole('option', { name: 'Beta' }); await resize(390); expect(document.activeElement).toBe(active); await resize(1000); expect(document.activeElement).toBe(active); await resize(390);
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(project));
  expect(screen.getByRole('dialog', { name: '도구 더 보기' }).contains(project)).toBe(true);
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '도구 더 보기' })));
});
it('preserves the theme surface through folding and SSE and returns to the visible trigger', async () => {
  const user = userEvent.setup(), f = fixture(), trigger = screen.getByRole('button', { name: /^테마$/ });
  await user.click(trigger);
  const card = within(screen.getByRole('dialog', { name: /^테마$/ })).getByRole('button', { name: '기본 다크' });
  card.focus();
  act(() => f.store.rows({ source: 'A', counts: { running: 4 } }));
  await resize(1000); expect(document.activeElement).toBe(card);
  await resize(1440); expect(document.activeElement).toBe(card);
  await resize(390); expect(document.activeElement).toBe(card);
  await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(trigger));
  expect(screen.getByRole('dialog', { name: '도구 더 보기' }).contains(trigger)).toBe(true);
  await user.keyboard('{Escape}{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: '도구 더 보기' })));
});
it('keeps a theme chosen from the header menu after the menu closes', async () => {
  const user = userEvent.setup(); fixture();
  await user.click(screen.getByRole('button', { name: /^테마$/ }));
  await user.click(within(screen.getByRole('dialog', { name: /^테마$/ })).getByRole('button', { name: '기본 다크' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: /^테마$/ })).toBeNull());
  expect(document.documentElement.dataset).toMatchObject({ palette: 'dark', scheme: 'dark' });
  expect(localStorage.getItem('theme')).toBe('dark');
  localStorage.removeItem('theme');
});
it('keeps registry names authoritative, fills a missing current source without mutating the registry and retains names on read failure', async () => {
  const user = userEvent.setup(), first = deferred<Response>(); let reply = first.promise;
  const f = fixture(undefined, undefined, undefined, () => reply);
  await user.click(screen.getByRole('button', { name: /전체 프로젝트 프로젝트/ }));
  expect(screen.getByRole('option', { name: 'A' })).toBeTruthy();
  await act(async () => first.resolve(new Response(JSON.stringify({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] }))));
  await screen.findByRole('option', { name: 'Alpha' });
  act(() => f.store.rows({ source: 'A', project: { id: 'A', name: 'Old snapshot name' } }));
  expect(screen.getByRole('option', { name: 'Alpha' })).toBeTruthy();
  expect(screen.queryByRole('option', { name: 'Old snapshot name' })).toBeNull();
  reply = Promise.resolve(new Response(JSON.stringify({ projects: [{ id: 'B', name: 'Beta' }] })));
  act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  await screen.findByRole('option', { name: 'Old snapshot name' });
  act(() => f.store.rows({ source: 'A', project: { id: 'A', name: 'Current fallback' } }));
  expect(screen.getByRole('option', { name: 'Current fallback' })).toBeTruthy();
  expect(screen.getAllByRole('option')).toHaveLength(3);
  reply = Promise.resolve(new Response(JSON.stringify({ error: 'registry offline' }), { status: 500 }));
  act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('registry offline'));
  expect(screen.getByRole('option', { name: 'Current fallback' })).toBeTruthy();
  expect(screen.getByRole('option', { name: 'Beta' })).toBeTruthy();
  expect(f.calls.filter(call => call.path === '/api/projects')).toHaveLength(3);
});
it('contains keyboard traversal in folded tools and returns focus after Escape', async () => {
  const user = userEvent.setup(); window.innerWidth = 390; fixture(); const more = screen.getByRole('button', { name: '도구 더 보기' });
  await user.click(more); const dialog = screen.getByRole('dialog', { name: '도구 더 보기' });
  const done = within(dialog).getByRole('link', { name: /완료/ });
  await user.tab(); expect(document.activeElement).toBe(done); await user.tab(); await user.tab(); await user.tab(); await user.tab();
  expect(document.activeElement).toBe(done); await user.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(more));
});
it('keeps partial registry state across unrelated SSE, failed reads, and discarded non-partial replies until a fresh full read', async () => {
  const projects = [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }];
  const initial = deferred<Response>(), staleNonPartial = deferred<Response>(), freshFull = deferred<Response>();
  let reply: Promise<Response> = initial.promise;
  const f = fixture(undefined, <RegistryProbe />, undefined, () => reply);
  await act(async () => initial.resolve(new Response(JSON.stringify({ projects, partial: true, registry_error: 'registry offline' }))));
  expect(registryState()).toMatchObject({ pending: false, complete: false, error: 'registry offline' });
  expect(screen.getByRole('alert').textContent).toContain('registry offline');

  // Unrelated snapshot rows success does not clear partial state.
  act(() => f.store.rows({ source: 'A', counts: { running: 2 } }));
  expect(registryState()).toMatchObject({ complete: false, error: 'registry offline' });

  // A failed /api/projects read keeps complete:false and reports the failure.
  reply = Promise.resolve(new Response(JSON.stringify({ error: 'board unavailable' }), { status: 500 }));
  act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  await waitFor(() => expect(registryState().error).toContain('board unavailable'));
  expect(registryState().complete).toBe(false);

  // An aborted/late non-partial response cannot clear partial state.
  reply = staleNonPartial.promise;
  act(() => f.store.tables({ project: 'A', tables: ['projects'] }));
  act(() => f.store.setVisible(false));
  await act(async () => staleNonPartial.resolve(new Response(JSON.stringify({ projects, partial: false }))));
  expect(registryState().complete).toBe(false);

  // Returning to visible with a fresh non-partial response clears the error and marks complete.
  reply = freshFull.promise;
  act(() => f.store.setVisible(true));
  await act(async () => freshFull.resolve(new Response(JSON.stringify({ projects, partial: false }))));
  expect(registryState()).toMatchObject({ pending: false, complete: true, error: '' });
  expect(screen.queryByRole('alert')).toBeNull();
});
it.each(['/', '/usage', '/projects'] as const)('shows live Task counts on %s, folds them on narrow viewports, and keeps dash during board search', async path => {
  const user = userEvent.setup();
  history.replaceState({}, '', path);
  const f = fixture();
  await waitFor(() => expect(f.calls.some(call => call.path === '/api/projects')).toBe(true));
  act(() => {
    f.store.rows({ source: 'A', counts: { running: 1, blocked: 2, pending: 3, ready: 1, done: 4 } });
    f.store.rows({ source: 'B', counts: { running: 2, blocked: 0, pending: 1, ready: 2, done: 5 } });
  });
  const banner = within(screen.getByRole('banner'));
  const expectCounts = (scope: ReturnType<typeof within>, values: readonly [string, string, string, string]) => {
    expect(scope.getByRole('link', { name: `완료 ${values[3]}` })).toBeTruthy();
    const counts = scope.getByRole('link', { name: `완료 ${values[3]}` }).parentElement!;
    expect([...counts.querySelectorAll('strong')].map(node => node.textContent)).toEqual(values.slice(0, 3));
  };
  expectCounts(banner, ['3', '2', '7', '9']);
  act(() => f.store.rows({ source: 'A', counts: { running: 4, blocked: 1, pending: 0, ready: 2, done: 6 } }));
  expectCounts(banner, ['6', '1', '5', '11']);

  await resize(390);
  expect(banner.queryByRole('link', { name: '완료 11' })).toBeNull();
  await user.click(banner.getByRole('button', { name: '도구 더 보기' }));
  expectCounts(within(screen.getByRole('dialog', { name: '도구 더 보기' })), ['6', '1', '5', '11']);
  await user.keyboard('{Escape}');

  await resize(1440);
  act(() => { history.pushState({}, '', '/tasks?q=needle'); window.dispatchEvent(new PopStateEvent('popstate')); });
  expectCounts(banner, ['—', '—', '—', '—']);
});

it('treats direct and workspace Task URLs as Goal workspace in header title, search, project filter, and counts', async () => {
  history.replaceState({}, '', '/task/G-1/T-1?source=A&q=needle');
  const f = fixture();
  await waitFor(() => expect(f.calls.some(call => call.path === '/api/projects')).toBe(true));
  act(() => {
    f.store.rows({ source: 'A', counts: { running: 2, blocked: 1, pending: 3, ready: 0, done: 4 } });
    f.store.rows({ source: 'B', counts: { running: 0, blocked: 0, pending: 0, ready: 0, done: 1 } });
  });
  const banner = within(screen.getByRole('banner'));
  expect(banner.getByRole('heading', { name: 'Goal', level: 1 })).toBeTruthy();
  expect(banner.getByRole('button', { name: /프로젝트$/ })).toBeTruthy();
  expect(banner.queryByRole('searchbox', { name: '검색' })).toBeNull();
  expect(banner.getByRole('link', { name: '완료 5' })).toBeTruthy();

  act(() => { history.pushState({}, '', '/task/G-1/T-1?source=A&from=tasks&q=needle'); window.dispatchEvent(new PopStateEvent('popstate')); });
  expect(banner.getByRole('heading', { name: 'Task 보드', level: 1 })).toBeTruthy();
  expect(banner.getByRole('searchbox', { name: '검색' })).toBeTruthy();
  expect(banner.getByRole('link', { name: '완료 —' })).toBeTruthy();
});

it('explains blocked UI restart during engine start, deduplicates same action, and shows dismissible error toasts', async () => {
  const user = userEvent.setup(), startReply = deferred<Response>(), restartReply = deferred<Response>();
  const f = fixture(async path => {
    if (path === '/engine/start') return startReply.promise;
    if (path === '/ui/restart') return restartReply.promise;
    return new Response('{}');
  });
  act(() => f.store.rows({ source: 'A', engine: { state: 'stopped' } }));
  const trigger = () => screen.getByRole('button', { name: /^엔진 상태/ });
  const toasts = () => screen.getByRole('region', { name: '알림' });
  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: /엔진 켜기/ }));
  expect(posts(f).map(call => call.path)).toEqual(['/engine/start']);

  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: 'UI 재시작' }));
  expect(posts(f).map(call => call.path)).toEqual(['/engine/start']);
  const conflictAlert = within(toasts()).getByRole('alert');
  expect(conflictAlert.textContent).toContain('엔진 켜기 진행 중에는 UI 재시작 동작을 실행할 수 없습니다.');
  await user.click(within(conflictAlert).getByRole('button', { name: '알림 닫기' }));
  expect(within(toasts()).queryByRole('alert')).toBeNull();

  await act(async () => startReply.resolve(new Response('{}')));
  act(() => f.store.rows({ source: 'A', engine: { state: 'running' } }));

  // Failed UI restart shows a dismissible error toast and does not duplicate requests.
  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: 'UI 재시작' }));
  await user.click(trigger());
  expect(screen.getByRole('menuitem', { name: 'UI 재시작' }).getAttribute('aria-disabled')).toBe('true');
  await user.keyboard('{Escape}');
  await act(async () => restartReply.resolve(new Response(JSON.stringify({ error: 'restart refused' }), { status: 500 })));
  expect(posts(f).map(call => call.path)).toEqual(['/engine/start', '/ui/restart']);
  const restartAlert = within(toasts()).getByRole('alert');
  expect(restartAlert.textContent).toContain('restart refused');
  await user.click(within(restartAlert).getByRole('button', { name: '알림 닫기' }));
  expect(within(toasts()).queryByRole('alert')).toBeNull();
});

it('shows unavailable status instead of on/off menu items when engine state cannot be read', async () => {
  const user = userEvent.setup(), f = fixture();
  act(() => f.store.rows({ source: 'A', engine: { state: undefined, error: 'unreadable', rebuild: { stage: 'ready', head: 'abc' } } }));
  const trigger = screen.getByRole('button', { name: '엔진 상태 · 상태 확인 불가' });
  expect(trigger.textContent).toContain('상태 확인 불가');
  await user.click(trigger);
  const popover = screen.getByRole('menu', { name: '엔진 제어' }).closest('.header-engine-popover') as HTMLElement;
  expect(within(popover).getByText('상태 확인 불가')).toBeTruthy();
  expect(screen.queryByRole('menuitem', { name: /엔진 켜기|엔진 끄기/ })).toBeNull();
  expect(screen.getByRole('menuitem', { name: 'UI 재시작' })).toBeTruthy();
  await user.keyboard('{Escape}');

  act(() => f.store.rows({ source: 'A', engine: { state: 'running', error: '' } }));
  await user.click(screen.getByRole('button', { name: '엔진 상태 · 엔진 실행 중' }));
  expect(screen.getByRole('menuitem', { name: '엔진 끄기' })).toBeTruthy();
});

it('keeps conflict and unrelated engine action toasts when another action finishes, closing only its own key', async () => {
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
  act(() => f.store.rows({ source: 'A', engine: { state: 'stopped' } }));
  const trigger = () => screen.getByRole('button', { name: /^엔진 상태/ });
  const alerts = () => within(screen.getByRole('region', { name: '알림' })).queryAllByRole('alert');

  // Completing engine-start must NOT auto-close the engine-conflict toast.
  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: /엔진 켜기/ }));
  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: 'UI 재시작' }));
  expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('엔진 켜기 진행 중에는 UI 재시작 동작을 실행할 수 없습니다.')]);
  await act(async () => initialStart.resolve(new Response('{}')));
  act(() => f.store.rows({ source: 'A', engine: { state: 'running' } }));
  expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('엔진 켜기 진행 중에는 UI 재시작 동작을 실행할 수 없습니다.')]);
  await user.click(within(alerts()[0]).getByRole('button', { name: '알림 닫기' }));
  expect(alerts()).toHaveLength(0);

  // Failed UI restart toast stays across an unrelated engine-stop completion and closes only when UI restart succeeds.
  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: 'UI 재시작' }));
  await waitFor(() => expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('restart failed')]));
  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: '엔진 끄기' }));
  await user.click(within(screen.getByRole('dialog', { name: '엔진 끄기' })).getByRole('button', { name: '엔진 끄기' }));
  act(() => f.store.rows({ source: 'A', engine: { state: 'stopped' } }));
  expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('restart failed')]);
  restartStatus = 200;
  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: 'UI 재시작' }));
  await waitFor(() => expect(alerts()).toHaveLength(0));

  // Failed engine-start toast stays across a UI restart success and closes only when engine-start reaches running.
  startStatus = 500;
  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: /엔진 켜기/ }));
  await waitFor(() => expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('start failed')]));
  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: 'UI 재시작' }));
  expect(alerts().map(node => node.textContent)).toEqual([expect.stringContaining('start failed')]);
  startStatus = 200;
  await user.click(trigger());
  await user.click(screen.getByRole('menuitem', { name: /엔진 켜기/ }));
  act(() => f.store.rows({ source: 'A', engine: { state: 'running' } }));
  await waitFor(() => expect(alerts()).toHaveLength(0));
});
