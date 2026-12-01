import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../app/language';
import { followInternalLink } from '../../app/navigation';
import { deferred } from '../../data/test-helpers';
import { readFixture, ready } from '../workspace/test-harness';
import { HeaderBarSlot, HeaderToolsProvider } from '../../header/HeaderTools';
import { ChatPane } from './ChatPane';
import { ChatStreamContext } from './LiveResponse';
import { ChatTestStream, streamEvent } from './test-helpers';
import type { ChatRead } from './types';
import { useGoalTasks } from './useGoalTasks';

beforeEach(() => {
  applyLanguage({ langCode: 'ko', languages: [], t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])) });
});
afterEach(() => {
  applyLanguage({ langCode: 'ko', languages: [], t: id => id });
});

it('shows what the designer said on the way above the answer, live and saved, and copies only the answer', async () => {
  const f = readFixture(async () => Response.json({})), sources: ChatTestStream[] = [], user = userEvent.setup();
  const create = (path: string) => { const source = new ChatTestStream(path); sources.push(source); return source; };
  const chat = { id: 7, project: 'B', title: 'Room' };
  const running = { id: 70, run_id: 700, delivery: 'running', created_at: '2026-01-01T00:00:00Z' };
  const view = (turn: typeof running & { said?: string[]; answer?: string; answered_at?: string }) => <ChatStreamContext value={create}>
    <ChatPane target={{ kind: 'chat', chat: 7, project: 'B' }} chat={chat} detail={ready({ chat, drafts: [], turns: [turn] })} active attention={false} />
  </ChatStreamContext>;
  const mounted = render(view(running), { wrapper: f.Wrapper });
  act(() => sources[0].emit('snapshot', 1, { chat: 7, turn: 70, run: 700, items: [streamEvent(1, 'end', '카드를 읽습니다', 'say')] }));
  const provisional = screen.getByRole('region', { name: '실시간 응답 · 미확정' });
  expect(within(provisional).getByText('카드를 읽습니다').classList.contains('chat-said')).toBe(true);
  expect(within(provisional).queryByRole('button', { name: '복사' })).toBeNull();
  mounted.rerender(view({ ...running, delivery: 'done', said: ['카드를 읽습니다'], answer: '정리했습니다', answered_at: '2026-01-01T00:01:00Z' }));
  const said = screen.getByText('카드를 읽습니다').closest('.chat-said'), answer = screen.getByText('정리했습니다');
  expect(said && said.compareDocumentPosition(answer) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '복사' }));
  expect(await navigator.clipboard.readText()).toBe('정리했습니다');
});

