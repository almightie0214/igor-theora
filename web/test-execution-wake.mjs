import assert from 'node:assert/strict';
import test from 'node:test';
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
  Runtime: { Snapshot: { Bundle: { Project: 'p', ID: 'g', Graph: { ID: 'goal-graph', Revision: 1 }, Tasks: [{ ID: 't', Graph: { Revision: revision } }] } } },
  Runs: [{ Run: 'stopped', Task: 't', Node: 'gate', Ordinal: 1 }],
  Scope: { Revision: 4 }, Control: { Revision: 2, Paused: false },
} }, Studio: { Status: 'ok', Data: { Runs: [] } } };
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

function deferred() {
  let resolve, reject;
  const promise = new Promise((done, fail) => { resolve = done; reject = fail; });
  return { promise, resolve, reject };
}

await test('reload before transport settles retains A through 401 and authenticated exact replay', async () => {
  stored.clear();
  const transport = deferred(), dispatched = deferred();
  const original = controller(async (route, payload) => {
    if (route === '/api/execution/query') return structuredClone(projection);
    dispatched.resolve(structuredClone(payload));
    return transport.promise;
  });
  const running = original.wake(true);
  const payload = await dispatched.promise;
  try {
    assert.equal(original.wakeRecovery.read().pending.unresolved, false, 'reload occurs before the first response');
    original.dispose();
    let authenticated = false;
    const replays = [];
    const restored = controller(async (route, request) => {
      assert.equal(route, '/api/development/wake', 'receipt retry must not select a new source');
      replays.push(structuredClone(request));
      if (!authenticated) throw Object.assign(Error('authentication expired'), { definitive: true, status: 401 });
      return receipt(request);
    });
    await restored.retryWake();
    assert.deepEqual(restored.wakePending?.payload, payload, '401 on replay does not disprove original delivery');
    assert.equal(restored.wakePending.unresolved, true);
    assert.deepEqual(restored.wakeRecovery.read().pending.payload, payload);
    authenticated = true;
    await restored.retryWake();
    assert.deepEqual(replays, [payload, payload]);
    assert.equal(restored.wakePending, null);
    assert.equal(restored.wakeRecovery.read().pending, null);
  } finally {
    transport.resolve(receipt(payload));
    await running;
  }
});

await test('disposal during preflight prevents POST, changed and refresh', async () => {
  stored.clear();
  const preflight = deferred();
  let posts = 0, changed = 0, refreshed = 0;
  const model = controller(async (route, payload) => {
    if (route === '/api/execution/query') return preflight.promise;
    posts++;
    return receipt(payload);
  });
  model.changed = () => { changed++; };
  model.refresh = async () => { refreshed++; };
  const running = model.wake(true);
  model.dispose();
  const beforeDispose = changed;
  preflight.resolve(structuredClone(projection));
  await running;
  assert.equal(posts, 0, 'a disposed preflight cannot dispatch a mutation');
  assert.equal(changed, beforeDispose, 'detached controls are not notified');
  assert.equal(refreshed, 0, 'detached controls do not start another query');
  assert.equal(model.wakeRecovery.read(), null, 'no command was created');
});

await test('late disposed A cannot erase B after remount confirms A', async () => {
  stored.clear();
  const firstReply = deferred(), firstPost = deferred(), nextReply = deferred(), nextPost = deferred();
  let changed = 0, refreshed = 0;
  const old = controller(async (route, payload) => {
    if (route === '/api/execution/query') return structuredClone(projection);
    firstPost.resolve(structuredClone(payload));
    return firstReply.promise;
  });
  old.changed = () => { changed++; };
  old.refresh = async () => { refreshed++; };
  const first = old.wake(true);
  const a = await firstPost.promise;
  old.dispose();
  const beforeDispose = changed;
  const current = controller(async (route, payload) => {
    if (route === '/api/execution/query') return structuredClone(projection);
    if (payload.CommandID === a.CommandID) return receipt(payload);
    nextPost.resolve(structuredClone(payload));
    return nextReply.promise;
  });
  await current.retryWake();
  const next = current.wake(true);
  const b = await nextPost.promise;
  try {
    assert.notEqual(b.CommandID, a.CommandID);
    const saved = structuredClone(current.wakeRecovery.read());
    firstReply.resolve(receipt(a));
    await first;
    assert.deepEqual(current.wakeRecovery.read(), saved, 'old A completion must not write the shared journal');
    const reopened = controller(async () => { assert.fail('restoring must not dispatch'); });
    assert.deepEqual(reopened.wakePending?.payload, b);
    assert.equal(reopened.wakePending.unresolved, true);
    assert.equal(changed, beforeDispose);
    assert.equal(refreshed, 0);
  } finally {
    current.dispose();
    nextReply.reject(Error('B response lost'));
    await next;
  }
});

