import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
process.argv[2]='rows';
const F=await import('./console_dom_fixture.mjs');
const {run,flush,move,dispatch,document,apiOverrides,boot,mediaDefaults}=F;

// The fixture element class needs the pane and draft operations design.js calls.
const element=Object.getPrototypeOf(document.body);
element.replaceWith=function(node){const parent=this.parent;parent.children[parent.children.indexOf(this)]=node;node.parent=parent;this.parent=null;};
element.toggleAttribute=function(name,on){on??=!this.hasAttribute(name);if(on)this.setAttribute(name,'');else this.removeAttribute(name);};
// The fixture records no listeners, so removal is not observable here.
element.removeEventListener=function(){};

const designSource=(await readFile(new URL('./console/design.js',import.meta.url),'utf8'))
 .replace(/^import .*;\r?\n/gm,'')
 .split(/\r?\n/).map(line=>line.replace(/^export /,'')).join('\n');
const install=`
// The fixture observers only offer observe; the reading observer closes with disconnect.
globalThis.ResizeObserver=class{constructor(fn){this.fn=fn;}observe(){}unobserve(){}disconnect(){}};
globalThis.MutationObserver=class{constructor(fn){this.fn=fn;}observe(){}disconnect(){}takeRecords(){return [];}};
globalThis.readPosts=[];
globalThis.readFault=false;
const composeStore={get:()=>({}),put:()=>({}),delete:()=>({})};
globalThis.indexedDB={open(){
 const tx={objectStore:()=>composeStore};
 const db={createObjectStore(){},transaction(){setImmediate(()=>tx.oncomplete&&tx.oncomplete());return tx;}};
 const req={result:db};setImmediate(()=>req.onsuccess&&req.onsuccess());return req;
}};
const shellFetch=fetch;
fetch=async(path,options)=>{
 if(options?.method==='POST'&&String(path).startsWith('/design/read')){
  readPosts.push({path:String(path).replace(/\\?.*$/,''),body:JSON.parse(options.body)});
  if(readFault)return {ok:false,status:500,text:async()=>'읽음 저장 실패'};
 }
 return shellFetch(path,options);
};
const real=(function(){${designSource}
return create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun);})();
design.draw=(...args)=>real.draw(...args);
design.log=(...args)=>real.log(...args);
design.refreshLogs=(...args)=>real.refreshLogs(...args);
'installed'`;

const at='2026-10-20T00:00:00Z';
const chat=(id,fields={})=>({id,title:'대화 '+id,created_at:at,updated_at:at,...fields});
const turn=(id,unread,fields)=>({id,text:'질문 '+id,delivery:'done',unread,created_at:at,...fields});
const detail=(id,turns)=>({chat:chat(id),turns});
const unread=()=>[turn(70,true,{answer:'첫 답'}),turn(71,true,{error:'설계자가 답하지 못했습니다.'}),turn(72,false,{answer:'읽은 답'})];
const readTurns=()=>[turn(70,false,{answer:'첫 답'}),turn(71,false,{error:'설계자가 답하지 못했습니다.'})];
const settings={roles:{reviewer:[{provider:'codex',model:'fixture'}]},models:{}};

async function page(hidden) {
 apiOverrides.set('/api/design',{chats:[chat(7,{unread_answers:1,unread_errors:1}),chat(8,{error:true,unread_answers:3,unread_errors:1}),chat(9),chat(10,{kind:'telegram',unread_answers:1,unread_errors:1}),chat(11,{pending:true,error:true,unread_answers:2,unread_errors:1}),chat(12,{pending:true,pending_choice:120,running:false}),chat(13)]});
 apiOverrides.set('/api/design/7',detail(7,unread()));
 apiOverrides.set('/api/design/9',detail(9,[]));
 apiOverrides.set('/api/settings',settings);
 boot('http://fixture.invalid/design/7',undefined,hidden);
 assert.equal(run(install),'installed');
 for(let i=0;i<12;i++)await flush();
}
const posts=()=>run('readPosts.length');
const posted=()=>JSON.stringify(run('readPosts'));
const drawn=()=>!!document.getElementById('design-thread');
async function storedChange() {
 run(`events.handlers.tables({data:${JSON.stringify(JSON.stringify({project:'A',tables:['design_turns']}))}})`);
 for(let i=0;i<12;i++)await flush();
}
const item=id=>document.querySelectorAll('.design-chat').find(node=>node.getAttribute('href')==='/design/'+id);
const counts=node=>node.querySelectorAll('.unread-count').map(badge=>[badge.textContent,badge.getAttribute('role'),badge.getAttribute('aria-label')]);

