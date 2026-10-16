// Execute the entire shipped controller using the existing isolated DOM/API.
// Timers and fetch responses below are synthetic; browser layout is not measured.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {document,run,flush,move} from './console_project_route_test.mjs';
const $=id=>document.getElementById(id), stack=()=>[...$('toasts').children];
const keyed=key=>stack().find(n=>n.dataset.toastKey===key);
const messages=()=>stack().map(n=>n.dataset.message);
const response=data=>({ok:true,status:200,json:async()=>data,text:async()=>JSON.stringify(data)});
const bad=text=>({ok:false,status:503,text:async()=>text});
run(`
 const toastFetch=fetch, toastFaults=new Map(), toastCalls=[];
 const toastData={snapshot:JSON.parse(JSON.stringify(state.snapshot)),settings:{accounts:[],roles:{},models:{},models_shown:[],telegram:{}}};
 let toastPost={}, toastTick=Date.now(), toastTimerID=0;
 const toastTimers=new Map(), ToastDateBase=Date;
 Date=class extends ToastDateBase {static now(){return toastTick;}};
 setTimeout=(fn,ms)=>{const id=++toastTimerID;toastTimers.set(id,{fn,at:toastTick+ms});return id;};
 clearTimeout=id=>toastTimers.delete(id);
 setInterval=(fn,ms)=>{const id=++toastTimerID;toastTimers.set(id,{fn,at:toastTick+ms,ms});return id;};
 clearInterval=clearTimeout;
 window.open=()=>null;
 fetch=async(path,options={})=>{
  if(options.method==='POST')path=path.split('?')[0];
  toastCalls.push([path,options.method||'GET']);
  if(toastFaults.has(path))return toastFaults.get(path)(path,options);
  const data=options.method==='POST'?toastPost:path==='/api/snapshot'?toastData.snapshot:path==='/api/settings'?toastData.settings:null;
  if(data!==null)return {ok:true,status:200,json:async()=>JSON.parse(JSON.stringify(data)),text:async()=>JSON.stringify(data)};
  return toastFetch(path,options);
 };
`);
const data=run('toastData'), faults=run('toastFaults'), calls=run('toastCalls');
const advance=async ms=>{
 run(`toastTick+=${ms}`);
 for(const [id,timer] of [...run('toastTimers')])if(timer.at<=run('toastTick')){
  if(timer.ms)timer.at=run('toastTick')+timer.ms;else run('toastTimers').delete(id);
  await timer.fn();
 }
 await flush();
};
const clear=()=>{for(const n of stack())n.querySelector('button')?.onclick();assert.equal(stack().length,0);};
const button=(action,attrs={})=>{
 const b=document.createElement('button');b.setAttribute('data-action',action);
 for(const [k,v] of Object.entries(attrs))b.setAttribute('data-'+k,v);
 document.body.append(b);return b;
};
const act=async(action,attrs)=>{const b=button(action,attrs);b.click();await flush();b.remove();};
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve};};
await move('/tasks?view=status');clear();
assert.equal(run('state.writeBusy'),false);assert.equal(run('state.uiRestart'),null);assert.equal(run('state.dragged'),false);
// Real delegated button handler and real account order POST/refresh.
await act('retro-run');assert.equal(stack().length,0);assert.ok(calls.some(([p])=>p==='/retro/run'));
await run(`accountDropped({entry:{dataset:{provider:'codex'}},list:{querySelectorAll:()=>[{dataset:{account:'codex-2'}},{dataset:{account:'codex'}}]}},true)`);
assert.ok(calls.some(([p])=>p==='/provider/order'));assert.equal(stack().length,0);
console.log('PASS silent success: delegated ordinary action and account priority save');

// Independent key namespaces, dedup/reordering, replacement and close controls.
run(`fail(new Error('same'));fail(new Error('other'));fail(new Error('same'));`);
assert.deepEqual(messages(),['other','same']);assert.ok(stack().every(n=>n.getAttribute('role')==='alert'));
run(`fail(new Error('same'),'refresh')`);assert.equal(stack().length,3);
await run('refreshOnce()');assert.equal(keyed('refresh'),undefined);assert.deepEqual(messages(),['other','same']);
run(`toast('first','error','engine');toast('second','error','engine');closeToast('engine');`);
assert.deepEqual(messages(),['other','same']);clear();
run(`toast('info','info')`);assert.equal(stack()[0].getAttribute('role'),'status');
await advance(3999);assert.equal(stack().length,1);await advance(1);assert.equal(stack().length,0);
run(`toast('same','info');fail(new Error('same'));fail(new Error('same'))`);assert.equal(stack().length,2);clear();
console.log('PASS dedup moves newest down, keys are independent, replacement/close, alert/status, exact 4s timer');

