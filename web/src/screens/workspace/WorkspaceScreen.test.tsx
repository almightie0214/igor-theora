import { act, render, screen, waitFor, within } from '@testing-library/react';
import { CurrentProjectContext } from '../../app/navigation';
import { ApiClient, ConsoleDataProvider, ConsoleEvents, ConsoleStore } from '../../data';
import { Requests, Stream, VisibilityState } from '../../data/test-helpers';
import { HeaderServices } from '../../header/HeaderServices';
import { Shell } from '../../shell/Shell';
import { ExecutionProvider } from '../detail/ExecutionControls';
import { WorkspaceScreen } from './WorkspaceScreen';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { head, screenFixture, task } from './screen-fixture';

beforeEach(() => { localStorage.clear(); history.replaceState({}, '', '/?project=A'); window.innerWidth = 1440; });
const progress = () => screen.getByRole('region', { name: 'Goal 진행' });

it.each(['?source=B', '?project=A&source=B', '?project=B&source=A'])('keeps explicit source apart from the list filter in the real workspace: %s', async query => {
  history.replaceState({}, '', `/design/8${query}`);
  const f = screenFixture(); f.mount();
  const project = query.endsWith('source=A') ? 'A' : 'B';
  // The Goal room chat has no heading of its own; its detail read marks it loaded.
  await waitFor(() => expect(f.calls.some(call => call.path === `/api/design/8?project=${project}`)).toBe(true));
  await waitFor(() => expect(within(progress()).getByRole('heading', { name: `${project} g` })).toBeTruthy());
  expect(f.calls.filter(call => call.path.startsWith('/api/design/')).map(call => call.path)).toEqual([`/api/design/8?project=${project}`]);
  expect(f.calls.filter(call => call.path.startsWith('/api/goal/')).map(call => call.path)).toEqual([`/api/goal/g?project=${project}`]);
  expect(location.search).toBe(query);
  const list = screen.getByRole('region', { name: 'Goal 목록' });
  if (query.includes('project=A')) expect(within(list).queryByRole('link', { name: /B g/ })).toBeNull();
  expect(f.writes.calls).toHaveLength(0);
});

it.each(['/goal/g', '/design/8'])('waits for the startup source before any detail demand on %s', async path => {
  history.replaceState({}, '', path); const f = screenFixture();
  const view = (project: string) => <CurrentProjectContext value={project}><WorkspaceScreen /></CurrentProjectContext>;
  const mounted = render(view(''), { wrapper: f.SummaryWrapper });
  await waitFor(() => expect(f.calls.some(call => call.path === '/api/design')).toBe(true));
  expect(f.calls.filter(call => call.path.startsWith('/api/goal/') || call.path.startsWith('/api/design/'))).toHaveLength(0);
  mounted.rerender(view('A'));
  await screen.findByRole('button', { name: 'A g t' });
  expect(f.calls.filter(call => call.path.startsWith('/api/goal/')).map(call => call.path)).toEqual(['/api/goal/g?project=A']);
  await waitFor(() => expect(f.calls.filter(call => call.path.startsWith('/api/design/')).map(call => call.path)).toEqual(['/api/design/8?project=A']));
});

