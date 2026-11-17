import assert from 'node:assert/strict';
import {File} from 'node:buffer';
import * as F from './console_dom_fixture.mjs';
import {composeStore} from './console_compose_fixture.mjs';
const {boot,run,flush,move,$,document,Element,dispatch,windowHandlers,mediaDefaults,mediaChange,viewport,viewportEvent,apiOverrides,writes}=F;
const coarse='(hover: none), (pointer: coarse)';
mediaDefaults.set(coarse,true);
let reloads=0,identifier=0;
function trackReload(){F.location.reload=()=>{reloads++;};}
async function phone(path='http://fixture.invalid/tasks',design=null){
 viewport.scale=1;boot(path,undefined,false,design);run('window.innerWidth=390');await flush();trackReload();reloads=0;
 $('content').computedStyle={overflowY:'auto'};$('content').scrollHeight=1000;$('content').scrollTop=0;
 const target=new Element('p');target.textContent='본문에서 당깁니다';$('content').append(target);return target;
}
function point(x=100,y=100,id=identifier){return {identifier:id,clientX:x,clientY:y};}
function touch(type,target,x=100,y=100,extra={}){
 const end=type==='touchend'||type==='touchcancel';
 const event=new F.context.Event(type,{bubbles:true,cancelable:true});
 Object.assign(event,{touches:end?[]:[point(x,y)],changedTouches:[point(x,y)],...extra});
 target.dispatchEvent(event);return event;
}
function start(target,extra={}){identifier++;return touch('touchstart',target,100,100,extra);}
function motion(target,dy=100,extra={}){return touch('touchmove',target,100,100+dy,extra);}
function release(target,dy=100,extra={}){return touch('touchend',target,100,100+dy,extra);}
async function pull(target,dy=100){start(target);motion(target,dy);release(target,dy);await flush();}
const status=()=>document.querySelector('.pull-refresh-state');
let target=await phone('http://fixture.invalid/tasks?q=needle&source=A#detail');const address=F.location.href;
target.addEventListener('touchmove',event=>event.stopPropagation());
assert.notEqual(start(target).defaultPrevented,true,'start must leave native input alone');
assert.notEqual(motion(target,3).defaultPrevented,true,'jitter is not owned');
assert.equal(motion(target,40).defaultPrevented,true);assert.equal(status()?.getAttribute('role'),'status');assert.match(status().textContent,/당겨서 새로고침/);
assert.equal(motion(target,100).defaultPrevented,true);assert.match(status().textContent,/놓으면 새로고침/);
await flush();assert.equal(reloads,0,'crossing the distance without release must not reload');
release(target,88);await flush();assert.equal(reloads,1);assert.equal(F.location.href,address);
release(target);await flush();assert.equal(reloads,1,'a duplicated end must not reload twice');
assert.equal(writes.filter(w=>w.url.pathname==='/settings/language').length,0);
console.log('PASS pull release: current URL once, capture consumption and accessible pull/ready transitions');

for(const [name,sequence] of [
 ['short',node=>{motion(node,87);release(node,87);}],
 ['retreat',node=>{motion(node,110);motion(node,30);assert.match(status().textContent,/당겨서 새로고침/);release(node,30);}],
 ['final retreat',node=>{motion(node,110);release(node,20);}],
 ['horizontal',node=>{touch('touchmove',node,140,105);motion(node,120);release(node,120);}],
 ['upward',node=>{motion(node,-30);motion(node,120);release(node,120);}],
 ['not cancelable',node=>{const e=new F.context.Event('touchmove',{bubbles:true,cancelable:false});Object.assign(e,{touches:[point(100,220)],changedTouches:[point(100,220)]});node.dispatchEvent(e);assert.equal(e.defaultPrevented,false);release(node,120);}],
 ['another identifier',node=>{motion(node,110,{touches:[point(100,210,identifier+1)]});release(node,110,{changedTouches:[point(100,210,identifier+1)]});}],
 ['two fingers',node=>{motion(node,110,{touches:[point(),point(120,210,identifier+1)]});release(node,110);}],
 ['additional start',node=>{motion(node,110);touch('touchstart',node,120,210,{touches:[point(),point(120,210,identifier+1)]});release(node,110);}]
]){
 target=await phone();start(target);sequence(target);await flush();assert.equal(reloads,0,name);
 await pull(target);assert.equal(reloads,1,name+' must allow the next independent input');
}
console.log('PASS short/retreated/final sample, locked direction, noncancelable, identifier and multiple fingers; next input');

