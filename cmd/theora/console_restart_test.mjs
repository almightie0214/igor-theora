import assert from 'node:assert/strict';
import {File} from 'node:buffer';
import {webcrypto} from 'node:crypto';
import {document as shell,run,flush,move} from './console_dom_fixture.mjs';
const $=id=>shell.getElementById(id),keyed=k=>$('toasts').children.find(n=>n.dataset.toastKey===(['rebuild','engine-restart'].includes(k)?k+':engine':k));
await move('/tasks?view=status');
run(`
 const restartFetch=fetch,restartData=JSON.parse(JSON.stringify(state.snapshot));
 let restartFault='',restartNow=0,restartID=0,restartReloads=0;
 const restartTimers=new Map();
 setTimeout=(fn,ms)=>{const id=++restartID;restartTimers.set(id,{fn,at:restartNow+ms});return id;};
 clearTimeout=id=>restartTimers.delete(id);
 fetch=async(path,opts)=>{
  if(path===restartFault)return {ok:false,status:503,text:async()=>path+' unavailable'};
  if(path==='/api/snapshot')return {ok:true,json:async()=>structuredCloneRestart()};
  return restartFetch(path,opts);
 };
 function structuredCloneRestart(){return JSON.parse(JSON.stringify(restartData));}
 location.reload=()=>restartReloads++;
`);
const data=run('restartData');
const advance=async ms=>{run(`restartNow+=${ms}`);for(const [id,t] of [...run('restartTimers')])if(t.at<=run('restartNow')){run('restartTimers').delete(id);t.fn();}await flush();};
const refresh=()=>run('events.handlers.rows({data:JSON.stringify({project:currentProject(),engine:structuredCloneRestart().engine})});refreshOnce()');
data.engine.state='running';data.engine.pid=70;data.engine.rebuild={stage:'building',head:'1234567890'};await refresh();
assert.equal(keyed('rebuild').dataset.message,'엔진 · 새 바이너리 빌드 중');assert.equal(keyed('rebuild').getAttribute('role'),'status');
await advance(5000);assert.ok(keyed('rebuild'),'building stays until the next observation');
run(`toast('unrelated failure','error','unrelated')`);
for(const head of ['1234567890','1234567890','next-candidate']){
 data.engine.rebuild={stage:'ready',head};await refresh();
 assert.equal(keyed('rebuild'),undefined);assert.equal($('engine').querySelector('.eng-label').textContent,'엔진 재시작 대기 중');
 assert.equal($('toasts').children.length,1);assert.equal(keyed('unrelated').getAttribute('role'),'alert');
}
keyed('unrelated').querySelector('.toast-close').onclick();
data.engine.rebuild=null;await refresh();assert.equal(keyed('rebuild'),undefined);
data.engine.rebuild={stage:'failed',head:'1234567890',error:'compile failed'};await refresh();
assert.equal(keyed('rebuild').dataset.message,'엔진 · 빌드 실패 · 12345678 · compile failed');assert.equal(keyed('rebuild').getAttribute('role'),'alert');
await advance(5000);keyed('rebuild').querySelector('.toast-close').onclick();await refresh();assert.equal(keyed('rebuild'),undefined,'dismissed failure must stay closed for same state');
data.engine.rebuild={...data.engine.rebuild,error:'another compile failure'};await refresh();assert.ok(keyed('rebuild'));
data.engine.rebuild={stage:'ready',head:'success'};await refresh();assert.equal(keyed('rebuild'),undefined,'ready closes the previous build alert');
data.engine.rebuild={stage:'failed',head:'retry',error:'retry failed'};await refresh();
data.engine.rebuild=null;await refresh();await advance(5000);assert.ok(keyed('rebuild'),'failure stays until replaced or dismissed');
data.engine.rebuild={stage:'ready',head:'new'};await refresh();assert.equal(keyed('rebuild'),undefined,'a successful candidate replaces even a retained build error');
data.engine.rebuild={stage:'building',head:'newer'};await refresh();assert.equal(keyed('rebuild').getAttribute('role'),'status');
data.engine.rebuild=null;data.engine.state='running';data.engine.restarting=true;await refresh();assert.equal(keyed('engine-restart').dataset.message,'엔진 · 엔진 재시작 중');
await advance(5000);assert.ok(keyed('engine-restart'));data.engine.restarting=false;data.engine.pid=71;data.engine.last_exit=3;await refresh();assert.equal(keyed('engine-restart'),undefined);
assert.equal(keyed('engine-state:engine').dataset.message,'엔진 · 엔진 교체 완료');
await advance(4999);assert.ok(keyed('engine-state:engine'));await advance(1);assert.equal(keyed('engine-state:engine'),undefined);
data.engine.restarting=true;data.engine.state='stopped';await refresh();assert.equal(keyed('engine-restart'),undefined);
run(`toast('ordinary','info','ordinary')`);await advance(4999);assert.ok(keyed('ordinary'));await advance(1);assert.equal(keyed('ordinary'),undefined);
run(`events.handlers.ui()`);assert.equal(keyed('ui').dataset.message,'UI 재시작 중');
await refresh();await advance(5000);assert.ok(keyed('ui'),'old revision must retain UI notice');
for(const fault of ['/api/projects','/api/quotas']){
 run(`restartFault=${JSON.stringify(fault)}`);await refresh();assert.match(keyed('refresh').textContent,/unavailable/);assert.equal(keyed('ui').dataset.message,'UI 재시작 중');
}
run(`restartFault='';const restartView=readPanels;readPanels=async()=>{throw Error('render failed');}`);await refresh();assert.match(keyed('refresh').textContent,/render failed/);
run(`readPanels=restartView`);await refresh();assert.equal(keyed('refresh'),undefined);assert.ok(keyed('ui'));
data.engine.next_ready=true;await refresh();assert.equal($('engine-actions').querySelector('[data-action="ui-restart"]'),null);
$('search').focus();const dialog=shell.createElement('dialog');dialog.open=true;shell.body.append(dialog);run('state.writeBusy=true');
data.engine.ui_revision='new-ui';await run(`screenBase({sources:[{project:currentProject(),snapshot:structuredCloneRestart()}]})`);await flush();
assert.equal(run('restartReloads'),0);assert.equal(keyed('ui'),undefined,'new base closes restart notice without a page reload');
run('events.handlers.ui()');await run(`screenBase({sources:[{project:currentProject(),snapshot:structuredCloneRestart()}]})`);
assert.equal(keyed('ui'),undefined,'identical reconnect base also closes restart notice');assert.equal(run('restartReloads'),0);
data.engine.ui_page='new-page';run(`restartFault='/api/quotas'`);await refresh();await refresh();assert.equal(run('restartReloads'),1);
console.log('PASS building/failed to ready closes rebuild toasts; repeated/changed ready keeps the label without notices; other error/restart/UI/ordinary lifetimes remain; revision-only and identical reconnect bases close ui notice without reload; page reloads once despite focus/dialog/write; quota/render errors remain errors');

