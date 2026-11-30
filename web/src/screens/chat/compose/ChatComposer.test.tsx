import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { composeFixture, deferred } from './test-helpers';
import { composeKey } from './actions';
import { emptyDraft } from './storage';

const input = () => screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
const send = () => screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' });
const settings = () => Response.json({ roles: {}, models: {} });
it.each([200, 503])('guards IME and Ctrl+Enter, keeps Enter as newline and retains newer text/selection through SSE then HTTP %s', async status => {
  const held = deferred<Response>();
  const f = composeFixture(async (_path, init) => init.method === 'POST' ? held.promise : settings());
  const mounted = f.mount(), user = userEvent.setup(), node = input();
  await waitFor(() => expect(node.disabled).toBe(false));
  await user.type(node, '한글'); fireEvent.compositionStart(node);
  fireEvent.keyDown(node, { key: 'Enter', ctrlKey: true }); await user.click(send()); expect(f.writes()).toHaveLength(0);
  fireEvent.compositionEnd(node); await user.click(node); await user.keyboard('{Enter}'); expect(node.value).toBe('한글\n');
  await user.keyboard('{Control>}{Enter}{/Control}'); await waitFor(() => expect(f.writes()).toHaveLength(1));
  const request = f.writes()[0];
  expect(request).toMatchObject({ path: '/design/send?project=B', body: { chat: 7, text: '한글\n', mode: 'send', accepts_choices: true } });
  expect(request.body?.request_id).toBeTruthy(); await user.type(node, 'next'); node.setSelectionRange(1, 3);
  const turns = [{ id: 9, request_id: request.body?.request_id, text: '한글\n', answer: 'ok' }];
  mounted.update({ detail: { phase: 'ready', fresh: true, data: { ...f.props.detail.data!, turns } } });
  await act(async () => held.resolve(Response.json(status === 200 ? { chat: 7, turn: 9 } : { error: 'late failure' }, { status })));
  expect(input()).toBe(node); expect(node.value).toBe('next'); expect([node.selectionStart, node.selectionEnd]).toEqual([1, 3]);
  expect(screen.queryByRole('button', { name: '전송 결과 미확인 · 눌러서 다시 확인' })).toBeNull();
  expect(screen.getAllByText('한글')).toHaveLength(1); expect(f.writes()).toHaveLength(1);
  expect(node.getAttribute('aria-invalid')).not.toBe('true');
});
it('connects queued editing and queue commands to the existing transcript with one versioned request', async () => {
  const f = composeFixture(async (path, init) => init.method === 'POST' ? Response.json({ chat: 7, turn: 8, input: { id: 8, delivery: path.includes('/now') ? 'steer' : 'queued', edit_version: 5, text: 'changed' } }) : settings());
  const detail = { ...f.props.detail.data!, turns: [{ id: 8, delivery: 'queued', text: 'queued', edit_version: 4 }] };
  const mounted = f.mount({ detail: { phase: 'ready', fresh: true, data: detail } }), user = userEvent.setup();
  await waitFor(() => expect(input().disabled).toBe(false));
  await user.click(screen.getByRole('button', { name: '수정' })); expect(input().value).toBe('queued'); expect(document.activeElement).toBe(input());
  await user.click(screen.getByRole('button', { name: '수정 닫기' })); expect(input().value).toBe('queued');
  await user.clear(input()); await user.click(screen.getByRole('button', { name: '수정' }));
  mounted.update({ detail: { phase: 'ready', fresh: true, data: { ...detail, chat: { ...detail.chat, pending_choice: 6 } } } });
  expect(send().getAttribute('aria-disabled')).toBe('true');
  await user.click(send()); expect(f.writes()).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: '수정 닫기' })); expect(input().placeholder).toBe('글을 보내면 결정 카드가 닫힙니다');
  expect(send().getAttribute('aria-disabled')).not.toBe('true');
  mounted.update({ detail: { phase: 'ready', fresh: true, data: detail } });
  expect(input().placeholder).toBe('메시지');
  await user.clear(input()); await user.click(screen.getByRole('button', { name: '수정' })); await user.type(input(), ' changed'); await user.click(send());
  await waitFor(() => expect(f.writes()).toHaveLength(1));
  expect(f.writes()[0]).toMatchObject({ path: '/design/queue/edit?project=B', body: { turn: 8, edit_version: 4, text: 'queued changed' } });
  expect(f.writes()[0].body).not.toHaveProperty('mode');
  await waitFor(() => expect(input().value).toBe(''));
  expect((screen.getByRole('button', { name: '지금 보내기' }) as HTMLButtonElement).disabled).toBe(true);
  mounted.update({ detail: { phase: 'ready', fresh: true, data: { ...detail, turns: [{ ...detail.turns[0], edit_version: 5, text: 'queued changed' }] } } });
  await user.click(screen.getByRole('button', { name: '지금 보내기' }));
  await waitFor(() => expect(f.writes()).toHaveLength(2));
  expect(f.writes()[1]).toMatchObject({ path: '/design/queue/now?project=B', body: { chat: 7, turn: 8, edit_version: 5 } });
});
it('keeps a rejected local bubble until explicitly restored into an empty draft', async () => {
  const held = deferred<Response>(), arrived = deferred<void>();
  const f = composeFixture(async (_path, init) => { if (init.method !== 'POST') return settings(); arrived.resolve(); return held.promise; });
  f.mount(); const user = userEvent.setup(); await waitFor(() => expect(input().disabled).toBe(false));
  await user.type(input(), 'rejected'); await user.click(send()); await arrived.promise; await user.type(input(), 'newer');
  await act(async () => held.resolve(Response.json({ error: 'no model' }, { status: 400 })));
  const restore = await screen.findByRole('button', { name: '보내지 못함 · 눌러서 입력칸으로 되돌리기' });
  await user.click(restore); expect(input().value).toBe('newer'); expect(screen.getByText('rejected')).toBeTruthy();
  await user.clear(input()); await user.click(restore); await waitFor(() => expect(input().value).toBe('rejected'));
  expect(screen.queryByRole('button', { name: '보내지 못함 · 눌러서 입력칸으로 되돌리기' })).toBeNull(); expect(document.activeElement).toBe(input());
  expect(f.writes()).toHaveLength(1);
});
it('stops with two separate Esc presses, ignoring IME/repeats and waits for authoritative completion', async () => {
  const held = deferred<Response>(), f = composeFixture(async (_path, init) => init.method === 'POST' ? held.promise : settings());
  const detail = { ...f.props.detail.data!, turns: [{ id: 10, delivery: 'ready', text: 'running' }] };
  const mounted = f.mount({ detail: { phase: 'ready', fresh: true, data: detail } });
  await waitFor(() => expect(input().disabled).toBe(false));
  fireEvent.keyDown(input(), { key: 'Escape', isComposing: true }); fireEvent.keyDown(input(), { key: 'Escape', repeat: true }); expect(f.writes()).toHaveLength(0);
  fireEvent.keyDown(input(), { key: 'Escape' }); expect(screen.getByText('한 번 더 누르면 중지')).toBeTruthy(); fireEvent.keyDown(input(), { key: 'Escape' });
  expect(f.writes()).toEqual([{ path: '/design/stop?project=B', body: { chat: 7, turn: 10 } }]);
  expect(screen.getByRole('button', { name: '생성 정리 중' }).getAttribute('aria-busy')).toBe('true');
  await act(async () => held.resolve(Response.json({}))); expect(screen.getByRole('button', { name: '생성 정리 중' })).toBeTruthy();
  mounted.update({ detail: { phase: 'ready', fresh: true, data: { ...detail, turns: [{ id: 10, delivery: 'done', answer: 'stopped' }] } } });
  expect(send()).toBeTruthy();
});
it('keeps Activity-hidden attachment jobs registered for reload, blocks storage failure and restores on cancellation', async () => {
  const f = composeFixture(), user = userEvent.setup(), bytes = deferred<ArrayBuffer>();
  const key = composeKey(f.props.target, 7); f.storage.values.set(key, { ...emptyDraft(), text: 'saved' });
  const mounted = f.mount(); await waitFor(() => expect(input().value).toBe('saved')); const node = input();
  class ReadingFile extends File { arrayBuffer() { return bytes.promise; } }
  await user.upload(mounted.container.querySelector<HTMLInputElement>('input[type=file]')!, new ReadingFile(['file'], 'note.txt', { type: 'text/plain' }));
  mounted.hide(true); const calls = f.calls.length;
  await user.click(screen.getByRole('button', { name: 'Reload' })); expect(screen.queryByRole('dialog')).toBeNull(); expect(f.reloaded()).toBe(0);
  await act(async () => bytes.resolve(new TextEncoder().encode('file').buffer)); await screen.findByRole('dialog', { name: '새로고침' });
  expect(f.storage.values.get(key)?.files[0].name).toBe('note.txt'); expect(f.calls).toHaveLength(calls);
  await user.click(screen.getByRole('button', { name: '취소' })); mounted.hide(false);
  expect(input()).toBe(node); expect(node.value).toBe('saved'); expect(screen.getByRole('button', { name: 'note.txt 제거' })).toBeTruthy();
  mounted.hide(true); f.storage.fail = true; await user.click(screen.getByRole('button', { name: 'Reload' }));
  await screen.findByText('disk full'); expect(f.reloaded()).toBe(0); expect(screen.queryByRole('dialog')).toBeNull();
  mounted.hide(false); expect(input().value).toBe('saved');
});

