import { expect, it } from 'vitest';
import type { Row } from '../../data';
import { displayedItems } from './GoalList';
import { workspaceModel } from './model';
import { modelInput, ready } from './test-harness';
import type { ChatSummary } from './types';

it.each(['done', 'closed', 'missing', 'beyond-five'])('preserves reply obligations before %s and never invents progress', status => {
  const input = modelInput();
  const heads: Row[] = status === 'missing' ? [] : [{ id: 'g', status: status === 'beyond-five' ? 'done' : status, done: 2, total: 3 }];
  input.finished = { A: { heads: ready({ goals: heads }), history: ready({ groups: [], page: 1, total: 0, projects: [{ id: 'A' }] }) } };
  if (status === 'beyond-five') {
    const extras = Array.from({ length: 6 }, (_, i) => ({ id: `recent${i}`, status: 'done', done: 1, total: 1 }));
    input.finished.A.heads = ready({ goals: [...heads, ...extras] });
    input.finished.A.history = ready({ groups: extras.map((goal, i) => ({ project: 'A', goal: goal.id, activity_at: `2026-11-${20 + i}T00:00:00Z` })),
      page: 1, total: 7, projects: [{ id: 'A' }] });
  }
  input.chats = ready({ projects: [{ id: 'A' }, { id: 'B' }], chats: [
    { project: 'A', id: 7, goal: 'g', title: 'Goal', pending_choice: 9 },
    { project: 'A', id: 8, goal: 'other', title: 'Other', asks: 1 },
  ] });
  const result = workspaceModel(input);
  expect(result.attention.map(item => item.target)).toEqual([{ project: 'A', kind: 'goal', goal: 'g' }, { project: 'A', kind: 'goal', goal: 'other' }]);
  expect(result.attentionCount).toBe(2); expect(result.attentionComplete).toBe(true);
  expect(result.attention[1].status).toBeUndefined(); expect(result.attention[1].progress).toBeUndefined();
  if (status === 'missing') { expect(result.attention[0].status).toBeUndefined(); expect(result.attention[0].progress).toBeUndefined(); }
  else expect(result.attention[0].progress).toEqual({ done: 2, total: 3 });
  if (status === 'beyond-five') {
    expect(result.recent).toHaveLength(6);
    expect(displayedItems(result).filter(item => item.status === 'done' && !item.reasons.length)).toHaveLength(5);
  }
});

it.each(['inbox', 'tasks', 'graph_tasks'])('uses SSE %s Goal–chat links before the list arrives or after it fails', origin => {
  const input = modelInput();
  const question = { id: 't', goal: 'g', human_questions: [{ seq: 3, chat: 7 }] };
  input.sources = { A: { goals: [], tasks: origin === 'tasks' ? [question] : [], design_choices: [7],
    ...(origin === 'inbox' ? { inbox: [{ kind: 'human_question', goal: 'g', chat: 7 }] } : {}),
    ...(origin === 'graph_tasks' ? { graph_tasks: [question], inbox: [{ kind: 'failure_choice', goal: 'g' }] } : {}) },
    B: { goals: [], design_choices: [7] } };
  for (const chats of [{ phase: 'loading' as const, fresh: false }, { phase: 'error' as const, fresh: false, error: 'offline' },
    ready({ chats: [], projects: [{ id: 'A', error: 'offline' }, { id: 'B' }], partial: true }),
    ready({ chats: [{ project: 'A', id: 7, title: 'Earlier unlinked summary', asks: 1 }], projects: [{ id: 'A' }, { id: 'B' }] })]) {
    const result = workspaceModel({ ...input, chats });
    expect(result.attention.map(item => item.target)).toEqual([{ project: 'A', kind: 'goal', goal: 'g' }, { project: 'B', kind: 'chat', chat: 7 }]);
    expect(result.attentionCount).toBe(2);
    expect(result.attention[0].reasons).toContain('choice');
    expect(result.attention[0].status).toBeUndefined(); expect(result.attention[0].progress).toBeUndefined();
  }
});

