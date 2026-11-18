// Timers and fetch responses are synthetic; browser layout is not measured.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {webcrypto} from 'node:crypto';
import {document,run,flush,move,requests,mediaChange,context} from './console_dom_fixture.mjs';
const $=id=>document.getElementById(id), stack=()=>[...$('toasts').children];
const keyed=key=>stack().find(n=>n.dataset.toastKey===key);
const messages=()=>stack().map(n=>n.dataset.message);
const response=data=>({ok:true,status:200,json:async()=>data,text:async()=>JSON.stringify(data)});
const bad=text=>({ok:false,status:503,text:async()=>text});
run(`
 const toastFetch=fetch, toastFaults=new Map(), toastCalls=[];
 const toastData={snapshot:JSON.parse(JSON.stringify(state.snapshot)),settings:{login:{seq:0,active:false},accounts:[],roles:{},models:{},models_shown:[]}};
 let toastPost={}, toastTick=Date.now(), toastTimerID=0;
 const toastTimers=new Map(), ToastDateBase=Date;
 Date=class extends ToastDateBase {static now(){return toastTick;}};
 setTimeout=(fn,ms)=>{const id=++toastTimerID;toastTimers.set(id,{fn,at:toastTick+ms});return id;};
 clearTimeout=id=>toastTimers.delete(id);
 setInterval=(fn,ms)=>{const id=++toastTimerID;toastTimers.set(id,{fn,at:toastTick+ms,ms});return id;};
 clearInterval=clearTimeout;
 window.open=()=>null;
 fetch=async(path,options={})=>{
  const source=new URL(path,location).searchParams.get('project');
  if(options.method==='POST')path=path.split('?')[0];
  toastCalls.push([path,options.method||'GET',options.body,source]);
  if(toastFaults.has(path))return toastFaults.get(path)(path,options);
  const data=options.method==='POST'?toastPost:path==='/api/snapshot'?toastData.snapshot:path.split('?')[0]==='/api/settings'?toastData.settings:null;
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
assert.equal(run('state.writeBusy'),false);assert.equal(run('state.dragged'),false);
await act('retro-run');assert.equal(stack().length,0);assert.ok(calls.some(([p])=>p==='/retro/run'));
await run(`accountDropped({entry:{dataset:{provider:'codex'}},list:{querySelectorAll:()=>[{dataset:{account:'codex-2'}},{dataset:{account:'codex'}}]}},true)`);
assert.ok(calls.some(([p])=>p==='/provider/order'));assert.equal(stack().length,0);
console.log('PASS silent success: delegated ordinary action and account priority save');

run(`fail(new Error('same'));fail(new Error('other'));fail(new Error('same'));`);
assert.deepEqual(messages(),['other','same']);assert.ok(stack().every(n=>n.getAttribute('role')==='alert'));
run(`fail(new Error('same'),'refresh')`);assert.equal(stack().length,3);
await run('refreshOnce()');assert.equal(keyed('refresh'),undefined);assert.deepEqual(messages(),['other','same']);
run(`toast('first','error','engine');toast('second','error','engine');closeToast('engine');`);
assert.deepEqual(messages(),['other','same']);assert.equal($('area-error'),null);clear();
run(`toast('info','info')`);assert.equal(stack()[0].getAttribute('role'),'status');
await advance(4999);assert.equal(stack().length,1);await advance(1);assert.equal(stack().length,0);
run(`toast('same','info');fail(new Error('same'));fail(new Error('same'))`);assert.equal(stack().length,2);
for(const [i,kind] of ['info','error'].entries()){
 const node=stack()[i],dot=node.children[0];
 assert.equal(node.className,'toast toast-'+kind);
 assert.equal(node.querySelector('.toast-icon svg').getAttribute('data-icon'),kind==='error'?'x':'alert');
 assert.equal(node.querySelector('.toast-title').textContent,'same');
 assert.equal(node.querySelector('.toast-dot'),null);assert.ok(node.querySelector('button.toast-close'));
}
clear();console.log('PASS info/error toast uses a status icon, title, and close button');
run(`toast('hold','info')`);
const held=stack().at(-1);
for(const fn of held.handlers.pointerenter||[])fn();
await advance(5000);assert.ok(stack().includes(held),'hover pauses the timer');
for(const fn of held.handlers.pointerleave||[])fn();
await advance(4999);assert.ok(stack().includes(held));await advance(1);assert.equal(stack().includes(held),false);
console.log('PASS dedup moves newest down, keys are independent, replacement/close, alert/status, exact 5s timer, hover pause');

mediaChange('(width < 689px)',true);
for(const description of [false,true]) {
 run(`toast('긴 제목을 전체로 읽습니다','info','phone',${description?"document.createTextNode('설명 전문')":'null'})`);
 const node=keyed('phone'),copy=node.querySelector('.toast-copy'),title=node.querySelector('.toast-title');
 assert.equal(copy.getAttribute('aria-expanded'),'false');
 await advance(1200);title.click();assert.equal(copy.getAttribute('aria-expanded'),'true');
 if(description)assert.equal(copy.querySelector('.toast-desc').textContent,'설명 전문');
 for(const fn of node.handlers.pointerleave||[])fn();
 for(const fn of node.handlers.focusout||[])fn({relatedTarget:null});
 await advance(6000);assert.equal(keyed('phone'),node,'expanded body pauses even after pointer/focus leave');
 title.click();assert.equal(copy.getAttribute('aria-expanded'),'false');
 await advance(3799);assert.equal(keyed('phone'),node);await advance(1);assert.equal(keyed('phone'),undefined);
}
run(`const toastLink=document.createElement('a');toastLink.href='https://login.invalid/phone';toastLink.textContent='링크';toast('본문','info','phone-link',toastLink)`);
{
 const node=keyed('phone-link'),copy=node.querySelector('.toast-copy'),link=node.querySelector('a');
 const linkEvent={type:'click',target:link,button:0,bubbles:true,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}};
 link.dispatchEvent(linkEvent);assert.ok(!linkEvent.defaultPrevented);assert.equal(copy.getAttribute('aria-expanded'),'false');assert.equal(link.href,'https://login.invalid/phone');
 let prevented=false;
 copy.dispatchEvent({type:'keydown',key:'Enter',bubbles:true,preventDefault(){prevented=true;},stopPropagation(){this.stopped=true;}});
 assert.equal(prevented,true);assert.equal(copy.getAttribute('aria-expanded'),'true');
 link.click();assert.equal(copy.getAttribute('aria-expanded'),'true','nested link keeps expansion');
 copy.dispatchEvent({type:'keydown',key:' ',bubbles:true,preventDefault(){},stopPropagation(){this.stopped=true;}});
 assert.equal(copy.getAttribute('aria-expanded'),'false');
 copy.click();node.querySelector('.toast-close').click();assert.equal(keyed('phone-link'),undefined);assert.equal(copy.getAttribute('aria-expanded'),'true','close does not toggle the body');
}
mediaChange('(width < 689px)',false);
run(`toast('넓은 화면','info','wide')`);
keyed('wide').querySelector('.toast-copy').click();assert.equal(keyed('wide').querySelector('.toast-copy').getAttribute('aria-expanded'),'false');
await advance(5000);assert.equal(keyed('wide'),undefined);
console.log('PASS phone toast body/title toggles with and without description, Enter/Space, paused remaining timer, nested link and close; wide timer unchanged');

faults.set('/api/quotas',()=>bad('snapshot unavailable'));await run('refreshOnce()');
assert.match(keyed('refresh').textContent,/snapshot unavailable/);
run(`fail(new Error('503: snapshot unavailable'))`);assert.equal(stack().length,2);
faults.delete('/api/quotas');await run('refreshOnce()');assert.equal(keyed('refresh'),undefined);assert.deepEqual(messages(),['503: snapshot unavailable']);clear();
const stale=deferred();faults.set('/api/quotas',()=>stale.promise);
const reading=run('refreshOnce()');run('state.serial++');stale.resolve(bad('old failure'));await reading;
assert.equal(stack().length,0);faults.delete('/api/quotas');
faults.set('/api/quotas',()=>bad('quota unavailable'));await run('refreshOnce()');assert.match(keyed('refresh').textContent,/quota unavailable/);
faults.delete('/api/quotas');await run('refreshOnce()');assert.equal(stack().length,0);
console.log('PASS refresh snapshot/quota failure → success closes only refresh; stale failed round is silent');

{
 const path='https://private-host.invalid/api/quotas?query-secret=1#fragment-secret',body='{"private":"body-secret';
 let original;try{JSON.parse(body);}catch(error){original=error.message;}
 const broken=()=>({ok:true,status:200,json:async()=>JSON.parse(body),text:async()=>body});
 faults.set('/api/quotas',broken);run('clearAreaError()');
 await run('events.handlers.tables({data:JSON.stringify({project:currentProject(),tables:["quotas"]})})');
 assert.ok(messages().at(-1).includes(original));assert.match(messages().at(-1),/GET \/api\/quotas/);
 assert.doesNotMatch(messages().at(-1),/SSE \/events/,'a valid tables event must retain the failed GET origin');
 assert.ok($('area-error').textContent.includes(messages().at(-1)));
 clear();run('clearAreaError()');
 faults.set('/api/quotas',()=>({ok:true,status:200,json:async()=>{throw new SyntaxError('Unexpected token p, "private-parser-body" at position 2 (line 1 column 3)');}}));
 await run('events.handlers.tables({data:JSON.stringify({project:currentProject(),tables:["quotas"]})})');
 const quoted=messages().at(-1);
 assert.match(quoted,/GET \/api\/quotas.*SyntaxError.*at position 2 \(line 1 column 3\)/);
 assert.doesNotMatch(quoted,/private-parser-body|Unexpected token p/);
 assert.ok($('area-error').textContent.includes(quoted));
 assert.doesNotMatch(run('state.quotaReadError'),/private-parser-body/,'raw parser quotes must not reach other error renderers');
 faults.delete('/api/quotas');clear();run('clearAreaError()');
 faults.set(path,broken);
 const before=calls.length;await run('get('+JSON.stringify(path)+').catch(fail)');
 assert.equal(calls.length,before+1,'a JSON read failure must not retry');
 const message=messages().at(-1);
 assert.ok(message.includes(original));assert.match(message,/JSON.*GET \/api\/quotas/);
 assert.ok($('area-error').textContent.includes(message),'the area and toast must carry the same origin');
 assert.doesNotMatch(message,/private-host|query-secret|fragment-secret|body-secret/);
 clear();run('clearAreaError()');
 assert.equal(await run('get('+JSON.stringify(path)+',"text")'),body);assert.equal(stack().length,0);
 faults.set(path,()=>response({valid:true}));
 await run('get('+JSON.stringify(path)+').then(()=>{throw new Error("GET apply failed");}).catch(fail)');
 assert.deepEqual(messages(),['GET apply failed']);clear();run('clearAreaError()');
 const started=deferred(),bodyWait=deferred();
 faults.set(path,()=>({ok:true,status:200,json:()=>{started.resolve();return bodyWait.promise;}}));
 const cancelled=run('get('+JSON.stringify(path)+').catch(fail)');await started.promise;
 await move('/projects');await cancelled;
 bodyWait.resolve(broken().json());await flush();
 assert.equal(stack().length,0);assert.equal($('area-error'),null);
 faults.set(path,broken);
 const late=await run('get('+JSON.stringify(path)+').catch(error=>error)');
 await move('/tasks?view=status');run('fail')(late);
 assert.ok(messages().at(-1).includes(original),'an already failed read still has its global toast');
 assert.match(messages().at(-1),/GET \/api\/quotas/);assert.equal($('area-error'),null,'old address failure must not mark the new area');
 clear();await move('/projects');run('fail')(late);
 assert.ok(messages().at(-1).includes(original));assert.equal($('area-error'),null,'returning to the old URL does not revive its delayed error');
 faults.delete(path);clear();await move('/tasks?view=status');
 console.log('PASS JSON GET: safe original diagnostic/pathname in toast/area, parser body quotes removed with type/position retained, no query/fragment/host/body or retry; text/apply are not parsing errors; cancelled body and late old-address error keep ownership');
}

{
 const path='/api/quotas', read=()=>run('events.handlers.tables({data:JSON.stringify({project:currentProject(),tables:["quotas"]})})');
 const failed=()=>({ok:false,status:500,text:async()=>'read unavailable'}), message='500: read unavailable';
 const area=()=>$('area-error')?.textContent;
 faults.set(path,failed);await read();assert.equal(area(),message);
 const started=deferred(),body=deferred();
 faults.set(path,()=>({ok:true,status:200,json:()=>{started.resolve();return body.promise;}}));
 const recovering=read();await started.promise;assert.equal(area(),message,'HTTP success alone does not clear before parsing');
 body.resolve([]);await recovering;
 assert.equal(area(),undefined,'successful GET must clear its area error');
 assert.deepEqual(messages(),[message],'GET recovery only clears the area');clear();
 faults.delete(path);

 const x='/api/goal/g?project=A',y='/api/goal/g?project=B';
 const get=path=>run('get('+JSON.stringify(path)+').catch(fail)');
 faults.set(x,failed);await get(x);assert.equal(area(),message);
 await get(y);assert.equal(area(),message,'another project query does not clear the failed read');
 faults.set(y,failed);await get(y);assert.equal(area(),message);
 faults.delete(x);await get(x);assert.equal(area(),message,'the same text from a new read replaces the old source');
 faults.delete(y);await get(y);assert.equal(area(),undefined);clear();
 faults.set(x,failed);
 const delayed=await run(`get(${JSON.stringify(x)}).catch(error=>error)`);
 await get(y);run('fail')(delayed);assert.equal(area(),message,'another query cannot suppress a delayed report');
 faults.delete(x);await get(x);assert.equal(area(),undefined);clear();

 faults.set(path,failed);await read();assert.equal(area(),message);
 faults.set('/ui/stop',()=>({ok:false,status:500,text:async()=>JSON.stringify({error:'stop unavailable'})}));
 await act('ui-stop');assert.ok(calls.some(([path,method])=>path==='/ui/stop'&&method==='POST'));
 assert.equal(area(),'stop unavailable');
 faults.delete(path);await read();assert.equal(area(),'stop unavailable','GET recovery does not clear a newer write error');
 faults.delete('/ui/stop');clear();run('clearAreaError()');
 console.log('PASS area errors recover after parsing the same GET only, including query identity and replacement by a newer read or stop');
}

{
 await move('/done?view=tasks');clear();
 const [path]=calls.findLast(([path])=>path.startsWith('/api/project-done?'));
 const tables=(source,names)=>run(`${source==='A'?'events':'projectStreams.get("B")'}.handlers.tables({data:${JSON.stringify(JSON.stringify({project:source,tables:names}))}})`);
 const message='500: history unavailable', failure={ok:false,status:500,text:async()=>'history unavailable'};
 const good=response(JSON.parse(run('JSON.stringify(state.browse)'))), area=()=>$('area-error')?.textContent;
 const readsSince=before=>calls.slice(before).filter(([p])=>p===path).length;
 const read=source=>tables(source,['tasks']);
 {
  const quotas=deferred(),before=calls.length,stopMessage='stop unavailable';
  faults.set(path,()=>failure);faults.set('/api/quotas',()=>quotas.promise);
  // The history GET fails, but the tables round cannot report it until quota also settles.
  const reporting=tables('A',['tasks','quotas']);await flush();
  assert.deepEqual(Array.from(calls.slice(before),([p])=>p).sort(),['/api/quotas',path].sort());
  assert.deepEqual(messages(),[]);
  faults.set('/ui/stop',()=>({ok:false,status:500,text:async()=>JSON.stringify({error:stopMessage})}));
  await act('ui-stop');faults.delete('/ui/stop');
  assert.ok(calls.slice(before).some(([p,method])=>p==='/ui/stop'&&method==='POST'));
  assert.equal(area(),stopMessage);
  quotas.resolve(response([]));await reporting;faults.delete('/api/quotas');
  assert.deepEqual(messages(),[stopMessage,message],'the delayed failure still has its toast');
  assert.equal(area(),stopMessage,'an older history failure cannot overwrite the stop error');
  faults.delete(path);await read('B');assert.equal(readsSince(before),2);
  assert.equal(area(),stopMessage,'history recovery cannot clear the stop error');
  faults.set(path,()=>failure);await read('B');assert.equal(area(),message,'a newer read failure replaces the stop error');
  faults.delete(path);await read('B');assert.equal(area(),undefined);clear();
 }
 for(const olderFails of [true,false]){
  const history=deferred(),before=calls.length;
  faults.set(path,()=>history.promise);
  const older=read('A');await flush();assert.equal(readsSince(before),1);
  if(olderFails)faults.delete(path);else faults.set(path,()=>failure);
  await read('B');assert.equal(readsSince(before),2,'both streams fetch the exact same history query');
  const want=olderFails?undefined:message;
  assert.equal(area(),want);
  history.resolve(olderFails?failure:good);await older;
  assert.equal(area(),want,olderFails?'newer success suppresses an older failure':'older success cannot clear a newer failure');
  assert.deepEqual(messages(),[message]);
  faults.delete(path);
  if(!olderFails){await read('A');assert.equal(area(),undefined,'a newer successful read clears its path');}
  clear();
 }
 await move('/tasks?view=status');
 console.log('PASS SSE reads and stop report: area ownership follows request start order, not response or report order');
}

const boardPath='/api/projects';
const board=JSON.parse(run('JSON.stringify(state.browse)'));
board.partial=true;board.registry_error='registry offline';
faults.set(boardPath,()=>response(board));await run('(++state.serial,readPanels({tables:["projects"]}))');
assert.match(keyed('partial').textContent,/registry offline/);assert.equal(keyed('partial').querySelector('button'),null);
await move('/design');await run('refreshOnce()');assert.ok(keyed('partial'),'snapshot success does not close partial');
await move('/tasks?view=status');faults.set(boardPath,()=>bad('board unavailable'));await run('refreshOnce()');
assert.ok(keyed('partial'));assert.match(keyed('refresh').textContent,/board unavailable/);
const oldBoard=deferred();faults.set(boardPath,()=>oldBoard.promise);
const boardRead=run('(++state.serial,readPanels({tables:["projects"]}))');await flush();run('state.serial++');
oldBoard.resolve(response({...board,partial:false}));await boardRead;assert.ok(keyed('partial'),'discarded non-partial does not close');
faults.set(boardPath,()=>response({...board,partial:false}));await run('refreshOnce()');assert.equal(stack().length,0);
faults.delete(boardPath);
console.log('PASS partial true → false; no ×; snapshot success, failed read and stale success retain partial');

await move('/settings/accounts');
const connect=()=>act('provider-connect',{provider:'codex'});
run(`toastPost={seq:1,url:'https://login.invalid/device',code:'ABCD-EFGH'};toastData.settings.login={seq:1,active:true}`);
await connect();let login=keyed('login');assert.ok(login);assert.equal(login.getAttribute('role'),'alert');
assert.equal(login.querySelector('a').href,'https://login.invalid/device');assert.match(login.textContent,/ABCD-EFGH/);
assert.equal(login.querySelector('a').rel,'noopener noreferrer');
const loginPosts=()=>calls.filter(([p,method])=>p==='/provider/connect'&&method==='POST').length;
const count=loginPosts();await connect();await advance(4000);
assert.equal(keyed('login'),login);assert.equal(stack().length,1);assert.equal(loginPosts(),count);
data.settings.accounts.push({provider:'codex',key:'codex-new',rank:1,name:'new',connected:true});
await run('refreshOnce()');assert.ok(run('state.loginPending'));assert.equal(keyed('login'),login);
data.settings.login.active=false;
await run('refreshOnce()');assert.equal(run('state.loginPending'),null);assert.equal(keyed('login'),undefined);
run('toastPost.seq=2;toastData.settings.login={seq:2,active:true}');
await connect();assert.ok(keyed('login'));data.settings.login_error={provider:'codex',message:'denied',at:'new'};data.settings.login.active=false;
await run('refreshOnce()');assert.equal(keyed('login'),undefined);assert.equal(run('state.loginPending'),null);
const connectWait=deferred();faults.set('/provider/connect',()=>connectWait.promise);
const cb=button('provider-connect',{provider:'codex'});cb.click();await flush();
run(`toast('login','error','login')`);assert.ok(keyed('login'));
connectWait.resolve(bad('login request failed'));await flush();assert.equal(keyed('login'),undefined);
assert.equal(run('state.loginPending'),null);assert.match(stack()[0].textContent,/login request failed/);cb.remove();clear();faults.delete('/provider/connect');
run(`state.loginPending={seq:null}`);await connect();assert.equal(stack()[0].getAttribute('role'),'status');
await advance(5000);assert.equal(stack().length,0);run('state.loginPending=null');
console.log('PASS login link/code persist through repeated connect, new keys and 4s; sequenced success/error completion and request failure close login; plain pending hint expires');

const engineControl=()=>$('engine-menu').querySelector('[data-action="engine-start"],[data-action="engine-stop"]');
const openEngine=()=>{if(!$('engine-menu').matches(':popover-open'))$('engine').click();return engineControl();};
await move('/tasks?view=status');run('toastPost={}');
openEngine().click();await flush();await advance(30000);assert.match(keyed('engine').textContent,/엔진 상태가 아직 바뀌지 않았습니다/);
run(`fail(new Error('keep this'))`);openEngine().click();await flush();assert.equal(keyed('engine'),undefined);assert.deepEqual(messages(),['keep this']);
run('clearEngineWait()');clear();
console.log('PASS 30s engine timeout and next engine action closes only its notice');
await move('/projects');
assert.ok(openEngine());engineControl().click();await flush();assert.ok(openEngine().hasAttribute('disabled'));
await advance(30000);assert.equal(run('state.enginePending'),null);assert.equal(engineControl().hasAttribute('disabled'),false);
clear();console.log('PASS engine timeout releases the current global menu control');
for(const [action,state,code] of [['engine-start','stopped',409],['engine-stop','running',500],['engine-start','stopped',0]]){
 const path='/engine/'+action.slice(7), waiting=deferred();
 const emit=source=>run('('+JSON.stringify(source)+'==="A"?events:projectStreams.get("B")).handlers.rows({data:JSON.stringify({source:'+JSON.stringify(source)+',engine:{...sourceViews.get('+JSON.stringify(source)+').engine,state:'+JSON.stringify(state)+'}})})');
 await emit('A');await emit('B');await flush();
 const original=openEngine();assert.equal(original.dataset.action,action);
 faults.set(path,async()=>{await waiting.promise;if(!code)throw new Error('engine connection lost');return {ok:false,status:code,text:async()=>JSON.stringify({error:'engine request denied'})};});
 original.click();await flush();
 await emit('A');await flush();
 assert.notEqual(engineControl(),original);assert.equal(original.isConnected,false);
 assert.equal(openEngine().hasAttribute('disabled'),true);
 assert.equal(engineControl().getAttribute('aria-busy'),'true');
 const inFlight=calls.filter(([p,method])=>p===path&&method==='POST').length;
 engineControl().click();await flush();assert.equal(calls.filter(([p,method])=>p===path&&method==='POST').length,inFlight);
 waiting.resolve();await flush();
 assert.equal(run('state.enginePending'),null);assert.equal(run('state.engineTimer'),null);assert.equal(run('state.writeBusy'),false);
 assert.equal(engineControl().hasAttribute('disabled'),false);assert.equal(!!engineControl().disabled,false);
 assert.equal(engineControl().getAttribute('aria-busy'),null);
 assert.equal(engineControl().textContent,action==='engine-start'?'엔진 켜기':'엔진 끄기');
 assert.ok(messages().some(text=>text.includes(code?'engine request denied':'engine connection lost')));
 assert.equal(openEngine().hasAttribute('disabled'),false);
 faults.delete(path);const before=calls.filter(([p,method])=>p===path&&method==='POST').length;
 engineControl().click();await flush();
 const posts=calls.filter(([p,method])=>p===path&&method==='POST');assert.equal(posts.length,before+1);assert.equal(posts.at(-1)[3],null);
 assert.deepEqual(JSON.parse(posts.at(-1)[2]),{});
 await advance(30000);clear();
}
console.log('PASS current global engine control deduplicates requests, releases after delayed 409/500/connection failure and retries without project parameters');


await move('/tasks');clear();
{
 const reads=[];let active=0,max=0;
 faults.set('/api/projects',async()=>{const read=deferred();reads.push(read);max=Math.max(max,++active);try{return await read.promise;}finally{active--;}});
 faults.set('/api/quotas',()=>bad('quota failed early'));
 const before=calls.length,first=run('refresh()');await flush();
 const second=run('refresh()'),third=run('refresh()');await flush();assert.equal(reads.length,1);assert.equal(active,1);
 reads[0].resolve(response({projects:run('state.projects')}));await flush();assert.equal(reads.length,2);assert.equal(active,1);
 reads[1].resolve(response({projects:run('state.projects')}));await Promise.all([first,second,third]);
 assert.equal(max,1);assert.equal(reads.length,2);assert.ok(!calls.slice(before).some(([p])=>p==='/api/snapshot'));
 faults.delete('/api/projects');faults.delete('/api/quotas');await run('refresh()');clear();
}
for(const [kind,title,want] of [
 ['engine_stopped','🛑 엔진이 멈췄다','엔진이 멈췄다'],
 ['blocked','🔧 사용자 제목','🔧 사용자 제목'],['retro','📐 사용자 제안','📐 사용자 제안']]){
 run('screenRows({source:currentProject(),inbox:'+JSON.stringify([{kind,title,text:'내용',key:'k'}])+'})');
 assert.equal($('inbox').querySelector('.inbox-title').textContent,want);
 if(kind==='retro')assert.equal($('inbox').querySelector('.inbox-kind').textContent,'자가개선');
}
console.log('PASS coalesced refresh with early quota failure and pending project read, no snapshot reads; inbox generated/user emoji titles and retro kind');

await run('refreshOnce()');
assert.equal($('engine-actions').querySelector('[data-action="ui-restart"]'),null);
run(`events.handlers.ui();`);
assert.equal(keyed('ui').dataset.message,'UI 재시작 중');
console.log('PASS UI restart action removed; restart observation covered by TestConsoleRestartJS');

await move('/settings/accounts');clear();run(`state.loginPending={seq:null}`);
const pendingLogin=run('state.loginPending');data.settings.accounts.reverse();await run('refreshOnce()');assert.equal(run('state.loginPending'),pendingLogin);run('state.loginPending=null');
const settingsOld=deferred();faults.set('/api/settings?profiles=1',()=>settingsOld.promise);
const settingsRead=run('refresh(true)');await flush();assert.equal(run('state.settingsBusy'),true);
run('state.serial++');const screenRead=run('refreshOnce()');await flush();settingsOld.resolve(response({...data.settings,revision:'accepted-late'}));await settingsRead;await screenRead;await flush();
assert.equal(run('state.settings.revision'),'accepted-late');assert.equal(run('state.settingsDirty'),false);
const settingsFirst=deferred(),settingsLast=deferred();let settingsHits=0;
faults.set('/api/settings?profiles=1',()=>++settingsHits===1?settingsFirst.promise:settingsLast.promise);
const replacing=run('refresh(true)');await flush();run('refresh(true)');
settingsFirst.resolve(response({...data.settings,revision:'discard-me'}));await flush();
assert.notEqual(run('state.settings.revision'),'discard-me');assert.equal(run('state.settingsDirty'),true);assert.equal(settingsHits,2);
settingsLast.resolve(response({...data.settings,revision:'latest'}));await replacing;await flush();assert.equal(run('state.settings.revision'),'latest');assert.equal(run('state.settingsDirty'),false);faults.delete('/api/settings?profiles=1');
console.log('PASS settings lifetimes: reorder is not login completion, slow screen round applies, latest explicit read alone clears dirty');

const html=await readFile(new URL('console/index.html',import.meta.url),'utf8'),js=await readFile(new URL('console/console.js',import.meta.url),'utf8');
assert.doesNotMatch(html,/id="notice"/);assert.doesNotMatch(js,/\$\('notice'\)/);
assert.equal($('toasts').parent,document.body);assert.ok(!document.querySelector('header').contains($('toasts')));
assert.ok(!$('toasts').style.top);
assert.doesNotMatch(js,/\$\('toasts'\)\.style\.top/);
console.log('PASS toast remains outside the PC header; visual placement is not asserted');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console.js/views.js/index.html; fake clock/API, no operational resources; browser layout NOT tested`);

