import assert from 'node:assert/strict';
import { SettingsController } from './project-settings-model.js';

const digest = Array(32).fill(7);
const limits = { Concurrency: 2, Budget: { MaxSteps: null, InputTokens: 0, OutputTokens: null, ReasoningTokens: null, CostMicros: null, WallMilliseconds: null } };
const context = { Project: 'p', Principal: 'operator', AuthorityRevision: 'authority-1', Mutations: true, CrewCeiling: limits, ProjectCeiling: limits };
let policy = { Project: 'p', Revision: 0 }, failure = '', calls = [], serial = 0;
const api = async (route, body) => {
  calls.push([route, structuredClone(body)]);
  if (route === '/api/settings/query') return structuredClone(context);
  if (route === '/api/flow/policy/query') return structuredClone(policy);
  if (failure === 'denied') throw Object.assign(new Error('authority_denied'), { definitive: true });
  if (route === '/api/flow/policy') {
    policy = { ...body, Revision: body.ExpectedRevision + 1, Principal: context.Principal, AuthorityRevision: context.AuthorityRevision, Digest: digest, CrewCeiling: limits, ProjectCeiling: limits };
    if (failure === 'lost') throw new Error('response lost');
    return structuredClone(policy);
  }
  throw Error('unexpected route: ' + route);
};
const m = new SettingsController('p', api, () => {}, () => `command-${++serial}`);
assert.equal(m.canMutate, false);
await m.refresh();
assert.equal(m.canMutate, true);
await m.savePolicy(limits, 'new admissions', m.policy.Revision);
assert.equal(m.command.state, 'accepted');
assert.equal(m.policy.Revision, 1);
failure = 'lost';
await m.savePolicy(limits, 'second', m.policy.Revision);
assert.equal(m.command.state, 'pending');
const original = structuredClone(m.command.payload);
await m.refresh();
await m.savePolicy(limits, 'must not replace pending');
assert.deepEqual(m.command.payload, original);
failure = 'denied';
await m.retry();
assert.equal(m.command.state, 'pending', 'denial after response loss cannot prove original rejection');
failure = '';
await m.retry();
assert.equal(m.command.state, 'accepted');
assert.deepEqual(calls.filter(([r]) => r === '/api/flow/policy').at(-1)[1], original);
failure = 'denied';
await m.savePolicy(limits, 'denied', m.policy.Revision);
assert.equal(m.command.state, 'rejected');
assert.equal(m.canMutate, false);
failure = '';
await m.refresh();
const reconnected = new SettingsController('p', api, () => {});
await reconnected.refresh();
assert.deepEqual(reconnected.policy, policy);
assert.equal(calls.some(([r]) => r.startsWith('/api/studio/')), false, 'budget settings do not query diagnostics or execution approvals');
assert.equal(calls.some(([r]) => /claim|dispatch|settle|cancel/.test(r)), false);
// A form must submit its own base revision, not a later query revision.
const baseRevision = m.policy.Revision;
policy = { ...policy, Revision: baseRevision + 1, Limits: { ...limits, Budget: { ...limits.Budget, InputTokens: 500 } } };
await m.refresh();
const beforeConflict = calls.length;
await assert.rejects(() => m.savePolicy(limits, 'old form', baseRevision), /충돌/);
assert.equal(calls.length, beforeConflict, 'stale draft must not submit a mutation');

context.Project = 'wrong';
await m.refresh();
assert.equal(m.canMutate, false);
console.log('PASS: settings limits, exact receipts, stale/uncertain recovery and reconnect');
