import assert from 'node:assert/strict';
import {boot,run,flush,move,document,$,requests,baseFor,apiOverrides,projects,goals,snapshot,dispatch} from './console_dom_fixture.mjs';

const emit=(kind,value)=>run(`events.handlers.${kind}({data:${JSON.stringify(JSON.stringify(value))}})`);
const quietBoot=path=>boot('http://fixture.invalid'+path,undefined,false,null,null,false);
const reads=()=>requests.filter(path=>['/api/projects','/api/quotas'].includes(path));
let releaseProjects,releaseQuotas;
apiOverrides.set('/api/projects',new Promise(resolve=>releaseProjects=resolve));
apiOverrides.set('/api/quotas',new Promise(resolve=>releaseQuotas=resolve));
const start=reads().length;
quietBoot('/projects');
assert.equal(run('state.snapshot'),null,'fixture has already delivered base');
assert.deepEqual(reads().slice(start),['/api/projects','/api/quotas'],'boot reads must start before base');
goals[0].issue=42;
const first=emit('base',{sources:[baseFor('A')]});await flush();
assert.equal(reads().length,start+2,'base repeated the pending boot reads');
releaseProjects({projects,engines:{A:snapshot.engine},execution:{}});releaseQuotas([]);
await first;await flush();
assert.equal(reads().length,start+2,'first draw repeated the boot reads');
assert.ok(document.querySelector('[data-project="A"]'),'first draw did not finish');
document.querySelector('[data-project="A"]').click();await flush();
const issue=()=>document.querySelector('#page-detail-body a[href*="/issues/"]');
assert.equal(issue(),null,'base without repo must not link an issue');
let metadata={...baseFor('A').snapshot.project,repo:'https://github.com/one/repo',name:'Renamed source'};
let before=requests.length;
await emit('rows',{source:'A',project:metadata});await flush();
assert.equal(requests.length,before,'repo metadata must not read panels');
assert.equal(issue()?.href,'https://github.com/one/repo/issues/42');
assert.match($('page-detail-heading').textContent,/Renamed source/);
assert.match($('project-list').textContent,/Renamed source/);
assert.equal(run('Object.hasOwn(sourceViews.get("A"),"source")'),false,'source id leaked into the snapshot');
metadata={...metadata,repo:'https://github.com/two/repo'};
await emit('rows',{source:'A',project:metadata});await flush();
assert.equal(issue()?.href,'https://github.com/two/repo/issues/42');
await run('openTask("A/g/t")');await flush();
document.querySelector('[data-detail-tab="goal"]').click();await flush();
assert.equal(document.querySelector('#goal-data a[href*="/issues/"]')?.href,'https://github.com/two/repo/issues/42');
await emit('rows',{source:'A',project:{...metadata,repo:'http://insecure.invalid/repo'}});await flush();
assert.equal(document.querySelector('#goal-data a[href*="/issues/"]'),null,'only HTTPS repo URLs may link');
console.log('PASS boot reads before base without repeats; source-keyed project replacement updates issue links and source names without a GET, including detail and HTTPS-only links');
apiOverrides.clear();delete goals[0].issue;

// A failure consumes the initial request; a later base must start a fresh pair.
let reject;
apiOverrides.set('/api/projects',new Promise((_,no)=>reject=no));
let count=reads().length;
quietBoot('/tasks');reject(new Error('initial projects failure'));
await emit('base',{sources:[baseFor('A')]});await flush();
assert.equal(run('state.baseDrawn'),false);
assert.match($('toasts').textContent,/initial projects failure/);
apiOverrides.delete('/api/projects');
await emit('base',{sources:[baseFor('A')]});await flush();
assert.equal(run('state.baseDrawn'),true);assert.equal(reads().length,count+4);

// A URL change cancels the original pair even if their server replies are late.
let late;
apiOverrides.set('/api/projects',new Promise(resolve=>late=resolve));
count=reads().length;
quietBoot('/tasks');
run('address("/projects")');apiOverrides.delete('/api/projects');
await emit('base',{sources:[baseFor('A')]});await flush();
assert.equal(run('state.baseDrawn'),true);assert.equal(reads().length,count+4);
late({projects});await flush();
assert.equal(reads().length,count+4,'late cancelled boot response caused another read');
console.log('PASS failed and cancelled initial reads are consumed; next draw retries once and late cancelled reply does not redraw');