for(const [name,make] of [
 ['input',()=>new Element('input')],['textarea',()=>new Element('textarea')],['select',()=>new Element('select')],
 ['WA input',()=>new Element('wa-input')],['WA select',()=>new Element('wa-select')],
 ['button',()=>new Element('button')],
 ['common label',()=>{const box=new Element();box.innerHTML=F.V.smallButton('동작');return box.firstElementChild;}],
 ['common icon',()=>{const box=new Element();box.innerHTML=F.V.actionButton('연결 해제','provider-disconnect');return box.firstElementChild;}],
 ['disabled common icon',()=>{const box=new Element();box.innerHTML=F.V.actionButton('연결 해제','provider-disconnect','disabled');return box.firstElementChild;}],['link',()=>{const n=new Element('a');n.setAttribute('href','/done');return n;}],
 ['image',()=>new Element('img')],['semantic image',()=>{const n=new Element('canvas');n.setAttribute('role','img');return n;}],
 ['iframe',()=>new Element('iframe')],['slider',()=>{const n=new Element();n.setAttribute('role','slider');return n;}],
 ['editable',()=>{const n=new Element();n.setAttribute('contenteditable','true');return n;}],
 ['attachment',()=>{const n=new Element();n.className='design-file';return n;}],
 ['resize',()=>{const n=new Element();n.className='column-size';return n;}],
 ['panel resize',()=>{const n=new Element();n.className='panel-size';return n;}],
 ['order handle',()=>{const n=new Element();n.className='order-handle';return n;}],
 ['draggable',()=>{const n=new Element();n.setAttribute('draggable','true');return n;}]
]){
 target=await phone();const owner=make(),child=new Element('span');owner.append(child);$('content').append(owner);
 start(child);assert.notEqual(motion(child).defaultPrevented,true,name+' is native');release(child);await flush();assert.equal(reloads,0,name);owner.remove();
 await pull(target);assert.equal(reloads,1,name+' does not poison later input');
}
for(const [name,prepare] of [
 ['PC width',()=>run('window.innerWidth=1200')],['fine pointer',()=>mediaChange(coarse,false)],
 ['zoomed',()=>{viewport.scale=2;}],['hidden',()=>{document.hidden=true;}],
 ['text selection',()=>{document.selection='  ';}],
 ['editor focus',()=>{const field=new Element('textarea');$('content').append(field);field.focus();}],
 ['WA input focus',()=>{const field=new Element('wa-input');$('content').append(field);field.focus();}],
 ['WA select open',()=>{$('project-filter').open=true;}],
 ['inbox',()=>{$('inbox').hidden=false;}],['popover',()=>{$('theme-menu').show();}],
 ['dialog',()=>{const dialog=new Element('dialog');document.body.append(dialog);dialog.showModal();}]
]){
 target=await phone();prepare();start(target);assert.notEqual(motion(target).defaultPrevented,true,name);release(target);await flush();assert.equal(reloads,0,name);
}
console.log('PASS native targets and descendants, selected text, editor focus, phone mode, zoom, hidden and open surfaces');

for(const [name,outerTop,innerTop,height] of [['outer scroll',20,0,1000],['inner scroll',0,20,1000],['top',0,0,1000],['elastic top',-10,-5,1000],['no overflow',0,0,100]]){
 target=await phone();const outer=new Element(),inner=new Element();outer.computedStyle=inner.computedStyle={overflowY:'auto'};outer.scrollHeight=1000;inner.scrollHeight=height;outer.clientHeight=inner.clientHeight=100;
 $('content').append(outer);outer.append(inner);inner.append(target);outer.scrollTop=outerTop;inner.scrollTop=innerTop;
 await pull(target);assert.equal(reloads,outerTop>0||innerTop>0?0:1,name);assert.equal(outer.scrollTop,outerTop);assert.equal(inner.scrollTop,innerTop);
}
target=await phone();const outside=new Element('p');document.body.append(outside);await pull(outside);assert.equal(reloads,0,'outside stage is not a candidate');outside.remove();
console.log('PASS fixed visible stage scroll path: nested top, either scrolled ancestor, elastic top and no actual overflow');

