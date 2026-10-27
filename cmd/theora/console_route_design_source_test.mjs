import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import * as F from './console_dom_fixture.mjs';
import {composeRecords} from './rows_dom.mjs';
const {boot,run,flush,move,$,document,apiOverrides,writes,requests}=F;
Object.defineProperty(F.Element.prototype,'previousElementSibling',{configurable:true,get(){
 const siblings=this.parentElement?.children||[];return siblings[siblings.indexOf(this)-1];
}});
// This scenario models native invokers independently of the fixture's surfaceAnchor dismissal shortcut.
const invokers=new WeakMap(),baseShow=F.Element.prototype.showPopover,baseClick=F.Element.prototype.click;
F.Element.prototype.showPopover=function(options){invokers.set(this,options?.source);baseShow.call(this);};
F.Element.prototype.click=function(){
 if(this.id!=='design-project')return baseClick.call(this);
 const handler=this.onclick;let prevented=false;
 this.onclick=event=>{handler?.call(this,event);prevented=!!event.defaultPrevented;};
 try {baseClick.call(this);}finally{this.onclick=handler;}
 const menu=$(this.getAttribute('popovertarget'));
 if(menu&&!prevented){if(menu.matches(':popover-open'))menu.hidePopover();else menu.showPopover({source:this});}
};
function projectPointer(button,pointerType) {
 for(const type of ['pointerdown','pointerup'])F.dispatch(type,{target:button,pointerType});
 for(const menu of document.querySelectorAll('[popover]')) {
  if(menu.getAttribute('popover')!=='auto'||!menu.matches(':popover-open'))continue;
  const target=$(button.getAttribute('popovertarget'));
  if(!menu.contains(button)&&!invokers.get(menu)?.contains(button)&&target!==menu)menu.hidePopover();
 }
 button.click();
}
globalThis.document=document;
globalThis.designViews=F.V;
Object.defineProperty(globalThis,'location',{configurable:true,get:()=>F.location});
globalThis.window={matchMedia:()=>({matches:false}),addEventListener(){}};
globalThis.localStorage={getItem:()=>null,setItem(){}};
globalThis.ResizeObserver=class {observe(){}disconnect(){}};
globalThis.MutationObserver=class {observe(){}disconnect(){}};
const code=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace("import * as V from '/static/views.js';",'const V=globalThis.designViews;');
const D=await import('data:text/javascript;base64,'+Buffer.from(code).toString('base64'));
const model={provider:'codex',model:'fixture',effort:'high',context_tokens:200000};
const picks=Object.fromEntries(['S','T','U','V','W'].map(name=>[name,{...model,model:name,effort:name==='S'?'low':'high',service_tier:'priority'}]));
const config=design_model=>({design_model,roles:{reviewer:[model],implementer:[picks.T,picks.U,picks.V]},models:{codex:[model,...Object.values(picks)].map(m=>({id:m.model,reasoning_efforts:['low','high'],service_tiers:[{id:'priority',name:'Fast'}]}))},models_shown:[]});
const settingsCount=()=>requests.filter(path=>path==='/api/settings').length;
const modelSaves=()=>writes.filter(w=>w.url.pathname==='/design/model');
async function choose(m) {
 $('design-model').click();$('design-model-name').click();
 const option=document.querySelector(`[data-value="codex:${m.model}"]`);assert.ok(option);option.click();await flush();
}
async function projectPick(value) {
 const button=$('design-project');button.focus();projectPointer(button,'mouse');
 const menu=$('design-project-menu');assert.equal(menu.matches(':popover-open'),true);
 const option=menu.querySelectorAll('[role=option]').find(row=>row.dataset.value===value);assert.ok(option);
 option.querySelector('.menu-label').click();await flush();
}
function projectKey(node,key,extra={}) {
 const event={type:'keydown',target:node,key,...extra,preventDefault(){this.defaultPrevented=true;},stopPropagation(){this.stopped=true;}};
 for(let n=node;n;n=n.parentElement){n.dispatchEvent(event);if(event.stopped)break;}
 if(!event.stopped)F.dispatch('keydown',event);
 return event;
}
const chip=m=>{assert.equal($('design-model').textContent.split(' · ')[0],m.model);assert.equal($('design-effort').value,m.effort);assert.equal($('design-fast').getAttribute('aria-pressed'),String(m.service_tier==='priority'));};
F.snapshot.providers=[{id:'codex',name:'Codex',connected:true}];
apiOverrides.set('/api/settings',config(picks.S));
apiOverrides.set('/api/design',{chats:['A','B'].map(project=>({id:1,title:'same id',project,project_name:project==='A'?'Alpha':'Beta'}))});
for(const project of ['A','B'])apiOverrides.set('/api/design/1?project='+project,{chat:{id:1,project,model},turns:[],drafts:[]});
boot('http://fixture.invalid/tasks?project=B',undefined,false,D);
await flush();
await move('/design');
assert.equal($('design-project').value,'B','new conversation must default to the board filter');
assert.equal($('design-project').getAttribute('aria-label'),'프로젝트 선택 · Beta');
assert.equal($('design-project').getAttribute('aria-haspopup'),'listbox');
assert.equal($('design-project').getAttribute('aria-controls'),'design-project-menu');
assert.match(document.querySelector('.design-list').textContent,/Alpha.*Beta/s);
chip(picks.S);
const input=$('design-text');input.value='Beta draft';input.dispatchEvent({type:'input'});
$('design-file-input').dispatchEvent({type:'change',target:{files:[new File(['Beta bytes'],'beta.txt',{type:'text/plain'})],value:''}});await flush();
assert.equal(composeRecords.get(0).text,'Beta draft');
assert.equal(await composeRecords.get(0).files[0].blob.text(),'Beta bytes');
let finishNewPick;apiOverrides.set('/design/model',new Promise(resolve=>finishNewPick=resolve));const saves=modelSaves().length;
await choose(picks.T);assert.equal(modelSaves().length,saves+1);
assert.deepEqual(JSON.parse(modelSaves().at(-1).options.body),{chat:0,model:{...picks.T,context_tokens:0}});
const settingsReads=settingsCount();
for(const project of ['A','B']) {
 await projectPick(project);
 assert.equal(F.location.searchParams.get('source'),project);assert.equal($('design-project').textContent,project==='A'?'Alpha':'Beta');
 assert.equal(document.activeElement,$('design-project'));
 assert.equal($('design-project').value,project);assert.equal($('design-text').value,'Beta draft');
 assert.match($('design-files').textContent,/beta.txt/);chip(picks.T);
}
assert.equal(settingsCount(),settingsReads);assert.equal(modelSaves().length,saves+1);
const projectMenu=()=>$('design-project-menu'),projectOptions=()=>projectMenu().querySelectorAll('[role=option]');
$('design-project').click();
assert.deepEqual(projectOptions().map(row=>[row.dataset.value,row.textContent]),[['','프로젝트 선택'],['A','Alpha'],['B','Beta']]);
assert.equal(document.activeElement,projectOptions()[2]);
assert.equal(projectMenu().getAttribute('role'),'listbox');
assert.deepEqual(projectOptions().map(row=>row.getAttribute('aria-selected')),['false','false','true']);
projectKey(document.activeElement,'Home');assert.equal(document.activeElement,projectOptions()[0]);
projectKey(document.activeElement,'ArrowDown');assert.equal(document.activeElement,projectOptions()[1]);
projectKey(document.activeElement,'Enter');await flush();assert.equal($('design-project').textContent,'Alpha');assert.equal(F.location.searchParams.get('source'),'A');
assert.equal(document.activeElement,$('design-project'));
projectKey($('design-project'),' ');projectKey(document.activeElement,'End');assert.equal(document.activeElement,projectOptions()[2]);
projectKey(document.activeElement,'ArrowUp');assert.equal(document.activeElement,projectOptions()[1]);
projectKey(document.activeElement,'ArrowDown');projectKey(document.activeElement,' ');await flush();
assert.equal($('design-project').textContent,'Beta');assert.equal(F.location.searchParams.get('source'),'B');
assert.equal(document.activeElement,$('design-project'));
const cancelURL=F.location.href,cancelReads=requests.length,cancelWrites=writes.length,composeInput=$('design-text'),viewBefore={...F.viewport};
F.mediaChange('(hover: none), (pointer: coarse)',true);
composeInput.selectionStart=2;composeInput.selectionEnd=6;
for(const [opening,closing] of [['Enter','Escape'],['ArrowDown','outside'],['ArrowUp','Tab'],[' ','trigger']]) {
 projectKey($('design-project'),opening);assert.equal(projectMenu().matches(':popover-open'),true);
 projectKey(document.activeElement,'Home');
 const composing=projectKey(document.activeElement,'Enter',{isComposing:true});assert.equal(composing.defaultPrevented,undefined);
 assert.equal(projectMenu().matches(':popover-open'),true);
 const active=document.activeElement;
 F.viewport.height-=24;F.viewport.width-=16;F.viewport.offsetTop+=4;
 F.viewportEvent('resize');F.viewportEvent('scroll');F.windowHandlers.resize();
 assert.equal(document.activeElement,active);assert.equal(projectMenu().matches(':popover-open'),true);
 if(closing==='outside')composeInput.click();
 else if(closing==='trigger')projectPointer($('design-project'),'mouse');
 else {
  const event=projectKey(document.activeElement,closing);
  if(closing==='Tab'){
   assert.equal(event.defaultPrevented,undefined);$('design-model').focus();
   projectMenu().dispatchEvent({type:'toggle',newState:'closed'});
  }else assert.equal(event.stopped,true);
 }
 await flush();assert.equal(projectMenu().matches(':popover-open'),false);
 assert.equal(document.activeElement,closing==='Tab'?$('design-model'):$('design-project'));
 projectOptions()[1].click();projectKey(projectOptions()[1],' ');await flush();
 assert.equal(F.location.href,cancelURL);assert.equal(requests.length,cancelReads);assert.equal(writes.length,cancelWrites);
 assert.equal($('design-text'),composeInput);assert.equal(composeInput.value,'Beta draft');
 assert.deepEqual([composeInput.selectionStart,composeInput.selectionEnd],[2,6]);
 assert.match($('design-files').textContent,/beta.txt/);chip(picks.T);
 assert.equal(composeRecords.get(0).text,'Beta draft');assert.equal(await composeRecords.get(0).files[0].blob.text(),'Beta bytes');
}
const pointerButton=$('design-project');
projectPointer(pointerButton,'mouse');assert.equal(projectMenu().matches(':popover-open'),true);
projectPointer(pointerButton,'touch');assert.equal(projectMenu().matches(':popover-open'),false);
assert.equal(document.activeElement,pointerButton);assert.equal(F.location.href,cancelURL);
assert.equal(requests.length,cancelReads);assert.equal(writes.length,cancelWrites);
assert.equal(composeInput.value,'Beta draft');chip(picks.T);
Object.assign(F.viewport,viewBefore);F.mediaChange('(hover: none), (pointer: coarse)',false);
// Native toggle is queued and coalesced; its newState can lag the current state.
const rapid=projectMenu(),show=rapid.showPopover,hide=rapid.hidePopover,notices=[];
rapid.showPopover=function(){this.popoverOpen=true;notices.push(()=>this.dispatchEvent({type:'toggle',newState:'open'}));};
rapid.hidePopover=function(){this.popoverOpen=false;notices.push(()=>this.dispatchEvent({type:'toggle',newState:'closed'}));};
$('design-project').click();$('design-project').click();$('design-project').click();
for(const notice of notices)notice();
assert.equal(rapid.hidden,false);assert.equal($('design-project').getAttribute('aria-expanded'),'true');
assert.equal(document.activeElement,projectOptions()[2]);
rapid.showPopover=show;rapid.hidePopover=hide;projectKey(document.activeElement,'Escape');
const sameReads=requests.length;await projectPick('B');assert.equal(requests.length,sameReads,'reselecting only closes');
console.log('PASS project button list: ordered values, arrow/Home/End and Enter/Space selection, IME guard, Escape/outside/Tab/trigger cancellation, closed guard, queued toggle and viewport keep draft/model/source without requests');
finishNewPick({model:picks.T});await flush();chip(picks.T);
await projectPick('A');await projectPick('');
assert.equal(F.location.searchParams.get('project'),'B');assert.equal(F.location.searchParams.get('source'),null);
assert.equal($('design-project').value,'B');assert.equal($('design-project').textContent,'Beta');
assert.equal($('design-text').value,'Beta draft');chip(picks.T);
let finishFirstSend;apiOverrides.set('/design/send',new Promise(resolve=>finishFirstSend=resolve));
$('design-send').click();await flush();
assert.equal(writes.at(-1).url.searchParams.get('project'),'B');
const sent=JSON.parse(writes.at(-1).options.body);
assert.equal(sent.text,'Beta draft');assert.deepEqual(sent.attachments,[{name:'beta.txt',mime:'text/plain',data:btoa('Beta bytes')}]);
assert.deepEqual(sent.model,picks.T);
await projectPick('A');
assert.equal($('design-project').value,'A');assert.equal($('design-text').value,'');
finishFirstSend({chat:1,turn:1});await flush();apiOverrides.set('/design/send',{chat:1,turn:1});
assert.equal(F.location.pathname,'/design/1');assert.equal(F.location.searchParams.get('source'),'B');
assert.ok(requests.includes('/api/design/1?project=B'));
assert.equal(composeRecords.get(0),undefined);assert.equal(composeRecords.get('B:1'),undefined);
$('design-text').value='Beta existing';$('design-text').dispatchEvent({type:'input'});await flush();
const alpha=document.querySelector('.design-list a[href="/design/1?source=A"]');alpha.click();await flush();
assert.equal(F.location.searchParams.get('source'),'A');assert.equal($('design-text').value,'');
$('design-text').value='Alpha existing';$('design-text').dispatchEvent({type:'input'});await flush();
document.querySelector('.design-list a[href="/design/1?source=B"]').click();await flush();
assert.equal($('design-text').value,'Beta existing');
await move('/design/1?source=A');assert.equal($('design-text').value,'Alpha existing');
await move('/design/1?source=B');
apiOverrides.set('/api/design/1?project=B',{chat:{id:1,project:'B',model,current_run:700},turns:[{id:70,text:'B turn',delivery:'running',run_id:700}],drafts:[]});
await run('readPanels({project:"B",tables:["design_turns"]})');await flush();
const stream=EventSource.all.at(-1);
assert.equal(new URL(stream.url,'http://fixture.invalid').searchParams.get('project'),'B');
stream.emit('snapshot',1,{chat:1,turn:70,run:700,items:[{request:1,attempt:1,item:0,kind:'reply',op:'append',text:'Beta live'}]});
assert.match(document.querySelector('.design-stream-text').textContent,/Beta live/);
let finishStop;apiOverrides.set('/design/stop',new Promise(resolve=>finishStop=resolve));
$('design-stop').click();await flush();
assert.equal(writes.at(-1).url.pathname,'/design/stop');assert.equal(writes.at(-1).url.searchParams.get('project'),'B');
await move('/design/1?source=A');
assert.equal(stream.closed,true,'switching same-id projects retained the old stream');
assert.equal($('design-send').disabled,false,'foreign stop wait locked the new project');
$('design-send').click();await flush();
assert.equal(writes.at(-1).url.pathname,'/design/send');assert.equal(writes.at(-1).url.searchParams.get('project'),'A');
finishStop({});await flush();apiOverrides.delete('/design/stop');
await move('/tasks?project=');await move('/design');
assert.equal($('design-project').value,'','all-project board must require an explicit project');
$('design-text').value='choose first';$('design-text').dispatchEvent({type:'input'});const before=writes.length;
$('design-send').click();await flush();assert.equal(writes.length,before);
assert.match($('design-error').textContent,/프로젝트/);
await projectPick('B');assert.equal($('design-project').textContent,'Beta');
await projectPick('');assert.equal($('design-project').value,'');assert.equal($('design-project').textContent,'프로젝트 선택');
assert.equal(F.location.searchParams.get('source'),null);
const noProject=writes.length;$('design-send').click();await flush();assert.equal(writes.length,noProject);assert.match($('design-error').textContent,/프로젝트/);
console.log('PASS design project routing: shared new-chat text/Blob and selected model/effort/Fast across projects, exact send and key 0 cleanup, isolated same-id existing drafts');

