import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {test} from 'node:test';
import {root} from './rows_dom.mjs';
import {File} from 'node:buffer';
import {webcrypto} from 'node:crypto';
globalThis.File=File;if(!globalThis.crypto)Object.defineProperty(globalThis,'crypto',{value:webcrypto});
const records=new Map(),storageOps=[];let storageFault=false,storageFaultKey=null,writeGate=null,cursorGate=null,draftReadGate=null,putCount=0;
globalThis.IDBKeyRange={bound:(lower,upper)=>({lower,upper})};
const database={transaction(){
 const tx={objectStore:()=>({get:key=>op('get',key),openCursor:range=>op('cursor',range),put:(value,key)=>op('put',key,value),delete:key=>op('delete',key)})};
 const op=(kind,key,value)=>{
  const req={},entries=kind==='cursor'?[...records].filter(([k])=>typeof k==='string'&&k>=key.lower&&k<=key.upper).sort(([a],[b])=>a.localeCompare(b)):[];let index=0;
  storageOps.push({kind,key,value});
  const finish=()=>{
   if(storageFault||kind!=='get'&&kind!=='cursor'&&key===storageFaultKey){tx.error=Error('storage unavailable');tx.onabort?.();return;}
   if(writeGate&&(kind==='put'||kind==='delete')&&(!writeGate.match||writeGate.match({kind,key,value}))){const gate=writeGate;writeGate=null;gate.arrived.resolve();gate.release.promise.then(finish);return;}
   if(kind==='cursor'){
    const entry=entries[index++];req.result=entry?{key:entry[0],value:structuredClone(entry[1]),continue:()=>setImmediate(finish)}:null;
    req.onsuccess?.();if(entry)return;
   }
   if(kind==='get'){
    req.result=structuredClone(records.get(key));
    if(draftReadGate?.key===key){const gate=draftReadGate;draftReadGate=null;gate.arrived.resolve();gate.release.promise.then(()=>tx.oncomplete?.());return;}
   }
   if(kind==='put'){putCount++;records.set(key,structuredClone(value));}if(kind==='delete')records.delete(key);
   tx.oncomplete?.();
  };
  if(kind==='cursor'&&cursorGate){const gate=cursorGate;cursorGate=null;gate.arrived.resolve();gate.release.promise.then(()=>setImmediate(finish));}
  else setImmediate(finish);
  return req;
 };return tx;
}};
globalThis.indexedDB={open(name,version){assert.equal(name,'theora-design');assert.equal(version,1);const req={result:database};setImmediate(()=>req.onsuccess?.());return req;}};
const read=name=>readFile(new URL('console/'+name,import.meta.url),'utf8');
const url=s=>'data:text/javascript;base64,'+Buffer.from(s).toString('base64');
const graph=url(await read('graph.js')),table=url(await read('table.js'));
const views=url((await read('views.js')).replace("'./graph.js'",JSON.stringify(graph)).replace("'./table.js'",JSON.stringify(table)));
const V=await import(views);
const D=await import(url((await read('design.js')).replace("'/static/views.js'",JSON.stringify(views))));
const proto=Object.getPrototypeOf(document.createElement('div'));
Object.defineProperty(proto,'id',{configurable:true,get(){return this.getAttribute('id');},set(value){this.setAttribute('id',value);}});
proto.hasAttribute=function(name){return this.getAttribute(name)!==undefined;};
proto.blur=function(){if(document.activeElement!==this)return;document.activeElement=document.body;this.dispatchEvent({type:'focusout',bubbles:true,relatedTarget:null});};
proto.showModal=function(){this.open=true;};
proto.showPopover=function(options){if(!this.open){this.invoker=options?.source;this.open=true;this.ontoggle?.({newState:'open'});}};
proto.hidePopover=function(){if(this.open){this.open=false;this.ontoggle?.({newState:'closed'});}};
globalThis.window={innerWidth:1024,innerHeight:768,addEventListener(){},removeEventListener(){}};
const bounds=proto.getBoundingClientRect;proto.getBoundingClientRect=function(){return {...bounds.call(this),right:900,height:120,width:180};};
proto.close=function(){this.open=false;this.fire('close');};
document.body=root;
const flush=async()=>{for(let i=0;i<8;i++)await Promise.resolve();};
// Holding one write lets a test reload the page in the middle of a save.
function holdWrite(match){
 let release;
 const released=new Promise(resolve=>release=resolve),reached=new Promise(resolve=>{
  const arrived={resolve};writeGate={match,arrived,release:{promise:released}};
 });
 return {reached,release:()=>release()};
}
const detail={chat:{id:7,title:'한 대화',kind:'telegram',mode:'sandbox',folders:['/notes']},turns:[{id:1,text:'hello',answer:'안녕',delivery:'done'}],drafts:[{id:'one',title:'첫 초안',revision:1,goal_id:'',body:{design:'첫 본문',tasks:[]}},{id:'two',title:'둘째 초안',revision:3,goal_id:'',body:{design:'둘째 본문',tasks:[]}}]};
const profile={name:'나래',mode:'sandbox',folders:[],rules:[],detect_threshold:0.65};
const config={assistant:profile,roles:{reviewer:[{provider:'codex',model:'gpt-6.1-sol',effort:'high'}]},models:{},models_shown:[]};
const calls=[],navigation=[],notices=[],failures=[];let reply={status:200},expectFailure=false;
let api;const draw=()=>api.draw(root,7,'stopped',()=>true);
api=D.create(async path=>path==='/api/design'?{chats:[detail.chat]}:path==='/api/settings'?config:structuredClone(detail),async(path,body)=>{
 calls.push({path,body});
 if(path==='/design/register'&&reply.status===200){const draft=detail.drafts.find(d=>d.id===body.goal);draft.goal_id=body.goal;draft.ready=false;}
 return reply;
},async path=>navigation.push(path),error=>{if(!expectFailure)assert.fail(error.message);failures.push(error.message);},draw,()=>{},(text,kind)=>notices.push({text,kind}));

test('unified chat list, profile, draft selection and four menu actions',async()=>{
 await draw();await flush();
 assert.match(root.querySelector('.design-list').textContent,/한 대화/);
 assert.match(root.querySelector('.design-heading').textContent,/나래/);
 const opener=document.getElementById('design-menu-button'),menu=document.getElementById('design-chat-menu');
 assert.equal(menu.getAttribute('role'),'menu');
 const items=menu.querySelectorAll('[role=menuitem]');
 assert.equal(items.length,4);
 const key=(node,k)=>{let prevented=false;node.onkeydown({key:k,target:document.activeElement||opener,preventDefault(){prevented=true;}});assert.ok(prevented,k+' was not consumed');};
 opener.focus();key(opener,'ArrowDown');assert.equal(opener.getAttribute('aria-expanded'),'true');assert.equal(document.activeElement,items[0]);
 for(const [k,index] of [['ArrowDown',1],['End',3],['ArrowDown',0],['ArrowUp',3],['Home',0]]){key(menu,k);assert.equal(document.activeElement,items[index]);}
 key(menu,'Escape');assert.equal(menu.open,false);assert.equal(document.activeElement,opener);assert.equal(opener.getAttribute('aria-expanded'),'false');
 key(opener,'ArrowUp');assert.equal(document.activeElement,items[3]);menu.hidePopover();assert.equal(document.activeElement,opener);
 assert.deepEqual(document.getElementById('design-chat-menu').querySelectorAll('[data-chat-action]').map(n=>n.textContent),['설정','압축','초기화','삭제']);
 assert.match(root.querySelector('.design-draft-body').textContent,/첫 본문/);
 root.querySelector('[data-draft-id="two"]').onclick();await flush();
 assert.match(root.querySelector('.design-draft-body').textContent,/둘째 본문/);
 assert.match(root.querySelector('.design-draft-heading').textContent,/r3/);
 let copied;Object.defineProperty(globalThis,'navigator',{configurable:true,value:{clipboard:{writeText:async text=>{copied=text;}}}});
 await document.getElementById('design-copy').onclick();assert.deepEqual(JSON.parse(copied),detail.drafts[1].body);
 detail.drafts[1].goal_id='g-two';await draw();await flush();
 assert.equal(root.querySelector('[data-draft-id="two"]'),null);
 assert.equal(root.querySelector('[data-draft-id="one"]').getAttribute('aria-pressed'),'true');
 assert.match(root.querySelector('.design-draft-body').textContent,/첫 본문/);
 root.querySelector('[data-draft-tab="json"]').onclick();await flush();
 const shown=JSON.parse(root.querySelector('.design-draft-body').textContent);
 assert.deepEqual(shown,detail.drafts[0].body);
 await document.getElementById('design-copy').onclick();assert.deepEqual(JSON.parse(copied),shown);
 assert.equal(document.getElementById('design-register'),null);
 detail.drafts[1].ready=true;await draw();await flush();
 root.querySelector('[data-draft-id="two"]').onclick();await flush();
 assert.match(root.querySelector('.design-draft-body').textContent,/둘째 본문/);
 assert.equal(document.getElementById('design-register').textContent,'등록');
 expectFailure=true;reply={status:409,error:'등록 준비가 된 판본이 아닙니다.'};
 await document.getElementById('design-register').onclick();
 assert.deepEqual(calls.at(-1),{path:'/design/register',body:{chat:7,goal:'two',revision:3}});
 assert.deepEqual(failures,['등록 준비가 된 판본이 아닙니다.']);
 assert.equal(document.getElementById('design-register').disabled,false);
 assert.equal(notices.length,0);expectFailure=false;
 reply={status:200,goal:'two'};
 await document.getElementById('design-register').onclick();await flush();
 assert.equal(root.querySelector('[data-draft-id="two"]'),null,'registration must re-read and remove the ready draft');
 assert.equal(document.getElementById('design-register'),null);
 assert.deepEqual(notices,[{text:'Goal two를 등록했습니다.',kind:'info'}]);
 reply={status:200};
 const action=name=>{const menu=document.getElementById('design-chat-menu');menu.showPopover();menu.querySelector(`[data-chat-action="${name}"]`).onclick();};
 const confirm=()=>root.querySelector('[data-chat-dialog="dialog-confirm"]');
 const cancel=()=>root.querySelector('[data-chat-dialog="dialog-cancel"]');
 action('scope');document.getElementById('chat-mode').value='unrestricted';document.getElementById('chat-folders').value='/first\n/second';
 reply={status:400,error:'invalid folder'};await confirm().onclick();
 assert.match(root.querySelector('dialog').querySelector('.error-text').textContent,/invalid folder/);
 const form=root.querySelector('dialog'),folders=document.getElementById('chat-folders'),oldOpener=document.getElementById('design-menu-button');
 folders.selectionStart=1;folders.selectionEnd=5;folders.focus();
 // A current heading replaces the original opener while the failed form still targets its captured chat.
 detail.chat.title='갱신된 대화';await draw();await flush();
 assert.equal(oldOpener.isConnected,false);assert.equal(root.querySelector('dialog'),form);
 assert.match(form.querySelector('.error-text').textContent,/invalid folder/);
 reply={status:200};await confirm().onclick();
 assert.equal(document.activeElement,document.getElementById('design-menu-button'));
 const completed=calls.length;await form.querySelector('[data-chat-dialog="dialog-confirm"]').onclick();assert.equal(calls.length,completed,'a closed dialog accepted confirmation');
 detail.chat.title='한 대화';globalThis.window.innerWidth=1024;globalThis.window.innerHeight=768;
 assert.deepEqual(calls.at(-1),{path:'/design/scope',body:{chat:7,mode:'unrestricted',folders:['/first','/second']}});
 action('compact');await flush();assert.equal(calls.at(-1).path,'/design/compact');
 action('reset');await confirm().onclick();assert.equal(calls.at(-1).path,'/design/reset');
 const before=calls.length;action('delete');cancel().onclick();assert.equal(calls.length,before);
 assert.equal(document.activeElement,document.getElementById('design-menu-button'));
 document.getElementById('design-chat-menu').querySelector('[data-chat-action="compact"]').onclick();await flush();assert.equal(calls.length,before,'a closed chat menu accepted an action');
 action('delete');await confirm().onclick();assert.equal(calls.at(-1).path,'/design/delete');assert.deepEqual(navigation,['/design']);
});

test('narrow screen shows the list and the draft one at a time',async()=>{
 globalThis.window.innerWidth=390;
 const list=()=>root.querySelector('.design-list'),body=()=>root.querySelector('.design-conversation'),draft=()=>root.querySelector('.design-draft');
 const btn=id=>document.getElementById(id);
 await draw();await flush();
 assert.equal(list().hidden,true);assert.equal(list().inert,true);
 assert.equal(body().hidden,false);assert.equal(body().inert,false);
 assert.equal(draft().hidden,true);assert.equal(draft().inert,true);
 assert.equal(btn('design-list-toggle').hidden,false);assert.equal(btn('design-list-back').hidden,true);
 const input=document.getElementById('design-text');input.value='쓰던 글';input.selectionStart=1;input.selectionEnd=3;
 btn('design-list-toggle').onclick();
 assert.equal(list().hidden,false);assert.equal(list().inert,false);
 assert.equal(body().hidden,true);assert.equal(body().inert,true);assert.equal(draft().hidden,true);
 assert.equal(btn('design-list-back').hidden,false);assert.equal(btn('design-list-toggle').hidden,true); assert.equal(document.activeElement,list().querySelector('a.active'));
 assert.deepEqual(list().querySelectorAll('a').map(a=>a.getAttribute('href')),['/design/7'],'the list keeps the real chat route as its selection target');
 list().scrollTop=57;
 btn('design-list-back').onclick();await flush();
 assert.equal(body().hidden,false);assert.equal(list().hidden,true);
 assert.equal(document.activeElement,btn('design-list-toggle'));
 assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'쓰던 글');assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);
 btn('design-list-toggle').onclick();
 assert.equal(list().scrollTop,57);
 btn('design-list-back').onclick();await flush();
 btn('design-draft-toggle').onclick();await flush();
 assert.equal(draft().hidden,false);assert.equal(draft().inert,false);assert.equal(body().hidden,true);assert.equal(list().hidden,true);
 assert.match(draft().textContent,/첫 본문/);
 btn('design-draft-toggle').onclick();await flush();
 assert.equal(draft().hidden,true);assert.equal(body().hidden,false);assert.equal(document.activeElement,btn('design-draft-toggle'));
 assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'쓰던 글');assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);
 globalThis.window.innerWidth=1024;
 await draw();await flush();
 assert.equal(list().hidden,false);assert.equal(body().hidden,false);assert.equal(draft().hidden,false);
 assert.equal(list().inert,false);assert.equal(draft().inert,false);
 assert.equal(btn('design-list-toggle').hidden,true);assert.equal(btn('design-list-back').hidden,true);
 assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'쓰던 글');
});

test('a covered body keeps its reading anchor when the open chat is chosen again',async()=>{
 globalThis.window.innerWidth=390;
 const turns=Array.from({length:8},(_,i)=>({id:100+i,text:'Long question '+i,answer:'Long answer '+i,delivery:'done'}));
 detail.turns=turns;detail.chat.title='긴 대화';
 await draw();await flush();
 const thread=document.getElementById('design-thread');
 // Read a message above the bottom so the kept position is an anchor, not the end.
 thread.scrollTop=60;thread.fire('scroll');
 assert.ok(thread.scrollTop>0,'the long chat did not scroll away from the bottom');
 assert.match(thread.textContent,/Long answer 0/);
 const list=root.querySelector('.design-list'),body=root.querySelector('.design-conversation');
 document.getElementById('design-list-toggle').onclick();await flush();
 assert.equal(body.hidden,true,'the list did not cover the body');
 assert.equal(thread.scrollTop,0,'a hidden body kept an offset the browser would drop');
 list.querySelectorAll('a').find(a=>a.getAttribute('href')==='/design/7').onclick({button:0});
 await draw(7);await flush();
 assert.equal(body.hidden,false,'choosing the open chat did not return to the body');
 assert.equal(document.getElementById('design-thread'),thread,'the covered body was replaced instead of being kept');
 assert.ok(thread.scrollTop>0,'choosing the open chat lost the reading position');
 assert.match(thread.textContent,/Long answer 0/,'the restored position no longer shows the message being read');
 globalThis.window.innerWidth=1024;
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done'}];detail.chat.title='한 대화';
});

// A browser element reaches its parent only through parentElement/parentNode, so replace the fixture's `.parent` shorthand.
const onlyStandardParents=node=>{const parent=node.parent;Object.defineProperty(node,'parent',{value:undefined,configurable:true});Object.defineProperty(node,'parentElement',{value:parent,configurable:true});Object.defineProperty(node,'parentNode',{value:parent,configurable:true});};
test('phone heading menu and turn folds keep their content without posting',async()=>{
 globalThis.window.innerWidth=390;
 const usage={uncached:10,cached:2,output:3};
 detail.chat.title='전체 제목을 메뉴에서 읽는 아주 긴 대화 제목';Object.assign(detail.chat,usage);
 const drafts=detail.drafts;detail.drafts=[{id:'registered',goal_id:'g',title:'등록 초안'}];
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done',answered_model:'gpt-6.1-sol',usage:{uncached:4,cached:0,output:2},created_at:'2026-10-17T00:00:00Z',answered_at:'2026-10-17T00:00:10Z'}];
 const before=calls.length;
 await draw();await flush();
 const folds=()=>[...root.querySelectorAll('[data-fold]')];
 const trigger=key=>folds().find(n=>n.dataset.fold===key)?.designFold;
 const folded=node=>node.getAttribute('data-folded')!==undefined;
 assert.deepEqual(folds().map(n=>n.dataset.fold).sort(),['turn:1'],'phone usage is read in the heading menu, not a fold');
 const head=root.querySelector('.design-heading'),menu=document.getElementById('design-chat-menu'),reading=menu.querySelector('.design-menu-reading');
 assert.equal(menu.children[0],reading);
 assert.equal(reading.querySelector('p').textContent,detail.chat.title);
 assert.equal(reading.querySelector('.design-chat-stats').textContent,'누적 사용량 · 입력 12 (캐시 2) · 출력 3');
 assert.equal(head.querySelectorAll('.design-chat-stats').length,1);assert.ok(menu.contains(head.querySelector('.design-chat-stats')));
 const goal=menu.querySelector('[data-design-goal]');assert.equal(goal.dataset.designGoal,'g');
 assert.equal(head.querySelectorAll('[data-design-goal]').length,1);assert.equal(menu.children[1],goal);
 assert.equal(menu.children[2].getAttribute('role'),'separator');
 assert.deepEqual(menu.querySelectorAll('[role=menuitem]').map(n=>n.textContent),['Goal g 확인','설정','압축','초기화','삭제']);
 const key=(node,value)=>{let prevented=false;node.onkeydown({key:value,target:document.activeElement,preventDefault(){prevented=true;},stopPropagation(){}});assert.ok(prevented);};
 const opener=document.getElementById('design-menu-button');opener.focus();key(opener,'ArrowDown');
 assert.equal(document.activeElement,goal,'reading text must not take the first menu focus');
 const items=menu.querySelectorAll('[role=menuitem]');
 for(const index of [1,2,3,4,0]){key(menu,'ArrowDown');assert.equal(document.activeElement,items[index]);}
 for(const [value,index] of [['ArrowUp',4],['Home',0],['End',4]]){key(menu,value);assert.equal(document.activeElement,items[index]);}
 key(menu,'Escape');assert.equal(document.activeElement,opener);assert.equal(menu.open,false);
 for(const node of folds())assert.ok(folded(node),node.dataset.fold+' was not folded');
 for(const node of folds())assert.equal(trigger(node.dataset.fold).getAttribute('aria-expanded'),'false');
 const answer=root.querySelector('[data-message="1:answer"]');
 const keep=answer.querySelector('[data-fold-keep]');
 assert.ok(keep&&keep.textContent.trim(),'the answer time disappeared with the turn detail');
 assert.equal(keep.parentElement.getAttribute('data-folded'),'','the answer time shares the folded block');
 assert.equal(answer.querySelector('[data-fold]').getAttribute('data-folded'),'','the turn detail was not folded');
 for(const id of ['design-text','design-send','design-stop','design-attach'])
  assert.equal(document.getElementById(id).closest?.('[data-fold]')??null,null,id+' was folded away');
 assert.equal(calls.length,before,'folding a block posted something');
 document.getElementById('design-model').click();
 assert.equal(document.getElementById('design-model-menu').matches(':popover-open'),true);
 assert.equal(calls.length,before,'opening model choices posted a model change');
 const input=document.getElementById('design-text');input.value='쓰던 글';input.selectionStart=1;input.selectionEnd=3;
 await draw();await flush();
 assert.equal(document.getElementById('design-model-menu').matches(':popover-open'),true,'a redraw closed model choices');
 document.getElementById('design-model-menu').hidePopover();
 assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'쓰던 글');
 assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);
 globalThis.window.innerWidth=720;await draw();await flush();
 assert.deepEqual(folds().map(n=>n.dataset.fold).sort(),['turn:1','usage:7'],'the intermediate narrow layout retains the usage fold');
 const usageFold=()=>root.querySelector('.design-heading [data-fold]');
 assert.ok(usageFold(),'the heading offers no usage fold');
 root.querySelector('.design-heading [data-fold]').designFold.focus();
 const firstUsageButton=root.querySelector('.design-heading [data-fold]').designFold;
 trigger('usage:7').onclick();
 assert.equal(folded(usageFold()),false,'opening the usage fold did not show it');
 root.querySelector('.design-heading [data-fold]').designFold.focus();
 // A real element has no `.parent` field; hide the fixture's so the walk must use parentElement/parentNode.
 onlyStandardParents(document.activeElement);
 Object.assign(detail.chat,{uncached:99,cached:0,output:1});
 await draw();await flush();
 assert.notEqual(root.querySelector('.design-heading [data-fold]').designFold,firstUsageButton,'the heading was not rebuilt, so this does not exercise focus restoration');
 assert.equal(folded(root.querySelector('.design-heading [data-fold]')),false,'a redraw closed the usage fold the person opened');
 assert.equal(document.activeElement,root.querySelector('.design-heading [data-fold]').designFold,'a redraw lost focus to a replaced usage trigger');
 Object.assign(detail.chat,usage);
 globalThis.window.innerWidth=390;await draw();await flush();
 trigger('turn:1').onclick();
 const firstTurnButton=trigger('turn:1');
 firstTurnButton.focus();
 onlyStandardParents(firstTurnButton);
 detail.turns[0].answer='안녕, 다시';
 await draw();await flush();
 assert.notEqual(trigger('turn:1'),firstTurnButton,'the turn was not rebuilt, so this does not exercise focus restoration');
 assert.equal(folded(root.querySelector('[data-fold="turn:1"]')),false,'a redraw closed the turn fold the person opened');
 assert.equal(document.activeElement,trigger('turn:1'),'a redraw lost focus to a replaced turn trigger');
 detail.turns=[{id:1,text:'hello',answer:'',delivery:'running',run_id:'r1',created_at:'2026-10-17T00:00:00Z'}];
 await draw();await flush();
 const stop=document.getElementById('design-stop'),send=document.getElementById('design-send');
 assert.equal(input.value,'쓰던 글');assert.equal(stop.hidden,true);assert.equal(send.hidden,false);
 input.value='';input.oninput();
 assert.equal(stop.hidden,false,'a running turn with empty input offered no stop');assert.equal(send.hidden,true);
 const marks=calls.length;stop.click();await flush();
 assert.deepEqual(calls.slice(marks).map(c=>[c.path,c.body]),[['/design/stop',{chat:7,turn:1}]],'the fold changed the stop target');
 detail.turns=[];await draw();await flush();
 assert.equal(trigger('turn:1'),undefined);
 assert.equal(root.querySelector('[data-fold="turn:1"]'),null);
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done',answered_model:'gpt-6.1-sol',context_used:42800,context_window:1000000,created_at:'2026-10-17T00:00:00Z',answered_at:'2026-10-17T00:00:10Z'}];
 Object.assign(detail.chat,{uncached:1200000,cached:0,output:0});
 globalThis.window.innerWidth=1024;
 await draw();await flush();
 for(const node of folds())assert.equal(folded(node),node.dataset.fold==='turn:1','wide turn metadata stays collapsed, other blocks remain visible');
 assert.deepEqual(folds().filter(n=>n.designFold).map(n=>n.dataset.fold),['turn:1'],'the answer time remains a trigger at wide widths');
 const wideAnswer=root.querySelector('[data-message="1:answer"]');
 const wideMeta=wideAnswer.querySelector('.design-bubble-meta');
 assert.match(wideMeta.querySelector('time').textContent,/^\d\d:\d\d$/);
 assert.equal(wideMeta.querySelector('[data-fold-content]').hidden,true);
 trigger('turn:1').click();
 assert.match(wideMeta.querySelector('[data-fold-content]').textContent,/^gpt-6\.1-sol · 소요 0분 10초 · 입력 0 \(캐시 0\) · 출력 0$/,'the expanded metadata contains model, duration and tokens');
 assert.equal(root.querySelector('.design-chat-stats').textContent,'누적 사용량 · 입력 1.2M (캐시 0) · 출력 0');
 globalThis.window.innerWidth=390;detail.drafts=[];await draw();await flush();
 const noGoalMenu=document.getElementById('design-chat-menu');noGoalMenu.showPopover();
 assert.equal(document.activeElement,noGoalMenu.querySelector('[data-chat-action="scope"]'),'without a registered Goal the first menu item is settings');
 noGoalMenu.hidePopover();globalThis.window.innerWidth=1024;detail.drafts=drafts;
 detail.chat.usage=undefined;detail.chat.uncached=undefined;detail.chat.cached=undefined;detail.chat.output=undefined;detail.chat.title='한 대화';
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done'}];
});