await test('completion compares the persisted CommandID even in a live controller', async t => {
  for (const outcome of ['receipt', 'definitive refusal']) await t.test(outcome, async () => {
    stored.clear();
    const transport = deferred(), dispatched = deferred();
    const model = controller(async (route, payload) => {
      if (route === '/api/execution/query') return structuredClone(projection);
      dispatched.resolve(structuredClone(payload));
      return transport.promise;
    });
    const running = model.wake(true);
    const a = await dispatched.promise;
    const b = { payload: { ...a, CommandID: 'newer-pending-command' }, unresolved: false };
    model.wakeRecovery.write({ pending: b });
    if (outcome === 'receipt') transport.resolve(receipt(a));
    else transport.reject(Object.assign(Error('scope changed'), { definitive: true, status: 409 }));
    await running;
    assert.deepEqual(model.wakeRecovery.read(), { pending: b }, 'A cannot clear or update B');
    assert.deepEqual(model.wakePending?.payload, b.payload, 'live view adopts the current journal command');
    assert.equal(model.wakePending.unresolved, true);
  });
});

await test('polling refresh does not cancel a live wake preflight or receipt', async () => {
  stored.clear();
  const preflight = deferred(), transport = deferred(), dispatched = deferred();
  let queries = 0, posts = 0;
  const model = new RunDetailController('p', 'g', 't', { ID: 'goal-graph', Revision: 1 }, async (route, payload) => {
    if (route === '/api/execution/query') return ++queries === 1 ? preflight.promise : structuredClone(projection);
    assert.equal(route, '/api/development/wake');
    posts++;
    dispatched.resolve(structuredClone(payload));
    return transport.promise;
  });
  const running = model.wake(true);
  await model.refresh(true);
  preflight.resolve(structuredClone(projection));
  const payload = await dispatched.promise;
  await model.refresh(true);
  transport.resolve(receipt(payload));
  await running;
  assert.equal(posts, 1);
  assert.equal(queries, 4, 'preflight, two polls and the real post-wake refresh');
  assert.equal(model.wakePending, null);
  assert.equal(model.error, '');
  assert.deepEqual(model.attempts.map(attempt => attempt.Key), ['run:stopped']);
});

await test('journal read and completion write failures remain explicit and recoverable', async () => {
  stored.clear();
  const originalRead = sessionStorage.getItem, originalWrite = sessionStorage.setItem;
  let posts = 0;
  const model = controller(async (route, payload) => {
    if (route === '/api/execution/query') return structuredClone(projection);
    posts++;
    sessionStorage.setItem = () => { throw Error('completion storage unavailable'); };
    return receipt(payload);
  });
  try {
    sessionStorage.getItem = () => { throw Error('journal unavailable'); };
    await model.wake(true);
    assert.equal(posts, 0, 'cannot overwrite an unreadable journal');
    assert.match(model.wakeMessage, /저장하지 못|읽지 못/);
    sessionStorage.getItem = originalRead;
    await model.retryWake();
    assert.equal(posts, 1);
    assert.match(model.wakeMessage, /저장 실패/);
    assert.ok(model.wakePending?.unresolved, 'failed completion persistence retains the exact retry identity');
    const saved = model.wakeRecovery.read().pending;
    assert.deepEqual(model.wakePending.payload, saved.payload);
    sessionStorage.setItem = originalWrite;
    const restored = controller(async (_route, payload) => receipt(payload));
    await restored.retryWake();
    assert.equal(restored.wakeRecovery.read().pending, null);
  } finally {
    sessionStorage.getItem = originalRead;
    sessionStorage.setItem = originalWrite;
  }
});

