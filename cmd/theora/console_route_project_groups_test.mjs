import assert from 'node:assert/strict';
import {boot,flush,move,$,document,rows,goals,projects,row,storage,setExecutionControls,push,run,requests} from './console_dom_fixture.mjs';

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
  execution_control:{generation:10,available:true}};
}
rows.splice(0,rows.length,...projects.flatMap(p=>[
 task(p,'active',1,'running'),task(p,'wait',2,'ready'),...(p.id==='A'?[task(p,'later',3,'pending'),task(p,'paused',5,'paused')]:[]),task(p,'complete',4,'done','ended')
]));
goals.splice(0,goals.length,...projects.flatMap(p=>['g','ended'].map((id,i)=>({
 project:p.id,project_name:p.name,id,seq:i+1,title:p.name+' '+id,status:i?'done':'open',
 done:i?1:0,total:rows.filter(t=>t.project===p.id&&t.goal===id).length,
 tasks:rows.filter(t=>t.project===p.id&&t.goal===id)
}))));
setExecutionControls(Object.fromEntries(projects.map(p=>[p.id,{generation:10,available:true,auto_start:false}])));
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
  return {ok:true,status:200,json:async()=>({project:source,accepted:true,generation,control:{available:true,generation}})};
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

{
 const savedRows=structuredClone(rows),savedGoals=structuredClone(goals);
 goals.splice(0,goals.length,...projects.flatMap(p=>[
  {id:'g10',seq:10,status:'open'},{id:'g2',seq:2,status:'open'},
  {id:'end10',seq:10,status:'done'},{id:'end2',seq:2,status:'closed'}
 ].map(g=>({...g,project:p.id,project_name:p.name,title:p.name+' '+g.id,total:2,done:g.status==='open'?0:2}))));
 rows.splice(0,rows.length,...goals.flatMap(g=>[10,2].map(seq=>({...task(projects.find(p=>p.id===g.project),'child-'+seq,seq,g.status==='open'?'ready':'done',g.id),goal_seq:g.seq,goal_title:g.title}))));
 for(const g of goals)g.tasks=rows.filter(t=>t.project===g.project&&t.goal===g.id);
 storage.set('boardProjectGroups','on');storage.delete('boardProjectFolds');
 boot('http://fixture.invalid/tasks?view=goals');await flush();
 const order=()=>all('#goal-board [data-goal-group]').map(b=>b.dataset.goalGroup);
 const head=key=>one(`[data-goal-group="${key}"]`);
 const idHead=()=>one('#goal-board [data-sort="id"]');
 for(const p of projects)assert.deepEqual(sectionGoals(p.id),[p.id+'/g10',p.id+'/g2','@finished/'+p.id]);
 for(const p of projects)head('@finished/'+p.id).click();await flush();
 idHead().click();await flush();
 assert.deepEqual(all('[data-project-group]').map(b=>b.dataset.projectGroup),['A','B']);
 for(const p of projects)assert.deepEqual(sectionGoals(p.id),[p.id+'/g2',p.id+'/g10','@finished/'+p.id,p.id+'/end2',p.id+'/end10']);
 head('A/g2').focus();head('A/g2').click();await flush();
 head('A/end10').click();head('B/end2').click();await flush();
 assert.equal(head('B/g2').getAttribute('aria-expanded'),'true');assert.equal(head('B/end10').getAttribute('aria-expanded'),'false');
 assert.ok(sectionTasks('A').includes('A/end10/child-2'));assert.ok(sectionTasks('B').includes('B/end2/child-2'));
 idHead().click();await flush();
 for(const p of projects) {
  assert.deepEqual(sectionGoals(p.id),[p.id+'/g10',p.id+'/g2','@finished/'+p.id,p.id+'/end10',p.id+'/end2']);
  for(const g of ['g10',p.id==='A'?'end10':'end2'])assert.deepEqual(sectionTasks(p.id).filter(key=>key.startsWith(p.id+'/'+g+'/')).map(key=>key.split('/').at(-1)),['child-2','child-10']);
 }
 assert.equal(head('A/g2').getAttribute('aria-expanded'),'false');assert.equal(head('B/g2').getAttribute('aria-expanded'),'true');
 assert.deepEqual(all('[data-project-group]').map(b=>b.dataset.projectGroup),['A','B'],'descending Goal sort moved project bands');
 band('A').focus();band('A').click();await flush();assert.deepEqual(sectionGoals('A'),[]);assert.equal(document.activeElement,band('A'));
 band('A').click();await flush();assert.equal(head('A/g2').getAttribute('aria-expanded'),'false');
 toggle().click();await flush();
 assert.deepEqual(order(),['B/g10','B/g2','A/g10','A/g2','@finished']);
 head('@finished').click();await flush();
 assert.deepEqual(order(),['B/g10','B/g2','A/g10','A/g2','@finished','B/end10','B/end2','A/end10','A/end2']);
 assert.equal(head('A/g2').getAttribute('aria-expanded'),'false');assert.equal(head('B/g2').getAttribute('aria-expanded'),'true');
 idHead().click();await flush();
 assert.deepEqual(order(),['A/g10','A/g2','B/g10','B/g2','@finished','A/end10','A/end2','B/end10','B/end2']);
 idHead().click();await flush();
 assert.deepEqual(order(),['A/g2','A/g10','B/g2','B/g10','@finished','A/end2','A/end10','B/end2','B/end10']);
 const executionFetch=globalThis.fetch,goalPosts=[];
 globalThis.fetch=async(path,options)=>{const body=JSON.parse(options.body);goalPosts.push({path,body});return {ok:true,status:200,json:async()=>({project:'B',accepted:true,generation:body.expected_generation+1,control:{available:true,generation:body.expected_generation+1}})};};
 const beta=head('B/g2').closest('tr');
 beta.querySelector('[data-action="bulk-execution"]').click();await flush();
 one('#confirm-dialog [data-action="confirm-ok"]')?.click();await flush();
 assert.equal(goalPosts.length,1);assert.equal(goalPosts[0].path,'/execution?project=B');
 assert.equal(goalPosts[0].body.project,'B');assert.equal(goalPosts[0].body.scope,'goal');assert.equal(goalPosts[0].body.target,'g2');assert.equal(goalPosts[0].body.action,'start');
 globalThis.fetch=executionFetch;idHead().click();await flush();
 // Snapshot-only boards load ended children on expansion instead of using browse rows.
 run(`state.snapshot={...boardData()};state.browse=null;state.goalTasks.clear();
  const endedFetch=fetch;fetch=async(path,options)=>{if(new URL(path,location).pathname==='/api/goal/end10')throw new Error('ended read failed');return endedFetch(path,options);};`);
 head('A/end10').click();await flush();head('A/end10').click();
 assert.match(head('A/end10').closest('tr').nextElementSibling.textContent,/불러오는 중/);await flush();
 const failed=head('A/end10').closest('tr').nextElementSibling;
 assert.match(failed.textContent,/불러오지 못함/);assert.equal(failed.querySelector('td').getAttribute('colspan'),'4');
 head('A/end2').click();await flush();
 assert.deepEqual(all('#goal-board tr[data-task]').filter(tr=>tr.dataset.task.startsWith('A/end2/')).map(tr=>tr.dataset.task),['A/end2/child-2','A/end2/child-10']);
 assert.ok(requests.includes('/api/goal/end2?project=A'),'ended expansion did not read the requested source/Goal');
 assert.match(head('A/end10').closest('tr').nextElementSibling.textContent,/불러오지 못함/,'another Goal read removed the failed Goal row');
 assert.ok(all('#goal-board tr[data-task]').every(tr=>!tr.dataset.task.startsWith('A/end10/')));
 run('fetch=endedFetch;');rows.splice(0,rows.length,...savedRows);goals.splice(0,goals.length,...savedGoals);
 console.log('PASS Goal ID boundaries: project bands fixed, per-project and flat prefix/numeric direction, ended bands and folds source-local, children ascending, response restoration, sorted Beta Goal execution source, ended read failure isolated from another Goal');
}
