import assert from 'node:assert/strict';
import { fastOption, selectedRoute, selectionIssues, routeSummary, routeModels, globalRoleRoute } from './role-model-picker.js';
import { RoleSettingsController } from './role-settings-model.js';

const model = { ID: 'model', DisplayName: 'Model', Efforts: ['high'], Tiers: ['', 'priority'], TierOptions: [{ ID: 'priority', Name: 'Fast' }] };
const account = { ID: 'a', Provider: 'openai', Protocol: 'codex-oauth', CatalogRevision: 'observed', Models: [model] };
const draft = { Role: 'implementer', FixedAccount: 'a', Model: 'model', Effort: 'high', Tier: 'priority' };
const policy = { ID: 'openai', Revision: '1' };
assert.equal(fastOption(model).ID, 'priority');
assert.equal(fastOption({ ...model, Tiers: [''] }), undefined, 'display metadata alone cannot grant Fast');
assert.deepEqual(selectedRoute(draft, [account], policy).CatalogRevisions, { a: 'observed' });
assert.equal(draft.Protocol, undefined, 'projection does not mutate the draft');
assert.match(selectionIssues(draft, [])[0], /로그인/);
assert.match(selectionIssues(draft, [{ ...account, Issue: 'account_access_denied' }])[0], /지원/);
assert.match(selectionIssues(draft, [{ ...account, Issue: 'catalog_refresh_required' }])[0], /지원/);
assert.equal(selectionIssues({ ...draft, Effort: 'low', Tier: 'fast' }, [account]).length, 1);
assert.equal(selectionIssues({ ...draft, Tier: '' }, [account]).length, 0);

const global = globalRoleRoute({ ...draft, Provider: 'openai', Protocol: 'codex-oauth', ApprovedPool: ['a'], CatalogRevisions: { a: 'old' } });
assert.equal(global.FixedAccount, undefined);
assert.equal(global.ApprovedPool, undefined);
assert.deepEqual(global.CatalogRevisions, {});
const foreign = { ...account, ID: 'foreign', Provider: 'other', Protocol: 'other-protocol', Models: [{ ...model, Efforts: ['low'] }] };
assert.deepEqual(routeModels(global, [foreign, account])[0].Efforts, ['high']);
assert.equal(selectionIssues({ ...global, Effort: 'low' }, [foreign, account]).length, 1, 'same model ID from another provider cannot grant support');
assert.equal(selectedRoute(global, [foreign, { ...account, CatalogRevision: '' }, account]).Provider, 'openai');

const pool = { ...draft, FixedAccount: '', ApprovedPool: ['a', 'b'] };
const poolAccounts = [account, { ...structuredClone(account), ID: 'b' }];
const unchanged = JSON.stringify([pool, poolAccounts]);
assert.deepEqual(routeSummary(pool, poolAccounts), { model: 'Model', speed: 'Fast' });
assert.equal(JSON.stringify([pool, poolAccounts]), unchanged, 'summarizing a pool never selects an account or changes its route');
assert.match(routeSummary(pool, [account]).speed, /관측/);
poolAccounts[1].Models[0].TierOptions = [];
assert.match(routeSummary(pool, poolAccounts).speed, /불일치/);
poolAccounts[1].Models[0].DisplayName = 'Different';
assert.match(routeSummary(pool, poolAccounts).model, /불일치/);
poolAccounts[1].Issue = 'catalog_refresh_required';
assert.match(routeSummary(pool, poolAccounts).speed, /만료/);

const config = { Project: 'p', Revision: 1, SchemaVersion: 1, Digest: Array(32).fill(1), Registry: { Roles: [{ ID: 'implementer' }, { ID: 'reviewer' }] }, Routes: [] };
const calls = [];
const controller = new RoleSettingsController('p', async (path, body) => {
  calls.push([path, body]);
  if (path === '/api/crew/current') return config;
  if (path === '/api/settings/query') return { Project: 'p', Mutations: true };
  if (path === '/api/studio/role/validate') return { ...body, Valid: body.Route.Role !== 'reviewer', Issues: body.Route.Role === 'reviewer' ? [{ Code: 'unsupported_capability' }] : [] };
  throw new Error('publish must not occur');
}, () => {});
await controller.refresh();
await controller.saveRoutes([draft, { ...draft, Role: 'reviewer', RequiredCapabilities: ['tool_call'] }], 1);
assert.equal(calls.filter(([path]) => path === '/api/studio/role/validate').length, 2);
assert.equal(calls.some(([path]) => path === '/api/crew/publish'), false, 'copy is all-or-nothing after per-role checks');
assert.equal(controller.command.state, 'idle');
assert.match(controller.error, /독립 검토/);
console.log('PASS: observed Fast ID, unsupported selections and per-role atomic copy validation');
