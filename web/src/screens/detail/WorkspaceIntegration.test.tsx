import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { readAddress } from '../../app/address';
import { Requests, deferred } from '../../data/test-helpers';
import { language } from '../board/test-helpers';
import boardRoute from '../board/route';
import decisionsRoute from '../decisions/route';
import historyRoute from '../history/route';
import workspaceRoute from '../workspace/route';
import { readFixture } from '../workspace/test-harness';
import workspaceLayoutStyles from '../workspace/layout.css?raw';
import workspaceStyles from '../workspace/workspace.css?raw';
import detailStyles from './detail.css?raw';
import { makeGoalDetail, makeTaskDetail } from './detail-test-fixture';
import { taskDetailHref } from './navigation';

const styles = [workspaceLayoutStyles, detailStyles, workspaceStyles].join('\n');
beforeEach(() => { language(); localStorage.clear(); window.innerWidth = 1440; });
function fixture(path = '/?project=A', width = 1440, options: { registry?: () => Promise<Response>; indexFailure?: boolean } = {}) {
  history.replaceState({}, '', path); window.innerWidth = width;
  const writes = new Requests(), logs = new Requests(), calls: { path: string; init: RequestInit }[] = [];
  const tasks = Object.fromEntries(['A', 'B'].flatMap(project => ['T-1', 'T-2', 'T-3'].map(id => [`${project}/G-1/${id}`,
    makeTaskDetail(project, 'G-1', id, { title: `${project} Task ${id}`, status: id === 'T-3' ? 'done' : 'ready' })])));
  tasks['A/G-1/T-1'] = { ...tasks['A/G-1/T-1'], after: ['T-2'], related: [tasks['A/G-1/T-2']] };
  const goals = Object.fromEntries(['A', 'B'].map(project => [`${project}/G-1`, makeGoalDetail(project, 'G-1', {
    title: `${project} Goal`, tasks: Object.values(tasks).filter(task => task.project === project),
  })]));
  const chats = ['A', 'B'].map(project => ({ id: 8, project, title: `${project} conversation`, goal: 'G-1' }));
  const listReply = (url: URL, project: string): Response | null => {
    if (url.pathname === '/api/project-done') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }], view: url.searchParams.get('view') === 'tasks' ? 'tasks' : 'goals', rows: [], groups: [], total: 0, page: 1, goal_options: [] });
    if (url.pathname === '/api/decisions') return Response.json({ project, rows: [], total: 0, page: 1, goal_options: [] });
    if (url.pathname.startsWith('/api/decision/')) return Response.json({ error: 'not found' }, { status: 404 });
    if (url.pathname.startsWith('/api/goal/')) return Response.json(goals[`${project}/${url.pathname.slice('/api/goal/'.length)}`]);
    if (url.pathname.startsWith('/api/task/')) {
      const task = tasks[`${project}/${url.pathname.slice('/api/task/'.length)}`];
      return task ? Response.json(task) : Response.json({ error: 'not found' }, { status: 404 });
    }
    return null;
  };
  const f = readFixture(async (path, init) => {
    calls.push({ path, init });
    if (init.method === 'POST') return writes.fetch(path, init);
    const url = new URL(path, 'http://fixture'), project = url.searchParams.get('project') ?? 'A';
    if (url.pathname === '/api/projects' && options.registry) return options.registry();
    if (url.pathname === '/api/design' && options.indexFailure) return Response.json({ error: 'index unavailable' }, { status: 500 });
    if (url.pathname === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] });
    if (url.pathname === '/api/settings') return Response.json({ roles: {}, models: {} });
    if (url.pathname === '/api/design') return Response.json({ chats, projects: [{ id: 'A' }, { id: 'B' }] });
    if (url.pathname.startsWith('/api/design/')) return Response.json({ chat: chats.find(chat => chat.project === project), turns: [], drafts: [] });
    if (url.pathname.startsWith('/api/log/')) return logs.fetch(path, init);
    const reply = listReply(url, project);
    if (reply) return reply;
    throw new Error(`unexpected read: ${init.method} ${path}`);
  });
  for (const project of ['A', 'B']) f.seed(project, {
    project: { id: project, name: project === 'A' ? 'Alpha' : 'Beta', prefix: project },
    goals: [goals[`${project}/G-1`]], tasks: Object.values(tasks).filter(task => task.project === project && task.status !== 'done'),
    execution: { available: true, generation: 1 },
  });
  render(<f.Wrapper><style>{styles}</style><RoutedApp routes={[workspaceRoute, boardRoute, historyRoute, decisionsRoute]} /></f.Wrapper>);
  act(() => window.dispatchEvent(new Event('resize')));
  return { ...f, tasks, goals, calls, logs, writes, user: userEvent.setup() };
}
const progress = () => screen.getByRole('region', { name: 'Goal 진행' });
const detail = () => screen.getByRole('region', { name: 'Task 상세' });
const shellHeader = () => {
  const node = document.querySelector<HTMLElement>('header.shell-header');
  if (!node) throw new Error('Missing shell header bar');
  return node;
};
async function visit(path: string) {
  await act(async () => { history.pushState({}, '', path); window.dispatchEvent(new PopStateEvent('popstate')); });
}
async function close(user: ReturnType<typeof userEvent.setup>) {
  await user.click(within(detail()).getByRole('button', { name: /^(닫기|뒤로)$/ }));
}
async function progressDraft(user: ReturnType<typeof userEvent.setup>, project: string, value: string) {
  const root = progress(), toggle = await within(root).findByRole('button', { name: `${project} Task T-1` });
  await user.click(toggle);
  const summary = within(root).getAllByText('지시 보내기', { selector: 'summary' }).find(node => !node.closest('[hidden]'))!;
  await user.click(summary);
  const input = within(root).getByRole('textbox', { name: '답변 · 지시' }) as HTMLTextAreaElement;
  await user.type(input, value); input.setSelectionRange(2, 5);
  const scroll = root.closest<HTMLElement>('.workspace-detail-progress')!;
  scroll.scrollTop = project === 'A' ? 123 : 234;
  return { root, toggle, summary, input, scroll };
}
async function detailDraft(user: ReturnType<typeof userEvent.setup>, value: string) {
  const root = detail(), toggle = within(root).getByRole('button', { name: '답변 · 지시' });
  if (toggle.getAttribute('aria-expanded') !== 'true') await user.click(toggle);
  const input = within(root).getByRole('textbox', { name: '답변 · 지시' }) as HTMLTextAreaElement;
  await user.type(input, value); input.setSelectionRange(1, 4);
  await user.click(within(root).getByRole('tab', { name: '개요' }));
  const summary = within(root).getByText('완료 조건 · 변경 허용 경로 · spec 원문', { selector: 'summary' });
  await user.click(summary);
  const scroll = within(root).getByRole('tabpanel', { name: '개요' }); scroll.scrollTop = 89;
  return { root, input, summary, scroll };
}

