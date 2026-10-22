import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {test} from 'node:test';
import {root} from './rows_dom.mjs';
const read=name=>readFile(new URL('console/'+name,import.meta.url),'utf8');
const url=s=>'data:text/javascript;base64,'+Buffer.from(s).toString('base64');
const graph=url(await read('graph.js')),table=url(await read('table.js'));
const views=url((await read('views.js')).replace("'./graph.js'",JSON.stringify(graph)).replace("'./table.js'",JSON.stringify(table)));
const V=await import(views);
const D=await import(url((await read('design.js')).replace("'/static/views.js'",JSON.stringify(views))));
const proto=Object.getPrototypeOf(document.createElement('div'));
proto.showModal=function(){this.open=true;};
proto.showPopover=function(){if(!this.open){this.open=true;this.ontoggle?.({newState:'open'});}};
proto.hidePopover=function(){if(this.open){this.open=false;this.ontoggle?.({newState:'closed'});}};
globalThis.window={innerWidth:1024,innerHeight:768};
const bounds=proto.getBoundingClientRect;proto.getBoundingClientRect=function(){return {...bounds.call(this),right:900,height:120,width:180};};
proto.close=function(){this.open=false;this.fire('close');};
document.body=root;
const flush=async()=>{for(let i=0;i<8;i++)await Promise.resolve();};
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
 assert.match(root.querySelector('.design-list').textContent,/Telegram/);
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
 assert.deepEqual(root.querySelectorAll('[data-chat-action]').map(n=>n.textContent),['설정','압축','초기화','삭제']);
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
 // Registration belongs to the displayed PASS revision, not the first draft.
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
 reply={status:200,goal:'two',warning:'issue 동기화 실패'};
 await document.getElementById('design-register').onclick();await flush();
 assert.equal(root.querySelector('[data-draft-id="two"]'),null,'registration must re-read and remove the ready draft');
 assert.equal(document.getElementById('design-register'),null);
 assert.deepEqual(notices,[{text:'Goal two를 등록했습니다. issue 동기화 실패',kind:'info'}]);
 reply={status:200};
 const action=name=>root.querySelector(`[data-chat-action="${name}"]`).onclick();
 const confirm=()=>root.querySelector('[data-chat-dialog="dialog-confirm"]');
 const cancel=()=>root.querySelector('[data-chat-dialog="dialog-cancel"]');
 action('scope');document.getElementById('chat-mode').value='unrestricted';document.getElementById('chat-folders').value='/first\n/second';
 reply={status:400,error:'invalid folder'};await confirm().onclick();
 assert.match(root.querySelector('dialog').querySelector('.error-text').textContent,/invalid folder/);
 assert.equal(document.getElementById('chat-folders').value,'/first\n/second');
 reply={status:200};await confirm().onclick();
 assert.deepEqual(calls.at(-1),{path:'/design/scope',body:{chat:7,mode:'unrestricted',folders:['/first','/second']}});
 action('compact');await flush();assert.equal(calls.at(-1).path,'/design/compact');
 action('reset');await confirm().onclick();assert.equal(calls.at(-1).path,'/design/reset');
 const before=calls.length;action('delete');cancel().onclick();assert.equal(calls.length,before);
 action('delete');await confirm().onclick();assert.equal(calls.at(-1).path,'/design/delete');assert.deepEqual(navigation,['/design']);
});

test('narrow screen shows the list and the draft one at a time',async()=>{
 globalThis.window.innerWidth=390;
 const list=()=>root.querySelector('.design-list'),body=()=>root.querySelector('.design-conversation'),draft=()=>root.querySelector('.design-draft');
 const btn=id=>document.getElementById(id);
 await draw();await flush();
 // The body is the only open pane; the other two keep their DOM but take no press.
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
 // Returning to the body lands on the live composer it still holds.
 btn('design-list-back').onclick();await flush();
 assert.equal(body().hidden,false);assert.equal(list().hidden,true);
 assert.equal(document.activeElement,btn('design-list-toggle'));
 assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'쓰던 글');assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);
 // The list keeps the place it showed before the body covered it.
 btn('design-list-toggle').onclick();
 assert.equal(list().scrollTop,57);
 btn('design-list-back').onclick();await flush();
 // The draft covers the body and returns to the same composer and selection.
 btn('design-draft-toggle').onclick();await flush();
 assert.equal(draft().hidden,false);assert.equal(draft().inert,false);assert.equal(body().hidden,true);assert.equal(list().hidden,true);
 assert.match(draft().textContent,/첫 본문/);
 btn('design-draft-toggle').onclick();await flush();
 assert.equal(draft().hidden,true);assert.equal(body().hidden,false);assert.equal(document.activeElement,btn('design-draft-toggle'));
 assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'쓰던 글');assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);
 // A wider screen returns to three columns: the list and the stored draft reopen.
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
 // Read an older message, so the position is an anchor rather than the bottom.
 thread.scrollTop=60;thread.fire('scroll');
 assert.ok(thread.scrollTop>0,'the long chat did not scroll away from the bottom');
 assert.match(thread.textContent,/Long answer 0/);
 const list=root.querySelector('.design-list'),body=root.querySelector('.design-conversation');
 document.getElementById('design-list-toggle').onclick();await flush();
 assert.equal(body.hidden,true,'the list did not cover the body');
 assert.equal(thread.scrollTop,0,'a hidden body kept an offset the browser would drop');
 // Choosing the chat that is already open returns to the body without remeasuring it.
 list.querySelectorAll('a').find(a=>a.getAttribute('href')==='/design/7').onclick({button:0});
 await draw(7);await flush();
 assert.equal(body.hidden,false,'choosing the open chat did not return to the body');
 assert.equal(document.getElementById('design-thread'),thread,'the covered body was replaced instead of being kept');
 assert.ok(thread.scrollTop>0,'choosing the open chat lost the reading position');
 assert.match(thread.textContent,/Long answer 0/,'the restored position no longer shows the message being read');
 globalThis.window.innerWidth=1024;
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done'}];detail.chat.title='한 대화';
});