test('bubbles keep time, metadata, work and decision selection through updates',async()=>{
 root.replaceChildren();window.innerWidth=1440;
 const previousMedia=window.matchMedia,queries=new Map();
 window.matchMedia=query=>{if(!queries.has(query))queries.set(query,{matches:false,addEventListener(_type,fn){this.change=fn;}});return queries.get(query);};
 const room={chat:{id:7,title:'말풍선',pending_choice:70},drafts:[],turns:[
  {id:70,text:'내 글',answer:'저장 답',delivery:'done',run_id:700,answered_model:'measured-model',uncached:4,cached:2,output:3,created_at:'2026-10-17T00:00:00Z',answered_at:'2026-10-17T00:01:02Z',attachments:[{id:1,name:'note.txt',mime:'text/plain',size:4}],asks:[{run:700,status:'pending',request:{kind:'run',seq:1,argv:['echo','승인 대상','숨길 인자'],reason:'승인 이유'}}],decision:{questions:[{title:'질문',options:[{id:'a',label:'하나'}]}]}},
  {id:71,text:'진행 글',delivery:'running',run_id:701,created_at:'2026-10-17T00:02:00Z'},
  {id:72,text:'오류 질문',error:'오류',delivery:'done',answered_at:'2026-10-17T00:03:00Z'},
  {id:73,text:'시작 대기',delivery:'ready',created_at:'2026-10-17T00:04:00Z'}
 ]};
 const writes=[],logReads=[],approvalFailures=[];let controller,decisionReply=null;
 const render=()=>controller.draw(root,7,'running',()=>true);
 controller=D.create(async path=>path==='/api/design'?{chats:[room.chat]}:path==='/api/settings'?config:path.startsWith('/api/log/')?(logReads.push(path),[]):structuredClone(room),async(path,body)=>{
  writes.push({path,body:structuredClone(body)});
  if(path==='/design/decide'){if(decisionReply)await decisionReply;room.turns[0].asks[0].status=body.decision;}
  if(path==='/design/choice/answer'){
   room.chat.pending_choice=0;
   room.turns.push({id:74,kind:'answer',source_turn_id:body.source_turn_id,text:'질문: '+body.answers[0].option_id,created_at:'2026-10-17T00:05:00Z',delivery:'ready'});
  }
  if(path==='/design/choice/close'){
   room.chat.pending_choice=0;
   room.turns.find(turn=>turn.id===body.source_turn_id).choice_closed_at='2026-10-17T00:06:00Z';
  }
  return {status:200};
 },async()=>{},error=>approvalFailures.push(error.message),render,()=>{});
 const answer=id=>root.querySelector(`[data-message="${id}:answer"]`),meta=()=>answer(70).querySelector('.design-bubble-meta'),button=()=>meta().querySelector('.design-fold');
 const width=async value=>{window.innerWidth=value;for(const [query,entry] of queries){const next=value<(query.includes('689')?689:1000);if(entry.matches!==next){entry.matches=next;entry.change?.();}}await flush();};
 // The DOM double dispatches listeners; the unprevented native button default activates Enter and Space.
 const activate=key=>{const event={type:'keydown',key,bubbles:true,preventDefault(){this.defaultPrevented=true;}};button().dispatchEvent(event);if(!event.defaultPrevented)button().click();};
 try {
  await render();await flush();
  const mine=root.querySelector('[data-message="70:user"]').querySelector('.design-bubble');
  assert.ok(mine.classList.contains('mine'));assert.equal(mine.querySelector('.design-message').textContent,'내 글');
  assert.equal(mine.querySelector('time').getAttribute('datetime'),room.turns[0].created_at);assert.equal(mine.querySelector('.design-file').getAttribute('href'),'/api/design/attachment/1');
  const bubble=answer(70).querySelector('.design-bubble'),work=answer(70).querySelector('[data-progress]');
  assert.ok(bubble.classList.contains('theirs'));assert.match(bubble.textContent,/저장 답/);
  assert.equal(button().querySelector('time').getAttribute('datetime'),room.turns[0].answered_at);
  assert.equal(button().getAttribute('aria-expanded'),'false');assert.equal(meta().querySelector('[data-fold-content]').hidden,true);
  assert.ok(work.nextElementSibling===answer(70).querySelector('.assistant-ask'),'the approval card must follow the work line');
  assert.ok(work.nextElementSibling.nextElementSibling===bubble,'the answer bubble must follow approval history');assert.equal(work.classList.contains('design-turn-card'),false,'the work line must not be a bordered card');assert.deepEqual(logReads,['/api/log/theora-designer/designer?run=701&after=0'],'only the running turn read its log on entry');
  assert.equal(bubble.nextElementSibling.dataset.choice,'70');
  const head=work.querySelector('.design-progress-head'),arrow=head.querySelector('.design-progress-arrow');
  assert.equal(head.children.filter(n=>n.tagName!=='#text').at(-1),arrow);assert.ok(arrow.classList.contains('folded'));
  head.click();assert.equal(head.getAttribute('aria-expanded'),'true');assert.equal(arrow.classList.contains('folded'),false);assert.equal(work.querySelector('.design-progress-log').hidden,false);
  head.click();assert.equal(head.getAttribute('aria-expanded'),'false');
  assert.equal(answer(71).querySelector('.design-bubble'),null);
  const work71=answer(71).querySelector('[data-progress]');assert.ok(work71);
  const initialStatus=answer(71).querySelector('.design-stream');assert.ok(initialStatus);
  assert.ok(work71.nextElementSibling===initialStatus,'the initial stream status follows the work line');
  const waiting=answer(73).querySelector('.design-answer-column');
  assert.deepEqual(waiting.children.filter(n=>n.tagName!=='#text').map(n=>n.getAttribute('data-progress')),['73'],'before a run starts the answer column holds only its work line');
  assert.match(answer(72).querySelector('.design-bubble').textContent,/오류/);
  button().click();assert.equal(button().getAttribute('aria-expanded'),'true');
  assert.equal(meta().querySelector('[data-fold-content]').hidden,false);assert.equal(meta().querySelector('[data-fold-content]').textContent,'measured-model · 소요 1분 2초 · 입력 6 (캐시 2) · 출력 3');
  activate('Enter');assert.equal(button().getAttribute('aria-expanded'),'false');activate(' ');assert.equal(button().getAttribute('aria-expanded'),'true');
  const oldButton=button();oldButton.focus();room.turns[0].answer+=' 갱신';await render();await flush();
  assert.notEqual(button(),oldButton);assert.equal(document.activeElement,button());assert.equal(button().getAttribute('aria-expanded'),'true');
  await width(390);assert.equal(document.activeElement,button());assert.equal(button().getAttribute('aria-expanded'),'true');
  activate('Enter');assert.equal(button().getAttribute('aria-expanded'),'false');assert.equal(meta().querySelector('[data-fold-content]').hidden,true);
  activate(' ');assert.equal(button().getAttribute('aria-expanded'),'true');await width(1440);assert.equal(document.activeElement,button());assert.equal(button().getAttribute('aria-expanded'),'true');
  const source=EventSource.all.at(-1),push=(seq,events)=>source.emit('update',seq,{turn:71,run:701,events});
  push(1,[{seq:1,request:1,attempt:1,kind:'reply',item:0,op:'begin',text:'답 후보'}]);
  const candidate=answer(71).querySelector('.design-stream-text'),liveBubble=candidate.closest('.design-bubble');
  assert.ok(liveBubble);assert.equal(answer(71).querySelector('[data-progress]').nextElementSibling,liveBubble,'the live reply candidate must follow the work line');
  push(2,[{seq:2,request:1,attempt:1,kind:'reply',item:0,op:'append',text:' 이어짐'}]);assert.equal(candidate.textContent,'답 후보 이어짐');
  assert.equal(work71.nextElementSibling,liveBubble,'an incremental update must keep the candidate after the work line');
  room.turns[1].text+=' 갱신';await render();await flush();
  assert.equal(answer(71).querySelector('.design-stream-text'),candidate);assert.equal(answer(71).querySelector('[data-progress]').nextElementSibling,candidate.closest('.design-bubble'),'a redraw must keep the candidate after the work line');
  push(3,[{seq:3,request:1,attempt:1,kind:'reply',item:0,op:'reset'}]);assert.equal(answer(71).querySelector('.design-bubble'),null);
  const status=answer(71).querySelector('.design-stream');assert.ok(status);
  assert.equal(answer(71).querySelector('[data-progress]').nextElementSibling,status,'the stream status sits outside and after the work line');
  assert.equal(answer(71).querySelector('[data-progress]').contains(status),false);
  source.emit('snapshot',4,{turn:71,run:701,items:[{request:2,attempt:1,kind:'reply',item:0,op:'end',text:'다시 받은 후보'}]});
  assert.equal(answer(71).querySelector('.design-bubble').querySelector('.design-stream-text').textContent,'다시 받은 후보');
  source.emit('snapshot',5,{turn:71,run:701,items:[]});assert.equal(answer(71).querySelector('.design-bubble'),null);
  const card=answer(70).querySelector('[data-choice]'),radio=card.querySelector('[data-choice-option]');
  radio.onchange();
  const note=card.querySelector('[data-choice-note]'),noteText='  초안에 반영해 주세요\n다음 줄  ';
  note.value=noteText;note.dispatchEvent({type:'input'});note.setSelectionRange(2,5,'backward');note.focus();
  const chain=[];for(let n=note;n&&n!==root;n=n.parentElement)chain.push(n);
  const remove=proto.remove;
  proto.remove=function(){assert.equal(this.contains(note),false,'redraw disconnected the focused decision note');return remove.call(this);};
  try {room.turns[0].answer+=' 새 본문';await render();await flush();} finally {proto.remove=remove;}
  assert.ok(answer(70).querySelector('[data-choice]')===card,'redraw replaced the open decision card');assert.ok(card.querySelector('[data-choice-option]')===radio,'redraw replaced its radio');
  for(const node of chain)assert.ok(node.isConnected);assert.equal(document.activeElement,note);assert.equal(radio.checked,true);
  assert.equal(card.querySelector('[data-choice-note]'),note);assert.equal(note.value,noteText);
  assert.deepEqual([note.selectionStart,note.selectionEnd,note.selectionDirection],[2,5,'backward']);
  assert.match(answer(70).querySelector('.design-bubble').textContent,/새 본문/);assert.deepEqual(writes,[]);
  const approval=answer(70).querySelector('.assistant-ask'),actions=approval.querySelectorAll('[data-assistant-decision]');
  let rejectDecision;decisionReply=new Promise((_,reject)=>rejectDecision=reject);
  actions[0].click();await flush();assert.ok(actions.every(button=>button.disabled),'approval and denial lock while awaiting HTTP');assert.equal(approval.querySelector('.source-copy').disabled,true,'native source-copy remains in the card lock');
  for(const action of actions){action.click();action.click();}await flush();
  assert.deepEqual(writes,[{path:'/design/decide',body:{run:700,seq:1,decision:'allow'}}],'locked actions cannot post again');
  rejectDecision(Error('approval request unavailable'));await flush();
  assert.equal(approval.querySelector('.error-text').textContent,'approval request unavailable');assert.ok(actions.every(button=>!button.disabled),'request failure unlocks both actions');assert.deepEqual(approvalFailures,['approval request unavailable']);assert.equal(approval.querySelector('.source-copy').disabled,false,'failure also unlocks native source-copy');
  decisionReply=null;actions[0].click();await flush();
  assert.deepEqual(writes,Array.from({length:2},()=>({path:'/design/decide',body:{run:700,seq:1,decision:'allow'}})));
  assert.equal(answer(70).querySelector('.assistant-ask'),null);assert.equal(answer(70).querySelector('[data-ask-result]').textContent,'명령 · echo 승인 대상 · 이번 승인');
  assert.equal(answer(70).querySelector('[data-ask-result] [data-user]').textContent,'echo 승인 대상');
  assert.equal(answer(70).querySelector('[data-choice]'),card);assert.equal(card.querySelector('[data-choice-option]'),radio);assert.equal(radio.checked,true);
  card.querySelector('[data-choice-advance]').click();await flush();
  assert.equal(writes.length,3);assert.equal(writes[2].path,'/design/choice/answer');
  assert.equal(writes[2].body.chat,7);assert.equal(writes[2].body.source_turn_id,70);assert.ok(writes[2].body.request_id);
  assert.deepEqual(writes[2].body.answers,[{option_id:'a',text:noteText}]);
  const completed=answer(70).querySelector('[data-choice]');
  assert.equal(completed.querySelectorAll('input,textarea').length,0);assert.equal(completed.querySelector('.design-choice-answer').textContent,'✓ 질문: a');
  assert.equal(completed.querySelector('[data-delivery="74"] [role=img]').getAttribute('aria-label'),'반영 중');
  room.turns.push({id:75,text:'닫을 질문',answer:'다음 선택',delivery:'done',decision:{questions:[{title:'다음 질문',options:[{id:'a',label:'하나'}]}]}});room.chat.pending_choice=75;
  await render();await flush();
  const closing=answer(75).querySelector('[data-choice]');closing.querySelector('[data-choice-option]').onchange();
  const closingRadio=closing.querySelector('[data-choice-option]');room.turns.find(turn=>turn.id===74).delivery='done';
  await render();await flush();assert.equal(answer(75).querySelector('[data-choice-option]'),closingRadio);
  closing.querySelector('[data-choice-close]').click();await flush();
  assert.deepEqual(writes[3],{path:'/design/choice/close',body:{chat:7,source_turn_id:75}});assert.equal(writes.length,4);
  const closed=answer(75).querySelector('[data-choice]');
  assert.equal(closed.querySelectorAll('input,textarea').length,0);assert.equal(closed.querySelector('.design-choice-reply').textContent,'닫음');
  assert.equal(document.getElementById('design-text').disabled,false);assert.equal(document.activeElement,document.getElementById('design-text'));assert.deepEqual(approvalFailures,['approval request unavailable']);
 } finally {window.matchMedia=previousMedia;window.innerWidth=1024;root.replaceChildren();}
});