await modelScreen(false);
$('design-text').value='failed switch draft';$('design-text').dispatchEvent({type:'input'});await flush();
const oldSend=$('design-send'),oldProject=$('design-project'),failedWrites=writes.length;
let denySwitch;const normalList=apiOverrides.get('/api/design');
apiOverrides.set('/api/design',new Promise((resolve,reject)=>denySwitch=reject));
oldProject.click();projectOptions()[1].click();await flush();
assert.equal(oldProject.textContent,'Beta','do not advertise an unconfirmed destination');
denySwitch(new Error('project switch unavailable'));await flush();apiOverrides.set('/api/design',normalList);
assert.match($('toasts').textContent,/project switch unavailable/);assert.equal($('design-text'),null);
oldSend.click();await flush();assert.equal(writes.length,failedWrites,'a failed switch must not send to the previous source');
assert.equal(composeRecords.get(0).text,'failed switch draft');
await move('/design?source=A');assert.equal($('design-text').value,'failed switch draft');
for(const destination of ['/design/1?source=B','/tasks']) {
 const trigger=$('design-project'),menu=projectMenu(),delayed=[];
 trigger.click();
 menu.hidePopover=function(){this.popoverOpen=false;delayed.push(()=>this.dispatchEvent({type:'toggle',newState:'closed'}));};
 $('design-text').click();assert.equal(delayed.length,1);
 await move(destination);
 const next=destination==='/tasks'?$('page-create').querySelector('button'):$('design-text');next.focus();
 for(const notice of delayed)notice();assert.equal(document.activeElement,next,'late close stole another screen focus');
 await move('/design?source=A');
}
console.log('PASS project switch failure: existing error and draft retained, stale send refused, delayed dismissal never steals destination focus');

