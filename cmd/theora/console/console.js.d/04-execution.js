Object.assign(state,{projectsHTML:'',groupBusy:new Map(),groupResult:null});
let execution;
function executionUI() {
 return execution??=E.create({paint:paintExecution});
}
function acceptExecution(source,control) {
 return !control?.available || executionUI().accept(source,control);
}
function executionTask(task,control=task.execution_control) {
 if(!task.execution)return task;
 return executionUI().decorate({...task,execution_control:control});
}
function bulkTarget(scope,source,goal='',control=state.browse?.execution?.[source]) {
 if(!source || !control?.available || scope==='goal' && goal.startsWith('theora-'))return;
 const project=state.projects.find(p=>p.id===source);
 const title=boardData()?.goals?.find(g=>g.project===source && g.id===goal);
 const rows=(sourceViews.get(source)?.tasks||[]).filter(row=>!groupExcluded(row) && (scope!=='goal' || row.goal===goal)).map(row=>executionTask({...row,project:source,execution_control:control}));
 const next=rows.length && rows.every(groupOn)?'stop':'start';
 return executionUI().decorate({project:source,goal,execution_scope:scope,execution_control:control,execution_next:next,execution_name:[project?.name||source,scope==='goal'?V.goalLabel(title||{id:goal,title:goal},true):t('프로젝트')].join(' · ')});
}
function projectOperations() {
 const box=$('project-operations'), p=state.projects.find(p=>p.id===state.project);
 const html=screen==='tasks' && p?V.bulkExecution(bulkTarget('project',p.id),true,true):'';
 box.hidden=!html;
 if(box.innerHTML!==html){const focus=document.activeElement?.dataset.executionKey;box.innerHTML=html;if(focus)focusExecution(box,focus);}
}
function paintProjects() {
 const d=boardData(), data={...d,projects:d.projects.map(p=>({...p,execution_ui:bulkTarget('project',p.id)}))};
 const goalCount=d.goals.filter(g=>!['done','closed'].includes(g.status)).length+Object.values(d.finished||{}).reduce((n,f)=>n+(f?.goals||0),0);
 $('page-summary').textContent=t('프로젝트 {0} · Goal {1} · 실행 {2} · 대기 {3}',state.projects.length,goalCount,d.counts.running,d.counts.pending+d.counts.ready);
 const html=V.projects(data);
 // Row more menus are applied after render. Compare the source, not that processed DOM.
 if(state.projectsHTML===html && $('content').querySelector('.project-table'))return;
 const focus=document.activeElement?.dataset.executionKey;
 state.projectsHTML=html;$('content').innerHTML=html;if(focus)focusExecution($('content'),focus);
}
function paintExecution() {
 if(screen==='tasks'){board();projectOperations();}
 if(screen==='projects')paintProjects();
 if(state.task && $('detail-facts'))taskFacts(state.task);
 paintGoal();
}
async function commandExecution(target,action) {
 const origin=addressKey, result=await executionUI().command(target,action);
 if(result.error)fail(Object.assign(result.error,{address:origin}));
}
async function bulkCommand(button) {
 const {executionScope:scope,executionSource:source,target:goal}=button.dataset;
 const control=button.closest('#goal-data')?state.task?.execution_control:state.browse?.execution?.[source];
 const target=bulkTarget(scope,source,goal,control);
 if(target)await commandExecution(target,button.dataset.executionAction);
}
function bulkSentence(button) {
 const scope=button.dataset.executionScope, source=button.dataset.executionSource, goal=button.dataset.target||'', action=button.dataset.executionAction;
 const project=state.projects.find(p=>p.id===source);
 const goalRow=boardData()?.goals?.find(g=>(g.project||source)===source && g.id===goal);
 const name=scope==='goal'?(goalRow?.title||goal):(project?.name||source);
 const verb=action==='stop'?t('일시정지'):t('시작');
 const extra=action==='start'?t(' 필요한 미완료 선행 Task도 함께 시작합니다.'):scope==='project'?t(' 자동시작도 꺼집니다.'):'';
 return t('{0} 의 미완료 Task 전체를 {1}할까요?{2}',name,verb,extra);
}
function askBulk(button) {
 if($('confirm-dialog'))return;
 const dialog=document.createElement('dialog');dialog.id='confirm-dialog';
 const verb=button.dataset.executionAction==='stop'?t('일시정지'):t('시작');
 dialog.innerHTML=V.dialogShell({title:verb,note:bulkSentence(button),confirm:verb,cancelAction:'confirm-cancel',confirmAction:'confirm-ok'});
 dialog.dataset.scope=button.dataset.executionScope;dialog.dataset.source=button.dataset.executionSource;dialog.dataset.goal=button.dataset.target||'';dialog.dataset.exec=button.dataset.executionAction;dialog.dataset.inGoal=button.closest('#goal-data')?'1':'';
 dialog.returnFocus=button;
 dialog.addEventListener('close',()=>{const opener=dialog.returnFocus;dialog.remove();queueMicrotask(()=>returnFocus(opener));});
 document.body.append(dialog);dialog.showModal();
}
async function confirmBulk() {
 const dialog=$('confirm-dialog');if(!dialog)return;
 if(dialog.dataset.groupAction) {
  const plan=dialog.groupPlan;
  dialog.close();
  if(!plan.blocked.length)await runGroup(plan);
  return;
 }
 const fake={dataset:{executionScope:dialog.dataset.scope,executionSource:dialog.dataset.source,target:dialog.dataset.goal,executionAction:dialog.dataset.exec},closest:sel=>dialog.dataset.inGoal && sel==='#goal-data'?dialog:null};
 dialog.close();await bulkCommand(fake);
}
const groupOrder=['running','blocked','pending'];
const groupOn=row=>row.execution_pending?row.execution_pending!=='stop':!row.execution?.stopping && !!(row.execution?.selected || row.execution?.active);
const groupActionOf=(status,rows)=>(status==='pending'?rows.every(groupOn):rows.some(groupOn))?'stop':'start';
const groupVerb=action=>action==='stop'?t('정지'):t('시작');
function projectName(id) {return state.projects.find(p=>p.id===id)?.name||id;}
const groupExcluded=t=>!!t.closed || V.taskEnded(t) || (t.goal||'').startsWith('theora-');
function groupMember(t,status) {
 const shown=V.taskStatus(t);
 if(status==='pending')return shown==='pending';
 if(status!=='running')return false;
 if(state.runningChip && shown!==state.runningChip)return false;
 return shown==='running' || shown==='paused';
}
function groupReason(row) {
 if(!row)return t('대상을 찾을 수 없습니다.');
 if(!row.execution_control?.available)return t('실행 제어를 사용할 수 없습니다.');
 if(row.execution?.stopping)return t('일시정지 확인을 기다리는 중입니다.');
 if(row.execution_busy)return t('이미 진행 중인 요청이 있습니다.');
 return '';
}
function groupPlan(status,project='') {
 const data=boardData();
 if(!data || screen!=='tasks' || state.boardView!=='status')return null;
 const base=data.tasks.filter(t=>(!project || t.project===project) && !groupExcluded(t) && columnMatches(t) && (V.taskStatus(t)===status || status==='running' && V.taskStatus(t)==='paused'));
 const shown=base.filter(t=>groupMember(t,status)).sort(compareTasks).map(t=>executionTask(t));
 const plan={status,key:project?project+'|'+status:status,available:base.some(t=>t.execution_control?.available),targets:[],blocked:[],groups:[]};
 const groups=new Map();
 for(const row of shown) {
  const reason=groupReason(row), name=projectName(row.project);
  if(reason)plan.blocked.push({name,task:V.taskLabel(row,false),reason});else plan.targets.push(row);
 }
 plan.action=groupActionOf(status,shown.filter(row=>row.execution_control?.available));
 plan.targets=plan.targets.filter(row=>groupOn(row)===(plan.action==='stop'));
 for(const row of plan.targets) {
  const group=groups.get(row.project)||{name:projectName(row.project),tasks:[]};
  group.tasks.push(V.taskLabel(row,false));groups.set(row.project,group);
 }
 plan.groups=[...groups.values()];return plan;
}
function groupAction(status,project='') {
 if(status!=='running' && status!=='pending')return null;
 const plan=groupPlan(status,project);if(!plan?.available)return null;
 const verb=groupVerb(state.groupBusy.get(plan.key)||plan.action), busy=state.groupBusy.has(plan.key), blocked=plan.blocked.length;
 return {status,key:plan.key,label:verb,busy,
  name:[project?projectName(project):'',V.statusName(status),t('묶음'),t('{0}개',plan.targets.length),verb,busy?t('요청 중…'):''].filter(Boolean).join(' '),
  title:[t('{0} · 현재 필터에 맞는 {1} Task {2}개',verb,V.statusName(status),plan.targets.length),blocked?t('실행할 수 없는 {0}개',blocked):''].filter(Boolean).join(' · ')+' · '+t('확인한 뒤 요청합니다.'),
  disabled:busy || !plan.targets.length && !blocked};
}
function askGroup(button) {
 if($('confirm-dialog'))return;
 const key=button.dataset.groupAction, [project,status]=key.includes('|')?key.split('|'):['',key], plan=groupPlan(status,project);
 if(!plan || state.groupBusy.has(key) || !plan.targets.length && !plan.blocked.length)return;
 const verb=groupVerb(plan.action), shell=V.groupConfirm(plan.action,plan.groups,plan.blocked,plan.status);
 const dialog=document.createElement('dialog');dialog.id='confirm-dialog';
 dialog.innerHTML=V.dialogShell({title:verb,note:shell.note,body:shell.body,confirm:verb,cancelAction:'confirm-cancel',confirmAction:'confirm-ok'});
 dialog.dataset.groupAction=key;dialog.groupPlan=plan;
 dialog.addEventListener('close',()=>{dialog.remove();queueMicrotask(()=>groupFocus(key)?.focus({preventScroll:true}));});
 document.body.append(dialog);dialog.showModal();
 if(plan.blocked.length){const ok=dialog.querySelector('[data-action="confirm-ok"]');ok.disabled=true;ok.title=t('실행할 수 없는 Task가 있어 보내지 않습니다.');}
}
function nextGroupFold(key) {
 const [project,status]=key.includes('|')?key.split('|'):['',key];
 for(const next of groupOrder.slice(groupOrder.indexOf(status)+1)) {
  const row=$('group-'+(project?project+'-':'')+next);
  if(row && !row.hidden)return row.querySelector('[data-group]');
 }
 return null;
}
function groupFocus(key) {
 const row=$('group-'+key.replace('|','-')), visible=row && !row.hidden, run=visible && row.querySelector('[data-group-action]');
 if(run && !run.hasAttribute('disabled'))return run;
 if(visible && row.querySelector('[data-group]'))return row.querySelector('[data-group]');
 const project=key.includes('|')?key.split('|')[0]:'';
 return nextGroupFold(key) || [...document.querySelectorAll('[data-project-group]')].find(button=>button.dataset.projectGroup===project) || $('board')?.closest('.table-scroll') || null;
}
function groupLatest(ref) {
 const view=sourceViews.get(ref.project), rows=mergeRows(view?.tasks,view?.graph_tasks);
 const row=rows.find(t=>(t.goal||'')===ref.goal && t.id===ref.id);
 return row && !groupExcluded(row)?executionTask({...row,project:ref.project,execution_control:view.execution}):null;
}
function groupOutcomeText(action,outcome) {
 const parts=[t('{0} {1}개 중 접수 {2}',groupVerb(action),outcome.total,outcome.accepted)];
 for(const [key,label] of [['refused',t('거부')],['unconfirmed',t('미확인')],['unsent',t('미전송')]])if(outcome[key])parts.push(label+' '+outcome[key]);
 if(outcome.accepted)parts.push(t('실제 상태는 SSE로 확인합니다'));
 const fail=outcome.failed;
 return {text:parts.join(' · ')+(fail?` · ${projectName(fail.project)} ${fail.target}: ${fail.reason}`:''),bad:!!fail};
}
function paintGroupResult() {
 const node=$('board-result');if(!node)return;
 node.hidden=!state.groupResult;node.classList.toggle('error-text',!!state.groupResult?.bad);node.textContent=state.groupResult?.text||'';
}
function paintGroupBoard() {if(screen==='tasks' && state.boardView==='status')board();}
async function runGroup(plan) {
 const {key,action}=plan, verb=groupVerb(action);
 state.groupBusy.set(key,action);state.groupResult=null;paintGroupBoard();
 let outcome=null,text='',bad=false;
 try {
  const stale=plan.targets.map(t=>[t,groupLatest(t)]).find(([,row])=>groupReason(row));
  if(stale) {bad=true;text=t('{0} 요청을 보내지 않았습니다',verb)+' · '+projectName(stale[0].project)+' '+V.taskLabel(stale[0],false)+': '+groupReason(stale[1]);}
  else outcome=await executionUI().commandGroup(plan.targets.map(t=>({project:t.project,goal:t.goal||'',id:t.id,seq:t.seq||0})),action,groupLatest);
 } catch(error) {bad=true;text=t('{0} 요청을 시작하지 못했습니다: {1}',verb,error.message);}
 if(outcome) {const result=groupOutcomeText(action,outcome);text=result.text;bad=result.bad;}
 state.groupBusy.delete(key);
 state.groupResult={text,bad};paintGroupBoard();
}
async function taskCommand(button) {
 const key=button.dataset.executionKey;
 const row=state.selected===key && state.task && V.taskKey(state.task)===key?state.task:null;
 const task=row || boardData()?.tasks.concat(boardData()?.graph_tasks||[]).find(t=>V.taskKey(t)===key);
 if(!task)return;
 const control=task.execution_control || state.browse?.execution?.[task.project];
 await commandExecution({...task,execution_control:control},button.dataset.executionAction);
}
onAction('task-execution', button=>taskCommand(button));
onAction('group-execution', button=>askGroup(button));
onAction('bulk-execution', button=>button.dataset.executionAction==='auto'?bulkCommand(button):askBulk(button));
onAction('confirm-cancel', ()=>{$('confirm-dialog')?.close();});
onAction('confirm-ok', ()=>confirmBulk());