test('model popover keeps its search and delegates pointer and keyboard selections',async()=>{
 V.setProviderSource(()=>[{id:'codex',name:'Codex',connected:true}]);
 config.models.codex=[{id:'gpt-6.1-sol',reasoning_efforts:['low','medium','high'],service_tiers:[{id:'priority',name:'Fast'}]},{id:'sol-mini'},...Array.from({length:12},(_,i)=>({id:'extra-'+i}))];
 detail.chat.model={...config.roles.reviewer[0],effort:'low'};
 Object.assign(detail.chat,{context_model:'codex/gpt-6.1-sol',context_used:75000,context_window:100000,context_turn:1});
 reply={status:200};window.innerWidth=1024;await draw();await flush();
 const button=document.getElementById('design-model'),menu=document.getElementById('design-model-menu'),side=document.getElementById('design-model-side');
 const name=document.getElementById('design-model-name'),search=document.getElementById('design-model-search'),list=document.getElementById('design-model-list'),range=document.getElementById('design-reasoning');
 const input=document.getElementById('design-text');input.value='작성 중';input.selectionStart=1;input.selectionEnd=3;
 const open=node=>node.matches(':popover-open'),key=(node,value)=>{let prevented=false,stopped=false;node.onkeydown({key:value,isComposing:false,target:node,preventDefault(){prevented=true;},stopPropagation(){stopped=true;}});return {prevented,stopped};};
 const press=target=>{
  target.dispatchEvent({type:'pointerdown',bubbles:true});target.focus({preventScroll:true});target.dispatchEvent({type:'pointerup',bubbles:true});
  for(const surface of [side,menu])if(open(surface)&&surface.getAttribute('popover')!=='manual'&&!surface.contains(target)&&!surface.invoker?.contains(target))surface.hidePopover();
  target.click();
 };
 const before=calls.length;button.click();assert.ok(open(menu));assert.equal(open(side),false);assert.equal(document.activeElement,range);
 const context=menu.querySelector('.design-menu-context');
 assert.equal(context.querySelector('.context-value').textContent,'75.0k / 100.0k');assert.equal(context.querySelector('.context-percent').textContent,'75%');assert.equal(context.querySelector('.context-note').textContent,'마지막 완료 요청 · 턴 1 · codex/gpt-6.1-sol');
 assert.equal(menu.invoker,button);name.click();assert.ok(open(menu));assert.ok(open(side));assert.equal(side.invoker,name);assert.equal(document.activeElement,search);assert.equal(calls.length,before);
 const countShown=n=>{assert.equal(document.getElementById('design-model-count').textContent,`${n}개`);assert.equal(list.querySelectorAll('[role=option]').length,n);};
 countShown(14);assert.equal(search.getAttribute('placeholder'),'모델 검색');
 search.value='not-a-model';search.oninput();countShown(0);assert.match(list.textContent,/일치하는 모델 없음/);key(search,'Enter');assert.equal(calls.length,before);
 search.value='sol';search.oninput();countShown(2);key(search,'End');assert.equal(document.getElementById(search.getAttribute('aria-activedescendant')).dataset.value,'codex:sol-mini');
 key(search,'Home');assert.equal(document.getElementById(search.getAttribute('aria-activedescendant')).dataset.value,'codex:gpt-6.1-sol');key(search,'ArrowDown');assert.equal(document.getElementById(search.getAttribute('aria-activedescendant')).dataset.value,'codex:sol-mini');key(search,'ArrowUp');assert.equal(document.getElementById(search.getAttribute('aria-activedescendant')).dataset.value,'codex:gpt-6.1-sol');
 assert.deepEqual(key(search,'Escape'),{prevented:true,stopped:true});assert.ok(open(menu));assert.equal(open(side),false);assert.equal(document.activeElement,name);
 key(search,'Enter');list.querySelector('.menu-label').click();await flush();assert.equal(calls.length,before,'closed list accepted selection');
 name.click();assert.equal(search.value,'');search.value='sol-mini';search.oninput();key(search,'Enter');await flush();
 assert.equal(calls.length,before+1);assert.equal(calls.at(-1).body.model.model,'sol-mini');assert.equal(open(menu),false);assert.equal(open(side),false);assert.equal(document.activeElement,button);
 button.click();name.click();search.value='gpt-6.1-sol';search.oninput();list.querySelector('.menu-label').click();await flush();
 assert.equal(calls.length,before+2);assert.equal(calls.at(-1).body.model.model,'gpt-6.1-sol');assert.equal(open(menu),false);assert.equal(open(side),false);assert.equal(document.activeElement,button);
 button.click();name.click();search.value='extra';search.oninput();key(search,'End');const active=search.getAttribute('aria-activedescendant');list.scrollTop=42;press(range);
 let finish;reply=new Promise(resolve=>finish=resolve);const effortBefore=calls.length;range.value='2';range.dispatchEvent({type:'input'});await flush();
 assert.equal(calls.length,effortBefore+1);assert.equal(calls.at(-1).body.model.effort,'high');countShown(12);
 const keep=(focused=range)=>{assert.ok(open(menu));assert.ok(open(side));assert.equal(search.value,'extra');assert.equal(search.getAttribute('aria-activedescendant'),active);assert.equal(list.scrollTop,42);assert.equal(document.activeElement,focused);};
 keep();detail.chat.model={...calls.at(-1).body.model};reply={status:200,model:detail.chat.model};finish(reply);await flush();keep();
 config.models.codex.push({id:'extra-z'});detail.turns[0].answer+=' 갱신';await draw();await flush();keep();countShown(13);
 const fast=document.getElementById('design-fast'),fastBefore=calls.length;press(fast);await flush();keep(fast);
 assert.equal(calls.length,fastBefore+1);assert.equal(calls.at(-1).body.model.service_tier,'priority');
 assert.equal(input.value,'작성 중');assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);
 menu.hidePopover();await flush();assert.equal(open(side),false);
 // Native toggle delivery can lag a close and quick reopen; actual open state wins.
 side.showPopover=function(options){this.invoker=options?.source;this.open=true;queueMicrotask(()=>this.ontoggle?.({newState:this.open?'open':'closed'}));};
 side.hidePopover=function(){this.open=false;queueMicrotask(()=>this.ontoggle?.({newState:this.open?'open':'closed'}));};
 button.click();name.click();search.value='sol';search.oninput();key(search,'Escape');name.click();await flush();
 assert.ok(open(menu));assert.ok(open(side));assert.equal(search.value,'');assert.equal(document.activeElement,search);
 menu.hidePopover=function(){this.onbeforetoggle?.({newState:'closed'});this.open=false;queueMicrotask(()=>this.ontoggle?.({newState:'closed'}));};
 menu.hidePopover();button.click();name.click();await flush();assert.ok(open(menu));assert.ok(open(side));assert.equal(document.activeElement,search);
 const count=calls.length;press(input);await flush();assert.equal(open(menu),false);assert.equal(open(side),false);assert.equal(calls.length,count);
 assert.equal(input.value,'작성 중');assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);
 for(const id of [8,0,7]){
  const previous=document.getElementById('design-model-menu');await api.draw(root,id,'stopped',()=>true);await flush();
  const next=document.getElementById('design-model-menu');assert.notEqual(next,previous);document.getElementById('design-model').click();
  assert.ok(next.hasAttribute('data-reserve'),'a replacement composer must reserve the sibling surface on first open');
  document.getElementById('design-model-name').click();assert.ok(document.getElementById('design-model-side').matches(':popover-open'));next.hidePopover();
 }
 root.replaceChildren();await draw();await flush();document.getElementById('design-model').click();assert.ok(document.getElementById('design-model-menu').hasAttribute('data-reserve'),'re-entry must initialize the new surface');document.getElementById('design-model-menu').hidePopover();
 config.models.codex=config.models.codex.filter(m=>!m.id.startsWith('extra-'));delete detail.chat.model;
 for(const key of ['context_model','context_used','context_window','context_turn'])delete detail.chat[key];
 });

test('two separate Escape presses stop only an answering conversation',async t=>{
 const nativeSet=setTimeout,nativeClear=clearTimeout,match=proto.matches;
 const timers=new Map();let clock=0,next=0;
 globalThis.setTimeout=(fn,ms)=>{timers.set(++next,{fn,at:clock+ms});return next;};
 globalThis.clearTimeout=id=>timers.delete(id);
 proto.matches=function(selector){
  if(selector===':popover-open')return match.call(this,'[popover]')&&!!this.open;
  if(selector==='dialog:modal')return this.tagName==='dialog'&&!!this.open;
  return match.call(this,selector);
 };
 const advance=ms=>{clock+=ms;for(const [id,timer] of [...timers])if(timer.at<=clock){timers.delete(id);timer.fn();}};
 const setup=async()=>{
  root.replaceChildren();timers.clear();clock=0;
  const room={chat:{id:7,title:'응답 중'},turns:[{id:70,text:'질문',delivery:'running'}],drafts:[]},writes=[];
  let controller,sendGate,sendArrived;
  const holdSend=()=>{let release;sendGate=new Promise(done=>{release=done;});const arrived=new Promise(done=>{sendArrived=done;});return {arrived,release};};
  const render=(id=7)=>controller.draw(root,id,'stopped',()=>true);
  controller=D.create(async path=>path==='/api/design'?{chats:[room.chat]}:path==='/api/settings'?config:structuredClone(room),async(path,body)=>{writes.push({path,body});if(path==='/design/send'&&sendGate){sendArrived();return sendGate;}return {status:200};},async()=>{},error=>assert.fail(error.message),render,()=>{},()=>{});
  await render();await flush();
  const input=()=>document.getElementById('design-text'),note=()=>document.getElementById('design-stop-status');
  const key=(timeStamp,fields={},target=input())=>{
   const event={key:'Escape',timeStamp,repeat:false,defaultPrevented:false,isComposing:false,target,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;},...fields};
   for(let node=target;node;node=node.parentElement){node.onkeydown?.(event);node.fire('keydown',event);if(event.stopped)break;}
  };
  const hint=()=>{assert.equal(note().getAttribute('role'),'status');assert.equal(note().textContent,'한 번 더 누르면 중지');assert.ok(note().checkVisibility());assert.equal(document.getElementById('design-stop').checkVisibility(),true,'the stop hint target must be visible');assert.equal(document.getElementById('design-send').hidden,true);};
  const quiet=()=>{assert.notEqual(note().textContent,'한 번 더 누르면 중지');assert.equal(writes.filter(w=>w.path==='/design/stop').length,0);};
  return {room,writes,render,input,note,key,hint,quiet,holdSend,idle:controller.chatIdle};
 };
 try {
  await t.test('first press at zero and second within one second use the stop button target once',async()=>{
   const s=await setup();s.key(0);s.hint();assert.deepEqual(s.writes,[]);
   await s.render();s.hint();
   s.key(500);await flush();
   assert.deepEqual(s.writes,[{path:'/design/stop',body:{chat:7,turn:70}}]);
   assert.notEqual(s.note().textContent,'한 번 더 누르면 중지');
   s.key(700);s.key(800);await flush();assert.equal(s.writes.length,1);
  });
  await t.test('event timestamps rather than timer delivery decide a slow second press',async()=>{
   const s=await setup();s.key(0);s.key(1500);s.hint();assert.deepEqual(s.writes,[]);
   advance(999);s.hint();advance(1);s.quiet();
  });
  await t.test('auto-repeat does not count and a separate press still stops',async()=>{
   const s=await setup();s.key(0);
   for(const at of [300,600,900]){s.key(at,{repeat:true});s.hint();assert.deepEqual(s.writes,[]);}
   s.key(950);await flush();assert.deepEqual(s.writes,[{path:'/design/stop',body:{chat:7,turn:70}}]);
  });
  await t.test('holding Escape beyond the timeout neither extends nor restarts the hint',async()=>{
   const s=await setup();s.key(0);advance(900);s.key(900,{repeat:true});advance(100);s.quiet();
   for(const at of [1200,1500]){s.key(at,{repeat:true});s.quiet();}
  });
  for(const blocked of ['isComposing','defaultPrevented','editor composition','popover','dialog'])await t.test(blocked+' Escape is not a press',async()=>{
   const s=await setup();let close=()=>{};
   if(blocked==='editor composition'){s.input().fire('compositionstart');close=()=>s.input().fire('compositionend');}
   if(blocked==='popover'){const menu=document.getElementById('design-chat-menu');menu.showPopover();close=()=>menu.hidePopover();}
   if(blocked==='dialog'){
    document.getElementById('design-chat-menu').showPopover();root.querySelector('[data-chat-action="scope"]').onclick();
    assert.equal(root.querySelector('dialog').matches('dialog:modal'),true);
    assert.equal(root.querySelector('dialog').matches(':popover-open'),false);
    assert.equal(document.querySelector(':popover-open'),null,'only the modal dialog is open');
    close=()=>root.querySelector('dialog').close();
   }
   const fields=['isComposing','defaultPrevented'].includes(blocked)?{[blocked]:true}:{};
   s.key(0,fields);s.key(500,fields);s.quiet();close();
   s.key(950);s.hint();assert.deepEqual(s.writes,[],'ignored Escape armed a later stop');
  });
  await t.test('an inner menu consumes its closing Escape before the conversation',async()=>{
   const s=await setup(),menu=document.getElementById('design-chat-menu');menu.showPopover();
   s.key(0,{},menu.querySelector('button'));assert.equal(menu.open,false);s.quiet();
   s.key(500);s.hint();assert.deepEqual(s.writes,[]);
  });
  for(const state of ['done','queued','stopping'])await t.test(state+' does not offer a stop hint',async()=>{
   const s=await setup();
   if(state==='stopping')s.room.chat.stopping=true;
   else {s.room.turns[0].delivery=state;if(state==='done')s.room.turns[0].answer='완료';}
   await s.render();s.key(0);s.key(500);s.quiet();
  });
  for(const draft of ['text','attachment','queue edit'])await t.test(draft+' keeps a visible stop hint without losing the draft',async()=>{
   const s=await setup();
   if(draft==='queue edit'){
    s.room.turns.push({id:71,text:'수정할 대기 글',delivery:'queued',edit_version:1});await s.render();
    await root.querySelector('[data-queue-action="edit"]').onclick();
   }else if(draft==='attachment'){
    const file=new Blob(['첨부 내용'],{type:'text/plain'});file.name='hint.txt';
    document.getElementById('design-file-input').onchange({target:{files:[file],value:''}});await s.idle();
   }else {s.input().value='작성 중인 글';s.input().dispatchEvent({type:'input'});}
   const value=s.input().value,files=document.getElementById('design-files').textContent;
   const kept=()=>{assert.equal(s.input().value,value);assert.equal(document.getElementById('design-files').textContent,files);if(draft==='queue edit')assert.equal(document.getElementById('design-edit-cancel').hidden,false);};
   assert.equal(document.getElementById('design-send').checkVisibility(),true);assert.equal(document.getElementById('design-stop').hidden,true);
   if(draft==='text')document.getElementById('design-send').focus();
   s.key(0,{},draft==='text'?document.activeElement:s.input());s.hint();kept();
   if(draft==='text')assert.equal(document.activeElement,document.getElementById('design-stop'));
   await s.render();s.hint();kept();
   s.key(500,{repeat:true});s.hint();advance(1000);s.quiet();kept();
   assert.equal(document.getElementById('design-send').checkVisibility(),true);assert.equal(document.getElementById('design-stop').hidden,true);
   if(draft==='text')assert.equal(document.activeElement,document.getElementById('design-send'));
   s.key(1100);s.hint();s.key(1500);await flush();kept();
   assert.deepEqual(s.writes,[{path:'/design/stop',body:{chat:7,turn:70}}]);
   if(draft==='queue edit')document.getElementById('design-edit-cancel').click();
   s.input().value='';s.input().dispatchEvent({type:'input'});
   for(const button of document.getElementById('design-files').querySelectorAll('[data-remove-file]'))button.click();
   await s.idle();
  });
  await t.test('a pending send does not count Escape',async()=>{
   const s=await setup(),held=s.holdSend();s.input().value='추가 질문';
   s.key(0);s.hint();const sending=document.getElementById('design-send').onclick();await held.arrived;
   s.key(100);s.key(500);s.quiet();
   held.release({status:400,error:'입력 거절'});await sending;
   s.key(700);s.hint();assert.equal(s.writes.filter(w=>w.path==='/design/stop').length,0);
  });
  await t.test('chat changes and answer completion clear the first press',async()=>{
   const s=await setup();s.key(0);s.hint();
   s.room.chat.id=8;await s.render(8);s.quiet();s.key(500);s.hint();assert.deepEqual(s.writes,[]);
   s.room.turns[0].answer='완료';await s.render(8);s.quiet();
   delete s.room.turns[0].answer;await s.render(8);s.key(900);s.hint();assert.deepEqual(s.writes,[]);
  });
 } finally {globalThis.setTimeout=nativeSet;globalThis.clearTimeout=nativeClear;proto.matches=match;}
});

test('touch send and edit cancel keep focus through a single press and dismiss only after handoff',async t=>{
 const F=await import('./console_dom_fixture.mjs'),previousDocument=globalThis.document;
 const designCode=(await read('design.js')).replace(/^import .*;\r?\n/gm,'').replace('export function create','function create');
 const deferred=()=>{let resolve;const promise=new Promise(done=>resolve=done);return {promise,resolve};};
 const setup=async(touch=true,chat=7)=>{
  globalThis.document=F.document;records.clear();F.apiOverrides.clear();
  F.boot('http://fixture.invalid/tasks');
  Object.assign(F.context,{TextEncoder,TextDecoder,Blob,File,btoa,indexedDB,IDBKeyRange,crypto});
  F.run(`window.innerWidth=${touch?390:1440};window.innerHeight=844;`);
  F.mediaChange('(hover: none), (pointer: coarse)',touch);F.mediaChange('(width < 689px)',touch);F.mediaChange('(width < 1000px)',touch);
  const room={chat:{id:chat,title:'한 번 누름'},turns:[{id:71,text:'수정할 글',delivery:'queued',edit_version:1}],drafts:[]};
  F.apiOverrides.set('/api/design',{chats:[room.chat],projects:F.projects});F.apiOverrides.set('/api/design/7',room);F.apiOverrides.set('/api/settings',config);
  F.run(`Object.assign(design,(()=>{${designCode}\nreturn create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun,toast);})());`);
  await F.move(chat?'/design/7':'/design');await F.run('design.chatIdle()');
  const input=F.$('design-text'),nav=F.$('bottom-tabs'),before=F.writes.length;
  const focus=()=>{input.focus();input.dispatchEvent({type:'focusin',bubbles:true});assert.equal(F.document.activeElement,input);};
  const type=text=>{input.value=text;input.dispatchEvent({type:'input'});};
  const pointer=button=>{
   const event={type:'pointerdown',bubbles:true,cancelable:true,defaultPrevented:false,preventDefault(){this.defaultPrevented=true;}};
   button.dispatchEvent(event);if(!event.defaultPrevented)input.blur();return event;
  };
  // Observe the promise from the real click handler without bypassing click dispatch.
  const click=button=>{let work;const handler=button.onclick;button.onclick=event=>{work=handler(event);};button.click();return work;};
  const press=id=>{
   const button=F.$(id),event=pointer(button);
   assert.equal(event.defaultPrevented,true,'touch press did not prevent native focus loss');
   assert.equal(F.document.activeElement,input,'press blurred the input before click');
   assert.equal(nav.parentElement.id,'toolbar-menu','press moved the phone nav before click');
   button.dispatchEvent({type:'pointerup',bubbles:true});return click(button);
  };
  const holdPost=path=>{
   const arrived=deferred(),result=deferred(),base=F.context.fetch;let status=200;
   F.apiOverrides.set(path,result.promise);
   F.context.fetch=async(url,options)=>{const work=base(url,options),match=new URL(url,F.location).pathname===path;if(match)arrived.resolve();const response=await work;return match?{...response,ok:status===200,status}:response;};
   return {arrived:arrived.promise,finish:(body,code=200)=>{status=code;result.resolve(body);}};
  };
  const writes=()=>F.writes.slice(before);
  const edit=async()=>{F.document.querySelector('[data-queue-action="edit"]').click();await F.run('design.chatIdle()');await F.flush();assert.equal(F.$('design-edit-cancel').hidden,false);};
  return {room,input,nav,focus,type,pointer,click,press,holdPost,writes,edit};
 };
 try {
  await t.test('one send preserves the nav during press, waits for durable handoff, then blurs before the response',async()=>{
   const s=await setup();s.type('한 번 보낼 글');s.focus();assert.equal(s.nav.parentElement.id,'toolbar-menu');
   const held=holdWrite(op=>op.kind==='put'&&String(op.key).startsWith('send:')),post=s.holdPost('/design/send');
   let sending;
   try {
    sending=s.press('design-send');await held.reached;
    assert.equal(s.input.value,'한 번 보낼 글');assert.equal(F.document.activeElement,s.input);assert.equal(s.writes().length,0);
    held.release();await post.arrived;
    assert.equal(s.writes().length,1);assert.equal(s.writes()[0].url.pathname,'/design/send');assert.equal(JSON.parse(s.writes()[0].options.body).text,'한 번 보낼 글');
    assert.equal(s.input.value,'');assert.notEqual(F.document.activeElement,s.input);assert.equal(s.nav.parentElement.id,'workspace');
   } finally {held.release();writeGate=null;post.finish({chat:7,turn:80});await sending;}
   assert.equal(s.writes().length,1);
  });
  await t.test('missing project rejects before handoff without losing input focus',async()=>{
   const s=await setup(true,0);s.type('프로젝트 없이 보낼 글');s.focus();
   assert.ok(F.$('design-project'));assert.equal(F.$('design-project').value,'');
   await s.press('design-send');
   assert.equal(s.writes().length,0);assert.equal(F.document.activeElement,s.input);assert.equal(s.nav.parentElement.id,'toolbar-menu');
   assert.equal(s.input.value,'프로젝트 없이 보낼 글');assert.match(F.$('design-error').textContent,/프로젝트를 선택하세요/);
  });
  await t.test('successful edit keeps focus until acceptance and then clears and blurs',async()=>{
   const s=await setup();await s.edit();s.type('편집 전송');s.focus();const post=s.holdPost('/design/queue/edit');
   let sending;
   try {
    sending=s.press('design-send');await post.arrived;
    assert.equal(F.document.activeElement,s.input);assert.equal(s.input.value,'편집 전송');assert.equal(s.nav.parentElement.id,'toolbar-menu');
   } finally {post.finish({chat:7,turn:71});await sending;}
   assert.equal(s.writes().length,1);assert.equal(s.writes()[0].url.pathname,'/design/queue/edit');assert.equal(JSON.parse(s.writes()[0].options.body).text,'편집 전송');
   assert.equal(s.input.value,'');assert.notEqual(F.document.activeElement,s.input);assert.equal(F.$('design-edit-cancel').hidden,true);
  });
  await t.test('one edit cancel keeps the draft and input focus without a request',async()=>{
   const s=await setup();await s.edit();s.type('취소 뒤 남길 글');s.focus();await s.press('design-edit-cancel');
   assert.equal(F.$('design-edit-cancel').hidden,true);assert.equal(F.document.activeElement,s.input);assert.equal(s.nav.parentElement.id,'toolbar-menu');
   assert.equal(s.input.value,'취소 뒤 남길 글');assert.equal(s.writes().length,0);
  });
  await t.test('a server rejection restores text and the existing input focus behavior',async()=>{
   const s=await setup();s.type('서버 거절 글');s.focus();const post=s.holdPost('/design/send');let sending;
   try {sending=s.press('design-send');await post.arrived;assert.notEqual(F.document.activeElement,s.input);}
   finally {post.finish({error:'입력 거절'},400);await sending;}
   assert.equal(s.writes().length,1);assert.equal(s.input.value,'서버 거절 글');assert.equal(F.document.activeElement,s.input);
   assert.match(F.$('design-error').textContent,/입력 거절/);
  });
  await t.test('precise pointer default stays native and sending never forces a focused input to blur',async()=>{
   const s=await setup(false);s.type('PC 전송');s.focus();
   assert.equal(s.pointer(F.$('design-send')).defaultPrevented,false);assert.notEqual(F.document.activeElement,s.input);
   // A keyboard/programmatic click does not move focus: isolate send's explicit blur from pointer default.
   s.focus();const post=s.holdPost('/design/send');let sending;
   try {sending=s.click(F.$('design-send'));await post.arrived;assert.equal(s.input.value,'');assert.equal(F.document.activeElement,s.input);}
   finally {post.finish({chat:7,turn:80});await sending;}
   assert.equal(s.writes().length,1);assert.equal(F.document.activeElement,s.input);
  });
  await t.test('touch controls without input focus do not cancel native pointer default',async()=>{
   const s=await setup();await s.edit();s.input.blur();
   for(const id of ['design-send','design-edit-cancel'])assert.equal(s.pointer(F.$(id)).defaultPrevented,false);
   assert.equal(s.writes().length,0);
  });
 } finally {globalThis.document=previousDocument;records.clear();F.apiOverrides.clear();F.boot('http://fixture.invalid/tasks');await F.flush();}
});

