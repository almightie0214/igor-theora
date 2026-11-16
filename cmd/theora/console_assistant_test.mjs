import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import {webcrypto} from 'node:crypto';
import {document,run,flush,move,timers} from './console_dom_fixture.mjs';
globalThis.document=document;
const $=id=>document.getElementById(id),proto=Object.getPrototypeOf(document.createElement('div'));
proto.toggleAttribute=function(name,on){on??=!this.hasAttribute(name);on?this.setAttribute(name,''):this.removeAttribute(name);};
proto.replaceWith=function(node){this.before(node);this.remove();};
proto.removeEventListener=function(type,fn){this.handlers[type]=(this.handlers[type]||[]).filter(f=>f!==fn);};
proto.showModal=function(){this.open=true;};
proto.close=function(){this.open=false;for(const fn of this.handlers.close||[])fn();};
Object.defineProperty(proto,'disabled',{get(){return this.hasAttribute('disabled');},set(on){this.toggleAttribute('disabled',on);}});
run('globalThis').crypto=webcrypto;
run('globalThis').TextEncoder=TextEncoder;
run('globalThis').TextDecoder=TextDecoder;
run('globalThis').btoa=btoa;
run('globalThis').Blob=Blob;
run('globalThis').IDBKeyRange={bound:(lower,upper)=>({lower,upper})};
const composeRecords=new Map();
const composeDB={transaction(){
 const tx={objectStore:()=>({get:key=>op('get',key),openCursor:range=>op('cursor',range),put:(value,key)=>op('put',key,value),delete:key=>op('delete',key)})};
 const op=(kind,key,value)=>{
  const request={},entries=kind==='cursor'?[...composeRecords].filter(([k])=>typeof k==='string'&&k>=key.lower&&k<=key.upper):[];let index=0;
  const finish=()=>{
   if(kind==='cursor'){
    const entry=entries[index++];request.result=entry?{key:entry[0],value:entry[1],continue:()=>queueMicrotask(finish)}:null;
    request.onsuccess?.();if(entry)return;
   }
   if(kind==='get')request.result=composeRecords.get(key);
   if(kind==='put')composeRecords.set(key,value);if(kind==='delete')composeRecords.delete(key);tx.oncomplete?.();
  };queueMicrotask(finish);return request;
 };return tx;
}};
run('globalThis').indexedDB={open(){const request={result:composeDB};queueMicrotask(()=>request.onsuccess?.());return request;}};
const calls=[];
run('globalThis').assistantNetwork=async(path,options={})=>{
 const url=new URL(path,process.argv[2]);
 calls.push({path:url.pathname,method:options.method||'GET',...(options.body?{body:JSON.parse(options.body)}:{})});
 const reply=await fetch(url,{...options,headers:{...options.headers,Origin:'http://localhost:1234'}}),text=await reply.text();
 // Add a stopped-turn fixture without changing the server's active run or undo state.
 const value=JSON.parse(text);
 if(url.pathname==='/api/design/1'){
  const finished=value.turns.find(turn=>turn.answer);
  if(finished)value.turns.splice(value.turns.indexOf(finished)+1,0,{...finished,id:900001,answer:'',error:'사용자가 생성을 정지했습니다.',undo:[],blocked:[],asks:finished.asks.map(ask=>({...ask,status:'expired'}))});
 }
 return {ok:reply.ok,status:reply.status,text:async()=>text,json:async()=>value};
};
run(`
 const assistantBaseFetch=fetch,assistantUnexpected=[];let assistantSettingsReads=0;
 fetch=async(path,options={})=>{
  const url=new URL(path,location);
  if(url.pathname==='/api/design/1'||url.pathname.startsWith('/api/design')||url.pathname.startsWith('/design/')||url.pathname.startsWith('/design/'))return assistantNetwork(url.pathname,options);
  if(options.method==='POST'){assistantUnexpected.push(url.pathname);throw new Error('unexpected assistant write '+url.pathname);}
  if(url.pathname==='/api/settings'){if(url.search)throw new Error('assistant requested profile refresh');assistantSettingsReads++;return assistantNetwork('/api/settings');}
  if(url.pathname==='/api/settings/models')throw new Error('assistant queried live models');
  return assistantBaseFetch(path,options);
 };
 const assistantStreams=[];
 const assistantSource=EventSource;
 EventSource=class extends assistantSource {constructor(path){super(path);assistantStreams.push(this);}};
 ResizeObserver.prototype.disconnect=function(){};
 MutationObserver.prototype.disconnect=function(){};
`);
// Replace only the design stub with the shipped module; imports are already supplied.
run('state.snapshot.providers='+JSON.stringify([{id:'codex',name:'Codex',login:true,key:false,connected:true},{id:'claude',name:'Claude',login:true,key:true,connected:true},{id:'xai',name:'xAI',login:true,key:false,connected:true},{id:'coral',name:'Coral',login:false,key:true,connected:true}]));
const designCode=(await readFile(new URL('./console/design.js',import.meta.url),'utf8')).replace(/^import .*;\r?\n/gm,'').replace('export function create','function create');
run(`Object.assign(design,(()=>{${designCode}\nreturn create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun);})());`);
async function waitFor(check){
 const until=Date.now()+5000;
 while(!check()&&Date.now()<until){await flush();await new Promise(r=>setTimeout(r,10));}
 assert.ok(check(),'assistant interaction did not complete');
}
const shellReply=await fetch(new URL('/design/1',process.argv[2]));assert.equal(shellReply.status,200);
const shell=await shellReply.text(),shellDOM=document.createElement('main');
shellDOM.innerHTML=shell.slice(shell.indexOf('<body>')+6,shell.indexOf('</body>'));
for(const nav of ['#sidebar','#bottom-tabs'])assert.equal(shellDOM.querySelector(nav+' a[href="/design"]').hidden,false,'enabled assistant nav hidden');
await move('/design/1');
assert.equal($('title').textContent,'대화');
assert.ok($('design-text'));assert.ok($('design-attach'));assert.ok($('design-model'));
assert.ok(document.querySelector('.design-list'));assert.ok(document.querySelector('.design-draft'));
assert.ok(document.querySelector('.design-group-head [data-chat-new]'));assert.ok(document.querySelector('[data-draft-tab]'));assert.equal(document.querySelector('[data-choice]'),null);
assert.ok(calls.some(c=>c.path==='/api/design/1'));
const answerHeads=document.querySelectorAll('.design-heading .assistant-answer-heading');
assert.ok(answerHeads.length>=1);
for(const head of answerHeads){assert.equal(head.querySelector('[data-user]').textContent,'Theora');assert.equal(head.getAttribute('aria-label'),'Theora');assert.ok(head.querySelector('.assistant-photo'));assert.ok(head.querySelector('svg'));}
for(const answer of document.querySelectorAll('.design-answer'))assert.ok(answer.querySelector('.assistant-photo svg'),'the answer column keeps the shared profile icon');
function approvalOrder(column,ending) {
 const children=[...column.children],work=column.querySelector('[data-progress]');
 const records=column.querySelectorAll('.assistant-ask,[data-ask-result],.assistant-blocked');
 assert.ok(work);assert.ok(records.length);
 for(const record of records){
  assert.equal(record.parentElement,column,'approval record must remain a direct child');
  assert.ok(children.indexOf(work)<children.indexOf(record),'approval must follow work');
  if(ending)assert.ok(children.indexOf(record)<children.indexOf(ending),'approval must precede the answer/error');
 }
 return records.at(-1);
}
const finishedColumn=document.querySelector('[data-assistant-undo]').closest('.design-answer-column');
const finishedBubble=finishedColumn.querySelector('.design-bubble.theirs');
assert.ok(finishedBubble);assert.ok(finishedColumn.querySelector('[data-ask-result]'));assert.ok(finishedColumn.querySelector('.assistant-blocked'));
approvalOrder(finishedColumn,finishedBubble);
assert.ok([...finishedColumn.children].indexOf(finishedBubble)<[...finishedColumn.children].indexOf(finishedColumn.querySelector('[data-assistant-undo]')),'undo must follow the answer');
const stoppedColumn=document.querySelector('[data-thread-turn="900001"] .design-answer-column');
assert.match(stoppedColumn.querySelector('[data-ask-result]').textContent,/만료 · 실행하지 않음/);
assert.equal(stoppedColumn.querySelector('.design-bubble.theirs .error-text').textContent,'사용자가 생성을 정지했습니다.');
approvalOrder(stoppedColumn,stoppedColumn.querySelector('.design-bubble.theirs'));
let card=document.querySelector('.assistant-ask');
approvalOrder(card.closest('.design-answer-column'));
const source=run('assistantStreams.find(s=>s.path.startsWith("/api/design/stream/"))');assert.ok(source,'assistant did not open the shared stream');
const streamURL=new URL(source.path,'http://fixture.invalid'),chat=Number(streamURL.pathname.split('/').at(-1)),streamTurn=Number(streamURL.searchParams.get('turn')),streamRun=Number(streamURL.searchParams.get('run'));
assert.equal($('design-model').value,'codex:first','empty room must use first reviewer');
$('design-model').click();$('design-model-name').click();
assert.equal([...$('design-model-list').querySelectorAll('[role=option]')].some(n=>n.textContent.includes('기본')),false);
$('design-model-list').querySelector('[data-value="codex:second"]').click();
$('design-reasoning').value='0';$('design-reasoning').oninput();$('design-fast').click();
await waitFor(()=>calls.filter(c=>c.path==='/design/model').length===3&&$('design-model').designModel.context_tokens===2345);
const savedChoices=calls.filter(c=>c.path==='/design/model');
assert.deepEqual(savedChoices.map(c=>[c.body.chat,c.body.model.model,c.body.model.effort,c.body.model.service_tier]),[[chat,'second','high',''],[chat,'second','low',''],[chat,'second','low','priority']]);
const persisted=await (await fetch(new URL('/api/design/1',process.argv[2]))).json();
assert.equal(persisted.chat.model.model,'second');assert.equal(persisted.chat.model.effort,'low');assert.equal(persisted.chat.model.service_tier,'priority');
source.handlers.update({lastEventId:'1',data:JSON.stringify({chat,turn:streamTurn,run:streamRun,events:[{seq:1,request:1,attempt:1,kind:'reply',item:0,op:'begin',text:'실시간 <img src=x>'}]})});
assert.equal(document.querySelector('.design-stream-text').textContent,'실시간 <img src=x>');assert.equal(document.querySelector('.design-stream-text img'),null);
const streamColumn=document.querySelector(`[data-message="${streamTurn}:answer"] .design-answer-column`);
assert.equal(approvalOrder(streamColumn).nextElementSibling,streamColumn.querySelector('.design-stream'),'candidate must immediately follow the last approval record');
const streamUpdate=(seq,events)=>source.handlers.update({lastEventId:String(seq),data:JSON.stringify({chat,turn:streamTurn,run:streamRun,events})});
streamUpdate(4,[{seq:2,request:1,attempt:1,kind:'reply',item:0,op:'reset'},
 {seq:3,request:1,attempt:1,kind:'commentary',item:1,op:'begin',text:'앞 요청 요약'},
 {seq:4,request:1,attempt:1,kind:'commentary',item:1,op:'end'}]);