faults.set('/api/snapshot',()=>bad('snapshot unavailable'));await run('refreshOnce()');
assert.match(keyed('refresh').textContent,/snapshot unavailable/);
run(`fail(new Error('503: snapshot unavailable'))`);assert.equal(stack().length,2);
faults.delete('/api/snapshot');await run('refreshOnce()');assert.equal(keyed('refresh'),undefined);assert.deepEqual(messages(),['503: snapshot unavailable']);clear();
const stale=deferred();faults.set('/api/snapshot',()=>stale.promise);
const reading=run('refreshOnce()');run('state.serial++');stale.resolve(bad('old failure'));await reading;
assert.equal(stack().length,0);faults.delete('/api/snapshot');
// Quota and view errors belong to refresh too, and only the current complete round clears it.
faults.set('/api/quotas',()=>bad('quota unavailable'));await run('refreshOnce()');assert.match(keyed('refresh').textContent,/quota unavailable/);
faults.delete('/api/quotas');await run('refreshOnce()');assert.equal(stack().length,0);
console.log('PASS refresh snapshot/quota failure → success closes only refresh; stale failed round is silent');

// Applied project results alone own the non-dismissible partial error.
const boardPath=calls.findLast(([p])=>p.startsWith('/api/project-board'))[0];
const board=JSON.parse(run('JSON.stringify(state.browse)'));
board.partial=true;board.registry_error='registry offline';
faults.set(boardPath,()=>response(board));await run('view(++state.serial)');
assert.match(keyed('partial').textContent,/registry offline/);assert.equal(keyed('partial').querySelector('button'),null);
await move('/design');await run('refreshOnce()');assert.ok(keyed('partial'),'snapshot success does not close partial');
await move('/tasks?view=status');faults.set(boardPath,()=>bad('board unavailable'));await run('refreshOnce()');
assert.ok(keyed('partial'));assert.match(keyed('refresh').textContent,/board unavailable/);
const oldBoard=deferred();faults.set(boardPath,()=>oldBoard.promise);
const boardRead=run('view(++state.serial)');await flush();run('state.serial++');
oldBoard.resolve(response({...board,partial:false}));await boardRead;assert.ok(keyed('partial'),'discarded non-partial does not close');
faults.set(boardPath,()=>response({...board,partial:false}));await run('refreshOnce()');assert.equal(stack().length,0);
faults.delete(boardPath);
console.log('PASS partial true → false; no ×; snapshot success, failed read and stale success retain partial');

await move('/settings/accounts');
const connect=()=>act('provider-connect',{provider:'codex'});
run(`toastPost={url:'https://login.invalid/device',code:'ABCD-EFGH'}`);
await connect();let login=keyed('login');assert.ok(login);assert.equal(login.getAttribute('role'),'alert');
assert.equal(login.querySelector('a').href,'https://login.invalid/device');assert.match(login.textContent,/ABCD-EFGH/);
assert.equal(login.querySelector('a').rel,'noopener noreferrer');
const loginPosts=()=>calls.filter(([p,method])=>p==='/provider/connect'&&method==='POST').length;
const count=loginPosts();await connect();await advance(4000);
assert.equal(keyed('login'),login);assert.equal(stack().length,1);assert.equal(loginPosts(),count);
// Exercise loginDone through the real settings refresh, including a new account.
data.settings.accounts.push({provider:'codex',key:'codex-new',rank:1,name:'new',connected:true});
await run('refreshOnce()');assert.equal(run('state.loginPending'),null);assert.equal(keyed('login'),undefined);
// A new provider error is also a completion, not an unrelated reorder.
await connect();assert.ok(keyed('login'));data.settings.login_error={provider:'codex',message:'denied',at:'new'};
await run('refreshOnce()');assert.equal(keyed('login'),undefined);assert.equal(run('state.loginPending'),null);
// While POST is pending a link from this request must be removed on failure.
const connectWait=deferred();faults.set('/provider/connect',()=>connectWait.promise);
const cb=button('provider-connect',{provider:'codex'});cb.click();await flush();
run(`toast('login','error','login')`);assert.ok(keyed('login'));
connectWait.resolve(bad('login request failed'));await flush();assert.equal(keyed('login'),undefined);
assert.equal(run('state.loginPending'),null);assert.match(stack()[0].textContent,/login request failed/);cb.remove();clear();faults.delete('/provider/connect');
run(`state.loginPending=loginMark(state.settings,'codex')`);await connect();assert.equal(stack()[0].getAttribute('role'),'status');
await advance(4000);assert.equal(stack().length,0);run('state.loginPending=null');
console.log('PASS login link/code persist through repeated connect and 4s; account/error completion and request failure close login; plain pending hint expires');