const {root,document:doc,Element}=await import('./restart_dom.mjs');
const wideWindow={innerWidth:1024,innerHeight:768,matchMedia:()=>({matches:false}),addEventListener(){}};
globalThis.window=wideWindow;
Element.prototype.hasAttribute=function(name){return this.getAttribute(name)!==undefined;};
const {create}=await import('./restart_design.mjs');
const elementMatches=Element.prototype.matches;
Element.prototype.matches=function(selector){return selector===':popover-open'?!!this.open:elementMatches.call(this,selector);};
Element.prototype.closest=function(selector){for(let node=this;node;node=node.parentElement)if(node.matches(selector))return node;return null;};
globalThis.File=File;if(!globalThis.crypto)Object.defineProperty(globalThis,'crypto',{value:webcrypto});
const createElement=doc.createElement;
let originalWidth=20,previewFault=false;const decoded=[],closed=[],encoded=[];
doc.createElement=tag=>{const n=createElement(tag);if(tag==='canvas'){Object.defineProperty(n,'height',{value:0,writable:true});n.getContext=()=>previewFault?null:({drawImage(){}});n.toBlob=(fn,mime)=>{encoded.push([n.width,n.height]);fn(new Blob(['converted image'],{type:mime}));};}return n;};
globalThis.createImageBitmap=async blob=>{const bytes=Buffer.from(await blob.arrayBuffer());decoded.push(bytes);const original=blob instanceof File;const width=original?originalWidth:bytes.toString()==='converted image'?2000:20;return {width,height:width/2,close(){closed.push(bytes);}};};
const records=new Map(),history=[],reads=[];
// A draft keeps its text and its attachments in separate records under one draft key.
const attachmentKey=id=>id+':files';
const storedFiles=id=>records.get(attachmentKey(id))?.files||[];
const assertDraftDeleted=(id,reason)=>{assert.equal(records.has(id),false,reason);assert.equal(records.has(attachmentKey(id)),false,reason);};
let holdRead=false,writeFault=false,openFault=false;
const database={createObjectStore(){},transaction(_store,mode){
 const tx={objectStore(){return {get:key=>operation('get',key),openCursor:range=>operation('cursor',range),put:(v,key)=>operation('put',key,v),delete:key=>operation('delete',key)};}};
 const operation=(kind,key,value)=>{
  const request={},entries=kind==='cursor'?[...records].filter(([k])=>typeof k==='string'&&k>=key.lower&&k<=key.upper).sort(([a],[b])=>a.localeCompare(b)):[];let index=0;
  const finish=()=>{
   if(mode==='readwrite'&&writeFault){tx.error=Error('quota');tx.onabort?.();return;}
   if(kind==='get')request.result=records.has(key)?structuredClone(records.get(key)):undefined;
   if(kind==='cursor'){
    const entry=entries[index++];request.result=entry?{key:entry[0],value:structuredClone(entry[1]),continue:()=>setImmediate(finish)}:null;
    request.onsuccess?.();if(entry)return;
   }
   if(kind==='put')records.set(key,structuredClone(value));if(kind==='delete')records.delete(key);
   history.push([kind,key]);tx.oncomplete?.();
  };
  setImmediate(()=>{if(kind==='get'&&holdRead)reads.push(finish);else finish();});return request;
 };return tx;
}};
globalThis.IDBKeyRange={bound:(lower,upper)=>({lower,upper})};
globalThis.indexedDB={open(name,version){assert.equal(name,'theora-design');assert.equal(version,1);const req={result:database};setImmediate(()=>openFault?req.onerror?.():req.onsuccess?.());return req;}};
const settle=async()=>{for(let i=0;i<35;i++)await new Promise(r=>setImmediate(r));};
let nextResult=null,posts=[],errors=[],api,settingsReads=0,readBlock=null,readFault='';
const details=new Map();
const detail=id=>details.get(id)||{chat:{id,queue_paused:false,model:{provider:'codex',model:'actual',effort:'high'}},turns:[]};
const config={roles:{reviewer:[{provider:'codex',model:'actual',effort:'high'}]},models:{codex:[],claude:[],xai:[]}};
const init=()=>create(async path=>{
 if(readBlock?.path===path){const block=readBlock;block.started.resolve();await block.release.promise;}
 if(readFault===path)throw Error('chat read unavailable');
 if(path==='/api/settings')settingsReads++;
 if(path==='/api/design')return {chats:[detail(7).chat,detail(8).chat,...(details.has(19)?[detail(19).chat]:[])]};
 if(path==='/api/settings')return config;if(path==='/api/settings/models')return config.models;
 return structuredClone(detail(Number(path.split('/').at(-1))));
},async(path,payload)=>{posts.push({path,payload});const result=nextResult?await nextResult:{status:200,chat:payload.chat||9,turn:99};if(result.status===200){const d=detail(result.chat);if(path==='/design/queue/edit')d.turns=d.turns.map(t=>t.id===result.turn?result.input:t);else d.turns.push({id:result.turn,text:payload.text,answer:'complete',delivery:'done'});details.set(result.chat,d);}return result;},async(path,first)=>{if(first?.current())first.adopt();location.pathname=path;await draw(Number(path.split('/').at(-1)));},e=>errors.push(e),async()=>draw(Number(location.pathname.split('/').at(-1))),()=>0);
const draw=async id=>{location.pathname=id?'/design/'+id:'/design';await api.draw(root,id||0,'running',()=>true);await settle();};
const node=id=>doc.getElementById(id),text=()=>node('design-text'),chips=()=>node('design-files').children;
const input=value=>{text().value=value;text().fire('input');text().oninput();};
const attach=async(name='picture.png')=>{node('design-file-input').onchange({target:{files:[new File(['image'],name,{type:'image/png'})],value:''}});await settle();};
const send=()=>node('design-send').onclick();
const deferred=()=>{let resolve;const promise=new Promise(r=>resolve=r);return {promise,resolve};};
{
for(const id of [7,8])details.set(id,{chat:{...detail(id).chat,title:'Room '+id},turns:[{id:id*10,text:'Question '+id,answer:'Answer '+id,delivery:'done'}],drafts:[{id:'room-'+id,title:'Draft '+id,revision:id,goal_id:'',body:{design:'Draft '+id,tasks:[]}}]});
api=init();await draw(7);
const listNode=root.querySelector('.design-list'),draftToggle=node('design-draft-toggle'),toggleClick=draftToggle.onclick;
const draftPreference=localStorage.getItem('theora.design.draft');
let expectedSettings=1;
listNode.scrollTop=73;listNode.scrollLeft=91;draftToggle.onclick();
const keptList=id=>{
 assert.equal(root.querySelector('.design-list'),listNode);assert.equal(node('design-draft-toggle'),draftToggle);assert.equal(draftToggle.onclick,toggleClick);assert.equal(draftToggle.getAttribute('aria-expanded'),'false');
 assert.equal(listNode.scrollTop,73);assert.equal(listNode.scrollLeft,91);assert.equal(settingsReads,expectedSettings);
 assert.equal(root.querySelector('.design-chat.active')?.getAttribute('href')??null,id?'/design/'+id:null);
};
for(const id of [8,0]) {
 input('old input '+id);await attach('old.png');root.querySelector('.design-draft-body').scrollTop=57;
 const oldText=text(),oldMessages=root.querySelector('.design-messages'),oldDraft=root.querySelector('.design-draft');
 const path=id?'/api/design/'+id:'/api/design';
 if(!id)expectedSettings++;
 readBlock={path,started:deferred(),release:deferred()};const moving=draw(id);await readBlock.started.promise;
 assert.equal(text(),oldText);assert.equal(root.querySelector('.design-messages'),oldMessages);assert.equal(root.querySelector('.design-draft'),oldDraft);
 assert.equal(text().value,'old input '+id);assert.equal(chips().length,1);assert.match(oldMessages.textContent,new RegExp('Answer '+(id===8?7:8)));
 readBlock.release.resolve();await moving;readBlock=null;keptList(id);
 assert.notEqual(text(),oldText);assert.equal(text().value,'');assert.equal(chips().length,0);
 assert.equal(root.querySelector('.design-heading p').textContent,id?'Room '+id:'새 대화');
 assert.equal(root.querySelector('.design-messages').textContent.includes('Answer '+(id===8?7:8)),false);
 if(id){assert.match(root.querySelector('.design-messages').textContent,/Question 8/);assert.match(root.querySelector('.design-messages').textContent,/Answer 8/);}
 else assert.equal(root.querySelector('.design-messages').textContent,'');
 assert.equal(root.querySelector('.design-draft-body').textContent,id?'Draft '+id:'설계자가 초안을 저장하면 여기에 보입니다.');
 assert.equal(root.querySelector('.design-draft-body').scrollTop,0);
}
for(const path of ['/api/design/7','/api/design']) {
 await draw(8);input('before failure');readFault=path;
 await assert.rejects(draw(7),/chat read unavailable/);keptList(8);
 assert.equal(root.querySelector('.design-conversation').children.length,0);assert.equal(root.querySelector('.design-draft').children.length,0);assert.equal(text(),null);
 readFault='';await draw(7);keptList(7);assert.ok(text());assert.equal(text().value,'old input 8');assert.equal(chips().length,1);
}
readFault='/api/design';const errorCount=errors.length;expectedSettings++;await root.querySelector('[data-chat-new]').onclick();await settle();
assert.equal(errors.length,errorCount+1);assert.match(errors.at(-1).message,/chat read unavailable/);keptList(7);
assert.equal(root.querySelector('.design-conversation').children.length,0);assert.equal(root.querySelector('.design-draft').children.length,0);
readFault='';expectedSettings++;await draw(0);keptList(0);assert.ok(text());
localStorage.setItem('theora.design.draft',draftPreference||'');
console.log('PASS design 7 → 8 → new: same list/toggle, both scroll axes, active/title/messages/draft, clean composer, draft top and settings GET on entry/new starts only; delayed reads retain old panes; list/detail failures reject, clear panes, retry same id; new-chat failure reaches fail');
}

