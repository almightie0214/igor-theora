import assert from 'node:assert/strict';
import { SettingsController } from './project-settings-model.js';
import { AccountSettingsController } from './account-settings-model.js';
import { PermissionController } from './permission-model.js';
import { LaneMessageController } from './lane-messages-model.js';
import { recoveryStore, commandStatus } from './recovery-store.js';

const values = new Map();
globalThis.sessionStorage = { getItem:k => values.get(k), setItem:(k,v) => values.set(k,v) };
const copy = structuredClone;
let receipt, writes = 0, authenticated = true, lose = true;
const api = async (route, body) => {
  if (!authenticated) throw Object.assign(Error('HTTP 401'), { definitive:true });
  if (route === '/api/flow/policy') {
    if (!receipt) { writes++; receipt = { ...copy(body), Revision:body.ExpectedRevision + 1, Digest:Array(32).fill(1) }; }
    assert.equal(body.CommandID, receipt.CommandID);
    assert.deepEqual(body.Limits, receipt.Limits);
    if (lose) throw Error('connection lost after commit');
    return copy(receipt);
  }
  if (route === '/api/settings/query') return { Project:body.Project, Principal:'operator', AuthorityRevision:'a', Mutations:true, CrewCeiling:{}, ProjectCeiling:{} };
  if (route === '/api/flow/policy/query') return copy(receipt);
  if (route === '/api/studio/profiles/query') return [];
  throw Error(route);
};
const original = new SettingsController('p',api,()=>{});
await original.submit('/api/flow/policy', { Project:'p', CommandID:'original', ExpectedRevision:0, Limits:{Concurrency:2}, Reason:'user choice' });
assert.equal(writes,1);
authenticated = false;
let restored = new SettingsController('p',api,()=>{});
assert.equal(restored.command.state,'pending');
await restored.retry();
assert.equal(restored.command.state,'pending','a rejected retry cannot erase an earlier commit');
authenticated = true; lose = false;
restored = new SettingsController('p',api,()=>{});
await restored.retry();
assert.equal(restored.command.state,'accepted');
assert.equal(writes,1,'reload and reauthentication never generate a second effect');
assert.equal(new SettingsController('other',api,()=>{}).command.state,'idle');

// Persist-before-send includes storage quota denial, not only offline transport.
sessionStorage.setItem = () => { throw Error('quota'); };
const blocked = new SettingsController('blocked',async()=>{ throw Error('must not send'); },()=>{});
await blocked.submit('/api/flow/policy',{Project:'blocked',CommandID:'not-sent'});
assert.match(blocked.recoveryError,/복구 정보/);
sessionStorage.setItem = (k,v) => values.set(k,v);

// A restarted server need not retain previews. Durable owner evidence resolves
// an old approval without extending its expiry or executing a new approval.
const target = { Kind:'process', Run:'r' };
const approval = { Project:'p', Command:'issued', ApprovedAt:'2020-01-01T00:00:00Z', ExpiresAt:'2020-01-01T01:00:00Z' };
const permission = new PermissionController('p',async()=>{ throw Error('lost'); },()=>{});
permission.preview = { ID:'issued', Approval:approval, Target:target, ValidUntil:new Date(Date.now()+60000).toISOString() };
permission.current = permission.mutable = true;
await permission.approve(true);
let approvals = 0;
const renewed = new PermissionController('p',async(route) => {
  if (route.endsWith('/approve')) { approvals++; throw Error('old preview unavailable'); }
  if (route.endsWith('/delegation/query')) return { Delegation:{ ID:'a',Payload:approval }, Expired:true, Revocations:[{Command:'revoked'}] };
  if (route.endsWith('/permissions')) return [{...target,DelegationID:'a',DelegationCommand:'issued'}];
  return {Project:'p',Mutations:true};
},()=>{});
assert.equal(renewed.preview,null,'unapproved preview never becomes restored authority');
await renewed.reconcile();
assert.equal(renewed.pending,null); assert.equal(approvals,0);
assert.equal(renewed.statuses.get('r').Expired,true);
assert.equal(renewed.statuses.get('r').Delegation.Payload.ExpiresAt,approval.ExpiresAt);

const laneTarget = { Project:'p', Goal:'g', Run:'run', Agent:'agent' };
const lane = new LaneMessageController(laneTarget,async()=>{throw Error('lost');});
lane.body = 'unsaved memo'; lane.persist();
assert.equal(new LaneMessageController(laneTarget,api).body,'unsaved memo');
await lane.submit();
const memo = new LaneMessageController(laneTarget,async(route,body)=>({Run:'agent',Entries:[{Run:'agent',Command:lane.command.Command,Body:'unsaved memo',Kind:'note',Sequence:1,State:'waiting'}],Next:1,More:false}));
await memo.refresh(); assert.equal(memo.status,'accepted');
assert.equal(new LaneMessageController({...laneTarget,Agent:'other'},api).command,undefined);

// Only the non-secret attempt identity survives the OAuth handoff.
const account = new AccountSettingsController('oauth',async()=>({ID:'attempt',URL:'https://auth.openai.com/oauth/authorize?state=OAUTH_SECRET'}),()=>{});
account.freshness='current'; account.mutations=true;
await account.begin(undefined,undefined,()=>{});
assert.equal(new AccountSettingsController('oauth',api,()=>{}).login.ID,'attempt');
assert.doesNotMatch([...values.values()].join(''),/OAUTH_SECRET|Authorization|Bearer|URL/);
assert.deepEqual(recoveryStore('unused','p').read(),null);
console.log('PASS: reload/auth exact recovery, single effect, storage failure, project/lane isolation, expired/revoked permission, OAuth exclusion');

assert.match(commandStatus({command:{state:'rejected',errorStatus:403}}),/관리자에게 권한/);
assert.match(commandStatus({command:{state:'pending',errorStatus:401}}),/인증.*갱신/);
assert.match(commandStatus({command:{state:'rejected',reason:'role_catalog_changed'}}),/계정 목록.*새로고침/);