streamUpdate(7,[{seq:5,request:2,attempt:1,kind:'commentary',item:0,op:'begin',text:'실패한 시도'},
 {seq:6,request:2,attempt:1,kind:'commentary',item:0,op:'reset'},
 {seq:7,request:2,attempt:2,kind:'commentary',item:0,op:'begin',text:'다음 요청 요약'}]);
const streamTexts=()=>[...document.querySelectorAll('.design-stream-text')].map(n=>n.textContent);
const progressHead=()=>[...document.querySelectorAll('.design-progress-head')].at(-1);
const activity=()=>progressHead().querySelector('.design-progress-activity').textContent;
assert.match(progressHead().querySelector('.design-progress-text').textContent,/^생각 중 · /);
assert.deepEqual(streamTexts(),[],'commentary belongs in the work log, not the reply preview');
assert.equal(activity(),'다음 요청 요약');
streamUpdate(6,[{seq:6,request:1,attempt:1,kind:'commentary',item:1,op:'reset'}]);
assert.equal(activity(),'다음 요청 요약','old sequence changed the progress');
const streamLabels=()=>[...document.querySelectorAll('.design-stream-item small')].map(n=>n.textContent).filter(Boolean);
streamUpdate(8,[{seq:8,request:2,attempt:2,kind:'commentary',item:1,op:'begin',text:'셋째 요약 \n\n'}]);
assert.equal(activity(),'셋째 요약');
streamUpdate(9,[{seq:9,request:2,attempt:2,kind:'commentary',item:1,op:'append',text:'이어짐\n\n'}]);
assert.equal(activity(),'이어짐','progress must use the last line after display trimming');
streamUpdate(10,[{seq:10,request:2,attempt:2,kind:'reply',item:2,op:'begin',text:'답 후보 \n\n'}]);
assert.deepEqual(streamLabels(),['답변 작성 중 · 미확정']);assert.deepEqual(streamTexts(),['답 후보']);
streamUpdate(11,[{seq:11,request:2,attempt:2,kind:'reply',item:2,op:'append',text:'이어진 답'}]);
assert.deepEqual(streamTexts(),['답 후보 \n\n이어진 답'],'reply append lost stored whitespace');
streamUpdate(12,[{seq:12,request:2,attempt:2,kind:'reply',item:2,op:'truncated'}]);
assert.deepEqual(streamLabels(),['답변 작성 중 · 미확정 · 미리보기 한도 도달']);
streamUpdate(13,[{seq:13,request:2,attempt:2,kind:'commentary',item:1,op:'reset'}]);
assert.equal(activity(),'다음 요청 요약','reset must return to the last remaining commentary');
streamUpdate(14,[{seq:14,request:2,attempt:2,kind:'reply',item:2,op:'reset'}]);
assert.deepEqual(streamTexts(),[]);assert.equal(activity(),'다음 요청 요약');
streamUpdate(16,[{seq:15,request:2,attempt:2,kind:'commentary',item:0,op:'reset'},{seq:16,request:1,attempt:1,kind:'commentary',item:1,op:'reset'}]);
assert.equal(activity(),'시작하는 중','no commentary must use the tool activity');
source.handlers.snapshot({lastEventId:'17',data:JSON.stringify({chat,turn:streamTurn,run:streamRun,items:[{request:3,attempt:1,kind:'commentary',item:0,op:'end',text:'재연결\n마지막 줄 \n'},{request:3,attempt:1,kind:'reply',item:1,op:'end',text:'답 snapshot'}]})});
assert.equal(activity(),'마지막 줄');assert.deepEqual(streamTexts(),['답 snapshot']);
source.handlers.snapshot({lastEventId:'18',data:JSON.stringify({chat,turn:streamTurn,run:streamRun,items:[]})});
assert.equal(activity(),'시작하는 중','empty snapshot retained old commentary');
console.log('PASS stream progress: thinking header and latest last line, commentary excluded from reply preview, reset fallback, stale seq ignored, reply whitespace/limit, snapshot and empty snapshot');
assert.ok(card);assert.match(card.textContent,/승인 요청/);assert.match(card.textContent,/샌드박스 밖/);
assert.match(card.querySelector('code').textContent,/"echo"/);assert.match(card.querySelector('code').textContent,/<img src=x onerror=alert\(1\)>  two/);
assert.match(card.querySelector('code').textContent,/cwd C:\\work/);
for(const approval of document.querySelectorAll('.assistant-ask')){
 assert.deepEqual(approval.querySelectorAll('[data-assistant-decision]').map(button=>[button.dataset.assistantDecision,button.textContent]),[['allow','승인'],['deny','거부']]);
 assert.doesNotMatch(approval.textContent,/항상 허용|curl/);
 assert.equal(approval.querySelectorAll('code').length,1,'approval must show only its action, not a rule');
}
assert.equal(card.querySelector('img,script,[onerror]'),null);
const blocked=document.querySelector('.assistant-blocked');
assert.ok(blocked);assert.equal(blocked.hasAttribute('open'),false);
blocked.querySelector('summary').click();
assert.equal(blocked.querySelector('code').textContent,'<script>blocked()</script>\n  original');
assert.equal(blocked.querySelector('img,script,[onerror]'),null);
const runID=Number(card.dataset.askRun),seq=Number(card.dataset.askSeq);
const askCard=seq=>document.querySelector(`[data-ask-seq="${seq}"]`);
const mcp=askCard(2);assert.match(mcp.textContent,/MCP/);assert.equal(mcp.querySelector('code').textContent,'mail.send\n{"body":"<img src=x>","token":"[redacted]"}');assert.equal(mcp.querySelector('img'),null);
const edit=askCard(3);assert.equal(edit.querySelector('code').textContent,'고치기\nC:\\notes\\<draft>.txt\n42 바이트\nold:\n<script>old</script>\n  old\nnew:\n<img src=x>\n  new');assert.equal(edit.querySelector('[data-assistant-decision="always"]'),null);assert.equal(edit.querySelector('img,script'),null);
assert.ok(askCard(4));assert.match(askCard(4).textContent,/old-open/);assert.match($('content').textContent,/만료 · 실행하지 않음/);
assert.match(askCard(5).querySelector('code').textContent,/만들기.*\nC:/);assert.match(askCard(5).querySelector('code').textContent,/<b>preview<\/b>/);
assert.equal(askCard(6).querySelector('code').textContent,'지우기\nC:\\delete.txt\n20 바이트\n');
assert.match(askCard(7).querySelector('code').textContent,/덮어쓰기/);assert.match(askCard(7).querySelector('code').textContent,/<b>replace<\/b>/);assert.equal(askCard(7).querySelector('b'),null);
assert.equal(askCard(8).querySelector('code').textContent,'고치기\nC:\\delete-lines.txt\n0 바이트\nold:\n<b>delete</b>\n  line\n\nnew:\n');assert.equal(askCard(8).querySelector('b'),null);
const frame=(type,data)=>run(`events.handlers.${type}({data:${JSON.stringify(JSON.stringify(data))}})`);
const readCount=()=>calls.filter(c=>c.path==='/api/design/1').length;
const beforeEvents=readCount();
await frame('tables',{project:run('currentProject()'),tables:['events']});await flush();
assert.equal(readCount(),beforeEvents,'unrelated events table reread assistant history');
const note={project:run('currentProject()'),goal:'theora-designer',task:'designer',runs:[{run:streamRun,header:'assistant run',open:true,events:[{seq:900001,at:new Date().toISOString(),kind:'note',label:'assistant_decision',text:'allow'}]}]};
await frame('log',{...note,goal:'other'});await frame('log',{...note,runs:[{...note.runs[0],run:streamRun+1000}]});
await frame('log',{...note,runs:[{...note.runs[0],events:[{...note.runs[0].events[0],seq:900000,label:'ordinary_note'}]}]});
assert.equal(readCount(),beforeEvents,'foreign or ordinary notes reread assistant history');
const external=await fetch(new URL('/design/decide',process.argv[2]),{method:'POST',headers:{'Content-Type':'application/json',Origin:'http://localhost:1234'},body:JSON.stringify({run:runID,seq:7,decision:'allow'})});assert.equal(external.status,200);
await Promise.all([frame('log',note),frame('log',note)]);await waitFor(()=>!askCard(7));
assert.equal(readCount(),beforeEvents+1,'assistant decision note did not refresh the card');
const refreshedColumn=askCard(1).closest('.design-answer-column');
assert.equal(approvalOrder(refreshedColumn).nextElementSibling,refreshedColumn.querySelector('.design-stream'),'refresh must reattach the candidate after approval records');
await frame('log',note);await flush();assert.equal(readCount(),beforeEvents+1,'duplicate note reread assistant history');
const progressTimers=[...timers.values()].filter(timer=>timer.ms===1000);assert.ok(progressTimers.length);
for(let i=0;i<3;i++)for(const timer of progressTimers)timer.fn();
card=askCard(1);
card.querySelector('[data-assistant-decision="allow"]').click();
await waitFor(()=>!askCard(1));
for(const [seq,decision] of [[2,'deny'],[3,'allow'],[4,'allow'],[5,'allow'],[6,'deny'],[8,'allow']]) {
 askCard(seq).querySelector(`[data-assistant-decision="${decision}"]`).click();await waitFor(()=>!askCard(seq));
 assert.ok(calls.some(c=>c.path==='/design/decide'&&c.body.seq===seq&&c.body.decision===decision));
}
assert.equal(document.querySelector('.assistant-ask'),null);
assert.deepEqual(calls.find(c=>c.path==='/design/decide'),{path:'/design/decide',method:'POST',body:{run:runID,seq,decision:'allow'}});
assert.doesNotMatch($('content').textContent,/항상 허용/);
assert.match($('content').textContent,/이번 승인/);
let undo=document.querySelector('[data-assistant-undo]');assert.ok(undo);
await flush();
const turn=Number(undo.dataset.assistantUndo),before=calls.filter(c=>c.method==='POST').length;
undo.click();await flush();
let dialog=document.querySelector('.assistant-confirm');assert.equal(dialog.open,true);assert.match(dialog.textContent,/restored.txt/);assert.match(dialog.textContent,/changed.txt/);
dialog.querySelector('[data-assistant-confirm="dialog-cancel"]').click();await flush();assert.equal(calls.filter(c=>c.method==='POST').length,before);
undo.click();dialog=document.querySelector('.assistant-confirm');dialog.querySelector('[data-assistant-confirm="dialog-confirm"]').click();
await waitFor(()=>!document.querySelector('[data-assistant-undo]'));
assert.deepEqual(calls.find(c=>c.path==='/design/undo'),{path:'/design/undo',method:'POST',body:{turn}});
assert.match($('content').textContent,/되돌림:.*restored.txt/);assert.match($('content').textContent,/뒤에 바뀌어 건너뜀:.*changed.txt/);
const file=new Blob(['attached text'],{type:'text/plain'});file.name='note.txt';
$('design-file-input').onchange({target:{files:[file],value:''}});
await waitFor(()=>$('design-files').textContent.includes('note.txt'));
const input=$('design-text');input.value='등록';input.oninput();$('design-send').click();
await waitFor(()=>calls.some(c=>c.path==='/design/send'));
const send=calls.find(c=>c.path==='/design/send');assert.equal(send.body.text,'등록');assert.equal(send.body.accepts_choices,true);assert.ok(send.body.chat>0);assert.equal(send.body.mode,'queue');assert.deepEqual(send.body.attachments,[{name:'note.txt',mime:'text/plain',data:btoa('attached text')}]);
await waitFor(()=>document.querySelector('[data-queue-action="cancel"]'));
assert.match($('content').textContent,/등록/);
await waitFor(()=>!$('design-stop').disabled);
$('design-stop').click();await waitFor(()=>calls.some(c=>c.path==='/design/stop'));
assert.deepEqual(calls.find(c=>c.path==='/design/stop').body,{chat,turn:streamTurn});
assert.equal(run('location.pathname'),'/design/1');
assert.equal(run('assistantUnexpected.length'),0,'assistant control reached the generic write dispatcher');
console.log('PASS assistant DOM: actual design/controller/views, enabled nav, stream, attachment/queue/stop, run/MCP/file approval inputs and escape, scoped note refresh and dedup, allow/deny POST/result, blocked text, undo confirmation/cancel/POST/result');

