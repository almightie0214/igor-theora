// Shipped controller and views in the isolated DOM/API fixture; not a layout check.
import assert from 'node:assert/strict';
import {document,run,flush,move,rows,goals,V,executionControls,dispatch} from './console_project_route_test.mjs';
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
 assert.deepEqual($(selector).querySelectorAll('thead th').map(n=>(n.querySelector('[data-done-sort]')?.textContent||n._text).replace(/ [▲▼]$/,'')),labels);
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
