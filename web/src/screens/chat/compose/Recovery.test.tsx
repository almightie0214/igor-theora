import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { composeFixture, deferred, MemoryStorage } from './test-helpers';
import { composeKey } from './actions';
import { emptyDraft } from './storage';
import type { Draft } from './storage';

const input = () => screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
const send = () => screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' });
it.each(['delayed', 'failed'] as const)('prevents edit/paste overwriting stored draft during %s load and offers retry', async mode => {
  const gate = deferred<Draft | undefined>();
  class Storage extends MemoryStorage {
    saves = 0; failed = mode === 'failed';
    async load(key: string) { if (this.failed) throw new Error('read failed'); return mode === 'delayed' ? gate.promise : super.load(key); }
    async save(key: string, value: Draft) { this.saves++; return super.save(key, value); }
  }
  const storage = new Storage(), f = composeFixture(undefined, storage), user = userEvent.setup();
  const key = composeKey(f.props.target, 7), stored = { ...emptyDraft(), text: 'durable draft' }; storage.values.set(key, stored);
  const detail = { ...f.props.detail.data!, turns: [{ id: 8, delivery: 'queued', text: 'queued body', edit_version: 2 }] };
  f.mount({ detail: { phase: 'ready', fresh: true, data: detail } }); if (mode === 'failed') await screen.findByText('read failed');
  const edit = screen.getByRole('button', { name: '수정' }); expect(input().disabled).toBe(true); expect(edit.getAttribute('aria-disabled')).toBe('true');
  await user.click(edit); fireEvent.paste(input(), { clipboardData: { items: [{ kind: 'file', type: 'image/png', getAsFile: () => new File(['x'], 'clip.png', { type: 'image/png' }) }] } });
  expect(storage.saves).toBe(0); expect(storage.values.get(key)?.text).toBe('durable draft');
  if (mode === 'delayed') await act(async () => gate.resolve(stored));
  else { storage.failed = false; await user.click(screen.getByRole('button', { name: '다시 시도' })); }
  await waitFor(() => expect(input().value).toBe('durable draft')); expect(edit.getAttribute('aria-disabled')).toBeNull(); expect(storage.saves).toBe(0);
});
it('retries uncertain requests across Activity without consuming newer draft and isolates late responses on target change', async () => {
  let sends = 0; const held = deferred<Response>();
  const f = composeFixture(async (_path, init) => init.method !== 'POST' ? Response.json({ roles: {}, models: {} })
    : ++sends === 1 ? Response.json({ error: 'uncertain' }, { status: 503 }) : held.promise);
  const mounted = f.mount(), user = userEvent.setup(); await waitFor(() => expect(input().disabled).toBe(false));
  await user.type(input(), 'original'); await user.click(send()); await screen.findByRole('button', { name: '전송 결과 미확인 · 눌러서 다시 확인' });
  await user.type(input(), 'new draft'); mounted.hide(true); mounted.hide(false);
  await user.click(screen.getByRole('button', { name: '전송 결과 미확인 · 눌러서 다시 확인' })); await waitFor(() => expect(f.writes()).toHaveLength(2));
  expect(f.writes()[1]).toEqual(f.writes()[0]);
  mounted.update({ target: { kind: 'chat', project: 'A', chat: 7 }, detail: { phase: 'ready', fresh: true, data: { ...f.props.detail.data!, chat: { id: 7, project: 'A', title: 'Other' } } } });
  await waitFor(() => expect(input().disabled).toBe(false)); await user.type(input(), 'other draft');
  await act(async () => held.resolve(Response.json({ chat: 7, turn: 40 }))); expect(input().value).toBe('other draft');
  mounted.update({ target: f.props.target, detail: f.props.detail }); await waitFor(() => expect(input().value).toBe('new draft'));
  expect(screen.queryByRole('button', { name: '전송 결과 미확인 · 눌러서 다시 확인' })).toBeNull();
});
it('reconciles an asynchronously restored outbox with server request_id without retransmission', async () => {
  const f = composeFixture(), key = composeKey(f.props.target, 7);
  f.storage.values.set(key, { ...emptyDraft(), requests: [{ target: f.props.target!, chat: 7, files: [], reason: '', at: '2026-01-01T00:00:00Z', state: 'sending',
    payload: { text: 'accepted', request_id: 'known', accepts_choices: true, attachments: [] } }] });
  const turns = [{ id: 4, request_id: 'known', answer: 'saved' }];
  f.mount({ detail: { phase: 'ready', fresh: true, data: { ...f.props.detail.data!, turns } } });
  await waitFor(() => expect(f.storage.values.get(key)?.requests).toHaveLength(0)); expect(f.writes()).toHaveLength(0);
});
it('sends first Goal message and model in one POST and preserves draft while its room appears', async () => {
  const f = composeFixture(async (_path, init) => init.method === 'POST' ? Response.json({ chat: 80, turn: 1 })
    : Response.json({ roles: { reviewer: [{ provider: 'codex', model: 'first', effort: 'high', context_tokens: 64000 }] }, models: {} }));
  const mounted = f.mount({ target: { kind: 'goal', project: 'B', goal: 'g' }, detail: { phase: 'unread', fresh: false } }), user = userEvent.setup();
  await screen.findByRole('button', { name: /모델 codex\/first/ }); expect(f.writes()).toHaveLength(0);
  await user.type(input(), 'Goal message'); input().setSelectionRange(2, 5);
  mounted.update({ detail: { phase: 'ready', fresh: true, data: { ...f.props.detail.data!, chat: { id: 80, project: 'B', title: 'Goal room', goal: 'g' } } } });
  expect(input().value).toBe('Goal message'); expect([input().selectionStart, input().selectionEnd]).toEqual([2, 5]);
  // The room has appeared, so the destination is the now-known chat, not a second creation.
  await user.click(send()); await waitFor(() => expect(f.writes()).toHaveLength(1)); expect(f.writes()[0].body).toMatchObject({ chat: 80, text: 'Goal message' });
});
it('retains per-source cursor, new-room draft across project changes and separates consecutive accepted rooms', async () => {
  let next = 10;
  const f = composeFixture(async (_path, init) => init.method === 'POST' ? Response.json({ chat: next, turn: 1 }) : Response.json({ roles: {}, models: {} }));
  const empty = { phase: 'unread' as const, fresh: false }, user = userEvent.setup();
  const mounted = f.mount({ target: { kind: 'new', project: 'B' }, detail: empty });
  await waitFor(() => expect(input().disabled).toBe(false)); await user.type(input(), 'first'); await user.click(send());
  await waitFor(() => expect(f.writes()).toHaveLength(1));
  const room = (project: string, id: number) => ({ phase: 'ready' as const, fresh: true, data: { chat: { id, project, title: 'Room' }, turns: [], drafts: [] } });
  mounted.update({ target: { kind: 'chat', project: 'B', chat: 10 }, detail: room('B', 10) });
  await waitFor(() => expect(input().disabled).toBe(false)); await user.type(input(), 'room draft'); input().setSelectionRange(1, 4); fireEvent.select(input());
  await user.upload(mounted.container.querySelector<HTMLInputElement>('input[type=file]')!, new File(['one'], 'one.txt', { type: 'text/plain' }));
  await screen.findByRole('button', { name: 'one.txt 제거' });
  mounted.update({ target: { kind: 'new', project: 'B' }, detail: empty }); await waitFor(() => expect(input().value).toBe(''));
  expect(screen.queryByRole('button', { name: 'one.txt 제거' })).toBeNull(); await user.type(input(), 'second');
  mounted.update({ target: { kind: 'new', project: 'A' }, detail: empty }); expect(input().value).toBe('second');
  next = 20; await user.click(send()); await waitFor(() => expect(f.writes()).toHaveLength(2)); expect(f.writes()[1].path).toBe('/design/send?project=A');
  mounted.update({ target: { kind: 'chat', project: 'A', chat: 20 }, detail: room('A', 20) }); await waitFor(() => expect(input().value).toBe(''));
  mounted.update({ target: { kind: 'chat', project: 'B', chat: 10 }, detail: room('B', 10) }); await waitFor(() => expect(input().value).toBe('room draft'));
  expect([input().selectionStart, input().selectionEnd]).toEqual([1, 4]); expect(screen.getByRole('button', { name: 'one.txt 제거' })).toBeTruthy();
});
it('uses goal rather than chat when sending the first message to an absent Goal room', async () => {
  const f = composeFixture(async (_path, init) => init.method === 'POST' ? Response.json({ chat: 80, turn: 1 })
    : Response.json({ roles: { reviewer: [{ provider: 'codex', model: 'first', effort: 'high' }] }, models: {} }));
  f.mount({ target: { kind: 'goal', project: 'B', goal: 'g' }, detail: { phase: 'unread', fresh: false } });
  const user = userEvent.setup(); await screen.findByRole('button', { name: /모델 codex\/first/ }); await user.type(input(), 'Goal message'); await user.click(send());
  await waitFor(() => expect(f.writes()).toHaveLength(1)); expect(f.writes()[0]).toMatchObject({ path: '/design/send?project=B', body: { goal: 'g', model: { provider: 'codex', model: 'first' } } });
  expect(f.writes()[0].body).not.toHaveProperty('chat');
});

