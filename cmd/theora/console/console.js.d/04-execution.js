Object.assign(state,{projectsHTML:'',groupBusy:new Set(),groupResult:null});
let execution;
function executionUI() {
 return execution??=E.create({paint:paintExecution});
}
function acceptExecution(source,control) {
 return control?.contract!==1 || executionUI().accept(source,control);
}
function executionTask(task,control=task.execution_control) {
 if(!task.execution)return task;
 return executionUI().decorate({...task,execution_control:control});
}
function bulkTarget(scope,source,goal='',control=state.browse?.execution?.[source]) {
 if(!source || control?.contract!==1 || scope==='goal' && goal.startsWith('theora-'))return;
 const project=state.projects.find(p=>p.id===source);
 const title=boardData()?.goals?.find(g=>g.project===source && g.id===goal);
 return executionUI().decorate({project:source,goal,execution_scope:scope,execution_control:control,execution_name:[project?.name||source,scope==='goal'?V.goalLabel(title||{id:goal,title:goal},true):'프로젝트'].join(' · ')});
}
function projectOperations() {
 const box=$('project-operations'), p=state.projects.find(p=>p.id===state.project);
 const html=screen==='tasks' && p?V.bulkExecution(bulkTarget('project',p.id),true,true):'';
 box.hidden=!html;
 if(box.innerHTML!==html){const focus=document.activeElement?.dataset.executionKey;box.innerHTML=html;if(focus)focusExecution(box,focus);}
}
function paintProjects() {
 const d=boardData(), data={...d,projects:d.projects.map(p=>({...p,execution_ui:bulkTarget('project',p.id)}))};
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
 // A refused or unconfirmed request is a failure; an unsent one already says why on the row.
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
 const verb=action==='stop'?'일시정지':'시작';
 const extra=action==='start'?' 필요한 미완료 선행 Task도 함께 시작합니다.':scope==='project'?' 자동시작도 꺼집니다.':'';
 return `${name} 의 미완료 Task 전체를 ${verb}할까요?${extra}`;
}
function askBulk(button) {
 if($('confirm-dialog'))return;
 const dialog=document.createElement('dialog');dialog.id='confirm-dialog';
 const verb=button.dataset.executionAction==='stop'?'일시정지':'시작';
 dialog.innerHTML=V.dialogShell({title:verb,note:bulkSentence(button),confirm:verb,cancelAction:'confirm-cancel',confirmAction:'confirm-ok'});
 dialog.dataset.scope=button.dataset.executionScope;dialog.dataset.source=button.dataset.executionSource;dialog.dataset.goal=button.dataset.target||'';dialog.dataset.exec=button.dataset.executionAction;dialog.dataset.inGoal=button.closest('#goal-data')?'1':'';
 dialog.returnFocus=button;
 dialog.addEventListener('close',()=>{const opener=dialog.returnFocus;dialog.remove();queueMicrotask(()=>returnFocus(opener));});
 document.body.append(dialog);dialog.showModal();
}
async function confirmBulk() {
 const dialog=$('confirm-dialog');if(!dialog)return;
 // A status group sends the list it showed, not a fresh read of the filter (§18.5).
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
const groupActionOf=status=>status==='running'?'stop':'start';
const groupVerb=action=>action==='stop'?'정지':'시작';
function projectName(id) {return state.projects.find(p=>p.id===id)?.name||id;}
// The row button hides its control for the same rows the head never acts on (§18.5).
const groupExcluded=t=>!!t.closed || V.taskEnded(t) || (t.goal||'').startsWith('theora-');
// A row belongs to a group by the same display state, chip and selection the head counts (§18.5).
function groupMember(t,status) {
 const shown=V.taskStatus(t);
 if(status==='pending')return shown==='pending';
 if(status!=='running')return false;
 if(state.runningChip && shown!==state.runningChip)return false;
 // An unreadable source stays in the list so its reason is named instead of dropped (§2.1).
 if(t.execution_control?.contract!==1)return true;
 return !!t.execution?.active || !!t.execution?.selected;
}
function groupReason(row) {
 if(!row)return '대상을 찾을 수 없습니다.';
 if(row.execution_control?.contract!==1 || !row.execution_control.available)return '실행 제어를 사용할 수 없습니다.';
 if(row.execution?.stopping)return '일시정지 확인을 기다리는 중입니다.';
 if(row.execution_busy)return '이미 진행 중인 요청이 있습니다.';
 return '';
}
// The head decides from the board's own filter result, never from folded or hidden rows (§18.5).
function groupPlan(status) {
 const data=boardData();
 if(!data || screen!=='tasks' || state.boardView!=='status')return null;
 const base=data.tasks.filter(t=>!groupExcluded(t) && columnMatches(t) && (V.taskStatus(t)===status || status==='running' && V.taskStatus(t)==='paused'));
 const shown=base.filter(t=>groupMember(t,status)).sort(compareTasks);
 const plan={status,action:groupActionOf(status),contract:base.some(t=>t.execution_control?.contract===1),targets:[],blocked:[],groups:[]};
 const groups=new Map();
 for(const raw of shown) {
  const row=executionTask(raw), reason=groupReason(row), name=projectName(row.project);
  if(reason){plan.blocked.push({name,task:V.taskLabel(row,false),reason});continue;}
  plan.targets.push(row);
  const group=groups.get(row.project)||{name,tasks:[]};
  group.tasks.push(V.taskLabel(row,false));groups.set(row.project,group);
 }
 plan.groups=[...groups.values()];return plan;
}
function groupAction(status) {
 if(status!=='running' && status!=='pending')return null;
 const plan=groupPlan(status);if(!plan?.contract)return null;
 const verb=groupVerb(plan.action), busy=state.groupBusy.has(status), blocked=plan.blocked.length;
 return {status,label:verb,busy,
  name:[V.statusName(status),'묶음',plan.targets.length+'개',verb,busy?'요청 중…':''].filter(Boolean).join(' '),
  title:[verb+' · 현재 필터에 맞는 '+V.statusName(status)+' Task '+plan.targets.length+'개',blocked?'실행할 수 없는 '+blocked+'개':''].filter(Boolean).join(' · ')+' · 확인한 뒤 요청합니다.',
  disabled:busy || !plan.targets.length && !blocked};
}
function askGroup(button) {
 if($('confirm-dialog'))return;
 const status=button.dataset.groupAction, plan=groupPlan(status);
 if(!plan || state.groupBusy.has(status) || !plan.targets.length && !plan.blocked.length)return;
 const verb=groupVerb(plan.action), shell=V.groupConfirm(plan.action,plan.groups,plan.blocked);
 const dialog=document.createElement('dialog');dialog.id='confirm-dialog';
 dialog.innerHTML=V.dialogShell({title:verb,note:shell.note,body:shell.body,confirm:verb,cancelAction:'confirm-cancel',confirmAction:'confirm-ok'});
 dialog.dataset.groupAction=status;dialog.groupPlan=plan;
 dialog.addEventListener('close',()=>{dialog.remove();queueMicrotask(()=>groupFocus(status)?.focus({preventScroll:true}));});
 document.body.append(dialog);dialog.showModal();
 // A target that cannot run is reported with its source instead of sending the rest silently.
 if(plan.blocked.length){const ok=dialog.querySelector('[data-action="confirm-ok"]');ok.disabled=true;ok.title='실행할 수 없는 Task가 있어 보내지 않습니다.';}
}
function nextGroupFold(status) {
 for(const next of groupOrder.slice(groupOrder.indexOf(status)+1)) {
  const row=$('group-'+next);
  if(row && !row.hidden)return row.querySelector('[data-group]');
 }
 return null;
}
// Focus returns to the same head button, then its fold, the next visible fold, then the table.
function groupFocus(status) {
 const row=$('group-'+status), visible=row && !row.hidden, run=visible && row.querySelector('[data-group-action]');
 if(run && !run.hasAttribute('disabled'))return run;
 if(visible && row.querySelector('[data-group]'))return row.querySelector('[data-group]');
 return nextGroupFold(status) || $('board')?.closest('.table-scroll') || null;
}
// Send order and generation belong to the existing request owner; this only reads the newest row.
function groupLatest(ref) {
 const view=sourceViews.get(ref.project), rows=view?.goal_tasks||view?.tasks||[];
 const row=rows.find(t=>(t.goal||'')===ref.goal && t.id===ref.id);
 return row && !V.taskEnded(row)?executionTask({...row,project:ref.project,execution_control:view.execution}):null;
}
function groupOutcomeText(action,outcome) {
 const parts=[groupVerb(action)+' '+outcome.total+'개 중 접수 '+outcome.accepted];
 for(const [key,label] of [['refused','거부'],['unconfirmed','미확인'],['unsent','미전송']])if(outcome[key])parts.push(label+' '+outcome[key]);
 if(outcome.accepted)parts.push('실제 상태는 SSE로 확인합니다');
 const fail=outcome.failed;
 return {text:parts.join(' · ')+(fail?` · ${projectName(fail.project)} ${fail.target}: ${fail.reason}`:''),bad:!!fail};
}
function paintGroupResult() {
 const node=$('board-result');if(!node)return;
 node.hidden=!state.groupResult;node.classList.toggle('error-text',!!state.groupResult?.bad);node.textContent=state.groupResult?.text||'';
}
function paintGroupBoard() {if(screen==='tasks' && state.boardView==='status')board();}
async function runGroup(plan) {
 const {status,action}=plan, verb=groupVerb(action);
 state.groupBusy.add(status);state.groupResult=null;paintGroupBoard();
 let outcome=null,text='',bad=false;
 try {
  // Every frozen target is checked again before the first send; a changed one stops the list (design §2.2).
  const stale=plan.targets.map(t=>[t,groupLatest(t)]).find(([,row])=>groupReason(row));
  if(stale) {bad=true;text=verb+' 요청을 보내지 않았습니다 · '+projectName(stale[0].project)+' '+V.taskLabel(stale[0],false)+': '+groupReason(stale[1]);}
  else outcome=await executionUI().commandGroup(plan.targets.map(t=>({project:t.project,goal:t.goal||'',id:t.id,seq:t.seq||0})),action,groupLatest);
 } catch(error) {bad=true;text=verb+' 요청을 시작하지 못했습니다: '+error.message;}
 if(outcome) {const result=groupOutcomeText(action,outcome);text=result.text;bad=result.bad;}
 state.groupBusy.delete(status);
 // The result belongs to this board, not to the rows that may have moved or been replaced.
 state.groupResult={text,bad};paintGroupBoard();
}
async function taskCommand(button) {
 const key=button.dataset.executionKey;
 const row=state.selected===key && state.task && V.taskKey(state.task)===key?state.task:null;
 const task=row || boardData()?.tasks.concat(boardData()?.goal_tasks||[]).find(t=>V.taskKey(t)===key);
 if(!task)return;
 const control=task.execution_control || state.browse?.execution?.[task.project];
 await commandExecution({...task,execution_control:control},button.dataset.executionAction);
}
// The board's own commands; a group or bulk approval opens its confirmation first.
onAction('task-execution', button=>taskCommand(button));
onAction('group-execution', button=>askGroup(button));
onAction('bulk-execution', button=>button.dataset.executionAction==='auto'?bulkCommand(button):askBulk(button));
onAction('confirm-cancel', ()=>{$('confirm-dialog')?.close();});
onAction('confirm-ok', ()=>confirmBulk());

