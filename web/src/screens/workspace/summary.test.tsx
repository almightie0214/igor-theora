import { Profiler } from 'react';
import { act, render, renderHook, screen, waitFor } from '@testing-library/react';
import { expect, it } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { CurrentProjectContext, useNavigate } from '../../app/navigation';
import { applyLanguage } from '../../app/language';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { Requests } from '../../data/test-helpers';
import { ExecutionProvider } from '../detail/ExecutionControls';
import { WorkspaceScreen } from './WorkspaceScreen';
import { useChatDetail } from './details';
import { WorkspaceSummaryProvider, useOptionalWorkspaceSummaryStore, useWorkspaceList, useWorkspaceLoadedSummary, useWorkspaceSummary } from './summary';
import { readFixture } from './test-harness';

it('exposes loading, first failure, empty success, refresh, refresh failure and partial registry errors through both public hooks', async () => {
  const f = readFixture();
  const hook = renderHook(() => ({ summary: useWorkspaceSummary(), list: useWorkspaceList() }), { wrapper: f.SummaryWrapper });
  const models = () => [hook.result.current.summary, hook.result.current.list];
  for (const model of models()) expect(model.chats).toMatchObject({ phase: 'loading', fresh: false });
  await act(async () => f.requests.calls[0].reply({ error: 'first failure' }, 500));
  for (const model of models()) {
    expect(model.chats).toMatchObject({ phase: 'error', fresh: false, error: 'first failure' });
    expect(model.chats.data).toBeUndefined(); expect(model.attentionComplete).toBe(false);
  }
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
  for (const model of models()) {
    expect(model.chats).toMatchObject({ phase: 'loading', error: 'first failure', confirmed: false });
    expect(model).toMatchObject({ loading: false, failed: true, failureDetail: 'first failure', attentionComplete: false });
  }
  await act(async () => f.requests.calls[1].reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: [], partial: false }));
  for (const model of models()) {
    expect(model.chats).toMatchObject({ phase: 'ready', fresh: true, data: { chats: [], partial: false } });
    expect(model.chats.error).toBeUndefined(); expect(model.attentionComplete).toBe(true);
  }
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
  for (const model of models()) expect(model.chats).toMatchObject({ phase: 'refreshing', fresh: false, data: { chats: [] } });
  await act(async () => f.requests.calls[2].reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: [{ project: 'A', id: 7, title: 'G', asks: 1 }] }));
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
  for (const model of models()) expect(model.chats).toMatchObject({ phase: 'refreshing', data: { chats: [{ id: 7 }] } });
  await act(async () => f.requests.calls[3].reply({ error: 'refresh failure' }, 500));
  for (const model of models()) {
    expect(model.chats).toMatchObject({ phase: 'error', fresh: false, error: 'refresh failure', data: { chats: [{ id: 7 }] } });
    expect(model.attentionCount).toBe(1); expect(model.attentionComplete).toBe(false);
  }
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
  for (const model of models()) {
    expect(model.chats).toMatchObject({ phase: 'refreshing', error: 'refresh failure', confirmed: false, data: { chats: [{ id: 7 }] } });
    expect(model).toMatchObject({ loading: false, failed: true, failureDetail: 'refresh failure', attentionComplete: false });
  }
  await act(async () => f.requests.calls[4].reply({ projects: [{ id: 'A', error: 'source failure' }, { id: 'B' }],
    chats: [], partial: true, registry_error: 'registry failure' }));
  for (const model of models()) {
    expect(model.chats).toMatchObject({ phase: 'ready', fresh: true, data: { partial: true, registry_error: 'registry failure' } });
    expect(model.coverage[0]).toMatchObject({ chats: false, error: 'source failure' });
    expect(model.attentionCount).toBe(1); expect(model.attentionComplete).toBe(false);
  }
});

