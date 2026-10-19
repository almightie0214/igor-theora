// Shipped controller and views in the isolated DOM/API fixture; not a layout check.
import assert from 'node:assert/strict';
import {document,run,flush,move,rows,goals,V,executionControls,dispatch,push} from './console_project_route_test.mjs';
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
 assert.deepEqual($(selector).querySelectorAll('thead th').map(n=>(n.querySelector('[data-sort]')?.textContent||n._text).replace(/ [▲▼]$/,'')),labels);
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
// Sort within fixed groups; independent screen state, numeric Goal order and seq ties.
{
 const originalRows=structuredClone(rows), originalGoals=structuredClone(goals);
 rows.push({...base,id:'peer',goal:'peer',goal_seq:12,goal_title:'Zeta <Goal>',seq:99,title:'A title',status:'pending',execution:{active:false}});
 rows.find(t=>t.id==='ready').title='Same';rows.find(t=>t.id==='pending').title='Same';
 goals.push({project:'A',id:'peer',seq:12,title:'Zeta <Goal>',status:'open',total:1,done:0});
 await move('/tasks?project=A&view=status');
 assert.deepEqual(all('#board [data-sort]').map(n=>n.dataset.sort),['id','task','goal','stage']);
 assert.equal($('#board [data-sort="id"]').closest('th').getAttribute('aria-sort'),'ascending');
 const idHandle=$('#board [data-size="id"]'), fittedID=idHandle.getAttribute('aria-valuenow');
 $('#board [data-sort="id"]').focus();$('#board [data-sort="id"]').click();
 assert.equal($('#board [data-size="id"]'),idHandle);assert.equal(idHandle.getAttribute('aria-valuenow'),fittedID);
 assert.equal(document.activeElement,$('#board [data-sort="id"]'));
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
 // Removing a selected value in a streamed update retains its label and zero count.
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
 // A selected value can itself produce an empty result; the clear action still works.
 $('#goal-board [data-column-filter]').click();$('.column-menu [data-column-value="paused"]').click();
 rows.find(t=>t.id==='paused').status='ready';await move('/tasks?project=A&view=goals');assert.match($('#goal-empty').textContent,/일치하는 Task가 없습니다/);
 $('#goal-empty [data-clear-filter]').click();await flush();assert.equal(all('#goal-board tr[data-task]').length,6);
 document.getElementById('project-filter').value='B';document.getElementById('project-filter').onchange();await flush();
 assert.equal(run('state.tableOrders.goals.sort'),'id');assert.equal(run('state.tableOrders.goals.filters.status.size'),0);assert.equal(run('state.tableOrders.board.sort'),'id');
 rows.splice(0,rows.length,...originalRows);goals.splice(0,goals.length,...originalGoals);
 await move('/tasks?project=A&view=status');
}
console.log('PASS board header sorting within groups, numeric Goal and seq ties, display-state order; filter counts/search/multiple selection/keyboard/escape/outside/zero counts/clear; memory across updates/views/details, project reset');
// Progress categories share the exact hint branches; sentences must not change.
{
 const task={...base,status:'ready',attempt:2,round:3,stage:'',deps:['dep'],waits:[],execution:null};
 for(const [patch,value,text,control={},engine='running'] of [
  [{status:'done'},'없음',''],
  [{goal_stopped:true},'Goal 종료됨','Goal 종료됨 · Goal을 시작하면 진행'],
  [{status:'running'},'멈춤','멈춤 · 시작하면 이어 감',{mode:'stopped'}],
  [{status:'blocked',blocked_reason:'needs_input: choose\nsecond'},'막힘','choose'],
  [{status:'running',stage:'review'},'검토','검토 · 시도 2 · 검토 3회차'],
  [{status:'running'},'단계 대기','단계 대기 · 시도 2 · 검토 3회차'],
  [{status:'pending'},'선행 대기','선행 대기: dep'],
  [{waits:['dep']},'파일 대기','파일 대기: dep'],
  [{},'없음',''],
  [{execution:{stopping:true,active:true},waits:['dep'],status:'paused'},'일시정지 중','일시정지 중 · 중단·정리 확인 대기'],
  [{execution:{active:true},status:'blocked',stage:'implement'},'구현','구현 · 시도 2 · 검토 3회차'],
  [{execution:{active:true}},'실행 중','실행 중 · 시도 2 · 검토 3회차'],
  [{execution:{},status:'blocked',waits:['dep'],blocked_reason:'needs_input: choose\nsecond'},'막힘','choose'],
  [{execution:{selected:true},status:'paused',waits:['dep']},'일시정지','파일 대기: dep'],
  [{execution:{},status:'paused'},'일시정지','일시정지 · 시작 대기'],
  [{execution:{selected:true},status:'paused'},'일시정지','일시정지 · 실행 대기'],
  [{execution:{selected:true},status:'pending',waits:['dep']},'파일 대기','파일 대기: dep'],
  [{execution:{selected:true},status:'pending'},'선행 대기','실행 대기 · 선행 대기: dep'],
  [{execution:{},status:'pending'},'선행 대기','시작 대기 · 선행 대기: dep'],
  [{execution:{selected:true}},'실행 대기','실행 대기'],
  [{execution:{}},'시작 대기','시작 대기']
 ]) {
  const t={...task,...patch}, progress=V.taskProgress(t,[],control,engine), root=document.createElement('div');
  assert.deepEqual(progress,{value,text});root.innerHTML=V.taskRow(t,[],control,engine);assert.equal(root.querySelector('[data-col="stage"]').textContent,text);
 }
 const originalRows=structuredClone(rows),originalGoals=structuredClone(goals);
 rows.find(t=>t.status==='paused').waits=['g/ready'];
 const stages=Object.entries(V.stageNames);
 rows.push(...stages.map(([stage],i)=>({...base,goal:'peer',goal_seq:12,id:stage,seq:100+stages.length-i,status:'ready',stage,execution:{active:true}})),
  {...base,goal:'peer',goal_seq:12,id:'stop',seq:10,status:'running',execution:{stopping:true}},
  {...base,goal:'peer',goal_seq:12,id:'extra',seq:11,status:'running',stage:'추가 단계',execution:{active:true}},
  {...base,goal:'peer',goal_seq:12,id:'active',seq:18,status:'running',stage:'',execution:{active:true}},
  {...base,goal:'peer',goal_seq:12,id:'held',seq:19,status:'running',stage:'',execution:null},
  {...base,goal:'peer',goal_seq:12,id:'paused',seq:12,status:'paused',waits:['g/ready'],execution:{}},
  {...base,goal:'peer',goal_seq:12,id:'file',seq:13,status:'ready',waits:['g/ready'],execution:{}},
  {...base,goal:'peer',goal_seq:12,id:'empty',seq:14,status:'ready',execution:null});
 goals.push({project:'A',id:'peer',seq:12,title:'Peer Goal',status:'open',total:stages.length+7,done:0});
 await move('/tasks?project=A&view=status');
 assert.deepEqual(all('#board [data-column-filter]').map(n=>n.dataset.columnFilter),['goal','stage']);
 $('#board [data-sort="stage"]').click();assert.equal($('#board th[data-col="stage"]').getAttribute('aria-sort'),'ascending');
 const stageOrder=['prepare','implement','capture','gate','review','merge','goal_review','release','brief','design','design_review','curate','maestro','extra','retro'];
 const stageLabels=['준비','구현','후보 기록','Gate','검토','병합','Goal 리뷰','배포','보고','설계','설계 검토','정리','조율','추가 단계','회고'];
 const ascending=[...stageOrder.flatMap(stage=>['A/peer/'+stage,...(stage==='goal_review'?['A/g/running']:[])]),'A/peer/active','A/peer/stop','A/peer/paused','A/g/paused','A/peer/held','A/g/blocked','A/peer/file','A/g/pending','A/g/ready','A/peer/empty'];
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),ascending);
 $('#board [data-sort="stage"]').click();assert.equal($('#board th[data-col="stage"]').getAttribute('aria-sort'),'descending');
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/peer/held','A/peer/paused','A/g/paused','A/peer/stop','A/peer/active',...stageOrder.slice().reverse().flatMap(stage=>['A/peer/'+stage,...(stage==='goal_review'?['A/g/running']:[])]),'A/g/blocked','A/peer/empty','A/g/ready','A/g/pending','A/peer/file']);
 $('#board [data-column-filter="stage"]').click();
 assert.equal($('.column-menu [data-column-value="없음"] [data-user]').textContent,'(없음)');assert.equal($('.column-menu [data-column-value="일시정지"] small').textContent,'2');
 assert.equal($('.column-menu input'),null);
 const stageList=$('.column-menu [role="listbox"]');assert.equal(document.activeElement,stageList);
 assert.deepEqual(all('.column-menu .column-group').map(n=>n.textContent),['실행','멈춤','대기']);
 assert.deepEqual(all('.column-menu [role="option"]').map(n=>n.dataset.columnValue),[...stageLabels,'실행 중','단계 대기','일시정지 중','일시정지','멈춤','막힘','Goal 종료됨','파일 대기','선행 대기','실행 대기','시작 대기','없음']);
 const emptyStage=$('.column-menu [data-column-value="Goal 종료됨"]');assert.ok(emptyStage.classList.contains('zero'));assert.equal(emptyStage.getAttribute('aria-disabled'),null);emptyStage.click();assert.match($('#board-empty').textContent,/일치하는 Task가 없습니다/);assert.equal(document.activeElement,stageList);$('.column-menu [data-column-value="Goal 종료됨"]').click();
 for(let i=0;i<stageLabels.length+2;i++)dispatch('keydown',{target:stageList,key:'ArrowDown'});
 assert.equal(stageList.getAttribute('aria-activedescendant'),$('.column-menu [data-column-value="일시정지 중"]').id);
 dispatch('keydown',{target:stageList,key:'Enter'});assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/peer/stop']);
 dispatch('keydown',{target:stageList,key:' '});assert.equal(all('#board tr[data-task]').length,ascending.length);
 $('.column-menu [data-column-value="일시정지"]').click();
 assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/peer/paused','A/g/paused']);
 for(const row of all('#board tr[data-task]'))assert.equal(row.querySelector('[data-col="stage"]').textContent,'파일 대기: g/ready');
 assert.match($('#board [data-column-filter="stage"]').getAttribute('aria-label'),/1개 선택/);assert.equal($('#board [data-column-filter="goal"]').getAttribute('aria-pressed'),'false');
 dispatch('keydown',{target:stageList,key:'Escape'});assert.equal(document.activeElement,$('#board [data-column-filter="stage"]'));
 $('#board [data-column-filter="goal"]').click();
 assert.deepEqual(all('.column-menu [role="option"]').map(n=>[n.dataset.columnValue,n.querySelector('small').textContent]),[['A/peer','1'],['A/g','1']]);
 $('.column-menu [data-column-value="A/g"]').click();assert.deepEqual(all('#board tr[data-task]').map(n=>n.dataset.task),['A/g/paused']);
 // Opening the other column keeps both filters and excludes only its own choices from counts.
 $('#board [data-column-filter="stage"]').click();assert.equal(document.activeElement,$('.column-menu [role="listbox"]'));
 assert.equal($('.column-menu [data-column-value="일시정지"] small').textContent,'1');assert.equal($('.column-menu [data-column-value="Goal 리뷰"] small').textContent,'1');assert.equal($('.column-menu [data-column-value="배포"]'),null);
 $('.column-menu [data-column-clear]').click();assert.equal(all('#board tr[data-task]').length,5);assert.equal($('#board [data-column-filter="goal"]').getAttribute('aria-pressed'),'true');assert.equal($('#board [data-column-filter="stage"]').getAttribute('aria-pressed'),'false');
 $('.column-menu [data-column-value="일시정지"]').click();
 rows.find(t=>t.id==='paused'&&t.goal==='g').status='ready';await push();
 assert.equal($('.column-menu [data-column-value="일시정지"] small').textContent,'0');assert.equal($('.column-menu [data-column-value="일시정지"]').getAttribute('aria-selected'),'true');assert.match($('#board-empty').textContent,/일치하는 Task가 없습니다/);
 dispatch('keydown',{target:$('.column-menu [role="listbox"]'),key:'Escape'});$('#board-empty [data-clear-filter]').click();await flush();
 assert.equal(run('state.tableOrders.board.filters.stage.size'),0);assert.equal(run('state.tableOrders.board.filters.goal.size'),0);
 rows.splice(0,rows.length,...originalRows);goals.splice(0,goals.length,...originalGoals);await move('/tasks?project=A&view=status');
}
console.log('PASS progress values and unchanged hints, attempt-flow/other/unknown stage sort order and stopped order, fixed grouped lists/list focus/zero-option selection, paused with file waits, (none), Goal+progress cross-filter counts, column-specific clear/focus and selected zero counts');
// Exercise the real delegated handlers and execution request ownership, including busy UI.
const posts=[];let release;
globalThis.fetch=async(path,options)=>{posts.push({path,body:JSON.parse(options.body)});await new Promise(r=>release=r);return {ok:true,json:async()=>({project:'A',generation:1000,control:{contract:1,generation:1000}})};};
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
// Row retry uses its own local reference, not an unrelated selected foreign detail.
run(`state.taskRef='g/running';state.source='B';
 const rowRetryFetch=fetch;let rowRetryRequest=null;
 fetch=async(path,options)=>{if(String(path).startsWith('/task/retry'))rowRetryRequest={path,task:new URLSearchParams(options.body).get('task')};return rowRetryFetch(path,options);};`);
