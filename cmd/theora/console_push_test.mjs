import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import vm from 'node:vm';
import {run,flush,move,document,context} from './console_dom_fixture.mjs';

// The transaction completes only after all queued requests, as IndexedDB does.
function database(initial) {
 let value=initial, failWrite=false, created=false;
 const api={get value(){return value},set value(v){value=v},set failWrite(v){failWrite=v},open(){
  const request={};
  const db={createObjectStore(){},close(){},transaction(_name,mode){
   const tx={pending:0,objectStore(){return {
    get(){return operation(()=>value)},put(v){return operation(()=>{value=structuredClone(v)})},delete(){return operation(()=>{value=undefined})}
   }}};
   function operation(fn){const req={};tx.pending++;queueMicrotask(()=>{
    if(mode==='readwrite'&&failWrite){tx.error=new Error('storage failure');tx.onerror?.();tx.onabort?.();return;}
    try{req.result=fn();req.onsuccess?.();}catch(e){req.error=e;req.onerror?.();tx.onerror?.();}
    if(--tx.pending===0)queueMicrotask(()=>{if(tx.pending===0)tx.oncomplete?.()});
   });return req;}
   return tx;
  }};
  queueMicrotask(()=>{request.result=db;if(!created){created=true;request.onupgradeneeded?.();}request.onsuccess?.();});return request;
 }};return api;
}

const workerText=await readFile(new URL('./console/push-worker.js',import.meta.url),'utf8');
function worker(db,fetch,show,windows=[]){
 const handlers={},opened=[];
 const self={location:{origin:'https://pc.tail.ts.net'},registration:{showNotification:show},clients:{matchAll:async()=>windows,openWindow:async path=>opened.push(path)},addEventListener:(name,fn)=>handlers[name]=fn};
 vm.runInNewContext(workerText,{self,indexedDB:db,fetch,URL,URLSearchParams,Promise,console});
 return {opened,push(){let promise;handlers.push({waitUntil:p=>promise=p});return promise},click(url){let promise;handlers.notificationclick({notification:{data:{url},close(){}},waitUntil:p=>promise=p});return promise}};
}
const db=database({device:'B',after:0}), shown=[],queries=[];
const journal=[{seq:1,target:'A',key:'test',title:'A 테스트',body:'A 전용',url:'/settings/notify'}, {seq:2,target:'',key:'normal',project:'P',title:'답',body:'본문',url:'/design/42?project=P'}];
let reply=null,fail=false;
const fetchNotice=async path=>{queries.push(path);if(fail)throw Error('offline');const q=new URL(path,'https://pc.tail.ts.net').searchParams;const result=reply||{notices:journal.filter(n=>n.seq>Number(q.get('after'))&&(!n.target||n.target===q.get('device'))),through:journal.at(-1).seq};return {ok:true,json:async()=>structuredClone(result)}};
let releaseShow,hold=false;
const show=async(title,options)=>{shown.push({title,...options});if(hold)await new Promise(r=>releaseShow=r)};
let w=worker(db,fetchNotice,show);
hold=true;const first=w.push();await new Promise(r=>setImmediate(r));
assert.equal(db.value.after,0,'표시 전에 위치를 저장하지 않는다');
const second=w.push();await new Promise(r=>setImmediate(r));assert.equal(queries.length,1,'push 조회를 직렬화한다');
hold=false;releaseShow();await first;reply={notices:[],through:3};await second;
assert.equal(db.value.after,3);assert.equal(shown[0].body,'본문');assert.equal(shown[1].data.url,'/design');assert.equal(shown[1].body,'There is a new notification in Theora');
assert.match(queries[1],/device=B&after=2/);assert.ok(!shown.some(n=>n.title==='A 테스트'));
// Restart uses the saved location; an empty or duplicate delivery is still visible.
w=worker(db,fetchNotice,show);await w.push();assert.match(queries.at(-1),/after=3/);assert.equal(shown.at(-1).data.url,'/design');
fail=true;await w.push();assert.equal(shown.at(-1).data.url,'/design');assert.equal(db.value.after,3);
fail=false;reply={notices:[{key:'failed',title:'x',url:'/design/1'}],through:4};
const bad=worker(db,fetchNotice,async()=>{throw Error('display failure')});await assert.rejects(bad.push());assert.equal(db.value.after,3);
db.failWrite=true;await w.push();assert.equal(db.value.after,3);assert.equal(shown.at(-1).data.url,'/design');db.failWrite=false;
for(const url of ['https://evil.invalid/x','//evil.invalid','javascript:alert(1)','/\\evil.invalid','/api/push']){await w.click(url);assert.equal(w.opened.at(-1),'/design');}
await w.click('/design/42?project=P');assert.equal(w.opened.at(-1),'/design/42?project=P');
await w.click('/compare/report/example');assert.equal(w.opened.at(-1),'/compare/report/example');
const moved=[];const existing=worker(db,fetchNotice,show,[{url:'https://pc.tail.ts.net/tasks',navigate:async path=>({focus:async()=>moved.push(path)})}]);await existing.click('/settings/notify');assert.deepEqual(moved,['/settings/notify']);

