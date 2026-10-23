import assert from 'node:assert/strict';
import {boot,flush,move,$,document,rows,goals,projects,row,storage,setExecutionControls,push} from './console_dom_fixture.mjs';

const one=selector=>document.querySelector(selector), all=selector=>document.querySelectorAll(selector);
const band=id=>one(`[data-project-group="${id}"]`), toggle=()=>one('[data-board-project-groups]');
function section(id) {
 const result=[];
 for(let tr=band(id).closest('tr').nextElementSibling;tr&&!tr.querySelector('[data-project-group]');tr=tr.nextElementSibling)result.push(tr);
 return result;
}
const sectionTasks=id=>section(id).filter(tr=>tr.dataset.task).map(tr=>tr.dataset.task);
const sectionGoals=id=>section(id).flatMap(tr=>tr.querySelectorAll('[data-goal-group]').map(button=>button.dataset.goalGroup));
async function search(text) {$('search').value=text;$('search').oninput();await flush();}
function task(project,id,seq,status,goal='g') {
 return {...row(project),id,seq,status,goal,goal_seq:goal==='g'?1:2,goal_title:project.name+' '+goal,
  title:project.name+' '+id,questions:[],execution:{selected:status==='running',active:status==='running',stopping:false},
  execution_control:{contract:1,generation:10,available:true}};
}
rows.splice(0,rows.length,...projects.flatMap(p=>[
 task(p,'active',1,'running'),task(p,'wait',2,'ready'),...(p.id==='A'?[task(p,'later',3,'pending'),task(p,'paused',5,'paused')]:[]),task(p,'complete',4,'done','ended')
]));
goals.splice(0,goals.length,...projects.flatMap(p=>['g','ended'].map((id,i)=>({
 project:p.id,project_name:p.name,id,seq:i+1,title:p.name+' '+id,status:i?'done':'open',
 done:i?1:0,total:rows.filter(t=>t.project===p.id&&t.goal===id).length,
 tasks:rows.filter(t=>t.project===p.id&&t.goal===id)
}))));
setExecutionControls(Object.fromEntries(projects.map(p=>[p.id,{contract:1,generation:10,available:true,auto_start:false}])));
storage.delete('boardProjectGroups');storage.delete('boardProjectFolds');
boot('http://fixture.invalid/tasks?view=status');await flush();
assert.ok(toggle()?.checkVisibility(),'all-project status board has no grouping toggle');
assert.equal(toggle().getAttribute('aria-pressed'),'false');assert.equal(band('A'),null);assert.equal(band('B'),null);
assert.equal(toggle().getAttribute('aria-label'),'프로젝트로 묶기');
toggle().click();await flush();
assert.equal(toggle().getAttribute('aria-pressed'),'true');assert.equal(storage.get('boardProjectGroups'),'on');
assert.deepEqual(all('[data-project-group]').map(button=>button.dataset.projectGroup),['A','B']);
for(const p of projects) {
 assert.ok(band(p.id).textContent.includes(p.name));assert.ok(band(p.id).textContent.includes(p.prefix));
 const keys=sectionTasks(p.id), expected=rows.filter(t=>t.project===p.id&&t.status!=='done').map(t=>p.id+'/'+t.goal+'/'+t.id);
 assert.deepEqual(new Set(keys),new Set(expected));assert.equal(band(p.id).querySelector('.count').textContent,String(expected.length));
 assert.deepEqual(section(p.id).filter(tr=>tr.querySelector('[data-group]')&&!tr.hidden).map(tr=>tr.id),['group-'+p.id+'-running','group-'+p.id+'-pending']);
}
assert.deepEqual(all('[data-running-chip]').map(b=>b.dataset.runningChip),['running','paused'],'grouping must not create per-project chip choices');
one('[data-running-chip="paused"]').click();await flush();
assert.equal(one('[data-running-chip="paused"]').getAttribute('aria-pressed'),'true');
assert.ok(one('[data-task="A/g/paused"]'));assert.equal(one('[data-task="A/g/active"]'),null);assert.equal(one('[data-task="B/g/active"]'),null);
toggle().click();await flush();
assert.equal(one('[data-running-chip="paused"]').getAttribute('aria-pressed'),'true','ungrouping reset the global running filter');
assert.equal(one('[data-task="B/g/active"]'),null);
toggle().click();await flush();one('[data-running-chip="paused"]').click();await flush();
assert.ok(one('[data-task="A/g/active"]'));assert.ok(one('[data-task="B/g/active"]'));
one('[data-column-filter="goal"]').click();await flush();
one('[data-column-value="A/g"]').click();await flush();
assert.equal(band('B'),null,'Goal column filtering left an empty project band');
assert.equal(band('A').querySelector('.count').textContent,'4');
one('[data-column-clear]').click();await flush();one('[data-column-filter="goal"]').click();await flush();
const betaTasks=sectionTasks('B');band('A').focus();band('A').click();await flush();
assert.equal(band('A').getAttribute('aria-expanded'),'false');assert.equal(document.activeElement,band('A'));
assert.deepEqual(sectionTasks('A'),[]);assert.equal(one('#group-A-running'),null);assert.equal(one('#group-A-pending'),null);
assert.deepEqual(sectionTasks('B'),betaTasks);assert.deepEqual(JSON.parse(storage.get('boardProjectFolds')),['A']);
boot('http://fixture.invalid/tasks?view=status');await flush();
assert.equal(toggle().getAttribute('aria-pressed'),'true');assert.equal(band('A').getAttribute('aria-expanded'),'false');
assert.deepEqual(sectionTasks('A'),[]);assert.deepEqual(sectionTasks('B'),betaTasks);
console.log('PASS project grouping: default off, project-order bands/counts, scoped status rows, fold focus and fresh-controller storage');

