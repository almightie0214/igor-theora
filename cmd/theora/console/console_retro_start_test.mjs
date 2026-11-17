import assert from 'node:assert/strict';
import {boot,flush,push,$,document,Element,context,response,requests,writes,snapshot,sourceInboxes,location,dispatch} from './console_dom_fixture.mjs';

// Reflect disabled controls and suppress their clicks as a browser does.
Object.defineProperty(Element.prototype,'disabled',{get(){return this.hasAttribute('disabled');},set(on){this.toggleAttribute('disabled',on);}});
const nativeClick=Element.prototype.click;
Element.prototype.click=function(){if(!this.disabled)nativeClick.call(this);};
const reviewer={provider:'codex',model:'A',effort:'xhigh',service_tier:'priority',context_tokens:999999};
const settings={roles:{reviewer:[reviewer],implementer:[{provider:'claude',model:'B',effort:'xhigh'}]},models_shown:['claude:B','claude:C'],models:{codex:[{id:'A',reasoning_efforts:['low','high','xhigh']}],claude:[{id:'B',reasoning_efforts:['low','high']},{id:'C',reasoning_efforts:['low','high']}]}};
const card={kind:'retro',id:'same-card',key:'retro-key',title:'retro title',text:'card description'};
const originals=new Map();
const encoded=text=>Buffer.from(text).toString('base64');
let sendStatus=200,settingsStatus=200,cardStatus=200,holdSettings=false,releaseSettings,holdCard=false,releaseCard,holdSend=false,releaseSend;
const cardReads=()=>requests.filter(path=>path.startsWith('/api/retro-card/'));
const sends=()=>writes.filter(w=>w.url.pathname==='/design/send');
const action=name=>document.querySelector(`[data-action="retro-start-${name}"]`);
const model=()=>$('retro-start-model');
const effort=()=>$('retro-start-effort').querySelector('input[name="effort"]');
const shownEffort=()=>$('retro-start-effort').querySelector('output').textContent;
const error=()=>$('retro-start-error').textContent;
const jsonBody=()=>JSON.parse(sends().at(-1).options.body);
const reply=(status,data)=>({...response(data),status,ok:status===200});

async function start(source='A',initial=reviewer) {
 requests.length=0;writes.length=0;sendStatus=200;settingsStatus=200;cardStatus=200;holdSettings=false;holdCard=false;holdSend=false;
 snapshot.inbox=[{...card}];sourceInboxes.set('B',[{...card}]);
 originals.set('A',encoded('Alpha original'));originals.set('B',encoded('Beta original'));
 snapshot.providers=[{id:'codex',name:'Codex',connected:true},{id:'claude',name:'Claude',connected:true}];
 boot('http://fixture.invalid/tasks');await flush();
 const fetchBase=context.fetch;
 context.fetch=async(path,options={})=>{
  const url=new URL(path,location);
  if(url.pathname==='/api/settings'){
   requests.push(url.pathname+url.search);
   if(holdSettings)await new Promise(resolve=>releaseSettings=resolve);
   return reply(settingsStatus,settingsStatus===200?structuredClone(settings):{error:'settings unavailable'});
  }
  if(url.pathname.startsWith('/api/retro-card/')){
   requests.push(url.pathname+url.search);
   assert.equal(options.method||'GET','GET');
   if(holdCard)await new Promise(resolve=>releaseCard=resolve);
   return reply(cardStatus,cardStatus===200?{id:decodeURIComponent(url.pathname.slice('/api/retro-card/'.length)),source:originals.get(url.searchParams.get('project'))}:{error:'card unavailable'});
  }
  if(url.pathname==='/design/send'){
   requests.push(url.pathname+url.search);writes.push({url,options});
   if(holdSend)await new Promise(resolve=>releaseSend=resolve);
   return reply(sendStatus,sendStatus===200?{chat:19}:{error:'chosen model rejected'});
  }
  return fetchBase(path,options);
 };
 $('bell').click();
 assert.equal($('inbox').hidden,false);
 const button=document.querySelector(`#inbox [data-action="design-chat"][data-source="${source}"]`);
 assert.ok(button,'the actual retro row must be rendered');button.click();await flush();
 const dialog=$('retro-start-dialog');assert.ok(dialog?.open,'retro click opens the selection dialog');
 assert.equal(sends().length,0,'opening is not sending');
 assert.equal(cardReads().length,0,'card original is only read on submission');
 assert.equal($('inbox').hidden,true);assert.equal($('bell').getAttribute('aria-expanded'),'false');
 assert.equal(model().value,initial.provider+':'+initial.model);assert.equal(shownEffort(),initial.effort);
 assert.equal(document.activeElement,model());
 assert.equal(requests.filter(path=>path.startsWith('/api/settings')).length,1);
 return dialog;
}
function choose(value){
 const select=model();assert.ok(select.querySelector(`option[value="${value}"]`),'shown model choice exists');
 select.value=value;select.dispatchEvent({type:'change'});
}
function slide(value){const input=effort();assert.ok(input);input.value=String(value);input.dispatchEvent({type:'input'});}
async function submit(){assert.equal(action('submit').disabled,false);action('submit').click();await flush();}
function escape(dialog){
 let prevented=false;const scheduled=[],timer=context.setTimeout;
 context.setTimeout=(fn,ms)=>ms===0?scheduled.push(fn):timer(fn,ms);
 dispatch('keydown',{key:'Escape',target:document.activeElement,preventDefault(){prevented=true;}});
 context.setTimeout=timer;for(const fn of scheduled)fn();
 if(!prevented){const event={type:'cancel',defaultPrevented:false,preventDefault(){this.defaultPrevented=true;}};dialog.dispatchEvent(event);if(!event.defaultPrevented)dialog.close();}
}