{
 const savedDraftPreference=localStorage.getItem('theora.design.draft');
 const narrow={matches:true,listeners:[],addEventListener(t,fn){if(t==='change')this.listeners.push(fn);}};
globalThis.window={innerWidth:390,innerHeight:844,addEventListener(){},matchMedia:q=>q==='(width < 1000px)'?narrow:{matches:false,addEventListener(){}}};
for(const id of [7,8])details.set(id,{chat:{...detail(id).chat,title:'Room '+id},turns:[{id:id*10,text:'Question '+id,answer:'Answer '+id,delivery:'done'}],drafts:[{id:'room-'+id,title:'Draft '+id,revision:id,goal_id:'',body:{design:'Draft '+id,tasks:[]}}]});
root.replaceChildren();api=init();await draw(7);
const list=()=>root.querySelector('.design-list'),body=()=>root.querySelector('.design-conversation'),draft=()=>root.querySelector('.design-draft');
records.clear();
localStorage.setItem('theora.design.draft','open');root.replaceChildren();api=init();await draw(7);
assert.equal(list().hidden,true);assert.equal(body().hidden,false);assert.equal(draft().hidden,true,'a stored draft covered the body a narrow screen entered');
assert.equal(body().inert,false);assert.equal(list().inert,true);assert.equal(draft().inert,true);
const field=text(),listToggle=node('design-list-toggle');input('쓰던 글 seven');field.selectionStart=2;field.selectionEnd=6;await attach('kept.png');
assert.equal(chips().length,1);assert.equal(chips()[0].querySelector('[data-remove-file]')!==null,true);
const blobBytes=async()=>Buffer.from(await storedFiles(7)[0].blob.arrayBuffer()).toString();
listToggle.onclick();await settle();
assert.equal(list().hidden,false);assert.equal(list().inert,false);assert.equal(body().hidden,true);assert.equal(body().inert,true);
assert.equal(node('design-list-back').hidden,false);assert.equal(listToggle.hidden,true);
assert.equal(doc.activeElement,list().querySelector('a.active'),'opening the list did not focus the selected chat');
list().scrollTop=64;
list().querySelectorAll('a').find(a=>a.getAttribute('href')==='/design/7').onclick({button:0});
await draw(7);
assert.equal(body().hidden,false,'selecting the open chat did not return to its body');assert.equal(list().hidden,true);
assert.equal(doc.activeElement.id,'design-list-toggle','selecting the open chat did not focus the list trigger');
assert.equal(text(),field);assert.equal(field.value,'쓰던 글 seven');assert.equal(field.selectionStart,2);assert.equal(field.selectionEnd,6);
assert.equal(chips().length,1,'the attachment was lost when the body returned');assert.equal(await blobBytes(),'image');
listToggle.onclick();await settle();list().scrollTop=64;await draw(7);
assert.equal(list().hidden,false,'a redraw of the same chat closed the list');assert.equal(list().scrollTop,64);
location.pathname='/design/8';await draw(8);
assert.equal(body().hidden,false);assert.equal(list().hidden,true,'the selected chat left the list covering the body');
assert.equal(doc.activeElement.id,'design-list-toggle','selecting a chat did not return focus to the list trigger');
assert.match(body().textContent,/Question 8/);
listToggle.onclick();await settle();
assert.equal(list().scrollTop,64,'reopening the list lost the place it showed, or focus scrolled it away');
assert.equal(list().querySelector('a.active').getAttribute('href'),'/design/8');
node('design-list-back').onclick();await settle();assert.equal(body().hidden,false);assert.equal(doc.activeElement.id,'design-list-toggle');assert.ok(text());
listToggle.onclick();await settle();readFault='/api/design/7';const errorCount=errors.length;
await assert.rejects(draw(7),/chat read unavailable/);
assert.equal(errors.length,errorCount);assert.equal(list().hidden,false,'a failed chat read hid the list');
assert.equal(body().hidden,true,'an empty body was left open after a failed switch');
assert.equal(node('design-list-back').hidden,true,'back was offered on an empty body');
assert.equal(doc.activeElement.id==='design-new'||list().contains(doc.activeElement),true,'a failed switch left focus nowhere operable');
readFault='';list().querySelectorAll('a').find(a=>a.getAttribute('href')==='/design/7').onclick({button:0});await draw(7);
assert.equal(body().hidden,false,'retrying the failed chat did not open its body');assert.match(body().textContent,/Question 7/);
listToggle.onclick();await settle();list().scrollTop=38;await draw(7);
assert.equal(list().hidden,false,'a redraw of the same chat closed the list');assert.equal(list().scrollTop,38);
readBlock={path:'/api/design/7',started:deferred(),release:deferred()};
const late=draw(7);await readBlock.started.promise;
node('design-list-back').onclick();await settle();
assert.equal(body().hidden,false,'returning to the body did not show it');
readBlock.release.resolve();await late;readBlock=null;await settle();
assert.equal(body().hidden,false,'the late read covered the body it belongs to');assert.match(body().textContent,/Question 7/);
root.replaceChildren();records.clear();api=init();await draw(7);
input('보관할 글');await attach('kept.png');
assert.equal(chips().length,1);assert.equal(Buffer.from(await storedFiles(7)[0].blob.arrayBuffer()).toString(),'image');
const currentList=()=>node('design-list-toggle');
currentList().onclick();await settle();
assert.equal(body().hidden,true,'the current list did not open');
node('design-list-back').onclick();await settle();
node('design-draft-toggle').onclick();await settle();node('design-draft-toggle').onclick();await settle();
assert.equal(text().value,'보관할 글');assert.equal(chips().length,1,'the attachment left the composer after the panel round trip');
input('보관할 글 계속');await settle();
root.replaceChildren();api=init();await draw(7);
assert.equal(text().value,'보관할 글 계속','the text the person typed after the panels did not persist');
assert.equal(chips().length,1,'a fresh controller lost the attachment the panels kept');
currentList().onclick();await settle();node('design-list-back').onclick();await settle();
assert.equal(chips().length,1,'the current controller lost the attachment on its own list round trip');
assert.equal(Buffer.from(await storedFiles(7)[0].blob.arrayBuffer()).toString(),'image','the round trip on the fresh controller changed the stored blob');
assert.match(chips()[0].textContent,/kept\.png/);
assert.ok(chips()[0].querySelector('canvas'),'the restored attachment kept no preview');
send();await settle();
assert.equal(posts.at(-1).path,'/design/send');
assert.equal(posts.at(-1).payload.text,'보관할 글 계속');
assert.equal(posts.at(-1).payload.attachments.length,1);
assert.equal(posts.at(-1).payload.attachments[0].name,'kept.png');
assert.equal(Buffer.from(posts.at(-1).payload.attachments[0].data,'base64').toString(),'image');
console.log('PASS narrow panes keep the composer text and its attachment Blob through list/draft open and return, a later compose save, a fresh controller over the same IndexedDB, and the next send');
{
 root.replaceChildren();records.clear();errors=[];api=init();await draw(7);
 const field=text();input('한글 조합');await attach('hangul.png');
 const before=posts.length,no=()=>{};
 field.fire('compositionstart');
 field.onkeydown({key:'Enter',ctrlKey:true,isComposing:false,preventDefault:no});
 field.onkeydown({key:'Enter',ctrlKey:true,isComposing:true,preventDefault:no});
 send();await settle();
 assert.equal(posts.length,before,'a send ran while the input was composing');
 field.fire('compositionend');await settle();
 assert.equal(posts.length,before,'finishing the composition sent on its own');
 nextResult=Promise.resolve({status:400,error:'입력 거절'});send();await settle();nextResult=null;
 assert.equal(posts.at(-1).payload.text,'한글 조합');
 assert.equal(text().value,'한글 조합','a refused send dropped the typed text');
 assert.equal(chips().length,1,'a refused send dropped the attachment');
 root.replaceChildren();api=init();await draw(7);
 assert.equal(text().value,'한글 조합','a fresh controller did not restore the refused text');
 assert.equal(chips().length,1,'a fresh controller did not restore the refused attachment');
 assert.equal(Buffer.from(await storedFiles(7)[0].blob.arrayBuffer()).toString(),'image','the refused attachment changed bytes');
 assert.match(chips()[0].textContent,/hangul\.png/);
 chips()[0].querySelector('[data-remove-file]').onclick();await settle();input('   ');
 const empty=posts.length;send();await settle();
 assert.equal(posts.length,empty,'an empty composer posted');
 assert.match(node('design-error').textContent,/메시지나 첨부를 추가하세요/);
 input('');await settle();
 console.log('PASS IME composition blocks key and button sends and compositionend does not send by itself; a refused send keeps text and Blob for a fresh controller over the same IndexedDB, and an empty composer is refused');
}
{
 root.replaceChildren();records.clear();api=init();await draw(7);
 const block=key=>root.querySelector(`[data-fold="${key}"]`);
 const trigger=key=>block(key)?.designFold;
 const folded=key=>block(key)?.getAttribute('data-folded')!==undefined;
 assert.equal(block('usage:7')?.dataset.fold,'usage:7','the chat usage is not the folded block');
 assert.equal(trigger('usage:7')?.getAttribute('aria-expanded'),'false');assert.equal(folded('usage:7'),true);
 const field=text();
 input('접힌 채 쓰는 글');await attach('folded.png');
 const posted=posts.length;
 trigger('usage:7').onclick();
 assert.equal(folded('usage:7'),false,'opening chat usage did not show it');
 assert.equal(posts.length,posted,'folding a block posted a request');
 narrow.matches=false;for(const fn of [...narrow.listeners])fn();await settle();
 assert.equal(folded('usage:7'),false,'a wide screen folded chat usage');
 assert.equal(trigger('usage:7')??undefined,undefined,'a wide screen kept a fold trigger');
 assert.equal(text(),field,'a viewport change replaced the composer');assert.equal(field.value,'접힌 채 쓰는 글');
 assert.equal(chips().length,1,'a viewport change lost the attachment');
 narrow.matches=true;for(const fn of [...narrow.listeners])fn();await settle();
 assert.equal(folded('usage:7'),false,'returning to a narrow screen closed a block the person opened');
 assert.equal(text(),field);assert.equal(field.value,'접힌 채 쓰는 글');assert.equal(chips().length,1);
 const thread=node('design-thread');thread.scrollTop=60;thread.fire('scroll');
 trigger('usage:7').focus();
 await draw(7);
 assert.equal(folded('usage:7'),false,'a redraw closed the usage fold');
 assert.equal(root.querySelector('[data-fold="usage:7"]').designFold,document.activeElement,'a redraw moved focus off the open fold');
 assert.equal(text(),field);assert.equal(field.value,'접힌 채 쓰는 글');assert.equal(chips().length,1);
 assert.ok(node('design-thread').scrollTop>0,'a redraw lost the reading position');
 details.get(7).turns=[{id:71,text:'앞 턴',answer:'답',answered_model:'actual',delivery:'done',usage:{uncached:1,cached:0,output:1},created_at:'2026-10-17T00:00:00Z',answered_at:'2026-10-17T00:00:05Z'}];
 await draw(7);
 assert.equal(folded('turn:71'),true,'the turn detail did not start folded');
 trigger('turn:71').onclick();
 assert.equal(folded('turn:71'),false,'opening the turn detail did not show it');
 const queuePosts=posts.length;
 nextResult=Promise.resolve({status:200,chat:7,turn:99,input:{id:99,text:'보낸 글',delivery:'queued'}});
 readFault='/api/design/7';input('보낸 글');send();await settle();
 nextResult=null;readFault='';
 assert.equal(posts.length,queuePosts+1,'the accepted send did not post once');
 assert.equal(block('turn:71')?.designFold!==undefined,true,'the queue redraw dropped the turn fold trigger');
 assert.equal(folded('turn:71'),false,'the queue redraw closed the turn fold the person opened');
 assert.equal(block('usage:7')?.designFold!==undefined,true,'the queue redraw dropped the usage fold trigger');
 while(chips().length)chips()[0].querySelector('[data-remove-file]').onclick();input('');await settle();
 narrow.matches=false;for(const fn of [...narrow.listeners])fn();await settle();
 console.log('PASS narrow folds: chat usage and turn detail fold closed, opening a fold posts nothing, and a viewport change plus same-chat redraw keep the opened fold and its focus, composer text, attachment Blob and reading anchor');
}
localStorage.setItem('theora.design.draft',savedDraftPreference||'');
globalThis.window=wideWindow;
console.log('PASS narrow panes: direct entry opens the body despite a stored draft; the list holds the composer text and selection, selects with the real route, returns focus to its trigger, keeps its place and active chat, keeps itself on a failed read and retries the same id');
}
records.clear();details.clear();errors=[];root.replaceChildren();api=init();await draw(7);input('chat seven');await attach();
assert.equal(records.get(7).text,'chat seven');assert.equal(storedFiles(7).length,1,node('design-error').textContent);assert.equal(storedFiles(7)[0].blob.type,'image/png');
await draw(8);input('chat eight');await draw(7);assert.equal(text().value,'chat seven');assert.equal(chips().length,1);assert.ok(chips()[0].querySelector('canvas'),'restored preview');
root.replaceChildren();api=init();await draw(7);assert.equal(text().value,'chat seven');assert.ok(chips()[0].querySelector('canvas'));
chips()[0].querySelector('[data-remove-file]').onclick();await settle();assert.equal(storedFiles(7).length,0);send();await settle();assert.equal(posts.at(-1).payload.text,'chat seven');assertDraftDeleted(7);assert.equal(text().value,'');
console.log('PASS per-chat immediate text/image save, navigation and fresh-controller restore including preview, remove restored file and send');

