function resetTables() {
 state.runningChip='';
 state.tableOrders={board:{sort:'',dir:'',filters:{goal:new Map()}},goals:{sort:'',dir:'',filters:{status:new Map()}},done:{sort:'',dir:'',filters:{goal:new Map()}}};
 T.resetOrders(document,'project');
}
resetTables();
const boardScreen=()=>state.boardView==='goals'?'goals':'board';
const boardOrder=()=>state.tableOrders[boardScreen()];
const columnOrder=()=>screen==='done'?state.tableOrders.done:boardOrder();
const doneQuery=()=>{const order=state.tableOrders.done;return {sort:order.sort||'completed',dir:order.dir||'desc'};};
const columnValue=(t,column)=>column==='goal'?V.goalKey(t):V.taskStatus(t);
const columnLabel=(t,column,value)=>column==='goal'?V.goalLabel({project:t.project,id:t.goal,seq:t.goal_seq,title:t.goal_title},true):V.statusName(value);
const hasColumnFilter=()=>Object.values(boardOrder().filters).some(values=>values.size);
const columnMatches=(t,except='')=>Object.entries(boardOrder().filters).every(([column,values])=>column===except || !values.size || values.has(columnValue(t,column)));
const goalPrefix=g=>state.projects.find(p=>p.id===g.project)?.prefix||'G';
function compareGoals(a,b) {
 const n=goalPrefix(a).localeCompare(goalPrefix(b),'en') || (a.seq||0)-(b.seq||0) || V.goalKey(a).localeCompare(V.goalKey(b),'en');
 return boardOrder().dir==='desc'?-n:n;
}
function compareTasks(a,b) {
 const {sort,dir}=boardOrder();
 let n=a.seq-b.seq;
 if(boardScreen()==='board' && (!sort || sort==='goal'))n=goalPrefix(a).localeCompare(goalPrefix(b),'en') || (a.goal_seq||0)-(b.goal_seq||0);
 else if(sort==='task' && boardScreen()==='goals')n=(a.title||'').localeCompare(b.title||'',langCode);
 else if(sort==='status')n=V.taskStatuses.indexOf(V.taskStatus(a))-V.taskStatuses.indexOf(V.taskStatus(b));
 return (sort && sort!=='id' && dir==='desc'?-n:n)||a.seq-b.seq;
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
  const d=boardData(), rows=boardScreen()==='board'?d.tasks:(d.rows||[...d.tasks,...(d.graph_tasks||[])]);
  if(boardScreen()==='goals' && menu.column==='status') {
   for(const goal of d.goals.filter(g=>state.query || !['done','closed'].includes(g.status)))for(const [key,count] of goalStatusCounts(goal,rows)) {
    const item=options.get(key)||[key,V.statusName(key),0];item[2]+=count;options.set(key,item);
   }
   if(!state.query)for(const finished of Object.values(d.finished||{}))for(const [key,count] of [['done',finished.done],['blocked',finished.total-finished.done]]) {
    const item=options.get(key)||[key,V.statusName(key),0];item[2]+=count;options.set(key,item);
   }
  } else for(const t of rows.filter(t=>V.taskMatches(t,state.query.toLowerCase()) && columnMatches(t,menu.column))) {
   const key=columnValue(t,menu.column), item=options.get(key)||[key,columnLabel(t,menu.column,key),0];item[2]++;options.set(key,item);
  }
 }
 for(const [key,label] of selected)if(!options.has(key))options.set(key,[key,label,0]);
 const fixed=menu.column==='status'?V.taskStatuses:null;
 menu.options=fixed?fixed.map(key=>options.get(key)||[key,V.statusName(key),0]):[...options.values()].filter(([,label])=>label.toLowerCase().includes(menu.input.value.toLowerCase()));
 menu.list.innerHTML=T.columnFilter(menu.options,selected,V.esc,V.icons.check);
 menu.index=Math.min(menu.index,menu.options.length-1);
 V.placeSurface(menu.root,document.querySelector('[data-column-filter="'+menu.column+'"]'));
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
const projectGroups=()=>!state.project && state.boardView!=='graph' && state.boardProjectGroups;
function toggleProjectGroup(id) {
 if(state.boardProjectFolds.has(id))state.boardProjectFolds.delete(id);else state.boardProjectFolds.add(id);
 remember('boardProjectFolds',JSON.stringify([...state.boardProjectFolds]));board();
 [...$('content').querySelectorAll('[data-project-group]')].find(b=>b.dataset.projectGroup===id)?.focus({preventScroll:true});
}
function statusRows(rows,existing,project='') {
 const nodes=[];
 for(const status of ['running','blocked','pending']) {
  const tasks=rows.filter(t=>V.taskStatus(t)===status || status==='running' && V.taskStatus(t)==='paused').sort(compareTasks);
  if(project && !tasks.length)continue;
  const key=project?project+'|'+status:status, id='group-'+(project?project+'-':'')+status;
  const group=$(id)||document.createElement('tr'), collapsed=state.boardStatusFolds.has(key);
  group.id=id;group.className='group';group.dataset.collapsed=String(collapsed);
  const html=V.groupRow(status,tasks.length,collapsed,boardColumns(),project?0:tasks.filter(t=>V.taskStatus(t)==='paused').length,project?'':state.runningChip,groupAction(status,project),key);
  if(group.innerHTML!==html)group.innerHTML=html;
  group.hidden=!tasks.length;nodes.push(group);
  const shown=tasks.filter(t=>status!=='running' || !state.runningChip || V.taskStatus(t)===state.runningChip);
  for(const raw of shown) {
   const t=executionTask(raw), key=V.taskKey(t), row=existing.get(key)||document.createElement('tr'), html=V.taskRow(t,boardData().tasks);
   row.dataset.task=key;row.dataset.status=V.taskStatus(t);row.tabIndex=0;row.setAttribute('role','button');row.setAttribute('aria-label',rowLabel(t));row.hidden=collapsed;
   if(row.innerHTML!==html)row.innerHTML=html;
   nodes.push(row);
  }
 }
 return nodes;
}
function board() {
 boardTools();
 if(paintBoardSearch())return;
 if(state.boardView==='goals')return goalBoard();
 if(state.boardView==='graph')return graphBoard();
 if (!$('board')) $('content').innerHTML=V.boardTable();
 paintBoardSearch();
 const rows=boardData().tasks.filter(columnMatches);
 const body=$('board').querySelector('tbody'), existing=new Map([...body.querySelectorAll('tr[data-task]')].map(tr=>[tr.dataset.task,tr]));
 const focused=body.contains(document.activeElement)?document.activeElement:null;
 const focusedChip=focused?.closest('[data-running-chip]')?.dataset.runningChip;
 const focusedGroup=focused?.closest('[data-group]')?.dataset.group;
 const focusedRun=focused?.closest('[data-group-action]')?.dataset.groupAction;
 const focusedCommand=focused?.closest('[data-execution-key]')?.dataset.executionKey;
 const focusedProject=focused?.closest('[data-project-group]')?.dataset.projectGroup;
 const focusedChatRow=focused?.matches('[data-goal-chat]')?focused.closest('tr[data-task]'):null;
 const statuses=['running','blocked','pending'], nodes=[];
 if(projectGroups()) {
  for(const project of state.projects) {
   const tasks=rows.filter(t=>t.project===project.id);if(!tasks.length)continue;
   const folded=state.boardProjectFolds.has(project.id), band=document.createElement('tbody');
   band.innerHTML=V.projectGroup(project,tasks.length,folded,boardColumns());nodes.push(band.firstElementChild);
   if(!folded)nodes.push(...statusRows(tasks,existing,project.id));
  }
 } else nodes.push(...statusRows(rows,existing));
 const keep=new Set(nodes);
 for(const row of [...body.children])if(!keep.has(row))row.remove();
 for(const row of nodes)body.append(row);
 const visible=rows.filter(t=>!state.runningChip || !['running','paused'].includes(V.taskStatus(t)) || V.taskStatus(t)===state.runningChip).length;
 paintGroupResult();
 $('board-empty').hidden=visible>0;
 if(!visible)$('board-empty').innerHTML=V.empty(state.query||hasColumnFilter()||state.runningChip?t('일치하는 Task가 없습니다.'):t('Task가 없습니다.'),state.query||hasColumnFilter()||state.runningChip?'filter':'projects');
 paintBoardHead();
 if(focusedChip) {
  const group=$('group-running'), target=!group.hidden?(group.querySelector(`[data-running-chip="${focusedChip}"]`)||group.querySelector('[data-group]')):statuses.slice(1).map(status=>$('group-'+status)).find(group=>!group.hidden)?.querySelector('[data-group]');
  (target||$('board').closest('.table-scroll')).focus({preventScroll:true});
 }
 else if(focusedProject)[...body.querySelectorAll('[data-project-group]')].find(b=>b.dataset.projectGroup===focusedProject)?.focus({preventScroll:true});
 else if(focusedChatRow){
  if(body.contains(focusedChatRow)&&!focusedChatRow.hidden)(focusedChatRow.querySelector('[data-goal-chat]')||focusedChatRow).focus({preventScroll:true});
 }
 else if(focused && body.contains(focused))focused.focus({preventScroll:true});
 else if(focusedGroup)body.querySelector(`[data-group="${focusedGroup}"]`)?.focus({preventScroll:true});
 else if(focusedRun)groupFocus(focusedRun)?.focus({preventScroll:true});
 else if(focusedCommand)focusExecution(body,focusedCommand);
 markSelected();
}
function boardRunningChips() {
 const box=$('board-running-chips'), focus=document.activeElement?.dataset.runningChip;
 const rows=boardData().tasks.filter(columnMatches), paused=rows.filter(t=>V.taskStatus(t)==='paused').length;
 const count=rows.filter(t=>['running','paused'].includes(V.taskStatus(t))).length;
 const html=projectGroups() && state.boardView==='status'?V.runningChips(count,paused,state.runningChip):'';
 box.hidden=!html;
 if(box.innerHTML!==html){box.innerHTML=html;if(focus)(box.querySelector(`[data-running-chip="${focus}"]`)||$('page-tools').querySelector('[data-board-project-groups]')).focus({preventScroll:true});}
}
function boardTools() {
 if(!$('page-tools').querySelector('[data-board-view]'))$('page-tools').innerHTML=`<nav class="segments" aria-label="${V.esc(t('보드 보기'))}"><button data-board-view="status">${V.icons.list}${V.esc(t('상태별'))}</button><button data-board-view="goals">${V.icons.layers}${V.esc(t('Goal별'))}</button><button data-board-view="graph">${V.icons.graph}${V.esc(t('그래프'))}</button></nav><button class="small-label" data-priority-panel aria-label="${V.esc(t('우선순위'))}" aria-controls="page-detail">${V.icons.rank}${V.esc(t('우선순위'))}</button><button class="icon-btn" data-board-project-groups aria-label="${V.esc(t('프로젝트로 묶기'))}" data-tip="${V.esc(t('프로젝트로 묶기'))}">${V.icons.folder}</button><span id="board-running-chips" class="status-group-head"></span>`;
 const toggle=$('page-tools').querySelector('[data-board-project-groups]');
 toggle.hidden=!!state.project || state.boardView==='graph';toggle.setAttribute('aria-pressed',String(state.boardProjectGroups));
 paintPagePanel();
 boardRunningChips();
 for(const button of $('page-tools').querySelectorAll('[data-board-view]')) {
  const active=button.dataset.boardView===state.boardView;
  button.classList.toggle('active',active);button.setAttribute('aria-pressed',String(active));
 }
}
function doneTools() {
 if(!$('page-tools').querySelector('[data-done-view]'))$('page-tools').innerHTML=`<nav class="segments" aria-label="${V.esc(t('작업 이력 보기'))}"><button data-done-view="goals">${V.icons.layers}${V.esc(t('Goal별'))}</button><button data-done-view="tasks">${V.icons.list}${V.esc(t('Task별'))}</button></nav>`;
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
  const data=await get(sourcePath('/api/goal-tasks/'+encodeURIComponent(goal),project));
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
 if(root.contains(focused) && focused?.dataset.priorityToggle)return {priority:focused.dataset.priorityToggle,source:focused.dataset.source};
 if(root.contains(focused) && focused?.dataset.goalRead)return {read:focused.dataset.goalRead};
 if(!root.contains(focused) || !focused.matches(selectors))return null;
 return {task:focused.dataset.task,group:focused.dataset.goalGroup,project:focused.dataset.projectGroup,goal:focused.closest('[data-graph-goal]')?.dataset.graphGoal};
}
function focusBoard(root,focus,selectors) {
 if(!focus)return;
 if(focus.command){focusExecution(root,focus.command);return;}
 if(focus.read){[...root.querySelectorAll('[data-goal-read]')].find(el=>el.dataset.goalRead===focus.read)?.focus({preventScroll:true});return;}
 if(focus.priority) {
  const button=[...root.querySelectorAll('[data-priority-toggle]')].find(el=>el.dataset.priorityToggle===focus.priority && el.dataset.source===focus.source);
  (button?.disabled?button.closest('tr')?.querySelector('[data-goal-group]'):button)?.focus({preventScroll:true});return;
 }
 const target=[...root.querySelectorAll(selectors)].find(el=>(focus.project?el.dataset.projectGroup===focus.project:focus.task?el.dataset.task===focus.task:el.dataset.goalGroup===focus.group) && el.closest('[data-graph-goal]')?.dataset.graphGoal===focus.goal);
 target?.focus({preventScroll:true});
}