it('exposes a network failure without collapsing it into initial loading', async () => {
  const f = readFixture(async () => { throw new Error('network offline'); });
  const hook = renderHook(() => ({ summary: useWorkspaceSummary(), list: useWorkspaceList() }), { wrapper: f.SummaryWrapper });
  expect(hook.result.current.summary.chats.phase).toBe('loading');
  await waitFor(() => expect(hook.result.current.summary.chats.phase).toBe('error'));
  expect(hook.result.current.summary.chats).toMatchObject({ error: 'network offline', fresh: false });
  expect(hook.result.current.list.chats).toEqual(hook.result.current.summary.chats);
});

it.each(['inbox', 'tasks'])('keeps one Goal identity from SSE %s while list loading, failed, partial and ready', async origin => {
  const f = readFixture();
  f.seed('A', { design_choices: [7], ...(origin === 'inbox'
    ? { inbox: [{ kind: 'human_question', goal: 'g', chat: 7 }] }
    : { tasks: [{ id: 't', goal: 'g', human_questions: [{ seq: 1, chat: 7 }] }] }) });
  f.seed('B', { design_choices: [7] });
  const hook = renderHook(() => ({ summary: useWorkspaceSummary(), list: useWorkspaceList() }), { wrapper: f.SummaryWrapper });
  const targets = [{ project: 'A', kind: 'goal', goal: 'g' }, { project: 'B', kind: 'chat', chat: 7 }];
  const check = () => {
    for (const model of [hook.result.current.summary, hook.result.current.list]) {
      expect(model.attentionCount).toBe(2); expect(model.attention.map(item => item.target)).toEqual(targets);
    }
  };
  check();
  await act(async () => f.requests.calls[0].reply({ error: 'offline' }, 500)); check();
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
  await act(async () => f.requests.calls[1].reply({ projects: [{ id: 'A', error: 'offline' }, { id: 'B' }], chats: [], partial: true })); check();
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
  await act(async () => f.requests.calls[2].reply({ projects: [{ id: 'A' }, { id: 'B' }],
    chats: [{ project: 'A', id: 7, goal: 'g', title: 'G', pending_choice: 9 }] })); check();
});

it('shares identity/count with the visible list, refreshes summaries on SSE, and retains failed-source obligations as stale', async () => {
  const f = readFixture();
  const hook = renderHook(() => ({ summary: useWorkspaceSummary(), list: useWorkspaceList() }), { wrapper: f.SummaryWrapper });
  expect(hook.result.current.summary).toMatchObject({ attentionCount: 0, attentionComplete: false });
  expect(f.requests.calls.map(call => call.path)).toEqual(['/api/design']);
  await act(async () => f.requests.calls[0].reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: [
    { project: 'A', id: 7, goal: 'g', title: 'Goal', pending_choice: 2 }, { project: 'B', id: 7, title: 'Foreign', asks: 1 },
  ] }));
  expect(hook.result.current.summary.attentionCount).toBe(2);
  expect(hook.result.current.list.attention.map(item => item.key)).toEqual(hook.result.current.summary.attention.map(item => item.key));
  expect(hook.result.current.summary.attention[0].progress).toBeUndefined();
  act(() => f.store.tables({ project: 'B', tables: ['events'] }));
  expect(hook.result.current.summary.chats.fresh).toBe(false);
  expect(hook.result.current.summary.attentionComplete).toBe(true);
  await act(async () => f.requests.calls[1].reply({ projects: [{ id: 'A' }, { id: 'B', error: 'offline' }], partial: true,
    chats: [{ project: 'A', id: 7, goal: 'g', title: 'Goal', asks: 1 }] }));
  expect(hook.result.current.summary.attentionCount).toBe(2);
  expect(hook.result.current.summary.attention.map(item => item.fresh)).toEqual([true, false]);
  expect(hook.result.current.summary.coverage[1]).toMatchObject({ chats: false, error: 'offline' });
  act(() => f.store.tables({ project: 'B', tables: ['design_chats'] }));
  await act(async () => f.requests.calls[2].reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: [] }));
  expect(hook.result.current.summary).toMatchObject({ attentionCount: 0, attentionComplete: true });
});