test('shell viewport listeners keep an open chat model search and failed scope form',async()=>{
 const F=await import('./console_dom_fixture.mjs'),previousDocument=globalThis.document;
 globalThis.document=F.document;records.clear();
 Object.assign(F.context,{TextEncoder,TextDecoder,Blob,File,btoa,indexedDB,IDBKeyRange});
 const p=F.Element.prototype,dispatch=p.dispatchEvent;
 p.toggleAttribute=function(name,on){on??=!this.hasAttribute(name);on?this.setAttribute(name,''):this.removeAttribute(name);};
 p.removeEventListener=function(type,fn){this.handlers[type]=(this.handlers[type]||[]).filter(f=>f!==fn);};
 Object.defineProperty(p,'disabled',{configurable:true,get(){return this.hasAttribute('disabled');},set(on){this.toggleAttribute('disabled',on);}});
 const room=structuredClone(detail);
 Object.assign(room.chat,{title:'머리 메뉴에서 읽는 전체 대화 제목',uncached:10,cached:2,output:3,context_model:'codex/gpt-6.1-sol',context_used:75000,context_window:100000,context_turn:1});
 room.drafts=[{id:'registered',title:'등록 초안',goal_id:'g'}];
 F.apiOverrides.set('/api/design',{chats:[room.chat]});F.apiOverrides.set('/api/design/7',room);F.apiOverrides.set('/api/settings',config);
 F.mediaChange('(hover: none), (pointer: coarse)',false);F.mediaChange('(width < 689px)',true);F.mediaChange('(width < 1000px)',true);
 F.run(`
  ResizeObserver.prototype.disconnect=function(){};MutationObserver.prototype.disconnect=function(){};
  window.innerHeight=844;window.innerWidth=390;
  state.snapshot.providers=[{id:'codex',name:'Codex',connected:true}];
  const chatBaseFetch=fetch;let chatScopeFails=true;
  fetch=async(path,options)=>{
   const result=await chatBaseFetch(path,options);
   if(new URL(path,location.href).pathname==='/design/scope'&&chatScopeFails)return {...result,ok:false,status:400,text:async()=>JSON.stringify({error:'invalid folder'})};
   return result;
  };
 `);
 const designCode=(await read('design.js')).replace(/^import .*;\r?\n/gm,'').replace('export function create','function create');
 F.run(`Object.assign(design,(()=>{${designCode}\nreturn create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun,toast);})());`);
 try {
  await F.move('/design/7');
  const $=F.$;
  const button=$('design-model'),menu=$('design-model-menu'),search=$('design-model-search'),input=$('design-text');
  const key=value=>search.onkeydown({key:value,isComposing:false,preventDefault(){},stopPropagation(){}});
  let nearTop=false;
  button.getBoundingClientRect=()=>{const top=F.viewport.offsetTop+(nearTop?20:F.viewport.height/2);return {left:160,right:280,top,bottom:top+28,width:120,height:28};};
  menu.getBoundingClientRect=()=>{const top=parseFloat(menu.style.top)||0;return {left:0,right:300,top,bottom:top+100,width:300,height:100};};
  const above=()=>assert.ok(menu.getBoundingClientRect().bottom<=button.getBoundingClientRect().top,'model choices did not prefer the available space above the button');
  button.click();assert.equal(menu.matches(':popover-open'),true);above();
  key('Escape');nearTop=true;button.click();
  assert.ok(menu.getBoundingClientRect().top>=button.getBoundingClientRect().bottom,'model choices did not switch below when there was no room above');
  key('Escape');nearTop=false;button.click();above();
  search.value='sol';search.selectionStart=1;search.selectionEnd=3;search.oninput();key('End');
  const active=search.getAttribute('aria-activedescendant');
  assert.equal($(active).dataset.value,'codex:sol-mini');assert.equal(F.document.activeElement,search);
  const raw='  작성 중\n ';
  input.value=raw;input.dispatchEvent({type:'input'});input.selectionStart=1;input.selectionEnd=4;input.selectionDirection='backward';
  const fileInput=$('design-file-input');fileInput.onchange({target:{files:[new File(['viewport bytes'],'viewport.txt',{type:'text/plain'})],value:''}});await F.run('design.chatIdle()');
  const before=F.writes.length,reads=F.requests.length;
  const composerKept=()=>{assert.equal($('design-text'),input);assert.equal($('design-file-input'),fileInput);assert.equal(input.value,raw);assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,4);assert.equal(input.selectionDirection,'backward');assert.match($('design-files').textContent,/viewport\.txt/);};
  for(const event of ['resize','scroll']){
   Object.assign(F.viewport,event==='resize'?{height:420}:{offsetTop:60});F.viewportEvent(event);await F.flush();
   assert.equal(F.run('location.pathname'),'/design/7');assert.equal($('design-model-menu'),menu);assert.equal(menu.matches(':popover-open'),true);above();
   assert.equal($('design-model-search'),search);assert.equal(search.value,'sol');assert.equal(search.selectionStart,1);assert.equal(search.selectionEnd,3);
   assert.equal(search.getAttribute('aria-activedescendant'),active);assert.equal(F.document.activeElement,search);composerKept();
   assert.equal(F.writes.length,before);assert.equal(F.requests.length,reads);
  }
  F.run('window.innerWidth=1024');F.mediaChange('(width < 689px)',false);await F.flush();
  const side=$('design-model-side');assert.equal(side.matches(':popover-open'),true);assert.equal(search.value,'sol');assert.equal(search.getAttribute('aria-activedescendant'),active);assert.equal(F.document.activeElement,search);composerKept();
  const modelList=$('design-model-list'),measureMenu=menu.getBoundingClientRect,measureSide=side.getBoundingClientRect;
  // A limit change can clamp scrolling during measurement, before the final placement restores it.
  menu.getBoundingClientRect=function(){const box=measureMenu.call(this);this.scrollTop=0;return box;};
  side.getBoundingClientRect=function(){const box=measureSide.call(this);modelList.scrollTop=0;return box;};
  menu.scrollTop=21;modelList.scrollTop=57;
  for(const event of ['resize','scroll']){
   if(event==='resize')F.run('window.innerHeight=500');
   Object.assign(F.viewport,event==='resize'?{height:360}:{offsetTop:90});F.viewportEvent(event);await F.flush();
   assert.equal($('design-model-menu'),menu);assert.equal(menu.matches(':popover-open'),true);assert.equal(side.matches(':popover-open'),true);
   assert.equal($('design-model-search'),search);assert.equal(search.value,'sol');assert.equal(search.selectionStart,1);assert.equal(search.selectionEnd,3);
   assert.equal(search.getAttribute('aria-activedescendant'),active);assert.equal(F.document.activeElement,search);composerKept();
   assert.equal(menu.scrollTop,21);assert.equal(modelList.scrollTop,57);assert.equal(F.writes.length,before);assert.equal(F.requests.length,reads);
  }
  F.run('window.innerHeight=844');menu.getBoundingClientRect=measureMenu;side.getBoundingClientRect=measureSide;
  F.run('window.innerWidth=390');F.mediaChange('(width < 689px)',true);await F.flush();
  assert.equal(menu.matches(':popover-open'),true);assert.equal(search.value,'sol');assert.equal(search.selectionStart,1);assert.equal(search.selectionEnd,3);assert.equal(search.getAttribute('aria-activedescendant'),active);assert.equal(F.document.activeElement,search);composerKept();
  assert.equal(F.writes.length,before);assert.equal(F.requests.length,reads);
  key('Enter');await F.flush();
  assert.deepEqual(JSON.parse(F.writes.at(-1).options.body),{chat:7,model:{provider:'codex',model:'sol-mini',effort:'high',service_tier:'',context_tokens:0}});
  assert.equal(F.writes.at(-1).url.pathname,'/design/model');assert.equal(menu.matches(':popover-open'),false);assert.equal(F.document.activeElement,button);
  F.run('window.innerWidth=800');F.mediaChange('(width < 689px)',false);await F.flush();
  for(const target of ['design-model-name','design-context-read'])for(const mode of ['width','touch']){
   const name=$('design-model-name'),read=$('design-context-read');
   if(target==='design-model-name'){button.click();assert.equal(F.document.activeElement,name);}
   else {read.focus();assert.match(read.textContent,/75%/);assert.match(button.getAttribute('aria-label'),/75%/);}
   search.value='sol';search.selectionStart=1;search.selectionEnd=3;
   const writes=F.writes.length,requests=F.requests.length;
   if(mode==='width'){F.run('window.innerWidth=390');F.mediaChange('(width < 689px)',true);}
   else F.mediaChange('(hover: none), (pointer: coarse)',true);
   await F.flush();
   assert.equal(F.document.activeElement,target==='design-model-name'?search:button,`${target} lost focus on ${mode} transition`);
   assert.equal(search.value,'sol');assert.equal(search.selectionStart,1);assert.equal(search.selectionEnd,3);
   assert.equal(F.writes.length,writes);assert.equal(F.requests.length,requests);composerKept();
   if(target==='design-model-name'){assert.equal(menu.matches(':popover-open'),true);key('Escape');await F.flush();}
   if(mode==='width'){F.run('window.innerWidth=800');F.mediaChange('(width < 689px)',false);}
   else F.mediaChange('(hover: none), (pointer: coarse)',false);
   await F.flush();
  }
  button.click();$('design-model-name').click();assert.equal(side.matches(':popover-open'),true);
  $('design-reasoning').dispatchEvent({type:'keydown',key:'Escape',bubbles:true,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}});
  assert.equal(menu.matches(':popover-open'),false);assert.equal(side.matches(':popover-open'),false);assert.equal(F.document.activeElement,button);
  button.click();$('design-model-name').click();$('title').click();await F.flush();
  assert.equal(menu.matches(':popover-open'),false);assert.equal(side.matches(':popover-open'),false);assert.equal(F.document.activeElement,button);composerKept();
  button.click();$('design-model-name').click();$('design-list-toggle').click();await F.flush();
  assert.equal(menu.matches(':popover-open'),false);assert.equal(side.matches(':popover-open'),false);assert.notEqual(F.document.activeElement,button);
  $('design-list-back').click();await F.flush();composerKept();
  F.run('window.innerWidth=390');F.mediaChange('(width < 689px)',true);await F.flush();
  F.mediaChange('(hover: none), (pointer: coarse)',true);
  Object.assign(F.viewport,{height:844,offsetTop:0});F.viewportEvent('resize');
  const nativeFocus=input.focus;
  input.focus=function(){const prior=F.document.activeElement;nativeFocus.call(this);if(prior!==this&&F.document.activeElement===this)this.dispatchEvent({type:'focus'});};
  let blurs=0;
  input.blur=function(){assert.equal(menu.matches(':popover-open'),false,'blur must precede panel opening');blurs++;if(F.document.activeElement===this)F.document.activeElement=F.document.body;this.dispatchEvent({type:'focusout',bubbles:true,relatedTarget:F.document.activeElement});};
  // Delayed native toggle must not pull focus back from a textarea press.
  p.dispatchEvent=function(event){
   if(event.type==='toggle'&&this===menu){queueMicrotask(()=>dispatch.call(this,event));return true;}
   return dispatch.call(this,event);
  };
  // The fixture's generic outside-click pass knows placed anchors, not native invoker sources.
  const pressModel=()=>button.onclick({preventDefault(){}});
  const panelHeight=()=>menu.parentElement.style.getPropertyValue('--panel-height');
  const closed=()=>{assert.equal(menu.matches(':popover-open'),false);assert.equal(menu.hasAttribute('data-docked'),false);assert.equal(button.getAttribute('aria-expanded'),'false');};
  pressModel();await F.flush();assert.equal(menu.hasAttribute('data-docked'),true);
  assert.equal(panelHeight(),844*.4+'px','a first panel without a keyboard uses forty percent');
  assert.notEqual(F.document.activeElement,search,'touch opening must not raise the search keyboard');
  pressModel();await F.flush();closed();assert.equal(F.document.activeElement,button);
  input.focus();Object.assign(F.viewport,{height:500});F.viewportEvent('resize');
  pressModel();await F.flush();assert.equal(panelHeight(),844-500+'px');assert.notEqual(F.document.activeElement,input);
  assert.equal(menu.matches(':popover-open'),true);assert.equal(menu.hasAttribute('data-docked'),true);
  pressModel();await F.flush();closed();
  input.focus();Object.assign(F.viewport,{height:480});F.viewportEvent('resize');
  // Pointer focus can leave the textarea before click; measure on pointerdown.
  button.dispatchEvent({type:'pointerdown'});button.focus();pressModel();await F.flush();
  assert.equal(menu.matches(':popover-open'),true);assert.equal(menu.hasAttribute('data-docked'),true);
  assert.equal(panelHeight(),844-480+'px');assert.ok(blurs>0);assert.notEqual(F.document.activeElement,input);assert.notEqual(F.document.activeElement,search);
  const nav=$('bottom-tabs');
  nav.getBoundingClientRect=()=>({height:72,top:772,bottom:844,left:0,right:390,width:390});
  pressModel();await F.flush();closed();
  input.focus();input.dispatchEvent({type:'focusin',bubbles:true});await F.flush();
  assert.equal(nav.parentElement.id,'toolbar-menu','editing focus did not fold the phone nav');
  pressModel();await F.flush();
  assert.equal(menu.matches(':popover-open'),true);assert.equal(menu.hasAttribute('data-docked'),true);
  assert.equal(nav.parentElement.id,'workspace','opening the panel did not restore the phone nav');
  assert.equal(menu.style.getPropertyValue('--dock-offset'),'72px','panel clearance did not follow the restored nav box');
  assert.equal(menu.style.getPropertyValue('bottom'),'','an inline bottom ignored the restored nav');
  search.focus();search.dispatchEvent({type:'focusin',bubbles:true});await F.flush();
  assert.equal(nav.parentElement.id,'toolbar-menu');assert.equal(menu.style.getPropertyValue('--dock-offset'),'0px');
  assert.equal(menu.hasAttribute('data-docked'),true);composerKept();
  search.value='sol';search.selectionStart=1;search.selectionEnd=3;search.oninput();key('End');search.focus();
  const phoneActive=search.getAttribute('aria-activedescendant'),phoneReads=F.requests.length,phoneWrites=F.writes.length;
  for(const event of ['resize','scroll']){
   Object.assign(F.viewport,event==='resize'?{height:844}:{offsetTop:30});F.viewportEvent(event);await F.flush();
   assert.equal(menu.matches(':popover-open'),true);assert.equal(menu.hasAttribute('data-docked'),true);assert.equal(panelHeight(),'364px');
   assert.equal($('design-model-search'),search);assert.equal(search.value,'sol');assert.equal(search.selectionStart,1);assert.equal(search.selectionEnd,3);
   assert.equal(search.getAttribute('aria-activedescendant'),phoneActive);assert.equal(F.document.activeElement,search);composerKept();
   assert.equal(F.requests.length,phoneReads);assert.equal(F.writes.length,phoneWrites);
  }
  input.dispatchEvent({type:'pointerdown'});closed();input.focus();await F.flush();assert.equal(F.document.activeElement,input);composerKept();
  Object.assign(F.viewport,{height:844});F.viewportEvent('resize');
  pressModel();await F.flush();assert.equal(panelHeight(),'364px','without a keyboard the previous measured height is reused');
  input.focus();await F.flush();closed();assert.equal(F.document.activeElement,input);
  pressModel();button.onkeydown({key:'Escape',preventDefault(){},stopPropagation(){}});await F.flush();closed();assert.equal(F.document.activeElement,button);
  pressModel();await F.flush();const chosenWrites=F.writes.length;
  menu.querySelectorAll('[role=option]').find(option=>option.dataset.value==='codex:gpt-6.1-sol').querySelector('.menu-label').click();await F.flush();
  assert.equal(F.writes.length,chosenWrites+1);assert.equal(F.writes.at(-1).url.pathname,'/design/model');
  assert.equal(JSON.parse(F.writes.at(-1).options.body).model.model,'gpt-6.1-sol');closed();assert.equal(F.document.activeElement,button);composerKept();
  const beforePanels=F.writes.length;
  for(const name of ['list','draft']){
   pressModel();await F.flush();assert.equal(menu.hasAttribute('data-docked'),true);
   $('design-'+name+'-toggle').click();await F.flush();closed();
   assert.equal(F.document.activeElement.checkVisibility(),true);assert.notEqual(F.document.activeElement,button);
   $(name==='list'?'design-list-back':'design-draft-toggle').click();await F.flush();composerKept();
  }
  assert.equal(F.writes.length,beforePanels);p.dispatchEvent=dispatch;
  $('design-menu-button').onkeydown({key:'ArrowDown',preventDefault(){}});
  $('design-chat-menu').querySelector('[data-chat-action="scope"]').click();
  const dialog=F.document.querySelector('dialog'),mode=$('chat-mode'),folders=$('chat-folders'),confirm=dialog.querySelector('[data-chat-dialog="dialog-confirm"]');
  mode.value='unrestricted';folders.value='/first\n/second';await confirm.onclick();
  assert.match(dialog.querySelector('.error-text').textContent,/invalid folder/);
  folders.selectionStart=1;folders.selectionEnd=5;folders.focus();
  const failedWrites=F.writes.length,failedReads=F.requests.length;
  for(const event of ['resize','scroll']){
   Object.assign(F.viewport,event==='resize'?{height:360}:{offsetTop:90});F.viewportEvent(event);await F.flush();
   assert.equal(F.document.querySelector('dialog'),dialog);assert.equal(dialog.open,true);assert.equal($('chat-mode'),mode);assert.equal(mode.value,'unrestricted');
   assert.equal($('chat-folders'),folders);assert.equal(folders.value,'/first\n/second');assert.equal(folders.selectionStart,1);assert.equal(folders.selectionEnd,5);
   assert.equal(F.document.activeElement,folders);assert.match(dialog.querySelector('.error-text').textContent,/invalid folder/);composerKept();
   assert.equal(F.run('location.pathname'),'/design/7');assert.equal(F.writes.length,failedWrites);assert.equal(F.requests.length,failedReads);
  }
  F.run('chatScopeFails=false');await confirm.onclick();await F.flush();
  assert.equal(F.writes.at(-1).url.pathname,'/design/scope');assert.deepEqual(JSON.parse(F.writes.at(-1).options.body),{chat:7,mode:'unrestricted',folders:['/first','/second']});
  assert.equal(dialog.open,false);assert.equal(F.document.activeElement,$('design-menu-button'));composerKept();
  const finished=F.writes.length;await confirm.onclick();assert.equal(F.writes.length,finished,'a closed scope form accepted confirmation');
  const heading=()=>F.document.querySelector('.design-heading'),headMenu=()=>$('design-chat-menu');
  const oneCopy=phone=>{
   const stats=heading().querySelectorAll('.design-chat-stats'),links=heading().querySelectorAll('[data-design-goal]');
   assert.equal(stats.length,1);assert.equal(links.length,1);
   assert.equal(stats[0].textContent,'누적 사용량 · 입력 12 (캐시 2) · 출력 3');
   assert.equal(headMenu().contains(stats[0]),phone);assert.equal(headMenu().contains(links[0]),phone);
   assert.deepEqual(headMenu().querySelectorAll('[role=menuitem]').map(n=>n.textContent),phone?['Goal g 확인','설정','압축','초기화','삭제']:['설정','압축','초기화','삭제']);
  };
  oneCopy(true);
  const readCount=F.requests.length,writeCount=F.writes.length;
  input.focus();
  F.run('window.innerWidth=1024');F.mediaChange('(width < 689px)',false);F.mediaChange('(width < 1000px)',false);await F.flush();
  oneCopy(false);composerKept();assert.equal(F.document.activeElement,input);
  F.run('window.innerWidth=390');F.mediaChange('(width < 1000px)',true);F.mediaChange('(width < 689px)',true);await F.flush();
  oneCopy(true);composerKept();assert.equal(F.document.activeElement,input);
  assert.equal(F.requests.length,readCount);assert.equal(F.writes.length,writeCount,'width changes must not post or fetch');
  $('design-list-toggle').click();$('design-list-back').focus();
  F.run('window.innerWidth=720');F.mediaChange('(width < 689px)',false);await F.flush();
  assert.equal(F.document.activeElement,$('design-list-back'));assert.equal(F.document.querySelector('.design-list').hidden,false);
  F.run('window.innerWidth=390');F.mediaChange('(width < 689px)',true);await F.flush();
  assert.equal(F.document.activeElement,$('design-list-back'));
  $('design-list-back').click();assert.equal(F.document.activeElement,$('design-list-toggle'));composerKept();
  F.run('window.innerWidth=720');F.mediaChange('(width < 689px)',false);await F.flush();
  assert.equal(F.document.activeElement,$('design-list-toggle'));
  F.run('window.innerWidth=390');F.mediaChange('(width < 689px)',true);await F.flush();
  assert.equal(F.document.activeElement,$('design-list-toggle'));
  // Native toggle arrives after paintHeading has restored focus on the replacement menu.
  p.dispatchEvent=function(event){
   if(event.type==='toggle'&&this.id==='design-chat-menu'){queueMicrotask(()=>dispatch.call(this,event));return true;}
   return dispatch.call(this,event);
  };
  const menuKey=value=>headMenu().onkeydown({key:value,target:F.document.activeElement,preventDefault(){},stopPropagation(){}});
  $('design-menu-button').click();await F.flush();
  assert.equal(F.document.activeElement,headMenu().querySelector('[data-design-goal]'));
  for(const [phone,action] of [[false,'compact'],[true,'reset']]){
   menuKey('Home');menuKey('ArrowDown');menuKey('ArrowDown');
   assert.equal(F.document.activeElement,headMenu().querySelector(`[data-chat-action="${action}"]`));
   const oldMenu=headMenu();F.run('window.innerWidth='+(phone?390:720));F.mediaChange('(width < 689px)',phone);
   assert.notEqual(headMenu(),oldMenu,'the width crossing did not replace the menu');
   await F.flush();
   assert.equal(headMenu().matches(':popover-open'),true);
   assert.equal(F.document.activeElement,headMenu().querySelector(`[data-chat-action="${action}"]`),'delayed toggle replaced the restored '+action+' focus');
   composerKept();
  }
  room.chat.title+=' 갱신';await F.run('view(++state.serial)');await F.flush();
  assert.equal(F.document.activeElement,headMenu().querySelector('[data-chat-action="reset"]'),'a data redraw lost the open menu focus');
  menuKey('Escape');await F.flush();assert.equal(F.document.activeElement,$('design-menu-button'));
  $('design-menu-button').onkeydown({key:'ArrowUp',preventDefault(){}});await F.flush();
  assert.equal(F.document.activeElement,headMenu().querySelector('[data-chat-action="delete"]'),'a fresh open lost its last-item focus');
  menuKey('Escape');await F.flush();
  $('design-menu-button').click();await F.flush();
  const link=headMenu().querySelector('[data-design-goal]');assert.equal(F.document.activeElement,link);
  link.click();await F.flush();
  assert.equal(F.run('location.pathname'),'/projects');
  assert.equal(F.run('state.projectTab'),'goals');assert.equal(F.run('state.projectOpen'),true);
  assert.equal(F.run('state.projectDetail'),'A');
  assert.ok($('project-goal-g'),'the menu Goal did not open the project Goal list');
 } finally {p.dispatchEvent=dispatch;globalThis.document=previousDocument;records.clear();}
});