assert.equal(run('assistantSettingsReads'),1,'assistant refresh re-read settings');
console.log('PASS assistant uses one saved settings read and zero live model-list reads');

await move('/design?project=A');
assert.equal($('design-model').value,'codex:second','new room did not start at the last explicit pick');
const savesBeforeNew=calls.filter(c=>c.path==='/design/model').length;
$('design-model').click();$('design-model-name').click();$('design-model-list').querySelector('[data-value="codex:second"]').click();
$('design-text').value='new room';$('design-text').oninput();$('design-send').click();
await waitFor(()=>calls.filter(c=>c.path==='/design/send').length===2);
const newSend=calls.filter(c=>c.path==='/design/send').at(-1);
assert.equal(newSend.body.chat,0);assert.equal(newSend.body.model.model,'second');
await waitFor(()=>run('location.pathname').startsWith('/design/'));
await waitFor(()=>calls.filter(c=>c.path==='/design/model').length===savesBeforeNew+1);
assert.equal(calls.filter(c=>c.path==='/design/model').at(-1).body.chat,0,'new room pick did not use chat 0');
await move('/design/1');
assert.equal($('design-model').value,'codex:second');assert.equal($('design-model').designModel.effort,'low');assert.equal($('design-fast').getAttribute('aria-pressed'),'true');
console.log('PASS room model: last-pick new room, no Default, immediate serialized model/effort/Fast saves including chat 0, first-send snapshot and persisted assistant selection on re-entry');