it('cancels hidden/source generations and ignores late list replies without loading detail or logs', async () => {
  const f = readFixture();
  const hook = renderHook(() => useWorkspaceSummary(), { wrapper: f.SummaryWrapper });
  act(() => f.store.setVisible(false)); expect(f.requests.calls[0].init.signal?.aborted).toBe(true);
  await act(async () => f.requests.calls[0].reply({ chats: [{ project: 'A', id: 1, asks: 2 }], projects: [{ id: 'A' }] }));
  expect(hook.result.current.attentionCount).toBe(0);
  act(() => f.store.setVisible(true)); expect(f.requests.calls).toHaveLength(2);
  // A source generation change aborts the in-flight list read and starts exactly one replacement.
  act(() => f.store.base({ sources: [{ project: 'B', current: true, after: 3, snapshot: { goals: [], tasks: [] } }] }));
  expect(f.requests.calls).toHaveLength(3); expect(f.requests.calls[1].init.signal?.aborted).toBe(true);
  expect(f.requests.calls[2].init.signal?.aborted).toBe(false);
  await act(async () => {
    f.requests.calls[2].reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: [] });
    f.requests.calls[1].reply({ projects: [{ id: 'A' }], chats: [{ project: 'A', id: 1, asks: 1 }] });
  });
  expect(hook.result.current).toMatchObject({ attentionCount: 0, attentionComplete: true });
  expect(f.requests.calls.every(call => call.path === '/api/design')).toBe(true);
});