input('saved old');await settle();holdRead=true;await draw(8);await draw(7);input('newer');
holdRead=false;for(const finish of reads.splice(0))finish();await settle();assert.equal(text().value,'newer');
holdRead=true;await draw(8);await draw(7);location.pathname='/design/8';await api.draw(root,8,'running',()=>true);
holdRead=false;for(const finish of reads.splice(0))finish();await settle();assert.equal(text().value,'chat eight');
console.log('PASS delayed IndexedDB reads cannot replace another chat or newer input');

await draw(0);input('first');await attach('first.png');let pending=deferred();nextResult=pending.promise;send();await settle();input('after first');pending.resolve({status:200,chat:9,turn:99});await settle();nextResult=null;
assertDraftDeleted(0);assert.equal(records.get(9).text,'after first');assert.equal(storedFiles(9).length,0);assert.equal(text().value,'after first');
await draw(7);input('existing');await attach();pending=deferred();nextResult=pending.promise;send();await settle();input('after existing');pending.resolve({status:200,chat:7,turn:100});await settle();nextResult=null;assert.equal(records.get(7).text,'after existing');assert.equal(storedFiles(7).length,0);
console.log('PASS first send deletes key 0 and moves remaining text to actual id; existing acceptance keeps only remaining draft');

for(const chat of [7,0]){
 await draw(chat);input('sent while away');await attach();pending=deferred();nextResult=pending.promise;send();await settle();await draw(8);pending.resolve({status:200,chat:chat||10,turn:101});await settle();nextResult=null;
 assert.equal(text().value,'chat eight');assertDraftDeleted(chat);await draw(chat||10);assert.equal(text().value,'');assert.equal(chips().length,0);
 await draw(chat);input('send this');await attach();pending=deferred();nextResult=pending.promise;send();await settle();await draw(8);await draw(chat);input('different stored text');await attach('extra.png');await draw(8);
 pending.resolve({status:200,chat:chat||11,turn:102});await settle();nextResult=null;
 if(!chat)assert.equal(records.get(0).text,'different stored text');
 await draw(chat);assert.equal(text().value,'different stored text');assert.equal(chips().length,1);assert.match(chips()[0].textContent,/extra.png/);
}
console.log('PASS existing/new sends accepted off-screen delete their own records without navigating or moving later drafts from key 0');