it('shows the accepted turn immediately before detail arrives and keeps a single turn when authoritative detail catches up', async () => {
  const f = composeFixture(async (path, init) => {
    if (path.startsWith('/design/send') && init.method === 'POST') {
      const body = JSON.parse(String(init.body)) as { text: string };
      return Response.json({
        chat: 7, turn: 91,
        input: { id: 91, text: body.text, created_at: '2026-10-17T01:00:00Z', delivery: 'ready' },
      });
    }
    return settings();
  });
  const mounted = f.mount(), user = userEvent.setup();
  await waitFor(() => expect(input().disabled).toBe(false));
  await user.type(input(), '즉시 보일 메시지');
  await user.click(send());

  // Visible immediately after /design/send acceptance, before /api/design/7 updates turns.
  const immediateTurn = await waitFor(() => {
    const node = document.querySelector('[data-thread-turn="91"]');
    expect(node).toBeTruthy();
    return node as HTMLElement;
  });
  expect(screen.getAllByText('즉시 보일 메시지')).toHaveLength(1);
  expect(immediateTurn.querySelector('[data-local]')).toBeNull();

  // Authoritative detail arrives with the same turn id: still rendered once on the same article node.
  mounted.update({
    detail: {
      phase: 'ready', fresh: true,
      data: {
        ...f.props.detail.data!,
        turns: [{ id: 91, run_id: 700, text: '즉시 보일 메시지', created_at: '2026-10-17T01:00:00Z', delivery: 'running' }],
      },
    },
  });
  expect(screen.getAllByText('즉시 보일 메시지')).toHaveLength(1);
  expect(document.querySelector('[data-thread-turn="91"]')).toBe(immediateTurn);
});
