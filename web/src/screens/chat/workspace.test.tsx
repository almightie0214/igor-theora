import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { HeaderBarSlot, HeaderToolsProvider } from '../../header/HeaderTools';
import { Shell } from '../../shell/Shell';
import { WorkspaceScreen } from '../workspace/WorkspaceScreen';
import { head, screenFixture, task } from '../workspace/screen-fixture';
import { readFixture } from '../workspace/test-harness';
import { ChatStreamContext } from './LiveResponse';
import { ChatTestStream, streamEvent } from './test-helpers';

/** Astryx menu rows act on a release under the pointer, which happy-dom cannot place; a row's click is what a release ends in. */
const choose = (row: HTMLElement) => act(() => { fireEvent.click(row); });
beforeEach(() => { localStorage.clear(); history.replaceState({}, '', '/design/8?project=A&source=B'); window.innerWidth = 1000; });
function workspaceFixture() {
  const f = screenFixture(), streams: ChatTestStream[] = [];
  const turn = { id: 70, run_id: 700, delivery: 'running', created_at: '2026-01-01T00:00:00Z' };
  f.details.B.turns = [turn]; f.details.A.turns = [turn];
  const create = (path: string) => { const stream = new ChatTestStream(path); streams.push(stream); return stream; };
  // The Goal room is titled by its Goal in the page header bar.
  f.mount(<HeaderToolsProvider><HeaderBarSlot /><ChatStreamContext value={create}><WorkspaceScreen /></ChatStreamContext></HeaderToolsProvider>);
  return { ...f, streams };
}
it('uses the existing workspace route/detail owner and closes/reconnects on tab, document and same-id source changes', async () => {
  const f = workspaceFixture(), user = userEvent.setup();
  await screen.findByRole('heading', { name: 'B g' });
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
  await screen.findByRole('heading', { name: 'A g' });
  expect(f.streams[2].closed).toBe(true); expect(f.streams.at(-1)?.path).toContain('project=A');
  expect(f.streams.at(-1)?.path).toContain('after=0');
});
it('phone Back to the list disconnects hidden conversation work, and reselecting returns to the same Goal conversation tab', async () => {
  window.innerWidth = 390;
  const f = workspaceFixture(), user = userEvent.setup();
  await screen.findByRole('heading', { name: 'B g' }); expect(f.streams).toHaveLength(1);
  await user.click(screen.getByRole('button', { name: '뒤로' })); expect(f.streams[0].closed).toBe(true);
  const list = screen.getByRole('region', { name: 'Goal 목록' });
  expect(screen.queryByRole('region', { name: '내용' })).toBeNull();
  const opener = within(list).getByRole('link', { name: /A g/ });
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

it('keeps Goal address, DOM identity, model picker, and single /api/settings read on first Goal message send', async () => {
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
  // The chat pane has no heading of its own (no assistant identity above the transcript).
  expect(within(chatNode).queryByRole('banner')).toBeNull();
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

  // Address stays on the Goal, panes/picker never remount, and /api/settings is not re-requested.
  expect(location.pathname).toBe('/goal/h');
  expect(location.search).toBe('?project=A');
  expect(screen.getByRole('region', { name: 'Goal 진행' })).toBe(progressNode);
  expect(screen.getByRole('region', { name: 'Goal 대화' })).toBe(chatNode);
  expect(screen.getByRole('textbox', { name: '메시지 (32 KiB)' })).toBe(composer);
  expect(within(chatNode).getByRole('button', { name: /^모델 / })).toBe(picker);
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
  expect(settingsCalls()).toHaveLength(1);
  expect(location.pathname).toBe('/goal/h');
});

it.each(['sse-delete', 'menu-delete'] as const)(
  'retires Goal bound chat on %s, returns to empty Goal state without 404, and opens a new Goal chat on next send',
  async mode => {
    window.innerWidth = 1440;
    history.replaceState({}, '', '/goal/h?project=A');
    const f = screenFixture({
      roles: { reviewer: [{ provider: 'codex', model: 'Beta', effort: 'high' }] },
      models: { codex: [{ id: 'Beta', reasoning_efforts: ['high'], service_tiers: [] }] },
    }), user = userEvent.setup();
    const initialChats = [f.details.A.chat, f.details.B.chat];
    const chat88 = { id: 88, project: 'A', goal: 'h', title: 'A h' };
    f.chatDetails['A/88'] = {
      chat: chat88,
      drafts: [],
      turns: [{ id: 101, text: '첫 질문', answer: '첫 답', delivery: 'done', created_at: '2026-10-17T01:00:00Z', answered_at: '2026-10-17T01:00:05Z' } as unknown as typeof f.details.A.turns[number]],
    };
    // The chat menu lives in the page header bar.
    f.mount(<HeaderToolsProvider><HeaderBarSlot /><Shell><WorkspaceScreen /></Shell></HeaderToolsProvider>);

    await screen.findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
    const chatNode = screen.getByRole('region', { name: 'Goal 대화' });
    const composer = within(chatNode).getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
    await waitFor(() => expect(composer.disabled).toBe(false));
    await within(chatNode).findByRole('button', { name: /^모델 codex\/Beta/ });

    // First send creates chat 88; /api/design catches up with chat 88 so boundChat retires to authoritative summary.
    await user.type(composer, '첫 질문');
    await user.click(within(chatNode).getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
    await waitFor(() => expect(f.writes.calls).toHaveLength(1));
    f.setChats([...initialChats, chat88]);
    await act(async () => f.writes.calls[0].reply({
      chat: 88, turn: 101,
      input: { id: 101, text: '첫 질문', created_at: '2026-10-17T01:00:00Z', delivery: 'done' },
    }));
    await within(chatNode).findByText('첫 답');

    // Delete chat 88 either remotely (SSE design_chats) or through the chat menu (preserving hidden WorkspaceArea).
    f.chatDetails['A/88'] = null;
    f.setChats(initialChats);
    const detailCalls = () => f.calls.filter(call => call.path === '/api/design/88?project=A').length;
    const listCalls = () => f.calls.filter(call => call.path === '/api/design').length;
    if (mode === 'sse-delete') {
      act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
    } else {
      await user.click(screen.getByRole('button', { name: '대화 메뉴' }));
      await choose(screen.getByRole('menuitem', { name: '삭제' }));
      const confirmBtn = within(screen.getByRole('dialog', { name: '대화 삭제' })).getByRole('button', { name: '삭제' });
      await user.click(confirmBtn);
      await waitFor(() => expect(f.writes.calls).toHaveLength(2));
      expect(f.writes.calls[1].path).toBe('/design/delete?project=A');
      await act(async () => f.writes.calls[1].reply({ chat: 88 }));
      await waitFor(() => expect(location.pathname).toBe('/design'));
      const listsBefore = listCalls();
      const detailsBeforeReturn = detailCalls();
      act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
      await waitFor(() => expect(listCalls()).toBeGreaterThan(listsBefore));
      act(() => { history.pushState({}, '', '/goal/h?project=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
      expect(detailCalls()).toBe(detailsBeforeReturn);
    }

    await within(chatNode).findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
    expect(within(chatNode).queryByRole('alert')).toBeNull();
    expect(within(chatNode).queryByText('첫 답')).toBeNull();
    const detailsAfterEmpty = detailCalls();
    act(() => f.store.tables({ project: 'A', tables: ['design_chats', 'design_turns'] }));
    await waitFor(() => expect(detailCalls()).toBe(detailsAfterEmpty));
    await within(chatNode).findByRole('button', { name: /^모델 codex\/Beta/ });

    // Next send must target { goal: 'h' } (never stale { chat: 88 }) and bind the newly created chat 99.
    const nextChat = { id: 99, project: 'A', goal: 'h', title: 'A h 새 대화' };
    f.chatDetails['A/99'] = {
      chat: nextChat,
      drafts: [],
      turns: [{ id: 201, text: '삭제 후 재전송', answer: '새 대화 답', delivery: 'done', created_at: '2026-10-17T02:00:00Z', answered_at: '2026-10-17T02:00:05Z' } as unknown as typeof f.details.A.turns[number]],
    };
    await user.type(composer, '삭제 후 재전송');
    await user.click(within(chatNode).getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
    const sendCalls = () => f.writes.calls.filter(call => call.path === '/design/send?project=A');
    await waitFor(() => expect(sendCalls()).toHaveLength(2));
    const body = JSON.parse(String(sendCalls()[1].init.body)) as Record<string, unknown>;
    expect(body).toMatchObject({ goal: 'h', text: '삭제 후 재전송', model: { provider: 'codex', model: 'Beta' } });
    expect(body).not.toHaveProperty('chat');

    f.setChats([...initialChats, nextChat]);
    await act(async () => sendCalls()[1].reply({
      chat: 99, turn: 201,
      input: { id: 201, text: '삭제 후 재전송', created_at: '2026-10-17T02:00:00Z', delivery: 'done' },
    }));
    await within(chatNode).findByText('새 대화 답');
  },
);

it('clears bound Goal chat and accepted turn when /api/design/<id> returns 404 before /api/design observes it', async () => {
  window.innerWidth = 1440;
  history.replaceState({}, '', '/goal/h?project=A');
  const f = screenFixture({
    roles: { reviewer: [{ provider: 'codex', model: 'Beta', effort: 'high' }] },
    models: { codex: [{ id: 'Beta', reasoning_efforts: ['high'], service_tiers: [] }] },
  }), user = userEvent.setup();
  f.chatDetails['A/88'] = null;
  f.mount();

  await screen.findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  const chatNode = screen.getByRole('region', { name: 'Goal 대화' });
  const composer = within(chatNode).getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(composer.disabled).toBe(false));

  // /api/design never lists chat 88, and /api/design/88 returns 404.
  await user.type(composer, '사라진 대화 첫 메시지');
  await user.click(within(chatNode).getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  await act(async () => f.writes.calls[0].reply({
    chat: 88, turn: 101,
    input: { id: 101, text: '사라진 대화 첫 메시지', created_at: '2026-10-17T01:00:00Z', delivery: 'ready' },
  }));

  await waitFor(() => expect(f.calls.some(call => call.path === '/api/design/88?project=A')).toBe(true));
  await within(chatNode).findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  expect(within(chatNode).queryByRole('alert')).toBeNull();
  expect(within(chatNode).queryByText('사라진 대화 첫 메시지')).toBeNull();

  // Composer is unblocked and sends { goal: 'h' } rather than the vanished chat 88.
  await user.type(composer, '다시 보내기');
  await user.click(within(chatNode).getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(2));
  const body = JSON.parse(String(f.writes.calls[1].init.body)) as Record<string, unknown>;
  expect(body).toMatchObject({ goal: 'h', text: '다시 보내기' });
  expect(body).not.toHaveProperty('chat');
});

it('retires bound Goal chat 88 when replaced by authoritative chat 99 before observation and never revives 88 after 99 is deleted', async () => {
  window.innerWidth = 1440;
  history.replaceState({}, '', '/goal/h?project=A');
  const f = screenFixture({
    roles: { reviewer: [{ provider: 'codex', model: 'Beta', effort: 'high' }] },
    models: { codex: [{ id: 'Beta', reasoning_efforts: ['high'], service_tiers: [] }] },
  }), user = userEvent.setup();
  const initialChats = [f.details.A.chat, f.details.B.chat];
  const chat99 = { id: 99, project: 'A', goal: 'h', title: 'A h 99' };
  f.chatDetails['A/88'] = null;
  f.chatDetails['A/99'] = {
    chat: chat99, drafts: [],
    turns: [{ id: 201, text: '다른 세션 질문', answer: '대체 대화 99 답', delivery: 'done', created_at: '2026-10-17T02:00:00Z', answered_at: '2026-10-17T02:00:05Z' } as unknown as typeof f.details.A.turns[number]],
  };
  f.mount();

  await screen.findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  const chatNode = screen.getByRole('region', { name: 'Goal 대화' });
  const composer = within(chatNode).getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(composer.disabled).toBe(false));

  // Send creates chat 88, but before /api/design observes 88 it is deleted and replaced by chat 99.
  await user.type(composer, '죽은 88 질문');
  await user.click(within(chatNode).getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  f.setChats([...initialChats, chat99]);
  await act(async () => f.writes.calls[0].reply({
    chat: 88, turn: 101,
    input: { id: 101, text: '죽은 88 질문', created_at: '2026-10-17T01:00:00Z', delivery: 'ready' },
  }));

  await within(chatNode).findByText('대체 대화 99 답');
  expect(within(chatNode).queryByText('죽은 88 질문')).toBeNull();
  const calls88BeforeDelete = f.calls.filter(call => call.path === '/api/design/88?project=A').length;

  // Deleting replacement chat 99 must return to empty Goal state without reviving chat 88.
  f.chatDetails['A/99'] = null;
  f.setChats(initialChats);
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));

  await within(chatNode).findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  expect(within(chatNode).queryByRole('alert')).toBeNull();
  expect(f.calls.filter(call => call.path === '/api/design/88?project=A')).toHaveLength(calls88BeforeDelete);

  await user.type(composer, '99 삭제 후 전송');
  await user.click(within(chatNode).getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(2));
  const body = JSON.parse(String(f.writes.calls[1].init.body)) as Record<string, unknown>;
  expect(body).toMatchObject({ goal: 'h', text: '99 삭제 후 전송' });
  expect(body).not.toHaveProperty('chat');
});

it('clears accepted turn and bound chat when Goal send, observation, and deletion occur while hidden in ReloadActivity', async () => {
  window.innerWidth = 1440;
  history.replaceState({}, '', '/goal/h?project=A');
  const f = screenFixture({
    roles: { reviewer: [{ provider: 'codex', model: 'Beta', effort: 'high' }] },
    models: { codex: [{ id: 'Beta', reasoning_efforts: ['high'], service_tiers: [] }] },
  }), user = userEvent.setup();
  const initialChats = [f.details.A.chat, f.details.B.chat];
  const chat88 = { id: 88, project: 'A', goal: 'h', title: 'A h' };
  f.chatDetails['A/88'] = null;
  f.mount();

  await screen.findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  const chatNode = screen.getByRole('region', { name: 'Goal 대화' });
  const composer = within(chatNode).getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(composer.disabled).toBe(false));

  // Start send on Goal h, then immediately switch to Goal g before the reply arrives so Goal h is hidden.
  await user.type(composer, '숨은 구간 질문');
  await user.click(within(chatNode).getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  act(() => { history.pushState({}, '', '/goal/g?project=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('heading', { name: 'A g' });

  // While Goal h's WorkspaceArea is hidden: send succeeds (chat 88), /api/design observes 88, then 88 is deleted.
  const listCalls = () => f.calls.filter(call => call.path === '/api/design').length;
  const listsBeforeObserve = listCalls();
  f.setChats([...initialChats, chat88]);
  await act(async () => f.writes.calls[0].reply({
    chat: 88, turn: 101,
    input: { id: 101, text: '숨은 구간 질문', created_at: '2026-10-17T01:00:00Z', delivery: 'ready' },
  }));
  await waitFor(() => expect(listCalls()).toBeGreaterThan(listsBeforeObserve));

  const listsBeforeDelete = listCalls();
  f.setChats(initialChats);
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
  await waitFor(() => expect(listCalls()).toBeGreaterThan(listsBeforeDelete));

  // Return to Goal h: empty state is shown, dead accepted turn is gone, zero 404 detail calls, and sending works.
  act(() => { history.pushState({}, '', '/goal/h?project=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await within(chatNode).findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  expect(within(chatNode).queryByText('숨은 구간 질문')).toBeNull();
  expect(within(chatNode).queryByRole('alert')).toBeNull();
  expect(f.calls.filter(call => call.path === '/api/design/88?project=A')).toHaveLength(0);

  await user.type(composer, '복귀 후 새 전송');
  await user.click(within(chatNode).getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(2));
  const body = JSON.parse(String(f.writes.calls[1].init.body)) as Record<string, unknown>;
  expect(body).toMatchObject({ goal: 'h', text: '복귀 후 새 전송' });
  expect(body).not.toHaveProperty('chat');
});

it('clears queue-edited accepted turn when its Goal chat is deleted before detail observes the new edit_version', async () => {
  window.innerWidth = 1440;
  history.replaceState({}, '', '/goal/h?project=A');
  const f = screenFixture({
    roles: { reviewer: [{ provider: 'codex', model: 'Beta', effort: 'high' }] },
    models: { codex: [{ id: 'Beta', reasoning_efforts: ['high'], service_tiers: [] }] },
  }), user = userEvent.setup();
  const initialChats = [f.details.A.chat, f.details.B.chat];
  const chat88 = { id: 88, project: 'A', goal: 'h', title: 'A h' };
  f.setChats([...initialChats, chat88]);
  f.chatDetails['A/88'] = {
    chat: chat88, drafts: [],
    turns: [
      { id: 101, text: '진행 중 질문', delivery: 'ready', created_at: '2026-10-17T01:00:00Z' },
      { id: 102, text: '대기 원문', delivery: 'queued', edit_version: 1, created_at: '2026-10-17T01:00:05Z' },
    ] as unknown as typeof f.details.A.turns,
  };
  f.mount();

  const chatNode = screen.getByRole('region', { name: 'Goal 대화' });
  await within(chatNode).findByText('대기 원문');
  const composer = within(chatNode).getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(composer.disabled).toBe(false));

  // Edit queued turn 102; /design/queue/edit returns edit_version 2 while /api/design/88 still holds old version 1.
  await user.click(within(chatNode).getByRole('button', { name: '수정' }));
  await waitFor(() => expect(composer.value).toBe('대기 원문'));
  await user.type(composer, ' 수정됨');
  await user.click(within(chatNode).getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect(f.writes.calls[0].path).toBe('/design/queue/edit?project=A');
  await act(async () => f.writes.calls[0].reply({
    turn: 102,
    input: { id: 102, text: '대기 원문 수정됨', delivery: 'queued', edit_version: 2, created_at: '2026-10-17T01:00:05Z' },
  }));
  await within(chatNode).findByText('대기 원문 수정됨');

  // Chat 88 is deleted before detail observes edit_version 2: edited accepted turn must clear and unblock sending.
  f.chatDetails['A/88'] = null;
  f.setChats(initialChats);
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));

  await within(chatNode).findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  expect(within(chatNode).queryByText('대기 원문 수정됨')).toBeNull();
  await user.type(composer, '편집 삭제 후 재전송');
  await user.click(within(chatNode).getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(2));
  const body = JSON.parse(String(f.writes.calls[1].init.body)) as Record<string, unknown>;
  expect(body).toMatchObject({ goal: 'h', text: '편집 삭제 후 재전송' });
  expect(body).not.toHaveProperty('chat');
});
