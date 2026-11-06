import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import vm from 'node:vm';
import {run,flush,move,document,context} from './console_dom_fixture.mjs';

// The push carries nothing; the service worker shows one generic notice and opens the inbox.
const workerText=await readFile(new URL('./console/push-worker.js',import.meta.url),'utf8');
function worker(show,windows=[]){
 const handlers={},opened=[],navs=[];
 const self={location:{origin:'https://pc.tail.ts.net'},registration:{showNotification:show},clients:{matchAll:async()=>windows,openWindow:async path=>opened.push(path)},addEventListener:(name,fn)=>handlers[name]=fn};
 vm.runInNewContext(workerText,{self,URL,Promise,console});
 return {opened,navs,push(){let promise;handlers.push({waitUntil:p=>promise=p});return promise},click(){let promise;handlers.notificationclick({notification:{close(){}},waitUntil:p=>promise=p});return promise}};
}
const shown=[];
let releaseShow,hold=false;
const show=async(title,options)=>{shown.push({title,...options});if(hold)await new Promise(r=>releaseShow=r)};
let w=worker(show);
hold=true;const first=w.push();await new Promise(r=>setImmediate(r));
assert.equal(shown.length,1);
const second=w.push();await new Promise(r=>setImmediate(r));
assert.equal(shown.length,1,'직렬화한다');
hold=false;releaseShow();await first;await second;
assert.equal(shown.length,2);
assert.equal(shown[0].title,'Theora');
assert.equal(shown[0].body,'There is a new notification in Theora');
assert.equal(shown[0].data.url,'/design');
assert.equal(shown[0].tag,'theora:general');
await w.click();assert.equal(w.opened.at(-1),'/design');
const moved=[];
const existing=worker(show,[{url:'https://pc.tail.ts.net/tasks',navigate:async path=>({focus:async()=>moved.push(path)})}]);
await existing.click();assert.deepEqual(moved,['/design']);

// Exercise the rendered settings buttons and the real action dispatch.
const pageDB=(()=>{
 let value=undefined,failWrite=false;
 const api={get value(){return value},set failWrite(v){failWrite=v},open(){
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
  queueMicrotask(()=>{request.result=db;request.onupgradeneeded?.();request.onsuccess?.();});return request;
 }};return api;
})();
const posts=[];let permissionCalls=0,permission='granted',subscribed=false,unsubscribeOK=true;
context.indexedDB=pageDB;context.window.indexedDB=pageDB;
context.Notification={permission:'default',requestPermission:async()=>{permissionCalls++;return permission}};context.window.Notification=context.Notification;
context.window.PushManager=function(){};
const keys={p256dh:'BFakeSubscriptionPublicKey',auth:'FakeSubscriptionAuth'};
const sub={endpoint:'https://fcm.googleapis.com/send/test',toJSON:()=>({endpoint:sub.endpoint,keys}),unsubscribe:async()=>{if(unsubscribeOK)subscribed=false;return unsubscribeOK}};
const registration={pushManager:{getSubscription:async()=>subscribed?sub:null,subscribe:async()=>{subscribed=true;return sub}}};
context.navigator.serviceWorker={register:async()=>registration,ready:Promise.resolve(registration)};
context.atob=text=>Buffer.from(text,'base64').toString('binary');
run(`get=async path=>path.startsWith('/api/push')?{supported:true,active:false,public_key:'AQ'}:{roles:{},models:{},accounts:[]};
post=async(path,data)=>{globalThis.pushPosts.push({path,data});return path.endsWith('/subscribe')?{status:200,device:'B'}:{status:200}}`);
context.pushPosts=posts;
await run('pushPrepare()');await move('/settings/notify');await flush();
assert.equal(permissionCalls,0);
const button=action=>document.querySelector(`[data-action="${action}"]`);
assert.ok(button('push-enable'));button('push-enable').click();await flush();
assert.equal(permissionCalls,1);assert.deepEqual(pageDB.value,{device:'B'});
assert.deepEqual(JSON.parse(JSON.stringify(posts.at(-1))),{path:'/settings/push/subscribe',data:{endpoint:sub.endpoint,p256dh:keys.p256dh,auth:keys.auth}});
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
