import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import { deferred, touchMedia } from '../../chat-files/test-helpers';
import { readFixture, ready } from '../../workspace/test-harness';
import { ChatPane } from '../ChatPane';
import { ChatStreamContext } from '../LiveResponse';
import { ChatTestStream, streamEvent } from '../test-helpers';
import type { ChatRead } from '../types';
import type { TranscriptDetail } from './types';

beforeEach(() => {
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

afterEach(() => {
  applyLanguage({ langCode: 'ko', languages: [], t: id => id });
});

it('wires ChatPane directly to TurnRow rendering', async () => {
  const user = userEvent.setup();
  const f = readFixture(async () => Response.json({ chat: 7, read: 1 }));
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  const detail: TranscriptDetail = {
    chat: { id: 7, project: 'A', title: 'Design room' },
    drafts: [],
    turns: [{
      id: 100,
      text: '기본 연결 질문',
      created_at: '2026-10-17T01:00:00Z',
      answer: '기본 연결 답변',
      answered_at: '2026-10-17T01:01:00Z',
      answered_model: 'codex/gpt-5',
      uncached: 100,
      cached: 50,
      output: 25,
      delivery: 'done',
    }],
  };
  render(
    <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={detail.chat}
      detail={ready(detail) as ChatRead} active attention={false} />,
    { wrapper: f.Wrapper },
  );

  expect(screen.getByText('기본 연결 질문')).toBeTruthy();
  expect(screen.getByText('기본 연결 답변')).toBeTruthy();
  const metaButton = screen.getByRole('button', { name: /모델·토큰/ });
  await user.click(metaButton);
  expect(screen.getByText(/codex\/gpt-5/)).toBeTruthy();
});

it('guards read marks against hiding, project mismatch, failures, and late responses across chat switches while keeping state', async () => {
  const user = userEvent.setup();
  const firstRead = deferred<Response>();
  const readCalls: { path: string; body: unknown }[] = [];
  const f = readFixture(async (path, init) => {
    const url = String(path);
    if (!url.startsWith('/design/read')) return Response.json({});
    readCalls.push({ path: url, body: init?.body ? JSON.parse(String(init.body)) : null });
    if (readCalls.length === 1) return firstRead.promise;
    return Response.json({ error: 'temporary' }, { status: 500 });
  });
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  f.seed('B', { project: { id: 'B', name: 'Beta' } });

  const detailA: TranscriptDetail = {
    chat: { id: 7, project: 'A', title: 'Room A' },
    drafts: [],
    turns: [{
      id: 1,
      text: 'A 질문',
      created_at: '2026-10-17T01:00:00Z',
      answer: 'A 답변',
      answered_at: '2026-10-17T01:01:00Z',
      answered_model: 'codex/gpt-5',
      delivery: 'done',
      unread: true,
    }],
  };
  const detailB: TranscriptDetail = {
    chat: { id: 8, project: 'B', title: 'Room B' },
    drafts: [],
    turns: [{
      id: 2,
      text: 'B 질문',
      created_at: '2026-10-17T02:00:00Z',
      answer: 'B 답변',
      answered_at: '2026-10-17T02:01:00Z',
      delivery: 'done',
      unread: true,
    }],
  };

  const renderPane = (target: { kind: 'chat'; chat: number; project: string }, detail: TranscriptDetail, active: boolean) => (
    <ChatPane target={target} chat={detail.chat} detail={ready(detail) as ChatRead} active={active} attention={false} />
  );

  // Hidden pane must not trigger /design/read.
  const view = render(renderPane({ kind: 'chat', chat: 7, project: 'A' }, detailA, false), { wrapper: f.Wrapper });
  expect(readCalls).toEqual([]);

  // Mismatched target project vs chat project must not trigger /design/read.
  view.rerender(renderPane({ kind: 'chat', chat: 7, project: 'B' }, detailA, true));
  expect(readCalls).toEqual([]);

  // Active matching chat sends /design/read once; opening meta & editing compose stay intact on rerender.
  view.rerender(renderPane({ kind: 'chat', chat: 7, project: 'A' }, detailA, true));
  await waitFor(() => expect(readCalls).toHaveLength(1));
  expect(readCalls[0]).toEqual({ path: '/design/read?project=A', body: { chat: 7, turns: [1] } });

  const metaBtn = screen.getByRole('button', { name: /모델·토큰/ });
  await user.click(metaBtn);
  expect(metaBtn.getAttribute('aria-expanded')).toBe('true');
  const compose = screen.getByRole('textbox') as HTMLTextAreaElement;
  await waitFor(() => expect(compose.disabled).toBe(false));
  await user.type(compose, 'keep draft');
  compose.focus();
  compose.setSelectionRange(1, 4);
  fireEvent.select(compose);

  // Rerender with updated detail title keeps folded meta, compose text, selection, and sends no duplicate read mark.
  view.rerender(renderPane({ kind: 'chat', chat: 7, project: 'A' }, { ...detailA, chat: { ...detailA.chat, title: 'Room A2' } }, true));
  expect(screen.getByRole('button', { name: /모델·토큰/ }).getAttribute('aria-expanded')).toBe('true');
  expect([compose.value, compose.selectionStart, compose.selectionEnd]).toEqual(['keep draft', 1, 4]);
  expect(readCalls).toHaveLength(1);

  // Switch to Room B while Room A's read mark is still in flight; Room B's read mark fails without error toast or retry loop.
  view.rerender(renderPane({ kind: 'chat', chat: 8, project: 'B' }, detailB, true));
  await waitFor(() => expect(readCalls).toHaveLength(2));
  expect(readCalls[1]).toEqual({ path: '/design/read?project=B', body: { chat: 8, turns: [2] } });

  // Late response from Room A does not affect Room B; rerender of Room B does not spam retries.
  await act(async () => { firstRead.resolve(Response.json({ chat: 7, read: 1 })); });
  view.rerender(renderPane({ kind: 'chat', chat: 8, project: 'B' }, { ...detailB, chat: { ...detailB.chat, title: 'Room B2' } }, true));
  expect(screen.getByText('B 답변')).toBeTruthy();
  expect(within(screen.getByRole('region', { name: '알림' })).queryByRole('alert')).toBeNull();
  expect(readCalls).toHaveLength(2);
});

it('preserves user bubble DOM and copy button focus when a turn transitions from no run_id to assigned run_id and done', () => {
  const f = readFixture();
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  const streams: ChatTestStream[] = [];
  const create = (path: string) => { const s = new ChatTestStream(path); streams.push(s); return s; };
  const baseChat = { id: 7, project: 'A', title: 'Run assign room' };
  const renderDetail = (detail: TranscriptDetail) => (
    <>
      <ChatStreamContext value={create}>
        <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={detail.chat}
          detail={ready(detail) as ChatRead} active attention={false} />
      </ChatStreamContext>
    </>
  );

  // Start as ready (no run_id) -> running (positive run_id assigned) -> done.
  const view = render(renderDetail({
    chat: baseChat,
    drafts: [],
    turns: [{ id: 50, text: '실행 배정 전 메시지', created_at: '2026-10-17T01:00:00Z', delivery: 'ready' }],
  }), { wrapper: f.Wrapper });

  const article = document.querySelector('[data-thread-turn="50"]') as HTMLElement;
  const copyButton = within(article).getByRole('button', { name: '복사' });
  copyButton.focus();
  expect(document.activeElement).toBe(copyButton);
  expect(streams).toHaveLength(0);

  // Engine assigns positive run_id and delivery='running'.
  view.rerender(renderDetail({
    chat: baseChat,
    drafts: [],
    turns: [{ id: 50, run_id: 700, text: '실행 배정 전 메시지', created_at: '2026-10-17T01:00:00Z', delivery: 'running' }],
  }));
  expect(streams).toHaveLength(1);
  expect(document.querySelector('[data-thread-turn="50"]')).toBe(article);
  expect(within(article).getByRole('button', { name: '복사' })).toBe(copyButton);
  expect(document.activeElement).toBe(copyButton);

  act(() => streams[0].emit('snapshot', 1, { chat: 7, turn: 50, run: 700, items: [streamEvent(1, 'end', '임시 답')] }));
  expect(document.activeElement).toBe(copyButton);

  // Saved answer arrives; user bubble and copy button remain mounted with focus intact.
  view.rerender(renderDetail({
    chat: baseChat,
    drafts: [],
    turns: [{
      id: 50,
      run_id: 700,
      text: '실행 배정 전 메시지',
      created_at: '2026-10-17T01:00:00Z',
      answer: '완료된 답변',
      answered_at: '2026-10-17T01:01:00Z',
      delivery: 'done',
    }],
  }));
  expect(within(article).getAllByRole('button', { name: '복사' })[0]).toBe(copyButton);
  expect(document.activeElement).toBe(copyButton);
  expect(within(article).getByText('완료된 답변')).toBeTruthy();
});

it.each([
  { delivery: 'queued' as const, touch: false },
  { delivery: 'steer' as const, touch: false },
  { delivery: 'queued' as const, touch: true },
  { delivery: 'steer' as const, touch: true },
])('keeps user bubble DOM, copy button focus, and latest copy across $delivery -> running (touch=$touch)', async ({ delivery, touch }) => {
  const restoreTouch = touchMedia(touch);
  try {
    const user = userEvent.setup();
    const f = readFixture();
    f.seed('A', { project: { id: 'A', name: 'Alpha' } });
    const streams: ChatTestStream[] = [];
    const create = (path: string) => { const s = new ChatTestStream(path); streams.push(s); return s; };
    const baseChat = { id: 7, project: 'A', title: 'Queue claim room' };
    const renderDetail = (detail: TranscriptDetail) => (
      <>
        <ChatStreamContext value={create}>
          <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={detail.chat}
            detail={ready(detail) as ChatRead} active attention={false} />
        </ChatStreamContext>
      </>
    );

    const view = render(renderDetail({
      chat: baseChat,
      drafts: [],
      turns: [
        { id: 49, run_id: 699, text: '앞 턴', created_at: '2026-10-17T01:00:00Z', delivery: 'running' },
        { id: 50, text: '대기 중 메시지', created_at: '2026-10-17T01:00:10Z', delivery },
      ],
    }), { wrapper: f.Wrapper });

    const article = document.querySelector('[data-thread-turn="50"]') as HTMLElement;
    const bubble = article.querySelector('.chat-bubble.mine') as HTMLElement;
    const copyButton = within(article).getByRole('button', { name: '복사' });
    if (touch) expect(within(article).getByRole('button', { name: '대기 메시지 동작' })).toBeTruthy();
    else expect(within(article).getByRole('group', { name: '대기 메시지 동작' })).toBeTruthy();
    copyButton.focus();
    expect(document.activeElement).toBe(copyButton);

    // Engine finishes turn 49 and claims queued/steer turn 50 as running with a positive run_id and latest text.
    view.rerender(renderDetail({
      chat: baseChat,
      drafts: [],
      turns: [
        { id: 49, run_id: 699, text: '앞 턴', created_at: '2026-10-17T01:00:00Z', answer: '완료', answered_at: '2026-10-17T01:00:20Z', delivery: 'done' },
        { id: 50, run_id: 700, text: '실행 시작된 최신 메시지', created_at: '2026-10-17T01:00:10Z', delivery: 'running' },
      ],
    }));

    expect(document.querySelector('[data-thread-turn="50"]')).toBe(article);
    expect(article.querySelector('.chat-bubble.mine')).toBe(bubble);
    expect(within(article).getByRole('button', { name: '복사' })).toBe(copyButton);
    expect(document.activeElement).toBe(copyButton);
    expect(within(article).queryByRole('group', { name: '대기 메시지 동작' })).toBeNull();
    expect(within(article).queryByRole('button', { name: '대기 메시지 동작' })).toBeNull();
    expect(within(article).getByRole('img', { name: '반영 중' })).toBeTruthy();
    await user.click(copyButton);
    expect(await navigator.clipboard.readText()).toBe('실행 시작된 최신 메시지');
  } finally {
    restoreTouch();
  }
});

it('handles two waiting turns independently with per-turn busy locks, status display, and failure recovery', async () => {
  const user = userEvent.setup();
  const pending = new Map<string, ReturnType<typeof deferred<Response>>>();
  const requests: { path: string; body: unknown }[] = [];
  const f = readFixture(async (path, init) => {
    const url = String(path);
    if (!url.startsWith('/design/queue/')) return Response.json([]);
    const body = init?.body ? JSON.parse(String(init.body)) as { turn: number } : { turn: 0 };
    requests.push({ path: url, body });
    const d = deferred<Response>();
    pending.set(`${url}#${body.turn}`, d);
    return d.promise;
  });
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  const detail: TranscriptDetail = {
    chat: { id: 7, project: 'A', title: 'Queue room' },
    drafts: [],
    turns: [
      { id: 40, run_id: 400, text: '실행 중 질문', created_at: '2026-10-17T01:00:00Z', delivery: 'running' },
      { id: 41, text: '첫 대기 질문', created_at: '2026-10-17T01:01:00Z', delivery: 'queued', edit_version: 2 },
      { id: 42, text: '둘째 대기 질문', created_at: '2026-10-17T01:02:00Z', delivery: 'queued', edit_version: 5 },
    ],
  };
  render(
    <>
      <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={detail.chat}
        detail={ready(detail) as ChatRead} active attention={false} />
    </>,
    { wrapper: f.Wrapper },
  );

  const turn41 = document.querySelector('[data-thread-turn="41"]') as HTMLElement;
  const turn42 = document.querySelector('[data-thread-turn="42"]') as HTMLElement;
  const steer41 = within(turn41).getByRole('button', { name: '끼어들기' }) as HTMLButtonElement;
  const cancel41 = within(turn41).getByRole('button', { name: '취소' }) as HTMLButtonElement;
  const steer42 = within(turn42).getByRole('button', { name: '끼어들기' }) as HTMLButtonElement;
  const cancel42 = within(turn42).getByRole('button', { name: '취소' }) as HTMLButtonElement;

  // Start promote on turn 41: turn 41 locks and shows status; turn 42 remains active.
  await user.click(steer41);
  expect(requests).toEqual([{ path: '/design/queue/now?project=A', body: { chat: 7, turn: 41, edit_version: 2 } }]);
  expect([steer41.disabled, cancel41.disabled]).toEqual([true, true]);
  expect(turn41.querySelector('[data-message="41:user"]')?.getAttribute('aria-busy')).toBe('true');
  expect(within(turn41).getByRole('status').textContent).toBe('요청 중…');
  expect([steer42.disabled, cancel42.disabled]).toEqual([false, false]);
  expect(within(turn42).queryByRole('status')).toBeNull();

  // Clicking cancel on turn 42 while turn 41 is in flight sends immediately and locks turn 42.
  await user.click(cancel42);
  expect(requests).toHaveLength(2);
  expect(requests[1]).toEqual({ path: '/design/queue/cancel?project=A', body: { chat: 7, turn: 42, edit_version: 5 } });
  expect([steer42.disabled, cancel42.disabled]).toEqual([true, true]);
  expect(within(turn42).getByRole('status').textContent).toBe('요청 중…');

  // Failing turn 41 unlocks turn 41 and reports the error while keeping turn 42 locked.
  await act(async () => {
    pending.get('/design/queue/now?project=A#41')?.resolve(
      new Response(JSON.stringify({ error: 'queue failed' }), { status: 500 }),
    );
  });
  await waitFor(() => expect(screen.getByText('queue failed')).toBeTruthy());
  expect([steer41.disabled, cancel41.disabled]).toEqual([false, false]);
  expect(within(turn41).queryByRole('status')).toBeNull();
  expect([steer42.disabled, cancel42.disabled]).toEqual([true, true]);
  expect(within(turn42).getByRole('status').textContent).toBe('요청 중…');

  // Resolving turn 42 unlocks turn 42 and invalidates design_turns for project A.
  await act(async () => {
    pending.get('/design/queue/cancel?project=A#42')?.resolve(Response.json({ input: { id: 42, delivery: 'cancelled' } }));
  });
  await waitFor(() => expect(cancel42.disabled).toBe(false));
  expect(within(turn42).queryByRole('status')).toBeNull();
  expect(f.store.getSnapshot().signals.A?.tables.design_turns).toBe(1);
});

it('isolates in-flight queue locks, completions, and errors across conversation switches', async () => {
  const user = userEvent.setup();
  const pending = new Map<string, ReturnType<typeof deferred<Response>>>();
  const requests: { path: string; body: unknown }[] = [];
  const f = readFixture(async (path, init) => {
    const url = String(path);
    if (!url.startsWith('/design/queue/')) return Response.json([]);
    const body = init?.body ? JSON.parse(String(init.body)) as { chat: number; turn: number } : { chat: 0, turn: 0 };
    requests.push({ path: url, body });
    const d = deferred<Response>();
    pending.set(`${url}#${body.chat}:${body.turn}`, d);
    return d.promise;
  });
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  f.seed('B', { project: { id: 'B', name: 'Beta' } });

  const detailA: TranscriptDetail = {
    chat: { id: 7, project: 'A', title: 'Room A' },
    drafts: [],
    turns: [
      { id: 40, run_id: 400, text: 'A 실행 중', created_at: '2026-10-17T01:00:00Z', delivery: 'running' },
      { id: 41, text: 'A 대기 1', created_at: '2026-10-17T01:01:00Z', delivery: 'queued', edit_version: 1 },
      { id: 42, text: 'A 대기 2', created_at: '2026-10-17T01:02:00Z', delivery: 'queued', edit_version: 1 },
    ],
  };
  const detailB: TranscriptDetail = {
    chat: { id: 8, project: 'B', title: 'Room B' },
    drafts: [],
    turns: [
      { id: 40, run_id: 500, text: 'B 실행 중', created_at: '2026-10-17T02:00:00Z', delivery: 'running' },
      { id: 41, text: 'B 대기 1', created_at: '2026-10-17T02:01:00Z', delivery: 'queued', edit_version: 3 },
    ],
  };
  const renderRoom = (project: string, detail: TranscriptDetail) => (
    <>
      <ChatPane target={{ kind: 'chat', chat: detail.chat.id, project }} chat={detail.chat}
        detail={ready(detail) as ChatRead} active attention={false} />
    </>
  );

  const view = render(renderRoom('A', detailA), { wrapper: f.Wrapper });
  const a41 = document.querySelector('[data-thread-turn="41"]') as HTMLElement;
  const a42 = document.querySelector('[data-thread-turn="42"]') as HTMLElement;
  await user.click(within(a41).getByRole('button', { name: '끼어들기' }));
  await user.click(within(a42).getByRole('button', { name: '취소' }));
  expect(requests).toHaveLength(2);

  // Switch to Room B (same turn id 41): B must not be locked and can act immediately.
  view.rerender(renderRoom('B', detailB));
  const b41 = document.querySelector('[data-thread-turn="41"]') as HTMLElement;
  const bCancel = within(b41).getByRole('button', { name: '취소' }) as HTMLButtonElement;
  expect(bCancel.disabled).toBe(false);
  expect(within(b41).queryByRole('status')).toBeNull();

  await user.click(bCancel);
  expect(requests[2]).toEqual({ path: '/design/queue/cancel?project=B', body: { chat: 8, turn: 41, edit_version: 3 } });
  expect(bCancel.disabled).toBe(true);
  expect(within(b41).getByRole('status').textContent).toBe('요청 중…');

  // Stale success (A:41) and stale failure (A:42) must not unlock B, reload tables, or leak errors into B.
  await act(async () => {
    pending.get('/design/queue/now?project=A#7:41')?.resolve(Response.json({ input: { id: 41, delivery: 'steer' } }));
    pending.get('/design/queue/cancel?project=A#7:42')?.resolve(
      new Response(JSON.stringify({ error: 'stale room A error' }), { status: 500 }),
    );
  });
  expect(bCancel.disabled).toBe(true);
  expect(within(b41).getByRole('status').textContent).toBe('요청 중…');
  expect(screen.queryByText('stale room A error')).toBeNull();
  expect(f.store.getSnapshot().signals.A?.tables.design_turns ?? 0).toBe(0);
  expect(f.store.getSnapshot().signals.B?.tables.design_turns ?? 0).toBe(0);

  // Returning to Room A while B:41 is still in flight keeps A unlocked (A requests already settled).
  view.rerender(renderRoom('A', detailA));
  const a41Again = document.querySelector('[data-thread-turn="41"]') as HTMLElement;
  expect((within(a41Again).getByRole('button', { name: '끼어들기' }) as HTMLButtonElement).disabled).toBe(false);

  // Returning to Room B while B:41 is still in flight preserves B:41's lock until it settles.
  view.rerender(renderRoom('B', detailB));
  const b41Again = document.querySelector('[data-thread-turn="41"]') as HTMLElement;
  expect((within(b41Again).getByRole('button', { name: '취소' }) as HTMLButtonElement).disabled).toBe(true);
  await act(async () => {
    pending.get('/design/queue/cancel?project=B#8:41')?.resolve(Response.json({ input: { id: 41, delivery: 'cancelled' } }));
  });
  await waitFor(() => expect((within(b41Again).getByRole('button', { name: '취소' }) as HTMLButtonElement).disabled).toBe(false));
  expect(f.store.getSnapshot().signals.B?.tables.design_turns).toBe(1);
});

it('disables default queue buttons when no valid chat id is available', () => {
  const f = readFixture();
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  const detail: TranscriptDetail = {
    chat: { id: 0, project: 'A', title: 'Unsaved' },
    drafts: [],
    turns: [
      { id: 40, run_id: 400, text: '실행 중', created_at: '2026-10-17T01:00:00Z', delivery: 'running' },
      { id: 41, text: '대기', created_at: '2026-10-17T01:01:00Z', delivery: 'queued' },
    ],
  };
  render(
    <>
      <ChatPane target={{ kind: 'goal', goal: 'g1', project: 'A' }} chat={detail.chat}
        detail={ready(detail) as ChatRead} active attention={false} />
    </>,
    { wrapper: f.Wrapper },
  );
  const turn41 = document.querySelector('[data-thread-turn="41"]') as HTMLElement;
  expect((within(turn41).getByRole('button', { name: '끼어들기' }) as HTMLButtonElement).disabled).toBe(true);
  expect((within(turn41).getByRole('button', { name: '수정' }) as HTMLButtonElement).disabled).toBe(true);
  expect((within(turn41).getByRole('button', { name: '취소' }) as HTMLButtonElement).disabled).toBe(true);
  expect(within(turn41).queryByRole('status')).toBeNull();
});

it('skips read marks while document is hidden, reads when visible, and retries a failed read mark on the next draw', async () => {
  let failRead = true;
  const readCalls: { path: string; body: unknown }[] = [];
  const f = readFixture(async (path, init) => {
    const url = String(path);
    if (!url.startsWith('/design/read')) return Response.json({});
    readCalls.push({ path: url, body: init?.body ? JSON.parse(String(init.body)) : null });
    if (failRead) return Response.json({ error: '읽음 저장 실패' }, { status: 500 });
    return Response.json({ chat: 7, read: 2 });
  });
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  const detail = (isUnread: boolean): TranscriptDetail => ({
    chat: { id: 7, project: 'A', title: 'Room' },
    drafts: [],
    turns: [
      { id: 70, text: '질문 70', created_at: '2026-10-17T01:00:00Z', answer: '첫 답', answered_at: '2026-10-17T01:01:00Z', delivery: 'done', unread: isUnread },
      { id: 71, text: '질문 71', created_at: '2026-10-17T01:02:00Z', error: '오류', answered_at: '2026-10-17T01:03:00Z', delivery: 'done', unread: isUnread },
    ],
  });
  const renderPane = (current: TranscriptDetail) => (
    <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={current.chat}
      detail={ready(current) as ChatRead} active attention={false} />
  );
  // Detail arriving while the tab is hidden must not post /design/read.
  f.store.setVisible(false);
  const view = render(renderPane(detail(true)), { wrapper: f.Wrapper });
  expect(readCalls).toEqual([]);
  // Becoming visible attempts /design/read once; failure produces no toast.
  act(() => { f.store.setVisible(true); });
  await waitFor(() => expect(readCalls).toEqual([{ path: '/design/read?project=A', body: { chat: 7, turns: [70, 71] } }]));
  expect(within(screen.getByRole('region', { name: '알림' })).queryByRole('alert')).toBeNull();
  // Next draw with fresh turns retries the failed /design/read once.
  failRead = false;
  view.rerender(renderPane(detail(true)));
  await waitFor(() => expect(readCalls).toHaveLength(2));
  expect(readCalls[1]).toEqual({ path: '/design/read?project=A', body: { chat: 7, turns: [70, 71] } });
  // After succeeding, a redundant draw with the same unread ids does not post again.
  view.rerender(renderPane(detail(true)));
  expect(readCalls).toHaveLength(2);
  // Once cleared by a read-clean draw, a later draw ending while hidden skips posting until visible again.
  view.rerender(renderPane(detail(false)));
  expect(readCalls).toHaveLength(2);
  act(() => { f.store.setVisible(false); });
  view.rerender(renderPane(detail(true)));
  expect(readCalls).toHaveLength(2);
  act(() => { f.store.setVisible(true); });
  await waitFor(() => expect(readCalls).toHaveLength(3));
  expect(readCalls[2]).toEqual({ path: '/design/read?project=A', body: { chat: 7, turns: [70, 71] } });
});

it('confirms running turn input as applied only after a non-checkpoint model_request and stops reading further event bodies', async () => {
  const eventCalls: string[] = [];
  const bodyReplies = new Map<string, ReturnType<typeof deferred<Response>>>();
  const f = readFixture(async path => {
    if (path.startsWith('/api/log/theora-designer/designer?event=')) {
      eventCalls.push(path);
      const gate = deferred<Response>();
      bodyReplies.set(path, gate);
      return gate.promise;
    }
    if (path.startsWith('/api/log/theora-designer/designer?after=0&run=700')) {
      return Response.json([{ run: 700, open: true, events: [{ seq: 10, kind: 'model_request' }] }]);
    }
    return Response.json({});
  });
  f.seed('A', { project: { id: 'A', name: 'Alpha' } });
  const detail: TranscriptDetail = {
    chat: { id: 7, project: 'A', title: 'Confirm room' },
    drafts: [],
    turns: [{ id: 50, run_id: 700, text: '실행 중 질문', created_at: '2026-10-17T01:00:00Z', delivery: 'running' }],
  };
  const view = render(
    <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={detail.chat} detail={ready(detail) as ChatRead} active attention={false} />,
    { wrapper: f.Wrapper },
  );

  // Starts as applying; reads seq 10 once.
  expect(screen.getByRole('img', { name: '반영 중' })).toBeTruthy();
  await waitFor(() => expect(eventCalls).toEqual(['/api/log/theora-designer/designer?event=10&project=A']));

  // Checkpoint summary request must NOT mark the turn applied.
  await act(async () => {
    bodyReplies.get('/api/log/theora-designer/designer?event=10&project=A')!.resolve(
      Response.json({ kind: 'model_request', text: 'system:\nrules\n\nuser:\n# 요약할 기록\nold turns' }),
    );
  });
  expect(screen.getByRole('img', { name: '반영 중' })).toBeTruthy();
  expect(screen.queryByRole('img', { name: '반영됨' })).toBeNull();

  // Pushing two more model_request events reads seq 11 first (never seq 12 in parallel).
  act(() => f.store.log({
    project: 'A', goal: 'theora-designer', task: 'designer', after: 12,
    runs: [{ run: 700, open: true, events: [{ seq: 11, kind: 'model_request' }, { seq: 12, kind: 'model_request' }] }],
  }));
  await waitFor(() => expect(eventCalls).toEqual([
    '/api/log/theora-designer/designer?event=10&project=A',
    '/api/log/theora-designer/designer?event=11&project=A',
  ]));

  // Non-checkpoint model_request flips delivery status to applied and prevents reading seq 12 or later events.
  await act(async () => {
    bodyReplies.get('/api/log/theora-designer/designer?event=11&project=A')!.resolve(
      Response.json({ kind: 'model_request', text: 'system:\nrules\n\nuser:\n실행 중 질문' }),
    );
  });
  await waitFor(() => expect(screen.getByRole('img', { name: '반영됨' })).toBeTruthy());
  expect(screen.queryByRole('img', { name: '반영 중' })).toBeNull();

  // Pushing seq 13 and rerendering triggers zero additional event body reads (total = checkpoints + 1 = 2).
  act(() => f.store.log({
    project: 'A', goal: 'theora-designer', task: 'designer', after: 13,
    runs: [{ run: 700, open: true, events: [{ seq: 13, kind: 'model_request' }] }],
  }));
  view.rerender(
    <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={{ ...detail.chat, title: 'Confirm room 2' }}
      detail={ready(detail) as ChatRead} active attention={false} />,
  );
  expect(eventCalls).toHaveLength(2);
});