it('deduplicates by source and actual Goal connection, not a draft proposed Goal id', () => {
  const input = modelInput();
  input.sources = { A: { goals: [{ id: 'g', title: 'Goal', status: 'running', done: 0, total: 2 }],
    tasks: [{ id: 't', goal: 'g', status: 'paused', human_questions: [{ seq: 3 }] }],
    inbox: [{ kind: 'human_question', goal: 'g', chat: 7 }, { kind: 'failure_choice', goal: 'g' },
      { kind: 'design_stalled', chat: 7, title: 'G-1 · Goal', revision: 2 },
      { kind: 'design_ready', draft: 'D-1', chat: 8 }, { kind: 'design_ask', chat: 8 },
      { kind: 'design_stalled', chat: 8, title: 'Draft', revision: 2 }], design_choices: [7] }, B: { goals: [], inbox: [] } };
  input.chats.data!.chats.push({ project: 'A', id: 7, goal: 'g', title: 'Chat', asks: 3, pending_choice: 2 },
    { project: 'A', id: 8, title: 'Draft', has_draft: true }, { project: 'B', id: 7, title: 'Foreign', asks: 1 });
  const result = workspaceModel(input);
  expect(result.attention.map(item => item.target)).toEqual([{ project: 'A', kind: 'goal', goal: 'g' },
    { project: 'A', kind: 'chat', chat: 8 }, { project: 'B', kind: 'chat', chat: 7 }]);
  expect(result.attention[0].notices).toHaveLength(3);
  expect(result.attention[0].reasons).toEqual(['choice', 'approval', 'human_question', 'failure_choice', 'design_stalled']);
  expect(result.attention[1].reasons).toEqual(['design_ready', 'design_ask', 'design_stalled']);
  expect(result.attention[0].title).toBe('Goal'); expect(result.attention[0].progress).toEqual({ done: 0, total: 2 });
  expect(workspaceModel({ ...input, project: 'B' }).attentionCount).toBe(1);
  expect(workspaceModel({ ...input, chats: { phase: 'loading', fresh: false } }).attention.map(item => item.target)).toEqual([
    { project: 'A', kind: 'goal', goal: 'g' }, { project: 'A', kind: 'chat', chat: 8 },
  ]);
});

it.each([false, true])('keeps every unlinked chat with has_draft=%s in design, and preserves summary fields', has_draft => {
  const input = modelInput();
  const chat: ChatSummary = { project: 'A', id: 7, title: 'Plan', has_draft, preview: 'preview', preview_mine: true };
  input.chats.data!.chats.push(chat);
  const result = workspaceModel(input);
  expect(result.designing[0].chat).toEqual(chat); expect(result.designing[0].target).toEqual({ project: 'A', kind: 'chat', chat: 7 });
  expect(result.attentionCount).toBe(0);
});

it('distinguishes a known zero from unread, error, partial and missing snapshot coverage while keeping refreshing confirmed', () => {
  const input = modelInput();
  expect(workspaceModel(input)).toMatchObject({ attentionCount: 0, attentionComplete: true });
  expect(workspaceModel({ ...input, chats: { ...input.chats, fresh: false, phase: 'refreshing', confirmed: true } }))
    .toMatchObject({ attentionCount: 0, attentionComplete: true });
  for (const patch of [{ chats: { phase: 'unread' as const, fresh: false } }, { visible: false },
    { chats: { ...input.chats, fresh: false, phase: 'error' as const, error: 'offline', confirmed: false } },
    { chats: { ...input.chats, fresh: false, phase: 'refreshing' as const, confirmed: false } },
    { chats: ready({ chats: [], projects: [{ id: 'A' }, { id: 'B', error: 'offline' }], partial: true }) }, { sources: {} }]) {
    expect(workspaceModel({ ...input, ...patch })).toMatchObject({ attentionCount: 0, attentionComplete: false });
  }
});

it('does not synthesize open state for a chat-only Goal, and uses SSE decisions before list arrival', () => {
  const input = modelInput(); input.chats.data!.chats.push({ project: 'A', id: 7, goal: 'g', title: 'G' });
  const goalTarget = { project: 'A', kind: 'goal', goal: 'g' };
  // A's live data was read and has no open g, so g ended: not unresolved.
  const ended = workspaceModel(input);
  expect(ended.unresolved).toEqual([]);
  expect(ended.endedUnread.map(item => item.target)).toEqual([goalTarget]);
  // Reading A's finished heads gives g a row, which moves it to recent.
  const heads = workspaceModel({ ...input, finished: { A: { heads: ready({ goals: [{ id: 'g', status: 'done' }] }),
    history: ready({ groups: [], page: 1, total: 0, projects: [{ id: 'A' }] }) } } });
  expect(heads.endedUnread).toEqual([]);
  expect([...heads.recent, ...heads.unknownRecent].map(item => item.target)).toEqual([goalTarget]);
  // Without A's live data (unread or failed) the Goal state is truly unknown.
  for (const patch of [{ sources: { B: {} } }, { projects: [{ id: 'A', error: 'offline' }, { id: 'B' }] }]) {
    const unknown = workspaceModel({ ...input, ...patch });
    expect(unknown.endedUnread).toEqual([]);
    expect(unknown.unresolved.map(item => item.target)).toEqual([goalTarget]);
  }
  input.sources = { A: { goals: [], design_choices: [7] }, B: {} };
  expect(workspaceModel(input).attention[0].target).toEqual({ project: 'A', kind: 'goal', goal: 'g' });
  expect(workspaceModel({ ...input, chats: { phase: 'unread', fresh: false } }).attention[0].target).toEqual({ project: 'A', kind: 'chat', chat: 7 });
});