// A/B carry distinct originals despite colliding card IDs; submission must keep the clicked source.
let dialog=await start('B');
choose('claude:C');slide(0);assert.equal(shownEffort(),'low');
originals.set('B',encoded('Beta latest original'));
await submit();
assert.deepEqual(cardReads(),['/api/retro-card/same-card?project=B']);
assert.equal(sends().length,1);assert.equal(sends()[0].url.searchParams.get('project'),'B');
assert.deepEqual(jsonBody(),{chat:0,text:'retro 카드 same-card를 상담하자',attachments:[{name:'same-card.md',mime:'text/plain',data:encoded('Beta latest original')}],model:{provider:'claude',model:'C',effort:'low'}});
assert.equal(dialog.open,false);assert.equal(location.pathname,'/design/19');assert.equal(location.searchParams.get('source'),'B');
console.log('PASS retro open/changed model: deferred send, inbox ARIA, reviewer values/focus, exact body, clicked project and navigation');

dialog=await start();await submit();
assert.equal(sends().length,1);
assert.deepEqual(jsonBody().model,{provider:'codex',model:'A',effort:'xhigh',service_tier:'priority'});
assert.equal(dialog.open,false);assert.equal(location.pathname,'/design/19');
console.log('PASS unchanged model outside shown list retains initial tier but does not send context_tokens');

settings.design_model={provider:'claude',model:'C',effort:'low',context_tokens:123456};
dialog=await start('A',settings.design_model);await submit();
assert.equal(sends().length,1);assert.deepEqual(jsonBody().model,{provider:'claude',model:'C',effort:'low'});
assert.equal(dialog.open,false);delete settings.design_model;
console.log('PASS server design_model initializes model and effort and is sent unchanged without context_tokens');

for(const method of ['cancel','Escape']){
 dialog=await start();
 if(method==='cancel')action('cancel').click();else escape(dialog);
 await flush();assert.equal(dialog.open,false);assert.equal(sends().length,0);
 assert.equal(location.pathname,'/tasks');assert.equal(document.activeElement,$('bell'));
 assert.equal($('inbox').hidden,true);
}
console.log('PASS Cancel and Escape close without requests and return focus to the bell');

dialog=await start();choose('claude:C');slide(0);sendStatus=400;await submit();
assert.equal(sends().length,1);assert.equal(dialog.open,true);assert.match(error(),/chosen model rejected/);
assert.equal($('retro-start-error').getAttribute('role'),'alert');
assert.equal(model().value,'claude:C');assert.equal(shownEffort(),'low');
assert.equal(action('submit').disabled,false);assert.equal(location.pathname,'/tasks');
sendStatus=200;await submit();assert.equal(sends().length,2);assert.equal(jsonBody().model.effort,'low');assert.equal(dialog.open,false);
console.log('PASS send rejection leaves choices and response error, enables retry without navigation');

dialog=await start();snapshot.inbox=[];await push();await submit();
assert.equal(cardReads().length,0);assert.equal(sends().length,0);assert.equal(dialog.open,true);assert.equal(error(),'카드가 더 이상 열려 있지 않습니다.');
assert.equal(location.pathname,'/tasks');action('cancel').click();
console.log('PASS a removed snapshot card cannot be read or sent');