await test('first definitive 409 resolves after journal cleanup failure and storage recovery', async t => {
  for (const failure of ['read', 'clear write']) await t.test(failure, async () => {
    stored.clear();
    const originalRead = sessionStorage.getItem, originalWrite = sessionStorage.setItem;
    const current = structuredClone(projection), requests = [];
    let rejectedID, failures = 0;
    const model = controller(async (route, payload) => {
      if (route === '/api/execution/query') return structuredClone(current);
      requests.push(structuredClone(payload));
      assert.deepEqual(model.wakeRecovery.read().pending.payload, payload, 'every POST retains its exact write-ahead intent');
      rejectedID ??= payload.CommandID;
      if (payload.CommandID !== rejectedID) return receipt(payload);
      if (requests.length === 1) {
        if (failure === 'read') sessionStorage.getItem = () => { failures++; throw Error('cleanup read unavailable'); };
        else sessionStorage.setItem = (key, raw) => {
          if (JSON.parse(raw).pending === null) { failures++; throw Error('cleanup write unavailable'); }
          originalWrite(key, raw);
        };
      }
      throw Object.assign(Error('scope changed after observation'), { definitive: true, status: 409 });
    });
    try {
      await model.wake(true);
      assert.equal(failures, 1, 'fault occurs only while completing the definitive refusal');
      assert.match(model.wakeMessage, /수락되지.*저장 실패/);
      assert.deepEqual(model.wakePending?.payload, requests[0]);
      sessionStorage.getItem = originalRead;
      sessionStorage.setItem = originalWrite;
      assert.deepEqual(model.wakeRecovery.read().pending.payload, requests[0]);
      await model.retryWake();
      assert.deepEqual(requests, [requests[0], requests[0]], 'explicit retry uses the original rejected payload');
      assert.equal(model.wakePending, null, 'a known first refusal must not become permanently uncertain');
      assert.equal(model.wakeRecovery.read().pending, null);
      assert.match(model.wakeMessage, /수락되지/);

      current.Flow.Data.Scope.Revision++;
      current.Flow.Data.Control.Revision++;
      const graph = current.Flow.Data.Runtime.Snapshot.Bundle.Tasks[0].Graph;
      graph.Revision = { ...graph.Revision, Revision: 4, Digest: [4, 5, 6] };
      await model.wake(true);
      assert.equal(requests.length, 3, 'a fresh intent is available after cleanup');
      assert.notEqual(requests[2].CommandID, rejectedID);
      assert.deepEqual(requests[2].ExpectedRevision, graph.Revision);
      assert.equal(requests[2].ExpectedScopeRevision, current.Flow.Data.Scope.Revision);
      assert.equal(requests[2].ExpectedControlRevision, current.Flow.Data.Control.Revision);
      assert.equal(model.wakePending, null);
    } finally {
      sessionStorage.getItem = originalRead;
      sessionStorage.setItem = originalWrite;
      model.dispose();
    }
  });
});

await test('earlier transport uncertainty survives a later 409 with journal cleanup failure', async () => {
  stored.clear();
  const originalWrite = sessionStorage.setItem, requests = [];
  let resolved = false;
  const model = controller(async (route, payload) => {
    if (route === '/api/execution/query') return structuredClone(projection);
    requests.push(structuredClone(payload));
    if (requests.length === 1) throw Error('response lost after owner commit');
    if (resolved) return receipt(payload);
    if (requests.length === 2) sessionStorage.setItem = () => { throw Error('cleanup unavailable'); };
    throw Object.assign(Error('scope changed'), { definitive: true, status: 409 });
  });
  try {
    await model.wake(true);
    const a = structuredClone(model.wakePending.payload);
    await model.retryWake();
    assert.match(model.wakeMessage, /원본 응답 미확인.*저장 실패/);
    sessionStorage.setItem = originalWrite;
    await model.retryWake();
    assert.deepEqual(model.wakePending, { payload: a, unresolved: true });
    assert.deepEqual(model.wakeRecovery.read().pending, model.wakePending);
    resolved = true;
    await model.retryWake();
    assert.deepEqual(requests, [a, a, a, a]);
    assert.equal(model.wakePending, null);
  } finally {
    sessionStorage.setItem = originalWrite;
    model.dispose();
  }
});

await test('retry after rejected A cleanup failure preserves a newer journal B', async () => {
  stored.clear();
  const originalRead = sessionStorage.getItem;
  let posts = 0;
  const model = controller(async (route, payload) => {
    if (route === '/api/execution/query') return structuredClone(projection);
    posts++;
    sessionStorage.getItem = () => { throw Error('cleanup read unavailable'); };
    throw Object.assign(Error('scope changed'), { definitive: true, status: 409 });
  });
  try {
    await model.wake(true);
    assert.match(model.wakeMessage, /수락되지.*저장 실패/);
    sessionStorage.getItem = originalRead;
    const b = { payload: { ...model.wakePending.payload, CommandID: 'newer-journal-command' }, unresolved: false };
    model.wakeRecovery.write({ pending: b });
    await model.retryWake();
    assert.equal(posts, 1, 'stale A does not dispatch after B replaces the journal');
    assert.deepEqual(model.wakeRecovery.read(), { pending: b }, 'A cleanup does not write B');
    assert.deepEqual(model.wakePending, { ...b, unresolved: true });
  } finally {
    sessionStorage.getItem = originalRead;
    model.dispose();
  }
});