test('answer forwarding uses raw-answer eligibility and the open conversation source',async()=>{
 root.replaceChildren();globalThis.window.innerWidth=1024;
 const room={chat:{id:7,project:'beta',title:'외부 대화'},turns:[
  {id:70,text:'질문',answer:'보낼 답\n\n표시 안내',forwardable:true,delivery:'done'},
  {id:71,text:'질문',answer:'안내만 있음',forwardable:false,delivery:'done'},
  {id:72,text:'질문',answer:'표시 글만으로 판단하지 않음',delivery:'done'}
 ],drafts:[]};
 const projects=[{id:'alpha',name:'시작 프로젝트',current:true},{id:'beta',name:'현재 대화 프로젝트'},{id:'gamma',name:'다른 <프로젝트>'}];
 const sent=[],moves=[],errors=[];let controller,response={status:400,error:'대상에 쓸 수 없습니다'};
 const refresh=()=>controller.draw(root,7,'stopped',()=>true,{source:'beta'});
 controller=D.create(async path=>path==='/api/design'?{chats:[room.chat],projects}:path==='/api/settings'?config:structuredClone(room),async(path,body,source)=>{sent.push({path,body,source});return response;},async path=>moves.push(path),error=>errors.push(error.message),refresh,()=>{},()=>{});
 await refresh();await flush();
 const buttons=root.querySelectorAll('[data-forward-turn]');
 assert.equal(buttons.length,1,'notice-only and unmarked turns must not offer forwarding');
 const button=buttons[0],menu=document.getElementById(button.getAttribute('aria-controls'));
 const meta=button.closest('.design-bubble-meta'),keep=button.parentElement;
 assert.ok(meta,'the send button belongs in the answer metadata');assert.equal(keep.parentElement,meta);
 assert.equal(button.dataset.forwardTurn,'70');
 assert.ok(button.classList.contains('icon-btn'),'forwarding is not an icon button');
 assert.equal(button.textContent,'');assert.equal(button.querySelector('svg').dataset.icon,'forward');
 assert.equal(button.getAttribute('aria-label'),'다른 프로젝트로 보내기');assert.equal(button.dataset.tip,'다른 프로젝트로 보내기');
 assert.equal(button.getAttribute('aria-haspopup'),'menu');
 assert.ok(button.closest('.design-bubble'),'forwarding is not in the answer bubble');
 assert.equal(menu.parentElement,keep,'the menu must share the trigger\'s line');
 assert.notEqual(keep.getAttribute('data-fold-keep'),undefined,'the shared line must stay visible while the metadata is folded');
 assert.deepEqual([...meta.children].filter(n=>n.tagName!=='#text').map(n=>n.getAttribute('data-fold-content')!==undefined?'content':n.getAttribute('data-fold-keep')!==undefined?'keep':n.className||n.tagName),['content','keep']);
 assert.equal(meta.getAttribute('data-folded'),'','the metadata starts folded');
 const foldTrigger=meta.querySelector('.design-fold');
 foldTrigger.click();assert.equal(meta.getAttribute('data-folded'),undefined);
 assert.equal(root.querySelector('[data-forward-turn="70"]'),button,'expanding the metadata replaced the send button');
 assert.equal(menu.parentElement,keep);foldTrigger.click();assert.equal(meta.getAttribute('data-folded'),'');
 button.onkeydown({key:'ArrowDown',preventDefault(){}});
 assert.equal(menu.open,true);assert.equal(button.getAttribute('aria-expanded'),'true');
 assert.deepEqual(menu.querySelectorAll('[data-forward-target]').map(n=>n.dataset.forwardTarget),['alpha','gamma'],'exclude the open conversation project, not the startup project');
 assert.deepEqual(menu.querySelectorAll('[data-user]').map(n=>n.textContent),['시작 프로젝트','다른 <프로젝트>']);
 assert.equal(document.activeElement,menu.querySelector('[data-forward-target="alpha"]'));
 let prevented=false;menu.onkeydown({key:'Escape',preventDefault(){prevented=true;},stopPropagation(){}});
 assert.equal(prevented,true);assert.equal(menu.open,false);assert.equal(document.activeElement,button);assert.equal(sent.length,0);
 button.click();
 await menu.querySelector('[data-forward-target="alpha"]').onclick();
 assert.deepEqual(sent,[{path:'/design/forward',body:{chat:7,turn:70,target:'alpha'},source:'beta'}]);
 assert.deepEqual(moves,[]);assert.deepEqual(errors,['대상에 쓸 수 없습니다']);
 assert.match(document.getElementById('design-error').textContent,/대상에 쓸 수 없습니다/);assert.equal(button.disabled,false);
 response={status:200,project:'alpha',chat:99,turn:100};
 await menu.querySelector('[data-forward-target="alpha"]').onclick();
 assert.equal(menu.open,false);assert.deepEqual(moves,['/design/99?source=alpha']);
 assert.deepEqual(sent.at(-1),{path:'/design/forward',body:{chat:7,turn:70,target:'alpha'},source:'beta'});
});

test('queue bubbles toggle delivery, edit, cancel and keep accessible actions through refresh',async()=>{
 records.clear();root.replaceChildren();const priorMedia=window.matchMedia,match=proto.matches;
 window.matchMedia=query=>({matches:query==='(hover: none), (pointer: coarse)'});
 proto.matches=function(selector){if(selector===':popover-open')return this.attrs.popover!==undefined&&!!this.open;if(selector==='dialog:modal')return this.tagName==='dialog'&&!!this.open;return match.call(this,selector);};
 const room={chat:{id:7,title:'대기 동작'},drafts:[],turns:[
  {id:70,text:'응답 중',delivery:'running',run_id:700},
  {id:71,text:'대기 원문',delivery:'queued',edit_version:2,attachments:[{id:1,name:'note.txt',mime:'text/plain',size:4}]},
  {id:72,text:'완료',answer:'답',delivery:'done',decision:{questions:[{title:'질문',options:[]}]}},
  {id:73,text:'질문: 답',kind:'answer',source_turn_id:72,delivery:'done'}
 ]},writes=[];
 let controller,conflict=false,editUncertain=false,reloads=0;
 const render=()=>controller.draw(root,7,'running',()=>true);
 controller=D.create(async(path,type)=>{
  if(path==='/api/design')return {chats:[room.chat]};if(path==='/api/settings')return config;
  if(type==='arrayBuffer')return new TextEncoder().encode('file').buffer;
  if(path.includes('?event='))return {kind:'model_request',text:'model\n\nuser:\n입력'};
  if(path.startsWith('/api/log/'))return [];
  return structuredClone(room);
 },async(path,body)=>{
  writes.push({path,body:structuredClone(body)});
  if(path==='/design/send')return {status:400,error:'전송 거절'};
  if(path==='/design/queue/edit'&&editUncertain){editUncertain=false;return {status:503,error:'수정 결과 미확인'};}
  const turn=room.turns.find(t=>t.id===body.turn);
  if(conflict){conflict=false;turn.text='다른 창 수정';turn.edit_version++;return {status:409,error:'변경됨'};}
  assert.equal(body.edit_version,turn.edit_version);turn.edit_version++;
  if(path.endsWith('/now'))turn.delivery='steer';
  if(path.endsWith('/hold'))turn.delivery='queued';
  if(path.endsWith('/edit')){turn.text=body.text;turn.attachments=[];}
  if(path.endsWith('/cancel'))turn.delivery='cancelled';
  return {status:200,chat:7,turn:turn.id,input:structuredClone(turn)};
 },async()=>{},error=>assert.fail(error.message),async()=>{reloads++;await render();},()=>0);
 const bubble=()=>root.querySelector('[data-queue-bubble="71"]'),actions=()=>root.querySelector('[data-queue="71"]');
 const action=name=>actions().querySelector('[data-queue-action="'+name+'"]'),input=()=>document.getElementById('design-text');
 const key=(node,value)=>node.dispatchEvent({type:'keydown',key:value,bubbles:true,timeStamp:0,preventDefault(){this.defaultPrevented=true;}});
 const icon=id=>root.querySelector('[data-delivery="'+id+'"] [role=img]');
 try {
  await render();await controller.chatIdle();
  assert.equal(icon(70).getAttribute('aria-label'),'반영 중');assert.equal(icon(70).getAttribute('tabindex'),'0');
  assert.equal(icon(73).getAttribute('aria-label'),'반영됨');assert.equal(icon(73).getAttribute('title'),'반영됨');
  assert.equal(root.querySelector('[data-delivery="71"]').children.length,0);
  assert.equal(bubble().getAttribute('role'),'button');assert.equal(bubble().getAttribute('aria-label'),'대기 메시지 동작');
  assert.equal(bubble().getAttribute('aria-expanded'),'false');assert.equal(actions().hidden,true);
  bubble().querySelector('.design-message').click();assert.equal(bubble().getAttribute('aria-expanded'),'true');assert.equal(actions().checkVisibility(),true);
  const link=bubble().querySelector('a');link.click();assert.equal(bubble().getAttribute('aria-expanded'),'true','an attachment link toggled its bubble');
  bubble().focus();room.turns[0].text+=' 갱신';await render();
  assert.equal(bubble().getAttribute('aria-expanded'),'true');assert.equal(document.activeElement,bubble());
  key(bubble(),'Escape');assert.equal(bubble().getAttribute('aria-expanded'),'false');assert.equal(actions().hidden,true);
  assert.equal(document.getElementById('design-stop-status').textContent,'','closing queue actions must not arm stop');
  for(const value of ['Enter',' ']){key(bubble(),value);assert.equal(bubble().getAttribute('aria-expanded'),'true');root.fire('pointerdown',{target:input()});assert.equal(bubble().getAttribute('aria-expanded'),'false');}
  bubble().click();assert.equal(action('toggle').textContent,'끼어들기');await action('toggle').onclick();
  assert.deepEqual(writes.at(-1),{path:'/design/queue/now',body:{chat:7,turn:71,edit_version:2}});
  assert.equal(action('toggle').textContent,'끼어들기 취소');assert.equal(actions().hidden,false);
  assert.equal(root.querySelector('[data-delivery="71"]').children.length,0);
  await action('toggle').onclick();assert.deepEqual(writes.at(-1),{path:'/design/queue/hold',body:{chat:7,turn:71,edit_version:3}});
  for(const delivery of ['queued','steer']) {
   room.turns[1].delivery=delivery;await render();await action('edit').onclick();
   assert.equal(input().value,room.turns[1].text);assert.equal(document.getElementById('design-edit-cancel').getAttribute('aria-label'),'수정 닫기');
   assert.equal(root.querySelector('[data-message="71:user"]').getAttribute('data-editing'),'');
   input().value='닫아도 남길 글';input().dispatchEvent({type:'input'});document.getElementById('design-edit-cancel').click();
   assert.equal(input().value,'닫아도 남길 글');assert.equal(document.getElementById('design-files').querySelectorAll('.design-file').length,1);
   await controller.chatIdle();assert.equal(await records.get('7:files').files[0].blob.text(),'file','closing a queue edit must persist its adopted attachment');
   input().value='';document.getElementById('design-files').querySelector('[data-remove-file]').click();
   await action('edit').onclick();input().value=delivery+' 수정';input().dispatchEvent({type:'input'});
   if(delivery==='queued'){
    const composer=input(),fileInput=document.getElementById('design-file-input'),before=writes.length;
    composer.selectionStart=1;composer.selectionEnd=4;composer.selectionDirection='backward';composer.focus();
    await render();await controller.chatIdle();
    assert.equal(input(),composer);assert.equal(document.getElementById('design-file-input'),fileInput);assert.equal(document.activeElement,composer);
    assert.equal(composer.value,delivery+' 수정');assert.equal(composer.selectionStart,1);assert.equal(composer.selectionEnd,4);assert.equal(composer.selectionDirection,'backward');
    assert.match(document.getElementById('design-files').textContent,/note\.txt/);assert.equal(writes.length,before);
   }
   const version=room.turns[1].edit_version;await document.getElementById('design-send').onclick();
   assert.equal(writes.at(-1).path,'/design/queue/edit');assert.equal(writes.at(-1).body.edit_version,version);assert.equal(writes.at(-1).body.text,delivery+' 수정');
   assert.equal(room.turns[1].delivery,delivery);assert.equal(input().value,'');
   room.turns[1].attachments=[{id:1,name:'note.txt',mime:'text/plain',size:4}];
  }
  await render();await action('edit').onclick();input().value='미확인 수정';input().dispatchEvent({type:'input'});
  editUncertain=true;await document.getElementById('design-send').onclick();const editPost=structuredClone(writes.at(-1));
  input().value='수정 뒤 새 글';input().dispatchEvent({type:'input'});document.getElementById('design-edit-cancel').click();
  assert.equal(document.getElementById('design-edit-cancel').hidden,false);
  await document.getElementById('design-send').onclick();assert.deepEqual(writes.at(-1),editPost);assert.equal(input().value,'수정 뒤 새 글');
  assert.equal(root.querySelector('[data-local]'),null);assert.equal([...records.keys()].some(key=>String(key).startsWith('send:')),false);
  input().value='';input().dispatchEvent({type:'input'});room.turns[1].attachments=[{id:1,name:'note.txt',mime:'text/plain',size:4}];
  await render();await action('edit').onclick();input().value='충돌한 수정';input().dispatchEvent({type:'input'});
  const editReads=reloads;conflict=true;await document.getElementById('design-send').onclick();
  assert.ok(reloads>editReads);assert.equal(bubble().querySelector('.design-message').textContent,'다른 창 수정');assert.equal(input().value,'충돌한 수정');
  document.getElementById('design-edit-cancel').click();document.getElementById('design-files').querySelector('[data-remove-file]').click();
  input().value='응답 중 추가';input().dispatchEvent({type:'input'});await document.getElementById('design-send').onclick();
  assert.equal(writes.at(-1).path,'/design/send');assert.equal(writes.at(-1).body.mode,'queue');input().value='';input().dispatchEvent({type:'input'});
  const before=reloads;conflict=true;await action('toggle').onclick();assert.ok(reloads>before);assert.equal(bubble().querySelector('.design-message').textContent,'다른 창 수정');
  room.chat.queue_paused=true;room.turns[1].delivery='queued';await render();root.fire('pointerdown',{target:input()});
  assert.equal(action('toggle').textContent,'지금 보내기');assert.equal(actions().checkVisibility(),true);
  await controller.log({goal:'theora-designer',task:'designer',runs:[{run:700,events:[{seq:1,kind:'model_request'}]}]});
  assert.equal(icon(70).getAttribute('aria-label'),'반영됨');
  const version=room.turns[1].edit_version;await action('cancel').onclick();
  assert.deepEqual(writes.at(-1),{path:'/design/queue/cancel',body:{chat:7,turn:71,edit_version:version}});
  assert.equal(root.querySelector('[data-thread-turn="71"]'),null);await render();assert.equal(root.querySelector('[data-thread-turn="71"]'),null);
  room.turns.push({id:74,text:'새 질문',answer:'골라 주세요',delivery:'done',decision:{questions:[{title:'선택',options:[{id:'a',label:'하나'}]}]}});room.chat.pending_choice=74;await render();assert.equal(input().placeholder,'글을 보내면 결정 카드가 닫힙니다');assert.equal(input().disabled,false);assert.equal(document.getElementById('design-attach').disabled,false);
  room.chat.pending_choice=0;room.turns[0].answer='끝남';await render();
  input().value='멈춘 대화의 새 글';input().dispatchEvent({type:'input'});await document.getElementById('design-send').onclick();
  assert.equal(writes.at(-1).body.mode,'steer');input().value='';input().dispatchEvent({type:'input'});
  room.chat.stopping=true;await render();const stop=document.getElementById('design-stop');
  assert.equal(stop.disabled,true);assert.equal(stop.getAttribute('aria-busy'),'true');assert.equal(stop.getAttribute('aria-label'),'생성 정리 중');
 } finally {window.matchMedia=priorMedia;proto.matches=match;root.replaceChildren();}
});

test('new chat project selection keeps the composer and its model',async()=>{
 records.clear();root.replaceChildren();window.innerWidth=1024;location.pathname='/design';location.search='?source=alpha';
 const projects=[{id:'alpha',name:'첫 프로젝트',current:true},{id:'beta',name:'둘째 프로젝트'}],writes=[],moves=[];
 const options={projects,source:'alpha'};let controller;
 const draw=async()=>{await controller.draw(root,0,'stopped',()=>true,options);await controller.chatIdle();};
 controller=D.create(async path=>path==='/api/design'?{chats:[],projects}:path==='/api/settings'?config:null,async(path,body,source)=>{writes.push({path,body,source});return path==='/design/model'?{status:200,model:body.model}:{status:400,error:'거절'};},async path=>{
  moves.push(path);const url=new URL(path,'http://fixture');location.pathname=url.pathname;location.search=url.search;options.source=url.searchParams.get('source')||'';await draw();
 },error=>assert.fail(error.message),draw,()=>{});
 try {
  await draw();const input=document.getElementById('design-text'),model=document.getElementById('design-model');
  model.click();document.getElementById('design-model-name').click();const search=document.getElementById('design-model-search');search.value='sol-mini';search.oninput();search.onkeydown({key:'Enter',preventDefault(){},stopPropagation(){}});await flush();
  assert.equal(model.value,'codex:sol-mini');assert.equal(writes.at(-1).path,'/design/model');
  input.value='프로젝트 전환 전 글';input.dispatchEvent({type:'input'});input.selectionStart=2;input.selectionEnd=8;input.selectionDirection='backward';
  const file=new File(['실제 첨부'],'draft.txt',{type:'text/plain'});document.getElementById('design-file-input').onchange({target:{files:[file],value:''}});await controller.chatIdle();
  const selected=model.value,chosen=structuredClone(model.designModel),count=writes.length;
  const button=document.getElementById('design-project');button.click();
  const menu=document.getElementById('design-project-menu');assert.equal(menu.matches(':popover-open'),true);
  menu.querySelector('[data-value="beta"]').click();await controller.chatIdle();await flush();
  assert.deepEqual(moves,['/design?source=beta']);assert.equal(writes.length,count);
  assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'프로젝트 전환 전 글');
  assert.equal(input.selectionStart,2);assert.equal(input.selectionEnd,8);assert.equal(input.selectionDirection,'backward');
  assert.match(document.getElementById('design-files').textContent,/draft\.txt/);assert.equal(await records.get('0:files').files[0].blob.text(),'실제 첨부');
  assert.equal(document.getElementById('design-model'),model);assert.equal(model.value,selected);assert.deepEqual(model.designModel,chosen);
  assert.match(document.getElementById('design-project').getAttribute('aria-label'),/둘째 프로젝트/);
  document.getElementById('design-project').click();const openMenu=document.getElementById('design-project-menu');assert.equal(openMenu.open,true);
  openMenu.querySelector('[data-value="beta"]').focus();options.projects=[...projects,{id:'gamma',name:'셋째 프로젝트'}];await draw();
  assert.equal(openMenu.open,true);assert.equal(document.activeElement.dataset.value,'beta');assert.match(openMenu.querySelector('[data-value="gamma"]').textContent,/셋째 프로젝트/);
  options.projects=[];await draw();assert.equal(openMenu.open,false);assert.equal(document.getElementById('design-project'),null);assert.equal(document.getElementById('design-project-line').hidden,true);
  assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'프로젝트 전환 전 글');assert.equal(input.selectionStart,2);assert.equal(input.selectionEnd,8);assert.equal(model.value,selected);assert.equal(await records.get('0:files').files[0].blob.text(),'실제 첨부');
  options.projects=projects;await draw();assert.match(document.getElementById('design-project').getAttribute('aria-label'),/둘째 프로젝트/);
  await document.getElementById('design-send').onclick();await controller.chatIdle();
  assert.equal(writes.at(-1).path,'/design/send');assert.equal(writes.at(-1).source,'beta');assert.equal(writes.at(-1).body.text,'프로젝트 전환 전 글');assert.equal(writes.at(-1).body.attachments[0].name,'draft.txt');assert.equal(writes.at(-1).body.model.model,'sol-mini');
 } finally {root.replaceChildren();records.clear();location.search='';}
});

