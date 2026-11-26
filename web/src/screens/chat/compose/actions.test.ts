import { expect, it } from 'vitest';
import { ApiClient } from '../../../data';
import { buildDraftFile } from '../../chat-files';
import { ComposeActions, composeKey, sendMode, validateMessage } from './actions';
import type { SendEnvironment } from './actions';
import { ComposeOwner } from './owner';
import { emptyDraft } from './storage';
import type { Draft } from './storage';
import { MemoryStorage, deferred } from './test-helpers';

const environment = (): SendEnvironment => ({ target: { kind: 'chat', chat: 7, project: 'B' }, chat: 7, turns: [],
  stopping: false, model: { provider: 'codex', model: 'chosen', effort: 'high' }, dirtyModel: true });
async function fixture(transport: (body: Record<string, unknown>) => Promise<Response>) {
  const storage = new MemoryStorage(), owner = new ComposeOwner(storage), env = environment();
  const calls: Record<string, unknown>[] = [], paths: string[] = [];
  const api = new ApiClient(async (path, init) => { const body = JSON.parse(String(init.body)); calls.push(body); paths.push(path); return transport(body); });
  const key = composeKey(env.target, env.chat); await owner.load(key);
  const invalidations: string[] = [];
  const actions = new ComposeActions(owner, api, () => true, project => invalidations.push(project)), accepted: number[] = [];
  const done = async (result: { chat: number }) => { accepted.push(result.chat); };
  const send = () => actions.send(key, () => env, async () => {}, done);
  return { storage, owner, env, calls, paths, key, actions, accepted, done, send, invalidations };
}
it.each([
  { turns: [], queuePaused: false, expected: 'send' },
  { turns: [{ id: 1, delivery: 'ready' }], queuePaused: false, expected: 'queue' },
  { turns: [{ id: 1, delivery: 'running' }], queuePaused: true, expected: 'steer' },
  { turns: [{ id: 1, delivery: 'queued' }], queuePaused: false, expected: 'send' },
])('selects mode from delivery state: $expected', ({ turns, queuePaused, expected }) => {
  expect(sendMode({ ...environment(), turns, queuePaused })).toBe(expected);
});
it.each([
  { text: ' ', files: 0, valid: false }, { text: '', files: 1, valid: true },
  { text: '한'.repeat(10922), files: 0, valid: true }, { text: '한'.repeat(10923), files: 0, valid: false },
])('validates UTF-8 bytes and attachment-only messages: $valid', ({ text, files, valid }) => {
  if (valid) expect(() => validateMessage(text, files)).not.toThrow();
  else expect(() => validateMessage(text, files)).toThrow();
});
it('freezes request, model, mode and target across duplicate send, uncertainty and owner recreation', async () => {
  const first = deferred<Response>(), arrived = deferred<void>(); let attempt = 0;
  const f = await fixture(async () => { arrived.resolve(); return ++attempt === 1 ? first.promise : Response.json({ chat: 7, turn: 30 }); });
  const file = await buildDraftFile('note.md', 'text/plain', new TextEncoder().encode('file'));
  f.owner.change(f.key, { text: '  original\n', files: [file] }); const sending = f.send(); await arrived.promise;
  await f.send(); f.owner.change(f.key, { text: 'new draft' }); f.env.model = { provider: 'claude', model: 'other' };
  first.resolve(Response.json({ error: 'unavailable' }, { status: 503 })); await sending;
  expect(f.calls).toHaveLength(1); expect(f.owner.get(f.key).draft.text).toBe('new draft');
  const restored = new ComposeOwner(f.storage); await restored.load(f.key);
  const request = restored.get(f.key).draft.requests[0]; expect(request.state).toBe('uncertain');
  const retryApi = new ApiClient(async (path, init) => { f.paths.push(path); f.calls.push(JSON.parse(String(init.body))); return Response.json({ chat: 7, turn: 30 }); });
  await new ComposeActions(restored, retryApi, () => true, project => f.invalidations.push(project)).retry(f.key, request, f.done);
  expect(f.calls[1]).toEqual(f.calls[0]); expect(f.paths).toEqual(['/design/send?project=B', '/design/send?project=B']);
  expect(f.calls[1]).toMatchObject({ chat: 7, text: '  original\n', mode: 'send', model: { provider: 'codex', model: 'chosen' }, attachments: [{ name: 'note.md', data: file.data }] });
  expect(restored.get(f.key).draft.text).toBe('new draft'); expect(restored.get(f.key).draft.requests).toHaveLength(0);
  expect(f.invalidations).toEqual(['B']);
});
it.each([400, 409, 404])('restores definite %s rejection without losing input', async status => {
  const f = await fixture(async () => Response.json({ error: 'rejected' }, { status }));
  f.owner.change(f.key, { text: 'keep' }); await f.send();
  expect(f.owner.get(f.key).draft.text).toBe('keep'); expect(f.owner.get(f.key).draft.requests).toHaveLength(0);
  expect(f.owner.get(f.key).error).toBe('rejected'); expect(f.calls).toHaveLength(1);
});
it('retains rejection separately from newer text and refuses destructive restore during IME or editing', async () => {
  const held = deferred<Response>(), arrived = deferred<void>(); const f = await fixture(() => { arrived.resolve(); return held.promise; });
  f.owner.change(f.key, { text: 'original' }); const sending = f.send(); await arrived.promise; f.owner.change(f.key, { text: 'newer' });
  held.resolve(Response.json({ error: 'no model' }, { status: 400 })); await sending;
  const request = f.owner.get(f.key).draft.requests[0]; expect(request.state).toBe('rejected'); expect(await f.owner.restore(f.key, request)).toBe(false);
  f.owner.change(f.key, { text: '' }); f.owner.patch(f.key, { composing: true }); expect(await f.owner.restore(f.key, request)).toBe(false);
  f.owner.patch(f.key, { composing: false }); f.owner.change(f.key, { edit: { id: 2, edit_version: 1 } }); expect(await f.owner.restore(f.key, request)).toBe(false);
  f.owner.change(f.key, { edit: undefined }); expect(await f.owner.restore(f.key, request)).toBe(true); expect(f.owner.get(f.key).draft.text).toBe('original');
});
it('prevents send on storage failure and permits a later save retry without poisoning the writer', async () => {
  const f = await fixture(async () => Response.json({ chat: 7, turn: 9 }));
  f.owner.change(f.key, { text: 'do not lose' }); f.storage.fail = true; await f.send();
  expect(f.calls).toHaveLength(0); expect(f.owner.get(f.key).draft.text).toBe('do not lose');
  f.storage.fail = false; await f.owner.settle(); expect(f.storage.values.get(f.key)?.text).toBe('do not lose');
});
it('reports acceptance if persistence fails after server success', async () => {
  const f = await fixture(async () => { f.storage.fail = true; return Response.json({ chat: 7, turn: 12 }); });
  f.owner.change(f.key, { text: 'accepted' }); await f.send();
  expect(f.calls).toHaveLength(1); expect(f.owner.get(f.key).error).toContain('메시지는 수용됨'); expect(f.owner.get(f.key).accepted?.id).toBe(12);
  expect(f.accepted).toEqual([7]);
});
it('blocks mutation and save while durable load is pending', async () => {
  const gate = deferred<Draft | undefined>();
  class SlowStorage extends MemoryStorage { saves = 0; load() { return gate.promise; } async save(key: string, value: Draft) { this.saves++; return super.save(key, value); } }
  const storage = new SlowStorage(), owner = new ComposeOwner(storage), key = 'room'; const loading = owner.load(key);
  expect(owner.change(key, { text: 'overwrite' })).toBe(false); await expect(owner.persist(key)).rejects.toThrow(); expect(storage.saves).toBe(0);
  gate.resolve({ ...emptyDraft(), text: 'durable' }); await loading; expect(owner.get(key).draft.text).toBe('durable');
});
it('keeps new-key writes durable while an accepted-room handover is saving, without repair writes', async () => {
  const destination = '["B","chat",10]', hold = deferred<void>(), started = deferred<void>(), savedNew = deferred<void>();
  class HeldStorage extends MemoryStorage {
    async save(key: string, value: Draft) {
      if (key === destination && value.text === 'carried') { started.resolve(); await hold.promise; }
      await super.save(key, value);
      if (key === 'new' && value.text === 'next generation') savedNew.resolve();
    }
  }
  const storage = new HeldStorage(), owner = new ComposeOwner(storage);
  const actions = new ComposeActions(owner, new ApiClient(async () => Response.json({ chat: 10, turn: 1 })), () => true, () => {});
  const env: SendEnvironment = { target: { kind: 'new', project: 'B' }, turns: [], stopping: false, model: null, dirtyModel: false };
  await owner.load('new'); const slot = owner.slot('new'); owner.change(slot, { text: 'first' });
  const sending = actions.send(slot, () => env, async () => {}, async () => {}, () => { owner.change(slot, { text: 'carried' }); });
  await started.promise;
  const file = await buildDraftFile('next.txt', 'text/plain', new Uint8Array([78])); owner.change('new', { text: 'next generation', files: [file] });
  hold.resolve(); await sending; await savedNew.promise;
  const reopened = new ComposeOwner(storage); await reopened.load('new'); await reopened.load(destination);
  expect(reopened.get('new').draft.text).toBe('next generation'); expect(reopened.get('new').draft.files.map(item => item.name)).toEqual(['next.txt']);
  expect(reopened.get(destination).draft.text).toBe('carried'); expect(slot.key).toBe(destination);
});
it.each(['newer', 'edit body'])('retries frozen edit version/payload while preserving a newer generation: %s', async text => {
  let count = 0; const f = await fixture(async () => ++count === 1 ? Response.json({ error: 'unknown' }, { status: 500 }) : Response.json({ chat: 7, turn: 8 }));
  const file = await buildDraftFile('a.txt', 'text/plain', new Uint8Array([65]));
  f.owner.change(f.key, { text: 'edit body', files: [file], edit: { id: 8, edit_version: 3 } }); await f.send(); expect(f.owner.get(f.key).draft.editRequest).toBeTruthy();
  f.owner.change(f.key, { text: 'temporary' }); f.owner.change(f.key, { text }); f.env.pendingChoice = 9; await f.send(); expect(f.calls).toHaveLength(1);
  expect(f.invalidations).toEqual([]);
  f.env.pendingChoice = undefined; await f.send(); expect(f.calls[1]).toEqual(f.calls[0]);
  expect(f.invalidations).toEqual(['B']);
  expect(f.calls[1]).toMatchObject({ turn: 8, edit_version: 3, text: 'edit body' }); expect(f.calls[1]).not.toHaveProperty('mode');
  expect(f.paths[1]).toBe('/design/queue/edit?project=B'); expect(f.owner.get(f.key).draft.text).toBe(text);
  expect(f.owner.get(f.key).draft.files).toHaveLength(0); expect(f.owner.get(f.key).draft.edit).toBeUndefined();
});