it('opens root progress Task detail and returns through its visible close to the same Goal DOM, draft, expansion, scroll and exact opener', async () => {
  const f = fixture(), { user } = f; await screen.findByRole('heading', { name: 'A Goal' });
  const saved = await progressDraft(user, 'A', 'A progress draft');
  const opener = within(saved.root).getByRole('link', { name: 'T-1' });
  expect(within(saved.root).getByRole('link', { name: '로그 전체' }).getAttribute('href')).toBe(opener.getAttribute('href'));
  await waitFor(() => expect(f.logs.calls).toHaveLength(1));
  await user.click(opener); await screen.findByRole('heading', { name: 'A Task T-1' });
  expect(screen.queryByRole('region', { name: 'Goal 진행' })).toBeNull(); expect(saved.root.isConnected).toBe(true);
  expect(f.logs.calls[0].init.signal?.aborted).toBe(true);
  expect(saved.root.closest('[hidden][inert]')).not.toBeNull();
  await close(user); expect(location.pathname).toBe('/goal/G-1');
  expect(progress()).toBe(saved.root); expect(within(progress()).getByRole('textbox', { name: '답변 · 지시' })).toBe(saved.input);
  expect(saved.toggle.getAttribute('aria-expanded')).toBe('true'); expect((saved.summary.parentElement as HTMLDetailsElement).open).toBe(true);
  expect(saved.input.value).toBe('A progress draft'); expect([saved.input.selectionStart, saved.input.selectionEnd]).toEqual([2, 5]);
  expect(saved.scroll.scrollTop).toBe(123); expect(document.activeElement).toBe(opener);
  // The Goal room chat has no heading of its own; its menu in the header bar marks it loaded.
  await visit('/design/8?project=A'); await within(shellHeader()).findByRole('button', { name: '대화 메뉴' });
  expect(progress()).toBe(saved.root);
  await visit('/goal/G-1?project=A'); expect(progress()).toBe(saved.root);
});