// A later identical file is a new draft, even after navigation.
await draw(8);input('duplicate image');await attach('same.png');pending=deferred();nextResult=pending.promise;send();await settle();await draw(7);await draw(8);await attach('same.png');await draw(7);
pending.resolve({status:200,chat:8,turn:103});await settle();nextResult=null;await draw(8);assert.equal(chips().length,1);assert.match(chips()[0].textContent,/same.png/);
console.log('PASS off-screen acceptance leaves later identical image blobs in the draft');
input('');for(const chip of [...chips()])chip.querySelector('[data-remove-file]').onclick();await settle();

// Returning before acceptance restores only the new draft, not the sent request.
for(const chat of [7,0]) {
 await draw(chat);input('');for(const chip of [...chips()])chip.querySelector('[data-remove-file]').onclick();await settle();input('return before acceptance');await attach('return.png');pending=deferred();nextResult=pending.promise;send();await settle();await draw(8);await draw(chat);
 assert.equal(text().value,'');assert.equal(chips().length,0);
 pending.resolve({status:200,chat:chat||12,turn:104});await settle();nextResult=null;
 assert.equal(location.pathname,chat?'/design/'+chat:'/design');assert.equal(text().value,'');assert.equal(chips().length,0);assertDraftDeleted(chat);
 input('next draft');await settle();assert.equal(storedFiles(chat).length,0,'sent files must not be saved again');
 input('');await settle();
}
await draw(7);input('sent text');await attach('twins.png');pending=deferred();nextResult=pending.promise;send();await settle();await draw(8);holdRead=true;await draw(7);
pending.resolve({status:200,chat:7,turn:105});await settle();holdRead=false;for(const finish of reads.splice(0))finish();await settle();nextResult=null;
assert.equal(text().value,'');assert.equal(chips().length,0);assertDraftDeleted(7);
input('sent text');await attach('twins.png');pending=deferred();nextResult=pending.promise;send();await settle();await draw(8);await draw(7);input('new unsent text');await attach('twins.png');
pending.resolve({status:200,chat:7,turn:106});await settle();nextResult=null;
assert.equal(text().value,'new unsent text');assert.equal(chips().length,1);assert.equal(storedFiles(7).length,1);assert.equal(records.get(7).text,'new unsent text');
input('');chips()[0].querySelector('[data-remove-file]').onclick();await settle();
console.log('PASS return before acceptance keeps sent text/files out of the composer, waits for a pending load, retains newer text/images and navigation, and cannot save sent files again');