for(const [name,cancel] of [
 ['cancel',node=>touch('touchcancel',node)],['blur',()=>windowHandlers.blur()],
 ['hidden',()=>{document.hidden=true;dispatch('visibilitychange',{target:document});document.hidden=false;}],
 ['viewport resize',()=>viewportEvent('resize')],['viewport scroll',()=>viewportEvent('scroll')],
 ['layout',()=>{mediaChange(coarse,false);mediaChange(coarse,true);}],
 ['zoom',()=>{viewport.scale=2;}],['scroll path moved',()=>$('content').scrollTop=10],
 ['removed target',node=>node.remove()],
 ['removed ancestor',()=>{const content=$('content');content.remove();$('content-wrap').append(content);}],
 ['hidden ancestor',()=>$('content').hidden=true],
 ['inert ancestor',()=>$('stage').inert=true],
 ['surface opens',()=>{$('theme-menu').show();}],
 ['WA select opens',()=>{$('project-filter').open=true;}],
 ['address round trip',async()=>{await move('/done');await move('/tasks');}],
 ['navigation generation',()=>run('state.navigation++')]
]){
 target=await phone();start(target);motion(target,110);await cancel(target);await flush();release(target,110);await flush();assert.equal(reloads,0,name);
 if(!target.isConnected)$('content').append(target);
 $('content').hidden=false;$('stage').inert=false;$('content').scrollTop=0;viewport.scale=1;$('theme-menu').hide();$('project-filter').open=false;await flush();
 trackReload();await pull(target);assert.equal(reloads,1,name+' leaves the next independent input usable without a new shell');
}
console.log('PASS cancellation: touchcancel/blur/hidden/viewport/layout/zoom/scroll/removal/inactivation/surface/address/navigation');

let finishIdle,idleCalls=0;
const idleDesign={create:()=>({draw:async()=>{},chatIdle:()=>{idleCalls++;return new Promise(resolve=>finishIdle=resolve);}})};
target=await phone(undefined,idleDesign);await pull(target);assert.equal(idleCalls,1);assert.equal(reloads,0);assert.equal(document.body.inert,true);assert.match(status().textContent,/새로고침 중/);
await pull(target);assert.equal(idleCalls,1,'another pull must not enter the pending leave');
$('language').click();$('language-menu').querySelector('[data-language="en"]').click();await flush();assert.equal(writes.filter(w=>w.url.pathname==='/settings/language').length,0);
finishIdle(false);await flush();assert.equal(reloads,1);
for(const name of ['navigate away and back','hidden during wait']){
 target=await phone(undefined,idleDesign);await pull(target);assert.equal(reloads,0);
 if(name==='navigate away and back'){await move('/done');await move('/tasks');trackReload();}
 else {document.hidden=true;dispatch('visibilitychange',{target:document});document.hidden=false;}
 finishIdle(false);await flush();assert.equal(reloads,0,name);assert.equal(document.body.inert,false);assert.equal(run('state.languageBusy'),false);
}
console.log('PASS async idle wait, duplicate pull/language lock and stale navigation/hidden completion');