for(const name of ['', '코리스']) {
 await move('/tasks');
 const expected=name||'Theora';
 run(`{const profileNetwork=assistantNetwork;assistantNetwork=async(path,options)=>{const response=await profileNetwork(path,options);if(path!=='/api/settings')return response;const data=await response.json();data.assistant={...data.assistant,name:${JSON.stringify(name)},avatar:'profile-photo'};return {...response,text:async()=>JSON.stringify(data),json:async()=>data};};}`);
 run(`Object.assign(design,(()=>{${designCode}\nreturn create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun);})());`);
 await move('/design/1');
 const heading=document.querySelector('.design-heading .assistant-answer-heading');
 assert.equal(heading.querySelector('[data-user]').textContent,expected);
 assert.equal(heading.getAttribute('aria-label'),expected);
 assert.equal(heading.querySelector('img').getAttribute('alt'),expected);
 for(const answer of document.querySelectorAll('.design-answer'))assert.equal(answer.querySelector('.assistant-photo img').getAttribute('alt'),expected);
 assert.doesNotMatch(heading.textContent,/비서/);
 const settings=document.createElement('div');
 settings.innerHTML=run(`V.assistantSettings({name:${JSON.stringify(name)},avatar:'profile-photo',mode:'sandbox'})`);
 assert.equal(settings.querySelector('#assistant-name').getAttribute('placeholder'),'Theora');
 assert.equal(settings.querySelector('#assistant-name').value,name);
 assert.equal(settings.querySelector('#assistant-profile-photo img').getAttribute('alt'),expected);
}
console.log('PASS display name: chat heading, accessible name, heading/answer photo alt and settings profile use configured name or Theora; name placeholder is Theora');

