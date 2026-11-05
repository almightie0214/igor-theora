import assert from 'node:assert/strict';
import {boot,run,flush,move,dispatch,$,document,counts,rows,goals,projects,row,storage,snapshot,location,back,boardRows,filterBar,check,requests,apiOverrides,baseFor} from './console_dom_fixture.mjs';

await flush();check('',1,1);
assert.equal(location.pathname,'/tasks');assert.ok($('board'));
document.querySelector('[data-board-view="goals"]').click();await flush();assert.ok($('goal-board'));
await back(-1);assert.ok($('board'));assert.equal($('goal-board'),null);check('',1,1);
assert.equal(document.querySelector('[data-board-view="status"]').getAttribute('aria-pressed'),'true');
assert.equal(location.searchParams.get('view'),'status');
await back(1);assert.ok($('goal-board'));assert.equal($('board'),null);assert.equal(location.searchParams.get('view'),'goals');
await back(-1);
const memoryURL=location.href,memoryStorage=JSON.stringify([...storage]);
document.querySelector('#board [data-sort="goal"]').click();document.querySelector('#board [data-column-filter]').click();
document.querySelector('.column-menu [data-column-value="A/g"]').click();
assert.equal(boardRows().length,1);assert.equal(location.href,memoryURL);assert.equal(JSON.stringify([...storage]),memoryStorage);
boot(location.href);await flush();assert.ok($('board'));assert.equal($('goal-board'),null);check('',1,1);
assert.equal(document.querySelector('#board th[data-col="goal"]').getAttribute('aria-sort'),'ascending');assert.equal(document.querySelector('#board [data-column-filter]').getAttribute('aria-pressed'),'false');
console.log('PASS initial view-less entry → Goal view → back/forward and fresh controller restore actual status/Goal boards');
$('project-filter').value='A';$('project-filter').onchange();await flush();check('A',1,0);
document.querySelectorAll('#project-list a')[1].click();await flush();check('B',0,1);
await move('/tasks');check('',1,1);
await back(-1);check('B',0,1);await back(1);check('',1,1);
storage.delete('boardView');boot('http://fixture.invalid/tasks?goal=B/g');await flush();check('',1,1);filterBar();
assert.deepEqual(boardRows(),['B/g/t','A/g/t']);
document.querySelector('#board tr[data-task]').click();await flush();assert.equal(location.searchParams.has('goal'),false);
$('close-detail').onclick();await flush();assert.equal(location.searchParams.has('goal'),false);
for(const view of ['status','goals']) {
 await move('/tasks?view='+view);
 const table=view==='status'?'#board':'#goal-board', [first,other]=document.querySelectorAll(table+' tr[data-task]');
 first.click();await flush();assert.equal(run('state.selected'),first.dataset.task);assert.equal($('detail').hidden,false);
 first.click();await flush();assert.equal(run('state.selected'),'');assert.equal($('detail').hidden,true);
 assert.equal(first.classList.contains('selected'),false);assert.equal(location.pathname,'/tasks');
 dispatch('keydown',{target:first,key:'Enter'});await flush();assert.equal(run('state.selected'),first.dataset.task);assert.equal($('detail').hidden,false);
 dispatch('keydown',{target:first,key:'Enter'});await flush();assert.equal(run('state.selected'),'');assert.equal($('detail').hidden,true);
 assert.equal(first.classList.contains('selected'),false);assert.equal(location.pathname,'/tasks');
 first.click();await flush();other.click();await flush();assert.equal(run('state.selected'),other.dataset.task);assert.equal($('detail').hidden,false);
 assert.equal(first.classList.contains('selected'),false);assert.equal(other.classList.contains('selected'),true);
}
console.log('PASS status/Goal board row re-click and repeated Enter close detail, clear selected rows and return to the list; another row switches the open detail');
for(const view of ['goals','graph']) {
 await move('/tasks?goal=B/g&view='+view);await flush();filterBar();
 const selector=view==='goals'?'#goal-board tr[data-task]':'#board-graph .graph-node[data-task]';
 assert.deepEqual(new Set(document.querySelectorAll(selector).map(n=>n.dataset.task)),new Set(['A/g/t','B/g/t']));
}
await move('/tasks?goal=B/g&view=status&page=3');
$('project-filter').value='A';$('project-filter').onchange();await flush();check('A',1,0);
assert.equal(location.searchParams.has('goal'),false);assert.equal(location.searchParams.get('page'),'1');
await move('/done?goal=B/g&view=tasks');filterBar();
assert.deepEqual(new Set(document.querySelectorAll('#content tr[data-task]').map(n=>n.dataset.task)),new Set(['A/g/t','B/g/t']));
document.querySelector('#content tr[data-task]').click();await flush();assert.equal(location.searchParams.has('goal'),false);
await move('/projects');assert.equal($('filters').hidden,false);assert.equal($('page-create').parent,$('toolbar-left'));
await move('/tasks?view=status');check('',1,1);filterBar();
console.log('PASS tasks/done filter parent, sibling and child order; projects toolbar tools; old goal query ignored across all views and absent from generated list/detail URLs');
{
 const saved=rows.map(t=>({seq:t.seq,title:t.title,status:t.status}));
 rows[0].seq=1;rows[0].title='Zeta Task';rows[0].status='ready';
 rows[1].seq=5;rows[1].title='Alpha Task';rows[1].status='ready';
 run("state.tableOrders.board={sort:'',dir:'',filters:{goal:new Map()}}");await move('/tasks?view=status');
 const sort=name=>document.querySelector('#board [data-sort="'+name+'"]');
 const mark=name=>document.querySelector('#board th[data-col="'+name+'"]').getAttribute('aria-sort');
 assert.deepEqual(boardRows(),['A/g/t','B/g/t'],'the default board order is the Goal order');
 assert.equal(mark('goal'),'ascending','the default state marks the Goal column');assert.equal(mark('task'),'none');
 sort('task').click();
 assert.equal(mark('task'),'ascending');assert.equal(mark('goal'),'none');assert.deepEqual(boardRows(),['A/g/t','B/g/t'],'the first Task press sorts by seq, not title');
 sort('task').click();
 assert.equal(mark('task'),'descending');assert.deepEqual(boardRows(),['B/g/t','A/g/t']);
 sort('task').click();
 assert.equal(mark('task'),'none','the third press returns the Task column to its default state');
 assert.equal(mark('goal'),'ascending','the default state marks the Goal column again');
 assert.deepEqual(boardRows(),['A/g/t','B/g/t'],'the third press shows the Goal order');
 for(const [press,direction,expected] of [[1,'ascending',['A/g/t','B/g/t']],[2,'descending',['B/g/t','A/g/t']],[3,'ascending',['A/g/t','B/g/t']],[4,'ascending',['A/g/t','B/g/t']],[5,'descending',['B/g/t','A/g/t']]]) {
  sort('goal').click();
  assert.equal(mark('goal'),direction,'Goal press '+press);assert.equal(mark('task'),'none','Goal press '+press+' Task mark');
  assert.deepEqual(boardRows(),expected,'Goal press '+press+' row order');
 }
 rows.forEach((t,i)=>Object.assign(t,saved[i]));
 run("state.tableOrders.board={sort:'',dir:'',filters:{goal:new Map()}}");await move('/tasks?view=status');
}
console.log('PASS board head: Task seq sorts ascending → descending → default Goal order; Goal header cycles independently from its default ascending mark');
rows[0].status='blocked';goals[0].stopped=true;await move('/tasks?project=A');check('A',0,1);
assert.equal($('group-blocked').hidden,false);assert.equal($('group-pending').hidden,true);
await move('/tasks?project=A&view=goals');assert.equal(document.querySelector('#goal-board [data-action="goal-start"]'),null);
rows[0].status='ready';goals[0].stopped=false;await move('/tasks?view=status');check('',1,1);
console.log('PASS all → A → B → all: filter, sidebar, title, counts and actual state-board rows; back/forward');
{
 const saved=structuredClone(rows),searches=()=>requests.filter(path=>path.startsWith('/api/project-search'));
 rows[0].seq=731;rows[0].spec='Server-only needle';rows[1].seq=732;rows[1].spec='unrelated body';
 await move('/tasks?view=status');const before=searches().length;assert.equal(before,0,'initial and unsearched navigation queried Task bodies');
 $('search').value='';$('search').oninput();await flush();
 assert.equal(searches().length,before,'empty input queried Task bodies');
 // The shipped controller must use server keys even when local bodies are absent or stale.
 run('for(const view of sourceViews.values())for(const name of ["tasks","graph_tasks"])for(const t of view[name]||[])t.spec=view.project?.id==="A"?"":"Server-only needle";');
 for(const query of ['server-ONLY needle','T-731']) {
  $('search').value=query;$('search').oninput();await flush();
  assert.equal(new URL(searches().at(-1),'http://fixture.invalid').searchParams.get('q'),query);
  for(const view of ['status','goals','graph']) {
   document.querySelector('[data-board-view="'+view+'"]').click();await flush();
   const selector=view==='status'?'#board tr[data-task]':view==='goals'?'#goal-board tr[data-task]':'#board-graph .graph-node[data-task]';
   assert.deepEqual(document.querySelectorAll(selector).map(n=>n.dataset.task),['A/g/t'],query+' in '+view);
   if(view==='graph')continue;
   const column=view==='status'?'goal':'status';
   document.querySelector('[data-column-filter="'+column+'"]').click();
   const option=document.querySelector('.column-menu [data-column-value="'+(view==='status'?'A/g':'pending')+'"]');
   assert.ok(option,'server-only result disappeared from column options');assert.equal(option.querySelector('small').textContent,'1');
   option.click();await flush();assert.equal(document.querySelectorAll(selector).length,1,'column refilter lost a server match');
   document.querySelector('.column-menu [data-column-clear]').click();
   dispatch('keydown',{target:document.querySelector('.column-menu [role="listbox"]'),key:'Escape'});
  }
 }
 $('search').value='';$('search').oninput();await flush();
 rows.splice(0,rows.length,...saved);await move('/tasks?view=status');check('',1,1);
 console.log('PASS empty search does not read bodies; server-only spec and Task-number keys survive all three views and column options/refilter, ignoring stale local spec');
}
{
 const heads=projects.map(p=>({project:p.id,project_name:p.name,id:'remote-finished',seq:p.id==='A'?81:82,title:p.name+' response-only Goal',status:'done',done:3,total:3}));
 const matches=heads.map(g=>({...row(projects.find(p=>p.id===g.project)),goal:g.id,goal_seq:g.seq,goal_title:g.title,status:'done'}));
 const {summary,tasks,...baseHead}=goals[0];
 apiOverrides.set('/api/project-search',{q:'remote-heads',goals:[...heads,{...baseHead,title:'Stale response Goal',seq:999}],matches:[...matches,{...rows[0]}],projects,partial:false,registry_error:''});
 await move('/tasks?view=goals&q=remote-heads');
 assert.equal(run('[...sourceViews.values()].some(v=>v.goals.some(g=>g.id==="remote-finished"))'),false,'the searched finished heads must be absent from every base');
 const finished=document.querySelector('[data-goal-group="@finished"]');assert.ok(finished);finished.click();await flush();
 for(const g of heads) {
  const head=document.querySelector('[data-goal-group="'+g.project+'/'+g.id+'"]');assert.ok(head,'response-only finished Goal must be rendered');
  assert.equal(head.querySelector('.mono').textContent,(g.project==='A'?'AL-':'BE-')+g.seq);
  const group=head.closest('tr');assert.equal(group.querySelector('[data-goal-read]').textContent,g.title);
  assert.equal(group.querySelector('[data-col="status"]').textContent,'완료');assert.equal(group.querySelector('.count').textContent,'전체 3 / 완료 3');
  head.click();await flush();assert.ok(document.querySelector('#goal-board tr[data-task="'+g.project+'/'+g.id+'/t"]'));
 }
 const base=document.querySelector('[data-goal-group="A/g"]').closest('tr');
 assert.equal(base.querySelector('[data-goal-read]').textContent,goals[0].title,'base head must win over a stale search head');
 assert.equal(base.querySelector('[data-goal-group] .mono').textContent,'AL-1');
 assert.equal(document.querySelectorAll('[data-goal-group="A/g"]').length,1,'merging heads must not duplicate a Goal');
 apiOverrides.delete('/api/project-search');await move('/tasks?view=status');
 console.log('PASS response-only finished search heads render per-source number/title/status/progress and Tasks without a base head; duplicate base head wins');
}
{
 const saved=structuredClone(rows),headCount=goals.length;
 const predecessor={...rows[0],goal:'closed-predecessor',goal_seq:91,goal_title:'Closed predecessor',id:'left',status:'blocked',closed:true,blocked_reason:'closed: fixture'};
 rows.push(predecessor);
 rows[0].before=['closed-predecessor/left'];
 goals.push({...goals[0],id:predecessor.goal,seq:91,title:predecessor.goal_title,status:'closed',closed:true,done:0,total:1,tasks:[predecessor]});
 const base=baseFor('A').snapshot;
 assert.ok(base.graph_tasks.some(t=>t.goal===predecessor.goal),'the closed predecessor must be present for graph context');
 assert.ok(!base.goals.some(g=>g.id===predecessor.goal),'base must not contain the closed Goal head');
 const before=requests.length;
 boot('http://fixture.invalid/tasks?view=status');await flush();
 check('',1,1);
 assert.deepEqual(boardRows(),['B/g/t','A/g/t'],'a closed predecessor must not become a blocked board card');
 assert.equal($('group-blocked').querySelector('.count').textContent,'1');
 assert.ok(run('boardData().graph_sources.find(s=>s.project==="A").graph_tasks.some(t=>t.goal==="closed-predecessor")'),'excluding a board card must retain its graph context');
 assert.ok(!requests.slice(before).some(path=>path.startsWith('/api/project-board')),'status boot must not need finished heads');
 // Search also counts done Tasks in a closed Goal, but not its remaining blocked Tasks.
 const completed={...predecessor,id:'merged',status:'done',seq:92};rows.push(completed);
 goals.at(-1).done=1;goals.at(-1).total=2;goals.at(-1).tasks.push(completed);
 $('search').value='Closed predecessor';$('search').oninput();await flush();
 assert.deepEqual(boardRows(),[]);
 assert.equal(document.querySelector('[data-count="blocked"] strong').textContent,'0');
 assert.equal($('done-count').textContent,'1');
 rows.splice(0,rows.length,...saved);goals.splice(headCount);
 console.log('PASS status boot excludes a closed graph predecessor without finished heads; search excludes its blocked Task from counts but retains done Tasks');
}