it('does not treat a question on a done or closed Task as a reply obligation', () => {
  const input = modelInput();
  input.sources = { A: { goals: [], tasks: [
    { id: 'done', goal: 'g', status: 'done', human_questions: [{ seq: 1 }] },
    { id: 'closed', goal: 'h', status: 'blocked', closed: true, human_questions: [{ seq: 2 }] },
    { id: 'prefix', goal: 'i', status: 'blocked', blocked_reason: 'closed: fixture', human_questions: [{ seq: 3 }] },
    { id: 'open', goal: 'j', status: 'blocked', human_questions: [{ seq: 4 }] },
  ] }, B: {} };
  expect(workspaceModel(input).attention.map(item => item.target)).toEqual([{ project: 'A', kind: 'goal', goal: 'j' }]);
});

it('separates per-source pending loading from source failures across registry, snapshots and chats', () => {
  const baseInput = modelInput();
  expect(workspaceModel(baseInput)).toMatchObject({ loading: false, failed: false });
  expect(workspaceModel({ ...baseInput, registryPending: true })).toMatchObject({ loading: true, failed: false });
  expect(workspaceModel({ ...baseInput, sources: { A: { goals: [], tasks: [] } } })).toMatchObject({ loading: true, failed: false });
  expect(workspaceModel({ ...baseInput, sources: { A: { goals: [], tasks: [] } }, streamErrors: { B: true } }))
    .toMatchObject({ loading: false, failed: true });
  expect(workspaceModel({ ...baseInput, project: 'A', sources: { A: { goals: [], tasks: [] } }, streamErrors: { B: true } }))
    .toMatchObject({ loading: false, failed: false });
  expect(workspaceModel({ ...baseInput, projects: [], sources: {}, chats: { phase: 'unread', fresh: false }, currentProject: '', primaryStreamError: true }))
    .toMatchObject({ loading: false, failed: true });
  expect(workspaceModel({ ...baseInput, projects: [{ id: 'A' }, { id: 'B', name: 'Beta', error: 'broken' }] }))
    .toMatchObject({ loading: false, failed: true, failureDetail: 'Beta: broken' });
  expect(workspaceModel({ ...baseInput, projects: [{ id: 'A' }, { id: 'B', error: 'broken' }] }))
    .toMatchObject({ loading: false, failed: true, failureDetail: 'B: broken' });
  expect(workspaceModel({
    ...baseInput,
    projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }],
    chats: ready({
      chats: [],
      partial: true,
      registry_error: 'registry offline',
      projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta', error: 'database unavailable' }],
    }),
  })).toMatchObject({ loading: false, failed: true, failureDetail: 'registry offline · Beta: database unavailable' });
  expect(workspaceModel({ ...baseInput, chats: { phase: 'loading', fresh: false, confirmed: false, error: 'chats offline' } }))
    .toMatchObject({ loading: false, failed: true, failureDetail: 'chats offline' });
  expect(workspaceModel({ ...baseInput, chats: { ...baseInput.chats, phase: 'refreshing', fresh: false, confirmed: false, error: 'refresh offline' } }))
    .toMatchObject({ loading: false, failed: true, failureDetail: 'refresh offline' });
  expect(workspaceModel({ ...baseInput, chats: { ...baseInput.chats, phase: 'refreshing', fresh: false, confirmed: false } }))
    .toMatchObject({ loading: false, failed: true });
  // Single-project view must fail (not stay loading) when /api/design omits the selected source with registry_error/partial.
  expect(workspaceModel({
    ...baseInput,
    project: 'B',
    projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }],
    chats: ready({ chats: [], partial: true, registry_error: 'registry offline', projects: [{ id: 'A', name: 'Alpha' }] }),
  })).toMatchObject({ loading: false, failed: true, failureDetail: 'registry offline', attentionComplete: false });
  // Single-project view ignores unrelated partial errors when its own source is covered.
  expect(workspaceModel({
    ...baseInput,
    project: 'B',
    projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }],
    chats: ready({ chats: [], partial: true, projects: [{ id: 'A', name: 'Alpha', error: 'A down' }, { id: 'B', name: 'Beta' }] }),
  })).toMatchObject({ loading: false, failed: false, failureDetail: '' });
});

it('merges project prefixes from registry, knownProjects, /api/design projects, and /api/project-done history projects', () => {
  const input = modelInput();
  input.projects = [{ id: 'A', name: 'Work' }];
  input.knownProjects = [{ id: 'B', name: 'App', prefix: 'AW' }];
  input.chats = ready({ chats: [], projects: [{ id: 'A', name: 'Work', prefix: 'WM' }, { id: 'C', name: 'Core', prefix: 'CR' }] });
  input.finished = {
    D: {
      heads: ready({ goals: [] }),
      history: ready({ groups: [], page: 1, total: 0, projects: [{ id: 'D', name: 'Done', prefix: 'DN' }] }),
    },
  };
  const result = workspaceModel(input);
  expect(result.projects).toEqual([
    { id: 'A', name: 'Work', prefix: 'WM' },
    { id: 'B', name: 'App', prefix: 'AW' },
    { id: 'C', name: 'Core', prefix: 'CR' },
    { id: 'D', name: 'Done', prefix: 'DN' },
  ]);
});