it('preserves leading/trailing spaces, trailing newlines and Unicode in storage and send, and restores multiple rejections in send order', async () => {
  const first = deferred<Response>(), second = deferred<Response>(), third = deferred<Response>();
  const arrived = [deferred<void>(), deferred<void>(), deferred<void>()];
  const replies = [first.promise, second.promise, third.promise];
  let index = 0;
  const f = await fixture(async () => {
    const current = index++;
    arrived[current].resolve();
    return replies[current];
  });
  const exact = '  앞 공백 · 한글 😀 · \u200d끝 줄바꿈  \n\n';
  f.owner.change(f.key, { text: exact });
  await f.owner.settle();
  expect(f.storage.values.get(f.key)?.text).toBe(exact);

  const send1 = f.send(); await arrived[0].promise;
  f.owner.change(f.key, { text: '두 번째 메시지\n' });
  first.resolve(Response.json({ error: 'first rejected' }, { status: 400 }));
  await send1;

  const send2 = f.send(); await arrived[1].promise;
  f.owner.change(f.key, { text: '세 번째 작성 중' });
  second.resolve(Response.json({ error: 'second rejected' }, { status: 400 }));
  await send2;

  expect(f.calls.map(body => body.text)).toEqual([exact, '두 번째 메시지\n']);
  const rejected = f.owner.get(f.key).draft.requests;
  expect(rejected.map(item => [item.state, item.payload.text])).toEqual([
    ['rejected', exact],
    ['rejected', '두 번째 메시지\n'],
  ]);

  // Restore each rejected request separately in send order.
  f.owner.change(f.key, { text: '' });
  expect(await f.owner.restore(f.key, rejected[0])).toBe(true);
  expect(f.owner.get(f.key).draft.text).toBe(exact);
  expect(f.owner.get(f.key).draft.requests.map(item => item.payload.text)).toEqual(['두 번째 메시지\n']);

  const send3 = f.send(); await arrived[2].promise;
  third.resolve(Response.json({ chat: 7, turn: 31 }));
  await send3;
  expect(f.calls[2].text).toBe(exact);
  expect(f.calls[2].request_id).not.toBe(f.calls[0].request_id);

  const remaining = f.owner.get(f.key).draft.requests;
  expect(remaining).toHaveLength(1);
  expect(await f.owner.restore(f.key, remaining[0])).toBe(true);
  expect(f.owner.get(f.key).draft.text).toBe('두 번째 메시지\n');
  expect(f.owner.get(f.key).draft.requests).toHaveLength(0);
});