test('request bubbles own sending, uncertainty, rejection and drafts across controllers',async t=>{
 const input=()=>document.getElementById('design-text'),button=()=>document.getElementById('design-send');
 const type=text=>{input().value=text;input().dispatchEvent({type:'input'});};
 const local=id=>root.querySelector('[data-local="'+id+'"]'),action=id=>local(id)?.querySelector('[data-local-action]');
 const stored=()=>[...records].filter(([key])=>String(key).startsWith('send:'));
 const deferred=()=>{let resolve;const promise=new Promise(done=>resolve=done);return {promise,resolve};};
 const setup=async(chat=7,source='alpha')=>{
  records.clear();root.replaceChildren();location.pathname=chat?'/design/'+chat:'/design';location.search='?source='+source;
  const room={chat:{id:chat,title:'요청별'},turns:[],drafts:[]},writes=[],errors=[];
  let controller,reply,arrived,shownChat=chat,shownSource=source,detailError=false,adopted=null;
  const projects=[{id:'alpha',name:'시작',current:true},{id:'beta',name:'다른 출처'}];
  const draw=async(id=shownChat,from=shownSource,idle=true)=>{shownChat=id;shownSource=from;location.pathname=id?'/design/'+id:'/design';location.search='?source='+from;await controller.draw(root,id,'stopped',()=>true,{source:from,projects});if(idle)await controller.chatIdle();};
  const create=()=>{controller=D.create(async path=>{if(detailError&&path.startsWith('/api/design/'))throw Error('상세 조회 실패');return path==='/api/design'?{chats:[room.chat],projects}:path==='/api/settings'?config:structuredClone({...room,chat:{...room.chat,id:shownChat}});},async(path,payload,from)=>{
   if(path==='/design/queue/edit'){
    writes.push({path,payload:structuredClone(payload),source:from});const turn=room.turns.find(turn=>turn.id===payload.turn);turn.text=payload.text;turn.edit_version++;return {status:200,chat:shownChat,turn:turn.id,input:structuredClone(turn)};
   }
   if(path!=='/design/send')return {status:200};
   writes.push({path,payload:structuredClone(payload),source:from});arrived.resolve();const result=await reply.promise;
    if(result.status===200)room.turns.push(result.input||{id:result.turn,text:payload.text,request_id:payload.request_id,delivery:'queued'});
    return result;
  },async(path,first)=>{if(first?.current()){first.adopt();adopted={picker:document.getElementById('design-project'),line:document.getElementById('design-project-line').hidden};}const url=new URL(path,'http://fixture');await draw(Number(url.pathname.split('/').at(-1))||0,url.searchParams.get('source')||'');},error=>errors.push(error.message),()=>draw(),()=>{});};
  const start=()=>{reply=deferred();arrived=deferred();const done=button().onclick();return {done,arrived:arrived.promise,finish:reply.resolve};};
  const attach=async(name='note.txt',mime='text/plain')=>{document.getElementById('design-file-input').onchange({target:{files:[new File(['첨부 bytes'],name,{type:mime})],value:''}});await controller.chatIdle();};
  create();await draw();return {room,writes,errors,draw,attach,start,adopted:()=>adopted,failDetail:()=>{detailError=true;},idle:()=>controller.chatIdle(),fresh:async(idle=true)=>{if(idle)await controller.chatIdle();root.replaceChildren();create();await draw(shownChat,shownSource,idle);},retry:async(id,status)=>{reply=deferred();arrived=deferred();const done=action(id).onclick();await arrived.promise;reply.resolve(status);await done;await controller.chatIdle();}};
 };
 await t.test('textarea preserves whitespace, trailing newlines and Unicode in storage and payloads',async()=>{
  const s=await setup(),raw='  한글\t👩‍💻 e\u0301 <tag>\n\n';
  type(raw);const draftPuts=putCount;type(raw);await s.idle();
  assert.equal(input().value,raw);assert.equal(records.get(7).text,raw);assert.equal(putCount-draftPuts,1,'a queued draft write must be skipped when a newer value already exists');
  const pending=s.start();await pending.arrived;assert.equal(s.writes.at(-1).payload.text,raw);
  pending.finish({status:400,error:'원문 그대로 복원'});await pending.done;await s.idle();assert.equal(input().value,raw);
 });
 await t.test('width and touch changes retain the textarea during composition without sending',async()=>{
  const media=window.matchMedia,queries=new Map();let narrow=false,touch=false;
  window.matchMedia=pattern=>{if(!queries.has(pattern))queries.set(pattern,{get matches(){return pattern==='(width < 689px)'?narrow:pattern==='(hover: none), (pointer: coarse)'?touch:false;},listeners:[],addEventListener(_type,fn){this.listeners.push(fn);}});return queries.get(pattern);};
  const change=pattern=>{for(const fn of queries.get(pattern).listeners)fn();};
  try {
   const s=await setup(),composer=input();type(' 앞\n조합 🙂\n');composer.focus();composer.setSelectionRange(2,7,'backward');composer.dispatchEvent({type:'compositionstart'});
   for(const [nextNarrow,nextTouch] of [[true,false],[false,false],[false,true]]){
    narrow=nextNarrow;touch=nextTouch;change('(width < 689px)');change('(hover: none), (pointer: coarse)');
    assert.equal(input(),composer);assert.equal(composer.hidden,false);assert.equal(composer.disabled,false);assert.equal(document.activeElement,composer);
    assert.deepEqual([composer.selectionStart,composer.selectionEnd,composer.selectionDirection],[2,7,'backward']);
    composer.dispatchEvent({type:'keydown',key:'Enter',ctrlKey:true,preventDefault(){}});await button().onclick();assert.deepEqual(s.writes,[]);
   }
   type(' 앞\n확정 🙂\n');composer.setSelectionRange(2,7,'backward');composer.dispatchEvent({type:'compositionend'});await s.idle();
   assert.equal(records.get(7).text,composer.value);assert.equal(document.activeElement,composer);assert.equal(composer.selectionDirection,'backward');assert.deepEqual(s.writes,[]);
   const saved=composer.value;await s.draw(8);composer.value='옛 입력';composer.dispatchEvent({type:'input'});await s.idle();assert.equal(input().value,'');assert.equal(records.get(7).text,saved);assert.deepEqual(s.writes,[]);
  } finally {window.matchMedia=media;}
 });
 await t.test('queued source restoration and textarea edits use the same edit payload and attachments',async()=>{
  const s=await setup(),raw=' 대기 글\n🙂\n';s.room.turns=[{id:71,text:raw,delivery:'queued',edit_version:2}];await s.draw();
  await root.querySelector('[data-queue="71"] [data-queue-action="edit"]').onclick();
  assert.equal(input().value,raw);assert.equal(document.activeElement,input());
  type(' 위쪽 수정\n끝  \n');await s.attach();await button().onclick();await s.idle();
  assert.equal(s.writes.length,1);assert.equal(s.writes[0].path,'/design/queue/edit');assert.equal(s.writes[0].payload.text,' 위쪽 수정\n끝  \n');assert.equal(s.writes[0].payload.edit_version,2);
  assert.equal(Buffer.from(s.writes[0].payload.attachments[0].data,'base64').toString(),'첨부 bytes');assert.equal(input().value,'');
 });
 await t.test('selection-only moves survive edit cancel, program replacement and an external-input mode switch',async()=>{
  const media=window.matchMedia,queries=new Map();let narrow=false;
  window.matchMedia=pattern=>{if(!queries.has(pattern))queries.set(pattern,{get matches(){return pattern==='(width < 689px)'?narrow:false;},listeners:[],addEventListener(_type,fn){this.listeners.push(fn);}});return queries.get(pattern);};
  try {
   const s=await setup();s.room.turns=[{id:71,text:'대기 원문',delivery:'queued',edit_version:2}];await s.draw();
   await root.querySelector('[data-queue="71"] [data-queue-action="edit"]').onclick();
   const canonical=input();type('앞부분과 끝부분');canonical.focus();
   canonical.setSelectionRange(1,1);canonical.dispatchEvent({type:'input'});
   // Moving a native range without input must outlive focus on a non-editing control.
   canonical.setSelectionRange(2,5,'backward');
   const cancel=document.getElementById('design-edit-cancel');cancel.focus();cancel.click();await s.idle();
   assert.equal(document.activeElement,canonical);assert.equal(canonical.value,'앞부분과 끝부분');
   assert.equal(canonical.selectionStart,2);assert.equal(canonical.selectionEnd,5);assert.equal(canonical.selectionDirection,'backward');
   canonical.value='프로그램 교체 원문';await s.attach();
   assert.equal(canonical.selectionStart,canonical.value.length);assert.equal(canonical.selectionEnd,canonical.value.length);
   canonical.setSelectionRange(1,6,'backward');
   document.getElementById('design-model').click();document.getElementById('design-model-name').click();
   const search=document.getElementById('design-model-search');assert.equal(document.activeElement,search);
   narrow=true;for(const fn of queries.get('(width < 689px)').listeners)fn();await s.idle();
   assert.equal(canonical.hidden,false);assert.equal(document.activeElement,search);
   assert.equal(canonical.selectionStart,1);assert.equal(canonical.selectionEnd,6);assert.equal(canonical.selectionDirection,'backward');
   assert.equal(records.get(7).text,'프로그램 교체 원문');assert.deepEqual(s.writes,[]);
  } finally {window.matchMedia=media;}
 });
 await t.test('pending decision retains an active draft and accepts pasted composer images',async()=>{
  const s=await setup();type('잠금 전 글');const composer=input();await s.idle();s.room.turns.push({id:70,text:'질문',answer:'고르세요',delivery:'done',decision:{questions:[{title:'선택',options:[{id:'a',label:'하나'}]}]}});s.room.chat.pending_choice=70;await s.draw();
  assert.equal(input(),composer);assert.equal(composer.disabled,false);assert.equal(composer.placeholder,'글을 보내면 결정 카드가 닫힙니다');
  const image=new File(['image bytes'],'paste.png',{type:'image/png'}),paste=()=>({type:'paste',clipboardData:{items:[{kind:'file',type:'image/png',getAsFile:()=>image}]},preventDefault(){this.defaultPrevented=true;}});
  const allowed=paste();composer.dispatchEvent(allowed);await s.idle();assert.equal(allowed.defaultPrevented,true);
  assert.equal(composer.value,'잠금 전 글');assert.equal(records.get(7).text,'잠금 전 글');assert.equal(document.getElementById('design-files').querySelectorAll('.design-file').length,1);assert.equal(root.querySelector('[data-choice="70"]').querySelectorAll('.design-file').length,0);assert.deepEqual(s.writes,[]);
  assert.equal(await records.get('7:files').files[0].blob.text(),'image bytes');assert.equal(input().value,'잠금 전 글');
 });
 await t.test('raw edits, clearing and composition keep one editor and never submit on their own',async()=>{
  const s=await setup(),composer=input(),fileInput=document.getElementById('design-file-input');
  const controls=['design-model','design-attach','design-edit-cancel','design-action','design-context-read','design-send','design-stop'].map(id=>[id,document.getElementById(id)]);
  const kept=()=>{assert.equal(input(),composer);assert.equal(document.getElementById('design-file-input'),fileInput);for(const [id,node] of controls)assert.equal(document.getElementById(id),node);assert.ok(composer.isConnected);};
  type(' \n');await button().onclick();assert.deepEqual(s.writes,[]);assert.equal(composer.value,' \n');assert.equal(button().hidden,false);assert.equal(button().disabled,true);
  type('');await s.attach();assert.equal(composer.value,'');
  for(const value of [' \n', '  본문\n다음 줄  ', '']){
   type(value);composer.setSelectionRange(0,value.length,'backward');composer.focus();
   await s.draw();await s.idle();kept();assert.equal(composer.value,value);assert.equal(document.activeElement,composer);
   assert.equal(composer.selectionStart,0);assert.equal(composer.selectionEnd,value.length);assert.equal(composer.selectionDirection,'backward');
   if(value)assert.equal(records.get(7).text,value);else assert.equal(records.has(7),false,'an empty text value must remove the text key');
   assert.equal(await records.get('7:files').files[0].blob.text(),'첨부 bytes');assert.deepEqual(s.writes,[]);
  }
  composer.dispatchEvent({type:'compositionstart'});type('  조합 중\n ');composer.setSelectionRange(2,4,'backward');
  const chain=[];for(let node=composer;node&&node!==root;node=node.parentElement)chain.push(node);
  const remove=proto.remove;proto.remove=function(){assert.equal(this.contains(composer),false,'composition disconnected the editor');return remove.call(this);};
  try {await s.draw();await s.idle();kept();}finally{proto.remove=remove;}
  for(const node of chain)assert.ok(node.isConnected);assert.equal(composer.value,'  조합 중\n ');assert.equal(composer.selectionStart,2);assert.equal(composer.selectionEnd,4);
  composer.onkeydown({key:'Enter',ctrlKey:true,isComposing:true,preventDefault(){}});await button().onclick();assert.deepEqual(s.writes,[]);
  composer.dispatchEvent({type:'compositionend'});await s.idle();kept();assert.equal(composer.selectionDirection,'backward');assert.deepEqual(s.writes,[]);
  await s.fresh();assert.equal(input().value,'  조합 중\n ');assert.equal(await records.get('7:files').files[0].blob.text(),'첨부 bytes');assert.deepEqual(s.writes,[]);
  const restored=input(),pending=s.start();await pending.arrived;
  assert.equal(input(),restored);assert.equal(s.writes[0].payload.text,'  조합 중\n ');assert.equal(s.writes[0].payload.attachments[0].name,'note.txt');assert.equal(Buffer.from(s.writes[0].payload.attachments[0].data,'base64').toString(),'첨부 bytes');assert.equal(input().value,'');
  pending.finish({status:400,error:'원문 거절'});await pending.done;await s.idle();
  assert.equal(input(),restored);assert.equal(input().value,'  조합 중\n ');assert.equal(await records.get('7:files').files[0].blob.text(),'첨부 bytes');assert.equal(s.writes.length,1);
 });
 await t.test('handoff shows a spinner and retains identical later text and Blob after 200',async()=>{
  const s=await setup(),composer=input();assert.equal(document.getElementById('design-project'),null);assert.equal(document.getElementById('design-project-line').hidden,true);type('같은 글');await s.attach();const pending=s.start();await pending.arrived;
  const id=s.writes[0].payload.request_id;
  assert.equal(input().value,'');assert.equal(document.getElementById('design-files').children.length,0);
  assert.equal(local(id).querySelector('[role=img]').getAttribute('aria-label'),'보내는 중');
  assert.equal(records.get('send:7:'+id).state,'sending');assert.equal(records.get('send:7:'+id).files[0].blob instanceof Blob,true);
  type('같은 글');composer.selectionStart=1;composer.selectionEnd=3;composer.selectionDirection='backward';await s.attach();pending.finish({status:200,chat:7,turn:70,input:{id:70,request_id:id,text:'같은 글',delivery:'queued'}});await pending.done;await s.idle();
  assert.equal(input(),composer);assert.equal(composer.selectionStart,1);assert.equal(composer.selectionEnd,3);assert.equal(composer.selectionDirection,'backward');assert.equal(s.writes.length,1);
  assert.equal(stored().length,0);assert.equal(local(id),null);assert.equal(input().value,'같은 글');assert.equal(records.get(7).text,'같은 글');assert.equal(records.get('7:files').files.length,1);
  assert.equal(await records.get('7:files').files[0].blob.text(),'첨부 bytes');
 });
 for(const chat of [7,0])await t.test('late 200 cannot consume an off-screen draft at key '+chat,async()=>{
  const s=await setup(chat);type('동일 글');await s.attach();const pending=s.start();await pending.arrived;
  type('동일 글');await s.attach();await s.draw(8);if(!chat){await s.draw(0,'beta');type('다른 출처 새 작성값');await s.attach('beta.txt');await s.draw(8);}
  pending.finish({status:200,chat:chat||9,turn:70});await pending.done;await s.idle();
  assert.equal(records.get(chat).text,chat?'동일 글':'다른 출처 새 작성값');assert.deepEqual(records.get(chat+':files').files.map(f=>f.name),chat?['note.txt']:['note.txt','beta.txt']);assert.equal(input().value,'');assert.equal(stored().length,0);
  await s.draw(chat,chat?'alpha':'beta');assert.equal(input().value,chat?'동일 글':'다른 출처 새 작성값');
 });
 await t.test('active new chat adopts the request source and migrates its new draft and rejected records',async()=>{
  const s=await setup(0);type('A');let pending=s.start();await pending.arrived;type('B');pending.finish({status:400,error:'A 거절'});await pending.done;
  const a=s.writes[0].payload.request_id;await s.draw(0,'beta');pending=s.start();await pending.arrived;await s.draw(0,'alpha');type('새 작성값');await s.attach();
  const composer=input(),model=document.getElementById('design-model'),selected=model.value;composer.selectionStart=1;composer.selectionEnd=4;composer.selectionDirection='backward';
  document.getElementById('design-project').click();const menu=document.getElementById('design-project-menu');assert.equal(menu.open,true);
  pending.finish({status:200,chat:9,turn:90});await pending.done;await s.idle();
  assert.deepEqual(s.adopted(),{picker:null,line:true});assert.equal(menu.open,false);
  assert.equal(location.pathname,'/design/9');assert.equal(location.search,'?source=beta');assert.equal(input(),composer);assert.equal(input().value,'새 작성값');assert.equal(input().selectionStart,1);assert.equal(input().selectionEnd,4);assert.equal(input().selectionDirection,'backward');assert.equal(document.getElementById('design-model'),model);assert.equal(model.value,selected);
  assert.equal(document.getElementById('design-project'),null);assert.equal(document.getElementById('design-project-line').hidden,true);assert.equal(records.has(0),false);assert.equal(records.get('beta:9').text,'새 작성값');assert.equal(await records.get('beta:9:files').files[0].blob.text(),'첨부 bytes');assert.equal(records.has('0:files'),false,'adopting the request source left the old attachment key');assert.ok(records.has('send:beta:9:'+a));
  await s.draw(9,'beta');assert.equal(input(),composer);assert.equal(document.getElementById('design-project'),null);assert.equal(document.getElementById('design-project-line').hidden,true);
  await s.fresh();assert.equal(local(a).dataset.state,'rejected');assert.equal(records.get('send:beta:9:'+a).source,'alpha');assert.equal(records.get('send:beta:9:'+a).chat,0);
 });
 await t.test('first acceptance clears the project picker before a failed detail read',async()=>{
  const s=await setup(0);type('보낼 글');const pending=s.start();await pending.arrived;type('후속 글');await s.attach();
  const composer=input(),model=document.getElementById('design-model'),selected=model.value;composer.selectionStart=1;composer.selectionEnd=3;composer.selectionDirection='backward';
  document.getElementById('design-project').click();const menu=document.getElementById('design-project-menu');assert.equal(menu.open,true);s.failDetail();
  pending.finish({status:200,chat:9,turn:90});await pending.done;await s.idle();
  assert.deepEqual(s.adopted(),{picker:null,line:true});assert.equal(menu.open,false);assert.equal(document.getElementById('design-project'),null);assert.equal(document.getElementById('design-project-line').hidden,true);
  assert.equal(input(),composer);assert.equal(input().value,'후속 글');assert.equal(input().selectionStart,1);assert.equal(input().selectionEnd,3);assert.equal(input().selectionDirection,'backward');assert.equal(document.getElementById('design-model'),model);assert.equal(model.value,selected);
  assert.equal(records.has(0),false);assert.equal(records.get(9).text,'후속 글');assert.equal(await records.get('9:files').files[0].blob.text(),'첨부 bytes');assert.deepEqual(s.errors,['상세 조회 실패']);
 });
 await t.test('late acceptance leaves the current new-chat project picker and draft intact',async()=>{
  const s=await setup(0);type('먼저 보낸 글');const pending=s.start();await pending.arrived;
  await s.draw(8);await s.draw(0,'beta');type('다른 출처 작성값');await s.attach('beta.txt');
  const composer=input(),picker=document.getElementById('design-project'),model=document.getElementById('design-model'),selected=model.value;composer.selectionStart=1;composer.selectionEnd=4;composer.selectionDirection='backward';picker.click();const menu=document.getElementById('design-project-menu');assert.equal(menu.open,true);
  pending.finish({status:200,chat:9,turn:90});await pending.done;await s.idle();
  assert.equal(s.adopted(),null);assert.equal(location.pathname,'/design');assert.equal(location.search,'?source=beta');assert.equal(document.getElementById('design-project'),picker);assert.equal(menu.open,true);
  assert.equal(input(),composer);assert.equal(input().value,'다른 출처 작성값');assert.equal(input().selectionStart,1);assert.equal(input().selectionEnd,4);assert.equal(input().selectionDirection,'backward');assert.equal(document.getElementById('design-model'),model);assert.equal(model.value,selected);
  assert.equal(records.get(0).text,'다른 출처 작성값');assert.equal(await records.get('0:files').files[0].blob.text(),'첨부 bytes');assert.equal(records.has(9),false);
 });
 for(const outcome of ['500','connection'])await t.test(outcome+' keeps the original request and blocks fresh sends across restart',async()=>{
  const s=await setup(outcome==='500'?0:7,'beta');type('원래 글');await s.attach();const pending=s.start();await pending.arrived;const sent=s.writes[0],id=sent.payload.request_id;
  // A rejected Promise is delivered by resolving the held provider with a thenable.
  pending.finish(outcome==='500'?{status:500,error:'미확인'}:Promise.reject(Error('network lost')));await pending.done;
  assert.equal(local(id).dataset.state,'uncertain');assert.match(action(id).getAttribute('aria-label'),/전송 결과 미확인/);assert.equal(button().disabled,true);
  type('새 작성값');await s.idle();if(outcome==='500')await s.draw(0,'alpha');await s.fresh();assert.equal(local(id).dataset.state,'uncertain');assert.equal(input().value,'새 작성값');assert.equal(button().disabled,true);assert.equal(s.writes.length,1);
  await button().onclick();assert.equal(s.writes.length,1);
  await s.retry(id,{status:200,chat:7,turn:71});assert.deepEqual(s.writes[1],sent);assert.equal(stored().length,0);assert.equal(input().value,'새 작성값');
 });
 await t.test('an in-flight result updates a replacement editor after leaving and returning',async()=>{
  const s=await setup();type('A');const pending=s.start();await pending.arrived;const id=s.writes[0].payload.request_id;
  await s.draw(8);await s.draw(7);type('B');pending.finish({status:500,error:'미확인'});await pending.done;
  assert.equal(local(id).dataset.state,'uncertain');assert.equal(button().disabled,true);assert.equal(input().value,'B');
 });
 for(const chat of [7,0])for(const handoff of ['pending','read'])await t.test('off-screen rejection retains its request beside a decoding draft at key '+chat+' during '+handoff,async()=>{
  const s=await setup(chat);type('A');await s.attach('A.txt');const pending=s.start();await pending.arrived;const id=s.writes[0].payload.request_id;
  const bitmap=globalThis.createImageBitmap,arrived=deferred(),release=deferred(),decoded=deferred(),read={key:chat,arrived:deferred(),release:deferred()};
  globalThis.createImageBitmap=async file=>{
   if(file.name==='B.png'){arrived.resolve();await release.promise;}
   const image=await bitmap(file);return {...image,close(){image.close();if(!file.name)decoded.resolve();}};
  };
  try {
   document.getElementById('design-file-input').onchange({target:{files:[new File(['B image'],'B.png',{type:'image/png'})],value:''}});await arrived.promise;
   await s.draw(8,'alpha',false);if(handoff==='read')draftReadGate=read;
   pending.finish({status:400,error:'A 거절'});
   if(handoff==='read'){await read.arrived.promise;release.resolve();await decoded.promise;await flush();read.release.resolve();}
   await pending.done;
  }finally{read.release.resolve();draftReadGate=null;release.resolve();globalThis.createImageBitmap=bitmap;await s.idle();}
  const rejected=records.get('send:'+chat+':'+id);assert.ok(rejected,'the original request must outlive the pending draft writer');assert.equal(rejected.state,'rejected');assert.equal(rejected.payload.text,'A');assert.equal(await rejected.files[0].blob.text(),'첨부 bytes');
  assert.equal(records.get(chat)?.text||'','');assert.deepEqual(records.get(chat+':files').files.map(f=>f.name),['B.png']);assert.equal(await records.get(chat+':files').files[0].blob.text(),'B image');
  await s.draw(chat);assert.ok(local(id));assert.match(document.getElementById('design-files').textContent,/B\.png/);assert.equal(input().value,'');
 });
 for(const phase of ['cursor','image'])await t.test('Ctrl+Enter waits for '+phase+' restoration before checking pending requests',async()=>{
  const s=await setup();type('A');await s.attach('A.png','image/png');const pending=s.start();await pending.arrived;const id=s.writes[0].payload.request_id;
  pending.finish({status:500,error:'미확인'});await pending.done;await s.idle();
  const bitmap=globalThis.createImageBitmap,arrived=deferred(),release=deferred();
  if(phase==='cursor')cursorGate={arrived,release};
  else globalThis.createImageBitmap=async file=>{if(file.name==='A.png'){arrived.resolve();await release.promise;}return bitmap(file);};
  try {
   await s.fresh(false);await arrived.promise;type('B');input().onkeydown({key:'Enter',ctrlKey:true,preventDefault(){}});
  }finally{release.resolve();globalThis.createImageBitmap=bitmap;cursorGate=null;await s.idle();}
  assert.equal(s.writes.length,1,'restored uncertainty must block a new request id');assert.equal(local(id).dataset.state,'uncertain');assert.equal(button().disabled,true);assert.equal(input().value,'B');assert.equal(records.get(7).text,'B');
 });
 await t.test('a pending new-chat request stays locked after re-entry and rejects reversed response ownership',async()=>{
  const s=await setup(0);type('A');const first=s.start();await first.arrived;
  await s.draw(8);await s.draw(0);type('B');const second=s.start();
  second.finish({status:200,chat:9,turn:90,input:{id:90,text:'B',delivery:'queued'}});await second.done;
  first.finish({status:200,chat:10,turn:100,input:{id:100,text:'A',delivery:'queued'}});await first.done;await s.idle();
  assert.equal(s.writes.length,1,'re-entry must not admit a second request before the first result');assert.equal(location.pathname,'/design');assert.equal(input().value,'B');assert.equal(records.get(0).text,'B');assert.equal(root.querySelector('[data-thread-turn="100"]'),null);assert.equal(button().disabled,false);
  s.room.turns=[];const next=s.start();await next.arrived;assert.equal(s.writes.at(-1).payload.chat,0);assert.equal(s.writes.at(-1).payload.text,'B');next.finish({status:200,chat:9,turn:90});await next.done;assert.equal(location.pathname,'/design/9');
 });
 await t.test('400 returns text and Blob only to an empty composer and keeps the reason',async()=>{
  const s=await setup();type('되돌릴 글');await s.attach();const pending=s.start();await pending.arrived;const id=s.writes[0].payload.request_id;pending.finish({status:400,error:'거절 이유'});await pending.done;await s.idle();
  assert.equal(input().value,'되돌릴 글');assert.equal(document.getElementById('design-files').children.length,1);assert.equal(local(id),null);assert.equal(stored().length,0);assert.match(document.getElementById('design-error').textContent,/거절 이유/);
  await s.fresh();assert.equal(input().value,'되돌릴 글');assert.equal(await records.get('7:files').files[0].blob.text(),'첨부 bytes');assert.equal(s.writes.length,1);
 });
 await t.test('multiple rejected requests survive later acceptance and return independently in send order',async()=>{
  const uuid=crypto.randomUUID;let seq=3;crypto.randomUUID=()=> '00000000-0000-4000-8000-'+String(seq--).padStart(12,'0');
  try {
  const s=await setup();type('A');await s.attach('A.txt');let pending=s.start();await pending.arrived;const a=s.writes.at(-1).payload.request_id;type('B');pending.finish({status:400,error:'A 이유'});await pending.done;
  assert.equal(local(a).dataset.state,'rejected');assert.equal(action(a).getAttribute('aria-description'),'A 이유');assert.equal(button().disabled,false);
  pending=s.start();await pending.arrived;pending.finish({status:200,chat:7,turn:70,input:{id:70,text:'B',delivery:'done'}});await pending.done;
  assert.ok(records.has('send:7:'+a));assert.ok(local(a));
  type('D');await s.attach('D.txt');pending=s.start();await pending.arrived;const d=s.writes.at(-1).payload.request_id;type('C');pending.finish({status:400,error:'D 이유'});await pending.done;await s.idle();
  await s.fresh();assert.deepEqual(root.querySelectorAll('[data-local]').map(n=>n.dataset.local),[a,d]);assert.equal(input().value,'C');assert.equal(s.writes.length,3);
  for(const id of [a,d]){await action(id).onclick();assert.match(document.getElementById('design-error').textContent,/먼저 보내거나 비운 뒤/);assert.equal(input().value,'C');}
  type('');await s.idle();await action(a).onclick();assert.equal(input().value,'A');assert.match(document.getElementById('design-files').textContent,/A\.txt/);assert.doesNotMatch(document.getElementById('design-files').textContent,/D\.txt/);assert.ok(local(d));assert.equal(local(a),null);
  type('');document.getElementById('design-files').querySelector('[data-remove-file]').click();await s.idle();await action(d).onclick();assert.equal(input().value,'D');assert.match(document.getElementById('design-files').textContent,/D\.txt/);assert.equal(stored().length,0);assert.equal(s.writes.length,3);
  }finally{crypto.randomUUID=uuid;}
 });
 await t.test('detail request ids remove only matching records and interrupted sending becomes uncertain',async()=>{
  const s=await setup();type('A');let pending=s.start();await pending.arrived;const a=s.writes[0].payload.request_id;type('B');pending.finish({status:400,error:'거절'});await pending.done;
  const b='interrupted';records.set('send:7:'+b,{state:'sending',source:'alpha',chat:7,payload:{chat:7,text:'B',request_id:b,attachments:[]},files:[],reason:'',at:'2099-01-01T00:00:00Z'});
  const other='send:7:8:other';records.set(other,{...structuredClone(records.get('send:7:'+b)),source:'7',chat:8,payload:{chat:8,text:'다른 출처',request_id:'other',attachments:[]}});
  s.room.turns=[{id:70,text:'A',delivery:'done',request_id:a}];await s.fresh();await s.idle();
  assert.equal(local(a),null);assert.equal(records.has('send:7:'+a),false);assert.equal(local(b).dataset.state,'uncertain');assert.equal(input().value,'B');assert.equal(stored().length,2);assert.equal(s.writes.length,1);
  assert.deepEqual(root.querySelectorAll('[data-local]').map(n=>n.dataset.local),[b]);assert.equal(records.get(other).source,'7');
 });
 await t.test('typing with an attachment writes only the text key and removing files clears the attachment key',async()=>{
  const s=await setup();type('first');await s.attach();
  const before=storageOps.length;
  for(const text of ['second','third','fourth']){type(text);await s.idle();}
  const writes=storageOps.slice(before).filter(op=>op.kind==='put'||op.kind==='delete');
  assert.equal(writes.length,3,'typing rewrote the attachment record');assert.ok(writes.every(op=>op.key===7));
  assert.deepEqual(records.get(7),{text:'fourth'});
  assert.equal(await records.get('7:files').files[0].blob.text(),'첨부 bytes');
  await s.fresh();assert.equal(input().value,'fourth');assert.match(document.getElementById('design-files').textContent,/note\.txt/);
  document.getElementById('design-files').querySelector('[data-remove-file]').click();await s.idle();
  assert.equal(records.has('7:files'),false);assert.deepEqual(records.get(7),{text:'fourth'});
  type('');await s.idle();assert.equal(records.has(7),false);
  await s.fresh();assert.equal(input().value,'');assert.equal(document.getElementById('design-files').children.length,0);
 });
 for(const failedKey of [7,'7:files'])await t.test('a failed '+failedKey+' write keeps the other stored part and the live draft',async()=>{
  const s=await setup();type('old text');await s.attach('old.txt');
  try {
   storageFaultKey=failedKey;type('new text');await s.attach('new.txt');await s.idle();
   assert.equal(input().value,'new text');assert.match(document.getElementById('design-files').textContent,/new\.txt/);
   assert.equal(records.get(7).text,failedKey===7?'old text':'new text');
   assert.deepEqual(records.get('7:files').files.map(f=>f.name),failedKey===7?['old.txt','new.txt']:['old.txt']);
   await s.draw(8);await s.draw(7);
   assert.equal(input().value,'new text','a failed part dropped the live text');assert.match(document.getElementById('design-files').textContent,/new\.txt/);
  } finally {storageFaultKey=null;}
  if(failedKey===7){type('retry text');await s.idle();}else await s.attach('retry.txt');
  await s.fresh();assert.equal(input().value,failedKey===7?'retry text':'new text');assert.match(document.getElementById('design-files').textContent,/new\.txt/);
 });
 for(const failedKey of [7,'7:files'])await t.test('a rejected send restores both parts even when the '+failedKey+' write fails',async()=>{
  const s=await setup();type('restore text');await s.attach();const pending=s.start();await pending.arrived;await s.idle();
  const id=s.writes[0].payload.request_id;
  try {
   storageFaultKey=failedKey;pending.finish({status:400,error:'복원 실패'});await pending.done;await s.idle();
   assert.equal(input().value,'restore text');assert.match(document.getElementById('design-files').textContent,/note\.txt/);
   assert.ok(records.has('send:7:'+id),'a partial restoration discarded the rejected request');
   if(failedKey===7){assert.equal(records.has(7),false);assert.equal(await records.get('7:files').files[0].blob.text(),'첨부 bytes');}
   else {assert.deepEqual(records.get(7),{text:'restore text'});assert.equal(records.has('7:files'),false);}
   await s.draw(8);await s.draw(7);assert.equal(input().value,'restore text');assert.match(document.getElementById('design-files').textContent,/note\.txt/);
  } finally {storageFaultKey=null;}
 });
 await t.test('a reload whose draft read waits for an in-flight save restores both parts',async()=>{
  const s=await setup();type('saved text');await s.attach('kept.txt');
  const held=holdWrite(op=>op.kind==='put'&&op.key===7);
  type('held text');await held.reached;
  const reloading=s.fresh(false);await flush();
  held.release();await reloading;await s.idle();
  assert.equal(records.get(7).text,'held text','the reload dropped the in-flight text write');
  assert.equal(input().value,'held text');assert.match(document.getElementById('design-files').textContent,/kept\.txt/);
 });
 await t.test('acceptance removes both draft keys before a fresh controller reads them',async()=>{
  const s=await setup();type('sent text');await s.attach();const pending=s.start();await pending.arrived;
  pending.finish({status:200,chat:7,turn:70});await pending.done;await s.idle();
  assert.equal(records.has(7),false);assert.equal(records.has('7:files'),false);
  await s.fresh();assert.equal(input().value,'');assert.equal(document.getElementById('design-files').children.length,0);
 });
 await t.test('failed storage leaves the composer and attachment intact without posting',async()=>{
  const s=await setup();type('저장 실패');await s.attach();storageFault=true;await button().onclick();storageFault=false;
  assert.equal(s.writes.length,0);assert.equal(input().value,'저장 실패');assert.equal(document.getElementById('design-files').children.length,1);assert.match(document.getElementById('design-error').textContent,/storage unavailable/);
 });
 root.replaceChildren();records.clear();location.search='';
});