await draw(8);input('chat eight');await settle();
for(const chat of [7,0])for(const returnEarly of [false,true]) {
 await draw(chat);input('pending attachment');await settle();const bitmap=deferred(),decode=globalThis.createImageBitmap;let started=false;
 globalThis.createImageBitmap=async blob=>{if(!started){started=true;await bitmap.promise;}return decode(blob);};
 const select=name=>node('design-file-input').onchange({target:{files:[new File(['image'],name,{type:'image/png'})],value:''}});
 select('delayed.png');select('queued.png');
 await draw(8);assert.equal(chips().length,0);assert.equal(text().value,'chat eight');
 if(returnEarly){await draw(chat);input('newer attachment draft');}
 bitmap.resolve();await settle();globalThis.createImageBitmap=decode;
 if(!returnEarly){assert.equal(chips().length,0);assert.equal(text().value,'chat eight');await draw(chat);}
 assert.equal(text().value,returnEarly?'newer attachment draft':'pending attachment');assert.equal(chips().length,2,JSON.stringify({chat,returnEarly,files:storedFiles(chat).map(f=>f.name)}));for(const chip of chips())assert.ok(chip.querySelector('canvas'));assert.equal(storedFiles(chat).length,2);
 while(chips().length)chips()[0].querySelector('[data-remove-file]').onclick();input('');await settle();
}
for(const chat of [7,0]) {
 await draw(chat);input('accepted before decode');await attach('sent.png');pending=deferred();nextResult=pending.promise;send();await settle();await draw(8);await draw(chat);
 const bitmap=deferred(),decode=globalThis.createImageBitmap;let started=false;
 globalThis.createImageBitmap=async blob=>{if(!started){started=true;await bitmap.promise;}return decode(blob);};
 node('design-file-input').onchange({target:{files:[new File(['image'],'later.png',{type:'image/png'})],value:''}});await draw(8);
 pending.resolve({status:200,chat:chat||13,turn:107});await settle();nextResult=null;bitmap.resolve();await settle();globalThis.createImageBitmap=decode;
 if(!chat)assert.equal(storedFiles(0).length,1);await draw(chat);assert.equal(text().value,'');assert.equal(chips().length,1);assert.match(chips()[0].textContent,/later.png/);assert.equal(storedFiles(chat).length,1);
 chips()[0].querySelector('[data-remove-file]').onclick();await settle();
}
console.log('PASS immediate navigation during queued/blocked image decoding saves origin attachment and preview without changing another chat; off-screen acceptance leaves pending selections at their draft key');