it('defaults to the first displayed Goal, preserves selection through rows and restores the last Goal', async () => {
  const f = screenFixture();
  f.seed('A', { goals: [head(), head('h')], tasks: [task(), { ...task('v', 'h'), human_questions: [{ seq: 9, summary: 'Question', instruction: '', reason: '', run: 1, at: '' }] }] });
  f.mount(); await screen.findByRole('heading', { name: 'A h' });
  expect(f.calls.some(call => call.path.startsWith('/api/goal/g'))).toBe(false);
  const listOpener = within(screen.getByRole('region', { name: 'Goal 목록' })).getByRole('link', { name: /A h/ });
  listOpener.focus();
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task('v', 'h'), human_questions: [] }] }));
  const movedOpener = within(screen.getByRole('region', { name: 'Goal 목록' })).getByRole('link', { name: /A h/ });
  expect(document.activeElement).toBe(movedOpener);
  expect(within(progress()).getByRole('heading', { name: 'A h' })).toBeTruthy();
  const list = screen.getByRole('region', { name: 'Goal 목록' });
  await userEvent.setup().click(within(list).getByRole('link', { name: /A g/ }));
  await screen.findByRole('heading', { name: 'A g' });
  act(() => { history.pushState({}, '', '/?project=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
  expect(within(progress()).getByRole('heading', { name: 'A g' })).toBeTruthy();
});

it('keeps only one log demand, cancels the old Goal and hidden reads, and preserves rows-era draft, focus and scroll', async () => {
  const f = screenFixture(); f.mount(); const user = userEvent.setup();
  const first = await screen.findByRole('button', { name: 'A g t' });
  await user.click(first); expect(f.logs.calls).toHaveLength(1);
  await user.click(screen.getByRole('button', { name: 'A g u' }));
  expect(f.logs.calls[0].init.signal?.aborted).toBe(true); expect(f.logs.calls).toHaveLength(2);
  expect(first.getAttribute('aria-expanded')).toBe('false');
  const recent = screen.getByRole('region', { name: '최근 로그' });
  recent.scrollTop = 70; progress().scrollTop = 110;
  await user.click(within(recent.parentElement!).getByText('지시 보내기', { selector: 'summary' }));
  const input = screen.getByRole('textbox', { name: '답변 · 지시' }) as HTMLTextAreaElement;
  await user.type(input, 'Keep this'); input.setSelectionRange(2, 5);
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task('u'), title: 'Updated Task', stage: 'review' }] }));
  expect(screen.getByRole('textbox', { name: '답변 · 지시' })).toBe(input);
  expect(input.value).toBe('Keep this'); expect(document.activeElement).toBe(input);
  expect([input.selectionStart, input.selectionEnd]).toEqual([2, 5]);
  expect(recent.scrollTop).toBe(70); expect(progress().scrollTop).toBe(110); expect(f.logs.calls).toHaveLength(2);
  await user.click(within(screen.getByRole('region', { name: 'Goal 목록' })).getByRole('link', { name: /A h/ }));
  await screen.findByRole('button', { name: 'A h v' });
  expect(f.logs.calls[1].init.signal?.aborted).toBe(true);
  expect(screen.queryByRole('region', { name: '최근 로그' })).toBeNull();
  await user.click(screen.getByRole('button', { name: 'A h v' }));
  expect(f.logs.calls).toHaveLength(3); expect(f.logs.calls[2].path).toContain('/api/log/h/v');
  act(() => { window.innerWidth = 900; window.dispatchEvent(new Event('resize')); });
  await user.click(screen.getByRole('tab', { name: '대화' }));
  expect(f.logs.calls[2].init.signal?.aborted).toBe(true);
  await user.click(screen.getByRole('tab', { name: '진행' }));
  expect(screen.getByRole('button', { name: 'A h v' }).getAttribute('aria-expanded')).toBe('true');
  expect(f.logs.calls).toHaveLength(4);
  act(() => f.store.setVisible(false)); expect(f.logs.calls[3].init.signal?.aborted).toBe(true);
});

it('replaces an answered question with receipt even when real rows remove human_questions before the linked turn refresh', async () => {
  const f = screenFixture(), question = { seq: 6, summary: 'Choose destination', instruction: 'Keep project', reason: '', run: 1, at: '' };
  f.tasks['A/g'] = [{ ...task(), human_questions: [question] }];
  f.seed('A', { goals: [head()], tasks: f.tasks['A/g'] }); f.mount();
  const card = await screen.findByRole('region', { name: '질문 #6' });
  expect(card.textContent).toContain('Choose destination');
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task(), human_questions: [], pending_inputs: [{ id: 59, kind: 'human_answer', question: 6, at: '' }] }] }));
  expect(screen.getByRole('region', { name: '질문 #6' })).toBe(card);
  expect(card.textContent).toContain('입력 59로 접수'); expect(card.textContent).toContain('Choose destination');
  expect(within(card).queryByRole('button')).toBeNull();
  // Task input delivery can precede the next connected-turn read.
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task(), human_questions: [], pending_inputs: [] }] }));
  expect(screen.getByRole('region', { name: '질문 #6' })).toBe(card);
  expect(card.textContent).toContain('입력 59로 접수');
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task(), human_questions: [question], pending_inputs: [] }] }));
  expect(within(card).queryByRole('button')).toBeNull();
  expect(card.textContent).toContain('입력 59로 접수');
  f.details.A.turns = [{ id: 3, task_question_seq: 6, task_answer_input: 59, answer: 'Choose destination' }];
  act(() => f.store.tables({ project: 'A', tables: ['task_inputs'] }));
  await waitFor(() => expect(f.calls.filter(call => call.path.startsWith('/api/design/8'))).toHaveLength(2));
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task(), human_questions: [], pending_inputs: [] }] }));
  await waitFor(() => expect(screen.getByRole('region', { name: '질문 #6' }).textContent).toContain('입력 59로 접수'));
});

it('shows two waiting questions as one card with 1/2 paging instead of stacking them', async () => {
  const f = screenFixture(), user = userEvent.setup();
  const question = (seq: number, summary: string) => ({ seq, summary, instruction: '', reason: '', run: 1, at: '' });
  f.tasks['A/g'] = [{ ...task(), human_questions: [question(6, 'First question'), question(7, 'Second question')] }];
  f.seed('A', { goals: [head()], tasks: f.tasks['A/g'] }); f.mount();
  const first = await screen.findByRole('region', { name: '질문 #6' });
  expect(screen.queryByRole('region', { name: '질문 #7' })).toBeNull();
  expect(first.textContent).toContain('1/2');
  const prev = within(first).getByRole('button', { name: '이전' });
  expect(prev.hasAttribute('disabled') || prev.getAttribute('aria-disabled') === 'true').toBe(true);
  await user.click(within(first).getByRole('button', { name: '다음' }));
  const second = screen.getByRole('region', { name: '질문 #7' });
  expect(second.textContent).toContain('2/2'); expect(second.textContent).toContain('Second question');
  expect(screen.queryByRole('region', { name: '질문 #6' })).toBeNull();
  // 첫 질문이 접수되어도 고른 쪽(둘째)은 그대로다.
  act(() => f.store.rows({ source: 'A', tasks: [{ ...task(), human_questions: [question(7, 'Second question')], pending_inputs: [{ id: 59, kind: 'human_answer', question: 6, at: '' }] }] }));
  expect(screen.getByRole('region', { name: '질문 #7' }).textContent).toContain('2/2');
});

