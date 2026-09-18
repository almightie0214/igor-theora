import assert from 'node:assert/strict';
import { webcrypto } from 'node:crypto';
import { RunDetailController } from './run-detail-model.js';
import { createAPI } from './tasks-model.js';

globalThis.crypto ??= webcrypto;
const stored = new Map();
globalThis.sessionStorage = {
  getItem(key) { return stored.get(key) ?? null; },
  setItem(key, value) { stored.set(key, value); },
  removeItem(key) { stored.delete(key); },
};
const revision = { ID: 'task-graph', Revision: 3, Digest: [1, 2, 3] };
const projection = { Flow: { Status: 'ok', Data: {
  Runtime: { Snapshot: { Bundle: { Project: 'p', ID: 'g', Tasks: [{ ID: 't', Graph: { Revision: revision } }] } } },
  Scope: { Revision: 4 }, Control: { Revision: 2, Paused: false },
} } };
const receipt = p => ({ Kind: 'execution_wake', Project: p.Project, Goal: p.Goal, Task: p.Task, CommandID: p.CommandID,
  Revision: p.ExpectedRevision, ScopeRevision: p.ExpectedScopeRevision, ControlRevision: p.ExpectedControlRevision,
  Sources: [{ Run: 'owner-selected-source', ResultDigest: [8, 9] }] });
const controller = api => {
  const model = new RunDetailController('p', 'g', 't', { ID: 'goal-graph', Revision: 1 }, api);
  model.refresh = async () => {};
  return model;
};

const calls = [];
let lose = true;
const api = async (route, body) => {
  calls.push([route, structuredClone(body)]);
  if (route === '/api/execution/query') return structuredClone(projection);
  assert.equal(route, '/api/development/wake');
  if (!body.ResumeStopped) return { Active: 0 };
  if (lose) { lose = false; throw Error('response lost after owner commit'); }
  return receipt(body);
};
const first = controller(api);
assert.equal(calls.length, 0, 'loading presentation state must not wake execution');
await first.wake();
assert.deepEqual(calls[0], ['/api/development/wake', { Project: 'p', Goal: 'g', Task: 't' }]);
await first.wake(true);
assert.ok(first.wakePending?.unresolved, 'lost response must preserve original operator intent');
const original = structuredClone(first.wakePending.payload);
assert.deepEqual(original.ExpectedRevision, revision);
for (const field of ['Run', 'SourceRun', 'Reservation', 'BudgetReference', 'MaxRounds', 'Gate', 'Cancelled']) {
  assert.equal(field in original, false, `${field} is owner-only material`);
}
const reopened = controller(api);
assert.deepEqual(reopened.wakePending.payload, original, 'tab reopen retains exact pending command');
const before = calls.length;
await reopened.retryWake();
assert.equal(calls.length, before + 1, 'replay cannot acquire a different source with a fresh query');
assert.deepEqual(calls.at(-1)[1], original);
assert.equal(reopened.wakePending, null);

stored.clear();
const deniedCalls = [];
const denied = controller(async (route, body) => {
  deniedCalls.push([route, body]);
  if (route === '/api/execution/query') return structuredClone(projection);
  throw Object.assign(Error('scope changed after observation'), { definitive: true, status: 409 });
});
await denied.wake(true);
assert.equal(denied.wakePending, null, 'definitive refusal needs a new explicit request');
assert.deepEqual(deniedCalls.map(([route]) => route), ['/api/execution/query', '/api/development/wake']);
assert.match(denied.wakeMessage, /수락되지/);

stored.clear();
let attempts = 0;
const uncertain = controller(async (route, body) => {
  if (route === '/api/execution/query') return structuredClone(projection);
  if (attempts++ === 0) throw Error('lost response');
  throw Object.assign(Error('authority withdrawn'), { definitive: true, status: 403 });
});
await uncertain.wake(true);
const uncertainPayload = structuredClone(uncertain.wakePending.payload);
await uncertain.retryWake();
assert.deepEqual(uncertain.wakePending.payload, uncertainPayload, 'later denial cannot erase earlier transport uncertainty');

stored.clear();
const originalWrite = sessionStorage.setItem;
sessionStorage.setItem = () => { throw Error('storage unavailable'); };
let dispatched = 0;
const unavailable = controller(async route => {
  if (route === '/api/execution/query') return structuredClone(projection);
  dispatched++;
});
await unavailable.wake(true);
assert.equal(dispatched, 0, 'unpersisted operator intent must not dispatch');
sessionStorage.setItem = originalWrite;

let transported = 0;
const publicAPI = createAPI('session', async () => { transported++; });
for (const suffix of ['workspace/recover', 'gate/confirm-stopped', 'reconcile', 'integration/settle', 'integration/reenter', 'resume']) {
  await assert.rejects(publicAPI(`/api/development/${suffix}`, { Project: 'p' }), /지원하지/);
}
assert.equal(transported, 0, 'removed stage commands must not reach transport');
console.log('execution wake: task-scoped intent, exact response-loss replay, current-scope refusal, storage fence and removed routes verified');