target=await phone();$('content').append(new Element('textarea'));const draft=$('content').querySelector('textarea');draft.value='남길 글';draft.selectionStart=2;draft.selectionEnd=4;
const anchor=new Element('button');$('content').append(anchor);anchor.focus();
await pull(target);let dialog=$('pull-refresh-confirm');assert.ok(dialog?.open);assert.equal(reloads,0);assert.match(dialog.textContent,/새로고침하면 작성 중인 내용이 사라질 수 있습니다. 계속할까요\?/);
dialog.querySelector('[data-action="dialog-cancel"]').click();await flush();assert.equal(reloads,0);assert.equal(document.body.inert,false);assert.equal(draft.value,'남길 글');assert.equal(draft.selectionStart,2);assert.equal(draft.selectionEnd,4);assert.equal(document.activeElement,anchor);
await pull(target);dialog=$('pull-refresh-confirm');dialog.open=false;await flush();assert.equal(reloads,0);assert.equal(draft.value,'남길 글');
await pull(target);$('pull-refresh-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();assert.equal(reloads,1);
console.log('PASS dirty cancel/public dialog dismissal/confirm preserves value, selection, focus and inert on cancellation');
for(const name of ['confirmation navigation','confirmation hidden']){
 target=await phone();const field=new Element('textarea');field.value='확인 중 남길 글';$('content').append(field);await pull(target);assert.ok($('pull-refresh-confirm'));
 if(name==='confirmation navigation'){await move('/done');await move('/tasks');trackReload();}
 else {document.hidden=true;dispatch('visibilitychange',{target:document});document.hidden=false;}
 await flush();assert.equal($('pull-refresh-confirm'),null,name);assert.equal(reloads,0,name);assert.equal(document.body.inert,false);assert.equal(run('state.languageBusy'),false);
}
target=await phone();const field=new Element('textarea');field.value='오류에도 남길 글';$('content').append(field);
F.location.reload=()=>{throw new Error('reload denied');};await pull(target);$('pull-refresh-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();
assert.equal(field.value,'오류에도 남길 글');assert.equal(document.body.inert,false);assert.equal(run('state.languageBusy'),false);assert.match($('toasts').textContent,/reload denied/);
trackReload();await pull(target);$('pull-refresh-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();assert.equal(reloads,1);
console.log('PASS confirmation navigation/hidden cancels promptly, reload error keeps input and allows retry');

target=await phone();run('const originalChatIdle=design.chatIdle;design.chatIdle=async()=>{throw new Error("draft disk full");}');await pull(target);assert.equal(reloads,0);assert.equal(document.body.inert,false);assert.equal(run('state.languageBusy'),false);assert.match($('toasts').textContent,/draft disk full/);
run('design.chatIdle=originalChatIdle');await pull(target);assert.equal(reloads,1,'failure must allow a new attempt');
target=await phone();$('stage').inert=true;await pull(target);assert.equal(reloads,0,'an already inert stage cannot start');assert.equal($('stage').inert,true);
console.log('PASS idle errors use fail and unlock; inactive stage cannot begin');

// A real settings writer must finish before either confirmation or reload.
target=await phone();$('content').innerHTML='<p id="pull-settings">본문</p>'+F.V.limitsCard({max_parallel_tasks:2,compaction_percent:80,run_idle_timeout:'30m',human_wait:'20m',max_fix_rounds:2});target=$('pull-settings');
run('state.settings={limits:{max_parallel_tasks:2,compaction_percent:80,human_wait:"20m"}}');for(const id of ['max-parallel-tasks','max-fix-rounds'])$(id).validity={valid:true};$('max-parallel-tasks').value='3';$('max-parallel-tasks').dispatchEvent({type:'input',bubbles:true});
let finishSettings;apiOverrides.set('/settings/limits',new Promise(resolve=>finishSettings=resolve));apiOverrides.set('/api/settings',{revision:'saved'});
await pull(target);assert.equal(reloads,0);assert.equal($('pull-refresh-confirm'),null);assert.equal(writes.at(-1).url.pathname,'/settings/limits');
finishSettings({});await flush();assert.ok($('pull-refresh-confirm'));$('pull-refresh-confirm').querySelector('[data-action="dialog-cancel"]').click();await flush();assert.equal($('max-parallel-tasks').value,'3');assert.equal(reloads,0);apiOverrides.delete('/settings/limits');
console.log('PASS settings flush precedes risk confirmation and cancel retains actual edited settings');
// A navigation attempt must cancel the leave while its settings writer is still blocked.
target=await phone();$('content').innerHTML='<p id="pull-settings">본문</p>'+F.V.limitsCard({max_parallel_tasks:2,compaction_percent:80,run_idle_timeout:'30m',human_wait:'20m',max_fix_rounds:2});target=$('pull-settings');
run('state.settings={limits:{max_parallel_tasks:2,compaction_percent:80,human_wait:"20m"}}');for(const id of ['max-parallel-tasks','max-fix-rounds'])$(id).validity={valid:true};$('max-parallel-tasks').value='3';$('max-parallel-tasks').dispatchEvent({type:'input',bubbles:true});
apiOverrides.set('/settings/limits',new Promise(resolve=>finishSettings=resolve));await pull(target);assert.equal(document.body.inert,true);
const moving=run('navigate("/done")');await flush();assert.equal(F.location.pathname,'/tasks');assert.equal(document.body.inert,false);assert.equal(run('state.languageBusy'),false);assert.equal(reloads,0);
finishSettings({});await moving;await flush();trackReload();assert.equal(reloads,0);assert.equal($('pull-refresh-confirm'),null);apiOverrides.delete('/settings/limits');
console.log('PASS navigation generation cancels even before the pending settings flush permits an address change');

target=await phone();$('content').innerHTML='<p id="pull-settings">본문</p>'+F.V.limitsCard({max_parallel_tasks:2,compaction_percent:80,run_idle_timeout:'30m',human_wait:'20m',max_fix_rounds:2});target=$('pull-settings');
run('state.settings={limits:{max_parallel_tasks:2,compaction_percent:80,human_wait:"20m"}}');for(const id of ['max-parallel-tasks','max-fix-rounds'])$(id).validity={valid:true};$('max-parallel-tasks').value='3';$('max-parallel-tasks').dispatchEvent({type:'input',bubbles:true});
run(`const settingsFetch=fetch;fetch=async(path,options)=>path==='/settings/limits'?{ok:false,status:500,text:async()=>JSON.stringify({error:'settings disk full'})}:settingsFetch(path,options);`);
await pull(target);assert.equal(reloads,0);assert.ok($('pull-refresh-confirm'));assert.ok(run('state.saveDrafts.size')>0);
$('pull-refresh-confirm').querySelector('[data-action="dialog-cancel"]').click();await flush();assert.equal($('max-parallel-tasks').value,'3');assert.equal(reloads,0);assert.equal(document.body.inert,false);
await pull(target);$('pull-refresh-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();assert.equal(reloads,1);
console.log('PASS failed settings save still asks; only explicit risk acceptance may reload');

const store=await composeStore(),model={provider:'codex',model:'test',effort:'high'};
const attachmentKey=id=>id+':files';
const storedFiles=id=>store.records.get(attachmentKey(id))?.files||[];
F.snapshot.providers=[{id:'codex',name:'Codex',connected:true}];apiOverrides.set('/api/settings',{roles:{reviewer:[model]},models:{codex:[]}});apiOverrides.set('/api/design',{chats:[{id:1,title:'chat',project:'A'}]});apiOverrides.set('/api/design/1?project=A',{chat:{id:1,model},turns:[],drafts:[]});
async function conversation(){await phone('http://fixture.invalid/design/1?source=A',store.D);assert.ok($('design-text'));}
await conversation();let finishFile;
class WaitingFile extends File{arrayBuffer(){return new Promise(resolve=>finishFile=()=>super.arrayBuffer().then(resolve));}}
$('design-file-input').dispatchEvent({type:'change',target:{files:[new WaitingFile(['saved attachment bytes'],'draft.txt',{type:'text/plain'})],value:''}});await flush();
await move('/tasks');trackReload();target=$('content');await pull(target);assert.equal(reloads,0);assert.equal($('pull-refresh-confirm'),null);assert.equal(document.body.inert,true);
finishFile();await flush();if($('pull-refresh-confirm')){$('pull-refresh-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();}assert.equal(reloads,1);assert.equal(await storedFiles(1)[0].blob.text(),'saved attachment bytes');
await conversation();assert.match($('design-files').textContent,/draft.txt/);
await pull($('content'));assert.ok($('pull-refresh-confirm'));$('pull-refresh-confirm').querySelector('[data-action="dialog-cancel"]').click();await flush();assert.equal(reloads,0);assert.match($('design-files').textContent,/draft.txt/);assert.equal(await storedFiles(1)[0].blob.text(),'saved attachment bytes');
store.setHoldWrites(true);$('design-text').value='저장한 새로고침 초안';$('design-text').dispatchEvent({type:'input'});await flush();assert.equal(store.held.length,1);
await move('/tasks');trackReload();await pull($('content'));assert.equal(reloads,0);assert.equal($('pull-refresh-confirm'),null);
store.setHoldWrites(false);store.held.splice(0).forEach(finish=>finish());await flush();assert.ok($('pull-refresh-confirm'));$('pull-refresh-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();assert.equal(reloads,1);
await conversation();assert.equal($('design-text').value,'저장한 새로고침 초안');assert.match($('design-files').textContent,/draft.txt/);assert.equal(await storedFiles(1)[0].blob.text(),'saved attachment bytes');
console.log('PASS actual attachment decode and IndexedDB draft waits; new shell restores text and Blob bytes');
// The shipped answer markup includes an ancestor without its own CSS box.
store.records.clear();apiOverrides.set('/api/design/1?project=A',{chat:{id:1,model},turns:[{id:1,text:'질문',answer:'답 본문의 일반 글',delivery:'done',created_at:'2026-01-01T00:00:00Z',answered_at:'2026-01-01T00:00:01Z'}],drafts:[]});
await conversation();const column=document.querySelector('.design-answer-column');assert.ok(column);column.computedStyle={display:'contents'};
const answer=column.querySelector('.design-bubble p');assert.ok(answer);start(answer);assert.equal(motion(answer).defaultPrevented,true);release(answer);await flush();
if($('pull-refresh-confirm')){$('pull-refresh-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();}assert.equal(reloads,1,'a visible answer remains a pull target beneath a boxless ancestor');
for(const [name,hide,show] of [
 ['display none',()=>{column.computedStyle.display='none';},()=>{column.computedStyle.display='contents';}],
 ['hidden',()=>{column.hidden=true;},()=>{column.hidden=false;}],
 ['inert',()=>{column.inert=true;},()=>{column.inert=false;}]
]){
 const before=reloads;start(answer);motion(answer);hide();await flush();release(answer);await flush();assert.equal(reloads,before,name+' still cancels a boxless path');
 show();await flush();await pull(answer);if($('pull-refresh-confirm')){$('pull-refresh-confirm').querySelector('[data-action="dialog-confirm"]').click();await flush();}assert.equal(reloads,before+1,name+' does not disable the next input');
}
console.log('PASS shipped answer beneath display:contents is eligible; none/hidden/inert still cancel and next input works');

// Fail the actual IndexedDB transaction after the originating editor has left.
apiOverrides.set('/api/design/1?project=A',{chat:{id:1,model},turns:[],drafts:[]});
apiOverrides.set('/api/design/2?project=A',{chat:{id:2,model},turns:[],drafts:[]});
for(const failure of ['attachment','text']){
 store.records.clear();store.setFailWrites(true);await conversation();
 if(failure==='attachment'){
  $('design-file-input').dispatchEvent({type:'change',target:{files:[new WaitingFile(['unsaved bytes'],'unsaved.txt',{type:'text/plain'})],value:''}});await flush();
  await move('/tasks');trackReload();assert.equal(run('languageDirty()'),false);await pull($('content'));assert.equal(reloads,0);assert.equal($('pull-refresh-confirm'),null);
  finishFile();await flush();
 }else{
  store.setHoldWrites(true);$('design-text').value='다른 작성창 뒤에도 남길 글';$('design-text').dispatchEvent({type:'input'});await flush();assert.equal(store.held.length,1);
  const pendingMove=move('/design/2?source=A');await flush();
  store.setHoldWrites(false);store.held.splice(0).forEach(finish=>finish());await pendingMove;trackReload();
  assert.equal($('design-text').value,'','the replacement editor must be clean');await move('/tasks');trackReload();assert.equal(run('languageDirty()'),false);await pull($('content'));await flush();
 }
 assert.equal(reloads,0,failure+' storage failure must not silently reload');assert.ok($('pull-refresh-confirm'),failure+' must retain risk after DOM replacement');assert.equal(store.records.size,0);
 $('pull-refresh-confirm').querySelector('[data-action="dialog-cancel"]').click();await flush();assert.equal(document.body.inert,false);assert.equal(reloads,0);
 await move('/design/1?source=A');trackReload();
 if(failure==='attachment'){
  assert.match($('design-files').textContent,/unsaved.txt/);
  // Text edits only write the text key; a new attachment change persists the retained bytes.
  store.setFailWrites(false);$('design-text').value='첨부를 남김';$('design-text').dispatchEvent({type:'input'});await flush();
  assert.equal(store.records.has(attachmentKey(1)),false);
  $('design-file-input').dispatchEvent({type:'change',target:{files:[new File(['retry bytes'],'retry.txt',{type:'text/plain'})],value:''}});await flush();
  assert.equal(await storedFiles(1)[0].blob.text(),'unsaved bytes');
 }else{
  assert.equal($('design-text').value,'다른 작성창 뒤에도 남길 글');
  store.setFailWrites(false);$('design-text').value+='!';$('design-text').dispatchEvent({type:'input'});await flush();assert.equal(store.records.get(1).text,'다른 작성창 뒤에도 남길 글!');
 }
}
console.log('PASS actual invisible attachment and replaced-editor IndexedDB failures require risk confirmation; cancel retains text/bytes and later save works');
// A rejected send can restore A while the returned editor has already queued B.
store.records.clear();store.setFailWrites(false);await conversation();
const sentText='거절된 원문 A',editedText='복원 후 편집한 초안 B';
const httpSend=run(`(()=>{
 let arrived,finish;const entered=new Promise(resolve=>arrived=resolve),reply=new Promise(resolve=>finish=resolve),original=fetch;
 fetch=(path,options)=>new URL(path,location).pathname==='/design/send'?(arrived(options),reply):original(path,options);
 return {entered,reject:()=>finish({ok:false,status:400,text:async()=>JSON.stringify({error:'send rejected'})})};
})()`);
$('design-text').value=sentText;$('design-text').dispatchEvent({type:'input'});await flush();assert.equal(store.records.get(1).text,sentText);
$('design-send').click();const sentOptions=await httpSend.entered;await flush();assert.equal(JSON.parse(sentOptions.body).text,sentText);
const requestKey=[...store.records.keys()].find(key=>String(key).startsWith('send:1:'));
assert.ok(requestKey,'the actual send must persist its request');assert.equal(store.records.get(requestKey).payload.text,sentText);assert.equal(store.records.has(1),false,'sending consumed the original draft');
await move('/tasks');trackReload();
const restoring=store.holdOperation(op=>op.kind==='put'&&op.key===1&&op.value.text===sentText);
httpSend.reject();const restoredOperation=await restoring.entered;assert.equal(restoredOperation.value.text,sentText);assert.equal(store.records.has(1),false);
await move('/design/1?source=A');trackReload();assert.equal($('design-text').value,sentText,'the live pending restore is visible before its write completes');
const failingEdit=store.holdOperation(op=>op.kind==='put'&&op.key===1&&op.value.text===editedText);
$('design-text').value=editedText;$('design-text').dispatchEvent({type:'input'});await flush();assert.equal(store.records.has(1),false);
restoring.finish();const editedOperation=await failingEdit.entered;
assert.equal(editedOperation.value.text,editedText);assert.equal(store.records.get(1).text,sentText,'A persisted successfully before the B write');
assert.equal(store.records.has(requestKey),false,'request deletion succeeds independently of the following draft write');
assert.ok(store.operations.some(op=>op.kind==='delete'&&op.key===requestKey&&op.completed));
failingEdit.finish(new Error('only B cannot be stored'));await flush();assert.equal(store.records.get(1).text,sentText);
await move('/design/2?source=A');assert.equal($('design-text').value,'','a replacement conversation must not provide the dirty signal');
await move('/tasks');trackReload();assert.equal(run('languageDirty()'),false);await pull($('content'));
assert.equal(reloads,0,'a failed B write must prevent silent reload after successful A restoration and request deletion');assert.ok($('pull-refresh-confirm')?.open);
$('pull-refresh-confirm').querySelector('[data-action="dialog-cancel"]').click();await flush();assert.equal(document.body.inert,false);assert.equal(reloads,0);
await move('/design/1?source=A');trackReload();assert.equal($('design-text').value,editedText,'cancel must restore B, not the older persisted A');
$('design-text').value=editedText+'!';$('design-text').dispatchEvent({type:'input'});await flush();assert.equal(store.records.get(1).text,editedText+'!');assert.equal(store.records.has(requestKey),false);
console.log('PASS rejected actual send: invisible A put and request delete succeed, later B put fails; clean-page pull asks and cancel retains B for successful editing');
console.log('Environment: '+process.version+' '+process.platform+'/'+process.arch+'; shipped console/design modules with isolated DOM/API/IndexedDB; native touch/layout not exercised');