it('keeps collapsed attention and brand unread/choices badges on auxiliary direct entry and round trips', async () => {
  applyLanguage({ langCode: 'ko', languages: [{ code: 'ko', name: '한국어' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
  localStorage.clear();
  history.replaceState({}, '', '/settings'); window.innerWidth = 1440;
  const calls: string[] = [];
  const f = readFixture(async path => {
    calls.push(path);
    if (path === '/api/projects') return new Response(JSON.stringify({ projects: [{ id: 'A', name: 'A' }, { id: 'B', name: 'B' }] }));
    if (path === '/api/quotas') return new Response('[]');
    if (path === '/api/design') return new Response(JSON.stringify({ projects: [{ id: 'A' }, { id: 'B' }], chats: [
      { project: 'A', id: 7, goal: 'g', title: 'G', pending_choice: 1, asks: 2 }, { project: 'B', id: 7, title: 'B', asks: 1 },
    ] }));
    if (path.startsWith('/api/project-board?finished=1')) return new Response(JSON.stringify({ goals: [] }));
    if (path.startsWith('/api/project-done?')) return new Response(JSON.stringify({ groups: [], total: 0, page: 1, projects: [{ id: 'A' }] }));
    throw new Error(`unexpected read: ${path}`);
  });
  f.seed('A', { finished: { rev: 'many', goals: 99 }, design_unread: { '7': 4 }, design_choices: [7],
    inbox: [{ kind: 'human_question', goal: 'g', chat: 7 }, { kind: 'failure_choice', goal: 'g' }] });
  const hook = renderHook(useNavigate, { wrapper: ({ children }) => <f.Wrapper><RoutedApp routes={[]} />{children}</f.Wrapper> });
  await waitFor(() => expect(screen.getByRole('link', { name: 'Theora · 읽지 않은 답 4개 · 답할 결정 카드 1개' })).toBeTruthy());
  expect(screen.getByRole('link', { name: '받은편지함 2' })).toBeTruthy();
  act(() => { screen.getByRole('button', { name: '사이드바 접기' }).click(); });
  await waitFor(() => expect(screen.getByRole('link', { name: '답이 필요함 2' })).toBeTruthy());
  act(() => hook.result.current('/tasks')); expect(screen.getByRole('link', { name: '답이 필요함 2' })).toBeTruthy();
  act(() => hook.result.current('/')); expect(screen.getByRole('link', { name: '답이 필요함 2' })).toBeTruthy();
  act(() => hook.result.current('/usage')); expect(screen.getByRole('link', { name: '답이 필요함 2' })).toBeTruthy();
  act(() => f.store.rows({ source: 'B', inbox: [{ kind: 'failure_choice', goal: 'g' }] }));
  await waitFor(() => expect(screen.getByRole('link', { name: '답이 필요함 3' })).toBeTruthy());
  expect(screen.getByRole('link', { name: '받은편지함 3' })).toBeTruthy();
  expect(calls.every(path => path === '/api/design' || path === '/api/projects' || path === '/api/quotas')).toBe(true);
  expect(calls.filter(path => path.startsWith('/api/project-board?finished=1'))).toHaveLength(0);
  expect(calls.filter(path => path.startsWith('/api/project-done?'))).toHaveLength(0);
  expect(calls.filter(path => path === '/api/quotas')).toHaveLength(1);
  expect(calls.filter(path => path === '/api/design')).toHaveLength(3);
  hook.unmount();
  localStorage.clear();
});

it('re-reads /api/design and /api/design/<id> on approval note events, ignores unsubscribed tables, and shares one summary model', async () => {
  const f = readFixture();
  const hook = renderHook(() => ({
    first: useWorkspaceSummary(),
    second: useWorkspaceSummary(),
    detail: useChatDetail('A', 7, true),
  }), { wrapper: f.SummaryWrapper });
  expect(hook.result.current.first).toBe(hook.result.current.second);
  expect(f.requests.calls.map(call => call.path)).toEqual(['/api/design', '/api/design/7?project=A']);
  await act(async () => {
    f.requests.calls[0].reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: [{ project: 'A', id: 7, title: 'Chat' }] });
    f.requests.calls[1].reply({ chat: { project: 'A', id: 7, title: 'Chat' }, turns: [], drafts: [] });
  });
  const settled = hook.result.current.first;
  expect(hook.result.current.second).toBe(settled);

  act(() => {
    f.store.rows({ source: 'A', counts: { running: 3 } });
    f.store.tables({ project: 'A', tables: ['chat_marks', 'quotas', 'quota_observations', 'decisions', 'task_edges'] });
    f.store.tables({ project: 'B', tables: ['chat_marks', 'quotas', 'decisions', 'task_edges'] });
  });
  expect(hook.result.current.first).toBe(settled);
  expect(f.requests.calls).toHaveLength(2);

  act(() => f.store.tables({ project: 'A', tables: ['events'] }));
  expect(f.requests.calls.slice(2).map(call => call.path)).toEqual(['/api/design', '/api/design/7?project=A']);
  await act(async () => {
    f.requests.calls[2].reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: [{ project: 'A', id: 7, title: 'Chat', asks: 1 }] });
    f.requests.calls[3].reply({ chat: { project: 'A', id: 7, title: 'Chat', asks: 1 }, turns: [], drafts: [] });
  });
  expect(hook.result.current.first.attentionCount).toBe(1);
  expect(hook.result.current.detail.data?.chat.asks).toBe(1);

  const lastDetail = () => f.requests.calls.filter(call => call.path === '/api/design/7?project=A').at(-1)!;
  act(() => f.store.tables({ project: 'A', tables: ['design_attachments'] }));
  await act(async () => lastDetail().reply({ error: 'detail offline' }, 500));
  expect(hook.result.current.detail).toMatchObject({ phase: 'error', error: 'detail offline', confirmed: false });
  act(() => f.store.tables({ project: 'A', tables: ['design_attachments'] }));
  expect(hook.result.current.detail).toMatchObject({ phase: 'refreshing', error: 'detail offline', confirmed: false });
  await act(async () => lastDetail().reply({ chat: { project: 'A', id: 7, title: 'Chat', asks: 1 }, turns: [], drafts: [] }));
  expect(hook.result.current.detail.error).toBeUndefined();
});