it('uses the real phone list, tabs and Back with keyboard focus; widening keeps the current selection', async () => {
  window.innerWidth = 390; const f = screenFixture(); f.mount(); const user = userEvent.setup();
  await screen.findByRole('link', { name: /A g/ });
  expect(screen.queryByRole('region', { name: 'Goal 진행' })).toBeNull();
  const opener = screen.getByRole('link', { name: /A g/ }); opener.focus(); await user.keyboard('{Enter}');
  const area = screen.getByRole('region', { name: '진행' }); expect(document.activeElement).toBe(area);
  const chat = screen.getByRole('tab', { name: '대화' });
  await user.click(chat); expect(screen.getByRole('tabpanel', { name: '대화' })).toBeTruthy();
  await user.keyboard('{ArrowLeft}'); expect(screen.getByRole('tab', { name: '진행' }).getAttribute('aria-selected')).toBe('true');
  await user.click(screen.getByRole('button', { name: '뒤로' })); expect(document.activeElement).toBe(opener);
  await user.click(opener);
  act(() => { window.innerWidth = 1440; window.dispatchEvent(new Event('resize')); });
  expect(screen.queryByRole('tablist')).toBeNull();
  expect(screen.getByRole('region', { name: 'Goal 목록' })).toBeTruthy();
  expect(screen.getByRole('region', { name: 'Goal 진행' })).toBeTruthy();
  expect(screen.getByRole('region', { name: 'Goal 대화' })).toBeTruthy();
});

it('shows arrived rows with loading while other sources are pending, warns on SSE error until recovery, and shows empty only when all sources reply empty', async () => {
  history.replaceState({}, '', '/');
  const requests = new Requests(), visibility = new VisibilityState(), streams: Stream[] = [];
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
  const stop = events.start();
  const mounted = render(<ConsoleDataProvider store={store} events={events}><HeaderServices>
    <ExecutionProvider><Shell><WorkspaceScreen /></Shell></ExecutionProvider>
  </HeaderServices></ConsoleDataProvider>);
  const list = () => within(screen.getByRole('region', { name: 'Goal 목록' }));

  // Before any reply: loading status only, no warning and no empty message.
  expect(list().getByText('불러오는 중').closest('[role="status"]')).toBeTruthy();
  expect(list().queryByText('최근 활동 미확인')).toBeNull();
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().queryByText('Goal이 없습니다.')).toBeNull();

  // Primary /events error before first base counts as current source failure.
  act(() => streams[0].dispatchEvent(new Event('error')));
  expect(list().getByText(/일부 자료 미확인/)).toBeTruthy();
  expect(list().queryByText('최근 활동 미확인')).toBeNull();
  expect(list().queryByText('Goal이 없습니다.')).toBeNull();

  // First base arrives for A with a Goal row while /api/projects and /api/design are still pending.
  act(() => streams[0].emit('base', { sources: [{ project: 'A', current: true, after: 1,
    snapshot: { project: { id: 'A', name: 'Alpha' }, goals: [head('g', 'A')], tasks: [], finished: { rev: 'empty', goals: 0 } } }] }));
  expect(list().getByRole('link', { name: /A g/ })).toBeTruthy();
  expect(list().getByText('불러오는 중').closest('[role="status"]')).toBeTruthy();
  expect(list().queryByText('최근 활동 미확인')).toBeNull();
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().queryByText('Goal이 없습니다.')).toBeNull();

  // Registry and chats reply for A and B, while foreign source B has not sent base yet.
  await act(async () => {
    requests.calls.find(call => call.path === '/api/projects')!.reply({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] });
  });
  await waitFor(() => expect(streams.map(stream => stream.path)).toEqual(['/events', '/events?project=B']));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: [] });
  });
  expect(list().getByRole('link', { name: /A g/ })).toBeTruthy();
  expect(list().getByText('불러오는 중').closest('[role="status"]')).toBeTruthy();
  expect(list().queryByText('최근 활동 미확인')).toBeNull();
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();

  // Foreign SSE error turns into warning; once B responds, warning and loading clear.
  act(() => streams[1].dispatchEvent(new Event('error')));
  expect(list().getByRole('link', { name: /A g/ })).toBeTruthy();
  expect(list().getByText(/일부 자료 미확인/)).toBeTruthy();
  expect(list().queryByText('불러오는 중')).toBeNull();
  expect(list().queryByText('최근 활동 미확인')).toBeNull();
  expect(list().queryByText('Goal이 없습니다.')).toBeNull();

  act(() => streams[1].emit('base', { sources: [{ project: 'B', after: 1,
    snapshot: { project: { id: 'B', name: 'Beta' }, goals: [], tasks: [], finished: { rev: 'empty', goals: 0 } } }] }));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: [] });
  });
  expect(list().getByRole('link', { name: /A g/ })).toBeTruthy();
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().queryByText('불러오는 중')).toBeNull();
  expect(list().queryByText('최근 활동 미확인')).toBeNull();
  expect(list().queryByText('Goal이 없습니다.')).toBeNull();

  // When all sources are empty and settled, only the empty message is shown.
  act(() => streams[0].emit('rows', { source: 'A', removed: { goals: [{ id: 'g' }] } }));
  expect(list().getByText('Goal이 없습니다.')).toBeTruthy();
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().queryByText('불러오는 중')).toBeNull();
  expect(list().queryByText('최근 활동 미확인')).toBeNull();

  mounted.unmount();
  stop();
});

