import * as V from '/static/views.js';
import * as D from '/static/design.js';
import * as T from '/static/table.js';
import * as E from '/static/execution.js';
import * as Th from '/static/theme.js';
const $ = id => document.getElementById(id);
const state = {runFocus:'',boardView:'status',goalFolds:new Map(),goalTasks:new Map(),detailTab:'log',task:null,goal:null,projectTab:'goals',projectOpen:true,snapshot:null,quotas:[],page:1,usage:'goal',selected:'',after:0,logBusy:false,serial:0,detailSerial:0,logSerial:0,settings:null,settingsNav:false,settingsDirty:false,settingsSerial:0,models:null,modelsBusy:false,newModels:new Set(),windowEdits:new Map(),effortEdits:new Map(),modelsSearch:'',modelsUsedOnly:true,editPanel:null,modelsPaint:false,roleFolds:new Set(),roleEdited:new Set(),roleArrays:new Map(),rolesPaint:false,cacheLoaded:null,cacheReport:null,saveTimer:null,saveBusy:false,saveQueue:new Set(),saveDrafts:new Map(),saveMarks:new Map(),refreshRequest:null,refreshAgain:false,dragging:null,dragged:false,loginPending:null,quota:'codex',quotaError:'',quotaPending:0,writeBusy:false,goalPending:null,enginePending:null,uiRevision:undefined};
V.setProviderSource(() => state.snapshot?.providers || []);
// A feature registers the action names, screens and state defaults it owns, so adding one
// changes that feature's own section instead of the shared dispatch (§18.3).
const actions=new Map(), screens=[];
function onAction(name, def) {
 if(actions.has(name))throw new Error('action is already registered: '+name);
 actions.set(name, typeof def==='function'?{local:def}:def);
}
function posted(name, def={}) {
 onAction(name,{...def, send:def.send||(button=>post('/'+name.replace('-','/'),{}))});
}
function onScreen(name, def) {
 if(screens.some(item=>item.name===name))throw new Error('screen is already registered: '+name);
 screens.push({name, ...def});
}
function screenByName(name) {return screens.find(item=>item.name===name);}
function matchedScreen(path, query) {return screens.find(item=>item.match?.(path, query));}
Object.assign(state,{navigation:0,project:'',source:'',query:'',projects:[],browse:null,taskRef:'',projectDetail:'',doneView:'goals',doneOpen:new Set(),graphCache:new Map(),graphPick:null,pageFocus:null});
let route, routeTask, home, screen;
// A detail remembers the list item that opened it, so leaving it returns there.
let detailOpener=null, detailReturn=null, detailHome='', detailGoal='';
// The project panel opened from the list is its own history entry, so back returns to the list.
let projectEntry=false, projectOpener=null;
// A list keeps its reading position while a detail or report is open (§18.4).
let listPlace=null;
// Observed run headings: the set is the owner of the observation, so it can release each one.
const runHeads=new Set();
const runHeadWatch=typeof ResizeObserver==='function'?new ResizeObserver(entries=>{
 for(const entry of entries||[])measureRunHead(entry?.target);
 pruneRunHeads();
}):null;
const projectRow=id=>[...document.querySelectorAll('#content [data-project]')].find(button=>button.dataset.project===id)||null;
// Each scroll box keeps its own identity, so a Goal that vanished while the detail was open
// cannot hand its reading position to a surviving box.
function scrollBoxKey(node,index) {
 return node.dataset?.graphScroll ? 'graph:'+node.dataset.graphScroll
  : node.querySelector?.('[data-table]')?.dataset.tableKey ? 'table:'+node.querySelector('[data-table]').dataset.tableKey
  : 'box:'+index;
}
function scrollBoxes() {return [...document.querySelectorAll('#content .table-scroll,#content [data-graph-scroll]')];}
function captureListPlace(href=location.href) {
 const path=new URL(href).pathname;
 if(!screenByName(screen)?.list || path.startsWith('/task/') || path.startsWith('/compare/report/'))return;
 const wrap=$('content-wrap');
 listPlace={address:href,wrap:wrap?.scrollTop||0,
  boxes:scrollBoxes().map((node,index)=>[scrollBoxKey(node,index),node.scrollLeft||0,node.scrollTop||0])};
}
// The list repainted by a return gets each of its own boxes and the page offset back.
function restoreListPlace() {
 const place=listPlace;
 if(!place || place.address!==location.href)return;
 listPlace=null;
 const wrap=$('content-wrap');if(wrap)wrap.scrollTop=place.wrap;
 const nodes=scrollBoxes(), byKey=new Map(nodes.map((node,index)=>[scrollBoxKey(node,index),node]));
 for(const [key,left,top] of place.boxes){const node=byKey.get(key);if(node){node.scrollLeft=left;node.scrollTop=top;}}
}
let addressKey=location.href, detailAddress='', readID=0, retiredReads=[];
const liveReads=new Map();
// History and popstate share the same boundary, including row-opened details.
function address(path,mode='push') {
 if(path!==undefined)history[mode==='push'?'pushState':'replaceState'](null,'',path);
 if(addressKey===location.href)return;
 // The list being left keeps its reading position for the return (§18.4).
 captureListPlace(addressKey);
 const previous=addressKey;addressKey=location.href;
 const cancelled=[...liveReads.values()].filter(read=>read.address===previous);
 retiredReads=cancelled.map(read=>{read.controller.abort();return read.promise;});
 if(state.refreshRequest && cancelled.length)state.refreshAgain=true;
 routeTask=location.pathname.startsWith('/task/')?location.pathname.slice('/task/'.length):'';
 clearAreaError();
}
const currentProject=()=>state.projects.find(p=>p.current)?.id||'';
const taskParts=key=>{const parts=key.split('/');return parts.length===3?parts:[currentProject(),...parts];};
const sourcePath=(path,source)=>path+(path.includes('?')?'&':'?')+'project='+encodeURIComponent(source);
function taskReadPath(path,key) {const [source,goal,id]=taskParts(key);return sourcePath(path+goal+'/'+id,source);}
function listPath(path=screen==='done'?'/done':'/tasks') {
 const q=new URLSearchParams({project:state.project,q:state.query,view:path==='/done'?state.doneView:state.boardView,page:String(state.page)});
 return path+'?'+q;
}
const doneView=value=>['tasks','done'].includes(value)?'tasks':'goals';
function boardAddress(path) {
 const url=new URL(path,location.href);
 const done=url.pathname==='/done' || url.pathname.startsWith('/task/') && url.searchParams.get('from')==='done';
 if(done){url.searchParams.set('view',doneView(url.searchParams.get('view')));url.searchParams.delete('sort');url.searchParams.delete('dir');url.searchParams.delete('goal');}
 const choices=done?['goals','tasks']:['status','goals','graph'];
 if((['/','/tasks','/done'].includes(url.pathname)||url.pathname.startsWith('/task/')) && !choices.includes(url.searchParams.get('view')))url.searchParams.set('view',done?'goals':state.boardView);
 return url.pathname+url.search+url.hash;
}
function taskAddress(key) {
 const [source,goal,id]=taskParts(key), q=new URLSearchParams(home.split('?')[1]||'');
 q.set('source',source);q.set('from',home.startsWith('/done')?'done':'tasks');
 return '/task/'+goal+'/'+id+'?'+q;
}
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

function boardData() {
 if(!state.browse)return state.snapshot;
 return {...state.snapshot,...state.browse,graph_tasks:state.browse.graph_sources?.flatMap(s=>s.graph_tasks)||[]};
}
function browseHeader(data=state.browse) {
 paintCreate();
 const projects=state.projects;
 $('title').textContent=screenByName(screen)?.title??'';
 $('project-list').innerHTML=projects.map(p=>`<a href="/tasks?project=${V.esc(p.id)}" class="${state.project===p.id?'active':''}" title="${V.esc(p.path)}"><span data-user class="avatar">${V.esc(p.name[0])}</span><span data-user>${V.esc(p.name)}</span></a>`).join('');
 const options='<option value="">전체 프로젝트</option>'+projects.map(p=>`<option data-user value="${V.esc(p.id)}">${V.esc(p.name)}</option>`).join('');
 if($('project-filter').innerHTML!==options)$('project-filter').innerHTML=options;
 $('project-filter').value=state.project;
 for(const link of document.querySelectorAll('#sidebar nav a,#bottom-tabs a,#bottom-menu a'))link.classList.toggle('active',link.getAttribute('href')==='/'+screen && !state.project);
 if(screenByName(screen)?.counts) {
  for(const key of ['running','blocked','pending'])document.querySelector(`#counts [data-count="${key}"] strong`).textContent=data?(key==='pending'?data.counts.pending+data.counts.ready:data.counts[key]):'—';
  $('done-count').textContent=data?.counts.done??'—';document.querySelector('#counts a').href=listPath('/done');
 }
 if(data?.partial)toast('일부 프로젝트 조회 불가: '+[data.registry_error,...data.projects.filter(p=>p.error).map(p=>p.name+': '+p.error)].filter(Boolean).join(' · '),'error','partial');
 else if(data)closeToast('partial');
}
const sourceViews=new Map(), sourceControls=new Map();
function projectData(data) {
 state.projects=data.projects;state.registryError=data.partial?data.registry_error||'':'';
 for(const [id,control] of Object.entries(data.execution||{}))sourceControls.set(id,control);
}
function rowKey(row) {return (row.goal?row.goal+'/':'')+row.id;}
function mergeRows(before=[],changed=[],removed=[]) {
 const rows=new Map(before.map(row=>[rowKey(row),row]));
 for(const row of removed)rows.delete(rowKey(row));
 for(const row of changed)rows.set(rowKey(row),row);
 return [...rows.values()].sort((a,b)=>(a.seq||0)-(b.seq||0));
}
function rebuildBoard() {
 const data={projects:state.projects,partial:!!state.registryError||state.projects.some(p=>p.error),registry_error:state.registryError,execution:Object.fromEntries(sourceControls),counts:{blocked:0,running:0,ready:0,pending:0,done:0},tasks:[],goals:[],goal_tasks:[],graph_sources:[]};
 for(const p of state.projects) {
  const view=sourceViews.get(p.id);if(!view)continue;
  const control=view.execution;
  data.execution[p.id]=control;p.counts=view.counts;
  if(state.project && state.project!==p.id && screen!=='projects')continue;
  const row=t=>({...t,project:p.id,project_name:t.project_name||p.name,execution_control:control});
  const rich=mergeRows(view.tasks,view.graph_tasks);
  const all=(view.goal_tasks||rich).map(t=>row({...t,...rich.find(x=>rowKey(x)===rowKey(t))})), q=state.query.toLowerCase();
  const matched=screen==='projects'?all:all.filter(t=>V.taskMatches(t,q));
  const goals=(view.goals||[]).map(g=>({...g,project:p.id,project_name:p.name,execution:control}));
  const closed=new Set(goals.filter(g=>g.closed).map(g=>g.id));
  const tasks=matched.filter(t=>t.status!=='done' && !closed.has(t.goal));
  data.goal_tasks.push(...matched);data.tasks.push(...tasks);
  data.goals.push(...goals.filter(g=>!q || screen==='projects' || matched.some(t=>t.goal===g.id)));
  const open=new Set(goals.filter(g=>!['done','closed'].includes(g.status)).map(g=>g.id));
  const refs=new Set(tasks.flatMap(t=>(t.before||[]).map(id=>id.includes('/')?id:t.goal+'/'+id)));
  const graph_tasks=all.filter(t=>!tasks.some(x=>rowKey(x)===rowKey(t)) && (open.has(t.goal)&&t.status==='done' || refs.has(rowKey(t))));
  data.graph_sources.push({project:p.id,tasks,graph_tasks});
  if(!q && view.counts)for(const [key,n] of Object.entries(view.counts))data.counts[key]=(data.counts[key]||0)+n;
  else for(const t of matched){if(t.status!=='done'&&closed.has(t.goal))continue;const key=t.execution?.active?'running':t.execution&&t.status==='running'?'waiting':t.status;data.counts[key]=(data.counts[key]||0)+1;}
 }
 state.browse=data;browseHeader(data);projectOperations();syncPolling();
}
async function readBoard(serial) {
 if(serial!==state.serial)return false;
 rebuildBoard();return true;
}
const design=D.create(get,post,navigate,fail,()=>view(++state.serial),drawLogRun,toast);
onScreen('compare',{title:'비교',list:true,match:path=>path==='/compare'||/^\/compare\/report\/[a-z0-9-]{1,24}$/.test(path),
 paths:['/compare',/^\/compare\/report\/[a-z0-9-]{1,24}$/],draw:serial=>drawCompare(serial)});
onScreen('design',{title:'대화',match:path=>path==='/design'||/^\/design\/\d+$/.test(path),paths:['/design',/^\/design\/[1-9]\d*$/],
 draw:serial=>{const path=route,id=Number(route.split('/')[2]||0);return design.draw($('content'),id,state.snapshot.engine.state,()=>screen==='design'&&route===path&&serial===state.serial);}});
onScreen('settings',{title:'설정',match:path=>path.startsWith('/settings'),
 paths:['/settings','/settings/accounts','/settings/roles','/settings/execution','/settings/mcp','/settings/chat','/settings/notify','/settings/theme'],
 enter:(previous,query)=>{if(previous!=='settings')state.settingsDirty=true;
  const tab=route.split('/')[2]||'accounts';if(tab!==state.settingsTab){state.settingsTab=tab;state.settingsNav=false;}},
 draw:(serial,redraw)=>settingsScreen(serial,redraw)});
onScreen('tasks',{title:'Task 보드',list:true,match:(path,query)=>path.startsWith('/task/')?query.get('from')!=='done':path==='/'||path==='/tasks',
 counts:true,pageTools:true,search:true,paths:['/','/tasks',/^\/task\/[^/]+\/[^/]+$/],
 enter:()=>{home=listPath(home);},draw:async serial=>{if(!await readBoard(serial))return;await board();await routeDetail();}});
onScreen('done',{title:'작업 이력',list:true,match:(path,query)=>path==='/done'||(path.startsWith('/task/')&&query.get('from')==='done'),
 counts:true,pageTools:true,search:true,paths:['/done',/^\/task\/[^/]+\/[^/]+$/],
 enter:(previous,query)=>{const view=query.get('view');
  state.doneView=doneView(view);state.doneReveal=!!routeTask&&state.doneView==='goals';home=listPath(home);},
 draw:async serial=>{if(!await readBoard(serial))return;await doneScreen(serial);}});
onScreen('projects',{title:'프로젝트',list:true,match:path=>path==='/projects',summary:true,paths:['/projects'],
 draw:async serial=>{if(!await readBoard(serial))return;const d=boardData();
  $('page-summary').textContent=`프로젝트 ${state.projects.length} · Goal ${d.goals.length} · 실행 ${d.counts.running} · 대기 ${d.counts.pending+d.counts.ready}`;
  paintProjects();paintPagePanel();}});
onScreen('usage',{title:'사용량',match:path=>path==='/usage'||path==='/usage-view',pageTools:true,summary:true,
 paths:['/usage','/usage-view'],draw:serial=>usageScreen(serial)});
