import assert from 'node:assert/strict';
import { PermissionController } from './permission-model.js';
const target = {Kind:'process',Run:'run',Workspace:'/work',Scratch:'/scratch',ApprovalID:'',Finished:false};
const approval = {Project:'p',Command:'issued',ScopeDigest:[1],ApprovedAt:new Date().toISOString(),ExpiresAt:new Date(Date.now()+3600000).toISOString()};
const preview = {ID:'issued',Target:target,Approval:approval,ValidUntil:new Date(Date.now()+300000).toISOString()};
let calls=[],lost=false,receipt=null,deny=false;
const api=async(route,body)=>{
 calls.push([route,structuredClone(body)]);
 if(route==='/api/settings/query')return {Project:'p',Mutations:true};
 if(route==='/api/development/permissions')return [structuredClone(target)];
 if(route==='/api/development/permission/preview')return structuredClone(preview);
 if(route==='/api/studio/profile/query'){if(!receipt)throw new Error('missing');return {Approval:receipt};}
 if(deny)throw Object.assign(new Error('denied'),{definitive:true});
 receipt={ID:'approved',Payload:structuredClone(approval)};
 if(lost)throw new Error('lost');
 return structuredClone(receipt);
};
const m=new PermissionController('p',api,()=>{});
await m.refresh();await m.inspect(target,1);await m.approve(false);assert.equal(receipt,null);
lost=true;await m.approve(true);assert.ok(m.pending);const original=structuredClone(m.pending.body);
await m.inspect(target,8);assert.deepEqual(m.pending.body,original);
await m.reconcile();assert.equal(m.pending,null,'durable query resolves lost approval');
assert.equal(calls.filter(([r])=>r.endsWith('/approve')).length,1,'query cannot approve twice');
await m.inspect(target,1);m.preview.ValidUntil=new Date(0).toISOString();await m.approve(true);assert.equal(m.preview,null);
await m.inspect(target,1);target.Workspace='/changed';await m.refresh();assert.equal(m.preview,null,'changed path invalidates preview');
assert.equal(calls.some(([,b])=>'ScopeDigest' in b || 'Approval' in b),false,'client never composes binding');
console.log('PASS: permission preview, explicit approval, stale scope and uncertain outcome');
// Late preview responses from a previous connection cannot restore approval UI.
let release;
const race=new PermissionController('p',async(route,body)=>route.endsWith('/preview')?new Promise(resolve=>{release=resolve;}):api(route,body),()=>{});
await race.refresh();
const inspecting=race.inspect(target,1);
race.reconnect(api);release(structuredClone(preview));await inspecting;
assert.equal(race.preview,null);