it('keeps the failure warning without flashing loading while failed /api/design reads retry on SSE signals', async () => {
  history.replaceState({}, '', '/');
  const requests = new Requests(), visibility = new VisibilityState(), streams: Stream[] = [];
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
  const stop = events.start();
  const mounted = render(<ConsoleDataProvider store={store} events={events}><HeaderServices>
    <ExecutionProvider><Shell><WorkspaceScreen /></Shell></ExecutionProvider>
  </HeaderServices></ConsoleDataProvider>);
  const list = () => within(screen.getByRole('region', { name: 'Goal 목록' }));

  act(() => streams[0].emit('base', { sources: [{ project: 'A', current: true, after: 1,
    snapshot: { project: { id: 'A', name: 'Alpha' }, goals: [head('g', 'A')], tasks: [], finished: { rev: 'empty', goals: 0 } } }] }));
  await act(async () => {
    requests.calls.find(call => call.path === '/api/projects')!.reply({ projects: [{ id: 'A', name: 'Alpha' }] });
  });
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(1));

  // Initial /api/design failure shows warning; a subsequent SSE retry keeps warning without loading until reply.
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({ error: 'design offline' }, 500);
  });
  expect(list().getByRole('link', { name: /A g/ })).toBeTruthy();
  expect(list().getByText(/일부 자료 미확인/)).toBeTruthy();
  expect(list().getByText(/design offline/)).toBeTruthy();
  expect(list().queryByText('불러오는 중')).toBeNull();

  act(() => store.tables({ project: 'A', tables: ['events'] }));
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(2));
  expect(list().getByText(/일부 자료 미확인/)).toBeTruthy();
  expect(list().getByText(/design offline/)).toBeTruthy();
  expect(list().queryByText('불러오는 중')).toBeNull();

  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({ projects: [{ id: 'A' }], chats: [] });
  });
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().queryByText('불러오는 중')).toBeNull();

  // Refresh failure also keeps warning and avoids loading during subsequent SSE retry until recovery.
  act(() => store.tables({ project: 'A', tables: ['design_chats'] }));
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(3));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({ error: 'refresh down' }, 500);
  });
  expect(list().getByText(/일부 자료 미확인/)).toBeTruthy();
  expect(list().getByText(/refresh down/)).toBeTruthy();
  expect(list().queryByText('불러오는 중')).toBeNull();

  act(() => store.tables({ project: 'A', tables: ['runs'] }));
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(4));
  expect(list().getByRole('link', { name: /A g/ })).toBeTruthy();
  expect(list().getByText(/일부 자료 미확인/)).toBeTruthy();
  expect(list().getByText(/refresh down/)).toBeTruthy();
  expect(list().queryByText('불러오는 중')).toBeNull();

  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({ projects: [{ id: 'A' }], chats: [] });
  });
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().queryByText('불러오는 중')).toBeNull();

  mounted.unmount();
  stop();
});

it('clears loading and shows empty for an unregistered ?project= filter once first base arrives after /api/projects and /api/design', async () => {
  history.replaceState({}, '', '/?project=B');
  const requests = new Requests(), visibility = new VisibilityState(), streams: Stream[] = [];
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
  const stop = events.start();
  const mounted = render(<ConsoleDataProvider store={store} events={events}><HeaderServices>
    <ExecutionProvider><Shell><WorkspaceScreen /></Shell></ExecutionProvider>
  </HeaderServices></ConsoleDataProvider>);
  const list = () => within(screen.getByRole('region', { name: 'Goal 목록' }));

  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/projects')).toHaveLength(1));
  await act(async () => {
    requests.calls.find(call => call.path === '/api/projects')!.reply({ projects: [{ id: 'A', name: 'Alpha' }] });
  });
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(1));
  await act(async () => {
    requests.calls.find(call => call.path === '/api/design')!.reply({ projects: [{ id: 'A' }], chats: [] });
  });

  // Before first base establishes currentProject, loading remains active and empty is not claimed yet.
  expect(list().getByText('불러오는 중').closest('[role="status"]')).toBeTruthy();
  expect(list().queryByText('Goal이 없습니다.')).toBeNull();
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();

  // First base arrives for A: project=B is now known to have no matching source and settles to empty.
  act(() => streams[0].emit('base', { sources: [{ project: 'A', current: true, after: 1,
    snapshot: { project: { id: 'A', name: 'Alpha' }, goals: [], tasks: [], finished: { rev: 'empty', goals: 0 } } }] }));
  expect(list().queryByText('불러오는 중')).toBeNull();
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().getByText('Goal이 없습니다.')).toBeTruthy();

  mounted.unmount();
  stop();
});