it('isolates equal ids by actual source and restores both progress and detail drafts, disclosure and reading positions on a real return to A', async () => {
  const { user } = fixture('/?project='); await screen.findByRole('heading', { name: 'A Goal' });
  const a = await progressDraft(user, 'A', 'A progress');
  await user.click(within(a.root).getByRole('link', { name: 'T-1' })); await screen.findByRole('heading', { name: 'A Task T-1' });
  const ad = await detailDraft(user, 'A detail draft');
  await visit('/task/G-1/T-1?project=&source=B'); await screen.findByRole('heading', { name: 'B Task T-1' });
  const bd = await detailDraft(user, 'B detail draft'); expect(bd.input).not.toBe(ad.input);
  await close(user); await screen.findByRole('heading', { name: 'B Goal' });
  const b = await progressDraft(user, 'B', 'B progress'); expect(b.root).not.toBe(a.root);
  const list = screen.getByRole('region', { name: 'Goal 목록' });
  await user.click(within(list).getByRole('link', { name: /A Goal/ }));
  expect(progress()).toBe(a.root); expect(a.input.value).toBe('A progress'); expect(a.scroll.scrollTop).toBe(123);
  expect(a.toggle.getAttribute('aria-expanded')).toBe('true'); expect((a.summary.parentElement as HTMLDetailsElement).open).toBe(true);
  await user.click(within(a.root).getByRole('link', { name: 'T-1' }));
  expect(detail()).toBe(ad.root); expect(within(detail()).getByRole('textbox', { name: '답변 · 지시' })).toBe(ad.input);
  expect(ad.input.value).toBe('A detail draft'); expect([ad.input.selectionStart, ad.input.selectionEnd]).toEqual([1, 4]);
  expect((ad.summary.parentElement as HTMLDetailsElement).open).toBe(true); expect(ad.scroll.scrollTop).toBe(89);
  await close(user); await user.click(within(screen.getByRole('region', { name: 'Goal 목록' })).getByRole('link', { name: /B Goal/ }));
  expect(progress()).toBe(b.root); expect(b.input.value).toBe('B progress'); expect(b.scroll.scrollTop).toBe(234);
  await user.click(within(b.root).getByRole('link', { name: 'T-1' }));
  expect(detail()).toBe(bd.root); expect(bd.input.value).toBe('B detail draft'); expect(bd.scroll.scrollTop).toBe(89);
});

it.each([
  ['?project=B', 'A'], ['?project=B&source=', 'A'], ['?project=A&source=B', 'B'],
])('resolves direct completed Task %s outside the live list and closes to its actual Goal %s', async (query, project) => {
  const { user, calls } = fixture(`/task/G-1/T-3${query}`);
  await screen.findByRole('heading', { name: `${project} Task T-3` });
  expect(calls.some(call => call.path === `/api/task/G-1/T-3?project=${project}`)).toBe(true);
  expect(calls.some(call => call.path === `/api/goal/G-1?project=${project}`)).toBe(true);
  await close(user); expect(location.pathname).toBe('/goal/G-1');
  expect(progress()).toBeTruthy();
  expect(within(shellHeader()).getByRole('heading', { name: `${project} Goal`, level: 1 })).toBeTruthy();
  expect(new URLSearchParams(location.search).get('project')).toBe(new URLSearchParams(query).get('project'));
});

it('resolves an explicit linked chat before its source registry arrives without creating a second detail reader', async () => {
  const registry = deferred<Response>(), f = fixture('/design/8?project=A&source=B', 900, { registry: () => registry.promise });
  await within(shellHeader()).findByRole('button', { name: '대화 메뉴' });
  await f.user.click(screen.getByRole('tab', { name: '진행' }));
  const root = progress();
  await within(shellHeader()).findByRole('heading', { name: 'B Goal', level: 1 });
  expect(progress()).toBe(root);
  await act(async () => registry.resolve(Response.json({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] })));
  expect(progress()).toBe(root);
  expect(f.calls.filter(call => call.path.startsWith('/api/design/8')).map(call => [call.init.method ?? 'GET', call.path]))
    .toEqual([['GET', '/api/design/8?project=B']]);
  await f.user.click(within(root).getByRole('link', { name: 'T-1' })); await screen.findByRole('heading', { name: 'B Task T-1' });
  await close(f.user); expect(progress()).toBe(root); expect(location.pathname).toBe('/goal/G-1');
});
it('still reads an explicit chat when the initial index fails instead of treating an unresolved parent as absence', async () => {
  const f = fixture('/design/8?project=A&source=B', 900, { indexFailure: true });
  await screen.findByRole('heading', { name: /B conversation/ });
  expect(f.calls.filter(call => call.path.startsWith('/api/design/8')).map(call => call.path)).toEqual(['/api/design/8?project=B']);
  expect(location.pathname).toBe('/design/8'); expect(new URLSearchParams(location.search).get('source')).toBe('B');
});