function applyRoute(firstSend=null) {
 clearAreaError();
 const continued=firstSend && route==='/design' && location.pathname==='/design/'+firstSend.chat && firstSend.current();
 if(continued)firstSend.adopt();
 const previous=screen;
 if(route==='/settings/theme'){applyTheme(savedTheme);themePaint=null;}
 route=location.pathname;
 routeTask=route.startsWith('/task/')?route.slice('/task/'.length):'';
 state.runFocus=routeTask?new URLSearchParams(location.search).get('run')||'':'';
 if(!/^[1-9]\d*$/.test(state.runFocus))state.runFocus='';
 const query=new URLSearchParams(location.search);
 closeColumnFilter();
 if(state.project!==(query.get('project')||''))resetTables();
 state.project=query.get('project')||'';state.source=query.get('source')||'';state.query=query.get('q')||'';state.browse=null;
 state.page=Math.max(1,Number(query.get('page'))||1);
 if(route!=='/done' && query.get('from')!=='done' && ['status','goals','graph'].includes(query.get('view')))state.boardView=query.get('view');
 $('search').value=state.query;
 home=routeTask?(query.get('from')==='done'?'/done':'/tasks'):route;
 screen=matchedScreen(route, query)?.name||'tasks';
 const picked=screenByName(screen);
 if(screen!=='tasks' || state.boardView!=='graph'){state.graphPick=null;state.graphCache.clear();}
 picked?.enter?.(previous, query);
 // The continuity table reads the store when its tab opens, not on every repaint (§18.9).
 if(route!=='/settings/execution'){state.cacheLoaded=null;state.cacheReport=null;}
 // A panel belongs to the project list; another screen releases its entry and opener.
 if(screen!=='projects'){projectEntry=false;projectOpener=null;}
 const closing=state.selected?{element:detailOpener,task:state.selected,home:detailHome,goal:detailGoal}:null;
 if(!routeTask || state.selected!==[state.source||currentProject(),routeTask].filter(Boolean).join('/')){
  clearTaskDetail(false);
  // Only the list this detail covered gets its opener back, not an unrelated one.
  if(closing && !routeTask && ['tasks','done'].includes(screen) && closing.home===location.href)detailReturn=closing;
 }
 $('title').textContent=picked?.title??'';document.body.dataset.screen=screen;
 $('counts').hidden=!picked?.counts;
 $('page-tools').hidden=!picked?.pageTools;
 $('page-summary').hidden=!picked?.summary;
 resetToolbar();
 paintCreate();
 $('project-operations').hidden=true;
 $('page-tools').replaceChildren();$('page-summary').replaceChildren();
 state.tablePending=false;tableSizing.cancel();
 if(screen!=='compare')state.pageFocus=null;
 if(!continued && !(previous==='design' && screen==='design'))$('content').replaceChildren();$('page-detail').hidden=true;
 $('search').hidden=!picked?.search;$('project-filter').hidden=!picked?.search;
 for(const link of document.querySelectorAll('#sidebar nav a,#bottom-tabs a,#bottom-menu a'))link.classList.toggle('active',link.getAttribute('href')==='/'+screen);
 syncPolling();
}
async function leaveSettings() {
 if(state.dragging)return false;
 clearTimeout(state.saveTimer);state.saveTimer=null;
 while(state.saveBusy || state.saveQueue.size) {
  if(state.dragging)return false;
  clearTimeout(state.saveTimer);state.saveTimer=null;
  await flushSettings();
 }
 return !state.dragging;
}
async function navigate(path,firstSend=null) {
 const move=++state.navigation;
 if(!await leaveSettings() || move!==state.navigation)return;
 if(firstSend && (route!=='/design' || !Number.isSafeInteger(firstSend.chat) || firstSend.chat<=0 || path!=='/design/'+firstSend.chat || !firstSend.current()))return;
 const serial=++state.serial;
 // Leaving an open project panel replaces its entry, so the list stays one step back.
 const replaceEntry=projectEntry;
 if(replaceEntry){projectEntry=false;projectOpener=null;}
 path=boardAddress(path);
 try {address(path,replaceEntry?'replace':'push');applyRoute(firstSend);await view(serial,true);restoreListPlace();}
 catch(error){if(!error.cancelled)throw error;}
}
window.addEventListener('message',event=>{
 const height=event.data?.mdVisualHeight;
 if(!Number.isFinite(height) || height<0)return;
 const frame=[...document.querySelectorAll('iframe.md-visual')].find(frame=>frame.contentWindow===event.source);
 if(frame)frame.style.height=Math.min(height,800)+'px';
});
window.addEventListener('popstate',async()=>{
 // The panel entry is its own step, so going back from it returns to the list it covered.
 const leavingProject=projectEntry;
 if(leavingProject){projectEntry=false;state.projectOpen=false;}
 address();
 if(!state.snapshot){applyRoute();return;}
 const move=++state.navigation;
 if(!await leaveSettings() || move!==state.navigation)return;
 const serial=++state.serial;
 applyRoute();try{await view(serial,true);restoreListPlace();if(leavingProject)returnProjectFocus();}catch(error){if(serial===state.serial)fail(error);}
});
function consolePath(path) {
 return screens.some(item=>(item.paths||[]).some(p=>p instanceof RegExp?p.test(path):p===path));
}
function taskRunLink(url) {
 return /^\/task\/[^/]+\/[^/]+$/.test(url.pathname) && [...url.searchParams.keys()].every(key=>key==='run') && /^[1-9]\d*$/.test(url.searchParams.get('run')||'');
}
function focusTaskRun(box) {
 if(!state.runFocus)return;
 const section=$('log-run-'+state.runFocus);
 if(section && box.contains(section)) {
  detailTab('log');
  for(const line of section.querySelectorAll('.event[aria-expanded="false"]'))toggleEventDetail(line);
  section.scrollIntoView({block:'center'});
 }
 state.runFocus='';
}
function updateRetroStatus(retro) {
 if(!state.settings)return;
 for(const key of ['next','last','running','configured'])state.settings.retro[key]=retro[key];
 const box=$('retro-status');if(box)box.innerHTML=V.retroStatus(state.settings.retro);
}
document.addEventListener('change',event=>{
 if(!event.target.matches('[data-retro]'))return;
 state.settings.retro[event.target.dataset.retro]=event.target.value;autosave('retro');
});
function currentTheme(id) {return V.themes.find(theme=>theme.id===id)||Th.customThemes().find(theme=>theme.id===id)||V.themes[0];}
function applyTheme(id) {Th.apply(currentTheme(id));}
let savedTheme,themePaint=null;
function restoreThemePreview() {if(route==='/settings/theme'&&themePaint)themePaint();else applyTheme(savedTheme);}
try { savedTheme=localStorage.getItem('theme'); state.quota=localStorage.getItem('quota')||'codex'; } catch {}
applyTheme(savedTheme);
try {const saved=localStorage.getItem('boardView');if(['status','goals','graph'].includes(saved))state.boardView=saved;}catch{}
const remember=(key,value)=>{try{localStorage.setItem(key,value);}catch{}};
savedTheme=currentTheme(savedTheme).id;
const themeMenu=$('theme-menu');
function paintThemes() {
 const customs=Th.customThemes();
 themeMenu.innerHTML=V.themeCards(V.themes,customs,savedTheme);
 for(const card of themeMenu.querySelectorAll('[data-custom]'))for(const [key,value] of Object.entries(customs.find(t=>t.id===card.dataset.custom).vars))card.style.setProperty(key,value);
}
function selectTheme(id) {
 savedTheme=id;remember('theme',id);applyTheme(id);paintThemes();
 if(route==='/settings/theme'){$('content').replaceChildren();paintSettings(state.settings||{});}
}
paintThemes();
for(const type of ['pointerover','focusin'])themeMenu.addEventListener(type,event=>{
 const card=event.target.closest('.theme-card');if(card&&!card.hasAttribute('data-maker'))applyTheme(card.dataset.custom||card.dataset.theme);
});
themeMenu.addEventListener('pointerleave',restoreThemePreview);
themeMenu.addEventListener('toggle',event=>{
 if(event.newState==='closed'){
  restoreThemePreview();
  const toolbar=$('toolbar-menu');
  if(toolbar.contains($('theme')) && !toolbar.matches(':popover-open'))toolbar.showPopover();
  $('theme').focus();return;
 }
 const r=$('theme').getBoundingClientRect(),box=themeMenu.getBoundingClientRect();
 themeMenu.style.top=Math.max(8,Math.min(r.bottom+4,window.innerHeight-box.height-8))+'px';
 themeMenu.style.right=Math.max(8,Math.min(document.documentElement.clientWidth-r.right,document.documentElement.clientWidth-box.width-8))+'px';
});
themeMenu.addEventListener('click',event=>{
 const card=event.target.closest('.theme-card');if(!card)return;
 if(card.hasAttribute('data-maker')){themeMenu.hidePopover();navigate('/settings/theme');return;}
 savedTheme=card.dataset.custom||card.dataset.theme;remember('theme',savedTheme);
 for(const item of themeMenu.querySelectorAll('.theme-card'))item.setAttribute('aria-pressed',String(item===card));
 themeMenu.hidePopover();
 if(route==='/settings/theme'){$('content').replaceChildren();paintSettings(state.settings||{});}
});
Object.assign(state,{editFocus:false,navFolded:false,navHold:false});
const sidebarWidth=window.matchMedia('(width < 1024px)');
let sidebarSaved;
try{sidebarSaved=localStorage.getItem('sidebarFold');}catch{}
function sidebarFold(folded) {
 folded=sidebarWidth.matches || folded;
 document.body.classList.toggle('collapsed',folded);
 $('collapse').disabled=sidebarWidth.matches;
 const button=$('collapse'),label=folded?'사이드바 펼치기':'사이드바 접기';
 button.setAttribute('aria-expanded',String(!folded));button.setAttribute('aria-label',label);button.dataset.tip=label;
}
sidebarFold(sidebarSaved==='true');
sidebarWidth.addEventListener('change',()=>sidebarFold(sidebarSaved==='true'));
$('collapse').onclick=()=>{if(sidebarWidth.matches)return;sidebarSaved=String(!document.body.classList.contains('collapsed'));sidebarFold(sidebarSaved==='true');remember('sidebarFold',sidebarSaved);};
function showInbox(open) {
 $('inbox').hidden=!open;
 $('bell').setAttribute('aria-expanded',String(open));
}
$('bell').onclick=()=>showInbox($('inbox').hidden);
document.addEventListener('click',event=>{
 if(!$('inbox').hidden && !event.target.closest('#inbox,#bell'))showInbox(false);
 const quota=$('quota-menu');
 if(quota?.open && !event.target.closest('#quota-card,#bottom-quota'))quota.open=false;
});
const phoneWidth=window.matchMedia('(width < 689px)');
// The phone shell keeps its bottom nav in the column; an editable focus folds it into the header menu (§18.4).
function editableField(node) {
 const field=node?.closest?.('input,textarea,[contenteditable]');
 if(!field)return false;
 if(field.getAttribute('disabled')!==null || field.getAttribute('readonly')!==null)return false;
 if(field.tagName==='INPUT')return !['range','checkbox','radio','submit','button','file'].includes((field.getAttribute('type')||'text').toLowerCase());
 return field.getAttribute('contenteditable')!=='false';
}
function navFold(open) {
 const nav=$('bottom-tabs');
 if(!nav || open===state.navFolded)return;
 state.navFolded=open;
 state.navHold=false;
 if(open){$('toolbar-menu').append(nav);$('toolbar-more').hidden=false;return;}
 const borrowed=$('toolbar-menu').contains(document.activeElement)||document.activeElement===$('toolbar-more');
 $('workspace').append(nav);$('toolbar-more').hidden=!toolbarMoved.size;
 // The restored nav link takes the focus its borrowed header menu held.
 if(borrowed)nav.querySelector('a[href="/'+(screen||'tasks')+'"]')?.focus();
}
function phoneNav() {
 const card=$('quota-card');
 if(phoneWidth.matches)$('phone-quota').append(card);else document.querySelector('.side-bottom').append(card);
 // A width change re-decides the fold from the focus that is still held.
 state.editFocus=phoneWidth.matches && editableField(document.activeElement);
 navFold(state.editFocus || $('toolbar-menu').matches(':popover-open'));
 scheduleToolbar();
}
phoneWidth.addEventListener('change',phoneNav);
// An editable focus folds the bottom nav; the fold outlasts it only while the header menu stays open.
document.addEventListener('focusin',event=>{
 if(!phoneWidth.matches)return;
 state.editFocus=editableField(event.target);
 if(state.editFocus)navFold(true);
});
document.addEventListener('focusout',event=>{
 if(!phoneWidth.matches)return;
 const next=event.relatedTarget;
 // A press on the header trigger is consumed by the very next focus ending.
 const hold=state.navHold;state.navHold=false;
 state.editFocus=editableField(next);
 // Pressing the header trigger or using the open menu belongs to the fold, so it keeps it.
 if(hold || state.editFocus || next===$('toolbar-more') || $('toolbar-menu').matches(':popover-open'))return;
 navFold(false);
});
// A pointer press does not focus a button in Safari, so the press itself keeps the fold until the menu answers.
document.addEventListener('pointerdown',event=>{state.navHold=state.navFolded && !!event.target.closest?.('#toolbar-more');});
$('bottom-menu').addEventListener('toggle',event=>$('bottom-more').setAttribute('aria-expanded',String(event.newState==='open')));
$('bottom-quota').onclick=()=>{const details=$('quota-card').querySelector('details');if(details){details.open=!details.open;details.querySelector('summary')?.focus();}};
document.querySelectorAll('#bottom-tabs,#bottom-menu').forEach(menu=>menu.addEventListener('click',event=>{
 if(!event.target.closest('a'))return;
 if($('bottom-menu').matches(':popover-open'))$('bottom-menu').hidePopover();
 // A folded nav link ends the fold and closes the header menu it borrowed (§18.4).
 if(!state.navFolded)return;
 state.editFocus=false;$('toolbar-menu').hidePopover();navFold(false);
}));
queueMicrotask(phoneNav);
const toolbarMoved=new Map();
let toolbarTimer, toolbarWidth=0;
function toolbarAction(label,action) {
 return `<button class="icon-btn" data-action="${action}" aria-label="${label}">${V.icons.plus}</button>`;
}
function paintCreate() {
 const create=screen==='projects'?['프로젝트 추가','project-add']:screen==='tasks'?['Goal 추가','goal-add']:screen==='compare' && route==='/compare'?['비교 만들기','compare-new']:null;
 const box=$('page-create');
 box.hidden=!create;if(box.querySelector('button')?.dataset.action!==create?.[1])box.innerHTML=create?toolbarAction(...create):'';
}
function resetToolbar() {
 const menu=$('toolbar-menu');
 if(menu.matches(':popover-open'))menu.hidePopover();
 for(const [node,{parent,next}] of [...toolbarMoved].reverse()) {
  if(!node.isConnected)continue;
  if(next?.parentElement===parent)next.before(node);else parent.append(node);
 }
 toolbarMoved.clear();$('toolbar-more').hidden=!state.navFolded;
 $('filters').classList.remove('search-folded','search-open');
 $('search-toggle').hidden=true;$('search-toggle').setAttribute('aria-expanded','false');
}
function foldTool(node) {
 if(node.hidden || toolbarMoved.has(node) || !node.getBoundingClientRect().width)return;
 toolbarMoved.set(node,{parent:node.parentElement,next:node.nextElementSibling});
 $('toolbar-menu').append(node);$('toolbar-more').hidden=false;
}
function fitToolbar() {
 const bar=$('filters'), width=bar.getBoundingClientRect().width;
 if(!Number.isFinite(width))return;
 if(width>toolbarWidth && !$('toolbar-menu').matches(':popover-open') && !$('search').matches(':focus'))resetToolbar();
 if(!$('toolbar-menu').matches(':popover-open') && !$('search').matches(':focus'))toolbarWidth=width;
 else toolbarWidth=Math.min(toolbarWidth,width);
 const overflowing=()=>$('toolbar-left').getBoundingClientRect().width+$('toolbar-right').getBoundingClientRect().width+8>width-24;
 const tools=$('page-tools');
 if(window.innerWidth-49<640)for(const node of [tools,$('project-operations'),$('engine-actions'),$('theme')])foldTool(node);
 for(const id of ['project-operations','engine-actions','run-mode','page-summary','counts']) {
  const node=$(id);if(overflowing() && node)foldTool(node);
 }
 if((overflowing() || phoneWidth.matches) && !$('search').hidden) {
  bar.classList.add('search-folded');$('search-toggle').hidden=false;
  if($('search').matches(':focus')){bar.classList.add('search-open');$('search-toggle').setAttribute('aria-expanded','true');}
 }
 // Very small windows keep all selectors reachable in the same menu.
 for(const node of [tools,$('project-filter'),$('theme')])if(overflowing())foldTool(node);
}
function scheduleToolbar() {
 clearTimeout(toolbarTimer);toolbarTimer=setTimeout(fitToolbar,0);
}
new ResizeObserver(scheduleToolbar).observe($('filters'));
if(typeof MutationObserver!=='undefined')new MutationObserver(scheduleToolbar).observe($('filters'),{subtree:true,childList:true,characterData:true,attributes:true,attributeFilter:['hidden']});
function openSearch() {
 if($('search').hidden)return;
 if($('toolbar-menu').matches(':popover-open'))$('toolbar-menu').hidePopover();
 if($('filters').classList.contains('search-folded'))$('filters').classList.add('search-open');
 $('search-toggle').setAttribute('aria-expanded','true');$('search').focus();
}
function closeSearch() {
 $('filters').classList.remove('search-open');$('search-toggle').setAttribute('aria-expanded','false');
}
$('search').addEventListener('blur',scheduleToolbar);
$('search-toggle').onclick=()=>{$('filters').classList.contains('search-open')?closeSearch():openSearch();};
$('toolbar-more').onclick=()=>{
 const menu=$('toolbar-menu');
 if(menu.matches(':popover-open')){menu.hidePopover();return;}
 const r=$('toolbar-more').getBoundingClientRect();
 menu.style.top=r.bottom+4+'px';menu.style.right='8px';menu.showPopover();
 const width=document.documentElement.clientWidth;
 menu.style.right=Math.max(8,Math.min(width-r.right,width-menu.getBoundingClientRect().width-8))+'px';
 menu.querySelector('button:not(:disabled),select,input,a')?.focus();
};
$('toolbar-menu').addEventListener('toggle',event=>{state.navHold=false;$('toolbar-more').setAttribute('aria-expanded',String(event.newState==='open'));if(event.newState==='closed' && !state.editFocus)navFold(false);scheduleToolbar();});
$('toolbar-menu').addEventListener('keydown',event=>{
 if(themeMenu.matches(':popover-open'))return;
 if(event.key==='Escape'){event.preventDefault();$('toolbar-menu').hidePopover();$('toolbar-more').focus();return;}
 if(!['ArrowDown','ArrowUp','Home','End'].includes(event.key) || event.target.matches('input,select'))return;
 const items=[...$('toolbar-menu').querySelectorAll('button:not(:disabled),select,input,a')].filter(node=>node.checkVisibility());
 if(!items.length)return;
 event.preventDefault();const current=items.indexOf(document.activeElement);
 const index=event.key==='Home'?0:event.key==='End'?items.length-1:(current+(event.key==='ArrowDown'?1:-1)+items.length)%items.length;
 items[index].focus();
});
document.addEventListener('keydown',event=>{
 if(event.key==='/' && !event.ctrlKey && !event.metaKey && !event.altKey && !event.target.closest('input,textarea,select,[contenteditable]') && !$('search').hidden){event.preventDefault();openSearch();}
 if(event.key==='Escape' && !state.columnMenu && $('filters').classList.contains('search-open')){closeSearch();$('search-toggle').focus();}
});
function clearDetailActions() {
 const actions=$('detail-actions');if(actions)actions.replaceChildren();
}
function clearTaskDetail(changeURL=true) {
 saveDraft();
 state.selected='';state.detailSerial++;state.logSerial++;clearDetailActions();
 detailOpener=null;detailHome='';detailGoal='';$('detail').hidden=true;$('detail').classList.remove('expanded');markSelected();
 if(changeURL)address(home,'replace');
 if(changeURL)routeTask='';
 syncPolling();sizePanels();
}
// Closing a detail returns to the list it covered: selection cleared, focus on its opener.
function closeTaskDetail(opener=null) {
 const back={element:opener||detailOpener,task:state.selected,goal:detailGoal};
 clearTaskDetail();paintPagePanel();focusListTarget(back);
}
$('close-detail').onclick=()=>closeTaskDetail();
function paintExpand() {
  const button=$('expand'),expanded=$('detail').classList.contains('expanded');
  button.setAttribute('aria-label',expanded?'축소':'확대');
  button.innerHTML=V.icons[expanded?'collapse':'expand'];
}
$('expand').onclick=()=>{$('detail').classList.toggle('expanded');sizePanels();paintExpand();};
paintExpand();
const panelWidths=new Map();
function panelKey(panel) {
 return ['panelWidth',panel.id,screen,state.project||state.source||currentProject(),panel.id==='detail'?state.taskRef:(state.projectDetail||currentProject())].join(':');
}
function panelRange() {
 const width=$('stage').getBoundingClientRect().width;
 return {width,min:Math.max(35,420/width*100),max:Math.min(75,(width-480)/width*100)};
}
function sizePanels() {
 const {width,min,max}=panelRange();
 for(const panel of [$('detail'),$('page-detail')]) {
  const key=panelKey(panel);
  if(!panelWidths.has(key)){
   let share=50;try{const saved=Number(localStorage.getItem(key));if(Number.isFinite(saved)&&saved>=35&&saved<=75)share=saved;}catch{}
   panelWidths.set(key,share);
  }
  const value=width<900?100:Math.min(max,Math.max(min,panelWidths.get(key)));
  panel.style.setProperty('--panel-width',value+'%');
  const handle=panel.querySelector('.panel-size');
  handle.setAttribute('aria-valuemin',width<900?'100':min.toFixed(2));handle.setAttribute('aria-valuemax',width<900?'100':max.toFixed(2));
  handle.setAttribute('aria-valuenow',value.toFixed(2));handle.setAttribute('aria-valuetext',Math.round(value)+'%');
 }
 const panel=[$('detail'),$('page-detail')].find(panel=>!panel.hidden);
 $('content-wrap').inert=!!panel&&(width<900||panel.classList.contains('expanded'));
 // A closed detail discards its log, and its headings leave the observation with it.
 pruneRunHeads();
}
// A covered list cannot be touched; a returned one gets its own item back.
function focusListTarget(back) {
 const element=back?.element;
 if(element?.isConnected && !element.closest?.('[hidden]')){element.focus({preventScroll:true});return;}
 const matches=[...document.querySelectorAll('#content [data-task]')].filter(node=>node.dataset.task===back?.task);
 const slot=node=>node.closest('[data-graph-goal]')?.dataset.graphGoal||'';
 // The node that opened the detail is the one to take back, not the same Task in another Goal.
 const target=matches.find(node=>back?.goal && slot(node)===back.goal && !node.closest('[hidden]'))
  ||matches.find(node=>node.matches('tr[data-task]') && !node.closest('[hidden]'))
  ||matches.find(node=>!node.closest('[hidden]'))
  ||$('content')?.querySelector('.table-scroll');
 target?.focus({preventScroll:true});
}
function setPanelWidth(panel,value) {
 const {min,max}=panelRange();
 const share=Math.min(max,Math.max(min,value));panelWidths.set(panelKey(panel),share);
 remember(panelKey(panel),String(share));sizePanels();
}
for(const panel of [$('detail'),$('page-detail')]) {
 const handle=panel.querySelector('.panel-size');let drag=null;
 handle.addEventListener('keydown',event=>{
  if(!['ArrowLeft','ArrowRight'].includes(event.key))return;
  event.preventDefault();setPanelWidth(panel,parseFloat(panel.style.getPropertyValue('--panel-width'))+(event.key==='ArrowLeft'?1:-1));
 });
 handle.addEventListener('pointerdown',event=>{
  if(event.button!==0)return;
  event.preventDefault();drag={id:event.pointerId,start:parseFloat(panel.style.getPropertyValue('--panel-width')),x:event.clientX};handle.setPointerCapture(event.pointerId);
 });
 handle.addEventListener('pointermove',event=>{if(drag?.id===event.pointerId)setPanelWidth(panel,drag.start+(drag.x-event.clientX)/panelRange().width*100);});
 handle.addEventListener('pointerup',()=>{drag=null;});
 handle.addEventListener('pointercancel',()=>{if(drag)setPanelWidth(panel,drag.start);drag=null;});
 handle.addEventListener('lostpointercapture',()=>{drag=null;});
}
new ResizeObserver(sizePanels).observe($('stage'));
new MutationObserver(sizePanels).observe($('stage'),{subtree:true,attributes:true,attributeFilter:['hidden','class']});
$('detail-back').onclick=()=>closeTaskDetail();
$('raw').onclick=()=>{const raw=$('raw');raw.setAttribute('aria-pressed',String(raw.getAttribute('aria-pressed')!=='true'));state.logSerial++;state.logBusy=false;state.after=0;$('detail-log').replaceChildren();pruneRunHeads();loadLog();};
function detailTab(tab) {
 state.detailTab=['log','goal','task'].includes(tab)?tab:'log';
 for (const button of document.querySelectorAll('[data-detail-tab]')) {
  const active=button.dataset.detailTab===state.detailTab;
  button.classList.toggle('active',active);button.setAttribute('aria-selected',String(active));button.tabIndex=active?0:-1;
 }
 $('detail-log').hidden=state.detailTab!=='log';$('log-pane').hidden=state.detailTab!=='log';$('raw').hidden=state.detailTab!=='log';
 $('detail-goal').hidden=state.detailTab!=='goal';$('detail-overview').hidden=state.detailTab!=='task';
 if(state.detailTab==='goal')loadGoal();
 if(state.detailTab==='task' && state.task && state.taskDirty){state.taskDirty=false;refreshTask(state.serial).catch(fail);}
}
for (const button of document.querySelectorAll('[data-detail-tab]')) button.onclick=()=>{remember('detailTab',button.dataset.detailTab);detailTab(button.dataset.detailTab);};
$('detail').querySelector('nav').addEventListener('keydown',event=>{
  const tabs=[...document.querySelectorAll('[data-detail-tab]')];
  const index=tabs.indexOf(document.activeElement);
  if(index<0||!['ArrowLeft','ArrowRight','Home','End'].includes(event.key))return;
  event.preventDefault();
  const next=event.key==='Home'?0:event.key==='End'?tabs.length-1:(index+(event.key==='ArrowRight'?1:-1)+tabs.length)%tabs.length;
  const button=tabs[next];
  remember('detailTab',button.dataset.detailTab);detailTab(button.dataset.detailTab);button.focus();
});
$('log-copy').onclick=async()=>{
  const panel=state.detailTab==='goal'?$('detail-goal'):state.detailTab==='task'?$('detail-overview'):$('detail-log');
  try{await navigator.clipboard.writeText(panel?.innerText||'');}catch(error){fail(error);}
};
try {state.detailTab=localStorage.getItem('detailTab')||'log';}catch{}
detailTab(state.detailTab);
function get(path,format='json') {
 const id=++readID, controller=new AbortController(), origin=addressKey;
 const cancelled=()=>Object.assign(new Error('읽기 취소'),{cancelled:true,address:origin});
 // Finish locally even if a transport delivers its body after abort.
 const stopped=new Promise((_,reject)=>controller.signal.addEventListener('abort',()=>reject(cancelled()),{once:true}));
 const result=(async()=>{
  const response=await fetch(path,{cache:'no-store',signal:controller.signal});
  if(!response.ok)throw new Error(`${response.status}: ${await response.text()}`);
  return response[format]();
 })();
 const promise=Promise.race([result,stopped]).catch(error=>{throw controller.signal.aborted?cancelled():Object.assign(error,{address:origin});}).finally(()=>liveReads.delete(id));
 liveReads.set(id,{address:origin,controller,promise});return promise;
}
function closeToast(key) {
 for(const node of [...$('toasts').children])if(node.dataset.toastKey===key)removeToast(node);
 if(key==='engine')clearAreaError();
}
function removeToast(node) { clearTimeout(node.toastTimer);node.remove(); }
function armToast(node,ms=5000) {
 clearTimeout(node.toastTimer);node.toastLeft=ms;node.toastUntil=Date.now()+ms;
 node.toastTimer=setTimeout(()=>removeToast(node),ms);
}
function pauseToast(node) {
 if(!node.toastTimer)return;
 node.toastLeft=Math.max(0,node.toastUntil-Date.now());clearTimeout(node.toastTimer);node.toastTimer=0;
}
function resumeToast(node) { if(node.isConnected && node.toastLeft!=null && !node.dataset.toastStay)armToast(node,node.toastLeft); }
function toast(message,kind='error',key='',content=null,stay=false) {
 const old=[...$('toasts').children].find(node=>key?node.dataset.toastKey===key:kind==='error' && node.getAttribute('role')==='alert' && !node.dataset.toastKey && node.dataset.message===message);
 if(old)removeToast(old);
 const node=document.createElement('div');
 node.className='toast toast-'+kind;
 node.setAttribute('role',kind==='error'?'alert':'status');
 node.dataset.toastKey=key;node.dataset.message=message;
 if(stay||kind==='error')node.dataset.toastStay='true';
 const icon=document.createElement('span');icon.className='toast-icon';icon.setAttribute('aria-hidden','true');
 icon.innerHTML=V.icons[{error:'x',success:'check',done:'check',warn:'alert',warning:'alert',info:'alert'}[kind]||'alert'];
 const copy=document.createElement('div');copy.className='toast-copy';
 const title=document.createElement('strong');title.className='toast-title';title.textContent=message;copy.append(title);
 if(content){const desc=document.createElement('div');desc.className='toast-desc';desc.append(content);copy.append(desc);}
 node.append(icon,copy);
 if(key!=='partial') {
  const button=document.createElement('button');button.type='button';button.className='icon-btn toast-close';button.setAttribute('aria-label','알림 닫기');button.innerHTML=V.icons.x;
  button.onclick=()=>removeToast(node);node.append(button);
 }
 $('toasts').append(node);
 if(!stay && kind!=='error')armToast(node,5000);
 node.addEventListener('pointerenter',()=>pauseToast(node));
 node.addEventListener('pointerleave',()=>resumeToast(node));
 node.addEventListener('focusin',()=>pauseToast(node));
 node.addEventListener('focusout',event=>{if(!node.contains(event.relatedTarget))resumeToast(node);});
}
function fail(error,key='') { if(error.cancelled)return;toast(error.message,'error',key);leaveError(error.message,key,error.address??addressKey); }
function leaveError(message,key='',origin=addressKey) {
 if(origin!==addressKey)return;
 if(['refresh','partial','quota','login'].includes(key))return;
 if([...document.querySelectorAll('.error-text,.stale')].some(el=>el.textContent.includes(message)))return;
 let node=$('area-error');
 if(!node){node=document.createElement('p');node.id='area-error';node.className='callout error-text';node.setAttribute('role','status');$('content').before(node);}
 node.innerHTML=`${V.icons.alert}<span>${V.esc(message)}</span>`;
}
function clearAreaError() { $('area-error')?.remove(); }
function restartToasts(engine) {
 const r=engine.rebuild, messages={building:'새 바이너리 빌드 중',ready:'빌드 완료. 3분 안에 재시작됩니다.'};
 const message=messages[r?.stage] || (r?.stage==='failed'?`빌드 실패 · ${r.head.slice(0,8)} · ${r.error}`:'');
 const old=$('toasts').querySelector('[data-toast-key="rebuild"]');
 const mark=JSON.stringify(r??null), restarting=!!engine.restarting && engine.state!=='stopped';
 if(state.rebuildMark!==mark) {
  if(message)toast(message,r.stage==='failed'?'error':'info','rebuild',null,true);
  if(!r && old?.getAttribute('role')!=='alert')closeToast('rebuild');
  state.rebuildMark=mark;
 }
 if(state.engineRestarting!==restarting) {
  if(restarting)toast('엔진 재시작 중','info','engine-restart',null,true);else closeToast('engine-restart');
  state.engineRestarting=restarting;
 }
}
function paintIcons(){for(const el of document.querySelectorAll('[data-icon]:not(svg)'))el.innerHTML=V.icons[el.dataset.icon]||'';}
const touchLayout=window.matchMedia('(hover: none), (pointer: coarse)');
// One measurement of the visible viewport serves the shell and its floating surfaces (§2).
function viewportFit() {
 const view=window.visualViewport, style=document.documentElement.style;
 // A valid measurement is the visible page at scale 1 with finite, non-negative bounds (§2).
 const fit=!!view && view.scale===1 && Number.isFinite(view.width) && view.width>0 && Number.isFinite(view.height) && view.height>0 && Number.isFinite(view.offsetTop) && view.offsetTop>=0;
 if(!touchLayout.matches || !fit){style.removeProperty('--view-height');style.removeProperty('--view-top');return;}
 style.setProperty('--view-height',view.height+'px');
 style.setProperty('--view-top',view.offsetTop+'px');
}
window.addEventListener('resize',viewportFit);
window.visualViewport?.addEventListener('resize',viewportFit);
window.visualViewport?.addEventListener('scroll',viewportFit);
touchLayout.addEventListener('change',viewportFit);
viewportFit();
function touchRows() {
 const limit=touchLayout.matches?1:2;
 for(const cell of document.querySelectorAll('td[data-col=actions],.project-table td:last-child,.goal-group-actions>.bulk-execution')) {
  const region=cell.querySelector('.row-actions')||cell, prior=region.querySelector('.row-more');
  if(prior && region.dataset.actionLimit===String(limit))continue;
  if(prior){prior.before(...prior.querySelector('[popover]').children);prior.remove();}
  region.dataset.actionLimit=String(limit);
  const actions=[...region.querySelectorAll('button')];if(actions.length<=limit)continue;
  const more=document.createElement('span');more.className='row-more';
  const trigger=document.createElement('button');trigger.className='icon-btn';trigger.type='button';trigger.setAttribute('aria-label','행 동작 더 보기');trigger.setAttribute('aria-expanded','false');trigger.innerHTML=V.icons.more;
  const menu=document.createElement('div');menu.setAttribute('popover','auto');menu.className='row-menu';
  for(const action of actions.slice(limit))menu.append(action);
  trigger.onclick=event=>{event.stopPropagation();const r=trigger.getBoundingClientRect();menu.style.top=r.bottom+'px';menu.style.right=Math.max(8,window.innerWidth-r.right)+'px';menu.togglePopover();};
  menu.addEventListener('toggle',event=>{
   trigger.setAttribute('aria-expanded',String(event.newState==='open'));
   if(event.newState==='open'){
    menu.style.top=Math.max(8,Math.min(trigger.getBoundingClientRect().bottom,window.innerHeight-8-menu.offsetHeight))+'px';
    menu.querySelector('button:not(:disabled)')?.focus();
   }
  });
  menu.addEventListener('keydown',event=>V.menuKeys(event,menu,trigger,()=>menu.hidePopover()));
  more.append(trigger,menu);region.append(more);
 }
}
touchLayout.addEventListener('change',touchRows);
new MutationObserver(touchRows).observe($('content'),{subtree:true,childList:true});
Object.assign(state,{engineHTML:'',engineTimer:null,holding:null,preview:0});
function boardColumns(){return V.columnCount('board');}
function markSelected(){
 tableSizing.layout();paintScope();
 for(const tr of document.querySelectorAll('tr[data-task]'))tr.classList.toggle('selected',tr.dataset.task===state.selected);
 paintGraphSelection();
 for(const cell of document.querySelectorAll('#board tr.group td'))cell.colSpan=boardColumns();
 const back=detailReturn;detailReturn=null;if(back)focusListTarget(back);
}
function paintScope() {
 const d=boardData();if(!d)return;
 const scope=new Set(d.control.scope), own=currentProject();
 for(const row of document.querySelectorAll('#board tr[data-task],#goal-board tr[data-task]')) {
  const task=d.tasks.concat(d.graph_tasks||[]).find(t=>V.taskKey(t)===row.dataset.task);
  // The run-scope control is read for the console's own project only, so its scope marks only those rows.
  const mine=!!task && task.project===own;
  row.classList.toggle('in-scope',mine && !task.execution && d.control.mode==='until' && scope.has(task.goal+'/'+task.id));
  row.classList.toggle('scope-preview',mine && !task.execution && !V.taskEnded(task) && state.preview>0 && task.seq<=state.preview);
 }
}
for(const name of ['pointerover','focusin'])document.addEventListener(name,event=>{
 const button=event.target.closest('[data-action="run-until"][data-seq]');if(button){state.preview=Number(button.dataset.seq);paintScope();}
});
for(const name of ['pointerout','focusout'])document.addEventListener(name,event=>{
 if(event.target.closest('[data-action="run-until"][data-seq]')){state.preview=0;paintScope();}
});
function clearEngineWait() {
 const pending=state.enginePending;
 clearTimeout(state.engineTimer);state.engineTimer=null;state.enginePending=null;
 if(pending?.button)pending.button.disabled=false;
}
function engineReached(pending, d) {
 const engine=d.engine, control=d.control;
 if(!pending.sent)return false;
 if(pending.action==='engine-stop')return engine.state==='stopped';
 if(pending.action==='engine-start')return engine.state==='running' && !engine.restarting;
 if(pending.action==='run-halt')return engine.pid!==pending.child && engine.state==='running' && !engine.restarting && control.mode==='stopped';
 if(pending.action==='run-stop')return ['draining','stopped'].includes(control.mode);
 return engine.state==='running' && !engine.restarting && control.mode===(pending.action==='run-until'?'until':'running') && (pending.action!=='run-until' || control.target===pending.target);
}
function engineProgress(d) {
 const pending=state.enginePending;
 if(!pending)return;
 const reached=engineReached(pending,d);
 if(!reached && Date.now()<pending.until)return;
 clearEngineWait();
 if(!reached){const message=pending.action==='run-halt'?`긴급종료가 아직 끝나지 않았습니다 (자식 pid ${pending.child})`:'엔진 상태가 아직 바뀌지 않았습니다';toast(message,'error','engine');leaveError(message,'engine');}
}
function waitEngine(action, target, button) {
 state.enginePending={action,target,button,sent:false,child:0,until:Date.now()+(action==='run-halt'?60000:30000)};
 state.engineTimer=setTimeout(()=>{if(state.enginePending)header(state.snapshot);},action==='run-halt'?60000:30000);
 header(state.snapshot);
}
function header(d) {
 restartToasts(d.engine);
 $('engine-actions').setAttribute('aria-label','실행 제어 · '+d.project.name);$('quota-card').title='사용현황 · '+d.project.name;
 $('engine').title='엔진 · '+d.project.name;
 for (const key of ['running','blocked','pending']) {
  const node=document.querySelector(`#counts [data-count="${key}"] strong`);
  if (node) {node.textContent=key==='pending'?d.counts.pending+d.counts.ready:d.counts[key];document.querySelector(`#counts [data-count="${key}"] .name`).textContent=V.statusName(key);}
 }
 $('done-count').textContent=d.counts.done;
 const e=d.engine;
 engineProgress(d);
 const tip=`revision ${V.esc(e.revision)} · UI ${V.esc(e.ui_revision)} · restarts ${e.restarts} · last exit ${e.last_exit} · pid ${e.pid||'—'}`;
 engineMenu(e,tip,d.execution?.contract===1);
 const ctrl=`title="${tip} · UI를 띄운 터미널의 Ctrl+C는 엔진에도 전달됩니다."`;
 const pending=state.enginePending;
 const mode=e.state==='stopped'?'off':d.control.mode;
 const target=d.tasks.concat(d.graph_tasks||[]).find(t=>V.taskKey(t)===d.control.target) || d.goals.find(g=>g.id===d.control.target);
 const name=d.execution?.contract===1?'Task 실행 선택':mode==='off'?'엔진 꺼짐':mode==='until'?`여기까지 · ${d.control.target.includes('/')?'T-'+d.control.boundary:target?V.goalLabel(target):d.control.target}`:mode==='draining'?`종료 중 · 진행 ${d.counts.running}`:mode==='running'?'실행 중':'정지';
 let chip=$('run-mode');
 if(d.execution?.contract===1)chip?.remove();
 else {
  if(!chip){chip=document.createElement('span');chip.id='run-mode';chip.className='chip';$('toolbar-more').before(chip);}
  chip.textContent=d.project.name+' · '+name;chip.title=target?.title||d.control.target||name;
 }
 const action=pending?.action;
 const label=action==='run-halt'?'긴급종료 중…':action==='run-stop'||action==='engine-stop'?'종료 중…':'시작 중…';
 const attrs='class="btn run-toggle" '+ctrl+' disabled aria-busy="true"';
 const stopped=new Set(d.goals.filter(g=>g.stopped).map(g=>g.id)), scope=new Set(d.control.scope);
 const covered=mode==='until' && d.tasks.every(t=>V.taskEnded(t) || stopped.has(t.goal) || scope.has(V.taskKey(t)));
 let html='';
 if(d.execution?.contract!==1)html+=pending?V.actionButton(label,action,attrs):runButtons(mode,ctrl,covered);
 if(!state.holding && state.engineHTML!==html){$('engine-actions').innerHTML=html;state.engineHTML=html;bindHalt();}
 paintInbox(d);
 if(state.projects.length)browseHeader();
}
function engineMenu(e,tip,selective) {
 const pending=state.enginePending?.action, stopped=e.state==='stopped';
 const label=pending==='engine-start'?'켜는 중…':pending==='engine-stop'?'끄는 중…':stopped?'엔진 꺼짐':e.restarting?'엔진 재시작 중':'엔진 실행 중';
 $('engine').hidden=false;$('engine').title=tip;$('engine').setAttribute('aria-label','엔진 상태 · '+label);
 $('engine').innerHTML=`<span class="eng-dot ${e.restarting?'restarting':e.state}"></span><span class="eng-label">${label}</span>`;
 const primary=V.actionButton(stopped?'엔진 켜기':'엔진 끄기',stopped?'engine-start':'engine-stop',`role="menuitem" class="btn${stopped?'':' menu-danger'}" ${state.enginePending?'disabled':''} title="${stopped?(selective?'엔진을 켜면 Task 선택과 자동시작이 초기화되어 아무 Task도 실행하지 않습니다.':'엔진을 켜고 전체 Task를 시작합니다. UI를 띄운 터미널의 Ctrl+C는 엔진에도 전달됩니다.'):'엔진 프로세스를 끕니다. 진행 중 run은 끊기고 다음 시작 때 이어 갑니다.'}"`);
  const restart=V.actionButton('UI 재시작','ui-restart','role="menuitem" class="btn"');
  const reload=V.actionButton('다시 확인','engine-reload','role="menuitem" class="btn" title="설정·main·인증을 다시 확인하고 upstream을 fetch합니다. 사용량은 새로고침 버튼으로 조회합니다."');
  const html=stopped?primary+restart:reload+restart+'<div class="menu-sep" role="separator"></div>'+primary;
 if($('engine-menu').innerHTML!==html)$('engine-menu').innerHTML=html;
}
$('engine').onclick=()=>{
 const menu=$('engine-menu');
 if(menu.matches(':popover-open')){menu.hidePopover();return;}
 const rect=$('engine').getBoundingClientRect();
 menu.style.top=rect.bottom+4+'px';menu.style.right=Math.max(8,document.documentElement.clientWidth-rect.right)+'px';
 menu.showPopover();
};
$('engine-menu').addEventListener('toggle',event=>{$('engine').setAttribute('aria-expanded',String(event.newState==='open'));if(event.newState==='open'){const box=$('engine-menu').getBoundingClientRect();if(box.width>8&&box.bottom>window.innerHeight-8)$('engine-menu').style.top=Math.max(8,window.innerHeight-8-box.height)+'px';$('engine-menu').querySelector('button:not(:disabled)')?.focus();}});
$('engine-menu').addEventListener('keydown',event=>V.menuKeys(event,$('engine-menu'),$('engine'),()=>$('engine-menu').hidePopover()));
function runButtons(mode,ctrl,covered) {
 const start=mode!=='running' && !covered?V.actionButton('전체 시작','run-start',`class="btn btn-accent run-toggle" ${ctrl.slice(0,-1)} · ${mode==='until'?'줄을 지우고 전부 실행':mode==='draining'?'종료를 취소하고 계속 실행':'전체 시작'}"`):'';
 let html=mode==='until'?start:'';
 if(['running','until','draining'].includes(mode))html+=V.actionButton('긴급종료','run-halt','class="btn btn-danger halt" aria-label="긴급종료 (길게 누르기)" title="0.6초 길게 누르면 진행 중인 run을 바로 끊습니다. worktree는 남고 다음 시작 때 이어 갑니다."');
 html+=['running','until'].includes(mode)?V.actionButton('종료','run-stop','class="btn run-toggle" '+ctrl):start;
 return html;
}
const HOLD_MS=600;
function cancelHalt() {
 const hold=state.holding;if(!hold)return;
 clearTimeout(hold.timer);hold.button.classList.remove('holding');state.holding=null;
 if(state.snapshot)header(state.snapshot);
}
function beginHalt(button) {
 if(state.holding || state.writeBusy || state.enginePending || button.disabled)return;
 button.classList.add('holding');
 state.holding={button,timer:setTimeout(()=>{
  state.holding=null;button.classList.remove('holding');writeAction(button);
 },HOLD_MS)};
}
function bindHalt() {
 const button=$('engine-actions').querySelector('[data-action="run-halt"]');if(!button)return;
 button.addEventListener('pointerdown',event=>{if(event.button===0){event.preventDefault();beginHalt(button);}});
 button.addEventListener('keydown',event=>{if(['Enter',' '].includes(event.key)){event.preventDefault();if(!event.repeat)beginHalt(button);}});
 for(const name of ['pointerup','pointerleave','pointercancel','keyup','blur'])button.addEventListener(name,cancelHalt);
}
// The engine menu's writes; a UI restart or stop ends the console it is in.
for(const name of ['engine-start','engine-stop'])posted(name,{engine:true, send:()=>post('/engine/'+name.slice(7),{})});
for(const name of ['run-start','run-stop','run-halt','run-until'])
 posted(name,{engine:true, send:button=>post('/run/control',{action:name.slice(4),target:button.dataset.target||''})});
posted('engine-reload',{send:()=>post('/engine/reload',{}), note:()=>toast('엔진이 설정·main·인증을 다시 확인합니다','info')});
for(const name of ['ui-stop','ui-restart'])posted(name,{refresh:false});

