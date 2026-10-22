// The shipped console controller and the shipped design controller, driven
// through the real page-entry base read and the real visibilitychange handler:
// the list count badges and the read request a real draw produces (§20.9·§20.10).
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
// The shared console fixture also carries its own contracts; skip those here.
process.argv[2]='rows';
const F=await import('./console_project_route_test.mjs');
const {run,flush,move,dispatch,document,apiOverrides,boot,mediaDefaults}=F;

// The fixture predates the design panel: give its element class the two standard
// operations design.js uses to swap panes and toggle the draft panel.
const element=Object.getPrototypeOf(document.body);
element.replaceWith=function(node){const parent=this.parent;parent.children[parent.children.indexOf(this)]=node;node.parent=parent;this.parent=null;};
element.toggleAttribute=function(name,on){on??=!this.hasAttribute(name);if(on)this.setAttribute(name,'');else this.removeAttribute(name);};
// The fixture records no listeners; nothing here needs removal to be observable.
element.removeEventListener=function(){};

// Swap the console's design module for the shipped controller, built with the
// same shell functions the console uses, so the console's own base read and
// visibilitychange handler drive its draw and read request.
const designSource=(await readFile(new URL('./console/design.js',import.meta.url),'utf8'))
 .replace("import * as V from '/static/views.js';",'')
 .split(/\r?\n/).map(line=>line.replace(/^export /,'')).join('\n');
const install=`
// The shared fixture's observers only offer observe(); the reading observer
// closes with disconnect().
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

// One page load: the entry base read plus the shell's visibilitychange listener.
async function page(hidden) {
 apiOverrides.set('/api/design',{chats:[chat(7,{unread_answers:1,unread_errors:1}),chat(8,{unread_answers:3,unread_errors:1}),chat(9),chat(10,{kind:'telegram'}),chat(11,{pending:true,unread_answers:2,unread_errors:1})]});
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
// The console's own panel redraw for a stored design change.
async function storedChange() {
 run(`events.handlers.tables({data:${JSON.stringify(JSON.stringify({project:'A',tables:['design_turns']}))}})`);
 for(let i=0;i<12;i++)await flush();
}
const item=id=>document.querySelectorAll('.design-chat').find(node=>node.getAttribute('href')==='/design/'+id);
const counts=node=>node.querySelectorAll('.badge').filter(badge=>['badge open','badge blocked'].includes(badge.className)).map(badge=>badge.className+' '+badge.textContent);

// A page opened while hidden still draws its first chat base, and the list
// already carries the counts of the chats the person is not looking at.
await page(true);
assert.ok(drawn(),'a hidden tab must still draw its first chat base');
assert.match(document.getElementById('design-thread').textContent,/첫 답/);
assert.deepEqual(counts(item(8)),['badge open 새 답 3','badge blocked 새 오류 1']);
assert.deepEqual(counts(item(9)),[]);
assert.deepEqual(counts(item(7)),[]);
assert.deepEqual(item(10).querySelectorAll('.badge').map(badge=>badge.textContent),['Telegram'],'a Telegram chat shows no count');
// A chat that is answering and also has unread answers keeps its own status
// badge, its counts in one group, and its title.
assert.deepEqual(item(11).querySelectorAll('.badge').map(badge=>badge.textContent),['답하는 중','새 답 2','새 오류 1']);
assert.equal(item(11).querySelector('.design-chat-badges')?.querySelectorAll('.badge').length,2,'the two count badges are not one wrapping group beside the title');
assert.equal(item(11).querySelector('strong').textContent,'대화 11');
assert.equal(posts(),0,'a hidden tab stored the drawn chat as read');

// Returning to the tab runs the shipped visibilitychange handler, which reads
// the visible panel again; that draw stores exactly the turns it showed.
document.hidden=false;
dispatch('visibilitychange',{});
for(let i=0;i<12;i++)await flush();
assert.equal(posted(),JSON.stringify([{path:'/design/read',body:{chat:7,turns:[70,71]}}]),'returning to the tab did not store one read for the open chat');

// The redraw that follows a stored read has no unread turn, so the same path
// asks again only while something is still unread.
apiOverrides.set('/api/design/7',detail(7,readTurns()));
await storedChange();
assert.equal(posts(),1,'a draw without unread turns read the chat again');
// A detail GET started while visible but answered after the tab was hidden
// still finishes its draw, and must not be taken as having been seen.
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

// Leaving the chat while its detail GET is out must not store a read for the
// chat the person left.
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

// A failed read keeps the badges as its only sign: no toast, and the next draw
// of the same unread turns asks again.
await page(false);
run('readPosts.length=0');
run('readFault=true');
await storedChange();
assert.equal(posts(),1,'a stored change with unread turns did not ask the read path');
assert.equal(document.getElementById('toasts').textContent,'','a failed read request was reported as an error');
run('readFault=false');
await storedChange();
assert.equal(posts(),2,'a failed read request was not retried on the next draw');

// A narrow screen shows one pane: a turn that arrives while the list or the
// draft covers the body is not read, and returning to the body reads that turn
// alone (§3.1).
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
// The body returns and stores only the turns it now shows.
run('document.getElementById("design-draft-toggle").onclick()');
for(const i of [0,1,2,3])await flush();
assert.equal(run('JSON.stringify(readPosts)'),JSON.stringify([{path:'/design/read',body:{chat:7,turns:[70,71,73]}}]),'returning to the body did not read the turn it showed');
assert.equal(document.activeElement?.id,'design-draft-toggle','returning to the body did not return the focus to its trigger');
mediaDefaults.clear();
console.log('PASS console page entry: hidden first base draws without reading, visibilitychange reads once, unread-free draws do not, held and abandoned detail reads store nothing, a narrow screen\'s list or draft covering the body stores nothing and its return reads the turns it shows, a failed read leaves no toast and retries');
console.log(`Environment ${process.version} ${process.platform}/${process.arch}; shipped console.js and design.js on the isolated fixture DOM, no browser layout or style checks`);