await page(true);
assert.ok(!run('events'),'a hidden tab opened the engine stream');
assert.equal(run('projectStreams.size'),0);
assert.equal(drawn(),false,'a hidden tab drew before any base');
assert.equal(posts(),0);

document.hidden=false;
dispatch('visibilitychange',{});
for(let i=0;i<12;i++)await flush();
assert.ok(drawn(),'the first visible base must draw the chat');
assert.match(document.getElementById('design-thread').textContent,/첫 답/);
assert.deepEqual(counts(item(8)),[['4','img','읽지 않은 답 4개']]);
assert.deepEqual(counts(item(9)),[]);
assert.deepEqual(counts(item(7)),[]);
assert.deepEqual(counts(item(10)),[['2','img','읽지 않은 답 2개']],'a stored chat uses ordinary unread counts regardless of its saved kind');
assert.equal(item(9).querySelector('.design-chat-status'),null);
assert.equal(item(10).querySelector('.design-chat-status'),null);
assert.deepEqual(counts(item(11)),[['3','img','읽지 않은 답 3개']]);
assert.ok(item(12),'an open decision card beyond the five-row limit must remain in the list');
assert.equal(item(13),undefined,'an ordinary chat beyond the five-row limit must stay collapsed');
for(const [id,icon,label] of [[11,'spinner','답하는 중'],[8,'triangle','오류'],[12,'list','답을 선택하세요']]) {
 assert.equal(item(id).querySelectorAll('.design-chat-status').length,1);
 const status=item(id).querySelector('[role="img"]');
 assert.equal(status.getAttribute('aria-label'),label);
 assert.equal(status.getAttribute('title'),label);
 assert.equal(status.querySelector('svg').dataset.icon,icon);
 if(id===12)assert.equal(status.querySelector('svg[data-icon="spinner"]'),null);
 assert.equal(status.textContent,'');
}
for(const row of document.querySelectorAll('.design-chat')) {
 assert.equal(row.querySelector('time').getAttribute('datetime'),at);
 assert.equal(row.querySelector('small').textContent,'');
 assert.doesNotMatch(row.textContent,/답하는 중|오류|새 답|새 오류/);
}
assert.equal(item(11).querySelector('strong').textContent,'대화 11');
assert.equal(posted(),JSON.stringify([{path:'/design/read',body:{chat:7,turns:[70,71]}}]),'the visible base did not store one read for the open chat');

apiOverrides.set('/api/design/7',detail(7,readTurns()));
await storedChange();
assert.equal(posts(),1,'a draw without unread turns read the chat again');
let release;
apiOverrides.set('/api/design/7',new Promise(resolve=>release=resolve));
await storedChange();
assert.equal(typeof release,'function','the stored change did not read the chat');
document.hidden=true;
dispatch('visibilitychange',{});
release(detail(7,unread()));
for(let i=0;i<12;i++)await flush();
assert.ok(drawn(),'the held detail read must still finish its draw');
assert.equal(posts(),1,'a draw that ended in a hidden tab stored a read');
document.hidden=false;
dispatch('visibilitychange',{});
for(let i=0;i<12;i++)await flush();
assert.equal(posts(),2,'the chat was not read after the tab became visible');

await page(false);
run('readPosts.length=0');
let lateRelease;
apiOverrides.set('/api/design/7',new Promise(resolve=>lateRelease=resolve));
await storedChange();
assert.equal(typeof lateRelease,'function');
await move('/design/9');
for(let i=0;i<8;i++)await flush();
lateRelease(detail(7,unread()));
for(let i=0;i<12;i++)await flush();
assert.equal(posts(),0,'a chat the person left was stored as read');

await page(false);
run('readPosts.length=0');
run('readFault=true');
await storedChange();
assert.equal(posts(),1,'a stored change with unread turns did not ask the read path');
assert.equal(document.getElementById('toasts').textContent,'','a failed read request was reported as an error');
run('readFault=false');
await storedChange();
assert.equal(posts(),2,'a failed read request was not retried on the next draw');

mediaDefaults.set('(width < 1000px)',true);
await page(false);
assert.equal(posts(),1,'the visible body of the open chat did not store its read');
run('document.getElementById("design-list-toggle").onclick()');
assert.equal(document.querySelector('.design-list').hidden,false,'the list did not open');
assert.equal(document.querySelector('.design-conversation').hidden,true,'the body stayed in view under the list');
run('readPosts.length=0');
apiOverrides.set('/api/design/7',detail(7,[...unread(),turn(73,true,{answer:'새 답'})]));
await storedChange();
assert.equal(posts(),0,'a turn that arrived under the list was stored as read');
run('document.getElementById("design-draft-toggle").onclick()');
assert.equal(document.querySelector('.design-draft').hidden,false,'the draft did not open');
await storedChange();
assert.equal(posts(),0,'a turn that arrived under the draft was stored as read');
run('document.getElementById("design-draft-toggle").onclick()');
for(const i of [0,1,2,3])await flush();
assert.equal(run('JSON.stringify(readPosts)'),JSON.stringify([{path:'/design/read',body:{chat:7,turns:[70,71,73]}}]),'returning to the body did not read the turn it showed');
assert.equal(document.activeElement?.id,'design-draft-toggle','returning to the body did not return the focus to its trigger');
mediaDefaults.clear();