await move('/tasks?view=status');run('toastPost={}');
await act('run-start');await advance(30000);assert.match(keyed('engine').textContent,/엔진 상태가 아직 바뀌지 않았습니다/);
run(`fail(new Error('keep this'))`);await act('run-start');assert.equal(keyed('engine'),undefined);assert.deepEqual(messages(),['keep this']);
run('clearEngineWait()');await act('run-halt'); // halt click intentionally cannot send
assert.equal(run('state.enginePending'),null);
const hb=button('run-halt');await run(`writeAction(document.querySelector('button[data-action="run-halt"]'))`);
await advance(60000);assert.match(keyed('engine').textContent,/긴급종료가 아직 끝나지 않았습니다 \(자식 pid 0\)/);hb.remove();clear();
console.log('PASS 30s/60s engine timeout, next control closes engine only; halt click remains blocked');

// Restart state survives finally, header cache and delayed holding redraw.
data.snapshot.engine.next_ready=true;data.snapshot.engine.ui_revision='old-ui';await run('refreshOnce()');
const restart=()=>$('engine-actions').querySelector('[data-action="ui-restart"]');
const pending=()=>{const b=restart();assert.ok(b.disabled||b.hasAttribute('disabled'));assert.equal(b.getAttribute('aria-busy'),'true');assert.equal(b.textContent,'UI 재시작 중…');};
const restartWait=deferred();faults.set('/ui/restart',()=>restartWait.promise);
restart().click();await flush();pending();assert.equal(run('state.writeBusy'),true);
restartWait.resolve(response({}));await flush();pending();assert.equal(run('state.writeBusy'),false);assert.equal(stack().length,0);
run('header(state.snapshot);header(state.snapshot)');pending();
run(`state.holding={button:document.createElement('button'),timer:null};state.engineHTML='different';header(state.snapshot);cancelHalt()`);pending();
run(`fail(new Error('connection dropped'))`);assert.equal(stack().length,0);
// The existing changed-revision reload is retained, with an injected reload observer.
run(`let toastReloads=0;location.reload=()=>toastReloads++`);data.snapshot.engine.ui_revision='new-ui';await run('refreshOnce()');assert.equal(run('toastReloads'),1);
run('state.uiRestart=null');data.snapshot.engine.ui_revision='old-ui';await run('refreshOnce()');
faults.set('/ui/restart',()=>bad('restart refused'));restart().click();await flush();
assert.equal(run('state.uiRestart'),null);assert.equal(restart().textContent,'UI 재시작');assert.notEqual(restart().getAttribute('aria-busy'),'true');assert.ok(!restart().disabled&&!restart().hasAttribute('disabled'));
assert.equal(stack().length,1);assert.match(stack()[0].textContent,/restart refused/);clear();
console.log('PASS UI restart pending during POST, success/finally/cache/hold release; suppress errors, reload new revision, failure restores button and shows error');

const html=await readFile(new URL('console/index.html',import.meta.url),'utf8'),js=await readFile(new URL('console/console.js',import.meta.url),'utf8');
assert.doesNotMatch(html,/id="notice"/);assert.doesNotMatch(js,/\$\('notice'\)/);
assert.equal($('toasts').parent,document.body);assert.ok(!document.querySelector('header').contains($('toasts')));
const bar=document.querySelector('header');assert.equal($('toasts').style.top,'68px');
bar.bounds={bottom:240};bar.resize();assert.equal($('toasts').style.top,'248px');assert.equal($('toasts').style.maxHeight,'calc(100dvh - 264px)');
bar.bounds={bottom:60};bar.resize();assert.equal($('toasts').style.top,'68px');
console.log('PASS toast offset tracks injected header geometry without occupying content; no browser layout claim');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console.js/views.js/index.html; fake clock/API, no operational resources; browser layout NOT tested`);
