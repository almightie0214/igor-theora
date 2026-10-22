import assert from 'node:assert/strict';
import {boot,run,flush,move,dispatch,$,document,counts,requests,rows,goals,row,executionControls,setExecutionControls,V,boardRows} from './console_dom_fixture.mjs';

{
 await move('/tasks?view=status');await flush();
 run('sourceViews.get("B").counts.running=1;sourceViews.get("B").tasks[0].status="running"');
 const before=requests.length, control={contract:1,available:true,generation:2,auto_start:false};
 const view={project:'A',execution:control,goals:[{...goals[0],stopped:true}],tasks:[{...rows[0],execution:{selected:true,active:false,stopping:false,state:'waiting',generation:2}}]};
 run('screenRows('+JSON.stringify({...view,goal_tasks:view.tasks})+')');await flush();
 assert.equal(requests.length,before,'applying a command reply triggered another API read');
 assert.equal(run('state.browse.tasks.find(t=>t.project==="A").execution.selected'),true);
 assert.equal(run('state.browse.tasks.find(t=>t.project==="B").title'),'Beta Task');
 assert.equal(run('state.snapshot.execution.generation'),2);
 assert.equal(run('state.browse.execution.A.generation'),2);
 assert.equal(run('state.browse.counts.running'),1,'contract-0 running Task was counted as waiting');
 assert.equal(document.querySelector('tr[data-task="A/g/t"] [data-action="task-execution"]').dataset.executionAction,'stop');
 await move('/tasks?project=B&view=status');await flush();
 const otherReads=requests.length;
 view.execution.generation=3;view.tasks[0].execution.selected=false;
 run('screenRows('+JSON.stringify({...view,goal_tasks:view.tasks})+')');await flush();
 assert.equal(requests.length,otherReads);assert.equal($('project-filter').value,'B');assert.deepEqual(boardRows(),['B/g/t']);
 assert.equal(run('state.snapshot.execution.generation'),3);
 view.execution.generation=2;view.tasks[0].execution.selected=true;
 run('executionUI().accept("A",'+JSON.stringify(view.execution)+')');
 assert.equal(run('state.snapshot.execution.generation'),3,'late reply regressed the stored state');
 console.log('PASS execution reply application: no re-fetch, updated controls/prerequisites and source isolation after navigation, stale generation rejected');
 const foreign=rows[1], prior={...foreign};
 setExecutionControls({B:{...control,generation:3}});
 foreign.status='running';foreign.execution_control=executionControls.B;
 foreign.execution={selected:false,active:true,stopping:true,state:'stopping',generation:3};
 await move('/tasks?project=B&view=status');await flush();
 let stream=run('projectStreams.get("B")');
 assert.equal(stream.path,'/events?project=B','foreign board has no engine event subscription');
 run('state.projects.push({id:"C",name:"third"});state.browse.execution.C={contract:1,generation:0};state.project="";syncPolling()');
 assert.equal(run('projectStreams.get("B")'),run('projectStreams.get("C")'),'visible sources consumed separate permanent browser connections');
 assert.equal(run('projectStreams.get("B").path'),'/events?project=B%2CC');
 run('state.projects=state.projects.filter(p=>p.id!=="C");delete state.browse.execution.C;state.project="B";syncPolling()');
 stream=run('projectStreams.get("B")');
 foreign.status='paused';foreign.execution={...foreign.execution,active:false,stopping:false,state:'paused'};
 await stream.handlers.rows({data:JSON.stringify({project:'B',tasks:[foreign],goal_tasks:[foreign],counts:counts()})});await flush();
 assert.match($('content').textContent,/일시정지/);
 assert.equal(document.querySelector('tr[data-task="B/g/t"] [data-action="task-execution"]').hasAttribute('disabled'),false);
 document.hidden=true;dispatch('visibilitychange',{});assert.equal(stream.closed,true);
 document.hidden=false;dispatch('visibilitychange',{});await flush();
 const visible=run('projectStreams.get("B")');assert.notEqual(visible,stream);
 await move('/tasks?project=A&view=status');await flush();assert.equal(visible.closed,true);
 await move('/task/g/t?source=B&from=tasks&project=A&view=status');await flush();
 const detail=run('projectStreams.get("B")');assert.ok(detail,'foreign detail under an own-project filter lost its stream');
 $('close-detail').onclick();assert.equal(detail.closed,true,'closed detail retained its engine connection');
 for(const key of Object.keys(foreign))delete foreign[key];Object.assign(foreign,prior);setExecutionControls({});
 console.log('PASS foreign execution SSE: completion from engine event; only visible sources/detail subscribed; hidden, source navigation and detail close release connections');
 // A clicked Task button keeps its place and label until the row that draws it reaches the reply.
 rows[0].execution={selected:false,active:false,stopping:false,state:'unselected',generation:2};
 executionControls.A={contract:1,available:true,generation:2,auto_start:false};
 await move('/tasks?project=A&view=status');await flush();
 const originalFetch=globalThis.fetch;let releaseReply,replyBody=null,sentPath='';
 globalThis.fetch=async(path)=>{sentPath=path;await new Promise(resolve=>{releaseReply=resolve;});return {ok:true,status:200,json:async()=>structuredClone(replyBody)};};
 const waitingTask=()=>{
  const cell=$('#board tr[data-task="A/g/t"] .task-execution');
  assert.ok(cell,'missing Task button cell');assert.equal(cell.querySelector('small'),null,'a waiting button pushed its neighbours');
  const b=cell.querySelector('[data-action="task-execution"]');
  assert.equal(b.dataset.executionAction,'start','the button left its clicked action while waiting');
  assert.equal(b.dataset.icon,'spinner');assert.ok(b.querySelector('svg[data-icon="spinner"]'));
  assert.ok(b.hasAttribute('disabled'));assert.equal(b.getAttribute('aria-busy'),'true');
  assert.equal(b.getAttribute('aria-label').split(' · ').at(-1),'시작 요청 중…');
 };
 try {
  assert.equal($('#board tr[data-task="A/g/t"] [data-action="task-execution"]').dataset.executionAction,'start');
  $('#board tr[data-task="A/g/t"] [data-action="task-execution"]').click();await flush();
  assert.equal(new URL(sentPath,'http://fixture.invalid').pathname,'/execution');
  waitingTask();
  replyBody={project:'A',generation:3,accepted:true,control:{contract:1,generation:3,available:true}};
  releaseReply();await flush();
  waitingTask();
  const stale=[{...rows[0],execution:{selected:false,active:false,stopping:false,state:'unselected',generation:2}}];
  run('screenRows('+JSON.stringify({project:'A',execution:{contract:1,available:true,generation:3,auto_start:false},counts:counts(),tasks:stale,goal_tasks:stale})+')');await flush();
  waitingTask();
  const reached=[{...rows[0],execution:{selected:true,active:false,stopping:false,state:'waiting',generation:3}}];
  run('screenRows('+JSON.stringify({project:'A',execution:{contract:1,available:true,generation:3,auto_start:false},counts:counts(),tasks:reached,goal_tasks:reached})+')');await flush();
  const selected=$('#board tr[data-task="A/g/t"] [data-action="task-execution"]');
  assert.equal(selected.dataset.executionAction,'stop');assert.equal(selected.hasAttribute('disabled'),false);assert.equal(selected.getAttribute('aria-busy'),null);
 } finally {globalThis.fetch=originalFetch;}
 // The labelled form keeps the clicked label; the accessible name says the request is in flight.
 const labelRoot=document.createElement('div');
 labelRoot.innerHTML=V.taskExecution({...rows[0],execution_control:{...executionControls.A},execution_busy:true,execution_pending:'stop'});
 const labelled=labelRoot.querySelector('[data-action="task-execution"]');
 assert.equal(labelled.textContent,'일시정지');assert.equal(labelled.getAttribute('data-app-label'),'일시정지');
 assert.equal(labelled.getAttribute('aria-label').split(' · ').at(-1),'일시정지 요청 중…');
 assert.equal(labelRoot.querySelector('small'),null);
 // Goal/project pairs keep their original text too, and only the clicked action is busy.
 const bulk={execution_control:{contract:1,available:true,generation:3,auto_start:false},execution_scope:'goal',execution_key:'A/g/@goal',execution_name:'Alpha · G-1',execution_busy:true,execution_pending:'stop'};
 for(const [auto,compact] of [[false,false],[false,true]]) {
  labelRoot.innerHTML=V.bulkExecution(bulk,auto,compact);
  for(const [action,text] of [['start','전체 시작'],['stop','전체 일시정지']]) {
   const b=labelRoot.querySelector(`[data-execution-action="${action}"]`);
   assert.equal(b.getAttribute('data-app-label'),text,'a bulk request replaced its label');
   if(compact){assert.equal(b.textContent,'');assert.equal(b.dataset.icon,action==='stop'?'spinner':'playall');}
   else assert.equal(b.textContent,text);
   if(action==='stop'){assert.equal(b.getAttribute('aria-busy'),'true');assert.equal(b.getAttribute('aria-label').split(' · ').at(-1),'전체 일시정지 요청 중…');}
   else assert.equal(b.getAttribute('aria-busy'),null);
  }
 }
 delete rows[0].execution;setExecutionControls({});
 console.log('PASS Task button waiting: clicked action, disabled, aria-busy and spinner with no side note before and after the reply, stop once the row reaches it; the label form keeps its text and names the request');
 boot('http://fixture.invalid/tasks');await flush();
}