await move('/tasks');
{
 const card={kind:'retro',key:'retro',id:'retro-card',seq:21,text:'core/engine 12070줄 — 중복과 리뷰 지적이 겹침'};
 data.snapshot.inbox=[card];run('screenRows({source:currentProject(),inbox:toastData.snapshot.inbox})');
 const b=$('inbox').querySelector('[data-action="design-chat"]');assert.ok(b);assert.equal(b.querySelector('a'),null);assert.equal(b.querySelector('button'),null);
 const source='IyBjYXJk';
 faults.set('/api/retro-card/retro-card?project=A',()=>response({id:card.id,source}));
 let payload;faults.set('/design/send',(_path,options)=>{payload=JSON.parse(options.body);return response({chat:17});});
 data.settings.roles.reviewer=[{provider:'codex',model:'fixture',effort:'high'}];
 $('bell').click();assert.equal($('bell').getAttribute('aria-expanded'),'true');b.click();await flush();
 document.querySelector('[data-action="retro-start-submit"]').click();await flush();
 assert.ok(calls.some(([path,method])=>path==='/api/retro-card/retro-card?project=A'&&method==='GET'));
 faults.delete('/api/retro-card/retro-card?project=A');
 assert.equal(payload.chat,0);assert.equal(payload.text,'retro 카드 retro-card를 상담하자');
 assert.deepEqual(payload.attachments,[{name:'retro-card.md',mime:'text/plain',data:source}]);
 assert.equal($('inbox').hidden,true);assert.equal($('bell').getAttribute('aria-expanded'),'false');assert.equal(run('route'),'/design/17');await move('/tasks');
}
data.snapshot.inbox=[];run('state.snapshot.inbox=[]');await act('design-chat',{card:'gone'});
document.querySelector('[data-action="retro-start-submit"]').click();await flush();assert.match($('retro-start-error').textContent,/카드가 더 이상 열려 있지 않습니다/);
document.querySelector('[data-action="retro-start-cancel"]').click();await flush();faults.delete('/design/send');clear();
console.log('PASS retro card payload, inbox closes and design route; vanished card error');

