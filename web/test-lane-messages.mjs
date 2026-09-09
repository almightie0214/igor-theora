import assert from 'node:assert/strict';
import { LaneMessageController } from './lane-messages-model.js';
import { createAPI } from './tasks-model.js';

const receiptFor = q => ({ Sequence: 1, Run: q.Agent, Command: q.Command, Kind: q.Kind, Body: q.Body, State: 'waiting' });
for (const status of [400, 401, 403, 409, 422]) {
  const sent = [];
  let deny = true, ids = 0;
  const controller = new LaneMessageController({ Project: 'p', Goal: 'g', Run: 'node', Agent: 'agent' }, createAPI('token', async (route, options) => {
    const q = JSON.parse(options.body); sent.push(q);
    return deny ? new Response('authority denied\n', { status }) : Response.json(receiptFor(q));
  }), () => {}, () => `command-${++ids}`);
  controller.body = 'original';
  await controller.submit();
  assert.equal(controller.status, 'rejected', `first HTTP ${status} is not pending`);
  assert.match(controller.error, /요청 거부/);
  assert.equal(controller.receipt, undefined);
  assert.equal(sent.length, 1, 'no automatic resend');
  assert.equal(ids, 1, 'no automatic command allocation');
  controller.body = 'edited'; deny = false;
  await controller.submit();
  assert.equal(controller.status, 'accepted');
  assert.equal(sent[1].Body, 'edited');
  assert.notEqual(sent[0].Command, sent[1].Command);
}

for (const failure of ['network', 'timeout', 408, 500, 503, 'mismatch']) {
  for (const rejection of [401, 403, 409]) {
    const sent = [];
    let step = 0;
    const transport = async (route, options) => {
      const q = JSON.parse(options.body); sent.push(q);
      if (step === 0) {
        if (failure === 'network') throw new TypeError('Failed to fetch');
        if (failure === 'timeout') throw new DOMException('timed out', 'TimeoutError');
        if (failure === 'mismatch') return Response.json({ ...receiptFor(q), Command: 'foreign' });
        return new Response('unavailable', { status: failure });
      }
      if (step === 1) return new Response('authority denied\n', { status: rejection });
      assert.equal(options.headers.Authorization, 'Bearer renewed');
      return Response.json(receiptFor(q));
    };
    let ids = 0;
    const controller = new LaneMessageController({ Project: 'p', Goal: 'g', Run: 'node', Agent: 'agent' }, createAPI('old', transport), () => {}, () => `command-${++ids}`);
    controller.body = 'original';
    await controller.submit();
    assert.equal(controller.status, 'pending', `${failure}`);
    step = 1; controller.body = 'must not send'; controller.kind = 'authority_change';
    await controller.submit();
    assert.equal(controller.status, 'pending', `${failure} then ${rejection}`);
    assert.match(controller.error, /접수 미확정/);
    step = 2; controller.api = createAPI('renewed', transport);
    await controller.submit();
    assert.equal(controller.status, 'accepted');
    assert.deepEqual(sent, [sent[0], sent[0], sent[0]]);
    assert.equal(ids, 1);
  }
}

for (const state of ['waiting', 'invocation_received', 'rejected']) {
  let resolve, count = 0;
  const controller = new LaneMessageController({ Agent: 'agent' }, async (route, q) => {
    count++;
    await new Promise(r => { resolve = r; });
    return { ...receiptFor(q), State: state };
  });
  controller.body = 'note';
  const sending = controller.submit();
  await controller.submit();
  assert.equal(count, 1, 'in-flight double click');
  resolve(); await sending;
  assert.equal(controller.status, 'accepted', `journal ${state} is not HTTP rejection`);
  await controller.submit();
  assert.equal(count, 1, 'receipt double click');
}

const target = { Project: 'p', Goal: 'g', Run: 'node', Agent: 'agent' };
const calls = [];
let lost = true;
const api = async (route, body) => {
  calls.push([route, structuredClone(body)]);
  if (route.endsWith('/query')) return { Run: 'agent', Entries: [{ Sequence: 1, Run: 'agent', Command: 'stable', Body: 'note', Kind: 'note', State: 'waiting' }], Next: 1, More: false };
  if (lost) { lost = false; throw Error('connection lost'); }
  return { Sequence: 1, Run: 'agent', Command: body.Command, Kind: body.Kind, Body: body.Body, State: 'waiting' };
};
const model = new LaneMessageController(target, api, () => {}, () => 'stable');
model.body = 'note';
await model.submit();
assert.equal(model.status, 'pending');
model.body = 'changed';
await model.submit();
assert.deepEqual(calls[0][1], calls[1][1]);
assert.equal(model.receipt.State, 'waiting');
model.body = 'note';
await model.submit();
assert.equal(calls.filter(([route]) => route.endsWith('/submit')).length, 2, 'accepted double click must not create a new command');
await model.refresh();
assert.equal(model.entries.length, 1);
await model.refresh();
assert.equal(model.entries.length, 1);
let resolve;
const slow = new LaneMessageController(target, () => new Promise(r => { resolve = r; }));
const waiting = slow.refresh(); slow.dispose(); resolve({ Run: 'agent', Entries: [], More: false }); await waiting;
assert.equal(slow.entries.length, 0);
console.log('Lane message command replay, reconnect and disposal: PASS');