test('bubble copy reads owned bodies at click time and keeps independent actions',async t=>{
 const deferred=()=>{let resolve,reject;const promise=new Promise((yes,no)=>{resolve=yes;reject=no;});return {promise,resolve,reject};};
 const copy=(kind,id)=>root.querySelectorAll('[data-copy-body]').find(b=>b.dataset.copyBody===kind&&b.dataset.copyId===String(id));
 const input=()=>document.getElementById('design-text');
 const pressCopyKey=async key=>{
  const target=document.activeElement,event={type:'keydown',key,bubbles:true,preventDefault(){this.defaultPrevented=true;}};
  target.dispatchEvent(event);if(!event.defaultPrevented)target.click();await flush();
 };
 const setup=async(turns=[])=>{
  records.clear();root.replaceChildren();location.pathname='/design/7';location.search='?source=alpha';
  const room={chat:{id:7,title:'본문 복사'},turns,drafts:[]},writes=[],values=[],notes=[],errors=[];
  let controller,sendReply,sendArrival,reloadGate;
  const draw=async(id=7,source='alpha')=>{location.pathname=id?'/design/'+id:'/design';location.search='?source='+source;room.chat.id=id;await controller.draw(root,id,'running',()=>true,{source});await controller.chatIdle();};
  controller=D.create(async path=>path==='/api/design'?{chats:[room.chat],projects:[{id:'alpha',name:'현재 프로젝트'},{id:'beta',name:'전달 대상'}]}:path==='/api/settings'?config:path.startsWith('/api/log/')?[]:structuredClone(room),async(path,body)=>{
   writes.push({path,body});if(path==='/design/send'){sendArrival.resolve();return sendReply.promise;}
   if(['/design/queue/now','/design/queue/hold'].includes(path)){const turn=room.turns.find(turn=>turn.id===body.turn);turn.delivery=path.endsWith('/now')?'steer':'queued';return {status:200,turn:turn.id,input:structuredClone(turn)};}
   return {status:200};
  },async()=>{},error=>errors.push(error.message),async()=>{if(reloadGate){const gate=reloadGate;reloadGate=null;gate.arrived.resolve();await gate.release.promise;}return draw(room.chat.id,new URLSearchParams(location.search).get('source'));},()=>{},(text,kind)=>notes.push({text,kind}));
  const setClipboard=fn=>{Object.defineProperty(globalThis,'navigator',{configurable:true,value:{clipboard:fn?{writeText:text=>{values.push(text);return fn(text);}}:undefined}});};
  setClipboard(()=>Promise.resolve());await draw();
  return {room,writes,values,notes,errors,draw,setClipboard,holdReload:()=>{reloadGate={arrived:deferred(),release:deferred()};return reloadGate;},idle:()=>controller.chatIdle(),start:(button=document.getElementById('design-send'))=>{sendReply=deferred();sendArrival=deferred();const done=button.onclick();return {done,arrived:sendArrival.promise,finish:sendReply.resolve};}};
 };
 const priorMedia=window.matchMedia;
 try {
  await t.test('stored raw input, Markdown, review, displayed error and interruption exclude metadata and attachments',async()=>{
   const raw='  **원문** & <태그>\n\n```go\nx := 1\n```\n  ';
   const rows=[
    {id:70,text:raw,answer:raw,delivery:'done',forwardable:true,answered_model:'excluded-model',output:11,answered_at:'2026-10-17T00:00:00Z',attachments:[{id:8,name:'first.png',mime:'image/png',size:8},{id:1,name:'excluded.txt',mime:'text/plain',size:4},{id:9,name:'last.jpg',mime:'image/jpeg',size:9}]},
    {id:71,text:'설계 리뷰 r1 (run 1)',kind:'review',answer:'설계 리뷰 r1: PASS.\n\n**검토 원문**',delivery:'done'},
    {id:72,text:'오류 요청',answer:'숨은 답',error:'표시 오류\n원인',delivery:'done'},
    {id:73,text:'끼어든 글',answer:'  중단 안내\n ',delivery:'steered'},
    {id:74,text:'',delivery:'done',attachments:[{id:2,name:'only.txt',mime:'text/plain',size:1}]},
    {id:75,text:' \n\t ',delivery:'done'}
   ];
   const s=await setup(rows),thread=document.getElementById('design-thread');input().value='작성값';input().selectionStart=1;input().selectionEnd=3;input().selectionDirection='backward';
   thread.scrollTop=60;thread.fire('scroll');const top=thread.scrollTop;
   for(const [kind,id,expected] of [['user',70,raw],['answer',71,rows[1].answer],['answer',72,rows[2].error],['answer',73,rows[3].answer],['user',75,rows[5].text]]){
    const button=copy(kind,id);assert.ok(button,kind+'/'+id);assert.equal(button.getAttribute('aria-label'),'복사');assert.equal(button.dataset.tip,'복사');
    button.querySelector('svg').click();await flush();assert.equal(s.values.at(-1),expected);assert.deepEqual(s.notes.at(-1),{text:'복사됨',kind:'info'});
   }
   const answer=copy('answer',70),meta=root.querySelector('[data-fold="turn:70"]'),clock=meta.querySelector('.design-fold');
   assert.ok(answer);assert.equal(answer.getAttribute('aria-label'),'복사');assert.equal(answer.dataset.tip,'복사');
   const forward=root.querySelector('[data-forward-turn="70"]'),menu=document.getElementById(forward.getAttribute('aria-controls'));
   for(const expanded of [false,true]){
    const before=s.values.length;
    if(expanded)clock.click();
    assert.equal(clock.getAttribute('aria-expanded'),String(expanded));assert.equal(s.values.length,before,'the clock copied instead of toggling metadata');
    forward.click();assert.equal(menu.open,true);assert.equal(clock.getAttribute('aria-expanded'),String(expanded));
    document.activeElement.dispatchEvent({type:'keydown',key:'Escape',bubbles:true,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}});
    assert.equal(menu.open,false);assert.equal(document.activeElement,forward);assert.equal(s.values.length,before,'forwarding menu copied the answer');
    for(const key of [null,'Enter',' ']){
     answer.focus();const count=s.values.length;
     if(key===null){answer.querySelector('svg').click();await flush();}else await pressCopyKey(key);
     assert.equal(s.values.length,count+1);assert.equal(s.values.at(-1),raw);assert.deepEqual(s.notes.at(-1),{text:'복사됨',kind:'info'});
     assert.equal(clock.getAttribute('aria-expanded'),String(expanded),'copy toggled metadata');assert.equal(menu.open,false,'copy opened forwarding');assert.deepEqual(s.writes,[]);
    }
    forward.click();assert.equal(menu.open,true);forward.click();assert.equal(menu.open,false);
    assert.equal(clock.getAttribute('aria-expanded'),String(expanded));assert.equal(s.values.length,before+3,'forwarding menu copied after a copy action');
   }
   assert.equal(copy('user',74),undefined);assert.equal(copy('user',71),undefined);
   assert.equal(input().value,'작성값');assert.equal(input().selectionStart,1);assert.equal(input().selectionEnd,3);assert.equal(input().selectionDirection,'backward');assert.equal(thread.scrollTop,top);assert.deepEqual(s.writes,[]);assert.deepEqual(s.errors,[]);
   const old=copy('answer',70);s.room.turns[0].answer='새 **원문**\n  ';await s.draw();const count=s.values.length;old.click();assert.equal(s.values.length,count);
   copy('answer',70).click();await flush();assert.equal(s.values.length,count+1);assert.equal(s.values.at(-1),'새 **원문**\n  ');
   for(const [kind,key] of [['user','Enter'],['answer',' ']]){
    const button=copy(kind,70);button.focus();s.room.turns[0].answer+=' 갱신';await s.draw();
    assert.notEqual(copy(kind,70),button);assert.ok(document.activeElement===copy(kind,70),kind+' copy focus was lost on replacement');
    const before=s.values.length;await pressCopyKey(key);assert.equal(s.values.length,before+1);assert.equal(s.values.at(-1),kind==='user'?raw:s.room.turns[0].answer);
   }
  });
  await t.test('copy inside a touch queue bubble does not expand or send the queue',async()=>{
   window.matchMedia=query=>({matches:query==='(hover: none), (pointer: coarse)'});
   const s=await setup([{id:70,text:'진행',delivery:'running',run_id:700},{id:71,text:'  대기\n글 ',delivery:'queued',edit_version:1}]);
   const bubble=()=>root.querySelector('[data-queue-bubble="71"]');assert.equal(bubble().getAttribute('aria-expanded'),'false');
   copy('user',71).querySelector('svg').click();await flush();assert.equal(s.values.at(-1),'  대기\n글 ');assert.equal(bubble().getAttribute('aria-expanded'),'false');assert.deepEqual(s.writes,[]);
   copy('user',71).focus();await s.draw();assert.ok(document.activeElement===copy('user',71),'unchanged HTML must keep copy focus, not focus its parent');
   s.room.turns[1].text='수정된 대기 원문';const old=copy('user',71);await s.draw();assert.notEqual(copy('user',71),old);assert.ok(document.activeElement===copy('user',71),'changed queue HTML lost copy focus');
   const before=s.values.length;await pressCopyKey('Enter');assert.equal(s.values.length,before+1);assert.equal(s.values.at(-1),'수정된 대기 원문');assert.equal(bubble().getAttribute('aria-expanded'),'false');assert.deepEqual(s.writes,[]);
   EventSource.all.at(-1).emit('update',1,{events:[{seq:1,request:1,attempt:1,kind:'reply',item:0,op:'begin',text:'별도 후보 원문'}]});
   for(const [kind,id,expected,path] of [['user',71,'수정된 대기 원문','/design/queue/now'],['stream',70,'별도 후보 원문','/design/queue/hold']]){
    copy(kind,id).focus();const writes=s.writes.length,held=s.holdReload(),changing=root.querySelector('[data-queue-action="toggle"]').onclick();await held.arrived.promise;
    try {
     assert.ok(document.activeElement===copy(kind,id),kind+' queue-result repaint lost copy focus before detail reload');
     const before=s.values.length;await pressCopyKey(' ');assert.equal(s.values.length,before+1);assert.equal(s.values.at(-1),expected);assert.equal(bubble().getAttribute('aria-expanded'),'false');
    } finally {held.release.resolve();await changing;}
    assert.ok(document.activeElement===copy(kind,id));assert.equal(s.writes.length,writes+1);assert.equal(s.writes.at(-1).path,path);
   }
   window.matchMedia=priorMedia;
  });
  await t.test('local sending, uncertain and rejected bodies keep copy and status-action focus through replacement',async()=>{
   const s=await setup();input().value='  로컬 **원문**\n ';input().dispatchEvent({type:'input'});
   document.getElementById('design-file-input').onchange({target:{files:[new File(['first bytes'],'first.png',{type:'image/png'}),new File(['bytes'],'local.txt',{type:'text/plain'}),new File(['last bytes'],'last.jpg',{type:'image/jpeg'})],value:''}});await s.idle();
   const pending=s.start();await pending.arrived;const id=s.writes.at(-1).body.request_id;
   input().value='남길 작성값';input().dispatchEvent({type:'input'});await s.idle();const draft=structuredClone(records.get('alpha:7'));
   copy('local',id).focus();copy('local',id).click();await flush();assert.equal(s.values.at(-1),'  로컬 **원문**\n ');assert.equal(s.writes.length,1);
   const old=copy('local',id);pending.finish({status:503,error:'미확인'});await pending.done;await s.idle();assert.notEqual(copy('local',id),old);assert.equal(document.activeElement,copy('local',id));
   copy('local',id).click();await flush();assert.equal(s.values.at(-1),'  로컬 **원문**\n ');assert.equal(s.writes.length,1);
   const action=()=>root.querySelector('[data-local-action="'+id+'"]');action().focus();
   const retry=s.start(action());await retry.arrived;
   assert.equal(document.activeElement.getAttribute('aria-label'),'보내는 중');
   retry.finish({status:400,error:'거절'});await retry.done;await s.idle();
   assert.equal(s.writes.length,2);assert.equal(document.activeElement,action());
   assert.equal(document.activeElement.dataset.localAction,id,'copy must not replace the retry focus');
   copy('local',id).click();await flush();assert.equal(s.values.at(-1),'  로컬 **원문**\n ');assert.equal(s.writes.length,2);assert.equal(root.querySelector('[data-local="'+id+'"]').dataset.state,'rejected');
   assert.equal(input().value,'남길 작성값');assert.deepEqual(records.get('alpha:7'),draft);
  });
  await t.test('candidate order, append, reset and terminal keep click-time raw text',async()=>{
   const s=await setup([{id:70,text:'질문',delivery:'running',run_id:700}]),source=EventSource.all.at(-1);
   let seq=0;const push=events=>{for(const e of events)e.seq=++seq;source.emit('update',seq,{events});};
   const e=(kind,item,op,text,extra={})=>({request:1,attempt:1,kind,item,op,text,...extra});
   assert.equal(copy('stream',70),undefined);
   push([e('commentary',0,'begin','제외할 진행 설명')]);assert.equal(copy('stream',70),undefined);
   push([e('reply',0,'begin',''),e('reply',1,'begin','')]);assert.equal(copy('stream',70),undefined,'empty items must not manufacture a body from joining separators');
   push([e('reply',0,'begin','  **첫 후보**\n '),e('reply',1,'begin','둘째\t ',{truncated:true})]);
   const candidate=copy('stream',70);candidate.focus();s.room.turns[0].text+=' 갱신';await s.draw();
   assert.ok(document.activeElement===copy('stream',70),'reattached candidate lost copy focus');assert.ok(candidate.isConnected);
   const held=deferred();s.setClipboard(()=>held.promise);await pressCopyKey('Enter');
   assert.deepEqual(s.values,['  **첫 후보**\n \n\n둘째\t ']);assert.deepEqual(s.notes,[]);
   push([e('reply',0,'append','추가')]);held.resolve();await flush();assert.equal(s.values[0],'  **첫 후보**\n \n\n둘째\t ');assert.equal(s.notes.length,1);
   s.setClipboard(()=>Promise.resolve());copy('stream',70).click();await flush();assert.equal(s.values.at(-1),'  **첫 후보**\n 추가\n\n둘째\t ');
   push([e('reply',0,'reset')]);copy('stream',70).click();await flush();assert.equal(s.values.at(-1),'둘째\t ');
   const stale=copy('stream',70);push([e('reply',1,'reset')]);assert.equal(copy('stream',70),undefined);const count=s.values.length;stale.click();assert.equal(s.values.length,count);
   source.emit('snapshot',++seq,{items:[e('reply',2,'end','새 후보\n ')]});const ending=deferred();s.setClipboard(()=>ending.promise);copy('stream',70).click();assert.equal(s.values.at(-1),'새 후보\n ');
   s.room.turns[0].answer='저장 **확정**\n ';s.room.turns[0].delivery='done';source.emit('terminal',++seq,{chat:{id:7},turns:[{id:70}]});await flush();
   assert.equal(copy('stream',70),undefined);ending.resolve();await flush();s.setClipboard(()=>Promise.resolve());copy('answer',70).click();await flush();assert.equal(s.values.at(-1),'저장 **확정**\n ');assert.deepEqual(s.errors,[]);assert.deepEqual(s.writes,[]);
  });
  await t.test('new-chat source changes invalidate completion even when the same composer returns to its source',async()=>{
   const s=await setup();await s.draw(0);input().value='새 대화 로컬 글';input().dispatchEvent({type:'input'});const pending=s.start();await pending.arrived;
   const id=s.writes.at(-1).body.request_id,held=deferred(),composer=input();s.setClipboard(()=>held.promise);copy('local',id).click();assert.deepEqual(s.values,['새 대화 로컬 글']);
   await s.draw(0,'beta');await s.draw(0,'alpha');assert.equal(input(),composer);held.resolve();await flush();assert.deepEqual(s.notes,[]);assert.deepEqual(s.errors,[]);
   pending.finish({status:503,error:'미확인'});await pending.done;
  });
  for(const mode of ['missing','reject','throw'])await t.test('clipboard '+mode+' reports failure without success',async()=>{
   const s=await setup([{id:70,text:'글',answer:'답',delivery:'done'}]);
   s.setClipboard(mode==='missing'?null:()=>{if(mode==='throw')throw Error('blocked synchronously');return Promise.reject(Error('permission denied'));});
   copy('answer',70).click();await flush();assert.deepEqual(s.notes,[]);assert.equal(s.errors.length,1);assert.match(s.errors[0],/^본문을 복사하지 못했습니다 · /);assert.match(s.errors[0],mode==='missing'?/navigator\.clipboard\.writeText/:mode==='reject'?/permission denied/:/blocked synchronously/);
  });
  for(const outcome of ['resolve','reject'])await t.test('late '+outcome+' belongs only to the original source and thread',async()=>{
   const s=await setup([{id:70,text:'alpha 글',answer:'alpha 답',delivery:'done'}]),held=deferred();s.setClipboard(()=>held.promise);
   const old=copy('answer',70);old.click();assert.deepEqual(s.values,['alpha 답']);
   s.room.turns[0].answer='beta 답';await s.draw(7,'beta');old.click();assert.deepEqual(s.values,['alpha 답']);
   s.room.turns[0].answer='alpha 새 답';await s.draw();held[outcome](outcome==='reject'?Error('late denial'):undefined);await flush();assert.deepEqual(s.notes,[]);assert.deepEqual(s.errors,[]);
   s.setClipboard(()=>Promise.resolve());copy('answer',70).click();await flush();assert.equal(s.values.at(-1),'alpha 새 답');assert.equal(s.notes.length,1);
  });
 } finally {window.matchMedia=priorMedia;root.replaceChildren();records.clear();location.pathname='/design/7';location.search='';}
});