it.each(['/', '/?project=A'])('shows only loading before first base when /api/projects replies first on %s and hides recent-unconfirmed on registry source error', async path => {
  history.replaceState({}, '', path);
  const requests = new Requests(), visibility = new VisibilityState(), streams: Stream[] = [];
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  const events = new ConsoleEvents(store, url => { const stream = new Stream(url); streams.push(stream); return stream; }, visibility);
  const stop = events.start();
  const mounted = render(<ConsoleDataProvider store={store} events={events}><HeaderServices>
    <ExecutionProvider><Shell><WorkspaceScreen /></Shell></ExecutionProvider>
  </HeaderServices></ConsoleDataProvider>);
  const list = () => within(screen.getByRole('region', { name: 'Goal 목록' }));

  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/projects')).toHaveLength(1));
  await act(async () => {
    requests.calls.find(call => call.path === '/api/projects')!.reply({ projects: [{ id: 'A', name: 'Alpha' }] });
  });
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(1));
  await act(async () => {
    requests.calls.find(call => call.path === '/api/design')!.reply({ projects: [{ id: 'A' }], chats: [] });
  });

  // /api/projects and /api/design replied before first base('A'): show only loading, never recent-unconfirmed.
  expect(list().getByText('불러오는 중').closest('[role="status"]')).toBeTruthy();
  expect(list().queryByText('최근 활동 미확인')).toBeNull();
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().queryByText('Goal이 없습니다.')).toBeNull();

  // First base arrives for A with 0 finished goals: settles to empty without recent-unconfirmed.
  act(() => streams[0].emit('base', { sources: [{ project: 'A', current: true, after: 1,
    snapshot: { project: { id: 'A', name: 'Alpha' }, goals: [], tasks: [], finished: { rev: 'empty', goals: 0 } } }] }));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({ projects: [{ id: 'A' }], chats: [] });
  });
  expect(list().queryByText('불러오는 중')).toBeNull();
  expect(list().queryByText('최근 활동 미확인')).toBeNull();
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().getByText('Goal이 없습니다.')).toBeTruthy();

  if (path === '/') {
    // A registry source error warns with '일부 자료 미확인' without duplicating '최근 활동 미확인'.
    act(() => store.tables({ project: 'A', tables: ['projects'] }));
    await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/projects')).toHaveLength(2));
    await act(async () => {
      requests.calls.filter(call => call.path === '/api/projects').at(-1)!.reply({
        projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta', error: 'source unreadable' }],
      });
    });
    expect(list().getByText(/일부 자료 미확인/)).toBeTruthy();
    expect(list().getByText(/Beta: source unreadable/)).toBeTruthy();
    expect(list().queryByText('최근 활동 미확인')).toBeNull();
    expect(list().queryByText('불러오는 중')).toBeNull();
  }

  mounted.unmount();
  stop();
});

