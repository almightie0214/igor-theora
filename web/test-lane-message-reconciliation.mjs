import assert from 'node:assert/strict';
import { LaneMessageController } from './lane-messages-model.js';

const target = { Project: 'p', Goal: 'g', Run: 'node', Agent: 'agent' };
const receipt = (overrides = {}) => ({ Sequence: 7, Run: 'agent', Command: 'command-1', Kind: 'note', Body: 'body', State: 'waiting', ...overrides });
const page = (entries, more = false) => ({ Run: 'agent', Entries: entries, Next: entries.at(-1)?.Sequence ?? 0, More: more });
const deferred = () => { let resolve, reject; const promise = new Promise((yes, no) => { resolve = yes; reject = no; }); return { promise, resolve, reject }; };
function fixture() {
  const calls = []; let ids = 0;
  const model = new LaneMessageController(target, (route, q) => {
    const response = deferred(); calls.push({ route, q, ...response }); return response.promise;
  }, () => {}, () => `command-${++ids}`);
  model.body = 'body';
  return { model, calls };
}
async function submit(f, value = receipt()) {
  const sending = f.model.submit();
  if (value instanceof Error) f.calls.at(-1).reject(value); else f.calls.at(-1).resolve(value);
  await sending;
}
async function refresh(f, value, more = false) {
  const loading = f.model.refresh(more);
  if (value instanceof Error) f.calls.at(-1).reject(value); else f.calls.at(-1).resolve(value);
  await loading;
}

for (const update of [{ State: 'invocation_received', Invocation: 'turn-2' }, { State: 'rejected', Reason: 'run_closed' }]) {
  const f = fixture(); await submit(f);
  const current = receipt(update);
  await refresh(f, page([current]));
  assert.deepEqual(f.model.receipt, current, 'query must reconcile the current delivery receipt');
  assert.deepEqual(f.model.entries, [current]);
  await refresh(f, page([receipt(), receipt()]));
  assert.deepEqual(f.model.receipt, current, 'old waiting page cannot roll delivery back');
  assert.deepEqual(f.model.entries, [current], 'duplicate pages cannot roll the list back');
  await refresh(f, page([receipt({ State: update.State === 'rejected' ? 'invocation_received' : 'rejected', Invocation: 'different', Reason: 'different' })]));
  assert.deepEqual(f.model.receipt, current, 'immutable delivery outcomes cannot replace each other');
  assert.deepEqual(f.model.entries, [current]);
  await refresh(f, page([]));
  assert.deepEqual(f.model.entries, [current], 'first-page absence is not deletion');
  assert.equal(f.calls.at(-1).q.After, 0, 'reconnect starts at the first page');
}

for (const laterPage of [false, true]) {
  const f = fixture(); await submit(f, Error('response lost'));
  if (laterPage) {
    await refresh(f, page([receipt({ Sequence: 1, Command: 'other' })], true));
    assert.equal(f.model.status, 'pending', 'first-page absence does not disprove acceptance');
  }
  await refresh(f, page([receipt()]), laterPage);
  assert.equal(f.model.status, 'accepted', 'exact query evidence resolves a lost response');
  assert.equal(f.model.error, '');
  assert.equal(f.calls.at(-1).q.After, laterPage ? 1 : 0);
  assert.equal(f.calls.filter(c => c.route.endsWith('/submit')).length, 1, 'query recovery is read-only');
}

for (const mismatch of [{ Run: 'foreign' }, { Command: 'foreign' }, { Body: 'foreign' }, { Kind: 'input_change' }, { Sequence: 0 }, { State: 'success' }]) {
  const f = fixture(); await submit(f, Error('lost'));
  const command = structuredClone(f.model.command);
  await refresh(f, page([receipt(mismatch)]));
  assert.equal(f.model.status, 'pending', JSON.stringify(mismatch));
  assert.deepEqual(f.model.command, command);
  if (!mismatch.Command) {
    await refresh(f, page([receipt()]));
    assert.equal(f.model.status, 'accepted', 'invalid evidence cannot poison later exact recovery');
  }
}
for (const mismatch of [{ Sequence: 8 }, { Command: 'other' }, { Body: 'other' }, { Kind: 'input_change' }]) {
  const f = fixture(); await submit(f);
  await refresh(f, page([receipt({ ...mismatch, State: 'rejected' })]));
  assert.deepEqual(f.model.receipt, receipt(), 'known Sequence and immutable identity must agree');
  assert.deepEqual(f.model.entries, [receipt()], 'invalid page cannot partially replace known evidence');
  assert.match(f.model.error, /조회 실패/);
}
{
  const f = fixture(); await submit(f, Error('lost'));
  await refresh(f, Error('query unavailable'));
  assert.equal(f.model.status, 'pending');
  assert.match(f.model.error, /조회 실패/);
}

// Query can finish before the original mutation or its retry. Neither stale
// waiting nor a failed transport can invalidate already observed owner evidence.
for (const retry of [false, true]) for (const outcome of ['waiting', 'definitive', 'network', 'mismatch']) {
  const f = fixture();
  if (retry) await submit(f, Error('lost'));
  const sending = f.model.submit(), response = f.calls.at(-1);
  const current = receipt({ State: 'invocation_received', Invocation: 'turn-2' });
  await refresh(f, page([current]));
  assert.equal(f.model.status, 'accepted');
  if (outcome === 'definitive') response.reject(Object.assign(Error('403'), { definitive: true }));
  else if (outcome === 'network') response.reject(Error('lost'));
  else response.resolve(receipt(outcome === 'mismatch' ? { Sequence: 8 } : {}));
  await sending;
  assert.equal(f.model.status, 'accepted');
  assert.equal(f.model.error, '');
  assert.deepEqual(f.model.receipt, current);
  assert.deepEqual(f.model.entries, [current]);
}
{
  const f = fixture();
  const loading = f.model.refresh(); const response = f.calls.at(-1);
  const current = receipt({ State: 'rejected', Reason: 'run_closed' });
  await submit(f, current);
  response.resolve(page([receipt()])); await loading;
  assert.deepEqual(f.model.receipt, current, 'late query cannot roll submit receipt back');
  assert.deepEqual(f.model.entries, [current]);
}
{
  const f = fixture(); await submit(f);
  const loading = f.model.refresh(); const response = f.calls.at(-1);
  f.model.body = 'new body';
  await submit(f, Error('lost'));
  response.resolve(page([receipt({ State: 'invocation_received', Invocation: 'turn-2' })])); await loading;
  assert.equal(f.model.status, 'pending', 'old command query cannot resolve the new command');
  assert.equal(f.model.receipt, undefined, 'previous command is not the current receipt');
  assert.equal(f.model.command.Command, 'command-2');
}
{
  const old = fixture(), active = fixture();
  const loading = old.model.refresh(); old.model.dispose();
  old.calls.at(-1).resolve(page([receipt()])); await loading;
  assert.deepEqual(old.model.entries, []);
  assert.equal(active.model.status, 'idle', 'disposed Run response cannot affect another controller');
}
console.log('Lane receipt reconciliation, pagination, identity and response ordering: PASS');