it('keeps WorkspaceScreen, ProgressPane, TaskList and GoalActions at zero commits on unrelated rows and resolves empty source= to currentProject', async () => {
  history.replaceState({}, '', '/goal/g1?project=A');
  const f = readFixture(async path => {
    if (path === '/api/design') return Response.json({ projects: [{ id: 'A' }, { id: 'B' }], chats: [] });
    if (path.startsWith('/api/goal/g1')) {
      return Response.json({ id: 'g1', title: 'Goal 1', status: 'running', spec: '', design: '', tasks: [{ id: 't1', goal: 'g1', title: 'Task 1', status: 'ready', human_questions: [], pending_inputs: [] }] });
    }
    return Response.json({});
  });
  f.seed('A', {
    goals: [{ id: 'g1', title: 'Goal 1', status: 'running', done: 0, total: 1 }],
    tasks: [{ id: 't1', goal: 'g1', title: 'Task 1', status: 'ready', human_questions: [], pending_inputs: [] }],
    execution: { available: true, generation: 1 },
  });
  f.seed('B', {
    goals: [{ id: 'gb', title: 'Goal B', status: 'running', done: 0, total: 1 }],
    inbox: [{ kind: 'failure_choice', key: 'n1', title: 'Startup Notice', text: 'From B' }],
  });
  let commits = 0;
  const flush = async () => { await act(async () => { await new Promise(resolve => setTimeout(resolve, 0)); }); };
  render(<f.SummaryWrapper><CurrentProjectContext value="B"><ExecutionProvider>
    <Profiler id="workspace-screen" onRender={() => { commits++; }}><WorkspaceScreen /></Profiler>
  </ExecutionProvider></CurrentProjectContext></f.SummaryWrapper>);
  await screen.findByRole('heading', { name: 'Goal 1' });
  await flush();
  commits = 0;

  // Project B rows (goals/tasks/inbox/design_choices) and unrelated A snapshot slices must not re-render WorkspaceScreen or its panes.
  act(() => {
    f.store.rows({ source: 'B', goals: [{ id: 'gb', title: 'Goal B updated', status: 'running', done: 1, total: 1 }],
      tasks: [{ id: 'tb', goal: 'gb', title: 'Task B', status: 'running' }],
      inbox: [{ kind: 'failure_choice', key: 'n1', title: 'Startup Notice', text: 'From B' },
        { kind: 'failure_choice', key: 'n2', title: 'Other B', text: 'From B' }],
      design_choices: [9] });
    f.store.rows({ source: 'A', counts: { running: 5, blocked: 0, pending: 0, done: 0 }, design_unread: { '1': 3 },
      engine: { state: 'running', revision: 'r2' }, judge: { status: 'ok' } });
  });
  await flush();
  expect(commits).toBe(0);

  // Explicit empty source= resolves to currentProject ('B') even while filtered to project=A.
  act(() => {
    history.pushState({}, '', '/?notice=n1&project=A&source=');
    window.dispatchEvent(new Event('theora:navigate'));
  });
  expect(await screen.findByRole('heading', { name: 'Startup Notice' })).toBeTruthy();
  history.replaceState({}, '', '/');
});

it('invalidates filtered selectInput/selectModel cache when first base sets currentProject for an absent project filter', async () => {
  const requests = new Requests();
  const store = new ConsoleStore(new ApiClient(requests.fetch));
  store.setVisible(true);
  const hook = renderHook(() => ({ summary: useWorkspaceSummary('B'), list: useWorkspaceList('B') }), {
    wrapper: ({ children }) => <ConsoleDataProvider store={store}>
      <WorkspaceSummaryProvider projects={[{ id: 'A' }]}>{children}</WorkspaceSummaryProvider>
    </ConsoleDataProvider>,
  });
  await waitFor(() => expect(requests.calls.filter(call => call.path === '/api/design')).toHaveLength(1));
  await act(async () => requests.calls[0].reply({ projects: [{ id: 'A' }], chats: [] }));
  expect(hook.result.current.summary).toMatchObject({ loading: true, failed: false, attentionComplete: false });
  expect(hook.result.current.list).toMatchObject({ loading: true, failed: false, attentionComplete: false });

  act(() => store.base({ sources: [{ project: 'A', current: true, after: 1, snapshot: { goals: [], tasks: [] } }] }));
  expect(hook.result.current.summary).toMatchObject({ loading: false, failed: false, attentionComplete: true });
  expect(hook.result.current.list).toMatchObject({ loading: false, failed: false, attentionComplete: true });
});