// Exercise the rendered settings buttons and the real action dispatch.
const pageDB=database(undefined),posts=[];let permissionCalls=0,permission='granted',subscribed=false,unsubscribeOK=true;
context.indexedDB=pageDB;context.window.indexedDB=pageDB;
context.Notification={permission:'default',requestPermission:async()=>{permissionCalls++;return permission}};context.window.Notification=context.Notification;
context.window.PushManager=function(){};
const sub={endpoint:'https://fcm.googleapis.com/send/test',unsubscribe:async()=>{if(unsubscribeOK)subscribed=false;return unsubscribeOK}};
const registration={pushManager:{getSubscription:async()=>subscribed?sub:null,subscribe:async()=>{subscribed=true;return sub}}};
context.navigator.serviceWorker={register:async()=>registration,ready:Promise.resolve(registration)};
context.atob=text=>Buffer.from(text,'base64').toString('binary');
run(`get=async path=>path.startsWith('/api/push')?{supported:true,active:false,public_key:'AQ'}:{telegram:{},roles:{},models:{},accounts:[]};
post=async(path,data)=>{globalThis.pushPosts.push({path,data});return path.endsWith('/subscribe')?{status:200,device:'B',after:7}:{status:200}}`);
context.pushPosts=posts;
await run('pushPrepare()');await move('/settings/notify');await flush();
assert.equal(permissionCalls,0);
const button=action=>document.querySelector(`[data-action="${action}"]`);
assert.ok(button('push-enable'));button('push-enable').click();await flush();
assert.equal(permissionCalls,1);assert.equal(pageDB.value.device,'B');assert.equal(pageDB.value.after,7);
button('push-test').click();await flush();assert.equal(posts.at(-1).path,'/settings/push/test');assert.equal(posts.at(-1).data.device,'B');
button('push-disable').click();button('settings-confirm-cancel').click();await flush();assert.equal(posts.at(-1).path,'/settings/push/test');assert.equal(pageDB.value.device,'B');
button('push-disable').click();button('settings-confirm-ok').click();await flush();assert.equal(posts.at(-1).path,'/settings/push/unsubscribe');assert.equal(posts.at(-1).data.device,'B');assert.equal(pageDB.value,undefined);
permission='denied';const count=posts.length;button('push-enable').click();await flush();assert.equal(posts.length,count);assert.match(document.getElementById('push-state').textContent,/거부/);
permission='granted';pageDB.failWrite=true;button('push-enable').click();await flush();assert.equal(posts.at(-1).path,'/settings/push/unsubscribe');assert.notEqual(run('pushState.active'),true);assert.match(document.getElementById('push-state').textContent,/저장/);
pageDB.failWrite=false;button('push-enable').click();await flush();unsubscribeOK=false;button('push-disable').click();button('settings-confirm-ok').click();await flush();assert.match(document.getElementById('push-state').textContent,/브라우저/);assert.equal(run('pushState.active'),false);
unsubscribeOK=true;button('push-disable').click();button('settings-confirm-ok').click();await flush();
delete context.window.Notification;await run('pushPrepare()');assert.match(document.getElementById('push-state').textContent,/지원하지/);assert.equal(button('push-enable').disabled,true);
context.window.Notification=context.Notification;await run('pushPrepare()');
run(`post=async(path,data)=>{globalThis.pushPosts.push({path,data});return {status:500,error:'offline'}}`);
button('push-enable').click();await flush();assert.match(document.getElementById('push-state').textContent,/등록하지 못/);assert.equal(pageDB.value,undefined);
console.log('push interactions passed');
