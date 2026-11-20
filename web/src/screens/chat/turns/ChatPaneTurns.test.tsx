import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import { ToastProvider } from '../../../parts/surfaces';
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

it('wires ChatPane default rendering without renderTurn and preserves explicit renderTurn injection', async () => {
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
  const view = render(
    <ToastProvider>
      <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={detail.chat}
        detail={ready(detail) as ChatRead} active attention={false} />
    </ToastProvider>,
    { wrapper: f.Wrapper },
  );

  expect(screen.getByText('기본 연결 질문')).toBeTruthy();
  expect(screen.getByText('기본 연결 답변')).toBeTruthy();
  const metaButton = screen.getByRole('button', { name: /모델·토큰/ });
  await user.click(metaButton);
  expect(screen.getByText(/codex\/gpt-5/)).toBeTruthy();

  // Explicit renderTurn injection continues to override the default turn renderer.
  view.rerender(
    <ToastProvider>
      <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={detail.chat}
        detail={ready(detail) as ChatRead} active attention={false}
        renderTurn={turn => <p data-injected={turn.id}>injected:{turn.text}</p>} />
    </ToastProvider>,
  );
  expect(screen.getByText('injected:기본 연결 질문')).toBeTruthy();
  expect(screen.queryByText('기본 연결 답변')).toBeNull();
});

it('guards read marks against hiding, project mismatch, failures, and late responses across chat switches while keeping state', async () => {
  const user = userEvent.setup();
  const firstRead = deferred<Response>();
  const readCalls: { path: string; body: unknown }[] = [];
  const f = readFixture(async (path, init) => {
    const url = String(path);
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
    <ToastProvider>
      <ChatPane target={target} chat={detail.chat} detail={ready(detail) as ChatRead} active={active} attention={false}
        compose={<textarea aria-label="Compose" defaultValue="keep draft" />} />
    </ToastProvider>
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
  const compose = screen.getByRole('textbox', { name: 'Compose' }) as HTMLTextAreaElement;
  compose.focus();
  compose.setSelectionRange(1, 4);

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
    <ToastProvider>
      <ChatStreamContext value={create}>
        <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={detail.chat}
          detail={ready(detail) as ChatRead} active attention={false} />
      </ChatStreamContext>
    </ToastProvider>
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
      <ToastProvider>
        <ChatStreamContext value={create}>
          <ChatPane target={{ kind: 'chat', chat: 7, project: 'A' }} chat={detail.chat}
            detail={ready(detail) as ChatRead} active attention={false} />
        </ChatStreamContext>
      </ToastProvider>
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