it('shows project prefixes from /api/projects (HeaderServices) in Goal list and progress header, Task updated_at for done rows only, and T-n / prefix-n T-n dependency hints', async () => {
  history.replaceState({}, '', '/goal/g?project=A');
  const requests = new Requests(), visibility = new VisibilityState(), streams: Stream[] = [];
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
  const stop = events.start();
  const doneAt = '2026-01-02T03:04:05Z';
  const sameGoalDep = { ...task('t', 'g', 'A'), seq: 1, status: 'done' as const, updated_at: doneAt, execution: undefined };
  const runningRow = { ...task('u', 'g', 'A'), seq: 2, status: 'running' as const, stage: 'implement', updated_at: '2026-01-02T04:05:06Z' };
  const pendingSame = { ...task('v', 'g', 'A'), seq: 3, status: 'pending' as const, deps: ['t'], execution: undefined };
  const pendingOther = { ...task('w', 'g', 'A'), seq: 4, status: 'pending' as const, deps: ['h/dep'], execution: undefined };
  const otherTask = { ...task('dep', 'h', 'A'), seq: 7, goal_seq: 2, status: 'running' as const };
  const goalATasks = [sameGoalDep, runningRow, pendingSame, pendingOther];
  const mounted = render(<ConsoleDataProvider store={store} events={events}><HeaderServices>
    <ExecutionProvider><Shell><WorkspaceScreen /></Shell></ExecutionProvider>
  </HeaderServices></ConsoleDataProvider>);

  // Server SSE base snapshot.project never includes prefix; prefixes come from /api/projects.
  act(() => streams[0].emit('base', { sources: [{ project: 'A', current: true, after: 1, snapshot: {
    project: { id: 'A', name: 'Work' }, goals: [head('g', 'A'), head('h', 'A')],
    tasks: [...goalATasks, otherTask], execution: { available: true, generation: 1 }, finished: { rev: 'empty', goals: 0 },
  } }] }));
  await act(async () => {
    requests.calls.find(call => call.path === '/api/projects')!.reply({
      projects: [{ id: 'A', name: 'Work', prefix: 'WM' }, { id: 'B', name: 'App', prefix: 'AW' }],
    });
  });
  await waitFor(() => expect(streams.map(stream => stream.path)).toEqual(['/events', '/events?project=B']));
  act(() => streams[1].emit('base', { sources: [{ project: 'B', after: 1, snapshot: {
    project: { id: 'B', name: 'App' }, goals: [{ ...head('g', 'B'), seq: 3 }],
    tasks: [task('t', 'g', 'B')], execution: { available: true, generation: 1 }, finished: { rev: 'empty', goals: 0 },
  } }] }));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({
      projects: [{ id: 'A', name: 'Work', prefix: 'WM' }, { id: 'B', name: 'App', prefix: 'AW' }], chats: [],
    });
    requests.calls.find(call => call.path === '/api/goal/g?project=A')!.reply({
      ...head('g', 'A'), project: 'A', design: '', spec: '', tasks: goalATasks,
    });
  });

  const list = within(screen.getByRole('region', { name: 'Goal 목록' }));
  await waitFor(() => expect(list.getByRole('link', { name: /WM-1 A g/ })).toBeTruthy());
  expect(list.getByRole('link', { name: /WM-2 A h/ })).toBeTruthy();
  expect(list.queryByText('WM-1')).toBeNull();
  expect(list.queryByRole('link', { name: /G-1/ })).toBeNull();
  const pane = within(progress());
  expect(pane.getByText('WM-1')).toBeTruthy();
  expect(pane.queryByText('G-1')).toBeNull();

  // Done Task renders updated_at; running Task renders stage hint without any time tag (even when expanded).
  const doneRow = pane.getByRole('button', { name: 'A g t' }).closest('tr')!;
  const doneTime = doneRow.querySelector('time');
  expect(doneTime?.getAttribute('datetime')).toBe('2026-01-02T03:04:05.000Z');
  const runningItem = pane.getByRole('button', { name: 'A g u' }).closest('tr')!;
  expect(runningItem.querySelector('time')).toBeNull();
  expect(runningItem.textContent).toContain('구현');
  await userEvent.setup().click(pane.getByRole('button', { name: 'A g u' }));
  expect(runningItem.querySelector('time')).toBeNull();

  // Dependency hints resolve same-Goal to T-n and cross-Goal to <prefix>-n T-n.
  const samePendingRow = pane.getByRole('button', { name: 'A g v' }).closest('tr')!;
  expect(samePendingRow.textContent).toContain('선행 대기: T-1');
  const otherPendingRow = pane.getByRole('button', { name: 'A g w' }).closest('tr')!;
  expect(otherPendingRow.textContent).toContain('선행 대기: WM-2 T-7');

  // Explicit foreign source uses its own prefix (AW-3) from /api/projects even under ?project=A.
  act(() => {
    history.pushState({}, '', '/goal/g?project=A&source=B');
    window.dispatchEvent(new Event('theora:navigate'));
  });
  await waitFor(() => expect(within(progress()).getByText('AW-3')).toBeTruthy());
  expect(within(progress()).queryByText('G-3')).toBeNull();

  mounted.unmount();
  stop();
});

it('uses project prefixes from /api/design and /api/project-done when /api/projects has failed', async () => {
  history.replaceState({}, '', '/goal/g?project=A');
  const requests = new Requests(), visibility = new VisibilityState(), streams: Stream[] = [];
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
  const stop = events.start();
  const mounted = render(<ConsoleDataProvider store={store} events={events}><HeaderServices>
    <ExecutionProvider><Shell><WorkspaceScreen /></Shell></ExecutionProvider>
  </HeaderServices></ConsoleDataProvider>);

  act(() => streams[0].emit('base', { sources: [{ project: 'A', current: true, after: 1, snapshot: {
    project: { id: 'A', name: 'Work' }, goals: [head('g', 'A')], tasks: [], finished: { rev: 'one', goals: 1 },
  } }] }));
  await act(async () => {
    requests.calls.find(call => call.path === '/api/projects')!.reply({ error: 'registry offline' }, 500);
  });
  await waitFor(() => expect(requests.calls.some(call => call.path === '/api/design')).toBe(true));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({
      projects: [{ id: 'A', name: 'Work', prefix: 'WM' }], chats: [],
    });
    requests.calls.find(call => call.path === '/api/goal/g?project=A')!.reply({
      ...head('g', 'A'), project: 'A', design: '', spec: '', tasks: [],
    });
  });
  const list = within(screen.getByRole('region', { name: 'Goal 목록' }));
  expect(list.getByRole('link', { name: /WM-1 A g/ })).toBeTruthy();
  expect(within(progress()).getByText('WM-1')).toBeTruthy();

  // When /api/design also lacks prefix (error), /api/project-done history projects still supply it.
  act(() => store.tables({ project: 'A', tables: ['design_chats'] }));
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(2));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({ projects: [{ id: 'A', name: 'Work' }], chats: [] });
    requests.calls.find(call => call.path.startsWith('/api/project-board'))!.reply({ goals: [] });
    requests.calls.find(call => call.path.startsWith('/api/project-done'))!.reply({
      groups: [], page: 1, total: 0, projects: [{ id: 'A', name: 'Work', prefix: 'DN' }],
    });
  });
  expect(list.getByRole('link', { name: /DN-1 A g/ })).toBeTruthy();
  expect(within(progress()).getByText('DN-1')).toBeTruthy();

  mounted.unmount();
  stop();
});