const designTables=(project,tables)=>run((project==='A'?'events':'projectStreams.get("B")')+'.handlers.tables({data:'+JSON.stringify(JSON.stringify({project,tables}))+'})');
const detailPath='/api/design/1?project=B';
const olderDetail={chat:{id:1,project:'B',model,stopping:true},turns:[{id:70,text:'B input',answer:'older answer'}],drafts:[]};
const latestDetail={chat:{id:1,project:'B',model,stopping:false},turns:[{id:70,text:'B input',answer:'latest answer'}],drafts:[{id:'g',revision:1,ready:true,body:{design:'# Ready',tasks:[]}}]};
apiOverrides.set(detailPath,olderDetail);await move('/design/1?source=B');
for(const fails of [false,true]) {
 let finish,deny;
 apiOverrides.set(detailPath,new Promise((resolve,reject)=>{finish=resolve;deny=reject;}));
 const before=requests.filter(p=>p===detailPath).length;
 const older=designTables('A',['design_turns']);await flush();
 apiOverrides.set(detailPath,latestDetail);
 await designTables('B',['design_turns']);await flush();
 assert.equal(requests.filter(p=>p===detailPath).length,before+2,'different source notifications did not overlap the same detail read');
 assert.match(document.querySelector('.design-messages').textContent,/latest answer/);assert.ok($('design-register'));
 if(fails)deny(new Error('older read failed'));else finish(olderDetail);
 await older;await flush();
 assert.match(document.querySelector('.design-messages').textContent,/latest answer/);
 assert.doesNotMatch(document.querySelector('.design-messages').textContent,/older answer/);
 assert.ok($('design-register'));assert.equal($('design-send').disabled,false);
 assert.doesNotMatch($('toasts').textContent,/older read failed/);
}
console.log('PASS cross-source design reads: reversed completion and stale error keep the latest answer, ready draft and enabled composer');

