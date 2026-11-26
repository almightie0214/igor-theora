import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { WorkspaceScreen } from '../workspace/WorkspaceScreen';
import { head, screenFixture, task } from '../workspace/screen-fixture';
import { readFixture } from '../workspace/test-harness';
import { ChatStreamContext } from './LiveResponse';
import { ChatTestStream, streamEvent } from './test-helpers';

beforeEach(() => { localStorage.clear(); history.replaceState({}, '', '/design/8?project=A&source=B'); window.innerWidth = 1000; });
function workspaceFixture() {
  const f = screenFixture(), streams: ChatTestStream[] = [];
  const turn = { id: 70, run_id: 700, delivery: 'running', created_at: '2026-01-01T00:00:00Z' };
  f.details.B.turns = [turn]; f.details.A.turns = [turn];
  const create = (path: string) => { const stream = new ChatTestStream(path); streams.push(stream); return stream; };
  f.mount(<><ChatStreamContext value={create}><WorkspaceScreen /></ChatStreamContext></>);
  return { ...f, streams };
}
it('uses the existing workspace route/detail owner and closes/reconnects on tab, document and same-id source changes', async () => {
  const f = workspaceFixture(), user = userEvent.setup();
  await screen.findByRole('heading', { name: 'B conversation' });
  expect(f.calls.filter(call => call.path.startsWith('/api/design/8')).map(call => call.path)).toEqual(['/api/design/8?project=B']);
  expect(f.streams).toHaveLength(1); expect(f.streams[0].path).toContain('project=B');
  act(() => f.streams[0].emit('snapshot', 5, { chat: 8, turn: 70, run: 700, items: [streamEvent(5, 'end', 'live B')] }));
  await user.click(screen.getByRole('tab', { name: '진행' }));
  expect(f.streams[0].closed).toBe(true);
  const detailReads = () => f.calls.filter(call => call.path.startsWith('/api/design/8'));
  expect(detailReads()).toHaveLength(1);
  await user.click(screen.getByRole('tab', { name: '대화' }));
  expect(f.streams).toHaveLength(2); expect(f.streams[1].path).toContain('after=5');
  act(() => f.store.setVisible(false)); expect(f.streams[1].closed).toBe(true);
  const reads = f.calls.length;
  act(() => f.store.tables({ project: 'B', tables: ['design_turns'] })); expect(f.calls).toHaveLength(reads);
  act(() => f.store.setVisible(true));
  await waitFor(() => expect(detailReads()).toHaveLength(2));
  expect(f.streams).toHaveLength(3); expect(f.streams[2].path).toContain('after=5');
  // A foreign notification refreshes the list, never B's detail or stream.
  act(() => f.store.tables({ project: 'A', tables: ['design_turns'] }));
  await waitFor(() => expect(detailReads()).toHaveLength(2)); expect(f.streams).toHaveLength(3);
  act(() => { history.pushState({}, '', '/design/8?project=B&source=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('heading', { name: 'A conversation' });
  expect(f.streams[2].closed).toBe(true); expect(f.streams.at(-1)?.path).toContain('project=A');
  expect(f.streams.at(-1)?.path).toContain('after=0');
});
it('phone Back to the list disconnects hidden conversation work, and reselecting returns to the same Goal conversation tab', async () => {
  window.innerWidth = 390;
  const f = workspaceFixture(), user = userEvent.setup();
  await screen.findByRole('heading', { name: 'B conversation' }); expect(f.streams).toHaveLength(1);
  await user.click(screen.getByRole('button', { name: '뒤로' })); expect(f.streams[0].closed).toBe(true);
  const list = screen.getByRole('region', { name: 'Goal 목록' });
  expect(screen.queryByRole('region', { name: '내용' })).toBeNull();
  const opener = within(list).getByRole('button', { name: /A g/ });
  await user.click(opener); // Selecting a Goal defaults to Progress, not an implicit chat switch.
  await screen.findByRole('button', { name: 'A g t' }); expect(f.streams).toHaveLength(1);
  await user.click(screen.getByRole('tab', { name: '대화' }));
  await waitFor(() => expect(f.streams).toHaveLength(2));
  expect(f.streams[1].path).toContain('project=A');
});
it('empty Goal view never creates a conversation', async () => {
  history.replaceState({}, '', '/goal/h?project=A'); window.innerWidth = 1440;
  const f = screenFixture(); f.mount();
  await screen.findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  expect(f.writes.calls).toHaveLength(0); expect(f.calls.some(call => call.path.startsWith('/api/design/8'))).toBe(false);
});
it('renders an injected detail transport failure through the approved workspace seat', async () => {
  history.replaceState({}, '', '/design/99?source=B');
  const f = readFixture(async path => path.startsWith('/api/design/99') ? Response.json({ error: 'detail offline' }, { status: 500 })
    : Response.json({ chats: [{ id: 99, project: 'B', title: 'Offline room' }], projects: [{ id: 'A' }, { id: 'B' }] }));
  render(<WorkspaceScreen />, { wrapper: f.SummaryWrapper });
  const pane = await screen.findByRole('region', { name: 'Goal 대화' });
  await within(pane).findByText('detail offline');
});
it('retries a failed /design/read on the next tables-driven detail draw and stays quiet while hidden', async () => {
  history.replaceState({}, '', '/design/8?project=A&source=B');
  let failRead = true;
  const readPosts: { path: string; body: unknown }[] = [];
  const f = readFixture(async (path, init) => {
    const url = String(path);
    if (url.startsWith('/design/read')) {
      readPosts.push({ path: url, body: init?.body ? JSON.parse(String(init.body)) : null });
      return failRead ? Response.json({ error: 'read failed' }, { status: 500 }) : Response.json({ chat: 8, read: 1 });
    }
    if (url.startsWith('/api/design/8')) {
      return Response.json({
        chat: { id: 8, project: 'B', title: 'B room' }, drafts: [],
        turns: [{ id: 70, text: 'q', created_at: '2026-01-01T00:00:00Z', answer: 'a', answered_at: '2026-01-01T00:01:00Z', delivery: 'done', unread: true }],
      });
    }
    return Response.json({ chats: [{ id: 8, project: 'B', title: 'B room' }], projects: [{ id: 'A' }, { id: 'B' }] });
  });
  f.store.setVisible(false);
  render(<WorkspaceScreen />, { wrapper: f.SummaryWrapper });
  expect(readPosts).toEqual([]);
  act(() => f.store.setVisible(true));
  await waitFor(() => expect(readPosts).toEqual([{ path: '/design/read?project=B', body: { chat: 8, turns: [70] } }]));
  failRead = false;
  act(() => f.store.tables({ project: 'B', tables: ['design_turns'] }));
  await waitFor(() => expect(readPosts).toHaveLength(2));
  expect(readPosts[1]).toEqual({ path: '/design/read?project=B', body: { chat: 8, turns: [70] } });
});

it.each([1440, 390])('replying to a question card at width %i shows chat, focuses the composer, and scrolls to that question turn', async width => {
  window.innerWidth = width;
  history.replaceState({}, '', '/goal/g?project=A');
  const f = screenFixture(), user = userEvent.setup();
  const question = { seq: 6, summary: 'Choose destination', instruction: 'Keep project', reason: '', run: 1, at: '' };
  f.tasks['A/g'] = [{ ...task(), human_questions: [question] }];
  f.seed('A', { goals: [head()], tasks: f.tasks['A/g'] });
  f.details.A.turns = [
    { id: 1, text: 'earlier', answer: 'earlier answer', delivery: 'done', created_at: '2026-10-17T01:00:00Z', answered_at: '2026-10-17T01:00:05Z' } as unknown as typeof f.details.A.turns[number],
    { id: 20, kind: 'task_question', task_question_seq: 6, answer: 'Choose destination', created_at: '2026-10-17T01:01:00Z', answered_at: '2026-10-17T01:01:00Z' } as unknown as typeof f.details.A.turns[number],
    { id: 21, text: 'later', answer: 'later answer', delivery: 'done', created_at: '2026-10-17T01:02:00Z', answered_at: '2026-10-17T01:02:05Z' } as unknown as typeof f.details.A.turns[number],
  ];
  f.mount();

  const card = await screen.findByRole('region', { name: '질문 #6' });
  const questionNode = await waitFor(() => {
    const node = document.querySelector('[data-reading-key="turn:20"]');
    expect(node).toBeTruthy();
    return node as HTMLElement;
  });
  let scrolled: ScrollIntoViewOptions | boolean | undefined;
  questionNode.scrollIntoView = (arg?: boolean | ScrollIntoViewOptions) => { scrolled = arg ?? true; };

  await user.click(within(card).getByRole('button', { name: '대화에서 답하기' }));

  const chatPane = screen.getByRole('region', { name: 'Goal 대화' });
  expect(chatPane.closest('[hidden],[inert]')).toBeNull();
  const composer = screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(composer.disabled).toBe(false));
  await waitFor(() => expect(document.activeElement).toBe(composer));
  expect(scrolled).toEqual({ block: 'center' });
});

it('keeps Goal address, DOM identity, assistant profile, model picker, and single /api/settings read on first Goal message send', async () => {
  window.innerWidth = 1440;
  history.replaceState({}, '', '/goal/h?project=A');
  const f = screenFixture({
    roles: { reviewer: [{ provider: 'codex', model: 'Beta', effort: 'high' }] },
    models: { codex: [{ id: 'Beta', reasoning_efforts: ['high'], service_tiers: [] }] },
    assistant: { name: '나래', avatar: 'v7' },
  }), user = userEvent.setup();
  f.mount();

  await screen.findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  const progressNode = screen.getByRole('region', { name: 'Goal 진행' });
  const chatNode = screen.getByRole('region', { name: 'Goal 대화' });
  const header = within(chatNode).getByRole('banner');
  await waitFor(() => expect(within(header).getByText('나래')).toBeTruthy());
  expect(within(header).getByAltText('나래').getAttribute('src')).toBe('/api/assistant/avatar?v=v7');
  const picker = await within(chatNode).findByRole('button', { name: /^모델 codex\/Beta/ });
  const composer = screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(composer.disabled).toBe(false));
  const settingsCalls = () => f.calls.filter(call => call.path === '/api/settings');
  expect(settingsCalls()).toHaveLength(1);

  // Hold the detail read for the newly created chat 88 so we can verify immediate accepted rendering and no settings re-read.
  const detailGate = f.holdDetail();
  await user.type(composer, '첫 Goal 질문');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect(f.writes.calls[0].path).toBe('/design/send?project=A');
  expect(JSON.parse(String(f.writes.calls[0].init.body))).toMatchObject({ goal: 'h', text: '첫 Goal 질문' });

  await act(async () => f.writes.calls[0].reply({
    chat: 88, turn: 101,
    input: { id: 101, text: '첫 Goal 질문', created_at: '2026-10-17T01:00:00Z', delivery: 'ready' },
  }));

  // Address stays on the Goal, panes/picker never remount, assistant stays visible, and /api/settings is not re-requested.
  expect(location.pathname).toBe('/goal/h');
  expect(location.search).toBe('?project=A');
  expect(screen.getByRole('region', { name: 'Goal 진행' })).toBe(progressNode);
  expect(screen.getByRole('region', { name: 'Goal 대화' })).toBe(chatNode);
  expect(screen.getByRole('textbox', { name: '메시지 (32 KiB)' })).toBe(composer);
  expect(within(chatNode).getByRole('button', { name: /^모델 / })).toBe(picker);
  expect(within(header).getByText('나래')).toBeTruthy();
  expect(within(header).getByAltText('나래').getAttribute('src')).toBe('/api/assistant/avatar?v=v7');
  expect(within(chatNode).getAllByText('첫 Goal 질문')).toHaveLength(1);
  await waitFor(() => expect(f.calls.some(call => call.path === '/api/design/88?project=A')).toBe(true));
  expect(settingsCalls()).toHaveLength(1);

  await act(async () => detailGate.resolve(Response.json({
    chat: { id: 88, project: 'A', goal: 'h', title: 'A h' },
    drafts: [],
    turns: [{ id: 101, text: '첫 Goal 질문', created_at: '2026-10-17T01:00:00Z', delivery: 'running', run_id: 900 }],
  })));
  await waitFor(() => expect(within(chatNode).getAllByText('첫 Goal 질문')).toHaveLength(1));
  expect(within(chatNode).getByRole('button', { name: /^모델 / })).toBe(picker);
  expect(within(header).getByText('나래')).toBeTruthy();
  expect(settingsCalls()).toHaveLength(1);
  expect(location.pathname).toBe('/goal/h');
});
