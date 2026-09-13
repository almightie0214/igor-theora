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
 if(route==='/api/development/delegation/query'){if(!receipt)throw new Error('missing');return {Delegation:receipt};}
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
let redraws = 0;
const polling = new PermissionController('p', api, () => redraws++);
await polling.refresh();
const settledDraws = redraws;
await polling.refresh(true);
assert.equal(redraws, settledDraws, 'unchanged background observations preserve permission form focus and checkbox state');

let releaseTargets;
const taskAPI = async (route, body) => {
 if (route === '/api/development/delegation/targets') {
  const values = body.Tasks.map(ref => ({Kind:'task',Run:`task:${ref.Task}`,...ref,ScopeDigest:[2],DelegationID:'grant',DelegationCommand:'issued'}));
  if (body.Tasks[0]?.Task === 'old') return new Promise(resolve => { releaseTargets = () => resolve(values); });
  return values;
 }
 if (route === '/api/development/delegation/query') return {Delegation:{ID:'grant',Payload:{Project:'p',Command:'issued',ScopeDigest:[1]}}};
 return api(route, body);
};
const initial = new PermissionController('p',taskAPI,()=>{},'permission-initial-test');
const oldTargets = initial.setTasks([{Goal:'g',Task:'old'}]);
await new Promise(resolve=>setImmediate(resolve));
initial.preview = preview;
void initial.setTasks([{Goal:'g',Task:'new'}]);
assert.equal(initial.preview,null);
assert.equal(initial.current,false);
releaseTargets(); await oldTargets;
await new Promise(resolve=>setImmediate(resolve));
assert.equal(initial.targets[0].Task,'new','old targets cannot repopulate changed selection');
assert.equal(initial.statuses.get('task:new').ScopeStale,true,'changed Task ceiling requires fresh approval');
console.log('PASS: initial Task selection race and stale delegation scope');
const recoveryValues = new Map();
globalThis.sessionStorage = {getItem:key=>recoveryValues.get(key),setItem:(key,value)=>recoveryValues.set(key,value)};
const executionPanel = new PermissionController('separate',api,()=>{});
executionPanel.pending = {body:{Project:'separate'},preview:{ID:'original',Approval:approval}};
executionPanel.persist();
const initialPanel = new PermissionController('separate',api,()=>{},'permission-initial');
assert.equal(initialPanel.pending,null);
initialPanel.persist();
assert.equal(new PermissionController('separate',api,()=>{}).pending.preview.ID,'original','initial panel cannot erase uncertain execution approval');
delete globalThis.sessionStorage;