it.each(['done', 'decisions'])('closes explicit %s return context without losing its list query', async from => {
  const { user } = fixture(`/task/G-1/T-1?project=A&source=B&from=${from}&view=tasks&q=needle&page=3&run=12&decision=5&raw=1`);
  await screen.findByRole('heading', { name: 'B Task T-1' }); await close(user);
  expect(location.pathname).toBe(`/${from}`);
  const params = new URLSearchParams(location.search);
  expect(params.get('project')).toBe('A'); expect(params.get('q')).toBe('needle'); expect(params.get('page')).toBe('3');
  for (const key of ['source', 'from', 'run', 'decision', 'tab', 'raw']) expect(params.has(key)).toBe(false);
  if (from === 'done') expect(params.get('view')).toBe('tasks');
});

it('uses actual Task links to create history, preserving detail/progress state through browser back and forward', async () => {
  const { user } = fixture(); await screen.findByRole('heading', { name: 'A Goal' });
  const root = progress(), opener = within(root).getByRole('link', { name: 'T-1' });
  await user.click(opener); await screen.findByRole('heading', { name: 'A Task T-1' });
  const saved = await detailDraft(user, 'History draft');
  await act(async () => history.back()); await screen.findByRole('region', { name: 'Goal 진행' });
  expect(progress()).toBe(root); expect(document.activeElement).toBe(opener);
  await act(async () => history.forward()); await screen.findByRole('region', { name: 'Task 상세' });
  expect(detail()).toBe(saved.root); expect(saved.input.value).toBe('History draft'); expect(saved.scroll.scrollTop).toBe(89);
  await close(user); expect(location.pathname).toBe('/goal/G-1');
});

it('uses the actual phone list and display state without activating covered progress log demand', async () => {
  const f = fixture('/?project=A', 390), { user } = f;
  const list = await screen.findByRole('region', { name: 'Goal 목록' });
  expect(screen.queryByRole('region', { name: 'Goal 진행' })).toBeNull();
  expect(f.calls.some(call => call.path.startsWith('/api/goal/'))).toBe(false);
  await user.click(await within(list).findByRole('link', { name: /A Goal/ }));
  const saved = await progressDraft(user, 'A', 'Phone draft');
  await user.click(within(progress()).getByRole('link', { name: 'T-1' }));
  await screen.findByRole('heading', { name: 'A Task T-1' });
  expect(screen.getAllByRole('button', { name: '뒤로' })).toHaveLength(1);
  expect(screen.queryByRole('tab', { name: '대화' })).toBeNull();
  expect(f.logs.calls[0].init.signal?.aborted).toBe(true);
  await close(user); expect(progress()).toBe(saved.root);
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  expect(screen.getByRole('region', { name: 'Goal 목록' })).toBe(list);
  expect(screen.queryByRole('region', { name: 'Goal 진행' })).toBeNull();
  expect(f.logs.calls.at(-1)?.init.signal?.aborted).toBe(true);
  await user.click(within(list).getByRole('link', { name: /A Goal/ }));
  expect(progress()).toBe(saved.root); expect(saved.input.value).toBe('Phone draft'); expect(saved.scroll.scrollTop).toBe(123);
});

