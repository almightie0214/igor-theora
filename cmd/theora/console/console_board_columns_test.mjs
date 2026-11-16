// Not a layout check.
import assert from 'node:assert/strict';
import {document,run,flush,move,rows,goals,V,executionControls,dispatch,push,storage,back,boot,mediaChange,projects} from './console_dom_fixture.mjs';
const $=s=>document.querySelector(s), all=s=>document.querySelectorAll(s);
const base={...rows[0],project:'A',project_name:'Alpha',goal:'g',goal_seq:7,goal_title:'Column Goal',execution_control:{generation:1000,available:true}};
rows.splice(0,rows.length,...['running','ready','pending','blocked','done','paused'].map((status,i)=>({...base,id:status,seq:530+i,title:'Task '+status,status:status==='running'?'ready':status,stage:status==='running'?'goal_review':'',round:2,deps:status==='pending'?['ready']:[],blocked_reason:status==='blocked'?'choose branch\nsecond line':'',execution:{selected:status==='running',active:status==='running',stopping:false}})));
goals.splice(0,goals.length,{project:'A',id:'g',seq:7,title:'Column Goal',status:'open',done:1,total:6,tasks:rows.map(t=>({...t}))});
run(`
 doneRows=null;
 const columnFetch=fetch;
 fetch=async(path,options)=>{
  const response=await columnFetch(path,options),data=await response.json();
  if(new URL(path,location).pathname==='/api/project-board')data.execution={A:{generation:1000,available:true,auto_start:false}};
  return {ok:true,status:200,json:async()=>data};
 };
 state.snapshot.execution={available:true,generation:1000};header(state.snapshot);
`);
executionControls.A={generation:1000,available:true,auto_start:false};await move('/tasks?project=A&view=status');await flush();
function headers(selector,labels) {
 assert.deepEqual($(selector).querySelectorAll('thead th').map(n=>(n.querySelector('[data-sort]')?.textContent||n.querySelector('.column-label')?.textContent||n._text).replace(/ [▲▼]$/,'')),labels);
}
headers('#board',['Goal','Task','진행','동작']);
assert.equal($('#board [data-sort="goal"]').closest('th').getAttribute('aria-sort'),'ascending');
run('sourceViews.get("A").tasks.reverse();board();');
assert.deepEqual(all('#board tr.group').filter(n=>!n.hidden).map(n=>n.id),['group-running','group-blocked','group-pending']);
assert.equal($('#group-paused'),null);
assert.equal($('#group-running .count').textContent,'2');
assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/g/running','A/g/paused','A/g/blocked','A/g/ready','A/g/pending']);
assert.deepEqual(all('#counts [data-count]').map(n=>n.dataset.count),['running','blocked','pending']);
assert.equal($('#counts [data-count="running"] strong').textContent,'1');
assert.equal($('#counts [data-count="pending"] strong').textContent,'2');
assert.equal($('#counts [data-count="ready"]'),null);
for(const t of rows.filter(t=>t.status!=='done')) {
 const row=$(`#board tr[data-task="A/g/${t.id}"]`),goal=row.querySelector('[data-col="goal"] .goal-number'),task=row.querySelector('[data-col="task"]');
 assert.equal(goal.children[0].textContent,'AL-7');assert.equal(goal.children[0].dataset.tip,'Alpha');assert.equal(goal.children[1].textContent,'Column Goal');
 assert.equal(row.querySelector('[data-col="id"]'),null);assert.equal(task.querySelector('.mono').textContent,'T-'+t.seq);assert.equal(task.querySelector('.full-title').textContent,t.title);
 assert.equal(task.querySelector('.full-title').dataset.tip,t.title);assert.match(row.getAttribute('aria-label'),new RegExp(t.execution.active?'실행 중':t.status==='ready'||t.status==='pending'?'대기':V.statusName(t.status)));
 assert.equal(row.querySelector('.project-origin'),null);assert.ok(!row.textContent.includes('Alpha'));
 const stage=row.querySelector('[data-col="stage"]');assert.equal(stage.querySelector('.badge'),null);
 if(t.execution.active)assert.equal(stage.textContent,'Goal 최종 검토 · 시도 0 · 검토 2회차');
 if(t.id==='ready')assert.equal(stage.textContent,'시작 대기');
 if(t.status==='paused'){assert.equal(stage.textContent,'일시정지 · 시작 대기');assert.equal(row.querySelector('.dot'),null);}
 if(t.status==='pending')assert.match(stage.textContent,/선행 대기: T-531/);
 if(t.status==='blocked'){assert.equal(stage.querySelector('.blocked-mark'),null);assert.match(stage.textContent,/choose branch/);assert.doesNotMatch(stage.textContent,/second line/);continue;}
 const button=row.querySelector('[data-action="task-execution"]');
 assert.equal(button.closest('td').dataset.col,'actions');assert.equal(button.textContent,'');
 assert.equal(button.dataset.icon,t.execution.active?'pause':'play');assert.ok(button.querySelector('svg'));
 assert.match(button.getAttribute('aria-label'),new RegExp('Alpha.*Column Goal.*T-'+t.seq));
 assert.equal(button.getAttribute('title'),null);
}
function bulkIcons(root,action='start') {
 const buttons=root.querySelectorAll('[data-action="bulk-execution"]').filter(b=>b.dataset.executionAction!=='auto');
 assert.equal(buttons.length,1);
 const b=buttons[0];assert.equal(b.dataset.executionAction,action);
 assert.equal(b.textContent,'');assert.ok(b.querySelector('svg'));
 assert.equal(b.dataset.icon,action==='start'?'playall':'pause');
 assert.equal(b.getAttribute('data-app-label'),action==='start'?'전체 시작':'전체 일시정지');
 assert.match(b.getAttribute('aria-label'),action==='start'?/전체 시작$/:/전체 일시정지$/);
 assert.equal(b.getAttribute('title'),null);
 return b;
}
bulkIcons($('#project-operations'));
{
 const savedRows=structuredClone(rows),savedGoals=structuredClone(goals),originalFetch=globalThis.fetch;
 await move('/tasks?project=A&view=goals');
 const head=()=>$('#goal-board [data-goal-group="A/g"]').closest('tr');
 bulkIcons(head());
 rows.push({...base,goal:'theora-maintenance',id:'off',status:'ready',execution:{}},
  {...base,goal:'closed',id:'off',status:'ready',closed:true,execution:{}});
 for(const [i,row] of rows.filter(t=>t.goal==='g' && t.status!=='done').entries())row.execution={selected:i%2===0,active:i%2!==0,stopping:false};
 await push();bulkIcons($('#project-operations'),'stop');bulkIcons(head(),'stop');
 const goalDetail=document.createElement('div');
 goalDetail.innerHTML=V.goalOverview({...goals[0],execution_ui:run("bulkTarget('goal','A','g')")},'');
 assert.deepEqual(goalDetail.querySelectorAll('[data-action="bulk-execution"]').map(b=>b.textContent),['전체 일시정지']);
 rows.find(t=>t.id==='running').execution.stopping=true;
 await push();bulkIcons($('#project-operations'));bulkIcons(head());
 goalDetail.innerHTML=V.goalOverview({...goals[0],execution_ui:run("bulkTarget('goal','A','g')")},'');
 assert.equal(goalDetail.querySelector('[data-action="bulk-execution"]').textContent,'전체 시작');
 rows.find(t=>t.id==='running').execution.stopping=false;
 rows.push({...base,goal:'peer',id:'off',status:'ready',execution:{}});
 goals.push({project:'A',id:'peer',seq:8,title:'Other Goal',status:'open',total:1,done:0});
 await push();bulkIcons($('#project-operations'));const stop=bulkIcons(head(),'stop');
 const bulkPosts=[];
 globalThis.fetch=async(path,options)=>{bulkPosts.push({path,body:JSON.parse(options.body)});return {ok:true,status:200,json:async()=>({project:'A',generation:1000,accepted:true,control:{available:true,generation:1000}})};};
 stop.click();await flush();assert.equal(bulkPosts.length,0);
 assert.ok($('#confirm-dialog'));$('#confirm-dialog [data-action="confirm-ok"]').click();await flush();
 assert.equal(bulkPosts.length,1);assert.equal(bulkPosts[0].path,'/execution?project=A');
 assert.equal(bulkPosts[0].body.scope,'goal');assert.equal(bulkPosts[0].body.action,'stop');assert.equal(bulkPosts[0].body.target,'g');
 globalThis.fetch=originalFetch;rows.splice(0,rows.length,...savedRows);goals.splice(0,goals.length,...savedGoals);
 await move('/tasks?project=A&view=status');
 console.log('PASS bulk toggle: one button, all selected/active vs mixed/stopping, reserved/closed/ended exclusions, Goal isolation, labelled detail and confirmed Goal stop request');
}
{
 const savedRows=structuredClone(rows),savedTab=run('state.detailTab');
 for(const [path,selector] of [
  ['/tasks?project=A&view=status','#project-operations'],
  ['/tasks?project=A&view=goals','#goal-board .goal-group-actions'],
  ['/tasks?project=A&view=graph','.graph-label'],
  ['/task/g/ready?source=A&from=tasks&project=A&view=goals','#goal-data'],
  ['/projects','.project-table']
 ]) {
  for(const row of rows)row.execution={selected:false,active:false,stopping:false};
  await move(path);
  if(selector==='#goal-data'){$('[data-detail-tab="goal"]').click();await flush();}
  const toggle=()=>$(selector+' [data-action="bulk-execution"][data-execution-source="A"]');
  assert.equal(toggle().dataset.executionAction,'start');toggle().focus();assert.equal(document.activeElement,toggle());
  for(const on of [true,false]) {
   for(const row of rows)row.execution={selected:on,active:false,stopping:false};
   await push();assert.equal(toggle().dataset.executionAction,on?'stop':'start');
   assert.equal(document.activeElement===toggle(),true,'SSE changed the focused toggle in '+selector);
   assert.equal(document.activeElement.focusOptions.preventScroll,true);
  }
  if(selector==='#project-operations') {
   const auto=()=>$('#project-operations [data-execution-action="auto"]');auto().focus();
   for(const row of rows)row.execution.selected=true;
   await push();assert.equal(toggle().dataset.executionAction,'stop');assert.equal(document.activeElement===auto(),true,'SSE moved auto focus to execution');
  }
  if(selector==='#goal-data'){$('[data-detail-tab="'+savedTab+'"]').click();$('#close-detail').click();await flush();}
 }
 rows.splice(0,rows.length,...savedRows);await move('/tasks?project=A&view=status');
 console.log('PASS bulk focus: SSE start/stop transitions retain the toolbar, Goal head, graph head, Goal detail and project row toggle; auto focus stays separate');
}
{
 for(const [task,status] of [
  [{status:'running',execution:{selected:true,active:false}},'pending'],
  [{status:'running',execution:{active:true}},'running'],
  [{status:'running',execution:{stopping:true,active:false}},'running'],
  [{status:'running'},'running']
 ])assert.equal(V.taskStatus(task),status);
 const originalRows=structuredClone(rows);
 const waiting=rows.find(t=>t.id==='ready'),active=rows.find(t=>t.id==='running');
 waiting.status='running';waiting.execution={selected:true,active:false};active.status='running';
 await move('/tasks?project=A&view=status');
 assert.equal($('#board tr[data-task="A/g/ready"]').dataset.status,'pending');
 assert.equal($('#board tr[data-task="A/g/running"]').dataset.status,'running');
 const groups=new Map();let group='';
 for(const row of all('#board tbody tr')) {
  if(row.classList.contains('group'))group=row.id;
  else if(row.dataset.task)groups.set(row.dataset.task,group);
 }
 assert.equal(groups.get('A/g/ready'),'group-pending');
 assert.equal(groups.get('A/g/running'),'group-running');
 rows.splice(0,rows.length,...originalRows);await move('/tasks?project=A&view=status');
 console.log('PASS running display state: inactive selection waits in pending group; active, stopping and absent execution retain running');
}
{
 const originalRows=structuredClone(rows), originalGoals=structuredClone(goals);
 rows.push({...base,id:'peer',goal:'peer',goal_seq:12,goal_title:'Zeta <Goal>',seq:99,title:'A title',status:'pending',execution:{active:false}});
 rows.find(t=>t.id==='ready').title='Same';rows.find(t=>t.id==='pending').title='Same';
 goals.push({project:'A',id:'peer',seq:12,title:'Zeta <Goal>',status:'open',total:1,done:0});
 await move('/tasks?project=A&view=status');
 assert.deepEqual(all('#board [data-sort]').map(n=>n.dataset.sort),['goal','task']);
 assert.equal($('#board [data-sort="goal"]').closest('th').getAttribute('aria-sort'),'ascending');
 assert.deepEqual(all('#board tr[data-task]').slice(-3).map(n=>n.dataset.task),['A/g/ready','A/g/pending','A/peer/peer'],'default Goal order precedes the lower-numbered peer Task');
 const goalHandle=$('#board [data-size="goal"]'), fittedGoal=goalHandle.getAttribute('aria-valuenow');
 $('#board [data-sort="goal"]').focus();$('#board [data-sort="goal"]').click();
 assert.equal($('#board [data-size="goal"]'),goalHandle);assert.equal(goalHandle.getAttribute('aria-valuenow'),fittedGoal);
 assert.equal(document.activeElement,$('#board [data-sort="goal"]'));
 $('#board [data-sort="task"]').click();
 assert.deepEqual(all('#board tr[data-task]').slice(-3).map(n=>n.dataset.task),['A/peer/peer','A/g/ready','A/g/pending']);
 $('#board [data-sort="task"]').click();
 assert.deepEqual(all('#board tr[data-task]').slice(-3).map(n=>n.dataset.task),['A/g/pending','A/g/ready','A/peer/peer']);
 $('#board [data-sort="goal"]').click();
 assert.deepEqual(all('#board tr[data-task]').slice(-3).map(n=>n.dataset.task),['A/g/ready','A/g/pending','A/peer/peer']);
 $('#board [data-sort="goal"]').click();
 assert.deepEqual(all('#board tr[data-task]').slice(-3).map(n=>n.dataset.task),['A/peer/peer','A/g/ready','A/g/pending']);
 assert.deepEqual(all('#board tr.group').filter(n=>!n.hidden).map(n=>n.id),['group-running','group-blocked','group-pending']);
 document.getElementById('search').value='Same';document.getElementById('search').oninput();await flush();$('#board [data-column-filter]').click();
 assert.deepEqual(all('.column-menu [role="option"]').map(n=>[n.dataset.columnValue,n.querySelector('small').textContent]),[['A/g','2']]);
 dispatch('keydown',{target:$('.column-menu input'),key:'Escape'});document.getElementById('search').value='';document.getElementById('search').oninput();await flush();
 $('#board [data-column-filter="goal"]').click();
 const input=$('.column-menu input');assert.equal(document.activeElement,input);assert.equal(input.getAttribute('role'),'combobox');assert.equal(input.getAttribute('aria-autocomplete'),'list');
 assert.equal($('.column-menu [role="listbox"]').getAttribute('aria-multiselectable'),'true');
 assert.deepEqual(all('.column-menu [role="option"]').map(n=>[n.dataset.columnValue,n.querySelector('small').textContent]),[['A/peer','1'],['A/g','5']]);
 // A clipped option is readable in full from its title (UI/UX 원칙 14).
 assert.deepEqual(all('.column-menu [role="option"]').map(n=>n.getAttribute('title')),['AL-12 | Zeta <Goal>','AL-7 | Column Goal']);
 assert.equal($('.column-menu img'),null);
 input.value='not a value';dispatch('input',{target:input});assert.equal(all('.column-menu [role="option"]').length,0);
 dispatch('keydown',{target:input,key:'ArrowDown'});dispatch('keydown',{target:input,key:'Enter'});assert.equal(all('#board tr[data-task]').length,6);
 input.value='ZETA';dispatch('input',{target:input});
 assert.deepEqual(all('.column-menu [role="option"]').map(n=>n.dataset.columnValue),['A/peer']);
 dispatch('keydown',{target:input,key:'ArrowDown'});
 assert.equal(input.getAttribute('aria-activedescendant'),$('.column-menu [role="option"]').id);
 dispatch('keydown',{target:input,key:'Enter'});
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/peer/peer']);
 assert.equal($('.column-menu [role="option"]').getAttribute('aria-selected'),'true');
 assert.equal($('#board [data-column-filter]').getAttribute('aria-pressed'),'true');assert.match($('#board [data-column-filter]').getAttribute('aria-label'),/1개 선택/);
 input.value='';dispatch('input',{target:input});
 assert.deepEqual(all('.column-menu [role="option"] small').map(n=>n.textContent),['1','5'],'counts must ignore this column filter');
 $('.column-menu [data-column-value="A/g"]').click();
 assert.equal(all('#board tr[data-task]').length,6);assert.match($('#board [data-column-filter]').getAttribute('aria-label'),/2개 선택/);
 rows.splice(rows.findIndex(t=>t.id==='peer'),1);await push();
 assert.equal(document.activeElement,input,'streamed filter counts replaced the search input');
 assert.equal($('.column-menu [data-column-value="A/peer"] small').textContent,'0');
 assert.equal($('.column-menu [data-column-value="A/peer"]').getAttribute('aria-selected'),'true');
 dispatch('keydown',{target:$('.column-menu input'),key:'Escape'});
 assert.equal($('.column-menu'),null);assert.equal(document.activeElement,$('#board [data-column-filter]'));
 $('#board [data-column-filter]').click();document.body.click();assert.equal($('.column-menu'),null);assert.equal(document.activeElement,$('#board [data-column-filter]'));
 await move('/tasks?project=A&view=goals');
 assert.deepEqual(all('#goal-board [data-sort]').map(n=>n.dataset.sort),['id','task','status']);
 assert.equal($('#goal-board [data-sort="id"]').closest('th').getAttribute('aria-sort'),'none');
 $('#goal-board [data-sort="status"]').click();
 assert.deepEqual(all('#goal-board tr[data-task]').map(n=>n.dataset.task),['A/g/running','A/g/paused','A/g/blocked','A/g/ready','A/g/pending','A/g/done']);
 $('#goal-board [data-sort="status"]').click();
 assert.deepEqual(all('#goal-board tr[data-task]').map(n=>n.dataset.task),['A/g/done','A/g/ready','A/g/pending','A/g/blocked','A/g/paused','A/g/running']);
 $('#goal-board [data-column-filter="status"]').click();
 assert.equal($('.column-menu input'),null);
 const statusList=$('.column-menu [role="listbox"]');assert.equal(document.activeElement,statusList);assert.equal(statusList.getAttribute('tabindex'),'0');
 assert.deepEqual(all('.column-menu [role="option"]').map(n=>[n.dataset.columnValue,n.querySelector('small').textContent]),[['running','1'],['paused','1'],['blocked','1'],['pending','2'],['done','1'],['closed','0']]);
 assert.deepEqual(all('.column-menu [role="option"]').map(n=>n.getAttribute('title')),['실행 중','일시정지','막힘','대기','완료','닫힘'],'each fixed-value option titles its whole value');
 const closed=$('.column-menu [data-column-value="closed"]');assert.equal(closed.getAttribute('aria-disabled'),null);assert.ok(closed.classList.contains('zero'));closed.click();assert.match($('#goal-empty').textContent,/일치하는 Task가 없습니다/);assert.equal(document.activeElement,statusList);
 $('.column-menu [data-column-clear]').click();
 for(let i=0;i<3;i++)dispatch('keydown',{target:statusList,key:'ArrowDown'});
 dispatch('keydown',{target:statusList,key:'ArrowUp'});dispatch('keydown',{target:statusList,key:'ArrowDown'});dispatch('keydown',{target:statusList,key:' '});
 assert.deepEqual(all('#goal-board tr[data-task]').map(n=>n.dataset.task),['A/g/ready','A/g/pending']);
 $('.column-menu [data-column-clear]').click();assert.equal(all('#goal-board tr[data-task]').length,6);assert.equal($('#goal-board [data-column-filter]').getAttribute('aria-pressed'),'false');
 $('.column-menu [data-column-value="paused"]').click();dispatch('keydown',{target:statusList,key:'Escape'});
 await move('/tasks?project=A&view=status');assert.equal($('#board [data-sort="goal"]').closest('th').getAttribute('aria-sort'),'descending');assert.match($('#board [data-column-filter]').getAttribute('aria-label'),/2개 선택/);
 await move('/tasks?project=A&view=goals');assert.deepEqual(all('#goal-board tr[data-task]').map(n=>n.dataset.task),['A/g/paused']);
 await run('openTask("A/g/paused")');await flush();document.getElementById('close-detail').onclick();await flush();
 assert.deepEqual(all('#goal-board tr[data-task]').map(n=>n.dataset.task),['A/g/paused']);
 document.getElementById('search').value='no match';document.getElementById('search').oninput();await flush();
 assert.match($('#goal-empty').textContent,/일치하는 Task가 없습니다/);$('#goal-empty [data-clear-filter]').click();await flush();
 assert.equal(all('#goal-board tr[data-task]').length,6);assert.equal(document.getElementById('search').value,'');assert.equal(run('state.tableOrders.board.filters.goal.size'),0);
 $('#goal-board [data-column-filter]').click();$('.column-menu [data-column-value="paused"]').click();
 rows.find(t=>t.id==='paused').status='ready';await move('/tasks?project=A&view=goals');assert.match($('#goal-empty').textContent,/일치하는 Task가 없습니다/);
 $('#goal-empty [data-clear-filter]').click();await flush();assert.equal(all('#goal-board tr[data-task]').length,6);
 document.getElementById('project-filter').value='B';document.getElementById('project-filter').onchange();await flush();
 assert.equal(run('state.tableOrders.goals.sort'),'');assert.equal(run('state.tableOrders.goals.filters.status.size'),0);assert.equal(run('state.tableOrders.board.sort'),'');
 rows.push({...base,project:'B',project_name:'Beta',goal:'g',goal_seq:1,id:'prefix-first',seq:1,title:'Before Alpha numerically',status:'pending',execution:{active:false}});
 await move('/tasks?view=status');
 assert.deepEqual(all('#board tr[data-task]').slice(-4).map(n=>n.dataset.task),['A/g/ready','A/g/pending','A/g/paused','B/g/prefix-first'],'Goal prefix sorts before Goal and Task numbers');
 for(const row of all('#board tr[data-task]'))assert.equal(row.querySelector('.goal-number .mono').dataset.tip,row.dataset.task.startsWith('B/')?'Beta':'Alpha');
 rows.splice(0,rows.length,...originalRows);goals.splice(0,goals.length,...originalGoals);
 await move('/tasks?project=A&view=status');
}
console.log('PASS board header sorting within groups, numeric Goal and seq ties, display-state order; filter counts/search/multiple selection/keyboard/escape/outside/zero counts/clear; memory across updates/views/details, project reset');
{
 const savedRows=structuredClone(rows),savedGoals=structuredClone(goals);
 const goal=id=>({project:'A',project_name:'Alpha',id:'order-'+id,seq:id,title:'Goal name '+id,status:'open',total:2,done:0,priority:id===10?1:0,waits_for:id===10?[{goal:'order-2',kind:'dep'}]:[]});
 const tasks=g=>[10,2].map(seq=>({...base,goal:g.id,goal_seq:g.seq,goal_title:g.title,id:'sorting-'+seq,seq,title:seq===2?'Zulu child':'Alpha child',spec:'sorting fixture',status:'ready',stage:'',deps:[],waits:[],execution:{}}));
 goals.splice(0,goals.length,...[10,2,7].map(goal));rows.splice(0,rows.length,...goals.flatMap(tasks));
 boot('http://fixture.invalid/tasks?project=A&view=goals');await flush();run('const columnFetch=fetch;');
 const head=id=>$(`#goal-board [data-goal-group="A/order-${id}"]`);
 const goalOrder=()=>all('#goal-board tr.group [data-goal-group]').map(n=>n.dataset.goalGroup);
 const taskOrder=id=>all('#goal-board tr[data-task]').filter(n=>n.dataset.task.startsWith(`A/order-${id}/`)).map(n=>n.dataset.task.split('/').at(-1));
 const checkOrder=ids=>{
  assert.deepEqual(goalOrder(),ids.map(id=>'A/order-'+id));
  for(const id of ids)assert.deepEqual(taskOrder(id),['sorting-2','sorting-10']);
 };
 const idHead=()=>$('#goal-board [data-sort="id"]');
 const checkMark=mark=>{
  assert.equal(idHead().closest('th').getAttribute('aria-sort'),mark);
  const chevron=idHead().querySelector('.chevron');assert.equal(!!chevron,mark!=='none');
  if(chevron)assert.equal(chevron.classList.contains('up'),mark==='ascending');
 };
 checkOrder([10,2,7]);checkMark('none');
 for(const g of goals) {
  const button=head(g.seq),tr=button.closest('tr');
  assert.deepEqual(tr.children.map(n=>n.dataset.col),['id','task','status','actions']);
  assert.equal(button.closest('td').dataset.col,'id');assert.equal(button.textContent,'AL-'+g.seq);
  assert.match(button.getAttribute('aria-label'),new RegExp('Alpha.*AL-'+g.seq+'.*'+g.title));
  assert.match(button.dataset.tip,new RegExp(g.title));assert.equal(tr.querySelectorAll('[data-goal-group]').length,1);
  assert.match(tr.querySelector('[data-col="task"]').textContent,new RegExp(g.title));
  assert.equal(tr.querySelector('[data-col="status"] .badge').textContent,V.statusName('open'));
  assert.equal(tr.querySelector('[data-col="task"] .count').textContent,'전체 2 / 완료 0');
  assert.equal(tr.querySelector('[data-priority-toggle]').closest('td').dataset.col,'actions');
  const bulk=bulkIcons(tr);assert.equal(bulk.closest('td').dataset.col,'actions');
  assert.equal(bulk.dataset.executionSource,'A');assert.equal(bulk.dataset.target,g.id);
 }
 assert.match(head(10).closest('tr').querySelector('[data-col="task"]').textContent,/우선 1/);
 assert.match(head(10).closest('tr').querySelector('[data-col="task"] .goal-wait').textContent,/AL-2/);
 for(const [ids,mark] of [[[2,7,10],'ascending'],[[10,7,2],'descending'],[[10,2,7],'none']]) {
  idHead().focus();idHead().click();await flush();checkOrder(ids);checkMark(mark);assert.equal(document.activeElement,idHead());
 }
 $('#goal-board [data-sort="task"]').click();await flush();
 assert.deepEqual(goalOrder(),['A/order-10','A/order-2','A/order-7']);
 for(const id of [10,2,7])assert.deepEqual(taskOrder(id),['sorting-10','sorting-2'],'title sort still orders children');
 idHead().click();await flush();checkOrder([2,7,10]);checkMark('ascending');
 idHead().click();await flush();checkOrder([10,7,2]);
 // Native button activation follows keydown; the fixture supplies its default click.
 head(2).focus();dispatch('keydown',{target:head(2),key:'Enter'});head(2).click();await flush();
 assert.equal(head(2).getAttribute('aria-expanded'),'false');assert.deepEqual(taskOrder(2),[]);assert.equal(document.activeElement,head(2));
 $('#search').value='sorting';$('#search').oninput();await flush();
 $('#goal-board [data-column-filter="status"]').click();$('.column-menu [data-column-value="pending"]').click();
 dispatch('keydown',{target:$('.column-menu [role="listbox"]'),key:'Escape'});
 const selected=$('#goal-board tr[data-task="A/order-10/sorting-2"]');selected.focus();selected.click();await flush();
 assert.equal($('#detail').hidden,false);assert.equal(run('state.selected'),'A/order-10/sorting-2');
 head(7).focus();goals.push(goal(12));rows.push(...tasks(goals.at(-1)));goals.find(g=>g.seq===7).title+=' updated';await push();
 assert.deepEqual(goalOrder(),['A/order-12','A/order-10','A/order-7','A/order-2']);
 for(const id of [12,10,7])assert.deepEqual(taskOrder(id),['sorting-2','sorting-10']);
 assert.equal(head(2).getAttribute('aria-expanded'),'false');assert.deepEqual(taskOrder(2),[]);
 assert.equal(document.activeElement,head(7));assert.equal(document.activeElement.focusOptions.preventScroll,true);
 assert.equal($('#detail').hidden,false);assert.equal(run('state.selected'),'A/order-10/sorting-2');
 assert.equal($('#search').value,'sorting');assert.equal($('#goal-board [data-column-filter="status"]').getAttribute('aria-pressed'),'true');
 $('#close-detail').click();await flush();
 await move('/tasks?project=A&view=status');await move('/tasks?project=A&view=goals');checkMark('descending');
 // The source's SSE merge supplies a new seq-ordered baseline; painting must not overwrite it with the selected descending order.
 idHead().click();await flush();checkMark('none');assert.deepEqual(goalOrder(),['A/order-2','A/order-7','A/order-10','A/order-12'],'ID sorting mutated the streamed source order');
 head(2).focus();dispatch('keydown',{target:head(2),key:' '});head(2).click();await flush();checkOrder([2,7,10,12]);
 $('#search').value='';$('#search').oninput();await flush();
 $('#goal-board [data-column-filter="status"]').click();$('.column-menu [data-column-clear]').click();
 dispatch('keydown',{target:$('.column-menu [role="listbox"]'),key:'Escape'});
 goals.push({...goal(20),total:0,title:'An empty Goal with its entire long title'});await push();
 mediaChange('(width < 689px)',true);
 const title=()=>$('#goal-board [data-goal-read="A/order-20"]');
 assert.equal(title().textContent,goals.at(-1).title);assert.equal(title().getAttribute('aria-expanded'),'false');
 title().click();assert.equal(title().getAttribute('aria-expanded'),'true');
 title().focus();goals.at(-1).title+=' updated';await push();
 assert.equal(title().textContent,goals.at(-1).title);assert.equal(title().getAttribute('aria-expanded'),'true');
 assert.equal(document.activeElement,title());assert.equal(document.activeElement.focusOptions.preventScroll,true);
 dispatch('keydown',{target:title(),key:' ',stopPropagation(){},preventDefault(){this.defaultPrevented=true;}});
 assert.equal(title().getAttribute('aria-expanded'),'false');mediaChange('(width < 689px)',false);
 rows.splice(0,rows.length,...savedRows);goals.splice(0,goals.length,...savedGoals);
 await move('/tasks?project=B&view=goals');await move('/tasks?project=A&view=status');
 console.log('PASS Goal ID: response/ascending/descending cycle, numeric Goals with ascending children, semantic four cells, keyboard folds, title-sort separation, descending SSE preserves detail/search/filter/focus and restores response order; empty Goal title expands, keeps reading/focus on updates and collapses by keyboard');
}
{
 const task={...base,status:'ready',attempt:2,round:3,stage:'',deps:['dep'],waits:[],execution:null};
 for(const [patch,text] of [
  [{status:'done'},''],
  [{status:'blocked',blocked_reason:'choose\nsecond'},'choose'],
  [{status:'running',stage:'review'},'검토 · 시도 2 · 검토 3회차'],
  [{status:'running'},'단계 대기 · 시도 2 · 검토 3회차'],
  [{status:'pending'},'선행 대기: dep'],
  [{waits:['dep']},'파일 대기: dep'],
  [{},''],
  [{execution:{stopping:true,active:true},waits:['dep'],status:'paused'},'일시정지 중 · 중단·정리 확인 대기'],
  [{execution:{active:true},status:'blocked',stage:'implement'},'구현 · 시도 2 · 검토 3회차'],
  [{execution:{active:true}},'실행 중 · 시도 2 · 검토 3회차'],
  [{execution:{},status:'blocked',waits:['dep'],blocked_reason:'choose\nsecond'},'choose'],
  [{execution:{selected:true},status:'paused',waits:['ready']},'파일 대기: T-531'],
  [{execution:{},status:'paused'},'일시정지 · 시작 대기'],
  [{execution:{selected:true},status:'paused'},'일시정지 · 실행 대기'],
  [{execution:{selected:true},status:'pending',waits:['g/ready']},'파일 대기: T-531'],
  [{execution:{selected:true},status:'pending'},'실행 대기 · 선행 대기: dep'],
  [{execution:{},status:'pending'},'시작 대기 · 선행 대기: dep'],
  [{execution:{selected:true}},'실행 대기'],
  [{execution:{selected:true},switch_wait:true},'엔진 교체 대기'],
  [{switch_wait:true},'엔진 교체 대기'],
  [{execution:{selected:true},status:'paused',pause_reason:'answer_wait',human_questions:[{seq:23}],switch_wait:true},'답 대기'],
   [{status:'paused',pause_reason:'answer_wait',execution:{},human_questions:[],pending_inputs:[{id:57,kind:'human_answer'}]},'답 접수 · 전달 대기 · 일시정지 · 시작 대기'],
   [{status:'paused',pause_reason:'answer_wait',execution:{},human_questions:[{seq:24}],pending_inputs:[{id:57,kind:'human_answer'}]},'답 접수 · 전달 대기 · 답 대기'],
   [{status:'paused',pause_reason:'answer_wait',execution:{},human_questions:[],pending_inputs:[{id:58,kind:'tell'},{id:57,kind:'human_answer'}]},'지시 접수 · 전달 대기 · 일시정지 · 시작 대기'],
   [{pending_inputs:[{id:59,kind:'redirect'}]},'입력 접수 · 전달 대기'],
   [{waits:['ready'],pending_inputs:[{id:57,kind:'human_answer'}]},'답 접수 · 전달 대기 · 파일 대기: T-531'],
   [{status:'running',stage:'review',pending_inputs:[{id:58,kind:'tell'}]},'지시 접수 · 전달 대기 · 검토 · 시도 2 · 검토 3회차'],
   [{execution:{stopping:true},pending_inputs:[{id:58,kind:'tell'}]},'지시 접수 · 전달 대기 · 일시정지 중 · 중단·정리 확인 대기'],
   [{status:'blocked',blocked_reason:'choose',pending_inputs:[{id:58,kind:'tell'}]},'지시 접수 · 전달 대기 · choose'],
   [{status:'pending',pending_inputs:[{id:58,kind:'tell'}]},'지시 접수 · 전달 대기 · 선행 대기: dep'],
   [{switch_wait:true,pending_inputs:[{id:58,kind:'tell'}]},'지시 접수 · 전달 대기 · 엔진 교체 대기'],
   [{status:'done',pending_inputs:[{id:58,kind:'tell'}]},''],
  [{execution:{}},'시작 대기']
 ]) {
  const t={...task,...patch}, hint=V.taskHint(t,rows), root=document.createElement('div');
  assert.equal(hint,text);root.innerHTML=V.taskRow(t,rows);assert.equal(root.querySelector('[data-col="stage"]').textContent,text);
 }
 const originalRows=structuredClone(rows),originalGoals=structuredClone(goals);
 rows.find(t=>t.id==='paused').waits=['g/ready'];
 rows.push({...base,goal:'peer',goal_seq:12,id:'active',seq:10,status:'paused',execution:{active:true}},
  {...base,goal:'peer',goal_seq:12,id:'paused',seq:12,status:'paused',waits:['g/ready'],execution:{}},
  {...base,goal:'peer',goal_seq:12,id:'file',seq:13,status:'ready',waits:['g/ready'],execution:{}});
 goals.push({project:'A',id:'peer',seq:12,title:'Peer Goal',status:'open',total:3,done:0});
 await move('/tasks?project=A&view=status');
 assert.deepEqual(all('#board [data-column-filter]').map(n=>n.dataset.columnFilter),['goal']);
 assert.equal($('#board th[data-col="stage"]').getAttribute('aria-sort'),null);
 assert.equal($('#board th[data-col="stage"] [data-sort]'),null);
 assert.equal($('#board th[data-col="stage"] [data-column-filter]'),null);
 assert.deepEqual(Array.from(run('Object.keys(state.tableOrders.board.filters)')),['goal']);
 assert.deepEqual(all('#group-running [data-running-chip]').map(n=>[n.textContent,n.getAttribute('aria-pressed')]),[['실행 중 2','false'],['일시정지 2','false']]);
 assert.equal($('#group-running [data-running-chip]').parentElement,$('#group-running [data-group]').parentElement);
 assert.equal($('#group-running button button'),null);
 assert.equal($('#group-blocked [data-running-chip]'),null);assert.equal($('#group-pending [data-running-chip]'),null);
 const summary=all('#counts strong').map(n=>n.textContent);
 $('#group-running [data-running-chip="paused"]').focus();$('#group-running [data-running-chip="paused"]').click();
 assert.equal(document.activeElement,$('#group-running [data-running-chip="paused"]'));
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/g/paused','A/peer/paused','A/g/blocked','A/g/ready','A/g/pending','A/peer/file']);
 for(const [key,text] of [['A/peer/paused','파일 대기: AL-7 T-531'],['A/g/paused','파일 대기: T-531']])assert.equal($('#board tr[data-task="'+key+'"] [data-col="stage"]').textContent,text);
 assert.equal($('#group-running .count').textContent,'4');assert.deepEqual(all('#counts strong').map(n=>n.textContent),summary);
 $('#group-running [data-running-chip="paused"]').click();assert.equal(all('#board tr[data-task]').length,8);
 $('#group-running [data-running-chip="running"]').focus();$('#group-running [data-running-chip="running"]').click();
 assert.equal(document.activeElement,$('#group-running [data-running-chip="running"]'));
 assert.deepEqual(all('#board tr[data-task]').slice(0,2).map(n=>n.dataset.task),['A/g/running','A/peer/active']);
 $('#group-running [data-running-chip="paused"]').focus();$('#group-running [data-running-chip="paused"]').click();
 assert.deepEqual(all('#group-running [data-running-chip]').map(n=>n.getAttribute('aria-pressed')),['false','true']);
 $('#group-running [data-group]').click();assert.equal($('#group-running').dataset.collapsed,'true');
 $('#group-running [data-running-chip="running"]').focus();$('#group-running [data-running-chip="running"]').click();
 assert.equal($('#group-running').dataset.collapsed,'true');assert.equal($('#group-running [data-group]').getAttribute('aria-expanded'),'false');
 assert.equal(document.activeElement,$('#group-running [data-running-chip="running"]'));
 assert.equal(all('#board tr[data-task]').filter(n=>!n.hidden).length,4);
 $('#group-running [data-group]').click();assert.equal($('#group-running').dataset.collapsed,'false');
 $('#group-running [data-running-chip="paused"]').click();
 $('#board [data-column-filter="goal"]').click();
 assert.deepEqual(all('.column-menu [role="option"]').map(n=>[n.dataset.columnValue,n.querySelector('small').textContent]),[['A/peer','3'],['A/g','5']]);
 $('.column-menu [data-column-value="A/g"]').click();
 assert.deepEqual(all('#group-running [data-running-chip]').map(n=>n.textContent),['실행 중 1','일시정지 1']);
 assert.equal($('#group-running .count').textContent,'2');
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/g/paused','A/g/blocked','A/g/ready','A/g/pending']);
 $('.column-menu [data-column-clear]').click();assert.equal(run('state.runningChip'),'paused');
 dispatch('keydown',{target:$('.column-menu input'),key:'Escape'});
 document.getElementById('search').value='Task running';document.getElementById('search').oninput();await flush();
 assert.deepEqual(all('#group-running [data-running-chip]').map(n=>n.textContent),['실행 중 1','일시정지 0']);
 assert.equal($('#group-running').hidden,false);assert.equal($('#group-running .count').textContent,'1');
 assert.equal(all('#board tr[data-task]').length,0);assert.match($('#board-empty').textContent,/일치하는 Task가 없습니다/);
 $('#board-empty [data-clear-filter]').click();await flush();assert.equal(run('state.runningChip'),'');assert.equal(document.getElementById('search').value,'');
 $('#group-running [data-running-chip="paused"]').focus();$('#group-running [data-running-chip="paused"]').click();
 await move('/tasks?project=A&view=goals');assert.equal(all('#goal-board tr[data-task]').length,9);assert.equal($('#goal-board [data-running-chip]'),null);
 await move('/tasks?project=A&view=graph');assert.equal(run('state.runningChip'),'paused');
 await move('/tasks?project=A&view=status');assert.equal($('#group-running [data-running-chip="paused"]').getAttribute('aria-pressed'),'true');
 await run('openTask("A/g/paused")');await flush();document.getElementById('close-detail').onclick();await flush();
 assert.equal($('#group-running [data-running-chip="paused"]').getAttribute('aria-pressed'),'true');
 $('#group-running [data-running-chip="paused"]').focus();
 rows.find(t=>t.id==='paused'&&t.goal==='g').status='ready';await push();
 assert.equal(document.activeElement,$('#group-running [data-running-chip="paused"]'));assert.equal(document.activeElement.textContent,'일시정지 1');
 rows.find(t=>t.id==='paused'&&t.goal==='peer').status='ready';await push();
 assert.equal(document.activeElement,$('#group-running [data-running-chip="paused"]'));assert.equal(document.activeElement.textContent,'일시정지 0');
 assert.equal($('#group-running').hidden,false);assert.equal($('#group-running .count').textContent,'2');
 assert.equal(all('#board tr[data-task]').length,6);assert.equal($('#board-empty').hidden,true);
 $('#group-running [data-running-chip="paused"]').click();
 assert.equal($('#group-running [data-running-chip]'),null);assert.equal(document.activeElement,$('#group-running [data-group]'));
 assert.equal(all('#board tr[data-task]').length,8);
 for(const t of rows.filter(t=>t.id==='paused'))t.status='paused';await push();
 $('#group-running [data-running-chip="running"]').focus();
 for(const t of rows.filter(t=>t.id==='paused'))t.status='ready';await push();
 assert.equal($('#group-running [data-running-chip]'),null);assert.equal(document.activeElement,$('#group-running [data-group]'));
 for(const t of rows.filter(t=>t.id==='paused'))t.status='paused';await push();
 $('#group-running [data-running-chip="paused"]').focus();$('#group-running [data-running-chip="paused"]').click();
 const chipRows=structuredClone(rows);
 rows.splice(0,rows.length,...rows.filter(t=>!['running','paused'].includes(V.taskStatus(t))));await push();
 assert.equal($('#group-running').hidden,true);assert.equal(document.activeElement,$('#group-blocked [data-group]'));
 rows.splice(0,rows.length,...chipRows);await push();$('#group-running [data-running-chip="paused"]').focus();
 rows.splice(0,rows.length,...rows.filter(t=>!['running','paused','blocked'].includes(V.taskStatus(t))));await push();
 assert.equal(document.activeElement,$('#group-pending [data-group]'));
 rows.splice(0,rows.length,...chipRows);await push();$('#group-running [data-running-chip="paused"]').focus();
 rows.splice(0,rows.length);await push();assert.equal(document.activeElement,$('#board').closest('.table-scroll'));
 assert.equal(document.activeElement.getAttribute('tabindex'),'0');
 $('#board-empty [data-clear-filter]').click();await flush();assert.equal(run('state.runningChip'),'');
 rows.splice(0,rows.length,...chipRows);await push();$('#group-running [data-running-chip="paused"]').click();
 document.getElementById('project-filter').value='B';document.getElementById('project-filter').onchange();await flush();
 assert.equal(run('state.runningChip'),'');
 rows.splice(0,rows.length,...originalRows);goals.splice(0,goals.length,...originalGoals);await move('/tasks?project=A&view=status');
}
console.log('PASS unchanged hints; plain progress header; running-group chip toggles/counts, collapsed and zero matches, unaffected groups/summary/Goal view, Goal/search counts, clear, updates/views/details memory, project reset and chip/collapse/next-group/table focus');
{
 const savedGoals=structuredClone(goals),savedRows=structuredClone(rows),savedControls={...executionControls},originalFetch=globalThis.fetch;
 run('const priorityFetch=fetch,priorityExecution=execution;execution=undefined;fetch=columnFetch;window.innerWidth=1400;window.innerHeight=1000;var requestAnimationFrame=fn=>fn();');
 $('#stage').bounds={width:1200};
 executionControls.A={generation:2000,available:true};executionControls.B={generation:3000,available:true};
 goals.splice(0,goals.length,...[
  {id:'h',seq:9,priority:1},{id:'g',seq:7,priority:2},{id:'z',seq:4,priority:0},
  {id:'closed',seq:2,priority:4,status:'closed'},{id:'done',seq:5,priority:5,status:'done'},{id:'theora-compare-test',seq:3,priority:6}
 ].map(g=>({project:'A',title:'Goal '+g.id,status:'open',total:1,done:0,...g})),
 ...[{id:'h',seq:2,priority:2},{id:'g',seq:1,priority:1}].map(g=>({project:'B',title:'Beta '+g.id,status:'open',total:1,done:0,...g})));
 const posts=[],replies=[],failures=[];
 globalThis.fetch=async(path,options)=>{posts.push({path,body:JSON.parse(options.body)});return new Promise((resolve,reject)=>{replies.push(resolve);failures.push(reject);});};
 const order=(project='A')=>all(`[data-priority-project="${project}"] [data-priority-item]`).map(row=>row.dataset.priorityItem);
 const keyAtFocus=async(direction)=>{
  const row=document.activeElement.closest('[data-priority-goal]'),id=row.dataset.priorityItem,project=row.closest('[data-priority-project]').dataset.priorityProject;
  dispatch('keydown',{target:document.activeElement,altKey:true,key:direction});await flush();
  assert.equal(document.activeElement.closest('[data-priority-goal]')?.dataset.priorityItem,id,'Alt move lost the focused Goal');
  assert.equal(document.activeElement.closest('[data-priority-project]')?.dataset.priorityProject,project,'Alt move changed the focused project');
 };
 const key=async(id,direction,project='A')=>{$(`[data-priority-project="${project}"] [data-priority-item="${id}"]`).focus();await keyAtFocus(direction);};
 const accept=async(pushFirst=true,index=posts.length-1)=>{
  const body=posts[index].body,project=body.project;
  for(const g of goals.filter(g=>g.project===project))g.priority=Math.max(0,body.goals.indexOf(g.id)+1);
  const generation=++executionControls[project].generation;if(pushFirst)await push();
  replies[index]({ok:true,status:200,json:async()=>({project,accepted:true,generation,control:{...executionControls[project]}})});await flush();
 };
 await move('/tasks?view=goals');
 assert.equal($('#goal-priority'),null);assert.equal($('#page-detail').hidden,true);
 assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'false');assert.equal($('[data-priority-panel]').getAttribute('aria-controls'),'page-detail');
 $('[data-priority-panel]').click();await flush();
 assert.equal($('#page-detail').hidden,false);assert.equal($('#page-detail').getAttribute('aria-label'),'우선순위');
 assert.equal($('#page-detail .panel-size').getAttribute('aria-label'),'우선순위 패널 폭');
 assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'true');assert.equal(storage.get('priorityPanel'),'on');
 assert.deepEqual(all('[data-priority-project]').map(n=>n.dataset.priorityProject),['A','B']);assert.deepEqual(order(),['h','g']);assert.deepEqual(order('B'),['g','h']);
 assert.match($('#goal-board [data-goal-group="A/g"]').closest('tr').querySelector('[data-col="task"]').textContent,/우선 2/);
 // Goal-head edits do not open the panel or send an execution-start request.
 $('[data-priority-panel]').click();await flush();assert.equal($('#page-detail').hidden,true);
 $('#goal-board [data-priority-toggle="z"][data-source="A"]').click();await flush();
 assert.deepEqual(posts.at(-1),{path:'/execution/priority?project=A',body:{project:'A',goals:['h','g','z'],expected_generation:2000}});assert.equal($('#page-detail').hidden,true);
 $('[data-priority-panel]').click();await flush();
 assert.equal($('[data-priority-project="A"]').getAttribute('aria-busy'),'true');assert.match($('[data-priority-project="A"]').textContent,/저장 중/);
 assert.ok($('#goal-board [data-priority-toggle="g"][data-source="A"]').hasAttribute('disabled'));
 assert.ok($('[data-priority-project="A"] [data-priority-toggle="g"]').closest('fieldset').hasAttribute('disabled'));
 assert.ok(!$('#goal-board [data-priority-toggle="g"][data-source="B"]').hasAttribute('disabled'));
 $('#goal-board [data-priority-toggle="g"][data-source="A"]').click();await flush();assert.equal(posts.length,1);
 await key('h','ArrowUp','B');assert.deepEqual(posts.at(-1),{path:'/execution/priority?project=B',body:{project:'B',goals:['h','g'],expected_generation:3000}});
 await accept(true,1);assert.equal($('[data-priority-project="A"]').getAttribute('aria-busy'),'true');await accept(true,0);
 $('#goal-board [data-priority-toggle="z"][data-source="A"]').click();await flush();assert.deepEqual(posts.at(-1).body.goals,['h','g']);await accept();
 assert.equal($('#goal-board [data-priority-toggle="z"][data-source="A"]').getAttribute('aria-pressed'),'false');
 // Geometry supplies pointer input coordinates only, not layout assertions.
 const list=$('[data-priority-project="A"] .priority-list');list.getBoundingClientRect=()=>({left:0,right:500,top:100,bottom:200});
 for(const row of list.children)row.getBoundingClientRect=()=>({left:0,right:500,top:100+list.children.indexOf(row)*48,bottom:148+list.children.indexOf(row)*48,height:48,width:500});
 const dragged=$('[data-priority-project="A"] [data-priority-item="g"]'),pointer={pointerId:40,pointerType:'mouse',button:0,clientX:40};
 dispatch('pointerdown',{...pointer,target:dragged.querySelector('span'),clientY:160});dispatch('pointermove',{...pointer,target:dragged,clientY:104});dispatch('pointerup',{...pointer,target:dragged,clientY:104});await flush();
 assert.deepEqual(posts.at(-1),{path:'/execution/priority?project=A',body:{project:'A',goals:['g','h'],expected_generation:2002}});
 const pendingCount=posts.length;await key('g','ArrowDown');assert.equal(posts.length,pendingCount,'a busy list sent twice');
 await push();assert.equal($('[data-priority-project="A"]').getAttribute('aria-busy'),'true');assert.deepEqual(order(),['g','h']);
 await move('/tasks?project=B&view=goals');assert.deepEqual(all('[data-priority-project]').map(n=>n.dataset.priorityProject),['B']);
 await move('/tasks?view=goals');assert.equal($('[data-priority-project="A"]').getAttribute('aria-busy'),'true');
 await accept(false);assert.deepEqual(order(),['g','h'],'an acknowledgement before SSE reverted the saved order');
 run('goalBoard();');assert.deepEqual(order(),['g','h'],'a redraw lost the acknowledged order before SSE');
 $('[data-priority-project="A"] [data-priority-item="h"] .order-handle').focus();await keyAtFocus('ArrowUp');
 assert.deepEqual(posts.at(-1).body.goals,['h','g']);assert.equal(posts.at(-1).body.expected_generation,2003);await accept(false);
 await keyAtFocus('ArrowDown');assert.deepEqual(posts.at(-1).body.goals,['g','h']);await accept();
 await key('h','ArrowUp');goals.find(g=>g.project==='A'&&g.id==='h').priority=1;goals.find(g=>g.project==='A'&&g.id==='g').priority=2;executionControls.A.generation=2050;
 replies.at(-1)({ok:false,status:409,json:async()=>({project:'A',accepted:false,generation:2050,error:'generation changed'})});await flush();
 assert.deepEqual(order(),['h','g'],'a conflict did not read the latest server order');assert.match($('[data-priority-project="A"] [role="alert"]').textContent,/generation changed/);
 await key('g','ArrowUp');replies.at(-1)({ok:false,status:400,json:async()=>({project:'A',accepted:false,generation:2050,error:'refused priority'})});await flush();
 assert.deepEqual(order(),['h','g']);assert.match($('[data-priority-project="A"] [role="alert"]').textContent,/refused priority/);
 await key('g','ArrowUp');failures.at(-1)(new Error('network disconnected'));await flush();
 assert.deepEqual(order(),['h','g']);assert.match($('[data-priority-project="A"] [role="alert"]').textContent,/network disconnected/);
 for(const pointerType of ['mouse','pen'])for(const selector of ['.order-handle','.order-handle circle']) {
  const list=$('[data-priority-project="A"] .priority-list'),before=order(),count=posts.length,generation=executionControls.A.generation;
  list.getBoundingClientRect=()=>({left:0,right:500,top:100,bottom:200});
  for(const row of list.children)row.getBoundingClientRect=()=>({left:0,right:500,top:100+list.children.indexOf(row)*48,bottom:148+list.children.indexOf(row)*48,height:48,width:500});
  const source=list.children[1].querySelector(selector),input={...pointer,pointerType,target:source};assert.ok(source);
  dispatch('pointerdown',{...input,clientY:160});dispatch('pointermove',{...input,clientY:104});dispatch('pointerup',{...input,clientY:104});await flush();
  assert.equal(posts.length,count+1,pointerType+' '+selector+' drop must save once');
  assert.deepEqual(posts.at(-1),{path:'/execution/priority?project=A',body:{project:'A',goals:[...before].reverse(),expected_generation:generation}});
  await accept();assert.deepEqual(order(),[...before].reverse());
 }
 const count=posts.length,cancelList=$('[data-priority-project="A"] .priority-list');cancelList.getBoundingClientRect=()=>({left:0,right:500,top:100,bottom:200});
 for(const row of cancelList.children)row.getBoundingClientRect=()=>({left:0,right:500,top:100+cancelList.children.indexOf(row)*48,bottom:148+cancelList.children.indexOf(row)*48,height:48,width:500});
 const cancelRow=$('[data-priority-project="A"] [data-priority-item="g"]');
 dispatch('pointerdown',{...pointer,target:cancelRow,clientY:160});dispatch('pointermove',{...pointer,target:cancelRow,clientY:104});dispatch('pointercancel',{...pointer,target:cancelRow});await flush();assert.equal(posts.length,count);assert.deepEqual(order(),['h','g']);
 // B is outside A's list boundary; dropping there must not publish either list.
 const peerList=$('[data-priority-project="B"] .priority-list');peerList.getBoundingClientRect=()=>({left:0,right:500,top:300,bottom:400});
 dispatch('pointerdown',{...pointer,target:cancelRow,clientY:160});dispatch('pointermove',{...pointer,target:peerList,clientY:320});dispatch('pointerup',{...pointer,target:peerList,clientY:320});await flush();
 assert.equal(posts.length,count);assert.deepEqual(order(),['h','g']);assert.deepEqual(order('B'),['h','g']);
 run(`const priorityReadFetch=fetch;let releasePriorityRead;
  fetch=async(path,options)=>{const response=await priorityReadFetch(path,options);if(String(path).startsWith('/api/project-board'))await new Promise(resolve=>releasePriorityRead=resolve);return response;};`);
 await key('g','ArrowUp');failures.at(-1)(new Error('lost reply'));await flush();
 goals.find(g=>g.project==='A'&&g.id==='g').status='closed';await push();run('releasePriorityRead();');await flush();
 assert.deepEqual(order(),['h'],'an older failed-write refresh reopened a Goal closed by SSE at the same execution generation');
 goals.find(g=>g.project==='A'&&g.id==='g').status='open';run('fetch=priorityReadFetch;');await push();
 // Removing a row returns focus to the previous, next, then title in its own group.
 $('[data-priority-project="A"] [data-priority-toggle="g"]').click();await flush();assert.deepEqual(posts.at(-1).body.goals,['h']);await accept();assert.equal(document.activeElement.closest('[data-priority-item]')?.dataset.priorityItem,'h');
 $('#goal-board [data-priority-toggle="g"][data-source="A"]').click();await flush();await accept();
 const removeList=$('[data-priority-project="A"] .priority-list'),removeButton=$('[data-priority-project="A"] [data-priority-toggle="h"]'),beforeRemove=posts.length;
 removeList.getBoundingClientRect=()=>({left:0,right:500,top:100,bottom:200});
 for(const row of removeList.children)row.getBoundingClientRect=()=>({left:0,right:500,top:100+removeList.children.indexOf(row)*48,bottom:148+removeList.children.indexOf(row)*48,height:48,width:500});
 dispatch('pointerdown',{...pointer,target:removeButton,clientY:112});dispatch('pointermove',{...pointer,target:removeButton,clientY:180});dispatch('pointerup',{...pointer,target:removeButton,clientY:180});await flush();assert.equal(posts.length,beforeRemove,'a remove button started a reorder');
 $('[data-priority-project="A"] [data-priority-toggle="h"]').click();await flush();assert.deepEqual(posts.at(-1).body.goals,['g']);await accept();assert.equal(document.activeElement.closest('[data-priority-item]')?.dataset.priorityItem,'g');
 $('[data-priority-project="A"] [data-priority-toggle="g"]').click();await flush();assert.deepEqual(posts.at(-1).body.goals,[]);await accept();assert.equal(document.activeElement,$('#priority-title'));
 assert.equal($('[data-priority-project="A"]'),null);await move('/tasks?project=A&view=goals');assert.match($('[data-priority-project="A"]').textContent,/넣은 Goal이 없습니다/);
 $('#goal-board [data-priority-toggle="g"][data-source="A"]').click();await flush();await accept();
 $('[data-priority-project="A"] [data-priority-toggle="g"]').focus();$('[data-priority-project="A"] [data-priority-toggle="g"]').click();await flush();
 assert.equal(document.activeElement===$('#priority-title'),true,'last removal did not focus the title');
 await accept(false);assert.equal(document.activeElement===$('#priority-title'),true,'single-project acknowledgement lost title focus');
 await push();assert.equal(document.activeElement===$('#priority-title'),true,'single-project SSE lost title focus');
 for(const included of [true,false]) {
  const button=$('#goal-board [data-priority-toggle="g"][data-source="A"]');button.focus();
  dispatch('keydown',{target:button,key:'Enter'});button.click();await flush();
  assert.deepEqual(posts.at(-1).body.goals,included?['g']:[]);
  assert.equal(document.activeElement.dataset.goalGroup,'A/g','busy head edit lost its Goal focus');
  await accept();assert.equal(document.activeElement.dataset.goalGroup,'A/g','reply lost the live Goal focus');
  const current=$('#goal-board [data-priority-toggle="g"][data-source="A"]');current.focus();
  goals.find(g=>g.project==='A'&&g.id==='h').title+=' updated';await push();
  assert.equal(document.activeElement===$('#goal-board [data-priority-toggle="g"][data-source="A"]'),true,'SSE lost the enabled head control focus');
 }
 await move('/tasks?view=goals');
 const peerRemove=$('[data-priority-project="B"] [data-priority-toggle="g"]');peerRemove.focus();
 goals.find(g=>g.project==='B'&&g.id==='h').title+=' updated';await push();
 assert.equal(document.activeElement===$('[data-priority-project="B"] [data-priority-toggle="g"]'),true,'SSE replaced the focused panel control with its row');
 $('[data-priority-panel]').click();await flush();
 $('#goal-board [data-priority-toggle="z"][data-source="A"]').click();await flush();
 replies.at(-1)({ok:false,status:400,json:async()=>({project:'A',accepted:false,generation:executionControls.A.generation,error:'closed panel refusal'})});await flush();
 assert.equal($('#page-detail').hidden,true);assert.match($('#toasts').textContent,/closed panel refusal/);assert.doesNotMatch($('#goal-board [data-goal-group="A/z"]').closest('tr').querySelector('[data-col="task"]').textContent,/우선 \d/);
 $('[data-priority-panel]').click();await flush();
 executionControls.B={available:false};await push();assert.match($('[data-priority-project="B"]').textContent,/실행 제어 불가/);
 assert.ok($('[data-priority-project="B"] [data-priority-toggle]').closest('fieldset').hasAttribute('disabled'));assert.equal($('#goal-board [data-priority-toggle][data-source="B"]'),null);
 executionControls.A.available=false;await push();await move('/tasks?project=A&view=goals');assert.match($('[data-priority-project="A"]').textContent,/실행 제어 불가/);assert.equal($('#goal-board [data-priority-toggle="g"][data-source="A"]'),null);
 executionControls.A.available=true;for(const g of goals.filter(g=>g.project==='B'))g.priority=0;await push();
 await move('/tasks?view=goals');assert.equal(all('[data-priority-project]').length,0);assert.match($('#page-detail-body').textContent,/넣은 Goal이 없습니다/);
 for(const t of rows.filter(t=>t.project==='A'))t.execution_control={...executionControls.A};
 for(const view of ['status','graph','goals']) {await move('/tasks?project=A&view='+view);assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'true');assert.equal($('#page-detail').hidden,false);}
 // Every close route uses the same focus rule after the priority panel's inert state is known.
 for(const [width,expanded,close] of [[1200,false,'close'],[1200,false,'back'],[800,false,'close'],[800,false,'back'],[800,false,'detail-back'],[1200,true,'close'],[1200,true,'back']]) {
  $('#stage').bounds={width:1200};$('#page-detail').classList.remove('expanded');run('sizePanels();');
  const opener=$('#goal-board tr[data-task="A/g/ready"]');opener.focus();opener.click();await flush();assert.equal($('#detail').hidden,false);assert.equal($('#page-detail').hidden,true);
  $('#stage').bounds={width};if(expanded)$('#page-detail').classList.add('expanded');
  if(close==='back'){await back(-1);await flush();}else {$(close==='detail-back'?'#detail-back':'#close-detail').click();await flush();}
  assert.equal($('#page-detail').hidden,false);assert.equal($('#detail').hidden,true);
  assert.equal($('#content-wrap').inert,width<900||expanded);
  if(width<900||expanded)assert.equal(document.activeElement,$('#priority-title'));else assert.equal(document.activeElement.dataset.task,'A/g/ready');
 }
 // The right side belongs to whoever opened last: a press takes it away from an open Task detail.
 for(const width of [1200,800]) {
  const openDetail=async()=>{$('#stage').bounds={width:1200};$('#page-detail').classList.remove('expanded');run('sizePanels();');
   const opener=$('#goal-board tr[data-task="A/g/ready"]');opener.focus();opener.click();await flush();
   $('#stage').bounds={width};run('sizePanels();');
   assert.equal($('#detail').hidden,false);};
  assert.equal(storage.get('priorityPanel'),'on');assert.equal($('#page-detail').hidden,false);assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'true');
  // An open detail owns the right side, so the button stops claiming the hidden panel.
  await openDetail();
  assert.equal($('#page-detail').hidden,true);assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'false');assert.equal(storage.get('priorityPanel'),'on');
  $('[data-priority-panel]').click();await flush();
  assert.equal($('#detail').hidden,true);assert.equal($('#page-detail').hidden,false);assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'true');
  assert.equal(storage.get('priorityPanel'),'on');assert.equal(run('location.pathname'),'/tasks');assert.equal(run('state.selected'),'');
  assert.equal(document.activeElement,$('#priority-title'),'the press did not focus the returned panel title at '+width);
  // The same press returns the panel after it had been turned off.
  $('[data-priority-panel]').click();await flush();assert.equal($('#page-detail').hidden,true);assert.equal(storage.get('priorityPanel'),'off');
  await openDetail();await flush();
  assert.equal($('#page-detail').hidden,true);assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'false');
  $('[data-priority-panel]').click();await flush();
  assert.equal($('#detail').hidden,true);assert.equal($('#page-detail').hidden,false);assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'true');
  assert.equal(storage.get('priorityPanel'),'on');assert.equal(run('location.pathname'),'/tasks');assert.equal(document.activeElement,$('#priority-title'));
  // With no detail open the press stays a plain toggle.
  $('[data-priority-panel]').click();await flush();
  assert.equal($('#page-detail').hidden,true);assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'false');assert.equal(storage.get('priorityPanel'),'off');
  $('[data-priority-panel]').click();await flush();
  assert.equal($('#page-detail').hidden,false);assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'true');assert.equal(storage.get('priorityPanel'),'on');
 }
 $('#page-detail').classList.remove('expanded');$('#stage').bounds={width:800};run('sizePanels();');
 $('#page-detail [data-page-back]').click();await flush();assert.equal($('#page-detail').hidden,true);assert.equal(document.activeElement,$('[data-priority-panel]'));assert.equal(storage.get('priorityPanel'),'off');
 $('[data-priority-panel]').click();await flush();
 // These are toolbar measurement inputs, not geometry assertions.
 run('window.innerWidth=390;');$('#filters').bounds={width:390};$('#page-tools').bounds={width:300};run('fitToolbar();');
 assert.equal($('[data-priority-panel]').checkVisibility(),false);$('#page-detail [data-page-close]').click();await flush();assert.equal(document.activeElement,$('#toolbar-more'));assert.equal($('#page-detail').hidden,true);
 run('window.innerWidth=1400;resetToolbar();');$('#filters').bounds={width:1400};$('#stage').bounds={width:1200};
 $('[data-priority-panel]').click();await flush();await move('/projects');assert.equal($('#priority-title'),null);assert.equal($('#page-detail').getAttribute('aria-label'),'상세 분석');assert.equal($('#page-detail .panel-size').getAttribute('aria-label'),'프로젝트 상세 폭');await move('/tasks?view=status');assert.equal($('#page-detail').hidden,false);assert.equal($('[data-priority-panel]').getAttribute('aria-pressed'),'true');
 $('[data-priority-panel]').click();await flush();
 globalThis.fetch=originalFetch;for(const id of Object.keys(executionControls))delete executionControls[id];Object.assign(executionControls,savedControls);goals.splice(0,goals.length,...savedGoals);rows.splice(0,rows.length,...savedRows);run('fetch=priorityFetch;execution=priorityExecution;');
 await move('/tasks?project=A&view=status');
 console.log('PASS priority panel: project groups; head add/remove and independent busy locks; mouse row, mouse/pen handle and icon, Alt reorder; delayed SSE, conflict/refusal/network rollback; cancel/cross-group no write; closed-panel toast; detail-hiding toggle press narrow and wide; task close/back focus, narrow/expanded inert, toolbar fallback, screen memory, unavailable controls');
}
const posts=[];let release;
globalThis.fetch=async(path,options)=>{posts.push({path,body:JSON.parse(options.body)});await new Promise(r=>release=r);return {ok:true,status:200,json:async()=>({project:'A',generation:1000,accepted:true,control:{available:true,generation:1000}})};};
for(const id of ['ready','running']) {
 const button=$(`#board tr[data-task="A/g/${id}"] [data-action="task-execution"]`);button.click();await flush();
 const pending=$(`#board tr[data-task="A/g/${id}"] [data-action="task-execution"]`);
 assert.ok(pending.hasAttribute('disabled'));assert.equal(pending.getAttribute('aria-busy'),'true');assert.equal(pending.textContent,'');
 assert.equal(posts.at(-1).path,'/execution?project=A');assert.equal(posts.at(-1).body.target,'g/'+id);
 assert.equal(posts.at(-1).body.action,id==='ready'?'start':'stop');assert.equal(posts.at(-1).body.scope,'task');
 assert.equal(posts.at(-1).body.expected_generation,1000);release();await flush();
 assert.ok(run('state.selected')==='','command opened row');
}
assert.equal(posts.length,2);
for(const [selected,path,selector] of [
 [false,'/tasks?project=A&view=status','#board tr[data-task="A/g/blocked"]'],
 [true,'/tasks?project=A&view=goals','#goal-board tr[data-task="A/g/blocked"]'],
 [false,'/task/g/blocked?source=A&from=tasks&project=A','#detail-actions']
]) {
 rows[3].execution.selected=selected;await move(path);
 const button=()=>$(selector+' [data-action="task-execution"]');
 assert.ok(button());assert.equal(button().getAttribute('data-app-label'),'다시 시작');assert.equal(button().dataset.icon,'play');
 button().click();await flush();
 assert.deepEqual(posts.at(-1),{path:'/execution?project=A',body:{project:'A',scope:'task',action:'restart',target:'g/blocked',expected_generation:1000}});
 assert.equal(button().getAttribute('aria-busy'),'true');assert.match(button().getAttribute('aria-label'),/다시 시작 요청 중…$/);
 release();await flush();assert.equal(button().getAttribute('aria-busy'),null);
}
$('#close-detail').click();await flush();
{
 const savedRows=structuredClone(rows);
 for(const row of rows.filter(t=>t.status!=='done'))row.execution.selected=true;
 await move('/tasks?project=A&view=goals');
 $('#goal-board tr[data-task="A/g/blocked"] [data-action="task-execution"]').click();await flush();
 bulkIcons($('#project-operations'),'stop');bulkIcons($('#goal-board tr.group'),'stop');
 await move('/tasks?project=A&view=status');
 rows[3].status='ready';rows[3].blocked_reason='';await push();
 assert.equal($('#group-pending [data-group-action]').textContent,'정지');
 const button=()=>$('#board tr[data-task="A/g/blocked"] [data-action="task-execution"]');
 assert.equal(button().getAttribute('aria-busy'),'true');assert.match(button().getAttribute('aria-label'),/다시 시작 요청 중…$/);
 bulkIcons($('#project-operations'),'stop');
 release();await flush();
 assert.equal(button().getAttribute('aria-busy'),null);assert.equal(button().dataset.executionAction,'stop');
 assert.equal($('#group-pending [data-group-action]').textContent,'정지');bulkIcons($('#project-operations'),'stop');
 await move('/tasks?project=A&view=goals');bulkIcons($('#goal-board tr.group'),'stop');
 rows.splice(0,rows.length,...savedRows);
}
console.log('PASS blocked task restart: unselected/selected row and detail send task-scoped source-bound requests, retain busy name until reply; pending restart stays on for bulk toggles and a streamed pending-group move');
await move('/tasks?project=A&view=goals');await flush();headers('#goal-board',['ID','제목','상태','동작']);
bulkIcons($('#goal-board tr.group'));
assert.ok($('#goal-board td[data-col="status"] .badge'));assert.equal($('#goal-board td[data-col="status"] [data-action]'),null);
for(const t of rows.filter(t=>t.status!=='done')) {
 const status=t.execution.active?'running':t.status==='ready'?'pending':t.status, row=$(`#goal-board tr[data-task="A/g/${t.id}"]`);
 assert.equal(row.querySelector('.badge').className,'badge '+status);assert.match(row.getAttribute('aria-label'),new RegExp(V.statusName(status)));
 const detail=document.createElement('div');detail.innerHTML=V.detailFacts(t);
 assert.equal(detail.querySelector('.status-tag').className,'status-tag '+status);assert.equal(detail.querySelector('.status-tag').textContent,V.statusName(status));
}
await move('/tasks?project=A&view=graph');await flush();
const graphHeads=all('.graph-label');assert.ok(graphHeads.length);
for(const head of graphHeads)bulkIcons(head);
for(const t of rows.filter(t=>t.status!=='done')) {
 const status=t.execution.active?'running':t.status==='ready'?'pending':t.status, node=$(`.graph-node[data-task="A/g/${t.id}"]`);
 assert.equal(node.dataset.status,status);assert.equal(node.querySelector('.dot').className,'dot '+status);assert.equal(node.querySelector('.graph-node-status span').textContent,V.statusName(status));
}
const detail=document.createElement('div');detail.innerHTML=V.detailActions(rows[0]);
assert.equal(detail.querySelector('[data-action="task-execution"]').getAttribute('data-app-label'),'일시정지');
const goalDetail=document.createElement('div');goalDetail.innerHTML=V.goalOverview({...goals[0],execution_ui:run("bulkTarget('goal','A','g')")},'');
assert.equal(goalDetail.querySelector('[data-action="bulk-execution"]').textContent,'전체 시작');
{
 const originalRows=structuredClone(rows),originalGoals=structuredClone(goals),originalControls={A:executionControls.A,B:executionControls.B};
 const task=(project,goal,id,seq,status,extra={})=>({...base,project,project_name:project==='A'?'Alpha':'Beta',goal,goal_seq:goal==='g'?7:8,goal_title:'Goal '+goal,id,seq,title:[project,goal,id].join(' '),status,stage:'',round:0,deps:[],waits:[],blocked_reason:'',execution:{selected:false,active:false,stopping:false},...extra});
 const setRows=list=>rows.splice(0,rows.length,...list), setGoals=list=>goals.splice(0,goals.length,...list);
 const goalRow=(project,id,seq,total)=>({project,id,seq,title:'Goal '+id,status:'open',done:0,total,tasks:[]});
 executionControls.A={generation:5,available:true,auto_start:false};
 executionControls.B={generation:5,available:true,auto_start:false};
 // The execution owner sends with the process fetch, so this boundary replaces that one.
 const groupFetch=globalThis.fetch, groupPosts=[];
 let groupReply=null, releaseGroup=null;
 globalThis.fetch=async(path,options={})=>{
  const url=new URL(path,'http://fixture.invalid');
  if(url.pathname!=='/execution')return groupFetch(path,options);
  const body=JSON.parse(options.body);groupPosts.push({source:url.searchParams.get('project'),body});
  if(groupReply){const step=await groupReply(groupPosts.length,body);if(step)return step;}
  const generation=(body.expected_generation||0)+1;
  return {ok:true,status:200,json:async()=>({project:body.project,generation,accepted:true,control:{available:true,generation}})};
 };
 const posts=()=>structuredClone(groupPosts);
 const clearPosts=()=>groupPosts.splice(0);
 const setReply=f=>{groupReply=f;};
 setRows([task('A','g','p1',1,'ready'),task('A','g','p2',2,'pending'),task('A','h','p3',3,'ready'),task('B','g','p1',1,'ready'),
  task('A','g','r1',4,'running',{execution:{selected:true,active:true,stopping:false}}),task('B','g','r1',2,'running',{execution:{selected:true,active:true,stopping:false}})]);
 setGoals([goalRow('A','g',7,3),goalRow('A','h',8,1),goalRow('B','g',7,2)]);
 await move('/tasks?view=status');
 assert.deepEqual(all('#board [data-group-action]').map(n=>n.dataset.groupAction),['running','pending']);
 assert.equal($('#group-blocked [data-group-action]'),null);
 assert.equal($('#group-pending [data-group-action]').textContent,'시작');
 assert.equal($('#group-running [data-group-action]').textContent,'정지');
 document.getElementById('search').value='no such task';document.getElementById('search').oninput();await flush();
 assert.equal(all('#board [data-group-action]').length,0);
 document.getElementById('search').value='';document.getElementById('search').oninput();await flush();
 const startHead=$('#group-pending [data-group-action]');
 startHead.focus();startHead.click();await flush();
 assert.ok($('#confirm-dialog'),'the head click did not open its confirmation');assert.match($('#confirm-dialog').textContent,/시작할 Task 4개/); assert.match($('#confirm-dialog').textContent,/Alpha/);assert.match($('#confirm-dialog').textContent,/Beta/);
 assert.match($('#confirm-dialog').textContent,/필터 밖의 필요한 미완료 선행/);
 assert.equal(run('state.selected'),'','the head click opened a detail');
 $('#confirm-dialog').querySelector('[data-action="confirm-cancel"]').click();await flush();
 assert.equal($('#confirm-dialog'),null);assert.equal(document.activeElement,startHead);assert.deepEqual(posts(),[]);
 startHead.click();await flush();
 dispatch('keydown',{target:$('#confirm-dialog'),key:'Escape'});
 await new Promise(resolve=>setTimeout(resolve,10));await flush();
 assert.equal($('#confirm-dialog'),null);assert.deepEqual(posts(),[]);
 const again=$('#group-pending [data-group-action]');again.click();await flush();
 assert.ok($('#confirm-dialog'),'a second head click did not open its confirmation');
 assert.equal($('#group-pending').dataset.collapsed,'false');assert.equal(run('state.runningChip'),'');
 assert.equal(run('state.selected'),'');assert.deepEqual(posts(),[]);
 assert.equal(again.tag,'button');assert.equal(again.getAttribute('type'),'button');
 assert.equal(again.closest('[data-group]'),null,'the head nested itself inside the fold');
 assert.equal(again.parentElement,$('#group-pending [data-group]').parentElement);
 assert.equal(document.querySelectorAll('#group-pending .status-group-head button button').length,0,'the head nested inside another button');
 // Enter/Space on the focused head belong to the button; the console's own key handlers must not fold.
 for(const key of ['Enter',' '])dispatch('keydown',{target:again,key});
 assert.equal($('#group-pending').dataset.collapsed,'false','a head key folded its group');
 assert.equal(run('state.selected'),'');assert.equal(run('state.runningChip'),'');
 $('#confirm-dialog').querySelector('[data-action="confirm-cancel"]').click();await flush();
 $('#group-pending [data-group]').click();assert.equal($('#group-pending').dataset.collapsed,'true');
 $('#group-pending [data-group-action]').click();await flush();
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.source,p.body.project,p.body.scope,p.body.action,p.body.targets]),
  [['A','A','tasks','start',['g/p1','g/p2','h/p3']],['B','B','tasks','start',['g/p1']]],'the pending head sent another scope or target list');
 assert.equal($('#group-pending').dataset.collapsed,'true','sending changed the fold');
 assert.equal($('#board-result').hidden,false);assert.match($('#board-result').textContent,/시작 4개 중 접수 4/);
 clearPosts();$('#group-running [data-group-action]').click();await flush();
 assert.match($('#confirm-dialog').textContent,/일시정지할 Task 2개/);assert.match($('#confirm-dialog').textContent,/엔진/);
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.source,p.body.scope,p.body.action,p.body.targets]),[['A','tasks','stop',['g/r1']],['B','tasks','stop',['g/r1']]]);
 setRows([task('A','g','chosen',1,'ready',{execution:{selected:true,active:false}}),task('A','g','off',2,'pending')]);
 setGoals([goalRow('A','g',7,2)]);
 await move('/tasks?project=A&view=status');clearPosts();
 assert.equal($('#group-pending [data-group-action]').textContent,'시작');
 $('#group-pending [data-group-action]').click();await flush();
 assert.match($('#confirm-dialog').textContent,/시작할 Task 1개/);
 $('#confirm-dialog [data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.body.action,p.body.targets]),[['start',['g/off']]]);
 assert.equal($('#group-pending [data-group-action]').textContent,'정지','accepted start intent did not toggle the head before SSE');
 setRows([task('A','g','selected-ready',1,'ready',{execution:{selected:true}}),task('A','g','selected-running',2,'running',{execution:{selected:true,active:false}})]);
 await move('/tasks?project=A&view=status');clearPosts();
 assert.equal($('#group-pending [data-group-action]').textContent,'정지');
 $('#group-pending [data-group-action]').click();await flush();
 assert.match($('#confirm-dialog').textContent,/선택을 풀 Task 2개/);
 assert.match($('#confirm-dialog').textContent,/시작한 적 없는 Task는 대기로 돌아가고, 이미 시작했던 Task는 일시정지됩니다/);
 assert.match($('#confirm-dialog').textContent,/엔진과 자동시작은 끄지 않습니다/);
 $('#confirm-dialog [data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.body.scope,p.body.action,p.body.targets]),[['tasks','stop',['g/selected-ready','g/selected-running']]]);
 assert.equal($('#group-pending [data-group-action]').textContent,'시작','accepted stop intent did not toggle the head before SSE');
 setRows([task('A','g','run',1,'running',{execution:{selected:false,active:true,stopping:false}}),task('A','g','held',2,'paused')]);
 await move('/tasks?project=A&view=status');clearPosts();
 $('#group-running [data-group-action]').click();await flush();
 assert.match($('#confirm-dialog').textContent,/일시정지할 Task 1개/);
 $('#confirm-dialog [data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.body.action,p.body.targets]),[['stop',['g/run']]],'a mixed running head must stop only the active row even without selection');
 clearPosts();$('#group-running [data-running-chip="paused"]').click();
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/g/held']);
 const idle=$('#group-running [data-group-action]');assert.ok(idle);assert.ok(!idle.hasAttribute('disabled'),'all paused rows could not be started');
 assert.equal(idle.textContent,'시작');assert.deepEqual(posts(),[]);
 idle.click();await flush();assert.match($('#confirm-dialog').textContent,/시작할 Task 1개/);
 $('#confirm-dialog [data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.body.scope,p.body.action,p.body.targets]),[['tasks','start',['g/held']]]);
 $('#group-running [data-running-chip="paused"]').click();
 assert.equal($('#group-running [data-group-action]').textContent,'정지');
 const kept=$('#group-running [data-group-action]');kept.focus();
 await push();
 const keptAgain=$('#group-running [data-group-action]');
 assert.equal(document.activeElement,keptAgain,'a streamed update lost the head focus');
 assert.equal($('#group-running').dataset.collapsed,'false');
 setRows([task('A','g','run',1,'running',{execution:{selected:true,active:true,stopping:false}}),task('B','g','run',1,'running',{execution:null})]);
 setGoals([goalRow('A','g',7,1),goalRow('B','g',7,1)]);
 executionControls.B={available:false};
 await move('/tasks?view=status');clearPosts();
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/g/run','B/g/run'],'a running row of an unreadable source left the board');
 const mixedHead=$('#group-running [data-group-action]');assert.ok(mixedHead);assert.ok(!mixedHead.hasAttribute('disabled'),'a named blocked target disabled the head');
 mixedHead.click();await flush();
 const mixed=$('#confirm-dialog');assert.match(mixed.textContent,/실행 제어를 사용할 수 없습니다/);assert.match(mixed.textContent,/Beta/);
 assert.equal(mixed.querySelector('[data-action="confirm-ok"]').disabled,true,'the mixed stop list could still be sent');
 assert.deepEqual(posts(),[],'an unreadable source row was sent');
 mixed.querySelector('[data-action="confirm-cancel"]').click();await flush();
 executionControls.B={generation:5,available:true,auto_start:false};
 setRows([task('A','g','u1',1,'ready'),task('A','g','u2',2,'ready'),{...task('B','g','u3',1,'ready'),execution_control:{available:false}}]);
 setGoals([goalRow('A','g',7,2),goalRow('B','g',7,1)]);
 executionControls.B={available:false};
 await move('/tasks?view=status');clearPosts();
 $('#group-pending [data-group-action]').click();await flush();
 const blockedDialog=$('#confirm-dialog');assert.match(blockedDialog.textContent,/실행 제어를 사용할 수 없습니다/);assert.match(blockedDialog.textContent,/Beta/);
 assert.equal(blockedDialog.querySelector('[data-action="confirm-ok"]').disabled,true);
 assert.deepEqual(posts(),[]);
 blockedDialog.querySelector('[data-action="confirm-cancel"]').click();await flush();
 executionControls.B={generation:5,available:false,auto_start:false};
 setRows([task('A','g','normal-off',1,'ready'),task('B','g','unavailable-selected',2,'ready',{execution:{selected:true}})]);
 setGoals([goalRow('A','g',7,1),goalRow('B','g',7,1)]);
 await move('/tasks?view=status');clearPosts();
 assert.equal($('#group-pending [data-group-action]').textContent,'시작');
 $('#group-pending [data-group-action]').click();await flush();
 assert.match($('#confirm-dialog').textContent,/시작할 Task 1개/);
 assert.match($('#confirm-dialog').textContent,/Beta T-2 · 실행 제어를 사용할 수 없습니다/);
 assert.equal($('#confirm-dialog [data-action="confirm-ok"]').disabled,true);
 assert.deepEqual(posts(),[]);
 $('#confirm-dialog [data-action="confirm-cancel"]').click();await flush();
 executionControls.B={generation:5,available:true,auto_start:false};
 setRows([task('A','g','k1',1,'ready'),task('A','theora-compare-t','arm',2,'ready'),task('A','theora-designer','chat',3,'ready')]);
 setGoals([goalRow('A','g',7,1),goalRow('A','theora-compare-t',8,1),goalRow('A','theora-designer',9,1)]);
 await move('/tasks?view=status');clearPosts();
 assert.equal($('#board tr[data-task="A/theora-compare-t/arm"] [data-action="task-execution"]'),null,'a reserved Goal row kept its row button');
 $('#group-pending [data-group-action]').click();await flush();
 assert.match($('#confirm-dialog').textContent,/시작할 Task 1개/);
 assert.doesNotMatch($('#confirm-dialog').textContent,/theora-/);
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>p.body.targets),[['g/k1']],'a reserved Goal target was sent');
 clearPosts();
 setRows([{...task('A','g','c1',1,'ready'),execution_control:{available:false}}]);
 setGoals([goalRow('A','g',7,1)]);
 executionControls.A={available:false};
 await move('/tasks?view=status');
 assert.equal(all('#board [data-group-action]').length,0,'an unavailable board offered a group action');
 executionControls.A={generation:5,available:true,auto_start:false};
 setRows([task('A','g','s1',1,'ready'),task('A','g','s2',2,'ready')]);
 setGoals([goalRow('A','g',7,2)]);
 await move('/tasks?project=A&view=status');clearPosts();
 $('#group-pending [data-group-action]').click();await flush();
 rows.push(task('A','g','s3',3,'ready'));rows.splice(rows.findIndex(t=>t.id==='s2'),1);await push();
 assert.match($('#confirm-dialog').textContent,/시작할 Task 2개/);
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts(),[],'a changed frozen target was sent');
 assert.match($('#board-result').textContent,/보내지 않았습니다/);assert.match($('#board-result').textContent,/T-2/);
 setRows([task('A','g','l1',1,'ready'),task('B','g','l2',2,'ready'),task('B','g','l3',3,'ready'),task('C','g','l4',4,'ready')]);
 setGoals([goalRow('A','g',7,1),goalRow('B','g',7,2),goalRow('C','g',7,1)]);
 projects.push({id:'C',name:'Third',prefix:'TH',path:'/isolated/C',current:false});
 run('state.projects.push({id:"C",name:"Third"});sourceViews.set("C",{project:"C",execution:{available:true,generation:5},tasks:[],goals:[]});');
 executionControls.C={available:true,generation:5};
 await move('/tasks?view=status');clearPosts();
 setReply(n=>n===1?new Promise(resolve=>{releaseGroup=resolve}):{ok:false,status:409,json:async()=>({project:'B',accepted:false,error:'generation changed'})});
 $('#group-pending [data-group-action]').click();await flush();
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.equal(posts().length,1,'more than one target was sent before the first reply');
 const locked=$('#group-pending [data-group-action]');assert.ok(locked.hasAttribute('disabled'));assert.equal(locked.getAttribute('aria-busy'),'true');
 assert.equal(locked.textContent,'시작','a locked head lost its label');
 await push();
 const relocked=$('#group-pending [data-group-action]');
 assert.ok(relocked.hasAttribute('disabled') && relocked.getAttribute('aria-busy')==='true','a repaint released the group lock');
 assert.match(relocked.getAttribute('aria-label'),/요청 중/);
 assert.ok($('#board tr[data-task="B/g/l2"] [data-action="task-execution"]').hasAttribute('disabled'),'an unreached target accepted an individual click');
 $('#board tr[data-task="B/g/l2"] [data-action="task-execution"]').click();$('#group-pending [data-group-action]').click();
 await flush();assert.equal(posts().length,1,'a reserved target was sent twice');assert.equal($('#confirm-dialog'),null);
 releaseGroup({ok:true,status:200,json:async()=>({project:'A',generation:6,accepted:true,control:{available:true,generation:6}})});
 await flush();
 assert.deepEqual(posts().map(p=>p.body.targets),[['g/l1'],['g/l2','g/l3']],'the group did not stop at its first failure');
 assert.match($('#board-result').textContent,/시작 4개 중 접수 1 · 거부 2 · 미전송 1/);
 assert.match($('#board-result').textContent,/generation changed/);
 await move('/tasks?view=goals');await move('/tasks?view=status');
 assert.match($('#board-result').textContent,/거부 2/,'the group result did not survive a view round trip');
 setReply(null);clearPosts();
 const released=$('#board tr[data-task="C/g/l4"] [data-action="task-execution"]');
 assert.ok(!released.hasAttribute('disabled'),'the unsent target kept its reservation');
 released.click();await flush();assert.deepEqual(posts().map(p=>p.body.target),['g/l4']);
 run('state.projects=state.projects.filter(p=>p.id!=="C");sourceViews.delete("C");');projects.pop();delete executionControls.C;
 for(const [status,action,lifecycle] of [['pending','stop','ready'],['running','start','paused']]) {
  const verb=action==='stop'?'정지':'시작',key=`#group-${status} [data-group-action]`,ids=[`${status}-1`,`${status}-2`];
  setRows(ids.map((id,i)=>task('A','g',id,i+1,lifecycle,{execution:{selected:action==='stop',active:false}})));
  setGoals([goalRow('A','g',7,2)]);
  await move('/tasks?project=A&view=status');clearPosts();
  setReply(n=>n===1?new Promise(resolve=>{releaseGroup=resolve}):null);
  assert.equal($(key).textContent,verb);
  $(key).click();await flush();$('#confirm-dialog [data-action="confirm-ok"]').click();await flush();
  assert.equal(posts().length,1);
  for(const redraw of [false,true]) {
   if(redraw)await push();
   const head=$(key);
   assert.ok(head.hasAttribute('disabled'));assert.equal(head.getAttribute('aria-busy'),'true');
   assert.equal(head.textContent,verb);assert.ok(head.getAttribute('title').startsWith(verb+' ·'));
   assert.match(head.getAttribute('aria-label'),new RegExp(verb+' .*요청 중'));
   assert.ok($(`#board tr[data-task="A/g/${ids[1]}"] [data-action="task-execution"]`).hasAttribute('disabled'));
  }
  releaseGroup({ok:true,status:200,json:async()=>({project:'A',generation:10000,accepted:true,control:{available:true,generation:10000}})});await flush();
  assert.deepEqual(posts().map(p=>[p.body.scope,p.body.action,p.body.targets]),[['tasks',action,ids.map(id=>'g/'+id)]]);
  assert.equal($(key).getAttribute('aria-busy'),null);
  assert.equal($(key).textContent,action==='stop'?'시작':'정지','completed bulk intent did not toggle the head before SSE');
  setReply(null);
 }
 setRows([task('A','g','f1',1,'ready'),task('A','h','f2',2,'ready')]);
 setGoals([goalRow('A','g',7,1),goalRow('A','h',8,1)]);
 await move('/tasks?project=A&view=status');clearPosts();
 $('#board [data-column-filter="goal"]').click();$('.column-menu [data-column-value="A/h"]').click();await flush();
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/h/f2']);
 $('#group-pending [data-group-action]').click();await flush();
 assert.match($('#confirm-dialog').textContent,/시작할 Task 1개/);
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.source,p.body.targets]),[['A',['h/f2']]],'the Goal filter sent another column value');
 clearPosts();
 run('state.tableOrders.board.filters.goal.clear();');
 setRows([task('A','g','search-off',1,'ready'),task('A','g','search-hit',2,'ready',{spec:'batch body needle'})]);
 setGoals([goalRow('A','g',7,2)]);await move('/tasks?project=A&view=status');clearPosts();
 document.getElementById('search').value='batch body needle';document.getElementById('search').oninput();await flush();
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/g/search-hit']);
 $('#group-pending [data-group-action]').click();await flush();assert.match($('#confirm-dialog').textContent,/시작할 Task 1개/);
 document.getElementById('search').value='';document.getElementById('search').oninput();await flush();assert.equal(all('#board tr[data-task]').length,2);
 $('#confirm-dialog [data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.body.scope,p.body.action,p.body.targets]),[['tasks','start',['g/search-hit']]],'clearing the search expanded the frozen batch');
 document.getElementById('search').value='batch body needle';document.getElementById('search').oninput();await flush();
 assert.equal($('#group-pending [data-group-action]').textContent,'정지','the searched Task did not retain its accepted intent');
 assert.equal($('#project-operations [data-execution-scope="project"]').dataset.executionAction,'start','project-wide action used only the searched selected Task');
 await move('/tasks?project=A&view=goals&q=batch%20body%20needle');
 const wholeGoal=$('#goal-board [data-execution-scope="goal"]');assert.equal(wholeGoal.dataset.executionAction,'start','Goal-wide action used only the searched selected Task');
 clearPosts();wholeGoal.click();await flush();assert.match($('#confirm-dialog').textContent,/미완료 Task 전체/);
 $('#confirm-dialog [data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.body.scope,p.body.action,p.body.target,p.body.targets]),[['goal','start','g',undefined]]);
 clearPosts();$('#project-operations [data-execution-scope="project"]').click();await flush();$('#confirm-dialog [data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.body.scope,p.body.action,p.body.targets]),[['project','start',undefined]]);
 document.getElementById('search').value='';document.getElementById('search').oninput();await flush();await move('/tasks?project=A&view=status');clearPosts();
 console.log('PASS server-key search freezes the batch before clear; Goal/project whole execution includes unsearched unselected Tasks and sends whole scopes');
 run('const groupPaintExecution=paintExecution;let groupPaints=0;paintExecution=()=>{groupPaints++;groupPaintExecution();};');
 for(const action of ['stop','start'])for(const count of [1,10,54]) {
  const generation=20000+count,ids=Array.from({length:count},(_,i)=>`batch-${action}-${i+1}`);
  executionControls.A={generation,available:true,auto_start:true};
  setRows(ids.map((id,i)=>task('A','g',id,i+1,'ready',{execution:{selected:action==='stop',active:false,generation}})));
  setGoals([goalRow('A','g',7,count)]);
  run('execution=undefined;');await move('/tasks?project=A&view=status');clearPosts();
  if($('#group-pending').dataset.collapsed==='true')$('#group-pending [data-group]').click();
  setReply(()=>new Promise(resolve=>{releaseGroup=resolve}));
  const head=()=>$('#group-pending [data-group-action]');head().focus();head().click();await flush();
  run('groupPaints=0;');$('#confirm-dialog [data-action="confirm-ok"]').click();await flush();
  assert.equal(posts().length,1);assert.deepEqual(posts()[0].body,{project:'A',scope:'tasks',action,targets:ids.map(id=>'g/'+id),expected_generation:generation});
  assert.ok(head().disabled);assert.equal(head().textContent,action==='stop'?'정지':'시작');
  for(const row of all('#board tr[data-task]'))assert.ok(row.querySelector('[data-action="task-execution"]').disabled);
  releaseGroup({ok:true,status:200,json:async()=>({project:'A',generation:generation+1,accepted:true,control:{available:true,generation:generation+1}})});await flush();
  assert.equal(posts().length,1,'Task count increased HTTP round trips');
  assert.ok(run('groupPaints')<=4,'Task count increased execution paints: '+run('groupPaints'));
  assert.match($('#board-result').textContent,new RegExp(`${count}개 중 접수 ${count}`));
  assert.equal(document.activeElement===$('#group-pending [data-group]'),true,'the reply lost the fallback fold focus');
  for(const row of all('#board tr[data-task]'))assert.ok(row.querySelector('[data-action="task-execution"]').disabled,'reply released a row before SSE');
  executionControls.A.generation=generation+1;
  for(const row of rows){row.execution.selected=action==='start';row.execution.generation=generation+1;}
  rows.at(-1).execution.generation=generation;await push();
  const last=()=>$('#board tr[data-task="A/g/'+ids.at(-1)+'"] [data-action="task-execution"]');
  assert.ok(last().disabled,'another row/control generation released a stale row');
  rows.at(-1).execution.generation=generation+1;await push();assert.equal(last().disabled,false);
  setReply(null);
 }
 run('paintExecution=groupPaintExecution;');
 globalThis.fetch=groupFetch;
 rows.splice(0,rows.length,...originalRows);goals.splice(0,goals.length,...originalGoals);executionControls.A=originalControls.A;executionControls.B=originalControls.B;
 await move('/tasks?view=status');
 console.log('PASS status heads: filtered/folded target list, real click/keyboard confirm, cancel/Escape and frozen list, per-project task-list start/stop with 1/10/54 Tasks and at most four execution paints, chip exclusion, reserved/compare Goal exclusion, mixed-source unreadable rows named, unsupported and vanished targets, pre-send lock, partial result across views');
}
await move('/projects');await flush();for(const cell of all('.project-table .bulk-execution'))bulkIcons(cell);
await move('/done?project=A&view=tasks');await flush();headers('.done-table',['Goal','ID','제목','시도','Commit','완료']);
assert.equal($('.done-table td[data-col="id"]').textContent,'T-530');assert.equal($('.done-table .project-origin'),null);
await move('/tasks?view=status');
for(const row of all('#board tr[data-task]')) {
 assert.equal(row.querySelector('.row-project'),null);
 assert.equal(row.querySelector('.goal-number .mono').dataset.tip,'Alpha');
 assert.match(row.getAttribute('aria-label'),/Alpha/);
}
assert.equal(V.taskMatches({...base,title:'needle'},'alpha'),true,'project search removed');

{
 const peer={...base,goal:'peer',goal_seq:42,id:'dep',seq:71,title:'Peer'};
 const root=document.createElement('div');
 for(const [status,field,prefix] of [['pending','deps','선행 대기: '],['ready','waits','파일 대기: ']]) {
  root.innerHTML=V.taskRow({...base,execution:null,status,[field]:['peer/dep','missing/id']},[peer]);
  assert.ok(root.textContent.includes(prefix+'AL-42 T-71, missing/id'));
 }
 root.innerHTML=V.goalGroup({...goals[0],waits_for:[{goal:'peer',seq:42,kind:'dep'},{goal:'missing',seq:99,kind:'touches'}]},false,[{project:'A',id:'peer',seq:42,title:'<img> \"'}]);
 assert.deepEqual(root.querySelectorAll('.goal-wait').map(n=>n.textContent),['선행 AL-42','파일 대기 AL-99']);
 assert.equal(root.querySelector('.goal-wait').getAttribute('title'),'AL-42 | <img> \"');assert.equal(root.querySelector('img'),null);
 assert.equal(root.querySelectorAll('.goal-wait')[1].getAttribute('title'),'AL-99');
}
console.log('PASS Goal wait chips, cross-Goal dep/file wait numbers and missing-reference fallback');