for(const [index,mode] of ['visible-running','visible-completed','refresh-completed'].entries()) {
 const runID=800+index,at='2026-10-17T00:00:00Z',base='/api/log/theora-designer/designer?run='+runID;
 const event=(seq,kind,text)=>({seq,at,kind,call:'c'+seq,label:'search',text});
 const entries=(events,open=true)=>[{run:runID,header:'run '+runID+' theora-designer/designer/a1/design-r1',open,events}];
 const first=event(1,'tool_call','initial-'+runID),missed=[event(2,'tool_call','missed-call-'+runID),event(3,'tool_result','missed-result-'+runID)];
 missed[1].call=missed[0].call;missed[1].result='missed-result-'+runID;
 const turn={id:70,text:'B log test',delivery:'running',run_id:runID,created_at:at};
 apiOverrides.set(detailPath,{chat:{id:1,project:'B',model,current_run:runID},turns:[turn],drafts:[]});
 apiOverrides.set(base+'&after=0&project=B',entries([first]));apiOverrides.set(base+'&after=1&project=B',[]);
 boot('http://fixture.invalid/design/1?source=B',undefined,false,D);await flush();
 const log=document.querySelector('.design-progress-log'),responseStream=EventSource.all.at(-1);
 assert.match(log.textContent,new RegExp('initial-'+runID));
 document.querySelector('.design-progress-head').click();assert.equal(log.hidden,false);
 const reads=requests.length,logReads=requests.filter(path=>path.startsWith(base)).length;
 document.hidden=true;F.dispatch('visibilitychange',{});
 const completed=mode!=='visible-running';
 apiOverrides.set(base+'&after=1&project=B',entries(missed,!completed));apiOverrides.set(base+'&after=3&project=B',[]);
 await run('projectStreams.get("B").handlers.log({data:'+JSON.stringify(JSON.stringify({project:'B',goal:'theora-designer',task:'designer',runs:entries(missed,!completed),after:3}))+'})');
 await designTables('B',['design_turns','runs']);await flush();
 assert.equal(requests.length,reads,'hidden log/tables events made reads');assert.doesNotMatch(log.textContent,/missed-/);
 if(completed) {
  const saved={chat:{id:1,project:'B',model},turns:[{...turn,delivery:'done',answer:'B completed',answered_at:at}],drafts:[]};
  apiOverrides.set(detailPath,saved);responseStream.emit('terminal',3,saved);await flush();
  assert.equal(responseStream.closed,true);assert.match(document.querySelector('.design-messages').textContent,/B completed/);
  assert.equal(requests.filter(path=>path.startsWith(base)).length,logReads,'terminal reload already filled the test gap');
 }
 const savedDetail=apiOverrides.get(detailPath),pending=mode==='visible-completed'?[]:null;
 if(pending)apiOverrides.set(detailPath,{then(resolve){pending.push(()=>resolve(savedDetail));}});
 document.hidden=false;
 if(mode==='refresh-completed')await run('refresh()');else F.dispatch('visibilitychange',{});
 await flush();
 if(pending) {
  assert.equal(pending.length,2,'return did not read both visible sources');
  const again=designTables('A',['design_turns']);
  pending[0]();await flush();assert.equal(pending.length,3,'newer detail was not held behind the A notification');
  pending[1]();await flush();
  assert.match(log.textContent,new RegExp('missed-result-'+runID),'same-run log fill was discarded with an older draw serial');
  pending[2]();await again;await flush();apiOverrides.set(detailPath,savedDetail);
 }
 assert.equal(document.querySelector('.design-progress-log'),log,'same-run refresh replaced the existing work log');
 assert.match(log.textContent,new RegExp('missed-call-'+runID));assert.match(log.textContent,new RegExp('missed-result-'+runID));
 assert.ok(requests.slice(reads).includes(base+'&after=1&project=B'),'return did not fill the B cursor');
 assert.equal(requests.slice(reads).some(path=>path.startsWith(base)&&path.includes('project=A')),false);
 const rows=log.querySelectorAll('.event').length;
 document.hidden=true;F.dispatch('visibilitychange',{});document.hidden=false;F.dispatch('visibilitychange',{});await flush();
 assert.ok(requests.includes(base+'&after=3&project=B'),'later return did not use the advanced cursor');
 assert.equal(log.querySelectorAll('.event').length,rows,'return duplicated previously rendered events');
}
console.log('PASS foreign design work logs: loaded B cursor fills dropped hidden tool calls/results on return or refresh, including hidden terminal completion, keeps its node and advances without duplicates');