test('approvals offer allow and deny, then name their operation, authored target and decision',()=>{
 const cases=[
  [{kind:'write',tool:'write_file',path:'/notes/새 메모.md',exists:false},'allow','만들기','새 메모.md','이번 승인'],
  [{kind:'write',tool:'write_file',path:'C:\\notes\\MEMORY.md',exists:true},'allow','덮어쓰기','MEMORY.md','이번 승인'],
  [{kind:'write',tool:'edit_file',path:'/notes/MEMORY.md',exists:true},'allow','고치기','MEMORY.md','이번 승인'],
  [{kind:'write',tool:'delete_file',path:'C:\\notes\\old.md',exists:true},'deny','지우기','old.md','거부'],
  [{kind:'run',argv:['git','show','HEAD:private.md']},'expired','명령','git show','만료 · 실행하지 않음'],
  [{kind:'run',argv:['명령']},'allow','명령','명령','이번 승인'],
  [{kind:'send',tool:'서버.<tool>',input:'not the target'},'deny','MCP','서버.<tool>','거부'],
  [{kind:'send',tool:'forward_chat',input:'not the target'},'allow','MCP','forward_chat','이번 승인']
 ];
 for(const [request,status,kind,target,decision] of cases){
  const section=document.createElement('div');
  section.innerHTML=V.assistantApprovals({asks:[{run:700,request:{seq:1,reason:'파괴적인 행동',...request},status:'pending'}]});
  assert.deepEqual(section.querySelectorAll('[data-assistant-decision]').map(button=>[button.dataset.assistantDecision,button.textContent]),[['allow','승인'],['deny','거부']]);
  assert.doesNotMatch(section.textContent,/항상 허용|curl/);
  assert.equal(section.querySelectorAll('code').length,1);
  section.innerHTML=V.assistantApprovals({asks:[{run:700,request:{seq:1,...request},status}]});
  const results=section.querySelectorAll('[data-ask-result]');assert.equal(results.length,1);
  assert.equal(results[0].tagName,'p');assert.equal(results[0].textContent,`${kind} · ${target} · ${decision}`);
  assert.equal(results[0].querySelector('[data-user]').textContent,target);
  assert.equal(results[0].querySelector('tool'),null,'authored target must be escaped, not parsed as markup');
  assert.equal(section.querySelector('.assistant-ask'),null);
 }
});

test('settings tab exposes shared conversation profile and new-chat scope',()=>{
 const section=document.createElement('div');section.innerHTML=V.settings({...config,accounts:[],retro:{}},'chat');
 assert.equal(section.querySelector('a[href="/settings/chat"]').textContent,'대화');
 assert.equal(section.querySelector('#assistant-settings h2').textContent,'대화');
 assert.match(section.textContent,/프로필.*새 대화 기본 범위.*외부 글 경계.*허락 규칙/s);
 assert.ok(section.querySelector('#assistant-name'));assert.ok(section.querySelector('#assistant-mode'));
 assert.equal(section.querySelector('[data-action="assistant-toggle"]'),null);
});


test('row menus keep their source and focus across refreshes and guard running deletion',async()=>{
 root.replaceChildren();globalThis.window.innerWidth=1024;
 const priorMedia=window.matchMedia,widthQuery={matches:false,addEventListener(type,fn){this.change=fn;}};
 window.matchMedia=pattern=>pattern==='(width < 1000px)'?widthQuery:undefined;
 const narrow=async on=>{window.innerWidth=on?390:1024;widthQuery.matches=on;widthQuery.change();await flush();};
 location.pathname='/design/7';location.search='?source=alpha';
 const room={chat:{id:7,project:'alpha',title:'열린 대화',mode:'sandbox',folders:[],running:false},turns:[],drafts:[]};
 let chats=[room.chat,{id:7,project:'beta',title:'다른 출처',mode:'unrestricted',folders:['/beta'],running:false},{id:9,project:'beta',title:'작업 대화',running:true}];
 const sent=[],moves=[],reads=[],toasts=[];let response={status:200},controller;
 const refresh=()=>controller.draw(root,7,'stopped',()=>true,{source:'alpha'});
 controller=D.create(async path=>{reads.push(path);return path==='/api/design'?{chats:structuredClone(chats)}:path==='/api/settings'?config:structuredClone(room);},async(path,body,source)=>{
  sent.push({path,body,source});
  if(response.status===200&&path==='/design/delete')chats=chats.filter(c=>c.id!==body.chat||c.project!==source);
  return response;
 },async path=>moves.push(path),error=>assert.fail(error.message),refresh,()=>{},(text,kind)=>toasts.push({text,kind}));
 await refresh();await flush();
 const input=document.getElementById('design-text');input.value='작성 중인 글';input.selectionStart=1;input.selectionEnd=4;input.fire('input');
 const row=(project,id=7)=>root.querySelectorAll('[data-chat-menu]').find(b=>b.dataset.project===project&&Number(b.dataset.chatMenu)===id);
 const menu=()=>document.getElementById('design-row-menu');
 const item=action=>menu().querySelector(`[data-chat-action="${action}"]`);
 const confirm=()=>root.querySelector('[data-chat-dialog="dialog-confirm"]');
 const cancel=()=>root.querySelector('[data-chat-dialog="dialog-cancel"]');
 const key=(node,value)=>{let prevented=false;node.onkeydown({key:value,target:document.activeElement||node,preventDefault(){prevented=true;},stopPropagation(){}});assert.equal(prevented,true);};
 const action=name=>{row('beta').click();item(name).click();};
 for(const button of root.querySelectorAll('[data-chat-menu]')){
  const link=button.parentElement.querySelector('a.design-chat');
  assert.ok(link);assert.equal(link.parentElement,button.parentElement);assert.equal(link.querySelector('button'),null);
  assert.equal(button.getAttribute('aria-haspopup'),'menu');assert.equal(button.getAttribute('aria-expanded'),'false');
  assert.equal(button.getAttribute('aria-label'),link.querySelector('strong').textContent+' 대화 메뉴');
  assert.equal(button.dataset.tip,button.getAttribute('aria-label'));
 }
 row('beta').focus();key(row('beta'),'ArrowDown');
 assert.equal(menu().getAttribute('role'),'menu');assert.equal(menu().open,true);
 assert.deepEqual(menu().querySelectorAll('[role=menuitem]').map(n=>n.textContent),['설정','압축','초기화','삭제']);
 assert.equal(document.activeElement,item('scope'));assert.equal(row('beta').getAttribute('aria-expanded'),'true');
 key(menu(),'Escape');assert.equal(menu().open,false);assert.equal(document.activeElement,row('beta'));
 key(row('beta'),'ArrowUp');assert.equal(document.activeElement,item('delete'));
 menu().hidePopover();assert.equal(document.activeElement,row('beta'));
 // Panel ownership applies to top-layer menus on width changes and explicit panel switches alike.
 row('beta').click();assert.equal(menu().open,true);
 await narrow(true);
 const list=root.querySelector('.design-list');
 assert.equal(list.hidden,true);assert.equal(list.inert,true);assert.equal(menu().open,false,'a hidden list kept its top-layer menu open');
 assert.ok(document.activeElement?.checkVisibility());assert.equal(list.contains(document.activeElement),false);
 const beforeHidden=sent.length;
 item('scope').click();item('delete').click();assert.equal(root.querySelector('dialog'),null);assert.equal(sent.length,beforeHidden);
 document.getElementById('design-list-toggle').click();row('beta').click();assert.equal(menu().open,true);
 document.getElementById('design-list-back').click();await flush();
 assert.equal(list.hidden,true);assert.equal(menu().open,false);assert.ok(document.activeElement?.checkVisibility());
 await narrow(false);assert.equal(menu().open,false);assert.equal(input.value,'작성 중인 글');
 action('delete');cancel().click();assert.equal(sent.length,0);assert.equal(document.activeElement,row('beta'));
 action('scope');assert.match(document.getElementById('chat-folders').textContent,/\/beta/);
 assert.equal(document.getElementById('chat-mode').querySelector('[value="unrestricted"]').getAttribute('selected'),'');
 document.getElementById('chat-mode').value='sandbox';document.getElementById('chat-folders').value='/beta-new';
 await confirm().onclick();
 assert.deepEqual(sent.at(-1),{path:'/design/scope',body:{chat:7,mode:'sandbox',folders:['/beta-new']},source:'beta'});
 action('compact');await flush();assert.deepEqual(sent.at(-1),{path:'/design/compact',body:{chat:7},source:'beta'});
 action('reset');await confirm().onclick();assert.deepEqual(sent.at(-1),{path:'/design/reset',body:{chat:7},source:'beta'});
 assert.deepEqual(moves,[]);
 // The opened menu survives a changed list, but its owner and keyboard focus do not move to the new first row.
 row('beta').click();const original=row('beta'),surface=menu(),focused=document.activeElement;
 chats=[chats[2],{...chats[1],title:'갱신된 외부 대화'},chats[0]];
 await refresh();await flush();
 assert.equal(menu(),surface);assert.equal(menu().open,true);assert.equal(document.activeElement,focused);
 assert.equal(original.isConnected,false);assert.equal(row('beta').getAttribute('aria-expanded'),'true');
 key(menu(),'Escape');assert.equal(document.activeElement,row('beta'));
 row('beta').click();
 const beforeDelete=sent.length,listReads=reads.filter(p=>p==='/api/design').length;
 item('delete').click();assert.equal(root.querySelector('dialog').open,true);
 response={status:409,error:'작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.'};
 await confirm().onclick();
 assert.equal(root.querySelector('dialog').open,true);assert.equal(root.querySelector('dialog').querySelector('.error-text').textContent,response.error);
 assert.deepEqual(sent.at(-1),{path:'/design/delete',body:{chat:7},source:'beta'});assert.equal(confirm().disabled,false);
 const failedDialog=root.querySelector('dialog');
 chats=chats.map(c=>c.project==='beta'&&c.id===7?{...c,title:'확인 중 갱신'}:c);await refresh();await flush();
 assert.equal(root.querySelector('dialog'),failedDialog);assert.equal(failedDialog.open,true);
 response={status:200};await confirm().onclick();await flush();
 assert.equal(sent.length,beforeDelete+2);assert.deepEqual(sent.at(-1),{path:'/design/delete',body:{chat:7},source:'beta'});
 assert.deepEqual(moves,[]);assert.equal(row('beta'),undefined);assert.ok(reads.filter(p=>p==='/api/design').length>listReads);
 assert.equal(document.activeElement,root.querySelector('.design-list').querySelector('a.active'),'a deleted row returns focus to the list target');
 assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'작성 중인 글');assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,4);
 // A running row remains clickable only to explain why deletion is unavailable.
 const note='작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.',beforeGuard=sent.length;
 row('beta',9).click();
 assert.equal(item('delete').getAttribute('aria-disabled'),'true');assert.equal(item('delete').getAttribute('title'),note);assert.equal(item('delete').getAttribute('aria-description'),note);assert.equal(item('delete').dataset.tip,note);
 item('delete').click();assert.equal(root.querySelector('dialog'),null);assert.equal(sent.length,beforeGuard);assert.deepEqual(toasts.at(-1),{text:note,kind:'info'});
 // Even a menu opened while idle uses the latest list row when the action is invoked.
 room.chat.running=false;await refresh();row('alpha').click();room.chat.running=true;await refresh();
 assert.equal(item('delete').getAttribute('aria-disabled'),'true');item('delete').click();assert.equal(sent.length,beforeGuard);assert.equal(root.querySelector('dialog'),null);
 const head=document.getElementById('design-chat-menu');head.showPopover();const headDelete=head.querySelector('[data-chat-action="delete"]');
 assert.equal(headDelete.getAttribute('aria-disabled'),'true');assert.equal(headDelete.getAttribute('title'),note);assert.equal(headDelete.getAttribute('aria-description'),note);assert.equal(headDelete.dataset.tip,note);
 headDelete.click();assert.equal(sent.length,beforeGuard);assert.equal(root.querySelector('dialog'),null);assert.deepEqual(toasts.at(-1),{text:note,kind:'info'});
 room.chat.running=false;await refresh();row('alpha').click();assert.notEqual(item('delete').getAttribute('aria-disabled'),'true');item('delete').click();await confirm().onclick();
 assert.deepEqual(sent.at(-1),{path:'/design/delete',body:{chat:7},source:'alpha'});assert.deepEqual(moves,['/design']);
 location.search='';window.matchMedia=priorMedia;
});