it('isolates same-id chat detail reads across source switches against reverse completion and late failure', async () => {
  const f = readFixture();
  const hook = renderHook(({ project }: { project: string }) => useChatDetail(project, 7, true), {
    wrapper: f.SummaryWrapper,
    initialProps: { project: 'A' },
  });
  const detailCalls = () => f.requests.calls.filter(call => call.path.startsWith('/api/design/7'));
  expect(detailCalls().map(call => call.path)).toEqual(['/api/design/7?project=A']);

  hook.rerender({ project: 'B' });
  expect(detailCalls().map(call => call.path)).toEqual(['/api/design/7?project=A', '/api/design/7?project=B']);
  expect(detailCalls()[0].init.signal?.aborted).toBe(true);

  await act(async () => detailCalls()[1].reply({
    chat: { id: 7, project: 'B', title: 'B Room' },
    turns: [{ id: 2, answer: 'B latest answer' }],
    drafts: [{ id: 'g-b', revision: 3, ready: true }],
  }));
  await act(async () => detailCalls()[0].reply({ error: 'late A failure' }, 500));
  expect(hook.result.current).toMatchObject({
    phase: 'ready', fresh: true,
    data: { chat: { project: 'B', title: 'B Room' }, turns: [{ id: 2, answer: 'B latest answer' }], drafts: [{ id: 'g-b', revision: 3, ready: true }] },
  });
  expect(hook.result.current.error).toBeUndefined();
});