await draw(7);input('');for(const chip of [...chips()])chip.querySelector('[data-remove-file]').onclick();await settle();details.set(7,{chat:{id:7,queue_paused:true},turns:[{id:70,text:'queued original',delivery:'queued',edit_version:1,attachments:[]}]});
await draw(7);root.querySelector('[data-queue-action="edit"]').onclick();await settle();assert.equal(text().value,'queued original');input('editing queued');await settle();assertDraftDeleted(7);
node('design-edit-cancel').onclick();await settle();assert.equal(records.get(7).text,'editing queued');
input('');await settle();assertDraftDeleted(7);
console.log('PASS queue edit never persists; edit close persists remaining input; empty draft deletes key');

for(const [status,remaining] of [[200,'typed while edit was sending'],[200,null],[409,'still editing after rejection']]) {
 await draw(8);details.set(7,{chat:{id:7,queue_paused:true},turns:[{id:70,text:'queued original',delivery:'queued',edit_version:1,attachments:[]}]});await draw(7);
 assert.equal(text().value,'');root.querySelector('[data-queue-action="edit"]').onclick();await settle();input('sent queue edit');await attach('edited.png');
 pending=deferred();nextResult=pending.promise;const editSending=send();await settle();
 const editPost=posts.at(-1);assert.equal(editPost.path,'/design/queue/edit');assert.equal(editPost.payload.text,'sent queue edit');assert.equal(editPost.payload.turn,70);assert.equal(editPost.payload.edit_version,1);assert.equal(editPost.payload.attachments.length,1);
 if(remaining!==null)input(remaining);await settle();assertDraftDeleted(7,'pending edits must not be saved as unsent drafts');
 pending.resolve(status===200?{status,chat:7,turn:70,input:{id:70,text:editPost.payload.text,delivery:'queued',edit_version:2,attachments:[]}}:{status,error:'queue edit rejected'});await editSending;await settle();nextResult=null;
 if(status===200) {
  assert.equal(text().value,remaining||'');assert.equal(chips().length,0);assert.equal(node('design-edit-cancel').hidden,true);
  if(remaining!==null){assert.equal(records.get(7)?.text,remaining);assert.equal(storedFiles(7).length,0);}
  else assertDraftDeleted(7,'unchanged accepted edit must not become an unsent draft');
  await draw(8);await draw(7);assert.equal(text().value,remaining||'');assert.equal(chips().length,0);
  root.replaceChildren();api=init();await draw(7);assert.equal(text().value,remaining||'');assert.equal(chips().length,0);
 }else {
  assert.equal(text().value,remaining);assert.equal(node('design-edit-cancel').hidden,false);assertDraftDeleted(7,'rejected edit stays editing, not an unsent draft');assert.match(node('design-error').textContent,/queue edit rejected/);
  node('design-edit-cancel').onclick();await settle();assert.equal(records.get(7).text,remaining);
 }
 input('');for(const chip of [...chips()])chip.querySelector('[data-remove-file]').onclick();await settle();assertDraftDeleted(7);
}
console.log('PASS delayed queue edit success saves only remaining ordinary input across navigation/fresh controller, consumes sent files, leaves unchanged input empty; rejection stays unsaved editing until closed');

const registered={chat:{id:19,title:'Registered conversation'},turns:[{id:190,text:'Registered request',answer:'Registered answer',delivery:'done'}],drafts:[{id:'published',title:'Published draft',revision:3,goal_id:'registered-goal',body:{design:'Published design content',tasks:[]}},{id:'next',title:'Next draft',revision:3,goal_id:'',body:{design:'Registered design content',tasks:[{id:'registered-task',title:'Registered task title'}]}}]};
details.set(19,registered);records.set(19,{text:'Restored follow-up draft'});
const checkRegistered=()=>{
 assert.equal(text().value,'Restored follow-up draft');assert.ok(node('design-send'));
 assert.doesNotMatch(root.querySelector('.design-input').textContent,/등록된 대화입니다/);
 assert.match(root.querySelector('.design-list').textContent,/Registered conversation/);
 assert.equal(root.querySelector('.design-heading p').textContent,'Registered conversation');
 assert.equal(root.querySelector('.design-heading').querySelector('[data-design-goal]').dataset.designGoal,'registered-goal');
 assert.match(root.querySelector('.design-messages').textContent,/Registered request/);assert.match(root.querySelector('.design-messages').textContent,/Registered answer/);
 assert.match(root.querySelector('.design-draft').textContent,/초안 r3/);assert.match(root.querySelector('.design-draft-body').textContent,/Registered design content/);
};
const postsBeforeRegistered=posts.length,storedRegistered=structuredClone(records.get(19)),historyBeforeRegistered=history.length;
root.replaceChildren();api=init();await assert.doesNotReject(()=>draw(19));checkRegistered();
await draw(8);input('Keep editable chat draft');await settle();await assert.doesNotReject(()=>draw(19));checkRegistered();
await assert.doesNotReject(()=>draw(19));checkRegistered();
root.querySelector('[data-draft-tab="tasks"]').onclick();await settle();assert.match(root.querySelector('.design-draft-body').textContent,/Registered task title/);
root.querySelector('[data-draft-tab="json"]').onclick();await settle();assert.match(root.querySelector('.design-draft-body').textContent,/registered-task/);
assert.equal(posts.length,postsBeforeRegistered);assert.deepEqual(records.get(19),storedRegistered);assert.equal(history.slice(historyBeforeRegistered).some(([kind,key])=>kind==='get'&&key===19),true);assert.deepEqual(errors,[]);
await draw(8);assert.equal(text().value,'Keep editable chat draft');
await draw(19);send();await settle();assert.equal(posts.at(-1).path,'/design/send');assert.equal(posts.at(-1).payload.chat,19);assert.equal(posts.at(-1).payload.text,'Restored follow-up draft');assertDraftDeleted(19);
console.log('PASS published draft direct entry, chat navigation and repeated draw retain transcript/Goal link/next draft tabs, restore composition and send follow-up without changing another chat draft');

