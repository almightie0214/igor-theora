import assert from 'node:assert/strict';
import { RoleSettingsController, roleDraft, roles } from './role-settings-model.js';
const route = { Role: 'implementer', Provider: 'openai', Model: 'observed-model', Protocol: 'codex', Effort: 'high', RequiredCapabilities: ['text'] };
let config = { Project: 'p', Revision: 1, Digest: Array(32).fill(1), Registry: { Roles: [{ ID: 'implementer' }], Agents: [{ ID: 'employee', Role: 'implementer', Tools: { Authority: 'preserve' } }] }, Routes: [route], Contracts: [{ Content: 'preserve' }] };
let lost = false, invalid = false, calls = [], receipt;
const api = async (path, body) => {
  calls.push([path, structuredClone(body)]);
  if (path === '/api/settings/query') return { Project: 'p', Mutations: true };
  if (path === '/api/crew/current') return structuredClone(config);
  if (path === '/api/crew/query') return structuredClone(receipt);
  if (path === '/api/studio/role/validate') return { Project: 'p', Revision: body.Revision, Route: body.Route, Valid: !invalid, Issues: invalid ? [{ Code: 'unsupported_model' }] : [] };
  if (path === '/api/crew/publish') {
    receipt ??= { ...body, Revision: body.ExpectedRevision + 1, Digest: Array(32).fill(2) };
    config = receipt;
    if (lost) throw new Error('lost reply');
    return structuredClone(receipt);
  }
  throw new Error(path);
};
const c = new RoleSettingsController('p', api, () => {}, () => 'cmd');
await c.refresh();
const draft = roleDraft(config, 'implementer');
draft.Model = 'new-model';
invalid = true;
await c.save(draft, 1);
assert.equal(c.validation.Valid, false);
assert.equal(calls.some(([p]) => p === '/api/crew/publish'), false);
invalid = false; lost = true;
await c.save(draft, 1);
assert.equal(c.command.state, 'pending');
assert.equal(c.canMutate, false);
const original = structuredClone(c.command.payload);
assert.deepEqual(original.Registry.Agents[0].Tools, { Authority: 'preserve' });
assert.equal(Object.hasOwn(original, 'Materials'), false);
assert.deepEqual(original.Contracts, [{ Content: 'preserve' }]);
await c.refresh();
await c.save({ ...draft, Model: 'must-not-send' }, 2);
assert.deepEqual(c.command.payload, original);
lost = false;
await c.retry();
assert.equal(c.command.state, 'accepted');
assert.deepEqual(calls.filter(([p]) => p === '/api/crew/publish').map(([, b]) => b), [original, original]);
assert.equal(c.current.Revision, 2);
await assert.rejects(c.save(draft, 1), /revision/);
await c.lookup(2);
assert.equal(c.history.Revision, 2);
assert.equal(route.Model, 'observed-model');
assert.equal(calls.some(([p]) => /claim|approve|policy$|dispatch/.test(p)), false);
assert.deepEqual(roles.map(([id]) => id), ['implementer', 'reviewer', 'fixer', 'maestro-conductor', 'budget-conductor']);
// Model changes across all role IDs preserve unrelated authority.
for (const role of roles.map(([id]) => id)) {
  config = { ...config, Revision: 10, Registry: { ...config.Registry, Roles: [{ ID: role }] }, Routes: [{ ...route, Role: role }] };
  receipt = null;
  const pool = new RoleSettingsController('p', api, () => {}, () => `pool-${role}`);
  await pool.refresh();
  const selected = roleDraft(config, role);
  selected.Model = 'another-model';
  await pool.save(selected, 10);
  assert.equal(pool.command.state, 'accepted');
  assert.equal(pool.command.payload.Routes[0].Model, 'another-model');
}
// A plausible revision with different content is not an accepted receipt.
const mismatch = new RoleSettingsController('p', async (path, body) => {
  const value = await api(path, body);
  if (path === '/api/crew/publish') value.Registry = { Roles: [], Agents: [] };
  return value;
}, () => {}, () => 'mismatch');
receipt = null;
await mismatch.refresh();
await mismatch.save(roleDraft(config, 'budget-conductor'), config.Revision);
assert.equal(mismatch.command.state, 'pending');
console.log('PASS: role validation, all model-only roles, immutable config, exact retry, stale draft and receipt mismatch');