it('sends the same restored text, attachment and model with a new request_id after switching project on definite rejection', async () => {
  const nativePopover = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'showPopover');
  Object.defineProperty(HTMLElement.prototype, 'showPopover', { configurable: true, value() {} });
  try {
    let sendCount = 0;
    const f = composeFixture(async (path, init) => {
      if (path.startsWith('/design/model') && init.method === 'POST') return Response.json({ model: JSON.parse(String(init.body)).model });
      if (path.startsWith('/design/send') && init.method === 'POST') {
        return ++sendCount === 1
          ? Response.json({ error: 'target rejected' }, { status: 400 })
          : Response.json({ chat: 91, turn: 1 });
      }
      return Response.json({
        roles: { reviewer: [{ provider: 'codex', model: 'first', effort: 'high' }] },
        models: { codex: [{ id: 'first', reasoning_efforts: ['low', 'high'] }, { id: 'chosen', reasoning_efforts: ['low', 'high'] }] },
      });
    });
    const empty = { phase: 'unread' as const, fresh: false }, user = userEvent.setup();
    const mounted = f.mount({ target: { kind: 'new', project: 'B' }, detail: empty });
    await screen.findByRole('button', { name: /모델 codex\/first/ });
    await user.click(screen.getByRole('button', { name: /모델 codex\/first/ }));
    const openModelList = screen.queryByRole('button', { name: 'first' });
    if (openModelList) await user.click(openModelList);
    await user.click(await screen.findByRole('option', { name: /chosen/ }));
    await waitFor(() => expect(screen.getByRole('button', { name: /모델 codex\/chosen/ })).toBeTruthy());
    await user.type(input(), 'keep across project switch');
    await user.upload(mounted.container.querySelector<HTMLInputElement>('input[type=file]')!, new File(['hello'], 'keep.txt', { type: 'text/plain' }));
    await screen.findByRole('button', { name: 'keep.txt 제거' });

    await user.click(send());
    await screen.findByText('target rejected');
    expect(input().value).toBe('keep across project switch');
    expect(screen.getByRole('button', { name: 'keep.txt 제거' })).toBeTruthy();

    mounted.update({ target: { kind: 'new', project: 'A' }, detail: empty });
    expect(input().value).toBe('keep across project switch');
    expect(screen.getByRole('button', { name: 'keep.txt 제거' })).toBeTruthy();
    await user.click(send());
    await waitFor(() => expect(f.writes().filter(w => w.path.startsWith('/design/send'))).toHaveLength(2));
    const sends = f.writes().filter(w => w.path.startsWith('/design/send'));
    expect(sends[0].path).toBe('/design/send?project=B');
    expect(sends[1].path).toBe('/design/send?project=A');
    expect(sends[1].body).toMatchObject({
      text: 'keep across project switch',
      model: { provider: 'codex', model: 'chosen' },
      attachments: [{ name: 'keep.txt', data: (sends[0].body!.attachments as { data: string }[])[0].data }],
    });
    expect(sends[1].body!.request_id).not.toBe(sends[0].body!.request_id);
  } finally {
    if (nativePopover) Object.defineProperty(HTMLElement.prototype, 'showPopover', nativePopover);
    else Reflect.deleteProperty(HTMLElement.prototype, 'showPopover');
  }
});

