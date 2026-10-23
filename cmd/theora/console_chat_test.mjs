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
 const action=name=>{document.getElementById('design-chat-menu').showPopover();root.querySelector(`[data-chat-action="${name}"]`).onclick();};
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
 root.querySelector('[data-chat-action="compact"]').onclick();await flush();assert.equal(calls.length,before,'a closed chat menu accepted an action');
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
test('narrow folds hide and keep the model, usage and turn detail without posting',async()=>{
 globalThis.window.innerWidth=390;
 const usage={uncached:10,cached:2,output:3};
 detail.chat.title='접기 대화';Object.assign(detail.chat,usage);
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done',answered_model:'gpt-6.1-sol',usage:{uncached:4,cached:0,output:2},created_at:'2026-10-17T00:00:00Z',answered_at:'2026-10-17T00:00:10Z'}];
 const before=calls.length;
 await draw();await flush();
 const folds=()=>[...root.querySelectorAll('[data-fold]')];
 const trigger=key=>folds().find(n=>n.dataset.fold===key)?.designFold;
 const folded=node=>node.getAttribute('data-folded')!==undefined;
 assert.deepEqual(folds().map(n=>n.dataset.fold).sort(),['model','turn:1','usage:7'],'the secondary blocks are the model tools, the chat usage and each turn detail');
 for(const node of folds())assert.ok(folded(node),node.dataset.fold+' was not folded');
 for(const node of folds())assert.equal(trigger(node.dataset.fold).getAttribute('aria-expanded'),'false');
 assert.match(trigger('model').textContent,/모델 · gpt-6\.1-sol/,'the closed model fold did not name the current model');
 assert.match(trigger('model').querySelector('.chevron').className,/folded/,'a closed fold did not show its chevron turned down');
 const answer=root.querySelector('[data-message="1:answer"]');
 const keep=answer.querySelector('[data-fold-keep]');
 assert.ok(keep&&keep.textContent.trim(),'the answer time disappeared with the turn detail');
 assert.equal(keep.parentElement.getAttribute('data-folded'),'','the answer time shares the folded block');
 assert.equal(answer.querySelector('[data-fold]').getAttribute('data-folded'),'','the turn detail was not folded');
 for(const id of ['design-text','design-send','design-stop','design-queue-mode','design-steer-mode','design-attach'])
  assert.equal(document.getElementById(id).closest?.('[data-fold]')??null,null,id+' was folded away');
 assert.equal(calls.length,before,'folding a block posted something');
 trigger('model').onclick();
 assert.equal(folded(root.querySelector('#design-model-tools')),false);
 assert.equal(trigger('model').getAttribute('aria-expanded'),'true');
 assert.ok(document.getElementById('design-model'));
 assert.equal(localStorage.getItem('theora.design.model.tools'),null,'a fold was written to storage');
 assert.equal(calls.length,before,'opening the model fold posted a model change');
 const input=document.getElementById('design-text');input.value='쓰던 글';input.selectionStart=1;input.selectionEnd=3;
 await draw();await flush();
 assert.equal(folded(root.querySelector('#design-model-tools')),false,'a redraw closed the model fold the person opened');
 assert.equal(document.getElementById('design-text'),input);assert.equal(input.value,'쓰던 글');
 assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,3);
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
 const stop=document.getElementById('design-stop');
 assert.ok(stop&&!stop.hidden,'a running turn offered no stop');
 assert.equal(stop.closest?.('[data-fold]')??null,null,'stop was folded away');
 const marks=calls.length;stop.onclick();await flush();
 assert.deepEqual(calls.slice(marks).map(c=>[c.path,c.body]),[['/design/stop',{chat:7,turn:1}]],'the fold changed the stop target');
 const kept=trigger('model');
 detail.turns=[];await draw();await flush();
 assert.equal(trigger('turn:1'),undefined);
 assert.equal(root.querySelector('[data-fold="turn:1"]'),null);
 assert.equal(folded(root.querySelector('#design-model-tools')),false);
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done',answered_model:'gpt-6.1-sol',created_at:'2026-10-17T00:00:00Z',answered_at:'2026-10-17T00:00:10Z'}];
 globalThis.window.innerWidth=1024;
 await draw();await flush();
 for(const node of folds())assert.equal(folded(node),false,'a wide screen folded '+node.dataset.fold);
 assert.deepEqual(folds().map(n=>n.designFold).filter(Boolean),[],'a wide screen kept a fold trigger');
 assert.equal(kept.isConnected,false,'a stale trigger stayed in the document');
 const wideAnswer=root.querySelector('[data-message="1:answer"]');
 const wideLine=wideAnswer.children.filter(n=>n.tagName==='small');
 assert.equal(wideLine.length,1,'a wide screen split the answer time from its detail');
 assert.match(wideLine[0].textContent,/\d\d:\d\d · gpt-6\.1-sol · 소요/,'the wide line lost its time or detail order');
 detail.chat.usage=undefined;detail.chat.uncached=undefined;detail.chat.cached=undefined;detail.chat.output=undefined;detail.chat.title='한 대화';
 detail.turns=[{id:1,text:'hello',answer:'안녕',delivery:'done'}];
});