// A project fold belongs to the source, not to the status/Goal view that set it.
one('[data-board-view="goals"]').click();await flush();
assert.equal(toggle().getAttribute('aria-pressed'),'true');assert.equal(band('A').getAttribute('aria-expanded'),'false');
assert.deepEqual(sectionGoals('A'),[]);assert.deepEqual(sectionGoals('B'),['B/g','@finished/B']);
band('A').focus();band('A').click();await flush();assert.equal(document.activeElement,band('A'));
for(const p of projects) {
 assert.equal(band(p.id).querySelector('.count').textContent,'1');
 assert.deepEqual(sectionGoals(p.id),[p.id+'/g','@finished/'+p.id]);
 assert.ok(sectionTasks(p.id).every(key=>key.startsWith(p.id+'/')));
}
one('[data-goal-group="@finished/A"]').click();await flush();
assert.deepEqual(sectionGoals('A'),['A/g','@finished/A','A/ended']);
assert.deepEqual(sectionGoals('B'),['B/g','@finished/B'],'expanding Alpha finished Goals expanded Beta too');
assert.equal(one('[data-goal-group="A/ended"]').getAttribute('aria-expanded'),'false');
one('[data-goal-group="A/ended"]').click();await flush();
assert.ok(sectionTasks('A').includes('A/ended/complete'));assert.ok(sectionTasks('B').every(key=>key.startsWith('B/')));
for(const view of ['goals','status']) {
 await move('/tasks?view='+view);await search('Alpha');
 assert.ok(band('A')?.checkVisibility());assert.ok(!band('B')||!band('B').checkVisibility(),'search left an empty Beta band');
 await search('');assert.ok(band('B')?.checkVisibility());
}
$('project-filter').value='A';$('project-filter').onchange();await flush();
assert.ok(!toggle()||!toggle().checkVisibility());assert.equal(all('[data-project-group]').length,0);assert.ok(one('#group-pending'));
$('project-filter').value='';$('project-filter').onchange();await flush();
assert.equal(toggle().getAttribute('aria-pressed'),'true');assert.ok(band('A'));assert.ok(band('B'));
await move('/tasks?view=graph');assert.ok(!toggle()||!toggle().checkVisibility());assert.equal(all('[data-project-group]').length,0);
assert.ok(one('#board-graph'),'grouping replaced the graph view');
await move('/tasks?view=status');assert.equal(toggle().getAttribute('aria-pressed'),'true');
console.log('PASS project grouping: shared Goal folds, source-local finished Goal sections, search omission, single-project and graph omission');

for(const value of ['{','{}']) {
 storage.set('boardProjectFolds',value);boot('http://fixture.invalid/tasks?view=status');await flush();
 for(const p of projects){assert.equal(band(p.id).getAttribute('aria-expanded'),'true');assert.ok(sectionTasks(p.id).length);}
}
for(const value of ['unknown','off']) {
 storage.set('boardProjectGroups',value);boot('http://fixture.invalid/tasks?view=status');await flush();
 assert.equal(toggle().getAttribute('aria-pressed'),'false');assert.equal(all('[data-project-group]').length,0);
}
toggle().click();await flush();
console.log('PASS project grouping: malformed/non-array folds unfold all sources; unknown/off grouping storage gives a flat board');

const originalFetch=globalThis.fetch, posts=[];let release;
try {
 globalThis.fetch=async(path,options)=>{
  const body=JSON.parse(options.body), source=new URL(path,'http://fixture.invalid').searchParams.get('project');
  posts.push({source,body});
  if(posts.length===1)await new Promise(resolve=>release=resolve);
  const generation=body.expected_generation+1;
  return {ok:true,status:200,json:async()=>({project:source,accepted:true,generation,control:{contract:1,generation}})};
 };
 const alphaStart=one('[data-group-action="A|pending"]');assert.ok(alphaStart);assert.equal(alphaStart.textContent,'시작');
 alphaStart.focus();alphaStart.click();await flush();
 const confirm=$('confirm-dialog');assert.ok(confirm);assert.match(confirm.textContent,/시작할 Task 2개/);
 assert.match(confirm.textContent,/Alpha/);assert.doesNotMatch(confirm.textContent,/Beta/);
 assert.match(confirm.textContent,/T-2/);assert.match(confirm.textContent,/T-3/);assert.doesNotMatch(confirm.textContent,/T-1|T-4/);
 confirm.querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.equal(posts.length,1,'group requests were not serialized');assert.equal(posts[0].source,'A');
 assert.equal(one('[data-group-action="A|pending"]').getAttribute('aria-busy'),'true');
 const betaStart=one('[data-group-action="B|pending"]');
 assert.ok(!betaStart.hasAttribute('disabled'));assert.notEqual(betaStart.getAttribute('aria-busy'),'true');
 await push();assert.notEqual(one('[data-group-action="B|pending"]').getAttribute('aria-busy'),'true','SSE spread the Alpha lock to Beta');
 assert.ok(release,'the first Alpha request never reached the execution boundary');release();await flush();
 assert.deepEqual(posts.map(({source,body})=>[source,body.project,body.scope,body.action,body.target]),[
  ['A','A','task','start','g/wait'],['A','A','task','start','g/later']
 ]);
 assert.match($('board-result').textContent,/시작 2개 중 접수 2/);
 assert.notEqual(one('[data-group-action="B|pending"]').getAttribute('aria-busy'),'true');
} finally {globalThis.fetch=originalFetch;}
console.log('PASS project grouping: Alpha pending confirmation and serialized task-only writes exclude Beta; Beta remains available during Alpha requests');