it('reads all-project summary and already-loaded finished Goals via useWorkspaceLoadedSummary without starting new reads', async () => {
  const f = readFixture();
  f.seed('A', { goals: [{ id: 'G-1', seq: 1, title: 'Alpha open', status: 'running' }], finished: { rev: 'r1', goals: 1 } });
  f.seed('B', { goals: [{ id: 'G-2', seq: 2, title: 'Beta open', status: 'running' }], finished: { rev: 'r2', goals: 1 } });
  const state: { current: ReturnType<typeof useWorkspaceLoadedSummary> } = { current: null };
  function Probe({ enabled }: { enabled: boolean }) {
    state.current = useWorkspaceLoadedSummary(enabled);
    return null;
  }
  function ListScope({ project }: { project: string }) {
    useWorkspaceList(project);
    return null;
  }

  // Disabled hook returns null and starts no extra requests beyond SummarySync's /api/design.
  const mounted = render(<f.SummaryWrapper><Probe enabled={false} /></f.SummaryWrapper>);
  expect(state.current).toBeNull();
  expect(f.requests.calls.map(call => call.path)).toEqual(['/api/design']);
  await act(async () => f.requests.calls[0].reply({
    projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }],
    chats: [{ project: 'B', id: 5, title: 'Beta draft chat' }],
  }));

  // Enabling read-only loaded summary exposes both projects' Goals and chats without starting finished reads.
  mounted.rerender(<f.SummaryWrapper><Probe enabled /></f.SummaryWrapper>);
  expect(f.requests.calls.map(call => call.path)).toEqual(['/api/design']);
  expect(state.current?.active.map(item => item.target)).toEqual([
    { project: 'A', kind: 'goal', goal: 'G-1' },
    { project: 'B', kind: 'goal', goal: 'G-2' },
  ]);
  expect(state.current?.designing.map(item => item.target)).toEqual([
    { project: 'B', kind: 'chat', chat: 5 },
  ]);

  // Once a list consumer loads A's finished Goals, useWorkspaceLoadedSummary includes them too without reading B's.
  mounted.rerender(<f.SummaryWrapper><Probe enabled /><ListScope project="A" /></f.SummaryWrapper>);
  await waitFor(() => expect(f.requests.calls.filter(call => call.path.startsWith('/api/project-board?finished=1'))).toHaveLength(1));
  await act(async () => {
    f.requests.calls.find(call => call.path.startsWith('/api/project-board?finished=1'))!.reply({
      goals: [{ id: 'G-9', seq: 9, title: 'Alpha done', status: 'done' }],
    });
    f.requests.calls.find(call => call.path.startsWith('/api/project-done?'))!.reply({
      groups: [{ project: 'A', goal: 'G-9', activity_at: '2026-11-29T10:00:00Z' }],
      page: 1, total: 1, projects: [{ id: 'A' }],
    });
  });
  expect(state.current?.recent.map(item => item.target)).toEqual([
    { project: 'A', kind: 'goal', goal: 'G-9' },
  ]);
  expect(f.requests.calls.every(call => !call.path.includes('project=B'))).toBe(true);

  // Switching the list scope to B keeps A's already-loaded finished Goal in the search projection without re-reading A.
  const callsForA = () => f.requests.calls.filter(call => call.path.includes('project=A')).length;
  const beforeSwitchA = callsForA();
  mounted.rerender(<f.SummaryWrapper><Probe enabled /><ListScope project="B" /></f.SummaryWrapper>);
  await waitFor(() => expect(f.requests.calls.some(call => call.path.includes('project=B'))).toBe(true));
  expect(callsForA()).toBe(beforeSwitchA);
  expect(state.current?.recent.map(item => item.target)).toEqual([
    { project: 'A', kind: 'goal', goal: 'G-9' },
  ]);

  // Unmounting every list consumer (scopeKey -> 'none') still retains A's already-loaded finished Goal with zero new requests.
  const beforeUnmount = f.requests.calls.length;
  mounted.rerender(<f.SummaryWrapper><Probe enabled /></f.SummaryWrapper>);
  expect(f.requests.calls).toHaveLength(beforeUnmount);
  expect(state.current?.recent.map(item => item.target)).toEqual([
    { project: 'A', kind: 'goal', goal: 'G-9' },
  ]);

  // When SSE confirms A has zero finished Goals, stale finished Goals are dropped from the search projection.
  act(() => f.store.rows({ source: 'A', finished: { rev: 'r1-empty', goals: 0 } }));
  expect(state.current?.recent).toEqual([]);
  expect(state.current?.unknownRecent).toEqual([]);
});

it('tracks active workspace selection per URL without notifying listeners or leaking stale entries', () => {
  const f = readFixture();
  const hook = renderHook(() => useOptionalWorkspaceSummaryStore(), { wrapper: f.SummaryWrapper });
  const summary = hook.result.current!;
  let notifications = 0;
  const stop = summary.subscribe(() => { notifications++; });

  expect(summary.getActiveSelection('http://localhost/?project=A')).toBeNull();
  const clearList = summary.registerActiveSelection('http://localhost/?project=A', undefined);
  expect(summary.getActiveSelection('http://localhost/?project=A')).toEqual({
    url: 'http://localhost/?project=A',
    target: undefined,
  });

  const clearGoal = summary.registerActiveSelection('http://localhost/?project=A', { project: 'A', kind: 'goal', goal: 'G-2' });
  expect(summary.getActiveSelection('http://localhost/?project=A')).toEqual({
    url: 'http://localhost/?project=A',
    target: { project: 'A', kind: 'goal', goal: 'G-2' },
  });
  // Cleaning up an older registration must not wipe out the newer active registration.
  clearList();
  expect(summary.getActiveSelection('http://localhost/?project=A')).toEqual({
    url: 'http://localhost/?project=A',
    target: { project: 'A', kind: 'goal', goal: 'G-2' },
  });
  expect(summary.getActiveSelection('http://localhost/?project=B')).toBeNull();

  clearGoal();
  expect(summary.getActiveSelection('http://localhost/?project=A')).toBeNull();
  expect(notifications).toBe(0);
  stop();
});