// Exercise the same controller and stream placement with a valid running turn but no approval history.
await move('/tasks');
const plainRoom=structuredClone(persisted);
for(const turn of plainRoom.turns){turn.asks=[];turn.blocked=[];}
run('globalThis').plainAssistantRoom=plainRoom;
run(`{const network=assistantNetwork;assistantNetwork=async(path,options)=>{
 if(path==='/api/design/1')return {ok:true,status:200,json:async()=>plainAssistantRoom};
 return network(path,options);
};}`);
run(`Object.assign(design,(()=>{${designCode}\nreturn create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun);})());`);
await move('/design/1');
const plainSource=run('assistantStreams.at(-1)');
plainSource.handlers.update({lastEventId:'1',data:JSON.stringify({chat,turn:streamTurn,run:streamRun,events:[{seq:1,request:1,attempt:1,kind:'reply',item:0,op:'begin',text:'승인 없는 답 후보'}]})});
const plainColumn=document.querySelector(`[data-message="${streamTurn}:answer"] .design-answer-column`);
assert.equal(plainColumn.querySelector('.assistant-ask,[data-ask-result],.assistant-blocked'),null);
assert.equal(plainColumn.querySelector('[data-progress]').nextElementSibling,plainColumn.querySelector('.design-stream'));
assert.equal(plainColumn.querySelector('.design-stream-text').textContent,'승인 없는 답 후보');
console.log('PASS approval order: direct children after work and before answer/error, undo after answer, preview immediately after last record or work, including detail refresh');
