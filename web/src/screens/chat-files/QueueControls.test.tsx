import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Link } from 'react-aria-components';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { ApiClient } from '../../data/api';
import { ToastProvider } from '../../parts/surfaces';
import { PhotoViewerProvider } from '../chat-photo';
import { LocalAttachmentList } from './AttachmentViews';
import { CopyBodyButton } from './CopyButton';
import { DeliveryStatusIcon, resolveDeliveryStatus } from './DeliveryStatus';
import { QueueMessage, resolveQueueActionsState } from './QueueControls';
import { canStartQueueEdit, executeQueueCommand, executeQueueEdit } from './queue';
import { buildDraftFile } from './files';
import { deferred, mediaDoubles, touchMedia } from './test-helpers';
import type { DraftFile } from './types';

let restoreTouch: () => void, media: ReturnType<typeof mediaDoubles>;
beforeEach(() => { restoreTouch = touchMedia(true); media = mediaDoubles(); });
afterEach(() => { restoreTouch(); media.restore(); });

it.each([
  ['queued', false, null], ['steer', true, null], ['cancelled', true, null],
  ['ready', false, 'applying'], ['running', false, 'applying'], ['running', true, 'applied'],
  ['done', false, 'applied'], ['steered', false, 'applied'],
] as const)('resolves delivery %s applied=%s', (delivery, applied, expected) => {
  expect(resolveDeliveryStatus({ delivery }, applied)).toBe(expected);
});
it('exposes status names on keyboard focus and touch tap, and restores focus on dismissal', async () => {
  const user = userEvent.setup();
  render(<><DeliveryStatusIcon status="applying" /><DeliveryStatusIcon status="applied" /></>);
  const applying = screen.getByRole('img', { name: '반영 중' });
  await user.tab();
  expect(document.activeElement).toBe(applying);
  expect((await screen.findByRole('tooltip')).textContent).toBe('반영 중');
  await user.pointer([{ keys: '[TouchA]', target: applying }]);
  expect((await screen.findByRole('dialog', { name: '반영 중' })).textContent).toBe('반영 중');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(applying);
  await user.pointer([{ keys: '[TouchA]', target: screen.getByRole('img', { name: '반영됨' }) }]);
  expect(await screen.findByRole('dialog', { name: '반영됨' })).toBeTruthy();
});
it('keeps queue states and pending choice cancellation separate', () => {
  const paused = resolveQueueActionsState({ delivery: 'queued' }, { queue_paused: true, pending_choice: 9 }, { hasPendingTurn: true });
  expect(paused.always).toBe(true);
  expect(paused.label).toBe('지금 보내기');
  expect(paused.disabled).toEqual({ toggle: true, edit: true, cancel: false });
  const steer = resolveQueueActionsState({ delivery: 'steer' }, {}, { hasPendingTurn: true });
  expect(steer.label).toBe('끼어들기 취소');
  expect(steer.always).toBe(false);
  expect(resolveQueueActionsState({ delivery: 'queued' }, {}, { hasPendingTurn: false }).always).toBe(true);
  expect(resolveQueueActionsState({ delivery: 'done' }, {}, { hasPendingTurn: false }).waiting).toBe(false);
  for (const options of [{ busy: true }, { hasAccepted: true }]) {
    expect(resolveQueueActionsState({ delivery: 'queued' }, {}, { hasPendingTurn: true, ...options }).disabled)
      .toEqual({ toggle: true, edit: true, cancel: true });
  }
  expect(resolveQueueActionsState({ delivery: 'queued' }, { registering_turn_id: 7 }, { hasPendingTurn: true }).disabled.cancel).toBe(true);
});
it('supports touch, Enter, Space, rerenders, independent nested actions, outside dismissal and Escape focus return', async () => {
  const user = userEvent.setup(), actions: string[] = [], copied: string[] = [];
  const files = [await buildDraftFile('photo.png', 'image/png', new Uint8Array([1]))];
  const ui = (text: string) => <ToastProvider><PhotoViewerProvider>
    <input aria-label="바깥" />
    <QueueMessage turnId={71} state={resolveQueueActionsState({ delivery: 'queued' }, {}, { hasPendingTurn: true })}
      onAction={action => { actions.push(action); }}>
      <p>{text}</p><Link href="#attachment">첨부 링크</Link>
      <LocalAttachmentList files={files} />
      <CopyBodyButton kind="user" copyId={71} scopeKey="A:7" getText={() => text}
        writeText={async value => { copied.push(value); }} />
    </QueueMessage>
  </PhotoViewerProvider></ToastProvider>;
  const view = render(ui('대기 글'));
  const bubble = screen.getByRole('button', { name: '대기 메시지 동작' });
  expect(bubble.getAttribute('aria-expanded')).toBe('false');
  expect(screen.queryByRole('button', { name: '수정' })).toBeNull();
  await user.pointer([{ keys: '[TouchA]', target: screen.getByText('대기 글') }]);
  expect(bubble.getAttribute('aria-expanded')).toBe('true');
  view.rerender(ui('갱신 글'));
  expect(bubble.getAttribute('aria-expanded')).toBe('true');
  await user.click(screen.getByRole('link', { name: '첨부 링크' }));
  await user.click(screen.getByRole('button', { name: '복사' }));
  expect(copied).toEqual(['갱신 글']);
  bubble.focus();
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('link', { name: '첨부 링크' }));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: '사진 보기 · photo.png' }));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: '복사' }));
  await user.keyboard('{Enter}');
  expect(copied).toEqual(['갱신 글', '갱신 글']);
  expect(bubble.getAttribute('aria-expanded')).toBe('true');
  await user.click(screen.getByRole('button', { name: '사진 보기 · photo.png' }));
  expect(await screen.findByRole('dialog', { name: '사진 보기' })).toBeTruthy();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(bubble.getAttribute('aria-expanded')).toBe('true');
  screen.getByRole('button', { name: '수정' }).focus();
  await user.keyboard('{Escape}');
  expect(bubble.getAttribute('aria-expanded')).toBe('false');
  expect(document.activeElement).toBe(bubble);
  await user.keyboard('{Enter}');
  expect(bubble.getAttribute('aria-expanded')).toBe('true');
  await user.click(screen.getByRole('textbox', { name: '바깥' }));
  expect(bubble.getAttribute('aria-expanded')).toBe('false');
  bubble.focus(); await user.keyboard(' ');
  expect(bubble.getAttribute('aria-expanded')).toBe('true');
  await user.click(screen.getByRole('button', { name: '끼어들기' }));
  expect(actions).toEqual(['toggle']);
});
it('keeps now-send actions visible without expansion and exposes desktop actions in Tab order', async () => {
  const user = userEvent.setup();
  const view = render(<QueueMessage turnId={1} state={resolveQueueActionsState({ delivery: 'queued' }, {}, { hasPendingTurn: false })}
    onAction={() => {}}>대기 글</QueueMessage>);
  expect(screen.getByRole('button', { name: '지금 보내기' })).toBeTruthy();
  expect(screen.getByRole('button', { name: '대기 메시지 동작' }).getAttribute('aria-expanded')).toBe('true');
  view.unmount(); restoreTouch(); restoreTouch = touchMedia(false);
  render(<QueueMessage turnId={2} state={resolveQueueActionsState({ delivery: 'queued' }, {}, { hasPendingTurn: true })}
    onAction={() => {}}>대기 글</QueueMessage>);
  expect(screen.queryByRole('button', { name: '대기 메시지 동작' })).toBeNull();
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: '끼어들기' }));
  await user.tab(); expect(document.activeElement).toBe(screen.getByRole('button', { name: '수정' }));
});
it.each(['closed', 'desktop', 'composing', 'always'] as const)('does not capture outer Escape when %s', async mode => {
  const user = userEvent.setup();
  if (mode === 'desktop') { restoreTouch(); restoreTouch = touchMedia(false); }
  let escapes = 0;
  render(<div onKeyDown={event => { if (event.key === 'Escape') escapes++; }}>
    <QueueMessage turnId={1} isComposing={mode === 'composing'}
      state={resolveQueueActionsState({ delivery: 'queued' }, {}, { hasPendingTurn: mode !== 'always' })}
      onAction={() => {}}>대기 글</QueueMessage>
  </div>);
  const target = mode === 'desktop' ? screen.getByRole('button', { name: '수정' })
    : screen.getByRole('button', { name: '대기 메시지 동작' });
  target.focus();
  if (mode === 'composing') await user.keyboard('{Enter}');
  await user.keyboard('{Escape}');
  expect(escapes).toBe(1);
});
it('checks edit preconditions and restores text and attachment bytes with the supplied API', async () => {
  const empty = { composing: false, pendingSend: false, editing: false, text: '', files: [] as DraftFile[] };
  expect(canStartQueueEdit(empty)).toBe(true);
  for (const change of [{ composing: true }, { pendingSend: true }, { editing: true }, { text: ' ' }]) {
    expect(canStartQueueEdit({ ...empty, ...change })).toBe(false);
  }
  const paths: string[] = [];
  const api = new ApiClient(async path => { paths.push(path); return new Response(new TextEncoder().encode('file')); });
  const options = { turn: { id: 71, text: '原文', edit_version: 3,
    attachments: [{ id: 1, name: 'note.txt', mime: 'text/plain', size: 4 }] },
  source: 'A', canStart: () => true, isCurrent: () => true, waitIdle: async () => {} };
  await expect(executeQueueEdit(api, { ...options, canStart: () => false }))
    .rejects.toThrow('작성 중인 메시지와 첨부를 먼저 보내거나 비운 뒤 수정하세요');
  expect(paths).toEqual([]);
  const edited = await executeQueueEdit(api, options);
  expect(edited?.target).toEqual({ id: 71, edit_version: 3 });
  expect(edited?.text).toBe('原文');
  expect(edited?.files[0].data).toBe('ZmlsZQ==');
  expect(paths).toEqual(['/api/design/attachment/1?project=A']);
});
it('does not enter editing after an intervening input change or failed/cancelled attachment read', async () => {
  const body = deferred<ArrayBuffer>(), entered = deferred<void>();
  const api = new ApiClient(async () => ({ ok: true, arrayBuffer: () => { entered.resolve(); return body.promise; } }) as Response);
  let current = true;
  const options = { turn: { id: 1, attachments: [{ id: 2, name: 'note.txt', mime: 'text/plain', size: 1 }] },
    source: 'A', canStart: () => true, isCurrent: () => current, waitIdle: async () => {} };
  const read = executeQueueEdit(api, options);
  await entered.promise; current = false;
  body.resolve(new Uint8Array([1]).buffer);
  expect(await read).toBeNull();
  current = true;
  const failed = new ApiClient(async () => new Response('{"error":"missing"}', { status: 404 }));
  await expect(executeQueueEdit(failed, options)).rejects.toMatchObject({ kind: 'not-found', message: 'missing' });
  const controller = new AbortController(); controller.abort();
  await expect(executeQueueEdit(api, { ...options, signal: controller.signal })).rejects.toMatchObject({ kind: 'cancelled' });
});
it.each([['toggle', 'queued', 'now'], ['toggle', 'steer', 'hold'], ['cancel', 'queued', 'cancel']] as const)(
  'sends queue %s for %s using the project and edit version', async (action, delivery, command) => {
    const calls: { path: string; init: RequestInit }[] = [];
    let reloads = 0;
    const api = new ApiClient(async (path, init) => {
      calls.push({ path, init }); return new Response(JSON.stringify({ input: { id: 71, delivery: 'steer' } }));
    });
    const updated = await executeQueueCommand(api, { action, chatId: 7, turn: { id: 71, delivery, edit_version: 3 }, source: 'A',
      isCurrent: () => true, reload: async () => { reloads++; } });
    expect(calls[0].path).toBe(`/design/queue/${command}?project=A`);
    expect(JSON.parse(String(calls[0].init.body))).toEqual({ chat: 7, turn: 71, edit_version: 3 });
    expect(calls).toHaveLength(1);
    expect(updated?.delivery).toBe('steer');
    expect(reloads).toBe(1);
  },
);
it('reloads on queue conflict, preserves the API error, and ignores stale success', async () => {
  let reloads = 0;
  const options = { action: 'cancel' as const, chatId: 7, turn: { id: 71 }, source: 'A',
    isCurrent: () => true, reload: async () => { reloads++; } };
  const failed = new ApiClient(async () => new Response('{"error":"changed"}', { status: 409 }));
  await expect(executeQueueCommand(failed, options)).rejects.toMatchObject({ kind: 'conflict', message: 'changed' });
  expect(reloads).toBe(1);
  const pending = deferred<Response>(), entered = deferred<void>();
  const api = new ApiClient(async () => { entered.resolve(); return pending.promise; });
  let current = true;
  const job = executeQueueCommand(api, { ...options, isCurrent: () => current });
  await entered.promise; current = false;
  await act(async () => { pending.resolve(new Response('{"input":{"id":71}}')); });
  expect(await job).toBeNull();
  expect(reloads).toBe(1);
});