{
 const card={kind:'design_ready',id:'17/ready-goal',chat:17,goal:'ready-goal',revision:4,title:'검토한 설계',text:'대화 검토한 설계에서 등록 준비가 된 설계가 있습니다.',key:'design-ready:17/ready-goal:r4'};
 data.snapshot.inbox=[card];run('screenRows({source:currentProject(),inbox:toastData.snapshot.inbox})');
 const open=$('inbox').querySelector('[data-action="design-open"]'),register=$('inbox').querySelector('[data-action="design-register"]');
 assert.ok(open);assert.ok(register);assert.equal(open.querySelector('button'),null);assert.equal(register.parent,open.parent);
 assert.equal(open.querySelector('.inbox-kind').textContent,'설계 등록');assert.match(open.textContent,/대화 검토한 설계에서 등록 준비/);
 let payload;faults.set('/design/register',(_path,options)=>{payload=JSON.parse(options.body);return {ok:false,status:409,text:async()=>JSON.stringify({error:'등록 준비가 된 판본이 아닙니다.'})};});
 $('bell').click();register.click();await flush();
 assert.deepEqual(payload,{chat:17,goal:'ready-goal',revision:4});assert.match($('toasts').textContent,/등록 준비가 된 판본이 아닙니다/);
 assert.equal(run('route'),'/tasks');assert.equal(register.disabled,false);clear();
 faults.set('/design/register',(_path,options)=>{payload=JSON.parse(options.body);return response({goal:'ready-goal'});});
 register.click();await flush();
 assert.deepEqual(payload,{chat:17,goal:'ready-goal',revision:4});assert.deepEqual(messages(),['Goal ready-goal를 등록했습니다.']);
 assert.equal(run('route'),'/tasks');assert.equal($('inbox').hidden,false);
 run('screenRows({source:currentProject(),inbox:[]})');await flush();assert.equal($('inbox').querySelector('[data-action="design-register"]'),null);
 run('screenRows({source:currentProject(),inbox:toastData.snapshot.inbox})');
 const posts=calls.filter(([,method])=>method==='POST').length;
 $('inbox').querySelector('[data-action="design-open"]').click();await flush();
 assert.equal(run('route'),'/design/17');assert.equal($('inbox').hidden,true);assert.equal($('bell').getAttribute('aria-expanded'),'false');
 assert.equal(calls.filter(([,method])=>method==='POST').length,posts,'opening a ready design must not register or send a chat message');
 const reads=requests.filter(path=>path==='/api/design').length;
 await run('readPanels({project:currentProject(),tables:["design_drafts"]})');
 assert.equal(requests.filter(path=>path==='/api/design').length,reads+1,'another window changing or registering a draft must re-read the open draft panel');
 faults.delete('/design/register');data.snapshot.inbox=[];run('state.snapshot.inbox=[]');await move('/tasks');clear();
}
console.log('PASS ready design sibling controls, registration payload/conflict/success, snapshot removal and read-only chat navigation');