it('keeps an earlier room save failure protected across switching rooms, retains the draft on return, and allows a later save', async () => {
  const f = composeFixture(), user = userEvent.setup();
  const room = (chat: number) => ({ phase: 'ready' as const, fresh: true, data: { chat: { id: chat, project: 'B', title: `Room ${chat}` }, turns: [], drafts: [] } });
  const mounted = f.mount({ target: { kind: 'chat', project: 'B', chat: 7 }, detail: room(7) });
  await waitFor(() => expect(input().disabled).toBe(false));
  f.storage.fail = true;
  await user.type(input(), 'failed room 7 draft');

  mounted.update({ target: { kind: 'chat', project: 'B', chat: 8 }, detail: room(8) });
  await waitFor(() => expect(input().disabled).toBe(false));
  expect(input().value).toBe('');

  await user.click(screen.getByRole('button', { name: 'Reload' }));
  await waitFor(() => expect(within(screen.getByRole('region', { name: '알림' })).getByRole('alert').textContent).toContain('disk full'));
  expect(f.reloaded()).toBe(0);

  mounted.update({ target: { kind: 'chat', project: 'B', chat: 7 }, detail: room(7) });
  await waitFor(() => expect(input().value).toBe('failed room 7 draft'));
  f.storage.fail = false;
  await user.type(input(), '!');
  await waitFor(() => expect(f.storage.values.get(composeKey({ kind: 'chat', project: 'B', chat: 7 }, 7))?.text).toBe('failed room 7 draft!'));
});