// A browser element reaches its parent only through parentElement/parentNode, so
// replace the fixture's nonstandard `.parent` shorthand with the standard pair.
const onlyStandardParents=node=>{const parent=node.parent;Object.defineProperty(node,'parent',{value:undefined,configurable:true});Object.defineProperty(node,'parentElement',{value:parent,configurable:true});Object.defineProperty(node,'parentNode',{value:parent,configurable:true});};
test('narrow folds hide and keep the model, usage and turn detail without posting',async()=>{
 globalThis.window.innerWidth=390;
 // A turn's own model/token detail and the chat's accumulated usage are read
 // from their folds, while the model tools fold the secondary composer controls.
 const usage={uncached:10,cached:2,output:3};
 detail.chat.title='접기 대화';Object.assign(detail.chat,usage);
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done',answered_model:'gpt-6.1-sol',usage:{uncached:4,cached:0,output:2},created_at:'2026-10-17T00:00:00Z',answered_at:'2026-10-17T00:00:10Z'}];
 const before=calls.length;
 await draw();await flush();
 const folds=()=>[...root.querySelectorAll('[data-fold]')];
 const trigger=key=>folds().find(n=>n.dataset.fold===key)?.designFold;
 const folded=node=>node.getAttribute('data-folded')!==undefined;
 assert.deepEqual(folds().map(n=>n.dataset.fold).sort(),['model','turn:1','usage:7'],'the secondary blocks are the model tools, the chat usage and each turn detail');
 // Every narrow fold starts closed, so the body keeps the space it needs.
 for(const node of folds())assert.ok(folded(node),node.dataset.fold+' was not folded');
 for(const node of folds())assert.equal(trigger(node.dataset.fold).getAttribute('aria-expanded'),'false');
 assert.match(trigger('model').textContent,/모델 · gpt-6\.1-sol/,'the closed model fold did not name the current model');
 assert.match(trigger('model').querySelector('.chevron').className,/folded/,'a closed fold did not show its chevron turned down');
 // The turn's own answer time is not secondary: it stays readable while folded.
 const answer=root.querySelector('[data-message="1:answer"]');
 const keep=answer.querySelector('[data-fold-keep]');
 assert.ok(keep&&keep.textContent.trim(),'the answer time disappeared with the turn detail');
 assert.equal(keep.parentElement.getAttribute('data-folded'),'','the answer time shares the folded block');
 assert.equal(answer.querySelector('[data-fold]').getAttribute('data-folded'),'','the turn detail was not folded');
 // Sending, stopping and the delivery choice stay visible: never inside a fold.
 for(const id of ['design-text','design-send','design-stop','design-queue-mode','design-steer-mode','design-attach'])
  assert.equal(document.getElementById(id).closest?.('[data-fold]')??null,null,id+' was folded away');
 assert.equal(calls.length,before,'folding a block posted something');
 // Opening the model tools shows the existing controls again and stores no choice.
 trigger('model').onclick();
 assert.equal(folded(root.querySelector('#design-model-tools')),false);
 assert.equal(trigger('model').getAttribute('aria-expanded'),'true');
 assert.ok(document.getElementById('design-model'));
 assert.equal(localStorage.getItem('theora.design.model.tools'),null,'a fold was written to storage');
 assert.equal(calls.length,before,'opening the model fold posted a model change');
 // The fold and the composer text survive an SSE redraw of the same chat.
 const input=document.getElementById('design-text');input.value='쓰던 글';input.selectionStart=1;input.selectionEnd=3;
 await draw();await flush();
 assert.equal(folded(root.querySelector('#design-model-tools')),false,'a redraw closed the model fold the person opened');
 assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'쓰던 글');
 assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);
 // A redraw that really replaces the heading and message DOM keeps the fold the
 // person is using and moves focus to the trigger that replaced it (§3.2).
 const usageFold=()=>root.querySelector('.design-heading [data-fold]');
 assert.ok(usageFold(),'the heading offers no usage fold');
 root.querySelector('.design-heading [data-fold]').designFold.focus();
 const firstUsageButton=root.querySelector('.design-heading [data-fold]').designFold;
 trigger('usage:7').onclick();
 assert.equal(folded(usageFold()),false,'opening the usage fold did not show it');
 root.querySelector('.design-heading [data-fold]').designFold.focus();
 // A real element has no `.parent` field; only parentElement/parentNode walk up.
 // The fixture keeps `.parent`, so hide it on the focused trigger to prove the
 // production walk uses the standard accessors.
 onlyStandardParents(document.activeElement);
 Object.assign(detail.chat,{uncached:99,cached:0,output:1});
 await draw();await flush();
 assert.notEqual(root.querySelector('.design-heading [data-fold]').designFold,firstUsageButton,'the heading was not rebuilt, so this does not exercise focus restoration');
 assert.equal(folded(root.querySelector('.design-heading [data-fold]')),false,'a redraw closed the usage fold the person opened');
 assert.equal(document.activeElement,root.querySelector('.design-heading [data-fold]').designFold,'a redraw lost focus to a replaced usage trigger');
 Object.assign(detail.chat,usage);
 // The same holds for a turn detail the redraw rebuilds.
 trigger('turn:1').onclick();
 const firstTurnButton=trigger('turn:1');
 firstTurnButton.focus();
 onlyStandardParents(firstTurnButton);
 detail.turns[0].answer='안녕, 다시';
 await draw();await flush();
 assert.notEqual(trigger('turn:1'),firstTurnButton,'the turn was not rebuilt, so this does not exercise focus restoration');
 assert.equal(folded(root.querySelector('[data-fold="turn:1"]')),false,'a redraw closed the turn fold the person opened');
 assert.equal(document.activeElement,trigger('turn:1'),'a redraw lost focus to a replaced turn trigger');
 // A running turn keeps its stop target: the trigger stays outside every fold and
 // the stop POST still names that turn, not a folded-away control.
 detail.turns=[{id:1,text:'hello',answer:'',delivery:'running',run_id:'r1',created_at:'2026-10-17T00:00:00Z'}];
 await draw();await flush();
 const stop=document.getElementById('design-stop');
 assert.ok(stop&&!stop.hidden,'a running turn offered no stop');
 assert.equal(stop.closest?.('[data-fold]')??null,null,'stop was folded away');
 const marks=calls.length;stop.onclick();await flush();
 assert.deepEqual(calls.slice(marks).map(c=>[c.path,c.body]),[['/design/stop',{chat:7,turn:1}]],'the fold changed the stop target');
 // A turn the redraw removed leaves nothing to reopen later.
 const kept=trigger('model');
 detail.turns=[];await draw();await flush();
 assert.equal(trigger('turn:1'),undefined);
 assert.equal(root.querySelector('[data-fold="turn:1"]'),null);
 assert.equal(folded(root.querySelector('#design-model-tools')),false);
 // A wide screen shows every block and offers no fold trigger at all.
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done',answered_model:'gpt-6.1-sol',created_at:'2026-10-17T00:00:00Z',answered_at:'2026-10-17T00:00:10Z'}];
 globalThis.window.innerWidth=1024;
 await draw();await flush();
 for(const node of folds())assert.equal(folded(node),false,'a wide screen folded '+node.dataset.fold);
 assert.deepEqual(folds().map(n=>n.designFold).filter(Boolean),[],'a wide screen kept a fold trigger');
 assert.equal(kept.isConnected,false,'a stale trigger stayed in the document');
 // The answer time and detail stay one line, as they were before the fold.
 const wideAnswer=root.querySelector('[data-message="1:answer"]');
 const wideLine=wideAnswer.children.filter(n=>n.tagName==='small');
 assert.equal(wideLine.length,1,'a wide screen split the answer time from its detail');
 assert.match(wideLine[0].textContent,/\d\d:\d\d · gpt-6\.1-sol · 소요/,'the wide line lost its time or detail order');
 detail.chat.usage=undefined;detail.chat.uncached=undefined;detail.chat.cached=undefined;detail.chat.output=undefined;detail.chat.title='한 대화';
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done'}];
});

test('settings tab exposes shared conversation profile and new-chat scope',()=>{
 const section=document.createElement('div');section.innerHTML=V.settings({...config,accounts:[],telegram:{},retro:{}},'chat');
 assert.equal(section.querySelector('a[href="/settings/chat"]').textContent,'대화');
 assert.equal(section.querySelector('#assistant-settings h2').textContent,'대화');
 assert.match(section.textContent,/프로필.*새 대화 기본 범위.*외부 글 경계.*허락 규칙/s);
 assert.ok(section.querySelector('#assistant-name'));assert.ok(section.querySelector('#assistant-mode'));
 assert.equal(section.querySelector('[data-action="assistant-toggle"]'),null);
});
