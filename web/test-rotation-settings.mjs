import assert from 'node:assert/strict';
import { RotationSettingsController, rotationModes } from './rotation-settings-model.js';

let policy = { Provider: 'openai', Revision: 0, Mode: 'continuity' }, lost = true;
const calls = [], receipts = new Map();
const api = async (route, body) => {
  calls.push([route, structuredClone(body)]);
  if (route === '/api/settings/query') return { Project: 'p', Mutations: true };
  if (route.endsWith('/rotation/query')) return structuredClone(policy);
  if (route === '/api/resources/query') return { Project: 'p', Studio: { Status: 'ok', Data: { Entries: [], Next: 0, More: false } } };
  if (route.endsWith('/rotation')) {
    if (!receipts.has(body.Command)) {
      if (body.ExpectedRevision !== policy.Revision) throw Object.assign(new Error('conflict'), { definitive: true });
      policy = { Provider: body.Provider, Revision: policy.Revision + 1, Mode: body.Mode };
      receipts.set(body.Command, structuredClone(policy));
    }
    if (lost) throw new Error('lost');
    return receipts.get(body.Command);
  }
  throw new Error('unexpected route');
};
const m = new RotationSettingsController('p', api, () => {}, () => `c${receipts.size}`);
await m.refresh();
assert.equal(m.canMutate, true);
assert.deepEqual(Object.keys(rotationModes), ['continuity', 'sequential']);
await assert.rejects(() => m.save('unsupported', 0));
await m.save('sequential', 0);
assert.equal(m.command.state, 'pending');
await m.save('continuity', 0);
assert.equal(receipts.size, 1);
await m.refresh();
assert.equal(m.command.state, 'pending');
lost = false;
await m.retry();
assert.equal(m.command.state, 'accepted');
const writes = calls.filter(([r]) => r.endsWith('/rotation'));
assert.deepEqual(writes[0], writes[1]);
assert.equal(m.policy.Revision, 1);
await assert.rejects(() => m.save('headroom', 1));
policy.Revision = 2;
await m.save('continuity', 1);
assert.equal(m.command.state, 'rejected');
assert.equal(m.canMutate, false);
await m.refresh();
assert.equal(m.policy.Revision, 2);
const reconnect = new RotationSettingsController('p', api, () => {});
await reconnect.refresh();
assert.deepEqual(reconnect.policy, policy);
const bad = new RotationSettingsController('p', async (r, b) => r.endsWith('/rotation') ? { Provider: 'other', Revision: 3, Mode: 'continuity' } : api(r, b), () => {});
await bad.refresh(); await bad.save('continuity', 2);
assert.equal(bad.command.state, 'pending');
assert.equal(bad.command.retryable, true);
console.log('PASS: rotation validation, lost reply exact retry, stale CAS, reconnect and receipt identity');
