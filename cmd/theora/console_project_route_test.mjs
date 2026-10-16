// Run the shipped controller and views with isolated API data and a small DOM.
// This fixture checks interactions, not browser layout.
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';
import vm from 'node:vm';
import {createRequire} from 'node:module';
globalThis.ELK=createRequire(import.meta.url)('./console/elk.bundled.js');
const read=name=>readFile(new URL(name,import.meta.url),'utf8');
const dataURL=text=>'data:text/javascript;base64,'+Buffer.from(text).toString('base64');
const graph=dataURL(await read('console/graph.js'));
const table=dataURL(await read('console/table.js')),T=await import(table);
const views=dataURL((await read('console/views.js')).replace("'./graph.js'",JSON.stringify(graph)).replace("'./table.js'",JSON.stringify(table)));
const E=await import(dataURL(await read('console/execution.js')));
const shipped=await import(views), graphWork=new Set();
const V={...shipped,boardGraph:(...args)=>{
 const promise=shipped.boardGraph(...args);graphWork.add(promise);
 promise.then(()=>graphWork.delete(promise),()=>graphWork.delete(promise));return promise;
}};
const {goalLink}=await import(dataURL((await read('console/design.js')).replace("'/static/views.js'",JSON.stringify(views))+'\nexport {goalLink};'));
const code=(await read('console/console.js')).replace(/^import .*;\r?\n/gm,'');
const html=await read('console/index.html');
const attrName=name=>name.replace(/-([a-z])/g,(_,c)=>c.toUpperCase());
class Element {
 constructor(tag='div'){this.tag=tag;this.style={};this.attrs={};this.dataset={};this.children=[];this.hidden=false;this.value='';this.scrollTop=0;this.scrollHeight=0;this.clientHeight=100;this.clientWidth=1168;this._text='';this._html='';this.handlers={};}
 get id(){return this.attrs.id||'';} set id(x){this.attrs.id=x;}
 get className(){return this.attrs.class||'';} set className(x){this.attrs.class=x;}
 get classList(){return {contains:c=>this.className.split(' ').includes(c),add:c=>this.classList.toggle(c,true),remove:c=>this.classList.toggle(c,false),toggle:(c,on)=>{const set=new Set(this.className.split(' ').filter(Boolean));on??=!set.has(c);on?set.add(c):set.delete(c);this.className=[...set].join(' ');return on;}};}
 setAttribute(k,v){this.attrs[k]=String(v);if(k.startsWith('data-'))this.dataset[attrName(k.slice(5))]=String(v);if(k==='hidden')this.hidden=true;if(k==='value')this.value=v;}
 getAttribute(k){return k.startsWith('data-')?this.dataset[attrName(k.slice(5))]??null:this.attrs[k]??null;} hasAttribute(k){return this.getAttribute(k)!==null;}
 removeAttribute(k){delete this.attrs[k];if(k.startsWith('data-'))delete this.dataset[attrName(k.slice(5))];}
 cloneNode(deep=false){const n=new Element(this.tag);for(const [k,v] of Object.entries(this.attrs))n.setAttribute(k,v);n._text=this._text;if(deep)n.append(...this.children.map(c=>c.cloneNode(true)));return n;}
 append(...nodes){for(const n of nodes){n.remove();n.parent=this;this.children.push(n);}}
 before(n){const p=this.parent;p.children.splice(p.children.indexOf(this),0,n);n.parent=p;}
 remove(){if(this.parent)this.parent.children=this.parent.children.filter(n=>n!==this);this.parent=null;}
 replaceChildren(...nodes){for(const n of this.children)n.parent=null;this.children=[];this._html='';this._text='';this.append(...nodes);}
 set innerHTML(text){this.replaceChildren();this._html=text;parse(text,this);}
 get innerHTML(){return this._html;}
 set textContent(text){this.replaceChildren();this._text=String(text);}
 get textContent(){return this._text+this.children.map(n=>n.textContent).join('');}
 get href(){return new URL(this.attrs.href||'',location.href).href;} set href(x){this.attrs.href=x;}
 getBoundingClientRect(){return this.bounds||{bottom:60};}
 get firstChild(){return this.children[0];}
 contains(el){return el===this||this.children.some(n=>n.contains(el));}
 matches(selector){if(selector===':popover-open')return !!this.popoverOpen;return selector.split(',').some(s=>match(this,s.trim()));}
 showPopover(){this.popoverOpen=true;for(const fn of this.handlers.toggle||[])fn({newState:'open'});}
 hidePopover(){this.popoverOpen=false;for(const fn of this.handlers.toggle||[])fn({newState:'closed'});}
 closest(selector){return this.matches(selector)?this:this.parent?.closest(selector)||null;}
 querySelectorAll(selector){const all=[];const walk=n=>{for(const c of n.children){if(c.matches(selector))all.push(c);walk(c);}};walk(this);return all;}
 querySelector(selector){return this.querySelectorAll(selector)[0]||null;}
 addEventListener(type,fn){(this.handlers[type]??=[]).push(fn);}
 focus(options){document.activeElement=this;this.focusOptions=options;} scrollIntoView(options){this.scrollOptions=options;}
 click(){dispatch('click',{target:this,button:0});}
}
function match(node,s){
 const parts=s.split(/\s+/);if(parts.length>1){const last=parts.pop();return match(node,last)&&!!node.parent?.closest(parts.join(' '));}
 const tag=s.match(/^[a-z][a-z0-9-]*/);if(tag&&node.tag!==tag[0])return false;
 for(const [,id] of s.matchAll(/#([\w-]+)/g))if(node.id!==id)return false;
 for(const [,cls] of s.matchAll(/\.([\w-]+)/g))if(!node.classList.contains(cls))return false;
 for(const [,key,value] of s.matchAll(/\[([\w-]+)(?:="([^"]*)")?\]/g))if(!node.hasAttribute(key)||(value!==undefined&&node.getAttribute(key)!==value))return false;
 return true;
}
function parse(text,root){
 const stack=[root];for(const token of text.matchAll(/<\/?([\w-]+)([^>]*)>|([^<]+)/g)){
  if(token[3]){stack.at(-1)._text+=token[3];continue;}
  if(token[0].startsWith('</')){if(stack.length>1)stack.pop();continue;}
  const n=new Element(token[1]);for(const a of token[2].matchAll(/([\w-]+)(?:="([^"]*)")?/g))n.setAttribute(a[1],a[2]??'');
  stack.at(-1).append(n);if(!['input','meta','link','br','hr'].includes(n.tag)&&!token[0].endsWith('/>'))stack.push(n);
 }
}
const body=new Element('body');body.innerHTML=html.slice(html.indexOf('<body>')+6,html.indexOf('</body>'));
const handlers={},windowHandlers={};
const document={body,documentElement:new Element('html'),activeElement:null,getElementById:id=>body.querySelector('#'+id),querySelector:s=>body.querySelector(s),querySelectorAll:s=>body.querySelectorAll(s),createElement:tag=>new Element(tag),createTextNode:text=>{const n=new Element('text');n.textContent=text;return n;},addEventListener:(type,fn)=>(handlers[type]??=[]).push(fn)};
document.defaultView={ResizeObserver:class{constructor(fn){this.fn=fn;}observe(node){node.resize=()=>this.fn();}}};
const $=document.getElementById;
let location=new URL('http://fixture.invalid/tasks');
const entries=[location.href];let position=0;
const history={pushState(_a,_b,path){entries.splice(++position);entries.push(new URL(path,location).href);location=new URL(entries[position]);context.location=location;},replaceState(_a,_b,path){entries[position]=new URL(path,location).href;location=new URL(entries[position]);context.location=location;}};
const counts=(ready=0,blocked=0)=>({ready,blocked,pending:0,running:0,done:1});
const projects=[{id:'A',name:'Alpha',path:'/isolated/A',current:true,counts:counts(1)},{id:'B',name:'Beta',path:'/isolated/B',current:false,counts:counts(0,1)}];
const row=p=>({depth:0,project:p.id,project_name:p.name,goal:'g',id:'t',seq:1,goal_seq:1,goal_title:p.name+' Goal',title:p.name+' Task',status:p.current?'ready':'blocked',blocked_reason:p.current?'':'budget_exhausted: fixture',questions:['fixture question'],attempt:0,spec:'spec',before:[],after:[],touches:[],deps:[],links:[],runs:[],related:[],merged_commit:'',updated_at:'2026-10-15T12:00:00Z'});
const rows=projects.map(row);
const goals=projects.map(p=>({project:p.id,project_name:p.name,id:'g',seq:1,title:p.name+' Goal',status:'open',stopped:false,done:0,total:1,summary:'summary',tasks:[{...row(p),project:undefined}]}));
const snapshot={project:{name:'Alpha',branch:'main',path:'/isolated/A'},engine:{state:'stopped',revision:'x',ui_revision:'x',restarts:0,last_exit:0},control:{mode:'stopped',scope:[],target:''},counts:counts(1),tasks:[{...rows[0],project:undefined}],graph_tasks:[],goals:[{...goals[0],project:undefined}],inbox:[]};
let requests=[],writes=[],slow=null,partial=false,doneRows=null;
function donePage(url) {
 const q=url.searchParams.get('q')?.toLowerCase()||'',project=url.searchParams.get('project'),grouped=url.searchParams.get('sort')==='goal';
 const key=t=>t.project+'/'+t.goal+'/'+t.id;
 const matched=doneRows.filter(t=>(!project||t.project===project)&&`${t.project_name} ${t.goal} ${t.goal_title} ${t.id} ${t.title} ${t.spec}`.toLowerCase().includes(q));
 matched.sort((a,b)=>(grouped&&(a.project+'/'+a.goal).localeCompare(b.project+'/'+b.goal))||Date.parse(b.updated_at)-Date.parse(a.updated_at)||key(a).localeCompare(key(b)));
 const page=Number(url.searchParams.get('page')||1),rows=matched.slice((page-1)*50,page*50),groups=[];
 if(grouped)for(const t of rows){if(groups.at(-1)?.project!==t.project||groups.at(-1)?.goal!==t.goal)groups.push({project:t.project,project_name:t.project_name,goal:t.goal,goal_title:t.goal_title,rows:[]});groups.at(-1).rows.push(t);}
 return {projects,counts:counts(),rows,groups,total:matched.length,page};
}
const response=data=>({ok:true,status:200,json:async()=>structuredClone(data),text:async()=>typeof data==='string'?data:JSON.stringify(data)});
async function fetch(path,options={}){
 const url=new URL(path,location);requests.push(url.pathname+url.search);
 if(options.method==='POST'){writes.push({url,options});return response({});}
 if(url.pathname==='/api/snapshot')return response(snapshot);
 if(url.pathname==='/api/quotas')return response([{key:'codex',provider:'codex',connected:false,rank:1,name:'fixture',windows:[]}]);
 if(url.pathname==='/api/projects')return response({projects});
 if(url.pathname==='/api/project-board'){
  const project=url.searchParams.get('project'),q=url.searchParams.get('q')?.toLowerCase()||'';
  const matched=rows.filter(t=>(!project||t.project===project)&&`${t.project_name} ${t.goal} ${t.goal_title} ${t.id} ${t.title} ${t.spec}`.toLowerCase().includes(q));
  const tasks=matched.filter(t=>t.status!=='done');
  const data={projects,counts:counts(tasks.filter(t=>t.status==='ready').length,tasks.filter(t=>t.status==='blocked').length),tasks,goals:goals.filter(g=>(!project||g.project===project)&&(!q||matched.some(t=>V.goalKey(t)===V.goalKey(g)))),graph_sources:projects.filter(p=>!project||p.id===project).map(p=>({project:p.id,tasks:tasks.filter(t=>t.project===p.id),graph_tasks:matched.filter(t=>t.project===p.id&&t.status==='done')})),goal_tasks:matched,partial,registry_error:partial?'fixture registry offline':''};
  const captured=structuredClone(data);
  if(slow&&project===slow.project){const slot=slow;slow=null;await new Promise(resolve=>slot.release=resolve);}
  return response(captured);
 }
 if(url.pathname==='/api/project-done'&&doneRows)return response(donePage(url));
 if(url.pathname==='/api/project-done')return response({projects,partial,registry_error:partial?'fixture registry offline':'',counts:counts(1,1),rows:rows.map(t=>({...t,status:'done'})),total:120,page:Number(url.searchParams.get('page')||1)});
 if(url.pathname.startsWith('/api/task/'))return response((doneRows||rows).find(t=>t.project===url.searchParams.get('project')&&url.pathname.endsWith('/'+t.goal+'/'+t.id)));
 if(url.pathname.startsWith('/api/goal/'))return response(goals.find(g=>g.project===url.searchParams.get('project')));
 if(url.pathname.startsWith('/api/log/'))return response([]);
 if(url.pathname.startsWith('/log/'))return response('raw '+url.searchParams.get('project'));
 throw new Error('unexpected request '+url);
}
const storage=new Map();
let context, eventStream;
const timers=new Map();let timerID=0;
const interval=(fn,ms)=>{const id=++timerID;timers.set(id,{fn,ms});return id;};
async function tick(){for(const {fn,ms} of [...timers.values()])if(ms===60000)await fn();await flush();}
function boot(path) {
 timers.clear();document.hidden=false;
 body.innerHTML=html.slice(html.indexOf('<body>')+6,html.indexOf('</body>'));
 for(const key of Object.keys(handlers))delete handlers[key];for(const key of Object.keys(windowHandlers))delete windowHandlers[key];
 location=new URL(path);entries.splice(0,entries.length,location.href);position=0;
 context=vm.createContext({ResizeObserver:class{constructor(fn){this.fn=fn;}observe(node){node.resize=()=>this.fn();node.resize();}},V,T,E,D:{create:()=>({draw:async root=>{root.innerHTML=goalLink('g');}})},document,location,history,URL,URLSearchParams,fetch,console,localStorage:{getItem:k=>storage.get(k),setItem:(k,v)=>storage.set(k,v)},window:{addEventListener:(type,fn)=>windowHandlers[type]=fn,matchMedia:()=>({matches:false,addEventListener(){}})},EventSource:class{constructor(){eventStream=this;this.handlers={};}addEventListener(type,fn){this.handlers[type]=fn;}},setTimeout,clearTimeout,setInterval:interval,clearInterval:id=>timers.delete(id),prompt:()=> 'reason'});
 vm.runInContext(code,context);
}
boot(location.href);
const run=text=>vm.runInContext(text,context);
const flush=async(waitGraph=true)=>{for(let i=0;i<8;i++){await new Promise(resolve=>setImmediate(resolve));if(waitGraph)await Promise.allSettled([...graphWork]);}};
function dispatch(type,event){event.preventDefault??=()=>{};for(const fn of handlers[type]||[])fn(event);}
async function move(path){await run('navigate('+JSON.stringify(path)+')');}
async function back(delta){position+=delta;location=new URL(entries[position]);context.location=location;await windowHandlers.popstate();}
const boardRows=()=>document.querySelectorAll('#board tr[data-task]').map(row=>row.dataset.task);
function filterBar(){
 assert.equal($('goal-filter'),null);
 const filters=$('filters'),wrap=$('content-wrap');
 assert.equal(filters.hidden,false);assert.equal(filters.parent,wrap);assert.equal(wrap.children[0],filters);
 assert.equal(wrap.children[1],$('content'));assert.equal(document.querySelector('header').contains(filters),false);
 assert.deepEqual(filters.children.map(n=>n.id),['toolbar-left','toolbar-right']);
 assert.deepEqual($('toolbar-left').children.map(n=>n.id),['project-filter','page-tools','search','page-summary']);
}
function check(project,ready,blocked){
 assert.equal($('project-filter').value,project);assert.equal($('done-count').textContent,'1');
 assert.equal(document.querySelector('[data-count="ready"] strong').textContent,String(ready));assert.equal(document.querySelector('[data-count="blocked"] strong').textContent,String(blocked));
 assert.deepEqual(document.querySelectorAll('#project-list a.active').map(a=>new URL(a.href).searchParams.get('project')),project?[project]:[]);
 assert.equal($('title').textContent,'Task 보드');
 const taskRows=document.querySelectorAll('#board tr[data-task]');assert.equal(taskRows.length,ready+blocked);
}
await flush();check('',1,1);
// A view-less entry must keep its original view even after the saved preference changes.
assert.equal(location.pathname,'/tasks');assert.ok($('board'));
document.querySelector('[data-board-view="goals"]').click();await flush();assert.ok($('goal-board'));
await back(-1);assert.ok($('board'));assert.equal($('goal-board'),null);check('',1,1);
assert.equal(document.querySelector('[data-board-view="status"]').getAttribute('aria-pressed'),'true');
assert.equal(location.searchParams.get('view'),'status');
await back(1);assert.ok($('goal-board'));assert.equal($('board'),null);assert.equal(location.searchParams.get('view'),'goals');
await back(-1);boot(location.href);await flush();assert.ok($('board'));assert.equal($('goal-board'),null);check('',1,1);
console.log('PASS initial view-less entry → Goal view → back/forward and fresh controller restore actual status/Goal boards');
// Use the real filter change handler, then the delegated sidebar link handler.
$('project-filter').value='A';$('project-filter').onchange();await flush();check('A',1,0);
document.querySelectorAll('#project-list a')[1].click();await flush();check('B',0,1);
await move('/tasks');check('',1,1);
await back(-1);check('B',0,1);await back(1);check('',1,1);
// Old Goal queries do not constrain any board view or enter generated URLs.
storage.delete('boardView');boot('http://fixture.invalid/tasks?goal=B/g');await flush();check('',1,1);filterBar();
assert.deepEqual(boardRows(),['B/g/t','A/g/t']);
document.querySelector('#board tr[data-task]').click();await flush();assert.equal(location.searchParams.has('goal'),false);
$('close-detail').onclick();await flush();assert.equal(location.searchParams.has('goal'),false);
for(const view of ['goals','graph']) {
 await move('/tasks?goal=B/g&view='+view);await flush();filterBar();
 const selector=view==='goals'?'#goal-board tr[data-task]':'#board-graph .graph-node[data-task]';
 assert.deepEqual(new Set(document.querySelectorAll(selector).map(n=>n.dataset.task)),new Set(['A/g/t','B/g/t']));
}
await move('/tasks?goal=B/g&view=status&page=3');
$('project-filter').value='A';$('project-filter').onchange();await flush();check('A',1,0);
assert.equal(location.searchParams.has('goal'),false);assert.equal(location.searchParams.get('page'),'1');
await move('/done?goal=B/g');filterBar();
assert.deepEqual(new Set(document.querySelectorAll('#content tr[data-task]').map(n=>n.dataset.task)),new Set(['A/g/t','B/g/t']));
document.querySelector('#content tr[data-task]').click();await flush();assert.equal(location.searchParams.has('goal'),false);
await move('/projects');assert.equal($('filters').hidden,false);assert.equal($('page-tools').parent,$('toolbar-right'));
await move('/tasks?view=status');check('',1,1);filterBar();
console.log('PASS tasks/done filter parent, sibling and child order; projects toolbar tools; old goal query ignored across all views and absent from generated list/detail URLs');
// New read projection, not the earlier operational snapshot, owns durable row status.
rows[0].status='blocked';goals[0].stopped=true;await move('/tasks?project=A');check('A',0,1);
assert.equal($('group-blocked').hidden,false);assert.equal($('group-ready').hidden,true);
await move('/tasks?project=A&view=goals');assert.ok(document.querySelector('#goal-board [data-action="goal-start"]'));
rows[0].status='ready';goals[0].stopped=false;await move('/tasks?view=status');check('',1,1);
console.log('PASS all → A → B → all: filter, sidebar, title, counts and actual state-board rows; back/forward');
// Search and board view are URL-owned; reload and direct entry consume them.
await move('/tasks?project=B&q=Beta&view=status&page=3');
boot(location.href);await flush();check('B',0,1);assert.equal($('search').value,'Beta');assert.equal(run('state.page'),3);
document.querySelector('[data-board-view="goals"]').click();await flush();assert.equal(location.searchParams.get('view'),'goals');assert.equal(run('state.project'),'B');assert.equal($('search').value,'Beta');assert.ok($('goal-board'));
boot(location.href);await flush();assert.equal(run('state.boardView'),'goals');assert.ok($('goal-board'));
await move('/tasks?project=B&view=status');
const old={project:'A'};slow=old;const pending=move('/tasks?project=A');await flush();assert.equal(typeof old.release,'function');
await move('/tasks?project=B');check('B',0,1);old.release();await pending;check('B',0,1);
console.log('PASS URL refresh/direct entry restores query/view/page; slow A cannot overwrite B');
await move('/done?project=A&q=keep&view=goals&page=2');
const foreign=document.querySelectorAll('tr[data-task]').find(n=>n.dataset.task==='B/g/t');foreign.click();await flush();
assert.equal(run('state.selected'),'B/g/t');assert.equal(new URL(location).searchParams.get('project'),'A');assert.equal(new URL(location).searchParams.get('source'),'B');
assert.equal($('task-compose'),null);assert.equal(document.querySelector('#detail [data-action]'),null);
assert.match($('detail-heading').textContent,/Beta Task/);assert.match($('detail-heading').textContent,/Beta · 읽기 전용/);assert.ok(requests.includes('/api/task/g/t?project=B'));assert.ok(requests.some(p=>p.startsWith('/api/log/g/t?project=B&after=')));
await run("detailTab('goal')");await flush();assert.equal(document.querySelector('#detail [data-action]'),null);
const goalTask=document.querySelector('#detail-goal [data-task]');assert.equal(goalTask.dataset.task,'B/g/t');
// History and a fresh controller both retain the separate list and detail sources.
await back(-1);assert.equal($('detail').hidden,true);await back(1);assert.equal(run('state.selected'),'B/g/t');assert.equal(location.searchParams.get('page'),'2');
// Reload the detail URL, then close back to the independent done-list context.
boot(location.href);await flush();assert.equal(run('state.selected'),'B/g/t');assert.equal(run('state.doneView'),'goals');assert.equal(run('state.project'),'A');assert.equal($('search').value,'keep');
$('close-detail').onclick();assert.equal(location.pathname,'/done');assert.equal(location.searchParams.get('page'),'2');assert.equal(location.searchParams.get('q'),'keep');assert.equal(location.searchParams.get('project'),'A');
await run('view(++state.serial)');assert.equal($('detail').hidden,true);
console.log('PASS done list scope/query/view/page is independent of foreign detail source; direct detail reload/close; foreign Task/Goal writes absent');
// Default old links still read the startup source, not the external list scope.
await move('/task/g/t?project=B');assert.equal(run('state.selected'),'A/g/t');assert.ok($('task-compose'));assert.match($('detail-heading').textContent,/Alpha Task/);
await run("detailTab('goal')");await flush();assert.ok(document.querySelector('#detail [data-action="run-until"]'));
$('task-message').value='current message';
for(const action of ['retry','answer','tell','grant']) {
 await run(`sendAction('${action}',{dataset:{}})`);const write=writes.at(-1);
 assert.equal(write.url.pathname,'/task/'+action);assert.equal(write.url.searchParams.get('project'),'A');assert.equal(new URLSearchParams(write.options.body).get('task'),'g/t');
}
for(const action of ['goal-start','goal-stop']) {
 await run(`sendAction('${action}',{dataset:{goal:'g'}})`);const write=writes.at(-1);
 assert.equal(write.url.pathname,'/run/goal');assert.equal(write.url.searchParams.get('project'),'A');assert.equal(JSON.parse(write.options.body).goal,'g');
}
// Defense in depth: a stale/fabricated foreign task action never becomes a write.
await move('/task/g/t?source=B');const before=writes.length;
for(const action of ['retry','answer','tell','grant','goal-close'])await assert.rejects(run(`sendAction('${action}',{dataset:{}})`),/읽기 전용/);
assert.equal(writes.length,before);
// Global engine controls still belong to Alpha while Beta detail is open.
await run("sendAction('run-start',{dataset:{}})");assert.equal(writes.at(-1).url.searchParams.get('project'),'A');
$('raw').onclick();await flush();assert.equal($('detail-log').textContent,'raw B');
await move('/projects');assert.equal(document.querySelectorAll('.project-table a').length,2);assert.equal(document.querySelectorAll('[data-project]').length,2);
assert.ok(document.querySelector('.project-table a').href.includes('/tasks?project=A'));
document.querySelectorAll('[data-project]')[0].click();document.querySelector('[data-project-tab="overview"]').click();assert.match($('page-detail-body').textContent,/main/);document.querySelector('[data-project-tab="goals"]').click();
document.querySelectorAll('[data-project]')[1].click();assert.match($('page-detail-body').textContent,/Beta/);
const designLink=document.querySelector('[data-goal-open]');assert.equal(designLink.dataset.goalOpen,'B/g/t');designLink.click();await flush();
assert.equal(run('state.selected'),'B/g/t');assert.equal(run('state.detailTab'),'goal');assert.equal(document.querySelector('#detail [data-action]'),null);
assert.match($('engine-actions').getAttribute('aria-label'),/Alpha/);assert.match($('run-mode').textContent,/Alpha/);assert.match($('quota-card').title,/Alpha/);assert.match($('quota-list').textContent,/Alpha/);
console.log('PASS old detail links → startup project, current Goal controls and explicit-source writes retain engine IDs; foreign request guard; raw logs; project board/secondary links; operational labels');
// The chat shell emits the real design.js Goal link; A and B deliberately share g.
await move('/design');assert.equal(run('state.projectDetail'),'B');
document.querySelector('[data-design-goal="g"]').click();await flush();
assert.equal(location.pathname,'/projects');assert.equal(run('state.projectDetail'),'A');
assert.match($('page-detail-body').textContent,/Alpha Goal/);assert.doesNotMatch($('page-detail-body').textContent,/Beta Goal/);
const linkedGoal=$('project-goal-g');assert.ok($('page-detail-body').contains(linkedGoal));assert.equal(linkedGoal.scrollOptions?.block,'center');
console.log('PASS foreign secondary detail → design chat Goal link opens and scrolls the startup project Goal, not the same-id foreign Goal');
partial=true;await move('/done');assert.match($('toasts').textContent,/fixture registry offline/);await move('/tasks');assert.match($('toasts').textContent,/일부 프로젝트 조회 불가/);
partial=false;await move('/tasks');assert.equal($('toasts').textContent,'');
console.log('PASS partial registry/read results are visible on both board and done list, and cleared after a successful read');
assert.notEqual(V.taskKey(rows[0]),V.taskKey(rows[1]));assert.notEqual(V.goalKey(goals[0]),V.goalKey(goals[1]));
const visibleKeys=()=>document.querySelectorAll('#content [data-task]').map(n=>n.dataset.task);
await checkViews();await checkGraphState();await checkPolling();await checkHiddenRounds();
console.log(`Environment: ${process.version} ${process.platform}/${process.arch}; shipped console.js/views.js/graph.js/index.html; isolated API fixture, no operational DB/config/accounts or port; layout NOT tested`);

async function checkViews() {
 const labels=rows.map((t,i)=>[t.title,t.goal_title,goals[i].title]);
 for(const [i,t] of rows.entries()){t.title='Identical Task';t.goal_title='Identical Goal';goals[i].title='Identical Goal';}
 for(const [scope,q,expected] of [['','',['A/g/t','B/g/t']],['A','',['A/g/t']],['B','',['B/g/t']],['','Beta',['B/g/t']],['','absent',[]]]) {
  await move('/tasks?'+new URLSearchParams({project:scope,q,view:'status'}));
  for(const view of ['status','goals','graph']) {
   document.querySelector(`[data-board-view="${view}"]`).click();await flush();
   assert.deepEqual(visibleKeys().sort(),[...expected].sort(),`${view} scope=${scope} q=${q}`);
   assert.equal(location.searchParams.get('project'),scope);assert.equal(location.searchParams.get('q'),q);
   assert.equal($('project-filter').value,scope);assert.equal($('search').value,q);
   assert.equal(run('state.snapshot.engine.state'),'stopped');assert.equal(run('state.snapshot.project.name'),'Alpha');assert.equal(run('state.snapshot.counts.ready'),1);assert.match($('run-mode').textContent,/Alpha/);assert.match($('quota-card').title,/Alpha/);
   for(const status of ['ready','blocked'])assert.equal(document.querySelector(`[data-count="${status}"] strong`).textContent,String(expected.filter(k=>rows.find(t=>V.taskKey(t)===k).status===status).length));
   for(const key of expected)assert.equal($('content').textContent.includes(projects.find(p=>p.id===key.split('/')[0]).name),view!=='status','project names appear in group headings, not Task table cells');
  }
 }
 for(const [i,t] of rows.entries())[t.title,t.goal_title,goals[i].title]=labels[i];
 rows[1].goal_title='Unique Goalword';rows[1].project_name='OutsideName';
 for(const q of ['Goalword','OutsideName'])for(const view of ['status','goals','graph']) {
  await move('/tasks?'+new URLSearchParams({q,view}));assert.deepEqual(visibleKeys(),['B/g/t'],`${view} must use server Goal/project search semantics`);
 }
 rows[1].goal_title='Beta Goal';rows[1].project_name='Beta';
 rows.push({...rows[1],id:'finished',title:'Completed in open Goal',status:'done',seq:2});
 for(const view of ['goals','graph']) {
  await move('/tasks?project=B&view='+view);assert.ok(visibleKeys().includes('B/g/finished'),'done row in open Goal comes from read projection');
 }
 rows.pop();
 goals[1].status='closed';rows[1].status='done';await move('/tasks?project=B&view=goals');
 document.querySelector('[data-goal-group="@finished"]').click();await flush();document.querySelector('[data-goal-group="B/g"]').click();await flush();
 assert.deepEqual(visibleKeys(),['B/g/t']);rows[1].title='Fresh closed Goal Task';await run('refreshSignal()');assert.match($('content').textContent,/Fresh closed Goal Task/);
 goals[1].status='open';rows[1].status='blocked';rows[1].title='Beta Task';
 await move('/tasks?view=status&goal=B/g');
 for(const view of ['status','goals','graph']) {
  document.querySelector(`[data-board-view="${view}"]`).click();await flush();assert.deepEqual(visibleKeys().sort(),['A/g/t','B/g/t']);assert.equal(location.searchParams.has('goal'),false);
 }
 console.log('PASS project views: same A/B Goal+Task IDs, project/Goal origin, filters, Goal/project search, counts, done rows and scope across view switches');
}
async function checkGraphState() {
 await move('/tasks?view=graph');
 const scrolls=()=>document.querySelectorAll('[data-graph-scroll]');
 assert.deepEqual(scrolls().map(n=>n.dataset.graphScroll),['A/g','B/g']);
 scrolls()[0].scrollLeft=41;scrolls()[1].scrollLeft=87;
 const node=document.querySelector('[data-task="B/g/t"]');node.focus();
 const old=document.querySelector('#board-graph').firstChild;await run('refreshSignal()');assert.equal(document.querySelector('#board-graph').firstChild,old,'unchanged HTML retains DOM');
 rows[1].title='Changed foreign Task';await run('refreshSignal()');
 assert.deepEqual(scrolls().map(n=>n.scrollLeft),[41,87]);assert.equal(document.activeElement.dataset.task,'B/g/t');assert.equal(document.activeElement.closest('[data-graph-goal]').dataset.graphGoal,'B/g');assert.equal(document.activeElement.focusOptions.preventScroll,true);
 const markers=document.querySelectorAll('marker').map(n=>n.id);assert.equal(markers.length,8);assert.equal(new Set(markers).size,8);
 rows[1].title='Beta Task';
 console.log('PASS graph: project-unique markers, groups and focus keys; independent scroll and exact foreign focus retained after change; unchanged DOM retained');
}
async function checkHiddenRounds() {
 await move('/tasks?project=B&view=goals');
 const pending={project:'B'};slow=pending;const poll=tick();await flush();
 assert.equal(typeof pending.release,'function');
 rows[1].title='Latest foreign change';
 const signal=eventStream.handlers.changed({type:'changed'});await flush();
 document.hidden=true;dispatch('visibilitychange',{});assert.equal(timers.size,0);
 const hiddenCount=requests.length;pending.release();await Promise.all([poll,signal]);await flush();
 assert.equal(requests.length,hiddenCount,'queued SSE must not start snapshot, quota or foreign board reads while hidden');
 assert.ok(!$('content').textContent.includes('Latest foreign change'),'in-flight response predates the change');
 document.hidden=false;dispatch('visibilitychange',{});await flush();
 assert.equal(timers.size,1);assert.match($('content').textContent,/Latest foreign change/);
 rows[1].title='Beta Task';

 await move('/tasks?project=A&view=goals');
 const current={project:'A'};slow=current;
 const before=requests.filter(p=>p.startsWith('/api/project-board')).length;
 const reading=eventStream.handlers.changed({type:'changed'});await flush();
 assert.equal(typeof current.release,'function');rows[0].title='After explicit Goal write';
 const posts=writes.length, writing=run('writeAction(document.querySelector(\'[data-action="goal-stop"]\'))');await flush();
 assert.equal(writes.length,posts+1);assert.equal(writes.at(-1).url.pathname,'/run/goal');assert.equal(writes.at(-1).url.searchParams.get('project'),'A');
 assert.equal(run('state.refreshAgain'),true,'successful Goal write queued its required refresh');
 document.hidden=true;dispatch('visibilitychange',{});current.release();await Promise.all([reading,writing]);await flush();
 assert.equal(requests.filter(p=>p.startsWith('/api/project-board')).length,before+2,'explicit write keeps one trailing read even while hidden');
 assert.match($('content').textContent,/After explicit Goal write/);
 document.hidden=false;dispatch('visibilitychange',{});await flush();rows[0].title='Alpha Task';
 console.log('PASS queued rounds: hidden tab defers an already queued SSE read until visible; explicit Goal write still completes its trailing refresh while hidden');
}
async function checkPolling() {
 await move('/tasks?project=B&view=goals');eventStream.onopen();
 assert.equal(timers.size,1,'external reads continue with healthy current SSE');
 assert.equal([...timers.values()][0].ms,60000);
 rows[1].title='External minute update';await tick();assert.match($('content').textContent,/External minute update/);
 const old={project:'B'};slow=old;const before=requests.filter(p=>p.startsWith('/api/project-board')).length;
 const poll=tick();await flush();assert.equal(typeof old.release,'function');
 rows[1].title='Updated during read';
 const sse=eventStream.handlers.changed({type:'changed'});const engine=eventStream.handlers.engine({type:'engine'});await flush();
 assert.equal(requests.filter(p=>p.startsWith('/api/project-board')).length,before+1,'SSE overlaps only one external read');
 const shared=tick();await flush();assert.equal(requests.filter(p=>p.startsWith('/api/project-board')).length,before+1,'concurrent polls share the in-flight read');
 old.release();await Promise.all([poll,shared,sse,engine]);assert.equal(requests.filter(p=>p.startsWith('/api/project-board')).length,before+2,'SSE invalidations combine into one trailing read');assert.match($('content').textContent,/Updated during read/);
 document.hidden=true;dispatch('visibilitychange',{});assert.equal(timers.size,0);const hiddenCount=requests.length;
 rows[1].title='Changed while hidden';await tick();await eventStream.handlers.changed();assert.equal(requests.length,hiddenCount);
 document.hidden=false;dispatch('visibilitychange',{});await flush();assert.equal(timers.size,1);assert.match($('content').textContent,/Changed while hidden/);
 for(const path of ['/projects','/done?project=B']) {
  await move(path);assert.equal(timers.size,1);
  const before=requests.length;projects[1].name='Beta minute update';rows[1].title='External page update '+path;
  await tick();assert.ok(requests.length>before);assert.ok($('content').textContent.includes(path.startsWith('/done')?'External page update':'Beta minute update'));
  projects[1].name='Beta';
 }
 const removed=projects.pop();
 for(const path of ['/projects','/tasks','/done']){await move(path);assert.equal(timers.size,1,'whole-project scopes keep discovering registry changes even without a known external project');}
 projects.push(removed);
 for(const path of ['/tasks?project=A','/design','/design/1']){await move(path);assert.equal(timers.size,0,'no external polling on '+path);}
 eventStream.onerror();assert.equal(timers.size,1,'existing disconnected fallback');eventStream.onopen();assert.equal(timers.size,0);
 rows[1].title='Beta Task';
 console.log('PASS polling: 60s external board/projects/done refresh with healthy SSE; hidden tab stops all signal reads, visible tab reads immediately; overlapping polls share a read and changed/engine combine into one trailing read without losing newer data; other pages have no new polling; disconnected fallback retained');
}
if(process.argv[2]==='done-time')checkDoneTime();
if(process.argv[2]==='done-views')await checkDoneViews();
function checkDoneTime() {
 const morning=new Date();morning.setDate(morning.getDate()-1);morning.setHours(10,0,0,0);
 const evening=new Date(morning);evening.setHours(18);
 assert.match(V.doneTime(morning.toISOString()),/10:00$/);assert.match(V.doneTime(evening.toISOString()),/18:00$/);
 assert.notEqual(V.doneTime(morning.toISOString()),V.doneTime(evening.toISOString()));
 assert.equal(V.doneTime(new Date(2025,11,31,18).toISOString(),new Date(2026,0,1)),'2025/12/31 18:00');
 assert.equal(V.doneTime(new Date(2026,0,1,10).toISOString(),new Date(2026,0,1)),'01/01 10:00');
 for(const at of ['',null,undefined,'invalid','0001-01-01T00:00:00Z'])assert.equal(V.doneTime(at),'—');
 const base={...rows[0],status:'done',attempt:0,merged_commit:'',updated_at:'invalid'};
 const root=new Element();root.innerHTML=V.doneTable({rows:[base],page:1,total:1});
 assert.equal(root.querySelector('td[data-col="attempt"]').textContent,'0');
 assert.equal(root.querySelector('td[data-col="commit"]').textContent,'—');
 assert.equal(root.querySelector('td[data-col="completed"]').textContent,'—');
 assert.match(V.detailFacts(base),/attempt 0/);assert.match(V.detailFacts(base),/Commit —/);assert.match(V.detailFacts(base),/완료 —/);
 assert.match(V.detailFacts({...base,attempt:null}),/attempt —/);
 root.innerHTML=V.doneTable({rows:[{...base,attempt:null}],page:1,total:1});assert.equal(root.querySelector('td[data-col="attempt"]').textContent,'—');
 for(const at of [morning,evening]) {
  const task={...base,updated_at:at.toISOString()};root.innerHTML=V.doneTable({rows:[task],page:1,total:1});
  assert.equal(root.querySelector('td[data-col="completed"]').textContent,V.doneTime(task.updated_at));
  assert.ok(V.detailFacts(task).includes('완료 '+V.doneTime(task.updated_at)));
 }
 const full={...base,merged_commit:'0123456789abcdef',updated_at:evening.toISOString()};
 assert.match(V.detailFacts(full),/Commit 0123456789ab/);assert.match(V.detailFacts(full),/title="0123456789abcdef"/);assert.ok(V.detailFacts(full).includes(V.doneTime(full.updated_at)));
 console.log('PASS done-time: browser-local yesterday 10:00/18:00; Dec/Jan year boundary; invalid/empty/zero dates → —; empty Commit → —; attempt 0 retained, absent → —; done detail full commit title and completion');
}
async function checkDoneViews() {
 doneRows=projects.flatMap(p=>Array.from({length:60},(_,i)=>({...row(p),id:'t'+String(i).padStart(2,'0'),seq:i+1,goal:i<55?'g':'z',status:'done',title:p.name+' finished '+i,spec:'needle',merged_commit:'0123456789abcdef',updated_at:new Date(2026,0,1,0,i+(p.id==='B'?100:0)).toISOString()})));
 const keys=()=>document.querySelectorAll('.done-table tr[data-task]').map(t=>t.dataset.task);
 await move('/done');assert.equal(run('state.doneView'),'done');assert.equal($('page-tools').hidden,false);
 assert.equal(keys().length,50);assert.equal(keys()[0],'B/z/t59');assert.equal(document.querySelectorAll('.done-table tr.group').length,0);
 $('next').onclick();await flush();assert.equal(keys().length,50);assert.equal(location.searchParams.get('page'),'2');
 document.querySelector('[data-done-view="goals"]').click();await flush();assert.equal(location.searchParams.get('page'),'1');assert.equal(keys()[0],'A/g/t54');
 assert.equal(requests.at(-1).includes('sort=goal'),true);assert.match(document.querySelector('.done-table tr.group').textContent,/Alpha.*Goal/);
 $('next').onclick();await flush();assert.equal(keys().length,50);assert.match(document.querySelector('.done-table tr.group').textContent,/Alpha.*Goal/);
 document.querySelector('[data-done-view="done"]').click();await flush();assert.equal(location.searchParams.get('page'),'1');assert.equal(keys()[0],'B/z/t59');
 $('next').onclick();await flush();$('project-filter').value='A';$('project-filter').onchange();await flush();assert.equal(location.searchParams.get('page'),'1');assert.equal(keys().length,50);assert.ok(keys().every(k=>k.startsWith('A/')));
 $('next').onclick();await flush();assert.equal(keys().length,10);assert.match($('content').textContent,/51–60 \/ 60/);
 $('search').value='finished 59';$('search').oninput();await flush();assert.equal(location.searchParams.get('page'),'1');assert.deepEqual(keys(),['A/z/t59']);
 $('search').value='absent';$('search').oninput();await flush();assert.equal(keys().length,0);assert.match($('content').textContent,/0–0 \/ 0/);
 await move('/done?project=B&q=needle&view=goals&page=2');assert.equal(keys().length,10);
 const selected=document.querySelector('.done-table tr[data-task]').dataset.task;
 document.querySelector('.done-table tr[data-task]').click();await flush();
 const address=location.href;
 const facts=()=>{assert.match($('detail-heading').textContent,/Beta · 읽기 전용/);assert.match($('detail-facts').textContent,/done.*attempt 0.*Commit 0123456789ab.*완료/);};
 facts();$('expand').onclick();facts();assert.equal(document.querySelectorAll('.done-table td[data-col="completed"]').length,10);
 boot(address);await flush();facts();assert.equal(run('state.selected'),selected);assert.equal(run('state.doneView'),'goals');
 $('close-detail').onclick();assert.equal(location.pathname,'/done');assert.equal(location.searchParams.get('project'),'B');assert.equal(location.searchParams.get('q'),'needle');assert.equal(location.searchParams.get('view'),'goals');assert.equal(location.searchParams.get('page'),'2');assert.equal(keys().length,10);
 await move('/tasks?view=graph');await move('/done');assert.equal(run('state.doneView'),'done');assert.equal(document.querySelector('[data-done-view="done"]').getAttribute('aria-pressed'),'true');
 await move('/tasks?view=goals');document.querySelector('#counts a').click();await flush();assert.equal(run('state.doneView'),'done');assert.equal(keys()[0],'B/z/t59');
 doneRows=null;
 console.log('PASS done-views: actual controller project/search filters, default completion and Goal ordering, repeated group heading, 50/10 rows, all three page resets, empty results; detail selection/expand/direct URL reload/close preserve done/attempt/commit/time, source and list context; board preference independent');
}
// Reuse only the isolated DOM/API setup for the graph contract scenarios.
export {document,run,flush,dispatch,move,rows,goals,projects,requests,V};