for(const status of [404,500]){
 dialog=await start('B');cardStatus=status;await submit();
 assert.deepEqual(cardReads(),['/api/retro-card/same-card?project=B']);
 assert.equal(sends().length,0);assert.equal(dialog.open,true);assert.match(error(),/card unavailable/);
 assert.equal(action('submit').disabled,false);assert.equal(location.pathname,'/tasks');
 cardStatus=200;originals.set('B',encoded('Retry original'));await submit();
 assert.equal(cardReads().length,2);assert.equal(sends().length,1);
 assert.equal(jsonBody().attachments[0].data,encoded('Retry original'));assert.equal(dialog.open,false);
}
console.log('PASS missing/failed card reads show a dialog error without send; retry reads the latest original');

dialog=await start();assert.equal(action('submit').tagName,'WA-BUTTON');assert.equal(action('cancel').tagName,'WA-BUTTON');holdCard=true;action('submit').click();await flush();
assert.equal(cardReads().length,1);assert.equal(sends().length,0);
assert.equal(action('submit').disabled,true);assert.equal(action('cancel').disabled,true);
escape(dialog);assert.equal(dialog.open,true);action('submit').click();assert.equal(cardReads().length,1);
releaseCard();await flush();assert.equal(sends().length,1);assert.equal(dialog.open,false);
console.log('PASS pending card read blocks duplicate reads, sending and dismissal until loaded');

// Hold settings after clicking so loading and failure are both observable through the rendered dialog.
await start();action('cancel').click();holdSettings=true;settingsStatus=500;
$('bell').click();document.querySelector('#inbox [data-action="design-chat"][data-source="A"]').click();await flush();
dialog=$('retro-start-dialog');assert.equal(action('submit').disabled,true);assert.equal(action('cancel').disabled,false);
releaseSettings();await flush();assert.equal(dialog.open,true);assert.match(error(),/settings unavailable/);
assert.equal(action('submit').disabled,true);assert.equal(sends().length,0);action('cancel').click();
console.log('PASS settings loading/failure keeps start disabled and cancellation available');

await start();action('cancel').click();settings.roles.reviewer=[];
$('bell').click();document.querySelector('#inbox [data-action="design-chat"][data-source="A"]').click();await flush();
assert.equal(model().value,'');assert.equal(action('submit').disabled,true);
choose('claude:C');assert.equal(action('submit').disabled,false);await submit();
assert.deepEqual(jsonBody().model,{provider:'claude',model:'C',effort:'high'});settings.roles.reviewer=[reviewer];
console.log('PASS missing reviewer waits for an explicit model choice');

dialog=await start();choose('claude:B');
assert.equal(shownEffort(),'xhigh · 지원 목록에 없음');assert.equal($('retro-start-note').textContent,'');
await submit();assert.equal(sends().length,1);assert.deepEqual(jsonBody().model,{provider:'claude',model:'B',effort:'xhigh'});
dialog=await start();choose('claude:B');choose('claude:C');
assert.equal(shownEffort(),'high');assert.equal($('retro-start-note').textContent,'이 모델의 지원에 맞춰 추론을 바꿨습니다.');
await submit();assert.equal(sends().length,1);assert.deepEqual(jsonBody().model,{provider:'claude',model:'C',effort:'high'});
console.log('PASS saved out-of-list effort survives; only an unsaved model adjusts to supported high');

dialog=await start();holdSend=true;action('submit').click();await flush();
assert.equal(sends().length,1);assert.equal(action('submit').disabled,true);assert.equal(action('cancel').disabled,true);
escape(dialog);assert.equal(dialog.open,true);action('submit').click();assert.equal(sends().length,1);
releaseSend();await flush();assert.equal(dialog.open,false);
console.log('PASS busy start blocks duplicate sends and dismissal until the response');

for(const failure of ['provider','model','unsupported']){
 dialog=await start();action('cancel').click();
 if(failure==='provider')settings.models.status={claude:{ok:false}};
 if(failure==='model')settings.models.claude[0].capability_lookup_failed=true;
 if(failure==='unsupported')settings.models.claude[0].reasoning_efforts=[];
 $('bell').click();document.querySelector('#inbox [data-action="design-chat"][data-source="A"]').click();await flush();choose('claude:B');
 assert.equal($('retro-start-effort').textContent,'xhigh · '+(failure==='unsupported'?'강도 미지원':'지원 미확인'));
 await submit();assert.deepEqual(jsonBody().model,{provider:'claude',model:'B',effort:'xhigh'});
 delete settings.models.status;delete settings.models.claude[0].capability_lookup_failed;settings.models.claude[0].reasoning_efforts=['low','high'];
}
console.log('PASS failed capability reads and unsupported reasoning retain the stored effort');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console.js/views.js; isolated DOM/fake API, no operational resources; browser layout NOT tested`);