it('keeps reply candidate identity/copy/focus across detail and SSE updates, separates commentary and provisional from saved content', async () => {
  const f = readFixture(async () => Response.json({})), sources: ChatTestStream[] = [], user = userEvent.setup();
  const create = (path: string) => { const source = new ChatTestStream(path); sources.push(source); return source; };
  const detail = { chat: { id: 7, project: 'B', title: 'Room' }, drafts: [],
    turns: [{
      id: 70, run_id: 700, delivery: 'running', created_at: '2026-01-01T00:00:00Z',
      asks: [{ run: 700, status: 'allow', request: { seq: 1, kind: 'write' as const, tool: 'edit_file', path: 'notes.md', bytes: 10 } }],
    }] };
  const view = (read: ChatRead = ready(detail), active = true) => <><ChatStreamContext value={create}>
    <ChatPane target={{ kind: 'chat', chat: 7, project: 'B' }} chat={detail.chat} detail={read} active={active} attention={false} />
  </ChatStreamContext></>;
  const mounted = render(view(), { wrapper: f.Wrapper });
  const id = { chat: 7, turn: 70, run: 700 };
  expect(sources).toHaveLength(1);
  act(() => sources[0].emit('snapshot', 1, { ...id, items: [streamEvent(1, 'end', '  first\n ')] }));
  const provisional = screen.getByRole('region', { name: '실시간 응답 · 미확정' });
  const candidate = screen.getByText('first'), copy = within(provisional).getByRole('button', { name: '복사' });
  copy.focus();
  act(() => sources[0].emit('update', 3, { ...id, events: [streamEvent(2, 'append', ' next '), streamEvent(3, 'begin', 'commentary only', 'commentary')] }));
  mounted.rerender(view(ready({ ...detail, chat: { ...detail.chat, title: 'Updated title' } })));
  expect(screen.getByText('first next')).toBe(candidate); expect(within(provisional).getByRole('button', { name: '복사' })).toBe(copy);
  expect(document.activeElement).toBe(copy); expect(screen.getByRole('button', { name: /생각 중/ }).textContent).toContain('commentary only');
  await user.click(copy); expect(await navigator.clipboard.readText()).toBe('  first\n  next ');
  expect(provisional.textContent).not.toContain('commentary only');
  expect(screen.getByText(/notes\.md/).compareDocumentPosition(provisional) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  const progressHead = screen.getByRole('button', { name: /생각 중/ });
  await user.click(progressHead); expect(progressHead.getAttribute('aria-expanded')).toBe('true');
  const input = screen.getByRole('textbox') as HTMLTextAreaElement;
  await waitFor(() => expect(input.disabled).toBe(false));
  await user.type(input, 'unsent'); input.focus(); input.setSelectionRange(1, 3); fireEvent.select(input);
  mounted.rerender(view(ready(detail), false)); expect(sources[0].closed).toBe(true);
  sources[0].emit('update', 20, { ...id, events: [streamEvent(20, 'append', 'late')] });
  mounted.rerender(view(ready(detail)));
  expect(sources[1].path).toContain('after=3'); expect(screen.getByRole('textbox')).toBe(input);
  expect([input.value, input.selectionStart, input.selectionEnd]).toEqual(['unsent', 1, 3]);
  act(() => sources[1].emit('terminal', 4, { chat: { id: 7 }, turns: [{ id: 70 }] }));
  expect(within(provisional).queryByRole('button', { name: '복사' })).toBeNull(); expect(screen.queryByText('first next')).toBeNull();
  expect(within(provisional).getByRole('status').textContent).toContain('저장 상태 확인 중');
  mounted.rerender(view({ ...ready(detail), phase: 'error', error: 'saved detail unavailable', fresh: false }));
  expect(screen.getByRole('alert').textContent).toContain('saved detail unavailable');
  mounted.rerender(view(ready({ ...detail, turns: [{ ...detail.turns[0], delivery: 'done', answer: 'Saved answer' }] })));
  expect(screen.getByText('Saved answer')).toBeTruthy(); expect(screen.queryByRole('region', { name: '실시간 응답 · 미확정' })).toBeNull();
  expect(screen.getByRole('button', { name: /동안 작업/ })).toBe(progressHead);
  expect(progressHead.getAttribute('aria-expanded')).toBe('true');
  expect(sources).toHaveLength(2);
});
it('uses graph Task rows for completion and source inbox failure choices without requests, removing dismissed failures but not transcript input', async () => {
  const f = readFixture(), at = '2026-01-01T00:02:00Z', user = userEvent.setup();
  const failure = { kind: 'failure_choice', key: 'failed:7', goal: 'g', task: 't', task_title: 'Task', text: 'gate failure — retry', run: 7, at };
  f.seed('A', { inbox: [{ ...failure, text: 'wrong source' }] });
  f.seed('B', { tasks: [], graph_tasks: [{ id: 'done', goal: 'g', status: 'done', title: 'Merged Task', updated_at: at }],
    inbox: [failure, { ...failure, key: 'other', goal: 'h', text: 'wrong Goal' }] });
  function PaneWithRows() {
    const target = { kind: 'goal' as const, goal: 'g', project: 'B' }, goalTasks = useGoalTasks(target, false);
    return <ChatPane target={target} goalTasks={goalTasks} detail={ready({ chat: { id: 8, project: 'B', title: 'Room', goal: 'g' }, turns: [], drafts: [] })}
      active attention={false} />;
  }
  render(<PaneWithRows />, { wrapper: f.Wrapper });
  expect(screen.getByRole('link', { name: 'gate failure — retry' }).getAttribute('href')).toBe('/task/g/t?source=B');
  expect(screen.getByRole('link', { name: /Merged Task/ })).toBeTruthy();
  expect(screen.queryByText('wrong source')).toBeNull(); expect(screen.queryByText('wrong Goal')).toBeNull();
  const input = screen.getByRole('textbox') as HTMLTextAreaElement;
  await waitFor(() => expect(input.disabled).toBe(false));
  await user.type(input, 'Keep me'); input.focus();
  act(() => f.store.rows({ source: 'B', inbox: [] }));
  expect(screen.queryByRole('link', { name: 'gate failure — retry' })).toBeNull();
  expect(screen.getByRole('textbox')).toBe(input); expect(document.activeElement).toBe(input); expect(input.value).toBe('Keep me');
  expect(f.requests.calls.filter(call => call.path !== '/api/settings')).toHaveLength(0);
});

it('displays assistant profile photo and name per answer from /api/settings with no extra request and no chat pane heading', async () => {
  window.innerWidth = 1200;
  const settingsCalls: string[] = [];
  let nextSettings: ReturnType<typeof deferred<Response>> | null = null;
  const f = readFixture(async path => {
    if (path === '/api/settings') {
      settingsCalls.push(path);
      if (nextSettings) return nextSettings.promise;
      return Response.json({ roles: {}, models: {}, assistant: { name: '나래', avatar: 'v7' } });
    }
    return Response.json({});
  });
  const detail = {
    chat: { id: 7, project: 'B', title: '프로필 대화' },
    drafts: [],
    turns: [
      { id: 1, text: '첫 질문', answer: '첫 답', delivery: 'done', created_at: '2026-10-17T01:00:00Z', answered_at: '2026-10-17T01:00:05Z' },
      { id: 2, text: '둘째 질문', answer: '둘째 답', delivery: 'done', created_at: '2026-10-17T01:01:00Z', answered_at: '2026-10-17T01:01:05Z' },
    ],
  };
  const mounted = render(<ChatPane target={{ kind: 'chat', chat: 7, project: 'B' }} chat={detail.chat} detail={ready(detail)} active attention={false} />, { wrapper: f.Wrapper });

  const answer = (id: number) => document.querySelector(`[data-message="${id}:answer"]`) as HTMLElement;
  await waitFor(() => expect(within(answer(1)).getByText('나래')).toBeTruthy());
  expect(screen.queryByRole('banner')).toBeNull();
  expect(within(screen.getByRole('region', { name: 'Goal 대화' })).queryByRole('heading')).toBeNull();

  for (const id of [1, 2]) {
    const avatars = within(answer(id)).getAllByRole('img', { name: '나래' });
    expect(avatars).toHaveLength(1);
    expect(avatars[0].querySelector('img')?.getAttribute('src')).toBe('/api/assistant/avatar?v=v7');
    expect(within(answer(id)).getByText('나래')).toBeTruthy();
  }
  expect(settingsCalls).toHaveLength(1);

  // Switching conversations retains the last confirmed assistant profile until the fresh response arrives.
  nextSettings = deferred<Response>();
  const other = { ...detail, chat: { id: 8, project: 'B', title: '다른 대화' } };
  mounted.rerender(<ChatPane target={{ kind: 'chat', chat: 8, project: 'B' }} chat={other.chat} detail={ready(other)} active attention={false} />);
  await waitFor(() => expect(settingsCalls).toHaveLength(2));
  expect(within(answer(1)).getByText('나래')).toBeTruthy();

  await act(async () => nextSettings!.resolve(Response.json({ roles: {}, models: {}, assistant: { name: '다온', avatar: 'v8' } })));
  await waitFor(() => expect(within(answer(1)).getByText('다온')).toBeTruthy());
  expect(within(answer(1)).getByRole('img', { name: '다온' }).querySelector('img')?.getAttribute('src')).toBe('/api/assistant/avatar?v=v8');
});

it('resolves theora:// project and Goal links across answer inline contexts and draft reader via shell context', async () => {
  history.replaceState({}, '', '/design/1?project=A&source=B');
  window.innerWidth = 1200;
  const user = userEvent.setup();
  const f = readFixture(async path => {
    if (path === '/api/settings') return Response.json({ roles: {}, models: {} });
    return Response.json({});
  });
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  f.seed('B', { project: { id: 'B', name: 'Beta' } });
  const same = 'theora://design/3';
  const answer = [
    `${same} theora://design/2?project=alpha theora://design/3?project=Beta theora://design/2?project=Gamma theora://tasks theora://done theora://goal/G-1`,
    `# ${same}`,
    `- ${same}\n  - ${same}`,
    `> ${same}`,
    `**${same}**`,
    `| ${same} | other |\n| --- | --- |\n| ${same} | cell |`,
  ].join('\n\n');
  const detail = {
    chat: { id: 1, project: 'B', title: 'B room', goal: 'G-9' },
    drafts: [{
      id: 'D-1', title: '초안', revision: 1, ready: false,
      body: {
        design: `${same} theora://design/2?project=alpha theora://goal/G-2`,
        tasks: [{ id: 'T-1', title: '작업', spec: 'theora://goal/G-3' }],
      },
    }],
    turns: [{ id: 10, text: '질문', answer, delivery: 'done', created_at: '2026-10-17T01:00:00Z', answered_at: '2026-10-17T01:00:05Z' }],
  };
  const route = { name: 'console', paths: [] as const, Screen: () => null };
  const follow = (event: MouseEvent) => followInternalLink(event, () => route, 'A');
  document.addEventListener('click', follow);
  try {
    render(
      // The Goal room's draft reader opens from the page header bar.
      <HeaderToolsProvider><HeaderBarSlot /><ChatPane target={{ kind: 'goal', goal: 'G-9', project: 'B' }} chat={detail.chat} detail={ready(detail)} active attention={false} /></HeaderToolsProvider>,
      { wrapper: f.Wrapper },
    );

    const answerNode = document.querySelector('[data-message="10:answer"]') as HTMLElement;
    for (const selector of ['[role="paragraph"]', 'h1', 'li', 'li li', 'blockquote', 'strong', 'thead', 'td']) {
      const el = answerNode.querySelector(selector);
      expect(el, selector).toBeTruthy();
      expect([...el!.querySelectorAll('a')].some(a => a.getAttribute('href') === '/design/3?source=B' && a.textContent === '대화 3'), selector).toBe(true);
    }
    expect(answerNode.querySelectorAll('a[href="/design/3?source=B"]')).toHaveLength(9);
    expect(within(answerNode).getByRole('link', { name: 'Alpha 대화 2' }).getAttribute('href')).toBe('/design/2?source=A');
    expect(within(answerNode).getByRole('link', { name: 'Task 보드' }).getAttribute('href')).toBe('/tasks?project=B');
    expect(within(answerNode).getByRole('link', { name: '작업 이력' }).getAttribute('href')).toBe('/done?project=B');
    expect(answerNode.textContent).toContain('theora://design/2?project=Gamma');
    expect([...answerNode.querySelectorAll('a')].some(a => a.getAttribute('href')?.includes('Gamma'))).toBe(false);

    // Clicking a Goal link in the answer opens that Goal workspace preserving source B.
    await user.click(within(answerNode).getByRole('link', { name: 'Goal G-1' }));
    expect(location.pathname).toBe('/goal/G-1');
    expect(new URLSearchParams(location.search).get('project')).toBe('A');
    expect(new URLSearchParams(location.search).get('source')).toBe('B');

    // Non-Goal theora:// link in the draft reader navigates via SPA, closes the modal, and never reopens on return.
    const origin = '/design/1?project=A&source=B';
    act(() => { history.pushState({}, '', origin); window.dispatchEvent(new PopStateEvent('popstate')); });
    await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
    const firstDialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
    expect(within(firstDialog).getByRole('link', { name: '대화 3' }).getAttribute('href')).toBe('/design/3?source=B');
    await user.click(within(firstDialog).getByRole('link', { name: 'Alpha 대화 2' }));
    expect(location.pathname).toBe('/design/2');
    expect(new URLSearchParams(location.search).get('source')).toBe('A');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());
    act(() => { history.pushState({}, '', origin); window.dispatchEvent(new PopStateEvent('popstate')); });
    expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull();

    // Clicking a same-address internal link inside the modal also closes it.
    act(() => { history.pushState({}, '', '/design/3?source=B&project=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
    await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
    const sameDialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
    await user.click(within(sameDialog).getByRole('link', { name: '대화 3' }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

    // Browser history navigation closes the modal permanently even after returning to the original URL.
    await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
    expect(screen.getByRole('dialog', { name: '초안 전체 보기' })).toBeTruthy();
    act(() => { history.pushState({}, '', '/tasks?project=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());
    act(() => { history.pushState({}, '', '/design/3?source=B&project=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
    expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull();

    // Clicking a Goal link in the draft reader navigates and closes the modal.
    await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
    const goalDialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
    await user.click(within(goalDialog).getByRole('link', { name: 'Goal G-2' }));
    expect(location.pathname).toBe('/goal/G-2');
    expect(new URLSearchParams(location.search).get('source')).toBe('B');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());
  } finally {
    document.removeEventListener('click', follow);
  }
});

it('retires standalone localBound chat after authoritative observation or 404 so subsequent Goal sends use goal', async () => {
  const user = userEvent.setup();
  const sends: { path: string; body: Record<string, unknown> }[] = [];
  let nextChat = 88;
  const f = readFixture(async (path, init) => {
    if (path === '/api/settings') {
      return Response.json({
        roles: { reviewer: [{ provider: 'codex', model: 'Beta', effort: 'high' }] },
        models: { codex: [{ id: 'Beta', reasoning_efforts: ['high'], service_tiers: [] }] },
      });
    }
    if (path.startsWith('/design/send') && init.method === 'POST') {
      const body = JSON.parse(String(init.body)) as Record<string, unknown>;
      sends.push({ path, body });
      const chat = nextChat;
      return Response.json({ chat, turn: sends.length, input: { id: sends.length, text: String(body.text ?? ''), created_at: '2026-10-17T01:00:00Z', delivery: 'done' } });
    }
    return Response.json({});
  });
  const target = { kind: 'goal' as const, goal: 'g-standalone', project: 'B' };
  const empty: ChatRead = { phase: 'unread', fresh: false };
  const mounted = render(<ChatPane target={target} detail={empty} active attention={false} />, { wrapper: f.Wrapper });

  const input = screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(input.disabled).toBe(false));
  await user.type(input, '첫 단독 전송');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(sends).toHaveLength(1));
  expect(sends[0].body).toMatchObject({ goal: 'g-standalone', text: '첫 단독 전송' });
  expect(sends[0].body).not.toHaveProperty('chat');

  // Authoritative detail observes chat 88 (retiring localBound), then chat 88 disappears.
  const detail88 = { chat: { id: 88, project: 'B', title: 'Goal room', goal: 'g-standalone' }, drafts: [], turns: [{ id: 1, text: '첫 단독 전송', answer: '답', delivery: 'done', created_at: '2026-10-17T01:00:00Z', answered_at: '2026-10-17T01:00:05Z' }] };
  mounted.rerender(<ChatPane target={target} chat={detail88.chat} detail={ready(detail88)} active attention={false} />);
  await screen.findByText('답');
  mounted.rerender(<ChatPane target={target} chat={undefined} detail={empty} active attention={false} />);
  await screen.findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');

  nextChat = 99;
  await user.type(input, '삭제 후 단독 전송');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(sends).toHaveLength(2));
  expect(sends[1].body).toMatchObject({ goal: 'g-standalone', text: '삭제 후 단독 전송' });
  expect(sends[1].body).not.toHaveProperty('chat');

  // Before observation, a 404 detail error also retires bound chat and unblocks sending with { goal }.
  mounted.rerender(<ChatPane target={target} chat={undefined} detail={{ phase: 'error', error: 'chat not found', errorKind: 'not-found', fresh: false }} active attention={false} />);
  mounted.rerender(<ChatPane target={target} chat={undefined} detail={empty} active attention={false} />);
  nextChat = 100;
  await user.type(input, '404 후 단독 전송');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(sends).toHaveLength(3));
  expect(sends[2].body).toMatchObject({ goal: 'g-standalone', text: '404 후 단독 전송' });
  expect(sends[2].body).not.toHaveProperty('chat');

  // Replacement by a newer chat ID (101) without observing 100 retires 100 and its accepted turn,
  // so deleting 101 returns to empty Goal state and sends { goal } instead of reviving 100.
  const detail101 = { chat: { id: 101, project: 'B', title: 'Goal room 101', goal: 'g-standalone' }, drafts: [], turns: [{ id: 9, text: '외부 질문', answer: '대체 101 답', delivery: 'done', created_at: '2026-10-17T02:00:00Z', answered_at: '2026-10-17T02:00:05Z' }] };
  mounted.rerender(<ChatPane target={target} chat={detail101.chat} detail={ready(detail101)} active attention={false} />);
  await screen.findByText('대체 101 답');
  expect(screen.queryByText('404 후 단독 전송')).toBeNull();
  mounted.rerender(<ChatPane target={target} chat={undefined} detail={empty} active attention={false} />);
  await screen.findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  nextChat = 102;
  await user.type(input, '101 삭제 후 단독 전송');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(sends).toHaveLength(4));
  expect(sends[3].body).toMatchObject({ goal: 'g-standalone', text: '101 삭제 후 단독 전송' });
  expect(sends[3].body).not.toHaveProperty('chat');
});