it('shows unread counts and a single answering/error status icon on unlinked chats matching server /api/design rows', async () => {
  history.replaceState({}, '', '/?project=A');
  const f = screenFixture();
  f.seed('A', { goals: [], tasks: [] });
  f.setChats([
    { id: 10, project: 'A', title: 'Pending chat', pending: true, running: false },
    { id: 11, project: 'A', title: 'Running chat', pending: true, running: true },
    { id: 12, project: 'A', title: 'Read error chat', error: 'read error', unread_errors: 0 },
    { id: 13, project: 'A', title: 'Unread answers chat', unread_answers: 2 },
    { id: 14, project: 'A', title: 'Unread error chat', error: 'unread error', unread_answers: 1, unread_errors: 2 },
    { id: 15, project: 'A', title: 'Choice waiting chat', pending: true, running: false, pending_choice: 42 },
    { id: 16, project: 'A', title: 'Queued after failed turn chat', pending: true, running: false, error: 'turn failed', unread_errors: 1 },
    { id: 17, project: 'A', title: 'Quiet chat', preview: 'hidden preview', updated_at: '2026-01-02T03:04:05Z' },
  ]);
  f.mount();

  const list = within(screen.getByRole('region', { name: 'Goal 목록' }));
  const row = async (title: string) => (await list.findByText(title)).closest('a')!;

  const pendingBtn = await row('Pending chat');
  expect(within(pendingBtn).getByRole('img', { name: '답하는 중' })).toBeTruthy();
  expect(within(pendingBtn).queryByRole('img', { name: '오류' })).toBeNull();

  const runningBtn = await row('Running chat');
  expect(within(runningBtn).getByRole('img', { name: '답하는 중' })).toBeTruthy();

  const readErrorBtn = await row('Read error chat');
  expect(within(readErrorBtn).getByRole('img', { name: '오류' })).toBeTruthy();
  expect(within(readErrorBtn).queryByRole('img', { name: /읽지 않은 답/ })).toBeNull();

  const unreadAnswersBtn = await row('Unread answers chat');
  expect(within(unreadAnswersBtn).getByRole('img', { name: '읽지 않은 답 2개' }).textContent).toBe('2');
  expect(within(unreadAnswersBtn).queryByRole('img', { name: '오류' })).toBeNull();

  const unreadErrorBtn = await row('Unread error chat');
  expect(within(unreadErrorBtn).getByRole('img', { name: '오류' })).toBeTruthy();
  expect(within(unreadErrorBtn).getByRole('img', { name: '읽지 않은 답 3개' }).textContent).toBe('3');

  // Open decision card sets pending=true on the server without running; it must not show answering spinner.
  const choiceBtn = await row('Choice waiting chat');
  expect(within(choiceBtn).queryByRole('img', { name: '답하는 중' })).toBeNull();
  expect(within(choiceBtn).queryByRole('img', { name: '오류' })).toBeNull();

  // Remaining designing chats beyond the 5-row cap open in the full group table with the same status icons.
  await userEvent.setup().click(list.getByRole('link', { name: '2개 더 보기' }));
  const groupGrid = await screen.findByRole('table', { name: '설계 중' });
  const tableRow = (title: string) => within(groupGrid).getByText(title).closest('tr')!;

  // A paused queue whose latest turn failed (pending=true, running=false, error!=empty) shows error triangle, not spinner.
  const failedQueueRow = tableRow('Queued after failed turn chat');
  expect(within(failedQueueRow).getByRole('img', { name: '오류' })).toBeTruthy();
  expect(within(failedQueueRow).queryByRole('img', { name: '답하는 중' })).toBeNull();
  expect(within(failedQueueRow).getByRole('img', { name: '읽지 않은 답 1개' }).textContent).toBe('1');

  const quietRow = tableRow('Quiet chat');
  expect(within(quietRow).queryByRole('img', { name: /오류|답하는 중|읽지 않은 답/ })).toBeNull();
  expect(quietRow.textContent).not.toContain('hidden preview');
  expect(quietRow.querySelector('time')).toBeNull();
});