const chats=['A','B'].map(project=>({id:1,title:(project==='A'?'Alpha':'Beta')+' conversation',project,project_name:project==='A'?'Alpha':'Beta'}));
apiOverrides.set('/api/design',{chats:[chats[0]],partial:true,registry_error:'registry offline',projects:[{id:'A',name:'Alpha'},{id:'B',name:'Beta',error:'database unavailable'}]});
boot('http://fixture.invalid/design',undefined,false,D);await flush();
const list=()=>document.querySelector('.design-list');
assert.match(list().textContent,/Alpha conversation/);assert.match(list().textContent,/일부 프로젝트 조회 불가/);
assert.match(list().querySelector('[role="alert"]').textContent,/Beta: database unavailable/);
assert.match(list().querySelector('[role="alert"]').textContent,/registry offline/);
apiOverrides.set('/api/design',{chats,partial:false,projects:[]});
await designTables('B',['design_chats']);await flush();
assert.match(list().textContent,/Beta conversation/);assert.equal(list().querySelector('[role="alert"]'),null);
apiOverrides.set('/api/design',{chats:[],partial:true,projects:[{id:'B',name:'Beta',error:'database unavailable'}]});
await designTables('B',['design_chats']);await flush();
assert.match(list().textContent,/불러온 대화가 없습니다/);assert.match(list().textContent,/Beta: database unavailable/);
assert.doesNotMatch(list().textContent,/아직 대화가 없습니다/);
console.log('PASS design partial list: direct entry retains readable conversations, identifies registry and failed source, clears on success and distinguishes empty partial results');

