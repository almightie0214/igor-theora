import assert from 'node:assert/strict';
import { AccountSettingsController } from './account-settings-model.js';

let requests = [], release;
const account = { ID: 'one', Revision: 3, Active: true, Auth: 'ready' };
const observation = {
  Project: 'project', Account: 'one',
  Catalog: { Revision: 'catalog-new', ObservedAt: '2026-09-10T00:00:00Z', Binding: { private: 'never-retain' }, Models: [{ ID: 'model', Efforts: ['medium'], Capabilities: ['text', 'tool_call'], diagnostic: 'never-retain' }] },
  Quota: { Revision: 'quota-new', Windows: [{ Name: 'primary', UsedPercent: null, diagnostic: 'never-retain' }] },
};
const controller = new AccountSettingsController('project', async (route, body) => {
  requests.push({ route, body });
  if (route.endsWith('/connections')) return [];
  if (route.endsWith('/query')) return { Project: 'project', Mutations: true, Accounts: [account] };
  return new Promise(resolve => { release = () => resolve(observation); });
}, () => {});
await controller.refresh();
const pending = controller.observe('one');
await controller.observe('one');
assert.equal(requests.filter(r => r.route.endsWith('/observe')).length, 1, 'duplicate clicks cannot issue another observation');
release(); await pending;
assert.deepEqual(requests.at(-1), { route: '/api/studio/accounts/observe', body: { Project: 'project', Account: 'one' } });
assert.equal(controller.observation.AccountRevision, 3);
assert.equal(controller.observation.Catalog.Revision, 'catalog-new');
assert.equal(controller.observation.Quota.Windows[0].UsedPercent, null, 'unknown quota stays unknown');
assert.equal(JSON.stringify(controller.observation).includes('never-retain'), false);
observation.Catalog.Models[0].Efforts.push('changed');
assert.deepEqual(controller.observation.Catalog.Models[0].Efforts, ['medium']);
controller.api = async () => ({ ...observation, Quota: { Revision: 'quota-unreported', Windows: null } });
await controller.observe('one');
assert.equal(controller.observation.Catalog.Revision, 'catalog-new', 'unreported quota must not discard the valid new catalog');
assert.deepEqual(controller.observation.Quota.Windows, [], 'unreported windows are empty evidence, not zero usage');
controller.api = async () => { throw Error('private-provider-error'); };
await controller.observe('one');
assert.equal(controller.observation, null, 'failed refresh must not advertise previous observation');
assert.ok(!controller.error.includes('private-provider-error'));
controller.api = async () => ({ ...observation, Account: 'foreign' });
await controller.observe('one');
assert.equal(controller.observation, null, 'foreign account evidence rejected');
controller.mutations = false;
controller.api = async () => { assert.fail('read-only view must not request a new owner observation'); };
await controller.observe('one');
console.log('PASS: account observation refresh, request fencing, identity and sanitized evidence');
