// Not a layout check.
import assert from 'node:assert/strict';
import {document,run,flush,move,rows,goals,V,executionControls,dispatch,push} from './console_dom_fixture.mjs';
const $=s=>document.querySelector(s), all=s=>document.querySelectorAll(s);
const base={...rows[0],project:'A',project_name:'Alpha',goal:'g',goal_seq:7,goal_title:'Column Goal',execution_control:{contract:1,generation:1000,available:true}};
rows.splice(0,rows.length,...['running','ready','pending','blocked','done','paused'].map((status,i)=>({...base,id:status,seq:530+i,title:'Task '+status,status:status==='running'?'ready':status,stage:status==='running'?'goal_review':'',round:2,deps:status==='pending'?['ready']:[],blocked_reason:status==='blocked'?'needs_input: choose branch\nsecond line':'',execution:{selected:status==='running',active:status==='running',stopping:false}})));
goals.splice(0,goals.length,{project:'A',id:'g',seq:7,title:'Column Goal',status:'open',done:1,total:6,tasks:rows.map(t=>({...t}))});
run(`
 doneRows=null;
 const columnFetch=fetch;
 fetch=async(path,options)=>{
  const response=await columnFetch(path,options),data=await response.json();
  if(new URL(path,location).pathname==='/api/project-board')data.execution={A:{contract:1,generation:1000,available:true,auto_start:false}};
  return {ok:true,status:200,json:async()=>data};
 };
 state.snapshot.execution={contract:1,generation:1000};header(state.snapshot);
`);
executionControls.A={contract:1,generation:1000,available:true,auto_start:false};await move('/tasks?project=A&view=status');await flush();
function headers(selector,labels) {
 assert.deepEqual($(selector).querySelectorAll('thead th').map(n=>(n.querySelector('[data-sort]')?.textContent||n.querySelector('.column-label')?.textContent||n._text).replace(/ [▲▼]$/,'')),labels);
}
headers('#board',['ID','제목','Goal','진행','동작']);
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
 assert.equal(goal.children[0].textContent,'G-7');assert.equal(goal.children[1].textContent,'Column Goal');
 assert.equal(row.querySelector('[data-col="id"]').textContent,'T-'+t.seq);assert.equal(task.children[0].textContent,t.title);
 assert.equal(task.children[0].dataset.tip,t.title);assert.match(row.getAttribute('aria-label'),new RegExp(t.execution.active?'실행 중':t.status==='ready'||t.status==='pending'?'대기':V.statusName(t.status)));
 assert.equal(row.querySelector('.project-origin'),null);assert.ok(!row.textContent.includes('Alpha'));
 const stage=row.querySelector('[data-col="stage"]');assert.equal(stage.querySelector('.badge'),null);
 if(t.execution.active)assert.equal(stage.textContent,'Goal 리뷰 · 시도 0 · 검토 2회차');
 if(t.id==='ready')assert.equal(stage.textContent,'시작 대기');
 if(t.status==='paused'){assert.equal(stage.textContent,'일시정지 · 시작 대기');assert.equal(row.querySelector('.dot'),null);}
 if(t.status==='pending')assert.match(stage.textContent,/선행 대기: T-531/);
 if(t.status==='blocked'){assert.equal(stage.querySelector('.blocked-mark'),null);assert.match(stage.textContent,/choose branch/);assert.doesNotMatch(stage.textContent,/second line/);assert.equal(row.querySelector('[data-action="task-execution"]'),null);continue;}
 const button=row.querySelector('[data-action="task-execution"]');
 assert.equal(button.closest('td').dataset.col,'actions');assert.equal(button.textContent,'');
 assert.equal(button.dataset.icon,t.execution.active?'pause':'play');assert.ok(button.querySelector('svg'));
 assert.match(button.getAttribute('aria-label'),new RegExp('Alpha.*Column Goal.*T-'+t.seq));
 assert.equal(button.getAttribute('title'),null);
}
function bulkIcons(root) {
 for(const action of ['start','stop']) {
  const b=root.querySelector(`[data-action="bulk-execution"][data-execution-action="${action}"]`);
  assert.ok(b);assert.equal(b.textContent,'');assert.ok(b.querySelector('svg'));
  assert.equal(b.dataset.icon,action==='start'?'playall':'pause');
  assert.match(b.getAttribute('aria-label'),action==='start'?/전체 시작/:/전체 일시정지/);
  assert.equal(b.getAttribute('title'),null);
 }
}
bulkIcons($('#project-operations'));
{
 const originalRows=structuredClone(rows), originalGoals=structuredClone(goals);
 rows.push({...base,id:'peer',goal:'peer',goal_seq:12,goal_title:'Zeta <Goal>',seq:99,title:'A title',status:'pending',execution:{active:false}});
 rows.find(t=>t.id==='ready').title='Same';rows.find(t=>t.id==='pending').title='Same';
 goals.push({project:'A',id:'peer',seq:12,title:'Zeta <Goal>',status:'open',total:1,done:0});
 await move('/tasks?project=A&view=status');
 assert.deepEqual(all('#board [data-sort]').map(n=>n.dataset.sort),['id','task','goal']);
 assert.equal($('#board [data-sort="id"]').closest('th').getAttribute('aria-sort'),'ascending');
 const idHandle=$('#board [data-size="id"]'), fittedID=idHandle.getAttribute('aria-valuenow');
 $('#board [data-sort="id"]').focus();$('#board [data-sort="id"]').click();
 assert.equal($('#board [data-size="id"]'),idHandle);assert.equal(idHandle.getAttribute('aria-valuenow'),fittedID);
 assert.equal(document.activeElement,$('#board [data-sort="id"]'));
 $('#board [data-sort="id"]').click();
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/g/paused','A/g/running','A/g/blocked','A/g/pending','A/g/ready','A/peer/peer']);
 $('#board [data-sort="task"]').click();
 assert.deepEqual(all('#board tr[data-task]').slice(-3).map(n=>n.dataset.task),['A/peer/peer','A/g/ready','A/g/pending']);
 $('#board [data-sort="task"]').click();
 assert.deepEqual(all('#board tr[data-task]').slice(-3).map(n=>n.dataset.task),['A/g/ready','A/g/pending','A/peer/peer']);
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
 assert.deepEqual(all('.column-menu [role="option"]').map(n=>n.getAttribute('title')),['G-12 | Zeta <Goal>','G-7 | Column Goal']);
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
 assert.equal($('#goal-board [data-sort="id"]').closest('th').getAttribute('aria-sort'),'ascending');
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
 rows.splice(0,rows.length,...originalRows);goals.splice(0,goals.length,...originalGoals);
 await move('/tasks?project=A&view=status');
}
console.log('PASS board header sorting within groups, numeric Goal and seq ties, display-state order; filter counts/search/multiple selection/keyboard/escape/outside/zero counts/clear; memory across updates/views/details, project reset');
{
 const task={...base,status:'ready',attempt:2,round:3,stage:'',deps:['dep'],waits:[],execution:null};
 for(const [patch,text,control={},engine='running'] of [
  [{status:'done'},''],
  [{goal_stopped:true},'Goal 종료됨 · Goal을 시작하면 진행'],
  [{status:'running'},'멈춤 · 시작하면 이어 감',{mode:'stopped'}],
  [{status:'blocked',blocked_reason:'needs_input: choose\nsecond'},'choose'],
  [{status:'running',stage:'review'},'검토 · 시도 2 · 검토 3회차'],
  [{status:'running'},'단계 대기 · 시도 2 · 검토 3회차'],
  [{status:'pending'},'선행 대기: dep'],
  [{waits:['dep']},'파일 대기: dep'],
  [{},''],
  [{execution:{stopping:true,active:true},waits:['dep'],status:'paused'},'일시정지 중 · 중단·정리 확인 대기'],
  [{execution:{active:true},status:'blocked',stage:'implement'},'구현 · 시도 2 · 검토 3회차'],
  [{execution:{active:true}},'실행 중 · 시도 2 · 검토 3회차'],
  [{execution:{},status:'blocked',waits:['dep'],blocked_reason:'needs_input: choose\nsecond'},'choose'],
  [{execution:{selected:true},status:'paused',waits:['dep']},'파일 대기: dep'],
  [{execution:{},status:'paused'},'일시정지 · 시작 대기'],
  [{execution:{selected:true},status:'paused'},'일시정지 · 실행 대기'],
  [{execution:{selected:true},status:'pending',waits:['dep']},'파일 대기: dep'],
  [{execution:{selected:true},status:'pending'},'실행 대기 · 선행 대기: dep'],
  [{execution:{},status:'pending'},'시작 대기 · 선행 대기: dep'],
  [{execution:{selected:true}},'실행 대기'],
  [{execution:{}},'시작 대기']
 ]) {
  const t={...task,...patch}, hint=V.taskHint(t,[],control,engine), root=document.createElement('div');
  assert.equal(hint,text);root.innerHTML=V.taskRow(t,[],control,engine);assert.equal(root.querySelector('[data-col="stage"]').textContent,text);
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
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/peer/paused','A/g/paused','A/g/blocked','A/peer/file','A/g/ready','A/g/pending']);
 for(const key of ['A/peer/paused','A/g/paused'])assert.equal($('#board tr[data-task="'+key+'"] [data-col="stage"]').textContent,'파일 대기: g/ready');
 assert.equal($('#group-running .count').textContent,'4');assert.deepEqual(all('#counts strong').map(n=>n.textContent),summary);
 $('#group-running [data-running-chip="paused"]').click();assert.equal(all('#board tr[data-task]').length,8);
 $('#group-running [data-running-chip="running"]').focus();$('#group-running [data-running-chip="running"]').click();
 assert.equal(document.activeElement,$('#group-running [data-running-chip="running"]'));
 assert.deepEqual(all('#board tr[data-task]').slice(0,2).map(n=>n.dataset.task),['A/peer/active','A/g/running']);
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
 const savedGoals=structuredClone(goals),savedControl=executionControls.A,originalFetch=globalThis.fetch;
 run('const priorityFetch=fetch,priorityExecution=execution;execution=undefined;fetch=columnFetch;window.innerWidth=1000;window.innerHeight=1000;var requestAnimationFrame=fn=>fn();');
 executionControls.A={contract:1,generation:2000,available:true};
 goals.splice(0,goals.length,...[
  {id:'h',seq:9,priority:1},{id:'g',seq:7,priority:2},{id:'z',seq:4,priority:0},
  {id:'closed',seq:2,priority:0,status:'closed'},{id:'theora-compare-test',seq:3,priority:0}
 ].map(g=>({project:'A',title:'Goal '+g.id,status:'open',total:1,done:0,...g})));
 const posts=[],replies=[],failures=[];
 globalThis.fetch=async(path,options)=>{posts.push({path,body:JSON.parse(options.body)});return new Promise((resolve,reject)=>{replies.push(resolve);failures.push(reject);});};
 const order=()=>all('#goal-priority [data-priority-item]').map(row=>row.dataset.priorityItem);
 const keyAtFocus=async(direction)=>{
  const id=document.activeElement.closest('[data-priority-goal]').dataset.priorityItem;
  dispatch('keydown',{target:document.activeElement,altKey:true,key:direction});await flush();
  assert.equal(document.activeElement.closest('[data-priority-goal]')?.dataset.priorityItem,id,'Alt move lost the focused Goal');
 };
 const key=async(id,direction)=>{$(`[data-priority-item="${id}"]`).focus();await keyAtFocus(direction);};
 const accept=async(pushFirst=true)=>{
  const body=posts.at(-1).body;
  for(const g of goals)g.priority=Math.max(0,body.goals.indexOf(g.id)+1);
  const generation=++executionControls.A.generation;if(pushFirst)await push();
  replies.at(-1)({ok:true,status:200,json:async()=>({project:'A',accepted:true,generation,control:{...executionControls.A}})});await flush();
 };
 await move('/tasks?project=A&view=goals');
 assert.deepEqual(order(),['h','g','','z']);
 assert.match($('#goal-board [data-goal-group="A/g"]').textContent,/우선 2/);
 // Geometry supplies pointer input coordinates only, not layout assertions.
 const list=$('.priority-list');list.getBoundingClientRect=()=>({left:0,right:500,top:100,bottom:400});
 for(const row of list.children)row.getBoundingClientRect=()=>({left:0,right:500,top:100+list.children.indexOf(row)*48,bottom:148+list.children.indexOf(row)*48,height:48,width:500});
 const dragged=$('[data-priority-item="g"]'),pointer={pointerId:40,pointerType:'mouse',button:0,clientX:40};
 dispatch('pointerdown',{...pointer,target:dragged.querySelector('span'),clientY:160});
 dispatch('pointermove',{...pointer,target:dragged,clientY:104});
 dispatch('pointerup',{...pointer,target:dragged,clientY:104});await flush();
 assert.deepEqual(posts[0],{path:'/execution/priority?project=A',body:{project:'A',goals:['g','h'],expected_generation:2000}});
 assert.equal($('#goal-priority fieldset').getAttribute('aria-busy'),'true');
 assert.ok($('#goal-priority fieldset').hasAttribute('disabled'));assert.match($('#goal-priority').textContent,/우선순위 저장 중/);
 await key('g','ArrowDown');assert.equal(posts.length,1,'a busy priority list sent twice');
 await push();assert.equal($('#goal-priority fieldset').getAttribute('aria-busy'),'true');assert.deepEqual(order(),['g','h','','z']);
 await move('/tasks?project=B&view=goals');assert.equal($('#goal-priority fieldset'),null);
 await move('/tasks?project=A&view=goals');assert.equal($('#goal-priority fieldset').getAttribute('aria-busy'),'true');
 await accept(false);assert.deepEqual(order(),['g','h','','z'],'an acknowledgement before SSE reverted the saved order');assert.equal($('#goal-priority fieldset').getAttribute('aria-busy'),'false');
 run('goalBoard();');assert.deepEqual(order(),['g','h','','z'],'a redraw lost the acknowledged order before SSE');
 $('[data-priority-item="z"] .order-handle').focus();await keyAtFocus('ArrowUp');
 assert.deepEqual(posts.at(-1).body.goals,['g','h','z'],'the next edit overwrote the acknowledged reorder');assert.equal(posts.at(-1).body.expected_generation,2001);
 await accept(false);assert.equal(document.activeElement.closest('[data-priority-goal]')?.dataset.priorityItem,'z');
 await keyAtFocus('ArrowUp');assert.deepEqual(posts.at(-1).body.goals,['g','z','h']);await accept(false);
 await keyAtFocus('ArrowDown');assert.deepEqual(posts.at(-1).body.goals,['g','h','z']);await accept(false);
 await keyAtFocus('ArrowDown');assert.deepEqual(posts.at(-1).body.goals,['g','h']);await accept();
 assert.deepEqual(order(),['g','h','','z']);assert.equal(document.activeElement.closest('[data-priority-goal]')?.dataset.priorityItem,'z');
 await key('h','ArrowDown');assert.deepEqual(posts.at(-1).body.goals,['g']);await accept();
 await key('g','ArrowDown');assert.deepEqual(posts.at(-1).body.goals,[]);await accept();
 assert.match($('#goal-priority').textContent,/비어 있으면 전체 최단 순서/);assert.deepEqual(order(),['','z','g','h']);
 await key('z','ArrowUp');assert.deepEqual(posts.at(-1).body.goals,['z']);
 goals.find(g=>g.id==='h').priority=1;executionControls.A.generation=2050;
 replies.at(-1)({ok:false,status:409,json:async()=>({project:'A',accepted:false,generation:2050,error:'generation changed'})});await flush();
 assert.deepEqual(order(),['h','','z','g'],'a conflict did not read the latest server order');
 assert.match($('#goal-priority [role="alert"]').textContent,/generation changed/);
 await key('h','ArrowDown');replies.at(-1)({ok:false,status:400,json:async()=>({project:'A',accepted:false,generation:2050,error:'refused priority'})});await flush();
 assert.deepEqual(order(),['h','','z','g']);assert.match($('#goal-priority [role="alert"]').textContent,/refused priority/);
 await key('h','ArrowDown');failures.at(-1)(new Error('network disconnected'));await flush();
 assert.deepEqual(order(),['h','','z','g']);assert.match($('#goal-priority [role="alert"]').textContent,/network disconnected/);
 const count=posts.length;
 const cancelList=$('.priority-list');cancelList.getBoundingClientRect=()=>({left:0,right:500,top:100,bottom:400});
 for(const row of cancelList.children)row.getBoundingClientRect=()=>({left:0,right:500,top:100+cancelList.children.indexOf(row)*48,bottom:148+cancelList.children.indexOf(row)*48,height:48,width:500});
 const cancelRow=$('[data-priority-item="g"]');
 dispatch('pointerdown',{...pointer,target:cancelRow,clientY:260});dispatch('pointermove',{...pointer,target:cancelRow,clientY:104});
 dispatch('pointercancel',{...pointer,target:cancelRow});await flush();assert.equal(posts.length,count);assert.deepEqual(order(),['h','','z','g']);
 run(`const priorityReadFetch=fetch;let releasePriorityRead;
  fetch=async(path,options)=>{const response=await priorityReadFetch(path,options);if(String(path).startsWith('/api/project-board'))await new Promise(resolve=>releasePriorityRead=resolve);return response;};`);
 await key('h','ArrowDown');failures.at(-1)(new Error('lost reply'));await flush();
 goals.find(g=>g.id==='z').status='closed';await push();
 run('releasePriorityRead();');await flush();
 assert.deepEqual(order(),['h','','g'],'an older failed-write refresh reopened a Goal closed by SSE at the same execution generation');
 goals.find(g=>g.id==='z').status='open';run('fetch=priorityReadFetch;');await push();
 await move('/tasks?view=goals');assert.equal($('#goal-priority fieldset'),null);assert.match($('#goal-board [data-goal-group="A/h"]').textContent,/우선 1/);
 executionControls.A={contract:0};await move('/tasks?project=A&view=goals');assert.equal($('#goal-priority fieldset'),null);
 globalThis.fetch=originalFetch;executionControls.A=savedControl;goals.splice(0,goals.length,...savedGoals);run('fetch=priorityFetch;execution=priorityExecution;');
 await move('/tasks?project=A&view=status');
 console.log('PASS priority board: mouse drop payload, Alt+arrows across divider, empty list, source scope, chips, busy lock through SSE, conflict latest read, refusal rollback, canceled drag without write');
}
const posts=[];let release;
globalThis.fetch=async(path,options)=>{posts.push({path,body:JSON.parse(options.body)});await new Promise(r=>release=r);return {ok:true,status:200,json:async()=>({project:'A',generation:1000,accepted:true,control:{contract:1,generation:1000}})};};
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
run(`state.taskRef='g/running';state.source='B';
 const rowRetryFetch=fetch;let rowRetryRequest=null;
 fetch=async(path,options)=>{if(String(path).startsWith('/task/retry'))rowRetryRequest={path,task:new URLSearchParams(options.body).get('task')};return rowRetryFetch(path,options);};`);
const retry=$('#board tr[data-task="A/g/blocked"] [data-action="retry"]');
assert.equal(retry.textContent,'재시도');assert.ok(retry.classList.contains('small-label'));
retry.click();await flush();const sent=run('rowRetryRequest');assert.equal(new URL(sent.path,'http://fixture.invalid').pathname,'/task/retry');assert.equal(sent.task,'g/blocked');assert.equal(new URL(sent.path,'http://fixture.invalid').searchParams.get('project'),'A');
assert.equal(run('state.taskRef'),'g/running');
assert.match(V.goalTaskRow(rows[3],rows),/data-action="retry"[^>]*data-source="A"/);
assert.match(V.detailActions(rows[3]),/class="small-label" data-action="retry" data-source="A"/);
const selectedBlocked={...rows[3],execution:{selected:true,active:false}};
for(const markup of [V.detailActions(selectedBlocked),V.goalTaskRow(selectedBlocked,rows)]){assert.match(markup,/data-action="retry"/);assert.match(markup,/data-execution-action="stop"/);}
run("state.source=''");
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
assert.ok(goalDetail.querySelector('[data-action="bulk-execution"]').textContent.includes('전체'));
{
 const originalRows=structuredClone(rows),originalGoals=structuredClone(goals),originalControls={A:executionControls.A,B:executionControls.B};
 const task=(project,goal,id,seq,status,extra={})=>({...base,project,project_name:project==='A'?'Alpha':'Beta',goal,goal_seq:goal==='g'?7:8,goal_title:'Goal '+goal,id,seq,title:[project,goal,id].join(' '),status,stage:'',round:0,deps:[],waits:[],blocked_reason:'',execution:{selected:false,active:false,stopping:false},...extra});
 const setRows=list=>rows.splice(0,rows.length,...list), setGoals=list=>goals.splice(0,goals.length,...list);
 const goalRow=(project,id,seq,total)=>({project,id,seq,title:'Goal '+id,status:'open',done:0,total,tasks:[]});
 executionControls.A={contract:1,generation:5,available:true,auto_start:false};
 executionControls.B={contract:1,generation:5,available:true,auto_start:false};
 // The execution owner sends with the process fetch, so this boundary replaces that one.
 const groupFetch=globalThis.fetch, groupPosts=[];
 let groupReply=null, releaseGroup=null;
 globalThis.fetch=async(path,options={})=>{
  const url=new URL(path,'http://fixture.invalid');
  if(url.pathname!=='/execution')return groupFetch(path,options);
  const body=JSON.parse(options.body);groupPosts.push({source:url.searchParams.get('project'),body});
  if(groupReply){const step=await groupReply(groupPosts.length,body);if(step)return step;}
  const generation=(body.expected_generation||0)+1;
  return {ok:true,status:200,json:async()=>({project:body.project,generation,accepted:true,control:{contract:1,generation}})};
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
 assert.deepEqual(posts().map(p=>[p.source,p.body.project,p.body.scope,p.body.action,p.body.target]),
  [['A','A','task','start','g/p1'],['A','A','task','start','g/p2'],['A','A','task','start','h/p3'],['B','B','task','start','g/p1']],'the pending head sent another scope or target list');
 assert.equal($('#group-pending').dataset.collapsed,'true','sending changed the fold');
 assert.equal($('#board-result').hidden,false);assert.match($('#board-result').textContent,/시작 4개 중 접수 4/);
 clearPosts();$('#group-running [data-group-action]').click();await flush();
 assert.match($('#confirm-dialog').textContent,/일시정지할 Task 2개/);assert.match($('#confirm-dialog').textContent,/엔진/);
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.source,p.body.scope,p.body.action,p.body.target]),[['A','task','stop','g/r1'],['B','task','stop','g/r1']]);
 setRows([task('A','g','run',1,'running',{execution:{selected:true,active:true,stopping:false}}),task('A','g','held',2,'paused')]);
 setGoals([goalRow('A','g',7,2)]);
 await move('/tasks?project=A&view=status');clearPosts();
 $('#group-running [data-running-chip="paused"]').click();
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/g/held']);
 const idle=$('#group-running [data-group-action]');assert.ok(idle);assert.ok(idle.hasAttribute('disabled'),'an unselected paused row produced a stop target');
 assert.equal(idle.textContent,'정지','a disabled head lost its label');assert.deepEqual(posts(),[]);
 $('#group-running [data-running-chip="paused"]').click();
 assert.equal($('#group-running [data-group-action]').textContent,'정지');
 const kept=$('#group-running [data-group-action]');kept.focus();
 await push();
 const keptAgain=$('#group-running [data-group-action]');
 assert.equal(document.activeElement,keptAgain,'a streamed update lost the head focus');
 assert.equal($('#group-running').dataset.collapsed,'false');
 setRows([task('A','g','run',1,'running',{execution:{selected:true,active:true,stopping:false}}),task('B','g','run',1,'running')]);
 setGoals([goalRow('A','g',7,1),goalRow('B','g',7,1)]);
 executionControls.B={contract:0};
 await move('/tasks?view=status');clearPosts();
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/g/run','B/g/run'],'a running row of an unreadable source left the board');
 const mixedHead=$('#group-running [data-group-action]');assert.ok(mixedHead);assert.ok(!mixedHead.hasAttribute('disabled'),'a named blocked target disabled the head');
 mixedHead.click();await flush();
 const mixed=$('#confirm-dialog');assert.match(mixed.textContent,/실행 제어를 사용할 수 없습니다/);assert.match(mixed.textContent,/Beta/);
 assert.equal(mixed.querySelector('[data-action="confirm-ok"]').disabled,true,'the mixed stop list could still be sent');
 assert.deepEqual(posts(),[],'an unreadable source row was sent');
 mixed.querySelector('[data-action="confirm-cancel"]').click();await flush();
 executionControls.B={contract:1,generation:5,available:true,auto_start:false};
 setRows([task('A','g','u1',1,'ready'),task('A','g','u2',2,'ready'),{...task('B','g','u3',1,'ready'),execution_control:{contract:0}}]);
 setGoals([goalRow('A','g',7,2),goalRow('B','g',7,1)]);
 executionControls.B={contract:0};
 await move('/tasks?view=status');clearPosts();
 $('#group-pending [data-group-action]').click();await flush();
 const blockedDialog=$('#confirm-dialog');assert.match(blockedDialog.textContent,/실행 제어를 사용할 수 없습니다/);assert.match(blockedDialog.textContent,/Beta/);
 assert.equal(blockedDialog.querySelector('[data-action="confirm-ok"]').disabled,true);
 assert.deepEqual(posts(),[]);
 blockedDialog.querySelector('[data-action="confirm-cancel"]').click();await flush();
 executionControls.B={contract:1,generation:5,available:true,auto_start:false};
 setRows([task('A','g','k1',1,'ready'),task('A','theora-compare-t','arm',2,'ready'),task('A','theora-designer','chat',3,'ready')]);
 setGoals([goalRow('A','g',7,1),goalRow('A','theora-compare-t',8,1),goalRow('A','theora-designer',9,1)]);
 await move('/tasks?view=status');clearPosts();
 assert.equal($('#board tr[data-task="A/theora-compare-t/arm"] [data-action="task-execution"]'),null,'a reserved Goal row kept its row button');
 $('#group-pending [data-group-action]').click();await flush();
 assert.match($('#confirm-dialog').textContent,/시작할 Task 1개/);
 assert.doesNotMatch($('#confirm-dialog').textContent,/theora-/);
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>p.body.target),['g/k1'],'a reserved Goal target was sent');
 clearPosts();
 setRows([{...task('A','g','c1',1,'ready'),execution_control:{contract:0}}]);
 setGoals([goalRow('A','g',7,1)]);
 executionControls.A={contract:0};
 await move('/tasks?view=status');
 assert.equal(all('#board [data-group-action]').length,0,'a contract 0 board offered a group action');
 executionControls.A={contract:1,generation:5,available:true,auto_start:false};
 setRows([task('A','g','s1',1,'ready'),task('A','g','s2',2,'ready')]);
 setGoals([goalRow('A','g',7,2)]);
 await move('/tasks?project=A&view=status');clearPosts();
 $('#group-pending [data-group-action]').click();await flush();
 rows.push(task('A','g','s3',3,'ready'));rows.splice(rows.findIndex(t=>t.id==='s2'),1);await push();
 assert.match($('#confirm-dialog').textContent,/시작할 Task 2개/);
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts(),[],'a changed frozen target was sent');
 assert.match($('#board-result').textContent,/보내지 않았습니다/);assert.match($('#board-result').textContent,/T-2/);
 setRows([task('A','g','l1',1,'ready'),task('A','g','l2',2,'ready'),task('A','g','l3',3,'ready')]);
 setGoals([goalRow('A','g',7,3)]);
 await move('/tasks?project=A&view=status');clearPosts();
 setReply(n=>n===1?new Promise(resolve=>{releaseGroup=resolve}):{ok:false,status:409,json:async()=>({project:'A',accepted:false,error:'generation changed'})});
 $('#group-pending [data-group-action]').click();await flush();
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.equal(posts().length,1,'more than one target was sent before the first reply');
 const locked=$('#group-pending [data-group-action]');assert.ok(locked.hasAttribute('disabled'));assert.equal(locked.getAttribute('aria-busy'),'true');
 assert.equal(locked.textContent,'시작','a locked head lost its label');
 await push();
 const relocked=$('#group-pending [data-group-action]');
 assert.ok(relocked.hasAttribute('disabled') && relocked.getAttribute('aria-busy')==='true','a repaint released the group lock');
 assert.match(relocked.getAttribute('aria-label'),/요청 중/);
 assert.ok($('#board tr[data-task="A/g/l2"] [data-action="task-execution"]').hasAttribute('disabled'),'an unreached target accepted an individual click');
 $('#board tr[data-task="A/g/l2"] [data-action="task-execution"]').click();$('#group-pending [data-group-action]').click();
 await flush();assert.equal(posts().length,1,'a reserved target was sent twice');assert.equal($('#confirm-dialog'),null);
 releaseGroup({ok:true,status:200,json:async()=>({project:'A',generation:6,accepted:true,control:{contract:1,generation:6}})});
 await flush();
 assert.deepEqual(posts().map(p=>p.body.target),['g/l1','g/l2'],'the group did not stop at its first failure');
 assert.match($('#board-result').textContent,/시작 3개 중 접수 1 · 거부 1 · 미전송 1/);
 assert.match($('#board-result').textContent,/generation changed/);
 await move('/tasks?project=A&view=goals');await move('/tasks?project=A&view=status');
 assert.match($('#board-result').textContent,/거부 1/,'the group result did not survive a view round trip');
 setReply(null);clearPosts();
 const released=$('#board tr[data-task="A/g/l3"] [data-action="task-execution"]');
 assert.ok(!released.hasAttribute('disabled'),'the unsent target kept its reservation');
 released.click();await flush();assert.deepEqual(posts().map(p=>p.body.target),['g/l3']);
 setRows([task('A','g','f1',1,'ready'),task('A','h','f2',2,'ready')]);
 setGoals([goalRow('A','g',7,1),goalRow('A','h',8,1)]);
 await move('/tasks?project=A&view=status');clearPosts();
 $('#board [data-column-filter="goal"]').click();$('.column-menu [data-column-value="A/h"]').click();await flush();
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/h/f2']);
 $('#group-pending [data-group-action]').click();await flush();
 assert.match($('#confirm-dialog').textContent,/시작할 Task 1개/);
 $('#confirm-dialog').querySelector('[data-action="confirm-ok"]').click();await flush();
 assert.deepEqual(posts().map(p=>[p.source,p.body.target]),[['A','h/f2']],'the Goal filter sent another column value');
 clearPosts();
 globalThis.fetch=groupFetch;
 rows.splice(0,rows.length,...originalRows);goals.splice(0,goals.length,...originalGoals);executionControls.A=originalControls.A;executionControls.B=originalControls.B;
 await move('/tasks?view=status');
 console.log('PASS status heads: filtered/folded target list, real click/keyboard confirm, cancel/Escape and frozen list, per-project task-scope start/stop, chip exclusion, reserved/compare Goal exclusion, mixed-source unreadable rows named, unsupported and vanished targets, pre-send lock, partial result across views');
}
await move('/projects');await flush();bulkIcons($('.project-table'));
await move('/done?project=A&view=tasks');await flush();headers('.done-table',['Goal','ID','제목','시도','Commit','완료']);
assert.equal($('.done-table td[data-col="id"]').textContent,'T-530');assert.equal($('.done-table .project-origin'),null);
const old=document.createElement('div');old.innerHTML=V.goalTaskRow({...rows[1],execution:null},rows,{mode:'stopped'},'stopped');
assert.equal(old.querySelector('[data-action="run-until"]').closest('td').dataset.col,'actions');
// A regression that hands an unknown run-scope control a button would show it here.
old.innerHTML=V.goalTaskRow({...rows[1],execution:null},rows,null,'running');
assert.equal(old.querySelector('[data-action="run-until"]'),null,'an unknown run-scope control produced an until button');
old.innerHTML=V.goalTaskRow({...rows[1],execution:null},rows,{mode:'stopped'},'running');
assert.ok(old.querySelector('[data-action="run-until"]'),'a ready row with its own run scope lost the until button');
old.innerHTML=V.goalTaskRow({...rows[3],execution:null},rows,null,'running');
assert.equal(old.querySelector('[data-action="run-until"]'),null);
assert.ok(old.querySelector('[data-action="retry"]'));
old.innerHTML=V.taskRow({...rows[0],execution:null},rows,null,'running','Beta');assert.equal(old.querySelector('[data-col="id"] .row-project').textContent,'Beta');
old.innerHTML=V.taskRow({...rows[0],execution:null},rows,{mode:'stopped'},'stopped','');assert.equal(old.querySelector('[data-col="id"] .row-project'),null);
assert.equal(V.taskMatches({...base,title:'needle'},'alpha'),true,'project search removed');
{
 const root=document.createElement('div'),base={...rows[0],project:'A',execution:null,execution_control:null,status:'running',stage:''};
 for(const [mode,engine,scope,stage,held,label] of [
  ['stopped','running',[],'',true,'여기까지 실행'],['running','stopped',[],'implement',true,'여기까지 실행'],
  ['running','running',[],'implement',false,'여기까지만 실행'],['draining','running',[],'implement',false,'여기까지 실행'],
  ['until','running',['g/running'],'',false,'여기까지만 실행'],['until','running',[],'',true,'여기까지로 변경'],
  ['until','running',[],'gate',false,'여기까지로 변경'],['until','running',[],'merge',false,'여기까지로 변경']]) {
  const t={...base,stage},control={mode,scope,target:scope.length?'g/running':''};root.innerHTML='<table><tbody><tr>'+V.taskRow(t,[t],control,engine)+'</tr></tbody></table>';
  assert.equal(root.querySelector('[data-col="stage"]').textContent.includes('멈춤 · 시작하면 이어 감'),held);
  const button=root.querySelector('[data-action="run-until"]');assert.equal(button.getAttribute('aria-label'),label);assert.equal(button.textContent,label);
  assert.equal(button.getAttribute('aria-pressed'),String(scope.length>0));
  assert.match(button.getAttribute('title'),scope.length?/여기까지 실행 중/:label==='여기까지로 변경'?/실행 범위를.*변경/:/실행/);
 }
 for(const t of [{...base,status:'done'},{...base,status:'blocked',blocked_reason:'closed: finished'}])for(const html of [V.taskRow(t,[t]),V.goalTaskRow(t,[t])]){root.innerHTML=html;assert.equal(root.querySelector('[data-action="run-until"]'),null);}
 for(const t of rows){delete t.execution;delete t.execution_control;}
 executionControls.A=null;
 await move('/tasks?project=A&view=status');
 run('state.snapshot.execution=null;state.snapshot.control={mode:"until",scope:["g/running","g/ready"],target:"g/ready"};paintScope();');
 const scoped=all('#board tr.in-scope').map(r=>r.dataset.task);
 assert.deepEqual(new Set(scoped),new Set(['A/g/running','A/g/ready']));
 assert.equal($('#group-paused'),null);
 assert.equal($('#board tr[data-task="A/g/ready"] [data-col="stage"]').textContent,'');
 const until=$('#board tr[data-task="A/g/ready"] [data-action="run-until"]');
 dispatch('pointerover',{target:until});assert.deepEqual(new Set(all('#board tr.scope-preview').map(r=>r.dataset.task)),new Set(['A/g/running','A/g/ready']));
 dispatch('pointerout',{target:until});assert.equal(all('#board tr.scope-preview').length,0);
}
console.log('PASS contract 0 held/active stage hints, stopped/off/running/draining/until labels/title/pressed, ended tasks omit until, actual board in-scope rows');
console.log('PASS board columns: real console.js status/Goal/done headers; separate ID/title; no project row; stage without badge; action-only play/stop; /execution start/stop and busy; bulk icons in tables/toolbar/graph, text in detail; contract 0 until action cell; project search');

{
 const peer={...base,goal:'peer',goal_seq:42,id:'dep',seq:71,title:'Peer'};
 const root=document.createElement('div');
 for(const [status,field,prefix] of [['pending','deps','선행 대기: '],['ready','waits','파일 대기: ']]) {
  root.innerHTML=V.taskRow({...base,execution:null,status,[field]:['peer/dep','missing/id']},[peer]);
  assert.ok(root.textContent.includes(prefix+'G-42 T-71, missing/id'));
 }
 root.innerHTML=V.goalGroup({...goals[0],waits_for:[{goal:'peer',seq:42,kind:'dep'},{goal:'missing',seq:99,kind:'touches'}]},false,[{project:'A',id:'peer',seq:42,title:'<img> \"'}]);
 assert.deepEqual(root.querySelectorAll('.goal-wait').map(n=>n.textContent),['선행 G-42','파일 대기 G-99']);
 assert.equal(root.querySelector('.goal-wait').getAttribute('title'),'G-42 | <img> \"');assert.equal(root.querySelector('img'),null);
 assert.equal(root.querySelectorAll('.goal-wait')[1].getAttribute('title'),'G-99');
}
console.log('PASS Goal wait chips, cross-Goal dep/file wait numbers and missing-reference fallback');