composeRecords.clear();apiOverrides.set('/api/design',{chats});
for(const project of ['A','B'])apiOverrides.set('/api/design/1?project='+project,{chat:{id:1,project,model},turns:[],drafts:[]});
for(const id of [0,1])composeRecords.set(id,{text:'stored Alpha '+id,files:[{name:'stored-'+id+'.txt',mime:'text/plain',blob:new Blob(['stored bytes '+id],{type:'text/plain'})}]});
boot('http://fixture.invalid/design/1?source=B',undefined,false,D);await flush();
assert.equal($('design-text').value,'');assert.doesNotMatch($('design-files').textContent,/stored-/);
await move('/design?source=B');assert.equal($('design-text').value,'stored Alpha 0');assert.match($('design-files').textContent,/stored-0\.txt/);
await move('/design/1?source=A');assert.equal($('design-text').value,'stored Alpha 1');assert.match($('design-files').textContent,/stored-1\.txt/);
await move('/design');assert.equal($('design-text').value,'stored Alpha 0','new drafts have no project owner');
for(const id of [1,0]) {
 boot('http://fixture.invalid/design'+(id?'/1':'')+'?source=A',undefined,false,D);await flush();
 assert.equal($('design-text').value,'stored Alpha '+id);assert.match($('design-files').textContent,new RegExp('stored-'+id+'\\.txt'));
 apiOverrides.set('/design/send',{chat:id||2,turn:1});
 $('design-send').click();await flush();
 const write=writes.at(-1);assert.equal(write.url.searchParams.get('project'),'A');
 const body=JSON.parse(write.options.body);
 assert.equal(body.chat,id);assert.equal(body.text,'stored Alpha '+id);
 assert.deepEqual(body.attachments,[{name:'stored-'+id+'.txt',mime:'text/plain',data:btoa('stored bytes '+id)}]);
 boot('http://fixture.invalid/design'+(id?'/1':'')+'?source=A',undefined,false,D);await flush();
 assert.equal($('design-text').value,'');assert.doesNotMatch($('design-files').textContent,/stored-/);
}
console.log('PASS stored numeric drafts: existing startup draft stays isolated, shared new draft survives sources/fresh controllers, original bytes send and never reappear after acceptance');
async function modelScreen(existing=true) {
 composeRecords.clear();apiOverrides.set('/api/settings',config(picks.S));
 apiOverrides.set('/api/design/1?project=B',{chat:{id:1,project:'B',model},turns:[],drafts:[]});
 boot('http://fixture.invalid/design'+(existing?'/1':'')+'?source=B',undefined,false,D);await flush();
 chip(existing?model:picks.S);
}
// Each response order produces a different owner for the next new-chat model.
for(const after of [picks.U,picks.W]) {
 await modelScreen();let finish;
 apiOverrides.set('/design/model',new Promise(resolve=>finish=resolve));
 await choose(picks.U);const count=settingsCount(),details=requests.length;
 const moving=run('navigate("/design?source=B")');await flush();
 assert.ok(requests.slice(details).includes('/api/design'),'navigation must reach the draw while the write is held');
 assert.equal(settingsCount(),count,'settings overtook an earlier pick write');
 apiOverrides.set('/api/settings',config(after));finish({model:picks.U});await moving;await flush();
 assert.equal(settingsCount(),count+1);chip(after);
}
console.log('PASS new-chat start waits for the remembered pick write, then reads its saved value or a later remote pick');