it('prompts reload confirmation and keeps edited draft B when B save fails once after restoring rejected A', async () => {
  let failOnceText = '';
  class FailOnceStorage extends MemoryStorage {
    async save(key: string, value: Draft) {
      if (failOnceText && value.text === failOnceText) { failOnceText = ''; throw new Error('only B failed'); }
      return super.save(key, value);
    }
  }
  const storage = new FailOnceStorage();
  const f = composeFixture(async (path, init) => path.startsWith('/design/send') && init.method === 'POST'
    ? Response.json({ error: 'send rejected' }, { status: 400 })
    : Response.json({ roles: {}, models: {} }), storage);
  const room = (chat: number) => ({ phase: 'ready' as const, fresh: true, data: { chat: { id: chat, project: 'B', title: `Room ${chat}` }, turns: [], drafts: [] } });
  const user = userEvent.setup();
  const mounted = f.mount({ target: { kind: 'chat', project: 'B', chat: 7 }, detail: room(7) });
  await waitFor(() => expect(input().disabled).toBe(false));
  await user.type(input(), 'rejected A');
  await user.click(send());
  await screen.findByText('send rejected');
  expect(input().value).toBe('rejected A');

  failOnceText = 'edited draft B';
  fireEvent.change(input(), { target: { value: 'edited draft B' } });
  await screen.findByText('only B failed');
  const key7 = composeKey({ kind: 'chat', project: 'B', chat: 7 }, 7);
  expect(storage.values.get(key7)?.text).toBe('rejected A');

  mounted.update({ target: { kind: 'chat', project: 'B', chat: 8 }, detail: room(8) });
  await waitFor(() => expect(input().disabled).toBe(false));
  expect(input().value).toBe('');

  await user.click(screen.getByRole('button', { name: 'Reload' }));
  const confirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(f.reloaded()).toBe(0);
  await user.click(within(confirm).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());
  expect(f.reloaded()).toBe(0);

  mounted.update({ target: { kind: 'chat', project: 'B', chat: 7 }, detail: room(7) });
  await waitFor(() => expect(input().value).toBe('edited draft B'));
  await user.type(input(), '!');
  await waitFor(() => expect(storage.values.get(key7)?.text).toBe('edited draft B!'));
});
