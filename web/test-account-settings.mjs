import assert from 'node:assert/strict';
import { AccountSettingsController, loginDestination } from './account-settings-model.js';

let current = [], saved, lost = true, calls = [], next = 0;
const api = async (route, body) => {
  calls.push([route, structuredClone(body)]);
  if (route.endsWith('/connections')) return [];
  if (route.endsWith('/query')) return { Project: 'project', Accounts: current };
  if (route.endsWith('/command')) {
    saved ??= { ...body, Account: { ID: 'a', Revision: 1, Name: body.Name, Provider: 'openai', Auth: 'required', Active: false, Priority: 0, Workspace: '', CredentialRevision: '' } };
    current = [saved.Account];
    if (lost) throw new Error('secret-response-must-not-appear');
    return saved;
  }
};
const m = new AccountSettingsController('project', api, () => {}, () => `id-${++next}`);
await m.refresh();
await m.submit('create', { Name: 'primary' });
assert.equal(m.command.state, 'pending');
assert.equal(m.canMutate, false);
assert.ok(!JSON.stringify(m).includes('secret-response-must-not-appear'));
await m.refresh();
assert.equal(m.command.state, 'pending', 'snapshot does not prove command identity');
lost = false;
await m.retry();
assert.equal(m.command.state, 'accepted');
assert.deepEqual(calls.filter(([r]) => r.endsWith('/command'))[0], calls.filter(([r]) => r.endsWith('/command'))[1]);
await assert.rejects(() => m.submit('rename', { Account: 'a', Revision: 0, Name: 'new' }), /계정 상태/);
assert.equal(loginDestination('https://auth.openai.com/oauth/authorize?state=one-time').hostname, 'auth.openai.com');
for (const url of ['javascript:alert(1)', 'https://evil.invalid/oauth/authorize', 'https://auth.openai.com@evil.invalid/oauth/authorize', 'https://auth.openai.com:444/oauth/authorize']) assert.throws(() => loginDestination(url));
let opened = '';
m.api = async route => route.endsWith('/begin') ? { ID: 'attempt', URL: 'https://auth.openai.com/oauth/authorize?state=one-time' } : { ID: 'attempt', State: 'activated' };
await m.begin('a', 1, url => { opened = url; });
assert.match(opened, /one-time/);
assert.ok(!JSON.stringify(m).includes('one-time'));
await m.loginAction('status');
assert.equal(m.login.State, 'activated');
assert.ok(!JSON.stringify(m).includes('URL'));
m.api = async () => ({ ID: 'attempt', State: 'timed_out' });
await m.loginAction('status');
assert.equal(m.login.State, 'timed_out', 'use exact Studio terminal state');
m.login = { ID: 'old-session-attempt', State: 'waiting' };
let begins = 0;
m.api = async (route, body) => {
  if (route.endsWith('/connections')) return [];
  if (route.endsWith('/query')) return { Project: 'project', Accounts: current };
  if (route.endsWith('/status')) return { ID: body.Attempt, State: 'untracked' };
  begins++;
  return { ID: 'new-session-attempt', URL: 'https://auth.openai.com/oauth/authorize?state=new-handoff' };
};
await m.refresh();
await m.loginAction('status');
assert.equal(m.login.State, 'untracked');
assert.equal(begins, 0, 'unowned status never replays begin');
await m.begin('a', 1, () => {});
assert.equal(begins, 1);
assert.equal(m.login.ID, 'new-session-attempt');
// Cached HTTP quota appears on the next query, without an implicit /observe.
const storageWrites = [];
globalThis.sessionStorage = { getItem: () => null, setItem: (...v) => storageWrites.push(v), removeItem() {} };
globalThis.localStorage = { setItem() { throw Error('quota must not persist in localStorage'); } };
let used = 25;
const quotaCalls = [];
const quotaAccount = () => ({ ID: 'quota', Revision: 1, Active: true, Auth: 'ready', Usage: {
  ObservedAt: `2026-10-03T01:0${used === 0 ? 1 : 0}:00Z`, Binding: 'private-quota-binding',
  Windows: [{ Name: 'primary', Duration: 18e12, UsedPercent: used, ResetAt: '2026-10-03T06:00:00Z', Headers: 'private-raw-header' }],
}, Authorization: 'private-authorization' });
const quotaModel = new AccountSettingsController('project', async route => {
  quotaCalls.push(route);
  return { Project: 'project', Accounts: [quotaAccount()] };
}, () => {});
await quotaModel.refresh();
assert.equal(quotaModel.accounts[0].Usage.Windows[0].UsedPercent, 25);
used = 0;
await quotaModel.refresh();
assert.equal(quotaModel.accounts[0].Usage.Windows[0].UsedPercent, 0, 'reported zero remains known');
assert.equal(quotaModel.accounts[0].Usage.ObservedAt, '2026-10-03T01:01:00Z');
assert.ok(quotaCalls.every(route => route.endsWith('/query')));
assert.doesNotMatch(JSON.stringify(quotaModel), /private-|Headers|Authorization|Binding/);
assert.deepEqual(storageWrites, [], 'queries never persist quota or provider material');
delete globalThis.sessionStorage;
delete globalThis.localStorage;
console.log('PASS: account exact retry, cached quota query, safe OAuth handoff and no secret retention');