// Initial reads belong to a visible stream, not to the lifetime of the page.
apiOverrides.clear();
for(const phase of ['hidden boot','before base','pending first draw']) {
 let oldProjects,oldQuotas,pending;
 const staleProjects=structuredClone(projects),staleQuotas=[{key:'stale'}];
 apiOverrides.set('/api/projects',new Promise(resolve=>oldProjects=resolve));
 apiOverrides.set('/api/quotas',new Promise(resolve=>oldQuotas=resolve));
 const start=reads().length;
 boot('http://fixture.invalid/projects',undefined,phase==='hidden boot',null,null,false);
 if(phase==='hidden boot') {
  assert.equal(run('events'),null);
  assert.equal(reads().length,start,'hidden boot must not start initial GETs');
 } else {
  assert.equal(reads().length,start+2);
  if(phase==='pending first draw'){pending=emit('base',{sources:[baseFor('A')]});await flush();}
  else {oldProjects({projects:staleProjects});oldQuotas(staleQuotas);await flush();}
  document.hidden=true;dispatch('visibilitychange',{});
  assert.equal(run('events'),null);
 }
 const freshProjects=[...structuredClone(projects),{id:'C',name:'Visible registration '+phase,path:'/isolated/C',current:false}];
 const freshQuotas=[{key:'visible-'+phase}];
 apiOverrides.set('/api/projects',{projects:freshProjects,engines:{A:snapshot.engine},execution:{}});
 apiOverrides.set('/api/quotas',freshQuotas);
 const resume=reads().length;
 document.hidden=false;dispatch('visibilitychange',{});
 assert.ok(run('events'));
 assert.equal(reads().length,resume+2,'first visible connection needs one fresh GET pair');
 await emit('base',{sources:[baseFor('A')]});await flush();
 assert.equal(reads().length,resume+2,'visible base repeated initial GETs');
 assert.match($('project-list').textContent,new RegExp('Visible registration '+phase));
 assert.equal(run('state.quotas[0].key'),freshQuotas[0].key);
 assert.ok(run('projectStreams.has("C")'),'fresh registration must receive a source stream');
 oldProjects({projects:staleProjects});oldQuotas(staleQuotas);await pending;await flush();
 assert.match($('project-list').textContent,new RegExp('Visible registration '+phase));
 assert.equal(run('state.quotas[0].key'),freshQuotas[0].key,'abandoned first read overwrote visible limits');
 assert.equal(reads().length,resume+2,'late abandoned reads caused extra GETs');
}
apiOverrides.clear();
console.log('PASS hidden startup, hide-before-base and hide-during-first-read: no hidden boot GET, fresh visible pair once, late abandoned registration/limits discarded');

// The fixture exposes only the WA public surface consumed by console interactions.
const controls=document.createElement('section');document.body.append(controls);
controls.innerHTML='<wa-input value="initial" size="small"></wa-input><wa-select value="one"></wa-select><wa-button variant="brand" disabled></wa-button><wa-dialog><wa-button></wa-button></wa-dialog>';
for(const [selector,attribute,value,next] of [['wa-input','size','small','medium'],['wa-button','variant','brand','neutral']]) {
 const node=controls.querySelector(selector);assert.equal(node[attribute],value);
 node[attribute]=next;assert.equal(node.getAttribute(attribute),next);
 node.setAttribute(attribute,value);assert.equal(node[attribute],value);
}
for(const tag of ['wa-input','wa-select']) {
 const node=controls.querySelector(tag),events=[];
 node.addEventListener('input',event=>events.push([event.type,event.target.value]));
 node.addEventListener('change',event=>events.push([event.type,event.target.value]));
 assert.equal(node.value,tag==='wa-input'?'initial':'one');
 node.value='two';assert.deepEqual(events,[],'programmatic values must not imply a user edit');
 node.dispatchEvent({type:'input',bubbles:true});node.dispatchEvent({type:'change',bubbles:true});
 assert.deepEqual(events,[['input','two'],['change','two']]);
 node.setAttribute('checked','');assert.equal(node.checked,true);
 node.checked=false;assert.equal(node.checked,false);node.checked=true;assert.equal(node.checked,true);
}
const action=controls.querySelector('wa-button');let clicks=0;
action.onclick=()=>clicks++;
document.activeElement=document.body;action.click();action.focus();
assert.equal(clicks,0);assert.equal(document.activeElement,document.body,'disabled WA control must not take focus');
action.disabled=false;assert.equal(action.hasAttribute('disabled'),false);
action.click();action.focus({preventScroll:true});
assert.equal(clicks,1);assert.equal(document.activeElement,action);assert.equal(action.focusOptions.preventScroll,true);
action.setAttribute('disabled','');assert.equal(action.disabled,true);
const dialog=controls.querySelector('wa-dialog'),inside=dialog.querySelector('wa-button'),lifecycle=[];
for(const type of ['wa-show','wa-after-show','wa-hide','wa-after-hide'])controls.addEventListener(type,event=>{assert.equal(event.target,dialog);lifecycle.push([event.type,dialog.open]);});
assert.equal(dialog.open,false);inside.focus();assert.equal(document.activeElement,action,'closed WA dialog must not expose focusable content');
await dialog.show();assert.equal(dialog.open,true);assert.equal(dialog.hasAttribute('open'),true);
inside.focus();assert.equal(document.activeElement,inside);
await dialog.show();assert.deepEqual(lifecycle,[['wa-show',true],['wa-after-show',true]],'showing an open surface must not duplicate lifecycle events');
await dialog.hide();assert.equal(dialog.open,false);assert.equal(dialog.hasAttribute('open'),false);
await dialog.hide();assert.deepEqual(lifecycle,[['wa-show',true],['wa-after-show',true],['wa-hide',false],['wa-after-hide',false]]);
lifecycle.length=0;dialog.open=true;await Promise.resolve();dialog.open=false;await Promise.resolve();
assert.deepEqual(lifecycle,[['wa-show',true],['wa-after-show',true],['wa-hide',false],['wa-after-hide',false]],'property changes and methods must expose the same public lifecycle');
controls.remove();
console.log('PASS WA public properties, input/change, disabled actions, focus, show/hide and ordered bubbling lifecycle without shadow DOM');