const chats=[chat(7,{project:'A',project_name:'Alpha',unread_answers:1,unread_errors:1}),chat(7,{project:'B',project_name:'Beta',unread_answers:4,unread_errors:1}),chat(8,{project:'A',project_name:'Alpha',unread_answers:4}),chat(12,{project:'B',project_name:'Beta',unread_errors:3})];
apiOverrides.set('/api/design',{chats});
for(const project of ['A','B'])apiOverrides.set('/api/design/7?project='+project,{chat:chat(7,{project}),turns:[]});
boot('http://fixture.invalid/design/7?source=B');
assert.equal(run(install),'installed');await flush();
const emit=(project,event,value)=>run(`${project==='A'?'events':'projectStreams.get("B")'}.handlers.${event}({data:${JSON.stringify(JSON.stringify(value))}})`);
for(const [project,design_unread] of [['A',{'7':2,'8':4}],['B',{'7':5,'12':3}]]) {
 const base=F.baseFor(project);base.snapshot.design_unread=design_unread;
 await emit(project,'base',{sources:[base]});
}
await flush();
const sourceItem=project=>document.querySelector(`.design-chat[href="/design/7?source=${project}"]`);
assert.deepEqual(counts(sourceItem('A')),[['2','img','읽지 않은 답 2개']],'a different project with the same chat id lost its badge');
assert.deepEqual(counts(sourceItem('B')),[]);
assert.equal(sourceItem('A').closest('.design-group').querySelector('[data-chat-group] [data-user]').textContent,'Alpha','the project group label was removed with the time');
assert.equal(sourceItem('B').querySelector('time').getAttribute('datetime'),at);
function navigationCount(total) {
 const badges=document.querySelectorAll('[data-design-unread]');assert.equal(badges.length,2);
 for(const badge of badges) {
  assert.equal(badge.textContent,String(total));assert.equal(badge.hidden,total===0);
  assert.equal(badge.getAttribute('aria-hidden'),'true');
  assert.equal(badge.closest('a').getAttribute('aria-label'),total?`대화 · 읽지 않은 답 ${total}개`:null);
 }
}
navigationCount(9);
// Exercise the registered links; navigation must add back the open B chat without another base.
await move('/tasks');navigationCount(14);
await move('/design/7?source=B');navigationCount(9);
await move('/settings');navigationCount(14);
assert.equal(run('projectStreams.get("B")?.path'),'/events?project=B','settings disconnected the external source');
await emit('B','rows',{source:'B',design_unread:{'7':6,'12':4}});await flush();navigationCount(16);
assert.equal(run('screen'),'settings','an unread push navigated away from settings');
await move('/design/7?source=B');navigationCount(10);
await move('/tasks?project=A');navigationCount(16);
apiOverrides.set('/api/projects',{projects:F.projects.map(p=>p.id==='B'?{...p,error:'database unreadable'}:p)});
await emit('A','tables',{project:'A',tables:['projects']});await flush();navigationCount(6);
apiOverrides.delete('/api/projects');
await emit('A','tables',{project:'A',tables:['projects']});await flush();
const fresh=F.baseFor('B');fresh.snapshot.design_unread={'7':6,'12':4};
await emit('B','base',{sources:[fresh]});await flush();navigationCount(16);
for(const project of ['A','B'])await emit(project,'rows',{source:project,design_unread:{}});
await flush();navigationCount(0);
console.log('PASS unread icons and totals: accessible spinner/triangle/list, open decision cards beyond the row limit, one combined numeric row badge, list update time, stored chat kind uses ordinary counts, source-qualified open exclusion, all-source navigation counts and settings rows updates, empty totals hide and clear link labels');
console.log('PASS console page entry: a hidden tab opens no stream and draws nothing, the first visible base draws without a stored read then reads once, unread-free draws do not, held and abandoned detail reads store nothing, a narrow screen\'s list or draft covering the body stores nothing and its return reads the turns it shows, a failed read leaves no toast and retries');
console.log(`Environment ${process.version} ${process.platform}/${process.arch}; shipped console.js and design.js on the isolated fixture DOM, no browser layout or style checks`);