const retry=$('#board tr[data-task="A/g/blocked"] [data-action="retry"]');
assert.equal(retry.textContent,'재시도');assert.ok(retry.classList.contains('small-label'));
retry.click();await flush();const sent=run('rowRetryRequest');assert.equal(new URL(sent.path,'http://fixture.invalid').pathname,'/task/retry');assert.equal(sent.task,'g/blocked');assert.equal(new URL(sent.path,'http://fixture.invalid').searchParams.get('project'),'A');
assert.equal(run('state.taskRef'),'g/running');
assert.doesNotMatch(V.goalTaskRow({...rows[3],readonly:true},rows),/data-action="retry"/);
assert.match(V.detailActions(rows[3]),/class="small-label" data-action="retry"/);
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
await move('/projects');await flush();bulkIcons($('.project-table'));
await move('/done?project=A&view=tasks');await flush();headers('.done-table',['Goal','ID','제목','시도','Commit','완료']);
assert.equal($('.done-table td[data-col="id"]').textContent,'T-530');assert.equal($('.done-table .project-origin'),null);
const old=document.createElement('div');old.innerHTML=V.goalTaskRow({...rows[1],execution:null},rows,{mode:'stopped'},'stopped');
assert.equal(old.querySelector('[data-action="run-until"]').closest('td').dataset.col,'actions');
assert.equal(V.taskMatches({...base,title:'needle'},'alpha'),true,'project search removed');
// Contract 0 remains live: held progress, until labels/state and scope classes.
{
 const root=document.createElement('div'),base={...rows[0],project:'A',execution:null,execution_control:null,status:'running',stage:'',readonly:false};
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

// Direct cross-Goal references and file blockers use display numbers, missing refs stay literal.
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