apiOverrides.set('/api/settings',config(null));
boot('http://fixture.invalid/design?source=B',undefined,false,D);await flush();chip(model);
await modelScreen(false);const initialReads=settingsCount();
apiOverrides.set('/api/settings',config(picks.W));await move('/design/1?source=B');chip(model);
assert.equal(settingsCount(),initialReads,'opening an existing room must not refresh the start model');
await move('/design?source=B');chip(picks.W);assert.equal(settingsCount(),initialReads+1);
apiOverrides.set('/api/settings',config(picks.S));await projectPick('A');
chip(picks.W);assert.equal(settingsCount(),initialReads+1);
$('design-text').value='remote start retained';$('design-text').dispatchEvent({type:'input'});
apiOverrides.set('/design/send',{chat:1,turn:1});$('design-send').click();await flush();
assert.equal(writes.at(-1).url.pathname,'/design/send');assert.equal(JSON.parse(writes.at(-1).options.body).model.model,'W');
console.log('PASS null uses reviewer, next new chat reads remote pick, project-only moves and sends keep the started choice');

for(const pick of [null,picks.V]) {
 await modelScreen();let finish;
 apiOverrides.set('/api/settings',new Promise(resolve=>finish=resolve));const count=settingsCount();
 const moving=run('navigate("/design?source=B")');await flush();assert.equal(settingsCount(),count+1);
 if(pick){apiOverrides.set('/design/model',{model:pick});await choose(pick);}
 finish(config(picks.W));await moving;await flush();chip(pick||picks.W);
}
console.log('PASS delayed start settings uses the response unless a newer local pick owns the choice');

for(const pick of [null,picks.U]) {
 await modelScreen();
 if(pick){apiOverrides.set('/design/model',{model:pick});await choose(pick);}
 let deny;apiOverrides.set('/api/settings',new Promise((resolve,reject)=>deny=reject));
 const moving=run('navigate("/design?source=B")');await flush();deny(new Error('start settings unavailable'));await moving;await flush();
 chip(pick||picks.S);assert.match($('toasts').textContent,/start settings unavailable/);
 const text=$('design-text');assert.equal(text.disabled,false);text.value='still editable';text.dispatchEvent({type:'input'});await flush();
 assert.equal(composeRecords.get(0).text,'still editable');
}
console.log('PASS settings failure still opens an editable new chat with the latest known server or local start');

