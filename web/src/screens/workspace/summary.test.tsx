import { act, renderHook, screen, waitFor } from '@testing-library/react';
import { expect, it } from 'vitest';
import { RoutedApp } from '../../app/RoutedApp';
import { useNavigate } from '../../app/navigation';
import { applyLanguage } from '../../app/language';
import { useChatDetail } from './details';
import { useWorkspaceList, useWorkspaceSummary } from './summary';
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
  for (const model of models()) expect(model.chats.phase).toBe('loading');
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

it('keeps the Goal badge on auxiliary direct entry and round trips, while header unread/choices/inbox keep their own meaning', async () => {
  applyLanguage({ langCode: 'ko', languages: [{ code: 'ko', name: '한국어' }],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
  history.replaceState({}, '', '/settings'); window.innerWidth = 1440;
  const calls: string[] = [];
  const f = readFixture(async path => {
    calls.push(path);
    if (path === '/api/projects') return new Response(JSON.stringify({ projects: [{ id: 'A', name: 'A' }, { id: 'B', name: 'B' }] }));
    if (path === '/api/design') return new Response(JSON.stringify({ projects: [{ id: 'A' }, { id: 'B' }], chats: [
      { project: 'A', id: 7, goal: 'g', title: 'G', pending_choice: 1, asks: 2 }, { project: 'B', id: 7, title: 'B', asks: 1 },
    ] }));
    throw new Error(`unexpected read: ${path}`);
  });
  f.seed('A', { finished: { rev: 'many', goals: 99 }, design_unread: { '7': 4 }, design_choices: [7],
    inbox: [{ kind: 'human_question', goal: 'g', chat: 7 }, { kind: 'failure_choice', goal: 'g' }] });
  const hook = renderHook(useNavigate, { wrapper: ({ children }) => <f.Wrapper><RoutedApp routes={[]} />{children}</f.Wrapper> });
  await waitFor(() => expect(screen.getByRole('link', { name: 'Goal 2' })).toBeTruthy());
  expect(screen.getByRole('link', { name: '대화 · 읽지 않은 답 4개 · 답할 결정 카드 1개' })).toBeTruthy();
  act(() => hook.result.current('/tasks')); expect(screen.getByRole('link', { name: 'Goal 2' })).toBeTruthy();
  act(() => hook.result.current('/')); expect(screen.getByRole('link', { name: 'Goal 2' })).toBeTruthy();
  act(() => hook.result.current('/usage')); expect(screen.getByRole('link', { name: 'Goal 2' })).toBeTruthy();
  act(() => f.store.rows({ source: 'B', inbox: [{ kind: 'failure_choice', goal: 'g' }] }));
  await waitFor(() => expect(screen.getByRole('link', { name: 'Goal 3' })).toBeTruthy());
  expect(calls.every(path => path === '/api/design' || path === '/api/projects')).toBe(true);
  expect(calls.filter(path => path === '/api/design')).toHaveLength(3);
  hook.unmount();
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
});