Object.assign(context,{crypto:webcrypto});
for(const [ask,kind,label,turn] of [['draft','초안 작성','작성',41],['revise','초안 수정','수정',42]]) {
 const card={kind:'design_ask',id:'23/'+turn,chat:23,source_turn_id:turn,ask,title:'다른 프로젝트의 초안',text:'초안 확인',key:'design-ask:23/'+turn};
 run('screenRows({source:"B",inbox:'+JSON.stringify([card])+'})');
 const open=$('inbox').querySelector('[data-action="design-open"]'),answer=$('inbox').querySelector('[data-action="design-ask"]');
 assert.ok(open);assert.ok(answer);assert.equal(answer.textContent,label);
 assert.equal(open.querySelector('.inbox-kind').textContent,kind);
 assert.equal(open.querySelector('button'),null);assert.equal(answer.parent,open.parent);
 if($('inbox').hidden)$('bell').click();
 const waiting=deferred(),before=calls.length;
 faults.set('/design/choice/answer',()=>waiting.promise);
 answer.click();answer.click();await flush();
 const posts=calls.slice(before).filter(([,method])=>method==='POST');
 assert.equal(posts.length,1,'a second click while sending must not answer twice');
 assert.equal(posts[0][0],'/design/choice/answer');assert.equal(posts[0][3],'B');
 const payload=JSON.parse(posts[0][2]);assert.equal(typeof payload.request_id,'string');assert.ok(payload.request_id.length>0);
 assert.deepEqual(payload,{chat:23,source_turn_id:turn,request_id:payload.request_id,accepts_choices:true,answers:[{option_id:'go'}]});
 waiting.resolve({ok:false,status:409,text:async()=>JSON.stringify({error:'카드가 더 이상 열려 있지 않습니다.'})});await flush();
 assert.match($('toasts').textContent,/카드가 더 이상 열려 있지 않습니다/);assert.equal(answer.disabled,false);clear();
 faults.set('/design/choice/answer',()=>response({turn:turn+1}));
 const retry=calls.length;answer.click();await flush();assert.equal(calls.length,retry+1,'answering relies on SSE instead of extra reads');
 assert.equal(run('route'),'/tasks');assert.equal(stack().length,0);
 run('screenRows({source:"B",inbox:[]})');await flush();assert.equal($('inbox').querySelector('[data-action="design-ask"]'),null);
 run('screenRows({source:"B",inbox:'+JSON.stringify([card])+'})');
 const readsOnly=calls.filter(([,method])=>method==='POST').length;
 $('inbox').querySelector('[data-action="design-open"]').click();await flush();
 assert.equal(run('route'),'/design/23');assert.equal(new URLSearchParams(run('location.search')).get('source'),'B');assert.equal($('inbox').hidden,true);
 assert.equal(calls.filter(([,method])=>method==='POST').length,readsOnly,'opening the conversation must not answer');
 faults.delete('/design/choice/answer');run('screenRows({source:"B",inbox:[]})');await move('/tasks');clear();
}
console.log('PASS draft/revise inbox labels, sibling action, foreign-source exact one-shot answer, error toast, SSE removal and read-only navigation');