await modelScreen();let denyPick;
apiOverrides.set('/design/model',new Promise((resolve,reject)=>denyPick=reject));
await choose(picks.U);denyPick(new Error('pick not saved'));await flush();assert.match($('toasts').textContent,/pick not saved/);
await move('/design?source=B');chip(picks.U);
await move('/design/1?source=B');chip(model);await move('/design?source=B');chip(picks.S);
console.log('PASS failed pick is visible as an error and supplies exactly one new-chat start before server authority returns');
await modelScreen(false);
const oldDraft={text:'untouched old key',files:[]};composeRecords.set('B:0',oldDraft);composeRecords.set(':0',oldDraft);
let finishFile;const slowFile=new File(['pending bytes'],'pending.txt',{type:'text/plain'});
slowFile.arrayBuffer=()=>new Promise(resolve=>finishFile=()=>resolve(new TextEncoder().encode('pending bytes').buffer));
$('design-text').value='pending draft';$('design-text').dispatchEvent({type:'input'});
$('design-file-input').dispatchEvent({type:'change',target:{files:[slowFile],value:''}});await flush();
await projectPick('A');
assert.equal($('design-text').value,'pending draft');finishFile();await flush();
assert.match($('design-files').textContent,/pending.txt/);assert.equal(await composeRecords.get(0).files[0].blob.text(),'pending bytes');
assert.deepEqual(composeRecords.get('B:0'),oldDraft);assert.deepEqual(composeRecords.get(':0'),oldDraft);
console.log('PASS pending attachment follows the shared draft across project changes without migrating or clearing old project-zero keys');
for(const outcome of [400,503,'transport']) {
 await modelScreen(false);
 await projectPick('A');
 const text='same draft after '+outcome,bytes='retry bytes';
 $('design-text').value=text;$('design-text').dispatchEvent({type:'input'});
 $('design-file-input').dispatchEvent({type:'change',target:{files:[new File([bytes],'retry.txt',{type:'text/plain'})],value:''}});await flush();
 const fetchBase=F.context.fetch;let first=true;
 apiOverrides.set('/design/send',{error:'first send not accepted'});
 F.context.fetch=async(path,options)=>{
  const response=await fetchBase(path,options);
  if(new URL(path,F.location).pathname==='/design/send'&&first) {
   first=false;
   if(outcome==='transport')throw Error('send connection lost');
   return {...response,status:outcome,ok:false};
  }
  return response;
 };
 const before=writes.length;$('design-send').click();await flush();
 assert.equal(writes.length,before+1);const original=writes.at(-1),body=JSON.parse(original.options.body);
 assert.equal(original.url.searchParams.get('project'),'A');
 assert.match($('design-error').textContent,outcome==='transport'?/전송 결과 미확인/:/first send not accepted/);
 await projectPick('B');
 assert.equal($('design-project').value,'B');assert.equal($('design-text').value,outcome===400?text:'');
 assert.match((outcome===400?$('design-files'):document.querySelector('.design-local-messages')).textContent,/retry.txt/);chip(picks.S);
 apiOverrides.set('/design/send',{chat:1,turn:1});(outcome===400?$('design-send'):document.querySelector('[data-local-action]')).click();await flush();
 assert.equal(writes.length,before+2);const next=writes.at(-1),nextBody=JSON.parse(next.options.body),target=outcome===400?'B':'A';
 assert.equal(next.url.searchParams.get('project'),target,'retry destination must follow certainty and source identity');
 if(outcome===400) {
  assert.notEqual(nextBody.request_id,body.request_id,'a new destination is a new request');
  assert.deepEqual({...nextBody,request_id:body.request_id},body,'project change must retain the full draft payload');
 }else assert.deepEqual(nextBody,body,'uncertain results must keep the exact request_id and payload');
 assert.equal(F.location.searchParams.get('source'),target);assert.equal(composeRecords.get(0),undefined);
 F.context.fetch=fetchBase;
}
console.log('PASS new-chat retries: confirmed rejection retargets unchanged text/attachment/model with a new request; server and transport uncertainty keep the original source and exact request');
if(process.argv[2]) {
 const request=(path,options={})=>fetch(new URL(path,process.argv[2]),{...options,headers:{...options.headers,Origin:'http://localhost:1234'}});
 const settings=await (await request('/api/settings')).json(),start=settings.design_model;
 assert.equal(start.model,'gpt-6.1-sol');assert.deepEqual(settings.models_shown,process.argv[3]==='invalid'?['codex:second']:[]);
 composeRecords.clear();apiOverrides.set('/api/settings',settings);
 boot('http://fixture.invalid/design?source=A',undefined,false,D);await flush();chip(start);
 const saves=modelSaves().length;
 if(process.argv[3]==='invalid') {
  const picked=await request('/design/model',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({chat:0,model:{provider:'codex',model:'second',effort:'low',service_tier:'priority'}})});
  assert.equal(picked.status,200);assert.equal((await (await request('/api/settings')).json()).design_model.model,'second');
 }
 chip(start);
 const baseFetch=F.context.fetch;let finish;
 const sent=new Promise(resolve=>finish=resolve);
 F.context.fetch=async(path,options)=>{
  if(new URL(path,F.location).pathname!=='/design/send')return baseFetch(path,options);
  const response=await request('/design/send',options),body=await response.json();
  finish({status:response.status,body,payload:JSON.parse(options.body)});
  return {...F.response(body),ok:response.ok,status:response.status};
 };
 $('design-text').value='reviewer start snapshot';$('design-text').dispatchEvent({type:'input'});
 $('design-send').click();const result=await sent;await flush();
 assert.deepEqual(result.payload.model,{...start,service_tier:start.service_tier||''},'the screen must freeze its start even after a remote pick');
 assert.equal(result.status,200,JSON.stringify(result.body));assert.deepEqual(result.body.input.model,start);
 assert.equal(modelSaves().length,saves,'opening and sending must not save a pick');
 assert.equal(composeRecords.get(0),undefined);F.context.fetch=baseFetch;
 console.log('PASS real server accepts the screen reviewer snapshot outside shown models, including an invalid last pick and later remote selection');
}
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped console.js/design.js with isolated DOM/API/IndexedDB');