test('model popover keeps its search and delegates pointer and keyboard selections',async()=>{
 V.setProviderSource(()=>[{id:'codex',name:'Codex',connected:true}]);
 config.models.codex=[{id:'gpt-6.1-sol'},{id:'sol-mini'}];
 reply={status:200};await draw();await flush();
 const button=document.getElementById('design-model'),menu=document.getElementById('design-model-menu'),search=document.getElementById('design-model-search');
 const click=target=>{const event={target};for(let node=target;node;node=node.parentElement)node.onclick?.(event);};
 const key=(value)=>{let prevented=false,stopped=false;search.onkeydown({key:value,isComposing:false,preventDefault(){prevented=true;},stopPropagation(){stopped=true;}});return {prevented,stopped};};
 const before=calls.length,measurements=[];
 // Measurement consumes the rendered options, with a taller box as real choices are inserted.
 const bounds=menu.getBoundingClientRect,anchor=button.getBoundingClientRect;
 button.getBoundingClientRect=()=>({left:700,right:880,top:720,bottom:748,width:180,height:28});
 menu.getBoundingClientRect=()=>{const choices=menu.querySelectorAll('[role=option]').map(n=>n.dataset.value);measurements.push(choices);const height=44+choices.length*44;return {left:0,right:300,top:0,bottom:height,width:300,height};};
 const measuredChoices=()=>assert.deepEqual(measurements.at(-1),menu.querySelectorAll('[role=option]').map(n=>n.dataset.value),'placement did not consume the current rendered choices');
 button.onkeydown({key:'ArrowDown',preventDefault(){}});measuredChoices();
 assert.equal(menu.matches(':popover-open'),true,'the model choices did not enter the native top layer');
 assert.equal(document.activeElement,search);
 search.value='sol';search.selectionStart=1;search.selectionEnd=3;search.oninput();
 assert.equal(menu.querySelectorAll('[role=option]').length,2);
 key('End');const active=search.getAttribute('aria-activedescendant');
 assert.equal(document.getElementById(active)?.dataset.value,'codex:sol-mini','End did not activate the last searchable choice');
 assert.deepEqual(key('Escape'),{prevented:true,stopped:true},'the inner model menu did not consume Escape');
 assert.equal(menu.matches(':popover-open'),false);assert.equal(button.getAttribute('aria-expanded'),'false');assert.equal(document.activeElement,button);
 key('Enter');click(menu.querySelector('.menu-label'));await flush();assert.equal(calls.length,before,'closed choices accepted a key or pointer action');
 button.onclick();measuredChoices();search.value='sol-mini';search.oninput();measuredChoices();
 key('Escape');button.onclick();assert.equal(search.value,'');measuredChoices();
 search.value='sol-mini';search.oninput();measuredChoices();key('Enter');await flush();
 assert.deepEqual(calls.at(-1),{path:'/design/model',body:{chat:7,model:{provider:'codex',model:'sol-mini',effort:'high',service_tier:'',context_tokens:0}}});
 assert.equal(document.activeElement,button);assert.equal(menu.matches(':popover-open'),false);
 button.onclick();search.value='gpt-6.1-sol';search.oninput();click(menu.querySelector('.menu-label'));await flush();
 assert.equal(calls.at(-1).body.model.model,'gpt-6.1-sol','a click on the rendered option label missed delegated selection');
 button.onclick();menu.hidePopover();assert.equal(document.activeElement,button,'outside dismissal lost the trigger');assert.equal(menu.hidden,true);
 // Native toggle notifications arrive after the visibility change and can be coalesced over a quick reopen.
 menu.showPopover=function(){this.open=true;queueMicrotask(()=>this.ontoggle?.({newState:this.open?'open':'closed'}));};
 menu.hidePopover=function(){this.open=false;queueMicrotask(()=>this.ontoggle?.({newState:this.open?'open':'closed'}));};
 button.onclick();menu.hidePopover();button.onclick();await flush();
 assert.equal(menu.matches(':popover-open'),true);assert.equal(menu.hidden,false);assert.equal(document.activeElement,search);
 menu.hidePopover();await flush();assert.equal(menu.hidden,true);assert.equal(document.activeElement,button);
 menu.getBoundingClientRect=bounds;button.getBoundingClientRect=anchor;
 globalThis.window.innerWidth=1024;globalThis.window.innerHeight=768;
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
  const input=()=>document.getElementById('design-text'),note=()=>document.getElementById('design-delivery-note');
  const key=(timeStamp,fields={},target=input())=>{
   const event={key:'Escape',timeStamp,repeat:false,defaultPrevented:false,isComposing:false,target,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;},...fields};
   for(let node=target;node;node=node.parentElement){node.onkeydown?.(event);node.fire('keydown',event);if(event.stopped)break;}
  };
  const hint=()=>{assert.equal(note().getAttribute('role'),'status');assert.equal(note().textContent,'한 번 더 누르면 중지');assert.ok(note().checkVisibility());};
  const quiet=()=>{assert.notEqual(note().textContent,'한 번 더 누르면 중지');assert.equal(writes.filter(w=>w.path==='/design/stop').length,0);};
  return {room,writes,render,input,note,key,hint,quiet,holdSend};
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

test('shell viewport listeners keep an open chat model search and failed scope form',async()=>{
 const F=await import('./console_dom_fixture.mjs'),previousDocument=globalThis.document;
 globalThis.document=F.document;
 const p=F.Element.prototype;
 p.toggleAttribute=function(name,on){on??=!this.hasAttribute(name);on?this.setAttribute(name,''):this.removeAttribute(name);};
 p.removeEventListener=function(type,fn){this.handlers[type]=(this.handlers[type]||[]).filter(f=>f!==fn);};
 Object.defineProperty(p,'disabled',{configurable:true,get(){return this.hasAttribute('disabled');},set(on){this.toggleAttribute('disabled',on);}});
 const room=structuredClone(detail);
 F.apiOverrides.set('/api/design',{chats:[room.chat]});F.apiOverrides.set('/api/design/7',room);F.apiOverrides.set('/api/settings',config);
 F.mediaChange('(hover: none), (pointer: coarse)',true);F.mediaChange('(width < 689px)',true);F.mediaChange('(width < 1000px)',true);
 F.run(`
  ResizeObserver.prototype.disconnect=function(){};MutationObserver.prototype.disconnect=function(){};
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
  const $=F.$,formRoot=$('content');
  $('design-model-tools').designFold.onclick();
  const button=$('design-model'),menu=$('design-model-menu'),search=$('design-model-search'),input=$('design-text');
  const key=value=>search.onkeydown({key:value,isComposing:false,preventDefault(){},stopPropagation(){}});
  button.click();assert.equal(menu.matches(':popover-open'),true);
  search.value='sol';search.selectionStart=1;search.selectionEnd=3;search.oninput();key('End');
  const active=search.getAttribute('aria-activedescendant');
  assert.equal($(active).dataset.value,'codex:sol-mini');assert.equal(F.document.activeElement,search);
  input.value='작성 중';input.selectionStart=1;input.selectionEnd=2;
  const before=F.writes.length,reads=F.requests.length;
  const composerKept=()=>{assert.equal($('design-text'),input);assert.equal(input.value,'작성 중');assert.equal(input.selectionStart,1);assert.equal(input.selectionEnd,2);};
  for(const event of ['resize','scroll']){
   Object.assign(F.viewport,event==='resize'?{height:420}:{offsetTop:60});F.viewportEvent(event);await F.flush();
   assert.equal(F.run('location.pathname'),'/design/7');assert.equal($('design-model-menu'),menu);assert.equal(menu.matches(':popover-open'),true);
   assert.equal($('design-model-search'),search);assert.equal(search.value,'sol');assert.equal(search.selectionStart,1);assert.equal(search.selectionEnd,3);
   assert.equal(search.getAttribute('aria-activedescendant'),active);assert.equal(F.document.activeElement,search);composerKept();
   assert.equal(F.writes.length,before);assert.equal(F.requests.length,reads);
  }
  key('Enter');await F.flush();
  assert.deepEqual(JSON.parse(F.writes.at(-1).options.body),{chat:7,model:{provider:'codex',model:'sol-mini',effort:'high',service_tier:'',context_tokens:0}});
  assert.equal(F.writes.at(-1).url.pathname,'/design/model');assert.equal(menu.matches(':popover-open'),false);assert.equal(F.document.activeElement,button);
  $('design-menu-button').onkeydown({key:'ArrowDown',preventDefault(){}});
  formRoot.querySelector('[data-chat-action="scope"]').click();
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
 } finally {globalThis.document=previousDocument;}
});

test('settings tab exposes shared conversation profile and new-chat scope',()=>{
 const section=document.createElement('div');section.innerHTML=V.settings({...config,accounts:[],telegram:{},retro:{}},'chat');
 assert.equal(section.querySelector('a[href="/settings/chat"]').textContent,'대화');
 assert.equal(section.querySelector('#assistant-settings h2').textContent,'대화');
 assert.match(section.textContent,/프로필.*새 대화 기본 범위.*외부 글 경계.*허락 규칙/s);
 assert.ok(section.querySelector('#assistant-name'));assert.ok(section.querySelector('#assistant-mode'));
 assert.equal(section.querySelector('[data-action="assistant-toggle"]'),null);
});