Object.assign(state,{inboxHidden:new Set()});
const inboxTitle=n=>{
 const text=String(n.title||''),prefix={run_request:'🔧 ',decision:'🧭 ',engine_stopped:'🛑 '}[n.kind];
 const title=prefix&&text.startsWith(prefix)?text.slice(prefix.length):text;
 if(n.kind==='maestro'&&title==='Maestro')return V.roleName('maestro');
 return n.kind==='decision'?title.replace(/^(Maestro|Designer|Implementer|Reviewer|Briefer|Curator|Retro)(?= 결정| 판단)/i,name=>V.roleName(name.toLowerCase())):title;
};
function paintInbox(d) {
 const present=new Set(d.inbox.map(n=>n.key));
 for(const key of state.inboxHidden)if(!present.has(key))state.inboxHidden.delete(key);
 const shown=d.inbox.filter(n=>!state.inboxHidden.has(n.key));
 const focus=$('inbox').contains(document.activeElement)?document.activeElement?.closest('[data-action="inbox-dismiss"]')?.dataset.key:null;
 const kinds={needs_input:'질문',blocked:V.statusName('blocked'),maestro:V.roleName('maestro')+' 결정',decision:V.roleName('maestro')+' 결정',retro:'자가개선',design_ready:'설계 등록',engine_stopped:'엔진 정지',release:'release',auth_paused:'계정',push_failed:'전송 실패'};
 $('inbox-count').textContent=shown.length;
 const items=shown.map(n=>{
  const task=n.task?d.tasks.find(t=>t.goal===n.goal && t.id===n.task):null;
  const title=n.task?V.esc(V.taskLabel(task||{...n,id:n.task,title:n.task_title||inboxTitle(n)})):V.esc(inboxTitle(n));
  const body=V.esc(String(n.text||'').split('\n').slice(0,2).join('\n'));
  const line=`<div class="inbox-line"><span class="inbox-kind">${n.kind==='decision'?V.esc(inboxTitle(n)):kinds[n.kind]||V.esc(n.kind)}</span><strong data-user class="inbox-title">${title}</strong><span class="inbox-time">${V.timeTag(n.at)}</span></div>`;
  const text=line+(body?`<span data-user class="inbox-body">${body}</span>`:'');
  if (n.kind==='run_request') return `<div class="inbox-item"><div class="inbox-line"><span class="inbox-kind">명령 승인</span><strong data-user class="inbox-title">${V.esc(inboxTitle(n))}</strong><span class="inbox-time">${V.timeTag(n.at)}</span></div>${V.sourceBox(n.argv,true,'argv')}${n.text?V.sourceBox(n.text,true,'text'):''}<div class="dialog-actions">${[false,true].map(approve=>V.actionButton(approve?'승인':'거부','approve-command',`class="${approve?'btn-accent':''}" data-goal="${V.esc(n.goal)}" data-task-id="${V.esc(n.task)}" data-seq="${n.seq}" data-approve="${approve}" data-source="${V.esc(n.project||'')}"`)).join('')}</div></div>`;
  if (n.kind==='design_ready') return `<button class="inbox-item" data-action="design-open" data-chat="${n.chat}">${text}</button>`+V.actionButton('등록','design-register',`data-chat="${n.chat}" data-goal="${V.esc(n.goal)}" data-revision="${n.revision}"`);
  if (n.kind==='retro') return `<button class="inbox-item" data-action="design-chat" data-card="${V.esc(n.id)}">${text}</button>`;
  if (n.task) {
   const task=d.tasks.find(t=>t.goal===n.goal&&t.id===n.task), grant=task?.status==='blocked'&&['budget_exhausted: ','line_budget: '].some(prefix=>(task.blocked_reason||'').startsWith(prefix));
   return `<button class="inbox-item" data-task="${V.esc(n.goal+'/'+n.task)}">${text}</button>`+(grant?V.actionButton('예산 승인','grant',`data-grant-ref="${V.esc(n.goal+'/'+n.task)}" data-source="${V.esc(n.project||'')}"`):'');
  }
  if (n.kind==='auth_paused') return `<a class="inbox-item" href="/settings/accounts">${text}</a>`;
  if (n.url && /^https?:\/\//i.test(n.url)) return `<a class="inbox-item" href="${V.esc(n.url)}" target="_blank" rel="noopener noreferrer">${text}</a>`;
  return `<div class="inbox-item">${text}</div>`;
 }).map((item,i)=>`<div class="inbox-row">${item}<button class="icon-btn inbox-dismiss" data-action="inbox-dismiss" data-key="${V.esc(shown[i].key)}" aria-label="알림 지우기">${V.icons.x}</button></div>`).join('');
 $('inbox').innerHTML=items?`<div class="inbox-head"><strong>알림</strong><button class="small-label" data-action="inbox-dismiss-all">${V.icons.checkcheck}모두 읽음</button></div>${items}`:V.empty('볼 것이 없습니다');
 if(focus)[...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')].find(b=>b.dataset.key===focus)?.focus({preventScroll:true});
}
function dismissInbox(keys,button) {
 const buttons=[...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')],index=buttons.indexOf(button);
 const focus=index<0?null:(buttons[index+1]||buttons[index-1])?.dataset.key;
 for(const key of keys)state.inboxHidden.add(key);
 paintInbox(state.snapshot);
 ([...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')].find(b=>b.dataset.key===focus)||$('bell')).focus({preventScroll:true});
 post('/inbox/dismiss',{keys}).catch(error=>{
  for(const key of keys)state.inboxHidden.delete(key);
  paintInbox(state.snapshot);fail(error);
 });
}
// Each inbox card's actions read the card's own data.
onAction('design-open', async button=>{showInbox(false);await navigate('/design/'+button.dataset.chat);});
onAction('inbox-dismiss', button=>dismissInbox([button.dataset.key],button));
onAction('inbox-dismiss-all', button=>dismissInbox([...$('inbox').querySelectorAll('[data-action="inbox-dismiss"]')].map(b=>b.dataset.key),button));
posted('approve-command',{send:button=>post('/task/approve_run',{goal:button.dataset.goal,task:button.dataset.taskId,seq:Number(button.dataset.seq),approve:button.dataset.approve==='true'},button.dataset.source||'')});
posted('design-register',{send:async button=>{
 const result=await post('/design/register',{chat:Number(button.dataset.chat),goal:button.dataset.goal,revision:Number(button.dataset.revision)});
 if(result.status!==200)throw new Error(result.error);
 toast(`Goal ${result.goal}를 등록했습니다.`+(result.warning?' '+result.warning:''),'info');
 return result;
}});
posted('design-chat',{send:async button=>{
 const card=state.snapshot.inbox.find(n=>n.kind==='retro'&&n.id===button.dataset.card);
 if(!card)throw new Error('카드가 더 이상 열려 있지 않습니다.');
 const result=await post('/design/send',{chat:0,text:`retro 카드 ${card.id}를 상담하자`,attachments:[{name:card.id+'.md',mime:'text/plain',data:card.source}]});
 if(result.status!==200)throw new Error(result.error||'설계 상담을 열지 못했습니다.');
 showInbox(false);navigate('/design/'+result.chat);return result;
}});
posted('retro-run',{send:()=>post('/retro/run',{})});

Object.assign(state,{quotaHTML:null,quotaOpen:false,quotaTimer:null});
function quotas() {
 quotaProgress();
 const q=V.quotaChoice(state.quotas,state.quota);
 if (!q) return;
 if(!$('quota-menu')) {
  $('quota-card').setAttribute('aria-label','사용현황');
  $('quota-card').innerHTML='<details id="quota-menu"><summary title="사용현황"></summary><div id="quota-list"></div></details>';
  $('quota-menu').addEventListener('keydown',event=>V.menuKeys(event,$('quota-menu'),$('quota-menu').querySelector('summary'),()=>{$('quota-menu').open=false;}));
   $('quota-menu').addEventListener('toggle',()=>{
   const open=$('quota-menu').open;
   if(open===state.quotaOpen)return;
   state.quotaOpen=open;
   if(open)refreshQuota();
  });
 }
 const top=[...(q.windows||[])].sort((a,b)=>b.used_percent-a.used_percent)[0];
 const pct=top?`<strong class="quota-pct">${Math.round(top.used_percent)}%</strong><span class="chip">${V.esc(top.label)}</span>`:q.kind==='api_key'?`<strong class="quota-pct">${V.esc(V.keyCredits(q))}</strong>`:'<small>한도 정보 없음</small>';
 const error=(q.tracked!==false && q.error)||state.quotaReadError;
 const summary=`<i class="dot ${q.connected?'on':''}"></i><span class="quota-text"><span class="quota-who">${V.esc(V.providerName(q.provider))} · ${V.esc(V.quotaName(q.name,q.key)||'계정 '+q.rank)}</span>${pct}${error?V.stale(q.observed_at,error):''}</span>`;
 const node=$('quota-menu').querySelector('summary');
 if(node.innerHTML!==summary)node.innerHTML=summary;
 // One refresh at the earliest known reset, panel open or not; no polling.
 const next=Math.min(...state.quotas.flatMap(row=>(row.windows||[]).map(w=>Date.parse(w.resets_at))).filter(t=>t>Date.now()));
 if(next!==state.quotaResetAt){clearTimeout(state.quotaResetTimer);state.quotaResetAt=next;state.quotaResetTimer=Number.isFinite(next)?setTimeout(refreshQuota,Math.min(next-Date.now()+1000,2**31-1)):null;}
 const pending=state.snapshot.engine.state!=='stopped'&&state.quotaPending, status=state.snapshot.engine.state==='stopped'?'엔진 정지':pending?'조회 중…':state.quotaError||state.quotaReadError;
 const shown=state.quotas.map(row=>({...row,error:row.error||state.quotaReadError}));
 const groups=[...new Set(shown.map(row=>row.provider))].map(provider=>`<section class="quota-provider"><h3>${V.esc(V.providerName(provider))}</h3>${shown.filter(row=>row.provider===provider).sort((a,b)=>a.rank-b.rank).map(row=>V.quotaDetails(row,q.key)).join('')}</section>`).join('');
 const html=`${status?`<span class="quota-status ${pending?'pending':''}" role="status" tabindex="0" aria-label="${V.esc(status)}" data-tip="${V.esc(status)}">${pending?V.icons.refresh:V.icons.alert}</span>`:''}${groups}${V.judgeLine(state.snapshot.judge)}`;
 if (html===state.quotaHTML) return;
 const scrollTop=$('quota-list').scrollTop||0;
 const focusKey=document.activeElement?.closest('[data-quota]')?.dataset.quota, focusLink=document.activeElement?.closest('a')?.getAttribute('href');
 $('quota-list').innerHTML=html;state.quotaHTML=html;
 if(focusKey){const card=[...$('quota-list').querySelectorAll('[data-quota]')].find(card=>card.dataset.quota===focusKey);(focusLink?card?.querySelector('a'):card)?.focus({preventScroll:true});}
 $('quota-list').scrollTop=scrollTop;
}

onAction('quota', ()=>refreshQuota());
// Every table starts in its default order: the empty order is distinct from choosing that column.
function resetTables() {
 state.runningChip='';
 state.tableOrders={board:{sort:'',dir:'',filters:{goal:new Map()}},goals:{sort:'',dir:'',filters:{status:new Map()}},done:{sort:'',dir:'',filters:{goal:new Map()}}};
 T.resetOrders(document);
}
resetTables();
const boardScreen=()=>state.boardView==='goals'?'goals':'board';
const boardOrder=()=>state.tableOrders[boardScreen()];
const columnOrder=()=>screen==='done'?state.tableOrders.done:boardOrder();
// The server's own default order for 작업 이력 is what the empty order shows.
const doneQuery=()=>{const order=state.tableOrders.done;return {sort:order.sort||'completed',dir:order.dir||'desc'};};
const columnValue=(t,column)=>column==='goal'?V.goalKey(t):V.taskStatus(t);
const columnLabel=(t,column,value)=>column==='goal'?V.goalLabel({id:t.goal,seq:t.goal_seq,title:t.goal_title},true):V.statusName(value);
const hasColumnFilter=()=>Object.values(boardOrder().filters).some(values=>values.size);
const columnMatches=(t,except='')=>Object.entries(boardOrder().filters).every(([column,values])=>column===except || !values.size || values.has(columnValue(t,column)));
// The default board order is the ID order, and a chosen column reverses only when it asks to.
function compareTasks(a,b) {
 const {sort,dir}=boardOrder();
 const n=sort==='task'?(a.title||'').localeCompare(b.title||'','ko'):sort==='goal'?(a.goal_seq||0)-(b.goal_seq||0):sort==='status'?V.taskStatuses.indexOf(V.taskStatus(a))-V.taskStatuses.indexOf(V.taskStatus(b)):a.seq-b.seq;
 return (sort && dir==='desc'?-n:n)||a.seq-b.seq;
}
function paintBoardHead() {
 const table=document.querySelector('[data-table="'+boardScreen()+'"]');if(!table)return;
 const head=table.querySelector('thead'), order=boardOrder(), key=[order.sort,order.dir,...Object.values(order.filters).map(values=>values.size)].join('/');
 if(table.dataset.order!==key) {
  const next=document.createElement('thead');
  next.innerHTML=T.tableHead(boardScreen(),{...order,arrow:V.icons.down,filterIcon:V.icons.filter});
  // Keep live buttons and sizing handles, including their focus and fitted ARIA values.
  for(const cell of next.querySelectorAll('th[aria-sort]')) {
   const current=head.querySelector('[data-col="'+cell.dataset.col+'"]');
   current.setAttribute('aria-sort',cell.getAttribute('aria-sort'));
   current.querySelector('[data-sort]').innerHTML=cell.querySelector('[data-sort]').innerHTML;
  }
  for(const filter of next.querySelectorAll('[data-column-filter]')) {
   const current=head.querySelector('[data-column-filter="'+filter.dataset.columnFilter+'"]');
   for(const attr of ['aria-label','aria-pressed'])current.setAttribute(attr,filter.getAttribute(attr));
  }
  table.dataset.order=key;
 }
 for(const filter of head.querySelectorAll('[data-column-filter]'))filter.setAttribute('aria-expanded',String(state.columnMenu?.column===filter.dataset.columnFilter));
 paintColumnFilter();
}
function closeColumnFilter() {
 if(!state.columnMenu)return;
 const {root,column}=state.columnMenu;root.remove();state.columnMenu=null;
 const button=document.querySelector('[data-column-filter="'+column+'"]');
 button?.setAttribute('aria-expanded','false');button?.focus({preventScroll:true});
}
function paintColumnFilter() {
 const menu=state.columnMenu;if(!menu)return;
 const selected=columnOrder().filters[menu.column], options=new Map();
 if(screen==='done') {
  for(const {value,label,count} of state.browse?.goal_options||[])options.set(value,[value,label,count]);
 } else {
  const d=boardData(), rows=boardScreen()==='board'?d.tasks:(d.goal_tasks||[...d.tasks,...(d.graph_tasks||[])]);
  for(const t of rows.filter(t=>V.taskMatches(t,state.query.toLowerCase()) && columnMatches(t,menu.column))) {
   const key=columnValue(t,menu.column), item=options.get(key)||[key,columnLabel(t,menu.column,key),0];item[2]++;options.set(key,item);
  }
 }
 for(const [key,label] of selected)if(!options.has(key))options.set(key,[key,label,0]);
 const fixed=menu.column==='status'?V.taskStatuses:null;
 menu.options=fixed?fixed.map(key=>options.get(key)||[key,V.statusName(key),0]):[...options.values()].filter(([,label])=>label.toLowerCase().includes(menu.input.value.toLowerCase()));
 menu.list.innerHTML=T.columnFilter(menu.options,selected,V.esc,V.icons.check);
 menu.index=Math.min(menu.index,menu.options.length-1);
 const active=menu.list.querySelectorAll('[role="option"]')[menu.index];
 if(active){active.classList.add('active');menu.focus.setAttribute('aria-activedescendant',active.id);active.scrollIntoView({block:'nearest'});}
 else menu.focus.removeAttribute('aria-activedescendant');
}
function openColumnFilter(button) {
 const column=button.dataset.columnFilter, same=state.columnMenu?.column===column;
 closeColumnFilter();if(same)return;
 const root=document.createElement('div');root.className='column-menu';root.setAttribute('popover','manual');
 root.innerHTML=T.columnMenu(T.columns[column].label,column==='goal');
 document.body.append(root);
 const rect=button.getBoundingClientRect();root.style.left=Math.max(8,Math.min(rect.left,window.innerWidth-288))+'px';root.style.top=rect.bottom+'px';
 const input=root.querySelector('input'), list=root.querySelector('[role="listbox"]');
 state.columnMenu={root,column,input,list,focus:input||list,options:[],index:input?-1:0};
 root.showPopover();paintColumnFilter();state.columnMenu.focus.focus();button.setAttribute('aria-expanded','true');
}
function toggleColumnValue(key) {
 const menu=state.columnMenu, selected=columnOrder().filters[menu.column], option=menu.options.find(([value])=>value===key);
 if(selected.has(key))selected.delete(key);else selected.set(key,option[1]);
 paintColumnFilter();refreshColumnRows();
}
function refreshColumnRows() {
 if(screen!=='done'){board();return;}
 state.page=1;home=listPath('/done');address(state.selected?taskAddress(state.selected):home);view(++state.serial).catch(fail);
}
function board() {
 boardTools();
 if(state.boardView==='goals')return goalBoard();
 if(state.boardView==='graph')return graphBoard();
 if (!$('board')) $('content').innerHTML=V.boardTable();
 const rows=boardData().tasks.filter(columnMatches);
 const body=$('board').querySelector('tbody'), existing=new Map([...body.querySelectorAll('tr[data-task]')].map(tr=>[tr.dataset.task,tr]));
 const focused=body.contains(document.activeElement)?document.activeElement:null;
 const focusedChip=focused?.closest('[data-running-chip]')?.dataset.runningChip;
 const focusedGroup=focused?.closest('[data-group]')?.dataset.group;
 const focusedRun=focused?.closest('[data-group-action]')?.dataset.groupAction;
 const focusedCommand=focused?.closest('[data-execution-key]')?.dataset.executionKey;
 const statuses=['running','blocked','pending'];let visible=0;
 for (const status of statuses) {
  let group=$('group-'+status);
  if (!group) {group=document.createElement('tr');group.id='group-'+status;group.className='group';group.dataset.collapsed='false';}
  const tasks=rows.filter(t=>V.taskStatus(t)===status || status==='running' && V.taskStatus(t)==='paused').sort(compareTasks), collapsed=group.dataset.collapsed==='true', html=V.groupRow(status,tasks.length,collapsed,boardColumns(),tasks.filter(t=>V.taskStatus(t)==='paused').length,state.runningChip,groupAction(status));
  if(group.innerHTML!==html)group.innerHTML=html;
  group.hidden=!tasks.length;body.append(group);
  const shown=tasks.filter(t=>status!=='running' || !state.runningChip || V.taskStatus(t)===state.runningChip);visible+=shown.length;
  for (const raw of shown) {
   const t=executionTask(raw);
   const key=V.taskKey(t), row=existing.get(key)||document.createElement('tr'), html=V.taskRow(t,boardData().tasks,boardRowsControl(t),boardEngine(),rowProject(t));
   row.dataset.task=key;row.tabIndex=0;row.setAttribute('role','button');row.setAttribute('aria-label',rowLabel(t));row.hidden=collapsed;
   if (row.innerHTML!==html) row.innerHTML=html;
   body.append(row);existing.delete(key);
  }
 }
 for (const row of existing.values()) row.remove();
  paintGroupResult();
 $('board-empty').hidden=visible>0;
 if(!visible)$('board-empty').innerHTML=V.empty(state.query||hasColumnFilter()||state.runningChip?'일치하는 Task가 없습니다.':'Task가 없습니다.',state.query||hasColumnFilter()||state.runningChip?'filter':'projects');
 paintBoardHead();
 if(focusedChip) {
  const group=$('group-running'), target=!group.hidden?(group.querySelector(`[data-running-chip="${focusedChip}"]`)||group.querySelector('[data-group]')):statuses.slice(1).map(status=>$('group-'+status)).find(group=>!group.hidden)?.querySelector('[data-group]');
  (target||$('board').closest('.table-scroll')).focus({preventScroll:true});
 }
 else if(focused && body.contains(focused))focused.focus({preventScroll:true});
 else if(focusedGroup)body.querySelector(`[data-group="${focusedGroup}"]`)?.focus({preventScroll:true});
 else if(focusedRun)groupFocus(focusedRun)?.focus({preventScroll:true});
 else if(focusedCommand)focusExecution(body,focusedCommand);
 markSelected();
}
function boardTools() {
 if(!$('page-tools').querySelector('[data-board-view]'))$('page-tools').innerHTML=`<nav class="segments" aria-label="보드 보기"><button data-board-view="status">${V.icons.list}상태별</button><button data-board-view="goals">${V.icons.layers}Goal별</button><button data-board-view="graph">${V.icons.graph}그래프</button></nav>`;
 for(const button of $('page-tools').querySelectorAll('[data-board-view]')) {
  const active=button.dataset.boardView===state.boardView;
  button.classList.toggle('active',active);button.setAttribute('aria-pressed',String(active));
 }
}
function doneTools() {
 if(!$('page-tools').querySelector('[data-done-view]'))$('page-tools').innerHTML=`<nav class="segments" aria-label="작업 이력 보기"><button data-done-view="goals">${V.icons.layers}Goal별</button><button data-done-view="tasks">${V.icons.list}Task별</button></nav>`;
 for(const button of $('page-tools').querySelectorAll('[data-done-view]')) {
  const active=button.dataset.doneView===state.doneView;
  button.classList.toggle('active',active);button.setAttribute('aria-pressed',String(active));
 }
}
function paintDone() {
 const root=$('content'), html=V.doneTable(state.browse,state.doneOpen,state.tableOrders.done,!!state.query||!!state.tableOrders.done.filters.goal.size);
 if(!$('prev') || html!==state.doneHTML) {
  const focused=document.activeElement?.closest('[data-done-goal]')||document.activeElement, focus=state.doneFocus||(['doneGoal','sort','columnFilter','size','task'].map(key=>[key,focused?.dataset[key]]).find(([,value])=>value)), left=root.querySelector('.table-scroll')?.scrollLeft||0;
  root.innerHTML=html;state.doneHTML=html;state.doneFocus=null;
  if(focus){const [key,value]=focus;[...root.querySelectorAll('[data-done-goal],[data-sort],[data-column-filter],[data-size],[data-task]')].find(el=>el.dataset[key]===value)?.focus({preventScroll:true});}
  const wrap=root.querySelector('.table-scroll');if(wrap)wrap.scrollLeft=left;
 }
 for(const filter of root.querySelectorAll('[data-column-filter]'))filter.setAttribute('aria-expanded',String(state.columnMenu?.column===filter.dataset.columnFilter));
 paintColumnFilter();markSelected();tableSizing.layout();
 $('prev').onclick=()=>{state.page--;navigate(listPath('/done'));};$('next').onclick=()=>{state.page++;navigate(listPath('/done'));};
}
function toggleDoneGoal(key) {
 if(state.doneOpen.has(key))state.doneOpen.delete(key);else state.doneOpen.add(key);
 paintDone();
}
function goalFold(g) {return state.goalFolds.get(V.goalKey(g)) ?? ['done','closed'].includes(g.status);}
function goalRows(id) {
 const item=state.goalTasks.get(id);
 return item && (item.done || item.snapshot===state.snapshot)?item:null;
}
async function readGoalTasks(id) {
 if(state.goalBusy.has(id))return;
 const snapshot=state.snapshot, serial=state.serial;
 state.goalBusy.add(id);
 try {
  const [project,goal]=id.split('/');
  const data=await get(sourcePath('/api/goal/'+encodeURIComponent(goal),project));
  if(serial!==state.serial)return;
  if(!state.goalFolds.get(id) || data.status==='done')state.goalTasks.set(id,{done:data.status==='done',snapshot,rows:data.tasks.map(t=>({...t,goal,project}))});
 }catch(error){
  if(error.cancelled || serial!==state.serial)return;
  fail(error);
  if(!state.goalFolds.get(id))state.goalTasks.set(id,{done:false,snapshot,rows:[],error:true});
 }finally{
  state.goalBusy.delete(id);
  if(screen==='tasks' && state.boardView==='goals')goalBoard();
 }
}
function focusExecution(root,key) {
 const button=[...root.querySelectorAll('[data-execution-key]')].find(b=>b.dataset.executionKey===key);
 const target=button?.disabled?(button.closest('tr')||root):button;
 if(target){if(target===root)target.tabIndex=-1;target.focus({preventScroll:true});}
}
function boardFocus(root,selectors) {
 const focused=document.activeElement;
 if(root.contains(focused) && focused?.dataset.executionKey)return {command:focused.dataset.executionKey};
 if(!root.contains(focused) || !focused.matches(selectors))return null;
 return {task:focused.dataset.task,group:focused.dataset.goalGroup,goal:focused.closest('[data-graph-goal]')?.dataset.graphGoal};
}
function focusBoard(root,focus,selectors) {
 if(!focus)return;
 if(focus.command){focusExecution(root,focus.command);return;}
 const target=[...root.querySelectorAll(selectors)].find(el=>(focus.task?el.dataset.task===focus.task:el.dataset.goalGroup===focus.group) && el.closest('[data-graph-goal]')?.dataset.graphGoal===focus.goal);
 target?.focus({preventScroll:true});
}
// Only the console's own project has its run-scope control in the screen data; another
// project's rows carry no old-scope control, so their actions cannot target the wrong one.
Object.assign(state,{goalBusy:new Set(),goalBoardHTML:'',graphHTML:'',graphSerial:0});
const ownScope=project=>project===currentProject()?state.snapshot.control:null;
function boardRowsControl(t) {return ownScope(t.project);}
function boardEngine() {return state.snapshot.engine.state;}
// A board spanning every project names each row's project, so two identical Goal/Task
// numbers stay distinguishable before their actions are used.
function rowProject(t) {return state.project?'':t.project_name||t.project||'';}
function rowLabel(t) {return [rowProject(t),V.taskLabel(t),V.statusName(V.taskStatus(t))].filter(Boolean).join(' · ');}
function goalBoard() {
 if(!$('goal-board')){$('content').innerHTML=V.goalBoardTable();state.goalBoardHTML='';}
 const d=boardData(), all=[...d.tasks,...(d.graph_tasks||[])];
 const q=state.query.toLowerCase();
 const matches=t=>V.taskMatches(t,q) && columnMatches(t);
 const finished=d.goals.filter(g=>['done','closed'].includes(g.status));
 const expanded=state.goalFolds.get('@finished')===false;
 let html='';
 const open=d.goals.filter(g=>!['done','closed'].includes(g.status));
 for(let g of [...open,null,...(expanded?finished:[])]) {
  if(!g){if(finished.length)html+=V.finishedGoals(finished.length,!expanded);continue;}
  g={...g,execution_ui:bulkTarget('goal',g.project,g.id,g.execution)};
  const ended=['done','closed'].includes(g.status);
  const folded=goalFold(g);
  const id=V.goalKey(g), current=state.browse?{rows:d.goal_tasks.filter(t=>V.goalKey(t)===id)}:ended?goalRows(id):null;
  if(ended && !folded && !current)readGoalTasks(id);
  // Keep the displayed rows while a closed Goal is being checked again.
  const item=ended?(current||state.goalTasks.get(id)):null;
  const rows=(state.browse?current.rows:ended?item?.rows||[]:all.filter(t=>t.goal===g.id && t.project===g.project)).filter(matches).sort(compareTasks).map(t=>executionTask(t));
  if((q || hasColumnFilter()) && !rows.length)continue;
  html+=V.goalGroup(g,folded,d.goals,state.goalPending);
  if(folded)continue;
  if(ended && (!item || item.error))html+=`<tr><td colspan="${V.columnCount('goals')}" class="muted">${item?.error?'불러오지 못함 — 다시 펼치세요':'불러오는 중…'}</td></tr>`;
  else html+=rows.map(t=>V.goalTaskRow(t,all,boardRowsControl(t),boardEngine())).join('');
 }
 const body=$('goal-board').querySelector('tbody');
 const filtered=q || hasColumnFilter();
 $('goal-empty').hidden=filtered?(d.goal_tasks||all).some(matches):d.goals.length>0;
 if(!$('goal-empty').hidden)$('goal-empty').innerHTML=V.empty(filtered?'일치하는 Task가 없습니다.':'열린 Goal이 없습니다.',filtered?'filter':'projects');
 paintBoardHead();
 if(html!==state.goalBoardHTML) {
  const focus=boardFocus(body,'[data-task],[data-goal-group]');
  body.innerHTML=html;state.goalBoardHTML=html;
  focusBoard(body,focus,'[data-task],[data-goal-group]');
 }
 markSelected();
}
function toggleGoalGroup(id) {
 const g=boardData().goals.find(g=>V.goalKey(g)===id);
 const folded=id==='@finished'?state.goalFolds.get(id)!==false:goalFold(g);
 state.goalFolds.set(id,!folded);
 if(!folded && !state.goalTasks.get(id)?.done)state.goalTasks.delete(id);
 goalBoard();
}
async function graphBoard() {
 if(!$('board-graph')){$('content').innerHTML='<div id="board-graph" class="board-graph"></div>';state.graphHTML='';}
 const root=$('board-graph'), generation=++state.graphSerial, serial=state.serial, snapshot=state.snapshot;
 const scope=JSON.stringify([state.project,state.query]);
 const current=()=>generation===state.graphSerial && serial===state.serial && snapshot===state.snapshot && root===$('board-graph') && screen==='tasks' && state.boardView==='graph' && scope===JSON.stringify([state.project,state.query]);
 const d=boardData(), q=state.query.toLowerCase(), active=new Set();
 const sources=d.graph_sources||[{tasks:d.tasks,graph_tasks:d.graph_tasks||[]}];
 try {
  const work=sources.map(s=>{
   const all=[...s.tasks,...s.graph_tasks], nodes=V.graphNodes(all,q), goals=d.goals.filter(g=>g.project===s.project).map(g=>({...g,execution_ui:bulkTarget('goal',g.project,g.id,g.execution)}));
   for(const {g} of V.graphGroups(nodes,goals,q))active.add(V.goalKey(g));
   if(!nodes.length)return '';
   return V.boardGraph(nodes,goals,q,state.graphCache);
  });
  for(const key of state.graphCache.keys())if(!active.has(key))state.graphCache.delete(key);
  const parts=await Promise.all(work);
  if(!current())return;
  const html=parts.join('')||V.empty(q?'일치하는 Task가 없습니다.':'열린 Goal이 없습니다.',q?'filter':'projects');
  if(html!==state.graphHTML) {
   const focus=boardFocus(root,'.graph-node[data-task]');
   const scrolls=new Map([...root.querySelectorAll('[data-graph-scroll]')].map(el=>[el.dataset.graphScroll,el.scrollLeft]));
   root.innerHTML=html;state.graphHTML=html;
   for(const el of root.querySelectorAll('[data-graph-scroll]'))el.scrollLeft=scrolls.get(el.dataset.graphScroll)||0;
   focusBoard(root,focus,'.graph-node[data-task]');
  }
  markSelected();paintGraphSelection();
 }catch(error){if(current()){state.graphPick=null;paintGraphSelection();fail(error);}}
}
function paintGraphSelection() {
 const root=$('board-graph');
 if(!root)return;
 const nodes=[...root.querySelectorAll('.graph-node[data-task]')], pick=state.graphPick;
 const chosen=nodes.find(n=>n.dataset.task===pick?.task && n.closest('[data-graph-goal]').dataset.graphGoal===pick.goal);
 if(!chosen)state.graphPick=null;
 for(const n of nodes){n.setAttribute('aria-pressed',String(n===chosen));n.classList.toggle('selected',n===chosen);}
 for(const group of root.querySelectorAll('[data-graph-goal]')) {
  const layer=group.querySelector('.graph-overlay');layer.replaceChildren();
  if(group.dataset.graphGoal!==state.graphPick?.goal)continue;
  for(const edge of group.querySelectorAll('[data-edge-source]')) {
   if(edge.dataset.edgeSource!==state.graphPick.task && edge.dataset.edgeTarget!==state.graphPick.task)continue;
   const copy=edge.cloneNode(true);copy.removeAttribute('data-edge-source');copy.removeAttribute('data-edge-target');
   copy.setAttribute('class','graph-highlight'+(edge.classList.contains('wait')?' wait':edge.classList.contains('cross') && !edge.classList.contains('tip')?' cross':''));
   if(copy.hasAttribute('marker-end'))copy.setAttribute('marker-end',`url(#${layer.dataset.marker})`);
   layer.append(copy);
  }
 }
}
function selectGraphNode(node) {
 const pick={goal:node.closest('[data-graph-goal]').dataset.graphGoal,task:node.dataset.task};
 state.graphPick=state.graphPick?.goal===pick.goal && state.graphPick.task===pick.task?null:pick;
 paintGraphSelection();
}
// A Goal command's pending mark is what both the goal board and the compare screen draw.
for(const name of ['goal-stop','goal-start'])
 posted(name,{goalPending:true, send:button=>post('/run/goal',{goal:button.dataset.goal,action:name.slice(5)},button.dataset.source||'')});

Object.assign(state,{settingsBusy:false});
async function routeDetail() {
 if(!routeTask || location.pathname!=='/task/'+routeTask)return;
 const key=(state.source||currentProject())+'/'+routeTask;
 if(state.selected!==key || state.runFocus)await openTask(key,false);
 else if(detailAddress!==addressKey) {
  detailAddress=addressKey;
  if(!state.task){await openTask(key,false);return;}
  await refreshTask(state.serial);if(state.detailTab==='goal')await loadGoal();await loadLog();
  for(const line of $('detail-log').querySelectorAll('.event[aria-expanded="true"]'))showEventBody(line);
 }
}
async function view(serial,redraw=false) {
 if(!state.snapshot)return;
 // Let cancelled owners release busy flags before the new screen reads.
 await Promise.allSettled(retiredReads);if(serial!==state.serial)return;
 if(!state.projects.length){const data=await get('/api/projects');if(serial!==state.serial)return;state.projects=data.projects;}
 browseHeader();
 await screenByName(screen)?.draw?.(serial,redraw);
}
async function doneScreen(serial) {
 const order=doneQuery(), query=new URLSearchParams({project:state.project,q:state.query,view:state.doneView,sort:order.sort,dir:order.dir,page:String(state.page)});
 for(const value of state.tableOrders.done.filters.goal.keys())query.append('goal',value);
 const data=await get('/api/project-done?'+query);
 if (serial!==state.serial) return;
 state.projects=data.projects;state.browse=data;browseHeader(data);syncPolling();doneTools();
 if(tableSizing.active){state.tablePending=true;return;}
 if(state.doneReveal){state.doneOpen.add((state.source||currentProject())+'/'+routeTask.split('/')[0]);state.doneReveal=false;}
 paintDone();await routeDetail();
}
async function usageScreen(serial) {
 const by=state.usage;
 const data=await get('/api/usage?by='+by);
 if (serial!==state.serial) return;
 if (by!==state.usage) return;
 $('page-tools').innerHTML=`<nav class="segments" aria-label="사용량 분류">${[['goal','Goal별','layers'],['stage','역할별','users'],['model','모델별','cpu']].map(([k,v,icon])=>`<button data-usage="${k}" class="${by===k?'active':''}">${V.icons[icon]}${v}</button>`).join('')}</nav>`;
  $('page-summary').textContent=V.usageSummary(data.total);
  $('content').innerHTML=V.usage(data,state.snapshot.goals,by)+V.judgeUsage(data.judge);paintPagePanel();
}
async function settingsScreen(serial,redraw) {
  if(route==='/settings/theme'){if(redraw||!document.querySelector('#theme-editor'))paintSettings(state.settings||{});return;}
 if (state.settings && !state.settingsDirty && !state.loginPending && route==='/settings/notify' && !redraw) {
  const data=await get('/api/settings');
  if(serial!==state.serial)return;
  state.settings.telegram=data.telegram;updateRetroStatus(data.retro);
  $('telegram-state').innerHTML=V.telegramState(data.telegram);
  state.settingsDirty=false;
  return;
 }
 if (!state.settings || state.settingsDirty || state.loginPending) {
  // Snapshot wakes neither cancel this read nor start another model query.
  // Never replace the rows under a drag or a column gesture; their end re-reads the file.
  if(state.settingsBusy || state.dragging)return;
  if(tableSizing.active){state.settingsDirty=true;state.tablePending=true;return;}
  if(state.saveBusy || state.saveQueue.size)return;
  state.settingsBusy=true;
  const settingsSerial=state.settingsSerial;
  try {
   const data=await get('/api/settings?profiles=1');
   if(settingsSerial!==state.settingsSerial)return;
   // A drag that began while this read was in flight keeps its rows; the read is redone after the drop.
   if(state.dragging){state.settingsDirty=true;return;}
   // A column gesture in flight also keeps its table; the gesture's end re-reads it.
   if(tableSizing.active){state.settingsDirty=true;state.tablePending=true;return;}
   if(state.loginPending && loginDone(data)){state.loginPending=null;closeToast('login');}
   data.savedModels=data.models;
   applySettingsDrafts(data);
   state.settings=data;
   if(state.models)state.settings.models=state.models;
   if(screen==='settings')paintSettings(data);
   state.settingsDirty=false;
  } finally {
   state.settingsBusy=false;
   // Keep explicit writes and a login-completion wake that arrived mid-read.
   if(settingsSerial!==state.settingsSerial || (state.loginPending && serial!==state.serial))refresh();
  }
 } else if(redraw) {
  // A redraw also waits for a column gesture; its end callback paints the same state again.
  if(tableSizing.active)state.tablePending=true;else paintSettings(state.settings);
 }
}

Object.assign(state,{settingsTab:'',settingsLinkPick:false,settingsDrawnNode:null,settingsDrawn:[],cacheDays:'7',cacheSerial:0});
function applySettingsDrafts(data) {
 for(const [kind,mark] of state.saveMarks)if(!state.saveDrafts.has(kind)&&['invalid','error'].includes(mark.phase))state.saveMarks.delete(kind);
 for(const [kind,payload] of state.saveDrafts){
  if(kind==='models')data.models_shown=payload.shown;
  if(kind==='retro')Object.assign(data.retro,payload.retro);
  if(kind==='limits')data.limits={max_parallel_tasks:payload.max_parallel_tasks};
  if(kind==='cache')data.cache={claude_ttl:payload.claude_ttl};
  if(kind==='judge')data.judge={...data.judge,enabled:payload.enabled};
  if(kind.startsWith('credits:')){
   if(data.accounts.some(a=>a.key===payload.account))data.credits={...data.credits,[payload.account]:payload.allow};
   else{state.saveDrafts.delete(kind);state.saveMarks.delete(kind);}
  }
 }
}
// The narrow menu is a disclosure that names the current tab; paint keeps the stored open state (§18.9).
function paintSettingsNav() {
 const toggle=document.querySelector('[data-settings-nav]'),nav=toggle?.closest('.settings-nav');
 if(!toggle||!nav)return;
 const open=!!state.settingsNav;
 toggle.setAttribute('aria-expanded',String(open));
 nav.classList.toggle('nav-open',open);
 toggle.querySelector('.chevron')?.classList.toggle('folded',!open);
 // A picked menu closes and gives the reading position back to the control that held it.
 if(state.settingsLinkPick){state.settingsLinkPick=false;toggle.focus({preventScroll:true});}
}
// Opening or closing the menu only changes the nav: it never rebuilds the form or saves (§18.9).
document.addEventListener('click',event=>{
 const toggle=event.target.closest('[data-settings-nav]');
 if(toggle){state.settingsNav=!state.settingsNav;paintSettingsNav();return;}
 // Only the open disclosure can be picked from, so only then does its trigger take the focus back.
 if(event.target.closest('.settings-nav a')){if(state.settingsNav)state.settingsLinkPick=true;state.settingsNav=false;}
});
document.addEventListener('keydown',event=>{
 if(event.key!=='Escape' || !state.settingsNav)return;
 // Only the disclosure itself gives up Escape; a palette or dialog opened from it closes first.
 if(!event.target.closest?.('.settings-nav'))return;
 event.preventDefault();state.settingsNav=false;paintSettingsNav();
 document.querySelector('[data-settings-nav]')?.focus({preventScroll:true});
});
// An explicit-save form's unsaved edit is what the person changed since it was drawn: a folder row they
// removed, a name they typed. A settings reply replacing that body would resurrect the old value, so the
// reply is compared with the live form and withheld while they differ (§18.9). Auto-saved kinds keep
// their own drafts and are not compared here; a control the reply would draw identically is not an edit.
const settingsFormField='#assistant-name,#assistant-threshold,#assistant-folders [data-assistant-folder],#assistant-folder-new,#assistant-rule-kind,#assistant-rule-outside,#assistant-rule-action,#assistant-rule-target,#assistant-rule-tool,#mcp-name,#mcp-command,#mcp-url,#mcp-token,#telegram-token,#judge-key-input';
// The rule server's options arrive after the form is drawn, so only the person's own fields are read.
function settingsFormValues(root) {
 const out=[];
 for(const node of root.querySelectorAll(settingsFormField)){
  // A range records the chosen step in its data, not in the input's position default (§5.9).
  out.push(node.tagName==='INPUT' && (node.getAttribute('type')||'').toLowerCase()==='range'?String(node.dataset.current??''):String(node.value??''));
 }
 // The mode radios carry their choice in `checked`.
 for(const node of root.querySelectorAll('#assistant-mode input'))out.push(node.checked?'1':'');
 return out;
}
// The baseline is what the currently shown body was drawn with, so a reply whose own value differs is not
// treated as an edit while a person's change is (§18.9). Another redraw of the tab makes that body its own
// baseline, because a freshly drawn form holds no edit yet.
function settingsFormDirty(tab) {
 const live=document.querySelector('#content .settings-body');
 if(!live || live.dataset.settingsTab!==tab)return false;
 if(state.settingsDrawnNode!==live){rememberSettingsForm(tab);return false;}
 return JSON.stringify(settingsFormValues(live))!==JSON.stringify(state.settingsDrawn);
}
function rememberSettingsForm(tab) {
 const live=document.querySelector('#content .settings-body');
 state.settingsDrawnNode=live?.dataset.settingsTab===tab?live:null;
 state.settingsDrawn=state.settingsDrawnNode?settingsFormValues(live):[];
}
function paintSettings(data,force=false) {
 const tab=route?.split('/')[2]||'accounts';
 if(tab==='theme'&&$('theme-editor'))return;
 // A full redraw replaces the table the panel sits over, so the panel goes with it: nothing to return to.
 closeModelPanel(false);
 const layout=V.settings({...data,roles:readRoles(),windowEdits:Object.fromEntries(state.windowEdits),effortEdits:Object.fromEntries(state.effortEdits),modelsSearch:state.modelsSearch,modelsUsedOnly:state.modelsUsedOnly,newModels:state.newModels,modelsBusy:state.modelsBusy,roleFolds:state.roleFolds,roleEdited:state.roleEdited,cacheDays:state.cacheDays,cacheReport:state.cacheReport},tab);
 // The reply still lands in state.settings; the body keeps the edit until the form's own save or a tab move.
 if(!force && settingsFormDirty(tab)){accountQuotas();paintSettingsNav();return;}
 $('content').innerHTML=layout;
 rememberSettingsForm(tab);
 paintSettingsNav();
 if(tab==='theme'){const theme=currentTheme(savedTheme),body=document.querySelector('.settings-body');body.innerHTML=Th.settingsTheme(theme);themePaint=Th.bind(body,theme,selectTheme,(message,kind='success')=>toast(message,kind));return;}
 accountQuotas();
 // A freshly drawn table still honours this page's search and 쓰는 모델만 state.
 if(tab==='roles'){filterModels();bindRoleRows();}
 bindAssistantSettings();
 // The binder's own writes (threshold step, rule server list) belong to the drawn form, not to an edit.
 rememberSettingsForm(tab);
 syncRoleCards();paintSaveMarks();
 // A newly drawn table only carries stored widths; fit the columns to the current area.
 tableSizing.layout();
 loadSettingsModels();
 loadBudget();
 loadCache();
 loadMCP();
}
// A freshly drawn roles table binds each step slider in place.
function bindRoleRows() {
 for(const row of document.querySelectorAll('tr[data-role-row]'))roleEffort(row);
 roleOrderHint();
}
async function loadBudget() {
 if(route!=='/settings/execution')return;
 const card=document.querySelector('.budget-card');
 try {
  const budget=await get('/api/settings/budget');
  if(route!=='/settings/execution' || card!==document.querySelector('.budget-card'))return;
  card.outerHTML=V.budgetCard(budget);
 }catch(error){if(card===document.querySelector('.budget-card'))fail(error);}
}
// The cache table reads the store only when the tab opens or the period changes.
// Each read owns a generation: a late reply, success or failure, applies only
// while it is still the newest read for the current period.
async function loadCache() {
 if(route!=='/settings/execution')return;
 if(!document.querySelector('[data-cache-report]'))return;
 const days=state.cacheDays||'7';
 if(state.cacheLoaded===days)return;
 const serial=++state.cacheSerial;
 const current=()=>serial===state.cacheSerial && route==='/settings/execution' && state.cacheDays===days;
 state.cacheLoaded=days;
 try {
  const report=await get('/api/settings/cache?days='+days);
  if(!current())return;
  state.cacheReport=report;
 }catch(error) {
  if(error.cancelled || !current())return;
  // A failed read stays a visible error instead of a zero-filled table.
  state.cacheLoaded=null;state.cacheReport={error:error.message};
 }
 const box=document.querySelector('[data-cache-report]');
 if(box)box.innerHTML=V.cacheReport(state.cacheReport);
}
// A changed period abandons the reads in flight so their replies cannot paint.
function cacheDaysChanged(value) {
 state.cacheDays=value;state.cacheLoaded=null;state.cacheReport=null;state.cacheSerial++;
}
onAction('settings-retry', async button=>{autosave(button.dataset.kind);clearTimeout(state.saveTimer);state.saveTimer=null;await flushSettings();});
for(const [name, accepted] of [['settings-confirm-ok',true],['settings-confirm-cancel',false]])
 onAction(name, ()=>$('settings-confirm')?.close(accepted?'ok':''));

Object.assign(state,{modelsRequested:false,modelsFocus:''});
async function loadSettingsModels(force=false) {
 if(route!=='/settings/roles'||state.modelsBusy||state.dragging||(!force&&state.modelsRequested))return;
 const saved=state.models, requested=state.modelsRequested;
 const previous=new Set(V.providerIDs().flatMap(p=>(state.models?.[p]||[]).map(m=>p+':'+m.id)));
 state.modelsRequested=true;state.modelsBusy=true;
 if(force)state.models=null;
 paintShownModels();
 try {
  const models=await get('/api/settings/models');
  state.newModels=force?new Set(V.providerIDs().flatMap(p=>(models[p]||[]).map(m=>p+':'+m.id)).filter(key=>!previous.has(key))):new Set();
  state.models=models;state.settings.models=models;
  fillModelChoices();
 } catch(error) {if(error.cancelled){state.models=saved;state.modelsRequested=requested;}else fail(error);}
 finally {state.modelsBusy=false;paintShownModels();}
}
function paintShownModels() {
 if(state.dragging){state.modelsPaint=true;return;}
 const card=$('models-card');
 if(!card)return;
 // The typed search with its caret and the focused control survive a repaint; typed values live in windowEdits·effortEdits.
 const focus=document.activeElement, inCard=card.contains(focus), search=card.querySelector('[data-models-search]');
 const caret=focus===search?[search.selectionStart,search.selectionEnd,search.selectionDirection]:null;
 // A control that is disabled or detached after this repaint hands its place to the next one.
 const mark=!inCard?'':focus.dataset.shown?`[data-shown="${CSS.escape(focus.dataset.shown)}"]`:focus.dataset.modelEdit?`[data-model-edit="${CSS.escape(focus.dataset.modelEdit)}"][data-edit-part="${focus.dataset.editPart}"]`:focus.matches('[data-models-search]')?'[data-models-search]':focus.matches('[data-models-used]')?'[data-models-used]':focus.dataset.action?`[data-action="${focus.dataset.action}"]`:'';
 const selector=mark||(focus===document.body||focus?.isConnected===false?state.modelsFocus||'':'');
 card.outerHTML=V.shownModelsCard(state.settings.models,state.settings.models_shown||[],readRoles(),Object.fromEntries(state.windowEdits),Object.fromEntries(state.effortEdits),state.settings.savedModels,state.newModels,state.modelsBusy,{search:state.modelsSearch,usedOnly:state.modelsUsedOnly});
 // The panel sits over the table; a repaint refreshes what it shows from the same drafts.
 paintModelPanel();
 paintSaveMarks();
 filterModels();
 const next=$('models-card'), target=selector?next.querySelector(selector):null;
 state.modelsFocus=target&&target.disabled?selector:'';
 if(target&&!target.disabled)target.focus({preventScroll:true});
 // A repaint keeps the whole caret, not only the text: someone editing mid-word resumes there (§5.7).
 const nextSearch=next.querySelector('[data-models-search]');
 if(caret&&nextSearch)nextSearch.setSelectionRange(caret[0],caret[1],caret[2]);
}
// The search narrows rows and hides a provider group it empties; 쓰는 모델만 keeps checked or role-used rows (§18.9).
function filterModels() {
 const card=$('models-card');
 if(!card)return;
 const text=state.modelsSearch.trim().toLowerCase();
 let left=0;
 for(const body of card.querySelectorAll('tbody[data-provider]')) {
  let visible=0;
  for(const row of body.querySelectorAll('tr[data-key]')) {
   const hit=(!text || row.dataset.key.toLowerCase().includes(text)) && (!state.modelsUsedOnly || row.dataset.used==='true');
   row.hidden=!hit;if(hit)visible++;
  }
  body.hidden=Boolean(text) && !visible;left+=visible;
 }
 const empty=card.querySelector('[data-models-empty]');
 if(empty)empty.hidden=!(text && !left);
}
// Every role menu is redrawn with the current selection set; the open menu keeps its focused option.
function fillModelChoices() {
 if(state.dragging){state.modelsPaint=true;return;}
 for(const row of document.querySelectorAll('tr[data-role-row]')) {
  const menu=row.querySelector('.model-menu'), focused=menu.contains(document.activeElement)?document.activeElement.dataset.pick:undefined;
  const name=row.closest('tbody[data-role]').dataset.role, count=roleArray(name).length;
  menu.innerHTML=V.modelMenu(name,row.dataset.model||'',state.settings.models,state.settings.models_shown||[],V.configuredModels(readRoles()),Number(row.dataset.roleRow),count);
  if(focused!==undefined)[...menu.querySelectorAll('[data-pick]')].find(option=>option.dataset.pick===focused)?.focus();
 }
 paintShownModels();
 // A redrawn menu loses the disabled moves a sorted table draws (§18.9).
 roleOrderHint();
}
// The edit panel is a top-layer popover over the models table: only the parts the provider did not give,
// with 측정 filling them like a person's own typing (§18.9).
function modelParts(key) {
 const colon=key.indexOf(':'),provider=key.slice(0,colon),id=key.slice(colon+1);
 const live=state.settings.models[provider]?.find(m=>m.id===id),status=state.settings.models.status?.[provider];
 const given=!!live && !live.capability_lookup_failed && status?.ok!==false;
 const windowPart=!given || Number(live?.provider_tokens||0)===0;
 const effortPart=!given || !Array.isArray(live?.reasoning_efforts);
 return {provider,model:id,windowPart,effortPart};
}
function modelValues(key) {
 const colon=key.indexOf(':'),provider=key.slice(0,colon),id=key.slice(colon+1);
 const live=state.settings.models[provider]?.find(m=>m.id===id),stored=state.settings.savedModels?.[provider]?.find(m=>m.id===id);
 const given=!!live && !live.capability_lookup_failed && state.settings.models.status?.[provider]?.ok!==false;
 const providerWindow=given?Number(live?.provider_tokens||0):0;
 const efforts=given && Array.isArray(live?.reasoning_efforts)?live.reasoning_efforts:state.effortEdits.get(key)??(Array.isArray(stored?.reasoning_efforts)?stored.reasoning_efforts:null);
 return {windowValue:providerWindow>0?providerWindow:state.windowEdits.get(key)??Number(stored?.context_tokens||0),placeholder:Number(live?.context_tokens||0),effortList:efforts||[]};
}
function paintModelPanel() {
 const edit=state.editPanel;
 if(!edit)return;
 // The panel keeps what a person is on: a repaint must not take the caret out of a half-typed number (§5.7).
 const focus=edit.root.contains?.(document.activeElement)?document.activeElement:null;
 const mark=!focus?'':focus.dataset.window?'[data-window]':focus.dataset.level?`[data-level="${CSS.escape(focus.dataset.level)}"]`:focus.dataset.action?`[data-action="${CSS.escape(focus.dataset.action)}"]${focus.dataset.part?`[data-part="${CSS.escape(focus.dataset.part)}"]`:''}`:'';
 const number=focus?.tagName?.toLowerCase()==='input' && focus.type==='number';
 const caret=number?[focus.selectionStart,focus.selectionEnd]:null;
 edit.root.innerHTML=V.modelEditPanel({...edit,...modelParts(edit.key),...modelValues(edit.key)});
 const next=mark?edit.root.querySelector(mark):null;
 if(next && !next.disabled){next.focus({preventScroll:true});if(caret&&next.setSelectionRange)next.setSelectionRange(caret[0],caret[1]);}
}
function closeModelPanel(focus=true) {
 const edit=state.editPanel;
 if(!edit)return;
 state.editPanel=null;
 edit.request?.abort();
 if(edit.root.matches?.(':popover-open'))edit.root.hidePopover();
 edit.root.remove();
 if(!focus)return;
 // An autosave repaint replaces the cell that opened the panel, so the same key and part are looked up again.
 const opener=edit.opener?.isConnected?edit.opener:document.querySelector(`[data-model-edit="${CSS.escape(edit.key)}"][data-edit-part="${edit.part}"]`);
 (opener||document.querySelector(`[data-shown="${CSS.escape(edit.key)}"]`))?.focus({preventScroll:true});
}
function openModelPanel(button) {
 const key=button.dataset.modelEdit, part=button.dataset.editPart, same=state.editPanel?.key===key && state.editPanel?.part===part;
 closeModelPanel(false);
 if(same)return;
 const parts=modelParts(key);
 if(!parts.windowPart && !parts.effortPart)return;
 const root=document.createElement('div');root.className='model-panel';root.setAttribute('popover','manual');
 root.innerHTML=V.modelEditPanel({...parts,key,...modelValues(key),windowPart:parts.windowPart,effortPart:parts.effortPart,errors:[],busy:false});
 document.body.append(root);
 const rect=button.getBoundingClientRect(), width=window.innerWidth||1024, height=window.innerHeight||768;
 root.style.left=Math.max(8,Math.min(rect.left,width-328))+'px';
 root.style.top=Math.min(rect.bottom+4,Math.max(8,height-320))+'px';
 state.editPanel={root,key,part,opener:button,busy:false,errors:[]};
 root.showPopover();
 root.querySelector('[data-window],[data-effort]')?.focus({preventScroll:true});
}
// 창 측정·강도 측정 fill one missing part like a person's own typing, so the normal draft and autosave follow.
async function measureModel(part) {
 const edit=state.editPanel;
 if(!edit || edit.busy)return;
 const parts=modelParts(edit.key), measureWindow=part==='window'&&parts.windowPart, measureEfforts=part==='efforts'&&parts.effortPart;
 if(!measureWindow && !measureEfforts)return;
 edit.busy=part;edit.errors=[];paintModelPanel();
 const controller=new AbortController();
 edit.request=controller;
 try {
  const result=await post('/settings/models/measure',{provider:parts.provider,model:parts.model,window:measureWindow,efforts:measureEfforts},'',false,controller.signal);
  if(state.editPanel!==edit)return;
  if(result.status!==200)throw new Error(result.error||result.message||String(result.status));
  let filled=false;
  // The server reports a failed part as a zero window or an empty list beside its own error, so only a
  // part without an error becomes an edit; a failed one stays a person's to type.
  if(measureWindow && !result.window_error && typeof result.context_tokens==='number' && result.context_tokens>0){state.windowEdits.set(edit.key,result.context_tokens);filled=true;}
  if(measureEfforts && !result.efforts_error && Array.isArray(result.reasoning_efforts)){state.effortEdits.set(edit.key,[...result.reasoning_efforts]);filled=true;}
  edit.errors=[result.window_error,result.efforts_error].filter(Boolean);
  if(filled)autosave('models');
 } catch(error) {
  if(!error.cancelled && state.editPanel===edit)edit.errors=[error.message];
 } finally {
  if(state.editPanel===edit){edit.busy=false;edit.request=null;paintModelPanel();}
 }
}
// 지우기 empties the stored parts this panel edits: a zero window and no accepted strengths.
function clearModelParts() {
 const edit=state.editPanel;
 if(!edit || edit.busy)return;
 const parts=modelParts(edit.key);
 if(parts.windowPart)state.windowEdits.set(edit.key,0);
 if(parts.effortPart)state.effortEdits.set(edit.key,[]);
 edit.errors=[];
 paintModelPanel();
 autosave('models');
}
onAction('models-measure', button=>measureModel(button.dataset.part));
onAction('models-clear', ()=>clearModelParts());
onAction('models-refresh', ()=>loadSettingsModels(true));

function paintPagePanel() {
 const project=screen==='projects' && state.projectOpen;
 $('page-detail').hidden=!!state.selected || !project;
 const d=boardData(), p=state.projects.find(p=>p.id===(state.projectDetail||currentProject()));
 const data=p?{...d,project:p.current?{...state.snapshot.project,...p}:p,goals:(d.goals||[]).filter(g=>g.project===p.id),engine:p.current?state.snapshot.engine:{}}:state.snapshot;
 $('page-detail-body').innerHTML=project?V.projectPanel(data,state.projectTab):'';
 for(const button of document.querySelectorAll('[data-project]'))button.closest('tr')?.classList.toggle('selected',button.dataset.project===(state.projectDetail||currentProject()));
 sizePanels();paintIcons();
}
// The panel is its own history entry: opening pushes it, so back and close return to the list.
function openProjectPanel(button) {
 clearTaskDetail(false);
 state.projectDetail=button.dataset.project;state.projectOpen=true;
 // The list keeps its reading position for the return; only the first open pushes an entry.
 if(projectEntry)projectOpener=button;
 else {captureListPlace();projectOpener=button;projectEntry=true;address(location.pathname+location.search,'push');}
 paintPagePanel();
}
function returnProjectFocus() {
 const opener=projectOpener;projectOpener=null;
 const node=opener?.isConnected?opener:projectRow(state.projectDetail);
 node?.focus({preventScroll:true});
}
function closeProjectPanel() {
 const pushed=projectEntry;projectEntry=false;
 state.projectOpen=false;$('page-detail').classList.remove('expanded');
 // The panel's own entry becomes the list again, so back is not trapped on a closed panel.
 if(pushed)address(location.pathname+location.search,'replace');
 paintPagePanel();returnProjectFocus();
}
// Quota cells follow every /api/quotas read; the account rows only re-render on settings reads.
function accountQuotas() {
 for(const row of document.querySelectorAll('.provider-table tr[data-account]')) {
  const found=state.quotas.find(q=>q.key===row.dataset.account);
  const q=found&&{...found,error:found.error||state.quotaReadError};
  const a=state.settings?.accounts.find(a=>a.key===row.dataset.account)||{};
  const use=row.querySelector('.quota-use');
  use.innerHTML=V.quotaCells(q,state.settings?.credits);
  use.dataset.sortValue=String(Math.max(0,...(q?.windows||[]).map(w=>w.used_percent||0)));
  row.querySelector('.account-detail').innerHTML=V.accountDetail({...a,...q,plan:q?.plan||a.plan});
 }
 const table=document.querySelector('[data-table="accounts"]');
 T.applyOrder(table);accountOrderHint(table);
}
function accountOrderable(table) {
 return !table?.querySelector('th[aria-sort="ascending"],th[aria-sort="descending"]');
}
function accountOrderHint(table) {
 const ordered=accountOrderable(table);
 for(const row of table?.querySelectorAll('tr[data-account]')||[])row.setAttribute('aria-roledescription',ordered?'드래그로 순서 변경 · Alt+위/아래':'기본 순서에서만 순서를 바꿀 수 있습니다');
}
// Account and channel writes read their own fields; a token field is cleared only when unchanged.
onAction('key-cancel', button=>{$(button.dataset.input).value='';});
onAction('accounts-refresh', async ()=>{refreshQuota();await refresh(true);});
posted('provider-disconnect',{confirm:true, refresh:'settings', send:button=>post('/provider/disconnect',{provider:button.dataset.provider,account:button.dataset.account})});
posted('provider-key',{accountDialog:true, refresh:'settings', send:async button=>{
 const input=$('claude-key-input'),key=input.value,workspace_id=$('claude-workspace-input').value.trim();
 const provider=$('claude-key-form').dataset.provider;
 const result=await post('/provider/key',{provider,key,...(provider==='claude'?{workspace_id}:{})});
 if(input.value===key)input.value='';
 return result;
}});
posted('provider-connect',{login:true, accountDialog:true, refresh:'settings', send:button=>post('/provider/connect',{provider:button.dataset.provider})});
posted('judge-delete',{confirm:true, refresh:'settings'});
posted('judge-key',{refresh:'settings', send:async button=>{
 const input=$('judge-key-input'),key=input.value;
 const result=await post('/judge/key',{key});
 if(input.value===key)input.value='';
 return result;
}});
posted('telegram-token',{refresh:'settings', send:async button=>{
 const input=$('telegram-token'),token=input.value;
 const result=await post('/telegram/token',{token});
 if(input.value===token)input.value='';
 return result;
}});
posted('telegram-bind',{refresh:'settings', send:()=>post('/telegram/bind',{chat_id:state.settings.telegram.pending?.chat_id})});
for(const name of ['telegram-test','telegram-unbind'])posted(name,{refresh:'settings'});

function selectedModel(entry) {
 const value=entry.dataset.model||'', colon=value.indexOf(':');
 return value?{provider:value.slice(0,colon),model:value.slice(colon+1)}:{provider:'',model:''};
}
// A role's array is the local edit, else the inherited parent's, else the file's (§18.9).
// The array is the authority: the table's order is presentation only (§18.4).
function roleArray(name,seen=new Set()) {
 const own=state.roleArrays.get(name);
 if(own)return own;
 const parent=state.settings?.roles_inherited?.[name];
 if(parent && !seen.has(parent))return roleArray(parent,new Set([...seen,name])).map(r=>({...r}));
 return (state.settings?.roles?.[name]||[]).map(r=>({...r}));
}
// A role edit writes the array and saves it; the rows are drawn from the array, never read back.
function roleEdit(name,change) {
 if(state.dragging)return;
 const entries=roleArray(name);
 change(entries);
 state.roleArrays.set(name,entries);
 roleChanged(name);
}
const roleRowsOf=name=>[...document.querySelectorAll(`[data-table="roles"] tbody[data-role="${name}"] tr[data-role-row]`)];
function roleView() {
 return {roles:readRoles(),models:state.settings.models,inherited:state.settings.roles_inherited,accounts:state.quotas.length?state.quotas:state.settings.accounts||[],shown:state.settings.models_shown||[],saved:state.settings.savedModels,collapsed:state.roleFolds,edited:new Set(state.roleArrays.keys())};
}
const roleTable=()=>document.querySelector('[data-table="roles"]');
// Reordering follows the saved array, so only the default order offers it (§18.9).
const roleOrderable=()=>!roleTable()?.querySelector('th[aria-sort="ascending"],th[aria-sort="descending"]');
function roleOrderHint() {
 const ordered=roleOrderable();
 for(const row of roleTable()?.querySelectorAll('tr[data-role-row]')||[]){
  row.setAttribute('aria-roledescription',ordered?'드래그로 순서 변경 · Alt+위/아래':'기본 순서에서만 순서를 바꿀 수 있습니다');
  // A sorted table shows another order, so its menu offers no move at all (§18.9).
  const list=[...(row.parentElement?.children||[])].filter(node=>node.matches?.('tr[data-role-row]')), at=list.indexOf(row);
  for(const move of row.querySelectorAll('[data-move="up"],[data-move="down"]'))move.disabled=!ordered||(move.dataset.move==='up'?at===0:at===list.length-1);
 }
}
// One role's rows are drawn from its array; the table keeps its remembered order (§18.4).
function paintRole(name) {
 if(state.dragging)return;
 const body=document.querySelector(`[data-table="roles"] tbody[data-role="${name}"]`);
 if(!body)return;
 const active=document.activeElement, wasFocused=active?.matches?.('[name=effort],.fast-toggle')&&body.contains(active)?active:null;
 const at=wasFocused?Number(wasFocused.closest('tr[data-role-row]')?.dataset.roleRow):null;
 body.innerHTML=V.roleRows(name,roleView());
 body.dataset.off=String(V.offRoles.includes(name)&&!roleArray(name).length);
 body.dataset.edited=String(state.roleArrays.has(name));
 for(const each of body.querySelectorAll('tr[data-role-row]'))roleEffort(each);
 if(wasFocused){
  const row=body.querySelector(`tr[data-role-row="${at}"]`), control=row?.querySelector(wasFocused.matches('[name=effort]')?'[name=effort]':'.fast-toggle');
  if(control && !control.disabled)control.focus({preventScroll:true});
 }
 T.applyOrder(roleTable());roleOrderHint();
 // A freshly drawn body has no failure line, so the role's current mark is drawn again (§18.9).
 paintSaveMarks();
}
// Stored capabilities are what a role row shows, so a save that changed one redraws the roles using it (§18.9).
function roleCapabilityChanged(name,before,now) {
 const find=(saved,provider,model)=>(saved?.[provider]||[]).find(m=>m.id===model);
 return roleArray(name).some(({provider,model})=>JSON.stringify(find(before,provider,model))!==JSON.stringify(find(now,provider,model)));
}
// A models save redraws the role rows whose stored window or strengths it changed; a drag in flight
// keeps its rows and draws them after its drop (§18.9).
function paintRoleCapabilities(before,now) {
 if(state.dragging){state.rolesPaint=true;return;}
 for(const name of V.roleTableOrder)if(roleCapabilityChanged(name,before,now))paintRole(name);
}
function pickModel(option) {
 if(option.closest('.compare-arm')){pickCompareModel(option);return;}
 const row=option.closest('tr[data-role-row]'), name=row?.closest('tbody[data-role]')?.dataset.role, value=option.dataset.pick;
 closeMenus();row?.querySelector('.model-name')?.focus();
 if(!row || state.dragging)return;
 // 끄기 empties an optional role's array; a saved empty list is how an optional role is off (§18.9).
 if(!value && V.offRoles.includes(name)){roleEdit(name,entries=>{entries.length=0;});return;}
 if(!value)return;
 const index=Number(row.dataset.roleRow), colon=value.indexOf(':');
 const provider=value.slice(0,colon), model=value.slice(colon+1);
 const fast=V.fastTier(state.settings.models?.[provider]?.find(m=>m.id===model)||{});
 roleEdit(name,entries=>{const at=entries[index]||{};entries[index]={...at,provider,model,service_tier:fast?(at.service_tier||''):''};});
}
function toggleFast(button) {
 const arm=button.closest('.compare-arm');
 if(state.dragging || button.disabled)return;
 button.setAttribute('aria-pressed',String(button.getAttribute('aria-pressed')!=='true'));
 const tier=button.getAttribute('aria-pressed')==='true'?button.dataset.tier:'default';
 if(arm){arm.dataset.tier=tier;return;}
 const row=button.closest('tr[data-role-row]');
 roleEdit(row.closest('tbody[data-role]').dataset.role,entries=>{const at=Number(row.dataset.roleRow);entries[at]={...entries[at],service_tier:tier};});
}
function closeMenus(except=null) {
 for(const menu of document.querySelectorAll('.model-menu'))if(menu!==except && !menu.hidden){
  menu.hidden=true;menu.previousElementSibling.setAttribute('aria-expanded','false');
  if(menu.matches?.(':popover-open'))menu.hidePopover();
 }
}
// A role's model list opens in the top layer, so the table's scroll box cannot clip it (§5.10, §18.9).
function openMenu(button,focus=true) {
 const menu=button.nextElementSibling;
 closeMenus(menu);
 menu.hidden=false;button.setAttribute('aria-expanded','true');
 if(menu.showPopover && !menu.matches(':popover-open'))menu.showPopover();
 const rect=button.getBoundingClientRect(), width=window.innerWidth||1024, height=window.innerHeight||768;
 // A top-layer menu is placed by the viewport; an in-flow menu keeps its own anchor (§5.10).
 if(menu.matches('.role-menu') && Number.isFinite(rect.left)){menu.style.left=Math.max(8,Math.min(rect.left,width-280))+'px';menu.style.top=Math.min(rect.bottom+4,Math.max(8,height-360))+'px';}
 if(focus)(menu.querySelector('[aria-selected=true]')||menuItems(menu)[0])?.focus();
}
function toggleMenu(button) {
 if(button.nextElementSibling.hidden)openMenu(button);else closeMenus();
}
const revealed=node=>{for(let n=node;n;n=n.parentElement)if(n.hidden)return false;return true;};
const menuItems=menu=>[...menu.querySelectorAll('button:not(:disabled),input:not(:disabled)')].filter(revealed);
function moveMenuFocus(menu,step) {
 const items=menuItems(menu), at=items.indexOf(document.activeElement);
 items[at<0?(step>0?0:items.length-1):(at+step+items.length)%items.length]?.focus();
}
function menuKey(event) {
 const open=document.querySelector('.model-menu:not([hidden])');
 if(event.key==='Escape' && open){event.preventDefault();closeMenus();open.previousElementSibling.focus();return;}
 if(event.key==='ArrowDown' && event.target.matches('.model-name')){event.preventDefault();openMenu(event.target);return;}
 const menu=event.target.closest('.model-menu');
 if(!menu)return;
 if(event.key==='Home' || event.key==='End'){event.preventDefault();const items=menuItems(menu);items[event.key==='Home'?0:items.length-1]?.focus();return;}
  if(event.key==='ArrowDown' || event.key==='ArrowUp'){event.preventDefault();moveMenuFocus(menu,event.key==='ArrowDown'?1:-1);}
 if(event.key==='Enter' && event.target.matches('[data-pick]')){event.preventDefault();pickModel(event.target);}
}
function returnFocus(opener) {
  if(!opener?.isConnected)return;
  const pop=opener.closest('[popover]');
  if(pop && !pop.matches(':popover-open'))pop.showPopover();
  opener.focus();
}
function roleBadges() {
 for(const row of document.querySelectorAll('tr[data-role-row]'))row.querySelector('.entry-state').innerHTML=V.roleEntryBadge(state.quotas,selectedModel(row).provider);
}
// 모델 추가·지우기·위로/아래로 and 끄기 all change the role's array and draw from it (§18.9).
function editRole(action,button) {
 if(state.dragging)return;
 closeMenus();
 const body=button.closest('tbody[data-role]'), name=body?.dataset.role||button.dataset.roleAdd;
 if(!name)return;
 const row=button.closest('tr[data-role-row]'), index=row?Number(row.dataset.roleRow):0, count=roleArray(name).length;
 if(action==='role-add'){roleEdit(name,entries=>entries.push({provider:'',model:'',effort:'high'}));openMenu(roleRowsOf(name).at(-1)?.querySelector('.model-name'));return;}
 if(action==='role-delete'){if(count>1)roleEdit(name,entries=>entries.splice(index,1));return;}
 const next=index+(action==='role-up'?-1:1);
 if(action==='role-up'||action==='role-down'){
  // A sorted table shows another order, so its menu accepts no move either (§18.9).
  if(!roleOrderable()||next<0||next>=count)return;
  roleEdit(name,entries=>{[entries[index],entries[next]]=[entries[next],entries[index]]});
  roleRowsOf(name)[next]?.querySelector('.model-name')?.focus({preventScroll:true});
 }
}
function entryCapability(entry,models=state.settings.savedModels) {
 const r=selectedModel(entry);
 return models?.[r.provider]?.find(m=>m.id===r.model)||{};
}
function entryFast(entry,c,changed=false) {
 const button=entry.querySelector('.fast-toggle'),fast=V.fastTier(c),arm=!!entry.closest('.compare-arm');
 if(changed&&!fast)entry.dataset.tier='default';
 button.dataset.tier=fast?.id||'';button.disabled=!fast;
 // A role row keeps the cell in place for a model without Fast; the compare arm hides it (UI 표준 §5.2).
 if(arm)button.hidden=!fast;else {button.hidden=false;if(fast){button.removeAttribute('aria-hidden');button.removeAttribute('tabindex');}else{button.setAttribute('aria-hidden','true');button.setAttribute('tabindex','-1');}}
 button.setAttribute('aria-pressed',String(!!fast&&entry.dataset.tier===fast.id));
 button.title=fast?'Fast: 추가 사용량이 생길 수 있습니다.':'';
}
// The steps are drawn by the view; this binds their live track and saves the picked level (§5.9).
function roleEffort(row) {
 const range=row.querySelector('[name=effort]');
 if(!range)return;
 const c=entryCapability(row), levels=V.modelLevels(c);
 // A capability change without a redraw must still leave the right counts on the drawn control.
 range.max=Math.max(0,levels.length-1);
 range.value=Math.max(0,levels.indexOf(range.dataset.current));
 range.disabled=!levels.length;
 const paint=()=>{const text=[range.dataset.current,V.effortNote(c,range.dataset.current)].filter(Boolean).join(' · ');row.querySelector('output').textContent=text;range.setAttribute('aria-valuetext',text);V.effortTrack(range);};
 range.oninput=()=>{if(range.disabled)return;range.dataset.current=levels[range.value];paint();};
 range.onkeydown=event=>{if(range.disabled||!['ArrowLeft','ArrowRight'].includes(event.key))return;event.preventDefault();range.value=Math.max(0,Math.min(levels.length-1,Number(range.value)+(event.key==='ArrowRight'?1:-1)));range.oninput();range.onchange();};
 paint();
 range.onchange=()=>{
  const name=row.closest('tbody[data-role]').dataset.role, at=Number(row.dataset.roleRow), value=range.dataset.current;
  roleEdit(name,entries=>{entries[at]={...entries[at],effort:value};});
 };
}
function roleChanged(name) {
 state.roleEdited.add(name);
 const kind='role:'+name;
 if(!state.dragging){paintRole(name);fillModelChoices();}
 autosave(kind);
}
// A save's answer refreshes the roles the file now answers for; a role with local edits keeps them (§18.9).
function syncRoleCards(before=null,saved='') {
 for(const name of V.roleTableOrder) {
  const body=document.querySelector(`[data-table="roles"] tbody[data-role="${name}"]`);
  if(!body)continue;
  const dirty=state.saveDrafts.has('role:'+name);
  if(before&&!dirty&&JSON.stringify(before[name])===JSON.stringify((state.settings.roles||{})[name]))state.roleEdited.delete(name);
  const changed=before?JSON.stringify(before[name])!==JSON.stringify((state.settings.roles||{})[name]):!!state.settings.roles_inherited?.[name];
  if(changed && name!==saved && !dirty && !state.roleArrays.has(name))paintRole(name);
  // The inheritance note is a head fact, so every role's head follows the file even when its rows stay (§18.9).
  const parent=state.roleArrays.has(name)?'':state.settings.roles_inherited?.[name]||'';
  const note=body.querySelector('.role-inherited');
  if(note)note.textContent=parent?V.roleName(parent)+' 설정을 따름':'';
 }
 roleBadges();
}
// Every role control changes that role's array; its own name is the registered action.
for(const name of ['role-add','role-delete','role-up','role-down'])onAction(name, button=>editRole(name,button));

// One pointer drag for every reorderable list: the ghost follows the pointer and the list reflows under it.
// handle starts it (skip excepted), item is what moves, list holds the items, drop gets (d,changed,discard).
const dragKinds=[
 {handle:'tr[data-role-row]',skip:'button,a,input,label,.model-menu,.effort-control',item:'tr[data-role-row]',list:'tbody[data-role]',drop:roleDropped},
 {handle:'.provider-table tr[data-account]',skip:'button,a,input,label',item:'tr[data-account]',list:'tbody',drop:accountDropped},
];
let dragPointer=null;
document.addEventListener('pointerdown',event=>{
 const kind=dragKinds.find(kind=>event.target.closest(kind.handle));
 if(!kind || event.button!==0 || state.dragging || event.target.closest(kind.skip))return;
 const line=event.target.closest(kind.handle), entry=line.closest(kind.item), list=entry.closest(kind.list);
 if(entry.matches('tr[data-account]') && !accountOrderable(entry.closest('table')))return;
 // A role's rows move only within their own role and only in the default order (§18.9).
 if(entry.matches('tr[data-role-row]') && !roleOrderable())return;
 dragPointer={kind,id:event.pointerId,line,entry,list,x:event.clientX,y:event.clientY,order:[...list.querySelectorAll(kind.item)]};
});
document.addEventListener('pointermove',event=>{
 const d=dragPointer;
 if(!d || d.id!==event.pointerId)return;
 if(event.clientX<0 || event.clientY<0 || event.clientX>window.innerWidth || event.clientY>window.innerHeight){finishDrag(true);return;}
 if(!state.dragging) {
  if(Math.hypot(event.clientX-d.x,event.clientY-d.y)<6)return;
  closeMenus();
  const rect=d.entry.getBoundingClientRect();
  d.offsetX=d.x-rect.left;d.offsetY=d.y-rect.top;
  d.ghost=dragGhost(d.entry);d.ghost.setAttribute('aria-hidden','true');
  Object.assign(d.ghost.style,{position:'fixed',pointerEvents:'none',left:'0',top:'0',width:rect.width+'px'});
  document.body.append(d.ghost);
  d.entry.style.height=rect.height+'px';d.entry.classList.add('drag-placeholder');
  state.dragging=d;d.line.setPointerCapture(event.pointerId);
 }
 event.preventDefault();
 d.ghost.style.transform=`translate(${event.clientX-d.offsetX}px, ${event.clientY-d.offsetY}px)`;
 moveDragPlaceholder(d,event.clientX,event.clientY);
});
// A table row only renders inside a table, so its ghost is a one-row table with the source cell widths.
function dragGhost(entry) {
 const ghost=entry.cloneNode(true);
 if(entry.tagName!=='TR'){ghost.className='drag-ghost';return ghost;}
 [...ghost.children].forEach((cell,i)=>{cell.style.width=entry.children[i].getBoundingClientRect().width+'px';});
 const table=document.createElement('table');table.className='settings-table drag-ghost';table.append(ghost);
 return table;
}
function moveDragPlaceholder(d,x,y) {
 const list=d.list, rect=list.getBoundingClientRect(), row=d.entry.matches('tr[data-account],tr[data-role-row]');
 if(row)d.valid=false;
 if(x<rect.left || x>rect.right || y<rect.top || y>rect.bottom)return;
 const items=[...list.querySelectorAll(d.kind.item)], others=items.filter(item=>item!==d.entry);
 if(row) {
  d.valid=items.some(item=>{const r=item.getBoundingClientRect();return x>=r.left && x<=r.right && y>=r.top && y<=r.bottom;});
  if(!d.valid)return;
 }
 const next=others.find(item=>{const r=item.getBoundingClientRect();return y<r.top+r.height/2;})||null;
 if(d.entry.nextElementSibling===next)return;
 const before=new Map(items.map(item=>[item,item.getBoundingClientRect().top]));
 for(const item of items){item.style.transition='none';item.style.transform='';}
 list.insertBefore(d.entry,next);
 for(const item of others) {
  const delta=before.get(item)-item.getBoundingClientRect().top;
  item.style.transform=`translateY(${delta}px)`;
  item.getBoundingClientRect();
  requestAnimationFrame(()=>{item.style.transition='transform .12s';item.style.transform='';});
 }
}
function finishDrag(cancel=false,discard=false) {
 const d=dragPointer;dragPointer=null;
 if(!d || !state.dragging)return;
 cancel=cancel || d.valid===false;
 state.dragged=!cancel;
 const list=d.list;
 if(cancel)for(const entry of d.order)list.append(entry);
 d.ghost.remove();d.entry.classList.remove('drag-placeholder');d.entry.style.height='';
 for(const entry of d.order){entry.style.transform='';entry.style.transition='';}
 if(d.line.hasPointerCapture(d.id))d.line.releasePointerCapture(d.id);
 state.dragging=null;
 const changed=!cancel && d.order.some((entry,index)=>list.querySelectorAll(d.kind.item)[index]!==entry);
 d.kind.drop(d,changed,discard);
 // A settings read that arrived mid-drag was deferred (view keeps settingsDirty); apply it now.
 if(!changed && !discard && state.settingsDirty)refresh();
}
// The dropped row order becomes the role's array order; the screen order is never the saved order (§18.9).
function roleDropped(d,changed,discard) {
 if(changed) {
  const name=d.list.dataset.role, order=[...d.list.querySelectorAll('tr[data-role-row]')].map(row=>Number(row.dataset.roleRow)), base=roleArray(name);
  roleEdit(name,entries=>{entries.length=0;entries.push(...order.map(at=>base[at]));});
 }
 if(discard)return;
 if(state.modelsPaint){state.modelsPaint=false;fillModelChoices();}
 if(state.rolesPaint){state.rolesPaint=false;for(const name of V.roleTableOrder)paintRole(name);}
 if(state.saveQueue.size){clearTimeout(state.saveTimer);state.saveTimer=setTimeout(()=>{state.saveTimer=null;flushSettings();},500);}
}
// The new row order is the account priority; the server rejects anything but a permutation of the provider's keys.
// Saves run one at a time and only the latest order per provider is sent, so a quick second move cannot be overtaken.
const accountOrders=new Map();
let accountOrderBusy=false;
async function accountDropped(d,changed) {
 if(!changed)return;
 accountOrders.set(d.entry.dataset.provider,[...d.list.querySelectorAll('tr[data-account]')].map(row=>row.dataset.account));
 if(accountOrderBusy)return;
 accountOrderBusy=true;
 try {
  while(accountOrders.size) {
   const [provider,accounts]=accountOrders.entries().next().value;
   accountOrders.delete(provider);
   await post('/provider/order',{provider,accounts});
  }
 } catch(error){accountOrders.clear();fail(error);}
 finally{accountOrderBusy=false;}
 await refresh(true);
}
document.addEventListener('pointerup',event=>{
 if(dragPointer?.id!==event.pointerId)return;
 if(state.dragging && dragPointer.entry.matches('tr[data-account]'))moveDragPlaceholder(dragPointer,event.clientX,event.clientY);
 finishDrag();
});
document.addEventListener('pointercancel',event=>{if(dragPointer?.id===event.pointerId)finishDrag(true);});
document.addEventListener('pointerout',event=>{if(!event.relatedTarget)finishDrag(true);});
window.addEventListener('blur',()=>finishDrag(true));
const loginMark=(data,provider)=>({provider,keys:data.accounts.filter(a=>a.provider===provider).map(a=>a.key),error:JSON.stringify(data.login_error)});
function loginDone(data) {
 const pending=state.loginPending;
 return data.accounts.some(a=>a.provider===pending.provider && !pending.keys.includes(a.key)) ||
  (data.login_error?.provider===pending.provider && JSON.stringify(data.login_error)!==pending.error);
}
Object.assign(state,{signalAgain:false});
async function refresh(reloadSettings=false) {
 // Carry a write's refresh obligation across newer SSE/snapshot requests.
 // Only an applied settings response clears it, never a discarded response.
 if(reloadSettings){state.settingsDirty=true;state.settingsSerial++;}
 if(state.refreshRequest){state.refreshAgain=true;return state.refreshRequest;}
 state.refreshRequest=refreshRounds();
 try{await state.refreshRequest;}finally{state.refreshRequest=null;}
}
async function refreshRounds() {
 do {
  state.refreshAgain=false;state.signalAgain=false;
  await refreshOnce();
  if(state.signalAgain && !document.hidden)state.refreshAgain=true;
 }while(state.refreshAgain);
}
function snapshotStatus(busy=false) {
 let node=$('snapshot-status');
 if(!node){node=document.createElement('span');node.id='snapshot-status';$('toolbar-more').before(node);}
 node.innerHTML=(busy?`<span class="refreshing" aria-label="새로고침 중">${V.icons.spinner}</span>`:'')+(state.snapshotError?V.stale(state.snapshotAt,state.snapshotError):'');
}
async function refreshOnce() {
 if(!state.snapshot)return;
 const serial=state.serial;
 snapshotStatus(true);
 try {paintPush();await readPanels(null,true);if(serial===state.serial)closeToast('refresh');}
 catch(error){if(serial===state.serial)fail(error,'refresh');}
 finally{if(serial===state.serial)snapshotStatus();}
}
Object.assign(state,{goalRequest:null});
function revealDetail() {
 const panel=$('detail');
 $('page-detail').hidden=true;
 panel.hidden=false;sizePanels();
 panel.scrollTop=0;
 if(panelRange().width<900)$('detail-back').focus({preventScroll:true});
}
function taskGoal() {
 return state.goal || boardData()?.goals?.find(g=>g.id===state.task?.goal && g.project===state.source) || {};
}
function paintGoal() {
 if(!state.goal)return;
 const box=$('goal-data');if(!box)return;
 const snapshotGoal=boardData()?.goals?.find(g=>g.id===state.goal.id && g.project===state.source);
 const control=state.task?.execution_control||snapshotGoal?.execution||state.goal.execution;
 const html=V.goalOverview({...state.goal,execution:control,run_control:(state.source||currentProject())===currentProject(),execution_ui:bulkTarget('goal',state.source,state.goal.id,control)},state.selected,snapshotGoal?.issue_url);
 if(box.innerHTML!==html){const focus=document.activeElement?.dataset.executionKey;box.innerHTML=html;if(focus)focusExecution(box,focus);}
}
async function loadGoal(force=false) {
 if(!state.task || state.goalRequest)return;
 if(state.goal && !force){paintGoal();return;}
 const serial=state.detailSerial, goal=state.task.goal;
 const request=get(sourcePath('/api/goal/'+encodeURIComponent(goal),state.source));state.goalRequest=request;
 if(!$('goal-data'))$('detail-goal').innerHTML=V.empty('Goal 불러오는 중…');
 try {
  const data=await request;if(serial!==state.detailSerial)return;
  state.goal={...data,project:state.source};
  executionUI().observe({project:state.source,execution:data.execution,tasks:data.tasks,goals:[data]});
  if(!$('goal-data'))$('detail-goal').innerHTML='<div id="goal-data"></div><div class="goal-close"><label>Goal 닫기 사유<textarea id="close-reason" placeholder="사유"></textarea></label>'+V.actionButton('Goal 닫기','goal-close','class="btn-danger"');paintGoal();
 }catch(error){if(!error.cancelled && serial===state.detailSerial){if(!state.goal)$('detail-goal').innerHTML=V.empty('Goal을 불러오지 못했습니다. 탭을 다시 선택하세요.');fail(error);}}
 finally{if(serial===state.detailSerial)state.goalRequest=null;}
}
function draftStoreKey(){return 'composeDraft:'+(state.selected||'');}
function saveDraft() {
 const input=$('task-message');if(!input||!state.selected)return;
 remember(draftStoreKey(),JSON.stringify({text:input.value,start:input.selectionStart,end:input.selectionEnd,focused:document.activeElement===input}));
}
function restoreDraft(input) {
 if(!input)return;
 let saved=null;try{saved=JSON.parse(localStorage.getItem(draftStoreKey())||'');}catch{}
 if(!saved||typeof saved.text!=='string')return;
 input.value=saved.text;
 if(typeof input.setSelectionRange!=='function')return;
 const start=saved.start||0,end=saved.end??start;
 if(saved.focused)input.focus({preventScroll:true});
 input.setSelectionRange(start,end);
}
function bindCompose(input) {
 if(!input||input.dataset.bound)return;
 input.dataset.bound='true';
 let composing=false;
 input.addEventListener('compositionstart',()=>{composing=true;});
 input.addEventListener('compositionend',()=>{composing=false;saveDraft();});
 input.addEventListener('input',saveDraft);
 input.addEventListener('keyup',saveDraft);
 input.addEventListener('click',saveDraft);
 input.addEventListener('keydown',event=>{
  if(event.key!=='Enter')return;
  if(event.isComposing||composing||event.keyCode===229)return;
  if(!(event.ctrlKey||event.metaKey))return;
  event.preventDefault();
  const box=input.closest('#task-compose');
  const button=['answer','tell','grant'].map(action=>box?.querySelector('[data-action="'+action+'"]')).find(item=>item&&!item.hidden&&!item.disabled);
  if(button)writeAction(button);
 });
}
function paintLogNotice(count) {
 const pane=$('log-pane');if(!pane)return;
 let notice=pane.querySelector('.log-new');
 if(!count){notice?.remove();return;}
 if(!notice){
  notice=document.createElement('button');
  notice.type='button';notice.className='small-label log-new';
  notice.innerHTML='<span class="icon" data-icon="down"></span><span class="log-new-count"></span>';
  notice.onclick=()=>{const box=$('detail-log');box.scrollTop=box.scrollHeight;state.logNew=0;paintLogNotice(0);};
  pane.append(notice);paintIcons();
 }
 const label='새 로그 '+count+'개';
 notice.querySelector('.log-new-count').textContent=label;notice.setAttribute('aria-label',label);
}
function noteLog(bottom,added) {
 if(bottom)state.logNew=0;
 else if(added>0)state.logNew=(state.logNew||0)+added;
 paintLogNotice(state.logNew||0);
}
function bindLogFollow() {
 const box=$('detail-log');if(!box||box.dataset.follow)return;
 box.dataset.follow='1';
 box.addEventListener('scroll',()=>{if(box.scrollHeight-box.scrollTop-box.clientHeight<40){state.logNew=0;paintLogNotice(0);}});
}
function ensureWaiting(section) {
 let waiting=section.querySelector(':scope>.event-waiting');
 if(waiting)return waiting;
 waiting=document.createElement('div');
 waiting.className='event-waiting';
 waiting.innerHTML='<span class="icon" data-icon="spinner"></span>다음 이벤트 대기 중';
 section.insertBefore(waiting,section.querySelector(':scope>.run-nested'));
 paintIcons();
 return waiting;
}
function toggleTaskDetail(target) {
 if(!$('detail').hidden && taskParts(target.dataset.task).join('/')===state.selected) {
  state.graphPick=null;closeTaskDetail(target);return;
 }
 if(target.matches('.graph-node'))selectGraphNode(target);
 openTask(target.dataset.task,true,target);
}
async function openTask(key,changeURL=true,opener=null) {
 saveDraft();
 // The first detail of a list starts a history entry; its target swaps reuse that entry.
 if(!state.selected)detailHome=addressKey;
 // A graph shows one Task in several display Goals; the return keeps the one that opened the detail,
 // so a swapped target takes over as the opener while the entry's home stays.
 if(opener || !state.selected){
  const node=opener||document.activeElement?.closest?.('[data-task]');
  detailOpener=node||null;detailGoal=node?.closest?.('[data-graph-goal]')?.dataset.graphGoal||'';
 }
 if(changeURL){state.runFocus='';address(taskAddress(key),state.selected?'replace':'push');}
 detailAddress=addressKey;
 const parts=taskParts(key);key=parts.join('/');state.source=parts[0];state.taskRef=parts.slice(1).join('/');
 const serial=++state.detailSerial;state.logSerial++;state.selected=key;state.after=0;state.logNew=0;state.logBusy=false;revealDetail();markSelected();$('detail-log').replaceChildren();pruneRunHeads();paintLogNotice(0);$('detail-heading').replaceChildren();clearDetailActions();$('detail-overview').replaceChildren();$('detail-goal').replaceChildren();state.task=null;state.goal=null;state.goalRequest=null;
 try {
  if(state.runFocus){detailTab('log');$('raw').setAttribute('aria-pressed','false');$('raw').classList.remove('btn-accent');}
  const task=await get(taskReadPath('/api/task/',key));
  if(serial!==state.detailSerial)return;
  if(!acceptExecution(state.source,task.execution_control)){await refresh();if(serial===state.detailSerial && state.selected===key)return openTask(key,false);return;}
  $('detail-heading').innerHTML='<div id="detail-facts"></div><details id="task-compose"><summary>답변 · 지시</summary><div class="compose-row"><textarea id="task-message" rows="3" placeholder="답변 · 지시"></textarea><button data-action="answer" class="small-label btn-accent" hidden>답변</button><button data-action="tell" class="small-label" hidden>지시</button><button data-action="grant" class="small-label" hidden>예산 승인</button></div></details>';
  const compose=$('task-compose');
  let composeOpen=false;try{composeOpen=localStorage.getItem('compose')==='true';}catch{}
  compose.open=task.status==='blocked'&&(task.blocked_reason||'').startsWith('needs_input:')||composeOpen;
  compose.addEventListener('toggle',()=>remember('compose',String(compose.open)));
  task.project=state.source;task.project_name=state.projects.find(p=>p.id===state.source)?.name;task.related?.forEach(t=>t.project=state.source);
  restoreDraft($('task-message'));bindCompose($('task-message'));
  state.task=task;executionUI().observe({project:state.source,execution:task.execution_control,tasks:[task]});syncPolling();$('detail-overview').innerHTML=V.taskOverview(task,taskGoal());taskFacts(task);detailTab(state.detailTab);await loadLog();
 } catch(error) {if(serial===state.detailSerial)fail(error);}
}
function taskFacts(task) {
 task=executionTask(task);
 const facts=$('detail-facts'), html=V.detailFacts(task);
 if(facts.innerHTML!==html)facts.innerHTML=html;
 const actions=$('detail-actions'), actionHTML=V.detailActions(task);
 if(actions&&actions.innerHTML!==actionHTML){const focused=actions.contains(document.activeElement)?document.activeElement?.dataset.executionKey:null;actions.innerHTML=actionHTML;if(focused)focusExecution(actions,focused);}
 // Only visibility changes on a wake: keep compose, input, draft and open state.
 const compose=$('task-compose'), answer=task.status==='blocked'&&(task.blocked_reason||'').startsWith('needs_input:'), tell=task.status==='running' && task.stage!=='goal_review';
 compose.querySelector('[data-action="answer"]').hidden=!answer;
 compose.querySelector('[data-action="tell"]').hidden=!tell;
 const grant=task.status==='blocked'&&['budget_exhausted: ','line_budget: '].some(prefix=>(task.blocked_reason||'').startsWith(prefix));
 compose.querySelector('[data-action="grant"]').hidden=!grant;
 compose.hidden=!answer&&!tell&&!$('task-message').value&&!grant;
}
async function refreshTask(snapshotSerial) {
 const key=state.selected, serial=state.detailSerial;
 const task=await get(taskReadPath('/api/task/',key));
 if(serial!==state.detailSerial||snapshotSerial!==state.serial||!$('detail-facts')||!acceptExecution(state.source,task.execution_control))return;
 task.project=state.source;task.project_name=state.projects.find(p=>p.id===state.source)?.name;task.related?.forEach(t=>t.project=state.source);
 state.task=task;executionUI().observe({project:state.source,execution:task.execution_control,tasks:[task]});taskFacts(task);paintGoal();
 const data=$('overview-data'), html=V.taskOverviewData(task,taskGoal());
 if(data.innerHTML!==html){const open=data.querySelector('details')?.open;data.innerHTML=html;data.querySelector('details').open=open;}
}

// The compose row answers, instructs, retries and approves a task's budget.
for(const name of ['answer','tell','retry'])
 posted(name,{send:button=>{
  const source=button.dataset.source||(button.dataset.retryRef?'':state.source);
  return post('/task/'+name,{task:button.dataset.retryRef||state.taskRef,...(name==='retry'?{}:{text:$('task-message').value})},source,true);
 }});
posted('grant',{send:button=>{
 const reason=button.dataset.grantRef?prompt('예산 승인 이유'):$('task-message').value, source=button.dataset.source||(button.dataset.grantRef?'':state.source);
 if(!reason||!reason.trim())throw new Error('예산 승인 이유를 입력하세요.');
 return post('/task/grant',{task:button.dataset.grantRef||state.taskRef,reason},source,true);
}});
posted('goal-close',{send:()=>post('/goal/close',{goal:state.taskRef.split('/')[0],reason:$('close-reason').value},state.source,true)});
async function loadLog() {
 if(!state.selected)return;
 bindLogFollow();
 if(state.logBusy){state.logDirty=true;return;}
 state.logBusy=true;state.logDirty=false;
 const serial=state.logSerial,key=state.selected,raw=$('raw').getAttribute('aria-pressed')==='true';
 const box=$('detail-log');
 try {
  if(raw) {
   const response={text:()=>get(taskReadPath('/log/',key),'text')};
   const text=await response.text();if(serial!==state.logSerial||$('raw').getAttribute('aria-pressed')!=='true')return;
   const top=box.scrollTop,bottom=box.scrollHeight-top-box.clientHeight<40;
   const lines=text.split('\n').length, previous=Number(box.dataset.lines||0), added=previous?Math.max(0,lines-previous):0;
   box.dataset.lines=String(lines);
   box.textContent=text;box.classList.add('raw');box.scrollTop=bottom?box.scrollHeight:top;
   noteLog(bottom,added);
  } else {
   const runs=await get(taskReadPath('/api/log/',key)+'&after='+state.after);
   if(serial!==state.logSerial||$('raw').getAttribute('aria-pressed')==='true')return;
   const top=box.scrollTop,bottom=box.scrollHeight-top-box.clientHeight<40;
   const before=box.querySelectorAll('.event').length;
   box.classList.remove('raw');
   for(const run of runs) {
    let section=$('log-run-'+run.run);
    if(!section){section=document.createElement('section');section.id='log-run-'+run.run;section.innerHTML='<div class="run-heading"></div>';box.append(section);}
    state.after=Math.max(state.after,drawLogRun(section,run,key));
   }
   if(!runs.length&&!box.children.length)box.innerHTML=V.empty('아직 로그가 없습니다.');
   const added=box.querySelectorAll('.event').length-before;
   box.scrollTop=bottom?box.scrollHeight:top;
   noteLog(bottom,added);
   focusTaskRun(box);
  }
 }catch(error){if(serial===state.logSerial)fail(error);}finally{if(serial===state.logSerial){state.logBusy=false;if(state.logDirty)loadLog();}}
}
function drawLogRun(section,run,key) {
 section.classList.toggle('run-open',!!run.open);
 section.modelData ||= {request:null,responseModel:'',effort:'',pending:null};
 section.logRun=run;paintRunHeading(section);
 let after=0;
 section.eventSeqs ||= new Set();
 for(const e of run.events){if(!section.eventSeqs.has(e.seq)){appendLogEvent(section,e,run.open,key);section.eventSeqs.add(e.seq);}after=Math.max(after,e.seq);}
 if(!run.open){flushModel(section,key);section.querySelector(':scope>.event-waiting')?.remove();}
 else ensureWaiting(section);
 if(!run.open)for(const line of section.querySelectorAll(':scope>.event[data-kind="tool_call"]'))if(!line.dataset.paired)line.querySelector('.event-result').textContent='—';
 for(const gate of run.gates||[]) {
  let nested=$('log-run-'+gate.run);
  if(!nested){nested=document.createElement('section');nested.className='run-nested';nested.id='log-run-'+gate.run;nested.innerHTML='<div class="run-nested-heading"></div>';section.append(nested);}
  after=Math.max(after,drawLogRun(nested,gate,key));
 }
 return after;
}
function logPair(section,e) {
 const lines=[...section.querySelectorAll(':scope>.event')];
 if(e.kind==='tool_result') {
  if(e.call)return lines.find(line=>line.dataset.kind==='tool_call'&&line.dataset.call===e.call&&!line.dataset.paired);
  const previous=lines.at(-1);
  if(previous?.dataset.kind==='tool_call'&&!previous.dataset.call&&!previous.dataset.paired)return previous;
 }
 return null;
}
function paintRunHeading(section) {
 const data=section.modelData,run=section.logRun;
 const meta=V.runMeta(run.header);
 section.firstChild.innerHTML='<span class="run-role">'+V.esc(meta.role)+'</span>';
 if(run.model){const model=document.createElement('span');model.className='run-model';model.setAttribute('data-user','');model.textContent=' · '+run.model+(data.effort?' · '+data.effort:'');section.firstChild.append(model);}
 if(meta.extra){const extra=document.createElement('span');extra.className='run-extra muted';extra.textContent=meta.extra;section.firstChild.append(extra);}
 if(meta.round){const round=document.createElement('span');round.className='run-round muted';round.textContent=meta.round;section.firstChild.append(round);}
 sizeRunHead(section);
}
// The sticky band carries the run heading's measured height, so an expanded head line sits right
// under a heading that wrapped and never under its text (§18.6). One observer owns the height of
// every heading, including a design work log that was measured while its box was still hidden and
// a heading whose wrapping changes with the detail width; the observer releases a heading once it
// leaves the document, so repeated detail, raw and design-log redraws keep nothing behind.
function measureRunHead(head) {
 if(!head?.isConnected)return;
 const height=head.getBoundingClientRect().height, section=head.parentElement;
 if(section&&Number.isFinite(height)&&height>0)section.style.setProperty('--run-head',Math.round(height)+'px');
}
function pruneRunHeads() {
 for(const head of runHeads)if(!head.isConnected){runHeadWatch?.unobserve?.(head);runHeads.delete(head);}
}
function sizeRunHead(section) {
 const head=section?.firstChild;
 if(!head?.classList?.contains('run-heading'))return;
 pruneRunHeads();
 measureRunHead(head);
 if(runHeadWatch && !runHeads.has(head)){runHeadWatch.observe(head);runHeads.add(head);}
}
function modelRow(section,pending,key,text) {
 const line=drawLogRow(section,{kind:'model_response',label:'모델',at:pending.at,text,more:true,seq:pending.seq},false,key);
 addEventUsage(line,pending);
}
function flushModel(section,key) {
 const pending=section.modelData.pending;
 if(!pending)return;
 modelRow(section,pending,key,'(호출 '+pending.calls+'개)');
 section.modelData.pending=null;
}
function addEventUsage(line,pending) {
 const usage=document.createElement('span');usage.className='event-usage';usage.textContent=pending.usage;usage.title=pending.usage_title||'';
 line.querySelector('.event-end').append(usage);
}
function appendModelEvent(section,e,open,key) {
 const data=section.modelData;
 if(e.kind==='model_request') {
  data.request={at:e.at};data.effort=e.effort||'';
  paintRunHeading(section);
  section.querySelector(':scope>.event-waiting')?.remove();
  if(open)ensureWaiting(section);
  return;
 }
 flushModel(section,key);
 section.querySelector(':scope>.event-waiting')?.remove();
 if(data.responseModel&&data.responseModel!==e.model)drawLogRow(section,{kind:'model_response',label:'모델 전환',at:e.at,text:data.responseModel+' · '+e.model},false,key);
 data.responseModel=e.model;
 const seconds=data.request?Math.max(0,Math.round((Date.parse(e.at)-Date.parse(data.request.at))/1000)):null;
 const pending={seq:e.seq,at:e.at,calls:e.calls,usage:e.usage+(seconds==null?'':' · '+seconds+'초'),usage_title:e.usage_title};
 data.request=null;
 if(e.message||e.calls===0)modelRow(section,pending,key,e.message||'(빈 응답)');
 else data.pending=pending;
}
function appendLogCommentary(section,e) {
 section.commentary ||= new Map();
 const key=`${e.request}:${e.attempt}:${e.item}`;
 let item=section.commentary.get(key);
 if(e.op==='reset'){item?.node.remove();section.commentary.delete(key);return;}
 if(!item) {
  const node=document.createElement('div');node.className='log-commentary';
  item={node,text:'',truncated:false};section.commentary.set(key,item);
  const next=section.querySelector(':scope>.event-waiting')||section.querySelector(':scope>.run-nested');section.insertBefore(node,next);
 }
 if(e.op==='append')item.text+=e.text||'';
 if(e.op==='begin')item.text=e.text||'';
 if(e.op==='truncated')item.truncated=true;
 item.node.textContent=item.text.trimEnd()+(item.truncated?'\n미리보기 한도 도달':'');
}
function appendLogEvent(section,e,open,key) {
 if(e.kind==='note'&&e.design_stream==='commentary'){appendLogCommentary(section,e);return;}
 if(e.kind==='note'&&e.design_stream===true)return;
 if(e.kind==='model_request'||e.kind==='model_response'){appendModelEvent(section,e,open,key);return;}
 const pair=logPair(section,e);
 if(pair) {
  pair.dataset.paired=String(e.seq);pair.logData.result=e;
  const result=pair.querySelector('.event-result');result.textContent=e.result;result.dataset.tone=e.tone;
  if(e.tone==='error')pair.querySelector('.kind-chip').className='kind-chip kind-error';
  if(pair.getAttribute('aria-expanded')==='true')showEventBody(pair);
  return;
 }
 const line=drawLogRow(section,e,open,key);
 if(e.kind==='tool_call'&&section.modelData.pending){
  const pending=section.modelData.pending;addEventUsage(line,pending);section.modelData.pending=null;
 }
}
function logEventText(e) {
 if(e.path!=null&&e.added!=null){
  const removed=e.removed==null?'':' <span class="diff-del mono">−'+V.esc(e.removed)+'</span>';
  const action=e.label==='write_file'?'쓰기':'수정';
  return action+' · <span class="mono">'+V.esc(e.path)+'</span> · <span class="diff-add mono">+'+V.esc(e.added)+'</span>'+removed;
 }
 return logSentence(e);
}
function commandResult(e) {
 if(e.kind!=='tool_result')return null;
 const match=String(e.text||'').match(/^(.*) · (exit -?\d+(?: · .*)?)$/);
 if(!match||!match[1])return null;
 return {command:match[1],result:match[2]};
}
function logSentence(e) {
 const command=commandResult(e);
 if(command)return '명령 · <span class="mono">'+V.esc(command.command)+'</span>';
 const names={read_output:'출력',diff:'비교',skill:'스킬',read_file:'읽기',list_dir:'목록',search:'검색',delete_file:'삭제',run:'명령',submit:'제출',ask_user:'질문'};
 const action=names[e.label]||'';
 const mono=['read_file','list_dir','search','delete_file','run','read_output','diff','skill'].includes(e.label);
 const body=mono?'<span class="mono">'+V.esc(e.text||'')+'</span>':V.esc(e.text||'');
 return action&&e.text?action+' · '+body:body||action;
}
function drawLogRow(section,e,open,key) {
 const line=document.createElement('div');line.className='event';line.dataset.kind=e.kind;line.dataset.at=e.at;
 if(e.kind==='tool_call')line.setAttribute('data-call',e.call||'');
 line.logData={key,call:e.kind==='tool_call'?e:null,result:e.kind==='tool_result'?e:null,response:!['tool_call','tool_result'].includes(e.kind)?e:null,bodies:new Map(),pending:new Map()};
 const command=commandResult(e),waiting=command?command.result:(e.kind==='tool_call'?(open?'실행 중…':'—'):'');
 line.innerHTML=`<div class="event-line"><time title="${V.esc(V.stamp(e.at))}">${e.more?`<span class="event-arrow chevron folded">${V.icons.down}</span>`:''}${V.clock(e.at)}</time>`+V.eventChip(e)+'<span class="event-text">'+logEventText(e)+'</span><span class="event-end"><span class="event-result" data-tone="'+V.esc(e.tone||'')+'">'+V.esc(waiting)+'</span></span></div>';
 if(e.more) {
  line.setAttribute('role','button');line.tabIndex=0;line.setAttribute('aria-expanded','false');
  line.onclick=event=>{if(!event.target.closest('.event-detail'))toggleEventDetail(line);};
  line.onkeydown=event=>{if(event.target===line&&['Enter',' '].includes(event.key)){event.preventDefault();toggleEventDetail(line);}};
 }
 const next=section.querySelector(':scope>.event-waiting')||section.querySelector(':scope>.run-nested');section.insertBefore(line,next);
 return line;
}
function toggleEventDetail(line) {
 const expanded=line.getAttribute('aria-expanded')!=='true';line.setAttribute('aria-expanded',String(expanded));
 line.querySelector('.event-arrow').classList.toggle('folded',!expanded);
 let detail=line.querySelector('.event-detail');
 if(!detail){detail=document.createElement('div');detail.className='event-detail';line.append(detail);}
 detail.hidden=!expanded;
 if(expanded)showEventBody(line);
}
async function showEventBody(line) {
 const data=line.logData,detail=line.querySelector('.event-detail');
 const resultTool=['read_file','list_dir','search','read_output','diff','skill','run','delete_file',''].includes(data.call?.label||'');
 const event=data.call?(data.result&&(resultTool||data.result.tone==='error')?data.result:data.call):data.response||data.result;
 const seq=event.seq;
 let part=detail.firstChild;
 if(part?.dataset.seq===String(seq)&&!part.dataset.failed)return;
 if(!part){part=document.createElement('div');detail.append(part);}
 part.dataset.seq=String(seq);delete part.dataset.failed;
 if(data.bodies.has(seq)){paintEventBody(part,data.bodies.get(seq));return;}
 part.textContent='불러오는 중…';markCut(part,0);
 if(data.pending.has(seq))return;
 const request=get(taskReadPath('/api/log/',data.key)+'&event='+seq);data.pending.set(seq,request);
 try {
  const body=await request;data.bodies.set(seq,body);
  if(part.dataset.seq===String(seq))paintEventBody(part,body);
 } catch(error) {
  if(part.dataset.seq!==String(seq))return;
  if(error.cancelled){delete part.dataset.seq;part.textContent='';return;}
  part.textContent='오류: '+error.message;part.dataset.failed='true';
 } finally {data.pending.delete(seq);}
}
function markCut(part,cut) {
  const next=part.nextElementSibling, note=next && next.classList.contains('source-cut')?next:null;
  if(!cut){if(note)note.remove();return;}
  const node=note||document.createElement('p');
  node.className='source-cut callout';
  node.innerHTML=V.icons.alert+'<span>원문이 '+cut+'자에서 잘렸습니다</span>';
  if(!note)part.after(node);
}
function paintEventBody(part,body) {
 const markdown=body.format==='markdown'&&!body.diff&&!body.diff_lines;
 const slot=document.createElement(markdown?'div':'pre');slot.setAttribute('data-user','');
 if(markdown)slot.className='markdown';
 part.replaceChildren(slot);
 if(body.diff_lines){
  const parsed=V.sourceParts(body.text||'');
  paintDiffLines(slot,parsed.text);markCut(part,parsed.cut);return;
 }
 if(!body.diff){const parsed=V.sourceParts(body.text||'');if(body.format==='markdown')slot.innerHTML=V.md(parsed.text);else slot.textContent=parsed.text;markCut(part,parsed.cut);return;}
 const oldCut=V.sourceParts(body.diff.old||''), newCut=V.sourceParts(body.diff.new||'');
  slot.append(document.createTextNode(body.diff.path+'\n\n'));
 for(const [prefix,style,parsed] of [['- ','diff-del-line',oldCut],['+ ','diff-add-line',newCut]]){
  if(!parsed.text)continue;
  for(const textLine of parsed.text.replace(/\n$/,'').split('\n')){const line=document.createElement('span');line.className=style;line.textContent=prefix+textLine+'\n';slot.append(line);}
 }
 markCut(part,oldCut.cut||newCut.cut);
}
// paintDiffLines marks "- " and "+ " lines of a Goal update diff and wraps the
// changed middle of an adjacent delete/add pair, past its common head and tail.
function paintDiffLines(slot,text) {
 const lines=text.replace(/\n$/,'').split('\n'), marks=diffWordRanges(lines);
 lines.forEach((line,index)=>{
  const prefix=line.slice(0,2);
  if(prefix!=='- '&&prefix!=='+ '){slot.append(document.createTextNode(line+'\n'));return;}
  const chars=[...line.slice(2)], [start,end]=marks[index], node=document.createElement('span');
  node.className=prefix==='- '?'diff-del-line':'diff-add-line';
  node.append(document.createTextNode(prefix+chars.slice(0,start).join('')));
  if(end>start){const word=document.createElement('span');word.className='diff-word';word.textContent=chars.slice(start,end).join('');node.append(word);}
  node.append(document.createTextNode(chars.slice(end).join('')+'\n'));slot.append(node);
 });
}
function diffWordRanges(lines) {
 const marks=lines.map(()=>[0,0]);
 for(let i=0;i+1<lines.length;i++){
  if(!lines[i].startsWith('- ')||!lines[i+1].startsWith('+ '))continue;
  const left=[...lines[i].slice(2)], right=[...lines[i+1].slice(2)];
  let head=0;
  while(head<left.length&&head<right.length&&left[head]===right[head])head++;
  let tail=0;
  while(tail<left.length-head&&tail<right.length-head&&left[left.length-1-tail]===right[right.length-1-tail])tail++;
  marks[i]=[head,left.length-tail];marks[i+1]=[head,right.length-tail];
  i++;
 }
 return marks;
}
function quotaProgress() {
 if (state.quotaPending && (!state.quotas.some(V.quotaQueryable) || state.quotas.some(q=>V.quotaQueryable(q) && [q.observed_at,q.error_at].some(at=>Date.parse(at)>state.quotaPending)))) finishQuota();
}
function finishQuota() {
 clearTimeout(state.quotaTimer);state.quotaTimer=null;state.quotaPending=0;
}
async function refreshQuota() {
 if(state.quotaPending || state.snapshot.engine.state==='stopped')return;
 state.quotaError='';state.quotaPending=Date.now();
 state.quotaTimer=setTimeout(()=>{finishQuota();state.quotaError='조회 시간 초과';quotas();},30000);
 quotas();
 const pending=state.quotaPending;
 try {await post('/quota/refresh',{});await refresh();}
 catch(error){if(state.quotaPending!==pending)return;finishQuota();state.quotaError='조회 실패';quotas();fail(error);}
}
// The six role arrays as the screen would save them: local edits, inherited parents, else the file (§18.9).
Object.assign(state,{saveRequest:null});
function readRoles() {
 return Object.fromEntries(V.roleTableOrder.map(name=>[name,roleArray(name)]));
}
function settingsPayload(kind) {
 if(kind.startsWith('role:')){const role=kind.slice(5);return {role,before:state.saveDrafts.get(kind)?.before||state.settings.roles[role]||[],entries:roleArray(role).map(r=>({...r}))};}
 if(kind==='retro')return {retro:{every:state.settings.retro.every,at:state.settings.retro.at}};
 if(kind==='limits')return {max_parallel_tasks:Number($('max-parallel-tasks').value)};
 if(kind==='cache')return {claude_ttl:document.querySelector('[data-cache]:checked')?.value||state.settings.cache?.claude_ttl||'1h'};
 if(kind==='judge')return {enabled:document.querySelector('[data-judge-enabled]').getAttribute('aria-pressed')==='true'};
 if(kind.startsWith('credits:'))return {account:kind.slice(8),allow:document.querySelector(`[data-credits="${CSS.escape(kind.slice(8))}"]`).getAttribute('aria-pressed')==='true'};
 const shown=[...(state.settings.models_shown||[])],capabilities={};
 const used=V.configuredModels(readRoles());
 const addModel=key=>{
  const colon=key.indexOf(':'),provider=key.slice(0,colon),id=key.slice(colon+1);
  const live=state.settings.models[provider]?.find(m=>m.id===id),stored=state.settings.savedModels?.[provider]?.find(m=>m.id===id);
  const given=!!live && !live.capability_lookup_failed && state.settings.models.status?.[provider]?.ok!==false;
  const windowEdit=state.windowEdits.get(key), effortEdit=state.effortEdits.get(key);
  if(!given && !stored && windowEdit===undefined && effortEdit===undefined)return;
  // A provided value wins, then the typed one, then the saved one; the table value is display only (§18.9).
  const providerTokens=given?Number(live?.provider_tokens||0):0, meta=given?live:stored;
  const window=providerTokens>0?providerTokens:windowEdit!==undefined?windowEdit:Number(stored?.context_tokens||0);
  // The provider's list wins, then the typed one, then the saved one; the table value is display only (§18.9).
  const efforts=given && Array.isArray(live?.reasoning_efforts) ? live.reasoning_efforts : effortEdit!==undefined ? effortEdit : Array.isArray(stored?.reasoning_efforts) ? stored.reasoning_efforts : null;
  capabilities[key]={context_tokens:window,reasoning_efforts:efforts,service_tiers:meta?.service_tiers??null};
 };
 for(const key of shown)addModel(key);
 // A window or strength typed for a role model outside the selection joins `shown`.
 for(const key of new Set([...state.windowEdits.keys(),...state.effortEdits.keys()]))if(!shown.includes(key)&&used.has(key)){shown.push(key);addModel(key);}
 return {shown,capabilities};
}
function keepInvalidSettings(kind) {
 state.saveQueue.delete(kind);
 const payload=settingsPayload(kind);
 if(kind==='limits')payload.max_parallel_tasks=$('max-parallel-tasks').value;
 if(state.saveDrafts.get(kind)?.revision)payload.revision=state.saveDrafts.get(kind).revision;
 state.saveDrafts.set(kind,payload);applySettingsDrafts(state.settings);
 state.settingsSerial++;
 if(!state.saveQueue.size){clearTimeout(state.saveTimer);state.saveTimer=null;}
}
function autosave(kind) {
 if(kind.startsWith('role:')&&!validRoles(kind.slice(5))){keepInvalidSettings(kind);saveMark(kind,'invalid');return;}
 if(kind==='limits'&&!$('max-parallel-tasks').validity.valid){keepInvalidSettings(kind);settingsError(kind,'병렬 수는 1~16 정수입니다.');return;}
 if(kind==='retro'&&![...document.querySelectorAll('[data-retro]')].every(input=>input.validity.valid)){keepInvalidSettings(kind);settingsError(kind,'빈도와 시각을 확인하세요.');return;}
 clearTimeout(state.saveTimer);state.saveTimer=null;
 const payload=settingsPayload(kind);state.settingsSerial++;
 if(state.saveDrafts.get(kind)?.revision)payload.revision=state.saveDrafts.get(kind).revision;
 state.saveDrafts.set(kind,payload);
 if(kind==='retro')Object.assign(state.settings.retro,payload.retro);
 if(kind==='limits')state.settings.limits={max_parallel_tasks:payload.max_parallel_tasks};
 if(kind==='cache')state.settings.cache={claude_ttl:payload.claude_ttl};
 if(kind==='judge')state.settings.judge={...state.settings.judge,enabled:payload.enabled};
 if(kind.startsWith('credits:'))state.settings.credits={...state.settings.credits,[payload.account]:payload.allow};
 state.saveQueue.add(kind);saveMark(kind,'pending');
 if(state.dragging)return;
 state.saveTimer=setTimeout(()=>{state.saveTimer=null;flushSettings();},500);
}
// A role may be saved with every entry chosen; an optional role is valid only while switched off.
function validRoles(name) {
 const entries=roleArray(name);
 return entries.length?entries.every(r=>!!r.model):V.offRoles.includes(name);
}
async function flushSettings() {
 if(state.saveBusy)return state.saveRequest;
 if(state.dragging || !state.saveQueue.size)return;
 state.saveBusy=true;
 state.saveRequest=saveSettingsQueue();
 return state.saveRequest;
}
async function saveSettingsQueue() {
 try {
  while(state.saveQueue.size && !state.saveTimer && !state.dragging)await sendSettings();
 }finally{state.saveBusy=false;}
}
async function sendSettings() {
 const kind=state.saveQueue.values().next().value;
 state.saveQueue.delete(kind);
 if(kind.startsWith('role:')&&!validRoles(kind.slice(5))){keepInvalidSettings(kind);saveMark(kind,'invalid');return;}
 const payload=state.saveDrafts.get(kind);
 if(['retro','models'].includes(kind)&&!payload.revision)payload.revision=state.settings.revision;
 // The array this request carries is recorded as sent, so a late error names a row of it (§18.9).
 if(kind.startsWith('role:'))state.saveMarks.set(kind,{...state.saveMarks.get(kind),sent:payload.entries.map(r=>({...r}))});
 saveMark(kind,'saving');
 try {
  const path=kind.startsWith('role:')?'/settings/roles':kind==='judge'?'/judge/enabled':kind.startsWith('credits:')?'/provider/credits':'/settings/'+kind;
  const result=await post(path,['retro','models'].includes(kind)?{revision:state.settings.revision,...payload}:payload);
  if(result.status===200) {
   const beforeRoles=state.settings.roles;
   if(result.revision)state.settings.revision=result.revision;
   if(kind==='models'){
    const beforeSaved=state.settings.savedModels;
    state.settings.savedModels=Object.fromEntries(V.providers().map(p=>p.id).map(provider=>[provider,payload.shown.filter(key=>key.startsWith(provider+':')).map(key=>({id:key.slice(provider.length+1),...payload.capabilities[key]}))]));
    // Only this save's own values stop being pending; a newer selection or edit stays.
    for(const [key,value] of state.windowEdits)if(payload.shown.includes(key)&&payload.capabilities[key]?.context_tokens===value)state.windowEdits.delete(key);
    for(const [key,value] of state.effortEdits)if(payload.shown.includes(key)&&JSON.stringify(payload.capabilities[key]?.reasoning_efforts)===JSON.stringify(value))state.effortEdits.delete(key);
    state.settings.models_shown=(state.saveDrafts.get('models')||payload).shown;
    // A role row shows these stored abilities, so the roles whose values changed are drawn again from
    // the accepted ones; an untouched role keeps its rows, focus and open menu (§18.9).
    paintRoleCapabilities(beforeSaved,state.settings.savedModels);
    paintShownModels();
   }
   if(['limits','cache'].includes(kind))state.settings.revision=(await get('/api/settings')).revision;
   const newer=state.saveDrafts.get(kind);
   if(result.revision&&payload.revision&&newer&&newer!==payload&&newer.revision===payload.revision)newer.revision=result.revision;
   if(kind.startsWith('role:')) {
    if(newer&&newer!==payload&&JSON.stringify(newer.before)===JSON.stringify(payload.before))newer.before=payload.entries;
    for(const [key,draft] of state.saveDrafts)if(key.startsWith('role:')&&key!==kind)draft.before=result.roles[draft.role];
    state.settings.roles=result.roles;state.settings.roles_inherited=result.roles_inherited;
    // The accepted array replaces this role's local edit only if no newer edit arrived meanwhile.
    if(!newer||JSON.stringify(newer.entries)===JSON.stringify(payload.entries))state.roleArrays.delete(payload.role);
   }
   if(state.saveDrafts.get(kind)===payload){state.saveDrafts.delete(kind);saveMark(kind,'saved');}
   if(kind.startsWith('role:')){syncRoleCards(beforeRoles,payload.role);fillModelChoices();paintSaveMarks();}
   if(kind.startsWith('credits:'))accountQuotas();
   if(kind==='retro')updateRetroStatus((await get('/api/settings')).retro);
  } else if(result.status===409) {
   // A conflict discards local role edits so the file's arrays are drawn again.
   state.saveDrafts.clear();state.saveMarks.clear();state.roleArrays.clear();state.roleEdited.clear();
   clearTimeout(state.saveTimer);state.saveTimer=null;state.saveQueue.clear();
   finishDrag(true,true);
   state.settingsSerial++;
   const data=await get('/api/settings?profiles=1');
   finishDrag(true,true);
   clearTimeout(state.saveTimer);state.saveTimer=null;state.saveQueue.clear();
   data.savedModels=data.models;
   state.settings=data;
   // Stored capabilities stay in savedModels; rows stay the provider lookup, whose windows keep winning (§18.9).
   if(state.models)data.models=state.models;
   // A column gesture in flight keeps its table; the end callback reads the file again.
   if(screen==='settings' && tableSizing.active){state.settingsDirty=true;state.tablePending=true;}
   else if(screen==='settings')paintSettings(data,true);
   toast('설정 파일이 다른 곳에서 바뀌어 다시 불러왔다','info');
  } else if(result.status===400)settingsError(kind,result.error||result.message);
  else throw new Error(result.error||result.message||String(result.status));
 } catch(error) {if(!error.cancelled)settingsError(kind,error.message);}
}
function saveMark(kind,phase,error='',row=null) {
 state.saveMarks.set(kind,{...state.saveMarks.get(kind),phase,error,row});paintSaveMarks();
}
function paintSaveMarks() {
 for(const node of document.querySelectorAll('[data-save]')) {
  const kind=node.dataset.save, mark=state.saveMarks.get(kind);if(!mark)continue;
  const {phase,error}=mark, saving=phase==='pending'||phase==='saving';
  // Only saving shows a mark; a saved setting clears it and no '저장됨' is written (UI 표준 §5.7).
  node.innerHTML=saving?V.icons.spinner:'';
  const label=saving?'저장 중':'';
  node.setAttribute('aria-label',label);node.title=label;
  const retry=()=>V.smallButton('다시 시도',`data-action="settings-retry" data-kind="${V.esc(kind)}"`);
  // A role has one mark in its head; a failure sits in the row the server named, and only while
  // the role's array is still the one that save carried. Otherwise the head's mark carries it (§18.9).
  if(kind.startsWith('role:')){
   const named=phase==='error'?mark.row:null, head=phase==='error'&&!Number.isInteger(named);
   if(head)node.innerHTML=V.esc(error)+retry();
   for(const row of node.closest('tbody[data-role]')?.querySelectorAll('tr[data-role-row]')||[]){
    const hit=Number.isInteger(named)&&Number(row.dataset.roleRow)===named;
    row.classList.toggle('save-failed',hit);
    const message=row.querySelector('.model-error');
    if(message)message.innerHTML=hit?V.esc(error)+retry():'';
   }
   continue;
  }
  const box=node.closest('.settings-section,.account-actions');
  box?.classList.toggle('save-failed',phase==='error');
  const message=box?.querySelector('.model-error');
  if(message)message.innerHTML=V.esc(error)+(error?retry():'');
 }
}
function settingsError(kind,message) {
 const match=String(message).match(/roles\.(\w+)\[(\d+)\]/);
 // The server's index names an entry of the array that was sent; it names a row of this screen only
 // while the role's array is still that one, else only the role's save mark carries it (§18.9).
 const sent=match&&state.saveMarks.get(kind)?.sent;
 const same=match&&Array.isArray(sent)&&JSON.stringify(sent)===JSON.stringify(roleArray(match[1]));
 saveMark(kind,'error',message||'저장하지 못했습니다. 다시 시도하세요.',same?Number(match[2]):null);
 if(kind==='retro'){const node=document.querySelector('#retro-card .model-error');if(node)node.innerHTML=V.esc(message)+V.smallButton('다시 시도',`data-action="settings-retry" data-kind="${V.esc(kind)}"`);}
}
// A window edit is confirmed as it is typed, so a repaint and a plain focus move both keep it.
function windowEdit(input) {
 // An unfinished number ("-", "1e") has an empty value and validity.badInput: it is not a blank.
 if(input.validity?.badInput)return;
 const value=Number(input.value||0);
 if(!Number.isInteger(value)||value<0)return;
 state.windowEdits.set(input.dataset.window,value);
 autosave('models');
}
// A strength list is edited together: the panel's boxes say which levels this model accepts.
function effortEdit(input) {
 const levels=V.effortOrder.filter(level=>document.querySelector(`[data-effort="${CSS.escape(input.dataset.effort)}"][data-level="${level}"]`)?.checked);
 state.effortEdits.set(input.dataset.effort,levels);
 autosave('models');
}
document.addEventListener('change',event=>{
 if(event.target.matches('[data-window]')){windowEdit(event.target);return;}
 if(event.target.matches('[data-cache]')){autosave('cache');return;}
 if(event.target.matches('[data-cache-days]')){cacheDaysChanged(event.target.value);paintSettings(state.settings);return;}
 if(event.target.matches('[data-effort]')){effortEdit(event.target);return;}
 if(!event.target.matches('[data-shown]'))return;
 // The row order and the search state stay as they are; only the pick set changes.
 const picked=event.target.dataset.shown, box=event.target.closest('tr[data-key]');
 const next=new Set(state.settings.models_shown||[]);
 if(event.target.checked)next.add(picked);else next.delete(picked);
 state.settings.models_shown=[...next];
 if(box)box.dataset.used=String(event.target.checked);
 fillModelChoices();autosave('models');
});
document.addEventListener('input',event=>{
 if(state.columnMenu && event.target===state.columnMenu.input){state.columnMenu.index=-1;paintColumnFilter();return;}
 // Typing is also an edit: it survives a repaint and needs no later change event.
 if(event.target.matches('[data-window]')){windowEdit(event.target);return;}
 if(event.target.matches('[data-models-search]')){state.modelsSearch=event.target.value;filterModels();return;}
 if(event.target.id==='max-parallel-tasks')autosave('limits');
});
document.addEventListener('click',event=>{
 const input=event.target.closest('[data-credits],[data-judge-enabled]');if(!input)return;
 input.setAttribute('aria-pressed',String(input.getAttribute('aria-pressed')!=='true'));
 autosave(input.matches('[data-credits]')?'credits:'+input.dataset.credits:'judge');
});
async function post(path,data,source='',form=false,signal=null) {
 const origin=addressKey;
 try {
 const response=await fetch(source?sourcePath(path,source):path,{method:'POST',keepalive:path.startsWith('/settings/'),...(signal?{signal}:{}),headers:{'Content-Type':form?'application/x-www-form-urlencoded':'application/json'},body:form?new URLSearchParams(data):JSON.stringify(data)});
 const text=await response.text();
 let result;try{result=JSON.parse(text);}catch{result={message:text};}
 if(!response.ok && !path.startsWith('/settings/') && !path.startsWith('/design/'))throw new Error(result.error||result.message||String(response.status));
 return {...result,status:response.status};
 }catch(error){if(signal?.aborted)throw Object.assign(new Error('요청 취소'),{cancelled:true});throw Object.assign(error,{address:origin});}
}
Object.assign(state,{compareData:null,compareForm:null});
async function drawCompare(serial) {
 const path=route, report=path.startsWith('/compare/report/');
 const data=await get(report?'/api'+path:'/api/compare');
 if(serial!==state.serial || path!==route)return;
 state.compareData=data;paintCompare();
}
function paintCompare() {
 if(!state.compareData || screen!=='compare')return;
 const wrap=$('content-wrap'), top=wrap.scrollTop;
 const report=route.startsWith('/compare/report/');
 if(report && state.compareData.id!==route.split('/')[3])return;
 if(!report && !state.compareData.compares)return;
 $('content').innerHTML=report?V.compareReport(state.compareData,state.goalPending):V.compareList(state.compareData);
 wrap.scrollTop=top;
 if(report)return;
 // The list reached by leaving a report returns focus to the row that opened it.
 const back=state.pageFocus;state.pageFocus=null;
 if(back?.compare)[...$('content').querySelectorAll('tr[data-compare]')].find(row=>row.dataset.compare===back.compare)?.focus({preventScroll:true});
}
async function compareDialog(opener) {
 if($('compare-dialog'))return;
 const ids=new Set((state.compareData?.compares||[]).map(c=>c.id)), date=new Date();
 const prefix='c'+String(date.getMonth()+1).padStart(2,'0')+String(date.getDate()).padStart(2,'0')+'-';
 let n=1;while(ids.has(prefix+n))n++;
 const dialog=document.createElement('dialog');dialog.id='compare-dialog';dialog.innerHTML=V.compareDialog(prefix+n);
 const form={dialog,selected:new Set(),page:1,rows:[],serial:0,busy:false,models:{}};
 state.compareForm=form;document.body.append(dialog);
 dialog.returnFocus=opener||document.activeElement;dialog.onclose=()=>{const back=dialog.returnFocus;form.serial++;dialog.remove();if(state.compareForm===form)state.compareForm=null;queueMicrotask(()=>returnFocus(back));};
 dialog.oncancel=event=>{if(form.busy)event.preventDefault();};
 $('compare-arms').innerHTML=['a','b'].map(name=>V.compareArm(name)).join('');
 $('compare-search').oninput=()=>{form.page=1;loadCompareCandidates(form);};
 $('compare-candidates').onchange=event=>{
  const key=event.target.dataset.compareSource;if(!key)return;
  if(event.target.checked)form.selected.add(key);else form.selected.delete(key);
  $('compare-count').textContent=`선택 ${form.selected.size}개`;
 };
 $('compare-form').onsubmit=event=>{event.preventDefault();submitCompare(form);};
 dialog.showModal();loadCompareCandidates(form);
 try {
  form.models=(await get('/api/settings')).models;
  if(state.compareForm!==form)return;
  for(const arm of dialog.querySelectorAll('.compare-arm'))arm.querySelector('.model-menu').innerHTML=V.modelMenu('compare',arm.dataset.model,form.models);
 }catch(error){if(!error.cancelled && state.compareForm===form)$('compare-error').textContent=error.message;}
}
async function loadCompareCandidates(form) {
 const serial=++form.serial, page=form.page, query=$('compare-search').value;
 $('compare-more').disabled=true;
 if(page===1){form.rows=[];$('compare-candidates').innerHTML=V.empty('불러오는 중…');}
 try {
  const data=await get(`/api/compare/candidates?q=${encodeURIComponent(query)}&page=${page}`);
  if(state.compareForm!==form || serial!==form.serial)return;
  form.rows=page===1?data.rows:form.rows.concat(data.rows);
  $('compare-candidates').innerHTML=V.compareCandidates(form.rows,form.selected);
  $('compare-more').hidden=page*50>=data.total;
 }catch(error){if(!error.cancelled && state.compareForm===form && serial===form.serial){form.page=Math.max(1,page-1);$('compare-error').textContent=error.message;}}
 finally{if(state.compareForm===form && serial===form.serial)$('compare-more').disabled=false;}
}
function pickCompareModel(option) {
 const arm=option.closest('.compare-arm'), value=option.dataset.pick;
 closeMenus();arm.dataset.model=value;
 const r=selectedModel(arm),button=arm.querySelector('.model-name'),c=entryCapability(arm,state.compareForm.models),select=arm.querySelector('[name=effort]');
 button.textContent=r.provider+'/'+r.model;button.focus();
 const current=select.value||'high',levels=V.modelLevels(c),note=V.effortNote(c,current);
 select.innerHTML=[...new Set([...(levels.length?levels:[current]),...(note?[current]:[])])].map(e=>`<option value="${V.esc(e)}" ${e===current?'selected':''}>${V.esc(e)}${e===current&&note?' · '+note:''}</option>`).join('');
 select.value=current;entryFast(arm,c,true);
 arm.querySelector('.model-menu').innerHTML=V.modelMenu('compare',value,state.compareForm.models);
}
async function compareAction(action,button) {
 if(action==='compare-new'){await compareDialog(button);return;}
 const form=state.compareForm;if(!form || form.busy)return;
 if(action==='compare-cancel'){form.dialog.close();return;}
 if(action==='compare-more'){form.page++;await loadCompareCandidates(form);return;}
 if(action==='compare-arm-add'){
  const names=new Set([...form.dialog.querySelectorAll('[name=arm]')].map(input=>input.value));
  let n=1;while(names.has('arm'+n))n++;
  $('compare-arms').insertAdjacentHTML('beforeend',V.compareArm('arm'+n,form.models));return;
 }
 if(action==='compare-arm-delete'){
  if(form.dialog.querySelectorAll('.compare-arm').length>2)button.closest('.compare-arm').remove();
 }
}
function comparePlan(form) {
 const arms={};
 for(const arm of form.dialog.querySelectorAll('.compare-arm')) {
  const name=arm.querySelector('[name=arm]').value, r=selectedModel(arm);
  if(Object.hasOwn(arms,name))throw new Error('arm 이름이 중복됩니다.');
  if(!r.model)throw new Error('각 arm의 모델을 선택하세요.');
  arms[name]=[{...r,effort:arm.querySelector('[name=effort]').value,service_tier:arm.dataset.tier||''}];
 }
 return {id:form.dialog.querySelector('[name=id]').value,arms,tasks:[...form.selected]};
}
async function submitCompare(form) {
 if(form.busy || state.writeBusy)return;
 const button=form.dialog.querySelector('[type=submit]'), fields=form.dialog.querySelector('fieldset');
 try {
  const plan=comparePlan(form);
  if(!plan.tasks.length)throw new Error('Task를 선택하세요.');
  form.busy=true;state.writeBusy=true;fields.disabled=true;button.disabled=true;$('compare-error').textContent='';
  await post('/compare/add',plan);
  form.dialog.close();await navigate('/compare/report/'+plan.id);
 }catch(error){if(form.dialog.open)$('compare-error').textContent=error.message;else fail(error);}
 finally{if(form.busy)state.writeBusy=false;form.busy=false;fields.disabled=false;button.disabled=false;}
}
// The compare dialog's controls; its submit is the form's own handler.
for(const name of ['compare-new','compare-cancel','compare-more','compare-arm-add','compare-arm-delete'])
 onAction(name, button=>compareAction(name,button));

function accountDialog(opener) {
 if($('account-dialog'))return;
 const dialog=document.createElement('dialog');dialog.id='account-dialog';dialog.innerHTML=V.accountDialog();
 dialog.setAttribute('aria-label','계정 추가');dialog.returnFocus=opener||document.activeElement;dialog.onclose=()=>{const back=dialog.returnFocus;dialog.remove();queueMicrotask(()=>returnFocus(back));};
 document.body.append(dialog);dialog.showModal();
}
function closeProjectMenus() {
 for(const menu of document.querySelectorAll('.project-row-menu .row-menu'))if(menu.matches(':popover-open')){menu.hidePopover();menu.parentElement?.querySelector('[data-action="project-menu"]')?.setAttribute('aria-expanded','false');}
}
function projectPathName(path) {
 const parts=String(path||'').split(/[/\\]/).filter(Boolean);
 return parts.length?parts[parts.length-1]:'';
}
function projectStartChoice() {
 return document.querySelector('#project-start input[value="clone"]')?.checked?'clone':'init';
}
function projectActionsText(data) {
 if(projectStartChoice()==='clone')return 'clone 뒤 결정';
 if(data?.state==='invalid' || (data?.failures||[]).length)return '';
 const plan=data?.actions||{}, files=plan.files||[];
 const parts=[];
 if(plan.init)parts.push('git init');
 const work=[...files,data?.theora?'설정 유지':'설정 생성'].filter(Boolean).join('·');
 if(work)parts.push(work);
 if(plan.guide)parts.push('gate 없음');
 if(plan.init || files.length)parts.push((data?.branch||'main')+'에 commit 1개');
 return parts.join(' · ');
}
function projectStatusText(data) {
 const plan=data?.actions||{}, files=plan.files||[];
 if(data?.theora && data.state==='git' && !plan.init && !files.length)return 'Theora 프로젝트 · 목록에만 추가';
 if(data?.state==='missing')return '폴더 없음';
 if(data?.state==='empty')return '빈 폴더';
 if(data?.state==='no_git')return 'git 없음';
 if(data?.state==='git')return 'git 있음'+(data.branch?' · '+data.branch:'');
 return '';
}
function applyProjectInspect(data) {
 const status=$('project-status');if(!status)return;
 status.dataset.state=data.state||'';
 status.textContent=projectStatusText(data);
 const choice=['missing','empty','no_git'].includes(data.state);
 const start=$('project-start');if(start)start.hidden=!choice;
 if(!choice){const init=start?.querySelector('input[value="init"]');if(init)init.checked=true;const row=$('project-clone-row');if(row)row.hidden=true;}
 if($('project-actions'))$('project-actions').textContent=projectActionsText(data);
 if($('project-error'))$('project-error').textContent=(data.failures||[]).join('\n');
}
function bindProjectDialog(dialog) {
 const path=$('project-path'), name=$('project-name');
 path?.addEventListener('input',()=>{
  if(name && !dialog.nameEdited)name.value=projectPathName(path.value);
  clearTimeout(dialog.inspectTimer);
  dialog.inspectTimer=setTimeout(()=>readProjectInspect(dialog),300);
 });
 name?.addEventListener('input',()=>{dialog.nameEdited=true;});
 const syncStart=()=>{
  const clone=projectStartChoice()==='clone', row=$('project-clone-row');
  if(row)row.hidden=!clone;
  if($('project-actions'))$('project-actions').textContent=projectActionsText(dialog.inspect);
 };
 $('project-start')?.addEventListener('change',syncStart);
 $('project-start')?.addEventListener('click',syncStart);
}
async function readProjectInspect(dialog) {
 const path=$('project-path');if(!path || !dialog.isConnected)return;
 const serial=++dialog.inspectSerial;
 if(!path.value.trim()){applyProjectInspect({state:''});return;}
 try {
  const data=await get('/api/project/inspect?path='+encodeURIComponent(path.value));
  if(serial!==dialog.inspectSerial || !dialog.isConnected || dialog.busy)return;
  dialog.inspect=data;applyProjectInspect(data);
 }catch(error){if(serial===dialog.inspectSerial && dialog.isConnected && $('project-status'))$('project-status').textContent=error.message;}
}
function projectDialog(opener, options={}) {
 if($('project-dialog'))return;
 const kind=options.kind||'add';
 const title=kind==='rename'?'이름 수정':kind==='move'?'디렉터리 바꾸기':'프로젝트 추가';
 const confirm=kind==='add'?'추가':'저장';
 const dialog=document.createElement('dialog');dialog.id='project-dialog';
 dialog.setAttribute('aria-label',title);
 dialog.kind=kind;dialog.projectName=options.name||'';dialog.nameEdited=kind!=='add';dialog.inspectSerial=0;
 dialog.innerHTML=V.dialogShell({title,body:V.projectForm(kind,options),confirm,cancelAction:'project-cancel',confirmAction:'project-submit'});
 dialog.returnFocus=opener||document.activeElement;
 dialog.onclose=()=>{clearTimeout(dialog.inspectTimer);dialog.projectAbort?.abort();const back=dialog.returnFocus;dialog.remove();queueMicrotask(()=>returnFocus(back));};
 dialog.oncancel=()=>{dialog.projectAbort?.abort();};
 document.body.append(dialog);bindProjectDialog(dialog);dialog.showModal();
 (kind==='rename'?$('project-name'):$('project-path'))?.focus();
 if(kind==='move')readProjectInspect(dialog);
}
function askProjectRemove(button) {
 if($('project-confirm'))return;
 closeProjectMenus();
 const dialog=document.createElement('dialog');dialog.id='project-confirm';
 dialog.innerHTML=V.dialogShell({title:'제거',note:'목록에서만 뺍니다. 폴더와 기록은 남습니다.',confirm:'제거',cancelAction:'project-remove-cancel',confirmAction:'project-remove-ok'});
 dialog.projectName=button.dataset.name;
 dialog.returnFocus=button.closest('.project-row-menu')?.querySelector('[data-action="project-menu"]')||button;
 dialog.onclose=()=>{const back=dialog.returnFocus;dialog.remove();queueMicrotask(()=>returnFocus(back));};
 document.body.append(dialog);dialog.showModal();
}
async function projectWrite(dialog, path, body, title) {
 if(dialog.busy||state.writeBusy)return;
 const controls=[...dialog.querySelectorAll('button,input')].filter(node=>node.dataset.action!=='project-cancel' && node.dataset.action!=='project-remove-cancel');
 const controller=new AbortController();
 dialog.projectAbort=controller;dialog.busy=true;state.writeBusy=true;controls.forEach(node=>node.disabled=true);
 if($('project-error'))$('project-error').textContent='';
 try {
  const result=await post(path,body,'',false,controller.signal);
  dialog.close();
  const output=document.createElement('span');output.textContent=result.output||'';
  toast(title,'info','project-add',output,/^목록: WARN/m.test(result.output||''));
  projectData(await get('/api/projects'));await view(state.serial);
 }catch(error){if(error.cancelled)return;if(dialog.open && $('project-error'))$('project-error').textContent=error.message;else fail(error);}
 finally{dialog.busy=false;state.writeBusy=false;controls.forEach(node=>node.disabled=false);}
}
function projectSubmitBody(dialog) {
 const kind=dialog.kind||'add', body={};
 if(kind==='rename'){body.name=dialog.projectName;body.new_name=$('project-name').value.trim();return body;}
 if(kind==='move')body.name=dialog.projectName;
 else {const name=$('project-name').value.trim();if(name)body.name=name;}
 body.path=$('project-path').value;
 if(projectStartChoice()==='clone'){
  const address=$('project-clone').value.trim();
  if(!address){$('project-error').textContent='저장소 주소를 입력하세요.';return null;}
  body.clone=address;
 }
 return body;
}
function bindProjectMenu(button,menu) {
 if(menu.dataset.bound)return;
 menu.dataset.bound='1';
 menu.addEventListener('toggle',event=>{
  button.setAttribute('aria-expanded',String(event.newState==='open'));
  if(event.newState==='open')[...menu.querySelectorAll('button')].find(item=>!item.hasAttribute('disabled'))?.focus();
  else if(menu.contains(document.activeElement))button.focus();
 });
 menu.addEventListener('keydown',event=>V.menuKeys(event,menu,button,()=>menu.hidePopover()));
}
async function projectAction(action,button) {
 if(action==='project-menu'){
  const menu=button.parentElement.querySelector('.row-menu');
  bindProjectMenu(button,menu);
  const r=button.getBoundingClientRect();menu.style.top=r.bottom+'px';menu.style.right=Math.max(8,window.innerWidth-r.right)+'px';
  menu.togglePopover();return;
 }
 if(button.hasAttribute('disabled'))return;
 if(action==='project-add'){projectDialog(button,{kind:'add'});return;}
 if(action==='project-rename'){closeProjectMenus();projectDialog(button.closest('.project-row-menu')?.querySelector('[data-action="project-menu"]')||button,{kind:'rename',name:button.dataset.name});return;}
 if(action==='project-move'){closeProjectMenus();projectDialog(button.closest('.project-row-menu')?.querySelector('[data-action="project-menu"]')||button,{kind:'move',name:button.dataset.name,path:button.dataset.path});return;}
 if(action==='project-remove'){askProjectRemove(button);return;}
 if(action==='project-remove-cancel'){$('project-confirm')?.close();return;}
 if(action==='project-remove-ok'){const dialog=$('project-confirm');if(dialog)await projectWrite(dialog,'/project/remove',{name:dialog.projectName},'프로젝트 제거');return;}
 const dialog=$('project-dialog');if(!dialog)return;
 if(action==='project-cancel'){dialog.projectAbort?.abort();dialog.close();return;}
 if(dialog.busy||state.writeBusy)return;
 const body=projectSubmitBody(dialog);if(!body)return;
 const path=dialog.kind==='rename'?'/project/rename':dialog.kind==='move'?'/project/path':'/project/add';
 const title=dialog.kind==='rename'?'이름 수정':dialog.kind==='move'?'디렉터리 바꾸기':'프로젝트 추가';
 await projectWrite(dialog,path,body,title);
}
function goalDialog(opener) {
 let dialog=$('goal-dialog');
 if(!dialog){dialog=document.createElement('dialog');dialog.id='goal-dialog';dialog.innerHTML='<form class="dialog-form"><h2>Goal 추가</h2><p class="dialog-note">Goal JSON을 붙여 넣습니다. design은 Markdown이고 최대 256 KiB입니다.</p><div class="dialog-body"><label>프로젝트<select id="goal-project" aria-label="프로젝트"></select></label><label>Goal JSON<textarea id="goal-json" rows="16" cols="70" aria-label="Goal JSON"></textarea></label><p id="goal-error" class="error-text" role="alert"></p></div><div class="dialog-actions"><button type="button" data-action="goal-cancel">취소</button><button type="button" class="btn-accent" data-action="goal-submit">추가</button></div></form>';document.body.append(dialog);dialog.addEventListener('close',()=>{const opener=dialog.returnFocus;queueMicrotask(()=>returnFocus(opener));});}
 const select=$('goal-project'), chosen=state.project;
 select.innerHTML=(chosen?'':'<option value="">프로젝트 선택</option>')+state.projects.map(p=>`<option value="${V.esc(p.id)}">${V.esc(p.name)}</option>`).join('');
 select.value=state.projects.some(p=>p.id===chosen)?chosen:'';
 dialog.returnFocus=opener||document.activeElement;dialog.showModal();
}
// The project, Goal and account dialogs own their buttons.
for(const name of ['project-add','project-cancel','project-submit','project-menu','project-rename','project-move','project-remove','project-remove-cancel','project-remove-ok'])
 onAction(name, button=>projectAction(name,button));
onAction('goal-add', button=>goalDialog(button));
onAction('goal-cancel', ()=>{$('goal-dialog').close();});
posted('goal-submit',{goalDialog:true, send:()=>{
 const source=$('goal-project').value;
 if(!source)throw new Error('Goal을 등록할 프로젝트를 고르세요.');
 return post('/goal/add',JSON.parse($('goal-json').value),source);
}});
onAction('account-add', button=>accountDialog(button));
onAction('account-cancel', ()=>{$('account-dialog').close();});
onAction('provider-key-open', button=>{
 $('claude-key-form').dataset.provider=button.dataset.provider;
 $('key-workspace').hidden=button.dataset.provider!=='claude';
 $('account-choices').hidden=true;$('claude-key-form').hidden=false;
 $('account-dialog').querySelector('[data-action="provider-key"]').hidden=false;
 $('claude-key-input').focus();
});

async function loadMCP() {
 const section=$('mcp-section');if(!section)return;
 try {
  const data=await get('/api/mcp');
  if(section!==$('mcp-section'))return;
  section.innerHTML=V.mcpContent(data);
 }catch(error){if(section===$('mcp-section'))section.innerHTML='<h2>MCP</h2><p class="model-error" role="alert">'+V.esc(error.message)+'</p>';}
}
function bindAssistantSettings() {
 const range=$('assistant-threshold');if(!range)return;
 const levels=[0.5,0.65,0.95],names=['엄격','보통','느슨'];
 range.value=Math.max(0,levels.indexOf(Number(range.dataset.current)));
 const paint=()=>{const at=levels.indexOf(Number(range.dataset.current)),text=at<0?'직접 지정 ('+range.dataset.current+')':names[at];$('assistant-threshold-note').textContent=text;range.setAttribute('aria-valuetext',text);V.effortTrack(range);};
 range.oninput=()=>{range.dataset.current=levels[Number(range.value)];paint();};paint();
 $('assistant-avatar').onchange=event=>{const file=event.target.files[0];event.target.value='';if(file)assistantAvatar(file);};
 const kind=$('assistant-rule-kind'),server=$('assistant-rule-server');
 kind.onchange=()=>{const run=kind.value==='run';$('assistant-command-field').hidden=$('assistant-outside-field').hidden=!run;$('assistant-server-field').hidden=$('assistant-tool-field').hidden=run;};
 server.onchange=()=>{$('assistant-tool-list').innerHTML=(server.servers?.find(s=>s.name===server.value)?.tools||[]).map(t=>'<option value="'+V.esc(t)+'"></option>').join('');};
 get('/api/mcp').then(data=>{
  if(server!==$('assistant-rule-server'))return;
  server.servers=data.servers||[];server.innerHTML=server.servers.map(s=>'<option value="'+V.esc(s.name)+'">'+V.esc(s.name)+'</option>').join('');server.onchange();
 }).catch(error=>{if(server===$('assistant-rule-server'))$('assistant-settings-error').textContent='MCP 서버를 읽지 못했습니다: '+error.message;});
}
async function assistantAvatar(file) {
 const input=$('assistant-avatar'),section=$('assistant-settings');if(state.writeBusy)return;
 state.writeBusy=true;input.disabled=true;$('assistant-settings-error').textContent='';
 try {
  if(!['image/png','image/jpeg','image/webp'].includes(file.type))throw new Error('PNG·JPEG·WebP 사진을 골라 주세요.');
  const image=await createImageBitmap(file),canvas=document.createElement('canvas');
  canvas.width=canvas.height=256;
  try{const side=Math.min(image.width,image.height);canvas.getContext('2d').drawImage(image,(image.width-side)/2,(image.height-side)/2,side,side,0,0,256,256);}finally{image.close();}
  const blob=await new Promise(resolve=>canvas.toBlob(resolve,'image/png'));
  if(!blob)throw new Error('사진을 줄이지 못했습니다. 다른 사진으로 다시 시도하세요.');
  const response=await fetch('/settings/assistant/avatar',{method:'POST',headers:{'Content-Type':'image/png'},body:blob});
  const result=await response.json();if(!response.ok)throw new Error(result.error||'사진을 저장하지 못했습니다.');
  const data=await get('/api/settings');state.settings.assistant=data.assistant;
  if(section===$('assistant-settings')){$('assistant-profile-photo').innerHTML=V.assistantPhoto(data.assistant);section.querySelector('[data-action="assistant-avatar-delete"]').disabled=false;}
 }catch(error){if(section===$('assistant-settings'))$('assistant-settings-error').textContent=error.message;}
 finally{state.writeBusy=false;input.disabled=false;}
}
function assistantRuleTarget(text) {
 const target=[];let word='',quoted=false,started=false;
 for(const c of text){
  if(c==='"'){quoted=!quoted;started=true;}
  else if(/\s/.test(c)&&!quoted){if(started){target.push(word);word='';started=false;}}
  else{word+=c;started=true;}
 }
 if(quoted)throw new Error('명령의 큰따옴표를 닫아 주세요.');
 if(started)target.push(word);
 if(!target.length)throw new Error('명령을 입력하세요.');
 return target;
}
async function assistantSettingsAction(action,button) {
 if(state.writeBusy)return;
 const section=$('assistant-settings');if(!section)return;
 if(action==='assistant-avatar-pick'){$('assistant-avatar').click();return;}
 if(action==='assistant-folder-add'){
  const path=$('assistant-folder-new').value;
  if(path){const row=document.createElement('div');row.innerHTML=V.assistantFolder(path);$('assistant-folders').append(...row.children);$('assistant-folder-new').value='';}return;
 }
 if(action==='assistant-folder-delete'){button.closest('.assistant-folder').remove();return;}
 state.writeBusy=true;button.disabled=true;
 $('assistant-settings-error').textContent='';$('assistant-settings-notice').innerHTML=V.icons.spinner;$('assistant-settings-notice').setAttribute('aria-label','저장 중');$('assistant-settings-notice').title='저장 중';
 try {
  const ruleAction=action.startsWith('assistant-rule-'),avatarAction=action==='assistant-avatar-delete';
  let body;
  if(ruleAction){
   const rule=action==='assistant-rule-delete'?state.settings.assistant.rules[Number(button.dataset.index)]:{kind:$('assistant-rule-kind').value,target:$('assistant-rule-kind').value==='run'?assistantRuleTarget($('assistant-rule-target').value):['mcp__'+$('assistant-rule-server').value+'__'+$('assistant-rule-tool').value.trim()],outside:$('assistant-rule-kind').value==='run'&&$('assistant-rule-outside').value==='true',action:$('assistant-rule-action').value};
   if(rule.kind==='send'&&action==='assistant-rule-add'&&(!$('assistant-rule-server').value||!$('assistant-rule-tool').value.trim()))throw new Error('MCP 서버와 도구 이름을 골라 주세요.');
   body={op:action==='assistant-rule-delete'?'delete':'add',rule};
  }else body=avatarAction?{}:{name:$('assistant-name').value,mode:section.querySelector('[name="assistant-mode"]:checked').value,folders:[...section.querySelectorAll('[data-assistant-folder]')].map(n=>n.value),detect_threshold:Number($('assistant-threshold').dataset.current)};
  const result=await post(avatarAction?'/settings/assistant/avatar/delete':ruleAction?'/settings/assistant/rule':'/settings/assistant',body);
  if(result.status!==200){
   const folder=result.error?.match(/^folder must be an existing absolute directory: (.*)$/);
   throw new Error(folder?'이 폴더를 찾을 수 없습니다: '+JSON.parse(folder[1]):result.error||'비서 설정을 저장하지 못했습니다.');
  }
  const data=await get('/api/settings');state.settings.assistant=data.assistant;state.settings.revision=data.revision;
  if(section!==$('assistant-settings'))return;
  if(ruleAction){$('assistant-rules').innerHTML=V.assistantRules(data.assistant.rules);T.applyOrder($('assistant-rules').closest('table'));}
  else if(avatarAction){$('assistant-profile-photo').innerHTML=V.assistantPhoto(data.assistant);button.disabled=true;}
  else {const node=document.createElement('div');node.innerHTML=V.assistantSettings(data.assistant);section.replaceWith(node.firstChild);bindAssistantSettings();
   // Only replacing the whole form makes the accepted values the new baseline; a rule or photo save
   // leaves this form's other unsaved edits under their own baseline (§18.9).
   rememberSettingsForm(route?.split('/')[2]||'accounts');}
  $('assistant-settings-notice').innerHTML='';$('assistant-settings-notice').setAttribute('aria-label','');$('assistant-settings-notice').title='';
  $('assistant-settings-error').textContent=(result.warnings||[]).map(w=>`${w.folder} (${w.operation}): ${w.error}`).join('\n');
 }catch(error){if($('assistant-settings-error')){$('assistant-settings-notice').innerHTML='';$('assistant-settings-notice').setAttribute('aria-label','');$('assistant-settings-notice').title='';$('assistant-settings-error').textContent=error.message;}}
 finally{state.writeBusy=false;button.disabled=action==='assistant-avatar-delete'&&!state.settings.assistant?.avatar;}
}
async function mcpAction(action,button) {
 if(state.writeBusy)return;
 if(action==='mcp-delete'&&!await askSetting(button))return;
 const section=$('mcp-section');state.writeBusy=true;button.disabled=true;
 try {
  let body={name:button.dataset.name};
  if(action==='mcp-add')body=button.dataset.preset?{preset:button.dataset.preset,...(button.dataset.preset==='github'?{token:$('mcp-pat').value}:{})}:{name:$('mcp-name').value,command:$('mcp-command').value,url:$('mcp-url').value,token:$('mcp-token').value};
  await post(action==='mcp-delete'?'/mcp/delete':'/mcp/add',body);
  await loadMCP();
  if(section===$('mcp-section')&&$('mcp-notice'))$('mcp-notice').textContent='다음 설계 턴부터 적용됩니다.';
 }catch(error){if(section===$('mcp-section'))$('mcp-error').textContent=error.message;}
 finally{state.writeBusy=false;button.disabled=false;}
}
function askSetting(button) {
 if($('settings-confirm'))return Promise.resolve(false);
 const remove=['judge-delete','mcp-delete'].includes(button.dataset.action)||button.dataset.kind==='api_key', verb=remove?'삭제':'해제';
 const name=button.dataset.name||'Jev 키';
 const note=button.dataset.action==='mcp-delete'?`${name} MCP 서버를 삭제할까요? 다음 설계 턴부터 도구가 제외됩니다.`:remove?`${name}를 삭제할까요? 다시 쓰려면 키를 등록해야 합니다.`:`${name} 연결을 해제할까요? 다시 쓰려면 로그인해야 합니다.`;
 const dialog=document.createElement('dialog');dialog.id='settings-confirm';
 dialog.innerHTML=V.dialogShell({title:verb,note,confirm:verb,cancelAction:'settings-confirm-cancel',confirmAction:'settings-confirm-ok'});
 dialog.returnFocus=button;
 return new Promise(resolve=>{
  dialog.addEventListener('close',()=>{const accepted=dialog.returnValue==='ok';dialog.remove();returnFocus(button);resolve(accepted);});
  document.body.append(dialog);dialog.showModal();
 });
}
// The assistant form and the MCP servers it lists own their buttons.
for(const name of ['assistant-save','assistant-avatar-pick','assistant-avatar-delete','assistant-folder-add','assistant-folder-delete','assistant-rule-add','assistant-rule-delete'])
 onAction(name, button=>assistantSettingsAction(name,button));
for(const name of ['mcp-add','mcp-delete'])onAction(name, button=>mcpAction(name,button));

// One write's shared steps: the busy mark, the wait an engine command opens, the popup a
// provider login needs, and the refresh its answer asks for. A feature registers only its send.
async function commitWrite(button, def) {
 if(state.writeBusy)return;
 state.writeBusy=true;button.disabled=true;
 const engine=!!def.engine, goalAction=!!def.goalPending;
 if(goalAction){state.goalPending={goal:button.dataset.goal,action:button.dataset.action};if(screen==='compare')paintCompare();if(screen==='tasks' && state.boardView==='goals')goalBoard();}
 // Open synchronously so OAuth isn't blocked as an unsolicited popup.
 const popup=def.login?window.open('about:blank','_blank'):null;
 if(popup)popup.opener=null;
 try {
  if(def.login)state.loginPending=loginMark(state.settings,button.dataset.provider);
  if(engine){closeToast('engine');waitEngine(button.dataset.action,button.dataset.target||'',button);}
  const result=await def.send(button);
  def.note?.();
  if(result?.url && popup)popup.location=result.url;
  if((result?.url && !popup) || result?.code) {
   const content=document.createElement('span');
   if(result.url && !popup){const link=document.createElement('a');link.href=result.url;link.target='_blank';link.rel='noopener noreferrer';link.textContent='로그인 페이지 열기';content.append(link);}
   if(result.code)content.append(document.createTextNode(` 인증 코드: ${result.code}`));
   toast('로그인','error','login',content);
  }
  if(def.accountDialog)$('account-dialog')?.close();
  if(def.goalDialog){$('goal-dialog').close();$('goal-json').value='';}
  if(engine && state.enginePending){state.enginePending.sent=true;state.enginePending.child=result.child||0;}
  if(def.refresh!==false)await refresh(def.refresh==='settings');
 }catch(error){
  if(engine){clearEngineWait();header(state.snapshot);}
  if(def.login){state.loginPending=null;closeToast('login');}
  if(popup)popup.close();
  if(def.goalDialog && $('goal-error'))$('goal-error').textContent=error.message;
  fail(error);
 } finally {
  state.writeBusy=false;button.disabled=engine && !!state.enginePending;
  if(goalAction){state.goalPending=null;if(screen==='compare')paintCompare();if(screen==='tasks' && state.boardView==='goals')goalBoard();}
 }
}
// A feature's send is reachable by name for the same reason the table is: one lookup.
function sendAction(name, button) {return actions.get(name)?.send?.(button);}
// A click reads the registered table: names a feature registered run its handler, and a
// button whose name is not registered does nothing rather than reaching the server.
async function writeAction(button) {
 const def=actions.get(button.dataset.action);
 if(!def)return;
 if(def.local)return def.local(button);
 if(def.confirm && !await askSetting(button))return;
 if(button.closest('#engine-menu')){$('engine-menu').hidePopover();$('engine').setAttribute('aria-expanded','false');}
 if(def.engine && state.enginePending)return;
 // A second request must not erase observation of the first login's result.
 if(def.login && state.loginPending){if(!$('toasts').querySelector('[data-toast-key="login"]'))toast('로그인이 진행 중이다','info');return;}
 return commitWrite(button, def);
}
const tableSizing=T.bindSizing(document,()=>{
 // A settings read or redraw deferred by a column gesture is redone once the gesture ends.
 if(screen==='settings'){if(state.tablePending){state.tablePending=false;refresh(true).catch(fail);}return;}
 if(screen!=='done')return;
 if(state.tablePending){state.tablePending=false;view(state.serial).catch(fail);}
 else if(state.browse)state.doneHTML=V.doneTable(state.browse,state.doneOpen,state.tableOrders.done,!!state.query||!!state.tableOrders.done.filters.goal.size);
});
// The frame's capture listener has already set the mark when this listener updates the row hint.
document.addEventListener('click',event=>{
 const sort=event.target.closest?.('[data-sort]'), table=sort?.closest?.('[data-table]');
 if(table?.dataset.table==='accounts')accountOrderHint(table);
 if(table?.dataset.table==='roles')roleOrderHint();
},true);
document.addEventListener('click',event=>{
 const column=event.target.closest?.('[data-column-filter]');
 if(column){openColumnFilter(column);return;}
 const option=event.target.closest?.('[data-column-value]');
 if(option){toggleColumnValue(option.dataset.columnValue);state.columnMenu.focus.focus();return;}
 if(event.target.closest?.('[data-column-clear]')){columnOrder().filters[state.columnMenu.column].clear();paintColumnFilter();refreshColumnRows();state.columnMenu.focus.focus();return;}
 if(state.columnMenu && !state.columnMenu.root.contains(event.target))closeColumnFilter();
 const copy=event.target.closest?.('.source-copy');
 if(copy){event.preventDefault();const text=copy.parentElement?.querySelector('.source-text')?.textContent||'';navigator.clipboard?.writeText(text).catch(fail);return;}
 if(state.dragged){state.dragged=false;event.preventDefault();return;}
 const link=event.target.closest('a[href]');
 if(link && state.snapshot && !event.defaultPrevented && event.button===0 && !event.ctrlKey && !event.shiftKey && !event.metaKey && !event.altKey && !link.hasAttribute('target') && !link.hasAttribute('download')) {
  const url=new URL(link.href,location.href);
  if(url.origin===location.origin && (!url.search || taskRunLink(url) || ['/tasks','/done','/projects'].includes(url.pathname) || url.pathname.startsWith('/task/')) && !url.hash && consolePath(url.pathname)) {
   if(link.dataset.designGoal){link.closest('dialog')?.close();state.projectOpen=true;state.projectTab='goals';state.projectDetail=currentProject();}
   event.preventDefault();navigate(url.pathname+url.search).then(()=>{if(link.dataset.designGoal)document.getElementById('project-goal-'+link.dataset.designGoal)?.scrollIntoView({block:'center'});}).catch(fail);return;
  }
 }
 if(!event.target.closest('.model-pick,.model-panel')){closeMenus();if(state.editPanel && !event.target.closest('[data-model-edit]'))closeModelPanel();}
 const pick=event.target.closest('[data-pick]');if(pick){pickModel(pick);return;}
 const move=event.target.closest('[data-move]');if(move){if(!move.disabled)editRole('role-'+move.dataset.move,move);return;}
 const menuButton=event.target.closest('.model-name');if(menuButton){toggleMenu(menuButton);return;}
 // A role's head folds its rows; the fold is page memory only and starts open (§18.9).
 const fold=event.target.closest('[data-role-fold]');
 if(fold){
  const name=fold.dataset.roleFold;
  if(state.roleFolds.has(name))state.roleFolds.delete(name);else state.roleFolds.add(name);
  fold.setAttribute('aria-expanded',String(!state.roleFolds.has(name)));
  fold.setAttribute('aria-label',V.roleName(name)+' '+(state.roleFolds.has(name)?'펼치기':'접기'));
  for(const row of roleRowsOf(name))row.hidden=state.roleFolds.has(name);
  if(!state.roleFolds.has(name))bindRoleRows();
  fold.focus({preventScroll:true});return;
 }
 if(event.target.closest('[data-role-add]')){editRole('role-add',event.target.closest('[data-role-add]'));return;}
 // A cell a person must fill opens the edit panel over the row; the same cell closes it again.
 const editCell=event.target.closest('[data-model-edit]');if(editCell){openModelPanel(editCell);return;}
 if(event.target.closest('[data-models-used]')){state.modelsUsedOnly=!state.modelsUsedOnly;const button=event.target.closest('[data-models-used]');button.setAttribute('aria-pressed',String(state.modelsUsedOnly));filterModels();return;}
 const fast=event.target.closest('.fast-toggle');if(fast){toggleFast(fast);return;}
 if(event.target.closest('[data-page-back]')){closeProjectPanel();return;}
 if(event.target.closest('[data-page-expand]')){$('page-detail').classList.toggle('expanded');sizePanels();return;}
 if(event.target.closest('[data-page-close]')){closeProjectPanel();return;}
 const goalLink=event.target.closest('[data-goal-open]');if(goalLink){state.detailTab='goal';openTask(goalLink.dataset.goalOpen);return;}
 const project=event.target.closest('[data-project]');if(project){openProjectPanel(project);return;}
 const projectTab=event.target.closest('[data-project-tab]');if(projectTab){state.projectTab=projectTab.dataset.projectTab;paintPagePanel();return;}
 
 const doneGoal=event.target.closest('[data-done-goal]');if(doneGoal){toggleDoneGoal(doneGoal.dataset.doneGoal);return;}
 const sort=event.target.closest('[data-sort]');
 if(sort){
  if(T.tableDef(sort.closest('[data-table]')?.dataset.table)?.dom)return;
  const col=sort.dataset.sort;
  if(screen==='tasks'){state.tableOrders[boardScreen()]=T.nextOrder(boardOrder(),col,boardScreen());board();return;}
  state.tableOrders.done=T.nextOrder(state.tableOrders.done,col,'done');state.page=1;state.doneFocus=['sort',col];home=listPath('/done');address(state.selected?taskAddress(state.selected):home);view(++state.serial).catch(fail);return;
 }
 const doneView=event.target.closest('[data-done-view]');
 if(doneView){state.doneView=doneView.dataset.doneView;state.page=1;navigate(listPath('/done'));return;}
 const boardView=event.target.closest('[data-board-view]');
 if(boardView){state.boardView=boardView.dataset.boardView;remember('boardView',state.boardView);navigate(listPath());return;}
 const goalGroup=event.target.closest('[data-goal-group]');if(goalGroup){toggleGoalGroup(goalGroup.dataset.goalGroup);return;}
 const chip=event.target.closest('[data-running-chip]');if(chip){state.runningChip=state.runningChip===chip.dataset.runningChip?'':chip.dataset.runningChip;board();return;}
 const group=event.target.closest('[data-group]');if(group){const row=group.closest('tr');row.dataset.collapsed=String(row.dataset.collapsed!=='true');board();return;}
 const clear=event.target.closest('[data-clear-filter]');if(clear){event.preventDefault();$('search').value='';state.query='';state.runningChip='';for(const order of Object.values(state.tableOrders))for(const values of Object.values(order.filters))values.clear();state.page=1;navigate(listPath());return;}
 const action=event.target.closest('[data-action]');if(action){if(action.dataset.action==='run-halt'){event.preventDefault();return;}if(!action.disabled&&!action.hasAttribute('disabled'))writeAction(action);return;}
 const task=event.target.closest('[data-task]');if(task){if(task.matches('tr[data-task],.graph-node'))toggleTaskDetail(task);else openTask(task.dataset.task);return;}
 if(event.target.closest('[data-graph-goal]')){state.graphPick=null;paintGraphSelection();}
 const compare=event.target.closest('tr[data-compare]');if(compare){state.pageFocus={compare:compare.dataset.compare};navigate('/compare/report/'+compare.dataset.compare).catch(fail);return;}
 const quota=event.target.closest('[data-quota]');if(quota&&!event.target.closest('a')){state.quota=quota.dataset.quota;remember('quota',state.quota);quotas();return;}
 const tab=event.target.closest('[data-usage]');if(tab){state.usage=tab.dataset.usage;$('page-detail').classList.remove('expanded');refresh();}
});
document.addEventListener('keydown',event=>{
 const menu=state.columnMenu;
 if(menu && event.key==='Escape'){event.preventDefault();closeColumnFilter();return;}
 // The model edit panel closes on Escape from inside it and returns to the cell that opened it.
 if(state.editPanel && event.key==='Escape' && state.editPanel.root.contains(event.target)){event.preventDefault();closeModelPanel();return;}
 if(menu && event.target===menu.focus && ['ArrowDown','ArrowUp','Enter',' '].includes(event.key)) {
  if(menu.input && event.key===' ' && menu.index<0)return;
  event.preventDefault();
  if(event.key==='ArrowDown'||event.key==='ArrowUp'){menu.index=Math.max(0,Math.min(menu.options.length-1,menu.index+(event.key==='ArrowDown'?1:-1)));paintColumnFilter();}
  else if(menu.options[menu.index])toggleColumnValue(menu.options[menu.index][0]);
  return;
 }
 menuKey(event);
 const dialog=document.querySelector('dialog[open]');
 if(event.key==='Escape' && dialog && !event.defaultPrevented){
  event.preventDefault();
  const cancel=new Event('cancel',{cancelable:true});
  if(dialog.dispatchEvent(cancel)){const opener=dialog.returnFocus;setTimeout(()=>{dialog.close();returnFocus(opener);},0);}
  return;
 }
 if(event.key==='Escape' && !event.defaultPrevented && !$('inbox').hidden){
  showInbox(false);$('bell').focus();event.preventDefault();return;
 }
 if(event.key==='Escape' && dragPointer){finishDrag(true);return;}
 if(event.key==='Escape' && state.graphPick){state.graphPick=null;paintGraphSelection();}
 if(['Enter',' '].includes(event.key) && event.target.matches('.graph-node[data-task]')) {
  event.preventDefault();if(event.key==='Enter')toggleTaskDetail(event.target);else selectGraphNode(event.target);
 }
 const doneGoal=event.target.closest('[data-done-goal]');
 if(['Enter',' '].includes(event.key) && doneGoal){event.preventDefault();toggleDoneGoal(doneGoal.dataset.doneGoal);}
 if(event.key==='Enter'&&event.target.matches('tr[data-task]'))toggleTaskDetail(event.target);
 if(['Enter',' '].includes(event.key)&&event.target.matches('tr[data-project],[data-quota],tr[data-compare]')){event.preventDefault();event.target.click();}
 // Keyboard reorder for account rows: Alt+↑/↓ moves the focused row and saves like a drop.
 const row=event.target.closest?.('.provider-table tr[data-account]');
 if(row && event.altKey && ['ArrowUp','ArrowDown'].includes(event.key) && !state.dragging) {
  event.preventDefault();
  if(!accountOrderable(row.closest('table')))return;
  const up=event.key==='ArrowUp', other=up?row.previousElementSibling:row.nextElementSibling;
  if(other?.matches('tr[data-account]')){row.parentElement.insertBefore(up?row:other,up?other:row);accountDropped({entry:row,list:row.parentElement},true);}
  return;
 }
 // A role's rows take the same keys inside their own role and only in the default order (§18.9).
 const roleRow=event.target.closest?.('tr[data-role-row]');
 if(roleRow && event.altKey && ['ArrowUp','ArrowDown'].includes(event.key) && !state.dragging) {
  event.preventDefault();
  if(!roleOrderable())return;
  const body=roleRow.closest('tbody[data-role]'), name=body.dataset.role;
  const at=Number(roleRow.dataset.roleRow), next=at+(event.key==='ArrowUp'?-1:1), count=roleArray(name).length;
  if(next<0||next>=count)return;
  roleEdit(name,entries=>{[entries[at],entries[next]]=[entries[next],entries[at]]});
  roleRowsOf(name)[next]?.querySelector('.model-name')?.focus({preventScroll:true});
 }
});
$('search').oninput=()=>{state.query=$('search').value;state.page=1;const serial=++state.serial;home=listPath();address(state.selected?taskAddress(state.selected):home,'replace');view(serial).catch(fail);};
$('project-filter').onchange=()=>{closeColumnFilter();resetTables();state.project=$('project-filter').value;state.page=1;navigate(listPath());};
Object.assign(state,{reloading:false});
const panelTables={task:['tasks','runs','events'],goal:['goals','tasks'],quotas:['quotas','login'],design:['design_chats','design_turns','design_attachments','design_drafts','runs'],done:['tasks','goals','runs'],usage:['runs','model_usage','judge_usage'],inbox:['inbox.hidden'],compare:['goals','tasks','runs','task_edges','events']};
const panelReads=new Map();
function readPanels(message,base=false) {
 const project=message?.project||currentProject(),owner=addressKey,key=owner+'|'+project;
 let read=panelReads.get(key);
 if(read){read.base ||= base;for(const name of message?.tables||[])read.tables.add(name);read.again=true;return read.request;}
 read={project,owner,base,tables:new Set(message?.tables||[]),again:false};panelReads.set(key,read);
 read.request=panelRounds(read).finally(()=>panelReads.delete(key));return read.request;
}
async function panelRounds(read) {
 let error;
 do {
  const base=read.base,tables=[...read.tables];read.base=false;read.tables.clear();read.again=false;
  try{await readPanelsOnce({project:read.project,tables},base);error=null;}catch(value){error=value;}
 }while(read.again && read.owner===addressKey);
 if(error)throw error;
}
async function readPanelsOnce(message,base) {
 if(!state.snapshot || document.hidden)return;
 const source=message?.project||currentProject(), tables=message?.tables||[];
 const own=source===currentProject(), hit=panel=>base || panelTables[panel].some(t=>tables.includes(t));
 const work=[],serial=state.serial;
 if(own && base || tables.includes('projects'))work.push(get('/api/projects').then(data=>{if(serial!==state.serial)return;projectData(data);paintPush();syncPolling();}));
 if(own && hit('quotas'))work.push(get('/api/quotas').then(data=>{state.quotaReadError='';state.quotas=data;quotas();accountQuotas();quotaProgress();roleBadges();},error=>{if(!error.cancelled){state.quotaReadError=error.message;quotas();accountQuotas();}throw error;}));
 if(state.selected && source===state.source) {
  if(hit('task')){if(state.detailTab==='task')work.push(refreshTask(state.serial));else state.taskDirty=true;}
  if(hit('goal') && state.detailTab==='goal')work.push(loadGoal(true));
  if(base || $('raw').getAttribute('aria-pressed')==='true' && tables.some(t=>['events','runs'].includes(t)))work.push(loadLog());
 }
 const visibleSource=own || !state.project || state.project===source;
 if(screen==='done' && (visibleSource && hit('done') || tables.includes('projects')))work.push(view(state.serial));
 if(own && ['usage','compare'].includes(screen) && hit(screen))work.push(view(state.serial));
 if(own && screen==='design' && hit('design'))work.push(view(state.serial).then(()=>base?design.refreshLogs():undefined));
 if(own && tables.includes('login')){state.settingsDirty=true;state.settingsSerial++;}
 if(own && screen==='settings' && (base || tables.includes('login'))){state.settingsDirty=true;work.push(view(state.serial));}
 else if(own && state.loginPending && tables.includes('login'))work.push(get('/api/settings').then(data=>{if(loginDone(data)){state.loginPending=null;closeToast('login');}}));
 // Inbox contents arrive in rows; the table name never requests a board.
 if(own && hit('inbox'))paintInbox(state.snapshot);
 const results=await Promise.allSettled(work),failed=results.find(result=>result.status==='rejected');
 if(failed)throw failed.reason;
}
function paintPush() {
 if(!state.snapshot)return;
 const {ui_page:page,ui_style:style}=state.snapshot.engine;
 if(state.uiPage!==undefined && state.uiPage!==page){if(!state.reloading){state.reloading=true;location.reload();}return;}
 if(state.uiStyle!==undefined && state.uiStyle!==style) {
  const links=[...document.querySelectorAll('link[rel="stylesheet"]')],old=links.at(-1),link=old.cloneNode();
  link.href='/static/console.css?v='+style;link.onload=()=>links.forEach(n=>n.remove());
  old.parentElement.insertBefore(link,old.nextElementSibling);
 }
 state.uiPage=page;state.uiStyle=style;
 if(document.hidden && state.baseDrawn)return;
 header(state.snapshot);quotas();
 if(['tasks','projects'].includes(screen)) {
  rebuildBoard();
  if(screen==='tasks')board();else {paintProjects();paintPagePanel();}
 }
 if(state.task) {
  const view=sourceViews.get(state.source), rows=view?.goal_tasks||mergeRows(view?.tasks,view?.graph_tasks);
  const row=rows.find(t=>t.goal===state.task.goal && t.id===state.task.id);
  if(row)state.task={...state.task,...row,execution_control:view.execution};
  if($('detail-facts'))taskFacts(state.task);
 }
 if(state.goal) {
  const view=sourceViews.get(state.source), goal=view?.goals.find(g=>g.id===state.goal.id);
  if(goal)state.goal={...state.goal,...goal,tasks:state.goal.tasks?.map(t=>({...t,...(view.goal_tasks||view.tasks).find(x=>x.goal===state.goal.id && x.id===t.id)}))};
  paintGoal();
 }
}
async function screenBase(message) {
 let changed=false;
 for(const item of message.sources) {
  const view=item.snapshot;
  changed ||= JSON.stringify(sourceViews.get(item.project))!==JSON.stringify(view);
  sourceViews.set(item.project,view);sourceControls.set(item.project,view.execution);
  if(view.engine) {
   state.snapshot=view;state.snapshotAt=new Date().toISOString();
   if(!state.projects.some(p=>p.current))state.projects.unshift({id:item.project,current:true,...view.project});
  }
 }
 if(!state.snapshot)return;
 closeToast('ui');
 if(changed)paintPush();else syncPolling();
 // Only entering the route may open details. Later bases fill gaps after its cursor.
 if(!state.baseDrawn){state.baseDrawn=true;
  try {
   const results=await Promise.allSettled([get('/api/projects'),get('/api/quotas')]),failed=results.find(result=>result.status==='rejected');
   if(failed)throw failed.reason;
   const [list,limits]=results.map(result=>result.value);
   projectData(list);state.quotas=limits;quotas();
   await view(state.serial,true);
  }catch(error){state.baseDrawn=false;if(error.cancelled && !document.hidden)await screenBase({sources:[]});else throw error;}
 }
 else for(const item of message.sources)await readPanels({project:item.project},true);
}
function screenRows(message) {
 const old=sourceViews.get(message.project);if(!old)return;
 const next={...old,...message,project:old.project};delete next.removed;
 for(const key of ['tasks','goals','graph_tasks','goal_tasks'])if(message[key] || message.removed?.[key])next[key]=mergeRows(old[key],message[key],message.removed?.[key]);
 sourceViews.set(message.project,next);sourceControls.set(message.project,next.execution);
 executionUI().observe({project:message.project,execution:next.execution});
 if(message.project===currentProject())state.snapshot=next;
 paintPush();
}
function screenLog(message) {
 if(document.hidden)return;
 if(screen==='design' && message.project===currentProject())return design.log(message);
 if(!state.selected || $('raw').getAttribute('aria-pressed')==='true')return;
 if([message.project,message.goal,message.task].join('/')!==state.selected)return;
 const box=$('detail-log'),top=box.scrollTop,bottom=box.scrollHeight-top-box.clientHeight<40,before=box.querySelectorAll('.event').length;
 if(box.querySelector('.empty'))box.replaceChildren();
 for(const run of message.runs) {
  let section=$('log-run-'+run.run);
  if(!section){section=document.createElement('section');section.id='log-run-'+run.run;section.innerHTML='<div class="run-heading"></div>';box.append(section);}
  state.after=Math.max(state.after,drawLogRun(section,run,state.selected));
 }
 box.scrollTop=bottom?box.scrollHeight:top;noteLog(bottom,box.querySelectorAll('.event').length-before);focusTaskRun(box);
}
function bindScreen(stream) {
 for(const [name,apply] of Object.entries({base:screenBase,rows:screenRows,log:screenLog,tables:readPanels}))stream.addEventListener(name,event=>{try{return Promise.resolve(apply(JSON.parse(event.data))).catch(fail);}catch(error){fail(error);}});
}
const projectStreams=new Map();
function syncPolling() {
 const sources=new Set();
 if(!document.hidden) {
  if(['tasks','projects','done'].includes(screen))for(const p of state.projects)if(!p.current && (!state.project || screen==='projects' || state.project===p.id) && !p.error)sources.add(p.id);
  if(state.selected && state.source!==currentProject())sources.add(state.source);
 }
 const ids=[...sources].sort();
 if(ids.join(',')!==[...projectStreams.keys()].join(',')) {
  projectStreams.values().next().value?.close();projectStreams.clear();
  if(ids.length){const stream=new EventSource('/events?project='+encodeURIComponent(ids.join(',')));bindScreen(stream);for(const id of ids)projectStreams.set(id,stream);}
 }
}
let events;
function connectScreen() {
 if(!events){events=new EventSource('/events');bindScreen(events);events.addEventListener('ui',()=>toast('UI 재시작 중','info','ui',null,true));}
 syncPolling();
}
connectScreen();
document.addEventListener('visibilitychange',()=>{
 connectScreen();
 if(!document.hidden){paintPush();readPanels({project:currentProject()},true).catch(fail);}
});
address(boardAddress(location.href),'replace');
paintIcons();
applyRoute();
$('content').innerHTML=V.skeleton();

V.bindTips(document);