// A failed request-record write leaves the live draft intact and does not post.
for(const fault of ['absent','open','write']){
 root.replaceChildren();if(fault==='absent')delete globalThis.indexedDB;
 else {globalThis.indexedDB={open(){const req={result:database,error:Error('open failed')};setImmediate(()=>openFault?req.onerror?.():req.onsuccess?.());return req;}};}
 openFault=fault==='open';writeFault=fault==='write';api=init();await draw(8);input('storage '+fault);await attach();assert.equal(text().value,'storage '+fault);assert.equal(chips().length,1);
 const posted=posts.length;send();await settle();assert.equal(posts.length,posted);assert.equal(text().value,'storage '+fault);assert.equal(chips().length,1);
}
assert.equal(errors.length,3);errors=[];
console.log('PASS missing IndexedDB, open failure and transaction/quota failure retain the live draft and prevent an unrecorded send');
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; actual console.js/design.js, isolated DOM/API/IndexedDB, fake clock/bitmap; no operating state or browser layout exercised`);

// Preview decoding must consume the transformed POST bytes, not the source File.
writeFault=false;openFault=false;await draw(8);input('');while(chips().length)chips()[0].querySelector('[data-remove-file]').onclick();
originalWidth=4000;decoded.length=0;closed.length=0;encoded.length=0;
let pasted=false;text().onpaste({clipboardData:{items:[{kind:'file',type:'image/png',getAsFile:()=>new File(['original image'],'pasted.png',{type:'image/png'})}]},preventDefault(){pasted=true;}});await settle();
assert.equal(pasted,true);assert.equal(chips().length,1);assert.deepEqual(encoded,[[2000,1000]]);assert.equal(closed.length,2);
const preview=chips()[0].querySelector('canvas');assert.equal(preview.width,96);assert.equal(preview.height,48);assert.equal(preview.getAttribute('role'),'img');assert.equal(preview.getAttribute('aria-label'),'pasted.png');
assert.equal(decoded[0].toString(),'original image');assert.equal(decoded[1].toString(),'converted image');send();await settle();
const imagePost=posts.at(-1).payload.attachments[0];assert.deepEqual(Buffer.from(imagePost.data,'base64'),decoded[1]);assert.deepEqual(Object.keys(imagePost).sort(),['data','mime','name']);
originalWidth=20;const upload=async file=>{node('design-file-input').onchange({target:{files:[file],value:''}});await settle();};
await draw(8);await attach('good.png');assert.equal(chips().length,1,'valid image retained before failed preview');const closeCount=closed.length;previewFault=true;await attach('broken.png');previewFault=false;
assert.equal(chips().length,1);assert.equal(closed.length,closeCount+2);assert.match(node('design-error').textContent,/미리보기/);
await upload(new File([new Uint8Array([255,254])],'invalid.txt',{type:'text/plain'}));assert.equal(chips().length,1);assert.match(node('design-error').textContent,/UTF-8/);
await upload(new File([new Uint8Array(5*1048576+1)],'oversize.png',{type:'image/png'}));assert.equal(chips().length,1);assert.match(node('design-error').textContent,/5 MiB/);
while(chips().length)chips()[0].querySelector('[data-remove-file]').onclick();
for(let i=0;i<3;i++)await upload(new File([new Uint8Array(4*1048576)],'large'+i+'.png',{type:'image/png'}));
assert.equal(chips().length,2);assert.match(node('design-error').textContent,/10 MiB/);
while(chips().length)chips()[0].querySelector('[data-remove-file]').onclick();
await draw(19);const draftToggle=()=>node('design-draft-toggle');
assert.equal(draftToggle().getAttribute('aria-expanded'),'true');draftToggle().onclick();root.replaceChildren();api=init();await draw(19);assert.equal(draftToggle().getAttribute('aria-expanded'),'false');
draftToggle().onclick();root.replaceChildren();api=init();await draw(19);assert.equal(draftToggle().getAttribute('aria-expanded'),'true');
assert.equal(root.querySelector('.design-draft').getAttribute('hidden'),undefined);
details.set(7,{chat:{id:7,title:'pending badge',pending:true},turns:[]});details.set(8,{chat:{id:8,title:'error badge',error:'failure'},turns:[]});await draw(19);
assert.match(root.querySelectorAll('.design-chat').find(n=>n.getAttribute('href')==='/design/7').querySelector('.design-chat-status').getAttribute('aria-label'),/답하는 중/);
assert.match(root.querySelectorAll('.design-chat').find(n=>n.getAttribute('href')==='/design/8').querySelector('.design-chat-status').getAttribute('aria-label'),/오류/);
console.log('PASS paste/2000px/toBlob, transformed preview equals POST, bitmap close including failure, preview role/name/dimensions, UTF-8/5MiB/10MiB rejection, draft preference restore and list badges');
