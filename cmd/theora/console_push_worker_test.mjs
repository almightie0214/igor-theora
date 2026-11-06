import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import vm from 'node:vm';
import {boot,run,flush,document,context,location,eventStream,designDraws,back} from './console_dom_fixture.mjs';

const workerText=await readFile(new URL('./console/push-worker.js',import.meta.url),'utf8');
const origin='https://pc.tail.ts.net',source='a'.repeat(64);
const payload={url:`/design/17?source=${source}`,title:'대화 제목',body:'답 본문 앞부분',tag:`theora:chat:${source}:17`};
function worker(show=async()=>{},windows=[]) {
 const handlers={},opened=[];
 const self={location:{origin},registration:{showNotification:show},clients:{
  matchAll:async options=>{assert.deepEqual(structuredClone(options),{type:'window',includeUncontrolled:true});return windows;},
  openWindow:async path=>opened.push(path)
 },addEventListener:(name,fn)=>handlers[name]=fn};
 // No fetch, timers or cache are provided in the worker context.
 vm.runInNewContext(workerText,{self,URL,Promise,console});
 function dispatch(type,event){let promise;handlers[type]({...event,waitUntil:p=>promise=p});return promise;}
 return {opened,push:data=>dispatch('push',{data}),click(data){let closed=false;const job=dispatch('notificationclick',{notification:{data,close(){closed=true;}}});assert.equal(closed,true);return job;}};
}
const data=value=>({json:()=>JSON.parse(JSON.stringify(value))});
const shown=[];
let releaseShow,hold=true;
const w=worker(async(title,options)=>{shown.push(structuredClone({title,...options}));if(hold)await new Promise(r=>releaseShow=r);});
const first=w.push(data(payload));await new Promise(r=>setImmediate(r));
const second=w.push(data({...payload,url:`/design/18?source=${source}`,tag:`theora:chat:${source}:18`}));
await new Promise(r=>setImmediate(r));assert.equal(shown.length,1,'알림 표시를 직렬화한다');
hold=false;releaseShow();await first;await second;
assert.deepEqual(shown[0],{title:payload.title,body:payload.body,tag:payload.tag,renotify:true,data:{url:payload.url}});
assert.equal(shown[1].tag,`theora:chat:${source}:18`);
assert.equal(shown[1].data.url,`/design/18?source=${source}`);
await w.push(data({...payload,body:'새 답'}));assert.equal(shown.at(-1).tag,shown[0].tag);
assert.equal(shown.at(-1).body,'새 답');

const invalid=[
 undefined,{json(){throw new SyntaxError('not JSON');}},data(null),data([]),data({}),
 ...['/design/0','/design/017',origin+'/design/17',payload.url+'&x=1',payload.url+'\n',payload.url.replace(source,'A'.repeat(64))].map(url=>data({...payload,url})),
 data({...payload,tag:`theora:chat:${source}:18`}),data({...payload,tag:`theora:chat:${'b'.repeat(64)}:17`}),
 data({...payload,title:17}),data({...payload,body:null})
];
for(const input of invalid){
 await w.push(input);
 assert.deepEqual(shown.at(-1),{title:'Theora',body:'There is a new notification in Theora',data:{url:'/design'},tag:'theora:general'});
}
let failShow=true;
const recovery=worker(async()=>{if(failShow)throw new Error('notification failed');});
await assert.rejects(recovery.push(data(payload)),/notification failed/);
failShow=false;await recovery.push(data(payload));

function client(name,log,options={}) {
 return {url:origin+'/tasks',focused:false,visibilityState:'hidden',
  async focus(){log.push(name+':focus');return this;},
  postMessage(message){log.push([name,structuredClone(message)]);},
  navigate(){assert.fail('페이지를 다시 부르면 안 된다');},...options};
}
for(const preferred of ['focused','visible','first']){
 const log=[];
 const windows=[client('foreign',log,{url:'https://elsewhere.invalid/tasks',focused:true}),client('first',log),client('visible',log,{visibilityState:preferred==='first'?'hidden':'visible'}),client('focused',log,{focused:preferred==='focused'})];
 const existing=worker(undefined,windows);
 await existing.click(shown[0].data);
 assert.deepEqual(log,[preferred+':focus',[preferred,{type:'theora-open',url:payload.url}]]);
 assert.deepEqual(existing.opened,[]);
}
for(const focus of [async()=>{throw new Error('focus denied');},async()=>null]){
 const log=[],failed=worker(undefined,[client('failed',log,{focus}),client('other',log)]);
 await failed.click({url:payload.url});assert.deepEqual(failed.opened,[payload.url]);assert.deepEqual(log,[]);
}
const empty=worker();await empty.click({url:payload.url});assert.deepEqual(empty.opened,[payload.url]);
for(const target of [undefined,{}, {url:origin+payload.url},{url:'/settings'},{url:payload.url+'\n'},{url:17},{url:'/design'}]){
 const fallback=worker();await fallback.click(target);assert.deepEqual(fallback.opened,['/design']);
}
const genericLog=[],generic=worker(undefined,[client('generic',genericLog)]);
await generic.click({url:'/design'});
assert.deepEqual(genericLog,['generic:focus',['generic',{type:'theora-open',url:'/design'}]]);
assert.deepEqual(generic.opened,[]);

// Deliver messages through the registered service-worker listener into the booted shell.
const listeners=[];
const serviceWorker={addEventListener(type,fn){if(type==='message')listeners.push(fn);}};
boot('http://fixture.invalid/tasks',undefined,false,null,null,true,serviceWorker);await flush();
assert.equal(listeners.length,1);
let pushes=0;
const pushState=context.history.pushState;
context.history.pushState=(...args)=>{pushes++;return pushState(...args);};
const shell=document.getElementById('workspace'),stream=eventStream;
const send=async message=>{for(const fn of listeners)await fn({data:message});await flush();};
const open=async url=>send({type:'theora-open',url});
const draws=designDraws.length;
await open(payload.url);
assert.equal(pushes,1);assert.equal(location.pathname,'/design/17');assert.equal(location.searchParams.get('source'),source);
assert.equal(document.body.dataset.screen,'design');assert.equal(run('route'),'/design/17');assert.ok(designDraws.length>draws);
assert.equal(document.getElementById('workspace'),shell);assert.equal(eventStream,stream);
await open('http://fixture.invalid'+payload.url+'&project=B');assert.equal(pushes,1,'같은 대화와 출처면 이력을 만들지 않는다');
await open(payload.url.replace('/17?','/18?'));assert.equal(pushes,2);assert.equal(location.pathname,'/design/18');
await open(payload.url.replace(source,'b'.repeat(64)));assert.equal(pushes,3);assert.equal(location.searchParams.get('source'),'b'.repeat(64));
const current=location.href;
for(const message of [
 {type:'theora-open',url:'https://elsewhere.invalid'+payload.url},
 {type:'theora-open',url:'/api/projects'},
 {type:'unknown',url:'/design'},null,{},
 {type:'theora-open',url:17},{type:'theora-open',url:'http://['}
]){await send(message);assert.equal(pushes,3);assert.equal(location.href,current);}
await open('/design');assert.equal(pushes,4);assert.equal(location.pathname,'/design');
await back(-1);await flush();assert.equal(location.href,current);
console.log('push worker and in-place chat navigation passed');