it.each(['run=12&decision=5&tab=goal&raw=1', 'decision=5&tab=goal'])('honors entry %s and cleans local query on actual related/Goal Task navigation', async query => {
  const { user } = fixture(`/task/G-1/T-1?project=A&source=A&from=tasks&view=goals&q=needle&page=2&${query}`);
  await screen.findByRole('heading', { name: 'A Task T-1' });
  expect(within(detail()).getByRole('tab', { name: query.startsWith('run') ? '로그' : '결정' }).getAttribute('aria-selected')).toBe('true');
  await user.click(within(detail()).getByRole('tab', { name: '개요' }));
  const selected = new URLSearchParams(location.search);
  expect(selected.get('tab')).toBe('task');
  expect(selected.has('run')).toBe(false); expect(selected.has('decision')).toBe(false);
  expect(selected.has('raw')).toBe(false);
  await user.click(within(detail()).getByRole('button', { name: /T-2.*A Task T-2/ }));
  await screen.findByRole('heading', { name: 'A Task T-2' });
  const params = new URLSearchParams(location.search);
  expect([...params]).toEqual([['project', 'A'], ['source', 'A'], ['from', 'tasks'], ['view', 'goals'], ['q', 'needle'], ['page', '2']]);
  await user.click(within(detail()).getByRole('tab', { name: /^Goal$/ }));
  await user.click(await within(detail()).findByRole('button', { name: /T-1.*A Task T-1/ }));
  expect(location.pathname).toBe('/task/G-1/T-1'); expect(new URLSearchParams(location.search).get('from')).toBe('tasks');
  await close(user); expect(location.pathname).toBe('/tasks'); expect(new URLSearchParams(location.search).get('q')).toBe('needle');
});

it.each(['workspace', 'tasks', 'done', 'decisions', ''])('has one final query boundary for %s task navigation', from => {
  const query = new URLSearchParams({ project: 'A', source: 'B', q: 'needle', page: '3', run: '12', decision: '5', tab: 'goal', raw: '1' });
  if (from) query.set('from', from);
  const address = readAddress(new URL(`/task/G-1/T-1?${query}`, 'http://localhost'));
  const next = new URL(taskDetailHref({ project: 'A', goal: 'G-2', id: 'T-2' }, address), 'http://localhost');
  expect(next.pathname).toBe('/task/G-2/T-2');
  for (const key of ['run', 'decision', 'tab', 'raw']) expect(next.searchParams.has(key)).toBe(false);
  expect(next.searchParams.get('from')).toBe(from || null); expect(next.searchParams.get('source')).toBe('A');
  expect(next.searchParams.get('project')).toBe('A'); expect(next.searchParams.get('q')).toBe('needle'); expect(next.searchParams.get('page')).toBe('3');
});

it('keeps display separate from document demand, preserves header focus through SSE and uses real progress/chat arrow navigation', async () => {
  const f = fixture('/goal/G-1?project=A', 900), { user } = f;
  await screen.findByRole('heading', { name: 'A Goal' }); const saved = await progressDraft(user, 'A', 'Visible draft');
  await waitFor(() => expect(f.logs.calls).toHaveLength(1));
  await act(async () => f.logs.calls[0].reply([{ run: 12, events: [{ seq: 1, kind: 'text', text: 'Before' }] }]));
  act(() => f.store.log({ project: 'A', goal: 'G-1', task: 'T-1', after: 2, runs: [{ run: 12, events: [{ seq: 2, kind: 'text', text: 'After' }] }] }));
  expect(within(progress()).getByText(/After/, { selector: 'summary' })).toBeTruthy();
  const chatTab = screen.getByRole('tab', { name: '대화' });
  screen.getByRole('tab', { name: '진행' }).focus(); await user.keyboard('{ArrowRight}');
  expect(document.activeElement).toBe(chatTab); expect(screen.queryByRole('region', { name: 'Goal 진행' })).toBeNull();
  expect(screen.getByRole('tabpanel', { name: '대화' })).toBeTruthy();
  await user.keyboard('{ArrowLeft}'); expect(progress()).toBe(saved.root);
  await user.click(within(progress()).getByRole('link', { name: 'T-1' })); await screen.findByRole('heading', { name: 'A Task T-1' });
  const root = detail(), header = within(shellHeader()).getByRole('button', { name: 'Goal 메뉴' }); header.focus();
  const count = f.calls.length;
  act(() => f.store.setVisible(false)); expect(detail()).toBe(root); expect(document.activeElement).toBe(header);
  act(() => {
    f.store.rows({ source: 'A', tasks: [{ ...f.tasks['A/G-1/T-1'], title: 'Updated Task' }] });
    f.store.tables({ project: 'A', tables: ['tasks'] });
  });
  expect(f.calls).toHaveLength(count); expect(document.activeElement).toBe(header);
  act(() => f.store.setVisible(true)); await screen.findByRole('heading', { name: 'Updated Task' });
  expect(detail()).toBe(root); expect(document.activeElement).toBe(header);
  await close(user); expect(progress()).toBe(saved.root); expect(saved.input.value).toBe('Visible draft');
});