// Execute the shipped page script with the host present before its constants initialize.
const pageCode=js.replace(/^import .*;\r?\n/gm,'');
for(const hosted of [true,false]) {
 clear();run('state.loginPending=null');run(`toastPost={seq:3,url:'https://login.invalid/window'};toastData.settings.login={seq:3,active:true}`);
 run(`(function(window){
  ${pageCode}
  windowLoginWrite=writeAction;windowLoginReady=()=>navigate('/settings/accounts');
 })(Object.assign(Object.create(window),{chrome:${hosted?'{webview:{addEventListener(){},postMessage(){}}}':'null'},open:()=>{windowLoginOpens++;return {};}}));
 windowLoginOpens=0;`);
 await flush();await run('windowLoginReady()');await flush();
 const b=button('provider-connect',{provider:'codex'});
 b.onclick=event=>{event.stopPropagation();run('windowLoginWrite')(b);};
 b.click();await flush();b.remove();
 assert.equal(run('windowLoginOpens'),hosted?0:1);
 if(hosted){assert.equal(keyed('login').querySelector('a').href,'https://login.invalid/window');assert.match(keyed('login').textContent,/로그인 페이지 열기/);}
 else assert.equal(keyed('login'),undefined);
}
clear();console.log('PASS WebView login click opens no blank popup and offers the result link; browser still opens its popup');