it('shows registry failure instead of permanent loading in single-project view when /api/design omits the selected source', async () => {
  history.replaceState({}, '', '/?project=B');
  const requests = new Requests(), visibility = new VisibilityState(), streams: Stream[] = [];
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
  const stop = events.start();
  const mounted = render(<ConsoleDataProvider store={store} events={events}><HeaderServices>
    <ExecutionProvider><Shell><WorkspaceScreen /></Shell></ExecutionProvider>
  </HeaderServices></ConsoleDataProvider>);
  const list = () => within(screen.getByRole('region', { name: 'Goal 목록' }));

  act(() => streams[0].emit('base', { sources: [{ project: 'A', current: true, after: 1,
    snapshot: { project: { id: 'A', name: 'Alpha' }, goals: [], tasks: [], finished: { rev: 'empty', goals: 0 } } }] }));
  await act(async () => {
    requests.calls.find(call => call.path === '/api/projects')!.reply({
      projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }],
    });
  });
  await waitFor(() => expect(streams.map(stream => stream.path)).toEqual(['/events', '/events?project=B']));
  act(() => streams[1].emit('base', { sources: [{ project: 'B', after: 1,
    snapshot: { project: { id: 'B', name: 'Beta' }, goals: [], tasks: [], finished: { rev: 'empty', goals: 0 } } }] }));
  await waitFor(() => expect(requests.calls.some(call => call.path === '/api/design')).toBe(true));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({
      chats: [], partial: true, registry_error: 'registry offline',
      projects: [{ id: 'A', name: 'Alpha' }],
    });
  });

  expect(list().queryByText('불러오는 중')).toBeNull();
  expect(list().getByText(/일부 자료 미확인/).textContent).toContain('registry offline');
  expect(list().getByText('불러온 Goal이 없습니다.')).toBeTruthy();
  expect(list().queryByText('Goal이 없습니다.')).toBeNull();

  // Recovery clears warning and shows normal empty state.
  act(() => store.tables({ project: 'B', tables: ['design_chats'] }));
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(2));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({
      chats: [], partial: false,
      projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }],
    });
  });
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().queryByText('불러온 Goal이 없습니다.')).toBeNull();
  expect(list().getByText('Goal이 없습니다.')).toBeTruthy();

  mounted.unmount();
  stop();
});

it('identifies registry and failed sources in the list warning, clears on recovery, and separates partial-empty from all-empty', async () => {
  history.replaceState({}, '', '/');
  const requests = new Requests(), visibility = new VisibilityState(), streams: Stream[] = [];
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  const events = new ConsoleEvents(store, path => { const stream = new Stream(path); streams.push(stream); return stream; }, visibility);
  const stop = events.start();
  const mounted = render(<ConsoleDataProvider store={store} events={events}><HeaderServices>
    <ExecutionProvider><Shell><WorkspaceScreen /></Shell></ExecutionProvider>
  </HeaderServices></ConsoleDataProvider>);
  const list = () => within(screen.getByRole('region', { name: 'Goal 목록' }));

  act(() => streams[0].emit('base', { sources: [{ project: 'A', current: true, after: 1,
    snapshot: { project: { id: 'A', name: 'Alpha' }, goals: [], tasks: [], finished: { rev: 'empty', goals: 0 } } }] }));
  await act(async () => {
    requests.calls.find(call => call.path === '/api/projects')!.reply({
      projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta', error: 'database unavailable' }],
      partial: true, registry_error: 'registry offline',
    });
  });
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(1));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({
      chats: [{ id: 1, project: 'A', title: 'Alpha chat' }],
      partial: true, registry_error: 'registry offline',
      projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta', error: 'database unavailable' }],
    });
  });

  // Partial failure with readable chat: keeps Alpha active-design row, names registry & Beta in warning only, no empty message.
  expect(list().getByRole('button', { name: /Alpha.*진행 0/ })).toBeTruthy();
  const warning = list().getByText(/일부 자료 미확인/);
  expect(warning.textContent).toContain('Beta: database unavailable');
  expect(warning.textContent).toContain('registry offline');
  expect(list().queryByRole('button', { name: /Beta/ })).toBeNull();
  expect(list().queryByText('불러온 Goal이 없습니다.')).toBeNull();
  expect(list().queryByText('Goal이 없습니다.')).toBeNull();

  // Empty partial failure: distinguishes '불러온 Goal이 없습니다.' from 'Goal이 없습니다.'.
  act(() => store.tables({ project: 'A', tables: ['design_chats'] }));
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(2));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({
      chats: [], partial: true,
      projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta', error: 'database unavailable' }],
    });
  });
  expect(list().getByText('불러온 Goal이 없습니다.')).toBeTruthy();
  expect(list().queryByText('Goal이 없습니다.')).toBeNull();
  expect(list().getByText(/일부 자료 미확인/).textContent).toContain('Beta: database unavailable');

  // Recovery clears warning and shows 'Goal이 없습니다.' when all sources are settled empty.
  act(() => store.tables({ project: 'A', tables: ['projects', 'design_chats'] }));
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/projects')).toHaveLength(2));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/projects').at(-1)!.reply({
      projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }],
      partial: false,
    });
  });
  await waitFor(() => expect(streams.map(stream => stream.path)).toEqual(['/events', '/events?project=B']));
  act(() => streams[1].emit('base', { sources: [{ project: 'B', after: 1,
    snapshot: { project: { id: 'B', name: 'Beta' }, goals: [], tasks: [], finished: { rev: 'empty', goals: 0 } } }] }));
  await act(async () => {
    requests.calls.filter(call => call.path === '/api/design').at(-1)!.reply({
      chats: [], partial: false,
      projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }],
    });
  });
  expect(list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(list().queryByText('불러온 Goal이 없습니다.')).toBeNull();
  expect(list().getByText('Goal이 없습니다.')).toBeTruthy();

  mounted.unmount();
  stop();
});
